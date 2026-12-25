package protocol

import "testing"

func TestEvaluateLocalAgentBlocker_RulesAndGuards(t *testing.T) {
	now := int64(1_800_000_000)

	// 1. Explicit ask_question tool call -> P0 need_decision
	b1 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:                 "antigravity",
		Status:                "running",
		NowUnix:               now,
		UpdatedAt:             now - 30,
		HasPendingAskQuestion: true,
		PendingQuestionText:   "是否采用 SQLite 还是 PostgreSQL 存储？",
	})
	if !b1.IsBlocked || b1.BlockedPriority != BlockerPriorityP0 || b1.BlockedType != BlockerNeedDecision {
		t.Fatalf("expected P0 need_decision for ask_question, got %+v", b1)
	}
	if b1.ActionRequired == "" || b1.BlockedSince != now-30 {
		t.Fatalf("expected action_required and blocked_since, got %+v", b1)
	}

	// 2. Plan artifact awaiting user Proceed confirmation -> P0 need_decision
	b2 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:                  "antigravity",
		Status:                 "idle",
		NowUnix:                now,
		UpdatedAt:              now - 120,
		HasPendingPlanFeedback: true,
		PendingPlanSummary:     "重构认证中间件实现方案",
	})
	if !b2.IsBlocked || b2.BlockedPriority != BlockerPriorityP0 || b2.BlockedType != BlockerNeedDecision {
		t.Fatalf("expected P0 need_decision for plan feedback, got %+v", b2)
	}

	// 3. Unresolved auth error -> P0 missing_auth
	b3 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:           "antigravity",
		Status:          "idle",
		NowUnix:         now,
		UpdatedAt:       now - 90,
		UnresolvedError: "HTTP 401 Unauthorized: invalid API key for upstream service",
	})
	if !b3.IsBlocked || b3.BlockedPriority != BlockerPriorityP0 || b3.BlockedType != BlockerMissingAuth {
		t.Fatalf("expected P0 missing_auth for 401 error, got %+v", b3)
	}

	// 4. Aborted turn / repeated error -> P1 retry_failed
	b4 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:             "codex",
		Status:            "idle",
		NowUnix:           now,
		UpdatedAt:         now - 200,
		TurnAborted:       true,
		ConsecutiveErrors: 2,
		UnresolvedError:   "go test failed: connection refused",
	})
	if !b4.IsBlocked || b4.BlockedPriority != BlockerPriorityP1 || b4.BlockedType != BlockerRetryFailed {
		t.Fatalf("expected P1 retry_failed for aborted/repeated error, got %+v", b4)
	}

	// 5. Recent agent reply asking user to provide info -> P1 waiting_input
	b5 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:          "claude",
		Status:         "idle",
		NowUnix:        now,
		UpdatedAt:      now - 180,
		LastAgentReply: "已经定位到接口地址，请提供测试环境的账号或手动完成登录验证后告诉我继续。",
	})
	if !b5.IsBlocked || b5.BlockedPriority != BlockerPriorityP1 || b5.BlockedType != BlockerWaitingInput {
		t.Fatalf("expected P1 waiting_input for user input prompt, got %+v", b5)
	}

	// 6. Running session stalled > 5 min -> P1 stalled
	b6 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:          "antigravity",
		Status:         "running",
		NowUnix:        now,
		UpdatedAt:      now - 420,
		LastActivityAt: now - 420,
	})
	if !b6.IsBlocked || b6.BlockedPriority != BlockerPriorityP1 || b6.BlockedType != BlockerStalled {
		t.Fatalf("expected P1 stalled for 7min silent running session, got %+v", b6)
	}

	// 7. Guard: normal completed idle session mentioning "API key" inside code block MUST NOT trigger blocker
	b7 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:          "antigravity",
		Status:         "idle",
		NowUnix:        now,
		UpdatedAt:      now - 100,
		LastAgentReply: "已完成认证模块修复并跑通全部单元测试。\n```go\nif apiKey == \"\" { return errors.New(\"401 Unauthorized: missing API key\") }\n```\n所有改动已验证通过。",
	})
	if b7.IsBlocked {
		t.Fatalf("expected completed session with code snippet NOT to be blocked, got %+v", b7)
	}

	// 8. Guard: old idle session (>24h ago) with question should NOT pollute attention list
	b8 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:          "codex",
		Status:         "idle",
		NowUnix:        now,
		UpdatedAt:      now - 2*86400,
		LastAgentReply: "请选择方案 A 还是方案 B？",
	})
	if b8.IsBlocked {
		t.Fatalf("expected stale >24h idle session NOT to be blocked, got %+v", b8)
	}

	// 9. Guard: benign turn_aborted ("interrupted" / "cancelled") MUST NOT be flagged as blocked
	b9 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:             "codex",
		Status:            "idle",
		NowUnix:           now,
		UpdatedAt:         now - 120,
		TurnAborted:       true,
		ConsecutiveErrors: 1,
		UnresolvedError:   "interrupted",
	})
	if b9.IsBlocked {
		t.Fatalf("expected benign interrupted abort NOT to be blocked, got %+v", b9)
	}

	// 10. Guard: scheduled automation (cron) tasks do not require intervention for aborts/questions/stalls
	b10 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:                 "codex",
		Status:                "idle",
		NowUnix:               now,
		UpdatedAt:             now - 120,
		IsScheduledAutomation: true,
		TurnAborted:           true,
		ConsecutiveErrors:     2,
		UnresolvedError:       "network timeout",
		LastAgentReply:        "请选择方案 A 或 B？",
	})
	if b10.IsBlocked {
		t.Fatalf("expected scheduled automation non-auth abort/prompt NOT to be blocked, got %+v", b10)
	}

	// 11. Scheduled automation with explicit 401 auth failure STILL escalates as P0 missing_auth
	b11 := EvaluateLocalAgentBlocker(LocalAgentBlockerInput{
		Agent:                 "codex",
		Status:                "idle",
		NowUnix:               now,
		UpdatedAt:             now - 120,
		IsScheduledAutomation: true,
		UnresolvedError:       "401 Unauthorized: token expired",
	})
	if !b11.IsBlocked || b11.BlockedPriority != BlockerPriorityP0 || b11.BlockedType != BlockerMissingAuth {
		t.Fatalf("expected P0 missing_auth for scheduled automation auth failure, got %+v", b11)
	}
}

