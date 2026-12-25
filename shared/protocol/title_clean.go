package protocol

import (
	"path"
	"regexp"
	"strings"
)

// CleanTitleResult holds the normalized display title and any project/path extracted
// from templated prompt prefixes (e.g. "在项目 /Users/.../Visor 中...").
type CleanTitleResult struct {
	CleanTitle       string
	ExtractedProject string
	ExtractedPath    string
}

var (
	// "在项目 /Users/.../Visor 中..." or "请在当前仓库 foo 里..."
	rePrefixProjectKeywordFirst = regexp.MustCompile(
		`^(?:请)?(?:先)?(?:帮我|帮忙)?(?:在|于|到)\s*(?:当前)?\s*(?:项目|仓库|代码库|工程|目录|工作区|repo|project)\s*[「『"'` + "`" + `]?([^\s，,。：:；;」』"'` + "`" + `]+)[」』"'` + "`" + `]?\s*(?:中|里|内|下|上)?[，,：:；;\s]*`,
	)
	// "请在当前 Visor 项目中..." or "在 Visor 仓库里..."
	rePrefixProjectNameFirst = regexp.MustCompile(
		`^(?:请)?(?:先)?(?:帮我|帮忙)?(?:在|于)\s*(?:当前)?\s*[「『"'` + "`" + `]?([^\s，,。：:；;」』"'` + "`" + `]+)[」』"'` + "`" + `]?\s*(?:项目|仓库|代码库|工程|目录|工作区)\s*(?:中|里|内|下|上)?[，,：:；;\s]*`,
	)
	// "请在当前项目中..." (no explicit project name)
	rePrefixCurrentProjectOnly = regexp.MustCompile(
		`^(?:请)?(?:先)?(?:帮我|帮忙)?(?:在|于)\s*当前\s*(?:项目|仓库|代码库|工程|目录|工作区)\s*(?:中|里|内|下|上)?[，,：:；;\s]*`,
	)
	// English: "In project /Users/.../Visor, ..." or "For repo foo: ..."
	rePrefixEnglishProject = regexp.MustCompile(
		`(?i)^(?:please\s+)?(?:in|for|on)\s+(?:the\s+)?(?:current\s+)?(?:project|repo|repository|directory|workspace)\s+["'` + "`" + `]?([^\s,:;"'` + "`" + `]+)["'` + "`" + `]?\s*[,:\-–]?\s*`,
	)
	// Leading bare absolute filesystem path: "/Users/demo/.../Visor: ..." or "~/code/app ..."
	rePrefixBareAbsPath = regexp.MustCompile(
		`^((?:/[A-Za-z0-9._\-\x{4e00}-\x{9fff}]+){2,}|~/[^\s，,。：:；;]+|[A-Za-z]:\\[^\s，,。：:；;]+)\s*(?:[中里内下]?[，,：:；;\-–\s]+)`,
	)
	// Inline absolute filesystem path (Unix /Users, /home, /var, /opt, /Volumes, /tmp, ~/..., Windows C:\...)
	reInlineAbsPath = regexp.MustCompile(
		`(?:(?:/(?:Users|home|var|opt|Volumes|tmp|etc|private|srv|workspace|root)(?:/[^\s，,。：:；;」』）)\"'` + "`" + `]+)+)|(?:~/(?:[^\s，,。：:；;」』）)\"'` + "`" + `]+))|(?:[A-Za-z]:\\(?:[^\s，,。：:；;」』）)\"'` + "`" + `]+)))`,
	)
	// Screenshot / attachment prompt wrappers
	reUserSentScreenshot = regexp.MustCompile(
		`^(?:用户刚发来|收到用户发来的|用户发来)(?:一张|一个|一份)?(?:截图|图片|照片)(?:附件)?[，,\s]*(?:文件名为\s*[^\s（(，,。]+)?`,
	)
	reInspectAttachmentPrefix = regexp.MustCompile(
		`^请(?:先)?(?:查看|读取|阅读|看下|看一下)(?:随本次任务附带的|本次附带的|附带的)?(?:截图附件|图片附件|截图|附件)\s*[^\s，,。：:]*[，,：:\s]*`,
	)
	reParenDesc = regexp.MustCompile(`[（(]([^）)]{2,32})[）)]`)

	// Boilerplate lead-ins before colon when followed by concrete task description
	reFeatureLeadIn = regexp.MustCompile(
		`^(?:完成|实现|开发|新增|添加|做)?一[项个条份次](?:功能扩展|功能需求|新功能|功能优化|功能开发|需求|改动|任务|升级|改造)[：:]\s*`,
	)
	reBugfixLeadIn = regexp.MustCompile(
		`^(?:排查并修复|排查并解决|定位并修复|排查|修复|解决)(?:一个|一项|一条)?[^：:。\n]{0,18}(?:bug|Bug|BUG|问题|异常|故障|缺陷)[：:]\s*`,
	)
	reIssueReportLeadIn = regexp.MustCompile(
		`^处理用户(?:刚刚)?提交的一[条个]「?问题上报」?[：:]\s*`,
	)
	reUnderstandLeadIn = regexp.MustCompile(
		`^理解用户(?:指出|反馈|描述|提到)的[^：:。\n]{1,16}[：:]\s*`,
	)

	// Secondary conjunction clauses & parenthetical notes for trimming overly long titles
	reSecondaryClause = regexp.MustCompile(`[，,]\s*(?:并优先|并且|并|同时|而且|以及|要求|需要|然后|不要|注意|另外)`)
	reAnyParen        = regexp.MustCompile(`[（(][^）)]{1,40}[）)]`)
)

