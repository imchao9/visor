package com.visor.app.ui

import android.app.Application
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaScannerConnection
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.Settings
import android.util.Base64
import androidx.compose.runtime.Immutable
import androidx.core.content.FileProvider
import androidx.core.content.pm.PackageInfoCompat
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.visor.app.data.AgyConvDetailDto
import com.visor.app.data.AgyConvTurnDto
import com.visor.app.data.PendingQuestionAnswerDto
import com.visor.app.data.AndroidReleaseDto
import com.visor.app.data.ApprovalDto
import com.visor.app.data.AttachmentDto
import com.visor.app.data.AttachmentMetaDto
import com.visor.app.data.AttachmentPreviewTarget
import com.visor.app.data.AttachmentRepository
import com.visor.app.data.BlockerItemDto
import com.visor.app.data.BrainSettingsDto
import com.visor.app.data.ClipboardClearedEventDto
import com.visor.app.data.ClipboardItemDto
import com.visor.app.data.ClipboardPushReqDto
import com.visor.app.data.ClipboardSyncHelper
import com.visor.app.data.LocalClipboardContent
import com.visor.app.ui.components.AttentionTriageItem
import com.visor.app.ui.components.stillReviewable
import com.visor.app.ui.components.TriageQueueState
import com.visor.app.ui.components.buildAttentionTriageItems
import com.visor.app.ui.components.isManualStopReason
import com.visor.app.data.CompanionContextDto
import com.visor.app.data.CompanionGuideCard
import com.visor.app.data.CompanionMessageDto
import com.visor.app.data.CompanionMessageRole
import com.visor.app.data.CompanionMessageStatus
import com.visor.app.data.CompanionRepository
import com.visor.app.ui.components.FollowUpAction
import com.visor.app.ui.components.followUpAction
import com.visor.app.ui.components.busy
import com.visor.app.ui.components.currentRun
import com.visor.app.data.CompanionRole
import com.visor.app.data.CompanionSessionDto
import com.visor.app.data.ComputerUseActionDto
import com.visor.app.data.ControllerCommandRequest
import com.visor.app.data.ControllerCommandResponse
import com.visor.app.data.CreateGrowthGoalRequest
import com.visor.app.data.CreateTaskRequest
import com.visor.app.data.DiagLogger
import com.visor.app.data.DisplayInfoDto
import com.visor.app.data.FleetReportDto
import com.visor.app.data.VisorApi
import com.visor.app.data.LocalAgentRelationRefDto
import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.NodeDto
import com.visor.app.data.NotificationSettingsDto
import com.visor.app.data.OptimizePromptRequest
import com.visor.app.data.OptimizePromptResponse
import com.visor.app.data.PairCodeDto
import com.visor.app.data.PrefsStore
import com.visor.app.data.ProjectDetailResponse
import com.visor.app.data.ProjectOverviewItemDto
import com.visor.app.data.ProjectOverviewResponse
import com.visor.app.data.RemoteAttachmentRepository
import com.visor.app.data.RemoteCompanionRepository
import com.visor.app.data.RemoteGestureCatalog
import com.visor.app.data.RemoteGestureConfig
import com.visor.app.data.RemoteUsageSummaryDto
import com.visor.app.data.RemoteUsageTracker
import com.visor.app.data.RemoteScreenFrameDto
import com.visor.app.data.RemoteTermOutputDto
import com.visor.app.data.RunDto
import com.visor.app.data.RunLogEventDto
import com.visor.app.data.ScreenshotPolicyConfigDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskConversationResolutionDto
import com.visor.app.data.TaskDto
import com.visor.app.data.ThreadMessageDto
import com.visor.app.data.UpdateGrowthGoalRequest
import com.visor.app.data.UsageStatsRespDto
import com.visor.app.data.VoiceTurnDto
import com.visor.app.data.WSEnvelope
import com.visor.app.data.dispatchProjects
import com.visor.app.ui.components.ScreenshotPolicyUiHelper
import com.visor.app.ui.components.TaskConversationResolver
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

enum class MainTab { DISPATCH, TODOS, PROJECTS, STATS, ASSISTANT, MENTOR, NODES, ME }

@Immutable
data class StagedTodoDraft(
    val todoId: String,
    val title: String,
    val prefillText: String,
    val nonce: Long = System.nanoTime()
)

@Immutable
data class UndoTodoPrompt(
    val id: Long = System.nanoTime(),
    val taskId: String,
    val title: String
)

@Immutable
data class CompanionPaneState(
    val role: CompanionRole,
    val sessions: List<CompanionSessionDto> = emptyList(),
    val activeSessionId: String? = null,
    val messages: List<CompanionMessageDto> = emptyList(),
    val context: CompanionContextDto? = null,
    val guideCards: List<CompanionGuideCard> = emptyList(),
    val sessionsLoaded: Boolean = false,
    val loading: Boolean = false,
    val messagesLoading: Boolean = false,
    val sending: Boolean = false,
    val savingGoal: Boolean = false,
    val error: String? = null,
    val sendError: String? = null,
    val failedDraft: String? = null
)

@Immutable
data class ThreadTarget(
    val nodeId: String,
    val nodeName: String,
    val roleTag: String,
    val taskId: String = "",
    val subTaskId: String = ""
) {
    val scopeKey: String
        get() = threadScopeKey(nodeId, taskId, subTaskId)
}

fun threadScopeKey(nodeId: String, taskId: String = "", subTaskId: String = ""): String = when {
    subTaskId.isNotBlank() -> "sub:$subTaskId"
    taskId.isNotBlank() -> "task:$nodeId:$taskId"
    else -> "node:$nodeId"
}

@Immutable
data class ThreadSendError(
    val message: String,
    val failedContent: String,
    val failedAttachmentIds: List<String> = emptyList()
)

@Immutable
data class AgySendError(
    val message: String,
    val failedContent: String
)

@Immutable
data class LiveMessage(
    val id: String,
    val role: String, // user | assistant
    val text: String,
    val isProactive: Boolean = false
)

@Immutable
data class LiveSpeechEvent(
    val id: Long = System.nanoTime(),
    val text: String
)

@Immutable
data class AttachmentPreviewState(
    val target: AttachmentPreviewTarget,
    val meta: AttachmentMetaDto? = null,
    val loading: Boolean = true,
    val loadingMore: Boolean = false,
    val downloadProgress: Int = 0,
    val error: String = "",
    val fromCache: Boolean = false,
    val textContent: String = "",
    val textTruncated: Boolean = false,
    val textHasMore: Boolean = false,
    val textNextOffset: Long = 0L,
    val invalidUtf8Replaced: Boolean = false,
    val localFilePath: String = "",
    val savingToGallery: Boolean = false,
    val downloadingExternal: Boolean = false
)

@Immutable
data class InContextReportTarget(
    val id: Long = System.nanoTime(),
    val trigger: String = "shake",
    val contextLabel: String = "",
    val screenContext: String = "",
    val taskId: String = "",
    val subTaskId: String = "",
    val screenshotBitmap: Bitmap? = null,
    val screenshotB64: String = "",
    val videoFilePath: String = "",
    val videoDurationSec: Int = 0,
    val videoSizeBytes: Long = 0L,
    val hasAudio: Boolean = false,
    val initialNote: String = "",
    val transcribingNarration: Boolean = false,
    val autoStartVoice: Boolean = true
)

@Immutable
data class ProjectDispatchReceipt(
    val id: Long = System.nanoTime(),
    val projectKey: String = "",
    val taskId: String = "",
    val subTaskId: String = "",
    val nodeId: String = "",
    val nodeName: String = "",
    val title: String = "",
    val projectName: String = "",
    val workingDir: String = "",
    val agentTool: String = "",
    val sessionLabel: String = "",
    val blockedOrError: String = ""
)

@Immutable
data class VisorUiState(
    val currentTab: MainTab = MainTab.DISPATCH,
    val serverUrl: String = PrefsStore.DEFAULT_SERVER_URL,
    val apiKey: String = "",
    val socks5Proxy: String = "",
    val wsConnected: Boolean = false,
    val loading: Boolean = false,
    val nodes: List<NodeDto> = emptyList(),
    val tasks: List<TaskDto> = emptyList(),
    val selectedNodeIds: Set<String> = emptySet(),
    val selectedProject: LocalProjectDto? = null,
    val forceNewSession: Boolean = false,
    val pinnedTodoIds: List<String> = emptyList(),
    val stagedTodo: StagedTodoDraft? = null,
    val undoTodoPrompt: UndoTodoPrompt? = null,
    val activeAgyNodeId: String = "",
    val activeAgyDetail: AgyConvDetailDto? = null,
    val loadingAgyDetail: Boolean = false,
    val loadingAgySummary: Boolean = false,
    val agySummaryError: String = "",
    val agyDrafts: Map<String, String> = emptyMap(),
    val agyOptimisticTurns: Map<String, List<AgyConvTurnDto>> = emptyMap(),
    val agySendingConvIds: Set<String> = emptySet(),
    val agySendErrors: Map<String, AgySendError> = emptyMap(),
    val agyAnsweringConvIds: Set<String> = emptySet(),
    val agyAnswerErrors: Map<String, String> = emptyMap(),
    val selectedDispatchTaskId: String? = null,
    val homeReceipts: List<HomeReceipt> = emptyList(),
    val activeThread: ThreadTarget? = null,
    val threadMessages: List<ThreadMessageDto> = emptyList(),
    val threadMessagesByKey: Map<String, List<ThreadMessageDto>> = emptyMap(),
    val queuedFollowUps: Map<String, String> = emptyMap(),
    val recentReplies: Map<String, ThreadMessageDto> = emptyMap(),
    val threadDrafts: Map<String, String> = emptyMap(),
    val sendingThreadKeys: Set<String> = emptySet(),
    val threadSendErrors: Map<String, ThreadSendError> = emptyMap(),
    val activeSubTaskRuns: List<RunDto> = emptyList(),
    val runsBySubTask: Map<String, List<RunDto>> = emptyMap(),
    val liveLogBuffer: String = "",
    val liveLogTimes: Map<String, Long> = emptyMap(),
    val liveSubTaskLogs: Map<String, String> = emptyMap(),
    val screenshotPolicy: ScreenshotPolicyConfigDto = ScreenshotPolicyUiHelper.defaultConfig(),
    val convProbeCache: Map<String, TaskConversationResolutionDto> = emptyMap(),
    val remoteNode: NodeDto? = null,
    val remoteDisplays: List<DisplayInfoDto> = emptyList(),
    val activeDisplayIndex: Int = 1,
    val remoteScreenBitmap: Bitmap? = null,
    val remoteScreenWidth: Int = 0,
    val remoteScreenHeight: Int = 0,
    val remoteCapturedAt: Long = 0,
    val remoteLastHash: String = "",
    val remoteUsingH264: Boolean = false,
    val remoteTransportLabel: String = "连接中",
    val remoteLiveFps: Int = 0,
    val remoteLiveKbps: Int = 0,
    val remoteTermLog: String = "",
    val pairCode: PairCodeDto? = null,
    val pendingApprovals: List<ApprovalDto> = emptyList(),
    val blockers: List<BlockerItemDto> = emptyList(),
    val reviewingIds: Set<String> = emptySet(),
    val retryingIds: Set<String> = emptySet(),
    val taskActionErrors: Map<String, String> = emptyMap(),
    val taskNotice: TaskNotice? = null,
    val resolvingBlockerIds: Set<String> = emptySet(),
    val triageQueue: TriageQueueState = TriageQueueState(),
    val notificationSettings: NotificationSettingsDto = NotificationSettingsDto(),
    val brainSettings: BrainSettingsDto = BrainSettingsDto(),
    val fleetReport: FleetReportDto? = null,
    val fleetReportExpanded: Boolean = false,
    val projectsHubOpen: Boolean = false,
    val projectsOverview: ProjectOverviewResponse? = null,
    val loadingProjects: Boolean = false,
    val activeProjectKey: String = "",
    val activeProjectDetail: ProjectDetailResponse? = null,
    val loadingProjectDetail: Boolean = false,
    val lastProjectDispatchReceipt: ProjectDispatchReceipt? = null,
    val usageStats: UsageStatsRespDto? = null,
    val usageStatsLoading: Boolean = false,
    val usageStatsError: String = "",
    val usageRange: String = "7d",
    val usagePrevRange: String = "7d",
    val usageStartDate: String = "",
    val usageEndDate: String = "",
    val usageFilterAgent: String = "",
    val usageFilterModel: String = "",
    val usageFilterProject: String = "",
    val usageCurrencyCny: Boolean = false,
    val usageNetTokenMode: Boolean = false,
    val selectedOmpModel: String = "",
    val sendingCommand: Boolean = false,
    val transcribingVoice: Boolean = false,
    val lastPlannerNote: String = "",
    val appVersionName: String = "0.2.0",
    val appVersionCode: Int = 2,
    val availableUpdate: AndroidReleaseDto? = null,
    val showUpdateDialog: Boolean = false,
    val checkingUpdate: Boolean = false,
    val downloadingUpdate: Boolean = false,
    val downloadProgress: Int = 0,
    val uploadingDiag: Boolean = false,
    val shakeToReport: Boolean = true,
    val clipboardSheetOpen: Boolean = false,
    val clipboardAutoSync: Boolean = true,
    val clipboardItems: List<ClipboardItemDto> = emptyList(),
    val clipboardLoading: Boolean = false,
    val clipboardUnread: Int = 0,
    val clipboardLastSyncBanner: String = "",
    val remoteGestureConfig: RemoteGestureConfig = RemoteGestureConfig(),
    val remoteUsageSummary: RemoteUsageSummaryDto = RemoteUsageSummaryDto(),
    val loadingRemoteUsage: Boolean = false,
    val reportModeRecording: Boolean = false,
    val reportModeSeconds: Int = 0,
    val reportModeFinalizing: Boolean = false,
    val inContextReport: InContextReportTarget? = null,
    val voiceLiveOpen: Boolean = false,
    val voiceLiveAutoAnnounce: Boolean = true,
    val liveThinking: Boolean = false,
    val liveMessages: List<LiveMessage> = emptyList(),
    val livePendingSpeech: LiveSpeechEvent? = null,
    val assistantState: CompanionPaneState = CompanionPaneState(role = CompanionRole.ASSISTANT),
    val mentorState: CompanionPaneState = CompanionPaneState(role = CompanionRole.MENTOR),
    val attachmentPreview: AttachmentPreviewState? = null,
    val toast: String? = null
)

private fun VisorUiState.subtask(id: String) =
    tasks.firstNotNullOfOrNull { task -> task.subtasks.firstOrNull { it.id == id } }

// Thread drafts belong to the subtask. Live output belongs to a single run.
internal fun VisorUiState.withTaskUpdates(updated: List<TaskDto>): VisorUiState {
    val previous = tasks.flatMap { it.subtasks }.associate { it.id to it.latestRunId }
    val changed = updated.asSequence().flatMap { it.subtasks }
        .filter { it.id in previous && previous[it.id] != it.latestRunId }
        .map { it.id }.toSet()
    if (changed.isEmpty()) return copy(tasks = updated)
    val resetThread = activeThread?.subTaskId in changed
    return copy(
        tasks = updated,
        taskActionErrors = taskActionErrors - changed,
        liveLogTimes = liveLogTimes - changed,
        liveSubTaskLogs = liveSubTaskLogs - changed,
        runsBySubTask = runsBySubTask - changed,
        activeSubTaskRuns = if (resetThread) emptyList() else activeSubTaskRuns,
        liveLogBuffer = if (resetThread) "" else liveLogBuffer
    )
}

internal fun VisorUiState.afterReview(
    reviewedIds: Set<String>,
    previousReplies: Map<String, ThreadMessageDto>,
    approve: Boolean
): VisorUiState {
    if (reviewedIds.isEmpty()) return this
    // A new reply can arrive over WebSocket before the HTTP response.
    val remaining = recentReplies.filterNot { (key, msg) ->
        msg.subTaskId in reviewedIds && previousReplies[key] == msg
    }
    if (!approve) return copy(recentReplies = remaining)
    return copy(
        recentReplies = remaining,
        blockers = blockers.filterNot { it.subTaskId in reviewedIds },
        tasks = tasks.map { task ->
            if (task.subtasks.none { it.id in reviewedIds }) return@map task
            val subs = task.subtasks.map { sub ->
                if (sub.id in reviewedIds && sub.status == "pending_review") sub.copy(status = "done") else sub
            }
            val complete = task.status == "pending_review" && subs.all { it.status == "done" }
            task.copy(status = if (complete) "done" else task.status, subtasks = subs)
        }
    )
}

internal fun rejectionNotice(response: Map<*, *>, comment: String): String = when {
    !(response["redispatch_error"] as? String).isNullOrBlank() -> "已打回，尚未成功重派，请查看任务状态"
    comment.isNotBlank() -> "已附带修改要求并重新派发"
    else -> "已打回并重新派发"
}

class VisorViewModel(application: Application) : AndroidViewModel(application) {
    var drafts = ComposerDrafts()
        private set
    private val prefs = PrefsStore(application)
    val api = VisorApi(prefs.serverUrl, prefs.apiKey, prefs.socks5Proxy)
    private val usageTracker = RemoteUsageTracker(application)
    private var lastUsageFlushAtMs = 0L
    private val companionRepo: CompanionRepository = RemoteCompanionRepository(api)
    private val attachmentRepo: AttachmentRepository = RemoteAttachmentRepository(
        api = api,
        cacheRootDir = java.io.File(application.cacheDir, "attachments")
    )
    private var attachmentLoadJob: kotlinx.coroutines.Job? = null

    private val currentVerName: String = runCatching {
        application.packageManager.getPackageInfo(application.packageName, 0).versionName ?: "0.2.0"
    }.getOrDefault("0.2.0")

    private val currentVerCode: Int = runCatching {
        PackageInfoCompat.getLongVersionCode(
            application.packageManager.getPackageInfo(application.packageName, 0)
        ).toInt()
    }.getOrDefault(2)

    private val _state = MutableStateFlow(
        VisorUiState(
            serverUrl = prefs.serverUrl,
            apiKey = prefs.apiKey,
            socks5Proxy = prefs.socks5Proxy,
            shakeToReport = prefs.shakeToReport,
            clipboardAutoSync = prefs.clipboardAutoSync,
            remoteGestureConfig = prefs.remoteGestureConfig,
            pinnedTodoIds = prefs.pinnedTodoIds,
            remoteUsageSummary = usageTracker.buildLocalSummary(),
            appVersionName = currentVerName,
            appVersionCode = currentVerCode,
            assistantState = CompanionPaneState(role = CompanionRole.ASSISTANT),
            mentorState = CompanionPaneState(role = CompanionRole.MENTOR)
        )
    )
    val state: StateFlow<VisorUiState> = _state.asStateFlow()

    private var projectSelectionVersion = 0L
    private var lastStreamFps: Int = 60
    private var lastStreamQuality: Int = 58
    private var lastStreamMaxWidth: Int = 1920
    private var lastStreamBitrateKbps: Int = 5000
    private var remoteStreamWanted: Boolean = false
    private val pendingScreenFrame = java.util.concurrent.atomic.AtomicReference<RemoteScreenFrameDto?>(null)
    private val decodingScreen = java.util.concurrent.atomic.AtomicBoolean(false)
    private var cloudFrameCount = 0
    private var cloudByteCount = 0
    private var cloudStatTick = 0L
    @Volatile
    private var lastH264FrameAtMs = 0L
    @Volatile
    private var lastCloudRecoverAtMs = 0L
    @Volatile
    private var lastScrollDiagLogMs = 0L
    private var lastDiagStatMs = 0L
    private var lastAnnouncedKey = ""
    private var agyDetailPollJob: kotlinx.coroutines.Job? = null
    private var clipboardSyncJob: kotlinx.coroutines.Job? = null
    @Volatile
    private var pendingRemoteClipboardItem: ClipboardItemDto? = null
    @Volatile
    private var appInForeground = true

    fun setAppInForeground(inForeground: Boolean) {
        appInForeground = inForeground
        if (inForeground) {
            loadClipboardHistory(silent = true)
        }
    }

    private val screenRecorder = ScreenReportRecorder(
        appContext = application,
        onElapsedSec = { sec ->
            _state.update { it.copy(reportModeSeconds = sec) }
        },
        onAutoStopped = {
            finishReportModeRecording()
        }
    )

    fun updateHostActivity(activity: android.app.Activity?) {
        screenRecorder.updateActivity(activity)
    }

    fun startReportModeRecording(activity: android.app.Activity?, jumpToDispatch: Boolean = true) {
        if (activity == null) {
            _state.update { it.copy(toast = "当前界面暂不可录屏，请稍后再试") }
            return
        }
        if (screenRecorder.isRecording()) return
        val started = screenRecorder.start(activity, recordAudio = true)
        if (!started) {
            _state.update { it.copy(toast = "启动录屏失败，请重试") }
            return
        }
        val audioTip = if (screenRecorder.hasAudioPermission()) "（已同步开麦，边操作边说话）" else "（画面录屏，未开麦克风权限）"
        _state.update { cur ->
            cur.copy(
                inContextReport = null,
                reportModeRecording = true,
                reportModeSeconds = 0,
                reportModeFinalizing = false,
                currentTab = if (jumpToDispatch) MainTab.DISPATCH else cur.currentTab,
                activeThread = if (jumpToDispatch) null else cur.activeThread,
                remoteNode = if (jumpToDispatch) null else cur.remoteNode,
                toast = "音画录屏已开启$audioTip · 完成后点顶部「结束并上报」"
            )
        }
    }

    fun cancelReportModeRecording() {
        screenRecorder.cancelAndDiscard()
        _state.update {
            it.copy(
                reportModeRecording = false,
                reportModeSeconds = 0,
                reportModeFinalizing = false,
                toast = "已取消本次录屏上报"
            )
        }
    }

    fun finishReportModeRecording() {
        if (_state.value.reportModeFinalizing) return
        _state.update { it.copy(reportModeFinalizing = true) }
        viewModelScope.launch {
            val res = screenRecorder.stopAndFinalize()
            val (screenKey, screenLabel) = currentScreenContextLabel()
            val sizeLabel = when {
                res.sizeBytes >= 1024 * 1024 -> String.format("%.1f MB", res.sizeBytes / (1024f * 1024f))
                res.sizeBytes > 0 -> "${(res.sizeBytes / 1024L).coerceAtLeast(1)} KB"
                else -> ""
            }
            val ctxLabel = if (res.videoFile != null) {
                val modeTag = if (res.hasAudio) "音画同步录屏" else "屏幕录制"
                "$modeTag · ${res.durationSec}s ($sizeLabel)"
            } else {
                "$screenLabel · 录屏未生成视频，已保留现场截图与日志"
            }
            val narrationWav = res.narrationWavBytes
            val reportId = System.nanoTime()
            _state.update {
                it.copy(
                    reportModeRecording = false,
                    reportModeSeconds = 0,
                    reportModeFinalizing = false,
                    inContextReport = InContextReportTarget(
                        id = reportId,
                        trigger = "screen_record",
                        contextLabel = ctxLabel,
                        screenContext = screenKey,
                        screenshotBitmap = res.thumbnailBitmap,
                        screenshotB64 = res.thumbnailB64,
                        videoFilePath = res.videoFile?.absolutePath.orEmpty(),
                        videoDurationSec = res.durationSec,
                        videoSizeBytes = res.sizeBytes,
                        hasAudio = res.hasAudio,
                        transcribingNarration = narrationWav != null,
                        autoStartVoice = false
                    )
                )
            }
            // Automatically transcribe recorded narration to pre-fill bug note
            if (narrationWav != null) {
                viewModelScope.launch {
                    val transcribed = api.transcribeWav(narrationWav).getOrNull()?.text?.trim().orEmpty()
                    _state.update { cur ->
                        val rep = cur.inContextReport
                        if (rep == null || rep.id != reportId) cur
                        else cur.copy(
                            inContextReport = rep.copy(
                                initialNote = if (transcribed.isNotBlank()) transcribed else rep.initialNote,
                                transcribingNarration = false
                            )
                        )
                    }
                }
            }
        }
    }

    val h264Decoder: H264HardwareDecoder = H264HardwareDecoder(
        onResolutionChanged = { w, h ->
            DiagLogger.log("codec", "res_changed", mapOf("w" to w, "h" to h))
            _state.update {
                if (w > 0 && h > 0 && (it.remoteScreenWidth != w || it.remoteScreenHeight != h)) {
                    it.copy(remoteScreenWidth = w, remoteScreenHeight = h)
                } else it
            }
        },
        onFrameDropped = {
            if (udpRemote.isConnected()) {
                udpRemote.requestKeyFrame()
            } else if (_state.value.remoteUsingH264) {
                requestCloudKeyFrame()
            }
        }
    )

    val udpRemote: UdpRemoteClient = UdpRemoteClient(
        onH264Frame = { annexB, isKeyFrame, display ->
            if (display == _state.value.activeDisplayIndex) {
                lastH264FrameAtMs = System.currentTimeMillis()
                if (!_state.value.remoteUsingH264) {
                    _state.update { it.copy(remoteUsingH264 = true) }
                }
                h264Decoder.feedFrame(annexB, isKeyFrame)
            }
        },
        onConnected = { modeLabel, w, h ->
            DiagLogger.log("udp", "connected", mapOf("mode" to modeLabel, "w" to w, "h" to h))
            // Direct UDP connected -> stop any Cloud WS stream immediately (0 server traffic!)
            _state.value.remoteNode?.let { n ->
                api.sendWsEnvelope("remote.stream_stop", n.id, emptyMap<String, Any>())
            }
            _state.update {
                it.copy(
                    remoteUsingH264 = true,
                    remoteTransportLabel = modeLabel,
                    remoteScreenWidth = if (w > 0) w else it.remoteScreenWidth,
                    remoteScreenHeight = if (h > 0) h else it.remoteScreenHeight
                )
            }
        },
        onStats = { fps, kbps, modeLabel ->
            val now = System.currentTimeMillis()
            if (now - lastDiagStatMs >= 5000L) {
                lastDiagStatMs = now
                DiagLogger.log("stream", "stats", mapOf("mode" to modeLabel, "fps" to fps, "kbps" to kbps))
            }
            _state.update {
                it.copy(
                    remoteLiveFps = fps,
                    remoteLiveKbps = kbps,
                    remoteTransportLabel = modeLabel.ifBlank { it.remoteTransportLabel }
                )
            }
        },
        onSendP2POffer = { publicAddr ->
            DiagLogger.log("udp", "p2p_offer", mapOf("addr" to publicAddr))
            val node = _state.value.remoteNode ?: return@UdpRemoteClient
            api.sendWsEnvelope(
                type = "webrtc.signal",
                nodeId = node.id,
                payload = mapOf(
                    "kind" to "udp_p2p_offer",
                    "peer_addr" to publicAddr
                )
            )
        },
        onFallbackNeeded = {
            DiagLogger.log("udp", "fallback_cloud")
            if (remoteStreamWanted && _state.value.remoteNode != null) {
                startCloudH264Stream()
            }
        }
    )

