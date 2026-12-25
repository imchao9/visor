package executor

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/daemon/internal/macos"
	"github.com/imchao9/visor/shared/protocol"
)

type Callbacks struct {
	OnLog          func(stream, chunk string)
	OnArtifact     func(name, mimeType, dataB64 string)
	OnArtifactMeta func(art protocol.RunArtifactPayload)
	OnSessionBound func(projectID, conversationID, agentTool string)
	OnNeedApproval func(toolName, description, commandPreview string) (bool, error)
	OnResultMeta   func(resultText string, stepLogs []string, artifactPaths []string, errorMsg string)
}

type workspaceGate struct {
	ch          chan struct{}
	mu          sync.Mutex
	holderTitle string
}

type Runner struct {
	SandboxRoot        string
	AttachmentsRoot    string
	ServerURL          string
	NodeToken          string
	CLIIdleTimeout     time.Duration
	BgTaskStallTimeout time.Duration
	MemoryPack         protocol.MemoryPackConfig
	AgyACP             AgyACPManager
	CodexAppServer     CodexAppServerManager
	OMPACP             OMPACPManager

	gateMu    sync.Mutex
	gates     map[string]*workspaceGate
	desktopMu sync.Mutex

	// Optional Computer Use dependency hooks (nil defaults to real macOS / HTTP implementations)
	captureDisplayFn  func(displayIdx, quality, maxWidth int) (string, int, int, []protocol.DisplayInfo, error)
	captureAXTreeFn   func(displayIdx, maxElements int) (*macos.AXSnapshot, error)
	executeGUIFn      func(act protocol.ComputerUseAction) error
	getCursorPosFn    func() (float64, float64, bool)
	visionHTTPClient  *http.Client
	visionSettleScale float64
	geminiCodexHooks  *geminiCodexHooks
}

func NewRunner(sandboxRoot string) (*Runner, error) {
	absRoot, err := filepath.Abs(sandboxRoot)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(absRoot, 0o755); err != nil {
		return nil, err
	}
	return &Runner{
		SandboxRoot: absRoot,
		MemoryPack:  protocol.DefaultDispatchPolicy().MemoryPack,
		gates:       make(map[string]*workspaceGate),
	}, nil
}

func (r *Runner) acquireWorkDirLock(ctx context.Context, workDir, taskTitle string, cb Callbacks) (func(), error) {
	key := filepath.Clean(workDir)
	r.gateMu.Lock()
	if r.gates == nil {
		r.gates = make(map[string]*workspaceGate)
	}
	g, ok := r.gates[key]
	if !ok {
		g = &workspaceGate{ch: make(chan struct{}, 1)}
		r.gates[key] = g
	}
	r.gateMu.Unlock()

	select {
	case g.ch <- struct{}{}:
		g.mu.Lock()
		g.holderTitle = taskTitle
		g.mu.Unlock()
	default:
		g.mu.Lock()
		holder := g.holderTitle
		g.mu.Unlock()
		dirName := filepath.Base(key)
		if holder != "" {
			cb.OnLog("stdout", fmt.Sprintf("排队等待中：同项目（%s）有前序任务「%s」正在执行，完成后将自动开始…\n", dirName, truncate(holder, 42)))
		} else {
			cb.OnLog("stdout", fmt.Sprintf("排队等待中：同项目（%s）有前序任务正在执行，完成后将自动开始…\n", dirName))
		}
		select {
		case g.ch <- struct{}{}:
			g.mu.Lock()
			g.holderTitle = taskTitle
			g.mu.Unlock()
			cb.OnLog("stdout", fmt.Sprintf("前序任务已释放工作区，开始执行当前任务（%s）…\n", dirName))
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}

	var once sync.Once
	release := func() {
		once.Do(func() {
			g.mu.Lock()
			g.holderTitle = ""
			g.mu.Unlock()
			<-g.ch
		})
	}
	return release, nil
}

func (r *Runner) autoMatchProjectSubdir(text string) (string, string) {
	norm := func(s string) string {
		s = strings.ToLower(s)
		repl := strings.NewReplacer("-", "", "_", "", " ", "", "+", "")
		return repl.Replace(s)
	}
	haystack := norm(text)
	if haystack == "" {
		return "", ""
	}
	bestPath := ""
	bestID := ""
	bestLen := 0
	for _, p := range macos.ScanLocalProjects(r.SandboxRoot) {
		key := norm(p.Name)
		if len(key) < 3 {
			continue
		}
		if strings.Contains(haystack, key) && len(key) > bestLen {
			bestLen = len(key)
			bestPath = p.Path
			if p.Source == "antigravity" {
				bestID = p.ID
			} else {
				bestID = ""
			}
		}
	}
	return bestPath, bestID
}

// ResolveSandboxDir guarantees any requested working directory stays inside SandboxRoot,
// a configured local Antigravity project workspace, known local AI agent workspace roots
// (~/.codex, ~/.claude, ~/.gemini, ~/.agents), or an active local Codex/Claude session workspace.
func (r *Runner) ResolveSandboxDir(rel string) (string, error) {
	if strings.TrimSpace(rel) == "" {
		return r.SandboxRoot, nil
	}
	candidate := strings.TrimSpace(rel)
	home, _ := os.UserHomeDir()
	if strings.HasPrefix(candidate, "~/") && home != "" {
		candidate = filepath.Join(home, strings.TrimPrefix(candidate, "~/"))
	} else if candidate == "~" && home != "" {
		candidate = home
	}
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(r.SandboxRoot, candidate)
	}
	absTarget, err := filepath.Abs(candidate)
	if err != nil {
		return "", err
	}

	isInside := func(root, target string) bool {
		if root == "" {
			return false
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return false
		}
		diff, err := filepath.Rel(absRoot, target)
		return err == nil && diff != ".." && !strings.HasPrefix(diff, ".."+string(filepath.Separator))
	}

	allowed := isInside(r.SandboxRoot, absTarget)
	if !allowed {
		for _, p := range macos.ScanLocalProjects(r.SandboxRoot) {
			for _, pRoot := range p.Paths {
				if isInside(pRoot, absTarget) {
					allowed = true
					break
				}
			}
			if allowed {
				break
			}
		}
	}
	// Allow local AI agent home workspaces (~/.codex, ~/.codex/worktrees/*, ~/.claude, ~/.gemini, ~/.agents, ~/.muse)
	// which Codex Automations and CLI sessions legitimately execute inside.
	if !allowed && home != "" {
		for _, sub := range []string{".codex", ".claude", ".gemini", ".agents", ".muse"} {
			if isInside(filepath.Join(home, sub), absTarget) {
				allowed = true
				break
			}
		}
	}
	// Allow existing workspace directories of live/recent Codex or Claude sessions under $HOME
	// (strictly excluding $HOME itself or system directories).
	if !allowed && home != "" && absTarget != filepath.Clean(home) && isInside(home, absTarget) {
		if st, stErr := os.Stat(absTarget); stErr == nil && st.IsDir() {
			localAgents, _, _ := macos.ScanLocalAgents()
			for _, ag := range localAgents {
				p := strings.TrimSpace(ag.ProjectPath)
				if p == "" || filepath.Clean(p) == filepath.Clean(home) {
					continue
				}
				if isInside(p, absTarget) {
					allowed = true
					break
				}
			}
		}
	}
	if !allowed {
		return "", fmt.Errorf("working directory %q escapes allowed workspace roots", rel)
	}
	if err := os.MkdirAll(absTarget, 0o755); err != nil {
		return "", err
	}
	return absTarget, nil
}

