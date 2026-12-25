package executor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestGeminiDelegatesCodexFullPipeline(t *testing.T) {
	dir := t.TempDir()
	r, err := NewRunner(dir)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	var boundTool, boundConv string
	var logs strings.Builder

	r.geminiCodexHooks = &geminiCodexHooks{
		plan: func(ctx context.Context, workDir string, task protocol.TaskDispatchPayload, cb Callbacks) (string, error) {
			return "1. 修改 auth.go\n2. 运行 go test 验证", nil
		},
		codex: func(ctx context.Context, workDir, brief string, task protocol.TaskDispatchPayload, cb Callbacks) (string, int, string, string) {
			if !strings.Contains(brief, "auth.go") {
				t.Errorf("expected Gemini brief to flow into Codex, got %q", brief)
			}
			return protocol.StatusPendingReview, 0, "已修改 auth.go 并通过全部单测", "019a-codex-session"
		},
		review: func(ctx context.Context, workDir, codexSummary string, files []protocol.RunStoryFileChange, task protocol.TaskDispatchPayload, cb Callbacks) (string, error) {
			return "已完成登录校验改造并验证通过，可直接验收。", nil
		},
	}

	status, code, summary := r.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		TaskID:       "t1",
		SubTaskID:    "st1",
		RunID:        "r1",
		Title:        "改造登录校验",
		Prompt:       "帮我重构登录校验逻辑",
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolGeminiCodex,
		WorkingDir:   dir,
	}, Callbacks{
		OnLog: func(stream, chunk string) {
			logs.WriteString(chunk)
		},
		OnSessionBound: func(projectID, conversationID, agentTool string) {
			boundConv = conversationID
			boundTool = agentTool
		},
	})

	if code != 0 || status != protocol.StatusPendingReview {
		t.Fatalf("expected pending_review/0, got %s/%d (summary=%q)", status, code, summary)
	}
	if !strings.Contains(summary, "已完成登录校验改造") {
		t.Fatalf("expected Gemini review summary, got %q", summary)
	}
	if boundTool != protocol.ToolCodex || boundConv != "codex_019a-codex-session" {
		t.Fatalf("expected codex session bound, got tool=%q conv=%q", boundTool, boundConv)
	}

	// Verify StoryJSON marker emitted cleanly
	logStr := logs.String()
	idx := strings.Index(logStr, protocol.StoryLogTag)
	if idx < 0 {
		t.Fatalf("expected %s in logs, got:\n%s", protocol.StoryLogTag, logStr)
	}
	line := strings.SplitN(logStr[idx+len(protocol.StoryLogTag):], "\n", 2)[0]
	var story protocol.RunStorySummary
	if err := json.Unmarshal([]byte(line), &story); err != nil {
		t.Fatalf("invalid StoryJSON: %v (raw=%s)", err, line)
	}
	if story.Mode != protocol.ToolGeminiCodex || len(story.Stages) != 3 {
		t.Fatalf("unexpected story payload: %+v", story)
	}
	if story.NativeSession != "codex_019a-codex-session" {
		t.Fatalf("expected native session preserved, got %q", story.NativeSession)
	}
}

func TestGeminiDelegatesCodexPlannerFallback(t *testing.T) {
	dir := t.TempDir()
	r, err := NewRunner(dir)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	r.geminiCodexHooks = &geminiCodexHooks{
		plan: func(ctx context.Context, workDir string, task protocol.TaskDispatchPayload, cb Callbacks) (string, error) {
			return "", errors.New("agy timeout")
		},
		codex: func(ctx context.Context, workDir, brief string, task protocol.TaskDispatchPayload, cb Callbacks) (string, int, string, string) {
			return protocol.StatusPendingReview, 0, "Codex 独立完成修复", "abc12345"
		},
		review: func(ctx context.Context, workDir, codexSummary string, files []protocol.RunStoryFileChange, task protocol.TaskDispatchPayload, cb Callbacks) (string, error) {
			return "", errors.New("review skipped")
		},
	}

	status, code, summary := r.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		TaskID:       "t2",
		SubTaskID:    "st2",
		RunID:        "r2",
		Title:        "修复崩溃",
		Prompt:       "修一下启动崩溃",
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolGeminiCodex,
		WorkingDir:   dir,
	}, Callbacks{OnLog: func(stream, chunk string) {}})

	if code != 0 || status != protocol.StatusPendingReview {
		t.Fatalf("expected pending_review/0 even when Gemini planner falls back, got %s/%d", status, code)
	}
	if !strings.Contains(summary, "Codex 独立完成修复") {
		t.Fatalf("unexpected fallback summary: %q", summary)
	}
}

