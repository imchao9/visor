package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestMatchSessionForDispatchScoringThresholdAndDecay(t *testing.T) {
	now := int64(1760000000)
	cfg := protocol.DefaultDispatchPolicy().SessionReuse

	candidates := []protocol.LocalAgentTask{
		{
			ID:          "conv-other-project",
			Agent:       protocol.ToolAntigravity,
			Title:       "修复登录页 OAuth 回调超时",
			Summary:     "排查登录 OAuth 回调超时并增加重试",
			ProjectID:   "proj-other",
			Project:     "OtherApp",
			ProjectPath: "/workspace/OtherApp",
			Status:      "idle",
			UpdatedAt:   now - 60, // 1 min ago, identical title, WRONG project
		},
		{
			ID:          "conv-same-proj-recent",
			Agent:       protocol.ToolAntigravity,
			Title:       "修复登录页 OAuth 回调超时",
			Summary:     "排查登录 OAuth 回调超时与 token 刷新",
			ProjectID:   "proj-visor",
			Project:     "Visor",
			ProjectPath: "/workspace/Visor",
			Status:      "idle",
			UpdatedAt:   now - 3600, // 1 hour ago
		},
		{
			ID:          "conv-same-proj-stale",
			Agent:       protocol.ToolAntigravity,
			Title:       "登录回调问题排查",
			Summary:     "历史登录 OAuth 回调记录",
			ProjectID:   "proj-visor",
			Project:     "Visor",
			ProjectPath: "/workspace/Visor",
			Status:      "idle",
			UpdatedAt:   now - 72*3600, // 3 days ago (heavy recency decay)
		},
		{
			ID:          "conv-same-proj-unrelated",
			Agent:       protocol.ToolAntigravity,
			Title:       "Android 底部键盘遮挡 BottomSheet 优化",
			Summary:     "调整 imePadding 和 heightIn 最大高度",
			ProjectID:   "proj-visor",
			Project:     "Visor",
			ProjectPath: "/workspace/Visor",
			Status:      "running",
			UpdatedAt:   now - 10, // 10 seconds ago, unrelated topic
		},
	}

	// 1. Same project + high similarity + recent -> REUSE conv-same-proj-recent (NOT conv-other-project)
	dec1 := MatchSessionForDispatch(SessionMatchQuery{
		TaskKind:     protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorDesktop,
		AgentTool:    protocol.ToolAntigravity,
		ProjectID:    "proj-visor",
		WorkingDir:   "/workspace/Visor",
		Title:        "继续修复登录页 OAuth 回调超时问题",
		Intent:       "排查登录 OAuth 回调超时并补单测",
	}, candidates, cfg, now)

	if !dec1.Reused || dec1.Mode != protocol.SessionModeReused || dec1.SessionID != "conv-same-proj-recent" {
		t.Fatalf("expected reuse of conv-same-proj-recent, got %+v", dec1)
	}
	if dec1.Score < cfg.Threshold || !strings.Contains(dec1.Label, "复用自会话") {
		t.Fatalf("expected score >= threshold and reuse label, got %+v", dec1)
	}

	// 2. Completely unrelated topic in same project -> NEW session (even though unrelated session was 10s ago)
	dec2 := MatchSessionForDispatch(SessionMatchQuery{
		TaskKind:     protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolAntigravity,
		ProjectID:    "proj-visor",
		WorkingDir:   "/workspace/Visor",
		Title:        "新增微信支付回调验签模块",
		Intent:       "实现微信支付签名校验与对账脚本",
	}, candidates, cfg, now)

	if dec2.Reused || dec2.Mode != protocol.SessionModeNew || dec2.Label != "新建会话" {
		t.Fatalf("expected new session for unrelated task, got %+v", dec2)
	}

	// 3. Time decay comparison: recent session must score strictly higher than identical stale session
	_, scoreRecent, simRecent, recRecent, _ := ScoreSessionCandidate(SessionMatchQuery{
		ProjectID: "proj-visor", Title: "登录回调问题排查", Intent: "登录 OAuth 回调",
	}, protocol.LocalAgentTask{
		ID: "s_new", Agent: protocol.ToolAntigravity, ProjectID: "proj-visor",
		Title: "登录回调问题排查", Summary: "登录 OAuth 回调", Status: "idle", UpdatedAt: now - 600,
	}, cfg, now)
	_, scoreOld, simOld, recOld, _ := ScoreSessionCandidate(SessionMatchQuery{
		ProjectID: "proj-visor", Title: "登录回调问题排查", Intent: "登录 OAuth 回调",
	}, protocol.LocalAgentTask{
		ID: "s_old", Agent: protocol.ToolAntigravity, ProjectID: "proj-visor",
		Title: "登录回调问题排查", Summary: "登录 OAuth 回调", Status: "idle", UpdatedAt: now - 96*3600,
	}, cfg, now)
	if simRecent != simOld || !(recRecent > recOld) || !(scoreRecent > scoreOld) {
		t.Fatalf("expected recency decay to reduce stale score: recent=(%.4f, rec=%.4f) old=(%.4f, rec=%.4f)", scoreRecent, recRecent, scoreOld, recOld)
	}

	// 4. Configurable threshold: raising threshold above score forces new session
	highCfg := cfg
	highCfg.Threshold = 0.94
	decHigh := MatchSessionForDispatch(SessionMatchQuery{
		TaskKind:     protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolAntigravity,
		ProjectID:    "proj-visor",
		Title:        "登录回调问题补充测试",
		Intent:       "给 OAuth 回调加一个边界用例",
	}, candidates, highCfg, now)
	if decHigh.Reused || decHigh.Mode != protocol.SessionModeNew {
		t.Fatalf("expected new session when threshold=0.94 exceeds candidate score, got %+v", decHigh)
	}

	// 5. Explicit force_new_session=true MUST bypass even a 1.0 match
	decForce := MatchSessionForDispatch(SessionMatchQuery{
		TaskKind:               protocol.TaskKindSingleAgent,
		ExecutorType:           protocol.ExecutorDesktop,
		AgentTool:              protocol.ToolAntigravity,
		ProjectID:              "proj-visor",
		WorkingDir:             "/workspace/Visor",
		Title:                  "修复登录页 OAuth 回调超时",
		Intent:                 "排查登录 OAuth 回调超时并增加重试",
		ExplicitConversationID: "conv-same-proj-recent",
		ForceNewSession:        true,
	}, candidates, cfg, now)
	if decForce.Reused || !decForce.ForcedNew || decForce.Mode != protocol.SessionModeForcedNew || decForce.SessionID != "" {
		t.Fatalf("expected forced_new decision with empty SessionID, got %+v", decForce)
	}
	if !strings.Contains(decForce.Label, "新建会话") {
		t.Fatalf("expected 新建会话 label for forced_new, got %+v", decForce)
	}
}

