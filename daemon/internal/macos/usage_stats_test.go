package macos

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/imchao9/visor/shared/protocol"
	_ "modernc.org/sqlite"
)

func pbVarint(v uint64) []byte {
	var out []byte
	for {
		b := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			b |= 0x80
		}
		out = append(out, b)
		if v == 0 {
			break
		}
	}
	return out
}

func pbTagVarint(field uint64, val uint64) []byte {
	out := pbVarint((field << 3) | 0)
	out = append(out, pbVarint(val)...)
	return out
}

func pbTagBytes(field uint64, data []byte) []byte {
	out := pbVarint((field << 3) | 2)
	out = append(out, pbVarint(uint64(len(data)))...)
	out = append(out, data...)
	return out
}

func TestCollectLocalUsageStatsWithFixtures(t *testing.T) {
	sqliteBin := findSQLiteBin()
	if sqliteBin == "" {
		t.Skip("sqlite3 binary unavailable")
	}

	tmp := t.TempDir()
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.Local)
	tsNow := now.Unix()
	tsOld := now.AddDate(0, 0, -45).Unix()

	// 1. Codex rollout JSONL + SQLite DB
	rolloutPath := filepath.Join(tmp, "rollout-1.jsonl")
	rolloutContent := `{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"cached_input_tokens":80000,"cache_write_input_tokens":0,"output_tokens":5000,"reasoning_output_tokens":1200,"total_tokens":105000}},"rate_limits":{"limit_id":"codex","plan_type":"pro","primary":{"used_percent":12.5,"window_minutes":10080,"resets_at":1797000000}}}}` + "\n"
	if err := os.WriteFile(rolloutPath, []byte(rolloutContent), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(rolloutPath, now, now)
	codexDB := filepath.Join(tmp, "state_5.sqlite")
	sqlCodex := `
CREATE TABLE threads (
  id TEXT, rollout_path TEXT, created_at INTEGER, updated_at INTEGER, updated_at_ms INTEGER,
  model TEXT, model_provider TEXT, cwd TEXT, tokens_used INTEGER, thread_source TEXT
);
INSERT INTO threads VALUES ('t1', '` + rolloutPath + `', ` + itoa64(tsNow-120) + `, ` + itoa64(tsNow-60) + `, ` + itoa64((tsNow-60)*1000) + `, 'gpt-6.2-sol', 'custom', '/work/Visor', 105000, 'user');
INSERT INTO threads VALUES ('t2', '', ` + itoa64(tsNow-300) + `, ` + itoa64(tsNow-200) + `, ` + itoa64((tsNow-200)*1000) + `, 'gpt-6.2-sol', 'custom', '/work/Visor', 50000, 'automation');
INSERT INTO threads VALUES ('t3', '', ` + itoa64(tsOld) + `, ` + itoa64(tsOld) + `, ` + itoa64(tsOld*1000) + `, 'gpt-5.6-sol', 'custom', '/work/OldProj', 999000, 'user');
`
	if out, err := exec.Command(sqliteBin, codexDB, sqlCodex).CombinedOutput(); err != nil {
		t.Fatalf("create codex sqlite failed: %v %s", err, string(out))
	}

	// 2. Claude top-level + nested subagent JSONL fixture
	claudeProjDir := filepath.Join(tmp, "claude_projects", "-work-Visor")
	claudeSubDir := filepath.Join(claudeProjDir, "sess-1", "subagents")
	if err := os.MkdirAll(claudeSubDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeFile := filepath.Join(claudeProjDir, "sess-1.jsonl")
	tsRFC := now.Add(-10 * time.Minute).UTC().Format(time.RFC3339)
	claudeLines := "" +
		`{"type":"assistant","timestamp":"` + tsRFC + `","cwd":"/work/Visor","sessionId":"sess-1","message":{"id":"msg_1","model":"claude-sonnet-4-5","usage":{"input_tokens":1000,"output_tokens":200,"cache_read_input_tokens":4000,"cache_creation_input_tokens":500}}}` + "\n" +
		`{"type":"assistant","timestamp":"` + tsRFC + `","cwd":"/work/Visor","sessionId":"sess-1","message":{"id":"msg_1","model":"claude-sonnet-4-5","usage":{"input_tokens":1000,"output_tokens":600,"cache_read_input_tokens":4000,"cache_creation_input_tokens":500}}}` + "\n" +
		`{"type":"assistant","timestamp":"` + tsRFC + `","cwd":"/work/Visor","sessionId":"sess-1","message":{"id":"msg_syn","model":"<synthetic>","usage":{"input_tokens":99999,"output_tokens":99999}}}` + "\n"
	if err := os.WriteFile(claudeFile, []byte(claudeLines), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeSubFile := filepath.Join(claudeSubDir, "agent-sub1.jsonl")
	claudeSubLines := `{"type":"assistant","timestamp":"` + tsRFC + `","cwd":"/work/Visor","sessionId":"sess-1","message":{"id":"msg_sub","model":"claude-sonnet-4-5","usage":{"input_tokens":500,"output_tokens":100,"cache_read_input_tokens":2000,"cache_creation_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(claudeSubFile, []byte(claudeSubLines), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Antigravity summary DB + per-conversation DB with gen_metadata protobuf blob
	agyDB := filepath.Join(tmp, "conversation_summaries.db")
	sqlAgy := `
CREATE TABLE conversation_summaries (
  conversation_id TEXT, project_id TEXT, step_count INTEGER, workspace_uris TEXT, last_modified_time TEXT
);
INSERT INTO conversation_summaries VALUES ('c1', 'p-visor', 42, '["file:///work/Visor"]', '` + tsRFC + `');
`
	if out, err := exec.Command(sqliteBin, agyDB, sqlAgy).CombinedOutput(); err != nil {
		t.Fatalf("create agy sqlite failed: %v %s", err, string(out))
	}

	agyConvsDir := filepath.Join(tmp, "agy_convs")
	if err := os.MkdirAll(agyConvsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	convDBPath := filepath.Join(agyConvsDir, "c1.db")
	db, err := sql.Open("sqlite", convDBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE gen_metadata (idx INTEGER, data BLOB, size INTEGER)`); err != nil {
		t.Fatal(err)
	}
	// Build exact protobuf: field 1 -> { field 4 -> { f2=3000, f3=500, f5=25000, f6=24(enum) }, field 19 -> "gemini-4-neon" }
	usageMsg := append([]byte{}, pbTagVarint(2, 3000)...)
	usageMsg = append(usageMsg, pbTagVarint(3, 500)...)
	usageMsg = append(usageMsg, pbTagVarint(5, 25000)...)
	usageMsg = append(usageMsg, pbTagVarint(6, 24)...) // constant enum, must NOT be counted
	inner := append([]byte{}, pbTagBytes(4, usageMsg)...)
	inner = append(inner, pbTagBytes(19, []byte("gemini-4-neon"))...)
	blob := pbTagBytes(1, inner)
	if _, err := db.Exec(`INSERT INTO gen_metadata VALUES (0, ?, ?)`, blob, len(blob)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// Config metadata files
	codexCfg := filepath.Join(tmp, "config.toml")
	_ = os.WriteFile(codexCfg, []byte("model = \"gpt-6.2-sol\"\nmodel_provider = \"custom\"\n"), 0o644)
	claudeCfg := filepath.Join(tmp, "settings.json")
	_ = os.WriteFile(claudeCfg, []byte(`{"model":"opus","env":{}}`), 0o644)

	opts := usageScanOptions{
		CodexDBPath:       codexDB,
		CodexConfigPath:   codexCfg,
		ClaudeProjectsDir: filepath.Join(tmp, "claude_projects"),
		ClaudeSettings:    claudeCfg,
		AgyDBPath:         agyDB,
		AgyConvsDir:       agyConvsDir,
		Projects: map[string]protocol.LocalProject{
			"p-visor": {ID: "p-visor", Name: "Visor", Path: "/work/Visor", Paths: []string{"/work/Visor"}},
		},
		Now:             now,
		MaxRolloutScans: 50,
	}

	// Test 7d range (excludes t3 which is 45 days old)
	// Expected tokens:
	// - Codex t1 (105,000) + Codex t2 (50,000) = 155,000
	// - Claude top (1000+600+4000+500 = 6,100) + Claude subagent (500+100+2000 = 2,600) = 8,700
	// - Antigravity c1 (3000+500+25000 = 28,500; f6=24 excluded!)
	// Total = 192,200
	res7d := collectLocalUsageStatsWithOptions("7d", opts)
	if res7d.Totals.TotalTokens != 192200 {
		t.Fatalf("expected 192200 total tokens in 7d, got %d", res7d.Totals.TotalTokens)
	}
	// Expected fresh input: Codex t1 (20000) + Claude top (1000) + Claude sub (500) + Agy (3000) = 24,500
	if res7d.Totals.InputTokens != 24500 {
		t.Fatalf("expected 24500 fresh input tokens, got %d", res7d.Totals.InputTokens)
	}
	// Expected cache read: 80000 + 4000 + 2000 + 25000 = 111,000
	if res7d.Totals.CacheReadTokens != 111000 {
		t.Fatalf("expected 111000 cache read tokens, got %d", res7d.Totals.CacheReadTokens)
	}
	if res7d.Totals.NetTokens != 81200 {
		t.Fatalf("expected 81200 net tokens, got %d", res7d.Totals.NetTokens)
	}
	if len(res7d.Daily) != 7 {
		t.Fatalf("expected 7 daily buckets, got %d", len(res7d.Daily))
	}
	day := res7d.Daily[6]
	if day.Date != now.Format(time.DateOnly) || day.CodexTokens != 155000 || day.ClaudeTokens != 8700 ||
		day.AntigravityTokens != 28500 || day.TotalTokens != 192200 || day.CacheReadTokens != 111000 ||
		day.NetCodexTokens != 75000 || day.NetClaudeTokens != 2700 || day.NetAntigravityTokens != 3500 || day.NetTotalTokens != 81200 {
		t.Fatalf("incorrect daily breakdown: %+v", day)
	}
	wantNetByAgent := map[string]int64{"codex": 75000, "claude": 2700, "antigravity": 3500}
	for _, agent := range res7d.ByAgent {
		if want := wantNetByAgent[agent.Agent]; agent.Tokens.NetTokens != want {
			t.Errorf("%s net tokens = %d, want %d", agent.Agent, agent.Tokens.NetTokens, want)
		}
	}
	if len(res7d.ByModel) != 3 {
		t.Fatalf("expected 3 model buckets, got %+v", res7d.ByModel)
	}
	for _, model := range res7d.ByModel {
		if want := wantNetByAgent[model.Agent]; model.Tokens.NetTokens != want {
			t.Errorf("%s net tokens = %d, want %d", model.Model, model.Tokens.NetTokens, want)
		}
	}
	if len(res7d.ByProject) != 1 || res7d.ByProject[0].Tokens.NetTokens != 81200 {
		t.Fatalf("incorrect project net tokens: %+v", res7d.ByProject)
	}
	// Expected output: 5000 + 600 + 100 + 500 = 6,200
	if res7d.Totals.OutputTokens != 6200 {
		t.Fatalf("expected 6200 output tokens, got %d", res7d.Totals.OutputTokens)
	}
	if res7d.TotalSteps != 42 {
		t.Fatalf("expected 42 antigravity steps, got %d", res7d.TotalSteps)
	}

	// Verify 60d range includes t3 (45 days old = 999,000)
	res60d := collectLocalUsageStatsWithOptions("60d", opts)
	if res60d.Range != "60d" || len(res60d.Daily) != 60 {
		t.Fatalf("expected 60d with 60 buckets, got range=%s len=%d", res60d.Range, len(res60d.Daily))
	}
	if res60d.Totals.TotalTokens != 192200+999000 {
		t.Fatalf("expected %d total tokens in 60d, got %d", 192200+999000, res60d.Totals.TotalTokens)
	}
}

func TestCollectLocalUsageStats_YesterdayWindow(t *testing.T) {
	sqliteBin := findSQLiteBin()
	if sqliteBin == "" {
		t.Skip("sqlite3 binary unavailable")
	}

	tmp := t.TempDir()
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.Local)
	yesterdayTime := time.Date(2026, 12, 6, 18, 30, 0, 0, time.Local)
	twoDaysAgo := time.Date(2026, 12, 5, 18, 30, 0, 0, time.Local)

	// 1. Codex SQLite: one today (100k), one yesterday (40k), one two days ago (70k)
	codexDB := filepath.Join(tmp, "state_5.sqlite")
	sqlCodex := `
CREATE TABLE threads (
  id TEXT, rollout_path TEXT, created_at INTEGER, updated_at INTEGER, updated_at_ms INTEGER,
  model TEXT, model_provider TEXT, cwd TEXT, tokens_used INTEGER, thread_source TEXT
);
INSERT INTO threads VALUES ('t_today', '', ` + itoa64(now.Unix()-60) + `, ` + itoa64(now.Unix()-60) + `, ` + itoa64((now.Unix()-60)*1000) + `, 'gpt-6.2-sol', 'custom', '/work/Visor', 100000, 'user');
INSERT INTO threads VALUES ('t_yday', '', ` + itoa64(yesterdayTime.Unix()) + `, ` + itoa64(yesterdayTime.Unix()) + `, ` + itoa64(yesterdayTime.Unix()*1000) + `, 'gpt-6.2-sol', 'custom', '/work/Visor', 40000, 'user');
INSERT INTO threads VALUES ('t_2d', '', ` + itoa64(twoDaysAgo.Unix()) + `, ` + itoa64(twoDaysAgo.Unix()) + `, ` + itoa64(twoDaysAgo.Unix()*1000) + `, 'gpt-6.2-sol', 'custom', '/work/Visor', 70000, 'user');
`
	if out, err := exec.Command(sqliteBin, codexDB, sqlCodex).CombinedOutput(); err != nil {
		t.Fatalf("create codex sqlite failed: %v %s", err, string(out))
	}

	// 2. Claude JSONL modified TODAY but containing BOTH a yesterday message (3,000) and a today message (9,000)
	claudeProjDir := filepath.Join(tmp, "claude_projects", "-work-Visor")
	if err := os.MkdirAll(claudeProjDir, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeFile := filepath.Join(claudeProjDir, "sess-mixed.jsonl")
	claudeLines := "" +
		`{"type":"assistant","timestamp":"` + yesterdayTime.UTC().Format(time.RFC3339) + `","cwd":"/work/Visor","sessionId":"sess-mixed","message":{"id":"msg_yday","model":"claude-sonnet-4-5","usage":{"input_tokens":1000,"output_tokens":500,"cache_read_input_tokens":1500,"cache_creation_input_tokens":0}}}` + "\n" +
		`{"type":"assistant","timestamp":"` + now.Add(-5*time.Minute).UTC().Format(time.RFC3339) + `","cwd":"/work/Visor","sessionId":"sess-mixed","message":{"id":"msg_today","model":"claude-sonnet-4-5","usage":{"input_tokens":2000,"output_tokens":1000,"cache_read_input_tokens":6000,"cache_creation_input_tokens":0}}}` + "\n"
	if err := os.WriteFile(claudeFile, []byte(claudeLines), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(claudeFile, now, now)

	// 3. Antigravity: one yesterday conversation (12,000 tokens), one today conversation (50,000 tokens)
	agyDB := filepath.Join(tmp, "conversation_summaries.db")
	sqlAgy := `
CREATE TABLE conversation_summaries (
  conversation_id TEXT, project_id TEXT, step_count INTEGER, workspace_uris TEXT, last_modified_time TEXT
);
INSERT INTO conversation_summaries VALUES ('c_yday', 'p-visor', 15, '["file:///work/Visor"]', '` + yesterdayTime.UTC().Format(time.RFC3339) + `');
INSERT INTO conversation_summaries VALUES ('c_today', 'p-visor', 30, '["file:///work/Visor"]', '` + now.Add(-10*time.Minute).UTC().Format(time.RFC3339) + `');
`
	if out, err := exec.Command(sqliteBin, agyDB, sqlAgy).CombinedOutput(); err != nil {
		t.Fatalf("create agy sqlite failed: %v %s", err, string(out))
	}
	agyConvsDir := filepath.Join(tmp, "agy_convs")
	if err := os.MkdirAll(agyConvsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeAgyConv := func(cid string, inTok, outTok, cacheRd uint64) {
		p := filepath.Join(agyConvsDir, cid+".db")
		db, err := sql.Open("sqlite", p)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`CREATE TABLE gen_metadata (idx INTEGER, data BLOB, size INTEGER)`); err != nil {
			t.Fatal(err)
		}
		usageMsg := append([]byte{}, pbTagVarint(2, inTok)...)
		usageMsg = append(usageMsg, pbTagVarint(3, outTok)...)
		usageMsg = append(usageMsg, pbTagVarint(5, cacheRd)...)
		inner := append([]byte{}, pbTagBytes(4, usageMsg)...)
		inner = append(inner, pbTagBytes(19, []byte("gemini-4-neon"))...)
		blob := pbTagBytes(1, inner)
		if _, err := db.Exec(`INSERT INTO gen_metadata VALUES (0, ?, ?)`, blob, len(blob)); err != nil {
			t.Fatal(err)
		}
	}
	writeAgyConv("c_yday", 2000, 1000, 9000)
	writeAgyConv("c_today", 5000, 5000, 40000)

	opts := usageScanOptions{
		CodexDBPath:       codexDB,
		ClaudeProjectsDir: filepath.Join(tmp, "claude_projects"),
		AgyDBPath:         agyDB,
		AgyConvsDir:       agyConvsDir,
		Projects: map[string]protocol.LocalProject{
			"p-visor": {ID: "p-visor", Name: "Visor", Path: "/work/Visor", Paths: []string{"/work/Visor"}},
		},
		Now:             now,
		MaxRolloutScans: 50,
	}

	// Yesterday should include ONLY: Codex 40,000 + Claude 3,000 + Agy 12,000 = 55,000
	resY := collectLocalUsageStatsWithOptions("yesterday", opts)
	if resY.Range != "yesterday" {
		t.Fatalf("expected range=yesterday, got %q", resY.Range)
	}
	if len(resY.Daily) != 1 || resY.Daily[0].Date != "2026-12-06" {
		t.Fatalf("expected 1 daily bucket for 2026-12-06, got %+v", resY.Daily)
	}
	if resY.Totals.TotalTokens != 55000 {
		t.Fatalf("expected 55000 total tokens for yesterday, got %d", resY.Totals.TotalTokens)
	}
	if resY.TotalSteps != 15 {
		t.Fatalf("expected 15 steps for yesterday, got %d", resY.TotalSteps)
	}

	// Today should include ONLY: Codex 100,000 + Claude 9,000 + Agy 50,000 = 159,000
	resT := collectLocalUsageStatsWithOptions("today", opts)
	if resT.Range != "today" || len(resT.Daily) != 1 || resT.Daily[0].Date != "2026-12-07" {
		t.Fatalf("expected 1 daily bucket for 2026-12-07, got range=%s daily=%+v", resT.Range, resT.Daily)
	}
	if resT.Totals.TotalTokens != 159000 {
		t.Fatalf("expected 159000 total tokens for today, got %d", resT.Totals.TotalTokens)
	}
}

func TestCollectLocalUsageStatsDateWindows(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	at := func(month time.Month, day, hour, minute, second int) time.Time {
		return time.Date(2026, month, day, hour, minute, second, 0, loc)
	}
	root := t.TempDir()
	file := filepath.Join(root, "session.jsonl")
	var content strings.Builder
	for i, timestamp := range []time.Time{
		at(time.October, 29, 23, 59, 59),
		at(time.October, 30, 0, 0, 0),
		at(time.October, 31, 0, 0, 0),
		at(time.November, 1, 23, 59, 59),
		at(time.November, 2, 0, 0, 0),
	} {
		content.WriteString(usageClaudeLine(fmt.Sprint(i), timestamp, "/work/Test", "claude", 1<<i))
	}
	if err := os.WriteFile(file, []byte(content.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	// The message timestamps, including those around the DST boundary, determine the buckets.
	if err := os.Chtimes(file, at(time.October, 29, 0, 0, 0), at(time.October, 29, 0, 0, 0)); err != nil {
		t.Fatal(err)
	}
	opts := usageScanOptions{ClaudeProjectsDir: root, Now: at(time.November, 2, 12, 0, 0)}
	cases := []struct {
		name       string
		req        protocol.UsageStatsReqPayload
		rangeName  string
		start, end string
		tokens     int64
		days       int
	}{
		{"3d", protocol.UsageStatsReqPayload{Range: "3d"}, "3d", "2026-10-31", "2026-11-02", 28, 3},
		{"custom", protocol.UsageStatsReqPayload{Range: "custom", StartDate: "2026-10-30", EndDate: "2026-11-01"}, "custom", "2026-10-30", "2026-11-01", 14, 3},
		{"swapped", protocol.UsageStatsReqPayload{Range: "7d", StartDate: "2026-11-01", EndDate: "2026-10-30"}, "custom", "2026-10-30", "2026-11-01", 14, 3},
		{"single start", protocol.UsageStatsReqPayload{Range: "custom", StartDate: "2026-11-01", EndDate: "bad"}, "custom", "2026-11-01", "2026-11-01", 8, 1},
		{"single end", protocol.UsageStatsReqPayload{EndDate: "2026-10-30"}, "custom", "2026-10-30", "2026-10-30", 2, 1},
		{"invalid", protocol.UsageStatsReqPayload{Range: "custom", StartDate: "2026-02-30"}, "7d", "2026-10-27", "2026-11-02", 31, 7},
		{"sparse", protocol.UsageStatsReqPayload{Range: "custom", StartDate: "2026-01-01", EndDate: "2026-11-02"}, "custom", "2026-01-01", "2026-11-02", 31, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collectLocalUsageStatsWithRequest(tc.req, opts)
			if got.Range != tc.rangeName || got.StartDate != tc.start || got.EndDate != tc.end ||
				got.Totals.TotalTokens != tc.tokens || len(got.Daily) != tc.days {
				t.Fatalf("unexpected result: %q [%s, %s], %d tokens, %+v", got.Range, got.StartDate, got.EndDate, got.Totals.TotalTokens, got.Daily)
			}
			var dailyTokens int64
			for _, day := range got.Daily {
				if day.Date < tc.start || day.Date > tc.end {
					t.Errorf("unexpected daily date %s", day.Date)
				}
				dailyTokens += day.ClaudeTokens
			}
			if dailyTokens != tc.tokens || got.Daily[len(got.Daily)-1].Date != tc.end {
				t.Fatalf("unexpected daily totals: %+v", got.Daily)
			}
		})
	}
}

func usageClaudeLine(id string, ts time.Time, cwd, model string, tokens int64) string {
	return fmt.Sprintf(`{"type":"assistant","timestamp":%q,"cwd":%q,"message":{"id":%q,"model":%q,"usage":{"input_tokens":%d}}}`+"\n",
		ts.Format(time.RFC3339), cwd, id, model, tokens)
}

func TestCollectLocalUsageStatsCrossFilters(t *testing.T) {
	if findSQLiteBin() == "" {
		t.Skip("sqlite3 binary unavailable")
	}
	root := t.TempDir()
	now := time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC)
	makeDB := func(path, stmt string) *sql.DB {
		t.Helper()
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
		return db
	}
	rollout := filepath.Join(root, "codex.jsonl")
	if err := os.WriteFile(rollout, []byte(`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"total_tokens":60}},"rate_limits":{"primary":{"used_percent":15,"window_minutes":300}}}}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(rollout, now, now); err != nil {
		t.Fatal(err)
	}
	codexDB := filepath.Join(root, "codex.db")
	db := makeDB(codexDB, `CREATE TABLE threads (
		id TEXT, rollout_path TEXT, created_at INTEGER, updated_at INTEGER, updated_at_ms INTEGER,
		model TEXT, model_provider TEXT, cwd TEXT, tokens_used INTEGER, thread_source TEXT
	)`)
	if _, err := db.Exec(`INSERT INTO threads VALUES (?, ?, ?, ?, 0, ?, 'openai', '/work/Alpha', 60, 'automation')`,
		"codex-1", rollout, now.Unix(), now.Unix(), "gpt-5"); err != nil {
		t.Fatal(err)
	}

	claudeRoot := filepath.Join(root, "claude")
	if err := os.Mkdir(claudeRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	claude := usageClaudeLine("a1", now, "/work/Alpha", "claude-sonnet", 30) +
		usageClaudeLine("a2", now, "/work/Alpha", "claude-haiku", 20) +
		usageClaudeLine("a3", now, "/work/Beta", "claude-sonnet", 10) +
		usageClaudeLine("out", now.AddDate(0, 0, -3), "/work/Old", "old-model", 1000)
	if err := os.WriteFile(filepath.Join(claudeRoot, "mixed.jsonl"), []byte(claude), 0o600); err != nil {
		t.Fatal(err)
	}

	agyDB := filepath.Join(root, "agy.db")
	db = makeDB(agyDB, `CREATE TABLE conversation_summaries (
		conversation_id TEXT, project_id TEXT, step_count INTEGER, workspace_uris TEXT, last_modified_time TEXT
	)`)
	if _, err := db.Exec(`INSERT INTO conversation_summaries VALUES
		('mixed', 'alpha', 42, '[]', ?), ('old-format', 'beta', 9, '[]', ?)`,
		now.Format(time.RFC3339), now.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	agyConvs := filepath.Join(root, "convs")
	if err := os.Mkdir(agyConvs, 0o700); err != nil {
		t.Fatal(err)
	}
	db = makeDB(filepath.Join(agyConvs, "mixed.db"), `CREATE TABLE gen_metadata (idx INTEGER, data BLOB, size INTEGER)`)
	for i, b := range []struct {
		model  string
		tokens uint64
	}{{"gemini-4-neon", 40}, {"gemini-4-neon", 5}, {"gemini-flash", 15}} {
		inner := append(pbTagBytes(4, pbTagVarint(2, b.tokens)), pbTagBytes(19, []byte(b.model))...)
		blob := pbTagBytes(1, inner)
		if _, err := db.Exec(`INSERT INTO gen_metadata VALUES (?, ?, ?)`, i, blob, len(blob)); err != nil {
			t.Fatal(err)
		}
	}

	ompRoot := filepath.Join(root, "omp")
	writeOMPFixture(t, ompRoot, "beta/session.jsonl",
		fmt.Sprintf(`{"type":"session","version":3,"id":%q,"timestamp":%q,"cwd":"/work/Beta"}`+"\n", ompTestSessionID, now.Format(time.RFC3339))+
			`{"type":"message","id":"first","timestamp":"2026-12-06T23:55:00Z","message":{"role":"assistant","model":"gemini-4-neon","provider":"google-ai-ultra","usage":{"totalTokens":70}}}
{"type":"message","id":"second","timestamp":"2026-12-07T14:00:00Z","message":{"role":"assistant","model":"gemini-4-neon","provider":"google-other","usage":{"totalTokens":50}}}
`, now)
	opts := usageScanOptions{
		CodexDBPath: codexDB, ClaudeProjectsDir: claudeRoot, AgyDBPath: agyDB, AgyConvsDir: agyConvs,
		OMPSessionsDir: ompRoot, Now: now,
		Projects: map[string]protocol.LocalProject{
			"alpha": {ID: "alpha", Name: "Alpha Project", Path: "/work/Alpha"},
			"beta":  {ID: "beta", Name: "Beta", Path: "/work/Beta"},
		},
	}
	wantAgents := []string{"omp", "antigravity", "claude", "codex"}
	wantModels := []string{"google-ai-ultra/gemini-4-neon", "gpt-5", "google-other/gemini-4-neon", "gemini-4-neon", "claude-sonnet", "claude-haiku", "gemini-flash"}
	wantProjects := []string{"Alpha Project", "Beta"}
	cases := []struct {
		name, agent, model, project     string
		tokens                          int64
		sessions, steps, projects       int
		byAgent, byModel, dailySessions int
	}{
		{"agent", " CoDeX ", "", "", 60, 1, 0, 1, 1, 1, 1},
		{"unqualified model", "", "GEMINI-4-NEON", "", 165, 2, 2, 2, 2, 3, 3},
		{"qualified model", "", "google-ai-ultra/gemini-4-neon", "", 115, 2, 2, 2, 2, 2, 2},
		{"display name", "", "", "alpha project", 170, 3, 42, 1, 3, 5, 3},
		{"normalized path", "", "", "/work/./BETA/", 130, 3, 9, 1, 3, 3, 4},
		{"combined Claude", "Claude", "ANTHROPIC/claude-sonnet", "Alpha Project", 30, 1, 0, 1, 1, 1, 1},
		{"combined OMP", "OMP", "GOOGLE-AI-ULTRA/GEMINI-4-NEON", "Beta", 70, 1, 0, 1, 1, 1, 1},
		{"empty intersection", "antigravity", "gemini-4-neon", "Beta", 0, 0, 0, 0, 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := protocol.UsageStatsReqPayload{Range: "3d", Agent: tc.agent, Model: tc.model, Project: tc.project}
			resp := collectLocalUsageStatsWithRequest(req, opts)
			if resp.Range != "3d" || resp.StartDate != "2026-12-05" || resp.EndDate != "2026-12-07" ||
				resp.FilterAgent != strings.ToLower(strings.TrimSpace(tc.agent)) || resp.FilterModel != tc.model || resp.FilterProject != tc.project {
				t.Fatalf("incorrect filter echo: %+v", resp)
			}
			if resp.Totals.TotalTokens != tc.tokens || resp.TotalSessions != tc.sessions || resp.TotalSteps != tc.steps ||
				resp.ActiveProjects != tc.projects || len(resp.ByProject) != tc.projects || len(resp.ByAgent) != tc.byAgent ||
				len(resp.ByModel) != tc.byModel || len(resp.Daily) != 3 || len(resp.Quotas) != 1 {
				t.Fatalf("unexpected intersection: %+v", resp)
			}
			var agentTokens, modelTokens, projectTokens, dailyTokens int64
			var agentSessions, agentSteps, projectSteps, dailySteps, dailySessions int
			for _, row := range resp.ByAgent {
				agentTokens += row.Tokens.TotalTokens
				agentSessions += row.Sessions
				agentSteps += row.Steps
			}
			for _, row := range resp.ByModel {
				modelTokens += row.Tokens.TotalTokens
			}
			for _, row := range resp.ByProject {
				projectTokens += row.Tokens.TotalTokens
				projectSteps += row.Steps
			}
			for _, row := range resp.Daily {
				dailyTokens += row.TotalTokens
				dailySteps += row.Steps
				dailySessions += row.Sessions
			}
			if agentTokens != tc.tokens || modelTokens != tc.tokens || projectTokens != tc.tokens || dailyTokens != tc.tokens ||
				agentSessions != tc.sessions || dailySessions != tc.dailySessions ||
				agentSteps != tc.steps || projectSteps != tc.steps || dailySteps != tc.steps {
				t.Fatalf("unexpected breakdowns: %+v", resp)
			}
			if fo := resp.FilterOptions; fo == nil || !slices.Equal(fo.Agents, wantAgents) ||
				!slices.Equal(fo.Models, wantModels) || !slices.Equal(fo.Projects, wantProjects) {
				t.Fatalf("incorrect date-only options: %+v", fo)
			}
		})
	}
}

func TestPricingForModel_GeminiNotMatchedAsMini(t *testing.T) {
	cases := []struct {
		agent        string
		model        string
		wantInput    float64
		wantCacheRed float64
	}{
		{"antigravity", "gemini-4-neon", 1.25, 0.31},
		{"antigravity", "gemini-2.5-pro", 1.25, 0.31},
		{"antigravity", "gemini", 1.25, 0.31},
		{"antigravity", "gemini-2.5-flash", 0.3, 0.075},
		{"codex", "gpt-5-mini", 0.3, 0.075},
		{"codex", "gpt-4.1-nano", 0.3, 0.075},
		{"codex", "o4-mini", 0.3, 0.075},
		{"codex", "gpt-5.4", 2.5, 0.25},
		{"claude", "claude-opus-4-6", 15.0, 1.5},
	}
	for _, tc := range cases {
		got := pricingForModel(tc.agent, tc.model)
		if got.InputPerM != tc.wantInput || got.CacheReadPerM != tc.wantCacheRed {
			t.Errorf("pricingForModel(%q, %q) = (in=%.3f, cr=%.3f), want (in=%.3f, cr=%.3f)",
				tc.agent, tc.model, got.InputPerM, got.CacheReadPerM, tc.wantInput, tc.wantCacheRed)
		}
	}
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [32]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
