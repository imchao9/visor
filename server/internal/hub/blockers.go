package hub

import (
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/server/internal/notifier"
	"github.com/imchao9/visor/shared/protocol"
)

func (h *Hub) initBlockerSupport() {
	h.notifier = notifier.New(h.store)
	h.maxRetriesBeforeBlocked = 2
	if raw := strings.TrimSpace(os.Getenv("VISOR_MAX_RETRIES")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 20 {
			h.maxRetriesBeforeBlocked = v
		}
	}
	h.stallTimeoutSec = 10 * 60 // 10 minutes default for dispatched running subtasks
	if raw := strings.TrimSpace(os.Getenv("VISOR_STALL_TIMEOUT_SEC")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v >= 30 {
			h.stallTimeoutSec = v
		}
	}
	h.localStallTimeoutSec = 15 * 60 // 15 minutes default for local IDE sessions
	if raw := strings.TrimSpace(os.Getenv("VISOR_LOCAL_STALL_TIMEOUT_SEC")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v >= 60 {
			h.localStallTimeoutSec = v
		}
	}
}

// Notifier exposes the BlockerNotifier for API endpoints and unit tests.
func (h *Hub) Notifier() *notifier.BlockerNotifier {
	return h.notifier
}

// SetStallTimeout adjusts the running-subtask heartbeat/progress stall threshold.
func (h *Hub) SetStallTimeout(d time.Duration) {
	if d <= 0 {
		return
	}
	sec := int64(d.Seconds())
	if sec < 1 {
		sec = 1
	}
	h.mu.Lock()
	h.stallTimeoutSec = sec
	h.mu.Unlock()
}

// SetMaxRetriesBeforeBlocked sets how many failed attempts trigger a retry_exhausted blocker.
func (h *Hub) SetMaxRetriesBeforeBlocked(n int) {
	if n < 1 {
		n = 1
	}
	h.mu.Lock()
	h.maxRetriesBeforeBlocked = n
	h.mu.Unlock()
}

// BroadcastBlockerUpdate notifies connected desktop/mobile clients that the blocker queue changed.
func (h *Hub) BroadcastBlockerUpdate(nodeID, taskID, subTaskID, blockerID string) {
	items, _ := h.store.ListBlockers(model.NowUnix())
	h.BroadcastEvent(protocol.EventBlockerUpdated, nodeID, taskID, subTaskID, "", map[string]any{
		"blocker_id": blockerID,
		"count":      len(items),
	})
}

// NotifyBlockerAsync delivers a macOS notification for blockerID in the background (deduped & rate-limited).
func (h *Hub) NotifyBlockerAsync(blockerID string) {
	if h.notifier == nil || strings.TrimSpace(blockerID) == "" {
		return
	}
	id := blockerID
	safeGo("notify_blocker_async", func() {
		_, _, _ = h.notifier.NotifyBlockerByID(id)
	})
}

// HandleRunCompletedBlocking evaluates a finished run and automatically marks the subtask blocked
// when waiting on approval/confirmation, external dependency, timeout, or retry exhaustion.
func (h *Hub) HandleRunCompletedBlocking(nodeID, runID string, st model.SubTask, cp protocol.RunCompletedPayload) model.SubTask {
	switch cp.Status {
	case protocol.StatusDone, protocol.StatusPendingReview, protocol.StatusCancelled:
		h.BroadcastBlockerUpdate(nodeID, st.TaskID, st.ID, st.ID)
		return st
	}

	var (
		shouldBlock bool
		waitingOn   string
		reason      string
	)

	if strings.TrimSpace(cp.WaitingOn) != "" || strings.TrimSpace(cp.BlockedReason) != "" {
		shouldBlock = true
		waitingOn = strings.TrimSpace(cp.WaitingOn)
		reason = strings.TrimSpace(cp.BlockedReason)
		if reason == "" {
			reason = strings.TrimSpace(cp.Summary)
		}
		if waitingOn == "" {
			_, waitingOn, _ = protocol.ClassifyBlockerFromExecution(cp.Status, cp.ExitCode, reason, "")
		}
		if waitingOn == "" {
			waitingOn = protocol.WaitingOnExternalDependency
		}
	} else {
		logTail := ""
		if runID != "" {
			if r, err := h.store.GetRun(runID); err == nil && len(r.LogText) > 0 {
				if len(r.LogText) > 2000 {
					logTail = r.LogText[len(r.LogText)-2000:]
				} else {
					logTail = r.LogText
				}
			}
		}
		shouldBlock, waitingOn, reason = protocol.ClassifyBlockerFromExecution(cp.Status, cp.ExitCode, cp.Summary, logTail)
	}

	// Retry exhaustion check for repeated failed runs
	if !shouldBlock && cp.Status == protocol.StatusFailed {
		h.mu.RLock()
		maxRetries := h.maxRetriesBeforeBlocked
		h.mu.RUnlock()
		if maxRetries <= 0 {
			maxRetries = 2
		}
		failedAttempts := h.store.CountFailedRunsBySubTask(st.ID)
		if failedAttempts >= maxRetries {
			shouldBlock = true
			waitingOn = protocol.WaitingOnRetryExhausted
			shortSum := strings.TrimSpace(cp.Summary)
			if rs := []rune(shortSum); len(rs) > 120 {
				shortSum = string(rs[:120]) + "…"
			}
			if shortSum != "" {
				reason = fmt.Sprintf("执行已连续失败 %d 次（重试耗尽）：%s", failedAttempts, shortSum)
			} else {
				reason = fmt.Sprintf("执行已连续失败 %d 次（重试耗尽），请介入排查", failedAttempts)
			}
		}
	}

	if !shouldBlock {
		return st
	}

	updatedSt, newly, err := h.store.MarkSubTaskBlocked(st.ID, "", reason, waitingOn, 0)
	if err != nil {
		return st
	}
	h.BroadcastBlockerUpdate(nodeID, updatedSt.TaskID, updatedSt.ID, updatedSt.ID)
	if newly {
		h.NotifyBlockerAsync(updatedSt.ID)
	}
	return updatedSt
}

