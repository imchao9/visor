package com.visor.app.v2.engine

import android.app.Application
import com.visor.app.EdgePortal
import com.visor.app.PortalInbox
import com.visor.app.ShelfItem
import com.visor.app.preparePortalImage
import com.visor.app.recentShelf
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import android.view.Surface
import androidx.core.content.FileProvider
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.visor.app.data.ClipboardItemDto
import com.google.gson.Gson
import com.visor.app.data.ScreenshotAutoObserver
import com.visor.app.data.firstWebUrl
import com.visor.app.data.request
import com.visor.app.data.ClipboardSyncHelper
import com.visor.app.data.DiagLogger
import com.visor.app.data.HttpStatusException
import com.visor.app.data.VisorApi
import com.visor.app.data.LocalClipboardContent
import com.visor.app.data.NodeDto
import com.visor.app.data.PrefsStore
import com.visor.app.data.TransferItemDto
import com.visor.app.data.TransferRepository
import java.io.File
import java.net.URI
import java.security.MessageDigest
import java.util.concurrent.Executors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

class VisorV2ViewModel(private val application: Application) : AndroidViewModel(application) {
    private val prefs = PrefsStore(application)
    private fun client() = VisorApi(prefs.serverUrl, prefs.apiKey, prefs.socks5Proxy)
    private var api = client()
    private val uiPrefs = application.getSharedPreferences("visor_v2_ui", Context.MODE_PRIVATE)
    private val initialTarget = ResumeReconnectPolicy.rememberedTarget(
        uiPrefs.getBoolean("auto_resume_desktop", false), uiPrefs.getString("last_active_node_id", null)
    )
    private val mutable = MutableStateFlow(VisorV2UiState(
        activeNodeId = initialTarget,
        selectedNodeId = initialTarget,
        skyEngine = uiPrefs.getString("sky_engine", "mini") ?: "mini",
        transferClipboard = TransferClipboardState(screenshots = uiPrefs.getBoolean("screenshots", true), autoClipboardSync = uiPrefs.getBoolean("auto_clipboard_sync", true)),
        serverUrl = prefs.serverUrl,
        apiKeyConfigured = prefs.apiKey.isNotBlank(),
        fillScreen = uiPrefs.getBoolean("fill_screen", false),
        autoKeyboard = uiPrefs.getBoolean("auto_keyboard", true),
        showHudOverlay = uiPrefs.getBoolean("show_hud_overlay", false),
        portraitSplitMode = uiPrefs.getBoolean("portrait_split_mode", true),
        targetFps = uiPrefs.getInt("target_fps", 60).coerceIn(60, 120),
        physicalDisplayIndex = uiPrefs.getInt("physical_display_index", 1).coerceAtLeast(1)
    ))
    val state: StateFlow<VisorV2UiState> = mutable.asStateFlow()
    private val streams = Executors.newSingleThreadExecutor()
    private var engine: VisorStreamEngine? = null
    private var generation = 0L
    private var current: NodeDto? = null
    private var lastConnectedNode: NodeDto? = null
    private var userDisconnected = initialTarget == null
    private var appInForeground = true
    private var backgroundDropped = false
    private var autoRecoveryBudget = 2
    private var surface: Surface? = null
    private val lan = LanPairClient()
    private val cache = application.getSharedPreferences("visor_v2_lan_cache", Context.MODE_PRIVATE)
    private var pairing: Job? = null
    private var pairingId: String? = null
    private var discovered = emptyMap<String, NodeDto>()
    private var refresh: Job? = null
    private var otaJob: Job? = null
    private var speechJob: Job? = null
    private val speechRecorder = SkydiveSpeechRecorder(application) { amp ->
        mutable.update {
            if (it.skydive.isListening) it.copy(skydive = it.skydive.copy(amplitude = amp)) else it
        }
    }
    @Volatile var monitoring = false
    fun toggleCurtain() { engine?.setCurtain(!state.value.curtain) }

    val gestures = GestureInputController(mutable) { action ->
        if (!monitoring && state.value.phase == ConnectionPhase.LIVE) engine?.input(action)
    }

    private var repository = TransferRepository(application, api.rawOkHttpClient())
    private var panelJob: Job? = null
    private var transferRefresh: Job? = null
    private var clipboardRefresh: Job? = null
    private val pushLock = Mutex()
    private var awaitingClipboardNode = false

    init {
        uploadPendingCrashIfAny()
        backgroundDropped = initialTarget != null && EdgePortal.activity.get() == null
        refreshNodesAndAutoConnect(autoConnect = initialTarget != null && !backgroundDropped)
        checkForUpdate()
    }

    private fun appVersionLabel(): String = runCatching {
        val info = application.packageManager.getPackageInfo(application.packageName, 0)
        @Suppress("DEPRECATION")
        "${info.versionName ?: "1.0.0"} (${info.versionCode})"
    }.getOrDefault("2.0")

    private fun uploadPendingCrashIfAny() {
        val pending = DiagLogger.readPendingCrash(application) ?: return
        viewModelScope.launch {
            val firstLine = pending.stacktrace.lineSequence().firstOrNull()?.take(160).orEmpty()
            val payload = mapOf(
                "trigger" to "crash",
                "summary" to "Visor Android 未捕获崩溃 (${pending.thread}): $firstLine",
                "app_version" to pending.app_version,
                "device" to pending.device,
                "active_tab" to "v2_live",
                "client_state" to mapOf(
                    "thread" to pending.thread,
                    "stacktrace" to pending.stacktrace,
                    "crashed_at" to pending.crashed_at
                ),
                "client_logs" to pending.events
            )
            api.submitDiagnosticReport(payload).onSuccess {
                DiagLogger.clearPendingCrash(application)
                DiagLogger.log("diag", "uploaded pending crash report")
            }
        }
    }

    fun uploadDiagnosticSnapshot(note: String = "用户手动上报诊断") {
        viewModelScope.launch {
            val s = state.value
            DiagLogger.log("diag", "manual snapshot requested", mapOf("phase" to s.phase.name, "node" to s.activeNodeName))
            val payload = mapOf(
                "trigger" to "manual",
                "summary" to note,
                "app_version" to appVersionLabel(),
                "device" to DiagLogger.deviceSummary(),
                "active_tab" to "v2_${s.phase.name.lowercase()}",
                "node_id" to (s.activeNodeId ?: ""),
                "client_state" to mapOf(
                    "phase" to s.phase.name,
                    "mode" to s.mode.name,
                    "touch_mode" to s.touchMode.name,
                    "display_preset" to s.displayPreset.name,
                    "resolution" to "${s.desktopWidth}x${s.desktopHeight}",
                    "telemetry" to s.telemetry.formattedLine(),
                    "codec" to s.telemetry.codecLabel,
                    "mic_ready" to s.telemetry.micBridgeReady,
                    "audio_active" to s.telemetry.audioActive,
                    "fec_recovered" to s.telemetry.fecRecoveredCount,
                    "error" to (s.errorMessage ?: "")
                ),
                "client_logs" to DiagLogger.snapshot()
            )
            api.submitDiagnosticReport(payload).onSuccess { resp ->
                val id = resp["id"]?.toString().orEmpty()
                mutable.update { it.copy(toast = "诊断日志已上报 ${if (id.isNotBlank()) "($id)" else ""}".trim()) }
            }.onFailure { err ->
                mutable.update { it.copy(toast = "上报诊断失败：${err.message ?: "网络异常"}") }
            }
        }
    }

    private fun usable(node: NodeDto): Boolean {
        if (node.status == "offline") return false
        val hasLan = node.lanToken.isNotBlank() && node.lanAddrs.isNotEmpty()
        val hasCloudRelay = prefs.serverUrl.isNotBlank() && prefs.apiKey.isNotBlank() && node.id.isNotBlank()
        return hasLan || hasCloudRelay
    }

    private fun cacheWake(node: NodeDto) {
        if (node.wakeTargets.any(Wake::valid)) cache.edit().putString("wake.${node.id}", Wake.encode(node)).apply()
    }

    private fun withWake(nodes: List<NodeDto>): List<NodeDto> {
        val saved = cache.all.mapNotNull { (key, value) ->
            if (key.startsWith("wake.") && value is String) Wake.decode(value) else null
        }.associateBy { it.id }
        return (nodes.map { node ->
            val previous = saved[node.id]
            if (previous == null) node else node.copy(wakeTargets = previous.wakeTargets,
                lanAddrs = node.lanAddrs.ifEmpty { previous.lanAddrs })
        } + saved.values).distinctBy { it.id }
    }

