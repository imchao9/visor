package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

func ompUsesACP() bool {
	return os.Getenv("VISOR_OMP_ACP") != "0"
}

func validOMPID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed.String() == id
}

func ompResumeID(task protocol.TaskDispatchPayload) string {
	if task.ForceNewSession {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(task.ConversationID), protocol.OMPConversationPrefix)
}

func ompThinking(effort string) string {
	switch value := strings.ToLower(strings.TrimSpace(effort)); value {
	case "none":
		return "off"
	case "off", "minimal", "low", "medium", "high", "xhigh", "max", "auto":
		return value
	default:
		return ""
	}
}

func appendOMPSystemPrompt(args []string, memory string) []string {
	if memory != "" {
		return append(args, "--append-system-prompt", memory)
	}
	return args
}

type ompContent struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MIMEType string `json:"mimeType,omitempty"`
}

type ompPromptParams struct {
	SessionID string       `json:"sessionId"`
	Prompt    []ompContent `json:"prompt"`
}

func ompPrompt(user string, attachments []MaterializedAttachment) []ompContent {
	blocks := make([]ompContent, 0, 1+len(attachments))
	if user != "" {
		blocks = append(blocks, ompContent{Type: "text", Text: user})
	}
	for _, a := range attachments {
		if strings.HasPrefix(a.MimeType, "image/") && a.DataB64 != "" {
			blocks = append(blocks, ompContent{Type: "image", Data: a.DataB64, MIMEType: a.MimeType})
		} else if a.Path != "" {
			blocks = append(blocks, ompContent{Type: "text", Text: "附件文件：" + a.Path})
		}
	}
	return blocks
}

func bindOMPSession(cb Callbacks, project, id string) {
	if cb.OnSessionBound != nil {
		cb.OnSessionBound(project, protocol.OMPConversationPrefix+id, protocol.ToolOMP)
	}
}

func ompFailure(ctx context.Context, err error) (string, int, string) {
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return protocol.StatusCancelled, 130, "OMP 任务已取消"
	}
	return protocol.StatusFailed, 1, "OMP 执行失败：" + truncate(err.Error(), 400)
}

func (r *Runner) runOMP(ctx context.Context, cwd string, task protocol.TaskDispatchPayload, memory, user string, attachments []MaterializedAttachment, cb Callbacks) (string, int, string) {
	bin, found := macos.FindCLIPath("omp")
	if !found {
		return protocol.StatusFailed, 1, "本机未找到 OMP CLI (omp)"
	}
	id := ompResumeID(task)
	if id != "" && !validOMPID(id) {
		return protocol.StatusFailed, 1, "OMP 会话 ID 无效"
	}
	if id != "" && task.UseWorktree {
		return protocol.StatusFailed, 1, "恢复 OMP 会话需使用原工作目录"
	}
	if ompUsesACP() {
		status, code, summary, err := r.OMPACP.run(ctx, ompACPOptions{bin, cwd, memory}, task, ompPrompt(user, attachments), cb)
		if !errors.Is(err, errOMPACPHandshake) || ctx.Err() != nil {
			return status, code, summary
		}
		cb.OnLog("system", "[OMP] ACP 启动或握手失败，使用 JSON CLI。\n")
	}
	return streamOMPCLI(ctx, bin, cwd, task, id, memory, user, attachments, cb)
}

type ompOutput struct {
	mu     sync.Mutex
	cb     Callbacks
	tail   []rune
	steps  int
	closed bool
}

func (o *ompOutput) text(chunk string) {
	if chunk == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return
	}
	if o.cb.OnLog != nil {
		o.cb.OnLog("stdout", chunk)
	}
	o.tail = append(o.tail, []rune(chunk)...)
	if len(o.tail) > 4096 {
		o.tail = append([]rune(nil), o.tail[len(o.tail)-4096:]...)
	}
}

func (o *ompOutput) tool(name string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return
	}
	o.steps++
	if o.cb.OnLog != nil {
		o.cb.OnLog("stdout", fmt.Sprintf("\nStep %d · %s\n", o.steps, truncate(firstNonEmptyStr(name, "tool"), 100)))
	}
}

func (o *ompOutput) result() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.closed = true
	return strings.TrimSpace(string(o.tail))
}

type ompCLIMessage struct {
	Role       string          `json:"role"`
	StopReason string          `json:"stopReason"`
	Content    json.RawMessage `json:"content"`
}

