package protocol

import (
	"encoding/json"
	"math"
	"strings"
)

// Memory pack prompt markers & defaults.
const (
	DefaultMemoryPackMaxChars = 8000
	MinMemoryPackMaxChars     = 512
	MaxMemoryPackMaxChars     = 64000
	DefaultMemoryPackMaxDepth = 10

	MemoryPackBeginMarker = "<<<VISOR_PROJECT_MEMORY_BEGIN>>>"
	MemoryPackEndMarker   = "<<<VISOR_PROJECT_MEMORY_END>>>"
	UserInstructionMarker = "<<<VISOR_USER_INSTRUCTION>>>"
	MemoryPackLogJSONTag  = "[MemoryPackJSON] "
	SessionReuseLogTag    = "[SessionReuse] "
)

// Session reuse scoring defaults & modes.
const (
	DefaultSessionReuseThreshold   = 0.55
	MinSessionReuseThreshold       = 0.10
	MaxSessionReuseThreshold       = 0.95
	DefaultSessionReuseHalfLifeHrs = 24.0
	DefaultSessionReuseMaxAgeHrs   = 168 // 7 days
	DefaultSessionReuseTitleWeight = 0.72
	DefaultSessionReuseTimeWeight  = 0.28
	MinSessionTextSimilarityFloor  = 0.25

	SessionModeReused        = "reused"
	SessionModeNew           = "new"
	SessionModeForcedNew     = "forced_new"
	SessionModeExplicit      = "explicit"
	SessionModeNotApplicable = "not_applicable"
)

// DefaultMemoryPackRuleCandidates defines the filename priority order at each directory level.
func DefaultMemoryPackRuleCandidates() []string {
	return []string{"AGENTS.md", "CLAUDE.md", ".cursor/rules", ".cursorrules"}
}

// MemoryPackConfig controls automatic AGENTS.md / CLAUDE.md / .cursor/rules injection at dispatch time.
type MemoryPackConfig struct {
	Enabled        bool     `json:"enabled"`
	MaxChars       int      `json:"max_chars"`
	MaxDepth       int      `json:"max_depth,omitempty"`
	RuleCandidates []string `json:"rule_candidates,omitempty"`
}

// MemoryPackOverride allows daemon-local CLI/config/env overrides on top of server policy.
type MemoryPackOverride struct {
	Enabled  *bool `json:"enabled,omitempty"`
	MaxChars *int  `json:"max_chars,omitempty"`
	MaxDepth *int  `json:"max_depth,omitempty"`
}

