package macos

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestBuildLocalAgentTaskFromRow_CleansLongPathPrefixAndSummary(t *testing.T) {
	projMap := map[string]protocol.LocalProject{
		"proj-visor": {
			ID:   "proj-visor",
			Name: "Visor",
			Path: "/Users/demo/projects/Visor",
		},
	}

	// Case 1: Long absolute path + boilerplate feature prefix, with a sample reply
	row1 := agySummaryRow{
		ConversationID:   "00000000-0000-4000-8000-000000000002",
		Title:            "",
		Preview:          "在项目 /Users/demo/projects/Visor 中完成一项功能扩展：为 App 增加「助理（Assistant）」和「导师（Mentor）」两个能力，并优先采用「新增选项卡（Tab）」的入口形态落地。",
		ProjectID:        "proj-visor",
		Status:           "CASCADE_RUN_STATUS_IDLE",
		StepCount:        81,
		WorkspaceURIs:    `["file:///Users/demo/projects/Visor"]`,
		LastModifiedTime: "2026-12-03 05:01:45+00:00",
	}
	task1 := buildLocalAgentTaskFromRow(row1, projMap, "已完成 Visor Android App 的「助理（Assistant）」与「导师（Mentor）」能力扩展，采用独立底部选项卡形态。")
	if task1.CleanTitle != "为 App 增加「助理」和「导师」两个能力" {
		t.Fatalf("unexpected task1 CleanTitle: %q", task1.CleanTitle)
	}
	if task1.Title != task1.CleanTitle {
		t.Fatalf("expected Title == CleanTitle, got %q vs %q", task1.Title, task1.CleanTitle)
	}
	if task1.Project != "Visor" {
		t.Fatalf("expected Project Visor, got %q", task1.Project)
	}
	if task1.ProjectPath != "/Users/demo/projects/Visor" {
		t.Fatalf("expected full ProjectPath preserved, got %q", task1.ProjectPath)
	}
	if strings.Contains(task1.Title, "/Users/") || strings.Contains(task1.Summary, "/Users/") {
		t.Fatalf("leaked absolute path: title=%q summary=%q", task1.Title, task1.Summary)
	}

	// Case 2: Template prefix without transcript summary -> summary must not duplicate title verbatim
	row2 := agySummaryRow{
		ConversationID: "00000000-0000-4000-8000-000000000003",
		Title:          "",
		Preview:        "请在当前 Visor 项目中处理用户刚刚提交的一条「问题上报」：",
		ProjectID:      "proj-visor",
		Status:         "CASCADE_RUN_STATUS_IDLE",
		StepCount:      55,
		WorkspaceURIs:  `["file:///Users/demo/projects/Visor"]`,
	}
	task2 := buildLocalAgentTaskFromRow(row2, projMap, "")
	if task2.CleanTitle != "处理用户刚刚提交的一条「问题上报」" {
		t.Fatalf("unexpected task2 CleanTitle: %q", task2.CleanTitle)
	}
	if task2.Summary != "" {
		t.Fatalf("expected duplicate summary stripped to empty, got %q", task2.Summary)
	}

	// Case 3: Super-long summary containing embedded absolute paths + attachment workspace first
	row3 := agySummaryRow{
		ConversationID: "00000000-0000-4000-8000-000000000004",
		Title:          "",
		Preview:        "在项目 /Users/demo/projects/Visor 中排查并修复一个 UI 交互 bug：远程控屏界面上的「展示窗口」按钮和「显示所有窗口」按钮，点击后没有任何反应。",
		Status:         "CASCADE_RUN_STATUS_IDLE",
		StepCount:      189,
		WorkspaceURIs:  `["file:///Users/demo/.visor/attachments/run_000000000001","file:///Users/demo/projects/Visor"]`,
	}
	longReply := "在项目 /Users/demo/projects/Visor 中已完成全链路排查与修复：定位到 RemoteControlScreen.kt 中快捷动作分发缺失以及 daemon 侧 Mission Control 唤起参数异常，补充了单元测试并验证远程控屏的窗口切换与展示桌面功能恢复正常，且整体延迟稳定在 60ms 以内。"
	task3 := buildLocalAgentTaskFromRow(row3, nil, longReply)
	if task3.Project != "Visor" {
		t.Fatalf("expected attachment workspace skipped and project Visor resolved, got %q (path=%q)", task3.Project, task3.ProjectPath)
	}
	if strings.Contains(task3.Summary, "/Users/") {
		t.Fatalf("summary leaked raw path: %q", task3.Summary)
	}
	if len([]rune(task3.Summary)) > 122 || !strings.HasSuffix(task3.Summary, "…") {
		t.Fatalf("expected cleanly truncated summary, got len=%d %q", len([]rune(task3.Summary)), task3.Summary)
	}
}

