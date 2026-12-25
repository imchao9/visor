package macos

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/shared/protocol"
)

// AnswerAntigravityPendingQuestions delivers structured user answers back to an active
// Antigravity Desktop conversation paused on `ask_question`, verifying completion against
// the local transcript.jsonl before reporting success.
func AnswerAntigravityPendingQuestions(ctx context.Context, req protocol.AgyConvAnswerReqPayload) protocol.AgyConvAnswerRespPayload {
	convID := strings.TrimSpace(req.ConversationID)
	if !isSafeConvID(convID) {
		return protocol.AgyConvAnswerRespPayload{
			ConversationID: convID,
			Delivered:      false,
			Method:         "error",
			Error:          "invalid conversation_id",
		}
	}

	probe := probeAntigravityTranscript(convID)
	if !probe.HasPendingAskQuestion {
		return protocol.AgyConvAnswerRespPayload{
			ConversationID: convID,
			Delivered:      true,
			Method:         "already_resolved",
			Verified:       true,
			Message:        "该会话当前已无待决策问题（可能已在桌面端完成确认）",
		}
	}

	if runtime.GOOS != "darwin" {
		return protocol.AgyConvAnswerRespPayload{
			ConversationID: convID,
			Delivered:      false,
			Method:         "error",
			Error:          "desktop decision automation requires macOS",
		}
	}

	questions := probe.PendingQuestions
	summaryText := strings.TrimSpace(req.SummaryText)
	if summaryText == "" {
		summaryText = protocol.FormatPendingQuestionAnswers(questions, req.Answers)
	}

	convTitle := strings.TrimSpace(req.Title)
	if conv, ok := GetDesktopAntigravityConv(convID); ok && strings.TrimSpace(conv.Title) != "" {
		convTitle = strings.TrimSpace(conv.Title)
	}

	diag.Record("ask_answer", "start", map[string]any{
		"conv_id":         convID,
		"question_count":  len(questions),
		"answer_count":    len(req.Answers),
		"has_conv_title":  convTitle != "",
		"before_step_idx": probe.LastStepIndex,
	})

	// 1. Activate Antigravity Desktop without sending Esc (which could dismiss the open ask_question card).
	if err := activateAntigravityWindow(); err != nil {
		return protocol.AgyConvAnswerRespPayload{
			ConversationID: convID,
			Delivered:      false,
			Method:         "error",
			Error:          err.Error(),
		}
	}

	// 2. Check if the target ask_question card is already visible on any display; if not, switch via Cmd+K.
	disp, snap := locateAskCardOnDisplays(questions)
	if snap == nil && convTitle != "" {
		if err := switchAntigravityConversationNoEsc(convTitle); err == nil {
			disp, snap = locateAskCardOnDisplays(questions)
		}
	}
	if disp <= 0 {
		disp = 1
	}

	// Build indexed lookup of submitted answers.
	ansByIdx := make(map[int]protocol.PendingQuestionAnswer, len(req.Answers))
	for i, a := range req.Answers {
		idx := a.QuestionIndex
		if idx < 0 {
			idx = i
		}
		ansByIdx[idx] = a
	}

	// 3. Rewind multi-question widget to Q1 if user had navigated to Q2/Q3 (e.g. "← 2/3 →").
	totalQ := len(questions)
	if totalQ == 0 {
		totalQ = len(req.Answers)
	}
	if totalQ > 1 && snap != nil {
		curIdx := detectVisibleQuestionIndex(snap, questions)
		for step := 0; step < curIdx && step < totalQ; step++ {
			if !clickCardNavPrev(disp, snap) {
				_ = pressHotkeyMacOS([]string{"left"})
			}
			time.Sleep(240 * time.Millisecond)
			snap, _ = CaptureAXTree(disp, 90)
		}
	}

	// 4. Drive each question cleanly via AX element click (primary) or numbered shortcut (fallback).
	for qIdx := 0; qIdx < totalQ; qIdx++ {
		if ctx.Err() != nil {
			break
		}
		// Short-circuit if transcript already recorded the submitted answers.
		if curProbe := probeAntigravityTranscript(convID); !curProbe.HasPendingAskQuestion {
			break
		}

		ans, hasAns := ansByIdx[qIdx]
		if !hasAns {
			ans = protocol.PendingQuestionAnswer{QuestionIndex: qIdx, Skipped: true}
		}

		var q protocol.PendingQuestion
		if qIdx < len(questions) {
			q = questions[qIdx]
		}

		snap, _ = CaptureAXTree(disp, 90)
		beforeVisibleIdx := detectVisibleQuestionIndex(snap, questions)

		if ans.Skipped {
			if !clickCardActionButton(disp, snap, []string{"skip", "跳过"}) {
				if qIdx < totalQ-1 {
					if !clickCardNavNext(disp, snap) {
						_ = pressHotkeyMacOS([]string{"right"})
					}
				} else {
					_ = pressHotkeyMacOS([]string{"enter"})
				}
			}
			time.Sleep(320 * time.Millisecond)
			continue
		}

		// Select each chosen preset option.
		for _, optIdx := range ans.SelectedIndices {
			clicked := false
			if optIdx >= 0 && optIdx < len(q.Options) && snap != nil {
				if el, ok := findOptionAXElement(snap, q.Options[optIdx], optIdx+1); ok {
					if clickAXNormalized(disp, el) == nil {
						clicked = true
					}
				}
			}
			if !clicked && optIdx >= 0 && optIdx < 9 {
				_ = pressHotkeyMacOS([]string{strconv.Itoa(optIdx + 1)})
			}
			time.Sleep(240 * time.Millisecond)
		}

		// Fill custom "Other" text if provided.
		if other := strings.TrimSpace(ans.OtherText); other != "" {
			otherClicked := false
			if snap != nil {
				if el, ok := findOtherAXElement(snap, len(q.Options)+1); ok {
					if clickAXNormalized(disp, el) == nil {
						otherClicked = true
					}
				}
			}
			if !otherClicked && len(q.Options)+1 <= 9 {
				_ = pressHotkeyMacOS([]string{strconv.Itoa(len(q.Options) + 1)})
			}
			time.Sleep(260 * time.Millisecond)
			_ = typeTextMacOS(other)
			time.Sleep(240 * time.Millisecond)
		}

		// Verify whether single-select already auto-advanced to next question or completed the card.
		time.Sleep(220 * time.Millisecond)
		if curProbe := probeAntigravityTranscript(convID); !curProbe.HasPendingAskQuestion {
			break
		}
		afterSnap, _ := CaptureAXTree(disp, 90)
		afterVisibleIdx := detectVisibleQuestionIndex(afterSnap, questions)
		autoAdvanced := !q.IsMultiSelect && strings.TrimSpace(ans.OtherText) == "" &&
			beforeVisibleIdx >= 0 && afterVisibleIdx >= 0 && afterVisibleIdx != beforeVisibleIdx

		if !autoAdvanced {
			if !clickCardActionButton(disp, afterSnap, []string{"continue", "submit", "confirm", "继续", "提交", "确认"}) {
				_ = pressHotkeyMacOS([]string{"enter"})
			}
			time.Sleep(340 * time.Millisecond)
		}
	}

	// 5. Poll transcript.jsonl up to 4.5s to verify Antigravity accepted the ask_question response.
	if waitAskQuestionCleared(ctx, convID, 4500*time.Millisecond) {
		diag.Record("ask_answer", "verified_card", map[string]any{"conv_id": convID})
		return protocol.AgyConvAnswerRespPayload{
			ConversationID: convID,
			Delivered:      true,
			Method:         "antigravity_card",
			Verified:       true,
			Message:        "已提交决策到 Antigravity 答题卡，任务已恢复执行",
		}
	}

	// 6. Safe fallback: send formatted Q/A text directly into the Antigravity bottom composer
	// so even if the ask_question card was unfocused or collapsed, the model still receives the decision.
	if summaryText != "" && ctx.Err() == nil {
		snap, _ = CaptureAXTree(disp, 90)
		focusedComposer := false
		if snap != nil {
			if el, ok := findComposerAXElement(snap); ok {
				if clickAXNormalized(disp, el) == nil {
					focusedComposer = true
				}
			}
		}
		if !focusedComposer {
			_ = pressHotkeyMacOS([]string{"cmd", "l"})
		}
		time.Sleep(260 * time.Millisecond)
		if err := typeTextMacOS(summaryText); err == nil {
			time.Sleep(260 * time.Millisecond)
			_ = pressHotkeyMacOS([]string{"enter"})
			if waitAskQuestionCleared(ctx, convID, 3800*time.Millisecond) {
				diag.Record("ask_answer", "verified_composer_fallback", map[string]any{"conv_id": convID})
				return protocol.AgyConvAnswerRespPayload{
					ConversationID: convID,
					Delivered:      true,
					Method:         "composer_fallback",
					Verified:       true,
					Message:        "已通过会话输入框回传决策，任务已恢复执行",
				}
			}
		}
	}

	diag.Record("ask_answer", "unverified", map[string]any{"conv_id": convID})
	return protocol.AgyConvAnswerRespPayload{
		ConversationID: convID,
		Delivered:      false,
		Method:         "error",
		Verified:       false,
		Error:          "未能确认 Antigravity 已接收决策（可能缺少辅助功能权限或窗口焦点切换失败），请重试或点击「远程控屏」手动确认",
	}
}

