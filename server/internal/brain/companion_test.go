package brain_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/imchao9/visor/server/internal/brain"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestBuildCompanionContextAggregatesRealDataAndHonestEmptyState(t *testing.T) {
	// Empty snapshot reports real zeroes
	emptyCtx := brain.BuildCompanionContext(model.CompanionRoleMentor, brain.CompanionUserSnapshot{}, model.BrainSettings{})
	if emptyCtx.ModelConfigured {
		t.Fatalf("expected ModelConfigured=false when API key missing")
	}
	if emptyCtx.Metrics.TasksTotal != 0 || emptyCtx.Metrics.GoalsTotal != 0 || emptyCtx.Metrics.TodosTotal != 0 {
		t.Fatalf("expected zero metrics on empty data, got %+v", emptyCtx.Metrics)
	}
	if len(emptyCtx.GuideCards) == 0 {
		t.Fatalf("expected general guide cards even when user has no tasks yet")
	}
	for _, c := range emptyCtx.GuideCards {
		if c.Grounded {
			t.Fatalf("expected non-grounded guide card on empty data, got %+v", c)
		}
	}

	// Populated snapshot generates grounded guide cards referencing actual goals/tasks/projects
	snap := brain.CompanionUserSnapshot{
		Nodes: []model.Node{
			{
				ID:     "node_1",
				Name:   "主力Mac",
				Status: protocol.NodeStatusIdle,
				Projects: []protocol.LocalProject{
					{ID: "p1", Name: "Visor", Path: "/tmp/Visor"},
				},
			},
		},
		Tasks: []model.Task{
			{
				ID:          "task_fail",
				Title:       "修复 WebSocket 重连抖动",
				CleanTitle:  "修复 WebSocket 重连抖动",
				ProjectName: "Visor",
				Kind:        protocol.TaskKindSingleAgent,
				Status:      protocol.StatusFailed,
				SubTasks:    []model.SubTask{{Summary: "心跳超时触发重连风暴"}},
			},
			{
				ID:     "task_todo",
				Title:  "阅读 Raft 论文第 5 章",
				Kind:   protocol.TaskKindManual,
				Status: protocol.StatusTodo,
			},
		},
		Goals: []model.GrowthGoal{
			{
				ID:       "goal_1",
				Title:    "深入分布式系统一致性与容错设计",
				Category: "架构设计",
				Progress: 40,
				Status:   model.GrowthGoalStatusActive,
			},
		},
		Report7d: model.FleetReport{TotalBugDone: 2},
	}

	ctxData := brain.BuildCompanionContext(model.CompanionRoleMentor, snap, model.BrainSettings{
		BaseURL:   "https://example.invalid/v1",
		APIKey:    "test-key",
		HasAPIKey: true,
		Model:     "gpt-4o-mini",
	})
	if !ctxData.ModelConfigured || ctxData.ModelName != "gpt-4o-mini" {
		t.Fatalf("unexpected model status: configured=%v name=%q", ctxData.ModelConfigured, ctxData.ModelName)
	}
	if ctxData.Metrics.TasksTotal != 1 || ctxData.Metrics.TasksFailed != 1 || ctxData.Metrics.TodosTotal != 1 || ctxData.Metrics.GoalsAvgProgress != 40 || ctxData.Metrics.BugDone7d != 2 {
		t.Fatalf("unexpected metrics: %+v", ctxData.Metrics)
	}
	groundedCount := 0
	for _, c := range ctxData.GuideCards {
		if c.Grounded {
			groundedCount++
		}
	}
	if groundedCount < 2 {
		t.Fatalf("expected at least 2 grounded guide cards referencing real goal & failed task, got %+v", ctxData.GuideCards)
	}
}

func TestGenerateCompanionReplyFailsExplicitlyWithoutAPIKey(t *testing.T) {
	_, err := brain.GenerateCompanionReply(
		context.Background(),
		model.CompanionRoleMentor,
		nil,
		"帮我复盘今天的架构决策",
		nil,
		brain.CompanionUserSnapshot{},
		model.BrainSettings{},
	)
	if !errors.Is(err, brain.ErrLLMNotConfigured) {
		t.Fatalf("expected ErrLLMNotConfigured, got %v", err)
	}
}