// MemoryPackFileMeta captures per-file injection statistics for observability.
type MemoryPackFileMeta struct {
	Path      string `json:"path"`
	Chars     int    `json:"chars"`
	Distance  int    `json:"distance,omitempty"`
	Priority  int    `json:"priority,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	Skipped   string `json:"skipped,omitempty"` // "" | "duplicate" | "budget_exceeded"
}

// MemoryPackReport summarizes one dispatch-time memory pack lookup & injection result.
type MemoryPackReport struct {
	Enabled      bool                 `json:"enabled"`
	Injected     bool                 `json:"injected"`
	Source       string               `json:"source,omitempty"` // daemon | mac_client | pre_injected
	WorkingDir   string               `json:"working_dir,omitempty"`
	MatchedFiles []string             `json:"matched_files,omitempty"`
	SkippedFiles []string             `json:"skipped_files,omitempty"`
	Files        []MemoryPackFileMeta `json:"files,omitempty"`
	TotalChars   int                  `json:"total_chars"`
	MaxChars     int                  `json:"max_chars"`
	Truncated    bool                 `json:"truncated"`
	Deduplicated bool                 `json:"deduplicated,omitempty"`
}

// SessionReuseConfig controls similarity matching & recency decay before creating a new session.
type SessionReuseConfig struct {
	Enabled       bool    `json:"enabled"`
	Threshold     float64 `json:"threshold"`
	HalfLifeHours float64 `json:"half_life_hours"`
	MaxAgeHours   int     `json:"max_age_hours"`
	TitleWeight   float64 `json:"title_weight"`
	RecencyWeight float64 `json:"recency_weight"`
}

// SessionReuseDecision records whether a task reused an existing session or started a new one.
type SessionReuseDecision struct {
	Mode               string  `json:"mode"` // reused | new | forced_new | explicit | not_applicable
	Reused             bool    `json:"reused"`
	ForcedNew          bool    `json:"forced_new,omitempty"`
	SessionID          string  `json:"session_id,omitempty"`
	SessionTitle       string  `json:"session_title,omitempty"`
	Agent              string  `json:"agent,omitempty"`
	ProjectID          string  `json:"project_id,omitempty"`
	Score              float64 `json:"score,omitempty"`
	SimilarityScore    float64 `json:"similarity_score,omitempty"`
	RecencyScore       float64 `json:"recency_score,omitempty"`
	Threshold          float64 `json:"threshold,omitempty"`
	BestCandidateID    string  `json:"best_candidate_id,omitempty"`
	BestCandidateTitle string  `json:"best_candidate_title,omitempty"`
	BestCandidateScore float64 `json:"best_candidate_score,omitempty"`
	Label              string  `json:"label"`
	Reason             string  `json:"reason,omitempty"`
}

// DispatchPolicyConfig is the unified server-managed policy for memory pack injection & session reuse.
type DispatchPolicyConfig struct {
	Version      int                `json:"version"`
	UpdatedAt    int64              `json:"updated_at,omitempty"`
	MemoryPack   MemoryPackConfig   `json:"memory_pack"`
	SessionReuse SessionReuseConfig `json:"session_reuse"`
}

// DefaultDispatchPolicy returns safe, out-of-the-box defaults for both P0 capabilities.
func DefaultDispatchPolicy() DispatchPolicyConfig {
	return DispatchPolicyConfig{
		Version: 1,
		MemoryPack: MemoryPackConfig{
			Enabled:        true,
			MaxChars:       DefaultMemoryPackMaxChars,
			MaxDepth:       DefaultMemoryPackMaxDepth,
			RuleCandidates: DefaultMemoryPackRuleCandidates(),
		},
		SessionReuse: SessionReuseConfig{
			Enabled:       true,
			Threshold:     DefaultSessionReuseThreshold,
			HalfLifeHours: DefaultSessionReuseHalfLifeHrs,
			MaxAgeHours:   DefaultSessionReuseMaxAgeHrs,
			TitleWeight:   DefaultSessionReuseTitleWeight,
			RecencyWeight: DefaultSessionReuseTimeWeight,
		},
	}
}

// NormalizeMemoryPackConfig clamps bounds and fills defaults while preserving explicit Enabled=false.
func NormalizeMemoryPackConfig(in MemoryPackConfig) MemoryPackConfig {
	out := in
	if out.MaxChars <= 0 {
		out.MaxChars = DefaultMemoryPackMaxChars
	}
	if out.MaxChars < MinMemoryPackMaxChars {
		out.MaxChars = MinMemoryPackMaxChars
	}
	if out.MaxChars > MaxMemoryPackMaxChars {
		out.MaxChars = MaxMemoryPackMaxChars
	}
	if out.MaxDepth <= 0 {
		out.MaxDepth = DefaultMemoryPackMaxDepth
	}
	if out.MaxDepth > 32 {
		out.MaxDepth = 32
	}
	cleaned := make([]string, 0, len(out.RuleCandidates))
	seen := map[string]bool{}
	for _, c := range out.RuleCandidates {
		t := strings.TrimSpace(c)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		cleaned = append(cleaned, t)
	}
	if len(cleaned) == 0 {
		cleaned = DefaultMemoryPackRuleCandidates()
	}
	out.RuleCandidates = cleaned
	return out
}

// ApplyMemoryPackOverride applies optional daemon-local overrides onto a base MemoryPackConfig.
func ApplyMemoryPackOverride(base MemoryPackConfig, ov *MemoryPackOverride) MemoryPackConfig {
	merged := base
	if ov != nil {
		if ov.Enabled != nil {
			merged.Enabled = *ov.Enabled
		}
		if ov.MaxChars != nil {
			merged.MaxChars = *ov.MaxChars
		}
		if ov.MaxDepth != nil {
			merged.MaxDepth = *ov.MaxDepth
		}
	}
	return NormalizeMemoryPackConfig(merged)
}

// NormalizeSessionReuseConfig clamps thresholds, decay parameters, and weights into valid ranges.
func NormalizeSessionReuseConfig(in SessionReuseConfig) SessionReuseConfig {
	out := in
	if math.IsNaN(out.Threshold) || math.IsInf(out.Threshold, 0) || out.Threshold <= 0 {
		out.Threshold = DefaultSessionReuseThreshold
	}
	if out.Threshold < MinSessionReuseThreshold {
		out.Threshold = MinSessionReuseThreshold
	}
	if out.Threshold > MaxSessionReuseThreshold {
		out.Threshold = MaxSessionReuseThreshold
	}
	if math.IsNaN(out.HalfLifeHours) || math.IsInf(out.HalfLifeHours, 0) || out.HalfLifeHours <= 0 {
		out.HalfLifeHours = DefaultSessionReuseHalfLifeHrs
	}
	if out.HalfLifeHours < 1.0 {
		out.HalfLifeHours = 1.0
	}
	if out.HalfLifeHours > 720.0 {
		out.HalfLifeHours = 720.0
	}
	if out.MaxAgeHours <= 0 {
		out.MaxAgeHours = DefaultSessionReuseMaxAgeHrs
	}
	if out.MaxAgeHours < 1 {
		out.MaxAgeHours = 1
	}
	if out.MaxAgeHours > 720 {
		out.MaxAgeHours = 720
	}
	if math.IsNaN(out.TitleWeight) || math.IsInf(out.TitleWeight, 0) || out.TitleWeight < 0 {
		out.TitleWeight = 0
	}
	if math.IsNaN(out.RecencyWeight) || math.IsInf(out.RecencyWeight, 0) || out.RecencyWeight < 0 {
		out.RecencyWeight = 0
	}
	wSum := out.TitleWeight + out.RecencyWeight
	if wSum <= 0 {
		out.TitleWeight = DefaultSessionReuseTitleWeight
		out.RecencyWeight = DefaultSessionReuseTimeWeight
	} else {
		out.TitleWeight = math.Round((out.TitleWeight/wSum)*10000) / 10000
		out.RecencyWeight = math.Round((out.RecencyWeight/wSum)*10000) / 10000
	}
	return out
}

// Normalize clamps and fills defaults across the full DispatchPolicyConfig.
func (c DispatchPolicyConfig) Normalize() DispatchPolicyConfig {
	out := DispatchPolicyConfig{
		Version:      c.Version,
		UpdatedAt:    c.UpdatedAt,
		MemoryPack:   NormalizeMemoryPackConfig(c.MemoryPack),
		SessionReuse: NormalizeSessionReuseConfig(c.SessionReuse),
	}
	if out.Version <= 0 {
		out.Version = 1
	}
	return out
}

// ExtractMemoryPackReportFromLog parses the latest structured [MemoryPackJSON] line from a run log.
func ExtractMemoryPackReportFromLog(rawLog string) *MemoryPackReport {
	if !strings.Contains(rawLog, MemoryPackLogJSONTag) {
		return nil
	}
	var latest *MemoryPackReport
	for _, line := range strings.Split(strings.ReplaceAll(rawLog, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		idx := strings.Index(trimmed, MemoryPackLogJSONTag)
		if idx < 0 {
			continue
		}
		payload := strings.TrimSpace(trimmed[idx+len(MemoryPackLogJSONTag):])
		if payload == "" {
			continue
		}
		var rep MemoryPackReport
		if json.Unmarshal([]byte(payload), &rep) == nil {
			cp := rep
			latest = &cp
		}
	}
	return latest
}