    fun wake(node: NodeDto) {
        refresh?.cancel()
        refresh = viewModelScope.launch {
            mutable.update { it.copy(wakingId = node.id) }
            try {
                awaitWake(node)
            } finally {
                mutable.update { it.copy(wakingId = null) }
            }
        }
    }

    private suspend fun awaitWake(node: NodeDto) {
        val sent = withContext(Dispatchers.IO) { runCatching { Wake.send(node) }.getOrDefault(false) }
        mutable.update { it.copy(toast = if (sent) "已发送唤醒信号，正在等待 Mac 上线…" else "发送失败，请检查局域网连接") }
        if (!sent) return
        val online = kotlinx.coroutines.withTimeoutOrNull(25000L) {
            var result: NodeDto? = null
            while (result == null) {
                val near = runCatching { lan.discover(800) }.getOrDefault(emptyList())
                ensureActive()
                discovered = near.associateBy { it.id }
                val cloud = if (prefs.serverUrl.isBlank() || prefs.apiKey.isBlank() || near.any { it.id == node.id } && cachedNode()?.id == node.id) emptyList()
                    else kotlinx.coroutines.withTimeoutOrNull(2000L) {
                        runCatching { api.listNodes().getOrThrow() }.getOrDefault(emptyList())
                    }.orEmpty()
                ensureActive()
                result = LanPairClient.merge(near, cloud, cachedNode()).firstOrNull {
                    it.id == node.id && it.status in listOf("idle", "busy", "online")
                }
                if (result == null) delay(800)
            }
            result
        }
        kotlinx.coroutines.currentCoroutineContext().ensureActive()
        if (online == null) mutable.update { it.copy(toast = "Mac 尚未响应，请检查网络访问唤醒设置") }
        else {
            publishNodes(withWake(listOf(online) + state.value.nodes), false)
            connectToNode(online)
        }
    }

    private fun cachedNode(): NodeDto? {
        val id = cache.getString("node_id", null) ?: return null
        val token = cache.getString("lan_token", null)?.takeIf { it.isNotBlank() } ?: return null
        return NodeDto(id = id, name = cache.getString("name", "").orEmpty(), lanToken = token,
            lanAddrs = cache.getString("lan_addrs", "").orEmpty().split(',').filter { it.isNotBlank() })
    }

    fun refreshNodesAndAutoConnect(autoConnect: Boolean = true) {
        if (autoConnect) userDisconnected = false
        refresh?.cancel()
        pairing?.cancel()
        if (engine == null) mutable.update { it.copy(phase = ConnectionPhase.SEARCHING, errorMessage = null) }
        refresh = viewModelScope.launch {
            val configured = prefs.serverUrl.isNotBlank() && prefs.apiKey.isNotBlank()
            val cloud = async {
                if (configured) runCatching { api.listNodes().getOrThrow() }
                else Result.success(emptyList())
            }
            val nearby = runCatching { lan.discover() }
            ensureActive()
            val local = nearby.getOrDefault(emptyList())
            discovered = local.associateBy { it.id }
            val saved = cachedNode()
            // Keep LAN usable even if the remote server is timing out.
            if (local.isNotEmpty() && !cloud.isCompleted) {
                publishNodes(LanPairClient.merge(local, emptyList(), saved), autoConnect, partial = true)
            }
            val result = cloud.await()
            ensureActive()
            if (state.value.phase == ConnectionPhase.ERROR && result.isFailure) return@launch
            val remote = result.getOrDefault(emptyList())
            remote.forEach(::cacheWake)
            val ports = remote.associate { it.id to it.transferPort }
            val nodes = withWake(LanPairClient.merge(local, remote, cachedNode())).map {
                it.copy(transferPort = ports[it.id] ?: it.transferPort)
            }
            if (nodes.isNotEmpty()) {
                publishNodes(nodes, autoConnect)
                return@launch
            }
            mutable.update { it.copy(nodes = emptyList(), selectedNodeId = null) }
            if (prefs.serverUrl.isBlank() && nearby.isSuccess) {
                if (engine == null) mutable.update { it.copy(phase = ConnectionPhase.DISCONNECTED, errorMessage = null) }
                return@launch
            }
            val error = result.exceptionOrNull()
            val message = when {
                prefs.serverUrl.isBlank() -> "请检查 Wi-Fi 和本地网络权限，或扫码直连"
                !configured || (error as? HttpStatusException)?.code == 401 ->
                    "访问口令未配置或无效：同 Wi-Fi 下请打开 Mac 端自动发现，或点右上角 + 填入 API Key"
                error is HttpStatusException -> "云端查询失败（HTTP ${error.code}），同 Wi-Fi 未发现 Mac"
                error != null -> "无法连接云端，未发现本地 Mac，请检查服务器地址和 Wi-Fi"
                nearby.isFailure -> "局域网发现失败，请检查 Wi-Fi 和本地网络权限"
                else -> "暂无在线节点，请在同 Wi-Fi 下打开 Mac 端自动发现"
            }
            if (engine == null) fail(message) else mutable.update { it.copy(toast = message) }
        }
    }

    private fun publishNodes(nodes: List<NodeDto>, autoConnect: Boolean, partial: Boolean = false) {
        // LAN may finish before cloud discovery. Never substitute a different Mac.
        val requiredId = state.value.activeNodeId
        val target = ResumeReconnectPolicy.selectTarget(nodes, requiredId, { it.id }, ::usable)
        if (requiredId != null && target == null) {
            mutable.update { it.copy(nodes = nodes) }
            if (!partial && autoConnect && engine == null) fail("原电脑不可用，请重新选择电脑")
            return
        }
        val selected = if (requiredId != null) checkNotNull(target) else
            nodes.find { it.id == state.value.selectedNodeId && usable(it) } ?: target ?: nodes.first()
        mutable.update { it.copy(nodes = nodes, selectedNodeId = selected.id, errorMessage = null,
            phase = if (engine == null) ConnectionPhase.DISCONNECTED else it.phase) }
        if (autoConnect && engine == null && target != null) startStream(selected)
        onTargetAvailable()
    }

    private fun pair(node: NodeDto) {
        stopStream()
        val hint = "请在 Mac 弹窗点击「允许」..."
        mutable.update { it.copy(phase = ConnectionPhase.CONNECTING, selectedNodeId = node.id,
            activeNodeId = null, activeNodeName = node.name, errorMessage = null, toast = hint,
            telemetry = TelemetryState(), skydive = SkydiveVoiceState()) }
        pairingId = node.id
        pairing = viewModelScope.launch {
            val result = runCatching { lan.requestPair(node.lanAddrs.first().substringBefore(':')) }
            ensureActive()
            mutable.update { if (it.toast == hint) it.copy(toast = null) else it }
            val credentials = result.getOrElse {
                fail(when (it) {
                    is LanPairClient.Denied -> "Mac 已拒绝配对，请重试"
                    is java.net.SocketTimeoutException -> "等待 Mac 允许配对超时，请重试"
                    else -> "无法连接 Mac 配对服务，请检查同一 Wi-Fi 和 Mac 端自动发现"
                })
                return@launch
            }
            val paired = credentials.node
            if (paired.id != node.id) {
                fail("配对设备与所选 Mac 不一致，请重新发现")
                return@launch
            }
            cacheWake(paired)
            cache.edit().putString("node_id", paired.id).putString("name", paired.name)
                .putString("lan_addrs", paired.lanAddrs.joinToString(","))
                .putString("lan_token", paired.lanToken).apply()
            val url = credentials.serverUrl.trimEnd('/')
            val uri = runCatching { URI(url) }.getOrNull()
            if (credentials.apiKey.isNotBlank() && uri?.host != null &&
                uri.scheme in listOf("https", "http") && uri.userInfo == null &&
                uri.query == null && uri.fragment == null &&
                (prefs.apiKey.isBlank() || prefs.serverUrl == url)) {
                otaJob?.cancel()
                prefs.serverUrl = url
                prefs.apiKey = credentials.apiKey
                replaceApi()
                mutable.update { it.copy(serverUrl = url, apiKeyConfigured = true, ota = OtaUpdateState()) }
            }
            mutable.update { it.copy(nodes = it.nodes.map { n -> if (n.id == paired.id) paired else n }) }
            startStream(paired)
            onTargetAvailable()
        }
    }

