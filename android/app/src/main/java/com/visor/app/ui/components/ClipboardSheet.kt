package com.visor.app.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.ContentCopy
import androidx.compose.material.icons.filled.ContentPaste
import androidx.compose.material.icons.filled.DeleteOutline
import androidx.compose.material.icons.filled.Download
import androidx.compose.material.icons.filled.LaptopMac
import androidx.compose.material.icons.filled.PhoneAndroid
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Sync
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import com.visor.app.data.ClipboardItemDto
import com.visor.app.ui.theme.VisorColors

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ClipboardSyncBottomSheet(
    items: List<ClipboardItemDto>,
    autoSyncEnabled: Boolean,
    loading: Boolean,
    resolveArtifactUrl: (String) -> String,
    onDismiss: () -> Unit,
    onToggleAutoSync: (Boolean) -> Unit,
    onPullMac: () -> Unit,
    onPushPhone: () -> Unit,
    onPushText: (String) -> Unit,
    onCopyToPhone: (ClipboardItemDto) -> Unit,
    onResyncToMac: (ClipboardItemDto) -> Unit,
    onSaveImage: (ClipboardItemDto) -> Unit,
    onDeleteItem: (String) -> Unit,
    onClearAll: () -> Unit,
    onRefresh: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxHeight = (LocalConfiguration.current.screenHeightDp * 0.84f).dp
    var draftText by remember { mutableStateOf("") }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = VisorColors.CardBg,
        dragHandle = null
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxHeight)
                .navigationBarsPadding()
                .imePadding()
        ) {
            // Header
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 16.dp, vertical = 14.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(VisorColors.PrimarySoft),
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = Icons.Default.ContentPaste,
                        contentDescription = null,
                        tint = VisorColors.Primary,
                        modifier = Modifier.size(18.dp)
                    )
                }
                Spacer(Modifier.width(10.dp))
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = "跨端剪贴板",
                        color = VisorColors.TextPrimary,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.SemiBold
                    )
                    Text(
                        text = "手机 ↔ 电脑 · 文本与截图双向同步",
                        color = VisorColors.TextMuted,
                        fontSize = 11.5.sp
                    )
                }
                IconButton(onClick = onRefresh, modifier = Modifier.size(32.dp)) {
                    Icon(
                        imageVector = Icons.Default.Refresh,
                        contentDescription = "刷新",
                        tint = VisorColors.TextSecondary,
                        modifier = Modifier.size(18.dp)
                    )
                }
                IconButton(onClick = onDismiss, modifier = Modifier.size(32.dp)) {
                    Icon(
                        imageVector = Icons.Default.Close,
                        contentDescription = "关闭",
                        tint = VisorColors.TextSecondary,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }

            // Auto-sync + quick actions bar
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.SurfaceMuted)
                    .padding(horizontal = 16.dp, vertical = 8.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text = "自动双向同步",
                        color = VisorColors.TextPrimary,
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Medium
                    )
                    Switch(
                        checked = autoSyncEnabled,
                        onCheckedChange = onToggleAutoSync,
                        colors = SwitchDefaults.colors(
                            checkedThumbColor = Color.White,
                            checkedTrackColor = VisorColors.Primary
                        )
                    )
                }
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                    ClipboardQuickChip(label = "拉电脑", accent = false, onClick = onPullMac)
                    ClipboardQuickChip(label = "推手机", accent = true, onClick = onPushPhone)
                    if (items.isNotEmpty()) {
                        TextButton(
                            onClick = onClearAll,
                            contentPadding = PaddingValues(horizontal = 8.dp, vertical = 2.dp)
                        ) {
                            Text("清空", fontSize = 12.sp, color = VisorColors.TextMuted)
                        }
                    }
                }
            }

            HorizontalDivider(color = VisorColors.CardBorder)

            // History list
            if (loading && items.isEmpty()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .padding(vertical = 36.dp),
                    contentAlignment = Alignment.Center
                ) {
                    CircularProgressIndicator(
                        color = VisorColors.Primary,
                        strokeWidth = 2.dp,
                        modifier = Modifier.size(24.dp)
                    )
                }
            } else if (items.isEmpty()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false)
                        .padding(horizontal = 24.dp, vertical = 32.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(
                        text = "暂无跨端剪贴记录\n在电脑或手机上复制文本/截图即可自动同步，也可点击上方「拉电脑 / 推手机」或在下方直接发送。",
                        color = VisorColors.TextMuted,
                        fontSize = 13.sp,
                        lineHeight = 19.sp
                    )
                }
            } else {
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false),
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    items(items, key = { it.id }) { item ->
                        ClipboardHistoryCard(
                            item = item,
                            resolveArtifactUrl = resolveArtifactUrl,
                            onCopyToPhone = { onCopyToPhone(item) },
                            onResyncToMac = { onResyncToMac(item) },
                            onSaveImage = { onSaveImage(item) },
                            onDelete = { onDeleteItem(item.id) }
                        )
                    }
                }
            }

            HorizontalDivider(color = VisorColors.CardBorder)

            // Bottom quick text push composer
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                OutlinedTextField(
                    value = draftText,
                    onValueChange = { draftText = it },
                    modifier = Modifier.weight(1f),
                    placeholder = { Text("输入文本直发到电脑剪贴板…", fontSize = 13.sp, color = VisorColors.TextMuted) },
                    minLines = 1,
                    maxLines = 3,
                    shape = RoundedCornerShape(14.dp),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(onSend = {
                        if (draftText.isNotBlank()) {
                            onPushText(draftText)
                            draftText = ""
                        }
                    }),
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = VisorColors.Primary,
                        unfocusedBorderColor = VisorColors.CardBorder,
                        focusedContainerColor = VisorColors.SurfaceMuted,
                        unfocusedContainerColor = VisorColors.SurfaceMuted
                    )
                )
                Box(
                    modifier = Modifier
                        .size(40.dp)
                        .clip(CircleShape)
                        .background(if (draftText.isNotBlank()) VisorColors.Primary else VisorColors.SurfaceMuted)
                        .clickable(enabled = draftText.isNotBlank()) {
                            onPushText(draftText)
                            draftText = ""
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = Icons.AutoMirrored.Filled.Send,
                        contentDescription = "发送",
                        tint = if (draftText.isNotBlank()) Color.White else VisorColors.TextMuted,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }
        }
    }
}

