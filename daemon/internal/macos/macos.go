package macos

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/shared/protocol"
)

// FindCLIPath locates a CLI binary even in non-interactive shells (launchd/SSH) where ~/.local/bin or nvm aren't in PATH.
func FindCLIPath(bin string) (string, bool) {
	if p, err := exec.LookPath(bin); err == nil {
		return p, true
	}
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", bin),
		filepath.Join("/opt/homebrew/bin", bin),
		filepath.Join("/usr/local/bin", bin),
	}
	if matches, err := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin", bin)); err == nil {
		candidates = append(candidates, matches...)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, true
		}
	}
	return "", false
}

// HasDesktopApp checks whether a macOS .app bundle is installed in /Applications or ~/Applications.
func HasDesktopApp(appName string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	bundle := appName
	if !strings.HasSuffix(bundle, ".app") {
		bundle += ".app"
	}
	home, _ := os.UserHomeDir()
	for _, dir := range []string{"/Applications", filepath.Join(home, "Applications")} {
		if _, err := os.Stat(filepath.Join(dir, bundle)); err == nil {
			return true
		}
	}
	return false
}

// DetectCapabilities inspects the local machine for useful scheduling tags (both CLI tools and Desktop Apps).
func DetectCapabilities(extra []string) []string {
	caps := []string{runtime.GOOS, runtime.GOARCH}
	if runtime.GOOS == "darwin" {
		caps = append(caps, "macos", "computer-use")
	}
	cliChecks := map[string]string{
		"agy":        "antigravity-cli",
		"claude":     "claude-cli",
		"codex":      "codex-cli",
		"muse":       "muse-cli",
		"omp":        "omp-cli",
		"xcodebuild": "xcode",
		"adb":        "android-adb",
		"docker":     "docker",
		"go":         "go",
		"python3":    "python",
		"node":       "node",
	}
	for bin, tag := range cliChecks {
		if _, ok := FindCLIPath(bin); ok {
			caps = append(caps, tag)
		}
	}
	appChecks := map[string]string{
		"Antigravity": "antigravity-app",
		"Codex":       "codex-app",
		"Claude":      "claude-app",
		"Muse":        "muse-app",
	}
	for app, tag := range appChecks {
		if HasDesktopApp(app) {
			caps = append(caps, tag)
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(caps)+len(extra))
	for _, c := range append(caps, extra...) {
		c = strings.TrimSpace(c)
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// ActivateAndSendDesktopPrompt opens a macOS AI desktop client (Antigravity / Codex / Claude),
// focuses its input area, pastes the prompt (Unicode/Chinese safe), and presses Return.
func ActivateAndSendDesktopPrompt(appName, prompt string) error {
	return ActivateAndSendDesktopPromptWithImages(appName, prompt, nil)
}

// copyImageFileToPasteboard writes a local image file to the macOS general pasteboard as an NSImage
// so Cmd+V pastes it directly as a native image attachment inside Antigravity.app / Claude / Codex.
func copyImageFileToPasteboard(imgPath string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("pasteboard image requires macOS")
	}
	script := `
ObjC.import('AppKit');
ObjC.import('Foundation');
var path = $.NSProcessInfo.processInfo.environment.objectForKey('VISOR_IMG_PATH');
var img = $.NSImage.alloc.initWithContentsOfFile(path);
if (!img) { throw new Error('failed to load image'); }
var pb = $.NSPasteboard.generalPasteboard;
pb.clearContents;
var ok = pb.writeObjects($.NSArray.arrayWithObject(img));
if (!ok) { throw new Error('failed to write pasteboard'); }
'ok';
`
	cmd := exec.Command("osascript", "-l", "JavaScript", "-e", script)
	cmd.Env = append(os.Environ(), "VISOR_IMG_PATH="+imgPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("copy image to pasteboard: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ActivateAndSendDesktopPromptWithImages opens a macOS AI desktop client, focuses its chat input,
// optionally pastes local image files via NSPasteboard + Cmd+V, pastes the text prompt, and submits.
func ActivateAndSendDesktopPromptWithImages(appName, prompt string, imagePaths []string) error {
	return ActivateAndSendDesktopPromptWithProject(appName, "", "", prompt, imagePaths)
}

// ActivateAndSendDesktopPromptWithProject activates a macOS AI desktop client (e.g. Antigravity.app),
// switches directly into the requested project (via Antigravity's official Cmd+Shift+K Projects palette)
// or resumes a specific Desktop conversation (via official Cmd+K Conversations palette), attaches any
// images via NSPasteboard, pastes the prompt, and submits with Enter.
func ActivateAndSendDesktopPromptWithProject(appName, projectName, conversationTitle, prompt string, imagePaths []string) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("desktop automation requires macOS")
	}
	if strings.TrimSpace(appName) == "" {
		appName = "Antigravity"
	}

	alreadyRunning := exec.Command("pgrep", "-ix", appName).Run() == nil

	// 1. Open and bring app to foreground
	if err := exec.Command("open", "-a", appName).Run(); err != nil {
		return fmt.Errorf("failed to open desktop app %q: %w", appName, err)
	}
	if alreadyRunning {
		time.Sleep(450 * time.Millisecond)
	} else {
		time.Sleep(2200 * time.Millisecond)
	}

	activateScript := fmt.Sprintf(`tell application "%s" to activate`, strings.ReplaceAll(appName, `"`, `\"`))
	_ = exec.Command("osascript", "-e", activateScript).Run()
	time.Sleep(550 * time.Millisecond)

	isAntigravity := strings.EqualFold(strings.TrimSpace(appName), "antigravity")
	targetProject := strings.TrimSpace(projectName)
	targetConv := strings.TrimSpace(conversationTitle)

	// 2. Focus target project / conversation or fallback chat input
	if isAntigravity && (targetConv != "" || targetProject != "") {
		// Dismiss any lingering modal/palette before opening the official switcher
		_ = pressHotkeyMacOS([]string{"esc"})
		time.Sleep(180 * time.Millisecond)

		if targetConv != "" {
			// Official Antigravity Conversations switcher (Cmd+K)
			if err := pressHotkeyMacOS([]string{"cmd", "k"}); err != nil {
				return fmt.Errorf("open Antigravity conversations palette (Cmd+K): %w", err)
			}
			time.Sleep(450 * time.Millisecond)
			_ = pressHotkeyMacOS([]string{"cmd", "a"})
			time.Sleep(100 * time.Millisecond)
			if err := typeTextMacOS(targetConv); err != nil {
				return fmt.Errorf("type Antigravity conversation title: %w", err)
			}
			time.Sleep(500 * time.Millisecond)
			if err := pressHotkeyMacOS([]string{"enter"}); err != nil {
				return fmt.Errorf("select Antigravity conversation: %w", err)
			}
			time.Sleep(850 * time.Millisecond)
		} else {
			// Official Antigravity Projects switcher (Cmd+Shift+K):
			// Selecting a project opens a brand-new Desktop conversation inside that exact project with composer focused.
			if err := pressHotkeyMacOS([]string{"cmd", "shift", "k"}); err != nil {
				return fmt.Errorf("open Antigravity projects palette (Cmd+Shift+K): %w", err)
			}
			time.Sleep(500 * time.Millisecond)
			_ = pressHotkeyMacOS([]string{"cmd", "a"})
			time.Sleep(100 * time.Millisecond)
			if err := typeTextMacOS(targetProject); err != nil {
				return fmt.Errorf("type Antigravity project name %q: %w", targetProject, err)
			}
			time.Sleep(520 * time.Millisecond)
			if err := pressHotkeyMacOS([]string{"enter"}); err != nil {
				return fmt.Errorf("select Antigravity project %q: %w", targetProject, err)
			}
			time.Sleep(950 * time.Millisecond)
		}
	} else {
		focusScript := fmt.Sprintf(`
tell application "System Events"
	tell process "%s"
		set frontmost to true
		try
			set focused of first text area of front window to true
		on error
			try
				set focused of first text field of front window to true
			end try
		end try
	end tell
end tell
`, strings.ReplaceAll(appName, `"`, `\"`))
		_ = exec.Command("osascript", "-e", focusScript).Run()

		switch strings.ToLower(appName) {
		case "antigravity":
			_ = pressHotkeyMacOS([]string{"cmd", "l"})
		case "claude", "codex":
			w, h := GetScreenSize()
			_ = jxaMouseEvent("click", float64(w)*0.50, float64(h)*0.86, 0, 0)
		}
		time.Sleep(350 * time.Millisecond)
	}

	// 3. Paste each attached image into the app's composer via macOS NSPasteboard + Cmd+V
	for _, imgPath := range imagePaths {
		if strings.TrimSpace(imgPath) == "" {
			continue
		}
		if err := copyImageFileToPasteboard(imgPath); err == nil {
			_ = pressHotkeyMacOS([]string{"cmd", "v"})
			time.Sleep(450 * time.Millisecond)
		}
	}

	// 4. Paste prompt via pbcopy + Cmd+V so Chinese & multiline text never drop characters
	if err := typeTextMacOS(prompt); err != nil {
		return fmt.Errorf("paste prompt into %s failed: %w", appName, err)
	}
	time.Sleep(300 * time.Millisecond)

	// 5. Press Enter to submit
	return pressHotkeyMacOS([]string{"enter"})
}

var (
	displaysCacheMu sync.Mutex
	displaysCache   []protocol.DisplayInfo
	displaysCacheAt time.Time
)

// ListDisplays enumerates all active macOS monitors with Quartz top-left coordinates (cached 10s for fast streaming).
func ListDisplays() []protocol.DisplayInfo {
	if runtime.GOOS != "darwin" {
		return []protocol.DisplayInfo{{Index: 1, Name: "Primary", X: 0, Y: 0, Width: 1440, Height: 900}}
	}
	displaysCacheMu.Lock()
	if len(displaysCache) > 0 && time.Since(displaysCacheAt) < 10*time.Second {
		cp := make([]protocol.DisplayInfo, len(displaysCache))
		copy(cp, displaysCache)
		displaysCacheMu.Unlock()
		return cp
	}
	displaysCacheMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	// Prefer native visor-capture --list-displays so display order & CGDisplayBounds match video capture 100%!
	if helper := findNativeInputHelper(); helper != "" {
		if out, err := exec.CommandContext(ctx, helper, "--list-displays").Output(); err == nil {
			var list []protocol.DisplayInfo
			if json.Unmarshal(bytes.TrimSpace(out), &list) == nil && len(list) > 0 {
				displaysCacheMu.Lock()
				displaysCache = list
				displaysCacheAt = time.Now()
				displaysCacheMu.Unlock()
				return list
			}
		}
	}
	script := `
ObjC.import('AppKit');
var screens = $.NSScreen.screens;
var n = screens.count;
var out = [];
var mainH = n > 0 ? screens.objectAtIndex(0).frame.size.height : 900;
for (var i = 0; i < n; i++) {
  var sc = screens.objectAtIndex(i);
  var f = sc.frame;
  var name = sc.localizedName ? ObjC.unwrap(sc.localizedName) : ('Display ' + (i + 1));
  var cgY = mainH - (f.origin.y + f.size.height);
  out.push({index: i + 1, name: name, x: f.origin.x, y: cgY, width: f.size.width, height: f.size.height});
}
JSON.stringify(out);
`
	out, err := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", script).Output()
	if err == nil {
		var list []protocol.DisplayInfo
		if json.Unmarshal(bytes.TrimSpace(out), &list) == nil && len(list) > 0 {
			displaysCacheMu.Lock()
			displaysCache = list
			displaysCacheAt = time.Now()
			displaysCacheMu.Unlock()
			return list
		}
	}
	return []protocol.DisplayInfo{{Index: 1, Name: "Display 1", X: 0, Y: 0, Width: 1440, Height: 900}}
}

func getDisplayByIndex(idx int) protocol.DisplayInfo {
	if idx <= 0 {
		idx = 1
	}
	// Fast path: avoid slice copy on 60-120Hz mouse move/drag when display cache is warm.
	if runtime.GOOS == "darwin" {
		displaysCacheMu.Lock()
		if len(displaysCache) > 0 && time.Since(displaysCacheAt) < 10*time.Second {
			for _, d := range displaysCache {
				if d.Index == idx {
					displaysCacheMu.Unlock()
					return d
				}
			}
			first := displaysCache[0]
			displaysCacheMu.Unlock()
			return first
		}
		displaysCacheMu.Unlock()
	}
	displays := ListDisplays()
	for _, d := range displays {
		if d.Index == idx {
			return d
		}
	}
	return displays[0]
}

// GetScreenSize returns the primary display logical width and height on macOS.
func GetScreenSize() (int, int) {
	d := getDisplayByIndex(1)
	return int(d.Width), int(d.Height)
}

// CaptureScreenJPEG captures the primary display (display 1).
func CaptureScreenJPEG(quality, maxWidth int) (string, int, int, error) {
	b64, w, h, _, err := CaptureDisplayJPEG(1, quality, maxWidth)
	return b64, w, h, err
}

// CaptureDisplayJPEG captures a specific 1-based macOS display to a resized JPEG and returns base64, dimensions, and display list.
func CaptureDisplayJPEG(displayIndex, quality, maxWidth int) (string, int, int, []protocol.DisplayInfo, error) {
	if runtime.GOOS != "darwin" {
		return "", 0, 0, nil, fmt.Errorf("screen capture is implemented for macOS (current: %s)", runtime.GOOS)
	}
	displays := ListDisplays()
	if displayIndex <= 0 || displayIndex > len(displays) {
		displayIndex = 1
	}
	target := displays[displayIndex-1]
	if quality <= 0 || quality > 100 {
		quality = 65
	}
	if maxWidth <= 0 {
		maxWidth = 1280
	}

	tmpDir := os.TempDir()
	rawFile := filepath.Join(tmpDir, fmt.Sprintf("visor_cap_%d_%d.jpg", displayIndex, time.Now().UnixNano()))
	defer os.Remove(rawFile)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// -x silent, -C capture cursor, -D <1-based display index>, -t jpg JPEG format
	cmd := exec.CommandContext(ctx, "screencapture", "-x", "-C", "-D", strconv.Itoa(displayIndex), "-t", "jpg", rawFile)
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", 0, 0, displays, fmt.Errorf("screencapture failed (check macOS Screen Recording permission): %v: %s", err, strings.TrimSpace(string(out)))
	}

	// Resize with sips to keep mobile bandwidth lean
	sipsCmd := exec.CommandContext(ctx, "sips",
		"--resampleWidth", strconv.Itoa(maxWidth),
		"--setProperty", "formatOptions", strconv.Itoa(quality),
		rawFile, "--out", rawFile,
	)
	_ = sipsCmd.Run()

	data, err := os.ReadFile(rawFile)
	if err != nil {
		return "", 0, 0, displays, err
	}
	return base64.StdEncoding.EncodeToString(data), int(target.Width), int(target.Height), displays, nil
}

var lastScrollDiagUnixMs atomic.Int64

// clampNormToDisplayPoint converts normalized [0..1] remote coordinates to bounded logical macOS display points.
func clampNormToDisplayPoint(disp protocol.DisplayInfo, xNorm, yNorm float64) (float64, float64) {
	if xNorm < 0 {
		xNorm = 0
	} else if xNorm > 1 {
		xNorm = 1
	}
	if yNorm < 0 {
		yNorm = 0
	} else if yNorm > 1 {
		yNorm = 1
	}
	px := disp.X + xNorm*disp.Width
	py := disp.Y + yNorm*disp.Height
	if disp.Width > 0 {
		maxX := disp.X + disp.Width - 1
		if px > maxX {
			px = maxX
		}
		if px < disp.X {
			px = disp.X
		}
	}
	if disp.Height > 0 {
		maxY := disp.Y + disp.Height - 1
		if py > maxY {
			py = maxY
		}
		if py < disp.Y {
			py = disp.Y
		}
	}
	return px, py
}

var globalInputQueue = NewInputQueue(128, executeGUIActionNow)

// EnqueueGUIAction queues a remote GUI action onto the single ordered coalescing worker
// without blocking the caller (UDP/WS read loop).
func EnqueueGUIAction(act protocol.ComputerUseAction, onError func(error)) {
	globalInputQueue.EnqueueAsync(act, onError)
}

// ExecuteGUIAction performs a Computer Use / Remote Control input action on the requested macOS display,
// serialized through the shared ordered input queue so sync and async actions never execute out-of-order.
func ExecuteGUIAction(act protocol.ComputerUseAction) error {
	return globalInputQueue.ExecuteSync(act)
}

func executeGUIActionNow(act protocol.ComputerUseAction) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("GUI input is implemented for macOS (current: %s)", runtime.GOOS)
	}
	t0 := time.Now()
	disp := getDisplayByIndex(act.Display)
	px, py := clampNormToDisplayPoint(disp, act.XNorm, act.YNorm)

	err := executeGUIActionInner(act, disp, px, py)

	// Record sanitized breadcrumb for end-to-end diagnostics (never logs raw typed text)
	shouldLog := act.Action != "move" && act.Action != "mouse_drag"
	if shouldLog && act.Action == "scroll" && err == nil {
		nowMs := time.Now().UnixMilli()
		prev := lastScrollDiagUnixMs.Load()
		if nowMs-prev < 350 || !lastScrollDiagUnixMs.CompareAndSwap(prev, nowMs) {
			shouldLog = false
		}
	}
	if shouldLog {
		fields := map[string]any{
			"disp":      disp.Index,
			"disp_name": disp.Name,
			"ms":        time.Since(t0).Milliseconds(),
		}
		if act.Action == "click" || act.Action == "double_click" || act.Action == "right_click" || act.Action == "mouse_down" || act.Action == "mouse_up" || act.Action == "drag" || act.Action == "scroll" || act.Action == "clear_input" || act.Action == "replace_input" || act.Action == "replace_input_enter" || act.Action == "click_and_type" || act.Action == "click_and_type_enter" {
			fields["x_norm"] = act.XNorm
			fields["y_norm"] = act.YNorm
			fields["px"] = int(px)
			fields["py"] = int(py)
		}
		if act.Action == "drag" {
			fields["end_x_norm"] = act.EndXNorm
			fields["end_y_norm"] = act.EndYNorm
		}
		if act.Action == "scroll" {
			fields["dy"] = act.DeltaY
			if act.DeltaX != 0 {
				fields["dx"] = act.DeltaX
			}
		}
		if act.Action == "type" || act.Action == "type_enter" || act.Action == "replace_input" || act.Action == "replace_input_enter" || act.Action == "click_and_type" || act.Action == "click_and_type_enter" {
			fields["text_len"] = len([]rune(act.Text))
		}
		if len(act.Keys) > 0 {
			fields["keys"] = strings.Join(act.Keys, "+")
		}
		if act.AppName != "" {
			fields["app"] = act.AppName
		}
		if act.URL != "" {
			if u, uErr := url.Parse(strings.TrimSpace(act.URL)); uErr == nil && u.Host != "" {
				fields["url_host"] = u.Host
			}
		}
		if err != nil {
			fields["err"] = err.Error()
		}
		diag.Record("gui", act.Action, fields)
	}
	return err
}

