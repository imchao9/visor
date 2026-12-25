package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	TodoRunnerStatusRunning  = "running"
	TodoRunnerStatusWatching = "watching"
	TodoRunnerStatusPaused   = "paused"
	TodoRunnerStatusStopped  = "stopped"
)

func canonicalProjectKey(projectID, projectName, projectPath string) string {
	pid := strings.TrimSpace(projectID)
	if pid != "" {
		return pid
	}
	pNorm := normalizeProjectPath(projectPath)
	name := strings.TrimSpace(projectName)
	if name == "" && pNorm != "" {
		name = protocol.ProjectNameFromPath(pNorm)
	}
	if name != "" {
		return "name:" + strings.ToLower(name)
	}
	return ""
}

func projectIdentityMatches(keyA, idA, nameA, pathA, keyB, idB, nameB, pathB string) bool {
	if ka, kb := strings.TrimSpace(keyA), strings.TrimSpace(keyB); ka != "" && kb != "" && strings.EqualFold(ka, kb) {
		return true
	}
	if ia, ib := strings.TrimSpace(idA), strings.TrimSpace(idB); ia != "" && ib != "" && ia == ib {
		return true
	}
	if pa, pb := normalizeProjectPath(pathA), normalizeProjectPath(pathB); pa != "" && pb != "" && strings.EqualFold(pa, pb) {
		return true
	}
	na, nb := strings.TrimSpace(nameA), strings.TrimSpace(nameB)
	if na == "" {
		na = protocol.ProjectNameFromPath(normalizeProjectPath(pathA))
	}
	if nb == "" {
		nb = protocol.ProjectNameFromPath(normalizeProjectPath(pathB))
	}
	if na != "" && nb != "" && strings.EqualFold(na, nb) {
		return true
	}
	return false
}

func (s *Server) enrichProjectFieldsFromNodes(projectID, projectName, projectPath string) (string, string, string, string) {
	pid := strings.TrimSpace(projectID)
	pname := strings.TrimSpace(projectName)
	ppath := normalizeProjectPath(projectPath)
	if pid == "" && pname == "" && ppath == "" {
		return "", "", "", ""
	}
	if pname == "" && ppath != "" {
		pname = protocol.ProjectNameFromPath(ppath)
	}
	nodes, err := s.store.ListNodes()
	if err != nil {
		return pid, pname, ppath, ""
	}
	s.hub.EnrichNodes(nodes)
	// Prefer online nodes first
	sort.SliceStable(nodes, func(i, j int) bool {
		oi := nodes[i].Status != protocol.NodeStatusOffline
		oj := nodes[j].Status != protocol.NodeStatusOffline
		return oi && !oj
	})
	for _, n := range nodes {
		for _, p := range n.Projects {
			if projectIdentityMatches("", pid, pname, ppath, "", p.ID, p.Name, p.Path) {
				if pid == "" {
					pid = strings.TrimSpace(p.ID)
				}
				if ppath == "" {
					ppath = normalizeProjectPath(p.Path)
				}
				if pname == "" {
					pname = strings.TrimSpace(p.Name)
				}
				if pname == "" && ppath != "" {
					pname = protocol.ProjectNameFromPath(ppath)
				}
				return pid, pname, ppath, n.ID
			}
		}
	}
	return pid, pname, ppath, ""
}

func (s *Server) enrichManualTodoProject(req *model.CreateTaskRequest) {
	if req == nil || req.Kind != protocol.TaskKindManual {
		return
	}
	rawPath := strings.TrimSpace(req.ProjectPath)
	if rawPath == "" {
		rawPath = strings.TrimSpace(req.WorkingDir)
	}
	if strings.TrimSpace(req.ProjectID) == "" && strings.TrimSpace(req.ProjectName) == "" && rawPath == "" {
		return
	}
	pid, pname, ppath, _ := s.enrichProjectFieldsFromNodes(req.ProjectID, req.ProjectName, rawPath)
	req.ProjectID = pid
	req.ProjectName = pname
	req.ProjectPath = ppath
	req.WorkingDir = ppath
}

