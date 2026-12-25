package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func (s *Store) migrateBlockers() error {
	blockerSchema := `
CREATE TABLE IF NOT EXISTS session_blockers (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL,
	conversation_id TEXT NOT NULL,
	agent_tool TEXT NOT NULL DEFAULT '',
	project_name TEXT NOT NULL DEFAULT '',
	project_path TEXT NOT NULL DEFAULT '',
	session_title TEXT NOT NULL DEFAULT '',
	blocked_reason TEXT NOT NULL DEFAULT '',
	waiting_on TEXT NOT NULL DEFAULT '',
	last_step_summary TEXT NOT NULL DEFAULT '',
	blocked_since INTEGER NOT NULL,
	source_updated_at INTEGER NOT NULL DEFAULT 0,
	source_step_count INTEGER NOT NULL DEFAULT 0,
	resolved INTEGER NOT NULL DEFAULT 0,
	resolved_at INTEGER,
	resolved_source_updated_at INTEGER NOT NULL DEFAULT 0,
	resolved_source_step_count INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS blocker_notifications (
	blocker_id TEXT PRIMARY KEY,
	last_notified_at INTEGER NOT NULL,
	notify_count INTEGER NOT NULL DEFAULT 1,
	last_reason TEXT NOT NULL DEFAULT ''
);
`
	if _, err := s.db.Exec(blockerSchema); err != nil {
		return err
	}

	// Idempotent column migrations for existing databases
	alters := []string{
		`ALTER TABLE tasks ADD COLUMN blocked INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE tasks ADD COLUMN blocked_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE tasks ADD COLUMN blocked_since INTEGER`,
		`ALTER TABLE tasks ADD COLUMN waiting_on TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE tasks ADD COLUMN blocker_resolved_at INTEGER`,
		`ALTER TABLE subtasks ADD COLUMN blocked INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE subtasks ADD COLUMN blocked_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE subtasks ADD COLUMN blocked_since INTEGER`,
		`ALTER TABLE subtasks ADD COLUMN waiting_on TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE subtasks ADD COLUMN last_progress_at INTEGER`,
		`ALTER TABLE subtasks ADD COLUMN blocker_resolved_at INTEGER`,
	}
	for _, stmt := range alters {
		_, _ = s.db.Exec(stmt)
	}

	// Backfill historical blocked/waiting_approval/pending_confirm rows once if blocked=0 and never resolved
	_, _ = s.db.Exec(`
		UPDATE subtasks
		SET blocked = 1,
		    blocked_reason = CASE
		        WHEN blocked_reason != '' THEN blocked_reason
		        WHEN status = 'waiting_approval' THEN '高危操作等待用户授权确认'
		        WHEN status = 'pending_confirm' THEN '任务等待用户确认派发'
		        WHEN summary != '' THEN summary
		        ELSE '任务处于阻塞状态，等待处理'
		    END,
		    blocked_since = COALESCE(blocked_since, updated_at, created_at),
		    waiting_on = CASE
		        WHEN waiting_on != '' THEN waiting_on
		        WHEN status = 'waiting_approval' THEN 'user_approval'
		        WHEN status = 'pending_confirm' THEN 'user_confirm'
		        ELSE 'external_dependency'
		    END
		WHERE blocked = 0
		  AND blocker_resolved_at IS NULL
		  AND status IN ('blocked', 'waiting_approval', 'pending_confirm')`)

	_, _ = s.db.Exec(`
		UPDATE tasks
		SET blocked = 1,
		    blocked_reason = CASE
		        WHEN blocked_reason != '' THEN blocked_reason
		        WHEN status = 'waiting_approval' THEN '高危操作等待用户授权确认'
		        WHEN status = 'pending_confirm' THEN '任务已规划完成，等待用户确认后派发执行'
		        ELSE '任务处于阻塞状态，等待处理'
		    END,
		    blocked_since = COALESCE(blocked_since, updated_at, created_at),
		    waiting_on = CASE
		        WHEN waiting_on != '' THEN waiting_on
		        WHEN status = 'waiting_approval' THEN 'user_approval'
		        WHEN status = 'pending_confirm' THEN 'user_confirm'
		        ELSE 'external_dependency'
		    END
		WHERE blocked = 0
		  AND blocker_resolved_at IS NULL
		  AND status IN ('blocked', 'waiting_approval', 'pending_confirm')`)

	indexes := []string{
		`CREATE INDEX IF NOT EXISTS idx_tasks_blocked ON tasks(blocked, blocked_since)`,
		`CREATE INDEX IF NOT EXISTS idx_subtasks_blocked ON subtasks(blocked, blocked_since)`,
		`CREATE INDEX IF NOT EXISTS idx_session_blockers_active ON session_blockers(resolved, blocked_since)`,
	}
	for _, stmt := range indexes {
		_, _ = s.db.Exec(stmt)
	}
	return nil
}