// ValidateOpenURL ensures open_url only launches safe http/https URLs (never local files or flags).
func ValidateOpenURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("url is required")
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("invalid url")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || strings.TrimSpace(u.Host) == "" {
		return "", fmt.Errorf("only http/https URLs with host are allowed (got %q)", trimmed)
	}
	return u.String(), nil
}

func executeGUIActionInner(act protocol.ComputerUseAction, disp protocol.DisplayInfo, px, py float64) error {
	dxPt := act.DXNorm * disp.Width
	dyPt := act.DYNorm * disp.Height
	switch strings.ToLower(strings.TrimSpace(act.Action)) {
	case "wait":
		ms := act.WaitMs
		if ms <= 0 {
			ms = 500
		}
		if ms < 50 {
			ms = 50
		}
		if ms > 10000 {
			ms = 10000
		}
		time.Sleep(time.Duration(ms) * time.Millisecond)
		return nil

	case "open_app":
		if strings.TrimSpace(act.AppName) == "" {
			return fmt.Errorf("app_name is required")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "/usr/bin/open", "-a", strings.TrimSpace(act.AppName)).Run()

	case "open_url":
		target := act.URL
		if strings.TrimSpace(target) == "" {
			target = act.Text
		}
		safeURL, err := ValidateOpenURL(target)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "/usr/bin/open", safeURL).Run()

	case "click":
		return nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false)
	case "double_click":
		return nativeMouseEvent("double_click", disp.Index, px, py, 0, 0, 0, 0, false)
	case "triple_click":
		if err := nativeMouseEvent("double_click", disp.Index, px, py, 0, 0, 0, 0, false); err != nil {
			return err
		}
		time.Sleep(45 * time.Millisecond)
		return nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false)
	case "middle_click":
		return nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false)
	case "right_click":
		return nativeMouseEvent("right_click", disp.Index, px, py, 0, 0, 0, 0, false)
	case "move":
		return nativeMouseEvent("move", disp.Index, px, py, dxPt, dyPt, 0, 0, true)
	case "mouse_down":
		return nativeMouseEvent("mouse_down", disp.Index, px, py, 0, 0, 0, 0, false)
	case "mouse_drag":
		return nativeMouseEvent("mouse_drag", disp.Index, px, py, dxPt, dyPt, 0, 0, true)
	case "mouse_up":
		return nativeMouseEvent("mouse_up", disp.Index, px, py, dxPt, dyPt, 0, 0, false)
	case "drag":
		endX, endY := clampNormToDisplayPoint(disp, act.EndXNorm, act.EndYNorm)
		if err := nativeMouseEvent("mouse_down", disp.Index, px, py, 0, 0, 0, 0, false); err != nil {
			return err
		}
		const steps = 6
		prevX, prevY := px, py
		for i := 1; i <= steps; i++ {
			t := float64(i) / float64(steps)
			curX := px + (endX-px)*t
			curY := py + (endY-py)*t
			time.Sleep(18 * time.Millisecond)
			if err := nativeMouseEvent("mouse_drag", disp.Index, curX, curY, curX-prevX, curY-prevY, 0, 0, false); err != nil {
				_ = nativeMouseEvent("mouse_up", disp.Index, curX, curY, 0, 0, 0, 0, false)
				return err
			}
			prevX, prevY = curX, curY
		}
		time.Sleep(18 * time.Millisecond)
		return nativeMouseEvent("mouse_up", disp.Index, endX, endY, 0, 0, 0, 0, false)
	case "scroll":
		dy := act.DeltaY
		dx := act.DeltaX
		if dy == 0 && dx == 0 {
			dy = -5
		}
		return nativeMouseEvent("scroll", disp.Index, px, py, 0, 0, dy, dx, true)

	case "type":
		return typeTextMacOS(act.Text)

	case "type_enter":
		if err := typeTextMacOS(act.Text); err != nil {
			return err
		}
		time.Sleep(120 * time.Millisecond)
		return pressHotkeyMacOS([]string{"enter"})

	case "clear_input":
		if act.XNorm > 0 || act.YNorm > 0 {
			if err := nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false); err != nil {
				return err
			}
			time.Sleep(140 * time.Millisecond)
			// Second click ensures focus enters inner textarea even if window was previously inactive
			_ = nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false)
			time.Sleep(100 * time.Millisecond)
		}
		if err := pressHotkeyMacOS([]string{"cmd", "a"}); err != nil {
			return err
		}
		time.Sleep(80 * time.Millisecond)
		return pressHotkeyMacOS([]string{"backspace"})

	case "replace_input", "replace_input_enter":
		if act.XNorm > 0 || act.YNorm > 0 {
			if err := nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false); err != nil {
				return err
			}
			time.Sleep(140 * time.Millisecond)
			_ = nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false)
			time.Sleep(100 * time.Millisecond)
		}
		_ = pressHotkeyMacOS([]string{"cmd", "a"})
		time.Sleep(70 * time.Millisecond)
		_ = pressHotkeyMacOS([]string{"backspace"})
		time.Sleep(80 * time.Millisecond)
		if err := typeTextMacOS(act.Text); err != nil {
			return err
		}
		if strings.EqualFold(act.Action, "replace_input_enter") {
			time.Sleep(120 * time.Millisecond)
			return pressHotkeyMacOS([]string{"enter"})
		}
		return nil

	case "click_and_type", "click_and_type_enter":
		if act.XNorm > 0 || act.YNorm > 0 {
			if err := nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false); err != nil {
				return err
			}
			time.Sleep(140 * time.Millisecond)
			_ = nativeMouseEvent("click", disp.Index, px, py, 0, 0, 0, 0, false)
			time.Sleep(90 * time.Millisecond)
		}
		if err := typeTextMacOS(act.Text); err != nil {
			return err
		}
		if strings.EqualFold(act.Action, "click_and_type_enter") {
			time.Sleep(120 * time.Millisecond)
			return pressHotkeyMacOS([]string{"enter"})
		}
		return nil

	case "hotkey", "press_key":
		if len(act.Keys) == 1 && (act.Keys[0] == "skydive_mini" || act.Keys[0] == "skydive_openai") {
			helper := findNativeInputHelper()
			if helper == "" {
				return fmt.Errorf("native input unavailable")
			}
			return inputDaemon.send(helper, map[string]any{"action": "skydive", "keys": act.Keys, "text": act.Text})
		}
		keys := act.Keys
		if len(keys) == 0 && strings.TrimSpace(act.Text) != "" {
			for _, part := range strings.Split(act.Text, "+") {
				if p := strings.TrimSpace(part); p != "" {
					keys = append(keys, p)
				}
			}
		}
		return pressHotkeyMacOS(keys)

	case "mission_control":
		return triggerMissionControlMacOS("")

	case "show_desktop":
		return triggerMissionControlMacOS("1")

	case "app_windows":
		return triggerMissionControlMacOS("2")

	case "wake_screen":
		return exec.Command("caffeinate", "-u", "-t", "2").Run()

	case "lock_screen":
		return pressHotkeyMacOS([]string{"ctrl", "cmd", "q"})

	case "screenshot":
		// Handled by caller
		return nil

	default:
		return fmt.Errorf("unsupported GUI action: %s", act.Action)
	}
}