// ExecuteTask runs a dispatched task using CLI, Desktop GUI, Shell, or Computer Use Vision executor.
func (r *Runner) ExecuteTask(ctx context.Context, task protocol.TaskDispatchPayload, cb Callbacks) (status string, exitCode int, summary string) {
	if cb.OnLog == nil {
		cb.OnLog = func(string, string) {}
	}
	tool := strings.ToLower(strings.TrimSpace(task.AgentTool))
	if (tool == "" || tool == protocol.ToolAuto) && !task.ForceNewSession && strings.HasPrefix(task.ConversationID, protocol.OMPConversationPrefix) {
		tool = protocol.ToolOMP
		task.AgentTool = tool
	}
	if tool == protocol.ToolOMP {
		if task.ExecutorType != "" && task.ExecutorType != protocol.ExecutorCLI {
			return protocol.StatusFailed, 1, "OMP 需要 CLI 执行器"
		}
		if strings.TrimSpace(task.WorkingDir) == "" && ompResumeID(task) != "" {
			task.WorkingDir = r.OMPACP.sessionDir(ompResumeID(task))
			if task.WorkingDir == "" {
				task.WorkingDir = macos.OMPSessionWorkingDir(ompResumeID(task))
			}
		}
	}

	// A specific project ID must resolve before any implicit directory selection.
	if projectID := explicitProjectID(task.ProjectID); strings.TrimSpace(task.WorkingDir) == "" && projectID != "" {
		project, registered := macos.ResolveAntigravityProject(projectID, "")
		if !registered {
			for _, p := range macos.ScanLocalProjects(r.SandboxRoot) {
				if p.Source == "antigravity" {
					continue
				}
				if p.ID == projectID {
					project = p
					break
				}
				if project.ID == "" && strings.EqualFold(p.Name, projectID) {
					project = p
				}
			}
		}
		if strings.TrimSpace(project.Path) == "" {
			msg := fmt.Sprintf("本机未找到显式项目「%s」的工作目录，任务已中止", projectID)
			cb.OnLog("stderr", msg+"\n")
			return protocol.StatusFailed, 1, msg
		}
		task.WorkingDir = project.Path
		if project.Source == "antigravity" {
			task.ProjectID = project.ID
		}
	}

	workDir, err := r.ResolveSandboxDir(task.WorkingDir)
	if err != nil {
		cb.OnLog("stderr", err.Error()+"\n")
		return protocol.StatusBlocked, 1, "项目目录校验失败: " + err.Error()
	}
	if strings.TrimSpace(task.WorkingDir) == "" {
		if matchedPath, matchedID := r.autoMatchProjectSubdir(task.Title + " " + task.Prompt); matchedPath != "" {
			workDir = matchedPath
			if task.ProjectID == "" {
				task.ProjectID = matchedID
			}
			cb.OnLog("system", fmt.Sprintf("[Visor] 自动定位到项目目录: %s\n", workDir))
		}
	} else {
		cb.OnLog("system", fmt.Sprintf("[Visor] 使用指定项目目录: %s\n", workDir))
	}

	rawPrompt := task.Prompt
	if ctx.Err() != nil {
		return protocol.StatusCancelled, 130, "任务已取消"
	}
	if resp, handled := r.CodexAppServer.answerDispatchedQuestion(task, workDir); handled {
		if !resp.Delivered {
			return protocol.StatusFailed, 1, resp.Error
		}
		if cb.OnSessionBound != nil {
			cb.OnSessionBound(task.ProjectID, resp.ConversationID, protocol.ToolCodex)
		}
		cb.OnLog("system", "[Codex] "+resp.Message+"。\n")
		return protocol.StatusPendingReview, 0, resp.Message
	}

	// DeskFleet-style risky command mobile approval gate (evaluated on original user prompt before memory pack injection)
	hadApproval := false
	if risky, reason := IsRiskyCommand(rawPrompt); risky && cb.OnNeedApproval != nil {
		cb.OnLog("system", fmt.Sprintf("[安全审批] 检测到高危操作（%s），等待手机端主控审批...\n", reason))
		approved, err := cb.OnNeedApproval(task.AgentTool, reason, truncate(rawPrompt, 200))
		if err != nil {
			if ctx.Err() != nil {
				cb.OnLog("stderr", "[安全审批] 等待审批期间任务已取消。\n")
				return protocol.StatusCancelled, 130, "任务在等待审批期间已被取消"
			}
			cb.OnLog("stderr", "[安全审批] 审批超时或通信异常，任务进入阻塞态。\n")
			return protocol.StatusBlocked, 1, "高危操作审批超时未处理：" + reason
		}
		if !approved {
			cb.OnLog("stderr", "[安全审批] 主控已拒绝该高危操作，任务中止。\n")
			return protocol.StatusBlocked, 1, "高危操作未获主控批准：" + reason
		}
		hadApproval = true
		cb.OnLog("system", "[安全审批] 主控已批准，继续执行。\n")
	}

	// DeskFleet-style isolated Git Worktree when requested
	baseDir := workDir
	createdWorktreeDir := ""
	var diffStatFn func() string
	if task.UseWorktree {
		if wtDir, df, wtErr := r.PrepareWorktree(workDir, task.SubTaskID); wtErr == nil {
			cb.OnLog("system", fmt.Sprintf("[Worktree] 已切出独立 Git Worktree: %s\n", wtDir))
			workDir = wtDir
			createdWorktreeDir = wtDir
			diffStatFn = df
		} else {
			cb.OnLog("system", fmt.Sprintf("[Worktree] 当前目录非 Git 仓库，回退至普通沙箱目录 (%v)\n", wtErr))
		}
	}

	// Materialize any user-attached screenshots/photos outside the git repo (~/.visor/attachments/<runID>/)
	var (
		attachmentDir string
		localAtts     []MaterializedAttachment
	)
	if len(task.Attachments) > 0 {
		dir, files, aErr := r.MaterializeAttachments(ctx, task)
		if aErr != nil {
			cb.OnLog("stderr", fmt.Sprintf("[Visor] 图片附件落盘失败: %v\n", aErr))
		} else if len(files) > 0 {
			attachmentDir = dir
			localAtts = files
			cb.OnLog("system", fmt.Sprintf("[Visor] 已接收 %d 张图片附件 → %s\n", len(files), dir))
			if tool != protocol.ToolOMP {
				task.Prompt = BuildPromptWithAttachments(task.Prompt, files)
			}
		}
	}

	// Emit session reuse decision breadcrumb & run log when provided by controller
	if task.SessionReuse != nil && task.SessionReuse.Mode != "" && task.SessionReuse.Mode != protocol.SessionModeNotApplicable {
		diag.Record("session_reuse", task.SessionReuse.Mode, map[string]any{
			"task_id":       task.TaskID,
			"subtask_id":    task.SubTaskID,
			"run_id":        task.RunID,
			"mode":          task.SessionReuse.Mode,
			"reused":        task.SessionReuse.Reused,
			"forced_new":    task.SessionReuse.ForcedNew,
			"session_id":    task.SessionReuse.SessionID,
			"session_title": task.SessionReuse.SessionTitle,
			"score":         task.SessionReuse.Score,
			"threshold":     task.SessionReuse.Threshold,
		})
		if cb.OnLog != nil {
			detail := strings.TrimSpace(task.SessionReuse.Label)
			if task.SessionReuse.Reason != "" {
				detail += "（" + task.SessionReuse.Reason + "）"
			}
			cb.OnLog("system", protocol.SessionReuseLogTag+detail+"\n")
		}
	}

	agyMemory, agyUser := "", task.Prompt
	// P0: Automatic project memory pack injection (AGENTS.md / CLAUDE.md / .cursor/rules)
	if shouldInjectMemoryPack(task) {
		memCfg := r.MemoryPack
		if task.MemoryPack != nil {
			memCfg = protocol.NormalizeMemoryPackConfig(*task.MemoryPack)
		} else if memCfg.MaxChars <= 0 {
			memCfg = protocol.DefaultDispatchPolicy().MemoryPack
		}
		var memRep protocol.MemoryPackReport
		usePre := strings.TrimSpace(task.PreInjectedMemoryPack) != "" &&
			(task.PreInjectedMemoryMeta == nil ||
				strings.TrimSpace(task.PreInjectedMemoryMeta.WorkingDir) == "" ||
				pathsEqualClean(task.PreInjectedMemoryMeta.WorkingDir, baseDir))
		if usePre {
			injectedPrompt, rep, handled := ApplyPreInjectedMemoryPack(task.Prompt, task.PreInjectedMemoryPack, task.PreInjectedMemoryMeta, memCfg)
			if handled {
				task.Prompt = injectedPrompt
				memRep = rep
			} else {
				memRep = rep
			}
		} else {
			injectedPrompt, _, rep := AssembleMemoryPack(task.Prompt, baseDir, MemoryPackOptions{
				Config: memCfg,
				Source: "daemon",
			})
			task.Prompt = injectedPrompt
			memRep = rep
		}
		emitMemoryPackObservability(task, memRep, cb)
		if memRep.Injected || (usePre && memRep.Deduplicated) {
			if memory, user := splitAgyMemory(task.Prompt); memory != "" {
				agyMemory, agyUser = memory, user
			}
		}
	}

	if handled, steerErr := r.tryAgySteering(ctx, workDir, task, agyUser, cb); handled {
		switch {
		case ctx.Err() != nil || errors.Is(steerErr, context.Canceled):
			return protocol.StatusCancelled, 130, "纠偏请求已取消"
		case steerErr != nil:
			return protocol.StatusFailed, 1, "Antigravity 纠偏失败：" + truncate(steerErr.Error(), 400)
		default:
			return protocol.StatusPendingReview, 0, "纠偏指令已处理，后续输出归入原会话"
		}
	}

	if tool == protocol.ToolOMP && ompUsesACP() && !task.UseWorktree {
		if handled, steerErr := r.OMPACP.trySteer(ctx, workDir, task, agyMemory, ompPrompt(agyUser, localAtts)); handled {
			switch {
			case ctx.Err() != nil:
				return protocol.StatusCancelled, 130, "OMP 纠偏请求已取消"
			case steerErr != nil:
				return protocol.StatusFailed, 1, "OMP 纠偏失败：" + steerErr.Error()
			default:
				cb.OnLog("system", "[OMP] 纠偏指令已送达当前回合。\n")
				if cb.OnSessionBound != nil {
					cb.OnSessionBound(task.ProjectID, protocol.OMPConversationPrefix+ompResumeID(task), protocol.ToolOMP)
				}
				return protocol.StatusPendingReview, 0, "OMP 纠偏指令已送达，后续输出归入原会话"
			}
		}
	}

	if codexUsesAppServer() && !task.UseWorktree && attachmentDir == "" &&
		(task.ExecutorType == "" || task.ExecutorType == protocol.ExecutorCLI) &&
		(tool == "" || tool == protocol.ToolAuto || tool == protocol.ToolCodex || tool == protocol.ToolGeminiCodex) {
		_, user := splitAgyMemory(task.Prompt)
		if handled, err := r.CodexAppServer.trySteer(ctx, codexResumeID(task), workDir, user, cb); handled {
			switch {
			case ctx.Err() != nil:
				return protocol.StatusCancelled, 130, "纠偏请求已取消"
			case err != nil:
				return protocol.StatusFailed, 1, "Codex 纠偏失败：" + truncate(err.Error(), 400)
			default:
				return protocol.StatusPendingReview, 0, "纠偏指令已送达，后续输出归入原会话"
			}
		}
	}

	// Serialize mutating CLI tasks that target the exact same workspace directory (without worktree)
	// so concurrent coding agents never clobber each other's files or deadlock remote builds.
	isCLIMutating := (task.ExecutorType == "" || task.ExecutorType == protocol.ExecutorCLI) &&
		!task.UseWorktree &&
		!isReadOnlyTask(task.ExecutorType, rawPrompt)
	if isCLIMutating {
		release, lockErr := r.acquireWorkDirLock(ctx, workDir, task.Title, cb)
		if lockErr != nil {
			cb.OnLog("stderr", "任务在排队等待工作区期间被取消。\n")
			return protocol.StatusCancelled, 130, "任务已被主控取消"
		}
		defer release()
	}

	beforeGit, inGitRepo := gitStatusSnapshot(workDir)
	sc := NewScreenshotController(task.ExecutorType, task.ScreenshotRule)
	explicitShot := protocol.PromptRequestsScreenshot(rawPrompt)
	if explicitShot {
		sc.SetExplicitScreenshot(true)
		cb.OnLog("system", "[Visor] 检测到显式截图要求，任务完成后将按需采集 1 张结果截图。\n")
	}

	var (
		logTailMu     sync.Mutex
		logTail       strings.Builder
		stepLogs      []string
		artifactPaths []string
		artPathSeen   = map[string]bool{}
		errLines      []string
	)
	recordArtPath := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || artPathSeen[p] {
			return
		}
		artPathSeen[p] = true
		if len(artifactPaths) < 40 {
			artifactPaths = append(artifactPaths, p)
		}
	}
	execCB := cb
	origOnLog := cb.OnLog
	origOnArt := cb.OnArtifact
	origOnArtMeta := cb.OnArtifactMeta
	execCB.OnArtifact = func(name, mimeType, dataB64 string) {
		recordArtPath(name)
		if origOnArt != nil {
			origOnArt(name, mimeType, dataB64)
		}
	}
	execCB.OnArtifactMeta = func(art protocol.RunArtifactPayload) {
		if art.RelPath != "" {
			recordArtPath(art.RelPath)
		} else {
			recordArtPath(art.Name)
		}
		if origOnArtMeta != nil {
			origOnArtMeta(art)
		}
	}
	execCB.OnLog = func(stream, chunk string) {
		if origOnLog != nil {
			origOnLog(stream, chunk)
		}
		logTailMu.Lock()
		if logTail.Len() > 16384 {
			s := logTail.String()
			logTail.Reset()
			logTail.WriteString(s[len(s)-8192:])
		}
		logTail.WriteString(chunk)
		for _, ln := range strings.Split(strings.ReplaceAll(chunk, "\r\n", "\n"), "\n") {
			t := strings.TrimSpace(ln)
			if t == "" || strings.HasPrefix(t, "[MemoryPackJSON]") || strings.HasPrefix(t, protocol.StoryLogTag) {
				continue
			}
			if strings.HasPrefix(t, "Step ") || strings.HasPrefix(t, "第 ") ||
				strings.HasPrefix(t, "[Desktop]") || strings.HasPrefix(t, "[Vision]") ||
				strings.HasPrefix(t, "[ComputerUse]") || strings.HasPrefix(t, "[Visor]") ||
				strings.HasPrefix(t, "[Worktree]") || strings.HasPrefix(t, "[安全审批]") {
				if len(stepLogs) == 0 || stepLogs[len(stepLogs)-1] != t {
					stepLogs = append(stepLogs, truncate(t, 220))
					if len(stepLogs) > 60 {
						stepLogs = stepLogs[len(stepLogs)-60:]
					}
				}
			}
			if stream == "stderr" && len(errLines) < 6 {
				errLines = append(errLines, truncate(t, 240))
			}
		}
		logTailMu.Unlock()
	}

	if strings.EqualFold(strings.TrimSpace(task.AgentTool), protocol.ToolGeminiCodex) && task.ExecutorType != protocol.ExecutorShell && task.ExecutorType != protocol.ExecutorComputerUse {
		status, exitCode, summary = r.runGeminiDelegatesCodex(ctx, workDir, task, attachmentDir, execCB)
	} else {
		switch task.ExecutorType {
		case protocol.ExecutorDesktop:
			status, exitCode, summary = r.runDesktopClient(ctx, workDir, task, localAtts, sc, execCB)
		case protocol.ExecutorComputerUse:
			status, exitCode, summary = r.runComputerUse(ctx, task, localAtts, sc, execCB)
		case protocol.ExecutorShell:
			status, exitCode, summary = r.runShellCommand(ctx, workDir, task.Prompt, execCB)
		default:
			status, exitCode, summary = r.runCLIAgent(ctx, workDir, task, attachmentDir, agyMemory, agyUser, localAtts, execCB)
		}
	}

	// CLI / Shell tiered policy: zero progress screenshots; optionally emit 1 lightweight terminal snapshot
	// (or screen capture only when explicitly enabled by policy override or prompt request) on completion or error.
	if sc.ExecutorType() == protocol.ExecutorCLI || sc.ExecutorType() == protocol.ExecutorShell {
		failed := status == protocol.StatusFailed || status == protocol.StatusBlocked || exitCode != 0
		stage := "final"
		if failed {
			stage = "error"
		}
		if sc.ExplicitScreenshot() && sc.CanCaptureFinal() {
			if b64, _, _, sErr := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth()); sErr == nil {
				now := time.Now()
				emitArtifact(execCB, sc.BuildImageArtifact(fmt.Sprintf("%s_%s_snapshot.jpg", sc.ExecutorType(), stage), b64, stage, 0, now))
				sc.RecordCapture(-1, now)
			}
		} else if sc.ShouldEmitTerminalSnapshot(failed) {
			logTailMu.Lock()
			tailText := logTail.String()
			logTailMu.Unlock()
			now := time.Now()
			snap := sc.BuildTerminalSnapshotArtifact(stage, task.Title, workDir, status, exitCode, summary, tailText, now)
			emitArtifact(execCB, snap)
			sc.RecordCapture(-1, now)
			cb.OnLog("system", fmt.Sprintf("[Visor] 按 %s 截图策略已生成轻量终端快照 (%s)\n", sc.ExecutorType(), snap.Name))
		} else if sc.Rule().Enabled && !sc.Rule().TerminalTextSnapshot && ((failed && sc.CanCaptureError()) || (!failed && sc.CanCaptureFinal())) {
			if b64, _, _, sErr := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth()); sErr == nil {
				now := time.Now()
				emitArtifact(execCB, sc.BuildImageArtifact(fmt.Sprintf("%s_%s_snapshot.jpg", sc.ExecutorType(), stage), b64, stage, 0, now))
				sc.RecordCapture(-1, now)
			}
		}
	}

	for _, cf := range collectGitChangedFiles(workDir) {
		recordArtPath(cf.Path)
	}
	if cb.OnResultMeta != nil {
		logTailMu.Lock()
		stepsCopy := append([]string(nil), stepLogs...)
		errMsg := ""
		if status == protocol.StatusFailed || status == protocol.StatusBlocked || exitCode != 0 {
			if len(errLines) > 0 {
				errMsg = strings.Join(errLines, "\n")
			} else {
				errMsg = strings.TrimSpace(summary)
			}
		}
		logTailMu.Unlock()
		cb.OnResultMeta(strings.TrimSpace(summary), stepsCopy, append([]string(nil), artifactPaths...), errMsg)
	}

	wtChanged := ""
	if diffStatFn != nil {
		wtChanged = diffStatFn()
		if wtChanged != "" {
			cb.OnLog("system", "\n[Worktree 变更文件]\n"+wtChanged+"\n")
		} else if createdWorktreeDir != "" {
			r.CleanupWorktree(baseDir, createdWorktreeDir)
			cb.OnLog("system", "[Worktree] 本次执行无文件改动，已自动清理临时 Worktree。\n")
		}
	}

	// Smart auto-complete: avoid forcing manual "验收通过" on clean, non-mutating tasks.
	if status == protocol.StatusPendingReview && exitCode == 0 && !hadApproval {
		switch task.ExecutorType {
		case protocol.ExecutorDesktop, protocol.ExecutorComputerUse:
			// Desktop GUI / mutating Vision actions stay pending_review for visual verification.
			// (Observe-only Vision tasks already return StatusDone directly.)
		default:
			if task.UseWorktree {
				if wtChanged == "" {
					status = protocol.StatusDone
				}
			} else if inGitRepo {
				afterGit, ok := gitStatusSnapshot(workDir)
				if ok && afterGit == beforeGit {
					status = protocol.StatusDone
				} else if ok && afterGit != beforeGit {
					diffCount := countChangedLines(beforeGit, afterGit)
					if diffCount > 0 {
						summary = strings.TrimSpace(summary) + fmt.Sprintf("\n（检测到 %d 处工作区变更，请验收）", diffCount)
					}
				}
			} else if isReadOnlyTask(task.ExecutorType, rawPrompt) {
				status = protocol.StatusDone
			}
		}
	}
	return status, exitCode, summary
}

