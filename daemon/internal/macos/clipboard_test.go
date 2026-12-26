//go:build darwin

package macos

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestClipboardSnapshotParsing(t *testing.T) {
	text := "你好\nclipboard"
	for _, test := range []struct {
		line string
		want clipboardHelperMessage
	}{
		{
			line: `{"event":"changed","kind":"text","text":"你好\nclipboard","sha256":"untrusted"}`,
			want: clipboardHelperMessage{Event: "changed", ClipboardSnapshot: ClipboardSnapshot{
				Kind: "text", Text: text, SHA256: protocol.ClipboardSHA256([]byte(text)),
			}},
		},
		{
			line: `{"req_id":"r1","ok":true,"kind":"image","image_b64":"aW1hZ2U=","mime_type":"image/png","width":2,"height":3,"sha256":"` + strings.Repeat("a", 64) + `"}`,
			want: clipboardHelperMessage{ReqID: "r1", OK: true, ClipboardSnapshot: ClipboardSnapshot{
				Kind: "image", ImageB64: "aW1hZ2U=", MimeType: "image/png", Width: 2, Height: 3, SHA256: strings.Repeat("a", 64),
			}},
		},
		{
			line: `{"req_id":"r2","ok":true,"empty":true}`,
			want: clipboardHelperMessage{ReqID: "r2", OK: true, ClipboardSnapshot: ClipboardSnapshot{Empty: true}},
		},
		{line: `{"req_id":"r3","ok":true}`, want: clipboardHelperMessage{ReqID: "r3", OK: true}},
		{line: `{"req_id":"r4","ok":false}`, want: clipboardHelperMessage{ReqID: "r4"}},
	} {
		got, err := parseClipboardMessage([]byte(test.line))
		if err != nil || got != test.want {
			t.Fatalf("parse %s: got %+v, err=%v", test.line, got, err)
		}
	}

	for _, line := range []string{
		`{`,
		`{"kind":"text","text":"no event"}`,
		`{"event":"changed","kind":"file"}`,
		`{"event":"changed","kind":"text","text":""}`,
		`{"event":"changed","kind":"image","image_b64":""}`,
	} {
		if _, err := parseClipboardMessage([]byte(line)); err == nil {
			t.Errorf("accepted invalid helper message %q", line)
		}
	}
}

func TestClipboardWriteSuppressionTTL(t *testing.T) {
	b := ClipboardBridge{written: make(map[string]time.Time)}
	now := time.Unix(1, 0)
	b.rememberWrite("first", now)
	b.rememberWrite("second", now.Add(time.Second))
	if !b.suppressed("first", now.Add(2*time.Second)) || !b.suppressed("second", now.Add(2*time.Second)) {
		t.Fatal("multiple recent writes must be suppressed")
	}
	if b.suppressed("local", now.Add(2*time.Second)) || b.suppressed("first", now.Add(clipboardWriteTTL)) {
		t.Fatal("new content and expired writes must pass")
	}
}

func TestClipboardBridgeSuppressesHelperEchoAndRestarts(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helper := filepath.Join(t.TempDir(), "visor-capture")
	shellExe := "'" + strings.ReplaceAll(exe, "'", "'\"'\"'") + "'"
	script := "#!/bin/sh\nexec " + shellExe + " -test.run '^TestClipboardHelperSubprocess$'\n"
	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISOR_CLIPBOARD_TEST_HELPER", "1")
	helperPathMu.Lock()
	old := cachedHelperPath
	cachedHelperPath = helper
	helperPathMu.Unlock()
	t.Cleanup(func() {
		helperPathMu.Lock()
		cachedHelperPath = old
		helperPathMu.Unlock()
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	events := make(chan ClipboardSnapshot, 3)
	bridge := NewClipboardBridge(ctx, func(snap ClipboardSnapshot) { events <- snap })
	t.Cleanup(func() {
		cancel()
		select {
		case <-bridge.Done():
		case <-time.After(2 * time.Second):
			t.Error("clipboard helper did not stop and reap its child")
		}
	})

	written := "synced from elsewhere"
	if err := bridge.WriteText(ctx, written, protocol.ClipboardSHA256([]byte(written))); err != nil {
		t.Fatal(err)
	}
	assertLocalChange := func(want string) {
		t.Helper()
		select {
		case event := <-events:
			if event.Kind != protocol.ClipboardKindText || event.Text != want {
				t.Fatalf("expected independent change, got %+v", event)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	assertLocalChange("local after text")

	imageSignature := []byte("\x89PNG\r\n\x1a\n")
	if err := bridge.WriteImage(ctx, "image/png", imageSignature, protocol.ClipboardSHA256(imageSignature)); err != nil {
		t.Fatal(err)
	}
	assertLocalChange("local after image")

	before, err := bridge.Read(ctx, false)
	if err != nil || before.Kind != "text" {
		t.Fatalf("initial helper read: %+v, %v", before, err)
	}
	oldSession, err := bridge.activeSession(ctx)
	if err != nil || oldSession == nil {
		t.Fatalf("missing helper session: %v", err)
	}
	if _, err := bridge.Read(ctx, true); err == nil {
		t.Fatal("expected in-flight request to fail when the helper exits")
	}
	for {
		session, err := bridge.activeSession(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if session != nil && session != oldSession {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	after, err := bridge.Read(ctx, false)
	if err != nil || after.Kind != "text" || after.Text == before.Text {
		t.Fatalf("restarted helper read: %+v, %v", after, err)
	}
}

func TestClipboardHelperSubprocess(t *testing.T) {
	if os.Getenv("VISOR_CLIPBOARD_TEST_HELPER") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var command clipboardCommand
		if json.Unmarshal(scanner.Bytes(), &command) != nil {
			os.Exit(2)
		}
		ok := clipboardHelperMessage{ReqID: command.ReqID, OK: true}
		switch command.Cmd {
		case "write_text":
			_ = out.Encode(map[string]any{"event": "changed", "kind": "text", "text": command.Text})
			_ = out.Encode(ok)
			_ = out.Encode(map[string]any{"event": "changed", "kind": "text", "text": "local after text"})
		case "write_image":
			_ = out.Encode(map[string]any{"event": "changed", "kind": "image", "image_b64": command.ImageB64,
				"mime_type": command.MimeType, "width": 1, "height": 1,
				"sha256": protocol.ClipboardSHA256([]byte("\x89PNG\r\n\x1a\n"))})
			_ = out.Encode(ok)
			_ = out.Encode(map[string]any{"event": "changed", "kind": "text", "text": "local after image"})
		case "read":
			if command.IncludeImage {
				os.Exit(2)
			}
			ok.Kind = "text"
			ok.Text = fmt.Sprint(os.Getpid())
			_ = out.Encode(ok)
		default:
			os.Exit(2)
		}
	}
	os.Exit(0)
}