func TestResolveAntigravityProjectFromMap(t *testing.T) {
	projMap := map[string]protocol.LocalProject{
		"proj-parent": {
			ID:    "proj-parent",
			Name:  "ActiveRepos",
			Path:  "/Users/demo/projects",
			Paths: []string{"/Users/demo/projects"},
		},
		"proj-visor": {
			ID:    "proj-visor",
			Name:  "Visor",
			Path:  "/Users/demo/projects/Visor",
			Paths: []string{"/Users/demo/projects/Visor"},
		},
	}

	// 1. Exact project ID match
	p1, ok := resolveAntigravityProjectFromMap(projMap, "proj-visor", "")
	if !ok || p1.Name != "Visor" {
		t.Fatalf("expected Visor by ID, got ok=%v proj=%+v", ok, p1)
	}

	// 2. Nested subdirectory path match picks longest (most specific) project root
	p2, ok := resolveAntigravityProjectFromMap(projMap, "", "/Users/demo/projects/Visor/daemon")
	if !ok || p2.ID != "proj-visor" {
		t.Fatalf("expected proj-visor for nested subdir, got ok=%v proj=%+v", ok, p2)
	}

	// 3. Case-insensitive name match
	p3, ok := resolveAntigravityProjectFromMap(projMap, "visor", "")
	if !ok || p3.ID != "proj-visor" {
		t.Fatalf("expected proj-visor by name, got ok=%v proj=%+v", ok, p3)
	}
}