func (m ompCLIMessage) text() string {
	var text string
	if json.Unmarshal(m.Content, &text) == nil {
		return text
	}
	var blocks []ompContent
	_ = json.Unmarshal(m.Content, &blocks)
	var result strings.Builder
	for _, block := range blocks {
		if block.Type == "text" {
			result.WriteString(block.Text)
		}
	}
	return result.String()
}

type ompCLIEvent struct {
	Type      string          `json:"type"`
	ToolName  string          `json:"toolName"`
	Message   ompCLIMessage   `json:"message"`
	Messages  []ompCLIMessage `json:"messages"`
	Assistant struct {
		Type  string `json:"type"`
		Delta string `json:"delta"`
	} `json:"assistantMessageEvent"`
}

func streamOMPCLI(ctx context.Context, bin, cwd string, task protocol.TaskDispatchPayload, resumeID, memory, user string, attachments []MaterializedAttachment, cb Callbacks) (string, int, string) {
	id := resumeID
	args := []string{"-p", "--mode", "json", "--cwd", cwd}
	if model := strings.TrimSpace(task.Model); model != "" {
		args = append(args, "--model", model)
	}
	if thinking := ompThinking(task.Effort); thinking != "" {
		args = append(args, "--thinking", thinking)
	}
	if id == "" {
		id = uuid.NewString()
		args = append(args, "--session-id", id)
	} else {
		args = append(args, "--resume", id)
	}
	args = appendOMPSystemPrompt(args, memory)
	for _, attachment := range attachments {
		if attachment.Path != "" {
			args = append(args, "@"+attachment.Path)
		}
	}
	// Stdin keeps the user prompt out of option and @file argument parsing.
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir, cmd.Env, cmd.Stdin = cwd, augmentedEnv(), strings.NewReader(user)
	cmd.Cancel = func() error {
		killProcessGroup(cmd, syscall.SIGTERM)
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
	configureProcessGroup(cmd)
	stdout, stderr, err := startProcessWithPipes(cmd)
	if err != nil {
		return ompFailure(ctx, err)
	}
	defer stdout.Close()
	go func() {
		defer stderr.Close()
		_, _ = io.Copy(io.Discard, stderr)
	}()
	done := make(chan error, 1)
	go func() {
		waitErr := cmd.Wait()
		killProcessGroup(cmd, syscall.SIGKILL)
		done <- waitErr
	}()

	output := &ompOutput{cb: cb}
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 32*1024), 16*1024*1024)
	bound, completed, streamed := false, false, false
	stopReason := ""
	for scanner.Scan() {
		var e ompCLIEvent
		if json.Unmarshal(scanner.Bytes(), &e) != nil {
			continue
		}
		switch e.Type {
		case "agent_start", "message_start", "message_update", "message_end", "agent_end":
			if !bound {
				bound = true
				bindOMPSession(cb, task.ProjectID, id)
			}
		}
		switch e.Type {
		case "agent_start":
			completed, stopReason = false, ""
		case "message_start":
			streamed = false
		case "message_update":
			if e.Assistant.Type == "text_delta" && e.Assistant.Delta != "" {
				streamed = true
				output.text(e.Assistant.Delta)
			}
		case "message_end":
			if e.Message.Role == "assistant" {
				stopReason = e.Message.StopReason
				if !streamed {
					output.text(e.Message.text())
				}
			}
		case "tool_execution_start":
			output.tool(e.ToolName)
		case "agent_end":
			completed = true
			for _, message := range e.Messages {
				if message.Role == "assistant" {
					stopReason = message.StopReason
				}
			}
		}
	}
	if scanner.Err() != nil {
		killProcessGroup(cmd, syscall.SIGKILL)
	}
	waitErr := <-done
	switch {
	case ctx.Err() != nil:
		return ompFailure(ctx, ctx.Err())
	case scanner.Err() != nil:
		return ompFailure(ctx, scanner.Err())
	case waitErr != nil:
		var exit *exec.ExitError
		if errors.As(waitErr, &exit) && exit.ExitCode() > 0 {
			return protocol.StatusFailed, exit.ExitCode(), fmt.Sprintf("OMP CLI 退出码 %d", exit.ExitCode())
		}
		return ompFailure(ctx, waitErr)
	case stopReason == "aborted":
		return protocol.StatusCancelled, 130, "OMP 回合已取消"
	case completed && stopReason == "length":
		return protocol.StatusBlocked, 1, "OMP 回合达到输出上限"
	case stopReason == "error" || !completed:
		return protocol.StatusFailed, 1, "OMP CLI 未成功结束回合"
	}
	return protocol.StatusPendingReview, 0, firstNonEmptyStr(output.result(), "OMP 执行完成")
}