func TestEvaluateSubTaskBlocker_PrioritiesAndCases(t *testing.T) {
	now := int64(1_800_000_000)

	// 1. Waiting approval -> P0 waiting_approval
	a1 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus:      StatusWaitingApproval,
		HasPendingApproval: true,
		ApprovalCommand:    "rm -rf /tmp/build-cache",
		ApprovalCreatedAt:  now - 45,
		NowUnix:            now,
	})
	if !a1.IsBlocked || a1.BlockedPriority != BlockerPriorityP0 || a1.BlockedType != BlockerWaitingApproval {
		t.Fatalf("expected P0 waiting_approval, got %+v", a1)
	}

	// 2. Failed with missing permission/key -> P0 missing_auth
	a2 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus: StatusFailed,
		Summary:       "执行失败 (exit=1)：项目目录校验失败: working directory escapes allowed workspace roots",
		AttemptCount:  1,
		UpdatedAt:     now - 60,
		NowUnix:       now,
	})
	if !a2.IsBlocked || a2.BlockedPriority != BlockerPriorityP0 || a2.BlockedType != BlockerMissingAuth {
		t.Fatalf("expected P0 missing_auth, got %+v", a2)
	}

	// 3. Failed after >=2 attempts -> P1 retry_failed
	a3 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus: StatusFailed,
		Summary:       "执行失败 (exit=1)：编译超时",
		AttemptCount:  3,
		UpdatedAt:     now - 90,
		NowUnix:       now,
	})
	if !a3.IsBlocked || a3.BlockedPriority != BlockerPriorityP1 || a3.BlockedType != BlockerRetryFailed {
		t.Fatalf("expected P1 retry_failed, got %+v", a3)
	}

	// 4. First-time failure -> P2 execution_failed
	a4 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus: StatusFailed,
		Summary:       "执行失败 (exit=1)：单元测试未通过",
		AttemptCount:  1,
		UpdatedAt:     now - 30,
		NowUnix:       now,
	})
	if !a4.IsBlocked || a4.BlockedPriority != BlockerPriorityP2 || a4.BlockedType != BlockerExecutionFailed {
		t.Fatalf("expected P2 execution_failed, got %+v", a4)
	}

	// 5. Running task stalled > 5 min -> P1 stalled
	a5 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus: StatusRunning,
		LiveActivity:  "执行命令 · go test ./...",
		LiveUpdatedAt: now - 360,
		UpdatedAt:     now - 400,
		NowUnix:       now,
	})
	if !a5.IsBlocked || a5.BlockedPriority != BlockerPriorityP1 || a5.BlockedType != BlockerStalled {
		t.Fatalf("expected P1 stalled, got %+v", a5)
	}

	// 6. Queued task on offline node -> P1 stalled
	a6 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus: StatusQueued,
		NodeName:      "测试Mac",
		NodeOffline:   true,
		UpdatedAt:     now - 20,
		NowUnix:       now,
	})
	if !a6.IsBlocked || a6.BlockedPriority != BlockerPriorityP1 || a6.BlockedType != BlockerStalled {
		t.Fatalf("expected P1 stalled for offline queued node, got %+v", a6)
	}

	// 7. Pending confirm -> P1 pending_confirm
	a7 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		TaskStatus:    StatusPendingConfirm,
		SubTaskStatus: StatusPendingConfirm,
		UpdatedAt:     now - 10,
		NowUnix:       now,
	})
	if !a7.IsBlocked || a7.BlockedPriority != BlockerPriorityP1 || a7.BlockedType != BlockerPendingConfirm {
		t.Fatalf("expected P1 pending_confirm, got %+v", a7)
	}

	// 8. Pending review -> P2 pending_review (or P0 need_decision if summary asks user to pick)
	a8 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus: StatusPendingReview,
		Summary:       "已完成代码修改并通过测试",
		UpdatedAt:     now - 50,
		NowUnix:       now,
	})
	if !a8.IsBlocked || a8.BlockedPriority != BlockerPriorityP2 || a8.BlockedType != BlockerPendingReview {
		t.Fatalf("expected P2 pending_review, got %+v", a8)
	}

	// 9. Done task -> not blocked
	a9 := EvaluateSubTaskBlocker(SubTaskBlockerInput{
		SubTaskStatus: StatusDone,
		Summary:       "请选择方案 A",
		UpdatedAt:     now - 5,
		NowUnix:       now,
	})
	if a9.IsBlocked {
		t.Fatalf("expected done task not blocked, got %+v", a9)
	}

	// 10. PickHigherPriorityBlocker picks P0 over P1 over P2
	best := PickHigherPriorityBlocker(a8, PickHigherPriorityBlocker(a3, a1))
	if best.BlockedPriority != BlockerPriorityP0 || best.BlockedType != BlockerWaitingApproval {
		t.Fatalf("expected P0 waiting_approval to win, got %+v", best)
	}
}
