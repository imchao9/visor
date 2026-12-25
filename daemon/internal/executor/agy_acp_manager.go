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

	"github.com/imchao9/visor/shared/protocol"
)

const agyIdleProcessTTL = 10 * time.Minute

type AgyACPManager struct {
	mu       sync.Mutex
	sessions map[string]*agyACPSession
	onChange func()
	closed   bool
}

type agyACPSession struct {
	mu           sync.Mutex
	conn         *agyACPConn
	id           string
	cwd          string
	attachment   string
	capabilities agyACPCapabilities
	autoApprove  bool
	memory       string
	active       bool
	steering     int
	steered      bool
	idle         *time.Timer
	idleEpoch    uint64
	config       []agyACPConfigOption
	turn         *agyACPTurn
	questions    []*agyACPQuestion
	changed      func()
	info         protocol.LocalAgentTask
}

func (m *AgyACPManager) SetStateChangeCallback(callback func()) {
	m.mu.Lock()
	m.onChange = callback
	m.mu.Unlock()
}

func (m *AgyACPManager) changed() {
	m.mu.Lock()
	callback := m.onChange
	m.mu.Unlock()
	if callback != nil {
		callback()
	}
}

func (m *AgyACPManager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for _, s := range m.sessions {
		s.mu.Lock()
		if s.idle != nil {
			s.idle.Stop()
		}
		s.conn.close()
		s.mu.Unlock()
	}
	clear(m.sessions)
}

func (m *AgyACPManager) retire(s *agyACPSession, graceful bool) {
	m.mu.Lock()
	s.mu.Lock()
	if m.sessions[s.id] == s {
		delete(m.sessions, s.id)
	}
	if s.idle != nil {
		s.idle.Stop()
	}
	s.active = false
	s.turn = nil
	s.questions = nil
	s.mu.Unlock()
	m.mu.Unlock()
	if graceful && agyACPSupported(s.capabilities.AgentCapabilities.SessionCapabilities.Close) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = s.conn.call(ctx, "session/close", map[string]string{"sessionId": s.id}, nil)
	}
	s.conn.close()
	m.changed()
}

func (m *AgyACPManager) release(s *agyACPSession) {
	m.mu.Lock()
	s.mu.Lock()
	s.active = false
	s.turn = nil
	s.questions = nil
	if m.sessions[s.id] == s {
		s.info.UpdatedAt = time.Now().Unix()
		s.idleEpoch++
		epoch := s.idleEpoch
		s.idle = time.AfterFunc(agyIdleProcessTTL, func() {
			m.mu.Lock()
			s.mu.Lock()
			expired := m.sessions[s.id] == s && s.idleEpoch == epoch && !s.active && s.steering == 0
			if expired {
				delete(m.sessions, s.id)
			}
			s.mu.Unlock()
			m.mu.Unlock()
			if expired {
				m.retire(s, true)
			}
		})
	}
	s.mu.Unlock()
	m.mu.Unlock()
	m.changed()
}

var errAgyACPBusy = errors.New("Antigravity 会话正在执行，请等待当前指令或使用纠偏")
var errAgyACPUnsupported = errors.New("Antigravity ACP 协议不兼容")
var errAgyACPIdle = errors.New("Antigravity ACP 长时间无活动")

func (m *AgyACPManager) acquire(id, cwd, memory, attachment string, autoApprove bool) (*agyACPSession, error) {
	if id == "" {
		return nil, nil
	}
	m.mu.Lock()
	s := m.sessions[id]
	if s == nil {
		m.mu.Unlock()
		return nil, nil
	}
	s.mu.Lock()
	if s.active || s.steering > 0 {
		s.mu.Unlock()
		m.mu.Unlock()
		return nil, errAgyACPBusy
	}
	if s.idle != nil {
		s.idle.Stop()
		s.idleEpoch++
	}
	reusable := s.cwd == cwd && s.attachment == attachment && s.memory == memory && s.autoApprove == autoApprove
	select {
	case <-s.conn.done:
		reusable = false
	default:
	}
	if reusable {
		s.active = true
	}
	s.mu.Unlock()
	if !reusable {
		delete(m.sessions, id)
	}
	m.mu.Unlock()
	if !reusable {
		m.retire(s, true)
		return nil, nil
	}
	return s, nil
}

