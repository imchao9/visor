package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestMentorRealAPIEndToEndAndNoMockFallback(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// 1. Seed real user data in DB: 1 manual todo + 1 failed agent task + 1 growth goal
	_, err := store.CreateNodeDirect(model.Node{
		ID: "node_dev", Name: "主力Mac", GroupName: "主控", RoleTag: "技术",
		Status: protocol.NodeStatusIdle,
	}, "tok_dev")
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	if _, err := store.CreateTask(model.CreateTaskRequest{
		Title:       "精读 Go 内存模型",
		Description: "整理 3 条并发坑点笔记",
		Kind:        protocol.TaskKindManual,
	}); err != nil {
		t.Fatalf("create todo: %v", err)
	}
	agentTask, err := store.CreateTask(model.CreateTaskRequest{
		Title:      "排查 Android 远控首帧延迟",
		Kind:       protocol.TaskKindSingleAgent,
		WorkingDir: "/Users/demo/projects/Visor",
		SubTasks: []model.CreateSubTaskInput{
			{NodeID: "node_dev", Title: "排查首帧延迟", Prompt: "inspect h264"},
		},
	})
	if err != nil {
		t.Fatalf("create agent task: %v", err)
	}
	_, _ = store.SetSubTaskStatus(agentTask.SubTasks[0].ID, protocol.StatusFailed)

	// Create growth goal via real HTTP API
	goalResp := postJSON(t, ts.URL+"/api/v1/companions/mentor/goals", model.CreateGrowthGoalRequest{
		Title:       "强化系统性能排查与架构复盘能力",
		Description: "完成 3 次真实链路瓶颈分析",
		Category:    "架构设计",
		Progress:    35,
	})
	if goalResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating goal, got %d", goalResp.StatusCode)
	}
	var goal model.GrowthGoal
	_ = json.NewDecoder(goalResp.Body).Decode(&goal)
	goalResp.Body.Close()
	if goal.ID == "" || goal.Progress != 35 {
		t.Fatalf("unexpected goal response: %+v", goal)
	}

	// 2. Context endpoint reads real DB state and reports model_configured=false before API key is set
	ctxResp, err := http.Get(ts.URL + "/api/v1/companions/mentor/context")
	if err != nil {
		t.Fatalf("GET context: %v", err)
	}
	var ctxData model.CompanionContext
	_ = json.NewDecoder(ctxResp.Body).Decode(&ctxData)
	ctxResp.Body.Close()
	if ctxData.ModelConfigured {
		t.Fatalf("expected model_configured=false before setting key")
	}
	if ctxData.Metrics.TasksTotal != 1 || ctxData.Metrics.TasksFailed != 1 || ctxData.Metrics.TodosTotal != 1 || ctxData.Metrics.GoalsTotal != 1 || ctxData.Metrics.GoalsAvgProgress != 35 {
		t.Fatalf("unexpected context metrics: %+v", ctxData.Metrics)
	}

	// 3. Sending a message WITHOUT configured LLM MUST fail with 503 and NOT create mock sessions
	unconfResp := postJSON(t, ts.URL+"/api/v1/companions/mentor/messages", model.SendCompanionMessageRequest{
		Content: "帮我复盘最近的延迟排查任务",
	})
	unconfResp.Body.Close()
	if unconfResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when LLM not configured, got %d", unconfResp.StatusCode)
	}
	sessionsAfterFail, err := store.ListCompanionSessions(model.CompanionRoleMentor, 50)
	if err != nil || len(sessionsAfterFail) != 0 {
		t.Fatalf("expected 0 sessions after failed unconfigured call, got %d (err=%v)", len(sessionsAfterFail), err)
	}

	// 4. Configure a test OpenAI-compatible server with toggleable failure mode
	var shouldFail atomic.Bool
	var callCount atomic.Int32
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)
		if shouldFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream temporary outage"}}`))
			return
		}
		var reqBody struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if len(reqBody.Messages) < 2 || !strings.Contains(reqBody.Messages[0].Content, "排查 Android 远控首帧延迟") || !strings.Contains(reqBody.Messages[0].Content, "强化系统性能排查与架构复盘能力") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"missing real user context in prompt"}`))
			return
		}
		replyJSON, _ := json.Marshal(map[string]any{
			"reply":         "已读取到你的失败任务「排查 Android 远控首帧延迟」和 35% 进度的性能排查目标，建议先定位采集、编码、解码三段耗时占比。",
			"suggestions":   []string{"拆解三段耗时测量方法", "制定本周压测计划"},
			"topic_tag":     "深度复盘",
			"session_title": "远控首帧延迟复盘",
			"summary":       "结合真实任务与学习目标定位性能瓶颈",
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": string(replyJSON)}},
			},
		})
	}))
	defer llmSrv.Close()

	// Save brain settings pointing to test LLM server
	if _, err := store.SaveBrainSettings(model.BrainSettings{
		BaseURL: llmSrv.URL,
		APIKey:  "sk-live-test",
		Model:   "mentor-real-v1",
	}); err != nil {
		t.Fatalf("SaveBrainSettings: %v", err)
	}

	// 5. Turn 1 succeeds and persists real LLM reply
	sendResp := postJSON(t, ts.URL+"/api/v1/companions/mentor/messages", model.SendCompanionMessageRequest{
		Content: "帮我结合近期任务复盘一下首帧延迟问题",
	})
	if sendResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on mentor message, got %d", sendResp.StatusCode)
	}
	var turn1 model.SendCompanionMessageResponse
	_ = json.NewDecoder(sendResp.Body).Decode(&turn1)
	sendResp.Body.Close()
	if turn1.Session == nil || turn1.Session.ID == "" || len(turn1.Session.Messages) != 2 {
		t.Fatalf("unexpected turn1 response: %+v", turn1)
	}
	if turn1.ReplyMessage.Meta["source"] != "llm" || turn1.ReplyMessage.Meta["model"] != "mentor-real-v1" {
		t.Fatalf("expected llm metadata, got %+v", turn1.ReplyMessage.Meta)
	}

	// 6. Upstream fails on turn 2 -> returns 502 and MUST NOT pollute DB with partial/duplicate messages
	shouldFail.Store(true)
	failResp := postJSON(t, ts.URL+"/api/v1/companions/sessions/"+turn1.Session.ID+"/messages", model.SendCompanionMessageRequest{
		Content: "那解码端怎么量化？",
	})
	failResp.Body.Close()
	if failResp.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 on upstream outage, got %d", failResp.StatusCode)
	}
	msgsAfterOutage, err := store.ListCompanionMessages(turn1.Session.ID, 50)
	if err != nil || len(msgsAfterOutage) != 2 {
		t.Fatalf("expected message count unchanged (2) after failed turn, got %d (err=%v)", len(msgsAfterOutage), err)
	}

	// 7. Upstream recovers -> retrying turn 2 succeeds cleanly with exactly 4 persisted messages
	shouldFail.Store(false)
	retryResp := postJSON(t, ts.URL+"/api/v1/companions/sessions/"+turn1.Session.ID+"/messages", model.SendCompanionMessageRequest{
		Content: "那解码端怎么量化？",
	})
	if retryResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on retry, got %d", retryResp.StatusCode)
	}
	var turn2 model.SendCompanionMessageResponse
	_ = json.NewDecoder(retryResp.Body).Decode(&turn2)
	retryResp.Body.Close()
	if turn2.Session == nil || len(turn2.Session.Messages) != 4 {
		t.Fatalf("expected 4 messages after clean retry, got %+v", turn2.Session)
	}

	// 8. PATCH goal progress and verify context reflects updated progress
	patchBody, _ := json.Marshal(map[string]any{"progress": 70})
	patchReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/v1/companions/mentor/goals/"+goal.ID, bytes.NewReader(patchBody))
	patchReq.Header.Set("Content-Type", "application/json")
	patchResp, err := http.DefaultClient.Do(patchReq)
	if err != nil || patchResp.StatusCode != http.StatusOK {
		t.Fatalf("PATCH goal failed: err=%v status=%v", err, patchResp)
	}
	patchResp.Body.Close()

	ctxResp2, _ := http.Get(ts.URL + "/api/v1/companions/mentor/context")
	var ctxData2 model.CompanionContext
	_ = json.NewDecoder(ctxResp2.Body).Decode(&ctxData2)
	ctxResp2.Body.Close()
	if !ctxData2.ModelConfigured || ctxData2.ModelName != "mentor-real-v1" || ctxData2.Metrics.GoalsAvgProgress != 70 || ctxData2.Metrics.CompanionSessions != 1 {
		t.Fatalf("unexpected refreshed context: %+v", ctxData2)
	}

	// 9. Delete session and confirm 404 on subsequent reads
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/companions/sessions/"+turn1.Session.ID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE session failed: err=%v", err)
	}
	delResp.Body.Close()

	getMsgsResp, _ := http.Get(ts.URL + "/api/v1/companions/sessions/" + turn1.Session.ID + "/messages")
	getMsgsResp.Body.Close()
	if getMsgsResp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after deleting session, got %d", getMsgsResp.StatusCode)
	}
	if callCount.Load() != 3 {
		t.Fatalf("expected 3 real upstream calls (ok, fail, retry), got %d", callCount.Load())
	}
}

func TestAssistantRealAPIEndToEndRoleIsolationAndErrorStates(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// 1. Empty state check: fresh DB returns 0 sessions, 0 open todos, model_configured=false
	emptySessResp, err := http.Get(ts.URL + "/api/v1/companions/assistant/sessions")
	if err != nil || emptySessResp.StatusCode != http.StatusOK {
		t.Fatalf("GET assistant sessions failed: err=%v", err)
	}
	var emptySessOut struct {
		Sessions []model.CompanionSession `json:"sessions"`
	}
	_ = json.NewDecoder(emptySessResp.Body).Decode(&emptySessOut)
	emptySessResp.Body.Close()
	if len(emptySessOut.Sessions) != 0 {
		t.Fatalf("expected 0 initial assistant sessions (no mock seeds), got %d", len(emptySessOut.Sessions))
	}

	// 2. Seed real operational data (node, open todo, pending approval, running task)
	if _, err := store.CreateNodeDirect(model.Node{
		ID: "node_asst", Name: "主力Mac", GroupName: "主控", RoleTag: "技术", Status: protocol.NodeStatusIdle,
	}, "tok_asst"); err != nil {
		t.Fatalf("create node: %v", err)
	}
	if _, err := store.CreateTask(model.CreateTaskRequest{
		Title:       "同步版本发布说明",
		Description: "整理本次真实化改造清单",
		Kind:        protocol.TaskKindManual,
	}); err != nil {
		t.Fatalf("create manual todo: %v", err)
	}
	if _, err := store.CreateApproval(model.Approval{
		ID:             "apr_asst_1",
		NodeID:         "node_asst",
		ToolName:       "shell",
		Description:    "重启远端服务",
		CommandPreview: "systemctl restart visor",
		Status:         "pending",
	}); err != nil {
		t.Fatalf("create approval: %v", err)
	}

	// Verify /api/v1/companions/assistant/context reflects real operational state
	ctxResp, err := http.Get(ts.URL + "/api/v1/companions/assistant/context")
	if err != nil || ctxResp.StatusCode != http.StatusOK {
		t.Fatalf("GET assistant context failed: err=%v", err)
	}
	var ctxData model.CompanionContext
	_ = json.NewDecoder(ctxResp.Body).Decode(&ctxData)
	ctxResp.Body.Close()
	if ctxData.Role != model.CompanionRoleAssistant || ctxData.ModelConfigured {
		t.Fatalf("unexpected initial assistant context: %+v", ctxData)
	}
	if ctxData.Metrics.PendingApprovals != 1 || ctxData.Metrics.TodosTotal != 1 || len(ctxData.OpenTodos) != 1 || ctxData.OpenTodos[0].Title != "同步版本发布说明" {
		t.Fatalf("expected real approval & open todo in assistant context, got metrics=%+v open_todos=%+v", ctxData.Metrics, ctxData.OpenTodos)
	}

	// 3. Error state: empty message -> 400; invalid role -> 400; missing LLM key -> 503
	blankResp := postJSON(t, ts.URL+"/api/v1/companions/assistant/messages", model.SendCompanionMessageRequest{Content: "   "})
	blankResp.Body.Close()
	if blankResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for blank assistant message, got %d", blankResp.StatusCode)
	}
	badRoleResp, _ := http.Get(ts.URL + "/api/v1/companions/unknown/context")
	badRoleResp.Body.Close()
	if badRoleResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid companion role, got %d", badRoleResp.StatusCode)
	}
	unconfResp := postJSON(t, ts.URL+"/api/v1/companions/assistant/messages", model.SendCompanionMessageRequest{
		Content: "帮我梳理今天要做的事",
	})
	unconfResp.Body.Close()
	if unconfResp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when LLM API key not configured, got %d", unconfResp.StatusCode)
	}

	// 4. Configure real OpenAI-compatible test upstream with failure toggle
	var failUpstream atomic.Bool
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failUpstream.Load() {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":{"message":"upstream gateway timeout"}}`))
			return
		}
		var reqBody struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		if len(reqBody.Messages) < 2 || !strings.Contains(reqBody.Messages[0].Content, "同步版本发布说明") || !strings.Contains(reqBody.Messages[0].Content, "重启远端服务") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"missing real assistant operational context"}`))
			return
		}
		replyJSON, _ := json.Marshal(map[string]any{
			"reply":         "收到，先核对「重启远端服务」待审批操作，然后完成待办「同步版本发布说明」。",
			"suggestions":   []string{"起草发布同步简报", "帮我写一条验收清单"},
			"topic_tag":     "日程规划",
			"session_title": "今日发布与待办排期",
			"summary":       "优先处理待审批操作与版本发布说明",
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": string(replyJSON)}}},
		})
	}))
	defer llmSrv.Close()

	if _, err := store.SaveBrainSettings(model.BrainSettings{
		BaseURL: llmSrv.URL,
		APIKey:  "sk-assistant-real",
		Model:   "assistant-real-v1",
	}); err != nil {
		t.Fatalf("SaveBrainSettings: %v", err)
	}

	// 5. Real Assistant Turn 1 succeeds and persists under role=assistant only
	t1Resp := postJSON(t, ts.URL+"/api/v1/companions/assistant/messages", model.SendCompanionMessageRequest{
		Content: "帮我排一下今天的工作优先级",
	})
	if t1Resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on assistant turn 1, got %d", t1Resp.StatusCode)
	}
	var turn1 model.SendCompanionMessageResponse
	_ = json.NewDecoder(t1Resp.Body).Decode(&turn1)
	t1Resp.Body.Close()
	if turn1.Session == nil || turn1.Session.Role != model.CompanionRoleAssistant || len(turn1.Session.Messages) != 2 {
		t.Fatalf("unexpected assistant turn1: %+v", turn1)
	}
	if turn1.ReplyMessage.Meta["source"] != "llm" || turn1.ReplyMessage.Meta["role"] != model.CompanionRoleAssistant {
		t.Fatalf("expected llm assistant meta, got %+v", turn1.ReplyMessage.Meta)
	}

	// Verify strict isolation: mentor session list stays empty
	mentorSessions, err := store.ListCompanionSessions(model.CompanionRoleMentor, 50)
	if err != nil || len(mentorSessions) != 0 {
		t.Fatalf("expected 0 mentor sessions when only assistant chatted, got %d (err=%v)", len(mentorSessions), err)
	}

	// 6. Upstream outage on turn 2 -> 502 and message count remains 2
	failUpstream.Store(true)
	t2Fail := postJSON(t, ts.URL+"/api/v1/companions/sessions/"+turn1.Session.ID+"/messages", model.SendCompanionMessageRequest{
		Content: "顺便帮我起草一版团队简报",
	})
	t2Fail.Body.Close()
	if t2Fail.StatusCode != http.StatusBadGateway {
		t.Fatalf("expected 502 when upstream fails, got %d", t2Fail.StatusCode)
	}
	msgs, _ := store.ListCompanionMessages(turn1.Session.ID, 50)
	if len(msgs) != 2 {
		t.Fatalf("expected 2 messages preserved on upstream error, got %d", len(msgs))
	}

	// 7. Recover & delete cleanly -> 404 on deleted session
	failUpstream.Store(false)
	t2Ok := postJSON(t, ts.URL+"/api/v1/companions/sessions/"+turn1.Session.ID+"/messages", model.SendCompanionMessageRequest{
		Content: "顺便帮我起草一版团队简报",
	})
	if t2Ok.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on assistant retry, got %d", t2Ok.StatusCode)
	}
	var turn2 model.SendCompanionMessageResponse
	_ = json.NewDecoder(t2Ok.Body).Decode(&turn2)
	t2Ok.Body.Close()
	if turn2.Session == nil || len(turn2.Session.Messages) != 4 {
		t.Fatalf("expected 4 persisted messages after turn 2, got %+v", turn2.Session)
	}

	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/v1/companions/sessions/"+turn1.Session.ID, nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil || delResp.StatusCode != http.StatusOK {
		t.Fatalf("delete assistant session failed: err=%v", err)
	}
	delResp.Body.Close()
	afterDel, _ := http.Get(ts.URL + "/api/v1/companions/sessions/" + turn1.Session.ID + "/messages")
	afterDel.Body.Close()
	if afterDel.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 after delete, got %d", afterDel.StatusCode)
	}
}
