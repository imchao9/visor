package protocol

import (
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// UsageStatsReqPayload requests local token, cost, quota, and project analytics from a node.
type UsageStatsReqPayload struct {
	Range     string `json:"range,omitempty"`      // "today" | "yesterday" | "3d" | "7d" | "30d" | "60d" | "all" | "custom"
	StartDate string `json:"start_date,omitempty"` // YYYY-MM-DD inclusive
	EndDate   string `json:"end_date,omitempty"`   // YYYY-MM-DD inclusive
	Agent     string `json:"agent,omitempty"`
	Model     string `json:"model,omitempty"`
	Project   string `json:"project,omitempty"`
	Refresh   bool   `json:"refresh,omitempty"`
}

// UsageDateWindow holds local calendar boundaries; End is exclusive. A zero boundary is open.
type UsageDateWindow struct {
	Range      string
	Start, End time.Time
	StartDate  string
	EndDate    string
}

// NormalizeUsageDateWindow resolves presets and inclusive custom dates in now's time zone.
func NormalizeUsageDateWindow(req UsageStatsReqPayload, now time.Time) UsageDateWindow {
	loc := now.Location()
	start, startErr := time.ParseInLocation(time.DateOnly, strings.TrimSpace(req.StartDate), loc)
	end, endErr := time.ParseInLocation(time.DateOnly, strings.TrimSpace(req.EndDate), loc)
	if startErr == nil || endErr == nil {
		if startErr != nil {
			start = end
		}
		if endErr != nil {
			end = start
		}
		if start.After(end) {
			start, end = end, start
		}
		return UsageDateWindow{
			Range: "custom", Start: start, End: end.AddDate(0, 0, 1),
			StartDate: start.Format(time.DateOnly), EndDate: end.Format(time.DateOnly),
		}
	}

	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	window := UsageDateWindow{EndDate: today.Format(time.DateOnly)}
	switch strings.ToLower(strings.TrimSpace(req.Range)) {
	case "today", "1d":
		window.Range, window.Start = "today", today
	case "yesterday", "yday":
		window.Range, window.Start, window.End = "yesterday", today.AddDate(0, 0, -1), today
		window.EndDate = window.Start.Format(time.DateOnly)
	case "3d":
		window.Range, window.Start = "3d", today.AddDate(0, 0, -2)
	case "30d":
		window.Range, window.Start = "30d", today.AddDate(0, 0, -29)
	case "60d":
		window.Range, window.Start = "60d", today.AddDate(0, 0, -59)
	case "all":
		return UsageDateWindow{Range: "all"}
	default:
		window.Range, window.Start = "7d", today.AddDate(0, 0, -6)
	}
	window.StartDate = window.Start.Format(time.DateOnly)
	return window
}

// ContainsUnix checks a source timestamp. Zero is used by sources with no recorded timestamp.
func (w UsageDateWindow) ContainsUnix(ts int64) bool {
	if w.Range == "all" {
		return true
	}
	if ts == 0 {
		return false
	}
	t := time.Unix(ts, 0)
	return !t.Before(w.Start) && (w.End.IsZero() || t.Before(w.End))
}

// DenseDays returns the dates to prefill. All-time and long custom windows use days with data.
func (w UsageDateWindow) DenseDays() []string {
	if w.EndDate == "" {
		return nil
	}
	end, err := time.ParseInLocation(time.DateOnly, w.EndDate, w.Start.Location())
	if err != nil || !end.Before(w.Start.AddDate(0, 0, 90)) {
		return nil
	}
	var dates []string
	for day := w.Start; !day.After(end); day = day.AddDate(0, 0, 1) {
		dates = append(dates, day.Format(time.DateOnly))
	}
	return dates
}

func (r UsageStatsReqPayload) HasFilters() bool {
	return r.Agent != "" || r.Model != "" || r.Project != ""
}

func (r UsageStatsReqPayload) MatchesAgentProject(agent, project, projectPath string) bool {
	return (r.Agent == "" || strings.EqualFold(r.Agent, agent)) &&
		(r.Project == "" || strings.EqualFold(r.Project, project) ||
			(projectPath != "" && strings.EqualFold(filepath.Clean(r.Project), filepath.Clean(projectPath))))
}

// MatchesModel accepts a full model ID or its unqualified name. Two full IDs retain their provider identity.
func (r UsageStatsReqPayload) MatchesModel(model string) bool {
	filter := strings.TrimSpace(r.Model)
	model = strings.TrimSpace(model)
	if filter == "" || strings.EqualFold(filter, model) {
		return true
	}
	if model == "" {
		return false
	}
	fi, mi := strings.LastIndexByte(filter, '/'), strings.LastIndexByte(model, '/')
	return (fi < 0 || mi < 0) && strings.EqualFold(filter[fi+1:], model[mi+1:])
}

// UsageFilterOptions lists the available choices for the selected dates.
type UsageFilterOptions struct {
	Agents   []string `json:"agents,omitempty"`
	Models   []string `json:"models,omitempty"`
	Projects []string `json:"projects,omitempty"`
}

// UsageFilterOptionTokens carries unfiltered weights between daemons and the API server.
type UsageFilterOptionTokens struct {
	Agents   map[string]int64 `json:"agents,omitempty"`
	Models   map[string]int64 `json:"models,omitempty"`
	Projects map[string]int64 `json:"projects,omitempty"`
}

func (t UsageFilterOptionTokens) Options() *UsageFilterOptions {
	agents := sortUsageOptions(t.Agents)
	for i, agent := range agents {
		agents[i] = strings.ToLower(agent)
	}
	return &UsageFilterOptions{
		Agents:   agents,
		Models:   sortUsageOptions(t.Models),
		Projects: sortUsageOptions(t.Projects),
	}
}

func sortUsageOptions(tokens map[string]int64) []string {
	type option struct {
		name   string
		tokens int64
	}
	byName := make(map[string]option, len(tokens))
	for name, total := range tokens {
		key := strings.ToLower(name)
		value := byName[key]
		if value.name == "" || name < value.name {
			value.name = name
		}
		value.tokens += total
		byName[key] = value
	}
	keys := make([]string, 0, len(byName))
	for key := range byName {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := byName[keys[i]], byName[keys[j]]
		if a.tokens != b.tokens {
			return a.tokens > b.tokens
		}
		return keys[i] < keys[j]
	})
	for i, key := range keys {
		keys[i] = byName[key].name
	}
	return keys
}

