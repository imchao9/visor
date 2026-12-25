package com.visor.app.ui.components

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SheetScrollGuardTest {

    @Test
    fun `scrolling up to top and overscrolling in same gesture never allows dismiss`() {
        val guard = SheetDismissGuardState(dismissThresholdPx = 200f, scrollCooldownMs = 180L)
        var t = 1000L

        // User starts scrolling while NOT at top
        guard.onTouchDown(x = 100f, y = 400f, onHandle = false, isAtTop = false, nowMs = t)
        t += 16L
        guard.onContentScrolled(consumedY = 120f, nowMs = t)
        t += 16L
        // Hits top mid-gesture and continues pulling down 300px (> threshold)
        val absorbed = guard.consumeDownwardOverscroll(
            availableY = 300f,
            isAtTop = true,
            isUserInput = true,
            nowMs = t
        )
        assertEquals(300f, absorbed, 0.01f)
        assertFalse(guard.shouldAllowHide(isAtTop = true, nowMs = t))

        // Residual fling velocity reaching top must be fully consumed
        t += 16L
        val flingAbsorbed = guard.consumePostFlingDownward(availableY = 1800f, nowMs = t)
        assertEquals(1800f, flingAbsorbed, 0.01f)
        guard.onTouchUpOrCancel(isAtTop = true, nowMs = t)
        assertFalse(guard.shouldAllowHide(isAtTop = true, nowMs = t + 10L))
    }

    @Test
    fun `deliberate pull at top below threshold rebounds and above threshold dismisses`() {
        val guard = SheetDismissGuardState(dismissThresholdPx = 200f, scrollCooldownMs = 180L)
        var t = 2000L

        // Resting at top, pull only 120px (< 200px threshold)
        guard.onTouchDown(x = 100f, y = 200f, onHandle = false, isAtTop = true, nowMs = t)
        t += 20L
        val absorbed1 = guard.consumeDownwardOverscroll(
            availableY = 120f,
            isAtTop = true,
            isUserInput = true,
            nowMs = t
        )
        assertEquals(120f, absorbed1, 0.01f)
        assertFalse(guard.shouldAllowHide(isAtTop = true, nowMs = t))

        // Release below threshold -> must NOT allow hide (rebounds cleanly)
        guard.onTouchMove(x = 100f, y = 320f, isAtTop = true, nowMs = t)
        t += 16L
        guard.onTouchUpOrCancel(isAtTop = true, nowMs = t)
        assertFalse(guard.shouldAllowHide(isAtTop = true, nowMs = t + 20L))

        // Fresh pull from rest at top exceeding 200px threshold
        t += 300L
        guard.onTouchDown(x = 100f, y = 200f, onHandle = false, isAtTop = true, nowMs = t)
        t += 20L
        val absorbed2 = guard.consumeDownwardOverscroll(
            availableY = 150f,
            isAtTop = true,
            isUserInput = true,
            nowMs = t
        )
        assertEquals(150f, absorbed2, 0.01f)
        t += 20L
        val absorbed3 = guard.consumeDownwardOverscroll(
            availableY = 100f,
            isAtTop = true,
            isUserInput = true,
            nowMs = t
        )
        // Only the remaining 50px to reach threshold is absorbed; 50px passes through
        assertEquals(50f, absorbed3, 0.01f)
        assertTrue(guard.isPullReadyToDismiss)
        assertTrue(guard.shouldAllowHide(isAtTop = true, nowMs = t))
    }

    @Test
    fun `drag handle pull requires threshold and rebounds when released early`() {
        val guard = SheetDismissGuardState(dismissThresholdPx = 200f, scrollCooldownMs = 180L)
        var t = 3000L

        guard.onTouchDown(x = 150f, y = 40f, onHandle = true, isAtTop = false, nowMs = t)
        t += 20L
        guard.onTouchMove(x = 150f, y = 130f, isAtTop = false, nowMs = t)
        assertFalse(guard.shouldAllowHide(isAtTop = false, nowMs = t))

        t += 20L
        guard.onTouchMove(x = 150f, y = 260f, isAtTop = false, nowMs = t)
        assertTrue(guard.isPullReadyToDismiss)
        assertTrue(guard.shouldAllowHide(isAtTop = false, nowMs = t))
    }

    @Test
    fun `scroll cooldown blocks accidental dismissal right after scrolling`() {
        val guard = SheetDismissGuardState(dismissThresholdPx = 200f, scrollCooldownMs = 180L)
        var t = 4000L

        guard.onContentScrolled(consumedY = -80f, nowMs = t)
        // 60ms later (inside 180ms cooldown), even at top, overscroll is blocked
        t += 60L
        guard.onTouchDown(x = 100f, y = 200f, onHandle = false, isAtTop = true, nowMs = t)
        val absorbed = guard.consumeDownwardOverscroll(
            availableY = 260f,
            isAtTop = true,
            isUserInput = true,
            nowMs = t + 10L
        )
        assertEquals(260f, absorbed, 0.01f)
        assertFalse(guard.shouldAllowHide(isAtTop = true, nowMs = t + 10L))

        // After cooldown expires without in-sheet drag, clean scrim tap / back is allowed
        t += 250L
        guard.onTouchUpOrCancel(isAtTop = true, nowMs = t - 200L)
        assertTrue(guard.shouldAllowHide(isAtTop = false, nowMs = t + 200L))
    }

    @Test
    fun `explicit close button always dismisses even during cooldown`() {
        val guard = SheetDismissGuardState(dismissThresholdPx = 200f, scrollCooldownMs = 180L)
        guard.onContentScrolled(consumedY = 50f, nowMs = 5000L)
        assertFalse(guard.shouldAllowHide(isAtTop = false, nowMs = 5020L))

        guard.requestExplicitDismiss()
        assertTrue(guard.shouldAllowHide(isAtTop = false, nowMs = 5020L))
    }
}
