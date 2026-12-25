package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	defaultCLIIdleTimeout    = 8 * time.Minute
	defaultBgTaskStallLimit  = 3 * time.Minute
	defaultAgyPrintTimeout   = 25 * time.Minute
	postExitPipeDrainTimeout = 3 * time.Second
)

type agyStreamEvent struct {
	Event          string `json:"event"`
	ConversationID string `json:"conversation_id"`
	Init           *struct {
		CWD string `json:"cwd"`
	} `json:"init"`
	StepUpdate *agyStepUpdate `json:"step_update"`
	Result     *agyResult     `json:"result"`
}

type agyStepUpdate struct {
	ConversationID  string       `json:"conversation_id"`
	StepIndex       int          `json:"step_index"`
	State           string       `json:"state"`
	StepType        string       `json:"step_type"`
	ToolName        string       `json:"tool_name"`
	TextDelta       string       `json:"text_delta"`
	DurationSeconds float64      `json:"duration_seconds"`
	ToolInfo        *agyToolInfo `json:"tool_info"`
}

type agyToolInfo struct {
	Name       string         `json:"name"`
	Parameters map[string]any `json:"parameters"`
	Output     string         `json:"output"`
}

type agyResult struct {
	ConversationID  string  `json:"conversation_id"`
	Status          string  `json:"status"`
	Response        string  `json:"response"`
	Error           string  `json:"error"`
	DurationSeconds float64 `json:"duration_seconds"`
	NumTurns        int     `json:"num_turns"`
}

