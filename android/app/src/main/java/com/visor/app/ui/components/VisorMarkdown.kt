package com.visor.app.ui.components

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.ContentCopy
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.LinkAnnotation
import androidx.compose.ui.text.LinkInteractionListener
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextLinkStyles
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withLink
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.TextUnit
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.ui.theme.VisorTheme
import kotlinx.coroutines.delay

/**
 * Reusable Paper & Carbon Markdown Theme Tokens & Streaming-Safe Renderer for Visor.
 *
 * Typography hierarchy is intentionally restrained (H1 <= 1.32x body) so headings never feel
 * abruptly oversized inside mobile cards or drawers. Hierarchy is carried jointly by weight,
 * color depth, subtle accent rails, and disciplined vertical rhythm.
 */
@Immutable
data class VisorMarkdownTokens(
    // Typography scale (restrained ratio: H1 1.32x, H2 1.18x, H3 1.07x, H4+ 1.00x)
    val bodySize: TextUnit,
    val bodyLineHeight: TextUnit,
    val h1Size: TextUnit,
    val h1LineHeight: TextUnit,
    val h2Size: TextUnit,
    val h2LineHeight: TextUnit,
    val h3Size: TextUnit,
    val h3LineHeight: TextUnit,
    val h4Size: TextUnit,
    val h4LineHeight: TextUnit,
    val inlineCodeSize: TextUnit,
    val codeBlockSize: TextUnit,
    val codeBlockLineHeight: TextUnit,
    val quoteSize: TextUnit,
    val quoteLineHeight: TextUnit,
    val tableSize: TextUnit,
    val tableLineHeight: TextUnit,

    // Vertical rhythm & layout tokens
    val paragraphGap: Dp,
    val headingTopGapH1: Dp,
    val headingTopGapH2: Dp,
    val headingTopGapH3: Dp,
    val headingTopGapH4: Dp,
    val headingBottomGap: Dp,
    val listItemGap: Dp,
    val listIndentPerLevel: Dp,
    val blockCornerRadius: Dp,
    val codeBlockPaddingH: Dp,
    val codeBlockPaddingV: Dp,
    val tableCellPaddingH: Dp,
    val tableCellPaddingV: Dp,

    // Colors (bound to VisorPaper & Carbon palette)
    val textPrimary: Color,
    val textSecondary: Color,
    val textMuted: Color,
    val accent: Color,
    val linkColor: Color,
    val inlineCodeBg: Color,
    val inlineCodeFg: Color,
    val codeBlockBg: Color,
    val codeBlockHeaderBg: Color,
    val codeBlockBorder: Color,
    val codeBlockText: Color,
    val quoteBg: Color,
    val quoteBorder: Color,
    val dividerColor: Color,
    val tableBg: Color,
    val tableHeaderBg: Color,
    val tableBorder: Color
)

enum class MarkdownDensity {
    DEFAULT, // Detail sheets, thread bubbles, IDE dialogue turns
    COMPACT  // Summary sections, nested cards, live bubbles
}

object VisorMarkdownDefaults {
    @Composable
    fun tokens(
        density: MarkdownDensity = MarkdownDensity.DEFAULT,
        onDarkSurface: Boolean? = null,
        textColorOverride: Color? = null
    ): VisorMarkdownTokens {
        val p = VisorTheme.colors
        val dark = onDarkSurface ?: p.isDark
        val forceDarkPalette = onDarkSurface == true
        val forceLightPalette = onDarkSurface == false

        val primaryText = textColorOverride ?: when {
            forceDarkPalette -> Color(0xFFF3F4F6)
            forceLightPalette -> Color(0xFF151619)
            else -> p.textPrimary
        }
        val secondaryText = if (textColorOverride != null) {
            textColorOverride.copy(alpha = 0.78f)
        } else when {
            forceDarkPalette -> Color(0xFFA8B0BF)
            forceLightPalette -> Color(0xFF63656E)
            else -> p.textSecondary
        }
        val mutedText = if (textColorOverride != null) {
            textColorOverride.copy(alpha = 0.56f)
        } else when {
            forceDarkPalette -> Color(0xFF7B8394)
            forceLightPalette -> Color(0xFF9B9DA6)
            else -> p.textMuted
        }
        val accent = when {
            forceDarkPalette -> Color(0xFFF26D3D)
            forceLightPalette -> Color(0xFFE85D2A)
            else -> p.primary
        }

        val isCompact = density == MarkdownDensity.COMPACT

        return VisorMarkdownTokens(
            // Restrained modular scale (max H1 / body = 18.5 / 14 = 1.32x, Compact 17 / 13 = 1.31x)
            bodySize = if (isCompact) 13.sp else 14.sp,
            bodyLineHeight = if (isCompact) 19.5.sp else 21.5.sp,
            h1Size = if (isCompact) 17.sp else 18.5.sp,
            h1LineHeight = if (isCompact) 23.sp else 25.sp,
            h2Size = if (isCompact) 15.5.sp else 16.5.sp,
            h2LineHeight = if (isCompact) 21.5.sp else 23.sp,
            h3Size = if (isCompact) 14.sp else 15.sp,
            h3LineHeight = if (isCompact) 19.5.sp else 21.sp,
            h4Size = if (isCompact) 13.sp else 14.sp,
            h4LineHeight = if (isCompact) 19.sp else 20.sp,
            inlineCodeSize = if (isCompact) 11.8.sp else 12.5.sp,
            codeBlockSize = if (isCompact) 11.5.sp else 12.sp,
            codeBlockLineHeight = if (isCompact) 17.sp else 18.sp,
            quoteSize = if (isCompact) 12.5.sp else 13.5.sp,
            quoteLineHeight = if (isCompact) 18.5.sp else 20.5.sp,
            tableSize = if (isCompact) 12.sp else 12.5.sp,
            tableLineHeight = if (isCompact) 17.sp else 18.sp,

            paragraphGap = if (isCompact) 6.dp else 8.dp,
            headingTopGapH1 = if (isCompact) 11.dp else 14.dp,
            headingTopGapH2 = if (isCompact) 10.dp else 12.dp,
            headingTopGapH3 = if (isCompact) 8.dp else 10.dp,
            headingTopGapH4 = if (isCompact) 7.dp else 8.dp,
            headingBottomGap = if (isCompact) 3.dp else 4.dp,
            listItemGap = if (isCompact) 3.dp else 4.dp,
            listIndentPerLevel = 14.dp,
            blockCornerRadius = 10.dp,
            codeBlockPaddingH = 11.dp,
            codeBlockPaddingV = 9.dp,
            tableCellPaddingH = 10.dp,
            tableCellPaddingV = 7.dp,

            textPrimary = primaryText,
            textSecondary = secondaryText,
            textMuted = mutedText,
            accent = accent,
            linkColor = if (dark) Color(0xFFF68A62) else Color(0xFFD14E20),
            // Translucent ink/chalk tint works cleanly on BOTH pure white CardBg and warm beige SurfaceMuted!
            inlineCodeBg = if (dark) Color(0x22FFFFFF) else Color(0x13151619),
            inlineCodeFg = if (dark) Color(0xFFF4A383) else Color(0xFF9F3E1C),
            // Harmonious Paper-toned code surface (never a jarring pitch-black slab inside light Paper cards)
            codeBlockBg = if (dark) Color(0xFF12151C) else Color(0xFFF5F3EE),
            codeBlockHeaderBg = if (dark) Color(0xFF1A1E28) else Color(0xFFEBE8E0),
            codeBlockBorder = if (dark) Color(0xFF2B303E) else Color(0xFFE2DDD3),
            codeBlockText = if (dark) Color(0xFFE4E8F1) else Color(0xFF1F232C),
            quoteBg = if (dark) Color(0x18FFFFFF) else Color(0x0B151619),
            quoteBorder = accent.copy(alpha = 0.65f),
            dividerColor = if (dark) Color(0xFF2B303E) else Color(0xFFE9E6DF),
            tableBg = if (dark) Color(0xFF151820) else Color(0xFFFCFBFA),
            tableHeaderBg = if (dark) Color(0xFF1D212C) else Color(0xFFF1EFE9),
            tableBorder = if (dark) Color(0xFF2B303E) else Color(0xFFE3DFD6)
        )
    }
}

