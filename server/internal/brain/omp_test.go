package brain_test

import (
	"context"
	"testing"

	"github.com/imchao9/visor/server/internal/brain"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestOMPPlannerUsesCLINodeForImageRequest(t *testing.T) {
	project := protocol.LocalProject{ID: "project", Name: "Visor", Path: "/workspace/Visor"}
	nodes := []model.Node{
		{ID: "agy", Status: protocol.NodeStatusIdle, Capabilities: []string{"antigravity-app"}, Projects: []protocol.LocalProject{project}},
		{ID: "omp", Status: protocol.NodeStatusIdle, Capabilities: []string{"omp-cli"}, Projects: []protocol.LocalProject{project}},
	}
	for _, request := range []model.ControllerCommandRequest{
		{Command: "用 OMP 分析这张图", ProjectID: project.ID, Attachments: []model.Attachment{{ID: "fixture"}}},
		{Command: "分析这个界面", PreferredTool: protocol.ToolOMP, ProjectID: project.ID},
	} {
		result, err := brain.PlanCommand(context.Background(), request, nodes, model.BrainSettings{})
		if err != nil {
			t.Fatal(err)
		}
		subtasks := result.TaskRequest.SubTasks
		if result.Action != brain.ActionDispatchTask || len(subtasks) != 1 {
			t.Fatalf("incorrect OMP plan: %+v", result)
		}
		st := subtasks[0]
		if st.NodeID != "omp" || st.AgentTool != protocol.ToolOMP || st.ExecutorType != protocol.ExecutorCLI || st.WorkingDir != project.Path {
			t.Fatalf("incorrect OMP dispatch target: %+v", st)
		}
	}
}
