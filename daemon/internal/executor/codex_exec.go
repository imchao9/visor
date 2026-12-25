package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

var codexThreadID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var codexSessionIDRe = regexp.MustCompile(`(?i)^\s*session\s+id:\s*([0-9a-f-]{8,64})\s*$`)

func codexEnvironment(base []string) []string {
	env := make([]string, 0, len(base))
	for _, entry := range base {
		key, _, _ := strings.Cut(entry, "=")
		switch key {
		case "CODEX_THREAD_ID", "CODEX_SESSION_ID", "CODEX_TOOL_CALL_ID", "CODEX_VERSION",
			"CODEX_CI", "CODEX_PERMISSION_PROFILE", "CODEX_APPLY_PATCH_PRESERVE_LINE_ENDINGS",
			"CODEX_PLUGIN_METRICS_OUTPUT", "CODEX_WINDOWS_REGISTERED_CORE",
			"CLAUDECODE", "CLAUDE_CODE_CHILD_SESSION", "CLAUDE_CODE_SESSION_ID", "CLAUDE_CODE_BRIDGE_SESSION_ID",
			"CLAUDE_CODE_HOST_SESSION_ID", "CLAUDE_CODE_SESSION_ATTENDED", "CLAUDE_CODE_MESSAGING_SOCKET",
			"CLAUDE_CODE_MESSAGING_TOKEN", "CLAUDE_CODE_EXECPATH", "CLAUDE_CODE_ENTRYPOINT",
			"CLAUDE_CODE_DESKTOP_APP_VERSION", "CLAUDE_EFFORT", "CLAUDE_PID", "CLAUDE_AGENT_SDK_VERSION":
			continue
		}
		if !strings.HasPrefix(key, "ANTIGRAVITY_") {
			env = append(env, entry)
		}
	}
	return env
}

type codexOptions struct {
	cwd, memory, attachment, model, approval, sandbox string
}

func codexTaskOptions(cwd, memory, attachment string, task protocol.TaskDispatchPayload) codexOptions {
	opts := codexOptions{cwd: cwd, memory: memory, attachment: attachment, model: strings.TrimSpace(task.Model), approval: "on-request"}
	switch strings.ToLower(strings.TrimSpace(task.Mode)) {
	case "plan":
		opts.sandbox = "read-only"
	case "accept-edits":
		opts.sandbox = "workspace-write"
	default:
		opts.approval, opts.sandbox = "never", "danger-full-access"
	}
	return opts
}

func codexResumeID(task protocol.TaskDispatchPayload) string {
	id := strings.TrimPrefix(strings.TrimSpace(task.ConversationID), "codex_")
	if !task.ForceNewSession && codexThreadID.MatchString(id) {
		return strings.ToLower(id)
	}
	return ""
}

func codexEffort(task protocol.TaskDispatchPayload) string {
	switch effort := strings.ToLower(strings.TrimSpace(task.Effort)); effort {
	case "none", "low", "medium", "high", "xhigh", "max":
		return effort
	default:
		return ""
	}
}

func codexUsesAppServer() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("VISOR_CODEX_TRANSPORT")), "cli")
}

func (r *Runner) runCodex(ctx context.Context, cwd string, task protocol.TaskDispatchPayload, attachment, memory, user string, cb Callbacks) (string, int, string, string) {
	bin, ok := macos.FindCLIPath("codex")
	if !ok {
		return protocol.StatusFailed, 1, "本机未找到 Codex CLI (codex)", ""
	}
	opts := codexTaskOptions(cwd, memory, attachment, task)
	if codexUsesAppServer() {
		status, code, summary, id, startupErr := r.CodexAppServer.run(ctx, bin, opts, user, task, r.CLIIdleTimeout, cb)
		if startupErr == nil {
			return status, code, summary, id
		}
		reason := "启动或握手失败"
		var rpcErr *codexRPCError
		switch {
		case errors.Is(startupErr, context.DeadlineExceeded):
			reason = "握手超时"
		case errors.As(startupErr, &rpcErr):
			reason = fmt.Sprintf("握手被拒绝，RPC 错误码 %d", rpcErr.Code)
		}
		codexLog(cb, "system", fmt.Sprintf("[Codex] app-server 初始化失败（%s），回退至 codex exec --json。\n", reason))
	}
	return r.runCodexCLI(ctx, bin, opts, user, task, cb)
}

