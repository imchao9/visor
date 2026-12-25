package hub

import (
	"encoding/json"
	"testing"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestAgyDispatchOptionsReachNode(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := New(store, t.TempDir())
	defer h.Close()
	node, err := store.CreateNodeDirect(model.Node{ID: "agy-test-node", Name: "Mac"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	queue := make(chan []byte, 4)
	h.mu.Lock()
	h.nodes[node.ID] = &wsClient{id: node.ID, send: queue}
	h.mu.Unlock()
	for _, options := range []agyDispatchOptions{{"model-test", "high", "plan"}, {}} {
		task, err := store.CreateTask(model.CreateTaskRequest{
			Title: "Agy options", Description: "fixture task", Kind: protocol.TaskKindSingleAgent,
			AgentTool: protocol.ToolAntigravity, ExecutorType: protocol.ExecutorCLI, NodeIDs: []string{node.ID},
		})
		if err != nil {
			t.Fatal(err)
		}
		h.SetTaskAgyOptions(task.ID, options.model, options.effort, options.mode)
		if _, _, err := h.DispatchSubTask(task.SubTasks[0].ID); err != nil {
			t.Fatal(err)
		}
		select {
		case data := <-queue:
			var envelope protocol.WSEnvelope
			var payload protocol.TaskDispatchPayload
			if json.Unmarshal(data, &envelope) != nil || envelope.Type != protocol.MsgTaskDispatch ||
				json.Unmarshal(envelope.Payload, &payload) != nil {
				t.Fatal("invalid task.dispatch envelope")
			}
			if payload.Model != options.model || payload.Effort != options.effort || payload.Mode != options.mode {
				t.Fatalf("options lost: model=%q effort=%q mode=%q", payload.Model, payload.Effort, payload.Mode)
			}
		default:
			t.Fatal("node did not receive dispatch")
		}
	}
}