func (r *Runner) runCLIAgent(ctx context.Context, workDir string, task protocol.TaskDispatchPayload, attachmentDir, agyMemory, agyUser string, attachments []MaterializedAttachment, cb Callbacks) (string, int, string) {
	reqTool := strings.ToLower(strings.TrimSpace(task.AgentTool))
	isAuto := reqTool == "" || reqTool == protocol.ToolAuto

	var candidates []string
	if isAuto {
		for _, cand := range []struct{ tool, bin string }{
			{protocol.ToolAntigravity, "agy"},
			{protocol.ToolCodex, "codex"},
			{protocol.ToolClaude, "claude"},
			{protocol.ToolMuse, "muse"},
			{protocol.ToolOMP, "omp"},
		} {
			if _, ok := macos.FindCLIPath(cand.bin); ok {
				candidates = append(candidates, cand.tool)
			}
		}
		if len(candidates) == 0 {
			return r.runShellCommand(ctx, workDir, task.Prompt, cb)
		}
	} else {
		candidates = []string{reqTool}
	}

	var lastStatus string
	var lastCode int
	var lastSummary string
	triedCount := 0
	for idx, tool := range candidates {
		triedCount++
		status, code, summary := r.runSingleCLITool(ctx, workDir, tool, task, attachmentDir, agyMemory, agyUser, attachments, cb)
		lastStatus, lastCode, lastSummary = status, code, summary
		if code == 0 || status == protocol.StatusCancelled {
			return status, code, summary
		}
		if isAuto && idx+1 < len(candidates) && isToolUnavailableError(summary) {
			nextTool := candidates[idx+1]
			cb.OnLog("system", fmt.Sprintf("[Visor] %s 当前不可用，自动切换至 %s 重试...\n", tool, nextTool))
			continue
		}
		break
	}
	if isAuto && triedCount > 1 && lastCode != 0 && lastStatus != protocol.StatusCancelled {
		lastStatus = protocol.StatusBlocked
		lastSummary = fmt.Sprintf("已自动切换 %d 个 Agent 重试仍失败：%s", triedCount, strings.TrimSpace(lastSummary))
	}
	return lastStatus, lastCode, lastSummary
}

