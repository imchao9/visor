package com.visor.app.v2.ui

import android.content.Intent
import android.provider.Settings
import com.visor.app.EdgePortal
import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.Send
import androidx.compose.material.icons.rounded.ContentCopy
import androidx.compose.material.icons.rounded.ContentPaste
import androidx.compose.material.icons.rounded.DeleteOutline
import androidx.compose.material.icons.rounded.Download
import androidx.compose.material.icons.rounded.FolderOpen
import androidx.compose.material.icons.rounded.PhotoLibrary
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.Share
import androidx.compose.material.icons.rounded.SwapVert
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.FileProvider
import com.visor.app.data.ClipboardItemDto
import com.visor.app.data.TransferItemDto
import com.visor.app.ui.components.GuardedSheetDragHandle
import com.visor.app.ui.components.createSheetContentNestedScrollConnection
import com.visor.app.ui.components.rememberSheetDismissGuard
import com.visor.app.v2.engine.ActiveTransferTask
import com.visor.app.v2.engine.VisorV2UiState
import java.io.File
import java.util.Locale

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TransferAndClipboardSheet(
    state: VisorV2UiState,
    initialTab: Int = 0,
    onDismiss: () -> Unit,
    onSheetVisibilityChanged: (Boolean) -> Unit,
    onRefreshTransfers: () -> Unit,
    onSendFiles: (List<Uri>) -> Unit,
    onDownloadAndSave: (TransferItemDto) -> Unit,
    onDownloadAndShare: (TransferItemDto, (File, String) -> Unit) -> Unit,
    onDeleteTransfer: (String) -> Unit,
    onRefreshClipboard: () -> Unit,
    onScreenshots: (Boolean) -> Unit,
    onToggleAutoClipboard: () -> Unit,
    onPushPhoneClipboard: (Boolean) -> Unit,
    onPushTextClipboard: (String, Boolean) -> Unit,
    onPullMacClipboard: () -> Unit,
    onCopyClipboardItem: (ClipboardItemDto) -> Unit,
    onPushClipboardItem: (ClipboardItemDto, Boolean) -> Unit,
    onDeleteClipboardItem: (String) -> Unit
) {
    val context = LocalContext.current
    val prefs = remember(context) { EdgePortal.prefs(context) }
    var portal by remember { mutableStateOf(prefs.getBoolean("portal", false) && Settings.canDrawOverlays(context)) }
    var gallery by remember { mutableStateOf(prefs.getBoolean("mac_gallery", false)) }
    val overlayPermission = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) {
        portal = EdgePortal.set(context, Settings.canDrawOverlays(context))
    }
    DisposableEffect(prefs) {
        val listener = android.content.SharedPreferences.OnSharedPreferenceChangeListener { _, key ->
            if (key == "portal") portal = prefs.getBoolean("portal", false)
        }
        prefs.registerOnSharedPreferenceChangeListener(listener)
        onDispose { prefs.unregisterOnSharedPreferenceChangeListener(listener) }
    }
    val focusManager = LocalFocusManager.current
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.85f).dp
    val scrollState = rememberScrollState()
    val dismissGuard = rememberSheetDismissGuard(dismissThreshold = 72.dp, scrollCooldownMs = 180L)
    val isAtTop: () -> Boolean = { scrollState.value <= 0 }
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { target -> dismissGuard.confirmSheetValueChange(target, isAtTop()) }
    )
    val contentNestedScroll = remember(dismissGuard, focusManager) {
        createSheetContentNestedScrollConnection(dismissGuard, isAtTop, focusManager)
    }

    var activeTab by remember { mutableIntStateOf(initialTab.coerceIn(0, 1)) }
    var clipDraft by remember { mutableStateOf("") }

    DisposableEffect(Unit) {
        onSheetVisibilityChanged(true)
        onDispose { onSheetVisibilityChanged(false) }
    }

    val mediaPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickMultipleVisualMedia(maxItems = 20)
    ) { uris ->
        if (uris.isNotEmpty()) {
            onSendFiles(uris)
        }
    }

    val documentPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.OpenMultipleDocuments()
    ) { uris ->
        if (uris.isNotEmpty()) {
            onSendFiles(uris)
        }
    }

    val openSystemShare: (File, String) -> Unit = remember(context) {
        { file, mime ->
            runCatching {
                val uri = FileProvider.getUriForFile(
                    context,
                    "${context.packageName}.fileprovider",
                    file
                )
                val shareIntent = Intent(Intent.ACTION_SEND).apply {
                    type = mime.ifBlank { "*/*" }
                    putExtra(Intent.EXTRA_STREAM, uri)
                    addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                }
                context.startActivity(Intent.createChooser(shareIntent, "打开或分享文件"))
            }
        }
    }

    val tc = state.transferClipboard
    val imagePermission = com.visor.app.data.imagePermission
    val permissionPrefs = remember { context.getSharedPreferences("visor_v2_ui", 0) }
    var granted by remember { mutableStateOf(context.checkSelfPermission(imagePermission) == android.content.pm.PackageManager.PERMISSION_GRANTED) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        granted = it
        onScreenshots(it)
    }
    val notifications = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    androidx.compose.runtime.LaunchedEffect(activeTab) {
        if (activeTab == 1 && tc.screenshots && !granted && !permissionPrefs.getBoolean("image_requested", false)) {
            permissionPrefs.edit().putBoolean("image_requested", true).apply()
            permission.launch(imagePermission)
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = HybridColors.ObsidianDrawer,
        scrimColor = Color(0x77000000),
        shape = RoundedCornerShape(topStart = 26.dp, topEnd = 26.dp),
        dragHandle = { GuardedSheetDragHandle(dismissGuard, isAtTop) }
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 18.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            // Header + 2-segment Obsidian Pill Switcher
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(13.dp))
                        .background(HybridColors.ObsidianSurface)
                        .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(13.dp))
                        .padding(3.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    SheetSegmentTab(
                        icon = Icons.Rounded.SwapVert,
                        label = "快传文件",
                        selected = activeTab == 0,
                        modifier = Modifier.weight(1f),
                        onClick = {
                            HybridHaptics.tick(context)
                            activeTab = 0
                            onRefreshTransfers()
                        }
                    )
                    SheetSegmentTab(
                        icon = Icons.Rounded.ContentPaste,
                        label = "跨端剪贴板",
                        selected = activeTab == 1,
                        modifier = Modifier.weight(1f),
                        onClick = {
                            HybridHaptics.tick(context)
                            activeTab = 1
                            onRefreshClipboard()
                        }
                    )
                }

                Spacer(modifier = Modifier.size(8.dp))

                Box(
                    modifier = Modifier
                        .size(38.dp)
                        .clip(RoundedCornerShape(11.dp))
                        .background(HybridColors.ObsidianSurface)
                        .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(11.dp))
                        .clickable {
                            HybridHaptics.tick(context)
                            if (activeTab == 0) onRefreshTransfers() else onRefreshClipboard()
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = Icons.Rounded.Refresh,
                        contentDescription = "刷新",
                        tint = HybridColors.MutedSilver,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }

            // Scrollable Body (shrinks cleanly when IME opens)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .nestedScroll(contentNestedScroll)
                    .verticalScroll(scrollState),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text("侧边隐形传送门\n轻点或左滑预览剪贴板 · 收发图文与文件", Modifier.weight(1f),
                        color = HybridColors.PureWhite, fontSize = 13.sp)
                    Switch(checked = portal, onCheckedChange = { enable ->
                        if (enable && !Settings.canDrawOverlays(context)) {
                            runCatching { overlayPermission.launch(Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION,
                                Uri.parse("package:${context.packageName}"))) }
                                .onFailure { android.widget.Toast.makeText(context, "请在系统设置允许悬浮窗", 0).show() }
                        } else portal = EdgePortal.set(context, enable)
                    })
                }
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text("Mac 发来的图片自动存入手机相册", Modifier.weight(1f),
                        color = HybridColors.PureWhite, fontSize = 13.sp)
                    Switch(checked = gallery, onCheckedChange = {
                        gallery = it
                        prefs.edit().putBoolean("mac_gallery", it).apply()
                    })
                }
                if (activeTab == 0) {
                    // Send Actions: Photo/Video Picker + Any File Picker
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp)
                    ) {
                        PrimaryActionCard(
                            icon = Icons.Rounded.PhotoLibrary,
                            title = "发图片 / 视频",
                            subtitle = "相册多选 · 最高 200MB",
                            accent = HybridColors.AmberSignal,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                HybridHaptics.click(context)
                                mediaPicker.launch(
                                    PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)
                                )
                            }
                        )
                        PrimaryActionCard(
                            icon = Icons.Rounded.FolderOpen,
                            title = "发任意文件",
                            subtitle = "文档 / 压缩包 / APK",
                            accent = HybridColors.LiveEmerald,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                HybridHaptics.click(context)
                                documentPicker.launch(arrayOf("*/*"))
                            }
                        )
                    }

                    Text(
                        text = "同局域网满速直传 · 5G 自动云中转 · 支持相册/微信直接「分享到灵镜」",
                        style = HybridTypography.TileLabel.copy(color = HybridColors.DimSlate, fontSize = 10.5.sp)
                    )

                    // Active in-flight transfers
                    val runningTasks = tc.activeTasks.filter { !it.done }
                    if (runningTasks.isNotEmpty()) {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            runningTasks.forEach { task ->
                                ActiveTaskCard(task = task)
                            }
                        }
                    }

                    // Transfer History List
                    if (tc.transfers.isEmpty()) {
                        EmptyObsidianCard(
                            title = if (tc.loadingTransfers) "正在同步快传记录…" else "暂无互传记录",
                            subtitle = "Mac 上拖入文件或访达右键「发送到手机」会实时显示在这里，点击可一键存相册。"
                        )
                    } else {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            tc.transfers.forEach { item ->
                                TransferItemRow(
                                    item = item,
                                    onSave = {
                                        HybridHaptics.click(context)
                                        onDownloadAndSave(item)
                                    },
                                    onShare = {
                                        HybridHaptics.tick(context)
                                        onDownloadAndShare(item, openSystemShare)
                                    },
                                    onDelete = {
                                        HybridHaptics.tick(context)
                                        onDeleteTransfer(item.id)
                                    }
                                )
                            }
                        }
                    }
                } else {
                    // Tab 2: Bidirectional Clipboard
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(13.dp))
                            .background(HybridColors.ObsidianSurface)
                            .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(13.dp))
                            .padding(horizontal = 13.dp, vertical = 9.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = "返回应用时自动同步剪贴板",
                                style = HybridTypography.SegmentLabel.copy(fontSize = 12.5.sp)
                            )
                            Text(
                                text = "已过滤系统敏感密码项 · 支持文本与截图",
                                style = HybridTypography.TileLabel.copy(color = HybridColors.DimSlate, fontSize = 10.5.sp)
                            )
                        }
                        Switch(
                            checked = tc.autoClipboardSync,
                            onCheckedChange = {
                                HybridHaptics.tick(context)
                                onToggleAutoClipboard()
                            },
                            colors = SwitchDefaults.colors(
                                checkedThumbColor = HybridColors.PureWhite,
                                checkedTrackColor = HybridColors.LiveEmerald,
                                uncheckedThumbColor = HybridColors.MutedSilver,
                                uncheckedTrackColor = HybridColors.ObsidianElevated
                            )
                        )
                    }

                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text("新截屏自动同步到 Mac", Modifier.weight(1f), style = HybridTypography.SegmentLabel)
                        Switch(checked = tc.screenshots && granted, onCheckedChange = {
                            if (it && !granted) permission.launch(imagePermission) else onScreenshots(it)
                        })
                    }
                    if (android.os.Build.VERSION.SDK_INT >= 33 &&
                        context.checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
                        androidx.compose.material3.TextButton(onClick = { notifications.launch(android.Manifest.permission.POST_NOTIFICATIONS) }) {
                            Text("允许后台接力通知")
                        }
                    }

                    // One-Tap Sync Pills
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        QuickPillButton(
                            label = "推手机 → Mac",
                            accent = true,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                HybridHaptics.click(context)
                                onPushPhoneClipboard(false)
                            }
                        )
                        QuickPillButton(
                            label = "推并 ⌘V 粘贴",
                            accent = false,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                HybridHaptics.click(context)
                                onPushPhoneClipboard(true)
                            }
                        )
                        QuickPillButton(
                            label = "拉 Mac → 手机",
                            accent = false,
                            modifier = Modifier.weight(1f),
                            onClick = {
                                HybridHaptics.click(context)
                                onPullMacClipboard()
                            }
                        )
                    }

                    // History list
                    if (tc.clipboardItems.isEmpty()) {
                        EmptyObsidianCard(
                            title = if (tc.loadingClipboard) "正在加载剪贴板…" else "暂无跨端剪贴板历史",
                            subtitle = "在 Mac 或手机复制文字/截图后，点击上方同步或直接互传。"
                        )
                    } else {
                        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                            tc.clipboardItems.forEach { item ->
                                ClipboardItemRow(
                                    item = item,
                                    onCopyToPhone = {
                                        HybridHaptics.tick(context)
                                        onCopyClipboardItem(item)
                                    },
                                    onPasteToMac = {
                                        HybridHaptics.click(context)
                                        onPushClipboardItem(item, true)
                                    },
                                    onDelete = {
                                        HybridHaptics.tick(context)
                                        onDeleteClipboardItem(item.id)
                                    }
                                )
                            }
                        }
                    }
                }

                Spacer(modifier = Modifier.height(4.dp))
            }

            // Fixed Bottom Text Composer ONLY on Clipboard Tab (protected by imePadding)
            if (activeTab == 1) {
                HorizontalDivider(color = HybridColors.HairlineBorder)
                val submitClip: () -> Unit = {
                    val trimmed = clipDraft.trim()
                    if (trimmed.isNotEmpty()) {
                        HybridHaptics.click(context)
                        onPushTextClipboard(trimmed, true)
                        clipDraft = ""
                        focusManager.clearFocus()
                    }
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(bottom = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(12.dp))
                            .background(HybridColors.ObsidianSurface)
                            .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(12.dp))
                            .padding(horizontal = 12.dp, vertical = 10.dp)
                    ) {
                        if (clipDraft.isEmpty()) {
                            Text(
                                text = "输入文本直接发到 Mac 并粘贴…",
                                style = HybridTypography.TileLabel.copy(color = HybridColors.DimSlate, fontSize = 12.5.sp)
                            )
                        }
                        BasicTextField(
                            value = clipDraft,
                            onValueChange = { clipDraft = it },
                            singleLine = true,
                            textStyle = HybridTypography.SegmentLabel.copy(fontSize = 13.sp),
                            cursorBrush = SolidColor(HybridColors.AmberSignal),
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = { submitClip() }),
                            modifier = Modifier.fillMaxWidth()
                        )
                    }
                    Box(
                        modifier = Modifier
                            .size(40.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(
                                if (clipDraft.isNotBlank()) HybridColors.AmberSignal else HybridColors.ObsidianElevated
                            )
                            .clickable(enabled = clipDraft.isNotBlank()) { submitClip() },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Rounded.Send,
                            contentDescription = "发送到 Mac",
                            tint = if (clipDraft.isNotBlank()) HybridColors.PureWhite else HybridColors.DimSlate,
                            modifier = Modifier.size(18.dp)
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SheetSegmentTab(
    icon: ImageVector,
    label: String,
    selected: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit
) {
    Row(
        modifier = modifier
            .clip(RoundedCornerShape(10.dp))
            .background(if (selected) HybridColors.ObsidianElevated else Color.Transparent)
            .then(
                if (selected) Modifier.border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(10.dp))
                else Modifier
            )
            .clickable(onClick = onClick)
            .padding(vertical = 9.dp),
        horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            tint = if (selected) HybridColors.PureWhite else HybridColors.MutedSilver,
            modifier = Modifier.size(15.dp)
        )
        Text(
            text = label,
            style = HybridTypography.SegmentLabel.copy(
                color = if (selected) HybridColors.PureWhite else HybridColors.MutedSilver,
                fontSize = 12.5.sp
            )
        )
    }
}

