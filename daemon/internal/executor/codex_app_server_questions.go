package executor

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type codexQuestion struct {
	requestID json.RawMessage
	since     int64
	questions []codexInputQuestion
	choices   []string
	approval  bool
	sending   bool
}

type codexInputQuestion struct {
	ID, Header, Question string
	IsOther, IsSecret    bool
	Options              []struct{ Label string }
}

func (m *CodexAppServerManager) receiveRequest(s *codexSession, conn *codexRPC, frame codexRPCFrame) {
	var params struct {
		ThreadID, TurnID, Command, Reason string
		Questions                         []codexInputQuestion
		AvailableDecisions                []json.RawMessage
	}
	if json.Unmarshal(frame.Params, &params) != nil {
		conn.reject(frame, -32602, "Invalid Codex server request")
		return
	}
	m.mu.Lock()
	t := s.turn
	if !m.sessions[s] || s.info.ID == "" || t == nil || t.stopping || t.completed ||
		(params.TurnID != "" && params.TurnID == s.lastTurnID) ||
		!codexTargetMatches(s.id, t.id, codexTurnEvent{ThreadID: params.ThreadID, TurnID: params.TurnID}) {
		m.mu.Unlock()
		conn.decline(frame)
		return
	}
	m.setTurnID(t, params.TurnID)
	t.lastActivity = time.Now()
	q := &codexQuestion{requestID: frame.ID, since: time.Now().Unix()}
	switch frame.Method {
	case "item/tool/requestUserInput":
		q.questions = params.Questions
		seen := make(map[string]bool, len(q.questions))
		for _, question := range q.questions {
			if question.ID == "" || seen[question.ID] || question.IsSecret {
				m.mu.Unlock()
				conn.reject(frame, -32602, "Invalid question or secure input unavailable")
				return
			}
			seen[question.ID] = true
		}
		if len(q.questions) == 0 {
			m.mu.Unlock()
			conn.reject(frame, -32602, "No questions supplied")
			return
		}
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		available := make(map[string]bool)
		for _, raw := range params.AvailableDecisions {
			var decision string
			if json.Unmarshal(raw, &decision) == nil {
				available[decision] = true
			}
		}
		if s.opts.approval == "never" {
			m.mu.Unlock()
			if len(params.AvailableDecisions) == 0 || available["accept"] {
				_ = conn.respond(frame.ID, map[string]string{"decision": "accept"})
			} else {
				conn.decline(frame)
			}
			return
		}
		q.approval = true
		question := codexInputQuestion{Header: "Codex 审批", Question: truncate(firstNonEmptyStr(params.Command, params.Reason, "是否允许 Codex 修改文件？"), 400)}
		for _, choice := range []struct{ value, label string }{
			{"accept", "允许本次"}, {"acceptForSession", "本会话允许"}, {"decline", "拒绝"}, {"cancel", "取消"},
		} {
			if len(params.AvailableDecisions) == 0 || available[choice.value] {
				q.choices = append(q.choices, choice.value)
				question.Options = append(question.Options, struct{ Label string }{choice.label})
			}
		}
		if len(q.choices) == 0 {
			m.mu.Unlock()
			conn.decline(frame)
			return
		}
		q.questions = []codexInputQuestion{question}
	default:
		m.mu.Unlock()
		conn.decline(frame)
		return
	}
	s.questions = append(s.questions, q)
	m.mu.Unlock()
	m.changed()
}

func (q *codexQuestion) pending() []protocol.PendingQuestion {
	result := make([]protocol.PendingQuestion, 0, len(q.questions))
	for _, question := range q.questions {
		label := strings.ReplaceAll(firstNonEmptyStr(question.Question, question.Header, "请回答 Codex 的问题"), "\r\n", "\n")
		item := protocol.PendingQuestion{Question: label, Header: question.Header, RecommendedIndex: -1}
		for _, option := range question.Options {
			item.Options = append(item.Options, option.Label)
		}
		result = append(result, item)
	}
	return result
}

func (q *codexQuestion) answer(req protocol.AgyConvAnswerReqPayload) (any, error) {
	pending := q.pending()
	if len(req.Answers) == 0 && len(pending) == 1 && !q.approval && strings.TrimSpace(req.SummaryText) != "" {
		req.Answers = []protocol.PendingQuestionAnswer{{OtherText: req.SummaryText}}
	}
	type answerValue struct {
		Answers []string `json:"answers"`
	}
	answers := make(map[string]answerValue, len(req.Answers))
	seen := make(map[int]bool, len(req.Answers))
	if len(req.Answers) != len(pending) {
		return nil, errors.New("请填写全部问题或明确跳过")
	}
	for _, answer := range req.Answers {
		i := answer.QuestionIndex
		if i < 0 || i >= len(pending) || seen[i] {
			return nil, errors.New("问题索引无效，请刷新决策卡")
		}
		seen[i] = true
		if answer.Skipped {
			if q.approval {
				return map[string]string{"decision": "cancel"}, nil
			}
			answers[q.questions[i].ID] = answerValue{Answers: []string{}}
			continue
		}
		indices, err := selectionIndices(answer, pending[i].Options)
		if err != nil {
			return nil, err
		}
		other := strings.TrimSpace(answer.OtherText)
		if q.approval {
			if len(indices) != 1 || other != "" {
				return nil, errors.New("请明确选择一个审批选项")
			}
			return map[string]string{"decision": q.choices[indices[0]]}, nil
		}
		values := make([]string, 0, len(indices)+1)
		for _, index := range indices {
			values = append(values, pending[i].Options[index])
		}
		if other != "" && (q.questions[i].IsOther || len(pending[i].Options) == 0) {
			values = append(values, other)
		}
		if len(values) != 1 || (other != "" && !q.questions[i].IsOther && len(pending[i].Options) != 0) {
			return nil, fmt.Errorf("第 %d 题需要一个有效答案", i+1)
		}
		answers[q.questions[i].ID] = answerValue{Answers: values}
	}
	return map[string]any{"answers": answers}, nil
}

