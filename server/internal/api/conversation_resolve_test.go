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

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/hub"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestResolveAntigravityConversationPriorityAndStates(t *testing.T) {
	agents := []protocol.LocalAgentTask{
		{
			ID:          "conv-exact-1",
			Agent:       "antigravity",
			Title:       "实现截图分级回传",
			CleanTitle:  "实现截图分级回传",
			Project:     "Visor",
			ProjectID:   "proj-visor",
			ProjectPath: "/Users/demo/Projects/Visor",
			Status:      "running",
			UpdatedAt:   1700000100,
		},
		{
			ID:          "conv-fuzzy-2",
			Agent:       "antigravity",
			Title:       "修复远程桌面卡顿与音画同步问题",
			CleanTitle:  "修复远程桌面卡顿与音画同步问题",
			Project:     "Visor",
			ProjectID:   "proj-visor",
			ProjectPath: "/Users/demo/Projects/Visor",
			Status:      "idle",
			UpdatedAt:   1700000200,
		},
		{
			ID:          "conv-other-proj",
			Agent:       "antigravity",
			Title:       "修复远程桌面卡顿与音画同步问题",
			CleanTitle:  "修复远程桌面卡顿与音画同步问题",
			Project:     "OtherRepo",
			ProjectID:   "proj-other",
			ProjectPath: "/Users/demo/Projects/OtherRepo",
			Status:      "running",
			UpdatedAt:   1700000300,
		},
	}

	// 1. Exact project_id + conversation_id
	task1 := model.Task{ID: "t1", Kind: protocol.TaskKindSingleAgent, Title: "随便什么标题", ProjectName: "Visor"}
	sub1 := &model.SubTask{ID: "s1", NodeID: "n1", NodeName: "主力Mac", ProjectID: "proj-visor", ConversationID: "conv-exact-1", ExecutorType: protocol.ExecutorDesktop}
	res1 := resolveAntigravityConversationForTask(task1, sub1, true, "主力Mac", agents, nil)
	if !res1.Available || res1.MatchType != "exact" || res1.State != "available_running" || res1.ConversationID != "conv-exact-1" {
		t.Fatalf("expected exact running match, got %+v", res1)
	}

	// 2. Missing conversation_id -> fuzzy match by project + title (must prefer matching project, not OtherRepo)
	task2 := model.Task{ID: "t2", Kind: protocol.TaskKindSingleAgent, CleanTitle: "排查远程桌面卡顿与音画同步问题", ProjectName: "Visor", ProjectPath: "/Users/demo/Projects/Visor"}
	sub2 := &model.SubTask{ID: "s2", NodeID: "n1", NodeName: "主力Mac", ProjectID: "proj-visor", ExecutorType: protocol.ExecutorCLI, AgentTool: protocol.ToolAntigravity, Status: protocol.StatusDone}
	res2 := resolveAntigravityConversationForTask(task2, sub2, true, "主力Mac", agents, nil)
	if !res2.Available || res2.MatchType != "fuzzy" || res2.ConversationID != "conv-fuzzy-2" || res2.FallbackHint == "" {
		t.Fatalf("expected fuzzy match conv-fuzzy-2 with fallback hint, got %+v", res2)
	}

	// 3. Exact conversation_id not in top-25 cache -> live probe sees killed=true -> ended (disabled)
	sub3 := &model.SubTask{ID: "s3", NodeID: "n1", ConversationID: "conv-killed-9", ExecutorType: protocol.ExecutorDesktop}
	res3 := resolveAntigravityConversationForTask(task1, sub3, true, "主力Mac", agents, func(_, convID string) (protocol.AgyConvDetailRespPayload, error) {
		return protocol.AgyConvDetailRespPayload{ConversationID: convID, Status: "ended", Killed: true}, nil
	})
	if res3.Available || res3.State != "ended" || !strings.Contains(res3.Reason, "结束") {
		t.Fatalf("expected ended state on killed conv, got %+v", res3)
	}

	// 4. Node offline -> disabled with offline hint
	res4 := resolveAntigravityConversationForTask(task1, sub1, false, "主力Mac", agents, nil)
	if res4.Available || res4.State != "node_offline" {
		t.Fatalf("expected node_offline state, got %+v", res4)
	}

	// 5. Shell task without conversation_id -> not_applicable
	sub5 := &model.SubTask{ID: "s5", NodeID: "n1", ExecutorType: protocol.ExecutorShell, AgentTool: protocol.ToolShell}
	res5 := resolveAntigravityConversationForTask(task2, sub5, true, "主力Mac", agents, nil)
	if res5.Available || res5.State != "not_applicable" {
		t.Fatalf("expected not_applicable for shell task, got %+v", res5)
	}
}