func (m *AgyACPManager) register(s *agyACPSession) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return context.Canceled
	}
	if m.sessions[s.id] != nil {
		return errAgyACPBusy
	}
	if m.sessions == nil {
		m.sessions = make(map[string]*agyACPSession)
	}
	m.sessions[s.id] = s
	return nil
}

func (m *AgyACPManager) open(ctx context.Context, bin, cwd, attachment, id, memory string, env []string, autoApprove bool) (*agyACPSession, bool, error) {
	args := []string{"acp"}
	if autoApprove {
		args = append(args, "--dangerously-skip-permissions")
	}
	if attachment != "" {
		args = append(args, "--add-dir", attachment)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir, cmd.Env = cwd, env
	s := &agyACPSession{cwd: cwd, attachment: attachment, memory: memory, autoApprove: autoApprove, active: true, changed: m.changed}
	conn, err := startAgyACP(cmd, s.onMessage)
	if err != nil {
		return nil, false, err
	}
	s.conn = conn
	ready := false
	defer func() {
		if !ready {
			conn.close()
		}
	}()
	s.capabilities, err = conn.initialize(ctx)
	if err != nil {
		// Only a confirmed protocol mismatch may fall back to print mode.
		// Authentication failures, timeouts and unexpected exits must not trigger login.
		return nil, false, err
	}
	setupCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	params := map[string]any{"cwd": cwd, "mcpServers": []any{}}
	if attachment != "" {
		params["additionalDirectories"] = []string{attachment}
	}
	systemMemory := s.capabilities.systemMemory()
	if memory != "" && systemMemory {
		params["_meta"] = map[string]any{"antigravity": map[string]any{"systemPrompt": map[string]string{"append": memory}}}
	}
	var result struct {
		ID      string               `json:"sessionId"`
		Options []agyACPConfigOption `json:"configOptions"`
	}
	if id == "" {
		err = conn.call(setupCtx, "session/new", params, &result)
		id = result.ID
	} else {
		params["sessionId"] = id
		caps := s.capabilities.AgentCapabilities.SessionCapabilities
		if agyACPSupported(caps.Resume) {
			err = conn.call(setupCtx, "session/resume", params, &result)
			var failure agyFailure
			if err != nil && errors.As(err, &failure) && failure.Kind != "" {
				return nil, false, err
			}
		}
		if !agyACPSupported(caps.Resume) || err != nil {
			err = conn.call(setupCtx, "session/load", params, &result)
		}
	}
	if err != nil {
		return nil, false, err
	}
	if id == "" {
		return nil, false, errors.New("Antigravity ACP 返回了空会话 ID")
	}
	s.config = result.Options
	s.mu.Lock()
	s.id = id
	s.mu.Unlock()
	if err := m.register(s); err != nil {
		return nil, false, err
	}
	ready = true
	return s, systemMemory, nil
}

type agyACPConfigOption struct {
	ID       string          `json:"id"`
	Category string          `json:"category"`
	Current  json.RawMessage `json:"currentValue"`
	Options  []struct {
		Value json.RawMessage `json:"value"`
	} `json:"options"`
}

// Let the fresh server choose its default unless it still advertises the retired selection.
func (s *agyACPSession) fallbackModel(stale string) string {
	for _, config := range s.config {
		if config.ID != "model" && config.Category != "model" {
			continue
		}
		var current string
		_ = json.Unmarshal(config.Current, &current)
		if current != stale && !strings.HasPrefix(strings.ToUpper(current), "MODEL_PLACEHOLDER_") {
			return ""
		}
		for _, option := range config.Options {
			var value string
			_ = json.Unmarshal(option.Value, &value)
			if value != stale && agyModelID.MatchString(value) &&
				!strings.HasPrefix(strings.ToUpper(value), "MODEL_PLACEHOLDER_") {
				return value
			}
		}
	}
	return ""
}

func (s *agyACPSession) syncConfig(ctx context.Context, options agyOptions) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for _, option := range []struct{ id, value string }{
		{"model", options.model}, {"thought_level", options.effort}, {"mode", options.mode},
	} {
		if option.value == "" {
			continue
		}
		configID := option.id
		for _, advertised := range s.config {
			if advertised.ID != "" && (advertised.ID == option.id || advertised.Category == option.id ||
				(option.id == "thought_level" && (advertised.ID == "effort" || advertised.Category == "thoughtLevel"))) {
				configID = advertised.ID
				break
			}
		}
		params := map[string]string{"sessionId": s.id, "configId": configID, "value": option.value}
		var updated struct {
			Options []agyACPConfigOption `json:"configOptions"`
		}
		if err := s.conn.call(ctx, "session/set_config_option", params, &updated); err != nil {
			return err
		}
		if updated.Options != nil {
			s.config = updated.Options
		}
	}
	return nil
}

