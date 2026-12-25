package protocol

import (
	"fmt"
	"strings"
	"time"
)

// Screenshot capture modes per executor_type.
const (
	ScreenshotModeKeySteps  = "key_steps"
	ScreenshotModeEveryStep = "every_step"
	ScreenshotModeFinalOnly = "final_only"
	ScreenshotModeDisabled  = "disabled"
)

// Artifact kinds for run artifacts.
const (
	ArtifactKindScreenshot       = "screenshot"
	ArtifactKindTerminalSnapshot = "terminal_snapshot"
	ArtifactKindFile             = "file"
)

// ScreenshotPolicyRule defines how screenshots/snapshots are captured and retained for one executor_type.
type ScreenshotPolicyRule struct {
	Enabled              bool   `json:"enabled"`
	Mode                 string `json:"mode"` // key_steps | every_step | final_only | disabled
	StepInterval         int    `json:"step_interval,omitempty"`
	MinIntervalSec       int    `json:"min_interval_sec,omitempty"`
	CaptureOnFinal       bool   `json:"capture_on_final"`
	CaptureOnError       bool   `json:"capture_on_error"`
	TerminalTextSnapshot bool   `json:"terminal_text_snapshot,omitempty"`
	Quality              int    `json:"quality"`
	MaxWidth             int    `json:"max_width"`
	MaxCount             int    `json:"max_count"`
	RetentionHours       int    `json:"retention_hours"` // 0 = never auto-expire
}

// ScreenshotPolicyRuleOverride allows a daemon/client to selectively override fields of a server-pushed rule.
type ScreenshotPolicyRuleOverride struct {
	Enabled              *bool   `json:"enabled,omitempty"`
	Mode                 *string `json:"mode,omitempty"`
	StepInterval         *int    `json:"step_interval,omitempty"`
	MinIntervalSec       *int    `json:"min_interval_sec,omitempty"`
	CaptureOnFinal       *bool   `json:"capture_on_final,omitempty"`
	CaptureOnError       *bool   `json:"capture_on_error,omitempty"`
	TerminalTextSnapshot *bool   `json:"terminal_text_snapshot,omitempty"`
	Quality              *int    `json:"quality,omitempty"`
	MaxWidth             *int    `json:"max_width,omitempty"`
	MaxCount             *int    `json:"max_count,omitempty"`
	RetentionHours       *int    `json:"retention_hours,omitempty"`
}

// ScreenshotPolicyConfig is the unified server-managed screenshot policy keyed by executor_type.
type ScreenshotPolicyConfig struct {
	Version   int                             `json:"version"`
	UpdatedAt int64                           `json:"updated_at,omitempty"`
	Rules     map[string]ScreenshotPolicyRule `json:"rules"`
}

// CanonicalExecutorType normalizes raw executor_type strings into one of the four known policy buckets.
func CanonicalExecutorType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ExecutorDesktop:
		return ExecutorDesktop
	case ExecutorComputerUse:
		return ExecutorComputerUse
	case ExecutorShell:
		return ExecutorShell
	case ExecutorCLI, "":
		return ExecutorCLI
	default:
		return ExecutorCLI
	}
}

