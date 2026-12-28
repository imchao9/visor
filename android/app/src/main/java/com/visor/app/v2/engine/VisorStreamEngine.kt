package com.visor.app.v2.engine

import android.content.Context
import android.view.Surface
import com.google.gson.Gson
import com.visor.app.data.ComputerUseActionDto
import com.visor.app.data.NodeDto
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetSocketAddress
import java.net.SocketTimeoutException
import java.net.URLEncoder
import java.nio.ByteBuffer
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicLong
import java.util.concurrent.atomic.AtomicReference

internal data class StreamSettings(
    val mode: StreamMode,
    val preset: DisplayPreset,
    val landscape: Boolean,
    val gameFps: Int = 60,
    val portraitSplit: Boolean = false,
    val displayIndex: Int = 1,
    val targetFps: Int = 60
) {
    val fps get() = (if (targetFps > 60) targetFps else if (mode == StreamMode.GAME) gameFps else targetFps).coerceIn(60, 120)
    val vd get() = when (preset) {
        DisplayPreset.AUTO_FIT -> when {
            landscape -> "3840x2160@2"
            portraitSplit -> "2160x2700@2"
            else -> "1600x3200@2"
        }
        DisplayPreset.NATIVE_4K -> "scale4k"
        DisplayPreset.MAC_SCREEN -> "off"
    }
    fun bitrate(route: String): Int {
        val lan = route == "LAN"
        return when (mode) {
            StreamMode.OFFICE -> if (lan) 28000 else 24000
            StreamMode.CINEMA -> 32000
            StreamMode.GAME -> if (lan) 30000 else 28000
        }
    }
}