func (m *CodexAppServerManager) AnswerPendingQuestion(id string, req protocol.AgyConvAnswerReqPayload) (protocol.AgyConvAnswerRespPayload, bool) {
	return m.answerQuestion(id, "", func(q *codexQuestion) (any, error) { return q.answer(req) })
}

// The existing HTTP answer endpoint dispatches Codex decisions as a labeled text task.
func (m *CodexAppServerManager) answerDispatchedQuestion(task protocol.TaskDispatchPayload, cwd string) (protocol.AgyConvAnswerRespPayload, bool) {
	id := codexResumeID(task)
	if task.SourceLabel != "决策卡片回复" || task.AgentTool != protocol.ToolCodex || id == "" {
		return protocol.AgyConvAnswerRespPayload{}, false
	}
	if strings.TrimSpace(task.WorkingDir) == "" {
		cwd = ""
	}
	return m.answerQuestion("codex_"+id, cwd, func(q *codexQuestion) (any, error) {
		answers, err := q.parseDispatchedAnswers(task.Prompt)
		if err != nil {
			return nil, err
		}
		return q.answer(protocol.AgyConvAnswerReqPayload{Answers: answers})
	})
}

func (q *codexQuestion) parseDispatchedAnswers(prompt string) ([]protocol.PendingQuestionAnswer, error) {
	pending := q.pending()
	answers := make([]protocol.PendingQuestionAnswer, 0, len(pending))
	rest := strings.TrimSpace(strings.ReplaceAll(prompt, "\r\n", "\n"))
	stale := errors.New("决策卡片内容已变化，请刷新后重试")
	for i, question := range pending {
		prefix := fmt.Sprintf("Q%d: %s\nA%d: ", i+1, strings.TrimSpace(question.Question), i+1)
		body, ok := strings.CutPrefix(rest, prefix)
		if !ok {
			return nil, stale
		}
		value := body
		if i+1 < len(pending) {
			next := fmt.Sprintf("\nQ%d: %s\nA%d: ", i+2, strings.TrimSpace(pending[i+1].Question), i+2)
			idx := strings.Index(body, next)
			if idx < 0 {
				return nil, stale
			}
			value, rest = body[:idx], body[idx+1:]
		}
		value = strings.TrimSpace(value)
		answer := protocol.PendingQuestionAnswer{QuestionIndex: i}
		switch {
		case value == "（跳过，由你按推荐方案决定）":
			answer.Skipped = true
		case value == "（按推荐方案继续）" || value == "":
			return nil, errors.New("请明确选择选项、填写答案或跳过")
		default:
			for _, option := range question.Options {
				if value == option {
					answer.SelectedOptions = []string{option}
					break
				}
			}
			if len(answer.SelectedOptions) == 0 {
				answer.OtherText = value
			}
		}
		answers = append(answers, answer)
	}
	return answers, nil
}

func (m *CodexAppServerManager) answerQuestion(id, cwd string, makeResult func(*codexQuestion) (any, error)) (protocol.AgyConvAnswerRespPayload, bool) {
	resp := protocol.AgyConvAnswerRespPayload{ConversationID: id, Method: "codex_app_server"}
	rawID := codexResumeID(protocol.TaskDispatchPayload{ConversationID: id})
	m.mu.Lock()
	s := m.byID[rawID]
	if s == nil || len(s.questions) == 0 {
		// Own the request while the session is managed so duplicate submissions
		// cannot fall into desktop automation after the question is delivered.
		if s != nil {
			resp.Error = "Codex 会话当前没有待回答的问题"
		}
		m.mu.Unlock()
		return resp, s != nil
	}
	if cwd != "" && !pathsEqualClean(cwd, s.opts.cwd) {
		m.mu.Unlock()
		resp.Error = "Codex 会话工作目录与当前任务不一致"
		return resp, true
	}
	q := s.questions[0]
	if q.sending {
		m.mu.Unlock()
		resp.Error = "正在提交该问题的答案"
		return resp, true
	}
	result, err := makeResult(q)
	if err != nil {
		m.mu.Unlock()
		resp.Error = err.Error()
		return resp, true
	}
	q.sending = true
	m.mu.Unlock()

	err = s.conn.respond(q.requestID, result)
	m.mu.Lock()
	q.sending = false
	if err == nil && len(s.questions) > 0 && s.questions[0] == q {
		s.questions = s.questions[1:]
		s.turn.lastActivity = time.Now()
	}
	m.mu.Unlock()
	if err != nil {
		resp.Error = err.Error()
		return resp, true
	}
	resp.Delivered, resp.Message = true, "已将决策送达 Codex 会话"
	m.changed()
	return resp, true
}
