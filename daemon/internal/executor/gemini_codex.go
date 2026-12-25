package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

// geminiPlanFn / codexExecFn / geminiReviewFn allow deterministic unit tests while defaulting
// to real Antigravity (Gemini) CLI + Codex CLI execution on macOS nodes.
type geminiCodexHooks struct {
	plan   func(ctx context.Context, workDir string, task protocol.TaskDispatchPayload, cb Callbacks) (string, error)
	codex  func(ctx context.Context, workDir, brief string, task protocol.TaskDispatchPayload, cb Callbacks) (status string, exitCode int, summary string, sessionID string)
	review func(ctx context.Context, workDir, codexSummary string, files []protocol.RunStoryFileChange, task protocol.TaskDispatchPayload, cb Callbacks) (string, error)
}

func (r *Runner) runGeminiDelegatesCodex(ctx context.Context, workDir string, task protocol.TaskDispatchPayload, attachmentDir string, cb Callbacks) (string, int, string) {
	hooks := geminiCodexHooks{
		plan: r.geminiDraftBriefForCodex,
		codex: func(ctx context.Context, cwd, brief string, task protocol.TaskDispatchPayload, cb Callbacks) (string, int, string, string) {
			return r.executeDelegatedCodex(ctx, cwd, brief, task, attachmentDir, cb)
		},
		review: r.geminiReviewCodexResult,
	}
	if r.geminiCodexHooks != nil {
		if r.geminiCodexHooks.plan != nil {
			hooks.plan = r.geminiCodexHooks.plan
		}
		if r.geminiCodexHooks.codex != nil {
			hooks.codex = r.geminiCodexHooks.codex
		}
		if r.geminiCodexHooks.review != nil {
			hooks.review = r.geminiCodexHooks.review
		}
	}
	return r.runGeminiDelegatesCodexWithHooks(ctx, workDir, task, attachmentDir, cb, hooks)
}

