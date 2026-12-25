package brain_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imchao9/visor/server/internal/brain"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestLocalSmartPlannerSplitAndVoiceAliases(t *testing.T) {
	nodes := []model.Node{
		{ID: "node_a", Name: "小A", Status: protocol.NodeStatusIdle, Capabilities: []string{"macos", "antigravity-app", "antigravity-cli"}},
		{ID: "node_b", Name: "小B", Status: protocol.NodeStatusIdle, Capabilities: []string{"macos", "codex-cli", "codex-app"}},
		{ID: "node_c", Name: "小C", Status: protocol.NodeStatusIdle, Capabilities: []string{"macos", "claude-cli", "claude-app"}},
	}

	// 1. Multi-clause split with voice aliases ("Antivirus客户端" -> Antigravity desktop, "CodeDesk命令行" -> Codex CLI)
	res, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command:         "让小A 打开 Antivirus 客户端帮我重构首页，让小B 用 CodeDesk 命令行跑一遍单测",
		RequiresConfirm: true,
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand failed: %v", err)
	}
	if res.TaskRequest.Kind != protocol.TaskKindMultiSplit || len(res.TaskRequest.SubTasks) != 2 {
		t.Fatalf("expected multi_split with 2 subtasks, got %s (%d)", res.TaskRequest.Kind, len(res.TaskRequest.SubTasks))
	}
	sub0 := res.TaskRequest.SubTasks[0]
	if sub0.NodeID != "node_a" || sub0.AgentTool != protocol.ToolAntigravity || sub0.ExecutorType != protocol.ExecutorDesktop || sub0.TargetApp != "Antigravity" {
		t.Fatalf("unexpected sub0: %+v", sub0)
	}
	sub1 := res.TaskRequest.SubTasks[1]
	if sub1.NodeID != "node_b" || sub1.AgentTool != protocol.ToolCodex || sub1.ExecutorType != protocol.ExecutorCLI {
		t.Fatalf("unexpected sub1: %+v", sub1)
	}

	// 2. Single command targeting Claude Code desktop
	res2, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "让小C 用 Claude Code 桌面端总结今天的提交日志",
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand 2 failed: %v", err)
	}
	if len(res2.TaskRequest.SubTasks) != 1 || res2.TaskRequest.SubTasks[0].NodeID != "node_c" ||
		res2.TaskRequest.SubTasks[0].AgentTool != protocol.ToolClaude ||
		res2.TaskRequest.SubTasks[0].ExecutorType != protocol.ExecutorDesktop ||
		res2.TaskRequest.SubTasks[0].TargetApp != "Claude" {
		t.Fatalf("unexpected sub for Claude desktop: %+v", res2.TaskRequest.SubTasks)
	}
}

