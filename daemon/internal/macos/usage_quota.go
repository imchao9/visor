package macos

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imchao9/visor/shared/protocol"
)

type cachedLiveQuotaBundle struct {
	FetchedAt time.Time
	agyQuotaState
	CodexQuotas  []protocol.UsageQuotaInfo
	ClaudeQuotas []protocol.UsageQuotaInfo
	ResetCredits *protocol.UsageResetCreditInfo
	ResetFeed    *protocol.UsageResetFeedInfo
	ResetFeedAt  time.Time
}

var (
	liveQuotaMu       sync.Mutex
	liveQuotaCache    cachedLiveQuotaBundle
	liveQuotaInFlight bool
)

func findAGYBinary() string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", "agy"),
		"/opt/homebrew/bin/agy",
		"/usr/local/bin/agy",
		"agy",
	}
	for _, c := range candidates {
		if p, err := exec.LookPath(c); err == nil && filepath.IsAbs(p) {
			return p
		}
	}
	return ""
}

func cleanAGYEnv(base []string) []string {
	home, _ := os.UserHomeDir()
	return AgyEnvironment(base, ReadAgySettings(home))
}

func parseAGYUsageJSON(raw []byte) ([]protocol.UsageQuotaInfo, error) {
	var parsed struct {
		Status  string `json:"status"`
		Command struct {
			Name string `json:"name"`
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						ID                string  `json:"id"`
						Name              string  `json:"name"`
						Window            string  `json:"window"`
						RemainingFraction float64 `json:"remaining_fraction"`
						ResetTime         string  `json:"reset_time"`
						Disabled          bool    `json:"disabled"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if parsed.Status != "SUCCESS" || parsed.Command.Name != "usage" {
		return nil, fmt.Errorf("agy usage status=%q", parsed.Status)
	}

	var out []protocol.UsageQuotaInfo
	for _, g := range parsed.Command.Data.Groups {
		gName := localizeAGYGroupName(g.Name)
		for _, b := range g.Buckets {
			if b.Disabled {
				continue
			}
			remFrac := b.RemainingFraction
			if remFrac < 0 {
				remFrac = 0
			}
			if remFrac > 1 {
				remFrac = 1
			}
			remPct := math.Round(remFrac*1000) / 10
			usedPct := math.Round((100.0-remPct)*10) / 10
			if usedPct < 0 {
				usedPct = 0
			}
			winKey, winMin, winLabel := classifyAGYWindow(b.ID, b.Window, b.Name)
			var resetAt int64
			if ts := parseTimeUnix(b.ResetTime); ts > 0 {
				resetAt = ts
			}
			out = append(out, protocol.UsageQuotaInfo{
				Agent:            "antigravity",
				Group:            gName,
				Label:            winLabel,
				Window:           winKey,
				UsedPercent:      usedPct,
				RemainingPercent: remPct,
				WindowMinutes:    winMin,
				ResetsAt:         resetAt,
				Source:           "agy_cli",
			})
		}
	}
	return out, nil
}

func localizeAGYGroupName(raw string) string {
	s := strings.TrimSpace(raw)
	low := strings.ToLower(s)
	switch {
	case strings.Contains(low, "gemini"):
		return "Gemini 模型"
	case strings.Contains(low, "claude") && strings.Contains(low, "gpt"):
		return "Claude & GPT 模型"
	case strings.Contains(low, "claude"):
		return "Claude 模型"
	case s == "":
		return "Antigravity"
	default:
		return s
	}
}

func classifyAGYWindow(id, window, name string) (winKey string, winMin int, label string) {
	combined := strings.ToLower(id + " " + window + " " + name)
	switch {
	case strings.Contains(combined, "5h") || strings.Contains(combined, "five hour") || strings.Contains(combined, "5-hour"):
		return "5h", 300, "5 小时额度"
	case strings.Contains(combined, "weekly") || strings.Contains(combined, "7d") || strings.Contains(combined, "week"):
		return "weekly", 10080, "7 天周额度"
	default:
		lbl := strings.TrimSpace(name)
		if lbl == "" {
			lbl = "配额窗口"
		}
		return "extra", 0, lbl
	}
}

// One copy per daemon. The bundle's single-flight guard covers all refresh paths.
type agyQuotaState struct {
	AgyQuotas    []protocol.UsageQuotaInfo
	lastAttempt  time.Time
	authRequired bool
}

var agyAuthFailure = regexp.MustCompile(`(?i)invalid_grant|unauthenticated|not (?:logged|signed) in|not authenticated|(?:login|authentication|sign.in) required|please (?:log|sign) in|\b401\b`)

func (q *agyQuotaState) refresh(ctx context.Context, now time.Time, manual bool) {
	if !manual && q.authRequired {
		return
	}
	interval := 45 * time.Minute
	if manual {
		interval = 5 * time.Second
	}
	if !q.lastAttempt.IsZero() && now.Sub(q.lastAttempt) < interval {
		return
	}
	agyBin := findAGYBinary()
	if agyBin == "" || ctx.Err() != nil {
		return
	}
	q.lastAttempt = now
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	// Never fall back to print mode (-p /usage). It opens browser OAuth when signed out.
	cmd := exec.CommandContext(cctx, agyBin, "usage", "--output-format", "json")
	cmd.Env = cleanAGYEnv(os.Environ())
	stdout, err := cmd.Output()
	if err == nil {
		if quotas, parseErr := parseAGYUsageJSON(stdout); parseErr == nil {
			q.authRequired = false
			if len(quotas) > 0 {
				q.AgyQuotas = quotas
			}
			return
		}
	}
	// Some CLI versions return a JSON failure on stdout, others report it on stderr.
	// Only a successful manual probe clears a previous authentication hold.
	exit, _ := err.(*exec.ExitError)
	if agyAuthFailure.Match(stdout) || (exit != nil && agyAuthFailure.Match(exit.Stderr)) {
		q.authRequired = true
	}
}

type codexLocalAuth struct {
	AccessToken string
	AccountID   string
}

func readCodexLocalAuth(authPath string) (codexLocalAuth, bool) {
	raw, err := os.ReadFile(authPath)
	if err != nil {
		return codexLocalAuth{}, false
	}
	var doc struct {
		Tokens *struct {
			AccessToken string `json:"access_token"`
			AccountID   string `json:"account_id"`
		} `json:"tokens"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Tokens == nil {
		return codexLocalAuth{}, false
	}
	tok := strings.TrimSpace(doc.Tokens.AccessToken)
	if tok == "" {
		return codexLocalAuth{}, false
	}
	return codexLocalAuth{
		AccessToken: tok,
		AccountID:   strings.TrimSpace(doc.Tokens.AccountID),
	}, true
}

func parseCodexWhamUsageJSON(raw []byte) ([]protocol.UsageQuotaInfo, error) {
	type rawWin struct {
		UsedPercent        json.RawMessage `json:"used_percent"`
		ResetAt            json.RawMessage `json:"reset_at"`
		LimitWindowSeconds json.RawMessage `json:"limit_window_seconds"`
	}
	type rawRL struct {
		Primary   *rawWin `json:"primary_window"`
		Secondary *rawWin `json:"secondary_window"`
	}
	var resp struct {
		PlanType         string `json:"plan_type"`
		RateLimit        *rawRL `json:"rate_limit"`
		AdditionalLimits []struct {
			LimitName      string `json:"limit_name"`
			MeteredFeature string `json:"metered_feature"`
			RateLimit      *rawRL `json:"rate_limit"`
		} `json:"additional_rate_limits"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	if resp.RateLimit == nil {
		return nil, fmt.Errorf("missing rate_limit")
	}

	parseFloat := func(m json.RawMessage) (float64, bool) {
		s := strings.Trim(strings.TrimSpace(string(m)), `"`)
		if s == "" || s == "null" {
			return 0, false
		}
		v, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return v, true
	}
	parseInt := func(m json.RawMessage) int64 {
		f, ok := parseFloat(m)
		if !ok {
			return 0
		}
		return int64(f)
	}

	buildWin := func(group, fallbackLabel string, w *rawWin) (protocol.UsageQuotaInfo, bool) {
		if w == nil {
			return protocol.UsageQuotaInfo{}, false
		}
		used, ok := parseFloat(w.UsedPercent)
		if !ok {
			return protocol.UsageQuotaInfo{}, false
		}
		if used < 0 {
			used = 0
		}
		if used > 100 {
			used = 100
		}
		used = math.Round(used*10) / 10
		rem := math.Round((100.0-used)*10) / 10
		if rem < 0 {
			rem = 0
		}
		winSec := parseInt(w.LimitWindowSeconds)
		winMin := int(winSec / 60)
		winKey := "extra"
		lbl := fallbackLabel
		if winMin >= 1440 {
			days := winMin / 1440
			winKey = "weekly"
			lbl = fmt.Sprintf("%d 天周额度", days)
		} else if winMin >= 60 {
			hrs := winMin / 60
			if hrs == 5 {
				winKey = "5h"
			}
			lbl = fmt.Sprintf("%d 小时额度", hrs)
		}
		return protocol.UsageQuotaInfo{
			Agent:            "codex",
			Group:            group,
			Label:            lbl,
			Window:           winKey,
			PlanType:         strings.TrimSpace(resp.PlanType),
			UsedPercent:      used,
			RemainingPercent: rem,
			WindowMinutes:    winMin,
			ResetsAt:         parseInt(w.ResetAt),
			Source:           "codex_api",
		}, true
	}

	var out []protocol.UsageQuotaInfo
	if q, ok := buildWin("Codex", "主额度", resp.RateLimit.Primary); ok {
		out = append(out, q)
	}
	if q, ok := buildWin("Codex", "副额度", resp.RateLimit.Secondary); ok {
		out = append(out, q)
	}
	for _, extra := range resp.AdditionalLimits {
		if extra.RateLimit == nil {
			continue
		}
		name := strings.TrimSpace(extra.LimitName)
		if name == "" {
			name = strings.TrimSpace(extra.MeteredFeature)
		}
		if name == "" {
			name = "附加额度"
		}
		src := extra.RateLimit.Primary
		if src == nil {
			src = extra.RateLimit.Secondary
		}
		if q, ok := buildWin(name, name, src); ok {
			out = append(out, q)
		}
	}
	return out, nil
}

func parseCodexResetCreditsJSON(raw []byte) (*protocol.UsageResetCreditInfo, error) {
	var resp struct {
		AvailableCount *int `json:"available_count"`
		Credits        []struct {
			Status    string `json:"status"`
			Title     string `json:"title"`
			ExpiresAt string `json:"expires_at"`
		} `json:"credits"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	avail := 0
	var nextExp int64
	var title string
	for _, c := range resp.Credits {
		if strings.EqualFold(strings.TrimSpace(c.Status), "available") {
			avail++
			if title == "" {
				title = strings.TrimSpace(c.Title)
			}
			if exp := parseTimeUnix(c.ExpiresAt); exp > 0 {
				if nextExp == 0 || exp < nextExp {
					nextExp = exp
				}
			}
		}
	}
	if resp.AvailableCount != nil {
		avail = *resp.AvailableCount
	}
	return &protocol.UsageResetCreditInfo{
		AvailableCount: avail,
		NextExpiresAt:  nextExp,
		Title:          title,
	}, nil
}

func parseDidCodexResetJSON(raw []byte, now time.Time) (*protocol.UsageResetFeedInfo, error) {
	var resp struct {
		Events []struct {
			Kind        string `json:"kind"`
			ResetType   string `json:"resetType"`
			AnnouncedAt string `json:"announcedAt"`
			EffectiveAt string `json:"effectiveAt"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	loc := now.Location()
	todayStr := now.In(loc).Format("2006-01-02")

	var latestTS int64
	resetToday := false
	for _, ev := range resp.Events {
		ts := parseTimeUnix(ev.EffectiveAt)
		if ts == 0 {
			ts = parseTimeUnix(ev.AnnouncedAt)
		}
		if ts == 0 {
			continue
		}
		if ts > latestTS {
			latestTS = ts
		}
		if time.Unix(ts, 0).In(loc).Format("2006-01-02") == todayStr {
			resetToday = true
		}
	}
	info := &protocol.UsageResetFeedInfo{
		ResetToday:  resetToday,
		LastResetAt: latestTS,
	}
	if resetToday {
		info.LastResetLabel = "今日 Codex 曾触发全员限额重置"
	} else if latestTS > 0 {
		info.LastResetLabel = "最近全员重置：" + time.Unix(latestTS, 0).In(loc).Format("01-02")
	}
	return info, nil
}

func fetchCodexLiveQuotaAndCredits(ctx context.Context, authPath string) ([]protocol.UsageQuotaInfo, *protocol.UsageResetCreditInfo) {
	auth, ok := readCodexLocalAuth(authPath)
	if !ok {
		return nil, nil
	}
	httpClient := &http.Client{Timeout: 7 * time.Second}
	doGet := func(urlStr string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+auth.AccessToken)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Visor/1")
		if auth.AccountID != "" {
			req.Header.Set("ChatGPT-Account-Id", auth.AccountID)
		}
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return nil, fmt.Errorf("status %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	}

	var quotas []protocol.UsageQuotaInfo
	var credits *protocol.UsageResetCreditInfo
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		if body, err := doGet("https://chatgpt.com/backend-api/wham/usage"); err == nil {
			if q, pErr := parseCodexWhamUsageJSON(body); pErr == nil && len(q) > 0 {
				quotas = q
			}
		}
	}()
	go func() {
		defer wg.Done()
		if body, err := doGet("https://chatgpt.com/backend-api/wham/rate-limit-reset-credits"); err == nil {
			if c, pErr := parseCodexResetCreditsJSON(body); pErr == nil {
				credits = c
			}
		}
	}()
	wg.Wait()
	return quotas, credits
}

func fetchCodexResetTodayFeed(ctx context.Context, now time.Time) *protocol.UsageResetFeedInfo {
	httpClient := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://didcodexreset.com/api/status.json", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Visor/1")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil
	}
	info, err := parseDidCodexResetJSON(body, now)
	if err != nil {
		return nil
	}
	return info
}

// StartLiveQuotaRefresher checks providers every three minutes. Antigravity has its own slower schedule.
func StartLiveQuotaRefresher(ctx context.Context) {
	go func() {
		refreshLiveQuotasNow(ctx, false)
		ticker := time.NewTicker(45 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				refreshLiveQuotasNow(ctx, false)
			}
		}
	}()
}

func refreshLiveQuotasNow(parentCtx context.Context, manual bool) {
	liveQuotaMu.Lock()
	if liveQuotaInFlight {
		liveQuotaMu.Unlock()
		return
	}
	liveQuotaInFlight = true
	cached := liveQuotaCache
	liveQuotaMu.Unlock()

	defer func() {
		liveQuotaMu.Lock()
		liveQuotaInFlight = false
		liveQuotaMu.Unlock()
	}()

	now := time.Now()
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
	defer cancel()

	agy := cached.agyQuotaState
	codexQ := cached.CodexQuotas
	claudeQ := cached.ClaudeQuotas
	credits := cached.ResetCredits
	feed := cached.ResetFeed
	feedAt := cached.ResetFeedAt
	needFeed := manual || feed == nil || now.Sub(feedAt) >= 15*time.Minute

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		agy.refresh(ctx, now, manual)
	}()
	go func() {
		defer wg.Done()
		q, c := fetchCodexLiveQuotaAndCredits(ctx, authPath)
		if len(q) > 0 {
			codexQ = q
		}
		if c != nil {
			credits = c
		}
	}()
	go func() {
		defer wg.Done()
		if q := fetchClaudeLiveQuotas(ctx, home, manual); len(q) > 0 {
			claudeQ = q
		}
	}()
	if needFeed {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if f := fetchCodexResetTodayFeed(ctx, now); f != nil {
				feed = f
				feedAt = now
			}
		}()
	}
	wg.Wait()

	liveQuotaMu.Lock()
	liveQuotaCache = cachedLiveQuotaBundle{
		FetchedAt:     time.Now(),
		agyQuotaState: agy,
		CodexQuotas:   codexQ,
		ClaudeQuotas:  claudeQ,
		ResetCredits:  credits,
		ResetFeed:     feed,
		ResetFeedAt:   feedAt,
	}
	liveQuotaMu.Unlock()
}

