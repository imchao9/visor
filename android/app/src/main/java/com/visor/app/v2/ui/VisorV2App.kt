package com.visor.app.v2.ui

import android.Manifest
import android.app.Activity
import androidx.compose.ui.platform.LocalView
import com.visor.app.v2.engine.streamLandscape
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.SystemUpdate
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.visor.app.v2.engine.ResumeReconnectPolicy
import com.visor.app.v2.engine.ConnectionPhase
import com.visor.app.v2.engine.VisorV2ViewModel
import kotlinx.coroutines.delay

private enum class KeyboardPanel { Closed, System, Sky, Mac }

/**
 * Visor Root Shell: strictly 3 surfaces total.
 * 1. LaunchConnectScreen (instant Mac card)
 * 2. LiveCanvasScreen (100% fullscreen 4K + gestures + Skydive Liquid Glass edge glow)
 * 3. QuickControlDrawer (one-screen obsidian glass bottom sheet)
 */
@OptIn(androidx.compose.foundation.layout.ExperimentalLayoutApi::class)
@Composable
fun VisorV2App(
    activity: Activity,
    pip: Boolean, onPip: (() -> Unit)?,
    vm: VisorV2ViewModel,
    onImmersiveModeChange: (Boolean) -> Unit
) {
    val context = LocalContext.current
    val state by vm.state.collectAsState()
    val config = LocalConfiguration.current
    val view = LocalView.current
    val isLandscape = state.isLandscape
    var returningFromPip by remember { mutableStateOf(pip) }

    var drawerOpen by remember { mutableStateOf(false) }
    var transferSheetOpen by remember { mutableStateOf(false) }
    var transferSheetInitialTab by remember { mutableIntStateOf(0) }
    var keyboard by remember { mutableStateOf(KeyboardPanel.Closed) }
    val imeDockOpen = keyboard != KeyboardPanel.Closed
    var imeFocusSeq by remember { mutableLongStateOf(0L) }
    var lastImeDismissedAt by remember { mutableLongStateOf(0L) }
    fun openKeyboard(panel: KeyboardPanel) {
        drawerOpen = false
        keyboard = panel
        imeFocusSeq++
    }
    val guidePrefs = remember(context) {
        context.getSharedPreferences("visor_v2_ui", android.content.Context.MODE_PRIVATE)
    }
    var showGestureGuide by remember {
        mutableStateOf(!guidePrefs.getBoolean("gesture_guide_seen", false))
    }
    var dismissedOtaCode by remember { mutableIntStateOf(-1) }
    var lastAutoCheckAt by remember { mutableLongStateOf(System.currentTimeMillis()) }

    // Automatically re-check OTA when app returns to foreground (throttled to 10 min)
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) {
                val now = System.currentTimeMillis()
                if (now - lastAutoCheckAt >= 10 * 60 * 1000L) {
                    lastAutoCheckAt = now
                    vm.checkForUpdate(manual = false)
                }
            }
        }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }

    val micPermissionLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) {
            vm.startSkydiveVoice()
        }
    }

    val startSkydiveWithPermission: () -> Unit = remember(context, vm) {
        {
            val granted = ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.RECORD_AUDIO
            ) == PackageManager.PERMISSION_GRANTED
            if (granted) {
                vm.startSkydiveVoice()
            } else {
                micPermissionLauncher.launch(Manifest.permission.RECORD_AUDIO)
            }
        }
    }

    LaunchedEffect(config.orientation, view.display?.rotation, pip) {
        if (pip) {
            returningFromPip = true
            return@LaunchedEffect
        }
        // Keep the longer guard across recompositions during HyperOS expansion.
        delay(if (returningFromPip) 600L else 250L)
        val landscape = streamLandscape(
            activity.resources.configuration.orientation, view.display?.rotation,
            pip, vm.monitoring, activity.isInPictureInPictureMode
        ) ?: return@LaunchedEffect
        returningFromPip = false
        vm.onOrientationChanged(landscape)
    }

    val isLive = state.phase == ConnectionPhase.LIVE
    val desktop = ResumeReconnectPolicy.shouldStayInDesktopSurface(state.phase, state.activeNodeId)
    LaunchedEffect(desktop) { onImmersiveModeChange(desktop) }
    LaunchedEffect(isLive) {
        if (isLive) {
            HybridHaptics.connectSnap(context)
        } else {
            drawerOpen = false
            keyboard = KeyboardPanel.Closed
        }
    }

    // Smart 1-tap auto-keyboard ONLY when user intentionally taps inside a Mac text box (1.2s post-dismiss cooldown stops bounce!)
    LaunchedEffect(state.macTextFocusedSeq) {
        if (state.macTextFocusedSeq > 0L && isLive && state.autoKeyboard && !state.skydive.isListening) {
            val sinceDismiss = System.currentTimeMillis() - lastImeDismissedAt
            if (state.macTextFocused && !imeDockOpen && sinceDismiss >= 1200L) {
                openKeyboard(KeyboardPanel.System)
            }
        }
    }

    // Auto-clear brief whisper toast
    LaunchedEffect(state.toast) {
        if (!state.toast.isNullOrBlank()) {
            delay(2600L)
            vm.clearToast()
        }
    }

    VisorHybridTheme {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(HybridColors.PitchBlack)
        ) {
            Crossfade(
                targetState = desktop,
                animationSpec = tween(durationMillis = 260),
                label = "surface_transition"
            ) { live ->
                if (!live) {
                    if (pip) return@Crossfade
                    LaunchConnectScreen(
                        state = state,
                        onWake = vm::wake,
                        onConnectNode = { vm.connectToNode(it) },
                        onSelectNode = { vm.selectNode(it) },
                        onRefresh = { vm.refreshNodesAndAutoConnect(autoConnect = true) },
                        onBindWithCodeOrQr = { vm.bindWithCodeOrQr(it) },
                        onSaveServer = { url, key -> vm.updateServerConfig(url, key) },
                        onInstallOta = { vm.downloadAndInstallUpdate(context) },
                        onOpenTransferClipboard = {
                            transferSheetInitialTab = 0
                            transferSheetOpen = true
                        }
                    )
                } else {
                    LiveCanvasScreen(
                        pip = pip,
                        state = state,
                        gestures = vm.gestures,
                        showGestureGuide = showGestureGuide,
                        imeDockOpen = imeDockOpen,
                        imeSkydiveMode = keyboard == KeyboardPanel.Sky,
                        macOpen = keyboard == KeyboardPanel.Mac,
                        onOpenMac = { openKeyboard(KeyboardPanel.Mac) },
                        imeFocusSeq = imeFocusSeq,
                        onDismissGestureGuide = {
                            showGestureGuide = false
                            guidePrefs.edit().putBoolean("gesture_guide_seen", true).apply()
                        },
                        onSurfaceChanged = { vm.attachSurface(it) },
                        onOpenDrawer = {
                            keyboard = KeyboardPanel.Closed
                            drawerOpen = true
                        },
                        onOpenImeDock = { forSkydive ->
                            openKeyboard(if (forSkydive) KeyboardPanel.Sky else KeyboardPanel.System)
                        },
                        onCloseImeDock = {
                            keyboard = KeyboardPanel.Closed
                            lastImeDismissedAt = System.currentTimeMillis()
                        },
                        onToggleImeTarget = {
                            keyboard = if (keyboard == KeyboardPanel.Sky) KeyboardPanel.System else KeyboardPanel.Sky
                        },
                        onSendTextToMac = vm.gestures::onTextInput,
                        onSelectSky = vm::selectSky,
                        onSendTextToSkydive = vm::sendSkydiveText,
                        onSendKey = { vm.gestures.onKeyPress(it) },
                        onSendHotkey = { vm.gestures.onHotkey(it) },
                        onToggleMute = { vm.toggleAudioMute() },
                        onStartSkydiveVoice = startSkydiveWithPermission,
                        onCancelSky = vm::cancelSky,
                        onStopSkydiveVoice = { vm.stopSkydiveVoice() }
                    )
                }
            }

            if (pip) return@Box
            if (desktop && !isLive) {
                Surface(
                    modifier = Modifier.align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.statusBars.union(WindowInsets.displayCutout))
                        .padding(12.dp),
                    shape = RoundedCornerShape(50),
                    color = Color.Black.copy(alpha = 0.68f)
                ) {
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text("正在恢复连接…", color = Color.White, fontSize = 13.sp,
                            modifier = Modifier.padding(start = 16.dp))
                        Text("切换电脑", color = Color(0xFFFFA57C), fontSize = 13.sp,
                            modifier = Modifier.clickable(onClick = vm::disconnect).padding(14.dp))
                    }
                }
            }
            if (isLive && drawerOpen) {
                QuickControlDrawer(
                    onPip = onPip, onCurtain = vm::toggleCurtain,
                    state = state,
                    initialKeyboardOpen = false,
                    onDismiss = { drawerOpen = false },
                    onSelectMode = { vm.setMode(it) },
                    onToggleTouchMode = { vm.toggleTouchMode() },
                    onToggleFillScreen = { vm.toggleFillScreen() },
                    onToggleAutoKeyboard = { vm.toggleAutoKeyboard() },
                    onToggleHudOverlay = { vm.toggleHudOverlay() },
                    onTogglePortraitSplit = { vm.togglePortraitSplitMode() },
                    onSelectDisplayPreset = { vm.setDisplayPreset(it) },
                    onCycleDisplay = { vm.cycleDisplayPreset() },
                    onOpenKeyboard = { openKeyboard(KeyboardPanel.System) },
                    onOpenMac = { openKeyboard(KeyboardPanel.Mac) },
                    onWake = {
                        vm.gestures.wakeScreen()
                        openKeyboard(KeyboardPanel.Mac)
                    },
                    onTriggerSkydive = { drawerOpen = false; startSkydiveWithPermission() },
                    onSelectSky = vm::selectSky,
                    onSilentSky = { openKeyboard(KeyboardPanel.Sky) },
                    onToggleMute = { vm.toggleAudioMute() },
                    onDisconnect = { vm.disconnect() },
                    onShowGuide = { showGestureGuide = true },
                    onSendText = { vm.gestures.onTextInput(it) },
                    onSendKey = { vm.gestures.onKeyPress(it) },
                    onSendHotkey = { vm.gestures.onHotkey(it) },
                    onCheckUpdate = {
                        dismissedOtaCode = -1
                        vm.checkForUpdate(manual = true)
                    },
                    onInstallUpdate = { vm.downloadAndInstallUpdate(context) },
                    onUploadDiagnostics = { vm.uploadDiagnosticSnapshot() },
                    onOpenTransferClipboard = { tab ->
                        drawerOpen = false
                        keyboard = KeyboardPanel.Closed
                        transferSheetInitialTab = tab
                        transferSheetOpen = true
                    },
                    onSelectTargetFps = { fps -> vm.setTargetFps(fps) },
                    onSelectPhysicalDisplay = { idx, label -> vm.selectPhysicalDisplay(idx, label) }
                )
            }

            if (transferSheetOpen) {
                TransferAndClipboardSheet(
                    state = state,
                    initialTab = transferSheetInitialTab,
                    onDismiss = { transferSheetOpen = false },
                    onSheetVisibilityChanged = { visible -> vm.setTransferSheetOpen(visible) },
                    onRefreshTransfers = { vm.refreshTransfers() },
                    onSendFiles = { uris -> vm.sendFilesToMac(uris) },
                    onDownloadAndSave = { item -> vm.downloadAndSaveTransfer(item, saveToGallery = true) },
                    onDownloadAndShare = { item, cb -> vm.downloadAndShareTransfer(item, cb) },
                    onDeleteTransfer = { id -> vm.deleteTransfer(id) },
                    onRefreshClipboard = { vm.refreshClipboardHistory() },
                    onScreenshots = vm::updateScreenshots,
                    onToggleAutoClipboard = { vm.toggleAutoClipboardSync() },
                    onPushPhoneClipboard = { paste -> vm.pushPhoneClipboardToMac(alsoPaste = paste) },
                    onPushTextClipboard = { text, paste -> vm.pushTextToMacClipboard(text, alsoPaste = paste) },
                    onPullMacClipboard = { vm.pullMacClipboardToPhone(includeImage = true) },
                    onCopyClipboardItem = { item -> vm.copyClipboardItemToPhone(item) },
                    onPushClipboardItem = { item, paste -> vm.pushClipboardItemToMac(item, alsoPaste = paste) },
                    onDeleteClipboardItem = { id -> vm.deleteClipboardItem(id) }
                )
            }

            // Global unobtrusive OTA Auto-Update Banner (visible even while streaming live!)
            val otaRelease = state.ota.available
            val showOtaBanner = otaRelease != null &&
                (state.ota.downloading || otaRelease.versionCode != dismissedOtaCode) &&
                isLive &&
                !state.skydive.isListening
            AnimatedVisibility(
                visible = showOtaBanner,
                enter = fadeIn(tween(200)),
                exit = fadeOut(tween(200)),
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                    .padding(top = 12.dp, start = 16.dp, end = 16.dp)
            ) {
                if (otaRelease != null) {
                    Surface(
                        shape = RoundedCornerShape(16.dp),
                        color = HybridColors.ObsidianDrawer,
                        border = BorderStroke(1.dp, HybridColors.HairlineStrong),
                        modifier = Modifier.widthIn(max = 380.dp)
                    ) {
                        Column(
                            modifier = Modifier.padding(horizontal = 14.dp, vertical = 12.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                Icon(
                                    imageVector = Icons.Rounded.SystemUpdate,
                                    contentDescription = null,
                                    tint = HybridColors.LeicaRed,
                                    modifier = Modifier.size(18.dp)
                                )
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = if (state.ota.downloading) {
                                            "正在下载 v${otaRelease.versionName} · ${state.ota.progress}%"
                                        } else {
                                            "发现新版本 v${otaRelease.versionName}"
                                        },
                                        style = HybridTypography.SegmentLabel.copy(fontSize = 13.sp)
                                    )
                                    if (!state.ota.downloading && otaRelease.notes.isNotBlank()) {
                                        Text(
                                            text = otaRelease.notes,
                                            style = HybridTypography.TileLabel,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis
                                        )
                                    }
                                }
                                if (!state.ota.downloading) {
                                    Box(
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(999.dp))
                                            .background(HybridColors.PureWhite)
                                            .clickable {
                                                HybridHaptics.click(context)
                                                vm.downloadAndInstallUpdate(context)
                                            }
                                            .padding(horizontal = 12.dp, vertical = 6.dp)
                                    ) {
                                        Text(
                                            text = "立即更新",
                                            color = HybridColors.PitchBlack,
                                            fontSize = 12.sp,
                                            fontWeight = FontWeight.SemiBold
                                        )
                                    }
                                    Box(
                                        modifier = Modifier
                                            .size(26.dp)
                                            .clip(CircleShape)
                                            .clickable {
                                                HybridHaptics.tick(context)
                                                dismissedOtaCode = otaRelease.versionCode
                                            },
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Icon(
                                            imageVector = Icons.Rounded.Close,
                                            contentDescription = "稍后",
                                            tint = HybridColors.MutedSilver,
                                            modifier = Modifier.size(15.dp)
                                        )
                                    }
                                }
                            }
                            if (state.ota.downloading) {
                                LinearProgressIndicator(
                                    progress = { (state.ota.progress / 100f).coerceIn(0f, 1f) },
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(3.dp)
                                        .clip(CircleShape),
                                    color = HybridColors.LeicaRed,
                                    trackColor = HybridColors.HairlineBorder
                                )
                            }
                        }
                    }
                }
            }

            val tc = state.transferClipboard
            LaunchedEffect(tc.openTransfers) {
                if (tc.openTransfers) {
                    transferSheetInitialTab = 0
                    transferSheetOpen = true
                    vm.dismissHandoff()
                }
            }
            val web = tc.web
            val visible = !pip && !drawerOpen && !transferSheetOpen
            if (visible && (web != null || tc.file)) {
                Text(if (web == null) "Mac 发来文件 · 查看" else "Mac 发来网页 · 直接打开",
                    color = Color.White, style = HybridTypography.Whisper,
                    modifier = Modifier.align(Alignment.TopCenter)
                        .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                        .padding(top = if (isLive) 12.dp else 72.dp).clip(CircleShape).background(Color(0xF20E0F12))
                        .clickable {
                            vm.dismissHandoff()
                            if (web == null) vm.openTransfers()
                            else runCatching { context.startActivity(android.content.Intent(android.content.Intent.ACTION_VIEW, android.net.Uri.parse(web))) }
                        }.padding(horizontal = 18.dp, vertical = 12.dp))
            }
            if (visible && tc.paste && isLive && !imeDockOpen && !WindowInsets.isImeVisible) {
                Text("⌘V 贴到 Mac", color = Color(0xFFF7F6F3), style = HybridTypography.Whisper,
                    modifier = Modifier.align(Alignment.BottomCenter).windowInsetsPadding(WindowInsets.navigationBars)
                        .padding(bottom = if (isLandscape) 84.dp else 148.dp)
                        .clip(CircleShape).background(Color(0xED0E0F12))
                        .border(1.dp, Color(0xAAE85D2A), CircleShape)
                        .clickable { vm.dismissPaste(); vm.pushPhoneClipboardToMac(alsoPaste = true) }
                        .padding(horizontal = 18.dp, vertical = 10.dp))
            }

            // Top whisper toast (non-blocking, never overlaps bottom input)
            AnimatedVisibility(
                visible = !state.toast.isNullOrBlank() && web == null && !tc.file,
                enter = fadeIn(tween(150)),
                exit = fadeOut(tween(240)),
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                    .padding(top = if (isLive) 14.dp else 72.dp, start = 24.dp, end = 24.dp)
            ) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color(0xD90B0C0E))
                        .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(999.dp))
                        .padding(horizontal = 16.dp, vertical = 8.dp)
                ) {
                    Text(
                        text = state.toast.orEmpty(),
                        style = HybridTypography.Whisper
                    )
                }
            }
        }
    }
}
