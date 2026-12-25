package executor

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestBuildMuseExecArgs(t *testing.T) {
	t.Run("fresh task", func(t *testing.T) {
		args, rawCID := buildMuseExecArgs(protocol.TaskDispatchPayload{
			Prompt: "修复登录校验",
		})
		if rawCID != "" {
			t.Fatalf("expected empty rawCID, got %q", rawCID)
		}
		got := strings.Join(args, "|")
		want := "exec|--json|--yolo|修复登录校验"
		if got != want {
			t.Fatalf("args = %q, want %q", got, want)
		}
	})

	t.Run("resume muse session", func(t *testing.T) {
		args, rawCID := buildMuseExecArgs(protocol.TaskDispatchPayload{
			ConversationID: "muse_abc-1234",
			Prompt:         "继续跑单测",
		})
		if rawCID != "abc-1234" {
			t.Fatalf("expected rawCID=abc-1234, got %q", rawCID)
		}
		got := strings.Join(args, "|")
		want := "exec|--json|--yolo|--session-id|abc-1234|继续跑单测"
		if got != want {
			t.Fatalf("args = %q, want %q", got, want)
		}
	})

	t.Run("ignore non-muse prefixes", func(t *testing.T) {
		for _, cid := range []string{"codex_111", "claude_222", "cli_muse_999"} {
			args, rawCID := buildMuseExecArgs(protocol.TaskDispatchPayload{
				ConversationID: cid,
				Prompt:         "hello",
			})
			if rawCID != "" {
				t.Fatalf("expected %q to be ignored, got rawCID=%q", cid, rawCID)
			}
			for _, a := range args {
				if a == "--session-id" {
					t.Fatalf("unexpected --session-id for %q", cid)
				}
			}
		}
	})
}

func TestStreamMuseProcess_JSONLAndSessionBinding(t *testing.T) {
	runner, err := NewRunner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	script := `
echo '{"type":"session_header","session_id":"sess-9988"}'
echo '{"type":"tool_call","tool_call":{"name":"read_file","parameters":{"Path":"/repo/auth.go"}}}'
echo '{"type":"item","item":{"role":"assistant","content":"已完成 auth.go 修复并通过单测"}}'
`
	cmd := exec.Command("/bin/sh", "-c", script)
	var (
		boundTool string
		boundCID  string
		logs      strings.Builder
	)
	st, code, summary, sid := runner.streamMuseProcess(context.Background(), cmd, "proj-1", Callbacks{
		OnLog: func(_, chunk string) {
			logs.WriteString(chunk)
		},
		OnSessionBound: func(_, cid, tool string) {
			boundCID = cid
			boundTool = tool
		},
	})
	if code != 0 || st != protocol.StatusPendingReview {
		t.Fatalf("unexpected result: st=%s code=%d summary=%q", st, code, summary)
	}
	if sid != "muse_sess-9988" || boundCID != "muse_sess-9988" || boundTool != protocol.ToolMuse {
		t.Fatalf("unexpected session bind: sid=%q boundCID=%q boundTool=%q", sid, boundCID, boundTool)
	}
	if !strings.Contains(summary, "已完成 auth.go 修复并通过单测") {
		t.Fatalf("unexpected summary: %q", summary)
	}
	if !strings.Contains(logs.String(), "Step 1:") {
		t.Fatalf("expected formatted tool step in logs, got: %q", logs.String())
	}
}

func TestStreamMuseProcess_MissingBinaryFriendlyError(t *testing.T) {
	runner, err := NewRunner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("/bin/sh", "-c", "echo 'muse: installed binary is missing; rerun the installer' >&2; exit 1")
	st, code, summary, _ := runner.streamMuseProcess(context.Background(), cmd, "", Callbacks{
		OnLog: func(string, string) {},
	})
	if st != protocol.StatusFailed || code == 0 {
		t.Fatalf("expected failure, got st=%s code=%d", st, code)
	}
	if !strings.Contains(summary, "Muse Code 二进制尚未安装完成") {
		t.Fatalf("expected friendly missing-binary guidance, got %q", summary)
	}
	if !isToolUnavailableError("muse: installed binary is missing") {
		t.Fatalf("expected missing binary error to be recognized as tool unavailable")
	}
}
