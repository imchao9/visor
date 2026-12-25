package com.visor.app.ui.screens

import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.unit.IntSize
import com.visor.app.data.ComputerUseActionDto
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.hypot

// Maximum elapsed time from a tap to a second tap or the start of a double-tap drag.
internal const val REMOTE_DOUBLE_TAP_WINDOW_MS = 220L
internal const val REMOTE_DOUBLE_TAP_DRAG_WINDOW_MS = 220L

// Convert these touch radii to pixels using the current density before classifying taps.
internal const val REMOTE_DIRECT_DOUBLE_TAP_RADIUS_DP = 22f
internal const val REMOTE_TRACKPAD_DOUBLE_TAP_RADIUS_DP = 28f
// Relative mode also limits cursor movement in normalized remote screen coordinates.
internal const val REMOTE_POINTER_DOUBLE_TAP_NORM_TOLERANCE = 0.008f

// Minimum movement thresholds in dp leave room for thumb jitter at gesture start.
internal const val REMOTE_TRACKPAD_MOVE_SLOP_MIN_DP = 8f
internal const val REMOTE_LANDSCAPE_DIRECT_DRAG_SLOP_MIN_DP = 12f
internal const val REMOTE_DOUBLE_TAP_DRAG_SLOP_MIN_DP = 10f

/**
 * Classifies taps using caller-supplied monotonic time, touch pixels, and normalized cursor coordinates.
 * Reset the sequence when an intervening gesture or explicit button action consumes the input.
 */
internal class RemoteTapClassifier {
    private var lastTapAtMs = 0L
    private var lastTapTouchPos = Offset.Zero
    private var lastTapPointerNorm = Offset.Zero

    fun reset() {
        lastTapAtMs = 0L
        lastTapTouchPos = Offset.Zero
        lastTapPointerNorm = Offset.Zero
    }

    fun isDoubleTapDragCandidate(
        nowMs: Long,
        touchPos: Offset,
        pointerNorm: Offset,
        maxTouchDistPx: Float,
        isPointerRelative: Boolean
    ): Boolean =
        matchesPreviousTap(nowMs, touchPos, maxTouchDistPx, REMOTE_DOUBLE_TAP_DRAG_WINDOW_MS) &&
            (!isPointerRelative || pointerDistance(pointerNorm) <= REMOTE_POINTER_DOUBLE_TAP_NORM_TOLERANCE)

    fun classifyTap(
        nowMs: Long,
        touchPos: Offset,
        pointerNorm: Offset,
        maxTouchDistPx: Float,
        isPointerRelative: Boolean,
        allowDoubleTap: Boolean = true
    ): String {
        val pointerTolerance = if (isPointerRelative) REMOTE_POINTER_DOUBLE_TAP_NORM_TOLERANCE else 0.035f
        if (allowDoubleTap &&
            matchesPreviousTap(nowMs, touchPos, maxTouchDistPx, REMOTE_DOUBLE_TAP_WINDOW_MS) &&
            pointerDistance(pointerNorm) <= pointerTolerance
        ) {
            reset()
            return "double_click"
        }

        lastTapAtMs = nowMs
        lastTapTouchPos = touchPos
        lastTapPointerNorm = pointerNorm
        return "click"
    }

    private fun matchesPreviousTap(nowMs: Long, touchPos: Offset, maxTouchDistPx: Float, windowMs: Long): Boolean =
        lastTapAtMs > 0L && nowMs - lastTapAtMs in 0L..windowMs &&
            hypot(touchPos.x - lastTapTouchPos.x, touchPos.y - lastTapTouchPos.y) <= maxTouchDistPx

    private fun pointerDistance(pointerNorm: Offset): Float =
        hypot(pointerNorm.x - lastTapPointerNorm.x, pointerNorm.y - lastTapPointerNorm.y)
}

// Adaptive vsync-friendly monotonic pointer coalescing intervals (nanoseconds):
// - 7.5ms on UDP LAN cleanly passes every 120Hz display frame (8.33ms) without 7ms-vs-8ms beat-skipping.
// - 11ms on UDP P2P and 15ms on Cloud WS keep continuous drags responsive without saturating WAN queues.
internal const val POINTER_COALESCE_UDP_LAN_NS = 7_500_000L
internal const val POINTER_COALESCE_UDP_P2P_NS = 11_000_000L
internal const val POINTER_COALESCE_CLOUD_WS_NS = 15_000_000L

