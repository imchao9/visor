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
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

var museSessionIDRe = regexp.MustCompile(`(?i)session[\s_-]*id[:=]\s*([0-9a-zA-Z_-]{6,64})`)

// buildMuseExecArgs builds headless `muse exec` arguments for non-interactive task execution.
// Supports optional session resumption via `--session-id` and user-configured extra flags via
// `VISOR_MUSE_EXTRA_ARGS`.
func buildMuseExecArgs(task protocol.TaskDispatchPayload) ([]string, string) {
	args := []string{"exec", "--json", "--yolo"}
	rawCID := ""
	if cid := strings.TrimSpace(task.ConversationID); cid != "" &&
		!strings.HasPrefix(cid, "cli_") &&
		!strings.HasPrefix(cid, "claude_") &&
		!strings.HasPrefix(cid, "codex_") {
		if strings.HasPrefix(cid, "muse_") {
			rawCID = strings.TrimPrefix(cid, "muse_")
		} else {
			rawCID = cid
		}
		if rawCID != "" {
			args = append(args, "--session-id", rawCID)
		}
	}
	if extra := strings.TrimSpace(os.Getenv("VISOR_MUSE_EXTRA_ARGS")); extra != "" {
		args = append(args, strings.Fields(extra)...)
	}
	args = append(args, task.Prompt)
	return args, rawCID
}

func museExtractString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func museExtractText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		var parts []string
		for _, el := range x {
			if m, ok := el.(map[string]any); ok {
				for _, k := range []string{"text", "content", "value"} {
					if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
						parts = append(parts, s)
						break
					}
				}
			} else if s, ok := el.(string); ok && strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		for _, k := range []string{"text", "delta", "content", "response", "output", "message"} {
			if sub, ok := x[k]; ok {
				if s := museExtractText(sub); strings.TrimSpace(s) != "" {
					return s
				}
			}
		}
	}
	return ""
}

func museExtractSessionID(obj map[string]any) string {
	if sid := museExtractString(obj, "session_id", "sessionId", "conversation_id", "conversationId"); sid != "" {
		return sid
	}
	for _, nestedKey := range []string{"session_header", "session", "header", "init", "meta", "result", "item", "payload"} {
		if nested, ok := obj[nestedKey].(map[string]any); ok {
			if sid := museExtractString(nested, "session_id", "sessionId", "id", "conversation_id"); sid != "" {
				return sid
			}
		}
	}
	return ""
}

func museExtractToolEvent(obj map[string]any) (string, map[string]any) {
	typ := strings.ToLower(museExtractString(obj, "type", "event"))
	for _, containerKey := range []string{"tool_call", "tool", "item", "payload"} {
		if sub, ok := obj[containerKey].(map[string]any); ok {
			name := museExtractString(sub, "tool_name", "tool", "name")
			if name != "" && (strings.Contains(typ, "tool") || containerKey == "tool_call" || containerKey == "tool" || strings.Contains(strings.ToLower(museExtractString(sub, "type")), "tool")) {
				params, _ := sub["arguments"].(map[string]any)
				if params == nil {
					params, _ = sub["parameters"].(map[string]any)
				}
				if params == nil {
					params, _ = sub["input"].(map[string]any)
				}
				return name, params
			}
		}
	}
	if name := museExtractString(obj, "tool_name"); name != "" {
		params, _ := obj["arguments"].(map[string]any)
		if params == nil {
			params, _ = obj["parameters"].(map[string]any)
		}
		if params == nil {
			params, _ = obj["input"].(map[string]any)
		}
		return name, params
	}
	return "", nil
}

