package executor_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/daemon/internal/executor"
	"github.com/imchao9/visor/shared/protocol"
)

func TestSandboxEnforcementAndShellStreaming(t *testing.T) {
	sandbox := t.TempDir()
	runner, err := executor.NewRunner(sandbox)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	// Path traversal must be rejected
	if _, err := runner.ResolveSandboxDir("../../etc"); err == nil {
		t.Fatalf("expected error for sandbox escape")
	}
	if _, err := runner.ResolveSandboxDir("/etc"); err == nil {
		t.Fatalf("expected error for absolute system path /etc")
	}

	// Known local Agent runtime roots (~/.codex, ~/.codex/worktrees/*) must be allowed
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	codexDir := filepath.Join(fakeHome, ".codex")
	codexWt := filepath.Join(codexDir, "worktrees", "demo")
	if resolved, err := runner.ResolveSandboxDir(codexDir); err != nil || resolved != codexDir {
		t.Fatalf("expected ~/.codex to be allowed, got %q err=%v", resolved, err)
	}
	if resolved, err := runner.ResolveSandboxDir(codexWt); err != nil || resolved != codexWt {
		t.Fatalf("expected ~/.codex/worktrees/demo to be allowed, got %q err=%v", resolved, err)
	}
	if _, err := runner.ResolveSandboxDir(fakeHome); err == nil {
		t.Fatalf("expected bare $HOME to remain disallowed")
	}

	// Valid relative path works
	sub, err := runner.ResolveSandboxDir("proj_a")
	if err != nil || !strings.HasPrefix(sub, sandbox) {
		t.Fatalf("unexpected resolved path: %s (err=%v)", sub, err)
	}

	// Read-only shell task streams multi-line output and auto-completes as done
	var logs strings.Builder
	status, code, summary := runner.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		Title:        "smoke test",
		Prompt:       "echo line_one_visor && echo line_two_visor",
		ExecutorType: protocol.ExecutorShell,
		WorkingDir:   "proj_a",
	}, executor.Callbacks{
		OnLog: func(_, chunk string) {
			logs.WriteString(chunk)
		},
		OnArtifact: func(_, _, _ string) {},
	})
	if status != protocol.StatusDone || code != 0 {
		t.Fatalf("expected done/0 for read-only shell, got %s/%d (summary=%s)", status, code, summary)
	}
	if !strings.Contains(logs.String(), "line_one_visor") || !strings.Contains(summary, "line_one_visor") || !strings.Contains(summary, "line_two_visor") {
		t.Fatalf("expected multi-line summary to preserve both lines, got summary=%q logs=%q", summary, logs.String())
	}

	// Mutating shell task stays pending_review for verification
	status2, code2, summary2 := runner.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		Title:        "write file test",
		Prompt:       "touch created_marker.txt",
		ExecutorType: protocol.ExecutorShell,
		WorkingDir:   "proj_a",
	}, executor.Callbacks{
		OnLog:      func(_, _ string) {},
		OnArtifact: func(_, _, _ string) {},
	})
	if status2 != protocol.StatusPendingReview || code2 != 0 {
		t.Fatalf("expected pending_review/0 for mutating shell, got %s/%d (summary=%s)", status2, code2, summary2)
	}
}

func TestRiskyCommandApprovalGate(t *testing.T) {
	sandbox := t.TempDir()
	runner, err := executor.NewRunner(sandbox)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}

	called := false
	status, code, _ := runner.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		Title:        "dangerous cleanup",
		Prompt:       "rm -rf /tmp/fake_dir",
		ExecutorType: protocol.ExecutorShell,
	}, executor.Callbacks{
		OnLog:      func(_, _ string) {},
		OnArtifact: func(_, _, _ string) {},
		OnNeedApproval: func(tool, desc, preview string) (bool, error) {
			called = true
			return false, nil // Deny from phone
		},
	})
	if !called {
		t.Fatalf("expected approval callback to be triggered for rm -rf")
	}
	if status != protocol.StatusBlocked || code == 0 {
		t.Fatalf("expected blocked status when denied, got %s/%d", status, code)
	}
}

func TestAttachmentMaterializationPromptAndCleanup(t *testing.T) {
	sandbox := t.TempDir()
	attRoot := t.TempDir()
	runner, err := executor.NewRunner(sandbox)
	if err != nil {
		t.Fatalf("NewRunner: %v", err)
	}
	runner.AttachmentsRoot = attRoot

	// Seed an expired attachment directory (> 24h old)
	staleDir := filepath.Join(attRoot, "run_stale_old")
	if err := os.MkdirAll(staleDir, 0o700); err != nil {
		t.Fatalf("mkdir stale: %v", err)
	}
	oldTime := time.Now().Add(-36 * time.Hour)
	_ = os.Chtimes(staleDir, oldTime, oldTime)

	pngB64 := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="
	dir, files, err := runner.MaterializeAttachments(context.Background(), protocol.TaskDispatchPayload{
		RunID: "run_fresh_01",
		Attachments: []protocol.TaskAttachment{
			{ID: "att_1", Name: "bug 截图.png", MimeType: "image/png", DataB64: pngB64},
			{ID: "att_2", Name: "ui_ref.png", MimeType: "image/png", DataB64: pngB64},
		},
	})
	if err != nil {
		t.Fatalf("MaterializeAttachments: %v", err)
	}
	if len(files) != 2 || !strings.HasPrefix(dir, attRoot) {
		t.Fatalf("expected 2 materialized files under %s, got %d (%s)", attRoot, len(files), dir)
	}
	wantBytes, _ := base64.StdEncoding.DecodeString(pngB64)
	for _, f := range files {
		got, rErr := os.ReadFile(f.Path)
		if rErr != nil || string(got) != string(wantBytes) {
			t.Fatalf("materialized file mismatch for %s: err=%v len=%d", f.Path, rErr, len(got))
		}
	}

	// Stale directory must have been cleaned up
	if _, err := os.Stat(staleDir); !os.IsNotExist(err) {
		t.Fatalf("expected expired attachment dir %s to be deleted", staleDir)
	}

	prompt := executor.BuildPromptWithAttachments("请帮我分析这两张报错图", files)
	if !strings.Contains(prompt, files[0].Path) || !strings.Contains(prompt, files[1].Path) || !strings.Contains(prompt, "共 2 张") {
		t.Fatalf("augmented prompt missing expected paths: %s", prompt)
	}
}

