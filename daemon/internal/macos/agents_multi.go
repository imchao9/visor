package macos

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type activeCLIProc struct {
	PID   string
	Agent string // "claude" | "codex" | "muse"
	CWD   string
	Args  string
}

type codexThreadRow struct {
	ID                     string `json:"id"`
	Title                  string `json:"title"`
	Preview                string `json:"preview"`
	FirstUserMessage       string `json:"first_user_message"`
	Name                   string `json:"name"`
	CWD                    string `json:"cwd"`
	UpdatedAt              int64  `json:"updated_at"`
	UpdatedAtMs            int64  `json:"updated_at_ms"`
	Source                 string `json:"source"`
	ThreadSource           string `json:"thread_source"`
	RolloutPath            string `json:"rollout_path"`
	AttachedThreadParentID string `json:"attached_thread_parent_id"`
}

func resolveProcessCWD(ctx context.Context, pid string) string {
	pid = strings.TrimSpace(pid)
	if pid == "" {
		return ""
	}
	out, err := exec.CommandContext(ctx, "lsof", "-a", "-p", pid, "-d", "cwd", "-Fn").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n/") {
			p := filepath.Clean(strings.TrimPrefix(line, "n"))
			if p != "" && p != "/" {
				return p
			}
		}
	}
	return ""
}

func scanActiveAgentCLIProcs() []activeCLIProc {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	commOut, err := exec.CommandContext(ctx, "ps", "-eo", "pid=,comm=").Output()
	if err != nil {
		return nil
	}
	argsByPID := map[string]string{}
	if argsOut, aErr := exec.CommandContext(ctx, "ps", "-ww", "-eo", "pid=,args=").Output(); aErr == nil {
		for _, line := range strings.Split(string(argsOut), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			idx := strings.IndexAny(line, " \t")
			if idx <= 0 {
				continue
			}
			argsByPID[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
		}
	}

	var found []activeCLIProc
	for _, line := range strings.Split(string(commOut), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		idx := strings.IndexAny(line, " \t")
		if idx <= 0 {
			continue
		}
		pid := strings.TrimSpace(line[:idx])
		comm := strings.TrimSpace(line[idx+1:])
		fullArgs := argsByPID[pid]
		lowerComm := strings.ToLower(comm)
		lowerArgs := strings.ToLower(fullArgs)

		// Skip background desktop app helpers, frameworks, crashpads, IDE/app-servers, and switchers
		if strings.Contains(lowerComm, ".framework/") ||
			strings.Contains(lowerComm, "/helpers/") ||
			strings.Contains(lowerComm, "chatgpt.app/") ||
			strings.Contains(lowerComm, "computer-use") ||
			strings.Contains(lowerComm, "switcher") ||
			strings.Contains(lowerComm, "clash") ||
			strings.Contains(lowerComm, "visor") ||
			strings.Contains(lowerArgs, "app-server") ||
			strings.Contains(lowerArgs, "exec-server") ||
			strings.Contains(lowerArgs, "mcp-server") ||
			strings.Contains(lowerArgs, "--type=renderer") ||
			strings.Contains(lowerArgs, "--type=gpu-process") ||
			strings.Contains(lowerArgs, "--type=utility") ||
			strings.Contains(lowerArgs, "crashpad") ||
			strings.Contains(lowerArgs, "chrome-extension") {
			continue
		}

		exeBase := strings.ToLower(filepath.Base(comm))
		agentName := ""
		switch exeBase {
		case "claude", "codex":
			agentName = exeBase
		case "muse", "muse-code":
			agentName = "muse"
		default:
			continue
		}
		found = append(found, activeCLIProc{
			PID:   pid,
			Agent: agentName,
			CWD:   resolveProcessCWD(ctx, pid),
			Args:  fullArgs,
		})
	}
	return found
}

func matchProjectForPath(dir string, projMap map[string]protocol.LocalProject) (projName, projID, projPath string) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", "", ""
	}
	cleanDir := filepath.Clean(dir)
	bestLen := 0
	for _, p := range projMap {
		candidates := p.Paths
		if len(candidates) == 0 && p.Path != "" {
			candidates = []string{p.Path}
		}
		for _, root := range candidates {
			cleanRoot := filepath.Clean(root)
			if cleanRoot == "" || cleanRoot == "/" {
				continue
			}
			if cleanDir == cleanRoot || strings.HasPrefix(cleanDir, cleanRoot+string(filepath.Separator)) {
				if len(cleanRoot) > bestLen {
					bestLen = len(cleanRoot)
					projName = p.Name
					projID = p.ID
					projPath = cleanDir
				}
			}
		}
	}
	if projName == "" {
		projPath = cleanDir
		base := filepath.Base(cleanDir)
		if base != "" && base != "." && base != "/" && !strings.HasPrefix(base, ".") {
			projName = base
		}
	}
	return projName, projID, projPath
}