func TestNormalizeCodexEpochAndMultiAgentProbes(t *testing.T) {
	now := time.Now().Unix()

	// 1. Normal seconds, ms, and corrupt future sentinel (1421475000000)
	if got := normalizeCodexEpoch(now-120, (now-120)*1000, 0, now); got != now-120 {
		t.Fatalf("expected %d, got %d", now-120, got)
	}
	if got := normalizeCodexEpoch(1421475000000, 1421475000000000, 0, now); got != 0 {
		t.Fatalf("expected corrupt sentinel to be ignored (0), got %d", got)
	}

	tmpDir := t.TempDir()

	// 2. Codex rollout: running state (task_started without task_complete)
	codexRunning := filepath.Join(tmpDir, "rollout-running.jsonl")
	err := os.WriteFile(codexRunning, []byte(strings.Join([]string{
		`{"type":"event_msg","payload":{"type":"task_started"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"# AGENTS.md instructions"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"优化任务列表展示"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"正在修改 DispatchScreen.kt"}]}}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	rRun := probeCodexRollout(codexRunning, now, false)
	if !rRun.Running {
		t.Fatalf("expected codex running rollout to be detected as Running=true")
	}
	if !strings.Contains(rRun.Summary, "DispatchScreen.kt") {
		t.Fatalf("expected assistant summary, got %q", rRun.Summary)
	}

	// 3. Codex rollout: completed state (task_complete present)
	codexDone := filepath.Join(tmpDir, "rollout-done.jsonl")
	err = os.WriteFile(codexDone, []byte(strings.Join([]string{
		`{"type":"event_msg","payload":{"type":"task_started"}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","last_agent_message":"全部单测已通过"}}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	rDone := probeCodexRollout(codexDone, now, false)
	if rDone.Running {
		t.Fatalf("expected completed codex rollout to have Running=false")
	}
	if rDone.Summary != "全部单测已通过" {
		t.Fatalf("unexpected completed summary: %q", rDone.Summary)
	}

	// 4. Claude session probe: running vs idle (cost-state)
	claudeRun := filepath.Join(tmpDir, "a1b2c3d4-1111-2222-3333-444455556666.jsonl")
	err = os.WriteFile(claudeRun, []byte(strings.Join([]string{
		`{"type":"user","cwd":"/Users/demo/projects/Visor","message":{"role":"user","content":"重构远控界面"}}`,
		`{"type":"assistant","cwd":"/Users/demo/projects/Visor","message":{"role":"assistant","content":[{"type":"text","text":"正在检查 RemoteControlScreen.kt"}]}}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	cRun, ok := probeClaudeSessionFile(claudeRun, now-5, now, true)
	if !ok || !cRun.Running || cRun.Title != "重构远控界面" {
		t.Fatalf("expected active claude session, got ok=%v res=%+v", ok, cRun)
	}

	claudeIdle := filepath.Join(tmpDir, "b1b2c3d4-1111-2222-3333-444455556666.jsonl")
	err = os.WriteFile(claudeIdle, []byte(strings.Join([]string{
		`{"type":"user","cwd":"/Users/demo/projects/Visor","message":{"role":"user","content":"回答版本号"}}`,
		`{"type":"assistant","cwd":"/Users/demo/projects/Visor","message":{"role":"assistant","content":[{"type":"text","text":"Go 1.25.6"}]}}`,
		`{"type":"cost-state","totalCostUSD":0.01}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	cIdle, ok := probeClaudeSessionFile(claudeIdle, now-10, now, false)
	if !ok || cIdle.Running {
		t.Fatalf("expected idle claude session when ending with cost-state, got ok=%v res=%+v", ok, cIdle)
	}
}

func TestProbeLocalAgentBlockers_AgyCodexClaude(t *testing.T) {
	now := time.Now().Unix()
	tmpDir := t.TempDir()

	// 1. Antigravity transcript ending with ask_question tool call -> P0 need_decision
	agyAsk := filepath.Join(tmpDir, "agy-ask.jsonl")
	err := os.WriteFile(agyAsk, []byte(strings.Join([]string{
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>重构缓存层</USER_REQUEST>"}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"","tool_calls":[{"name":"ask_question","args":{"questions":[{"question":"选择 Redis 还是本地 LRU？"}]}}]}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	pAsk := probeAntigravityTranscriptFile(agyAsk)
	if !pAsk.HasPendingAskQuestion || !strings.Contains(pAsk.PendingQuestionText, "Redis") {
		t.Fatalf("expected pending ask_question parsed, got %+v", pAsk)
	}
	bAsk := protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent:                 "antigravity",
		Status:                "running",
		NowUnix:               now,
		UpdatedAt:             now - 20,
		LastActivityAt:        now - 20,
		HasPendingAskQuestion: pAsk.HasPendingAskQuestion,
		PendingQuestionText:   pAsk.PendingQuestionText,
	})
	if !bAsk.IsBlocked || bAsk.BlockedPriority != protocol.BlockerPriorityP0 || bAsk.BlockedType != protocol.BlockerNeedDecision {
		t.Fatalf("expected P0 need_decision for ask_question, got %+v", bAsk)
	}

	// 2. Antigravity transcript ending with ERROR_MESSAGE (401 auth error) -> P0 missing_auth
	agyErr := filepath.Join(tmpDir, "agy-err.jsonl")
	err = os.WriteFile(agyErr, []byte(strings.Join([]string{
		`{"step_index":1,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"拉取接口"}`,
		`{"step_index":2,"source":"SYSTEM","type":"ERROR_MESSAGE","status":"DONE","error":"401 Unauthorized: API key expired"}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	pErr := probeAntigravityTranscriptFile(agyErr)
	if pErr.ConsecutiveErrors != 1 || !strings.Contains(pErr.UnresolvedError, "401") {
		t.Fatalf("expected unresolved 401 error, got %+v", pErr)
	}
	bErr := protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent:             "antigravity",
		Status:            "idle",
		NowUnix:           now,
		UpdatedAt:         now - 30,
		LastActivityAt:    now - 30,
		UnresolvedError:   pErr.UnresolvedError,
		ConsecutiveErrors: pErr.ConsecutiveErrors,
	})
	if !bErr.IsBlocked || bErr.BlockedPriority != protocol.BlockerPriorityP0 || bErr.BlockedType != protocol.BlockerMissingAuth {
		t.Fatalf("expected P0 missing_auth for 401 ERROR_MESSAGE, got %+v", bErr)
	}

	// 3. Codex rollout with turn_aborted -> P1 retry_failed
	codexAbort := filepath.Join(tmpDir, "codex-abort.jsonl")
	err = os.WriteFile(codexAbort, []byte(strings.Join([]string{
		`{"type":"event_msg","payload":{"type":"task_started"}}`,
		`{"type":"event_msg","payload":{"type":"turn_aborted","reason":"build retry limit exceeded"}}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	rAbort := probeCodexRollout(codexAbort, now, false)
	if rAbort.Running || !rAbort.TurnAborted || !strings.Contains(rAbort.UnresolvedError, "retry limit") {
		t.Fatalf("expected TurnAborted=true with reason, got %+v", rAbort)
	}

	// 4. Claude session ending with AskUserQuestion tool_use -> P0 need_decision
	claudeAsk := filepath.Join(tmpDir, "c1b2c3d4-1111-2222-3333-444455556666.jsonl")
	err = os.WriteFile(claudeAsk, []byte(strings.Join([]string{
		`{"type":"user","cwd":"/Users/demo/projects/Visor","message":{"role":"user","content":"迁移配置"}}`,
		`{"type":"assistant","cwd":"/Users/demo/projects/Visor","message":{"role":"assistant","content":[{"type":"text","text":"请确认是否覆盖现有配置？"},{"type":"tool_use","name":"AskUserQuestion"}]}}`,
	}, "\n")), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	cAsk, ok := probeClaudeSessionFile(claudeAsk, now-15, now, false)
	if !ok || !cAsk.HasPendingAskQuestion {
		t.Fatalf("expected Claude AskUserQuestion detected, got ok=%v res=%+v", ok, cAsk)
	}
}

func TestWindowAndIndexTurnsLongConversation(t *testing.T) {
	all := make([]protocol.AgyConvTurn, 0, 320)
	for i := 0; i < 320; i++ {
		switch {
		case i%40 == 0:
			all = append(all, protocol.AgyConvTurn{Role: "user", Text: fmt.Sprintf("用户指令 #%d：检查核心逻辑", i), StepIndex: i + 1})
		case i == 135:
			all = append(all, protocol.AgyConvTurn{Role: "system", Text: "执行异常: exit status 1 failed", HasError: true, StepIndex: i + 1})
		case i == 210:
			all = append(all, protocol.AgyConvTurn{Role: "agent", Text: "等待审批：是否删除旧文件？", IsApproval: true, StepIndex: i + 1})
		default:
			all = append(all, protocol.AgyConvTurn{Role: "agent", Text: fmt.Sprintf("步骤输出 %d", i), Tools: []string{"查看文件"}, StepIndex: i + 1})
		}
	}

	// Default tail window (limit 120)
	win, total, off, hasMore, milestones := windowAndIndexTurns(all, protocol.AgyConvDetailReqPayload{}, false)
	if total != 320 || off != 200 || !hasMore || len(win) != 120 {
		t.Fatalf("unexpected default window: total=%d off=%d hasMore=%v len=%d", total, off, hasMore, len(win))
	}
	if win[len(win)-1].Kind != "done" || !win[len(win)-1].IsCompletion {
		t.Fatalf("expected last turn classified as done, got %+v", win[len(win)-1])
	}

	// Earliest window (FromStart=true, Limit=80)
	earlyWin, _, earlyOff, earlyHasMore, _ := windowAndIndexTurns(all, protocol.AgyConvDetailReqPayload{FromStart: true, Offset: 0, Limit: 80}, false)
	if earlyOff != 0 || earlyHasMore || len(earlyWin) != 80 || earlyWin[0].Kind != "user" {
		t.Fatalf("unexpected earliest window: off=%d hasMore=%v len=%d first=%+v", earlyOff, earlyHasMore, len(earlyWin), earlyWin[0])
	}

	// Milestones must include user(0), error(135), approval(210), done(319)
	kinds := map[int]string{}
	for _, m := range milestones {
		kinds[m.TurnIndex] = m.Kind
	}
	if kinds[0] != "user" || kinds[135] != "error" || kinds[210] != "approval" || kinds[319] != "done" {
		t.Fatalf("missing key milestones: 0=%q 135=%q 210=%q 319=%q", kinds[0], kinds[135], kinds[210], kinds[319])
	}
}

func TestAntigravityAskQuestionJSONStringAndGenericClear(t *testing.T) {
	tmpDir := t.TempDir()
	// Exact Antigravity transcript format where args.questions is a JSON-encoded string
	qJSON := `"[{\"is_multi_select\":false,\"options\":[\"(Recommended) macOS 桌面端\",\"Android 移动端\"],\"question\":\"本次改造涉及哪一端？\"},{\"is_multi_select\":true,\"options\":[\"(Recommended) 整体视觉升级\",\"任务工作台改造\"],\"question\":\"本次改造具体范围是什么？\"}]"`
	pPending := filepath.Join(tmpDir, "pending.jsonl")
	if err := os.WriteFile(pPending, []byte(strings.Join([]string{
		`{"step_index":52,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>帮我改造 Visor</USER_REQUEST>"}`,
		`{"step_index":53,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"","tool_calls":[{"name":"ask_question","args":{"questions":` + qJSON + `}}]}`,
	}, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	probe := probeAntigravityTranscriptFile(pPending)
	if !probe.HasPendingAskQuestion {
		t.Fatalf("expected HasPendingAskQuestion=true, got %+v", probe)
	}
	if len(probe.PendingQuestions) != 2 {
		t.Fatalf("expected 2 structured pending questions, got %+v", probe.PendingQuestions)
	}
	if !strings.Contains(probe.PendingQuestionText, "共 2 题") || !strings.Contains(probe.PendingQuestionText, "本次改造涉及哪一端") {
		t.Fatalf("unexpected PendingQuestionText: %q", probe.PendingQuestionText)
	}
	if probe.PendingQuestions[0].RecommendedIndex != 0 || !probe.PendingQuestions[1].IsMultiSelect {
		t.Fatalf("unexpected question metadata: %+v", probe.PendingQuestions)
	}

	// Verify AX page detection helper handles "2/2" and snippet matching
	snap := &AXSnapshot{
		Elements: []AXElement{
			{ID: 1, Role: "AXStaticText", Label: "2/2", CX: 0.8, CY: 0.4},
			{ID: 2, Role: "AXButton", Label: "整体视觉升级", CX: 0.4, CY: 0.55},
		},
	}
	if idx := detectVisibleQuestionIndex(snap, probe.PendingQuestions); idx != 1 {
		t.Fatalf("expected visible question index 1, got %d", idx)
	}
	if el, ok := findOptionAXElement(snap, probe.PendingQuestions[1].Options[0], 1); !ok || el.ID != 2 {
		t.Fatalf("expected option AX element 2, got ok=%v el=%+v", ok, el)
	}

	// Once user submits answers, Antigravity writes a GENERIC step ("A1: ...") -> must clear pending state
	pAnswered := filepath.Join(tmpDir, "answered.jsonl")
	if err := os.WriteFile(pAnswered, []byte(strings.Join([]string{
		`{"step_index":53,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"","tool_calls":[{"name":"ask_question","args":{"questions":` + qJSON + `}}]}`,
		`{"step_index":54,"source":"MODEL","type":"GENERIC","status":"DONE","content":"A1: macOS 桌面端\nA2: 整体视觉升级"}`,
	}, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	probe2 := probeAntigravityTranscriptFile(pAnswered)
	if probe2.HasPendingAskQuestion || len(probe2.PendingQuestions) != 0 {
		t.Fatalf("expected pending ask_question cleared after GENERIC step, got %+v", probe2)
	}
}

func TestDesktopConversationTrackingStaysInTargetProject(t *testing.T) {
	const timestamp = "2026-10-01 12:00:00+00:00"
	when := parseSQLiteTime(timestamp)
	rows := []desktopAgyRow{
		{ConversationID: "other", ProjectID: "other-project", LastModifiedTime: timestamp},
		{ConversationID: "target", ProjectID: "target-project", LastModifiedTime: timestamp},
	}
	before := map[string]int64{"target": when}
	if got, ok := findNewOrUpdatedDesktopAntigravityConv(rows, nil, " target-project ", when, before); ok {
		t.Fatalf("tracked outside the target after its own session failed freshness: %+v", got)
	}
	if got, ok := findNewOrUpdatedDesktopAntigravityConv(rows, nil, " target-project ", when, nil); !ok || got.ConversationID != "target" {
		t.Fatalf("expected target project conversation, got %+v ok=%v", got, ok)
	}
	if got, ok := findNewOrUpdatedDesktopAntigravityConv(rows, nil, "", when, nil); !ok || got.ConversationID != "other" {
		t.Fatalf("expected latest conversation for unscoped lookup, got %+v ok=%v", got, ok)
	}
}

func TestAntigravityProjectResolutionRejectsWrongCheckout(t *testing.T) {
	projects := map[string]protocol.LocalProject{
		"a": {ID: "a", Name: "App", Path: "/work/app"},
		"b": {ID: "b", Name: "App", Path: "/other/app"},
	}
	for _, tc := range []struct{ id, dir string }{
		{"a", "/other/app"},
		{"missing", "/work/app"},
		{"", "/custom/App"},
		{"App", ""},
	} {
		if got, ok := resolveAntigravityProjectFromMap(projects, tc.id, tc.dir); ok {
			t.Fatalf("resolved conflicting project ID %q and path %q as %+v", tc.id, tc.dir, got)
		}
	}
}

func TestReadDesktopTranscriptDeltaCapturesNotifyUserAndAskQuestion(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "transcript.jsonl")
	lines := []string{
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","content":"第一轮结论"}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","content":"","tool_calls":[{"name":"notify_user","args":{"Message":"已对比 AGY 与 GPU 图形化消耗，AGY 占 62%"}}]}`,
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, reply, maxStep := readDesktopTranscriptDeltaFromFile(p, 1)
	if maxStep != 2 {
		t.Fatalf("expected maxStep=2, got %d", maxStep)
	}
	if reply != "已对比 AGY 与 GPU 图形化消耗，AGY 占 62%" {
		t.Fatalf("expected notify_user message captured, got %q", reply)
	}

	// Next turn emits ask_question without plain content
	lines = append(lines, `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","content":"","tool_calls":[{"name":"ask_question","args":{"questions":[{"question":"是否直接清理冗余 Hook？","options":["是","否"]}]}}]}`)
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, qReply, maxStep2 := readDesktopTranscriptDeltaFromFile(p, 2)
	if maxStep2 != 3 {
		t.Fatalf("expected maxStep=3, got %d", maxStep2)
	}
	if !strings.Contains(qReply, "是否直接清理冗余 Hook") {
		t.Fatalf("expected ask_question summary captured, got %q", qReply)
	}
}
