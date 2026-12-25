package macos

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAntigravityQuotaNonInteractive(t *testing.T) {
	for _, tc := range []struct {
		name     string
		response string
		want     int
	}{
		{"signed_out", "echo 'not logged in' >&2; exit 1", 0},
		{"unsupported", "echo 'unknown command usage' >&2; exit 2", 0},
		{"invalid_json", "echo invalid", 0},
		{"signed_in", `echo '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-weekly","remaining_fraction":0.75}]}]}}}'`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			bin := filepath.Join(home, ".local", "bin", "agy")
			if err := os.MkdirAll(filepath.Dir(bin), 0700); err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\necho \"$*\" >> \"$HOME/calls\"\n" + tc.response + "\n"
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			if findAGYBinary() != bin {
				t.Fatal("expected the isolated agy fixture")
			}
			var state agyQuotaState
			state.refresh(t.Context(), time.Now(), false)
			got := state.AgyQuotas
			calls, err := os.ReadFile(filepath.Join(home, "calls"))
			if err != nil {
				t.Fatal(err)
			}
			if string(calls) != "usage --output-format json\n" {
				t.Fatalf("expected only one non-interactive usage query, got %q", calls)
			}
			if len(got) != tc.want || (tc.want == 1 && got[0].RemainingPercent != 75) {
				t.Fatalf("unexpected quotas: %+v", got)
			}
		})
	}
}

func TestParseAGYUsageJSON(t *testing.T) {
	sample := []byte(`{
		"status": "SUCCESS",
		"command": {
			"name": "usage",
			"data": {
				"groups": [
					{
						"name": "Gemini Models",
						"buckets": [
							{"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.8068,"reset_time":"2026-12-13T01:00:29Z","disabled":false},
							{"id":"gemini-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.98,"reset_time":"2026-12-07T15:59:34Z","disabled":false}
						]
					},
					{
						"name": "Claude and GPT models",
						"buckets": [
							{"id":"claude-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.0,"reset_time":"2026-12-12T05:27:10Z","disabled":false},
							{"id":"claude-5h","name":"Five Hour Limit Remaining","window":"5h","remaining_fraction":0.0,"reset_time":"","disabled":true}
						]
					}
				]
			}
		}
	}`)
	got, err := parseAGYUsageJSON(sample)
	if err != nil {
		t.Fatalf("parseAGYUsageJSON failed: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 enabled buckets, got %d: %+v", len(got), got)
	}
	if got[0].Group != "Gemini 模型" || got[0].RemainingPercent != 80.7 || got[0].UsedPercent != 19.3 || got[0].Window != "weekly" {
		t.Fatalf("unexpected bucket 0: %+v", got[0])
	}
	if got[1].Window != "5h" || got[1].RemainingPercent != 98.0 {
		t.Fatalf("unexpected bucket 1: %+v", got[1])
	}
	if got[2].Group != "Claude & GPT 模型" || got[2].RemainingPercent != 0.0 || got[2].UsedPercent != 100.0 {
		t.Fatalf("unexpected bucket 2: %+v", got[2])
	}
}

func TestParseCodexWhamUsageAndResetCredits(t *testing.T) {
	usageJSON := []byte(`{
		"plan_type": "pro",
		"rate_limit": {
			"primary_window": {"used_percent": 8, "limit_window_seconds": 604800, "reset_at": 1796908886},
			"secondary_window": {"used_percent": 15.5, "limit_window_seconds": 18000, "reset_at": 1796650000}
		}
	}`)
	quotas, err := parseCodexWhamUsageJSON(usageJSON)
	if err != nil {
		t.Fatalf("parseCodexWhamUsageJSON failed: %v", err)
	}
	if len(quotas) != 2 {
		t.Fatalf("expected 2 windows, got %d", len(quotas))
	}
	if quotas[0].PlanType != "pro" || quotas[0].UsedPercent != 8 || quotas[0].RemainingPercent != 92 || quotas[0].Window != "weekly" {
		t.Fatalf("unexpected primary: %+v", quotas[0])
	}
	if quotas[1].UsedPercent != 15.5 || quotas[1].RemainingPercent != 84.5 || quotas[1].Window != "5h" {
		t.Fatalf("unexpected secondary: %+v", quotas[1])
	}

	creditsJSON := []byte(`{
		"available_count": 1,
		"credits": [
			{"status":"available","title":"Full reset","expires_at":"2026-12-26T06:06:58Z"}
		]
	}`)
	credits, err := parseCodexResetCreditsJSON(creditsJSON)
	if err != nil {
		t.Fatalf("parseCodexResetCreditsJSON failed: %v", err)
	}
	if credits.AvailableCount != 1 || credits.Title != "Full reset" || credits.NextExpiresAt == 0 {
		t.Fatalf("unexpected credits: %+v", credits)
	}

	feedJSON := []byte(`{"events":[{"kind":"reset_completed","announcedAt":"2026-12-07T08:00:00Z"}]}`)
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	feed, err := parseDidCodexResetJSON(feedJSON, now)
	if err != nil || !feed.ResetToday {
		t.Fatalf("expected reset_today=true, got %+v err=%v", feed, err)
	}
}

func TestAntigravityQuotaScheduleAndAuthHold(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := filepath.Join(home, ".local", "bin", "agy")
	if err := os.MkdirAll(filepath.Dir(bin), 0700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
echo "$*" >> "$HOME/calls"
case "$RESULT" in
  auth) echo 'invalid_grant' >&2; exit 1 ;;
  json) echo '{"status":"ERROR","error":{"code":401}}'; exit 0 ;;
  network) exit 1 ;;
  *) echo '{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"buckets":[{"id":"gemini-weekly","remaining_fraction":0.75}]}]}}}' ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if findAGYBinary() != bin {
		t.Fatal("expected isolated agy")
	}
	var state agyQuotaState
	start := time.Unix(123456, 0)
	for _, tc := range []struct {
		offset time.Duration
		manual bool
		result string
		calls  int
		held   bool
	}{
		{0, false, "ok", 1, false},
		{3 * time.Minute, false, "ok", 1, false},
		{45*time.Minute - time.Second, false, "ok", 1, false},
		{45 * time.Minute, false, "auth", 2, true},
		{45*time.Minute + 4*time.Second, true, "ok", 2, true},
		{2 * time.Hour, false, "ok", 2, true},
		{2 * time.Hour, true, "network", 3, true},
		{3 * time.Hour, false, "ok", 3, true},
		{3 * time.Hour, true, "ok", 4, false},
		{3*time.Hour + 6*time.Second, true, "json", 5, true},
		{4 * time.Hour, false, "ok", 5, true},
		{4 * time.Hour, true, "ok", 6, false},
		{5 * time.Hour, false, "network", 7, false},
		{5*time.Hour + 3*time.Minute, false, "ok", 7, false},
		{6 * time.Hour, false, "ok", 8, false},
	} {
		t.Setenv("RESULT", tc.result)
		state.refresh(t.Context(), start.Add(tc.offset), tc.manual)
		calls, err := os.ReadFile(filepath.Join(home, "calls"))
		if err != nil || string(calls) != strings.Repeat("usage --output-format json\n", tc.calls) ||
			state.authRequired != tc.held || len(state.AgyQuotas) != 1 || state.AgyQuotas[0].RemainingPercent != 75 {
			t.Fatalf("at %v manual=%v expected calls=%d held=%v, got calls=%d held=%v", tc.offset, tc.manual, tc.calls, tc.held, strings.Count(string(calls), "\n"), state.authRequired)
		}
	}
}