    init {
        DiagLogger.installCrashHandler(application, "$currentVerName ($currentVerCode)")
        DiagLogger.log("app", "launch", mapOf("ver" to currentVerName, "code" to currentVerCode, "device" to DiagLogger.deviceSummary()))
        connectAndRefresh()
        checkForUpdate(manual = false)
        uploadPendingCrashIfAny(application)
        loadCompanionWorkspace(CompanionRole.ASSISTANT)
        loadCompanionWorkspace(CompanionRole.MENTOR)
    }

    private fun uploadPendingCrashIfAny(ctx: Context) {
        val pending = DiagLogger.readPendingCrash(ctx) ?: return
        viewModelScope.launch {
            val payload = mapOf(
                "source" to "android",
                "trigger" to "crash",
                "note" to "自动捕获上次闪退 (${pending.thread})",
                "app_version" to pending.app_version,
                "device" to pending.device,
                "node_id" to (_state.value.nodes.firstOrNull { it.status != "offline" }?.id ?: ""),
                "crash_trace" to pending.stacktrace,
                "events" to pending.events
            )
            api.submitDiagnosticReport(payload).onSuccess {
                DiagLogger.clearPendingCrash(ctx)
                DiagLogger.log("diag", "crash_auto_uploaded")
            }
        }
    }

    fun setShakeToReport(enabled: Boolean) {
        prefs.shakeToReport = enabled
        _state.update { it.copy(shakeToReport = enabled) }
    }

    fun updateRemoteGestureConfig(cfg: RemoteGestureConfig) {
        prefs.remoteGestureConfig = cfg
        _state.update { it.copy(remoteGestureConfig = cfg) }
    }

    fun recordRemoteUsage(actionKey: String, source: String) {
        usageTracker.record(actionKey, source)
        val nowMs = System.currentTimeMillis()
        if (nowMs - lastUsageFlushAtMs >= 25_000L) {
            flushRemoteUsage(silent = true)
        }
    }

    fun flushRemoteUsage(silent: Boolean = true) {
        val deltas = usageTracker.drainPendingDeltas()
        if (deltas.isEmpty()) return
        lastUsageFlushAtMs = System.currentTimeMillis()
        viewModelScope.launch {
            api.recordRemoteUsage(deltas).onFailure {
                usageTracker.restoreFailedDeltas(deltas)
            }.onSuccess {
                if (!silent) {
                    refreshRemoteUsageSummary()
                }
            }
        }
    }

    fun refreshRemoteUsageSummary(days: Int = 30) {
        val local = usageTracker.buildLocalSummary()
        _state.update { it.copy(loadingRemoteUsage = true, remoteUsageSummary = if (it.remoteUsageSummary.totalEvents == 0) local else it.remoteUsageSummary) }
        viewModelScope.launch {
            // Flush any unsynced local deltas before fetching merged cloud stats
            val pending = usageTracker.drainPendingDeltas()
            if (pending.isNotEmpty()) {
                api.recordRemoteUsage(pending).onFailure {
                    usageTracker.restoreFailedDeltas(pending)
                }
            }
            api.getRemoteUsageSummary(days).onSuccess { remote ->
                val chosen = if (remote.totalEvents >= local.totalEvents) remote else local
                _state.update { it.copy(loadingRemoteUsage = false, remoteUsageSummary = chosen) }
            }.onFailure {
                _state.update { it.copy(loadingRemoteUsage = false, remoteUsageSummary = local) }
            }
        }
    }

    fun currentScreenContextLabel(): Pair<String, String> {
        val cur = _state.value
        return when {
            cur.voiceLiveOpen -> "VOICE_LIVE" to "现场：语音 Live 模式"
            cur.remoteNode != null -> "REMOTE_CONTROL:${cur.remoteNode.name}" to "现场：远控 ${cur.remoteNode.name}（屏${cur.activeDisplayIndex}）"
            cur.activeThread != null -> "THREAD:${cur.activeThread.subTaskId}" to "现场：任务详情 ${cur.activeThread.nodeName}"
            cur.currentTab == MainTab.DISPATCH -> "DISPATCH" to "现场：此刻任务页"
            cur.currentTab == MainTab.TODOS -> "TODOS" to "现场：待办工作区"
            cur.currentTab == MainTab.PROJECTS -> "PROJECTS" to "现场：项目列表页"
            cur.currentTab == MainTab.STATS -> "STATS" to "现场：统计页"
            cur.currentTab == MainTab.ASSISTANT -> "ASSISTANT" to "现场：助理页"
            cur.currentTab == MainTab.MENTOR -> "MENTOR" to "现场：导师页"
            cur.currentTab == MainTab.NODES -> "NODES" to "现场：设备列表页"
            else -> "ME" to "现场：我的设置页"
        }
    }

    fun openInContextReport(
        trigger: String,
        contextLabel: String,
        screenContext: String,
        taskId: String = "",
        subTaskId: String = "",
        screenshotBitmap: Bitmap? = null,
        screenshotB64: String = "",
        autoStartVoice: Boolean = true
    ) {
        if (_state.value.inContextReport != null) return
        DiagLogger.log("diag", "in_context_open", mapOf("trigger" to trigger, "screen" to screenContext, "task" to taskId, "shot" to (screenshotB64.isNotEmpty())))
        _state.update {
            it.copy(
                inContextReport = InContextReportTarget(
                    trigger = trigger,
                    contextLabel = contextLabel,
                    screenContext = screenContext,
                    taskId = taskId,
                    subTaskId = subTaskId,
                    screenshotBitmap = screenshotBitmap,
                    screenshotB64 = screenshotB64,
                    autoStartVoice = autoStartVoice
                )
            )
        }
    }

    fun dismissInContextReport() {
        val prevPath = _state.value.inContextReport?.videoFilePath.orEmpty()
        if (prevPath.isNotBlank()) {
            runCatching { java.io.File(prevPath).delete() }
        }
        _state.update { it.copy(inContextReport = null) }
    }

    fun submitInContextReport(note: String) {
        val target = _state.value.inContextReport ?: return
        uploadDiagnosticReport(
            note = note,
            trigger = target.trigger,
            screenContext = target.screenContext,
            taskId = target.taskId,
            subTaskId = target.subTaskId,
            screenshotB64 = target.screenshotB64,
            videoFilePath = target.videoFilePath,
            videoDurationSec = target.videoDurationSec
        ) { msg ->
            if (!msg.startsWith("上报失败")) {
                _state.update { it.copy(inContextReport = null) }
            }
        }
    }

    fun uploadDiagnosticReport(
        note: String = "",
        trigger: String = "manual",
        screenContext: String = "",
        taskId: String = "",
        subTaskId: String = "",
        screenshotB64: String = "",
        videoFilePath: String = "",
        videoDurationSec: Int = 0,
        onSaved: (Boolean) -> Unit = {},
        onDone: (String) -> Unit = {}
    ) {
        if (_state.value.uploadingDiag) return onSaved(false)
        val cur = _state.value
        val activeNodeId = cur.remoteNode?.id ?: cur.nodes.firstOrNull { it.status != "offline" }?.id ?: ""
        val effScreen = screenContext.ifBlank { currentScreenContextLabel().first }
        val effTaskId = taskId.ifBlank { cur.activeThread?.taskId ?: cur.selectedDispatchTaskId ?: "" }
        val effSubId = subTaskId.ifBlank { cur.activeThread?.subTaskId ?: "" }
        DiagLogger.log(
            "diag",
            "upload_start",
            mapOf(
                "trigger" to trigger,
                "screen" to effScreen,
                "note_len" to note.length,
                "has_shot" to screenshotB64.isNotEmpty(),
                "has_video" to videoFilePath.isNotEmpty()
            )
        )
        viewModelScope.launch {
            _state.update { it.copy(uploadingDiag = true) }
            val appLogcat = captureAppLogcatTail(220)
            val stateSnap = mapOf(
                "tab" to cur.currentTab.name,
                "screen_context" to effScreen,
                "ws_connected" to cur.wsConnected,
                "remote_node" to (cur.remoteNode?.name ?: ""),
                "active_display" to cur.activeDisplayIndex,
                "displays_count" to cur.remoteDisplays.size,
                "transport" to cur.remoteTransportLabel,
                "using_h264" to cur.remoteUsingH264,
                "fps" to cur.remoteLiveFps,
                "kbps" to cur.remoteLiveKbps,
                "screen" to "${cur.remoteScreenWidth}x${cur.remoteScreenHeight}"
            )
            val payload = mapOf(
                "source" to "android",
                "trigger" to trigger,
                "note" to note.trim(),
                "app_version" to "$currentVerName ($currentVerCode)",
                "device" to DiagLogger.deviceSummary(),
                "node_id" to activeNodeId,
                "screen_context" to effScreen,
                "task_id" to effTaskId,
                "subtask_id" to effSubId,
                "screenshot_b64" to screenshotB64,
                "app_logcat" to appLogcat,
                "recording_duration_sec" to videoDurationSec,
                "state" to stateSnap,
                "events" to DiagLogger.snapshot()
            )
            api.submitDiagnosticReport(payload).onSuccess { resp ->
                val rid = resp["report_id"]?.toString().orEmpty()
                val macOk = resp["daemon_attached"] == true
                val shotOk = resp["has_screenshot"] == true
                var videoOk = false
                var videoErr = ""
                if (videoFilePath.isNotBlank() && rid.isNotBlank()) {
                    val vFile = java.io.File(videoFilePath)
                    if (vFile.exists() && vFile.length() > 128L) {
                        api.uploadDiagnosticVideo(rid, vFile, videoDurationSec)
                            .onSuccess { videoOk = true }
                            .onFailure { videoErr = it.message.orEmpty() }
                        runCatching { vFile.delete() }
                    }
                }
                val extras = buildList {
                    if (videoOk) add("含 ${videoDurationSec}s 录屏")
                    if (shotOk) add("含截图")
                    if (appLogcat.isNotBlank()) add("含 App 日志")
                    if (macOk) add("含 Mac 日志")
                }.joinToString("、")
                val msg = when {
                    videoErr.isNotBlank() -> "日志已上报 ($rid)，但视频上传失败：$videoErr"
                    extras.isNotEmpty() -> "已上报至服务器 ($rid，$extras)"
                    else -> "已上报 ($rid)"
                }
                _state.update { it.copy(uploadingDiag = false, toast = msg) }
                onSaved(rid.isNotBlank())
                onDone(msg)
            }.onFailure { e ->
                onSaved(false)
                val msg = "上报失败：${e.message}"
                _state.update { it.copy(uploadingDiag = false, toast = msg) }
                onDone(msg)
            }
        }
    }

    fun selectProject(project: LocalProjectDto?) {
        projectSelectionVersion++
        _state.update { it.withSelectedProject(project) }
    }

    fun setForceNewSession(enabled: Boolean) {
        _state.update { it.copy(forceNewSession = enabled) }
    }

    private fun VisorUiState.withSelectedProject(project: LocalProjectDto?): VisorUiState {
        val owner = project?.nodeId.orEmpty()
        return copy(
            selectedProject = project,
            selectedNodeIds = if (owner.isBlank()) selectedNodeIds else setOf(owner)
        )
    }

    private fun VisorUiState.applyProjectReply(response: ControllerCommandResponse): VisorUiState {
        if (response.clearProject) return withSelectedProject(null)
        val project = response.selectedProject ?: return this
        val candidates = nodes.dispatchProjects().filter { project.nodeId.isBlank() || it.nodeId == project.nodeId }
        val matched = candidates.firstOrNull { project.id.isNotBlank() && it.id == project.id && it.path == project.path }
            ?: candidates.firstOrNull { project.path.isNotBlank() && it.path == project.path }
            ?: candidates.firstOrNull { project.id.isNotBlank() && it.id == project.id }
        if (matched != null) return withSelectedProject(matched)
        if (project.id.isBlank() && project.path.isBlank() && project.name.isNotBlank()) {
            val namedProject = candidates.firstOrNull { it.name.equals(project.name, ignoreCase = true) }
            if (namedProject != null) return withSelectedProject(namedProject)
        }
        val next = withSelectedProject(project)
        return if (project.nodeId.isBlank()) next.copy(selectedNodeIds = emptySet()) else next
    }

    fun openRelatedAgyConv(nodeId: String, ref: LocalAgentRelationRefDto) {
        if (nodeId.isBlank() || ref.id.isBlank()) return
        val live = _state.value.nodes
            .firstOrNull { it.id == nodeId }
            ?.localAgents
            ?.firstOrNull { it.id == ref.id }
        if (live != null) {
            openAgyConvDetail(nodeId, live)
            return
        }
        val inferredAgent = ref.agent.ifBlank {
            when {
                ref.id.startsWith("codex_") || ref.id.startsWith("cli_codex_") -> "codex"
                ref.id.startsWith("claude_") || ref.id.startsWith("cli_claude_") -> "claude"
                ref.id.startsWith("muse_") || ref.id.startsWith("cli_muse_") -> "muse"
                ref.id.startsWith("omp_") || ref.id.startsWith("cli_omp_") -> "omp"
                else -> "antigravity"
            }
        }
        openAgyConvDetail(
            nodeId,
            LocalAgentTaskDto(
                id = ref.id,
                agent = inferredAgent,
                title = ref.title,
                cleanTitle = ref.title,
                status = ref.status.ifBlank { "idle" },
                stepCount = ref.stepCount,
                updatedAt = ref.updatedAt,
                isBlocked = ref.isBlocked,
                blockedReason = ref.blockedReason,
                relationKind = ref.relationKind,
                delegationTag = ref.delegationTag
            )
        )
    }

    private fun resolveLiveAgyRelations(
        nodeId: String,
        convId: String,
        fallbackParentId: String = "",
        fallbackParentAgent: String = "",
        fallbackParentTitle: String = "",
        existingParent: LocalAgentRelationRefDto? = null,
        existingChildren: List<LocalAgentRelationRefDto> = emptyList()
    ): Pair<LocalAgentRelationRefDto?, List<LocalAgentRelationRefDto>> {
        val nodeAgents = _state.value.nodes.firstOrNull { it.id == nodeId }?.localAgents.orEmpty()
        val byId = nodeAgents.associateBy { it.id }
        val liveSelf = byId[convId]
        val parentId = existingParent?.id.orEmpty()
            .ifBlank { liveSelf?.parentId.orEmpty() }
            .ifBlank { fallbackParentId }
        val parentRef = when {
            existingParent != null && existingParent.id.isNotBlank() -> existingParent
            parentId.isNotBlank() -> {
                val p = byId[parentId]
                LocalAgentRelationRefDto(
                    id = parentId,
                    agent = p?.agent.orEmpty().ifBlank { liveSelf?.parentAgent.orEmpty() }.ifBlank { fallbackParentAgent }.ifBlank { "antigravity" },
                    title = p?.cleanTitle.orEmpty().ifBlank { p?.title.orEmpty() }
                        .ifBlank { liveSelf?.parentTitle.orEmpty() }
                        .ifBlank { fallbackParentTitle },
                    status = p?.status.orEmpty(),
                    updatedAt = p?.updatedAt ?: 0L,
                    stepCount = p?.stepCount ?: 0
                )
            }
            else -> null
        }

        val childMap = linkedMapOf<String, LocalAgentRelationRefDto>()
        for (c in existingChildren) {
            if (c.id.isNotBlank()) childMap[c.id] = c
        }
        for (ag in nodeAgents) {
            if (ag.parentId == convId && ag.id.isNotBlank()) {
                val prev = childMap[ag.id]
                childMap[ag.id] = LocalAgentRelationRefDto(
                    id = ag.id,
                    agent = ag.agent.ifBlank { prev?.agent.orEmpty() },
                    title = ag.cleanTitle.ifBlank { ag.title }.ifBlank { prev?.title.orEmpty() },
                    status = ag.status.ifBlank { prev?.status.orEmpty() },
                    isBlocked = ag.isBlocked || ag.blocked || (prev?.isBlocked == true),
                    blockedReason = ag.blockedReason.ifBlank { prev?.blockedReason.orEmpty() },
                    relationKind = ag.relationKind.ifBlank { prev?.relationKind.orEmpty() },
                    delegationTag = ag.delegationTag.ifBlank { prev?.delegationTag.orEmpty() },
                    updatedAt = maxOf(ag.updatedAt, prev?.updatedAt ?: 0L),
                    stepCount = maxOf(ag.stepCount, prev?.stepCount ?: 0)
                )
            }
        }
        val sortedChildren = childMap.values.sortedWith(
            compareByDescending<LocalAgentRelationRefDto> { it.status == "running" }
                .thenByDescending { it.isBlocked }
                .thenByDescending { it.updatedAt }
        )
        return parentRef to sortedChildren
    }

    fun updateAgyConvStatus(nodeId: String, convId: String, nextStatus: String) {
        if (nodeId.isBlank() || convId.isBlank()) return
        val norm = if (nextStatus.isBlank() || nextStatus.equals("auto", true)) "" else nextStatus.trim().lowercase()
        val liveAg = _state.value.nodes.firstOrNull { it.id == nodeId }?.localAgents?.firstOrNull { it.id == convId }
        val activeDetail = _state.value.activeAgyDetail?.takeIf { it.conversationId == convId }
        val stepCount = activeDetail?.stepCount?.takeIf { it > 0 } ?: liveAg?.stepCount ?: 0
        val updatedAt = activeDetail?.updatedAt?.takeIf { it > 0 } ?: liveAg?.updatedAt ?: 0L
        val prevManual = activeDetail?.manualStatus ?: liveAg?.manualStatus.orEmpty()

        fun applyLocal(targetStatus: String) {
            _state.update { cur ->
                val nextNodes = cur.nodes.map { n ->
                    if (n.id != nodeId) n
                    else n.copy(
                        localAgents = n.localAgents.map { ag ->
                            if (ag.id != convId) ag
                            else ag.copy(
                                manualStatus = targetStatus,
                                blocked = if (targetStatus == "done" || targetStatus == "archived") false else ag.blocked,
                                isBlocked = if (targetStatus == "done" || targetStatus == "archived") false else ag.isBlocked
                            )
                        }
                    )
                }
                val nextDetail = if (cur.activeAgyDetail?.conversationId == convId) {
                    cur.activeAgyDetail.copy(manualStatus = targetStatus)
                } else cur.activeAgyDetail
                cur.copy(nodes = nextNodes, activeAgyDetail = nextDetail)
            }
        }

        applyLocal(norm)
        viewModelScope.launch {
            api.updateAgyConvStatus(nodeId, convId, norm.ifBlank { "auto" }, stepCount, updatedAt)
                .onSuccess {
                    val label = when (norm) {
                        "done" -> "已标记为「已完成」"
                        "attention" -> "已设为「待处理」"
                        "archived" -> "已归档"
                        else -> "已恢复自动跟随状态"
                    }
                    if (norm == "done" || norm == "archived") {
                        _state.update { cur ->
                            cur.copy(blockers = cur.blockers.filterNot { it.nodeId == nodeId && it.conversationId == convId })
                        }
                        if (!maybeAdvanceTriageForCurrent(nodeId = nodeId, convId = convId, doneLabel = label)) {
                            _state.update { it.copy(toast = label) }
                        }
                    } else {
                        _state.update { it.copy(toast = label) }
                    }
                }
                .onFailure { e ->
                    applyLocal(prevManual)
                    _state.update { it.copy(toast = "修改状态失败：${e.message ?: "网络异常"}") }
                }
        }
    }

    fun openAgyConvDetail(nodeId: String, task: LocalAgentTaskDto) {
        openAgyConvDetailInternal(nodeId, task, keepTriage = false)
    }