@Composable
private fun PrimaryActionCard(
    icon: ImageVector,
    title: String,
    subtitle: String,
    accent: Color,
    modifier: Modifier = Modifier,
    onClick: () -> Unit
) {
    Row(
        modifier = modifier
            .clip(RoundedCornerShape(14.dp))
            .background(HybridColors.ObsidianSurface)
            .border(1.dp, accent.copy(alpha = 0.42f), RoundedCornerShape(14.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Box(
            modifier = Modifier
                .size(34.dp)
                .clip(RoundedCornerShape(10.dp))
                .background(accent.copy(alpha = 0.16f)),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = accent,
                modifier = Modifier.size(18.dp)
            )
        }
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = title,
                style = HybridTypography.SegmentLabel.copy(fontSize = 12.5.sp),
                maxLines = 1
            )
            Text(
                text = subtitle,
                style = HybridTypography.TileLabel.copy(color = HybridColors.MutedSilver, fontSize = 10.sp),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
    }
}

@Composable
private fun ActiveTaskCard(task: ActiveTransferTask) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(HybridColors.ObsidianElevated)
            .border(1.dp, HybridColors.AmberSignal.copy(alpha = 0.45f), RoundedCornerShape(12.dp))
            .padding(horizontal = 12.dp, vertical = 9.dp),
        verticalArrangement = Arrangement.spacedBy(6.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            Text(
                text = task.filename.ifBlank { "正在传输…" },
                style = HybridTypography.SegmentLabel.copy(fontSize = 12.sp),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f)
            )
            Text(
                text = "${(task.progress * 100f).toInt().coerceIn(0, 100)}% ${task.channel}".trim(),
                style = HybridTypography.TelemetryMono.copy(color = HybridColors.AmberSignal, fontSize = 10.5.sp)
            )
        }
        LinearProgressIndicator(
            progress = { task.progress.coerceIn(0f, 1f) },
            modifier = Modifier
                .fillMaxWidth()
                .height(3.dp)
                .clip(CircleShape),
            color = HybridColors.AmberSignal,
            trackColor = HybridColors.HairlineBorder
        )
    }
}

