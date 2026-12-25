package macos

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type agySummaryRow struct {
	ConversationID       string `json:"conversation_id"`
	Title                string `json:"title"`
	Preview              string `json:"preview"`
	ProjectID            string `json:"project_id"`
	Status               string `json:"status"`
	NotFullyIdle         int    `json:"not_fully_idle"`
	Killed               int    `json:"killed"`
	StepCount            int    `json:"step_count"`
	WorkspaceURIs        string `json:"workspace_uris"`
	LastModifiedTime     string `json:"last_modified_time"`
	ParentConversationID string `json:"parent_conversation_id"`
	AgentName            string `json:"agent_name"`
}

type agyProjectActivityRow struct {
	ProjectID   string `json:"project_id"`
	RunningCnt  int    `json:"running_cnt"`
	RecentCnt   int    `json:"recent_cnt"`
	LastModTime string `json:"last_mod_time"`
}

type agyFTSRow struct {
	ConversationID string `json:"conversation_id"`
	ChunkIndex     int    `json:"chunk_index"`
	UserBody       string `json:"user_body"`
	AgentBody      string `json:"agent_body"`
}

type agyProjectFile struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	ProjectResources struct {
		Resources []struct {
			FolderURI string `json:"folderUri"`
			GitFolder *struct {
				FolderURI string `json:"folderUri"`
			} `json:"gitFolder"`
		} `json:"resources"`
	} `json:"projectResources"`
}

func findSQLiteBin() string {
	if _, err := os.Stat("/usr/bin/sqlite3"); err == nil {
		return "/usr/bin/sqlite3"
	}
	if p, err := exec.LookPath("sqlite3"); err == nil {
		return p
	}
	return ""
}

func agyDBPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity", "conversation_summaries.db")
}

// runSQLiteJSON executes a read-only SELECT against a WAL-mode SQLite DB safely.
// Avoids `sqlite3 -readonly` because SQLite returns SQLITE_CANTOPEN (14) on WAL-mode DBs
// whenever the `-shm` file is absent (e.g. after checkpoint/close). Uses busy timeout first,
// falling back to URI `?mode=ro&immutable=1` if the file or directory cannot be locked.
func runSQLiteJSON(ctx context.Context, sqliteBin, dbPath, query string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, sqliteBin, "-cmd", ".timeout 2000", "-json", dbPath, query).Output()
	if err == nil {
		return bytes.TrimSpace(out), nil
	}
	uri := "file:" + dbPath + "?mode=ro&immutable=1"
	out2, err2 := exec.CommandContext(ctx, sqliteBin, "-json", uri, query).Output()
	if err2 == nil {
		return bytes.TrimSpace(out2), nil
	}
	return nil, err
}

func decodeFileURI(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "file://") {
		if u, err := url.Parse(raw); err == nil && u.Path != "" {
			if dec, dErr := url.PathUnescape(u.Path); dErr == nil && dec != "" {
				return filepath.Clean(dec)
			}
			return filepath.Clean(u.Path)
		}
	}
	return filepath.Clean(raw)
}

func loadAntigravityProjectFiles() map[string]protocol.LocalProject {
	res := map[string]protocol.LocalProject{}
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".gemini", "config", "projects")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return res
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		var pf agyProjectFile
		if err := json.Unmarshal(raw, &pf); err != nil {
			continue
		}
		id := strings.TrimSpace(pf.ID)
		if id == "" {
			id = strings.TrimSuffix(e.Name(), ".json")
		}
		var paths []string
		seen := map[string]bool{}
		for _, r := range pf.ProjectResources.Resources {
			uri := strings.TrimSpace(r.FolderURI)
			if uri == "" && r.GitFolder != nil {
				uri = strings.TrimSpace(r.GitFolder.FolderURI)
			}
			p := decodeFileURI(uri)
			if p == "" || seen[p] {
				continue
			}
			if info, stErr := os.Stat(p); stErr == nil && info.IsDir() {
				seen[p] = true
				paths = append(paths, p)
			}
		}
		if len(paths) == 0 {
			continue
		}
		name := strings.TrimSpace(pf.Name)
		if name == "" {
			name = filepath.Base(paths[0])
		}
		res[id] = protocol.LocalProject{
			ID:     id,
			Name:   name,
			Path:   paths[0],
			Paths:  paths,
			Source: "antigravity",
		}
	}
	return res
}

// ScanLocalProjects returns configured Antigravity projects (sorted by real recent activity)
// plus any additional top-level project folders in sandboxRoot.
func ScanLocalProjects(sandboxRoot string) []protocol.LocalProject {
	projMap := loadAntigravityProjectFiles()

	// Enrich with activity stats from conversation_summaries.db
	if sqliteBin := findSQLiteBin(); sqliteBin != "" {
		dbPath := agyDBPath()
		if _, err := os.Stat(dbPath); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			q := `
SELECT project_id,
       SUM(CASE WHEN status = 'CASCADE_RUN_STATUS_RUNNING' OR not_fully_idle = 1 THEN 1 ELSE 0 END) AS running_cnt,
       SUM(CASE WHEN datetime(last_modified_time) >= datetime('now', '-7 days') THEN 1 ELSE 0 END) AS recent_cnt,
       MAX(last_modified_time) AS last_mod_time
FROM conversation_summaries
WHERE parent_conversation_id = '' AND project_id != '' AND project_id != 'default-cli-project'
GROUP BY project_id;`
			if out, err := runSQLiteJSON(ctx, sqliteBin, dbPath, q); err == nil && len(out) > 0 {
				var rows []agyProjectActivityRow
				if json.Unmarshal(out, &rows) == nil {
					for _, r := range rows {
						if p, ok := projMap[r.ProjectID]; ok {
							p.RunningCount = r.RunningCnt
							p.RecentCount = r.RecentCnt
							p.LastActiveAt = parseSQLiteTime(r.LastModTime)
							projMap[r.ProjectID] = p
						}
					}
				}
			}
		}
	}

	seenPaths := map[string]bool{}
	projects := make([]protocol.LocalProject, 0, len(projMap)+8)
	for _, p := range projMap {
		projects = append(projects, p)
		for _, path := range p.Paths {
			seenPaths[filepath.Clean(path)] = true
		}
	}

	// Include extra top-level repos under sandboxRoot that aren't already registered in Antigravity
	if strings.TrimSpace(sandboxRoot) != "" {
		if entries, err := os.ReadDir(sandboxRoot); err == nil {
			for _, e := range entries {
				if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
					continue
				}
				full := filepath.Clean(filepath.Join(sandboxRoot, e.Name()))
				if seenPaths[full] {
					continue
				}
				info, _ := e.Info()
				var mtime int64
				if info != nil {
					mtime = info.ModTime().Unix()
				}
				projects = append(projects, protocol.LocalProject{
					ID:           "sandbox:" + e.Name(),
					Name:         e.Name(),
					Path:         full,
					Paths:        []string{full},
					Source:       "sandbox",
					LastActiveAt: mtime,
				})
				seenPaths[full] = true
			}
		}
	}

	// Sort: Antigravity projects with running tasks first, then most recently active Antigravity projects, then sandbox repos
	sort.SliceStable(projects, func(i, j int) bool {
		if (projects[i].RunningCount > 0) != (projects[j].RunningCount > 0) {
			return projects[i].RunningCount > 0
		}
		if (projects[i].Source == "antigravity") != (projects[j].Source == "antigravity") {
			return projects[i].Source == "antigravity"
		}
		if projects[i].LastActiveAt != projects[j].LastActiveAt {
			return projects[i].LastActiveAt > projects[j].LastActiveAt
		}
		return strings.ToLower(projects[i].Name) < strings.ToLower(projects[j].Name)
	})
	if len(projects) > 40 {
		projects = projects[:40]
	}
	return projects
}

// ScanLocalAgents inspects local AI agent activity across Antigravity, Codex, and Claude Code
// (running sessions + recent 7-day history, sorted with running tasks first).
func ScanLocalAgents() ([]protocol.LocalAgentTask, int, int) {
	return scanLocalAgents(true)
}

