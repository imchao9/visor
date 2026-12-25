package executor

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestCodexEnvironment(t *testing.T) {
	removed := strings.Fields(`
CODEX_THREAD_ID CODEX_SESSION_ID CODEX_TOOL_CALL_ID CODEX_VERSION CODEX_CI CODEX_PERMISSION_PROFILE
CODEX_APPLY_PATCH_PRESERVE_LINE_ENDINGS CODEX_PLUGIN_METRICS_OUTPUT CODEX_WINDOWS_REGISTERED_CORE
CLAUDECODE CLAUDE_CODE_CHILD_SESSION CLAUDE_CODE_SESSION_ID CLAUDE_CODE_BRIDGE_SESSION_ID
CLAUDE_CODE_HOST_SESSION_ID CLAUDE_CODE_SESSION_ATTENDED CLAUDE_CODE_MESSAGING_SOCKET
CLAUDE_CODE_MESSAGING_TOKEN CLAUDE_CODE_EXECPATH CLAUDE_CODE_ENTRYPOINT CLAUDE_CODE_DESKTOP_APP_VERSION
CLAUDE_EFFORT CLAUDE_PID CLAUDE_AGENT_SDK_VERSION ANTIGRAVITY_PARENT ANTIGRAVITY_ANOTHER_SETTING
`)
	keep := []string{"CODEX_HOME=/tmp/isolated", "PATH=/bin", "HTTPS_PROXY=inherit", "CODEX_THREAD_ID_OTHER=keep"}
	env := slices.Clone(keep)
	for _, key := range removed {
		env = append(env, key+"=parent")
	}
	if got := codexEnvironment(env); !slices.Equal(got, keep) {
		t.Fatalf("environment = %v; want %v", got, keep)
	}
}

func TestCodexCLIStreamingAndArgs(t *testing.T) {
	for _, test := range []struct {
		name, mode, resume string
		required           []string
		forbidden          []string
	}{
		{"plan", "plan", "", []string{"--sandbox", "read-only", "-C", "--add-dir"}, []string{"resume", "--dangerously-bypass-approvals-and-sandbox"}},
		{"edit", "accept-edits", "", []string{"--sandbox", "workspace-write", "--add-dir"}, []string{"--dangerously-bypass-approvals-and-sandbox"}},
		{"auto", "auto", "", []string{"--dangerously-bypass-approvals-and-sandbox", "--add-dir"}, []string{"--sandbox"}},
		{"default", "", "", []string{"--dangerously-bypass-approvals-and-sandbox"}, []string{"--sandbox"}},
		{"resume-edit", "accept-edits", "codex_" + fakeCodexThread, []string{"resume", "sandbox_mode=workspace-write", fakeCodexThread}, []string{"--sandbox", "--add-dir", "-C"}},
		{"resume-plan", "plan", fakeCodexThread, []string{"resume", "sandbox_mode=read-only", fakeCodexThread}, []string{"--sandbox", "-C"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := fakeCodexSetup(t, "cli")
			t.Setenv("VISOR_CODEX_TRANSPORT", "cli")
			attachment := filepath.Join(dir, "attachments with spaces")
			task := protocol.TaskDispatchPayload{Mode: test.mode, ConversationID: test.resume, Model: "gpt-test", Effort: "max", ProjectID: "test-project"}
			var logs strings.Builder
			var bound []string
			status, code, summary, id := (&Runner{}).runCodex(context.Background(), dir, task, attachment, "project rules", "-user prompt", Callbacks{
				OnLog:          func(_, chunk string) { logs.WriteString(chunk) },
				OnSessionBound: func(project, id, tool string) { bound = append(bound, project+"/"+id+"/"+tool) },
			})
			if status != protocol.StatusPendingReview || code != 0 || summary != "CLI 最终结果" || id != "codex_"+fakeCodexThread {
				t.Fatalf("CLI result: %s/%d %q %q", status, code, summary, id)
			}
			if !slices.Equal(bound, []string{"test-project/codex_" + fakeCodexThread + "/codex"}) {
				t.Fatalf("unexpected bindings: %v", bound)
			}
			records := fakeCodexTrace(t)
			if len(records) != 1 || records[0].Cwd != dir || len(records[0].Env) != 1 || records[0].Args[0] != "exec" {
				t.Fatalf("unexpected CLI invocation: %+v", records)
			}
			args := records[0].Args
			for _, required := range append(test.required, "--json", "--skip-git-repo-check", "--model", "gpt-test", "model_reasoning_effort=max", `developer_instructions="project rules"`, "-user prompt") {
				if !slices.Contains(args, required) {
					t.Errorf("missing %q from %v", required, args)
				}
			}
			if test.name == "resume-edit" && !slices.Contains(args, `sandbox_workspace_write.writable_roots=["`+attachment+`"]`) {
				t.Errorf("resume lost attachment directory: %v", args)
			}
			for _, forbidden := range test.forbidden {
				if slices.Contains(args, forbidden) {
					t.Errorf("unexpected %q in %v", forbidden, args)
				}
			}
			for _, line := range []string{"Step 1: 执行命令", "Command exited with code 7", "Step 2: Codex 回复", "fake stderr"} {
				if !strings.Contains(logs.String(), line) {
					t.Errorf("missing %q", line)
				}
			}
		})
	}
}

func TestCodexCLIHandshakeFallback(t *testing.T) {
	for _, mode := range []string{"fallback", "handshake-timeout"} {
		t.Run(mode, func(t *testing.T) {
			dir := fakeCodexSetup(t, mode)
			r := &Runner{}
			defer r.CodexAppServer.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			var logs strings.Builder
			status, code, summary, id := r.runCodex(ctx, dir, protocol.TaskDispatchPayload{}, "", "", "user", Callbacks{OnLog: func(_, line string) { logs.WriteString(line) }})
			if status != protocol.StatusPendingReview || code != 0 || summary != "CLI 最终结果" || id != "codex_"+fakeCodexThread {
				t.Fatalf("CLI fallback: %s/%d %q %q", status, code, summary, id)
			}
			if !strings.Contains(logs.String(), "回退至 codex exec --json") {
				t.Fatal("missing transport fallback notice")
			}
			var launches []string
			for _, record := range fakeCodexTrace(t) {
				if record.Kind == "launch" {
					launches = append(launches, record.Args[0])
				}
			}
			if !slices.Equal(launches, []string{"app-server", "exec"}) || len(r.CodexAppServer.LocalTasksSnapshot()) != 0 {
				t.Fatalf("unexpected launches or leaked app-server: %v", launches)
			}
		})
	}
}

func TestCodexCLITerminalState(t *testing.T) {
	for _, test := range []struct{ name, status, summary string }{
		{"legacy", protocol.StatusPendingReview, "旧版文本结果"},
		{"cli-failure", protocol.StatusFailed, "fake CLI failure"},
		{"cli-no-terminal", protocol.StatusFailed, "Codex CLI 未返回 turn.completed"},
		{"idle", protocol.StatusFailed, "Codex CLI 长时间无输出"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := fakeCodexSetup(t, test.name)
			t.Setenv("VISOR_CODEX_TRANSPORT", "cli")
			r := &Runner{CLIIdleTimeout: time.Second}
			status, _, summary, id := r.runCodex(context.Background(), dir, protocol.TaskDispatchPayload{}, "", "", "user", Callbacks{})
			if status != test.status || summary != test.summary || (test.name != "idle" && id != "codex_"+fakeCodexThread) {
				t.Fatalf("got %s, %q, %q", status, summary, id)
			}
		})
	}
}
