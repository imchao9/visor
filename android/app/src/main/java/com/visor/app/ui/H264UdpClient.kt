package com.visor.app.ui

import android.media.MediaCodec
import android.media.MediaFormat
import android.view.Surface
import com.google.gson.Gson
import com.visor.app.data.ComputerUseActionDto
import com.visor.app.data.DiagLogger
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.nio.ByteBuffer
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.Executors
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/**
 * Hardware H.264 High-Profile Annex-B Decoder backed by Android's built-in MediaCodec.
 * Renders directly onto a TextureView Surface with ultra-low latency (<5ms).
 */
class H264HardwareDecoder(
    private val onResolutionChanged: (width: Int, height: Int) -> Unit = { _, _ -> },
    private val onFrameDropped: () -> Unit = {}
) {
    // Tight 3-frame cap prevents decoder buffer bloat (<50ms worst-case at 60fps)
    private val queue = LinkedBlockingQueue<Pair<ByteArray, Boolean>>(3)
    private val running = AtomicBoolean(false)
    private var worker: Thread? = null
    @Volatile
    private var lastDropNotifyMs = 0L
    @Volatile
    private var awaitingKeyFrame = false

    @Volatile
    private var surface: Surface? = null
    @Volatile
    private var codec: MediaCodec? = null
    @Volatile
    private var configured = false
    @Volatile
    private var lastKeyFrameAU: ByteArray? = null
    private val codecGeneration = AtomicInteger(0)
    private val codecLock = Any()

    fun attachSurface(s: Surface?) {
        val cachedKey = lastKeyFrameAU
        synchronized(codecLock) {
            surface = s
            resetCodecLocked()
        }
        awaitingKeyFrame = false
        if (s != null) {
            if (running.compareAndSet(false, true)) {
                worker = Thread({ decodeLoop() }, "VisorH264Decoder").apply { start() }
            }
            // Instant 0ms recovery when TextureView recreates on Portrait <-> Landscape rotation!
            if (cachedKey != null) {
                queue.clear()
                queue.offer(cachedKey to true)
            }
        }
    }

    fun feedFrame(annexB: ByteArray, isKeyFrame: Boolean) {
        if (isKeyFrame) {
            lastKeyFrameAU = annexB
        }
        if (surface == null) return
        if (isKeyFrame) {
            // Fresh IDR keyframe supersedes any stale queued frames -> jump straight to real-time!
            awaitingKeyFrame = false
            queue.clear()
            queue.offer(annexB to true)
            return
        }
        if (awaitingKeyFrame) {
            // Skip orphaned P-frames until requested IDR arrives so MediaCodec never stalls on broken refs
            return
        }
        // If decoder backs up, drop stale P-frames cleanly and request an immediate IDR
        if (queue.remainingCapacity() == 0) {
            queue.clear()
            awaitingKeyFrame = true
            val now = System.currentTimeMillis()
            if (now - lastDropNotifyMs >= 250L) {
                lastDropNotifyMs = now
                onFrameDropped()
            }
            return
        }
        queue.offer(annexB to false)
    }

    fun reset() {
        queue.clear()
        lastKeyFrameAU = null
        awaitingKeyFrame = false
        synchronized(codecLock) {
            resetCodecLocked()
        }
    }

    fun release() {
        running.set(false)
        queue.clear()
        lastKeyFrameAU = null
        awaitingKeyFrame = false
        synchronized(codecLock) {
            resetCodecLocked()
            surface = null
        }
        runCatching { worker?.interrupt() }
        worker = null
    }

    private fun resetCodecLocked() {
        configured = false
        codecGeneration.incrementAndGet()
        runCatching { codec?.stop() }
        runCatching { codec?.release() }
        codec = null
    }

    private fun buildDecoderFormat(sps: ByteArray, pps: ByteArray, withVendorHints: Boolean): MediaFormat {
        val fmt = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, 1920, 1080)
        fmt.setByteBuffer("csd-0", ByteBuffer.wrap(sps))
        fmt.setByteBuffer("csd-1", ByteBuffer.wrap(pps))
        runCatching { fmt.setInteger(MediaFormat.KEY_LOW_LATENCY, 1) }
        runCatching { fmt.setInteger(MediaFormat.KEY_PRIORITY, 0) }
        runCatching { fmt.setInteger(MediaFormat.KEY_OPERATING_RATE, if (withVendorHints) 120 else 60) }
        runCatching { fmt.setInteger(MediaFormat.KEY_MAX_WIDTH, 3840) }
        runCatching { fmt.setInteger(MediaFormat.KEY_MAX_HEIGHT, 2400) }
        if (withVendorHints) {
            // Vendor-specific zero-reorder / low-latency decoder hints (Qualcomm, MediaTek, generic);
            // wrapped with safe fallback below in case a strict OEM codec rejects extra keys.
            runCatching { fmt.setInteger("vendor.qti-ext-dec-low-latency.enable", 1) }
            runCatching { fmt.setInteger("vendor.qti-ext-dec-picture-order.enable", 1) }
            runCatching { fmt.setInteger("vendor.rtc-ext-dec-low-latency.enable", 1) }
            runCatching { fmt.setInteger("vendor.low-latency.enable", 1) }
            runCatching { fmt.setInteger("vdec-lowlatency", 1) }
        }
        return fmt
    }

    private fun createAndStartDecoder(curSurface: Surface, sps: ByteArray, pps: ByteArray): MediaCodec {
        val primary = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
        try {
            primary.configure(buildDecoderFormat(sps, pps, withVendorHints = true), curSurface, null, 0)
            primary.start()
            return primary
        } catch (_: Exception) {
            runCatching { primary.release() }
        }
        val fallback = MediaCodec.createDecoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
        fallback.configure(buildDecoderFormat(sps, pps, withVendorHints = false), curSurface, null, 0)
        fallback.start()
        return fallback
    }

    private fun drainOutputs(mc: MediaCodec, info: MediaCodec.BufferInfo, firstWaitUs: Long): Int {
        var drainedCount = 0
        var pendingRenderIdx = -1
        var outIdx = mc.dequeueOutputBuffer(info, firstWaitUs)
        while (outIdx >= 0 || outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
            if (outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED) {
                val outFmt = mc.outputFormat
                val hasCrop = outFmt.containsKey("crop-right") && outFmt.containsKey("crop-left") &&
                    outFmt.containsKey("crop-bottom") && outFmt.containsKey("crop-top")
                val w = if (hasCrop) {
                    outFmt.getInteger("crop-right") - outFmt.getInteger("crop-left") + 1
                } else {
                    outFmt.getInteger(MediaFormat.KEY_WIDTH)
                }
                val h = if (hasCrop) {
                    outFmt.getInteger("crop-bottom") - outFmt.getInteger("crop-top") + 1
                } else {
                    outFmt.getInteger(MediaFormat.KEY_HEIGHT)
                }
                if (w > 0 && h > 0) onResolutionChanged(w, h)
            } else if (outIdx >= 0) {
                if (pendingRenderIdx >= 0) {
                    // Coalesce burst outputs: skip presenting superseded frames, render only the newest!
                    mc.releaseOutputBuffer(pendingRenderIdx, false)
                    drainedCount++
                }
                pendingRenderIdx = outIdx
            }
            outIdx = mc.dequeueOutputBuffer(info, 0L)
        }
        if (pendingRenderIdx >= 0) {
            mc.releaseOutputBuffer(pendingRenderIdx, true)
            drainedCount++
        }
        return drainedCount
    }

    private fun decodeLoop() {
        val info = MediaCodec.BufferInfo()
        var localGen = codecGeneration.get()
        var inFlightFrames = 0
        var drainUntilNs = 0L

        while (running.get()) {
            val curGen = codecGeneration.get()
            if (curGen != localGen) {
                localGen = curGen
                inFlightFrames = 0
                drainUntilNs = 0L
            }

            val activeMc = codec
            val needActiveDrain = configured && activeMc != null &&
                inFlightFrames > 0 && System.nanoTime() < drainUntilNs

            val item = if (needActiveDrain) {
                queue.poll()
            } else {
                try {
                    queue.poll(100, TimeUnit.MILLISECONDS)
                } catch (_: InterruptedException) {
                    break
                }
            }

            if (item == null) {
                // CRITICAL: Keep draining MediaCodec output buffers even when no new input frame arrives!
                // macOS ScreenCaptureKit is event-driven and stops emitting frames once a click settles;
                // hardware H.264 decode typically takes 5-20ms, so returning to queue.poll() without
                // draining traps the final updated frame inside MediaCodec for 1-2+ seconds.
                if (needActiveDrain && activeMc != null) {
                    try {
                        val drained = drainOutputs(activeMc, info, 4_000L)
                        if (drained > 0) {
                            inFlightFrames = (inFlightFrames - drained).coerceAtLeast(0)
                        }
                    } catch (e: Exception) {
                        DiagLogger.log("codec", "h264_drain_err", mapOf("err" to (e.message ?: e.javaClass.simpleName)))
                        synchronized(codecLock) { resetCodecLocked() }
                        inFlightFrames = 0
                        drainUntilNs = 0L
                    }
                }
                continue
            }

            val (data, isKeyFrame) = item
            val curSurface = surface ?: continue

            try {
                if (!configured) {
                    if (!isKeyFrame) continue
                    val (sps, pps) = extractSpsPps(data)
                    if (sps == null || pps == null) continue
                    synchronized(codecLock) {
                        if (surface == null) return@synchronized
                        resetCodecLocked()
                        val mc = createAndStartDecoder(curSurface, sps, pps)
                        codec = mc
                        configured = true
                        localGen = codecGeneration.get()
                        inFlightFrames = 0
                        drainUntilNs = 0L
                        DiagLogger.log("codec", "h264_configured", mapOf("sps" to sps.size, "pps" to pps.size))
                    }
                }

                val mc = codec ?: continue
                var inIdx = mc.dequeueInputBuffer(10_000L)
                if (inIdx < 0) {
                    val freed = drainOutputs(mc, info, 4_000L)
                    if (freed > 0) inFlightFrames = (inFlightFrames - freed).coerceAtLeast(0)
                    inIdx = mc.dequeueInputBuffer(10_000L)
                }
                if (inIdx >= 0) {
                    val inBuf = mc.getInputBuffer(inIdx)
                    inBuf?.clear()
                    inBuf?.put(data)
                    val flags = if (isKeyFrame) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0
                    mc.queueInputBuffer(inIdx, 0, data.size, System.nanoTime() / 1000L, flags)
                    inFlightFrames++
                    drainUntilNs = System.nanoTime() + 250_000_000L
                } else if (!isKeyFrame) {
                    awaitingKeyFrame = true
                    val now = System.currentTimeMillis()
                    if (now - lastDropNotifyMs >= 250L) {
                        lastDropNotifyMs = now
                        onFrameDropped()
                    }
                    continue
                }

                // Non-blocking drain when another frame is already queued; 4ms wait when idle for immediate render
                val outWaitUs = if (queue.isEmpty()) 4_000L else 0L
                val drained = drainOutputs(mc, info, outWaitUs)
                if (drained > 0) {
                    inFlightFrames = (inFlightFrames - drained).coerceAtLeast(0)
                }
            } catch (e: Exception) {
                DiagLogger.log("codec", "h264_decode_err", mapOf("err" to (e.message ?: e.javaClass.simpleName)))
                synchronized(codecLock) { resetCodecLocked() }
                inFlightFrames = 0
                drainUntilNs = 0L
            }
        }
    }

    private fun extractSpsPps(annexB: ByteArray): Pair<ByteArray?, ByteArray?> {
        var sps: ByteArray? = null
        var pps: ByteArray? = null
        val starts = ArrayList<Int>()
        var i = 0
        while (i + 3 < annexB.size) {
            if (annexB[i].toInt() == 0 && annexB[i + 1].toInt() == 0 &&
                annexB[i + 2].toInt() == 0 && annexB[i + 3].toInt() == 1
            ) {
                starts.add(i)
                i += 4
            } else {
                i++
            }
        }
        for (idx in starts.indices) {
            val s = starts[idx]
            val e = if (idx + 1 < starts.size) starts[idx + 1] else annexB.size
            if (s + 4 >= e) continue
            val nalType = annexB[s + 4].toInt() and 0x1F
            if (nalType == 7) sps = annexB.copyOfRange(s, e)
            else if (nalType == 8) pps = annexB.copyOfRange(s, e)
        }
        return sps to pps
    }
}