func TestDispatchPolicyAndSessionReuseEndToEndHTTP(t *testing.T) {
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "reuse.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := hub.New(store, filepath.Join(tmp, "artifacts"))
	defer h.Close()
	srv := NewServer(store, h, filepath.Join(tmp, "artifacts"))
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. GET & PUT /api/v1/settings/dispatch-policy
	resp, err := http.Get(ts.URL + "/api/v1/settings/dispatch-policy")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET dispatch-policy failed: err=%v status=%v", err, resp)
	}
	var pol protocol.DispatchPolicyConfig
	_ = json.NewDecoder(resp.Body).Decode(&pol)
	resp.Body.Close()
	if !pol.MemoryPack.Enabled || !pol.SessionReuse.Enabled || pol.SessionReuse.Threshold != protocol.DefaultSessionReuseThreshold {
		t.Fatalf("unexpected default dispatch policy: %+v", pol)
	}

	pol.MemoryPack.MaxChars = 6000
	pol.SessionReuse.Threshold = 0.50
	b, _ := json.Marshal(pol)
	putReq, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/settings/dispatch-policy", bytes.NewReader(b))
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT dispatch-policy failed: err=%v resp=%v", err, putResp)
	}
	var savedPol protocol.DispatchPolicyConfig
	_ = json.NewDecoder(putResp.Body).Decode(&savedPol)
	putResp.Body.Close()
	if savedPol.MemoryPack.MaxChars != 6000 || savedPol.SessionReuse.Threshold != 0.50 {
		t.Fatalf("saved dispatch policy mismatch: %+v", savedPol)
	}

	// 2. Register online node and report a live Antigravity session via heartbeat
	node, err := store.CreateNodeDirect(model.Node{
		ID: "node_reuse_1", Name: "主力Mac", RoleTag: "技术",
		Capabilities: []string{"macos", "antigravity-app", "agy-cli"},
	}, "tok_reuse_1")
	if err != nil {
		t.Fatal(err)
	}
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/node?token=tok_reuse_1"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial node ws: %v", err)
	}
	defer conn.Close()

	hbPayload, _ := json.Marshal(protocol.NodeHeartbeatPayload{
		Status: protocol.NodeStatusIdle,
		Projects: []protocol.LocalProject{{
			ID: "proj-visor", Name: "Visor", Path: "/workspace/Visor", Source: "antigravity",
		}},
		LocalAgents: []protocol.LocalAgentTask{{
			ID:          "conv-live-7788",
			Agent:       protocol.ToolAntigravity,
			Title:       "优化任务派发记忆包与会话复用",
			Summary:     "在 daemon 与 server 实现 AGENTS.md 记忆包注入和会话复用打分",
			ProjectID:   "proj-visor",
			Project:     "Visor",
			ProjectPath: "/workspace/Visor",
			Status:      "idle",
			UpdatedAt:   model.NowUnix() - 120,
		}},
	})
	hbEnv, _ := json.Marshal(protocol.WSEnvelope{Type: protocol.MsgNodeHeartbeat, Payload: hbPayload})
	if err := conn.WriteMessage(websocket.TextMessage, hbEnv); err != nil {
		t.Fatal(err)
	}
	time.Sleep(120 * time.Millisecond)

	// 3. Create task matching the live session -> must reuse conv-live-7788 and dispatch it over WS
	createBody, _ := json.Marshal(model.CreateTaskRequest{
		Title:        "继续优化任务派发记忆包与会话复用",
		Description:  "补充 AGENTS.md 记忆包单测与会话复用打分测试",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolAntigravity,
		ProjectID:    "proj-visor",
		WorkingDir:   "/workspace/Visor",
		NodeIDs:      []string{node.ID},
	})
	cResp, err := http.Post(ts.URL+"/api/v1/tasks", "application/json", bytes.NewReader(createBody))
	if err != nil || cResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/tasks failed: err=%v resp=%v", err, cResp)
	}
	var cOut struct {
		Task         model.Task                     `json:"task"`
		SessionReuse *protocol.SessionReuseDecision `json:"session_reuse"`
	}
	_ = json.NewDecoder(cResp.Body).Decode(&cOut)
	cResp.Body.Close()

	if cOut.SessionReuse == nil || !cOut.SessionReuse.Reused || cOut.SessionReuse.SessionID != "conv-live-7788" {
		t.Fatalf("expected reused session conv-live-7788 in response, got %+v", cOut.SessionReuse)
	}
	if len(cOut.Task.SubTasks) != 1 || cOut.Task.SubTasks[0].ConversationID != "conv-live-7788" {
		t.Fatalf("expected subtask conversation_id bound to conv-live-7788, got %+v", cOut.Task.SubTasks)
	}

	// Read dispatched WS payload and verify MemoryPack config + SessionReuse + ConversationID arrived
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, rawWS, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws dispatch: %v", err)
	}
	var env protocol.WSEnvelope
	_ = json.Unmarshal(rawWS, &env)
	if env.Type != protocol.MsgTaskDispatch {
		t.Fatalf("expected task.dispatch, got %s", env.Type)
	}
	var dp protocol.TaskDispatchPayload
	_ = json.Unmarshal(env.Payload, &dp)
	if dp.ConversationID != "conv-live-7788" || dp.MemoryPack == nil || dp.MemoryPack.MaxChars != 6000 || dp.SessionReuse == nil || !dp.SessionReuse.Reused {
		t.Fatalf("unexpected dispatched payload: %+v", dp)
	}

	// 4. Create the exact same task with force_new_session=true -> MUST NOT reuse!
	forceBody, _ := json.Marshal(model.CreateTaskRequest{
		Title:           "继续优化任务派发记忆包与会话复用",
		Description:     "补充 AGENTS.md 记忆包单测与会话复用打分测试",
		Kind:            protocol.TaskKindSingleAgent,
		ExecutorType:    protocol.ExecutorCLI,
		AgentTool:       protocol.ToolAntigravity,
		ProjectID:       "proj-visor",
		WorkingDir:      "/workspace/Visor",
		NodeIDs:         []string{node.ID},
		ForceNewSession: true,
	})
	fResp, err := http.Post(ts.URL+"/api/v1/tasks", "application/json", bytes.NewReader(forceBody))
	if err != nil || fResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST forced new task failed: err=%v resp=%v", err, fResp)
	}
	var fOut struct {
		Task         model.Task                     `json:"task"`
		SessionReuse *protocol.SessionReuseDecision `json:"session_reuse"`
	}
	_ = json.NewDecoder(fResp.Body).Decode(&fOut)
	fResp.Body.Close()

	if fOut.SessionReuse == nil || fOut.SessionReuse.Reused || !fOut.SessionReuse.ForcedNew || fOut.SessionReuse.Mode != protocol.SessionModeForcedNew {
		t.Fatalf("expected forced_new decision, got %+v", fOut.SessionReuse)
	}
	if len(fOut.Task.SubTasks) != 1 || fOut.Task.SubTasks[0].ConversationID != "" {
		t.Fatalf("expected empty conversation_id on forced_new subtask, got %+v", fOut.Task.SubTasks)
	}

	// 5. Controller command with pre_injected_memory_pack + session reuse + forced new branch
	// First drain the dispatched task from step 4
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, _, _ = conn.ReadMessage()

	cmdBody, _ := json.Marshal(model.ControllerCommandRequest{
		Command:               "继续优化任务派发记忆包与会话复用逻辑",
		PreferredTool:         protocol.ToolAntigravity,
		PreferredExecutor:     protocol.ExecutorCLI,
		TargetNodeIDs:         []string{node.ID},
		ProjectID:             "proj-visor",
		WorkingDir:            "/workspace/Visor",
		PreInjectedMemoryPack: "<<<VISOR_PROJECT_MEMORY_BEGIN>>>\n--- [规则来源: /workspace/Visor/AGENTS.md] ---\n遵守规范\n<<<VISOR_PROJECT_MEMORY_END>>>",
		PreInjectedMemoryMeta: &protocol.MemoryPackReport{
			Enabled:      true,
			Injected:     true,
			Source:       "mac_client",
			WorkingDir:   "/workspace/Visor",
			MatchedFiles: []string{"/workspace/Visor/AGENTS.md"},
			TotalChars:   92,
			MaxChars:     6000,
		},
	})
	cmdResp, err := http.Post(ts.URL+"/api/v1/controller/command", "application/json", bytes.NewReader(cmdBody))
	if err != nil || cmdResp.StatusCode != http.StatusCreated {
		t.Fatalf("POST /api/v1/controller/command failed: err=%v resp=%v", err, cmdResp)
	}
	var cmdOut struct {
		Task         model.Task                     `json:"task"`
		Explanation  string                         `json:"explanation"`
		SessionReuse *protocol.SessionReuseDecision `json:"session_reuse"`
	}
	_ = json.NewDecoder(cmdResp.Body).Decode(&cmdOut)
	cmdResp.Body.Close()

	if cmdOut.SessionReuse == nil || !cmdOut.SessionReuse.Reused || cmdOut.SessionReuse.SessionID != "conv-live-7788" {
		t.Fatalf("expected controller command to reuse conv-live-7788, got %+v", cmdOut.SessionReuse)
	}
	if !strings.Contains(cmdOut.Explanation, "复用自会话") {
		t.Fatalf("expected explanation to annotate reused session, got %q", cmdOut.Explanation)
	}

	// Verify WS dispatch carries pre_injected_memory_pack
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_, rawCmdWS, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws dispatch for controller command: %v", err)
	}
	var cmdEnv protocol.WSEnvelope
	_ = json.Unmarshal(rawCmdWS, &cmdEnv)
	var cmdDP protocol.TaskDispatchPayload
	_ = json.Unmarshal(cmdEnv.Payload, &cmdDP)
	if !strings.Contains(cmdDP.PreInjectedMemoryPack, "AGENTS.md") || cmdDP.PreInjectedMemoryMeta == nil || cmdDP.PreInjectedMemoryMeta.Source != "mac_client" {
		t.Fatalf("expected pre_injected_memory_pack forwarded to daemon, got %+v", cmdDP)
	}

	// Simulate daemon reporting [MemoryPackJSON] run log and verify GET /api/v1/subtasks/{id}/runs returns structured run.memory_pack
	repBytes, _ := json.Marshal(cmdDP.PreInjectedMemoryMeta)
	logP, _ := json.Marshal(protocol.RunLogPayload{
		Stream: "system",
		Chunk:  "[MemoryPack] 已注入 1 份项目约定（AGENTS.md）\n" + protocol.MemoryPackLogJSONTag + string(repBytes) + "\n",
	})
	logEnv, _ := json.Marshal(protocol.WSEnvelope{
		Type:      protocol.MsgRunLog,
		TaskID:    cmdEnv.TaskID,
		SubTaskID: cmdEnv.SubTaskID,
		RunID:     cmdEnv.RunID,
		Payload:   logP,
	})
	if err := conn.WriteMessage(websocket.TextMessage, logEnv); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)

	runsResp, err := http.Get(ts.URL + "/api/v1/subtasks/" + cmdEnv.SubTaskID + "/runs")
	if err != nil || runsResp.StatusCode != http.StatusOK {
		t.Fatalf("GET runs failed: err=%v resp=%v", err, runsResp)
	}
	var runsOut struct {
		Runs []model.Run `json:"runs"`
	}
	_ = json.NewDecoder(runsResp.Body).Decode(&runsOut)
	runsResp.Body.Close()
	if len(runsOut.Runs) == 0 || runsOut.Runs[0].MemoryPack == nil || !runsOut.Runs[0].MemoryPack.Injected || len(runsOut.Runs[0].MemoryPack.MatchedFiles) != 1 {
		t.Fatalf("expected structured memory_pack on run, got %+v", runsOut.Runs)
	}
}