    fun selectNode(nodeId: String) {
        if (state.value.nodes.none { it.id == nodeId }) return
        mutable.update { it.copy(selectedNodeId = nodeId) }
        onTargetAvailable()
    }

    private fun stopStream() {
        listeningLimit?.cancel()
        speechJob?.cancel()
        speechRecorder.cancel()
        gestures.onDoubleTapHoldEnd()
        generation++
        engine?.close()
        mutable.update { it.copy(curtain = false) }
        engine = null
        current = null
    }

    private fun fail(message: String) {
        stopStream()
        mutable.update { it.copy(phase = ConnectionPhase.ERROR, activeNodeId = null,
            errorMessage = message, skydive = SkydiveVoiceState(), telemetry = TelemetryState()) }
    }

    fun connectToNode(node: NodeDto) {
        userDisconnected = false
        backgroundDropped = false
        autoRecoveryBudget = 2
        if (pairing?.isActive == true && pairingId == node.id) return
        refresh?.cancel()
        pairing?.cancel()
        if (node.lanToken.isBlank() && node.id in discovered && node.lanAddrs.isNotEmpty()) return pair(node)
        startStream(node)
    }

    fun onAppBackgrounded() {
        appInForeground = false
    }

    fun parkForBackground() {
        appInForeground = false
        monitoring = false
        if (!ResumeReconnectPolicy.shouldPark(userDisconnected, state.value.activeNodeId)) return
        refresh?.cancel()
        stopStream()
        backgroundDropped = true
        mutable.update { it.copy(phase = ConnectionPhase.DISCONNECTED, errorMessage = null,
            skydive = SkydiveVoiceState(), telemetry = TelemetryState()) }
    }

    fun onAppForegrounded() {
        appInForeground = true
        listen()
        catchUp()
        updateScreenshots(state.value.transferClipboard.screenshots)
        autoRecoveryBudget = 2
        val phase = state.value.phase
        val activeEngine = engine
        val requiredId = state.value.activeNodeId ?: return
        val target = lastConnectedNode?.takeIf { it.id == requiredId && usable(it) }
            ?: state.value.nodes.firstOrNull { it.id == requiredId && usable(it) }
        when (
            ResumeReconnectPolicy.decideOnForeground(
                userDisconnected = userDisconnected,
                phase = phase,
                hasActiveEngine = activeEngine != null,
                backgroundDropped = backgroundDropped,
                hasUsableTarget = target != null
            )
        ) {
            ResumeAction.NONE -> return
            ResumeAction.PROBE_LIVE_STREAM -> activeEngine?.onForegroundResumed()
            ResumeAction.RECONNECT_NODE -> {
                backgroundDropped = false
                if (target != null) {
                    DiagLogger.log("v2.resume", "auto-reconnecting on foreground", mapOf("node" to target.id, "prevPhase" to phase.name))
                    startStream(target)
                }
            }
            ResumeAction.REFRESH_AND_CONNECT -> {
                backgroundDropped = false
                DiagLogger.log("v2.resume", "refreshing nodes on foreground", mapOf("prevPhase" to phase.name))
                refreshNodesAndAutoConnect(autoConnect = true)
            }
        }
    }

    private fun startStream(node: NodeDto) {
        if (!usable(node)) return fail("节点离线或缺少直连信息")
        stopStream()
        current = node
        uiPrefs.edit().putString("drop_node", node.id).apply()
        lastConnectedNode = node
        val id = generation
        fun publish(change: () -> Unit) {
            viewModelScope.launch { if (id == generation) change() }
        }
        mutable.update { it.copy(phase = ConnectionPhase.CONNECTING, selectedNodeId = node.id,
            activeNodeId = node.id, activeNodeName = node.name.ifBlank { node.hostname },
            errorMessage = null, telemetry = TelemetryState(), skydive = SkydiveVoiceState(),
            zoomScale = 1f, zoomPanX = 0f, zoomPanY = 0f, cursorNormX = 0.5f, cursorNormY = 0.5f) }
        val s = state.value
        val settings = StreamSettings(
            mode = s.mode,
            preset = s.displayPreset,
            landscape = s.isLandscape,
            gameFps = s.targetFps,
            portraitSplit = s.portraitSplitMode,
            displayIndex = s.physicalDisplayIndex,
            targetFps = s.targetFps
        )
        val stream = VisorStreamEngine(
            context = application,
            node = node,
            settings = settings,
            relayServerUrl = prefs.serverUrl,
            relayApiKey = prefs.apiKey,
            onReady = { ack, stats -> publish {
                cacheWake(node)
                uiPrefs.edit().putString("last_active_node_id", node.id)
                    .putBoolean("auto_resume_desktop", true).apply()
                backgroundDropped = false
                autoRecoveryBudget = 2
                mutable.update { it.copy(phase = ConnectionPhase.LIVE, telemetry = stats,
                    desktopWidth = ack.width, desktopHeight = ack.height) }
            } },
            onStats = { stats -> publish { mutable.update { it.copy(telemetry = stats) } } },
            onSky = { result -> publish {
                when (result) {
                    "ENGINE mini", "ENGINE openai" -> rememberSky(result.substringAfter(' '))
                    "TEXT" -> notifyUser("已向 Skydive 提交指令")
                    "START MIC=0" -> notifyUser("虚拟麦不可用，请再次点按使用手机转写")
                    "ERROR" -> notifyUser("Skydive 未就绪，请检查引擎和辅助功能权限")
                    "TIMEOUT" -> notifyUser("未收到 Mac 回执，请先核对执行状态")
                }
            } },
            onVoice = { voice -> publish { mutable.update { it.copy(skydive = voice) } } },
            onKeyboardError = { message -> publish { notifyUser(message) } },
            onTextFocus = { focused ->
                publish {
                    mutable.update {
                        it.copy(
                            macTextFocused = focused,
                            macTextFocusedSeq = it.macTextFocusedSeq + 1L
                        )
                    }
                }
            },
            onCurtain = { enabled -> publish { mutable.update { it.copy(curtain = enabled) } } },
            onFrontApp = { bundleId, appName ->
                publish {
                    mutable.update {
                        if (it.frontAppBundleId == bundleId && it.frontAppName == appName) it
                        else it.copy(frontAppBundleId = bundleId, frontAppName = appName)
                    }
                }
            },
            onError = { message -> publish {
                val prevPhase = state.value.phase
                val nearby = discovered[node.id]
                val latest = state.value.nodes.firstOrNull { it.id == node.id }
                if (appInForeground && nearby != null && prevPhase == ConnectionPhase.CONNECTING &&
                    latest != null && usable(latest) && latest.lanToken != node.lanToken) {
                    // A restarted Mac rotates its token. A slower cloud response may already have it.
                    startStream(latest)
                    return@publish
                }
                when (
                    ResumeReconnectPolicy.decideOnStreamDrop(
                        appInForeground = appInForeground,
                        userDisconnected = userDisconnected,
                        prevPhase = prevPhase,
                        remainingBudget = autoRecoveryBudget
                    )
                ) {
                    StreamDropAction.PARK_FOR_RESUME -> parkForBackground()
                    StreamDropAction.RECONNECT_SAME_NODE -> {
                        autoRecoveryBudget -= 1
                        DiagLogger.log("v2.resume", "seamless reconnect after live drop", mapOf("node" to node.id, "msg" to message, "budget" to autoRecoveryBudget))
                        startStream(node)
                    }
                    StreamDropAction.REFRESH_AND_CONNECT -> {
                        autoRecoveryBudget -= 1
                        DiagLogger.log("v2.resume", "auto-refreshing after connect failure", mapOf("node" to node.id, "msg" to message, "budget" to autoRecoveryBudget))
                        stopStream()
                        refreshNodesAndAutoConnect(autoConnect = true)
                    }
                    StreamDropAction.SHOW_ERROR -> {
                        if (nearby != null && prevPhase == ConnectionPhase.CONNECTING) {
                            mutable.update { it.copy(nodes = it.nodes.map { n -> if (n.id == node.id) nearby else n }) }
                            fail("$message，轻点本地 Mac 可重新配对")
                        } else {
                            fail(message)
                        }
                    }
                }
            } })
        engine = stream
        stream.attachSurface(surface)
        stream.setMuted(s.audioMuted)
        streams.execute(stream)
    }