// === Streaming-Safe Block & Inline AST ===

internal sealed interface MdBlock {
    data class Heading(val level: Int, val text: String) : MdBlock
    data class Paragraph(val text: String) : MdBlock
    data class ListBlock(val items: List<MdListItem>) : MdBlock
    data class CodeBlock(val language: String, val code: String, val unclosed: Boolean = false) : MdBlock
    data class BlockQuote(val lines: List<String>) : MdBlock
    data class TableBlock(val headers: List<String>, val rows: List<List<String>>, val alignments: List<Int>) : MdBlock
    data object Divider : MdBlock
}

internal data class MdListItem(
    val ordered: Boolean,
    val numberLabel: String,
    val indentLevel: Int,
    val text: String,
    val checked: Boolean? = null
)

private val HEADING_REGEX = Regex("^(#{1,6})(?:\\s+(.*))?$")
private val FENCE_OPEN_REGEX = Regex("^\\s*(`{3,}|~{3,})([^`~]*)$")
private val HR_REGEX = Regex("^\\s*(?:(-\\s*){3,}|(\\*\\s*){3,}|(_\\s*){3,})$")
private val UL_ITEM_REGEX = Regex("^(\\s*)[-*+•]\\s+(.*)$")
private val OL_ITEM_REGEX = Regex("^(\\s*)(\\d+)[.)、]\\s+(.*)$")
private val CHECKBOX_REGEX = Regex("^\\[([ xX])]\\s+(.*)$")
private val TABLE_SEP_CELL_REGEX = Regex("^:?-{2,}:?$")

private fun splitTableRow(rawLine: String): List<String> {
    var s = rawLine.trim()
    if (s.startsWith("|")) s = s.substring(1)
    if (s.endsWith("|") && !s.endsWith("\\|")) s = s.dropLast(1)
    val cells = mutableListOf<String>()
    val cur = StringBuilder()
    var i = 0
    while (i < s.length) {
        if (s[i] == '\\' && i + 1 < s.length && s[i + 1] == '|') {
            cur.append('|')
            i += 2
        } else if (s[i] == '|') {
            cells.add(cur.toString().trim())
            cur.clear()
            i++
        } else {
            cur.append(s[i])
            i++
        }
    }
    cells.add(cur.toString().trim())
    return cells
}

private fun isTableSeparatorLine(line: String): List<Int>? {
    val trimmed = line.trim()
    if (!trimmed.contains("-") || !trimmed.contains("|")) return null
    val cells = splitTableRow(trimmed)
    if (cells.isEmpty()) return null
    val aligns = mutableListOf<Int>()
    for (c in cells) {
        val clean = c.trim()
        if (!TABLE_SEP_CELL_REGEX.matches(clean)) return null
        val left = clean.startsWith(":")
        val right = clean.endsWith(":")
        aligns.add(
            when {
                left && right -> 0 // center
                right -> 1         // right
                else -> -1         // left
            }
        )
    }
    return aligns
}

private fun isStreamingPartialTableSep(line: String): Boolean {
    val t = line.trim()
    return t.startsWith("|") && t.all { it == '|' || it == '-' || it == ':' || it == ' ' } && t.contains('-')
}