func (s *Server) resolveProjectForRunner(qKey, qID, qName, qPath string) (projectKey, projectID, projectName, projectPath, defaultNodeID string) {
	key := strings.TrimSpace(qKey)
	pid := strings.TrimSpace(qID)
	pname := strings.TrimSpace(qName)
	ppath := normalizeProjectPath(qPath)

	if list, _, _, err := s.buildProjectSnapshot(); err == nil {
		for _, agg := range list {
			it := agg.item
			if it.Key == "__unassigned__" {
				continue
			}
			if projectIdentityMatches(key, pid, pname, ppath, it.Key, it.ProjectID, it.Name, it.Path) {
				nodeID := ""
				if len(it.NodeIDs) > 0 {
					nodeID = it.NodeIDs[0]
				}
				return it.Key, it.ProjectID, it.Name, it.Path, nodeID
			}
		}
	}
	pid, pname, ppath, nodeID := s.enrichProjectFieldsFromNodes(pid, pname, ppath)
	if key == "" {
		key = canonicalProjectKey(pid, pname, ppath)
	}
	if pname == "" && ppath != "" {
		pname = protocol.ProjectNameFromPath(ppath)
	}
	return key, pid, pname, ppath, nodeID
}

func (s *Server) findMatchingRunner(key, pid, pname, ppath string) (model.ProjectTodoRunner, bool) {
	runners, err := s.store.ListProjectTodoRunners()
	if err != nil {
		return model.ProjectTodoRunner{}, false
	}
	for _, r := range runners {
		if projectIdentityMatches(key, pid, pname, ppath, r.ProjectKey, r.ProjectID, r.ProjectName, r.ProjectPath) {
			return r, true
		}
	}
	return model.ProjectTodoRunner{}, false
}