// MarkSubTaskBlocked persists a blocked state on a subtask (preserving original blocked_since
// if already blocked unless explicitly overridden) and propagates blocked metadata to its parent task.
// Returns (updatedSubTask, newlyBlocked, error).
func (s *Store) MarkSubTaskBlocked(subTaskID, nextStatus, reason, waitingOn string, blockedSince int64) (model.SubTask, bool, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, false, err
	}
	now := model.NowUnix()
	if blockedSince <= 0 {
		if st.Blocked && st.BlockedSince != nil && *st.BlockedSince > 0 {
			blockedSince = *st.BlockedSince
		} else {
			blockedSince = now
		}
	} else if st.Blocked && st.BlockedSince != nil && *st.BlockedSince > 0 && *st.BlockedSince < blockedSince {
		blockedSince = *st.BlockedSince
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "任务处于阻塞状态，等待你处理"
	}
	waitingOn = strings.TrimSpace(waitingOn)
	if waitingOn == "" {
		waitingOn = protocol.WaitingOnExternalDependency
	}
	newlyBlocked := !st.Blocked || st.WaitingOn != waitingOn || st.BlockedReason != reason

	if strings.TrimSpace(nextStatus) != "" {
		_, err = s.db.Exec(`
			UPDATE subtasks
			SET status = ?, blocked = 1, blocked_reason = ?, blocked_since = ?, waiting_on = ?, blocker_resolved_at = NULL, updated_at = ?
			WHERE id = ?`,
			nextStatus, reason, blockedSince, waitingOn, now, subTaskID,
		)
	} else {
		_, err = s.db.Exec(`
			UPDATE subtasks
			SET blocked = 1, blocked_reason = ?, blocked_since = ?, waiting_on = ?, blocker_resolved_at = NULL, updated_at = ?
			WHERE id = ?`,
			reason, blockedSince, waitingOn, now, subTaskID,
		)
	}
	if err != nil {
		return model.SubTask{}, false, err
	}
	_ = s.recomputeTaskStatus(st.TaskID)
	updated, err := s.GetSubTask(subTaskID)
	return updated, newlyBlocked, err
}

// ClearSubTaskBlocked clears blocked fields on a subtask and recomputes parent task state.
func (s *Store) ClearSubTaskBlocked(subTaskID string) (model.SubTask, error) {
	st, err := s.GetSubTask(subTaskID)
	if err != nil {
		return model.SubTask{}, err
	}
	now := model.NowUnix()
	_, err = s.db.Exec(`
		UPDATE subtasks
		SET blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ?
		WHERE id = ?`,
		now, subTaskID,
	)
	if err != nil {
		return model.SubTask{}, err
	}
	_ = s.ClearBlockerNotificationState(subTaskID)
	_ = s.recomputeTaskStatus(st.TaskID)
	return s.GetSubTask(subTaskID)
}

// MarkTaskBlocked marks a task (and if it has no subtasks, the task directly) as blocked.
func (s *Store) MarkTaskBlocked(taskID, reason, waitingOn string, blockedSince int64) (model.Task, bool, error) {
	t, err := s.GetTask(taskID)
	if err != nil {
		return model.Task{}, false, err
	}
	now := model.NowUnix()
	if blockedSince <= 0 {
		if t.Blocked && t.BlockedSince != nil && *t.BlockedSince > 0 {
			blockedSince = *t.BlockedSince
		} else {
			blockedSince = now
		}
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "任务处于阻塞状态，等待你处理"
	}
	waitingOn = strings.TrimSpace(waitingOn)
	if waitingOn == "" {
		waitingOn = protocol.WaitingOnUserConfirm
	}
	newlyBlocked := !t.Blocked || t.WaitingOn != waitingOn || t.BlockedReason != reason
	_, err = s.db.Exec(`
		UPDATE tasks
		SET blocked = 1, blocked_reason = ?, blocked_since = ?, waiting_on = ?, blocker_resolved_at = NULL, updated_at = ?
		WHERE id = ?`,
		reason, blockedSince, waitingOn, now, taskID,
	)
	if err != nil {
		return model.Task{}, false, err
	}
	updated, err := s.GetTask(taskID)
	return updated, newlyBlocked, err
}

// CountFailedRunsBySubTask returns how many failed run attempts exist for subTaskID.
func (s *Store) CountFailedRunsBySubTask(subTaskID string) int {
	var cnt int
	_ = s.db.QueryRow(`SELECT COUNT(1) FROM runs WHERE subtask_id = ? AND status = ?`, subTaskID, protocol.StatusFailed).Scan(&cnt)
	return cnt
}

// TouchSubTaskProgress records live progress on a running subtask (e.g. on run.log).
// If the subtask was previously flagged for heartbeat_timeout, it automatically clears the timeout blocker.
func (s *Store) TouchSubTaskProgress(runID, subTaskID string) (*model.SubTask, bool) {
	if strings.TrimSpace(subTaskID) == "" && strings.TrimSpace(runID) != "" {
		_ = s.db.QueryRow(`SELECT subtask_id FROM runs WHERE id = ?`, runID).Scan(&subTaskID)
	}
	if strings.TrimSpace(subTaskID) == "" {
		return nil, false
	}
	now := model.NowUnix()
	var wasBlocked int
	var waitingOn string
	if err := s.db.QueryRow(`SELECT blocked, waiting_on FROM subtasks WHERE id = ?`, subTaskID).Scan(&wasBlocked, &waitingOn); err != nil {
		return nil, false
	}
	if wasBlocked == 1 && waitingOn == protocol.WaitingOnHeartbeatTimeout {
		_, _ = s.db.Exec(`
			UPDATE subtasks
			SET last_progress_at = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '', updated_at = ?
			WHERE id = ?`, now, now, subTaskID)
		_ = s.ClearBlockerNotificationState(subTaskID)
		if st, err := s.GetSubTask(subTaskID); err == nil {
			_ = s.recomputeTaskStatus(st.TaskID)
			return &st, true
		}
		return nil, false
	}
	_, _ = s.db.Exec(`UPDATE subtasks SET last_progress_at = ? WHERE id = ?`, now, subTaskID)
	return nil, false
}

