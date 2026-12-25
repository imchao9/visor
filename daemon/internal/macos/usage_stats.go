package macos

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/imchao9/visor/shared/protocol"
	_ "modernc.org/sqlite"
)

type modelPricing struct {
	InputPerM      float64
	OutputPerM     float64
	CacheReadPerM  float64
	CacheWritePerM float64
	BlendedPerM    float64 // fallback when only total_tokens is known (SQLite historical threads)
}

var miniNanoModelRe = regexp.MustCompile(`(?:^|[-_/\s])(mini|nano)(?:$|[-_/\s])`)

func pricingForModel(agent, model string) modelPricing {
	m := strings.ToLower(strings.TrimSpace(model))
	a := strings.ToLower(strings.TrimSpace(agent))
	switch {
	case strings.Contains(m, "opus") || strings.Contains(m, "fable"):
		return modelPricing{InputPerM: 15.0, OutputPerM: 75.0, CacheReadPerM: 1.5, CacheWritePerM: 18.75, BlendedPerM: 3.5}
	case strings.Contains(m, "sonnet"):
		return modelPricing{InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.3, CacheWritePerM: 3.75, BlendedPerM: 1.0}
	case strings.Contains(m, "haiku"):
		return modelPricing{InputPerM: 0.8, OutputPerM: 4.0, CacheReadPerM: 0.08, CacheWritePerM: 1.0, BlendedPerM: 0.3}
	case strings.Contains(m, "flash") || miniNanoModelRe.MatchString(m):
		return modelPricing{InputPerM: 0.3, OutputPerM: 2.5, CacheReadPerM: 0.075, CacheWritePerM: 0.3, BlendedPerM: 0.2}
	case strings.Contains(m, "o3") || strings.Contains(m, "o4"):
		return modelPricing{InputPerM: 2.0, OutputPerM: 8.0, CacheReadPerM: 0.5, CacheWritePerM: 2.0, BlendedPerM: 0.9}
	case strings.Contains(m, "gemini") || a == "antigravity":
		return modelPricing{InputPerM: 1.25, OutputPerM: 10.0, CacheReadPerM: 0.31, CacheWritePerM: 1.25, BlendedPerM: 0.5}
	case strings.Contains(m, "gpt-6") || strings.Contains(m, "gpt-5") || strings.Contains(m, "codex") || a == "codex":
		return modelPricing{InputPerM: 2.5, OutputPerM: 10.0, CacheReadPerM: 0.25, CacheWritePerM: 2.5, BlendedPerM: 0.75}
	default:
		return modelPricing{InputPerM: 2.5, OutputPerM: 10.0, CacheReadPerM: 0.25, CacheWritePerM: 2.5, BlendedPerM: 0.8}
	}
}

func estimateTokenCostUSD(agent, model string, t protocol.UsageTokenTotals) float64 {
	p := pricingForModel(agent, model)
	detailed := t.InputTokens + t.OutputTokens + t.CacheReadTokens + t.CacheWriteTokens
	if detailed > 0 {
		cost := (float64(t.InputTokens)*p.InputPerM +
			float64(t.OutputTokens)*p.OutputPerM +
			float64(t.CacheReadTokens)*p.CacheReadPerM +
			float64(t.CacheWriteTokens)*p.CacheWritePerM) / 1_000_000.0
		if t.TotalTokens > detailed {
			cost += float64(t.TotalTokens-detailed) * p.BlendedPerM / 1_000_000.0
		}
		return cost
	}
	if t.TotalTokens > 0 {
		return float64(t.TotalTokens) * p.BlendedPerM / 1_000_000.0
	}
	return 0
}

type usageScanOptions struct {
	CodexDBPath             string
	CodexConfigPath         string
	ClaudeProjectsDir       string
	ExtraClaudeProjectsDirs []string // e.g. CLAUDE_CONFIG_DIR/projects, ~/.claude-switcher/cli-accounts/*/projects
	ClaudeSettings          string
	OMPSessionsDir          string
	AgyDBPath               string
	AgyConvsDir             string
	ExtraAgyRoots           []string // e.g. ~/.gemini/antigravity-cli
	IncludeLiveQuotas       bool
	ForceRefreshQuota       bool
	Projects                map[string]protocol.LocalProject
	Now                     time.Time
	MaxRolloutScans         int
}

func defaultUsageScanOptions() usageScanOptions {
	home, _ := os.UserHomeDir()
	return usageScanOptions{
		CodexDBPath:             filepath.Join(home, ".codex", "state_5.sqlite"),
		CodexConfigPath:         filepath.Join(home, ".codex", "config.toml"),
		ClaudeProjectsDir:       filepath.Join(home, ".claude", "projects"),
		ExtraClaudeProjectsDirs: discoverClaudeProjectsDirs(home),
		ClaudeSettings:          filepath.Join(home, ".claude", "settings.json"),
		OMPSessionsDir:          ompSessionsDir(),
		AgyDBPath:               agyDBPath(),
		AgyConvsDir:             filepath.Join(home, ".gemini", "antigravity", "conversations"),
		ExtraAgyRoots:           []string{filepath.Join(home, ".gemini", "antigravity-cli")},
		IncludeLiveQuotas:       true,
		Projects:                loadAntigravityProjectFiles(),
		Now:                     time.Now(),
		MaxRolloutScans:         180,
	}
}

type cachedCodexRolloutUsage struct {
	Size        int64
	ModTime     int64
	HasDetail   bool
	InputFresh  int64
	CacheRead   int64
	CacheWrite  int64
	Output      int64
	Reasoning   int64
	Total       int64
	Quotas      []protocol.UsageQuotaInfo
	UpdatedUnix int64
}

type claudeMsgUsage struct {
	Timestamp  int64
	Model      string
	CWD        string
	Input      int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
	Reasoning  int64
}

type cachedClaudeFileUsage struct {
	Size      int64
	ModTime   int64
	SessionID string
	CWD       string
	Messages  []claudeMsgUsage
}

type agyModelUsageBucket struct {
	Model      string
	Requests   int
	InputFresh int64
	Output     int64
	CacheRead  int64
	CacheWrite int64
	Reasoning  int64
}

type cachedAgyConvDBUsage struct {
	DBSize     int64
	DBModTime  int64
	WALSize    int64
	WALModTime int64
	Models     []agyModelUsageBucket
}

var (
	usageCacheMu       sync.Mutex
	codexRolloutCache  = map[string]cachedCodexRolloutUsage{}
	claudeSessionCache = map[string]cachedClaudeFileUsage{}
	agyConvDBCache     = map[string]cachedAgyConvDBUsage{}
)

