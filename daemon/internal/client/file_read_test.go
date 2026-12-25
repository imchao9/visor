package client

import (
	"encoding/base64"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestReadNodeFileWithinRootsSecurity(t *testing.T) {
	tmp := t.TempDir()
	ws := filepath.Join(tmp, "proj")
	outside := filepath.Join(tmp, "outside")
	if err := os.MkdirAll(filepath.Join(ws, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "docs", "notes.md"), []byte("# Hello Visor"), 0o644); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(ws, "docs", "escape.md")); err != nil {
		t.Fatal(err)
	}

	// 1. Valid read inside allowed root
	resp := readNodeFileWithinRoots(protocol.NodeFileReadReqPayload{
		WorkspaceRoot: ws,
		RelPath:       "docs/notes.md",
	}, []string{ws})
	if resp.StatusCode != http.StatusOK || resp.Error != "" {
		t.Fatalf("expected 200, got %+v", resp)
	}
	raw, _ := base64.StdEncoding.DecodeString(resp.DataB64)
	if string(raw) != "# Hello Visor" {
		t.Fatalf("unexpected content: %q", string(raw))
	}

	// 2. Unauthorized workspace root rejected
	unauth := readNodeFileWithinRoots(protocol.NodeFileReadReqPayload{
		WorkspaceRoot: outside,
		RelPath:       "secret.txt",
	}, []string{ws})
	if unauth.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized workspace root, got %+v", unauth)
	}

	// 3. Symlink escape rejected
	esc := readNodeFileWithinRoots(protocol.NodeFileReadReqPayload{
		WorkspaceRoot: ws,
		RelPath:       "docs/escape.md",
	}, []string{ws})
	if esc.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for symlink escape, got %+v", esc)
	}

	// 4. Parent traversal rejected
	trav := readNodeFileWithinRoots(protocol.NodeFileReadReqPayload{
		WorkspaceRoot: ws,
		RelPath:       "../outside/secret.txt",
	}, []string{ws})
	if trav.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for .. traversal, got %+v", trav)
	}
}