func (r *Runner) runSingleCLITool(ctx context.Context, workDir, tool string, task protocol.TaskDispatchPayload, attachmentDir, agyMemory, agyUser string, attachments []MaterializedAttachment, cb Callbacks) (string, int, string) {
	var cmd *exec.Cmd
	switch tool {
	case protocol.ToolAntigravity, "agy":
		binPath, ok := macos.FindCLIPath("agy")
		if !ok {
			cb.OnLog("stderr", "本机未找到 Antigravity CLI (agy)，尝试回退执行。\n")
			return r.runShellCommand(ctx, workDir, task.Prompt, cb)
		}
		cb.OnLog("system", fmt.Sprintf("[Visor] 在目录 %s 调用 Antigravity CLI (agy)...\n", workDir))
		return r.runAgy(ctx, binPath, workDir, task, attachmentDir, agyMemory, agyUser, cb)

	case protocol.ToolClaude, "claude-code":
		binPath, ok := macos.FindCLIPath("claude")
		if !ok {
			cb.OnLog("stderr", "本机未找到 Claude Code CLI (claude)，尝试回退执行。\n")
			return r.runShellCommand(ctx, workDir, task.Prompt, cb)
		}
		cb.OnLog("system", fmt.Sprintf("[Visor] 在目录 %s 调用 Claude Code CLI...\n", workDir))
		claudeArgs := []string{"--dangerously-skip-permissions"}
		if cid := strings.TrimSpace(task.ConversationID); cid != "" && !strings.HasPrefix(cid, "cli_") && !strings.HasPrefix(cid, "codex_") && !strings.HasPrefix(cid, "muse_") {
			rawCID := strings.TrimPrefix(cid, "claude_")
			if rawCID != "" {
				shortID := rawCID
				if len(shortID) > 8 {
					shortID = shortID[:8]
				}
				cb.OnLog("system", fmt.Sprintf("[Visor] 继续 Claude Code 会话 (%s)...\n", shortID))
				claudeArgs = append(claudeArgs, "--resume", rawCID)
			}
		}
		claudeArgs = append(claudeArgs, "-p", task.Prompt)
		cmd = exec.Command(binPath, claudeArgs...)

	case protocol.ToolGeminiCodex:
		return r.runGeminiDelegatesCodex(ctx, workDir, task, attachmentDir, cb)

	case protocol.ToolCodex:
		memory, user := splitAgyMemory(task.Prompt)
		st, code, sum, boundCodexID := r.runCodex(ctx, workDir, task, attachmentDir, memory, user, cb)
		files := collectGitChangedFiles(workDir)
		emitRunStory(cb, protocol.RunStorySummary{
			Mode:          protocol.ToolCodex,
			Conclusion:    truncate(strings.TrimPrefix(strings.TrimSpace(sum), "执行完成："), 420),
			ChangedFiles:  files,
			NativeApp:     "Codex",
			NativeSession: boundCodexID,
			WorkingDir:    workDir,
			NativeVisible: false,
		})
		return st, code, sum

	case protocol.ToolOMP:
		return r.runOMP(ctx, workDir, task, agyMemory, agyUser, attachments, cb)
	case protocol.ToolMuse, "muse-code":
		binPath, ok := macos.FindCLIPath("muse")
		if !ok {
			cb.OnLog("stderr", "本机未找到 Muse Code CLI (muse)，请先运行安装器或切换其他 Agent。\n")
			return protocol.StatusFailed, 1, "本机未找到 Muse Code CLI (muse)"
		}
		cb.OnLog("system", fmt.Sprintf("[Visor] 在目录 %s 调用 Muse Code CLI (muse)...\n", workDir))
		museArgs, rawCID := buildMuseExecArgs(task)
		if rawCID != "" {
			shortID := rawCID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			cb.OnLog("system", fmt.Sprintf("[Visor] 继续 Muse Code 会话 (%s)...\n", shortID))
		}
		cmd = exec.Command(binPath, museArgs...)
		cmd.Dir = workDir
		cmd.Env = augmentedEnv()
		st, code, sum, boundMuseID := r.streamMuseProcess(ctx, cmd, task.ProjectID, cb)
		files := collectGitChangedFiles(workDir)
		emitRunStory(cb, protocol.RunStorySummary{
			Mode:          protocol.ToolMuse,
			Conclusion:    truncate(strings.TrimPrefix(strings.TrimSpace(sum), "执行完成："), 420),
			ChangedFiles:  files,
			NativeApp:     "Muse",
			NativeSession: boundMuseID,
			WorkingDir:    workDir,
			NativeVisible: false,
		})
		return st, code, sum

	default:
		return r.runShellCommand(ctx, workDir, task.Prompt, cb)
	}

	cmd.Dir = workDir
	cmd.Env = augmentedEnv()
	return r.streamProcess(ctx, cmd, cb)
}