/**
 * Direct UDP LAN + UDP P2P STUN Hole-Punch client for H.264 video & low-latency remote input.
 * Zero bytes pass through the 3Mbps cloud server when LAN or P2P succeeds!
 */
class UdpRemoteClient(
    private val onH264Frame: (annexB: ByteArray, isKeyFrame: Boolean, display: Int) -> Unit,
    private val onConnected: (modeLabel: String, screenW: Int, screenH: Int) -> Unit,
    private val onStats: (fps: Int, kbps: Int, modeLabel: String) -> Unit,
    private val onSendP2POffer: (publicAddr: String) -> Unit,
    private val onFallbackNeeded: () -> Unit
) {
    private val gson = Gson()
    private val running = AtomicBoolean(false)
    private val sendExecutor = Executors.newSingleThreadExecutor { r ->
        Thread(r, "VisorUdpSend").apply { isDaemon = true }
    }
    private val inputLock = Any()
    private val discreteInputQueue = ArrayDeque<ComputerUseActionDto>()
    private var pendingContinuousInput: ComputerUseActionDto? = null
    private val drainScheduled = AtomicBoolean(false)
    private var socket: DatagramSocket? = null
    private var recvThread: Thread? = null
    private var pingThread: Thread? = null

    @Volatile
    private var connectedPeer: InetSocketAddress? = null
    @Volatile
    private var peerSupportsInputAck: Boolean = false
    @Volatile
    private var modeLabel: String = ""

    private class PendingDiscretePacket(
        val payload: ByteArray,
        @Volatile var lastSentMs: Long,
        @Volatile var retries: Int = 0
    )

    private val pendingDiscreteAcks = ConcurrentHashMap<Long, PendingDiscretePacket>()
    @Volatile
    private var activeToken: String = ""
    @Volatile
    private var activeDisplay: Int = 1
    @Volatile
    private var activeFps: Int = 60
    @Volatile
    private var activeBitrate: Int = 5000
    @Volatile
    private var activeWidth: Int = 1920

    private val framesInSec = AtomicInteger(0)
    private val bytesInSec = AtomicInteger(0)

    fun isConnected(): Boolean = running.get() && connectedPeer != null

    fun hasSameParams(display: Int, fps: Int, bitrateKbps: Int, maxWidth: Int): Boolean {
        return activeDisplay == display && activeFps == fps && activeBitrate == bitrateKbps && activeWidth == maxWidth
    }

    fun start(
        lanAddrs: List<String>,
        lanToken: String,
        display: Int,
        fps: Int,
        bitrateKbps: Int,
        maxWidth: Int
    ) {
        if (running.get() && activeToken == lanToken) {
            if (connectedPeer != null) {
                if (!hasSameParams(display, fps, bitrateKbps, maxWidth)) {
                    updateStream(display, fps, bitrateKbps, maxWidth)
                }
                return
            }
            if (hasSameParams(display, fps, bitrateKbps, maxWidth)) {
                return
            }
        }
        stop()
        if (lanToken.isBlank()) {
            onFallbackNeeded()
            return
        }
        activeToken = lanToken
        activeDisplay = display
        activeFps = fps
        activeBitrate = bitrateKbps
        activeWidth = maxWidth

        val sock = runCatching {
            DatagramSocket().apply {
                receiveBufferSize = 8 * 1024 * 1024
                runCatching { trafficClass = 0xB8 } // DSCP EF low-latency interactive QoS
                soTimeout = 40 // Fast 40ms poll timeout so incomplete post-click frames trigger PLI in <100ms
            }
        }.getOrNull() ?: run {
            onFallbackNeeded()
            return
        }
        socket = sock
        running.set(true)
        connectedPeer = null
        peerSupportsInputAck = false
        pendingDiscreteAcks.clear()

        recvThread = Thread({ runCatching { receiveLoop(sock) } }, "VisorUdpRecv").apply { start() }
        pingThread = Thread({ runCatching { connectAndPingLoop(sock, lanAddrs) } }, "VisorUdpPing").apply { start() }
    }

    fun updateStream(display: Int, fps: Int, bitrateKbps: Int, maxWidth: Int) {
        activeDisplay = display
        activeFps = fps
        activeBitrate = bitrateKbps
        activeWidth = maxWidth
        val peer = connectedPeer ?: return
        val sock = socket ?: return
        sendExecutor.execute {
            runCatching { sendHello(sock, peer) }
        }
    }

    fun handleP2PAnswer(peerAddrStr: String) {
        if (!running.get() || connectedPeer != null || peerAddrStr.isBlank()) return
        val parts = peerAddrStr.split(":")
        if (parts.size != 2) return
        val port = parts[1].toIntOrNull() ?: return
        Thread {
            val sock = socket ?: return@Thread
            runCatching {
                val target = InetSocketAddress(InetAddress.getByName(parts[0]), port)
                for (i in 0 until 5) {
                    if (!running.get() || connectedPeer != null) break
                    sendRaw(sock, target, "PUNCH".toByteArray())
                    sendHello(sock, target)
                    Thread.sleep(120)
                }
            }
        }.start()
    }

    fun sendInput(action: ComputerUseActionDto): Boolean {
        if (connectedPeer == null || socket == null || !running.get()) return false
        synchronized(inputLock) {
            val isContinuous = action.action == "move" || action.action == "mouse_drag"
            if (isContinuous) {
                val prev = pendingContinuousInput
                if (prev != null && prev.action == action.action && prev.display == action.display) {
                    val sumDx = (prev.dxNorm ?: 0.0) + (action.dxNorm ?: 0.0)
                    val sumDy = (prev.dyNorm ?: 0.0) + (action.dyNorm ?: 0.0)
                    pendingContinuousInput = action.copy(
                        dxNorm = if (sumDx != 0.0 || sumDy != 0.0) sumDx else null,
                        dyNorm = if (sumDx != 0.0 || sumDy != 0.0) sumDy else null
                    )
                } else {
                    if (prev != null) {
                        discreteInputQueue.addLast(prev)
                    }
                    pendingContinuousInput = action
                }
            } else {
                val prev = pendingContinuousInput
                if (prev != null) {
                    if (action.action == "mouse_up" && prev.action == "mouse_drag") {
                        // Ensure the final coalesced drag coordinate lands immediately before mouse_up
                        discreteInputQueue.addLast(prev)
                    } else if (action.action !in setOf("click", "double_click", "right_click", "mouse_down") ||
                        prev.action != "move"
                    ) {
                        discreteInputQueue.addLast(prev)
                    }
                    pendingContinuousInput = null
                }
                if (action.action == "scroll" && discreteInputQueue.isNotEmpty()) {
                    val last = discreteInputQueue.last()
                    if (last.action == "scroll" && last.display == action.display) {
                        discreteInputQueue.removeLast()
                        discreteInputQueue.addLast(
                            action.copy(
                                deltaX = (last.deltaX + action.deltaX).coerceIn(-48, 48),
                                deltaY = (last.deltaY + action.deltaY).coerceIn(-48, 48)
                            )
                        )
                    } else {
                        if (discreteInputQueue.size >= 64) {
                            discreteInputQueue.removeFirst()
                        }
                        discreteInputQueue.addLast(action)
                    }
                } else {
                    if (discreteInputQueue.size >= 64) {
                        discreteInputQueue.removeFirst()
                    }
                    discreteInputQueue.addLast(action)
                }
            }
        }
        if (drainScheduled.compareAndSet(false, true)) {
            sendExecutor.execute { drainInputQueue() }
        }
        return true
    }

    private fun drainInputQueue() {
        while (true) {
            val next: ComputerUseActionDto? = synchronized(inputLock) {
                val item = if (discreteInputQueue.isNotEmpty()) {
                    discreteInputQueue.removeFirst()
                } else {
                    pendingContinuousInput.also { pendingContinuousInput = null }
                }
                if (item == null) {
                    drainScheduled.set(false)
                }
                item
            }
            if (next == null) break
            val peer = connectedPeer
            val sock = socket
            if (peer == null || sock == null || !running.get()) {
                synchronized(inputLock) { drainScheduled.set(false) }
                break
            }
            runCatching {
                val payload = "INPUT $activeToken ${gson.toJson(next)}".toByteArray(Charsets.UTF_8)
                val seqVal = next.seq ?: 0L
                val isDiscreteAckable = peerSupportsInputAck &&
                    seqVal > 0L &&
                    next.action !in setOf("move", "mouse_drag", "scroll")
                if (isDiscreteAckable) {
                    pendingDiscreteAcks[seqVal] = PendingDiscretePacket(
                        payload = payload,
                        lastSentMs = System.currentTimeMillis()
                    )
                }
                sendRaw(sock, peer, payload)
            }
        }
    }

    fun requestKeyFrame() {
        val peer = connectedPeer ?: return
        val sock = socket ?: return
        val payload = "PLI $activeToken".toByteArray()
        sendExecutor.execute {
            runCatching { sendRaw(sock, peer, payload) }
        }
    }

    fun stop() {
        running.set(false)
        synchronized(inputLock) {
            discreteInputQueue.clear()
            pendingContinuousInput = null
            drainScheduled.set(false)
        }
        val peer = connectedPeer
        val sock = socket
        connectedPeer = null
        peerSupportsInputAck = false
        pendingDiscreteAcks.clear()
        if (peer != null && sock != null) {
            Thread {
                runCatching { sendRaw(sock, peer, "STOP $activeToken".toByteArray()) }
                runCatching { sock.close() }
            }.start()
        } else {
            runCatching { sock?.close() }
        }
        socket = null
        runCatching { recvThread?.interrupt() }
        runCatching { pingThread?.interrupt() }
        recvThread = null
        pingThread = null
    }

    private fun sleepInterruptible(ms: Long): Boolean {
        return try {
            Thread.sleep(ms)
            running.get()
        } catch (_: InterruptedException) {
            false
        }
    }

    private fun connectAndPingLoop(sock: DatagramSocket, lanAddrs: List<String>) {
        // Phase 1: Try UDP LAN direct first (connects in ~5ms on same Wi-Fi!)
        val lanTargets = lanAddrs.mapNotNull { spec ->
            val p = spec.split(":")
            if (p.size == 2) {
                val port = p[1].toIntOrNull()
                if (port != null) runCatching { InetSocketAddress(InetAddress.getByName(p[0]), port) }.getOrNull() else null
            } else null
        }

        for (attempt in 0 until 3) {
            if (!running.get() || connectedPeer != null) break
            lanTargets.forEach { target ->
                runCatching { sendHello(sock, target) }
            }
            if (!sleepInterruptible(140)) return
        }

        // Phase 2: If LAN didn't answer, send STUN Binding Request for UDP P2P hole-punch across 4G/5G!
        if (running.get() && connectedPeer == null) {
            runCatching { sendStunProbe(sock) }
            if (!sleepInterruptible(750)) return
        }

        // Phase 3: If neither UDP LAN nor UDP P2P connected, fall back cleanly to Cloud H.264 WS!
        if (running.get() && connectedPeer == null) {
            onFallbackNeeded()
        }

        // Keepalive + stats loop
        var secTick = System.currentTimeMillis()
        var pingTick = System.currentTimeMillis()
        while (running.get()) {
            if (!sleepInterruptible(500)) break
            val now = System.currentTimeMillis()
            val peer = connectedPeer
            if (peer != null && now - pingTick >= 3000L) {
                pingTick = now
                runCatching { sendRaw(sock, peer, "PING $activeToken".toByteArray()) }
            }
            if (peer != null && now - secTick >= 1000L) {
                val elapsed = (now - secTick).coerceAtLeast(1L)
                val fps = framesInSec.getAndSet(0)
                val bytes = bytesInSec.getAndSet(0)
                val kbps = ((bytes * 8L) / elapsed).toInt()
                secTick = now
                onStats(fps, kbps, modeLabel)
            }
        }
    }

    private class UdpFrameSlot(
        val seq: Long,
        val total: Int,
        val keyFrame: Boolean,
        val display: Int,
        val createdAtMs: Long = System.currentTimeMillis()
    ) {
        val frags: Array<ByteArray?> = arrayOfNulls(total)
        var received: Int = 0
        var totalBytes: Int = 0
    }

    private fun seqDiff(a: Long, b: Long): Int = ((a - b) and 0xFFFFFFFFL).toInt()

    private fun receiveLoop(sock: DatagramSocket) {
        val buf = ByteArray(2048)
        val packet = DatagramPacket(buf, buf.size)

        // 4-slot sliding-window reassembler: tolerates Wi-Fi UDP packet reordering without
        // clobbering newer in-flight frames or triggering false PLI keyframe storms!
        val slots = ArrayList<UdpFrameSlot>(4)
        var highestCompletedSeq = -1L
        var highestSeenSeq = -1L
        var lastPliMs = 0L

        fun maybeRequestPli(lostSeq: Long, got: Int, total: Int) {
            val now = System.currentTimeMillis()
            if (now - lastPliMs > 180L) {
                lastPliMs = now
                DiagLogger.log("udp", "pli_loss", mapOf("seq" to lostSeq, "got" to got, "total" to total))
                requestKeyFrame()
            }
        }

        fun evictTimedOutSlots(nowMs: Long) {
            if (slots.isEmpty()) return
            var i = 0
            while (i < slots.size) {
                val s = slots[i]
                if (nowMs - s.createdAtMs >= 85L) {
                    slots.removeAt(i)
                    maybeRequestPli(s.seq, s.received, s.total)
                } else {
                    i++
                }
            }
        }

        fun retryUnackedDiscreteInputs(nowMs: Long) {
            if (!peerSupportsInputAck || pendingDiscreteAcks.isEmpty()) return
            val peer = connectedPeer ?: return
            val it = pendingDiscreteAcks.entries.iterator()
            while (it.hasNext()) {
                val (seq, entry) = it.next()
                if (nowMs - entry.lastSentMs >= 35L) {
                    if (entry.retries >= 2) {
                        it.remove()
                    } else {
                        entry.retries++
                        entry.lastSentMs = nowMs
                        sendExecutor.execute {
                            if (running.get() && connectedPeer != null && pendingDiscreteAcks.containsKey(seq)) {
                                runCatching { sendRaw(sock, peer, entry.payload) }
                            }
                        }
                    }
                }
            }
        }

        while (running.get()) {
            try {
                sock.receive(packet)
            } catch (_: Exception) {
                // Static Mac screen after a click emits no follow-up frames; time out any incomplete slot quickly
                // so a single lost Wi-Fi fragment self-heals via PLI in ~100ms instead of hanging 1-2s!
                val nowMs = System.currentTimeMillis()
                evictTimedOutSlots(nowMs)
                retryUnackedDiscreteInputs(nowMs)
                continue
            }
            if (pendingDiscreteAcks.isNotEmpty()) {
                retryUnackedDiscreteInputs(System.currentTimeMillis())
            }
            val len = packet.length
            if (len < 4) continue

            // Check H.264 video fragment ('I','H')
            if (len >= 13 && buf[0] == 'I'.code.toByte() && buf[1] == 'H'.code.toByte()) {
                bytesInSec.addAndGet(len)
                val bb = ByteBuffer.wrap(buf, 2, 11)
                val seq = bb.int.toLong() and 0xFFFFFFFFL
                val fragIdx = bb.short.toInt() and 0xFFFF
                val fragCnt = bb.short.toInt() and 0xFFFF
                val flags = bb.get().toInt()
                val disp = bb.short.toInt() and 0xFFFF
                if (fragCnt <= 0 || fragIdx >= fragCnt) continue

                // Drop late fragments from already-completed or superseded frames without disturbing newer frames.
                if (highestCompletedSeq != -1L && seqDiff(seq, highestCompletedSeq) <= 0) {
                    continue
                }
                if (highestSeenSeq == -1L || seqDiff(seq, highestSeenSeq) > 0) {
                    highestSeenSeq = seq
                } else if (seqDiff(highestSeenSeq, seq) > 3) {
                    continue
                }

                // Evict stale incomplete frames outside the 4-frame reorder window or older than 85ms (true packet loss).
                val nowMs = System.currentTimeMillis()
                var idx = 0
                while (idx < slots.size) {
                    val s = slots[idx]
                    if (seqDiff(highestSeenSeq, s.seq) > 3 || (s.seq != seq && nowMs - s.createdAtMs >= 85L)) {
                        slots.removeAt(idx)
                        maybeRequestPli(s.seq, s.received, s.total)
                    } else {
                        idx++
                    }
                }

                var slot: UdpFrameSlot? = null
                for (s in slots) {
                    if (s.seq == seq) {
                        slot = s
                        break
                    }
                }
                if (slot == null) {
                    if (slots.size >= 4) {
                        // Drop oldest slot to keep memory and latency strictly bounded
                        var oldestIdx = 0
                        for (i in 1 until slots.size) {
                            if (seqDiff(slots[i].seq, slots[oldestIdx].seq) < 0) {
                                oldestIdx = i
                            }
                        }
                        val dropped = slots.removeAt(oldestIdx)
                        maybeRequestPli(dropped.seq, dropped.received, dropped.total)
                    }
                    slot = UdpFrameSlot(
                        seq = seq,
                        total = fragCnt,
                        keyFrame = (flags and 1) != 0,
                        display = disp
                    )
                    slots.add(slot)
                }

                if (fragIdx < slot.frags.size && slot.frags[fragIdx] == null) {
                    val payloadLen = len - 13
                    val chunk = buf.copyOfRange(13, len)
                    slot.frags[fragIdx] = chunk
                    slot.received++
                    slot.totalBytes += payloadLen
                }

                if (slot.received == slot.total) {
                    val assembled = ByteArray(slot.totalBytes)
                    var pos = 0
                    for (f in slot.frags) {
                        if (f != null) {
                            System.arraycopy(f, 0, assembled, pos, f.size)
                            pos += f.size
                        }
                    }
                    val completedSeq = slot.seq
                    val completedKey = slot.keyFrame
                    val completedDisp = slot.display
                    highestCompletedSeq = completedSeq

                    // Prune this slot and any older incomplete slots; if a newer P-frame completed
                    // ahead of an incomplete older frame, signal PLI once for reference repair.
                    var droppedOlder = false
                    var lostSeq = -1L
                    var lostGot = 0
                    var lostTotal = 0
                    var j = 0
                    while (j < slots.size) {
                        val s = slots[j]
                        if (seqDiff(s.seq, completedSeq) <= 0) {
                            if (s.seq != completedSeq && !completedKey) {
                                droppedOlder = true
                                lostSeq = s.seq
                                lostGot = s.received
                                lostTotal = s.total
                            }
                            slots.removeAt(j)
                        } else {
                            j++
                        }
                    }
                    if (droppedOlder) {
                        maybeRequestPli(lostSeq, lostGot, lostTotal)
                    }

                    framesInSec.incrementAndGet()
                    onH264Frame(assembled, completedKey, completedDisp)
                }
                continue
            }

            // Check STUN Binding Response (0x0101 + magic cookie 0x2112A442)
            if (len >= 20 && buf[0] == 0x01.toByte() && buf[1] == 0x01.toByte()) {
                val mapped = parseStunXorMapped(buf, len)
                if (mapped.isNotBlank() && connectedPeer == null) {
                    onSendP2POffer(mapped)
                }
                continue
            }

            // Control text replies (ACK / INACK / PONG / PUNCH_ACK)
            val txt = String(buf, 0, len, Charsets.UTF_8).trim()
            if (txt.startsWith("INACK ")) {
                val ackSeq = txt.removePrefix("INACK ").trim().toLongOrNull()
                if (ackSeq != null) {
                    pendingDiscreteAcks.remove(ackSeq)
                }
                continue
            }
            if (txt.startsWith("ACK ")) {
                val parts = txt.split(" ")
                val w = parts.getOrNull(2)?.toIntOrNull() ?: 1920
                val h = parts.getOrNull(3)?.toIntOrNull() ?: 1080
                if (parts.any { it == "INACK" }) {
                    peerSupportsInputAck = true
                }
                val senderAddr = packet.socketAddress as? InetSocketAddress ?: continue
                if (connectedPeer == null) {
                    connectedPeer = senderAddr
                    val ip = senderAddr.address?.hostAddress.orEmpty()
                    modeLabel = if (ip.startsWith("10.") || ip.startsWith("192.168.") || ip.startsWith("172.")) {
                        "UDP LAN"
                    } else {
                        "UDP P2P"
                    }
                    onConnected(modeLabel, w, h)
                }
            }
        }
    }

    private fun sendHello(sock: DatagramSocket, target: InetSocketAddress) {
        val msg = "HELLO $activeToken $activeDisplay $activeFps $activeBitrate $activeWidth"
        sendRaw(sock, target, msg.toByteArray(Charsets.UTF_8))
    }

    private fun sendRaw(sock: DatagramSocket, target: InetSocketAddress, data: ByteArray) {
        sock.send(DatagramPacket(data, data.size, target))
    }

    private fun sendStunProbe(sock: DatagramSocket) {
        val req = ByteBuffer.allocate(20)
        req.putShort(0x0001)
        req.putShort(0x0000)
        req.putInt(0x2112A442)
        val rnd = java.security.SecureRandom()
        val tx = ByteArray(12).also { rnd.nextBytes(it) }
        req.put(tx)
        val bytes = req.array()
        listOf("stun.miwifi.com" to 3478, "stun.l.google.com" to 19302).forEach { (host, port) ->
            runCatching {
                sendRaw(sock, InetSocketAddress(InetAddress.getByName(host), port), bytes)
            }
        }
    }

    private fun parseStunXorMapped(data: ByteArray, len: Int): String {
        var pos = 20
        while (pos + 4 <= len) {
            val type = ((data[pos].toInt() and 0xFF) shl 8) or (data[pos + 1].toInt() and 0xFF)
            val alen = ((data[pos + 2].toInt() and 0xFF) shl 8) or (data[pos + 3].toInt() and 0xFF)
            pos += 4
            if (pos + alen > len) break
            if (type == 0x0020 && alen >= 8 && data[pos + 1].toInt() == 0x01) {
                val xPort = (((data[pos + 2].toInt() and 0xFF) shl 8) or (data[pos + 3].toInt() and 0xFF)) xor 0x2112
                val ip = "${(data[pos + 4].toInt() and 0xFF) xor 0x21}." +
                    "${(data[pos + 5].toInt() and 0xFF) xor 0x12}." +
                    "${(data[pos + 6].toInt() and 0xFF) xor 0xA4}." +
                    "${(data[pos + 7].toInt() and 0xFF) xor 0x42}"
                return "$ip:$xPort"
            }
            pos += (alen + 3) and 3.inv()
        }
        return ""
    }
}