internal class VisorStreamEngine(
    context: Context,
    private val node: NodeDto,
    private val settings: StreamSettings,
    private val relayServerUrl: String = "",
    private val relayApiKey: String = "",
    private val onReady: (StreamProtocol.Ack, TelemetryState) -> Unit,
    private val onStats: (TelemetryState) -> Unit,
    onVoice: (SkydiveVoiceState) -> Unit,
    private val onSky: (String) -> Unit,
    private val onKeyboardError: (String) -> Unit = {},
    private val onTextFocus: (Boolean) -> Unit = {},
    private val onCurtain: (Boolean) -> Unit = {},
    private val onFrontApp: (String, String) -> Unit = { _, _ -> },
    private val onError: (String) -> Unit
) : Runnable {
    private val gson = Gson()
    private val token = node.lanToken
    private val inputs = ArrayBlockingQueue<ComputerUseActionDto>(256)
    private val voicePackets = ArrayBlockingQueue<ByteArray>(12)
    private val voice = SkydiveVoiceBridge(context, token, { command ->
        if (!closed) runCatching { queueSky(if (command == "START") "START@openai" else command) }
            .onFailure { onSky("ERROR") }
    }, { bytes ->
        if (!voicePackets.offer(bytes)) {
            voicePackets.poll()
            voicePackets.offer(bytes)
        }
    }, onVoice)
    private val pli = PliRequests()
    private val failures = DecoderFailures()
    private val assembler = FecFrameAssembler { pli.networkLoss(); sendPendingPli() }
    @Volatile private var decoder: HardwareVideoSurfaceDecoder? = null
    private var bound: Surface? = null
    @Volatile private var player: LowLatencyAudioPlayer? = null
    @Volatile private var ack: StreamProtocol.Ack? = null
    private var stats = TelemetryState()
    private var codec = "h264"
    private var targetRate = 0
    @Volatile private var rate = 0
    private val sequence = AtomicLong(0L)
    private val inputTx = Executors.newSingleThreadExecutor { r ->
        Thread(r, "VisorInputTx").apply {
            priority = Thread.MAX_PRIORITY
            isDaemon = true
        }
    }
    private val keyboardTx = Executors.newSingleThreadExecutor { r ->
        Thread(r, "VisorKeyboardTx").apply { isDaemon = true }
    }
    @Volatile private var activeUdpSocket: DatagramSocket? = null
    @Volatile private var activeRelayWs: WebSocket? = null
    @Volatile private var activeRelayToken: String = ""
    private var lastRttMs = -1
    private var jitterEma = 0f
    @Volatile private var pingAt = -1L
    private val audioSession = StreamAudioSession()
    @Volatile private var lastAudio = -1L
    private val frameLoss = FrameLoss()
    @Volatile private var awaitingVideoSince = -1L
    private var retriedVideo = false
    private var frames = 0
    private var bytes = 0L
    private val adaptation = BitrateController()
    private val pressure = AtomicBoolean()
    private var feedbackAt = 0L
    private var lastTimeout = -1L
    @Volatile private var opus: OpusStereo? = null
    private var decodeFailures = 0
    private val pending = InputRetries()
    private val keyboard = KeyboardDelivery()
    @Volatile private var currentRoute = "LAN"
    @Volatile private var pendingMode: StreamMode? = null
    @Volatile private var closed = false
    @Volatile private var surface: Surface? = null
    private val muted get() = audioSession.muted
    @Volatile private var resumeProbePending = false
    @Volatile var lossRate = 0f
        private set

    @Synchronized fun attachSurface(value: Surface?) {
        if (value !== surface && value != null && awaitingVideoSince >= 0) awaitingVideoSince = now()
        surface = value
        if (value == null || value !== bound) releaseDecoder()
    }
    fun onForegroundResumed() {
        resumeProbePending = true
        pli.sync()
    }
    @Synchronized fun setMuted(value: Boolean) {
        audioSession.setMuted(value)
        player?.setMuted(value)
    }
    fun startListening() { if (!closed) voice.startListening() }
    fun stopListening() = voice.stopListening()
    fun setCurtain(enabled: Boolean) {
        voicePackets.offer("CURTAIN $token ${if (enabled) 1 else 0}".toByteArray())
    }
    // Commands are ordered independently of the lossy microphone frame queue.
    private data class SkyRequest(val id: String, val command: String, var attempts: Int = 0, var due: Long = 0)
    private val sky = ArrayDeque<SkyRequest>()
    private var queryAt = 0L

    private fun queueSky(command: String) = synchronized(sky) {
        StreamProtocol.skydive(token, command)
        check(!closed && (sky.size < 32 || command == "STOP")) { "请检查连接后重试" }
        sky.addLast(SkyRequest("#" + java.util.UUID.randomUUID(), command))
    }

    private fun flushSky(time: Long, routeToken: String, send: (String) -> Unit) {
        val line = synchronized(sky) {
            if (sky.isEmpty() && time >= queryAt) {
                queryAt = time + 3000
                return@synchronized StreamProtocol.skydive(routeToken, "QUERY")
            }
            val next = sky.firstOrNull() ?: return
            if (time < next.due) return
            if (next.attempts++ >= 20) {
                sky.removeFirst()
                return@synchronized null
            }
            next.due = time + 400
            "SKYDIVE $routeToken ${next.id} ${next.command}"
        }
        if (line == null) {
            voice.stopListening()
            onSky("TIMEOUT")
        } else send(line)
    }

    private fun skyReply(line: String) {
        val result = line.removePrefix("SKYDIVE_ACK ").substringBefore(" #")
        synchronized(sky) {
            if (line.contains(" #")) {
                if (sky.firstOrNull()?.id != line.substringAfterLast(' ')) return
                sky.removeFirst()
            } else if (sky.any { it.command.startsWith("ENGINE ") }) return
        }
        if (result == "ERROR") voice.stopListening()
        if (result == "START MIC=0") {
            voice.stopListening()
            stats = stats.copy(micBridgeReady = false)
            onStats(stats)
        }
        onSky(result)
    }
    fun toggle() = queueSky("TOGGLE")
    fun selectSky(engine: String) = queueSky("ENGINE $engine")
    fun sendSkydiveText(text: String, engine: String) =
        queueSky("TEXT@$engine " + text.replace('\r', ' ').replace('\n', ' ').trim())

    fun input(action: ComputerUseActionDto) {
        if (closed) return
        val ordered = action.action in keyboardActions
        val generation = keyboard.generation
        val udpSock = activeUdpSocket
        val relayWs = activeRelayWs
        val negotiated = ack
        if (negotiated != null && (udpSock != null || relayWs != null)) {
            val tx = if (ordered) keyboardTx else inputTx
            runCatching {
                tx.execute {
                    if (closed || (ordered && generation != keyboard.generation)) return@execute
                    fun fail() {
                        if (ordered && keyboard.reset(generation) && !closed) onKeyboardError(keyboardError)
                    }
                    val seq = sequence.incrementAndGet()
                    val stamped = action.copy(seq = seq)
                    if (udpSock != null) {
                        val reliable = negotiated.inAck && action.action !in continuous
                        val data = "INPUT $token ${gson.toJson(stamped)}".toByteArray()
                        if (data.size > 8192) return@execute fail()
                        if (ordered && reliable) {
                            keyboard.deliver(seq, generation, onTimeout = {
                                if (!closed) onKeyboardError("网络抖动导致按键确认超时，已暂停后续输入，请核对密码框")
                            }) {
                                if (!closed && activeUdpSocket === udpSock) runCatching { udpSock.sendBytes(data) }
                            }
                        } else {
                            if (reliable) synchronized(pending) { pending.track(seq, data, now()) }
                            runCatching { udpSock.sendBytes(data) }.onFailure { fail() }
                        }
                    } else if (relayWs != null) {
                        val line = "INPUT $activeRelayToken ${gson.toJson(stamped)}"
                        if (line.length > 8192 || !runCatching { relayWs.send(line) }.getOrDefault(false)) fail()
                    }
                }
            }
            return
        }
        // Never replay a password from the unnegotiated pointer backlog on a new route.
        if (ordered) {
            if (!closed) onKeyboardError("远程连接未就绪，请核对密码框后重新输入")
            return
        }
        if (inputs.remainingCapacity() < 16 && action.action in continuous) return
        inputs.offer(action)
    }

    fun updateMode(mode: StreamMode) {
        pendingMode = mode
    }

    fun close() {
        closed = true
        attachSurface(null)
        activeUdpSocket = null
        activeRelayWs = null
        voice.stopListening()
        keyboard.reset()
        keyboardTx.shutdownNow()
        runCatching { inputTx.shutdownNow() }
    }

    private fun candidates() = node.lanAddrs.mapNotNull { spec ->
        val ip = spec.substringBefore(':')
        val octets = ip.split('.')
        if (octets.size != 4 || octets.any { it.toIntOrNull() !in 0..255 }) return@mapNotNull null
        val port = if (':' in spec) spec.substringAfter(':').toIntOrNull() else node.udpPort
        if (port == null || port !in 1..65535) return@mapNotNull null
        InetSocketAddress(ip, port)
    }.distinct()

    private fun hello(kbps: Int) = StreamProtocol.hello(token, settings.displayIndex.coerceAtLeast(1), settings.fps, kbps,
        3840, codec, !muted, true, settings.vd, audioSession.allowOpus).toByteArray()

    @Volatile private var wire: SecureWire? = null
    private fun DatagramSocket.sendBytes(data: ByteArray) {
        val encoded = wire?.seal(data) ?: return
        send(DatagramPacket(encoded, encoded.size))
    }

    private fun canUseCloudRelay() =
        relayServerUrl.isNotBlank() && relayApiKey.isNotBlank() && node.id.isNotBlank()

    private fun buildRelayWsUrl(): String {
        val base = relayServerUrl.trim().trimEnd('/')
        val wsBase = when {
            base.startsWith("https://", ignoreCase = true) -> "wss://" + base.substring(8)
            base.startsWith("http://", ignoreCase = true) -> "ws://" + base.substring(7)
            base.startsWith("wss://", ignoreCase = true) || base.startsWith("ws://", ignoreCase = true) -> base
            else -> "wss://$base"
        }
        val encodedId = URLEncoder.encode(node.id, "UTF-8")
        return "$wsBase/ws/relay?node_id=$encodedId"
    }

    private fun relayTargetBitrate(mode: StreamMode = settings.mode) = relayBudget(mode, muted)

    private fun sendPendingPli() {
        val ws = activeRelayWs
        val udp = activeUdpSocket
        if (ws == null && udp == null) return
        pli.sendIfDue(now()) {
            if (ws != null) ws.send("PLI $activeRelayToken")
            else if (udp != null && !udp.isClosed && wire != null) {
                udp.sendBytes("PLI $token".toByteArray())
                true
            } else false
        }
    }

    override fun run() {
        if (closed) return
        val allowRelay = canUseCloudRelay()
        var fallbackToRelay = false
        try {
            val targets = candidates()
            codec = HardwareVideoSurfaceDecoder.preferredCodec()
            if (targets.isEmpty() || token.isBlank()) {
                if (allowRelay) {
                    fallbackToRelay = true
                } else {
                    onError("节点缺少局域网直连信息")
                    return
                }
            }
            if (!fallbackToRelay) {
                val lanProbeTimeoutMs = if (allowRelay) 2200L else 9000L
                val lanHelloIntervalMs = if (allowRelay) 800L else 2500L
                DatagramSocket().use { socket ->
                    socket.receiveBufferSize = 8 * 1024 * 1024
                    socket.soTimeout = 8
                    val clientSalt = ByteArray(16).also { java.security.SecureRandom().nextBytes(it) }
                    val query = "IQ01".toByteArray() + clientSalt
                    val sessions = mutableMapOf<java.net.SocketAddress, SecureWire>()
                    val buffer = ByteArray(65535)
                    val packet = DatagramPacket(buffer, buffer.size)
                    val started = now()
                    var nextHello = started
                    var nextPing = started
                    var lastReply = started
                    var sampled = started
                    var confirmAt = Long.MAX_VALUE
                    var resumeProbeSentAt = -1L
                    var resumeReplyDeadline = Long.MAX_VALUE
                    try {
                        while (!closed) {
                            val time = now()
                            if (ack == null) {
                                if (time - started >= lanProbeTimeoutMs) {
                                    if (allowRelay) {
                                        fallbackToRelay = true
                                        break
                                    }
                                    return onError("直连超时，请检查 Mac 和网络")
                                }
                                if (time >= nextHello) {
                                    if (!allowRelay && time - started >= 5000) codec = "h264"
                                    // Fan out before reading any response. An unreachable route must not abort the race.
                                    for (target in targets) {
                                        val data = sessions[target]?.seal(hello(settings.bitrate(StreamProtocol.transport(target.hostString)))) ?: query
                                        runCatching { socket.send(DatagramPacket(data, data.size, target)) }
                                    }
                                    nextHello = time + lanHelloIntervalMs
                                }
                            } else {
                                if (resumeProbePending) {
                                    resumeProbePending = false
                                    resumeProbeSentAt = time
                                    resumeReplyDeadline = time + 2200L
                                    nextPing = time
                                    pli.sync()
                                }
                                if (resumeProbeSentAt >= 0L) {
                                    if (lastReply >= resumeProbeSentAt) {
                                        resumeProbeSentAt = -1L
                                        resumeReplyDeadline = Long.MAX_VALUE
                                    } else if (time >= resumeReplyDeadline) {
                                        return onError("直连待恢复")
                                    }
                                } else if (time - lastReply >= 6500) {
                                    return onError("直连已中断")
                                }
                                if (surface?.isValid == true && awaitingVideoSince >= 0 && time - awaitingVideoSince >= 4000) {
                                    if (retriedVideo) return onError("Mac 未返回可解码的视频帧")
                                    retriedVideo = true
                                    awaitingVideoSince = time
                                    codec = "h264"
                                    releaseDecoder()
                                    socket.sendBytes(hello(targetRate))
                                }
                                if (audioSession.needsHello(time) ||
                                    (time >= confirmAt && synchronized(pending) { pending.isEmpty() })) {
                                    // The Mac serves one peer. Reassert the winner after late racing HELLOs.
                                    socket.sendBytes(hello(targetRate))
                                    confirmAt = Long.MAX_VALUE
                                }
                                feedback(time) { socket.sendBytes(it.toByteArray()) }
                                if (time >= nextPing) {
                                    pingAt = time
                                    socket.sendBytes(StreamProtocol.ping(token, time).toByteArray())
                                    nextPing = time + 100
                                }
                                flushControls(socket, time)
                                assembler.expire(time)
                                if (takeDecoderFailure()) {
                                    if (codec == "hevc") {
                                        codec = "h264"
                                        awaitingVideoSince = time
                                        socket.sendBytes(hello(targetRate))
                                    } else if (++decodeFailures >= 3) return onError("硬件解码失败")
                                    pli.sync()
                                }
                                bindDecoder()
                                sendPendingPli()
                                if (time - sampled >= 1000) {
                                    sample(time, time - sampled)
                                    sampled = time
                                }
                            }
                            packet.length = buffer.size
                            try { socket.receive(packet) } catch (_: SocketTimeoutException) { continue }
                            val received = now()
                            if (ack == null) {
                                if (packet.socketAddress !in targets || packet.length > 512) continue
                                val source = packet.socketAddress
                                if (packet.length == 36 && ByteBuffer.wrap(buffer).int == 0x49523031 &&
                                    buffer.copyOfRange(4, 20).contentEquals(clientSalt)) {
                                    val channel = sessions.getOrPut(source) { SecureWire(token, buffer.copyOfRange(4, 36)) }
                                    val sealedHello = channel.seal(hello(settings.bitrate(StreamProtocol.transport(packet.address.hostAddress.orEmpty()))))
                                    socket.send(DatagramPacket(sealedHello, sealedHello.size, source))
                                    continue
                                }
                                val channel = sessions[source] ?: continue
                                val decoded = channel.open(buffer, packet.length) ?: continue
                                val reply = StreamProtocol.parseAck(String(decoded)) ?: continue
                                wire = channel
                                socket.connect(packet.socketAddress)
                                activeUdpSocket = socket
                                val hostIp = packet.address.hostAddress.orEmpty()
                                val route = StreamProtocol.transport(hostIp)
                                currentRoute = route
                                targetRate = settings.bitrate(route)
                                rate = targetRate
                                stats = stats.copy(
                                    transportLabel = route,
                                    endpoint = "$hostIp:${packet.port}",
                                    targetFps = settings.fps,
                                    targetBitrateMbps = rate / 1000f
                                )
                                negotiated(reply)
                                awaitingVideoSince = received
                                if (targets.size > 1) confirmAt = received + 300
                                sampled = received
                            } else {
                                val decoded = wire?.open(buffer, packet.length) ?: continue
                                receive(decoded, decoded.size, received)
                            }
                            lastReply = received
                        }
                    } finally {
                        activeUdpSocket = null
                        keyboard.reset()
                        voice.stopListening()
                        if (socket.isConnected) runCatching {
                            flushControls(socket, now())
                            socket.sendBytes("STOP $token".toByteArray())
                        }
                    }
                }
            }
            if (fallbackToRelay && !closed) {
                runCloudRelay()
            }
        } catch (_: Exception) {
            if (!closed) {
                if (allowRelay && !fallbackToRelay && ack == null) {
                    runCloudRelay()
                } else {
                    onError("无法建立或维持远程连接")
                }
            }
        } finally {
            closed = true
            activeUdpSocket = null
            activeRelayWs = null
            keyboard.reset()
            keyboardTx.shutdownNow()
            runCatching { inputTx.shutdownNow() }
            voice.stopListening()
            opus?.close()
            player?.close()
            releaseDecoder()
        }
    }

    private fun runCloudRelay() {
        val relayTok = token.ifBlank { "relay" }
        val wsUrl = buildRelayWsUrl()
        val client = OkHttpClient.Builder()
            .connectTimeout(8, TimeUnit.SECONDS)
            .readTimeout(0, TimeUnit.MILLISECONDS)
            .pingInterval(20, TimeUnit.SECONDS)
            .build()
        val req = Request.Builder()
            .url(wsUrl)
            .header("Authorization", "Bearer $relayApiKey")
            .build()

        val wsClosed = CountDownLatch(1)
        val wsRef = AtomicReference<WebSocket?>(null)
        val errRef = AtomicReference<String?>(null)
        val opened = AtomicBoolean(false)
        val lastReply = AtomicLong(now())
        val relayFps = minOf(settings.fps, 60)
        currentRoute = "CLOUD 4K"
        var relayMode = settings.mode
        targetRate = relayTargetBitrate(relayMode)
        rate = targetRate

        fun sendRelayHello(ws: WebSocket, c: String, kbps: Int) {
            val line = StreamProtocol.hello(relayTok, settings.displayIndex.coerceAtLeast(1), relayFps, kbps, 3840, c, !muted, false, settings.vd, audioSession.allowOpus)
            ws.send(line)
        }

        val listener = object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                wsRef.set(webSocket)
                opened.set(true)
                lastReply.set(now())
                sendRelayHello(webSocket, codec, rate)
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                val time = now()
                lastReply.set(time)
                val line = text.trim()
                when {
                    line == "CURTAIN 1" || line == "CURTAIN 0" -> onCurtain(line.endsWith("1"))
                    line.startsWith("ACK ") -> StreamProtocol.parseAck(line)?.let { reply ->
                        stats = stats.copy(
                            transportLabel = "CLOUD 4K",
                            endpoint = "WSS 4K HEVC",
                            targetFps = relayFps,
                            targetBitrateMbps = rate / 1000f
                        )
                        negotiated(reply)
                        awaitingVideoSince = time
                    }
                    line.startsWith("RATE ") -> hostRate(line)
                    line == "KEYBOARD_ERROR" -> { keyboard.reset(); onKeyboardError(keyboardError) }
                    line.startsWith("INACK ") -> line.substringAfter(' ').toLongOrNull()?.let { synchronized(pending) { pending.acknowledge(it) } }
                    line.startsWith("PONG") && pingAt >= 0 -> StreamProtocol.pongRtt(line, time, pingAt)?.let { rtt ->
                        if (adaptation.badRtt(rtt)) pressure.set(true)
                        if (lastRttMs >= 0) {
                            val diff = kotlin.math.abs(rtt - lastRttMs).toFloat()
                            jitterEma = jitterEma * 0.7f + diff * 0.3f
                            player?.hintJitterMs(jitterEma.toInt())
                        }
                        lastRttMs = rtt
                        pingAt = -1
                        stats = stats.copy(rttMs = rtt, jitterMs = jitterEma.toInt())
                        onStats(stats)
                    }
                    line == "FOCUS TEXT" -> onTextFocus(true)
                    line == "FOCUS NONE" -> onTextFocus(false)
                    line.startsWith("APP ") -> {
                        val payload = line.removePrefix("APP ")
                        val sep = payload.indexOf('|')
                        if (sep > 0) onFrontApp(payload.substring(0, sep), payload.substring(sep + 1))
                    }
                    line.startsWith("SKYDIVE_ACK ") -> skyReply(line)
                }
            }

            override fun onMessage(webSocket: WebSocket, byteString: ByteString) {
                val time = now()
                lastReply.set(time)
                val n = byteString.size
                if (n < 6) return
                bytes += n
                when (byteString[0].toInt() and 0xFF) {
                    0x01 -> {
                        if (n == 6) return
                        val seq = ((byteString[1].toInt() and 0xFF) shl 24) or
                            ((byteString[2].toInt() and 0xFF) shl 16) or
                            ((byteString[3].toInt() and 0xFF) shl 8) or
                            (byteString[4].toInt() and 0xFF)
                        val key = (byteString[5].toInt() and 0x01) != 0
                        val payload = byteString.substring(6).toByteArray()
                        if (ack?.codec == codec && key) {
                            awaitingVideoSince = -1L
                            retriedVideo = false
                        }
                        frames++
                        bindDecoder()
                        decoder?.offer(FecFrameAssembler.Frame(seq, payload, key, ack?.display ?: 1))
                    }
                    0x04 -> receiveOpus(byteString.toByteArray(), true, time)
                    0x02 -> {
                        val frame = byteString.toByteArray()
                        val samples = ImaAdpcmCodec.decodeRelayStereoAudio(frame) ?: return
                        if (!audioSession.acceptSequence(ByteBuffer.wrap(frame).getInt(1), ima = true)) return
                        lastAudio = time
                        player?.offer(samples, packetMs = 10)
                    }
                }
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                val code = response?.code
                val msg = when (code) {
                    503 -> "Mac 节点当前离线，请确认 Mac 端 Visor 正在运行"
                    401, 403 -> "云端鉴权失败，请检查服务器 API Key"
                    else -> "云端 4K 中继连接中断: ${t.message ?: "网络异常"}"
                }
                errRef.compareAndSet(null, msg)
                wsClosed.countDown()
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                errRef.compareAndSet(null, "云端 4K 连接已关闭")
                wsClosed.countDown()
            }
        }

        val ws = client.newWebSocket(req, listener)
        wsRef.set(ws)
        activeRelayToken = relayTok
        activeRelayWs = ws
        val started = now()
        var nextHello = started + 2200
        var nextPing = started
        var sampled = started
        var resumeProbeSentAt = -1L
        var resumeReplyDeadline = Long.MAX_VALUE
        try {
            while (!closed && wsClosed.count > 0) {
                val time = now()
                val activeWs = wsRef.get()
                if (!opened.get()) {
                    if (time - started >= 9500) {
                        errRef.compareAndSet(null, "连接云端 4K 服务器超时，请检查 5G 网络")
                        break
                    }
                } else if (ack == null) {
                    if (time - started >= 11000) {
                        errRef.compareAndSet(null, "Mac 端未响应云端 4K 中继（请确认 Mac 端已更新并在线）")
                        break
                    }
                    if (time >= nextHello && activeWs != null) {
                        if (time - started >= 6000) codec = "h264"
                        sendRelayHello(activeWs, codec, targetRate)
                        nextHello = time + 2500
                    }
                } else if (activeWs != null) {
                    if (resumeProbePending) {
                        resumeProbePending = false
                        resumeProbeSentAt = time
                        resumeReplyDeadline = time + 2800L
                        nextPing = time
                        pli.sync()
                    }
                    if (resumeProbeSentAt >= 0L) {
                        if (lastReply.get() >= resumeProbeSentAt) {
                            resumeProbeSentAt = -1L
                            resumeReplyDeadline = Long.MAX_VALUE
                        } else if (time >= resumeReplyDeadline) {
                            errRef.compareAndSet(null, "云端 4K 连接待恢复")
                            break
                        }
                    } else if (time - lastReply.get() >= 14000) {
                        errRef.compareAndSet(null, "云端 4K 连接超时断开")
                        break
                    }
                    if (surface?.isValid == true && awaitingVideoSince >= 0 && time - awaitingVideoSince >= 5000) {
                        if (retriedVideo) {
                            errRef.compareAndSet(null, "Mac 未返回可解码的 4K 视频帧")
                            break
                        }
                        retriedVideo = true
                        awaitingVideoSince = time
                        codec = "h264"
                        releaseDecoder()
                        sendRelayHello(activeWs, codec, targetRate)
                    }
                    feedback(time) { activeWs.send(it) }
                    if (time >= nextPing) {
                        pingAt = time
                        activeWs.send(StreamProtocol.ping(relayTok, time))
                        nextPing = time + 100
                    }
                    val nextMode = pendingMode
                    if (nextMode != null) {
                        pendingMode = null
                        relayMode = nextMode
                        val desired = relayTargetBitrate(relayMode)
                        if (desired != targetRate) {
                            targetRate = desired
                            activeWs.send("BITRATE $relayTok $desired")
                            rate = if (ack?.abr == true) minOf(rate, desired) else desired
                            stats = stats.copy(targetBitrateMbps = rate / 1000f)
                            onStats(stats)
                        }
                    }
                    if (audioSession.needsHello(time, reliable = true)) {
                        targetRate = relayTargetBitrate(relayMode)
                        rate = if (ack?.abr == true) minOf(targetRate, 16000) else targetRate
                        sendRelayHello(activeWs, codec, targetRate)
                    }
                    flushSky(time, relayTok) { activeWs.send(it) }
                    while (true) {
                        val vp = voicePackets.poll() ?: break
                        if (vp.size > 4 && vp[0] == 'I'.code.toByte() && vp[1] == 'M'.code.toByte()) {
                            val prefixed = ByteArray(1 + vp.size)
                            prefixed[0] = 0x03
                            System.arraycopy(vp, 0, prefixed, 1, vp.size)
                            activeWs.send(prefixed.toByteString())
                        } else {
                            activeWs.send(String(vp))
                        }
                    }
                    while (true) {
                        val input = inputs.poll() ?: break
                        val action = input.copy(seq = sequence.incrementAndGet())
                        val line = "INPUT $relayTok ${gson.toJson(action)}"
                        if (line.length <= 8192) activeWs.send(line)
                    }
                    if (takeDecoderFailure()) {
                        if (codec == "hevc") {
                            codec = "h264"
                            awaitingVideoSince = time
                            sendRelayHello(activeWs, codec, targetRate)
                        } else if (++decodeFailures >= 3) {
                            errRef.compareAndSet(null, "硬件解码失败")
                            break
                        }
                        pli.sync()
                    }
                    bindDecoder()
                    sendPendingPli()
                    if (time - sampled >= 1000) {
                        val dt = (time - sampled).coerceAtLeast(1)
                        val fps = (frames * 1000f / dt).toInt()
                        val mbps = (bytes * 8f / dt) / 1000f
                        frames = 0
                        bytes = 0
                        stats = stats.copy(
                            fps = fps,
                            bitrateMbps = mbps,
                            targetBitrateMbps = rate / 1000f,
                            lossPercent = 0f,
                            audioActive = !muted && player?.active == true && time - lastAudio <= 2500
                        )
                        onStats(stats)
                        sampled = time
                    }
                }
                Thread.sleep(10)
            }
        } finally {
            activeRelayWs = null
            keyboard.reset()
            runCatching { ws.close(1000, "bye") }
            client.dispatcher.executorService.shutdown()
            client.connectionPool.evictAll()
        }
        if (!closed) {
            onError(errRef.get() ?: "云端 4K 中继连接断开")
        }
    }

    private fun flushControls(socket: DatagramSocket, time: Long) {
        val nextMode = pendingMode
        if (nextMode != null) {
            pendingMode = null
            val desired = StreamSettings(nextMode, settings.preset, settings.landscape, settings.gameFps).bitrate(currentRoute)
            if (desired != targetRate) {
                targetRate = desired
                socket.sendBytes(StreamProtocol.bitrate(token, desired))
                rate = if (ack?.abr == true) minOf(rate, desired) else desired
                stats = stats.copy(targetBitrateMbps = rate / 1000f)
                onStats(stats)
            }
        }
        flushSky(time, token) { socket.sendBytes(it.toByteArray()) }
        while (true) socket.sendBytes(voicePackets.poll() ?: break)
        while (true) {
            val input = inputs.poll() ?: break
            val reliable = ack?.inAck == true && input.action !in continuous
            val seq = sequence.incrementAndGet()
            val action = input.copy(seq = seq)
            val data = "INPUT $token ${gson.toJson(action)}".toByteArray()
            if (data.size > 8192) continue
            socket.sendBytes(data)
            if (reliable) synchronized(pending) { pending.track(seq, data, time) }
        }
        synchronized(pending) { pending.retryDue(time) { socket.sendBytes(it) } }
    }

    private fun negotiated(reply: StreamProtocol.Ack) {
        if (reply != ack) releaseDecoder()
        if (reply.abr && ack == null) rate = minOf(16000, targetRate)
        codec = reply.codec
        synchronized(this) {
            audioSession.negotiated(reply.audio, reply.opus)
            if (reply.audio) {
                if (player == null) player = LowLatencyAudioPlayer()
                player?.setMuted(muted)
            }
            ack = reply
        }
        stats = stats.copy(
            targetBitrateMbps = rate / 1000f,
            codecLabel = if (codec == "hevc") "HEVC" else "H.264",
            streamWidth = reply.width,
            streamHeight = reply.height,
            resolutionLabel = when (maxOf(reply.width, reply.height)) {
                in 3800..Int.MAX_VALUE -> "4K"
                in 2800..3799 -> "3K"
                in 2400..2799 -> "2.5K"
                else -> "1080P"
            },
            micBridgeReady = reply.mic && token.isNotBlank(),
            virtualDisplayActive = reply.vd
        )
        onReady(reply, stats)
    }

    @Synchronized
    private fun takeDecoderFailure(): Boolean {
        if (!failures.consume(!closed && bound === surface && surface?.isValid == true)) return false
        releaseDecoder()
        return true
    }

    @Synchronized
    private fun releaseDecoder() {
        failures.detach()
        val old = decoder
        decoder = null
        bound = null
        old?.close()
    }

    @Synchronized
    private fun bindDecoder() {
        val current = surface?.takeIf { it.isValid }
        if (current === bound) return
        releaseDecoder()
        val config = ack ?: return
        if (closed || current == null || config.codec != codec) return
        bound = current
        val binding = failures.bind()
        decoder = HardwareVideoSurfaceDecoder(current, config, settings.fps) { fatal ->
            // This callback never takes the engine lock held during close/join.
            if (failures.report(binding, !closed && current === surface && current.isValid, fatal) && !fatal) {
                pressure.set(true)
                pli.sync()
            }
        }
        pli.surfaceBound()
    }

    private fun receive(data: ByteArray, n: Int, time: Long) {
        if (n < 4) return
        val header = ByteBuffer.wrap(data)
        val magic = header.int
        when {
            magic == 0x494e5354 || magic == 0x49464543 || magic ushr 16 == 0x4948 -> {
                bytes += n
                val frame = assembler.accept(data, time, n) ?: return
                frameLoss.record(frame.id)
                if (ack?.codec == codec && frame.key) {
                    awaitingVideoSince = -1L
                    retriedVideo = false
                }
                frames++
                decoder?.offer(frame)
            }
            magic == 0x49415544 && n >= 12 -> {
                if (data[11].toInt() == 2) return receiveOpus(data, false, time)
                val seq = header.int
                val samples = ImaAdpcmCodec.decodeStereo(data, n) ?: return
                if (!audioSession.acceptSequence(seq, ima = true)) return
                lastAudio = time
                player?.offer(samples, packetMs = 10)
            }
            n <= 512 -> {
                val line = String(data, 0, n).trim()
                when {
                    line == "CURTAIN 1" || line == "CURTAIN 0" -> onCurtain(line.endsWith("1"))
                    line.startsWith("ACK ") -> StreamProtocol.parseAck(line)?.let { negotiated(it) }
                    line.startsWith("RATE ") -> hostRate(line)
                    line == "KEYBOARD_ERROR" -> { keyboard.reset(); onKeyboardError(keyboardError) }
                    line.startsWith("INACK ") -> line.substringAfter(' ').toLongOrNull()?.let {
                        keyboard.acknowledge(it)
                        synchronized(pending) { pending.acknowledge(it) }
                    }
                    line.startsWith("PONG") && pingAt >= 0 -> StreamProtocol.pongRtt(line, time, pingAt)?.let { rtt ->
                        if (adaptation.badRtt(rtt)) pressure.set(true)
                        if (lastRttMs >= 0) {
                            val diff = kotlin.math.abs(rtt - lastRttMs).toFloat()
                            jitterEma = jitterEma * 0.7f + diff * 0.3f
                            player?.hintJitterMs(jitterEma.toInt())
                        }
                        lastRttMs = rtt
                        stats = stats.copy(rttMs = rtt, jitterMs = kotlin.math.round(jitterEma).toInt())
                        pingAt = -1
                        onStats(stats)
                    }
                    line.startsWith("SKYDIVE_ACK ") -> skyReply(line)
                    line == "FOCUS TEXT" -> onTextFocus(true)
                    line == "FOCUS NONE" -> onTextFocus(false)
                    line.startsWith("APP ") -> {
                        val payload = line.removePrefix("APP ").trim()
                        val bid = payload.substringBefore('|').trim()
                        val name = payload.substringAfter('|', bid).trim()
                        if (bid.isNotEmpty()) onFrontApp(bid, name)
                    }
                }
            }
        }
    }

    private fun receiveOpus(data: ByteArray, relay: Boolean, time: Long) {
        if (!audioSession.allowOpus || muted || closed || player == null) return
        val packet = OpusPacket.parse(data, relay) ?: return
        if (!audioSession.acceptSequence(packet.sequence)) return
        if (opus == null) {
            opus = OpusStereo({ player?.offer(it) }) {
                audioSession.fallbackToIma()
            }
        }
        lastAudio = time
        opus?.offer(packet)
    }

    private fun hostRate(line: String) {
        val kbps = line.substringAfter(' ').toIntOrNull() ?: return
        if (kbps in 2000..32000 && ack?.abr == true) rate = kbps
    }

    // Feedback runs independently of one-second HUD samples. The daemon owns
    // the encoder loop. Older hosts only understand absolute BITRATE updates.
    private fun feedback(time: Long, send: (String) -> Unit) {
        val ping = pingAt
        val timeout = ping >= 0 && time - ping >= 95
        if (!pressure.get() && time < feedbackAt && (!timeout || ping == lastTimeout)) return
        feedbackAt = time + 25
        if (timeout) lastTimeout = ping
        val slow = pressure.getAndSet(false) || timeout
        val repairs = pli.takeRepairs()
        val routeToken = if (activeRelayWs != null) activeRelayToken else token
        if (ack?.abr == true) {
            if (slow || repairs > 0) send("SLOW $routeToken")
        } else {
            val next = adaptation.next(rate, targetRate, repairs, if (slow) 1f else 0f, time)
            if (next != rate) {
                send("BITRATE $routeToken $next")
                rate = next
            }
        }
    }

    private fun sample(time: Long, elapsed: Long) {
        lossRate = frameLoss.sample(frames)
        if (lossRate >= 0.04f) pressure.set(true)
        stats = stats.copy(
            fps = (frames * 1000L / elapsed).toInt(),
            targetFps = settings.fps,
            bitrateMbps = bytes * 0.008f / elapsed,
            targetBitrateMbps = rate / 1000f,
            lossPercent = (lossRate * 100f).coerceIn(0f, 100f),
            fecRecoveredCount = assembler.fecRecoveredCount,
            audioActive = !muted && player?.active == true && time - lastAudio < 500
        )
        onStats(stats)
        frames = 0
        bytes = 0
    }

    private companion object {
        val continuous = setOf("move", "mouse_drag", "scroll")
        fun now() = System.nanoTime() / 1_000_000
    }
}

