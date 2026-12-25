package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func doJSONReq(t *testing.T, method, url string, body any) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode json: %v", err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	return resp
}

func TestProjectTodosAndContinuousRunner(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// 1. Register node and connect simulated daemon WS with a project "Visor"
	node, err := store.CreateNodeDirect(model.Node{
		ID:           "node_runner_1",
		Name:         "主力Mac",
		Status:       protocol.NodeStatusIdle,
		Capabilities: []string{"macos", "codex-cli", "antigravity-cli"},
	}, "tok_runner_1")
	if err != nil {
		t.Fatalf("CreateNodeDirect: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/node?node_id=" + node.ID + "&token=tok_runner_1"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial node ws: %v", err)
	}
	defer wsConn.Close()

	// Send node heartbeat advertising project Visor
	hbPayload, _ := json.Marshal(protocol.NodeHeartbeatPayload{
		Status: protocol.NodeStatusIdle,
		Projects: []protocol.LocalProject{{
			ID:     "proj_visor",
			Name:   "Visor",
			Path:   "/Users/demo/projects/Visor",
			Source: "antigravity",
		}},
	})
	if err := wsConn.WriteJSON(protocol.WSEnvelope{
		Type:    protocol.MsgNodeHeartbeat,
		NodeID:  node.ID,
		Payload: hbPayload,
	}); err != nil {
		t.Fatalf("write heartbeat: %v", err)
	}
	time.Sleep(80 * time.Millisecond)

	// Collect dispatched task envelopes from daemon WS
	dispatchedCh := make(chan protocol.WSEnvelope, 8)
	go func() {
		for {
			var env protocol.WSEnvelope
			if err := wsConn.ReadJSON(&env); err != nil {
				return
			}
			if env.Type == protocol.MsgTaskDispatch {
				dispatchedCh <- env
			}
		}
	}()

	// 2. Create 2 todos under project Visor + 1 personal todo WITHOUT a project
	createTodo := func(payload map[string]any) model.Task {
		resp := doJSONReq(t, http.MethodPost, ts.URL+"/api/v1/tasks", payload)
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 creating todo, got %d", resp.StatusCode)
		}
		var out struct {
			Task model.Task `json:"task"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatalf("decode todo: %v", err)
		}
		return out.Task
	}

	todo1 := createTodo(map[string]any{
		"title":        "补齐登录单测",
		"description":  "给登录模块增加边界条件单测",
		"kind":         "manual",
		"project_id":   "proj_visor",
		"project_name": "Visor",
		"project_path": "/Users/demo/projects/Visor",
	})
	time.Sleep(1100 * time.Millisecond) // ensure distinct created_at for deterministic FIFO order
	todo2 := createTodo(map[string]any{
		"title":        "优化错误提示文案",
		"kind":         "manual",
		"project_name": "Visor",
	})
	personalTodo := createTodo(map[string]any{
		"title": "晚上去超市买牛奶",
		"kind":  "manual",
	})

	if todo1.ProjectID != "proj_visor" || todo1.ProjectName != "Visor" || todo1.ProjectPath != "/Users/demo/projects/Visor" {
		t.Fatalf("todo1 project fields mismatch: %+v", todo1)
	}
	if todo2.ProjectID != "proj_visor" || todo2.ProjectPath != "/Users/demo/projects/Visor" {
		t.Fatalf("expected todo2 to enrich project_id/path from node, got: id=%q path=%q", todo2.ProjectID, todo2.ProjectPath)
	}
	if personalTodo.ProjectID != "" || personalTodo.ProjectName != "" || personalTodo.ProjectPath != "" {
		t.Fatalf("expected personal todo to stay unassigned, got: %+v", personalTodo)
	}

	// Verify personal todo can be moved into a project and cleared back to unassigned
	moveProjName := "Visor"
	respPatch := doJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/tasks/"+personalTodo.ID, map[string]any{
		"project_name": moveProjName,
	})
	var movedTodo model.Task
	_ = json.NewDecoder(respPatch.Body).Decode(&movedTodo)
	respPatch.Body.Close()
	if movedTodo.ProjectID != "proj_visor" || movedTodo.ProjectName != "Visor" {
		t.Fatalf("expected moved todo in Visor, got %+v", movedTodo)
	}
	respClear := doJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/tasks/"+personalTodo.ID, map[string]any{
		"clear_project": true,
	})
	var clearedTodo model.Task
	_ = json.NewDecoder(respClear.Body).Decode(&clearedTodo)
	respClear.Body.Close()
	if clearedTodo.ProjectID != "" || clearedTodo.ProjectName != "" || clearedTodo.ProjectPath != "" {
		t.Fatalf("expected cleared todo to have no project, got %+v", clearedTodo)
	}

	// 3. Verify project overview & detail include project todos (and exclude personal todo)
	respDet := doJSONReq(t, http.MethodGet, ts.URL+"/api/v1/projects/detail?key=proj_visor", nil)
	var detail model.ProjectDetailResponse
	if err := json.NewDecoder(respDet.Body).Decode(&detail); err != nil {
		t.Fatalf("decode project detail: %v", err)
	}
	respDet.Body.Close()
	if detail.Project.TodoOpenCount != 2 || len(detail.Todos) != 2 {
		t.Fatalf("expected 2 open todos in project detail, got open=%d len=%d", detail.Project.TodoOpenCount, len(detail.Todos))
	}
	if detail.Todos[0].ID != todo1.ID || detail.Todos[1].ID != todo2.ID {
		t.Fatalf("expected FIFO todo order [todo1, todo2], got [%s, %s]", detail.Todos[0].ID, detail.Todos[1].ID)
	}

	// 4. Start continuous Project Todo Runner
	respStart := doJSONReq(t, http.MethodPost, ts.URL+"/api/v1/projects/todo-runner/start", map[string]any{
		"project_key":   "proj_visor",
		"agent_tool":    "codex",
		"auto_advance":  true,
		"keep_watching": true,
		"stop_on_error": true,
	})
	var startOut struct {
		Runner model.ProjectTodoRunner `json:"runner"`
	}
	if err := json.NewDecoder(respStart.Body).Decode(&startOut); err != nil {
		t.Fatalf("decode start runner: %v", err)
	}
	respStart.Body.Close()
	if startOut.Runner.Status != "running" || startOut.Runner.CurrentTodoID != todo1.ID || startOut.Runner.CurrentTaskID == "" {
		t.Fatalf("expected runner running todo1, got %+v", startOut.Runner)
	}

	// Daemon receives dispatch for todo1
	var env1 protocol.WSEnvelope
	select {
	case env1 = <-dispatchedCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for todo1 dispatch")
	}
	if env1.TaskID != startOut.Runner.CurrentTaskID {
		t.Fatalf("dispatched task mismatch: got %s want %s", env1.TaskID, startOut.Runner.CurrentTaskID)
	}

	// Complete todo1 with pending_review & exit_code=0 -> should auto-approve, mark todo1 done, and dispatch todo2!
	completePayload1, _ := json.Marshal(protocol.RunCompletedPayload{
		Status:   protocol.StatusPendingReview,
		ExitCode: 0,
		Summary:  "已补齐全部登录边界单测",
	})
	if err := wsConn.WriteJSON(protocol.WSEnvelope{
		Type:      protocol.MsgRunCompleted,
		NodeID:    node.ID,
		TaskID:    env1.TaskID,
		SubTaskID: env1.SubTaskID,
		RunID:     env1.RunID,
		Payload:   completePayload1,
	}); err != nil {
		t.Fatalf("send run.completed 1: %v", err)
	}

	// Daemon should automatically receive dispatch for todo2!
	var env2 protocol.WSEnvelope
	select {
	case env2 = <-dispatchedCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for auto-advanced todo2 dispatch")
	}
	t1After, _ := store.GetTask(todo1.ID)
	if t1After.Status != protocol.StatusDone {
		t.Fatalf("expected todo1 auto-marked done, got %s", t1After.Status)
	}
	agentTask1, _ := store.GetTask(env1.TaskID)
	if agentTask1.Status != protocol.StatusDone || agentTask1.SourceTodoID != todo1.ID {
		t.Fatalf("expected agentTask1 auto-approved done with source_todo_id, got status=%s source=%s", agentTask1.Status, agentTask1.SourceTodoID)
	}

	// Complete todo2 cleanly -> runner should enter "watching" with completed_count=2
	completePayload2, _ := json.Marshal(protocol.RunCompletedPayload{
		Status:   protocol.StatusDone,
		ExitCode: 0,
		Summary:  "已优化全部错误提示文案",
	})
	if err := wsConn.WriteJSON(protocol.WSEnvelope{
		Type:      protocol.MsgRunCompleted,
		NodeID:    node.ID,
		TaskID:    env2.TaskID,
		SubTaskID: env2.SubTaskID,
		RunID:     env2.RunID,
		Payload:   completePayload2,
	}); err != nil {
		t.Fatalf("send run.completed 2: %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r, err := store.GetProjectTodoRunner("proj_visor")
		if err == nil && r.Status == "watching" && r.CompletedCount == 2 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	rWatch, err := store.GetProjectTodoRunner("proj_visor")
	if err != nil || rWatch.Status != "watching" || rWatch.CompletedCount != 2 {
		t.Fatalf("expected runner in watching state with completed=2, got %+v (err=%v)", rWatch, err)
	}

	// 5. While watching, add a brand new todo3 to Visor -> should auto-dispatch immediately!
	todo3 := createTodo(map[string]any{
		"title":        "给导出按钮加上 loading 态",
		"kind":         "manual",
		"project_name": "Visor",
	})
	var env3 protocol.WSEnvelope
	select {
	case env3 = <-dispatchedCh:
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for watching runner to auto-dispatch newly added todo3")
	}

	// Fail todo3 -> runner should pause and keep todo3 open!
	failPayload3, _ := json.Marshal(protocol.RunCompletedPayload{
		Status:       protocol.StatusFailed,
		ExitCode:     1,
		ErrorMessage: "compile failed: missing import",
	})
	if err := wsConn.WriteJSON(protocol.WSEnvelope{
		Type:      protocol.MsgRunCompleted,
		NodeID:    node.ID,
		TaskID:    env3.TaskID,
		SubTaskID: env3.SubTaskID,
		RunID:     env3.RunID,
		Payload:   failPayload3,
	}); err != nil {
		t.Fatalf("send run.completed 3 (fail): %v", err)
	}

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		r, err := store.GetProjectTodoRunner("proj_visor")
		if err == nil && r.Status == "paused" {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	rPaused, _ := store.GetProjectTodoRunner("proj_visor")
	if rPaused.Status != "paused" || !strings.Contains(rPaused.LastError, "compile failed") {
		t.Fatalf("expected runner paused on error, got %+v", rPaused)
	}
	t3After, _ := store.GetTask(todo3.ID)
	if t3After.Status == protocol.StatusDone {
		t.Fatalf("expected failed todo3 to stay open, got done")
	}

	// 6. Stop runner cleanly
	respStop := doJSONReq(t, http.MethodPost, ts.URL+"/api/v1/projects/todo-runner/stop", map[string]any{
		"project_key": "proj_visor",
	})
	respStop.Body.Close()
	rStopped, _ := store.GetProjectTodoRunner("proj_visor")
	if rStopped.Status != "stopped" {
		t.Fatalf("expected stopped runner, got %+v", rStopped)
	}

	// 7. Single-todo execute works for unassigned personal todo too
	respExec := doJSONReq(t, http.MethodPost, ts.URL+"/api/v1/tasks/"+personalTodo.ID+"/execute", map[string]any{
		"agent_tool": "codex",
	})
	if respExec.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 executing single todo, got %d", respExec.StatusCode)
	}
	var execOut struct {
		Task model.Task `json:"task"`
		Todo model.Task `json:"todo"`
	}
	_ = json.NewDecoder(respExec.Body).Decode(&execOut)
	respExec.Body.Close()
	if execOut.Task.ID == "" || execOut.Todo.LinkedTaskID != execOut.Task.ID {
		t.Fatalf("expected single todo execute to link task, got %+v", execOut)
	}
}

func TestManualTodoEditClearDescriptionAndStagedControllerDispatch(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// 1. Register an idle node so direct controller command can dispatch
	_, err := store.CreateNodeDirect(model.Node{
		ID:           "node_todo_stage_1",
		Name:         "主力Mac",
		Status:       protocol.NodeStatusIdle,
		Capabilities: []string{"macos", "codex-cli"},
	}, "tok_stage_1")
	if err != nil {
		t.Fatalf("CreateNodeDirect: %v", err)
	}

	// 2. Create manual todo
	respCreate := doJSONReq(t, http.MethodPost, ts.URL+"/api/v1/tasks", map[string]any{
		"title": "google  视频调研",
		"kind":  "manual",
	})
	if respCreate.StatusCode != http.StatusCreated {
		t.Fatalf("create todo status=%d", respCreate.StatusCode)
	}
	var createdOut struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(respCreate.Body).Decode(&createdOut)
	respCreate.Body.Close()
	todo := createdOut.Task

	// 3. Edit title & description
	respEdit := doJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/tasks/"+todo.ID, map[string]any{
		"title":       "Google 视频调研",
		"description": "重点对比 Veo 与 Gemini Omni 接口",
	})
	var edited model.Task
	_ = json.NewDecoder(respEdit.Body).Decode(&edited)
	respEdit.Body.Close()
	if edited.Title != "Google 视频调研" || edited.Description != "重点对比 Veo 与 Gemini Omni 接口" {
		t.Fatalf("expected updated title & description, got %+v", edited)
	}

	// 4. Patch only status should preserve description
	respStatus := doJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/tasks/"+todo.ID, map[string]any{
		"status": "done",
	})
	var doneTodo model.Task
	_ = json.NewDecoder(respStatus.Body).Decode(&doneTodo)
	respStatus.Body.Close()
	if doneTodo.Status != "done" || doneTodo.Description != "重点对比 Veo 与 Gemini Omni 接口" {
		t.Fatalf("expected description preserved when omitted, got %+v", doneTodo)
	}

	// 5. Explicit empty description should clear description and restore to todo
	respClear := doJSONReq(t, http.MethodPatch, ts.URL+"/api/v1/tasks/"+todo.ID, map[string]any{
		"status":      "todo",
		"description": "",
	})
	var cleared model.Task
	_ = json.NewDecoder(respClear.Body).Decode(&cleared)
	respClear.Body.Close()
	if cleared.Status != "todo" || cleared.Description != "" {
		t.Fatalf("expected description cleared cleanly, got %+v", cleared)
	}

	// 6. Stage todo into /api/v1/controller/command with source_todo_id -> links task & sets SourceTodoID
	respCmd := doJSONReq(t, http.MethodPost, ts.URL+"/api/v1/controller/command", map[string]any{
		"command":         "Google 视频调研：输出对比表格",
		"direct_dispatch": true,
		"preferred_tool":  "codex",
		"source_todo_id":  todo.ID,
	})
	if respCmd.StatusCode != http.StatusCreated {
		t.Fatalf("controller command status=%d", respCmd.StatusCode)
	}
	var cmdOut struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(respCmd.Body).Decode(&cmdOut)
	respCmd.Body.Close()
	if cmdOut.Task.ID == "" || cmdOut.Task.SourceTodoID != todo.ID {
		t.Fatalf("expected dispatched task with source_todo_id=%s, got %+v", todo.ID, cmdOut.Task)
	}
	refreshedTodo, err := store.GetTask(todo.ID)
	if err != nil {
		t.Fatalf("GetTask todo: %v", err)
	}
	if refreshedTodo.LinkedTaskID != cmdOut.Task.ID {
		t.Fatalf("expected todo linked_task_id=%s, got %q", cmdOut.Task.ID, refreshedTodo.LinkedTaskID)
	}
}
