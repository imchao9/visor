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

    @Test
    fun activityDestructionParksOnlyAnExistingDesktop() {
        assertEquals(true, ResumeReconnectPolicy.shouldPark(false, "B"))
        assertEquals(false, ResumeReconnectPolicy.shouldPark(true, "B"))
        assertEquals(false, ResumeReconnectPolicy.shouldPark(false, null))
        assertEquals(ResumeAction.RECONNECT_NODE, ResumeReconnectPolicy.decideOnForeground(
            false, ConnectionPhase.DISCONNECTED, false, true, true
        ))
    }

    @Test
    fun onlyEnabledLiveMemoryRestoresAfterProcessDeath() {
        assertEquals("B", ResumeReconnectPolicy.rememberedTarget(true, "B"))
        assertEquals(null, ResumeReconnectPolicy.rememberedTarget(false, "B"))
        assertEquals(null, ResumeReconnectPolicy.rememberedTarget(true, " "))
    }

    @Test
    fun partialLanDiscoveryNeverSubstitutesAnotherComputer() {
        fun target(vararg ids: String) = ResumeReconnectPolicy.selectTarget(ids.toList(), "B", { it }, { true })
        assertEquals(null, target("A"))
        assertEquals("B", target("A", "B"))
        assertEquals(null, ResumeReconnectPolicy.selectTarget(listOf("A", "B"), "B", { it }, { it == "A" }))
    }

    @Test
    fun parkedDesktopSurvivesDiscoveryAndReconnectUntilDisconnectOrError() {
        for (phase in listOf(ConnectionPhase.DISCONNECTED, ConnectionPhase.SEARCHING, ConnectionPhase.CONNECTING)) {
            assertEquals(true, ResumeReconnectPolicy.shouldStayInDesktopSurface(phase, "B"))
            assertEquals(false, ResumeReconnectPolicy.shouldStayInDesktopSurface(phase, null))
        }
        assertEquals(false, ResumeReconnectPolicy.shouldStayInDesktopSurface(ConnectionPhase.ERROR, "B"))
        assertEquals(true, ResumeReconnectPolicy.shouldStayInDesktopSurface(ConnectionPhase.LIVE, "B"))
    }
}
