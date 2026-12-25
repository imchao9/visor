package executor

import (
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

// ScreenshotController enforces the effective tiered screenshot policy for a single run.
type ScreenshotController struct {
	mu                 sync.Mutex
	executorType       string
	rule               protocol.ScreenshotPolicyRule
	explicitScreenshot bool
	capturedCount      int
	lastCaptureAt      time.Time
	lastStepCaptured   int
}

func NewScreenshotController(executorType string, rule *protocol.ScreenshotPolicyRule) *ScreenshotController {
	canon := protocol.CanonicalExecutorType(executorType)
	var eff protocol.ScreenshotPolicyRule
	if rule != nil {
		eff = protocol.NormalizeScreenshotRule(canon, *rule)
	} else {
		eff = protocol.DefaultScreenshotPolicy().ResolveRule(canon)
	}
	return &ScreenshotController{
		executorType:     canon,
		rule:             eff,
		lastStepCaptured: -1,
	}
}

func (c *ScreenshotController) ExecutorType() string {
	return c.executorType
}

func (c *ScreenshotController) Rule() protocol.ScreenshotPolicyRule {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rule
}

func (c *ScreenshotController) Quality() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rule.Quality
}

func (c *ScreenshotController) MaxWidth() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rule.MaxWidth
}

func (c *ScreenshotController) CapturedCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.capturedCount
}

func (c *ScreenshotController) effectiveMaxCountLocked() int {
	if c.rule.MaxCount > 0 {
		return c.rule.MaxCount
	}
	if c.rule.Enabled || c.rule.CaptureOnFinal || c.rule.CaptureOnError {
		return 1
	}
	return 0
}

// nonFinalLimitLocked reserves 1 slot for the end-state/error screenshot when MaxCount > 1.
func (c *ScreenshotController) nonFinalLimitLocked() int {
	maxCnt := c.effectiveMaxCountLocked()
	if maxCnt <= 0 {
		return 0
	}
	if (c.rule.CaptureOnFinal || c.rule.CaptureOnError) && maxCnt > 1 {
		return maxCnt - 1
	}
	return maxCnt
}

func (c *ScreenshotController) CanCaptureSubmitted(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.rule.Enabled {
		return false
	}
	if c.rule.Mode != protocol.ScreenshotModeKeySteps && c.rule.Mode != protocol.ScreenshotModeEveryStep {
		return false
	}
	return c.capturedCount < c.nonFinalLimitLocked()
}

func (c *ScreenshotController) CanCaptureStep(step int, isKeyEvent bool, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.rule.Enabled {
		return false
	}
	if c.capturedCount >= c.nonFinalLimitLocked() {
		return false
	}
	switch c.rule.Mode {
	case protocol.ScreenshotModeEveryStep:
		interval := c.rule.StepInterval
		if interval <= 1 {
			if c.rule.MinIntervalSec > 0 && !c.lastCaptureAt.IsZero() && now.Sub(c.lastCaptureAt) < time.Duration(c.rule.MinIntervalSec)*time.Second {
				return false
			}
			return true
		}
		if step == 1 || isKeyEvent || c.lastStepCaptured < 0 || (step-c.lastStepCaptured) >= interval {
			if c.rule.MinIntervalSec > 0 && !c.lastCaptureAt.IsZero() && now.Sub(c.lastCaptureAt) < time.Duration(c.rule.MinIntervalSec)*time.Second {
				return false
			}
			return true
		}
		return false

	case protocol.ScreenshotModeKeySteps:
		if c.rule.MinIntervalSec > 0 && !c.lastCaptureAt.IsZero() && now.Sub(c.lastCaptureAt) < time.Duration(c.rule.MinIntervalSec)*time.Second {
			return false
		}
		interval := c.rule.StepInterval
		if interval <= 0 {
			interval = 3
		}
		if isKeyEvent || c.lastStepCaptured < 0 || step <= 1 || (step-c.lastStepCaptured) >= interval {
			return true
		}
		return false

	default:
		return false
	}
}

func (c *ScreenshotController) SetExplicitScreenshot(allow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.explicitScreenshot = allow
}