func missionControlOpenArgs(appPath, arg string) []string {
	args := []string{"-n", "-a", appPath}
	if strings.TrimSpace(arg) != "" {
		args = append(args, "--args", strings.TrimSpace(arg))
	}
	return args
}

// triggerMissionControlMacOS launches Mission Control via LaunchServices (`open -n -a`) instead of
// directly exec'ing the Mach-O binary, because on Apple Silicon macOS (14/15+) Mission Control is an
// arm64e-only Apple platform binary that the kernel immediately SIGKILLs (-9) if exec'd directly by
// an arm64 third-party process. Waiting with CombinedOutput also avoids zombie processes and surfaces errors.
func triggerMissionControlMacOS(arg string) error {
	appPath := "/System/Applications/Mission Control.app"
	if _, err := os.Stat(appPath); err != nil {
		appPath = "Mission Control"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/open", missionControlOpenArgs(appPath, arg)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("mission control (arg=%q) failed: %v: %s", arg, err, strings.TrimSpace(string(out)))
	}
	return nil
}

var (
	helperPathMu     sync.Mutex
	cachedHelperPath string
)

func findNativeInputHelper() string {
	helperPathMu.Lock()
	if cachedHelperPath != "" {
		p := cachedHelperPath
		helperPathMu.Unlock()
		return p
	}
	helperPathMu.Unlock()

	resolved := ""
	if exe, err := os.Executable(); err == nil {
		cand := filepath.Join(filepath.Dir(exe), "visor-capture")
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			resolved = cand
		}
	}
	if resolved == "" {
		for _, cand := range []string{"/Applications/Visor.app/Contents/MacOS/visor-capture", "./bin/visor-capture"} {
			if st, err := os.Stat(cand); err == nil && !st.IsDir() {
				resolved = cand
				break
			}
		}
	}
	if resolved != "" {
		helperPathMu.Lock()
		cachedHelperPath = resolved
		helperPathMu.Unlock()
	}
	return resolved
}

