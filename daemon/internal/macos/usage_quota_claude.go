package macos

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

const (
	claudeOAuthUsageURL        = "https://api.anthropic.com/api/oauth/usage"
	claudeOAuthBetaHeader      = "oauth-2025-04-20"
	claudeOAuthUserAgent       = "claude-code/2.1.0"
	claudeKeychainBaseService  = "Claude Code-credentials"
	claudeKeychainLocalService = "Claude Code-local-oauth-credentials"
	claudeRejectedTokenHoldTTL = 30 * time.Minute
	claudeDefault429Backoff    = 5 * time.Minute
	claudeMax429Backoff        = 60 * time.Minute
	claudeMin429Backoff        = 60 * time.Second
)

type claudeOAuthCredentials struct {
	AccessToken  string
	RefreshToken string
	PlanType     string
	Source       string // scoped-keychain | legacy-keychain | credentials-file
	TokenHash    string
}

type claudeUsageWindowRaw struct {
	Utilization    *float64 `json:"utilization"`
	UsedPercentage *float64 `json:"used_percentage"`
	ResetsAt       any      `json:"resets_at"`
}

type claudeOAuthMoney struct {
	AmountMinor *float64 `json:"amount_minor"`
	Currency    string   `json:"currency"`
	Exponent    *int     `json:"exponent"`
}

type claudeOAuthSpend struct {
	Used    *claudeOAuthMoney `json:"used"`
	Limit   *claudeOAuthMoney `json:"limit"`
	Percent *float64          `json:"percent"`
	Enabled *bool             `json:"enabled"`
}

type claudeOAuthExtraUsage struct {
	IsEnabled    *bool    `json:"is_enabled"`
	MonthlyLimit *float64 `json:"monthly_limit"`
	UsedCredits  *float64 `json:"used_credits"`
	Utilization  *float64 `json:"utilization"`
}

type claudeOAuthLimitItem struct {
	Kind     string   `json:"kind"`
	Percent  *float64 `json:"percent"`
	ResetsAt any      `json:"resets_at"`
	Scope    *struct {
		Model *struct {
			DisplayName string `json:"display_name"`
		} `json:"model"`
	} `json:"scope"`
}

type claudeOAuthUsageResponse struct {
	FiveHour       *claudeUsageWindowRaw  `json:"five_hour"`
	SevenDay       *claudeUsageWindowRaw  `json:"seven_day"`
	SevenDaySonnet *claudeUsageWindowRaw  `json:"seven_day_sonnet"`
	SevenDayOpus   *claudeUsageWindowRaw  `json:"seven_day_opus"`
	FableWeekly    *claudeUsageWindowRaw  `json:"fable_weekly"`
	FableSevenDay  *claudeUsageWindowRaw  `json:"fable_seven_day"`
	SevenDayFable  *claudeUsageWindowRaw  `json:"seven_day_fable"`
	Spend          *claudeOAuthSpend      `json:"spend"`
	ExtraUsage     *claudeOAuthExtraUsage `json:"extra_usage"`
	Limits         []claudeOAuthLimitItem `json:"limits"`
}

type claudeQuotaHoldState struct {
	mu           sync.Mutex
	rejectedHash string
	rejectedAt   time.Time
	rateLimitTil time.Time
}

var (
	claudeQuotaHold     claudeQuotaHoldState
	claudeMaxTierRe     = regexp.MustCompile(`(?i)(?:^|_)max_(\d+x)$`)
	claudeKeychainAcctRe = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)
)

// claudeKeychainService matches Claude Code 2.1+ / Orca config-scoped macOS Keychain naming:
// empty configDir -> "Claude Code-credentials"
// non-empty configDir -> "Claude Code-credentials-" + sha256(NFC(configDir))[:8]
func claudeKeychainService(configDir string) string {
	return claudeKeychainServiceWithPrefix(claudeKeychainBaseService, configDir)
}

func claudeKeychainServiceWithPrefix(prefix, configDir string) string {
	trimmed := strings.TrimSpace(configDir)
	if trimmed == "" {
		return prefix
	}
	sum := sha256.Sum256([]byte(trimmed))
	return prefix + "-" + hex.EncodeToString(sum[:])[:8]
}

