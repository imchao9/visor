package macos

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type ompMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content"`
	Model      string          `json:"model"`
	Provider   string          `json:"provider"`
	StopReason string          `json:"stopReason"`
	Usage      *ompUsage       `json:"usage"`
}

type ompUsage struct {
	Input           int64           `json:"input"`
	Output          int64           `json:"output"`
	CacheRead       int64           `json:"cacheRead"`
	CacheWrite      int64           `json:"cacheWrite"`
	ReasoningTokens int64           `json:"reasoningTokens"`
	TotalTokens     int64           `json:"totalTokens"`
	Cost            json.RawMessage `json:"cost"`
}

type ompEntry struct {
	ID        string     `json:"id"`
	Type      string     `json:"type"`
	CWD       string     `json:"cwd"`
	Title     string     `json:"title"`
	Model     string     `json:"model"`
	ModelID   string     `json:"modelId"`
	Provider  string     `json:"provider"`
	Timestamp string     `json:"timestamp"`
	UpdatedAt string     `json:"updatedAt"`
	Message   ompMessage `json:"message"`
}

func ompSessionsDir() string {
	dir := strings.TrimSpace(os.Getenv("PI_CODING_AGENT_DIR"))
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".omp", "agent")
	}
	return filepath.Join(dir, "sessions")
}

type ompSessionFile struct {
	path string
	time int64
}

func ompSessionFiles(root string) []ompSessionFile {
	if root == "" {
		return nil
	}
	dirs, _ := os.ReadDir(root)
	var files []ompSessionFile
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		folder := filepath.Join(root, dir.Name())
		entries, _ := os.ReadDir(folder)
		for _, entry := range entries {
			if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".jsonl") {
				continue
			}
			if info, err := entry.Info(); err == nil {
				files = append(files, ompSessionFile{filepath.Join(folder, entry.Name()), info.ModTime().Unix()})
			}
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].time > files[j].time })
	return files
}

func readOMPEntries(path string, visit func(ompEntry) bool) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 32*1024), 32*1024*1024)
	for scan.Scan() {
		var entry ompEntry
		if json.Unmarshal(scan.Bytes(), &entry) == nil && !visit(entry) {
			return
		}
	}
}

