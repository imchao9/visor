package api

import (
	"net/http"
	"sort"
	"strings"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type attentionCounts struct {
	Total int `json:"total"`
	P0    int `json:"p0"`
	P1    int `json:"p1"`
	P2    int `json:"p2"`
}

type attentionResponse struct {
	Items       []protocol.AttentionItem `json:"items"`
	Counts      attentionCounts          `json:"counts"`
	GeneratedAt int64                    `json:"generated_at"`
}

func persistedBlockerFallback(blocked bool, reason, waitingOn string, since *int64, fallbackTS int64) protocol.BlockerState {
	if !blocked {
		return protocol.BlockerState{}
	}
	bs := fallbackTS
	if since != nil && *since > 0 {
		bs = *since
	}
	bType := protocol.BlockerRetryFailed
	prio := protocol.BlockerPriorityP1
	action := "打开详情查看阻塞原因并决定重试或调整指令"
	switch strings.TrimSpace(waitingOn) {
	case protocol.WaitingOnUserApproval:
		bType = protocol.BlockerWaitingApproval
		prio = protocol.BlockerPriorityP0
		action = "请确认风险后点击「允许」继续或「拒绝」中止"
	case protocol.WaitingOnUserConfirm:
		bType = protocol.BlockerPendingConfirm
		prio = protocol.BlockerPriorityP1
		action = "打开任务确认方案或点击「立即派发」继续"
	case protocol.WaitingOnUserInput:
		bType = protocol.BlockerWaitingInput
		prio = protocol.BlockerPriorityP1
		action = "进入会话补充所需信息或手动完成前置步骤"
	case protocol.WaitingOnHeartbeatTimeout:
		bType = protocol.BlockerStalled
		prio = protocol.BlockerPriorityP1
		action = "打开执行日志检查是否卡住，必要时取消并重试"
	case protocol.WaitingOnRetryExhausted:
		bType = protocol.BlockerRetryFailed
		prio = protocol.BlockerPriorityP1
		action = "查看错误日志排查根因，调整方案或补充说明后重试"
	case protocol.WaitingOnExternalDependency:
		bType = protocol.BlockerMissingAuth
		prio = protocol.BlockerPriorityP0
		action = "检查 API Key、登录态或环境依赖后点击重试"
	}
	r := strings.TrimSpace(reason)
	if r == "" {
		r = "任务处于阻塞状态，等待你处理"
	}
	return protocol.BlockerState{
		IsBlocked:       true,
		BlockedType:     bType,
		BlockedPriority: prio,
		BlockedReason:   r,
		ActionRequired:  action,
		BlockedSince:    bs,
	}
}

func applyBlockerToSubTask(st *model.SubTask, b protocol.BlockerState) {
	if st == nil {
		return
	}
	if !b.IsBlocked {
		st.IsBlocked = false
		return
	}
	st.IsBlocked = true
	st.Blocked = true
	st.BlockedType = b.BlockedType
	st.BlockedPriority = b.BlockedPriority
	if strings.TrimSpace(b.BlockedReason) != "" {
		st.BlockedReason = b.BlockedReason
	}
	st.ActionRequired = b.ActionRequired
	if b.BlockedSince > 0 {
		if st.BlockedSince == nil || *st.BlockedSince <= 0 || b.BlockedSince < *st.BlockedSince {
			since := b.BlockedSince
			st.BlockedSince = &since
		}
	}
	if strings.TrimSpace(st.WaitingOn) == "" {
		st.WaitingOn = protocol.WaitingOnForBlockedType(b.BlockedType)
	}
}

func applyBlockerToTask(t *model.Task, b protocol.BlockerState) {
	if t == nil {
		return
	}
	if !b.IsBlocked {
		t.IsBlocked = false
		return
	}
	t.IsBlocked = true
	t.Blocked = true
	t.BlockedType = b.BlockedType
	t.BlockedPriority = b.BlockedPriority
	if strings.TrimSpace(b.BlockedReason) != "" {
		t.BlockedReason = b.BlockedReason
	}
	t.ActionRequired = b.ActionRequired
	if b.BlockedSince > 0 {
		if t.BlockedSince == nil || *t.BlockedSince <= 0 || b.BlockedSince < *t.BlockedSince {
			since := b.BlockedSince
			t.BlockedSince = &since
		}
	}
	if strings.TrimSpace(t.WaitingOn) == "" {
		t.WaitingOn = protocol.WaitingOnForBlockedType(b.BlockedType)
	}
}

func (s *Server) pendingApprovalMaps() (bySub map[string]model.Approval, byTask map[string]model.Approval, all []model.Approval) {
	bySub = make(map[string]model.Approval)
	byTask = make(map[string]model.Approval)
	aprs, err := s.store.ListApprovals("pending")
	if err != nil {
		return bySub, byTask, nil
	}
	for _, a := range aprs {
		if a.SubTaskID != "" {
			if _, ok := bySub[a.SubTaskID]; !ok {
				bySub[a.SubTaskID] = a
			}
		}
		if a.TaskID != "" {
			if _, ok := byTask[a.TaskID]; !ok {
				byTask[a.TaskID] = a
			}
		}
	}
	return bySub, byTask, aprs
}

func (s *Server) enrichTaskBlockerWithMaps(t *model.Task, bySub, byTask map[string]model.Approval, resolvedTasks, resolvedSubs map[string]bool, now int64) {
	if t == nil || t.Kind == protocol.TaskKindManual {
		return
	}
	if t.Status == protocol.StatusDone || t.Status == protocol.StatusCancelled {
		t.IsBlocked = false
		return
	}
	if resolvedTasks[t.ID] && !t.Blocked {
		t.IsBlocked = false
		for i := range t.SubTasks {
			t.SubTasks[i].IsBlocked = false
		}
		return
	}

	var bestTaskBlocker protocol.BlockerState
	for i := range t.SubTasks {
		st := &t.SubTasks[i]
		if resolvedSubs[st.ID] && !st.Blocked {
			st.IsBlocked = false
			continue
		}
		apr, hasApr := bySub[st.ID]
		if !hasApr && len(t.SubTasks) == 1 {
			apr, hasApr = byTask[t.ID]
		}
		nodeOffline := st.NodeID != "" && !s.hub.IsNodeOnline(st.NodeID)
		evaluated := protocol.EvaluateSubTaskBlocker(protocol.SubTaskBlockerInput{
			TaskStatus:          t.Status,
			SubTaskStatus:       st.Status,
			Summary:             firstNonEmptyStr(st.Summary, st.DisplaySummary),
			LiveActivity:        st.LiveActivity,
			AttemptCount:        st.AttemptCount,
			HasPendingApproval:  hasApr,
			ApprovalDescription: apr.Description,
			ApprovalCommand:     apr.CommandPreview,
			ApprovalCreatedAt:   apr.CreatedAt,
			NodeName:            st.NodeName,
			NodeOffline:         nodeOffline,
			CreatedAt:           st.CreatedAt,
			UpdatedAt:           st.UpdatedAt,
			LiveUpdatedAt:       st.LiveUpdatedAt,
			NowUnix:             now,
		})
		persisted := persistedBlockerFallback(st.Blocked, st.BlockedReason, st.WaitingOn, st.BlockedSince, st.UpdatedAt)
		combined := evaluated
		if !combined.IsBlocked && persisted.IsBlocked {
			combined = persisted
		} else if combined.IsBlocked && persisted.IsBlocked {
			// Preserve earliest known blocked timestamp from persisted DB state
			if persisted.BlockedSince > 0 && (combined.BlockedSince == 0 || persisted.BlockedSince < combined.BlockedSince) {
				combined.BlockedSince = persisted.BlockedSince
			}
		}
		applyBlockerToSubTask(st, combined)
		bestTaskBlocker = protocol.PickHigherPriorityBlocker(bestTaskBlocker, combined)
	}

	// Task-level fallback (e.g. pending_confirm or task with no subtasks)
	allSubResolved := len(t.SubTasks) > 0
	for i := range t.SubTasks {
		if !resolvedSubs[t.SubTasks[i].ID] || t.SubTasks[i].Blocked {
			allSubResolved = false
			break
		}
	}
	if !bestTaskBlocker.IsBlocked && !allSubResolved {
		apr, hasApr := byTask[t.ID]
		taskEval := protocol.EvaluateSubTaskBlocker(protocol.SubTaskBlockerInput{
			TaskStatus:          t.Status,
			SubTaskStatus:       t.Status,
			Summary:             firstNonEmptyStr(t.DisplaySummary, t.Description),
			HasPendingApproval:  hasApr,
			ApprovalDescription: apr.Description,
			ApprovalCommand:     apr.CommandPreview,
			ApprovalCreatedAt:   apr.CreatedAt,
			CreatedAt:           t.CreatedAt,
			UpdatedAt:           t.UpdatedAt,
			NowUnix:             now,
		})
		persisted := persistedBlockerFallback(t.Blocked, t.BlockedReason, t.WaitingOn, t.BlockedSince, t.UpdatedAt)
		bestTaskBlocker = taskEval
		if !bestTaskBlocker.IsBlocked && persisted.IsBlocked {
			bestTaskBlocker = persisted
		}
	}

	applyBlockerToTask(t, bestTaskBlocker)
}

func (s *Server) enrichTasksWithBlockers(tasks []model.Task) {
	if len(tasks) == 0 {
		return
	}
	now := model.NowUnix()
	bySub, byTask, _ := s.pendingApprovalMaps()
	resolvedTasks, resolvedSubs, _ := s.store.ListResolvedBlockerSets()
	for i := range tasks {
		s.enrichTaskBlockerWithMaps(&tasks[i], bySub, byTask, resolvedTasks, resolvedSubs, now)
	}
}

func (s *Server) enrichSingleTaskWithBlockers(task *model.Task) {
	if task == nil {
		return
	}
	now := model.NowUnix()
	bySub, byTask, _ := s.pendingApprovalMaps()
	resolvedTasks, resolvedSubs, _ := s.store.ListResolvedBlockerSets()
	s.enrichTaskBlockerWithMaps(task, bySub, byTask, resolvedTasks, resolvedSubs, now)
}

func (s *Server) handleGetAttention(w http.ResponseWriter, r *http.Request) {
	now := model.NowUnix()
	bySub, byTask, allApprovals := s.pendingApprovalMaps()
	resolvedTasks, resolvedSubs, resolvedConvs := s.store.ListResolvedBlockerSets()

	tasks, err := s.store.ListTasks("all", "all")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichTasks(tasks)
	for i := range tasks {
		s.enrichTaskBlockerWithMaps(&tasks[i], bySub, byTask, resolvedTasks, resolvedSubs, now)
	}

	nodes, err := s.store.ListNodes()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.hub.EnrichNodes(nodes)

	items := make([]protocol.AttentionItem, 0)
	coveredApprovals := make(map[string]bool)
	coveredConvIDs := make(map[string]bool)

	// 1. Dispatched / planned Visor tasks that are blocked
	for _, t := range tasks {
		if t.Kind == protocol.TaskKindManual || !t.IsBlocked {
			continue
		}
		var primarySub *model.SubTask
		var bestSubState protocol.BlockerState
		for i := range t.SubTasks {
			st := &t.SubTasks[i]
			if st.ConversationID != "" {
				coveredConvIDs[st.ConversationID] = true
			}
			if !st.IsBlocked {
				continue
			}
			var stSince int64
			if st.BlockedSince != nil {
				stSince = *st.BlockedSince
			}
			cand := protocol.BlockerState{
				IsBlocked:       true,
				BlockedType:     st.BlockedType,
				BlockedPriority: st.BlockedPriority,
				BlockedReason:   st.BlockedReason,
				ActionRequired:  st.ActionRequired,
				BlockedSince:    stSince,
			}
			if primarySub == nil || protocol.PickHigherPriorityBlocker(bestSubState, cand) == cand && cand != bestSubState {
				primarySub = st
				bestSubState = cand
			}
		}
		if primarySub == nil && len(t.SubTasks) > 0 {
			primarySub = &t.SubTasks[0]
		}

		var nodeID, nodeName, subID, convID, agentTool, projPath string
		if primarySub != nil {
			nodeID = primarySub.NodeID
			nodeName = primarySub.NodeName
			subID = primarySub.ID
			convID = primarySub.ConversationID
			agentTool = primarySub.AgentTool
			projPath = primarySub.WorkingDir
		}
		if agentTool == "" {
			agentTool = t.AgentTool
		}
		if projPath == "" {
			projPath = t.ProjectPath
		}
		project := strings.TrimSpace(t.ProjectName)
		if project == "" && projPath != "" {
			project = protocol.ProjectNameFromPath(projPath)
		}

		approvalID := ""
		if subID != "" {
			if apr, ok := bySub[subID]; ok {
				approvalID = apr.ID
				coveredApprovals[apr.ID] = true
			}
		}
		if approvalID == "" {
			if apr, ok := byTask[t.ID]; ok {
				approvalID = apr.ID
				coveredApprovals[apr.ID] = true
			}
		}

		since := t.UpdatedAt
		if t.BlockedSince != nil && *t.BlockedSince > 0 {
			since = *t.BlockedSince
		}
		if since <= 0 {
			since = t.CreatedAt
		}
		waitSec := now - since
		if waitSec < 0 {
			waitSec = 0
		}

		title := firstNonEmptyStr(t.CleanTitle, t.Title, "未命名任务")
		prio := firstNonEmptyStr(t.BlockedPriority, protocol.BlockerPriorityP1)
		bType := firstNonEmptyStr(t.BlockedType, protocol.BlockerRetryFailed)
		reason := firstNonEmptyStr(t.BlockedReason, "任务处于阻塞状态，等待处理")
		action := firstNonEmptyStr(t.ActionRequired, "点击定位详情查看进展并处理")

		items = append(items, protocol.AttentionItem{
			UID:             "task:" + t.ID,
			Source:          "task",
			Title:           title,
			Project:         project,
			ProjectPath:     projPath,
			Agent:           agentTool,
			NodeID:          nodeID,
			NodeName:        nodeName,
			TaskID:          t.ID,
			SubTaskID:       subID,
			ConvID:          convID,
			ApprovalID:      approvalID,
			Status:          t.Status,
			BlockedType:     bType,
			BlockedPriority: prio,
			BlockedReason:   reason,
			ActionRequired:  action,
			BlockedSince:    since,
			WaitingSeconds:  waitSec,
		})
	}

	// 2. Local coding agent sessions (Antigravity / Codex / Claude) reported by online nodes
	for _, n := range nodes {
		if !s.hub.IsNodeOnline(n.ID) && n.Status == protocol.NodeStatusOffline {
			continue
		}
		for _, ag := range n.LocalAgents {
			if ag.ID == "" || coveredConvIDs[ag.ID] {
				continue
			}
			isBlocked := ag.IsBlocked || ag.Blocked
			bType := strings.TrimSpace(ag.BlockedType)
			prio := strings.TrimSpace(ag.BlockedPriority)
			reason := strings.TrimSpace(ag.BlockedReason)
			action := strings.TrimSpace(ag.ActionRequired)
			since := ag.BlockedSince

			if !isBlocked || bType == "" || prio == "" || action == "" {
				eval := protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
					Agent:          ag.Agent,
					Status:         ag.Status,
					NowUnix:        now,
					UpdatedAt:      ag.UpdatedAt,
					LastActivityAt: ag.UpdatedAt,
					LastAgentReply:        ag.Summary,
					Summary:               ag.Summary,
					IsScheduledAutomation: protocol.IsScheduledAutomationTitle(ag.RawTitle, ag.Title, ag.CleanTitle, ag.Summary),
				})
				if eval.IsBlocked {
					isBlocked = true
					if bType == "" {
						bType = eval.BlockedType
					}
					if prio == "" {
						prio = eval.BlockedPriority
					}
					if reason == "" {
						reason = eval.BlockedReason
					}
					if action == "" {
						action = eval.ActionRequired
					}
					if since <= 0 {
						since = eval.BlockedSince
					}
				} else if isBlocked {
					// Keep daemon-reported blocker even if summary-only fallback did not re-trigger
					var sincePtr *int64
					if since > 0 {
						sincePtr = &since
					}
					fb := persistedBlockerFallback(true, reason, ag.WaitingOn, sincePtr, ag.UpdatedAt)
					if bType == "" {
						bType = fb.BlockedType
					}
					if prio == "" {
						prio = fb.BlockedPriority
					}
					if reason == "" {
						reason = fb.BlockedReason
					}
					if action == "" {
						action = fb.ActionRequired
					}
					if since <= 0 {
						since = fb.BlockedSince
					}
				}
			}

			if !isBlocked || resolvedConvs[n.ID+":"+ag.ID] {
				continue
			}
			if since <= 0 {
				since = ag.UpdatedAt
			}
			if since <= 0 {
				since = now
			}
			waitSec := now - since
			if waitSec < 0 {
				waitSec = 0
			}
			project := strings.TrimSpace(ag.Project)
			if project == "" && ag.ProjectPath != "" {
				project = protocol.ProjectNameFromPath(ag.ProjectPath)
			}
			title := firstNonEmptyStr(ag.Title, ag.Summary, "本地 Agent 会话")

			items = append(items, protocol.AttentionItem{
				UID:             "local:" + n.ID + ":" + ag.ID,
				Source:          "local_agent",
				Title:           title,
				Project:         project,
				ProjectPath:     ag.ProjectPath,
				Agent:           ag.Agent,
				NodeID:          n.ID,
				NodeName:        firstNonEmptyStr(n.Name, n.Hostname, n.ID),
				ConvID:          ag.ID,
				Status:          ag.Status,
				BlockedType:     firstNonEmptyStr(bType, protocol.BlockerWaitingInput),
				BlockedPriority: firstNonEmptyStr(prio, protocol.BlockerPriorityP1),
				BlockedReason:   firstNonEmptyStr(reason, "本地会话处于阻塞态，等待处理"),
				ActionRequired:  firstNonEmptyStr(action, "打开会话查看详情并回复"),
				BlockedSince:     since,
				WaitingSeconds:   waitSec,
				PendingQuestions: ag.PendingQuestions,
			})
		}
	}

	// 3. Orphan pending approvals not already represented by a blocked task
	for _, apr := range allApprovals {
		if coveredApprovals[apr.ID] {
			continue
		}
		since := apr.CreatedAt
		if since <= 0 {
			since = now
		}
		waitSec := now - since
		if waitSec < 0 {
			waitSec = 0
		}
		detail := firstNonEmptyStr(apr.CommandPreview, apr.Description, "高危操作等待你的授权")
		items = append(items, protocol.AttentionItem{
			UID:             "approval:" + apr.ID,
			Source:          "approval",
			Title:           firstNonEmptyStr(apr.Description, apr.ToolName, "高危操作审批"),
			Project:         "",
			Agent:           apr.ToolName,
			NodeID:          apr.NodeID,
			NodeName:        apr.NodeName,
			TaskID:          apr.TaskID,
			SubTaskID:       apr.SubTaskID,
			ApprovalID:      apr.ID,
			Status:          protocol.StatusWaitingApproval,
			BlockedType:     protocol.BlockerWaitingApproval,
			BlockedPriority: protocol.BlockerPriorityP0,
			BlockedReason:   "等待授权执行：" + detail,
			ActionRequired:  "请确认风险后点击「允许」继续或「拒绝」中止",
			BlockedSince:    since,
			WaitingSeconds:  waitSec,
		})
	}

	// Sort deterministically: Priority (P0 -> P1 -> P2), then Project name, then longest waiting (earliest BlockedSince)
	sort.SliceStable(items, func(i, j int) bool {
		ri, rj := protocol.PriorityRank(items[i].BlockedPriority), protocol.PriorityRank(items[j].BlockedPriority)
		if ri != rj {
			return ri < rj
		}
		pi, pj := strings.ToLower(strings.TrimSpace(items[i].Project)), strings.ToLower(strings.TrimSpace(items[j].Project))
		if pi != pj {
			if pi == "" {
				return false
			}
			if pj == "" {
				return true
			}
			return pi < pj
		}
		if items[i].BlockedSince != items[j].BlockedSince {
			return items[i].BlockedSince < items[j].BlockedSince
		}
		return items[i].UID < items[j].UID
	})

	counts := attentionCounts{Total: len(items)}
	for _, it := range items {
		switch strings.ToUpper(strings.TrimSpace(it.BlockedPriority)) {
		case protocol.BlockerPriorityP0:
			counts.P0++
		case protocol.BlockerPriorityP1:
			counts.P1++
		default:
			counts.P2++
		}
	}

	writeJSON(w, http.StatusOK, attentionResponse{
		Items:       items,
		Counts:      counts,
		GeneratedAt: now,
	})
}