// MarkStaleRunningSubTasksBlocked flags running subtasks that have produced no progress/logs
// since staleBeforeUnix as blocked (waiting_on = heartbeat_timeout).
func (s *Store) MarkStaleRunningSubTasksBlocked(staleBeforeUnix int64, stallMinutes int) ([]model.SubTask, error) {
	if stallMinutes <= 0 {
		stallMinutes = 10
	}
	rows, err := s.db.Query(`
		SELECT id, task_id, COALESCE(last_progress_at, updated_at, created_at)
		FROM subtasks
		WHERE status = ?
		  AND blocked = 0
		  AND COALESCE(last_progress_at, updated_at, created_at) <= ?
		  AND (blocker_resolved_at IS NULL OR blocker_resolved_at < COALESCE(last_progress_at, updated_at, created_at))`,
		protocol.StatusRunning, staleBeforeUnix,
	)
	if err != nil {
		return nil, err
	}
	type staleRow struct {
		subID    string
		taskID   string
		lastProg int64
	}
	var list []staleRow
	for rows.Next() {
		var r staleRow
		if err := rows.Scan(&r.subID, &r.taskID, &r.lastProg); err == nil {
			list = append(list, r)
		}
	}
	rows.Close()
	if len(list) == 0 {
		return nil, nil
	}

	now := model.NowUnix()
	out := make([]model.SubTask, 0, len(list))
	for _, item := range list {
		elapsedMins := (now - item.lastProg) / 60
		if elapsedMins < int64(stallMinutes) {
			elapsedMins = int64(stallMinutes)
		}
		reason := fmt.Sprintf("任务已超过 %d 分钟无新进展或日志输出（心跳/进度超时）", elapsedMins)
		st, newly, err := s.MarkSubTaskBlocked(item.subID, "", reason, protocol.WaitingOnHeartbeatTimeout, now)
		if err == nil && newly {
			out = append(out, st)
		}
	}
	return out, nil
}

// MarkNodeActiveSubTasksBlocked marks currently running/dispatched subtasks on a node as blocked
// (for example when the node drops offline or times out heartbeats mid-run).
func (s *Store) MarkNodeActiveSubTasksBlocked(nodeID, reason, waitingOn string) ([]model.SubTask, error) {
	rows, err := s.db.Query(`
		SELECT id FROM subtasks
		WHERE node_id = ? AND status IN ('running', 'dispatched') AND blocked = 0`,
		nodeID,
	)
	if err != nil {
		return nil, err
	}
	var subIDs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			subIDs = append(subIDs, id)
		}
	}
	rows.Close()
	if len(subIDs) == 0 {
		return nil, nil
	}
	now := model.NowUnix()
	out := make([]model.SubTask, 0, len(subIDs))
	for _, sid := range subIDs {
		st, newly, err := s.MarkSubTaskBlocked(sid, "", reason, waitingOn, now)
		if err == nil && newly {
			out = append(out, st)
		}
	}
	return out, nil
}

func makeSessionBlockerID(nodeID, convID string) string {
	safeConv := strings.ReplaceAll(strings.TrimSpace(convID), "/", "_")
	return "sess_" + strings.TrimSpace(nodeID) + "_" + safeConv
}