// ScanLocalAgentBaseline omits transient hooks so cached snapshots can be overlaid again.
func ScanLocalAgentBaseline() ([]protocol.LocalAgentTask, int, int) {
	return scanLocalAgents(false)
}

func scanLocalAgents(withHooks bool) ([]protocol.LocalAgentTask, int, int) {
	var tasks []protocol.LocalAgentTask
	runningCount := 0
	todayCount := 0

	projMap := loadAntigravityProjectFiles()
	activeProcs := scanActiveAgentCLIProcs()

	// 1. Antigravity conversations (all running + recent 7 days)
	tasks = scanAgyAgentTasks(projMap)
	if withHooks {
		tasks = OverlayAgyHookTasks(tasks)
	}
	runningCount, todayCount = LocalAgentCounts(tasks, time.Now())

	// 2. Codex sessions (Desktop App + CLI via ~/.codex/state_5.sqlite & rollout JSONL + active CLI processes)
	codexTasks, codexRunning, codexToday := scanCodexSessions(projMap, activeProcs)
	tasks = append(tasks, codexTasks...)
	runningCount += codexRunning
	todayCount += codexToday

	// 3. Claude Code sessions (~/.claude/projects/*/*.jsonl + active CLI processes)
	claudeTasks, claudeRunning, claudeToday := scanClaudeSessions(projMap, activeProcs)
	tasks = append(tasks, claudeTasks...)
	runningCount += claudeRunning
	todayCount += claudeToday

	// 4. Muse Code sessions (~/.local/share/muse/sessions, ~/.muse/sessions + active CLI processes)
	museTasks, museRunning, museToday := scanMuseSessions(projMap, activeProcs)
	tasks = append(tasks, museTasks...)
	runningCount += museRunning
	todayCount += museToday

	ompTasks := scanOMPSessions(ompSessionsDir(), projMap, time.Now())
	ompRunning, ompToday := LocalAgentCounts(ompTasks, time.Now())
	tasks = append(tasks, ompTasks...)
	runningCount += ompRunning
	todayCount += ompToday

	relations := newLocalAgentRelationSources(projMap, activeProcs)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	tasks = relations.resolve(ctx, tasks, scanScratchDelegations(relations.brainDir, ""))
	tasks = capLocalAgentTasks(tasks)

	return tasks, runningCount, todayCount
}

func agyCLIDBPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".gemini", "antigravity-cli", "conversation_summaries.db")
}

func scanAgyAgentTasks(projects map[string]protocol.LocalProject) []protocol.LocalAgentTask {
	var tasks []protocol.LocalAgentTask
	seen := make(map[string]bool)
	for _, dbPath := range []string{agyDBPath(), agyCLIDBPath()} {
		if _, err := os.Stat(dbPath); err != nil {
			continue
		}
		found, _, _ := scanAntigravityDB(dbPath, projects)
		for _, task := range found {
			if !seen[task.ID] {
				tasks = append(tasks, task)
				seen[task.ID] = true
			}
		}
	}
	return tasks
}

func OverlayAgyHookTasks(tasks []protocol.LocalAgentTask) []protocol.LocalAgentTask {
	return agyHooks.overlay(tasks, time.Now())
}

func LocalAgentCounts(tasks []protocol.LocalAgentTask, now time.Time) (running, today int) {
	for _, task := range tasks {
		if task.Status == "running" {
			running++
		}
		if task.Status == "running" || (task.UpdatedAt > 0 && now.Unix()-task.UpdatedAt <= 86400) {
			today++
		}
	}
	return
}

func applyLocalAgentBlocker(t *protocol.LocalAgentTask, b protocol.BlockerState) {
	if t == nil || !b.IsBlocked {
		return
	}
	t.Blocked = true
	t.IsBlocked = true
	t.BlockedType = b.BlockedType
	t.BlockedPriority = b.BlockedPriority
	t.BlockedReason = b.BlockedReason
	t.ActionRequired = b.ActionRequired
	t.BlockedSince = b.BlockedSince
	t.WaitingOn = protocol.WaitingOnForBlockedType(b.BlockedType)
}

func applyAgyDetailBlocker(resp *protocol.AgyConvDetailRespPayload, b protocol.BlockerState) {
	if resp == nil || !b.IsBlocked {
		return
	}
	resp.IsBlocked = true
	resp.BlockedType = b.BlockedType
	resp.BlockedPriority = b.BlockedPriority
	resp.BlockedReason = b.BlockedReason
	resp.ActionRequired = b.ActionRequired
	resp.BlockedSince = b.BlockedSince
}

func scanAntigravityDB(dbPath string, projMap map[string]protocol.LocalProject) ([]protocol.LocalAgentTask, int, int) {
	sqliteBin := findSQLiteBin()
	if sqliteBin == "" {
		return nil, 0, 0
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()

	isCLI := dbPath == agyCLIDBPath()
	recentFilter := "AND NOT (project_id = 'default-cli-project' AND step_count <= 4)"
	if isCLI {
		recentFilter = ""
	}
	sqlQuery := `
SELECT conversation_id, title, preview, project_id, status, not_fully_idle, step_count, workspace_uris, last_modified_time
FROM conversation_summaries
WHERE parent_conversation_id = ''
  AND killed = 0
  AND (
    status = 'CASCADE_RUN_STATUS_RUNNING'
    OR not_fully_idle = 1
    OR (
      datetime(last_modified_time) >= datetime('now', '-7 days')
      ` + recentFilter + `
    )
  )
ORDER BY CASE WHEN status = 'CASCADE_RUN_STATUS_RUNNING' OR not_fully_idle = 1 THEN 0 ELSE 1 END,
         last_modified_time DESC
LIMIT 25;`

	var rows []agySummaryRow
	if out, err := runSQLiteJSON(ctx, sqliteBin, dbPath, sqlQuery); err == nil && len(out) > 0 {
		if json.Unmarshal(out, &rows) != nil {
			rows = nil
		}
	}
	rows = append(rows, recentAntigravitySubagents(ctx, sqliteBin, dbPath)...)

	// Batch fetch latest FTS progress snippets for top 15 conversations
	convIDs := make([]string, 0, 15)
	for i, r := range rows {
		if i >= 15 {
			break
		}
		if isSafeConvID(r.ConversationID) {
			convIDs = append(convIDs, "'"+r.ConversationID+"'")
		}
	}
	latestSnippets := map[string]string{}
	if len(convIDs) > 0 {
		ftsQ := fmt.Sprintf(`
SELECT f.conversation_id, f.chunk_index, substr(f.user_body, 1, 260) AS user_body, substr(f.agent_body, 1, 360) AS agent_body
FROM conversations_fts f
JOIN (
  SELECT conversation_id, MAX(chunk_index) AS max_idx
  FROM conversations_fts
  WHERE conversation_id IN (%s)
  GROUP BY conversation_id
) m ON f.conversation_id = m.conversation_id AND f.chunk_index = m.max_idx;`, strings.Join(convIDs, ","))
		if ftsOut, fErr := runSQLiteJSON(ctx, sqliteBin, dbPath, ftsQ); fErr == nil && len(ftsOut) > 0 {
			var fRows []agyFTSRow
			if json.Unmarshal(ftsOut, &fRows) == nil {
				for _, fr := range fRows {
					ag := cleanCompactText(fr.AgentBody, 140)
					us := cleanCompactText(fr.UserBody, 90)
					if ag != "" {
						latestSnippets[fr.ConversationID] = ag
					} else if us != "" {
						latestSnippets[fr.ConversationID] = "用户：" + us
					}
				}
			}
		}
	}

	now := time.Now().Unix()
	result := make([]protocol.LocalAgentTask, 0, len(rows))
	runningCount := 0
	todayCount := 0
	for i, r := range rows {
		isRunning := r.Status == "CASCADE_RUN_STATUS_RUNNING" || r.NotFullyIdle != 0
		if isRunning {
			runningCount++
		}
		updatedAt := parseSQLiteTime(r.LastModifiedTime)
		if isRunning || (updatedAt > 0 && now-updatedAt <= 86400) {
			todayCount++
		}

		summary := latestSnippets[r.ConversationID]
		var probe agyTranscriptProbe
		isRecent24h := updatedAt > 0 && now-updatedAt <= 86400
		if isRunning || r.ParentConversationID != "" || (isRecent24h && i < 20) || (summary == "" && i < 15) {
			probe = probeAntigravityTranscript(r.ConversationID)
			if probe.Summary != "" {
				summary = probe.Summary
			}
		}
		task := buildProbedAntigravityTask(r, projMap, summary, probe, now)
		if isCLI {
			task.Transport = "cli"
		} else {
			task.Transport = "desktop"
		}
		result = append(result, task)
	}
	return result, runningCount, todayCount
}

func buildProbedAntigravityTask(r agySummaryRow, projMap map[string]protocol.LocalProject, summary string, probe agyTranscriptProbe, now int64) protocol.LocalAgentTask {
	task := buildLocalAgentTaskFromRow(r, projMap, summary)
	lastAct := probe.LastActivityAt
	if lastAct <= 0 {
		lastAct = task.UpdatedAt
	}
	blocker := protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent:                  "antigravity",
		Status:                 task.Status,
		NowUnix:                now,
		UpdatedAt:              task.UpdatedAt,
		LastActivityAt:         lastAct,
		HasPendingAskQuestion:  probe.HasPendingAskQuestion,
		PendingQuestionText:    probe.PendingQuestionText,
		HasPendingPlanFeedback: probe.HasPendingPlanFeedback,
		IsScheduledAutomation:  protocol.IsScheduledAutomationTitle(r.Title, r.Preview, summary),
		PendingPlanSummary:     probe.PendingPlanSummary,
		UnresolvedError:        probe.UnresolvedError,
		ConsecutiveErrors:      probe.ConsecutiveErrors,
		LastAgentReply:         probe.LastAgentReply,
		Summary:                task.Summary,
	})
	applyLocalAgentBlocker(&task, blocker)
	if probe.HasPendingAskQuestion && len(probe.PendingQuestions) > 0 {
		task.PendingQuestions = probe.PendingQuestions
	}
	return task
}

