package com.visor.app.v2.ui

import android.view.SurfaceHolder
import android.view.SurfaceView
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.displayCutoutPadding
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.combinedClickable
import androidx.compose.material.icons.automirrored.rounded.ArrowBack
import androidx.compose.material.icons.rounded.Close
import androidx.compose.material.icons.rounded.GridView
import androidx.compose.material.icons.rounded.GraphicEq
import androidx.compose.material.icons.rounded.Keyboard
import androidx.compose.material.icons.rounded.TouchApp
import androidx.compose.material.icons.rounded.Tune
import androidx.compose.material.icons.rounded.ZoomIn
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import com.visor.app.v2.engine.SurfaceRecovery
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import com.visor.app.v2.engine.AppShortcutCatalog
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChanged
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import com.visor.app.v2.engine.GestureInputController
import com.visor.app.v2.engine.VisorV2UiState
import com.visor.app.v2.engine.StreamMode
import com.visor.app.v2.engine.TouchMode
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.hypot
import kotlin.math.pow
import kotlin.math.roundToInt

/**
 * Surface 2: Fullscreen 4K Live Mac Canvas.
 * - Default TouchMode.DIRECT ("指哪点哪"): tap clicks exact spot under finger (zoom-aware!),
 *   double-tap double-clicks, long-press right-clicks, single-finger slide scrolls smoothly like a phone!
 * - Optional TouchMode.TRACKPAD for fine cursor dragging.
 * - Ultra-slim FloatingImeDock pinned directly above soft keyboard (never covers desktop!).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
fun LiveCanvasScreen(
    pip: Boolean,
    state: VisorV2UiState,
    gestures: GestureInputController,
    showGestureGuide: Boolean,
    imeDockOpen: Boolean,
    macOpen: Boolean,
    onOpenMac: () -> Unit,
    imeSkydiveMode: Boolean,
    imeFocusSeq: Long,
    onDismissGestureGuide: () -> Unit,
    onSurfaceChanged: (android.view.Surface?) -> Unit,
    onOpenDrawer: () -> Unit,
    onOpenImeDock: (skydiveMode: Boolean) -> Unit,
    onCloseImeDock: () -> Unit,
    onToggleImeTarget: () -> Unit,
    onSendTextToMac: (String, Boolean) -> Unit,
    onSelectSky: (String) -> Unit,
    onSendTextToSkydive: (String) -> Boolean,
    onSendKey: (String) -> Unit,
    onSendHotkey: (String) -> Unit,
    onToggleMute: () -> Unit,
    onStartSkydiveVoice: () -> Unit,
    onCancelSky: () -> Unit,
    onStopSkydiveVoice: () -> Unit
) {
    val context = LocalContext.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val recovery = remember { SurfaceRecovery(pip) }
    var surfaceEpoch by remember { mutableIntStateOf(0) }
    DisposableEffect(pip) {
        if (recovery.onPip(pip)) surfaceEpoch++
        onDispose {}
    }
    DisposableEffect(lifecycle) {
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                Lifecycle.Event.ON_STOP -> recovery.onStop()
                Lifecycle.Event.ON_START -> if (recovery.onStart()) surfaceEpoch++
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose { lifecycle.removeObserver(observer) }
    }
    val activeHolder = remember { java.util.concurrent.atomic.AtomicReference<SurfaceHolder>() }
    val density = LocalDensity.current
    var viewportSize by remember { mutableStateOf(IntSize.Zero) }

    // Auto-dim the right-edge Obsidian Micro-Handle after 3.5s
    var handleActiveStamp by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var handleDimmed by remember { mutableStateOf(false) }
    LaunchedEffect(handleActiveStamp, state.mode) {
        handleDimmed = false
        delay(3500L)
        handleDimmed = true
    }

    val handleAlpha by animateFloatAsState(
        targetValue = when {
            imeDockOpen -> 0f
            state.skydive.isListening -> 1f
            state.mode == StreamMode.CINEMA && handleDimmed -> 0.18f
            handleDimmed -> 0.44f
            else -> 0.92f
        },
        animationSpec = tween(360),
        label = "handle_alpha"
    )

    val uiPrefs = remember(context) {
        context.getSharedPreferences("visor_v2_ui", android.content.Context.MODE_PRIVATE)
    }
    var handleOffsetY by remember { mutableFloatStateOf(0f) }
    var handleHeight by remember { mutableIntStateOf(0) }
    var portraitTopWeight by remember {
        mutableFloatStateOf(uiPrefs.getFloat("portrait_top_weight", 0.60f).coerceIn(0.36f, 0.74f))
    }
    var restoredPortraitZoom by remember { mutableStateOf(false) }
    var totalScreenHeightPx by remember { mutableFloatStateOf(2400f) }
    var quickActionsOpen by remember { mutableStateOf(false) }
    var quickActionsStamp by remember { mutableLongStateOf(0L) }
    var edgeBackFlashStamp by remember { mutableLongStateOf(0L) }
    var actionFeedbackText by remember { mutableStateOf<String?>(null) }
    var actionFeedbackStamp by remember { mutableLongStateOf(0L) }
    var activeReticlePos by remember { mutableStateOf<Offset?>(null) }

    LaunchedEffect(actionFeedbackStamp) {
        if (actionFeedbackStamp > 0L) {
            delay(1100L)
            actionFeedbackText = null
        }
    }

    LaunchedEffect(quickActionsStamp) {
        if (quickActionsStamp > 0L && quickActionsOpen) {
            delay(5000L)
            quickActionsOpen = false
        }
    }

    LaunchedEffect(edgeBackFlashStamp) {
        if (edgeBackFlashStamp > 0L) {
            delay(650L)
            edgeBackFlashStamp = 0L
        }
    }

    // Transient connect telemetry pill
    var showConnectBadge by remember { mutableStateOf(true) }
    LaunchedEffect(state.activeNodeId, state.mode, state.displayPreset) {
        showConnectBadge = true
        delay(2600L)
        showConnectBadge = false
    }

    // Non-intrusive 4s floating keyboard hint pill ONLY when user disabled auto-keyboard
    var showFocusImePill by remember { mutableStateOf(false) }
    LaunchedEffect(state.macTextFocusedSeq, state.autoKeyboard) {
        if (state.macTextFocusedSeq > 0L && !imeDockOpen && !state.autoKeyboard) {
            if (state.macTextFocused) {
                showFocusImePill = true
                delay(4200L)
                showFocusImePill = false
            } else {
                showFocusImePill = false
            }
        } else {
            showFocusImePill = false
        }
    }
    LaunchedEffect(imeDockOpen) {
        if (imeDockOpen) showFocusImePill = false
    }

    // Brief optical touch ripple + post-selection Copy/Paste bar (auto-hides after 3.5s)
    var rippleCenter by remember { mutableStateOf<Offset?>(null) }
    var rippleStamp by remember { mutableLongStateOf(0L) }
    var selectionBarStamp by remember { mutableLongStateOf(0L) }
    var showSelectionBar by remember { mutableStateOf(false) }
    var cursorActiveUntil by remember { mutableLongStateOf(0L) }
    var nowTick by remember { mutableLongStateOf(0L) }

    LaunchedEffect(selectionBarStamp) {
        if (selectionBarStamp > 0L) {
            showSelectionBar = true
            delay(3600L)
            showSelectionBar = false
        }
    }

    LaunchedEffect(rippleStamp, cursorActiveUntil) {
        if (rippleCenter != null || cursorActiveUntil > System.currentTimeMillis()) {
            delay(450L)
            if (System.currentTimeMillis() - rippleStamp >= 360L) {
                rippleCenter = null
            }
            nowTick = System.currentTimeMillis()
        }
    }

    val threeFingerSwipePx = with(density) { 64.dp.toPx() }
    val tapSlopPx = with(density) { 18.dp.toPx() }
    val scrollStartPx = with(density) { 14.dp.toPx() }
    val edgeZonePx = with(density) { 46.dp.toPx() }
    val edgeBackTriggerPx = with(density) { 68.dp.toPx() }
    val edgeBackMaxDyPx = with(density) { 30.dp.toPx() }
    val handleFanOutThresholdPx = with(density) { 28.dp.toPx() }

    // Liquid spring animation for pinch-zoom settle (instant 1:1 while fingers are down, buttery spring on release!)
    var isActivelyPinching by remember { mutableStateOf(false) }
    var viewportPanLocked by remember { mutableStateOf(false) }
    val canvasScope = rememberCoroutineScope()
    var canvasFlingJob by remember { mutableStateOf<Job?>(null) }
    val latch = remember(gestures, state.phase, state.activeNodeId, state.mode, state.touchMode) {
        DragLatch(canvasScope, gestures::onDoubleTapHoldEnd)
    }
    val zoomPill = remember { ZoomPillState(canvasScope, state.zoomScale) }
    LaunchedEffect(state.zoomScale) {
        zoomPill.onZoomChanged(state.zoomScale)
        if (state.zoomScale <= 1.04f && viewportPanLocked) {
            viewportPanLocked = false
        }
    }
    val zoomAnimSpec = if (isActivelyPinching) {
        snap<Float>()
    } else {
        spring(dampingRatio = 0.84f, stiffness = Spring.StiffnessMediumLow)
    }
    val renderZoomScale by animateFloatAsState(
        targetValue = state.zoomScale,
        animationSpec = zoomAnimSpec,
        label = "zoom_scale"
    )
    val renderZoomPanX by animateFloatAsState(
        targetValue = state.zoomPanX,
        animationSpec = zoomAnimSpec,
        label = "zoom_pan_x"
    )
    val renderZoomPanY by animateFloatAsState(
        targetValue = state.zoomPanY,
        animationSpec = zoomAnimSpec,
        label = "zoom_pan_y"
    )

    val showMac = macOpen && !pip
    val isPortraitWorkstation = !pip && !state.isLandscape && state.portraitSplitMode
    val appProfile = remember(state.frontAppBundleId, state.frontAppName) {
        AppShortcutCatalog.resolve(state.frontAppBundleId, state.frontAppName)
    }

    // Restore user's preferred portrait zoom preset (e.g. 1.8x) automatically once portrait viewport is measured
    LaunchedEffect(isPortraitWorkstation, viewportSize) {
        if (isPortraitWorkstation && !restoredPortraitZoom && viewportSize.width > 0 && viewportSize.height > 0) {
            restoredPortraitZoom = true
            val savedZoom = uiPrefs.getFloat("portrait_zoom_preset", 1.0f)
            if (savedZoom > 1.05f && state.zoomScale <= 1.05f) {
                gestures.applyZoomScale(savedZoom, viewportSize.width.toFloat(), viewportSize.height.toFloat())
            }
        } else if (!isPortraitWorkstation) {
            restoredPortraitZoom = false
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(HybridColors.PitchBlack)
            .onSizeChanged { if (it.height > 0) totalScreenHeightPx = it.height.toFloat() }
    ) {
        // 1. Hardware zero-copy 4K HEVC/H.264 SurfaceView preserving exact Mac aspect ratio
        val desktopAspect = (
            state.desktopWidth.coerceAtLeast(1).toFloat() /
                state.desktopHeight.coerceAtLeast(1).toFloat()
            ).coerceIn(0.35f, 3.0f)

        Column(modifier = Modifier.fillMaxSize()) {
            Box(
                modifier = if (showMac) {
                    Modifier.fillMaxWidth().weight(1f)
                        .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                        .clipToBounds().onSizeChanged { viewportSize = it }
                } else if (isPortraitWorkstation) {
                    Modifier
                        .fillMaxWidth()
                        .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                        .weight(portraitTopWeight)
                        .clipToBounds()
                        .background(HybridColors.PitchBlack)
                        .onSizeChanged { viewportSize = it }
                } else {
                    Modifier
                        .fillMaxSize()
                        .then(if (!state.fillScreen) Modifier.displayCutoutPadding() else Modifier)
                        .background(HybridColors.PitchBlack)
                        .onSizeChanged { viewportSize = it }
                }
            ) {
                val viewportAspect = if (viewportSize.width > 0 && viewportSize.height > 0) {
                    viewportSize.width.toFloat() / viewportSize.height.toFloat()
                } else {
                    desktopAspect
                }
                val surfaceFitModifier = if (viewportAspect > desktopAspect) {
                    Modifier.fillMaxHeight().aspectRatio(desktopAspect, matchHeightConstraintsFirst = true)
                } else {
                    Modifier.fillMaxWidth().aspectRatio(desktopAspect, matchHeightConstraintsFirst = false)
                }
                // Respect fillScreen in BOTH landscape and portrait top viewport so the user can maximize visible size!
                val fillBoost = if (!pip && !showMac && state.fillScreen && viewportSize.width > 0 && viewportSize.height > 0) {
                    maxOf(viewportAspect / desktopAspect, desktopAspect / viewportAspect).coerceIn(1f, 2.5f)
                } else {
                    1f
                }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = if (pip || showMac) 1f else renderZoomScale * fillBoost
                    scaleY = if (pip || showMac) 1f else renderZoomScale * fillBoost
                    translationX = if (pip || showMac) 0f else renderZoomPanX
                    translationY = if (pip || showMac) 0f else renderZoomPanY
                },
            contentAlignment = Alignment.Center
        ) {
            key(surfaceEpoch) {
                AndroidView(
                    factory = { ctx ->
                        SurfaceView(ctx).apply {
                            holder.setSizeFromLayout()
                            holder.addCallback(object : SurfaceHolder.Callback {
                                override fun surfaceCreated(holder: SurfaceHolder) {
                                    activeHolder.set(holder)
                                    onSurfaceChanged(holder.surface)
                                }

                                override fun surfaceChanged(
                                    holder: SurfaceHolder,
                                    format: Int,
                                    width: Int,
                                    height: Int
                                ) {
                                    if (activeHolder.get() === holder) onSurfaceChanged(holder.surface)
                                }

                                override fun surfaceDestroyed(holder: SurfaceHolder) {
                                    if (activeHolder.compareAndSet(holder, null)) onSurfaceChanged(null)
                                }
                            })
                        }
                    },
                    modifier = surfaceFitModifier
                )
            }
        }

        if (pip) return@Box
        // 2. Full-screen Gesture Layer (Direct Touch default + optional Trackpad)
        var lastTapTimeMs by remember { mutableLongStateOf(0L) }
        var lastTapPos by remember { mutableStateOf(Offset.Zero) }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .pointerInput(latch, imeDockOpen, showMac, viewportSize, viewportPanLocked) {
                    val vw = viewportSize.width.coerceAtLeast(1).toFloat()
                    val vh = viewportSize.height.coerceAtLeast(1).toFloat()

                    awaitEachGesture {
                        val firstDown = awaitFirstDown(requireUnconsumed = false)
                        latch.release()
                        zoomPill.dismiss()
                        canvasFlingJob?.cancel()
                        canvasFlingJob = null
                        gestures.resetScrollRemainder()
                        val downPos = firstDown.position
                        val downTime = firstDown.uptimeMillis
                        if (quickActionsOpen) quickActionsOpen = false

                        // If floating keyboard is open and user taps or swipes the desktop above it:
                        // - tap -> dismiss keyboard AND forward click to that exact Mac spot (e.g. Editor "Send")
                        // - swipe -> dismiss keyboard AND scroll the Mac page smoothly instead of swallowing the gesture!
                        if (imeDockOpen) {
                            var moved = 0f
                            var lastPos = downPos
                            val startNorm = gestures.screenToDesktopNorm(downPos.x, downPos.y, vw, vh, fit = showMac)
                            while (true) {
                                val ev = awaitPointerEvent()
                                val active = ev.changes.filter { it.pressed }
                                if (active.isEmpty()) break
                                val p = active.first().position
                                val d = p - lastPos
                                moved += hypot(d.x, d.y)
                                lastPos = p
                                if (moved > scrollStartPx) {
                                    if (startNorm != null) {
                                        gestures.onDirectScrollAt(startNorm.first, startNorm.second, d.x, d.y)
                                    } else {
                                        gestures.onDirectScroll(d.x, d.y)
                                    }
                                }
                            }
                            if (!showMac) onCloseImeDock()
                            if (moved <= tapSlopPx && startNorm != null) {
                                gestures.onDirectTap(startNorm.first, startNorm.second)
                                rippleCenter = downPos
                                rippleStamp = System.currentTimeMillis()
                                HybridHaptics.tick(context)
                            }
                            return@awaitEachGesture
                        }

                        val isDirect = state.touchMode == TouchMode.DIRECT
                        val isDoubleTapFollowup = (downTime - lastTapTimeMs) <= 270L &&
                            hypot(downPos.x - lastTapPos.x, downPos.y - lastTapPos.y) <= tapSlopPx * 2.8f

                        var dragActive = false
                        var viewportPanning = false
                        var holdArmed = false
                        var holdAnchor = downPos
                        var nextFrame = 0L
                        var upTime = downTime
                        var edgeBackFired = false
                        var pinchLocked = false
                        var twoFingerScrollLocked = false
                        // 0 = undecided, 1 = vertical Mac scroll, 2 = horizontal pan/scroll, 3 = free 2D pan (pan-locked)
                        var singleFingerAxis = 0
                        var maxPointers = 1
                        var totalMoved = 0f
                        var totalDx = 0f
                        var totalDy = 0f
                        var cumTwoFingerZoom = 1f
                        var cumTwoFingerPanX = 0f
                        var cumTwoFingerPanY = 0f
                        var threeFingerFired = false
                        var lastSinglePos = downPos
                        var lastSingleMs = downTime
                        var velXPxPerMs = 0f
                        var velYPxPerMs = 0f
                        val startNorm = gestures.screenToDesktopNorm(downPos.x, downPos.y, vw, vh)

                        // Double-tap-and-hold initiates drag in optional Trackpad mode
                        if (isDoubleTapFollowup && !isDirect) {
                            dragActive = true
                            gestures.onDoubleTapHoldStart()
                            HybridHaptics.tick(context)
                        }

                        while (true) {
                            val now = android.os.SystemClock.uptimeMillis()
                            val step = if (isDirect && dragActive && gestures.isViewportZoomed()) {
                                edgeStep(lastSinglePos, vw, vh, 0.11f)
                            } else Offset.Zero
                            val wait = when {
                                step != Offset.Zero -> nextFrame - now
                                isDirect && !holdArmed && !edgeBackFired && singleFingerAxis == 0 ->
                                    SelectionHold.DIRECT.waitMs(now - downTime, totalMoved, tapSlopPx, maxPointers)
                                else -> null
                            }
                            val event = selectionEvent(wait) {
                                if (dragActive) gestures.onDoubleTapHoldEnd()
                                activeReticlePos = null
                            }
                            if (event == null) {
                                if (step != Offset.Zero) {
                                    if (gestures.onViewportPan(-step.x, -step.y, vw, vh)) {
                                        gestures.screenToDesktopNorm(lastSinglePos.x, lastSinglePos.y, vw, vh)?.let { (nx, ny) ->
                                            gestures.onDirectDragMove(nx, ny)
                                        }
                                    }
                                    nextFrame = android.os.SystemClock.uptimeMillis() + 16L
                                } else {
                                    // Hold 260ms stationary -> crisp haptic click arms drag-to-select (or release after 480ms for right-click!)
                                    holdArmed = true
                                    holdAnchor = lastSinglePos
                                    rippleCenter = downPos
                                    rippleStamp = System.currentTimeMillis()
                                    activeReticlePos = downPos
                                    HybridHaptics.click(context)
                                }
                                continue
                            }

                            val activeChanges = event.changes.filter { it.pressed }
                            val count = activeChanges.size
                            if (count > maxPointers) maxPointers = count
                            if (count == 0) {
                                upTime = event.changes.first().uptimeMillis
                                break
                            }
                            if (count > 1) {
                                holdArmed = false
                                activeReticlePos = null
                            }

                            if (count == 1) {
                                val change = activeChanges.first()
                                val nowMs = change.uptimeMillis
                                val dtMs = (nowMs - lastSingleMs).coerceAtLeast(1L).toFloat()
                                val delta = change.position - lastSinglePos
                                lastSinglePos = change.position
                                lastSingleMs = nowMs
                                val stepDist = hypot(delta.x, delta.y)
                                totalMoved += stepDist
                                totalDx += delta.x
                                totalDy += delta.y
                                velXPxPerMs = velXPxPerMs * 0.55f + (delta.x / dtMs) * 0.45f
                                velYPxPerMs = velYPxPerMs * 0.55f + (delta.y / dtMs) * 0.45f

                                if (maxPointers == 1 && change.positionChanged()) {
                                    if (isDirect) {
                                        if (holdArmed) {
                                            // Held briefly then dragged -> smooth 1-finger text selection / window drag!
                                            if (!dragActive && (lastSinglePos - holdAnchor).getDistance() > tapSlopPx * 0.45f) {
                                                dragActive = true
                                                gestures.screenToDesktopNorm(downPos.x, downPos.y, vw, vh)?.let { (nx, ny) ->
                                                    gestures.onDirectDragStart(nx, ny)
                                                }
                                            }
                                            if (dragActive) {
                                                activeReticlePos = change.position
                                                gestures.screenToDesktopNorm(change.position.x, change.position.y, vw, vh)?.let { (nx, ny) ->
                                                    gestures.onDirectDragMove(nx, ny)
                                                }
                                            }
                                        } else if (!edgeBackFired && downPos.x <= edgeZonePx &&
                                            !gestures.isViewportZoomed() &&
                                            totalDx >= edgeBackTriggerPx && abs(totalDy) <= edgeBackMaxDyPx
                                        ) {
                                            // Context-safe left-edge Back: Browser -> ⌘[, IDE/Antigravity -> ⌃-, others -> Esc!
                                            edgeBackFired = true
                                            val back = AppShortcutCatalog.backActionFor(state.frontAppBundleId, state.frontAppName)
                                            actionFeedbackText = "← ${back.label} ${back.keyLabel}"
                                            actionFeedbackStamp = System.currentTimeMillis()
                                            HybridHaptics.click(context)
                                            if (back.isSingleKey) onSendKey(back.combo) else onSendHotkey(back.combo)
                                        } else if (!edgeBackFired && (singleFingerAxis != 0 ||
                                            startsScroll(hypot(totalDx, totalDy), scrollStartPx, tapSlopPx, stepDist / dtMs))
                                        ) {
                                            val zoomed = gestures.isViewportZoomed()
                                            if (singleFingerAxis == 0) {
                                                singleFingerAxis = when {
                                                    zoomed && viewportPanLocked -> 3
                                                    abs(totalDx) > abs(totalDy) * 1.35f -> 2
                                                    else -> 1
                                                }
                                            }
                                            when (singleFingerAxis) {
                                                1 -> {
                                                    // Vertical swipe ALWAYS scrolls Mac content (zero viewport pan conflict!)
                                                    if (startNorm != null) {
                                                        gestures.onDirectScrollAt(startNorm.first, startNorm.second, 0f, delta.y)
                                                    } else {
                                                        gestures.onDirectScroll(0f, delta.y)
                                                    }
                                                }
                                                2 -> {
                                                    // Horizontal swipe: when zoomed, pan viewport X smoothly (left sidebar <-> chat pane);
                                                    // at edge or 1.0x, overflow to Mac horizontal scroll.
                                                    if (zoomed) {
                                                        val pannedX = gestures.onViewportPanHorizontal(delta.x, vw, vh)
                                                        if (pannedX) {
                                                            viewportPanning = true
                                                            isActivelyPinching = true
                                                        } else if (startNorm != null) {
                                                            gestures.onDirectScrollAt(startNorm.first, startNorm.second, delta.x, 0f)
                                                        } else {
                                                            gestures.onDirectScroll(delta.x, 0f)
                                                        }
                                                    } else {
                                                        if (startNorm != null) {
                                                            gestures.onDirectScrollAt(startNorm.first, startNorm.second, delta.x, 0f)
                                                        } else {
                                                            gestures.onDirectScroll(delta.x, 0f)
                                                        }
                                                    }
                                                }
                                                else -> {
                                                    // Explicit pan-locked mode: full 2D viewport pan
                                                    val panned = gestures.onViewportPan(delta.x, delta.y, vw, vh)
                                                    if (panned) {
                                                        viewportPanning = true
                                                        isActivelyPinching = true
                                                    } else if (startNorm != null) {
                                                        gestures.onDirectScrollAt(startNorm.first, startNorm.second, delta.x, delta.y)
                                                    } else {
                                                        gestures.onDirectScroll(delta.x, delta.y)
                                                    }
                                                }
                                            }
                                        }
                                    } else {
                                        if (dragActive) {
                                            gestures.onDoubleTapHoldMove(delta.x, delta.y, vw, vh)
                                        } else if (totalMoved > tapSlopPx * 0.35f) {
                                            gestures.onSingleFingerDrag(delta.x, delta.y, vw, vh)
                                            cursorActiveUntil = System.currentTimeMillis() + 1200L
                                        }
                                    }
                                    change.consume()
                                }
                            } else if (count == 2) {
                                if (dragActive) {
                                    if (isDirect) {
                                        gestures.screenToDesktopNorm(lastSinglePos.x, lastSinglePos.y, vw, vh)?.let { (nx, ny) ->
                                            gestures.onDirectDragEnd(nx, ny)
                                        }
                                    } else {
                                        gestures.onDoubleTapHoldEnd()
                                    }
                                    dragActive = false
                                }
                                val zoom = event.calculateZoom()
                                val pan = event.calculatePan()
                                val centroid = event.calculateCentroid(useCurrent = true)
                                totalMoved += hypot(pan.x, pan.y)
                                cumTwoFingerZoom *= zoom
                                cumTwoFingerPanX += pan.x
                                cumTwoFingerPanY += pan.y

                                // When already zoomed in, 2-finger drag/pinch cleanly owns full 2D viewport pan + zoom
                                // (since 1-finger vertical owns Mac scrolling!). At 1.0x, require deliberate 7.5% cumulative
                                // pinch before locking zoom so parallel 2-finger scrolling never misfires.
                                if (!pinchLocked && !twoFingerScrollLocked) {
                                    if (gestures.isViewportZoomed() || abs(cumTwoFingerZoom - 1f) > 0.075f) {
                                        pinchLocked = true
                                        isActivelyPinching = true
                                    } else if (hypot(cumTwoFingerPanX, cumTwoFingerPanY) > tapSlopPx * 0.7f) {
                                        twoFingerScrollLocked = true
                                    }
                                }

                                if (pinchLocked) {
                                    isActivelyPinching = true
                                    if (centroid != Offset.Unspecified) {
                                        gestures.onPinchZoomAt(zoom, pan.x, pan.y, centroid.x, centroid.y, vw, vh)
                                    }
                                } else if (twoFingerScrollLocked) {
                                    val c = if (centroid != Offset.Unspecified) centroid else downPos
                                    val norm = gestures.screenToDesktopNorm(c.x, c.y, vw, vh)
                                    if (norm != null) {
                                        gestures.onDirectScrollAt(norm.first, norm.second, pan.x, pan.y)
                                    } else {
                                        gestures.onTwoFingerScroll(pan.x, pan.y)
                                    }
                                }
                                activeChanges.forEach { it.consume() }
                            } else if (count >= 3 && !threeFingerFired) {
                                if (dragActive) {
                                    gestures.onDoubleTapHoldEnd()
                                    dragActive = false
                                }
                                val pan = event.calculatePan()
                                totalDx += pan.x
                                totalDy += pan.y
                                if (abs(totalDx) >= threeFingerSwipePx || abs(totalDy) >= threeFingerSwipePx) {
                                    threeFingerFired = true
                                    HybridHaptics.click(context)
                                    if (abs(totalDx) > abs(totalDy)) {
                                        if (totalDx < 0f) gestures.onThreeFingerSwipeLeft()
                                        else gestures.onThreeFingerSwipeRight()
                                    } else if (totalDy < 0f) {
                                        gestures.onThreeFingerSwipeUp()
                                    }
                                }
                                activeChanges.forEach { it.consume() }
                            }
                        }

                        activeReticlePos = null
                        if (edgeBackFired) {
                            return@awaitEachGesture
                        }

                        if (pinchLocked || viewportPanning || isActivelyPinching) {
                            isActivelyPinching = false
                            if (singleFingerAxis == 2 && viewportPanning && !pinchLocked &&
                                abs(velXPxPerMs) >= 1.15f
                            ) {
                                if (gestures.snapHorizontalZoneAfterFling(velXPxPerMs, vw, vh)) {
                                    HybridHaptics.tick(context)
                                }
                            }
                            if (gestures.onPinchSettle(vw, vh)) {
                                HybridHaptics.tick(context)
                            }
                            return@awaitEachGesture
                        }

                        // Native 60fps inertial fling after fast 1-finger vertical Mac scroll
                        if (singleFingerAxis == 1 && !dragActive && !holdArmed &&
                            (android.os.SystemClock.uptimeMillis() - lastSingleMs) <= 80L
                        ) {
                            val launchVy = velYPxPerMs.coerceIn(-4.2f, 4.2f)
                            if (abs(launchVy) > 0.25f) {
                                val anchor = startNorm
                                canvasFlingJob = canvasScope.launch {
                                    var v = launchVy
                                    var prevNs = withFrameNanos { it }
                                    while (abs(v) > 0.04f) {
                                        val nowNs = withFrameNanos { it }
                                        val dtMs = ((nowNs - prevNs) / 1_000_000f).coerceIn(1f, 32f)
                                        prevNs = nowNs
                                        if (anchor != null) {
                                            gestures.onDirectScrollAt(anchor.first, anchor.second, 0f, v * dtMs)
                                        } else {
                                            gestures.onDirectScroll(0f, v * dtMs)
                                        }
                                        v *= 0.90f.pow(dtMs / 16f)
                                    }
                                }
                            }
                            return@awaitEachGesture
                        }

                        if (dragActive) {
                            if (isDirect) {
                                gestures.screenToDesktopNorm(lastSinglePos.x, lastSinglePos.y, vw, vh)?.let { (nx, ny) ->
                                    gestures.onDirectDragEnd(nx, ny)
                                }
                                selectionBarStamp = System.currentTimeMillis()
                            } else {
                                gestures.onDoubleTapHoldEnd()
                            }
                            return@awaitEachGesture
                        }

                        val durationMs = upTime - downTime
                        if (singleFingerAxis != 0) return@awaitEachGesture
                        if (isDirect && maxPointers == 1 && (holdArmed ||
                                SelectionHold.DIRECT.waitMs(durationMs, totalMoved, tapSlopPx, maxPointers) == 0L)
                        ) {
                            // Held without dragging -> right-click menu right under finger only after 480ms!
                            val rightClick = SelectionHold.DIRECT.rightClick(durationMs)
                            gestures.screenToDesktopNorm(downPos.x, downPos.y, vw, vh)?.let { (nx, ny) ->
                                if (rightClick) gestures.onDirectRightClick(nx, ny) else gestures.onDirectTap(nx, ny)
                            }
                            lastTapTimeMs = 0L
                            if (rightClick) HybridHaptics.voiceStart(context)
                            return@awaitEachGesture
                        }

                        if (totalMoved <= tapSlopPx && durationMs <= 480L) {
                            if (maxPointers == 1) {
                                val now = System.currentTimeMillis()
                                if (isDirect) {
                                    gestures.screenToDesktopNorm(downPos.x, downPos.y, vw, vh)?.let { (nx, ny) ->
                                        if (isDoubleTapFollowup) {
                                            gestures.onDirectDoubleTap(nx, ny)
                                            lastTapTimeMs = 0L
                                            selectionBarStamp = now
                                        } else {
                                            gestures.onDirectTap(nx, ny)
                                            lastTapTimeMs = upTime
                                            lastTapPos = downPos
                                        }
                                    }
                                } else {
                                    gestures.onSingleTap()
                                    lastTapTimeMs = upTime
                                    lastTapPos = downPos
                                    cursorActiveUntil = now + 1200L
                                }
                                rippleCenter = downPos
                                rippleStamp = now
                                HybridHaptics.tick(context)
                            } else if (maxPointers == 2) {
                                if (isDirect) {
                                    gestures.screenToDesktopNorm(downPos.x, downPos.y, vw, vh)?.let { (nx, ny) ->
                                        gestures.onDirectRightClick(nx, ny)
                                    }
                                } else {
                                    gestures.onTwoFingerTap()
                                }
                                rippleCenter = downPos
                                rippleStamp = System.currentTimeMillis()
                                HybridHaptics.click(context)
                            }
                        }
                    }
                }
        )

        // 3. Subtle optical touch ripple (and reticle in TRACKPAD mode or Portrait Workstation trackpad!)
        val showReticle = (state.touchMode == TouchMode.TRACKPAD || isPortraitWorkstation) &&
            cursorActiveUntil > nowTick
        Canvas(modifier = Modifier.fillMaxSize()) {
            rippleCenter?.let { center ->
                drawCircle(
                    color = HybridColors.PureWhite.copy(alpha = 0.28f),
                    radius = 18.dp.toPx(),
                    center = center,
                    style = Stroke(width = 1.3.dp.toPx())
                )
                drawCircle(
                    color = HybridColors.PureWhite.copy(alpha = 0.08f),
                    radius = 9.dp.toPx(),
                    center = center
                )
            }

            if (showReticle && viewportSize.width > 0 && viewportSize.height > 0) {
                val viewAspect = size.width / size.height.coerceAtLeast(1f)
                val videoW: Float
                val videoH: Float
                if (viewAspect > desktopAspect) {
                    videoH = size.height
                    videoW = videoH * desktopAspect
                } else {
                    videoW = size.width
                    videoH = videoW / desktopAspect
                }
                val effScale = if (pip || showMac) 1f else renderZoomScale * fillBoost
                val cx = (size.width / 2f + (state.cursorNormX - 0.5f) * videoW * effScale + (if (showMac) 0f else renderZoomPanX)).coerceIn(0f, size.width)
                val cy = (size.height / 2f + (state.cursorNormY - 0.5f) * videoH * effScale + (if (showMac) 0f else renderZoomPanY)).coerceIn(0f, size.height)
                drawCircle(
                    color = HybridColors.PitchBlack.copy(alpha = 0.65f),
                    radius = 7.dp.toPx(),
                    center = Offset(cx, cy)
                )
                drawCircle(
                    color = HybridColors.PureWhite.copy(alpha = 0.95f),
                    radius = 4.5.dp.toPx(),
                    center = Offset(cx, cy),
                    style = Stroke(width = 1.5.dp.toPx())
                )
                drawCircle(
                    color = HybridColors.LeicaRed,
                    radius = 1.6.dp.toPx(),
                    center = Offset(cx, cy)
                )
            }

            // Leica precision crosshair reticle while holding/dragging in direct-touch mode
            val reticle = activeReticlePos
            if (reticle != null) {
                val r = 13.dp.toPx()
                val arm = 5.dp.toPx()
                drawCircle(
                    color = HybridColors.PitchBlack.copy(alpha = 0.55f),
                    radius = r + 1.5.dp.toPx(),
                    center = reticle,
                    style = Stroke(width = 2.dp.toPx())
                )
                drawCircle(
                    color = HybridColors.PureWhite.copy(alpha = 0.92f),
                    radius = r,
                    center = reticle,
                    style = Stroke(width = 1.25.dp.toPx())
                )
                drawLine(HybridColors.LeicaRed, Offset(reticle.x - arm, reticle.y), Offset(reticle.x + arm, reticle.y), strokeWidth = 1.4.dp.toPx())
                drawLine(HybridColors.LeicaRed, Offset(reticle.x, reticle.y - arm), Offset(reticle.x, reticle.y + arm), strokeWidth = 1.4.dp.toPx())
            }
        }
            } // end video canvas Box

            // Portrait "MacBook-in-Hand" Draggable Divider + Lower Control Deck (drag divider to expand Mac screen up to 74%!)
            if (showMac) {
                val keyboardMinHeight = if (state.isLandscape) {
                    216.dp + with(density) { WindowInsets.navigationBars.getBottom(this).toDp() }
                } else 0.dp
                MacKeyboard(
                    onChord = gestures::onMacChord,
                    onWake = gestures::wakeScreen,
                    onSystem = { onOpenImeDock(false) },
                    onClose = onCloseImeDock,
                    modifier = Modifier.heightIn(min = keyboardMinHeight).fillMaxHeight(0.5f)
                )
            } else if (isPortraitWorkstation) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(16.dp)
                        .background(Color(0xFF0A0B0D))
                        .pointerInput(totalScreenHeightPx) {
                            detectDragGestures(
                                onDragEnd = {
                                    uiPrefs.edit().putFloat("portrait_top_weight", portraitTopWeight).apply()
                                }
                            ) { change, dragAmount ->
                                change.consume()
                                val deltaRatio = dragAmount.y / totalScreenHeightPx.coerceAtLeast(600f)
                                portraitTopWeight = (portraitTopWeight + deltaRatio).coerceIn(0.36f, 0.74f)
                            }
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Box(
                        modifier = Modifier
                            .size(width = 40.dp, height = 3.5.dp)
                            .clip(CircleShape)
                            .background(HybridColors.HairlineStrong)
                    )
                }

                PortraitWorkstationPane(
                    latch = latch,
                    state = state,
                    gestures = gestures,
                    videoViewportSize = viewportSize,
                    showSelectionBar = showSelectionBar,
                    onSelectionTriggered = { selectionBarStamp = System.currentTimeMillis() },
                    onDismissSelectionBar = { showSelectionBar = false },
                    onZoomPresetChanged = { nextZoom ->
                        uiPrefs.edit().putFloat("portrait_zoom_preset", nextZoom).apply()
                    },
                    onTrackpadDown = zoomPill::dismiss,
                    onCursorActivity = {
                        cursorActiveUntil = System.currentTimeMillis() + 1400L
                        nowTick = System.currentTimeMillis()
                    },
                    onActionFeedback = { msg ->
                        actionFeedbackText = msg
                        actionFeedbackStamp = System.currentTimeMillis()
                    },
                    onSendKey = onSendKey,
                    onSendHotkey = onSendHotkey,
                    onToggleMute = onToggleMute,
                    onOpenImeDock = { onOpenImeDock(false) },
                    onOpenMac = onOpenMac,
                    onStopSky = onStopSkydiveVoice,
                    onSilentSky = { onOpenImeDock(true) },
                    onStartSkydiveVoice = onStartSkydiveVoice,
                    onOpenDrawer = onOpenDrawer,
                    modifier = Modifier.weight(1f - portraitTopWeight)
                )
            }
        } // end Column

        if (pip) return@Box
        // 3.5 Left-edge back swipe feedback badge (auto-hides)
        AnimatedVisibility(
            visible = edgeBackFlashStamp > 0L,
            enter = fadeIn(tween(100)),
            exit = fadeOut(tween(240)),
            modifier = Modifier
                .align(Alignment.CenterStart)
                .windowInsetsPadding(WindowInsets.displayCutout.only(WindowInsetsSides.Start))
                .padding(start = 14.dp)
        ) {
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xE00B0C0E))
                    .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(999.dp))
                    .padding(horizontal = 12.dp, vertical = 7.dp)
            ) {
                Text(
                    text = "← 返回 ⌘[",
                    style = HybridTypography.Whisper.copy(fontSize = 12.sp)
                )
            }
        }

        // 3.6 Brief top-center whisper feedback when tapping on-screen Mac window buttons
        AnimatedVisibility(
            visible = !actionFeedbackText.isNullOrBlank() && !state.skydive.isListening,
            enter = fadeIn(tween(100)),
            exit = fadeOut(tween(220)),
            modifier = Modifier
                .align(Alignment.TopCenter)
                .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                .padding(top = 12.dp)
        ) {
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xE00B0C0E))
                    .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(999.dp))
                    .padding(horizontal = 13.dp, vertical = 6.dp)
            ) {
                Text(
                    text = actionFeedbackText.orEmpty(),
                    style = HybridTypography.Whisper.copy(fontSize = 12.sp)
                )
            }
        }

        // 4. Right-edge draggable Obsidian Micro-Handle (shown in Landscape / Fullscreen; hidden in Portrait Workstation)
        if (!isPortraitWorkstation && !imeDockOpen) {
            val maxDragY = ((viewportSize.height - handleHeight) / 2f).coerceAtLeast(0f)
            Row(
                modifier = Modifier
                    .align(Alignment.CenterEnd)
                    .windowInsetsPadding(WindowInsets.displayCutout.only(WindowInsetsSides.End))
                    .padding(end = 10.dp)
                    .onSizeChanged { handleHeight = it.height }
                    .offset { IntOffset(0, handleOffsetY.coerceIn(-maxDragY, maxDragY).roundToInt()) },
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                // Swipe-left App-Aware Mac Quick-Action Strip (auto-adapts to Antigravity / ChatGPT / Chrome / Terminal / WeChat!)
                AnimatedVisibility(
                    visible = quickActionsOpen,
                    enter = fadeIn(tween(150)),
                    exit = fadeOut(tween(180))
                ) {
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(16.dp))
                            .background(Color(0xEB0B0C0E))
                            .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(16.dp))
                            .horizontalScroll(rememberScrollState())
                            .padding(horizontal = 7.dp, vertical = 6.dp),
                        horizontalArrangement = Arrangement.spacedBy(5.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        appProfile.actions.take(7).forEach { act ->
                            QuickMacActionChip(act.label, act.keyLabel, accent = act.accent) {
                                HybridHaptics.tick(context)
                                if (act.isSingleKey) onSendKey(act.combo) else onSendHotkey(act.combo)
                                actionFeedbackText = "${act.label} ${act.keyLabel}"
                                actionFeedbackStamp = System.currentTimeMillis()
                                quickActionsOpen = false
                            }
                        }
                    }
                }

                Column(
                    modifier = Modifier
                        .alpha(if (quickActionsOpen) 0.96f else handleAlpha)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color(0xCC0B0C0E))
                        .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(999.dp))
                        .pointerInput(maxDragY) {
                            var swipeAccumX = 0f
                            detectDragGestures(
                                onDragStart = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    swipeAccumX = 0f
                                },
                                onDrag = { change, dragAmount ->
                                    change.consume()
                                    swipeAccumX += dragAmount.x
                                    if (swipeAccumX <= -handleFanOutThresholdPx && !quickActionsOpen) {
                                        quickActionsOpen = true
                                        quickActionsStamp = System.currentTimeMillis()
                                        HybridHaptics.click(context)
                                    } else if (swipeAccumX >= handleFanOutThresholdPx && quickActionsOpen) {
                                        quickActionsOpen = false
                                        HybridHaptics.tick(context)
                                    } else if (abs(dragAmount.y) > abs(dragAmount.x)) {
                                        handleOffsetY = (handleOffsetY + dragAmount.y).coerceIn(-maxDragY, maxDragY)
                                    }
                                }
                            )
                        }
                        .padding(horizontal = 5.dp, vertical = 7.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(7.dp)
                ) {
                    // Direct 1-tap Mac Close Window (⌘W); long-press = Quit App (⌘Q)
                    Box(
                        modifier = Modifier
                            .size(30.dp)
                            .clip(CircleShape)
                            .background(Color(0x33E85D2A))
                            .border(0.75.dp, HybridColors.LeicaRed.copy(alpha = 0.55f), CircleShape)
                            .combinedClickable(
                                onClick = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    HybridHaptics.tick(context)
                                    onSendHotkey("cmd+w")
                                    actionFeedbackText = "关窗口 ⌘W（长按退程序 ⌘Q）"
                                    actionFeedbackStamp = System.currentTimeMillis()
                                },
                                onLongClick = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    HybridHaptics.click(context)
                                    onSendHotkey("cmd+q")
                                    actionFeedbackText = "已退出当前程序 ⌘Q"
                                    actionFeedbackStamp = System.currentTimeMillis()
                                }
                            ),
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Close,
                            contentDescription = "关闭窗口",
                            tint = HybridColors.PureWhite,
                            modifier = Modifier.size(15.dp)
                        )
                    }

                    // Direct 1-tap Native Mac Mission Control (shows all windows huge); long-press = Spotlight (⌘Space)
                    Box(
                        modifier = Modifier
                            .size(30.dp)
                            .clip(CircleShape)
                            .background(HybridColors.ObsidianSurface)
                            .combinedClickable(
                                onClick = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    HybridHaptics.tick(context)
                                    onSendHotkey("mission_control")
                                    actionFeedbackText = "全部窗口（再点或点窗口切换）"
                                    actionFeedbackStamp = System.currentTimeMillis()
                                },
                                onLongClick = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    HybridHaptics.click(context)
                                    onSendHotkey("cmd+space")
                                    actionFeedbackText = "聚焦搜索 ⌘␣"
                                    actionFeedbackStamp = System.currentTimeMillis()
                                }
                            ),
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.GridView,
                            contentDescription = "全部窗口",
                            tint = HybridColors.PureWhite,
                            modifier = Modifier.size(15.dp)
                        )
                    }

                    // Direct 1-tap Context-Safe Back (Browser ⌘[, IDE/Antigravity ⌃-, others Esc); long-press = Esc
                    Box(
                        modifier = Modifier
                            .size(30.dp)
                            .clip(CircleShape)
                            .background(HybridColors.ObsidianSurface)
                            .combinedClickable(
                                onClick = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    HybridHaptics.tick(context)
                                    val back = AppShortcutCatalog.backActionFor(state.frontAppBundleId, state.frontAppName)
                                    if (back.isSingleKey) onSendKey(back.combo) else onSendHotkey(back.combo)
                                    actionFeedbackText = "${back.label} ${back.keyLabel}"
                                    actionFeedbackStamp = System.currentTimeMillis()
                                },
                                onLongClick = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    HybridHaptics.click(context)
                                    onSendKey("escape")
                                    actionFeedbackText = "已发送 Esc"
                                    actionFeedbackStamp = System.currentTimeMillis()
                                }
                            ),
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.AutoMirrored.Rounded.ArrowBack,
                            contentDescription = "返回",
                            tint = HybridColors.PureWhite,
                            modifier = Modifier.size(15.dp)
                        )
                    }

                    // Hairline divider separating Mac window keys from Visor controls
                    Box(
                        modifier = Modifier
                            .size(width = 18.dp, height = 1.dp)
                            .background(HybridColors.HairlineStrong)
                    )

                    Box(
                        modifier = Modifier
                            .size(30.dp)
                            .clip(CircleShape)
                            .background(HybridColors.ObsidianElevated)
                            .clickable {
                                handleActiveStamp = System.currentTimeMillis()
                                HybridHaptics.tick(context)
                                onOpenDrawer()
                            },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Tune,
                            contentDescription = "控制面板",
                            tint = HybridColors.PureWhite,
                            modifier = Modifier.size(15.dp)
                        )
                    }

                    Box(
                        modifier = Modifier
                            .size(30.dp)
                            .clip(CircleShape)
                            .background(HybridColors.LeicaRedSoft)
                            .border(1.dp, HybridColors.LeicaRed.copy(alpha = 0.55f), CircleShape)
                            .combinedClickable(
                                onLongClick = {
                                    HybridHaptics.tick(context)
                                    if (!state.skydive.isListening) onOpenImeDock(true)
                                },
                                onClick = {
                                    handleActiveStamp = System.currentTimeMillis()
                                    HybridHaptics.voiceStart(context)
                                    if (state.skydive.isListening) onStopSkydiveVoice() else onStartSkydiveVoice()
                                }
                            ),
                        contentAlignment = Alignment.Center
                    ) {
                        if (state.skydive.isListening) Text("✓", color = Color(0xFFE85D2A))
                        else Icon(
                            imageVector = Icons.Rounded.GraphicEq,
                            contentDescription = "Skydive",
                            tint = HybridColors.PureWhite,
                            modifier = Modifier.size(15.dp)
                        )
                    }

                    Box(Modifier.size(30.dp).clip(CircleShape).clickable {
                        HybridHaptics.tick(context)
                        onOpenMac()
                    }, contentAlignment = Alignment.Center) {
                        MacKeyboardShortcut()
                    }
                    Box(
                        modifier = Modifier
                            .size(30.dp)
                            .clip(CircleShape)
                            .clickable {
                                handleActiveStamp = System.currentTimeMillis()
                                HybridHaptics.tick(context)
                                onOpenImeDock(false)
                            },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Keyboard,
                            contentDescription = "键盘",
                            tint = HybridColors.MutedSilver,
                            modifier = Modifier.size(15.dp)
                        )
                    }
                }
            }
        }

        // 5. Ultra-slim Floating Keyboard / Skydive Command Bar pinned above soft keyboard
        if (!macOpen) AnimatedVisibility(
            visible = imeDockOpen,
            enter = slideInVertically(tween(180)) { it } + fadeIn(tween(150)),
            exit = slideOutVertically(tween(150)) { it } + fadeOut(tween(120)),
            modifier = Modifier.align(Alignment.BottomCenter)
        ) {
            FloatingImeDock(
                skyEngine = state.skyEngine,
                onSelectSky = onSelectSky,
                skydiveTarget = imeSkydiveMode,
                focusTrigger = imeFocusSeq,
                onToggleTarget = onToggleImeTarget,
                onOpenMac = onOpenMac,
                onSendTextToMac = onSendTextToMac,
                onSendTextToSkydive = onSendTextToSkydive,
                onSendKey = onSendKey,
                onSendHotkey = onSendHotkey,
                onDismiss = onCloseImeDock
            )
        }

        // 5.5 Non-intrusive 1-Tap Keyboard Pill when Mac reports a text field is focused
        AnimatedVisibility(
            visible = showFocusImePill && !imeDockOpen && !state.skydive.isListening && !showGestureGuide,
            enter = slideInVertically(tween(180)) { it } + fadeIn(tween(150)),
            exit = fadeOut(tween(220)),
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .padding(bottom = 26.dp)
        ) {
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xE00B0C0E))
                    .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(999.dp))
                    .clickable {
                        HybridHaptics.tick(context)
                        showFocusImePill = false
                        onOpenImeDock(false)
                    }
                    .padding(horizontal = 16.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp)
            ) {
                Icon(
                    imageVector = Icons.Rounded.Keyboard,
                    contentDescription = "输入文字",
                    tint = HybridColors.PureWhite,
                    modifier = Modifier.size(16.dp)
                )
                Text(
                    text = "轻点输入文字",
                    style = HybridTypography.Whisper.copy(fontSize = 12.5.sp)
                )
            }
        }

        // 6. Hybrid A+B Signature: Liquid Glass Iridescent Edge Glow (ONLY while Skydive mic is live)
        AnimatedVisibility(
            visible = state.skydive.isListening,
            enter = fadeIn(tween(180)),
            exit = fadeOut(tween(260)),
            modifier = Modifier.fillMaxSize()
        ) {
            SkydiveLiquidEdgeGlow(
                amplitude = state.skydive.amplitude,
                onCancel = onCancelSky,
                portrait = isPortraitWorkstation,
                onTapToStop = {
                    HybridHaptics.tick(context)
                    onStopSkydiveVoice()
                }
            )
        }

        // 6.4 Subtle Zoom Control Pill (appears in top-left ONLY when desktop is zoomed > 1.12x)
        // Left segment toggles 1-finger full-2D viewport pan vs default Plan-B (vertical scroll + horizontal pan);
        // right segment resets zoom to 1.0x.
        val showZoomPill = zoomPill.visible && !showMac && !state.skydive.isListening && !showGestureGuide
        // Remove both hit targets immediately, even while the row is fading out.
        fun Modifier.pillClick(action: () -> Unit) =
            if (showZoomPill) clickable(onClick = action) else this
        AnimatedVisibility(
            visible = showZoomPill,
            enter = fadeIn(tween(150)),
            exit = fadeOut(tween(200)),
            modifier = Modifier
                .align(Alignment.TopStart)
                .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                .padding(top = 12.dp, start = 14.dp)
        ) {
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xCC0B0C0E))
                    .border(
                        1.dp,
                        if (viewportPanLocked) Color(0xFFE85D2A) else HybridColors.HairlineStrong,
                        RoundedCornerShape(999.dp)
                    ),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(topStart = 999.dp, bottomStart = 999.dp))
                        .background(if (viewportPanLocked) Color(0x33E85D2A) else Color.Transparent)
                        .pillClick {
                            HybridHaptics.tick(context)
                            zoomPill.onModeToggle()
                            viewportPanLocked = !viewportPanLocked
                            actionFeedbackText = if (viewportPanLocked) "单指自由移屏" else "纵滑滚内容 · 横滑移视野"
                            actionFeedbackStamp = System.currentTimeMillis()
                        }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(6.dp)
                            .clip(CircleShape)
                            .background(if (viewportPanLocked) Color(0xFFE85D2A) else Color(0xFF4ADE80))
                    )
                    Text(
                        text = if (viewportPanLocked) "移屏" else "滚内容",
                        style = HybridTypography.TelemetryMono.copy(
                            color = if (viewportPanLocked) Color(0xFFFFB499) else HybridColors.PureWhite
                        )
                    )
                }
                Box(
                    modifier = Modifier
                        .width(1.dp)
                        .height(14.dp)
                        .background(HybridColors.HairlineStrong)
                )
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(topEnd = 999.dp, bottomEnd = 999.dp))
                        .pillClick {
                            HybridHaptics.tick(context)
                            viewportPanLocked = false
                            zoomPill.dismiss()
                            gestures.resetZoom()
                        }
                        .padding(horizontal = 10.dp, vertical = 6.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text(
                        text = String.format(java.util.Locale.US, "%.1f× · 复原", state.zoomScale),
                        style = HybridTypography.TelemetryMono.copy(color = HybridColors.PureWhite)
                    )
                }
            }
        }

        // 6.5 Instant Copy/Paste/Select-All Micro Bar (top-center in Landscape; in Portrait Workstation it floats in thumb-zone!)
        AnimatedVisibility(
            visible = !isPortraitWorkstation && showSelectionBar && !state.skydive.isListening && !imeDockOpen && !showGestureGuide,
            enter = fadeIn(tween(150)),
            exit = fadeOut(tween(260)),
            modifier = Modifier
                .align(Alignment.TopCenter)
                .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                .padding(top = 12.dp)
        ) {
            SelectionActions(latch) { _, combo ->
                onSendHotkey(combo)
                showSelectionBar = false
            }
        }

        // 7. Live Network HUD Pill (stays visible when user enables "网络浮窗", otherwise briefly on connect/mode change)
        AnimatedVisibility(
            visible = (state.showHudOverlay || showConnectBadge) && !state.skydive.isListening && !showGestureGuide && !imeDockOpen,
            enter = fadeIn(tween(200)),
            exit = fadeOut(tween(600)),
            modifier = Modifier
                .align(Alignment.TopEnd)
                .windowInsetsPadding(WindowInsets.displayCutout.union(WindowInsets.statusBars))
                .padding(top = 12.dp, end = 14.dp)
        ) {
            val t = state.telemetry
            val dotColor = when {
                t.lossPercent >= 3f || t.rttMs >= 60 -> HybridColors.LeicaRed
                t.lossPercent >= 0.8f || t.rttMs >= 25 -> Color(0xFFF5A623)
                else -> HybridColors.LiveEmerald
            }
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xC00B0C0E))
                    .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(999.dp))
                    .padding(horizontal = 11.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Box(
                    modifier = Modifier
                        .size(5.dp)
                        .clip(CircleShape)
                        .background(dotColor)
                )
                Text(
                    text = t.compactHudLine(),
                    style = HybridTypography.TelemetryMono.copy(color = HybridColors.PureWhite)
                )
            }
        }

        // 8. First-time Whisper Gesture Guide
        AnimatedVisibility(
            visible = showGestureGuide,
            enter = fadeIn(tween(220)),
            exit = fadeOut(tween(220)),
            modifier = Modifier.fillMaxSize()
        ) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(Color(0x99000000))
                    .clickable {
                        HybridHaptics.tick(context)
                        onDismissGestureGuide()
                    },
                contentAlignment = Alignment.Center
            ) {
                Column(
                    modifier = Modifier
                        .padding(horizontal = 24.dp)
                        .widthIn(max = 340.dp)
                        .clip(RoundedCornerShape(22.dp))
                        .background(HybridColors.ObsidianDrawer)
                        .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(22.dp))
                        .padding(horizontal = 22.dp, vertical = 22.dp),
                    verticalArrangement = Arrangement.spacedBy(14.dp)
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(7.dp)
                                .clip(CircleShape)
                                .background(HybridColors.LeicaRed)
                        )
                        Text(
                            text = "躺姿操控速览",
                            style = HybridTypography.DisplayTitle.copy(fontSize = 18.sp)
                        )
                    }

                    GuideItemRow(
                        icon = Icons.Rounded.TouchApp,
                        title = "指哪点哪 · 滑动滚屏 · 按住拖选",
                        desc = "轻点点击、单指直接滑屏滚动；按住微震后拖动即可划选文字并弹复制条，原地按住约半秒松手为右键"
                    )
                    GuideItemRow(
                        icon = Icons.Rounded.ZoomIn,
                        title = "丝滑 4K 质心缩放",
                        desc = "双指捏合围绕指尖丝滑放大缩小，放手带弹簧回弹，左上角可一键复原"
                    )
                    GuideItemRow(
                        icon = Icons.Rounded.GraphicEq,
                        title = "直接说话指挥 Skydive",
                        desc = "点右侧红标或长按音量下键直接说话，说完自动转文字发给 Mac Skydive 执行"
                    )
                    GuideItemRow(
                        icon = Icons.Rounded.Keyboard,
                        title = "极简悬浮键盘条",
                        desc = "点右侧键盘图标直接在底边呼出，不挡桌面、退格与快捷键直通 Mac"
                    )

                    Spacer(modifier = Modifier.height(2.dp))

                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(HybridColors.PureWhite)
                            .clickable {
                                HybridHaptics.click(context)
                                onDismissGestureGuide()
                            }
                            .padding(vertical = 11.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = "开始操控",
                            color = HybridColors.PitchBlack,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun GuideItemRow(
    icon: ImageVector,
    title: String,
    desc: String
) {
    Row(
        verticalAlignment = Alignment.Top,
        horizontalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        Box(
            modifier = Modifier
                .size(30.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(HybridColors.ObsidianSurface)
                .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(8.dp)),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = HybridColors.PureWhite,
                modifier = Modifier.size(16.dp)
            )
        }
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = title,
                style = HybridTypography.SegmentLabel.copy(fontSize = 13.sp)
            )
            Text(
                text = desc,
                style = HybridTypography.TileLabel.copy(fontSize = 11.5.sp, lineHeight = 16.sp)
            )
        }
    }
}

@Composable
private fun SkydiveLiquidEdgeGlow(
    amplitude: Float,
    onCancel: () -> Unit,
    portrait: Boolean,
    onTapToStop: () -> Unit
) {
    val smoothAmp by animateFloatAsState(
        targetValue = amplitude.coerceIn(0f, 1f),
        animationSpec = tween(durationMillis = 90, easing = FastOutSlowInEasing),
        label = "voice_amp"
    )

    Box(modifier = Modifier.fillMaxSize()) {
        Canvas(modifier = Modifier.fillMaxSize()) {
            val stroke = (1.5f + smoothAmp * 2f).dp.toPx()
            drawRoundRect(
                color = Color(0xFFE85D2A),
                topLeft = Offset(stroke / 2, stroke / 2),
                size = Size((size.width - stroke).coerceAtLeast(0f), (size.height - stroke).coerceAtLeast(0f)),
                cornerRadius = CornerRadius(24.dp.toPx()),
                alpha = 0.45f + 0.42f * smoothAmp,
                style = Stroke(stroke)
            )
        }
        Row(
            Modifier.align(Alignment.BottomCenter).padding(bottom = if (portrait) 84.dp else 24.dp)
                .clip(CircleShape).background(Color(0xF00E0F12)).padding(horizontal = 10.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Box(Modifier.size((6f + smoothAmp * 6f).dp).clip(CircleShape).background(Color(0xFFE85D2A)))
            Text("轻点发送", Modifier.clickable(onClick = onTapToStop).padding(12.dp),
                color = Color.White, fontSize = 13.sp)
            Text("✕ 取消", Modifier.clickable(onClick = onCancel).padding(12.dp),
                color = Color(0xFFFFA77F), fontSize = 13.sp)
        }
    }
}

@Composable
private fun QuickMacActionChip(
    label: String,
    shortcut: String,
    accent: Boolean = false,
    onClick: () -> Unit
) {
    Column(
        modifier = Modifier
            .clip(RoundedCornerShape(10.dp))
            .background(if (accent) HybridColors.LeicaRedSoft else HybridColors.ObsidianSurface)
            .border(
                1.dp,
                if (accent) HybridColors.LeicaRed.copy(alpha = 0.7f) else HybridColors.HairlineBorder,
                RoundedCornerShape(10.dp)
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(1.dp)
    ) {
        Text(
            text = label,
            color = HybridColors.PureWhite,
            fontSize = 11.5.sp,
            fontWeight = FontWeight.Medium,
            maxLines = 1
        )
        Text(
            text = shortcut,
            style = HybridTypography.TelemetryMono.copy(
                color = if (accent) HybridColors.LeicaRed else HybridColors.DimSlate,
                fontSize = 9.sp
            ),
            maxLines = 1
        )
    }
}

@Composable
internal fun SelectionActions(latch: DragLatch, onAction: (String, String) -> Unit) {
    val context = LocalContext.current
    Row(
        modifier = Modifier
            .widthIn(max = 320.dp)
            .fillMaxWidth()
            .clip(RoundedCornerShape(999.dp))
            .background(Color(0xEB0B0C0E))
            .border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(999.dp))
            .padding(horizontal = 6.dp, vertical = 4.dp)
    ) {
        listOf("复制 ⌘C" to "cmd+c", "剪切 ⌘X" to "cmd+x", "粘贴 ⌘V" to "cmd+v", "全选 ⌘A" to "cmd+a")
            .forEach { (label, combo) ->
                Box(
                    modifier = Modifier.weight(1f).clip(RoundedCornerShape(999.dp))
                        .clickable {
                            HybridHaptics.click(context)
                            latch.release()
                            onAction(label, combo)
                        }
                        .padding(vertical = 7.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(label, style = HybridTypography.Whisper, maxLines = 1)
                }
            }
    }
}
