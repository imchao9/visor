package protocol

import (
	"fmt"
	"regexp"
	"strings"
)

// Canonical blocker priority levels (P0 = most urgent).
const (
	BlockerPriorityP0 = "P0"
	BlockerPriorityP1 = "P1"
	BlockerPriorityP2 = "P2"
)

// Canonical blocker reason categories.
const (
	BlockerWaitingApproval = "waiting_approval" // P0: awaiting explicit approval / authorization
	BlockerMissingAuth     = "missing_auth"     // P0: missing credentials, API key, login, or OS/workspace permission
	BlockerNeedDecision    = "need_decision"    // P0: agent asks user to choose a plan/option or confirm direction
	BlockerWaitingInput    = "waiting_input"    // P1: waiting for user input, parameters, or manual takeover (login/captcha)
	BlockerRetryFailed     = "retry_failed"     // P1: failed after retry / explicit blocked status / unresolved agent error
	BlockerStalled         = "stalled"          // P1: running/queued task with no progress beyond threshold
	BlockerPendingConfirm  = "pending_confirm"  // P1: planned task waiting for user confirmation before dispatch
	BlockerExecutionFailed = "execution_failed" // P2: first-time execution failure awaiting inspection or retry
	BlockerPendingReview   = "pending_review"   // P2: completed with workspace changes, awaiting user acceptance/rejection
)

// Default thresholds for stall and idle-blocker evaluation (seconds).
const (
	DefaultStallThresholdSec       int64 = 300   // 5 min without progress while running/dispatched
	DefaultQueuedStallThresholdSec int64 = 180   // 3 min queued without starting
	RecentIdleBlockerWindowSec     int64 = 86400 // 24h window for text-inferred blockers on idle local sessions
)

// WaitingOn categories used for persisted blocker records and server/client interoperability.
const (
	WaitingOnUserApproval       = "user_approval"
	WaitingOnUserConfirm        = "user_confirm"
	WaitingOnUserInput          = "user_input"
	WaitingOnExternalDependency = "external_dependency"
	WaitingOnRetryExhausted     = "retry_exhausted"
	WaitingOnHeartbeatTimeout   = "heartbeat_timeout"
)

// WaitingOnLabel returns a concise Chinese display label for a WaitingOn key.
func WaitingOnLabel(waitingOn string) string {
	switch strings.TrimSpace(waitingOn) {
	case WaitingOnUserApproval:
		return "等待审批授权"
	case WaitingOnUserConfirm:
		return "等待确认"
	case WaitingOnUserInput:
		return "等待用户输入"
	case WaitingOnRetryExhausted:
		return "重试耗尽"
	case WaitingOnHeartbeatTimeout:
		return "长时间无进展"
	case WaitingOnExternalDependency:
		return "依赖/权限受阻"
	default:
		return "等待处理"
	}
}

// WaitingOnForBlockedType maps a canonical BlockerType to a WaitingOn key.
func WaitingOnForBlockedType(blockedType string) string {
	switch strings.TrimSpace(blockedType) {
	case BlockerWaitingApproval:
		return WaitingOnUserApproval
	case BlockerNeedDecision, BlockerPendingConfirm, BlockerPendingReview:
		return WaitingOnUserConfirm
	case BlockerWaitingInput:
		return WaitingOnUserInput
	case BlockerStalled:
		return WaitingOnHeartbeatTimeout
	case BlockerMissingAuth, BlockerRetryFailed, BlockerExecutionFailed:
		return WaitingOnExternalDependency
	default:
		return WaitingOnUserConfirm
	}
}