func buildCodexExecArgs(opts codexOptions, user string, task protocol.TaskDispatchPayload) []string {
	resume := codexResumeID(task)
	args := []string{"exec"}
	if resume != "" {
		args = append(args, "resume")
	}
	args = append(args, "--json", "--skip-git-repo-check")
	if resume == "" {
		args = append(args, "-C", opts.cwd)
	}
	if opts.approval == "never" {
		args = append(args, "--dangerously-bypass-approvals-and-sandbox")
	} else if resume != "" {
		// The 0.175 resume subcommand exposes config overrides, but no --sandbox flag.
		args = append(args, "-c", "sandbox_mode="+opts.sandbox)
	} else {
		args = append(args, "--sandbox", opts.sandbox)
	}
	if opts.model != "" {
		args = append(args, "--model", opts.model)
	}
	if effort := codexEffort(task); effort != "" {
		args = append(args, "-c", "model_reasoning_effort="+effort)
	}
	if opts.memory != "" {
		memory, _ := json.Marshal(opts.memory)
		args = append(args, "-c", "developer_instructions="+string(memory))
	}
	if opts.attachment != "" {
		if resume == "" {
			args = append(args, "--add-dir", opts.attachment)
		} else if opts.sandbox == "workspace-write" {
			roots, _ := json.Marshal([]string{opts.attachment})
			args = append(args, "-c", "sandbox_workspace_write.writable_roots="+string(roots))
		}
	}
	args = append(args, "--")
	if resume != "" {
		args = append(args, resume)
	}
	return append(args, user)
}

func (r *Runner) runCodexCLI(ctx context.Context, bin string, opts codexOptions, user string, task protocol.TaskDispatchPayload, cb Callbacks) (string, int, string, string) {
	cmd := exec.Command(bin, buildCodexExecArgs(opts, user, task)...)
	cmd.Dir, cmd.Env = opts.cwd, codexEnvironment(augmentedEnv())
	return r.streamCodexJSONProcess(ctx, cmd, task.ProjectID, cb)
}

type codexItem struct {
	ID, Type, Text, Command, Server, Tool string
	ExitCode                              *int
	LegacyExitCode                        *int `json:"exit_code"`
	Changes                               []struct{ Path string }
}

type codexProgress struct {
	cb         Callbacks
	step       int
	items      map[string]bool
	deltas     map[string]*strings.Builder
	lineTail   map[string]string
	deltaOrder []string
	final      string
}

func newCodexProgress(cb Callbacks) *codexProgress {
	return &codexProgress{cb: cb, items: make(map[string]bool), deltas: make(map[string]*strings.Builder), lineTail: make(map[string]string)}
}

func (p *codexProgress) delta(id, delta string) {
	if p.deltas[id] == nil {
		p.deltas[id] = &strings.Builder{}
		p.deltaOrder = append(p.deltaOrder, id)
	}
	p.deltas[id].WriteString(delta)
	partial := p.lineTail[id] + delta
	if end := strings.LastIndexByte(partial, '\n'); end >= 0 {
		codexLog(p.cb, "stdout", partial[:end+1])
		partial = partial[end+1:]
	}
	p.lineTail[id] = partial
}

func (p *codexProgress) flushLine(id string) {
	if tail := p.lineTail[id]; tail != "" {
		codexLog(p.cb, "stdout", tail+"\n")
	}
	delete(p.lineTail, id)
}

