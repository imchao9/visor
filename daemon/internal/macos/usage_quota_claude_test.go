package macos

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestClaudeKeychainServiceAndPlanRefinement(t *testing.T) {
	if got := claudeKeychainService(""); got != "Claude Code-credentials" {
		t.Fatalf("empty configDir service=%q", got)
	}
	scoped := claudeKeychainService("/Users/demo/.claude-switcher/cli-accounts/D")
	if scoped != "Claude Code-credentials-bcfb3068" {
		t.Fatalf("unexpected scoped service=%q", scoped)
	}
	if got := refineClaudePlanType("max", "default_claude_max_20x"); got != "max_20x" {
		t.Fatalf("expected max_20x, got %q", got)
	}
	if got := refineClaudePlanType("pro", "default_claude_ai"); got != "pro" {
		t.Fatalf("expected pro, got %q", got)
	}
}

func TestParseClaudeOAuthCredentialsAndUsageJSON(t *testing.T) {
	credRaw := []byte("\xef\xbb\xbf" + `{
		"claudeAiOauth": {
			"accessToken": "sk-ant-oat01-fixture-token",
			"refreshToken": "sk-ant-ort01-fixture-refresh",
			"subscriptionType": "max",
			"rateLimitTier": "default_claude_max_20x"
		}
	}`)
	creds, ok := parseClaudeOAuthCredentialsJSON(credRaw, "credentials-file")
	if !ok || creds.PlanType != "max_20x" || creds.TokenHash == "" {
		t.Fatalf("unexpected creds: %+v ok=%v", creds, ok)
	}

	usageRaw := []byte(`{
		"five_hour": {"utilization": 34.6, "resets_at": "2026-12-10T16:00:00Z"},
		"seven_day": {"utilization": 62.0, "resets_at": 1797200000},
		"seven_day_sonnet": {"used_percentage": 15.5, "resets_at": 1797200000000},
		"limits": [{"kind": "weekly_scoped", "percent": 41.0, "resets_at": "2026-12-14T00:00:00Z", "scope": {"model": {"display_name": "Fable"}}}],
		"spend": {"enabled": true, "used": {"amount_minor": 2500, "exponent": 2}, "limit": {"amount_minor": 10000, "exponent": 2}}
	}`)
	quotas, err := parseClaudeUsageJSON(usageRaw, creds.PlanType)
	if err != nil {
		t.Fatalf("parseClaudeUsageJSON failed: %v", err)
	}
	if len(quotas) != 5 {
		t.Fatalf("expected 5 quota rows, got %d: %+v", len(quotas), quotas)
	}
	if quotas[0].Agent != "claude" || quotas[0].Window != "5h" || quotas[0].UsedPercent != 34.6 || quotas[0].RemainingPercent != 65.4 || quotas[0].PlanType != "max_20x" {
		t.Fatalf("unexpected 5h row: %+v", quotas[0])
	}
	if quotas[1].Window != "weekly" || quotas[1].ResetsAt != 1797200000 {
		t.Fatalf("unexpected weekly row: %+v", quotas[1])
	}
	if quotas[2].Window != "weekly_sonnet" || quotas[2].ResetsAt != 1797200000 {
		t.Fatalf("expected ms timestamp normalized to seconds, got %+v", quotas[2])
	}
	if quotas[3].Group != "Fable" || quotas[3].UsedPercent != 41.0 {
		t.Fatalf("unexpected scoped model row: %+v", quotas[3])
	}
	if quotas[4].Window != "monthly" || quotas[4].UsedPercent != 25.0 || quotas[4].RemainingPercent != 75.0 {
		t.Fatalf("unexpected spend row: %+v", quotas[4])
	}
}

