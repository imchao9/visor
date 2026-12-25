package com.visor.app.v2.engine

import org.junit.Assert.assertEquals
import org.junit.Test

class ResumeReconnectPolicyTest {
    @Test
    fun backgroundDropParksQuietlyAndForegroundAutoReconnectsWithoutTap() {
        val drop = ResumeReconnectPolicy.decideOnStreamDrop(
            appInForeground = false,
            userDisconnected = false,
            prevPhase = ConnectionPhase.LIVE,
            remainingBudget = 2
        )
        assertEquals(StreamDropAction.PARK_FOR_RESUME, drop)

        val resume = ResumeReconnectPolicy.decideOnForeground(
            userDisconnected = false,
            phase = ConnectionPhase.DISCONNECTED,
            hasActiveEngine = false,
            backgroundDropped = true,
            hasUsableTarget = true
        )
        assertEquals(ResumeAction.RECONNECT_NODE, resume)
    }

    @Test
    fun quickAppSwitchWhileLiveProbesAndRecoversIfMacPeerExpired() {
        val resume = ResumeReconnectPolicy.decideOnForeground(
            userDisconnected = false,
            phase = ConnectionPhase.LIVE,
            hasActiveEngine = true,
            backgroundDropped = false,
            hasUsableTarget = true
        )
        assertEquals(ResumeAction.PROBE_LIVE_STREAM, resume)

        val dropAfterLive = ResumeReconnectPolicy.decideOnStreamDrop(
            appInForeground = true,
            userDisconnected = false,
            prevPhase = ConnectionPhase.LIVE,
            remainingBudget = 2
        )
        assertEquals(StreamDropAction.RECONNECT_SAME_NODE, dropAfterLive)

        val dropAfterConnect = ResumeReconnectPolicy.decideOnStreamDrop(
            appInForeground = true,
            userDisconnected = false,
            prevPhase = ConnectionPhase.CONNECTING,
            remainingBudget = 1
        )
        assertEquals(StreamDropAction.REFRESH_AND_CONNECT, dropAfterConnect)

        val budgetExhausted = ResumeReconnectPolicy.decideOnStreamDrop(
            appInForeground = true,
            userDisconnected = false,
            prevPhase = ConnectionPhase.CONNECTING,
            remainingBudget = 0
        )
        assertEquals(StreamDropAction.SHOW_ERROR, budgetExhausted)
    }

    @Test
    fun explicitUserDisconnectNeverAutoReconnectsOnForeground() {
        val resume = ResumeReconnectPolicy.decideOnForeground(
            userDisconnected = true,
            phase = ConnectionPhase.DISCONNECTED,
            hasActiveEngine = false,
            backgroundDropped = false,
            hasUsableTarget = true
        )
        assertEquals(ResumeAction.NONE, resume)
    }

    @Test
    fun coldStartSearchingIsNotInterruptedOnForeground() {
        val resume = ResumeReconnectPolicy.decideOnForeground(
            userDisconnected = false,
            phase = ConnectionPhase.SEARCHING,
            hasActiveEngine = false,
            backgroundDropped = false,
            hasUsableTarget = false
        )
        assertEquals(ResumeAction.NONE, resume)
    }
}