// FormatBlockedDuration renders elapsed blocked seconds as a compact Chinese duration string.
func FormatBlockedDuration(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	if sec < 60 {
		return "刚刚"
	}
	mins := sec / 60
	if mins < 60 {
		return fmt.Sprintf("%d 分钟", mins)
	}
	hours := mins / 60
	remMins := mins % 60
	if hours < 24 {
		if remMins == 0 {
			return fmt.Sprintf("%d 小时", hours)
		}
		return fmt.Sprintf("%d 小时 %d 分", hours, remMins)
	}
	days := hours / 24
	remHours := hours % 24
	if remHours == 0 {
		return fmt.Sprintf("%d 天", days)
	}
	return fmt.Sprintf("%d 天 %d 小时", days, remHours)
}

// DetectLocalAgentBlocker is a lightweight helper compatible with persisted session blocker sync.
func DetectLocalAgentBlocker(status, summary string, updatedAt, nowUnix, stallThresholdSec int64) (bool, string, string, int64) {
	res := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Status:            status,
		Summary:           summary,
		LastAgentReply:    summary,
		UpdatedAt:         updatedAt,
		LastActivityAt:    updatedAt,
		NowUnix:           nowUnix,
		StallThresholdSec: stallThresholdSec,
	})
	if !res.IsBlocked {
		return false, "", "", 0
	}
	return true, WaitingOnForBlockedType(res.BlockedType), res.BlockedReason, res.BlockedSince
}

// BlockerState describes whether a task or local agent session is currently blocked
// waiting for user attention, along with priority, reason, and suggested user action.
type BlockerState struct {
	IsBlocked       bool   `json:"is_blocked,omitempty"`
	BlockedType     string `json:"blocked_type,omitempty"`
	BlockedPriority string `json:"blocked_priority,omitempty"` // P0 | P1 | P2
	BlockedReason   string `json:"blocked_reason,omitempty"`
	ActionRequired  string `json:"action_required,omitempty"`
	BlockedSince    int64  `json:"blocked_since,omitempty"`
}

// AttentionItem is a unified, client-ready representation of one blocked task/session/approval
// returned by GET /api/v1/attention and suitable for external notification channels (e.g. Messages/WeCom).
type AttentionItem struct {
	UID             string `json:"uid"`
	Source          string `json:"source"` // local_agent | task | approval
	Title           string `json:"title"`
	Project         string `json:"project,omitempty"`
	ProjectPath     string `json:"project_path,omitempty"`
	Agent           string `json:"agent,omitempty"`
	NodeID          string `json:"node_id,omitempty"`
	NodeName        string `json:"node_name,omitempty"`
	TaskID          string `json:"task_id,omitempty"`
	SubTaskID       string `json:"subtask_id,omitempty"`
	ConvID          string `json:"conv_id,omitempty"`
	ApprovalID      string `json:"approval_id,omitempty"`
	Status          string `json:"status,omitempty"`
	BlockedType     string `json:"blocked_type"`
	BlockedPriority string `json:"blocked_priority"` // P0 | P1 | P2
	BlockedReason   string `json:"blocked_reason"`
	ActionRequired  string `json:"action_required"`
	BlockedSince     int64             `json:"blocked_since"`
	WaitingSeconds   int64             `json:"waiting_seconds"`
	PendingQuestions []PendingQuestion `json:"pending_questions,omitempty"`
}

// PriorityRank converts P0/P1/P2 into a sortable integer (smaller = higher urgency).
func PriorityRank(priority string) int {
	switch strings.ToUpper(strings.TrimSpace(priority)) {
	case BlockerPriorityP0:
		return 0
	case BlockerPriorityP1:
		return 1
	case BlockerPriorityP2:
		return 2
	default:
		return 9
	}
}

// PickHigherPriorityBlocker returns the more urgent of two BlockerState values.
// Ties break by earliest BlockedSince (waiting longest wins).
func PickHigherPriorityBlocker(a, b BlockerState) BlockerState {
	if !a.IsBlocked {
		return b
	}
	if !b.IsBlocked {
		return a
	}
	ra, rb := PriorityRank(a.BlockedPriority), PriorityRank(b.BlockedPriority)
	if ra != rb {
		if ra < rb {
			return a
		}
		return b
	}
	if a.BlockedSince > 0 && (b.BlockedSince == 0 || a.BlockedSince < b.BlockedSince) {
		return a
	}
	return b
}

