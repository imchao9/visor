package executor

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const codexSessionTTL = 10 * time.Minute

type CodexAppServerManager struct {
	mu       sync.Mutex
	sessions map[*codexSession]bool
	byID     map[string]*codexSession
	onChange func()
	closed   bool
}

type codexSession struct {
	conn       *codexRPC
	id         string
	lastTurnID string
	opts       codexOptions
	info       protocol.LocalAgentTask
	turn       *codexActiveTurn
	questions  []*codexQuestion
	idle       *time.Timer
}

type codexActiveTurn struct {
	id           string
	lastActivity time.Time
	ready        chan struct{}
	ended        chan struct{}
	events       chan codexNotification
	stopping     bool
	completed    bool
}

type codexNotification struct {
	method string
	event  codexTurnEvent
}

func (m *CodexAppServerManager) SetStateChangeCallback(callback func()) {
	m.mu.Lock()
	m.onChange = callback
	m.mu.Unlock()
}

func (m *CodexAppServerManager) changed() {
	m.mu.Lock()
	callback := m.onChange
	m.mu.Unlock()
	if callback != nil {
		callback()
	}
}

func (m *CodexAppServerManager) removeLocked(s *codexSession) {
	delete(m.sessions, s)
	if m.byID[s.id] == s {
		delete(m.byID, s.id)
	}
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
}

func (m *CodexAppServerManager) retire(s *codexSession) {
	m.mu.Lock()
	m.removeLocked(s)
	m.mu.Unlock()
	s.conn.close()
	m.changed()
}

func (m *CodexAppServerManager) Close() {
	m.mu.Lock()
	m.closed = true
	conns := make([]*codexRPC, 0, len(m.sessions))
	for s := range m.sessions {
		m.removeLocked(s)
		conns = append(conns, s.conn)
	}
	m.mu.Unlock()
	for _, conn := range conns {
		conn.stopProcess()
	}
	for _, conn := range conns {
		conn.close()
	}
	m.changed()
}

func (m *CodexAppServerManager) release(s *codexSession) {
	m.mu.Lock()
	s.lastTurnID = s.turn.id
	s.turn, s.questions = nil, nil
	if m.sessions[s] {
		s.info.UpdatedAt = time.Now().Unix()
		var timer *time.Timer
		timer = time.AfterFunc(codexSessionTTL, func() {
			m.mu.Lock()
			expired := m.sessions[s] && s.idle == timer
			if expired {
				m.removeLocked(s)
			}
			m.mu.Unlock()
			if expired {
				s.conn.close()
				m.changed()
			}
		})
		s.idle = timer
	}
	m.mu.Unlock()
	m.changed()
}

func (m *CodexAppServerManager) borrow(bin, id string, opts codexOptions, task protocol.TaskDispatchPayload) (*codexSession, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, false, errors.New("Codex 会话管理器已关闭")
	}
	turn := &codexActiveTurn{lastActivity: time.Now(), ready: make(chan struct{}), ended: make(chan struct{}), events: make(chan codexNotification, 256)}
	info := protocol.LocalAgentTask{
		Agent: protocol.ToolCodex, Transport: "codex_app_server", Title: firstNonEmptyStr(task.Title, "Codex"),
		ProjectID: task.ProjectID, ProjectPath: opts.cwd, UpdatedAt: time.Now().Unix(),
	}
	if previous := m.byID[id]; previous != nil {
		if previous.turn != nil {
			return nil, false, errors.New("Codex 会话正在执行，请等待当前回合或发送纠偏")
		}
		if previous.opts == opts {
			select {
			case <-previous.conn.done:
			default:
				if previous.idle != nil {
					previous.idle.Stop()
					previous.idle = nil
				}
				info.ID = "codex_" + id
				previous.info, previous.turn = info, turn
				return previous, false, nil
			}
		}
		previous.conn.stopProcess()
		m.removeLocked(previous)
	}

	s := &codexSession{id: id, opts: opts, info: info, turn: turn}
	conn, err := startCodexRPC(bin, opts.cwd, func(conn *codexRPC, frame codexRPCFrame) {
		m.receive(s, conn, frame)
	})
	if err != nil {
		return nil, true, err
	}
	s.conn = conn
	if m.sessions == nil {
		m.sessions = make(map[*codexSession]bool)
		m.byID = make(map[string]*codexSession)
	}
	m.sessions[s] = true
	if id != "" {
		m.byID[id] = s
	}
	go func() {
		<-conn.done
		m.mu.Lock()
		registered := m.sessions[s]
		if registered {
			m.removeLocked(s)
		}
		m.mu.Unlock()
		if registered {
			m.changed()
		}
	}()
	return s, true, nil
}