func claudeKeychainAccount() string {
	u := strings.TrimSpace(os.Getenv("USER"))
	if u == "" {
		if cur, err := user.Current(); err == nil {
			u = strings.TrimSpace(cur.Username)
		}
	}
	if claudeKeychainAcctRe.MatchString(u) {
		return u
	}
	return "claude-code-user"
}

// discoverClaudeConfigDirs returns deduplicated Claude config roots in priority order:
// CLAUDE_CONFIG_DIR -> active ~/.claude-switcher/cli-accounts/<current> -> ~/.claude -> other switcher accounts.
func discoverClaudeConfigDirs(home string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		key := clean
		if real, err := filepath.EvalSymlinks(clean); err == nil && real != "" {
			key = filepath.Clean(real)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, clean)
	}

	if envDir := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); envDir != "" {
		add(envDir)
	}
	if home != "" {
		switcherBase := filepath.Join(home, ".claude-switcher")
		if rawCur, err := os.ReadFile(filepath.Join(switcherBase, "current")); err == nil {
			if cur := strings.TrimSpace(string(rawCur)); cur != "" && !strings.ContainsAny(cur, `/\`) {
				curDir := filepath.Join(switcherBase, "cli-accounts", cur)
				if st, err := os.Stat(curDir); err == nil && st.IsDir() {
					add(curDir)
				}
			}
		}
		add(filepath.Join(home, ".claude"))
		if entries, err := os.ReadDir(filepath.Join(switcherBase, "cli-accounts")); err == nil {
			for _, e := range entries {
				if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
					add(filepath.Join(switcherBase, "cli-accounts", e.Name()))
				}
			}
		}
	}
	return out
}

// discoverClaudeProjectsDirs returns all existing Claude Code `projects/` directories
// across CLAUDE_CONFIG_DIR, ~/.claude, and ~/.claude-switcher/cli-accounts/*.
func discoverClaudeProjectsDirs(home string) []string {
	dirs := discoverClaudeConfigDirs(home)
	var out []string
	seen := map[string]bool{}
	for _, cfg := range dirs {
		projDir := filepath.Join(cfg, "projects")
		st, err := os.Stat(projDir)
		if err != nil || !st.IsDir() {
			continue
		}
		key := filepath.Clean(projDir)
		if real, err := filepath.EvalSymlinks(key); err == nil && real != "" {
			key = filepath.Clean(real)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, projDir)
	}
	return out
}

func refineClaudePlanType(subscription, tier string) string {
	plan := strings.TrimSpace(subscription)
	if plan == "" {
		return ""
	}
	if strings.EqualFold(plan, "max") {
		if m := claudeMaxTierRe.FindStringSubmatch(strings.TrimSpace(tier)); len(m) == 2 {
			return "max_" + strings.ToLower(m[1])
		}
	}
	return plan
}

func parseClaudeOAuthCredentialsJSON(raw []byte, source string) (claudeOAuthCredentials, bool) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 {
		return claudeOAuthCredentials{}, false
	}
	var doc struct {
		ClaudeAiOauth *struct {
			AccessToken      string `json:"accessToken"`
			RefreshToken     string `json:"refreshToken"`
			SubscriptionType string `json:"subscriptionType"`
			RateLimitTier    string `json:"rateLimitTier"`
		} `json:"claudeAiOauth"`
	}
	if err := json.Unmarshal(trimmed, &doc); err != nil || doc.ClaudeAiOauth == nil {
		return claudeOAuthCredentials{}, false
	}
	tok := strings.TrimSpace(doc.ClaudeAiOauth.AccessToken)
	if tok == "" {
		return claudeOAuthCredentials{}, false
	}
	sum := sha256.Sum256([]byte(tok))
	return claudeOAuthCredentials{
		AccessToken:  tok,
		RefreshToken: strings.TrimSpace(doc.ClaudeAiOauth.RefreshToken),
		PlanType:     refineClaudePlanType(doc.ClaudeAiOauth.SubscriptionType, doc.ClaudeAiOauth.RateLimitTier),
		Source:       source,
		TokenHash:    hex.EncodeToString(sum[:]),
	}, true
}

func readMacOSKeychainGenericPassword(ctx context.Context, service, account string) ([]byte, bool) {
	if runtime.GOOS != "darwin" || strings.TrimSpace(service) == "" {
		return nil, false
	}
	tryArgs := [][]string{}
	if strings.TrimSpace(account) != "" {
		tryArgs = append(tryArgs, []string{"find-generic-password", "-s", service, "-a", account, "-w"})
	}
	tryArgs = append(tryArgs, []string{"find-generic-password", "-s", service, "-w"})

	for _, args := range tryArgs {
		cctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
		cmd := exec.CommandContext(cctx, "/usr/bin/security", args...)
		out, err := cmd.Output()
		cancel()
		if err == nil && len(bytes.TrimSpace(out)) > 0 {
			return bytes.TrimSpace(out), true
		}
	}
	return nil, false
}

func readClaudeOAuthCredentials(ctx context.Context, home string, configDirs []string) (claudeOAuthCredentials, bool) {
	if len(configDirs) == 0 {
		configDirs = discoverClaudeConfigDirs(home)
	}
	acct := claudeKeychainAccount()
	defaultDir := ""
	if home != "" {
		defaultDir = filepath.Clean(filepath.Join(home, ".claude"))
	}

	// 1) Check non-default / scoped config dirs first (Keychain scoped item -> .credentials.json)
	for _, dir := range configDirs {
		clean := filepath.Clean(dir)
		isDefault := defaultDir != "" && clean == defaultDir
		if !isDefault {
			aliases := []string{clean}
			if real, err := filepath.EvalSymlinks(clean); err == nil && real != "" && filepath.Clean(real) != clean {
				aliases = append(aliases, filepath.Clean(real))
			}
			for _, alias := range aliases {
				for _, prefix := range []string{claudeKeychainBaseService, claudeKeychainLocalService} {
					svc := claudeKeychainServiceWithPrefix(prefix, alias)
					if raw, ok := readMacOSKeychainGenericPassword(ctx, svc, acct); ok {
						if creds, valid := parseClaudeOAuthCredentialsJSON(raw, "scoped-keychain"); valid {
							return creds, true
						}
					}
				}
			}
		}
		if raw, err := os.ReadFile(filepath.Join(clean, ".credentials.json")); err == nil {
			if creds, valid := parseClaudeOAuthCredentialsJSON(raw, "credentials-file"); valid {
				return creds, true
			}
		}
	}

	// 2) Fallback to legacy/default macOS Keychain item ("Claude Code-credentials")
	if raw, ok := readMacOSKeychainGenericPassword(ctx, claudeKeychainBaseService, acct); ok {
		if creds, valid := parseClaudeOAuthCredentialsJSON(raw, "legacy-keychain"); valid {
			return creds, true
		}
	}
	return claudeOAuthCredentials{}, false
}

func parseClaudeResetUnix(val any) int64 {
	switch v := val.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			return 0
		}
		if v > 10_000_000_000 {
			return int64(v / 1000)
		}
		return int64(v)
	case int64:
		if v <= 0 {
			return 0
		}
		if v > 10_000_000_000 {
			return v / 1000
		}
		return v
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return parseClaudeResetUnix(f)
		}
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0
		}
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return parseClaudeResetUnix(f)
		}
		return parseTimeUnix(s)
	}
	return 0
}

func makeClaudeQuotaRow(group, label, window string, windowMinutes int, usedPct float64, resetsAt int64, planType string) protocol.UsageQuotaInfo {
	if usedPct < 0 {
		usedPct = 0
	}
	if usedPct > 100 {
		usedPct = 100
	}
	usedPct = math.Round(usedPct*10) / 10
	remPct := math.Round((100.0-usedPct)*10) / 10
	if remPct < 0 {
		remPct = 0
	}
	return protocol.UsageQuotaInfo{
		Agent:            "claude",
		Group:            group,
		Label:            label,
		Window:           window,
		UsedPercent:      usedPct,
		RemainingPercent: remPct,
		WindowMinutes:    windowMinutes,
		ResetsAt:         resetsAt,
		PlanType:         planType,
		Source:           "claude_oauth",
	}
}

func claudeWindowUsedPercent(w *claudeUsageWindowRaw) (float64, bool) {
	if w == nil {
		return 0, false
	}
	if w.Utilization != nil && !math.IsNaN(*w.Utilization) && !math.IsInf(*w.Utilization, 0) {
		return *w.Utilization, true
	}
	if w.UsedPercentage != nil && !math.IsNaN(*w.UsedPercentage) && !math.IsInf(*w.UsedPercentage, 0) {
		return *w.UsedPercentage, true
	}
	return 0, false
}

func claudeMoneyMajor(m *claudeOAuthMoney) (float64, bool) {
	if m == nil || m.AmountMinor == nil || math.IsNaN(*m.AmountMinor) || math.IsInf(*m.AmountMinor, 0) {
		return 0, false
	}
	exp := 2
	if m.Exponent != nil {
		if *m.Exponent < 0 || *m.Exponent > 6 {
			return 0, false
		}
		exp = *m.Exponent
	}
	return *m.AmountMinor / math.Pow10(exp), true
}

func parseClaudeUsageJSON(raw []byte, planType string) ([]protocol.UsageQuotaInfo, error) {
	var doc claudeOAuthUsageResponse
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}

	var out []protocol.UsageQuotaInfo
	if used, ok := claudeWindowUsedPercent(doc.FiveHour); ok {
		out = append(out, makeClaudeQuotaRow("Claude", "5 小时额度", "5h", 300, used, parseClaudeResetUnix(doc.FiveHour.ResetsAt), planType))
	}
	if used, ok := claudeWindowUsedPercent(doc.SevenDay); ok {
		out = append(out, makeClaudeQuotaRow("Claude", "7 天周额度", "weekly", 10080, used, parseClaudeResetUnix(doc.SevenDay.ResetsAt), planType))
	}
	if used, ok := claudeWindowUsedPercent(doc.SevenDaySonnet); ok {
		out = append(out, makeClaudeQuotaRow("Sonnet", "7 天周额度", "weekly_sonnet", 10080, used, parseClaudeResetUnix(doc.SevenDaySonnet.ResetsAt), planType))
	}
	if used, ok := claudeWindowUsedPercent(doc.SevenDayOpus); ok {
		out = append(out, makeClaudeQuotaRow("Opus", "7 天周额度", "weekly_opus", 10080, used, parseClaudeResetUnix(doc.SevenDayOpus.ResetsAt), planType))
	}

	// Orca-compatible scoped weekly models (e.g. Fable / weekly_scoped limits)
	addedFable := false
	for _, lim := range doc.Limits {
		if lim.Kind == "weekly_scoped" && lim.Percent != nil && !math.IsNaN(*lim.Percent) {
			modelName := "模型"
			if lim.Scope != nil && lim.Scope.Model != nil && strings.TrimSpace(lim.Scope.Model.DisplayName) != "" {
				modelName = strings.TrimSpace(lim.Scope.Model.DisplayName)
			}
			if strings.EqualFold(modelName, "fable") {
				addedFable = true
			}
			out = append(out, makeClaudeQuotaRow(modelName, "7 天周额度", "weekly_scoped", 10080, *lim.Percent, parseClaudeResetUnix(lim.ResetsAt), planType))
		}
	}
	if !addedFable {
		for _, w := range []*claudeUsageWindowRaw{doc.FableWeekly, doc.FableSevenDay, doc.SevenDayFable} {
			if used, ok := claudeWindowUsedPercent(w); ok {
				out = append(out, makeClaudeQuotaRow("Fable", "7 天周额度", "weekly_scoped", 10080, used, parseClaudeResetUnix(w.ResetsAt), planType))
				break
			}
		}
	}

	// Optional monthly spend / extra_usage cap (for Enterprise / Extra Usage enabled plans)
	spendAdded := false
	if doc.Spend != nil && (doc.Spend.Enabled == nil || *doc.Spend.Enabled) {
		if doc.Spend.Percent != nil && !math.IsNaN(*doc.Spend.Percent) {
			out = append(out, makeClaudeQuotaRow("额外额度", "月度上限", "monthly", 43200, *doc.Spend.Percent, 0, planType))
			spendAdded = true
		} else if usedAmt, ok1 := claudeMoneyMajor(doc.Spend.Used); ok1 {
			if limAmt, ok2 := claudeMoneyMajor(doc.Spend.Limit); ok2 && limAmt > 0 {
				out = append(out, makeClaudeQuotaRow("额外额度", "月度上限", "monthly", 43200, (usedAmt/limAmt)*100.0, 0, planType))
				spendAdded = true
			}
		}
	}
	if !spendAdded && doc.ExtraUsage != nil && doc.ExtraUsage.IsEnabled != nil && *doc.ExtraUsage.IsEnabled {
		if doc.ExtraUsage.Utilization != nil && !math.IsNaN(*doc.ExtraUsage.Utilization) {
			out = append(out, makeClaudeQuotaRow("额外额度", "月度上限", "monthly", 43200, *doc.ExtraUsage.Utilization, 0, planType))
		} else if doc.ExtraUsage.UsedCredits != nil && doc.ExtraUsage.MonthlyLimit != nil && *doc.ExtraUsage.MonthlyLimit > 0 {
			out = append(out, makeClaudeQuotaRow("额外额度", "月度上限", "monthly", 43200, (*doc.ExtraUsage.UsedCredits / *doc.ExtraUsage.MonthlyLimit)*100.0, 0, planType))
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("no claude quota windows in response")
	}
	return out, nil
}

func parseRetryAfterDuration(header string, now time.Time) time.Duration {
	h := strings.TrimSpace(header)
	if h == "" {
		return claudeDefault429Backoff
	}
	if secs, err := strconv.Atoi(h); err == nil && secs > 0 {
		d := time.Duration(secs) * time.Second
		if d < claudeMin429Backoff {
			return claudeMin429Backoff
		}
		if d > claudeMax429Backoff {
			return claudeMax429Backoff
		}
		return d
	}
	if t, err := http.ParseTime(h); err == nil {
		d := t.Sub(now)
		if d < claudeMin429Backoff {
			return claudeMin429Backoff
		}
		if d > claudeMax429Backoff {
			return claudeMax429Backoff
		}
		return d
	}
	return claudeDefault429Backoff
}

func fetchClaudeLiveQuotasFromEndpoint(ctx context.Context, httpClient *http.Client, endpoint string, creds claudeOAuthCredentials, ignoreHold bool, now time.Time) []protocol.UsageQuotaInfo {
	if creds.AccessToken == "" {
		return nil
	}
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				Proxy: http.ProxyFromEnvironment,
			},
		}
	}

	claudeQuotaHold.mu.Lock()
	if !ignoreHold {
		if creds.TokenHash != "" && claudeQuotaHold.rejectedHash == creds.TokenHash && now.Sub(claudeQuotaHold.rejectedAt) < claudeRejectedTokenHoldTTL {
			claudeQuotaHold.mu.Unlock()
			return nil
		}
		if !claudeQuotaHold.rateLimitTil.IsZero() && now.Before(claudeQuotaHold.rateLimitTil) {
			claudeQuotaHold.mu.Unlock()
			return nil
		}
	}
	claudeQuotaHold.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", "Bearer "+creds.AccessToken)
	req.Header.Set("anthropic-beta", claudeOAuthBetaHeader)
	req.Header.Set("User-Agent", claudeOAuthUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		claudeQuotaHold.mu.Lock()
		claudeQuotaHold.rejectedHash = creds.TokenHash
		claudeQuotaHold.rejectedAt = now
		claudeQuotaHold.mu.Unlock()
		return nil
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		backoff := parseRetryAfterDuration(resp.Header.Get("Retry-After"), now)
		claudeQuotaHold.mu.Lock()
		claudeQuotaHold.rateLimitTil = now.Add(backoff)
		claudeQuotaHold.mu.Unlock()
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}

	quotas, err := parseClaudeUsageJSON(body, creds.PlanType)
	if err != nil {
		return nil
	}
	return quotas
}

func fetchClaudeLiveQuotas(ctx context.Context, home string, ignoreHold bool) []protocol.UsageQuotaInfo {
	creds, ok := readClaudeOAuthCredentials(ctx, home, nil)
	if !ok {
		return nil
	}
	return fetchClaudeLiveQuotasFromEndpoint(ctx, nil, claudeOAuthUsageURL, creds, ignoreHold, time.Now())
}