func normalizeCodexEpoch(updatedAt, updatedAtMs, fileMtime, now int64) int64 {
	// Guard against corrupt future/ms sentinel values (e.g. 1421475000000 in seconds)
	maxReasonable := now + 86400
	const minReasonable int64 = 1577836800 // 2020-01-01
	if updatedAtMs > 1_000_000_000_000 {
		sec := updatedAtMs / 1000
		if sec >= minReasonable && sec <= maxReasonable {
			if fileMtime > sec && fileMtime <= maxReasonable {
				return fileMtime
			}
			return sec
		}
	}
	if updatedAt >= minReasonable && updatedAt <= maxReasonable {
		if fileMtime > updatedAt && fileMtime <= maxReasonable {
			return fileMtime
		}
		return updatedAt
	}
	if fileMtime >= minReasonable && fileMtime <= maxReasonable {
		return fileMtime
	}
	return 0
}

type rolloutProbeResult struct {
	Running               bool
	Summary               string
	LastAgentReply        string
	TurnAborted           bool
	HasPendingAskQuestion bool
	PendingQuestionText   string
	PendingQuestions      []protocol.PendingQuestion
	UnresolvedError       string
	ConsecutiveErrors     int
	StepCount             int
	ModTime               int64
}

func isCodexPreambleUserText(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	prefixes := []string{
		"# AGENTS.md",
		"<environment_context>",
		"<permissions",
		"<INSTRUCTIONS>",
		"<user_instructions>",
		"<collaboration_mode>",
		"<system-reminder>",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(trimmed, p) {
			return true
		}
	}
	return false
}

func extractCodexContentText(raw json.RawMessage) string {
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) == nil {
		var out []string
		for _, pt := range parts {
			if t := strings.TrimSpace(pt.Text); t != "" {
				out = append(out, t)
			}
		}
		return strings.TrimSpace(strings.Join(out, "\n"))
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	return ""
}

