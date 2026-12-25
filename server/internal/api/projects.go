package api

import (
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type projectAggregate struct {
	item         model.ProjectOverviewItem
	nodeIDSet    map[string]bool
	nodeNameSet  map[string]bool
	tasks        []model.Task
	todos        []model.Task
	localAgents  []model.ProjectLocalAgentItem
	approvals    []model.Approval
	dailyByDate  map[string]*model.ProjectDailyBucket
	latestPrio   int // higher = more urgent activity to display on card
	latestActTs  int64
	taskIDSet    map[string]bool
	linkedConvID map[string]bool
}

func normalizeProjectPath(p string) string {
	s := strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if s == "" {
		return ""
	}
	return path.Clean(s)
}

func make7DayBuckets(now time.Time) ([]model.ProjectDailyBucket, map[string]int, int64) {
	loc := now.Location()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	start := todayStart.AddDate(0, 0, -6)
	buckets := make([]model.ProjectDailyBucket, 7)
	idxByDate := make(map[string]int, 7)
	for i := 0; i < 7; i++ {
		d := start.AddDate(0, 0, i)
		dateStr := d.Format("2006-01-02")
		label := d.Format("01-02")
		if i == 6 {
			label = "今天"
		} else if i == 5 {
			label = "昨天"
		}
		buckets[i] = model.ProjectDailyBucket{Date: dateStr, Label: label}
		idxByDate[dateStr] = i
	}
	return buckets, idxByDate, start.Unix()
}

func canonicalToolKey(tool, execType, agentHint string) string {
	t := strings.ToLower(strings.TrimSpace(tool))
	if t == "" {
		t = strings.ToLower(strings.TrimSpace(agentHint))
	}
	switch {
	case strings.Contains(t, "codex"):
		return "codex"
	case strings.Contains(t, "claude"):
		return "claude"
	case t == protocol.ToolOMP:
		return protocol.ToolOMP
	case strings.Contains(t, "muse"):
		return "muse"
	case strings.Contains(t, "antigravity") || t == "agy":
		return "antigravity"
	case t == "shell" || strings.EqualFold(execType, protocol.ExecutorShell):
		return "shell"
	case strings.EqualFold(execType, protocol.ExecutorComputerUse):
		return "computer_use"
	default:
		return "antigravity"
	}
}

func effectiveProjectTaskStage(t model.Task, approvalByTask map[string]bool) string {
	if t.Kind == protocol.TaskKindManual {
		if t.Status == protocol.StatusDone {
			return protocol.StatusDone
		}
		return "todo"
	}
	if t.Status == protocol.StatusPendingConfirm {
		return protocol.StatusPendingConfirm
	}
	if t.Status == protocol.StatusDone {
		return protocol.StatusDone
	}
	if t.Status == protocol.StatusCancelled {
		return protocol.StatusCancelled
	}
	if approvalByTask[t.ID] || t.Status == protocol.StatusWaitingApproval {
		return protocol.StatusWaitingApproval
	}
	for _, st := range t.SubTasks {
		if st.Status == protocol.StatusWaitingApproval {
			return protocol.StatusWaitingApproval
		}
	}
	for _, st := range t.SubTasks {
		if st.Status == protocol.StatusRunning || st.Status == protocol.StatusDispatched {
			return protocol.StatusRunning
		}
	}
	if t.Status == protocol.StatusRunning || t.Status == protocol.StatusDispatched {
		return protocol.StatusRunning
	}
	for _, st := range t.SubTasks {
		if st.Status == protocol.StatusPendingReview {
			return protocol.StatusPendingReview
		}
	}
	if t.Status == protocol.StatusPendingReview {
		return protocol.StatusPendingReview
	}
	for _, st := range t.SubTasks {
		if st.Status == protocol.StatusFailed || st.Status == protocol.StatusBlocked {
			return protocol.StatusFailed
		}
	}
	if t.Status == protocol.StatusFailed || t.Status == protocol.StatusBlocked {
		return protocol.StatusFailed
	}
	return protocol.StatusQueued
}

func firstLineSummary(s string, maxRunes int) string {
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		clean := strings.TrimSpace(strings.TrimLeft(line, "#>*•- "))
		if clean == "" {
			continue
		}
		rs := []rune(clean)
		if len(rs) > maxRunes {
			return strings.TrimSpace(string(rs[:maxRunes])) + "…"
		}
		return clean
	}
	return ""
}