func buildLocalAgentTaskFromRow(r agySummaryRow, projMap map[string]protocol.LocalProject, transcriptSummary string) protocol.LocalAgentTask {
	isRunning := r.Status == "CASCADE_RUN_STATUS_RUNNING" || r.NotFullyIdle != 0
	st := "idle"
	if r.Killed != 0 {
		st = "ended"
	} else if isRunning {
		st = "running"
	}
	updatedAt := parseSQLiteTime(r.LastModifiedTime)

	projName := ""
	projPath := extractFirstWorkspacePath(r.WorkspaceURIs)
	if p, ok := projMap[r.ProjectID]; ok {
		projName = p.Name
		if projPath == "" {
			projPath = p.Path
		}
	}
	if projName == "" {
		projName = extractProjectName(r.WorkspaceURIs)
	}

	cleaned := protocol.CleanTaskTitle(r.Title, r.Preview, projName, projPath)
	if projName == "" && cleaned.ExtractedProject != "" {
		projName = cleaned.ExtractedProject
	}
	if projPath == "" && cleaned.ExtractedPath != "" {
		projPath = cleaned.ExtractedPath
	}

	rawTitle := strings.TrimSpace(r.Title)
	if rawTitle == "" {
		rawTitle = cleanCompactText(r.Preview, 120)
	}
	if rawTitle == cleaned.CleanTitle {
		rawTitle = ""
	}

	rawSummary := strings.TrimSpace(transcriptSummary)
	if rawSummary == "" {
		rawSummary = strings.TrimSpace(r.Preview)
	}
	summary := protocol.CleanTaskSummary(rawSummary, cleaned.CleanTitle, projName, projPath, 120)

	task := protocol.LocalAgentTask{
		ID:          r.ConversationID,
		Agent:       "antigravity",
		Title:       cleaned.CleanTitle,
		CleanTitle:  cleaned.CleanTitle,
		RawTitle:    rawTitle,
		Project:     projName,
		ProjectID:   r.ProjectID,
		ProjectPath: projPath,
		Summary:     summary,
		Status:      st,
		StepCount:   r.StepCount,
		UpdatedAt:   updatedAt,
	}
	if parentID := strings.TrimSpace(r.ParentConversationID); isSafeConvID(parentID) {
		agentRelation{parentID, "antigravity", "subagent", strings.TrimSpace(r.AgentName)}.apply(&task)
	}
	return task
}

// GetAntigravityConversationDetail reads detailed metadata and latest user/agent turns for one conversation.
func GetAntigravityConversationDetail(convID string) protocol.AgyConvDetailRespPayload {
	return GetAntigravityConversationDetailPaged(protocol.AgyConvDetailReqPayload{
		ConversationID: convID,
	})
}

// GetAntigravityConversationDetailPaged reads detailed metadata, windowed dialogue turns,
// and full-session milestones for one Antigravity/Codex/Claude conversation.
func GetAntigravityConversationDetailPaged(req protocol.AgyConvDetailReqPayload) protocol.AgyConvDetailRespPayload {
	resp := getLocalAgentConversationDetailPaged(req)
	if resp.Error == "" {
		enrichLocalAgentDetail(&resp)
	}
	return resp
}

