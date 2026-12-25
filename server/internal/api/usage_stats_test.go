package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/imchao9/visor/server/internal/db"
	"github.com/imchao9/visor/server/internal/model"
	"github.com/imchao9/visor/shared/protocol"
)

func TestUsageStatsQueryDateWindows(t *testing.T) {
	now := time.Date(2026, 12, 9, 10, 15, 0, 0, time.Local)
	cases := []struct {
		query, rng, start, end string
		upperDay               int
	}{
		{"range=today", "today", "2026-12-09", "2026-12-09", 0},
		{"range=1d", "today", "2026-12-09", "2026-12-09", 0},
		{"range=yday", "yesterday", "2026-12-08", "2026-12-08", 9},
		{"range=3d", "3d", "2026-12-07", "2026-12-09", 0},
		{"range=30d", "30d", "2026-11-10", "2026-12-09", 0},
		{"range=60d", "60d", "2026-10-11", "2026-12-09", 0},
		{"range=custom&from=2026-12-07&to=2026-12-09", "custom", "2026-12-07", "2026-12-09", 10},
		{"start_date=2026-12-09&end_date=2026-12-07", "custom", "2026-12-07", "2026-12-09", 10},
		{"range=all&start_date=invalid&end_date=2026-12-07", "custom", "2026-12-07", "2026-12-07", 8},
		{"range=custom", "7d", "2026-12-03", "2026-12-09", 0},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			values, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			req, _ := parseUsageStatsQuery(values)
			window := protocol.NormalizeUsageDateWindow(req, now)
			start, err := time.ParseInLocation(time.DateOnly, tc.start, now.Location())
			if err != nil {
				t.Fatal(err)
			}
			if window.Range != tc.rng || window.StartDate != tc.start || window.EndDate != tc.end || !window.Start.Equal(start) ||
				window.ContainsUnix(start.Unix()-1) || !window.ContainsUnix(start.Unix()) {
				t.Fatalf("incorrect start or date labels: %+v", window)
			}
			if tc.upperDay == 0 {
				if !window.End.IsZero() {
					t.Fatalf("expected an open upper bound: %+v", window)
				}
			} else {
				end := time.Date(2026, 12, tc.upperDay, 0, 0, 0, 0, now.Location())
				if !window.End.Equal(end) || !window.ContainsUnix(end.Unix()-1) || window.ContainsUnix(end.Unix()) {
					t.Fatalf("incorrect exclusive end: %+v", window)
				}
			}
		})
	}
	req, _ := parseUsageStatsQuery(url.Values{"range": {"all"}})
	all := protocol.NormalizeUsageDateWindow(req, now)
	if all.Range != "all" || !all.Start.IsZero() || !all.End.IsZero() || all.StartDate != "" || all.EndDate != "" || !all.ContainsUnix(1) {
		t.Fatalf("incorrect all-time window: %+v", all)
	}
}