// looksLikeFilesystemPath reports whether s looks like an absolute or home-relative directory/file path.
func looksLikeFilesystemPath(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "~/") || strings.HasPrefix(s, "/") && strings.Count(s, "/") >= 2 {
		return true
	}
	if len(s) >= 3 && ((s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')) && s[1] == ':' && (s[2] == '\\' || s[2] == '/') {
		return true
	}
	return false
}

// ProjectNameFromPath extracts the final directory segment (e.g. "Visor") from a path.
func ProjectNameFromPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	normalized := strings.ReplaceAll(p, "\\", "/")
	normalized = strings.TrimRight(normalized, "/")
	if normalized == "" || normalized == "~" {
		return ""
	}
	base := path.Base(normalized)
	if base == "." || base == "/" {
		return ""
	}
	return base
}

func needsTitleCleaning(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	if rePrefixProjectKeywordFirst.MatchString(s) ||
		rePrefixProjectNameFirst.MatchString(s) ||
		rePrefixCurrentProjectOnly.MatchString(s) ||
		rePrefixEnglishProject.MatchString(s) ||
		rePrefixBareAbsPath.MatchString(s) ||
		reUserSentScreenshot.MatchString(s) ||
		reInspectAttachmentPrefix.MatchString(s) ||
		reInlineAbsPath.MatchString(s) {
		return true
	}
	return false
}

