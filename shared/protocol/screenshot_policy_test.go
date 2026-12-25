package protocol

import (
	"strings"
	"testing"
)

func TestDefaultScreenshotPolicyTiers(t *testing.T) {
	cfg := DefaultScreenshotPolicy()

	desk := cfg.ResolveRule(ExecutorDesktop)
	if desk.Enabled || desk.Mode != ScreenshotModeDisabled || desk.CaptureOnFinal || desk.CaptureOnError {
		t.Fatalf("expected desktop auto-screenshot OFF by default, got %+v", desk)
	}

	cu := cfg.ResolveRule(ExecutorComputerUse)
	if !cu.Enabled || cu.Mode != ScreenshotModeEveryStep || cu.StepInterval != 1 || cu.Quality < desk.Quality || cu.MaxWidth < desk.MaxWidth {
		t.Fatalf("unexpected computer_use rule (should prioritize cadence & clarity): %+v", cu)
	}

	cli := cfg.ResolveRule(ExecutorCLI)
	if cli.Enabled || cli.Mode != ScreenshotModeFinalOnly || cli.CaptureOnFinal || !cli.CaptureOnError || !cli.TerminalTextSnapshot || cli.MaxCount != 1 {
		t.Fatalf("unexpected cli rule: %+v", cli)
	}

	sh := cfg.ResolveRule(ExecutorShell)
	if sh.Enabled || sh.Mode != ScreenshotModeFinalOnly || !sh.CaptureOnError || !sh.TerminalTextSnapshot {
		t.Fatalf("unexpected shell rule: %+v", sh)
	}
}

func TestPromptRequestsScreenshot(t *testing.T) {
	if !PromptRequestsScreenshot("帮我看下当前页面并截图发我") {
		t.Fatalf("expected explicit screenshot request to match")
	}
	if !PromptRequestsScreenshot("please take a screenshot of the window") {
		t.Fatalf("expected English screenshot request to match")
	}
	if PromptRequestsScreenshot("修复桌面端任务完成后不要截图的问题") {
		t.Fatalf("expected negative screenshot instruction to stay false")
	}
	if PromptRequestsScreenshot("帮我跑一下单元测试并总结结果") {
		t.Fatalf("expected normal instruction not to trigger screenshot")
	}
}

func TestScreenshotPolicyOverrideAndClamp(t *testing.T) {
	base := DefaultScreenshotPolicy()
	enabled := true
	quality := 120 // should clamp to 95
	maxCount := 99 // should clamp to 60
	mode := ScreenshotModeEveryStep

	merged := MergeScreenshotPolicyOverrides(base, map[string]ScreenshotPolicyRuleOverride{
		ExecutorCLI: {
			Enabled:  &enabled,
			Mode:     &mode,
			Quality:  &quality,
			MaxCount: &maxCount,
		},
	})

	cli := merged.ResolveRule(ExecutorCLI)
	if !cli.Enabled || cli.Mode != ScreenshotModeEveryStep || cli.Quality != 95 || cli.MaxCount != 60 || cli.StepInterval != 1 {
		t.Fatalf("unexpected overridden cli rule: %+v", cli)
	}

	// Desktop should stay unaffected (disabled by default)
	desk := merged.ResolveRule(ExecutorDesktop)
	if desk.Enabled || desk.Mode != ScreenshotModeDisabled || desk.Quality != 70 {
		t.Fatalf("desktop rule unexpectedly modified: %+v", desk)
	}
}

func TestDescribeNoScreenshotReason(t *testing.T) {
	cliRule := DefaultScreenshotPolicy().ResolveRule(ExecutorCLI)
	msg := DescribeNoScreenshotReason(ExecutorCLI, &cliRule, StatusDone, 0)
	if !strings.Contains(msg, "命令行静默模式") {
		t.Fatalf("expected silent mode explanation, got %q", msg)
	}

	expMsg := DescribeNoScreenshotReason(ExecutorDesktop, nil, StatusDone, 2)
	if !strings.Contains(expMsg, "保留期") {
		t.Fatalf("expected retention expiry explanation, got %q", expMsg)
	}
}
