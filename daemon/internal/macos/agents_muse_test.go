package macos

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestScanMuseSessionsAndParseTurns(t *testing.T) {
	root := t.TempDir()
	sessionFile := filepath.Join(root, "sess-muse-01.jsonl")
	content := `{"type":"session_header","session_id":"sess-muse-01","cwd":"/work/Visor"}
{"type":"item","timestamp":"2026-12-07T18:00:00Z","item":{"role":"user","content":"用 Muse 给登录接口加限流"}}
{"type":"tool_call","timestamp":"2026-12-07T18:00:02Z","item":{"tool_name":"edit_file"}}
{"type":"item","timestamp":"2026-12-07T18:00:05Z","item":{"role":"assistant","content":"已添加登录限流并补齐单测"}}
`
	if err := os.WriteFile(sessionFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	projMap := map[string]protocol.LocalProject{
		"p1": {ID: "p1", Name: "Visor", Path: "/work/Visor", Paths: []string{"/work/Visor"}},
	}
	tasks, running, today := scanMuseSessionsInRoots([]string{root}, projMap, []activeCLIProc{
		{PID: "4242", Agent: "muse", CWD: "/work/OtherRepo"},
	})
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks (1 session + 1 fallback proc), got %d: %+v", len(tasks), tasks)
	}
	if running < 1 || today < 2 {
		t.Fatalf("unexpected counts: running=%d today=%d", running, today)
	}
	var foundSession, foundProc bool
	for _, tk := range tasks {
		if tk.ID == "muse_sess-muse-01" {
			foundSession = true
			if tk.Agent != "muse" || tk.Project != "Visor" || tk.ProjectID != "p1" {
				t.Fatalf("unexpected session metadata: %+v", tk)
			}
		}
		if tk.ID == "cli_muse_4242" && tk.Agent == "muse" && tk.Status == "running" {
			foundProc = true
		}
	}
	if !foundSession || !foundProc {
		t.Fatalf("missing expected tasks: foundSession=%v foundProc=%v tasks=%+v", foundSession, foundProc, tasks)
	}

	turns := parseMuseSessionTurns(sessionFile)
	if len(turns) != 2 {
		t.Fatalf("expected 2 turns, got %d: %+v", len(turns), turns)
	}
	if turns[0].Role != "user" || turns[1].Role != "agent" || len(turns[1].Tools) == 0 {
		t.Fatalf("unexpected turns: %+v", turns)
	}
}
