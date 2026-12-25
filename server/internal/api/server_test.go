package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/api"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func setupTestServer(t *testing.T) (*httptest.Server, *db.Store, *hub.Hub) {
	t.Helper()
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	artifactsDir := t.TempDir()
	h := hub.New(store, artifactsDir)
	srv := api.NewServer(store, h, artifactsDir)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		ts.Close()
		h.Close()
		_ = store.Close()
	})
	return ts, store, h
}

func postJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	return resp
}

func TestPairingAndOneTimeCode(t *testing.T) {
	ts, _, _ := setupTestServer(t)

	// 1. Create pair code
	resp := postJSON(t, ts.URL+"/api/v1/pair-codes", map[string]any{})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", resp.StatusCode)
	}
	var pc model.PairCode
	_ = json.NewDecoder(resp.Body).Decode(&pc)
	resp.Body.Close()
	if len(pc.Code) != 6 {
		t.Fatalf("expected 6-digit code, got %q", pc.Code)
	}

	// 2. Redeem pair code
	pairResp := postJSON(t, ts.URL+"/api/v1/nodes/pair", model.PairNodeRequest{
		Code:         pc.Code,
		Name:         "小A",
		GroupName:    "小A",
		RoleTag:      "技术",
		OS:           "macos",
		Capabilities: []string{"macos", "三端测试"},
	})
	if pairResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on pair, got %d", pairResp.StatusCode)
	}
	var paired model.PairNodeResponse
	_ = json.NewDecoder(pairResp.Body).Decode(&paired)
	pairResp.Body.Close()
	if paired.NodeID == "" || !strings.HasPrefix(paired.Token, "inst_") {
		t.Fatalf("unexpected pair response: %+v", paired)
	}

	// 3. Reusing the same code must fail
	pairResp2 := postJSON(t, ts.URL+"/api/v1/nodes/pair", model.PairNodeRequest{
		Code: pc.Code,
		Name: "恶意节点",
	})
	pairResp2.Body.Close()
	if pairResp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reused code, got %d", pairResp2.StatusCode)
	}
}