func (s *Server) buildProjectSnapshot() ([]*projectAggregate, model.ProjectOverviewSummary, []model.ProjectDailyBucket, error) {
	nodes, err := s.store.ListNodes()
	if err != nil {
		return nil, model.ProjectOverviewSummary{}, nil, err
	}
	s.hub.EnrichNodes(nodes)

	tasks, err := s.store.ListTasks("all", "all")
	if err != nil {
		return nil, model.ProjectOverviewSummary{}, nil, err
	}
	s.hub.EnrichTasks(tasks)

	approvals, err := s.store.ListApprovals("pending")
	if err != nil {
		approvals = nil
	}

	msgCountsByTask, err := s.store.CountThreadMessagesByTask()
	if err != nil {
		msgCountsByTask = map[string]int{}
	}

	now := time.Now()
	globalBuckets, dateIdx, since7d := make7DayBuckets(now)
	todayDate := globalBuckets[len(globalBuckets)-1].Date

	msgMetrics, err := s.store.ListThreadMessageMetricsSince(since7d)
	if err != nil {
		msgMetrics = nil
	}

	// Index path aliases before aggregating, so placeholder IDs are grouped consistently
	// even when their records arrive before the registered project.
	pathProjectIDs := map[string]string{}
	recordPathID := func(id, rawPath string) {
		id, projectPath := strings.TrimSpace(id), normalizeProjectPath(rawPath)
		if !srIsConcreteProjectID(id) || projectPath == "" {
			return
		}
		if prior, ok := pathProjectIDs[projectPath]; ok && prior != id {
			pathProjectIDs[projectPath] = ""
		} else {
			pathProjectIDs[projectPath] = id
		}
	}
	for _, node := range nodes {
		for _, project := range node.Projects {
			recordPathID(project.ID, project.Path)
		}
		for _, agent := range node.LocalAgents {
			recordPathID(agent.ProjectID, agent.ProjectPath)
		}
	}
	for _, task := range tasks {
		if task.Kind != protocol.TaskKindManual {
			recordPathID(task.ProjectID, task.ProjectPath)
		}
	}

	byKey := map[string]*projectAggregate{}
	byProjID := map[string]*projectAggregate{}
	byPath := map[string]*projectAggregate{}
	byName := map[string]*projectAggregate{}

	ensureProject := func(projID, name, rawPath, source string) *projectAggregate {
		pid := strings.TrimSpace(projID)
		if strings.EqualFold(pid, "default-cli-project") {
			pid = ""
		}
		pNorm := normalizeProjectPath(rawPath)
		if canonicalID := pathProjectIDs[pNorm]; !srIsConcreteProjectID(pid) && canonicalID != "" {
			pid = canonicalID
		}
		cleanName := strings.TrimSpace(name)
		if cleanName == "" && pNorm != "" {
			cleanName = protocol.ProjectNameFromPath(pNorm)
		}
		nameKey := strings.ToLower(cleanName)

		var agg *projectAggregate
		if srIsConcreteProjectID(pid) {
			agg = byProjID[pid]
		}
		if agg == nil && pNorm != "" {
			agg = byPath[pNorm]
		}
		// Name-only records can join a unique known project. Two identified projects
		// are grouped only by a shared path or a concrete ID.
		if agg == nil && !srIsConcreteProjectID(pid) && pNorm == "" {
			agg = byName[nameKey]
		}
		if agg != nil {
			if agg.item.Path == "" {
				agg.item.Path = pNorm
			}
			if agg.item.ProjectID == "" {
				agg.item.ProjectID = pid
			}
			if srIsConcreteProjectID(pid) {
				byProjID[pid] = agg
			}
			if pNorm != "" {
				byPath[pNorm] = agg
			}
			return agg
		}

		key := "__unassigned__"
		switch {
		case srIsConcreteProjectID(pid):
			key = pid
		case pNorm != "":
			key = "path:" + pNorm
		case nameKey != "":
			key = "name:" + nameKey
		default:
			cleanName = "未归属项目"
		}
		if existing := byKey[key]; existing != nil {
			return existing
		}
		dailyMap := make(map[string]*model.ProjectDailyBucket, len(globalBuckets))
		dailySlice := make([]model.ProjectDailyBucket, len(globalBuckets))
		for i, b := range globalBuckets {
			dailySlice[i] = b
			dailyMap[b.Date] = &dailySlice[i]
		}
		agg = &projectAggregate{
			item: model.ProjectOverviewItem{
				Key:           key,
				ProjectID:     pid,
				Name:          cleanName,
				Path:          pNorm,
				Source:        source,
				ToolCounts:    map[string]int{},
				DailyActivity: dailySlice,
			},
			nodeIDSet:    map[string]bool{},
			nodeNameSet:  map[string]bool{},
			dailyByDate:  dailyMap,
			taskIDSet:    map[string]bool{},
			linkedConvID: map[string]bool{},
		}
		byKey[key] = agg
		if srIsConcreteProjectID(pid) {
			byProjID[pid] = agg
		}
		if pNorm != "" {
			byPath[pNorm] = agg
		}
		if nameKey != "" {
			if _, seen := byName[nameKey]; seen {
				byName[nameKey] = nil
			} else {
				byName[nameKey] = agg
			}
		}
		return agg
	}

	addNode := func(agg *projectAggregate, nodeID, nodeName string) {
		if nodeID != "" && !agg.nodeIDSet[nodeID] {
			agg.nodeIDSet[nodeID] = true
			agg.item.NodeIDs = append(agg.item.NodeIDs, nodeID)
		}
		if nodeName != "" && !agg.nodeNameSet[nodeName] {
			agg.nodeNameSet[nodeName] = true
			agg.item.NodeNames = append(agg.item.NodeNames, nodeName)
		}
	}

	updateLatest := func(agg *projectAggregate, prio int, ts int64, title, activity string) {
		if ts > agg.item.LastActiveAt {
			agg.item.LastActiveAt = ts
		}
		act := strings.TrimSpace(activity)
		if act == "" {
			return
		}
		if prio > agg.latestPrio || (prio == agg.latestPrio && ts >= agg.latestActTs) {
			agg.latestPrio = prio
			agg.latestActTs = ts
			if strings.TrimSpace(title) != "" {
				agg.item.LatestTitle = strings.TrimSpace(title)
			}
			agg.item.LatestActivity = act
		}
	}

	// 1. Seed discovered projects from nodes (online nodes first)
	sortedNodes := append([]model.Node(nil), nodes...)
	sort.SliceStable(sortedNodes, func(i, j int) bool {
		oi := sortedNodes[i].Status != protocol.NodeStatusOffline
		oj := sortedNodes[j].Status != protocol.NodeStatusOffline
		return oi && !oj
	})
	for _, n := range sortedNodes {
		for _, p := range n.Projects {
			if strings.TrimSpace(p.Name) == "" && strings.TrimSpace(p.Path) == "" {
				continue
			}
			agg := ensureProject(p.ID, p.Name, p.Path, p.Source)
			addNode(agg, n.ID, n.Name)
			if p.LastActiveAt > agg.item.LastActiveAt {
				agg.item.LastActiveAt = p.LastActiveAt
			}
		}
	}

	approvalByTask := map[string]bool{}
	approvalBySub := map[string]model.Approval{}
	approvalByTaskObj := map[string]model.Approval{}
	for _, a := range approvals {
		if a.TaskID != "" {
			approvalByTask[a.TaskID] = true
			approvalByTaskObj[a.TaskID] = a
		}
		if a.SubTaskID != "" {
			approvalBySub[a.SubTaskID] = a
		}
	}

	// 2. Fold Visor computer tasks & project-bound todos (unassigned personal todos stay outside project coding dashboard)
	taskToProject := map[string]*projectAggregate{}
	var summary model.ProjectOverviewSummary
	for _, t := range tasks {
		if t.Kind == protocol.TaskKindManual {
			pid := strings.TrimSpace(t.ProjectID)
			pPath := strings.TrimSpace(t.ProjectPath)
			pName := strings.TrimSpace(t.ProjectName)
			if pid == "" && pPath == "" && pName == "" {
				continue
			}
			if pName == "" && pPath != "" {
				pName = protocol.ProjectNameFromPath(pPath)
			}
			agg := ensureProject(pid, pName, pPath, "todo")
			agg.todos = append(agg.todos, t)
			if t.Status == protocol.StatusDone {
				agg.item.TodoDoneCount++
			} else if t.Status != protocol.StatusCancelled {
				agg.item.TodoOpenCount++
			}
			ts := t.UpdatedAt
			if ts == 0 {
				ts = t.CreatedAt
			}
			if ts > agg.item.LastActiveAt {
				agg.item.LastActiveAt = ts
			}
			continue
		}
		var sub0 *model.SubTask
		if len(t.SubTasks) > 0 {
			sub0 = &t.SubTasks[0]
		}
		pid := ""
		pPath := strings.TrimSpace(t.ProjectPath)
		pName := strings.TrimSpace(t.ProjectName)
		for _, st := range t.SubTasks {
			if pid == "" && st.ProjectID != "" {
				pid = st.ProjectID
			}
			if pPath == "" && st.WorkingDir != "" {
				pPath = st.WorkingDir
			}
		}
		if pName == "" && pPath != "" {
			pName = protocol.ProjectNameFromPath(pPath)
		}
		agg := ensureProject(pid, pName, pPath, "task")
		agg.tasks = append(agg.tasks, t)
		agg.taskIDSet[t.ID] = true
		taskToProject[t.ID] = agg

		for _, st := range t.SubTasks {
			addNode(agg, st.NodeID, st.NodeName)
			if st.ConversationID != "" {
				agg.linkedConvID[st.ConversationID] = true
			}
		}
		if apr, ok := approvalByTaskObj[t.ID]; ok {
			agg.approvals = append(agg.approvals, apr)
		}

		stage := effectiveProjectTaskStage(t, approvalByTask)
		agg.item.TotalTaskCount++
		switch stage {
		case protocol.StatusWaitingApproval:
			agg.item.WaitingApprovalCount++
			agg.item.AttentionCount++
		case protocol.StatusFailed:
			agg.item.FailedCount++
			agg.item.AttentionCount++
		case protocol.StatusPendingReview:
			agg.item.PendingReviewCount++
			agg.item.AttentionCount++
		case protocol.StatusPendingConfirm:
			agg.item.PendingConfirmCount++
			agg.item.AttentionCount++
		case protocol.StatusRunning:
			agg.item.RunningCount++
		case protocol.StatusQueued:
			agg.item.QueuedCount++
		case protocol.StatusDone:
			agg.item.DoneCount++
		case protocol.StatusCancelled:
			agg.item.CancelledCount++
		}

		toolKey := canonicalToolKey(t.AgentTool, t.ExecutorType, "")
		if sub0 != nil && sub0.AgentTool != "" {
			toolKey = canonicalToolKey(sub0.AgentTool, sub0.ExecutorType, sub0.TargetApp)
		}
		agg.item.ToolCounts[toolKey]++

		msgCnt := msgCountsByTask[t.ID]
		agg.item.MessageCount += msgCnt
		summary.TotalMessages += msgCnt

		ts := t.UpdatedAt
		if ts == 0 {
			ts = t.CreatedAt
		}
		dateKey := time.Unix(ts, 0).In(now.Location()).Format("2006-01-02")
		if bIdx, ok := dateIdx[dateKey]; ok {
			if stage == protocol.StatusDone {
				agg.dailyByDate[dateKey].DoneCount++
				globalBuckets[bIdx].DoneCount++
				if dateKey == todayDate {
					summary.TotalDoneToday++
				}
			} else if stage != protocol.StatusCancelled {
				agg.dailyByDate[dateKey].ActiveCount++
				globalBuckets[bIdx].ActiveCount++
			}
		}

		title := t.CleanTitle
		if title == "" {
			title = t.Title
		}
		switch stage {
		case protocol.StatusWaitingApproval:
			hint := "待你审批敏感操作"
			if apr, ok := approvalByTaskObj[t.ID]; ok {
				if p := firstLineSummary(apr.CommandPreview, 64); p != "" {
					hint = "待审批：" + p
				} else if d := firstLineSummary(apr.Description, 64); d != "" {
					hint = "待审批：" + d
				}
			}
			updateLatest(agg, 5, ts, title, hint)
		case protocol.StatusRunning:
			act := ""
			stepCnt := 0
			for _, st := range t.SubTasks {
				if st.Status == protocol.StatusRunning || st.Status == protocol.StatusDispatched {
					act = strings.TrimSpace(st.LiveActivity)
					if act == "" {
						act = strings.TrimSpace(st.CurrentAction)
					}
					stepCnt = st.LiveStepCount
					if stepCnt == 0 {
						stepCnt = st.StepCount
					}
					break
				}
			}
			if act == "" {
				act = "正在执行：" + title
			} else if stepCnt > 0 {
				act = fmt.Sprintf("第 %d 步 · %s", stepCnt, act)
			}
			updateLatest(agg, 4, ts, title, act)
		case protocol.StatusFailed:
			reason := firstLineSummary(t.BlockedReason, 68)
			if reason == "" && sub0 != nil {
				reason = firstLineSummary(sub0.BlockedReason, 68)
				if reason == "" {
					reason = firstLineSummary(sub0.Summary, 68)
				}
			}
			if reason == "" {
				reason = "执行失败：" + title
			}
			updateLatest(agg, 3, ts, title, reason)
		case protocol.StatusPendingReview:
			sum := ""
			if sub0 != nil {
				sum = firstLineSummary(sub0.Summary, 68)
			}
			if sum == "" {
				sum = "已完成待验收：" + title
			}
			updateLatest(agg, 3, ts, title, "待验收 · "+sum)
		case protocol.StatusDone:
			sum := ""
			if sub0 != nil {
				sum = firstLineSummary(sub0.Summary, 68)
			}
			if sum == "" {
				sum = "已完成：" + title
			}
			updateLatest(agg, 1, ts, title, sum)
		default:
			updateLatest(agg, 1, ts, title, title)
		}
	}

	// 3. Fold 7-day message metrics into per-project and global buckets
	for _, mm := range msgMetrics {
		dateKey := time.Unix(mm.CreatedAt, 0).In(now.Location()).Format("2006-01-02")
		bIdx, ok := dateIdx[dateKey]
		if !ok {
			continue
		}
		isUser := mm.Sender == "controller"
		globalBuckets[bIdx].MessageCount++
		if isUser {
			globalBuckets[bIdx].UserMsgCount++
		} else if mm.Sender != "system" {
			globalBuckets[bIdx].AgentMsgCount++
		}
		if agg, ok := taskToProject[mm.TaskID]; ok {
			b := agg.dailyByDate[dateKey]
			b.MessageCount++
			if isUser {
				b.UserMsgCount++
			} else if mm.Sender != "system" {
				b.AgentMsgCount++
			}
		}
	}

	// 4. Fold live local IDE / CLI agents into projects (deduplicating ones linked to Visor tasks)
	for _, n := range sortedNodes {
		for _, ag := range n.LocalAgents {
			pName := strings.TrimSpace(ag.Project)
			pPath := strings.TrimSpace(ag.ProjectPath)
			if pName == "" && pPath != "" {
				pName = protocol.ProjectNameFromPath(pPath)
			}
			agg := ensureProject(ag.ProjectID, pName, pPath, ag.Agent)
			if ag.ID != "" && agg.linkedConvID[ag.ID] {
				continue
			}
			addNode(agg, n.ID, n.Name)
			agg.localAgents = append(agg.localAgents, model.ProjectLocalAgentItem{
				NodeID:         n.ID,
				NodeName:       n.Name,
				LocalAgentTask: ag,
			})
			agg.item.LocalAgentCount++
			if ag.Status == "running" {
				agg.item.LocalAgentRunningCount++
			}
			toolKey := canonicalToolKey(ag.Agent, "", ag.ID)
			agg.item.ToolCounts[toolKey]++

			agTitle := ag.CleanTitle
			if agTitle == "" {
				agTitle = ag.Title
			}
			agSum := firstLineSummary(ag.Summary, 68)
			if agSum == "" {
				agSum = agTitle
			}
			if ag.Status == "running" {
				if ag.StepCount > 0 {
					agSum = fmt.Sprintf("本机运行中 · 第 %d 步 · %s", ag.StepCount, agSum)
				}
				updateLatest(agg, 4, ag.UpdatedAt, agTitle, agSum)
			} else {
				updateLatest(agg, 1, ag.UpdatedAt, agTitle, agSum)
			}
		}
	}

	// 4.5 Attach persisted Project Todo Runners to matching projects
	if runners, rErr := s.store.ListProjectTodoRunners(); rErr == nil {
		for _, rn := range runners {
			rnCopy := rn
			for _, agg := range byKey {
				if agg.item.Key == "__unassigned__" {
					continue
				}
				if projectIdentityMatches(rnCopy.ProjectKey, rnCopy.ProjectID, rnCopy.ProjectName, rnCopy.ProjectPath,
					agg.item.Key, agg.item.ProjectID, agg.item.Name, agg.item.Path) {
					rnCopy.OpenTodoCount = agg.item.TodoOpenCount
					agg.item.TodoRunner = &rnCopy
					if rnCopy.UpdatedAt > agg.item.LastActiveAt {
						agg.item.LastActiveAt = rnCopy.UpdatedAt
					}
					break
				}
			}
		}
	}

	// 5. Finalize progress %, health, sorting, and portfolio summary
	list := make([]*projectAggregate, 0, len(byKey))
	for _, agg := range byKey {
		// Skip totally empty unassigned bucket
		if agg.item.Key == "__unassigned__" && agg.item.TotalTaskCount == 0 && agg.item.LocalAgentCount == 0 && len(agg.todos) == 0 {
			continue
		}
		effectiveTotal := agg.item.TotalTaskCount - agg.item.CancelledCount
		if effectiveTotal > 0 {
			agg.item.ProgressPercent = (agg.item.DoneCount * 100) / effectiveTotal
		} else if agg.item.LocalAgentCount > 0 {
			if agg.item.LocalAgentRunningCount > 0 {
				agg.item.ProgressPercent = 50
			} else {
				agg.item.ProgressPercent = 100
			}
		}
		totalRun := agg.item.RunningCount + agg.item.LocalAgentRunningCount
		switch {
		case agg.item.WaitingApprovalCount > 0 || agg.item.FailedCount > 0:
			agg.item.Health = "blocked"
		case agg.item.AttentionCount > 0:
			agg.item.Health = "attention"
		case totalRun > 0:
			agg.item.Health = "running"
		case agg.item.DoneCount > 0 || agg.item.LocalAgentCount > 0:
			agg.item.Health = "healthy"
		default:
			agg.item.Health = "idle"
		}
		if len(agg.item.ToolCounts) == 0 {
			agg.item.ToolCounts = nil
		}

		summary.TotalProjects++
		if totalRun > 0 || agg.item.AttentionCount > 0 {
			summary.ActiveProjects++
		}
		if agg.item.AttentionCount > 0 {
			summary.AttentionProjects++
		}
		summary.TotalRunning += totalRun
		summary.TotalAttention += agg.item.AttentionCount
		summary.TotalDone += agg.item.DoneCount

		list = append(list, agg)
	}

	healthRank := func(h string) int {
		switch h {
		case "blocked":
			return 0
		case "attention":
			return 1
		case "running":
			return 2
		case "healthy":
			return 3
		default:
			return 4
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		ai, aj := list[i].item, list[j].item
		if (ai.Key == "__unassigned__") != (aj.Key == "__unassigned__") {
			return ai.Key != "__unassigned__"
		}
		ri, rj := healthRank(ai.Health), healthRank(aj.Health)
		if ri != rj {
			return ri < rj
		}
		if ai.LastActiveAt != aj.LastActiveAt {
			return ai.LastActiveAt > aj.LastActiveAt
		}
		return strings.ToLower(ai.Name) < strings.ToLower(aj.Name)
	})

	return list, summary, globalBuckets, nil
}

