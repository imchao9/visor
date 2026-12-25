package com.visor.app.ui.components

import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.IntrinsicSize
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.FolderOpen
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.ui.theme.VisorColors

/**
 * Antigravity Desktop-inspired live execution activity view.
 *
 * Replaces the jarring black monospace terminal box inside light Paper cards with:
 * - Harmonious surface & hairline border aligned with Paper & Carbon light/dark themes
 * - Semantic log parsing: lifts `[Visor]` workspace/tool setup lines into compact header pills
 *   instead of letting boilerplate paths clip away the latest real-time progress lines
 * - Structured vertical step timeline (completed steps with checkmarks + active pulsing latest step)
 * - Optional 1-tap toggle to raw terminal output in detail/thread views for power debugging
 */

enum class LiveStepKind {
    PROGRESS,
    DONE,
    ACTION,
    ERROR
}

data class LiveActivityStep(
    val text: String,
    val badge: String = "",
    val kind: LiveStepKind = LiveStepKind.PROGRESS
)

data class ParsedLiveStream(
    val toolLabel: String,
    val workspaceName: String,
    val steps: List<LiveActivityStep>,
    val rawLineCount: Int
)

private val ANSI_REGEX = Regex("\\u001B\\[[;\\d]*[ -/]*[@-~]")
private val STEP_PREFIX_REGEX = Regex("""^(?:Step\s*(\d+)(?:\s*/\s*\d+)?|第\s*(\d+)\s*步)\s*[:：·]\s*(.+)$""", RegexOption.IGNORE_CASE)
private val META_LINE = Regex("""^(?:\[(?:StoryJSON|MemoryPackJSON)]|(?:provider|model|session id|workdir|sandbox|approval|reasoning effort|reasoning summaries):|OpenAI Codex v|(?:codex|exec|user|assistant)$)""", RegexOption.IGNORE_CASE)
private val COMMAND_ERROR = Regex("""^(?:↳\s*)?Command exited with code (?:-[0-9]+|[1-9][0-9]*)\b""", RegexOption.IGNORE_CASE)
private val TOKEN_COUNT = Regex("""^[\d,]+$""")
private val PATH_EXTRACT_REGEX = Regex("(?:使用指定项目目录[:：]\\s*|在目录\\s+)([^\\s]+)")
private val PURE_SEPARATOR_REGEX = Regex("^[-=_*~·•]{3,}$")

