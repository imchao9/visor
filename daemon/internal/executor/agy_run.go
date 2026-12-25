package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

func agyUseACP() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("VISOR_AGY_TRANSPORT")), "cli")
}

func agyAutoApprove(mode string, settings macos.AgySettings) bool {
	var permission string
	_ = json.Unmarshal(settings.ToolPermission, &permission)
	return mode != "plan" && mode != "accept-edits" && (permission == "" || permission == "always-proceed")
}

func (r *Runner) runAgy(ctx context.Context, bin, cwd string, task protocol.TaskDispatchPayload, attachment, memory, user string, cb Callbacks) (string, int, string) {
	home, _ := os.UserHomeDir()
	settings := macos.ReadAgySettings(home)
	env := macos.AgyEnvironment(augmentedEnv(), settings)
	options := validatedAgyOptions(task)
	id := agyResumeID(task)
	memory = EscapeAgyContextSlashCommands(memory)
	projectID := strings.TrimSpace(task.ProjectID)
	if projectID == "" {
		if project, ok := macos.ResolveAntigravityProject("", cwd); ok {
			projectID = project.ID
		}
	}
	if original := cb.OnSessionBound; original != nil {
		cb.OnSessionBound = func(project, id, tool string) {
			original(firstNonEmptyStr(project, projectID), id, tool)
		}
	}
	autoApprove := agyAutoApprove(options.mode, settings)
	if agyUseACP() {
		acpOptions := options
		if acpOptions.model == "" {
			acpOptions.model = validatedAgyOptions(protocol.TaskDispatchPayload{Model: settings.Model}).model
		}
		status, code, summary, err := r.runAgyACP(ctx, bin, cwd, task, projectID, attachment, id, memory, user, env, acpOptions, autoApprove, cb)
		if !errors.Is(err, errAgyACPUnsupported) || ctx.Err() != nil {
			return status, code, summary
		}
		cb.OnLog("system", "[Antigravity] ACP 初始化不可用，回退至 CLI。\n")
	}

	var catchUp string
	useDefaultModel := false
	for attempt := 0; ; attempt++ {
		args := []string{"--output-format", "stream-json", "--print-timeout", defaultAgyPrintTimeout.String()}
		// Keep the same permission policy if ACP is unsupported.
		if autoApprove {
			args = append(args, "--dangerously-skip-permissions")
		}
		if pid := explicitProjectID(task.ProjectID); pid != "" {
			args = append(args, "--project", pid)
		}
		if id != "" {
			args = append(args, "--conversation", id)
		}
		if attachment != "" {
			args = append(args, "--add-dir", attachment)
		}
		if useDefaultModel && settings.Model != "" {
			args = append(args, "--settings", `{"model":""}`)
		}
		for _, opt := range []struct{ key, value string }{{"--model", options.model}, {"--effort", options.effort}, {"--mode", options.mode}} {
			if opt.value != "" {
				args = append(args, opt.key, opt.value)
			}
		}
		prompt := spliceMemoryPackIntoPrompt(memory, user)
		if catchUp != "" {
			prompt += "\n\n" + catchUp
		}
		cmd := exec.Command(bin, append(args, "-p", prompt)...)
		cmd.Dir, cmd.Env = cwd, env
		var failure agyFailure
		lastSession := id
		streamCB := cb
		streamCB.OnSessionBound = func(project, conversation, tool string) {
			lastSession = conversation
			if cb.OnSessionBound != nil {
				cb.OnSessionBound(project, conversation, tool)
			}
		}
		status, code, summary := r.streamAgyProcessClassified(ctx, cmd, streamCB, &failure)
		if attempt > 0 || ctx.Err() != nil || status != protocol.StatusFailed || !failure.recoverable() {
			return status, code, summary
		}
		cb.OnLog("system", "[Antigravity] "+string(failure.Kind)+"，正在新建会话并重试一次。\n")
		catchUp = agyCatchUp(lastSession)
		id = ""
		if failure.Kind == agyStaleModel || failure.Kind == agyPoisoned {
			options.model = ""
			useDefaultModel = true
		}
	}
}