func TestManualTodoAndFanoutLifecycleWithRetryHistory(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// Seed 2 nodes and connect them via real WebSocket
	nodeA, err := store.CreateNodeDirect(model.Node{
		ID: "node_a", Name: "小A", GroupName: "小A", RoleTag: "技术",
		Capabilities: []string{"macos", "三端测试"},
	}, "tok_a")
	if err != nil {
		t.Fatalf("create nodeA: %v", err)
	}
	nodeB, err := store.CreateNodeDirect(model.Node{
		ID: "node_b", Name: "小B", GroupName: "小B", RoleTag: "技术",
		Capabilities: []string{"macos", "三端测试"},
	}, "tok_b")
	if err != nil {
		t.Fatalf("create nodeB: %v", err)
	}

	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	connA, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_a", nil)
	if err != nil {
		t.Fatalf("dial nodeA: %v", err)
	}
	defer connA.Close()
	connB, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_b", nil)
	if err != nil {
		t.Fatalf("dial nodeB: %v", err)
	}
	defer connB.Close()

	// 1. Manual Todo
	mResp := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title: "剪辑旅行集锦",
		Kind:  protocol.TaskKindManual,
	})
	var mOut struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(mResp.Body).Decode(&mOut)
	mResp.Body.Close()
	if mOut.Task.Status != protocol.StatusTodo {
		t.Fatalf("expected manual status todo, got %s", mOut.Task.Status)
	}

	// 2. Multi-node fanout by capability tag with confirmation gate
	fResp := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title:           "三端性能测试：多场景实测",
		Description:     "运行多场景性能采集脚本",
		Kind:            protocol.TaskKindMultiFanout,
		ExecutorType:    protocol.ExecutorShell,
		RequiresConfirm: true,
		CapabilityTag:   "三端测试",
	})
	var fOut struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(fResp.Body).Decode(&fOut)
	fResp.Body.Close()
	if fOut.Task.Status != protocol.StatusPendingConfirm || fOut.Task.TotalCount != 2 {
		t.Fatalf("expected pending_confirm with 2 subtasks, got %s (%d)", fOut.Task.Status, fOut.Task.TotalCount)
	}

	// 3. Confirm dispatch -> both WS nodes receive task.dispatch
	cResp := postJSON(t, ts.URL+"/api/v1/tasks/"+fOut.Task.ID+"/confirm", map[string]any{})
	cResp.Body.Close()
	if cResp.StatusCode != http.StatusOK {
		t.Fatalf("confirm failed: %d", cResp.StatusCode)
	}

	readDispatch := func(c *websocket.Conn) protocol.WSEnvelope {
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		_, raw, err := c.ReadMessage()
		if err != nil {
			t.Fatalf("read ws dispatch: %v", err)
		}
		var env protocol.WSEnvelope
		_ = json.Unmarshal(raw, &env)
		if env.Type != protocol.MsgTaskDispatch {
			t.Fatalf("expected task.dispatch, got %s", env.Type)
		}
		return env
	}

	envA := readDispatch(connA)
	envB := readDispatch(connB)

	// Node A reports started, log, completed
	sendComplete := func(c *websocket.Conn, env protocol.WSEnvelope, summary string) {
		startBytes, _ := json.Marshal(protocol.WSEnvelope{
			Type: protocol.MsgRunStarted, TaskID: env.TaskID, SubTaskID: env.SubTaskID, RunID: env.RunID,
		})
		_ = c.WriteMessage(websocket.TextMessage, startBytes)

		logP, _ := json.Marshal(protocol.RunLogPayload{Stream: "stdout", Chunk: "FPS=60.0\n"})
		logBytes, _ := json.Marshal(protocol.WSEnvelope{
			Type: protocol.MsgRunLog, TaskID: env.TaskID, SubTaskID: env.SubTaskID, RunID: env.RunID, Payload: logP,
		})
		_ = c.WriteMessage(websocket.TextMessage, logBytes)

		compP, _ := json.Marshal(protocol.RunCompletedPayload{Status: protocol.StatusPendingReview, ExitCode: 0, Summary: summary})
		compBytes, _ := json.Marshal(protocol.WSEnvelope{
			Type: protocol.MsgRunCompleted, TaskID: env.TaskID, SubTaskID: env.SubTaskID, RunID: env.RunID, Payload: compP,
		})
		_ = c.WriteMessage(websocket.TextMessage, compBytes)
	}

	sendComplete(connA, envA, "小A 测试完成：平均 60 FPS")
	sendComplete(connB, envB, "小B 测试完成：平均 59.5 FPS")
	time.Sleep(150 * time.Millisecond)

	// Reject node A -> triggers attempt #2 without overwriting attempt #1
	rejResp := postJSON(t, ts.URL+"/api/v1/subtasks/"+envA.SubTaskID+"/review", model.ReviewRequest{
		Action:  "reject",
		Comment: "补充第3节课内存峰值",
	})
	rejResp.Body.Close()
	if rejResp.StatusCode != http.StatusOK {
		t.Fatalf("reject failed: %d", rejResp.StatusCode)
	}

	envA2 := readDispatch(connA)
	if envA2.RunID == envA.RunID {
		t.Fatalf("expected new run ID on retry")
	}
	sendComplete(connA, envA2, "小A 补充内存峰值 312MB")
	time.Sleep(150 * time.Millisecond)

	// Check runs history preserves both attempts
	runs, err := store.ListRunsBySubTask(envA.SubTaskID)
	if err != nil || len(runs) != 2 {
		t.Fatalf("expected 2 preserved runs, got %d (err=%v)", len(runs), err)
	}

	// Approve both -> Task status becomes done (2/2)
	postJSON(t, ts.URL+"/api/v1/subtasks/"+envA.SubTaskID+"/review", model.ReviewRequest{Action: "approve"}).Body.Close()
	postJSON(t, ts.URL+"/api/v1/subtasks/"+envB.SubTaskID+"/review", model.ReviewRequest{Action: "approve"}).Body.Close()

	finalTask, err := store.GetTask(fOut.Task.ID)
	if err != nil {
		t.Fatalf("get final task: %v", err)
	}
	if finalTask.Status != protocol.StatusDone || finalTask.CompletedCount != 2 || finalTask.TotalCount != 2 {
		t.Fatalf("expected done 2/2, got %s %d/%d", finalTask.Status, finalTask.CompletedCount, finalTask.TotalCount)
	}
	_ = nodeA
	_ = nodeB
}