internal fun parseMarkdownBlocks(raw: String, isStreaming: Boolean = false): List<MdBlock> {
    val normalized = raw.replace("\r\n", "\n").replace("\r", "\n")
    if (normalized.isBlank()) return emptyList()
    val lines = normalized.split("\n")
    val blocks = mutableListOf<MdBlock>()
    var i = 0

    while (i < lines.size) {
        val line = lines[i]
        val trimmed = line.trim()

        if (trimmed.isEmpty()) {
            i++
            continue
        }

        // 1. Fenced code block (handles unclosed fences smoothly during streaming!)
        val fenceMatch = FENCE_OPEN_REGEX.matchEntire(line)
        if (fenceMatch != null) {
            val fence = fenceMatch.groupValues[1]
            val fenceChar = fence[0]
            val fenceLen = fence.length
            val lang = fenceMatch.groupValues[2].trim().substringBefore(' ')
            val codeLines = mutableListOf<String>()
            var closed = false
            i++
            while (i < lines.size) {
                val closeTrim = lines[i].trim()
                if (closeTrim.length >= fenceLen && closeTrim.all { it == fenceChar }) {
                    closed = true
                    i++
                    break
                }
                codeLines.add(lines[i])
                i++
            }
            // Drop trailing blank lines inside completed code block; keep live buffer stable while streaming
            while (!isStreaming && codeLines.isNotEmpty() && codeLines.last().isBlank()) {
                codeLines.removeAt(codeLines.lastIndex)
            }
            blocks.add(
                MdBlock.CodeBlock(
                    language = lang,
                    code = codeLines.joinToString("\n"),
                    unclosed = !closed
                )
            )
            continue
        }

        // 2. Horizontal Rule
        if (HR_REGEX.matches(line)) {
            blocks.add(MdBlock.Divider)
            i++
            continue
        }

        // 3. ATX Heading (# .. ######)
        val headingMatch = HEADING_REGEX.matchEntire(trimmed)
        if (headingMatch != null) {
            val level = headingMatch.groupValues[1].length.coerceIn(1, 6)
            val title = headingMatch.groupValues[2].trim().trimEnd('#').trim()
            if (title.isNotEmpty()) {
                blocks.add(MdBlock.Heading(level = level, text = title))
            } else if (!isStreaming) {
                blocks.add(MdBlock.Paragraph(trimmed))
            }
            i++
            continue
        }

        // 4. Blockquote (> ...)
        if (trimmed.startsWith(">")) {
            val quoteLines = mutableListOf<String>()
            while (i < lines.size) {
                val qt = lines[i].trim()
                if (qt.startsWith(">")) {
                    quoteLines.add(qt.removePrefix(">").removePrefix(" "))
                    i++
                } else {
                    break
                }
            }
            blocks.add(MdBlock.BlockQuote(quoteLines))
            continue
        }

        // 5. GFM Pipe Table (header + separator + body rows; tolerates partial separator row while streaming)
        if (trimmed.contains("|") && i + 1 < lines.size) {
            val sepAligns = isTableSeparatorLine(lines[i + 1])
            val partialStreamingTable = isStreaming && sepAligns == null && i + 1 == lines.lastIndex &&
                isStreamingPartialTableSep(lines[i + 1])
            if (sepAligns != null || partialStreamingTable) {
                val headers = splitTableRow(trimmed)
                val aligns = sepAligns ?: List(headers.size) { -1 }
                i += 2
                val rows = mutableListOf<List<String>>()
                while (i < lines.size) {
                    val rt = lines[i].trim()
                    if (rt.isEmpty() || !rt.contains("|") || HEADING_REGEX.matches(rt) || FENCE_OPEN_REGEX.matches(lines[i])) {
                        break
                    }
                    rows.add(splitTableRow(rt))
                    i++
                }
                blocks.add(MdBlock.TableBlock(headers = headers, rows = rows, alignments = aligns))
                continue
            }
        }

        // 6. Ordered / Unordered List (supports nested indentation + wrapped continuation lines + task checkboxes)
        if (UL_ITEM_REGEX.matches(line) || OL_ITEM_REGEX.matches(line)) {
            val listItems = mutableListOf<MdListItem>()
            while (i < lines.size) {
                val cur = lines[i]
                val ul = UL_ITEM_REGEX.matchEntire(cur)
                val ol = if (ul == null) OL_ITEM_REGEX.matchEntire(cur) else null
                if (ul != null) {
                    val indent = (ul.groupValues[1].replace("\t", "  ").length / 2).coerceIn(0, 3)
                    var body = ul.groupValues[2].trim()
                    var checked: Boolean? = null
                    val cb = CHECKBOX_REGEX.matchEntire(body)
                    if (cb != null) {
                        checked = cb.groupValues[1].equals("x", ignoreCase = true)
                        body = cb.groupValues[2].trim()
                    }
                    listItems.add(
                        MdListItem(
                            ordered = false,
                            numberLabel = "",
                            indentLevel = indent,
                            text = body,
                            checked = checked
                        )
                    )
                    i++
                } else if (ol != null) {
                    val indent = (ol.groupValues[1].replace("\t", "  ").length / 2).coerceIn(0, 3)
                    val num = ol.groupValues[2]
                    val body = ol.groupValues[3].trim()
                    listItems.add(
                        MdListItem(
                            ordered = true,
                            numberLabel = "$num.",
                            indentLevel = indent,
                            text = body
                        )
                    )
                    i++
                } else {
                    val curTrim = cur.trim()
                    if (curTrim.isEmpty()) {
                        // Look ahead one blank line: keep same list if next line is another list item
                        if (i + 1 < lines.size && (UL_ITEM_REGEX.matches(lines[i + 1]) || OL_ITEM_REGEX.matches(lines[i + 1]))) {
                            i++
                            continue
                        }
                        break
                    }
                    // Soft-wrapped continuation line belonging to the current list item (e.g. URL on next line!)
                    val isNewBlock = HEADING_REGEX.matches(curTrim) ||
                        FENCE_OPEN_REGEX.matches(cur) ||
                        HR_REGEX.matches(cur) ||
                        curTrim.startsWith(">") ||
                        (curTrim.contains("|") && i + 1 < lines.size && isTableSeparatorLine(lines[i + 1]) != null)
                    if (!isNewBlock && listItems.isNotEmpty()) {
                        val prev = listItems.last()
                        val joined = if (prev.text.endsWith(":") || prev.text.endsWith("：") ||
                            curTrim.startsWith("http://") || curTrim.startsWith("https://")
                        ) {
                            "${prev.text}\n$curTrim"
                        } else {
                            "${prev.text} $curTrim"
                        }
                        listItems[listItems.lastIndex] = prev.copy(text = joined)
                        i++
                    } else {
                        break
                    }
                }
            }
            blocks.add(MdBlock.ListBlock(listItems))
            continue
        }

        // 7. Paragraph (collects consecutive non-structural lines, preserving explicit line breaks cleanly)
        val paraLines = mutableListOf<String>()
        while (i < lines.size) {
            val cur = lines[i]
            val curTrim = cur.trim()
            if (curTrim.isEmpty()) break
            if (paraLines.isNotEmpty() && (
                    HEADING_REGEX.matches(curTrim) ||
                    FENCE_OPEN_REGEX.matches(cur) ||
                    HR_REGEX.matches(cur) ||
                    curTrim.startsWith(">") ||
                    UL_ITEM_REGEX.matches(cur) ||
                    OL_ITEM_REGEX.matches(cur) ||
                    (curTrim.contains("|") && i + 1 < lines.size && isTableSeparatorLine(lines[i + 1]) != null)
                )
            ) {
                break
            }
            paraLines.add(curTrim)
            i++
        }
        if (paraLines.isNotEmpty()) {
            blocks.add(MdBlock.Paragraph(paraLines.joinToString("\n")))
        }
    }
    return blocks
}

private const val TAG_URL = "visor_md_url"
private const val TAG_FILE = "visor_md_file"

/**
 * Streaming-safe inline Markdown parser supporting:
 * - Inline code (`code`, ``code``) — preserves literal characters inside
 * - Bold (**text** / __text__), including nested inline code & CJK/whitespace-forgiving closing
 * - Italic (*text*)
 * - Strikethrough (~~text~~)
 * - Links ([label](url)), including file:// local artifact links formatted as clean file chips
 * - Auto-linked bare http(s):// URLs
 * - Stable handling of unclosed trailing markers during token-by-token streaming (zero flicker!)
 */
internal fun parseInlineMarkdown(
    text: String,
    tokens: VisorMarkdownTokens,
    baseColor: Color = tokens.textPrimary,
    baseWeight: FontWeight = FontWeight.Normal,
    isStreaming: Boolean = false,
    onLinkClick: ((tag: String, value: String) -> Unit)? = null
): AnnotatedString {
    val clean = if (isStreaming) sanitizeStreamingInlineTail(text) else text
    return buildAnnotatedString {
        appendInlineSpan(
            src = clean,
            start = 0,
            end = clean.length,
            tokens = tokens,
            baseColor = baseColor,
            baseWeight = baseWeight,
            isStreaming = isStreaming,
            onLinkClick = onLinkClick
        )
    }
}