func stripProjectPrefixes(s string) (remainder, projName, projPath string) {
	cur := strings.TrimSpace(s)
	for pass := 0; pass < 2; pass++ {
		matched := false
		if m := rePrefixProjectKeywordFirst.FindStringSubmatchIndex(cur); m != nil {
			token := strings.TrimSpace(cur[m[2]:m[3]])
			if looksLikeFilesystemPath(token) {
				if projPath == "" {
					projPath = token
				}
				if projName == "" {
					projName = ProjectNameFromPath(token)
				}
			} else if token != "" && projName == "" {
				projName = token
			}
			cur = strings.TrimSpace(cur[m[1]:])
			matched = true
		} else if m := rePrefixCurrentProjectOnly.FindStringIndex(cur); m != nil {
			cur = strings.TrimSpace(cur[m[1]:])
			matched = true
		} else if m := rePrefixProjectNameFirst.FindStringSubmatchIndex(cur); m != nil {
			token := strings.TrimSpace(cur[m[2]:m[3]])
			if looksLikeFilesystemPath(token) {
				if projPath == "" {
					projPath = token
				}
				if projName == "" {
					projName = ProjectNameFromPath(token)
				}
			} else if token != "" && token != "当前" && projName == "" {
				projName = token
			}
			cur = strings.TrimSpace(cur[m[1]:])
			matched = true
		} else if m := rePrefixEnglishProject.FindStringSubmatchIndex(cur); m != nil {
			token := strings.TrimSpace(cur[m[2]:m[3]])
			if looksLikeFilesystemPath(token) {
				if projPath == "" {
					projPath = token
				}
				if projName == "" {
					projName = ProjectNameFromPath(token)
				}
			} else if token != "" && projName == "" {
				projName = token
			}
			cur = strings.TrimSpace(cur[m[1]:])
			matched = true
		} else if m := rePrefixBareAbsPath.FindStringSubmatchIndex(cur); m != nil {
			token := strings.TrimSpace(cur[m[2]:m[3]])
			if projPath == "" {
				projPath = token
			}
			if projName == "" {
				projName = ProjectNameFromPath(token)
			}
			cur = strings.TrimSpace(cur[m[1]:])
			matched = true
		}
		if !matched {
			break
		}
	}
	return cur, projName, projPath
}

func scrubInlinePaths(s string) (cleaned, firstPath, firstProj string) {
	cleaned = reInlineAbsPath.ReplaceAllStringFunc(s, func(match string) string {
		if firstPath == "" {
			firstPath = match
		}
		base := ProjectNameFromPath(match)
		if base != "" && firstProj == "" {
			firstProj = base
		}
		if base != "" {
			return base
		}
		return ""
	})
	return cleaned, firstPath, firstProj
}

func compactSpaces(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	var parts []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
}

func firstLineText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return strings.Join(strings.Fields(t), " ")
		}
	}
	return ""
}

func trimEdgePunct(s string) string {
	return strings.TrimSpace(strings.Trim(s, " \t\r\n。，,；;：:、-–—"))
}

func truncateRunesEllipsis(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return s
	}
	rs := []rune(strings.TrimSpace(s))
	if len(rs) <= maxRunes {
		return string(rs)
	}
	// Prefer breaking cleanly at a nearby punctuation or space within last 6 runes
	cut := maxRunes
	for i := maxRunes; i >= maxRunes-6 && i > maxRunes/2; i-- {
		switch rs[i-1] {
		case ' ', '，', ',', '、', '；', ';', '：', ':', '-', '·':
			cut = i - 1
		}
		if cut != maxRunes {
			break
		}
	}
	return trimEdgePunct(string(rs[:cut])) + "…"
}

