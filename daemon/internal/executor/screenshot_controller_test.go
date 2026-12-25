package executor

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestScreenshotControllerTiers(t *testing.T) {
	now := time.Unix(1700000000, 0)

	// 1. desktop default: auto-screenshot OFF unless explicit screenshot requested or user enables policy
	deskDefault := NewScreenshotController(protocol.ExecutorDesktop, nil)
	if deskDefault.CanCaptureSubmitted(now) || deskDefault.CanCaptureStep(3, true, now.Add(20*time.Second)) || deskDefault.CanCaptureFinal() || deskDefault.CanCaptureError() {
		t.Fatalf("desktop default should disable all auto-screenshots")
	}
	deskDefault.SetExplicitScreenshot(true)
	if deskDefault.CanCaptureSubmitted(now) || deskDefault.CanCaptureStep(3, true, now.Add(20*time.Second)) {
		t.Fatalf("explicit screenshot should not re-enable submitted/step screenshots")
	}
	if !deskDefault.CanCaptureFinal() {
		t.Fatalf("explicit screenshot should allow 1 final capture")
	}
	deskDefault.RecordCapture(1, now)
	if deskDefault.CanCaptureFinal() {
		t.Fatalf("explicit screenshot should cap at 1 final capture")
	}

	// 1b. desktop when user explicitly enables key_steps policy
	customDesktopRule := protocol.ScreenshotPolicyRule{
		Enabled:        true,
		Mode:           protocol.ScreenshotModeKeySteps,
		StepInterval:   3,
		MinIntervalSec: 12,
		CaptureOnFinal: true,
		CaptureOnError: true,
		Quality:        70,
		MaxWidth:       1280,
		MaxCount:       6,
		RetentionHours: 168,
	}
	desk := NewScreenshotController(protocol.ExecutorDesktop, &customDesktopRule)
	if !desk.CanCaptureSubmitted(now) {
		t.Fatalf("desktop should allow submitted capture when enabled")
	}
	desk.RecordCapture(0, now)
	// Too soon (< 12s min interval)
	if desk.CanCaptureStep(3, false, now.Add(5*time.Second)) {
		t.Fatalf("desktop should throttle within MinIntervalSec")
	}
	// After min interval and >= 3 steps
	if !desk.CanCaptureStep(3, false, now.Add(15*time.Second)) {
		t.Fatalf("desktop should capture at key step after interval")
	}
	desk.RecordCapture(3, now.Add(15*time.Second))
	// Exhaust non-final slots (MaxCount=6 -> 5 non-final, 1 reserved for final)
	for i := 0; i < 3; i++ {
		ts := now.Add(time.Duration(30+i*15) * time.Second)
		if !desk.CanCaptureStep(6+i*3, false, ts) {
			t.Fatalf("expected slot %d to be allowed", i)
		}
		desk.RecordCapture(6+i*3, ts)
	}
	if desk.CanCaptureStep(20, true, now.Add(120*time.Second)) {
		t.Fatalf("desktop should stop step captures to reserve final slot")
	}
	if !desk.CanCaptureFinal() {
		t.Fatalf("desktop final slot must remain available")
	}

	// 2. computer_use: every_step
	cu := NewScreenshotController(protocol.ExecutorComputerUse, nil)
	if cu.Quality() != 78 || cu.MaxWidth() != 1440 {
		t.Fatalf("expected computer_use high-clarity defaults (78/1440), got %d/%d", cu.Quality(), cu.MaxWidth())
	}
	for s := 1; s <= 10; s++ {
		if !cu.CanCaptureStep(s, false, now.Add(time.Duration(s)*time.Second)) {
			t.Fatalf("computer_use should capture every step %d", s)
		}
		cu.RecordCapture(s, now.Add(time.Duration(s)*time.Second))
	}

	// 3. cli / shell: silent progress, optional terminal snapshot on error only by default
	cli := NewScreenshotController(protocol.ExecutorCLI, nil)
	if cli.CanCaptureSubmitted(now) || cli.CanCaptureStep(1, true, now) {
		t.Fatalf("cli silent mode must not capture progress screenshots")
	}
	if cli.ShouldEmitTerminalSnapshot(false) {
		t.Fatalf("cli default should not emit snapshot on normal completion")
	}
	if !cli.ShouldEmitTerminalSnapshot(true) {
		t.Fatalf("cli default should emit terminal snapshot on error")
	}
	snap := cli.BuildTerminalSnapshotArtifact("error", "跑单测", "/repo", protocol.StatusFailed, 1, "test failed", "FAIL pkg/a", now)
	if snap.Kind != protocol.ArtifactKindTerminalSnapshot || snap.Stage != "error" || snap.ExpiresAt <= now.Unix() {
		t.Fatalf("unexpected terminal snapshot metadata: %+v", snap)
	}
	decoded, err := base64.StdEncoding.DecodeString(snap.DataB64)
	if err != nil || !strings.Contains(string(decoded), "FAIL pkg/a") {
		t.Fatalf("unexpected decoded snapshot: %q err=%v", string(decoded), err)
	}
}
