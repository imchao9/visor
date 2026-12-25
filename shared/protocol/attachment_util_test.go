package protocol

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveContainedFileSecurity(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "workspace")
	outside := filepath.Join(tmp, "secret")
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}

	goodFile := filepath.Join(root, "docs", "design.md")
	if err := os.WriteFile(goodFile, []byte("# Design"), 0o644); err != nil {
		t.Fatal(err)
	}
	secretFile := filepath.Join(outside, "passwd.txt")
	if err := os.WriteFile(secretFile, []byte("top-secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Valid file inside workspace
	resolved, info, err := ResolveContainedFile(root, "docs/design.md")
	if err != nil {
		t.Fatalf("expected valid file, got err=%v", err)
	}
	if info.Size() != 8 || !strings.HasSuffix(resolved, filepath.Join("docs", "design.md")) {
		t.Fatalf("unexpected resolved file: %s size=%d", resolved, info.Size())
	}

	// 2. Traversal with ".."
	if _, _, err := ResolveContainedFile(root, "../secret/passwd.txt"); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected ErrPathOutOfScope for traversal, got %v", err)
	}
	if _, _, err := ResolveContainedFile(root, "docs/../../secret/passwd.txt"); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected ErrPathOutOfScope for nested traversal, got %v", err)
	}

	// 3. Absolute path must be rejected
	if _, _, err := ResolveContainedFile(root, secretFile); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected ErrPathOutOfScope for absolute path, got %v", err)
	}
	if _, _, err := ResolveContainedFile(root, "/etc/passwd"); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected ErrPathOutOfScope for /etc/passwd, got %v", err)
	}

	// 4. Symlink pointing outside workspace must be rejected
	escapeLink := filepath.Join(root, "docs", "leak.md")
	if err := os.Symlink(secretFile, escapeLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, _, err := ResolveContainedFile(root, "docs/leak.md"); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected ErrPathOutOfScope for symlink escape, got %v", err)
	}

	// 5. Directory symlink pointing outside workspace must be rejected
	dirLink := filepath.Join(root, "link_dir")
	if err := os.Symlink(outside, dirLink); err != nil {
		t.Fatalf("dir symlink: %v", err)
	}
	if _, _, err := ResolveContainedFile(root, "link_dir/passwd.txt"); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected ErrPathOutOfScope for dir symlink escape, got %v", err)
	}

	// 6. Directory itself must be rejected as non-regular
	if _, _, err := ResolveContainedFile(root, "docs"); !errors.Is(err, ErrPathNotRegular) {
		t.Fatalf("expected ErrPathNotRegular for directory, got %v", err)
	}

	// 7. NUL byte injection must be rejected
	if _, _, err := ResolveContainedFile(root, "docs/design.md\x00.png"); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected ErrPathOutOfScope for NUL byte, got %v", err)
	}

	// 8. ResolveCandidateWithinRoots accepts file:// inside authorized root and rejects outside
	_, rel, _, _, err := ResolveCandidateWithinRoots("file://"+goodFile+"#L1-L5", []string{root})
	if err != nil || rel != "docs/design.md" {
		t.Fatalf("expected file:// inside root to succeed, got rel=%q err=%v", rel, err)
	}
	if _, _, _, _, err := ResolveCandidateWithinRoots("file://"+secretFile, []string{root}); !errors.Is(err, ErrPathOutOfScope) {
		t.Fatalf("expected outside file:// to be rejected, got %v", err)
	}
}

func TestDecodeUTF8Safe(t *testing.T) {
	// Invalid UTF-8 bytes replaced with U+FFFD
	raw := []byte{'h', 'i', ' ', 0xff, 0xfe, ' ', 'o', 'k'}
	got, consumed, replaced := DecodeUTF8Safe(raw, false)
	if !replaced || consumed != len(raw) || !strings.Contains(got, "\uFFFD") || !strings.HasPrefix(got, "hi ") || !strings.HasSuffix(got, " ok") {
		t.Fatalf("unexpected invalid utf8 decode: got=%q consumed=%d replaced=%v", got, consumed, replaced)
	}

	// Trailing incomplete 3-byte Chinese UTF-8 char trimmed when hasMore=true
	zh := []byte("你好世界") // 4 chars * 3 bytes = 12 bytes
	partial := zh[:7]    // "你好" (6 bytes) + 1st byte of '世'
	got2, consumed2, replaced2 := DecodeUTF8Safe(partial, true)
	if replaced2 || consumed2 != 6 || got2 != "你好" {
		t.Fatalf("expected clean rune boundary trim, got=%q consumed=%d replaced=%v", got2, consumed2, replaced2)
	}
}

func TestClassifyAttachment(t *testing.T) {
	cases := []struct {
		name     string
		mimeHint string
		wantKind string
		wantText bool
	}{
		{"README.md", "", PreviewKindMarkdown, true},
		{"handler.go", "", PreviewKindCode, true},
		{"MainActivity.kt", "", PreviewKindCode, true},
		{"app.swift", "", PreviewKindCode, true},
		{"index.ts", "", PreviewKindCode, true},
		{"deploy.yaml", "", PreviewKindCode, true},
		{"build.sh", "", PreviewKindCode, true},
		{"error.log", "", PreviewKindText, true},
		{"spec.pdf", "", PreviewKindPDF, false},
		{"screen.png", "", PreviewKindImage, false},
		{"archive.bin", "application/octet-stream", PreviewKindBinary, false},
	}
	for _, tc := range cases {
		cls := ClassifyAttachment(tc.name, tc.mimeHint, nil)
		if cls.PreviewKind != tc.wantKind || cls.IsText != tc.wantText {
			t.Errorf("%s: got kind=%q isText=%v, want kind=%q isText=%v", tc.name, cls.PreviewKind, cls.IsText, tc.wantKind, tc.wantText)
		}
	}
}
