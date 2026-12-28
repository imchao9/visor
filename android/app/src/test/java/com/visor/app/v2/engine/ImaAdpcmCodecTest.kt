package com.visor.app.v2.engine

import android.media.AudioFormat
import java.nio.ByteBuffer
import java.security.MessageDigest
import kotlin.math.sin
import kotlin.math.sqrt
import org.junit.Assert.*
import org.junit.Test

class ImaAdpcmCodecTest {
    @Test fun missingPcmEncodingDefaultsToPcm16WithoutReadingAbsentKey() {
        val encoding = opusPcmEncoding(false) { error("KEY_PCM_ENCODING is absent") }
        assertEquals(AudioFormat.ENCODING_PCM_16BIT, encoding)
        assertTrue(validOpusOutput(48000, 2, encoding))
        assertFalse(validOpusOutput(48000, 2, opusPcmEncoding(true) { AudioFormat.ENCODING_PCM_FLOAT }))
    }

    @Test fun opusReadsOnlyAlignedStereoPcmInReportedWindow() {
        val buf = ByteBuffer.allocateDirect(20).order(java.nio.ByteOrder.nativeOrder())
        buf.position(4)
        val expected = shortArrayOf(-32, 48, -123, 32767)
        buf.asShortBuffer().put(expected)
        buf.position(19)
        assertArrayEquals(expected, readStereoPcm(buf, 4, 8))
        assertEquals(19, buf.position())
        for ((offset, size) in listOf(0 to 7, 0 to 6, -1 to 4, 16 to 8, Int.MAX_VALUE to 4)) {
            assertTrue(runCatching { readStereoPcm(buf, offset, size) }.isFailure)
        }
        assertTrue(validOpusOutput(48000, 2, 2))
        assertFalse(validOpusOutput(48000, 2, 4))
        assertFalse(validOpusOutput(44100, 2, 2))
        assertFalse(validOpusOutput(48000, 1, 2))
    }

    @Test fun opusFallbackStopsOnImaAckOrFirstValidPacketAndIsBounded() {
        fun fallback() = StreamAudioSession().apply {
            negotiated(true, true)
            fallbackToIma()
            assertFalse(allowOpus)
            assertTrue(needsHello(0))
            assertFalse(needsHello(499))
        }
        val lost = fallback()
        val delayed = StreamProtocol.parseAck("ACK 1 640 480 V2 AUDIO=1 OPUS=1")!!
        lost.negotiated(delayed.audio, delayed.opus)
        assertTrue(lost.needsHello(500))
        assertTrue(lost.needsHello(1000))
        assertFalse(lost.needsHello(1500))
        val ack = fallback()
        val confirmed = StreamProtocol.parseAck("ACK 1 640 480 V2 AUDIO=1 OPUS=0")!!
        ack.negotiated(confirmed.audio, confirmed.opus)
        assertFalse(ack.needsHello(500))
        val packet = fallback()
        assertTrue(packet.acceptSequence(7, ima = true))
        assertFalse(packet.needsHello(500))
        val relay = StreamAudioSession()
        relay.fallbackToIma()
        assertTrue(relay.needsHello(0, reliable = true))
        assertFalse(relay.needsHello(500, reliable = true))
    }

    @Test fun opusV2EnvelopeAndRollingUpgrade() {
        val data = ByteBuffer.allocate(16).putInt(0x49415544).putInt(1)
            .putShort(240).put(2).put(2).putInt(0xec010203.toInt()).array()
        val direct = OpusPacket.parse(data, false)!!
        val relay = OpusPacket.parse(byteArrayOf(4) + data, true)!!
        assertEquals(1, relay.sequence)
        assertArrayEquals(direct.bytes, relay.bytes)
        assertEquals(19, OpusPacket.header().remaining())
        assertEquals(48000, OpusPacket.header().getInt(12))
        assertNull(ImaAdpcmCodec.decodeStereo(data))
        assertNull(OpusPacket.parse(ImaAdpcmCodec.encodeStereo(ShortArray(960), 1), false))
        assertNull(OpusPacket.parse(byteArrayOf(2) + data, true))
        assertNull(OpusPacket.parse(data.copyOf(12), false))
        assertNull(OpusPacket.parse(data.copyOf(1193), false))
        assertNull(OpusPacket.parse(data.clone().apply { this[11] = 3 }, false))
        assertTrue(StreamProtocol.hello("fixture", 1, 60, 28000, 3840, "hevc", true, true, "off", false)
            .endsWith("opus=0"))
    }

    private fun correlation(a: ShortArray, b: ShortArray): Double {
        fun dot(x: ShortArray, y: ShortArray) = x.indices.sumOf { x[it].toDouble() * y[it] }
        return dot(a, b) / sqrt(dot(a, a) * dot(b, b))
    }