// UsageTokenTotals represents normalized token usage across providers.
// InputTokens is always fresh (uncached) input tokens; TotalInput = InputTokens + CacheReadTokens + CacheWriteTokens.
type UsageTokenTotals struct {
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	CacheReadTokens  int64   `json:"cache_read_tokens"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens,omitempty"`
	TotalTokens      int64   `json:"total_tokens"`
	NetTokens        int64   `json:"net_tokens,omitempty"`
	CacheHitRate     float64 `json:"cache_hit_rate"` // 0..100 percentage
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
	EstimatedCostCNY float64 `json:"estimated_cost_cny"`
}

// Add merges another UsageTokenTotals into t and recomputes derived ratios.
func (t *UsageTokenTotals) Add(other UsageTokenTotals) {
	t.InputTokens += other.InputTokens
	t.OutputTokens += other.OutputTokens
	t.CacheReadTokens += other.CacheReadTokens
	t.CacheWriteTokens += other.CacheWriteTokens
	t.ReasoningTokens += other.ReasoningTokens
	t.TotalTokens += other.TotalTokens
	t.EstimatedCostUSD += other.EstimatedCostUSD
	t.Finalize()
}

// ComputedNetTokens returns processed tokens excluding cache reads.
func (t UsageTokenTotals) ComputedNetTokens() int64 {
	if t.TotalTokens > 0 {
		if net := t.TotalTokens - t.CacheReadTokens; net >= 0 {
			return net
		}
	}
	return max(0, t.InputTokens+t.CacheWriteTokens+t.OutputTokens)
}

// Finalize recomputes net tokens, cache hit rate, and CNY cost from USD cost.
func (t *UsageTokenTotals) Finalize() {
	t.NetTokens = t.ComputedNetTokens()
	totalIn := t.InputTokens + t.CacheReadTokens + t.CacheWriteTokens
	if totalIn > 0 {
		t.CacheHitRate = math.Round((float64(t.CacheReadTokens)/float64(totalIn))*1000) / 10
	} else {
		t.CacheHitRate = 0
	}
	t.EstimatedCostUSD = math.Round(t.EstimatedCostUSD*10000) / 10000
	t.EstimatedCostCNY = math.Round(t.EstimatedCostUSD*7.25*100) / 100
}

// UsageAgentStat summarizes activity & token spend for one local AI tool (codex, claude, antigravity, gemini_codex).
type UsageAgentStat struct {
	Agent        string           `json:"agent"`
	DisplayName  string           `json:"display_name"`
	ActiveModel  string           `json:"active_model,omitempty"`
	Provider     string           `json:"provider,omitempty"`
	Sessions     int              `json:"sessions"`
	Steps        int              `json:"steps,omitempty"`
	Tasks        int              `json:"tasks,omitempty"`
	TokenTracked bool             `json:"token_tracked"`
	Note         string           `json:"note,omitempty"`
	Tokens       UsageTokenTotals `json:"tokens"`
}

// UsageModelStat summarizes token usage and estimated cost for one model.
type UsageModelStat struct {
	Provider string           `json:"provider,omitempty"`
	Agent    string           `json:"agent"`
	Model    string           `json:"model"`
	Sessions int              `json:"sessions"`
	Requests int              `json:"requests,omitempty"`
	Tokens   UsageTokenTotals `json:"tokens"`
}

// UsageProjectStat summarizes token usage, sessions, steps, and Visor tasks for one project.
type UsageProjectStat struct {
	Project      string           `json:"project"`
	ProjectPath  string           `json:"project_path,omitempty"`
	Sessions     int              `json:"sessions"`
	Steps        int              `json:"steps,omitempty"`
	Tasks        int              `json:"tasks,omitempty"`
	Agents       []string         `json:"agents,omitempty"`
	LastActiveAt int64            `json:"last_active_at,omitempty"`
	Tokens       UsageTokenTotals `json:"tokens"`
}