func (r *Runner) runGeminiDelegatesCodexWithHooks(
	ctx context.Context,
	workDir string,
	task protocol.TaskDispatchPayload,
	_ string,
	cb Callbacks,
	hooks geminiCodexHooks,
) (string, int, string) {
	diag.Record("gemini_codex", "start", map[string]any{
		"task_id":     task.TaskID,
		"subtask_id":  task.SubTaskID,
		"working_dir": workDir,
	})

	story := protocol.RunStorySummary{
		Mode:          protocol.ToolGeminiCodex,
		NativeApp:     "Codex",
		WorkingDir:    workDir,
		NativeVisible: false,
	}

	// Stage 1: Gemini Architect plans and writes a crisp execution spec for Codex
	cb.OnLog("system", "Step 1: Gemini 正在拆解需求并起草给 Codex 的执行规格…\n")
	brief, planErr := hooks.plan(ctx, workDir, task, cb)
	if ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已取消"
	}
	if planErr != nil || strings.TrimSpace(brief) == "" {
		reason := "直接使用原始任务上下文"
		if planErr != nil {
			reason = truncate(oneLine(planErr.Error()), 90)
		}
		cb.OnLog("system", fmt.Sprintf("[Gemini→Codex] 规划阶段回退（%s），将直接把整理后的任务交付给 Codex 执行。\n", reason))
		brief = buildFallbackCodexBrief(workDir, task)
		story.Stages = append(story.Stages, protocol.RunStoryStage{
			Role:   "gemini",
			Title:  "Gemini 拆解方案",
			Detail: "规划器降级，已整理结构化上下文并移交 Codex",
			Status: "done",
		})
	} else {
		story.DelegatedBrief = truncate(strings.TrimSpace(brief), 420)
		cb.OnLog("stdout", "[Gemini 委托规格]\n"+truncate(strings.TrimSpace(brief), 900)+"\n")
		story.Stages = append(story.Stages, protocol.RunStoryStage{
			Role:   "gemini",
			Title:  "Gemini 拆解方案",
			Detail: truncate(oneLine(brief), 120),
			Status: "done",
		})
	}

	// Stage 2: Codex Builder executes the delegated engineering task
	cb.OnLog("system", "Step 2: 已委托 Codex 执行代码改造与自测…\n")
	var boundByExecutor string
	stageCB := cb
	stageCB.OnSessionBound = func(project, id, tool string) {
		boundByExecutor = id
		if cb.OnSessionBound != nil {
			cb.OnSessionBound(project, id, tool)
		}
	}
	codexStatus, codexCode, codexSummary, codexSessionID := hooks.codex(ctx, workDir, brief, task, stageCB)
	codexSessionID = firstNonEmptyStr(codexSessionID, boundByExecutor)
	if codexSessionID != "" {
		boundID := codexSessionID
		if !strings.HasPrefix(boundID, "codex_") {
			boundID = "codex_" + boundID
		}
		story.NativeSession = boundID
		if cb.OnSessionBound != nil && boundByExecutor != boundID {
			cb.OnSessionBound(task.ProjectID, boundID, protocol.ToolCodex)
		}
	}
	if codexStatus == protocol.StatusCancelled || ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已取消"
	}

	changedFiles := collectGitChangedFiles(workDir)
	story.ChangedFiles = changedFiles

	if codexCode != 0 || codexStatus == protocol.StatusFailed || codexStatus == protocol.StatusBlocked {
		story.Stages = append(story.Stages, protocol.RunStoryStage{
			Role:   "codex",
			Title:  "Codex 执行改造",
			Detail: truncate(oneLine(codexSummary), 140),
			Status: "failed",
		})
		story.Conclusion = "Codex 执行受阻：" + truncate(oneLine(codexSummary), 180)
		emitRunStory(cb, story)
		return codexStatus, codexCode, codexSummary
	}

	codexDetail := truncate(oneLine(codexSummary), 140)
	if len(changedFiles) > 0 {
		codexDetail = fmt.Sprintf("改动了 %d 个文件 · %s", len(changedFiles), codexDetail)
	}
	story.Stages = append(story.Stages, protocol.RunStoryStage{
		Role:   "codex",
		Title:  "Codex 执行改造",
		Detail: codexDetail,
		Status: "done",
	})

	// Stage 3: Gemini Architect reviews Codex diff & produces a human-readable conclusion
	cb.OnLog("system", "Step 3: Gemini 正在复核改动并生成一句话结论…\n")
	reviewSummary, reviewErr := hooks.review(ctx, workDir, codexSummary, changedFiles, task, cb)
	if ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已取消"
	}
	finalSummary := strings.TrimSpace(reviewSummary)
	if reviewErr != nil || finalSummary == "" {
		finalSummary = buildConciseFallbackConclusion(codexSummary, changedFiles)
		story.Stages = append(story.Stages, protocol.RunStoryStage{
			Role:   "gemini",
			Title:  "Gemini 复核验收",
			Detail: "已汇总 Codex 执行结果与变更清单",
			Status: "done",
		})
	} else {
		cb.OnLog("stdout", "\n[Gemini 复核结论]\n"+finalSummary+"\n")
		story.Stages = append(story.Stages, protocol.RunStoryStage{
			Role:   "gemini",
			Title:  "Gemini 复核验收",
			Detail: truncate(oneLine(finalSummary), 140),
			Status: "done",
		})
	}

	story.Conclusion = truncate(finalSummary, 480)
	emitRunStory(cb, story)

	diag.Record("gemini_codex", "completed", map[string]any{
		"task_id":       task.TaskID,
		"subtask_id":    task.SubTaskID,
		"codex_session": story.NativeSession,
		"changed_files": len(changedFiles),
	})

	return protocol.StatusPendingReview, 0, truncate(finalSummary, 1000)
}