func readFileTailLines(path string, maxBytes int64) ([]string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := st.Size()
	if size > maxBytes {
		if _, err := f.Seek(size-maxBytes, io.SeekStart); err != nil {
			return nil, st.ModTime().Unix(), err
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, st.ModTime().Unix(), err
	}
	text := string(data)
	if size > maxBytes {
		if idx := strings.IndexByte(text, '\n'); idx >= 0 {
			text = text[idx+1:]
		}
	}
	return strings.Split(text, "\n"), st.ModTime().Unix(), nil
}

// probeCodexRollout inspects the tail of a Codex rollout JSONL to infer live running state and latest snippet.
func probeCodexRollout(path string, now int64, hasMatchingActiveProc bool) rolloutProbeResult {
	var res rolloutProbeResult
	if strings.TrimSpace(path) == "" {
		return res
	}
	lines, modTime, err := readFileTailLines(path, 96*1024)
	if err != nil {
		return res
	}
	res.ModTime = modTime

	lastLifecycle := ""
	lastAssistant := ""
	lastUser := ""
	steps := 0

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var env struct {
			Type    string          `json:"type"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &env) != nil {
			continue
		}
		switch env.Type {
		case "event_msg":
			var p struct {
				Type             string `json:"type"`
				LastAgentMessage string `json:"last_agent_message"`
				Message          string `json:"message"`
				Reason           string `json:"reason"`
				Error            string `json:"error"`
			}
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			switch p.Type {
			case "task_started":
				lastLifecycle = "started"
				res.TurnAborted = false
				res.UnresolvedError = ""
				res.ConsecutiveErrors = 0
				res.HasPendingAskQuestion = false
				res.PendingQuestionText = ""
				res.PendingQuestions = nil
				steps++
			case "task_complete":
				lastLifecycle = "completed"
				res.TurnAborted = false
				if m := strings.TrimSpace(p.LastAgentMessage); m != "" {
					lastAssistant = m
				}
			case "turn_aborted":
				lastLifecycle = "aborted"
				res.TurnAborted = true
				errTxt := strings.TrimSpace(p.Reason)
				if errTxt == "" {
					errTxt = strings.TrimSpace(p.Error)
				}
				if errTxt == "" {
					errTxt = strings.TrimSpace(p.Message)
				}
				if errTxt != "" {
					res.UnresolvedError = errTxt
					res.ConsecutiveErrors++
				}
				if m := strings.TrimSpace(p.LastAgentMessage); m != "" {
					lastAssistant = m
				}
			case "error":
				errTxt := strings.TrimSpace(p.Message)
				if errTxt == "" {
					errTxt = strings.TrimSpace(p.Error)
				}
				if errTxt != "" {
					res.UnresolvedError = errTxt
					res.ConsecutiveErrors++
				}
			case "agent_message":
				if m := strings.TrimSpace(p.Message); m != "" {
					lastAssistant = m
				}
			case "user_message":
				if m := strings.TrimSpace(p.Message); m != "" && !isCodexPreambleUserText(m) {
					lastUser = m
					res.HasPendingAskQuestion = false
					res.PendingQuestionText = ""
					res.PendingQuestions = nil
					res.TurnAborted = false
					res.UnresolvedError = ""
					res.ConsecutiveErrors = 0
				}
			}
		case "response_item":
			var p struct {
				Type      string          `json:"type"`
				Role      string          `json:"role"`
				Name      string          `json:"name"`
				Arguments string          `json:"arguments"`
				Content   json.RawMessage `json:"content"`
			}
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			switch p.Type {
			case "message":
				txt := extractCodexContentText(p.Content)
				if txt == "" {
					continue
				}
				if p.Role == "assistant" {
					lastAssistant = txt
					steps++
				} else if p.Role == "user" && !isCodexPreambleUserText(txt) {
					lastUser = txt
					res.HasPendingAskQuestion = false
					res.PendingQuestionText = ""
					res.PendingQuestions = nil
				}
			case "function_call_output", "custom_tool_call_output":
				if res.HasPendingAskQuestion {
					res.HasPendingAskQuestion = false
					res.PendingQuestionText = ""
					res.PendingQuestions = nil
				}
			case "custom_tool_call", "function_call", "local_shell_call":
				steps++
				lowerTool := strings.ToLower(strings.TrimSpace(p.Name))
				if lowerTool == "request_user_input" || lowerTool == "ask_question" || lowerTool == "ask_user_question" {
					qs := protocol.ParsePendingQuestionsFromJSON([]byte(p.Arguments))
					res.HasPendingAskQuestion = true
					res.PendingQuestions = qs
					qText := protocol.SummarizePendingQuestions(qs)
					if qText == "" {
						qText = cleanCompactText(p.Arguments, 90)
					}
					res.PendingQuestionText = qText
				} else {
					res.HasPendingAskQuestion = false
					res.PendingQuestionText = ""
					res.PendingQuestions = nil
				}
			}
		}
	}

	age := now - modTime
	if lastLifecycle == "started" && (age <= 900 || hasMatchingActiveProc) {
		res.Running = true
	} else if lastLifecycle != "completed" && lastLifecycle != "aborted" && age <= 20 {
		res.Running = true
	}

	res.LastAgentReply = lastAssistant
	if lastAssistant != "" {
		res.Summary = cleanCompactText(lastAssistant, 140)
	} else if lastUser != "" {
		res.Summary = "用户：" + cleanCompactText(lastUser, 100)
	}
	res.StepCount = steps
	return res
}

func codexDBPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".codex", "state_5.sqlite")
}

func scanCodexSessions(projMap map[string]protocol.LocalProject, activeProcs []activeCLIProc) ([]protocol.LocalAgentTask, int, int) {
	now := time.Now().Unix()
	cutoff7d := now - 7*86400
	cutoff24h := now - 86400

	codexCWDs := codexProcessDirs(activeProcs)

	var tasks []protocol.LocalAgentTask
	runningCount := 0
	todayCount := 0
	matchedProcCWDs := map[string]bool{}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	where := fmt.Sprintf(`
WHERE archived = 0
  AND updated_at > %d
  AND updated_at <= %d
ORDER BY updated_at DESC
LIMIT 35`, cutoff7d, now+86400)
	for _, r := range queryCodexRelationRows(ctx, findSQLiteBin(), codexDBPath(), where) {
		if !isSafeConvID(r.ID) {
			continue
		}
		cwd := cleanAgentCWD(r.CWD)
		probe := probeCodexRollout(r.RolloutPath, now, codexCWDs[cwd])
		task := buildCodexTaskFromRow(r, projMap, probe, now)
		if task.UpdatedAt == 0 || (!probe.Running && task.UpdatedAt < cutoff7d) {
			continue
		}
		if probe.Running {
			runningCount++
			if cwd != "" {
				matchedProcCWDs[cwd] = true
			}
		}
		if probe.Running || task.UpdatedAt >= cutoff24h {
			todayCount++
		}
		tasks = append(tasks, task)
	}

	// A shared CWD is insufficient to match a delegated process to a rollout.
	for _, p := range activeProcs {
		if p.Agent != "codex" {
			continue
		}
		task := buildCodexCLITask(p, projMap, now)
		if task.ParentID == "" && matchedProcCWDs[cleanAgentCWD(p.CWD)] {
			continue
		}
		tasks = append(tasks, task)
		runningCount++
		todayCount++
	}

	return tasks, runningCount, todayCount
}

func buildCodexTaskFromRow(r codexThreadRow, projMap map[string]protocol.LocalProject, probe rolloutProbeResult, now int64) protocol.LocalAgentTask {
	cleanCWD := cleanAgentCWD(r.CWD)
	updatedAt := normalizeCodexEpoch(r.UpdatedAt, r.UpdatedAtMs, probe.ModTime, now)
	projName, projID, projPath := matchProjectForPath(cleanCWD, projMap)
	titleSrc := strings.TrimSpace(r.Name)
	if titleSrc == "" {
		titleSrc = strings.TrimSpace(r.Title)
	}
	previewSrc := strings.TrimSpace(r.Preview)
	if previewSrc == "" {
		previewSrc = strings.TrimSpace(r.FirstUserMessage)
	}
	cleaned := protocol.CleanTaskTitle(titleSrc, previewSrc, projName, projPath)
	if projName == "" && cleaned.ExtractedProject != "" {
		projName = cleaned.ExtractedProject
	}
	rawSummary := probe.Summary
	if rawSummary == "" {
		rawSummary = previewSrc
	}
	summary := protocol.CleanTaskSummary(rawSummary, cleaned.CleanTitle, projName, projPath, 120)

	st := "idle"
	if probe.Running {
		st = "running"
	}
	task := protocol.LocalAgentTask{
		ID:          "codex_" + r.ID,
		Agent:       "codex",
		Title:       cleaned.CleanTitle,
		CleanTitle:  cleaned.CleanTitle,
		Project:     projName,
		ProjectID:   projID,
		ProjectPath: projPath,
		Summary:     summary,
		Status:      st,
		StepCount:   probe.StepCount,
		UpdatedAt:   updatedAt,
	}
	lastAct := probe.ModTime
	if lastAct <= 0 {
		lastAct = updatedAt
	}
	isAuto := strings.EqualFold(strings.TrimSpace(r.ThreadSource), "automation") ||
		protocol.IsScheduledAutomationTitle(r.Title, r.FirstUserMessage, r.Name, r.Preview)
	applyLocalAgentBlocker(&task, protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent:                 "codex",
		Status:                st,
		NowUnix:               now,
		UpdatedAt:             updatedAt,
		LastActivityAt:        lastAct,
		HasPendingAskQuestion: probe.HasPendingAskQuestion,
		PendingQuestionText:   probe.PendingQuestionText,
		TurnAborted:           probe.TurnAborted,
		UnresolvedError:       probe.UnresolvedError,
		ConsecutiveErrors:     probe.ConsecutiveErrors,
		LastAgentReply:        probe.LastAgentReply,
		Summary:               summary,
		IsScheduledAutomation: isAuto,
	}))
	if probe.HasPendingAskQuestion && !isAuto && len(probe.PendingQuestions) > 0 {
		task.PendingQuestions = probe.PendingQuestions
	}
	codexThreadRelation(r).apply(&task)
	return task
}

func buildCodexCLITask(p activeCLIProc, projMap map[string]protocol.LocalProject, now int64) protocol.LocalAgentTask {
	projName, projID, projPath := matchProjectForPath(cleanAgentCWD(p.CWD), projMap)
	title := "Codex CLI 会话"
	if projName != "" {
		title = "Codex · " + projName
	}
	task := protocol.LocalAgentTask{
		ID:          "cli_codex_" + p.PID,
		Agent:       "codex",
		Title:       title,
		CleanTitle:  title,
		Project:     projName,
		ProjectID:   projID,
		ProjectPath: projPath,
		Summary:     "终端 Codex 进程运行中",
		Status:      "running",
		UpdatedAt:   now,
	}
	delegationFromText(p.Args).apply(&task)
	return task
}

func cleanAgentCWD(cwd string) string {
	if cwd = strings.TrimSpace(cwd); cwd != "" {
		return filepath.Clean(cwd)
	}
	return ""
}

func codexProcessDirs(procs []activeCLIProc) map[string]bool {
	dirs := make(map[string]bool)
	for _, p := range procs {
		if cwd := cleanAgentCWD(p.CWD); p.Agent == "codex" && cwd != "" {
			dirs[cwd] = true
		}
	}
	return dirs
}

type claudeProbeResult struct {
	SessionID             string
	CWD                   string
	Title                 string
	Summary               string
	LastAgentReply        string
	HasPendingAskQuestion bool
	PendingQuestionText   string
	PendingQuestions      []protocol.PendingQuestion
	UnresolvedError       string
	Running               bool
	StepCount             int
	UpdatedAt             int64
}

type claudeToolUseBlock struct {
	Name  string
	Input json.RawMessage
}

func extractClaudeMessageRich(raw json.RawMessage) (string, []claudeToolUseBlock, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s), nil, false
	}
	var blocks []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(raw, &blocks) == nil {
		var texts []string
		var tools []claudeToolUseBlock
		hasToolResult := false
		for _, b := range blocks {
			switch b.Type {
			case "text":
				if t := strings.TrimSpace(b.Text); t != "" {
					texts = append(texts, t)
				}
			case "tool_use":
				if n := strings.TrimSpace(b.Name); n != "" {
					tools = append(tools, claudeToolUseBlock{Name: n, Input: b.Input})
				}
			case "tool_result":
				hasToolResult = true
			}
		}
		return strings.TrimSpace(strings.Join(texts, "\n")), tools, hasToolResult
	}
	return "", nil, false
}

func extractClaudeMessageText(raw json.RawMessage) (string, []string) {
	txt, toolBlocks, _ := extractClaudeMessageRich(raw)
	if len(toolBlocks) == 0 {
		return txt, nil
	}
	names := make([]string, 0, len(toolBlocks))
	for _, tb := range toolBlocks {
		names = append(names, tb.Name)
	}
	return txt, names
}

func isClaudeSystemPrompt(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return true
	}
	return strings.HasPrefix(trimmed, "<system-reminder>") ||
		strings.HasPrefix(trimmed, "<command-name>") ||
		strings.HasPrefix(trimmed, "<local-command-")
}

// probeClaudeSessionFile inspects a Claude Code JSONL transcript to extract title, cwd, running state and latest snippet.
func probeClaudeSessionFile(path string, modTime, now int64, hasMatchingActiveProc bool) (claudeProbeResult, bool) {
	base := filepath.Base(path)
	sessionID := strings.TrimSuffix(base, ".jsonl")
	if !isSafeConvID(sessionID) {
		return claudeProbeResult{}, false
	}

	f, err := os.Open(path)
	if err != nil {
		return claudeProbeResult{}, false
	}
	defer f.Close()

	res := claudeProbeResult{
		SessionID: sessionID,
		UpdatedAt: modTime,
	}

	var firstUser, lastPrompt, lastAssistant, lastType string
	steps := 0

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var row struct {
			Type       string `json:"type"`
			CWD        string `json:"cwd"`
			LastPrompt string `json:"lastPrompt"`
			Message    *struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &row) != nil {
			continue
		}
		lastType = row.Type
		if res.CWD == "" && strings.TrimSpace(row.CWD) != "" {
			res.CWD = filepath.Clean(strings.TrimSpace(row.CWD))
		}
		switch row.Type {
		case "last-prompt":
			if lp := strings.TrimSpace(row.LastPrompt); lp != "" {
				lastPrompt = lp
			}
		case "user":
			if row.Message != nil {
				txt, _, hasToolResult := extractClaudeMessageRich(row.Message.Content)
				if hasToolResult && res.HasPendingAskQuestion {
					res.HasPendingAskQuestion = false
					res.PendingQuestionText = ""
					res.PendingQuestions = nil
				}
				if txt != "" && !isClaudeSystemPrompt(txt) {
					if firstUser == "" {
						firstUser = txt
					}
					lastPrompt = txt
					res.HasPendingAskQuestion = false
					res.PendingQuestionText = ""
					res.PendingQuestions = nil
					res.UnresolvedError = ""
					steps++
				}
			}
		case "assistant":
			if row.Message != nil {
				txt, toolBlocks, _ := extractClaudeMessageRich(row.Message.Content)
				var toolNames []string
				for _, tb := range toolBlocks {
					toolNames = append(toolNames, tb.Name)
				}
				if txt != "" {
					lastAssistant = txt
				} else if len(toolNames) > 0 {
					lastAssistant = "调用工具：" + strings.Join(toolNames, "、")
				}
				res.HasPendingAskQuestion = false
				res.PendingQuestionText = ""
				res.PendingQuestions = nil
				for _, tb := range toolBlocks {
					lt := strings.ToLower(strings.TrimSpace(tb.Name))
					if lt == "askuserquestion" || lt == "ask_question" {
						qs := protocol.ParsePendingQuestionsFromJSON(tb.Input)
						res.HasPendingAskQuestion = true
						res.PendingQuestions = qs
						qText := protocol.SummarizePendingQuestions(qs)
						if qText == "" {
							qText = cleanCompactText(txt, 84)
						}
						res.PendingQuestionText = qText
					}
				}
				if txt != "" || len(toolBlocks) > 0 {
					steps++
				}
			}
		}
	}

	title := firstUser
	if title == "" {
		title = lastPrompt
	}
	if title == "" {
		return claudeProbeResult{}, false
	}
	res.Title = title
	res.LastAgentReply = lastAssistant
	if lastAssistant != "" {
		res.Summary = cleanCompactText(lastAssistant, 140)
	} else {
		res.Summary = cleanCompactText(lastPrompt, 120)
	}
	res.StepCount = steps

	age := now - modTime
	if age <= 25 && lastType != "cost-state" {
		res.Running = true
	} else if hasMatchingActiveProc && age <= 120 && lastType != "cost-state" {
		res.Running = true
	} else if hasMatchingActiveProc && age <= 30 {
		res.Running = true
	}

	return res, true
}

func scanClaudeSessions(projMap map[string]protocol.LocalProject, activeProcs []activeCLIProc) ([]protocol.LocalAgentTask, int, int) {
	now := time.Now().Unix()
	cutoff7d := now - 7*86400
	cutoff24h := now - 86400

	claudeCWDs := map[string]bool{}
	var claudeProcs []activeCLIProc
	for _, p := range activeProcs {
		if p.Agent == "claude" {
			claudeProcs = append(claudeProcs, p)
			if p.CWD != "" {
				claudeCWDs[filepath.Clean(p.CWD)] = true
			}
		}
	}

	type fileCandidate struct {
		path    string
		modTime int64
	}
	var candidates []fileCandidate

	home, _ := os.UserHomeDir()
	projectsRoot := filepath.Join(home, ".claude", "projects")
	if dirs, err := os.ReadDir(projectsRoot); err == nil {
		for _, d := range dirs {
			if !d.IsDir() {
				continue
			}
			subDir := filepath.Join(projectsRoot, d.Name())
			files, fErr := os.ReadDir(subDir)
			if fErr != nil {
				continue
			}
			for _, f := range files {
				if f.IsDir() || !strings.HasSuffix(f.Name(), ".jsonl") {
					continue
				}
				info, iErr := f.Info()
				if iErr != nil {
					continue
				}
				mt := info.ModTime().Unix()
				if mt >= cutoff7d {
					candidates = append(candidates, fileCandidate{
						path:    filepath.Join(subDir, f.Name()),
						modTime: mt,
					})
				}
			}
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].modTime > candidates[j].modTime
	})
	if len(candidates) > 15 {
		candidates = candidates[:15]
	}

	var tasks []protocol.LocalAgentTask
	runningCount := 0
	todayCount := 0
	matchedProcCWDs := map[string]bool{}

	for _, c := range candidates {
		// Quick check: inspect session file
		probe, ok := probeClaudeSessionFile(c.path, c.modTime, now, len(claudeProcs) > 0)
		if !ok {
			continue
		}
		// Refine active-proc match specifically against this session's exact CWD
		if probe.CWD != "" && len(claudeCWDs) > 0 {
			hasExactProc := claudeCWDs[probe.CWD]
			if !hasExactProc && (now-c.modTime) > 25 {
				probe.Running = false
			}
		}

		projName, projID, projPath := matchProjectForPath(probe.CWD, projMap)
		cleaned := protocol.CleanTaskTitle(probe.Title, probe.Summary, projName, projPath)
		if projName == "" && cleaned.ExtractedProject != "" {
			projName = cleaned.ExtractedProject
		}
		summary := protocol.CleanTaskSummary(probe.Summary, cleaned.CleanTitle, projName, projPath, 120)

		st := "idle"
		if probe.Running {
			st = "running"
			runningCount++
			if probe.CWD != "" {
				matchedProcCWDs[probe.CWD] = true
			}
		}
		if probe.Running || probe.UpdatedAt >= cutoff24h {
			todayCount++
		}

		task := protocol.LocalAgentTask{
			ID:          "claude_" + probe.SessionID,
			Agent:       "claude",
			Title:       cleaned.CleanTitle,
			CleanTitle:  cleaned.CleanTitle,
			Project:     projName,
			ProjectID:   projID,
			ProjectPath: projPath,
			Summary:     summary,
			Status:      st,
			StepCount:   probe.StepCount,
			UpdatedAt:   probe.UpdatedAt,
		}
		applyLocalAgentBlocker(&task, protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
			Agent:                 "claude",
			Status:                st,
			NowUnix:               now,
			UpdatedAt:             probe.UpdatedAt,
			LastActivityAt:        probe.UpdatedAt,
			HasPendingAskQuestion: probe.HasPendingAskQuestion,
			PendingQuestionText:   probe.PendingQuestionText,
			UnresolvedError:       probe.UnresolvedError,
			LastAgentReply:        probe.LastAgentReply,
			Summary:               summary,
		}))
		if probe.HasPendingAskQuestion && len(probe.PendingQuestions) > 0 {
			task.PendingQuestions = probe.PendingQuestions
		}
		tasks = append(tasks, task)
	}

	// Fallback for any active `claude` CLI process without a running transcript yet
	for _, p := range claudeProcs {
		cleanCWD := ""
		if p.CWD != "" {
			cleanCWD = filepath.Clean(p.CWD)
		}
		if cleanCWD != "" && matchedProcCWDs[cleanCWD] {
			continue
		}
		projName, projID, projPath := matchProjectForPath(cleanCWD, projMap)
		title := "Claude Code CLI 会话"
		if projName != "" {
			title = "Claude Code · " + projName
		}
		tasks = append(tasks, protocol.LocalAgentTask{
			ID:          "cli_claude_" + p.PID,
			Agent:       "claude",
			Title:       title,
			CleanTitle:  title,
			Project:     projName,
			ProjectID:   projID,
			ProjectPath: projPath,
			Summary:     "终端 Claude Code 进程运行中",
			Status:      "running",
			UpdatedAt:   now,
		})
		runningCount++
		todayCount++
	}

	return tasks, runningCount, todayCount
}

func getCodexConversationDetail(threadID string) protocol.AgyConvDetailRespPayload {
	return getCodexConversationDetailPaged(threadID, protocol.AgyConvDetailReqPayload{ConversationID: "codex_" + threadID})
}

func getCodexConversationDetailPaged(threadID string, req protocol.AgyConvDetailReqPayload) protocol.AgyConvDetailRespPayload {
	fullID := "codex_" + threadID
	if !isSafeConvID(threadID) {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "codex", Error: "invalid codex thread_id"}
	}
	sqliteBin := findSQLiteBin()
	dbPath := codexDBPath()
	if sqliteBin == "" {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "codex", Error: "sqlite3 unavailable"}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	q := fmt.Sprintf(`
SELECT id, title, preview, first_user_message, name, cwd, updated_at, updated_at_ms, source, thread_source, rollout_path
FROM threads
WHERE id = '%s'
LIMIT 1;`, threadID)
	out, err := runSQLiteJSON(ctx, sqliteBin, dbPath, q)
	if err != nil || len(out) == 0 {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "codex", Error: "codex thread not found"}
	}
	var rows []codexThreadRow
	if json.Unmarshal(out, &rows) != nil || len(rows) == 0 {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "codex", Error: "codex thread not found"}
	}
	r := rows[0]
	now := time.Now().Unix()
	projMap := loadAntigravityProjectFiles()
	projName, projID, projPath := matchProjectForPath(r.CWD, projMap)
	titleSrc := strings.TrimSpace(r.Name)
	if titleSrc == "" {
		titleSrc = strings.TrimSpace(r.Title)
	}
	cleaned := protocol.CleanTaskTitle(titleSrc, r.Preview, projName, projPath)
	probe := probeCodexRollout(r.RolloutPath, now, false)
	st := "idle"
	if probe.Running {
		st = "running"
	}
	turns := parseCodexRolloutTurns(r.RolloutPath)
	updatedAt := normalizeCodexEpoch(r.UpdatedAt, r.UpdatedAtMs, probe.ModTime, now)

	winTurns, totalTurns, winOff, hasMore, milestones := windowAndIndexTurns(turns, req, st == "running")

	resp := protocol.AgyConvDetailRespPayload{
		ConversationID: fullID,
		Agent:          "codex",
		Title:          cleaned.CleanTitle,
		CleanTitle:     cleaned.CleanTitle,
		Project:        projName,
		ProjectID:      projID,
		ProjectPath:    projPath,
		Status:         st,
		StepCount:      maxInt(probe.StepCount, len(turns)),
		UpdatedAt:      updatedAt,
		TotalTurns:     totalTurns,
		WindowOffset:   winOff,
		HasMore:        hasMore,
		Turns:          winTurns,
		Milestones:     milestones,
	}
	applyAgyDetailBlocker(&resp, protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent:                 "codex",
		Status:                st,
		NowUnix:               now,
		UpdatedAt:             updatedAt,
		LastActivityAt:        probe.ModTime,
		HasPendingAskQuestion: probe.HasPendingAskQuestion,
		PendingQuestionText:   probe.PendingQuestionText,
		TurnAborted:           probe.TurnAborted,
		UnresolvedError:       probe.UnresolvedError,
		ConsecutiveErrors:     probe.ConsecutiveErrors,
		LastAgentReply:        probe.LastAgentReply,
		Summary:               probe.Summary,
		IsScheduledAutomation: protocol.IsScheduledAutomationTitle(resp.RawTitle, resp.Title, resp.CleanTitle, probe.Summary),
	}))
	if probe.HasPendingAskQuestion && len(probe.PendingQuestions) > 0 {
		resp.PendingQuestions = probe.PendingQuestions
	}
	return resp
}

func parseCodexRolloutTurns(path string) []protocol.AgyConvTurn {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var turns []protocol.AgyConvTurn
	var pendingTools []string
	stepIdx := 0

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var env struct {
			Timestamp string          `json:"timestamp"`
			Type      string          `json:"type"`
			Payload   json.RawMessage `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &env) != nil {
			continue
		}
		ts := parseSQLiteTime(env.Timestamp)
		if env.Type == "response_item" {
			var p struct {
				Type    string          `json:"type"`
				Role    string          `json:"role"`
				Name    string          `json:"name"`
				Content json.RawMessage `json:"content"`
			}
			if json.Unmarshal(env.Payload, &p) != nil {
				continue
			}
			switch p.Type {
			case "custom_tool_call", "function_call", "local_shell_call":
				name := strings.TrimSpace(p.Name)
				if name == "" {
					name = p.Type
				}
				pendingTools = append(pendingTools, name)
				stepIdx++
			case "message":
				txt := extractCodexContentText(p.Content)
				if txt == "" {
					continue
				}
				if p.Role == "user" && !isCodexPreambleUserText(txt) {
					stepIdx++
					turns = append(turns, protocol.AgyConvTurn{
						Role:      "user",
						Text:      txt,
						StepIndex: stepIdx,
						Timestamp: ts,
					})
				} else if p.Role == "assistant" {
					stepIdx++
					turns = append(turns, protocol.AgyConvTurn{
						Role:      "agent",
						Text:      txt,
						StepIndex: stepIdx,
						Timestamp: ts,
						Tools:     summarizeToolBadges(pendingTools),
					})
					pendingTools = nil
				}
			}
		}
	}
	return turns
}