func TestSessionReuseRejectsProjectPathConflicts(t *testing.T) {
	now := model.NowUnix()
	cfg := protocol.DefaultDispatchPolicy().SessionReuse
	query := SessionMatchQuery{Title: "登录回调回归", AgentTool: protocol.ToolCodex, WorkingDir: "/work/app"}
	for _, tc := range []struct {
		name string
		id   string
		path string
		want bool
	}{
		{name: "prefix sibling", path: "/work/app-v2"},
		{name: "nested repository", path: "/work/app/independent"},
		{name: "same ID different directory", id: "app-id", path: "/work/other"},
		{name: "cleaned same directory", id: "app-id", path: "/work/app/./", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q := query
			q.ProjectID = tc.id
			candidate := protocol.LocalAgentTask{
				ID: "codex_session", Agent: protocol.ToolCodex, Title: q.Title, ProjectID: tc.id,
				Project: "app", ProjectPath: tc.path, Status: "idle", UpdatedAt: now,
			}
			if got := MatchSessionForDispatch(q, []protocol.LocalAgentTask{candidate}, cfg, now); got.Reused != tc.want {
				t.Fatalf("automatic reuse = %+v, want reused=%v", got, tc.want)
			}
			q.ExplicitConversationID = candidate.ID
			if got := MatchSessionForDispatch(q, []protocol.LocalAgentTask{candidate}, cfg, now); got.Reused != tc.want ||
				(!tc.want && (!strings.Contains(got.Reason, "归属冲突") || got.SessionID != "")) {
				t.Fatalf("explicit reuse = %+v, want reused=%v", got, tc.want)
			}
		})
	}
	query.ExplicitConversationID = "codex_uncached"
	if got := MatchSessionForDispatch(query, nil, cfg, now); !got.Reused || got.SessionID != query.ExplicitConversationID {
		t.Fatalf("an explicit uncached session should remain compatible: %+v", got)
	}
}

