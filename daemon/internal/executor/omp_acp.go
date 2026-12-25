package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/shared/protocol"
)

const ompACPIdleTTL = 10 * time.Minute

var errOMPACPHandshake = errors.New("OMP ACP 启动或握手失败")
var errOMPACPBusy = errors.New("OMP 会话正在处理另一条指令")

type OMPACPManager struct {
	mu       sync.Mutex
	sessions map[string]*ompACPSession
	onChange func()
	closed   bool
}

type ompACPOptions struct {
	bin, cwd, memory string
}

type ompACPSession struct {
	opts      ompACPOptions
	id        string
	conn      *agyACPConn
	steering  bool
	canClose  bool
	busy      bool
	steers    int
	effort    string
	idle      *time.Timer
	idleEpoch uint64
	info      protocol.LocalAgentTask
	turn      *ompOutput
	pending   []ompDecision
}

type ompDecision struct {
	token    string
	question *agyACPQuestion
}

func (m *OMPACPManager) SetStateChangeCallback(callback func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onChange = callback
}

func (m *OMPACPManager) changed() {
	m.mu.Lock()
	callback := m.onChange
	m.mu.Unlock()
	if callback != nil {
		callback()
	}
}

func (m *OMPACPManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for _, session := range m.sessions {
		if session.idle != nil {
			session.idle.Stop()
		}
		if session.conn != nil {
			session.conn.close()
		}
	}
	clear(m.sessions)
}

func (m *OMPACPManager) sessionDir(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.sessions[id]; s != nil {
		return s.opts.cwd
	}
	return ""
}

// Reserve the durable ID before opening a process so two dispatches cannot load
// the same session and write concurrently.
func (m *OMPACPManager) acquire(key string, opts ompACPOptions) (*ompACPSession, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, false, context.Canceled
	}
	if s := m.sessions[key]; s != nil {
		if s.busy || s.steers > 0 {
			return nil, false, errOMPACPBusy
		}
		if s.opts.cwd != opts.cwd {
			return nil, false, errors.New("OMP 会话的工作目录与当前派发不一致")
		}
		s.idle.Stop()
		s.idleEpoch++
		if s.opts == opts {
			select {
			case <-s.conn.done:
			default:
				s.busy = true
				return s, true, nil
			}
		}
		s.conn.close()
	}
	if m.sessions == nil {
		m.sessions = make(map[string]*ompACPSession)
	}
	s := &ompACPSession{opts: opts, busy: true}
	m.sessions[key] = s
	return s, false, nil
}

func (m *OMPACPManager) finish(key string, s *ompACPSession, reuse bool) {
	m.mu.Lock()
	s.turn, s.pending = nil, nil
	s.info.UpdatedAt = time.Now().Unix()
	if m.sessions[key] == s {
		if !reuse {
			// Keep the reservation until cancel/close has settled.
			m.mu.Unlock()
			s.close()
			m.mu.Lock()
			if m.sessions[key] == s {
				delete(m.sessions, key)
			}
		} else {
			s.busy = false
			s.idleEpoch++
			epoch := s.idleEpoch
			s.idle = time.AfterFunc(ompACPIdleTTL, func() {
				m.mu.Lock()
				if m.sessions[key] == s && s.idleEpoch == epoch && !s.busy && s.steers == 0 {
					s.conn.close()
					delete(m.sessions, key)
				}
				m.mu.Unlock()
			})
		}
	}
	m.mu.Unlock()
	m.changed()
}

func (s *ompACPSession) close() {
	if s.conn == nil {
		return
	}
	defer s.conn.close()
	if s.canClose && s.id != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = s.call(ctx, "session/close", map[string]string{"sessionId": s.id}, nil)
	}
}

func (s *ompACPSession) call(ctx context.Context, method string, params, result any) error {
	return s.conn.callRPC(ctx, method, params, result, false)
}