func TestAttachmentUploadValidationAndMultiImageDispatch(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// 1x1 valid PNG pixel
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")

	uploadMultipart := func(filename string, data []byte) *http.Response {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, err := w.CreateFormFile("file", filename)
		if err != nil {
			t.Fatalf("create form file: %v", err)
		}
		_, _ = part.Write(data)
		_ = w.Close()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/attachments", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("upload %s: %v", filename, err)
		}
		return resp
	}

	// 1. Non-image file must be rejected with 400
	badResp := uploadMultipart("notes.txt", []byte("not an image file"))
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-image upload, got %d", badResp.StatusCode)
	}

	// 2. Upload 2 valid PNG screenshots
	var attIDs []string
	for _, fname := range []string{"err_1.png", "err_2.png"} {
		resp := uploadMultipart(fname, pngBytes)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("expected 201 for %s, got %d", fname, resp.StatusCode)
		}
		var att model.Attachment
		_ = json.NewDecoder(resp.Body).Decode(&att)
		resp.Body.Close()
		if !strings.HasPrefix(att.ID, "att_") || att.MimeType != "image/png" || !strings.HasPrefix(att.URL, "/artifacts/uploads/") {
			t.Fatalf("unexpected attachment response: %+v", att)
		}
		attIDs = append(attIDs, att.ID)
	}

	// 3. Connect an online node and dispatch an image-only controller command
	_, err := store.CreateNodeDirect(model.Node{
		ID: "node_agy", Name: "主力Mac", GroupName: "主控", RoleTag: "技术",
		Capabilities: []string{"macos", "antigravity-cli"},
	}, "tok_agy")
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_agy", nil)
	if err != nil {
		t.Fatalf("dial node: %v", err)
	}
	defer conn.Close()
	time.Sleep(80 * time.Millisecond)

	cmdResp := postJSON(t, ts.URL+"/api/v1/controller/command", model.ControllerCommandRequest{
		Command:         "", // image-only send should auto-generate analysis prompt
		AttachmentIDs:   attIDs,
		RequiresConfirm: false,
	})
	if cmdResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on image controller command, got %d", cmdResp.StatusCode)
	}
	var cmdOut struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(cmdResp.Body).Decode(&cmdOut)
	cmdResp.Body.Close()
	if cmdOut.Task.AgentTool != protocol.ToolAntigravity || len(cmdOut.Task.SubTasks) != 1 || len(cmdOut.Task.SubTasks[0].Attachments) != 2 {
		t.Fatalf("expected antigravity task with 2 attachments, got %+v", cmdOut.Task)
	}

	// 4. Verify daemon receives task.dispatch over WS with embedded base64 bytes for both images
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws dispatch: %v", err)
	}
	var env protocol.WSEnvelope
	_ = json.Unmarshal(raw, &env)
	if env.Type != protocol.MsgTaskDispatch {
		t.Fatalf("expected task.dispatch, got %s", env.Type)
	}
	var dp protocol.TaskDispatchPayload
	_ = json.Unmarshal(env.Payload, &dp)
	if len(dp.Attachments) != 2 || dp.Attachments[0].DataB64 == "" || dp.Attachments[1].DataB64 == "" {
		t.Fatalf("expected 2 dispatched attachments with inline base64, got %+v", dp.Attachments)
	}

	// 5. Verify thread messages include the controller's uploaded artifact images
	msgs, err := store.ListThreadMessages("node_agy", cmdOut.Task.ID, cmdOut.Task.SubTasks[0].ID, 20)
	if err != nil {
		t.Fatalf("list thread msgs: %v", err)
	}
	artCount := 0
	for _, m := range msgs {
		if m.MsgType == "artifact" {
			artCount++
		}
	}
	if artCount != 2 {
		t.Fatalf("expected 2 artifact thread messages, got %d", artCount)
	}
}

