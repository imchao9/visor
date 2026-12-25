package protocol

import (
	"strings"
	"testing"
)

func TestParsePendingQuestionsFromArgs_JSONStringAndSlice(t *testing.T) {
	// 1. Real Antigravity transcript format: args["questions"] is a JSON-encoded string
	rawStr := `[{"is_multi_select":false,"options":["(Recommended) macOS 桌面端 / Web","Android 移动端"],"question":"本次改造涉及哪一端？"},{"is_multi_select":true,"options":["(Recommended) 整体视觉升级","任务列表改造"],"question":"具体范围是什么？"}]`
	qs := ParsePendingQuestionsFromArgs(map[string]any{"questions": rawStr})
	if len(qs) != 2 {
		t.Fatalf("expected 2 questions, got %d: %+v", len(qs), qs)
	}
	if qs[0].Question != "本次改造涉及哪一端？" || qs[0].IsMultiSelect || qs[0].RecommendedIndex != 0 || len(qs[0].Options) != 2 {
		t.Fatalf("unexpected q0: %+v", qs[0])
	}
	if qs[1].Question != "具体范围是什么？" || !qs[1].IsMultiSelect || qs[1].RecommendedIndex != 0 {
		t.Fatalf("unexpected q1: %+v", qs[1])
	}

	// 2. Native []any slice format
	qs2 := ParsePendingQuestionsFromArgs(map[string]any{
		"questions": []any{
			map[string]any{
				"question":        "选择缓存方案？",
				"is_multi_select": false,
				"options":         []any{"本地 LRU", "(Recommended) Redis"},
			},
		},
	})
	if len(qs2) != 1 || qs2[0].RecommendedIndex != 1 {
		t.Fatalf("unexpected slice parse result: %+v", qs2)
	}

	// 3. Codex request_user_input object options format
	codexJSON := `{"questions":[{"header":"Scope","question":"Pick target","options":[{"label":"Option A","description":"Fast"},{"label":"Option B (Recommended)","description":"Safe"}]}]}`
	qs3 := ParsePendingQuestionsFromJSON([]byte(codexJSON))
	if len(qs3) != 1 || qs3[0].Header != "Scope" || qs3[0].RecommendedIndex != 1 || len(qs3[0].Options) != 2 {
		t.Fatalf("unexpected codex parse result: %+v", qs3)
	}
	if !strings.Contains(qs3[0].Options[0], "Option A — Fast") {
		t.Fatalf("expected option label+desc, got %q", qs3[0].Options[0])
	}
}

func TestFormatPendingQuestionAnswers(t *testing.T) {
	qs := []PendingQuestion{
		{Question: "改造哪一端？", Options: []string{"桌面端", "Android"}, IsMultiSelect: false},
		{Question: "改造范围？", Options: []string{"视觉", "工作台"}, IsMultiSelect: true},
		{Question: "交付范围？", Options: []string{"仅代码", "重新打包"}, IsMultiSelect: false},
	}
	ans := []PendingQuestionAnswer{
		{QuestionIndex: 0, SelectedIndices: []int{0}},
		{QuestionIndex: 1, SelectedIndices: []int{0, 1}, OtherText: "额外优化暗色主题"},
		{QuestionIndex: 2, Skipped: true},
	}
	txt := FormatPendingQuestionAnswers(qs, ans)
	if !strings.Contains(txt, "Q1: 改造哪一端？") || !strings.Contains(txt, "A1: 桌面端") {
		t.Fatalf("unexpected Q1 formatting:\n%s", txt)
	}
	if !strings.Contains(txt, "A2: 视觉；工作台；额外优化暗色主题") {
		t.Fatalf("unexpected Q2 formatting:\n%s", txt)
	}
	if !strings.Contains(txt, "A3: （跳过") {
		t.Fatalf("unexpected Q3 formatting:\n%s", txt)
	}
}