type codexUsageThreadRow struct {
	ID            string `json:"id"`
	RolloutPath   string `json:"rollout_path"`
	CreatedAt     int64  `json:"created_at"`
	UpdatedAt     int64  `json:"updated_at"`
	UpdatedAtMs   int64  `json:"updated_at_ms"`
	Model         string `json:"model"`
	ModelProvider string `json:"model_provider"`
	CWD           string `json:"cwd"`
	TokensUsed    int64  `json:"tokens_used"`
	ThreadSource  string `json:"thread_source"`
}

func probeCodexRolloutUsage(path string) (cachedCodexRolloutUsage, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return cachedCodexRolloutUsage{}, false
	}
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return cachedCodexRolloutUsage{}, false
	}
	size := st.Size()
	mtime := st.ModTime().Unix()

	usageCacheMu.Lock()
	if c, ok := codexRolloutCache[path]; ok && c.Size == size && c.ModTime == mtime {
		usageCacheMu.Unlock()
		return c, c.HasDetail
	}
	usageCacheMu.Unlock()

	lines, _, err := readFileTailLines(path, 256*1024)
	if err != nil {
		return cachedCodexRolloutUsage{}, false
	}
	res := cachedCodexRolloutUsage{
		Size:        size,
		ModTime:     mtime,
		UpdatedUnix: mtime,
	}

	type tokenUsagePayload struct {
		InputTokens           int64 `json:"input_tokens"`
		CachedInputTokens     int64 `json:"cached_input_tokens"`
		CacheWriteInputTokens int64 `json:"cache_write_input_tokens"`
		OutputTokens          int64 `json:"output_tokens"`
		ReasoningOutputTokens int64 `json:"reasoning_output_tokens"`
		TotalTokens           int64 `json:"total_tokens"`
	}
	type rateLimitWindow struct {
		UsedPercent   float64 `json:"used_percent"`
		WindowMinutes int     `json:"window_minutes"`
		ResetsAt      int64   `json:"resets_at"`
	}
	type rateLimitsPayload struct {
		LimitID   string           `json:"limit_id"`
		LimitName string           `json:"limit_name"`
		PlanType  string           `json:"plan_type"`
		Primary   *rateLimitWindow `json:"primary"`
		Secondary *rateLimitWindow `json:"secondary"`
	}

	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.Contains(line, `"token_count"`) {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Payload struct {
				Type string `json:"type"`
				Info *struct {
					TotalTokenUsage *tokenUsagePayload `json:"total_token_usage"`
				} `json:"info"`
				RateLimits *rateLimitsPayload `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Payload.Type != "token_count" {
			continue
		}
		if !res.HasDetail && ev.Payload.Info != nil && ev.Payload.Info.TotalTokenUsage != nil {
			tu := ev.Payload.Info.TotalTokenUsage
			freshIn := tu.InputTokens - tu.CachedInputTokens - tu.CacheWriteInputTokens
			if freshIn < 0 {
				freshIn = 0
			}
			total := tu.TotalTokens
			if total <= 0 {
				total = freshIn + tu.CachedInputTokens + tu.CacheWriteInputTokens + tu.OutputTokens
			}
			res.HasDetail = true
			res.InputFresh = freshIn
			res.CacheRead = tu.CachedInputTokens
			res.CacheWrite = tu.CacheWriteInputTokens
			res.Output = tu.OutputTokens
			res.Reasoning = tu.ReasoningOutputTokens
			res.Total = total
		}
		if len(res.Quotas) == 0 && ev.Payload.RateLimits != nil {
			rl := ev.Payload.RateLimits
			baseLabel := strings.TrimSpace(rl.LimitName)
			if baseLabel == "" {
				baseLabel = strings.TrimSpace(rl.LimitID)
			}
			if baseLabel == "" || strings.EqualFold(baseLabel, "codex") {
				baseLabel = "Codex"
			}
			appendWin := func(suffix string, w *rateLimitWindow) {
				if w == nil {
					return
				}
				lbl := baseLabel
				if w.WindowMinutes >= 1440 {
					lbl = fmt.Sprintf("%s %d天额度", baseLabel, w.WindowMinutes/1440)
				} else if w.WindowMinutes >= 60 {
					lbl = fmt.Sprintf("%s %d小时额度", baseLabel, w.WindowMinutes/60)
				} else if suffix != "" {
					lbl = baseLabel + " " + suffix
				}
				usedPct := math.Round(w.UsedPercent*10) / 10
				remPct := math.Round((100.0-usedPct)*10) / 10
				if remPct < 0 {
					remPct = 0
				}
				winKey := "extra"
				if w.WindowMinutes >= 1440 {
					winKey = "weekly"
				} else if w.WindowMinutes == 300 {
					winKey = "5h"
				}
				res.Quotas = append(res.Quotas, protocol.UsageQuotaInfo{
					Agent:            "codex",
					Group:            "Codex",
					Label:            lbl,
					Window:           winKey,
					PlanType:         strings.TrimSpace(rl.PlanType),
					UsedPercent:      usedPct,
					RemainingPercent: remPct,
					WindowMinutes:    w.WindowMinutes,
					ResetsAt:         w.ResetsAt,
					Source:           "codex_rollout",
				})
			}
			appendWin("主窗口", rl.Primary)
			appendWin("副窗口", rl.Secondary)
		}
		if res.HasDetail && len(res.Quotas) > 0 {
			break
		}
	}

	usageCacheMu.Lock()
	if len(codexRolloutCache) > 2000 {
		codexRolloutCache = map[string]cachedCodexRolloutUsage{}
	}
	codexRolloutCache[path] = res
	usageCacheMu.Unlock()
	return res, res.HasDetail
}

func scanClaudeJSONLFile(path string) (cachedClaudeFileUsage, error) {
	st, err := os.Stat(path)
	if err != nil {
		return cachedClaudeFileUsage{}, err
	}
	size := st.Size()
	mtime := st.ModTime().Unix()

	usageCacheMu.Lock()
	if c, ok := claudeSessionCache[path]; ok && c.Size == size && c.ModTime == mtime {
		usageCacheMu.Unlock()
		return c, nil
	}
	usageCacheMu.Unlock()

	f, err := os.Open(path)
	if err != nil {
		return cachedClaudeFileUsage{}, err
	}
	defer f.Close()

	res := cachedClaudeFileUsage{
		Size:      size,
		ModTime:   mtime,
		SessionID: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)),
	}

	byMsgID := map[string]claudeMsgUsage{}
	msgOrder := make([]string, 0, 32)
	anonIdx := 0

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 128*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.Contains(line, `"usage"`) || !strings.Contains(line, `"assistant"`) {
			continue
		}
		var entry struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			CWD       string `json:"cwd"`
			SessionID string `json:"sessionId"`
			Message   *struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Usage *struct {
					InputTokens              int64 `json:"input_tokens"`
					OutputTokens             int64 `json:"output_tokens"`
					CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
					CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
					OutputTokensDetails      *struct {
						ThinkingTokens int64 `json:"thinking_tokens"`
					} `json:"output_tokens_details"`
				} `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &entry) != nil {
			continue
		}
		if entry.Type != "assistant" || entry.Message == nil || entry.Message.Usage == nil {
			continue
		}
		model := strings.TrimSpace(entry.Message.Model)
		if model == "" || strings.EqualFold(model, "<synthetic>") {
			continue
		}
		if entry.SessionID != "" {
			res.SessionID = entry.SessionID
		}
		if entry.CWD != "" && res.CWD == "" {
			res.CWD = entry.CWD
		}
		u := entry.Message.Usage
		var thinking int64
		if u.OutputTokensDetails != nil {
			thinking = u.OutputTokensDetails.ThinkingTokens
		}
		if u.InputTokens == 0 && u.OutputTokens == 0 && u.CacheReadInputTokens == 0 && u.CacheCreationInputTokens == 0 {
			continue
		}

		ts := mtime
		if entry.Timestamp != "" {
			if parsed, pErr := time.Parse(time.RFC3339Nano, entry.Timestamp); pErr == nil {
				ts = parsed.Unix()
			} else if parsed, pErr := time.Parse(time.RFC3339, entry.Timestamp); pErr == nil {
				ts = parsed.Unix()
			}
		}
		msgID := strings.TrimSpace(entry.Message.ID)
		if msgID == "" {
			anonIdx++
			msgID = fmt.Sprintf("_anon_%d", anonIdx)
		}
		cur := claudeMsgUsage{
			Timestamp:  ts,
			Model:      model,
			CWD:        strings.TrimSpace(entry.CWD),
			Input:      u.InputTokens,
			Output:     u.OutputTokens,
			CacheRead:  u.CacheReadInputTokens,
			CacheWrite: u.CacheCreationInputTokens,
			Reasoning:  thinking,
		}
		if prev, exists := byMsgID[msgID]; exists {
			// Streaming chunks share the same message.id; keep the cumulative maximum.
			if cur.Input < prev.Input {
				cur.Input = prev.Input
			}
			if cur.Output < prev.Output {
				cur.Output = prev.Output
			}
			if cur.CacheRead < prev.CacheRead {
				cur.CacheRead = prev.CacheRead
			}
			if cur.CacheWrite < prev.CacheWrite {
				cur.CacheWrite = prev.CacheWrite
			}
			if cur.Reasoning < prev.Reasoning {
				cur.Reasoning = prev.Reasoning
			}
			if cur.CWD == "" {
				cur.CWD = prev.CWD
			}
			byMsgID[msgID] = cur
		} else {
			msgOrder = append(msgOrder, msgID)
			byMsgID[msgID] = cur
		}
	}

	res.Messages = make([]claudeMsgUsage, 0, len(msgOrder))
	for _, id := range msgOrder {
		m := byMsgID[id]
		if m.CWD == "" {
			m.CWD = res.CWD
		}
		res.Messages = append(res.Messages, m)
	}

	usageCacheMu.Lock()
	if len(claudeSessionCache) > 3000 {
		claudeSessionCache = map[string]cachedClaudeFileUsage{}
	}
	claudeSessionCache[path] = res
	usageCacheMu.Unlock()
	return res, nil
}