type desktopSubmissionTransport func(*http.Request) (*http.Response, error)

func (transport desktopSubmissionTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestDesktopRejectsUnregisteredExplicitProjectBeforeSubmission(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "http://native.invalid")
	t.Setenv("ANTIGRAVITY_CSRF_TOKEN", "test")
	var nativeCalls int
	client := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = client })
	http.DefaultClient = &http.Client{Transport: desktopSubmissionTransport(func(_ *http.Request) (*http.Response, error) {
		nativeCalls++
		return nil, errors.New("unexpected native submission")
	})}

	binDir := t.TempDir()
	t.Setenv("PATH", binDir)
	t.Setenv("VISOR_TEST_OPEN_MARKER", filepath.Join(binDir, "called"))
	openStub := "#!/bin/sh\nprintf called > \"$VISOR_TEST_OPEN_MARKER\"\nexit 1\n"
	if err := os.WriteFile(filepath.Join(binDir, "open"), []byte(openStub), 0o755); err != nil {
		t.Fatal(err)
	}

	sandbox := t.TempDir()
	projectDir := filepath.Join(sandbox, "workspace")
	if err := os.Mkdir(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	runner, err := executor.NewRunner(sandbox)
	if err != nil {
		t.Fatal(err)
	}
	for _, projectID := range []string{"", "sandbox:workspace", "unregistered"} {
		var sessionBound bool
		status, code, summary := runner.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
			Title: "登录回归", Prompt: "补充回归用例", ExecutorType: protocol.ExecutorDesktop,
			AgentTool: protocol.ToolAntigravity, ProjectID: projectID, WorkingDir: projectDir,
		}, executor.Callbacks{OnSessionBound: func(_, _, _ string) { sessionBound = true }})
		if status != protocol.StatusFailed || code == 0 || sessionBound ||
			!strings.Contains(summary, "未在 Antigravity 注册") || !strings.Contains(summary, "已中止提交") {
			t.Fatalf("project %q was not rejected before Desktop submission: %s %d %q bound=%v", projectID, status, code, summary, sessionBound)
		}
	}
	if nativeCalls != 0 {
		t.Fatalf("made %d native calls for unregistered projects", nativeCalls)
	}
	if _, err := os.Stat(filepath.Join(binDir, "called")); !os.IsNotExist(err) {
		t.Fatalf("attempted to open the Desktop app, marker err=%v", err)
	}

}

func TestExplicitMissingProjectIDDoesNotFallBackToSandbox(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	runner, err := executor.NewRunner(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	status, code, summary := runner.ExecuteTask(context.Background(), protocol.TaskDispatchPayload{
		Title: "确认目录", Prompt: "pwd", ExecutorType: protocol.ExecutorShell, ProjectID: "missing-project",
	}, executor.Callbacks{})
	if status != protocol.StatusFailed || code == 0 || !strings.Contains(summary, "未找到显式项目") ||
		!strings.Contains(summary, "missing-project") {
		t.Fatalf("missing ProjectID should stop command execution: %s %d %q", status, code, summary)
	}
}

func TestDesktopRegisteredProjectNeverCallsPrivateService(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ANTIGRAVITY_LS_ADDRESS", "http://native.invalid")
	t.Setenv("ANTIGRAVITY_CSRF_TOKEN", "test")
	projects := filepath.Join(home, ".gemini", "config", "projects")
	if err := os.MkdirAll(projects, 0o755); err != nil {
		t.Fatal(err)
	}
	sandbox := t.TempDir()
	projectDir := filepath.Join(sandbox, "workspace")
	if err := os.Mkdir(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	uri := (&url.URL{Scheme: "file", Path: projectDir}).String()
	registration := map[string]any{
		"id": "registered", "name": "Workspace",
		"projectResources": map[string]any{"resources": []map[string]string{{"folderUri": uri}}},
	}
	body, err := json.Marshal(registration)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projects, "registered.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}

	client := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = client })
	var calls int
	http.DefaultClient = &http.Client{Transport: desktopSubmissionTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("unexpected direct HTTP submission")
	})}
	// The isolated PATH has no open binary. GUI dispatch must stop there.
	runner, err := executor.NewRunner(sandbox)
	if err != nil {
		t.Fatal(err)
	}
	status, _, summary := runner.ExecuteTask(t.Context(), protocol.TaskDispatchPayload{
		Title: "登录回归", Prompt: "补充回归用例", ExecutorType: protocol.ExecutorDesktop,
		AgentTool: protocol.ToolAntigravity, ProjectID: "registered", WorkingDir: projectDir,
	}, executor.Callbacks{})
	if calls != 0 || status != protocol.StatusFailed || !strings.Contains(summary, "failed to open desktop app") {
		t.Fatalf("expected GUI only, got HTTP calls=%d status=%s summary=%q", calls, status, summary)
	}
}
