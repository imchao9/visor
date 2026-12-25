package api

import (
	"fmt"
	"math"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

type cachedUsageResp struct {
	Payload   protocol.UsageStatsRespPayload
	ExpiresAt time.Time
}

type usageCacheKey struct {
	NodeID string
	Query  protocol.UsageStatsReqPayload
}

type usageStatsNodes interface {
	OnlineNodeIDs() []string
	RequestUsageStats(string, protocol.UsageStatsReqPayload, time.Duration) (protocol.UsageStatsRespPayload, error)
	GetNodeAgentSnapshot(string) ([]protocol.LocalAgentTask, []protocol.LocalProject)
}

var (
	usageRespCacheMu sync.RWMutex
	usageRespCache   = map[usageCacheKey]cachedUsageResp{}
)

func parseUsageStatsQuery(q url.Values) (protocol.UsageStatsReqPayload, string) {
	req := protocol.UsageStatsReqPayload{
		Range:     strings.TrimSpace(q.Get("range")),
		StartDate: firstNonEmptyStr(q.Get("from"), q.Get("start_date")),
		EndDate:   firstNonEmptyStr(q.Get("to"), q.Get("end_date")),
		Agent:     strings.ToLower(strings.TrimSpace(q.Get("agent"))),
		Model:     strings.TrimSpace(q.Get("model")),
		Project:   strings.TrimSpace(q.Get("project")),
		Refresh:   q.Get("refresh") == "1" || strings.EqualFold(q.Get("refresh"), "true"),
	}
	return req, strings.TrimSpace(q.Get("node_id"))
}

func (s *Server) handleGetUsageStats(w http.ResponseWriter, r *http.Request) {
	var nodes usageStatsNodes
	if s.hub != nil {
		nodes = s.hub
	}
	s.serveUsageStats(w, r, nodes)
}

func (s *Server) serveUsageStats(w http.ResponseWriter, r *http.Request, nodes usageStatsNodes) {
	req, nodeID := parseUsageStatsQuery(r.URL.Query())
	now := time.Now()
	window := protocol.NormalizeUsageDateWindow(req, now)
	req.Range, req.StartDate, req.EndDate = window.Range, "", ""
	if window.Range == "custom" {
		req.StartDate, req.EndDate = window.StartDate, window.EndDate
	}

	cacheKey := usageCacheKey{NodeID: nodeID, Query: req}
	cacheKey.Query.StartDate, cacheKey.Query.EndDate = window.StartDate, window.EndDate
	cacheKey.Query.Refresh = false
	if !req.Refresh {
		usageRespCacheMu.RLock()
		if c, ok := usageRespCache[cacheKey]; ok && now.Before(c.ExpiresAt) {
			usageRespCacheMu.RUnlock()
			writeJSON(w, http.StatusOK, c.Payload)
			return
		}
		usageRespCacheMu.RUnlock()
	}

	var targetNodes []string
	if nodeID != "" {
		targetNodes = []string{nodeID}
	} else if nodes != nil {
		targetNodes = nodes.OnlineNodeIDs()
		sort.Strings(targetNodes)
	}

	var nodePayloads []protocol.UsageStatsRespPayload
	if nodes != nil && len(targetNodes) > 0 {
		type resItem struct {
			resp protocol.UsageStatsRespPayload
			err  error
			idx  int
		}
		ch := make(chan resItem, len(targetNodes))
		for i, nid := range targetNodes {
			go func(index int, id string) {
				defer func() {
					if r := recover(); r != nil {
						RecordServerError("PANIC", "PANIC:usage_stats:"+id, "GET", "/api/v1/stats/usage", 500, fmt.Sprintf("%v", r), "")
						ch <- resItem{idx: index, err: fmt.Errorf("panic: %v", r)}
					}
				}()
				resp, err := nodes.RequestUsageStats(id, req, 12*time.Second)
				ch <- resItem{resp: resp, err: err, idx: index}
			}(i, nid)
		}
		results := make([]resItem, len(targetNodes))
		for range results {
			it := <-ch
			results[it.idx] = it
		}
		for _, it := range results {
			if it.err == nil && usageNodeMatchesRequest(it.resp, req) {
				nodePayloads = append(nodePayloads, it.resp)
			}
		}
	}

	var merged protocol.UsageStatsRespPayload
	if len(nodePayloads) == 1 {
		merged = nodePayloads[0]
	} else if len(nodePayloads) > 1 {
		merged = mergeUsageStatsPayloads(req.Range, nodePayloads)
	} else {
		merged = protocol.UsageStatsRespPayload{
			GeneratedAt:   now.Unix(),
			FilterOptions: &protocol.UsageFilterOptions{},
			ByAgent:       []protocol.UsageAgentStat{},
			ByModel:       []protocol.UsageModelStat{},
			ByProject:     []protocol.UsageProjectStat{},
			Daily:         []protocol.UsageDailyBucket{},
			Notes: []string{
				"当前暂无在线节点响应本地统计，仅展示云端任务记录；请确保 Mac 节点在线后点击刷新。",
			},
		}
	}
	merged.Range = req.Range
	merged.StartDate, merged.EndDate = window.StartDate, window.EndDate
	merged.FilterAgent, merged.FilterModel, merged.FilterProject = req.Agent, req.Model, req.Project
	if req.Range == "custom" && len(merged.Daily) == 0 {
		for _, date := range window.DenseDays() {
			merged.Daily = append(merged.Daily, protocol.UsageDailyBucket{Date: date, Label: date[5:]})
		}
	}
	if len(nodePayloads) > 0 && len(nodePayloads) < len(targetNodes) {
		merged.Notes = append(merged.Notes, "部分节点未返回符合当前筛选条件的用量统计。")
	}

	// Merge Visor dispatched task counts per project & gemini_codex mode
	s.enrichUsageWithServerTasks(&merged, window, nodeID, nodes)
	merged.FilterOptionTokens = nil

	usageRespCacheMu.Lock()
	if _, exists := usageRespCache[cacheKey]; !exists && len(usageRespCache) >= 64 {
		var oldestKey usageCacheKey
		var oldest time.Time
		for key, cached := range usageRespCache {
			if oldest.IsZero() || cached.ExpiresAt.Before(oldest) {
				oldestKey, oldest = key, cached.ExpiresAt
			}
		}
		delete(usageRespCache, oldestKey)
	}
	usageRespCache[cacheKey] = cachedUsageResp{
		Payload:   merged,
		ExpiresAt: time.Now().Add(30 * time.Second),
	}
	usageRespCacheMu.Unlock()

	writeJSON(w, http.StatusOK, merged)
}

func usageNodeMatchesRequest(resp protocol.UsageStatsRespPayload, req protocol.UsageStatsReqPayload) bool {
	// Old daemons ignore new fields. Keep their legacy ranges usable without mixing unfiltered data into a filtered view.
	if resp.FilterAgent != req.Agent || resp.FilterModel != req.Model || resp.FilterProject != req.Project {
		return false
	}
	switch req.Range {
	case "custom":
		return resp.Range == req.Range && resp.StartDate == req.StartDate && resp.EndDate == req.EndDate
	case "3d":
		return resp.Range == req.Range
	default:
		return true
	}
}

func mergeUsageStatsPayloads(rng string, items []protocol.UsageStatsRespPayload) protocol.UsageStatsRespPayload {
	out := protocol.UsageStatsRespPayload{
		Range:       rng,
		GeneratedAt: time.Now().Unix(),
		ByAgent:     []protocol.UsageAgentStat{},
		ByModel:     []protocol.UsageModelStat{},
		ByProject:   []protocol.UsageProjectStat{},
		Daily:       []protocol.UsageDailyBucket{},
	}
	agentMap := map[string]*protocol.UsageAgentStat{}
	modelMap := map[string]*protocol.UsageModelStat{}
	projMap := map[string]*protocol.UsageProjectStat{}
	projAgents := map[string]map[string]bool{}
	dailyMap := map[string]*protocol.UsageDailyBucket{}
	noteSeen := map[string]bool{}

	for _, p := range items {
		out.StartDate = firstNonEmptyStr(out.StartDate, p.StartDate)
		out.EndDate = firstNonEmptyStr(out.EndDate, p.EndDate)
		out.FilterAgent = firstNonEmptyStr(out.FilterAgent, p.FilterAgent)
		out.FilterModel = firstNonEmptyStr(out.FilterModel, p.FilterModel)
		out.FilterProject = firstNonEmptyStr(out.FilterProject, p.FilterProject)
		out.Totals.Add(p.Totals)
		out.TotalSessions += p.TotalSessions
		out.TotalSteps += p.TotalSteps
		out.TotalTasks += p.TotalTasks
		out.ActiveProjects = max(out.ActiveProjects, p.ActiveProjects)
		out.AutomationSessions += p.AutomationSessions
		out.DetailedSessions += p.DetailedSessions
		out.Quotas = append(out.Quotas, p.Quotas...)
		if out.CodexResetCredits == nil && p.CodexResetCredits != nil {
			out.CodexResetCredits = p.CodexResetCredits
		}
		if out.CodexResetFeed == nil && p.CodexResetFeed != nil {
			out.CodexResetFeed = p.CodexResetFeed
		}
		for _, n := range p.Notes {
			if !noteSeen[n] {
				noteSeen[n] = true
				out.Notes = append(out.Notes, n)
			}
		}
		for _, a := range p.ByAgent {
			cur, ok := agentMap[a.Agent]
			if !ok {
				cp := a
				agentMap[a.Agent] = &cp
			} else {
				cur.Sessions += a.Sessions
				cur.Steps += a.Steps
				cur.Tasks += a.Tasks
				cur.Tokens.Add(a.Tokens)
			}
		}
		for _, m := range p.ByModel {
			k := m.Agent + "|" + strings.ToLower(m.Model)
			cur, ok := modelMap[k]
			if !ok {
				cp := m
				modelMap[k] = &cp
			} else {
				cur.Sessions += m.Sessions
				cur.Requests += m.Requests
				cur.Tokens.Add(m.Tokens)
			}
		}
		for _, pr := range p.ByProject {
			k := strings.ToLower(pr.Project)
			cur, ok := projMap[k]
			if !ok {
				cp := pr
				projMap[k] = &cp
				projAgents[k] = map[string]bool{}
			} else {
				cur.Sessions += pr.Sessions
				cur.Steps += pr.Steps
				cur.Tasks += pr.Tasks
				cur.Tokens.Add(pr.Tokens)
				if pr.LastActiveAt > cur.LastActiveAt {
					cur.LastActiveAt = pr.LastActiveAt
				}
			}
			for _, ag := range pr.Agents {
				projAgents[k][ag] = true
			}
		}
		for _, d := range p.Daily {
			// Legacy buckets have full counts only. A cache-only bucket can have a true zero net.
			if d.NetTotalTokens == 0 && d.TotalTokens > 0 && d.CacheReadTokens == 0 {
				d.NetTotalTokens = d.TotalTokens
				d.NetCodexTokens = d.CodexTokens
				d.NetClaudeTokens = d.ClaudeTokens
				d.NetAntigravityTokens = d.AntigravityTokens
				d.NetOMPTokens = d.OMPTokens
			}
			cur, ok := dailyMap[d.Date]
			if !ok {
				cp := d
				dailyMap[d.Date] = &cp
			} else {
				cur.CodexTokens += d.CodexTokens
				cur.ClaudeTokens += d.ClaudeTokens
				cur.AntigravityTokens += d.AntigravityTokens
				cur.OMPTokens += d.OMPTokens
				cur.TotalTokens += d.TotalTokens
				cur.CacheReadTokens += d.CacheReadTokens
				cur.NetCodexTokens += d.NetCodexTokens
				cur.NetClaudeTokens += d.NetClaudeTokens
				cur.NetAntigravityTokens += d.NetAntigravityTokens
				cur.NetOMPTokens += d.NetOMPTokens
				cur.NetTotalTokens += d.NetTotalTokens
				cur.Sessions += d.Sessions
				cur.Steps += d.Steps
				cur.EstimatedCostUSD += d.EstimatedCostUSD
			}
		}
	}

	out.Totals.Finalize()
	for _, k := range []string{"codex", "antigravity", "claude", protocol.ToolOMP} {
		if a, ok := agentMap[k]; ok {
			a.Tokens.Finalize()
			out.ByAgent = append(out.ByAgent, *a)
		}
	}
	for _, m := range modelMap {
		m.Tokens.Finalize()
		out.ByModel = append(out.ByModel, *m)
	}
	sort.Slice(out.ByModel, func(i, j int) bool {
		return out.ByModel[i].Tokens.TotalTokens > out.ByModel[j].Tokens.TotalTokens
	})
	for k, pr := range projMap {
		pr.Tokens.Finalize()
		ags := make([]string, 0, len(projAgents[k]))
		for ag := range projAgents[k] {
			ags = append(ags, ag)
		}
		sort.Strings(ags)
		pr.Agents = ags
		out.ByProject = append(out.ByProject, *pr)
	}
	sort.Slice(out.ByProject, func(i, j int) bool {
		if out.ByProject[i].Tokens.TotalTokens != out.ByProject[j].Tokens.TotalTokens {
			return out.ByProject[i].Tokens.TotalTokens > out.ByProject[j].Tokens.TotalTokens
		}
		return out.ByProject[i].Sessions > out.ByProject[j].Sessions
	})
	out.FilterOptions = mergeUsageFilterOptions(items)
	out.ActiveProjects = max(out.ActiveProjects, len(out.ByProject))
	if out.FilterAgent == "" && out.FilterModel == "" && out.FilterProject == "" {
		if out.FilterOptions != nil {
			out.ActiveProjects = max(out.ActiveProjects, len(out.FilterOptions.Projects))
		}
		if len(out.ByProject) > 40 {
			out.ByProject = out.ByProject[:40]
		}
	}
	for _, d := range dailyMap {
		d.EstimatedCostUSD = math.Round(d.EstimatedCostUSD*10000) / 10000
		d.EstimatedCostCNY = math.Round(d.EstimatedCostUSD*7.25*100) / 100
		out.Daily = append(out.Daily, *d)
	}
	sort.Slice(out.Daily, func(i, j int) bool {
		return out.Daily[i].Date < out.Daily[j].Date
	})
	return out
}

func mergeUsageFilterOptions(items []protocol.UsageStatsRespPayload) *protocol.UsageFilterOptions {
	tokens := protocol.UsageFilterOptionTokens{
		Agents: map[string]int64{}, Models: map[string]int64{}, Projects: map[string]int64{},
	}
	haveOptions := false
	merge := func(dst, src map[string]int64, names []string) {
		for _, name := range names {
			dst[name] += 0
		}
		for name, total := range src {
			dst[name] += total
		}
	}
	for _, item := range items {
		if item.FilterOptions == nil && item.FilterOptionTokens == nil {
			continue
		}
		haveOptions = true
		var options protocol.UsageFilterOptions
		if item.FilterOptions != nil {
			options = *item.FilterOptions
		}
		var weights protocol.UsageFilterOptionTokens
		if item.FilterOptionTokens != nil {
			weights = *item.FilterOptionTokens
		}
		merge(tokens.Agents, weights.Agents, options.Agents)
		merge(tokens.Models, weights.Models, options.Models)
		merge(tokens.Projects, weights.Projects, options.Projects)
	}
	if !haveOptions {
		return nil
	}
	return tokens.Options()
}

func (s *Server) enrichUsageWithServerTasks(resp *protocol.UsageStatsRespPayload, window protocol.UsageDateWindow, filterNodeID string, nodes usageStatsNodes) {
	if s.store == nil || resp == nil {
		return
	}
	tasks, err := s.store.ListTasks("", "")
	if err != nil {
		return
	}
	filters := protocol.UsageStatsReqPayload{Agent: resp.FilterAgent, Model: resp.FilterModel, Project: resp.FilterProject}
	filtered := filters.HasFilters()
	projIdx := map[string]int{}
	activeProjects := map[string]bool{}
	if !filtered && resp.FilterOptions != nil {
		for _, name := range resp.FilterOptions.Projects {
			activeProjects[strings.ToLower(name)] = true
		}
	}
	for i, p := range resp.ByProject {
		key := strings.ToLower(strings.TrimSpace(p.Project))
		projIdx[key] = i
		activeProjects[key] = true
	}
	agentIdx := map[string]int{}
	for i, a := range resp.ByAgent {
		agentIdx[strings.ToLower(strings.TrimSpace(a.Agent))] = i
	}

	nodeSessions := map[string]map[string]protocol.LocalAgentTask{}
	displayNames := map[string]string{
		protocol.ToolCodex: "Codex", protocol.ToolClaude: "Claude Code",
		protocol.ToolAntigravity: "Antigravity", protocol.ToolOMP: "OMP",
	}
	for _, t := range tasks {
		if !window.ContainsUnix(t.CreatedAt) {
			continue
		}
		for _, st := range t.SubTasks {
			if filterNodeID != "" && st.NodeID != filterNodeID {
				continue
			}
			tool := strings.ToLower(firstNonEmptyStr(st.AgentTool, t.AgentTool))
			projName, projPath, projectRoot := usageTaskProject(t, st)
			if !filters.MatchesAgentProject(tool, projName, projPath) &&
				!filters.MatchesAgentProject(tool, projName, projectRoot) {
				continue
			}

			if filters.Model != "" {
				// The task table has no model column. A model from the exact bound node session
				// is usable when present; an unbound task cannot contribute to this filtered view.
				if st.ConversationID == "" || nodes == nil {
					continue
				}
				sessions, ok := nodeSessions[st.NodeID]
				if !ok {
					sessions = map[string]protocol.LocalAgentTask{}
					agents, _ := nodes.GetNodeAgentSnapshot(st.NodeID)
					for _, agent := range agents {
						sessions[agent.ID] = agent
					}
					nodeSessions[st.NodeID] = sessions
				}
				session := sessions[st.ConversationID]
				if strings.TrimSpace(session.Model) == "" || !filters.MatchesModel(session.Model) {
					continue
				}
			}

			resp.TotalTasks++
			if idx, ok := agentIdx[tool]; ok {
				resp.ByAgent[idx].Tasks++
			} else if tool == protocol.ToolGeminiCodex {
				agentIdx[tool] = len(resp.ByAgent)
				resp.ByAgent = append(resp.ByAgent, protocol.UsageAgentStat{
					Agent: tool, DisplayName: "Gemini → Codex", Tasks: 1,
					Note: "协同委派任务次数（底层 Codex 消耗已计入 Codex Token）",
				})
			} else if filtered && tool != "" {
				agentIdx[tool] = len(resp.ByAgent)
				resp.ByAgent = append(resp.ByAgent, protocol.UsageAgentStat{
					Agent: tool, DisplayName: firstNonEmptyStr(displayNames[tool], tool), Tasks: 1,
				})
			}

			if projName != "" && projName != "." && projName != "/" {
				k := strings.ToLower(projName)
				activeProjects[k] = true
				if idx, ok := projIdx[k]; ok {
					resp.ByProject[idx].Tasks++
					project := &resp.ByProject[idx]
					if tool != "" && !slices.Contains(project.Agents, tool) {
						project.Agents = append(project.Agents, tool)
						sort.Strings(project.Agents)
					}
					if t.UpdatedAt > resp.ByProject[idx].LastActiveAt {
						resp.ByProject[idx].LastActiveAt = t.UpdatedAt
					}
				} else if filtered || len(resp.ByProject) < 40 {
					project := protocol.UsageProjectStat{
						Project:      projName,
						ProjectPath:  projPath,
						Tasks:        1,
						LastActiveAt: t.UpdatedAt,
					}
					if tool != "" {
						project.Agents = []string{tool}
					}
					resp.ByProject = append(resp.ByProject, project)
					projIdx[k] = len(resp.ByProject) - 1
				}
			}
		}
	}
	resp.ActiveProjects = max(resp.ActiveProjects, len(activeProjects))
}

func usageTaskProject(task model.Task, sub model.SubTask) (name, path, root string) {
	taskPath := strings.TrimSpace(task.ProjectPath)
	path = strings.TrimSpace(sub.WorkingDir)
	switch {
	case sub.ProjectID != "" && task.ProjectID != "":
		if sub.ProjectID == task.ProjectID {
			name, root = task.ProjectName, taskPath
		}
	case taskPath == "" || path == "":
		name, root = task.ProjectName, taskPath
	default:
		dir, parent := strings.ToLower(filepath.Clean(path)), strings.ToLower(filepath.Clean(taskPath))
		if dir == parent || strings.HasPrefix(dir, parent+string(filepath.Separator)) {
			name, root = task.ProjectName, taskPath
		}
	}
	path = firstNonEmptyStr(path, root)
	name = strings.TrimSpace(name)
	if path != "" {
		path = filepath.Clean(path)
		if name == "" {
			name = filepath.Base(path)
		}
	}
	return name, path, root
}