func TestEnrichUsageWithServerTasks_YesterdayUpperBound(t *testing.T) {
	store, err := db.Open(t.TempDir() + "/visor.db")
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	defer store.Close()

	pc, err := store.CreatePairCode(5 * time.Minute)
	if err != nil {
		t.Fatalf("pair code: %v", err)
	}
	paired, err := store.RedeemPairCode(model.PairNodeRequest{
		Code:         pc.Code,
		Name:         "Mac-Test",
		OS:           "macos",
		Capabilities: []string{"macos"},
	})
	if err != nil {
		t.Fatalf("redeem: %v", err)
	}

	// Task created now (today) should be EXCLUDED when querying yesterday window [ydayStart, todayStart).
	_, err = store.CreateTask(model.CreateTaskRequest{
		Title:        "今日任务",
		Kind:         protocol.TaskKindSingleAgent,
		ExecutorType: protocol.ExecutorCLI,
		AgentTool:    protocol.ToolCodex,
		WorkingDir:   "/work/Visor",
		NodeIDs:      []string{paired.Node.ID},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	srv := &Server{store: store}
	now := time.Now()
	yesterday := protocol.NormalizeUsageDateWindow(protocol.UsageStatsReqPayload{Range: "yesterday"}, now)
	respY := protocol.UsageStatsRespPayload{Range: "yesterday"}
	srv.enrichUsageWithServerTasks(&respY, yesterday, paired.Node.ID, nil)
	if respY.TotalTasks != 0 {
		t.Fatalf("expected 0 tasks in yesterday window for today's task, got %d", respY.TotalTasks)
	}

	today := protocol.NormalizeUsageDateWindow(protocol.UsageStatsReqPayload{Range: "today"}, now)
	respT := protocol.UsageStatsRespPayload{Range: "today"}
	srv.enrichUsageWithServerTasks(&respT, today, paired.Node.ID, nil)
	if respT.TotalTasks != 1 {
		t.Fatalf("expected 1 task in today window, got %d", respT.TotalTasks)
	}
}

type usageStatsNodeFixture struct {
	ids      []string
	request  func(string, protocol.UsageStatsReqPayload) protocol.UsageStatsRespPayload
	sessions map[string][]protocol.LocalAgentTask
}

func (f usageStatsNodeFixture) OnlineNodeIDs() []string {
	return slices.Clone(f.ids)
}

func (f usageStatsNodeFixture) RequestUsageStats(node string, req protocol.UsageStatsReqPayload, _ time.Duration) (protocol.UsageStatsRespPayload, error) {
	return f.request(node, req), nil
}

func (f usageStatsNodeFixture) GetNodeAgentSnapshot(node string) ([]protocol.LocalAgentTask, []protocol.LocalProject) {
	return f.sessions[node], nil
}

func TestUsageStatsHTTPForwardsFiltersAndMergesChoices(t *testing.T) {
	usageRespCacheMu.Lock()
	clear(usageRespCache)
	usageRespCacheMu.Unlock()
	now := time.Now()
	today := now.Format(time.DateOnly)
	weights := map[string]*protocol.UsageFilterOptionTokens{
		"usage-a": {
			Agents:   map[string]int64{"codex": 50, "omp": 30},
			Models:   map[string]int64{"gpt": 50, "provider/gemini": 30},
			Projects: map[string]int64{"Alpha": 50, "Beta": 30},
		},
		"usage-b": {
			Agents:   map[string]int64{"claude": 60, "OMP": 30},
			Models:   map[string]int64{"claude": 60, "provider/gemini": 30},
			Projects: map[string]int64{"Gamma": 60, "beta": 30},
		},
	}
	type forwarded struct {
		node string
		req  protocol.UsageStatsReqPayload
	}
	requests := make(chan forwarded, 2)
	legacyNode := ""
	nodes := usageStatsNodeFixture{
		ids: []string{"usage-b", "usage-a"},
		request: func(node string, req protocol.UsageStatsReqPayload) protocol.UsageStatsRespPayload {
			requests <- forwarded{node, req}
			if node == legacyNode {
				return protocol.UsageStatsRespPayload{Range: "7d", Totals: protocol.UsageTokenTotals{TotalTokens: 999}}
			}
			return protocol.UsageStatsRespPayload{
				Range: req.Range, StartDate: req.StartDate, EndDate: req.EndDate,
				FilterAgent: req.Agent, FilterModel: req.Model, FilterProject: req.Project,
				Totals: protocol.UsageTokenTotals{TotalTokens: 1}, TotalSessions: 1,
				FilterOptions: weights[node].Options(), FilterOptionTokens: weights[node],
			}
		},
	}
	srv := &Server{}
	get := func(query string, want protocol.UsageStatsReqPayload, wantNodes ...string) protocol.UsageStatsRespPayload {
		t.Helper()
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/stats/usage?"+query, nil)
		srv.serveUsageStats(recorder, req, nodes)
		if recorder.Code != http.StatusOK {
			t.Fatalf("HTTP status: %d", recorder.Code)
		}
		var gotNodes []string
		for len(requests) > 0 {
			forwarded := <-requests
			gotNodes = append(gotNodes, forwarded.node)
			if forwarded.req != want {
				t.Fatalf("forwarded request %+v, want %+v", forwarded.req, want)
			}
		}
		slices.Sort(gotNodes)
		if !slices.Equal(gotNodes, wantNodes) {
			t.Fatalf("forwarded to %v, want %v", gotNodes, wantNodes)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(recorder.Body.Bytes(), &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"range", "start_date", "end_date", "filter_agent", "filter_model", "filter_project", "filter_options"} {
			if _, ok := fields[key]; !ok {
				t.Errorf("missing response JSON field %q", key)
			}
		}
		if _, leaked := fields["_filter_option_tokens"]; leaked {
			t.Fatal("internal token weights appeared in the HTTP response")
		}
		var payload protocol.UsageStatsRespPayload
		if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}

	query := "range=7d&from=" + today + "&to=" + today + "&agent=%20OMP%20&model=provider%2Fgemini&project=Beta"
	want := protocol.UsageStatsReqPayload{Range: "custom", StartDate: today, EndDate: today, Agent: "omp", Model: "provider/gemini", Project: "Beta", Refresh: true}
	got := get(query+"&refresh=TrUe", want, "usage-a", "usage-b")
	if got.Range != "custom" || got.StartDate != today || got.EndDate != today || got.FilterAgent != "omp" ||
		got.FilterModel != "provider/gemini" || got.FilterProject != "Beta" || got.Totals.TotalTokens != 2 || got.TotalSessions != 2 {
		t.Fatalf("incorrect merged response: %+v", got)
	}
	choices := got.FilterOptions
	if choices == nil || !slices.Equal(choices.Agents, []string{"claude", "omp", "codex"}) ||
		!slices.Equal(choices.Models, []string{"claude", "provider/gemini", "gpt"}) ||
		!slices.Equal(choices.Projects, []string{"Beta", "Gamma", "Alpha"}) {
		t.Fatalf("incorrect multi-node option order or deduplication: %+v", choices)
	}
	if cached := get(query, protocol.UsageStatsReqPayload{}); cached.TotalSessions != 2 || cached.GeneratedAt != got.GeneratedAt {
		t.Fatalf("matching query missed the cache: %+v", cached)
	}

	// Independently vary each dimension to detect any collisions in the cache.
	for _, variant := range []struct {
		key, value string
	}{
		{"start_date", now.AddDate(0, 0, -1).Format(time.DateOnly)},
		{"end_date", now.AddDate(0, 0, 1).Format(time.DateOnly)},
		{"agent", "claude"}, {"model", "claude"}, {"project", "Gamma"},
		{"node_id", "usage-a"},
	} {
		values := url.Values{
			"start_date": {today}, "end_date": {today},
			"agent": {"omp"}, "model": {"provider/gemini"}, "project": {"Beta"},
		}
		values.Set(variant.key, variant.value)
		variantReq, nodeID := parseUsageStatsQuery(values)
		variantReq.Range = "custom"
		wantNodes := []string{"usage-a", "usage-b"}
		if nodeID != "" {
			wantNodes = []string{nodeID}
		}
		if got := get(values.Encode(), variantReq, wantNodes...); got.FilterAgent != variantReq.Agent || got.FilterModel != variantReq.Model ||
			got.FilterProject != variantReq.Project || got.StartDate != variantReq.StartDate || got.EndDate != variantReq.EndDate {
			t.Fatalf("cache reused a different %s: %+v", variant.key, got)
		}
	}
	legacyNode = "usage-b"
	if got := get(query+"&refresh=1", want, "usage-a", "usage-b"); got.Totals.TotalTokens != 1 || len(got.Notes) == 0 {
		t.Fatalf("unfiltered response from an older node affected the result: %+v", got)
	}
}

func TestUsageStatsMergeNetTokens(t *testing.T) {
	const date = "2026-12-12"
	cacheOnly := protocol.UsageDailyBucket{
		Date: "2026-12-11", Label: "12-11", OMPTokens: 12, TotalTokens: 12, CacheReadTokens: 12,
	}
	items := []protocol.UsageStatsRespPayload{
		{
			Totals: protocol.UsageTokenTotals{TotalTokens: 140, CacheReadTokens: 37},
			Daily: []protocol.UsageDailyBucket{{
				Date: date, Label: "12-12", TotalTokens: 140, CacheReadTokens: 37, NetTotalTokens: 103,
				CodexTokens: 50, ClaudeTokens: 40, AntigravityTokens: 30, OMPTokens: 20,
				NetCodexTokens: 30, NetClaudeTokens: 30, NetAntigravityTokens: 25, NetOMPTokens: 18,
			}},
		},
		{
			Totals: protocol.UsageTokenTotals{TotalTokens: 62, CacheReadTokens: 30},
			Daily: []protocol.UsageDailyBucket{{
				Date: date, Label: "12-12", TotalTokens: 50, CacheReadTokens: 18, NetTotalTokens: 32,
				CodexTokens: 20, ClaudeTokens: 15, AntigravityTokens: 10, OMPTokens: 5,
				NetCodexTokens: 11, NetClaudeTokens: 11, NetAntigravityTokens: 7, NetOMPTokens: 3,
			}, cacheOnly},
		},
		{
			Totals: protocol.UsageTokenTotals{TotalTokens: 22},
			Daily: []protocol.UsageDailyBucket{{
				Date: date, Label: "12-12", TotalTokens: 22,
				CodexTokens: 4, ClaudeTokens: 5, AntigravityTokens: 6, OMPTokens: 7,
			}},
		},
	}
	for i, cacheReads := range []int64{20, 9, 0} {
		codex := protocol.UsageTokenTotals{TotalTokens: items[i].Daily[0].CodexTokens, CacheReadTokens: cacheReads}
		items[i].ByAgent = []protocol.UsageAgentStat{{Agent: "codex", Tokens: codex}}
		items[i].ByModel = []protocol.UsageModelStat{{Agent: "codex", Model: "gpt", Tokens: codex}}
		items[i].ByProject = []protocol.UsageProjectStat{{Project: "Visor", Tokens: codex}}
	}
	wantDay := protocol.UsageDailyBucket{
		Date: date, Label: "12-12", TotalTokens: 212, CacheReadTokens: 55, NetTotalTokens: 157,
		CodexTokens: 74, ClaudeTokens: 60, AntigravityTokens: 46, OMPTokens: 32,
		NetCodexTokens: 45, NetClaudeTokens: 46, NetAntigravityTokens: 38, NetOMPTokens: 28,
	}
	for _, tc := range []struct {
		name  string
		items []protocol.UsageStatsRespPayload
	}{
		{"legacy after modern", items},
		{"legacy before modern", []protocol.UsageStatsRespPayload{items[2], items[0], items[1]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mergeUsageStatsPayloads("7d", tc.items)
			if !slices.Equal(got.Daily, []protocol.UsageDailyBucket{cacheOnly, wantDay}) {
				t.Fatalf("incorrect merged daily counts: %+v", got.Daily)
			}
			if got.Totals.TotalTokens != 224 || got.Totals.CacheReadTokens != 67 || got.Totals.NetTokens != 157 {
				t.Errorf("incorrect merged totals: %+v", got.Totals)
			}
			if len(got.ByAgent) != 1 || got.ByAgent[0].Tokens.NetTokens != 45 ||
				len(got.ByModel) != 1 || got.ByModel[0].Tokens.NetTokens != 45 ||
				len(got.ByProject) != 1 || got.ByProject[0].Tokens.NetTokens != 45 {
				t.Fatalf("incorrect merged net breakdown: agents=%+v models=%+v projects=%+v", got.ByAgent, got.ByModel, got.ByProject)
			}
		})
	}
}

func TestUsageStatsCacheBound(t *testing.T) {
	srv := &Server{}
	for i := range 70 {
		res := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/stats/usage?project=cache-test-%d", i), nil)
		srv.handleGetUsageStats(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("HTTP %d", res.Code)
		}
	}
	usageRespCacheMu.RLock()
	defer usageRespCacheMu.RUnlock()
	if got := len(usageRespCache); got != 64 {
		t.Fatalf("usage cache holds %d entries, want 64", got)
	}
}

func TestEnrichUsageWithServerTasksCrossFilters(t *testing.T) {
	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	srv := &Server{store: store}
	for _, nodeID := range []string{"task-node-a", "task-node-b"} {
		if _, err := store.CreateNodeDirect(model.Node{ID: nodeID, Name: nodeID}, nodeID+"-fixture"); err != nil {
			t.Fatal(err)
		}
	}
	nodes := usageStatsNodeFixture{sessions: map[string][]protocol.LocalAgentTask{
		"task-node-a": {
			{ID: "omp_neon", Agent: "omp", Model: "google-ai-ultra/gemini-4-neon"},
			{ID: "omp_other", Agent: "omp", Model: "google-other/gemini-4-neon"},
			{ID: "omp_unknown", Agent: "omp"},
		},
	}}

	create := func(node, agent, project, session string) model.Task {
		t.Helper()
		task, err := store.CreateTask(model.CreateTaskRequest{
			Title: "usage task", NodeIDs: []string{node}, AgentTool: agent, WorkingDir: "/work/" + project,
			ProjectName: project + " display", ProjectPath: "/work/" + project,
		})
		if err != nil {
			t.Fatal(err)
		}
		if session != "" {
			if _, err := store.UpdateSubTaskSession(task.SubTasks[0].ID, "", session); err != nil {
				t.Fatal(err)
			}
		}
		return task
	}
	match := create("task-node-a", "omp", "Alpha", "omp_neon")
	create("task-node-a", "omp", "Alpha", "omp_other")
	create("task-node-a", "omp", "Alpha", "omp_unknown")
	create("task-node-a", "omp", "Alpha", "")
	create("task-node-a", "omp", "Beta", "omp_neon")
	create("task-node-a", "codex", "Alpha", "")
	create("task-node-b", "omp", "Alpha", "omp_neon")

	now := time.Unix(match.CreatedAt, 0)
	cases := []struct {
		rangeName, node, agent, model, project string
		tasks, projects                        int
	}{
		{"3d", "task-node-a", "", "", "", 6, 2},
		{"custom", "", "omp", "", "alpha display", 5, 1},
		{"custom", "task-node-a", "omp", "", "/WORK/./ALPHA/", 4, 1},
		{"custom", "task-node-a", "omp", "gemini-4-neon", "Alpha display", 2, 1},
		{"custom", "task-node-a", "omp", "google-ai-ultra/gemini-4-neon", "Alpha display", 1, 1},
		{"custom", "task-node-a", "codex", "gemini-4-neon", "Alpha display", 0, 0},
		{"yesterday", "", "omp", "", "Alpha display", 0, 0},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%s/%s/%s/%s/%s", tc.rangeName, tc.node, tc.agent, tc.model, tc.project), func(t *testing.T) {
			req := protocol.UsageStatsReqPayload{Range: tc.rangeName}
			if tc.rangeName == "custom" {
				req.StartDate = now.Format(time.DateOnly)
			}
			window := protocol.NormalizeUsageDateWindow(req, now)
			resp := protocol.UsageStatsRespPayload{FilterAgent: tc.agent, FilterModel: tc.model, FilterProject: tc.project}
			srv.enrichUsageWithServerTasks(&resp, window, tc.node, nodes)
			if resp.TotalTasks != tc.tasks || resp.ActiveProjects != tc.projects || len(resp.ByProject) != tc.projects {
				t.Fatalf("incorrect task intersection: %+v", resp)
			}
			var projectTasks int
			for _, project := range resp.ByProject {
				projectTasks += project.Tasks
			}
			if projectTasks != tc.tasks {
				t.Errorf("incorrect project breakdown: %+v", resp.ByProject)
			}
			if tc.agent != "" && tc.tasks > 0 && (len(resp.ByAgent) != 1 || resp.ByAgent[0].Tasks != tc.tasks || resp.ByAgent[0].Agent != tc.agent) {
				t.Errorf("incorrect agent breakdown: %+v", resp.ByAgent)
			}
		})
	}
}
