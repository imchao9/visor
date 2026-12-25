package api_test

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestAttentionAggregationAndTaskBlockerEnrichment(t *testing.T) {
	ts, store, _ := setupTestServer(t)

	// Pair a node (stays offline since no WS connected -> triggers queued stall detection too)
	pc, err := store.CreatePairCode(5 * time.Minute)
	if err != nil {
		t.Fatalf("create pair code: %v", err)
	}
	paired, err := store.RedeemPairCode(model.PairNodeRequest{
		Code:         pc.Code,
		Name:         "MacBook-Pro",
		GroupName:    "dev",
		RoleTag:      "研发",
		OS:           "macos",
		Capabilities: []string{"macos"},
	})
	if err != nil {
		t.Fatalf("redeem pair code: %v", err)
	}
	node := paired.Node

	// 1. P0 missing_auth: failed task with 401 unauthorized summary
	tAuth, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "拉取生产配置",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		WorkingDir:   "/work/alpha-app",
		NodeIDs:      []string{node.ID},
	})
	if err != nil {
		t.Fatalf("create tAuth: %v", err)
	}
	rAuth, _, err := store.CreateRun(tAuth.SubTasks[0].ID)
	if err != nil {
		t.Fatalf("create run tAuth: %v", err)
	}
	if _, err := store.CompleteRun(rAuth.ID, tAuth.SubTasks[0].ID, protocol.StatusFailed, 1, "HTTP 401 Unauthorized: API key missing"); err != nil {
		t.Fatalf("complete run tAuth: %v", err)
	}

	// 2. P0 waiting_approval: subtask with pending approval
	tApr, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "执行数据库迁移",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorShell,
		WorkingDir:   "/work/beta-service",
		NodeIDs:      []string{node.ID},
	})
	if err != nil {
		t.Fatalf("create tApr: %v", err)
	}
	rApr, _, err := store.CreateRun(tApr.SubTasks[0].ID)
	if err != nil {
		t.Fatalf("create run tApr: %v", err)
	}
	if _, err := store.MarkRunStarted(rApr.ID, tApr.SubTasks[0].ID); err != nil {
		t.Fatalf("mark run started tApr: %v", err)
	}
	apr, err := store.CreateApproval(model.Approval{
		NodeID:         node.ID,
		TaskID:         tApr.ID,
		SubTaskID:      tApr.SubTasks[0].ID,
		RunID:          rApr.ID,
		ToolName:       "shell",
		CommandPreview: "rm -rf /tmp/old_migrations",
		Description:    "清理旧迁移缓存",
	})
	if err != nil {
		t.Fatalf("create approval: %v", err)
	}

	// 3. P1 retry_failed: subtask with 2 failed attempts
	tRetry, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "构建发布包",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		WorkingDir:   "/work/alpha-app",
		NodeIDs:      []string{node.ID},
	})
	if err != nil {
		t.Fatalf("create tRetry: %v", err)
	}
	r1, _, _ := store.CreateRun(tRetry.SubTasks[0].ID)
	_, _ = store.CompleteRun(r1.ID, tRetry.SubTasks[0].ID, protocol.StatusFailed, 1, "build failed attempt 1")
	r2, _, _ := store.CreateRun(tRetry.SubTasks[0].ID)
	_, _ = store.CompleteRun(r2.ID, tRetry.SubTasks[0].ID, protocol.StatusFailed, 1, "build failed attempt 2")

	// 4. P1 pending_confirm: task requiring user confirmation before dispatch
	tConfirm, err := store.CreateTask(model.CreateTaskRequest{
		Title:           "重构登录模块",
		Kind:            protocol.TaskKindSingleAgent,
		ExecutorType:    protocol.ExecutorCLI,
		WorkingDir:      "/work/gamma-web",
		NodeIDs:         []string{node.ID},
		RequiresConfirm: true,
	})
	if err != nil {
		t.Fatalf("create tConfirm: %v", err)
	}

	// 5. P2 pending_review: subtask finished awaiting user review
	tReview, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "补充单元测试",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		WorkingDir:   "/work/alpha-app",
		NodeIDs:      []string{node.ID},
	})
	if err != nil {
		t.Fatalf("create tReview: %v", err)
	}
	rRev, _, _ := store.CreateRun(tReview.SubTasks[0].ID)
	_, _ = store.CompleteRun(rRev.ID, tReview.SubTasks[0].ID, protocol.StatusPendingReview, 0, "新增 5 个单元测试且全部通过")

	// 6. Manual todo task (should NOT be flagged as blocked)
	_, err = store.CreateTask(model.CreateTaskRequest{
		Title: "普通个人待办",
		Kind:  protocol.TaskKindManual,
	})
	if err != nil {
		t.Fatalf("create manual task: %v", err)
	}

	// Verify GET /api/v1/tasks enriches blocker fields + attempt_count
	resp, err := http.Get(ts.URL + "/api/v1/tasks")
	if err != nil {
		t.Fatalf("GET /api/v1/tasks: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/tasks status=%d", resp.StatusCode)
	}
	var tasksResp struct {
		Tasks []model.Task `json:"tasks"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tasksResp); err != nil {
		t.Fatalf("decode tasks: %v", err)
	}
	byID := make(map[string]model.Task)
	for _, tk := range tasksResp.Tasks {
		byID[tk.ID] = tk
	}
	if !byID[tAuth.ID].IsBlocked || byID[tAuth.ID].BlockedPriority != protocol.BlockerPriorityP0 || byID[tAuth.ID].BlockedType != protocol.BlockerMissingAuth {
		t.Fatalf("expected tAuth P0 missing_auth, got %+v", byID[tAuth.ID])
	}
	if !byID[tRetry.ID].IsBlocked || byID[tRetry.ID].BlockedPriority != protocol.BlockerPriorityP1 || byID[tRetry.ID].BlockedType != protocol.BlockerRetryFailed {
		t.Fatalf("expected tRetry P1 retry_failed, got %+v", byID[tRetry.ID])
	}
	if len(byID[tRetry.ID].SubTasks) != 1 || byID[tRetry.ID].SubTasks[0].AttemptCount != 2 {
		t.Fatalf("expected attempt_count=2 on tRetry subtask, got %+v", byID[tRetry.ID].SubTasks)
	}
	if !byID[tConfirm.ID].IsBlocked || byID[tConfirm.ID].BlockedType != protocol.BlockerPendingConfirm {
		t.Fatalf("expected tConfirm P1 pending_confirm, got %+v", byID[tConfirm.ID])
	}
	if !byID[tReview.ID].IsBlocked || byID[tReview.ID].BlockedPriority != protocol.BlockerPriorityP2 || byID[tReview.ID].BlockedType != protocol.BlockerPendingReview {
		t.Fatalf("expected tReview P2 pending_review, got %+v", byID[tReview.ID])
	}

	// Verify GET /api/v1/attention aggregates and sorts by Priority -> Project -> Longest Wait
	attResp, err := http.Get(ts.URL + "/api/v1/attention")
	if err != nil {
		t.Fatalf("GET /api/v1/attention: %v", err)
	}
	defer attResp.Body.Close()
	if attResp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/v1/attention status=%d", attResp.StatusCode)
	}
	var att struct {
		Items  []protocol.AttentionItem `json:"items"`
		Counts struct {
			Total int `json:"total"`
			P0    int `json:"p0"`
			P1    int `json:"p1"`
			P2    int `json:"p2"`
		} `json:"counts"`
		GeneratedAt int64 `json:"generated_at"`
	}
	if err := json.NewDecoder(attResp.Body).Decode(&att); err != nil {
		t.Fatalf("decode attention: %v", err)
	}

	if att.Counts.Total != 5 || att.Counts.P0 != 2 || att.Counts.P1 != 2 || att.Counts.P2 != 1 {
		t.Fatalf("unexpected attention counts: %+v (items=%+v)", att.Counts, att.Items)
	}
	if att.GeneratedAt <= 0 {
		t.Fatalf("expected generated_at > 0")
	}

	// Verify ordering: P0s first (alpha-app before beta-service), then P1s (alpha-app before gamma-web), then P2
	wantOrder := []struct {
		taskID string
		prio   string
		bType  string
	}{
		{tAuth.ID, protocol.BlockerPriorityP0, protocol.BlockerMissingAuth},
		{tApr.ID, protocol.BlockerPriorityP0, protocol.BlockerWaitingApproval},
		{tRetry.ID, protocol.BlockerPriorityP1, protocol.BlockerRetryFailed},
		{tConfirm.ID, protocol.BlockerPriorityP1, protocol.BlockerPendingConfirm},
		{tReview.ID, protocol.BlockerPriorityP2, protocol.BlockerPendingReview},
	}
	for i, w := range wantOrder {
		got := att.Items[i]
		if got.TaskID != w.taskID || got.BlockedPriority != w.prio || got.BlockedType != w.bType {
			t.Fatalf("item[%d] mismatch: want (%s,%s,%s), got (%s,%s,%s) reason=%q",
				i, w.taskID, w.prio, w.bType, got.TaskID, got.BlockedPriority, got.BlockedType, got.BlockedReason)
		}
		if got.ActionRequired == "" || got.BlockedReason == "" || got.BlockedSince <= 0 {
			t.Fatalf("item[%d] missing required blocker metadata: %+v", i, got)
		}
	}
	// Approval ID must be linked onto the waiting_approval item (and not duplicated as orphan)
	if att.Items[1].ApprovalID != apr.ID {
		t.Fatalf("expected approval_id=%q on waiting_approval item, got %q", apr.ID, att.Items[1].ApprovalID)
	}
}