func activateAntigravityWindow() error {
	alreadyRunning := exec.Command("pgrep", "-ix", "Antigravity").Run() == nil
	if err := exec.Command("open", "-a", "Antigravity").Run(); err != nil {
		return fmt.Errorf("打开 Antigravity 失败: %w", err)
	}
	if alreadyRunning {
		time.Sleep(420 * time.Millisecond)
	} else {
		time.Sleep(2000 * time.Millisecond)
	}
	_ = exec.Command("osascript", "-e", `tell application "Antigravity" to activate`).Run()
	time.Sleep(450 * time.Millisecond)
	return nil
}

func switchAntigravityConversationNoEsc(convTitle string) error {
	if err := pressHotkeyMacOS([]string{"cmd", "k"}); err != nil {
		return err
	}
	time.Sleep(450 * time.Millisecond)
	_ = pressHotkeyMacOS([]string{"cmd", "a"})
	time.Sleep(100 * time.Millisecond)
	if err := typeTextMacOS(convTitle); err != nil {
		return err
	}
	time.Sleep(500 * time.Millisecond)
	if err := pressHotkeyMacOS([]string{"enter"}); err != nil {
		return err
	}
	time.Sleep(850 * time.Millisecond)
	return nil
}

func waitAskQuestionCleared(ctx context.Context, convID string, maxWait time.Duration) bool {
	deadline := time.Now().Add(maxWait)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return false
		}
		if p := probeAntigravityTranscript(convID); !p.HasPendingAskQuestion {
			return true
		}
		time.Sleep(350 * time.Millisecond)
	}
	return !probeAntigravityTranscript(convID).HasPendingAskQuestion
}

