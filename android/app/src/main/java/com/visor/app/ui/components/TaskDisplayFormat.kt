package com.visor.app.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.AgyConvDetailDto
import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.theme.VisorColors

@Immutable
data class TaskDisplayInfo(
    val title: String,
    val summary: String,
    val projectName: String,
    val projectPath: String
)

/**
 * Canonical client-side display formatter for tasks & local IDE sessions.
 * Prefers backend-normalized `clean_title` and provides an identical fallback sanitizer
 * so legacy server/daemon payloads never leak raw local filesystem paths or template prefixes
 * into list titles or summaries.
 */
object TaskDisplayFormat {
    private val rePrefixProjectKeywordFirst = Regex(
        """^(?:请)?(?:先)?(?:帮我|帮忙)?(?:在|于|到)\s*(?:当前)?\s*(?:项目|仓库|代码库|工程|目录|工作区|repo|project)\s*[「『"'`]?([^\s，,。：:；;」』"'`]+)[」』"'`]?\s*(?:中|里|内|下|上)?[，,：:；;\s]*"""
    )
    private val rePrefixProjectNameFirst = Regex(
        """^(?:请)?(?:先)?(?:帮我|帮忙)?(?:在|于)\s*(?:当前)?\s*[「『"'`]?([^\s，,。：:；;」』"'`]+)[」』"'`]?\s*(?:项目|仓库|代码库|工程|目录|工作区)\s*(?:中|里|内|下|上)?[，,：:；;\s]*"""
    )
    private val rePrefixCurrentProjectOnly = Regex(
        """^(?:请)?(?:先)?(?:帮我|帮忙)?(?:在|于)\s*当前\s*(?:项目|仓库|代码库|工程|目录|工作区)\s*(?:中|里|内|下|上)?[，,：:；;\s]*"""
    )
    private val rePrefixEnglishProject = Regex(
        """^(?:please\s+)?(?:in|for|on)\s+(?:the\s+)?(?:current\s+)?(?:project|repo|repository|directory|workspace)\s+["'`]?([^\s,:;"'`]+)["'`]?\s*[,:\-–]?\s*""",
        RegexOption.IGNORE_CASE
    )
    private val rePrefixBareAbsPath = Regex(
        """^((?:/[A-Za-z0-9._\-\u4e00-\u9fff]+){2,}|~/[^\s，,。：:；;]+|[A-Za-z]:\\[^\s，,。：:；;]+)\s*(?:[中里内下]?[，,：:；;\-–\s]+)"""
    )
    private val reInlineAbsPath = Regex(
        """(?:(?:/(?:Users|home|var|opt|Volumes|tmp|etc|private|srv|workspace|root)(?:/[^\s，,。：:；;」』）)"'`]+)+)|(?:~/[^\s，,。：:；;」』）)"'`]+)|(?:[A-Za-z]:\\[^\s，,。：:；;」』）)"'`]+))"""
    )
    private val reUserSentScreenshot = Regex(
        """^(?:用户刚发来|收到用户发来的|用户发来)(?:一张|一个|一份)?(?:截图|图片|照片)(?:附件)?[，,\s]*(?:文件名为\s*[^\s（(，,。]+)?"""
    )
    private val reInspectAttachmentPrefix = Regex(
        """^请(?:先)?(?:查看|读取|阅读|看下|看一下)(?:随本次任务附带的|本次附带的|附带的)?(?:截图附件|图片附件|截图|附件)\s*[^\s，,。：:]*[，,：:\s]*"""
    )
    private val reParenDesc = Regex("""[（(]([^）)]{2,32})[）)]""")
    private val reFeatureLeadIn = Regex(
        """^(?:完成|实现|开发|新增|添加|做)?一[项个条份次](?:功能扩展|功能需求|新功能|功能优化|功能开发|需求|改动|任务|升级|改造)[：:]\s*"""
    )
    private val reBugfixLeadIn = Regex(
        """^(?:排查并修复|排查并解决|定位并修复|排查|修复|解决)(?:一个|一项|一条)?[^：:。\n]{0,18}(?:bug|Bug|BUG|问题|异常|故障|缺陷)[：:]\s*"""
    )
    private val reIssueReportLeadIn = Regex(
        """^处理用户(?:刚刚)?提交的一[条个]「?问题上报」?[：:]\s*"""
    )
    private val reUnderstandLeadIn = Regex(
        """^理解用户(?:指出|反馈|描述|提到)的[^：:。\n]{1,16}[：:]\s*"""
    )
    private val reSecondaryClause = Regex(
        """[，,]\s*(?:并优先|并且|并|同时|而且|以及|要求|需要|然后|不要|注意|另外)"""
    )
    private val reAnyParen = Regex("""[（(][^）)]{1,40}[）)]""")
    private val reSpaces = Regex("""\s+""")
    private val edgePunctChars = charArrayOf(' ', '\t', '\r', '\n', '。', '，', ',', '；', ';', '：', ':', '、', '-', '–', '—')