internal const val POINTER_COALESCE_UDP_LAN_MS = 8L
internal const val POINTER_COALESCE_UDP_P2P_MS = 11L
internal const val POINTER_COALESCE_CLOUD_WS_MS = 15L

// Local pointer prediction & critically-damped smoothing constants:
internal const val POINTER_PREDICT_LEAD_LAN_MS = 6.5f
internal const val POINTER_PREDICT_LEAD_WAN_MS = 10.5f
internal const val POINTER_PREDICT_DIRECT_DRAG_LEAD_MS = 2.5f
internal const val POINTER_PREDICT_MAX_OFFSET_NORM = 0.018f
internal const val POINTER_INTERP_TAU_DIRECT_MS = 3.0f
internal const val POINTER_INTERP_TAU_RELATIVE_MS = 4.8f
internal const val POINTER_FADE_HOLD_MS = 360f
internal const val POINTER_FADE_DURATION_MS = 220f

// Zoomed 1-finger canvas pan deceleration constants (frame-rate independent):
internal const val PAN_FLING_MIN_SPEED_PX = 160f
internal const val PAN_FLING_MAX_SPEED_PX = 5200f
internal const val PAN_FLING_STOP_SPEED_PX = 28f
internal const val PAN_FLING_DECAY_PER_SEC = 5.8f

// Deterministic click-first scroll step + weak-network-adaptive hold-repeat cadence:
internal const val SCROLL_TAP_STEP_UNITS = 7
internal const val SCROLL_HOLD_STEP_UNITS = 6
internal const val SCROLL_SWIPE_STEP_UNITS = 6
internal const val SCROLL_HOLD_INITIAL_DELAY_MS = 340L
internal const val SCROLL_HOLD_REPEAT_LAN_MS = 150L
internal const val SCROLL_HOLD_REPEAT_P2P_MS = 185L
internal const val SCROLL_HOLD_REPEAT_CLOUD_MS = 240L

internal fun adaptivePointerIntervalNs(transportLabel: String): Long = when {
    transportLabel.startsWith("UDP LAN", ignoreCase = true) -> POINTER_COALESCE_UDP_LAN_NS
    transportLabel.startsWith("UDP", ignoreCase = true) -> POINTER_COALESCE_UDP_P2P_NS
    else -> POINTER_COALESCE_CLOUD_WS_NS
}

internal fun adaptivePointerIntervalMs(transportLabel: String): Long = when {
    transportLabel.startsWith("UDP LAN", ignoreCase = true) -> POINTER_COALESCE_UDP_LAN_MS
    transportLabel.startsWith("UDP", ignoreCase = true) -> POINTER_COALESCE_UDP_P2P_MS
    else -> POINTER_COALESCE_CLOUD_WS_MS
}

internal fun adaptivePredictLeadMs(transportLabel: String): Float = when {
    transportLabel.startsWith("UDP LAN", ignoreCase = true) -> POINTER_PREDICT_LEAD_LAN_MS
    else -> POINTER_PREDICT_LEAD_WAN_MS
}

internal fun adaptiveScrollHoldIntervalMs(transportLabel: String): Long = when {
    transportLabel.startsWith("UDP LAN", ignoreCase = true) -> SCROLL_HOLD_REPEAT_LAN_MS
    transportLabel.startsWith("UDP", ignoreCase = true) -> SCROLL_HOLD_REPEAT_P2P_MS
    else -> SCROLL_HOLD_REPEAT_CLOUD_MS
}

/**
 * Draw-phase-friendly viewport & pointer motion state holder.
 * High-frequency mutations (120Hz pan, pinch-zoom, cursor move/drag, local cursor alpha fade)
 * are read ONLY inside graphicsLayer { ... } and Canvas DrawScope lambdas, preventing full-screen
 * Compose recomposition storms during dragging and zoomed canvas panning.
 */
