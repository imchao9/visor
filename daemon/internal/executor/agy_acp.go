package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type agyRPCMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data,omitempty"`
	} `json:"error,omitempty"`
}

type agyACPConn struct {
	cmd   *exec.Cmd
	input io.WriteCloser
	done  chan struct{}

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  uint64
	waiting map[string]chan agyRPCMessage
	readErr error
	stop    sync.Once
}

func startAgyACP(cmd *exec.Cmd, onMessage func(*agyACPConn, agyRPCMessage)) (*agyACPConn, error) {
	configureProcessGroup(cmd)
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, stderr, err := startProcessWithPipes(cmd)
	if err != nil {
		input.Close()
		return nil, err
	}
	conn := newAgyACPConn(input)
	conn.cmd = cmd
	go func() {
		defer stderr.Close()
		_, _ = io.Copy(io.Discard, stderr)
	}()
	go func() {
		defer out.Close()
		conn.read(out, func(msg agyRPCMessage) { onMessage(conn, msg) })
	}()
	go func() {
		_ = cmd.Wait()
		killProcessGroup(cmd, syscall.SIGKILL)
	}()
	return conn, nil
}

func newAgyACPConn(input io.WriteCloser) *agyACPConn {
	return &agyACPConn{input: input, done: make(chan struct{}), waiting: make(map[string]chan agyRPCMessage)}
}

func (c *agyACPConn) read(out io.Reader, onMessage func(agyRPCMessage)) {
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 32*1024), 4*1024*1024)
	for scanner.Scan() {
		var msg agyRPCMessage
		if json.Unmarshal(scanner.Bytes(), &msg) != nil || msg.JSONRPC != "2.0" {
			continue
		}
		if msg.Method != "" {
			onMessage(msg)
		} else if len(msg.ID) > 0 {
			c.mu.Lock()
			ch := c.waiting[string(msg.ID)]
			delete(c.waiting, string(msg.ID))
			c.mu.Unlock()
			if ch != nil {
				ch <- msg
			}
		}
	}
	c.mu.Lock()
	c.readErr = scanner.Err()
	c.mu.Unlock()
	close(c.done)
	c.close()
}

func (c *agyACPConn) write(message any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.done:
		return io.EOF
	default:
	}
	if pipe, ok := c.input.(*os.File); ok {
		_ = pipe.SetWriteDeadline(time.Now().Add(2 * time.Second))
	}
	err := json.NewEncoder(c.input).Encode(message)
	if err != nil {
		c.close()
	}
	return err
}

func (c *agyACPConn) closedError() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr != nil {
		return c.readErr
	}
	return io.EOF
}

func (c *agyACPConn) call(ctx context.Context, method string, params any, out any) error {
	return c.callRPC(ctx, method, params, out, true)
}

func (c *agyACPConn) callRPC(ctx context.Context, method string, params any, out any, agyErrors bool) error {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	key := fmt.Sprint(id)
	replies := make(chan agyRPCMessage, 1)
	c.waiting[key] = replies
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, key)
		c.mu.Unlock()
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		return err
	}
	var reply agyRPCMessage
	select {
	case reply = <-replies:
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		select {
		case reply = <-replies:
		default:
			return c.closedError()
		}
	}
	if reply.Error != nil {
		if !agyErrors {
			return fmt.Errorf("OMP ACP %s: JSON-RPC %d", method, reply.Error.Code)
		}
		if method == "initialize" && reply.Error.Code == -32601 {
			return errAgyACPUnsupported
		}
		// Data often carries the provider's actual diagnostic alongside a generic RPC message.
		message := reply.Error.Message
		var details string
		if json.Unmarshal(reply.Error.Data, &details) != nil {
			details = string(reply.Error.Data)
		}
		if details != "" && details != "null" {
			message += " " + details
		}
		return classifyAgyError(message)
	}
	if out != nil {
		return json.Unmarshal(reply.Result, out)
	}
	return nil
}