@Composable
private fun ClipboardQuickChip(
    label: String,
    accent: Boolean,
    onClick: () -> Unit
) {
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(if (accent) VisorColors.Primary else VisorColors.CardBg)
            .border(
                width = 1.dp,
                color = if (accent) VisorColors.Primary else VisorColors.CardBorder,
                shape = RoundedCornerShape(999.dp)
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 5.dp)
    ) {
        Text(
            text = label,
            color = if (accent) Color.White else VisorColors.TextPrimary,
            fontSize = 12.sp,
            fontWeight = FontWeight.Medium
        )
    }
}

@Composable
private fun ClipboardHistoryCard(
    item: ClipboardItemDto,
    resolveArtifactUrl: (String) -> String,
    onCopyToPhone: () -> Unit,
    onResyncToMac: () -> Unit,
    onSaveImage: () -> Unit,
    onDelete: () -> Unit
) {
    val isPhone = item.sourceDevice.equals("android", ignoreCase = true)
    val srcLabel = if (isPhone) item.sourceName.ifBlank { "手机" } else item.sourceName.ifBlank { "电脑" }
    val meta = if (item.kind == "image") {
        val dims = if (item.width > 0 && item.height > 0) "${item.width}×${item.height} · " else ""
        "$dims${formatClipBytes(item.sizeBytes)}"
    } else {
        "${item.text.length} 字"
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(VisorColors.SurfaceMuted)
            .border(1.dp, VisorColors.CardBorder, RoundedCornerShape(12.dp))
            .padding(11.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (isPhone) VisorColors.PrimarySoft else VisorColors.CardBg)
                        .padding(horizontal = 7.dp, vertical = 2.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(3.dp)
                ) {
                    Icon(
                        imageVector = if (isPhone) Icons.Default.PhoneAndroid else Icons.Default.LaptopMac,
                        contentDescription = null,
                        tint = if (isPhone) VisorColors.Primary else VisorColors.TextSecondary,
                        modifier = Modifier.size(12.dp)
                    )
                    Text(
                        text = srcLabel,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = if (isPhone) VisorColors.Primary else VisorColors.TextPrimary
                    )
                }
                Text(text = meta, fontSize = 11.sp, color = VisorColors.TextMuted)
            }
            Text(text = formatClipTimeAgo(item.createdAt), fontSize = 11.sp, color = VisorColors.TextMuted)
        }

        if (item.kind == "image" && item.imageUrl.isNotBlank()) {
            AsyncImage(
                model = resolveArtifactUrl(item.imageUrl),
                contentDescription = "剪贴板图片",
                contentScale = ContentScale.Fit,
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 90.dp, max = 180.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(VisorColors.CardBg)
                    .clickable(onClick = onCopyToPhone)
            )
        } else {
            Text(
                text = item.text.ifBlank { item.preview },
                color = VisorColors.TextPrimary,
                fontSize = 13.sp,
                lineHeight = 19.sp,
                maxLines = 4,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.clickable(onClick = onCopyToPhone)
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            ClipboardCardAction(
                icon = Icons.Default.ContentCopy,
                label = if (item.kind == "image") "复制图片" else "复制",
                onClick = onCopyToPhone
            )
            ClipboardCardAction(
                icon = Icons.Default.Sync,
                label = "推电脑",
                onClick = onResyncToMac
            )
            if (item.kind == "image") {
                ClipboardCardAction(
                    icon = Icons.Default.Download,
                    label = "存相册",
                    onClick = onSaveImage
                )
            }
            Spacer(Modifier.weight(1f))
            IconButton(onClick = onDelete, modifier = Modifier.size(28.dp)) {
                Icon(
                    imageVector = Icons.Default.DeleteOutline,
                    contentDescription = "删除",
                    tint = VisorColors.TextMuted,
                    modifier = Modifier.size(16.dp)
                )
            }
        }
    }
}

@Composable
private fun ClipboardCardAction(
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    label: String,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(8.dp))
            .background(VisorColors.CardBg)
            .border(1.dp, VisorColors.CardBorder, RoundedCornerShape(8.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 8.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Icon(imageVector = icon, contentDescription = null, tint = VisorColors.TextSecondary, modifier = Modifier.size(13.dp))
        Text(text = label, fontSize = 11.5.sp, color = VisorColors.TextPrimary)
    }
}

private fun formatClipBytes(bytes: Long): String = when {
    bytes < 1024L -> "$bytes B"
    bytes < 1024L * 1024L -> String.format("%.1f KB", bytes / 1024.0)
    else -> String.format("%.2f MB", bytes / (1024.0 * 1024.0))
}

private fun formatClipTimeAgo(unixSec: Long): String {
    if (unixSec <= 0L) return ""
    val diff = (System.currentTimeMillis() / 1000L - unixSec).coerceAtLeast(0L)
    return when {
        diff < 15L -> "刚刚"
        diff < 60L -> "${diff}秒前"
        diff < 3600L -> "${diff / 60L}分钟前"
        diff < 86400L -> "${diff / 3600L}小时前"
        else -> "${diff / 86400L}天前"
    }
}
