package macos

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestScratchDelegations(t *testing.T) {
	brain := t.TempDir()
	writeRelationFixture(t, filepath.Join(brain, "agy-parent", "scratch", "build", "sub", "deep", "session-id.txt"), "  codex-build-thread \n")
	writeRelationFixture(t, filepath.Join(brain, "agy-parent", "scratch", "build", "events.jsonl"),
		"invalid\n{\"thread_id\":\"codex-live-thread\"}\n{\"session_id\":\"codex-event-session\"}\n"+
			strings.Repeat("{}\n", 7)+"{\"thread_id\":\"codex-line-eleven\"}\n")
	for _, dir := range []string{".git/work", "review/node_modules/a", "review/a/b/c"} {
		writeRelationFixture(t, filepath.Join(brain, "agy-parent", "scratch", dir, "session-id.txt"), "codex-ignored-thread")
	}
	writeRelationFixture(t, filepath.Join(brain, "agy-other", "scratch", "docs", "events.jsonl"),
		"{\"thread_id\":\"codex-build-thread\"}\n")
	got := scanScratchDelegations(brain, "")
	want := map[string]agentRelation{
		"codex_codex-build-thread":  {"agy-parent", "antigravity", "delegated", "build"},
		"codex_codex-live-thread":   {"agy-parent", "antigravity", "delegated", "build"},
		"codex_codex-event-session": {"agy-parent", "antigravity", "delegated", "build"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("scratch relations = %#v, want %#v", got, want)
	}
}

func TestCodexRelationEvidence(t *testing.T) {
	const source = `{"subagent":{"thread_spawn":{"parent_thread_id":"native-parent","agent_nickname":"Scout","agent_role":" explorer "}}}`
	const prompt = "see ~/.gemini/antigravity/brain/agy-parent/scratch/verify/file"
	tests := []struct {
		name string
		row  codexThreadRow
		want agentRelation
	}{
		{"native before attachment and prompts", codexThreadRow{Source: source, AttachedThreadParentID: "attachment-parent", Preview: prompt},
			agentRelation{"codex_native-parent", "codex", "subagent", "explorer"}},
		{"nickname fallback", codexThreadRow{Source: strings.Replace(source, " explorer ", "", 1)},
			agentRelation{"codex_native-parent", "codex", "subagent", "Scout"}},
		{"attachment", codexThreadRow{Source: "cli", AttachedThreadParentID: " attachment-parent ", Preview: prompt},
			agentRelation{"codex_attachment-parent", "codex", "subagent", ""}},
		{"first message", codexThreadRow{FirstUserMessage: prompt, Preview: ".gemini/antigravity/brain/agy-other/"},
			agentRelation{"agy-parent", "antigravity", "delegated", "verify"}},
		{"preview", codexThreadRow{Preview: ".gemini/antigravity/brain/agy-parent/notes.md"},
			agentRelation{"agy-parent", "antigravity", "delegated", ""}},
		{"unsafe path", codexThreadRow{Preview: ".gemini/antigravity/brain/agy.parent/scratch/build/"},
			agentRelation{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := codexThreadRelation(tt.row); got != tt.want {
				t.Fatalf("relation = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestLocalAgentRelationDiscovery(t *testing.T) {
	s := setupRelationFixtures(t, true)
	ctx := context.Background()
	procs := []activeCLIProc{{PID: "123", Agent: "codex", Args: "codex exec --input ~/.gemini/antigravity/brain/agy-parent/scratch/cli/input.md"}}
	s.procs = procs
	agy, running, _ := scanAntigravityDB(s.agyDB, nil)
	if running != 2 || len(agy) != 2 {
		t.Fatalf("recent Antigravity scan = %#v, running = %d", agy, running)
	}
	codex, _, _ := scanCodexSessions(nil, procs)
	tasks := s.resolve(ctx, append(agy, codex...), scanScratchDelegations(s.brainDir, ""))
	byID := make(map[string]protocol.LocalAgentTask)
	for _, task := range tasks {
		byID[task.ID] = task
	}
	want := map[string]agentRelation{
		"agy-native":         {"agy-parent", "antigravity", "subagent", "researcher"},
		"agy-active":         {"agy-parent", "antigravity", "subagent", "active"},
		"codex_delegated":    {"agy-parent", "antigravity", "delegated", "build"},
		"codex_prompt-child": {"agy-parent", "antigravity", "delegated", "review"},
		"codex_native-child": {"codex_codex-parent", "codex", "subagent", "explorer"},
		"codex_attach-child": {"codex_delegated", "codex", "subagent", ""},
		"cli_codex_123":      {"agy-parent", "antigravity", "delegated", "cli"},
	}
	for id, relation := range want {
		task := byID[id]
		if got := (agentRelation{task.ParentID, task.ParentAgent, task.RelationKind, task.DelegationTag}); got != relation {
			t.Errorf("%s relation = %#v, want %#v", id, got, relation)
		}
		if task.ParentTitle == "" || task.ParentTitle != byID[relation.parentID].Title {
			t.Errorf("%s parent title = %q, parent = %#v", id, task.ParentTitle, byID[relation.parentID])
		}
	}
	if byID["agy-parent"].Title != "Antigravity parent" || byID["codex_codex-parent"].Title != "Codex parent" {
		t.Fatalf("historical parents were not hydrated: %q, %q", byID["agy-parent"].Title, byID["codex_codex-parent"].Title)
	}
	listed, _, _ := ScanLocalAgents()
	var listedDelegation bool
	for _, task := range listed {
		if task.ID == "codex_delegated" {
			listedDelegation = task.ParentID == "agy-parent" && task.ParentTitle == "Antigravity parent"
		}
	}
	if !listedDelegation {
		t.Fatal("public agent scan omitted the delegated thread or its parent metadata")
	}

	// The public detail path must find relations even when the requested root is too old for the list.
	detail := GetAntigravityConversationDetail("agy-parent")
	if detail.Error != "" || detail.Parent != nil {
		t.Fatalf("Antigravity detail: %#v", detail)
	}
	detailChildren := make(map[string]protocol.LocalAgentRelationRef)
	for _, child := range detail.Children {
		detailChildren[child.ID] = child
	}
	if detailChildren["agy-native"].DelegationTag != "researcher" || detailChildren["codex_delegated"].DelegationTag != "build" ||
		detailChildren["codex_prompt-child"].DelegationTag != "review" || detailChildren["codex_native-child"].ID != "" {
		t.Fatalf("Antigravity detail children = %#v", detail.Children)
	}

	detail = GetAntigravityConversationDetail("codex_delegated")
	if detail.Error != "" || detail.Parent == nil || detail.Parent.ID != "agy-parent" || detail.Parent.DelegationTag != "build" ||
		len(detail.Children) != 1 || detail.Children[0].ID != "codex_attach-child" {
		t.Fatalf("delegated Codex detail = %#v", detail)
	}

	cli := getLocalAgentConversationDetailPaged(protocol.AgyConvDetailReqPayload{ConversationID: "cli_codex_123"})
	s.populateDetail(ctx, &cli)
	if cli.Error != "" || cli.Parent == nil || cli.Parent.Title != "Antigravity parent" || cli.Parent.DelegationTag != "cli" {
		t.Fatalf("CLI detail = %#v", cli)
	}
}

func TestCodexRelationsWithLegacySchema(t *testing.T) {
	s := setupRelationFixtures(t, false)
	codex, _, _ := scanCodexSessions(nil, nil)
	var found bool
	for _, task := range codex {
		if task.ID == "codex_native-child" {
			found = true
			if task.ParentID != "codex_codex-parent" {
				t.Errorf("legacy schema native parent = %q", task.ParentID)
			}
		}
	}
	if !found {
		t.Fatal("legacy schema scan missed the native child")
	}
	detail := GetAntigravityConversationDetail("codex_codex-parent")
	if detail.Error != "" || len(detail.Children) != 1 || detail.Children[0].ID != "codex_native-child" {
		t.Fatalf("legacy schema Codex detail = %#v", detail)
	}

	now := time.Now().Unix()
	for i := 0; i < 24; i++ {
		sql := fmt.Sprintf("INSERT INTO threads(id,title,updated_at,source) VALUES('child-%02d','Child',%d,'{\"subagent\":{\"thread_spawn\":{\"parent_thread_id\":\"codex-parent\"}}}');", i, now-int64(i))
		runRelationFixtureSQL(t, s.sqlite, s.codexDB, sql)
	}
	// Upgrade an older child to running and another to blocked. Both should survive the detail cap.
	rollout := filepath.Join(filepath.Dir(s.codexDB), "running.jsonl")
	writeRelationFixture(t, rollout, "{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\"}}\n")
	blocked := filepath.Join(filepath.Dir(s.codexDB), "blocked.jsonl")
	writeRelationFixture(t, blocked, "{\"type\":\"response_item\",\"payload\":{\"type\":\"function_call\",\"name\":\"request_user_input\",\"arguments\":\"{}\"}}\n"+
		"{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_complete\"}}\n")
	runRelationFixtureSQL(t, s.sqlite, s.codexDB, fmt.Sprintf("UPDATE threads SET rollout_path = '%s' WHERE id = 'child-23'; UPDATE threads SET rollout_path = '%s' WHERE id = 'child-22';", rollout, blocked))
	detail = GetAntigravityConversationDetail("codex_codex-parent")
	if len(detail.Children) != 20 || detail.Children[0].ID != "codex_child-23" || detail.Children[0].Status != "running" ||
		detail.Children[1].ID != "codex_child-22" || !detail.Children[1].IsBlocked || detail.Children[1].BlockedReason == "" {
		t.Fatalf("expected running then blocked among 20 children, got %#v", detail.Children)
	}
}

func TestLocalAgentRelationCyclesAndCap(t *testing.T) {
	task := func(id, parent, status string, time int64) protocol.LocalAgentTask {
		return protocol.LocalAgentTask{ID: id, ParentID: parent, Agent: "codex", Status: status, UpdatedAt: time}
	}
	sources := localAgentRelationSources{}
	tasks := sources.resolve(context.Background(), []protocol.LocalAgentTask{
		task("child-one", "cycle-one", "idle", 0),
		task("cycle-one", "cycle-two", "idle", 0),
		task("cycle-two", "cycle-one", "idle", 0),
		task("self-link", "self-link", "idle", 0),
	}, nil)
	if tasks[0].ParentID != "cycle-one" || tasks[1].ParentID != "" || tasks[2].ParentID != "" || tasks[3].ParentID != "" {
		t.Fatalf("cycle guard = %#v", tasks)
	}

	tasks = []protocol.LocalAgentTask{task("branch", "root-00", "idle", -1), task("deep-child", "branch", "running", 10000),
		task("dropped-child", "root-40", "running", 9999), task("blocked", "root-00", "idle", -2)}
	tasks[3].IsBlocked = true
	for i := 0; i < 41; i++ {
		tasks = append(tasks, task(fmt.Sprintf("root-%02d", i), "", "idle", int64(41-i)))
	}
	for i := 0; i < 80; i++ {
		tasks = append(tasks, task(fmt.Sprintf("child-%02d", i), "root-00", "idle", int64(80-i)))
	}
	capped := capLocalAgentTasks(tasks)
	selected := map[string]bool{}
	roots := 0
	for _, task := range capped {
		selected[task.ID] = true
		if task.ParentID == "" {
			roots++
		}
	}
	if len(capped) != 80 || roots != 40 || !selected["branch"] || !selected["deep-child"] || !selected["blocked"] ||
		selected["root-40"] || selected["dropped-child"] {
		t.Fatalf("cap produced %d tasks and %d roots, selected = %v", len(capped), roots, selected)
	}
}

func TestLocalAgentRelationWireContract(t *testing.T) {
	for _, fixture := range []any{protocol.LocalAgentTask{}, protocol.AgyConvDetailRespPayload{}} {
		body, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"parent", "children", "parent_id", "parent_agent", "parent_title", "relation_kind", "delegation_tag"} {
			if strings.Contains(string(body), `"`+key+`"`) {
				t.Errorf("empty relation field %q appeared in %s", key, body)
			}
		}
	}
}

func setupRelationFixtures(t *testing.T, withAttachment bool) localAgentRelationSources {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	s := newLocalAgentRelationSources(nil, nil)
	if s.sqlite == "" {
		t.Skip("sqlite3 binary unavailable")
	}
	runRelationFixtureSQL(t, s.sqlite, s.agyDB, `
CREATE TABLE conversation_summaries (
  conversation_id TEXT PRIMARY KEY, title TEXT, preview TEXT, project_id TEXT, status TEXT,
  not_fully_idle INTEGER, killed INTEGER, step_count INTEGER, workspace_uris TEXT,
  last_modified_time TEXT, parent_conversation_id TEXT, agent_name TEXT
);
INSERT INTO conversation_summaries VALUES
  ('agy-parent','Antigravity parent','','','IDLE',0,0,10,'',datetime('now','-12 days'),'',''),
  ('agy-native','Antigravity native child','','','CASCADE_RUN_STATUS_RUNNING',0,0,5,'',datetime('now','-8 days'),'agy-parent',' researcher '),
  ('agy-active','Antigravity active child','','','IDLE',1,0,2,'',datetime('now','-8 days'),'agy-parent','active'),
  ('agy-expired','Antigravity expired child','','','IDLE',0,0,1,'',datetime('now','-9 days'),'agy-parent','expired'),
  ('agy-killed','Antigravity killed child','','','CASCADE_RUN_STATUS_RUNNING',0,1,1,'',datetime('now'),'agy-parent','killed');
`)
	runRelationFixtureSQL(t, s.sqlite, s.codexDB, `
CREATE TABLE threads (
  id TEXT PRIMARY KEY, title TEXT, preview TEXT DEFAULT '', first_user_message TEXT DEFAULT '',
  name TEXT DEFAULT '', cwd TEXT DEFAULT '', updated_at INTEGER, updated_at_ms INTEGER DEFAULT 0,
  source TEXT DEFAULT 'cli', thread_source TEXT DEFAULT '', rollout_path TEXT DEFAULT '',
  archived INTEGER DEFAULT 0
);
INSERT INTO threads (id,title,updated_at,source,preview) VALUES
  ('codex-parent','Codex parent',unixepoch('now','-12 days'),'cli',''),
  ('delegated','Delegated Codex task',unixepoch(),'cli','.gemini/antigravity/brain/agy-other/'),
  ('prompt-child','Codex task from prompt',unixepoch(),'cli','.gemini/antigravity/brain/agy-parent/scratch/review/notes'),
  ('native-child','Native Codex child',unixepoch(),'{"subagent":{"thread_spawn":{"parent_thread_id":"codex-parent","agent_role":"explorer"}}}','');
`)
	if withAttachment {
		runRelationFixtureSQL(t, s.sqlite, s.codexDB, `
ALTER TABLE threads ADD COLUMN attached_thread_parent_id TEXT;
INSERT INTO threads (id,title,updated_at,attached_thread_parent_id)
VALUES ('attach-child','Attached Codex child',unixepoch(),'delegated');
`)
	}
	writeRelationFixture(t, filepath.Join(s.brainDir, "agy-parent", "scratch", "build", "events.jsonl"),
		"{\"thread_id\":\"delegated\"}\n{\"session_id\":\"native-child\"}\n")
	return s
}

func writeRelationFixture(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func runRelationFixtureSQL(t *testing.T, sqlite, path, sql string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(sqlite, path, sql).CombinedOutput(); err != nil {
		t.Fatalf("creating relation fixture: %v: %s", err, out)
	}
}
