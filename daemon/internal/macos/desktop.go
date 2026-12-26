package macos

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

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

// CaptureScreenJPEG captures the primary display (display 1).
func CaptureScreenJPEG(quality, maxWidth int) (string, int, int, error) {
	b64, w, h, _, err := CaptureDisplayJPEG(1, quality, maxWidth)
	return b64, w, h, err
}

// clampNormToDisplayPoint converts normalized [0..1] remote coordinates to bounded display points.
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

// ExecuteGUIAction performs a Computer Use / Remote Control input action on the requested display,
// serialized through the shared ordered input queue so sync and async actions never execute out-of-order.
func ExecuteGUIAction(act protocol.ComputerUseAction) error {
	return globalInputQueue.ExecuteSync(act)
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

func missionControlOpenArgs(appPath, arg string) []string {
	args := []string{"-n", "-a", appPath}
	if strings.TrimSpace(arg) != "" {
		args = append(args, "--args", strings.TrimSpace(arg))
	}
	return args
}

var (
	textFocusMu sync.RWMutex
	textFocusCb func(focused bool)
)

// SetTextFocusHandler registers a callback invoked after discrete clicks report whether a text field is focused.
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

type ClipboardSnapshot struct {
	Empty    bool   `json:"empty,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Text     string `json:"text,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	ImageB64 string `json:"image_b64,omitempty"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	SHA256   string `json:"sha256,omitempty"`
}

type Handoff struct {
	Files      []string
	URL, Title string
}