// DefaultScreenshotPolicy returns the tiered defaults by executor_type:
//   - desktop: auto-screenshot OFF by default (structured results & conversation jump replace redundant screenshots;
//     still allows explicit screenshot requests via prompt or user toggle)
//   - computer_use: every-step screenshots prioritizing clarity & replay fidelity
//   - cli / shell: silent execution without progress screenshots; optional single terminal snapshot on error
func DefaultScreenshotPolicy() ScreenshotPolicyConfig {
	return ScreenshotPolicyConfig{
		Version: 2,
		Rules: map[string]ScreenshotPolicyRule{
			ExecutorDesktop: {
				Enabled:              false,
				Mode:                 ScreenshotModeDisabled,
				StepInterval:         0,
				MinIntervalSec:       0,
				CaptureOnFinal:       false,
				CaptureOnError:       false,
				TerminalTextSnapshot: false,
				Quality:              70,
				MaxWidth:             1280,
				MaxCount:             1,
				RetentionHours:       168, // 7 days
			},
			ExecutorComputerUse: {
				Enabled:              true,
				Mode:                 ScreenshotModeEveryStep,
				StepInterval:         1,
				MinIntervalSec:       0,
				CaptureOnFinal:       true,
				CaptureOnError:       true,
				TerminalTextSnapshot: false,
				Quality:              78,
				MaxWidth:             1440,
				MaxCount:             24,
				RetentionHours:       168, // 7 days
			},
			ExecutorCLI: {
				Enabled:              false,
				Mode:                 ScreenshotModeFinalOnly,
				StepInterval:         0,
				MinIntervalSec:       0,
				CaptureOnFinal:       false,
				CaptureOnError:       true,
				TerminalTextSnapshot: true,
				Quality:              60,
				MaxWidth:             1280,
				MaxCount:             1,
				RetentionHours:       72, // 3 days
			},
			ExecutorShell: {
				Enabled:              false,
				Mode:                 ScreenshotModeFinalOnly,
				StepInterval:         0,
				MinIntervalSec:       0,
				CaptureOnFinal:       false,
				CaptureOnError:       true,
				TerminalTextSnapshot: true,
				Quality:              60,
				MaxWidth:             1280,
				MaxCount:             1,
				RetentionHours:       72, // 3 days
			},
		},
	}
}

// NormalizeScreenshotRule clamps bounds and fills valid defaults for a single rule.
func NormalizeScreenshotRule(executorType string, r ScreenshotPolicyRule) ScreenshotPolicyRule {
	key := CanonicalExecutorType(executorType)
	def := DefaultScreenshotPolicy().Rules[key]

	switch strings.ToLower(strings.TrimSpace(r.Mode)) {
	case ScreenshotModeKeySteps, ScreenshotModeEveryStep, ScreenshotModeFinalOnly, ScreenshotModeDisabled:
		r.Mode = strings.ToLower(strings.TrimSpace(r.Mode))
	default:
		r.Mode = def.Mode
	}

	if r.Mode == ScreenshotModeDisabled {
		r.Enabled = false
		r.CaptureOnFinal = false
		r.CaptureOnError = false
	}

	if r.StepInterval < 0 {
		r.StepInterval = 0
	}
	if r.Mode == ScreenshotModeEveryStep && r.StepInterval == 0 {
		r.StepInterval = 1
	}
	if r.Mode == ScreenshotModeKeySteps && r.StepInterval == 0 {
		r.StepInterval = def.StepInterval
		if r.StepInterval <= 0 {
			r.StepInterval = 3
		}
	}
	if r.StepInterval > 50 {
		r.StepInterval = 50
	}

	if r.MinIntervalSec < 0 {
		r.MinIntervalSec = 0
	}
	if r.MinIntervalSec > 600 {
		r.MinIntervalSec = 600
	}

	if r.Quality <= 0 {
		r.Quality = def.Quality
	}
	if r.Quality < 20 {
		r.Quality = 20
	}
	if r.Quality > 95 {
		r.Quality = 95
	}

	if r.MaxWidth <= 0 {
		r.MaxWidth = def.MaxWidth
	}
	if r.MaxWidth < 320 {
		r.MaxWidth = 320
	}
	if r.MaxWidth > 2560 {
		r.MaxWidth = 2560
	}

	if r.MaxCount < 0 {
		r.MaxCount = 0
	}
	if r.MaxCount > 60 {
		r.MaxCount = 60
	}
	if (r.Enabled || r.CaptureOnFinal || r.CaptureOnError) && r.MaxCount == 0 {
		r.MaxCount = def.MaxCount
		if r.MaxCount == 0 {
			r.MaxCount = 1
		}
	}

	if r.RetentionHours < 0 {
		r.RetentionHours = 0
	}
	if r.RetentionHours > 24*365 {
		r.RetentionHours = 24 * 365
	}
	return r
}

