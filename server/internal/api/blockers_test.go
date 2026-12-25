package api_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
	_ "modernc.org/sqlite"
)

func putJSON(t *testing.T, url string, body any) *http.Response {
	t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPut, url, bytes.NewReader(b))
	if err != nil {
		t.Fatalf("new PUT %s: %v", url, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("PUT %s: %v", url, err)
	}
	return resp
}

func getBlockers(t *testing.T, baseURL string) model.BlockerListResponse {
	t.Helper()
	resp, err := http.Get(baseURL + "/api/blockers")
	if err != nil {
		t.Fatalf("GET /api/blockers: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/blockers status=%d", resp.StatusCode)
	}
	var out model.BlockerListResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode blockers: %v", err)
	}
	return out
}

func TestBlockerMigrationOnLegacySQLiteDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	legacyDDL := `
CREATE TABLE tasks (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	kind TEXT NOT NULL,
	executor_type TEXT NOT NULL DEFAULT '',
	agent_tool TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	requires_confirm INTEGER NOT NULL DEFAULT 0,
	source_label TEXT NOT NULL DEFAULT '灵镜 · 主控',
	due_at INTEGER,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE TABLE subtasks (
	id TEXT PRIMARY KEY,
	task_id TEXT NOT NULL,
	node_id TEXT NOT NULL,
	title TEXT NOT NULL,
	prompt TEXT NOT NULL,
	executor_type TEXT NOT NULL DEFAULT 'cli',
	agent_tool TEXT NOT NULL DEFAULT '',
	target_app TEXT NOT NULL DEFAULT '',
	working_dir TEXT NOT NULL DEFAULT '',
	use_worktree INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	latest_run_id TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
INSERT INTO tasks(id, title, description, kind, status, requires_confirm, created_at, updated_at)
VALUES ('task_legacy_1', '旧版待确认任务', '等待派发确认', 'single_agent', 'pending_confirm', 1, 1700000000, 1700000000);
INSERT INTO subtasks(id, task_id, node_id, title, prompt, status, summary, created_at, updated_at)
VALUES ('sub_legacy_1', 'task_legacy_1', 'node_1', '旧版子任务', 'check', 'pending_confirm', '', 1700000000, 1700000000);
`
	if _, err := rawDB.Exec(legacyDDL); err != nil {
		t.Fatalf("seed legacy schema: %v", err)
	}
	_ = rawDB.Close()

	// Re-open with db.Open -> should migrate seamlessly and backfill blocked fields
	store, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("db.Open migrated legacy db: %v", err)
	}
	defer store.Close()

	blockers, err := store.ListBlockers(1700003600)
	if err != nil {
		t.Fatalf("ListBlockers: %v", err)
	}
	if len(blockers) != 1 {
		t.Fatalf("expected 1 backfilled blocker from legacy db, got %d (%+v)", len(blockers), blockers)
	}
	if blockers[0].ID != "task_legacy_1" || blockers[0].WaitingOn != protocol.WaitingOnUserConfirm {
		t.Fatalf("unexpected migrated blocker: %+v", blockers[0])
	}
	if blockers[0].BlockedDurationSeconds != 3600 {
		t.Fatalf("expected 3600s duration, got %d", blockers[0].BlockedDurationSeconds)
	}
}

