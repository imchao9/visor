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
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.InsertDriveFile
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Code
import androidx.compose.material.icons.filled.Description
import androidx.compose.material.icons.filled.Image
import androidx.compose.material.icons.filled.PictureAsPdf
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import com.visor.app.data.ArtifactDto
import com.visor.app.data.AttachmentDto
import com.visor.app.data.AttachmentPreviewTarget
import com.visor.app.data.RemoteAttachmentRepository
import com.visor.app.data.ThreadMessageDto
import com.visor.app.ui.theme.VisorColors

object AttachmentUiHelper {

    fun previewKindOf(name: String, mimeType: String = "", explicitKind: String = ""): String {
        val norm = explicitKind.trim().lowercase()
        if (norm in setOf("markdown", "code", "text", "image", "pdf", "binary")) return norm
        return RemoteAttachmentRepository.inferPreviewKindLocal(name, mimeType)
    }

    fun badgeLabel(name: String, previewKind: String): String {
        val ext = name.substringBefore('?').substringAfterLast('.', "").uppercase()
        return when (previewKind) {
            "markdown" -> "MD"
            "pdf" -> "PDF"
            "image" -> if (ext in setOf("PNG", "JPG", "JPEG", "WEBP", "GIF")) ext else "IMG"
            "code" -> ext.takeIf { it.isNotBlank() && it.length <= 5 } ?: "CODE"
            "text" -> ext.takeIf { it.isNotBlank() && it.length <= 4 } ?: "TXT"
            else -> ext.takeIf { it.isNotBlank() && it.length <= 5 } ?: "FILE"
        }
    }

    fun typeLabel(previewKind: String, isTerminalSnap: Boolean = false): String = when {
        isTerminalSnap -> "终端快照"
        previewKind == "markdown" -> "Markdown 文档"
        previewKind == "code" -> "代码文件"
        previewKind == "text" -> "文本文件"
        previewKind == "image" -> "图片附件"
        previewKind == "pdf" -> "PDF 文档"
        else -> "文件附件"
    }

    fun iconFor(previewKind: String, isTerminalSnap: Boolean = false): ImageVector = when {
        isTerminalSnap -> Icons.Default.Terminal
        previewKind == "markdown" -> Icons.Default.Description
        previewKind == "code" -> Icons.Default.Code
        previewKind == "text" -> Icons.Default.Description
        previewKind == "image" -> Icons.Default.Image
        previewKind == "pdf" -> Icons.Default.PictureAsPdf
        else -> Icons.AutoMirrored.Filled.InsertDriveFile
    }

    @Composable
    fun accentFor(previewKind: String): Color = when (previewKind) {
        "markdown" -> VisorColors.Primary
        "code" -> VisorColors.Emerald
        "pdf" -> VisorColors.Coral
        "image" -> VisorColors.Primary
        "text" -> VisorColors.Amber
        else -> VisorColors.TextSecondary
    }

    fun formatSize(bytes: Long): String = when {
        bytes <= 0L -> ""
        bytes < 1024L -> "${bytes} B"
        bytes < 1024L * 1024L -> String.format("%.1f KB", bytes / 1024.0)
        else -> String.format("%.1f MB", bytes / (1024.0 * 1024.0))
    }

    fun fromAttachment(att: AttachmentDto, fallbackTaskId: String = "", fallbackSubTaskId: String = "", fallbackNodeId: String = ""): AttachmentPreviewTarget {
        val kind = previewKindOf(att.name, att.mimeType, att.previewKind)
        return AttachmentPreviewTarget(
            attachmentId = att.id,
            name = att.name.ifBlank { att.url.substringAfterLast('/').substringBefore('?') },
            mimeType = att.mimeType,
            sizeBytes = att.sizeBytes,
            url = att.url,
            previewKind = kind,
            taskId = att.taskId.ifBlank { fallbackTaskId },
            subTaskId = att.subTaskId.ifBlank { fallbackSubTaskId },
            nodeId = att.nodeId.ifBlank { fallbackNodeId }
        )
    }

    fun fromArtifact(
        art: ArtifactDto,
        taskId: String = "",
        subTaskId: String = "",
        nodeId: String = ""
    ): AttachmentPreviewTarget {
        val kind = when {
            art.kind == "screenshot" -> "image"
            art.kind == "terminal_snapshot" -> "text"
            else -> previewKindOf(art.name, art.mimeType)
        }
        return AttachmentPreviewTarget(
            attachmentId = art.attachmentId,
            name = art.name.ifBlank { art.url.substringAfterLast('/').substringBefore('?') },
            mimeType = art.mimeType,
            sizeBytes = art.sizeBytes,
            url = art.url,
            previewKind = kind,
            taskId = taskId,
            subTaskId = subTaskId,
            nodeId = nodeId
        )
    }