func (r *Runner) geminiDraftBriefForCodex(ctx context.Context, workDir string, task protocol.TaskDispatchPayload, cb Callbacks) (string, error) {
	binPath, ok := macos.FindCLIPath("agy")
	if !ok {
		return "", fmt.Errorf("未找到 Antigravity/Gemini CLI (agy)")
	}

	gitSnap, _ := gitStatusSnapshot(workDir)
	memory, user := splitAgyMemory(task.Prompt)
	plannerPrompt := fmt.Sprintf(`你现在担任「Gemini 架构师」，需要把用户的任务拆解成一份清晰、可直接交给 Codex 执行的工程规格说明。
注意：你只做规划与委托，不要直接修改代码文件！

项目目录：%s
当前 Git 状态：%s
项目规则：%s

用户原始需求：
%s

请输出简明中文工程委托书（不超过 400 字），包含：
1. 目标与边界（1-2 句）
2. 具体修改步骤（编号列表）
3. 验收与测试要求（1-2 句）`, EscapeAgyContextSlashCommands(workDir),
		EscapeAgyContextSlashCommands(firstNonEmptyStr(truncate(gitSnap, 400), "干净工作区")),
		EscapeAgyContextSlashCommands(memory), user)

	args := []string{
		"--dangerously-skip-permissions",
		"--mode", "plan",
		"--output-format", "stream-json",
		"--print-timeout", "4m",
	}
	if pid := strings.TrimSpace(task.ProjectID); pid != "" && !strings.HasPrefix(pid, "sandbox:") && pid != "default-cli-project" {
		args = append(args, "--project", pid)
	}
	args = append(geminiPlannerOptions(args, task), "-p", plannerPrompt)

	planCtx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()

	cmd := exec.Command(binPath, args...)
	cmd.Dir = workDir
	home, _ := os.UserHomeDir()
	cmd.Env = macos.AgyEnvironment(augmentedEnv(), macos.ReadAgySettings(home))
	quietCB := Callbacks{
		OnLog: func(stream, chunk string) {
			// Forward concise step lines only so the story stays uncluttered
			if strings.HasPrefix(strings.TrimSpace(chunk), "Step ") {
				cb.OnLog("system", "[Gemini 规划] "+strings.TrimSpace(chunk)+"\n")
			}
		},
	}
	status, code, summary := r.streamAgyProcessClassified(planCtx, cmd, quietCB, nil)
	if code != 0 || status == protocol.StatusFailed || status == protocol.StatusBlocked {
		return "", fmt.Errorf("%s", firstNonEmptyStr(summary, "Gemini 规划调用失败"))
	}
	return strings.TrimSpace(summary), nil
}

func (r *Runner) executeDelegatedCodex(ctx context.Context, workDir, brief string, task protocol.TaskDispatchPayload, attachmentDir string, cb Callbacks) (string, int, string, string) {
	memory, user := splitAgyMemory(task.Prompt)
	codexPrompt := fmt.Sprintf(`以下任务由 Gemini 架构师拆解并委托你（Codex）执行，请遵循用户要求的目标与权限边界，并在最后用简洁中文汇报结果与验证情况。

[用户原始需求]
%s

[Gemini 架构师执行规格]
%s`, user, brief)
	// A Gemini model selected for the planner is not a Codex model override.
	if geminiPlannerModel(strings.TrimSpace(task.Model)) {
		task.Model = ""
	}
	return r.runCodex(ctx, workDir, task, attachmentDir, memory, codexPrompt, cb)
}

func geminiPlannerModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(model), "gemini-")
}

func geminiPlannerOptions(args []string, task protocol.TaskDispatchPayload) []string {
	options := validatedAgyOptions(task)
	if geminiPlannerModel(options.model) {
		args = append(args, "--model", options.model)
	}
	switch options.effort {
	case "low", "medium", "high":
		args = append(args, "--effort", options.effort)
	}
	return args
}

func (r *Runner) geminiReviewCodexResult(
	ctx context.Context,
	workDir, codexSummary string,
	files []protocol.RunStoryFileChange,
	task protocol.TaskDispatchPayload,
	_ Callbacks,
) (string, error) {
	binPath, ok := macos.FindCLIPath("agy")
	if !ok {
		return "", fmt.Errorf("agy unavailable")
	}

	var fileLines []string
	for _, f := range files {
		fileLines = append(fileLines, fmt.Sprintf("- [%s] %s (+%d / -%d)", firstNonEmptyStr(f.Status, "M"), f.Path, f.Added, f.Removed))
	}
	fileBlock := "（无工作区文件变更）"
	if len(fileLines) > 0 {
		fileBlock = strings.Join(fileLines, "\n")
	}

	_, user := splitAgyMemory(task.Prompt)
	reviewPrompt := fmt.Sprintf(`你是「Gemini 架构师」，刚刚委托 Codex 完成了以下任务。请结合改动文件与 Codex 汇报，用 2-3 句自然简洁的中文总结结果（直接说结论、改动重点和是否需要人工进一步确认，不要使用 Markdown 标题符号或机器日志腔）。

用户原始需求：%s
变更文件：
%s
Codex 汇报：
%s`, truncate(user, 500), EscapeAgyContextSlashCommands(fileBlock), EscapeAgyContextSlashCommands(truncate(codexSummary, 900)))

	args := []string{
		"--dangerously-skip-permissions",
		"--mode", "plan",
		"--output-format", "stream-json",
		"--print-timeout", "2m",
	}
	args = append(geminiPlannerOptions(args, task), "-p", reviewPrompt)
	revCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	cmd := exec.Command(binPath, args...)
	cmd.Dir = workDir
	home, _ := os.UserHomeDir()
	cmd.Env = macos.AgyEnvironment(augmentedEnv(), macos.ReadAgySettings(home))
	status, code, summary := r.streamAgyProcessClassified(revCtx, cmd, Callbacks{}, nil)
	if code != 0 || status == protocol.StatusFailed || status == protocol.StatusBlocked {
		return "", fmt.Errorf("%s", summary)
	}
	return strings.TrimSpace(summary), nil
}