// Normalize ensures all 4 canonical executor_type buckets are populated and within safe ranges.
func (c ScreenshotPolicyConfig) Normalize() ScreenshotPolicyConfig {
	def := DefaultScreenshotPolicy()
	out := ScreenshotPolicyConfig{
		Version:   c.Version,
		UpdatedAt: c.UpdatedAt,
		Rules:     make(map[string]ScreenshotPolicyRule, len(def.Rules)),
	}
	if out.Version <= 0 {
		out.Version = 1
	}
	for k, defRule := range def.Rules {
		if raw, ok := c.Rules[k]; ok {
			out.Rules[k] = NormalizeScreenshotRule(k, raw)
		} else {
			out.Rules[k] = defRule
		}
	}
	return out
}

// ResolveRule returns the normalized rule for an executor_type.
func (c ScreenshotPolicyConfig) ResolveRule(executorType string) ScreenshotPolicyRule {
	norm := c.Normalize()
	key := CanonicalExecutorType(executorType)
	if r, ok := norm.Rules[key]; ok {
		return r
	}
	return DefaultScreenshotPolicy().Rules[key]
}

// ApplyScreenshotOverride applies a client-side partial override onto a base rule.
func ApplyScreenshotOverride(executorType string, base ScreenshotPolicyRule, ov *ScreenshotPolicyRuleOverride) ScreenshotPolicyRule {
	if ov == nil {
		return NormalizeScreenshotRule(executorType, base)
	}
	merged := base
	if ov.Enabled != nil {
		merged.Enabled = *ov.Enabled
	}
	if ov.Mode != nil && strings.TrimSpace(*ov.Mode) != "" {
		merged.Mode = strings.TrimSpace(*ov.Mode)
	}
	if ov.StepInterval != nil {
		merged.StepInterval = *ov.StepInterval
	}
	if ov.MinIntervalSec != nil {
		merged.MinIntervalSec = *ov.MinIntervalSec
	}
	if ov.CaptureOnFinal != nil {
		merged.CaptureOnFinal = *ov.CaptureOnFinal
	}
	if ov.CaptureOnError != nil {
		merged.CaptureOnError = *ov.CaptureOnError
	}
	if ov.TerminalTextSnapshot != nil {
		merged.TerminalTextSnapshot = *ov.TerminalTextSnapshot
	}
	if ov.Quality != nil {
		merged.Quality = *ov.Quality
	}
	if ov.MaxWidth != nil {
		merged.MaxWidth = *ov.MaxWidth
	}
	if ov.MaxCount != nil {
		merged.MaxCount = *ov.MaxCount
	}
	if ov.RetentionHours != nil {
		merged.RetentionHours = *ov.RetentionHours
	}
	return NormalizeScreenshotRule(executorType, merged)
}

// MergeScreenshotPolicyOverrides merges a map of per-executor overrides on top of a base config.
func MergeScreenshotPolicyOverrides(base ScreenshotPolicyConfig, overrides map[string]ScreenshotPolicyRuleOverride) ScreenshotPolicyConfig {
	norm := base.Normalize()
	if len(overrides) == 0 {
		return norm
	}
	for k, ov := range overrides {
		canon := CanonicalExecutorType(k)
		ovCopy := ov
		norm.Rules[canon] = ApplyScreenshotOverride(canon, norm.Rules[canon], &ovCopy)
	}
	return norm
}

// ComputeArtifactExpiry computes the Unix expiry timestamp based on retention hours (0 means never expires).
func ComputeArtifactExpiry(capturedAtUnix int64, retentionHours int) int64 {
	if retentionHours <= 0 {
		return 0
	}
	if capturedAtUnix <= 0 {
		capturedAtUnix = time.Now().Unix()
	}
	return capturedAtUnix + int64(retentionHours)*3600
}

