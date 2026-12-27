package com.visor.app.v2.ui

import androidx.compose.ui.geometry.Offset
import com.visor.app.v2.engine.GestureInputController
import com.visor.app.v2.engine.VisorV2UiState
import com.visor.app.v2.engine.pointerGain
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.*
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SelectionGestureTest {
    private val actions = mutableListOf<String>()
    private val state = MutableStateFlow(VisorV2UiState(serverUrl = ""))
    private val gestures = GestureInputController(state) { actions.add(it.action) }

    @Test fun padArmsWithinSlopOnlyForOneFinger() {
        val pad = SelectionHold.PAD
        assertEquals(1L, pad.waitMs(229, 20f, 20f, 1))
        assertEquals(0L, pad.waitMs(230, 20f, 20f, 1))
        assertNull(pad.waitMs(231, 20.1f, 20f, 1))
        assertNull(pad.waitMs(231, 0f, 20f, 2))
        assertFalse(pad.rightClick(499))
        assertTrue(pad.rightClick(500))
    }

    @Test fun padDriftDoesNotMoveCursorBeforeHold() {
        assertEquals(5.5f, padHoldSlopPx(10f, 3f), 0.001f)
        val slop = padHoldSlopPx(42f, 3f)
        assertEquals(18f, slop, 0.001f)
        val press = PadPress(slop)
        for (distance in listOf(6f, 10f, 12f, 18f)) assertFalse(press.moveCursor(distance))
        assertEquals(0L, press.waitMs(230, 18f, 1))
    }

    @Test fun slowCursorMotionCannotArmEvenAfterReturningToOrigin() {
        val press = PadPress(padHoldSlopPx(42f, 3f))
        assertTrue(press.moveCursor(18.1f))
        assertNull(press.waitMs(230, 24f, 1))
        assertTrue(press.moveCursor(0f))
        assertNull(press.waitMs(500, 0f, 1))
    }

    @Test fun directArmsBeforeRightClick() {
        val direct = SelectionHold.DIRECT
        assertEquals(1L, direct.waitMs(259, 25f, 20f, 1))
        assertEquals(0L, direct.waitMs(260, 25f, 20f, 1))
        assertNull(direct.waitMs(260, 25.1f, 20f, 1))
        assertNull(direct.waitMs(260, 0f, 20f, 2))
        assertFalse(direct.rightClick(260))
        assertFalse(direct.rightClick(479))
        assertTrue(direct.rightClick(480))
    }

    @Test fun thumbDriftIsProtectedButFlickAndLargeTravelScroll() {
        assertFalse(startsScroll(20f, 14f, 18f, 0.1f))
        assertTrue(startsScroll(20f, 14f, 18f, 1f))
        assertTrue(startsScroll(23f, 14f, 18f, 0.1f))
    }

    @Test fun repositionPreservesOneDownAndRestartsTimeoutOnLift() = runTest {
        val latch = DragLatch(this, gestures::onDoubleTapHoldEnd)
        gestures.onDoubleTapHoldStart()
        latch.lift { actions.add("bar") }
        advanceTimeBy(220)
        assertTrue(latch.onPadDown(scrollEdge = false))
        advanceTimeBy(180)
        assertEquals(listOf("mouse_down"), actions)
        gestures.onDoubleTapHoldMove(2f, 1f, 800, 600)
        latch.lift { actions.add("bar") }
        advanceTimeBy(380)
        assertEquals(listOf("mouse_down", "mouse_drag"), actions)
        runCurrent()
        assertFalse(latch.resume())
        assertEquals(listOf("mouse_down", "mouse_drag", "mouse_up", "bar"), actions)
    }

    @Test fun tapEndsLatchImmediatelyWithoutSecondTimeout() = runTest {
        val latch = DragLatch(this, gestures::onDoubleTapHoldEnd)
        gestures.onDoubleTapHoldStart()
        latch.lift { actions.add("bar") }
        advanceTimeBy(100)
        assertTrue(latch.onPadDown(scrollEdge = false))
        gestures.onDoubleTapHoldEnd()
        actions.add("bar")
        advanceTimeBy(500)
        assertEquals(listOf("mouse_down", "mouse_up", "bar"), actions)
    }

    @Test fun interruptionAfterRepositionBeforeMotionEndsDragOnce() = runTest {
        val latch = DragLatch(this, gestures::onDoubleTapHoldEnd)
        gestures.onDoubleTapHoldStart()
        latch.lift { fail("interrupted") }
        advanceTimeBy(220)
        assertTrue(latch.onPadDown(scrollEdge = false))
        gestures.onDoubleTapHoldEnd()
        assertFalse(latch.release())
        advanceTimeBy(500)
        assertEquals(listOf("mouse_down", "mouse_up"), actions)
    }

    @Test fun scrollEdgeReleasesWithoutReposition() = runTest {
        val latch = DragLatch(this, gestures::onDoubleTapHoldEnd)
        gestures.onDoubleTapHoldStart()
        latch.lift { fail("scroll interrupted selection") }
        assertFalse(latch.onPadDown(scrollEdge = true))
        assertEquals(listOf("mouse_down", "mouse_up"), actions)
    }

    @Test fun shortcutFlushesPendingReleaseBeforeHotkey() = runTest {
        val latch = DragLatch(this, gestures::onDoubleTapHoldEnd)
        gestures.onDoubleTapHoldStart()
        latch.lift { fail("bar should not reopen") }
        advanceTimeBy(100)
        latch.release()
        gestures.onHotkey("cmd+c")
        advanceTimeBy(500)
        assertEquals(listOf("mouse_down", "mouse_up", "hotkey"), actions)
    }

    @Test fun interruptionIsIdempotentAndSuppressesBar() = runTest {
        val latch = DragLatch(this, gestures::onDoubleTapHoldEnd)
        gestures.onDoubleTapHoldStart()
        latch.lift { fail("interrupted") }
        advanceTimeBy(10)
        assertTrue(latch.release())
        assertFalse(latch.release())
        gestures.onDoubleTapHoldEnd()
        advanceTimeBy(400)
        assertEquals(listOf("mouse_down", "mouse_up"), actions)
    }

    @Test fun edgeBandsAndCornerSpeed() {
        val pos = Offset(115f, 500f)
        assertEquals(Offset.Zero, edgeStep(pos, 1000f, 1000f, 0.11f))
        assertEquals(Offset(-4f, 0f), edgeStep(pos, 1000f, 1000f, 0.12f))
        val corner = edgeStep(Offset(995f, 1f), 1000f, 1000f, 0.11f)
        assertTrue(corner.x > 0 && corner.y < 0)
        assertEquals(4f, corner.getDistance(), 0.001f)
        assertEquals(Offset.Zero, edgeStep(pos, 0f, 500f, 0.12f))
    }

    @Test fun rightGlideAdvancesDesktopSelectionAtFixedTouchPoint() {
        gestures.applyZoomScale(2f, 1000f, 600f)
        val before = gestures.screenToDesktopNorm(970f, 300f, 1000f, 600f)!!
        val step = edgeStep(Offset(970f, 300f), 1000f, 600f, 0.11f)
        assertTrue(gestures.onViewportPan(-step.x, -step.y, 1000f, 600f))
        val after = gestures.screenToDesktopNorm(970f, 300f, 1000f, 600f)!!
        assertTrue(after.first > before.first)
        assertEquals(before.second, after.second)
    }

    @Test fun fineDragGainAndAcceleration() {
        assertEquals(0.72f, pointerGain(0f, "mouse_drag"), 0.0001f)
        assertEquals(1.05f, pointerGain(0f, "move"), 0.0001f)
        assertEquals(1.2422f, pointerGain(0.05f, "mouse_drag"), 0.0001f)
        assertEquals(1.55035f, pointerGain(0.05f, "move"), 0.0001f)
        assertEquals(1.6f, pointerGain(1f, "mouse_drag"), 0.0001f)
    }
}