@Stable
internal class RemoteViewportState {
    var zoomScale by mutableFloatStateOf(1f)
    var panOffset by mutableStateOf(Offset.Zero)
    var canvasSize by mutableStateOf(IntSize(1, 1))
    var viewportSize by mutableStateOf(IntSize(1, 1))

    // Authoritative target cursor position in remote normalized [0, 1] coordinates
    var pointerX by mutableFloatStateOf(0.5f)
    var pointerY by mutableFloatStateOf(0.5f)

    // Locally predicted & smoothly interpolated display-frame cursor position [0, 1]
    var visualPointerX by mutableFloatStateOf(0.5f)
    var visualPointerY by mutableFloatStateOf(0.5f)

    // Draw-phase-only active-motion overlay opacity [0, 1] (1f while moving, smoothly fades to 0f after settle)
    var visualPointerAlpha by mutableFloatStateOf(0f)

    var isDirectDragging by mutableStateOf(false)
    var isPointerActive by mutableStateOf(false)
    var needsVisualSettle by mutableStateOf(false)
    var tapRippleNorm by mutableStateOf<Offset?>(null)

    // Plain non-state motion tracking fields (zero snapshot overhead)
    private var velNormX = 0f
    private var velNormY = 0f
    private var lastSampleUptimeMs = 0L
    private var lastSampleSystemNanos = 0L
    private var lastFrameNanos = 0L
    private var settleElapsedMs = 0f

    fun clampPan(raw: Offset, scale: Float): Offset {
        val vw = viewportSize.width.coerceAtLeast(1).toFloat()
        val vh = viewportSize.height.coerceAtLeast(1).toFloat()
        val maxPanX = ((canvasSize.width * scale - vw) / 2f).coerceAtLeast(0f)
        val maxPanY = ((canvasSize.height * scale - vh) / 2f).coerceAtLeast(0f)
        return Offset(
            x = raw.x.coerceIn(-maxPanX, maxPanX),
            y = raw.y.coerceIn(-maxPanY, maxPanY)
        )
    }

    /**
     * Focal-point preserving pinch zoom pan computation: keeps the content under the two-finger
     * centroid anchored smoothly while simultaneously zooming and panning.
     */
    fun computePinchPan(
        oldScale: Float,
        newScale: Float,
        oldCentroid: Offset,
        newCentroid: Offset,
        fallbackPanDelta: Offset
    ): Offset {
        if (newScale <= 1.02f) return Offset.Zero
        if (oldCentroid == Offset.Unspecified || newCentroid == Offset.Unspecified || oldScale <= 0.01f) {
            return clampPan(panOffset + fallbackPanDelta, newScale)
        }
        val center = Offset(
            x = viewportSize.width.coerceAtLeast(1) / 2f,
            y = viewportSize.height.coerceAtLeast(1) / 2f
        )
        val contentOffset = (oldCentroid - center - panOffset) / oldScale
        val rawNextPan = newCentroid - center - contentOffset * newScale
        return clampPan(rawNextPan, newScale)
    }

    fun computePortraitFillScale(): Float {
        val ch = canvasSize.height.coerceAtLeast(1).toFloat()
        val vh = viewportSize.height.coerceAtLeast(1).toFloat()
        return if (vh > ch * 1.12f) {
            // Readable height-fit capped at 2.15x so ~47%+ of Mac width remains visible with zero vertical clipping
            (vh / ch).coerceIn(1.35f, 2.15f)
        } else {
            1.75f
        }
    }

    fun toNorm(pos: Offset, explicitViewport: IntSize = viewportSize): Offset = viewportPxToRemoteNorm(
        pos = pos,
        viewportSize = explicitViewport,
        canvasSize = canvasSize,
        zoomScale = zoomScale,
        panOffset = panOffset
    )

    fun normToScreenPx(nx: Float, ny: Float): Offset {
        val cw = canvasSize.width.coerceAtLeast(1).toFloat()
        val ch = canvasSize.height.coerceAtLeast(1).toFloat()
        val padX = ((viewportSize.width - cw) / 2f).coerceAtLeast(0f)
        val padY = ((viewportSize.height - ch) / 2f).coerceAtLeast(0f)
        val sx = padX + cw / 2f + (nx * cw - cw / 2f) * zoomScale + panOffset.x
        val sy = padY + ch / 2f + (ny * ch - ch / 2f) * zoomScale + panOffset.y
        return Offset(sx, sy)
    }