fun parseLiveExecutionStream(
    rawLog: String,
    agentTool: String = "",
    executorType: String = ""
): ParsedLiveStream {
    var toolLabel = normalizeAgentToolLabel(agentTool, executorType)
    var workspaceName = ""
    val steps = mutableListOf<LiveActivityStep>()
    var rawNonBlank = 0

    var afterUsage = false
    fun append(step: LiveActivityStep) {
        if (step != steps.lastOrNull()) steps.add(step)
    }
    rawLog.lineSequence().forEach { rawLine ->
        val cleaned = rawLine
            .replace(ANSI_REGEX, "")
            .trim()
        if (cleaned.isBlank() || PURE_SEPARATOR_REGEX.matches(cleaned)) return@forEach
        rawNonBlank++
        val usage = afterUsage && TOKEN_COUNT.matches(cleaned)
        afterUsage = cleaned.equals("tokens used", ignoreCase = true)
        if (usage || afterUsage || META_LINE.containsMatchIn(cleaned)) return@forEach

        // Extract tool/workspace metadata from daemon system lines instead of showing raw boilerplate paths
        if (cleaned.startsWith("[Visor]") || cleaned.startsWith("[ComputerUse")) {
            PATH_EXTRACT_REGEX.find(cleaned)?.groupValues?.getOrNull(1)?.let { path ->
                val base = path.trimEnd('/').substringAfterLast('/')
                if (base.isNotBlank()) workspaceName = base
            }
            when {
                cleaned.contains("Antigravity", ignoreCase = true) || cleaned.contains("(agy)") ->
                    toolLabel = "Antigravity"
                cleaned.contains("Claude", ignoreCase = true) ->
                    toolLabel = "Claude Code"
                cleaned.contains("Codex", ignoreCase = true) ->
                    toolLabel = "Codex"
                cleaned.contains("ComputerUse", ignoreCase = true) || cleaned.contains("视觉控屏") ->
                    toolLabel = "视觉控屏"
            }
            // Keep meaningful fallback / switch warnings as subtle progress steps
            if (cleaned.contains("切换至") || cleaned.contains("回退") || cleaned.contains("失败") || cleaned.contains("错误")) {
                val msg = cleaned.removePrefix("[Visor]").trim()
                if (msg.isNotBlank()) {
                    append(
                        LiveActivityStep(
                            text = cleanInlineMarkdown(msg),
                            kind = if (cleaned.contains("失败") || cleaned.contains("错误")) LiveStepKind.ERROR else LiveStepKind.ACTION
                        )
                    )
                }
            }
            return@forEach
        }

        val match = STEP_PREFIX_REGEX.matchEntire(cleaned)
        val content = match?.groupValues?.get(3) ?: cleaned
        val parts = if (match != null) content.split(" — ", limit = 2) else listOf(content)
        val badge = if (match == null) "" else {
            val number = match.groupValues[1].ifBlank { match.groupValues[2] }
            if (parts.size == 2) "第 $number 步 · ${parts.first()}" else "第 $number 步"
        }
        val displayText = cleanInlineMarkdown(parts.last())
        if (displayText.isBlank()) return@forEach
        val kind = when {
            COMMAND_ERROR.containsMatchIn(content) || content.startsWith("失败") || content.contains("急停") ||
                content.contains("失败：") || content.contains("失败:") ||
            displayText.startsWith("错误") || displayText.startsWith("Error", ignoreCase = true) ||
                displayText.contains("Exception") -> LiveStepKind.ERROR
            displayText.startsWith("已完成") || displayText == "完成" ||
                displayText.startsWith("✓") || displayText.startsWith("✅") -> LiveStepKind.DONE
            match != null || content.contains("等待主控审批") || displayText.startsWith("$ ") || displayText.startsWith("> ") ||
                displayText.startsWith("正在") || displayText.startsWith("Running ") -> LiveStepKind.ACTION
            else -> LiveStepKind.PROGRESS
        }

        append(LiveActivityStep(displayText, badge, kind))
    }

    return ParsedLiveStream(
        toolLabel = toolLabel,
        workspaceName = workspaceName,
        steps = if (steps.any { it.badge.isNotEmpty() }) steps.filter { it.kind != LiveStepKind.PROGRESS } else steps,
        rawLineCount = rawNonBlank
    )
}

private fun normalizeAgentToolLabel(agentTool: String, executorType: String): String {
    return when (agentTool.lowercase().trim()) {
        "antigravity", "agy" -> "Antigravity"
        "claude", "claude-code" -> "Claude Code"
        "codex" -> "Codex"
        "muse", "muse-code" -> "Muse Code"
        "omp" -> "OMP"
        "shell" -> "终端执行"
        else -> when (executorType.lowercase().trim()) {
            "computer_use" -> "视觉控屏"
            "desktop" -> "桌面客户端"
            "shell" -> "终端执行"
            else -> "Agent"
        }
    }
}

private fun cleanInlineMarkdown(input: String): String {
    return input
        .replace(Regex("^#{1,6}\\s+"), "")
        .replace(Regex("^[-*•]\\s+"), "")
        .replace(Regex("\\s+"), " ")
        .trim()
}

@Composable
private fun LivePulseDot(
    color: Color = VisorColors.Primary,
    active: Boolean = true,
    sizeDp: Int = 8
) {
    if (!active) {
        Box(
            modifier = Modifier
                .size(sizeDp.dp)
                .clip(CircleShape)
                .background(color)
        )
        return
    }
    val transition = rememberInfiniteTransition(label = "live_pulse")
    val haloAlpha by transition.animateFloat(
        initialValue = 0.42f,
        targetValue = 0.08f,
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 1250, easing = FastOutSlowInEasing),
            repeatMode = RepeatMode.Reverse
        ),
        label = "pulse_alpha"
    )
    Box(
        modifier = Modifier.size((sizeDp + 6).dp),
        contentAlignment = Alignment.Center
    ) {
        Box(
            modifier = Modifier
                .size((sizeDp + 6).dp)
                .clip(CircleShape)
                .background(color.copy(alpha = haloAlpha))
        )
        Box(
            modifier = Modifier
                .size(sizeDp.dp)
                .clip(CircleShape)
                .background(color)
        )
    }
}

