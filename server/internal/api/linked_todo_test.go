package api

import (
	"testing"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestAutoCompletionWaitsForWholeLinkedTask(t *testing.T) {
	_, srv := setupDiagTestServer(t)
	todo, err := srv.store.CreateTask(model.CreateTaskRequest{Title: "检查提交", Kind: protocol.TaskKindManual})
	if err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: "fanout", SourceTodoID: todo.ID}
	for _, want := range []struct{ parent, linked string }{
		{protocol.StatusRunning, protocol.StatusTodo},
		{protocol.StatusPendingReview, protocol.StatusTodo},
		{protocol.StatusDone, protocol.StatusDone},
	} {
		task.Status = want.parent
		srv.handleRunCompletedForTodoRunner(task, model.SubTask{TaskID: task.ID, Status: protocol.StatusDone}, protocol.RunCompletedPayload{Status: protocol.StatusDone})
		got, err := srv.store.GetTask(todo.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != want.linked {
			t.Fatalf("parent=%s linked todo=%s want %s", task.Status, got.Status, want.linked)
		}
	}
}