func (c *agyACPConn) notify(method string, params any) error {
	return c.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (c *agyACPConn) respond(id json.RawMessage, result any) error {
	return c.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (c *agyACPConn) reject(id json.RawMessage) error {
	return c.write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{
		"code": -32601, "message": "Unsupported ACP client request",
	}})
}

func (c *agyACPConn) close() {
	c.stop.Do(func() {
		_ = c.input.Close()
		if c.cmd != nil {
			killProcessGroup(c.cmd, syscall.SIGKILL)
		}
	})
}

type agyACPCapabilities struct {
	ProtocolVersion int `json:"protocolVersion"`
	AgentInfo       struct {
		Name string `json:"name"`
	} `json:"agentInfo"`
	AgentCapabilities struct {
		LoadSession         bool       `json:"loadSession"`
		Meta                agyACPMeta `json:"_meta"`
		SessionCapabilities struct {
			Resume *json.RawMessage `json:"resume"`
			Close  *json.RawMessage `json:"close"`
		} `json:"sessionCapabilities"`
	} `json:"agentCapabilities"`
	Meta agyACPMeta `json:"_meta"`
}

type agyACPMeta struct {
	Antigravity struct {
		SystemPrompt struct {
			Append bool `json:"append"`
		} `json:"systemPrompt"`
	} `json:"antigravity"`
}

func (c agyACPCapabilities) systemMemory() bool {
	return c.AgentCapabilities.Meta.Antigravity.SystemPrompt.Append || c.Meta.Antigravity.SystemPrompt.Append
}

func (c *agyACPConn) initialize(ctx context.Context) (agyACPCapabilities, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var capabilities agyACPCapabilities
	err := c.call(ctx, "initialize", map[string]any{
		"protocolVersion":    1,
		"clientCapabilities": map[string]any{"elicitation": map[string]any{"form": map[string]any{}}},
		"clientInfo":         map[string]string{"name": "visor-daemon", "version": "1.0.0"},
	}, &capabilities)
	if err == nil && (capabilities.AgentInfo.Name != "Antigravity ACP Server" ||
		capabilities.ProtocolVersion != 1 || !capabilities.AgentCapabilities.LoadSession) {
		err = errAgyACPUnsupported
	}
	return capabilities, err
}

func agyACPSupported(capability *json.RawMessage) bool {
	return capability != nil && string(*capability) != "false"
}