@Composable
private fun SubtleShimmerBar(modifier: Modifier = Modifier) {
    val transition = rememberInfiniteTransition(label = "stream_shimmer")
    val phase by transition.animateFloat(
        initialValue = 0f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 1900, easing = LinearEasing),
            repeatMode = RepeatMode.Restart
        ),
        label = "shimmer_phase"
    )
    val start = (phase - 0.35f).coerceIn(0f, 1f)
    val mid = phase.coerceIn(0f, 1f)
    val end = (phase + 0.35f).coerceIn(0f, 1f)
    val primary = VisorColors.Primary
    val track = VisorColors.CardBorder.copy(alpha = 0.55f)
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(1.5.dp)
            .background(
                Brush.horizontalGradient(
                    colorStops = arrayOf(
                        0f to track,
                        start to track,
                        mid to primary.copy(alpha = 0.72f),
                        end to track,
                        1f to track
                    )
                )
            )
    )
}

/**
 * Compact Antigravity-desktop-style live activity panel embedded inside DispatchScreen's CalmTaskCard.
 * Always prioritizes the newest meaningful progress step so long setup lines never hide live progress.
 */
@Composable
fun AntigravityLivePreviewCard(
    liveLog: String,
    agentTool: String = "",
    executorType: String = "",
    modifier: Modifier = Modifier,
    showToolLabel: Boolean = true,
    showWorkspace: Boolean = true,
    updatedAt: Long = 0,
    warning: String = ""
) {
    val parsed = remember(liveLog, agentTool, executorType) {
        parseLiveExecutionStream(liveLog, agentTool, executorType)
    }
    val streaming = warning.isBlank()
    val shape = RoundedCornerShape(12.dp)
    val latestStep = parsed.steps.lastOrNull()
    val previousStep = if (parsed.steps.size >= 2) parsed.steps[parsed.steps.size - 2] else null

    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .background(VisorColors.CanvasBg)
            .border(0.7.dp, VisorColors.Primary.copy(alpha = 0.24f), shape)
    ) {
        // Header: Breathing live dot + Tool label + Workspace chip + Update time
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 11.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            LivePulseDot(color = if (streaming) VisorColors.Primary else VisorColors.Coral, active = streaming, sizeDp = 7)
            if (showToolLabel) {
                Text(
                    text = parsed.toolLabel,
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary
                )
            }
            Text(
                text = (if (showToolLabel) "· " else "") + if (streaming) "执行动态" else "上次进度",
                fontSize = 11.sp,
                fontWeight = FontWeight.Medium,
                color = VisorColors.Primary
            )
            Spacer(Modifier.weight(1f))
            if (updatedAt <= 0 && showWorkspace && parsed.workspaceName.isNotBlank()) {
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(6.dp))
                        .background(VisorColors.CardBg)
                        .border(0.5.dp, VisorColors.CardBorder, RoundedCornerShape(6.dp))
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(3.dp)
                ) {
                    Icon(
                        imageVector = Icons.Default.FolderOpen,
                        contentDescription = null,
                        tint = VisorColors.TextMuted,
                        modifier = Modifier.size(10.dp)
                    )
                    Text(
                        text = parsed.workspaceName,
                        fontSize = 10.sp,
                        fontWeight = FontWeight.Medium,
                        color = VisorColors.TextSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                }
            }
            if (updatedAt > 0) ProgressTime(updatedAt)
        }

        if (streaming) SubtleShimmerBar() else ProgressWarning(warning)

        // Step Timeline Body (previous event + highlighted latest step)
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 11.dp, vertical = 9.dp),
            verticalArrangement = Arrangement.spacedBy(0.dp)
        ) {
            if (previousStep != null) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(IntrinsicSize.Min),
                    verticalAlignment = Alignment.Top
                ) {
                    // Left timeline rail: event marker + vertical connector
                    Column(
                        horizontalAlignment = Alignment.CenterHorizontally,
                        modifier = Modifier
                            .width(16.dp)
                            .fillMaxHeight()
                    ) {
                        Spacer(Modifier.height(2.dp))
                        StepMarker(previousStep.kind, false)
                        Box(
                            modifier = Modifier
                                .width(1.2.dp)
                                .weight(1f)
                                .padding(vertical = 2.dp)
                                .background(VisorColors.CardBorder)
                        )
                    }
                    Spacer(Modifier.width(8.dp))
                    VisorInlineMarkdownText(
                        text = previousStep.text,
                        fontSize = 11.5.sp,
                        lineHeight = 16.sp,
                        color = if (previousStep.kind == LiveStepKind.ERROR) VisorColors.Coral else VisorColors.TextMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        isStreaming = false,
                        modifier = Modifier
                            .weight(1f)
                            .padding(bottom = 7.dp)
                    )
                }
            }

            if (latestStep != null) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Top
                ) {
                    Box(
                        modifier = Modifier
                            .width(16.dp)
                            .padding(top = 3.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        StepMarker(latestStep.kind, streaming)
                    }
                    Spacer(Modifier.width(8.dp))
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(3.dp)
                    ) {
                        if (latestStep.badge.isNotBlank()) {
                            Text(
                                text = latestStep.badge,
                                fontSize = 10.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.Primary,
                                modifier = Modifier
                                    .clip(RoundedCornerShape(5.dp))
                                    .background(VisorColors.PrimarySoft)
                                    .padding(horizontal = 6.dp, vertical = 1.dp)
                            )
                        }
                        VisorInlineMarkdownText(
                            text = latestStep.text,
                            fontSize = 12.5.sp,
                            lineHeight = 18.sp,
                            color = if (latestStep.kind == LiveStepKind.ERROR) VisorColors.Coral else VisorColors.TextPrimary,
                            maxLines = 3,
                            overflow = TextOverflow.Ellipsis,
                            isStreaming = streaming && latestStep.kind in setOf(LiveStepKind.ACTION, LiveStepKind.PROGRESS)
                        )
                    }
                }
            } else {
                // Waiting for first meaningful agent output (clean, zero raw path dump)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Box(
                        modifier = Modifier.width(16.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        LivePulseDot(color = VisorColors.Primary, active = streaming, sizeDp = 6)
                    }
                    Spacer(Modifier.width(8.dp))
                    val waitingText = if (streaming) "等待电脑上报执行进度…" else "暂无更多进度"
                    Text(
                        text = waitingText,
                        fontSize = 12.sp,
                        lineHeight = 17.5.sp,
                        color = VisorColors.TextSecondary,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f)
                    )
                }
            }
        }
    }
}

