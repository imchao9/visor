package macos

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type agentRelation struct {
	parentID string
	agent    string
	kind     string
	tag      string
}

func (r agentRelation) apply(task *protocol.LocalAgentTask) {
	task.ParentID = r.parentID
	task.ParentAgent = r.agent
	task.ParentTitle = ""
	task.RelationKind = r.kind
	task.DelegationTag = r.tag
}

const antigravityBrainMarker = ".gemini/antigravity/brain/"

var antigravityBrainRef = regexp.MustCompile(`\.gemini/antigravity/brain/([a-zA-Z0-9_-]{6,80})/(?:scratch/([^/[:space:]"'` + "`" + `<>()\[\]{},;]+))?`)

func delegationFromText(text string) agentRelation {
	if match := antigravityBrainRef.FindStringSubmatch(text); match != nil {
		return agentRelation{match[1], "antigravity", "delegated", match[2]}
	}
	return agentRelation{}
}

func codexThreadRelation(row codexThreadRow) agentRelation {
	var source struct {
		Subagent struct {
			ThreadSpawn struct {
				ParentID string `json:"parent_thread_id"`
				Nickname string `json:"agent_nickname"`
				Role     string `json:"agent_role"`
			} `json:"thread_spawn"`
		} `json:"subagent"`
	}
	_ = json.Unmarshal([]byte(row.Source), &source)
	spawn := source.Subagent.ThreadSpawn
	parentID := strings.TrimSpace(spawn.ParentID)
	if !isSafeConvID(parentID) {
		parentID = strings.TrimSpace(row.AttachedThreadParentID)
	}
	if isSafeConvID(parentID) {
		tag := strings.TrimSpace(spawn.Role)
		if tag == "" {
			tag = strings.TrimSpace(spawn.Nickname)
		}
		return agentRelation{"codex_" + parentID, "codex", "subagent", tag}
	}
	if relation := delegationFromText(row.FirstUserMessage); relation.parentID != "" {
		return relation
	}
	return delegationFromText(row.Preview)
}

// scanScratchDelegations indexes session files for one conversation, or the whole brain if parentID is empty.
func scanScratchDelegations(brainDir, parentID string) map[string]agentRelation {
	relations := make(map[string]agentRelation)
	confirmed := make(map[string]bool)
	scan := func(id string) {
		if !isSafeConvID(id) {
			return
		}
		scratch := filepath.Join(brainDir, id, "scratch")
		_ = filepath.WalkDir(scratch, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || !entry.IsDir() || path == scratch {
				return nil
			}
			if entry.Name() == ".git" || entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			relative := path[len(scratch)+1:]
			tag, _, _ := strings.Cut(relative, string(filepath.Separator))
			relation := agentRelation{id, "antigravity", "delegated", tag}

			if file := openRelationFile(filepath.Join(path, "session-id.txt")); file != nil {
				data, err := io.ReadAll(io.LimitReader(file, 1024))
				file.Close()
				if threadID := strings.TrimSpace(string(data)); err == nil && isSafeConvID(threadID) {
					key := "codex_" + threadID
					if !confirmed[key] {
						relations[key] = relation
						confirmed[key] = true
					}
				}
			}
			for _, threadID := range readDelegationEvents(filepath.Join(path, "events.jsonl")) {
				key := "codex_" + threadID
				if _, exists := relations[key]; !exists {
					relations[key] = relation
				}
			}
			if strings.Count(relative, string(filepath.Separator)) == 2 {
				return filepath.SkipDir
			}
			return nil
		})
	}
	if parentID != "" {
		scan(parentID)
	} else if entries, err := os.ReadDir(brainDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				scan(entry.Name())
			}
		}
	}
	return relations
}

func openRelationFile(path string) *os.File {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	file, _ := os.Open(path)
	return file
}