func TestVoiceInstantIntents(t *testing.T) {
	nodes := []model.Node{
		{ID: "node_a", Name: "主力Mac", Status: protocol.NodeStatusIdle},
	}

	// 1. Report bug/task status
	r1, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "上报一下每台机器今天修了多少bug",
	}, nodes, model.BrainSettings{})
	if err != nil || r1.Action != brain.ActionReportTasks || r1.ReportPeriod != "today" {
		t.Fatalf("expected report_tasks/today, got action=%s period=%s err=%v", r1.Action, r1.ReportPeriod, err)
	}

	// 2. Confirm task
	r2, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "确认发送",
	}, nodes, model.BrainSettings{})
	if err != nil || r2.Action != brain.ActionConfirmTask {
		t.Fatalf("expected confirm_task, got %+v err=%v", r2, err)
	}

	// 3. Create personal todo
	r3, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "记个待办：明早十点评审接口",
	}, nodes, model.BrainSettings{})
	if err != nil || r3.Action != brain.ActionCreateTodo || r3.TaskRequest.Title != "明早十点评审接口" {
		t.Fatalf("expected create_todo, got %+v err=%v", r3, err)
	}

	// 4. Direct open app on Mac
	r4, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "打开主力Mac的微信",
	}, nodes, model.BrainSettings{})
	if err != nil || r4.Action != brain.ActionRemoteAction || r4.RemoteAction == nil || r4.RemoteAction.AppName != "WeChat" {
		t.Fatalf("expected remote_action WeChat, got %+v err=%v", r4, err)
	}

	// 5. Open remote control screen
	r5, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "打开主力Mac控屏",
	}, nodes, model.BrainSettings{})
	if err != nil || r5.Action != brain.ActionOpenRemote || len(r5.TargetNodeIDs) != 1 || r5.TargetNodeIDs[0] != "node_a" {
		t.Fatalf("expected open_remote node_a, got %+v err=%v", r5, err)
	}

	// 6. Default starter "查看电脑在线状态" must route to status_nodes (never fall through to empty reply)
	r6, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "查看电脑在线状态",
	}, nodes, model.BrainSettings{})
	if err != nil || r6.Action != brain.ActionStatusNodes {
		t.Fatalf("expected status_nodes for 查看电脑在线状态, got %+v err=%v", r6, err)
	}

	// 7. Polite prefix todo ("帮我记个待办：...") must create a real todo
	r7, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "帮我记个待办：明天上午检查 Visor 自动验收",
	}, nodes, model.BrainSettings{})
	if err != nil || r7.Action != brain.ActionCreateTodo || r7.TaskRequest.Title != "明天上午检查 Visor 自动验收" {
		t.Fatalf("expected create_todo for polite prefix, got %+v err=%v", r7, err)
	}

	// 8. Remote control screen UI voice command ("清空这里的文字" & ASR homophone "晴空这里的文字") routes directly to Vision Computer Use
	for _, phrase := range []string{"清空这里的文字", "请把这个对话框清空一下", "晴空这里的文字", "清空之里的文字"} {
		r8, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
			Command:       phrase,
			FromRemote:    true,
			ActiveDisplay: 2,
			TargetNodeIDs: []string{"node_a"},
		}, nodes, model.BrainSettings{})
		if err != nil || r8.Action != brain.ActionDispatchTask || r8.TaskRequest.ExecutorType != protocol.ExecutorComputerUse || r8.TaskRequest.RequiresConfirm {
			t.Fatalf("expected instant computer_use for remote UI phrase %q, got %+v err=%v", phrase, r8, err)
		}
	}

	// 9. Explicit coding CLI command from remote control still routes to CLI, not computer_use
	r9, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command:       "用 codex 修登录 bug",
		FromRemote:    true,
		ActiveDisplay: 1,
		TargetNodeIDs: []string{"node_a"},
	}, nodes, model.BrainSettings{})
	if err != nil || r9.Action != brain.ActionDispatchTask || r9.TaskRequest.ExecutorType != protocol.ExecutorCLI {
		t.Fatalf("expected cli for explicit codex command, got %+v err=%v", r9, err)
	}
}

func TestAntigravityDefaultsToCLIWithProjectBinding(t *testing.T) {
	nodes := []model.Node{
		{
			ID:           "node_mac",
			Name:         "主力Mac",
			Status:       protocol.NodeStatusIdle,
			Capabilities: []string{"macos", "antigravity-app", "antigravity-cli", "codex-cli"},
			Projects: []protocol.LocalProject{
				{
					ID:     "00000000-0000-4000-8000-000000000010",
					Name:   "Visor",
					Path:   "/Users/demo/projects/Visor",
					Source: "antigravity",
				},
			},
		},
	}

	// 1. Default mobile task with selected project -> routes to Antigravity CLI with project_id & working_dir
	res, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command:     "优化登录页的错误提示文案",
		ProjectID:   "00000000-0000-4000-8000-000000000010",
		ProjectName: "Visor",
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand failed: %v", err)
	}
	if len(res.TaskRequest.SubTasks) != 1 {
		t.Fatalf("expected 1 subtask, got %d", len(res.TaskRequest.SubTasks))
	}
	st := res.TaskRequest.SubTasks[0]
	if st.ExecutorType != protocol.ExecutorCLI || st.AgentTool != protocol.ToolAntigravity || st.TargetApp != "" {
		t.Fatalf("expected Antigravity CLI default, got exec=%s tool=%s app=%s", st.ExecutorType, st.AgentTool, st.TargetApp)
	}
	if st.ProjectID != "00000000-0000-4000-8000-000000000010" || st.WorkingDir != "/Users/demo/projects/Visor" {
		t.Fatalf("expected project binding preserved, got pid=%q wd=%q", st.ProjectID, st.WorkingDir)
	}

	// 2. Explicit PreferredExecutor="cli" still strictly uses CLI
	resCLI, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command:           "优化登录页的错误提示文案",
		PreferredExecutor: protocol.ExecutorCLI,
		ProjectID:         "00000000-0000-4000-8000-000000000010",
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand CLI failed: %v", err)
	}
	if resCLI.TaskRequest.SubTasks[0].ExecutorType != protocol.ExecutorCLI {
		t.Fatalf("expected explicit CLI honored, got %s", resCLI.TaskRequest.SubTasks[0].ExecutorType)
	}

	// 3. Explicit Codex tool still stays on CLI
	resCodex, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "用 codex 跑一下单测",
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand codex failed: %v", err)
	}
	if resCodex.TaskRequest.SubTasks[0].ExecutorType != protocol.ExecutorCLI || resCodex.TaskRequest.SubTasks[0].AgentTool != protocol.ToolCodex {
		t.Fatalf("expected codex CLI, got %+v", resCodex.TaskRequest.SubTasks[0])
	}
}

