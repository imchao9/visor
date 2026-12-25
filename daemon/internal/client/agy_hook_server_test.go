package client

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

func TestAgyHookReceiverAuthentication(t *testing.T) {
	var records, changes int
	handler := agyHookHandler("fixture", func(event macos.AgyHookEvent) bool {
		records++
		if event.ConversationID != "fixture" || event.Name != "PreToolUse" || event.ToolID != "q-1" || event.ToolName != "ask_question" {
			t.Fatalf("unexpected event: %+v", event)
		}
		return true
	}, func() { changes++ })
	for _, test := range []struct {
		remote, authorization string
		want                  int
	}{
		{"127.0.0.1:234", "", http.StatusUnauthorized},
		{"127.0.0.1:234", "Bearer invalid", http.StatusUnauthorized},
		{"192.0.2.1:234", "Bearer fixture", http.StatusUnauthorized},
		{"127.0.0.1:234", "Bearer fixture", http.StatusNoContent},
	} {
		req := httptest.NewRequest(http.MethodPost, "/hook/antigravity", strings.NewReader(
			`{"conversationId":"fixture","toolCall":{"id":"q-1","name":"ask_question","args":{"question":"Continue?"}}}`))
		req.RemoteAddr = test.remote
		req.Header.Set("Authorization", test.authorization)
		req.Header.Set("X-Visor-Hook-Event", "PreToolUse")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != test.want {
			t.Fatalf("remote=%s code=%d want=%d", test.remote, w.Code, test.want)
		}
	}
	if records != 1 || changes != 1 {
		t.Fatalf("records=%d changes=%d", records, changes)
	}
}

func TestAgyHookServerEndToEndScriptDelivery(t *testing.T) {
	home := t.TempDir()
	var notified atomic.Int32
	stop, err := startAgyHookServer(home, func() { notified.Add(1) })
	if err != nil {
		t.Fatalf("startAgyHookServer: %v", err)
	}
	defer stop()

	raw, err := os.ReadFile(filepath.Join(home, ".gemini", "config", "hooks.json"))
	if err != nil {
		t.Fatalf("read hooks.json: %v", err)
	}
	var bundles map[string]struct {
		PreToolUse []struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"PreToolUse"`
	}
	if err := json.Unmarshal(raw, &bundles); err != nil {
		t.Fatalf("unmarshal hooks.json: %v", err)
	}
	cmdStr := bundles["visor-status"].PreToolUse[0].Hooks[0].Command
	if !strings.HasPrefix(cmdStr, "/bin/sh -c ") {
		t.Fatalf("expected /bin/sh -c command for ACP argv tokenization, got %q", cmdStr)
	}
	// Execute the installed hook command just like Antigravity does.
	cmd := exec.Command("/bin/sh", "-c", cmdStr)
	cmd.Stdin = strings.NewReader(`{"conversationId":"e2e-hook-conv","toolCall":{"id":"q-e2e","name":"ask_question","args":{"question":"Ship it?"}}}`)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("hook script failed: %v (out=%q)", err, out)
	}
	if len(out) != 0 {
		t.Fatalf("PreToolUse must emit zero stdout bytes, got %q", out)
	}
	if notified.Load() < 1 {
		t.Fatalf("expected hook server to receive live POST and trigger callback, got count=%d", notified.Load())
	}
	overlaid := macos.OverlayAgyHookTasks([]protocol.LocalAgentTask{{ID: "e2e-hook-conv", Agent: protocol.ToolAntigravity, Status: "idle"}})
	if len(overlaid) != 1 || !overlaid[0].IsBlocked || len(overlaid[0].PendingQuestions) != 1 {
		t.Fatalf("expected overlaid pending question from live hook POST, got %+v", overlaid)
	}
}