func TestGenerateCompanionReplyInjectsRealContextAndMultiTurnHistory(t *testing.T) {
	var capturedAuth string
	var capturedModel string
	var capturedMessages []brain.ChatMessage

	fakeUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			http.NotFound(w, r)
			return
		}
		capturedAuth = r.Header.Get("Authorization")
		var reqBody struct {
			Model    string              `json:"model"`
			Messages []brain.ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		capturedModel = reqBody.Model
		capturedMessages = reqBody.Messages

		replyJSON, _ := json.Marshal(map[string]any{
			"reply":         "结合你「Visor」项目里的失败任务「修复 WebSocket 重连抖动」以及 40% 进度的分布式系统目标，我先提 2 个核心检验问题。",
			"suggestions":   []string{"拆解心跳退避策略", "对比幂等重连方案"},
			"topic_tag":     "卡点复盘",
			"session_title": "WebSocket 重连复盘",
			"summary":       "结合真实任务与学习目标定位重连根因",
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": string(replyJSON)}},
			},
			"usage": map[string]int{
				"prompt_tokens":     320,
				"completion_tokens": 118,
			},
		})
	}))
	defer fakeUpstream.Close()

	snap := brain.CompanionUserSnapshot{
		Tasks: []model.Task{
			{
				ID:          "task_1",
				Title:       "修复 WebSocket 重连抖动",
				CleanTitle:  "修复 WebSocket 重连抖动",
				ProjectName: "Visor",
				Kind:        protocol.TaskKindSingleAgent,
				Status:      protocol.StatusFailed,
			},
		},
		Goals: []model.GrowthGoal{
			{
				ID:       "goal_1",
				Title:    "掌握分布式系统容错设计",
				Category: "架构设计",
				Progress: 40,
				Status:   model.GrowthGoalStatusActive,
			},
		},
	}
	history := []model.CompanionMessage{
		{Role: model.CompanionMsgRoleUser, Content: "上一轮我提到连接会闪断"},
		{Role: model.CompanionMsgRoleAssistant, Content: "请先确认是服务端主动踢出还是客户端超时"},
	}

	res, err := brain.GenerateCompanionReply(
		context.Background(),
		model.CompanionRoleMentor,
		history,
		"请结合我的真实任务和学习目标给我拆一下下一步",
		[]string{"复盘"},
		snap,
		model.BrainSettings{
			BaseURL:   fakeUpstream.URL,
			APIKey:    "sk-test-secret",
			HasAPIKey: true,
			Model:     "deepseek-chat",
		},
	)
	if err != nil {
		t.Fatalf("GenerateCompanionReply failed: %v", err)
	}
	if capturedAuth != "Bearer sk-test-secret" {
		t.Fatalf("expected Bearer auth header, got %q", capturedAuth)
	}
	if capturedModel != "deepseek-chat" {
		t.Fatalf("expected model deepseek-chat, got %q", capturedModel)
	}
	// system + 2 history + 1 current user = 4 messages
	if len(capturedMessages) != 4 {
		t.Fatalf("expected 4 messages sent to LLM, got %d", len(capturedMessages))
	}
	sysMsg := capturedMessages[0].Content
	if !strings.Contains(sysMsg, "修复 WebSocket 重连抖动") || !strings.Contains(sysMsg, "掌握分布式系统容错设计") || !strings.Contains(sysMsg, "40%") {
		t.Fatalf("expected real task and goal progress injected into system prompt, got:\n%s", sysMsg)
	}
	if res.TopicTag != "卡点复盘" || res.SessionTitle != "WebSocket 重连复盘" || len(res.Suggestions) != 2 {
		t.Fatalf("unexpected parsed result: %+v", res)
	}
	if res.Meta["source"] != "llm" || res.Meta["model"] != "deepseek-chat" || res.Meta["context_tasks"] != "1" || res.Meta["context_goals"] != "1" {
		t.Fatalf("unexpected reply meta: %+v", res.Meta)
	}
}

