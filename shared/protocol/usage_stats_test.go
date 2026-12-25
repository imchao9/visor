package protocol

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestUsageTokenTotalsComputedNetTokens(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tokens UsageTokenTotals
		want   int64
	}{
		{"detailed", UsageTokenTotals{InputTokens: 20, CacheReadTokens: 80, CacheWriteTokens: 5, OutputTokens: 10, TotalTokens: 115}, 35},
		{"total only", UsageTokenTotals{TotalTokens: 42}, 42},
		{"cache only", UsageTokenTotals{TotalTokens: 80, CacheReadTokens: 80}, 0},
		{"cache reads exceed total", UsageTokenTotals{InputTokens: 4, CacheReadTokens: 80, CacheWriteTokens: 5, OutputTokens: 3, TotalTokens: 10}, 12},
		{"missing total", UsageTokenTotals{InputTokens: 4, OutputTokens: 5, CacheReadTokens: 80}, 9},
		{"negative fallback", UsageTokenTotals{TotalTokens: -1, InputTokens: -10, CacheWriteTokens: 1, OutputTokens: 2}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.tokens.ComputedNetTokens(); got != tc.want {
				t.Errorf("ComputedNetTokens() = %d, want %d", got, tc.want)
			}
			tc.tokens.NetTokens = -1
			tc.tokens.Finalize()
			if got := tc.tokens.NetTokens; got != tc.want {
				t.Errorf("Finalize() set NetTokens = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestUsageStatsNetTokensJSON(t *testing.T) {
	const wire = `{"totals":{"total_tokens":20,"net_tokens":15},"daily":[{"cache_read_tokens":5,"net_codex_tokens":2,"net_claude_tokens":3,"net_antigravity_tokens":4,"net_omp_tokens":6,"net_total_tokens":15}]}`
	var payload UsageStatsRespPayload
	if err := json.Unmarshal([]byte(wire), &payload); err != nil {
		t.Fatal(err)
	}
	wantDay := UsageDailyBucket{CacheReadTokens: 5, NetCodexTokens: 2, NetClaudeTokens: 3, NetAntigravityTokens: 4, NetOMPTokens: 6, NetTotalTokens: 15}
	if payload.Totals.NetTokens != 15 || len(payload.Daily) != 1 || payload.Daily[0] != wantDay {
		t.Fatalf("incorrect net token fields: totals=%+v daily=%+v", payload.Totals, payload.Daily)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip UsageStatsRespPayload
	if err := json.Unmarshal(data, &roundTrip); err != nil || !reflect.DeepEqual(roundTrip, payload) {
		t.Fatalf("incorrect net token JSON round trip: %s, err=%v", data, err)
	}
}

func TestUsageStatsRequestJSON(t *testing.T) {
	for _, tc := range []struct {
		wire string
		want UsageStatsReqPayload
	}{
		{`{"range":"7d","refresh":true}`, UsageStatsReqPayload{Range: "7d", Refresh: true}},
		{`{"range":"custom","start_date":"2026-12-05","end_date":"2026-12-07","agent":"omp","model":"google-ai-ultra/gemini-4-neon","project":"/work/Visor","refresh":true}`,
			UsageStatsReqPayload{Range: "custom", StartDate: "2026-12-05", EndDate: "2026-12-07",
				Agent: "omp", Model: "google-ai-ultra/gemini-4-neon", Project: "/work/Visor", Refresh: true}},
	} {
		var got UsageStatsReqPayload
		if err := json.Unmarshal([]byte(tc.wire), &got); err != nil || got != tc.want {
			t.Fatalf("decoded request: %+v, want %+v, err=%v", got, tc.want, err)
		}
		data, err := json.Marshal(got)
		if err != nil || string(data) != tc.wire {
			t.Fatalf("encoded request: %s, want %s, err=%v", data, tc.wire, err)
		}
	}
}

func TestUsageStatsResponseJSON(t *testing.T) {
	var legacy map[string]json.RawMessage
	data, err := json.Marshal(UsageStatsRespPayload{Range: "7d"})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &legacy); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"range", "totals", "total_sessions", "total_steps", "total_tasks", "active_projects", "by_agent", "by_model", "by_project", "daily"} {
		if _, ok := legacy[key]; !ok {
			t.Errorf("legacy JSON is missing %q", key)
		}
	}
	for _, key := range []string{"start_date", "end_date", "filter_agent", "filter_model", "filter_project", "filter_options"} {
		if _, ok := legacy[key]; ok {
			t.Errorf("unset field %q should be omitted", key)
		}
	}

	raw := `{"range":"custom","start_date":"2026-12-05","end_date":"2026-12-07","filter_agent":"omp","filter_model":"gemini","filter_project":"Visor","filter_options":{"agents":["omp"],"models":["google/gemini"],"projects":["Visor"]}}`
	var got UsageStatsRespPayload
	want := UsageStatsRespPayload{
		Range: "custom", StartDate: "2026-12-05", EndDate: "2026-12-07",
		FilterAgent: "omp", FilterModel: "gemini", FilterProject: "Visor",
		FilterOptions: &UsageFilterOptions{Agents: []string{"omp"}, Models: []string{"google/gemini"}, Projects: []string{"Visor"}},
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("decoded response: %+v, want %+v, err=%v", got, want, err)
	}
}