    fun disconnect() {
        uiPrefs.edit().putBoolean("auto_resume_desktop", false).remove("last_active_node_id").apply()
        userDisconnected = true
        backgroundDropped = false
        lastConnectedNode = null
        pairing?.cancel()
        refresh?.cancel()
        stopStream()
        mutable.update { it.copy(phase = ConnectionPhase.DISCONNECTED, activeNodeId = null,
            errorMessage = null, skydive = SkydiveVoiceState(), telemetry = TelemetryState()) }
    }

    fun attachSurface(surface: Surface?) {
        if (surface == null) {
            gestures.onDoubleTapHoldEnd()
            stopSkydiveVoice()
        }
        this.surface = surface
        engine?.attachSurface(surface)
    }

    fun onOrientationChanged(isLandscape: Boolean) {
        if (state.value.isLandscape == isLandscape) return
        mutable.update { it.copy(isLandscape = isLandscape) }
        if (state.value.displayPreset == DisplayPreset.AUTO_FIT) current?.let(::connectToNode)
    }

    fun setMode(mode: StreamMode) {
        if (state.value.mode == mode) return
        val label = when (mode) {
            StreamMode.OFFICE -> "办公模式 · 22M"
            StreamMode.CINEMA -> "观影模式 · 32M"
            StreamMode.GAME -> "游戏模式 · 28M"
        }
        mutable.update { it.copy(mode = mode, toast = "已切换为$label") }
        val activeEngine = engine
        if (activeEngine != null && state.value.phase == ConnectionPhase.LIVE) {
            // Instant hot bitrate switch on the live UDP stream — zero reconnect, zero black flash, zero dropped clicks!
            activeEngine.updateMode(mode)
        } else {
            current?.let(::connectToNode)
        }
    }

    fun cycleDisplayPreset() {
        val presets = DisplayPreset.entries
        setDisplayPreset(presets[(state.value.displayPreset.ordinal + 1) % presets.size])
    }

    fun setDisplayPreset(preset: DisplayPreset) {
        if (state.value.displayPreset == preset) return
        val toastMsg = when (preset) {
            DisplayPreset.AUTO_FIT -> "已开启真 4K 独立扩展屏 · 可从 Mac 拖窗口到手机"
            DisplayPreset.NATIVE_4K -> "已开启 4K 超清锐化模式"
            DisplayPreset.MAC_SCREEN -> "已切回 Mac 物理屏"
        }
        mutable.update {
            it.copy(
                displayPreset = preset,
                zoomScale = 1f,
                zoomPanX = 0f,
                zoomPanY = 0f,
                toast = toastMsg
            )
        }
        current?.let(::connectToNode)
    }

    fun selectPhysicalDisplay(displayIndex: Int, label: String = "") {
        val idx = displayIndex.coerceAtLeast(1)
        if (state.value.displayPreset == DisplayPreset.MAC_SCREEN && state.value.physicalDisplayIndex == idx) return
        uiPrefs.edit().putInt("physical_display_index", idx).apply()
        val msg = if (label.isNotBlank()) "已切换至 $label" else "已切换至 Mac 屏幕 #$idx"
        mutable.update {
            it.copy(
                displayPreset = DisplayPreset.MAC_SCREEN,
                physicalDisplayIndex = idx,
                zoomScale = 1f,
                zoomPanX = 0f,
                zoomPanY = 0f,
                toast = msg
            )
        }
        current?.let(::connectToNode)
    }

    fun setTargetFps(fps: Int) {
        val clamped = when {
            fps >= 110 -> 120
            fps >= 80 -> 90
            else -> 60
        }
        if (state.value.targetFps == clamped) return
        uiPrefs.edit().putInt("target_fps", clamped).apply()
        val tag = when (clamped) {
            120 -> "120Hz 极致丝滑"
            90 -> "90Hz 高刷流畅"
            else -> "60Hz 均衡稳帧"
        }
        mutable.update { it.copy(targetFps = clamped, toast = "刷新率已切换为 $tag") }
        current?.let(::connectToNode)
    }

    fun toggleAudioMute() {
        mutable.update { it.copy(audioMuted = !it.audioMuted) }
        engine?.setMuted(state.value.audioMuted)
    }

    fun toggleTouchMode() {
        val next = if (state.value.touchMode == TouchMode.DIRECT) TouchMode.TRACKPAD else TouchMode.DIRECT
        mutable.update { it.copy(touchMode = next, toast = "已切换为：${next.label}") }
    }

    fun toggleFillScreen() {
        val next = !state.value.fillScreen
        uiPrefs.edit().putBoolean("fill_screen", next).apply()
        mutable.update {
            it.copy(
                fillScreen = next,
                zoomScale = 1f,
                zoomPanX = 0f,
                zoomPanY = 0f,
                toast = if (next) "已切换为铺满无黑边" else "已恢复完整比例"
            )
        }
    }

    fun toggleAutoKeyboard() {
        val next = !state.value.autoKeyboard
        uiPrefs.edit().putBoolean("auto_keyboard", next).apply()
        mutable.update {
            it.copy(
                autoKeyboard = next,
                toast = if (next) "点输入框自动弹键盘：开" else "点输入框自动弹键盘：关"
            )
        }
    }

    fun toggleHudOverlay() {
        val next = !state.value.showHudOverlay
        uiPrefs.edit().putBoolean("show_hud_overlay", next).apply()
        mutable.update {
            it.copy(
                showHudOverlay = next,
                toast = if (next) "网络实时浮窗：已开启" else "网络实时浮窗：已关闭"
            )
        }
    }

    fun togglePortraitSplitMode() {
        val next = !state.value.portraitSplitMode
        uiPrefs.edit().putBoolean("portrait_split_mode", next).apply()
        mutable.update {
            it.copy(
                portraitSplitMode = next,
                zoomScale = 1f,
                zoomPanX = 0f,
                zoomPanY = 0f,
                toast = if (next) "竖屏双屏操控台：已开启" else "竖屏纯画布模式：已开启"
            )
        }
        // Re-fit virtual extended display aspect ratio (1600x2000 vs 1440x3200) immediately when in portrait mode
        if (!state.value.isLandscape && state.value.displayPreset == DisplayPreset.AUTO_FIT) {
            current?.let(::connectToNode)
        }
    }

    private var listeningLimit: Job? = null

    fun cancelSky() {
        listeningLimit?.cancel()
        speechJob?.cancel()
        speechRecorder.cancel()
        engine?.stopListening()
        mutable.update { it.copy(skydive = SkydiveVoiceState(), toast = "已停止录音") }
    }

    fun startSkydiveVoice() {
        if (state.value.phase != ConnectionPhase.LIVE) return
        if (state.value.skydive.isListening) return stopSkydiveVoice()
        listeningLimit?.cancel()
        listeningLimit = viewModelScope.launch {
            delay(45_000)
            if (state.value.skydive.isListening) cancelSky()
        }
        speechJob?.cancel()
        if (state.value.telemetry.micBridgeReady && state.value.skyEngine == "openai") {
            engine?.startListening()
            return
        }
        if (speechRecorder.isRecording()) return
        val started = speechRecorder.start()
        if (!started) {
            mutable.update { it.copy(toast = "需要麦克风权限才能直接语音指挥 Skydive") }
            return
        }
        mutable.update {
            it.copy(
                skydive = SkydiveVoiceState(
                    isListening = true,
                    amplitude = 0.08f,
                    statusText = "正在听，说完轻点发送"
                )
            )
        }
    }

    private fun rememberSky(value: String) {
        if (state.value.skyEngine == value) return
        uiPrefs.edit().putString("sky_engine", value).apply()
        mutable.update { it.copy(skyEngine = value) }
    }

    fun selectSky(value: String) {
        runCatching { checkNotNull(engine).selectSky(value) }
            .onSuccess { rememberSky(value) }
            .onFailure { notifyUser("无法切换引擎，请检查连接") }
    }

    fun sendSkydiveText(text: String): Boolean = runCatching {
        check(state.value.phase == ConnectionPhase.LIVE)
        checkNotNull(engine).sendSkydiveText(text, state.value.skyEngine)
    }.onFailure { notifyUser("无法发送，请检查连接和长度（最多 8000 字节）") }.isSuccess

