package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
)

// PendingQuestion represents one structured interactive question emitted by a local AI agent
// (Antigravity ask_question, Codex request_user_input, Claude AskUserQuestion).
type PendingQuestion struct {
	RequestID        string   `json:"request_id,omitempty"`
	Question         string   `json:"question"`
	Options          []string `json:"options,omitempty"`
	IsMultiSelect    bool     `json:"is_multi_select,omitempty"`
	RecommendedIndex int      `json:"recommended_index"` // 0-based recommended option index, or -1 if none
	Header           string   `json:"header,omitempty"`
}

// PendingQuestionAnswer captures the user's decision for a single PendingQuestion.
type PendingQuestionAnswer struct {
	QuestionIndex   int      `json:"question_index"`             // 0-based index into PendingQuestions
	SelectedIndices []int    `json:"selected_indices,omitempty"` // 0-based indices into Options
	SelectedOptions []string `json:"selected_options,omitempty"` // Chosen option labels
	OtherText       string   `json:"other_text,omitempty"`       // Custom free-text ("Other") response
	Skipped         bool     `json:"skipped,omitempty"`          // Explicitly skipped by user
}

// AgyConvAnswerReqPayload asks a node daemon to deliver the user's decision back to a paused
// Antigravity/Codex/Claude conversation waiting on ask_question.
type AgyConvAnswerReqPayload struct {
	RequestID      string                  `json:"request_id,omitempty"`
	ConversationID string                  `json:"conversation_id"`
	Agent          string                  `json:"agent,omitempty"`
	Title          string                  `json:"title,omitempty"`
	ProjectID      string                  `json:"project_id,omitempty"`
	ProjectName    string                  `json:"project_name,omitempty"`
	WorkingDir     string                  `json:"working_dir,omitempty"`
	Answers        []PendingQuestionAnswer `json:"answers"`
	SummaryText    string                  `json:"summary_text,omitempty"`
}

// AgyConvAnswerRespPayload reports whether the user's decision was delivered and verified.
type AgyConvAnswerRespPayload struct {
	ConversationID string `json:"conversation_id"`
	Delivered      bool   `json:"delivered"`
	Method         string `json:"method,omitempty"` // antigravity_card | composer_fallback | already_resolved | text_dispatch | error
	Verified       bool   `json:"verified,omitempty"`
	Message        string `json:"message,omitempty"`
	Error          string `json:"error,omitempty"`
}

// ParsePendingQuestionsFromArgs parses structured interactive questions from tool arguments.
// Handles both native JSON arrays (`[]any`) and JSON-encoded strings (as written by Antigravity
// `transcript.jsonl`), as well as Codex `request_user_input` and Claude `AskUserQuestion` shapes.
func ParsePendingQuestionsFromArgs(args map[string]any) []PendingQuestion {
	if len(args) == 0 {
		return nil
	}
	rawQ, ok := args["questions"]
	if !ok || rawQ == nil {
		// Single-question fallback shape: {"question": "...", "options": [...]}
		if qStr, ok := args["question"].(string); ok && strings.TrimSpace(qStr) != "" {
			if pq, ok := parseSinglePendingQuestionMap(args); ok {
				return []PendingQuestion{pq}
			}
		}
		return nil
	}
	return parseQuestionsAny(rawQ)
}

// ParsePendingQuestionsFromJSON parses structured interactive questions from a raw JSON string/bytes
// (such as Codex `function_call.arguments` or Claude `tool_use.input`).
func ParsePendingQuestionsFromJSON(raw []byte) []PendingQuestion {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil
	}
	// Direct array shape: `[{"question": ...}]`
	if strings.HasPrefix(trimmed, "[") {
		var arr []any
		if json.Unmarshal([]byte(trimmed), &arr) == nil {
			return parseQuestionsSlice(arr)
		}
		return nil
	}
	// Object wrapper shape: `{"questions": ...}`
	var obj map[string]any
	if json.Unmarshal([]byte(trimmed), &obj) == nil {
		return ParsePendingQuestionsFromArgs(obj)
	}
	// Double-encoded JSON string
	var unquoted string
	if json.Unmarshal([]byte(trimmed), &unquoted) == nil && unquoted != "" {
		return ParsePendingQuestionsFromJSON([]byte(unquoted))
	}
	return nil
}

func parseQuestionsAny(raw any) []PendingQuestion {
	switch v := raw.(type) {
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return nil
		}
		return ParsePendingQuestionsFromJSON([]byte(s))
	case []any:
		return parseQuestionsSlice(v)
	case json.RawMessage:
		return ParsePendingQuestionsFromJSON(v)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return nil
		}
		return ParsePendingQuestionsFromJSON(b)
	}
}

func parseQuestionsSlice(arr []any) []PendingQuestion {
	if len(arr) == 0 {
		return nil
	}
	out := make([]PendingQuestion, 0, len(arr))
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if pq, ok := parseSinglePendingQuestionMap(m); ok {
			out = append(out, pq)
		}
	}
	return out
}

