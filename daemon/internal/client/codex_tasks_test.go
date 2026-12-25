package client

import (
	"testing"

	"github.com/imchao9/visor/shared/protocol"
)

func TestMergeLiveAgentTasksCodexDecision(t *testing.T) {
	codex := protocol.LocalAgentTask{ID: "codex_thread", Agent: protocol.ToolCodex, Title: "stored title", ProjectPath: "/project", UpdatedAt: 100}
	agy := protocol.LocalAgentTask{ID: codex.ID, Agent: protocol.ToolAntigravity, Title: "Antigravity"}
	live := protocol.LocalAgentTask{
		ID: codex.ID, Agent: codex.Agent, Transport: "codex_app_server", Status: "running", UpdatedAt: 102,
		Blocked: true, IsBlocked: true, BlockedType: protocol.BlockerWaitingApproval,
		PendingQuestions: []protocol.PendingQuestion{{Question: "是否执行？", Options: []string{"允许本次", "拒绝"}}},
	}
	tasks := mergeLiveAgentTasks([]protocol.LocalAgentTask{codex, agy}, []protocol.LocalAgentTask{live})
	if len(tasks) != 2 || tasks[1].Agent != agy.Agent || tasks[1].IsBlocked {
		t.Fatalf("session merge changed the unrelated Antigravity session: %+v", tasks)
	}
	merged := tasks[0]
	if !merged.IsBlocked || len(merged.PendingQuestions) != 1 || merged.Title != codex.Title || merged.ProjectPath != codex.ProjectPath || merged.Transport != "codex_app_server" {
		t.Fatalf("incomplete Codex heartbeat overlay: %+v", merged)
	}
	live.Status, live.Blocked, live.IsBlocked, live.BlockedType, live.PendingQuestions = "idle", false, false, "", nil
	live.UpdatedAt++
	tasks = mergeLiveAgentTasks(tasks, []protocol.LocalAgentTask{live})
	if tasks[0].IsBlocked || len(tasks[0].PendingQuestions) != 0 || tasks[0].Status != "idle" {
		t.Fatalf("resolved question remained in heartbeat: %+v", tasks[0])
	}
}
