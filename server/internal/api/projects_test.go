package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/api"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestProjectsOverviewAndDetailTimeline(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// 1. Register a node
	node, err := store.CreateNodeDirect(model.Node{
		ID:           "node_mac_proj",
		Name:         "主力Mac",
		Status:       protocol.NodeStatusIdle,
		Capabilities: []string{"macos", "antigravity-app", "antigravity-cli", "codex-cli"},
	}, "tok_proj_1")
	if err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	// 2. Create two tasks in project Visor (one done, one running with thread messages) and one task in project Billing (failed)
	tDone, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "完成 Visor 登录页改造",
		Description:  "重构登录页",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorDesktop,
		AgentTool:    protocol.ToolAntigravity,
		ProjectID:    "proj_visor",
		WorkingDir:   "/Users/demo/projects/Visor",
		SubTasks: []model.CreateSubTaskInput{{
			NodeID:       node.ID,
			Title:        "完成 Visor 登录页改造",
			Prompt:       "重构登录页",
			ExecutorType: protocol.ExecutorDesktop,
			AgentTool:    protocol.ToolAntigravity,
			ProjectID:    "proj_visor",
			WorkingDir:   "/Users/demo/projects/Visor",
		}},
	})
	if err != nil {
		t.Fatalf("CreateTask done: %v", err)
	}
	runDone, _, err := store.CreateRun(tDone.SubTasks[0].ID)
	if err != nil {
		t.Fatalf("CreateRunForDispatch done: %v", err)
	}
	if _, err := store.CompleteRun(runDone.ID, tDone.SubTasks[0].ID, protocol.StatusDone, 0, "登录页改造完成，单测全部通过"); err != nil {
		t.Fatalf("CompleteRun done: %v", err)
	}

	tRun, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "开发项目视角大盘",
		Description:  "新增项目大盘图与消息详细图",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolCodex,
		ProjectID:    "proj_visor",
		WorkingDir:   "/Users/demo/projects/Visor",
		SubTasks: []model.CreateSubTaskInput{{
			NodeID:       node.ID,
			Title:        "开发项目视角大盘",
			Prompt:       "新增项目大盘图与消息详细图",
			ExecutorType: protocol.ExecutorCLI,
			AgentTool:    protocol.ToolCodex,
			ProjectID:    "proj_visor",
			WorkingDir:   "/Users/demo/projects/Visor",
		}},
	})
	if err != nil {
		t.Fatalf("CreateTask running: %v", err)
	}
	runActive, _, err := store.CreateRun(tRun.SubTasks[0].ID)
	if err != nil {
		t.Fatalf("CreateRunForDispatch active: %v", err)
	}
	if _, err := store.MarkRunStarted(runActive.ID, tRun.SubTasks[0].ID); err != nil {
		t.Fatalf("MarkRunStarted: %v", err)
	}
	_, _ = store.AddThreadMessage(model.ThreadMessage{
		TaskID:    tRun.ID,
		SubTaskID: tRun.SubTasks[0].ID,
		NodeID:    node.ID,
		Sender:    "controller",
		MsgType:   "text",
		Content:   "优先把项目进度堆叠图和消息时间轴先做出来",
	})
	_, _ = store.AddThreadMessage(model.ThreadMessage{
		TaskID:    tRun.ID,
		SubTaskID: tRun.SubTasks[0].ID,
		NodeID:    node.ID,
		Sender:    "node",
		MsgType:   "text",
		Content:   "已新增 GET /api/v1/projects/overview 与 /api/v1/projects/detail",
	})

	// Failed task in another project "Billing" -> should rank first as "blocked"
	tFail, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "排查支付回调超时",
		Description:  "支付回调 504",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolClaude,
		ProjectID:    "proj_billing",
		WorkingDir:   "/Users/demo/projects/Billing",
		SubTasks: []model.CreateSubTaskInput{{
			NodeID:       node.ID,
			Title:        "排查支付回调超时",
			Prompt:       "支付回调 504",
			ExecutorType: protocol.ExecutorCLI,
			AgentTool:    protocol.ToolClaude,
			ProjectID:    "proj_billing",
			WorkingDir:   "/Users/demo/projects/Billing",
		}},
	})
	if err != nil {
		t.Fatalf("CreateTask fail: %v", err)
	}
	runFail, _, err := store.CreateRun(tFail.SubTasks[0].ID)
	if err != nil {
		t.Fatalf("CreateRunForDispatch fail: %v", err)
	}
	if _, err := store.CompleteRun(runFail.ID, tFail.SubTasks[0].ID, protocol.StatusFailed, 1, "连接测试库超时"); err != nil {
		t.Fatalf("CompleteRun fail: %v", err)
	}

	// 3. Query GET /api/v1/projects/overview
	resp, err := http.Get(ts.URL + "/api/v1/projects/overview")
	if err != nil {
		t.Fatalf("GET overview: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var ov model.ProjectOverviewResponse
	if err := json.NewDecoder(resp.Body).Decode(&ov); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if ov.Summary.TotalProjects != 2 {
		t.Fatalf("expected 2 projects, got %d (%+v)", ov.Summary.TotalProjects, ov.Projects)
	}
	if ov.Summary.TotalRunning != 1 || ov.Summary.TotalAttention != 1 || ov.Summary.TotalDone != 1 || ov.Summary.TotalMessages != 5 {
		t.Fatalf("unexpected portfolio summary: %+v", ov.Summary)
	}
	if len(ov.ActivitySeries) != 7 {
		t.Fatalf("expected 7-day activity series, got %d", len(ov.ActivitySeries))
	}
	// Billing (blocked/failed) must sort ahead of Visor (running)
	if ov.Projects[0].Name != "Billing" || ov.Projects[0].Health != "blocked" {
		t.Fatalf("expected Billing blocked first, got %+v", ov.Projects[0])
	}
	visorProj := ov.Projects[1]
	if visorProj.Name != "Visor" || visorProj.Health != "running" || visorProj.ProgressPercent != 50 || visorProj.MessageCount != 4 {
		t.Fatalf("unexpected Visor overview: %+v", visorProj)
	}

	// 4. Query GET /api/v1/projects/detail?key=proj_visor
	dResp, err := http.Get(ts.URL + "/api/v1/projects/detail?key=" + url.QueryEscape(visorProj.Key))
	if err != nil {
		t.Fatalf("GET detail: %v", err)
	}
	defer dResp.Body.Close()
	if dResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 detail, got %d", dResp.StatusCode)
	}
	var detail model.ProjectDetailResponse
	if err := json.NewDecoder(dResp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detail.Project.Name != "Visor" || len(detail.Tasks) != 2 {
		t.Fatalf("unexpected detail tasks: %+v", detail)
	}
	if len(detail.Messages) < 4 {
		t.Fatalf("expected >= 4 timeline entries, got %d: %+v", len(detail.Messages), detail.Messages)
	}
	msgCnt := 0
	for _, m := range detail.Messages {
		if m.Kind == "message" {
			msgCnt++
		}
	}
	if msgCnt != 4 {
		t.Fatalf("expected 4 real messages in timeline, got %d", msgCnt)
	}
}

func TestProjectOverviewSeparatesSameNameCheckouts(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	artifacts := t.TempDir()
	h := hub.New(store, artifacts)
	defer h.Close()
	for _, tc := range []struct{ node, projectID, path string }{
		{"a", "sandbox:app", "/work/app"},
		{"b", "sandbox:app", "/other/app"},
		{"c", "project-x", "/work/app/./"},
		{"d", "project-x", "/mirror/app"},
	} {
		if _, err := store.CreateNodeDirect(model.Node{ID: tc.node, Name: tc.node}, "test-"+tc.node); err != nil {
			t.Fatal(err)
		}
		if _, err := store.CreateTask(model.CreateTaskRequest{
			Title: "登录回归", NodeIDs: []string{tc.node}, ProjectID: tc.projectID, WorkingDir: tc.path,
		}); err != nil {
			t.Fatal(err)
		}
	}
	handler := api.NewServer(store, h, artifacts).Handler()
	resp := httptest.NewRecorder()
	handler.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/v1/projects/overview", nil))
	var overview model.ProjectOverviewResponse
	if resp.Code != http.StatusOK {
		t.Fatalf("overview status: %d %s", resp.Code, resp.Body)
	}
	if err := json.NewDecoder(resp.Body).Decode(&overview); err != nil {
		t.Fatal(err)
	}
	if len(overview.Projects) != 2 {
		t.Fatalf("expected two checkout cards, got %+v", overview.Projects)
	}
	byNode := make(map[string]model.ProjectOverviewItem)
	for _, project := range overview.Projects {
		for _, id := range project.NodeIDs {
			byNode[id] = project
		}
	}
	group, other := byNode["a"], byNode["b"]
	if group.Key == other.Key || group.Name != other.Name ||
		!slices.Contains(group.NodeIDs, "c") || !slices.Contains(group.NodeIDs, "d") ||
		len(other.NodeIDs) != 1 || other.Path != "/other/app" {
		t.Fatalf("wrong checkout grouping: %+v", overview.Projects)
	}

	detail := httptest.NewRecorder()
	query := url.Values{"key": {other.Key}, "name": {other.Name}}
	handler.ServeHTTP(detail, httptest.NewRequest(http.MethodGet, "/api/v1/projects/detail?"+query.Encode(), nil))
	var result model.ProjectDetailResponse
	if detail.Code != http.StatusOK {
		t.Fatalf("detail status: %d %s", detail.Code, detail.Body)
	}
	if err := json.NewDecoder(detail.Body).Decode(&result); err != nil || result.Project.Key != other.Key {
		t.Fatalf("detail chose a different checkout: %+v err=%v", result.Project, err)
	}
}

func TestProjectDetailAgentSessionExposesConvIDWithUnderscoreNodeID(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	node, err := store.CreateNodeDirect(model.Node{
		ID:     "node_ef1e2fd31385",
		Name:   "主力Mac",
		Status: protocol.NodeStatusIdle,
	}, "tok_ag_conv")
	if err != nil {
		t.Fatalf("CreateNodeDirect: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/node?node_id=" + url.QueryEscape(node.ID) + "&token=tok_ag_conv"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial node ws: %v", err)
	}
	defer conn.Close()

	hbPayload, _ := json.Marshal(protocol.NodeHeartbeatPayload{
		Status: protocol.NodeStatusIdle,
		Projects: []protocol.LocalProject{{
			ID:     "proj_base",
			Name:   "示例平台",
			Path:   "/Users/demo/repos/03-core",
			Source: "antigravity",
		}},
		LocalAgents: []protocol.LocalAgentTask{
			{
				ID:          "00000000-0000-4000-8000-000000000007",
				Agent:       protocol.ToolAntigravity,
				Title:       "Gemini 架构师分析",
				ProjectID:   "proj_base",
				Project:     "示例平台",
				ProjectPath: "/Users/demo/repos/03-core",
				Status:      "idle",
				UpdatedAt:   model.NowUnix() - 30,
			},
			{
				ID:          "codex_00000000-0000-4000-8000-000000000008",
				Agent:       protocol.ToolCodex,
				Title:       "Codex 深度只读排查",
				ProjectID:   "proj_base",
				Project:     "示例平台",
				ProjectPath: "/Users/demo/repos/03-core",
				Status:      "idle",
				UpdatedAt:   model.NowUnix() - 15,
			},
		},
	})
	hbEnv, _ := json.Marshal(protocol.WSEnvelope{Type: protocol.MsgNodeHeartbeat, Payload: hbPayload})
	if err := conn.WriteMessage(websocket.TextMessage, hbEnv); err != nil {
		t.Fatalf("write heartbeat: %v", err)
	}
	time.Sleep(120 * time.Millisecond)

	ovResp, err := http.Get(ts.URL + "/api/v1/projects/overview")
	if err != nil {
		t.Fatalf("GET overview: %v", err)
	}
	defer ovResp.Body.Close()
	var ov model.ProjectOverviewResponse
	if err := json.NewDecoder(ovResp.Body).Decode(&ov); err != nil {
		t.Fatalf("decode overview: %v", err)
	}
	if len(ov.Projects) != 1 {
		t.Fatalf("expected 1 project, got %+v", ov.Projects)
	}

	dResp, err := http.Get(ts.URL + "/api/v1/projects/detail?key=" + url.QueryEscape(ov.Projects[0].Key))
	if err != nil {
		t.Fatalf("GET detail: %v", err)
	}
	defer dResp.Body.Close()
	var detail model.ProjectDetailResponse
	if err := json.NewDecoder(dResp.Body).Decode(&detail); err != nil {
		t.Fatalf("decode detail: %v", err)
	}

	gotConvIDs := map[string]string{}
	for _, m := range detail.Messages {
		if m.Kind == "agent_session" {
			gotConvIDs[m.ConvID] = m.ID
		}
	}
	for _, want := range []string{
		"00000000-0000-4000-8000-000000000007",
		"codex_00000000-0000-4000-8000-000000000008",
	} {
		wantTimelineID := "ag_" + node.ID + "_" + want
		if gotID, ok := gotConvIDs[want]; !ok || gotID != wantTimelineID {
			t.Fatalf("expected agent_session conv_id=%q with id=%q, got map=%+v", want, wantTimelineID, gotConvIDs)
		}
	}
}
