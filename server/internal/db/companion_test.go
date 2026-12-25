package db

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/imchao9/visor/server/internal/model"
)

func TestCompanionSessionsMessagesAndCascadeDelete(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "companion.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	// Fresh DB must have zero fabricated sessions
	initial, err := store.ListCompanionSessions(model.CompanionRoleMentor, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(initial) != 0 {
		t.Fatalf("expected 0 initial mentor sessions, got %d", len(initial))
	}

	// Turn 1: auto-creates a mentor session atomically
	turn1, err := store.SaveCompanionTurn(CompanionTurnInput{
		Role:             model.CompanionRoleMentor,
		UserContent:      "帮我复盘今天 Visor 改造中的架构边界问题",
		ReplyContent:     "我们从状态归属与失败语义两个维度来拆解。",
		ReplySuggestions: []string{"检查错误重试边界", "梳理数据持久化层"},
		ReplyMeta:        map[string]string{"source": "llm", "model": "test-model"},
		SessionTitle:     "Visor 架构边界复盘",
		SessionSummary:   "拆解状态归属与失败语义",
		TopicTag:         "架构评审",
	})
	if err != nil {
		t.Fatalf("SaveCompanionTurn 1: %v", err)
	}
	if turn1.Session == nil || turn1.Session.ID == "" {
		t.Fatalf("expected created session in response")
	}
	if turn1.Session.Title != "Visor 架构边界复盘" || turn1.Session.TopicTag != "架构评审" {
		t.Fatalf("unexpected session metadata: %+v", turn1.Session)
	}
	if len(turn1.Session.Messages) != 2 {
		t.Fatalf("expected 2 messages after turn 1, got %d", len(turn1.Session.Messages))
	}
	if turn1.ReplyMessage.Meta["source"] != "llm" || turn1.ReplyMessage.Meta["model"] != "test-model" {
		t.Fatalf("unexpected reply meta: %+v", turn1.ReplyMessage.Meta)
	}

	// Turn 2: appends to existing session and keeps existing title
	turn2, err := store.SaveCompanionTurn(CompanionTurnInput{
		SessionID:        turn1.Session.ID,
		Role:             model.CompanionRoleMentor,
		UserContent:      "那数据层应该怎么避免脏写？",
		ReplyContent:     "先调用上游模型，确认成功后再在单个 SQLite 事务内写入双方消息。",
		ReplySuggestions: []string{"验证事务回滚场景"},
		ReplyMeta:        map[string]string{"source": "llm", "model": "test-model"},
		SessionTitle:     "新的临时标题不应覆盖旧标题",
		SessionSummary:   "使用单事务避免脏写",
		TopicTag:         "深度思考",
	})
	if err != nil {
		t.Fatalf("SaveCompanionTurn 2: %v", err)
	}
	if turn2.Session.Title != "Visor 架构边界复盘" {
		t.Fatalf("expected existing session title preserved, got %q", turn2.Session.Title)
	}
	if len(turn2.Session.Messages) != 4 {
		t.Fatalf("expected 4 messages after turn 2, got %d", len(turn2.Session.Messages))
	}

	// Verify isolation between mentor and assistant roles
	asstList, err := store.ListCompanionSessions(model.CompanionRoleAssistant, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(asstList) != 0 {
		t.Fatalf("expected 0 assistant sessions, got %d", len(asstList))
	}

	// Delete session cascades to messages
	if err := store.DeleteCompanionSession(turn1.Session.ID); err != nil {
		t.Fatalf("DeleteCompanionSession: %v", err)
	}
	if _, err := store.ListCompanionMessages(turn1.Session.ID, 50); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestGrowthGoalsCRUDAndProgressTransitions(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "goals.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	g, err := store.CreateGrowthGoal(model.CreateGrowthGoalRequest{
		Title:       "掌握 Go 并发与分布式调度模式",
		Description: "完成 3 次核心模块设计与压测复盘",
		Category:    "架构设计",
		Progress:    25,
	})
	if err != nil {
		t.Fatalf("CreateGrowthGoal: %v", err)
	}
	if g.Status != model.GrowthGoalStatusActive || g.Progress != 25 {
		t.Fatalf("unexpected created goal: %+v", g)
	}

	// Reaching 100 automatically marks completed
	p100 := 100
	updated, err := store.UpdateGrowthGoal(g.ID, model.UpdateGrowthGoalRequest{Progress: &p100})
	if err != nil {
		t.Fatalf("UpdateGrowthGoal to 100: %v", err)
	}
	if updated.Status != model.GrowthGoalStatusCompleted || updated.Progress != 100 {
		t.Fatalf("expected completed at 100%%, got %+v", updated)
	}

	// Lowering progress reverts status to active
	p60 := 60
	reopened, err := store.UpdateGrowthGoal(g.ID, model.UpdateGrowthGoalRequest{Progress: &p60})
	if err != nil {
		t.Fatalf("UpdateGrowthGoal to 60: %v", err)
	}
	if reopened.Status != model.GrowthGoalStatusActive || reopened.Progress != 60 {
		t.Fatalf("expected active at 60%%, got %+v", reopened)
	}

	list, err := store.ListGrowthGoals()
	if err != nil || len(list) != 1 {
		t.Fatalf("ListGrowthGoals failed: len=%d err=%v", len(list), err)
	}

	if err := store.DeleteGrowthGoal(g.ID); err != nil {
		t.Fatalf("DeleteGrowthGoal: %v", err)
	}
	if err := store.DeleteGrowthGoal(g.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}
}