// SyncLocalSessionBlockers persists real blocked local IDE agent sessions (Antigravity / Codex / Claude)
// reported in node heartbeats, while respecting manual user resolutions until the session advances.
func (s *Store) SyncLocalSessionBlockers(nodeID string, agents []protocol.LocalAgentTask, nowUnix int64, stallThresholdSec int64) ([]model.BlockerItem, bool, error) {
	if nowUnix <= 0 {
		nowUnix = model.NowUnix()
	}
	if stallThresholdSec <= 0 {
		stallThresholdSec = 15 * 60
	}

	activeIDs := make(map[string]bool)
	newlyBlocked := make([]model.BlockerItem, 0)
	changed := false

	for _, ag := range agents {
		if strings.TrimSpace(ag.ID) == "" {
			continue
		}
		isBlocked := ag.Blocked
		waitingOn := strings.TrimSpace(ag.WaitingOn)
		reason := strings.TrimSpace(ag.BlockedReason)
		blockedSince := ag.BlockedSince
		if !isBlocked {
			isBlocked, waitingOn, reason, blockedSince = protocol.DetectLocalAgentBlocker(ag.Status, ag.Summary, ag.UpdatedAt, nowUnix, stallThresholdSec)
		}
		if !isBlocked {
			continue
		}
		if blockedSince <= 0 {
			blockedSince = nowUnix
		}
		if waitingOn == "" {
			waitingOn = protocol.WaitingOnUserConfirm
		}
		if reason == "" {
			reason = "本地 Agent 会话等待处理"
		}

		sbID := makeSessionBlockerID(nodeID, ag.ID)
		activeIDs[sbID] = true

		projName := strings.TrimSpace(ag.Project)
		if projName == "" && strings.TrimSpace(ag.ProjectPath) != "" {
			projName = protocol.ProjectNameFromPath(ag.ProjectPath)
		}
		title := firstNonEmpty(strings.TrimSpace(ag.CleanTitle), strings.TrimSpace(ag.Title), ag.ID)
		lastSummary := strings.TrimSpace(ag.Summary)

		var existingResolved int
		var existingBlockedSince int64
		var resolvedUpdatedAt int64
		var resolvedStepCount int
		var existingReason string
		err := s.db.QueryRow(`
			SELECT resolved, blocked_since, resolved_source_updated_at, resolved_source_step_count, blocked_reason
			FROM session_blockers WHERE id = ?`, sbID).Scan(
			&existingResolved, &existingBlockedSince, &resolvedUpdatedAt, &resolvedStepCount, &existingReason,
		)
		if errors.Is(err, sql.ErrNoRows) {
			_, insErr := s.db.Exec(`
				INSERT INTO session_blockers (
					id, node_id, conversation_id, agent_tool, project_name, project_path, session_title,
					blocked_reason, waiting_on, last_step_summary, blocked_since, source_updated_at, source_step_count,
					resolved, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?)`,
				sbID, nodeID, ag.ID, ag.Agent, projName, ag.ProjectPath, title,
				reason, waitingOn, lastSummary, blockedSince, ag.UpdatedAt, ag.StepCount, nowUnix,
			)
			if insErr == nil {
				changed = true
				if item, gErr := s.GetBlockerByID(sbID, nowUnix); gErr == nil {
					newlyBlocked = append(newlyBlocked, item)
				}
			}
			continue
		}
		if err != nil {
			continue
		}

		if existingResolved == 1 {
			// Stay resolved until the local session actually advances (new step or newer update timestamp)
			if ag.UpdatedAt <= resolvedUpdatedAt && ag.StepCount <= resolvedStepCount {
				continue
			}
			// Session progressed and became blocked again -> reopen blocker
			_, _ = s.db.Exec(`
				UPDATE session_blockers
				SET project_name = ?, project_path = ?, session_title = ?, blocked_reason = ?, waiting_on = ?,
				    last_step_summary = ?, blocked_since = ?, source_updated_at = ?, source_step_count = ?,
				    resolved = 0, resolved_at = NULL, updated_at = ?
				WHERE id = ?`,
				projName, ag.ProjectPath, title, reason, waitingOn, lastSummary, blockedSince, ag.UpdatedAt, ag.StepCount, nowUnix, sbID,
			)
			changed = true
			if item, gErr := s.GetBlockerByID(sbID, nowUnix); gErr == nil {
				newlyBlocked = append(newlyBlocked, item)
			}
			continue
		}

		// Already active blocker: preserve original blocked_since and update live metadata
		keepSince := existingBlockedSince
		if keepSince <= 0 {
			keepSince = blockedSince
		}
		if existingReason != reason {
			changed = true
		}
		_, _ = s.db.Exec(`
			UPDATE session_blockers
			SET project_name = ?, project_path = ?, session_title = ?, blocked_reason = ?, waiting_on = ?,
			    last_step_summary = ?, blocked_since = ?, source_updated_at = ?, source_step_count = ?, updated_at = ?
			WHERE id = ?`,
			projName, ag.ProjectPath, title, reason, waitingOn, lastSummary, keepSince, ag.UpdatedAt, ag.StepCount, nowUnix, sbID,
		)
	}

	// Auto-resolve previously active local session blockers on this node that are no longer blocked
	rows, err := s.db.Query(`SELECT id FROM session_blockers WHERE node_id = ? AND resolved = 0`, nodeID)
	if err == nil {
		var toResolve []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil && !activeIDs[id] {
				toResolve = append(toResolve, id)
			}
		}
		rows.Close()
		for _, id := range toResolve {
			_, _ = s.db.Exec(`UPDATE session_blockers SET resolved = 1, resolved_at = ?, updated_at = ? WHERE id = ?`, nowUnix, nowUnix, id)
			_ = s.ClearBlockerNotificationState(id)
			changed = true
		}
	}

	return newlyBlocked, changed, nil
}

