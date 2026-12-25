package macos

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type museSessionProbe struct {
	SessionID      string
	Title          string
	Summary        string
	CWD            string
	LastAgentReply string
	StepCount      int
	UpdatedAt      int64
	Running        bool
	UnresolvedErr  string
}

func museSessionSearchRoots() []string {
	home, _ := os.UserHomeDir()
	var roots []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if !seen[clean] {
			seen[clean] = true
			roots = append(roots, clean)
		}
	}
	if custom := strings.TrimSpace(os.Getenv("VISOR_MUSE_SESSIONS_DIR")); custom != "" {
		add(custom)
	}
	if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
		add(filepath.Join(xdg, "muse", "sessions"))
	}
	if home != "" {
		add(filepath.Join(home, ".local", "share", "muse", "sessions"))
		add(filepath.Join(home, ".muse", "sessions"))
		if matches, err := filepath.Glob(filepath.Join(home, "agents", "*", "sessions")); err == nil {
			for _, m := range matches {
				add(m)
			}
		}
	}
	return roots
}

func collectMuseSessionFiles(roots []string) []string {
	var files []string
	seen := map[string]bool{}
	for _, root := range roots {
		st, err := os.Stat(root)
		if err != nil || !st.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
				clean := filepath.Clean(path)
				if !seen[clean] {
					seen[clean] = true
					files = append(files, clean)
				}
			}
			return nil
		})
	}
	return files
}

func scanMuseSessions(projMap map[string]protocol.LocalProject, activeProcs []activeCLIProc) ([]protocol.LocalAgentTask, int, int) {
	return scanMuseSessionsInRoots(museSessionSearchRoots(), projMap, activeProcs)
}

func scanMuseSessionsInRoots(roots []string, projMap map[string]protocol.LocalProject, activeProcs []activeCLIProc) ([]protocol.LocalAgentTask, int, int) {
	now := time.Now().Unix()
	cutoff7d := now - 7*86400
	cutoff24h := now - 86400

	var museProcs []activeCLIProc
	museCWDs := map[string]bool{}
	for _, p := range activeProcs {
		if p.Agent == "muse" {
			museProcs = append(museProcs, p)
			if p.CWD != "" {
				museCWDs[filepath.Clean(p.CWD)] = true
			}
		}
	}

	type candFile struct {
		path    string
		modTime int64
	}
	var candidates []candFile
	for _, path := range collectMuseSessionFiles(roots) {
		info, err := os.Stat(path)
		if err != nil || info.Size() == 0 {
			continue
		}
		mt := info.ModTime().Unix()
		if mt < cutoff7d && len(museProcs) == 0 {
			continue
		}
		candidates = append(candidates, candFile{path: path, modTime: mt})
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].modTime > candidates[j].modTime })
	if len(candidates) > 20 {
		candidates = candidates[:20]
	}

	var tasks []protocol.LocalAgentTask
	runningCount := 0
	todayCount := 0
	matchedProcCWDs := map[string]bool{}
	seenIDs := map[string]bool{}

	for _, c := range candidates {
		probe, ok := probeMuseSessionFile(c.path, c.modTime, now, len(museProcs) > 0)
		if !ok || probe.SessionID == "" || seenIDs[probe.SessionID] {
			continue
		}
		seenIDs[probe.SessionID] = true

		if probe.CWD != "" && len(museCWDs) > 0 {
			hasExactProc := museCWDs[filepath.Clean(probe.CWD)]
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
				matchedProcCWDs[filepath.Clean(probe.CWD)] = true
			}
		}
		if probe.Running || probe.UpdatedAt >= cutoff24h {
			todayCount++
		}

		task := protocol.LocalAgentTask{
			ID:          "muse_" + probe.SessionID,
			Agent:       "muse",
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
			Agent:           "muse",
			Status:          st,
			NowUnix:         now,
			UpdatedAt:       probe.UpdatedAt,
			LastActivityAt:  probe.UpdatedAt,
			UnresolvedError: probe.UnresolvedErr,
			LastAgentReply:  probe.LastAgentReply,
			Summary:         summary,
		}))
		tasks = append(tasks, task)
	}

	// Fallback for any active `muse` CLI process without a running session log yet
	for _, p := range museProcs {
		cleanCWD := ""
		if p.CWD != "" {
			cleanCWD = filepath.Clean(p.CWD)
		}
		if cleanCWD != "" && matchedProcCWDs[cleanCWD] {
			continue
		}
		projName, projID, projPath := matchProjectForPath(cleanCWD, projMap)
		title := "Muse Code CLI 会话"
		if projName != "" {
			title = "Muse Code · " + projName
		}
		tasks = append(tasks, protocol.LocalAgentTask{
			ID:          "cli_muse_" + p.PID,
			Agent:       "muse",
			Title:       title,
			CleanTitle:  title,
			Project:     projName,
			ProjectID:   projID,
			ProjectPath: projPath,
			Summary:     "终端 Muse Code 进程运行中",
			Status:      "running",
			UpdatedAt:   now,
		})
		runningCount++
		todayCount++
	}

	return tasks, runningCount, todayCount
}

