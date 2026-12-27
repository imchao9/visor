package com.visor.app.v2.engine

import com.visor.app.data.ComputerUseActionDto
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.*
import org.junit.Test

class GestureInputControllerTest {
    private val state = MutableStateFlow(VisorV2UiState(serverUrl = ""))
    private val actions = mutableListOf<ComputerUseActionDto>()
    private val g = GestureInputController(state) { actions.add(it) }

    @Test fun bottomEdgeScrollsBothWaysAndCornerUsesDominantAxis() {
        for (dx in listOf(-15f, 15f)) {
            assertEquals(TrackpadAxis.Horizontal, TrackpadAxis.resolve(true, false, dx, 1f))
            assertEquals(TrackpadAxis.Horizontal, TrackpadAxis.resolve(true, true, dx, 1f))
            g.onEdgeScroll(TrackpadAxis.Horizontal, dx)
            assertEquals("scroll", actions.last().action)
            assertEquals((dx / 2.5f).toInt(), actions.last().deltaX)
            assertEquals(0, actions.last().deltaY)
        }
        assertEquals(TrackpadAxis.Vertical, TrackpadAxis.resolve(true, true, 2f, -20f))
        assertEquals(TrackpadAxis.Vertical, TrackpadAxis.resolve(false, true, 0f, 20f))
        assertEquals(TrackpadAxis.Cursor, TrackpadAxis.resolve(true, false, 1f, 20f))
        assertEquals(TrackpadAxis.Cursor, TrackpadAxis.resolve(false, false, 20f, 0f))
    }

    @Test fun accelerationAndBounds() {
        g.onSingleFingerDrag(2f, 0f, 1440, 3200)
        g.onSingleFingerDrag(40f, 0f, 1440, 3200)
        assertTrue(actions[1].dxNorm!! > 20 * actions[0].dxNorm!!)
        g.onSingleFingerDrag(1440f, -3200f, 1440, 3200)
        assertEquals(1f, state.value.cursorNormX)
        assertEquals(0f, state.value.cursorNormY)
    }

    @Test fun snapOnceAndResetPan() {
        assertFalse(g.onPinchZoom(1.02f, 0f, 0f))
        g.onPinchZoom(5f, 20f, 30f)
        assertEquals(4f, state.value.zoomScale)
        assertTrue(g.onPinchZoom(0.26f, 0f, 0f))
        assertEquals(1f, state.value.zoomScale)
        assertEquals(0f, state.value.zoomPanX)
        assertEquals(0f, state.value.zoomPanY)
        assertFalse(g.onPinchZoom(0.9f, 0f, 0f))
    }

    @Test fun longUnicodeInput() {
        val input = "中".repeat(1023) + "😀" + "<".repeat(3000)
        g.onTextInput(input)
        assertEquals(input, actions.joinToString("") { it.text })
        assertTrue(actions.all { it.text.length <= 1024 && !it.text.last().isHighSurrogate() })
    }

    @Test fun spacesAndKeyboard() {
        g.onThreeFingerSwipeLeft()
        g.onThreeFingerSwipeRight()
        g.onThreeFingerSwipeUp()
        assertEquals(listOf("ctrl+right", "ctrl+left", "ctrl+up"), actions.map { it.keys.joinToString("+") })
        g.onTextInput("中文输入")
        assertEquals("中文输入", actions.last().text)
        g.onKeyPress("Enter")
        assertEquals(listOf("enter"), actions.last().keys)
    }

    @Test fun pointerSequenceAndScrollRemainder() {
        g.onSingleTap()
        g.onDoubleTapHoldStart()
        g.onDoubleTapHoldMove(8f, 12f, 1440, 3200)
        g.onDoubleTapHoldEnd()
        g.onTwoFingerTap()
        repeat(3) { g.onTwoFingerScroll(0f, 0.9f) }
        assertEquals(listOf("click", "mouse_down", "mouse_drag", "mouse_up", "right_click", "scroll"),
            actions.map { it.action })
        assertEquals(1, actions.last().deltaY)
        g.onDirectScrollAt(0.25f, 0.75f, 0f, 10f)
        assertEquals(0.25f, state.value.cursorNormX, 0.001f)
        assertEquals(0.75f, state.value.cursorNormY, 0.001f)
    }