    fun stopSkydiveVoice() {
        listeningLimit?.cancel()
        DiagLogger.log("v2.skydive", "stopSkydiveVoice", mapOf("micBridge" to state.value.telemetry.micBridgeReady))
        if (state.value.telemetry.micBridgeReady) {
            runCatching { engine?.stopListening() }
        }
        mutable.update { it.copy(skydive = SkydiveVoiceState()) }
        if (!speechRecorder.isRecording()) return
        val wav = runCatching { speechRecorder.stopAndBuildWav() }.getOrNull()
        if (wav == null) {
            DiagLogger.log("v2.skydive", "wav empty or too short")
            mutable.update { it.copy(skydive = SkydiveVoiceState()) }
            return
        }
        DiagLogger.log("v2.skydive", "asr start", mapOf("wavBytes" to wav.size))
        mutable.update {
            it.copy(
                skydive = SkydiveVoiceState(isListening = false, amplitude = 0f),
                toast = "正在识别语音并交给 Skydive..."
            )
        }
        val destination = engine
        val selected = state.value.skyEngine
        speechJob = viewModelScope.launch {
            val res = kotlinx.coroutines.withTimeoutOrNull(20_000) {
                runCatching { api.transcribeWav(wav).getOrThrow() }
            }
            ensureActive()
            if (destination !== engine || selected != state.value.skyEngine) return@launch
            if (res == null || res.exceptionOrNull() is java.io.InterruptedIOException) {
                notifyUser("语音识别超时，请重试或长按发文字")
                return@launch
            }
            val text = res.getOrNull()?.text?.trim().orEmpty()
            DiagLogger.log("v2.skydive", "asr done", mapOf("ok" to res.isSuccess, "len" to text.length))
            if (text.isNotEmpty()) {
                sendSkydiveText(text)
            } else {
                mutable.update {
                    it.copy(toast = if (res.isFailure) "语音识别失败：${res.exceptionOrNull()?.message ?: "请检查网络"}" else "未听到清晰语音")
                }
            }
        }
    }
    fun triggerSkydiveToggle() {
        if (state.value.phase == ConnectionPhase.LIVE) engine?.toggle()
    }

    fun bindWithCodeOrQr(rawInput: String) {
        val parsed = BindQrParser.parse(rawInput)
        if (parsed == null) {
            mutable.update { it.copy(toast = "无法识别的二维码或匹配码，请重新扫码或输入 6 位数字") }
            return
        }
        if (parsed.directNode != null && parsed.lanAddr != null) {
            pairing?.cancel()
            pair(NodeDto(id = parsed.directNode, name = "Mac", lanAddrs = listOf(parsed.lanAddr)))
            return
        }
        val targetServer = (parsed.serverUrl ?: prefs.serverUrl).trim().trimEnd('/')
        if (targetServer.isBlank()) {
            mutable.update { it.copy(toast = "请扫描 Mac 直连二维码，或选择局域网设备") }
            return
        }
        val existingClientId = uiPrefs.getString("visor_client_id", null) ?: java.util.UUID.randomUUID().toString().also {
            uiPrefs.edit().putString("visor_client_id", it).apply()
        }
        val brand = android.os.Build.MANUFACTURER.orEmpty().trim()
        val model = android.os.Build.MODEL.orEmpty().trim()
        val deviceName = if (model.startsWith(brand, ignoreCase = true)) model else "$brand $model".trim()
            .ifBlank { "Android 手机" }
        val existingToken = prefs.apiKey.takeIf { targetServer == prefs.serverUrl && it.startsWith("visor_cli_") }.orEmpty()

        mutable.update {
            it.copy(
                phase = ConnectionPhase.CONNECTING,
                errorMessage = null,
                toast = "正在验证匹配码 ${parsed.code}..."
            )
        }
        viewModelScope.launch {
            val res = api.bindClientWithCode(
                serverUrl = targetServer,
                code = parsed.code,
                clientId = existingClientId,
                clientName = deviceName,
                existingToken = existingToken
            )
            val data = res.getOrNull()
            if (res.isFailure || data == null || data.clientToken.isBlank()) {
                val err = res.exceptionOrNull()?.message ?: "匹配码无效或已过期"
                mutable.update {
                    it.copy(
                        phase = ConnectionPhase.ERROR,
                        errorMessage = err,
                        toast = err
                    )
                }
                return@launch
            }
            prefs.serverUrl = targetServer
            prefs.apiKey = data.clientToken
            replaceApi()
            val boundNode = data.node
            mutable.update {
                it.copy(
                    serverUrl = targetServer,
                    apiKeyConfigured = true,
                    selectedNodeId = data.nodeId.ifBlank { it.selectedNodeId },
                    errorMessage = null,
                    toast = "已绑定 ${data.nodeName.ifBlank { "Mac" }}，正在连接..."
                )
            }
            refreshNodesAndAutoConnect(autoConnect = true)
            if (boundNode != null && boundNode.status.equals("online", ignoreCase = true)) {
                connectToNode(boundNode)
            }
            checkForUpdate()
        }
    }

    fun updateServerConfig(serverUrl: String, apiKey: String) {
        val url = serverUrl.trim().trimEnd('/')
        val uri = runCatching { URI(url) }.getOrNull()
        if (url.isNotEmpty() && (uri?.host == null || uri.scheme !in listOf("http", "https") || uri.userInfo != null ||
            uri.query != null || uri.fragment != null)) {
            mutable.update { it.copy(toast = "服务器地址无效") }
            return
        }
        val same = url == prefs.serverUrl
        discovered = emptyMap()
        disconnect()
        otaJob?.cancel()
        if (url.isEmpty()) prefs.apiKey = "" else if (!same || apiKey.isNotBlank()) prefs.apiKey = apiKey
        prefs.serverUrl = url
        replaceApi()
        mutable.update { it.copy(serverUrl = url, apiKeyConfigured = prefs.apiKey.isNotBlank(),
            nodes = emptyList(), selectedNodeId = null, ota = OtaUpdateState()) }
        refreshNodesAndAutoConnect()
        checkForUpdate()
    }

    fun checkForUpdate(manual: Boolean = false) {
        if (prefs.serverUrl.isBlank()) {
            if (manual) mutable.update { it.copy(toast = "直连模式下请从发布页下载更新") }
            return
        }
        if (otaJob?.isActive == true) return
        otaJob = viewModelScope.launch {
            mutable.update { it.copy(ota = it.ota.copy(checking = true)) }
            val result = runCatching {
                val release = api.getLatestAndroidRelease().getOrThrow()
                @Suppress("DEPRECATION")
                val installed = application.packageManager.getPackageInfo(application.packageName, 0).versionCode
                release.takeIf { it.versionCode > installed && it.downloadUrl.isNotBlank() }
            }
            ensureActive()
            mutable.update { it.copy(ota = if (result.isFailure) it.ota.copy(checking = false)
                else OtaUpdateState(available = result.getOrNull()), toast = when {
                    !manual -> it.toast
                    result.isFailure -> "检查更新失败"
                    result.getOrNull() == null -> "已是最新版本"
                    else -> it.toast
                }) }
        }
    }