// readPBVarint reads a protobuf varint from buf[idx:] and returns (value, nextIdx, ok).
func readPBVarint(buf []byte, idx int) (uint64, int, bool) {
	var v uint64
	var shift uint
	for idx < len(buf) && shift < 64 {
		b := buf[idx]
		idx++
		v |= uint64(b&0x7f) << shift
		if b&0x80 == 0 {
			return v, idx, true
		}
		shift += 7
	}
	return 0, idx, false
}

// skipPBField skips a single protobuf field value given wire type wt.
func skipPBField(buf []byte, idx int, wt uint64) (int, bool) {
	switch wt {
	case 0:
		_, next, ok := readPBVarint(buf, idx)
		return next, ok
	case 1:
		if idx+8 > len(buf) {
			return idx, false
		}
		return idx + 8, true
	case 2:
		ln, next, ok := readPBVarint(buf, idx)
		if !ok || next+int(ln) > len(buf) {
			return idx, false
		}
		return next + int(ln), true
	case 5:
		if idx+4 > len(buf) {
			return idx, false
		}
		return idx + 4, true
	default:
		return idx, false
	}
}

// parseAgyGenMetadataUsage decodes Antigravity's per-turn gen_metadata protobuf blob:
// top-level field 1 (length-delimited) ->
//
//	field 19 (string): model name (e.g. "gemini-4-neon")
//	field 4 (length-delimited usage):
//	  field 2 (varint): fresh uncached input tokens
//	  field 3 (varint): output tokens (thinking + response)
//	  field 4 (varint): cache write tokens
//	  field 5 (varint): cached input read tokens
//	  field 9 (varint): thinking/reasoning output tokens
//
// Note: field 6 is a constant API provider enum (e.g. 24), intentionally ignored.
func parseAgyGenMetadataUsage(blob []byte) (model string, inputFresh, output, cacheRead, cacheWrite, reasoning int64, ok bool) {
	i := 0
	for i < len(blob) {
		tag, next, good := readPBVarint(blob, i)
		if !good {
			break
		}
		field := tag >> 3
		wt := tag & 7
		if field == 1 && wt == 2 {
			ln, start, goodLen := readPBVarint(blob, next)
			if !goodLen || start+int(ln) > len(blob) {
				break
			}
			inner := blob[start : start+int(ln)]
			j := 0
			for j < len(inner) {
				t2, n2, g2 := readPBVarint(inner, j)
				if !g2 {
					break
				}
				f2 := t2 >> 3
				wt2 := t2 & 7
				if f2 == 19 && wt2 == 2 {
					mln, mstart, gm := readPBVarint(inner, n2)
					if !gm || mstart+int(mln) > len(inner) {
						break
					}
					cand := inner[mstart : mstart+int(mln)]
					if utf8.Valid(cand) {
						model = strings.TrimSpace(string(cand))
					}
					j = mstart + int(mln)
				} else if f2 == 4 && wt2 == 2 {
					uln, ustart, gu := readPBVarint(inner, n2)
					if !gu || ustart+int(uln) > len(inner) {
						break
					}
					ubuf := inner[ustart : ustart+int(uln)]
					k := 0
					for k < len(ubuf) {
						t3, n3, g3 := readPBVarint(ubuf, k)
						if !g3 {
							break
						}
						f3 := t3 >> 3
						wt3 := t3 & 7
						if wt3 == 0 {
							val, n4, g4 := readPBVarint(ubuf, n3)
							if !g4 {
								break
							}
							switch f3 {
							case 2:
								inputFresh = int64(val)
							case 3:
								output = int64(val)
							case 4:
								cacheWrite = int64(val)
							case 5:
								cacheRead = int64(val)
							case 9:
								reasoning = int64(val)
							}
							k = n4
						} else {
							nk, g4 := skipPBField(ubuf, n3, wt3)
							if !g4 {
								break
							}
							k = nk
						}
					}
					j = ustart + int(uln)
				} else {
					nj, g3 := skipPBField(inner, n2, wt2)
					if !g3 {
						break
					}
					j = nj
				}
			}
			if inputFresh > 0 || output > 0 || cacheRead > 0 || cacheWrite > 0 {
				return model, inputFresh, output, cacheRead, cacheWrite, reasoning, true
			}
			i = start + int(ln)
		} else {
			ni, g2 := skipPBField(blob, next, wt)
			if !g2 {
				break
			}
			i = ni
		}
	}
	return "", 0, 0, 0, 0, 0, false
}