// CleanTaskTitle produces a concise, semantic display title by stripping templated
// project/path prefixes, boilerplate lead-ins, and raw local filesystem paths.
// If rawTitle is already a clean semantic title (e.g., an IDE-generated title),
// it is preserved with only light whitespace normalization.
func CleanTaskTitle(rawTitle, fallbackText, projectName, projectPath string) CleanTitleResult {
	res := CleanTitleResult{
		ExtractedProject: strings.TrimSpace(projectName),
		ExtractedPath:    strings.TrimSpace(projectPath),
	}
	if res.ExtractedProject == "" && res.ExtractedPath != "" {
		res.ExtractedProject = ProjectNameFromPath(res.ExtractedPath)
	}

	rt := compactSpaces(rawTitle)
	fb := firstLineText(fallbackText)
	if fb == "" {
		fb = compactSpaces(fallbackText)
	}

	// 1. Preserve genuine semantic titles (e.g. Antigravity's auto-generated title) as-is.
	if rt != "" && !needsTitleCleaning(rt) {
		res.CleanTitle = truncateRunesEllipsis(trimEdgePunct(rt), 44)
		return res
	}

	// 2. Choose richest raw source (prefer full fallbackText if rawTitle was blank or truncated with "…").
	src := rt
	if src == "" {
		src = fb
	} else if fb != "" && (strings.HasSuffix(src, "…") || strings.HasSuffix(src, "...")) {
		srcPrefix := strings.TrimRight(src, "….")
		if len([]rune(srcPrefix)) >= 6 && strings.HasPrefix(fb, srcPrefix) {
			src = fb
		}
	}
	if src == "" {
		if res.ExtractedProject != "" {
			res.CleanTitle = res.ExtractedProject + " 任务"
		} else {
			res.CleanTitle = "未命名会话"
		}
		return res
	}

	// 3. Strip leading project/workspace prefixes and extract project metadata.
	cur, pName, pPath := stripProjectPrefixes(src)
	if res.ExtractedPath == "" && pPath != "" {
		res.ExtractedPath = pPath
	}
	if res.ExtractedProject == "" && pName != "" {
		res.ExtractedProject = pName
	}

	// 4. Handle screenshot/attachment boilerplate prompts.
	if m := reUserSentScreenshot.FindStringIndex(cur); m != nil {
		after := strings.TrimSpace(cur[m[1]:])
		if pm := reParenDesc.FindStringSubmatch(after); pm != nil {
			desc := trimEdgePunct(pm[1])
			if len([]rune(desc)) >= 2 {
				res.CleanTitle = truncateRunesEllipsis("截图分析："+desc, 36)
				return res
			}
		}
		cur = trimEdgePunct(after)
		if cur == "" {
			res.CleanTitle = "截图附件分析"
			return res
		}
	} else if m := reInspectAttachmentPrefix.FindStringIndex(cur); m != nil {
		after := strings.TrimSpace(cur[m[1]:])
		if len([]rune(after)) >= 4 {
			cur = after
		}
	}

	// 5. Strip boilerplate task-type lead-ins before colon when substantive content follows.
	if m := reFeatureLeadIn.FindStringIndex(cur); m != nil {
		if after := strings.TrimSpace(cur[m[1]:]); len([]rune(after)) >= 6 {
			cur = after
		}
	} else if m := reBugfixLeadIn.FindStringIndex(cur); m != nil {
		if after := strings.TrimSpace(cur[m[1]:]); len([]rune(after)) >= 6 {
			if strings.HasPrefix(after, "修复") || strings.HasPrefix(after, "排查") || strings.HasPrefix(after, "解决") {
				cur = after
			} else {
				cur = "修复：" + after
			}
		}
	} else if m := reIssueReportLeadIn.FindStringIndex(cur); m != nil {
		if after := strings.TrimSpace(cur[m[1]:]); len([]rune(after)) >= 4 {
			cur = "问题上报：" + after
		}
	} else if m := reUnderstandLeadIn.FindStringIndex(cur); m != nil {
		if after := strings.TrimSpace(cur[m[1]:]); len([]rune(after)) >= 6 {
			cur = after
		}
	}

	// 6. Take the first meaningful sentence.
	if idx := strings.IndexAny(cur, "。！？!?\n"); idx > 0 {
		first := trimEdgePunct(cur[:idx])
		if len([]rune(first)) >= 6 {
			cur = first
		}
	}

	// 7. Scrub any remaining long local paths (replace with short project/file basename).
	scrubbed, inlinePath, inlineProj := scrubInlinePaths(cur)
	cur = strings.Join(strings.Fields(scrubbed), " ")
	if res.ExtractedPath == "" && inlinePath != "" {
		res.ExtractedPath = inlinePath
	}
	if res.ExtractedProject == "" && inlineProj != "" {
		res.ExtractedProject = inlineProj
	}

	// 8. Trim verbose secondary clauses and parenthetical explanations when title is long.
	if len([]rune(cur)) > 26 {
		if loc := reSecondaryClause.FindStringIndex(cur); loc != nil {
			mainClause := trimEdgePunct(cur[:loc[0]])
			if len([]rune(mainClause)) >= 10 {
				cur = mainClause
			}
		}
	}
	if len([]rune(cur)) > 24 {
		noParen := strings.Join(strings.Fields(reAnyParen.ReplaceAllString(cur, "")), " ")
		noParen = trimEdgePunct(noParen)
		if len([]rune(noParen)) >= 10 {
			cur = noParen
		}
	}

	cur = trimEdgePunct(cur)
	if cur == "" {
		if res.ExtractedProject != "" {
			res.CleanTitle = res.ExtractedProject + " 任务"
		} else {
			res.CleanTitle = "未命名会话"
		}
		return res
	}

	res.CleanTitle = truncateRunesEllipsis(cur, 36)
	return res
}