    fun downloadAndInstallUpdate(context: Context) {
        val release = state.value.ota.available ?: return
        if (prefs.serverUrl.isBlank()) {
            return
        }
        if (otaJob?.isActive == true) return
        if (!context.packageManager.canRequestPackageInstalls()) {
            mutable.update { it.copy(toast = "请允许安装未知应用，再次点击更新") }
            runCatching {
                context.startActivity(Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                    Uri.parse("package:${context.packageName}")).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            return
        }
        otaJob = viewModelScope.launch {
            mutable.update { it.copy(ota = it.ota.copy(downloading = true, progress = 0)) }
            val result = runCatching {
                val base = URI(prefs.serverUrl)
                val target = base.resolve(release.downloadUrl)
                // VisorApi.downloadFile attaches authorization, including for absolute URLs.
                require(base.scheme == target.scheme && base.authority == target.authority)
                val file = File(application.cacheDir, "updates/visor-v${release.versionCode}.apk")
                val job = coroutineContext[Job]
                api.downloadFile(release.downloadUrl, file) { progress ->
                    if (job?.isActive == true) mutable.update {
                        it.copy(ota = it.ota.copy(progress = progress.coerceIn(0, 100)))
                    }
                }.getOrThrow()
                withContext(Dispatchers.IO) {
                    require(file.length() > 0 && (release.sizeBytes <= 0 || release.sizeBytes == file.length()))
                    if (release.sha256.isNotBlank()) {
                        val digest = MessageDigest.getInstance("SHA-256")
                        file.inputStream().use { input ->
                            val buffer = ByteArray(65536)
                            while (true) {
                                val n = input.read(buffer)
                                if (n < 0) break
                                digest.update(buffer, 0, n)
                            }
                        }
                        require(digest.digest().joinToString("") { "%02x".format(it) }.equals(release.sha256, true))
                    }
                }
                ensureActive()
                val uri = FileProvider.getUriForFile(application, "${application.packageName}.fileprovider", file)
                application.startActivity(Intent(Intent.ACTION_VIEW)
                    .setDataAndType(uri, "application/vnd.android.package-archive")
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK))
            }
            ensureActive()
            mutable.update { it.copy(ota = it.ota.copy(downloading = false,
                progress = if (result.isSuccess) 100 else 0),
                toast = if (result.isFailure) "更新下载、校验或安装失败" else it.toast) }
        }
    }

    private fun panel(change: (TransferClipboardState) -> TransferClipboardState) {
        mutable.update { it.copy(transferClipboard = change(it.transferClipboard)) }
    }

    private fun notifyUser(message: String) {
        mutable.update { it.copy(toast = message) }
    }

    private fun targetId() = state.value.run { activeNodeId ?: selectedNodeId }.orEmpty()

    private fun targetNode(): NodeDto? {
        val id = targetId()
        return (state.value.nodes.firstOrNull { it.id == id && usable(it) }
            ?: current?.takeIf { it.id == id && usable(it) })?.takeIf { it.id.isNotBlank() }
    }

    private var events: VisorApi? = null
    private var incoming: Job? = null
    private var revision = 0L
    private var lastFile = ""
    private var banner: Job? = null
    private var pasteHint: Job? = null
    private val screenshots = ScreenshotAutoObserver(application, viewModelScope) { image ->
        if (targetNode() != null) pushContent(false, auto = true, screenshot = true) { image }
    }

    fun updateScreenshots(enabled: Boolean) {
        uiPrefs.edit().putBoolean("screenshots", enabled).apply()
        panel { it.copy(screenshots = enabled) }
        screenshots.enable(enabled && api.currentApiKey().isNotBlank())
    }

    fun openTransfers() = panel { it.copy(openTransfers = true) }
    fun dismissHandoff() = panel { it.copy(web = null, file = false, openTransfers = false) }
    fun dismissPaste() = panel { it.copy(paste = false) }

    internal fun keepPortalConnected() {
        if (EdgePortal.activity.get() == null) appInForeground = false
        listen()
        updateScreenshots(state.value.transferClipboard.screenshots)
    }

    private var portalInbox = PortalInbox()
    internal val portalIncoming = MutableSharedFlow<ShelfItem>(replay = 0, extraBufferCapacity = 16)
    internal val portalRevision = MutableStateFlow(0L)
    internal val portalConnected = MutableStateFlow(false)
    internal val portalNode = MutableStateFlow<Pair<String, Boolean>?>(null)

    private fun portalEvent(item: ShelfItem?, live: Boolean) {
        if (item != null && portalInbox.accept(item, live) != null && portalConnected.value) {
            portalIncoming.tryEmit(item)
        }
    }

    internal suspend fun shelfItems(): List<ShelfItem> = coroutineScope {
        val session = api
        val node = targetId()
        val history = async { session.getClipboardHistory(50) }
        val transfers = session.listTransfers(node)
        val clips = history.await()
        check(session === api && node == targetId())
        check(clips.isSuccess || transfers.isSuccess)
        val items = withContext(Dispatchers.Default) {
            recentShelf(clips.getOrNull()?.items.orEmpty().mapNotNull { ShelfItem.from(it, node) } +
                transfers.getOrNull()?.items.orEmpty().mapNotNull { ShelfItem.from(it, node) })
        }
        check(session === api && node == targetId())
        items.forEach { portalInbox.accept(it, realtime = false) }
        items
    }

    private suspend fun prepareClip(item: ClipboardItemDto): File {
        val session = api
        return withContext(Dispatchers.IO) {
            val file = preparePortalImage(File(application.cacheDir, "clipboard"), item) {
                val image = historyContent(session, item) as LocalClipboardContent.Image
                check(session === api)
                image.bytes
            }
            check(session === api)
            file
        }
    }

    internal suspend fun shelfFile(item: ShelfItem): File {
        val file = item.file ?: return prepareClip(requireNotNull(item.clip))
        val session = api
        val repo = repository
        val node = state.value.nodes.find { it.id == file.nodeId }
        val result = repo.downloadTransferToCache(file, node, session.currentBaseUrl(), session.currentApiKey())
        check(session === api)
        return repo.shareableFile(result.getOrThrow().file)
    }

    internal suspend fun saveShelf(item: ShelfItem, file: File) =
        repository.saveFileToMediaStore(file, item.file?.filename ?: file.name,
            item.file?.mimeType ?: item.clip?.mimeType.orEmpty()).getOrThrow()

    private fun announce(url: String?) {
        if (!appInForeground) return showHandoffNotice(application, url)
        banner?.cancel()
        panel { it.copy(web = url, file = url == null) }
        banner = viewModelScope.launch {
            delay(4000)
            panel { it.copy(web = null, file = false) }
        }
    }

    private fun listen() {
        val session = api
        if (session === events || session.currentApiKey().isBlank() ||
            runCatching { URI(session.currentBaseUrl()).host }.getOrNull().isNullOrBlank()) return
        events = session
        session.connectWebSocket({ connected ->
            viewModelScope.launch {
                if (session !== api) return@launch
                portalConnected.value = connected
                portalNode.value = null
                if (connected) {
                    portalRevision.value++
                    catchUp()
                    if (panelJob != null) { refreshTransfers(); refreshClipboardHistory() }
                }
            }
        }) { event ->
            viewModelScope.launch {
                if (session !== api) return@launch
                when (event.type) {
                    "event.node_updated" -> if (event.nodeId == targetId()) {
                        val status = runCatching { event.payload?.asJsonObject?.get("status")?.asString }.getOrNull()
                        if (!status.isNullOrBlank()) portalNode.value = event.nodeId to (status != "offline")
                    }
                    "event.clipboard_updated", "event.clipboard_cleared" -> {
                        portalRevision.value++
                        revision++
                        incoming?.cancel()
                        if (panelJob != null) refreshClipboardHistory()
                        if (event.type == "event.clipboard_updated") {
                            val item = runCatching { Gson().fromJson(event.payload, ClipboardItemDto::class.java) }.getOrNull()
                            if (item == null || item.id.isBlank()) catchUp() else receive(item, true)
                        }
                    }
                    "event.transfer_created", "event.transfer_deleted" -> {
                        portalRevision.value++
                        if (panelJob != null) refreshTransfers()
                        val file = runCatching { Gson().fromJson(event.payload, TransferItemDto::class.java) }.getOrNull()
                        if (event.type == "event.transfer_created" && file != null) {
                            if (file.direction == "phone_to_mac") portalInbox.phoneWrite(file.sha256, file.createdAt)
                            portalEvent(ShelfItem.from(file, targetId()), true)
                        }
                        if (event.type == "event.transfer_created" && file?.direction == "mac_to_phone" &&
                            file.id != lastFile && (targetId().isBlank() || file.nodeId == targetId())) {
                            lastFile = file.id
                            if (file.mimeType.startsWith("image/") && uiPrefs.getBoolean("mac_gallery", false))
                                downloadAndSaveTransfer(file)
                            announce(null)
                        }
                    }
                }
            }
        }
    }

    private fun catchUp() {
        val session = api
        val version = revision
        if (session.currentApiKey().isBlank() || !state.value.transferClipboard.autoClipboardSync) return
        viewModelScope.launch {
            val item = session.getClipboardHistory(1).getOrNull()?.items?.firstOrNull() ?: return@launch
            if (session === api && version == revision) receive(item, false)
        }
    }

    private fun phoneTimestamp() = runCatching {
        application.getSystemService(android.content.ClipboardManager::class.java).primaryClipDescription?.timestamp ?: 0L
    }.getOrDefault(0L)