// LocalAgentBlockerInput collects structured and textual signals from a local AI coding agent session.
type LocalAgentBlockerInput struct {
	Agent                  string // antigravity | codex | claude
	Status                 string // running | idle
	NowUnix                int64
	UpdatedAt              int64
	LastActivityAt         int64 // latest step/file write unix seconds (falls back to UpdatedAt)
	HasPendingAskQuestion  bool
	PendingQuestionText    string
	HasPendingPlanFeedback bool
	PendingPlanSummary     string
	TurnAborted            bool
	UnresolvedError        string
	ConsecutiveErrors      int
	LastAgentReply         string
	Summary                string
	StallThresholdSec      int64 // optional override; defaults to DefaultStallThresholdSec
	IsScheduledAutomation  bool  // true for unattended cron/automation threads (e.g. Codex thread_source="automation")
}

// IsBenignAbortReason returns true when an abort/error reason represents a normal interruption
// or user/system cancellation rather than a failure requiring user intervention.
func IsBenignAbortReason(reason string) bool {
	s := strings.ToLower(strings.TrimSpace(reason))
	if s == "" {
		return true
	}
	switch s {
	case "interrupted", "interrupt", "cancelled", "canceled", "user_cancelled", "user_canceled",
		"user_interrupted", "aborted", "abort", "stopped", "stop", "replaced", "superseded",
		"context canceled", "signal: killed", "signal: terminated":
		return true
	}
	return strings.HasPrefix(s, "interrupted") || strings.HasPrefix(s, "user_interrupt") || strings.HasPrefix(s, "cancelled") || strings.HasPrefix(s, "canceled")
}

// IsScheduledAutomationTitle detects unattended cron/automation sessions from title/preview metadata.
func IsScheduledAutomationTitle(texts ...string) bool {
	for _, raw := range texts {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		lower := strings.ToLower(s)
		if strings.HasPrefix(lower, "automation:") ||
			strings.Contains(lower, "automation id:") ||
			strings.Contains(s, "由定时任务发送") ||
			strings.HasPrefix(s, "定时任务：") ||
			strings.HasPrefix(s, "定时任务:") {
			return true
		}
	}
	return false
}

// SubTaskBlockerInput collects status, retry attempts, approvals, and live progress for a dispatched subtask.
type SubTaskBlockerInput struct {
	TaskStatus          string
	SubTaskStatus       string
	Summary             string
	LiveActivity        string
	AttemptCount        int
	HasPendingApproval  bool
	ApprovalDescription string
	ApprovalCommand     string
	ApprovalCreatedAt   int64
	NodeName            string
	NodeOffline         bool
	CreatedAt           int64
	UpdatedAt           int64
	LiveUpdatedAt       int64
	NowUnix             int64
	StallThresholdSec   int64 // optional override; defaults to DefaultStallThresholdSec
}