func normalizeForDedup(s string) string {
	s = strings.TrimSpace(s)
	for _, p := range []string{"修复：", "修复:", "问题上报：", "问题上报:", "截图分析：", "截图分析:"} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.TrimRight(s, "….")
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case ' ', '\t', '\n', '\r', '，', ',', '。', '：', ':', '；', ';', '、', '「', '」', '『', '』', '"', '\'', '（', '）', '(', ')', '-', '–', '—':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// CleanTaskSummary removes templated project/path prefixes and raw local paths from
// a task/session summary, deduplicates against cleanTitle, and truncates safely.
func CleanTaskSummary(rawSummary, cleanTitle, projectName, projectPath string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 120
	}
	cur := compactSpaces(rawSummary)
	if cur == "" {
		return ""
	}

	// Strip leading project/path prefix and boilerplate lead-ins
	cur, _, _ = stripProjectPrefixes(cur)
	if m := reInspectAttachmentPrefix.FindStringIndex(cur); m != nil {
		if after := strings.TrimSpace(cur[m[1]:]); len([]rune(after)) >= 4 {
			cur = after
		}
	}
	if m := reFeatureLeadIn.FindStringIndex(cur); m != nil {
		if after := strings.TrimSpace(cur[m[1]:]); len([]rune(after)) >= 6 {
			cur = after
		}
	} else if m := reBugfixLeadIn.FindStringIndex(cur); m != nil {
		if after := strings.TrimSpace(cur[m[1]:]); len([]rune(after)) >= 6 {
			cur = after
		}
	}
	// Scrub remaining absolute paths
	cur, _, _ = scrubInlinePaths(cur)
	cur = strings.Join(strings.Fields(cur), " ")
	cur = trimEdgePunct(cur)
	if cur == "" {
		return ""
	}

	// Deduplicate against cleanTitle (also comparing parenthetical-stripped forms)
	normSum := normalizeForDedup(cur)
	normSumNoParen := normalizeForDedup(reAnyParen.ReplaceAllString(cur, ""))
	normTitle := normalizeForDedup(cleanTitle)
	if normTitle != "" && (normSum == normTitle || normSumNoParen == normTitle || strings.HasPrefix(normTitle, normSum) || strings.HasPrefix(normTitle, normSumNoParen)) {
		return ""
	}

	// If summary starts with the exact cleanTitle text (or lead-in + cleanTitle), surface only the remaining detail
	bareTitle := strings.TrimRight(strings.TrimPrefix(strings.TrimPrefix(cleanTitle, "修复："), "问题上报："), "….")
	if bareTitle != "" && len([]rune(bareTitle)) >= 8 {
		if idx := strings.Index(cur, bareTitle); idx >= 0 && idx <= 24 {
			tail := trimEdgePunct(cur[idx+len(bareTitle):])
			if len([]rune(tail)) >= 8 {
				cur = tail
			} else if len([]rune(cur)) <= len([]rune(bareTitle))+24 {
				return ""
			}
		}
	}

	return truncateRunesEllipsis(cur, maxRunes)
}