func getClaudeConversationDetail(sessionID string) protocol.AgyConvDetailRespPayload {
	return getClaudeConversationDetailPaged(sessionID, protocol.AgyConvDetailReqPayload{ConversationID: "claude_" + sessionID})
}

func getClaudeConversationDetailPaged(sessionID string, req protocol.AgyConvDetailReqPayload) protocol.AgyConvDetailRespPayload {
	fullID := "claude_" + sessionID
	if !isSafeConvID(sessionID) {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "claude", Error: "invalid claude session_id"}
	}
	home, _ := os.UserHomeDir()
	matches, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", sessionID+".jsonl"))
	if len(matches) == 0 {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "claude", Error: "claude session not found"}
	}
	path := matches[0]
	stInfo, err := os.Stat(path)
	if err != nil {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "claude", Error: "claude session unreadable"}
	}
	now := time.Now().Unix()
	probe, _ := probeClaudeSessionFile(path, stInfo.ModTime().Unix(), now, false)
	projMap := loadAntigravityProjectFiles()
	projName, projID, projPath := matchProjectForPath(probe.CWD, projMap)
	cleaned := protocol.CleanTaskTitle(probe.Title, probe.Summary, projName, projPath)
	turns := parseClaudeSessionTurns(path)

	st := "idle"
	if probe.Running {
		st = "running"
	}

	winTurns, totalTurns, winOff, hasMore, milestones := windowAndIndexTurns(turns, req, st == "running")

	resp := protocol.AgyConvDetailRespPayload{
		ConversationID: fullID,
		Agent:          "claude",
		Title:          cleaned.CleanTitle,
		CleanTitle:     cleaned.CleanTitle,
		Project:        projName,
		ProjectID:      projID,
		ProjectPath:    projPath,
		Status:         st,
		StepCount:      maxInt(probe.StepCount, len(turns)),
		UpdatedAt:      stInfo.ModTime().Unix(),
		TotalTurns:     totalTurns,
		WindowOffset:   winOff,
		HasMore:        hasMore,
		Turns:          winTurns,
		Milestones:     milestones,
	}
	applyAgyDetailBlocker(&resp, protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent:                 "claude",
		Status:                st,
		NowUnix:               now,
		UpdatedAt:             stInfo.ModTime().Unix(),
		LastActivityAt:        stInfo.ModTime().Unix(),
		HasPendingAskQuestion: probe.HasPendingAskQuestion,
		PendingQuestionText:   probe.PendingQuestionText,
		UnresolvedError:       probe.UnresolvedError,
		LastAgentReply:        probe.LastAgentReply,
		Summary:               probe.Summary,
		IsScheduledAutomation: protocol.IsScheduledAutomationTitle(resp.RawTitle, resp.Title, resp.CleanTitle, probe.Summary),
	}))
	if probe.HasPendingAskQuestion && len(probe.PendingQuestions) > 0 {
		resp.PendingQuestions = probe.PendingQuestions
	}
	return resp
}