// UsageDailyBucket represents one calendar day of activity and token spend.
type UsageDailyBucket struct {
	OMPTokens            int64   `json:"omp_tokens,omitempty"`
	Date                 string  `json:"date"`  // YYYY-MM-DD
	Label                string  `json:"label"` // MM-DD
	CodexTokens          int64   `json:"codex_tokens"`
	ClaudeTokens         int64   `json:"claude_tokens"`
	AntigravityTokens    int64   `json:"antigravity_tokens"`
	TotalTokens          int64   `json:"total_tokens"`
	CacheReadTokens      int64   `json:"cache_read_tokens,omitempty"`
	NetCodexTokens       int64   `json:"net_codex_tokens,omitempty"`
	NetClaudeTokens      int64   `json:"net_claude_tokens,omitempty"`
	NetAntigravityTokens int64   `json:"net_antigravity_tokens,omitempty"`
	NetOMPTokens         int64   `json:"net_omp_tokens,omitempty"`
	NetTotalTokens       int64   `json:"net_total_tokens,omitempty"`
	Sessions             int     `json:"sessions"`
	Steps                int     `json:"steps,omitempty"`
	EstimatedCostUSD     float64 `json:"estimated_cost_usd"`
	EstimatedCostCNY     float64 `json:"estimated_cost_cny"`
}

// UsageQuotaInfo exposes real subscription/rate-limit window utilization from Antigravity (agy CLI)
// and Codex (official backend API or local rollout logs).
type UsageQuotaInfo struct {
	Agent            string  `json:"agent"`               // "codex" | "antigravity"
	Group            string  `json:"group,omitempty"`     // e.g. "Gemini Models" | "Claude and GPT models" | "Codex"
	Label            string  `json:"label"`               // e.g. "5 小时额度" | "7 天周额度"
	Window           string  `json:"window,omitempty"`    // "5h" | "weekly" | "extra"
	PlanType         string  `json:"plan_type,omitempty"` // e.g. "pro"
	UsedPercent      float64 `json:"used_percent"`        // 0..100
	RemainingPercent float64 `json:"remaining_percent"`   // 0..100
	WindowMinutes    int     `json:"window_minutes,omitempty"`
	ResetsAt         int64   `json:"resets_at,omitempty"`
	Source           string  `json:"source,omitempty"` // "agy_cli" | "codex_api" | "codex_rollout"
}

// UsageResetCreditInfo summarizes Codex rate-limit reset credits (Quosparr-style).
type UsageResetCreditInfo struct {
	AvailableCount int    `json:"available_count"`
	NextExpiresAt  int64  `json:"next_expires_at,omitempty"`
	Title          string `json:"title,omitempty"`
}

// UsageResetFeedInfo summarizes the public didcodexreset.com global reset status feed.
type UsageResetFeedInfo struct {
	ResetToday     bool   `json:"reset_today"`
	LastResetAt    int64  `json:"last_reset_at,omitempty"`
	LastResetLabel string `json:"last_reset_label,omitempty"`
}

// UsageStatsRespPayload is returned by daemon (and aggregated by server) for the Usage & Project Analytics view.
type UsageStatsRespPayload struct {
	Range              string                   `json:"range"`
	StartDate          string                   `json:"start_date,omitempty"`
	EndDate            string                   `json:"end_date,omitempty"`
	FilterAgent        string                   `json:"filter_agent,omitempty"`
	FilterModel        string                   `json:"filter_model,omitempty"`
	FilterProject      string                   `json:"filter_project,omitempty"`
	FilterOptions      *UsageFilterOptions      `json:"filter_options,omitempty"`
	FilterOptionTokens *UsageFilterOptionTokens `json:"_filter_option_tokens,omitempty"` // node-to-server only
	NodeID             string                   `json:"node_id,omitempty"`
	NodeName           string                   `json:"node_name,omitempty"`
	GeneratedAt        int64                    `json:"generated_at"`
	Totals             UsageTokenTotals         `json:"totals"`
	TotalSessions      int                      `json:"total_sessions"`
	TotalSteps         int                      `json:"total_steps"`
	TotalTasks         int                      `json:"total_tasks"`
	ActiveProjects     int                      `json:"active_projects"`
	AutomationSessions int                      `json:"automation_sessions,omitempty"`
	DetailedSessions   int                      `json:"detailed_sessions,omitempty"` // sessions with full input/cache/output breakdown
	ByAgent            []UsageAgentStat         `json:"by_agent"`
	ByModel            []UsageModelStat         `json:"by_model"`
	ByProject          []UsageProjectStat       `json:"by_project"`
	Daily              []UsageDailyBucket       `json:"daily"`
	Quotas             []UsageQuotaInfo         `json:"quotas,omitempty"`
	CodexResetCredits  *UsageResetCreditInfo    `json:"codex_reset_credits,omitempty"`
	CodexResetFeed     *UsageResetFeedInfo      `json:"codex_reset_feed,omitempty"`
	Notes              []string                 `json:"notes,omitempty"`
	Error              string                   `json:"error,omitempty"`
}