    fun formatLocalAgentTask(task: LocalAgentTaskDto): TaskDisplayInfo {
        val preferred = task.cleanTitle.ifBlank { task.title }
        val fallback = task.rawTitle.ifBlank { task.summary }
        val cleaned = cleanTitle(preferred, fallback, task.project, task.projectPath, defaultFallback = "未命名会话")
        val cleanedSummary = cleanSummary(task.summary, cleaned.title, cleaned.projectName, cleaned.projectPath, maxChars = 120)
        return cleaned.copy(summary = cleanedSummary)
    }

    fun formatAgyDetail(detail: AgyConvDetailDto): TaskDisplayInfo {
        val preferred = detail.cleanTitle.ifBlank { detail.title }
        val cleaned = cleanTitle(preferred, detail.rawTitle, detail.project, detail.projectPath, defaultFallback = "未命名会话")
        return cleaned
    }

    fun formatTask(task: TaskDto): TaskDisplayInfo {
        val primarySub = task.subtasks.firstOrNull()
        val rawPath = task.projectPath.ifBlank { primarySub?.workingDir.orEmpty() }
        val rawProj = task.projectName.ifBlank { projectNameFromPath(rawPath) }
        val preferred = task.cleanTitle.ifBlank { task.title }
        val cleaned = cleanTitle(preferred, task.description, rawProj, rawPath, defaultFallback = "未命名任务")
        val rawSummary = primarySub?.summary.orEmpty()
        val cleanedSummary = cleanSummary(rawSummary, cleaned.title, cleaned.projectName, cleaned.projectPath, maxChars = 140)
        return cleaned.copy(summary = cleanedSummary)
    }

    fun projectNameFromPath(path: String): String {
        val normalized = path.trim().replace('\\', '/').trimEnd('/')
        if (normalized.isEmpty() || normalized == "~") return ""
        val base = normalized.substringAfterLast('/')
        return if (base == "." || base.isEmpty()) "" else base
    }

    private fun looksLikeFilesystemPath(s: String): Boolean {
        val t = s.trim()
        if (t.isEmpty()) return false
        if (t.startsWith("~/")) return true
        if (t.startsWith("/") && t.count { it == '/' } >= 2) return true
        if (t.length >= 3 && t[0].isLetter() && t[1] == ':' && (t[2] == '\\' || t[2] == '/')) return true
        return false
    }

    private fun needsCleaning(s: String): Boolean {
        val t = s.trim()
        if (t.isEmpty()) return true
        return rePrefixProjectKeywordFirst.containsMatchIn(t) ||
            rePrefixProjectNameFirst.containsMatchIn(t) ||
            rePrefixCurrentProjectOnly.containsMatchIn(t) ||
            rePrefixEnglishProject.containsMatchIn(t) ||
            rePrefixBareAbsPath.containsMatchIn(t) ||
            reUserSentScreenshot.containsMatchIn(t) ||
            reInspectAttachmentPrefix.containsMatchIn(t) ||
            reInlineAbsPath.containsMatchIn(t)
    }

    private fun compactSpaces(s: String): String =
        s.replace("\r\n", "\n")
            .lineSequence()
            .map { it.trim() }
            .filter { it.isNotEmpty() }
            .joinToString(" ")
            .replace(reSpaces, " ")
            .trim()