// collectLiveQuotasBundle returns cached Antigravity + Codex + Claude live quotas immediately (stale-while-revalidate)
// and triggers a background refresh when stale or forced. On a completely empty cold cache, it waits briefly
// for fast HTTP endpoints (Codex API, Claude OAuth Usage API & didcodexreset) while letting slower agy CLI finish in the background.
func collectLiveQuotasBundle(refresh bool, now time.Time) ([]protocol.UsageQuotaInfo, []protocol.UsageQuotaInfo, []protocol.UsageQuotaInfo, *protocol.UsageResetCreditInfo, *protocol.UsageResetFeedInfo) {
	liveQuotaMu.Lock()
	cached := liveQuotaCache
	liveQuotaMu.Unlock()

	freshQuota := !refresh && !cached.FetchedAt.IsZero() && now.Sub(cached.FetchedAt) < 30*time.Minute
	if freshQuota && len(cached.AgyQuotas) > 0 && len(cached.CodexQuotas) > 0 {
		return cached.AgyQuotas, cached.CodexQuotas, cached.ClaudeQuotas, cached.ResetCredits, cached.ResetFeed
	}

	// Trigger non-blocking full refresh (including 13s agy CLI) in background
	go refreshLiveQuotasNow(context.Background(), refresh)

	// If we already have cached values (e.g. from startup warm-up), return immediately!
	if len(cached.AgyQuotas) > 0 || len(cached.CodexQuotas) > 0 || len(cached.ClaudeQuotas) > 0 {
		return cached.AgyQuotas, cached.CodexQuotas, cached.ClaudeQuotas, cached.ResetCredits, cached.ResetFeed
	}

	// Cold cache fallback: wait up to 3.5s for fast Codex/Claude HTTP APIs + reset feed so first render isn't empty
	home, _ := os.UserHomeDir()
	authPath := filepath.Join(home, ".codex", "auth.json")
	ctx, cancel := context.WithTimeout(context.Background(), 3500*time.Millisecond)
	defer cancel()
	var (
		codexQ  []protocol.UsageQuotaInfo
		claudeQ []protocol.UsageQuotaInfo
		credits *protocol.UsageResetCreditInfo
		feed    *protocol.UsageResetFeedInfo
		wg      sync.WaitGroup
	)
	wg.Add(3)
	go func() {
		defer wg.Done()
		codexQ, credits = fetchCodexLiveQuotaAndCredits(ctx, authPath)
	}()
	go func() {
		defer wg.Done()
		claudeQ = fetchClaudeLiveQuotas(ctx, home, refresh)
	}()
	go func() {
		defer wg.Done()
		feed = fetchCodexResetTodayFeed(ctx, now)
	}()
	wg.Wait()
	return nil, codexQ, claudeQ, credits, feed
}
