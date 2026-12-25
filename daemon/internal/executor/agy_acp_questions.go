package executor

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/imchao9/visor/shared/protocol"
)

type agyACPQuestion struct {
	id        json.RawMessage
	since     int64
	questions []protocol.PendingQuestion
	fields    []agyFormField
	options   []agyPermissionOption
}

type agyPermissionOption struct {
	ID   string `json:"optionId"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type agyFormField struct {
	key      string
	required bool
	schema   agyFormSchema
	values   []any
}

type agyFormSchema struct {
	Type        string         `json:"type"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Enum        []any          `json:"enum"`
	EnumNames   []string       `json:"enumNames"`
	Default     any            `json:"default"`
	Pattern     string         `json:"pattern"`
	Minimum     *float64       `json:"minimum"`
	Maximum     *float64       `json:"maximum"`
	MinLength   *int           `json:"minLength"`
	MaxLength   *int           `json:"maxLength"`
	MinItems    *int           `json:"minItems"`
	MaxItems    *int           `json:"maxItems"`
	Items       *agyFormSchema `json:"items"`
	OneOf       []struct {
		Title string `json:"title"`
		Value any    `json:"const"`
	} `json:"oneOf"`
	AnyOf []struct {
		Title string `json:"title"`
		Value any    `json:"const"`
	} `json:"anyOf"`
}

func boundedFormSize(value int, low, high *int) bool {
	return (low == nil || value >= *low) && (high == nil || value <= *high)
}

func (field agyFormField) textValue(text string) (any, error) {
	schema := field.schema
	if schema.Pattern != "" {
		pattern, err := regexp.Compile(schema.Pattern)
		if err != nil || !pattern.MatchString(text) {
			return nil, errors.New("文本格式与表单要求不匹配")
		}
	}
	if !boundedFormSize(len([]rune(text)), schema.MinLength, schema.MaxLength) {
		return nil, errors.New("文本长度超出表单范围")
	}
	switch schema.Type {
	case "integer", "number":
		value, err := strconv.ParseFloat(text, 64)
		if err != nil || !json.Valid([]byte(text)) || (schema.Type == "integer" && value != float64(int64(value))) ||
			(schema.Minimum != nil && value < *schema.Minimum) || (schema.Maximum != nil && value > *schema.Maximum) {
			return nil, errors.New("请填写表单范围内的数字")
		}
		return value, nil
	case "", "string":
		return text, nil
	default:
		return nil, errors.New("此字段需要选择表单提供的选项")
	}
}

func cloneAgyQuestions(questions []protocol.PendingQuestion) []protocol.PendingQuestion {
	result := append([]protocol.PendingQuestion(nil), questions...)
	for i := range result {
		result[i].Options = append([]string(nil), result[i].Options...)
	}
	return result
}

func agyACPForm(raw json.RawMessage) *agyACPQuestion {
	var params struct {
		Mode    string `json:"mode"`
		Message string `json:"message"`
		Schema  struct {
			Properties map[string]agyFormSchema `json:"properties"`
			Required   []string                 `json:"required"`
		} `json:"requestedSchema"`
	}
	if json.Unmarshal(raw, &params) != nil || params.Mode != "form" {
		return nil
	}
	q := &agyACPQuestion{fields: []agyFormField{}}
	keys := make([]string, 0, len(params.Schema.Properties))
	for key := range params.Schema.Properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		schema := params.Schema.Properties[key]
		field := agyFormField{key: key, schema: schema, required: slices.Contains(params.Schema.Required, key)}
		question := protocol.PendingQuestion{
			Question: firstNonEmptyStr(schema.Description, schema.Title, params.Message, key),
			Header:   schema.Title, RecommendedIndex: -1, IsMultiSelect: schema.Type == "array",
		}
		choices := schema
		if question.IsMultiSelect && schema.Items != nil {
			choices = *schema.Items
		}
		for index, value := range choices.Enum {
			label := fmt.Sprint(value)
			if index < len(choices.EnumNames) {
				label = firstNonEmptyStr(choices.EnumNames[index], label)
			}
			field.values = append(field.values, value)
			question.Options = append(question.Options, label)
		}
		for _, choice := range append(choices.OneOf, choices.AnyOf...) {
			field.values = append(field.values, choice.Value)
			question.Options = append(question.Options, firstNonEmptyStr(choice.Title, fmt.Sprint(choice.Value)))
		}
		if schema.Type == "boolean" && len(field.values) == 0 {
			field.values = []any{true, false}
			question.Options = []string{"是", "否"}
		}
		if schema.Default != nil {
			for i, value := range field.values {
				if fmt.Sprint(value) == fmt.Sprint(schema.Default) {
					question.RecommendedIndex = i
					break
				}
			}
		}
		q.fields = append(q.fields, field)
		q.questions = append(q.questions, question)
	}
	if len(q.questions) == 0 {
		q.questions = []protocol.PendingQuestion{{
			Question: firstNonEmptyStr(params.Message, "请确认是否继续"),
			Options:  []string{"继续", "拒绝"}, RecommendedIndex: -1,
		}}
	}
	return q
}

func agyPermissionResult(optionID string) map[string]any {
	outcome := map[string]string{"outcome": "cancelled"}
	if optionID != "" {
		outcome = map[string]string{"outcome": "selected", "optionId": optionID}
	}
	return map[string]any{"outcome": outcome}
}

