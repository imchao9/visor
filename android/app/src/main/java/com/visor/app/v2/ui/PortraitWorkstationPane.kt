package com.visor.app.v2.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.VolumeOff
import androidx.compose.material.icons.automirrored.rounded.VolumeUp
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.GridView
import androidx.compose.material.icons.rounded.Keyboard
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.v2.engine.AppShortcutCatalog
import com.visor.app.v2.engine.GestureInputController
import com.visor.app.v2.engine.VisorV2UiState
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.hypot

/**
 * Jobs-Minimal Portrait "MacBook-in-Hand" Lower Deck:
 * - Quiet Obsidian Glass Magic Trackpad with:
 *   - Right-edge 16% one-handed inertial scroll strip (single-thumb silky scrolling + fling coast!)
 *   - Leica 3-step optical zoom capsule (1.0x / 1.8x / 2.5x) + ◀ ● ▶ split-pane jump + gimbal cursor-follow
 *   - Thumb-zone inline Copy / Paste / Select-All bar right after text selection
 * - Single clean 5-icon thumb dock: [✕ Close/Quit] [⊞ All Windows] [⌘ App Actions] [⌨ Keyboard] [🔴 Skydive].
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun PortraitWorkstationPane(
    state: VisorV2UiState,
    gestures: GestureInputController,
    videoViewportSize: IntSize,
    showSelectionBar: Boolean,
    onSelectionTriggered: () -> Unit,
    onDismissSelectionBar: () -> Unit,
    onZoomPresetChanged: (Float) -> Unit,
    onTrackpadDown: () -> Unit,
    onCursorActivity: () -> Unit,
    onActionFeedback: (String) -> Unit,
    onSendKey: (String) -> Unit,
    onSendHotkey: (String) -> Unit,
    onToggleMute: () -> Unit,
    onOpenImeDock: () -> Unit,
    onSilentSky: () -> Unit,
    onStopSky: () -> Unit,
    onStartSkydiveVoice: () -> Unit,
    onOpenDrawer: () -> Unit,
    modifier: Modifier = Modifier
) {
    val context = LocalContext.current
    val density = LocalDensity.current
    val scope = rememberCoroutineScope()
    val tapSlopPx = with(density) { 14.dp.toPx() }
    val profile = remember(state.frontAppBundleId, state.frontAppName) {
        AppShortcutCatalog.resolve(state.frontAppBundleId, state.frontAppName)
    }

    var trackpadSize by remember { mutableStateOf(IntSize.Zero) }
    var lastTapMs by remember { mutableLongStateOf(0L) }
    var shortcutSheetOpen by remember { mutableStateOf(false) }
    var edgeScrollingActive by remember { mutableStateOf(false) }
    var flingJob by remember { mutableStateOf<Job?>(null) }

    DisposableEffect(Unit) {
        onDispose { flingJob?.cancel() }
    }

    Box(
        modifier = modifier
            .fillMaxWidth()
            .background(Color(0xFF060708))
            .navigationBarsPadding()
            .windowInsetsPadding(WindowInsets.displayCutout.only(WindowInsetsSides.Horizontal))
            .padding(horizontal = 12.dp, vertical = 8.dp)
    ) {
        Column(
            modifier = Modifier.fillMaxSize(),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            // 1. Quiet, generous Obsidian Glass Magic Trackpad + right-edge 1-hand inertial scroll ruler
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f)
                    .clip(RoundedCornerShape(22.dp))
                    .background(HybridColors.ObsidianSurface)
                    .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(22.dp))
                    .onSizeChanged { trackpadSize = it }
                    .pointerInput(trackpadSize, videoViewportSize) {
                        val tw = trackpadSize.width.coerceAtLeast(1).toFloat()
                        val th = trackpadSize.height.coerceAtLeast(1).toFloat()

                        awaitEachGesture {
                            val firstDown = awaitFirstDown(requireUnconsumed = false)
                            onTrackpadDown()
                            flingJob?.cancel()
                            flingJob = null
                            if (shortcutSheetOpen) shortcutSheetOpen = false
                            val downPos = firstDown.position
                            val downTime = System.currentTimeMillis()
                            val startedInScrollEdge = downPos.x >= tw * 0.84f && downPos.y >= th * 0.16f
                            val isDoubleTapHold = !startedInScrollEdge && (downTime - lastTapMs) <= 260L

                            var maxPointers = 1
                            var totalMoved = 0f
                            var lastPos = downPos
                            var lastMoveMs = downTime
                            var scrollVelYPxPerMs = 0f
                            var dragStarted = false
                            var edgeScrollLocked = false

                            if (isDoubleTapHold) {
                                dragStarted = true
                                gestures.onDoubleTapHoldStart()
                                HybridHaptics.tick(context)
                            }

                            while (true) {
                                val ev = awaitPointerEvent()
                                val active = ev.changes.filter { it.pressed }
                                val count = active.size
                                if (count > maxPointers) maxPointers = count
                                if (count == 0) break

                                if (count == 1 && maxPointers == 1) {
                                    val ch = active.first()
                                    val nowMs = System.currentTimeMillis()
                                    val dt = (nowMs - lastMoveMs).coerceAtLeast(1L).toFloat()
                                    val d = ch.position - lastPos
                                    lastPos = ch.position
                                    lastMoveMs = nowMs
                                    totalMoved += hypot(d.x, d.y)

                                    if (ch.positionChanged()) {
                                        if (startedInScrollEdge && !dragStarted &&
                                            (edgeScrollLocked || (totalMoved > 6f && abs(d.y) >= abs(d.x) * 0.9f))
                                        ) {
                                            // Right-edge 16% strip -> single-thumb silky Mac scrolling!
                                            edgeScrollLocked = true
                                            edgeScrollingActive = true
                                            gestures.onTwoFingerScroll(0f, d.y * 1.45f)
                                            val instVy = (d.y * 1.45f) / dt
                                            scrollVelYPxPerMs = scrollVelYPxPerMs * 0.55f + instVy * 0.45f
                                        } else if (dragStarted) {
                                            gestures.onDoubleTapHoldMove(d.x, d.y, tw, th)
                                            if (videoViewportSize.width > 0 && videoViewportSize.height > 0) {
                                                gestures.followCursorIfZoomed(
                                                    videoViewportSize.width.toFloat(),
                                                    videoViewportSize.height.toFloat()
                                                )
                                            }
                                            onCursorActivity()
                                        } else if (totalMoved > 4f) {
                                            gestures.onSingleFingerDrag(d.x, d.y, tw, th)
                                            if (videoViewportSize.width > 0 && videoViewportSize.height > 0) {
                                                gestures.followCursorIfZoomed(
                                                    videoViewportSize.width.toFloat(),
                                                    videoViewportSize.height.toFloat()
                                                )
                                            }
                                            onCursorActivity()
                                        }
                                        ch.consume()
                                    }
                                } else if (count == 2) {
                                    if (dragStarted) {
                                        gestures.onDoubleTapHoldEnd()
                                        dragStarted = false
                                    }
                                    edgeScrollingActive = false
                                    val pan = ev.calculatePan()
                                    totalMoved += hypot(pan.x, pan.y)
                                    if (hypot(pan.x, pan.y) > 2f) {
                                        gestures.onTwoFingerScroll(pan.x, pan.y)
                                    }
                                    active.forEach { it.consume() }
                                }
                            }

                            edgeScrollingActive = false

                            // Launch smooth 60fps inertial fling coast after fast single-thumb flick on the right scroll strip!
                            if (edgeScrollLocked) {
                                val launchVy = scrollVelYPxPerMs.coerceIn(-4.5f, 4.5f)
                                if (abs(launchVy) > 0.28f) {
                                    flingJob = scope.launch {
                                        var v = launchVy
                                        while (abs(v) > 0.06f) {
                                            gestures.onTwoFingerScroll(0f, v * 16f)
                                            v *= 0.89f
                                            delay(16L)
                                        }
                                    }
                                }
                                return@awaitEachGesture
                            }

                            if (dragStarted) {
                                gestures.onDoubleTapHoldEnd()
                                onSelectionTriggered()
                                return@awaitEachGesture
                            }

                            val elapsed = System.currentTimeMillis() - downTime
                            if (totalMoved <= tapSlopPx && elapsed <= 320L) {
                                if (maxPointers == 1) {
                                    gestures.onSingleTap()
                                    lastTapMs = System.currentTimeMillis()
                                    onCursorActivity()
                                    HybridHaptics.tick(context)
                                } else if (maxPointers == 2) {
                                    gestures.onTwoFingerTap()
                                    onCursorActivity()
                                    HybridHaptics.click(context)
                                }
                            }
                        }
                    }
            ) {
                // Center optical dot + subtle right-edge Leica micro-tick ruler indicating the 1-hand scroll zone
                Canvas(modifier = Modifier.fillMaxSize()) {
                    drawCircle(
                        color = Color(0x1AFFFFFF),
                        radius = 2.dp.toPx(),
                        center = Offset(size.width / 2f, size.height / 2f)
                    )
                    val rulerX = size.width - 10.dp.toPx()
                    val topY = size.height * 0.28f
                    val botY = size.height * 0.78f
                    val ticks = 9
                    val tickColor = if (edgeScrollingActive) {
                        HybridColors.LeicaRed.copy(alpha = 0.75f)
                    } else {
                        Color(0x22FFFFFF)
                    }
                    for (i in 0..ticks) {
                        val y = topY + (botY - topY) * (i.toFloat() / ticks)
                        val w = if (i == ticks / 2) 7.dp.toPx() else 4.dp.toPx()
                        drawLine(
                            color = tickColor,
                            start = Offset(rulerX - w, y),
                            end = Offset(rulerX, y),
                            strokeWidth = 1.dp.toPx()
                        )
                    }
                }

                // Subtle top-left live app + Leica 3-step optical zoom pill (1.0x / 1.8x / 2.5x) + ◀ ● ▶ zone jump
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(7.dp)
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(5.dp)
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(5.dp)
                                    .clip(CircleShape)
                                    .background(HybridColors.LiveEmerald)
                            )
                            Text(
                                text = profile.displayName,
                                style = HybridTypography.TelemetryMono.copy(
                                    color = Color(0x77FFFFFF),
                                    fontSize = 10.sp
                                ),
                                maxLines = 1
                            )
                        }

                        // Leica-style 1-tap zoom cycle capsule: 1.0x -> 1.8x (Full reading) -> 2.5x -> 1.0x
                        val zoomed = state.zoomScale > 1.06f
                        val zoomLabel = String.format(java.util.Locale.US, "%.1f×", state.zoomScale)
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (zoomed) HybridColors.LeicaRedSoft else Color(0x26FFFFFF))
                                .border(
                                    0.75.dp,
                                    if (zoomed) HybridColors.LeicaRed.copy(alpha = 0.75f) else HybridColors.HairlineBorder,
                                    RoundedCornerShape(999.dp)
                                )
                                .clickable {
                                    HybridHaptics.tick(context)
                                    val vw = videoViewportSize.width.toFloat()
                                    val vh = videoViewportSize.height.toFloat()
                                    val next = gestures.cycleZoomPreset(vw, vh)
                                    onZoomPresetChanged(next)
                                    onActionFeedback(
                                        when {
                                            next >= 2.4f -> "2.5× 特写 · 光标自动跟焦"
                                            next >= 1.5f -> "1.8× 满屏阅读 · 光标自动跟焦"
                                            else -> "1.0× 全览"
                                        }
                                    )
                                }
                                .padding(horizontal = 8.dp, vertical = 3.dp)
                        ) {
                            Text(
                                text = zoomLabel,
                                style = HybridTypography.TelemetryMono.copy(
                                    color = HybridColors.PureWhite,
                                    fontSize = 10.sp
                                )
                            )
                        }

                        // Instant Left / Center / Right split-pane jump pills (visible ONLY while zoomed in!)
                        AnimatedVisibility(visible = zoomed, enter = fadeIn(), exit = fadeOut()) {
                            Row(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(Color(0x1EFFFFFF))
                                    .border(0.75.dp, HybridColors.HairlineBorder, RoundedCornerShape(999.dp))
                                    .padding(horizontal = 2.dp, vertical = 1.dp),
                                horizontalArrangement = Arrangement.spacedBy(2.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                listOf("◀" to -1, "●" to 0, "▶" to 1).forEach { (sym, zone) ->
                                    Text(
                                        text = sym,
                                        style = HybridTypography.TelemetryMono.copy(
                                            color = HybridColors.MutedSilver,
                                            fontSize = 9.5.sp
                                        ),
                                        modifier = Modifier
                                            .clip(CircleShape)
                                            .clickable {
                                                HybridHaptics.tick(context)
                                                gestures.panToZone(
                                                    zone,
                                                    videoViewportSize.width.toFloat(),
                                                    videoViewportSize.height.toFloat()
                                                )
                                            }
                                            .padding(horizontal = 6.dp, vertical = 2.dp)
                                    )
                                }
                            }
                        }
                    }
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Icon(
                            imageVector = if (state.audioMuted) Icons.AutoMirrored.Rounded.VolumeOff else Icons.AutoMirrored.Rounded.VolumeUp,
                            contentDescription = "声音开关",
                            tint = if (state.audioMuted) HybridColors.LeicaRed else Color(0x66FFFFFF),
                            modifier = Modifier
                                .size(17.dp)
                                .clickable {
                                    HybridHaptics.tick(context)
                                    onToggleMute()
                                }
                        )
                        Icon(
                            imageVector = Icons.Rounded.Tune,
                            contentDescription = "控制面板",
                            tint = Color(0x88FFFFFF),
                            modifier = Modifier
                                .size(17.dp)
                                .clickable {
                                    HybridHaptics.tick(context)
                                    shortcutSheetOpen = false
                                    onOpenDrawer()
                                }
                        )
                    }
                }

                // Thumb-zone inline Copy / Paste / Select-All bar right after selecting text (zero reaching to top of screen!)
                androidx.compose.animation.AnimatedVisibility(
                    visible = showSelectionBar && !shortcutSheetOpen,
                    enter = fadeIn(),
                    exit = fadeOut(),
                    modifier = Modifier
                        .align(Alignment.BottomCenter)
                        .padding(bottom = 12.dp)
                ) {
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(Color(0xEB0B0C0E))
                            .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(999.dp))
                            .padding(horizontal = 6.dp, vertical = 4.dp),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        listOf(
                            "复制 ⌘C" to "cmd+c",
                            "粘贴 ⌘V" to "cmd+v",
                            "全选 ⌘A" to "cmd+a"
                        ).forEach { (label, combo) ->
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .clickable {
                                        HybridHaptics.tick(context)
                                        onSendHotkey(combo)
                                        onActionFeedback(label)
                                        onDismissSelectionBar()
                                    }
                                    .padding(horizontal = 11.dp, vertical = 5.dp)
                            ) {
                                Text(
                                    text = label,
                                    style = HybridTypography.Whisper.copy(fontSize = 11.5.sp)
                                )
                            }
                        }
                    }
                }
            }

            // 2. Ultra-clean 5-Icon Thumb Dock: [✕ Close/Quit] [⊞ All Windows] [⌘ App Shortcuts] [⌨ Keyboard] [🔴 Skydive]
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                DockIconButton(
                    modifier = Modifier.weight(1f),
                    accent = false,
                    onClick = {
                        HybridHaptics.tick(context)
                        onSendHotkey("cmd+w")
                        onActionFeedback("关窗口 ⌘W（长按退程序）")
                    },
                    onLongClick = {
                        HybridHaptics.click(context)
                        onSendHotkey("cmd+q")
                        onActionFeedback("已退出当前程序 ⌘Q")
                    }
                ) {
                    Icon(Icons.Rounded.Close, contentDescription = "关窗口", tint = HybridColors.PureWhite, modifier = Modifier.size(18.dp))
                }

                DockIconButton(
                    modifier = Modifier.weight(1f),
                    accent = false,
                    onClick = {
                        HybridHaptics.tick(context)
                        onSendHotkey("mission_control")
                        onActionFeedback("全部窗口")
                    },
                    onLongClick = {
                        HybridHaptics.click(context)
                        onSendHotkey("cmd+space")
                        onActionFeedback("聚焦搜索 ⌘␣")
                    }
                ) {
                    Icon(Icons.Rounded.GridView, contentDescription = "全部窗口", tint = HybridColors.PureWhite, modifier = Modifier.size(17.dp))
                }

                DockIconButton(
                    modifier = Modifier.weight(1f),
                    active = shortcutSheetOpen,
                    accent = false,
                    onClick = {
                        HybridHaptics.tick(context)
                        shortcutSheetOpen = !shortcutSheetOpen
                    }
                ) {
                    Text(
                        text = "⌘",
                        color = HybridColors.PureWhite,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.Medium
                    )
                }

                DockIconButton(
                    modifier = Modifier.weight(1f),
                    accent = false,
                    onClick = {
                        HybridHaptics.tick(context)
                        shortcutSheetOpen = false
                        onOpenImeDock()
                    }
                ) {
                    Icon(Icons.Rounded.Keyboard, contentDescription = "键盘", tint = HybridColors.PureWhite, modifier = Modifier.size(18.dp))
                }

                DockIconButton(
                    modifier = Modifier.weight(1.15f),
                    accent = true,
                    onLongClick = {
                        if (!state.skydive.isListening) {
                            HybridHaptics.tick(context)
                            shortcutSheetOpen = false
                            onSilentSky()
                        }
                    },
                    onClick = {
                        HybridHaptics.voiceStart(context)
                        shortcutSheetOpen = false
                        if (state.skydive.isListening) onStopSky() else onStartSkydiveVoice()
                    }
                ) {
                    if (state.skydive.isListening) Text("✓", color = Color(0xFFE85D2A))
                    else Icon(Icons.Rounded.GraphicEq, contentDescription = "Skydive", tint = HybridColors.PureWhite, modifier = Modifier.size(18.dp))
                }
            }
        }

        // 3. On-Demand Floating App-Aware 2x3 Shortcut Card (appears cleanly above the 5-icon dock ONLY when `⌘` is tapped!)
        AnimatedVisibility(
            visible = shortcutSheetOpen,
            enter = slideInVertically(initialOffsetY = { it / 3 }) + fadeIn(),
            exit = slideOutVertically(targetOffsetY = { it / 3 }) + fadeOut(),
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .padding(bottom = 54.dp)
        ) {
            val topActions = profile.actions.filterNot { it.combo == "cmd+w" || it.combo == "mission_control" }.take(6)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(18.dp))
                    .background(Color(0xF00B0C0E))
                    .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(18.dp))
                    .padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(6.dp)
                                .clip(CircleShape)
                                .background(HybridColors.LiveEmerald)
                        )
                        Text(
                            text = "${profile.displayName} 专属快捷",
                            style = HybridTypography.TelemetryMono.copy(color = HybridColors.PureWhite, fontSize = 11.sp)
                        )
                    }
                    Text(
                        text = "收起",
                        style = HybridTypography.TelemetryMono.copy(color = HybridColors.MutedSilver, fontSize = 10.5.sp),
                        modifier = Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .clickable { shortcutSheetOpen = false }
                            .padding(horizontal = 6.dp, vertical = 2.dp)
                    )
                }

                topActions.chunked(3).forEach { rowItems ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(7.dp)
                    ) {
                        rowItems.forEach { act ->
                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .clip(RoundedCornerShape(11.dp))
                                    .background(if (act.accent) HybridColors.LeicaRedSoft else HybridColors.ObsidianSurface)
                                    .border(
                                        1.dp,
                                        if (act.accent) HybridColors.LeicaRed.copy(alpha = 0.65f) else HybridColors.HairlineBorder,
                                        RoundedCornerShape(11.dp)
                                    )
                                    .clickable {
                                        HybridHaptics.tick(context)
                                        if (act.isSingleKey) onSendKey(act.combo) else onSendHotkey(act.combo)
                                        onActionFeedback("${act.label} ${act.keyLabel}")
                                        shortcutSheetOpen = false
                                    }
                                    .padding(vertical = 9.dp, horizontal = 6.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(2.dp)
                            ) {
                                Text(
                                    text = act.label,
                                    color = HybridColors.PureWhite,
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1
                                )
                                Text(
                                    text = act.keyLabel,
                                    style = HybridTypography.TelemetryMono.copy(
                                        color = if (act.accent) HybridColors.LeicaRed else HybridColors.DimSlate,
                                        fontSize = 9.5.sp
                                    ),
                                    maxLines = 1
                                )
                            }
                        }
                        repeat(3 - rowItems.size) {
                            Spacer(modifier = Modifier.weight(1f))
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun DockIconButton(
    modifier: Modifier = Modifier,
    active: Boolean = false,
    accent: Boolean = false,
    onClick: () -> Unit,
    onLongClick: (() -> Unit)? = null,
    content: @Composable () -> Unit
) {
    Box(
        modifier = modifier
            .height(44.dp)
            .clip(RoundedCornerShape(14.dp))
            .background(
                when {
                    accent -> HybridColors.LeicaRedSoft
                    active -> HybridColors.ObsidianElevated
                    else -> HybridColors.ObsidianSurface
                }
            )
            .border(
                1.dp,
                when {
                    accent -> HybridColors.LeicaRed.copy(alpha = 0.7f)
                    active -> HybridColors.PureWhite.copy(alpha = 0.7f)
                    else -> HybridColors.HairlineBorder
                },
                RoundedCornerShape(14.dp)
            )
            .combinedClickable(
                onClick = onClick,
                onLongClick = onLongClick
            ),
        contentAlignment = Alignment.Center
    ) {
        content()
    }
}