func getLocalAgentConversationDetailPaged(req protocol.AgyConvDetailReqPayload) protocol.AgyConvDetailRespPayload {
	convID := strings.TrimSpace(req.ConversationID)
	if !isSafeConvID(convID) {
		return protocol.AgyConvDetailRespPayload{ConversationID: convID, Error: "invalid conversation_id"}
	}
	if strings.HasPrefix(convID, "codex_") {
		return getCodexConversationDetailPaged(strings.TrimPrefix(convID, "codex_"), req)
	}
	if strings.HasPrefix(convID, "claude_") {
		return getClaudeConversationDetailPaged(strings.TrimPrefix(convID, "claude_"), req)
	}
	if strings.HasPrefix(convID, protocol.OMPConversationPrefix) {
		return getOMPConversationDetail(ompSessionsDir(), req, loadAntigravityProjectFiles())
	}
	if strings.HasPrefix(convID, "muse_") {
		return getMuseConversationDetailPaged(strings.TrimPrefix(convID, "muse_"), req)
	}
	if strings.HasPrefix(convID, "cli_") {
		agent := "cli"
		title := "终端 CLI 实时会话"
		if strings.HasPrefix(convID, "cli_codex_") {
			agent = "codex"
			title = "Codex CLI 实时会话"
		} else if strings.HasPrefix(convID, "cli_claude_") {
			agent = "claude"
			title = "Claude Code CLI 实时会话"
		} else if strings.HasPrefix(convID, "cli_muse_") {
			agent = "muse"
			title = "Muse Code CLI 实时会话"
		}
		return protocol.AgyConvDetailRespPayload{
			ConversationID: convID,
			Agent:          agent,
			Title:          title,
			Status:         "running",
			Turns: []protocol.AgyConvTurn{
				{Role: "agent", Text: "该会话为本机终端中运行的交互式 CLI 进程，暂不支持读取历史对话正文。如需直接查看终端画面，请点右上角「远程控机」。"},
			},
		}
	}
	sqliteBin := findSQLiteBin()
	if sqliteBin == "" {
		return protocol.AgyConvDetailRespPayload{ConversationID: convID, Error: "sqlite3 unavailable"}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	metaQ := fmt.Sprintf(`
SELECT conversation_id, title, preview, project_id, status, not_fully_idle, killed, step_count, workspace_uris, last_modified_time
FROM conversation_summaries
WHERE conversation_id = '%s'
LIMIT 1;`, convID)
	var metaRows []agySummaryRow
	var dbPath string
	for _, candidate := range []string{agyDBPath(), agyCLIDBPath()} {
		if _, err := os.Stat(candidate); err != nil {
			continue
		}
		// Each store gets a bounded lookup, including when the other store is locked.
		queryCtx, queryCancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
		metaOut, err := runSQLiteJSON(queryCtx, sqliteBin, candidate, metaQ)
		queryCancel()
		if err == nil && json.Unmarshal(metaOut, &metaRows) == nil && len(metaRows) > 0 {
			dbPath = candidate
			break
		}
		metaRows = nil
	}
	if len(metaRows) == 0 {
		return protocol.AgyConvDetailRespPayload{ConversationID: convID, Error: "conversation not found"}
	}
	m := metaRows[0]
	projMap := loadAntigravityProjectFiles()
	projName := ""
	projPath := extractFirstWorkspacePath(m.WorkspaceURIs)
	if p, ok := projMap[m.ProjectID]; ok {
		projName = p.Name
		if projPath == "" {
			projPath = p.Path
		}
	}
	if projName == "" {
		projName = extractProjectName(m.WorkspaceURIs)
	}
	cleaned := protocol.CleanTaskTitle(m.Title, m.Preview, projName, projPath)
	if projName == "" && cleaned.ExtractedProject != "" {
		projName = cleaned.ExtractedProject
	}
	if projPath == "" && cleaned.ExtractedPath != "" {
		projPath = cleaned.ExtractedPath
	}
	rawTitle := strings.TrimSpace(m.Title)
	if rawTitle == "" {
		rawTitle = cleanCompactText(m.Preview, 120)
	}
	if rawTitle == cleaned.CleanTitle {
		rawTitle = ""
	}
	st := "idle"
	if m.Killed != 0 {
		st = "ended"
	} else if m.Status == "CASCADE_RUN_STATUS_RUNNING" || m.NotFullyIdle != 0 {
		st = "running"
	}

	resp := protocol.AgyConvDetailRespPayload{
		ConversationID: m.ConversationID,
		Agent:          "antigravity",
		Title:          cleaned.CleanTitle,
		CleanTitle:     cleaned.CleanTitle,
		RawTitle:       rawTitle,
		Project:        projName,
		ProjectID:      m.ProjectID,
		ProjectPath:    projPath,
		Status:         st,
		Killed:         m.Killed != 0,
		StepCount:      m.StepCount,
		UpdatedAt:      parseSQLiteTime(m.LastModifiedTime),
	}

	// Primary: parse real turn-by-turn IDE transcript.jsonl (exact individual user/agent messages + tool activity + checkpoint)
	probe := probeAntigravityTranscript(convID)
	lastAct := probe.LastActivityAt
	if lastAct <= 0 {
		lastAct = resp.UpdatedAt
	}
	applyAgyDetailBlocker(&resp, protocol.EvaluateLocalAgentBlocker(protocol.LocalAgentBlockerInput{
		Agent:                  "antigravity",
		Status:                 resp.Status,
		NowUnix:                time.Now().Unix(),
		UpdatedAt:              resp.UpdatedAt,
		LastActivityAt:         lastAct,
		HasPendingAskQuestion:  probe.HasPendingAskQuestion,
		PendingQuestionText:    probe.PendingQuestionText,
		HasPendingPlanFeedback: probe.HasPendingPlanFeedback,
		PendingPlanSummary:     probe.PendingPlanSummary,
		UnresolvedError:        probe.UnresolvedError,
		ConsecutiveErrors:      probe.ConsecutiveErrors,
		LastAgentReply:         probe.LastAgentReply,
		Summary:                probe.Summary,
	}))
	if probe.HasPendingAskQuestion && len(probe.PendingQuestions) > 0 {
		resp.PendingQuestions = probe.PendingQuestions
	}
	if allTurns, ckpt, ok := parseAntigravityTranscriptAll(convID); ok && len(allTurns) > 0 {
		winTurns, total, winOff, hasMore, milestones := windowAndIndexTurns(allTurns, req, st == "running")
		resp.Turns = winTurns
		resp.TotalTurns = total
		resp.WindowOffset = winOff
		resp.HasMore = hasMore
		resp.Milestones = milestones
		resp.CheckpointText = ckpt
		return resp
	}

	// Fallback: pull latest 4 chunks from conversations_fts in chronological order
	ftsQ := fmt.Sprintf(`
SELECT conversation_id, chunk_index, user_body, agent_body
FROM conversations_fts
WHERE conversation_id = '%s'
ORDER BY chunk_index DESC
LIMIT 4;`, convID)
	if ftsOut, fErr := runSQLiteJSON(ctx, sqliteBin, dbPath, ftsQ); fErr == nil && len(ftsOut) > 0 {
		var chunks []agyFTSRow
		if json.Unmarshal(ftsOut, &chunks) == nil {
			for i, j := 0, len(chunks)-1; i < j; i, j = i+1, j-1 {
				chunks[i], chunks[j] = chunks[j], chunks[i]
			}
			for _, ch := range chunks {
				if u := cleanMultiLineText(ch.UserBody, 500); u != "" {
					resp.Turns = append(resp.Turns, protocol.AgyConvTurn{Role: "user", Text: u})
				}
				if a := cleanMultiLineText(ch.AgentBody, 800); a != "" {
					resp.Turns = append(resp.Turns, protocol.AgyConvTurn{Role: "agent", Text: a})
				}
			}
		}
	}
	if len(resp.Turns) > 8 {
		resp.Turns = resp.Turns[len(resp.Turns)-8:]
	}
	resp.TotalTurns = len(resp.Turns)
	return resp
}

type transcriptToolCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

type transcriptStep struct {
	StepIndex int                  `json:"step_index"`
	Source    string               `json:"source"`
	Type      string               `json:"type"`
	Status    string               `json:"status"`
	CreatedAt string               `json:"created_at"`
	Content   string               `json:"content"`
	Error     string               `json:"error"`
	ToolCalls []transcriptToolCall `json:"tool_calls"`
}

type agyTranscriptProbe struct {
	Summary                string
	LastAgentReply         string
	LastActivityAt         int64
	LastStepIndex          int
	HasPendingAskQuestion  bool
	PendingQuestionText    string
	PendingQuestions       []protocol.PendingQuestion
	HasPendingPlanFeedback bool
	PendingPlanSummary     string
	UnresolvedError        string
	ConsecutiveErrors      int
}

func findAntigravityTranscriptPath(convID string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(home, ".gemini", "antigravity", "brain", convID, ".system_generated", "logs", "transcript.jsonl"),
		filepath.Join(home, ".gemini", "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript.jsonl"),
	}
	for _, p := range candidates {
		for _, candidate := range []string{p, filepath.Join(filepath.Dir(p), "transcript_full.jsonl")} {
			if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

func parseAntigravityTranscript(convID string) ([]protocol.AgyConvTurn, int, string, bool) {
	allTurns, ckpt, ok := parseAntigravityTranscriptAll(convID)
	if !ok || len(allTurns) == 0 {
		return nil, 0, ckpt, false
	}
	total := len(allTurns)
	if len(allTurns) > 120 {
		allTurns = allTurns[len(allTurns)-120:]
	}
	return allTurns, total, ckpt, true
}

// RecentAgyConversationContext returns a bounded text excerpt for session recovery.
func RecentAgyConversationContext(id string) string {
	if !isSafeConvID(id) {
		return ""
	}
	turns, _, _ := parseAntigravityTranscriptAll(id)
	var lines []string
	for i := len(turns) - 1; i >= 0 && len(lines) < 6; i-- {
		turn := turns[i]
		if (turn.Role != "user" && turn.Role != "agent") || strings.TrimSpace(turn.Text) == "" {
			continue
		}
		runes := []rune(strings.TrimSpace(turn.Text))
		if len(runes) > 500 {
			runes = append(runes[:500], '…')
		}
		lines = append(lines, turn.Role+"： "+string(runes))
	}
	if len(lines) == 0 {
		return ""
	}
	for left, right := 0, len(lines)-1; left < right; left, right = left+1, right-1 {
		lines[left], lines[right] = lines[right], lines[left]
	}
	return "[Antigravity 最近会话摘录，仅供恢复上下文]\n" + strings.Join(lines, "\n")
}

func parseAntigravityTranscriptAll(convID string) ([]protocol.AgyConvTurn, string, bool) {
	p := findAntigravityTranscriptPath(convID)
	if p == "" {
		return nil, "", false
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, "", false
	}
	defer f.Close()

	var (
		allTurns      []protocol.AgyConvTurn
		checkpoint    string
		pendingTools  = map[string]int{}
		toolOrder     []string
		recentActions []string
		lastFocus     string
		lastToolStep  int
		lastToolTS    int64
		pendingErr    bool
		pendingAppr   bool
	)

	addTool := func(label string) {
		if label == "" {
			return
		}
		if _, exists := pendingTools[label]; !exists {
			toolOrder = append(toolOrder, label)
		}
		pendingTools[label]++
	}
	addAction := func(desc string) {
		desc = strings.TrimSpace(desc)
		if desc == "" {
			return
		}
		if len(recentActions) > 0 && recentActions[len(recentActions)-1] == desc {
			return
		}
		recentActions = append(recentActions, desc)
		if len(recentActions) > 5 {
			recentActions = recentActions[len(recentActions)-5:]
		}
	}
	flushTools := func() []string {
		if len(toolOrder) == 0 {
			return nil
		}
		out := make([]string, 0, len(toolOrder))
		for _, k := range toolOrder {
			if cnt := pendingTools[k]; cnt > 1 {
				out = append(out, fmt.Sprintf("%s ×%d", k, cnt))
			} else {
				out = append(out, k)
			}
		}
		pendingTools = map[string]int{}
		toolOrder = nil
		recentActions = nil
		return out
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 128*1024), 8*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var st transcriptStep
		if err := json.Unmarshal(line, &st); err != nil {
			continue
		}
		ts := parseSQLiteTime(st.CreatedAt)

		switch {
		case st.Type == "CHECKPOINT" && strings.TrimSpace(st.Content) != "":
			checkpoint = cleanMultiLineText(st.Content, 2400)

		case st.Type == "USER_INPUT" && (st.Source == "USER_EXPLICIT" || st.Source == "USER"):
			// If previous agent turn only executed tools without a final message, emit it before next user input
			if len(toolOrder) > 0 {
				txt := lastFocus
				if txt == "" {
					txt = "已完成工具调用与排查步骤"
				}
				allTurns = append(allTurns, protocol.AgyConvTurn{
					Role:       "agent",
					Text:       txt,
					StepIndex:  lastToolStep,
					Timestamp:  lastToolTS,
					Tools:      flushTools(),
					Focus:      lastFocus,
					HasError:   pendingErr,
					IsApproval: pendingAppr,
				})
				lastFocus = ""
				pendingErr = false
				pendingAppr = false
			}
			userText := extractCleanUserRequest(st.Content)
			if userText != "" {
				allTurns = append(allTurns, protocol.AgyConvTurn{
					Role:      "user",
					Text:      cleanMultiLineText(userText, 1200),
					StepIndex: st.StepIndex,
					Timestamp: ts,
					Kind:      "user",
				})
			}

		case st.Type == "PLANNER_RESPONSE" && st.Source == "MODEL":
			if strings.TrimSpace(st.Error) != "" || strings.EqualFold(strings.TrimSpace(st.Status), "ERROR") {
				pendingErr = true
			}
			for _, tc := range st.ToolCalls {
				if tc.Name == "update_focus" {
					if rawF, ok := tc.Args["focus"]; ok {
						fs := strings.Trim(strings.TrimSpace(fmt.Sprint(rawF)), "\"'")
						if fs != "" && fs != "<nil>" {
							lastFocus = fs
						}
					}
					continue
				}
				if tc.Name == "update_steps" {
					continue
				}
				if tc.Name == "ask_question" {
					pendingAppr = true
					qs := protocol.ParsePendingQuestionsFromArgs(tc.Args)
					if len(qs) > 0 {
						var qLines []string
						for qi, q := range qs {
							qLines = append(qLines, fmt.Sprintf("问题 %d：%s", qi+1, q.Question))
						}
						addAction("等待决策 — " + strings.Join(qLines, " | "))
					}
				}
				if tc.Name == "notify_user" {
					if blk, ok := tc.Args["BlockedOnUser"].(bool); ok && blk {
						pendingAppr = true
					}
				}
				if label := friendlyToolLabel(tc.Name); label != "" {
					addTool(label)
					if detail := summarizeToolCallAction(tc); detail != "" {
						addAction(detail)
					}
					lastToolStep = st.StepIndex
					lastToolTS = ts
				}
			}
			reply := strings.TrimSpace(st.Content)
			if reply != "" {
				allTurns = append(allTurns, protocol.AgyConvTurn{
					Role:       "agent",
					Text:       cleanMultiLineText(reply, 1600),
					StepIndex:  st.StepIndex,
					Timestamp:  ts,
					Tools:      flushTools(),
					Focus:      lastFocus,
					HasError:   pendingErr,
					IsApproval: pendingAppr,
				})
				lastFocus = ""
				pendingErr = false
				pendingAppr = false
			}
		case strings.TrimSpace(st.Error) != "":
			pendingErr = true
			allTurns = append(allTurns, protocol.AgyConvTurn{
				Role:      "system",
				Text:      "执行异常: " + cleanMultiLineText(st.Error, 600),
				StepIndex: st.StepIndex,
				Timestamp: ts,
				Kind:      "error",
				HasError:  true,
			})
		}
	}

	// Trailing live tool activity (e.g. conversation is actively running right now)
	if len(toolOrder) > 0 || lastFocus != "" || len(recentActions) > 0 {
		var liveLines []string
		if lastFocus != "" {
			liveLines = append(liveLines, "当前状态："+lastFocus)
		}
		if len(recentActions) > 0 {
			for _, act := range recentActions {
				liveLines = append(liveLines, "• "+act)
			}
		}
		txt := strings.Join(liveLines, "\n")
		if txt == "" {
			txt = "正在实时执行中…"
		}
		allTurns = append(allTurns, protocol.AgyConvTurn{
			Role:       "agent",
			Text:       txt,
			StepIndex:  lastToolStep,
			Timestamp:  lastToolTS,
			Tools:      flushTools(),
			Focus:      lastFocus,
			HasError:   pendingErr,
			IsApproval: pendingAppr,
		})
	}

	if len(allTurns) == 0 {
		return nil, checkpoint, false
	}
	return allTurns, checkpoint, true
}

func classifyTurnMilestone(t protocol.AgyConvTurn, idx, total int, isRunning bool) protocol.AgyConvTurn {
	if t.Kind != "" {
		return t
	}
	if t.Role == "user" {
		t.Kind = "user"
		return t
	}
	low := strings.ToLower(t.Text)
	if t.HasError || strings.Contains(low, "执行失败") || strings.Contains(low, "执行异常") ||
		strings.Contains(low, "traceback") || strings.Contains(low, "panic:") ||
		strings.Contains(low, "command exited with code 1") || strings.Contains(low, "exit status ") {
		t.Kind = "error"
		t.HasError = true
		return t
	}
	if t.IsApproval || strings.Contains(low, "等待审批") || strings.Contains(low, "请确认") || strings.Contains(low, "是否继续") {
		t.Kind = "approval"
		t.IsApproval = true
		return t
	}
	if idx == total-1 && !isRunning && t.Role == "agent" {
		t.Kind = "done"
		t.IsCompletion = true
		return t
	}
	if len(t.Tools) > 0 && len([]rune(strings.TrimSpace(t.Text))) < 140 {
		t.Kind = "tool"
		return t
	}
	t.Kind = "agent"
	return t
}

func windowAndIndexTurns(all []protocol.AgyConvTurn, req protocol.AgyConvDetailReqPayload, isRunning bool) ([]protocol.AgyConvTurn, int, int, bool, []protocol.AgyConvMilestone) {
	total := len(all)
	if total == 0 {
		return nil, 0, 0, false, nil
	}
	classified := make([]protocol.AgyConvTurn, total)
	for i := 0; i < total; i++ {
		classified[i] = classifyTurnMilestone(all[i], i, total, isRunning)
	}

	// Build compact full-conversation milestone index
	milestones := make([]protocol.AgyConvMilestone, 0, minInt(total, 240))
	stride := 1
	if total > 240 {
		stride = (total + 179) / 180
	}
	for i, t := range classified {
		isKey := t.Kind == "user" || t.Kind == "error" || t.Kind == "approval" || t.Kind == "done"
		if !isKey && stride > 1 && i%stride != 0 {
			continue
		}
		lbl := cleanCompactText(t.Text, 56)
		if lbl == "" && len(t.Tools) > 0 {
			lbl = strings.Join(t.Tools, " · ")
		}
		if lbl == "" {
			lbl = "步骤消息"
		}
		milestones = append(milestones, protocol.AgyConvMilestone{
			TurnIndex: i,
			StepIndex: t.StepIndex,
			Kind:      t.Kind,
			Label:     lbl,
			Timestamp: t.Timestamp,
		})
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 120
	}
	if limit > 500 {
		limit = 500
	}
	var start, end int
	if req.FromStart || req.Offset > 0 {
		start = req.Offset
		if start < 0 {
			start = 0
		}
		if start > total {
			start = total
		}
		end = start + limit
		if end > total {
			end = total
		}
	} else {
		end = total
		start = total - limit
		if start < 0 {
			start = 0
		}
	}
	win := make([]protocol.AgyConvTurn, end-start)
	copy(win, classified[start:end])
	hasMore := start > 0
	return win, total, start, hasMore, milestones
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func extractCleanUserRequest(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "<CONTEXT_SUMMARY>") {
		return ""
	}
	if start := strings.Index(s, "<USER_REQUEST>"); start >= 0 {
		s = s[start+len("<USER_REQUEST>"):]
		if end := strings.Index(s, "</USER_REQUEST>"); end >= 0 {
			s = s[:end]
		}
	} else if meta := strings.Index(s, "<ADDITIONAL_METADATA>"); meta >= 0 {
		s = s[:meta]
	}
	s = strings.TrimSpace(s)
	// Skip pure system/notification injections
	if strings.HasPrefix(s, "The following is a <SYSTEM_MESSAGE>") {
		return ""
	}
	return s
}

func summarizeToolCallAction(tc transcriptToolCall) string {
	n := strings.ToLower(strings.TrimSpace(tc.Name))
	argStr := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := tc.Args[k]; ok {
				s := strings.Trim(strings.TrimSpace(fmt.Sprint(v)), "\"'")
				if s != "" && s != "<nil>" {
					return s
				}
			}
		}
		return ""
	}
	switch {
	case n == "run_command":
		if sum := argStr("toolSummary"); sum != "" {
			return "执行：" + sum
		}
		if cmd := argStr("CommandLine"); cmd != "" {
			return "执行：" + cleanCompactText(cmd, 44)
		}
	case n == "edit_file" || n == "write_file" || n == "replace_file_content" || n == "multi_replace_file_content":
		if p := argStr("Path", "TargetFile"); p != "" {
			return "修改：" + filepath.Base(p)
		}
	case n == "read_file" || n == "view_file":
		if p := argStr("Path", "AbsolutePath"); p != "" {
			return "查看：" + filepath.Base(p)
		}
	case n == "search_web":
		if q := argStr("query"); q != "" {
			return "搜索：" + cleanCompactText(q, 36)
		}
	}
	return ""
}

