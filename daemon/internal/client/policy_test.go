package client

import (
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestDaemonEffectiveScreenshotRuleClientOverridePrecedence(t *testing.T) {
	q := 88
	maxCnt := 3
	capFinal := true
	en := true
	deskMode := protocol.ScreenshotModeKeySteps
	d, err := NewDaemon(Config{
		SandboxRoot: t.TempDir(),
		ScreenshotOverrides: map[string]protocol.ScreenshotPolicyRuleOverride{
			protocol.ExecutorDesktop: {
				Enabled:  &en,
				Mode:     &deskMode,
				Quality:  &q,
				MaxCount: &maxCnt,
			},
			protocol.ExecutorCLI: {
				CaptureOnFinal: &capFinal,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	serverRule := protocol.DefaultScreenshotPolicy().ResolveRule(protocol.ExecutorDesktop)
	effDesk := d.EffectiveScreenshotRule(protocol.ExecutorDesktop, &serverRule)
	if !effDesk.Enabled || effDesk.Quality != 88 || effDesk.MaxCount != 3 || effDesk.Mode != protocol.ScreenshotModeKeySteps {
		t.Fatalf("client override did not apply over server desktop rule: %+v", effDesk)
	}

	effCLI := d.EffectiveScreenshotRule(protocol.ExecutorCLI, nil)
	if !effCLI.CaptureOnFinal || effCLI.Enabled || !effCLI.TerminalTextSnapshot {
		t.Fatalf("client override did not apply over cli rule: %+v", effCLI)
	}

	// Unoverridden computer_use uses server rule directly
	cuServer := protocol.DefaultScreenshotPolicy().ResolveRule(protocol.ExecutorComputerUse)
	cuServer.Quality = 82
	effCU := d.EffectiveScreenshotRule(protocol.ExecutorComputerUse, &cuServer)
	if effCU.Quality != 82 || effCU.Mode != protocol.ScreenshotModeEveryStep {
		t.Fatalf("unexpected unoverridden computer_use rule: %+v", effCU)
	}
}

func TestDaemonEffectiveMemoryPackOverride(t *testing.T) {
	off := false
	capChars := 2048
	d, err := NewDaemon(Config{
		SandboxRoot: t.TempDir(),
		MemoryPackOverride: &protocol.MemoryPackOverride{
			Enabled:  &off,
			MaxChars: &capChars,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	serverCfg := protocol.DefaultDispatchPolicy().MemoryPack
	eff := d.EffectiveMemoryPackConfig(&serverCfg)
	if eff.Enabled {
		t.Fatalf("expected daemon local override to disable memory pack: %+v", eff)
	}
	if eff.MaxChars != 2048 {
		t.Fatalf("expected daemon local max_chars=2048, got %+v", eff)
	}
}