    fun autoFollowCursorInViewport(nx: Float, ny: Float) {
        if (zoomScale > 1.08f && canvasSize.width > 1 && viewportSize.width > 1) {
            val vw = viewportSize.width.toFloat()
            val vh = viewportSize.height.toFloat()
            val cw = canvasSize.width.toFloat()
            val ch = canvasSize.height.toFloat()
            val padX = ((vw - cw) / 2f).coerceAtLeast(0f)
            val padY = ((vh - ch) / 2f).coerceAtLeast(0f)
            val screenX = padX + panOffset.x + cw / 2f + (nx - 0.5f) * cw * zoomScale
            val screenY = padY + panOffset.y + ch / 2f + (ny - 0.5f) * ch * zoomScale
            val marginX = vw * 0.14f
            val marginY = vh * 0.14f
            var dx = 0f
            var dy = 0f
            if (screenX < marginX) dx = marginX - screenX
            else if (screenX > vw - marginX) dx = (vw - marginX) - screenX
            if (screenY < marginY) dy = marginY - screenY
            else if (screenY > vh - marginY) dy = (vh - marginY) - screenY
            if (dx != 0f || dy != 0f) {
                panOffset = clampPan(Offset(panOffset.x + dx, panOffset.y + dy), zoomScale)
            }
        }
    }

    fun beginPointerMotion(startX: Float, startY: Float, isDrag: Boolean, uptimeMs: Long) {
        val cx = startX.coerceIn(0f, 1f)
        val cy = startY.coerceIn(0f, 1f)
        pointerX = cx
        pointerY = cy
        visualPointerX = cx
        visualPointerY = cy
        visualPointerAlpha = 1f
        velNormX = 0f
        velNormY = 0f
        lastSampleUptimeMs = uptimeMs
        lastSampleSystemNanos = System.nanoTime()
        lastFrameNanos = 0L
        settleElapsedMs = 0f
        isDirectDragging = isDrag
        isPointerActive = true
        needsVisualSettle = true
    }

    fun onPointerSample(xNorm: Float, yNorm: Float, uptimeMs: Long) {
        val cx = xNorm.coerceIn(0f, 1f)
        val cy = yNorm.coerceIn(0f, 1f)
        val dx = cx - pointerX
        val dy = cy - pointerY
        val dtMs = (uptimeMs - lastSampleUptimeMs).coerceAtLeast(0L)
        if (lastSampleUptimeMs > 0L && dtMs in 1L..80L) {
            val dtSec = (dtMs / 1000f).coerceAtLeast(0.002f)
            val instVx = (dx / dtSec).coerceIn(-6.5f, 6.5f)
            val instVy = (dy / dtSec).coerceIn(-6.5f, 6.5f)
            velNormX = velNormX * 0.50f + instVx * 0.50f
            velNormY = velNormY * 0.50f + instVy * 0.50f
        } else if (dtMs > 80L) {
            velNormX *= 0.25f
            velNormY *= 0.25f
        }
        pointerX = cx
        pointerY = cy
        visualPointerAlpha = 1f
        settleElapsedMs = 0f
        lastSampleUptimeMs = uptimeMs
        lastSampleSystemNanos = System.nanoTime()
        if (!isPointerActive) isPointerActive = true
        needsVisualSettle = true
    }

    fun finishPointerMotion(finalX: Float = pointerX, finalY: Float = pointerY) {
        val fx = finalX.coerceIn(0f, 1f)
        val fy = finalY.coerceIn(0f, 1f)
        pointerX = fx
        pointerY = fy
        velNormX = 0f
        velNormY = 0f
        lastSampleUptimeMs = 0L
        lastSampleSystemNanos = 0L
        settleElapsedMs = 0f
        isDirectDragging = false
        isPointerActive = false
        // Keep needsVisualSettle = true briefly so visualPointer converges smoothly onto exact (fx, fy)
        // and fades cleanly while the Mac video cursor catches up (0 abrupt jump, 0% idle CPU once done).
        needsVisualSettle = visualPointerAlpha > 0.01f || hypot(fx - visualPointerX, fy - visualPointerY) > 0.0003f
        if (!needsVisualSettle) {
            visualPointerX = fx
            visualPointerY = fy
            visualPointerAlpha = 0f
            lastFrameNanos = 0L
        }
    }