type agyACPUpdate struct {
	SessionID string `json:"sessionId"`
	Update    struct {
		Kind      string         `json:"sessionUpdate"`
		ToolID    string         `json:"toolCallId"`
		Title     string         `json:"title"`
		ToolKind  string         `json:"kind"`
		Status    string         `json:"status"`
		RawInput  map[string]any `json:"rawInput"`
		RawOutput any            `json:"rawOutput"`
		Meta      map[string]any `json:"_meta"`
		Content   struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"update"`
}

type agyACPTurn struct {
	mu       sync.Mutex
	cb       Callbacks
	text     strings.Builder
	lines    []string
	tools    map[string]int
	bgTools  map[string]bool
	activity time.Time
	failure  *agyFailure
	closed   bool
}

func (t *agyACPTurn) update(event agyACPUpdate) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return
	}
	t.activity = time.Now()
	u := event.Update
	switch u.Kind {
	case "agent_message_chunk":
		if u.Content.Type == "text" || u.Content.Type == "" {
			if failure := agyFailureNotice(u.Content.Text); failure != nil {
				t.failure = failure
				return
			}
			if agyEmptyOutput(u.Content.Text) && t.text.Len() == 0 {
				t.cb.OnLog("system", agyRetryNotice+"\n")
				return
			}
			t.text.WriteString(u.Content.Text)
			t.flush(false)
		}
	case "tool_call", "tool_call_update":
		if u.ToolID == "" {
			return
		}
		params := u.RawInput
		if params == nil {
			params = make(map[string]any)
		}
		name := firstNonEmptyStr(acpString(params, "toolName", "name"), acpString(u.Meta, "toolName", "name"), u.Title, u.ToolKind)
		if command := acpString(params, "CommandLine", "command_line", "commandLine", "command"); command != "" {
			params["CommandLine"] = command
			name = "run_command"
		} else if u.ToolKind == "execute" && strings.ToLower(name) != "run_command" {
			params["CommandLine"] = u.Title
			name = "run_command"
		}
		if cwd := acpString(params, "Cwd", "cwd", "WorkingDirectory", "working_dir", "workingDir"); cwd != "" {
			params["Cwd"] = cwd
		}
		if _, seen := t.tools[u.ToolID]; !seen {
			step := len(t.tools) + 1
			t.tools[u.ToolID] = step
			t.cb.OnLog("stdout", formatAgyToolStep(step, name, params)+"\n")
		}
		switch u.Status {
		case "completed", "failed":
			delete(t.bgTools, u.ToolID)
			output, _ := u.RawOutput.(map[string]any)
			exit, ok := output["exitCode"].(float64)
			if !ok {
				exit, _ = output["exit_code"].(float64)
			}
			if hint := extractExitFailureHint(acpString(output, "combinedOutput", "combined_output", "output")); hint != "" {
				t.cb.OnLog("stdout", "  ↳ "+hint+"\n")
			} else if exit != 0 {
				t.cb.OnLog("stdout", fmt.Sprintf("  ↳ Command exited with code %g\n", exit))
			}
		default:
			if agyBackgroundFlag(params) || agyBackgroundFlag(u.Meta) || name == "invoke_subagent" || name == "swarm" {
				t.bgTools[u.ToolID] = true
			}
		}
	}
}

func agyBackgroundFlag(fields map[string]any) bool {
	if flag, _ := fields["inTurnBackgroundExecute"].(bool); flag {
		return true
	}
	if nested, ok := fields["antigravity"].(map[string]any); ok {
		flag, _ := nested["inTurnBackgroundExecute"].(bool)
		return flag
	}
	return false
}

func acpString(fields map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := fields[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (t *agyACPTurn) flush(final bool) {
	data := t.text.String()
	t.text.Reset()
	for data != "" {
		line, rest, found := strings.Cut(data, "\n")
		if !found && !final {
			t.text.WriteString(line)
			break
		}
		data = rest
		if agyEmptyOutput(line) {
			t.cb.OnLog("system", agyRetryNotice+"\n")
		} else if failure := agyFailureNotice(line); failure != nil {
			t.failure = failure
		} else if strings.TrimSpace(line) != "" {
			t.cb.OnLog("stdout", line+"\n")
			t.lines = append(t.lines, truncate(line, 1024))
			if len(t.lines) > 16 {
				t.lines = t.lines[len(t.lines)-16:]
			}
		}
	}
}

func (t *agyACPTurn) result() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.flush(true)
	t.closed = true
	return joinTailLines(t.lines, 6)
}

func (t *agyACPTurn) check() (time.Time, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.activity, len(t.bgTools) > 0
}

func newAgyACPTurn(cb Callbacks) *agyACPTurn {
	if cb.OnLog == nil {
		cb.OnLog = func(string, string) {}
	}
	return &agyACPTurn{cb: cb, activity: time.Now(), tools: make(map[string]int), bgTools: make(map[string]bool)}
}

func agyACPPromptParams(id, prompt string) map[string]any {
	return map[string]any{"sessionId": id, "prompt": []map[string]string{{"type": "text", "text": prompt}}}
}

func agyPendingBlocker(qs []protocol.PendingQuestion, since int64) protocol.BlockerState {
	return protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent: protocol.ToolAntigravity, Status: "running", NowUnix: since, UpdatedAt: since,
		HasPendingAskQuestion: true, PendingQuestionText: protocol.SummarizePendingQuestions(qs),
	})
}