internal fun relayBudget(mode: StreamMode, muted: Boolean): Int {
    val budget = when (mode) {
        StreamMode.OFFICE -> 28000
        StreamMode.GAME -> 30000
        StreamMode.CINEMA -> 32000
    }
    return (budget - if (muted) 0 else 400).coerceIn(2000, 32000)
}

/** Network loss is reported by the assembler. Surface and codec resyncs are local. */
internal class PliRequests {
    private var lastSent: Long? = null

    @Synchronized fun sendIfDue(now: Long, send: () -> Boolean) {
        val last = lastSent
        if (!consume(last == null || now - last >= 120)) return
        if (runCatching(send).getOrDefault(false)) lastSent = now else sync()
    }

    private val rebound = AtomicBoolean()
    private val local = AtomicBoolean()
    private var loss = false
    private var repairs = 0

    fun sync() = local.set(true)
    @Synchronized fun networkLoss() { loss = true }

    fun surfaceBound() = rebound.set(true)

    @Synchronized fun consume(intervalElapsed: Boolean = true): Boolean {
        val urgent = rebound.getAndSet(false)
        if (!urgent && !intervalElapsed) return false
        val sync = local.getAndSet(false) || urgent
        if (!loss) return sync
        loss = false
        repairs++
        return true
    }

