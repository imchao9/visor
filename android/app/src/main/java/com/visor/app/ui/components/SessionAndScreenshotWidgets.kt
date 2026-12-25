package com.visor.app.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.OpenInNew
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import com.visor.app.data.AttachmentPreviewTarget
import com.visor.app.data.RunDto
import com.visor.app.data.ScreenshotPolicyConfigDto
import com.visor.app.ui.theme.VisorColors

@Composable
fun SessionJumpPill(
    resolved: ResolvedTaskConversation,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    compact: Boolean = true
) {
    if (!resolved.available) return
    val isFuzzy = resolved.matchType == "fuzzy"
    val bgColor = if (isFuzzy) VisorColors.AmberSoft else VisorColors.PrimarySoft
    val fgColor = if (isFuzzy) VisorColors.Amber else VisorColors.Primary
    val borderColor = fgColor.copy(alpha = if (isFuzzy) 0.35f else 0.30f)
    val label = if (isFuzzy) {
        if (compact) "查看会话·模糊" else "跳转会话（模糊匹配）"
    } else if (compact) "查看会话" else "跳转会话"

    Row(
        modifier = modifier
            .clip(RoundedCornerShape(999.dp))
            .background(bgColor)
            .border(0.65.dp, borderColor, RoundedCornerShape(999.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = if (compact) 9.dp else 11.dp, vertical = if (compact) 4.dp else 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Icon(
            imageVector = Icons.AutoMirrored.Filled.OpenInNew,
            contentDescription = label,
            tint = fgColor,
            modifier = Modifier.size(if (compact) 11.5.dp else 13.dp)
        )
        Text(
            text = label,
            fontSize = if (compact) 11.sp else 12.sp,
            fontWeight = FontWeight.SemiBold,
            color = fgColor,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

@Composable
fun RunScreenshotsAdaptiveSection(
    run: RunDto,
    displayedResult: String = run.summary,
    displayedError: String = "",
    fallbackPolicy: ScreenshotPolicyConfigDto,
    resolveArtifactUrl: (String) -> String,
    taskId: String = "",
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit = {},
    modifier: Modifier = Modifier
) {
    val execType = run.executorType.ifBlank { "cli" }
    val effRule = run.screenshotPolicy ?: fallbackPolicy.rules[execType.lowercase()] ?: ScreenshotPolicyUiHelper.defaultConfig().rules[execType.lowercase()]
    val policyTag = ScreenshotPolicyUiHelper.formatExecutorPolicyTag(execType, effRule)

    val imgArts = run.artifacts.filter { art ->
        if (art.expired || (art.url.isBlank() && art.attachmentId.isBlank())) return@filter false
        val kind = AttachmentUiHelper.previewKindOf(art.name, art.mimeType)
        art.kind == "screenshot" || kind == "image"
    }
    val fileArts = run.artifacts.filter { art ->
        if (art.expired || (art.url.isBlank() && art.attachmentId.isBlank())) return@filter false
        val kind = AttachmentUiHelper.previewKindOf(art.name, art.mimeType)
        !(art.kind == "screenshot" || kind == "image")
    }
    val expiredCount = run.artifacts.count { it.expired }

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        val available = imgArts.size + fileArts.size
        if (available > 0) {
            Text("执行文件 $available", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
        }
        if (imgArts.isNotEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                imgArts.forEach { art ->
                    val target = AttachmentUiHelper.fromArtifact(art, taskId, run.subTaskId, run.nodeId)
                    Column(
                        modifier = Modifier
                            .width(156.dp)
                            .clip(RoundedCornerShape(10.dp))
                            .background(VisorColors.CanvasBg)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(10.dp))
                            .clickable { onOpenAttachment(target) }
                    ) {
                        AsyncImage(
                            model = resolveArtifactUrl(art.url),
                            contentDescription = art.name,
                            contentScale = ContentScale.Crop,
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(100.dp)
                        )
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(horizontal = 8.dp, vertical = 5.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceBetween
                        ) {
                            Text(
                                text = ScreenshotPolicyUiHelper.stageLabel(art),
                                fontSize = 10.5.sp,
                                fontWeight = FontWeight.Medium,
                                color = VisorColors.TextSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                    }
                }
            }
        }

        if (fileArts.isNotEmpty()) {
            fileArts.forEach { art ->
                val target = AttachmentUiHelper.fromArtifact(art, taskId, run.subTaskId, run.nodeId)
                RunFileArtifactCard(
                    art = art,
                    onClick = { onOpenAttachment(target) }
                )
            }
        }

        if (run.errorMessage.isNotBlank() && run.errorMessage.trim() != displayedError.trim()) {
            Text(
                text = "错误：${run.errorMessage}",
                fontSize = 11.5.sp,
                color = VisorColors.Coral,
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(8.dp))
                    .background(VisorColors.CoralSoft)
                    .padding(horizontal = 9.dp, vertical = 6.dp)
            )
        }
        if (run.resultText.isNotBlank() && run.resultText.trim() != displayedResult.trim()) {
            Text(
                text = run.resultText,
                fontSize = 12.sp,
                lineHeight = 17.sp,
                color = VisorColors.TextPrimary,
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(8.dp))
                    .background(VisorColors.CanvasBg)
                    .padding(horizontal = 9.dp, vertical = 7.dp)
            )
        }
        val paths = run.artifactPaths.filter { it.isNotBlank() }.distinct()
        if (paths.isNotEmpty()) {
            val expanded = remember(run.id) { mutableStateOf(false) }
            Text(
                text = "相关路径 ${paths.size} " + if (expanded.value) "↑" else "↓",
                fontSize = 13.sp,
                color = VisorColors.Primary,
                modifier = Modifier.clickable { expanded.value = !expanded.value }.padding(vertical = 8.dp)
            )
            if (expanded.value) {
                androidx.compose.foundation.text.selection.SelectionContainer {
                    Text(paths.joinToString("\n"), fontSize = 12.sp, lineHeight = 18.sp, color = VisorColors.TextSecondary)
                }
            }
        }

        if (imgArts.isEmpty() && fileArts.isEmpty() && (execType.equals("computer_use", ignoreCase = true) || expiredCount > 0)) {
            val reason = run.noScreenshotReason.ifBlank {
                ScreenshotPolicyUiHelper.describeNoScreenshotReason(execType, effRule, run.status, expiredCount)
            }
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .background(VisorColors.CanvasBg)
                    .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(10.dp))
                    .padding(horizontal = 11.dp, vertical = 9.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.SurfaceMuted)
                        .padding(horizontal = 8.dp, vertical = 2.dp)
                ) {
                    Text(
                        text = policyTag,
                        fontSize = 10.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.TextSecondary
                    )
                }
                Text(
                    text = reason,
                    fontSize = 11.5.sp,
                    lineHeight = 16.sp,
                    color = VisorColors.TextMuted
                )
            }
        } else if (expiredCount > 0) {
            Text(
                text = "另有 $expiredCount 份历史截图已超过保留期并自动清理",
                fontSize = 11.sp,
                color = VisorColors.TextMuted
            )
        }
    }
}
