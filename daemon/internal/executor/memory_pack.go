package executor

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/imchao9/visor/daemon/internal/diag"
	"github.com/imchao9/visor/shared/protocol"
)

const (
	maxRuleFileReadBytes = 512 * 1024 // 512KB safety cap per rule file
	minTruncatedRunes    = 48         // minimum useful content runes to keep when partially truncating a file
)

// MemoryPackOptions configures rule file discovery & injection behavior.
type MemoryPackOptions struct {
	Config  protocol.MemoryPackConfig
	StopDir string // Optional inclusive upper directory bound; defaults to $HOME when workingDir is under $HOME
	Source  string // "daemon" | "mac_client" | "pre_injected"
}

// DiscoveredRuleFile represents one project convention/rule file found while walking up from working_dir.
type DiscoveredRuleFile struct {
	Path              string
	RealPath          string
	Content           string
	NormalizedContent string
	ContentHash       string
	Distance          int
	Priority          int
	SubName           string
}

// DiscoverRuleFiles walks upward from workingDir (nearest -> farthest) and checks rule candidates
// in priority order (AGENTS.md -> CLAUDE.md -> .cursor/rules -> .cursorrules).
func DiscoverRuleFiles(workingDir string, opts MemoryPackOptions) []DiscoveredRuleFile {
	rawDir := strings.TrimSpace(workingDir)
	if rawDir == "" {
		return nil
	}
	absDir, err := filepath.Abs(rawDir)
	if err != nil {
		return nil
	}
	info, err := os.Stat(absDir)
	if err != nil {
		return nil
	}
	if !info.IsDir() {
		absDir = filepath.Dir(absDir)
	}
	absDir = filepath.Clean(absDir)

	cfg := protocol.NormalizeMemoryPackConfig(opts.Config)
	stopDir := resolveMemoryStopDir(absDir, opts.StopDir)

	var found []DiscoveredRuleFile
	seenRealPaths := map[string]bool{}

	cur := absDir
	for dist := 0; dist < cfg.MaxDepth; dist++ {
		for prio, candidate := range cfg.RuleCandidates {
			target := filepath.Join(cur, filepath.FromSlash(candidate))
			st, sErr := os.Stat(target)
			if sErr != nil {
				continue
			}
			if st.IsDir() {
				entries, rErr := os.ReadDir(target)
				if rErr != nil {
					continue
				}
				names := make([]string, 0, len(entries))
				for _, e := range entries {
					if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
						continue
					}
					if !isSupportedRuleSubfile(e.Name()) {
						continue
					}
					names = append(names, e.Name())
				}
				sort.Strings(names)
				for _, name := range names {
					full := filepath.Join(target, name)
					if rf, ok := loadRuleFile(full, dist, prio, name, seenRealPaths); ok {
						found = append(found, rf)
					}
				}
				continue
			}
			if rf, ok := loadRuleFile(target, dist, prio, "", seenRealPaths); ok {
				found = append(found, rf)
			}
		}

		if stopDir != "" && pathsEqualClean(cur, stopDir) {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	sort.SliceStable(found, func(i, j int) bool {
		if found[i].Distance != found[j].Distance {
			return found[i].Distance < found[j].Distance
		}
		if found[i].Priority != found[j].Priority {
			return found[i].Priority < found[j].Priority
		}
		if found[i].SubName != found[j].SubName {
			return found[i].SubName < found[j].SubName
		}
		return found[i].Path < found[j].Path
	})
	return found
}

func resolveMemoryStopDir(absWorkDir, explicitStop string) string {
	if s := strings.TrimSpace(explicitStop); s != "" {
		if abs, err := filepath.Abs(s); err == nil {
			return filepath.Clean(abs)
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	absHome, err := filepath.Abs(home)
	if err != nil {
		return ""
	}
	absHome = filepath.Clean(absHome)
	if isPathWithin(absHome, absWorkDir) {
		return absHome
	}
	return ""
}

func isPathWithin(parent, target string) bool {
	p := filepath.Clean(parent)
	t := filepath.Clean(target)
	if p == t {
		return true
	}
	rel, err := filepath.Rel(p, t)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func pathsEqualClean(a, b string) bool {
	ca := filepath.Clean(a)
	cb := filepath.Clean(b)
	if ca == cb {
		return true
	}
	if ra, err := filepath.EvalSymlinks(ca); err == nil {
		ca = ra
	}
	if rb, err := filepath.EvalSymlinks(cb); err == nil {
		cb = rb
	}
	return ca == cb
}

func isSupportedRuleSubfile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".md", ".mdc", ".txt", "":
		return true
	default:
		return false
	}
}

func loadRuleFile(fullPath string, dist, prio int, subName string, seenReal map[string]bool) (DiscoveredRuleFile, bool) {
	st, err := os.Stat(fullPath)
	if err != nil || st.IsDir() || !st.Mode().IsRegular() {
		return DiscoveredRuleFile{}, false
	}
	realPath := filepath.Clean(fullPath)
	if eval, err := filepath.EvalSymlinks(fullPath); err == nil && strings.TrimSpace(eval) != "" {
		realPath = filepath.Clean(eval)
	}
	if seenReal[realPath] {
		return DiscoveredRuleFile{}, false
	}

	f, err := os.Open(fullPath)
	if err != nil {
		return DiscoveredRuleFile{}, false
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxRuleFileReadBytes))
	if err != nil || len(raw) == 0 {
		return DiscoveredRuleFile{}, false
	}
	// Skip binary files
	if bytes.IndexByte(raw, 0) >= 0 {
		return DiscoveredRuleFile{}, false
	}
	content := strings.ReplaceAll(string(raw), "\r\n", "\n")
	norm := strings.TrimSpace(content)
	if norm == "" {
		return DiscoveredRuleFile{}, false
	}
	seenReal[realPath] = true
	sum := sha256.Sum256([]byte(norm))
	return DiscoveredRuleFile{
		Path:              filepath.Clean(fullPath),
		RealPath:          realPath,
		Content:           content,
		NormalizedContent: norm,
		ContentHash:       hex.EncodeToString(sum[:]),
		Distance:          dist,
		Priority:          prio,
		SubName:           subName,
	}, true
}

// AssembleMemoryPack discovers convention files for workingDir, deduplicates against userPrompt,
// applies priority truncation within MaxChars, and inserts the structured memory block BEFORE userPrompt.
func AssembleMemoryPack(userPrompt, workingDir string, opts MemoryPackOptions) (finalPrompt string, memoryBlock string, report protocol.MemoryPackReport) {
	cfg := protocol.NormalizeMemoryPackConfig(opts.Config)
	source := strings.TrimSpace(opts.Source)
	if source == "" {
		source = "daemon"
	}
	cleanWorkDir := strings.TrimSpace(workingDir)
	if cleanWorkDir != "" {
		if abs, err := filepath.Abs(cleanWorkDir); err == nil {
			cleanWorkDir = filepath.Clean(abs)
		}
	}

	report = protocol.MemoryPackReport{
		Enabled:    cfg.Enabled,
		Injected:   false,
		Source:     source,
		WorkingDir: cleanWorkDir,
		MaxChars:   cfg.MaxChars,
	}
	if !cfg.Enabled {
		return userPrompt, "", report
	}

	discovered := DiscoverRuleFiles(cleanWorkDir, opts)
	if len(discovered) == 0 {
		return userPrompt, "", report
	}

	normPrompt := strings.ReplaceAll(userPrompt, "\r\n", "\n")
	seenHashes := make(map[string]bool, len(discovered))
	candidates := make([]DiscoveredRuleFile, 0, len(discovered))

	for _, rf := range discovered {
		if seenHashes[rf.ContentHash] || isRuleAlreadyPresent(normPrompt, rf) {
			seenHashes[rf.ContentHash] = true
			report.Deduplicated = true
			report.SkippedFiles = append(report.SkippedFiles, rf.Path)
			report.Files = append(report.Files, protocol.MemoryPackFileMeta{
				Path:     rf.Path,
				Chars:    utf8.RuneCountInString(rf.NormalizedContent),
				Distance: rf.Distance,
				Priority: rf.Priority,
				Skipped:  "duplicate",
			})
			continue
		}
		seenHashes[rf.ContentHash] = true
		candidates = append(candidates, rf)
	}

	if len(candidates) == 0 {
		return userPrompt, "", report
	}

	header := fmt.Sprintf("%s\n[Visor 项目记忆包 · 请在执行任务前先遵循以下项目约定]\n工作目录: %s",
		protocol.MemoryPackBeginMarker, cleanWorkDir)
	footer := "\n" + protocol.MemoryPackEndMarker
	truncNotice := fmt.Sprintf("\n\n[提示: 记忆包已达上限 (%d 字符)，超出部分已按「近到远 + 文件名优先级」截断，请按需读取原文件]", cfg.MaxChars)
	itemTruncSuffix := "\n…[已截断：超出记忆包体积上限，完整规则请查阅原文件]"

	baseCost := utf8.RuneCountInString(header) + utf8.RuneCountInString(footer)
	noticeCost := utf8.RuneCountInString(truncNotice)
	itemSuffixCost := utf8.RuneCountInString(itemTruncSuffix)

	type renderedSection struct {
		path      string
		header    string
		body      string
		distance  int
		priority  int
		truncated bool
	}
	var sections []renderedSection
	usedRunes := baseCost
	budgetExhausted := false

	for idx, rf := range candidates {
		secHead := fmt.Sprintf("\n\n--- [规则来源: %s] ---\n", rf.Path)
		secHeadRunes := utf8.RuneCountInString(secHead)
		bodyRunes := utf8.RuneCountInString(rf.NormalizedContent)

		if budgetExhausted {
			report.Truncated = true
			report.SkippedFiles = append(report.SkippedFiles, rf.Path)
			report.Files = append(report.Files, protocol.MemoryPackFileMeta{
				Path:     rf.Path,
				Chars:    0,
				Distance: rf.Distance,
				Priority: rf.Priority,
				Skipped:  "budget_exceeded",
			})
			continue
		}

		// Reserve space for global truncation notice if more files remain or if this file itself doesn't fit.
		hasMore := idx+1 < len(candidates)
		fullFitLimit := cfg.MaxChars
		if usedRunes+secHeadRunes+bodyRunes <= fullFitLimit {
			// Also ensure that if this isn't the last file, we still leave room for notice if next file overflows.
			if !hasMore || usedRunes+secHeadRunes+bodyRunes+noticeCost <= cfg.MaxChars {
				sections = append(sections, renderedSection{
					path:      rf.Path,
					header:    secHead,
					body:      rf.NormalizedContent,
					distance:  rf.Distance,
					priority:  rf.Priority,
					truncated: false,
				})
				usedRunes += secHeadRunes + bodyRunes
				continue
			}
		}

		// Does not fit cleanly with remaining budget: try partial truncation while keeping total <= MaxChars (including notice).
		availForBody := cfg.MaxChars - usedRunes - noticeCost - secHeadRunes - itemSuffixCost
		if availForBody >= minTruncatedRunes {
			clipped := clipRunesOnLineBoundary(rf.NormalizedContent, availForBody) + itemTruncSuffix
			sections = append(sections, renderedSection{
				path:      rf.Path,
				header:    secHead,
				body:      clipped,
				distance:  rf.Distance,
				priority:  rf.Priority,
				truncated: true,
			})
			usedRunes += secHeadRunes + utf8.RuneCountInString(clipped)
			report.Truncated = true
			budgetExhausted = true
			continue
		}

		// Even minimum snippet won't fit: skip this and remaining lower-priority files.
		report.Truncated = true
		budgetExhausted = true
		report.SkippedFiles = append(report.SkippedFiles, rf.Path)
		report.Files = append(report.Files, protocol.MemoryPackFileMeta{
			Path:     rf.Path,
			Chars:    0,
			Distance: rf.Distance,
			Priority: rf.Priority,
			Skipped:  "budget_exceeded",
		})
	}

	if len(sections) == 0 {
		return userPrompt, "", report
	}

	var b strings.Builder
	b.WriteString(header)
	for _, s := range sections {
		b.WriteString(s.header)
		b.WriteString(s.body)
		report.MatchedFiles = append(report.MatchedFiles, s.path)
		report.Files = append(report.Files, protocol.MemoryPackFileMeta{
			Path:      s.path,
			Chars:     utf8.RuneCountInString(s.body),
			Distance:  s.distance,
			Priority:  s.priority,
			Truncated: s.truncated,
		})
	}
	if report.Truncated {
		b.WriteString(truncNotice)
	}
	b.WriteString(footer)

	memoryBlock = b.String()
	report.Injected = true
	report.TotalChars = utf8.RuneCountInString(memoryBlock)

	finalPrompt = spliceMemoryPackIntoPrompt(memoryBlock, userPrompt)
	return finalPrompt, memoryBlock, report
}

// ApplyPreInjectedMemoryPack splices a Mac-client pre-collected memory block into userPrompt
// while enforcing Enabled, MaxChars, and idempotency checks.
func ApplyPreInjectedMemoryPack(userPrompt, preBlock string, preMeta *protocol.MemoryPackReport, cfg protocol.MemoryPackConfig) (string, protocol.MemoryPackReport, bool) {
	normCfg := protocol.NormalizeMemoryPackConfig(cfg)
	trimmedBlock := strings.TrimSpace(strings.ReplaceAll(preBlock, "\r\n", "\n"))
	if !normCfg.Enabled || trimmedBlock == "" {
		return userPrompt, protocol.MemoryPackReport{
			Enabled:  normCfg.Enabled,
			Injected: false,
			Source:   "mac_client",
			MaxChars: normCfg.MaxChars,
		}, false
	}

	rep := protocol.MemoryPackReport{
		Enabled:  true,
		Injected: false,
		Source:   "mac_client",
		MaxChars: normCfg.MaxChars,
	}
	if preMeta != nil {
		rep = *preMeta
		rep.Enabled = true
		if rep.Source == "" {
			rep.Source = "mac_client"
		}
		if rep.MaxChars <= 0 {
			rep.MaxChars = normCfg.MaxChars
		}
	}

	normPrompt := strings.ReplaceAll(userPrompt, "\r\n", "\n")
	if strings.Contains(normPrompt, protocol.MemoryPackBeginMarker) || strings.Contains(normPrompt, trimmedBlock) {
		rep.Injected = false
		rep.Deduplicated = true
		return userPrompt, rep, true
	}

	// Ensure pre-injected block has explicit framing markers and obeys MaxChars
	if !strings.Contains(trimmedBlock, protocol.MemoryPackBeginMarker) {
		trimmedBlock = protocol.MemoryPackBeginMarker + "\n" + trimmedBlock + "\n" + protocol.MemoryPackEndMarker
	}
	if utf8.RuneCountInString(trimmedBlock) > normCfg.MaxChars {
		endMarker := "\n" + protocol.MemoryPackEndMarker
		truncHint := fmt.Sprintf("\n[提示: 记忆包超出上限 (%d 字符) 已截断]", normCfg.MaxChars)
		budget := normCfg.MaxChars - utf8.RuneCountInString(endMarker) - utf8.RuneCountInString(truncHint)
		if budget > 32 {
			body := strings.TrimSuffix(trimmedBlock, protocol.MemoryPackEndMarker)
			trimmedBlock = clipRunesOnLineBoundary(strings.TrimSpace(body), budget) + truncHint + endMarker
			rep.Truncated = true
		}
	}

	rep.Injected = true
	rep.TotalChars = utf8.RuneCountInString(trimmedBlock)
	rep.MaxChars = normCfg.MaxChars
	return spliceMemoryPackIntoPrompt(trimmedBlock, userPrompt), rep, true
}

func spliceMemoryPackIntoPrompt(memoryBlock, userPrompt string) string {
	trimmedUser := strings.TrimSpace(userPrompt)
	if trimmedUser == "" {
		return memoryBlock
	}
	// If prompt already contains an existing memory block, merge new rule sections before its end marker.
	if endIdx := strings.Index(userPrompt, protocol.MemoryPackEndMarker); endIdx >= 0 {
		inner := memoryBlock
		if bIdx := strings.Index(inner, "--- [规则来源:"); bIdx >= 0 {
			inner = inner[bIdx:]
			inner = strings.TrimSuffix(inner, protocol.MemoryPackEndMarker)
			inner = strings.TrimSpace(inner)
			if inner != "" {
				return strings.TrimRight(userPrompt[:endIdx], "\n") + "\n\n" + inner + "\n" + userPrompt[endIdx:]
			}
		}
		return userPrompt
	}
	return memoryBlock + "\n\n" + protocol.UserInstructionMarker + "\n" + trimmedUser
}

func isRuleAlreadyPresent(normPrompt string, rf DiscoveredRuleFile) bool {
	if normPrompt == "" || rf.NormalizedContent == "" {
		return false
	}
	if strings.Contains(normPrompt, rf.NormalizedContent) {
		return true
	}
	if strings.Contains(normPrompt, protocol.MemoryPackBeginMarker) {
		if strings.Contains(normPrompt, "[规则来源: "+rf.Path+"]") ||
			(rf.RealPath != "" && strings.Contains(normPrompt, "[规则来源: "+rf.RealPath+"]")) {
			return true
		}
	}
	return false
}

func clipRunesOnLineBoundary(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	cut := maxRunes
	// Prefer breaking cleanly at a newline within the trailing 25% window
	floor := int(float64(maxRunes) * 0.75)
	for i := maxRunes - 1; i >= floor; i-- {
		if rs[i] == '\n' {
			cut = i
			break
		}
	}
	return strings.TrimRight(string(rs[:cut]), " \t\n")
}

// shouldInjectMemoryPack decides whether an executor_type should receive markdown project rules.
// Shell commands run directly via `/bin/zsh -lc` and deterministic GUI action arrays must not have
// markdown prepended to their command string.
func shouldInjectMemoryPack(task protocol.TaskDispatchPayload) bool {
	execType := strings.ToLower(strings.TrimSpace(task.ExecutorType))
	tool := strings.ToLower(strings.TrimSpace(task.AgentTool))
	if execType == protocol.ExecutorShell || tool == protocol.ToolShell {
		return false
	}
	if execType == protocol.ExecutorComputerUse && len(task.ComputerUseActions) > 0 {
		return false
	}
	if execType == protocol.ExecutorComputerUse && strings.HasPrefix(strings.TrimSpace(task.Prompt), "[") {
		return false
	}
	return true
}

// emitMemoryPackObservability writes both a human-readable line and a structured JSON record
// to the run log and daemon diag ring buffer so task detail views can inspect injection results.
func emitMemoryPackObservability(task protocol.TaskDispatchPayload, rep protocol.MemoryPackReport, cb Callbacks) {
	diag.Record("memory_pack", "dispatch_inject", map[string]any{
		"task_id":       task.TaskID,
		"subtask_id":    task.SubTaskID,
		"run_id":        task.RunID,
		"enabled":       rep.Enabled,
		"injected":      rep.Injected,
		"source":        rep.Source,
		"working_dir":   rep.WorkingDir,
		"matched_files": rep.MatchedFiles,
		"skipped_files": rep.SkippedFiles,
		"total_chars":   rep.TotalChars,
		"max_chars":     rep.MaxChars,
		"truncated":     rep.Truncated,
		"deduplicated":  rep.Deduplicated,
	})

	if cb.OnLog == nil {
		return
	}
	switch {
	case !rep.Enabled:
		cb.OnLog("system", "[MemoryPack] 记忆包注入已关闭，按原指令执行。\n")
	case rep.Injected:
		shortNames := make([]string, 0, len(rep.MatchedFiles))
		for _, p := range rep.MatchedFiles {
			shortNames = append(shortNames, filepath.Base(p))
		}
		truncLabel := "未截断"
		if rep.Truncated {
			truncLabel = "已按优先级截断"
		}
		cb.OnLog("system", fmt.Sprintf("[MemoryPack] 已注入 %d 份项目约定（%s），共 %d/%d 字符（%s，来源=%s）。\n",
			len(rep.MatchedFiles), strings.Join(shortNames, ", "), rep.TotalChars, rep.MaxChars, truncLabel, rep.Source))
	case rep.Deduplicated:
		cb.OnLog("system", "[MemoryPack] 指令已包含相同项目约定内容，已幂等去重跳过。\n")
	default:
		cb.OnLog("system", "[MemoryPack] 当前项目路径未命中 AGENTS.md / CLAUDE.md / .cursor/rules。\n")
	}

	if raw, err := json.Marshal(rep); err == nil {
		cb.OnLog("system", protocol.MemoryPackLogJSONTag+string(raw)+"\n")
	}
}