func extractMuseTextValue(raw any) string {
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v)
	case []any:
		var parts []string
		for _, el := range v {
			if m, ok := el.(map[string]any); ok {
				for _, k := range []string{"text", "content", "value"} {
					if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
						parts = append(parts, strings.TrimSpace(s))
						break
					}
				}
			} else if s, ok := el.(string); ok && strings.TrimSpace(s) != "" {
				parts = append(parts, strings.TrimSpace(s))
			}
		}
		return strings.TrimSpace(strings.Join(parts, "\n"))
	case map[string]any:
		for _, k := range []string{"text", "content", "output", "response", "message"} {
			if sub, ok := v[k]; ok {
				if s := extractMuseTextValue(sub); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

func firstMuseString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func probeMuseSessionFile(path string, modTime, now int64, hasActiveProc bool) (museSessionProbe, bool) {
	f, err := os.Open(path)
	if err != nil {
		return museSessionProbe{}, false
	}
	defer f.Close()

	baseID := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	probe := museSessionProbe{
		SessionID: baseID,
		UpdatedAt: modTime,
	}

	lastRole := ""
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if sid := firstMuseString(obj, "session_id", "sessionId"); sid != "" {
			probe.SessionID = sid
		}
		if cwd := firstMuseString(obj, "cwd", "workspace", "working_dir", "workdir"); cwd != "" {
			probe.CWD = cwd
		}
		if hdr, ok := obj["session_header"].(map[string]any); ok {
			if sid := firstMuseString(hdr, "session_id", "sessionId", "id"); sid != "" {
				probe.SessionID = sid
			}
			if cwd := firstMuseString(hdr, "cwd", "workspace", "working_dir"); cwd != "" {
				probe.CWD = cwd
			}
			if t := firstMuseString(hdr, "title", "name"); t != "" && probe.Title == "" {
				probe.Title = t
			}
		}
		if t := firstMuseString(obj, "title", "name"); t != "" && probe.Title == "" {
			probe.Title = t
		}

		// Normalize inner item / message envelope
		target := obj
		if item, ok := obj["item"].(map[string]any); ok {
			target = item
		} else if msg, ok := obj["message"].(map[string]any); ok {
			target = msg
		}
		if cwd := firstMuseString(target, "cwd", "workspace", "working_dir"); cwd != "" {
			probe.CWD = cwd
		}

		typ := strings.ToLower(firstMuseString(obj, "type", "event"))
		role := strings.ToLower(firstMuseString(target, "role", "author"))
		if role == "" {
			switch typ {
			case "user", "user_message":
				role = "user"
			case "assistant", "assistant_message", "agent", "response":
				role = "assistant"
			}
		}

		txt := extractMuseTextValue(target["content"])
		if txt == "" {
			txt = extractMuseTextValue(target["text"])
		}
		if txt == "" {
			txt = extractMuseTextValue(obj["content"])
		}
		if txt == "" {
			txt = extractMuseTextValue(obj["text"])
		}

		if errStr := firstMuseString(obj, "error"); errStr != "" {
			probe.UnresolvedErr = errStr
		} else if errStr := firstMuseString(target, "error"); errStr != "" {
			probe.UnresolvedErr = errStr
		}

		switch role {
		case "user":
			if txt != "" {
				probe.StepCount++
				if probe.Title == "" {
					probe.Title = txt
				}
				lastRole = "user"
			}
		case "assistant", "agent", "model":
			if txt != "" {
				probe.StepCount++
				probe.LastAgentReply = txt
				probe.Summary = txt
				probe.UnresolvedErr = ""
				lastRole = "assistant"
			}
		default:
			if strings.Contains(typ, "tool") {
				probe.StepCount++
			}
		}
	}

	if probe.StepCount == 0 && probe.Title == "" {
		return museSessionProbe{}, false
	}
	if probe.Title == "" {
		probe.Title = "Muse Code 会话"
	}
	if probe.Summary == "" {
		probe.Summary = probe.Title
	}
	age := now - modTime
	if age <= 20 || (hasActiveProc && age <= 120 && lastRole == "user") {
		probe.Running = true
	}
	return probe, true
}

func findMuseSessionFile(sessionID string) string {
	for _, path := range collectMuseSessionFiles(museSessionSearchRoots()) {
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if base == sessionID {
			return path
		}
	}
	// Fallback: match session_id inside header for files named differently
	for _, path := range collectMuseSessionFiles(museSessionSearchRoots()) {
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if probe, ok := probeMuseSessionFile(path, info.ModTime().Unix(), time.Now().Unix(), false); ok && probe.SessionID == sessionID {
			return path
		}
	}
	return ""
}

func getMuseConversationDetailPaged(sessionID string, req protocol.AgyConvDetailReqPayload) protocol.AgyConvDetailRespPayload {
	fullID := "muse_" + sessionID
	if !isSafeConvID(sessionID) {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "muse", Error: "invalid muse session_id"}
	}
	path := findMuseSessionFile(sessionID)
	if path == "" {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "muse", Error: "muse session not found"}
	}
	stInfo, err := os.Stat(path)
	if err != nil {
		return protocol.AgyConvDetailRespPayload{ConversationID: fullID, Agent: "muse", Error: "muse session unreadable"}
	}
	now := time.Now().Unix()
	probe, _ := probeMuseSessionFile(path, stInfo.ModTime().Unix(), now, false)
	projMap := loadAntigravityProjectFiles()
	projName, projID, projPath := matchProjectForPath(probe.CWD, projMap)
	cleaned := protocol.CleanTaskTitle(probe.Title, probe.Summary, projName, projPath)
	turns := parseMuseSessionTurns(path)

	st := "idle"
	if probe.Running {
		st = "running"
	}
	winTurns, totalTurns, winOff, hasMore, milestones := windowAndIndexTurns(turns, req, st == "running")

	resp := protocol.AgyConvDetailRespPayload{
		ConversationID: fullID,
		Agent:          "muse",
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
		Agent:           "muse",
		Status:          st,
		NowUnix:         now,
		UpdatedAt:       stInfo.ModTime().Unix(),
		LastActivityAt:  stInfo.ModTime().Unix(),
		UnresolvedError: probe.UnresolvedErr,
		LastAgentReply:  probe.LastAgentReply,
		Summary:         probe.Summary,
	}))
	return resp
}