func TestScreenshotPolicyHTTPEndpoints(t *testing.T) {
	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := hub.New(store, filepath.Join(tmp, "artifacts"))
	defer h.Close()
	srv := NewServer(store, h, filepath.Join(tmp, "artifacts"))

	// GET default policy
	req := httptest.NewRequest(http.MethodGet, "/api/v1/settings/screenshot-policy", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET screenshot-policy status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got protocol.ScreenshotPolicyConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ResolveRule(protocol.ExecutorDesktop).Mode != protocol.ScreenshotModeDisabled || got.ResolveRule(protocol.ExecutorDesktop).Enabled {
		t.Fatalf("unexpected desktop default (expected auto-screenshot disabled): %+v", got)
	}

	// PUT updated policy (explicitly enabling desktop key_steps)
	desk := got.Rules[protocol.ExecutorDesktop]
	desk.Enabled = true
	desk.Mode = protocol.ScreenshotModeKeySteps
	desk.MaxCount = 9
	desk.Quality = 80
	got.Rules[protocol.ExecutorDesktop] = desk
	body, _ := json.Marshal(got)
	req2 := httptest.NewRequest(http.MethodPut, "/api/v1/settings/screenshot-policy", bytes.NewReader(body))
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("PUT screenshot-policy status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	var saved protocol.ScreenshotPolicyConfig
	if err := json.Unmarshal(rec2.Body.Bytes(), &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.ResolveRule(protocol.ExecutorDesktop).Enabled || saved.ResolveRule(protocol.ExecutorDesktop).MaxCount != 9 || saved.ResolveRule(protocol.ExecutorDesktop).Quality != 80 {
		t.Fatalf("saved policy mismatch: %+v", saved)
	}

	// Verify GET /api/v1/diagnostics/server-errors returns structured clusters
	RecordServerError("ERROR", "TEST:sample_err", "GET", "/api/v1/test", 500, "sample", "")
	reqErr := httptest.NewRequest(http.MethodGet, "/api/v1/diagnostics/server-errors", nil)
	recErr := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recErr, reqErr)
	if recErr.Code != http.StatusOK || !strings.Contains(recErr.Body.String(), "TEST:sample_err") {
		t.Fatalf("GET server-errors status=%d body=%s", recErr.Code, recErr.Body.String())
	}

	// Verify GET /api/v1/tasks/{id}/conversation for a created task
	pc, _ := store.CreatePairCode(5 * time.Minute)
	paired, _ := store.RedeemPairCode(model.PairNodeRequest{Code: pc.Code, Name: "Mac"})
	task, _ := store.CreateTask(model.CreateTaskRequest{
		Title:        "测试会话定位",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorDesktop,
		NodeIDs:      []string{paired.NodeID},
	})
	req3 := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+task.ID+"/conversation", nil)
	rec3 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("GET conversation status=%d body=%s", rec3.Code, rec3.Body.String())
	}
	var convRes model.TaskConversationResolution
	if err := json.Unmarshal(rec3.Body.Bytes(), &convRes); err != nil {
		t.Fatal(err)
	}
	if convRes.Available || convRes.State != "node_offline" {
		t.Fatalf("expected offline node resolution, got %+v", convRes)
	}
}