    private fun firstLineText(s: String): String =
        s.replace("\r\n", "\n")
            .lineSequence()
            .map { it.trim() }
            .firstOrNull { it.isNotEmpty() }
            ?.replace(reSpaces, " ")
            ?.trim()
            .orEmpty()

    private fun trimEdgePunct(s: String): String = s.trim(*edgePunctChars).trim()

    private fun truncateEllipsis(s: String, maxChars: Int): String {
        val t = s.trim()
        if (maxChars <= 0 || t.length <= maxChars) return t
        var cut = maxChars
        for (i in maxChars downTo maxOf(maxChars - 6, maxChars / 2 + 1)) {
            if (t[i - 1] in charArrayOf(' ', '，', ',', '、', '；', ';', '：', ':', '-', '·')) {
                cut = i - 1
                break
            }
        }
        return trimEdgePunct(t.substring(0, cut)) + "…"
    }

    private fun stripProjectPrefixes(input: String): Triple<String, String, String> {
        var cur = input.trim()
        var projName = ""
        var projPath = ""
        repeat(2) {
            var matched = false
            rePrefixProjectKeywordFirst.find(cur)?.let { m ->
                val tok = m.groupValues[1].trim()
                if (looksLikeFilesystemPath(tok)) {
                    if (projPath.isEmpty()) projPath = tok
                    if (projName.isEmpty()) projName = projectNameFromPath(tok)
                } else if (tok.isNotEmpty() && projName.isEmpty()) {
                    projName = tok
                }
                cur = cur.substring(m.range.last + 1).trim()
                matched = true
            } ?: rePrefixCurrentProjectOnly.find(cur)?.let { m ->
                cur = cur.substring(m.range.last + 1).trim()
                matched = true
            } ?: rePrefixProjectNameFirst.find(cur)?.let { m ->
                val tok = m.groupValues[1].trim()
                if (looksLikeFilesystemPath(tok)) {
                    if (projPath.isEmpty()) projPath = tok
                    if (projName.isEmpty()) projName = projectNameFromPath(tok)
                } else if (tok.isNotEmpty() && tok != "当前" && projName.isEmpty()) {
                    projName = tok
                }
                cur = cur.substring(m.range.last + 1).trim()
                matched = true
            } ?: rePrefixEnglishProject.find(cur)?.let { m ->
                val tok = m.groupValues[1].trim()
                if (looksLikeFilesystemPath(tok)) {
                    if (projPath.isEmpty()) projPath = tok
                    if (projName.isEmpty()) projName = projectNameFromPath(tok)
                } else if (tok.isNotEmpty() && projName.isEmpty()) {
                    projName = tok
                }
                cur = cur.substring(m.range.last + 1).trim()
                matched = true
            } ?: rePrefixBareAbsPath.find(cur)?.let { m ->
                val tok = m.groupValues[1].trim()
                if (projPath.isEmpty()) projPath = tok
                if (projName.isEmpty()) projName = projectNameFromPath(tok)
                cur = cur.substring(m.range.last + 1).trim()
                matched = true
            }
            if (!matched) return@repeat
        }
        return Triple(cur, projName, projPath)
    }

    private fun scrubInlinePaths(input: String): Triple<String, String, String> {
        var firstPath = ""
        var firstProj = ""
        val cleaned = reInlineAbsPath.replace(input) { m ->
            val raw = m.value
            if (firstPath.isEmpty()) firstPath = raw
            val base = projectNameFromPath(raw)
            if (base.isNotEmpty() && firstProj.isEmpty()) firstProj = base
            base
        }
        return Triple(cleaned.replace(reSpaces, " ").trim(), firstPath, firstProj)
    }