func TestFetchClaudeLiveQuotasRejectedHoldAnd429Backoff(t *testing.T) {
	claudeQuotaHold.mu.Lock()
	claudeQuotaHold.rejectedHash = ""
	claudeQuotaHold.rejectedAt = time.Time{}
	claudeQuotaHold.rateLimitTil = time.Time{}
	claudeQuotaHold.mu.Unlock()

	var hits atomic.Int32
	var status atomic.Int32
	status.Store(http.StatusUnauthorized)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("anthropic-beta") != claudeOAuthBetaHeader {
			t.Errorf("missing anthropic-beta header: %q", r.Header.Get("anthropic-beta"))
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("missing bearer auth")
		}
		code := int(status.Load())
		if code == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(code)
			return
		}
		if code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		_, _ = w.Write([]byte(`{"five_hour":{"utilization":20,"resets_at":"2026-12-10T16:00:00Z"}}`))
	}))
	defer srv.Close()

	now := time.Now()
	creds1 := claudeOAuthCredentials{AccessToken: "tok-1", TokenHash: "hash-1", PlanType: "pro"}
	if q := fetchClaudeLiveQuotasFromEndpoint(context.Background(), srv.Client(), srv.URL, creds1, false, now); len(q) != 0 {
		t.Fatalf("expected nil on 401, got %+v", q)
	}
	// Same rejected token within hold window must NOT hit server again.
	if q := fetchClaudeLiveQuotasFromEndpoint(context.Background(), srv.Client(), srv.URL, creds1, false, now.Add(time.Minute)); len(q) != 0 {
		t.Fatalf("expected nil during hold, got %+v", q)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected rejected token hold to suppress second hit, got hits=%d", hits.Load())
	}

	// New token fingerprint lifts hold immediately; 429 activates rate-limit backoff.
	status.Store(http.StatusTooManyRequests)
	creds2 := claudeOAuthCredentials{AccessToken: "tok-2", TokenHash: "hash-2", PlanType: "pro"}
	_ = fetchClaudeLiveQuotasFromEndpoint(context.Background(), srv.Client(), srv.URL, creds2, false, now.Add(2*time.Minute))
	_ = fetchClaudeLiveQuotasFromEndpoint(context.Background(), srv.Client(), srv.URL, creds2, false, now.Add(3*time.Minute))
	if hits.Load() != 2 {
		t.Fatalf("expected 429 Retry-After backoff to suppress repeat hit, got hits=%d", hits.Load())
	}

	// After backoff elapses, HTTP 200 returns parsed quotas.
	status.Store(http.StatusOK)
	quotas := fetchClaudeLiveQuotasFromEndpoint(context.Background(), srv.Client(), srv.URL, creds2, false, now.Add(5*time.Minute))
	if len(quotas) != 1 || quotas[0].RemainingPercent != 80 {
		t.Fatalf("expected live quota after backoff, got %+v", quotas)
	}
}

func TestCollectLocalUsageStatsIncludesClaudeSwitcherProjects(t *testing.T) {
	home := t.TempDir()
	acctDir := filepath.Join(home, ".claude-switcher", "cli-accounts", "D", "projects", "-tmp-demo")
	if err := os.MkdirAll(acctDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude-switcher", "current"), []byte("D\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ts := now.Format(time.RFC3339)
	jsonl := `{"type":"assistant","timestamp":"` + ts + `","cwd":"/tmp/demo","message":{"id":"msg_1","model":"claude-fable-5-2","usage":{"input_tokens":1000,"output_tokens":500,"cache_read_input_tokens":20000,"cache_creation_input_tokens":200}}}` + "\n"
	if err := os.WriteFile(filepath.Join(acctDir, "sess-1.jsonl"), []byte(jsonl), 0o600); err != nil {
		t.Fatal(err)
	}

	dirs := discoverClaudeProjectsDirs(home)
	if len(dirs) != 1 || !strings.HasSuffix(dirs[0], filepath.Join("cli-accounts", "D", "projects")) {
		t.Fatalf("unexpected discovered claude project dirs: %v", dirs)
	}

	resp := collectLocalUsageStatsWithOptions("today", usageScanOptions{
		ClaudeProjectsDir:       filepath.Join(home, ".claude", "projects"),
		ExtraClaudeProjectsDirs: dirs,
		IncludeLiveQuotas:       false,
		Now:                     now,
	})
	var claudeStatFound bool
	for _, a := range resp.ByAgent {
		if a.Agent == "claude" {
			claudeStatFound = true
			if a.Sessions != 1 || a.Tokens.TotalTokens != 21700 || a.ActiveModel != "claude-fable-5-2" {
				t.Fatalf("unexpected claude agent stat: %+v", a)
			}
			if a.Tokens.EstimatedCostUSD <= 0 {
				t.Fatalf("expected positive estimated cost for claude-fable-5-2, got %v", a.Tokens.EstimatedCostUSD)
			}
		}
	}
	if !claudeStatFound {
		t.Fatalf("claude agent stat missing from response")
	}
}