private fun sanitizeStreamingInlineTail(text: String): String {
    var s = text
    // Suppress incomplete trailing bare markers that haven't received characters yet (zero flicker)
    if (s.endsWith("**") && countOccurrences(s, "**") % 2 == 1) {
        s = s.dropLast(2)
    } else if (s.endsWith("~~") && countOccurrences(s, "~~") % 2 == 1) {
        s = s.dropLast(2)
    } else if (s.endsWith("`") && countChar(s, '`') % 2 == 1 && (s.length == 1 || s[s.length - 2] != '`')) {
        s = s.dropLast(1)
    }
    return s
}

private fun countOccurrences(s: String, sub: String): Int {
    var count = 0
    var idx = 0
    while (true) {
        val found = s.indexOf(sub, idx)
        if (found < 0) break
        count++
        idx = found + sub.length
    }
    return count
}

private fun countChar(s: String, ch: Char): Int {
    var c = 0
    for (i in s.indices) if (s[i] == ch) c++
    return c
}

private fun AnnotatedString.Builder.appendInlineSpan(
    src: String,
    start: Int,
    end: Int,
    tokens: VisorMarkdownTokens,
    baseColor: Color,
    baseWeight: FontWeight,
    isStreaming: Boolean,
    onLinkClick: ((tag: String, value: String) -> Unit)?
) {
    var i = start
    while (i < end) {
        val ch = src[i]

        // 1. Escaped punctuation (\*, \`, \[, etc.)
        if (ch == '\\' && i + 1 < end && src[i + 1] in "\\`*_{}[]()#+-.!|~") {
            append(src[i + 1])
            i += 2
            continue
        }

        // 2. Inline code (`...` or ``...``)
        if (ch == '`') {
            var tickLen = 1
            while (i + tickLen < end && src[i + tickLen] == '`') tickLen++
            val delim = "`".repeat(tickLen)
            val closeIdx = src.indexOf(delim, i + tickLen)
            if (closeIdx in (i + tickLen) until end) {
                val codeContent = src.substring(i + tickLen, closeIdx).trim()
                appendInlineCodeChip(codeContent, tokens)
                i = closeIdx + tickLen
                continue
            } else if (isStreaming && i + tickLen < end) {
                // Unclosed inline code at streaming edge: style immediately to avoid layout/style jump!
                val codeContent = src.substring(i + tickLen, end)
                appendInlineCodeChip(codeContent, tokens)
                i = end
                continue
            }
        }

        // 3. Bold (**...** or __...__) — forgiving around nested inline code & CJK punctuation
        if ((ch == '*' && i + 1 < end && src[i + 1] == '*') ||
            (ch == '_' && i + 1 < end && src[i + 1] == '_' && (i == start || !src[i - 1].isLetterOrDigit()))
        ) {
            val delim = if (ch == '*') "**" else "__"
            val closeIdx = findClosingBoldOutsideCode(src, i + 2, end, delim)
            if (closeIdx > i + 2) {
                val innerStart = i + 2
                var innerEnd = closeIdx
                // Trim accidental trailing space right before closing ** (e.g. **`v0.16.0` (...) **，)
                while (innerEnd > innerStart && src[innerEnd - 1] == ' ') innerEnd--
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = baseColor)) {
                    appendInlineSpan(src, innerStart, innerEnd, tokens, baseColor, FontWeight.SemiBold, isStreaming, onLinkClick)
                }
                i = closeIdx + 2
                continue
            } else if (isStreaming && i + 2 < end && !src[i + 2].isWhitespace()) {
                // Unclosed streaming bold: render bold immediately so closing ** causes zero jump!
                withStyle(SpanStyle(fontWeight = FontWeight.SemiBold, color = baseColor)) {
                    appendInlineSpan(src, i + 2, end, tokens, baseColor, FontWeight.SemiBold, isStreaming = true, onLinkClick = onLinkClick)
                }
                i = end
                continue
            }
        }

        // 4. Strikethrough (~~...~~)
        if (ch == '~' && i + 1 < end && src[i + 1] == '~') {
            val closeIdx = src.indexOf("~~", i + 2)
            if (closeIdx in (i + 2) until end) {
                withStyle(SpanStyle(textDecoration = TextDecoration.LineThrough, color = tokens.textMuted)) {
                    appendInlineSpan(src, i + 2, closeIdx, tokens, tokens.textMuted, baseWeight, isStreaming, onLinkClick)
                }
                i = closeIdx + 2
                continue
            }
        }

        // 5. Italic (*...*)
        if (ch == '*' && (i + 1 < end && src[i + 1] != '*' && !src[i + 1].isWhitespace())) {
            val closeIdx = findSingleAsteriskClose(src, i + 1, end)
            if (closeIdx > i + 1) {
                withStyle(SpanStyle(fontStyle = FontStyle.Italic)) {
                    appendInlineSpan(src, i + 1, closeIdx, tokens, baseColor, baseWeight, isStreaming, onLinkClick)
                }
                i = closeIdx + 1
                continue
            }
        }

        // 6. Markdown Link ([label](url)) — including file:// links styled cleanly without exposing ugly file:/// path
        if (ch == '[') {
            val closeBracket = findMatchingBracket(src, i + 1, end)
            if (closeBracket > i + 1 && closeBracket + 1 < end && src[closeBracket + 1] == '(') {
                val closeParen = findMatchingParen(src, closeBracket + 2, end)
                if (closeParen > closeBracket + 2) {
                    val labelRaw = src.substring(i + 1, closeBracket).trim().trim('`')
                    val targetUrl = src.substring(closeBracket + 2, closeParen).trim()
                    appendLinkSpan(labelRaw, targetUrl, tokens, onLinkClick)
                    i = closeParen + 1
                    continue
                } else if (isStreaming) {
                    // Mid-stream partial link `[label](https://...`: show clean label without raw URL sprawl
                    val labelRaw = src.substring(i + 1, closeBracket).trim().trim('`')
                    withStyle(SpanStyle(color = tokens.linkColor, fontWeight = FontWeight.Medium)) {
                        append(labelRaw)
                    }
                    i = end
                    continue
                }
            }
        }

        // 7. Bare URL auto-link (https://... or http://...)
        if ((ch == 'h' || ch == 'H') &&
            (src.startsWith("https://", i, ignoreCase = true) || src.startsWith("http://", i, ignoreCase = true))
        ) {
            var uEnd = i
            while (uEnd < end && !src[uEnd].isWhitespace() && src[uEnd] !in "<>\"'（）()【】[]，。；、") {
                uEnd++
            }
            while (uEnd > i && src[uEnd - 1] in ".,;:!?") {
                uEnd--
            }
            val url = src.substring(i, uEnd)
            if (url.length > 8) {
                val urlStyle = SpanStyle(
                    color = tokens.linkColor,
                    textDecoration = TextDecoration.Underline
                )
                if (onLinkClick != null) {
                    withLink(
                        LinkAnnotation.Clickable(
                            tag = url,
                            styles = TextLinkStyles(style = urlStyle),
                            linkInteractionListener = LinkInteractionListener {
                                onLinkClick(TAG_URL, url)
                            }
                        )
                    ) {
                        append(url)
                    }
                } else {
                    withStyle(urlStyle) {
                        append(url)
                    }
                }
                i = uEnd
                continue
            }
        }

        append(ch)
        i++
    }
}