func explicitProjectID(id string) string {
	id = strings.TrimSpace(id)
	if strings.EqualFold(id, "default-cli-project") {
		return ""
	}
	return id
}

// runDesktopClient drives macOS desktop apps (Antigravity.app / Codex.app / Claude.app) via GUI automation.
// For Antigravity.app, it switches directly into the target project (Cmd+Shift+K) or resumes a native Desktop
// conversation (Cmd+K), verifies the landing project in conversation_summaries.db, streams real-time progress
// from transcript.jsonl back to mobile, and returns the real final assistant response on completion.
func (r *Runner) runDesktopClient(ctx context.Context, workDir string, task protocol.TaskDispatchPayload, localAtts []MaterializedAttachment, sc *ScreenshotController, cb Callbacks) (string, int, string) {
	if sc == nil {
		sc = NewScreenshotController(protocol.ExecutorDesktop, task.ScreenshotRule)
	}
	captureScreen := func(name, stage string, step int) (int, int, error) {
		now := time.Now()
		b64, w, h, err := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth())
		if err != nil {
			return 0, 0, err
		}
		emitArtifact(cb, sc.BuildImageArtifact(name, b64, stage, step, now))
		sc.RecordCapture(step, now)
		return w, h, nil
	}
	appName := strings.TrimSpace(task.TargetApp)
	if appName == "" {
		switch strings.ToLower(task.AgentTool) {
		case protocol.ToolAntigravity, "agy":
			appName = "Antigravity"
		case protocol.ToolCodex:
			appName = "Codex"
		case protocol.ToolClaude:
			appName = "Claude"
		case protocol.ToolMuse, "muse-code":
			appName = "Muse"
		default:
			appName = "Antigravity"
		}
	}

	isAntigravity := strings.EqualFold(appName, "antigravity") || strings.EqualFold(appName, "antigravity.app")
	if isAntigravity {
		appName = "Antigravity"
	}
	var (
		targetProj       protocol.LocalProject
		hasTargetProj    bool
		targetConvTitle  string
		resumedConvID    string
		initialStep      int = -1
		initialReply     string
		initialStepCount int
		initialUpdatedAt int64
	)
	projectID := explicitProjectID(task.ProjectID)
	requireProject := projectID != "" || strings.TrimSpace(task.WorkingDir) != ""
	if isAntigravity {
		if requireProject {
			targetProj, hasTargetProj = macos.ResolveAntigravityProject(projectID, workDir)
			if !hasTargetProj || !validAntigravityProjectID(targetProj.ID) {
				return protocol.StatusFailed, 1, "目标项目未在 Antigravity 注册，已中止提交，请注册该目录或改用 CLI"
			}
			if strings.TrimSpace(workDir) != "" && !pathsEqualClean(targetProj.Path, workDir) {
				matched := false
				for _, path := range targetProj.Paths {
					if pathsEqualClean(path, workDir) {
						matched = true
						break
					}
				}
				if !matched {
					return protocol.StatusFailed, 1, "目标工作目录与 Antigravity 注册的项目目录不一致，已中止提交，请改用 CLI"
				}
			}
		}
		if cid := strings.TrimSpace(task.ConversationID); cid != "" && !strings.HasPrefix(cid, "cli_") {
			if existing, ok := macos.GetDesktopAntigravityConv(cid); ok && strings.TrimSpace(existing.Source) == "" {
				if requireProject && existing.ProjectID != targetProj.ID {
					return protocol.StatusFailed, 1, "目标会话与指定的 Antigravity 项目归属冲突，已中止提交"
				}
				if strings.TrimSpace(existing.Title) != "" {
					resumedConvID = existing.ConversationID
					targetConvTitle = existing.Title
					initialStepCount = existing.StepCount
					initialUpdatedAt = existing.UpdatedAtUnix
					if !hasTargetProj && validAntigravityProjectID(existing.ProjectID) {
						targetProj, hasTargetProj = macos.ResolveAntigravityProject(existing.ProjectID, "")
					}
					_, initialReply, initialStep = macos.ReadDesktopTranscriptDelta(resumedConvID, -1)
				}
			}
		}
	}

	switch {
	case isAntigravity && targetConvTitle != "":
		shortID := resumedConvID
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		cb.OnLog("system", fmt.Sprintf("[Desktop] 准备续接 Antigravity 桌面端会话「%s」(%s)...\n", truncate(targetConvTitle, 40), shortID))
	case isAntigravity && hasTargetProj:
		cb.OnLog("system", fmt.Sprintf("[Desktop] 准备在 Antigravity 桌面端切换到项目「%s」并新建会话...\n", targetProj.Name))
	default:
		cb.OnLog("system", fmt.Sprintf("[Desktop] 准备操控桌面客户端：%s.app\n", appName))
	}

	if !macos.HasDesktopApp(appName) {
		cb.OnLog("stderr", fmt.Sprintf("未在 /Applications 中找到 %s.app，将尝试使用 open -a 启动...\n", appName))
	}

	var imagePaths []string
	for _, a := range localAtts {
		if a.Path != "" {
			imagePaths = append(imagePaths, a.Path)
		}
	}

	var beforeSnap map[string]int64
	// Serialize the brief GUI focus + palette + paste phase so concurrent phone tasks never collide on clipboard/window.
	r.desktopMu.Lock()
	if isAntigravity {
		beforeSnap = macos.SnapshotDesktopAntigravityConvs()
	}
	submitAt := time.Now().Unix()

	err := macos.ActivateAndSendDesktopPromptWithProject(appName, targetProj.Name, targetConvTitle, task.Prompt, imagePaths)
	if err != nil {
		if sc.CanCaptureError() {
			_, _, _ = captureScreen(fmt.Sprintf("%s_error.jpg", strings.ToLower(appName)), "error", 0)
		}
		r.desktopMu.Unlock()
		cb.OnLog("stderr", err.Error()+"\n")
		return protocol.StatusFailed, 1, fmt.Sprintf("操控桌面客户端 %s 失败: %v", appName, err)
	}
	if len(imagePaths) > 0 {
		cb.OnLog("stdout", fmt.Sprintf("已切入 %s，粘贴 %d 张图片附件并提交指令。\n", appName, len(imagePaths)))
	} else if hasTargetProj {
		cb.OnLog("stdout", fmt.Sprintf("已切入 Antigravity 项目「%s」并提交指令。\n", targetProj.Name))
	} else {
		cb.OnLog("stdout", fmt.Sprintf("已激活 %s 并自动输入/提交指令。\n", appName))
	}

	// Capture immediate post-submit screenshot only when policy explicitly enables submitted capture
	if sc.CanCaptureSubmitted(time.Now()) {
		select {
		case <-time.After(1600 * time.Millisecond):
		case <-ctx.Done():
			r.desktopMu.Unlock()
			return protocol.StatusCancelled, 130, "任务已取消"
		}
		if w, h, sErr := captureScreen(fmt.Sprintf("%s_submitted.jpg", strings.ToLower(appName)), "submitted", 0); sErr == nil {
			cb.OnLog("stdout", fmt.Sprintf("已回传提交后桌面截图 (%dx%d，策略=%s)。\n", w, h, sc.Rule().Mode))
		} else {
			cb.OnLog("stderr", "截图失败: "+sErr.Error()+"\n")
		}
	}
	r.desktopMu.Unlock()

	// Non-Antigravity desktop apps: only capture progress screenshot when policy enables final capture
	if !isAntigravity {
		select {
		case <-time.After(6 * time.Second):
		case <-ctx.Done():
			return protocol.StatusCancelled, 130, "任务已取消"
		}
		if sc.CanCaptureFinal() {
			if _, _, sErr := captureScreen(fmt.Sprintf("%s_progress.jpg", strings.ToLower(appName)), "final", 1); sErr == nil {
				cb.OnLog("stdout", "已按需回传执行进展截图。\n")
				return protocol.StatusPendingReview, 0, fmt.Sprintf("已通过桌面端 %s 提交指令并回传截图，请验收", appName)
			}
		}
		return protocol.StatusPendingReview, 0, fmt.Sprintf("已通过桌面端 %s 提交指令，可在对应客户端查看详情", appName)
	}

	// For Antigravity Desktop: locate the real Desktop conversation ID, verify project placement,
	// stream live steps from transcript.jsonl, and wait until the turn truly finishes.
	trackedConvID := resumedConvID
	boundProjID := strings.TrimSpace(targetProj.ID)
	if trackedConvID != "" && cb.OnSessionBound != nil {
		cb.OnSessionBound(boundProjID, trackedConvID, protocol.ToolAntigravity)
	}
	if trackedConvID == "" {
		detectDeadline := time.Now().Add(18 * time.Second)
		for time.Now().Before(detectDeadline) {
			if conv, ok := macos.FindNewOrUpdatedDesktopAntigravityConv(targetProj.ID, submitAt, beforeSnap); ok {
				trackedConvID = conv.ConversationID
				if strings.TrimSpace(conv.ProjectID) != "" {
					boundProjID = strings.TrimSpace(conv.ProjectID)
				}
				if cb.OnSessionBound != nil {
					cb.OnSessionBound(boundProjID, trackedConvID, protocol.ToolAntigravity)
				}
				shortID := trackedConvID
				if len(shortID) > 8 {
					shortID = shortID[:8]
				}
				projLabel := conv.ProjectName
				if projLabel == "" {
					projLabel = targetProj.Name
				}
				if projLabel != "" {
					cb.OnLog("system", fmt.Sprintf("[Desktop] 已确认 Antigravity 桌面会话 (%s) 运行于项目「%s」，正在实时同步步骤...\n", shortID, projLabel))
				} else {
					cb.OnLog("system", fmt.Sprintf("[Desktop] 已连接 Antigravity 桌面会话 (%s)，正在实时同步步骤...\n", shortID))
				}
				break
			}
			select {
			case <-time.After(1200 * time.Millisecond):
			case <-ctx.Done():
				return protocol.StatusCancelled, 130, "任务已取消"
			}
		}
	}

	if trackedConvID == "" {
		cb.OnLog("stdout", "已提交到 Antigravity 桌面端（暂未监听到新会话索引，可在桌面端直接查看）。\n")
		if hasTargetProj {
			return protocol.StatusPendingReview, 0, fmt.Sprintf("已通过桌面端 Antigravity（项目：%s）提交指令", targetProj.Name)
		}
		return protocol.StatusPendingReview, 0, "已通过桌面端 Antigravity 提交指令"
	}

	// Tail live transcript steps until Antigravity Desktop finishes the turn
	lastStep := initialStep
	latestReply := ""
	sawActivity := false
	timedOutNoActivity := false
	idleStreak := 0
	var observedSteps []string
	noActivitySince := time.Now()
	maxDeadline := time.Now().Add(defaultAgyPrintTimeout)

	for time.Now().Before(maxDeadline) {
		steps, reply, maxStep := macos.ReadDesktopTranscriptDelta(trackedConvID, lastStep)
		stepProgressed := false
		if len(steps) > 0 {
			sawActivity = true
			stepProgressed = true
			idleStreak = 0
			for _, line := range steps {
				cb.OnLog("stdout", line+"\n")
				observedSteps = append(observedSteps, line)
				if len(observedSteps) > 20 {
					observedSteps = observedSteps[len(observedSteps)-20:]
				}
			}
		}
		if maxStep > lastStep {
			lastStep = maxStep
			sawActivity = true
			stepProgressed = true
		}
		if reply != "" && reply != initialReply {
			latestReply = reply
			sawActivity = true
		}

		// Capture key-step desktop screenshots during execution according to tiered desktop policy
		if stepProgressed && sc.CanCaptureStep(lastStep, false, time.Now()) {
			stepNo := lastStep
			if stepNo <= 0 {
				stepNo = sc.CapturedCount() + 1
			}
			if _, _, sErr := captureScreen(fmt.Sprintf("antigravity_step_%d.jpg", stepNo), "step", stepNo); sErr == nil {
				cb.OnLog("system", fmt.Sprintf("[Desktop] 已采集关键步骤截图 (Step %d)\n", stepNo))
			}
		}

		conv, ok := macos.GetDesktopAntigravityConv(trackedConvID)
		if ok && !sawActivity {
			if conv.StepCount > initialStepCount || (conv.UpdatedAtUnix > initialUpdatedAt && conv.UpdatedAtUnix >= submitAt) {
				sawActivity = true
			}
		}
		if ok && conv.Running {
			sawActivity = true
			idleStreak = 0
		} else if ok && sawActivity {
			idleStreak++
			if idleStreak >= 2 {
				break
			}
		} else if !sawActivity && time.Since(noActivitySince) >= 45*time.Second {
			timedOutNoActivity = true
			cb.OnLog("stdout", "桌面端暂未产生新步骤，已回传当前画面，可在电脑端或远程控机查看。\n")
			break
		}

		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return protocol.StatusCancelled, 130, "任务已取消"
		}
	}

	// Settled re-read: transcript.jsonl may flush the final assistant message right after Running flips false.
	if strings.TrimSpace(latestReply) == "" && !timedOutNoActivity {
		select {
		case <-time.After(1200 * time.Millisecond):
		case <-ctx.Done():
			return protocol.StatusCancelled, 130, "任务已取消"
		}
		if _, reply, maxStep := macos.ReadDesktopTranscriptDelta(trackedConvID, lastStep); reply != "" && reply != initialReply {
			latestReply = reply
			if maxStep > lastStep {
				lastStep = maxStep
			}
		} else if fallbackReply := strings.TrimSpace(macos.ReadDesktopLatestReply(trackedConvID)); fallbackReply != "" && fallbackReply != strings.TrimSpace(initialReply) && fallbackReply != strings.TrimSpace(task.Prompt) {
			latestReply = fallbackReply
		}
	}

	// Capture final state screenshot only when explicitly requested or policy enables final capture
	if sc.CanCaptureFinal() {
		if _, _, sErr := captureScreen("antigravity_completed.jpg", "final", lastStep); sErr == nil {
			cb.OnLog("system", "[Desktop] 已按需采集完成态截图\n")
		}
	}

	changedFiles := collectGitChangedFiles(workDir)
	if clean := strings.TrimSpace(latestReply); clean != "" {
		cb.OnLog("stdout", "\n[Antigravity 桌面端回复]\n"+clean+"\n")
		emitRunStory(cb, protocol.RunStorySummary{
			Mode:          protocol.ToolAntigravity,
			Conclusion:    truncate(clean, 480),
			ChangedFiles:  changedFiles,
			NativeApp:     "Antigravity",
			NativeSession: trackedConvID,
			WorkingDir:    workDir,
			NativeVisible: true,
		})
		return protocol.StatusPendingReview, 0, truncate(clean, 1200)
	}
	fallbackSummary := buildDesktopFallbackSummary(targetProj.Name, hasTargetProj, timedOutNoActivity, observedSteps, changedFiles)
	emitRunStory(cb, protocol.RunStorySummary{
		Mode:          protocol.ToolAntigravity,
		Conclusion:    truncate(fallbackSummary, 480),
		ChangedFiles:  changedFiles,
		NativeApp:     "Antigravity",
		NativeSession: trackedConvID,
		WorkingDir:    workDir,
		NativeVisible: true,
	})
	return protocol.StatusPendingReview, 0, fallbackSummary
}