// streamMuseProcess executes `muse exec --json ...`, parses JSONL event lines into readable live logs
// (falling back cleanly to plain text lines), binds the session ID, and returns status/summary.
func (r *Runner) streamMuseProcess(ctx context.Context, cmd *exec.Cmd, projectID string, cb Callbacks) (string, int, string, string) {
	configureProcessGroup(cmd)

	stdoutPipe, stderrPipe, err := startProcessWithPipes(cmd)
	if err != nil {
		cb.OnLog("stderr", err.Error()+"\n")
		return protocol.StatusFailed, 1, "启动 Muse Code 进程失败: " + err.Error(), ""
	}

	idleLimit := r.CLIIdleTimeout
	if idleLimit <= 0 {
		idleLimit = defaultCLIIdleTimeout
	}
	var (
		lastActivityNano atomic.Int64
		abortReason      atomic.Value
	)
	lastActivityNano.Store(time.Now().UnixNano())
	stopWatchdog := make(chan struct{})
	triggerAbort := func(reason, logMsg string) {
		if abortReason.Load() != nil {
			return
		}
		abortReason.Store(reason)
		if logMsg != "" {
			cb.OnLog("stderr", logMsg+"\n")
		}
		killProcessGroup(cmd, syscall.SIGTERM)
		go func() {
			time.Sleep(2 * time.Second)
			killProcessGroup(cmd, syscall.SIGKILL)
		}()
	}

	go func() {
		checkInterval := 2 * time.Second
		if idleLimit < 2*time.Second {
			checkInterval = 50 * time.Millisecond
		}
		ticker := time.NewTicker(checkInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopWatchdog:
				return
			case <-ctx.Done():
				triggerAbort("cancelled", "")
				return
			case <-ticker.C:
				if time.Duration(time.Now().UnixNano()-lastActivityNano.Load()) >= idleLimit {
					triggerAbort("idle_timeout", fmt.Sprintf("[超时保护] Muse Code 超过 %v 无任何新输出，已自动中止以防卡死。", idleLimit.Round(time.Second)))
					return
				}
			}
		}
	}()

	var (
		wg           sync.WaitGroup
		mu           sync.Mutex
		boundSession string
		stepSeq      int
		finalText    string
		deltaBuf     strings.Builder
		plainLines   []string
		stderrLines  []string
		eventErrMsg  string
	)
	bindSession := func(rawID string) {
		rawID = strings.TrimSpace(rawID)
		if rawID == "" {
			return
		}
		fullID := rawID
		if !strings.HasPrefix(fullID, "muse_") {
			fullID = "muse_" + fullID
		}
		mu.Lock()
		already := boundSession != ""
		if !already {
			boundSession = fullID
		}
		mu.Unlock()
		if !already && cb.OnSessionBound != nil {
			cb.OnSessionBound(projectID, fullID, protocol.ToolMuse)
		}
	}

	wg.Add(2)
	go func() {
		defer wg.Done()
		defer stdoutPipe.Close()
		sc := bufio.NewScanner(stdoutPipe)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for sc.Scan() {
			lastActivityNano.Store(time.Now().UnixNano())
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}

			var obj map[string]any
			if strings.HasPrefix(line, "{") && json.Unmarshal([]byte(line), &obj) == nil {
				if sid := museExtractSessionID(obj); sid != "" {
					bindSession(sid)
				}
				typ := strings.ToLower(museExtractString(obj, "type", "event"))
				if errMsg := museExtractString(obj, "error", "error_message"); errMsg != "" {
					mu.Lock()
					eventErrMsg = errMsg
					mu.Unlock()
					cb.OnLog("stderr", errMsg+"\n")
					continue
				}
				if toolName, params := museExtractToolEvent(obj); toolName != "" {
					mu.Lock()
					stepSeq++
					seq := stepSeq
					mu.Unlock()
					stepLine := formatAgyToolStep(seq, toolName, params)
					cb.OnLog("stdout", stepLine+"\n")
					continue
				}
				// Delta / message / final result text
				role := strings.ToLower(museExtractString(obj, "role"))
				if role == "user" || typ == "user" || typ == "user_message" || typ == "session_header" {
					continue
				}
				if item, ok := obj["item"].(map[string]any); ok {
					if strings.EqualFold(museExtractString(item, "role"), "user") {
						continue
					}
				}
				if delta := museExtractString(obj, "delta", "text_delta"); delta != "" {
					mu.Lock()
					deltaBuf.WriteString(delta)
					mu.Unlock()
					cb.OnLog("stdout", delta)
					continue
				}
				txt := ""
				if res, ok := obj["result"].(map[string]any); ok {
					if e := museExtractString(res, "error"); e != "" {
						mu.Lock()
						eventErrMsg = e
						mu.Unlock()
						cb.OnLog("stderr", e+"\n")
						continue
					}
					txt = museExtractText(res)
				}
				if txt == "" {
					if item, ok := obj["item"].(map[string]any); ok {
						txt = museExtractText(item)
					}
				}
				if txt == "" {
					txt = museExtractText(obj)
				}
				if trimmedTxt := strings.TrimSpace(txt); trimmedTxt != "" {
					mu.Lock()
					finalText = trimmedTxt
					mu.Unlock()
					cb.OnLog("stdout", trimmedTxt+"\n")
				}
				continue
			}

			// Plain-text fallback
			if m := museSessionIDRe.FindStringSubmatch(line); len(m) >= 2 {
				bindSession(m[1])
			}
			cb.OnLog("stdout", line+"\n")
			mu.Lock()
			plainLines = append(plainLines, line)
			if len(plainLines) > 12 {
				plainLines = plainLines[len(plainLines)-12:]
			}
			mu.Unlock()
		}
	}()

	go func() {
		defer wg.Done()
		defer stderrPipe.Close()
		sc := bufio.NewScanner(stderrPipe)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			lastActivityNano.Store(time.Now().UnixNano())
			line := sc.Text()
			cb.OnLog("stderr", line+"\n")
			if t := strings.TrimSpace(line); t != "" {
				if m := museSessionIDRe.FindStringSubmatch(t); len(m) >= 2 {
					bindSession(m[1])
				}
				mu.Lock()
				stderrLines = append(stderrLines, t)
				if len(stderrLines) > 8 {
					stderrLines = stderrLines[len(stderrLines)-8:]
				}
				mu.Unlock()
			}
		}
	}()

	waitErr := cmd.Wait()
	close(stopWatchdog)
	drainDone := make(chan struct{})
	go func() {
		wg.Wait()
		close(drainDone)
	}()
	select {
	case <-drainDone:
	case <-time.After(postExitPipeDrainTimeout):
	}

	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}

	mu.Lock()
	sid := boundSession
	reply := strings.TrimSpace(finalText)
	if reply == "" {
		reply = strings.TrimSpace(deltaBuf.String())
	}
	if reply == "" && len(plainLines) > 0 {
		reply = strings.Join(plainLines, "\n")
	}
	errTail := strings.TrimSpace(eventErrMsg)
	if errTail == "" && len(stderrLines) > 0 {
		errTail = strings.Join(stderrLines, "\n")
	}
	mu.Unlock()

	if reason, _ := abortReason.Load().(string); reason != "" {
		if reason == "cancelled" || ctx.Err() != nil {
			return protocol.StatusCancelled, 130, "任务已被主控取消", sid
		}
		return protocol.StatusFailed, 124, fmt.Sprintf("Muse Code 执行超时（超过 %v 无输出已中止）", idleLimit.Round(time.Second)), sid
	}
	if ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已被主控取消", sid
	}

	lowerErr := strings.ToLower(errTail)
	if strings.Contains(lowerErr, "installed binary is missing") {
		return protocol.StatusFailed, maxIntExec(exitCode, 1), "本机 Muse Code 二进制尚未安装完成，请重新运行安装器（curl -fsSL https://dev.meta.ai/install.sh | bash）", sid
	}

	if exitCode != 0 || eventErrMsg != "" {
		msg := errTail
		if msg == "" {
			msg = reply
		}
		if msg == "" {
			msg = fmt.Sprintf("Muse Code 执行失败 (exit=%d)", exitCode)
		}
		return protocol.StatusFailed, maxIntExec(exitCode, 1), truncate(msg, 420), sid
	}

	if reply == "" {
		return protocol.StatusPendingReview, 0, "Muse Code 执行完成（无文本输出）", sid
	}
	return protocol.StatusPendingReview, 0, "执行完成：" + truncate(reply, 420), sid
}

func maxIntExec(a, b int) int {
	if a > b {
		return a
	}
	return b
}