func agyPermissionQuestion(raw json.RawMessage, auto bool) (*agyACPQuestion, map[string]any) {
	return acpPermissionQuestion(raw, auto, "是否允许 Antigravity 执行此操作？")
}

func acpPermissionQuestion(raw json.RawMessage, auto bool, defaultLabel string) (*agyACPQuestion, map[string]any) {
	var request struct {
		ToolCall struct {
			ID       string         `json:"toolCallId"`
			Title    string         `json:"title"`
			RawInput map[string]any `json:"rawInput"`
		} `json:"toolCall"`
		Options []agyPermissionOption `json:"options"`
	}
	if json.Unmarshal(raw, &request) != nil {
		return nil, agyPermissionResult("")
	}
	tool := request.ToolCall
	interaction := strings.HasPrefix(tool.ID, "interaction_")
	if auto && !interaction {
		for _, opt := range request.Options {
			if opt.Kind == "allow_once" && opt.ID != "" {
				return nil, agyPermissionResult(opt.ID)
			}
		}
	}
	label := firstNonEmptyStr(acpString(tool.RawInput, "question", "message"), tool.Title, defaultLabel)
	q := &agyACPQuestion{}
	question := protocol.PendingQuestion{Question: label, RecommendedIndex: -1}
	for _, opt := range request.Options {
		if opt.ID != "" {
			q.options = append(q.options, opt)
			question.Options = append(question.Options, firstNonEmptyStr(opt.Name, opt.ID))
		}
	}
	if len(q.options) == 0 {
		return nil, agyPermissionResult("")
	}
	q.questions = []protocol.PendingQuestion{question}
	return q, nil
}

func selectionIndices(answer protocol.PendingQuestionAnswer, options []string) ([]int, error) {
	indices := append([]int(nil), answer.SelectedIndices...)
	for _, index := range indices {
		if index < 0 || index >= len(options) {
			return nil, errors.New("所选选项不存在")
		}
	}
	for _, label := range answer.SelectedOptions {
		index := slices.Index(options, label)
		if index < 0 {
			return nil, errors.New("所选选项已变化，请刷新决策卡")
		}
		if !slices.Contains(indices, index) {
			indices = append(indices, index)
		}
	}
	return indices, nil
}

func (q *agyACPQuestion) answer(req protocol.AgyConvAnswerReqPayload) (any, error) {
	if q.fields == nil {
		if len(req.Answers) != 1 || req.Answers[0].QuestionIndex != 0 {
			return nil, errors.New("请明确选择一个权限选项")
		}
		answer := req.Answers[0]
		if answer.Skipped {
			return agyPermissionResult(""), nil
		}
		indices, err := selectionIndices(answer, q.questions[0].Options)
		if err != nil || len(indices) != 1 {
			return nil, errors.New("请明确选择一个权限选项")
		}
		return agyPermissionResult(q.options[indices[0]].ID), nil
	}
	if len(q.fields) == 0 {
		if len(req.Answers) != 1 || req.Answers[0].QuestionIndex != 0 {
			return nil, errors.New("请明确选择是否继续")
		}
		indices, err := selectionIndices(req.Answers[0], q.questions[0].Options)
		if req.Answers[0].Skipped {
			return map[string]string{"action": "cancel"}, nil
		}
		if err != nil || len(indices) != 1 {
			return nil, errors.New("请明确选择是否继续")
		}
		if indices[0] == 1 {
			return map[string]string{"action": "decline"}, nil
		}
		return map[string]any{"action": "accept", "content": map[string]any{}}, nil
	}
	answers := req.Answers
	if len(answers) == 0 && len(q.fields) == 1 && len(q.fields[0].values) == 0 && strings.TrimSpace(req.SummaryText) != "" {
		answers = []protocol.PendingQuestionAnswer{{QuestionIndex: 0, OtherText: req.SummaryText}}
	}
	content := make(map[string]any, len(answers))
	seen := make(map[int]bool, len(answers))
	skipped := 0
	for _, answer := range answers {
		i := answer.QuestionIndex
		if i < 0 || i >= len(q.fields) || seen[i] {
			return nil, errors.New("问题索引无效，请刷新决策卡")
		}
		seen[i] = true
		if answer.Skipped {
			skipped++
			continue
		}
		field := q.fields[i]
		indices, err := selectionIndices(answer, q.questions[i].Options)
		if err != nil {
			return nil, err
		}
		if q.questions[i].IsMultiSelect {
			if strings.TrimSpace(answer.OtherText) != "" || !boundedFormSize(len(indices), field.schema.MinItems, field.schema.MaxItems) {
				return nil, errors.New("多选题的选项数量或类型无效")
			}
			values := make([]any, 0, len(indices))
			for _, idx := range indices {
				values = append(values, field.values[idx])
			}
			content[field.key] = values
		} else if len(indices) == 1 && answer.OtherText == "" {
			content[field.key] = field.values[indices[0]]
		} else if len(indices) == 0 && len(field.values) == 0 && answer.OtherText != "" {
			value, err := field.textValue(answer.OtherText)
			if err != nil {
				return nil, err
			}
			content[field.key] = value
		} else {
			return nil, errors.New("请按表单要求填写选项或文本")
		}
	}
	if skipped == len(q.fields) {
		return map[string]string{"action": "decline"}, nil
	}
	for _, field := range q.fields {
		if _, present := content[field.key]; !present && field.required {
			return nil, errors.New("请填写全部必答项")
		}
	}
	return map[string]any{"action": "accept", "content": content}, nil
}