func parseMuseSessionTurns(path string) []protocol.AgyConvTurn {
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
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		ts := parseSQLiteTime(firstMuseString(obj, "timestamp", "created_at", "time"))
		target := obj
		if item, ok := obj["item"].(map[string]any); ok {
			target = item
		} else if msg, ok := obj["message"].(map[string]any); ok {
			target = msg
		}
		typ := strings.ToLower(firstMuseString(obj, "type", "event"))
		role := strings.ToLower(firstMuseString(target, "role", "author"))
		if role == "" {
			switch typ {
			case "user", "user_message":
				role = "user"
			case "assistant", "assistant_message", "agent", "response":
				role = "assistant"
			}
		}

		if toolName := firstMuseString(target, "tool_name", "tool"); toolName != "" {
			pendingTools = append(pendingTools, toolName)
		} else if strings.Contains(typ, "tool") {
			if n := firstMuseString(target, "name", "tool_name", "tool"); n != "" {
				pendingTools = append(pendingTools, n)
			}
		}

		txt := extractMuseTextValue(target["content"])
		if txt == "" {
			txt = extractMuseTextValue(target["text"])
		}
		if txt == "" {
			txt = extractMuseTextValue(obj["content"])
		}
		if txt == "" {
			txt = extractMuseTextValue(obj["text"])
		}
		if txt == "" {
			continue
		}

		switch role {
		case "user":
			stepIdx++
			turns = append(turns, protocol.AgyConvTurn{
				Role:      "user",
				Text:      txt,
				StepIndex: stepIdx,
				Timestamp: ts,
			})
		case "assistant", "agent", "model":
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
	return turns
}