func buildDesktopFallbackSummary(projectName string, hasProject bool, timedOutNoActivity bool, observedSteps []string, changedFiles []protocol.RunStoryFileChange) string {
	projTag := ""
	if hasProject && strings.TrimSpace(projectName) != "" {
		projTag = fmt.Sprintf("（项目：%s）", strings.TrimSpace(projectName))
	}
	if timedOutNoActivity {
		return fmt.Sprintf("已将指令转交 Antigravity 桌面端%s，暂未捕获到新回复，请查看对应桌面会话", projTag)
	}
	var parts []string
	if len(changedFiles) > 0 {
		names := make([]string, 0, min(3, len(changedFiles)))
		for i := 0; i < len(changedFiles) && i < 3; i++ {
			names = append(names, filepath.Base(changedFiles[i].Path))
		}
		more := ""
		if len(changedFiles) > 3 {
			more = fmt.Sprintf(" 等 %d 个文件", len(changedFiles))
		}
		parts = append(parts, fmt.Sprintf("修改了 %s%s", strings.Join(names, "、"), more))
	}
	if len(observedSteps) > 0 {
		last := strings.TrimSpace(observedSteps[len(observedSteps)-1])
		if last != "" {
			parts = append(parts, fmt.Sprintf("共推进 %d 步，最后步骤：%s", len(observedSteps), truncate(last, 120)))
		}
	}
	if len(parts) > 0 {
		return fmt.Sprintf("已在 Antigravity 桌面端%s完成本轮执行：%s", projTag, strings.Join(parts, "；"))
	}
	return fmt.Sprintf("已在 Antigravity 桌面端%s完成本轮执行", projTag)
}