func (m *CodexAppServerManager) bind(s *codexSession, id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.sessions[s] || (m.byID[id] != nil && m.byID[id] != s) {
		return false
	}
	if m.byID[s.id] == s {
		delete(m.byID, s.id)
	}
	s.id, s.info.ID = id, "codex_"+id
	m.byID[id] = s
	return true
}

func (m *CodexAppServerManager) run(ctx context.Context, bin string, opts codexOptions, prompt string, task protocol.TaskDispatchPayload, idle time.Duration, cb Callbacks) (status string, code int, summary, boundID string, startupErr error) {
	id := codexResumeID(task)
	if ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已取消", "", nil
	}
	s, fresh, err := m.borrow(bin, id, opts, task)
	if err != nil {
		if fresh {
			return "", 0, "", "", err
		}
		return protocol.StatusFailed, 1, err.Error(), "", nil
	}
	keep := false
	defer func() {
		if keep {
			m.release(s)
		} else {
			m.retire(s)
		}
	}()
	if fresh {
		if err = s.conn.initialize(ctx); err != nil {
			if ctx.Err() != nil {
				return protocol.StatusCancelled, 130, "任务已取消", "", nil
			}
			return "", 0, "", "", err
		}
		threadID, err := s.conn.openThread(ctx, id, opts)
		if id != "" && codexCanRecreate(err) && ctx.Err() == nil {
			codexLog(cb, "system", "[Codex] 原会话无法恢复，正在新建会话。\n")
			threadID, err = s.conn.openThread(ctx, "", opts)
		}
		if ctx.Err() != nil {
			return protocol.StatusCancelled, 130, "任务已取消", "", nil
		}
		if err != nil {
			return protocol.StatusFailed, 1, "Codex 会话打开失败：" + err.Error(), "", nil
		}
		if !m.bind(s, threadID) {
			return protocol.StatusFailed, 1, "Codex app-server 会话无法绑定", "", nil
		}
		id = threadID
	}
	bindCodexSession(cb, task.ProjectID, id)
	m.changed()
	status, code, summary, keep = m.runTurn(ctx, s, prompt, opts, codexEffort(task), idle, cb)
	return status, code, summary, "codex_" + id, nil
}

func (m *CodexAppServerManager) setTurnID(turn *codexActiveTurn, id string) {
	if turn.id == "" && id != "" {
		turn.id = id
		close(turn.ready)
	}
}

func (m *CodexAppServerManager) receive(s *codexSession, conn *codexRPC, frame codexRPCFrame) {
	if len(frame.ID) != 0 {
		m.receiveRequest(s, conn, frame)
		return
	}
	switch frame.Method {
	case "turn/started", "turn/completed", "item/agentMessage/delta", "item/started", "item/completed", "error", "serverRequest/resolved":
	default:
		return
	}
	var event codexTurnEvent
	if json.Unmarshal(frame.Params, &event) != nil {
		return
	}

	m.mu.Lock()
	t := s.turn
	eventTurn := firstNonEmptyStr(event.Turn.ID, event.TurnID)
	if !m.sessions[s] || t == nil || t.completed || (eventTurn != "" && eventTurn == s.lastTurnID) || !codexTargetMatches(s.id, t.id, event) ||
		(event.Turn.ID != "" && t.id != "" && event.Turn.ID != t.id) {
		m.mu.Unlock()
		return
	}
	m.setTurnID(t, eventTurn)
	t.lastActivity = time.Now()
	switch frame.Method {
	case "serverRequest/resolved":
		for i, q := range s.questions {
			if codexSameRequest(q.requestID, event.RequestID) {
				s.questions = append(s.questions[:i], s.questions[i+1:]...)
				break
			}
		}
		m.mu.Unlock()
		m.changed()
		return
	case "turn/completed":
		t.completed = true
		close(t.ended)
		s.questions = nil
	}
	m.mu.Unlock()
	select {
	case t.events <- codexNotification{method: frame.Method, event: event}:
	default:
		// Bound memory and fail the turn if the consumer falls behind a runaway server.
		conn.stopProcess()
	}
}

