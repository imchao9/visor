package com.visor.app.v2.engine

import android.content.res.Configuration.ORIENTATION_LANDSCAPE
import android.content.res.Configuration.ORIENTATION_PORTRAIT
import android.view.Surface
import org.junit.Assert.*
import org.junit.Test

class SurfaceRecoveryTest {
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