func TestMultiNodeSessionReuseStaysOnItsSubtask(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	artifacts := t.TempDir()
	h := hub.New(store, artifacts)
	defer h.Close()
	srv := NewServer(store, h, artifacts)
	for _, id := range []string{"a", "b"} {
		if _, err := store.CreateNodeDirect(model.Node{ID: id, Name: id}, "test-"+id); err != nil {
			t.Fatal(err)
		}
	}
	const title = "登录 OAuth 回调重试"
	if _, err := store.CreateTask(model.CreateTaskRequest{
		Title: title, NodeIDs: []string{"a"}, AgentTool: protocol.ToolCodex,
		ProjectID: "app-id", WorkingDir: "/work/app", ConversationID: "codex_old",
	}); err != nil {
		t.Fatal(err)
	}

	for _, parentID := range []string{"", "codex_old"} {
		req := model.CreateTaskRequest{
			Title: title, NodeIDs: []string{"a", "b"}, Kind: protocol.TaskKindMultiFanout,
			AgentTool: protocol.ToolCodex, ProjectID: "app-id", WorkingDir: "/work/app",
			ConversationID: parentID,
		}
		srv.applySessionReuseForCreateTask(&req)
		if req.ConversationID != parentID || len(req.SubTasks) != 2 || !req.SubTasks[0].SessionReuse.Reused ||
			req.SubTasks[1].SessionReuse.Reused {
			t.Fatalf("unexpected reuse decisions: %+v", req)
		}
		task, err := store.CreateTask(req)
		if err != nil {
			t.Fatal(err)
		}
		for _, st := range task.SubTasks {
			if st.NodeID == "a" && st.ConversationID != "codex_old" || st.NodeID == "b" && st.ConversationID != "" {
				t.Fatalf("wrong conversation saved on %s: %+v", st.NodeID, st)
			}
		}
	}
}