func (s *agyACPSession) prompt(ctx context.Context, prompt string, idle time.Duration, cb Callbacks) (string, error) {
	turn := newAgyACPTurn(cb)
	s.mu.Lock()
	s.turn = turn
	s.steered = false
	s.mu.Unlock()
	s.changed()

	type outcome struct {
		stopReason string
		err        error
	}
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan outcome, 1)
	go func() {
		var reply struct {
			StopReason string `json:"stopReason"`
		}
		err := s.conn.call(callCtx, "session/prompt", agyACPPromptParams(s.id, prompt), &reply)
		result <- outcome{reply.StopReason, err}
	}()
	if idle <= 0 {
		idle = defaultCLIIdleTimeout
	}
	ticker := time.NewTicker(min(time.Second, idle/2+time.Nanosecond))
	defer ticker.Stop()
	defer turn.result()
	var finished *outcome
	var waitStart time.Time
	for {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case response := <-result:
			if response.err != nil {
				return "", response.err
			}
			finished = &response
			waitStart = time.Now()
		case <-ticker.C:
			last, _ := turn.check()
			s.mu.Lock()
			var questionSince int64
			if len(s.questions) > 0 {
				questionSince = s.questions[0].since
			}
			s.mu.Unlock()
			if questionSince != 0 {
				if time.Since(time.Unix(questionSince, 0)) >= 30*time.Minute {
					return "", errAgyACPIdle
				}
			} else if time.Since(last) >= idle && (waitStart.IsZero() || time.Since(waitStart) >= idle) {
				return "", errAgyACPIdle
			}
			if finished != nil {
				select {
				case <-s.conn.done:
					return "", s.conn.closedError()
				default:
				}
			}
		}
		if finished == nil {
			continue
		}
		_, background := turn.check()
		s.mu.Lock()
		steering := s.steering
		if !background && steering == 0 {
			s.turn = nil
		}
		s.mu.Unlock()
		if !background && steering == 0 {
			summary := turn.result()
			if turn.failure != nil {
				return "", *turn.failure
			}
			switch finished.stopReason {
			case "cancelled":
				if !s.wasSteered() {
					return "", context.Canceled
				}
			case "end_turn", "":
			default:
				return "", fmt.Errorf("Antigravity ACP 结束原因 %s", finished.stopReason)
			}
			return summary, nil
		}
	}
}

func (s *agyACPSession) wasSteered() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.steered
}

func (s *agyACPSession) cancel() {
	_ = s.conn.notify("session/cancel", map[string]string{"sessionId": s.id})
}

func (m *AgyACPManager) TrySteerActiveSession(ctx context.Context, convID, prompt string, cb Callbacks) (bool, error) {
	return m.trySteer(ctx, convID, "", prompt, cb)
}

func (m *AgyACPManager) trySteer(ctx context.Context, id, cwd, prompt string, cb Callbacks) (bool, error) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	if s == nil || strings.TrimSpace(prompt) == "" {
		return false, nil
	}
	s.mu.Lock()
	if !s.active || s.turn == nil || (cwd != "" && cwd != s.cwd) {
		s.mu.Unlock()
		return false, nil
	}
	s.steering++
	s.steered = true
	projectID := s.info.ProjectID
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.steering--
		s.mu.Unlock()
	}()
	if cb.OnSessionBound != nil {
		cb.OnSessionBound(projectID, id, protocol.ToolAntigravity)
	}
	if cb.OnLog != nil {
		cb.OnLog("system", "[Antigravity] 正在向活跃会话发送纠偏指令。\n")
	}
	var response struct {
		StopReason string `json:"stopReason"`
	}
	err := s.conn.call(ctx, "session/prompt", agyACPPromptParams(id, prompt), &response)
	if err == nil && response.StopReason == "cancelled" {
		err = context.Canceled
	}
	return true, err
}