func TestAgyConversationDirectFollowUpAndMultiTurnThread(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	_, err := store.CreateNodeDirect(model.Node{
		ID: "node_mac", Name: "主力Mac", GroupName: "主控", RoleTag: "技术",
		Capabilities: []string{"macos", "antigravity-cli", "antigravity-app"},
	}, "tok_mac")
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	// Offline node returns 409 Conflict
	offResp := postJSON(t, ts.URL+"/api/v1/nodes/node_mac/antigravity/conversations/conv_abc123/messages", map[string]any{
		"content": "继续排查这个问题",
	})
	offResp.Body.Close()
	if offResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 when node offline, got %d", offResp.StatusCode)
	}

	// Connect daemon WS
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_mac", nil)
	if err != nil {
		t.Fatalf("dial node: %v", err)
	}
	defer conn.Close()
	time.Sleep(80 * time.Millisecond)

	// Empty message rejected with 400
	badResp := postJSON(t, ts.URL+"/api/v1/nodes/node_mac/antigravity/conversations/conv_abc123/messages", map[string]any{
		"content": "   ",
	})
	badResp.Body.Close()
	if badResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 on blank content, got %d", badResp.StatusCode)
	}

	// Send direct follow-up into Antigravity conversation
	convID := "11111111-2222-3333-4444-555555555555"
	// No live session in the heartbeat. A saved CLI binding must win over the installed GUI.
	if _, err := store.CreateTask(model.CreateTaskRequest{
		Title: "原对话", NodeIDs: []string{"node_mac"}, AgentTool: protocol.ToolAntigravity, ExecutorType: protocol.ExecutorCLI,
		ProjectID: "proj_visor", WorkingDir: "/tmp/visor", ConversationID: convID,
	}); err != nil {
		t.Fatal(err)
	}
	okResp := postJSON(t, ts.URL+"/api/v1/nodes/node_mac/antigravity/conversations/"+convID+"/messages", map[string]any{
		"content":     "把刚才的修复补上单测",
		"title":       "任务详情修复",
		"project_id":  "proj_visor",
		"working_dir": "/tmp/visor",
	})
	if okResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", okResp.StatusCode)
	}
	var out struct {
		OK             bool       `json:"ok"`
		ConversationID string     `json:"conversation_id"`
		Task           model.Task `json:"task"`
	}
	_ = json.NewDecoder(okResp.Body).Decode(&out)
	okResp.Body.Close()
	if !out.OK || out.ConversationID != convID || len(out.Task.SubTasks) != 1 || out.Task.SubTasks[0].ConversationID != convID {
		t.Fatalf("unexpected response: %+v", out)
	}

	// Verify daemon receives task.dispatch carrying conversation_id
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws dispatch: %v", err)
	}
	var env protocol.WSEnvelope
	_ = json.Unmarshal(raw, &env)
	var dp protocol.TaskDispatchPayload
	_ = json.Unmarshal(env.Payload, &dp)
	if env.Type != protocol.MsgTaskDispatch || dp.ConversationID != convID || dp.AgentTool != protocol.ToolAntigravity || dp.ExecutorType != protocol.ExecutorCLI {
		t.Fatalf("unexpected dispatch payload: type=%s payload=%+v", env.Type, dp)
	}

	// Complete first run, then send a second turn on the subtask thread and confirm conversation_id persists
	compP, _ := json.Marshal(protocol.RunCompletedPayload{
		Status:   protocol.StatusDone,
		ExitCode: 0,
		Summary:  "已补齐单测",
	})
	compBytes, _ := json.Marshal(protocol.WSEnvelope{
		Type:      protocol.MsgRunCompleted,
		TaskID:    dp.TaskID,
		SubTaskID: dp.SubTaskID,
		RunID:     dp.RunID,
		Payload:   compP,
	})
	_ = conn.WriteMessage(websocket.TextMessage, compBytes)
	time.Sleep(120 * time.Millisecond)

	msgResp := postJSON(t, ts.URL+"/api/v1/nodes/node_mac/messages", model.SendMessageRequest{
		TaskID:    dp.TaskID,
		SubTaskID: dp.SubTaskID,
		Content:   "顺便检查一下边界条件",
	})
	msgResp.Body.Close()
	if msgResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on follow-up thread message, got %d", msgResp.StatusCode)
	}

	// Read thread.message and second task.dispatch on daemon WS
	var gotSecondDispatch bool
	for i := 0; i < 4; i++ {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, r2, rErr := conn.ReadMessage()
		if rErr != nil {
			break
		}
		var e2 protocol.WSEnvelope
		_ = json.Unmarshal(r2, &e2)
		if e2.Type == protocol.MsgTaskDispatch {
			var dp2 protocol.TaskDispatchPayload
			_ = json.Unmarshal(e2.Payload, &dp2)
			if dp2.ConversationID != convID {
				t.Fatalf("expected conversation_id %s on follow-up dispatch, got %q", convID, dp2.ConversationID)
			}
			gotSecondDispatch = true
			break
		}
	}
	if !gotSecondDispatch {
		t.Fatalf("expected follow-up task.dispatch on node WS")
	}

	msgs, err := store.ListThreadMessages("node_mac", dp.TaskID, dp.SubTaskID, 20)
	if err != nil || len(msgs) < 3 {
		t.Fatalf("expected >= 3 thread messages after multi-turn exchange, got %d (err=%v)", len(msgs), err)
	}
}

