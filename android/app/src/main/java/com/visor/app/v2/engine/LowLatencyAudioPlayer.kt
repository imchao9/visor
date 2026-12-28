package com.visor.app.v2.engine

import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioTrack
import android.os.Process

/**
 * Pure adaptive jitter ring buffer for 48kHz stereo PCM (1ms = 96 shorts).
 * Keeps latency crisp (~10ms) on clean LAN while expanding cushion up to 95ms
 * during 40-70ms Wi-Fi jitter bursts, and trims stale backlog to prevent A/V drift.
 */
internal class AdaptiveAudioBuffer(
    capacityMs: Int = 240,
    private val minTargetMs: Int = 10,
    private val maxTargetMs: Int = 95
) {
    companion object {
        const val SAMPLES_PER_MS = 48 * 2 // 48kHz stereo interleaved shorts
    }

    private val ring = ShortArray(capacityMs.coerceAtLeast(120) * SAMPLES_PER_MS)
    private var head = 0
    private var size = 0
    private var packetFloorMs = minTargetMs
    private var targetMs = minTargetMs
    private var networkHintMs = minTargetMs
    private var stableBlocks = 0
    private var consecutiveMisses = 0
    private var priming = true

    @Synchronized fun currentTargetMs(): Int = targetMs
    @Synchronized fun bufferedMs(): Int = size / SAMPLES_PER_MS

    @Synchronized fun hintNetworkJitterMs(jitterMs: Int) {
        // Reserve ~1.6x recent RTT jitter + 20ms safety headroom so Wi-Fi spikes don't starve playback
        val desired = if (jitterMs <= 5) minTargetMs else (jitterMs * 1.6f + 20f).toInt().coerceIn(minTargetMs, maxTargetMs)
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

    @Synchronized fun offer(samples: ShortArray, packetMs: Int = 5) {
        packetFloorMs = maxOf(minTargetMs, 2 * packetMs)
        targetMs = maxOf(targetMs, packetFloorMs)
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
            val floor = maxOf(packetFloorMs, networkHintMs)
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

    fun offer(samples: ShortArray, packetMs: Int = 5) {
        if (muted || closed) return
        buffer.offer(samples, packetMs)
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
            // Keep the device minimum and request a two-block low-latency output queue.
            val hwBufBytes = maxOf(AudioTrack.getMinBufferSize(48000, mask, pcm), 48 * 2 * 2 * 10)
            val output = AudioTrack.Builder()
                .setAudioAttributes(AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA).build())
                .setAudioFormat(AudioFormat.Builder().setChannelMask(mask).setEncoding(pcm).setSampleRate(48000).build())
                .setBufferSizeInBytes(hwBufBytes)
                .setPerformanceMode(AudioTrack.PERFORMANCE_MODE_LOW_LATENCY).build()
            track = output
            output.setBufferSizeInFrames(480)
            val block = ShortArray(48 * 2 * 5)
            val silence = ShortArray(block.size)
            var fadeIn = true
            var playing = false
            var idleMisses = 0
            var writtenFrames = 0L
            var waitedMs = 0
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
                // WRITE_BLOCKING can fill the entire device queue at startup.
                // Do not count a software miss while a full block is still queued.
                if (playing && buffer.bufferedMs() < 5 &&
                    canWaitForAudio(waitedMs, writtenFrames, output.playbackHeadPosition)) {
                    Thread.sleep(1)
                    waitedMs++
                    continue
                }
                waitedMs = 0
                if (!buffer.read(block)) {
                    if (playing) {
                        idleMisses++
                        if (idleMisses <= 2) {
                            // Brief fade/silence avoids hard AudioTrack pause click on transient 5-10ms gaps
                            silence.fill(0)
                            if (idleMisses == 1) {
                                for (i in 0 until 96) silence[i] =
                                    (block[block.size - 2 + i % 2] * (47 - i / 2) / 48).toShort()
                            }
                            fadeIn = true
                            if (output.write(silence, 0, silence.size, AudioTrack.WRITE_BLOCKING) != silence.size) break
                            writtenFrames += silence.size / 2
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
                if (fadeIn || !playing) {
                    for (i in 0 until 96) block[i] = (block[i] * (i / 2 + 1) / 48).toShort()
                    fadeIn = false
                }
                if (!playing) {
                    writtenFrames = 0
                    output.play()
                }
                playing = true
                if (output.write(block, 0, block.size, AudioTrack.WRITE_BLOCKING) != block.size) break
                writtenFrames += block.size / 2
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

// A full hardware block remains. Allow a 10 ms IMA packet plus 2 ms of jitter.
internal fun canWaitForAudio(waitedMs: Int, writtenFrames: Long, head: Int): Boolean =
    waitedMs < 12 && ((writtenFrames - head.toLong()) and 0xffffffffL) in 241L..0x7fffffffL