func invalidateNativeInputHelperCache() {
	helperPathMu.Lock()
	cachedHelperPath = ""
	helperPathMu.Unlock()
}

type nativeInputDaemon struct {
	mu            sync.Mutex
	cmd           *exec.Cmd
	stdin         io.WriteCloser
	reader        *bufio.Reader
	supportsNoAck bool
	verifiedReady bool
}

var inputDaemon = &nativeInputDaemon{}

func (d *nativeInputDaemon) resetLocked() {
	if d.stdin != nil {
		_ = d.stdin.Close()
		d.stdin = nil
	}
	if d.cmd != nil && d.cmd.Process != nil {
		_ = d.cmd.Process.Kill()
		_ = d.cmd.Wait()
	}
	d.cmd = nil
	d.reader = nil
	d.supportsNoAck = false
	d.verifiedReady = false
}

func (d *nativeInputDaemon) ensureStartedLocked(helper string) error {
	if d.cmd != nil && d.stdin != nil && d.reader != nil {
		return nil
	}
	cmd := exec.Command(helper, "--input-daemon")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		invalidateNativeInputHelperCache()
		return err
	}
	d.cmd = cmd
	d.stdin = stdin
	d.reader = bufio.NewReaderSize(stdout, 4096)
	d.supportsNoAck = false
	d.verifiedReady = false

	// Negotiate V2 pipelined fire-and-forget no_ack capability safely with visor-capture.
	if _, err := d.stdin.Write([]byte("{\"action\":\"hello\"}\n")); err == nil {
		if line, rErr := d.reader.ReadString('\n'); rErr == nil {
			reply := strings.TrimSpace(line)
			switch reply {
			case "OK:V2:AX":
				d.supportsNoAck = true
				d.verifiedReady = true
			case "OK:V2", "OK:V2:NOAX":
				d.supportsNoAck = true
			}
		}
	}
	return nil
}