// extractLastStepSummary picks the most informative recent progress line from subtask summary,
// latest run log tail, or latest thread message.
func (s *Store) extractLastStepSummary(sub model.SubTask, task model.Task) string {
	if sVal := strings.TrimSpace(sub.DisplaySummary); sVal != "" {
		return sVal
	}
	if sVal := strings.TrimSpace(sub.Summary); sVal != "" {
		return protocol.CleanTaskSummary(sVal, firstNonEmpty(task.CleanTitle, task.Title), task.ProjectName, firstNonEmpty(sub.WorkingDir, task.ProjectPath), 140)
	}
	if sub.LatestRunID != "" {
		var runSum, logText string
		if err := s.db.QueryRow(`SELECT summary, log_text FROM runs WHERE id = ?`, sub.LatestRunID).Scan(&runSum, &logText); err == nil {
			if strings.TrimSpace(runSum) != "" {
				return protocol.CleanTaskSummary(runSum, firstNonEmpty(task.CleanTitle, task.Title), task.ProjectName, sub.WorkingDir, 140)
			}
			if strings.TrimSpace(logText) != "" {
				prog := protocol.ParseRunProgress(logText)
				if strings.TrimSpace(prog.CurrentAction) != "" {
					return strings.TrimSpace(prog.CurrentAction)
				}
				lines := strings.Split(strings.ReplaceAll(logText, "\r\n", "\n"), "\n")
				for i := len(lines) - 1; i >= 0; i-- {
					t := strings.TrimSpace(lines[i])
					if t != "" {
						return protocol.CleanTaskSummary(t, firstNonEmpty(task.CleanTitle, task.Title), task.ProjectName, sub.WorkingDir, 140)
					}
				}
			}
		}
	}
	if sub.ID != "" {
		var content string
		if err := s.db.QueryRow(`SELECT content FROM thread_messages WHERE subtask_id = ? AND msg_type != 'artifact' ORDER BY created_at DESC LIMIT 1`, sub.ID).Scan(&content); err == nil && strings.TrimSpace(content) != "" {
			return protocol.CleanTaskSummary(content, firstNonEmpty(task.CleanTitle, task.Title), task.ProjectName, sub.WorkingDir, 140)
		}
	}
	if strings.TrimSpace(task.DisplaySummary) != "" {
		return strings.TrimSpace(task.DisplaySummary)
	}
	return protocol.CleanTaskSummary(task.Description, firstNonEmpty(task.CleanTitle, task.Title), task.ProjectName, task.ProjectPath, 140)
}

func (s *Store) pendingApprovalBySubTask() map[string]model.Approval {
	out := make(map[string]model.Approval)
	aprs, err := s.ListApprovals("pending")
	if err != nil {
		return out
	}
	for _, a := range aprs {
		if a.SubTaskID != "" {
			if _, exists := out[a.SubTaskID]; !exists {
				out[a.SubTaskID] = a
			}
		}
	}
	return out
}

