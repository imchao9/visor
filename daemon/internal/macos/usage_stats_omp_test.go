package macos

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

func TestOMPUsageStatsDeduplicateMessagesAndSubagents(t *testing.T) {
	now := time.Date(2026, 12, 12, 11, 30, 0, 0, time.UTC)
	root := t.TempDir()
	cwd := filepath.Join(root, "Visor")
	const parentFile = "--encoded-cwd--/parent.jsonl"
	const forkFile = "--encoded-cwd--/fork.jsonl"

	header := func(id string) string {
		return fmt.Sprintf("{\"type\":\"session\",\"version\":3,\"id\":%q,\"timestamp\":\"2026-12-12T10:00:00Z\",\"cwd\":%q}\n", id, cwd)
	}
	const first = `{"type":"message","id":"a1","timestamp":"2026-12-12T10:01:00Z","message":{"role":"assistant","model":"gemini-4-neon","provider":"google-ai-ultra","content":"reply","usage":{"input":40,"output":11,"cacheRead":20,"cacheWrite":8,"reasoningTokens":4,"totalTokens":79,"cost":{"total":0.00402}}}}` + "\n"
	const next = `{"type":"message","id":"a2","timestamp":"2026-12-12T10:02:00Z","message":{"role":"assistant","model":"google-ai-ultra/gemini-4-neon","content":"follow up","usage":{"input":2,"output":3,"totalTokens":8,"cost":0.00003}}}` + "\n"
	const child = `{"type":"message","id":"c1","timestamp":"2026-12-12T10:03:00Z","message":{"role":"assistant","provider":"minimax","model":"MiniMax-M2","usage":{"input":3,"output":2,"cacheRead":1,"totalTokens":6,"cost":{"total":0.00102}}}}` + "\n"
	const ignored = `{"type":"message","id":"u1","timestamp":"2026-12-12T10:01:00Z","message":{"role":"user","usage":{"totalTokens":9999}}}
{"type":"message","id":"old","timestamp":"2026-12-11T10:01:00Z","message":{"role":"assistant","usage":{"totalTokens":8888}}}
{"type":"message","id":"rollup","timestamp":"2026-12-12T10:01:00Z","message":{"role":"toolResult","usage":{"totalTokens":7777}}}
`
	writeOMPFixture(t, root, parentFile, header(ompTestSessionID)+first+first+next+ignored, now)
	writeOMPFixture(t, root, forkFile, header("00000000-0000-4000-8000-000000000005")+first+next, now.Add(-time.Second))
	childHeader := header("00000000-0000-4000-8000-000000000006")
	writeOMPFixture(t, root, "--encoded-cwd--/parent/child.jsonl", childHeader+child, now)
	writeOMPFixture(t, root, "--encoded-cwd--/fork/child.jsonl", childHeader+child, now)

	resp := collectLocalUsageStatsWithOptions("today", usageScanOptions{OMPSessionsDir: root, Now: now})
	var agent protocol.UsageAgentStat
	for _, a := range resp.ByAgent {
		if a.Agent == protocol.ToolOMP {
			agent = a
		} else if a.Tokens.TotalTokens != 0 {
			t.Errorf("OMP usage leaked into %s", a.Agent)
		}
	}
	tokens := agent.Tokens
	if agent.Agent != protocol.ToolOMP || agent.Sessions != 2 || !agent.TokenTracked ||
		agent.Provider != "minimax" || agent.ActiveModel != "minimax/MiniMax-M2" ||
		tokens.InputTokens != 45 || tokens.OutputTokens != 16 || tokens.CacheReadTokens != 21 ||
		tokens.CacheWriteTokens != 8 || tokens.ReasoningTokens != 4 || tokens.TotalTokens != 93 || tokens.NetTokens != 72 || tokens.EstimatedCostUSD != 0.0051 {
		t.Fatalf("wrong OMP aggregate: %+v", agent)
	}
	if resp.TotalSessions != 2 || resp.DetailedSessions != 2 || resp.Totals != tokens ||
		len(resp.Daily) != 1 || resp.Daily[0].OMPTokens != 93 || resp.Daily[0].TotalTokens != 93 ||
		resp.Daily[0].CacheReadTokens != 21 || resp.Daily[0].NetOMPTokens != 72 || resp.Daily[0].NetTotalTokens != 72 ||
		len(resp.ByProject) != 1 || resp.ByProject[0].Tokens.NetTokens != 72 || !slices.Equal(resp.ByProject[0].Agents, []string{protocol.ToolOMP}) {
		t.Fatalf("wrong OMP display buckets: %+v", resp)
	}
	if len(resp.ByModel) != 2 {
		t.Fatalf("wrong model buckets: %+v", resp.ByModel)
	}
	model := resp.ByModel[0]
	if model.Agent != protocol.ToolOMP || model.Model != "google-ai-ultra/gemini-4-neon" ||
		model.Provider != "google-ai-ultra" || model.Requests != 2 || model.Sessions != 1 || model.Tokens.TotalTokens != 87 || model.Tokens.NetTokens != 67 {
		t.Fatalf("wrong model aggregate: %+v", model)
	}
}