func TestCreateTaskSmartDefaultsAndLiveRunProgress(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	_, err := store.CreateNodeDirect(model.Node{
		ID: "node_smart", Name: "主力Mac", GroupName: "主控", RoleTag: "技术",
		Capabilities: []string{"macos", "antigravity-app", "antigravity-cli"},
	}, "tok_smart")
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_smart", nil)
	if err != nil {
		t.Fatalf("dial node: %v", err)
	}
	defer conn.Close()

	// Register node with a known project
	regP, _ := json.Marshal(protocol.NodeRegisterPayload{
		Name:         "主力Mac",
		Capabilities: []string{"macos", "antigravity-app", "antigravity-cli"},
		Projects: []protocol.LocalProject{
			{ID: "proj_visor", Name: "Visor", Path: "/tmp/Visor", Source: "antigravity"},
		},
	})
	regBytes, _ := json.Marshal(protocol.WSEnvelope{Type: protocol.MsgNodeRegister, Payload: regP})
	_ = conn.WriteMessage(websocket.TextMessage, regBytes)
	// Read node.registered ack
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, _, _ = conn.ReadMessage()

	// 1. Minimal create task payload: omit title, node_ids, executor_type, agent_tool, project_id
	resp := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Description: "优化 Visor 任务状态展示",
		Kind:        protocol.TaskKindSingleAgent,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 for minimal smart task, got %d", resp.StatusCode)
	}
	var created struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&created)
	resp.Body.Close()

	if created.Task.Title == "" || created.Task.ProjectName != "Visor" || len(created.Task.SubTasks) != 1 {
		t.Fatalf("expected auto-filled title, Visor project & 1 subtask, got %+v", created.Task)
	}
	st := created.Task.SubTasks[0]
	if st.NodeID != "node_smart" || st.ExecutorType != protocol.ExecutorCLI || st.AgentTool != protocol.ToolAntigravity || st.TargetApp != "" {
		t.Fatalf("expected auto-picked node_smart + antigravity CLI, got %+v", st)
	}

	// Read task.dispatch from WS
	var dispEnv protocol.WSEnvelope
	for i := 0; i < 4; i++ {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, rawDisp, rErr := conn.ReadMessage()
		if rErr != nil {
			t.Fatalf("read dispatch: %v", rErr)
		}
		var env protocol.WSEnvelope
		_ = json.Unmarshal(rawDisp, &env)
		if env.Type == protocol.MsgTaskDispatch {
			dispEnv = env
			break
		}
	}
	if dispEnv.RunID == "" || dispEnv.SubTaskID == "" {
		t.Fatalf("did not receive task.dispatch envelope")
	}

	var dispatch protocol.TaskDispatchPayload
	if err := json.Unmarshal(dispEnv.Payload, &dispatch); err != nil || dispatch.ExecutorType != protocol.ExecutorCLI ||
		dispatch.AgentTool != protocol.ToolAntigravity || dispatch.TargetApp != "" ||
		dispatch.ProjectID != "proj_visor" || dispatch.WorkingDir != "/tmp/Visor" {
		t.Fatalf("unexpected dispatch route or project: %s/%s %s %s (%v)", dispatch.ExecutorType, dispatch.AgentTool, dispatch.ProjectID, dispatch.WorkingDir, err)
	}

	// 2. Simulate run.started + streaming Step logs
	startBytes, _ := json.Marshal(protocol.WSEnvelope{
		Type: protocol.MsgRunStarted, TaskID: dispEnv.TaskID, SubTaskID: dispEnv.SubTaskID, RunID: dispEnv.RunID,
	})
	_ = conn.WriteMessage(websocket.TextMessage, startBytes)
	logP, _ := json.Marshal(protocol.RunLogPayload{
		Stream: "stdout",
		Chunk:  "Step 1: 读取文件 — handler.go\nStep 2: 修改代码 — index.html\n",
	})
	logBytes, _ := json.Marshal(protocol.WSEnvelope{
		Type: protocol.MsgRunLog, TaskID: dispEnv.TaskID, SubTaskID: dispEnv.SubTaskID, RunID: dispEnv.RunID, Payload: logP,
	})
	_ = conn.WriteMessage(websocket.TextMessage, logBytes)
	time.Sleep(120 * time.Millisecond)

	getTask := func() model.Task {
		r, gErr := http.Get(ts.URL + "/api/v1/tasks/" + created.Task.ID)
		if gErr != nil {
			t.Fatalf("GET task: %v", gErr)
		}
		defer r.Body.Close()
		var tk model.Task
		_ = json.NewDecoder(r.Body).Decode(&tk)
		return tk
	}

	mid := getTask()
	if len(mid.SubTasks) != 1 || mid.SubTasks[0].LiveStepCount != 2 || !strings.Contains(mid.SubTasks[0].LiveActivity, "index.html") || mid.SubTasks[0].StartedAt == 0 {
		t.Fatalf("expected live progress enriched on running task, got %+v", mid.SubTasks)
	}
	if mid.DisplayState != protocol.DisplayStateRunning || mid.StepCount != 2 || !strings.Contains(mid.CurrentAction, "index.html") {
		t.Fatalf("expected rolled-up task display_state=running, step_count=2, current_action, got state=%q steps=%d action=%q", mid.DisplayState, mid.StepCount, mid.CurrentAction)
	}

	// Verify structured steps are returned on /api/v1/subtasks/{id}/runs without forcing raw log parsing
	runsResp, rErr := http.Get(ts.URL + "/api/v1/subtasks/" + st.ID + "/runs")
	if rErr != nil {
		t.Fatalf("GET runs: %v", rErr)
	}
	var runsOut struct {
		Runs []model.Run `json:"runs"`
	}
	_ = json.NewDecoder(runsResp.Body).Decode(&runsOut)
	runsResp.Body.Close()
	if len(runsOut.Runs) != 1 || runsOut.Runs[0].StepCount != 2 || len(runsOut.Runs[0].Steps) != 2 {
		t.Fatalf("expected structured steps on run response, got %+v", runsOut.Runs)
	}

	// 3. Simulate approval.request -> waiting_approval + live_activity updated
	aprP, _ := json.Marshal(protocol.ApprovalRequestPayload{
		ApprovalID:     "apr_test1",
		TaskID:         dispEnv.TaskID,
		SubTaskID:      dispEnv.SubTaskID,
		RunID:          dispEnv.RunID,
		NodeID:         "node_smart",
		ToolName:       "shell",
		Description:    "删除临时缓存目录",
		CommandPreview: "rm -rf /tmp/cache",
	})
	aprBytes, _ := json.Marshal(protocol.WSEnvelope{
		Type: protocol.MsgApprovalRequest, TaskID: dispEnv.TaskID, SubTaskID: dispEnv.SubTaskID, RunID: dispEnv.RunID, Payload: aprP,
	})
	_ = conn.WriteMessage(websocket.TextMessage, aprBytes)
	time.Sleep(120 * time.Millisecond)

	waiting := getTask()
	if waiting.Status != protocol.StatusWaitingApproval || !strings.Contains(waiting.SubTasks[0].LiveActivity, "等待你审批") {
		t.Fatalf("expected waiting_approval with live approval hint, got status=%s live=%q", waiting.Status, waiting.SubTasks[0].LiveActivity)
	}

	// 4. Complete run -> live_activity cleared cleanly
	compP, _ := json.Marshal(protocol.RunCompletedPayload{
		Status:   protocol.StatusDone,
		ExitCode: 0,
		Summary:  "已完成任务卡片优化",
	})
	compBytes, _ := json.Marshal(protocol.WSEnvelope{
		Type: protocol.MsgRunCompleted, TaskID: dispEnv.TaskID, SubTaskID: dispEnv.SubTaskID, RunID: dispEnv.RunID, Payload: compP,
	})
	_ = conn.WriteMessage(websocket.TextMessage, compBytes)
	time.Sleep(120 * time.Millisecond)

	done := getTask()
	if done.Status != protocol.StatusDone || done.DisplayState != protocol.DisplayStateDone || done.SubTasks[0].LiveActivity != "" || done.SubTasks[0].Summary != "已完成任务卡片优化" || done.DisplaySummary != "已完成任务卡片优化" {
		t.Fatalf("expected clean done state with cleared live_activity and display_summary, got task=%+v sub=%+v", done, done.SubTasks[0])
	}
}

