package macos

import (
	"crypto/sha256"
	"encoding/json"
	"strings"

	"github.com/imchao9/visor/shared/protocol"
)

type ompUsageCall struct {
	timestamp       int64
	model, provider string
	tokens          protocol.UsageTokenTotals
}

type ompUsageSession struct {
	cwd   string
	calls []ompUsageCall
}

func (u ompUsage) totals() protocol.UsageTokenTotals {
	totals := protocol.UsageTokenTotals{
		InputTokens: u.Input, OutputTokens: u.Output, CacheReadTokens: u.CacheRead,
		CacheWriteTokens: u.CacheWrite, ReasoningTokens: u.ReasoningTokens, TotalTokens: u.TotalTokens,
	}
	if totals.TotalTokens == 0 {
		totals.TotalTokens = u.Input + u.Output + u.CacheRead + u.CacheWrite
	}
	var cost struct {
		Total float64 `json:"total"`
	}
	if json.Unmarshal(u.Cost, &cost) == nil {
		totals.EstimatedCostUSD = cost.Total
	} else {
		_ = json.Unmarshal(u.Cost, &totals.EstimatedCostUSD)
	}
	return totals
}

// Keep full cost precision until each aggregate is finalized.
func addOMPUsage(dst *protocol.UsageTokenTotals, usage protocol.UsageTokenTotals) {
	dst.InputTokens += usage.InputTokens
	dst.OutputTokens += usage.OutputTokens
	dst.CacheReadTokens += usage.CacheReadTokens
	dst.CacheWriteTokens += usage.CacheWriteTokens
	dst.ReasoningTokens += usage.ReasoningTokens
	dst.TotalTokens += usage.TotalTokens
	dst.EstimatedCostUSD += usage.EstimatedCostUSD
}

func scanOMPUsage(root string, window protocol.UsageDateWindow) []ompUsageSession {
	// OMP forks can copy assistant entries and subagent sidecars verbatim.
	type messageKey struct {
		id, timestamp, provider, model string
		content                        [32]byte
		usage                          protocol.UsageTokenTotals
	}
	seen := map[messageKey]bool{}
	sessions := map[string]int{}
	var result []ompUsageSession
	for _, file := range ompSessionTree(root) {
		var sessionID, cwd, fallbackProvider, fallbackModel string
		sessionTime := file.time
		readOMPEntries(file.path, func(entry ompEntry) bool {
			switch entry.Type {
			case "session":
				sessionID, cwd = entry.ID, entry.CWD
				if ts := parseTimeUnix(entry.Timestamp); ts != 0 {
					sessionTime = ts
				}
			case "model_change":
				fallbackProvider, fallbackModel = entry.Provider, entry.Model
				if fallbackModel == "" {
					fallbackModel = entry.ModelID
				}
			case "message":
				message := entry.Message
				if message.Role != "assistant" || message.Usage == nil || sessionID == "" {
					break
				}
				ts := parseTimeUnix(entry.Timestamp)
				if ts == 0 {
					ts = sessionTime
				}
				if !window.ContainsUnix(ts) {
					break
				}
				model, provider := message.Model, message.Provider
				if model == "" {
					model = fallbackModel
				}
				if provider == "" {
					provider = fallbackProvider
				}
				if provider == "" {
					provider, _, _ = strings.Cut(model, "/")
					if provider == model {
						provider = ""
					}
				}
				model = ompModelSelector(provider, model)
				if model == "" {
					model = "unknown"
				}
				tokens := message.Usage.totals()
				id := entry.ID
				if entry.Timestamp == "" || id == "" {
					id = sessionID + "/" + id
				}
				key := messageKey{id, entry.Timestamp, provider, model, sha256.Sum256(message.Content), tokens}
				if seen[key] {
					break
				}
				seen[key] = true
				index, found := sessions[sessionID]
				if !found {
					index = len(result)
					sessions[sessionID] = index
					result = append(result, ompUsageSession{cwd: cwd})
				}
				result[index].calls = append(result[index].calls, ompUsageCall{ts, model, provider, tokens})
			}
			return true
		})
	}
	return result
}