func extractAskQuestions(args map[string]any) []protocol.PendingQuestion {
	return protocol.ParsePendingQuestionsFromArgs(args)
}

func extractAskQuestionText(args map[string]any) string {
	return protocol.SummarizePendingQuestions(protocol.ParsePendingQuestionsFromArgs(args))
}

func extractPlanFeedbackSummary(args map[string]any) (bool, string) {
	rawMeta, ok := args["ArtifactMetadata"]
	if !ok || rawMeta == nil {
		return false, ""
	}
	meta, ok := rawMeta.(map[string]any)
	if !ok {
		return false, ""
	}
	reqFB, _ := meta["RequestFeedback"].(bool)
	if !reqFB {
		return false, ""
	}
	summary, _ := meta["Summary"].(string)
	return true, strings.TrimSpace(summary)
}

// probeAntigravityTranscript inspects the tail of a conversation's transcript.jsonl to extract
// both live progress summary and structured blocker signals (ask_question, plan RequestFeedback,
// unresolved trailing errors, last agent reply, and last activity timestamp).
func probeAntigravityTranscript(convID string) agyTranscriptProbe {
	if !isSafeConvID(convID) {
		return agyTranscriptProbe{}
	}
	p := findAntigravityTranscriptPath(convID)
	if p == "" {
		return agyTranscriptProbe{}
	}
	return probeAntigravityTranscriptFile(p)
}