/**
 * Full Antigravity-desktop-style live execution panel for TaskDetailBottomSheet and ThreadScreen.
 * Defaults to a clean vertical step timeline ("进度") with a 1-tap toggle to raw monospace output ("日志").
 */
@Composable
fun AntigravityLiveDetailPanel(
    liveLog: String,
    isRunning: Boolean,
    agentTool: String = "",
    executorType: String = "",
    maxContentHeightDp: Int = 240,
    rawLog: String = liveLog,
    updatedAt: Long = 0,
    warning: String = "",
    warningReason: String = "",
    modifier: Modifier = Modifier
) {
    val parsed = remember(liveLog, agentTool, executorType) {
        parseLiveExecutionStream(liveLog, agentTool, executorType)
    }
    val streaming = isRunning && warning.isBlank()
    var showRawLog by remember { mutableStateOf(false) }
    val progressScroll = rememberScrollState()
    val logScroll = rememberScrollState()
    val scrollState = if (showRawLog) logScroll else progressScroll

    LaunchedEffect(scrollState) {
        var previousMax: Int? = null
        androidx.compose.runtime.snapshotFlow { scrollState.maxValue }.collect { max ->
            if (max != Int.MAX_VALUE) {
                val previous = previousMax
                if (previous == null && scrollState.value == 0 || previous != null && previous - scrollState.value <= 48) {
                    scrollState.scrollTo(max)
                }
                previousMax = max
            }
        }
    }

    val shape = RoundedCornerShape(14.dp)
    val borderColor = if (isRunning) VisorColors.Primary.copy(alpha = 0.35f) else VisorColors.CardBorder

    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(shape)
            .background(VisorColors.CanvasBg)
            .border(if (isRunning) 0.85.dp else 0.6.dp, borderColor, shape)
    ) {
        // Header bar with status, workspace badge, and 进度 / 日志 toggle
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 13.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(7.dp)
        ) {
            LivePulseDot(
                color = if (streaming) VisorColors.Primary else VisorColors.TextMuted,
                active = streaming,
                sizeDp = 7
            )
            Column(modifier = Modifier.weight(1f)) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp)
                ) {
                    Text(
                        text = parsed.toolLabel + when {
                            streaming -> " · 执行中"
                            isRunning -> " · 上次进度"
                            else -> " · 执行轨迹"
                        },
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = if (isRunning) VisorColors.Primary else VisorColors.TextPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                    if (parsed.workspaceName.isNotBlank()) {
                        Text(
                            text = parsed.workspaceName,
                            fontSize = 10.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.TextSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier
                                .clip(RoundedCornerShape(5.dp))
                                .background(VisorColors.CardBg)
                                .border(0.5.dp, VisorColors.CardBorder, RoundedCornerShape(5.dp))
                                .padding(horizontal = 5.dp, vertical = 1.dp)
                        )
                    }
                }
                if (isRunning && updatedAt > 0) ProgressTime(updatedAt)
            }

            // Segmented mini toggle: 进度 vs 日志
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .background(VisorColors.SurfaceMuted)
                    .padding(2.dp),
                horizontalArrangement = Arrangement.spacedBy(2.dp)
            ) {
                StreamModeChip(
                    label = "进度",
                    selected = !showRawLog,
                    onClick = { showRawLog = false }
                )
                StreamModeChip(
                    label = "日志",
                    selected = showRawLog,
                    icon = Icons.Default.Terminal,
                    onClick = { showRawLog = true }
                )
            }
        }

        if (warning.isNotBlank()) {
            ProgressWarning(warning, warningReason)
        } else if (streaming) {
            SubtleShimmerBar()
        } else {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(0.6.dp)
                    .background(VisorColors.CardBorder)
            )
        }

        if (showRawLog) {
            // Raw terminal view for power debugging (opt-in via toggle)
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(10.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(VisorColors.TerminalBg)
                    .heightIn(min = 64.dp, max = maxContentHeightDp.dp)
                    .verticalScroll(scrollState)
                    .padding(10.dp)
            ) {
                Text(
                    text = rawLog.trim().ifBlank { if (streaming) "等待电脑输出日志…" else "暂无日志" },
                    color = VisorColors.TerminalText,
                    fontFamily = FontFamily.Monospace,
                    fontSize = 11.sp,
                    lineHeight = 16.sp
                )
            }
        } else {
            // Antigravity Desktop-style structured step timeline
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 60.dp, max = maxContentHeightDp.dp)
                    .verticalScroll(scrollState)
                    .padding(horizontal = 13.dp, vertical = 11.dp),
                verticalArrangement = Arrangement.spacedBy(0.dp)
            ) {
                if (parsed.steps.isEmpty()) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        LivePulseDot(color = VisorColors.Primary, active = streaming, sizeDp = 6)
                        Text(
                            text = if (streaming) "等待电脑上报执行进度…" else "暂无步骤，可切换到日志查看",
                            fontSize = 12.5.sp,
                            lineHeight = 18.sp,
                            color = VisorColors.TextSecondary
                        )
                    }
                } else {
                    parsed.steps.forEachIndexed { idx, step ->
                        val isLast = idx == parsed.steps.lastIndex
                        val isActiveStep = isLast && streaming && step.kind != LiveStepKind.DONE && step.kind != LiveStepKind.ERROR
                        TimelineStepRow(
                            step = step,
                            isLast = isLast,
                            isActive = isActiveStep
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun StreamModeChip(
    label: String,
    selected: Boolean,
    icon: androidx.compose.ui.graphics.vector.ImageVector? = null,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(6.dp))
            .background(if (selected) VisorColors.CardBg else Color.Transparent)
            .clickable(onClick = onClick)
            .padding(horizontal = 7.dp, vertical = 3.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(3.dp)
    ) {
        if (icon != null) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = if (selected) VisorColors.Primary else VisorColors.TextMuted,
                modifier = Modifier.size(11.dp)
            )
        }
        Text(
            text = label,
            fontSize = 10.5.sp,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            color = if (selected) VisorColors.TextPrimary else VisorColors.TextMuted
        )
    }
}

