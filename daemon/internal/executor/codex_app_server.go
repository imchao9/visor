package executor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const codexRPCDeadline = 5 * time.Second

type codexRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *codexRPCError) Error() string { return e.Message }

type codexRPCFrame struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *codexRPCError  `json:"error,omitempty"`
}

type codexRPC struct {
	cmd    *exec.Cmd
	input  *os.File
	done   chan struct{}
	reaped chan struct{}
	stop   sync.Once

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  uint64
	pending map[string]chan codexRPCFrame
	readErr error
}

func startCodexRPC(bin, cwd string, receive func(*codexRPC, codexRPCFrame)) (*codexRPC, error) {
	cmd := exec.Command(bin, "app-server")
	cmd.Dir, cmd.Env = cwd, codexEnvironment(augmentedEnv())
	configureProcessGroup(cmd)
	inputRead, input, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdin = inputRead
	out, stderr, err := startProcessWithPipes(cmd)
	_ = inputRead.Close()
	if err != nil {
		_ = input.Close()
		return nil, err
	}
	c := &codexRPC{cmd: cmd, input: input, done: make(chan struct{}), reaped: make(chan struct{}), pending: make(map[string]chan codexRPCFrame)}
	go func() {
		defer stderr.Close()
		_, _ = io.Copy(io.Discard, stderr)
	}()
	go func() {
		defer out.Close()
		c.read(out, receive)
	}()
	go func() {
		_ = cmd.Wait()
		c.stopProcess()
		close(c.reaped)
	}()
	return c, nil
}

func (c *codexRPC) stopProcess() {
	c.stop.Do(func() {
		_ = c.input.Close()
		killProcessGroup(c.cmd, syscall.SIGKILL)
	})
}

func (c *codexRPC) close() {
	c.stopProcess()
	<-c.reaped
}

func (c *codexRPC) read(out io.Reader, receive func(*codexRPC, codexRPCFrame)) {
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 32*1024), 4*1024*1024)
	for scanner.Scan() {
		var frame codexRPCFrame
		// Codex stdio frames may omit the JSON-RPC version.
		if json.Unmarshal(scanner.Bytes(), &frame) != nil {
			continue
		}
		if frame.Method != "" {
			receive(c, frame)
		} else if len(frame.ID) != 0 {
			c.mu.Lock()
			reply := c.pending[string(frame.ID)]
			c.mu.Unlock()
			if reply != nil {
				select {
				case reply <- frame:
				default:
				}
			}
		}
	}
	c.mu.Lock()
	c.readErr = scanner.Err()
	c.mu.Unlock()
	close(c.done)
	c.stopProcess()
}

func (c *codexRPC) disconnected() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr != nil {
		return fmt.Errorf("读取 Codex app-server 失败：%w", c.readErr)
	}
	return errors.New("Codex app-server 已断开")
}

func (c *codexRPC) write(data any) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	select {
	case <-c.done:
		return c.disconnected()
	default:
	}
	_ = c.input.SetWriteDeadline(time.Now().Add(time.Second))
	if err := json.NewEncoder(c.input).Encode(data); err != nil {
		c.stopProcess()
		return err
	}
	return nil
}

func (c *codexRPC) request(method string, params any) (string, chan codexRPCFrame, error) {
	c.mu.Lock()
	c.nextID++
	id := strconv.FormatUint(c.nextID, 10)
	reply := make(chan codexRPCFrame, 1)
	c.pending[id] = reply
	c.mu.Unlock()
	if err := c.write(map[string]any{"id": json.RawMessage(id), "method": method, "params": params}); err != nil {
		c.forget(id)
		return "", nil, err
	}
	return id, reply, nil
}

func (c *codexRPC) forget(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *codexRPC) call(ctx context.Context, method string, params, result any) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	id, reply, err := c.request(method, params)
	if err != nil {
		return err
	}
	defer c.forget(id)
	select {
	case frame := <-reply:
		return frame.decode(result)
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		select {
		case frame := <-reply:
			return frame.decode(result)
		default:
			return c.disconnected()
		}
	}
}

func (f codexRPCFrame) decode(result any) error {
	if f.Error != nil {
		return f.Error
	}
	if len(f.Result) == 0 {
		return errors.New("Codex app-server 响应缺少 result")
	}
	if result != nil {
		return json.Unmarshal(f.Result, result)
	}
	return nil
}