func locateAskCardOnDisplays(questions []protocol.PendingQuestion) (int, *AXSnapshot) {
	displays := ListDisplays()
	if len(displays) == 0 {
		displays = []protocol.DisplayInfo{{Index: 1}}
	}
	for _, d := range displays {
		snap, err := CaptureAXTree(d.Index, 90)
		if err != nil || snap == nil || len(snap.Elements) == 0 {
			continue
		}
		if detectVisibleQuestionIndex(snap, questions) >= 0 || hasAskCardControls(snap) {
			return d.Index, snap
		}
	}
	return 0, nil
}

func hasAskCardControls(snap *AXSnapshot) bool {
	if snap == nil {
		return false
	}
	hasSkip := false
	hasContinue := false
	for _, el := range snap.Elements {
		l := strings.ToLower(strings.TrimSpace(el.Label))
		if l == "skip" || l == "跳过" {
			hasSkip = true
		}
		if strings.HasPrefix(l, "continue") || strings.HasPrefix(l, "submit") || l == "继续" || l == "提交" {
			hasContinue = true
		}
	}
	return hasSkip && hasContinue
}

func detectVisibleQuestionIndex(snap *AXSnapshot, questions []protocol.PendingQuestion) int {
	if snap == nil || len(questions) == 0 {
		return -1
	}
	// 1. Check explicit "k/N" pager indicator (e.g. "2/3")
	totalStr := strconv.Itoa(len(questions))
	for _, el := range snap.Elements {
		txt := strings.TrimSpace(el.Label + " " + el.Value)
		for i := range questions {
			needle := fmt.Sprintf("%d/%s", i+1, totalStr)
			if strings.Contains(txt, needle) {
				return i
			}
		}
	}
	// 2. Match question or option text snippets in visible AX tree
	for i, q := range questions {
		qKey := normalizeMatchSnippet(q.Question, 14)
		if qKey != "" {
			for _, el := range snap.Elements {
				hay := strings.ToLower(el.Label + " " + el.Value)
				if strings.Contains(hay, qKey) {
					return i
				}
			}
		}
		for _, opt := range q.Options {
			oKey := normalizeMatchSnippet(stripRecommendedPrefix(opt), 12)
			if oKey == "" {
				continue
			}
			for _, el := range snap.Elements {
				hay := strings.ToLower(el.Label + " " + el.Value)
				if strings.Contains(hay, oKey) {
					return i
				}
			}
		}
	}
	return -1
}