func (r *Runner) runShellCommand(ctx context.Context, workDir, command string, cb Callbacks) (string, int, string) {
	shell := "/bin/zsh"
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}
	cb.OnLog("system", fmt.Sprintf("[Visor] $ %s (cwd=%s)\n", command, workDir))
	cmd := exec.Command(shell, "-lc", command)
	cmd.Dir = workDir
	cmd.Env = augmentedEnv()
	return r.streamProcess(ctx, cmd, cb)
}

func (r *Runner) runComputerUse(ctx context.Context, task protocol.TaskDispatchPayload, localAtts []MaterializedAttachment, sc *ScreenshotController, cb Callbacks) (string, int, string) {
	if sc == nil {
		sc = NewScreenshotController(protocol.ExecutorComputerUse, task.ScreenshotRule)
	}
	actions := task.ComputerUseActions
	if len(actions) == 0 && strings.HasPrefix(strings.TrimSpace(task.Prompt), "[") {
		_ = json.Unmarshal([]byte(task.Prompt), &actions)
	}

	// Deterministic action list mode
	if len(actions) > 0 {
		cb.OnLog("system", fmt.Sprintf("[ComputerUse] 开始执行 %d 步 GUI 动作（截图策略=%s，清晰度=%d/%dpx）...\n", len(actions), sc.Rule().Mode, sc.Quality(), sc.MaxWidth()))
		for i, act := range actions {
			select {
			case <-ctx.Done():
				return protocol.StatusCancelled, 130, "任务已取消"
			default:
			}
			stepNo := i + 1
			cb.OnLog("stdout", fmt.Sprintf("  Step %d/%d: %s\n", stepNo, len(actions), act.Action))
			if strings.EqualFold(act.Action, "screenshot") {
				b64, _, _, err := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth())
				if err != nil {
					cb.OnLog("stderr", err.Error()+"\n")
					return protocol.StatusFailed, 1, "截屏失败: " + err.Error()
				}
				now := time.Now()
				emitArtifact(cb, sc.BuildImageArtifact(fmt.Sprintf("step_%d.jpg", stepNo), b64, "step", stepNo, now))
				sc.RecordCapture(stepNo, now)
				continue
			}
			if err := macos.ExecuteGUIAction(act); err != nil {
				if sc.CanCaptureError() {
					if b64, _, _, sErr := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth()); sErr == nil {
						now := time.Now()
						emitArtifact(cb, sc.BuildImageArtifact(fmt.Sprintf("error_step_%d.jpg", stepNo), b64, "error", stepNo, now))
						sc.RecordCapture(stepNo, now)
					}
				}
				cb.OnLog("stderr", err.Error()+"\n")
				return protocol.StatusFailed, 1, fmt.Sprintf("第 %d 步 (%s) 失败: %v", stepNo, act.Action, err)
			}
			if sc.CanCaptureStep(stepNo, false, time.Now()) {
				if b64, _, _, sErr := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth()); sErr == nil {
					now := time.Now()
					emitArtifact(cb, sc.BuildImageArtifact(fmt.Sprintf("step_%d_%s.jpg", stepNo, strings.ToLower(act.Action)), b64, "step", stepNo, now))
					sc.RecordCapture(stepNo, now)
				}
			}
		}
		if sc.CanCaptureFinal() {
			if b64, _, _, err := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth()); err == nil {
				now := time.Now()
				emitArtifact(cb, sc.BuildImageArtifact("final_result.jpg", b64, "final", len(actions), now))
				sc.RecordCapture(len(actions), now)
			}
		}
		return protocol.StatusPendingReview, 0, fmt.Sprintf("已完成 %d 步 Computer Use GUI 操作并回传验收截图", len(actions))
	}

	// Autonomous Vision Computer Use loop when multimodal API key is configured
	if task.Vision != nil && strings.TrimSpace(task.Vision.APIKey) != "" {
		return r.runAutonomousVisionLoop(ctx, task, localAtts, cb)
	}

	// Graceful fallback if no Vision API key is set yet: if a target app is known, drive it directly; otherwise capture baseline screenshot
	if task.TargetApp != "" {
		cb.OnLog("system", "[ComputerUse] 未配置视觉模型 Key，自动切换为桌面客户端操作模式...\n")
		return r.runDesktopClient(ctx, task.WorkingDir, task, localAtts, NewScreenshotController(protocol.ExecutorDesktop, task.ScreenshotRule), cb)
	}
	cb.OnLog("system", "[ComputerUse] 未配置视觉模型 Key，正在截取当前桌面快照供主控查看（可在「我的 → 主控 AI 配置」填入视觉模型 Key 开启全自主看屏操控）。\n")
	b64, w, h, err := macos.CaptureScreenJPEG(sc.Quality(), sc.MaxWidth())
	if err != nil {
		cb.OnLog("stderr", err.Error()+"\n")
		return protocol.StatusFailed, 1, "截屏失败: " + err.Error()
	}
	now := time.Now()
	emitArtifact(cb, sc.BuildImageArtifact("desktop_snapshot.jpg", b64, "final", 0, now))
	sc.RecordCapture(0, now)
	return protocol.StatusPendingReview, 0, fmt.Sprintf("已截取桌面画面 (%dx%d)，可配置视觉模型开启全自动 Computer Use 或在「远程控机」手动接管", w, h)
}

// RunRemoteTerm executes an interactive-style command for the UU-Remote terminal view.
func (r *Runner) RunRemoteTerm(ctx context.Context, req protocol.RemoteTermExecPayload, onChunk func(chunk string)) (int, error) {
	workDir, err := r.ResolveSandboxDir(req.WorkingDir)
	if err != nil {
		onChunk("Error: " + err.Error() + "\n")
		return 1, err
	}
	shell := "/bin/zsh"
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}
	cmd := exec.Command(shell, "-lc", req.Command)
	cmd.Dir = workDir
	cmd.Env = augmentedEnv()

	_, exitCode, _ := r.streamProcess(ctx, cmd, Callbacks{
		OnLog: func(_, chunk string) {
			onChunk(chunk)
		},
		OnArtifact: func(_, _, _ string) {},
	})
	return exitCode, nil
}