func (s *Server) handleProjectsOverview(w http.ResponseWriter, r *http.Request) {
	list, summary, series, err := s.buildProjectSnapshot()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	projects := make([]model.ProjectOverviewItem, 0, len(list))
	for _, agg := range list {
		projects = append(projects, agg.item)
	}
	writeJSON(w, http.StatusOK, model.ProjectOverviewResponse{
		Summary:        summary,
		ActivitySeries: series,
		Projects:       projects,
	})
}

func (s *Server) handleProjectDetail(w http.ResponseWriter, r *http.Request) {
	qKey := strings.TrimSpace(r.URL.Query().Get("key"))
	qProjID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	qName := strings.TrimSpace(r.URL.Query().Get("name"))
	qPath := normalizeProjectPath(r.URL.Query().Get("path"))

	list, _, _, err := s.buildProjectSnapshot()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var target *projectAggregate
	bestRank := 0
	for _, agg := range list {
		it := agg.item
		rank := 0
		switch {
		case qKey != "" && it.Key == qKey:
			rank = 4
		case qPath != "" && it.Path == qPath:
			rank = 3
		case (qProjID != "" && it.ProjectID == qProjID) || (qKey != "" && it.ProjectID == qKey):
			rank = 2
		case qName != "" && strings.EqualFold(it.Name, qName):
			rank = 1
		}
		if rank > bestRank {
			target, bestRank = agg, rank
		} else if rank != 0 && rank == bestRank {
			target = nil
		}
	}
	if target == nil {
		writeErr(w, http.StatusNotFound, "project not found or ambiguous")
		return
	}

	taskIDs := make([]string, 0, len(target.tasks))
	taskByID := make(map[string]model.Task, len(target.tasks))
	for _, t := range target.tasks {
		taskIDs = append(taskIDs, t.ID)
		taskByID[t.ID] = t
	}

	rawMsgs, err := s.store.ListThreadMessagesByTaskIDs(taskIDs, 200)
	if err != nil {
		rawMsgs = nil
	}

	timeline := make([]model.ProjectMessageItem, 0, len(rawMsgs)+len(target.tasks)+len(target.localAgents)+len(target.approvals))
	taskHasMsg := map[string]bool{}
	for _, m := range rawMsgs {
		taskHasMsg[m.TaskID] = true
		t := taskByID[m.TaskID]
		title := t.CleanTitle
		if title == "" {
			title = t.Title
		}
		tool := t.AgentTool
		if tool == "" && len(t.SubTasks) > 0 {
			tool = t.SubTasks[0].AgentTool
		}
		timeline = append(timeline, model.ProjectMessageItem{
			ID:        m.ID,
			Kind:      "message",
			Sender:    m.Sender,
			MsgType:   m.MsgType,
			Title:     title,
			Content:   m.Content,
			TaskID:    m.TaskID,
			SubTaskID: m.SubTaskID,
			NodeID:    m.NodeID,
			NodeName:  m.NodeName,
			AgentTool: tool,
			Status:    t.Status,
			CreatedAt: m.CreatedAt,
		})
	}

	// Add structured task milestones for tasks without thread messages yet, or currently running live steps
	for _, t := range target.tasks {
		title := t.CleanTitle
		if title == "" {
			title = t.Title
		}
		var sub0 *model.SubTask
		if len(t.SubTasks) > 0 {
			sub0 = &t.SubTasks[0]
		}
		nodeID, nodeName, subID, tool := "", "", "", t.AgentTool
		if sub0 != nil {
			nodeID = sub0.NodeID
			nodeName = sub0.NodeName
			subID = sub0.ID
			if sub0.AgentTool != "" {
				tool = sub0.AgentTool
			}
		}
		if !taskHasMsg[t.ID] {
			content := strings.TrimSpace(t.Description)
			if sub0 != nil && strings.TrimSpace(sub0.Summary) != "" {
				content = sub0.Summary
			}
			if content == "" {
				content = title
			}
			ts := t.UpdatedAt
			if ts == 0 {
				ts = t.CreatedAt
			}
			timeline = append(timeline, model.ProjectMessageItem{
				ID:        "ms_" + t.ID,
				Kind:      "milestone",
				Sender:    "system",
				MsgType:   "milestone",
				Title:     title,
				Content:   content,
				TaskID:    t.ID,
				SubTaskID: subID,
				NodeID:    nodeID,
				NodeName:  nodeName,
				AgentTool: tool,
				Status:    t.Status,
				CreatedAt: ts,
			})
		} else if sub0 != nil && (sub0.Status == protocol.StatusRunning || sub0.Status == protocol.StatusDispatched) {
			act := strings.TrimSpace(sub0.LiveActivity)
			if act == "" {
				act = strings.TrimSpace(sub0.CurrentAction)
			}
			if act != "" {
				ts := sub0.LiveUpdatedAt
				if ts == 0 {
					ts = sub0.UpdatedAt
				}
				label := act
				if sub0.LiveStepCount > 0 {
					label = fmt.Sprintf("第 %d 步 · %s", sub0.LiveStepCount, act)
				}
				timeline = append(timeline, model.ProjectMessageItem{
					ID:        "live_" + sub0.ID,
					Kind:      "milestone",
					Sender:    "agent",
					MsgType:   "milestone",
					Title:     title,
					Content:   label,
					TaskID:    t.ID,
					SubTaskID: sub0.ID,
					NodeID:    nodeID,
					NodeName:  nodeName,
					AgentTool: tool,
					Status:    sub0.Status,
					CreatedAt: ts,
				})
			}
		}
	}

	// Add pending approvals into timeline
	for _, a := range target.approvals {
		content := strings.TrimSpace(a.CommandPreview)
		if content == "" {
			content = strings.TrimSpace(a.Description)
		}
		timeline = append(timeline, model.ProjectMessageItem{
			ID:        "apr_" + a.ID,
			Kind:      "approval",
			Sender:    "system",
			MsgType:   "milestone",
			Title:     "待你审批：" + a.ToolName,
			Content:   content,
			TaskID:    a.TaskID,
			SubTaskID: a.SubTaskID,
			NodeID:    a.NodeID,
			NodeName:  a.NodeName,
			Status:    protocol.StatusWaitingApproval,
			CreatedAt: a.CreatedAt,
		})
	}

	// Add local IDE Agent sessions into timeline so the user sees local work too
	for _, ag := range target.localAgents {
		title := ag.CleanTitle
		if title == "" {
			title = ag.Title
		}
		content := strings.TrimSpace(ag.Summary)
		if content == "" {
			if ag.Status == "running" {
				content = "本机 Agent 正在执行中…"
			} else {
				content = "本机历史会话，点击可继续追问"
			}
		}
		timeline = append(timeline, model.ProjectMessageItem{
			ID:        "ag_" + ag.NodeID + "_" + ag.ID,
			Kind:      "agent_session",
			Sender:    "agent",
			MsgType:   "text",
			Title:     title,
			Content:   content,
			ConvID:    ag.ID,
			NodeID:    ag.NodeID,
			NodeName:  ag.NodeName,
			AgentTool: ag.Agent,
			Status:    ag.Status,
			CreatedAt: ag.UpdatedAt,
		})
	}

	sort.SliceStable(timeline, func(i, j int) bool {
		if timeline[i].CreatedAt != timeline[j].CreatedAt {
			return timeline[i].CreatedAt < timeline[j].CreatedAt
		}
		return timeline[i].ID < timeline[j].ID
	})

	sort.SliceStable(target.tasks, func(i, j int) bool {
		return target.tasks[i].UpdatedAt > target.tasks[j].UpdatedAt
	})
	sort.SliceStable(target.todos, func(i, j int) bool {
		di := target.todos[i].Status == protocol.StatusDone
		dj := target.todos[j].Status == protocol.StatusDone
		if di != dj {
			return !di // open todos first
		}
		if !di {
			// Open todos in FIFO order (matching continuous execution order)
			if target.todos[i].CreatedAt != target.todos[j].CreatedAt {
				return target.todos[i].CreatedAt < target.todos[j].CreatedAt
			}
			return target.todos[i].ID < target.todos[j].ID
		}
		return target.todos[i].UpdatedAt > target.todos[j].UpdatedAt
	})
	sort.SliceStable(target.localAgents, func(i, j int) bool {
		ri := target.localAgents[i].Status == "running"
		rj := target.localAgents[j].Status == "running"
		if ri != rj {
			return ri
		}
		return target.localAgents[i].UpdatedAt > target.localAgents[j].UpdatedAt
	})

	writeJSON(w, http.StatusOK, model.ProjectDetailResponse{
		Project:        target.item,
		Tasks:          nonNilTasks(target.tasks),
		Todos:          nonNilTasks(target.todos),
		TodoRunner:     target.item.TodoRunner,
		LocalAgents:    nonNilLocalAgents(target.localAgents),
		Approvals:      nonNilApprovals(target.approvals),
		Messages:       timeline,
		ActivitySeries: target.item.DailyActivity,
	})
}

func nonNilTasks(in []model.Task) []model.Task {
	if in == nil {
		return []model.Task{}
	}
	return in
}

func nonNilLocalAgents(in []model.ProjectLocalAgentItem) []model.ProjectLocalAgentItem {
	if in == nil {
		return []model.ProjectLocalAgentItem{}
	}
	return in
}

func nonNilApprovals(in []model.Approval) []model.Approval {
	if in == nil {
		return []model.Approval{}
	}
	return in
}
