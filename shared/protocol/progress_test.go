package protocol

import "testing"

func TestDisplayStateForStatus(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{StatusRunning, DisplayStateRunning},
		{StatusDispatched, DisplayStateRunning},
		{StatusWaitingApproval, DisplayStateRunning},
		{StatusInProgress, DisplayStateRunning},
		{StatusTodo, DisplayStateIdle},
		{StatusQueued, DisplayStateIdle},
		{StatusPendingConfirm, DisplayStateIdle},
		{StatusPendingReview, DisplayStateIdle},
		{StatusCancelled, DisplayStateIdle},
		{"idle", DisplayStateIdle},
		{StatusDone, DisplayStateDone},
		{StatusFailed, DisplayStateFailed},
		{StatusBlocked, DisplayStateFailed},
	}
	for _, tc := range cases {
		if got := DisplayStateForStatus(tc.in); got != tc.want {
			t.Errorf("DisplayStateForStatus(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseRunProgress(t *testing.T) {
	raw := "\x1b[32m[Visor] 使用指定项目目录: /Users/demo/projects/Visor\x1b[0m\n" +
		"[Visor] 在目录 /Users/demo/projects/Visor 调用 Antigravity CLI (agy)...\n" +
		"Step 1: 读取文件 — handler.go\n" +
		"Step 2: 检索代码 — CreateTask\n" +
		"Step 3: 修改代码 — /Users/demo/projects/Visor/server/internal/api/handler.go\n"

	prog := ParseRunProgress(raw)
	if prog.StepCount != 3 {
		t.Fatalf("expected StepCount=3, got %d (%+v)", prog.StepCount, prog)
	}
	if len(prog.Steps) != 3 {
		t.Fatalf("expected 3 structured steps without boilerplate paths, got %d (%+v)", len(prog.Steps), prog.Steps)
	}
	if prog.CurrentAction != "修改代码 · handler.go" {
		t.Fatalf("expected clean CurrentAction '修改代码 · handler.go', got %q", prog.CurrentAction)
	}
	if prog.Steps[2].Index != 3 || prog.Steps[2].Action != "修改代码" || prog.Steps[2].Detail != "handler.go" {
		t.Fatalf("unexpected step[2]: %+v", prog.Steps[2])
	}
}