func probeAntigravityTranscriptFile(p string) agyTranscriptProbe {
	var out agyTranscriptProbe
	f, err := os.Open(p)
	if err != nil {
		return out
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil {
		out.LastActivityAt = st.ModTime().Unix()
		if st.Size() > 64*1024 {
			_, _ = f.Seek(st.Size()-64*1024, io.SeekStart)
		}
	}
	raw, err := io.ReadAll(f)
	if err != nil || len(raw) == 0 {
		return out
	}
	lines := strings.Split(string(raw), "\n")
	lastFocus := ""
	lastAction := ""
	lastReplyCompact := ""

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var st transcriptStep
		if json.Unmarshal([]byte(line), &st) != nil {
			continue
		}
		if ts := parseSQLiteTime(st.CreatedAt); ts > out.LastActivityAt {
			out.LastActivityAt = ts
		}
		if st.StepIndex > out.LastStepIndex {
			out.LastStepIndex = st.StepIndex
		}

		switch {
		case st.Type == "USER_INPUT" && (st.Source == "USER_EXPLICIT" || st.Source == "USER"):
			out.HasPendingAskQuestion = false
			out.PendingQuestionText = ""
			out.PendingQuestions = nil
			out.HasPendingPlanFeedback = false
			out.PendingPlanSummary = ""
			out.UnresolvedError = ""
			out.ConsecutiveErrors = 0
			out.LastAgentReply = ""

		case st.Type == "GENERIC":
			// Antigravity writes a GENERIC tool-result step (e.g. "A1: ...") as soon as the user
			// submits or dismisses the interactive ask_question widget.
			if out.HasPendingAskQuestion {
				out.HasPendingAskQuestion = false
				out.PendingQuestionText = ""
				out.PendingQuestions = nil
			}

		case st.Type == "ERROR_MESSAGE" || strings.EqualFold(st.Status, "ERROR"):
			errMsg := strings.TrimSpace(st.Error)
			if errMsg == "" {
				errMsg = strings.TrimSpace(st.Content)
			}
			if errMsg != "" {
				out.UnresolvedError = errMsg
				out.ConsecutiveErrors++
			}

		case st.Type == "PLANNER_RESPONSE" && st.Source == "MODEL":
			out.UnresolvedError = ""
			out.ConsecutiveErrors = 0
			calledAskInStep := false
			for _, tc := range st.ToolCalls {
				lowerName := strings.ToLower(strings.TrimSpace(tc.Name))
				switch lowerName {
				case "update_focus":
					if v, ok := tc.Args["focus"]; ok {
						fs := strings.Trim(strings.TrimSpace(fmt.Sprint(v)), "\"'")
						if fs != "" && fs != "<nil>" {
							lastFocus = fs
						}
					}
				case "ask_question":
					calledAskInStep = true
					qs := extractAskQuestions(tc.Args)
					out.HasPendingAskQuestion = true
					out.PendingQuestions = qs
					out.PendingQuestionText = protocol.SummarizePendingQuestions(qs)
					if out.PendingQuestionText != "" {
						lastAction = "等待你决策：" + cleanCompactText(out.PendingQuestionText, 64)
					} else {
						lastAction = "等待用户回答问题"
					}
				case "write_file", "edit_file":
					if reqFB, sum := extractPlanFeedbackSummary(tc.Args); reqFB {
						out.HasPendingPlanFeedback = true
						out.PendingPlanSummary = sum
					}
					if a := summarizeToolCallAction(tc); a != "" {
						lastAction = a
					}
				default:
					if lowerName != "update_steps" {
						out.HasPendingAskQuestion = false
						out.PendingQuestionText = ""
						out.PendingQuestions = nil
					}
					if a := summarizeToolCallAction(tc); a != "" {
						lastAction = a
					}
				}
			}
			if c := strings.TrimSpace(st.Content); c != "" {
				if !calledAskInStep {
					out.HasPendingAskQuestion = false
					out.PendingQuestionText = ""
					out.PendingQuestions = nil
				}
				out.LastAgentReply = c
				lastReplyCompact = cleanCompactText(c, 90)
				lastFocus = ""
				lastAction = ""
			}
		}
	}

	switch {
	case lastFocus != "" && lastAction != "":
		out.Summary = lastFocus + " · " + lastAction
	case lastFocus != "":
		out.Summary = lastFocus
	case lastAction != "":
		out.Summary = lastAction
	case lastReplyCompact != "":
		out.Summary = lastReplyCompact
	}
	return out
}