func (r *Runner) streamProcess(ctx context.Context, cmd *exec.Cmd, cb Callbacks) (string, int, string) {
	configureProcessGroup(cmd)

	stdoutPipe, stderrPipe, err := startProcessWithPipes(cmd)
	if err != nil {
		cb.OnLog("stderr", err.Error()+"\n")
		return protocol.StatusFailed, 1, "启动执行进程失败: " + err.Error()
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
					triggerAbort("idle_timeout", fmt.Sprintf("[超时保护] 执行进程超过 %v 无任何新输出，已自动中止以防卡死。", idleLimit.Round(time.Second)))
					return
				}
			}
		}
	}()

	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		stdoutLines []string
		stderrLines []string
		anyLines    []string
		softErrLine string
	)
	isNoiseLine := func(s string) bool {
		t := strings.TrimSpace(s)
		if t == "" {
			return true
		}
		lower := strings.ToLower(t)
		if lower == "tokens used" || lower == "codex" || lower == "user" || lower == "exec" ||
			lower == "--------" || lower == "---" ||
			strings.HasPrefix(lower, "hook:") ||
			strings.HasPrefix(lower, "warning:") ||
			strings.HasPrefix(lower, "reading additional input from stdin") ||
			strings.HasPrefix(lower, "openai codex v") ||
			strings.HasPrefix(lower, "workdir:") ||
			strings.HasPrefix(lower, "model:") ||
			strings.HasPrefix(lower, "provider:") ||
			strings.HasPrefix(lower, "approval:") ||
			strings.HasPrefix(lower, "sandbox:") ||
			strings.HasPrefix(lower, "reasoning effort:") ||
			strings.HasPrefix(lower, "reasoning summaries:") ||
			strings.HasPrefix(lower, "session id:") ||
			strings.Contains(lower, "mcp_servers.") {
			return true
		}
		allDigitComma := true
		for _, r := range t {
			if (r < '0' || r > '9') && r != ',' {
				allDigitComma = false
				break
			}
		}
		return allDigitComma
	}
	appendCapped := func(dst []string, line string, max int) []string {
		dst = append(dst, line)
		if len(dst) > max {
			dst = dst[len(dst)-max:]
		}
		return dst
	}
	readStream := func(stream string, r *os.File) {
		defer wg.Done()
		defer r.Close()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			lastActivityNano.Store(time.Now().UnixNano())
			line := sc.Text()
			cb.OnLog(stream, line+"\n")
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				continue
			}
			mu.Lock()
			lower := strings.ToLower(trimmed)
			if strings.Contains(lower, "jetski: no output produced") ||
				strings.Contains(lower, "permission that headless mode cannot prompt for") {
				softErrLine = trimmed
			}
			if !isNoiseLine(trimmed) {
				anyLines = appendCapped(anyLines, trimmed, 12)
				if stream == "stdout" {
					stdoutLines = appendCapped(stdoutLines, trimmed, 12)
				} else {
					stderrLines = appendCapped(stderrLines, trimmed, 8)
				}
			}
			mu.Unlock()
		}
		if scanErr := sc.Err(); scanErr != nil {
			cb.OnLog("stderr", fmt.Sprintf("[Visor] 读取进程 %s 输出流异常: %v\n", stream, scanErr))
		}
	}

	wg.Add(2)
	go readStream("stdout", stdoutPipe)
	go readStream("stderr", stderrPipe)

	waitErr := cmd.Wait()
	close(stopWatchdog)
	killProcessGroup(cmd, syscall.SIGKILL)

	drained := make(chan struct{})
	go func() {
		wg.Wait()
		close(drained)
	}()
	select {
	case <-drained:
	case <-time.After(postExitPipeDrainTimeout):
	}

	if reason, _ := abortReason.Load().(string); reason != "" {
		switch reason {
		case "cancelled":
			return protocol.StatusCancelled, 130, "任务已被主控取消"
		case "idle_timeout":
			return protocol.StatusFailed, 124, "执行进程长时间无新输出超时中止（可点击重派）"
		}
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return protocol.StatusCancelled, 130, "任务已被主控取消"
	}
	if waitErr != nil {
		exitCode := 1
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		}
		errBlock := joinTailLines(stderrLines, 3)
		if errBlock == "" {
			errBlock = joinTailLines(anyLines, 3)
		}
		summary := fmt.Sprintf("执行失败 (exit=%d)", exitCode)
		if errBlock != "" {
			summary += "：" + truncate(errBlock, 320)
		}
		return protocol.StatusFailed, exitCode, summary
	}

	lastStdout := ""
	if len(stdoutLines) > 0 {
		lastStdout = stdoutLines[len(stdoutLines)-1]
	}
	if softErrLine != "" && lastStdout == "" {
		return protocol.StatusFailed, 1, "执行失败：" + truncate(softErrLine, 240)
	}
	if softErrLine != "" && strings.Contains(strings.ToLower(lastStdout), "jetski: no output produced") {
		return protocol.StatusFailed, 1, "执行失败：" + truncate(softErrLine, 240)
	}

	selected := stdoutLines
	if len(selected) == 0 {
		selected = anyLines
	}
	if len(selected) == 0 {
		return protocol.StatusPendingReview, 0, "执行完成，请主控验收"
	}
	if len(selected) == 1 {
		return protocol.StatusPendingReview, 0, "执行完成：" + truncate(selected[0], 420)
	}
	return protocol.StatusPendingReview, 0, truncate(joinTailLines(selected, 6), 420)
}

func joinTailLines(lines []string, maxLines int) string {
	if len(lines) == 0 {
		return ""
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return strings.Join(lines, "\n")
}

func gitStatusSnapshot(dir string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "status", "--porcelain").Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

func countChangedLines(before, after string) int {
	bSet := map[string]bool{}
	for _, l := range strings.Split(before, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			bSet[t] = true
		}
	}
	n := 0
	for _, l := range strings.Split(after, "\n") {
		if t := strings.TrimSpace(l); t != "" && !bSet[t] {
			n++
		}
	}
	return n
}

func isReadOnlyTask(executorType, prompt string) bool {
	lower := strings.ToLower(strings.TrimSpace(prompt))
	if lower == "" {
		return false
	}
	// If it explicitly mentions writing/modifying/deleting/deploying, treat as mutating
	mutatingHints := []string{
		"修改", "写入", "创建", "新建", "删除", "重构", "修复", "提交", "推送", "发布", "部署", "安装",
		"rm ", "mv ", "cp ", "mkdir ", "touch ", "tee ", "sed -i", "git commit", "git push", " > ", ">>",
	}
	for _, h := range mutatingHints {
		if strings.Contains(lower, h) {
			return false
		}
	}
	if executorType == protocol.ExecutorShell {
		first := strings.Fields(lower)
		if len(first) > 0 {
			switch first[0] {
			case "ls", "ll", "pwd", "cat", "head", "tail", "grep", "rg", "find", "wc", "stat",
				"df", "du", "ps", "uptime", "whoami", "uname", "date", "echo", "which", "env", "git":
				return true
			}
		}
	}
	readOnlyHints := []string{"只读", "查看", "检查", "分析", "总结", "列出", "统计", "看看", "读取", "不要修改", "不改文件"}
	for _, h := range readOnlyHints {
		if strings.Contains(lower, h) {
			return true
		}
	}
	return false
}

func isToolUnavailableError(summary string) bool {
	lower := strings.ToLower(summary)
	for _, sig := range []string{
		"payment is past due",
		"subscription",
		"billing",
		"unauthorized",
		"authentication",
		"not logged in",
		"invalid api key",
		"credit balance",
		"quota exceeded",
		"rate limit",
		"installed binary is missing",
		"meta_api_key",
		"未找到",
	} {
		if strings.Contains(lower, sig) {
			return true
		}
	}
	return false
}

func augmentedEnv() []string {
	env := os.Environ()
	home, _ := os.UserHomeDir()
	extra := []string{
		filepath.Join(home, ".local", "bin"),
		"/opt/homebrew/bin",
		"/usr/local/bin",
	}
	if matches, err := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin")); err == nil {
		extra = append(extra, matches...)
	}
	curPath := os.Getenv("PATH")
	newPath := strings.Join(extra, ":") + ":" + curPath
	for i, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			env[i] = "PATH=" + newPath
			return env
		}
	}
	return append(env, "PATH="+newPath)
}

func truncate(s string, maxRunes int) string {
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[:maxRunes]) + "..."
}