func TestGenerateCompanionReplyNeverFallsBackOnUpstreamError(t *testing.T) {
	failingUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
	}))
	defer failingUpstream.Close()

	_, err := brain.GenerateCompanionReply(
		context.Background(),
		model.CompanionRoleMentor,
		nil,
		"给我一个架构建议",
		nil,
		brain.CompanionUserSnapshot{},
		model.BrainSettings{
			BaseURL:   failingUpstream.URL,
			APIKey:    "sk-invalid",
			HasAPIKey: true,
			Model:     "gpt-4o-mini",
		},
	)
	if !errors.Is(err, brain.ErrLLMUpstream) {
		t.Fatalf("expected ErrLLMUpstream on 401, got %v", err)
	}
	if !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("expected upstream error message preserved, got %v", err)
	}
}

func TestBuildAssistantContextIncludesApprovalsTodosRunningAgentsAndHonestEmptyState(t *testing.T) {
	// 1. Empty state must report zeroes and zero grounded cards (no fabricated data)
	emptyCtx := brain.BuildCompanionContext(model.CompanionRoleAssistant, brain.CompanionUserSnapshot{}, model.BrainSettings{})
	if emptyCtx.Role != model.CompanionRoleAssistant || emptyCtx.ModelConfigured {
		t.Fatalf("unexpected empty assistant context header: %+v", emptyCtx)
	}
	if emptyCtx.Metrics.PendingApprovals != 0 || emptyCtx.Metrics.RunningLocalAgents != 0 || len(emptyCtx.OpenTodos) != 0 {
		t.Fatalf("expected zero operational metrics on empty snapshot, got metrics=%+v todos=%+v", emptyCtx.Metrics, emptyCtx.OpenTodos)
	}
	for _, c := range emptyCtx.GuideCards {
		if c.Grounded {
			t.Fatalf("expected non-grounded assistant card on empty snapshot, got %+v", c)
		}
	}

	// 2. Populated operational state exposes approvals, open todos, failed tasks, and running local agents
	snap := brain.CompanionUserSnapshot{
		Nodes: []model.Node{
			{
				ID:                "node_main",
				Name:              "主力Mac",
				Status:            protocol.NodeStatusBusy,
				RunningAgentCount: 2,
				TodayAgentCount:   5,
				CurrentSummary:    "正在构建 Android Release 包",
				Projects:          []protocol.LocalProject{{ID: "p1", Name: "Visor", Path: "/tmp/Visor"}},
			},
		},
		Tasks: []model.Task{
			{
				ID:          "todo_1",
				Title:       "晚上 8 点前核对发布清单",
				Description: "确认 Android 与 Server 版本一致",
				Kind:        protocol.TaskKindManual,
				Status:      protocol.StatusTodo,
			},
			{
				ID:          "task_failed",
				Title:       "修复语音转写超时重试",
				CleanTitle:  "修复语音转写超时重试",
				ProjectName: "Visor",
				Kind:        protocol.TaskKindSingleAgent,
				Status:      protocol.StatusFailed,
				SubTasks:    []model.SubTask{{Summary: "上游 ASR 连接被重置"}},
			},
		},
		Approvals: []model.Approval{
			{
				ID:             "apr_1",
				NodeName:       "主力Mac",
				ToolName:       "shell",
				Description:    "清理构建缓存目录",
				CommandPreview: "rm -rf ./dist/tmp",
				Status:         "pending",
			},
		},
	}

	ctxData := brain.BuildCompanionContext(model.CompanionRoleAssistant, snap, model.BrainSettings{
		BaseURL:   "https://example.invalid/v1",
		APIKey:    "sk-asst",
		HasAPIKey: true,
		Model:     "deepseek-flash",
	})
	if !ctxData.ModelConfigured || ctxData.ModelName != "deepseek-flash" {
		t.Fatalf("unexpected assistant model status: %+v", ctxData)
	}
	if ctxData.Metrics.PendingApprovals != 1 || ctxData.Metrics.RunningLocalAgents != 2 || ctxData.Metrics.OnlineNodes != 1 || ctxData.Metrics.TasksFailed != 1 {
		t.Fatalf("unexpected assistant metrics: %+v", ctxData.Metrics)
	}
	if len(ctxData.OpenTodos) != 1 || ctxData.OpenTodos[0].Title != "晚上 8 点前核对发布清单" {
		t.Fatalf("expected 1 real open todo in assistant context, got %+v", ctxData.OpenTodos)
	}
	grounded := 0
	for _, c := range ctxData.GuideCards {
		if c.Grounded {
			grounded++
		}
	}
	if grounded < 3 {
		t.Fatalf("expected >=3 grounded assistant cards (approvals, todos, failed/agents), got %+v", ctxData.GuideCards)
	}
}

