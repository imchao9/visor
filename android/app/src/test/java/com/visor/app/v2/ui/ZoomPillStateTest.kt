package com.visor.app.v2.ui

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ZoomPillStateTest {
    @Test fun zoomOnlyAboveThresholdAndExpireAt2500ms() = runTest {
        val pill = ZoomPillState(this, 1f)
        pill.onZoomChanged(1.12f)
        assertFalse(pill.visible)
        pill.onZoomChanged(3.4f)
        assertTrue(pill.visible)
        advanceTimeBy(2500)
        assertTrue(pill.visible)
        runCurrent()
        assertFalse(pill.visible)
    }

    @Test fun canvasOrTrackpadDownDismissesUntilNextChange() = runTest {
        val pill = ZoomPillState(this, 1.8f)
        assertFalse(pill.visible)
        pill.onZoomChanged(2.5f)
        assertTrue(pill.visible)
        pill.dismiss()
        assertFalse(pill.visible)
        pill.onZoomChanged(2.5f)
        assertFalse(pill.visible)
        pill.onZoomChanged(2.51f)
        assertTrue(pill.visible)
        pill.onZoomChanged(1f)
        assertFalse(pill.visible)
    }

    @Test fun modeToggleAndZoomRestartFullTimeout() = runTest {
        val pill = ZoomPillState(this, 1f)
        pill.onZoomChanged(1.8f)
        advanceTimeBy(2000)
        pill.onZoomChanged(2.5f)
        advanceTimeBy(2000)
        assertTrue(pill.visible)
        pill.onModeToggle()
        advanceTimeBy(2500)
        assertTrue(pill.visible)
        runCurrent()
        assertFalse(pill.visible)
    }
}
