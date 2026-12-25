package macos

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const ompTestSessionID = "00000000-0000-4000-8000-000000000001"

func writeOMPFixture(t *testing.T, root, name, contents string, now time.Time) string {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, now, now); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOMPLocalSessionsAndHistory(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", root)
	now := time.Date(2026, 12, 12, 11, 30, 0, 0, time.UTC)
	cwd := filepath.Join(root, "Projects", "Visor", "server")
	sessionDir := filepath.Join(root, "sessions")
	writeOMPFixture(t, sessionDir, "--encoded-cwd--/2026-12-12_"+ompTestSessionID+".jsonl", fmt.Sprintf(
		`{"type":"session","version":3,"id":%q,"timestamp":"2026-12-12T10:00:00Z","cwd":%q}
{"type":"title","title":"Inspect OMP integration","updatedAt":"2026-12-12T11:35:00Z"}
{"type":"model_change","model":"google-ai-ultra/gemini-4-neon","timestamp":"2026-12-12T10:00:00Z"}
{"type":"message","id":"first","timestamp":"2026-12-12T11:00:00Z","message":{"role":"user","content":"How does this work?"}}
{"type":"message","id":"reply","timestamp":"2026-12-12T11:01:00Z","message":{"role":"assistant","content":[{"type":"text","text":"OMP parses the session."},{"type":"thinking","thinking":"excluded"},{"type":"image","data":"excluded"}]}}
{"type":"message","id":"tool","timestamp":"2026-12-12T11:02:00Z","message":{"role":"toolResult","content":"Excluded"}}
{"partial":`, ompTestSessionID, cwd), now)
	projects := map[string]protocol.LocalProject{
		"project": {ID: "project", Name: "Visor", Path: filepath.Dir(cwd), Paths: []string{filepath.Dir(cwd)}},
	}
	if got := ompSessionsDir(); got != sessionDir {
		t.Fatalf("PI_CODING_AGENT_DIR was not applied: %q", got)
	}
	tasks := scanOMPSessions(ompSessionsDir(), projects, now)
	if len(tasks) != 1 {
		t.Fatalf("sessions: %+v", tasks)
	}
	task := tasks[0]
	if task.ID != protocol.OMPConversationPrefix+ompTestSessionID || task.Agent != protocol.ToolOMP ||
		task.ProjectPath != cwd || task.ProjectID != "project" || task.Title != "Inspect OMP integration" ||
		task.Model != "google-ai-ultra/gemini-4-neon" || task.StepCount != 2 || task.UpdatedAt != now.Add(5*time.Minute).Unix() {
		t.Fatalf("wrong session metadata: %+v", task)
	}
	if got := OMPSessionWorkingDir(ompTestSessionID); got != cwd {
		t.Fatalf("resume directory %q", got)
	}
	req := protocol.AgyConvDetailReqPayload{ConversationID: task.ID}
	detail := getOMPConversationDetail(ompSessionsDir(), req, projects)
	if detail.Error != "" || detail.ProjectPath != cwd || detail.TotalTurns != 2 || len(detail.Turns) != 2 ||
		detail.Turns[0].Role != "user" || detail.Turns[0].Text != "How does this work?" ||
		detail.Turns[1].Role != "agent" || detail.Turns[1].Text != "OMP parses the session." {
		t.Fatalf("wrong history: %+v", detail)
	}
	if got := GetAntigravityConversationDetailPaged(req); got.Error != "" || got.Agent != protocol.ToolOMP || got.TotalTurns != 2 {
		t.Fatalf("public history router: %+v", got)
	}
}

func TestOMPSessionsMissingDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", root)
	if tasks := scanOMPSessions(ompSessionsDir(), nil, time.Now()); len(tasks) != 0 {
		t.Fatalf("unexpected sessions: %+v", tasks)
	}
	if dir := OMPSessionWorkingDir(ompTestSessionID); dir != "" {
		t.Fatalf("unexpected workspace %q", dir)
	}
	detail := getOMPConversationDetail(ompSessionsDir(), protocol.AgyConvDetailReqPayload{
		ConversationID: protocol.OMPConversationPrefix + ompTestSessionID,
	}, nil)
	if detail.Error == "" || detail.Agent != protocol.ToolOMP {
		t.Fatalf("missing transcript did not fail cleanly: %+v", detail)
	}
}
