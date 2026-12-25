package hub

import (
	"encoding/json"
	"testing"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestSessionBoundPreservesExplicitProject(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := New(store, t.TempDir())
	defer h.Close()
	node, err := store.CreateNodeDirect(model.Node{ID: "node-a", Name: "Mac"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, stored, reported, wantProject, wantConversation string
	}{
		{"conflict", "project-a", "project-b", "project-a", ""},
		{"matching", "project-a", "project-a", "project-a", "conv"},
		{"missing report", "project-a", "", "project-a", "conv"},
		{"generic report", "project-a", "default-cli-project", "project-a", "conv"},
		{"fill empty", "", "project-b", "project-b", "conv"},
		{"fill placeholder", "default-cli-project", "project-b", "project-b", "conv"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task, err := store.CreateTask(model.CreateTaskRequest{
				Title: tc.name, NodeIDs: []string{node.ID}, ProjectID: tc.stored, WorkingDir: "/work/app",
			})
			if err != nil {
				t.Fatal(err)
			}
			subID := task.SubTasks[0].ID
			payload, err := json.Marshal(protocol.RunSessionBoundPayload{ProjectID: tc.reported, ConversationID: "conv"})
			if err != nil {
				t.Fatal(err)
			}
			h.handleNodeMessage(nil, node.ID, protocol.WSEnvelope{Type: protocol.MsgRunSessionBound, SubTaskID: subID, Payload: payload})
			got, err := store.GetSubTask(subID)
			if err != nil || got.ProjectID != tc.wantProject || got.ConversationID != tc.wantConversation || got.WorkingDir != "/work/app" {
				t.Fatalf("wrong binding after session event: %+v err=%v", got, err)
			}
		})
	}
}