func (s *agyACPSession) onMessage(conn *agyACPConn, msg agyRPCMessage) {
	if msg.Method == "session/update" && len(msg.ID) == 0 {
		var update agyACPUpdate
		if json.Unmarshal(msg.Params, &update) == nil {
			s.mu.Lock()
			turn := s.turn
			matches := update.SessionID == s.id
			s.mu.Unlock()
			if turn != nil && matches {
				turn.update(update)
			}
		}
		return
	}
	if len(msg.ID) != 0 {
		s.onRequest(conn, msg)
	}
}

func (m *AgyACPManager) PendingQuestionsSnapshot() map[string][]protocol.PendingQuestion {
	snapshot := make(map[string][]protocol.PendingQuestion)
	for _, task := range m.LocalTasksSnapshot() {
		if len(task.PendingQuestions) > 0 {
			snapshot[task.ID] = task.PendingQuestions
		}
	}
	return snapshot
}

func (m *AgyACPManager) LocalTasksSnapshot() []protocol.LocalAgentTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	var tasks []protocol.LocalAgentTask
	for id, s := range m.sessions {
		s.mu.Lock()
		if s.turn != nil || (!s.active && s.info.UpdatedAt != 0) {
			task := s.info
			task.ID, task.Agent, task.Status = id, protocol.ToolAntigravity, "idle"
			if s.turn != nil {
				task.Status = "running"
				task.UpdatedAt = time.Now().Unix()
			}
			if len(s.questions) > 0 {
				q := s.questions[0]
				task.PendingQuestions = cloneAgyQuestions(q.questions)
				b := agyPendingBlocker(task.PendingQuestions, q.since)
				task.Blocked, task.IsBlocked = true, true
				task.BlockedType, task.BlockedPriority = b.BlockedType, b.BlockedPriority
				task.BlockedReason, task.ActionRequired, task.BlockedSince = b.BlockedReason, b.ActionRequired, q.since
				task.WaitingOn = protocol.WaitingOnForBlockedType(b.BlockedType)
			}
			tasks = append(tasks, task)
		}
		s.mu.Unlock()
	}
	return tasks
}

func (s *agyACPSession) onRequest(conn *agyACPConn, msg agyRPCMessage) {
	var target struct {
		ID string `json:"sessionId"`
	}
	_ = json.Unmarshal(msg.Params, &target)
	s.mu.Lock()
	accept := s.turn != nil && (target.ID == "" || target.ID == s.id)
	s.mu.Unlock()
	if !accept {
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
		q, response = agyPermissionQuestion(msg.Params, s.autoApprove)
		if q == nil {
			_ = conn.respond(msg.ID, response)
			return
		}
	default:
		_ = conn.reject(msg.ID)
		return
	}
	q.id, q.since = msg.ID, time.Now().Unix()
	s.mu.Lock()
	if s.turn == nil {
		s.mu.Unlock()
		_ = conn.reject(msg.ID)
		return
	}
	s.questions = append(s.questions, q)
	s.mu.Unlock()
	s.changed()
}

func (m *AgyACPManager) AnswerPendingQuestion(id string, req protocol.AgyConvAnswerReqPayload) (protocol.AgyConvAnswerRespPayload, bool) {
	m.mu.Lock()
	s := m.sessions[id]
	m.mu.Unlock()
	resp := protocol.AgyConvAnswerRespPayload{ConversationID: id, Method: "acp_elicitation"}
	if s == nil {
		return resp, false
	}
	s.mu.Lock()
	if len(s.questions) == 0 {
		s.mu.Unlock()
		return resp, false
	}
	q := s.questions[0]
	result, err := q.answer(req)
	if err == nil {
		err = s.conn.respond(q.id, result)
	}
	if err == nil {
		s.questions = s.questions[1:]
		if s.turn != nil {
			s.turn.mu.Lock()
			s.turn.activity = time.Now()
			s.turn.mu.Unlock()
		}
	}
	s.mu.Unlock()
	if err != nil {
		resp.Error = err.Error()
		return resp, true
	}
	resp.Delivered = true
	resp.Message = "已将决策送达 Antigravity ACP 会话"
	m.changed()
	return resp, true
}