@Composable
private fun ProgressWarning(warning: String, reason: String = "") {
    Column(
        modifier = Modifier.fillMaxWidth().background(VisorColors.CoralSoft)
            .padding(horizontal = 12.dp, vertical = 8.dp)
    ) {
        Text(warning, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Coral)
        if (reason.isNotBlank() && reason != warning) {
            Text(reason, fontSize = 12.sp, lineHeight = 17.sp, color = VisorColors.TextSecondary)
        }
    }
}

@Composable
private fun ProgressTime(updatedAt: Long) {
    val label = remember(updatedAt) {
        val date = updatedAt * 1000
        val pattern = if (android.text.format.DateUtils.isToday(date)) "HH:mm:ss" else "MM-dd HH:mm"
        java.text.SimpleDateFormat(pattern, java.util.Locale.getDefault()).format(java.util.Date(date))
    }
    Text("更新于 $label", fontSize = 10.sp, color = VisorColors.TextSecondary, maxLines = 1)
}

@Composable
private fun StepMarker(kind: LiveStepKind, active: Boolean) {
    when (kind) {
        LiveStepKind.DONE -> Icon(Icons.Default.Check, "已完成", tint = VisorColors.Emerald, modifier = Modifier.size(14.dp))
        LiveStepKind.ERROR -> Icon(Icons.Default.Close, "异常", tint = VisorColors.Coral, modifier = Modifier.size(14.dp))
        else -> LivePulseDot(if (active) VisorColors.Primary else VisorColors.TextMuted, active, if (active) 7 else 5)
    }
}