    fun cleanTitle(
        rawTitle: String,
        fallbackText: String = "",
        projectName: String = "",
        projectPath: String = "",
        defaultFallback: String = "未命名会话"
    ): TaskDisplayInfo {
        var outPath = projectPath.trim()
        var outProj = projectName.trim().ifBlank { projectNameFromPath(outPath) }

        val rt = compactSpaces(rawTitle)
        val fb = firstLineText(fallbackText).ifBlank { compactSpaces(fallbackText) }

        if (rt.isNotEmpty() && !needsCleaning(rt)) {
            return TaskDisplayInfo(
                title = truncateEllipsis(trimEdgePunct(rt), 44),
                summary = "",
                projectName = outProj,
                projectPath = outPath
            )
        }

        var src = rt
        if (src.isEmpty()) {
            src = fb
        } else if (fb.isNotEmpty() && (src.endsWith("…") || src.endsWith("..."))) {
            val prefix = src.trimEnd('…', '.')
            if (prefix.length >= 6 && fb.startsWith(prefix)) {
                src = fb
            }
        }
        if (src.isEmpty()) {
            val fallbackTitle = if (outProj.isNotEmpty()) "$outProj 任务" else defaultFallback
            return TaskDisplayInfo(fallbackTitle, "", outProj, outPath)
        }

        val (afterPrefix, pName, pPath) = stripProjectPrefixes(src)
        if (outPath.isEmpty() && pPath.isNotEmpty()) outPath = pPath
        if (outProj.isEmpty() && pName.isNotEmpty()) outProj = pName
        var cur = afterPrefix

        reUserSentScreenshot.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            reParenDesc.find(after)?.let { pm ->
                val desc = trimEdgePunct(pm.groupValues[1])
                if (desc.length >= 2) {
                    return TaskDisplayInfo(
                        title = truncateEllipsis("截图分析：$desc", 36),
                        summary = "",
                        projectName = outProj,
                        projectPath = outPath
                    )
                }
            }
            cur = trimEdgePunct(after)
            if (cur.isEmpty()) {
                return TaskDisplayInfo("截图附件分析", "", outProj, outPath)
            }
        } ?: reInspectAttachmentPrefix.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 4) cur = after
        }

        reFeatureLeadIn.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 6) cur = after
        } ?: reBugfixLeadIn.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 6) {
                cur = if (after.startsWith("修复") || after.startsWith("排查") || after.startsWith("解决")) after else "修复：$after"
            }
        } ?: reIssueReportLeadIn.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 4) cur = "问题上报：$after"
        } ?: reUnderstandLeadIn.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 6) cur = after
        }

        val sentenceEnd = cur.indexOfAny(charArrayOf('。', '！', '!', '？', '?', '\n'))
        if (sentenceEnd > 0) {
            val first = trimEdgePunct(cur.substring(0, sentenceEnd))
            if (first.length >= 6) cur = first
        }

        val (scrubbed, inlinePath, inlineProj) = scrubInlinePaths(cur)
        cur = scrubbed
        if (outPath.isEmpty() && inlinePath.isNotEmpty()) outPath = inlinePath
        if (outProj.isEmpty() && inlineProj.isNotEmpty()) outProj = inlineProj

        if (cur.length > 26) {
            reSecondaryClause.find(cur)?.let { loc ->
                val main = trimEdgePunct(cur.substring(0, loc.range.first))
                if (main.length >= 10) cur = main
            }
        }
        if (cur.length > 24) {
            val noParen = trimEdgePunct(reAnyParen.replace(cur, "").replace(reSpaces, " ").trim())
            if (noParen.length >= 10) cur = noParen
        }

        cur = trimEdgePunct(cur)
        if (cur.isEmpty()) {
            val fallbackTitle = if (outProj.isNotEmpty()) "$outProj 任务" else defaultFallback
            return TaskDisplayInfo(fallbackTitle, "", outProj, outPath)
        }

        return TaskDisplayInfo(
            title = truncateEllipsis(cur, 36),
            summary = "",
            projectName = outProj,
            projectPath = outPath
        )
    }

    private fun normalizeForDedup(s: String): String {
        var t = s.trim()
        for (p in listOf("修复：", "修复:", "问题上报：", "问题上报:", "截图分析：", "截图分析:")) {
            if (t.startsWith(p)) t = t.removePrefix(p)
        }
        t = t.trimEnd('…', '.')
        val sb = StringBuilder(t.length)
        for (ch in t.lowercase()) {
            if (ch !in " \t\n\r，,。：:；;、「」『』\"'（）()-–—") {
                sb.append(ch)
            }
        }
        return sb.toString()
    }

    fun cleanSummary(
        rawSummary: String,
        cleanTitle: String,
        projectName: String = "",
        projectPath: String = "",
        maxChars: Int = 120
    ): String {
        var cur = compactSpaces(rawSummary)
        if (cur.isEmpty()) return ""
        cur = stripProjectPrefixes(cur).first
        reInspectAttachmentPrefix.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 4) cur = after
        }
        reFeatureLeadIn.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 6) cur = after
        } ?: reBugfixLeadIn.find(cur)?.let { m ->
            val after = cur.substring(m.range.last + 1).trim()
            if (after.length >= 6) cur = after
        }
        cur = scrubInlinePaths(cur).first
        cur = trimEdgePunct(cur)
        if (cur.isEmpty()) return ""

        val normSum = normalizeForDedup(cur)
        val normSumNoParen = normalizeForDedup(reAnyParen.replace(cur, ""))
        val normTitle = normalizeForDedup(cleanTitle)
        if (normTitle.isNotEmpty() && (normSum == normTitle || normSumNoParen == normTitle || normTitle.startsWith(normSum) || normTitle.startsWith(normSumNoParen))) {
            return ""
        }

        val bareTitle = cleanTitle
            .removePrefix("修复：")
            .removePrefix("问题上报：")
            .trimEnd('…', '.')
        if (bareTitle.length >= 8) {
            val idx = cur.indexOf(bareTitle)
            if (idx in 0..24) {
                val tail = trimEdgePunct(cur.substring(idx + bareTitle.length))
                if (tail.length >= 8) {
                    cur = tail
                } else if (cur.length <= bareTitle.length + 24) {
                    return ""
                }
            }
        }
        return truncateEllipsis(cur, maxChars)
    }
}