var (
	reFencedCodeBlock = regexp.MustCompile("(?s)```.*?```|~~~.*?~~~")

	reAuthErrorPatterns = regexp.MustCompile(`(?i)(?:` +
		`401\s*unauthorized|403\s*forbidden|invalid\s+api[\s_-]?key|missing\s+api[\s_-]?key|` +
		`api[\s_-]?key\s*(?:is\s*)?(?:missing|required|not\s+set|invalid|expired)|` +
		`authentication\s*(?:failed|required|error)|not\s+logged\s+in|login\s+required|` +
		`token\s*(?:expired|invalid|missing|revoked)|permission\s+denied|access\s+denied|` +
		`eacces|eperm|insufficient\s+permissions?|quota\s+exceeded|payment\s+is\s+past\s+due|` +
		`credit\s+balance|permission\s+that\s+headless\s+mode\s+cannot\s+prompt\s+for|` +
		`escapes\s+allowed\s+workspace|` +
		`密钥缺失|缺少.*?(?:密钥|凭据|token|api\s*key|权限)|未配置.*?(?:密钥|key|token)|` +
		`权限不足|无权限|拒绝访问|鉴权失败|认证失败|登录失效|登录已过期|尚未登录|未登录|` +
		`屏幕录制权限|辅助功能权限|目录校验失败|工作区校验失败` +
		`)`)

	reApprovalErrorPatterns = regexp.MustCompile(`(?i)(?:` +
		`高危操作未获主控批准|等待.*?审批|等待.*?授权|approval\s+timed\s+out|requires?\s+(?:user\s+)?approval` +
		`)`)

	reDecisionPromptPatterns = regexp.MustCompile(`(?i)(?:` +
		`请选择|选哪[一]?个|请确认(?:是否|方案|采用|继续)|是否同意|是否采用|是否继续(?:执行|修改|发布|部署)?|` +
		`需要你(?:确认|拍板|决定|选择)|你更倾向|希望采用哪|确认一下方案|请先确认|` +
		`方案\s*[A1甲].{0,40}方案\s*[B2乙]|option\s*[A1].{0,40}option\s*[B2]|` +
		`which\s+(?:option|approach|plan)|please\s+(?:choose|select|confirm\s+(?:which|whether|if|the\s+plan))|` +
		`would\s+you\s+like\s+(?:me\s+to|to\s+proceed)|do\s+you\s+want\s+me\s+to\s+proceed|` +
		`awaiting\s+(?:your\s+)?(?:decision|confirmation)` +
		`)`)

	reApprovalPromptPatterns = regexp.MustCompile(`(?i)(?:` +
		`等待(?:你|用户)?(?:确认|授权|审批|批准)|请(?:批准|授权|允许)|需要你(?:批准|授权|审批)|` +
		`waiting\s+for\s+(?:your\s+)?(?:approval|authorization|permission)|please\s+(?:approve|authorize|grant)` +
		`)`)

	reAuthPromptPatterns = regexp.MustCompile(`(?i)(?:` +
		`请(?:先)?(?:提供|配置|填写|补充|设置).*?(?:api[\s_-]?key|token|密钥|密码|凭据|cookie|环境变量)|` +
		`请(?:先)?(?:完成)?登录|请重新登录|需要(?:先)?登录|请(?:先)?授予.*?(?:权限|授权)|` +
		`缺少.*?(?:api[\s_-]?key|token|密钥|凭据|权限|登录态)|` +
		`please\s+(?:provide|set|configure|add)\s+(?:an?\s+|your\s+)?(?:api[\s_-]?key|token|credentials?|secret)|` +
		`please\s+(?:sign\s+in|log\s+in|authenticate)|missing\s+(?:api[\s_-]?key|token|credentials?|permissions?)` +
		`)`)

	reInputPromptPatterns = regexp.MustCompile(`(?i)(?:` +
		`请(?:提供|补充|输入|告知|告诉我|贴出|发我|给出)|还需要你(?:提供|补充|输入|完成)|` +
		`请(?:手动|人工)(?:完成|处理|接管|操作|验证|扫码)|需要人工(?:介入|处理|接管|验证)|` +
		`请完成.*?(?:验证码|扫码|二次验证|人机验证|captcha|支付)|` +
		`等待用户输入|缺少必要(?:参数|信息|输入)|` +
		`waiting\s+for\s+(?:user\s+)?input|please\s+(?:provide|enter|supply|share|specify|complete\s+the\s+(?:login|captcha|verification|payment))|` +
		`manual\s+(?:intervention|action|step)\s+required` +
		`)`)

	reCompletionNoActionGuard = regexp.MustCompile(`(?i)(?:无需(?:额外|人工)?(?:操作|处理|干预)|no\s+further\s+action\s+(?:needed|required))`)
)