private fun AnnotatedString.Builder.appendInlineCodeChip(code: String, tokens: VisorMarkdownTokens) {
    if (code.isEmpty()) return
    withStyle(
        SpanStyle(
            fontFamily = FontFamily.Monospace,
            fontSize = tokens.inlineCodeSize,
            color = tokens.inlineCodeFg,
            background = tokens.inlineCodeBg
        )
    ) {
        // Narrow non-breaking space pads inline code visually inside Compose SpanStyle background
        append("\u2009")
        append(code)
        append("\u2009")
    }
}

private fun AnnotatedString.Builder.appendLinkSpan(
    label: String,
    url: String,
    tokens: VisorMarkdownTokens,
    onLinkClick: ((tag: String, value: String) -> Unit)?
) {
    val isFileLink = url.startsWith("file://", ignoreCase = true)
    val display = label.ifBlank { url }
    if (isFileLink) {
        val cleanPath = url.removePrefix("file://")
        val chipStyle = SpanStyle(
            fontFamily = FontFamily.Monospace,
            fontSize = tokens.inlineCodeSize,
            fontWeight = FontWeight.Medium,
            color = tokens.linkColor,
            background = tokens.inlineCodeBg
        )
        if (onLinkClick != null) {
            withLink(
                LinkAnnotation.Clickable(
                    tag = cleanPath,
                    styles = TextLinkStyles(style = chipStyle),
                    linkInteractionListener = LinkInteractionListener {
                        onLinkClick(TAG_FILE, cleanPath)
                    }
                )
            ) {
                append("\u2009")
                append(display)
                append("\u2009")
            }
        } else {
            withStyle(chipStyle) {
                append("\u2009")
                append(display)
                append("\u2009")
            }
        }
    } else {
        val linkStyle = SpanStyle(
            color = tokens.linkColor,
            fontWeight = FontWeight.Medium,
            textDecoration = TextDecoration.Underline
        )
        if (onLinkClick != null) {
            withLink(
                LinkAnnotation.Clickable(
                    tag = url,
                    styles = TextLinkStyles(style = linkStyle),
                    linkInteractionListener = LinkInteractionListener {
                        onLinkClick(TAG_URL, url)
                    }
                )
            ) {
                append(display)
            }
        } else {
            withStyle(linkStyle) {
                append(display)
            }
        }
    }
}

private fun findClosingBoldOutsideCode(src: String, start: Int, end: Int, delim: String): Int {
    var i = start
    var inCode = false
    while (i + 1 < end) {
        if (src[i] == '`') {
            inCode = !inCode
            i++
            continue
        }
        if (!inCode && src[i] == delim[0] && src[i + 1] == delim[1]) {
            return i
        }
        i++
    }
    return -1
}

private fun findSingleAsteriskClose(src: String, start: Int, end: Int): Int {
    var i = start
    var inCode = false
    while (i < end) {
        if (src[i] == '`') {
            inCode = !inCode
            i++
            continue
        }
        if (!inCode && src[i] == '*') {
            val prevIsStar = i > start && src[i - 1] == '*'
            val nextIsStar = i + 1 < end && src[i + 1] == '*'
            if (!prevIsStar && !nextIsStar && !src[i - 1].isWhitespace()) {
                return i
            }
        }
        i++
    }
    return -1
}

private fun findMatchingBracket(src: String, start: Int, end: Int): Int {
    var depth = 0
    for (i in start until end) {
        when (src[i]) {
            '[' -> depth++
            ']' -> if (depth == 0) return i else depth--
            '\n' -> return -1
        }
    }
    return -1
}

private fun findMatchingParen(src: String, start: Int, end: Int): Int {
    var depth = 0
    for (i in start until end) {
        when (src[i]) {
            '(' -> depth++
            ')' -> if (depth == 0) return i else depth--
            '\n' -> return -1
        }
    }
    return -1
}

/**
 * Renders full Markdown content using unified Paper & Carbon tokens.
 * Supports restrained headings (H1..H6), nested ordered/unordered/task lists, soft Paper code
 * blocks with horizontal scroll & 1-tap copy, quotes, dividers, horizontally scrollable tables,
 * clickable web/file links, and flicker-free streaming output.
 */
@Composable
fun VisorMarkdown(
    markdown: String,
    modifier: Modifier = Modifier,
    density: MarkdownDensity = MarkdownDensity.DEFAULT,
    onDarkSurface: Boolean? = null,
    textColorOverride: Color? = null,
    isStreaming: Boolean = false,
    selectable: Boolean = false,
    onFileLinkClick: ((String) -> Unit)? = null
) {
    val tokens = VisorMarkdownDefaults.tokens(
        density = density,
        onDarkSurface = onDarkSurface,
        textColorOverride = textColorOverride
    )
    val blocks = remember(markdown, isStreaming) {
        parseMarkdownBlocks(markdown, isStreaming = isStreaming)
    }
    val context = LocalContext.current
    val uriHandler = LocalUriHandler.current

    val onLinkClick: (String, String) -> Unit = remember(context, uriHandler, onFileLinkClick) {
        { tag, value ->
            if (tag == TAG_URL) {
                runCatching { uriHandler.openUri(value) }
                    .onFailure { copyTextWithToast(context, value, "已复制链接") }
            } else if (tag == TAG_FILE) {
                if (onFileLinkClick != null) {
                    onFileLinkClick(value)
                } else {
                    copyTextWithToast(context, value, "已复制文件路径")
                }
            }
        }
    }

    val content: @Composable () -> Unit = {
        Column(modifier = modifier.fillMaxWidth()) {
            blocks.forEachIndexed { idx, block ->
                val topGap = computeMarkdownBlockTopGap(idx, blocks, tokens)
                if (topGap > 0.dp) {
                    Spacer(Modifier.height(topGap))
                }
                MarkdownBlockItem(block = block, tokens = tokens, isStreaming = isStreaming, onLinkClick = onLinkClick)
            }
        }
    }

    if (selectable) {
        SelectionContainer { content() }
    } else {
        content()
    }
}

/**
 * Virtualized LazyColumn Markdown document renderer for smooth scrolling on long Markdown files.
 * Shares identical Paper & Carbon typography, lists, GFM tables, quotes, code blocks, and links.
 */