@Composable
private fun TransferItemRow(
    item: TransferItemDto,
    onSave: () -> Unit,
    onShare: () -> Unit,
    onDelete: () -> Unit
) {
    val fromMac = item.direction == "mac_to_phone"
    val isMedia = item.mimeType.startsWith("image/") || item.mimeType.startsWith("video/")
    val badgeColor = if (fromMac) HybridColors.LiveEmerald else HybridColors.AmberSignal

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(13.dp))
            .background(HybridColors.ObsidianSurface)
            .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(13.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(badgeColor.copy(alpha = 0.16f))
                    .border(1.dp, badgeColor.copy(alpha = 0.4f), RoundedCornerShape(999.dp))
                    .padding(horizontal = 7.dp, vertical = 2.dp)
            ) {
                Text(
                    text = if (fromMac) "来自 Mac" else "发往 Mac",
                    style = HybridTypography.TelemetryMono.copy(color = badgeColor, fontSize = 9.5.sp)
                )
            }
            Text(
                text = item.filename.ifBlank { "未命名文件" },
                style = HybridTypography.SegmentLabel.copy(fontSize = 12.5.sp),
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f)
            )
        }

        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            val channelTag = when {
                item.lanPath.isNotBlank() && item.cloudReady -> "LAN/5G 就绪"
                item.lanPath.isNotBlank() -> "LAN 直传"
                item.cloudReady -> "5G 云端"
                else -> "已送达 Mac"
            }
            Text(
                text = "${formatTransferSize(item.sizeBytes)} · $channelTag · ${formatRelativeTime(item.createdAt)}",
                style = HybridTypography.TelemetryMono.copy(color = HybridColors.DimSlate, fontSize = 10.sp),
                maxLines = 1
            )

            Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                if (item.cloudReady || item.lanPath.isNotBlank()) {
                    CompactRowButton(
                        icon = Icons.Rounded.Download,
                        label = if (isMedia) "存相册" else "保存",
                        highlight = fromMac,
                        onClick = onSave
                    )
                    CompactRowButton(
                        icon = Icons.Rounded.Share,
                        label = "打开",
                        highlight = false,
                        onClick = onShare
                    )
                }
                Box(
                    modifier = Modifier
                        .size(26.dp)
                        .clip(RoundedCornerShape(7.dp))
                        .clickable(onClick = onDelete),
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = Icons.Rounded.DeleteOutline,
                        contentDescription = "删除",
                        tint = HybridColors.DimSlate,
                        modifier = Modifier.size(15.dp)
                    )
                }
            }
        }
    }
}