    @Synchronized fun takeRepairs(): Int = repairs.also { repairs = 0 }
}

internal class BitrateController {
    private var baseline = Int.MAX_VALUE
    private var nextRise = 0L
    private var nextDrop = 0L

    fun badRtt(rtt: Int): Boolean {
        baseline = minOf(baseline, rtt)
        return rtt >= 120 || rtt >= baseline + 50
    }

    fun next(rate: Int, target: Int, repairs: Int, lossRate: Float, nowMs: Long): Int {
        val ceiling = target.coerceIn(2000, 32000)
        val current = rate.coerceIn(2000, ceiling)
        if (repairs > 0 || lossRate >= 0.04f) {
            nextRise = nowMs + 1000
            if (nowMs < nextDrop) return current
            nextDrop = nowMs + 150
            return maxOf(2000, current * 65 / 100)
        }
        if (nowMs < nextRise) return current
        nextRise = nowMs + 400
        return minOf(ceiling, current + maxOf(500, current / 10))
    }
}

private val keyboardActions = setOf("wake_screen", "hotkey", "press_key", "type", "type_enter")

private const val keyboardError = "按键未确认，请检查 Mac 画面和辅助功能权限"

// Only keyboardTx waits. The UDP reader acknowledges receipt before Mac execution.
// Invalidate already queued keys on timeout so a partial entry is not submitted.
internal class KeyboardDelivery {
    private data class Flight(val seq: Long, val received: CountDownLatch = CountDownLatch(1))
    @Volatile private var current: Flight? = null
    @Volatile var generation = 0L
        private set

