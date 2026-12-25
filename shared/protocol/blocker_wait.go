package protocol

import "strings"

func compactBlockerText(s string, maxRunes int) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	parts := make([]string, 0, len(lines))
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" {
			parts = append(parts, t)
		}
	}
	joined := strings.TrimSpace(strings.Join(parts, " "))
	if maxRunes <= 0 {
		return joined
	}
	rs := []rune(joined)
	if len(rs) <= maxRunes {
		return joined
	}
	return strings.TrimSpace(string(rs[:maxRunes])) + "…"
}

// ClassifyBlockerFromExecution inspects an execution outcome (status, exitCode, summary, logTail)
// to automatically identify real blocking conditions across the agent execution chain.
func ClassifyBlockerFromExecution(status string, exitCode int, summary string, logTail string) (blocked bool, waitingOn string, reason string) {
	st := strings.TrimSpace(strings.ToLower(status))
	cleanSum := compactBlockerText(summary, 160)
	combined := strings.ToLower(summary + "\n" + logTail)

	switch st {
	case StatusWaitingApproval:
		if cleanSum == "" {
			cleanSum = "高危操作或敏感权限等待用户授权确认"
		}
		return true, WaitingOnUserApproval, cleanSum
	case StatusPendingConfirm:
		if cleanSum == "" {
			cleanSum = "任务已规划完成，等待用户确认派发"
		}
		return true, WaitingOnUserConfirm, cleanSum
	case StatusDone, StatusCancelled, StatusPendingReview:
		return false, "", ""
	}

	// 1. Retry exhaustion signals
	retrySignals := []string{
		"重试仍失败",
		"重试耗尽",
		"retries exhausted",
		"max retries",
		"too many failed attempts",
	}
	if containsAnyFoldWait(combined, retrySignals) {
		r := cleanSum
		if r == "" {
			r = "多次重试均执行失败，等待人工排查处理"
		}
		return true, WaitingOnRetryExhausted, r
	}

	// 2. Timeout / stall / heartbeat loss patterns
	timeoutSignals := []string{
		"超时保护",
		"长时间无新输出",
		"长时间无响应",
		"心跳超时",
		"heartbeat timeout",
		"idle_timeout",
		"bg_stall",
		"context deadline exceeded",
		"deadline exceeded",
		"timed out waiting",
	}
	if exitCode == 124 || containsAnyFoldWait(combined, timeoutSignals) {
		r := cleanSum
		if r == "" {
			r = "任务长时间无新进展或执行超时，需要人工介入检查"
		}
		return true, WaitingOnHeartbeatTimeout, r
	}

	// 2. Permission / approval / user confirmation prompts
	approvalSignals := []string{
		"permission that headless mode cannot prompt for",
		"高危操作未获主控批准",
		"审批超时",
		"approval timed out",
		"waiting for user approval",
		"requires user approval",
		"requires approval",
		"等待用户授权",
		"等待审批",
		"等待授权",
		"需要授权",
		"permission denied",
		"operation not permitted",
		"need_accessibility",
		"屏幕录制权限",
		"辅助功能权限",
	}
	if containsAnyFoldWait(combined, approvalSignals) {
		r := cleanSum
		if r == "" {
			r = "执行过程需要额外权限或用户授权"
		}
		return true, WaitingOnUserApproval, r
	}

	// 3. Explicit user confirmation / interactive input needed
	userInputSignals := []string{
		"waiting for user confirmation",
		"waiting for user input",
		"awaiting user confirmation",
		"please confirm",
		"等待用户确认",
		"需要你确认",
		"请确认后",
		"请提供",
		"请补充",
		"等待人工确认",
		"proceed? [y/n]",
	}
	if containsAnyFoldWait(combined, userInputSignals) {
		r := cleanSum
		if r == "" {
			r = "会话正在等待你的确认或补充信息"
		}
		return true, WaitingOnUserInput, r
	}

	// 4. External dependency / auth / quota / network / environment blockers
	externalSignals := []string{
		"not logged in",
		"please log in",
		"login required",
		"authentication failed",
		"authentication required",
		"unauthorized",
		"invalid api key",
		"missing api key",
		"quota exceeded",
		"credit balance",
		"payment is past due",
		"rate limit",
		"too many requests",
		"connection refused",
		"econnrefused",
		"no such host",
		"network is unreachable",
		"i/o timeout",
		"dial tcp",
		"captcha",
		"two-factor",
		"2fa",
		"验证码",
		"扫码登录",
		"请先登录",
		"未配置",
		"缺少环境变量",
		"等待外部",
		"外部依赖",
		"依赖服务不可用",
		"项目目录校验失败",
		"escapes allowed workspace",
		"目标节点当前离线",
		"node is offline",
	}
	if containsAnyFoldWait(combined, externalSignals) {
		r := cleanSum
		if r == "" {
			r = "缺少外部依赖、凭证或目标服务不可达"
		}
		return true, WaitingOnExternalDependency, r
	}

	// 5. Explicit StatusBlocked fallback
	if st == StatusBlocked {
		r := cleanSum
		if r == "" {
			r = "任务处于阻塞状态，等待你处理"
		}
		return true, WaitingOnExternalDependency, r
	}

	return false, "", ""
}

func containsAnyFoldWait(haystackLower string, needles []string) bool {
	for _, n := range needles {
		if n != "" && strings.Contains(haystackLower, strings.ToLower(n)) {
			return true
		}
	}
	return false
}