func (m *OMPACPManager) open(ctx context.Context, key, resumeID string, s *ompACPSession) (string, error) {
	// The launch form of OMP's ACP mode accepts system-prompt flags. The
	// bare "omp acp" subcommand is equivalent when no flags are needed.
	args := appendOMPSystemPrompt([]string{"--mode", "acp", "--cwd", s.opts.cwd}, s.opts.memory)
	cmd := exec.Command(s.opts.bin, args...)
	cmd.Dir, cmd.Env = s.opts.cwd, augmentedEnv()
	conn, err := startAgyACP(cmd, func(conn *agyACPConn, msg agyRPCMessage) { m.receive(s, conn, msg) })
	if err != nil {
		return key, fmt.Errorf("%w: %v", errOMPACPHandshake, err)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		conn.close()
		return key, context.Canceled
	}
	s.conn = conn
	m.mu.Unlock()

	var hello struct {
		Version int `json:"protocolVersion"`
		Agent   struct {
			Name string `json:"name"`
		} `json:"agentInfo"`
		Meta struct {
			Steering struct {
				Supported bool `json:"supported"`
			} `json:"steering"`
		} `json:"_meta"`
		Capabilities struct {
			LoadSession bool `json:"loadSession"`
			Session     struct {
				Resume *json.RawMessage `json:"resume"`
				Close  *json.RawMessage `json:"close"`
			} `json:"sessionCapabilities"`
		} `json:"agentCapabilities"`
	}
	handshake, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = s.call(handshake, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientInfo":         map[string]string{"name": "visor-daemon"},
		"clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}},
	}, &hello)
	cancel()
	if err != nil {
		return key, fmt.Errorf("%w: %v", errOMPACPHandshake, err)
	}
	if hello.Version != 1 || hello.Agent.Name != protocol.ToolOMP {
		return key, errOMPACPHandshake
	}

	setup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	method := "session/new"
	params := map[string]any{"cwd": s.opts.cwd, "mcpServers": []any{}}
	if resumeID != "" {
		params["sessionId"] = resumeID
		switch {
		case agyACPSupported(hello.Capabilities.Session.Resume):
			method = "session/resume"
		case hello.Capabilities.LoadSession:
			method = "session/load"
		default:
			return key, errors.New("OMP ACP 不支持恢复会话")
		}
	}
	var result struct {
		SessionID string `json:"sessionId"`
	}
	if err := s.call(setup, method, params, &result); err != nil {
		return key, err
	}
	id := firstNonEmptyStr(result.SessionID, resumeID)
	if !validOMPID(id) || (resumeID != "" && id != resumeID) {
		return key, errors.New("OMP ACP 返回了无效或不匹配的会话 ID")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return key, context.Canceled
	}
	if existing := m.sessions[id]; existing != nil && existing != s {
		return key, errOMPACPBusy
	}
	s.id, s.steering = id, hello.Meta.Steering.Supported
	s.canClose = agyACPSupported(hello.Capabilities.Session.Close)
	delete(m.sessions, key)
	m.sessions[id] = s
	return id, nil
}

