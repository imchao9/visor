package api_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestReviewCompletesLinkedTodoOnlyAfterLastSubtask(t *testing.T) {
	for _, via := range []string{"direct", "controller"} {
		t.Run(via, func(t *testing.T) {
			ts, store, _ := setupTestServer(t)
			todo, err := store.CreateTask(model.CreateTaskRequest{Title: "检查登录", Kind: protocol.TaskKindManual})
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, name := range []string{"测试甲", "测试乙"} {
				node, err := store.CreateNodeDirect(model.Node{Name: name, Status: protocol.NodeStatusIdle}, t.Name()+name)
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, node.ID)
			}
			task, err := store.CreateTask(model.CreateTaskRequest{Title: todo.Title, Kind: protocol.TaskKindMultiFanout, NodeIDs: ids, SourceTodoID: todo.ID})
			if err != nil {
				t.Fatal(err)
			}
			if len(task.SubTasks) != 2 {
				t.Fatal("expected two subtasks")
			}
			for _, st := range task.SubTasks {
				if _, err := store.SetSubTaskStatus(st.ID, protocol.StatusPendingReview); err != nil {
					t.Fatal(err)
				}
			}
			for i, st := range task.SubTasks {
				var r *http.Response
				if via == "direct" {
					r = postJSON(t, ts.URL+"/api/v1/subtasks/"+st.ID+"/review", model.ReviewRequest{Action: "approve"})
				} else {
					r = postJSON(t, ts.URL+"/api/v1/controller/command", model.ControllerCommandRequest{Command: "验收通过", TargetNodeIDs: []string{st.NodeID}})
					var out struct {
						Action string `json:"action"`
					}
					if err := json.NewDecoder(r.Body).Decode(&out); err != nil || out.Action != "review_subtask" {
						t.Fatalf("review intent %q, err=%v", out.Action, err)
					}
				}
				r.Body.Close()
				if r.StatusCode != http.StatusOK {
					t.Fatalf("review status %d", r.StatusCode)
				}
				got, err := store.GetTask(task.ID)
				if err != nil {
					t.Fatal(err)
				}
				if got.CompletedCount != i+1 {
					t.Fatalf("completed %d want %d", got.CompletedCount, i+1)
				}
				linked, err := store.GetTask(todo.ID)
				if err != nil {
					t.Fatal(err)
				}
				want := protocol.StatusTodo
				if i == 1 {
					want = protocol.StatusDone
				}
				if linked.Status != want {
					t.Errorf("after %d approvals linked todo=%s want %s", i+1, linked.Status, want)
				}
			}
		})
	}
}

func TestOfflineReviewDoesNotReportSuccessfulRedispatch(t *testing.T) {
	ts, store, _ := setupTestServer(t)
	node, err := store.CreateNodeDirect(model.Node{Name: "测试机"}, t.Name())
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.CreateTask(model.CreateTaskRequest{Title: "检查登录", Kind: protocol.TaskKindSingleAgent, NodeIDs: []string{node.ID}})
	if err != nil {
		t.Fatal(err)
	}
	sub, err := store.SetSubTaskStatus(task.SubTasks[0].ID, protocol.StatusPendingReview)
	if err != nil {
		t.Fatal(err)
	}
	resp := postJSON(t, ts.URL+"/api/v1/controller/command", model.ControllerCommandRequest{Command: "打回重做", TargetNodeIDs: []string{node.ID}})
	defer resp.Body.Close()
	var reply struct {
		Explanation string     `json:"explanation"`
		Task        model.Task `json:"task"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		t.Fatal(err)
	}
	if reply.Explanation != "已打回 1 个子任务，其中 1 个尚未成功重派。" || reply.Task.Status != protocol.StatusQueued {
		t.Fatalf("unexpected redispatch result: %s %s", reply.Explanation, reply.Task.Status)
	}
	updated, err := store.GetSubTask(sub.ID)
	if err != nil || updated.Prompt != sub.Prompt {
		t.Fatal("voice action must not be injected as feedback")
	}
}