func TestCreateTaskDefaultsToOnlineProjectOwner(t *testing.T) {
	nodes := []model.Node{
		{ID: "unrelated", Name: "空闲节点", Status: protocol.NodeStatusIdle, Capabilities: []string{"codex-cli"}},
		{ID: "owner", Name: "项目节点", Status: protocol.NodeStatusBusy, Projects: []protocol.LocalProject{
			{ID: "project-id", Name: "App", Path: "/owner/app"},
		}},
	}
	req := model.CreateTaskRequest{Title: "登录回归", ProjectID: "project-id", AgentTool: protocol.ToolCodex}
	if err := applyCreateTaskProjectTargets(&req, nodes); err != nil {
		t.Fatal(err)
	}
	if len(req.NodeIDs) != 1 || req.NodeIDs[0] != "owner" || req.ProjectID != "project-id" || req.WorkingDir != "/owner/app" {
		t.Fatalf("task defaults did not use the project owner: %+v", req)
	}

	req.NodeIDs = []string{"unrelated"}
	if err := applyCreateTaskProjectTargets(&req, nodes); err == nil || !strings.Contains(err.Error(), "项目节点") {
		t.Fatalf("expected conflict with the registered owner, got %v", err)
	}
}

func TestAntigravitySessionTransportCompatibility(t *testing.T) {
	for _, tc := range []struct {
		executor, transport string
		want                bool
	}{
		{"cli", "desktop", false}, {"desktop", "acp", false}, {"desktop", "cli", false},
		{"cli", "acp", true}, {"cli", "cli", true}, {"desktop", "desktop", true},
		{"cli", "", true},
	} {
		q := SessionMatchQuery{ExecutorType: tc.executor, AgentTool: protocol.ToolAntigravity}
		candidate := protocol.LocalAgentTask{ID: "existing", Agent: protocol.ToolAntigravity, Transport: tc.transport}
		if srAgentCompatible(q, candidate) != tc.want {
			t.Errorf("executor %s, transport %q: want compatible=%t", tc.executor, tc.transport, tc.want)
		}
	}
}