// ListBlockers returns all currently unresolved blockers across tasks, subtasks, and local IDE sessions,
// ordered by blocked duration descending (longest blocked first).
func (s *Store) ListBlockers(nowUnix int64) ([]model.BlockerItem, error) {
	if nowUnix <= 0 {
		nowUnix = model.NowUnix()
	}
	tasks, err := s.ListTasks("all", "all")
	if err != nil {
		return nil, err
	}
	pendingAprs := s.pendingApprovalBySubTask()

	items := make([]model.BlockerItem, 0)
	coveredConvIDs := make(map[string]bool)

	for _, t := range tasks {
		if t.Status == protocol.StatusDone || t.Status == protocol.StatusCancelled {
			continue
		}
		projName := strings.TrimSpace(t.ProjectName)
		if projName == "" {
			projName = "未归类项目"
		}
		sessionTitle := firstNonEmpty(strings.TrimSpace(t.CleanTitle), strings.TrimSpace(t.Title), "未命名任务")

		// Case A: whole task awaiting initial dispatch confirmation -> emit one task-level blocker
		if t.Blocked && t.Status == protocol.StatusPendingConfirm {
			since := t.CreatedAt
			if t.BlockedSince != nil && *t.BlockedSince > 0 {
				since = *t.BlockedSince
			}
			dur := nowUnix - since
			if dur < 0 {
				dur = 0
			}
			var sub0 model.SubTask
			if len(t.SubTasks) > 0 {
				sub0 = t.SubTasks[0]
				if sub0.ConversationID != "" {
					coveredConvIDs[sub0.ConversationID] = true
				}
			}
			waitingOn := firstNonEmpty(t.WaitingOn, protocol.WaitingOnUserConfirm)
			reason := firstNonEmpty(t.BlockedReason, "任务已规划完成，等待用户确认后派发执行")
			lastStep := s.extractLastStepSummary(sub0, t)
			if lastStep == "" {
				lastStep = reason
			}
			items = append(items, model.BlockerItem{
				ID:                     t.ID,
				Kind:                   "task",
				TaskID:                 t.ID,
				SubTaskID:              sub0.ID,
				NodeID:                 sub0.NodeID,
				NodeName:               sub0.NodeName,
				ConversationID:         sub0.ConversationID,
				AgentTool:              firstNonEmpty(sub0.AgentTool, t.AgentTool),
				ProjectName:            projName,
				ProjectPath:            firstNonEmpty(t.ProjectPath, sub0.WorkingDir),
				SessionTitle:           sessionTitle,
				Status:                 t.Status,
				Blocked:                true,
				BlockedReason:          reason,
				BlockedSince:           since,
				BlockedDurationSeconds: dur,
				BlockedDurationText:    protocol.FormatBlockedDuration(dur),
				WaitingOn:              waitingOn,
				WaitingOnLabel:         protocol.WaitingOnLabel(waitingOn),
				LastStepSummary:        lastStep,
				UpdatedAt:              t.UpdatedAt,
			})
			continue
		}

		// Case B: blocked subtasks
		emittedSub := false
		for _, st := range t.SubTasks {
			if st.Status == protocol.StatusDone || st.Status == protocol.StatusCancelled {
				continue
			}
			if !st.Blocked {
				continue
			}
			emittedSub = true
			if st.ConversationID != "" {
				coveredConvIDs[st.ConversationID] = true
			}
			since := st.UpdatedAt
			if st.BlockedSince != nil && *st.BlockedSince > 0 {
				since = *st.BlockedSince
			}
			dur := nowUnix - since
			if dur < 0 {
				dur = 0
			}
			stProj := projName
			if stProj == "未归类项目" && strings.TrimSpace(st.WorkingDir) != "" {
				if p := protocol.ProjectNameFromPath(st.WorkingDir); p != "" {
					stProj = p
				}
			}
			stTitle := sessionTitle
			if len(t.SubTasks) > 1 && strings.TrimSpace(st.Title) != "" && st.Title != t.Title {
				stTitle = st.Title
			}
			waitingOn := firstNonEmpty(st.WaitingOn, protocol.WaitingOnExternalDependency)
			reason := firstNonEmpty(st.BlockedReason, st.Summary, "任务处于阻塞状态，等待处理")
			aprID := ""
			if apr, ok := pendingAprs[st.ID]; ok {
				aprID = apr.ID
			}
			lastStep := s.extractLastStepSummary(st, t)
			if lastStep == "" {
				lastStep = reason
			}
			items = append(items, model.BlockerItem{
				ID:                     st.ID,
				Kind:                   "subtask",
				TaskID:                 t.ID,
				SubTaskID:              st.ID,
				NodeID:                 st.NodeID,
				NodeName:               st.NodeName,
				ConversationID:         st.ConversationID,
				AgentTool:              firstNonEmpty(st.AgentTool, t.AgentTool),
				ApprovalID:             aprID,
				ProjectName:            stProj,
				ProjectPath:            firstNonEmpty(st.WorkingDir, t.ProjectPath),
				SessionTitle:           stTitle,
				Status:                 st.Status,
				Blocked:                true,
				BlockedReason:          reason,
				BlockedSince:           since,
				BlockedDurationSeconds: dur,
				BlockedDurationText:    protocol.FormatBlockedDuration(dur),
				WaitingOn:              waitingOn,
				WaitingOnLabel:         protocol.WaitingOnLabel(waitingOn),
				LastStepSummary:        lastStep,
				UpdatedAt:              st.UpdatedAt,
			})
		}

		// Case C: task itself is blocked without blocked subtasks (e.g. manual task or direct task block)
		if t.Blocked && !emittedSub {
			since := t.UpdatedAt
			if t.BlockedSince != nil && *t.BlockedSince > 0 {
				since = *t.BlockedSince
			}
			dur := nowUnix - since
			if dur < 0 {
				dur = 0
			}
			var sub0 model.SubTask
			if len(t.SubTasks) > 0 {
				sub0 = t.SubTasks[0]
			}
			waitingOn := firstNonEmpty(t.WaitingOn, protocol.WaitingOnUserConfirm)
			reason := firstNonEmpty(t.BlockedReason, "任务处于阻塞状态，等待处理")
			lastStep := s.extractLastStepSummary(sub0, t)
			if lastStep == "" {
				lastStep = reason
			}
			items = append(items, model.BlockerItem{
				ID:                     t.ID,
				Kind:                   "task",
				TaskID:                 t.ID,
				SubTaskID:              sub0.ID,
				NodeID:                 sub0.NodeID,
				NodeName:               sub0.NodeName,
				ConversationID:         sub0.ConversationID,
				AgentTool:              firstNonEmpty(sub0.AgentTool, t.AgentTool),
				ProjectName:            projName,
				ProjectPath:            firstNonEmpty(t.ProjectPath, sub0.WorkingDir),
				SessionTitle:           sessionTitle,
				Status:                 t.Status,
				Blocked:                true,
				BlockedReason:          reason,
				BlockedSince:           since,
				BlockedDurationSeconds: dur,
				BlockedDurationText:    protocol.FormatBlockedDuration(dur),
				WaitingOn:              waitingOn,
				WaitingOnLabel:         protocol.WaitingOnLabel(waitingOn),
				LastStepSummary:        lastStep,
				UpdatedAt:              t.UpdatedAt,
			})
		}
	}

	// Case D: unresolved local IDE agent session blockers
	rows, err := s.db.Query(`
		SELECT sb.id, sb.node_id, COALESCE(n.name, sb.node_id), sb.conversation_id, sb.agent_tool,
		       sb.project_name, sb.project_path, sb.session_title, sb.blocked_reason, sb.waiting_on,
		       sb.last_step_summary, sb.blocked_since, sb.updated_at
		FROM session_blockers sb
		LEFT JOIN nodes n ON n.id = sb.node_id
		WHERE sb.resolved = 0`)
	if err == nil {
		for rows.Next() {
			var it model.BlockerItem
			if scanErr := rows.Scan(
				&it.ID, &it.NodeID, &it.NodeName, &it.ConversationID, &it.AgentTool,
				&it.ProjectName, &it.ProjectPath, &it.SessionTitle, &it.BlockedReason, &it.WaitingOn,
				&it.LastStepSummary, &it.BlockedSince, &it.UpdatedAt,
			); scanErr == nil {
				if it.ConversationID != "" && coveredConvIDs[it.ConversationID] {
					continue
				}
				dur := nowUnix - it.BlockedSince
				if dur < 0 {
					dur = 0
				}
				if strings.TrimSpace(it.ProjectName) == "" {
					it.ProjectName = "未归类项目"
				}
				if strings.TrimSpace(it.LastStepSummary) == "" {
					it.LastStepSummary = it.BlockedReason
				}
				it.Kind = "local_session"
				it.Status = protocol.StatusBlocked
				it.Blocked = true
				it.BlockedDurationSeconds = dur
				it.BlockedDurationText = protocol.FormatBlockedDuration(dur)
				it.WaitingOnLabel = protocol.WaitingOnLabel(it.WaitingOn)
				items = append(items, it)
			}
		}
		rows.Close()
	}

	// Sort strictly by blocked duration descending (longest blocked first; earliest blocked_since first)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].BlockedDurationSeconds != items[j].BlockedDurationSeconds {
			return items[i].BlockedDurationSeconds > items[j].BlockedDurationSeconds
		}
		if items[i].BlockedSince != items[j].BlockedSince {
			return items[i].BlockedSince < items[j].BlockedSince
		}
		return items[i].ID < items[j].ID
	})

	return items, nil
}

