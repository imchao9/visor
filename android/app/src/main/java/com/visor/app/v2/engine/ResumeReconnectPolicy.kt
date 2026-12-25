package com.visor.app.v2.engine

internal enum class ResumeAction {
    NONE,
    PROBE_LIVE_STREAM,
    RECONNECT_NODE,
    REFRESH_AND_CONNECT
}

internal enum class StreamDropAction {
    PARK_FOR_RESUME,
    RECONNECT_SAME_NODE,
    REFRESH_AND_CONNECT,
    SHOW_ERROR
}

/**
 * Pure decision policy for foreground/background app-switching auto-resume so users never
 * have to tap the Mac card manually after switching away to another app and coming back.
 */
internal object ResumeReconnectPolicy {
    fun decideOnForeground(
        userDisconnected: Boolean,
        phase: ConnectionPhase,
        hasActiveEngine: Boolean,
        backgroundDropped: Boolean,
        hasUsableTarget: Boolean
    ): ResumeAction {
        if (userDisconnected) return ResumeAction.NONE
        if (hasActiveEngine && phase == ConnectionPhase.LIVE) return ResumeAction.PROBE_LIVE_STREAM
        if (hasActiveEngine && phase == ConnectionPhase.CONNECTING) return ResumeAction.NONE
        if (backgroundDropped || phase == ConnectionPhase.ERROR || phase == ConnectionPhase.DISCONNECTED) {
            return if (hasUsableTarget) ResumeAction.RECONNECT_NODE else ResumeAction.REFRESH_AND_CONNECT
        }
        return ResumeAction.NONE
    }

    fun decideOnStreamDrop(
        appInForeground: Boolean,
        userDisconnected: Boolean,
        prevPhase: ConnectionPhase,
        remainingBudget: Int
    ): StreamDropAction {
        if (userDisconnected) return StreamDropAction.SHOW_ERROR
        if (!appInForeground) return StreamDropAction.PARK_FOR_RESUME
        if (remainingBudget <= 0) return StreamDropAction.SHOW_ERROR
        return if (prevPhase == ConnectionPhase.LIVE) {
            StreamDropAction.RECONNECT_SAME_NODE
        } else {
            StreamDropAction.REFRESH_AND_CONNECT
        }
    }
}
