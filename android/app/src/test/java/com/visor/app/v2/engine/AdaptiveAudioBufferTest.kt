package com.visor.app.v2.engine

import org.junit.Assert.*
import org.junit.Test

class AdaptiveAudioBufferTest {
    private val oneMs = ShortArray(AdaptiveAudioBuffer.SAMPLES_PER_MS) { (it % 127).toShort() }
    private val fiveMsBlock = ShortArray(AdaptiveAudioBuffer.SAMPLES_PER_MS * 5)

    private fun pushMs(buf: AdaptiveAudioBuffer, ms: Int) {
        repeat(ms) { buf.offer(oneMs) }
    }

    @Test fun imaPrimesTwoPacketsAndWaitsWhileHalStillHasAudio() {
        val buf = AdaptiveAudioBuffer()
        val packet = ShortArray(960) { 42 }
        buf.offer(packet, packetMs = 10)
        assertEquals(20, buf.currentTargetMs())
        assertFalse(buf.read(fiveMsBlock))
        buf.offer(packet, packetMs = 10)
        repeat(4) { assertTrue(buf.read(fiveMsBlock)) }
        for (ms in 0..9) assertTrue(canWaitForAudio(ms, 960L, ms * 48))
        buf.offer(packet, packetMs = 10)
        repeat(2) { assertTrue(buf.read(fiveMsBlock)) }
        assertEquals(20, buf.currentTargetMs())
        assertTrue(canWaitForAudio(6, 720L, 288))
        assertFalse(canWaitForAudio(12, 960L, 0))
        assertFalse(canWaitForAudio(1, 720L, 480))
        assertTrue(canWaitForAudio(1, (1L shl 32) + 480, -1))
    }

    @Test fun primesAtBaselineAndReadsSmoothly() {
        val buf = AdaptiveAudioBuffer()
        pushMs(buf, 5)
        assertFalse(buf.read(fiveMsBlock))
        pushMs(buf, 5)
        assertTrue(buf.read(fiveMsBlock))
        assertEquals(5, buf.bufferedMs())
    }

    @Test fun expandsCushionOnWifiJitterAndUnderrun() {
        val buf = AdaptiveAudioBuffer()
        buf.hintNetworkJitterMs(30) // 30 * 1.6 + 20 = 68ms
        assertTrue(buf.currentTargetMs() >= 65)

        // Simulate playback start then Wi-Fi stall causing 2 misses -> bumps cushion further
        pushMs(buf, buf.currentTargetMs())
        assertTrue(buf.read(fiveMsBlock))
        while (buf.read(fiveMsBlock)) { /* drain */ }
        val beforeBump = buf.currentTargetMs()
        assertFalse(buf.read(fiveMsBlock)) // second consecutive miss triggers re-prime + bump
        assertTrue(buf.currentTargetMs() > beforeBump)
        assertTrue(buf.currentTargetMs() <= 95)
    }

    @Test fun trimsExcessiveBurstBacklogToPreventAvDrift() {
        val buf = AdaptiveAudioBuffer()
        // Streaming 200ms without draining never exceeds maxAllowed (130ms)
        pushMs(buf, 200)
        assertTrue(buf.bufferedMs() <= 130)
        // A sudden 150ms burst trims immediately back down near targetMs + 15 (~50ms)
        buf.clear()
        buf.offer(ShortArray(AdaptiveAudioBuffer.SAMPLES_PER_MS * 150))
        assertTrue(buf.bufferedMs() <= 60)
        assertTrue(buf.read(fiveMsBlock))
    }

    @Test fun relaxesTargetAfterSustainedCleanPlayback() {
        val buf = AdaptiveAudioBuffer()
        buf.hintNetworkJitterMs(25) // raises target to 60ms
        val elevated = buf.currentTargetMs()
        assertTrue(elevated >= 55)
        // Network stabilizes
        buf.hintNetworkJitterMs(4)
        pushMs(buf, elevated)
        // Feed & drain 805 x 5ms blocks (~4s clean playback)
        repeat(805) {
            pushMs(buf, 5)
            assertTrue(buf.read(fiveMsBlock))
        }
        assertTrue(buf.currentTargetMs() < elevated)
    }
}