func (s *Server) listOpenTodosForProject(key, pid, pname, ppath string) ([]model.Task, error) {
	todos, err := s.store.ListTasks(protocol.TaskKindManual, "all")
	if err != nil {
		return nil, err
	}
	var out []model.Task
	for _, t := range todos {
		if t.Status == protocol.StatusDone || t.Status == protocol.StatusCancelled {
			continue
		}
		if t.ProjectID == "" && t.ProjectName == "" && t.ProjectPath == "" {
			continue
		}
		tKey := canonicalProjectKey(t.ProjectID, t.ProjectName, t.ProjectPath)
		if projectIdentityMatches(key, pid, pname, ppath, tKey, t.ProjectID, t.ProjectName, t.ProjectPath) {
			out = append(out, t)
		}
	}
	// FIFO order: execute oldest todos first
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (s *Server) countOpenTodosForRunner(r model.ProjectTodoRunner) int {
	list, err := s.listOpenTodosForProject(r.ProjectKey, r.ProjectID, r.ProjectName, r.ProjectPath)
	if err != nil {
		return 0
	}
	return len(list)
}

func (s *Server) broadcastRunnerUpdated(r model.ProjectTodoRunner) {
	r.OpenTodoCount = s.countOpenTodosForRunner(r)
	s.hub.BroadcastEvent(protocol.EventProjectTodoRunnerUpdated, r.NodeID, r.CurrentTaskID, "", "", r)
}

func normalizeRunnerToolAndExec(tool, execType string) (string, string) {
	t := strings.TrimSpace(tool)
	e := strings.TrimSpace(execType)
	if strings.EqualFold(t, protocol.ToolAuto) {
		t = ""
	}
	if strings.EqualFold(e, "auto") {
		e = ""
	}
	switch strings.ToLower(t) {
	case protocol.ToolGeminiCodex:
		if e == "" {
			e = protocol.ExecutorCLI
		}
	case protocol.ToolCodex, protocol.ToolClaude, protocol.ToolMuse, protocol.ToolOMP:
		if e == "" {
			e = protocol.ExecutorCLI
		}
	case protocol.ToolShell:
		if e == "" {
			e = protocol.ExecutorShell
		}
	}
	return t, e
}

func (s *Server) dispatchTodoAsAgentTaskLocked(todo model.Task, nodeID, agentTool, executorType, sourceLabel string) (model.Task, map[string]string, error) {
	tool, execType := normalizeRunnerToolAndExec(agentTool, executorType)
	prompt := strings.TrimSpace(todo.Description)
	if prompt == "" {
		prompt = strings.TrimSpace(todo.Title)
	}
	req := model.CreateTaskRequest{
		Title:        todo.Title,
		Description:  prompt,
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: execType,
		AgentTool:    tool,
		ProjectID:    todo.ProjectID,
		ProjectName:  todo.ProjectName,
		ProjectPath:  todo.ProjectPath,
		WorkingDir:   todo.ProjectPath,
		SourceTodoID: todo.ID,
		SourceLabel:  sourceLabel,
	}
	if strings.TrimSpace(nodeID) != "" {
		req.NodeIDs = []string{strings.TrimSpace(nodeID)}
	}
	if err := s.applyCreateTaskSmartDefaults(&req); err != nil {
		return model.Task{}, nil, err
	}
	s.applySessionReuseForCreateTask(&req)
	created, err := s.store.CreateTask(req)
	if err != nil {
		return model.Task{}, nil, err
	}
	if err := s.store.SetTodoLinkedTask(todo.ID, created.ID); err == nil {
		if updatedTodo, gErr := s.store.GetTask(todo.ID); gErr == nil {
			s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", updatedTodo.ID, "", "", updatedTodo)
		}
	}
	dispatched, dispatchErrs, dErr := s.hub.DispatchTask(created.ID)
	if dispatched.ID != "" {
		created = dispatched
	}
	s.hub.EnrichTask(&created)
	s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", created.ID, "", "", created)
	if created.Blocked {
		s.hub.BroadcastBlockerUpdate("", created.ID, "", created.ID)
		s.hub.NotifyBlockerAsync(created.ID)
	}
	if dErr != nil {
		return created, dispatchErrs, dErr
	}
	return created, dispatchErrs, nil
}

func isTaskStillActiveForRunner(t model.Task) bool {
	switch t.Status {
	case protocol.StatusQueued, protocol.StatusDispatched, protocol.StatusRunning, protocol.StatusWaitingApproval, protocol.StatusPendingConfirm:
		return true
	}
	for _, st := range t.SubTasks {
		switch st.Status {
		case protocol.StatusQueued, protocol.StatusDispatched, protocol.StatusRunning, protocol.StatusWaitingApproval, protocol.StatusPendingConfirm:
			return true
		}
	}
	return false
}

// advanceProjectTodoRunnerLocked inspects the runner and dispatches the next open todo if idle.
// Caller must hold s.todoRunnerMu.
func (s *Server) advanceProjectTodoRunnerLocked(projectKey string) (model.ProjectTodoRunner, error) {
	r, err := s.store.GetProjectTodoRunner(projectKey)
	if err != nil {
		return model.ProjectTodoRunner{}, err
	}
	if r.Status != TodoRunnerStatusRunning && r.Status != TodoRunnerStatusWatching {
		r.OpenTodoCount = s.countOpenTodosForRunner(r)
		return r, nil
	}

	// If currently tracking a task, verify whether it is still running/active
	if r.CurrentTaskID != "" {
		if curTask, tErr := s.store.GetTask(r.CurrentTaskID); tErr == nil {
			if isTaskStillActiveForRunner(curTask) {
				r.Status = TodoRunnerStatusRunning
				r.OpenTodoCount = s.countOpenTodosForRunner(r)
				return r, nil
			}
			// Task is no longer active (e.g. finished before restart or waiting review)
			if curTask.Status == protocol.StatusPendingReview && !r.AutoAdvance {
				r.Status = TodoRunnerStatusRunning
				r.LastMessage = fmt.Sprintf("等待验收通过：%s", r.CurrentTodoTitle)
				r.UpdatedAt = model.NowUnix()
				r, _ = s.store.UpsertProjectTodoRunner(r)
				r.OpenTodoCount = s.countOpenTodosForRunner(r)
				return r, nil
			}
		}
		// Clear stale current task reference
		r.CurrentTaskID = ""
		r.CurrentTodoID = ""
		r.CurrentTodoTitle = ""
	}

	openTodos, err := s.listOpenTodosForProject(r.ProjectKey, r.ProjectID, r.ProjectName, r.ProjectPath)
	if err != nil {
		return r, err
	}
	if len(openTodos) == 0 {
		if r.KeepWatching {
			r.Status = TodoRunnerStatusWatching
			r.LastMessage = "当前待办已全部完成，持续监听新待办…"
		} else {
			r.Status = TodoRunnerStatusStopped
			r.LastMessage = "当前项目待办已全部执行完成"
		}
		r.CurrentTodoID = ""
		r.CurrentTodoTitle = ""
		r.CurrentTaskID = ""
		r.LastError = ""
		r.UpdatedAt = model.NowUnix()
		r, err = s.store.UpsertProjectTodoRunner(r)
		if err == nil {
			s.broadcastRunnerUpdated(r)
		}
		r.OpenTodoCount = 0
		return r, err
	}

	nextTodo := openTodos[0]
	label := fmt.Sprintf("项目待办队列 · %s", srFirstNonEmpty(r.ProjectName, "自动执行"))
	createdTask, dispatchErrs, dErr := s.dispatchTodoAsAgentTaskLocked(nextTodo, r.NodeID, r.AgentTool, r.ExecutorType, label)
	if dErr != nil || len(dispatchErrs) > 0 {
		errText := ""
		if dErr != nil {
			errText = dErr.Error()
		} else {
			for _, v := range dispatchErrs {
				errText = v
				break
			}
		}
		r.Status = TodoRunnerStatusPaused
		r.CurrentTodoID = nextTodo.ID
		r.CurrentTodoTitle = nextTodo.Title
		r.CurrentTaskID = createdTask.ID
		r.LastError = "派发待办失败：" + errText
		r.LastMessage = fmt.Sprintf("已暂停：无法派发「%s」", nextTodo.Title)
		r.UpdatedAt = model.NowUnix()
		r, _ = s.store.UpsertProjectTodoRunner(r)
		s.broadcastRunnerUpdated(r)
		r.OpenTodoCount = len(openTodos)
		return r, nil
	}

	r.Status = TodoRunnerStatusRunning
	r.CurrentTodoID = nextTodo.ID
	r.CurrentTodoTitle = nextTodo.Title
	r.CurrentTaskID = createdTask.ID
	r.LastError = ""
	r.LastMessage = fmt.Sprintf("正在执行：%s", nextTodo.Title)
	r.UpdatedAt = model.NowUnix()
	r, err = s.store.UpsertProjectTodoRunner(r)
	if err == nil {
		s.broadcastRunnerUpdated(r)
	}
	r.OpenTodoCount = len(openTodos)
	return r, err
}

func (s *Server) markLinkedTodoDoneLocked(todoID string) {
	if strings.TrimSpace(todoID) == "" {
		return
	}
	updated, err := s.store.UpdateManualTask(todoID, model.UpdateManualTaskRequest{
		Status: protocol.StatusDone,
	})
	if err == nil {
		s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", updated.ID, "", "", updated)
	}
}

func (s *Server) findRunnerByCurrentTask(taskID string) (model.ProjectTodoRunner, bool) {
	if strings.TrimSpace(taskID) == "" {
		return model.ProjectTodoRunner{}, false
	}
	runners, err := s.store.ListProjectTodoRunners()
	if err != nil {
		return model.ProjectTodoRunner{}, false
	}
	for _, r := range runners {
		if r.CurrentTaskID == taskID {
			return r, true
		}
	}
	return model.ProjectTodoRunner{}, false
}

func (s *Server) handleRunCompletedForTodoRunner(task model.Task, sub model.SubTask, cp protocol.RunCompletedPayload) {
	s.todoRunnerMu.Lock()
	defer s.todoRunnerMu.Unlock()

	r, hasRunner := s.findRunnerByCurrentTask(task.ID)
	succeeded := !sub.Blocked && cp.ExitCode == 0 && (sub.Status == protocol.StatusDone || sub.Status == protocol.StatusPendingReview)

	// A linked task outside the runner can fan out to several nodes.
	if !hasRunner {
		if task.SourceTodoID != "" && task.Status == protocol.StatusDone && sub.Status == protocol.StatusDone && !sub.Blocked && cp.ExitCode == 0 {
			s.markLinkedTodoDoneLocked(task.SourceTodoID)
		}
		return
	}

	if r.Status != TodoRunnerStatusRunning {
		return
	}

	if !succeeded {
		reason := strings.TrimSpace(sub.BlockedReason)
		if reason == "" {
			reason = strings.TrimSpace(cp.ErrorMessage)
		}
		if reason == "" {
			reason = strings.TrimSpace(cp.Summary)
		}
		if reason == "" {
			reason = fmt.Sprintf("任务状态 %s（exit=%d）", sub.Status, cp.ExitCode)
		}
		if r.StopOnError {
			r.Status = TodoRunnerStatusPaused
			r.LastError = reason
			r.LastMessage = fmt.Sprintf("执行受阻已暂停：%s", srFirstNonEmpty(r.CurrentTodoTitle, task.Title))
			r.UpdatedAt = model.NowUnix()
			if saved, err := s.store.UpsertProjectTodoRunner(r); err == nil {
				s.broadcastRunnerUpdated(saved)
			}
			return
		}
	}

	if sub.Status == protocol.StatusPendingReview && !r.AutoAdvance {
		r.LastMessage = fmt.Sprintf("待验收通过后继续：%s", srFirstNonEmpty(r.CurrentTodoTitle, task.Title))
		r.UpdatedAt = model.NowUnix()
		if saved, err := s.store.UpsertProjectTodoRunner(r); err == nil {
			s.broadcastRunnerUpdated(saved)
		}
		return
	}

	// Auto-advance: approve pending_review cleanly so it doesn't clutter Attention, mark todo done, move to next
	if sub.Status == protocol.StatusPendingReview && r.AutoAdvance {
		if approvedSub, err := s.store.ReviewSubTask(sub.ID, "approve", "项目待办持续执行自动完成"); err == nil {
			s.hub.BroadcastEvent(protocol.EventSubTaskUpdated, approvedSub.NodeID, approvedSub.TaskID, approvedSub.ID, approvedSub.LatestRunID, approvedSub)
			if refreshedTask, tErr := s.store.GetTask(approvedSub.TaskID); tErr == nil {
				s.hub.EnrichTask(&refreshedTask)
				s.hub.BroadcastEvent(protocol.EventTaskUpdated, approvedSub.NodeID, refreshedTask.ID, "", "", refreshedTask)
			}
			s.hub.BroadcastBlockerUpdate(approvedSub.NodeID, approvedSub.TaskID, approvedSub.ID, approvedSub.ID)
		}
	}

	todoID := srFirstNonEmpty(r.CurrentTodoID, task.SourceTodoID)
	s.markLinkedTodoDoneLocked(todoID)

	r.CompletedCount++
	r.CurrentTodoID = ""
	r.CurrentTodoTitle = ""
	r.CurrentTaskID = ""
	r.LastError = ""
	r.UpdatedAt = model.NowUnix()
	if _, err := s.store.UpsertProjectTodoRunner(r); err != nil {
		return
	}
	_, _ = s.advanceProjectTodoRunnerLocked(r.ProjectKey)
}

func (s *Server) handleSubTaskApprovedForTodoRunner(task model.Task, sub model.SubTask) {
	s.todoRunnerMu.Lock()
	defer s.todoRunnerMu.Unlock()

	if task.SourceTodoID != "" {
		s.markLinkedTodoDoneLocked(task.SourceTodoID)
	}
	r, hasRunner := s.findRunnerByCurrentTask(task.ID)
	if !hasRunner || r.Status != TodoRunnerStatusRunning {
		return
	}
	if r.CurrentTodoID != "" && r.CurrentTodoID != task.SourceTodoID {
		s.markLinkedTodoDoneLocked(r.CurrentTodoID)
	}
	r.CompletedCount++
	r.CurrentTodoID = ""
	r.CurrentTodoTitle = ""
	r.CurrentTaskID = ""
	r.LastError = ""
	r.UpdatedAt = model.NowUnix()
	if _, err := s.store.UpsertProjectTodoRunner(r); err != nil {
		return
	}
	_, _ = s.advanceProjectTodoRunnerLocked(r.ProjectKey)
}

func (s *Server) handleTaskCancelledOrDeletedForTodoRunner(taskID, reason string) {
	s.todoRunnerMu.Lock()
	defer s.todoRunnerMu.Unlock()

	r, hasRunner := s.findRunnerByCurrentTask(taskID)
	if !hasRunner {
		return
	}
	r.CurrentTaskID = ""
	if r.Status == TodoRunnerStatusRunning {
		r.Status = TodoRunnerStatusPaused
		r.LastMessage = srFirstNonEmpty(reason, "当前执行任务已取消，队列已暂停")
	}
	r.UpdatedAt = model.NowUnix()
	if saved, err := s.store.UpsertProjectTodoRunner(r); err == nil {
		s.broadcastRunnerUpdated(saved)
	}
}

func (s *Server) onTodoChangedForRunner(todo model.Task) {
	if todo.Kind != protocol.TaskKindManual {
		return
	}
	if todo.Status == protocol.StatusDone || todo.Status == protocol.StatusCancelled {
		return
	}
	if todo.ProjectID == "" && todo.ProjectName == "" && todo.ProjectPath == "" {
		return
	}
	s.todoRunnerMu.Lock()
	defer s.todoRunnerMu.Unlock()

	tKey := canonicalProjectKey(todo.ProjectID, todo.ProjectName, todo.ProjectPath)
	r, ok := s.findMatchingRunner(tKey, todo.ProjectID, todo.ProjectName, todo.ProjectPath)
	if !ok {
		return
	}
	if r.Status == TodoRunnerStatusWatching || r.Status == TodoRunnerStatusRunning {
		_, _ = s.advanceProjectTodoRunnerLocked(r.ProjectKey)
	}
}

// HTTP Handlers

func (s *Server) handleGetProjectTodoRunners(w http.ResponseWriter, r *http.Request) {
	qKey := strings.TrimSpace(r.URL.Query().Get("project_key"))
	qID := strings.TrimSpace(r.URL.Query().Get("project_id"))
	qName := strings.TrimSpace(r.URL.Query().Get("project_name"))
	qPath := normalizeProjectPath(r.URL.Query().Get("project_path"))

	runners, err := s.store.ListProjectTodoRunners()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range runners {
		runners[i].OpenTodoCount = s.countOpenTodosForRunner(runners[i])
	}
	if qKey != "" || qID != "" || qName != "" || qPath != "" {
		for _, rn := range runners {
			if projectIdentityMatches(qKey, qID, qName, qPath, rn.ProjectKey, rn.ProjectID, rn.ProjectName, rn.ProjectPath) {
				writeJSON(w, http.StatusOK, map[string]any{"runner": rn})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"runner": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runners": runners})
}

func (s *Server) handleStartProjectTodoRunner(w http.ResponseWriter, r *http.Request) {
	var req model.StartProjectTodoRunnerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	key, pid, pname, ppath, defNode := s.resolveProjectForRunner(req.ProjectKey, req.ProjectID, req.ProjectName, req.ProjectPath)
	if key == "" || key == "__unassigned__" {
		writeErr(w, http.StatusBadRequest, "请先指定有效的目标项目")
		return
	}

	s.todoRunnerMu.Lock()
	defer s.todoRunnerMu.Unlock()

	existing, hasExisting := s.findMatchingRunner(key, pid, pname, ppath)
	runnerKey := key
	if hasExisting && existing.ProjectKey != "" {
		runnerKey = existing.ProjectKey
	}

	autoAdv := true
	if req.AutoAdvance != nil {
		autoAdv = *req.AutoAdvance
	} else if hasExisting {
		autoAdv = existing.AutoAdvance
	}
	keepWatch := true
	if req.KeepWatching != nil {
		keepWatch = *req.KeepWatching
	} else if hasExisting {
		keepWatch = existing.KeepWatching
	}
	stopErr := true
	if req.StopOnError != nil {
		stopErr = *req.StopOnError
	} else if hasExisting {
		stopErr = existing.StopOnError
	}

	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" && hasExisting {
		nodeID = existing.NodeID
	}
	if nodeID == "" {
		nodeID = defNode
	}
	tool := strings.TrimSpace(req.AgentTool)
	if tool == "" && hasExisting {
		tool = existing.AgentTool
	}
	if tool == "" {
		tool = protocol.ToolAuto
	}
	execType := strings.TrimSpace(req.ExecutorType)
	if execType == "" && hasExisting {
		execType = existing.ExecutorType
	}
	if execType == "" {
		execType = "auto"
	}

	now := model.NowUnix()
	startedAt := now
	completedCnt := 0
	if hasExisting && (existing.Status == TodoRunnerStatusRunning || existing.Status == TodoRunnerStatusWatching || existing.Status == TodoRunnerStatusPaused) {
		if existing.StartedAt > 0 {
			startedAt = existing.StartedAt
		}
		completedCnt = existing.CompletedCount
	}

	curTaskID := ""
	curTodoID := ""
	curTodoTitle := ""
	if hasExisting && existing.CurrentTaskID != "" {
		if ct, err := s.store.GetTask(existing.CurrentTaskID); err == nil && isTaskStillActiveForRunner(ct) {
			curTaskID = existing.CurrentTaskID
			curTodoID = existing.CurrentTodoID
			curTodoTitle = existing.CurrentTodoTitle
		}
	}

	runner := model.ProjectTodoRunner{
		ProjectKey:       runnerKey,
		ProjectID:        srFirstNonEmpty(pid, existing.ProjectID),
		ProjectName:      srFirstNonEmpty(pname, existing.ProjectName),
		ProjectPath:      srFirstNonEmpty(ppath, existing.ProjectPath),
		Status:           TodoRunnerStatusWatching,
		NodeID:           nodeID,
		AgentTool:        tool,
		ExecutorType:     execType,
		AutoAdvance:      autoAdv,
		KeepWatching:     keepWatch,
		StopOnError:      stopErr,
		CurrentTodoID:    curTodoID,
		CurrentTodoTitle: curTodoTitle,
		CurrentTaskID:    curTaskID,
		CompletedCount:   completedCnt,
		LastError:        "",
		LastMessage:      "已开启项目待办持续执行",
		StartedAt:        startedAt,
		UpdatedAt:        now,
	}
	saved, err := s.store.UpsertProjectTodoRunner(runner)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	advanced, err := s.advanceProjectTodoRunnerLocked(saved.ProjectKey)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runner": advanced})
}

func (s *Server) handleStopProjectTodoRunner(w http.ResponseWriter, r *http.Request) {
	var req model.StopProjectTodoRunnerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	s.todoRunnerMu.Lock()
	existing, ok := s.findMatchingRunner(req.ProjectKey, req.ProjectID, req.ProjectName, req.ProjectPath)
	if !ok {
		s.todoRunnerMu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"runner": nil, "stopped": true})
		return
	}
	cancelTaskID := ""
	if req.CancelCurrent && existing.CurrentTaskID != "" {
		cancelTaskID = existing.CurrentTaskID
	}
	existing.Status = TodoRunnerStatusStopped
	existing.LastError = ""
	existing.LastMessage = "已停止持续执行"
	if req.CancelCurrent {
		existing.CurrentTaskID = ""
		existing.CurrentTodoID = ""
		existing.CurrentTodoTitle = ""
	}
	existing.UpdatedAt = model.NowUnix()
	saved, err := s.store.UpsertProjectTodoRunner(existing)
	s.todoRunnerMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if cancelTaskID != "" {
		s.cancelTaskActiveWork(cancelTaskID)
		if cancelled, cErr := s.store.CancelTask(cancelTaskID); cErr == nil {
			s.hub.EnrichTask(&cancelled)
			s.hub.BroadcastEvent(protocol.EventTaskUpdated, "", cancelled.ID, "", "", cancelled)
			s.hub.BroadcastBlockerUpdate("", cancelled.ID, "", cancelled.ID)
		}
	}

	s.broadcastRunnerUpdated(saved)
	saved.OpenTodoCount = s.countOpenTodosForRunner(saved)
	writeJSON(w, http.StatusOK, map[string]any{"runner": saved, "stopped": true})
}

func (s *Server) handleExecuteTodo(w http.ResponseWriter, r *http.Request) {
	todoID := r.PathValue("id")
	todo, err := s.store.GetTask(todoID)
	if errors.Is(err, db.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "todo not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if todo.Kind != protocol.TaskKindManual {
		writeErr(w, http.StatusBadRequest, "task is not a manual todo")
		return
	}
	var req model.ExecuteTodoRequest
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}

	s.todoRunnerMu.Lock()
	created, dispatchErrs, dErr := s.dispatchTodoAsAgentTaskLocked(todo, req.NodeID, req.AgentTool, req.ExecutorType, "灵镜 · 待办派发")
	s.todoRunnerMu.Unlock()

	if dErr != nil && created.ID == "" {
		writeErr(w, http.StatusBadRequest, dErr.Error())
		return
	}
	updatedTodo, _ := s.store.GetTask(todo.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"task":            created,
		"todo":            updatedTodo,
		"dispatch_errors": dispatchErrs,
	})
}
