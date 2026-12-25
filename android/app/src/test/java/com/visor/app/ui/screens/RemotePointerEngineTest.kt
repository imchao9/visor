package com.visor.app.ui.screens

import androidx.compose.ui.geometry.Offset
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RemotePointerEngineTest {
    private val classifier = RemoteTapClassifier()
    private val touch = Offset.Zero
    private val pointer = Offset.Zero
    private val touchRadiusPx = 25f

    @Test
    fun firstTapIsSingle() {
        assertEquals("click", tap(1_000L))
    }

    @Test
    fun fastSecondTapIsDoubleAndThirdTapStartsFresh() {
        assertEquals("click", tap(1_000L))
        assertEquals("double_click", tap(1_130L))
        assertEquals("click", tap(1_200L))
    }

    @Test
    fun tapsAt260msIntervalsStaySingle() {
        assertEquals("click", tap(1_000L))
        assertEquals("click", tap(1_260L))
        assertEquals("click", tap(1_520L))
    }

    @Test
    fun timeAndTouchDistanceUseInclusiveBounds() {
        tap(1_000L)
        assertEquals("double_click", tap(1_220L, touchPos = Offset(15f, 20f)))

        tap(2_000L)
        assertEquals("click", tap(2_100L, touchPos = Offset(16f, 20f)))

        tap(3_000L)
        assertEquals("click", tap(3_221L))
    }

    @Test
    fun nonPositivePreviousTimeAndReversedTimeCannotPair() {
        tap(0L)
        assertEquals("click", tap(100L))
        assertEquals("click", tap(99L))
        assertEquals("double_click", tap(99L))
    }

    @Test
    fun trackpadPointerMovementBlocksFalseDoubleClick() {
        tap(1_000L, relative = true)
        assertEquals("click", tap(1_100L, pointerNorm = Offset(0.006f, 0.006f), relative = true))

        classifier.reset()
        tap(2_000L, relative = true)
        assertEquals("double_click", tap(2_100L, pointerNorm = Offset(0.008f, 0f), relative = true))
    }

    @Test
    fun directTapHasItsOwnPointerTolerance() {
        tap(1_000L)
        assertEquals("double_click", tap(1_100L, pointerNorm = Offset(0.035f, 0f)))

        tap(2_000L)
        assertEquals("click", tap(2_100L, pointerNorm = Offset(0.036f, 0f)))
    }

    @Test
    fun resetClearsTapAndDragHistory() {
        tap(1_000L)
        classifier.reset()
        assertFalse(classifier.isDoubleTapDragCandidate(1_100L, touch, pointer, touchRadiusPx, false))
        assertEquals("click", tap(1_100L))
    }

    @Test
    fun disablingDoubleTapStillStoresTheCurrentTap() {
        tap(1_000L)
        assertEquals("click", tap(1_150L, allowDoubleTap = false))
        assertEquals("double_click", tap(1_300L))
    }

    @Test
    fun dragCandidateChecksTimeAndTouchAndDoesNotConsumeTap() {
        assertFalse(classifier.isDoubleTapDragCandidate(1_000L, touch, pointer, touchRadiusPx, false))
        tap(1_000L)
        assertFalse(classifier.isDoubleTapDragCandidate(999L, touch, pointer, touchRadiusPx, false))
        assertTrue(classifier.isDoubleTapDragCandidate(1_220L, Offset(15f, 20f), Offset(0.5f, 0f), touchRadiusPx, false))
        assertFalse(classifier.isDoubleTapDragCandidate(1_221L, touch, pointer, touchRadiusPx, false))
        assertFalse(classifier.isDoubleTapDragCandidate(1_100L, Offset(16f, 20f), pointer, touchRadiusPx, false))
        assertEquals("double_click", tap(1_220L))
    }

    @Test
    fun trackpadDragCandidateAlsoChecksPointerDistance() {
        tap(1_000L, relative = true)
        assertTrue(classifier.isDoubleTapDragCandidate(1_100L, touch, Offset(0.008f, 0f), touchRadiusPx, true))
        assertFalse(classifier.isDoubleTapDragCandidate(1_100L, touch, Offset(0.006f, 0.006f), touchRadiusPx, true))
    }

    private fun tap(
        nowMs: Long,
        touchPos: Offset = touch,
        pointerNorm: Offset = pointer,
        relative: Boolean = false,
        allowDoubleTap: Boolean = true
    ): String = classifier.classifyTap(nowMs, touchPos, pointerNorm, touchRadiusPx, relative, allowDoubleTap)
}