    fun fromThreadMessage(msg: ThreadMessageDto): AttachmentPreviewTarget? {
        if (msg.attachments.isNotEmpty()) {
            return fromAttachment(msg.attachments.first(), msg.taskId, msg.subTaskId, msg.nodeId)
        }
        if (msg.msgType == "artifact" && msg.content.contains("|")) {
            val name = msg.content.substringBefore("|").trim()
            val url = msg.content.substringAfter("|").trim()
            if (name.isBlank() && url.isBlank()) return null
            val effName = name.ifBlank { url.substringAfterLast('/').substringBefore('?') }
            return AttachmentPreviewTarget(
                attachmentId = msg.attachmentId,
                name = effName,
                url = url,
                previewKind = previewKindOf(effName),
                taskId = msg.taskId,
                subTaskId = msg.subTaskId,
                nodeId = msg.nodeId
            )
        }
        return null
    }
}

/**
 * Clickable attachment card used inside ThreadScreen & TaskDetailBottomSheet message bubbles.
 * Renders images as tappable rounded thumbnails and documents/code/PDF/binary as rich file cards.
 */
@Composable
fun AttachmentMessageCard(
    target: AttachmentPreviewTarget,
    isControllerBubble: Boolean,
    resolveArtifactUrl: (String) -> String,
    compact: Boolean = false,
    onClick: () -> Unit
) {
    val kind = AttachmentUiHelper.previewKindOf(target.name, target.mimeType, target.previewKind)
    val isTerminalSnap = target.name.contains("terminal_snapshot", ignoreCase = true)
    val primaryColor = if (isControllerBubble) VisorColors.InkButtonFg else VisorColors.TextPrimary
    val secondaryColor = if (isControllerBubble) VisorColors.InkButtonFg.copy(alpha = 0.72f) else VisorColors.TextSecondary
    val cardBg = if (isControllerBubble) VisorColors.InkButtonFg.copy(alpha = 0.12f) else VisorColors.SurfaceMuted
    val borderColor = if (isControllerBubble) VisorColors.InkButtonFg.copy(alpha = 0.2f) else VisorColors.CardBorder

    if (kind == "image" && target.url.isNotBlank()) {
        Column(
            modifier = Modifier
                .clip(RoundedCornerShape(10.dp))
                .clickable(onClick = onClick)
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Icon(
                    imageVector = Icons.Default.Image,
                    contentDescription = null,
                    tint = secondaryColor,
                    modifier = Modifier.size(14.dp)
                )
                Text(
                    text = target.name.ifBlank { "图片附件" },
                    color = primaryColor,
                    fontSize = if (compact) 11.5.sp else 12.5.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.widthIn(max = if (compact) 172.dp else 200.dp)
                )
            }
            Spacer(Modifier.height(6.dp))
            Box(
                modifier = Modifier
                    .width(if (compact) 196.dp else 224.dp)
                    .height(if (compact) 118.dp else 142.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(cardBg)
            ) {
                AsyncImage(
                    model = resolveArtifactUrl(target.url),
                    contentDescription = target.name,
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.matchParentSize()
                )
                Box(
                    modifier = Modifier
                        .align(Alignment.BottomEnd)
                        .padding(6.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color.Black.copy(alpha = 0.58f))
                        .padding(horizontal = 7.dp, vertical = 2.dp)
                ) {
                    val sz = AttachmentUiHelper.formatSize(target.sizeBytes)
                    Text(
                        text = if (sz.isNotBlank()) "点击查看 · $sz" else "点击查看",
                        color = Color.White,
                        fontSize = 9.5.sp,
                        fontWeight = FontWeight.Medium
                    )
                }
            }
        }
        return
    }

    val accent = if (isControllerBubble) VisorColors.InkButtonFg else AttachmentUiHelper.accentFor(kind)
    val badge = AttachmentUiHelper.badgeLabel(target.name, kind)
    val subLine = buildList {
        add(AttachmentUiHelper.typeLabel(kind, isTerminalSnap))
        val sz = AttachmentUiHelper.formatSize(target.sizeBytes)
        if (sz.isNotBlank()) add(sz)
        add("点击预览")
    }.joinToString(" · ")

    Row(
        modifier = Modifier
            .widthIn(min = 196.dp, max = 276.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(cardBg)
            .border(0.6.dp, borderColor, RoundedCornerShape(12.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = if (compact) 8.dp else 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Box(
            modifier = Modifier
                .size(if (compact) 34.dp else 38.dp)
                .clip(RoundedCornerShape(9.dp))
                .background(accent.copy(alpha = if (isControllerBubble) 0.16f else 0.12f)),
            contentAlignment = Alignment.Center
        ) {
            Column(horizontalAlignment = Alignment.CenterHorizontally) {
                Icon(
                    imageVector = AttachmentUiHelper.iconFor(kind, isTerminalSnap),
                    contentDescription = null,
                    tint = accent,
                    modifier = Modifier.size(if (compact) 15.dp else 17.dp)
                )
                Text(
                    text = badge,
                    fontSize = 8.sp,
                    fontWeight = FontWeight.Bold,
                    color = accent,
                    maxLines = 1
                )
            }
        }
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(2.dp)
        ) {
            Text(
                text = target.name.ifBlank { "附件文件" },
                fontSize = if (compact) 12.5.sp else 13.5.sp,
                fontWeight = FontWeight.SemiBold,
                color = primaryColor,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
            Text(
                text = subLine,
                fontSize = if (compact) 10.5.sp else 11.sp,
                color = secondaryColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
        Icon(
            imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
            contentDescription = "打开预览",
            tint = secondaryColor,
            modifier = Modifier.size(16.dp)
        )
    }
}

/**
 * Clickable horizontal strip of task/subtask attachments shown in TaskDetailBottomSheet and ThreadScreen.
 */
@Composable
fun SubTaskAttachmentsStrip(
    attachments: List<AttachmentDto>,
    taskId: String,
    subTaskId: String,
    nodeId: String,
    resolveArtifactUrl: (String) -> String,
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit,
    modifier: Modifier = Modifier
) {
    if (attachments.isEmpty()) return

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp)
    ) {
        Text(
            text = "任务附件 · ${attachments.size}",
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
            color = VisorColors.TextSecondary
        )
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            attachments.forEach { att ->
                val target = AttachmentUiHelper.fromAttachment(att, taskId, subTaskId, nodeId)
                val kind = target.previewKind
                if (kind == "image" && att.url.isNotBlank()) {
                    Column(
                        modifier = Modifier
                            .width(108.dp)
                            .clip(RoundedCornerShape(10.dp))
                            .background(VisorColors.CanvasBg)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(10.dp))
                            .clickable { onOpenAttachment(target) }
                    ) {
                        AsyncImage(
                            model = resolveArtifactUrl(att.url),
                            contentDescription = att.name,
                            contentScale = ContentScale.Crop,
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(68.dp)
                        )
                        Text(
                            text = att.name.ifBlank { "图片" },
                            fontSize = 10.sp,
                            color = VisorColors.TextSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.padding(horizontal = 6.dp, vertical = 4.dp)
                        )
                    }
                } else {
                    val accent = AttachmentUiHelper.accentFor(kind)
                    Row(
                        modifier = Modifier
                            .widthIn(min = 148.dp, max = 230.dp)
                            .clip(RoundedCornerShape(10.dp))
                            .background(VisorColors.CanvasBg)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(10.dp))
                            .clickable { onOpenAttachment(target) }
                            .padding(horizontal = 10.dp, vertical = 8.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(30.dp)
                                .clip(RoundedCornerShape(8.dp))
                                .background(accent.copy(alpha = 0.12f)),
                            contentAlignment = Alignment.Center
                        ) {
                            Icon(
                                imageVector = AttachmentUiHelper.iconFor(kind),
                                contentDescription = null,
                                tint = accent,
                                modifier = Modifier.size(16.dp)
                            )
                        }
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = att.name.ifBlank { "文件" },
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.TextPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                            val sz = AttachmentUiHelper.formatSize(att.sizeBytes)
                            Text(
                                text = listOf(AttachmentUiHelper.badgeLabel(att.name, kind), sz)
                                    .filter { it.isNotBlank() }
                                    .joinToString(" · "),
                                fontSize = 10.sp,
                                color = VisorColors.TextMuted,
                                maxLines = 1
                            )
                        }
                    }
                }
            }
        }
    }
}

