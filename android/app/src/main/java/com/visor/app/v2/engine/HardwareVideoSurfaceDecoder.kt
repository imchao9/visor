package com.visor.app.v2.engine

import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.media.MediaFormat
import android.os.Build
import android.view.Surface
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean

/**
 * Zero-stall dual-thread hardware HEVC/H.264 decoder tuned for Snapdragon 8 Elite 4K 60fps:
 * - Dedicated Submit thread feeds MediaCodec without artificially capping in-flight DPB frames at 3.
 * - Dedicated Render thread continuously drains dequeueOutputBuffer() with 0ms polling gap.
 * - Never flushes the hardware pipeline on normal 3-5 frame DPB occupancy (eliminates video stutter).
 */
internal class HardwareVideoSurfaceDecoder(
    private val target: Surface,
    private val ack: StreamProtocol.Ack,
    private val targetFps: Int = 60,
    private val recovery: (Boolean) -> Unit
) : AutoCloseable {
    companion object {
        private fun decoder(mime: String): MediaCodecInfo? =
            MediaCodecList(MediaCodecList.REGULAR_CODECS).codecInfos.firstOrNull { info ->
                !info.isEncoder && info.supportedTypes.any { it.equals(mime, true) } &&
                    if (Build.VERSION.SDK_INT >= 29) info.isHardwareAccelerated
                    else !info.name.startsWith("OMX.google.") && !info.name.startsWith("c2.android.")
            }

        fun preferredCodec() = if (runCatching { decoder(MediaFormat.MIMETYPE_VIDEO_HEVC) }
                .getOrNull() != null) "hevc" else "h264"
    }

    private val queue = ArrayBlockingQueue<FecFrameAssembler.Frame>(8)
    private val overflow = AtomicBoolean()
    @Volatile private var closed = false
    @Volatile private var codec: MediaCodec? = null
    private val submitter = Thread({ runSubmit() }, "VisorVideoIn").apply {
        priority = Thread.MAX_PRIORITY - 1
        start()
    }
    @Volatile private var renderer: Thread? = null

    fun offer(frame: FecFrameAssembler.Frame) {
        if (closed) return
        if (queue.offer(frame)) return
        // Only if decoder truly fell >8 frames behind: drop queued non-key backlog cleanly and resync
        if (frame.key) {
            queue.clear()
            queue.offer(frame)
        } else {
            queue.clear()
            overflow.set(true)
            recovery(false)
        }
    }

    private fun runSubmit() {
        try {
            val mime = if (ack.codec == "hevc") MediaFormat.MIMETYPE_VIDEO_HEVC else MediaFormat.MIMETYPE_VIDEO_AVC
            // Lock Xiaomi 15 Ultra LTPO 1-120Hz AMOLED cleanly to exact stream FPS (eliminates 90Hz/30Hz pulldown micro-judder!)
            runCatching {
                if (Build.VERSION.SDK_INT >= 31) {
                    target.setFrameRate(
                        targetFps.toFloat(),
                        Surface.FRAME_RATE_COMPATIBILITY_FIXED_SOURCE,
                        Surface.CHANGE_FRAME_RATE_ALWAYS
                    )
                } else if (Build.VERSION.SDK_INT >= 30) {
                    target.setFrameRate(
                        targetFps.toFloat(),
                        Surface.FRAME_RATE_COMPATIBILITY_FIXED_SOURCE
                    )
                }
            }
            val format = MediaFormat.createVideoFormat(mime, ack.width, ack.height).apply {
                setInteger(MediaFormat.KEY_MAX_WIDTH, 3840)
                setInteger(MediaFormat.KEY_MAX_HEIGHT, maxOf(2160, ack.height))
                setInteger(MediaFormat.KEY_FRAME_RATE, targetFps)
                setInteger(MediaFormat.KEY_OPERATING_RATE, Short.MAX_VALUE.toInt())
                setInteger(MediaFormat.KEY_PRIORITY, 0) // Real-time hardware priority
                setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 8 * 1024 * 1024)
                setInteger(MediaFormat.KEY_COLOR_RANGE, MediaFormat.COLOR_RANGE_FULL)
                setInteger(MediaFormat.KEY_COLOR_STANDARD, MediaFormat.COLOR_STANDARD_BT709)
                setInteger(MediaFormat.KEY_COLOR_TRANSFER, MediaFormat.COLOR_TRANSFER_SDR_VIDEO)
                if (Build.VERSION.SDK_INT >= 30) setInteger(MediaFormat.KEY_LOW_LATENCY, 1)
                // Qualcomm Snapdragon 8 Elite hardware decoder zero-reorder low-latency streaming mode (harmlessly ignored on other SoCs)
                setInteger("vendor.qti-ext-dec-low-latency.enable", 1)
                setInteger("vendor.qti-ext-dec-picture-order.enable", 1)
            }
            val mc = MediaCodec.createByCodecName(requireNotNull(decoder(mime)).name)
            codec = mc
            mc.configure(format, target, null, 0)
            mc.setVideoScalingMode(MediaCodec.VIDEO_SCALING_MODE_SCALE_TO_FIT)
            mc.start()

            // Dedicated output drain thread renders decoded frames immediately onto Surface with zero stall
            val drainThread = Thread({ runRender(mc) }, "VisorVideoOut").apply {
                priority = Thread.MAX_PRIORITY
                start()
            }
            renderer = drainThread

            val chain = ReferenceChainGuard()
            while (!closed) {
                val frame = queue.poll(20, TimeUnit.MILLISECONDS) ?: continue
                if (overflow.getAndSet(false)) chain.reset()
                if (!chain.accepts(frame.id, frame.key)) {
                    // Keep an already queued IDR and its valid successors.
                    while (true) {
                        val head = queue.peek() ?: break
                        if (head.key) break
                        queue.remove(head)
                    }
                    recovery(false)
                    continue
                }
                val input = mc.dequeueInputBuffer(16_000)
                if (input < 0) {
                    chain.reset()
                    recovery(false)
                    continue
                }
                val buffer = checkNotNull(mc.getInputBuffer(input))
                buffer.clear()
                buffer.put(frame.bytes)
                mc.queueInputBuffer(
                    input,
                    0,
                    frame.bytes.size,
                    System.nanoTime() / 1000L,
                    if (frame.key) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0
                )
                chain.submitted(frame.id)
            }
        } catch (_: Exception) {
            if (!closed) recovery(true)
        } finally {
            closed = true
            renderer?.interrupt()
            runCatching { renderer?.join(300L) }
            runCatching { codec?.stop() }
            runCatching { codec?.release() }
            codec = null
        }
    }

    private fun runRender(mc: MediaCodec) {
        val info = MediaCodec.BufferInfo()
        try {
            while (!closed) {
                var out = mc.dequeueOutputBuffer(info, 16_000)
                if (out == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) mc.setVideoScalingMode(MediaCodec.VIDEO_SCALING_MODE_SCALE_TO_FIT)
                if (out >= 0) {
                    // Drain any newer decoded frames already ready in hardware queue (0ms wait)
                    // so brief Wi-Fi/5G bursts never accumulate 2-3 frames of sluggish lag.
                    while (!closed) {
                        val newer = mc.dequeueOutputBuffer(info, 0)
                        if (newer == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) mc.setVideoScalingMode(MediaCodec.VIDEO_SCALING_MODE_SCALE_TO_FIT)
                        if (newer >= 0) {
                            mc.releaseOutputBuffer(out, false)
                            out = newer
                        } else {
                            break
                        }
                    }
                    mc.releaseOutputBuffer(out, !closed)
                }
            }
        } catch (_: Exception) {
            if (!closed) recovery(true)
        }
    }

    override fun close() {
        closed = true
        submitter.interrupt()
        renderer?.interrupt()
        queue.clear()
    }
}

internal class ReferenceChainGuard {
    private var lastSubmittedId: Int? = null

    fun reset() { lastSubmittedId = null }
    fun submitted(id: Int) { lastSubmittedId = id }

    fun accepts(id: Int, key: Boolean): Boolean {
        val last = lastSubmittedId
        // Int subtraction wraps modulo 2^32, matching the wire sequence.
        if (key || (last != null && id - last == 1)) return true
        reset()
        return false
    }
}