func (p *codexProgress) item(item codexItem, completed bool) {
	var label string
	switch item.Type {
	case "commandExecution", "command_execution":
		label = firstNonEmptyStr("执行命令 " + truncate(oneLine(item.Command), 180))
	case "fileChange", "file_change":
		label = fmt.Sprintf("更新文件（%d 个）", len(item.Changes))
	case "mcpToolCall", "mcp_tool_call":
		label = "调用 MCP 工具 " + strings.Trim(strings.Join([]string{item.Server, item.Tool}, "/"), "/")
	case "agentMessage", "agent_message":
		label = "Codex 回复"
	case "plan", "todo_list":
		label = "更新执行计划"
	case "reasoning":
		label = "Codex 分析"
	default:
		return
	}
	if !p.items[item.ID] || item.ID == "" {
		p.step++
		codexLog(p.cb, "system", fmt.Sprintf("Step %d: %s\n", p.step, label))
		p.items[item.ID] = true
	}
	if !completed {
		return
	}
	if code := item.ExitCode; code != nil && *code != 0 {
		codexLog(p.cb, "system", fmt.Sprintf("  ↳ Command exited with code %d\n", *code))
	} else if code := item.LegacyExitCode; code != nil && *code != 0 {
		codexLog(p.cb, "system", fmt.Sprintf("  ↳ Command exited with code %d\n", *code))
	}
	if item.Type == "agentMessage" || item.Type == "agent_message" {
		if streamed := p.deltas[item.ID]; streamed != nil {
			p.flushLine(item.ID)
			item.Text = firstNonEmptyStr(item.Text, streamed.String())
			delete(p.deltas, item.ID)
		} else if item.Text != "" {
			codexLog(p.cb, "stdout", strings.TrimRight(item.Text, "\n")+"\n")
		}
		p.final = firstNonEmptyStr(item.Text, p.final)
	}
}

func (p *codexProgress) summary() string {
	for _, id := range p.deltaOrder {
		if delta := p.deltas[id]; delta != nil {
			p.flushLine(id)
			p.final = firstNonEmptyStr(delta.String(), p.final)
		}
	}
	return firstNonEmptyStr(p.final, "Codex 执行完成，请验收")
}

func codexLog(cb Callbacks, stream, message string) {
	if cb.OnLog != nil {
		cb.OnLog(stream, message)
	}
}

func bindCodexSession(cb Callbacks, project, id string) {
	if cb.OnSessionBound != nil {
		cb.OnSessionBound(project, "codex_"+id, protocol.ToolCodex)
	}
}

func codexIdleLimit(idle time.Duration) time.Duration {
	if idle <= 0 {
		return defaultCLIIdleTimeout
	}
	return idle
}

