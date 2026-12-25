package api

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestApplySubTaskFollowUpAvoidsSnowballingResumedNativeSessions(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	pc, err := store.CreatePairCode(5 * time.Minute)
	if err != nil {
		t.Fatalf("create pair code: %v", err)
	}
	paired, err := store.RedeemPairCode(model.PairNodeRequest{
		Code:         pc.Code,
		Name:         "MacBook-Pro",
		GroupName:    "dev",
		RoleTag:      "研发",
		OS:           "macos",
		Capabilities: []string{"macos", "antigravity-app"},
	})
	if err != nil {
		t.Fatalf("redeem pair code: %v", err)
	}
	srv := &Server{store: store}

	// 1. Subtask bound to a native Antigravity Desktop conversation should send only fresh follow-up
	task, err := store.CreateTask(model.CreateTaskRequest{
		Title:          "桌面会话连续追问",
		Description:    "第一轮长需求说明",
		Kind:           protocol.TaskKindSingleAgent,
		ExecutorType:   protocol.ExecutorDesktop,
		AgentTool:      protocol.ToolAntigravity,
		ConversationID: "00000000-0000-4000-8000-000000000009",
		NodeIDs:        []string{paired.Node.ID},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	sub := task.SubTasks[0]
	sub.Summary = "已在 Antigravity 桌面端（项目：Visor）执行完成，请点击跳到对应对话查看详情"

	updated, err := srv.applySubTaskFollowUp(context.Background(), sub, "另外请你看下 AGY 消耗占比", "主控追问与补充要求")
	if err != nil {
		t.Fatalf("applySubTaskFollowUp resumed: %v", err)
	}
	if updated.Prompt != "另外请你看下 AGY 消耗占比" {
		t.Fatalf("resumed native session should receive clean follow-up only, got %q", updated.Prompt)
	}

	// 2. Fresh CLI subtask without ConversationID should still keep context while stripping desktop boilerplate summary
	task2, err := store.CreateTask(model.CreateTaskRequest{
		Title:        "无原生会话任务",
		Description:  "原任务内容",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolCodex,
		NodeIDs:      []string{paired.Node.ID},
	})
	if err != nil {
		t.Fatalf("create task2: %v", err)
	}
	sub2 := task2.SubTasks[0]
	sub2.Summary = "已在 Antigravity 桌面端（项目：Visor）执行完成，请点击跳到对应对话查看详情"
	updated2, err := srv.applySubTaskFollowUp(context.Background(), sub2, "补充检查边界条件", "主控追问与补充要求")
	if err != nil {
		t.Fatalf("applySubTaskFollowUp fresh: %v", err)
	}
	if strings.Contains(updated2.Prompt, "请点击跳到对应对话查看详情") {
		t.Fatalf("fresh follow-up must strip desktop handoff boilerplate summary, got %q", updated2.Prompt)
	}
	if !strings.Contains(updated2.Prompt, "原任务内容") || !strings.Contains(updated2.Prompt, "补充检查边界条件") {
		t.Fatalf("fresh follow-up should keep original prompt and new feedback, got %q", updated2.Prompt)
	}
}