@Composable
fun LazyVisorMarkdown(
    markdown: String,
    modifier: Modifier = Modifier,
    contentPadding: PaddingValues = PaddingValues(horizontal = 18.dp, vertical = 16.dp),
    density: MarkdownDensity = MarkdownDensity.DEFAULT,
    onDarkSurface: Boolean? = null,
    onFileLinkClick: ((String) -> Unit)? = null,
    footerContent: (@Composable () -> Unit)? = null
) {
    val tokens = VisorMarkdownDefaults.tokens(
        density = density,
        onDarkSurface = onDarkSurface
    )
    val blocks = remember(markdown) {
        parseMarkdownBlocks(markdown, isStreaming = false)
    }
    val context = LocalContext.current
    val uriHandler = LocalUriHandler.current

    val onLinkClick: (String, String) -> Unit = remember(context, uriHandler, onFileLinkClick) {
        { tag, value ->
            if (tag == TAG_URL) {
                runCatching { uriHandler.openUri(value) }
                    .onFailure { copyTextWithToast(context, value, "已复制链接") }
            } else if (tag == TAG_FILE) {
                if (onFileLinkClick != null) {
                    onFileLinkClick(value)
                } else {
                    copyTextWithToast(context, value, "已复制文件路径")
                }
            }
        }
    }

    SelectionContainer {
        LazyColumn(
            modifier = modifier.fillMaxWidth(),
            contentPadding = contentPadding
        ) {
            itemsIndexed(blocks, key = { idx, _ -> "md_blk_$idx" }) { idx, block ->
                val topGap = computeMarkdownBlockTopGap(idx, blocks, tokens)
                Column(modifier = Modifier.fillMaxWidth()) {
                    if (topGap > 0.dp) {
                        Spacer(Modifier.height(topGap))
                    }
                    MarkdownBlockItem(block = block, tokens = tokens, isStreaming = false, onLinkClick = onLinkClick)
                }
            }
            if (footerContent != null) {
                item(key = "md_footer") {
                    Spacer(Modifier.height(14.dp))
                    footerContent()
                }
            }
        }
    }
}

private fun computeMarkdownBlockTopGap(
    idx: Int,
    blocks: List<MdBlock>,
    tokens: VisorMarkdownTokens
): Dp = when {
    idx == 0 -> 0.dp
    blocks[idx] is MdBlock.Heading -> when ((blocks[idx] as MdBlock.Heading).level) {
        1 -> tokens.headingTopGapH1
        2 -> tokens.headingTopGapH2
        3 -> tokens.headingTopGapH3
        else -> tokens.headingTopGapH4
    }
    blocks[idx - 1] is MdBlock.Heading -> tokens.headingBottomGap
    blocks[idx] is MdBlock.Divider || blocks[idx - 1] is MdBlock.Divider -> tokens.paragraphGap
    else -> tokens.paragraphGap
}

@Composable
private fun MarkdownBlockItem(
    block: MdBlock,
    tokens: VisorMarkdownTokens,
    isStreaming: Boolean,
    onLinkClick: (String, String) -> Unit
) {
    when (block) {
        is MdBlock.Heading -> MarkdownHeadingBlock(block, tokens, isStreaming, onLinkClick)
        is MdBlock.Paragraph -> MarkdownInlineText(
            raw = block.text,
            tokens = tokens,
            style = TextStyle(
                fontSize = tokens.bodySize,
                lineHeight = tokens.bodyLineHeight,
                color = tokens.textPrimary
            ),
            baseColor = tokens.textPrimary,
            isStreaming = isStreaming,
            onLinkClick = onLinkClick
        )
        is MdBlock.ListBlock -> MarkdownListBlock(block, tokens, isStreaming, onLinkClick)
        is MdBlock.CodeBlock -> MarkdownCodeBlock(block, tokens)
        is MdBlock.BlockQuote -> MarkdownQuoteBlock(block, tokens, isStreaming, onLinkClick)
        is MdBlock.TableBlock -> MarkdownTableBlock(block, tokens, isStreaming, onLinkClick)
        is MdBlock.Divider -> HorizontalDivider(
            color = tokens.dividerColor,
            thickness = 0.7.dp,
            modifier = Modifier.padding(vertical = 2.dp)
        )
    }
}

/**
 * Compact 1~3 line inline Markdown preview for scannable feed cards (CalmTaskCard, CompactCompletedTaskRow, etc.):
 * Preserves bold, inline code pills, and clean link labels while stripping raw heading `#` and list symbols
 * so cards never leak ugly `###` / `**` / `(file:///...)` syntax.
 */
@Composable
fun VisorMarkdownPreview(
    markdown: String,
    modifier: Modifier = Modifier,
    maxLines: Int = 2,
    fontSize: TextUnit = 12.5.sp,
    lineHeight: TextUnit = 18.sp,
    color: Color? = null
) {
    val tokens = VisorMarkdownDefaults.tokens(density = MarkdownDensity.COMPACT)
    val baseColor = color ?: tokens.textSecondary
    val flattened = remember(markdown) { flattenMarkdownForPreview(markdown) }
    val styled = remember(flattened, tokens, baseColor) {
        parseInlineMarkdown(
            text = flattened,
            tokens = tokens,
            baseColor = baseColor,
            isStreaming = false
        )
    }
    Text(
        text = styled,
        fontSize = fontSize,
        lineHeight = lineHeight,
        color = baseColor,
        maxLines = maxLines,
        overflow = TextOverflow.Ellipsis,
        modifier = modifier
    )
}

internal fun flattenMarkdownForPreview(raw: String): String {
    val lines = raw.replace("\r\n", "\n").lines()
    val parts = mutableListOf<String>()
    var inFence = false
    for (line in lines) {
        val t = line.trim()
        if (t.startsWith("```") || t.startsWith("~~~")) {
            inFence = !inFence
            continue
        }
        if (inFence || t.isEmpty() || HR_REGEX.matches(line)) continue
        if (isTableSeparatorLine(line) != null) continue
        val cleaned = t
            .replace(Regex("^#{1,6}\\s+"), "")
            .replace(Regex("^>\\s?"), "")
            .replace(Regex("^[-*+•]\\s+"), "· ")
            .replace(Regex("^\\d+[.)、]\\s+"), "")
            .trim()
        if (cleaned.isNotEmpty()) {
            parts.add(cleaned)
            if (parts.size >= 4) break
        }
    }
    return parts.joinToString("  ")
}

/**
 * Single-block inline Markdown text (for live execution step rows or compact inline lines).
 * Supports bold, inline code, links, and zero-flicker streaming without multi-block vertical margins.
 */