    @Test fun zoomedViewportPanAndBounds() {
        val vw = 3200f
        val vh = 1440f
        assertFalse(g.isViewportPannable(vw, vh))
        g.onPinchZoomAt(2.0f, 0f, 0f, vw / 2f, vh / 2f, vw, vh)
        assertTrue(g.isViewportPannable(vw, vh))
        g.onViewportPan(300f, -200f, vw, vh)
        assertEquals(300f, state.value.zoomPanX, 0.5f)
        assertEquals(-200f, state.value.zoomPanY, 0.5f)
        g.onViewportPan(5000f, -5000f, vw, vh)
        g.onPinchSettle(vw, vh)
        assertTrue(state.value.zoomPanX > 0f && state.value.zoomPanX <= vw)
        assertTrue(state.value.zoomPanY < 0f && state.value.zoomPanY >= -vh)

        // FillScreen at 1.0x on 20:9 landscape screen should also be pannable vertically
        g.resetZoom()
        state.value = state.value.copy(fillScreen = true, isLandscape = true, desktopWidth = 3024, desktopHeight = 1964)
        assertTrue(g.isViewportPannable(vw, vh))
        g.onViewportPan(0f, -150f, vw, vh)
        assertEquals(-150f, state.value.zoomPanY, 0.5f)
    }

    @Test fun leicaZoomPresetsZoneJumpAndCursorFollow() {
        val vw = 1440f
        val vh = 1720f
        state.value = state.value.copy(
            fillScreen = false,
            isLandscape = false,
            desktopWidth = 3024,
            desktopHeight = 1964,
            cursorNormX = 0.5f,
            cursorNormY = 0.5f
        )
        assertEquals(1.8f, g.cycleZoomPreset(vw, vh), 0.01f)
        assertEquals(1.8f, state.value.zoomScale, 0.01f)

        // Left / Center / Right quick zone jumps
        g.panToZone(-1, vw, vh)
        val leftPan = state.value.zoomPanX
        assertTrue(leftPan > 100f)
        g.panToZone(1, vw, vh)
        assertEquals(-leftPan, state.value.zoomPanX, 1f)
        g.panToZone(0, vw, vh)
        assertEquals(0f, state.value.zoomPanX, 1f)

        // Moving cursor near left edge pulls camera left automatically
        state.value = state.value.copy(cursorNormX = 0.05f)
        g.followCursorIfZoomed(vw, vh)
        assertTrue(state.value.zoomPanX > 100f)

        assertEquals(2.5f, g.cycleZoomPreset(vw, vh), 0.01f)
        assertEquals(1.0f, g.cycleZoomPreset(vw, vh), 0.01f)
        assertEquals(0f, state.value.zoomPanX, 0.01f)

        // Restoring saved zoom preset directly
        assertEquals(1.8f, g.applyZoomScale(1.8f, vw, vh), 0.01f)
        assertEquals(1.8f, state.value.zoomScale, 0.01f)
    }

    @Test fun horizontalOnlyPanAndFlingZoneSnap() {
        val vw = 1440f
        val vh = 1720f
        state.value = state.value.copy(
            fillScreen = false,
            isLandscape = false,
            desktopWidth = 3024,
            desktopHeight = 1964,
            cursorNormX = 0.5f,
            cursorNormY = 0.5f
        )
        g.applyZoomScale(1.8f, vw, vh)
        // Seed non-zero Y pan and ensure horizontal-only pan NEVER touches zoomPanY
        g.onViewportPan(0f, -120f, vw, vh)
        val initialY = state.value.zoomPanY
        assertTrue(g.onViewportPanHorizontal(180f, vw, vh))
        assertEquals(180f, state.value.zoomPanX, 0.5f)
        assertEquals(initialY, state.value.zoomPanY, 0.01f)

        // Pushing past left edge clamps and subsequent push returns false (allows horizontal Mac scroll overflow)
        g.onViewportPanHorizontal(9000f, vw, vh)
        assertFalse(g.onViewportPanHorizontal(50f, vw, vh))
        assertEquals(initialY, state.value.zoomPanY, 0.01f)

        // Slow flick does not snap; fast left flick snaps from left zone -> center -> right zone
        assertFalse(g.snapHorizontalZoneAfterFling(-0.4f, vw, vh))
        assertTrue(g.snapHorizontalZoneAfterFling(-1.8f, vw, vh))
        assertEquals(0f, state.value.zoomPanX, 1f)
        assertTrue(g.snapHorizontalZoneAfterFling(-1.8f, vw, vh))
        assertTrue(state.value.zoomPanX < -100f)
        assertTrue(g.snapHorizontalZoneAfterFling(1.8f, vw, vh))
        assertEquals(0f, state.value.zoomPanX, 1f)
    }
}