func stripCodeBlocks(s string) string {
	return strings.TrimSpace(reFencedCodeBlock.ReplaceAllString(s, " "))
}

func extractTailText(s string, maxRunes int) string {
	s = stripCodeBlocks(s)
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[len(rs)-maxRunes:])
}

func compactReasonSnippet(raw string, maxRunes int) string {
	cleaned := CleanTaskSummary(raw, "", "", "", maxRunes)
	if cleaned != "" {
		return cleaned
	}
	s := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	return truncateRunesEllipsis(s, maxRunes)
}

func formatWaitMinutes(sec int64) string {
	if sec < 60 {
		return fmt.Sprintf("%d 秒", sec)
	}
	mins := sec / 60
	if mins < 60 {
		return fmt.Sprintf("%d 分钟", mins)
	}
	hours := mins / 60
	rem := mins % 60
	if rem == 0 {
		return fmt.Sprintf("%d 小时", hours)
	}
	return fmt.Sprintf("%d 小时 %d 分", hours, rem)
}

func matchTextPromptBlocker(text string) (bType, priority, reason, action string, ok bool) {
	tail := extractTailText(text, 480)
	if tail == "" || reCompletionNoActionGuard.MatchString(tail) {
		return "", "", "", "", false
	}

	// Pick the most actionable matching sentence/line near the end for reason display.
	pickLine := func(re *regexp.Regexp) string {
		lines := strings.Split(tail, "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			l := strings.TrimSpace(strings.TrimLeft(lines[i], "#>*•- "))
			if l != "" && re.MatchString(l) {
				return compactReasonSnippet(l, 84)
			}
		}
		return compactReasonSnippet(tail, 84)
	}

	switch {
	case reApprovalPromptPatterns.MatchString(tail):
		return BlockerWaitingApproval, BlockerPriorityP0,
			"等待用户授权/确认：" + pickLine(reApprovalPromptPatterns),
			"进入会话查看待确认事项并回复允许或拒绝",
			true
	case reAuthPromptPatterns.MatchString(tail):
		return BlockerMissingAuth, BlockerPriorityP0,
			"权限或密钥缺失：" + pickLine(reAuthPromptPatterns),
			"补充缺失的密钥/登录态或授予所需权限后继续",
			true
	case reDecisionPromptPatterns.MatchString(tail):
		return BlockerNeedDecision, BlockerPriorityP0,
			"需要人工选择方案：" + pickLine(reDecisionPromptPatterns),
			"打开会话查看候选方案并回复你的决策",
			true
	case reInputPromptPatterns.MatchString(tail):
		return BlockerWaitingInput, BlockerPriorityP1,
			"等待用户输入：" + pickLine(reInputPromptPatterns),
			"进入会话补充所需信息或手动完成前置步骤",
			true
	default:
		return "", "", "", "", false
	}
}

func classifyErrorBlocker(errText string, isRetryOrBlocked bool, attemptCount int) (bType, priority, reason, action string) {
	cleanErr := compactReasonSnippet(errText, 88)
	if reApprovalErrorPatterns.MatchString(errText) {
		r := "高危操作等待批准或审批未通过"
		if cleanErr != "" {
			r = cleanErr
		}
		return BlockerWaitingApproval, BlockerPriorityP0, r, "确认操作风险后决定批准继续或修改指令重试"
	}
	if reAuthErrorPatterns.MatchString(errText) {
		r := "权限、密钥或登录凭据缺失"
		if cleanErr != "" {
			r = "权限或密钥缺失：" + cleanErr
		}
		return BlockerMissingAuth, BlockerPriorityP0, r, "检查 API Key、登录态或系统/目录权限后点击重试"
	}
	if isRetryOrBlocked || attemptCount >= 2 {
		prefix := "执行受阻"
		if attemptCount >= 2 {
			prefix = fmt.Sprintf("执行报错且重试失败（共 %d 次）", attemptCount)
		}
		r := prefix
		if cleanErr != "" {
			r = prefix + "：" + cleanErr
		}
		return BlockerRetryFailed, BlockerPriorityP1, r, "查看错误日志排查根因，调整方案或补充说明后重试"
	}
	r := "执行报错待处理"
	if cleanErr != "" {
		r = "执行失败：" + cleanErr
	}
	return BlockerExecutionFailed, BlockerPriorityP2, r, "查看失败详情，点击「重试」或进入对话补充要求"
}