func (d *nativeInputDaemon) send(helper string, payload map[string]any) error {
	return d.sendWithMode(helper, payload, false)
}

var (
	textFocusMu sync.RWMutex
	textFocusCb func(focused bool)
)

// SetTextFocusHandler registers a callback invoked after discrete clicks report whether a Mac text field is focused.
func SetTextFocusHandler(fn func(focused bool)) {
	textFocusMu.Lock()
	textFocusCb = fn
	textFocusMu.Unlock()
}

func notifyTextFocusChange(focused bool) {
	textFocusMu.RLock()
	cb := textFocusCb
	textFocusMu.RUnlock()
	if cb != nil {
		go cb(focused)
	}
}

func (d *nativeInputDaemon) sendWithMode(helper string, payload map[string]any, allowNoAck bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 && payload["action"] == "skydive" {
			break
		}
		if err := d.ensureStartedLocked(helper); err != nil {
			return err
		}
		useNoAck := allowNoAck && d.supportsNoAck && d.verifiedReady
		if useNoAck {
			payload["no_ack"] = true
		} else {
			delete(payload, "no_ack")
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw = append(raw, '\n')

		if _, err := d.stdin.Write(raw); err != nil {
			d.resetLocked()
			continue
		}
		if useNoAck {
			return nil
		}
		line, err := d.reader.ReadString('\n')
		if err != nil {
			d.resetLocked()
			continue
		}
		line = strings.TrimSpace(line)
		if line == "OK" || line == "OK:TEXT" || line == "OK:NONE" {
			d.verifiedReady = true
			if line == "OK:TEXT" {
				notifyTextFocusChange(true)
			} else if line == "OK:NONE" {
				notifyTextFocusChange(false)
			}
			return nil
		}
		if strings.HasPrefix(line, "ERR:") {
			return fmt.Errorf("%s", strings.TrimPrefix(line, "ERR:"))
		}
		d.verifiedReady = true
		return nil
	}
	return fmt.Errorf("native input daemon unavailable")
}