@Composable
fun VisorInlineMarkdownText(
    text: String,
    modifier: Modifier = Modifier,
    fontSize: TextUnit = 12.5.sp,
    lineHeight: TextUnit = 18.sp,
    fontWeight: FontWeight = FontWeight.Normal,
    color: Color? = null,
    maxLines: Int = Int.MAX_VALUE,
    overflow: TextOverflow = TextOverflow.Clip,
    isStreaming: Boolean = false
) {
    val tokens = VisorMarkdownDefaults.tokens(density = MarkdownDensity.COMPACT)
    val baseColor = color ?: tokens.textPrimary
    val annotated = remember(text, tokens, baseColor, fontWeight, isStreaming) {
        parseInlineMarkdown(
            text = text,
            tokens = tokens,
            baseColor = baseColor,
            baseWeight = fontWeight,
            isStreaming = isStreaming,
            onLinkClick = null
        )
    }
    Text(
        text = annotated,
        fontSize = fontSize,
        lineHeight = lineHeight,
        fontWeight = fontWeight,
        color = baseColor,
        maxLines = maxLines,
        overflow = overflow,
        modifier = modifier
    )
}

@Composable
private fun MarkdownInlineText(
    raw: String,
    tokens: VisorMarkdownTokens,
    style: TextStyle,
    baseColor: Color,
    baseWeight: FontWeight = FontWeight.Normal,
    isStreaming: Boolean,
    onLinkClick: (tag: String, value: String) -> Unit,
    modifier: Modifier = Modifier
) {
    val annotated = remember(raw, tokens, baseColor, baseWeight, isStreaming, onLinkClick) {
        parseInlineMarkdown(
            text = raw,
            tokens = tokens,
            baseColor = baseColor,
            baseWeight = baseWeight,
            isStreaming = isStreaming,
            onLinkClick = onLinkClick
        )
    }
    Text(
        text = annotated,
        style = style,
        modifier = modifier
    )
}

@Composable
private fun MarkdownHeadingBlock(
    block: MdBlock.Heading,
    tokens: VisorMarkdownTokens,
    isStreaming: Boolean,
    onLinkClick: (String, String) -> Unit
) {
    val (size, lh, weight, color) = when (block.level) {
        1 -> QuadHeadingStyle(tokens.h1Size, tokens.h1LineHeight, FontWeight.Bold, tokens.textPrimary)
        2 -> QuadHeadingStyle(tokens.h2Size, tokens.h2LineHeight, FontWeight.SemiBold, tokens.textPrimary)
        3 -> QuadHeadingStyle(tokens.h3Size, tokens.h3LineHeight, FontWeight.SemiBold, tokens.textPrimary)
        else -> QuadHeadingStyle(tokens.h4Size, tokens.h4LineHeight, FontWeight.SemiBold, tokens.textSecondary)
    }
    Column(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(7.dp)
        ) {
            if (block.level == 2) {
                // Subtle warm accent tick conveys H2 hierarchy without resorting to oversized text!
                Box(
                    modifier = Modifier
                        .width(2.5.dp)
                        .height(14.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(tokens.accent.copy(alpha = 0.78f))
                )
            }
            MarkdownInlineText(
                raw = block.text,
                tokens = tokens,
                style = TextStyle(
                    fontSize = size,
                    lineHeight = lh,
                    fontWeight = weight,
                    color = color,
                    letterSpacing = if (block.level <= 2) (-0.15).sp else 0.sp
                ),
                baseColor = color,
                baseWeight = weight,
                isStreaming = isStreaming,
                onLinkClick = onLinkClick,
                modifier = Modifier.weight(1f)
            )
        }
        if (block.level == 1) {
            Spacer(Modifier.height(5.dp))
            HorizontalDivider(color = tokens.dividerColor, thickness = 0.6.dp)
        }
    }
}

private data class QuadHeadingStyle(
    val size: TextUnit,
    val lineHeight: TextUnit,
    val weight: FontWeight,
    val color: Color
)

@Composable
private fun MarkdownListBlock(
    block: MdBlock.ListBlock,
    tokens: VisorMarkdownTokens,
    isStreaming: Boolean,
    onLinkClick: (String, String) -> Unit
) {
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(tokens.listItemGap)
    ) {
        block.items.forEach { item ->
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = tokens.listIndentPerLevel * item.indentLevel),
                verticalAlignment = Alignment.Top
            ) {
                when {
                    item.checked != null -> {
                        Box(
                            modifier = Modifier
                                .padding(top = 4.dp, end = 8.dp)
                                .size(13.dp)
                                .clip(RoundedCornerShape(3.5.dp))
                                .background(if (item.checked) tokens.accent else Color.Transparent)
                                .border(
                                    1.dp,
                                    if (item.checked) tokens.accent else tokens.textMuted,
                                    RoundedCornerShape(3.5.dp)
                                ),
                            contentAlignment = Alignment.Center
                        ) {
                            if (item.checked) {
                                Icon(
                                    imageVector = Icons.Default.Check,
                                    contentDescription = null,
                                    tint = Color.White,
                                    modifier = Modifier.size(9.dp)
                                )
                            }
                        }
                    }
                    item.ordered -> {
                        Text(
                            text = item.numberLabel,
                            fontSize = tokens.bodySize,
                            lineHeight = tokens.bodyLineHeight,
                            fontWeight = FontWeight.SemiBold,
                            fontFamily = FontFamily.Monospace,
                            color = tokens.accent.copy(alpha = 0.88f),
                            modifier = Modifier.widthIn(min = 21.dp).padding(end = 4.dp)
                        )
                    }
                    else -> {
                        Box(
                            modifier = Modifier
                                .padding(top = 8.5.dp, end = 8.dp, start = 2.dp)
                                .size(if (item.indentLevel == 0) 4.5.dp else 4.dp)
                                .clip(CircleShape)
                                .then(
                                    if (item.indentLevel == 0) {
                                        Modifier.background(tokens.accent.copy(alpha = 0.72f))
                                    } else {
                                        Modifier.border(1.dp, tokens.textMuted, CircleShape)
                                    }
                                )
                        )
                    }
                }
                MarkdownInlineText(
                    raw = item.text,
                    tokens = tokens,
                    style = TextStyle(
                        fontSize = tokens.bodySize,
                        lineHeight = tokens.bodyLineHeight,
                        color = if (item.checked == true) tokens.textMuted else tokens.textPrimary
                    ),
                    baseColor = if (item.checked == true) tokens.textMuted else tokens.textPrimary,
                    isStreaming = isStreaming,
                    onLinkClick = onLinkClick,
                    modifier = Modifier.weight(1f)
                )
            }
        }
    }
}