// EvaluateLocalAgentBlocker determines whether a local AI coding agent session (Antigravity / Codex / Claude)
// is currently blocked waiting for user attention.
func EvaluateLocalAgentBlocker(in LocalAgentBlockerInput) BlockerState {
	now := in.NowUnix
	lastAct := in.LastActivityAt
	if lastAct <= 0 {
		lastAct = in.UpdatedAt
	}
	since := lastAct
	if since <= 0 {
		since = now
	}
	stallThreshold := in.StallThresholdSec
	if stallThreshold <= 0 {
		stallThreshold = DefaultStallThresholdSec
	}

	isRunning := strings.EqualFold(strings.TrimSpace(in.Status), "running")
	isRecent := now <= 0 || lastAct <= 0 || (now-lastAct) <= RecentIdleBlockerWindowSec

	// Rule 1 (P0): Explicit pending interactive question tool call (ask_question / AskUserQuestion)
	if in.HasPendingAskQuestion && !in.IsScheduledAutomation {
		reason := "Agent 正在等待你选择方案或回答问题"
		if q := compactReasonSnippet(in.PendingQuestionText, 84); q != "" {
			reason = "等待你的选择：" + q
		}
		return BlockerState{
			IsBlocked:       true,
			BlockedType:     BlockerNeedDecision,
			BlockedPriority: BlockerPriorityP0,
			BlockedReason:   reason,
			ActionRequired:  "打开会话查看选项并回复你的决定",
			BlockedSince:    since,
		}
	}

	// Rule 2 (P0): Explicit artifact / plan awaiting user feedback (RequestFeedback = true)
	if in.HasPendingPlanFeedback && !in.IsScheduledAutomation {
		reason := "实施计划已就绪，等待你审阅确认后继续"
		if s := compactReasonSnippet(in.PendingPlanSummary, 84); s != "" {
			reason = "等待确认计划：" + s
		}
		return BlockerState{
			IsBlocked:       true,
			BlockedType:     BlockerNeedDecision,
			BlockedPriority: BlockerPriorityP0,
			BlockedReason:   reason,
			ActionRequired:  "打开会话审阅计划并确认是否开始执行",
			BlockedSince:    since,
		}
	}

	// Rule 3 (P0/P1): Trailing unresolved error — strictly ignore benign aborts ("interrupted"/"cancelled")
	// and keep unattended scheduled automations quiet unless auth/approval is explicitly missing.
	errText := strings.TrimSpace(in.UnresolvedError)
	if errText != "" && !IsBenignAbortReason(errText) && (isRunning || isRecent) {
		needsAuthOrApproval := reAuthErrorPatterns.MatchString(errText) || reApprovalErrorPatterns.MatchString(errText)
		if needsAuthOrApproval || (!in.IsScheduledAutomation && in.ConsecutiveErrors >= 2) {
			bType, prio, reason, action := classifyErrorBlocker(errText, in.ConsecutiveErrors >= 2, in.ConsecutiveErrors)
			return BlockerState{
				IsBlocked:       true,
				BlockedType:     bType,
				BlockedPriority: prio,
				BlockedReason:   reason,
				ActionRequired:  action,
				BlockedSince:    since,
			}
		}
	}

	// Unattended scheduled/automation tasks (cron jobs) do not require human intervention
	// for text prompts or silent background execution.
	if in.IsScheduledAutomation {
		return BlockerState{}
	}

	// Rule 4 (P0/P1): Explicit prompt in recent agent reply asking for approval / auth / decision / user input
	replyToCheck := strings.TrimSpace(in.LastAgentReply)
	if replyToCheck == "" {
		replyToCheck = strings.TrimSpace(in.Summary)
	}
	if replyToCheck != "" && (isRunning || isRecent) {
		if bType, prio, reason, action, matched := matchTextPromptBlocker(replyToCheck); matched {
			return BlockerState{
				IsBlocked:       true,
				BlockedType:     bType,
				BlockedPriority: prio,
				BlockedReason:   reason,
				ActionRequired:  action,
				BlockedSince:    since,
			}
		}
	}

	// Rule 5 (P1): Running session stalled with no file/step updates for >= stallThreshold
	if isRunning && now > 0 && lastAct > 0 && (now-lastAct) >= stallThreshold {
		waitDesc := formatWaitMinutes(now - lastAct)
		return BlockerState{
			IsBlocked:       true,
			BlockedType:     BlockerStalled,
			BlockedPriority: BlockerPriorityP1,
			BlockedReason:   fmt.Sprintf("运行中但已 %s 无新进展", waitDesc),
			ActionRequired:  "打开会话检查是否卡在命令/弹窗，必要时介入或追问",
			BlockedSince:    lastAct,
		}
	}

	return BlockerState{}
}