func (c *ScreenshotController) ExplicitScreenshot() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.explicitScreenshot
}

func (c *ScreenshotController) CanCaptureFinal() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.explicitScreenshot {
		maxCnt := c.effectiveMaxCountLocked()
		if maxCnt < 1 {
			maxCnt = 1
		}
		return c.capturedCount < maxCnt
	}
	if !c.rule.CaptureOnFinal {
		return false
	}
	return c.capturedCount < c.effectiveMaxCountLocked()
}

func (c *ScreenshotController) CanCaptureError() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.rule.CaptureOnError {
		return false
	}
	return c.capturedCount < c.effectiveMaxCountLocked()
}

func (c *ScreenshotController) CanCaptureApproval() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Always permit safety approval confirmation screenshots unless policy explicitly disables all screenshots
	return c.rule.Mode != protocol.ScreenshotModeDisabled
}

func (c *ScreenshotController) RecordCapture(step int, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.capturedCount++
	c.lastCaptureAt = now
	if step >= 0 {
		c.lastStepCaptured = step
	}
}

func (c *ScreenshotController) ShouldEmitTerminalSnapshot(failed bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.rule.TerminalTextSnapshot {
		return false
	}
	if c.capturedCount >= c.effectiveMaxCountLocked() {
		return false
	}
	if failed {
		return c.rule.CaptureOnError
	}
	return c.rule.CaptureOnFinal
}

func (c *ScreenshotController) BuildImageArtifact(name, b64, stage string, step int, now time.Time) protocol.RunArtifactPayload {
	ts := now.Unix()
	return protocol.RunArtifactPayload{
		Name:       name,
		MimeType:   "image/jpeg",
		DataB64:    b64,
		Kind:       protocol.ArtifactKindScreenshot,
		Stage:      stage,
		Step:       step,
		CapturedAt: ts,
		ExpiresAt:  protocol.ComputeArtifactExpiry(ts, c.Rule().RetentionHours),
	}
}

func (c *ScreenshotController) BuildTerminalSnapshotArtifact(stage, title, workDir, status string, exitCode int, summary, tailLog string, now time.Time) protocol.RunArtifactPayload {
	ts := now.Unix()
	name := "terminal_final_snapshot.txt"
	if stage == "error" {
		name = "terminal_error_snapshot.txt"
	}
	cleanTail := strings.TrimSpace(tailLog)
	if len(cleanTail) > 6000 {
		cleanTail = "...(truncated)...\n" + cleanTail[len(cleanTail)-6000:]
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Visor Terminal Snapshot (%s)\n", strings.ToUpper(c.executorType))
	fmt.Fprintf(&b, "Time: %s\n", now.Format(time.RFC3339))
	if strings.TrimSpace(title) != "" {
		fmt.Fprintf(&b, "Task: %s\n", strings.TrimSpace(title))
	}
	if strings.TrimSpace(workDir) != "" {
		fmt.Fprintf(&b, "WorkingDir: %s\n", strings.TrimSpace(workDir))
	}
	fmt.Fprintf(&b, "Status: %s (exit=%d)\n", status, exitCode)
	if strings.TrimSpace(summary) != "" {
		fmt.Fprintf(&b, "\n## Summary\n%s\n", strings.TrimSpace(summary))
	}
	if cleanTail != "" {
		fmt.Fprintf(&b, "\n## Terminal Output (Tail)\n%s\n", cleanTail)
	}
	return protocol.RunArtifactPayload{
		Name:       name,
		MimeType:   "text/plain; charset=utf-8",
		DataB64:    base64.StdEncoding.EncodeToString([]byte(b.String())),
		Kind:       protocol.ArtifactKindTerminalSnapshot,
		Stage:      stage,
		CapturedAt: ts,
		ExpiresAt:  protocol.ComputeArtifactExpiry(ts, c.Rule().RetentionHours),
	}
}

func emitArtifact(cb Callbacks, art protocol.RunArtifactPayload) {
	if cb.OnArtifactMeta != nil {
		cb.OnArtifactMeta(art)
		return
	}
	if cb.OnArtifact != nil {
		cb.OnArtifact(art.Name, art.MimeType, art.DataB64)
	}
}
