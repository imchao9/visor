package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestReconcileOrphanedRunsAndCountActive(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	pc, err := store.CreatePairCode(5 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := store.RedeemPairCode(model.PairNodeRequest{
		Code: pc.Code,
		Name: "主力Mac",
	})
	if err != nil {
		t.Fatal(err)
	}

	task, err := store.CreateTask(model.CreateTaskRequest{
		Title: "测试孤儿任务",
		Kind:  "multi_split",
		SubTasks: []model.CreateSubTaskInput{
			{NodeID: paired.NodeID, Title: "子任务1", Prompt: "echo 1"},
			{NodeID: paired.NodeID, Title: "子任务2", Prompt: "echo 2"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	run1, _, err := store.CreateRun(task.SubTasks[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.MarkRunStarted(run1.ID, task.SubTasks[0].ID); err != nil {
		t.Fatal(err)
	}
	run2, _, err := store.CreateRun(task.SubTasks[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.MarkRunStarted(run2.ID, task.SubTasks[1].ID); err != nil {
		t.Fatal(err)
	}

	cnt, _, _ := store.CountActiveRunsByNode(paired.NodeID)
	if cnt != 2 {
		t.Fatalf("expected 2 active runs, got %d", cnt)
	}

	// Reconnect reporting only run2 active -> run1 should be reconciled to failed, run2 stays running
	orphans, err := store.ReconcileOrphanedRuns(paired.NodeID, []string{run2.ID}, model.NowUnix()+10)
	if err != nil {
		t.Fatal(err)
	}
	if len(orphans) != 1 || orphans[0].ID != task.SubTasks[0].ID || orphans[0].Status != protocol.StatusFailed {
		t.Fatalf("expected subtask 1 reconciled as failed, got %+v", orphans)
	}

	cnt, remSub, _ := store.CountActiveRunsByNode(paired.NodeID)
	if cnt != 1 || remSub != task.SubTasks[1].ID {
		t.Fatalf("expected 1 remaining active run (%s), got cnt=%d sub=%s", task.SubTasks[1].ID, cnt, remSub)
	}
}

func TestCreateTaskPersistsCleanTitleAndBackfillsLegacyRows(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "clean_title.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	pc, err := store.CreatePairCode(5 * time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	paired, err := store.RedeemPairCode(model.PairNodeRequest{
		Code: pc.Code,
		Name: "主力Mac",
	})
	if err != nil {
		t.Fatal(err)
	}

	task, err := store.CreateTask(model.CreateTaskRequest{
		Title:       "在项目 /Users/demo/projects/Visor 中完成一项功能扩展：为 App 增加「助理（Assistant）」和「导师（Mentor）」两个能力。",
		Description: "在项目 /Users/demo/projects/Visor 中完成一项功能扩展：为 App 增加「助理（Assistant）」和「导师（Mentor）」两个能力。",
		Kind:        protocol.TaskKindSingleAgent,
		WorkingDir:  "/Users/demo/projects/Visor",
		SubTasks: []model.CreateSubTaskInput{
			{
				NodeID:     paired.NodeID,
				Title:      "扩展助理与导师",
				Prompt:     "test",
				WorkingDir: "/Users/demo/projects/Visor",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if task.CleanTitle != "为 App 增加「助理」和「导师」两个能力" {
		t.Fatalf("unexpected persisted CleanTitle: %q", task.CleanTitle)
	}
	if task.ProjectName != "Visor" || task.ProjectPath != "/Users/demo/projects/Visor" {
		t.Fatalf("unexpected project metadata: name=%q path=%q", task.ProjectName, task.ProjectPath)
	}

	// Simulate legacy DB row with empty clean_title -> ListTasks must backfill cleanly
	if _, err := store.db.Exec(`UPDATE tasks SET clean_title = '' WHERE id = ?`, task.ID); err != nil {
		t.Fatal(err)
	}
	list, err := store.ListTasks("all", "all")
	if err != nil || len(list) != 1 {
		t.Fatalf("ListTasks failed: len=%d err=%v", len(list), err)
	}
	if list[0].CleanTitle != "为 App 增加「助理」和「导师」两个能力" {
		t.Fatalf("legacy row CleanTitle backfill failed: got %q", list[0].CleanTitle)
	}
}

func TestBrainSettingsDecoupledVisionAndLegacyPreserve(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "brain_vision.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// 1. Save main text brain + dedicated Vision provider
	saved, err := store.SaveBrainSettings(model.BrainSettings{
		BaseURL:        "https://api.deepseek.com/v1",
		APIKey:         "sk-main-text",
		Model:          "deepseek-chat",
		VisionBaseURL:  "https://generativelanguage.googleapis.com/v1beta/openai",
		VisionAPIKey:   "sk-vision-only",
		VisionModel:    "gemini-2.5-flash",
		VisionMaxSteps: 24,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !saved.HasAPIKey || !saved.HasVisionAPIKey || saved.VisionMaxSteps != 24 {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}

	vURL, vKey, vModel, vSteps, dedicated := saved.EffectiveVision()
	if !dedicated || vURL != "https://generativelanguage.googleapis.com/v1beta/openai" || vKey != "sk-vision-only" || vModel != "gemini-2.5-flash" || vSteps != 24 {
		t.Fatalf("unexpected EffectiveVision: url=%q key=%q model=%q steps=%d dedicated=%v", vURL, vKey, vModel, vSteps, dedicated)
	}

	// 2. Older client updating only main BaseURL/Model must NOT wipe dedicated vision settings
	afterLegacy, err := store.SaveBrainSettings(model.BrainSettings{
		BaseURL: "https://api.deepseek.com/v1",
		Model:   "deepseek-reasoner",
	})
	if err != nil {
		t.Fatal(err)
	}
	if afterLegacy.VisionBaseURL != "https://generativelanguage.googleapis.com/v1beta/openai" || afterLegacy.VisionAPIKey != "sk-vision-only" || afterLegacy.VisionMaxSteps != 24 {
		t.Fatalf("legacy client save unexpectedly clobbered vision config: %+v", afterLegacy)
	}

	// 3. Explicit clear flags fall back cleanly to main controller credentials, and step ceiling clamps to 30
	cleared, err := store.SaveBrainSettings(model.BrainSettings{
		ClearVisionBaseURL: true,
		ClearVisionAPIKey:  true,
		VisionMaxSteps:     99,
	})
	if err != nil {
		t.Fatal(err)
	}
	vURL, vKey, _, vSteps, dedicated = cleared.EffectiveVision()
	if dedicated || vURL != "https://api.deepseek.com/v1" || vKey != "sk-main-text" || vSteps != 30 {
		t.Fatalf("expected fallback to main creds and clamped 30 steps, got url=%q key=%q steps=%d dedicated=%v", vURL, vKey, vSteps, dedicated)
	}
}

func TestScreenshotPolicyPersistenceRetentionAndLegacyCompat(t *testing.T) {
	tmp := t.TempDir()
	store, err := Open(filepath.Join(tmp, "policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Default tiered policy
	def := store.GetScreenshotPolicy()
	if def.ResolveRule(protocol.ExecutorComputerUse).Mode != protocol.ScreenshotModeEveryStep {
		t.Fatalf("expected computer_use every_step default")
	}
	if def.ResolveRule(protocol.ExecutorCLI).Enabled {
		t.Fatalf("expected cli silent default")
	}

	// Update policy
	updated := def
	cliRule := updated.Rules[protocol.ExecutorCLI]
	cliRule.CaptureOnFinal = true
	cliRule.RetentionHours = 24
	updated.Rules[protocol.ExecutorCLI] = cliRule
	saved, err := store.SaveScreenshotPolicy(updated)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Version <= def.Version || !saved.ResolveRule(protocol.ExecutorCLI).CaptureOnFinal {
		t.Fatalf("policy save did not persist: %+v", saved)
	}

	// Create node + task + run + session binding + artifacts (1 expired, 1 legacy non-expiring)
	pc, _ := store.CreatePairCode(5 * time.Minute)
	paired, _ := store.RedeemPairCode(model.PairNodeRequest{Code: pc.Code, Name: "Mac"})
	task, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "执行 CLI 任务",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		NodeIDs:      []string{paired.NodeID},
	})
	if err != nil {
		t.Fatal(err)
	}
	subID := task.SubTasks[0].ID

	// Session binding
	bound, err := store.UpdateSubTaskSession(subID, "proj-visor", "conv-uuid-123")
	if err != nil {
		t.Fatal(err)
	}
	if bound.ProjectID != "proj-visor" || bound.ConversationID != "conv-uuid-123" {
		t.Fatalf("unexpected bound session: %+v", bound)
	}

	// Run 1: no artifacts -> should compute clear CLI silent no_screenshot_reason
	run1, _, err := store.CreateRun(subID)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate legacy DB row with empty executor_type / screenshot_policy_json
	if _, err := store.db.Exec(`UPDATE runs SET executor_type = '', screenshot_policy_json = '' WHERE id = ?`, run1.ID); err != nil {
		t.Fatal(err)
	}
	runs, err := store.ListRunsBySubTask(subID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ListRunsBySubTask failed: len=%d err=%v", len(runs), err)
	}
	if runs[0].ExecutorType != protocol.ExecutorCLI || !strings.Contains(runs[0].NoScreenshotReason, "命令行静默模式") {
		t.Fatalf("legacy compat fallback failed: exec=%q reason=%q", runs[0].ExecutorType, runs[0].NoScreenshotReason)
	}

	// Retention cleanup test: expired artifact removed from disk & marked expired; legacy ExpiresAt=0 kept
	artDir := filepath.Join(tmp, "artifacts")
	runDir := filepath.Join(artDir, "runs", run1.ID)
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		t.Fatal(err)
	}
	expFile := filepath.Join(runDir, "old.jpg")
	legFile := filepath.Join(runDir, "legacy.jpg")
	_ = os.WriteFile(expFile, []byte("old"), 0o644)
	_ = os.WriteFile(legFile, []byte("legacy"), 0o644)

	now := model.NowUnix()
	_ = store.AddRunArtifact(run1.ID, model.Artifact{
		Name: "old.jpg", MimeType: "image/jpeg", URL: "/artifacts/runs/" + run1.ID + "/old.jpg",
		Kind: protocol.ArtifactKindScreenshot, CapturedAt: now - 7200, ExpiresAt: now - 10,
	})
	_ = store.AddRunArtifact(run1.ID, model.Artifact{
		Name: "legacy.jpg", MimeType: "image/jpeg", URL: "/artifacts/runs/" + run1.ID + "/legacy.jpg",
	})

	cleaned, err := store.CleanupExpiredRunArtifacts(artDir, now)
	if err != nil || cleaned != 1 {
		t.Fatalf("expected 1 expired artifact cleaned, got %d err=%v", cleaned, err)
	}
	if _, err := os.Stat(expFile); !os.IsNotExist(err) {
		t.Fatalf("expected expired file removed from disk")
	}
	if _, err := os.Stat(legFile); err != nil {
		t.Fatalf("expected legacy file preserved on disk: %v", err)
	}
}

func TestCreateTaskDoesNotInheritRejectedOrForcedSession(t *testing.T) {
	store, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	node, err := store.CreateNodeDirect(model.Node{ID: "node", Name: "Mac"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(model.CreateTaskRequest{
		Title: "登录回归", ConversationID: "codex_parent",
		SubTasks: []model.CreateSubTaskInput{
			{NodeID: node.ID, Title: "rejected", SessionReuse: &protocol.SessionReuseDecision{Mode: protocol.SessionModeNew}},
			{NodeID: node.ID, Title: "forced", ConversationID: "codex_explicit", ForceNewSession: true},
			{NodeID: node.ID, Title: "legacy"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range task.SubTasks {
		want := ""
		if st.Title == "legacy" {
			want = "codex_parent"
		}
		if st.ConversationID != want {
			t.Fatalf("subtask %q inherited %q, want %q", st.Title, st.ConversationID, want)
		}
	}
}