// EvaluateSubTaskBlocker determines whether a dispatched Visor subtask is blocked waiting for user attention.
func EvaluateSubTaskBlocker(in SubTaskBlockerInput) BlockerState {
	now := in.NowUnix
	st := strings.ToLower(strings.TrimSpace(in.SubTaskStatus))
	if st == "" {
		st = strings.ToLower(strings.TrimSpace(in.TaskStatus))
	}
	if st == StatusDone || st == StatusCancelled || st == StatusTodo {
		return BlockerState{}
	}

	since := in.UpdatedAt
	if since <= 0 {
		since = in.CreatedAt
	}
	if since <= 0 {
		since = now
	}
	stallThreshold := in.StallThresholdSec
	if stallThreshold <= 0 {
		stallThreshold = DefaultStallThresholdSec
	}

	// Rule 1 (P0): Pending risky command / tool approval
	if in.HasPendingApproval || st == StatusWaitingApproval {
		aprSince := in.ApprovalCreatedAt
		if aprSince <= 0 {
			aprSince = since
		}
		detail := compactReasonSnippet(in.ApprovalCommand, 72)
		if detail == "" {
			detail = compactReasonSnippet(in.ApprovalDescription, 72)
		}
		reason := "高危操作等待你的授权审批"
		if detail != "" {
			reason = "等待授权执行：" + detail
		}
		return BlockerState{
			IsBlocked:       true,
			BlockedType:     BlockerWaitingApproval,
			BlockedPriority: BlockerPriorityP0,
			BlockedReason:   reason,
			ActionRequired:  "请确认风险后点击「允许」继续或「拒绝」中止",
			BlockedSince:    aprSince,
		}
	}

	// Rule 2 (P1): Planned task waiting for dispatch confirmation
	if st == StatusPendingConfirm || strings.EqualFold(strings.TrimSpace(in.TaskStatus), StatusPendingConfirm) {
		return BlockerState{
			IsBlocked:       true,
			BlockedType:     BlockerPendingConfirm,
			BlockedPriority: BlockerPriorityP1,
			BlockedReason:   "任务已规划完成，等待你确认后派发执行",
			ActionRequired:  "点击「立即派发」启动执行，或删除取消",
			BlockedSince:    since,
		}
	}

	// Rule 3 (P0/P1/P2): Blocked or Failed execution
	if st == StatusBlocked || st == StatusFailed {
		// Check if the summary explicitly asks for a decision or input before generic failure
		if bType, prio, reason, action, matched := matchTextPromptBlocker(in.Summary); matched {
			return BlockerState{
				IsBlocked:       true,
				BlockedType:     bType,
				BlockedPriority: prio,
				BlockedReason:   reason,
				ActionRequired:  action,
				BlockedSince:    since,
			}
		}
		bType, prio, reason, action := classifyErrorBlocker(in.Summary, st == StatusBlocked, in.AttemptCount)
		return BlockerState{
			IsBlocked:       true,
			BlockedType:     bType,
			BlockedPriority: prio,
			BlockedReason:   reason,
			ActionRequired:  action,
			BlockedSince:    since,
		}
	}

	// Rule 4 (P1): Running / dispatched task stalled without progress
	if st == StatusRunning || st == StatusDispatched {
		lastProg := in.LiveUpdatedAt
		if in.UpdatedAt > lastProg {
			lastProg = in.UpdatedAt
		}
		if lastProg <= 0 {
			lastProg = in.CreatedAt
		}
		if now > 0 && lastProg > 0 && (now-lastProg) >= stallThreshold {
			waitDesc := formatWaitMinutes(now - lastProg)
			reason := fmt.Sprintf("执行中但已 %s 无新输出或进展", waitDesc)
			if act := compactReasonSnippet(in.LiveActivity, 48); act != "" {
				reason = fmt.Sprintf("停留在「%s」已 %s 无进展", act, waitDesc)
			}
			return BlockerState{
				IsBlocked:       true,
				BlockedType:     BlockerStalled,
				BlockedPriority: BlockerPriorityP1,
				BlockedReason:   reason,
				ActionRequired:  "打开执行日志检查是否卡住，必要时取消并重试",
				BlockedSince:    lastProg,
			}
		}
		return BlockerState{}
	}

	// Rule 5 (P1): Queued task blocked by offline node or long queue wait
	if st == StatusQueued {
		if in.NodeOffline {
			nodeLabel := strings.TrimSpace(in.NodeName)
			if nodeLabel == "" {
				nodeLabel = "目标设备"
			}
			return BlockerState{
				IsBlocked:       true,
				BlockedType:     BlockerStalled,
				BlockedPriority: BlockerPriorityP1,
				BlockedReason:   fmt.Sprintf("%s 当前离线，任务排队阻塞中", nodeLabel),
				ActionRequired:  "请上线该设备以自动派发，或取消后改派其他在线设备",
				BlockedSince:    since,
			}
		}
		if now > 0 && since > 0 && (now-since) >= DefaultQueuedStallThresholdSec {
			return BlockerState{
				IsBlocked:       true,
				BlockedType:     BlockerStalled,
				BlockedPriority: BlockerPriorityP1,
				BlockedReason:   fmt.Sprintf("任务已排队 %s 仍未开始执行", formatWaitMinutes(now-since)),
				ActionRequired:  "检查目标节点连接状态，或点击进入详情重试派发",
				BlockedSince:    since,
			}
		}
		return BlockerState{}
	}

	// Rule 6 (P0/P1/P2): Pending review (may also surface an explicit decision/input request from agent output)
	if st == StatusPendingReview {
		if bType, prio, reason, action, matched := matchTextPromptBlocker(in.Summary); matched {
			return BlockerState{
				IsBlocked:       true,
				BlockedType:     bType,
				BlockedPriority: prio,
				BlockedReason:   reason,
				ActionRequired:  action,
				BlockedSince:    since,
			}
		}
		reason := "任务已出结果，等待你验收确认"
		if s := compactReasonSnippet(in.Summary, 72); s != "" {
			reason = "待验收：" + s
		}
		return BlockerState{
			IsBlocked:       true,
			BlockedType:     BlockerPendingReview,
			BlockedPriority: BlockerPriorityP2,
			BlockedReason:   reason,
			ActionRequired:  "查看产出结果，点击「验收通过」或「重做」",
			BlockedSince:    since,
		}
	}

	return BlockerState{}
}
