package com.visor.app.v2.engine

import android.content.res.Configuration
import android.view.Surface

// A wide PiP window on a portrait phone must never select the landscape stream.
internal fun streamLandscape(orientation: Int, rotation: Int?, pip: Boolean, monitoring: Boolean,
                             activityPip: Boolean): Boolean? {
    if (pip || monitoring || activityPip || rotation == null) return null
    return orientation == Configuration.ORIENTATION_LANDSCAPE &&
        (rotation == Surface.ROTATION_90 || rotation == Surface.ROTATION_270)
}

internal class SurfaceRecovery(private var wasPip: Boolean) {
    private var stopped = false

    fun onPip(pip: Boolean): Boolean {
        val exited = wasPip && !pip
        wasPip = pip
        return exited
    }

    fun onStop() { stopped = true }
    fun onStart(): Boolean = stopped.also { stopped = false }
}