func (r *Runner) streamCodexJSONProcess(ctx context.Context, cmd *exec.Cmd, projectID string, cb Callbacks) (string, int, string, string) {
	if ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已取消", ""
	}
	configureProcessGroup(cmd)
	stdout, stderr, err := startProcessWithPipes(cmd)
	if err != nil {
		return protocol.StatusFailed, 1, "启动 Codex CLI 失败：" + err.Error(), ""
	}
	type line struct {
		text, stream string
		err          error
	}
	lines := make(chan line, 32)
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for stream, pipe := range map[string]*os.File{"stdout": stdout, "stderr": stderr} {
		readers.Go(func() {
			defer pipe.Close()
			sc := bufio.NewScanner(pipe)
			sc.Buffer(make([]byte, 32*1024), 4*1024*1024)
			for sc.Scan() {
				select {
				case lines <- line{text: sc.Text(), stream: stream}:
				case <-stop:
					return
				}
			}
			if err := sc.Err(); err != nil {
				select {
				case lines <- line{err: err}:
				case <-stop:
				}
			}
		})
	}
	go func() {
		readers.Wait()
		close(lines)
	}()
	wait := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		killProcessGroup(cmd, syscall.SIGKILL)
		wait <- err
	}()
	defer func() {
		close(stop)
		_ = stdout.Close()
		_ = stderr.Close()
		readers.Wait()
	}()
	idle := codexIdleLimit(r.CLIIdleTimeout)
	timer := time.NewTimer(idle)
	defer timer.Stop()
	progress := newCodexProgress(cb)
	var id, legacyID, lastText, failure, stderrTail string
	completed, structured := false, false
	for {
		select {
		case <-ctx.Done():
			killProcessGroup(cmd, syscall.SIGKILL)
			<-wait
			return protocol.StatusCancelled, 130, "任务已取消", codexBoundID(id, legacyID)
		case <-timer.C:
			killProcessGroup(cmd, syscall.SIGKILL)
			<-wait
			return protocol.StatusFailed, 1, "Codex CLI 长时间无输出", codexBoundID(id, legacyID)
		case entry, ok := <-lines:
			if !ok {
				select {
				case err = <-wait:
				case <-ctx.Done():
					killProcessGroup(cmd, syscall.SIGKILL)
					<-wait
					return protocol.StatusCancelled, 130, "任务已取消", codexBoundID(id, legacyID)
				case <-timer.C:
					killProcessGroup(cmd, syscall.SIGKILL)
					<-wait
					return protocol.StatusFailed, 1, "Codex CLI 长时间无输出", codexBoundID(id, legacyID)
				}
				if ctx.Err() != nil {
					return protocol.StatusCancelled, 130, "任务已取消", codexBoundID(id, legacyID)
				}
				if err != nil || failure != "" {
					code := 1
					if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() > 0 {
						code = exit.ExitCode()
					}
					return protocol.StatusFailed, code, firstNonEmptyStr(failure, stderrTail, "Codex CLI 执行失败（退出码 "+strconv.Itoa(code)+"）"), codexBoundID(id, legacyID)
				}
				if !completed && (structured || legacyID == "") {
					return protocol.StatusFailed, 1, "Codex CLI 未返回 turn.completed", codexBoundID(id, legacyID)
				}
				if !structured {
					return protocol.StatusPendingReview, 0, firstNonEmptyStr(lastText, progress.summary()), codexBoundID(id, legacyID)
				}
				return protocol.StatusPendingReview, 0, progress.summary(), codexBoundID(id, legacyID)
			}
			timer.Reset(idle)
			if entry.err != nil {
				failure = "读取 Codex CLI 输出失败：" + entry.err.Error()
				continue
			}
			var event struct {
				Type, Message string
				ThreadID      string `json:"thread_id"`
				Item          codexItem
				Error         struct{ Message string }
			}
			if entry.stream != "stdout" || json.Unmarshal([]byte(entry.text), &event) != nil || event.Type == "" {
				if match := codexSessionIDRe.FindStringSubmatch(entry.text); id == "" && legacyID == "" && len(match) == 2 {
					legacyID = match[1]
					bindCodexSession(cb, projectID, legacyID)
				} else if entry.stream == "stdout" && strings.TrimSpace(entry.text) != "" {
					lastText = entry.text
				}
				if entry.stream == "stderr" && strings.TrimSpace(entry.text) != "" {
					stderrTail = truncate(entry.text, 400)
				}
				codexLog(cb, entry.stream, entry.text+"\n")
				continue
			}
			structured = true
			switch event.Type {
			case "thread.started":
				if id == "" && codexThreadID.MatchString(event.ThreadID) {
					id = strings.ToLower(event.ThreadID)
					if id != legacyID {
						bindCodexSession(cb, projectID, id)
					}
				}
			case "item.started", "item.completed":
				progress.item(event.Item, event.Type == "item.completed")
			case "turn.completed":
				completed = true
			case "turn.failed":
				failure = firstNonEmptyStr(event.Error.Message, failure, "Codex 回合失败")
				codexLog(cb, "stderr", failure+"\n")
			case "error":
				message := firstNonEmptyStr(event.Message, event.Error.Message, "Codex CLI 错误")
				if strings.HasPrefix(strings.ToLower(message), "reconnecting") {
					codexLog(cb, "system", message+"\n")
				} else {
					failure = message
					codexLog(cb, "stderr", message+"\n")
				}
			}
		}
	}
}

func codexBoundID(id, legacyID string) string {
	if raw := firstNonEmptyStr(id, legacyID); raw != "" {
		return "codex_" + raw
	}
	return ""
}