func (d *nativeInputDaemon) queryLine(helper string, payload map[string]any) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	for attempt := 0; attempt < 2; attempt++ {
		if err := d.ensureStartedLocked(helper); err != nil {
			return "", err
		}
		delete(payload, "no_ack")
		raw, err := json.Marshal(payload)
		if err != nil {
			return "", err
		}
		raw = append(raw, '\n')
		if _, err := d.stdin.Write(raw); err != nil {
			d.resetLocked()
			continue
		}
		line, err := d.reader.ReadString('\n')
		if err != nil {
			d.resetLocked()
			continue
		}
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "ERR:") {
			return "", fmt.Errorf("%s", strings.TrimPrefix(line, "ERR:"))
		}
		return line, nil
	}
	return "", fmt.Errorf("native input daemon unavailable")
}

// GetCursorPosition returns the current global macOS Quartz cursor coordinates in logical points.
// Returns ok=false gracefully on non-macOS hosts or when the native input helper does not support cursor queries.
func GetCursorPosition() (float64, float64, bool) {
	if runtime.GOOS != "darwin" {
		return 0, 0, false
	}
	helper := findNativeInputHelper()
	if helper == "" {
		return 0, 0, false
	}
	line, err := inputDaemon.queryLine(helper, map[string]any{"action": "cursor_pos"})
	if err != nil || !strings.HasPrefix(line, "POS:") {
		return 0, 0, false
	}
	parts := strings.Split(strings.TrimPrefix(line, "POS:"), ",")
	if len(parts) != 2 {
		return 0, 0, false
	}
	x, errX := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	y, errY := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if errX != nil || errY != nil {
		return 0, 0, false
	}
	return x, y, true
}