// DescribeNoScreenshotReason explains clearly to end users why a run has no visible screenshots.
func DescribeNoScreenshotReason(executorType string, rule *ScreenshotPolicyRule, runStatus string, expiredCount int) string {
	canon := CanonicalExecutorType(executorType)
	if expiredCount > 0 {
		if rule != nil && rule.RetentionHours > 0 {
			return fmt.Sprintf("该次执行的 %d 份截图已超过保留期（%d 小时）并自动清理", expiredCount, rule.RetentionHours)
		}
		return fmt.Sprintf("该次执行的 %d 份截图已超过保留期并自动清理", expiredCount)
	}

	eff := DefaultScreenshotPolicy().ResolveRule(canon)
	if rule != nil {
		eff = NormalizeScreenshotRule(canon, *rule)
	}

	if canon == ExecutorCLI || canon == ExecutorShell {
		if !eff.Enabled {
			if eff.CaptureOnError && eff.CaptureOnFinal {
				if runStatus == StatusRunning || runStatus == StatusQueued || runStatus == StatusDispatched {
					return "命令行静默模式：执行过程不采集截图，结束后按策略生成终端结果快照"
				}
				return "命令行静默模式：未产生过程截图（仅保留文本日志/终端快照以节省流量）"
			}
			if eff.CaptureOnError {
				return "命令行静默模式：正常执行不采集截图，仅异常失败时采集一次终端快照"
			}
			return "命令行静默模式：策略已关闭截图回传，请直接查看执行日志与结果摘要"
		}
	}

	if canon == ExecutorDesktop && !eff.Enabled && !eff.CaptureOnFinal && !eff.CaptureOnError {
		return "桌面端默认关闭自动截图：已结构化回传执行结果与步骤，请查看摘要或点击「跳到对应对话」"
	}

	if !eff.Enabled && !eff.CaptureOnFinal && !eff.CaptureOnError {
		return fmt.Sprintf("当前 %s 执行器的截图回传策略已关闭", canon)
	}
	if runStatus == StatusRunning || runStatus == StatusQueued || runStatus == StatusDispatched {
		switch eff.Mode {
		case ScreenshotModeEveryStep:
			return "视觉操控每步截图已启用，等待首个操作步骤回传画面"
		case ScreenshotModeKeySteps:
			return "桌面端关键步骤截图已启用，达到关键步骤或结束态后自动回传"
		default:
			return "当前策略仅在结束或异常时回传快照"
		}
	}
	if eff.Mode == ScreenshotModeFinalOnly && !eff.CaptureOnFinal {
		return "当前策略仅在执行异常时回传快照，本次正常完成未采集截图"
	}
	return "本次执行未产生截图（可能是历史任务、节点无图形屏幕或未触发截图条件）"
}

// IsLegacyDefaultDesktopRule detects the v1 default desktop rule (key_steps/3/12s/6)
// so existing databases smoothly upgrade to v2 auto-screenshot-off defaults.
func IsLegacyDefaultDesktopRule(r ScreenshotPolicyRule) bool {
	return r.Enabled &&
		r.Mode == ScreenshotModeKeySteps &&
		r.StepInterval == 3 &&
		r.MinIntervalSec == 12 &&
		r.CaptureOnFinal &&
		r.CaptureOnError &&
		r.MaxCount == 6
}

// PromptRequestsScreenshot reports whether a user instruction explicitly asks for a screenshot.
func PromptRequestsScreenshot(prompt string) bool {
	low := strings.ToLower(strings.TrimSpace(prompt))
	if low == "" {
		return false
	}
	for _, neg := range []string{"不要截图", "别截图", "不用截图", "无需截图", "不截图", "取消截图", "no screenshot", "without screenshot", "don't screenshot", "do not screenshot"} {
		if strings.Contains(low, neg) {
			return false
		}
	}
	for _, pos := range []string{"截图", "截个图", "截一张图", "截屏", "拍张图", "发图给我看", "screenshot", "screen capture", "capture screen", "take a screenshot"} {
		if strings.Contains(low, pos) {
			return true
		}
	}
	return false
}