@Composable
private fun MarkdownCodeBlock(
    block: MdBlock.CodeBlock,
    tokens: VisorMarkdownTokens
) {
    val context = LocalContext.current
    var copied by remember { mutableStateOf(false) }
    LaunchedEffect(copied) {
        if (copied) {
            delay(1600L)
            copied = false
        }
    }
    val shape = RoundedCornerShape(tokens.blockCornerRadius)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(tokens.codeBlockBg)
            .border(0.7.dp, tokens.codeBlockBorder, shape)
    ) {
        // Slim editorial header with optional language tag & 1-tap Copy
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(tokens.codeBlockHeaderBg)
                .padding(horizontal = 10.dp, vertical = 5.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text(
                text = block.language.ifBlank { "code" }.lowercase(),
                fontSize = 10.5.sp,
                fontFamily = FontFamily.Monospace,
                fontWeight = FontWeight.Medium,
                color = tokens.textMuted,
                modifier = Modifier.weight(1f)
            )
            if (!block.unclosed && block.code.isNotBlank()) {
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .clickable {
                            copyTextWithToast(context, block.code, "已复制代码")
                            copied = true
                        }
                        .padding(horizontal = 5.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(3.dp)
                ) {
                    Icon(
                        imageVector = if (copied) Icons.Default.Check else Icons.Default.ContentCopy,
                        contentDescription = "复制代码",
                        tint = if (copied) tokens.accent else tokens.textMuted,
                        modifier = Modifier.size(11.dp)
                    )
                    Text(
                        text = if (copied) "已复制" else "复制",
                        fontSize = 10.5.sp,
                        color = if (copied) tokens.accent else tokens.textMuted
                    )
                }
            }
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = tokens.codeBlockPaddingH, vertical = tokens.codeBlockPaddingV)
        ) {
            Text(
                text = block.code.ifEmpty { " " },
                fontFamily = FontFamily.Monospace,
                fontSize = tokens.codeBlockSize,
                lineHeight = tokens.codeBlockLineHeight,
                color = tokens.codeBlockText,
                softWrap = false
            )
        }
    }
}

@Composable
private fun MarkdownQuoteBlock(
    block: MdBlock.BlockQuote,
    tokens: VisorMarkdownTokens,
    isStreaming: Boolean,
    onLinkClick: (String, String) -> Unit
) {
    val shape = RoundedCornerShape(8.dp)
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(IntrinsicSize.Min)
            .clip(shape)
            .background(tokens.quoteBg)
    ) {
        Box(
            modifier = Modifier
                .width(3.dp)
                .fillMaxHeight()
                .background(tokens.quoteBorder)
        )
        Column(
            modifier = Modifier
                .weight(1f)
                .padding(horizontal = 11.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp)
        ) {
            block.lines.forEach { line ->
                if (line.isNotBlank()) {
                    MarkdownInlineText(
                        raw = line,
                        tokens = tokens,
                        style = TextStyle(
                            fontSize = tokens.quoteSize,
                            lineHeight = tokens.quoteLineHeight,
                            color = tokens.textSecondary
                        ),
                        baseColor = tokens.textSecondary,
                        isStreaming = isStreaming,
                        onLinkClick = onLinkClick
                    )
                }
            }
        }
    }
}

@Composable
private fun MarkdownTableBlock(
    block: MdBlock.TableBlock,
    tokens: VisorMarkdownTokens,
    isStreaming: Boolean,
    onLinkClick: (String, String) -> Unit
) {
    val colCount = maxOf(block.headers.size, block.rows.maxOfOrNull { it.size } ?: 0).coerceAtLeast(1)
    val colWidths = remember(block) {
        List(colCount) { colIdx ->
            var maxLen = block.headers.getOrNull(colIdx)?.length ?: 0
            block.rows.forEach { r ->
                val l = r.getOrNull(colIdx)?.length ?: 0
                if (l > maxLen) maxLen = l
            }
            // Adaptive column width: readable on narrow Android screens while scrolling smoothly horizontally
            (maxLen * 9 + 24).coerceIn(76, 210).dp
        }
    }
    val shape = RoundedCornerShape(tokens.blockCornerRadius)

    Box(
        modifier = Modifier
            .fillMaxWidth()
            .clip(shape)
            .background(tokens.tableBg)
            .border(0.7.dp, tokens.tableBorder, shape)
            .horizontalScroll(rememberScrollState())
    ) {
        Column {
            // Header row
            Row(
                modifier = Modifier
                    .background(tokens.tableHeaderBg)
                    .height(IntrinsicSize.Min)
            ) {
                for (c in 0 until colCount) {
                    if (c > 0) {
                        Box(
                            modifier = Modifier
                                .width(0.6.dp)
                                .fillMaxHeight()
                                .background(tokens.tableBorder)
                        )
                    }
                    Box(
                        modifier = Modifier
                            .width(colWidths[c])
                            .padding(horizontal = tokens.tableCellPaddingH, vertical = tokens.tableCellPaddingV),
                        contentAlignment = when (block.alignments.getOrNull(c)) {
                            0 -> Alignment.Center
                            1 -> Alignment.CenterEnd
                            else -> Alignment.CenterStart
                        }
                    ) {
                        MarkdownInlineText(
                            raw = block.headers.getOrNull(c).orEmpty(),
                            tokens = tokens,
                            style = TextStyle(
                                fontSize = tokens.tableSize,
                                lineHeight = tokens.tableLineHeight,
                                fontWeight = FontWeight.SemiBold,
                                color = tokens.textPrimary
                            ),
                            baseColor = tokens.textPrimary,
                            baseWeight = FontWeight.SemiBold,
                            isStreaming = isStreaming,
                            onLinkClick = onLinkClick
                        )
                    }
                }
            }

            // Data rows
            block.rows.forEach { row ->
                HorizontalDivider(color = tokens.tableBorder, thickness = 0.6.dp)
                Row(modifier = Modifier.height(IntrinsicSize.Min)) {
                    for (c in 0 until colCount) {
                        if (c > 0) {
                            Box(
                                modifier = Modifier
                                    .width(0.6.dp)
                                    .fillMaxHeight()
                                    .background(tokens.tableBorder)
                            )
                        }
                        Box(
                            modifier = Modifier
                                .width(colWidths[c])
                                .padding(horizontal = tokens.tableCellPaddingH, vertical = tokens.tableCellPaddingV),
                            contentAlignment = when (block.alignments.getOrNull(c)) {
                                0 -> Alignment.Center
                                1 -> Alignment.CenterEnd
                                else -> Alignment.CenterStart
                            }
                        ) {
                            MarkdownInlineText(
                                raw = row.getOrNull(c).orEmpty(),
                                tokens = tokens,
                                style = TextStyle(
                                    fontSize = tokens.tableSize,
                                    lineHeight = tokens.tableLineHeight,
                                    color = tokens.textPrimary
                                ),
                                baseColor = tokens.textPrimary,
                                isStreaming = isStreaming,
                                onLinkClick = onLinkClick
                            )
                        }
                    }
                }
            }
        }
    }
}

private fun copyTextWithToast(context: Context, text: String, toastMsg: String) {
    runCatching {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        cm?.setPrimaryClip(ClipData.newPlainText("visor", text))
        Toast.makeText(context, toastMsg, Toast.LENGTH_SHORT).show()
    }
}
