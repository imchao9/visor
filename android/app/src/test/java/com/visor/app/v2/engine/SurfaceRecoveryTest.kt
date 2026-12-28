package com.visor.app.v2.engine

import android.content.res.Configuration.ORIENTATION_LANDSCAPE
import android.content.res.Configuration.ORIENTATION_PORTRAIT
import android.view.Surface
import org.junit.Assert.*
import org.junit.Test

class SurfaceRecoveryTest {
    @Test fun destroyedSurfaceAndStaleCallbacksNeverCountAsCodecFailures() {
        val gate = DecoderFailures()
        var decodeFailures = 0
        repeat(5) {
            val old = gate.bind()
            assertFalse(gate.report(old, valid = false, fatal = true))
            assertFalse(gate.consume(true))
            assertTrue(gate.report(old, valid = true, fatal = true))
            gate.detach()
            if (gate.consume(true)) decodeFailures++
            val current = gate.bind()
            assertFalse(gate.report(old, valid = true, fatal = true))
            if (gate.consume(true)) decodeFailures++
            assertTrue(gate.report(current, valid = true, fatal = true))
            if (gate.consume(false)) decodeFailures++
        }
        assertEquals(0, decodeFailures)
        val live = gate.bind()
        assertTrue(gate.report(live, valid = true, fatal = false))
        assertFalse(gate.consume(true))
        assertTrue(gate.report(live, valid = true, fatal = true))
        assertTrue(gate.consume(true))
        assertFalse(gate.consume(true))
    }

    @Test fun boundedJoinWaitsForCleanupAndSkipsSelf() {
        val entered = java.util.concurrent.CountDownLatch(1)
        var released = false
        val thread = Thread {
            try {
                entered.countDown()
                Thread.sleep(2000)
            } catch (_: InterruptedException) {
                Thread.currentThread().joinBounded(2000)
            } finally {
                released = true
            }
        }
        thread.start()
        assertTrue(entered.await(1, java.util.concurrent.TimeUnit.SECONDS))
        thread.interrupt()
        thread.joinBounded(450)
        assertFalse(thread.isAlive)
        assertTrue(released)
    }

    @Test fun pipOnlyOnExplicitLiveRequest() {
        assertFalse(PipPolicy.autoEnter)
        assertTrue(PipPolicy.manual(true, ConnectionPhase.LIVE, false))
        assertFalse(PipPolicy.manual(false, ConnectionPhase.LIVE, false))
        assertFalse(PipPolicy.manual(true, ConnectionPhase.LIVE, true))
        assertFalse(PipPolicy.manual(true, ConnectionPhase.CONNECTING, false))
    }

    @Test fun widePipBoundsCannotOverridePortraitRotation() {
        for (rotation in listOf(Surface.ROTATION_0, Surface.ROTATION_180)) {
            assertEquals(false, streamLandscape(ORIENTATION_LANDSCAPE, rotation, false, false, false))
        }
        for (rotation in listOf(Surface.ROTATION_90, Surface.ROTATION_270)) {
            assertEquals(true, streamLandscape(ORIENTATION_LANDSCAPE, rotation, false, false, false))
            assertEquals(false, streamLandscape(ORIENTATION_PORTRAIT, rotation, false, false, false))
            assertNull(streamLandscape(ORIENTATION_LANDSCAPE, rotation, true, false, false))
            assertNull(streamLandscape(ORIENTATION_LANDSCAPE, rotation, false, true, false))
            assertNull(streamLandscape(ORIENTATION_LANDSCAPE, rotation, false, false, true))
        }
    }

    @Test fun onlyExitAndRestartRecreateSurface() {
        val recovery = SurfaceRecovery(false)
        assertFalse(recovery.onStart())
        assertFalse(recovery.onPip(false))
        assertFalse(recovery.onPip(true))
        assertTrue(recovery.onPip(false))
        assertFalse(recovery.onPip(false))
        recovery.onStop()
        assertTrue(recovery.onStart())
        assertFalse(recovery.onStart())
    }

    @Test fun rebindBypassesNormalPliThrottleOnce() {
        val requests = PliRequests()
        requests.sync()
        assertFalse(requests.consume(false))
        requests.surfaceBound()
        assertTrue(requests.consume(false))
        assertFalse(requests.consume())
        assertEquals(0, requests.takeRepairs())
    }
}