@Composable
private fun ClipboardItemRow(
    item: ClipboardItemDto,
    onCopyToPhone: () -> Unit,
    onPasteToMac: () -> Unit,
    onDelete: () -> Unit
) {
    val fromMac = item.sourceDevice == "mac"
    val badgeColor = if (fromMac) HybridColors.LiveEmerald else HybridColors.AmberSignal

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(13.dp))
            .background(HybridColors.ObsidianSurface)
            .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(13.dp))
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalArrangement = Arrangement.spacedBy(7.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(badgeColor.copy(alpha = 0.16f))
                        .padding(horizontal = 7.dp, vertical = 2.dp)
                ) {
                    Text(
                        text = if (fromMac) "Mac" else "手机",
                        style = HybridTypography.TelemetryMono.copy(color = badgeColor, fontSize = 9.5.sp)
                    )
                }
                Text(
                    text = formatRelativeTime(item.createdAt),
                    style = HybridTypography.TelemetryMono.copy(color = HybridColors.DimSlate, fontSize = 10.sp)
                )
            }
            Box(
                modifier = Modifier
                    .size(24.dp)
                    .clip(RoundedCornerShape(6.dp))
                    .clickable(onClick = onDelete),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = Icons.Rounded.DeleteOutline,
                    contentDescription = "删除",
                    tint = HybridColors.DimSlate,
                    modifier = Modifier.size(14.dp)
                )
            }
        }

        val displayText = if (item.kind == "image") {
            "🖼️ 剪贴板截图" + if (item.width > 0 && item.height > 0) " (${item.width}×${item.height})" else ""
        } else {
            item.text.ifBlank { item.preview }.trim().ifBlank { "(空内容)" }
        }

        Text(
            text = displayText,
            style = HybridTypography.SegmentLabel.copy(
                fontSize = 12.5.sp,
                fontWeight = FontWeight.Normal,
                color = HybridColors.PureWhite
            ),
            maxLines = 3,
            overflow = TextOverflow.Ellipsis
        )

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            CompactRowButton(
                icon = Icons.Rounded.ContentCopy,
                label = "复制到手机",
                highlight = fromMac,
                onClick = onCopyToPhone
            )
            CompactRowButton(
                icon = Icons.Rounded.ContentPaste,
                label = "发到 Mac 并粘贴",
                highlight = !fromMac,
                onClick = onPasteToMac
            )
        }
    }
}