func TestBlockerEndToEndDetectionOrderingResolveAndNotificationSwitch(t *testing.T) {
	ts, store, h := setupTestServer(t)

	// Capture notifications deterministically instead of firing macOS banners during go test
	var (
		notifiedMu sync.Mutex
		notified   []string
	)
	nowMu := sync.Mutex{}
	curNow := time.Now()
	h.Notifier().SetClock(func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return curNow
	})
	h.Notifier().SetSendFunc(func(title, subtitle, message, groupID string) error {
		notifiedMu.Lock()
		defer notifiedMu.Unlock()
		notified = append(notified, groupID+"|"+title+"|"+subtitle+"|"+message)
		return nil
	})
	h.SetMaxRetriesBeforeBlocked(2)
	h.SetStallTimeout(1 * time.Second)

	// 1. Pair two nodes: one stays offline (external dependency), one connects over WS
	pc1, err := store.CreatePairCode(time.Minute)
	if err != nil {
		t.Fatalf("CreatePairCode 1: %v", err)
	}
	offlineNode, err := store.RedeemPairCode(model.PairNodeRequest{
		Code: pc1.Code, Name: "离线Mac", OS: "macos",
	})
	if err != nil {
		t.Fatalf("RedeemPairCode 1: %v", err)
	}

	pc2, err := store.CreatePairCode(time.Minute)
	if err != nil {
		t.Fatalf("CreatePairCode 2: %v", err)
	}
	onlineNode, err := store.RedeemPairCode(model.PairNodeRequest{
		Code: pc2.Code, Name: "在线Mac", OS: "macos",
	})
	if err != nil {
		t.Fatalf("RedeemPairCode 2: %v", err)
	}

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/node?token=" + onlineNode.Token
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial node ws: %v", err)
	}
	defer conn.Close()

	regPayload, _ := json.Marshal(protocol.NodeRegisterPayload{
		Name: onlineNode.Node.Name, OS: "macos", Arch: "arm64",
	})
	_ = conn.WriteJSON(protocol.WSEnvelope{
		Type: protocol.MsgNodeRegister, NodeID: onlineNode.NodeID, Payload: regPayload,
	})
	time.Sleep(80 * time.Millisecond)

	// 2. Scenario A: Pending user confirmation -> blocked (waiting_on = user_confirm)
	resp := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title:           "发布前核对",
		Description:     "请确认是否执行数据库迁移脚本",
		Kind:            protocol.TaskKindSingleAgent,
		WorkingDir:      "/tmp/proj-alpha",
		RequiresConfirm: true,
		NodeIDs:         []string{onlineNode.NodeID},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create confirm task status=%d", resp.StatusCode)
	}
	var confirmOut struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&confirmOut)
	resp.Body.Close()
	if !confirmOut.Task.Blocked || confirmOut.Task.WaitingOn != protocol.WaitingOnUserConfirm {
		t.Fatalf("expected confirm task blocked with user_confirm, got %+v", confirmOut.Task)
	}

	// 3. Scenario B: Offline node dispatch -> blocked (waiting_on = external_dependency)
	respOff := postJSON(t, ts.URL+"/api/v1/tasks", model.CreateTaskRequest{
		Title:           "离线节点构建",
		Description:     "在离线Mac上执行打包",
		Kind:            protocol.TaskKindSingleAgent,
		WorkingDir:      "/tmp/proj-beta",
		RequiresConfirm: false,
		NodeIDs:         []string{offlineNode.NodeID},
	})
	if respOff.StatusCode != http.StatusCreated {
		t.Fatalf("create offline task status=%d", respOff.StatusCode)
	}
	var offOut struct {
		Task model.Task `json:"task"`
	}
	_ = json.NewDecoder(respOff.Body).Decode(&offOut)
	respOff.Body.Close()
	if len(offOut.Task.SubTasks) != 1 || !offOut.Task.SubTasks[0].Blocked || offOut.Task.SubTasks[0].WaitingOn != protocol.WaitingOnExternalDependency {
		t.Fatalf("expected offline subtask blocked as external_dependency, got %+v", offOut.Task)
	}
	offlineSubID := offOut.Task.SubTasks[0].ID

	// 4. Scenario C: Approval request over WS -> blocked (waiting_on = user_approval)
	aprTask, err := store.CreateTask(model.CreateTaskRequest{
		Title:      "高危清理任务",
		Kind:       protocol.TaskKindSingleAgent,
		WorkingDir: "/tmp/proj-gamma",
		NodeIDs:    []string{onlineNode.NodeID},
	})
	if err != nil {
		t.Fatalf("CreateTask apr: %v", err)
	}
	aprSubID := aprTask.SubTasks[0].ID
	aprRun, _, err := store.CreateRun(aprSubID)
	if err != nil {
		t.Fatalf("CreateRun apr: %v", err)
	}
	aprPayload, _ := json.Marshal(protocol.ApprovalRequestPayload{
		ApprovalID:     "apr_test_1",
		TaskID:         aprTask.ID,
		SubTaskID:      aprSubID,
		RunID:          aprRun.ID,
		NodeID:         onlineNode.NodeID,
		ToolName:       "shell",
		Description:    "检测到递归删除命令",
		CommandPreview: "rm -rf /tmp/build-cache",
	})
	_ = conn.WriteJSON(protocol.WSEnvelope{
		Type: protocol.MsgApprovalRequest, NodeID: onlineNode.NodeID,
		TaskID: aprTask.ID, SubTaskID: aprSubID, RunID: aprRun.ID,
		Payload: aprPayload,
	})
	time.Sleep(120 * time.Millisecond)

	// 5. Scenario D: Retry exhaustion (2 consecutive generic failed runs) -> blocked (waiting_on = retry_exhausted)
	retryTask, err := store.CreateTask(model.CreateTaskRequest{
		Title:      "编译重试任务",
		Kind:       protocol.TaskKindSingleAgent,
		WorkingDir: "/tmp/proj-delta",
		NodeIDs:    []string{onlineNode.NodeID},
	})
	if err != nil {
		t.Fatalf("CreateTask retry: %v", err)
	}
	retrySubID := retryTask.SubTasks[0].ID
	for attempt := 1; attempt <= 2; attempt++ {
		run, _, rErr := store.CreateRun(retrySubID)
		if rErr != nil {
			t.Fatalf("CreateRun retry %d: %v", attempt, rErr)
		}
		cp, _ := json.Marshal(protocol.RunCompletedPayload{
			Status:   protocol.StatusFailed,
			ExitCode: 1,
			Summary:  "编译脚本退出码 1",
		})
		_ = conn.WriteJSON(protocol.WSEnvelope{
			Type: protocol.MsgRunCompleted, NodeID: onlineNode.NodeID,
			TaskID: retryTask.ID, SubTaskID: retrySubID, RunID: run.ID,
			Payload: cp,
		})
		time.Sleep(100 * time.Millisecond)
	}

	// 6. Scenario E: Prolonged no progress / heartbeat timeout -> blocked (waiting_on = heartbeat_timeout)
	stallTask, err := store.CreateTask(model.CreateTaskRequest{
		Title:      "长时间停滞任务",
		Kind:       protocol.TaskKindSingleAgent,
		WorkingDir: "/tmp/proj-omega",
		NodeIDs:    []string{onlineNode.NodeID},
	})
	if err != nil {
		t.Fatalf("CreateTask stall: %v", err)
	}
	stallSubID := stallTask.SubTasks[0].ID
	stallRun, _, err := store.CreateRun(stallSubID)
	if err != nil {
		t.Fatalf("CreateRun stall: %v", err)
	}
	_, _ = store.MarkRunStarted(stallRun.ID, stallSubID)
	// Exceed 1s test stall timeout without progress logs
	h.CheckStaleBlockedWork(model.NowUnix() + 1200)

	// Backdate blocked_since on aprSubID so we deterministically verify descending duration ordering
	oldSince := model.NowUnix() - 3600
	if _, _, err := store.MarkSubTaskBlocked(aprSubID, protocol.StatusWaitingApproval, "等待高危操作审批：rm -rf /tmp/build-cache", protocol.WaitingOnUserApproval, oldSince); err != nil {
		t.Fatalf("MarkSubTaskBlocked backdate: %v", err)
	}

	// 7. Verify GET /api/blockers contains all 5 blockers ordered by duration descending
	listResp := getBlockers(t, ts.URL)
	if listResp.Count != 5 || len(listResp.Blockers) != 5 {
		t.Fatalf("expected 5 active blockers, got %d: %+v", listResp.Count, listResp.Blockers)
	}
	// First item must be the 1-hour-old approval blocker
	if listResp.Blockers[0].ID != aprSubID {
		t.Fatalf("expected longest-blocked item (%s) first, got %s (dur=%d)", aprSubID, listResp.Blockers[0].ID, listResp.Blockers[0].BlockedDurationSeconds)
	}
	for i := 1; i < len(listResp.Blockers); i++ {
		if listResp.Blockers[i-1].BlockedDurationSeconds < listResp.Blockers[i].BlockedDurationSeconds {
			t.Fatalf("blockers not sorted by blocked_duration_seconds DESC at idx %d: %+v", i, listResp.Blockers)
		}
	}

	seenWaiting := map[string]bool{}
	for _, b := range listResp.Blockers {
		seenWaiting[b.WaitingOn] = true
		if b.ProjectName == "" || b.SessionTitle == "" || b.BlockedReason == "" || b.BlockedDurationText == "" || b.LastStepSummary == "" {
			t.Fatalf("blocker missing required display fields: %+v", b)
		}
	}
	for _, want := range []string{
		protocol.WaitingOnUserConfirm,
		protocol.WaitingOnUserApproval,
		protocol.WaitingOnExternalDependency,
		protocol.WaitingOnRetryExhausted,
		protocol.WaitingOnHeartbeatTimeout,
	} {
		if !seenWaiting[want] {
			t.Fatalf("missing expected waiting_on category %q in blockers: %+v", want, seenWaiting)
		}
	}

	// 8. Verify POST /api/blockers/{id}/resolve removes item from GET /api/blockers
	resResp := postJSON(t, ts.URL+"/api/blockers/"+offlineSubID+"/resolve", model.ResolveBlockerRequest{Note: "已人工检查并标记处理"})
	if resResp.StatusCode != http.StatusOK {
		t.Fatalf("resolve status=%d", resResp.StatusCode)
	}
	var resBody model.ResolveBlockerResponse
	_ = json.NewDecoder(resResp.Body).Decode(&resBody)
	resResp.Body.Close()
	if !resBody.OK || !resBody.Resolved || resBody.ID != offlineSubID {
		t.Fatalf("unexpected resolve response: %+v", resBody)
	}

	afterResolve := getBlockers(t, ts.URL)
	if afterResolve.Count != 4 {
		t.Fatalf("expected 4 blockers after resolving one, got %d", afterResolve.Count)
	}
	for _, b := range afterResolve.Blockers {
		if b.ID == offlineSubID {
			t.Fatalf("resolved blocker %s still present in GET /api/blockers", offlineSubID)
		}
	}

	// 9. Verify notification settings switch via GET/PUT /api/settings/notifications
	putResp := putJSON(t, ts.URL+"/api/settings/notifications", model.NotificationSettings{
		Enabled:         false,
		CooldownMinutes: 30,
	})
	if putResp.StatusCode != http.StatusOK {
		t.Fatalf("PUT settings status=%d", putResp.StatusCode)
	}
	var savedCfg model.NotificationSettings
	_ = json.NewDecoder(putResp.Body).Decode(&savedCfg)
	putResp.Body.Close()
	if savedCfg.Enabled != false || savedCfg.CooldownMinutes != 30 {
		t.Fatalf("unexpected saved notification settings: %+v", savedCfg)
	}

	// When disabled, SweepAndNotify must send 0 alerts
	notifiedMu.Lock()
	beforeCount := len(notified)
	notifiedMu.Unlock()
	if sent := h.Notifier().SweepAndNotify(); sent != 0 {
		t.Fatalf("expected 0 notifications when switch disabled, sent %d", sent)
	}
	notifiedMu.Lock()
	if len(notified) != beforeCount {
		t.Fatalf("unexpected notifications sent while disabled")
	}
	notifiedMu.Unlock()

	// Re-enable -> SweepAndNotify notifies remaining un-notified items; immediate re-sweep is deduped (0)
	putResp2 := putJSON(t, ts.URL+"/api/settings/notifications", model.NotificationSettings{
		Enabled:         true,
		CooldownMinutes: 30,
	})
	putResp2.Body.Close()
	_ = h.Notifier().SweepAndNotify()
	if dupSent := h.Notifier().SweepAndNotify(); dupSent != 0 {
		t.Fatalf("expected 0 duplicate notifications within 30m cooldown, got %d", dupSent)
	}

	// Advance clock by 31 minutes -> unresolved blockers may remind once again
	nowMu.Lock()
	curNow = curNow.Add(31 * time.Minute)
	nowMu.Unlock()
	if reSent := h.Notifier().SweepAndNotify(); reSent == 0 {
		t.Fatalf("expected unresolved blockers to re-notify after 30m cooldown")
	}
}