func jxaMouseEvent(kind string, x, y float64, deltaY, deltaX int) error {
	return nativeMouseEvent(kind, 0, x, y, 0, 0, deltaY, deltaX, false)
}

func nativeMouseEvent(kind string, display int, x, y, dxPt, dyPt float64, deltaY, deltaX int, allowNoAck bool) error {
	if helper := findNativeInputHelper(); helper != "" {
		payload := map[string]any{
			"action": kind,
			"x":      x,
			"y":      y,
		}
		if display > 0 {
			payload["display"] = display
		}
		if dxPt != 0 || dyPt != 0 {
			payload["dx_pt"] = dxPt
			payload["dy_pt"] = dyPt
		}
		if kind == "scroll" {
			payload["dy"] = deltaY
			payload["dx"] = deltaX
		}
		if err := inputDaemon.sendWithMode(helper, payload, allowNoAck); err != nil {
			return fmt.Errorf("native mouse %s failed: %w", kind, err)
		}
		return nil
	}
	var script string
	switch kind {
	case "move":
		script = fmt.Sprintf(`
ObjC.import('CoreGraphics');
var pt = $.CGPointMake(%.2f, %.2f);
var ev = $.CGEventCreateMouseEvent(null, $.kCGEventMouseMoved, pt, $.kCGMouseButtonLeft);
$.CGEventPost($.kCGHIDEventTap, ev);
`, x, y)
	case "click":
		script = fmt.Sprintf(`
ObjC.import('CoreGraphics');
var pt = $.CGPointMake(%.2f, %.2f);
var down = $.CGEventCreateMouseEvent(null, $.kCGEventLeftMouseDown, pt, $.kCGMouseButtonLeft);
var up = $.CGEventCreateMouseEvent(null, $.kCGEventLeftMouseUp, pt, $.kCGMouseButtonLeft);
$.CGEventPost($.kCGHIDEventTap, down);
$.CGEventPost($.kCGHIDEventTap, up);
`, x, y)
	case "double_click":
		script = fmt.Sprintf(`
ObjC.import('CoreGraphics');
var pt = $.CGPointMake(%.2f, %.2f);
for (var i = 1; i <= 2; i++) {
  var down = $.CGEventCreateMouseEvent(null, $.kCGEventLeftMouseDown, pt, $.kCGMouseButtonLeft);
  $.CGEventSetIntegerValueField(down, $.kCGMouseEventClickState, i);
  var up = $.CGEventCreateMouseEvent(null, $.kCGEventLeftMouseUp, pt, $.kCGMouseButtonLeft);
  $.CGEventSetIntegerValueField(up, $.kCGMouseEventClickState, i);
  $.CGEventPost($.kCGHIDEventTap, down);
  $.CGEventPost($.kCGHIDEventTap, up);
}
`, x, y)
	case "right_click":
		script = fmt.Sprintf(`
ObjC.import('CoreGraphics');
var pt = $.CGPointMake(%.2f, %.2f);
var down = $.CGEventCreateMouseEvent(null, $.kCGEventRightMouseDown, pt, $.kCGMouseButtonRight);
var up = $.CGEventCreateMouseEvent(null, $.kCGEventRightMouseUp, pt, $.kCGMouseButtonRight);
$.CGEventPost($.kCGHIDEventTap, down);
$.CGEventPost($.kCGHIDEventTap, up);
`, x, y)
	case "scroll":
		script = fmt.Sprintf(`
ObjC.import('CoreGraphics');
var pt = $.CGPointMake(%.2f, %.2f);
var move = $.CGEventCreateMouseEvent(null, $.kCGEventMouseMoved, pt, $.kCGMouseButtonLeft);
$.CGEventPost($.kCGHIDEventTap, move);
var ev = $.CGEventCreateScrollWheelEvent(null, $.kCGScrollEventUnitLine, 2, %d, %d);
$.CGEventPost($.kCGHIDEventTap, ev);
`, x, y, deltaY, deltaX)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("mouse event failed (check macOS Accessibility permission): %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// typeTextMacOS uses pbcopy (with explicit UTF-8 locale so GUI-launched apps never fall back to MacRoman) + Cmd+V
// so both ASCII and Chinese/Unicode text paste reliably.
func typeTextMacOS(text string) error {
	if text == "" {
		return nil
	}
	pb := exec.Command("/usr/bin/pbcopy")
	pb.Env = append(
		os.Environ(),
		"LANG=en_US.UTF-8",
		"LC_ALL=en_US.UTF-8",
		"LC_CTYPE=UTF-8",
		"__CF_USER_TEXT_ENCODING=0x1F5:0x8000100:0x8000100",
	)
	pb.Stdin = strings.NewReader(text)
	if err := pb.Run(); err != nil {
		return err
	}
	return pressHotkeyMacOS([]string{"cmd", "v"})
}

func pressHotkeyMacOS(keys []string) error {
	if len(keys) == 0 {
		return fmt.Errorf("keys required")
	}
	if helper := findNativeInputHelper(); helper != "" {
		if err := inputDaemon.send(helper, map[string]any{
			"action": "hotkey",
			"keys":   keys,
		}); err != nil {
			return fmt.Errorf("native hotkey failed: %w", err)
		}
		return nil
	}
	var mods []string
	var mainKey string
	for _, k := range keys {
		kl := strings.ToLower(strings.TrimSpace(k))
		switch kl {
		case "cmd", "command", "meta":
			mods = append(mods, "command down")
		case "ctrl", "control":
			mods = append(mods, "control down")
		case "alt", "opt", "option":
			mods = append(mods, "option down")
		case "shift":
			mods = append(mods, "shift down")
		default:
			mainKey = kl
		}
	}

	specialKeyCodes := map[string]int{
		"enter":     36,
		"return":    36,
		"tab":       48,
		"space":     49,
		"backspace": 51,
		"delete":    51,
		"esc":       53,
		"escape":    53,
		"home":      115,
		"pageup":    116,
		"end":       119,
		"pagedown":  121,
		"left":      123,
		"right":     124,
		"down":      125,
		"up":        126,
		"f1":        122,
		"f2":        120,
		"f3":        99,
		"f4":        118,
		"f5":        96,
		"f6":        97,
		"f7":        98,
		"f8":        100,
		"f9":        101,
		"f10":       109,
		"f11":       103,
		"f12":       111,
	}

	modClause := ""
	if len(mods) > 0 {
		modClause = " using {" + strings.Join(mods, ", ") + "}"
	}

	var action string
	if code, ok := specialKeyCodes[mainKey]; ok {
		action = fmt.Sprintf(`key code %d%s`, code, modClause)
	} else if len(mainKey) > 0 {
		escaped := strings.ReplaceAll(mainKey, `"`, `\"`)
		action = fmt.Sprintf(`keystroke "%s"%s`, escaped, modClause)
	} else {
		return fmt.Errorf("no primary key specified")
	}

	script := fmt.Sprintf(`tell application "System Events" to %s`, action)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "osascript", "-e", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("hotkey failed (check macOS Accessibility permission): %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// CollectBasicMetrics reads approximate CPU load on macOS/Unix without heavy overhead.
func CollectBasicMetrics() (float64, float64) {
	if runtime.GOOS != "darwin" {
		return 0, 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ps", "-A", "-o", "%cpu,%mem").Output()
	if err != nil {
		return 0, 0
	}
	var cpuSum, memSum float64
	lines := bytes.Split(out, []byte("\n"))
	for i, line := range lines {
		if i == 0 {
			continue
		}
		fields := strings.Fields(string(line))
		if len(fields) >= 2 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				cpuSum += v
			}
			if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
				memSum += v
			}
		}
	}
	cores := float64(runtime.NumCPU())
	if cores > 0 {
		cpuSum = cpuSum / cores
	}
	if cpuSum > 100 {
		cpuSum = 100
	}
	if memSum > 100 {
		memSum = 100
	}
	return cpuSum, memSum
}