func ompContentText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, block := range blocks {
		if block.Type == "text" && strings.TrimSpace(block.Text) != "" {
			parts = append(parts, block.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

type ompSession struct {
	id, cwd, title, summary, model string
	updated                        int64
	steps                          int
	turns                          []protocol.AgyConvTurn
}

func inspectOMPSession(file ompSessionFile, history bool) ompSession {
	s := ompSession{updated: file.time}
	var firstUser string
	readOMPEntries(file.path, func(entry ompEntry) bool {
		s.updated = max(s.updated, parseTimeUnix(entry.Timestamp), parseTimeUnix(entry.UpdatedAt))
		switch entry.Type {
		case "session":
			s.id, s.cwd = entry.ID, entry.CWD
		case "title", "session_info":
			if entry.Title != "" {
				s.title = entry.Title
			}
		case "model_change":
			if entry.Model == "" {
				entry.Model = entry.ModelID
			}
			s.model = ompModelSelector(entry.Provider, entry.Model)
		case "message":
			role := entry.Message.Role
			if role != "user" && role != "assistant" {
				break
			}
			body := ompContentText(entry.Message.Content)
			if body == "" {
				break
			}
			if role == "user" && firstUser == "" {
				firstUser = body
			}
			if role == "assistant" {
				role = "agent"
				if entry.Message.Model != "" {
					s.model = ompModelSelector(entry.Message.Provider, entry.Message.Model)
				}
			}
			s.summary = body
			s.steps++
			if history {
				s.turns = append(s.turns, protocol.AgyConvTurn{
					Role: role, Text: body, StepIndex: s.steps, Timestamp: parseTimeUnix(entry.Timestamp),
					HasError: entry.Message.StopReason == "error",
				})
			}
		}
		return true
	})
	if s.title == "" {
		s.title = firstUser
	}
	if s.title == "" {
		s.title = "OMP 会话"
	}
	return s
}

func scanOMPSessions(root string, projects map[string]protocol.LocalProject, now time.Time) []protocol.LocalAgentTask {
	var tasks []protocol.LocalAgentTask
	seen := map[string]bool{}
	for _, file := range ompSessionFiles(root) {
		if file.time < now.AddDate(0, 0, -7).Unix() || len(tasks) >= 80 {
			break
		}
		session := inspectOMPSession(file, false)
		if !isSafeConvID(session.id) || !filepath.IsAbs(session.cwd) || seen[session.id] {
			continue
		}
		seen[session.id] = true
		name, projectID, path := matchProjectForPath(session.cwd, projects)
		title := protocol.CleanTaskTitle(session.title, session.summary, name, path).CleanTitle
		tasks = append(tasks, protocol.LocalAgentTask{
			ID: protocol.OMPConversationPrefix + session.id, Agent: protocol.ToolOMP, Transport: "cli",
			Title: title, CleanTitle: title, Summary: protocol.CleanTaskSummary(session.summary, title, name, path, 240), Model: session.model,
			Project: name, ProjectID: projectID, ProjectPath: path, Status: "idle", UpdatedAt: session.updated, StepCount: session.steps,
		})
	}
	return tasks
}

func findOMPSessionFile(root, id string) (ompSessionFile, string) {
	if !isSafeConvID(id) {
		return ompSessionFile{}, ""
	}
	for _, file := range ompSessionFiles(root) {
		var cwd string
		readOMPEntries(file.path, func(entry ompEntry) bool {
			if entry.Type == "session" && entry.ID == id && filepath.IsAbs(entry.CWD) {
				cwd = entry.CWD
			}
			return false
		})
		if cwd != "" {
			return file, cwd
		}
	}
	return ompSessionFile{}, ""
}

func OMPSessionWorkingDir(id string) string {
	_, cwd := findOMPSessionFile(ompSessionsDir(), id)
	return cwd
}

func getOMPConversationDetail(root string, req protocol.AgyConvDetailReqPayload, projects map[string]protocol.LocalProject) protocol.AgyConvDetailRespPayload {
	resp := protocol.AgyConvDetailRespPayload{ConversationID: req.ConversationID, Agent: protocol.ToolOMP}
	file, _ := findOMPSessionFile(root, strings.TrimPrefix(req.ConversationID, protocol.OMPConversationPrefix))
	if file.path == "" {
		resp.Error = "OMP session not found"
		return resp
	}
	session := inspectOMPSession(file, true)
	resp.Project, resp.ProjectID, resp.ProjectPath = matchProjectForPath(session.cwd, projects)
	resp.Title = protocol.CleanTaskTitle(session.title, session.summary, resp.Project, resp.ProjectPath).CleanTitle
	resp.CleanTitle, resp.Status, resp.UpdatedAt = resp.Title, "idle", session.updated
	resp.StepCount, resp.Model = len(session.turns), session.model
	resp.Turns, resp.TotalTurns, resp.WindowOffset, resp.HasMore, resp.Milestones = windowAndIndexTurns(session.turns, req, false)
	return resp
}

func ompModelSelector(provider, model string) string {
	if provider == "" || model == "" || strings.HasPrefix(model, provider+"/") {
		return model
	}
	return provider + "/" + model
}

// OMP may store subagent JSONL sidecars in the directory named after the parent transcript.
func ompSubagentFiles(path string) []string {
	dir := strings.TrimSuffix(path, ".jsonl")
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil
	}
	entries, _ := os.ReadDir(dir)
	var files []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".jsonl") {
			files = append(files, filepath.Join(dir, entry.Name()))
		}
	}
	return files
}

func ompSessionTree(root string) []ompSessionFile {
	files := ompSessionFiles(root)
	for _, file := range slices.Clone(files) {
		for _, sub := range ompSubagentFiles(file.path) {
			files = append(files, ompSessionFile{sub, file.time})
		}
	}
	return files
}