    fun acknowledge(seq: Long) {
        current?.takeIf { it.seq == seq }?.received?.countDown()
    }

    @Synchronized fun reset(expected: Long? = null): Boolean {
        if (expected != null && generation != expected) return false
        generation++
        current?.received?.countDown()
        current = null
        return true
    }

    fun deliver(seq: Long, ticket: Long = generation, onTimeout: () -> Unit = {}, send: () -> Unit): Boolean {
        val packet = Flight(seq)
        synchronized(this) {
            if (ticket != generation) return false
            current = packet
        }
        try {
            for (delay in longArrayOf(75, 125, 250, 650)) {
                if (ticket != generation) return false
                send()
                if (packet.received.await(delay, TimeUnit.MILLISECONDS)) return ticket == generation
            }
            if (reset(ticket)) onTimeout()
            return false
        } catch (_: InterruptedException) {
            reset(ticket)
            Thread.currentThread().interrupt()
            return false
        } finally {
            synchronized(this) { if (current === packet) current = null }
        }
    }
}

internal class InputRetries {
    private data class Retry(val data: ByteArray, var due: Long, var left: Int = 3)
    private val packets = linkedMapOf<Long, Retry>()

    fun isEmpty() = packets.isEmpty()

    fun track(seq: Long, data: ByteArray, time: Long) {
        packets[seq] = Retry(data, time + 75)
    }