func parseClaudeSessionTurns(path string) []protocol.AgyConvTurn {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var turns []protocol.AgyConvTurn
	var pendingTools []string
	stepIdx := 0

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var row struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Message   *struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &row) != nil || row.Message == nil {
			continue
		}
		ts := parseSQLiteTime(row.Timestamp)
		txt, tools := extractClaudeMessageText(row.Message.Content)
		if row.Type == "user" {
			if txt != "" && !isClaudeSystemPrompt(txt) {
				stepIdx++
				turns = append(turns, protocol.AgyConvTurn{
					Role:      "user",
					Text:      txt,
					StepIndex: stepIdx,
					Timestamp: ts,
				})
			}
		} else if row.Type == "assistant" {
			if len(tools) > 0 {
				pendingTools = append(pendingTools, tools...)
			}
			if txt != "" {
				stepIdx++
				turns = append(turns, protocol.AgyConvTurn{
					Role:      "agent",
					Text:      txt,
					StepIndex: stepIdx,
					Timestamp: ts,
					Tools:     summarizeToolBadges(pendingTools),
				})
				pendingTools = nil
			}
		}
	}
	return turns
}

func summarizeToolBadges(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	order := []string{}
	counts := map[string]int{}
	for _, n := range names {
		label := formatFriendlyToolName(n)
		if counts[label] == 0 {
			order = append(order, label)
		}
		counts[label]++
	}
	out := make([]string, 0, len(order))
	for _, label := range order {
		if counts[label] > 1 {
			out = append(out, fmt.Sprintf("%s ×%d", label, counts[label]))
		} else {
			out = append(out, label)
		}
	}
	return out
}

func formatFriendlyToolName(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(lower, "shell") || strings.Contains(lower, "bash") || strings.Contains(lower, "exec") || strings.Contains(lower, "command"):
		return "运行命令"
	case strings.Contains(lower, "read") || strings.Contains(lower, "view"):
		return "查看文件"
	case strings.Contains(lower, "edit") || strings.Contains(lower, "write") || strings.Contains(lower, "patch"):
		return "编辑代码"
	case strings.Contains(lower, "grep") || strings.Contains(lower, "search") || strings.Contains(lower, "find") || strings.Contains(lower, "glob"):
		return "搜索代码"
	default:
		return strings.TrimSpace(name)
	}
}

func limitRecentTurns(turns []protocol.AgyConvTurn, maxN int) []protocol.AgyConvTurn {
	if len(turns) <= maxN {
		return turns
	}
	return turns[len(turns)-maxN:]
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