func TestGeminiDelegatesCodexNativeTransports(t *testing.T) {
	dir := fakeCodexSetup(t, "gemini")
	installFakeAgent(t, dir, "agy")
	t.Setenv("GOOGLE_CLOUD_PROJECT", "foreign-project")
	t.Setenv("GEMINI_API_KEY", "synthetic")
	t.Setenv("AGY_ACP_PARENT", "foreign-session")

	runGit := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git fixture: %v: %s", err, out)
		}
	}
	runGit("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("仓库规则：示例 /plan"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new file"), []byte("change"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := NewRunner(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.CodexAppServer.Close()
	task := protocol.TaskDispatchPayload{
		WorkingDir: dir, AgentTool: protocol.ToolGeminiCodex, ExecutorType: protocol.ExecutorCLI,
		Prompt: "执行 /goal", Model: "gemini-test", Effort: "high", Mode: "plan",
	}
	var logs strings.Builder
	var bindings []string
	status, code, summary := r.ExecuteTask(context.Background(), task, Callbacks{
		OnLog:          func(_, line string) { logs.WriteString(line) },
		OnSessionBound: func(_, id, _ string) { bindings = append(bindings, id) },
	})
	if status != protocol.StatusPendingReview || code != 0 || !strings.Contains(summary, "Gemini 验收摘要") {
		t.Fatalf("pipeline result %s/%d %q", status, code, summary)
	}
	if !slices.Equal(bindings, []string{"codex_" + fakeCodexThread}) {
		t.Fatalf("expected one Stage 2 binding: %v", bindings)
	}
	var agyCalls []fakeCodexRecord
	for _, record := range fakeCodexTrace(t) {
		if record.Agent == "agy" {
			agyCalls = append(agyCalls, record)
		}
	}
	if len(agyCalls) != 2 {
		t.Fatalf("expected Gemini planner and reviewer launches: %v", agyCalls)
	}
	for _, call := range agyCalls {
		args := strings.Join(call.Args, " ")
		if call.Env["AGY_CLI_DISABLE_AUTO_UPDATE"] != "true" || call.Env["GOOGLE_CLOUD_PROJECT"] != "" ||
			call.Env["GEMINI_API_KEY"] != "" || call.Env["AGY_ACP_PARENT"] != "" ||
			!strings.Contains(args, "--mode plan") || !strings.Contains(args, "--model gemini-test --effort high") {
			t.Fatalf("unexpected Agy environment/options: %+v", call)
		}
	}
	plan := agyCalls[0].Args[len(agyCalls[0].Args)-1]
	review := agyCalls[1].Args[len(agyCalls[1].Args)-1]
	if !strings.Contains(plan, "/\u200bplan") || !strings.Contains(plan, "执行 /goal") ||
		!strings.Contains(review, "/\u200bsummary 下一行") || !strings.Contains(review, "new file") {
		t.Fatalf("unexpected planning/review input: %q / %q", plan, review)
	}
	start, turns := rpcRecords(t, "thread/start"), rpcRecords(t, "turn/start")
	if len(start) != 1 || len(turns) != 1 || !strings.Contains(string(start[0].Params), `"developerInstructions"`) ||
		!strings.Contains(string(start[0].Params), `"sandbox":"read-only"`) || strings.Contains(string(start[0].Params), "gemini-test") ||
		!strings.Contains(string(turns[0].Params), "Gemini 工程规格") || strings.Contains(string(turns[0].Params), "仓库规则") {
		t.Fatalf("Stage 2 did not preserve the shared Codex contract: %+v %+v", start, turns)
	}
	if strings.Contains(logs.String(), "Model produced invalid output") {
		t.Fatal("transient Gemini output was surfaced as a final failure")
	}
}