@Composable
private fun QuickPillButton(
    label: String,
    accent: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit
) {
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(10.dp))
            .background(if (accent) HybridColors.AmberSignal.copy(alpha = 0.2f) else HybridColors.ObsidianElevated)
            .border(
                1.dp,
                if (accent) HybridColors.AmberSignal.copy(alpha = 0.55f) else HybridColors.HairlineBorder,
                RoundedCornerShape(10.dp)
            )
            .clickable(onClick = onClick)
            .padding(vertical = 8.dp, horizontal = 6.dp),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = label,
            style = HybridTypography.TileLabel.copy(
                color = if (accent) HybridColors.PureWhite else HybridColors.MutedSilver,
                fontWeight = FontWeight.Medium,
                fontSize = 11.sp
            ),
            maxLines = 1
        )
    }
}

@Composable
private fun CompactRowButton(
    icon: ImageVector,
    label: String,
    highlight: Boolean,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(8.dp))
            .background(if (highlight) HybridColors.ObsidianElevated else Color(0x66060708))
            .border(
                1.dp,
                if (highlight) HybridColors.HairlineStrong else HybridColors.HairlineBorder,
                RoundedCornerShape(8.dp)
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Icon(
            imageVector = icon,
            contentDescription = label,
            tint = if (highlight) HybridColors.PureWhite else HybridColors.MutedSilver,
            modifier = Modifier.size(13.dp)
        )
        Text(
            text = label,
            style = HybridTypography.TileLabel.copy(
                color = if (highlight) HybridColors.PureWhite else HybridColors.MutedSilver,
                fontSize = 10.5.sp
            )
        )
    }
}