// readLiveTranscriptSummary reads the last 32KB of a running conversation's transcript.jsonl
// to surface the exact in-flight focus or latest tool step on the list card.
func readLiveTranscriptSummary(convID string) string {
	return probeAntigravityTranscript(convID).Summary
}

func friendlyToolLabel(toolName string) string {
	n := strings.ToLower(strings.TrimSpace(toolName))
	switch {
	case n == "run_command" || n == "command_status" || n == "send_command_input":
		return "运行命令"
	case n == "read_file" || n == "view_file" || n == "view_file_outline" || n == "view_code_item":
		return "查看文件"
	case n == "edit_file" || n == "write_file" || n == "replace_file_content" || n == "multi_replace_file_content":
		return "修改代码"
	case n == "grep_search" || n == "find_by_name" || n == "list_dir":
		return "检索代码"
	case n == "search_web" || n == "read_url_content":
		return "联网检索"
	case n == "invoke_subagent" || n == "send_message" || n == "run_workflow":
		return "子代理协作"
	case strings.Contains(n, "browser") || strings.Contains(n, "lcu"):
		return "操作界面"
	case n == "manage_task" || n == "schedule":
		return "任务管理"
	case n == "":
		return ""
	default:
		return toolName
	}
}

func isSafeConvID(id string) bool {
	if len(id) < 6 || len(id) > 80 {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func cleanCompactText(raw string, maxRunes int) string {
	lines := strings.Split(raw, "\n")
	var parts []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		parts = append(parts, t)
		if len(parts) >= 4 {
			break
		}
	}
	s := strings.Join(parts, " ")
	s = strings.Join(strings.Fields(s), " ")
	rs := []rune(s)
	if len(rs) > maxRunes {
		return string(rs[:maxRunes]) + "…"
	}
	return s
}

func cleanMultiLineText(raw string, maxRunes int) string {
	lines := strings.Split(raw, "\n")
	var out []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" {
			continue
		}
		out = append(out, t)
	}
	s := strings.Join(out, "\n")
	rs := []rune(s)
	if len(rs) > maxRunes {
		return string(rs[:maxRunes]) + "…"
	}
	return s
}

func extractFirstWorkspacePath(rawURIs string) string {
	var uris []string
	if err := json.Unmarshal([]byte(rawURIs), &uris); err != nil || len(uris) == 0 {
		return ""
	}
	// Prefer a real project workspace over temporary Visor attachment directories.
	fallback := ""
	for _, u := range uris {
		decoded := decodeFileURI(u)
		if decoded == "" {
			continue
		}
		if fallback == "" {
			fallback = decoded
		}
		if !strings.Contains(decoded, "/.visor/attachments/") {
			return decoded
		}
	}
	return fallback
}

func extractProjectName(rawURIs string) string {
	p := extractFirstWorkspacePath(rawURIs)
	if p == "" {
		return ""
	}
	return filepath.Base(strings.TrimRight(p, "/"))
}

func parseSQLiteTime(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	layouts := []string{
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, raw); err == nil {
			return t.Unix()
		}
	}
	return 0
}

// DesktopAgyConv describes a native Antigravity Desktop App conversation (source == "").
type DesktopAgyConv struct {
	ConversationID string
	Title          string
	Preview        string
	ProjectID      string
	ProjectName    string
	Status         string
	Running        bool
	StepCount      int
	UpdatedAtUnix  int64
	Source         string
}

type desktopAgyRow struct {
	ConversationID   string `json:"conversation_id"`
	Title            string `json:"title"`
	Preview          string `json:"preview"`
	ProjectID        string `json:"project_id"`
	Status           string `json:"status"`
	NotFullyIdle     int    `json:"not_fully_idle"`
	StepCount        int    `json:"step_count"`
	Source           string `json:"source"`
	LastModifiedTime string `json:"last_modified_time"`
}

// ResolveAntigravityProject resolves an Visor projectID and/or workingDir to an exact
// registered Antigravity Desktop project (~/.gemini/config/projects/*.json).
func ResolveAntigravityProject(projectID, workingDir string) (protocol.LocalProject, bool) {
	return resolveAntigravityProjectFromMap(loadAntigravityProjectFiles(), projectID, workingDir)
}

func resolveAntigravityProjectFromMap(projMap map[string]protocol.LocalProject, projectID, workingDir string) (protocol.LocalProject, bool) {
	pid := strings.TrimSpace(projectID)
	wdir := strings.TrimSpace(workingDir)
	if wdir != "" {
		wdir = filepath.Clean(wdir)
	}

	if strings.EqualFold(pid, "default-cli-project") {
		pid = ""
	}
	if pid != "" && !strings.HasPrefix(strings.ToLower(pid), "sandbox:") {
		if p, ok := projMap[pid]; ok {
			return p, wdir == "" || antigravityProjectRootLength(p, wdir) >= 0
		}
		var match protocol.LocalProject
		for _, p := range projMap {
			if strings.EqualFold(strings.TrimSpace(p.Name), pid) && (wdir == "" || antigravityProjectRootLength(p, wdir) >= 0) {
				if match.ID != "" {
					return protocol.LocalProject{}, false
				}
				match = p
			}
		}
		return match, match.ID != ""
	}

	// Match a registered workspace root or its descendants, preferring the deepest root.
	if wdir != "" {
		var best protocol.LocalProject
		bestLen := -1
		ambiguous := false
		for _, p := range projMap {
			if n := antigravityProjectRootLength(p, wdir); n > bestLen {
				best, bestLen, ambiguous = p, n, false
			} else if n >= 0 && n == bestLen {
				ambiguous = true
			}
		}
		if bestLen >= 0 && !ambiguous {
			return best, true
		}
	}
	return protocol.LocalProject{}, false
}

func antigravityProjectRootLength(p protocol.LocalProject, dir string) int {
	roots := p.Paths
	if len(roots) == 0 {
		roots = []string{p.Path}
	}
	longest := -1
	for _, rawRoot := range roots {
		if strings.TrimSpace(rawRoot) == "" {
			continue
		}
		root := filepath.Clean(rawRoot)
		prefix := strings.TrimRight(root, string(filepath.Separator)) + string(filepath.Separator)
		if dir == root || strings.HasPrefix(dir, prefix) {
			longest = max(longest, len(root))
		}
	}
	return longest
}