// formatAgyToolStep turns an Antigravity stream-json tool event into a concise, human-friendly step line
// compatible with Android LiveStreamPanel's "Step N: action — detail" parser.
func formatAgyToolStep(seq int, toolName string, params map[string]any) string {
	name := strings.TrimSpace(toolName)
	lower := strings.ToLower(name)
	strParam := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := params[k]; ok {
				if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
		return ""
	}
	fileTarget := func() string {
		p := strParam("Path", "AbsolutePath", "TargetFile", "file_path", "DirectoryPath", "SearchPath")
		if p == "" {
			return ""
		}
		return filepath.Base(p)
	}

	var action, detail string
	switch lower {
	case "view_file", "read_file", "view_file_outline", "view_code_item":
		action = "读取文件"
		detail = fileTarget()
	case "replace_file_content", "multi_replace_file_content", "edit_file", "sed_file":
		action = "修改代码"
		detail = fileTarget()
	case "write_to_file", "write_file":
		action = "写入文件"
		detail = fileTarget()
	case "run_command":
		action = "执行命令"
		detail = strParam("toolSummary", "CommandLine", "command")
		if detail == "" {
			detail = "shell"
		}
	case "grep_search", "find_by_name", "list_dir":
		action = "检索代码"
		detail = firstNonEmptyStr(strParam("Query", "Pattern", "query"), fileTarget())
	case "search_web", "read_url_content":
		action = "联网查询"
		detail = strParam("query", "Url", "url")
	case "invoke_subagent", "run_workflow":
		action = "委派子任务"
		detail = strParam("Role", "Description", "TypeName")
	case "update_focus":
		action = "进度更新"
		detail = strParam("focus")
	case "update_steps":
		action = "更新计划"
	case "command_status", "manage_task":
		action = "检查后台任务"
		detail = strParam("Action", "TaskId")
	default:
		action = "调用工具"
		detail = name
	}

	if detail == "" {
		return fmt.Sprintf("Step %d: %s", seq, action)
	}
	return fmt.Sprintf("Step %d: %s — %s", seq, action, truncate(oneLine(detail), 88))
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func filterAgyRetryLines(text string) string {
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if !agyEmptyOutput(line) {
			kept = append(kept, line)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

func extractExitFailureHint(output string) string {
	for _, line := range strings.Split(output, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "Command exited with code ") && !strings.HasPrefix(t, "Command exited with code 0") {
			return t
		}
	}
	return ""
}

// startProcessWithPipes starts cmd with OS pipes whose read ends stay open across
// cmd.Wait() until child write descriptors close (or orphaned descendants are killed),
// avoiding os/exec's premature pipe close race on short-lived processes.
func startProcessWithPipes(cmd *exec.Cmd) (*os.File, *os.File, error) {
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		return nil, nil, err
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	if err := cmd.Start(); err != nil {
		_ = stdoutR.Close()
		_ = stdoutW.Close()
		_ = stderrR.Close()
		_ = stderrW.Close()
		return nil, nil, err
	}
	_ = stdoutW.Close()
	_ = stderrW.Close()
	return stdoutR, stderrR, nil
}

// streamAgyProcess runs `agy --output-format stream-json`, translates NDJSON events into
// clean real-time progress lines for mobile & desktop UIs, enforces process-group cleanup,
// and guards against silent hangs or stuck background tasks.
func (r *Runner) streamAgyProcess(ctx context.Context, cmd *exec.Cmd, cb Callbacks) (string, int, string) {
	home, _ := os.UserHomeDir()
	cmd.Env = macos.AgyEnvironment(cmd.Environ(), macos.ReadAgySettings(home))
	return r.streamAgyProcessClassified(ctx, cmd, cb, nil)
}

func (r *Runner) streamAgyProcessClassified(ctx context.Context, cmd *exec.Cmd, cb Callbacks, failure *agyFailure) (string, int, string) {
	configureProcessGroup(cmd)
	var logMu sync.Mutex
	emitLog := func(stream, chunk string) {
		if cb.OnLog != nil {
			logMu.Lock()
			defer logMu.Unlock()
			cb.OnLog(stream, chunk)
		}
	}

	stdoutPipe, stderrPipe, err := startProcessWithPipes(cmd)
	if err != nil {
		emitLog("stderr", err.Error()+"\n")
		return protocol.StatusFailed, 1, "启动 Antigravity CLI 失败: " + err.Error()
	}

	idleLimit := r.CLIIdleTimeout
	if idleLimit <= 0 {
		idleLimit = defaultCLIIdleTimeout
	}
	bgStallLimit := r.BgTaskStallTimeout
	if bgStallLimit <= 0 {
		bgStallLimit = defaultBgTaskStallLimit
	}

	var (
		lastActivityNano atomic.Int64
		bgWaitSinceNano  atomic.Int64
		abortReason      atomic.Value // string: "" | "cancelled" | "idle_timeout" | "bg_stall"
	)
	nowNano := time.Now().UnixNano()
	lastActivityNano.Store(nowNano)

	stopWatchdog := make(chan struct{})
	watchdogDone := make(chan struct{})
	triggerAbort := func(reason, logMsg string) {
		if abortReason.Load() != nil {
			return
		}
		abortReason.Store(reason)
		if logMsg != "" {
			emitLog("stderr", logMsg+"\n")
		}
		killProcessGroup(cmd, syscall.SIGTERM)
		timer := time.NewTimer(2 * time.Second)
		defer timer.Stop()
		select {
		case <-timer.C:
			killProcessGroup(cmd, syscall.SIGKILL)
		case <-stopWatchdog:
		}
	}

	// Watchdog goroutine: handles context cancellation, silent hangs, and stuck "waiting for background task(s)".
	go func() {
		defer close(watchdogDone)
		checkInterval := 2 * time.Second
		if idleLimit < 2*time.Second || bgStallLimit < 2*time.Second {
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
				now := time.Now().UnixNano()
				if bgSince := bgWaitSinceNano.Load(); bgSince > 0 {
					if time.Duration(now-bgSince) >= bgStallLimit {
						triggerAbort("bg_stall", fmt.Sprintf("[超时保护] Antigravity 后台子任务长时间无响应（超过 %v），已自动中止进程组。", bgStallLimit.Round(time.Second)))
						return
					}
				}
				if time.Duration(now-lastActivityNano.Load()) >= idleLimit {
					triggerAbort("idle_timeout", fmt.Sprintf("[超时保护] Antigravity 超过 %v 无任何新输出，已自动中止以防卡死。", idleLimit.Round(time.Second)))
					return
				}
			}
		}
	}()

	var (
		wg               sync.WaitGroup
		mu               sync.Mutex
		stepSeq          int
		seenActiveTools  = make(map[int]bool)
		pendingTextDelta = make(map[int]*strings.Builder)
		responseLines    []string
		stderrLines      []string
		finalResponse    string
		finalStatus      string
		finalError       string
		softErrLine      string
	)

	appendCapped := func(dst []string, line string, max int) []string {
		dst = append(dst, line)
		if len(dst) > max {
			dst = dst[len(dst)-max:]
		}
		return dst
	}

	emitResponseLine := func(line string) {
		if agyEmptyOutput(line) {
			emitLog("system", agyRetryNotice+"\n")
			return
		}
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			emitLog("stdout", line+"\n")
			responseLines = appendCapped(responseLines, trimmed, 16)
		}
	}

	flushTextDelta := func(stepIdx int, forceAll bool) {
		buf := pendingTextDelta[stepIdx]
		if buf == nil || buf.Len() == 0 {
			return
		}
		data := buf.String()
		buf.Reset()
		if !forceAll {
			if idx := strings.LastIndex(data, "\n"); idx >= 0 {
				buf.WriteString(data[idx+1:])
				data = data[:idx]
			} else {
				buf.WriteString(data)
				return
			}
		}
		for _, line := range strings.Split(data, "\n") {
			emitResponseLine(line)
		}
	}

	handleBgWaitCheck := func(lower string) {
		if strings.Contains(lower, "waiting for") && strings.Contains(lower, "background task") {
			bgWaitSinceNano.CompareAndSwap(0, time.Now().UnixNano())
		}
	}

	readStdout := func(rd *os.File) {
		defer wg.Done()
		defer rd.Close()
		sc := bufio.NewScanner(rd)
		sc.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
		for sc.Scan() {
			rawLine := sc.Text()
			lastActivityNano.Store(time.Now().UnixNano())
			trimmed := strings.TrimSpace(rawLine)
			if trimmed == "" {
				continue
			}

			var ev agyStreamEvent
			if strings.HasPrefix(trimmed, "{") && json.Unmarshal([]byte(trimmed), &ev) == nil && ev.Event != "" {
				mu.Lock()
				switch ev.Event {
				case "init":
					shortID := ev.ConversationID
					if len(shortID) > 8 {
						shortID = shortID[:8]
					}
					if shortID != "" {
						emitLog("system", fmt.Sprintf("[Visor] 已连接 Antigravity 会话 (%s)\n", shortID))
					}
					if strings.TrimSpace(ev.ConversationID) != "" && cb.OnSessionBound != nil {
						cb.OnSessionBound("", strings.TrimSpace(ev.ConversationID), protocol.ToolAntigravity)
					}

				case "step_update":
					su := ev.StepUpdate
					if su == nil {
						break
					}
					switch su.StepType {
					case "tool":
						bgWaitSinceNano.Store(0) // Real tool progress resets background-wait timer
						tName := su.ToolName
						var params map[string]any
						if su.ToolInfo != nil {
							if tName == "" {
								tName = su.ToolInfo.Name
							}
							params = su.ToolInfo.Parameters
						}
						if su.State == "ACTIVE" && !seenActiveTools[su.StepIndex] {
							seenActiveTools[su.StepIndex] = true
							stepSeq++
							line := formatAgyToolStep(stepSeq, tName, params)
							emitLog("stdout", line+"\n")
						} else if su.State == "DONE" {
							if !seenActiveTools[su.StepIndex] {
								seenActiveTools[su.StepIndex] = true
								stepSeq++
								line := formatAgyToolStep(stepSeq, tName, params)
								emitLog("stdout", line+"\n")
							}
							if su.ToolInfo != nil {
								if failHint := extractExitFailureHint(su.ToolInfo.Output); failHint != "" {
									emitLog("stdout", fmt.Sprintf("  ↳ %s\n", failHint))
								} else if su.DurationSeconds >= 12 {
									emitLog("stdout", fmt.Sprintf("  ↳ 已完成（耗时 %.1fs）\n", su.DurationSeconds))
								}
							}
						}

					case "agent_response":
						if su.TextDelta != "" {
							bgWaitSinceNano.Store(0)
							b, ok := pendingTextDelta[su.StepIndex]
							if !ok {
								b = &strings.Builder{}
								pendingTextDelta[su.StepIndex] = b
							}
							b.WriteString(su.TextDelta)
							flushTextDelta(su.StepIndex, false)
						}
						if su.State == "DONE" {
							flushTextDelta(su.StepIndex, true)
							delete(pendingTextDelta, su.StepIndex)
						}
					}

				case "result":
					bgWaitSinceNano.Store(0)
					// Flush any buffered deltas first
					for k := range pendingTextDelta {
						flushTextDelta(k, true)
						delete(pendingTextDelta, k)
					}
					if ev.Result != nil {
						finalStatus = strings.ToUpper(strings.TrimSpace(ev.Result.Status))
						finalResponse = filterAgyRetryLines(ev.Result.Response)
						finalError = strings.TrimSpace(ev.Result.Error)
						if finalResponse != "" && len(responseLines) == 0 {
							for _, part := range strings.Split(finalResponse, "\n") {
								if t := strings.TrimSpace(part); t != "" {
									emitLog("stdout", part+"\n")
									responseLines = appendCapped(responseLines, t, 16)
								}
							}
						}
					}
				}
				mu.Unlock()
				continue
			}

			// Plain-text fallback line on stdout
			if agyEmptyOutput(trimmed) {
				emitLog("system", agyRetryNotice+"\n")
				continue
			}
			lower := strings.ToLower(trimmed)
			handleBgWaitCheck(lower)
			emitLog("stdout", rawLine+"\n")
			mu.Lock()
			if strings.Contains(lower, "jetski: no output produced") ||
				strings.Contains(lower, "permission that headless mode cannot prompt for") {
				softErrLine = trimmed
			}
			responseLines = appendCapped(responseLines, trimmed, 16)
			mu.Unlock()
		}
	}

	readStderr := func(rd *os.File) {
		defer wg.Done()
		defer rd.Close()
		sc := bufio.NewScanner(rd)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			lastActivityNano.Store(time.Now().UnixNano())
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			if agyEmptyOutput(trimmed) {
				emitLog("system", agyRetryNotice+"\n")
				continue
			}
			lower := strings.ToLower(trimmed)
			handleBgWaitCheck(lower)
			emitLog("stderr", line+"\n")
			mu.Lock()
			if strings.Contains(lower, "jetski: no output produced") ||
				strings.Contains(lower, "permission that headless mode cannot prompt for") {
				softErrLine = trimmed
			}
			stderrLines = appendCapped(stderrLines, trimmed, 8)
			mu.Unlock()
		}
	}

	wg.Add(2)
	go readStdout(stdoutPipe)
	go readStderr(stderrPipe)

	waitErr := cmd.Wait()
	close(stopWatchdog)
	<-watchdogDone
	// Ensure no orphaned descendants linger after main agy exits
	killProcessGroup(cmd, syscall.SIGKILL)

	// Bounded pipe drain so leaked child FDs can never deadlock wg.Wait()
	drained := make(chan struct{})
	go func() {
		wg.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(postExitPipeDrainTimeout):
		_ = stdoutPipe.Close()
		_ = stderrPipe.Close()
		<-drained
	}

	mu.Lock()
	for k := range pendingTextDelta {
		flushTextDelta(k, true)
		delete(pendingTextDelta, k)
	}
	mu.Unlock()

	if reason, _ := abortReason.Load().(string); reason != "" {
		switch reason {
		case "cancelled":
			return protocol.StatusCancelled, 130, "任务已被主控取消"
		case "bg_stall":
			return protocol.StatusFailed, 124, "Antigravity 后台子任务长时间无响应（已自动中止，可点击重派）"
		case "idle_timeout":
			return protocol.StatusFailed, 124, "Antigravity 长时间无新输出超时中止（可点击重派）"
		}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return protocol.StatusCancelled, 130, "任务已被主控取消"
	}

	classified := classifyAgyError(finalError)
	if classified.Kind == "" {
		for _, line := range append(append([]string(nil), stderrLines...), responseLines...) {
			if notice := agyFailureNotice(line); notice != nil {
				classified = *notice
			}
		}
	}
	if classified.Kind == "" && (waitErr != nil || (finalStatus != "" && finalStatus != "SUCCESS" && finalStatus != "OK")) {
		classified = classifyAgyError(strings.Join(stderrLines, "\n") + "\n" + finalResponse)
	}
	if classified.Kind != "" {
		if failure != nil {
			*failure = classified
		}
		code := 1
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			code = ee.ExitCode()
		}
		return protocol.StatusFailed, code, "执行失败：" + truncate(classified.Error(), 320)
	}

	if waitErr != nil {
		exitCode := 1
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		}
		errBlock := finalError
		if errBlock == "" {
			errBlock = joinTailLines(stderrLines, 3)
		}
		if errBlock == "" {
			errBlock = joinTailLines(responseLines, 3)
		}
		summary := fmt.Sprintf("执行失败 (exit=%d)", exitCode)
		if errBlock != "" {
			summary += "：" + truncate(errBlock, 320)
		}
		return protocol.StatusFailed, exitCode, summary
	}

	if finalStatus != "" && finalStatus != "SUCCESS" && finalStatus != "OK" {
		msg := firstNonEmptyStr(finalError, finalResponse, joinTailLines(stderrLines, 3), "Antigravity 返回异常状态 "+finalStatus)
		return protocol.StatusFailed, 1, "执行失败：" + truncate(msg, 320)
	}

	if softErrLine != "" && finalResponse == "" && len(responseLines) == 0 {
		return protocol.StatusFailed, 1, "执行失败：" + truncate(softErrLine, 240)
	}

	if finalResponse != "" {
		lines := make([]string, 0, 8)
		for _, l := range strings.Split(finalResponse, "\n") {
			if t := strings.TrimSpace(l); t != "" {
				lines = append(lines, t)
			}
		}
		if len(lines) == 1 {
			return protocol.StatusPendingReview, 0, "执行完成：" + truncate(lines[0], 420)
		}
		if len(lines) > 1 {
			return protocol.StatusPendingReview, 0, truncate(joinTailLines(lines, 6), 420)
		}
	}

	if len(responseLines) == 0 {
		return protocol.StatusPendingReview, 0, "执行完成，请主控验收"
	}
	if len(responseLines) == 1 {
		return protocol.StatusPendingReview, 0, "执行完成：" + truncate(responseLines[0], 420)
	}
	return protocol.StatusPendingReview, 0, truncate(joinTailLines(responseLines, 6), 420)
}