/**
 * Clickable file artifact row for Run history cards (Markdown, code, PDF, text, binary).
 */
@Composable
fun RunFileArtifactCard(
    art: ArtifactDto,
    onClick: () -> Unit,
    modifier: Modifier = Modifier
) {
    val isTermSnap = art.kind == "terminal_snapshot" || art.name.contains("terminal_snapshot", ignoreCase = true)
    val kind = if (isTermSnap) "text" else AttachmentUiHelper.previewKindOf(art.name, art.mimeType)
    val accent = AttachmentUiHelper.accentFor(kind)
    val sz = AttachmentUiHelper.formatSize(art.sizeBytes)
    val subtitle = buildList {
        if (isTermSnap) {
            add(if (art.stage == "error") "异常结束自动采集" else "结束态终端快照")
        } else {
            add(AttachmentUiHelper.typeLabel(kind))
        }
        if (sz.isNotBlank()) add(sz)
        add("点击预览")
    }.joinToString(" · ")

    Row(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(VisorColors.SurfaceMuted)
            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Box(
            modifier = Modifier
                .size(32.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(accent.copy(alpha = 0.12f)),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                imageVector = AttachmentUiHelper.iconFor(kind, isTermSnap),
                contentDescription = null,
                tint = accent,
                modifier = Modifier.size(16.dp)
            )
        }
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(1.dp)) {
            Text(
                text = art.name.ifBlank { if (isTermSnap) "terminal_snapshot.txt" else "产物文件" },
                fontSize = 12.5.sp,
                fontWeight = FontWeight.SemiBold,
                color = VisorColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            Text(
                text = subtitle,
                fontSize = 11.sp,
                color = VisorColors.TextSecondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
        Icon(
            imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
            contentDescription = "预览",
            tint = VisorColors.TextMuted,
            modifier = Modifier.size(17.dp)
        )
    }
}