    @Test fun stereoRoundTripAndIndexClamp() {
        val pcm = ShortArray(960) { (16000 * sin(it * if (it % 2 == 0) 0.03 else 0.055)).toInt().toShort() }
        val p = ImaAdpcmCodec.encodeStereo(pcm, 3)
        assertEquals(499, p.size)
        assertArrayEquals(byteArrayOf(73,65,85,68,0,0,0,3,1,-32,2,1), p.copyOf(12))
        assertTrue(correlation(pcm, ImaAdpcmCodec.decodeStereo(p)!!) > 0.98)
        p[14] = -1
        p[18] = -1
        val clamped = ImaAdpcmCodec.decodeStereo(p)
        p[14] = 88
        p[18] = 88
        assertArrayEquals(clamped, ImaAdpcmCodec.decodeStereo(p))
        assertNull(ImaAdpcmCodec.decodeStereo(p, 498))
    }

    @Test fun relayStereoMatchesDirectDecodeAndRejectsMalformedFrames() {
        val pcm = ShortArray(960) { (15000 * sin(0.4 + it * if (it % 2 == 0) 0.03 else 0.055)).toInt().toShort() }
        val packet = ImaAdpcmCodec.encodeStereo(pcm, 0x01020304)
        val frame = ByteBuffer.allocate(492).put(2).putInt(0x01020304).put(packet, 12, 487).array()
        val samples = ImaAdpcmCodec.decodeRelayStereoAudio(frame)!!
        assertEquals(960, samples.size)
        assertArrayEquals(ImaAdpcmCodec.decodeStereo(packet), samples)
        assertTrue(correlation(pcm, samples) > 0.98)
        for (length in listOf(0, 491, 493)) assertNull(ImaAdpcmCodec.decodeRelayStereoAudio(frame.copyOf(length)))
        frame[0] = 1
        assertNull(ImaAdpcmCodec.decodeRelayStereoAudio(frame))
    }

    @Test fun unmuteWaitsForAckAndRetriesOnlyWhileAudioIsMissing() {
        val session = StreamAudioSession()
        session.setMuted(true)
        session.negotiated(false)
        assertFalse(session.needsHello(0))
        session.setMuted(false)
        assertTrue(session.needsHello(1))
        session.setMuted(false)
        assertFalse(session.needsHello(2))
        assertTrue(session.needsHello(2501))
        session.negotiated(true)
        assertFalse(session.muted)
        assertFalse(session.needsHello(5001))
        session.setMuted(true)
        session.setMuted(false)
        assertFalse(session.needsHello(6000))
    }

    @Test fun unmuteBeforeFirstAckAndRemuteDuringRetry() {
        val session = StreamAudioSession()
        session.setMuted(true)
        session.setMuted(false)
        assertFalse(session.needsHello(0))
        session.negotiated(false)
        assertTrue(session.needsHello(1))
        session.setMuted(true)
        assertFalse(session.needsHello(3000))
    }

    @Test fun repeatedAckResetsAudioSequenceWithoutDisablingDeduplication() {
        val session = StreamAudioSession()
        session.negotiated(true)
        assertTrue(session.acceptSequence(8000))
        assertFalse(session.acceptSequence(8000))
        assertFalse(session.acceptSequence(1))
        session.negotiated(true)
        assertTrue(session.acceptSequence(1))
        assertFalse(session.acceptSequence(1))
        assertTrue(session.acceptSequence(2))
    }

    @Test fun macImaVectorAndChannelOrder() {
        val p = ImaAdpcmCodec.encodeStereo(ShortArray(960), 1)
        p[20] = 7
        p[21] = 7
        p[22] = 15
        p[23] = 8
        assertArrayEquals(shortArrayOf(0,0,11,0,41,0,-22,0,-31,0), ImaAdpcmCodec.decodeStereo(p)!!.copyOf(10))
    }

    @Test fun consecutiveTwentyMillisecondReadsHaveNoPaddingDrift() {
        val encoder = ImaAdpcmCodec.MicEncoder("fixture")
        val input = ShortArray(640) { (10000 * sin(it * 0.12)).toInt().toShort() }
        val first = encoder.encodeFrame(input.copyOfRange(0, 320), 1)
        val second = encoder.encodeFrame(input.copyOfRange(320, 640), 2)
        val a = ImaAdpcmCodec.decodeMic(first, "fixture")!!
        val b = ImaAdpcmCodec.decodeMic(second, "fixture")!!
        assertEquals(319, a.size)
        assertEquals(321, b.size)
        assertEquals(input[319], b[0])
        assertTrue(correlation(input, a + b) > 0.98)
    }

    @Test fun micHeaderAndRoundTrip() {
        val pcm = ShortArray(321) { (10000 * sin(it * 0.12)).toInt().toShort() }
        val p = ImaAdpcmCodec.MicEncoder("fixture").encode(pcm, 0x01020304)
        assertEquals(178, p.size)
        assertEquals("IMIC", String(p, 0, 4))
        assertArrayEquals(MessageDigest.getInstance("SHA-256").digest("fixture".toByteArray()).copyOf(4),
            p.copyOfRange(4, 8))
        assertEquals(0x01020304, ByteBuffer.wrap(p).getInt(8))
        assertEquals(1, p[12].toInt())
        assertEquals(0x77, p[18].toInt())
        assertTrue(correlation(pcm, ImaAdpcmCodec.decodeMic(p, "fixture")!!) > 0.97)
        assertNull(ImaAdpcmCodec.decodeMic(p, "other"))
        assertNull(ImaAdpcmCodec.decodeMic(p.copyOf(17), "fixture"))
    }
}