func TestBrainSettingsAPIMasksBothKeysAndDispatchesDedicatedVision(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	putPayload, _ := json.Marshal(model.BrainSettings{
		BaseURL:        "https://api.deepseek.com/v1",
		APIKey:         "sk-main-secret",
		Model:          "deepseek-chat",
		VisionBaseURL:  "https://vision.example.com/v1",
		VisionAPIKey:   "sk-vision-secret",
		VisionModel:    "qwen2.5-vl-72b",
		VisionMaxSteps: 22,
	})
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/settings/brain", bytes.NewReader(putPayload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/v1/settings/brain status=%d", resp.StatusCode)
	}
	var got model.BrainSettings
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if got.APIKey != "" || got.VisionAPIKey != "" {
		t.Fatalf("secret API keys must never be returned by HTTP API: %+v", got)
	}
	if !got.HasAPIKey || !got.HasVisionAPIKey || got.VisionBaseURL != "https://vision.example.com/v1" || got.VisionMaxSteps != 22 {
		t.Fatalf("unexpected masked brain settings response: %+v", got)
	}

	// Connect a mock node and verify Computer Use task dispatch receives dedicated vision config (not deepseek!)
	_, err = store.CreateNodeDirect(model.Node{ID: "node_cu", Name: "CU机"}, "tok_cu")
	if err != nil {
		t.Fatal(err)
	}
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_cu", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	regP, _ := json.Marshal(protocol.NodeRegisterPayload{Name: "CU机"})
	regMsg, _ := json.Marshal(protocol.WSEnvelope{Type: protocol.MsgNodeRegister, Payload: regP})
	_ = conn.WriteMessage(websocket.TextMessage, regMsg)
	time.Sleep(80 * time.Millisecond)

	createResp := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title:        "视觉测试",
		Description:  "打开设置",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorComputerUse,
		NodeIDs:      []string{"node_cu"},
	})
	createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("create computer_use task status=%d", createResp.StatusCode)
	}

	var dispatched *protocol.TaskDispatchPayload
	for i := 0; i < 4; i++ {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, raw, rErr := conn.ReadMessage()
		if rErr != nil {
			break
		}
		var env protocol.WSEnvelope
		_ = json.Unmarshal(raw, &env)
		if env.Type == protocol.MsgTaskDispatch {
			var dp protocol.TaskDispatchPayload
			_ = json.Unmarshal(env.Payload, &dp)
			dispatched = &dp
			break
		}
	}
	if dispatched == nil || dispatched.Vision == nil {
		t.Fatalf("expected task.dispatch with VisionConfig, got %+v", dispatched)
	}
	if dispatched.Vision.BaseURL != "https://vision.example.com/v1" ||
		dispatched.Vision.APIKey != "sk-vision-secret" ||
		dispatched.Vision.Model != "qwen2.5-vl-72b" ||
		dispatched.Vision.MaxStep != 22 {
		t.Fatalf("expected dedicated vision credentials in dispatch, got %+v", dispatched.Vision)
	}
}

