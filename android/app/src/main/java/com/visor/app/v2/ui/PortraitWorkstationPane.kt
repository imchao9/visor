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
import com.visor.app.v2.engine.TrackpadAxis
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
 * - Single clean 6-icon thumb dock: [✕ Close/Quit] [⊞ All Windows] [⌘ App Actions] [⌨ Keyboard] [Mac] [🔴 Skydive].
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
internal fun PortraitWorkstationPane(
    latch: DragLatch,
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
    onOpenMac: () -> Unit,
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
    val holdSlop = padHoldSlopPx(tapSlopPx, density.density)
    val profile = remember(state.frontAppBundleId, state.frontAppName) {
        AppShortcutCatalog.resolve(state.frontAppBundleId, state.frontAppName)
    }

    var trackpadSize by remember { mutableStateOf(IntSize.Zero) }
    var lastTapMs by remember { mutableLongStateOf(0L) }
    var shortcutSheetOpen by remember { mutableStateOf(false) }
    var activeEdge by remember { mutableStateOf<TrackpadAxis?>(null) }
    var flingJob by remember { mutableStateOf<Job?>(null) }

    DisposableEffect(latch, trackpadSize, videoViewportSize) {
        onDispose {
            flingJob?.cancel()
            latch.release()
        }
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
                    .pointerInput(trackpadSize, videoViewportSize, latch) {
                        val tw = trackpadSize.width.coerceAtLeast(1).toFloat()
                        val th = trackpadSize.height.coerceAtLeast(1).toFloat()

                        awaitEachGesture {
                            val firstDown = awaitFirstDown()
                            onTrackpadDown()
                            flingJob?.cancel()
                            flingJob = null
                            activeEdge = null
                            gestures.resetScrollRemainder()
                            if (shortcutSheetOpen) shortcutSheetOpen = false
                            val downPos = firstDown.position
                            val downTime = firstDown.uptimeMillis
                            val rightEdge = downPos.x >= tw * 0.84f && downPos.y >= th * 0.16f
                            val bottomEdge = downPos.y >= th * 0.84f
                            val startedInScrollEdge = rightEdge || bottomEdge
                            val reposition = latch.onPadDown(startedInScrollEdge)
                            val press = PadPress(if (startedInScrollEdge) 4f else holdSlop)
                            val isDoubleTapHold = !startedInScrollEdge && !reposition && lastTapMs > 0L &&
                                downTime - lastTapMs in 0L..320L
                            lastTapMs = 0L

                            var maxPointers = 1
                            var totalMoved = 0f
                            var lastPos = downPos
                            var lastMoveMs = downTime
                            var edgeVelocity = 0f
                            var dragStarted = false
                            var axis: TrackpadAxis? = if (rightEdge || bottomEdge) null else TrackpadAxis.Cursor
                            var twoFingerPan = Offset.Zero
                            var twoFingerScrolling = false
                            var holdArmed = false
                            var anchor = downPos
                            var nextFrame = 0L
                            var upTime = downTime
                            fun moveDrag(delta: Offset) {
                                gestures.onDoubleTapHoldMove(delta.x, delta.y, tw, th)
                                gestures.followCursorIfZoomed(videoViewportSize.width.toFloat(), videoViewportSize.height.toFloat())
                                onCursorActivity()
                            }

                            if (isDoubleTapHold) {
                                dragStarted = true
                                gestures.onDoubleTapHoldStart()
                                HybridHaptics.tick(context)
                            }

                            while (true) {
                                val now = android.os.SystemClock.uptimeMillis()
                                val step = if (dragStarted) edgeStep(lastPos, tw, th, 0.12f) else Offset.Zero
                                val wait = when {
                                    step != Offset.Zero -> nextFrame - now
                                    !startedInScrollEdge && !reposition && !dragStarted && !holdArmed ->
                                        press.waitMs(now - downTime, totalMoved, maxPointers)
                                    else -> null
                                }
                                val ev = selectionEvent(wait) {
                                    if (dragStarted || reposition) gestures.onDoubleTapHoldEnd()
                                    latch.release()
                                    activeEdge = null
                                }
                                if (ev == null) {
                                    if (step != Offset.Zero) {
                                        moveDrag(step)
                                        nextFrame = android.os.SystemClock.uptimeMillis() + 16L
                                    } else {
                                        holdArmed = true
                                        anchor = lastPos
                                        HybridHaptics.click(context)
                                        onActionFeedback("● 已锁定选字 · 拖动选择")
                                    }
                                    continue
                                }
                                val active = ev.changes.filter { it.pressed }
                                val count = active.size
                                if (count > maxPointers) maxPointers = count
                                if (count == 0) {
                                    upTime = ev.changes.first().uptimeMillis
                                    break
                                }

                                if (count == 1 && maxPointers == 1) {
                                    val ch = active.first()
                                    val nowMs = ch.uptimeMillis
                                    val dt = (nowMs - lastMoveMs).coerceAtLeast(1L).toFloat()
                                    val d = ch.position - lastPos
                                    lastPos = ch.position
                                    lastMoveMs = nowMs
                                    totalMoved += hypot(d.x, d.y)

                                    if (ch.positionChanged()) {
                                        var motion = d
                                        if (axis == null) {
                                            motion = ch.position - downPos
                                            if (motion.getDistance() < viewConfiguration.touchSlop) {
                                                ch.consume()
                                                continue
                                            }
                                            axis = TrackpadAxis.resolve(bottomEdge, rightEdge, motion.x, motion.y)
                                        }
                                        val direction = axis
                                        if (direction != TrackpadAxis.Cursor) {
                                            activeEdge = direction
                                            val horizontal = direction == TrackpadAxis.Horizontal
                                            val distance = (if (horizontal) motion.x else motion.y) * 1.45f
                                            gestures.onEdgeScroll(direction, distance)
                                            val velocity = (if (horizontal) d.x else d.y) * 1.45f / dt
                                            edgeVelocity = edgeVelocity * 0.55f + velocity * 0.45f
                                        } else if (dragStarted) {
                                            moveDrag(d)
                                        } else if (holdArmed || reposition) {
                                            val travel = ch.position - anchor
                                            if (travel.getDistance() > 3.5f) {
                                                if (!reposition) gestures.onDoubleTapHoldStart()
                                                dragStarted = true
                                                moveDrag(travel)
                                            }
                                        } else if (press.moveCursor(totalMoved)) {
                                            gestures.onSingleFingerDrag(motion.x, motion.y, tw, th)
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
                                } else if (count >= 2) {
                                    latch.release()
                                    if (dragStarted || reposition) {
                                        gestures.onDoubleTapHoldEnd()
                                        dragStarted = false
                                    }
                                    activeEdge = null
                                    if (count != 2) continue
                                    val pan = ev.calculatePan()
                                    totalMoved += hypot(pan.x, pan.y)
                                    twoFingerPan += pan
                                    if (twoFingerScrolling || twoFingerPan.getDistance() >= viewConfiguration.touchSlop) {
                                        twoFingerScrolling = true
                                        gestures.onTwoFingerScroll(twoFingerPan.x, twoFingerPan.y)
                                        twoFingerPan = Offset.Zero
                                    }
                                    active.forEach { it.consume() }
                                }
                            }

                            activeEdge = null

                            val direction = axis
                            if (maxPointers == 1 && direction != null && direction != TrackpadAxis.Cursor) {
                                lastTapMs = 0L
                                if (upTime - lastMoveMs > 100L) return@awaitEachGesture
                                val launchVelocity = edgeVelocity.coerceIn(-4.5f, 4.5f)
                                if (abs(launchVelocity) > 0.28f) {
                                    flingJob = scope.launch {
                                        var v = launchVelocity
                                        while (abs(v) > 0.06f) {
                                            gestures.onEdgeScroll(direction, v * 16f)
                                            v *= 0.89f
                                            delay(16L)
                                        }
                                    }
                                }
                                return@awaitEachGesture
                            }

                            if (dragStarted) {
                                latch.lift(onSelectionTriggered)
                                return@awaitEachGesture
                            }
                            if (reposition) {
                                if (maxPointers == 1) {
                                    gestures.onDoubleTapHoldEnd()
                                    onSelectionTriggered()
                                }
                                return@awaitEachGesture
                            }

                            if (press.cursorMoving) return@awaitEachGesture
                            val elapsed = upTime - downTime
                            if (maxPointers == 1 && !startedInScrollEdge && SelectionHold.PAD.rightClick(elapsed) &&
                                (holdArmed || totalMoved <= holdSlop)
                            ) {
                                gestures.onTwoFingerTap()
                                onCursorActivity()
                                HybridHaptics.click(context)
                                return@awaitEachGesture
                            }
                            if (!twoFingerScrolling && totalMoved <= tapSlopPx && elapsed <= 320L) {
                                if (maxPointers == 1) {
                                    gestures.onSingleTap()
                                    lastTapMs = upTime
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
                    val tickColor = if (activeEdge == TrackpadAxis.Vertical) {
                        HybridColors.LeicaRed.copy(alpha = 0.75f)
                    } else {
                        Color(0x22FFFFFF)
                    }
                    val bottomColor = if (activeEdge == TrackpadAxis.Horizontal) {
                        HybridColors.LeicaRed.copy(alpha = 0.75f)
                    } else Color(0x22FFFFFF)
                    for (i in 0..ticks) {
                        val y = topY + (botY - topY) * (i.toFloat() / ticks)
                        val w = if (i == ticks / 2) 7.dp.toPx() else 4.dp.toPx()
                        val x = size.width * (0.25f + 0.5f * i / ticks)
                        val bottom = size.height - 9.dp.toPx()
                        drawLine(bottomColor, Offset(x, bottom - w), Offset(x, bottom), 1.dp.toPx())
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
                    SelectionActions(latch) { label, combo ->
                        onSendHotkey(combo)
                        onActionFeedback(label)
                        onDismissSelectionBar()
                    }
                }
            }

            // 2. Ultra-clean 6-Icon Thumb Dock: [✕ Close/Quit] [⊞ All Windows] [⌘ App Shortcuts] [⌨ Keyboard] [Mac] [🔴 Skydive]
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
                    modifier = Modifier.weight(1f),
                    accent = false,
                    onClick = {
                        HybridHaptics.tick(context)
                        shortcutSheetOpen = false
                        onOpenMac()
                    }
                ) {
                    MacKeyboardShortcut()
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

        // 3. On-Demand Floating App-Aware 2x3 Shortcut Card (appears cleanly above the 6-icon dock ONLY when `⌘` is tapped!)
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