    fun snapPointerExact(xNorm: Float, yNorm: Float) {
        val fx = xNorm.coerceIn(0f, 1f)
        val fy = yNorm.coerceIn(0f, 1f)
        pointerX = fx
        pointerY = fy
        visualPointerX = fx
        visualPointerY = fy
        visualPointerAlpha = 0f
        velNormX = 0f
        velNormY = 0f
        settleElapsedMs = 0f
        lastFrameNanos = 0L
        isDirectDragging = false
        isPointerActive = false
        needsVisualSettle = false
    }

    fun resetViewport(resetPointer: Boolean = true) {
        zoomScale = 1f
        panOffset = Offset.Zero
        if (resetPointer) {
            snapPointerExact(0.5f, 0.5f)
        } else {
            snapPointerExact(pointerX, pointerY)
        }
    }

    /**
     * Advances local visual pointer prediction + critically-damped interpolation + settle alpha fade
     * by one display vsync frame. Returns true if another frame tick is needed, false once fully idle.
     */
    fun stepVisualFrame(frameNanos: Long, leadMs: Float): Boolean {
        val dtMs = if (lastFrameNanos > 0L) {
            ((frameNanos - lastFrameNanos) / 1_000_000f).coerceIn(1f, 33f)
        } else {
            8.33f
        }
        lastFrameNanos = frameNanos

        val nowNanos = System.nanoTime()
        val idleMs = if (lastSampleSystemNanos > 0L) {
            ((nowNanos - lastSampleSystemNanos) / 1_000_000f).coerceAtLeast(0f)
        } else {
            999f
        }

        // Decay velocity cleanly when finger slows down or holds steady so prediction never overshoots.
        val pauseAtten = if (idleMs > 16f) exp(-(idleMs - 16f) / 14f) else 1f
        if (idleMs > 28f) {
            val vDecay = exp(-dtMs / 16f)
            velNormX *= vDecay
            velNormY *= vDecay
        }

        val effLeadMs = if (isDirectDragging) {
            minOf(leadMs, POINTER_PREDICT_DIRECT_DRAG_LEAD_MS)
        } else {
            leadMs
        }

        var leadX = 0f
        var leadY = 0f
        if (isPointerActive && effLeadMs > 0f) {
            val leadSec = (effLeadMs / 1000f) * pauseAtten
            leadX = velNormX * leadSec
            leadY = velNormY * leadSec
            val mag = hypot(leadX, leadY)
            if (mag > POINTER_PREDICT_MAX_OFFSET_NORM && mag > 1e-6f) {
                val cap = POINTER_PREDICT_MAX_OFFSET_NORM / mag
                leadX *= cap
                leadY *= cap
            }
        }

        val targetX = (pointerX + leadX).coerceIn(0f, 1f)
        val targetY = (pointerY + leadY).coerceIn(0f, 1f)
        val tauMs = if (isDirectDragging) POINTER_INTERP_TAU_DIRECT_MS else POINTER_INTERP_TAU_RELATIVE_MS
        val alpha = 1f - exp(-dtMs / tauMs)
        visualPointerX = (visualPointerX + (targetX - visualPointerX) * alpha).coerceIn(0f, 1f)
        visualPointerY = (visualPointerY + (targetY - visualPointerY) * alpha).coerceIn(0f, 1f)

        if (isPointerActive) {
            visualPointerAlpha = 1f
            settleElapsedMs = 0f
            return true
        }

        val err = hypot(pointerX - visualPointerX, pointerY - visualPointerY)
        if (err < 0.00035f) {
            visualPointerX = pointerX
            visualPointerY = pointerY
        }

        settleElapsedMs += dtMs
        if (settleElapsedMs >= POINTER_FADE_HOLD_MS) {
            val fadeProgress = ((settleElapsedMs - POINTER_FADE_HOLD_MS) / POINTER_FADE_DURATION_MS).coerceIn(0f, 1f)
            visualPointerAlpha = 1f - fadeProgress
        }

        if (err < 0.00035f && visualPointerAlpha <= 0.01f) {
            visualPointerX = pointerX
            visualPointerY = pointerY
            visualPointerAlpha = 0f
            needsVisualSettle = false
            lastFrameNanos = 0L
            return false
        }
        return needsVisualSettle || visualPointerAlpha > 0.01f
    }
}

