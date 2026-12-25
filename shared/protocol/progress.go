package protocol

import (
	"regexp"
	"strconv"
	"strings"
)

// Canonical 4-bucket UI display states so users can tell task health at a glance.
const (
	DisplayStateRunning = "running"
	DisplayStateIdle    = "idle"
	DisplayStateDone    = "done"
	DisplayStateFailed  = "failed"
)

// ProgressStep represents one human-readable step parsed from execution logs.
type ProgressStep struct {
	Index  int    `json:"index,omitempty"`
	Action string `json:"action,omitempty"`
	Detail string `json:"detail"`
	Kind   string `json:"kind"` // progress | action | done | error
}

// RunProgress summarizes raw execution logs into step count, latest action, and structured steps.
type RunProgress struct {
	StepCount     int            `json:"step_count"`
	CurrentAction string         `json:"current_action,omitempty"`
	Steps         []ProgressStep `json:"steps,omitempty"`
	RawLineCount  int            `json:"raw_line_count,omitempty"`
}

var (
	reANSI          = regexp.MustCompile(`\x1b\[[;\d]*[ -/]*[@-~]`)
	reStepLine      = regexp.MustCompile(`(?i)^(?:Step\s*(\d+)|第\s*(\d+)\s*步)[:：]\s*([^—\-\n]{1,32})?\s*[—\-]?\s*(.*)$`)
	rePureSeparator = regexp.MustCompile(`^[-=_*~·•]{3,}$`)
)

// DisplayStateForStatus maps internal task/subtask/agent statuses to one of the 4
// scannable UI states: running | idle | done | failed.
func DisplayStateForStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case StatusRunning, StatusDispatched, StatusWaitingApproval, StatusInProgress:
		return DisplayStateRunning
	case StatusDone:
		return DisplayStateDone
	case StatusFailed, StatusBlocked:
		return DisplayStateFailed
	default:
		// queued | pending_confirm | pending_review | todo | idle | cancelled
		return DisplayStateIdle
	}
}