@Composable
private fun TimelineStepRow(
    step: LiveActivityStep,
    isLast: Boolean,
    isActive: Boolean
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(IntrinsicSize.Min),
        verticalAlignment = Alignment.Top
    ) {
        // Left timeline indicator & connector rail
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier
                .width(18.dp)
                .fillMaxHeight()
        ) {
            Spacer(Modifier.height(if (isActive) 8.dp else 3.dp))
            StepMarker(step.kind, isActive)
            if (!isLast) {
                Box(
                    modifier = Modifier
                        .width(1.2.dp)
                        .weight(1f)
                        .padding(vertical = 3.dp)
                        .background(VisorColors.CardBorder)
                )
            }
        }

        Spacer(Modifier.width(9.dp))

        // Right step content (latest running step gets a subtle Antigravity focus card)
        val contentMod = if (isActive) {
            Modifier
                .weight(1f)
                .clip(RoundedCornerShape(10.dp))
                .background(VisorColors.CardBg)
                .border(0.7.dp, VisorColors.Primary.copy(alpha = 0.25f), RoundedCornerShape(10.dp))
                .padding(horizontal = 10.dp, vertical = 8.dp)
        } else {
            Modifier
                .weight(1f)
                .padding(bottom = if (isLast) 2.dp else 10.dp)
        }

        Column(
            modifier = contentMod,
            verticalArrangement = Arrangement.spacedBy(4.dp)
        ) {
            if (step.badge.isNotBlank()) {
                Text(
                    text = step.badge,
                    fontSize = 10.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = if (isActive) VisorColors.Primary else VisorColors.TextSecondary,
                    modifier = Modifier
                        .clip(RoundedCornerShape(5.dp))
                        .background(if (isActive) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                        .padding(horizontal = 6.dp, vertical = 1.dp)
                )
            }
            VisorInlineMarkdownText(
                text = step.text,
                fontSize = if (isActive) 12.5.sp else 12.sp,
                lineHeight = if (isActive) 18.5.sp else 17.5.sp,
                fontWeight = if (isActive) FontWeight.Medium else FontWeight.Normal,
                color = when {
                    step.kind == LiveStepKind.ERROR -> VisorColors.Coral
                    isActive -> VisorColors.TextPrimary
                    else -> VisorColors.TextSecondary
                },
                isStreaming = isActive,
                modifier = if (!isActive && !isLast) Modifier.alpha(0.9f) else Modifier
            )
        }
    }
}