// HandleNodeOfflineBlocking marks any running/dispatched subtasks on an offline/timed-out node as blocked.
func (h *Hub) HandleNodeOfflineBlocking(n model.Node) {
	nodeLabel := strings.TrimSpace(n.Name)
	if nodeLabel == "" {
		nodeLabel = n.ID
	}
	reason := fmt.Sprintf("节点「%s」心跳超时或已断开连接，任务执行中断等待恢复", nodeLabel)
	blockedSubs, err := h.store.MarkNodeActiveSubTasksBlocked(n.ID, reason, protocol.WaitingOnHeartbeatTimeout)
	if err != nil || len(blockedSubs) == 0 {
		return
	}
	for _, st := range blockedSubs {
		h.EnrichSubTask(&st)
		h.BroadcastEvent(protocol.EventSubTaskUpdated, n.ID, st.TaskID, st.ID, st.LatestRunID, st)
		if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
			h.EnrichTask(&task)
			h.BroadcastEvent(protocol.EventTaskUpdated, n.ID, task.ID, "", "", task)
		}
		h.BroadcastBlockerUpdate(n.ID, st.TaskID, st.ID, st.ID)
		h.NotifyBlockerAsync(st.ID)
	}
}

// HandleLocalAgentsHeartbeat synchronizes blocked local IDE agent sessions into SQLite
// and pushes notifications for newly detected local blockers.
func (h *Hub) HandleLocalAgentsHeartbeat(nodeID string, agents []protocol.LocalAgentTask) {
	if len(agents) == 0 {
		return
	}
	h.mu.RLock()
	localStall := h.localStallTimeoutSec
	h.mu.RUnlock()
	newly, changed, err := h.store.SyncLocalSessionBlockers(nodeID, agents, model.NowUnix(), localStall)
	if err != nil {
		return
	}
	if changed {
		h.BroadcastBlockerUpdate(nodeID, "", "", "")
	}
	if h.notifier != nil {
		for _, item := range newly {
			it := item
			safeGo("notify_blocker", func() {
				_, _, _ = h.notifier.NotifyBlocker(it)
			})
		}
	}
}

// CheckStaleBlockedWork scans for running subtasks that stopped reporting progress (heartbeat/progress timeout)
// and triggers periodic 30-minute throttled reminders for still-unresolved blockers.
func (h *Hub) CheckStaleBlockedWork(nowUnix int64) int {
	if nowUnix <= 0 {
		nowUnix = model.NowUnix()
	}
	h.mu.RLock()
	stallSec := h.stallTimeoutSec
	h.mu.RUnlock()
	if stallSec <= 0 {
		stallSec = 600
	}
	stallMins := int(stallSec / 60)
	if stallMins < 1 {
		stallMins = 1
	}

	newlyBlockedCount := 0
	if staleSubs, err := h.store.MarkStaleRunningSubTasksBlocked(nowUnix-stallSec, stallMins); err == nil && len(staleSubs) > 0 {
		for _, st := range staleSubs {
			newlyBlockedCount++
			log.Printf("[hub] marked stalled subtask %s on node %s as blocked (heartbeat_timeout)", st.ID, st.NodeID)
			h.EnrichSubTask(&st)
			h.BroadcastEvent(protocol.EventSubTaskUpdated, st.NodeID, st.TaskID, st.ID, st.LatestRunID, st)
			if task, tErr := h.store.GetTask(st.TaskID); tErr == nil {
				h.EnrichTask(&task)
				h.BroadcastEvent(protocol.EventTaskUpdated, st.NodeID, task.ID, "", "", task)
			}
			h.BroadcastBlockerUpdate(st.NodeID, st.TaskID, st.ID, st.ID)
		}
	}

	if h.notifier != nil {
		h.notifier.SweepAndNotify()
	}
	return newlyBlockedCount
}
