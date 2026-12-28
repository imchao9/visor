package com.visor.app.v2.engine

import android.media.AudioFormat
import android.media.MediaCodec
import android.media.MediaFormat
import android.os.Process
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit

// IAUD v2, optionally prefixed by the relay type. v1 stays on the IMA path.
internal data class OpusPacket(val sequence: Int, val bytes: ByteArray) {
    companion object {
        fun parse(data: ByteArray, relay: Boolean): OpusPacket? {
            val offset = if (relay) 1 else 0
            if (data.size - offset !in 13..1192 || (relay && data[0].toInt() != 4)) return null
            val b = ByteBuffer.wrap(data, offset, data.size - offset)
            if (b.int != 0x49415544) return null
            val seq = b.int
            if (b.int != 0x00f00202) return null // 240 samples, stereo, version 2
            return OpusPacket(seq, data.copyOfRange(b.position(), data.size))
        }

        fun header(): ByteBuffer = ByteBuffer.allocate(19).order(ByteOrder.LITTLE_ENDIAN).apply {
            put("OpusHead".toByteArray()).put(1).put(2).putShort(0).putInt(48000).putShort(0).put(0)
            flip()
        }
    }
}

// Codec stalls must not block the sole video receiver. Keep at most 30 ms of packets.
internal class OpusStereo(private val play: (ShortArray) -> Unit, private val fallback: () -> Unit) : AutoCloseable {
    private val packets = ArrayBlockingQueue<OpusPacket>(6)
    @Volatile private var closed = false
    private val worker = Thread({ decode() }, "VisorOpus").apply { start() }

    fun offer(packet: OpusPacket) {
        if (!packets.offer(packet)) {
            packets.poll()
            packets.offer(packet)
        }
    }

    private fun decode() {
        var codec: MediaCodec? = null
        try {
            Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO)
            val format = MediaFormat.createAudioFormat(MediaFormat.MIMETYPE_AUDIO_OPUS, 48000, 2).apply {
                setInteger(MediaFormat.KEY_PCM_ENCODING, AudioFormat.ENCODING_PCM_16BIT)
                setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 4096)
                setByteBuffer("csd-0", OpusPacket.header())
                // Live packets have neither a container pre-skip nor a seek point.
                for (key in listOf("csd-1", "csd-2")) setByteBuffer(key, ByteBuffer.allocate(8))
            }
            val mc = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_AUDIO_OPUS)
            codec = mc
            mc.configure(format, null, null, 0)
            mc.start()
            val info = MediaCodec.BufferInfo()
            var pts = 0L
            var checkedFormat = false
            var pending = 0
            var inputTimeouts = 0
            while (!closed) {
                val packet = packets.poll(if (pending == 0) 50L else 2L, TimeUnit.MILLISECONDS)
                if (packet != null) {
                    val index = mc.dequeueInputBuffer(5_000)
                    if (index >= 0) {
                        inputTimeouts = 0
                        checkNotNull(mc.getInputBuffer(index)).apply { clear(); put(packet.bytes) }
                        mc.queueInputBuffer(index, 0, packet.bytes.size, pts, 0)
                        check(++pending <= 32)
                    } else {
                        // Drain output before declaring a persistent codec failure.
                        check(++inputTimeouts < 4)
                    }
                    pts += 5000
                }
                while (!closed) {
                    val index = mc.dequeueOutputBuffer(info, 0)
                    if (index == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                        checkOutput(mc.outputFormat)
                        checkedFormat = true
                        continue
                    }
                    if (index < 0) break
                    try {
                        if (info.size > 0) {
                            if (!checkedFormat) {
                                checkOutput(mc.getOutputFormat(index))
                                checkedFormat = true
                            }
                            val pcm = readStereoPcm(checkNotNull(mc.getOutputBuffer(index)), info.offset, info.size)
                            pending = (pending - 1).coerceAtLeast(0)
                            play(pcm)
                        }
                    } finally {
                        mc.releaseOutputBuffer(index, false)
                    }
                }
            }
        } catch (_: Exception) {
            if (!closed) fallback()
        } finally {
            runCatching { codec?.release() }
        }
    }

    private fun checkOutput(format: MediaFormat) {
        val encoding = opusPcmEncoding(format.containsKey(MediaFormat.KEY_PCM_ENCODING)) {
            format.getInteger(MediaFormat.KEY_PCM_ENCODING)
        }
        check(validOpusOutput(format.getInteger(MediaFormat.KEY_SAMPLE_RATE),
            format.getInteger(MediaFormat.KEY_CHANNEL_COUNT), encoding))
    }

    override fun close() {
        closed = true
        worker.interrupt()
    }
}

// MediaFormat can omit the encoding for the default PCM16 output.
internal inline fun opusPcmEncoding(present: Boolean, read: () -> Int) =
    if (present) read() else AudioFormat.ENCODING_PCM_16BIT

internal fun validOpusOutput(rate: Int, channels: Int, encoding: Int) =
    rate == 48000 && channels == 2 && encoding == AudioFormat.ENCODING_PCM_16BIT

internal fun readStereoPcm(buffer: ByteBuffer, offset: Int, size: Int): ShortArray {
    require(offset >= 0 && size > 0 && size % 4 == 0 && offset <= buffer.capacity() - size)
    val out = buffer.duplicate().order(ByteOrder.nativeOrder())
    out.clear()
    out.position(offset)
    out.limit(offset + size)
    return ShortArray(size / 2).also { out.asShortBuffer().get(it) }
}