/**
 * Compact project badge that displays ONLY the short project name (e.g. "Visor"),
 * never inline absolute paths. Tapping opens a quiet dialog showing the full path
 * with one-tap copy when [projectPath] is available.
 */
@Composable
fun ProjectTagBadge(
    projectName: String,
    projectPath: String = "",
    modifier: Modifier = Modifier
) {
    val label = projectName.trim().ifBlank { TaskDisplayFormat.projectNameFromPath(projectPath) }
    if (label.isBlank()) return

    var showFullPathDialog by remember { mutableStateOf(false) }
    val clipboard = LocalClipboardManager.current
    val hasPath = projectPath.isNotBlank()

    Row(
        modifier = modifier
            .clip(RoundedCornerShape(6.dp))
            .background(VisorColors.SurfaceMuted)
            .border(0.5.dp, VisorColors.CardBorder, RoundedCornerShape(6.dp))
            .then(if (hasPath) Modifier.clickable { showFullPathDialog = true } else Modifier)
            .padding(horizontal = 6.dp, vertical = 2.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp)
    ) {
        Icon(
            imageVector = Icons.Default.Folder,
            contentDescription = null,
            tint = VisorColors.TextMuted,
            modifier = Modifier.size(10.dp)
        )
        Text(
            text = label,
            fontSize = 10.5.sp,
            lineHeight = 13.sp,
            fontWeight = FontWeight.Medium,
            color = VisorColors.TextSecondary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }

    if (showFullPathDialog && hasPath) {
        AlertDialog(
            onDismissRequest = { showFullPathDialog = false },
            containerColor = VisorColors.CardBg,
            title = {
                Text(
                    text = label,
                    fontSize = 16.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary
                )
            },
            text = {
                Text(
                    text = projectPath,
                    fontSize = 12.5.sp,
                    lineHeight = 18.sp,
                    fontFamily = FontFamily.Monospace,
                    color = VisorColors.TextSecondary
                )
            },
            confirmButton = {
                TextButton(
                    onClick = {
                        clipboard.setText(AnnotatedString(projectPath))
                        showFullPathDialog = false
                    }
                ) {
                    Text("复制路径", color = VisorColors.Primary, fontWeight = FontWeight.SemiBold)
                }
            },
            dismissButton = {
                TextButton(onClick = { showFullPathDialog = false }) {
                    Text("关闭", color = VisorColors.TextMuted)
                }
            }
        )
    }
}
