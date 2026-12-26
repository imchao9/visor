package macos

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/imchao9/visor/shared/protocol"
)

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