    private fun openAgyConvDetailInternal(nodeId: String, task: LocalAgentTaskDto, keepTriage: Boolean) {
        agyDetailPollJob?.cancel()
        val (seedParent, seedChildren) = resolveLiveAgyRelations(
            nodeId = nodeId,
            convId = task.id,
            fallbackParentId = task.parentId,
            fallbackParentAgent = task.parentAgent,
            fallbackParentTitle = task.parentTitle
        )
        _state.update {
            it.copy(
                activeThread = if (keepTriage) null else it.activeThread,
                triageQueue = if (keepTriage) it.triageQueue else TriageQueueState(),
                activeAgyNodeId = nodeId,
                loadingAgyDetail = true,
                loadingAgySummary = false,
                agySummaryError = "",
                activeAgyDetail = AgyConvDetailDto(
                    conversationId = task.id,
                    agent = task.agent,
                    title = task.title,
                    cleanTitle = task.cleanTitle,
                    rawTitle = task.rawTitle,
                    project = task.project,
                    projectId = task.projectId,
                    projectPath = task.projectPath,
                    status = task.status,
                    stepCount = task.stepCount,
                    updatedAt = task.updatedAt,
                    pendingQuestions = task.pendingQuestions,
                    parent = seedParent,
                    children = seedChildren,
                    manualStatus = task.manualStatus
                )
            )
        }
        viewModelScope.launch {
            api.getAgyConvDetail(nodeId, task.id).onSuccess { detail ->
                val (mergedParent, mergedChildren) = resolveLiveAgyRelations(
                    nodeId = nodeId,
                    convId = task.id,
                    fallbackParentId = task.parentId,
                    fallbackParentAgent = task.parentAgent,
                    fallbackParentTitle = task.parentTitle,
                    existingParent = detail.parent,
                    existingChildren = detail.children
                )
                val enriched = detail.copy(parent = mergedParent, children = mergedChildren)
                _state.update { cur ->
                    if (cur.activeAgyDetail?.conversationId != task.id) cur
                    else cur.copy(
                        loadingAgyDetail = false,
                        activeAgyDetail = enriched,
                        agyOptimisticTurns = reconcileAgyOptimisticTurns(cur.agyOptimisticTurns, task.id, enriched.turns)
                    )
                }
                // Prefetch executive summary in background so switching to "进度总结" mode is instant
                if (detail.summary == null && !task.id.startsWith("cli_")) {
                    loadAgyConvSummary(nodeId, task.id, force = false)
                }
            }.onFailure { e ->
                _state.update { cur ->
                    if (cur.activeAgyDetail?.conversationId != task.id) cur
                    else cur.copy(
                        loadingAgyDetail = false,
                        activeAgyDetail = cur.activeAgyDetail.copy(error = e.message ?: "读取详情失败")
                    )
                }
            }
        }
        // Real-time background sync while sheet is open: 2.5s while running, 8s when idle
        agyDetailPollJob = viewModelScope.launch {
            while (true) {
                val cur = _state.value.activeAgyDetail
                if (cur == null || cur.conversationId != task.id) break
                val hasOptimistic = !_state.value.agyOptimisticTurns[task.id].isNullOrEmpty()
                val intervalMs = if (cur.status == "running" || hasOptimistic) 2500L else 8000L
                kotlinx.coroutines.delay(intervalMs)
                val stillCur = _state.value.activeAgyDetail
                if (stillCur == null || stillCur.conversationId != task.id) break
                api.getAgyConvDetail(nodeId, task.id).onSuccess { fresh ->
                    val (mergedParent, mergedChildren) = resolveLiveAgyRelations(
                        nodeId = nodeId,
                        convId = task.id,
                        fallbackParentId = task.parentId,
                        fallbackParentAgent = task.parentAgent,
                        fallbackParentTitle = task.parentTitle,
                        existingParent = fresh.parent ?: stillCur.parent,
                        existingChildren = fresh.children.ifEmpty { stillCur.children }
                    )
                    _state.update { stateNow ->
                        val active = stateNow.activeAgyDetail
                        if (active == null || active.conversationId != task.id) {
                            stateNow
                        } else {
                            val mergedDetail = fresh.copy(
                                summary = fresh.summary ?: active.summary,
                                parent = mergedParent,
                                children = mergedChildren
                            )
                            val nextOpt = reconcileAgyOptimisticTurns(stateNow.agyOptimisticTurns, task.id, fresh.turns)
                            // Avoid pointless state churn & Compose recomposition during active scrolling
                            if (mergedDetail == active && nextOpt == stateNow.agyOptimisticTurns) {
                                stateNow
                            } else {
                                stateNow.copy(
                                    activeAgyDetail = mergedDetail,
                                    agyOptimisticTurns = nextOpt
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    private fun reconcileAgyOptimisticTurns(
        currentMap: Map<String, List<AgyConvTurnDto>>,
        convId: String,
        serverTurns: List<AgyConvTurnDto>
    ): Map<String, List<AgyConvTurnDto>> {
        val pending = currentMap[convId] ?: return currentMap
        if (pending.isEmpty()) return currentMap
        val recentServerUserTexts = serverTurns
            .filter { it.role == "user" }
            .takeLast(8)
            .map { it.text.trim() }
            .toSet()
        val remaining = pending.filterNot { opt ->
            val trimmed = opt.text.trim()
            trimmed in recentServerUserTexts ||
                serverTurns.any { it.role == "user" && it.timestamp >= opt.timestamp - 5 && it.text.trim() == trimmed }
        }
        return if (remaining.isEmpty()) currentMap - convId else currentMap + (convId to remaining)
    }

    fun updateAgyDraft(convId: String, text: String) {
        if (convId.isBlank()) return
        _state.update { cur ->
            val next = if (text.isEmpty()) cur.agyDrafts - convId else cur.agyDrafts + (convId to text)
            cur.copy(agyDrafts = next)
        }
    }

    fun clearAgySendError(convId: String) {
        if (convId.isBlank()) return
        _state.update { cur -> cur.copy(agySendErrors = cur.agySendErrors - convId) }
    }

    fun retryAgySend(convId: String) {
        val failed = _state.value.agySendErrors[convId]?.failedContent?.trim().orEmpty()
        if (failed.isBlank()) return
        sendAgyConvMessage(failed)
    }

    fun submitAgyDecision(answers: List<PendingQuestionAnswerDto>, summaryText: String) {
        val cur = _state.value
        val nodeId = cur.activeAgyNodeId
        val detail = cur.activeAgyDetail ?: return
        val convId = detail.conversationId
        if (nodeId.isBlank() || convId.isBlank()) return
        if (cur.agyAnsweringConvIds.contains(convId)) return

        _state.update {
            it.copy(
                agyAnsweringConvIds = it.agyAnsweringConvIds + convId,
                agyAnswerErrors = it.agyAnswerErrors - convId
            )
        }
        viewModelScope.launch {
            api.answerAgyConv(
                nodeId = nodeId,
                convId = convId,
                agent = detail.agent.ifBlank { "antigravity" },
                title = detail.cleanTitle.ifBlank { detail.title },
                projectId = detail.projectId,
                projectName = detail.project,
                workingDir = detail.projectPath,
                questions = detail.pendingQuestions,
                answers = answers,
                summaryText = summaryText
            ).onSuccess { resp ->
                if (resp.delivered) {
                    val doneMsg = resp.message.ifBlank { "已提交决策，任务已恢复执行" }
                    _state.update { st ->
                        val active = st.activeAgyDetail
                        st.copy(
                            agyAnsweringConvIds = st.agyAnsweringConvIds - convId,
                            agyAnswerErrors = st.agyAnswerErrors - convId,
                            blockers = st.blockers.filterNot { it.nodeId == nodeId && it.conversationId == convId },
                            activeAgyDetail = if (active?.conversationId == convId) {
                                active.copy(pendingQuestions = emptyList())
                            } else active
                        )
                    }
                    if (!maybeAdvanceTriageForCurrent(nodeId = nodeId, convId = convId, doneLabel = doneMsg)) {
                        _state.update { it.copy(toast = doneMsg) }
                    }
                    refreshAll()
                } else {
                    _state.update { st ->
                        st.copy(
                            agyAnsweringConvIds = st.agyAnsweringConvIds - convId,
                            agyAnswerErrors = st.agyAnswerErrors + (convId to resp.error.ifBlank { "未能确认桌面端已接收决策，可重试或改用文本追问" })
                        )
                    }
                }
            }.onFailure { e ->
                _state.update { st ->
                    st.copy(
                        agyAnsweringConvIds = st.agyAnsweringConvIds - convId,
                        agyAnswerErrors = st.agyAnswerErrors + (convId to (e.message ?: "提交决策失败，请重试"))
                    )
                }
            }
        }
    }

    fun sendAgyConvMessage(rawContent: String) {
        val clean = rawContent.trim()
        if (clean.isBlank()) return
        markTriagePausedAfterFollowup()
        val cur = _state.value
        val detail = cur.activeAgyDetail ?: return
        val convId = detail.conversationId
        val nodeId = cur.activeAgyNodeId.ifBlank {
            cur.nodes.firstOrNull { it.status != "offline" }?.id.orEmpty()
        }
        if (convId.isBlank()) return
        if (nodeId.isBlank()) {
            _state.update { stateNow ->
                stateNow.copy(
                    agySendErrors = stateNow.agySendErrors + (convId to AgySendError("当前没有在线的电脑节点，请检查设备连接后重试", clean))
                )
            }
            return
        }
        if (cur.agySendingConvIds.contains(convId)) return

        val nowSec = System.currentTimeMillis() / 1000L
        val optimisticTurn = AgyConvTurnDto(
            role = "user",
            text = clean,
            timestamp = nowSec,
            focus = "optimistic_${System.nanoTime()}"
        )
        _state.update { stateNow ->
            val prevPending = stateNow.agyOptimisticTurns[convId].orEmpty()
            stateNow.copy(
                agyDrafts = stateNow.agyDrafts - convId,
                agySendErrors = stateNow.agySendErrors - convId,
                agySendingConvIds = stateNow.agySendingConvIds + convId,
                agyOptimisticTurns = stateNow.agyOptimisticTurns + (convId to (prevPending + optimisticTurn))
            )
        }

        viewModelScope.launch {
            api.sendAgyConvMessage(
                nodeId = nodeId,
                convId = convId,
                content = clean,
                title = detail.title,
                projectId = detail.projectId,
                projectName = detail.project,
                workingDir = detail.projectPath
            ).onSuccess { resp ->
                resp.task?.let { upsertTask(it) }
                _state.update { stateNow ->
                    val active = stateNow.activeAgyDetail
                    val updatedDetail = if (active != null && active.conversationId == convId) {
                        active.copy(status = "running", error = "")
                    } else active
                    stateNow.copy(
                        activeAgyDetail = updatedDetail,
                        agySendingConvIds = stateNow.agySendingConvIds - convId
                    )
                }
                // Pull fresh transcript shortly after dispatch so the real conversation picks up quickly
                kotlinx.coroutines.delay(1200L)
                if (_state.value.activeAgyDetail?.conversationId == convId) {
                    api.getAgyConvDetail(nodeId, convId).onSuccess { fresh ->
                        _state.update { stateNow ->
                            val active = stateNow.activeAgyDetail
                            if (active == null || active.conversationId != convId) stateNow
                            else stateNow.copy(
                                activeAgyDetail = fresh.copy(summary = fresh.summary ?: active.summary),
                                agyOptimisticTurns = reconcileAgyOptimisticTurns(stateNow.agyOptimisticTurns, convId, fresh.turns)
                            )
                        }
                    }
                }
            }.onFailure { e ->
                _state.update { stateNow ->
                    val remaining = stateNow.agyOptimisticTurns[convId].orEmpty()
                        .filterNot { it.focus == optimisticTurn.focus }
                    val nextOpt = if (remaining.isEmpty()) stateNow.agyOptimisticTurns - convId
                    else stateNow.agyOptimisticTurns + (convId to remaining)
                    val curDraft = stateNow.agyDrafts[convId].orEmpty()
                    val nextDrafts = if (curDraft.isBlank()) stateNow.agyDrafts + (convId to clean) else stateNow.agyDrafts
                    stateNow.copy(
                        agyOptimisticTurns = nextOpt,
                        agySendingConvIds = stateNow.agySendingConvIds - convId,
                        agyDrafts = nextDrafts,
                        agySendErrors = stateNow.agySendErrors + (convId to AgySendError(e.message ?: "发送失败，请重试", clean))
                    )
                }
            }
        }
    }

    fun ensureSubTaskLiveLog(subTaskId: String) {
        if (subTaskId.isBlank()) return
        if (!_state.value.liveSubTaskLogs[subTaskId].isNullOrBlank()) return
        viewModelScope.launch {
            api.listRuns(subTaskId).onSuccess { runs ->
                _state.update { cur ->
                    if (!cur.liveSubTaskLogs[subTaskId].isNullOrBlank()) return@update cur
                    val log = cur.subtask(subTaskId)?.currentRun(runs)?.logText.orEmpty()
                    if (log.isBlank()) cur else cur.copy(
                        liveSubTaskLogs = cur.liveSubTaskLogs + (subTaskId to log.takeLast(12000))
                    )
                }
            }
        }
    }

    fun refreshAgyConvSummary(force: Boolean = true) {
        val cur = _state.value
        val nodeId = cur.activeAgyNodeId
        val convId = cur.activeAgyDetail?.conversationId.orEmpty()
        if (nodeId.isBlank() || convId.isBlank() || convId.startsWith("cli_")) return
        loadAgyConvSummary(nodeId, convId, force = force)
    }

    private fun loadAgyConvSummary(nodeId: String, convId: String, force: Boolean) {
        _state.update { it.copy(loadingAgySummary = true, agySummaryError = "") }
        viewModelScope.launch {
            api.summarizeAgyConv(nodeId, convId, force = force).onSuccess { summary ->
                _state.update { cur ->
                    if (cur.activeAgyDetail?.conversationId != convId) cur
                    else cur.copy(
                        loadingAgySummary = false,
                        agySummaryError = "",
                        activeAgyDetail = cur.activeAgyDetail.copy(summary = summary)
                    )
                }
            }.onFailure { e ->
                _state.update { cur ->
                    if (cur.activeAgyDetail?.conversationId != convId) cur
                    else cur.copy(
                        loadingAgySummary = false,
                        agySummaryError = e.message ?: "总结生成失败"
                    )
                }
            }
        }
    }

    fun dismissAgyConvDetail() {
        agyDetailPollJob?.cancel()
        agyDetailPollJob = null
        _state.update {
            it.copy(
                triageQueue = TriageQueueState(),
                activeAgyNodeId = "",
                activeAgyDetail = null,
                loadingAgyDetail = false,
                loadingAgySummary = false,
                agySummaryError = ""
            )
        }
    }

    fun dismissUpdateDialog() {
        _state.update { it.copy(showUpdateDialog = false) }
    }

    fun checkForUpdate(manual: Boolean = true) {
        if (_state.value.checkingUpdate || _state.value.downloadingUpdate) return
        viewModelScope.launch {
            if (manual) {
                _state.update { it.copy(checkingUpdate = true) }
            }
            api.getLatestAndroidRelease().onSuccess { rel ->
                val hasNew = rel.versionCode > currentVerCode && rel.downloadUrl.isNotBlank()
                _state.update {
                    it.copy(
                        checkingUpdate = false,
                        availableUpdate = if (hasNew) rel else null,
                        showUpdateDialog = hasNew,
                        toast = if (manual && !hasNew) "当前已是最新版本 v$currentVerName" else it.toast
                    )
                }
            }.onFailure { e ->
                _state.update {
                    it.copy(
                        checkingUpdate = false,
                        toast = if (manual) "检查更新失败：${e.message}" else it.toast
                    )
                }
            }
        }
    }

    fun downloadAndInstallUpdate(context: Context) {
        val rel = _state.value.availableUpdate ?: return
        if (_state.value.downloadingUpdate) return

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !context.packageManager.canRequestPackageInstalls()) {
            _state.update { it.copy(toast = "请先开启「允许安装未知应用」，返回后再点立即更新") }
            runCatching {
                val intent = Intent(
                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                    Uri.parse("package:${context.packageName}")
                ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                context.startActivity(intent)
            }
            return
        }

        viewModelScope.launch {
            _state.update { it.copy(downloadingUpdate = true, downloadProgress = 0) }
            val dest = java.io.File(context.cacheDir, "updates/visor-v${rel.versionCode}.apk")
            api.downloadFile(rel.downloadUrl, dest) { pct ->
                _state.update { it.copy(downloadProgress = pct) }
            }.onSuccess { apkFile ->
                _state.update { it.copy(downloadingUpdate = false, showUpdateDialog = false) }
                runCatching {
                    val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", apkFile)
                    val intent = Intent(Intent.ACTION_VIEW).apply {
                        setDataAndType(uri, "application/vnd.android.package-archive")
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                    context.startActivity(intent)
                }.onFailure { e ->
                    _state.update { it.copy(toast = "拉起安装器失败：${e.message}") }
                }
            }.onFailure { e ->
                _state.update {
                    it.copy(
                        downloadingUpdate = false,
                        toast = "下载更新失败：${e.message}"
                    )
                }
            }
        }
    }

    fun openVoiceLive() {
        DiagLogger.log("live", "open")
        api.ensureWebSocketConnected()
        _state.update {
            it.copy(
                voiceLiveOpen = true,
                remoteNode = null,
                activeThread = null,
                liveThinking = false
            )
        }
        refreshAll(silent = true)
    }

    fun closeVoiceLive() {
        DiagLogger.log("live", "close")
        _state.update { it.copy(voiceLiveOpen = false, livePendingSpeech = null, liveThinking = false) }
    }

    fun toggleVoiceLiveAutoAnnounce() {
        _state.update { it.copy(voiceLiveAutoAnnounce = !it.voiceLiveAutoAnnounce) }
    }

    fun consumeLiveSpeech() {
        _state.update { it.copy(livePendingSpeech = null) }
    }

    private fun pushLiveAssistantReply(text: String, isProactive: Boolean = false) {
        val clean = text.trim()
        if (clean.isBlank()) return
        val msg = LiveMessage(
            id = "ai_${System.nanoTime()}",
            role = "assistant",
            text = clean,
            isProactive = isProactive
        )
        _state.update { cur ->
            cur.copy(
                liveThinking = false,
                liveMessages = (cur.liveMessages + msg).takeLast(30),
                livePendingSpeech = if (cur.voiceLiveOpen) LiveSpeechEvent(text = clean) else null
            )
        }
    }

    private fun isVoiceReportIntent(text: String): Boolean {
        val l = text.lowercase()
        return listOf(
            "反馈问题", "反馈一个问题", "反馈个问题", "报个问题", "报一个问题", "报告问题",
            "报个bug", "反馈bug", "反馈个bug", "上报问题", "上报日志", "提交日志",
            "提个bug", "我要报错", "报一下问题"
        ).any { l.contains(it) }
    }

    fun sendVoiceLiveUtterance(rawText: String) {
        val spoken = rawText.trim()
        if (spoken.isBlank()) return
        DiagLogger.log("live", "user_utterance", mapOf("len" to spoken.length))

        val userMsg = LiveMessage(id = "u_${System.nanoTime()}", role = "user", text = spoken)
        val recentHistory = _state.value.liveMessages.takeLast(12).map { VoiceTurnDto(role = it.role, text = it.text) }
        _state.update { cur ->
            cur.copy(
                liveThinking = true,
                liveMessages = (cur.liveMessages + userMsg).takeLast(30)
            )
        }

        // Direct voice feedback / log upload inside Live mode!
        if (isVoiceReportIntent(spoken)) {
            uploadDiagnosticReport(note = spoken, trigger = "voice_live") { msg ->
                pushLiveAssistantReply("好的，已将你的语音反馈和刚才的操作日志上报给开发者。$msg")
            }
            return
        }

        val curSnap = _state.value
        val activeProj = curSnap.selectedProject
        val targetNodes = curSnap.selectedNodeIds.toList().ifEmpty {
            listOfNotNull(activeProj?.nodeId?.takeIf { it.isNotBlank() })
        }
        val selectionVersionAtSend = projectSelectionVersion
        viewModelScope.launch {
            api.sendControllerCommand(
                ControllerCommandRequest(
                    command = spoken,
                    preferredTool = "auto",
                    preferredExecutor = "auto",
                    targetNodeIds = targetNodes,
                    projectId = activeProj?.id.orEmpty(),
                    projectName = activeProj?.name.orEmpty(),
                    workingDir = activeProj?.path.orEmpty(),
                    requiresConfirm = false,
                    voiceMode = true,
                    history = recentHistory,
                    forceNewSession = curSnap.forceNewSession
                )
            ).onSuccess { resp ->
                val created = resp.task
                val canApplyProjectReply = projectSelectionVersion == selectionVersionAtSend
                val projectReplySkipped = !canApplyProjectReply && (resp.clearProject || resp.selectedProject != null)
                val replyText = if (projectReplySkipped) {
                    "已保留手动设置的项目和节点。"
                } else {
                    resp.speechText.ifBlank { resp.explanation.ifBlank { "未收到主控处理结果，请重试。" } }
                }
                _state.update { cur ->
                    val nextTasks = if (created != null) {
                        listOf(created) + cur.tasks.filterNot { it.id == created.id }
                    } else cur.tasks
                    val next = if (canApplyProjectReply) cur.applyProjectReply(resp) else cur
                    next.copy(
                        tasks = nextTasks,
                        lastPlannerNote = if (projectReplySkipped) replyText else resp.explanation.ifBlank { replyText }
                    )
                }
                pushLiveAssistantReply(replyText, isProactive = false)
                if (resp.action in setOf("confirm_task", "cancel_task", "review_subtask", "retry_failed", "decide_approval", "create_todo")) {
                    refreshAll(silent = true)
                }
            }.onFailure { e ->
                DiagLogger.log("live", "cmd_err", mapOf("err" to e.message))
                pushLiveAssistantReply("刚才执行遇到一点问题：${e.message ?: "网络异常"}，你可以再试一次。")
            }
        }
    }

    fun selectTab(tab: MainTab) {
        if (_state.value.remoteNode != null) {
            stopRemoteStream()
        }
        val alreadyLoaded = _state.value.nodes.isNotEmpty() || _state.value.tasks.isNotEmpty()
        _state.update { it.copy(currentTab = tab, activeThread = null, remoteNode = null) }
        when (tab) {
            MainTab.DISPATCH, MainTab.TODOS, MainTab.NODES -> refreshAll(silent = alreadyLoaded)
            MainTab.PROJECTS -> refreshProjectsOverview(silent = _state.value.projectsOverview != null)
            MainTab.STATS -> loadUsageStats(refresh = false)
            MainTab.ASSISTANT -> loadCompanionWorkspace(
                role = CompanionRole.ASSISTANT,
                silent = _state.value.assistantState.sessionsLoaded
            )
            MainTab.MENTOR -> loadCompanionWorkspace(
                role = CompanionRole.MENTOR,
                silent = _state.value.mentorState.sessionsLoaded
            )
            MainTab.ME -> Unit
        }
    }

    fun clearToast() {
        _state.update { it.copy(toast = null) }
    }

    private var usageStatsJob: kotlinx.coroutines.Job? = null
    private var usageStatsSeq: Long = 0L

    fun selectOmpModel(model: String) {
        _state.update { it.copy(selectedOmpModel = model.trim()) }
    }

    fun selectUsageRange(range: String) {
        val norm = if (range in listOf("today", "yesterday", "3d", "7d", "30d", "60d", "all")) range else "7d"
        _state.update { it.copy(usageRange = norm, usagePrevRange = norm) }
        loadUsageStats(refresh = false)
    }

    fun selectUsageCustomRange(startDate: String, endDate: String) {
        val s0 = startDate.trim()
        val e0 = endDate.trim()
        if (s0.isBlank() && e0.isBlank()) return
        var s = s0.ifBlank { e0 }
        var e = e0.ifBlank { s0 }
        if (s > e) {
            val tmp = s; s = e; e = tmp
        }
        _state.update { cur ->
            cur.copy(
                usagePrevRange = if (cur.usageRange != "custom") cur.usageRange else cur.usagePrevRange,
                usageRange = "custom",
                usageStartDate = s,
                usageEndDate = e
            )
        }
        loadUsageStats(refresh = false)
    }

    fun drillUsageDate(ymd: String) {
        val clean = ymd.trim()
        if (clean.length != 10) return
        val cur = _state.value
        if (cur.usageRange == "custom" && cur.usageStartDate == clean && cur.usageEndDate == clean) {
            selectUsageRange(cur.usagePrevRange.ifBlank { "7d" })
        } else {
            selectUsageCustomRange(clean, clean)
        }
    }

    fun selectUsageAgentFilter(agent: String) {
        val next = agent.trim().lowercase()
        _state.update { it.copy(usageFilterAgent = next) }
        loadUsageStats(refresh = false)
    }

    fun toggleUsageAgentFilter(agent: String) {
        val norm = agent.trim().lowercase()
        if (norm.isBlank()) return
        val next = if (_state.value.usageFilterAgent == norm) "" else norm
        selectUsageAgentFilter(next)
    }

    fun selectUsageModelFilter(model: String) {
        _state.update { it.copy(usageFilterModel = model.trim()) }
        loadUsageStats(refresh = false)
    }

    fun toggleUsageModelFilter(model: String) {
        val norm = model.trim()
        if (norm.isBlank()) return
        val next = if (_state.value.usageFilterModel == norm) "" else norm
        selectUsageModelFilter(next)
    }

    fun selectUsageProjectFilter(project: String) {
        _state.update { it.copy(usageFilterProject = project.trim()) }
        loadUsageStats(refresh = false)
    }

    fun toggleUsageProjectFilter(project: String) {
        val norm = project.trim()
        if (norm.isBlank()) return
        val next = if (_state.value.usageFilterProject == norm) "" else norm
        selectUsageProjectFilter(next)
    }

    fun resetUsageFilters() {
        _state.update {
            it.copy(
                usageFilterAgent = "",
                usageFilterModel = "",
                usageFilterProject = ""
            )
        }
        loadUsageStats(refresh = false)
    }

    fun toggleUsageCurrency() {
        _state.update { it.copy(usageCurrencyCny = !it.usageCurrencyCny) }
    }

    fun toggleUsageTokenMode() {
        _state.update { it.copy(usageNetTokenMode = !it.usageNetTokenMode) }
    }

    fun loadUsageStats(refresh: Boolean = false) {
        val snap = _state.value
        usageStatsJob?.cancel()
        val seq = ++usageStatsSeq
        _state.update { it.copy(usageStatsLoading = true, usageStatsError = "") }
        usageStatsJob = viewModelScope.launch {
            api.getUsageStats(
                range = snap.usageRange,
                startDate = snap.usageStartDate,
                endDate = snap.usageEndDate,
                agent = snap.usageFilterAgent,
                model = snap.usageFilterModel,
                project = snap.usageFilterProject,
                refresh = refresh
            )
                .onSuccess { dto ->
                    if (seq != usageStatsSeq) return@onSuccess
                    _state.update {
                        it.copy(
                            usageStats = dto,
                            usageStatsLoading = false,
                            usageStatsError = ""
                        )
                    }
                }
                .onFailure { err ->
                    if (seq != usageStatsSeq) return@onFailure
                    _state.update {
                        it.copy(
                            usageStatsLoading = false,
                            usageStatsError = err.message ?: "加载统计失败"
                        )
                    }
                }
        }
    }

    private val queueJobs = mutableMapOf<String, kotlinx.coroutines.Job>()

    fun cancelFollowUp(key: String) {
        queueJobs.remove(key)?.cancel()
        _state.update { it.copy(queuedFollowUps = it.queuedFollowUps - key) }
    }

    fun saveConnection(newUrl: String, newApiKey: String, newSocks5: String) {
        val cleaned = newUrl.trim().trimEnd('/')
        if (cleaned.isBlank()) return
        queueJobs.keys.toList().forEach(::cancelFollowUp)
        askSession = ""
        askProject = null
        if (prefs.serverUrl != cleaned || prefs.apiKey != newApiKey.trim()) {
            drafts.main.invalidate()
            drafts = ComposerDrafts()
        }
        prefs.serverUrl = cleaned
        prefs.apiKey = newApiKey.trim()
        prefs.socks5Proxy = newSocks5.trim()
        api.updateConnection(cleaned, prefs.apiKey, prefs.socks5Proxy)
        _state.update {
            it.copy(
                serverUrl = cleaned,
                homeReceipts = emptyList(),
                taskNotice = null, taskActionErrors = emptyMap(),
                apiKey = prefs.apiKey,
                socks5Proxy = prefs.socks5Proxy,
                sendingCommand = false,
                assistantState = CompanionPaneState(role = CompanionRole.ASSISTANT),
                mentorState = CompanionPaneState(role = CompanionRole.MENTOR),
                toast = "已保存连接配置，正在重连..."
            )
        }
        connectAndRefresh()
        if (_state.value.currentTab == MainTab.MENTOR) {
            loadCompanionWorkspace(CompanionRole.MENTOR)
        } else if (_state.value.currentTab == MainTab.ASSISTANT) {
            loadCompanionWorkspace(CompanionRole.ASSISTANT)
        }
    }

    fun connectAndRefresh() {
        api.connectWebSocket(
            onStateChanged = { connected ->
                _state.update { it.copy(wsConnected = connected) }
                if (connected && _state.value.remoteNode != null) {
                    if (remoteStreamWanted) {
                        startRemoteStream(lastStreamFps, lastStreamQuality, lastStreamMaxWidth)
                    } else {
                        requestRemoteScreen(forceFull = true)
                    }
                }
            },
            onEvent = { env -> handleWsEvent(env) }
        )
        refreshAll()
    }

    fun refreshAll(silent: Boolean = false) {
        api.ensureWebSocketConnected()
        viewModelScope.launch {
            if (!silent) {
                _state.update { it.copy(loading = true) }
            }
            val (nodesRes, tasksRes, brainRes, aprRes, policyRes, blockersRes, notifyRes) = coroutineScope {
                val n = async { api.listNodes() }
                val t = async { api.listTasks() }
                val b = async { api.getBrainSettings() }
                val a = async { api.listApprovals("pending") }
                val p = async { api.getScreenshotPolicy() }
                val blk = async { api.listBlockers() }
                val notif = async { api.getNotificationSettings() }
                Septet(n.await(), t.await(), b.await(), a.await(), p.await(), blk.await(), notif.await())
            }
            _state.update { cur ->
                val nodes = nodesRes.getOrElse { cur.nodes }
                val tasks = tasksRes.getOrElse { cur.tasks }
                val agentTasks = tasks.filter { it.kind != "manual" }
                val selectedId = cur.selectedDispatchTaskId?.takeIf { id -> agentTasks.any { it.id == id } }
                    ?: agentTasks.firstOrNull()?.id
                val updatedRemote = cur.remoteNode?.let { rn -> nodes.firstOrNull { it.id == rn.id } ?: rn }
                cur.withTaskUpdates(tasks).copy(
                    loading = false,
                    nodes = nodes,
                    pendingApprovals = aprRes.getOrElse { cur.pendingApprovals },
                    blockers = blockersRes.getOrElse { cur.blockers },
                    notificationSettings = notifyRes.getOrElse { cur.notificationSettings },
                    brainSettings = brainRes.getOrElse { cur.brainSettings },
                    screenshotPolicy = policyRes.getOrElse { cur.screenshotPolicy },
                    selectedDispatchTaskId = selectedId,
                    remoteNode = updatedRemote,
                    toast = nodesRes.exceptionOrNull()?.message ?: tasksRes.exceptionOrNull()?.message ?: cur.toast
                )
            }
            if (_state.value.projectsHubOpen) {
                refreshProjectsOverview(silent = true)
                val pk = _state.value.activeProjectKey
                if (pk.isNotBlank()) {
                    loadProjectDetail(pk, silent = true)
                }
            }
        }
    }

    fun openProjectsHub() {
        _state.update { it.copy(projectsHubOpen = true) }
        refreshProjectsOverview(silent = _state.value.projectsOverview != null)
    }

    fun closeProjectsHub() {
        _state.update {
            it.copy(
                projectsHubOpen = false,
                activeProjectKey = "",
                activeProjectDetail = null
            )
        }
    }

    fun refreshProjectsOverview(silent: Boolean = false) {
        viewModelScope.launch {
            if (!silent) {
                _state.update { it.copy(loadingProjects = true) }
            }
            api.getProjectsOverview().onSuccess { ov ->
                _state.update { it.copy(projectsOverview = ov, loadingProjects = false) }
            }.onFailure { e ->
                _state.update {
                    it.copy(
                        loadingProjects = false,
                        toast = if (!silent) (e.message ?: "加载项目大盘失败") else it.toast
                    )
                }
            }
        }
    }

    fun openProjectDetail(key: String) {
        if (key.isBlank()) return
        _state.update {
            it.copy(
                projectsHubOpen = true,
                activeProjectKey = key,
                activeProjectDetail = it.activeProjectDetail?.takeIf { detail -> detail.project.key == key },
                loadingProjectDetail = true,
                lastProjectDispatchReceipt = if (it.lastProjectDispatchReceipt?.projectKey == key) it.lastProjectDispatchReceipt else null
            )
        }
        loadProjectDetail(key, silent = false)
    }

    fun closeProjectDetail() {
        _state.update {
            it.copy(
                projectsHubOpen = it.currentTab != MainTab.PROJECTS,
                activeProjectKey = "",
                activeProjectDetail = null,
                loadingProjectDetail = false,
                lastProjectDispatchReceipt = null
            )
        }
        refreshProjectsOverview(silent = true)
    }

    fun clearProjectDispatchReceipt() {
        _state.update { it.copy(lastProjectDispatchReceipt = null) }
    }

    private var projectUpdateJob: kotlinx.coroutines.Job? = null

    private fun scheduleProjectUpdate(taskId: String, task: TaskDto? = null) {
        val state = _state.value
        val key = state.activeProjectKey
        val detail = state.activeProjectDetail
        if (key.isEmpty()) {
            if (state.currentTab != MainTab.PROJECTS && !state.projectsHubOpen) return
        } else if (detail != null && detail.tasks.none { it.id == taskId } && detail.todos.none { it.id == taskId } &&
            task?.kind != "manual" && (task == null ||
                (task.projectId.isBlank() || task.projectId != detail.project.projectId) &&
                (task.projectPath.isBlank() || task.projectPath != detail.project.path) &&
                (task.projectName.isBlank() || task.projectName != detail.project.name))) return
        if (projectUpdateJob?.isActive == true) return
        projectUpdateJob = viewModelScope.launch {
            kotlinx.coroutines.delay(450)
            val current = _state.value
            if (current.activeProjectKey.isNotBlank()) loadProjectDetail(current.activeProjectKey, silent = true)
            else if (current.currentTab == MainTab.PROJECTS || current.projectsHubOpen) refreshProjectsOverview(silent = true)
        }
    }

    private var projectDetailRequest = 0L

    fun loadProjectDetail(key: String, silent: Boolean = false) {
        if (key.isBlank() || _state.value.activeProjectKey != key) return
        val request = ++projectDetailRequest
        viewModelScope.launch {
            if (!silent) _state.update { it.copy(loadingProjectDetail = true) }
            api.getProjectDetail(key).onSuccess { detail ->
                _state.update { cur ->
                    if (request != projectDetailRequest || cur.activeProjectKey != key) cur
                    else cur.copy(
                        activeProjectKey = detail.project.key.ifBlank { key },
                        activeProjectDetail = detail,
                        loadingProjectDetail = false
                    )
                }
            }.onFailure { e ->
                _state.update {
                    if (request != projectDetailRequest || it.activeProjectKey != key) it else it.copy(
                        loadingProjectDetail = false,
                        toast = if (!silent) (e.message ?: "加载项目详情失败") else it.toast
                    )
                }
            }
        }
    }

    fun jumpToProjectComposer(project: ProjectOverviewItemDto) {
        val nodes = _state.value.nodes
        val nodeId = project.dispatchTargetIds(nodes).firstOrNull().orEmpty()
        val nodeName = nodes.firstOrNull { it.id == nodeId }?.name.orEmpty().ifBlank { nodeId }
        val localProj = LocalProjectDto(
            id = project.projectId,
            name = project.name,
            path = project.path,
            source = project.source.ifBlank { "antigravity" },
            nodeId = nodeId,
            nodeName = nodeName
        )
        selectProject(localProj)
        _state.update {
            it.copy(
                projectsHubOpen = false,
                activeProjectKey = "",
                activeProjectDetail = null,
                currentTab = MainTab.DISPATCH,
                toast = "已锁定项目「${project.name}」，直接输入指令即可派发"
            )
        }
    }

    fun addTodoInProject(project: ProjectOverviewItemDto, title: String, complete: (Boolean) -> Unit) {
        val clean = title.trim()
        if (clean.isBlank()) return complete(false)
        viewModelScope.launch {
            api.createTask(
                CreateTaskRequest(
                    title = clean,
                    kind = "manual",
                    projectId = project.projectId,
                    projectName = project.name,
                    projectPath = project.path,
                    workingDir = project.path,
                    sourceLabel = "灵镜 · 手机端"
                )
            ).onSuccess { created ->
                complete(true)
                val rn = _state.value.activeProjectDetail?.takeIf { it.project.key == project.key }?.todoRunner
                val watching = rn != null && rn.status in setOf("watching", "running")
                _state.update { cur ->
                    val nextTasks = listOf(created) + cur.tasks.filterNot { it.id == created.id }
                    cur.copy(
                        tasks = nextTasks,
                        toast = if (watching) "已添加项目待办，持续执行队列将自动接力" else "已记下项目「${project.name}」待办"
                    )
                }
                if (project.key.isNotBlank()) loadProjectDetail(project.key, silent = true)
                refreshProjectsOverview(silent = true)
            }.onFailure { e ->
                complete(false)
                _state.update { it.copy(toast = "添加待办失败：${e.message}") }
            }
        }
    }

    fun startProjectTodoRunner(project: ProjectOverviewItemDto, agentTool: String = "auto") {
        viewModelScope.launch {
            api.startProjectTodoRunner(
                projectKey = project.key,
                projectId = project.projectId,
                projectName = project.name,
                projectPath = project.path,
                agentTool = agentTool
            ).onSuccess { runner ->
                _state.update { it.copy(toast = runner?.lastMessage?.ifBlank { "已开启项目待办持续执行" } ?: "已开启项目待办持续执行") }
                if (project.key.isNotBlank()) loadProjectDetail(project.key, silent = true)
                refreshProjectsOverview(silent = true)
                refreshAll(silent = true)
            }.onFailure { e ->
                _state.update { it.copy(toast = "开启持续执行失败：${e.message}") }
            }
        }
    }

    fun stopProjectTodoRunner(project: ProjectOverviewItemDto, cancelCurrent: Boolean = false) {
        viewModelScope.launch {
            api.stopProjectTodoRunner(
                projectKey = project.key,
                projectId = project.projectId,
                projectName = project.name,
                projectPath = project.path,
                cancelCurrent = cancelCurrent
            ).onSuccess {
                _state.update { it.copy(toast = "已停止项目待办持续执行") }
                if (project.key.isNotBlank()) loadProjectDetail(project.key, silent = true)
                refreshProjectsOverview(silent = true)
                refreshAll(silent = true)
            }.onFailure { e ->
                _state.update { it.copy(toast = "停止失败：${e.message}") }
            }
        }
    }

    fun updateTodoProject(
        taskId: String,
        projectId: String = "",
        projectName: String = "",
        projectPath: String = "",
        clearProject: Boolean = false
    ) {
        viewModelScope.launch {
            api.updateManualTaskProject(taskId, projectId, projectName, projectPath, clearProject)
                .onSuccess { updated ->
                    upsertTask(updated)
                    _state.update {
                        it.copy(
                            toast = if (updated.projectName.isNotBlank()) "已归入项目「${updated.projectName}」"
                            else "已改为无项目（个人待办）"
                        )
                    }
                    val activeKey = _state.value.activeProjectKey
                    if (activeKey.isNotBlank()) loadProjectDetail(activeKey, silent = true)
                    refreshProjectsOverview(silent = true)
                }.onFailure { e ->
                    _state.update { it.copy(toast = "更新项目归属失败：${e.message}") }
                }
        }
    }

    fun executeTodo(taskId: String, agentTool: String = "auto") {
        viewModelScope.launch {
            api.executeTodo(taskId, agentTool).onSuccess { resp ->
                val created = resp.task
                val updatedTodo = resp.todo
                _state.update { cur ->
                    var next = cur.tasks
                    if (updatedTodo != null) {
                        next = next.map { if (it.id == updatedTodo.id) updatedTodo else it }
                    }
                    if (created != null) {
                        next = listOf(created) + next.filterNot { it.id == created.id }
                    }
                    cur.copy(
                        tasks = next,
                        toast = if (created != null) "已派发执行「${created.cleanTitle.ifBlank { created.title }}」" else "已开始执行待办"
                    )
                }
                val activeKey = _state.value.activeProjectKey
                if (activeKey.isNotBlank()) loadProjectDetail(activeKey, silent = true)
                refreshProjectsOverview(silent = true)
            }.onFailure { e ->
                _state.update { it.copy(toast = "派发执行失败：${e.message}") }
            }
        }
    }

    fun openTaskById(taskId: String) {
        if (taskId.isBlank()) return
        val existing = _state.value.tasks.firstOrNull { it.id == taskId }
            ?: _state.value.activeProjectDetail?.tasks?.firstOrNull { it.id == taskId }
        val sub0 = existing?.subtasks?.firstOrNull()
        if (existing != null && sub0 != null) {
            openThread(
                ThreadTarget(
                    nodeId = sub0.nodeId,
                    nodeName = sub0.nodeName.ifBlank { sub0.nodeId },
                    roleTag = sub0.nodeRoleTag.ifBlank { "技术" },
                    taskId = existing.id,
                    subTaskId = sub0.id
                )
            )
            return
        }
        viewModelScope.launch {
            api.getTask(taskId).onSuccess { fetched ->
                upsertTask(fetched)
                val sub = fetched.subtasks.firstOrNull()
                if (sub != null) {
                    openThread(
                        ThreadTarget(
                            nodeId = sub.nodeId,
                            nodeName = sub.nodeName.ifBlank { sub.nodeId },
                            roleTag = sub.nodeRoleTag.ifBlank { "技术" },
                            taskId = fetched.id,
                            subTaskId = sub.id
                        )
                    )
                } else {
                    selectDispatchTask(fetched.id)
                }
            }.onFailure { e ->
                _state.update { it.copy(toast = "无法打开执行任务：${e.message}") }
            }
        }
    }

    fun dispatchInProject(
        project: ProjectOverviewItemDto,
        command: String,
        preferredTool: String = "auto",
        preferredExecutor: String = "auto",
        attachmentIds: List<String> = emptyList(),
        forceNewSession: Boolean,
        complete: (Boolean) -> Unit
    ) {
        val clean = command.trim()
        if ((clean.isBlank() && attachmentIds.isEmpty()) ||
            _state.value.activeProjectDetail?.project?.key != project.key) return complete(false)
        val curSnap = _state.value
        val targetNodeIds = project.dispatchTargetIds(curSnap.nodes)
        viewModelScope.launch {
            api.sendControllerCommand(
                ControllerCommandRequest(
                    command = clean,
                    preferredTool = preferredTool,
                    preferredExecutor = preferredExecutor,
                    targetNodeIds = targetNodeIds,
                    projectId = project.projectId,
                    projectName = project.name,
                    workingDir = project.path,
                    attachmentIds = attachmentIds,
                    directDispatch = true,
                    requiresConfirm = false,
                    forceNewSession = forceNewSession
                )
            ).onSuccess { resp ->
                val created = resp.task?.takeIf { it.id.isNotBlank() }
                complete(created != null)
                val sub = created?.subtasks.orEmpty().singleOrNull()
                val receipt = if (created != null) {
                    val matchedNode = sub?.let { first -> _state.value.nodes.firstOrNull { it.id == first.nodeId } }
                    val count = created.subtasks.map { it.nodeId }.distinct().size
                    val nodeLabel = if (count > 1) "$count 台电脑" else matchedNode?.name.orEmpty().ifBlank { sub?.nodeName.orEmpty() }.ifBlank { sub?.nodeId.orEmpty() }
                    val workDir = sub?.workingDir.orEmpty().ifBlank { created.projectPath }.ifBlank { project.path }
                    val projLabel = created.projectName.ifBlank { sub?.projectName.orEmpty() }.ifBlank { project.name }
                    val reuse = sub?.sessionReuse ?: resp.sessionReuse
                    val sessionLbl = reuse?.label.orEmpty().ifBlank {
                        when {
                            reuse?.reused == true -> "复用会话"
                            reuse?.forcedNew == true || forceNewSession -> "新建会话"
                            else -> ""
                        }
                    }
                    ProjectDispatchReceipt(
                        projectKey = project.key,
                        taskId = created.id,
                        subTaskId = sub?.id.orEmpty(),
                        nodeId = sub?.nodeId.orEmpty(),
                        nodeName = nodeLabel,
                        title = created.cleanTitle.ifBlank { created.title }.ifBlank { clean.take(40) },
                        projectName = projLabel,
                        workingDir = workDir,
                        agentTool = sub?.agentTool.orEmpty().ifBlank { created.agentTool }.ifBlank { preferredTool },
                        sessionLabel = if (sub == null) "" else sessionLbl,
                        blockedOrError = resp.dispatchErrors.values.firstOrNull().orEmpty()
                    )
                } else null
                _state.update { cur ->
                    val nextTasks = if (created != null) {
                        listOf(created) + cur.tasks.filterNot { it.id == created.id }
                    } else cur.tasks
                    cur.copy(
                        tasks = nextTasks,
                        lastProjectDispatchReceipt = if (cur.activeProjectKey == project.key) receipt else cur.lastProjectDispatchReceipt,
                        toast = if (created == null) resp.explanation.ifBlank { "未确认创建任务，已保留草稿" }
                            else resp.dispatchReceipt(cur.nodes)
                    )
                }
                if (project.key.isNotBlank()) {
                    loadProjectDetail(project.key, silent = true)
                }
                refreshProjectsOverview(silent = true)
                refreshAll(silent = true)
            }.onFailure { e ->
                complete(false)
                _state.update { it.copy(toast = e.message ?: "发送失败，已保留草稿") }
            }
        }
    }

    private fun ControllerCommandResponse.dispatchReceipt(nodes: List<NodeDto>): String {
        val created = task ?: return explanation.ifBlank { "未生成任务，请重试" }
        val title = created.cleanTitle.ifBlank { created.title }.ifBlank { "新任务" }
        if (created.kind == "manual") return "已记下待办「$title」"

        val sub = created.subtasks.orEmpty().firstOrNull()
        val node = sub?.let { first -> nodes.firstOrNull { it.id == first.nodeId } }
        val targetCount = created.subtasks.orEmpty().map { it.nodeId }.distinct().size
        val nodeLabel = if (targetCount > 1) "$targetCount 台电脑"
            else node?.name.orEmpty().ifBlank { sub?.nodeName.orEmpty() }.ifBlank { sub?.nodeId.orEmpty() }
        val workDir = sub?.workingDir.orEmpty().ifBlank { created.projectPath }
        val dirName = workDir.trimEnd('/', '\\').substringAfterLast('/').substringAfterLast('\\')
        val projectLabel = if (workDir.isNotBlank() && created.projectPath.isNotBlank() && workDir != created.projectPath) {
            dirName
        } else {
            created.projectName.ifBlank { dirName }
        }
        val reuse = sub?.sessionReuse ?: sessionReuse
        val sessionTag = reuse?.label.orEmpty().ifBlank {
            when {
                reuse?.reused == true -> "复用会话"
                reuse?.forcedNew == true -> "新建会话"
                else -> ""
            }
        }
        val destination = listOf(nodeLabel, projectLabel, if (created.status == "queued" || targetCount > 1) "" else sessionTag).filter { it.isNotBlank() }.joinToString(" · ")
        val status = when {
            created.status == "pending_confirm" -> "已创建待核对任务"
            created.status == "queued" && created.subtasks.orEmpty().size == 1 && node?.status == "offline" ->
                "已排队，电脑上线后执行"
            created.blocked || dispatchErrors.orEmpty().isNotEmpty() -> "已创建待派发任务"
            created.status == "queued" -> "已排队"
            else -> "已发布"
        }
        return if (destination.isBlank()) "$status「$title」" else "$status「$title」→ $destination"
    }

    private data class Septet<A, B, C, D, E, F, G>(
        val a: A,
        val b: B,
        val c: C,
        val d: D,
        val e: E,
        val f: F,
        val g: G
    )

    fun refreshBlockers() {
        viewModelScope.launch {
            api.listBlockers().onSuccess { list ->
                _state.update { it.copy(blockers = list) }
            }
        }
    }

    fun resolveBlocker(blockerId: String, note: String = "") {
        if (blockerId.isBlank()) return
        _state.update { it.copy(resolvingBlockerIds = it.resolvingBlockerIds + blockerId) }
        viewModelScope.launch {
            api.resolveBlocker(blockerId, note)
                .onSuccess {
                    _state.update { cur ->
                        cur.copy(
                            blockers = cur.blockers.filterNot { it.id == blockerId },
                            resolvingBlockerIds = cur.resolvingBlockerIds - blockerId
                        )
                    }
                    if (!maybeAdvanceTriageForCurrent(blockerId = blockerId, doneLabel = "已标记为已处理")) {
                        _state.update { it.copy(toast = "已标记为已处理") }
                    }
                    refreshAll(silent = true)
                }
                .onFailure { err ->
                    _state.update { cur ->
                        cur.copy(
                            resolvingBlockerIds = cur.resolvingBlockerIds - blockerId,
                            toast = "标记失败：${err.message}"
                        )
                    }
                }
        }
    }

    fun currentTriageItems(st: VisorUiState = _state.value): List<AttentionTriageItem> =
        buildAttentionTriageItems(
            blockers = st.blockers,
            pendingApprovals = st.pendingApprovals,
            tasks = st.tasks,
            nodes = st.nodes
        )

    private fun liveRemainingTriageItems(st: VisorUiState = _state.value): List<AttentionTriageItem> {
        val q = st.triageQueue
        val live = currentTriageItems(st)
        val byUid = live.associateBy { it.uid }
        val result = ArrayList<AttentionTriageItem>()
        val seen = HashSet<String>()
        for (uid in q.uids) {
            if (uid in q.handledUids || !seen.add(uid)) continue
            byUid[uid]?.let { result.add(it) }
        }
        for (item in live) {
            if (item.uid in q.handledUids || !seen.add(item.uid)) continue
            result.add(item)
        }
        return result
    }

    fun startTriageQueue(startUid: String? = null) {
        val items = currentTriageItems()
        if (items.isEmpty()) {
            _state.update { it.copy(toast = "当前没有待处理项") }
            return
        }
        val uids = items.map { it.uid }
        val targetUid = if (!startUid.isNullOrBlank() && startUid in uids) startUid else uids.first()
        val targetItem = items.firstOrNull { it.uid == targetUid } ?: items.first()
        _state.update {
            it.copy(
                triageQueue = TriageQueueState(
                    active = true,
                    uids = uids,
                    currentUid = targetItem.uid,
                    handledUids = emptySet(),
                    pausedAfterFollowup = false,
                    total = uids.size
                )
            )
        }
        openTriageItem(targetItem, keepTriage = true)
    }

    fun openTriageItem(item: AttentionTriageItem, keepTriage: Boolean = false) {
        if (!keepTriage) {
            startTriageQueue(item.uid)
            return
        }
        val cur = _state.value
        if (item.source == "local_agent" || (item.taskId.isBlank() && item.conversationId.isNotBlank())) {
            val node = cur.nodes.firstOrNull { it.id == item.nodeId }
            val liveAg = node?.localAgents?.firstOrNull { it.id == item.conversationId }
            if (node != null && liveAg != null) {
                openAgyConvDetailInternal(node.id, liveAg, keepTriage = true)
                return
            }
            if (item.nodeId.isNotBlank() && item.conversationId.isNotBlank()) {
                openAgyConvDetailInternal(
                    item.nodeId,
                    LocalAgentTaskDto(
                        id = item.conversationId,
                        agent = item.agentTool.ifBlank { "antigravity" },
                        title = item.title,
                        project = item.projectName.takeIf { it != "未归类项目" }.orEmpty(),
                        projectPath = item.projectPath,
                        summary = item.reason,
                        status = item.status.ifBlank { "running" },
                        updatedAt = item.sinceUnix
                    ),
                    keepTriage = true
                )
                return
            }
        }
        val task = cur.tasks.firstOrNull { it.id == item.taskId }
        val sub = task?.subtasks?.firstOrNull { it.id == item.subTaskId } ?: task?.subtasks?.firstOrNull()
        val nodeId = item.nodeId.ifBlank { sub?.nodeId.orEmpty() }.ifBlank { cur.nodes.firstOrNull()?.id.orEmpty() }
        val nodeObj = cur.nodes.firstOrNull { it.id == nodeId }
        val nodeName = item.nodeName.ifBlank { sub?.nodeName.orEmpty() }.ifBlank { nodeObj?.name ?: "Mac" }
        val roleTag = sub?.nodeRoleTag.orEmpty().ifBlank { nodeObj?.roleTag ?: "技术" }
        if (nodeId.isNotBlank() && (item.taskId.isNotBlank() || item.subTaskId.isNotBlank())) {
            openThreadInternal(
                ThreadTarget(
                    nodeId = nodeId,
                    nodeName = nodeName,
                    roleTag = roleTag,
                    taskId = item.taskId.ifBlank { task?.id.orEmpty() },
                    subTaskId = item.subTaskId.ifBlank { sub?.id.orEmpty() }
                ),
                keepTriage = true
            )
            return
        }
        _state.update { it.copy(toast = "未找到对应会话，请刷新后重试") }
    }

    fun stepTriageQueue(delta: Int) {
        val st = _state.value
        val q = st.triageQueue
        if (!q.active) return
        val remaining = liveRemainingTriageItems(st)
        if (remaining.size <= 1) return
        val curIdx = remaining.indexOfFirst { it.uid == q.currentUid }
        val nextIdx = if (curIdx < 0) 0 else ((curIdx + delta) % remaining.size + remaining.size) % remaining.size
        val next = remaining[nextIdx]
        _state.update {
            it.copy(triageQueue = it.triageQueue.copy(currentUid = next.uid, pausedAfterFollowup = false))
        }
        openTriageItem(next, keepTriage = true)
    }

    fun exitTriageQueue() {
        _state.update { it.copy(triageQueue = TriageQueueState(), toast = "已退出逐条处理队列") }
    }

    private fun markTriagePausedAfterFollowup() {
        if (_state.value.triageQueue.active) {
            _state.update { it.copy(triageQueue = it.triageQueue.copy(pausedAfterFollowup = true)) }
        }
    }

    private fun maybeAdvanceTriageForCurrent(
        subTaskId: String = "",
        taskId: String = "",
        approvalId: String = "",
        blockerId: String = "",
        nodeId: String = "",
        convId: String = "",
        doneLabel: String = "已处理"
    ): Boolean {
        val st = _state.value
        val q = st.triageQueue
        if (!q.active) return false
        val activeTh = st.activeThread
        val activeAgy = st.activeAgyDetail
        if (activeTh == null && activeAgy == null) return false

        val liveAll = currentTriageItems(st)
        val curItem = liveAll.firstOrNull { it.uid == q.currentUid }
        var matches = false
        if (subTaskId.isNotBlank()) {
            matches = (activeTh?.subTaskId == subTaskId) || (curItem?.subTaskId == subTaskId)
        }
        if (!matches && taskId.isNotBlank()) {
            matches = (activeTh?.taskId == taskId) || (curItem?.taskId == taskId)
        }
        if (!matches && approvalId.isNotBlank()) {
            matches = (curItem?.approvalId == approvalId) || (activeTh != null && curItem?.taskId == activeTh.taskId)
        }
        if (!matches && blockerId.isNotBlank()) {
            matches = curItem?.blockerId == blockerId
        }
        if (!matches && nodeId.isNotBlank() && convId.isNotBlank()) {
            matches = (activeAgy?.conversationId == convId && st.activeAgyNodeId == nodeId) ||
                (curItem?.nodeId == nodeId && curItem.conversationId == convId)
        }
        if (!matches) return false

        val doneUid = q.currentUid
        val prevPos = q.uids.indexOf(doneUid)
        val nextHandled = if (doneUid.isNotBlank()) q.handledUids + doneUid else q.handledUids
        val updatedState = st.copy(
            triageQueue = q.copy(handledUids = nextHandled, pausedAfterFollowup = false)
        )
        val remaining = liveRemainingTriageItems(updatedState)
        if (remaining.isEmpty()) {
            _state.update {
                it.copy(
                    triageQueue = it.triageQueue.copy(handledUids = nextHandled, pausedAfterFollowup = false),
                    toast = "$doneLabel · 全部待处理已清空 ✓"
                )
            }
            viewModelScope.launch {
                kotlinx.coroutines.delay(220L)
                if (_state.value.triageQueue.active && liveRemainingTriageItems(_state.value).isEmpty()) {
                    agyDetailPollJob?.cancel()
                    agyDetailPollJob = null
                    _state.update {
                        it.copy(
                            activeThread = null,
                            activeAgyDetail = null,
                            activeAgyNodeId = "",
                            triageQueue = TriageQueueState()
                        )
                    }
                }
            }
            return true
        }

        val remByUid = remaining.associateBy { it.uid }
        var nextItem: AttentionTriageItem? = null
        if (prevPos >= 0) {
            for (i in (prevPos + 1) until q.uids.size) {
                val cand = remByUid[q.uids[i]]
                if (cand != null) {
                    nextItem = cand
                    break
                }
            }
        }
        val chosen = nextItem ?: remaining.first()
        val total = maxOf(q.total, nextHandled.size + remaining.size)
        val nextStep = (nextHandled.size + 1).coerceAtMost(total)
        _state.update {
            it.copy(
                triageQueue = it.triageQueue.copy(
                    handledUids = nextHandled,
                    currentUid = chosen.uid,
                    pausedAfterFollowup = false
                ),
                toast = "$doneLabel · 切换下一条 ($nextStep/$total)"
            )
        }
        viewModelScope.launch {
            kotlinx.coroutines.delay(150L)
            val nowQ = _state.value.triageQueue
            if (nowQ.active && nowQ.currentUid == chosen.uid) {
                openTriageItem(chosen, keepTriage = true)
            }
        }
        return true
    }

    fun batchApprovePendingReviews(selection: List<AttentionTriageItem>) {
        val targets = selection.distinctBy { it.subTaskId }
        val ids = targets.map { it.subTaskId }.toSet()
        if (ids.isEmpty() || ids.any { it in _state.value.reviewingIds }) return
        _state.update { it.copy(reviewingIds = it.reviewingIds + ids) }
        viewModelScope.launch {
            val previousReplies = _state.value.recentReplies
            val doneSubIds = mutableSetOf<String>()
            try {
                // The dialog can stay open while the app is disconnected from the live feed.
                val current = api.listTasks().getOrElse {
                    _state.update { it.copy(toast = "未能核对最新结果，本次没有提交验收") }
                    return@launch
                }
                for (target in targets) {
                    if (!target.stillReviewable(current) || !target.stillReviewable(_state.value.tasks)) continue
                    if (api.reviewSubTask(target.subTaskId, "approve", "").isSuccess) {
                        doneSubIds += target.subTaskId
                    }
                }
                val remaining = targets.size - doneSubIds.size
                _state.update { cur ->
                    val unchanged = targets.filter { it.subTaskId in doneSubIds && it.stillReviewable(cur.tasks) }
                    cur.afterReview(unchanged.map { it.subTaskId }.toSet(), previousReplies, approve = true).copy(
                        toast = if (remaining == 0) "已验收 ${doneSubIds.size} 项"
                            else "已验收 ${doneSubIds.size} 项，另有 $remaining 项未确认，请查看最新状态"
                    )
                }
                refreshAll(silent = true)
            } finally {
                _state.update { it.copy(reviewingIds = it.reviewingIds - ids) }
            }
        }
    }

    fun openBlockerSession(blocker: BlockerItemDto) {
        val cur = _state.value
        if (blocker.kind == "local_session" || (blocker.taskId.isBlank() && blocker.conversationId.isNotBlank())) {
            val node = cur.nodes.firstOrNull { it.id == blocker.nodeId }
            val liveAg = node?.localAgents?.firstOrNull { it.id == blocker.conversationId }
            if (node != null && liveAg != null) {
                openAgyConvDetail(node.id, liveAg)
                return
            }
            if (blocker.nodeId.isNotBlank() && blocker.conversationId.isNotBlank()) {
                openAgyConvDetail(
                    blocker.nodeId,
                    LocalAgentTaskDto(
                        id = blocker.conversationId,
                        agent = blocker.agentTool.ifBlank { "antigravity" },
                        title = blocker.sessionTitle,
                        project = blocker.projectName,
                        projectPath = blocker.projectPath,
                        summary = blocker.lastStepSummary.ifBlank { blocker.blockedReason },
                        status = "running",
                        updatedAt = blocker.updatedAt
                    )
                )
                return
            }
        }
        val task = cur.tasks.firstOrNull { it.id == blocker.taskId }
        val sub = task?.subtasks?.firstOrNull { it.id == blocker.subTaskId } ?: task?.subtasks?.firstOrNull()
        val nodeId = blocker.nodeId.ifBlank { sub?.nodeId.orEmpty() }.ifBlank { cur.nodes.firstOrNull()?.id.orEmpty() }
        val nodeObj = cur.nodes.firstOrNull { it.id == nodeId }
        val nodeName = blocker.nodeName.ifBlank { sub?.nodeName.orEmpty() }.ifBlank { nodeObj?.name ?: "Mac" }
        val roleTag = sub?.nodeRoleTag.orEmpty().ifBlank { nodeObj?.roleTag ?: "技术" }
        if (nodeId.isNotBlank() && (blocker.taskId.isNotBlank() || blocker.subTaskId.isNotBlank())) {
            openThread(
                ThreadTarget(
                    nodeId = nodeId,
                    nodeName = nodeName,
                    roleTag = roleTag,
                    taskId = blocker.taskId.ifBlank { task?.id.orEmpty() },
                    subTaskId = blocker.subTaskId.ifBlank { sub?.id.orEmpty() }
                )
            )
            return
        }
        _state.update { it.copy(toast = "未找到对应会话，请刷新后重试") }
    }

    fun setBlockerNotificationsEnabled(enabled: Boolean) {
        viewModelScope.launch {
            api.saveNotificationSettings(enabled, _state.value.notificationSettings.cooldownMinutes)
                .onSuccess { saved ->
                    _state.update {
                        it.copy(
                            notificationSettings = saved,
                            toast = if (saved.enabled) "已开启阻塞通知提醒" else "已关闭阻塞通知提醒"
                        )
                    }
                }
                .onFailure { err ->
                    _state.update { it.copy(toast = "保存通知配置失败：${err.message}") }
                }
        }
    }

    fun testHealth() {
        viewModelScope.launch {
            api.health().onSuccess { h ->
                _state.update {
                    it.copy(toast = "连接正常：${h.service} v${h.version}（在线节点 ${h.nodesOnline}/${h.nodesTotal}）")
                }
                refreshAll()
            }.onFailure { e ->
                _state.update { it.copy(toast = "连接失败：${e.message}") }
            }
        }
    }

    fun selectDispatchTask(taskId: String) {
        _state.update { it.copy(selectedDispatchTaskId = taskId, currentTab = MainTab.DISPATCH) }
    }

    fun createTask(req: CreateTaskRequest, onDone: (Boolean) -> Unit = {}) {
        viewModelScope.launch {
            api.createTask(req).onSuccess { created ->
                _state.update { cur ->
                    val nextTasks = listOf(created) + cur.tasks.filterNot { it.id == created.id }
                    val goDispatch = created.kind != "manual"
                    cur.copy(
                        tasks = nextTasks,
                        selectedDispatchTaskId = if (goDispatch) created.id else cur.selectedDispatchTaskId,
                        currentTab = if (goDispatch) MainTab.DISPATCH else cur.currentTab,
                        toast = if (created.requiresConfirm) "任务已创建，请核对后发送" else "已创建「${created.title}」"
                    )
                }
                onDone(true)
            }.onFailure { e ->
                onDone(false)
                _state.update { it.copy(toast = "创建失败：${e.message}") }
            }
        }
    }

    fun togglePinTodo(taskId: String) {
        if (taskId.isBlank()) return
        val current = _state.value.pinnedTodoIds.toMutableList()
        val pinned = if (current.contains(taskId)) {
            current.remove(taskId)
            false
        } else {
            current.add(0, taskId)
            true
        }
        prefs.pinnedTodoIds = current
        _state.update {
            it.copy(
                pinnedTodoIds = current,
                toast = if (pinned) "已置顶到待办顶部" else "已取消置顶"
            )
        }
    }

    fun updateTodoContent(
        taskId: String,
        title: String,
        description: String,
        onDone: () -> Unit = {}
    ) {
        val cleanTitle = title.trim()
        if (cleanTitle.isBlank()) {
            _state.update { it.copy(toast = "待办标题不能为空") }
            return
        }
        viewModelScope.launch {
            api.updateManualTaskContent(taskId, cleanTitle, description)
                .onSuccess { updated ->
                    upsertTask(updated)
                    _state.update { it.copy(toast = "待办已保存") }
                    val activeKey = _state.value.activeProjectKey
                    if (activeKey.isNotBlank()) loadProjectDetail(activeKey, silent = true)
                    onDone()
                }.onFailure { e ->
                    _state.update { it.copy(toast = "保存失败：${e.message}") }
                }
        }
    }

    fun stageTodoToDispatch(task: TaskDto) {
        val title = task.title.ifBlank { task.cleanTitle }.trim()
        val desc = task.description.trim()
        val prefill = if (desc.isNotBlank()) "$title\n\n$desc" else title
        val matchedProject = if (task.projectId.isNotBlank() || task.projectName.isNotBlank() || task.projectPath.isNotBlank()) {
            _state.value.nodes.dispatchProjects().firstOrNull { p ->
                (task.projectId.isNotBlank() && p.id == task.projectId) ||
                    (task.projectPath.isNotBlank() && p.path.equals(task.projectPath, ignoreCase = true)) ||
                    (task.projectName.isNotBlank() && p.name.equals(task.projectName, ignoreCase = true))
            } ?: LocalProjectDto(
                id = task.projectId,
                name = task.projectName,
                path = task.projectPath
            )
        } else {
            null
        }
        if (matchedProject != null) {
            selectProject(matchedProject)
        }
        _state.update {
            it.copy(
                currentTab = MainTab.DISPATCH,
                activeThread = null,
                remoteNode = null,
                stagedTodo = StagedTodoDraft(
                    todoId = task.id,
                    title = title,
                    prefillText = prefill
                ),
                toast = "已带入「此刻」指令栏，可补一句要求或直接发送"
            )
        }
    }

    fun clearStagedTodo() {
        _state.update { it.copy(stagedTodo = null) }
    }

    fun clearUndoTodoPrompt() {
        _state.update { it.copy(undoTodoPrompt = null) }
    }

    fun undoCompleteTodo(taskId: String) {
        val task = _state.value.tasks.firstOrNull { it.id == taskId } ?: return
        _state.update { it.copy(undoTodoPrompt = null) }
        toggleManualTask(task.copy(status = "done"), showUndo = false)
    }

    fun toggleManualTask(task: TaskDto, showUndo: Boolean = true) {
        val nextStatus = if (task.status == "done") "todo" else "done"
        val prevStatus = task.status
        upsertTask(task.copy(status = nextStatus))
        if (showUndo && nextStatus == "done") {
            _state.update {
                it.copy(
                    undoTodoPrompt = UndoTodoPrompt(
                        taskId = task.id,
                        title = task.cleanTitle.ifBlank { task.title }.ifBlank { "待办" }
                    )
                )
            }
        } else if (nextStatus == "todo") {
            _state.update { it.copy(toast = "已恢复到待办") }
        }
        viewModelScope.launch {
            api.updateManualTaskStatus(task.id, nextStatus).onSuccess { updated ->
                upsertTask(updated)
                val activeKey = _state.value.activeProjectKey
                if (activeKey.isNotBlank()) loadProjectDetail(activeKey, silent = true)
                refreshProjectsOverview(silent = true)
            }.onFailure { e ->
                upsertTask(task.copy(status = prevStatus))
                _state.update { it.copy(toast = "更新失败：${e.message}") }
            }
        }
    }

    fun confirmTask(taskId: String) {
        viewModelScope.launch {
            api.confirmTask(taskId).onSuccess { updated ->
                upsertTask(updated)
                if (!maybeAdvanceTriageForCurrent(taskId = taskId, doneLabel = "已派发执行")) {
                    _state.update { it.copy(toast = "已核对并派发给目标节点") }
                }
            }.onFailure { e ->
                _state.update { it.copy(toast = "派发失败：${e.message}") }
            }
        }
    }

    fun cancelTask(taskId: String) {
        viewModelScope.launch {
            api.cancelTask(taskId).onSuccess { updated ->
                upsertTask(updated)
                _state.update { it.copy(toast = "已取消本次发送") }
            }.onFailure { e ->
                _state.update { it.copy(toast = "取消失败：${e.message}") }
            }
        }
    }

    fun deleteTask(taskId: String) {
        _state.update { cur -> cur.copy(tasks = cur.tasks.filterNot { it.id == taskId }) }
        viewModelScope.launch {
            api.deleteTask(taskId).onSuccess {
                val activeKey = _state.value.activeProjectKey
                if (activeKey.isNotBlank()) loadProjectDetail(activeKey, silent = true)
                refreshProjectsOverview(silent = true)
            }.onFailure { e ->
                _state.update { it.copy(toast = "删除失败：${e.message}") }
                refreshAll(silent = true)
            }
        }
    }

    fun cleanupStaleTasks() {
        viewModelScope.launch {
            api.cleanupStaleTasks().onSuccess { res ->
                val count = (res["deleted_count"] as? Number)?.toInt() ?: 0
                _state.update { it.copy(toast = "已清理 $count 条无效任务") }
                refreshAll(silent = true)
            }.onFailure { e ->
                _state.update { it.copy(toast = "清理失败：${e.message}") }
            }
        }
    }

    fun quickAddTodo(title: String, explicitProject: LocalProjectDto? = null, useSelectedProject: Boolean = true, complete: (Boolean) -> Unit) {
        val clean = title.trim()
        if (clean.isBlank()) return complete(false)
        val selProj = explicitProject ?: if (useSelectedProject) _state.value.selectedProject else null
        createTask(
            CreateTaskRequest(
                title = clean,
                kind = "manual",
                projectId = selProj?.id.orEmpty(),
                projectName = selProj?.name.orEmpty(),
                projectPath = selProj?.path.orEmpty(),
                workingDir = selProj?.path.orEmpty(),
                sourceLabel = "灵镜 · 手机端"
            )
        ) { saved ->
            complete(saved)
            if (!saved) return@createTask
            val activeKey = _state.value.activeProjectKey
            if (activeKey.isNotBlank()) loadProjectDetail(activeKey, silent = true)
            if (selProj != null) refreshProjectsOverview(silent = true)
        }
    }

    private val notices = TaskNotices()

    private fun notifyChange(task: TaskDto, sub: SubTaskDto) {
        val notice = notices.changed(task, sub)
        val completedHere = sub.status == "done" && (appInForeground || sub.id in _state.value.reviewingIds)
        if (notice == null || completedHere) {
            if (completedHere || sub.notice(task) == null) {
                _state.update { cur ->
                    if (cur.taskNotice?.subId == sub.id && cur.taskNotice.action == "查看") cur.copy(taskNotice = null)
                    else cur
                }
            }
            return
        }
        if (appInForeground) {
            _state.update { cur ->
                if (cur.activeThread?.subTaskId == sub.id) cur else cur.copy(taskNotice = notice)
            }
        } else {
            TaskNotificationHelper.notifyTaskEvent(getApplication(), "sub_${sub.id}", notice.title, notice.message, notice)
        }
    }

    fun finishNotice(notice: TaskNotice, open: Boolean) {
        _state.update { if (it.taskNotice == notice) it.copy(taskNotice = null) else it }
        if (!open) return
        viewModelScope.launch {
            // Notification extras are untrusted. Resolve only against the connected service's own task list.
            val tasks = api.listTasks().getOrNull()
            val target = tasks?.let { notice.resolve(it) }
            if (tasks == null || target == null || _state.value.remoteNode != null || _state.value.voiceLiveOpen) {
                _state.update { it.copy(toast = "请在聚焦页查看任务的最新状态") }
                return@launch
            }
            upsertTask(tasks.single { it.id == notice.taskId })
            openThread(target)
        }
    }

    private fun taskActionError(id: String, message: String) {
        _state.update { it.copy(taskActionErrors = it.taskActionErrors + (id to message), toast = message) }
    }

    fun retrySubTask(subTaskId: String, agentTool: String = "", executorType: String = "") {
        val snapshot = _state.value
        if (subTaskId in snapshot.retryingIds || subTaskId in snapshot.reviewingIds) return
        val parent = (snapshot.tasks + snapshot.activeProjectDetail?.tasks.orEmpty())
            .firstOrNull { task -> task.subtasks.any { it.id == subTaskId } }
        val previous = parent?.subtasks?.singleOrNull { it.id == subTaskId }
        if (parent == null || previous == null || previous.status !in setOf("failed", "blocked", "done")) {
            taskActionError(subTaskId, "任务状态已变化，请刷新后查看")
            refreshAll(silent = true)
            return
        }
        _state.update { it.copy(retryingIds = it.retryingIds + subTaskId, taskActionErrors = it.taskActionErrors - subTaskId) }
        viewModelScope.launch {
            val fresh = api.getTask(parent.id).getOrNull()
            val current = fresh?.subtasks?.singleOrNull { it.id == subTaskId }
            if (fresh == null || fresh.id != parent.id || current == null || !current.canRetryFrom(previous)) {
                if (fresh?.id == parent.id) upsertTask(fresh)
                taskActionError(subTaskId, if (fresh == null) "无法核对最新状态，未重派，请检查连接"
                    else "执行轮次或状态已变化，未重复派发")
                return@launch
            }
            val response = api.retrySubTask(subTaskId, agentTool, executorType)
            val nextRun = response.getOrNull()?.let { current.confirmedRetry(it) }
            if (nextRun == null) {
                taskActionError(subTaskId, retryFailure(response.exceptionOrNull() ?: IllegalStateException()))
            } else {
                _state.update { cur ->
                    val updated = cur.tasks.map { task ->
                        if (task.id != parent.id) task else task.copy(subtasks = task.subtasks.map { child ->
                            if (!child.canRetryFrom(previous)) child else child.copy(
                                latestRunId = nextRun, status = "dispatched", blocked = false,
                                errorMessage = "", blockedReason = "", summary = "", liveActivity = "",
                                liveStepCount = 0, currentAction = "", stepCount = 0,
                                agentTool = agentTool.ifBlank { child.agentTool })
                        })
                    }
                    cur.withTaskUpdates(updated).copy(toast = "已重新派发给 ${current.nodeName.ifBlank { "电脑" }}")
                }
                if (_state.value.activeThread?.subTaskId == subTaskId) loadRuns(subTaskId)
            }
            refreshAll(silent = true)
        }.invokeOnCompletion {
            _state.update { it.copy(retryingIds = it.retryingIds - subTaskId) }
        }
    }

    fun reviewSubTask(subTaskId: String, approve: Boolean, comment: String = "") {
        if (subTaskId in _state.value.reviewingIds || subTaskId in _state.value.retryingIds) return
        _state.update { it.copy(reviewingIds = it.reviewingIds + subTaskId, taskActionErrors = it.taskActionErrors - subTaskId) }
        viewModelScope.launch {
            val before = _state.value
            val parent = (before.tasks + before.activeProjectDetail?.tasks.orEmpty())
                .firstOrNull { t -> t.subtasks.any { it.id == subTaskId } }
            val matchedSub = parent?.subtasks?.singleOrNull { it.id == subTaskId }
            val previousReplies = before.recentReplies
            val manualStop = approve && isManualStopReason(matchedSub?.summary.orEmpty())
            api.reviewSubTask(subTaskId, if (approve) "approve" else "reject", comment).onSuccess { response ->
                if (approve && matchedSub?.confirmedReview(response) != true) {
                    taskActionError(subTaskId, "验收结果与当前执行记录不一致，请刷新核对")
                    refreshAll(silent = true)
                    return@onSuccess
                }
                val msg = when {
                    approve && manualStop -> "已确认知悉"
                    approve -> "已确认通过"
                    else -> rejectionNotice(response, comment)
                }
                _state.update { cur ->
                    val live = cur.subtask(subTaskId)
                    if (live != null && matchedSub != null && live.latestRunId != matchedSub.latestRunId) cur
                    else cur.afterReview(setOf(subTaskId), previousReplies, approve)
                }
                if (!approve || !maybeAdvanceTriageForCurrent(subTaskId = subTaskId, doneLabel = msg)) {
                    _state.update { cur ->
                        val current = cur.subtask(subTaskId)
                        val continued = if (approve && !manualStop && parent != null &&
                            current?.latestRunId == matchedSub?.latestRunId && cur.activeThread?.subTaskId != subTaskId
                        ) current?.notice(parent, accepted = true) else null
                        if (continued == null) cur.copy(toast = msg) else cur.copy(taskNotice = continued, toast = null)
                    }
                    _state.value.activeThread?.let { t ->
                        loadMessages(t)
                        if (t.subTaskId.isNotBlank()) loadRuns(t.subTaskId)
                    }
                }
                refreshAll()
            }.onFailure { e ->
                taskActionError(subTaskId, "操作未确认，请刷新后核对任务状态")
                refreshAll(silent = true)
            }
        }.invokeOnCompletion {
            _state.update { it.copy(reviewingIds = it.reviewingIds - subTaskId) }
        }
    }

    fun openThread(target: ThreadTarget) {
        openThreadInternal(target, keepTriage = false)
    }

    private fun openThreadInternal(target: ThreadTarget, keepTriage: Boolean) {
        if (keepTriage) {
            agyDetailPollJob?.cancel()
            agyDetailPollJob = null
        }
        val seedLog = _state.value.liveSubTaskLogs[target.subTaskId].orEmpty()
        val cachedMsgs = _state.value.threadMessagesByKey[target.scopeKey].orEmpty()
        _state.update {
            it.copy(
                activeAgyDetail = if (keepTriage) null else it.activeAgyDetail,
                activeAgyNodeId = if (keepTriage) "" else it.activeAgyNodeId,
                triageQueue = if (keepTriage) it.triageQueue else TriageQueueState(),
                activeThread = target,
                recentReplies = it.recentReplies - target.scopeKey,
                remoteNode = null,
                threadMessages = cachedMsgs,
                activeSubTaskRuns = emptyList(),
                liveLogBuffer = seedLog
            )
        }
        loadMessages(target)
        if (target.subTaskId.isNotBlank()) {
            loadRuns(target.subTaskId)
        }
    }

    fun closeThread() {
        _state.update { it.copy(activeThread = null, triageQueue = TriageQueueState()) }
    }

    fun ensureThreadMessages(target: ThreadTarget) {
        if (target.nodeId.isBlank()) return
        loadMessages(target)
    }

    fun updateThreadDraft(target: ThreadTarget, text: String) {
        val key = target.scopeKey
        _state.update { cur ->
            val next = if (text.isEmpty()) cur.threadDrafts - key else cur.threadDrafts + (key to text)
            cur.copy(threadDrafts = next)
        }
    }

    fun clearThreadSendError(target: ThreadTarget) {
        val key = target.scopeKey
        _state.update { cur -> cur.copy(threadSendErrors = cur.threadSendErrors - key) }
    }

    fun retryThreadSend(target: ThreadTarget) {
        val err = _state.value.threadSendErrors[target.scopeKey] ?: return
        sendMessageToThread(target, err.failedContent, err.failedAttachmentIds)
    }

    private fun mergeServerMessagesWithOptimistic(
        serverMsgs: List<ThreadMessageDto>,
        existing: List<ThreadMessageDto>
    ): List<ThreadMessageDto> {
        val pendingLocal = existing.filter { it.id.startsWith("local_msg_") }
        if (pendingLocal.isEmpty()) return serverMsgs
        val remaining = pendingLocal.filterNot { loc ->
            serverMsgs.any { srv ->
                srv.sender == "controller" && srv.content.trim() == loc.content.trim() && srv.createdAt >= loc.createdAt - 5
            }
        }
        return serverMsgs + remaining
    }

    private fun loadMessages(target: ThreadTarget) {
        val key = target.scopeKey
        viewModelScope.launch {
            api.listMessages(target.nodeId, target.taskId, target.subTaskId).onSuccess { msgs ->
                _state.update { cur ->
                    val merged = mergeServerMessagesWithOptimistic(msgs, cur.threadMessagesByKey[key].orEmpty())
                    val isCurrent = cur.activeThread?.scopeKey == key
                    cur.copy(
                        threadMessagesByKey = cur.threadMessagesByKey + (key to merged),
                        threadMessages = if (isCurrent) merged else cur.threadMessages
                    )
                }
            }
        }
    }

    private fun loadRuns(subTaskId: String) {
        viewModelScope.launch {
            api.listRuns(subTaskId).onSuccess { runs ->
                _state.update { cur ->
                    val sub = cur.subtask(subTaskId)
                    if (sub != null && sub.latestRunId.isNotBlank() && sub.currentRun(runs) == null) return@update cur
                    cur.copy(
                        activeSubTaskRuns = if (cur.activeThread?.subTaskId == subTaskId) runs else cur.activeSubTaskRuns,
                        runsBySubTask = cur.runsBySubTask + (subTaskId to runs)
                    )
                }
            }
        }
    }

    fun ensureSubTaskRuns(subTaskId: String) {
        if (subTaskId.isBlank()) return
        loadRuns(subTaskId)
    }

    fun saveScreenshotPolicy(cfg: ScreenshotPolicyConfigDto) {
        viewModelScope.launch {
            api.saveScreenshotPolicy(cfg).onSuccess { saved ->
                _state.update { it.copy(screenshotPolicy = saved, toast = "截图回传策略 v${saved.version} 已保存并下发") }
            }.onFailure { e ->
                _state.update { it.copy(toast = "保存截图策略失败：${e.message}") }
            }
        }
    }

    fun jumpToTaskConversation(task: TaskDto, sub: SubTaskDto? = task.subtasks.firstOrNull()) {
        val targetSub = sub ?: task.subtasks.firstOrNull()
        val cur = _state.value
        val res = TaskConversationResolver.resolve(task, targetSub, cur.nodes, cur.convProbeCache)
        if (!res.available) {
            _state.update { it.copy(toast = res.reason.ifBlank { "关联的 Antigravity 会话已结束或不存在" }) }
            return
        }
        if (res.conversation != null && !res.needsProbe) {
            _state.update {
                it.copy(
                    activeThread = null,
                    currentTab = MainTab.DISPATCH,
                    toast = if (res.matchType == "fuzzy" && res.fallbackHint.isNotBlank()) res.fallbackHint else it.toast
                )
            }
            openAgyConvDetail(res.nodeId, res.conversation)
            return
        }
        // Live server-side probe for explicit conversation_id outside top-25 cache
        val subId = targetSub?.id.orEmpty()
        viewModelScope.launch {
            api.resolveTaskConversation(task.id, subId).onSuccess { srv ->
                _state.update { stateNow ->
                    val nextCache = if (subId.isNotBlank()) stateNow.convProbeCache + (subId to srv) else stateNow.convProbeCache
                    stateNow.copy(convProbeCache = nextCache)
                }
                if (srv.available && srv.conversation != null) {
                    _state.update {
                        it.copy(
                            activeThread = null,
                            currentTab = MainTab.DISPATCH,
                            toast = if (srv.matchType == "fuzzy" && srv.fallbackHint.isNotBlank()) srv.fallbackHint else it.toast
                        )
                    }
                    openAgyConvDetail(srv.nodeId.ifBlank { targetSub?.nodeId.orEmpty() }, srv.conversation)
                } else {
                    _state.update { it.copy(toast = srv.reason.ifBlank { "关联的 Antigravity 会话已结束或不存在" }) }
                }
            }.onFailure { e ->
                _state.update { it.copy(toast = "定位会话失败：${e.message}") }
            }
        }
    }

    fun uploadImageAttachment(
        bytes: ByteArray,
        fileName: String,
        mimeType: String,
        onSuccess: (AttachmentDto) -> Unit,
        onError: (String) -> Unit
    ) {
        viewModelScope.launch {
            api.uploadAttachment(bytes, fileName, mimeType)
                .onSuccess { onSuccess(it) }
                .onFailure { e -> onError(e.message ?: "上传失败") }
        }
    }

    // --- In-App Attachment Preview (Markdown, Code/Text, Image, PDF, Binary + Offline Cache) ---

    fun openAttachmentPreview(target: AttachmentPreviewTarget) {
        attachmentLoadJob?.cancel()
        _state.update {
            it.copy(
                attachmentPreview = AttachmentPreviewState(
                    target = target,
                    loading = true
                )
            )
        }
        attachmentLoadJob = viewModelScope.launch {
            var resolvedTarget = target

            // Resolve workspace file reference into a server-authorized attachment ID first
            if (resolvedTarget.attachmentId.isBlank() && resolvedTarget.workspacePath.isNotBlank()) {
                val openRes = attachmentRepo.resolveWorkspaceAttachment(
                    path = resolvedTarget.workspacePath,
                    taskId = resolvedTarget.taskId,
                    subTaskId = resolvedTarget.subTaskId,
                    nodeId = resolvedTarget.nodeId
                )
                if (openRes.isFailure) {
                    _state.update { cur ->
                        val p = cur.attachmentPreview ?: return@update cur
                        cur.copy(
                            attachmentPreview = p.copy(
                                loading = false,
                                error = openRes.exceptionOrNull()?.message ?: "无法读取该工作区文件"
                            )
                        )
                    }
                    return@launch
                }
                val dto = openRes.getOrThrow()
                resolvedTarget = resolvedTarget.copy(
                    attachmentId = dto.id,
                    name = dto.name.ifBlank { resolvedTarget.name },
                    mimeType = dto.mimeType.ifBlank { resolvedTarget.mimeType },
                    sizeBytes = dto.sizeBytes.takeIf { it > 0 } ?: resolvedTarget.sizeBytes,
                    url = dto.url.ifBlank { resolvedTarget.url },
                    previewKind = dto.previewKind.ifBlank { resolvedTarget.previewKind }
                )
                _state.update { cur ->
                    val p = cur.attachmentPreview ?: return@update cur
                    cur.copy(attachmentPreview = p.copy(target = resolvedTarget))
                }
            }

            // 1. Load metadata (with offline cache fallback)
            val metaRes = attachmentRepo.getMeta(resolvedTarget)
            if (metaRes.isFailure) {
                _state.update { cur ->
                    val p = cur.attachmentPreview ?: return@update cur
                    cur.copy(
                        attachmentPreview = p.copy(
                            loading = false,
                            error = metaRes.exceptionOrNull()?.message ?: "读取附件元信息失败"
                        )
                    )
                }
                return@launch
            }
            val metaWrapped = metaRes.getOrThrow()
            val meta = metaWrapped.data
            val effName = meta.name.ifBlank { resolvedTarget.name }
            val effMime = meta.mimeType.ifBlank { resolvedTarget.mimeType }
            val effKind = meta.previewKind.ifBlank {
                RemoteAttachmentRepository.inferPreviewKindLocal(effName, effMime)
            }

            _state.update { cur ->
                val p = cur.attachmentPreview ?: return@update cur
                cur.copy(
                    attachmentPreview = p.copy(
                        meta = meta,
                        fromCache = metaWrapped.fromCache
                    )
                )
            }

            if (meta.tooLarge) {
                _state.update { cur ->
                    val p = cur.attachmentPreview ?: return@update cur
                    cur.copy(attachmentPreview = p.copy(loading = false))
                }
                return@launch
            }

            // 2. Load content according to attachment preview kind
            when (effKind) {
                "markdown", "code", "text" -> {
                    val pageLimit = if (effKind == "markdown") 512L * 1024L else 256L * 1024L
                    val textRes = attachmentRepo.getTextContent(
                        target = resolvedTarget,
                        offset = 0L,
                        limit = pageLimit
                    )
                    textRes.onSuccess { wrapped ->
                        val body = wrapped.data
                        _state.update { cur ->
                            val p = cur.attachmentPreview ?: return@update cur
                            cur.copy(
                                attachmentPreview = p.copy(
                                    loading = false,
                                    error = "",
                                    fromCache = p.fromCache || wrapped.fromCache,
                                    textContent = body.content,
                                    textTruncated = body.truncated,
                                    textHasMore = body.hasMore,
                                    textNextOffset = body.nextOffset,
                                    invalidUtf8Replaced = body.invalidUtf8Replaced
                                )
                            )
                        }
                    }.onFailure { e ->
                        _state.update { cur ->
                            val p = cur.attachmentPreview ?: return@update cur
                            cur.copy(
                                attachmentPreview = p.copy(
                                    loading = false,
                                    error = e.message ?: "读取文本内容失败"
                                )
                            )
                        }
                    }
                }

                "image", "pdf" -> {
                    val dlRes = attachmentRepo.getOrDownloadBinaryFile(
                        target = resolvedTarget,
                        meta = meta,
                        downloadMode = false,
                        onProgress = { pct ->
                            _state.update { cur ->
                                val p = cur.attachmentPreview ?: return@update cur
                                if (p.downloadProgress != pct) cur.copy(attachmentPreview = p.copy(downloadProgress = pct)) else cur
                            }
                        }
                    )
                    dlRes.onSuccess { wrapped ->
                        _state.update { cur ->
                            val p = cur.attachmentPreview ?: return@update cur
                            cur.copy(
                                attachmentPreview = p.copy(
                                    loading = false,
                                    downloadProgress = 100,
                                    error = "",
                                    fromCache = wrapped.fromCache,
                                    localFilePath = wrapped.data.absolutePath
                                )
                            )
                        }
                    }.onFailure { e ->
                        _state.update { cur ->
                            val p = cur.attachmentPreview ?: return@update cur
                            cur.copy(
                                attachmentPreview = p.copy(
                                    loading = false,
                                    error = e.message ?: "加载文件失败"
                                )
                            )
                        }
                    }
                }

                else -> {
                    // Other binary files: show file details card right away; download on demand when opening externally
                    _state.update { cur ->
                        val p = cur.attachmentPreview ?: return@update cur
                        cur.copy(attachmentPreview = p.copy(loading = false))
                    }
                }
            }
        }
    }

    fun openWorkspaceFilePreview(
        rawPath: String,
        taskId: String = "",
        subTaskId: String = "",
        nodeId: String = ""
    ) {
        val clean = rawPath.trim().substringBefore('#')
        val name = clean.substringAfterLast('/').ifBlank { clean }
        openAttachmentPreview(
            AttachmentPreviewTarget(
                name = name,
                taskId = taskId,
                subTaskId = subTaskId,
                nodeId = nodeId,
                workspacePath = clean
            )
        )
    }

    fun retryAttachmentPreview() {
        val curTarget = _state.value.attachmentPreview?.target ?: return
        openAttachmentPreview(curTarget)
    }

    fun loadMoreAttachmentText() {
        val cur = _state.value.attachmentPreview ?: return
        if (cur.loading || cur.loadingMore || !cur.textHasMore) return
        _state.update { st ->
            val p = st.attachmentPreview ?: return@update st
            st.copy(attachmentPreview = p.copy(loadingMore = true))
        }
        viewModelScope.launch {
            val nextRes = attachmentRepo.getTextContent(
                target = cur.target,
                offset = cur.textNextOffset,
                limit = 256L * 1024L
            )
            nextRes.onSuccess { wrapped ->
                val chunk = wrapped.data
                _state.update { st ->
                    val p = st.attachmentPreview ?: return@update st
                    st.copy(
                        attachmentPreview = p.copy(
                            loadingMore = false,
                            textContent = p.textContent + chunk.content,
                            textHasMore = chunk.hasMore,
                            textNextOffset = chunk.nextOffset,
                            textTruncated = chunk.hasMore,
                            invalidUtf8Replaced = p.invalidUtf8Replaced || chunk.invalidUtf8Replaced
                        )
                    )
                }
            }.onFailure { e ->
                _state.update { st ->
                    val p = st.attachmentPreview ?: return@update st
                    st.copy(
                        attachmentPreview = p.copy(loadingMore = false),
                        toast = "加载更多失败：${e.message ?: "网络异常"}"
                    )
                }
            }
        }
    }

    fun savePreviewImageToGallery(context: Context) {
        val cur = _state.value.attachmentPreview ?: return
        if (cur.savingToGallery) return
        _state.update { st ->
            val p = st.attachmentPreview ?: return@update st
            st.copy(attachmentPreview = p.copy(savingToGallery = true))
        }
        viewModelScope.launch {
            val res = withContext(Dispatchers.IO) {
                runCatching {
                    val file = cur.localFilePath.takeIf { it.isNotBlank() }?.let { java.io.File(it) }
                        ?.takeIf { it.exists() && it.length() > 0L }
                        ?: attachmentRepo.getOrDownloadBinaryFile(cur.target, cur.meta, downloadMode = true).getOrThrow().data

                    val fileName = (cur.meta?.name?.ifBlank { cur.target.name } ?: cur.target.name)
                        .ifBlank { "visor_${System.currentTimeMillis()}.png" }
                    val mime = (cur.meta?.mimeType?.substringBefore(';')?.trim()?.takeIf { it.startsWith("image/") })
                        ?: RemoteAttachmentRepository.inferMimeLocal(fileName, "image")

                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                        val values = ContentValues().apply {
                            put(MediaStore.Images.Media.DISPLAY_NAME, fileName)
                            put(MediaStore.Images.Media.MIME_TYPE, mime)
                            put(MediaStore.Images.Media.RELATIVE_PATH, Environment.DIRECTORY_PICTURES + "/Visor")
                            put(MediaStore.Images.Media.IS_PENDING, 1)
                        }
                        val resolver = context.contentResolver
                        val uri = resolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, values)
                            ?: throw java.io.IOException("无法写入系统相册")
                        try {
                            resolver.openOutputStream(uri)?.use { out ->
                                file.inputStream().use { it.copyTo(out) }
                            } ?: throw java.io.IOException("无法打开相册输出流")
                            values.clear()
                            values.put(MediaStore.Images.Media.IS_PENDING, 0)
                            resolver.update(uri, values, null, null)
                        } catch (e: Exception) {
                            resolver.delete(uri, null, null)
                            throw e
                        }
                    } else {
                        @Suppress("DEPRECATION")
                        val picsDir = java.io.File(
                            Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES),
                            "Visor"
                        )
                        picsDir.mkdirs()
                        val outFile = java.io.File(picsDir, fileName)
                        file.copyTo(outFile, overwrite = true)
                        MediaScannerConnection.scanFile(context, arrayOf(outFile.absolutePath), arrayOf(mime), null)
                    }
                }
            }
            _state.update { st ->
                val p = st.attachmentPreview
                st.copy(
                    attachmentPreview = p?.copy(savingToGallery = false),
                    toast = if (res.isSuccess) "图片已保存到相册（Pictures/Visor）"
                    else "保存图片失败：${res.exceptionOrNull()?.message ?: "权限或存储异常"}"
                )
            }
        }
    }

    fun openPreviewExternally(context: Context) {
        val cur = _state.value.attachmentPreview ?: return
        if (cur.downloadingExternal) return
        _state.update { st ->
            val p = st.attachmentPreview ?: return@update st
            st.copy(attachmentPreview = p.copy(downloadingExternal = true))
        }
        viewModelScope.launch {
            val fileRes = withContext(Dispatchers.IO) {
                val existing = cur.localFilePath.takeIf { it.isNotBlank() }?.let { java.io.File(it) }
                    ?.takeIf { it.exists() && it.length() > 0L }
                if (existing != null) {
                    Result.success(existing)
                } else {
                    attachmentRepo.getOrDownloadBinaryFile(
                        target = cur.target,
                        meta = cur.meta,
                        downloadMode = true
                    ).map { it.data }
                }
            }
            fileRes.onSuccess { localFile ->
                _state.update { st ->
                    val p = st.attachmentPreview ?: return@update st
                    st.copy(
                        attachmentPreview = p.copy(
                            downloadingExternal = false,
                            localFilePath = localFile.absolutePath
                        )
                    )
                }
                val mime = cur.meta?.mimeType?.substringBefore(';')?.trim()?.ifBlank { null }
                    ?: cur.target.mimeType.substringBefore(';').trim().ifBlank { null }
                    ?: "*/*"
                runCatching {
                    val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", localFile)
                    val viewIntent = Intent(Intent.ACTION_VIEW).apply {
                        setDataAndType(uri, mime)
                        addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                    val chooser = Intent.createChooser(viewIntent, "选择应用打开「${localFile.name}」").apply {
                        addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                    }
                    context.startActivity(chooser)
                }.onFailure { e ->
                    _state.update { it.copy(toast = "未找到可打开此文件的应用：${e.message ?: mime}") }
                }
            }.onFailure { e ->
                _state.update { st ->
                    val p = st.attachmentPreview
                    st.copy(
                        attachmentPreview = p?.copy(downloadingExternal = false),
                        toast = "下载文件失败：${e.message ?: "网络异常"}"
                    )
                }
            }
        }
    }

    fun closeAttachmentPreview() {
        attachmentLoadJob?.cancel()
        attachmentLoadJob = null
        _state.update { it.copy(attachmentPreview = null) }
    }

    fun sendThreadMessage(content: String, attachmentIds: List<String> = emptyList()) {
        val target = _state.value.activeThread ?: return
        markTriagePausedAfterFollowup()
        sendMessageToThread(target, content, attachmentIds)
    }

    fun sendMessageToThread(
        target: ThreadTarget,
        content: String,
        attachmentIds: List<String> = emptyList()
    ) {
        val key = target.scopeKey
        if (key in queueJobs || key in _state.value.sendingThreadKeys) return
        val sub = _state.value.tasks.firstOrNull { it.id == target.taskId }
            ?.subtasks?.firstOrNull { it.id == target.subTaskId }
        if (target.subTaskId.isNotBlank() && (sub == null || sub.nodeId != target.nodeId)) {
            _state.update { it.copy(threadSendErrors = it.threadSendErrors +
                (key to ThreadSendError("任务目标已变化，请刷新后确认", content, attachmentIds))) }
            return
        }
        if (sub?.busy != true) {
            postThreadMessage(target, content, attachmentIds)
            return
        }
        // Never send a passive thread message while a run owns the agent.
        val run = sub.latestRunId
        _state.update { it.copy(queuedFollowUps = it.queuedFollowUps + (key to content),
            threadSendErrors = it.threadSendErrors - key) }
        val job = viewModelScope.launch(start = kotlinx.coroutines.CoroutineStart.LAZY) {
            var reason = "排队超时，请确认状态后重试"
            for (attempt in 0 until 360) {
                kotlinx.coroutines.delay(5000)
                val fresh = api.getTask(target.taskId).getOrNull() ?: continue
                if (queueJobs[key] !== coroutineContext[kotlinx.coroutines.Job]) return@launch
                when (followUpAction(target, run, fresh)) {
                    FollowUpAction.WAIT -> continue
                    FollowUpAction.SEND -> {
                        queueJobs.remove(key)
                        _state.update { it.copy(queuedFollowUps = it.queuedFollowUps - key) }
                        postThreadMessage(target, content, attachmentIds)
                        return@launch
                    }
                    FollowUpAction.REVIEW -> {
                        reason = "本轮未正常完成或已切换，请核对后重试"
                        break
                    }
                }
            }
            if (queueJobs[key] !== coroutineContext[kotlinx.coroutines.Job]) return@launch
            queueJobs.remove(key)
            _state.update { it.copy(queuedFollowUps = it.queuedFollowUps - key,
                threadSendErrors = it.threadSendErrors + (key to ThreadSendError(reason, content, attachmentIds))) }
        }
        queueJobs[key] = job
        job.start()
    }

    private fun postThreadMessage(target: ThreadTarget, content: String, attachmentIds: List<String>) {
        val trimmed = content.trim()
        if (trimmed.isBlank() && attachmentIds.isEmpty()) return
        val key = target.scopeKey
        if (_state.value.sendingThreadKeys.contains(key)) return

        val displayText = trimmed.ifBlank { "发送了 ${attachmentIds.size} 张图片，请结合图片继续分析或处理。" }
        val tempId = "local_msg_${System.nanoTime()}"
        val optimisticMsg = ThreadMessageDto(
            id = tempId,
            taskId = target.taskId,
            subTaskId = target.subTaskId,
            nodeId = target.nodeId,
            nodeName = target.nodeName,
            sender = "controller",
            msgType = "text",
            content = displayText,
            createdAt = System.currentTimeMillis() / 1000L
        )

        _state.update { cur ->
            val nextList = cur.threadMessagesByKey[key].orEmpty() + optimisticMsg
            val isCurrent = cur.activeThread?.scopeKey == key
            cur.copy(
                threadMessagesByKey = cur.threadMessagesByKey + (key to nextList),
                threadMessages = if (isCurrent) nextList else cur.threadMessages,
                threadDrafts = if (cur.threadDrafts[key]?.trim() == trimmed) cur.threadDrafts - key else cur.threadDrafts,
                sendingThreadKeys = cur.sendingThreadKeys + key,
                threadSendErrors = cur.threadSendErrors - key
            )
        }

        viewModelScope.launch {
            api.sendMessage(target.nodeId, trimmed, target.taskId, target.subTaskId, attachmentIds)
                .onSuccess { msg ->
                    _state.update { cur ->
                        val base = cur.threadMessagesByKey[key].orEmpty().filterNot { it.id == tempId }
                        val nextList = if (base.any { it.id == msg.id }) base else base + msg
                        val isCurrent = cur.activeThread?.scopeKey == key
                        cur.copy(
                            threadMessagesByKey = cur.threadMessagesByKey + (key to nextList),
                            threadMessages = if (isCurrent) nextList else cur.threadMessages,
                            sendingThreadKeys = cur.sendingThreadKeys - key
                        )
                    }
                    loadMessages(target)
                    if (target.subTaskId.isNotBlank()) {
                        loadRuns(target.subTaskId)
                        refreshAll(silent = true)
                    }
                }
                .onFailure { e ->
                    val errMsg = e.message ?: "发送失败，请重试"
                    _state.update { cur ->
                        val rolledBack = cur.threadMessagesByKey[key].orEmpty().filterNot { it.id == tempId }
                        val isCurrent = cur.activeThread?.scopeKey == key
                        val curDraft = cur.threadDrafts[key].orEmpty()
                        val nextDrafts = if (curDraft.isBlank() && trimmed.isNotBlank()) {
                            cur.threadDrafts + (key to trimmed)
                        } else cur.threadDrafts
                        cur.copy(
                            threadMessagesByKey = cur.threadMessagesByKey + (key to rolledBack),
                            threadMessages = if (isCurrent) rolledBack else cur.threadMessages,
                            sendingThreadKeys = cur.sendingThreadKeys - key,
                            threadDrafts = nextDrafts,
                            threadSendErrors = cur.threadSendErrors + (key to ThreadSendError(errMsg, trimmed, attachmentIds))
                        )
                    }
                }
        }
    }

    fun broadcastToTask(task: TaskDto, content: String) {
        if (content.isBlank() || task.subtasks.isEmpty()) return
        viewModelScope.launch {
            var okCount = 0
            task.subtasks.forEach { st ->
                api.sendMessage(st.nodeId, content.trim(), task.id, st.id).onSuccess { okCount++ }
            }
            _state.update { it.copy(toast = "已同步发送给 $okCount/${task.subtasks.size} 位助理") }
            refreshAll()
        }
    }

    // --- Remote Control (UU Remote style + Computer Use) ---

    fun openRemoteControl(node: NodeDto) {
        DiagLogger.log("remote", "open", mapOf("node" to node.name, "displays" to node.displays.size, "lan_addrs" to node.lanAddrs.size))
        api.ensureWebSocketConnected()
        remoteStreamWanted = true
        h264Decoder.reset()
        val firstDisp = node.displays.firstOrNull { it.index == 1 } ?: node.displays.firstOrNull()
        _state.update {
            it.copy(
                remoteNode = node,
                activeDisplayIndex = firstDisp?.index ?: 1,
                remoteDisplays = node.displays,
                remoteScreenWidth = firstDisp?.width?.toInt() ?: 0,
                remoteScreenHeight = firstDisp?.height?.toInt() ?: 0,
                remoteScreenBitmap = null,
                remoteLastHash = "",
                remoteUsingH264 = false,
                remoteTransportLabel = "UDP 连接中…",
                remoteLiveFps = 0,
                remoteLiveKbps = 0,
                remoteTermLog = "$ 已连接到 ${node.name} (${node.hostname.ifBlank { node.os }})\n"
            )
        }
    }

    fun closeRemoteControl() {
        flushRemoteUsage(silent = true)
        stopRemoteStream()
        lastH264FrameAtMs = 0L
        lastCloudRecoverAtMs = 0L
        h264Decoder.reset()
        _state.update { it.copy(remoteNode = null, remoteUsingH264 = false) }
    }

    fun switchRemoteDisplay(displayIndex: Int) {
        lastH264FrameAtMs = 0L
        h264Decoder.reset()
        _state.update {
            it.copy(
                activeDisplayIndex = displayIndex,
                remoteScreenBitmap = null,
                remoteLastHash = ""
            )
        }
        if (remoteStreamWanted) {
            startRemoteStream(lastStreamFps, lastStreamQuality, lastStreamMaxWidth)
        } else {
            requestRemoteScreen(forceFull = true)
        }
    }

    @Volatile
    private var lastCloudKeyReqMs = 0L

    private fun requestCloudKeyFrame() {
        val node = _state.value.remoteNode ?: return
        val now = System.currentTimeMillis()
        if (now - lastCloudKeyReqMs < 250L) return
        lastCloudKeyReqMs = now
        api.sendWsEnvelope(
            type = "remote.stream_keyframe",
            nodeId = node.id,
            payload = mapOf("display" to _state.value.activeDisplayIndex)
        )
    }

    private fun startCloudH264Stream(): Boolean {
        val cur = _state.value
        val node = cur.remoteNode ?: return false
        api.ensureWebSocketConnected()
        // High-Profile CABAC H.264 delivers razor-sharp desktop text at 650-1450 kbps,
        // keeping Base64-expanded WS traffic (<= 1.95 Mbps) well below 3 Mbps so TCP buffers never bloat!
        val cloudBitrate = when {
            lastStreamMaxWidth >= 2400 -> 1450
            lastStreamMaxWidth >= 1800 -> 1200
            lastStreamMaxWidth >= 1200 -> 950
            else -> 650
        }
        val cloudWidth = lastStreamMaxWidth.coerceAtMost(1920)
        val cloudFps = if (lastStreamMaxWidth <= 960) 20 else lastStreamFps.coerceIn(15, 24)
        _state.update { it.copy(remoteTransportLabel = "Cloud H264", remoteUsingH264 = true) }
        return api.sendWsEnvelope(
            type = "remote.stream_start",
            nodeId = node.id,
            payload = mapOf(
                "display" to cur.activeDisplayIndex,
                "fps" to cloudFps,
                "quality" to lastStreamQuality,
                "max_width" to cloudWidth,
                "codec" to "h264",
                "bitrate_kbps" to cloudBitrate
            )
        )
    }

    fun startRemoteStream(fps: Int = 60, quality: Int = 58, maxWidth: Int = 1920): Boolean {
        val cur = _state.value
        val node = cur.remoteNode ?: return false
        val targetFps = if (fps <= 6) 60 else fps
        val targetBitrate = when {
            maxWidth >= 2400 -> 8000
            maxWidth >= 1800 -> 5000
            maxWidth >= 1200 -> 2500
            else -> 1000
        }
        lastStreamFps = targetFps
        lastStreamQuality = quality
        lastStreamMaxWidth = maxWidth
        lastStreamBitrateKbps = targetBitrate
        remoteStreamWanted = true

        // 1. If already connected via direct UDP LAN/P2P, skip redundant HELLO when params are unchanged!
        if (udpRemote.isConnected()) {
            if (!udpRemote.hasSameParams(cur.activeDisplayIndex, targetFps, targetBitrate, maxWidth)) {
                udpRemote.updateStream(cur.activeDisplayIndex, targetFps, targetBitrate, maxWidth)
            }
            return true
        }

        // 2. If already streaming over Cloud H.264 (e.g., on 4G/cellular), send non-disruptive Cloud keepalive directly!
        // Previously udpRemote.start() swallowed periodic keepalives, causing Mac's Cloud H.264 stream to expire at 90s!
        if (cur.remoteTransportLabel == "Cloud H264") {
            return startCloudH264Stream()
        }

        // 3. Try UDP LAN + STUN UDP P2P first; falls back automatically to Cloud H.264 WS if blocked!
        if (node.lanToken.isNotBlank()) {
            udpRemote.start(
                lanAddrs = node.lanAddrs,
                lanToken = node.lanToken,
                display = cur.activeDisplayIndex,
                fps = targetFps,
                bitrateKbps = targetBitrate,
                maxWidth = maxWidth
            )
            return true
        }

        return startCloudH264Stream()
    }

    fun stopRemoteStream() {
        remoteStreamWanted = false
        udpRemote.stop()
        val node = _state.value.remoteNode ?: return
        api.sendWsEnvelope(
            type = "remote.stream_stop",
            nodeId = node.id,
            payload = emptyMap<String, Any>()
        )
    }

    fun transcribeAudio(
        wavBytes: ByteArray,
        onText: (String) -> Unit,
        onError: (String) -> Unit
    ) {
        viewModelScope.launch {
            _state.update { it.copy(transcribingVoice = true) }
            api.transcribeWav(wavBytes).onSuccess { res ->
                _state.update { it.copy(transcribingVoice = false) }
                val txt = res.text.trim()
                if (txt.isNotBlank()) {
                    onText(txt)
                } else {
                    onError("没听清，请再说一次")
                }
            }.onFailure { e ->
                _state.update { it.copy(transcribingVoice = false) }
                onError("语音转写失败：${e.message}")
            }
        }
    }

    fun requestRemoteScreen(quality: Int = 55, maxWidth: Int = 1280, forceFull: Boolean = false) {
        val cur = _state.value
        val node = cur.remoteNode ?: return
        val hash = if (forceFull) "" else cur.remoteLastHash
        val disp = cur.activeDisplayIndex
        if (api.sendWsEnvelope(
                type = "remote.screen_capture",
                nodeId = node.id,
                payload = mapOf(
                    "display" to disp,
                    "quality" to quality,
                    "max_width" to maxWidth,
                    "last_hash" to hash
                )
            )
        ) {
            return
        }
        viewModelScope.launch {
            api.requestScreenCapture(node.id, disp, quality, maxWidth, hash).onFailure { e ->
                _state.update { it.copy(toast = "截屏请求失败：${e.message}") }
            }
        }
    }

    fun decideApproval(approvalId: String, approve: Boolean) {
        viewModelScope.launch {
            api.decideApproval(approvalId, if (approve) "approve" else "deny").onSuccess {
                val msg = if (approve) "已批准高危操作，节点继续执行" else "已拒绝操作并安全中止"
                _state.update { cur ->
                    cur.copy(
                        pendingApprovals = cur.pendingApprovals.filterNot { it.id == approvalId },
                        blockers = cur.blockers.filterNot { it.approvalId == approvalId }
                    )
                }
                if (!maybeAdvanceTriageForCurrent(approvalId = approvalId, doneLabel = msg)) {
                    _state.update { it.copy(toast = msg) }
                }
                refreshAll(silent = true)
            }.onFailure { e ->
                _state.update { it.copy(toast = "审批操作失败：${e.message}") }
            }
        }
    }

    fun sendRemoteInput(action: ComputerUseActionDto) {
        val cur = _state.value
        val node = cur.remoteNode
        if (node == null) {
            DiagLogger.log("input", "dropped_no_node", mapOf("action" to action.action))
            _state.update { it.copy(toast = "远控未连接目标电脑，无法执行操作") }
            return
        }
        val tagged = action.copy(display = if (action.display > 0) action.display else cur.activeDisplayIndex)
        val preferReliable = tagged.action in setOf(
            "mission_control",
            "show_desktop",
            "app_windows",
            "wake_screen",
            "lock_screen",
            "open_app"
        )
        var sentVia: String? = null
        if (preferReliable) {
            if (api.sendWsEnvelope("remote.input", node.id, tagged)) {
                sentVia = "ws"
            } else if (udpRemote.sendInput(tagged)) {
                sentVia = "udp"
            }
        } else if (udpRemote.sendInput(tagged)) {
            sentVia = "udp"
        }

        val shouldLogInput = when (tagged.action) {
            "move", "mouse_drag" -> false
            "scroll" -> {
                val now = System.currentTimeMillis()
                if (now - lastScrollDiagLogMs >= 350L) {
                    lastScrollDiagLogMs = now
                    true
                } else {
                    false
                }
            }
            else -> true
        }
        if (shouldLogInput) {
            val fields = mutableMapOf<String, Any?>(
                "disp" to tagged.display,
                "x" to String.format("%.3f", tagged.xNorm),
                "y" to String.format("%.3f", tagged.yNorm),
                "via" to (sentVia ?: "ws_or_http")
            )
            if (tagged.action == "scroll") {
                fields["dy"] = tagged.deltaY
                if (tagged.deltaX != 0) fields["dx"] = tagged.deltaX
            }
            DiagLogger.log("input", tagged.action, fields)
        }
        if (sentVia == "udp") {
            return
        }
        if (sentVia == "ws") {
            maybeRecoverCloudH264(cur)
            return
        }
        // Backpressure guard on Cloud WS: never let intermediate move/mouse_drag packets pile up in
        // OkHttp's TCP send queue on weak 4G/5G (discrete mouse_down / mouse_up / click always send).
        val isContinuousMove = tagged.action == "move" || tagged.action == "mouse_drag"
        if (isContinuousMove && api.wsQueuedBytes() > 16_384L) {
            return
        }
        if (api.sendWsEnvelope("remote.input", node.id, tagged)) {
            maybeRecoverCloudH264(cur)
            return
        }
        viewModelScope.launch {
            api.sendRemoteInput(node.id, tagged).onFailure { e ->
                DiagLogger.log("input", "http_err", mapOf("action" to tagged.action, "err" to e.message))
                _state.update { it.copy(toast = "远控指令失败：${e.message}") }
            }
        }
    }

    private fun maybeRecoverCloudH264(cur: VisorUiState) {
        // Recover a stalled Cloud H.264 stream while the user is interacting.
        val now = System.currentTimeMillis()
        if (remoteStreamWanted && cur.remoteUsingH264 && lastH264FrameAtMs > 0L &&
            now - lastH264FrameAtMs > 3800L && now - lastCloudRecoverAtMs > 4500L
        ) {
            lastCloudRecoverAtMs = now
            DiagLogger.log("stream", "cloud_h264_auto_recover", mapOf("stale_ms" to (now - lastH264FrameAtMs)))
            startCloudH264Stream()
        }
    }

    fun execRemoteTerminal(command: String) {
        val node = _state.value.remoteNode ?: return
        if (command.isBlank()) return
        _state.update { it.copy(remoteTermLog = it.remoteTermLog + "\n$ $command\n") }
        viewModelScope.launch {
            api.runRemoteTerm(node.id, command.trim()).onFailure { e ->
                _state.update { cur ->
                    cur.copy(remoteTermLog = cur.remoteTermLog + "[error] ${e.message}\n")
                }
            }
        }
    }

    fun generatePairCode() {
        viewModelScope.launch {
            api.createPairCode().onSuccess { pc ->
                _state.update { it.copy(pairCode = pc, toast = "配对码 ${pc.code} 已生成（15 分钟有效）") }
            }.onFailure { e ->
                _state.update { it.copy(toast = "生成配对码失败：${e.message}") }
            }
        }
    }

    fun selectDispatchComputers(ids: Set<String>) {
        projectSelectionVersion++
        _state.update { it.selectComputers(ids) }
    }

    fun loadFleetReport(period: String = "all") {
        viewModelScope.launch {
            api.getNodeReport(period).onSuccess { rep ->
                _state.update { cur ->
                    cur.copy(fleetReport = rep, fleetReportExpanded = true)
                }
            }.onFailure { e ->
                _state.update { it.copy(toast = "获取战报失败：${e.message}") }
            }
        }
    }

    fun dismissFleetReport() {
        _state.update { it.copy(fleetReport = null, fleetReportExpanded = false) }
    }

    fun clearPlannerNote() {
        _state.update { it.copy(lastPlannerNote = "") }
    }

    fun optimizeDispatchPrompt(
        command: String,
        preferredTool: String = "auto",
        preferredExecutor: String = "auto",
        onResult: (OptimizePromptResponse) -> Unit,
        onError: (String) -> Unit
    ): kotlinx.coroutines.Job {
        val clean = command.trim()
        if (clean.isBlank()) {
            onError("请先输入需要优化的任务内容")
            return kotlinx.coroutines.Job().apply { complete() }
        }
        val activeProj = _state.value.selectedProject
        return viewModelScope.launch {
            api.optimizePrompt(
                OptimizePromptRequest(
                    command = clean,
                    preferredTool = preferredTool,
                    preferredExecutor = preferredExecutor,
                    projectId = activeProj?.id.orEmpty(),
                    projectName = activeProj?.name.orEmpty(),
                    workingDir = activeProj?.path.orEmpty()
                )
            ).onSuccess { res ->
                if (res.optimizedPrompt.isBlank()) {
                    onError("未获取到优化后的提示词")
                } else {
                    onResult(res)
                }
            }.onFailure { e ->
                onError(e.message ?: "优化提示词失败")
            }
        }
    }

    private var askSession = ""
    private var askProject: LocalProjectDto? = null

    fun askWithoutDispatch(text: String, complete: (Boolean) -> Unit) {
        if (_state.value.sendingCommand || text.isBlank()) return complete(false)
        val owner = drafts
        val project = _state.value.selectedProject
        val session = if (project == askProject) askSession else ""
        val message = if (project == null) text else "当前项目「${project.name}」\n$text"
        _state.update { it.copy(sendingCommand = true) }
        viewModelScope.launch {
            // The controller can dispatch even when directDispatch is false. Never fall back to it.
            companionRepo.sendMessage(CompanionRole.ASSISTANT, session, message)
                .mapCatching { result -> result.also { require(it.replyMessage.content.isNotBlank()) } }
                .onSuccess { result ->
                    if (owner !== drafts) return@onSuccess
                    askProject = project
                    askSession = result.session?.id ?: result.replyMessage.sessionId
                    _state.update { it.copy(sendingCommand = false, lastPlannerNote = result.replyMessage.content) }
                    complete(true)
                }.onFailure {
                    if (owner !== drafts) return@onFailure
                    complete(false)
                    _state.update { it.copy(sendingCommand = false, toast = "问答失败，已保留输入") }
                }
        }
    }

    fun sendControllerCommand(
        command: String,
        preferredTool: String = "auto",
        preferredExecutor: String = "auto",
        requiresConfirm: Boolean = false,
        fromRemote: Boolean = false,
        activeDisplay: Int = 0,
        pointerX: Double = 0.0,
        pointerY: Double = 0.0,
        attachmentIds: List<String> = emptyList(),
        directDispatch: Boolean = false,
        onResult: (String) -> Unit = {},
        onTaskCreated: (String) -> Unit = {},
        complete: (Boolean) -> Unit = {}
    ) {
        val cleanCmd = command.trim()
        if ((cleanCmd.isBlank() && attachmentIds.isEmpty()) || _state.value.sendingCommand) {
            onResult("请等待当前请求结束")
            return complete(false)
        }
        if (attachmentIds.isEmpty() && isVoiceReportIntent(cleanCmd)) {
            uploadDiagnosticReport(note = cleanCmd, trigger = "voice_report", onDone = onResult, onSaved = complete)
            return
        }
        val curSnap = _state.value
        val remoteNodeId = curSnap.remoteNode?.id.orEmpty()
        if (fromRemote && remoteNodeId.isBlank()) {
            onResult("远控已断开，请重新连接后再发送")
            return complete(false)
        }
        val activeProj = curSnap.selectedProject?.takeIf { project ->
            !fromRemote || project.nodeId.isBlank() || project.nodeId == remoteNodeId
        }
        val targetNodes = if (fromRemote) {
            listOf(remoteNodeId)
        } else {
            curSnap.selectedNodeIds.toList().ifEmpty {
                listOfNotNull(activeProj?.nodeId?.takeIf { it.isNotBlank() } ?: curSnap.remoteNode?.id)
            }
        }
        val request = ControllerCommandRequest(
            command = cleanCmd, preferredTool = preferredTool, preferredExecutor = preferredExecutor,
            targetNodeIds = targetNodes, projectId = activeProj?.id.orEmpty(),
            projectName = activeProj?.name.orEmpty(), workingDir = activeProj?.path.orEmpty(),
            directDispatch = directDispatch || (!fromRemote && (preferredTool != "auto" ||
                preferredExecutor != "auto" || activeProj != null || attachmentIds.isNotEmpty())),
            requiresConfirm = requiresConfirm, fromRemote = fromRemote, activeDisplay = activeDisplay,
            pointerX = pointerX, pointerY = pointerY, attachmentIds = attachmentIds,
            forceNewSession = curSnap.forceNewSession,
            sourceTodoId = if (fromRemote) "" else curSnap.stagedTodo?.todoId.orEmpty(),
            model = if (preferredTool == "omp") curSnap.selectedOmpModel else ""
        )
        submitCommandRequest(request, curSnap, onResult, onTaskCreated, complete)
    }

    fun dismissHomeReceipts() {
        _state.update { it.copy(homeReceipts = emptyList()) }
    }

    fun sendHomeCommand(request: ControllerCommandRequest, onCreated: (String) -> Unit, complete: (Boolean) -> Unit) {
        val current = _state.value
        val draft = drafts.main
        if (current.sendingCommand || draft.mode != "agent" || current.homeCommand(draft) != request) {
            _state.update { it.copy(toast = "发送内容或目标已变化，请核对后发送") }
            return complete(false)
        }
        draft.failedDispatch = null
        if (request.attachmentIds.isEmpty() && isVoiceReportIntent(request.command)) {
            uploadDiagnosticReport(note = request.command, trigger = "voice_report", onDone = {}, onSaved = complete)
            return
        }
        submitCommandRequest(request, current, {}, onCreated, complete, draft)
    }

    private fun submitCommandRequest(
        request: ControllerCommandRequest,
        curSnap: VisorUiState,
        onResult: (String) -> Unit,
        onTaskCreated: (String) -> Unit,
        complete: (Boolean) -> Unit,
        draft: ComposerDraft? = null
    ) {
        val fromRemote = request.fromRemote
        val selectionVersionAtSend = projectSelectionVersion
        val effectiveDirect = request.directDispatch
        val stagedTodoId = request.sourceTodoId
        fun reportIssue(issue: DispatchIssue) {
            if (draft != null && draft.mode == "agent" && _state.value.homeCommand(draft) == request) {
                draft.failedDispatch = request to issue
            }
        }
        _state.update { it.copy(sendingCommand = true) }
        viewModelScope.launch {
            api.sendControllerCommand(request).onSuccess { resp ->
                val created = resp.task?.takeIf { it.id.isNotBlank() }
                val accepted = commandAccepted(effectiveDirect, resp.action, created?.id)
                val isConversationalOnly = created == null && resp.openRemoteNodeId.isBlank()
                val receipt = resp.dispatchReceipt(_state.value.nodes)
                val homeReceipt = if (draft != null) resp.homeReceipt(effectiveDirect) else null
                val canApplyProjectReply = accepted && !fromRemote && projectSelectionVersion == selectionVersionAtSend
                val projectReplySkipped = !fromRemote && !canApplyProjectReply && (resp.clearProject || resp.selectedProject != null)
                val note = when {
                    projectReplySkipped -> "已保留手动设置的项目和节点。"
                    resp.explanation.isNotBlank() -> resp.explanation
                    resp.openRemoteNodeId.isNotBlank() -> "正在打开远控"
                    else -> receipt
                }
                _state.update { cur ->
                    val nextTasks = if (created != null) {
                        cur.tasks.withCreatedTask(created)
                    } else cur.tasks
                    val isAgentTask = created != null && created.kind != "manual"
                    val realToast = when {
                        cur.remoteNode != null || homeReceipt != null -> null
                        created != null || resp.action == "chat_reply" -> receipt
                        else -> null
                    }
                    val next = if (canApplyProjectReply) cur.applyProjectReply(resp) else cur
                    next.copy(
                        sendingCommand = false,
                        tasks = nextTasks,
                        homeReceipts = homeReceipt?.let { cur.homeReceipts.record(it) } ?: cur.homeReceipts,
                        stagedTodo = if (created != null && stagedTodoId.isNotBlank() &&
                            next.stagedTodo?.nonce == curSnap.stagedTodo?.nonce) null else next.stagedTodo,
                        selectedDispatchTaskId = if (isAgentTask) created?.id else cur.selectedDispatchTaskId,
                        lastPlannerNote = if (isConversationalOnly && accepted) note else "",
                        toast = if (accepted) realToast else null
                    )
                }
                if (!accepted) reportIssue(DispatchIssue.UNKNOWN)
                if (created != null && (draft == null || homeReceipt != null)) {
                    onTaskCreated(created.id)
                }
                complete(accepted)
                onResult(note)
                if (resp.openRemoteNodeId.isNotBlank()) {
                    val target = _state.value.nodes.firstOrNull { it.id == resp.openRemoteNodeId }
                    if (target != null) {
                        openRemoteControl(target)
                    }
                }
                if (resp.action in setOf("confirm_task", "cancel_task", "review_subtask", "retry_failed", "decide_approval", "create_todo")) {
                    refreshAll()
                }
            }.onFailure { e ->
                val issue = dispatchIssue(e)
                reportIssue(issue)
                val errMsg = if (draft != null) issue.message else "主控执行失败：${e.message}"
                _state.update { it.copy(sendingCommand = false, toast = if (it.remoteNode != null || draft?.failedDispatch != null) null else errMsg) }
                complete(false)
                onResult(errMsg)
            }
        }
    }

    fun saveBrainSettings(dto: BrainSettingsDto) {
        viewModelScope.launch {
            api.saveBrainSettings(
                dto.copy(
                    baseUrl = dto.baseUrl.trim(),
                    apiKey = dto.apiKey.trim(),
                    model = dto.model.trim(),
                    visionModel = dto.visionModel.trim(),
                    visionProvider = dto.visionProvider.trim().ifBlank { "auto" },
                    visionBaseUrl = dto.visionBaseUrl.trim(),
                    visionApiKey = dto.visionApiKey.trim(),
                    visionMaxSteps = dto.visionMaxSteps.coerceIn(1, 30)
                )
            ).onSuccess { saved ->
                _state.update { it.copy(brainSettings = saved, toast = "主控 AI 与 Computer Use 视觉模型配置已保存") }
                loadCompanionWorkspace(CompanionRole.MENTOR, silent = true)
                loadCompanionWorkspace(CompanionRole.ASSISTANT, silent = true)
            }.onFailure { e ->
                _state.update { it.copy(toast = "保存配置失败：${e.message}") }
            }
        }
    }

    private fun upsertTask(task: TaskDto) {
        _state.update { cur ->
            val list = cur.tasks.toMutableList()
            val idx = list.indexOfFirst { it.id == task.id }
            if (idx >= 0) list[idx] = task else list.add(0, task)
            cur.withTaskUpdates(list)
        }
    }

    private fun handleWsEvent(env: WSEnvelope) {
        when (env.type) {
            "event.node_updated" -> {
                val node = api.parsePayload(env, NodeDto::class.java) ?: return
                _state.update { cur ->
                    val list = cur.nodes.toMutableList()
                    val idx = list.indexOfFirst { it.id == node.id }
                    if (idx >= 0) list[idx] = node else list.add(node)
                    val updatedRemote = if (cur.remoteNode?.id == node.id) node else cur.remoteNode
                    cur.copy(nodes = list, remoteNode = updatedRemote)
                }
            }

            "event.task_updated" -> {
                val task = api.parsePayload(env, TaskDto::class.java) ?: return
                upsertTask(task)
                task.subtasks.forEach { notifyChange(task, it) }
                scheduleProjectUpdate(task.id, task)
            }

            "event.project_todo_runner_updated" -> {
                val activeKey = _state.value.activeProjectKey
                if (activeKey.isNotBlank()) {
                    loadProjectDetail(activeKey, silent = true)
                }
                refreshProjectsOverview(silent = true)
            }

            "event.task_deleted" -> {
                if (env.taskId.isNotBlank()) {
                    scheduleProjectUpdate(env.taskId)
                    _state.update { cur -> cur.copy(tasks = cur.tasks.filterNot { it.id == env.taskId }) }
                } else {
                    refreshAll(silent = true)
                }
            }

            "event.subtask_updated" -> {
                val sub = api.parsePayload(env, SubTaskDto::class.java) ?: return
                val finishedNote = when (sub.status) {
                    "pending_review" -> "${sub.nodeName.ifBlank { "节点" }}已执行完成：${sub.summary.ifBlank { sub.title }}"
                    "done" -> "${sub.nodeName.ifBlank { "节点" }}任务已完成：${sub.summary.ifBlank { sub.title }}"
                    "failed", "blocked" -> "${sub.nodeName.ifBlank { "节点" }}执行失败：${sub.summary.ifBlank { sub.title }}"
                    else -> ""
                }
                _state.update { cur ->
                    val updatedTasks = cur.tasks.map { t ->
                        if (t.id != sub.taskId) t
                        else {
                            val subs = t.subtasks.map { if (it.id == sub.id) sub else it }
                            t.copy(
                                subtasks = subs,
                                completedCount = subs.count { it.status == "done" },
                                totalCount = subs.size
                            )
                        }
                    }
                    cur.withTaskUpdates(updatedTasks)
                }
                _state.value.tasks.firstOrNull { it.id == sub.taskId }?.let { notifyChange(it, sub) }
                scheduleProjectUpdate(sub.taskId)
                if (_state.value.activeThread?.subTaskId == sub.id) {
                    loadRuns(sub.id)
                }
                if (finishedNote.isNotBlank() && _state.value.voiceLiveOpen && _state.value.voiceLiveAutoAnnounce) {
                    val key = "${sub.id}:${sub.status}:${sub.updatedAt}"
                    if (key != lastAnnouncedKey) {
                        lastAnnouncedKey = key
                        val spoken = when (sub.status) {
                            "pending_review" -> "向你汇报：${sub.nodeName.ifBlank { "电脑" }}刚刚完成了「${sub.title}」，结果是：${sub.summary.take(120)}。说「验收通过」即可确认。"
                            "done" -> {
                                val res = sub.summary.take(120)
                                if (res.isNotBlank()) "向你汇报：${sub.nodeName.ifBlank { "电脑" }}完成了「${sub.title}」，结果是：$res"
                                else "向你汇报：${sub.nodeName.ifBlank { "电脑" }}任务「${sub.title}」已完成。"
                            }
                            else -> "提醒一下：${sub.nodeName.ifBlank { "电脑" }}执行「${sub.title}」失败了，需要我帮你重派吗？"
                        }
                        pushLiveAssistantReply(spoken, isProactive = true)
                    }
                }
            }

            "event.run_log" -> {
                val logEvent = api.parsePayload(env, RunLogEventDto::class.java) ?: return
                val subId = env.subTaskId
                _state.update { cur ->
                    val latest = cur.subtask(subId)?.latestRunId.orEmpty()
                    if (latest.isNotBlank() && env.runId.isNotBlank() && latest != env.runId) return@update cur
                    val nextMap = if (subId.isNotBlank()) {
                        val updated = ((cur.liveSubTaskLogs[subId].orEmpty()) + logEvent.chunk).takeLast(12000)
                        cur.liveSubTaskLogs + (subId to updated)
                    } else cur.liveSubTaskLogs
                    val nextBuf = if (cur.activeThread?.subTaskId == subId && subId.isNotBlank()) {
                        (cur.liveLogBuffer + logEvent.chunk).takeLast(16000)
                    } else cur.liveLogBuffer
                    val times = if (subId.isNotBlank() && logEvent.chunk.isNotBlank() &&
                        env.timestamp > (cur.liveLogTimes[subId] ?: 0L)
                    ) cur.liveLogTimes + (subId to env.timestamp) else cur.liveLogTimes
                    cur.copy(liveSubTaskLogs = nextMap, liveLogBuffer = nextBuf, liveLogTimes = times)
                }
            }

            "event.thread_message" -> {
                val msg = api.parsePayload(env, ThreadMessageDto::class.java) ?: return
                val msgScopeKey = threadScopeKey(msg.nodeId, msg.taskId, msg.subTaskId)
                _state.update { cur ->
                    val nextMap = cur.threadMessagesByKey.toMutableMap()
                    fun appendDedup(list: List<ThreadMessageDto>): List<ThreadMessageDto> {
                        if (list.any { it.id == msg.id }) return list
                        val withoutMatchedOptimistic = if (msg.sender == "controller") {
                            val idx = list.indexOfFirst {
                                it.id.startsWith("local_msg_") && it.content.trim() == msg.content.trim()
                            }
                            if (idx >= 0) list.filterIndexed { i, _ -> i != idx } else list
                        } else list
                        return withoutMatchedOptimistic + msg
                    }
                    if (nextMap.containsKey(msgScopeKey) || cur.activeThread?.scopeKey == msgScopeKey) {
                        nextMap[msgScopeKey] = appendDedup(nextMap[msgScopeKey].orEmpty())
                    }
                    val nodeScopeKey = threadScopeKey(msg.nodeId)
                    if (nodeScopeKey != msgScopeKey && (nextMap.containsKey(nodeScopeKey) || cur.activeThread?.scopeKey == nodeScopeKey)) {
                        nextMap[nodeScopeKey] = appendDedup(nextMap[nodeScopeKey].orEmpty())
                    }
                    val curThread = cur.activeThread
                    val matchesActive = curThread != null && curThread.nodeId == msg.nodeId &&
                        (curThread.subTaskId.isBlank() || curThread.subTaskId == msg.subTaskId) &&
                        (curThread.taskId.isBlank() || curThread.taskId == msg.taskId)
                    val nextActiveMsgs = if (matchesActive) appendDedup(cur.threadMessages) else cur.threadMessages
                    cur.copy(
                        threadMessagesByKey = nextMap,
                        recentReplies = if (msg.subTaskId.isNotBlank() && msg.sender !in setOf("system", "controller") &&
                            msg.msgType != "artifact" && msg.content.isNotBlank() &&
                            cur.activeThread?.scopeKey != msgScopeKey && !com.visor.app.ui.screens.isDesktopHandoffPlaceholder(msg.content))
                            ((cur.recentReplies - msgScopeKey) + (msgScopeKey to msg)).entries.toList().takeLast(30)
                                .associate { it.key to it.value } else cur.recentReplies,
                        threadMessages = nextActiveMsgs
                    )
                }
            }

            "event.approval_requested" -> {
                val apr = api.parsePayload(env, ApprovalDto::class.java) ?: return
                _state.update { cur ->
                    val next = listOf(apr) + cur.pendingApprovals.filterNot { it.id == apr.id }
                    cur.copy(
                        pendingApprovals = next,
                        toast = "节点 ${apr.nodeName.ifBlank { apr.nodeId }} 请求高危操作审批"
                    )
                }
                if (!appInForeground) {
                    TaskNotificationHelper.notifyTaskEvent(
                        getApplication(),
                        "apr_${apr.id}",
                        "需要审批 · ${apr.nodeName.ifBlank { "主力Mac" }}",
                        "${apr.description.ifBlank { "高危操作" }}：${apr.commandPreview.take(140)}"
                    )
                }
                if (_state.value.voiceLiveOpen && _state.value.voiceLiveAutoAnnounce) {
                    val key = "apr:${apr.id}"
                    if (key != lastAnnouncedKey) {
                        lastAnnouncedKey = key
                        pushLiveAssistantReply(
                            "注意，${apr.nodeName.ifBlank { "电脑" }}请求执行高危操作：${apr.description.ifBlank { apr.commandPreview }}。需要你审批，请直接说批准或拒绝。",
                            isProactive = true
                        )
                    }
                }
            }

            "event.approval_decided" -> {
                val apr = api.parsePayload(env, ApprovalDto::class.java) ?: return
                _state.update { cur ->
                    cur.copy(pendingApprovals = cur.pendingApprovals.filterNot { it.id == apr.id })
                }
            }

            "event.screenshot_policy_updated" -> {
                val pol = api.parsePayload(env, ScreenshotPolicyConfigDto::class.java) ?: return
                _state.update { it.copy(screenshotPolicy = pol) }
            }

            "event.blocker_updated" -> {
                refreshBlockers()
            }

            "webrtc.signal" -> {
                if (_state.value.remoteNode?.id != env.nodeId) return
                val obj = env.payload?.asJsonObject ?: return
                val kind = obj.get("kind")?.asString.orEmpty()
                if (kind == "udp_p2p_answer") {
                    val peerAddr = obj.get("peer_addr")?.asString.orEmpty()
                    if (peerAddr.isNotBlank()) {
                        udpRemote.handleP2PAnswer(peerAddr)
                    }
                }
            }

            "event.remote_screen" -> {
                if (_state.value.remoteNode?.id != env.nodeId) return
                val frame = api.parsePayload(env, RemoteScreenFrameDto::class.java) ?: return
                if (frame.displays.isNotEmpty()) {
                    _state.update { it.copy(remoteDisplays = frame.displays) }
                }
                if (frame.display > 0 && frame.display != _state.value.activeDisplayIndex) return
                if (frame.unchanged || frame.dataB64.isBlank()) return

                // Hardware H.264 Cloud Relay frame
                if (frame.format.equals("h264", ignoreCase = true)) {
                    val bytes = runCatching { Base64.decode(frame.dataB64, Base64.DEFAULT) }.getOrNull() ?: return
                    lastH264FrameAtMs = System.currentTimeMillis()
                    h264Decoder.feedFrame(bytes, frame.keyFrame)
                    cloudFrameCount++
                    cloudByteCount += bytes.size
                    val now = System.currentTimeMillis()
                    if (cloudStatTick == 0L) cloudStatTick = now
                    if (now - cloudStatTick >= 1000L) {
                        val elapsed = (now - cloudStatTick).coerceAtLeast(1L)
                        val fps = cloudFrameCount
                        val kbps = ((cloudByteCount * 8L) / elapsed).toInt()
                        cloudFrameCount = 0
                        cloudByteCount = 0
                        cloudStatTick = now
                        _state.update {
                            it.copy(
                                remoteUsingH264 = true,
                                remoteTransportLabel = "Cloud H264",
                                remoteLiveFps = fps,
                                remoteLiveKbps = kbps,
                                remoteScreenWidth = if (frame.width > 0) frame.width else it.remoteScreenWidth,
                                remoteScreenHeight = if (frame.height > 0) frame.height else it.remoteScreenHeight
                            )
                        }
                    } else if (!_state.value.remoteUsingH264 || _state.value.remoteScreenWidth == 0) {
                        _state.update {
                            it.copy(
                                remoteUsingH264 = true,
                                remoteScreenWidth = if (frame.width > 0) frame.width else it.remoteScreenWidth,
                                remoteScreenHeight = if (frame.height > 0) frame.height else it.remoteScreenHeight
                            )
                        }
                    }
                    return
                }

                pendingScreenFrame.set(frame)
                if (decodingScreen.compareAndSet(false, true)) {
                    viewModelScope.launch(Dispatchers.Default) {
                        try {
                            while (true) {
                                val next = pendingScreenFrame.getAndSet(null) ?: break
                                val bmp = runCatching {
                                    val bytes = Base64.decode(next.dataB64, Base64.DEFAULT)
                                    BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
                                }.getOrNull()
                                if (bmp != null) {
                                    val nowMs = System.currentTimeMillis()
                                    val h264Stale = !udpRemote.isConnected() && (nowMs - lastH264FrameAtMs > 2500L)
                                    _state.update {
                                        it.copy(
                                            remoteScreenBitmap = bmp,
                                            remoteUsingH264 = if (h264Stale) false else it.remoteUsingH264,
                                            remoteScreenWidth = next.width,
                                            remoteScreenHeight = next.height,
                                            remoteCapturedAt = next.capturedAt,
                                            remoteLastHash = next.frameHash,
                                            remoteDisplays = if (next.displays.isNotEmpty()) next.displays else it.remoteDisplays
                                        )
                                    }
                                    if (h264Stale && remoteStreamWanted && nowMs - lastCloudRecoverAtMs > 6000L) {
                                        lastCloudRecoverAtMs = nowMs
                                        startCloudH264Stream()
                                    }
                                }
                            }
                        } finally {
                            decodingScreen.set(false)
                            if (pendingScreenFrame.get() != null) {
                                // Drain any frame that arrived just as we exited
                                val tail = pendingScreenFrame.getAndSet(null)
                                if (tail != null) {
                                    runCatching {
                                        val bytes = Base64.decode(tail.dataB64, Base64.DEFAULT)
                                        BitmapFactory.decodeByteArray(bytes, 0, bytes.size)
                                    }.getOrNull()?.let { bmp ->
                                        _state.update {
                                            it.copy(
                                                remoteScreenBitmap = bmp,
                                                remoteScreenWidth = tail.width,
                                                remoteScreenHeight = tail.height,
                                                remoteCapturedAt = tail.capturedAt,
                                                remoteLastHash = tail.frameHash
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }

            "event.remote_action_result" -> {
                if (_state.value.remoteNode?.id != env.nodeId) return
                val obj = env.payload?.asJsonObject ?: return
                val ok = obj.get("ok")?.asBoolean ?: true
                val errText = obj.get("error")?.asString.orEmpty()
                if (!ok && errText.isNotBlank()) {
                    val friendly = if (errText.contains("NEED_ACCESSIBILITY") || errText.contains("Accessibility")) {
                        "电脑未开启辅助功能权限：请在 Mac 系统设置 → 隐私与安全性 → 辅助功能 中勾选 Visor"
                    } else {
                        "远控执行失败：$errText"
                    }
                    _state.update { it.copy(toast = friendly) }
                }
            }

            "event.remote_term" -> {
                if (_state.value.remoteNode?.id != env.nodeId) return
                val out = api.parsePayload(env, RemoteTermOutputDto::class.java) ?: return
                _state.update { cur ->
                    val extra = buildString {
                        if (out.chunk.isNotEmpty()) append(out.chunk)
                        if (out.done) append("[exit=${out.exitCode}]\n")
                    }
                    cur.copy(remoteTermLog = cur.remoteTermLog + extra)
                }
            }

            "event.clipboard_updated" -> {
                val item = api.parsePayload(env, ClipboardItemDto::class.java) ?: return
                handleRemoteClipboardUpdated(item)
            }

            "event.clipboard_cleared" -> {
                val ev = api.parsePayload(env, ClipboardClearedEventDto::class.java)
                val deletedId = ev?.deletedId.orEmpty()
                _state.update { cur ->
                    if (deletedId.isBlank()) {
                        cur.copy(clipboardItems = emptyList(), clipboardUnread = 0)
                    } else {
                        cur.copy(clipboardItems = cur.clipboardItems.filterNot { it.id == deletedId })
                    }
                }
            }
        }
    }

    private fun currentCompanionPane(role: CompanionRole): CompanionPaneState = when (role) {
        CompanionRole.ASSISTANT -> _state.value.assistantState
        CompanionRole.MENTOR -> _state.value.mentorState
    }

    private fun updateCompanionPane(
        role: CompanionRole,
        transform: (CompanionPaneState) -> CompanionPaneState
    ) {
        _state.update { cur ->
            when (role) {
                CompanionRole.ASSISTANT -> cur.copy(assistantState = transform(cur.assistantState))
                CompanionRole.MENTOR -> cur.copy(mentorState = transform(cur.mentorState))
            }
        }
    }

    fun loadCompanionWorkspace(role: CompanionRole, silent: Boolean = false) {
        viewModelScope.launch {
            updateCompanionPane(role) {
                it.copy(
                    loading = if (silent) it.loading else true,
                    error = if (silent) it.error else null
                )
            }
            val (ctxRes, sessRes) = coroutineScope {
                val c = async { companionRepo.getContext(role) }
                val s = async { companionRepo.listSessions(role) }
                c.await() to s.await()
            }
            val combinedErr = sessRes.exceptionOrNull()?.message ?: ctxRes.exceptionOrNull()?.message
            updateCompanionPane(role) { pane ->
                val nextSessions = sessRes.getOrElse { pane.sessions }
                val nextCtx = ctxRes.getOrElse { pane.context }
                val nextGuides = ctxRes.getOrNull()?.guideCards ?: pane.guideCards
                val activeStillExists = pane.activeSessionId == null || nextSessions.any { it.id == pane.activeSessionId }
                pane.copy(
                    sessions = nextSessions,
                    activeSessionId = if (activeStillExists) pane.activeSessionId else null,
                    messages = if (activeStillExists) pane.messages else emptyList(),
                    context = nextCtx,
                    guideCards = nextGuides,
                    sessionsLoaded = pane.sessionsLoaded || sessRes.isSuccess || ctxRes.isSuccess,
                    loading = false,
                    error = combinedErr
                )
            }
        }
    }

    fun retryLoadCompanion(role: CompanionRole) {
        val activeId = currentCompanionPane(role).activeSessionId
        loadCompanionWorkspace(role, silent = false)
        if (!activeId.isNullOrBlank()) {
            selectCompanionSession(role, activeId)
        }
    }

    fun selectCompanionSession(role: CompanionRole, sessionId: String) {
        updateCompanionPane(role) {
            it.copy(
                activeSessionId = sessionId,
                messages = if (it.activeSessionId == sessionId) it.messages else emptyList(),
                messagesLoading = true,
                error = null,
                sendError = null,
                failedDraft = null
            )
        }
        viewModelScope.launch {
            companionRepo.getMessages(sessionId).onSuccess { messages ->
                updateCompanionPane(role) { pane ->
                    if (pane.activeSessionId == sessionId) {
                        pane.copy(messages = messages, messagesLoading = false, error = null)
                    } else {
                        pane
                    }
                }
            }.onFailure { err ->
                updateCompanionPane(role) { pane ->
                    if (pane.activeSessionId == sessionId) {
                        pane.copy(
                            messagesLoading = false,
                            error = err.message ?: "读取对话记录失败，请点击重试"
                        )
                    } else {
                        pane
                    }
                }
            }
        }
    }

    fun startNewCompanionSession(role: CompanionRole) {
        updateCompanionPane(role) {
            it.copy(
                activeSessionId = null,
                messages = emptyList(),
                messagesLoading = false,
                error = null,
                sendError = null,
                failedDraft = null
            )
        }
        loadCompanionWorkspace(role, silent = true)
    }

    fun sendCompanionMessage(role: CompanionRole, rawContent: String) {
        val text = rawContent.trim()
        if (text.isBlank()) return
        val paneBefore = currentCompanionPane(role)
        if (paneBefore.sending) return

        val targetSessionId = paneBefore.activeSessionId.orEmpty()
        val tempId = "temp_${System.nanoTime()}"
        val optimisticMsg = CompanionMessageDto(
            id = tempId,
            sessionId = targetSessionId,
            role = CompanionMessageRole.USER.apiValue,
            content = text,
            createdAt = System.currentTimeMillis() / 1000L,
            status = CompanionMessageStatus.SENDING.apiValue
        )

        updateCompanionPane(role) { pane ->
            pane.copy(
                messages = pane.messages + optimisticMsg,
                sending = true,
                error = null,
                sendError = null,
                failedDraft = null
            )
        }

        viewModelScope.launch {
            companionRepo.sendMessage(role = role, sessionId = targetSessionId, content = text)
                .onSuccess { resp ->
                    val nextSessionId = resp.session?.id?.takeIf { it.isNotBlank() }
                        ?: resp.replyMessage.sessionId
                    updateCompanionPane(role) { pane ->
                        val nextMessages = resp.session?.messages?.takeIf { it.isNotEmpty() } ?: (
                            pane.messages.filterNot { it.id == tempId } +
                                listOf(resp.userMessage, resp.replyMessage)
                            )
                        val updatedList = resp.session?.let { s ->
                            listOf(s.copy(messages = emptyList())) + pane.sessions.filterNot { it.id == s.id }
                        } ?: pane.sessions
                        pane.copy(
                            sessions = updatedList,
                            activeSessionId = nextSessionId,
                            messages = nextMessages,
                            sessionsLoaded = true,
                            sending = false,
                            error = null,
                            sendError = null,
                            failedDraft = null
                        )
                    }
                    // Refresh real server sessions & context metrics in the background
                    loadCompanionWorkspace(role, silent = true)
                }
                .onFailure { err ->
                    DiagLogger.log("companion", "send_err", mapOf("role" to role.apiValue, "err" to err.message))
                    updateCompanionPane(role) { pane ->
                        pane.copy(
                            messages = pane.messages.filterNot { it.id == tempId },
                            sending = false,
                            sendError = err.message ?: "请求失败，请检查网络连接或大模型配置后重试",
                            failedDraft = text
                        )
                    }
                }
        }
    }

    fun retrySendCompanionMessage(role: CompanionRole) {
        val draft = currentCompanionPane(role).failedDraft?.trim().orEmpty()
        if (draft.isNotBlank()) {
            sendCompanionMessage(role, draft)
        }
    }

    fun dismissCompanionSendError(role: CompanionRole) {
        updateCompanionPane(role) { it.copy(sendError = null, failedDraft = null) }
    }

    fun deleteCompanionSession(role: CompanionRole, sessionId: String) {
        viewModelScope.launch {
            companionRepo.deleteSession(sessionId).onSuccess {
                updateCompanionPane(role) { pane ->
                    val deletedActive = pane.activeSessionId == sessionId
                    pane.copy(
                        sessions = pane.sessions.filterNot { it.id == sessionId },
                        activeSessionId = if (deletedActive) null else pane.activeSessionId,
                        messages = if (deletedActive) emptyList() else pane.messages,
                        sendError = if (deletedActive) null else pane.sendError,
                        failedDraft = if (deletedActive) null else pane.failedDraft
                    )
                }
                loadCompanionWorkspace(role, silent = true)
            }.onFailure { err ->
                updateCompanionPane(role) { it.copy(error = err.message ?: "删除会话失败") }
            }
        }
    }

    fun clearCompanionError(role: CompanionRole) {
        updateCompanionPane(role) { it.copy(error = null) }
    }

    fun createMentorGoal(
        title: String,
        description: String,
        category: String,
        progress: Int,
        onDone: () -> Unit = {}
    ) {
        val cleanTitle = title.trim()
        if (cleanTitle.isEmpty()) return
        viewModelScope.launch {
            updateCompanionPane(CompanionRole.MENTOR) { it.copy(savingGoal = true, error = null) }
            companionRepo.createGrowthGoal(
                CreateGrowthGoalRequest(
                    title = cleanTitle,
                    description = description.trim(),
                    category = category.trim().ifBlank { "能力跃迁" },
                    progress = progress.coerceIn(0, 100)
                )
            ).onSuccess { created ->
                updateCompanionPane(CompanionRole.MENTOR) { it.copy(savingGoal = false) }
                _state.update { it.copy(toast = "已记录成长目标「${created.title}」") }
                onDone()
                loadCompanionWorkspace(CompanionRole.MENTOR, silent = true)
            }.onFailure { err ->
                updateCompanionPane(CompanionRole.MENTOR) {
                    it.copy(savingGoal = false, error = err.message ?: "保存成长目标失败")
                }
            }
        }
    }

    fun updateMentorGoal(
        goalId: String,
        title: String? = null,
        description: String? = null,
        category: String? = null,
        progress: Int? = null,
        status: String? = null,
        onDone: () -> Unit = {}
    ) {
        viewModelScope.launch {
            updateCompanionPane(CompanionRole.MENTOR) { it.copy(savingGoal = true, error = null) }
            companionRepo.updateGrowthGoal(
                goalId = goalId,
                req = UpdateGrowthGoalRequest(
                    title = title?.trim(),
                    description = description?.trim(),
                    category = category?.trim(),
                    progress = progress?.coerceIn(0, 100),
                    status = status
                )
            ).onSuccess {
                updateCompanionPane(CompanionRole.MENTOR) { it.copy(savingGoal = false) }
                onDone()
                loadCompanionWorkspace(CompanionRole.MENTOR, silent = true)
            }.onFailure { err ->
                updateCompanionPane(CompanionRole.MENTOR) {
                    it.copy(savingGoal = false, error = err.message ?: "更新学习进度失败")
                }
            }
        }
    }

    fun deleteMentorGoal(goalId: String) {
        viewModelScope.launch {
            updateCompanionPane(CompanionRole.MENTOR) { it.copy(savingGoal = true, error = null) }
            companionRepo.deleteGrowthGoal(goalId).onSuccess {
                updateCompanionPane(CompanionRole.MENTOR) { it.copy(savingGoal = false) }
                loadCompanionWorkspace(CompanionRole.MENTOR, silent = true)
            }.onFailure { err ->
                updateCompanionPane(CompanionRole.MENTOR) {
                    it.copy(savingGoal = false, error = err.message ?: "删除目标失败")
                }
            }
        }
    }

    // ===== Cross-Device Bidirectional Clipboard Sync =====

    fun openClipboardSheet() {
        _state.update { it.copy(clipboardSheetOpen = true, clipboardUnread = 0) }
        loadClipboardHistory(silent = false)
    }

    fun closeClipboardSheet() {
        _state.update { it.copy(clipboardSheetOpen = false) }
    }

    fun setClipboardAutoSync(enabled: Boolean) {
        prefs.clipboardAutoSync = enabled
        _state.update {
            it.copy(
                clipboardAutoSync = enabled,
                toast = if (enabled) "已开启手机与电脑剪贴板自动双向同步" else "已暂停剪贴板自动同步（仍可手动收发）"
            )
        }
        if (enabled && appInForeground) {
            onPhoneWindowFocusGained()
        }
    }

    fun loadClipboardHistory(silent: Boolean = false) {
        viewModelScope.launch {
            if (!silent) _state.update { it.copy(clipboardLoading = true) }
            api.getClipboardHistory(limit = 30).onSuccess { resp ->
                _state.update { it.copy(clipboardItems = resp.items, clipboardLoading = false) }
            }.onFailure { err ->
                _state.update {
                    it.copy(
                        clipboardLoading = false,
                        toast = if (silent) it.toast else "加载剪贴板历史失败：${err.message}"
                    )
                }
            }
        }
    }

    fun onPhoneWindowFocusGained() {
        if (!_state.value.clipboardAutoSync) return
        val pending = pendingRemoteClipboardItem
        if (pending != null) {
            pendingRemoteClipboardItem = null
            applyRemoteClipboardToPhone(pending, silent = false)
            return
        }
        scheduleAutoPushPhoneClipboard(delayMs = 220L)
    }

    fun onPrimaryClipChangedInForeground() {
        if (!appInForeground || !_state.value.clipboardAutoSync) return
        scheduleAutoPushPhoneClipboard(delayMs = 260L)
    }

    private fun scheduleAutoPushPhoneClipboard(delayMs: Long) {
        clipboardSyncJob?.cancel()
        clipboardSyncJob = viewModelScope.launch {
            kotlinx.coroutines.delay(delayMs)
            syncPhoneClipboardToMac(autoSync = true)
        }
    }

    private fun mergeClipboardItem(item: ClipboardItemDto) {
        if (item.id.isBlank()) return
        _state.update { cur ->
            val merged = (listOf(item) + cur.clipboardItems.filterNot {
                it.id == item.id || (item.sha256.isNotBlank() && it.sha256 == item.sha256)
            }).take(30)
            cur.copy(clipboardItems = merged)
        }
    }

    private fun handleRemoteClipboardUpdated(item: ClipboardItemDto) {
        mergeClipboardItem(item)
        if (item.sourceDevice.equals("android", ignoreCase = true)) return

        val unreadDelta = if (_state.value.clipboardSheetOpen) 0 else 1
        val summary = if (item.kind == "image") {
            "已同步电脑截图"
        } else {
            val snippet = (item.preview.ifBlank { item.text }).take(28)
            "已同步电脑剪贴板：$snippet"
        }
        _state.update { cur ->
            cur.copy(
                clipboardUnread = (cur.clipboardUnread + unreadDelta).coerceAtMost(99),
                clipboardLastSyncBanner = summary
            )
        }

        if (!_state.value.clipboardAutoSync) return
        if (appInForeground) {
            applyRemoteClipboardToPhone(item, silent = false)
        } else {
            pendingRemoteClipboardItem = item
        }
    }

    private fun applyRemoteClipboardToPhone(item: ClipboardItemDto, silent: Boolean = false) {
        val app = getApplication<Application>()
        viewModelScope.launch {
            val ok = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                if (item.kind == "image" && item.imageUrl.isNotBlank()) {
                    val bytes = api.downloadArtifactBytes(item.imageUrl).getOrNull() ?: return@withContext false
                    ClipboardSyncHelper.writeImageBytesToPhoneClipboard(
                        context = app,
                        itemId = item.id,
                        mimeType = item.mimeType.ifBlank { "image/png" },
                        bytes = bytes,
                        knownHash = item.sha256
                    )
                } else if (item.text.isNotEmpty()) {
                    ClipboardSyncHelper.writeTextToPhoneClipboard(app, item.text, item.sha256)
                } else {
                    false
                }
            }
            if (ok && !silent) {
                val msg = if (item.kind == "image") "已同步电脑截图到手机剪贴板" else "已同步电脑剪贴板到手机"
                _state.update { it.copy(clipboardLastSyncBanner = msg, toast = msg) }
            }
        }
    }

    fun syncPhoneClipboardToMac(
        autoSync: Boolean = false,
        alsoPaste: Boolean = false,
        targetNodeId: String? = null,
        onFeedback: ((String) -> Unit)? = null
    ) {
        val app = getApplication<Application>()
        val targetId = targetNodeId?.takeIf { it.isNotBlank() } ?: _state.value.remoteNode?.id
        viewModelScope.launch {
            val content = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                ClipboardSyncHelper.readPhoneClipboard(app, includeImage = true)
            }
            if (content == null) {
                if (!autoSync) {
                    val msg = "手机剪贴板为空（或受系统隐私保护）"
                    onFeedback?.invoke(msg) ?: _state.update { it.copy(toast = msg) }
                }
                return@launch
            }
            if (autoSync && ClipboardSyncHelper.shouldSkipAutoPush(content.sha256)) {
                return@launch
            }
            ClipboardSyncHelper.markPushed(content.sha256)
            val deviceLabel = runCatching { android.os.Build.MODEL.orEmpty().trim() }.getOrDefault("")
                .ifBlank { "Android 手机" }
            val req = when (content) {
                is LocalClipboardContent.Text -> ClipboardPushReqDto(
                    kind = "text",
                    text = content.text,
                    mimeType = "text/plain",
                    sha256 = content.sha256,
                    sourceDevice = "android",
                    sourceName = deviceLabel,
                    targetNodeId = targetId,
                    autoSync = autoSync,
                    alsoPaste = alsoPaste
                )
                is LocalClipboardContent.Image -> ClipboardPushReqDto(
                    kind = "image",
                    mimeType = content.mimeType,
                    imageB64 = content.toBase64(),
                    width = content.width,
                    height = content.height,
                    sha256 = content.sha256,
                    sourceDevice = "android",
                    sourceName = deviceLabel,
                    targetNodeId = targetId,
                    autoSync = autoSync,
                    alsoPaste = alsoPaste
                )
            }
            api.pushClipboard(req).onSuccess { resp ->
                resp.item?.let { mergeClipboardItem(it) }
                if (!autoSync) {
                    val msg = when {
                        content is LocalClipboardContent.Image && alsoPaste -> "已贴入手机截图到电脑"
                        content is LocalClipboardContent.Image -> "已推送手机图片到电脑剪贴板"
                        alsoPaste -> "已贴入手机剪贴板（${(content as LocalClipboardContent.Text).text.length}字）"
                        else -> "已推送到电脑剪贴板"
                    }
                    onFeedback?.invoke(msg) ?: _state.update { it.copy(toast = msg) }
                }
            }.onFailure { err ->
                if (!autoSync) {
                    val msg = "推送剪贴板失败：${err.message}"
                    onFeedback?.invoke(msg) ?: _state.update { it.copy(toast = msg) }
                }
            }
        }
    }

    fun pushTextToClipboard(text: String, targetNodeId: String? = null, alsoPaste: Boolean = false) {
        val clean = text.trim()
        if (clean.isEmpty()) return
        val bytes = clean.toByteArray(Charsets.UTF_8)
        if (bytes.size > ClipboardSyncHelper.MAX_TEXT_BYTES) {
            _state.update { it.copy(toast = "文本超过 256KB 上限") }
            return
        }
        val hash = ClipboardSyncHelper.sha256Hex(bytes)
        ClipboardSyncHelper.markPushed(hash)
        val deviceLabel = runCatching { android.os.Build.MODEL.orEmpty().trim() }.getOrDefault("").ifBlank { "Android 手机" }
        viewModelScope.launch {
            api.pushClipboard(
                ClipboardPushReqDto(
                    kind = "text",
                    text = clean,
                    mimeType = "text/plain",
                    sha256 = hash,
                    sourceDevice = "android",
                    sourceName = deviceLabel,
                    targetNodeId = targetNodeId?.takeIf { it.isNotBlank() } ?: _state.value.remoteNode?.id,
                    autoSync = false,
                    alsoPaste = alsoPaste
                )
            ).onSuccess { resp ->
                resp.item?.let { mergeClipboardItem(it) }
                _state.update { it.copy(toast = "已发送到电脑剪贴板") }
            }.onFailure { err ->
                _state.update { it.copy(toast = "发送失败：${err.message}") }
            }
        }
    }

    fun pullMacClipboard(nodeId: String? = null, onFeedback: ((String) -> Unit)? = null) {
        val targetNode = nodeId?.takeIf { it.isNotBlank() }
            ?: _state.value.remoteNode?.id
            ?: _state.value.nodes.firstOrNull { it.status == "online" }?.id
            ?: _state.value.nodes.firstOrNull()?.id
        if (targetNode.isNullOrBlank()) {
            val msg = "暂无在线电脑节点"
            onFeedback?.invoke(msg) ?: _state.update { it.copy(toast = msg) }
            return
        }
        viewModelScope.launch {
            api.pullNodeClipboard(targetNode, includeImage = true).onSuccess { resp ->
                if (resp.empty || resp.item == null) {
                    val msg = "电脑剪贴板为空"
                    onFeedback?.invoke(msg) ?: _state.update { it.copy(toast = msg) }
                } else {
                    mergeClipboardItem(resp.item)
                    applyRemoteClipboardToPhone(resp.item, silent = true)
                    val msg = if (resp.item.kind == "image") {
                        "已拉取电脑截图到手机剪贴板"
                    } else {
                        "已拉取电脑剪贴板（${resp.item.text.length}字）"
                    }
                    onFeedback?.invoke(msg) ?: _state.update { it.copy(toast = msg) }
                }
            }.onFailure { err ->
                val msg = "拉取电脑剪贴板失败：${err.message}"
                onFeedback?.invoke(msg) ?: _state.update { it.copy(toast = msg) }
            }
        }
    }

    fun copyClipboardItemToPhone(item: ClipboardItemDto) {
        val app = getApplication<Application>()
        viewModelScope.launch {
            val ok = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                if (item.kind == "image" && item.imageUrl.isNotBlank()) {
                    val bytes = api.downloadArtifactBytes(item.imageUrl).getOrNull() ?: return@withContext false
                    ClipboardSyncHelper.writeImageBytesToPhoneClipboard(
                        context = app,
                        itemId = item.id,
                        mimeType = item.mimeType.ifBlank { "image/png" },
                        bytes = bytes,
                        knownHash = item.sha256
                    )
                } else if (item.text.isNotEmpty()) {
                    ClipboardSyncHelper.writeTextToPhoneClipboard(app, item.text, item.sha256)
                } else {
                    false
                }
            }
            _state.update {
                it.copy(
                    toast = if (ok) {
                        if (item.kind == "image") "已复制图片到手机剪贴板（可直接粘贴）" else "已复制到手机剪贴板"
                    } else {
                        "写入手机剪贴板失败"
                    }
                )
            }
        }
    }

    fun resyncClipboardItemToMac(item: ClipboardItemDto) {
        val deviceLabel = runCatching { android.os.Build.MODEL.orEmpty().trim() }.getOrDefault("").ifBlank { "Android 手机" }
        val targetId = _state.value.remoteNode?.id
        viewModelScope.launch {
            val req = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                if (item.kind == "image" && item.imageUrl.isNotBlank()) {
                    val bytes = api.downloadArtifactBytes(item.imageUrl).getOrNull() ?: return@withContext null
                    ClipboardPushReqDto(
                        kind = "image",
                        mimeType = item.mimeType.ifBlank { "image/png" },
                        imageB64 = Base64.encodeToString(bytes, Base64.NO_WRAP),
                        width = item.width,
                        height = item.height,
                        sha256 = item.sha256.ifBlank { ClipboardSyncHelper.sha256Hex(bytes) },
                        sourceDevice = "android",
                        sourceName = deviceLabel,
                        targetNodeId = targetId,
                        autoSync = false
                    )
                } else if (item.text.isNotEmpty()) {
                    ClipboardPushReqDto(
                        kind = "text",
                        text = item.text,
                        mimeType = "text/plain",
                        sha256 = item.sha256,
                        sourceDevice = "android",
                        sourceName = deviceLabel,
                        targetNodeId = targetId,
                        autoSync = false
                    )
                } else null
            }
            if (req == null) {
                _state.update { it.copy(toast = "无法读取该剪贴项内容") }
                return@launch
            }
            api.pushClipboard(req).onSuccess { resp ->
                resp.item?.let { mergeClipboardItem(it) }
                _state.update { it.copy(toast = "已同步到电脑剪贴板") }
            }.onFailure { err ->
                _state.update { it.copy(toast = "同步失败：${err.message}") }
            }
        }
    }

    fun saveClipboardImageToGallery(item: ClipboardItemDto) {
        if (item.kind != "image" || item.imageUrl.isBlank()) return
        val app = getApplication<Application>()
        viewModelScope.launch {
            val saved = kotlinx.coroutines.withContext(kotlinx.coroutines.Dispatchers.IO) {
                val bytes = api.downloadArtifactBytes(item.imageUrl).getOrNull() ?: return@withContext false
                val mime = item.mimeType.ifBlank { "image/png" }
                val ext = if (mime.contains("jpeg") || mime.contains("jpg")) "jpg" else "png"
                val fileName = "visor_clip_${System.currentTimeMillis()}.$ext"
                runCatching {
                    val cv = ContentValues().apply {
                        put(MediaStore.Images.Media.DISPLAY_NAME, fileName)
                        put(MediaStore.Images.Media.MIME_TYPE, mime)
                        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                            put(MediaStore.Images.Media.RELATIVE_PATH, "${Environment.DIRECTORY_PICTURES}/Visor")
                        }
                    }
                    val resolver = app.contentResolver
                    val uri = resolver.insert(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, cv) ?: return@runCatching false
                    resolver.openOutputStream(uri)?.use { it.write(bytes) }
                    true
                }.getOrDefault(false)
            }
            _state.update { it.copy(toast = if (saved) "已保存到系统相册（Pictures/Visor）" else "保存图片失败") }
        }
    }

    fun deleteClipboardItem(id: String) {
        viewModelScope.launch {
            api.deleteClipboardItem(id).onSuccess {
                _state.update { cur -> cur.copy(clipboardItems = cur.clipboardItems.filterNot { it.id == id }) }
            }.onFailure { err ->
                _state.update { it.copy(toast = "删除失败：${err.message}") }
            }
        }
    }

    fun clearClipboardHistory() {
        viewModelScope.launch {
            api.clearClipboardHistory().onSuccess {
                _state.update { it.copy(clipboardItems = emptyList(), clipboardUnread = 0, toast = "已清空跨端剪贴历史") }
            }.onFailure { err ->
                _state.update { it.copy(toast = "清空失败：${err.message}") }
            }
        }
    }

    override fun onCleared() {
        super.onCleared()
        screenRecorder.cancelAndDiscard()
        udpRemote.stop()
        h264Decoder.release()
        api.disconnectWebSocket()
    }
}