func (r *Runner) runAgyACP(ctx context.Context, bin, cwd string, task protocol.TaskDispatchPayload, projectID, attachment, id, memory, user string, env []string, options agyOptions, autoApprove bool, cb Callbacks) (string, int, string, error) {
	var retiredModel string
	for attempt := 0; ; attempt++ {
		s, err := r.AgyACP.acquire(id, cwd, memory, attachment, autoApprove)
		systemMemory := s != nil && s.capabilities.systemMemory()
		if s == nil && err == nil {
			s, systemMemory, err = r.AgyACP.open(ctx, bin, cwd, attachment, id, memory, env, autoApprove)
		}
		var summary string
		if err == nil {
			s.mu.Lock()
			s.info = protocol.LocalAgentTask{Title: task.Title, ProjectID: projectID, ProjectPath: cwd, Transport: "acp"}
			s.mu.Unlock()
			if retiredModel != "" {
				options.model = s.fallbackModel(retiredModel)
			}
			err = s.syncConfig(ctx, options)
			if err == nil {
				if cb.OnSessionBound != nil {
					cb.OnSessionBound(projectID, s.id, protocol.ToolAntigravity)
				}
				cb.OnLog("system", "[Antigravity] 已连接 ACP 会话。\n")
				prompt := user
				if !systemMemory {
					prompt = spliceMemoryPackIntoPrompt(memory, user)
				}
				summary, err = s.prompt(ctx, prompt, r.CLIIdleTimeout, cb)
			}
			if err == nil {
				r.AgyACP.release(s)
				return protocol.StatusPendingReview, 0, firstNonEmptyStr(truncate(summary, 420), "执行完成，请主控验收"), nil
			}
			if ctx.Err() != nil || errors.Is(err, errAgyACPIdle) {
				s.cancel()
				// A short close window lets agy process cancel before process-group cleanup.
				r.AgyACP.retire(s, true)
			} else {
				r.AgyACP.retire(s, false)
			}
		}
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return protocol.StatusCancelled, 130, "任务已被主控取消", err
		}
		if attempt > 0 && errors.Is(err, errAgyACPUnsupported) {
			err = fmt.Errorf("Antigravity ACP 恢复失败：%v", err)
		}
		var failure agyFailure
		if attempt == 0 && errors.As(err, &failure) && failure.recoverable() {
			cb.OnLog("system", "[Antigravity] "+string(failure.Kind)+"，正在新建会话并重试一次。\n")
			historyID := id
			if s != nil {
				historyID = s.id
			}
			if catchUp := agyCatchUp(historyID); catchUp != "" {
				memory = strings.TrimSpace(memory + "\n\n" + catchUp)
			}
			id = ""
			if failure.Kind == agyStaleModel || failure.Kind == agyPoisoned {
				retiredModel = options.model
				if retiredModel == "" {
					retiredModel = failure.Model
				}
				options.model = ""
			}
			continue
		}
		if errors.Is(err, errAgyACPIdle) {
			return protocol.StatusFailed, 124, err.Error(), err
		}
		return protocol.StatusFailed, 1, "Antigravity ACP 执行失败：" + truncate(err.Error(), 400), err
	}
}

func agyCatchUp(id string) string {
	if id == "" {
		return ""
	}
	return EscapeAgyContextSlashCommands(macos.RecentAgyConversationContext(id))
}

func (r *Runner) tryAgySteering(ctx context.Context, cwd string, task protocol.TaskDispatchPayload, user string, cb Callbacks) (bool, error) {
	agyDesktop := task.ExecutorType == protocol.ExecutorDesktop &&
		(strings.EqualFold(task.TargetApp, "Antigravity") || task.TargetApp == "" && strings.EqualFold(task.AgentTool, protocol.ToolAntigravity))
	if !agyUseACP() || task.UseWorktree || len(task.Attachments) > 0 ||
		(task.ExecutorType != "" && task.ExecutorType != protocol.ExecutorCLI && !agyDesktop) ||
		validatedAgyOptions(task) != (agyOptions{}) {
		return false, nil
	}
	switch strings.ToLower(strings.TrimSpace(task.AgentTool)) {
	case "", protocol.ToolAuto, protocol.ToolAntigravity, "agy":
		return r.AgyACP.trySteer(ctx, agyResumeID(task), cwd, user, cb)
	default:
		return false, nil
	}
}