/**
 * Adaptive vsync-friendly monotonic pointer/drag coalescer:
 * - Accumulates relative displacement (dxNorm, dyNorm) and keeps only the latest target (xNorm, yNorm).
 * - Drops redundant intermediate points to prevent queue buildup and latency drift.
 * - Uses monotonic System.nanoTime() so 120Hz frames pass cleanly without ms-rounding beat-aliasing.
 * - Never delays the first mouse_drag right after mouse_down.
 * - Guarantees exact final coordinate alignment on mouse_up / gesture end with monotonic sequence IDs.
 */
internal class PointerInputCoalescer(
    private val scope: CoroutineScope,
    private val getDisplayIndex: () -> Int,
    private val getTransportLabel: () -> String,
    private val isViewOnly: () -> Boolean,
    private val onBlockedViewOnly: () -> Unit,
    private val onSendInput: (ComputerUseActionDto) -> Unit
) {
    private var seqCounter = 0L
    private var pendingAction: String? = null
    private var pendingX = 0.5f
    private var pendingY = 0.5f
    private var accumDx = 0f
    private var accumDy = 0f
    private var hasPending = false
    private var lastEmitAtNanos = 0L
    private var lastSentX = -1f
    private var lastSentY = -1f
    private var trailingFlushJob: Job? = null

    private fun nextSeq(): Long {
        seqCounter += 1L
        return seqCounter
    }

    fun emitDiscrete(action: String, xNorm: Double, yNorm: Double) {
        if (isViewOnly()) {
            onBlockedViewOnly()
            return
        }
        if (action in setOf("click", "double_click", "right_click", "mouse_down")) {
            cancelPending()
        } else if (hasPending) {
            emitPendingNow(System.nanoTime())
        }
        val cx = xNorm.coerceIn(0.0, 1.0)
        val cy = yNorm.coerceIn(0.0, 1.0)
        if (action == "mouse_down") {
            lastSentX = cx.toFloat()
            lastSentY = cy.toFloat()
            // Allow the very first mouse_drag after mouse_down to transmit immediately with 0ms delay!
            lastEmitAtNanos = 0L
        } else if (action == "mouse_up") {
            lastSentX = cx.toFloat()
            lastSentY = cy.toFloat()
            lastEmitAtNanos = System.nanoTime()
        }
        onSendInput(
            ComputerUseActionDto(
                action = action,
                display = getDisplayIndex(),
                xNorm = cx,
                yNorm = cy,
                seq = nextSeq()
            )
        )
    }

    fun enqueueContinuous(
        action: String,
        xNorm: Float,
        yNorm: Float,
        dxNorm: Float,
        dyNorm: Float,
        nowNanos: Long = System.nanoTime()
    ) {
        if (isViewOnly()) return
        if (hasPending && pendingAction != action) {
            emitPendingNow(nowNanos)
        }
        val cx = xNorm.coerceIn(0f, 1f)
        val cy = yNorm.coerceIn(0f, 1f)
        pendingAction = action
        pendingX = cx
        pendingY = cy
        accumDx += dxNorm
        accumDy += dyNorm
        hasPending = true

        val intervalNs = adaptivePointerIntervalNs(getTransportLabel())
        val elapsedNs = if (lastEmitAtNanos > 0L) (nowNanos - lastEmitAtNanos) else intervalNs
        if (elapsedNs >= intervalNs) {
            trailingFlushJob?.cancel()
            trailingFlushJob = null
            emitPendingNow(nowNanos)
        } else if (trailingFlushJob == null || trailingFlushJob?.isActive != true) {
            val waitMs = ((intervalNs - elapsedNs + 999_999L) / 1_000_000L).coerceAtLeast(1L)
            trailingFlushJob = scope.launch {
                delay(waitMs)
                if (hasPending) {
                    emitPendingNow(System.nanoTime())
                }
            }
        }
    }

    /**
     * Flushes any coalesced trailing drag point to the exact final coordinate, then immediately
     * dispatches mouse_up at that identical final coordinate so releasing never suffers drop offset.
     */
    fun flushAndFinishDrag(finalX: Float, finalY: Float) {
        if (isViewOnly()) {
            cancelPending()
            return
        }
        trailingFlushJob?.cancel()
        trailingFlushJob = null

        val cx = finalX.coerceIn(0f, 1f)
        val cy = finalY.coerceIn(0f, 1f)
        val needsFinalDrag = hasPending ||
            abs(cx - lastSentX) > 0.00015f ||
            abs(cy - lastSentY) > 0.00015f

        if (needsFinalDrag) {
            val remDx = when {
                hasPending -> accumDx + (cx - pendingX)
                lastSentX >= 0f -> cx - lastSentX
                else -> 0f
            }
            val remDy = when {
                hasPending -> accumDy + (cy - pendingY)
                lastSentY >= 0f -> cy - lastSentY
                else -> 0f
            }
            hasPending = false
            pendingAction = null
            accumDx = 0f
            accumDy = 0f
            onSendInput(
                ComputerUseActionDto(
                    action = "mouse_drag",
                    display = getDisplayIndex(),
                    xNorm = cx.toDouble(),
                    yNorm = cy.toDouble(),
                    dxNorm = remDx.toDouble(),
                    dyNorm = remDy.toDouble(),
                    seq = nextSeq()
                )
            )
        } else {
            cancelPending()
        }

        onSendInput(
            ComputerUseActionDto(
                action = "mouse_up",
                display = getDisplayIndex(),
                xNorm = cx.toDouble(),
                yNorm = cy.toDouble(),
                seq = nextSeq()
            )
        )
        lastSentX = cx
        lastSentY = cy
        lastEmitAtNanos = System.nanoTime()
    }

    fun flushAndFinishMove(finalX: Float, finalY: Float, action: String = "move") {
        if (isViewOnly()) {
            cancelPending()
            return
        }
        trailingFlushJob?.cancel()
        trailingFlushJob = null

        val cx = finalX.coerceIn(0f, 1f)
        val cy = finalY.coerceIn(0f, 1f)
        val needsFinal = hasPending ||
            abs(cx - lastSentX) > 0.00015f ||
            abs(cy - lastSentY) > 0.00015f

        if (needsFinal) {
            val remDx = when {
                hasPending -> accumDx + (cx - pendingX)
                lastSentX >= 0f -> cx - lastSentX
                else -> 0f
            }
            val remDy = when {
                hasPending -> accumDy + (cy - pendingY)
                lastSentY >= 0f -> cy - lastSentY
                else -> 0f
            }
            hasPending = false
            pendingAction = null
            accumDx = 0f
            accumDy = 0f
            onSendInput(
                ComputerUseActionDto(
                    action = action,
                    display = getDisplayIndex(),
                    xNorm = cx.toDouble(),
                    yNorm = cy.toDouble(),
                    dxNorm = remDx.toDouble(),
                    dyNorm = remDy.toDouble(),
                    seq = nextSeq()
                )
            )
            lastSentX = cx
            lastSentY = cy
            lastEmitAtNanos = System.nanoTime()
        }
    }

    fun cancelPending() {
        trailingFlushJob?.cancel()
        trailingFlushJob = null
        hasPending = false
        pendingAction = null
        accumDx = 0f
        accumDy = 0f
    }

    private fun emitPendingNow(nowNanos: Long) {
        val action = pendingAction ?: return
        val x = pendingX
        val y = pendingY
        val dx = accumDx
        val dy = accumDy
        hasPending = false
        pendingAction = null
        accumDx = 0f
        accumDy = 0f
        lastEmitAtNanos = nowNanos
        lastSentX = x
        lastSentY = y

        onSendInput(
            ComputerUseActionDto(
                action = action,
                display = getDisplayIndex(),
                xNorm = x.toDouble(),
                yNorm = y.toDouble(),
                dxNorm = dx.toDouble(),
                dyNorm = dy.toDouble(),
                seq = nextSeq()
            )
        )
    }
}