func (m *OMPACPManager) run(ctx context.Context, opts ompACPOptions, task protocol.TaskDispatchPayload, prompt []ompContent, cb Callbacks) (status string, code int, summary string, err error) {
	resumeID := ompResumeID(task)
	key := resumeID
	if key == "" {
		key = "opening:" + uuid.NewString()
	}
	s, reused, err := m.acquire(key, opts)
	if err != nil {
		status, code, summary := ompFailure(ctx, err)
		return status, code, summary, err
	}
	retain := false
	defer func() { m.finish(key, s, retain) }()
	if !reused {
		key, err = m.open(ctx, key, resumeID, s)
		if err != nil {
			status, code, summary := ompFailure(ctx, err)
			return status, code, summary, err
		}
	}

	cid := protocol.OMPConversationPrefix + s.id
	bindOMPSession(cb, task.ProjectID, s.id)
	config, cancel := context.WithTimeout(ctx, 15*time.Second)
	for _, option := range []struct{ id, value string }{
		{"model", strings.TrimSpace(task.Model)}, {"thinking", ompThinking(task.Effort)},
	} {
		if option.value != "" {
			err = s.call(config, "session/set_config_option", map[string]string{
				"sessionId": s.id, "configId": option.id, "value": option.value,
			}, nil)
			if err != nil {
				cancel()
				status, code, summary := ompFailure(ctx, err)
				return status, code, summary, err
			}
		}
	}
	cancel()
	output := &ompOutput{cb: cb}
	m.mu.Lock()
	s.turn = output
	s.effort = ompThinking(task.Effort)
	s.info = protocol.LocalAgentTask{
		ID: cid, Agent: protocol.ToolOMP, Transport: "acp", Title: task.Title, Model: strings.TrimSpace(task.Model),
		ProjectID: task.ProjectID, ProjectPath: opts.cwd, Summary: truncate(task.Prompt, 240), UpdatedAt: time.Now().Unix(),
	}
	m.mu.Unlock()
	m.changed()

	var result struct {
		StopReason string `json:"stopReason"`
	}
	err = s.call(ctx, "session/prompt", ompPromptParams{s.id, prompt}, &result)
	if ctx.Err() != nil {
		_ = s.conn.notify("session/cancel", map[string]string{"sessionId": s.id})
		err = ctx.Err()
	}
	summary = output.result()
	if err != nil {
		status, code, summary = ompFailure(ctx, err)
		return status, code, summary, err
	}
	switch result.StopReason {
	case "end_turn":
		retain = true
		return protocol.StatusPendingReview, 0, firstNonEmptyStr(summary, "OMP 执行完成"), nil
	case "cancelled":
		return protocol.StatusCancelled, 130, "OMP 回合已取消", nil
	case "max_tokens", "max_turn_requests", "refusal":
		return protocol.StatusBlocked, 1, "OMP 回合停止：" + result.StopReason, nil
	default:
		return protocol.StatusFailed, 1, "OMP ACP 缺少有效的回合结束状态", nil
	}
}

func (m *OMPACPManager) trySteer(ctx context.Context, cwd string, task protocol.TaskDispatchPayload, memory string, prompt []ompContent) (bool, error) {
	id := ompResumeID(task)
	m.mu.Lock()
	s := m.sessions[id]
	if s == nil || s.turn == nil {
		m.mu.Unlock()
		return false, nil
	}
	if s.opts.cwd != cwd || s.opts.memory != memory || !s.steering ||
		(strings.TrimSpace(task.Model) != "" && s.info.Model != strings.TrimSpace(task.Model)) ||
		(ompThinking(task.Effort) != "" && s.effort != ompThinking(task.Effort)) {
		m.mu.Unlock()
		return true, errors.New("当前 OMP 回合无法接收这条纠偏，请等待回合结束")
	}
	s.steers++
	m.mu.Unlock()

	steerCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result struct {
		Outcome string `json:"outcome"`
	}
	err := s.call(steerCtx, "_session/steering", ompPromptParams{id, prompt}, &result)
	m.mu.Lock()
	s.steers--
	m.mu.Unlock()
	if err != nil {
		return true, err
	}
	switch result.Outcome {
	case "injected":
		return true, nil
	case "promptRequired":
		// OMP explicitly reports that it did not consume this prompt.
		return false, nil
	default:
		return true, errors.New("OMP ACP 未确认接收纠偏")
	}
}