    private fun receive(item: ClipboardItemDto, live: Boolean) {
        if (item.sourceDevice == "android") portalInbox.phoneWrite(item.sha256, item.createdAt)
        portalEvent(ShelfItem.from(item, targetId()), live)
        if (item.sourceDevice == "android" || item.id.isBlank() ||
            (targetId().isNotBlank() && item.sourceNodeId.isNotBlank() && targetId() != item.sourceNodeId)) return
        if (live) {
            if (item.kind == "image" && uiPrefs.getBoolean("mac_gallery", false) &&
                uiPrefs.getString("gallery_last", "") != item.id) {
                uiPrefs.edit().putString("gallery_last", item.id).apply()
                viewModelScope.launch {
                    runCatching {
                        val f = prepareClip(item)
                        repository.saveFileToMediaStore(f, f.name, item.mimeType).getOrThrow()
                    }.onFailure { notifyUser("图片未能存入相册") }
                }
            }
        }
        if (live && item.kind == "text" && (appInForeground || !item.autoSync)) firstWebUrl(item.text)?.let { announce(it) }
        if (!state.value.transferClipboard.autoClipboardSync || uiPrefs.getString("received", "") == item.id) return
        val session = api
        incoming?.cancel()
        incoming = viewModelScope.launch {
            val content = runCatching { withContext(Dispatchers.IO) { historyContent(session, item) } }.getOrNull() ?: return@launch
            ensureActive()
            if (session !== api || !state.value.transferClipboard.autoClipboardSync ||
                (!live && phoneTimestamp() > item.createdAt * 1000 + 999)) return@launch
            val written = withContext(Dispatchers.IO) { writePhone(item, content) }
            if (written) {
                uiPrefs.edit().putString("received", item.id).putString("remote_hash", content.sha256)
                    .putLong("remote_time", phoneTimestamp()).apply()
                dismissPaste()
            }
        }
    }

    private fun writePhone(item: ClipboardItemDto, content: LocalClipboardContent?) = when (content) {
        is LocalClipboardContent.Text -> ClipboardSyncHelper.writeTextToPhoneClipboard(application, content.text, content.sha256)
        is LocalClipboardContent.Image -> ClipboardSyncHelper.writeImageBytesToPhoneClipboard(
            application, item.id, content.mimeType, content.bytes, content.sha256)
        null -> false
    }

    private fun replaceApi() {
        val reopen = panelJob != null
        setTransferSheetOpen(false)
        api.disconnectWebSocket()
        incoming?.cancel()
        api = client()
        portalConnected.value = false
        portalNode.value = null
        portalInbox = PortalInbox()
        portalRevision.value++
        listen()
        updateScreenshots(state.value.transferClipboard.screenshots)
        repository = TransferRepository(application, api.rawOkHttpClient())
        panel { TransferClipboardState(screenshots = it.screenshots, autoClipboardSync = it.autoClipboardSync, pendingSharedUris = it.pendingSharedUris) }
        if (reopen) setTransferSheetOpen(true)
    }

    /** Call from the sheet's visibility lifecycle. Poll only while the socket is unavailable. */
    fun setTransferSheetOpen(open: Boolean) {
        if (open == (panelJob != null)) return
        if (!open) {
            panelJob?.cancel()
            panelJob = null
            transferRefresh?.cancel()
            clipboardRefresh?.cancel()
            panel { it.copy(loadingTransfers = false, loadingClipboard = false) }
            return
        }
        val session = api
        panelJob = viewModelScope.launch {
            if (session.currentApiKey().isBlank()) return@launch
            fun refreshPanel() {
                refreshTransfers()
                refreshClipboardHistory()
            }
            refreshPanel()
            listen()
            var id = targetId()
            while (true) {
                delay(5_000)
                if (!session.isWsConnected()) {
                    if (transferRefresh?.isActive != true) refreshTransfers()
                    if (clipboardRefresh?.isActive != true) refreshClipboardHistory()
                } else if (id != targetId()) refreshTransfers()
                id = targetId()
            }
        }
    }

    fun refreshTransfers() {
        transferRefresh?.cancel()
        val session = api
        val id = targetId()
        transferRefresh = viewModelScope.launch {
            panel { it.copy(loadingTransfers = true) }
            val result = session.listTransfers(id)
            ensureActive()
            panel {
                val items = if (id == targetId()) result.getOrNull()?.items else null
                it.copy(loadingTransfers = false, transfers = items ?: it.transfers)
            }
        }
    }

    fun refreshClipboardHistory() {
        clipboardRefresh?.cancel()
        val session = api
        clipboardRefresh = viewModelScope.launch {
            panel { it.copy(loadingClipboard = true) }
            val result = session.getClipboardHistory(30)
            ensureActive()
            panel { it.copy(loadingClipboard = false, clipboardItems = result.getOrNull()?.items ?: it.clipboardItems) }
        }
    }

    fun enqueueSharedUris(uris: List<Uri>) {
        if (uris.isEmpty()) return
        panel { it.copy(pendingSharedUris = (it.pendingSharedUris + uris.map(Uri::toString)).distinct()) }
        if (targetNode() != null) onTargetAvailable() else notifyUser("已接收分享，等待连接 Mac")
    }

    private fun onTargetAvailable() {
        targetNode()?.let { uiPrefs.edit().putString("drop_node", it.id).apply() }
        if (awaitingClipboardNode && targetNode() != null) onAppResumedForClipboard()
        val pending = state.value.transferClipboard.pendingSharedUris
        if (pending.isEmpty() || targetNode() == null) return
        clearPendingSharedUris()
        notifyUser("正在发送 ${pending.size} 个文件到 Mac")
        sendFilesToMac(pending.map(Uri::parse))
    }

    fun clearPendingSharedUris() {
        panel { it.copy(pendingSharedUris = emptyList()) }
    }

    private fun beginTask(name: String, direction: String): ActiveTransferTask {
        val task = ActiveTransferTask(java.util.UUID.randomUUID().toString(), name, direction)
        panel { p ->
            val recent = p.activeTasks.filter { it.done || it.error != null }.takeLast(29)
            p.copy(activeTasks = recent + p.activeTasks.filter { !it.done && it.error == null } + task)
        }
        return task
    }

    private fun updateTask(task: ActiveTransferTask) {
        panel { p -> p.copy(activeTasks = p.activeTasks.map { if (it.localId == task.localId) task else it }) }
    }

    private fun progressFor(task: ActiveTransferTask): (Long, Long) -> Unit {
        var last = -1
        return { bytes, total ->
            if (total > 0) {
                val percent = (bytes * 100 / total).toInt().coerceIn(0, 100)
                if (percent != last) {
                    updateTask(task.copy(progress = percent / 100f))
                    last = percent
                }
            }
        }
    }

    fun sendFilesToMac(uris: List<Uri>) {
        val files = uris.distinct()
        if (files.isEmpty()) return
        val node = targetNode() ?: return notifyUser("请先连接 Mac")
        val session = api
        val repo = repository
        viewModelScope.launch {
            var lanCount = 0
            var cloudCount = 0
            for (uri in files) {
                if (session !== api) return@launch
                val name = repo.displayName(uri)
                if (session !== api) return@launch
                val task = beginTask(name, "phone_to_mac")
                val result = repo.uploadUriToMac(uri, node, session.currentBaseUrl(), session.currentApiKey(),
                    files.size, progressFor(task))
                if (session !== api) return@launch
                result.onSuccess {
                    if (it.channel == "LAN") lanCount++ else cloudCount++
                    updateTask(task.copy(progress = 1f, channel = it.channel, done = true))
                }.onFailure {
                    val error = if (it.message == "文件超过 200 MiB") "文件超过 200 MiB" else "发送失败"
                    updateTask(task.copy(error = error))
                }
            }
            val failed = files.size - lanCount - cloudCount
            notifyUser(listOfNotNull(
                if (lanCount > 0) "已通过局域网直传发送 $lanCount 个文件" else null,
                if (cloudCount > 0) "已通过 5G 云端中转发送 $cloudCount 个文件" else null,
                if (failed > 0) "$failed 个文件发送失败" else null
            ).joinToString("，"))
            if (session.currentApiKey().isNotBlank()) refreshTransfers()
        }
    }

