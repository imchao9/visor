package protocol

import (
	"encoding/json"
	"testing"
)

func TestDispatchPolicyNormalizeAndOverrides(t *testing.T) {
	def := DefaultDispatchPolicy()
	if !def.MemoryPack.Enabled || def.MemoryPack.MaxChars != DefaultMemoryPackMaxChars {
		t.Fatalf("unexpected default memory pack: %+v", def.MemoryPack)
	}
	if !def.SessionReuse.Enabled || def.SessionReuse.Threshold != DefaultSessionReuseThreshold {
		t.Fatalf("unexpected default session reuse: %+v", def.SessionReuse)
	}

	// Explicit Enabled=false must be preserved while out-of-range bounds are clamped.
	custom := DispatchPolicyConfig{
		Version: 0,
		MemoryPack: MemoryPackConfig{
			Enabled:  false,
			MaxChars: 100, // below MinMemoryPackMaxChars
			MaxDepth: 99,  // above 32
		},
		SessionReuse: SessionReuseConfig{
			Enabled:       false,
			Threshold:     2.5,
			HalfLifeHours: 0.2,
			MaxAgeHours:   9999,
			TitleWeight:   3,
			RecencyWeight: 1,
		},
	}.Normalize()

	if custom.Version != 1 {
		t.Fatalf("expected version=1, got %d", custom.Version)
	}
	if custom.MemoryPack.Enabled {
		t.Fatalf("expected MemoryPack.Enabled=false to be preserved")
	}
	if custom.MemoryPack.MaxChars != MinMemoryPackMaxChars || custom.MemoryPack.MaxDepth != 32 {
		t.Fatalf("expected clamped memory pack bounds, got %+v", custom.MemoryPack)
	}
	if custom.SessionReuse.Enabled {
		t.Fatalf("expected SessionReuse.Enabled=false to be preserved")
	}
	if custom.SessionReuse.Threshold != MaxSessionReuseThreshold || custom.SessionReuse.HalfLifeHours != 1.0 || custom.SessionReuse.MaxAgeHours != 720 {
		t.Fatalf("expected clamped session reuse bounds, got %+v", custom.SessionReuse)
	}
	if custom.SessionReuse.TitleWeight != 0.75 || custom.SessionReuse.RecencyWeight != 0.25 {
		t.Fatalf("expected normalized weights 0.75/0.25, got %v/%v", custom.SessionReuse.TitleWeight, custom.SessionReuse.RecencyWeight)
	}

	off := false
	maxC := 4096
	overridden := ApplyMemoryPackOverride(def.MemoryPack, &MemoryPackOverride{
		Enabled:  &off,
		MaxChars: &maxC,
	})
	if overridden.Enabled || overridden.MaxChars != 4096 {
		t.Fatalf("override failed: %+v", overridden)
	}
}

func TestExtractMemoryPackReportFromLog(t *testing.T) {
	rep := MemoryPackReport{
		Enabled:      true,
		Injected:     true,
		Source:       "daemon",
		WorkingDir:   "/repo/proj",
		MatchedFiles: []string{"/repo/proj/AGENTS.md", "/repo/proj/CLAUDE.md"},
		TotalChars:   1420,
		MaxChars:     8000,
		Truncated:    false,
	}
	b, _ := json.Marshal(rep)
	logText := "[Visor] 使用指定项目目录: /repo/proj\n" +
		"[MemoryPack] 已注入 2 份项目规则文件\n" +
		MemoryPackLogJSONTag + string(b) + "\n" +
		"Step 1: 读取文件 — main.go\n"

	got := ExtractMemoryPackReportFromLog(logText)
	if got == nil {
		t.Fatalf("expected non-nil parsed report")
	}
	if !got.Injected || got.TotalChars != 1420 || len(got.MatchedFiles) != 2 {
		t.Fatalf("unexpected report: %+v", got)
	}

	// Ensure ParseRunProgress keeps human-readable [MemoryPack] step and ignores raw JSON blob
	prog := ParseRunProgress(logText)
	for _, st := range prog.Steps {
		if st.Detail == string(b) || len(st.Detail) > 100 {
			t.Fatalf("raw MemoryPackJSON should not pollute steps: %+v", st)
		}
	}
}