func (m *OMPACPManager) receive(s *ompACPSession, conn *agyACPConn, msg agyRPCMessage) {
	var target struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(msg.Params, &target)
	m.mu.Lock()
	turn := s.turn
	matches := turn != nil && target.SessionID == s.id
	m.mu.Unlock()
	if msg.Method == "session/update" && matches {
		var update agyACPUpdate
		if json.Unmarshal(msg.Params, &update) == nil {
			switch update.Update.Kind {
			case "agent_message_chunk":
				if update.Update.Content.Type == "text" {
					turn.text(update.Update.Content.Text)
				}
			case "tool_call":
				turn.tool(update.Update.ToolKind)
			}
		}
	}
	if len(msg.ID) == 0 {
		return
	}
	if !matches {
		_ = conn.reject(msg.ID)
		return
	}
	var q *agyACPQuestion
	switch msg.Method {
	case "elicitation/create":
		q = agyACPForm(msg.Params)
		if q == nil {
			_ = conn.respond(msg.ID, map[string]string{"action": "cancel"})
			return
		}
	case "session/request_permission":
		var response map[string]any
		q, response = acpPermissionQuestion(msg.Params, false, "是否允许 OMP 执行此操作？")
		if q == nil {
			_ = conn.respond(msg.ID, response)
			return
		}
	default:
		_ = conn.reject(msg.ID)
		return
	}
	token := uuid.NewString()
	q.id, q.since = msg.ID, time.Now().Unix()
	for i := range q.questions {
		q.questions[i].RequestID = token
	}
	m.mu.Lock()
	if s.turn != turn {
		m.mu.Unlock()
		_ = conn.reject(msg.ID)
		return
	}
	s.pending = append(s.pending, ompDecision{token, q})
	m.mu.Unlock()
	m.changed()
}

func (m *OMPACPManager) LocalTasksSnapshot() []protocol.LocalAgentTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	var tasks []protocol.LocalAgentTask
	for _, s := range m.sessions {
		if s.info.ID == "" {
			continue
		}
		task := s.info
		task.Status = "idle"
		if s.turn != nil {
			task.Status, task.UpdatedAt = "running", time.Now().Unix()
		}
		if len(s.pending) > 0 {
			q := s.pending[0].question
			task.PendingQuestions = cloneAgyQuestions(q.questions)
			blocker := protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
				Agent: protocol.ToolOMP, Status: "running", NowUnix: q.since, UpdatedAt: q.since,
				HasPendingAskQuestion: true, PendingQuestionText: protocol.SummarizePendingQuestions(q.questions),
			})
			task.Blocked, task.IsBlocked = true, true
			task.BlockedType, task.BlockedPriority = blocker.BlockedType, blocker.BlockedPriority
			task.BlockedReason, task.ActionRequired, task.BlockedSince = blocker.BlockedReason, blocker.ActionRequired, q.since
			task.WaitingOn = protocol.WaitingOnForBlockedType(blocker.BlockedType)
		}
		tasks = append(tasks, task)
	}
	return tasks
}

func (m *OMPACPManager) AnswerPendingQuestion(cid string, req protocol.AgyConvAnswerReqPayload) (protocol.AgyConvAnswerRespPayload, bool) {
	resp := protocol.AgyConvAnswerRespPayload{ConversationID: cid, Method: "acp_elicitation"}
	id, prefixed := strings.CutPrefix(cid, protocol.OMPConversationPrefix)
	if !prefixed && req.Agent != protocol.ToolOMP {
		return resp, false
	}
	m.mu.Lock()
	s := m.sessions[id]
	if s == nil || len(s.pending) == 0 {
		m.mu.Unlock()
		resp.Error = "OMP 会话没有待回答的决策卡"
		return resp, true
	}
	pending := s.pending[0]
	if pending.token != req.RequestID {
		m.mu.Unlock()
		resp.Error = "OMP 决策卡已变化，请刷新并重新选择"
		return resp, true
	}
	answer, err := pending.question.answer(req)
	if err == nil {
		err = s.conn.respond(pending.question.id, answer)
	}
	if err != nil {
		m.mu.Unlock()
		resp.Error = err.Error()
		return resp, true
	}
	s.pending = s.pending[1:]
	m.mu.Unlock()
	resp.Delivered, resp.Message = true, "已将决策送达 OMP ACP 会话"
	m.changed()
	return resp, true
}