func readDelegationEvents(path string) []string {
	file := openRelationFile(path)
	if file == nil {
		return nil
	}
	defer file.Close()
	var ids []string
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for line := 0; line < 10 && scanner.Scan(); line++ {
		var event struct {
			ThreadID  string `json:"thread_id"`
			SessionID string `json:"session_id"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		id := strings.TrimSpace(event.ThreadID)
		if !isSafeConvID(id) {
			id = strings.TrimSpace(event.SessionID)
		}
		if isSafeConvID(id) {
			ids = append(ids, id)
		}
	}
	return ids
}

const agyRelationSelect = `
SELECT conversation_id, title, preview, project_id, status, not_fully_idle, killed,
       step_count, workspace_uris, last_modified_time, parent_conversation_id, agent_name
FROM conversation_summaries
`

const agyRelationOrder = `
ORDER BY CASE WHEN status = 'CASCADE_RUN_STATUS_RUNNING' OR not_fully_idle = 1 THEN 0 ELSE 1 END,
         last_modified_time DESC
`

func recentAntigravitySubagents(ctx context.Context, sqliteBin, dbPath string) []agySummaryRow {
	return queryAgentRelationRows[agySummaryRow](ctx, sqliteBin, dbPath, agyRelationSelect+`
WHERE parent_conversation_id != '' AND killed = 0
  AND (status = 'CASCADE_RUN_STATUS_RUNNING' OR not_fully_idle = 1
       OR datetime(last_modified_time) >= datetime('now', '-7 days'))
`+agyRelationOrder+"LIMIT 30")
}

func queryAgentRelationRows[T any](ctx context.Context, sqliteBin, dbPath string, queries ...string) []T {
	if sqliteBin == "" {
		return nil
	}
	if _, err := os.Stat(dbPath); err != nil {
		return nil
	}
	for _, query := range queries {
		out, err := runSQLiteJSON(ctx, sqliteBin, dbPath, query)
		if err != nil {
			continue
		}
		var rows []T
		if len(out) == 0 || json.Unmarshal(out, &rows) != nil {
			return nil
		}
		return rows
	}
	return nil
}

func queryCodexRelationRows(ctx context.Context, sqliteBin, dbPath, suffix string) []codexThreadRow {
	const selectColumns = `
WITH relation_threads AS (
  SELECT id, title, preview, first_user_message, name, cwd, updated_at, updated_at_ms,
         source, thread_source, rollout_path, archived, `
	selectRows := func(attachment string) string {
		return selectColumns + attachment + " AS attached_thread_parent_id FROM threads) SELECT * FROM relation_threads " + suffix
	}
	// Older Codex databases predate attached_thread_parent_id.
	return queryAgentRelationRows[codexThreadRow](ctx, sqliteBin, dbPath, selectRows("attached_thread_parent_id"), selectRows("''"))
}

type localAgentRelationSources struct {
	brainDir string
	agyDB    string
	codexDB  string
	sqlite   string
	projects map[string]protocol.LocalProject
	procs    []activeCLIProc
}

func newLocalAgentRelationSources(projects map[string]protocol.LocalProject, procs []activeCLIProc) localAgentRelationSources {
	agyDB := agyDBPath()
	return localAgentRelationSources{
		brainDir: filepath.Join(filepath.Dir(agyDB), "brain"),
		agyDB:    agyDB,
		codexDB:  codexDBPath(),
		sqlite:   findSQLiteBin(),
		projects: projects,
		procs:    procs,
	}
}

func (s localAgentRelationSources) agyTasks(ctx context.Context, suffix string) []protocol.LocalAgentTask {
	rows := queryAgentRelationRows[agySummaryRow](ctx, s.sqlite, s.agyDB, agyRelationSelect+suffix)
	now := time.Now().Unix()
	var tasks []protocol.LocalAgentTask
	for _, row := range rows {
		if isSafeConvID(row.ConversationID) {
			probe := probeAntigravityTranscript(row.ConversationID)
			tasks = append(tasks, buildProbedAntigravityTask(row, s.projects, probe.Summary, probe, now))
		}
	}
	return tasks
}

func (s localAgentRelationSources) codexTasks(ctx context.Context, suffix string) []protocol.LocalAgentTask {
	rows := queryCodexRelationRows(ctx, s.sqlite, s.codexDB, suffix)
	now := time.Now().Unix()
	dirs := codexProcessDirs(s.procs)
	var tasks []protocol.LocalAgentTask
	for _, row := range rows {
		if isSafeConvID(row.ID) {
			probe := probeCodexRollout(row.RolloutPath, now, dirs[cleanAgentCWD(row.CWD)])
			tasks = append(tasks, buildCodexTaskFromRow(row, s.projects, probe, now))
		}
	}
	return tasks
}

func (s localAgentRelationSources) resolve(ctx context.Context, tasks []protocol.LocalAgentTask, delegations map[string]agentRelation) []protocol.LocalAgentTask {
	indices := make(map[string]int, len(tasks))
	for i := range tasks {
		indices[tasks[i].ID] = i
	}
	attempted := make(map[string]bool)
	for i := 0; i < len(tasks); i++ {
		task := &tasks[i]
		if relation, ok := delegations[task.ID]; ok && task.Agent == "codex" && task.RelationKind != "subagent" {
			relation.apply(task)
		}
		id := task.ParentID
		if _, exists := indices[id]; exists || attempted[id] || !isSafeConvID(id) || ctx.Err() != nil {
			continue
		}
		attempted[id] = true
		var parents []protocol.LocalAgentTask
		if threadID, codex := strings.CutPrefix(id, "codex_"); codex {
			if isSafeConvID(threadID) {
				parents = s.codexTasks(ctx, "WHERE id = '"+threadID+"'")
			}
		} else {
			parents = s.agyTasks(ctx, "WHERE conversation_id = '"+id+"'")
		}
		if len(parents) != 0 {
			indices[id] = len(tasks)
			tasks = append(tasks, parents[0])
		}
	}
	clearAgentRelationCycles(tasks, indices)
	for i := range tasks {
		if parent, ok := indices[tasks[i].ParentID]; ok {
			tasks[i].ParentTitle = tasks[parent].Title
			tasks[i].ParentAgent = tasks[parent].Agent
		}
	}
	return tasks
}

// Break every edge in a cycle so the result is independent of scan order.
func clearAgentRelationCycles(tasks []protocol.LocalAgentTask, indices map[string]int) {
	visited := make(map[string]bool, len(tasks))
	for _, task := range tasks {
		path := make(map[string]bool)
		for id := task.ID; !visited[id]; {
			index, ok := indices[id]
			if !ok {
				break
			}
			visited[id] = true
			path[id] = true
			id = tasks[index].ParentID
			if path[id] {
				for path[id] {
					current := &tasks[indices[id]]
					delete(path, id)
					id = current.ParentID
					(agentRelation{}).apply(current)
				}
				break
			}
		}
	}
}

func sortLocalAgentTasks(tasks []protocol.LocalAgentTask) {
	sort.SliceStable(tasks, func(i, j int) bool {
		if iRunning, jRunning := tasks[i].Status == "running", tasks[j].Status == "running"; iRunning != jRunning {
			return iRunning
		}
		if tasks[i].IsBlocked != tasks[j].IsBlocked {
			return tasks[i].IsBlocked
		}
		if tasks[i].IsBlocked && tasks[j].IsBlocked {
			ri := protocol.PriorityRank(tasks[i].BlockedPriority)
			rj := protocol.PriorityRank(tasks[j].BlockedPriority)
			if ri != rj {
				return ri < rj
			}
		}
		return tasks[i].UpdatedAt > tasks[j].UpdatedAt
	})
}

func capLocalAgentTasks(tasks []protocol.LocalAgentTask) []protocol.LocalAgentTask {
	const maxRoots, maxTasks = 40, 80
	sortLocalAgentTasks(tasks)
	parents := make(map[string]string, len(tasks))
	selected := make(map[string]bool, len(tasks))
	roots := 0
	for _, task := range tasks {
		parents[task.ID] = task.ParentID
		if task.ParentID == "" && roots < maxRoots {
			selected[task.ID] = true
			roots++
		}
	}

	for _, task := range tasks {
		if task.ParentID == "" || selected[task.ID] || len(selected) == maxTasks {
			continue
		}
		// A selected child needs room for its unselected ancestors as well.
		var chain []string
		for id := task.ID; !selected[id]; id = parents[id] {
			parent, exists := parents[id]
			if !exists {
				break
			}
			if parent == "" || len(selected)+len(chain) == maxTasks {
				chain = nil
				break
			}
			chain = append(chain, id)
		}
		for _, id := range chain {
			selected[id] = true
		}
	}
	result := tasks[:0]
	for _, task := range tasks {
		if selected[task.ID] {
			result = append(result, task)
		}
	}
	return result
}

func enrichLocalAgentDetail(resp *protocol.AgyConvDetailRespPayload) {
	if resp.Agent != "codex" && resp.Agent != "antigravity" {
		return
	}
	sources := newLocalAgentRelationSources(loadAntigravityProjectFiles(), scanActiveAgentCLIProcs())
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	sources.populateDetail(ctx, resp)
}

func (s localAgentRelationSources) populateDetail(ctx context.Context, resp *protocol.AgyConvDetailRespPayload) {
	id := resp.ConversationID
	if resp.Error != "" || !isSafeConvID(id) {
		return
	}
	var tasks []protocol.LocalAgentTask
	var delegations map[string]agentRelation
	switch {
	case resp.Agent == "antigravity":
		tasks = s.agyTasks(ctx, "WHERE conversation_id = '"+id+"' OR (parent_conversation_id = '"+id+"' AND killed = 0)")

		// Query only Codex threads with an artifact or prompt referencing the requested parent.
		brainReference := antigravityBrainMarker + id + "/"
		where := "WHERE archived = 0 AND (instr(first_user_message, '" + brainReference +
			"') > 0 OR instr(preview, '" + brainReference + "') > 0"
		if scratch := scanScratchDelegations(s.brainDir, id); len(scratch) > 0 {
			var ids []string
			for threadID := range scratch {
				ids = append(ids, "'"+strings.TrimPrefix(threadID, "codex_")+"'")
			}
			where += " OR id IN (" + strings.Join(ids, ",") + ")"
		}
		if codexTasks := s.codexTasks(ctx, where+")"); len(codexTasks) > 0 {
			// Resolve competing artifacts consistently with the list and Codex detail.
			delegations = scanScratchDelegations(s.brainDir, "")
			tasks = append(tasks, codexTasks...)
		}
		for _, p := range s.procs {
			if p.Agent == "codex" && delegationFromText(p.Args).parentID == id {
				tasks = append(tasks, buildCodexCLITask(p, s.projects, time.Now().Unix()))
			}
		}
	case strings.HasPrefix(id, "cli_codex_"):
		for _, p := range s.procs {
			if p.Agent == "codex" && "cli_codex_"+p.PID == id {
				tasks = append(tasks, buildCodexCLITask(p, s.projects, time.Now().Unix()))
				break
			}
		}
	case strings.HasPrefix(id, "codex_"):
		threadID := strings.TrimPrefix(id, "codex_")
		if !isSafeConvID(threadID) {
			return
		}
		delegations = scanScratchDelegations(s.brainDir, "")
		// source contains both JSON subagent metadata and plain strings for other sessions.
		where := "WHERE id = '" + threadID + "' OR (archived = 0 AND (" +
			"trim(attached_thread_parent_id) = '" + threadID + "' OR " +
			"trim(json_extract(CASE WHEN json_valid(source) THEN source ELSE NULL END, '$.subagent.thread_spawn.parent_thread_id')) = '" +
			threadID + "'))"
		tasks = s.codexTasks(ctx, where)
	default:
		return
	}
	tasks = s.resolve(ctx, tasks, delegations)

	var children []protocol.LocalAgentTask
	for _, task := range tasks {
		if task.ID == id && task.ParentID != "" {
			parent := protocol.LocalAgentRelationRef{ID: task.ParentID, Agent: task.ParentAgent}
			for _, candidate := range tasks {
				if candidate.ID == task.ParentID {
					parent = localAgentRelationRef(candidate)
					break
				}
			}
			parent.RelationKind, parent.DelegationTag = task.RelationKind, task.DelegationTag
			resp.Parent = &parent
		}
		if task.ParentID == id {
			children = append(children, task)
		}
	}
	sortLocalAgentTasks(children)
	for _, child := range children[:minInt(len(children), 20)] {
		resp.Children = append(resp.Children, localAgentRelationRef(child))
	}
}

func localAgentRelationRef(task protocol.LocalAgentTask) protocol.LocalAgentRelationRef {
	return protocol.LocalAgentRelationRef{
		ID:            task.ID,
		Agent:         task.Agent,
		Title:         task.Title,
		Status:        task.Status,
		IsBlocked:     task.IsBlocked,
		BlockedReason: task.BlockedReason,
		RelationKind:  task.RelationKind,
		DelegationTag: task.DelegationTag,
		UpdatedAt:     task.UpdatedAt,
		StepCount:     task.StepCount,
	}
}