// GetBlockerByID returns a single active blocker by ID, or ErrNotFound.
func (s *Store) GetBlockerByID(id string, nowUnix int64) (model.BlockerItem, error) {
	items, err := s.ListBlockers(nowUnix)
	if err != nil {
		return model.BlockerItem{}, err
	}
	for _, it := range items {
		if it.ID == id {
			return it, nil
		}
	}
	return model.BlockerItem{}, ErrNotFound
}

// ResolveBlocker marks a blocker (subtask ID, task ID, or local session blocker ID) as resolved.
func (s *Store) ResolveBlocker(id, note string) (kind, taskID, subTaskID, nodeID string, err error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", "", "", "", ErrNotFound
	}
	now := model.NowUnix()
	note = strings.TrimSpace(note)

	// 1. Try subtask
	if st, sErr := s.GetSubTask(id); sErr == nil {
		nextStatus := st.Status
		if st.Status == protocol.StatusBlocked {
			nextStatus = protocol.StatusDone
		}
		_, err = s.db.Exec(`
			UPDATE subtasks
			SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '',
			    blocker_resolved_at = ?, last_progress_at = ?, updated_at = ?
			WHERE id = ?`,
			nextStatus, now, now, now, st.ID,
		)
		if err != nil {
			return "", "", "", "", err
		}
		_ = s.ClearBlockerNotificationState(st.ID)
		_ = s.ClearBlockerNotificationState(st.TaskID)
		msg := "已标记阻塞项为已处理"
		if note != "" {
			msg += "：" + note
		}
		_, _ = s.AddThreadMessage(model.ThreadMessage{
			TaskID:    st.TaskID,
			SubTaskID: st.ID,
			NodeID:    st.NodeID,
			Sender:    "controller",
			MsgType:   "action",
			Content:   msg,
		})
		_ = s.recomputeTaskStatus(st.TaskID)
		return "subtask", st.TaskID, st.ID, st.NodeID, nil
	}

	// 2. Try task
	if t, tErr := s.GetTask(id); tErr == nil {
		tx, bErr := s.db.Begin()
		if bErr != nil {
			return "", "", "", "", bErr
		}
		defer tx.Rollback()

		nextTaskStatus := t.Status
		if t.Status == protocol.StatusBlocked {
			nextTaskStatus = protocol.StatusDone
		}
		_, err = tx.Exec(`
			UPDATE tasks
			SET status = ?, blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '',
			    blocker_resolved_at = ?, updated_at = ?
			WHERE id = ?`,
			nextTaskStatus, now, now, t.ID,
		)
		if err != nil {
			return "", "", "", "", err
		}
		_, err = tx.Exec(`
			UPDATE subtasks
			SET status = CASE WHEN status = 'blocked' THEN 'done' ELSE status END,
			    blocked = 0, blocked_reason = '', blocked_since = NULL, waiting_on = '',
			    blocker_resolved_at = ?, last_progress_at = ?, updated_at = ?
			WHERE task_id = ?`,
			now, now, now, t.ID,
		)
		if err != nil {
			return "", "", "", "", err
		}
		if err = tx.Commit(); err != nil {
			return "", "", "", "", err
		}
		_ = s.ClearBlockerNotificationState(t.ID)
		var firstNode, firstSub string
		for _, st := range t.SubTasks {
			_ = s.ClearBlockerNotificationState(st.ID)
			if firstNode == "" {
				firstNode = st.NodeID
				firstSub = st.ID
			}
		}
		if firstNode != "" {
			msg := "已标记阻塞项为已处理"
			if note != "" {
				msg += "：" + note
			}
			_, _ = s.AddThreadMessage(model.ThreadMessage{
				TaskID:    t.ID,
				SubTaskID: firstSub,
				NodeID:    firstNode,
				Sender:    "controller",
				MsgType:   "action",
				Content:   msg,
			})
		}
		return "task", t.ID, firstSub, firstNode, nil
	}

	// 3. Try local session blocker (by sb.id or conversation_id)
	var sbID, sbNodeID string
	var srcUpdatedAt, srcStepCount int64
	qErr := s.db.QueryRow(`
		SELECT id, node_id, source_updated_at, source_step_count
		FROM session_blockers
		WHERE id = ? OR conversation_id = ?
		LIMIT 1`, id, id,
	).Scan(&sbID, &sbNodeID, &srcUpdatedAt, &srcStepCount)
	if qErr == nil {
		_, err = s.db.Exec(`
			UPDATE session_blockers
			SET resolved = 1, resolved_at = ?, resolved_source_updated_at = ?, resolved_source_step_count = ?, updated_at = ?
			WHERE id = ?`,
			now, srcUpdatedAt, srcStepCount, now, sbID,
		)
		if err != nil {
			return "", "", "", "", err
		}
		_ = s.ClearBlockerNotificationState(sbID)
		return "local_session", "", "", sbNodeID, nil
	}

	return "", "", "", "", ErrNotFound
}