func parseSinglePendingQuestionMap(m map[string]any) (PendingQuestion, bool) {
	qText := strings.TrimSpace(asString(m["question"]))
	if qText == "" {
		qText = strings.TrimSpace(asString(m["prompt"]))
	}
	if qText == "" {
		return PendingQuestion{}, false
	}

	multi := asBool(m["is_multi_select"]) || asBool(m["multiSelect"]) || asBool(m["multi_select"])
	header := strings.TrimSpace(asString(m["header"]))
	opts := parseQuestionOptions(m["options"])
	recIdx := -1
	for i, opt := range opts {
		low := strings.ToLower(opt)
		if strings.Contains(low, "(recommended)") || strings.Contains(low, "（recommended）") ||
			strings.HasPrefix(opt, "推荐") || strings.Contains(opt, "（推荐）") || strings.Contains(opt, "(推荐)") {
			recIdx = i
			break
		}
	}

	return PendingQuestion{
		Question:         qText,
		Options:          opts,
		IsMultiSelect:    multi,
		RecommendedIndex: recIdx,
		Header:           header,
	}, true
}

func parseQuestionOptions(raw any) []string {
	if raw == nil {
		return nil
	}
	var arr []any
	switch v := raw.(type) {
	case []any:
		arr = v
	case string:
		s := strings.TrimSpace(v)
		if strings.HasPrefix(s, "[") {
			_ = json.Unmarshal([]byte(s), &arr)
		}
	}
	if len(arr) == 0 {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		switch o := item.(type) {
		case string:
			if t := strings.TrimSpace(o); t != "" {
				out = append(out, t)
			}
		case map[string]any:
			label := strings.TrimSpace(asString(o["label"]))
			if label == "" {
				label = strings.TrimSpace(asString(o["text"]))
			}
			if label == "" {
				label = strings.TrimSpace(asString(o["value"]))
			}
			desc := strings.TrimSpace(asString(o["description"]))
			if label != "" && desc != "" && !strings.Contains(label, desc) {
				out = append(out, label+" — "+desc)
			} else if label != "" {
				out = append(out, label)
			} else if desc != "" {
				out = append(out, desc)
			}
		}
	}
	return out
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return strings.EqualFold(strings.TrimSpace(b), "true")
	}
	return false
}

// SummarizePendingQuestions builds a concise one-line headline suitable for blocker reasons & notifications.
func SummarizePendingQuestions(qs []PendingQuestion) string {
	if len(qs) == 0 {
		return ""
	}
	first := strings.TrimSpace(qs[0].Question)
	if len(qs) == 1 {
		return first
	}
	if first == "" {
		return fmt.Sprintf("共有 %d 个决策问题等待确认", len(qs))
	}
	return fmt.Sprintf("（共 %d 题）%s", len(qs), first)
}

// FormatPendingQuestionAnswers formats structured decisions into a clear, readable prompt
// suitable both for transcript logging and text-fallback delivery to non-card agents.
func FormatPendingQuestionAnswers(questions []PendingQuestion, answers []PendingQuestionAnswer) string {
	if len(answers) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, ans := range answers {
		qIdx := ans.QuestionIndex
		if qIdx < 0 {
			qIdx = i
		}
		var q *PendingQuestion
		if qIdx >= 0 && qIdx < len(questions) {
			q = &questions[qIdx]
		}
		if sb.Len() > 0 {
			sb.WriteString("\n")
		}
		if q != nil && strings.TrimSpace(q.Question) != "" {
			sb.WriteString(fmt.Sprintf("Q%d: %s\n", qIdx+1, strings.TrimSpace(q.Question)))
		}
		if ans.Skipped {
			sb.WriteString(fmt.Sprintf("A%d: （跳过，由你按推荐方案决定）", qIdx+1))
			continue
		}
		var chosen []string
		seen := map[string]bool{}
		addChoice := func(s string) {
			s = strings.TrimSpace(s)
			if s == "" || seen[s] {
				return
			}
			seen[s] = true
			chosen = append(chosen, s)
		}
		for _, s := range ans.SelectedOptions {
			addChoice(s)
		}
		if len(chosen) == 0 && q != nil {
			for _, idx := range ans.SelectedIndices {
				if idx >= 0 && idx < len(q.Options) {
					addChoice(q.Options[idx])
				}
			}
		}
		if ot := strings.TrimSpace(ans.OtherText); ot != "" {
			addChoice(ot)
		}
		if len(chosen) == 0 {
			sb.WriteString(fmt.Sprintf("A%d: （按推荐方案继续）", qIdx+1))
		} else {
			sb.WriteString(fmt.Sprintf("A%d: %s", qIdx+1, strings.Join(chosen, "；")))
		}
	}
	return strings.TrimSpace(sb.String())
}
