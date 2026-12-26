package com.visor.app.v2.engine

import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.security.MessageDigest
import kotlin.math.abs

object ImaAdpcmCodec {
    private val steps = intArrayOf(
        7,8,9,10,11,12,13,14,16,17,19,21,23,25,28,31,34,37,41,45,50,55,60,66,
        73,80,88,97,107,118,130,143,157,173,190,209,230,253,279,307,337,371,408,
        449,494,544,598,658,724,796,876,963,1060,1166,1282,1411,1552,1707,1878,
        2066,2272,2499,2749,3024,3327,3660,4026,4428,4871,5358,5894,6484,7132,
        7845,8630,9493,10442,11487,12635,13899,15289,16818,18500,20350,22385,
        24623,27086,29794,32767
    )
    private val changes = intArrayOf(-1,-1,-1,-1,2,4,6,8)

    private class State(var sample: Int, var index: Int) {
        fun decode(code: Int): Short {
            val step = steps[index]
            var delta = step shr 3
            for (i in 0..2) if (code and (4 shr i) != 0) delta += step shr i
            sample = (sample + if (code and 8 != 0) -delta else delta).coerceIn(-32768, 32767)
            index = (index + changes[code and 7]).coerceIn(0, 88)
            return sample.toShort()
        }

        fun encode(value: Short): Int {
            var diff = abs(value - sample)
            var code = if (value < sample) 8 else 0
            for (i in 0..2) {
                val weight = steps[index] shr i
                if (diff >= weight) {
                    diff -= weight
                    code = code or (4 shr i)
                }
            }
            decode(code)
            return code
        }

        fun write(b: ByteBuffer) {
            b.putShort(sample.toShort()).put(index.toByte()).put(0)
        }
    }

    private fun read(b: ByteBuffer): State {
        val state = State(b.short.toInt(), (b.get().toInt() and 255).coerceAtMost(88))
        b.get()
        return state
    }

    // Relay carries only the type, big-endian sequence and stereo IMA payload.
    fun decodeRelayStereoAudio(frame: ByteArray): ShortArray? {
        if (frame.size != 5 + 487 || frame[0] != 0x02.toByte()) return null
        val packet = ByteBuffer.allocate(12 + 487)
            .putInt(0x49415544).put(frame, 1, 4).putShort(480).putShort(0x0201)
            .put(frame, 5, 487)
        return decodeStereo(packet.array())
    }

    fun decodeStereo(packet: ByteArray, length: Int = packet.size): ShortArray? {
        if (length !in 20..packet.size) return null
        val b = ByteBuffer.wrap(packet, 0, length)
        if (b.int != 0x49415544) return null
        b.int
        val count = b.short.toInt() and 65535
        if (count != 480 || length != count + 19 || b.short.toInt() != 0x0201) return null
        b.order(ByteOrder.LITTLE_ENDIAN)
        val left = read(b)
        val right = read(b)
        val pcm = ShortArray(count * 2)
        pcm[0] = left.sample.toShort()
        pcm[1] = right.sample.toShort()
        for (i in 1 until count) {
            val code = b.get().toInt() and 255
            pcm[2*i] = left.decode(code and 15)
            pcm[2*i+1] = right.decode(code shr 4)
        }
        return pcm
    }

    internal fun encodeStereo(pcm: ShortArray, seq: Int): ByteArray {
        require(pcm.size == 960)
        val b = ByteBuffer.allocate(499).putInt(0x49415544).putInt(seq).putShort(480).putShort(0x0201)
        b.order(ByteOrder.LITTLE_ENDIAN)
        val left = State(pcm[0].toInt(), 0)
        val right = State(pcm[1].toInt(), 0)
        left.write(b)
        right.write(b)
        for (i in 1 until 480) b.put((left.encode(pcm[2*i]) or (right.encode(pcm[2*i+1]) shl 4)).toByte())
        return b.array()
    }

    class MicEncoder(token: String) {
        private val tag = MessageDigest.getInstance("SHA-256").digest(token.toByteArray()).copyOf(4)
        private var index = 0

        private var carry: Short? = null

        // Slice 1 consumes both nibbles, plus sample zero. Alternate 319 and 321
        // samples so every two 20 ms reads deliver exactly 640 samples without padding.
        fun encodeFrame(pcm: ShortArray, seq: Int): ByteArray {
            require(pcm.size == 320)
            val previous = carry
            val samples = if (previous == null) {
                carry = pcm.last()
                pcm.copyOf(319)
            } else {
                carry = null
                shortArrayOf(previous) + pcm
            }
            return encode(samples, seq)
        }

        internal fun encode(pcm: ShortArray, seq: Int): ByteArray {
            require(pcm.size in 1..321 && pcm.size % 2 == 1)
            val b = ByteBuffer.allocate(18 + pcm.size / 2).putInt(0x494d4943).put(tag).putInt(seq).put(1).put(0)
            b.order(ByteOrder.LITTLE_ENDIAN)
            val state = State(pcm[0].toInt(), index)
            state.write(b)
            for (i in 1 until pcm.size step 2) {
                val low = state.encode(pcm[i])
                val high = state.encode(pcm[i+1])
                b.put((low or (high shl 4)).toByte())
            }
            index = state.index
            return b.array()
        }
    }

    internal fun decodeMic(packet: ByteArray, token: String): ShortArray? {
        if (packet.size !in 18..178) return null
        val b = ByteBuffer.wrap(packet)
        if (b.int != 0x494d4943) return null
        val tag = ByteArray(4)
        b.get(tag)
        b.int
        if (b.get().toInt() != 1) return null
        b.get()
        if (packet[16].toInt() !in 0..88 || packet[17].toInt() != 0) return null
        if (!tag.contentEquals(MessageDigest.getInstance("SHA-256").digest(token.toByteArray()).copyOf(4))) return null
        val state = read(b.order(ByteOrder.LITTLE_ENDIAN))
        val pcm = ShortArray(1 + 2 * (packet.size - 18))
        pcm[0] = state.sample.toShort()
        for (i in 1 until pcm.size step 2) {
            val code = b.get().toInt() and 255
            pcm[i] = state.decode(code and 15)
            if (i+1 < pcm.size) pcm[i+1] = state.decode(code shr 4)
        }
        return pcm
    }
}