// ListResolvedBlockerSets returns IDs of tasks, subtasks, and local sessions (nodeID:convID)
// that have been explicitly marked resolved via ResolveBlocker and have not re-entered a blocked state.
func (s *Store) ListResolvedBlockerSets() (tasks map[string]bool, subtasks map[string]bool, localConvs map[string]bool) {
	tasks = make(map[string]bool)
	subtasks = make(map[string]bool)
	localConvs = make(map[string]bool)

	if rows, err := s.db.Query(`SELECT id FROM tasks WHERE blocked = 0 AND blocker_resolved_at IS NOT NULL`); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil && id != "" {
				tasks[id] = true
			}
		}
		rows.Close()
	}
	if rows, err := s.db.Query(`SELECT id FROM subtasks WHERE blocked = 0 AND blocker_resolved_at IS NOT NULL`); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil && id != "" {
				subtasks[id] = true
			}
		}
		rows.Close()
	}
	if rows, err := s.db.Query(`SELECT node_id, conversation_id FROM session_blockers WHERE resolved = 1`); err == nil {
		for rows.Next() {
			var nid, cid string
			if rows.Scan(&nid, &cid) == nil && nid != "" && cid != "" {
				localConvs[nid+":"+cid] = true
			}
		}
		rows.Close()
	}
	return tasks, subtasks, localConvs
}

// --- Blocker Notification Settings & Dedup State ---

func (s *Store) GetNotificationSettings() model.NotificationSettings {
	enabled := true
	if rawEnv := strings.ToLower(strings.TrimSpace(os.Getenv("VISOR_BLOCKER_NOTIFY"))); rawEnv != "" {
		if rawEnv == "0" || rawEnv == "false" || rawEnv == "off" || rawEnv == "no" {
			enabled = false
		}
	}
	cfg := model.NotificationSettings{
		Enabled:         enabled,
		CooldownMinutes: 30,
	}
	var raw string
	if err := s.db.QueryRow(`SELECT value FROM settings WHERE key = 'notification_config'`).Scan(&raw); err == nil && raw != "" {
		var saved model.NotificationSettings
		if json.Unmarshal([]byte(raw), &saved) == nil {
			cfg.Enabled = saved.Enabled
			if saved.CooldownMinutes > 0 {
				cfg.CooldownMinutes = saved.CooldownMinutes
			}
		}
	}
	return cfg
}

func (s *Store) SaveNotificationSettings(in model.NotificationSettings) (model.NotificationSettings, error) {
	cooldown := in.CooldownMinutes
	if cooldown <= 0 {
		cooldown = 30
	}
	if cooldown > 1440 {
		cooldown = 1440
	}
	next := model.NotificationSettings{
		Enabled:         in.Enabled,
		CooldownMinutes: cooldown,
	}
	raw, _ := json.Marshal(next)
	_, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES ('notification_config', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	if err != nil {
		return model.NotificationSettings{}, err
	}
	return next, nil
}

func (s *Store) GetBlockerNotificationState(blockerID string) (lastNotifiedAt int64, notifyCount int, exists bool) {
	err := s.db.QueryRow(
		`SELECT last_notified_at, notify_count FROM blocker_notifications WHERE blocker_id = ?`,
		blockerID,
	).Scan(&lastNotifiedAt, &notifyCount)
	if err != nil {
		return 0, 0, false
	}
	return lastNotifiedAt, notifyCount, true
}

func (s *Store) RecordBlockerNotified(blockerID, reason string, notifiedAt int64) error {
	if notifiedAt <= 0 {
		notifiedAt = model.NowUnix()
	}
	_, err := s.db.Exec(`
		INSERT INTO blocker_notifications (blocker_id, last_notified_at, notify_count, last_reason)
		VALUES (?, ?, 1, ?)
		ON CONFLICT(blocker_id) DO UPDATE SET
			last_notified_at = excluded.last_notified_at,
			notify_count = blocker_notifications.notify_count + 1,
			last_reason = excluded.last_reason`,
		blockerID, notifiedAt, reason,
	)
	return err
}

func (s *Store) ClearBlockerNotificationState(blockerID string) error {
	_, err := s.db.Exec(`DELETE FROM blocker_notifications WHERE blocker_id = ?`, blockerID)
	return err
}