func TestAutoProjectMatchingAndConsistentCLIExplanation(t *testing.T) {
	nodes := []model.Node{
		{
			ID:           "node_mac",
			Name:         "主力Mac",
			Status:       protocol.NodeStatusIdle,
			Capabilities: []string{"macos", "antigravity-app", "antigravity-cli"},
			Projects: []protocol.LocalProject{
				{
					ID:     "proj_visor",
					Name:   "Visor",
					Path:   "/Users/demo/projects/Visor",
					Source: "antigravity",
				},
				{
					ID:     "proj_api",
					Name:   "api",
					Path:   "/Users/demo/projects/api",
					Source: "antigravity",
				},
			},
		},
	}

	// 1. Mentions Visor in natural language without explicit ProjectID -> auto-binds project & explanation matches CLI mode
	res, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "帮我优化 Visor 的任务卡片进度条",
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand failed: %v", err)
	}
	if res.TaskRequest.ProjectID != "proj_visor" || res.TaskRequest.WorkingDir != "/Users/demo/projects/Visor" {
		t.Fatalf("expected auto-matched Visor project, got pid=%q wd=%q", res.TaskRequest.ProjectID, res.TaskRequest.WorkingDir)
	}
	if res.TaskRequest.SubTasks[0].ExecutorType != protocol.ExecutorCLI {
		t.Fatalf("expected CLI executor, got %s", res.TaskRequest.SubTasks[0].ExecutorType)
	}
	if !containsSub(res.Explanation, "后台命令行") || !containsSub(res.Explanation, "Visor") || containsSub(res.Explanation, "桌面端") {
		t.Fatalf("expected explanation to reflect CLI mode & Visor project cleanly, got %q", res.Explanation)
	}

	// 2. Short ASCII project name "api" must not falsely match "rapid"
	if matched := brain.MatchProjectInText("build a rapid prototype", nodes); matched != nil {
		t.Fatalf("expected no false match for 'rapid', got %+v", matched)
	}
	if matched := brain.MatchProjectInText("check the api endpoints", nodes); matched == nil || matched.ID != "proj_api" {
		t.Fatalf("expected whole-word match for 'api', got %+v", matched)
	}

	// 3. Natural shorthand todo phrases ("待办：...", "todo: ...", "别忘了...") should auto-route to create_todo
	for _, tc := range []struct {
		cmd       string
		wantTitle string
	}{
		{"待办：下午三点同步发布进度", "下午三点同步发布进度"},
		{"TODO: 买一箱矿泉水", "买一箱矿泉水"},
		{"别忘了给测试机充电", "给测试机充电"},
	} {
		r, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{Command: tc.cmd}, nodes, model.BrainSettings{})
		if err != nil || r.Action != brain.ActionCreateTodo || r.TaskRequest.Title != tc.wantTitle {
			t.Fatalf("command %q: expected create_todo %q, got action=%q title=%q err=%v", tc.cmd, tc.wantTitle, r.Action, r.TaskRequest.Title, err)
		}
	}
}

