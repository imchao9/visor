package com.visor.app.v2.ui

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerEvent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

internal enum class SelectionHold(val armMs: Long, val rightClickMs: Long, val tolerance: Float) {
    PAD(230L, 500L, 1f),
    DIRECT(260L, 480L, 1.25f);

    fun waitMs(elapsed: Long, moved: Float, slop: Float, pointers: Int): Long? =
        if (pointers == 1 && moved <= slop * tolerance) (armMs - elapsed).coerceAtLeast(0L) else null

    fun rightClick(duration: Long) = duration >= rightClickMs
}

internal fun padHoldSlopPx(tapSlopPx: Float, density: Float) = minOf(tapSlopPx * 0.55f, 6f * density)

internal class PadPress(private val holdSlop: Float) {
    var cursorMoving = false
        private set

    fun moveCursor(distance: Float): Boolean {
        if (distance > holdSlop) cursorMoving = true
        return cursorMoving
    }

    fun waitMs(elapsed: Long, distance: Float, pointers: Int): Long? =
        if (cursorMoving) null else SelectionHold.PAD.waitMs(elapsed, distance, holdSlop, pointers)
}

internal fun startsScroll(distance: Float, scrollSlop: Float, tapSlop: Float, speed: Float) =
    distance > scrollSlop && (distance > tapSlop * SelectionHold.DIRECT.tolerance || speed > tapSlop / 45f)

internal fun edgeStep(pos: Offset, w: Float, h: Float, band: Float): Offset {
    fun axis(value: Float, size: Float) = when {
        value < size * band -> -1f
        value > size * (1f - band) -> 1f
        else -> 0f
    }
    if (w <= 0f || h <= 0f) return Offset.Zero
    val direction = Offset(axis(pos.x, w), axis(pos.y, h))
    return direction * (minOf(w, h) * 0.004f / direction.getDistance().coerceAtLeast(1f))
}

// An absolute frame deadline keeps high-frequency move events from starving edge glide.
internal suspend fun AwaitPointerEventScope.selectionEvent(waitMs: Long?, cancel: () -> Unit): PointerEvent? {
    try {
        val event = when {
            waitMs == null -> awaitPointerEvent()
            waitMs <= 0L -> null
            else -> withTimeoutOrNull(waitMs) { awaitPointerEvent() }
        }
        if (event != null && event.changes.all { !it.pressed && it.isConsumed }) {
            throw kotlinx.coroutines.CancellationException("Selection cancelled")
        }
        return event
    } catch (failure: Throwable) {
        cancel()
        throw failure
    }
}

internal class DragLatch(private val scope: CoroutineScope, private val mouseUp: () -> Unit) {
    private var dragReleaseJob: Job? = null

    fun onPadDown(scrollEdge: Boolean): Boolean {
        if (scrollEdge) release()
        return !scrollEdge && resume()
    }

    fun lift(selected: () -> Unit) {
        dragReleaseJob?.cancel()
        dragReleaseJob = scope.launch {
            delay(380L)
            release()
            selected()
        }
    }

    fun resume(): Boolean {
        val job = dragReleaseJob ?: return false
        dragReleaseJob = null
        job.cancel()
        return true
    }

    fun release(): Boolean {
        if (!resume()) return false
        mouseUp()
        return true
    }
}