func (m *CodexAppServerManager) runTurn(ctx context.Context, s *codexSession, prompt string, opts codexOptions, effort string, idle time.Duration, cb Callbacks) (string, int, string, bool) {
	m.mu.Lock()
	t, threadID := s.turn, s.id
	m.mu.Unlock()
	if ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已取消", false
	}
	params := map[string]any{"threadId": threadID, "input": codexTextInput(prompt), "cwd": opts.cwd}
	if opts.model != "" {
		params["model"] = opts.model
	}
	if effort != "" {
		params["effort"] = effort
	}
	requestID, reply, err := s.conn.request("turn/start", params)
	if err != nil {
		return protocol.StatusFailed, 1, "Codex 回合启动失败：" + err.Error(), false
	}
	defer s.conn.forget(requestID)
	progress := newCodexProgress(cb)
	var failure string
	idle = codexIdleLimit(idle)
	timer := time.NewTimer(idle)
	defer timer.Stop()
	startTimer := time.NewTimer(codexRPCDeadline)
	defer startTimer.Stop()
	startDeadline := startTimer.C
	processDone := s.conn.done
	for {
		if ctx.Err() != nil {
			m.interrupt(s, t, threadID)
			return protocol.StatusCancelled, 130, "任务已取消", false
		}
		if processDone == nil && len(t.events) == 0 {
			return protocol.StatusFailed, 1, firstNonEmptyStr(failure, s.conn.disconnected().Error()), false
		}
		select {
		case <-ctx.Done():
			continue
		case <-processDone:
			processDone = nil // Drain frames already decoded before EOF.
		case <-startDeadline:
			m.interrupt(s, t, threadID)
			return protocol.StatusFailed, 1, "Codex 回合启动超时", false
		case frame := <-reply:
			var result struct{ Turn codexTurnDetails }
			if err := frame.decode(&result); err != nil {
				return protocol.StatusFailed, 1, "Codex 回合启动失败：" + err.Error(), false
			}
			m.mu.Lock()
			m.setTurnID(t, result.Turn.ID)
			m.mu.Unlock()
			startDeadline = nil
		case <-timer.C:
			m.mu.Lock()
			waiting := len(s.questions) > 0
			remaining := idle - time.Since(t.lastActivity)
			m.mu.Unlock()
			if !waiting && remaining <= 0 {
				m.interrupt(s, t, threadID)
				return protocol.StatusFailed, 1, "Codex 回合长时间无活动", false
			}
			if waiting {
				remaining = idle
			}
			timer.Reset(remaining)
		case notice := <-t.events:
			timer.Reset(idle)
			event := notice.event
			switch notice.method {
			case "turn/started":
				startDeadline = nil
			case "item/agentMessage/delta":
				progress.delta(event.ItemID, event.Delta)
			case "item/started", "item/completed":
				progress.item(event.Item, notice.method == "item/completed")
			case "error":
				if event.WillRetry {
					codexLog(cb, "system", "[Codex] 请求遇到临时错误，正在自动重试。\n")
				} else if event.Error != nil {
					failure = event.Error.Message
					codexLog(cb, "stderr", failure+"\n")
				}
			case "turn/completed":
				switch event.Turn.Status {
				case "completed":
					return protocol.StatusPendingReview, 0, progress.summary(), true
				case "interrupted":
					return protocol.StatusCancelled, 130, "Codex 回合已中断", true
				default:
					if event.Turn.Error != nil {
						failure = firstNonEmptyStr(event.Turn.Error.Message, failure)
					}
					return protocol.StatusFailed, 1, firstNonEmptyStr(failure, "Codex 回合失败"), true
				}
			}
		}
	}
}