@Composable
private fun EmptyObsidianCard(title: String, subtitle: String) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(HybridColors.ObsidianSurface)
            .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(14.dp))
            .padding(horizontal = 16.dp, vertical = 18.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Text(
            text = title,
            style = HybridTypography.SegmentLabel.copy(fontSize = 13.sp, color = HybridColors.MutedSilver)
        )
        Text(
            text = subtitle,
            style = HybridTypography.TileLabel.copy(color = HybridColors.DimSlate, fontSize = 11.sp)
        )
    }
}

private fun formatTransferSize(bytes: Long): String {
    if (bytes <= 0L) return "0 B"
    if (bytes < 1024L) return "$bytes B"
    if (bytes < 1024L * 1024L) return String.format(Locale.US, "%.1f KB", bytes / 1024.0)
    return String.format(Locale.US, "%.1f MB", bytes / (1024.0 * 1024.0))
}

private fun formatRelativeTime(ts: Long): String {
    if (ts <= 0L) return "刚刚"
    val ms = if (ts < 1_000_000_000_000L) ts * 1000L else ts
    val diffSec = ((System.currentTimeMillis() - ms) / 1000L).coerceAtLeast(0L)
    return when {
        diffSec < 60L -> "刚刚"
        diffSec < 3600L -> "${diffSec / 60L} 分钟前"
        diffSec < 86400L -> "${diffSec / 3600L} 小时前"
        else -> "${diffSec / 86400L} 天前"
    }
}