// scanAgyConvDBUsage reads per-model exact token usage from one Antigravity conversation SQLite DB
// using in-process modernc.org/sqlite (read-only query_only) with mtime+WAL cache.
func scanAgyConvDBUsage(dbPath string) ([]agyModelUsageBucket, bool) {
	st, err := os.Stat(dbPath)
	if err != nil || st.IsDir() {
		return nil, false
	}
	dbSize := st.Size()
	dbMtime := st.ModTime().Unix()
	var walSize, walMtime int64
	if wst, wErr := os.Stat(dbPath + "-wal"); wErr == nil {
		walSize = wst.Size()
		walMtime = wst.ModTime().Unix()
	}

	usageCacheMu.Lock()
	if c, ok := agyConvDBCache[dbPath]; ok &&
		c.DBSize == dbSize && c.DBModTime == dbMtime &&
		c.WALSize == walSize && c.WALModTime == walMtime {
		usageCacheMu.Unlock()
		return c.Models, len(c.Models) > 0
	}
	usageCacheMu.Unlock()

	dsn := "file:" + filepath.ToSlash(dbPath) + "?_pragma=busy_timeout(1500)&_pragma=query_only(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	rows, err := db.QueryContext(ctx, "SELECT data FROM gen_metadata")
	if err != nil {
		return nil, false
	}
	defer rows.Close()

	byModel := map[string]*agyModelUsageBucket{}
	for rows.Next() {
		var blob []byte
		if err := rows.Scan(&blob); err != nil || len(blob) == 0 {
			continue
		}
		model, inFresh, outTok, cacheRd, cacheWr, reasoning, ok := parseAgyGenMetadataUsage(blob)
		if !ok {
			continue
		}
		if model == "" {
			model = "gemini"
		}
		b, exists := byModel[model]
		if !exists {
			b = &agyModelUsageBucket{Model: model}
			byModel[model] = b
		}
		b.Requests++
		b.InputFresh += inFresh
		b.Output += outTok
		b.CacheRead += cacheRd
		b.CacheWrite += cacheWr
		b.Reasoning += reasoning
	}

	list := make([]agyModelUsageBucket, 0, len(byModel))
	for _, b := range byModel {
		list = append(list, *b)
	}
	sort.Slice(list, func(i, j int) bool {
		return (list[i].InputFresh + list[i].Output + list[i].CacheRead) > (list[j].InputFresh + list[j].Output + list[j].CacheRead)
	})

	usageCacheMu.Lock()
	if len(agyConvDBCache) > 2000 {
		agyConvDBCache = map[string]cachedAgyConvDBUsage{}
	}
	agyConvDBCache[dbPath] = cachedAgyConvDBUsage{
		DBSize:     dbSize,
		DBModTime:  dbMtime,
		WALSize:    walSize,
		WALModTime: walMtime,
		Models:     list,
	}
	usageCacheMu.Unlock()
	return list, len(list) > 0
}

func readActiveCodexConfig(path string) (model, provider string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	text := string(raw)
	reModel := regexp.MustCompile(`(?m)^model\s*=\s*"([^"]+)"`)
	if m := reModel.FindStringSubmatch(text); len(m) == 2 {
		model = strings.TrimSpace(m[1])
	}
	reProv := regexp.MustCompile(`(?m)^model_provider\s*=\s*"([^"]+)"`)
	if m := reProv.FindStringSubmatch(text); len(m) == 2 {
		provider = strings.TrimSpace(m[1])
	}
	return model, provider
}