// ParseRunProgress extracts human-readable step progress and latest action summary
// from raw daemon run logs without exposing boilerplate paths or ANSI noise.
func ParseRunProgress(rawLog string) RunProgress {
	var out RunProgress
	if strings.TrimSpace(rawLog) == "" {
		return out
	}

	const maxStoredSteps = 40
	lines := strings.Split(strings.ReplaceAll(rawLog, "\r\n", "\n"), "\n")
	explicitMaxStep := 0

	appendStep := func(step ProgressStep) {
		if len(out.Steps) > 0 {
			last := out.Steps[len(out.Steps)-1]
			if last.Detail == step.Detail && last.Action == step.Action {
				return
			}
		}
		out.Steps = append(out.Steps, step)
		if len(out.Steps) > maxStoredSteps {
			out.Steps = out.Steps[len(out.Steps)-maxStoredSteps:]
		}
	}

	for _, rawLine := range lines {
		cleaned := strings.TrimSpace(reANSI.ReplaceAllString(rawLine, ""))
		if cleaned == "" || rePureSeparator.MatchString(cleaned) {
			continue
		}
		out.RawLineCount++

		if strings.HasPrefix(cleaned, MemoryPackLogJSONTag) || strings.HasPrefix(cleaned, "[MemoryPackJSON]") || strings.HasPrefix(cleaned, "[StoryJSON]") {
			continue
		}
		if strings.HasPrefix(cleaned, "[MemoryPack]") {
			msg := strings.TrimSpace(strings.TrimPrefix(cleaned, "[MemoryPack]"))
			msg, _, _ = scrubInlinePaths(msg)
			msg = strings.Join(strings.Fields(msg), " ")
			if msg != "" {
				appendStep(ProgressStep{
					Action: "记忆包",
					Detail: truncateRunesEllipsis(msg, 96),
					Kind:   "action",
				})
			}
			continue
		}
		if strings.HasPrefix(cleaned, "[SessionReuse]") {
			msg := strings.TrimSpace(strings.TrimPrefix(cleaned, "[SessionReuse]"))
			msg = strings.Join(strings.Fields(msg), " ")
			if msg != "" {
				appendStep(ProgressStep{
					Action: "会话",
					Detail: truncateRunesEllipsis(msg, 96),
					Kind:   "action",
				})
			}
			continue
		}

		// Lift daemon boilerplate lines; only keep meaningful warnings/switches/errors.
		if strings.HasPrefix(cleaned, "[Visor]") || strings.HasPrefix(cleaned, "[Worktree]") {
			if strings.Contains(cleaned, "切换至") || strings.Contains(cleaned, "回退") ||
				strings.Contains(cleaned, "失败") || strings.Contains(cleaned, "错误") ||
				strings.Contains(cleaned, "继续 Antigravity 会话") {
				msg := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(cleaned, "[Visor]"), "[Worktree]"))
				msg, _, _ = scrubInlinePaths(msg)
				msg = strings.Join(strings.Fields(msg), " ")
				if msg != "" {
					kind := "action"
					if strings.Contains(msg, "失败") || strings.Contains(msg, "错误") {
						kind = "error"
					}
					appendStep(ProgressStep{
						Action: "状态",
						Detail: truncateRunesEllipsis(msg, 96),
						Kind:   kind,
					})
				}
			}
			continue
		}

		if strings.HasPrefix(cleaned, "[安全审批]") || strings.HasPrefix(cleaned, "[超时保护]") {
			kind := "action"
			if strings.Contains(cleaned, "拒绝") || strings.Contains(cleaned, "超时") || strings.Contains(cleaned, "中止") {
				kind = "error"
			}
			msg, _, _ := scrubInlinePaths(cleaned)
			appendStep(ProgressStep{
				Action: "系统",
				Detail: truncateRunesEllipsis(strings.Join(strings.Fields(msg), " "), 96),
				Kind:   kind,
			})
			continue
		}

		if m := reStepLine.FindStringSubmatch(cleaned); m != nil {
			numStr := m[1]
			if numStr == "" {
				numStr = m[2]
			}
			stepIdx, _ := strconv.Atoi(numStr)
			if stepIdx > explicitMaxStep {
				explicitMaxStep = stepIdx
			}
			actionTag := strings.TrimSpace(m[3])
			body := strings.TrimSpace(m[4])
			body, _, _ = scrubInlinePaths(body)
			body = strings.Join(strings.Fields(body), " ")
			if body == "" {
				body = actionTag
				actionTag = ""
			}
			kind := "action"
			if strings.Contains(body, "失败") || strings.Contains(body, "错误") {
				kind = "error"
			}
			appendStep(ProgressStep{
				Index:  stepIdx,
				Action: actionTag,
				Detail: truncateRunesEllipsis(body, 96),
				Kind:   kind,
			})
			continue
		}

		if strings.HasPrefix(cleaned, "[ComputerUse") {
			if idx := strings.Index(cleaned, "]"); idx >= 0 && idx+1 < len(cleaned) {
				body := strings.TrimSpace(cleaned[idx+1:])
				if body != "" {
					body, _, _ = scrubInlinePaths(body)
					appendStep(ProgressStep{
						Action: "视觉操作",
						Detail: truncateRunesEllipsis(strings.Join(strings.Fields(body), " "), 96),
						Kind:   "action",
					})
				}
			}
			continue
		}

		// Regular meaningful progress lines
		scrubbed, _, _ := scrubInlinePaths(cleaned)
		scrubbed = strings.Join(strings.Fields(scrubbed), " ")
		if scrubbed == "" {
			continue
		}
		kind := "progress"
		lower := strings.ToLower(scrubbed)
		switch {
		case strings.HasPrefix(scrubbed, "错误") || strings.HasPrefix(lower, "error") ||
			strings.Contains(scrubbed, "失败:") || strings.Contains(scrubbed, "失败：") ||
			strings.Contains(scrubbed, "Exception"):
			kind = "error"
		case strings.HasPrefix(scrubbed, "已完成") || strings.HasPrefix(scrubbed, "完成") ||
			strings.HasPrefix(scrubbed, "✓") || strings.HasPrefix(scrubbed, "✅"):
			kind = "done"
		case strings.HasPrefix(scrubbed, "排队等待中") || strings.HasPrefix(scrubbed, "正在") ||
			strings.HasPrefix(scrubbed, "$ ") || strings.HasPrefix(scrubbed, "> "):
			kind = "action"
		}
		appendStep(ProgressStep{
			Detail: truncateRunesEllipsis(scrubbed, 96),
			Kind:   kind,
		})
	}

	if explicitMaxStep > 0 {
		out.StepCount = explicitMaxStep
	} else {
		out.StepCount = len(out.Steps)
	}
	if len(out.Steps) > 0 {
		last := out.Steps[len(out.Steps)-1]
		if last.Action != "" && last.Action != "状态" && last.Action != "系统" {
			out.CurrentAction = truncateRunesEllipsis(last.Action+" · "+last.Detail, 88)
		} else {
			out.CurrentAction = truncateRunesEllipsis(last.Detail, 88)
		}
	}
	return out
}