func (c *codexRPC) initialize(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, codexRPCDeadline)
	defer cancel()
	if err := c.call(ctx, "initialize", map[string]any{
		"clientInfo":   map[string]string{"name": "visor_daemon", "title": "Visor", "version": "1.0.0"},
		"capabilities": map[string]bool{"experimentalApi": true},
	}, nil); err != nil {
		return err
	}
	return c.write(map[string]string{"method": "initialized"})
}

func (c *codexRPC) respond(id json.RawMessage, result any) error {
	return c.write(map[string]any{"id": id, "result": result})
}

func (c *codexRPC) reject(frame codexRPCFrame, code int, reason string) {
	_ = c.write(map[string]any{"id": frame.ID, "error": codexRPCError{Code: code, Message: reason}})
}

func (c *codexRPC) decline(frame codexRPCFrame) {
	switch frame.Method {
	case "item/commandExecution/requestApproval", "item/fileChange/requestApproval":
		_ = c.respond(frame.ID, map[string]string{"decision": "cancel"})
	case "item/permissions/requestApproval":
		_ = c.respond(frame.ID, map[string]any{"permissions": map[string]any{}, "scope": "turn"})
	case "mcpServer/elicitation/request":
		_ = c.respond(frame.ID, map[string]string{"action": "decline"})
	case "item/tool/call":
		_ = c.respond(frame.ID, map[string]any{"success": false, "contentItems": []map[string]string{
			{"type": "inputText", "text": "Dynamic tools are not available in Visor"},
		}})
	case "applyPatchApproval", "execCommandApproval":
		_ = c.respond(frame.ID, map[string]string{"decision": "denied"})
	default:
		c.reject(frame, -32601, "Unsupported or inactive Codex server request")
	}
}

type codexTurnDetails struct {
	ID, Status string
	Error      *codexRPCError
}

type codexTurnEvent struct {
	ThreadID, TurnID, ItemID, Delta string
	RequestID                       json.RawMessage
	Turn                            codexTurnDetails
	Item                            codexItem
	Error                           *codexRPCError
	WillRetry                       bool
}

func codexTextInput(prompt string) []map[string]any {
	return []map[string]any{{"type": "text", "text": prompt, "text_elements": []any{}}}
}

func codexThreadParams(opts codexOptions) map[string]any {
	params := map[string]any{"cwd": opts.cwd, "approvalPolicy": opts.approval, "sandbox": opts.sandbox}
	if opts.memory != "" {
		params["developerInstructions"] = opts.memory
	}
	if opts.model != "" {
		params["model"] = opts.model
	}
	if opts.attachment != "" && opts.sandbox == "workspace-write" {
		params["config"] = map[string]any{"sandbox_workspace_write": map[string]any{"writable_roots": []string{opts.attachment}}}
	}
	return params
}

func codexCanRecreate(err error) bool {
	var rpc *codexRPCError
	if !errors.As(err, &rpc) {
		return false
	}
	msg := strings.ToLower(rpc.Message)
	return strings.Contains(msg, "not found") || strings.Contains(msg, "no rollout") ||
		strings.Contains(msg, "cannot resume") || strings.Contains(msg, "failed to resume") ||
		strings.Contains(msg, "not resumable") || strings.Contains(msg, "unknown thread")
}

func (c *codexRPC) openThread(ctx context.Context, id string, opts codexOptions) (string, error) {
	params := codexThreadParams(opts)
	method := "thread/start"
	if id != "" {
		params["threadId"], params["excludeTurns"] = id, true
		method = "thread/resume"
	}
	var result struct{ Thread struct{ ID string } }
	ctx, cancel := context.WithTimeout(ctx, 2*codexRPCDeadline)
	defer cancel()
	err := c.call(ctx, method, params, &result)
	if err != nil {
		return "", err
	}
	if !codexThreadID.MatchString(result.Thread.ID) {
		return "", errors.New("Codex app-server 返回无效 thread ID")
	}
	threadID := strings.ToLower(result.Thread.ID)
	if id != "" && threadID != id {
		return "", errors.New("Codex app-server 返回的线程与续接目标不一致")
	}
	return threadID, nil
}

func codexTargetMatches(threadID, turnID string, event codexTurnEvent) bool {
	return event.ThreadID == threadID && (turnID == "" || event.TurnID == "" || event.TurnID == turnID)
}

func codexSameRequest(a, b json.RawMessage) bool { return bytes.Equal(a, b) }