    fun acknowledge(seq: Long) {
        packets.remove(seq)
    }

    fun retryDue(time: Long, send: (ByteArray) -> Unit) {
        val iterator = packets.values.iterator()
        while (iterator.hasNext()) {
            val retry = iterator.next()
            if (time < retry.due) continue
            send(retry.data)
            retry.due = time + 90
            if (--retry.left == 0) iterator.remove()
        }
    }
}

/** An idle desktop can pause indefinitely. Only gaps in the uint32 frame sequence count. */
internal class FrameLoss {
    private var previous: Int? = null
    private var lost = 0

    fun record(id: Int) {
        previous?.let { lost += (id - it - 1).coerceIn(0, 120) }
        previous = id
    }

    fun sample(received: Int): Float {
        val ratio = lost.toFloat() / maxOf(1, received + lost)
        lost = 0
        return ratio
    }
}

// UI mute changes, transport polling and WebSocket ACKs can run on different threads.
internal class StreamAudioSession {
    @Volatile var muted = false
        private set
    private var audio: Boolean? = null
    private var attemptsLeft = 0
    private var retryAt = 0L
    private var lastAudioSeq: Int? = null
    @Volatile var allowOpus = true
        private set
    private var waitingForIma = false

    @Synchronized fun fallbackToIma() {
        if (!allowOpus) return
        allowOpus = false
        waitingForIma = true
        attemptsLeft = 3
        retryAt = 0L
    }