func buildFallbackCodexBrief(workDir string, task protocol.TaskDispatchPayload) string {
	return fmt.Sprintf("工作目录：%s\n请按用户需求直接完成实现，并运行相关测试确认无回归。", filepath.Base(workDir))
}

func buildConciseFallbackConclusion(codexSummary string, files []protocol.RunStoryFileChange) string {
	clean := strings.TrimSpace(strings.TrimPrefix(codexSummary, "执行完成："))
	if len(files) > 0 {
		if clean != "" {
			return fmt.Sprintf("已由 Gemini 委托 Codex 完成，共涉及 %d 个文件变更。%s", len(files), truncate(clean, 240))
		}
		return fmt.Sprintf("已由 Gemini 委托 Codex 完成，共涉及 %d 个文件变更，请验收。", len(files))
	}
	if clean != "" {
		return truncate(clean, 300)
	}
	return "已由 Gemini 委托 Codex 执行完成。"
}

// collectGitChangedFiles gathers a concise, structured list of modified/added files and line deltas.
func collectGitChangedFiles(dir string) []protocol.RunStoryFileChange {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	statusOut, err := exec.CommandContext(ctx, "git", "-C", dir, "status", "--porcelain").Output()
	if err != nil {
		return nil
	}
	rawLines := strings.Split(strings.TrimRight(string(statusOut), "\r\n"), "\n")
	fileOrder := make([]string, 0, len(rawLines))
	byPath := map[string]*protocol.RunStoryFileChange{}
	for _, line := range rawLines {
		if len(line) < 4 {
			continue
		}
		st := strings.TrimSpace(line[:2])
		p := strings.TrimSpace(line[3:])
		if idx := strings.Index(p, " -> "); idx >= 0 {
			p = strings.TrimSpace(p[idx+4:])
		}
		if p == "" {
			continue
		}
		if _, exists := byPath[p]; !exists {
			fileOrder = append(fileOrder, p)
			byPath[p] = &protocol.RunStoryFileChange{Path: p, Status: st}
		}
	}

	if numstatOut, nErr := exec.CommandContext(ctx, "git", "-C", dir, "diff", "--numstat").Output(); nErr == nil {
		for _, line := range strings.Split(string(numstatOut), "\n") {
			parts := strings.Split(line, "\t")
			if len(parts) < 3 {
				continue
			}
			p := strings.TrimSpace(parts[2])
			added, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
			removed, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
			if item, ok := byPath[p]; ok {
				item.Added += added
				item.Removed += removed
			} else if p != "" {
				fileOrder = append(fileOrder, p)
				byPath[p] = &protocol.RunStoryFileChange{Path: p, Status: "M", Added: added, Removed: removed}
			}
		}
	}

	out := make([]protocol.RunStoryFileChange, 0, len(fileOrder))
	for _, p := range fileOrder {
		if len(out) >= 24 {
			break
		}
		out = append(out, *byPath[p])
	}
	return out
}

func emitRunStory(cb Callbacks, story protocol.RunStorySummary) {
	if cb.OnLog == nil {
		return
	}
	raw, err := json.Marshal(story)
	if err != nil {
		return
	}
	cb.OnLog("system", protocol.StoryLogTag+string(raw)+"\n")
}