    fun downloadAndSaveTransfer(item: TransferItemDto, saveToGallery: Boolean = true) {
        download(item) { repo, file ->
            if (saveToGallery) {
                val saved = repo.saveFileToMediaStore(file, item.filename, item.mimeType).getOrThrow()
                notifyUser("已保存到${saved.location}")
            } else notifyUser("文件已缓存")
        }
    }

    fun downloadAndShareTransfer(item: TransferItemDto, onFileReady: (File, String) -> Unit) {
        download(item) { repo, file -> onFileReady(repo.shareableFile(file), item.mimeType) }
    }

    private fun download(item: TransferItemDto, complete: suspend (TransferRepository, File) -> Unit) {
        val repo = repository
        val session = api
        val node = state.value.nodes.find { it.id == item.nodeId } ?: targetNode()
        viewModelScope.launch {
            val task = beginTask(item.filename, "mac_to_phone")
            try {
                val outcome = repo.downloadTransferToCache(item, node, session.currentBaseUrl(),
                    session.currentApiKey(), progressFor(task)).getOrThrow()
                if (session !== api) return@launch
                complete(repo, outcome.file)
                updateTask(task.copy(progress = 1f, channel = outcome.channel, done = true))
            } catch (e: Exception) {
                ensureActive()
                updateTask(task.copy(error = "下载或处理文件失败"))
                notifyUser("下载或处理文件失败")
            }
        }
    }

    fun deleteTransfer(id: String) {
        val session = api
        viewModelScope.launch {
            session.deleteTransfer(id).onSuccess {
                if (session === api) {
                    panel { p -> p.copy(transfers = p.transfers.filterNot { it.id == id }) }
                    refreshTransfers()
                }
            }.onFailure { notifyUser("删除文件失败") }
        }
    }

    fun toggleAutoClipboardSync() {
        val enabled = !state.value.transferClipboard.autoClipboardSync
        uiPrefs.edit().putBoolean("auto_clipboard_sync", enabled).apply()
        panel { it.copy(autoClipboardSync = enabled) }
        if (enabled) catchUp()
    }

    fun onAppPausedForClipboard() {
        awaitingClipboardNode = false
    }

    fun onAppResumedForClipboard() {
        awaitingClipboardNode = state.value.transferClipboard.autoClipboardSync && targetNode() == null
        if (!awaitingClipboardNode && state.value.transferClipboard.autoClipboardSync &&
            api.currentApiKey().isNotBlank()) pushContent(false, true) {
            ClipboardSyncHelper.readPhoneClipboard(application, includeImage = true, automatic = true)
        }
    }

    fun pushPhoneClipboardToMac(alsoPaste: Boolean = false) {
        pushContent(alsoPaste) { ClipboardSyncHelper.readPhoneClipboard(application, includeImage = true) }
    }

    fun pushTextToMacClipboard(text: String, alsoPaste: Boolean = false) {
        pushContent(alsoPaste) { textContent(text) }
    }

    private fun textContent(text: String): LocalClipboardContent.Text? {
        if (text.isBlank()) return null
        val bytes = text.toByteArray()
        if (bytes.size > ClipboardSyncHelper.MAX_TEXT_BYTES) return null
        return LocalClipboardContent.Text(text, ClipboardSyncHelper.sha256Hex(bytes))
    }

    private suspend fun historyContent(session: VisorApi, item: ClipboardItemDto): LocalClipboardContent? {
        if (item.kind != "image") return textContent(item.text)
        val path = item.imageUrl
        require(path.startsWith("/") && !path.startsWith("//") ||
            path.startsWith(session.currentBaseUrl().trimEnd('/') + "/"))
        val bytes = session.downloadArtifactBytes(path).getOrThrow()
        return LocalClipboardContent.Image(item.mimeType, bytes, item.width, item.height,
            item.sha256.ifBlank { ClipboardSyncHelper.sha256Hex(bytes) })
    }

    fun pushClipboardItemToMac(item: ClipboardItemDto, alsoPaste: Boolean = false) {
        pushContent(alsoPaste) { session -> historyContent(session, item) }
    }

    private fun pushContent(
        paste: Boolean, auto: Boolean = false, screenshot: Boolean = false,
        read: suspend (VisorApi) -> LocalClipboardContent?
    ) {
        val node = targetNode() ?: return notifyUser("请先连接 Mac")
        val session = api
        viewModelScope.launch {
            pushLock.withLock {
                val readAt = phoneTimestamp()
                try {
                    val content = withContext(Dispatchers.IO) { read(session) }
                    if (content == null) {
                        if (!auto) notifyUser("剪贴板为空或内容超出限制")
                        return@withLock
                    }
                    if (session !== api || targetId() != node.id) return@withLock
                    if (auto) {
                        val tc = state.value.transferClipboard
                        if (!(if (screenshot) tc.screenshots else tc.autoClipboardSync) ||
                            ClipboardSyncHelper.shouldSkipAutoPush(content.sha256)) return@withLock
                        if (!screenshot) {
                            val time = phoneTimestamp()
                            if (time != readAt) return@withLock
                            if (uiPrefs.getString("remote_hash", "") == content.sha256 &&
                                uiPrefs.getLong("remote_time", 0) == 0L) {
                                uiPrefs.edit().putLong("remote_time", time).apply()
                                return@withLock
                            }
                            if (time > 0 && (time == uiPrefs.getLong("sent_time", 0) ||
                                time == uiPrefs.getLong("remote_time", 0))) return@withLock
                            pasteHint?.cancel()
                            panel { it.copy(paste = true) }
                            pasteHint = viewModelScope.launch { delay(8000); dismissPaste() }
                        }
                    }
                    val pushedAt = phoneTimestamp()
                    val request = withContext(Dispatchers.IO) { content.request(node.id, auto, paste) }
                    withContext(Dispatchers.IO) { session.pushClipboard(request).getOrThrow() }
                    ClipboardSyncHelper.markPushed(content.sha256)
                    if (auto && !screenshot) uiPrefs.edit().putLong("sent_time", pushedAt).apply()
                    if (session === api) {
                        if (!auto) notifyUser("已发送到 Mac 剪贴板")
                        if (!auto || panelJob != null) refreshClipboardHistory()
                    }
                } catch (e: Exception) {
                    ensureActive()
                    if (!auto) notifyUser("发送剪贴板失败")
                }
            }
        }
    }

    fun pullMacClipboardToPhone(includeImage: Boolean = true) {
        val node = targetNode() ?: return notifyUser("请先连接 Mac")
        val session = api
        viewModelScope.launch {
            val result = session.pullNodeClipboard(node.id, includeImage)
            if (session !== api) return@launch
            val item = result.getOrNull()?.takeUnless { it.empty }?.item
            if (item != null) copyClipboardItemToPhone(item)
            else notifyUser(if (result.isFailure) "读取 Mac 剪贴板失败" else "Mac 剪贴板为空")
            refreshClipboardHistory()
        }
    }

    fun copyClipboardItemToPhone(item: ClipboardItemDto) {
        val session = api
        viewModelScope.launch {
            val copied = runCatching {
                val content = withContext(Dispatchers.IO) { historyContent(session, item) }
                if (session !== api) return@launch
                withContext(Dispatchers.IO) { writePhone(item, content) }
            }.getOrDefault(false)
            ensureActive()
            notifyUser(if (copied) "已复制到手机剪贴板" else "复制失败")
        }
    }

    fun deleteClipboardItem(id: String) = removeClipboard(id)

    fun clearClipboardHistory() = removeClipboard(null)

    private fun removeClipboard(id: String?) {
        val session = api
        viewModelScope.launch {
            val result = if (id == null) session.clearClipboardHistory() else session.deleteClipboardItem(id)
            if (session !== api) return@launch
            if (result.isSuccess) {
                panel { p -> p.copy(clipboardItems = p.clipboardItems.filterNot { id == null || it.id == id }) }
                refreshClipboardHistory()
            } else notifyUser("删除剪贴板记录失败")
        }
    }

    fun clearToast() { mutable.update { it.copy(toast = null) } }

    override fun onCleared() {
        api.disconnectWebSocket()
        screenshots.enable(false)
        setTransferSheetOpen(false)
        speechRecorder.cancel()
        speechJob?.cancel()
        stopStream()
        streams.shutdown()
        super.onCleared()
    }
}