func stripRecommendedPrefix(opt string) string {
	s := strings.TrimSpace(opt)
	for _, pref := range []string{"(Recommended)", "(recommended)", "（Recommended）", "(推荐)", "（推荐）"} {
		s = strings.TrimSpace(strings.TrimPrefix(s, pref))
	}
	return s
}

func normalizeMatchSnippet(raw string, maxRunes int) string {
	s := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(raw)), " "))
	rs := []rune(s)
	if len(rs) < 4 {
		return s
	}
	if len(rs) > maxRunes {
		return string(rs[:maxRunes])
	}
	return s
}

func findOptionAXElement(snap *AXSnapshot, optText string, oneBasedIdx int) (AXElement, bool) {
	if snap == nil {
		return AXElement{}, false
	}
	clean := normalizeMatchSnippet(stripRecommendedPrefix(optText), 14)
	if clean != "" {
		for _, el := range snap.Elements {
			hay := strings.ToLower(el.Label + " " + el.Value)
			if strings.Contains(hay, clean) {
				return el, true
			}
		}
	}
	idxPrefix := strconv.Itoa(oneBasedIdx) + " "
	for _, el := range snap.Elements {
		l := strings.TrimSpace(el.Label)
		if strings.HasPrefix(l, idxPrefix) && el.Y > 0.25 && el.Y < 0.88 {
			return el, true
		}
	}
	return AXElement{}, false
}

func findOtherAXElement(snap *AXSnapshot, oneBasedIdx int) (AXElement, bool) {
	if snap == nil {
		return AXElement{}, false
	}
	for _, el := range snap.Elements {
		hay := strings.ToLower(el.Label + " " + el.Value)
		if strings.Contains(hay, "other (write") || strings.Contains(hay, "write your answer") || strings.Contains(hay, "其他") {
			return el, true
		}
	}
	return findOptionAXElement(snap, "", oneBasedIdx)
}

func findComposerAXElement(snap *AXSnapshot) (AXElement, bool) {
	if snap == nil {
		return AXElement{}, false
	}
	for _, el := range snap.Elements {
		hay := strings.ToLower(el.Label + " " + el.Value)
		if strings.Contains(hay, "ask anything") || strings.Contains(hay, "@ to mention") {
			return el, true
		}
	}
	return AXElement{}, false
}

func clickCardActionButton(disp int, snap *AXSnapshot, keywords []string) bool {
	if snap == nil {
		return false
	}
	for _, el := range snap.Elements {
		l := strings.ToLower(strings.TrimSpace(el.Label))
		if l == "" {
			continue
		}
		for _, kw := range keywords {
			if l == kw || strings.HasPrefix(l, kw+" ") || strings.Contains(l, kw) {
				if clickAXNormalized(disp, el) == nil {
					return true
				}
			}
		}
	}
	return false
}

func clickCardNavPrev(disp int, snap *AXSnapshot) bool {
	return clickCardActionButton(disp, snap, []string{"previous question", "previous", "prev", "←", "上一题"})
}

func clickCardNavNext(disp int, snap *AXSnapshot) bool {
	return clickCardActionButton(disp, snap, []string{"next question", "next", "→", "下一题"})
}

func clickAXNormalized(disp int, el AXElement) error {
	return ExecuteGUIAction(protocol.ComputerUseAction{
		Action:  "click",
		Display: disp,
		XNorm:   el.CX,
		YNorm:   el.CY,
	})
}
