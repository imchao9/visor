package macos

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func OpenHandoffURL(ctx context.Context, raw string) error {
	if !protocol.ValidWebURL(raw) {
		return errors.New("invalid web link")
	}
	return exec.CommandContext(ctx, "/usr/bin/open", raw).Run()
}

type Handoff struct {
	Files      []string
	URL, Title string
}

// Only query the active application. Never interpolate filenames or URLs into scripts.
func FrontHandoff(ctx context.Context) Handoff {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-l", "JavaScript", "-e", `
 ObjC.import("AppKit")
 function run(){
 const id=ObjC.unwrap($.NSWorkspace.sharedWorkspace.frontmostApplication.bundleIdentifier)
 if(id==="com.apple.finder"){
 const files=Application(id).selection().map(x=>ObjC.unwrap($.NSURL.URLWithString(x.url()).path))
 return JSON.stringify({files:files})
 }
 if(id==="com.apple.Safari" || ["com.google.Chrome","company.thebrowser.Browser","com.microsoft.edgemac","com.brave.Browser"].includes(id)){
 const w=Application(id).windows[0]
 const tab=id==="com.apple.Safari"?w.currentTab():w.activeTab()
 return JSON.stringify({url:tab.url(),title:id==="com.apple.Safari"?tab.name():tab.title()})
 }
 return "{}"
 }`).Output()
	var out Handoff
	if err != nil || json.Unmarshal(raw, &out) != nil {
		return Handoff{}
	}
	files := out.Files[:0]
	for _, p := range out.Files {
		if st, e := os.Lstat(p); e == nil && st.Mode().IsRegular() {
			files = append(files, p)
		}
	}
	out.Files = files
	if !protocol.ValidWebURL(out.URL) {
		out.URL = ""
	}
	return out
}

func screenshotName(name string) bool {
	return !strings.HasPrefix(name, ".") && (strings.HasPrefix(name, "Screen Shot") || strings.HasPrefix(name, "Screenshot") || strings.HasPrefix(name, "截屏"))
}

func screenshot(ctx context.Context, path string, st os.FileInfo, seen map[string]time.Time) (ClipboardSnapshot, bool) {
	var empty ClipboardSnapshot
	if !screenshotName(st.Name()) {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		raw, e := exec.CommandContext(ctx, "/usr/bin/mdls", "-raw", "-name", "kMDItemIsScreenCapture", path).Output()
		if e != nil || strings.TrimSpace(string(raw)) != "1" {
			return empty, false
		}
	}
	f, e := os.Open(path)
	if e != nil {
		return empty, false
	}
	defer f.Close()
	actual, e := f.Stat()
	if e != nil || !os.SameFile(st, actual) {
		return empty, false
	}
	b, e := io.ReadAll(io.LimitReader(f, protocol.MaxClipboardImageBytes+1))
	if e != nil || int64(len(b)) != st.Size() || len(b) > protocol.MaxClipboardImageBytes {
		return empty, false
	}
	mime := http.DetectContentType(b)
	switch mime {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
	default:
		return empty, false
	}
	hash := protocol.ClipboardSHA256(b)
	if _, ok := seen[hash]; ok {
		return empty, false
	}
	seen[hash] = time.Now()
	return ClipboardSnapshot{Kind: "image", MimeType: mime, ImageB64: base64.StdEncoding.EncodeToString(b), SHA256: hash}, true
}

func WatchScreenshots(ctx context.Context, push func(ClipboardSnapshot)) {
	raw, _ := exec.CommandContext(ctx, "/usr/bin/defaults", "read", "com.apple.screencapture", "location").Output()
	dir := strings.TrimSpace(string(raw))
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(dir, "~/") {
		dir = filepath.Join(home, dir[2:])
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(home, "Desktop")
	}
	start := time.Now()
	var changed time.Time
	pending := map[string]os.FileInfo{}
	seen := map[string]time.Time{}
	tick := time.NewTicker(220 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			for h, t := range seen {
				if now.Sub(t) > 12*time.Second {
					delete(seen, h)
				}
			}
			st, e := os.Stat(dir)
			if e != nil {
				continue
			}
			if !changed.Equal(st.ModTime()) {
				entries, err := os.ReadDir(dir)
				if err != nil {
					continue
				}
				changed = st.ModTime()
				for _, entry := range entries {
					if strings.HasPrefix(entry.Name(), ".") || !entry.Type().IsRegular() {
						continue
					}
					info, e := entry.Info()
					if e != nil || info.ModTime().Before(start) || now.Sub(info.ModTime()) > 8*time.Second || info.Size() > protocol.MaxClipboardImageBytes {
						continue
					}
					path := filepath.Join(dir, entry.Name())
					if _, ok := pending[path]; !ok {
						pending[path] = nil
					}
				}
			}
			for path, last := range pending {
				info, e := os.Lstat(path)
				if e != nil || !info.Mode().IsRegular() || info.Size() > protocol.MaxClipboardImageBytes || now.Sub(info.ModTime()) > 8*time.Second {
					delete(pending, path)
					continue
				}
				if last == nil || info.Size() == 0 || last.Size() != info.Size() || !last.ModTime().Equal(info.ModTime()) {
					pending[path] = info
					continue
				}
				delete(pending, path)
				if snap, ok := screenshot(ctx, path, info, seen); ok {
					push(snap)
				}
			}
		}
	}
}
