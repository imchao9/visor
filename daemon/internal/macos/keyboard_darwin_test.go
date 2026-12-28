package macos

import (
	"bufio"
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/shared/protocol"
)

// Exercise the very same key map and event constructor shipped in visor-capture.
// The harness never posts to the user's desktop or changes its power state.
func TestNativeMacKeyboard(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "keyboard-test")
	if output, err := exec.Command("xcrun", "swiftc", "-parse-as-library",
		"../../../mac-client/capture/MacKeyboard.swift", "testdata/KeyboardTests.swift", "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("swiftc: %v: %s", err, output)
	}
	for _, name := range []string{"ASCII", "Modifiers", "Wake", "SecureText"} {
		t.Run(name, func(t *testing.T) {
			if output, err := exec.Command(bin, name).CombinedOutput(); err != nil {
				t.Fatalf("%v: %.500s", err, output)
			}
		})
	}
}

type keyboardSink struct{ bytes.Buffer }

func (*keyboardSink) Close() error { return nil }

func TestKeyboardRouteAndFailure(t *testing.T) {
	oldDaemon := inputDaemon
	helperPathMu.Lock()
	oldPath := cachedHelperPath
	cachedHelperPath = "/unused/keyboard-test"
	helperPathMu.Unlock()
	t.Cleanup(func() {
		inputDaemon = oldDaemon
		helperPathMu.Lock()
		cachedHelperPath = oldPath
		helperPathMu.Unlock()
	})
	sink := &keyboardSink{}
	inputDaemon = &nativeInputDaemon{
		cmd: &exec.Cmd{}, stdin: sink,
		reader: bufio.NewReader(strings.NewReader("OK\nOK\nOK\nOK\nOK\nOK\nERR:denied\nERR:denied\n")),
	}
	for _, test := range []struct {
		action, text, want string
	}{
		{"wake_screen", "", "{\"action\":\"wake_screen\"}\n"},
		{"press_key", "+", "{\"action\":\"press_key\",\"keys\":[\"+\"]}\n"},
		{"press_key", " ", "{\"action\":\"press_key\",\"keys\":[\" \"]}\n"},
		{"type_enter", " A! ", "{\"action\":\"remote_text\",\"text\":\" A! \"}\n{\"action\":\"hotkey\",\"keys\":[\"enter\"]}\n"},
	} {
		sink.Reset()
		if err := executeGUIActionInner(protocol.ComputerUseAction{Action: test.action, Text: test.text}, protocol.DisplayInfo{}, 0, 0); err != nil || sink.String() != test.want {
			t.Fatalf("unexpected native route for %s: %v", test.action, err)
		}
	}
	act := protocol.ComputerUseAction{Action: "press_key", Keys: []string{"shift", "1"}}
	before := len(diag.Snapshot())
	if err := executeGUIActionNow(act); err != nil || len(diag.Snapshot()) != before {
		t.Fatal("successful key strokes must not create a diagnostic breadcrumb")
	}
	if err := executeGUIActionNow(act); err == nil {
		t.Fatal("expected native input denial")
	}
	events := diag.Snapshot()
	if len(events) != before+1 || events[before].Msg != "press_key" || events[before].Fields["err"] == nil {
		t.Fatal("expected a single failure breadcrumb")
	}
	for _, field := range []string{"keys", "key_count", "text", "text_len"} {
		if _, ok := events[before].Fields[field]; ok {
			t.Fatalf("press_key logged %s", field)
		}
	}
	for _, reason := range []string{"denied", "interrupted"} {
		sink.Reset()
		err := executeGUIActionInner(protocol.ComputerUseAction{Action: "type_enter", Text: "a"}, protocol.DisplayInfo{}, 0, 0)
		if err == nil || !strings.Contains(err.Error(), reason) || strings.Count(sink.String(), "\n") != 1 || strings.Contains(sink.String(), "hotkey") {
			t.Fatalf("must not replay or press Return on %s", reason)
		}
	}
}