func TestPlanCommandGeminiDelegatesCodex(t *testing.T) {
	nodes := []model.Node{
		{
			ID:           "node-1",
			Name:         "主力Mac",
			Status:       protocol.NodeStatusIdle,
			Capabilities: []string{"antigravity-app", "antigravity-cli", "codex-cli"},
		},
	}
	for _, cmd := range []string{
		"让 Gemini 委托 Codex 重构登录校验模块",
		"/gc 修复单测报错",
	} {
		res, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{Command: cmd}, nodes, model.BrainSettings{})
		if err != nil {
			t.Fatalf("PlanCommand(%q) error: %v", cmd, err)
		}
		if res.Action != brain.ActionDispatchTask {
			t.Fatalf("PlanCommand(%q): expected dispatch_task, got %q", cmd, res.Action)
		}
		if res.TaskRequest.AgentTool != protocol.ToolGeminiCodex {
			t.Fatalf("PlanCommand(%q): expected agent_tool=%q, got %q", cmd, protocol.ToolGeminiCodex, res.TaskRequest.AgentTool)
		}
		if res.TaskRequest.ExecutorType != protocol.ExecutorCLI {
			t.Fatalf("PlanCommand(%q): expected executor_type=%q (must not be overwritten to desktop), got %q", cmd, protocol.ExecutorCLI, res.TaskRequest.ExecutorType)
		}
	}
}

func containsSub(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexStr(s, sub) >= 0)
}

func indexStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestDirectDispatchBypassesLLMAndPreservesPrompt(t *testing.T) {
	var llmCalls atomic.Int32
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer fakeLLM.Close()

	cfg := model.BrainSettings{
		BaseURL:   fakeLLM.URL,
		APIKey:    "sk-test-key",
		HasAPIKey: true,
		Model:     "deepseek-chat",
	}
	nodes := []model.Node{
		{
			ID:           "node-1",
			Name:         "主力Mac",
			Status:       protocol.NodeStatusIdle,
			Capabilities: []string{"antigravity-app", "antigravity-cli", "codex-cli"},
			Projects: []protocol.LocalProject{
				{ID: "p1", Name: "Visor", Path: "/Users/demo/projects/Visor"},
			},
		},
	}

	// 1. DirectDispatch flag bypasses LLM even for question-like task prompt
	r1, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command:        "这个流程不是很通畅，帮我看一下这一块怎么优化会更好呢？",
		DirectDispatch: true,
		ProjectID:      "p1",
		WorkingDir:     "/Users/demo/projects/Visor",
	}, nodes, cfg)
	if err != nil {
		t.Fatalf("DirectDispatch PlanCommand failed: %v", err)
	}
	if r1.Action != brain.ActionDispatchTask || r1.PlannerMode != "direct" {
		t.Fatalf("expected direct dispatch_task, got action=%q mode=%q", r1.Action, r1.PlannerMode)
	}
	if r1.TaskRequest.SubTasks[0].Prompt != "这个流程不是很通畅，帮我看一下这一块怎么优化会更好呢？" {
		t.Fatalf("expected original prompt preserved verbatim, got %q", r1.TaskRequest.SubTasks[0].Prompt)
	}

	// 2. Explicit PreferredTool bypasses LLM
	r2, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command:       "检查一下登录报错原因",
		PreferredTool: protocol.ToolCodex,
	}, nodes, cfg)
	if err != nil || r2.Action != brain.ActionDispatchTask || r2.TaskRequest.AgentTool != protocol.ToolCodex {
		t.Fatalf("expected codex direct dispatch, got %+v err=%v", r2, err)
	}

	// 3. Clear task instruction in auto mode bypasses LLM
	r3, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "帮我修复 Visor 项目的发布逻辑并跑单测",
	}, nodes, cfg)
	if err != nil || r3.Action != brain.ActionDispatchTask || r3.TaskRequest.ProjectID != "p1" {
		t.Fatalf("expected zero-LLM dispatch for clear task, got %+v err=%v", r3, err)
	}

	if llmCalls.Load() != 0 {
		t.Fatalf("expected 0 LLM calls for direct/explicit/clear task dispatch, got %d", llmCalls.Load())
	}
}