func TestRunCompletedStructuredFieldsAndServerErrorRecovery(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	_, err := store.CreateNodeDirect(model.Node{ID: "node_struct", Name: "结构化Mac"}, "tok_struct")
	if err != nil {
		t.Fatal(err)
	}
	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_struct", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	regP, _ := json.Marshal(protocol.NodeRegisterPayload{Name: "结构化Mac"})
	regMsg, _ := json.Marshal(protocol.WSEnvelope{Type: protocol.MsgNodeRegister, Payload: regP})
	_ = conn.WriteMessage(websocket.TextMessage, regMsg)
	time.Sleep(80 * time.Millisecond)

	createResp := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title:        "桌面结构化回传",
		Description:  "修改首页并汇报",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorDesktop,
		AgentTool:    protocol.ToolAntigravity,
		NodeIDs:      []string{"node_struct"},
	})
	var created struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(createResp.Body).Decode(&created)
	createResp.Body.Close()

	var dispEnv protocol.WSEnvelope
	for i := 0; i < 4; i++ {
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, rawDisp, rErr := conn.ReadMessage()
		if rErr != nil {
			t.Fatalf("read dispatch: %v", rErr)
		}
		var env protocol.WSEnvelope
		_ = json.Unmarshal(rawDisp, &env)
		if env.Type == protocol.MsgTaskDispatch {
			dispEnv = env
			break
		}
	}
	if dispEnv.RunID == "" || dispEnv.SubTaskID == "" {
		t.Fatalf("did not receive task.dispatch envelope")
	}

	compP, _ := json.Marshal(protocol.RunCompletedPayload{
		Status:         protocol.StatusPendingReview,
		ExitCode:       0,
		Summary:        "已完成首页改造",
		ResultText:     "真实返回文本：修改了 mac-client/ui/index.html 并通过语法校验。",
		StepLogs:       []string{"[Desktop] 已切入项目 Visor", "Step 2: 更新页面渲染"},
		ArtifactPaths:  []string{"mac-client/ui/index.html", "server/internal/api/handler.go"},
		ProjectID:      "proj_visor",
		ConversationID: "conv_real_123",
	})
	compBytes, _ := json.Marshal(protocol.WSEnvelope{
		Type: protocol.MsgRunCompleted, TaskID: dispEnv.TaskID, SubTaskID: dispEnv.SubTaskID, RunID: dispEnv.RunID, Payload: compP,
	})
	_ = conn.WriteMessage(websocket.TextMessage, compBytes)
	time.Sleep(120 * time.Millisecond)

	runsResp, err := http.Get(ts.URL + "/api/v1/subtasks/" + dispEnv.SubTaskID + "/runs")
	if err != nil {
		t.Fatal(err)
	}
	var runsOut struct {
		Runs []model.Run `json:"runs"`
	}
	_ = json.NewDecoder(runsResp.Body).Decode(&runsOut)
	runsResp.Body.Close()
	if len(runsOut.Runs) != 1 {
		t.Fatalf("expected 1 run, got %d", len(runsOut.Runs))
	}
	gotRun := runsOut.Runs[0]
	if gotRun.ResultText == "" || len(gotRun.StepLogs) != 2 || len(gotRun.ArtifactPaths) != 2 {
		t.Fatalf("expected structured result_text, step_logs, artifact_paths, got %+v", gotRun)
	}
	if len(gotRun.Artifacts) != 0 {
		t.Fatalf("expected zero auto-screenshots on desktop run, got %d", len(gotRun.Artifacts))
	}
}

func TestControllerDirectDispatchZeroLLMAndOptimizePrompt(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	var llmCalls atomic.Int32
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmCalls.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{
					"content": `{"optimized_prompt":"在 Visor 项目中排查登录超时问题并运行单测验证。","suggested_title":"排查登录超时","reason":"明确项目边界与验收标准"}`,
				}},
			},
		})
	}))
	defer fakeLLM.Close()

	_, err := store.CreateNodeDirect(model.Node{
		ID:           "node_direct",
		Name:         "主力Mac",
		Capabilities: []string{"macos", "antigravity-app"},
		Projects: []protocol.LocalProject{
			{ID: "proj_i", Name: "Visor", Path: "/Users/demo/projects/Visor"},
		},
	}, "tok_direct")
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_direct", nil)
	if err != nil {
		t.Fatalf("dial node: %v", err)
	}
	defer conn.Close()
	regP, _ := json.Marshal(protocol.NodeRegisterPayload{
		Name:         "主力Mac",
		Capabilities: []string{"macos", "antigravity-app"},
		Projects: []protocol.LocalProject{
			{ID: "proj_i", Name: "Visor", Path: "/Users/demo/projects/Visor"},
		},
	})
	regMsg, _ := json.Marshal(protocol.WSEnvelope{Type: protocol.MsgNodeRegister, Payload: regP})
	_ = conn.WriteMessage(websocket.TextMessage, regMsg)
	time.Sleep(80 * time.Millisecond)

	// 1. Optimize prompt fails cleanly with 503 when LLM is not configured
	optUnconf := postJSON(t, ts.URL+"/api/v1/controller/optimize-prompt", model.OptimizePromptRequest{
		Command:   "看下登录为啥超时",
		ProjectID: "proj_i",
	})
	optUnconf.Body.Close()
	if optUnconf.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when LLM not configured, got %d", optUnconf.StatusCode)
	}

	// 2. Configure LLM and verify direct_dispatch does NOT call LLM
	if _, err := store.SaveBrainSettings(model.BrainSettings{
		BaseURL: fakeLLM.URL,
		APIKey:  "sk-test",
		Model:   "deepseek-chat",
	}); err != nil {
		t.Fatalf("save brain settings: %v", err)
	}

	cmdResp := postJSON(t, ts.URL+"/api/v1/controller/command", model.ControllerCommandRequest{
		Command:        "这个发布逻辑有点奇怪，帮我看一下怎么优化更好呢？",
		DirectDispatch: true,
		ProjectID:      "proj_i",
		ProjectName:    "Visor",
		WorkingDir:     "/Users/demo/projects/Visor",
	})
	if cmdResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on direct_dispatch, got %d", cmdResp.StatusCode)
	}
	var cmdOut struct {
		Action      string     `json:"action"`
		PlannerMode string     `json:"planner_mode"`
		Explanation string     `json:"explanation"`
		Task        model.Task `json:"task"`
	}
	_ = json.NewDecoder(cmdResp.Body).Decode(&cmdOut)
	cmdResp.Body.Close()

	if llmCalls.Load() != 0 {
		t.Fatalf("expected 0 LLM calls on direct_dispatch, got %d", llmCalls.Load())
	}
	if cmdOut.Action != "dispatch_task" || cmdOut.PlannerMode != "direct" || cmdOut.Task.ID == "" {
		t.Fatalf("unexpected direct_dispatch response: %+v", cmdOut)
	}
	if !strings.Contains(cmdOut.Explanation, "主力Mac") || !strings.Contains(cmdOut.Explanation, "Visor") {
		t.Fatalf("expected real dispatch explanation with node & project, got %q", cmdOut.Explanation)
	}

	// 3. Explicit optimize-prompt calls LLM once and returns structured result
	optResp := postJSON(t, ts.URL+"/api/v1/controller/optimize-prompt", model.OptimizePromptRequest{
		Command:   "看下登录为啥超时",
		ProjectID: "proj_i",
	})
	if optResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on optimize-prompt, got %d", optResp.StatusCode)
	}
	var optOut model.OptimizePromptResponse
	_ = json.NewDecoder(optResp.Body).Decode(&optOut)
	optResp.Body.Close()
	if llmCalls.Load() != 1 || optOut.OptimizedPrompt == "" || optOut.OriginalPrompt != "看下登录为啥超时" {
		t.Fatalf("unexpected optimize-prompt result: calls=%d out=%+v", llmCalls.Load(), optOut)
	}
}

