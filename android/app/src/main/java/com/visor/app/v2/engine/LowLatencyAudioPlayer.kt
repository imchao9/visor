package com.visor.app.v2.engine

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.os.Process

/**
 * Pure adaptive jitter ring buffer for 48kHz stereo PCM (1ms = 96 shorts).
 * Keeps latency crisp (~35ms) on clean LAN while expanding cushion up to 95ms
 * during 40-70ms Wi-Fi jitter bursts, and trims stale backlog to prevent A/V drift.
 */
internal class AdaptiveAudioBuffer(
    capacityMs: Int = 240,
    private val minTargetMs: Int = 35,
    private val maxTargetMs: Int = 95
) {
    companion object {
        const val SAMPLES_PER_MS = 48 * 2 // 48kHz stereo interleaved shorts
    }

    private val ring = ShortArray(capacityMs.coerceAtLeast(120) * SAMPLES_PER_MS)
    private var head = 0
    private var size = 0
    private var targetMs = minTargetMs
    private var networkHintMs = minTargetMs
    private var stableBlocks = 0
    private var consecutiveMisses = 0
    private var priming = true

    @Synchronized fun currentTargetMs(): Int = targetMs
    @Synchronized fun bufferedMs(): Int = size / SAMPLES_PER_MS

    @Synchronized fun hintNetworkJitterMs(jitterMs: Int) {
        // Reserve ~1.6x recent RTT jitter + 20ms safety headroom so Wi-Fi spikes don't starve playback
        val desired = (jitterMs * 1.6f + 20f).toInt().coerceIn(minTargetMs, maxTargetMs)
        networkHintMs = desired
        if (desired > targetMs) {
            targetMs = desired
            stableBlocks = 0
        }
    }

    @Synchronized fun clear() {
        head = 0
        size = 0
        priming = true
        consecutiveMisses = 0
        stableBlocks = 0
    }

    @Synchronized fun offer(samples: ShortArray) {
        if (samples.isEmpty()) return
        for (sample in samples) {
            ring[(head + size) % ring.size] = sample
            if (size == ring.size) {
                head = (head + 1) % ring.size
            } else {
                size++
            }
        }
        // Catch-up trim: if Wi-Fi burst dumped excessive stale backlog, drop oldest surplus to stay in sync
        val maxAllowedSamples = (maxOf(targetMs + 60, 130) * SAMPLES_PER_MS).coerceAtMost(ring.size)
        val trimToSamples = ((targetMs + 15) * SAMPLES_PER_MS).coerceAtMost(maxAllowedSamples)
        if (size > maxAllowedSamples) {
            val drop = size - trimToSamples
            head = (head + drop) % ring.size
            size -= drop
        }
    }

    /**
     * Reads one playback block (typically 5ms = 480 shorts).
     * Returns true if audio samples were filled; false while waiting to reach adaptive priming watermark.
     */
    @Synchronized fun read(block: ShortArray): Boolean {
        val primeThreshold = targetMs * SAMPLES_PER_MS
        if (priming) {
            if (size < primeThreshold) return false
            priming = false
            consecutiveMisses = 0
        }
        if (size < block.size) {
            consecutiveMisses++
            stableBlocks = 0
            // Two consecutive 5ms misses -> re-prime with higher jitter cushion so playback stays click-free
            if (consecutiveMisses >= 2) {
                priming = true
                targetMs = (targetMs + 15).coerceAtMost(maxTargetMs)
            }
            return false
        }
        for (i in block.indices) {
            block[i] = ring[head]
            head = (head + 1) % ring.size
        }
        size -= block.size
        consecutiveMisses = 0
        stableBlocks++
        // After 4s (800 x 5ms) of smooth underrun-free playback, gently relax buffer back toward floor
        if (stableBlocks >= 800) {
            stableBlocks = 0
            val floor = maxOf(minTargetMs, networkHintMs)
            if (targetMs > floor) {
                targetMs = (targetMs - 5).coerceAtLeast(floor)
            }
        }
        return true
    }
}

internal class LowLatencyAudioPlayer : AutoCloseable {
    private val buffer = AdaptiveAudioBuffer()
    @Volatile private var muted = false
    @Volatile private var closed = false
    @Volatile var active = false
        private set
    private val worker = Thread({ play() }, "VisorAudio").apply { start() }

    fun offer(samples: ShortArray) {
        if (muted || closed) return
        buffer.offer(samples)
    }

    fun hintJitterMs(jitterMs: Int) {
        if (!closed) buffer.hintNetworkJitterMs(jitterMs)
    }

    fun setMuted(value: Boolean) {
        muted = value
        if (value) buffer.clear()
    }

    private fun play() {
        var track: AudioTrack? = null
        try {
            Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO)
            val mask = AudioFormat.CHANNEL_OUT_STEREO
            val pcm = AudioFormat.ENCODING_PCM_16BIT
            // 40ms hardware AudioTrack buffer avoids kernel underrun clicks during brief Wi-Fi scheduling spikes
            val hwBufBytes = maxOf(AudioTrack.getMinBufferSize(48000, mask, pcm), 48 * 2 * 2 * 40)
            val output = AudioTrack.Builder()
                .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).build())
                .setAudioFormat(AudioFormat.Builder().setChannelMask(mask).setEncoding(pcm).setSampleRate(48000).build())
                .setBufferSizeInBytes(hwBufBytes)
                .setPerformanceMode(AudioTrack.PERFORMANCE_MODE_LOW_LATENCY).build()
            track = output
            val block = ShortArray(48 * 2 * 5)
            val silence = ShortArray(block.size)
            var playing = false
            var idleMisses = 0
            while (!closed) {
                if (muted && playing) {
                    output.pause()
                    output.flush()
                    playing = false
                    active = false
                    idleMisses = 0
                }
                if (muted) {
                    Thread.sleep(5)
                    continue
                }
                if (!buffer.read(block)) {
                    if (playing) {
                        idleMisses++
                        if (idleMisses <= 2) {
                            // Brief fade/silence avoids hard AudioTrack pause click on transient 5-10ms gaps
                            output.write(silence, 0, silence.size, AudioTrack.WRITE_BLOCKING)
                        } else {
                            output.pause()
                            output.flush()
                            playing = false
                            active = false
                        }
                    } else {
                        Thread.sleep(2)
                    }
                    continue
                }
                idleMisses = 0
                if (!playing) output.play()
                playing = true
                if (output.write(block, 0, block.size, AudioTrack.WRITE_BLOCKING) != block.size) break
                active = true
            }
        } catch (_: Exception) {
            // Audio initialization failure must not take down video or controls.
        } finally {
            active = false
            runCatching { track?.release() }
        }
    }

    override fun close() {
        closed = true
        worker.interrupt()
    }
}