    @Synchronized fun setMuted(value: Boolean) {
        if (muted == value) return
        muted = value
        // Unmute can precede the ACK of a muted HELLO. Bound retries for lost UDP packets.
        attemptsLeft = if (value) 0 else 3
        retryAt = 0L
    }

    @Synchronized fun needsHello(now: Long, reliable: Boolean = false): Boolean {
        if (muted || (!waitingForIma && audio != false) || attemptsLeft == 0 || now < retryAt) return false
        attemptsLeft = if (waitingForIma && reliable) 0 else attemptsLeft - 1
        retryAt = now + if (waitingForIma) 500 else 2500
        return true
    }

    @Synchronized fun negotiated(enabled: Boolean, opus: Boolean = false) {
        audio = enabled
        // A delayed ACK for the previously requested Opus stream cannot cancel fallback.
        if (enabled && !opus) waitingForIma = false
        if (enabled && !waitingForIma) attemptsLeft = 0
        lastAudioSeq = null
    }

    @Synchronized fun acceptSequence(seq: Int, ima: Boolean = false): Boolean {
        if (lastAudioSeq?.let { seq - it <= 0 } == true) return false
        if (ima && waitingForIma) {
            waitingForIma = false
            attemptsLeft = 0
        }
        lastAudioSeq = seq
        return true
    }
}