func TestLLMGuardsPreventFakeSelectProjectInspectAndEmptySubtaskChatReply(t *testing.T) {
	var mode atomic.Int32
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var reply string
		switch mode.Load() {
		case 1:
			// LLM returns dispatch_task with empty subtasks
			reply = `{"action":"dispatch_task","explanation":"好的，我已经明白了","subtasks":[]}`
		case 2:
			// LLM hallucinates a non-existent project in select_project
			reply = `{"action":"select_project","project_name":"不存在的项目","explanation":"已切换到 不存在的项目"}`
		case 3:
			// LLM returns inspect_agy_conv with empty conversation_id
			reply = `{"action":"inspect_agy_conv","conversation_id":"","explanation":"正在查看该 Antigravity 任务的最新对话详情"}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{"content": reply}},
			},
		})
	}))
	defer fakeLLM.Close()

	cfg := model.BrainSettings{
		BaseURL:   fakeLLM.URL,
		APIKey:    "sk-test-key",
		HasAPIKey: true,
		Model:     "deepseek-chat",
	}
	nodes := []model.Node{
		{
			ID:           "node-1",
			Name:         "主力Mac",
			Status:       protocol.NodeStatusIdle,
			Capabilities: []string{"antigravity-app"},
		},
	}

	// Case 1: empty subtasks must fall back to local dispatch (never chat_reply Toast!)
	mode.Store(1)
	r1, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "为什么这里一直转圈",
	}, nodes, cfg)
	if err != nil || r1.Action != brain.ActionDispatchTask || len(r1.TaskRequest.SubTasks) != 1 {
		t.Fatalf("expected fallback to dispatch_task when LLM returns empty subtasks, got %+v err=%v", r1, err)
	}

	// Case 2: non-existent select_project must not lie "已切换到..."
	mode.Store(2)
	r2, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "切一下项目看看",
	}, nodes, cfg)
	if err != nil || r2.Action != brain.ActionChatReply || strings.Contains(r2.Explanation, "已切换到") {
		t.Fatalf("expected honest non-found message for invalid select_project, got %+v err=%v", r2, err)
	}

	// Case 3: empty inspect_agy_conv must not lie "正在查看..."
	mode.Store(3)
	r3, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "看看那个会话进展怎么样",
	}, nodes, cfg)
	if err != nil || r3.Action != brain.ActionChatReply || strings.Contains(r3.Explanation, "正在查看") {
		t.Fatalf("expected honest not-found message for empty inspect_agy_conv, got %+v err=%v", r3, err)
	}
}

func TestOptimizePromptForDispatchPreservesURLsAndStructure(t *testing.T) {
	fakeLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{"message": map[string]string{
					"content": `{"optimized_prompt":"请在 Visor 项目中排查登录回调超时问题并补充单测。","suggested_title":"排查登录回调超时","reason":"补充了执行范围与单测要求"}`,
				}},
			},
		})
	}))
	defer fakeLLM.Close()

	cfg := model.BrainSettings{
		BaseURL:   fakeLLM.URL,
		APIKey:    "sk-test-key",
		HasAPIKey: true,
		Model:     "deepseek-chat",
	}
	nodes := []model.Node{
		{
			ID:       "node-1",
			Name:     "主力Mac",
			Projects: []protocol.LocalProject{{ID: "p1", Name: "Visor", Path: "/Users/demo/projects/Visor"}},
		},
	}

	res, err := brain.OptimizePromptForDispatch(context.Background(), model.OptimizePromptRequest{
		Command:   "帮我看看 https://example.com/issue/42 这个报错怎么修",
		ProjectID: "p1",
	}, nodes, cfg)
	if err != nil {
		t.Fatalf("OptimizePromptForDispatch failed: %v", err)
	}
	if !strings.Contains(res.OptimizedPrompt, "https://example.com/issue/42") {
		t.Fatalf("expected original URL preserved in optimized prompt, got %q", res.OptimizedPrompt)
	}
	if res.SuggestedTitle != "排查登录回调超时" || res.Reason == "" {
		t.Fatalf("unexpected optimize response: %+v", res)
	}
}

func TestExplicitProjectDispatchFollowsOwnership(t *testing.T) {
	nodes := []model.Node{
		{ID: "b", Name: "节点 B", Status: protocol.NodeStatusIdle, Capabilities: []string{"antigravity-app", "codex-cli"}},
		{ID: "a", Name: "节点 A", Status: protocol.NodeStatusBusy, Projects: []protocol.LocalProject{
			{ID: "project-a", Name: "App", Path: "/node-a/app"},
		}},
	}
	req := model.ControllerCommandRequest{Command: "补充登录回归用例", ProjectID: "project-a", ProjectName: "App"}
	res, err := brain.PlanCommand(context.Background(), req, nodes, model.BrainSettings{})
	if err != nil || res.Action != brain.ActionDispatchTask || len(res.TaskRequest.SubTasks) != 1 {
		t.Fatalf("expected one dispatch, plan=%+v err=%v", res, err)
	}
	st := res.TaskRequest.SubTasks[0]
	if st.NodeID != "a" || st.ProjectID != "project-a" || st.WorkingDir != "/node-a/app" {
		t.Fatalf("unexpected project dispatch: %+v", st)
	}

	// The same name on another node cannot override an exact path or ID.
	nodes[0].Projects = []protocol.LocalProject{{ID: "project-b", Name: "APP", Path: "/node-b/app"}}
	req.TargetNodeIDs = []string{"b"}
	req.WorkingDir = "/node-a/checkout/../app/"
	res, err = brain.PlanCommand(context.Background(), req, nodes, model.BrainSettings{})
	if err != nil || res.Action != brain.ActionChatReply || len(res.TaskRequest.SubTasks) != 0 ||
		!strings.Contains(res.Explanation, "目标节点未找到") || !strings.Contains(res.Explanation, "节点 A") {
		t.Fatalf("expected conflict with the actual owner, plan=%+v err=%v", res, err)
	}

	req.TargetNodeIDs = nil
	nodes[1].Status = protocol.NodeStatusOffline
	res, err = brain.PlanCommand(context.Background(), req, nodes, model.BrainSettings{})
	if err != nil || res.Action != brain.ActionChatReply || len(res.TaskRequest.SubTasks) != 0 ||
		!strings.Contains(res.Explanation, "节点 A") || !strings.Contains(res.Explanation, "离线") {
		t.Fatalf("expected offline owner reply, plan=%+v err=%v", res, err)
	}

	req.TargetNodeIDs = []string{"b"}
	req.ProjectID, req.ProjectName, req.WorkingDir = "", "", "/custom/manual"
	res, err = brain.PlanCommand(context.Background(), req, nodes, model.BrainSettings{})
	if err != nil || res.Action != brain.ActionDispatchTask || len(res.TaskRequest.SubTasks) != 1 ||
		res.TaskRequest.SubTasks[0].NodeID != "b" || res.TaskRequest.SubTasks[0].WorkingDir != req.WorkingDir {
		t.Fatalf("expected unregistered directory passthrough, plan=%+v err=%v", res, err)
	}
}

type projectPlanTransport func(*http.Request) (*http.Response, error)

func (transport projectPlanTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestVoiceProjectContextOverridesLLMDispatch(t *testing.T) {
	previousClient := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = previousClient })
	http.DefaultClient = &http.Client{Transport: projectPlanTransport(func(_ *http.Request) (*http.Response, error) {
		const plan = `{"action":"dispatch_task","explanation":"交给节点 B","subtasks":[{"node_id":"b","project_id":"other","working_dir":"/node-b/other","conversation_id":"wrong-session","executor_type":"desktop","agent_tool":"antigravity","prompt":"补充登录回归用例"}]}`
		body, err := json.Marshal(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": plan}}}})
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	nodes := []model.Node{
		{ID: "b", Name: "节点 B", Status: protocol.NodeStatusIdle, Capabilities: []string{"antigravity-app"}},
		{ID: "a", Name: "节点 A", Status: protocol.NodeStatusBusy, Capabilities: []string{"codex-cli", "antigravity-app"},
			Projects: []protocol.LocalProject{{ID: "sandbox:app", Name: "App", Path: "/node-a/app", Source: "sandbox"}}},
	}
	req := model.ControllerCommandRequest{Command: "补充登录回归用例", VoiceMode: true, ProjectName: "app", PreferredTool: "auto"}
	res, err := brain.PlanCommand(context.Background(), req, nodes, model.BrainSettings{HasAPIKey: true, APIKey: "test", BaseURL: "http://llm.invalid"})
	if err != nil || res.PlannerMode != "llm" || res.Action != brain.ActionDispatchTask || len(res.TaskRequest.SubTasks) != 1 {
		t.Fatalf("expected LLM dispatch, plan=%+v err=%v", res, err)
	}
	st := res.TaskRequest.SubTasks[0]
	if st.NodeID != "a" || st.ProjectID != "sandbox:app" || st.WorkingDir != "/node-a/app" || st.ConversationID != "" ||
		st.ExecutorType != protocol.ExecutorCLI || st.AgentTool != protocol.ToolAuto {
		t.Fatalf("LLM overrides leaked into dispatch: %+v", st)
	}
	if res.TaskRequest.ProjectID != st.ProjectID || res.TaskRequest.WorkingDir != st.WorkingDir || strings.Contains(res.Explanation, "节点 B") {
		t.Fatalf("task context disagrees with the subtask: %+v", res)
	}
}

func TestSandboxProjectAutoUsesCLI(t *testing.T) {
	nodes := []model.Node{{
		ID: "a", Status: protocol.NodeStatusIdle, Capabilities: []string{"antigravity-app", "codex-cli"},
		Projects: []protocol.LocalProject{{ID: "sandbox:app", Name: "App", Path: "/node-a/app", Source: "sandbox"}},
	}}
	req := model.ControllerCommandRequest{Command: "补充登录回归用例", ProjectID: "sandbox:app", PreferredTool: "auto"}
	res, err := brain.PlanCommand(context.Background(), req, nodes, model.BrainSettings{})
	if err != nil || len(res.TaskRequest.SubTasks) != 1 ||
		res.TaskRequest.SubTasks[0].ExecutorType != protocol.ExecutorCLI || res.TaskRequest.SubTasks[0].AgentTool != protocol.ToolAuto {
		t.Fatalf("expected automatic CLI dispatch, plan=%+v err=%v", res, err)
	}
}

func TestPlanCommand_MuseRoutingAndWordBoundary(t *testing.T) {
	nodes := []model.Node{
		{ID: "node_codex", Name: "节点A", Status: protocol.NodeStatusIdle, Capabilities: []string{"macos", "codex-cli"}},
		{ID: "node_muse", Name: "节点B", Status: protocol.NodeStatusIdle, Capabilities: []string{"macos", "muse-cli"}},
	}

	res, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "用 Muse 帮我重构支付回调并补单测",
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand failed: %v", err)
	}
	if len(res.TaskRequest.SubTasks) != 1 {
		t.Fatalf("expected 1 subtask, got %d", len(res.TaskRequest.SubTasks))
	}
	sub := res.TaskRequest.SubTasks[0]
	if sub.AgentTool != protocol.ToolMuse || sub.ExecutorType != protocol.ExecutorCLI || sub.NodeID != "node_muse" {
		t.Fatalf("expected muse CLI on node_muse, got %+v", sub)
	}

	// Ensure ordinary English words like "museum" do not trigger Muse routing
	res2, err := brain.PlanCommand(context.Background(), model.ControllerCommandRequest{
		Command: "修复 museum 展示页的样式问题",
	}, nodes, model.BrainSettings{})
	if err != nil {
		t.Fatalf("PlanCommand museum failed: %v", err)
	}
	if len(res2.TaskRequest.SubTasks) != 1 || res2.TaskRequest.SubTasks[0].AgentTool == protocol.ToolMuse {
		t.Fatalf("expected museum not to route to muse, got %+v", res2.TaskRequest.SubTasks)
	}
}

func TestAntigravityDispatchRouteSelection(t *testing.T) {
	for _, tc := range []struct {
		command, preferred, want string
		appOnly                  bool
	}{
		{"帮我修复桌面端 App 的启动错误", "auto", protocol.ExecutorCLI, false},
		{"让 Antigravity 客户端帮我跑单测", "auto", protocol.ExecutorDesktop, false},
		{"用命令行修复 Antigravity 桌面端的错误", "auto", protocol.ExecutorCLI, false},
		{"帮我跑单测", protocol.ExecutorDesktop, protocol.ExecutorDesktop, false},
		{"帮我跑单测", "auto", protocol.ExecutorDesktop, true},
	} {
		node := model.Node{ID: "mac", Status: protocol.NodeStatusIdle, Capabilities: []string{"antigravity-app"}}
		if !tc.appOnly {
			node.Capabilities = append(node.Capabilities, "antigravity-cli")
		}
		res, err := brain.PlanCommand(t.Context(), model.ControllerCommandRequest{
			Command: tc.command, PreferredTool: protocol.ToolAntigravity, PreferredExecutor: tc.preferred, DirectDispatch: true,
		}, []model.Node{node}, model.BrainSettings{})
		if err != nil || len(res.TaskRequest.SubTasks) != 1 || res.TaskRequest.SubTasks[0].ExecutorType != tc.want || res.TaskRequest.ExecutorType != tc.want {
			t.Errorf("%q: want %s, got %s (%v)", tc.command, tc.want, res.TaskRequest.ExecutorType, err)
		}
	}
}