func TestAnswerAgyConvEndpoint(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	_, err := store.CreateNodeDirect(model.Node{
		ID:           "node_mac",
		Name:         "主力Mac",
		GroupName:    "主控",
		RoleTag:      "技术",
		Capabilities: []string{"macos", "antigravity-app"},
	}, "tok_mac")
	if err != nil {
		t.Fatalf("create node: %v", err)
	}

	wsBase := "ws" + strings.TrimPrefix(ts.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsBase+"/ws/node?token=tok_mac", nil)
	if err != nil {
		t.Fatalf("dial node: %v", err)
	}
	defer conn.Close()
	time.Sleep(80 * time.Millisecond)

	// Fake daemon handler for MsgAgyConvAnswerReq
	doneReader := make(chan struct{})
	go func() {
		defer close(doneReader)
		_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
		_, raw, rErr := conn.ReadMessage()
		if rErr != nil {
			return
		}
		var env protocol.WSEnvelope
		if json.Unmarshal(raw, &env) != nil || env.Type != protocol.MsgAgyConvAnswerReq {
			return
		}
		var req protocol.AgyConvAnswerReqPayload
		_ = json.Unmarshal(env.Payload, &req)
		respBytes, _ := json.Marshal(protocol.AgyConvAnswerRespPayload{
			ConversationID: req.ConversationID,
			Delivered:      true,
			Method:         "antigravity_card",
			Verified:       true,
			Message:        "已提交决策到 Antigravity 答题卡，任务已恢复执行",
		})
		reply, _ := json.Marshal(protocol.WSEnvelope{
			Type:      protocol.MsgAgyConvAnswerResp,
			ReqID:     env.ReqID,
			NodeID:    "node_mac",
			Timestamp: time.Now().Unix(),
			Payload:   respBytes,
		})
		_ = conn.WriteMessage(websocket.TextMessage, reply)
	}()

	convID := "00000000-0000-4000-8000-000000000009"
	resp := postJSON(t, ts.URL+"/api/v1/nodes/node_mac/antigravity/conversations/"+convID+"/answer", map[string]any{
		"agent": "antigravity",
		"title": "桌面端结构化回传验收",
		"questions": []map[string]any{
			{"question": "本次改造涉及哪一端？", "options": []string{"(Recommended) macOS 桌面端", "Android 移动端"}, "is_multi_select": false},
		},
		"answers": []map[string]any{
			{"question_index": 0, "selected_indices": []int{0}, "selected_options": []string{"(Recommended) macOS 桌面端"}},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on answer endpoint, got %d", resp.StatusCode)
	}
	var out protocol.AgyConvAnswerRespPayload
	_ = json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	<-doneReader

	if !out.Delivered || !out.Verified || out.Method != "antigravity_card" {
		t.Fatalf("unexpected answer response: %+v", out)
	}
}