func TestGenerateAssistantReplyInjectsOperationalContextAndFailsWithoutMock(t *testing.T) {
	// Missing API key -> ErrLLMNotConfigured (never mock)
	if _, err := brain.GenerateCompanionReply(
		context.Background(),
		model.CompanionRoleAssistant,
		nil,
		"帮我排今天优先级",
		nil,
		brain.CompanionUserSnapshot{},
		model.BrainSettings{},
	); !errors.Is(err, brain.ErrLLMNotConfigured) {
		t.Fatalf("expected ErrLLMNotConfigured for assistant without key, got %v", err)
	}

	var capturedSystem string
	var capturedCount int
	fakeUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reqBody struct {
			Messages []brain.ChatMessage `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&reqBody)
		capturedCount = len(reqBody.Messages)
		if len(reqBody.Messages) > 0 {
			capturedSystem = reqBody.Messages[0].Content
		}
		replyJSON, _ := json.Marshal(map[string]any{
			"reply":         "优先处理「主力Mac」上待审批的 shell 命令，再推进个人待办「核对发布清单」。",
			"suggestions":   []string{"起草发版同步简报", "把待办拆成 3 步"},
			"topic_tag":     "日程规划",
			"session_title": "今日优先级梳理",
			"summary":       "先清待审批与阻塞项，再推进发布清单",
		})
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": string(replyJSON)}}},
		})
	}))
	defer fakeUpstream.Close()

	snap := brain.CompanionUserSnapshot{
		Nodes: []model.Node{
			{ID: "node_1", Name: "主力Mac", Status: protocol.NodeStatusBusy, RunningAgentCount: 1},
		},
		Tasks: []model.Task{
			{ID: "td1", Title: "核对发布清单", Kind: protocol.TaskKindManual, Status: protocol.StatusTodo},
		},
		Approvals: []model.Approval{
			{ID: "a1", NodeName: "主力Mac", ToolName: "shell", Description: "清理缓存", CommandPreview: "rm -rf /tmp/build"},
		},
	}

	res, err := brain.GenerateCompanionReply(
		context.Background(),
		model.CompanionRoleAssistant,
		[]model.CompanionMessage{{Role: model.CompanionMsgRoleUser, Content: "先看下我今天忙不忙"}},
		"帮我排一下优先级",
		[]string{"优先级"},
		snap,
		model.BrainSettings{BaseURL: fakeUpstream.URL, APIKey: "sk-asst", HasAPIKey: true, Model: "deepseek-flash"},
	)
	if err != nil {
		t.Fatalf("GenerateCompanionReply assistant failed: %v", err)
	}
	if capturedCount != 3 {
		t.Fatalf("expected 3 messages (sys+1hist+1user), got %d", capturedCount)
	}
	if !strings.Contains(capturedSystem, "主力Mac") || !strings.Contains(capturedSystem, "核对发布清单") || !strings.Contains(capturedSystem, "清理缓存") {
		t.Fatalf("expected assistant system prompt to inject node, todo, and approval, got:\n%s", capturedSystem)
	}
	if res.Meta["source"] != "llm" || res.Meta["role"] != model.CompanionRoleAssistant || res.Meta["context_approvals"] != "1" || res.Meta["context_online_nodes"] != "1" {
		t.Fatalf("unexpected assistant reply meta: %+v", res.Meta)
	}
}