func (m *CodexAppServerManager) interrupt(s *codexSession, t *codexActiveTurn, threadID string) {
	m.mu.Lock()
	t.stopping = true
	s.questions = nil
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 750*time.Millisecond)
	defer cancel()
	select {
	case <-t.ready:
	case <-ctx.Done():
		return
	case <-s.conn.done:
		return
	}
	m.mu.Lock()
	id, completed := t.id, t.completed
	m.mu.Unlock()
	if completed {
		return
	}
	_ = s.conn.call(ctx, "turn/interrupt", map[string]string{"threadId": threadID, "turnId": id}, nil)
	select {
	case <-t.ended:
	case <-ctx.Done():
	case <-s.conn.done:
	}
}

func (m *CodexAppServerManager) TrySteerActiveSession(ctx context.Context, convID, prompt string, cb Callbacks) (bool, error) {
	return m.trySteer(ctx, codexResumeID(protocol.TaskDispatchPayload{ConversationID: convID}), "", prompt, cb)
}

func (m *CodexAppServerManager) trySteer(ctx context.Context, id, cwd, prompt string, cb Callbacks) (bool, error) {
	m.mu.Lock()
	s := m.byID[id]
	if s == nil || s.turn == nil || s.turn.completed || s.turn.stopping {
		m.mu.Unlock()
		return false, nil
	}
	turn := s.turn
	if cwd != "" && !pathsEqualClean(s.opts.cwd, cwd) {
		m.mu.Unlock()
		return true, errors.New("Codex 会话工作目录与当前任务不一致")
	}
	m.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, codexRPCDeadline)
	defer cancel()
	select {
	case <-turn.ready:
	case <-turn.ended:
		return false, nil
	case <-ctx.Done():
		return true, ctx.Err()
	case <-s.conn.done:
		return true, s.conn.disconnected()
	}
	m.mu.Lock()
	if !m.sessions[s] || s.turn != turn || turn.completed || turn.stopping {
		m.mu.Unlock()
		return false, nil
	}
	turnID, project := turn.id, s.info.ProjectID
	m.mu.Unlock()
	err := s.conn.call(ctx, "turn/steer", map[string]any{
		"threadId": id, "expectedTurnId": turnID, "input": codexTextInput(prompt),
	}, nil)
	if err == nil {
		bindCodexSession(cb, project, id)
		codexLog(cb, "system", "[Codex] 纠偏指令已送达当前回合。\n")
	}
	return true, err
}

func (m *CodexAppServerManager) LocalTasksSnapshot() []protocol.LocalAgentTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	var tasks []protocol.LocalAgentTask
	for s := range m.sessions {
		task := s.info
		if task.ID == "" {
			continue
		}
		task.Status = "idle"
		if s.turn != nil && !s.turn.completed {
			task.Status = "running"
			task.UpdatedAt = time.Now().Unix()
		}
		if len(s.questions) > 0 {
			q := s.questions[0]
			task.PendingQuestions = q.pending()
			task.Blocked, task.IsBlocked, task.BlockedSince = true, true, q.since
			blocker := protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
				Agent: protocol.ToolCodex, Status: "running", NowUnix: q.since, UpdatedAt: q.since,
				HasPendingAskQuestion: true, PendingQuestionText: protocol.SummarizePendingQuestions(task.PendingQuestions),
			})
			task.BlockedType, task.BlockedPriority = blocker.BlockedType, blocker.BlockedPriority
			task.BlockedReason, task.ActionRequired = blocker.BlockedReason, blocker.ActionRequired
			if q.approval {
				task.BlockedType, task.BlockedPriority = protocol.BlockerWaitingApproval, protocol.BlockerPriorityP0
				task.BlockedReason, task.ActionRequired = task.PendingQuestions[0].Question, "请处理 Codex 审批"
			}
			task.WaitingOn = protocol.WaitingOnForBlockedType(task.BlockedType)
		}
		tasks = append(tasks, task)
	}
	return tasks
}
