package macos

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestAgyHookInstallPreservesBundlesAndStdout(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "hooks.json")
	script := filepath.Join(dir, "hook's test.sh")
	original := []byte(`{"lcu":{"custom":[{"field":"<kept>"}]},"another":[1,null,false]}`)
	if err := os.WriteFile(config, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := InstallAgyHooks(config, script, filepath.Join(dir, "missing.env")); err != nil {
		t.Fatal(err)
	}
	file, err := os.Stat(config)
	if err != nil || file.Mode().Perm() != 0o600 {
		t.Fatalf("unsafe config permissions: %v %v", file, err)
	}
	bundles, err := readAgyHookBundles(config)
	if err != nil || len(bundles) != 3 {
		t.Fatalf("unexpected bundles: %v %v", bundles, err)
	}
	var spec map[string]json.RawMessage
	if err := json.Unmarshal(bundles[agyHookBundle], &spec); err != nil || len(spec) != 5 {
		t.Fatalf("unexpected hook specification: %v %v", spec, err)
	}
	for event, expected := range map[string]string{
		"PreToolUse": "", "Stop": "{\"decision\":\"\"}\n", "PreInvocation": "{}\n", "PostInvocation": "{}\n", "PostToolUse": "{}\n",
	} {
		cmd := exec.Command("/bin/sh", script)
		cmd.Env = append(os.Environ(), "VISOR_AGY_HOOK_EVENT="+event)
		cmd.Stdin = strings.NewReader(`{"conversationId":"fixture"}`)
		if got, err := cmd.CombinedOutput(); err != nil || string(got) != expected {
			t.Fatalf("%s: output %q, err %v", event, got, err)
		}
	}
	if err := UninstallAgyHooks(config); err != nil {
		t.Fatal(err)
	}
	left, err := readAgyHookBundles(config)
	if err != nil || len(left) != 2 {
		t.Fatalf("uninstall: %v %v", left, err)
	}
	raw, _ := json.Marshal(left)
	var restored, initial map[string]any
	_ = json.Unmarshal(raw, &restored)
	_ = json.Unmarshal(original, &initial)
	if !reflect.DeepEqual(restored, initial) {
		t.Fatalf("user bundles changed: %s", raw)
	}
}

func TestAgyHookOverlayAndExpiry(t *testing.T) {
	var cache agyHookCache
	now := time.Now()
	event := AgyHookEvent{ConversationID: "fixture"}
	record := func(name, tool, key string, args map[string]any) bool {
		event.Name, event.ToolName, event.ToolID, event.ToolArgs = name, tool, key, args
		return cache.record(event, now)
	}
	state := func(at time.Time) protocol.LocalAgentTask {
		tasks := []protocol.LocalAgentTask{{ID: "fixture", Agent: protocol.ToolAntigravity, Status: "idle"}}
		return cache.overlay(tasks, at)[0]
	}
	if record("PreToolUse", "run_command", "dev", map[string]any{"IsDaemon": true}) || state(now).Status != "idle" {
		t.Fatal("daemon command affected running status")
	}
	record("PreInvocation", "", "", nil)
	record("PreToolUse", "run_command", "finite", nil)
	record("Stop", "", "", nil)
	if state(now).Status != "running" {
		t.Fatal("Stop hid active background command")
	}
	record("PostToolUse", "run_command", "finite", nil)
	if state(now).Status != "idle" {
		t.Fatal("completed command left session running")
	}
	record("PreToolUse", "ask_question", "ask", map[string]any{"question": "选一个"})
	if got := state(now); !got.IsBlocked || len(got.PendingQuestions) != 1 {
		t.Fatalf("missing decision overlay: %+v", got)
	}
	if got := state(now.Add(agyHookTTL)); got.Status != "idle" || got.IsBlocked {
		t.Fatalf("expired state still overlaid: %+v", got)
	}
}

func TestAgyHookParentWaitsForSubagent(t *testing.T) {
	var cache agyHookCache
	now := time.Now()
	record := func(name, id, parent, tool string, fullyIdle *bool) {
		cache.record(AgyHookEvent{Name: name, ConversationID: id, ParentID: parent, ToolName: tool, FullyIdle: fullyIdle}, now)
	}
	record("PreInvocation", "parent", "", "", nil)
	record("PreToolUse", "parent", "", "invoke_subagent", nil)
	record("PreInvocation", "child", "parent", "", nil)
	idle := true
	record("Stop", "parent", "", "", &idle)
	status := func() string {
		tasks := []protocol.LocalAgentTask{{ID: "parent", Agent: protocol.ToolAntigravity, Status: "idle"}}
		return cache.overlay(tasks, now)[0].Status
	}
	if status() != "running" {
		t.Fatal("parent appeared idle while child was active")
	}
	record("Stop", "child", "parent", "", &idle)
	if status() != "idle" {
		t.Fatal("parent remained active after child stopped")
	}
}

func TestAgyCLIConversationScanAndDetail(t *testing.T) {
	sqlite := findSQLiteBin()
	if sqlite == "" {
		t.Skip("sqlite3 unavailable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	path := agyCLIDBPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	create := `CREATE TABLE conversation_summaries (
conversation_id TEXT, title TEXT, preview TEXT, project_id TEXT, status TEXT, not_fully_idle INTEGER,
killed INTEGER, step_count INTEGER, workspace_uris TEXT, last_modified_time TEXT, parent_conversation_id TEXT);
INSERT INTO conversation_summaries VALUES (
'fixture-cli', 'Fixture CLI session', '', 'default-cli-project', 'IDLE', 0, 0, 3, '[]', datetime('now'), '');
`
	if output, err := exec.Command(sqlite, path, create).CombinedOutput(); err != nil {
		t.Fatalf("creating fixture: %v %s", err, output)
	}
	tasks := scanAgyAgentTasks(nil)
	if len(tasks) != 1 || tasks[0].ID != "fixture-cli" || tasks[0].Transport != "cli" {
		t.Fatalf("recent CLI session not surfaced: %+v", tasks)
	}
	detail := getLocalAgentConversationDetailPaged(protocol.AgyConvDetailReqPayload{ConversationID: "fixture-cli"})
	if detail.Error != "" || detail.Title != "Fixture CLI session" {
		t.Fatalf("CLI detail unavailable: %+v", detail)
	}
}