func readActiveClaudeConfig(path string) (model, provider string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", ""
	}
	var cfg struct {
		Model string            `json:"model"`
		Env   map[string]string `json:"env"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return "", ""
	}
	model = strings.TrimSpace(cfg.Model)
	if baseURL := strings.TrimSpace(cfg.Env["ANTHROPIC_BASE_URL"]); baseURL != "" {
		if u, uErr := url.Parse(baseURL); uErr == nil && u.Host != "" {
			provider = u.Host
		} else {
			provider = "custom"
		}
	} else {
		provider = "anthropic"
	}
	return model, provider
}

// CollectLocalUsageStats aggregates real local token usage, cost estimates, quotas, and project activity
// across Codex, Claude Code (including subagents), and Antigravity (exact protobuf gen_metadata + steps).
func CollectLocalUsageStats(rng string, refresh bool) protocol.UsageStatsRespPayload {
	return CollectLocalUsageStatsWithRequest(protocol.UsageStatsReqPayload{Range: rng, Refresh: refresh})
}

func CollectLocalUsageStatsWithRequest(req protocol.UsageStatsReqPayload) protocol.UsageStatsRespPayload {
	if req.Refresh {
		usageCacheMu.Lock()
		codexRolloutCache = map[string]cachedCodexRolloutUsage{}
		claudeSessionCache = map[string]cachedClaudeFileUsage{}
		agyConvDBCache = map[string]cachedAgyConvDBUsage{}
		usageCacheMu.Unlock()
	}
	opts := defaultUsageScanOptions()
	opts.ForceRefreshQuota = req.Refresh
	return collectLocalUsageStatsWithRequest(req, opts)
}

func collectLocalUsageStatsWithOptions(rng string, opts usageScanOptions) protocol.UsageStatsRespPayload {
	return collectLocalUsageStatsWithRequest(protocol.UsageStatsReqPayload{Range: rng}, opts)
}

func collectLocalUsageStatsWithRequest(req protocol.UsageStatsReqPayload, opts usageScanOptions) protocol.UsageStatsRespPayload {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	loc := now.Location()
	window := protocol.NormalizeUsageDateWindow(req, now)
	req.Agent = strings.ToLower(strings.TrimSpace(req.Agent))
	req.Model = strings.TrimSpace(req.Model)
	req.Project = strings.TrimSpace(req.Project)
	filtered := req.HasFilters()
	sqliteBin := findSQLiteBin()

	resp := protocol.UsageStatsRespPayload{
		Range:         window.Range,
		StartDate:     window.StartDate,
		EndDate:       window.EndDate,
		FilterAgent:   req.Agent,
		FilterModel:   req.Model,
		FilterProject: req.Project,
		GeneratedAt:   now.Unix(),
		ByAgent:       []protocol.UsageAgentStat{},
	}
	optionTokens := &protocol.UsageFilterOptionTokens{
		Agents: map[string]int64{}, Models: map[string]int64{}, Projects: map[string]int64{},
	}
	recordOptionTokens := func(agent, model, project string, tokens int64) {
		optionTokens.Agents[agent] += tokens
		optionTokens.Projects[project] += tokens
		if model != "" {
			optionTokens.Models[model] += tokens
		}
	}

	codexActiveModel, codexActiveProvider := readActiveCodexConfig(opts.CodexConfigPath)
	claudeActiveModel, claudeActiveProvider := readActiveClaudeConfig(opts.ClaudeSettings)

	agentMap := map[string]*protocol.UsageAgentStat{
		"codex": {
			Agent:        "codex",
			DisplayName:  "Codex",
			ActiveModel:  codexActiveModel,
			Provider:     codexActiveProvider,
			TokenTracked: true,
		},
		"antigravity": {
			Agent:        "antigravity",
			DisplayName:  "Antigravity",
			ActiveModel:  "Gemini",
			Provider:     "google",
			TokenTracked: true,
		},
		"claude": {
			Agent:        "claude",
			DisplayName:  "Claude Code",
			ActiveModel:  claudeActiveModel,
			Provider:     claudeActiveProvider,
			TokenTracked: true,
		},
	}

	type projectAcc struct {
		stat   protocol.UsageProjectStat
		agents map[string]bool
	}
	projectMap := map[string]*projectAcc{}
	ensureProject := func(name, path string) *projectAcc {
		key := strings.ToLower(name)
		acc, ok := projectMap[key]
		if !ok {
			acc = &projectAcc{
				stat: protocol.UsageProjectStat{
					Project:     name,
					ProjectPath: path,
				},
				agents: map[string]bool{},
			}
			projectMap[key] = acc
		}
		if acc.stat.ProjectPath == "" && path != "" {
			acc.stat.ProjectPath = path
		}
		return acc
	}

	modelMap := map[string]*protocol.UsageModelStat{}
	ensureModel := func(agent, model string) *protocol.UsageModelStat {
		model = strings.TrimSpace(model)
		if model == "" {
			model = "unknown"
		}
		key := agent + "|" + strings.ToLower(model)
		ms, ok := modelMap[key]
		if !ok {
			ms = &protocol.UsageModelStat{
				Agent: agent,
				Model: model,
			}
			modelMap[key] = ms
		}
		return ms
	}

	dailyMap := map[string]*protocol.UsageDailyBucket{}
	ensureDay := func(dateStr string) *protocol.UsageDailyBucket {
		b, ok := dailyMap[dateStr]
		if !ok {
			lbl := dateStr
			if len(dateStr) >= 10 {
				lbl = dateStr[5:10]
			}
			b = &protocol.UsageDailyBucket{
				Date:  dateStr,
				Label: lbl,
			}
			dailyMap[dateStr] = b
		}
		return b
	}
	for _, date := range window.DenseDays() {
		ensureDay(date)
	}

	// 1) Codex local SQLite + recent rollout JSONL breakdown & rate_limits
	var latestQuotaTime int64
	var latestQuotas []protocol.UsageQuotaInfo
	if sqliteBin != "" && opts.CodexDBPath != "" {
		if _, err := os.Stat(opts.CodexDBPath); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			q := `SELECT id, rollout_path, created_at, updated_at, updated_at_ms, model, model_provider, cwd, tokens_used, thread_source FROM threads`
			out, qErr := runSQLiteJSON(ctx, sqliteBin, opts.CodexDBPath, q)
			cancel()
			if qErr == nil && len(out) > 0 {
				var rows []codexUsageThreadRow
				if json.Unmarshal(out, &rows) == nil {
					type datedRow struct {
						row codexUsageThreadRow
						ts  int64
					}
					matched := make([]datedRow, 0, len(rows))
					for _, r := range rows {
						var fileMtime int64
						if r.RolloutPath != "" {
							if st, sErr := os.Stat(r.RolloutPath); sErr == nil {
								fileMtime = st.ModTime().Unix()
							}
						}
						ts := normalizeCodexEpoch(r.UpdatedAt, r.UpdatedAtMs, fileMtime, now.Unix())
						if ts == 0 && r.CreatedAt >= 1577836800 && r.CreatedAt <= now.Unix()+86400 {
							ts = r.CreatedAt
						}
						if !window.ContainsUnix(ts) {
							continue
						}
						matched = append(matched, datedRow{row: r, ts: ts})
					}
					sort.Slice(matched, func(i, j int) bool {
						return matched[i].ts > matched[j].ts
					})

					maxScans := opts.MaxRolloutScans
					if maxScans <= 0 {
						maxScans = 180
					}
					scanned := 0
					for _, item := range matched {
						r := item.row
						ts := item.ts
						modelName := strings.TrimSpace(r.Model)
						if modelName == "" {
							modelName = codexActiveModel
						}
						if modelName == "" {
							modelName = "codex"
						}
						var tok protocol.UsageTokenTotals
						hasDetail := false
						if scanned < maxScans && strings.TrimSpace(r.RolloutPath) != "" {
							scanned++
							if detail, ok := probeCodexRolloutUsage(r.RolloutPath); ok {
								hasDetail = true
								tok.InputTokens = detail.InputFresh
								tok.CacheReadTokens = detail.CacheRead
								tok.CacheWriteTokens = detail.CacheWrite
								tok.OutputTokens = detail.Output
								tok.ReasoningTokens = detail.Reasoning
								tok.TotalTokens = detail.Total
								if r.TokensUsed > tok.TotalTokens {
									tok.TotalTokens = r.TokensUsed
								}
								if len(detail.Quotas) > 0 && detail.UpdatedUnix >= latestQuotaTime {
									latestQuotaTime = detail.UpdatedUnix
									latestQuotas = detail.Quotas
								}
							} else if len(detail.Quotas) > 0 && detail.UpdatedUnix >= latestQuotaTime {
								latestQuotaTime = detail.UpdatedUnix
								latestQuotas = detail.Quotas
							}
						}
						if tok.TotalTokens == 0 {
							tok.TotalTokens = r.TokensUsed
						}
						projName, _, projPath := matchProjectForPath(r.CWD, opts.Projects)
						projName = usageProjectName(projName, projPath)
						recordOptionTokens("codex", modelName, projName, tok.TotalTokens)
						if !req.MatchesAgentProject("codex", projName, projPath) || !req.MatchesModel(modelName) {
							continue
						}
						if strings.EqualFold(strings.TrimSpace(r.ThreadSource), "automation") {
							resp.AutomationSessions++
						}
						if hasDetail {
							resp.DetailedSessions++
						}
						tok.EstimatedCostUSD = estimateTokenCostUSD("codex", modelName, tok)
						tok.Finalize()

						resp.Totals.Add(tok)
						resp.TotalSessions++
						agentMap["codex"].Sessions++
						agentMap["codex"].Tokens.Add(tok)

						ms := ensureModel("codex", modelName)
						ms.Sessions++
						ms.Tokens.Add(tok)

						pa := ensureProject(projName, projPath)
						pa.stat.Sessions++
						pa.stat.Tokens.Add(tok)
						pa.agents["codex"] = true
						if ts > pa.stat.LastActiveAt {
							pa.stat.LastActiveAt = ts
						}

						if ts != 0 {
							day := time.Unix(ts, 0).In(loc).Format("2006-01-02")
							dbkt := ensureDay(day)
							dbkt.CodexTokens += tok.TotalTokens
							dbkt.TotalTokens += tok.TotalTokens
							dbkt.CacheReadTokens += tok.CacheReadTokens
							dbkt.NetCodexTokens += tok.NetTokens
							dbkt.NetTotalTokens += tok.NetTokens
							dbkt.Sessions++
							dbkt.EstimatedCostUSD += tok.EstimatedCostUSD
						}
					}
				}
			}
		}
	}
	if len(latestQuotas) > 0 {
		resp.Quotas = latestQuotas
	}

	// 2) Claude Code JSONL transcripts (recursive walk across ~/.claude, CLAUDE_CONFIG_DIR & ~/.claude-switcher accounts!)
	var claudeProjRoots []string
	seenClaudeRoots := map[string]bool{}
	addClaudeRoot := func(dir string) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			return
		}
		info, sErr := os.Stat(dir)
		if sErr != nil || !info.IsDir() {
			return
		}
		key := filepath.Clean(dir)
		if real, rErr := filepath.EvalSymlinks(key); rErr == nil && real != "" {
			key = filepath.Clean(real)
		}
		if seenClaudeRoots[key] {
			return
		}
		seenClaudeRoots[key] = true
		claudeProjRoots = append(claudeProjRoots, dir)
	}
	addClaudeRoot(opts.ClaudeProjectsDir)
	for _, extra := range opts.ExtraClaudeProjectsDirs {
		addClaudeRoot(extra)
	}
	var claudeTopModel string
	var claudeTopModelTok int64
	seenClaudeFiles := map[string]bool{}
	for _, claudeRoot := range claudeProjRoots {
		var claudeFiles []string
		_ = filepath.WalkDir(claudeRoot, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() && strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
				claudeFiles = append(claudeFiles, p)
			}
			return nil
		})
		for _, fp := range claudeFiles {
			realFP := filepath.Clean(fp)
			if eval, eErr := filepath.EvalSymlinks(realFP); eErr == nil && eval != "" {
				realFP = filepath.Clean(eval)
			}
			if seenClaudeFiles[realFP] {
				continue
			}
			seenClaudeFiles[realFP] = true
			cf, pErr := scanClaudeJSONLFile(fp)
			if pErr != nil || len(cf.Messages) == 0 {
				continue
			}
			// Determine top-level project folder name under claudeRoot as fallback
			relProjFolder := ""
			if rel, rErr := filepath.Rel(claudeRoot, fp); rErr == nil {
				parts := strings.Split(filepath.ToSlash(rel), "/")
				if len(parts) > 0 {
					relProjFolder = parts[0]
				}
			}

			sessionCounted := false
			sessionModels := map[string]bool{}
			sessionProjects := map[string]bool{}
			sessionDays := map[string]bool{}

			for _, m := range cf.Messages {
				if !window.ContainsUnix(m.Timestamp) {
					continue
				}
				cwd := m.CWD
				if cwd == "" {
					cwd = cf.CWD
				}
				projName, _, projPath := matchProjectForPath(cwd, opts.Projects)
				if projName == "" {
					projName = relProjFolder
				}
				projName = usageProjectName(projName, projPath)
				tok := protocol.UsageTokenTotals{
					InputTokens:      m.Input,
					OutputTokens:     m.Output,
					CacheReadTokens:  m.CacheRead,
					CacheWriteTokens: m.CacheWrite,
					ReasoningTokens:  m.Reasoning,
					TotalTokens:      m.Input + m.Output + m.CacheRead + m.CacheWrite,
				}
				recordOptionTokens("claude", m.Model, projName, tok.TotalTokens)
				if !req.MatchesAgentProject("claude", projName, projPath) || !req.MatchesModel(m.Model) {
					continue
				}
				tok.EstimatedCostUSD = estimateTokenCostUSD("claude", m.Model, tok)
				tok.Finalize()

				resp.Totals.Add(tok)
				agentMap["claude"].Tokens.Add(tok)
				if !sessionCounted {
					sessionCounted = true
					resp.TotalSessions++
					resp.DetailedSessions++
					agentMap["claude"].Sessions++
				}

				ms := ensureModel("claude", m.Model)
				ms.Requests++
				if key := strings.ToLower(ms.Model); !sessionModels[key] {
					sessionModels[key] = true
					ms.Sessions++
				}
				ms.Tokens.Add(tok)
				if ms.Tokens.TotalTokens > claudeTopModelTok {
					claudeTopModelTok = ms.Tokens.TotalTokens
					claudeTopModel = m.Model
				}

				pa := ensureProject(projName, projPath)
				if !sessionProjects[strings.ToLower(pa.stat.Project)] {
					sessionProjects[strings.ToLower(pa.stat.Project)] = true
					pa.stat.Sessions++
				}
				pa.stat.Tokens.Add(tok)
				pa.agents["claude"] = true
				if m.Timestamp > pa.stat.LastActiveAt {
					pa.stat.LastActiveAt = m.Timestamp
				}

				day := time.Unix(m.Timestamp, 0).In(loc).Format(time.DateOnly)
				dbkt := ensureDay(day)
				dbkt.ClaudeTokens += tok.TotalTokens
				dbkt.TotalTokens += tok.TotalTokens
				dbkt.CacheReadTokens += tok.CacheReadTokens
				dbkt.NetClaudeTokens += tok.NetTokens
				dbkt.NetTotalTokens += tok.NetTokens
				if !sessionDays[day] {
					sessionDays[day] = true
					dbkt.Sessions++
				}
				dbkt.EstimatedCostUSD += tok.EstimatedCostUSD
			}
		}
	}
	if claudeTopModel != "" && agentMap["claude"].ActiveModel == "" {
		agentMap["claude"].ActiveModel = claudeTopModel
	}

	// 3) Antigravity App (~/.gemini/antigravity) + agy CLI (~/.gemini/antigravity-cli)
	// conversation_summaries.db + per-conversation conversations/<id>.db exact gen_metadata tokens!
	type agyRootPair struct {
		sumDB    string
		convsDir string
	}
	var agyRoots []agyRootPair
	if opts.AgyDBPath != "" || opts.AgyConvsDir != "" {
		agyRoots = append(agyRoots, agyRootPair{sumDB: opts.AgyDBPath, convsDir: opts.AgyConvsDir})
	}
	for _, root := range opts.ExtraAgyRoots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		agyRoots = append(agyRoots, agyRootPair{
			sumDB:    filepath.Join(root, "conversation_summaries.db"),
			convsDir: filepath.Join(root, "conversations"),
		})
	}

	seenAgyConvIDs := map[string]bool{}
	var agyTopModel string
	var agyTopModelTok int64

	recordAgyConvTokens := func(convsDir, convID string, ts int64, projName, projPath string, stepCount int) {
		projName = usageProjectName(projName, projPath)
		matchesProject := req.MatchesAgentProject("antigravity", projName, projPath)
		var convTotal protocol.UsageTokenTotals
		var matchingRequests int
		if convsDir != "" && convID != "" {
			convDBPath := filepath.Join(convsDir, convID+".db")
			if buckets, ok := scanAgyConvDBUsage(convDBPath); ok {
				for _, b := range buckets {
					tok := protocol.UsageTokenTotals{
						InputTokens:      b.InputFresh,
						OutputTokens:     b.Output,
						CacheReadTokens:  b.CacheRead,
						CacheWriteTokens: b.CacheWrite,
						ReasoningTokens:  b.Reasoning,
						TotalTokens:      b.InputFresh + b.Output + b.CacheRead + b.CacheWrite,
					}
					recordOptionTokens("antigravity", b.Model, projName, tok.TotalTokens)
					if !matchesProject || !req.MatchesModel(b.Model) {
						continue
					}
					matchingRequests += b.Requests
					tok.EstimatedCostUSD = estimateTokenCostUSD("antigravity", b.Model, tok)
					tok.Finalize()

					convTotal.Add(tok)
					ms := ensureModel("antigravity", b.Model)
					ms.Sessions++
					ms.Requests += b.Requests
					ms.Tokens.Add(tok)
					if ms.Tokens.TotalTokens > agyTopModelTok {
						agyTopModelTok = ms.Tokens.TotalTokens
						agyTopModel = b.Model
					}
				}
			} else {
				recordOptionTokens("antigravity", "", projName, 0)
			}
		} else {
			recordOptionTokens("antigravity", "", projName, 0)
		}
		if !matchesProject || (req.Model != "" && matchingRequests == 0) {
			return
		}
		if matchingRequests > 0 {
			resp.DetailedSessions++
		}
		if req.Model != "" {
			// The summary's step_count covers the whole conversation. Generation metadata
			// identifies the recorded model steps within that conversation.
			stepCount = matchingRequests
		}
		resp.TotalSessions++
		agentMap["antigravity"].Sessions++
		resp.TotalSteps += stepCount
		agentMap["antigravity"].Steps += stepCount
		if convTotal.TotalTokens > 0 {
			resp.Totals.Add(convTotal)
			agentMap["antigravity"].Tokens.Add(convTotal)
		}

		pa := ensureProject(projName, projPath)
		pa.stat.Sessions++
		pa.stat.Steps += stepCount
		if convTotal.TotalTokens > 0 {
			pa.stat.Tokens.Add(convTotal)
		}
		pa.agents["antigravity"] = true
		if ts > pa.stat.LastActiveAt {
			pa.stat.LastActiveAt = ts
		}

		if ts != 0 {
			day := time.Unix(ts, 0).In(loc).Format("2006-01-02")
			dbkt := ensureDay(day)
			dbkt.Sessions++
			dbkt.Steps += stepCount
			if convTotal.TotalTokens > 0 {
				dbkt.AntigravityTokens += convTotal.TotalTokens
				dbkt.TotalTokens += convTotal.TotalTokens
				dbkt.CacheReadTokens += convTotal.CacheReadTokens
				dbkt.NetAntigravityTokens += convTotal.NetTokens
				dbkt.NetTotalTokens += convTotal.NetTokens
				dbkt.EstimatedCostUSD += convTotal.EstimatedCostUSD
			}
		}
	}

	for _, ar := range agyRoots {
		if sqliteBin != "" && ar.sumDB != "" {
			if _, err := os.Stat(ar.sumDB); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
				q := `SELECT conversation_id, project_id, step_count, workspace_uris, last_modified_time FROM conversation_summaries`
				out, qErr := runSQLiteJSON(ctx, sqliteBin, ar.sumDB, q)
				cancel()
				if qErr == nil && len(out) > 0 {
					var rows []agySummaryRow
					if json.Unmarshal(out, &rows) == nil {
						for _, r := range rows {
							if r.ConversationID == "" || seenAgyConvIDs[r.ConversationID] {
								continue
							}
							seenAgyConvIDs[r.ConversationID] = true
							ts := parseTimeUnix(r.LastModifiedTime)
							if ts == 0 && ar.convsDir != "" {
								if st, sErr := os.Stat(filepath.Join(ar.convsDir, r.ConversationID+".db")); sErr == nil {
									ts = st.ModTime().Unix()
								}
							}
							if !window.ContainsUnix(ts) {
								continue
							}
							projName := ""
							projPath := ""
							if lp, ok := opts.Projects[r.ProjectID]; ok {
								projName = lp.Name
								projPath = lp.Path
							}
							if projName == "" || projPath == "" {
								var uris []string
								if json.Unmarshal([]byte(r.WorkspaceURIs), &uris) == nil && len(uris) > 0 {
									p := decodeFileURI(uris[0])
									name, _, path := matchProjectForPath(p, opts.Projects)
									if projName == "" {
										projName = name
									}
									if projPath == "" {
										projPath = path
									}
								}
							}
							recordAgyConvTokens(ar.convsDir, r.ConversationID, ts, projName, projPath, r.StepCount)
						}
					}
				}
			}
		}
		// Also capture any conversations/<id>.db not listed in conversation_summaries.db
		if ar.convsDir != "" {
			if entries, err := os.ReadDir(ar.convsDir); err == nil {
				for _, e := range entries {
					if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") {
						continue
					}
					cid := strings.TrimSuffix(e.Name(), ".db")
					if seenAgyConvIDs[cid] {
						continue
					}
					seenAgyConvIDs[cid] = true
					info, iErr := e.Info()
					if iErr != nil {
						continue
					}
					ts := info.ModTime().Unix()
					if !window.ContainsUnix(ts) {
						continue
					}
					recordAgyConvTokens(ar.convsDir, cid, ts, "", "", 0)
				}
			}
		}
	}
	if agyTopModel != "" {
		agentMap["antigravity"].ActiveModel = agyTopModel
	}
	if agentMap["antigravity"].Tokens.TotalTokens == 0 && agentMap["antigravity"].Sessions > 0 {
		agentMap["antigravity"].TokenTracked = false
		agentMap["antigravity"].Note = "历史旧格式会话仅保留步数统计"
	}

	if opts.OMPSessionsDir != "" {
		agent := &protocol.UsageAgentStat{Agent: protocol.ToolOMP, DisplayName: "OMP", TokenTracked: true}
		agentMap[protocol.ToolOMP] = agent
		var latest int64
		for _, session := range scanOMPUsage(opts.OMPSessionsDir, window) {
			name, _, path := matchProjectForPath(session.cwd, opts.Projects)
			name = usageProjectName(name, path)
			matchesProject := req.MatchesAgentProject(protocol.ToolOMP, name, path)
			var project *projectAcc
			models, days := map[string]bool{}, map[string]bool{}
			for _, call := range session.calls {
				recordOptionTokens(protocol.ToolOMP, call.model, name, call.tokens.TotalTokens)
				if !matchesProject || !req.MatchesModel(call.model) {
					continue
				}
				if project == nil {
					project = ensureProject(name, path)
					project.agents[protocol.ToolOMP] = true
					project.stat.Sessions++
					agent.Sessions++
					resp.TotalSessions++
					resp.DetailedSessions++
				}
				if call.timestamp >= latest {
					latest = call.timestamp
					agent.ActiveModel, agent.Provider = call.model, call.provider
				}
				project.stat.LastActiveAt = max(project.stat.LastActiveAt, call.timestamp)
				addOMPUsage(&agent.Tokens, call.tokens)
				addOMPUsage(&project.stat.Tokens, call.tokens)
				addOMPUsage(&resp.Totals, call.tokens)

				model := ensureModel(protocol.ToolOMP, call.model)
				model.Provider = call.provider
				model.Requests++
				addOMPUsage(&model.Tokens, call.tokens)
				if !models[model.Model] {
					models[model.Model] = true
					model.Sessions++
				}

				date := time.Unix(call.timestamp, 0).In(loc).Format("2006-01-02")
				day := ensureDay(date)
				day.OMPTokens += call.tokens.TotalTokens
				day.TotalTokens += call.tokens.TotalTokens
				day.CacheReadTokens += call.tokens.CacheReadTokens
				net := call.tokens.ComputedNetTokens()
				day.NetOMPTokens += net
				day.NetTotalTokens += net
				day.EstimatedCostUSD += call.tokens.EstimatedCostUSD
				if !days[date] {
					days[date] = true
					day.Sessions++
				}
			}
		}
	}

	// 4) Quosparr/Orca-style live quotas (Antigravity agy CLI + Codex official API & Reset Credits + Claude OAuth API + didcodexreset)
	if opts.IncludeLiveQuotas {
		agyQ, codexLiveQ, claudeLiveQ, resetCredits, resetFeed := collectLiveQuotasBundle(opts.ForceRefreshQuota, now)
		var combined []protocol.UsageQuotaInfo
		if len(agyQ) > 0 {
			combined = append(combined, agyQ...)
		}
		if len(codexLiveQ) > 0 {
			combined = append(combined, codexLiveQ...)
		} else if len(resp.Quotas) > 0 {
			combined = append(combined, resp.Quotas...)
		}
		if len(claudeLiveQ) > 0 {
			combined = append(combined, claudeLiveQ...)
		}
		if len(combined) > 0 {
			resp.Quotas = combined
		}
		resp.CodexResetCredits = resetCredits
		resp.CodexResetFeed = resetFeed
	}

	// Finalize sorted slices
	resp.Totals.Finalize()
	resp.FilterOptions = optionTokens.Options()
	resp.FilterOptionTokens = optionTokens

	agentOrder := []string{"codex", "antigravity", "claude", protocol.ToolOMP}
	for _, k := range agentOrder {
		a := agentMap[k]
		if a == nil || (filtered && a.Sessions == 0) {
			continue
		}
		a.Tokens.Finalize()
		resp.ByAgent = append(resp.ByAgent, *a)
	}

	models := make([]protocol.UsageModelStat, 0, len(modelMap))
	for _, m := range modelMap {
		m.Tokens.Finalize()
		models = append(models, *m)
	}
	sort.Slice(models, func(i, j int) bool {
		if models[i].Tokens.TotalTokens != models[j].Tokens.TotalTokens {
			return models[i].Tokens.TotalTokens > models[j].Tokens.TotalTokens
		}
		return models[i].Sessions > models[j].Sessions
	})
	resp.ByModel = models

	projects := make([]protocol.UsageProjectStat, 0, len(projectMap))
	for _, pa := range projectMap {
		pa.stat.Tokens.Finalize()
		ags := make([]string, 0, len(pa.agents))
		for ag := range pa.agents {
			ags = append(ags, ag)
		}
		sort.Strings(ags)
		pa.stat.Agents = ags
		projects = append(projects, pa.stat)
	}
	sort.Slice(projects, func(i, j int) bool {
		if projects[i].Tokens.TotalTokens != projects[j].Tokens.TotalTokens {
			return projects[i].Tokens.TotalTokens > projects[j].Tokens.TotalTokens
		}
		if projects[i].Steps != projects[j].Steps {
			return projects[i].Steps > projects[j].Steps
		}
		return projects[i].Sessions > projects[j].Sessions
	})
	resp.ActiveProjects = len(projects)
	if !filtered && len(projects) > 40 {
		projects = projects[:40]
	}
	resp.ByProject = projects

	daily := make([]protocol.UsageDailyBucket, 0, len(dailyMap))
	for _, d := range dailyMap {
		d.EstimatedCostUSD = math.Round(d.EstimatedCostUSD*10000) / 10000
		d.EstimatedCostCNY = math.Round(d.EstimatedCostUSD*7.25*100) / 100
		daily = append(daily, *d)
	}
	sort.Slice(daily, func(i, j int) bool {
		return daily[i].Date < daily[j].Date
	})
	if window.Range == "all" && len(daily) > 60 {
		daily = daily[len(daily)-60:]
	}
	resp.Daily = daily

	resp.Notes = []string{
		"已统一统计 Codex、Antigravity（含 conversations/*.db 精确 Token）与 Claude Code（含子 Agent）本地消耗。",
		"费用按各模型公开列表价参考估算（支持 USD/CNY 切换）；缓存命中输入均按低费率计费。",
	}
	if opts.OMPSessionsDir != "" {
		resp.Notes = append(resp.Notes, "OMP 用量来自本机会话及子 Agent 的助手消息，费用采用 OMP 记录的 USD 金额。")
	}
	return resp
}

func usageProjectName(name, path string) string {
	name = strings.TrimSpace(name)
	if name == "" && path != "" {
		name = filepath.Base(filepath.Clean(path))
	}
	if name == "" || name == "." || name == "/" {
		return "未归类目录"
	}
	return name
}

func parseTimeUnix(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.Unix()
		}
	}
	return 0
}
