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

internal object PipPolicy {
    const val autoEnter = false
    fun manual(supported: Boolean, phase: ConnectionPhase, inPip: Boolean) =
        supported && phase == ConnectionPhase.LIVE && !inPip
}

// A callback can race a detach or arrive after the same Surface is rebound.
// Synchronize the token and the pending flag together, independently of the engine.
internal class DecoderFailures {
    private var binding: Any? = null
    private var pending = false

    @Synchronized fun bind(): Any = Any().also { binding = it; pending = false }
    @Synchronized fun detach() { binding = null; pending = false }

    @Synchronized fun report(source: Any, valid: Boolean, fatal: Boolean): Boolean {
        if (!valid || source !== binding) return false
        if (fatal) pending = true
        return true
    }

    @Synchronized fun consume(valid: Boolean): Boolean {
        val failed = pending && valid && binding != null
        pending = false
        return failed
    }
}
