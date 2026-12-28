package com.visor.app.v2.engine

import com.visor.app.data.ComputerUseActionDto
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.update
import kotlin.math.exp
import kotlin.math.hypot

internal fun pointerGain(speed: Float, action: String): Float =
    if (action == "mouse_drag") 0.72f + 0.88f * (1f - exp(-speed * 18f))
    else 1.05f + 0.75f * (1f - exp(-speed * 22f))

class GestureInputController(
    private val state: MutableStateFlow<VisorV2UiState>,
    private val send: (ComputerUseActionDto) -> Unit
) {
    private var scrollX = 0f
    private var scrollY = 0f
    private var dragging = false

    private fun pointer(action: String, dx: Float? = null, dy: Float? = null,
                        sx: Int = 0, sy: Int = 0) {
        val s = state.value
        send(ComputerUseActionDto(action, xNorm = s.cursorNormX.toDouble(),
            yNorm = s.cursorNormY.toDouble(), dxNorm = dx?.toDouble(), dyNorm = dy?.toDouble(),
            deltaX = sx, deltaY = sy))
    }

    private fun move(dx: Float, dy: Float, w: Float, h: Float, action: String) {
        if (w <= 0 || h <= 0 || !dx.isFinite() || !dy.isFinite()) return
        val before = state.value
        val ref = minOf(w, h)
        val desktopAspect = (before.desktopWidth.coerceAtLeast(1).toFloat() /
            before.desktopHeight.coerceAtLeast(1).toFloat()).coerceIn(0.4f, 3.0f)
        // Smooth isotropic Magic Trackpad feel: identical physical travel in X and Y, gentle acceleration.
        val speed = hypot(dx, dy) / ref
        val gain = pointerGain(speed, action)
        val normDx = (dx * gain) / (ref * desktopAspect.coerceAtLeast(1f))
        val normDy = (dy * gain) / ref
        val x = (before.cursorNormX + normDx).coerceIn(0f, 1f)
        val y = (before.cursorNormY + normDy).coerceIn(0f, 1f)
        state.update { it.copy(cursorNormX = x, cursorNormY = y) }
        pointer(action, x - before.cursorNormX, y - before.cursorNormY)
    }

    fun onSingleFingerDrag(dxPx: Float, dyPx: Float, viewW: Float, viewH: Float) =
        move(dxPx, dyPx, viewW, viewH, "move")

    fun onSingleFingerDrag(dxPx: Float, dyPx: Float, viewW: Int, viewH: Int) =
        onSingleFingerDrag(dxPx, dyPx, viewW.toFloat(), viewH.toFloat())

    fun onSingleTap() = pointer("click")
    fun onTwoFingerTap() = pointer("right_click")

    private fun baseVideoSize(s: VisorV2UiState, viewW: Float, viewH: Float): Pair<Float, Float> {
        val desktopAspect = (s.desktopWidth.coerceAtLeast(1).toFloat() /
            s.desktopHeight.coerceAtLeast(1).toFloat()).coerceIn(0.35f, 3.0f)
        val viewAspect = viewW / viewH
        return if (s.fillScreen) {
            if (viewAspect > desktopAspect) {
                viewW to (viewW / desktopAspect)
            } else {
                (viewH * desktopAspect) to viewH
            }
        } else {
            if (viewAspect > desktopAspect) {
                (viewH * desktopAspect) to viewH
            } else {
                viewW to (viewW / desktopAspect)
            }
        }
    }

    private fun panBounds(s: VisorV2UiState, scale: Float, viewW: Float, viewH: Float, rubberMargin: Float = 0f): Pair<Float, Float> {
        val (baseW, baseH) = baseVideoSize(s, viewW, viewH)
        val maxX = ((baseW * scale - viewW) / 2f).coerceAtLeast(0f) + viewW * rubberMargin
        val maxY = ((baseH * scale - viewH) / 2f).coerceAtLeast(0f) + viewH * rubberMargin
        return maxX to maxY
    }

    /** True only when user explicitly pinch-zoomed in (>1.04x). fillScreen at 1.0x keeps 1-finger page scrolling intact! */
    fun isViewportZoomed(): Boolean = state.value.zoomScale > 1.04f

    /** True whenever the live desktop extends beyond the viewport (pinch-zoomed or fillScreen cropped). */
    fun isViewportPannable(viewW: Float, viewH: Float): Boolean {
        if (viewW <= 0f || viewH <= 0f) return false
        val s = state.value
        if (s.zoomScale > 1.04f) return true
        val (maxX, maxY) = panBounds(s, s.zoomScale.coerceAtLeast(1f), viewW, viewH)
        return maxX > 4f || maxY > 4f
    }

    /** Live zoom scale (never stale inside pointerInput). */
    fun currentZoomScale(): Float = state.value.zoomScale

    /**
     * Smooth 1:1 viewport pan when zoomed in.
     * Returns true if the viewport actually moved; returns false once clamped at the edge
     * so the gesture can seamlessly overflow into Mac page scrolling instead of feeling stuck!
     */
    fun onViewportPan(dxPx: Float, dyPx: Float, viewW: Float, viewH: Float): Boolean {
        if (!dxPx.isFinite() || !dyPx.isFinite() || viewW <= 0f || viewH <= 0f) return false
        val s = state.value
        val scale = s.zoomScale.coerceAtLeast(1f)
        val (maxX, maxY) = panBounds(s, scale, viewW, viewH, rubberMargin = 0f)
        if (maxX <= 0f && maxY <= 0f) return false
        val nextX = (s.zoomPanX + dxPx).coerceIn(-maxX, maxX)
        val nextY = (s.zoomPanY + dyPx).coerceIn(-maxY, maxY)
        val moved = kotlin.math.abs(nextX - s.zoomPanX) > 0.5f || kotlin.math.abs(nextY - s.zoomPanY) > 0.5f
        if (moved) {
            state.update { it.copy(zoomPanX = nextX, zoomPanY = nextY) }
        }
        return moved
    }

    /**
     * Horizontal-only viewport pan for Plan-B zoomed reading (vertical swipe scrolls Mac content,
     * horizontal swipe smoothly shifts between left sidebar and right chat/editor pane without Y wobble).
     */
    fun onViewportPanHorizontal(dxPx: Float, viewW: Float, viewH: Float): Boolean {
        if (!dxPx.isFinite() || viewW <= 0f || viewH <= 0f) return false
        val s = state.value
        val scale = s.zoomScale.coerceAtLeast(1f)
        val (maxX, _) = panBounds(s, scale, viewW, viewH, rubberMargin = 0f)
        if (maxX <= 1f) return false
        val nextX = (s.zoomPanX + dxPx).coerceIn(-maxX, maxX)
        val moved = kotlin.math.abs(nextX - s.zoomPanX) > 0.5f
        if (moved) {
            state.update { it.copy(zoomPanX = nextX) }
        }
        return moved
    }

    /**
     * Fast horizontal thumb flick snaps cleanly one zone step (Left sidebar <-> Center <-> Right pane).
     * velocityXPxPerMs > 0 means finger flicked right (revealing left side of Mac desktop, zoomPanX -> +maxX).
     */
    fun snapHorizontalZoneAfterFling(velocityXPxPerMs: Float, viewW: Float, viewH: Float): Boolean {
        if (!velocityXPxPerMs.isFinite() || kotlin.math.abs(velocityXPxPerMs) < 1.15f) return false
        if (viewW <= 0f || viewH <= 0f) return false
        val s = state.value
        if (s.zoomScale <= 1.04f) return false
        val (maxX, _) = panBounds(s, s.zoomScale, viewW, viewH, rubberMargin = 0f)
        if (maxX <= 16f) return false
        val targetZone = if (velocityXPxPerMs > 0f) {
            // Flicking right pulls viewport toward left edge (+maxX)
            if (s.zoomPanX < -maxX * 0.25f) 0 else -1
        } else {
            // Flicking left pulls viewport toward right edge (-maxX)
            if (s.zoomPanX > maxX * 0.25f) 0 else 1
        }
        panToZone(targetZone, viewW, viewH)
        return true
    }

    /** Clears leftover sub-pixel scroll accumulator at the start of a fresh touch gesture. */
    fun resetScrollRemainder() {
        scrollX = 0f
        scrollY = 0f
    }

    /**
     * Exact inverse mapping from screen pixel touch (x, y) to Mac desktop normalized [0..1]
     * accounting for aspect-ratio letterboxing and graphicsLayer pinch-zoom around center.
     */
    fun screenToDesktopNorm(
        touchX: Float,
        touchY: Float,
        viewW: Float,
        viewH: Float,
        fit: Boolean = false
    ): Pair<Float, Float>? {
        if (viewW <= 0f || viewH <= 0f) return null
        val s = if (fit) state.value.copy(fillScreen = false, zoomScale = 1f, zoomPanX = 0f, zoomPanY = 0f) else state.value
        val (videoW, videoH) = baseVideoSize(s, viewW, viewH)
        val scale = s.zoomScale.coerceAtLeast(1f)
        val unzoomedX = (touchX - viewW / 2f - s.zoomPanX) / scale + viewW / 2f
        val unzoomedY = (touchY - viewH / 2f - s.zoomPanY) / scale + viewH / 2f
        val left = (viewW - videoW) / 2f
        val top = (viewH - videoH) / 2f
        if (fit && (unzoomedX !in left..left + videoW || unzoomedY !in top..top + videoH)) return null
        val nx = ((unzoomedX - left) / videoW).coerceIn(0f, 1f)
        val ny = ((unzoomedY - top) / videoH).coerceIn(0f, 1f)
        return nx to ny
    }

    private fun directAt(action: String, nx: Float, ny: Float) {
        val before = state.value
        val x = nx.coerceIn(0f, 1f)
        val y = ny.coerceIn(0f, 1f)
        state.update { it.copy(cursorNormX = x, cursorNormY = y) }
        send(
            ComputerUseActionDto(
                action,
                xNorm = x.toDouble(),
                yNorm = y.toDouble(),
                dxNorm = (x - before.cursorNormX).toDouble(),
                dyNorm = (y - before.cursorNormY).toDouble()
            )
        )
    }

    fun onDirectTap(nx: Float, ny: Float) = directAt("click", nx, ny)
    fun onDirectDoubleTap(nx: Float, ny: Float) = directAt("double_click", nx, ny)
    fun onDirectRightClick(nx: Float, ny: Float) = directAt("right_click", nx, ny)

    fun onDirectDragStart(nx: Float, ny: Float) {
        if (!dragging) directAt("mouse_down", nx, ny)
        dragging = true
    }

    fun onDirectDragMove(nx: Float, ny: Float) {
        if (dragging) directAt("mouse_drag", nx, ny)
    }

    fun onDirectDragEnd(nx: Float, ny: Float) {
        if (dragging) directAt("mouse_up", nx, ny)
        dragging = false
    }

    fun onDirectScroll(dxPx: Float, dyPx: Float) = onTwoFingerScroll(dxPx, dyPx)

    /** Finger-anchored smooth scroll: moves cursor to the touched window/pane first so scrolling ALWAYS hits the right area! */
    fun onDirectScrollAt(nx: Float, ny: Float, dxPx: Float, dyPx: Float) {
        val x = nx.coerceIn(0f, 1f)
        val y = ny.coerceIn(0f, 1f)
        state.update { it.copy(cursorNormX = x, cursorNormY = y) }
        onTwoFingerScroll(dxPx, dyPx)
    }

    fun onDoubleTapHoldStart() {
        if (!dragging) pointer("mouse_down")
        dragging = true
    }

    fun onDoubleTapHoldMove(dxPx: Float, dyPx: Float, viewW: Float, viewH: Float) {
        if (dragging) move(dxPx, dyPx, viewW, viewH, "mouse_drag")
    }

    fun onDoubleTapHoldMove(dxPx: Float, dyPx: Float, viewW: Int, viewH: Int) =
        onDoubleTapHoldMove(dxPx, dyPx, viewW.toFloat(), viewH.toFloat())

    fun onDoubleTapHoldEnd() {
        if (dragging) pointer("mouse_up")
        dragging = false
    }

    internal fun onEdgeScroll(axis: TrackpadAxis, distance: Float) {
        when (axis) {
            TrackpadAxis.Horizontal -> onTwoFingerScroll(distance, 0f)
            TrackpadAxis.Vertical -> onTwoFingerScroll(0f, distance)
            TrackpadAxis.Cursor -> return
        }
    }

    fun onTwoFingerScroll(dxPx: Float, dyPx: Float) {
        // Axis-dominant dampening eliminates diagonal wobble when scrolling vertically/horizontally
        val absX = kotlin.math.abs(dxPx)
        val absY = kotlin.math.abs(dyPx)
        val effDx = if (absY > absX * 1.75f) 0f else dxPx
        val effDy = if (absX > absY * 1.75f) 0f else dyPx
        // Fine 2.5px step (paired with 4px Mac pixel scroll) gives responsive, trackpad-grade smoothness
        scrollX += effDx / 2.5f
        scrollY += effDy / 2.5f
        val x = scrollX.toInt()
        val y = scrollY.toInt()
        scrollX -= x
        scrollY -= y
        if (x != 0 || y != 0) pointer("scroll", sx = x, sy = y)
    }

    fun onThreeFingerSwipeLeft() = onHotkey("ctrl+right")
    fun onThreeFingerSwipeRight() = onHotkey("ctrl+left")
    fun onThreeFingerSwipeUp() = onHotkey("ctrl+up")

    fun onPinchZoom(zoomDelta: Float, panDx: Float, panDy: Float): Boolean {
        if (zoomDelta <= 0 || !zoomDelta.isFinite() || !panDx.isFinite() || !panDy.isFinite()) return false
        val old = state.value.zoomScale
        val next = (old * zoomDelta).coerceIn(1f, 4f)
        // Allow incremental pinch-out events to escape the snap zone.
        val snap = zoomDelta < 1f && next <= 1.05f
        state.update {
            if (snap || next == 1f) it.copy(zoomScale = 1f, zoomPanX = 0f, zoomPanY = 0f)
            else it.copy(zoomScale = next, zoomPanX = it.zoomPanX + panDx, zoomPanY = it.zoomPanY + panDy)
        }
        return snap && old > 1f
    }

    /**
     * Liquid centroid-anchored pinch zoom (Apple Photos / iPadOS feel):
     * keeps the exact point between your fingers locked under your fingers,
     * allows gentle rubber-band bounce below 1.0x (down to 0.85x) and up to 5.0x.
     */
    fun onPinchZoomAt(
        zoomDelta: Float,
        panDx: Float,
        panDy: Float,
        centroidX: Float,
        centroidY: Float,
        viewW: Float,
        viewH: Float
    ) {
        if (zoomDelta <= 0f || !zoomDelta.isFinite() || !panDx.isFinite() || !panDy.isFinite() ||
            viewW <= 0f || viewH <= 0f
        ) return
        val s = state.value
        val oldScale = s.zoomScale
        // Subtle rubber-band resistance below 1f or above 4.5f
        val effectiveDelta = when {
            oldScale < 1f && zoomDelta < 1f -> 1f + (zoomDelta - 1f) * 0.35f
            oldScale > 4.5f && zoomDelta > 1f -> 1f + (zoomDelta - 1f) * 0.35f
            else -> zoomDelta
        }
        val newScale = (oldScale * effectiveDelta).coerceIn(0.84f, 5.2f)
        val ratio = newScale / oldScale
        val cx = centroidX - viewW / 2f
        val cy = centroidY - viewH / 2f
        var nextPanX = cx + (s.zoomPanX - cx) * ratio + panDx
        var nextPanY = cy + (s.zoomPanY - cy) * ratio + panDy

        // Softly bound pan with slight rubber-band margin matching actual scaled Mac desktop bounds
        val (maxPanX, maxPanY) = panBounds(s, newScale.coerceAtLeast(1f), viewW, viewH, rubberMargin = 0.10f)
        nextPanX = nextPanX.coerceIn(-maxPanX, maxPanX)
        nextPanY = nextPanY.coerceIn(-maxPanY, maxPanY)

        state.update { it.copy(zoomScale = newScale, zoomPanX = nextPanX, zoomPanY = nextPanY) }
    }

    /**
     * Smooth settle after lifting fingers: snaps gently back to 1.0x if close/undershot,
     * otherwise clamps pan neatly within scaled desktop bounds. Returns true if snapped to 1.0x.
     */
    fun onPinchSettle(viewW: Float, viewH: Float): Boolean {
        val s = state.value
        val snappedToOne = s.zoomScale <= 1.06f
        val finalScale = if (snappedToOne) 1f else s.zoomScale.coerceAtMost(4.5f)
        val (maxPanX, maxPanY) = panBounds(s, finalScale, viewW, viewH)
        val finalPanX = if (maxPanX <= 0f) 0f else s.zoomPanX.coerceIn(-maxPanX, maxPanX)
        val finalPanY = if (maxPanY <= 0f) 0f else s.zoomPanY.coerceIn(-maxPanY, maxPanY)
        val changed = snappedToOne && (s.zoomScale != 1f || (maxPanX <= 0f && s.zoomPanX != 0f) || (maxPanY <= 0f && s.zoomPanY != 0f))
        state.update {
            it.copy(
                zoomScale = finalScale,
                zoomPanX = finalPanX,
                zoomPanY = finalPanY
            )
        }
        return changed
    }

    fun resetZoom() {
        state.update { it.copy(zoomScale = 1f, zoomPanX = 0f, zoomPanY = 0f) }
    }

    /**
     * Leica-style 3-step optical zoom cycle for portrait ergonomics:
     * 1.0x (Full) -> 1.8x (Full-bleed comfortable reading) -> 2.5x (Detail close-up) -> 1.0x.
     * Centers smoothly on the active cursor position and returns the newly applied zoom scale.
     */
    fun cycleZoomPreset(viewW: Float, viewH: Float): Float {
        val s = state.value
        val nextScale = when {
            s.zoomScale < 1.35f -> 1.8f
            s.zoomScale < 2.15f -> 2.5f
            else -> 1.0f
        }
        return applyZoomScale(nextScale, viewW, viewH)
    }

    /** Applies a specific optical zoom scale centered smoothly on the active cursor position. */
    fun applyZoomScale(targetScale: Float, viewW: Float, viewH: Float): Float {
        val clamped = targetScale.coerceIn(1f, 4.5f)
        if (clamped <= 1.01f || viewW <= 0f || viewH <= 0f) {
            state.update { it.copy(zoomScale = 1f, zoomPanX = 0f, zoomPanY = 0f) }
            return 1f
        }
        val s = state.value
        val (baseW, baseH) = baseVideoSize(s, viewW, viewH)
        val (maxX, maxY) = panBounds(s, clamped, viewW, viewH)
        val targetPanX = (-(s.cursorNormX - 0.5f) * baseW * clamped).coerceIn(-maxX, maxX)
        val targetPanY = (-(s.cursorNormY - 0.5f) * baseH * clamped).coerceIn(-maxY, maxY)
        state.update { it.copy(zoomScale = clamped, zoomPanX = targetPanX, zoomPanY = targetPanY) }
        return clamped
    }

    /**
     * Instant horizontal zone jump while zoomed in:
     * zone = -1 (Left sidebar/list), 0 (Center), +1 (Right main pane).
     */
    fun panToZone(zone: Int, viewW: Float, viewH: Float) {
        if (viewW <= 0f || viewH <= 0f) return
        val s = state.value
        val scale = s.zoomScale.coerceAtLeast(1f)
        val (maxX, maxY) = panBounds(s, scale, viewW, viewH)
        val targetX = when {
            zone < 0 -> maxX
            zone > 0 -> -maxX
            else -> 0f
        }
        state.update {
            it.copy(
                zoomPanX = targetX.coerceIn(-maxX, maxX),
                zoomPanY = it.zoomPanY.coerceIn(-maxY, maxY)
            )
        }
    }

    /**
     * Gimbal Cursor-Follow Camera: when zoomed in and gliding the pointer on the trackpad,
     * smoothly pans the upper Mac viewport whenever the cursor approaches within 16% of any edge.
     */
    fun followCursorIfZoomed(viewW: Float, viewH: Float) {
        if (viewW <= 0f || viewH <= 0f) return
        val s = state.value
        if (s.zoomScale <= 1.04f) return
        val scale = s.zoomScale
        val (baseW, baseH) = baseVideoSize(s, viewW, viewH)
        val (maxX, maxY) = panBounds(s, scale, viewW, viewH)
        if (maxX <= 1f && maxY <= 1f) return

        val screenX = viewW / 2f + (s.cursorNormX - 0.5f) * baseW * scale + s.zoomPanX
        val screenY = viewH / 2f + (s.cursorNormY - 0.5f) * baseH * scale + s.zoomPanY
        val marginX = viewW * 0.16f
        val marginY = viewH * 0.16f

        var nextPanX = s.zoomPanX
        var nextPanY = s.zoomPanY
        if (screenX < marginX) nextPanX += (marginX - screenX)
        else if (screenX > viewW - marginX) nextPanX -= (screenX - (viewW - marginX))

        if (screenY < marginY) nextPanY += (marginY - screenY)
        else if (screenY > viewH - marginY) nextPanY -= (screenY - (viewH - marginY))

        nextPanX = nextPanX.coerceIn(-maxX, maxX)
        nextPanY = nextPanY.coerceIn(-maxY, maxY)
        if (kotlin.math.abs(nextPanX - s.zoomPanX) > 0.5f || kotlin.math.abs(nextPanY - s.zoomPanY) > 0.5f) {
            state.update { it.copy(zoomPanX = nextPanX, zoomPanY = nextPanY) }
        }
    }

    fun onTextInput(text: String, enter: Boolean = false) {
        // Bound even worst-case Gson escapes and never split a UTF-16 surrogate pair.
        var start = 0
        while (start < text.length) {
            var end = minOf(text.length, start + 1024)
            if (end < text.length && text[end - 1].isHighSurrogate()) end--
            val action = if (enter && end == text.length) "type_enter" else "type"
            send(ComputerUseActionDto(action, text = text.substring(start, end)))
            start = end
        }
    }

    fun wakeScreen() = send(ComputerUseActionDto("wake_screen"))

    fun onMacChord(keys: List<String>) = send(ComputerUseActionDto("press_key", keys = keys))

    fun onKeyPress(key: String) {
        if (key.length == 1) onMacChord(listOf(key)) else onHotkey(key)
    }

    fun onHotkey(combo: String) {
        val keys = combo.split('+').map { it.trim().lowercase() }.filter { it.isNotEmpty() }
        if (keys.isNotEmpty()) send(ComputerUseActionDto("hotkey", keys = keys))
    }
}

internal enum class TrackpadAxis {
    Horizontal, Vertical, Cursor;

    companion object {
        // Decide once from the initial displacement, including the shared bottom-right corner.
        fun resolve(bottom: Boolean, right: Boolean, dx: Float, dy: Float): TrackpadAxis {
            val horizontal = kotlin.math.abs(dx) > kotlin.math.abs(dy)
            return when {
                horizontal && bottom -> Horizontal
                !horizontal && right -> Vertical
                else -> Cursor
            }
        }
    }
}