func queryDesktopAgyRows(sqlQuery string) []desktopAgyRow {
	sqliteBin := findSQLiteBin()
	if sqliteBin == "" {
		return nil
	}
	dbPath := agyDBPath()
	if _, err := os.Stat(dbPath); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
	defer cancel()
	out, err := runSQLiteJSON(ctx, sqliteBin, dbPath, sqlQuery)
	if err != nil || len(out) == 0 {
		return nil
	}
	var rows []desktopAgyRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil
	}
	return rows
}

func rowToDesktopAgyConv(r desktopAgyRow, projMap map[string]protocol.LocalProject) DesktopAgyConv {
	projName := ""
	if p, ok := projMap[r.ProjectID]; ok {
		projName = p.Name
	}
	title := strings.TrimSpace(r.Title)
	if title == "" {
		title = cleanCompactText(r.Preview, 64)
	}
	return DesktopAgyConv{
		ConversationID: r.ConversationID,
		Title:          title,
		Preview:        strings.TrimSpace(r.Preview),
		ProjectID:      r.ProjectID,
		ProjectName:    projName,
		Status:         r.Status,
		Running:        r.Status == "CASCADE_RUN_STATUS_RUNNING" || r.NotFullyIdle != 0,
		StepCount:      r.StepCount,
		UpdatedAtUnix:  parseSQLiteTime(r.LastModifiedTime),
		Source:         r.Source,
	}
}

// SnapshotDesktopAntigravityConvs snapshots recent Desktop App conversations (source == "")
// as convID -> lastModifiedUnix before submitting a new Desktop prompt.
func SnapshotDesktopAntigravityConvs() map[string]int64 {
	snap := map[string]int64{}
	rows := queryDesktopAgyRows(`
SELECT conversation_id, title, preview, project_id, status, not_fully_idle, step_count, source, last_modified_time
FROM conversation_summaries
WHERE parent_conversation_id = '' AND killed = 0 AND (source = '' OR source IS NULL)
ORDER BY last_modified_time DESC
LIMIT 30;`)
	for _, r := range rows {
		snap[r.ConversationID] = parseSQLiteTime(r.LastModifiedTime)
	}
	return snap
}

// GetDesktopAntigravityConv fetches metadata and live run state for a single Antigravity conversation.
func GetDesktopAntigravityConv(convID string) (DesktopAgyConv, bool) {
	if !isSafeConvID(convID) {
		return DesktopAgyConv{}, false
	}
	rows := queryDesktopAgyRows(fmt.Sprintf(`
SELECT conversation_id, title, preview, project_id, status, not_fully_idle, step_count, source, last_modified_time
FROM conversation_summaries
WHERE conversation_id = '%s'
LIMIT 1;`, convID))
	if len(rows) == 0 {
		return DesktopAgyConv{}, false
	}
	return rowToDesktopAgyConv(rows[0], loadAntigravityProjectFiles()), true
}

// FindNewOrUpdatedDesktopAntigravityConv locates the newly created or freshly updated native
// Antigravity Desktop conversation after submitting via Cmd+Shift+K / Cmd+K.
// When a project is specified, only conversations in that project qualify.
func FindNewOrUpdatedDesktopAntigravityConv(targetProjectID string, sinceUnix int64, before map[string]int64) (DesktopAgyConv, bool) {
	rows := queryDesktopAgyRows(`
SELECT conversation_id, title, preview, project_id, status, not_fully_idle, step_count, source, last_modified_time
FROM conversation_summaries
WHERE parent_conversation_id = '' AND killed = 0 AND (source = '' OR source IS NULL)
ORDER BY last_modified_time DESC
LIMIT 15;`)
	return findNewOrUpdatedDesktopAntigravityConv(rows, loadAntigravityProjectFiles(), targetProjectID, sinceUnix, before)
}

func findNewOrUpdatedDesktopAntigravityConv(rows []desktopAgyRow, projects map[string]protocol.LocalProject, targetProjectID string, sinceUnix int64, before map[string]int64) (DesktopAgyConv, bool) {
	targetProjectID = strings.TrimSpace(targetProjectID)
	for _, row := range rows {
		if targetProjectID != "" && row.ProjectID != targetProjectID {
			continue
		}
		c := rowToDesktopAgyConv(row, projects)
		prevTS, existed := before[c.ConversationID]
		isFresh := !existed || c.UpdatedAtUnix > prevTS || (c.Running && c.UpdatedAtUnix >= sinceUnix-3)
		if isFresh && c.UpdatedAtUnix >= sinceUnix-5 {
			return c, true
		}
	}
	return DesktopAgyConv{}, false
}

// ReadDesktopTranscriptDelta tails new planner steps and the latest assistant reply from
// a Desktop Antigravity conversation's transcript.jsonl for real-time mobile progress streaming.
func ReadDesktopTranscriptDelta(convID string, afterStep int) (stepLines []string, latestReply string, maxStep int) {
	p := findAntigravityTranscriptPath(convID)
	if p == "" {
		return nil, "", afterStep
	}
	return readDesktopTranscriptDeltaFromFile(p, afterStep)
}

func readDesktopTranscriptDeltaFromFile(p string, afterStep int) (stepLines []string, latestReply string, maxStep int) {
	maxStep = afterStep
	f, err := os.Open(p)
	if err != nil {
		return nil, "", afterStep
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	seq := 0
	for sc.Scan() {
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		var st transcriptStep
		if json.Unmarshal([]byte(raw), &st) != nil {
			continue
		}
		if st.StepIndex > maxStep {
			maxStep = st.StepIndex
		}
		if st.Type == "PLANNER_RESPONSE" && st.Source == "MODEL" {
			if reply := strings.TrimSpace(st.Content); reply != "" {
				latestReply = reply
			}
			for _, tc := range st.ToolCalls {
				lowerName := strings.ToLower(strings.TrimSpace(tc.Name))
				if st.StepIndex > afterStep {
					if lowerName == "notify_user" {
						if msgRaw, ok := tc.Args["Message"]; ok {
							msg := strings.TrimSpace(fmt.Sprint(msgRaw))
							if msg != "" && msg != "<nil>" {
								latestReply = msg
							}
						}
					} else if lowerName == "ask_question" {
						if qSum := strings.TrimSpace(extractAskQuestionText(tc.Args)); qSum != "" {
							latestReply = "等待确认：" + qSum
						}
					}
				}
				if st.StepIndex > afterStep {
					seq++
					if tc.Name == "update_focus" {
						if rawF, ok := tc.Args["focus"]; ok {
							fs := strings.Trim(strings.TrimSpace(fmt.Sprint(rawF)), "\"'")
							if fs != "" && fs != "<nil>" {
								stepLines = append(stepLines, fmt.Sprintf("Step %d: 进度更新 — %s", st.StepIndex, fs))
							}
						}
						continue
					}
					if tc.Name == "update_steps" {
						continue
					}
					if detail := summarizeToolCallAction(tc); detail != "" {
						stepLines = append(stepLines, fmt.Sprintf("Step %d: %s", st.StepIndex, detail))
					} else if label := friendlyToolLabel(tc.Name); label != "" {
						stepLines = append(stepLines, fmt.Sprintf("Step %d: %s", st.StepIndex, label))
					}
				}
			}
		}
	}
	return stepLines, latestReply, maxStep
}

// ReadDesktopLatestReply returns the most recent assistant reply for a Desktop Antigravity
// conversation, falling back to transcript tail probing and SQLite preview metadata.
func ReadDesktopLatestReply(convID string) string {
	if p := probeAntigravityTranscript(convID); strings.TrimSpace(p.LastAgentReply) != "" {
		return strings.TrimSpace(p.LastAgentReply)
	}
	_, reply, _ := ReadDesktopTranscriptDelta(convID, -1)
	if strings.TrimSpace(reply) != "" {
		return strings.TrimSpace(reply)
	}
	if conv, ok := GetDesktopAntigravityConv(convID); ok {
		if prev := strings.TrimSpace(conv.Preview); prev != "" {
			return prev
		}
	}
	return ""
}
