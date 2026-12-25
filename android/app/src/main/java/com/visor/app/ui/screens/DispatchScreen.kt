package com.visor.app.ui.screens

import com.visor.app.ui.ComposerDraft
import com.visor.app.ui.ComposerRoute
import com.visor.app.ui.composerRoute

import com.visor.app.ui.components.forSubtask
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import com.visor.app.ui.components.registeredProject
import com.visor.app.ui.components.threadTarget
import com.visor.app.ui.components.recipient
import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.filled.VolumeUp
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.ContentPaste
import androidx.compose.material.icons.filled.ErrorOutline
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.MoreHoriz
import androidx.compose.material.icons.filled.RadioButtonUnchecked
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Settings
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import com.visor.app.ui.components.progressWarning
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.visor.app.data.ApprovalDto
import com.visor.app.data.NodeDto
import com.visor.app.data.AttachmentDto
import com.visor.app.data.AttachmentPreviewTarget
import com.visor.app.data.BlockerItemDto
import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.PrefsStore
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.data.dispatchProjects
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.homeCommand
import com.visor.app.ui.computerTarget
import com.visor.app.ui.DispatchIssue
import com.visor.app.ui.components.ComputerPickerSheet
import com.visor.app.data.ControllerCommandRequest
import com.visor.app.ui.ThreadTarget
import com.visor.app.ui.VoiceController
import com.visor.app.ui.components.AntigravityDetailBottomSheet
import com.visor.app.ui.components.AntigravityLivePreviewCard
import com.visor.app.ui.components.progressText
import com.visor.app.ui.components.AttentionTriageItem
import com.visor.app.ui.components.BlockerAggregationCard
import com.visor.app.ui.components.buildAttentionTriageItems
import com.visor.app.ui.components.ComposerOptionsBottomSheet
import com.visor.app.ui.components.FleetReportBottomSheet
import com.visor.app.ui.components.ImageAttachmentHelper
import com.visor.app.ui.components.ImageAttachmentTray
import com.visor.app.ui.components.VisorInlineMarkdownText
import com.visor.app.ui.components.VisorMarkdown
import com.visor.app.ui.components.VisorMarkdownPreview
import com.visor.app.ui.components.MarkdownDensity
import com.visor.app.ui.components.MAX_IMAGE_ATTACHMENTS
import com.visor.app.ui.components.PendingImageAttachment
import com.visor.app.ui.components.ProjectPickerBottomSheet
import com.visor.app.ui.components.ProjectTagBadge
import com.visor.app.ui.components.RejectFeedbackBottomSheet
import com.visor.app.ui.components.ResolvedTaskConversation
import com.visor.app.ui.components.SessionJumpPill
import com.visor.app.ui.components.TaskConversationResolver
import com.visor.app.ui.components.TaskDetailBottomSheet
import com.visor.app.ui.components.UnifiedFilterState
import com.visor.app.ui.components.UnifiedGroupBy
import com.visor.app.ui.components.UnifiedItemSource
import com.visor.app.ui.components.UnifiedPrimaryTab
import com.visor.app.ui.components.UnifiedSortBy
import com.visor.app.ui.components.UnifiedStatusFilter
import com.visor.app.ui.components.UnifiedTaskCatalog
import com.visor.app.ui.components.UnifiedTaskGroup
import com.visor.app.ui.components.UnifiedTaskItem
import com.visor.app.ui.components.rememberDismissKeyboardOnScroll
import com.visor.app.ui.theme.VisorColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.LocalDate


@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun DispatchScreen(
    state: VisorUiState,
    onSelectTask: (String) -> Unit,
    onSelectComputers: (Set<String>) -> Unit,
    onLoadReport: (period: String) -> Unit,
    onOpenProjectsHub: () -> Unit = {},
    onOpenTodos: () -> Unit = {},
    onOpenSettings: () -> Unit = {},
    onOpenClipboard: () -> Unit = {},
    onClearStagedTodo: () -> Unit = {},
    onDismissReport: () -> Unit,
    onDismissPlannerNote: () -> Unit = {},
    onConfirmTask: (String) -> Unit,
    onCancelTask: (String) -> Unit,
    onDeleteTask: (String) -> Unit,
    onCleanupStaleTasks: () -> Unit,
    onToggleManual: (TaskDto) -> Unit,
    composer: ComposerDraft,
    onAsk: (String, (Boolean) -> Unit) -> Unit,
    onCancelQueue: (String) -> Unit,
    onQuickAddTodo: (String, (Boolean) -> Unit) -> Unit,
    onRetrySubTask: (subTaskId: String, agentTool: String) -> Unit,
    onReviewSubTask: (subTaskId: String, approve: Boolean, comment: String) -> Unit,
    onOpenThread: (ThreadTarget) -> Unit,
    onRefresh: () -> Unit,
    onDecideApproval: (approvalId: String, approve: Boolean) -> Unit,
    onTranscribeAudio: (wavBytes: ByteArray, onText: (String) -> Unit, onError: (String) -> Unit) -> Unit,
    onUploadAttachment: (bytes: ByteArray, fileName: String, mimeType: String, onSuccess: (AttachmentDto) -> Unit, onError: (String) -> Unit) -> Unit = { _, _, _, _, _ -> },
    onSendControllerCommand: (ControllerCommandRequest, (String) -> Unit, (Boolean) -> Unit) -> Unit,
    onOptimizePrompt: (command: String, tool: String, executor: String, onResult: (com.visor.app.data.OptimizePromptResponse) -> Unit, onError: (String) -> Unit) -> kotlinx.coroutines.Job,
    onOpenVoiceLive: () -> Unit = {},
    onSelectProject: (LocalProjectDto?) -> Unit = {},
    onForceNewSessionChange: (Boolean) -> Unit = {},
    onOpenAgyConvDetail: (nodeId: String, task: LocalAgentTaskDto) -> Unit = { _, _ -> },
    onJumpToTaskConversation: (TaskDto, SubTaskDto?) -> Unit = { _, _ -> },
    resolveArtifactUrl: (String) -> String = { it },
    onEnsureSubTaskRuns: (String) -> Unit = {},
    onRefreshAgySummary: () -> Unit = {},
    onDismissAgyConvDetail: () -> Unit = {},
    onUpdateAgyDraft: (convId: String, text: String) -> Unit = { _, _ -> },
    onSendAgyMessage: (content: String) -> Unit = {},
    onSubmitAgyDecision: (answers: List<com.visor.app.data.PendingQuestionAnswerDto>, summaryText: String) -> Unit = { _, _ -> },
    onRetryAgySend: (convId: String) -> Unit = {},
    onClearAgySendError: (convId: String) -> Unit = {},
    onEnsureThreadMessages: (ThreadTarget) -> Unit = {},
    onUpdateThreadDraft: (ThreadTarget, String) -> Unit = { _, _ -> },
    onSendDirectThreadMessage: (ThreadTarget, String) -> Unit = { _, _ -> },
    onRetryThreadSend: (ThreadTarget) -> Unit = {},
    onClearThreadSendError: (ThreadTarget) -> Unit = {},
    onEnsureSubTaskLiveLog: (subTaskId: String) -> Unit = {},
    onReportTaskIssue: (task: TaskDto, subTask: SubTaskDto?) -> Unit = { _, _ -> },
    onOpenBlockerSession: (BlockerItemDto) -> Unit = {},
    onResolveBlocker: (String) -> Unit = {},
    onStartTriageQueue: () -> Unit = {},
    onOpenTriageItem: (AttentionTriageItem) -> Unit = {},
    onBatchApproveReviews: (List<AttentionTriageItem>) -> Unit = {},
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit = {},
    onOpenWorkspaceFile: (path: String, taskId: String, subTaskId: String, nodeId: String) -> Unit = { _, _, _, _ -> },
    onDismissHomeReceipts: () -> Unit = {},
    onSelectOmpModel: (String) -> Unit = {}
) {
    val context = LocalContext.current
    val focusManager = LocalFocusManager.current
    val listState = rememberLazyListState()
    val imeVisible = WindowInsets.isImeVisible
    val dismissKeyboardOnScroll = rememberDismissKeyboardOnScroll(focusManager)

    val allTasks = state.tasks
    val onlineNodes = remember(state.nodes) { state.nodes.filter { it.status != "offline" } }
    val allProjects = remember(state.nodes) { state.nodes.dispatchProjects() }
    val prefs = remember(context) { PrefsStore(context) }
    var tab by remember { mutableStateOf(UnifiedPrimaryTab.ALL) }
    var nowView by remember { mutableStateOf("focus") } // focus | sessions | done
    var searchOpen by remember { mutableStateOf(false) }
    var filters by remember(prefs) {
        mutableStateOf(
            UnifiedFilterState(
                groupBy = UnifiedGroupBy.entries.firstOrNull { it.key == prefs.dispatchGroupBy } ?: UnifiedGroupBy.STATUS,
                sortBy = UnifiedSortBy.entries.firstOrNull { it.key == prefs.dispatchSortBy } ?: UnifiedSortBy.DEFAULT
            )
        )
    }
    fun updateFilters(next: UnifiedFilterState) {
        if (next.groupBy != filters.groupBy) prefs.dispatchGroupBy = next.groupBy.key
        if (next.sortBy != filters.sortBy) prefs.dispatchSortBy = next.sortBy.key
        filters = next
    }

    val catalogDay = LocalDate.now()
    val catalog = remember(state.nodes, allTasks, state.pendingApprovals, catalogDay) {
        UnifiedTaskCatalog.buildUnifiedItems(state.nodes, allTasks, pendingApprovals = state.pendingApprovals)
    }
    val triageItems = remember(state.blockers, state.pendingApprovals, state.tasks, state.nodes) {
        buildAttentionTriageItems(state.blockers, state.pendingApprovals, state.tasks, state.nodes)
    }
    val tokens = remember(filters.searchQuery) { UnifiedTaskCatalog.parseSearchTokens(filters.searchQuery) }
    val hasSearch = tokens.isNotEmpty()
    val effectiveFilters = if (tab == UnifiedPrimaryTab.ALL) filters else UnifiedFilterState(
        sortBy = filters.sortBy,
        searchQuery = filters.searchQuery
    )
    val useFlatToolView = tab == UnifiedPrimaryTab.ALL &&
        (effectiveFilters.agentFilter != "all" || effectiveFilters.groupBy == UnifiedGroupBy.AGENT)
    val tabItems = remember(catalog, tab, useFlatToolView) {
        val base = if (useFlatToolView) UnifiedTaskCatalog.expandForToolView(catalog) else catalog
        base.filter { UnifiedTaskCatalog.matchesTab(it, tab) }
    }
    val matchedItems = remember(tabItems, effectiveFilters) {
        UnifiedTaskCatalog.filterItems(tabItems, effectiveFilters)
    }
    val groups = remember(tab, matchedItems, effectiveFilters.groupBy, effectiveFilters.sortBy) {
        if (tab == UnifiedPrimaryTab.ALL) {
            UnifiedTaskCatalog.groupUnifiedItems(matchedItems, effectiveFilters.groupBy, effectiveFilters.sortBy)
        } else {
            UnifiedTaskCatalog.buildTabGroups(tab, matchedItems, effectiveFilters.sortBy)
        }
    }
    val tabCounts = remember(catalog) {
        UnifiedPrimaryTab.entries.associateWith { option ->
            catalog.count {
                UnifiedTaskCatalog.matchesTab(it, option) &&
                    (option != UnifiedPrimaryTab.TODO || it.statusDetail == "todo")
            }
        }
    }
    val activeConditions = buildList {
        if (hasSearch) add("关键词「${filters.searchQuery.trim()}」")
        if (effectiveFilters.statusFilter != UnifiedStatusFilter.ALL) add("状态 ${effectiveFilters.statusFilter.label}")
        if (effectiveFilters.agentFilter != "all") add("工具 ${UnifiedTaskCatalog.toolLabel(effectiveFilters.agentFilter)}")
        if (effectiveFilters.projectFilter != "all") add("项目 ${effectiveFilters.projectFilter}")
    }
    fun clearFilters() {
        if (tab == UnifiedPrimaryTab.ALL) {
            updateFilters(UnifiedFilterState(groupBy = filters.groupBy, sortBy = filters.sortBy))
        } else {
            updateFilters(filters.copy(searchQuery = ""))
        }
    }

    val groupCollapse = remember { mutableStateMapOf<String, Boolean>() }
    val searchGroupCollapse = remember(hasSearch) { mutableStateMapOf<String, Boolean>() }
    val collapsedGroups = if (hasSearch) searchGroupCollapse else groupCollapse
    val expandedCaps = remember { mutableStateMapOf<String, Boolean>() }
    val expandedChildrenUids = remember { mutableStateMapOf<String, Boolean>() }
    val showAllChildrenUids = remember { mutableStateMapOf<String, Boolean>() }
    fun groupKey(group: UnifiedTaskGroup) = "${tab.key}:${group.key}"
    fun isCollapsed(group: UnifiedTaskGroup) =
        collapsedGroups[groupKey(group)] ?: (!hasSearch && group.defaultCollapsed)
    val allExpanded = groups.none { isCollapsed(it) }
    LaunchedEffect(tab, effectiveFilters) { listState.scrollToItem(0) }

    val runningSubIds = remember(catalog) {
        catalog.filter { it.statusDetail == "running" }.mapNotNull { it.primarySub?.takeIf { sub -> sub.id.isNotBlank() }?.let { sub -> sub.id to sub.latestRunId } }
    }
    LaunchedEffect(runningSubIds) {
        runningSubIds.forEach { (subId, _) ->
            if (state.liveSubTaskLogs[subId].isNullOrBlank()) onEnsureSubTaskLiveLog(subId)
        }
    }
    val staleCount = remember(allTasks) {
        allTasks.count { it.status == "pending_confirm" || it.status == "cancelled" }
    }
    val totalRunningAgents = remember(onlineNodes) { onlineNodes.sumOf { it.runningAgentCount } }
    val agentsFocused = tab == UnifiedPrimaryTab.ALL && filters.groupBy == UnifiedGroupBy.AGENT &&
        (totalRunningAgents == 0 || filters.statusFilter == UnifiedStatusFilter.RUNNING)

    var composerMode by composer::mode // agent | ask | todo
    var showComposerOptions by remember { mutableStateOf(false) }
    var showToolPicker by remember { mutableStateOf(false) }
    var revealTaskId by remember { mutableStateOf<String?>(null) }
    var showProjectPicker by remember { mutableStateOf(false) }
    var showProjectFilter by remember { mutableStateOf(false) }
    var showNodePicker by remember { mutableStateOf(false) }
    var detailSubId by remember { mutableStateOf<String?>(null) }
    var detailTaskId by remember { mutableStateOf<String?>(null) }
    var rejectTarget by remember { mutableStateOf<Pair<String, String>?>(null) }

    var commandInput by composer::text
    var preferredTool by composer::tool
    var preferredExec by composer::executor
    var requiresConfirm by composer::confirm
    val optimizingPrompt = composer.optimizing
    var optimizedOriginal by composer::original
    var optimizedReason by composer::reason

    DisposableEffect(composer, state.selectedProject, state.selectedNodeIds, preferredTool, preferredExec, composerMode) {
        onDispose { composer.invalidate() }
    }

    // Shared image attachment tray state (up to 6 images)
    val scope = rememberCoroutineScope()
    val pendingImages = composer.images
    var attachError by remember { mutableStateOf("") }

    val startUploadImage: (PendingImageAttachment) -> Unit = { item ->
        onUploadAttachment(
            item.bytes,
            item.name,
            item.mimeType,
            { uploaded ->
                val idx = pendingImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    pendingImages[idx] = pendingImages[idx].uploaded(uploaded.id)
                }
            },
            { err ->
                val idx = pendingImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    pendingImages[idx] = pendingImages[idx].copy(
                        status = "error",
                        error = err
                    )
                }
                attachError = err
            }
        )
    }

    val photoPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickMultipleVisualMedia(MAX_IMAGE_ATTACHMENTS)
    ) { uris ->
        if (uris.isEmpty()) return@rememberLauncherForActivityResult
        attachError = ""
        if (composerMode != "agent") {
            attachError = "仅发布任务支持图片，请先切换模式"
            return@rememberLauncherForActivityResult
        }
        scope.launch {
            for (uri in uris) {
                if (pendingImages.size >= MAX_IMAGE_ATTACHMENTS) {
                    attachError = "单次最多附加 $MAX_IMAGE_ATTACHMENTS 张图片"
                    break
                }
                val prep = withContext(Dispatchers.IO) { ImageAttachmentHelper.prepareFromUri(context, uri) }
                prep.onSuccess { payload ->
                    val item = PendingImageAttachment(
                        name = payload.name,
                        mimeType = payload.mimeType,
                        bytes = payload.bytes,
                        previewBitmap = payload.previewBitmap,
                        status = "uploading"
                    )
                    pendingImages.add(item)
                    startUploadImage(item)
                }.onFailure { e ->
                    attachError = e.message ?: "读取图片失败"
                }
            }
        }
    }

    // Voice input (on-demand TTS, no auto-read on Dispatch screen)
    var isListening by remember { mutableStateOf(false) }
    var voiceVolume by remember { mutableFloatStateOf(0f) }
    var voiceHint by remember { mutableStateOf("") }
    var listeningSeconds by remember { mutableIntStateOf(0) }
    var speakingKey by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(isListening) {
        if (isListening) {
            listeningSeconds = 0
            while (true) {
                delay(1000L)
                listeningSeconds++
            }
        } else {
            listeningSeconds = 0
        }
    }

    val triggerOptimizePrompt: () -> Unit = {
        attachError = ""
        composer.optimize({ text, success, failure ->
            onOptimizePrompt(text, preferredTool, preferredExec, { result ->
                success(result.optimizedPrompt, result.reason)
            }, failure)
        }, { attachError = it })
    }

    val request = state.homeCommand(composer)
    val target = request.computerTarget(state.nodes)
    val issue = composer.failedDispatch?.takeIf { it.first == request }?.second
    var checkedList by remember(request, issue, composerMode) { mutableStateOf(false) }
    var confirmRepeat by remember(request, composerMode) { mutableStateOf(false) }
    fun showFocus() {
        tab = UnifiedPrimaryTab.ALL
        nowView = "focus"
        searchOpen = false
        clearFilters()
        scope.launch { listState.scrollToItem(0) }
    }
    val mainInputFocus = remember { FocusRequester() }
    var focusNewTask by remember { mutableStateOf(false) }
    var draftNotice by remember { mutableStateOf(false) }
    LaunchedEffect(focusNewTask) {
        if (focusNewTask) {
            androidx.compose.runtime.withFrameNanos { }
            mainInputFocus.requestFocus()
            focusNewTask = false
        }
    }
    if (draftNotice) {
        AlertDialog(
            onDismissRequest = { draftNotice = false },
            title = { Text("首页还有未处理的内容") },
            text = { Text("请先处理首页输入框里的内容，再切换项目。原来的草稿和目标电脑都已保留。") },
            confirmButton = {
                TextButton(onClick = { draftNotice = false; detailTaskId = null; showFocus() }) { Text("查看首页") }
            },
            dismissButton = { TextButton(onClick = { draftNotice = false }) { Text("留在详情") } }
        )
    }
    fun revealCreatedTask(id: String) {
        showFocus()
        revealTaskId = id
    }
    LaunchedEffect(revealTaskId, catalog) {
        val id = revealTaskId ?: return@LaunchedEffect
        if (catalog.none { it.task?.id == id }) return@LaunchedEffect
        val group = UnifiedTaskCatalog.focusGroups(catalog, state.blockers, triageItems)
            .firstOrNull { g -> g.items.any { it.task?.id == id } }
        if (group != null) {
            val key = groupKey(group)
            groupCollapse[key] = false
            expandedCaps[key] = true
        }
        // A keyed LazyColumn otherwise keeps the former first item anchored above the fold.
        // Only a locally submitted task should move the reader, never a background refresh.
        listState.requestScrollToItem(0)
        revealTaskId = null
    }

    fun submitCommand(allowRepeat: Boolean = false) {
        val txt = commandInput.trim()
        val hasImgs = pendingImages.isNotEmpty()
        val route = composerRoute(composerMode, hasImgs)
        when {
            composer.sending || state.sendingCommand -> Unit
            route == ComposerRoute.UNSUPPORTED_ATTACHMENT -> attachError = "问答和待办不会派发图片，请移除图片或切换到发布任务"
            !hasImgs && txt.isBlank() -> Unit
            route == ComposerRoute.COMMAND && target.unavailable -> {
                focusManager.clearFocus()
                if (state.selectedProject != null) showProjectPicker = true else showNodePicker = true
            }
            route == ComposerRoute.COMMAND && issue == DispatchIssue.UNKNOWN && !allowRepeat -> {
                focusManager.clearFocus()
                confirmRepeat = true
            }
            pendingImages.any { it.status == "uploading" } -> {
                attachError = "图片正在上传中，请稍候…"
            }
            pendingImages.any { it.status == "error" } -> {
                attachError = "有图片上传失败，请点击重试或移除后再发送"
            }
            else -> {
                composer.submit { complete ->
                    when (route) {
                        ComposerRoute.TODO -> onQuickAddTodo(txt, complete)
                        ComposerRoute.ASK -> onAsk(txt, complete)
                        ComposerRoute.UNSUPPORTED_ATTACHMENT -> complete(false)
                        ComposerRoute.COMMAND -> onSendControllerCommand(request, ::revealCreatedTask, complete)
                    }
                }
                attachError = ""
                voiceHint = ""
                focusManager.clearFocus()
            }
        }
    }

    fun checkTasks() {
        checkedList = true
        focusManager.clearFocus()
        showFocus()
        onRefresh()
    }
    if (confirmRepeat && issue == DispatchIssue.UNKNOWN) {
        AlertDialog(
            onDismissRequest = { confirmRepeat = false },
            title = { Text("任务可能已经创建") },
            text = { Text("没有收到任务编号。建议先查看任务列表，重复发送可能会执行两次。") },
            confirmButton = {
                TextButton(onClick = { confirmRepeat = false; checkTasks() }) { Text("查看任务") }
            },
            dismissButton = {
                TextButton(onClick = { confirmRepeat = false; submitCommand(allowRepeat = true) }) { Text("仍要重发") }
            }
        )
    }

    val voiceController = remember(context, composer) {
        VoiceController(
            context = context,
            onListeningChanged = { listening -> isListening = listening },
            onVolumeChanged = { vol -> voiceVolume = vol },
            onAudioCaptured = { wavBytes ->
                onTranscribeAudio(
                    wavBytes,
                    composer.voiceResult(),
                    { err -> voiceHint = err }
                )
            },
            onError = { err -> voiceHint = err }
        )
    }

    DisposableEffect(voiceController) {
        onDispose { voiceController.destroy() }
    }

    val playOnDemand: (String, String) -> Unit = { key, text ->
        if (speakingKey == key) {
            voiceController.stopSpeaking()
            speakingKey = null
        } else {
            speakingKey = key
            voiceController.speak(text)
        }
    }

    val audioPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) {
            voiceHint = ""
            voiceController.startListening()
        } else {
            voiceHint = "需要麦克风权限才能语音指挥"
        }
    }

    val startVoiceCapture = {
        val hasPerm = ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.RECORD_AUDIO
        ) == PackageManager.PERMISSION_GRANTED
        if (hasPerm) {
            voiceHint = ""
            focusManager.clearFocus()
            voiceController.startListening()
        } else {
            audioPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    LaunchedEffect(state.stagedTodo?.nonce) {
        val staged = state.stagedTodo ?: return@LaunchedEffect
        if (composer.stagedNonce == staged.nonce) return@LaunchedEffect
        composer.stagedNonce = staged.nonce
        composer.clearPreview()
        commandInput = staged.prefillText
        composerMode = "agent"
        nowView = "focus"
    }

    // Resolve live task for the open detail sheet so status updates stream into the sheet live
    val activeDetailTask = remember(allTasks, detailTaskId) {
        detailTaskId?.let { id -> allTasks.firstOrNull { it.id == id } }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        Column(Modifier.weight(1f).fillMaxWidth().nestedScroll(dismissKeyboardOnScroll)) {
            // 1. Apple Large Title Editorial Header (calm, spacious, single Live pill + quiet status subtitle)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 20.dp, end = 16.dp, top = 14.dp, bottom = 8.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Text(
                        text = "此刻",
                        fontSize = 28.sp,
                        fontWeight = FontWeight.Bold,
                        letterSpacing = (-0.5).sp,
                        color = VisorColors.TextPrimary,
                        modifier = Modifier.clickable { onRefresh() }
                    )
                    Spacer(Modifier.weight(1f))
                    Box(
                        modifier = Modifier
                            .size(32.dp)
                            .clip(CircleShape)
                            .background(if (searchOpen || filters.searchQuery.isNotBlank()) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .clickable {
                                if (searchOpen && filters.searchQuery.isNotBlank()) {
                                    updateFilters(filters.copy(searchQuery = ""))
                                } else {
                                    searchOpen = !searchOpen
                                }
                            },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = if (searchOpen) Icons.Default.Close else Icons.Default.Search,
                            contentDescription = "搜索",
                            tint = if (searchOpen || filters.searchQuery.isNotBlank()) VisorColors.Primary else VisorColors.TextSecondary,
                            modifier = Modifier.size(17.dp)
                        )
                    }
                    Row(
                        modifier = Modifier
                            .height(32.dp)
                            .clip(RoundedCornerShape(999.dp))
                            .background(VisorColors.Primary)
                            .clickable(onClick = onOpenVoiceLive)
                            .padding(horizontal = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp)
                    ) {
                        Icon(
                            imageVector = Icons.Default.GraphicEq,
                            contentDescription = "语音 Live",
                            tint = Color.White,
                            modifier = Modifier.size(15.dp)
                        )
                        Text("Live", color = Color.White, fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold)
                    }
                    Box(
                        modifier = Modifier
                            .size(32.dp)
                            .clip(CircleShape)
                            .background(if (state.clipboardUnread > 0) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .clickable(onClick = onOpenClipboard),
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Default.ContentPaste,
                            contentDescription = "跨端剪贴板",
                            tint = if (state.clipboardUnread > 0) VisorColors.Primary else VisorColors.TextSecondary,
                            modifier = Modifier.size(16.dp)
                        )
                        if (state.clipboardUnread > 0) {
                            Box(
                                modifier = Modifier
                                    .align(Alignment.TopEnd)
                                    .padding(4.dp)
                                    .size(7.dp)
                                    .clip(CircleShape)
                                    .background(VisorColors.Primary)
                            )
                        }
                    }
                    Box(
                        modifier = Modifier
                            .size(32.dp)
                            .clip(CircleShape)
                            .background(VisorColors.SurfaceMuted)
                            .clickable(onClick = onOpenSettings),
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Default.Settings,
                            contentDescription = "设置",
                            tint = VisorColors.TextSecondary,
                            modifier = Modifier.size(17.dp)
                        )
                    }
                }

                val nodeSummary = when {
                    state.nodes.isEmpty() -> if (state.wsConnected) "尚未添加电脑" else "服务未连接"
                    onlineNodes.isEmpty() -> "电脑离线"
                    onlineNodes.size > 1 && totalRunningAgents > 0 -> "${onlineNodes.size} 台在线 · $totalRunningAgents 个会话运行中"
                    totalRunningAgents > 0 -> "${onlineNodes.first().name} · $totalRunningAgents 个会话运行中"
                    onlineNodes.size == 1 -> "${onlineNodes.first().name} · 在线"
                    else -> "${onlineNodes.size} 台设备在线"
                }
                val anyBusy = onlineNodes.any { it.status == "busy" } || totalRunningAgents > 0
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Row(
                        modifier = Modifier.weight(1f)
                            .clip(RoundedCornerShape(999.dp))
                            .background(if (agentsFocused) VisorColors.PrimarySoft else Color.Transparent)
                            .clickable(enabled = onlineNodes.isNotEmpty()) {
                                tab = UnifiedPrimaryTab.ALL
                                updateFilters(
                                    if (agentsFocused) {
                                        filters.copy(groupBy = UnifiedGroupBy.STATUS, statusFilter = UnifiedStatusFilter.ALL)
                                    } else {
                                        filters.copy(
                                            groupBy = UnifiedGroupBy.AGENT,
                                            statusFilter = if (totalRunningAgents > 0) UnifiedStatusFilter.RUNNING else UnifiedStatusFilter.ALL,
                                            agentFilter = "all",
                                            projectFilter = "all"
                                        )
                                    }
                                )
                            }
                            .padding(horizontal = 4.dp, vertical = 2.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(6.5.dp)
                                .clip(CircleShape)
                                .background(
                                    when {
                                        onlineNodes.isEmpty() -> VisorColors.Offline
                                        anyBusy -> VisorColors.Primary
                                        else -> VisorColors.Emerald
                                    }
                                )
                        )
                        Text(
                            text = nodeSummary,
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.Medium,
                            color = when {
                                agentsFocused -> VisorColors.Primary
                                onlineNodes.isEmpty() -> VisorColors.TextMuted
                                else -> VisorColors.TextSecondary
                            },
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis
                        )
                    }
                }
            }

            // Single-scroll Now view: BlockerAggregationCard lives INSIDE LazyColumn (never splits screen!)
            val blockerCard: @Composable (Modifier) -> Unit = { modifier ->
                BlockerAggregationCard(
                    items = triageItems,
                    resolvingIds = state.resolvingBlockerIds,
                    onStartTriage = onStartTriageQueue,
                    reviewingIds = state.reviewingIds,
                    onOpenItem = { item ->
                        val task = allTasks.firstOrNull { it.id == item.taskId }
                        val sub = task?.subtasks?.singleOrNull { it.id == item.subTaskId }
                        if (task != null && item.source == "task" && (sub != null || item.status == "pending_confirm")) {
                            onSelectTask(task.id)
                            detailSubId = sub?.id ?: task.subtasks.firstOrNull()?.id
                            detailTaskId = task.id
                        } else onOpenTriageItem(item)
                    },
                    onApproveSubTask = { subId -> onReviewSubTask(subId, true, "") },
                    onDecideApproval = onDecideApproval,
                    onConfirmTask = onConfirmTask,
                    onResolveBlocker = onResolveBlocker,
                    onBatchApproveReviews = onBatchApproveReviews,
                    modifier = modifier
                )
            }

            // Collapsible Search Bar (reclaims ~48dp when not searching)
            AnimatedVisibility(visible = searchOpen || filters.searchQuery.isNotBlank()) {
                CatalogSearchField(
                    query = filters.searchQuery,
                    onQueryChange = { updateFilters(filters.copy(searchQuery = it)) },
                    placeholder = "搜索任务、会话或项目",
                    modifier = Modifier.padding(horizontal = 16.dp, vertical = 3.dp)
                )
            }

            // Clean 3-Segment View Switch matching Desktop Scheme A+: 聚焦 | 会话 | 已完成
            val idleSessionCount = remember(catalog) {
                catalog.count { it.source != UnifiedItemSource.TODO && it.statusBucket == "idle" && !it.isAttention }
            }
            val completed = remember(catalog) { UnifiedTaskCatalog.completedTasks(catalog) }
            val openTodoCount = remember(allTasks) {
                allTasks.count { it.kind == "manual" && it.status != "done" && it.status != "cancelled" }
            }
            if (filters.searchQuery.isBlank() && !filters.hasActiveFilters()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 16.dp, vertical = 4.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    val segs = listOf(
                        Triple("focus", "聚焦", triageItems.size),
                        Triple("sessions", "会话", idleSessionCount),
                        Triple("done", "已完成", completed.size)
                    )
                    segs.forEach { (key, label, cnt) ->
                        val selected = nowView == key
                        Row(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (selected) VisorColors.InkButtonBg else VisorColors.SurfaceMuted)
                                .clickable {
                                    nowView = key
                                    tab = UnifiedPrimaryTab.ALL
                                    scope.launch { listState.scrollToItem(0) }
                                }
                                .padding(horizontal = 13.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp)
                        ) {
                            Text(
                                text = label,
                                fontSize = 12.5.sp,
                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                                color = if (selected) VisorColors.InkButtonFg else VisorColors.TextSecondary
                            )
                            if (cnt > 0) {
                                Text(
                                    text = cnt.toString(),
                                    fontSize = 11.sp,
                                    color = if (selected) VisorColors.InkButtonFg.copy(alpha = 0.78f) else VisorColors.TextMuted
                                )
                            }
                        }
                    }
                }
            }

            val inSearchOrFilter = filters.searchQuery.isNotBlank() || filters.hasActiveFilters()
            val displayGroups = remember(inSearchOrFilter, nowView, groups, catalog, state.blockers, triageItems) {
                if (inSearchOrFilter) {
                    groups
                } else {
                    when (nowView) {
                        "focus" -> UnifiedTaskCatalog.focusGroups(catalog, state.blockers, triageItems)
                        "sessions" -> {
                            val idle = catalog.filter { it.source != UnifiedItemSource.TODO && it.statusBucket == "idle" && !it.isAttention }
                            if (idle.isNotEmpty()) {
                                listOf(UnifiedTaskGroup("st:idle", "最近 24h 可继续会话", idle, hideStatusTag = true))
                            } else emptyList()
                        }
                        "done" -> UnifiedTaskCatalog.buildTabGroups(UnifiedPrimaryTab.DONE, completed)
                        else -> groups
                    }
                }
            }

            val isFocus = !inSearchOrFilter && tab == UnifiedPrimaryTab.ALL && nowView == "focus"
            val receipts = remember(state.homeReceipts, allTasks) {
                state.homeReceipts.mapNotNull { receipt ->
                    allTasks.firstOrNull { it.id == receipt.taskId }?.let { receipt to it }
                }
            }
            fun openDestination(task: TaskDto, sub: SubTaskDto?) {
                onSelectTask(task.id)
                detailSubId = sub?.id
                detailTaskId = task.id
            }
            val repliesByTask = remember(isFocus, allTasks, state.recentReplies) {
                if (isFocus) UnifiedTaskCatalog.repliesByTask(allTasks, state.recentReplies.values) else emptyMap()
            }
            val separateReplies = remember(displayGroups, repliesByTask, triageItems) {
                val represented = triageItems.map { it.subTaskId }.toSet()
                val cardIds = displayGroups.flatMap { group -> group.items.mapNotNull { it.task?.id } }.toSet()
                repliesByTask.filterKeys { it !in cardIds }.values.flatten().filterNot { it.first.id in represented }.sortedByDescending { it.second.createdAt }
            }

            PullToRefreshBox(
                isRefreshing = state.loading,
                onRefresh = onRefresh,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
            ) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 20.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    if (inSearchOrFilter && activeConditions.isNotEmpty()) {
                        item(key = "catalog_results") {
                            CatalogFilterResult(matchedItems.size, tabItems.size, ::clearFilters)
                        }
                    }
                    if (isFocus && receipts.isNotEmpty()) {
                        item(key = "recent_dispatches") {
                            RecentDispatches(receipts, state.nodes, ::openDestination, onDismissHomeReceipts)
                        }
                    }
                    if (isFocus && triageItems.isNotEmpty()) {
                        item(key = "blockers_in_flow") { blockerCard(Modifier) }
                    }
                    if (separateReplies.isNotEmpty()) {
                        val replies = separateReplies
                        item(key = "new_replies") {
                            Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(VisorColors.CardBg)) {
                                Text("新回复 · ${replies.size}", fontSize = 13.sp, color = VisorColors.Primary,
                                    modifier = Modifier.padding(start = 14.dp, top = 10.dp))
                                replies.take(3).forEach { (sub, msg) ->
                                    Column(Modifier.fillMaxWidth().clickable { onOpenThread(sub.threadTarget(msg.taskId)) }
                                        .padding(horizontal = 14.dp, vertical = 10.dp)) {
                                        Text(sub.recipient, fontSize = 12.sp, color = VisorColors.TextSecondary, maxLines = 1)
                                        Text(msg.content, fontSize = 14.sp, color = VisorColors.TextPrimary,
                                            maxLines = 2, overflow = TextOverflow.Ellipsis)
                                    }
                                }
                            }
                        }
                    }
                    // Live Dispatching Indicator
                    if (state.sendingCommand) {
                        item(key = "sending_card") {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(16.dp))
                                    .background(VisorColors.CardBg)
                                    .border(0.7.dp, VisorColors.Primary.copy(alpha = 0.35f), RoundedCornerShape(16.dp))
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 14.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                                ) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(15.dp),
                                        strokeWidth = 2.dp,
                                        color = VisorColors.Primary
                                    )
                                    Text(if (composerMode == "ask") "正在查询，不会派发任务…" else "正在发送…", fontSize = 14.sp, fontWeight = FontWeight.Medium, color = VisorColors.TextPrimary)
                                }
                                LinearProgressIndicator(
                                    modifier = Modifier.fillMaxWidth().height(2.dp),
                                    color = VisorColors.Primary,
                                    trackColor = VisorColors.PrimarySoft
                                )
                            }
                        }
                    }

                    // Structured Q&A Assistant Reply Card (Lead summary + Bullet cards + 1-tap Next Action)
                    if (state.lastPlannerNote.isNotBlank()) {
                        item(key = "assistant_reply") {
                            StructuredPlannerReplyCard(
                                rawText = state.lastPlannerNote,
                                isSpeaking = speakingKey == "note",
                                onToggleSpeak = { playOnDemand("note", state.lastPlannerNote) },
                                onDismiss = onDismissPlannerNote,
                                onRunFollowUp = { followUp ->
                                    onAsk(followUp) {}
                                }
                            )
                        }
                    }

                    if (tab == UnifiedPrimaryTab.ALL && staleCount > 0 && activeConditions.isEmpty()) {
                        item(key = "cleanup_stale") {
                            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                                TextButton(onClick = onCleanupStaleTasks) {
                                    Text("清理无效 ($staleCount)", color = VisorColors.TextSecondary, fontSize = 12.sp)
                                }
                            }
                        }
                    }

                    if (displayGroups.isEmpty() && !state.loading &&
                        (inSearchOrFilter || nowView != "focus" || (triageItems.isEmpty() && receipts.isEmpty() && !state.sendingCommand && separateReplies.isEmpty()))
                    ) {
                        item(key = "catalog_empty") {
                            when {
                                inSearchOrFilter && activeConditions.isNotEmpty() -> EmptyCatalogResult(activeConditions, ::clearFilters)
                                !inSearchOrFilter && nowView == "focus" -> Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(16.dp))
                                        .background(VisorColors.CardBg)
                                        .border(0.8.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                                        .padding(horizontal = 20.dp, vertical = 28.dp),
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    verticalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    val (heading, hint) = when {
                                        state.nodes.isEmpty() && !state.wsConnected ->
                                            "尚未连接服务" to "请检查网络和服务连接，暂时无法获取任务状态"
                                        state.nodes.isEmpty() ->
                                            "尚未添加电脑" to "在设置中添加 Mac 节点后即可执行任务"
                                        onlineNodes.isEmpty() ->
                                            "暂无在线电脑" to "任务可以先排队，目标电脑上线后自动开始"
                                        else -> "暂无进行中的任务" to "可以在下方发送新指令"
                                    }
                                    Text(heading, fontSize = 15.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                                    Text(hint, fontSize = 12.5.sp, color = VisorColors.TextSecondary, textAlign = TextAlign.Center)
                                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.padding(top = 4.dp)) {
                                        if (openTodoCount > 0) {
                                            TextButton(onClick = onOpenTodos) {
                                                Text("查看待办 ($openTodoCount)", color = VisorColors.Primary, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                                            }
                                        }
                                        if (idleSessionCount > 0) {
                                            TextButton(onClick = { nowView = "sessions" }) {
                                                Text("最近会话 ($idleSessionCount)", color = VisorColors.TextSecondary, fontSize = 13.sp)
                                            }
                                        }
                                    }
                                }
                                nowView == "sessions" -> EmptyHintBlock(title = "最近 24 小时暂无可继续会话", subtitle = "在下方直接派发新任务")
                                else -> EmptyHintBlock(title = "暂无已完成任务", subtitle = "完成后的 Agent 任务会归档在这里")
                            }
                        }
                    }

                    for (group in displayGroups) {
                        val key = groupKey(group)
                        val collapsed = isCollapsed(group)
                        item(key = "header:$key") {
                            SectionHeaderRow(
                                title = group.title,
                                badge = group.items.size.toString(),
                                highlight = group.items.any { it.isAttention || it.statusBucket == "running" },
                                expanded = !collapsed,
                                onToggle = { collapsedGroups[key] = !collapsed },
                                actionLabel = if (group.projectName.isNotBlank()) "项目大盘 ›" else null,
                                onAction = onOpenProjectsHub
                            )
                        }
                        if (collapsed) continue

                        val shownItems = group.visibleItems(hasSearch, showAll = expandedCaps[key] == true)
                        items(shownItems, key = { it.uid }) { entry ->
                            val task = entry.task
                            val local = entry.localAgent
                            if (local != null) {
                                val searchMatchedChildOnly = !useFlatToolView &&
                                    entry.children.isNotEmpty() &&
                                    tokens.isNotEmpty() &&
                                    !UnifiedTaskCatalog.matchesOwnSearch(entry, tokens)
                                val childrenOpen = expandedChildrenUids[entry.uid] ?: searchMatchedChildOnly
                                GroupedSurface {
                                    CompactAntigravityRow(
                                        entry = entry,
                                        group = group,
                                        searchTokens = tokens,
                                        flatToolMode = useFlatToolView,
                                        childrenExpanded = childrenOpen,
                                        showAllChildren = showAllChildrenUids[entry.uid] == true || searchMatchedChildOnly,
                                        onToggleChildren = { expandedChildrenUids[entry.uid] = !childrenOpen },
                                        onShowMoreChildren = { showAllChildrenUids[entry.uid] = true },
                                        onOpenChild = { child ->
                                            val childLocal = child.localAgent
                                            if (childLocal != null) {
                                                onOpenAgyConvDetail(child.nodeId, childLocal)
                                            }
                                        },
                                        onOpenParent = { nodeId, parentId, parentAgent, parentTitle ->
                                            val liveParent = state.nodes
                                                .firstOrNull { it.id == nodeId }
                                                ?.localAgents
                                                ?.firstOrNull { it.id == parentId }
                                            onOpenAgyConvDetail(
                                                nodeId,
                                                liveParent ?: LocalAgentTaskDto(
                                                    id = parentId,
                                                    agent = parentAgent.ifBlank { "antigravity" },
                                                    title = parentTitle,
                                                    cleanTitle = parentTitle,
                                                    status = "idle"
                                                )
                                            )
                                        },
                                        onClick = { onOpenAgyConvDetail(entry.nodeId, local) }
                                    )
                                }
                            } else if (task != null && entry.source == UnifiedItemSource.TODO) {
                                GroupedSurface {
                                    CleanTodoRow(
                                        entry = entry,
                                        group = group,
                                        searchTokens = tokens,
                                        onToggle = { onToggleManual(task) },
                                        onDelete = { onDeleteTask(task.id) }
                                    )
                                }
                            } else if (task != null) {
                                val primarySub = entry.primarySub
                                val resolvedSession = remember(task, primarySub, state.nodes, state.convProbeCache) {
                                    TaskConversationResolver.resolve(task, primarySub, state.nodes, state.convProbeCache)
                                }
                                val openDetail = { openDestination(task, primarySub) }
                                val jumpSession = { onJumpToTaskConversation(task, primarySub) }
                                if (entry.statusBucket == "done") {
                                    GroupedSurface {
                                        CompactCompletedTaskRow(entry, group, tokens, resolvedSession, jumpSession, openDetail)
                                    }
                                } else {
                                    CalmTaskCard(
                                        entry = entry,
                                        group = group,
                                        searchTokens = tokens,
                                        updatedAt = state.liveLogTimes[primarySub?.id.orEmpty()] ?: 0L,
                                        liveLog = state.liveSubTaskLogs[primarySub?.id.orEmpty()].orEmpty(),
                                        pendingApprovals = state.pendingApprovals,
                                        resolvedSession = resolvedSession,
                                        replyTargets = repliesByTask[task.id].orEmpty().map { it.first }
                                            .filterNot { sub -> triageItems.any { it.subTaskId == sub.id } },
                                        onOpenReply = { onOpenThread(it.threadTarget(task.id)) },
                                        onJumpSession = jumpSession,
                                        onOpenDetail = openDetail,
                                        nodes = state.nodes,
                                        onOpenSub = { openDestination(task, it) },
                                        onConfirm = { onConfirmTask(task.id) },
                                        onCancel = { onCancelTask(task.id) },
                                        onDecideApproval = onDecideApproval,
                                        onApproveSubTask = { subId -> onReviewSubTask(subId, true, "") },
                                        onRetrySubTask = { subId -> onRetrySubTask(subId, "") }
                                    )
                                }
                            }
                        }
                        val hiddenCount = group.items.size - shownItems.size
                        if (hiddenCount > 0) {
                            item(key = "more:$key") {
                                TextButton(
                                    onClick = { expandedCaps[key] = true },
                                    modifier = Modifier.fillMaxWidth()
                                ) {
                                    Text("展开剩余 $hiddenCount 项（共 ${group.items.size} 项）", color = VisorColors.Primary)
                                }
                            }
                        }
                    }
                }
            }
        }

        HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)
        Column(Modifier.fillMaxWidth()) {
            // 4. Voice Recording / Transcribing Strip (only visible during voice capture)
            AnimatedVisibility(
                visible = isListening || state.transcribingVoice || voiceHint.isNotBlank(),
                enter = fadeIn() + expandVertically(),
                exit = fadeOut() + shrinkVertically()
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(if (isListening || state.transcribingVoice) VisorColors.PrimarySoft else VisorColors.AmberSoft)
                        .padding(horizontal = 18.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    if (isListening) {
                        val dotSize = (8 + (voiceVolume * 8)).dp
                        Box(
                            modifier = Modifier
                                .size(dotSize)
                                .clip(CircleShape)
                                .background(VisorColors.Primary)
                        )
                        Spacer(Modifier.width(10.dp))
                        Text(
                            text = "录音中 ${String.format("%02d:%02d", listeningSeconds / 60, listeningSeconds % 60)}",
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.Primary,
                            modifier = Modifier.weight(1f)
                        )
                        TextButton(onClick = { voiceController.cancelListening() }) {
                            Text("取消", fontSize = 13.sp, color = VisorColors.TextSecondary)
                        }
                        Button(
                            onClick = { voiceController.stopAndFinish() },
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                            modifier = Modifier.height(32.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) {
                            Text("转成文字", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                        }
                    } else if (state.transcribingVoice) {
                        CircularProgressIndicator(modifier = Modifier.size(15.dp), strokeWidth = 2.dp, color = VisorColors.Primary)
                        Spacer(Modifier.width(10.dp))
                        Text("正在转写…", fontSize = 13.sp, color = VisorColors.TextPrimary)
                    } else {
                        Text(
                            text = voiceHint,
                            fontSize = 12.sp,
                            color = VisorColors.Amber,
                            modifier = Modifier.weight(1f)
                        )
                        Text(
                            text = "知道了",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.Amber,
                            modifier = Modifier
                                .clickable { voiceHint = "" }
                                .padding(horizontal = 6.dp, vertical = 2.dp)
                        )
                    }
                }
            }

            // Single-row composer
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.NavBg)
                    .padding(horizontal = 12.dp, vertical = 10.dp)
            ) {
                // Show removable staged-todo chip when incubating a todo into an Agent prompt
                state.stagedTodo?.let { staged ->
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 7.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(VisorColors.PrimarySoft)
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Text(
                            text = "来自待办：${staged.title}（完成后自动回勾）",
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.Primary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f)
                        )
                        Icon(
                            imageVector = Icons.Default.Close,
                            contentDescription = "取消关联待办",
                            tint = VisorColors.Primary,
                            modifier = Modifier
                                .size(16.dp)
                                .clickable { onClearStagedTodo() }
                        )
                    }
                }

                val agentMode = composerMode == "agent"
                val hasCustomContext = !agentMode || state.selectedProject != null ||
                    state.selectedNodeIds.isNotEmpty() || preferredTool != "auto" || preferredExec != "auto" || requiresConfirm
                if (agentMode) {
                    val toolLabel = when (request.preferredTool) {
                        "auto" -> "自动工具"
                        "shell" -> "终端"
                        "omp" -> request.model.substringAfterLast('/').ifBlank { "OMP" }
                        else -> UnifiedTaskCatalog.toolLabel(request.preferredTool)
                    }
                    Row(
                        Modifier.fillMaxWidth().padding(bottom = 5.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp)
                    ) {
                        TargetChoice(state.selectedProject?.name?.ifBlank { "已选项目" } ?: "自动匹配项目",
                            state.selectedProject != null, Modifier.weight(1.12f)) {
                            focusManager.clearFocus()
                            showProjectPicker = true
                        }
                        TargetChoice(target.label, request.targetNodeIds.isNotEmpty(), Modifier.weight(1f)) {
                            focusManager.clearFocus()
                            showNodePicker = true
                        }
                        TargetChoice(toolLabel, request.preferredTool != "auto", Modifier.weight(1f)) {
                            focusManager.clearFocus()
                            showToolPicker = true
                        }
                        if (commandInput.isNotBlank() && optimizedOriginal == null && issue == null) {
                            Text(if (optimizingPrompt) "取消" else "优化", fontSize = 13.sp,
                                fontWeight = FontWeight.SemiBold, color = VisorColors.Primary,
                                modifier = Modifier.clip(RoundedCornerShape(10.dp))
                                    .clickable(enabled = !composer.sending) { triggerOptimizePrompt() }
                                    .padding(horizontal = 7.dp, vertical = 8.dp))
                        }
                    }
                    val options = buildList {
                        when (request.preferredExecutor) {
                            "cli" -> add("命令行")
                            "desktop" -> add("桌面端")
                            "computer_use" -> add("视觉")
                        }
                        if (requiresConfirm) add("先核对")
                        if (request.forceNewSession) add("新会话")
                        if (request.preferredTool != preferredTool) add("指令指定工具")
                    }
                    if (options.isNotEmpty()) {
                        Text(options.joinToString(" · "), fontSize = 12.sp, color = VisorColors.Primary,
                            modifier = Modifier.clickable { showToolPicker = true }.padding(start = 6.dp, bottom = 5.dp))
                    }
                    if (issue != null || target.notice.isNotEmpty()) {
                        val hint = when {
                            target.unavailable -> target.notice
                            checkedList -> "列表里已有这条任务？"
                            else -> issue?.message ?: target.notice
                        }
                        Row(Modifier.fillMaxWidth().padding(bottom = 5.dp)
                            .clip(RoundedCornerShape(10.dp)).background(VisorColors.SurfaceMuted)
                            .padding(start = 10.dp, end = 4.dp),
                            verticalAlignment = Alignment.CenterVertically) {
                            Text(hint, color = if (issue == null) VisorColors.Amber else VisorColors.Coral,
                                fontSize = 12.sp, maxLines = 2, overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f).padding(vertical = 7.dp))
                            val action = when {
                                target.unavailable -> if (state.selectedProject != null) "换项目" else "换电脑"
                                issue?.canRetry == true -> "重试"
                                checkedList -> "已找到，清空草稿"
                                issue == DispatchIssue.UNKNOWN -> "查看任务"
                                issue == DispatchIssue.ACCESS -> "检查连接"
                                else -> "换电脑"
                            }
                            Text(action, fontSize = 13.sp, color = VisorColors.Primary, fontWeight = FontWeight.SemiBold,
                                modifier = Modifier.clickable(enabled = !composer.sending) {
                                    when {
                                        target.unavailable -> if (state.selectedProject != null) showProjectPicker = true else showNodePicker = true
                                        issue == DispatchIssue.ACCESS -> onOpenSettings()
                                        checkedList -> {
                                            if (composer.acknowledgeDispatch(request) && request.sourceTodoId.isNotBlank()) {
                                                onClearStagedTodo()
                                            }
                                        }
                                        issue == DispatchIssue.UNKNOWN -> checkTasks()
                                        issue != null -> submitCommand()
                                        else -> showNodePicker = true
                                    }
                                }.padding(horizontal = 8.dp, vertical = 9.dp))
                            if (issue != null && issue != DispatchIssue.UNKNOWN) {
                                Icon(Icons.Default.Close, contentDescription = "关闭发送提示", tint = VisorColors.TextMuted,
                                    modifier = Modifier.clickable { composer.failedDispatch = null }.padding(8.dp).size(16.dp))
                            }
                        }
                    }
                } else {
                    val label = if (composerMode == "todo") state.selectedProject?.name?.let { "待办 · $it" } ?: "记个人待办（无项目）"
                        else state.selectedProject?.name?.let { "仅问答 · $it" } ?: "仅问答 · 保存到助理会话"
                    TargetChoice(label, true, Modifier.padding(bottom = 6.dp)) { showComposerOptions = true }
                }

                if (optimizedOriginal != null) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(bottom = 7.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .background(VisorColors.PrimarySoft)
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Text(
                            text = "✨ 已优化提示词（${optimizedReason.ifBlank { "可编辑后发布" }}）",
                            fontSize = 11.5.sp,
                            color = VisorColors.TextPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f)
                        )
                        Text(
                            text = "还原",
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.TextSecondary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .clickable(enabled = !composer.sending) {
                                    commandInput = optimizedOriginal.orEmpty()
                                    optimizedOriginal = null
                                    optimizedReason = ""
                                }
                                .padding(horizontal = 6.dp, vertical = 2.dp)
                        )
                    }
                }

                ImageAttachmentTray(
                    items = pendingImages,
                    errorText = attachError,
                    onRemove = { lid -> pendingImages.removeAll { it.localId == lid } },
                    onRetry = { lid ->
                        val idx = pendingImages.indexOfFirst { it.localId == lid }
                        if (idx >= 0) {
                            val retrying = pendingImages[idx].copy(status = "uploading", error = "")
                            pendingImages[idx] = retrying
                            attachError = ""
                            startUploadImage(retrying)
                        }
                    },
                    onDismissError = { attachError = "" },
                    modifier = Modifier.padding(bottom = if (pendingImages.isNotEmpty() || attachError.isNotBlank()) 8.dp else 0.dp)
                )

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Bottom,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    // Single iMessage-style "+" button (Photo attachment + Project + Mode + Execution options)
                    val plusHighlighted = hasCustomContext || pendingImages.isNotEmpty()
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(if (plusHighlighted) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .clickable { showComposerOptions = true },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Default.Add,
                            contentDescription = "添加图片或设置",
                            tint = if (plusHighlighted) VisorColors.Primary else VisorColors.TextSecondary,
                            modifier = Modifier.size(21.dp)
                        )
                    }

                    // Spacious Apple Pill Input Box
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(22.dp))
                            .background(VisorColors.SurfaceMuted)
                            .padding(horizontal = 15.dp, vertical = 9.dp),
                        contentAlignment = Alignment.CenterStart
                    ) {
                        if (commandInput.isEmpty()) {
                            Text(
                                text = when {
                                    pendingImages.isNotEmpty() -> "补充说明（可选），发给电脑…"
                                    composerMode == "todo" -> state.selectedProject?.name?.let { "为「$it」记一条待办…" } ?: "记一条个人待办（可点上方归属项目）…"
                                    composerMode == "ask" -> "只问答，保存到助理会话…"
                                    state.nodes.isEmpty() -> "输入任务指令…"
                                    target.unavailable -> "输入任务指令…"
                                    target.notice.isNotBlank() -> "输入任务指令，发送后排队…"
                                    state.selectedProject != null -> "在 ${state.selectedProject.name} 里发布任务…"
                                    else -> if (requiresConfirm) "输入任务指令，发送后先核对…" else "输入任务指令…"
                                },
                                fontSize = 15.sp,
                                color = VisorColors.TextMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                        BasicTextField(
                            value = commandInput,
                            onValueChange = { commandInput = it },
                            modifier = Modifier.fillMaxWidth().focusRequester(mainInputFocus),
                            textStyle = TextStyle(
                                fontSize = 15.sp,
                                lineHeight = 21.sp,
                                color = VisorColors.TextPrimary
                            ),
                            maxLines = 4,
                            cursorBrush = SolidColor(VisorColors.Primary),
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = { submitCommand() })
                        )
                    }

                    // Primary smart Send (↑) / Voice (Mic) single button
                    val canSend = commandInput.isNotBlank() || pendingImages.isNotEmpty()
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(
                                when {
                                    canSend || isListening -> VisorColors.Primary
                                    else -> VisorColors.InkButtonBg
                                }
                            )
                            .clickable(enabled = !composer.sending && !state.sendingCommand) {
                                when {
                                    canSend -> submitCommand()
                                    isListening -> voiceController.stopAndFinish()
                                    composer.canStartVoice() -> startVoiceCapture()
                                    else -> Unit
                                }
                            },
                        contentAlignment = Alignment.Center
                    ) {
                        if (composer.sending) {
                            androidx.compose.material3.CircularProgressIndicator(
                                modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = Color.White
                            )
                        } else Icon(
                            imageVector = when {
                                canSend -> Icons.Default.ArrowUpward
                                isListening -> Icons.Default.Stop
                                else -> Icons.Default.Mic
                            },
                            contentDescription = if (canSend) "发送" else if (isListening) "停止录音并转为文字" else "语音输入",
                            tint = if (canSend || isListening) Color.White else VisorColors.InkButtonFg,
                            modifier = Modifier.size(19.dp)
                        )
                    }
                }
            }
        }
    }

    // --- Layered BottomSheets (Progressive Disclosure) ---

    if (showProjectFilter) {
        val projects = remember(catalog, filters) {
            UnifiedTaskCatalog.computeProjectFacets(catalog, filters).drop(6)
        }
        CatalogProjectFilterSheet(
            projects = projects,
            selectedProject = filters.projectFilter,
            onSelect = {
                updateFilters(filters.copy(projectFilter = it))
                showProjectFilter = false
            },
            onDismiss = { showProjectFilter = false }
        )
    }

    if (showNodePicker) {
        ComputerPickerSheet(state.nodes, state.selectedNodeIds, state.selectedProject,
            onSelect = onSelectComputers, onDismiss = { showNodePicker = false })
    }

    if (showComposerOptions || showToolPicker) {
        ComposerOptionsBottomSheet(
            toolsOnly = showToolPicker,
            composerMode = composerMode,
            selectedProject = state.selectedProject,
            recentProjects = allProjects.take(5),
            preferredTool = preferredTool,
            preferredExec = preferredExec,
            requiresConfirm = requiresConfirm,
            forceNewSession = state.forceNewSession,
            photoCount = pendingImages.size,
            canOptimizePrompt = commandInput.isNotBlank() && !composer.sending && !optimizingPrompt,
            onOptimizePrompt = triggerOptimizePrompt,
            onPickPhotos = {
                photoPickerLauncher.launch(
                    PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)
                )
            },
            onModeChange = { next ->
                if (next != "agent" && pendingImages.isNotEmpty()) {
                    attachError = "请先移除图片，再切换问答或待办"
                    showComposerOptions = false
                } else if (next != composerMode) {
                    composer.invalidate()
                    composer.clearPreview()
                    composerMode = next
                    attachError = ""
                }
            },
            onSelectProject = onSelectProject,
            onOpenFullProjectPicker = { showProjectPicker = true },
            onToolChange = { preferredTool = it },
            onExecChange = { preferredExec = it },
            ompModels = remember(state.nodes) {
                state.nodes.sortedBy { it.status == "offline" }.flatMap { it.ompModels }.distinct()
            },
            selectedOmpModel = state.selectedOmpModel,
            onSelectOmpModel = onSelectOmpModel,
            onRequiresConfirmChange = { requiresConfirm = it },
            onForceNewSessionChange = onForceNewSessionChange,
            onDismiss = { showComposerOptions = false; showToolPicker = false }
        )
    }

    if (showProjectPicker) {
        ProjectPickerBottomSheet(
            projects = allProjects,
            selectedProject = state.selectedProject,
            onSelect = { proj -> onSelectProject(proj) },
            onDismiss = { showProjectPicker = false }
        )
    }

    if (state.fleetReportExpanded) {
        state.fleetReport?.let { rep ->
            FleetReportBottomSheet(
                report = rep,
                isSpeaking = speakingKey == "report",
                onToggleSpeak = { playOnDemand("report", rep.summaryText) },
                onChangePeriod = onLoadReport,
                onDismiss = onDismissReport
            )
        }
    }

    activeDetailTask?.let { task ->
        val primarySub = task.subtasks.firstOrNull { it.id == detailSubId } ?: task.subtasks.singleOrNull()?.takeIf { detailSubId == null }
        val toThreadTarget: (SubTaskDto) -> ThreadTarget = { it.threadTarget(task.id) }
        val primaryKey = primarySub?.let { toThreadTarget(it).scopeKey }.orEmpty()
        TaskDetailBottomSheet(
            task = task,
            primarySub = primarySub,
            retrying = primarySub?.id in state.retryingIds,
            reviewing = primarySub?.id in state.reviewingIds,
            actionError = state.taskActionErrors[primarySub?.id],
            onSelectSub = { detailSubId = it },
            project = primarySub?.registeredProject(task, allProjects),
            onReuseProject = { project ->
                if (commandInput.isNotBlank() || pendingImages.isNotEmpty() || state.stagedTodo != null ||
                    composer.sending || composer.optimizing || isListening) {
                    draftNotice = true
                } else {
                    composer.clearPreview()
                    composerMode = "agent"
                    onSelectProject(project)
                    detailTaskId = null
                    showFocus()
                    focusNewTask = true
                }
            },
            queued = primaryKey in state.queuedFollowUps,
            onCancelQueue = { onCancelQueue(primaryKey) },
            nodes = state.nodes,
            convProbeCache = state.convProbeCache,
            screenshotPolicy = state.screenshotPolicy,
            runsBySubTask = state.runsBySubTask,
            resolveArtifactUrl = resolveArtifactUrl,
            pendingApprovals = state.pendingApprovals,
            liveLogs = state.liveSubTaskLogs,
            liveLogTimes = state.liveLogTimes,
            messages = if (primaryKey.isNotBlank()) state.threadMessagesByKey[primaryKey].orEmpty() else emptyList(),
            draftText = if (primaryKey.isNotBlank()) state.threadDrafts[primaryKey].orEmpty() else "",
            sendingMessage = primaryKey.isNotBlank() && state.sendingThreadKeys.contains(primaryKey),
            sendError = if (primaryKey.isNotBlank()) state.threadSendErrors[primaryKey] else null,
            speakingKey = speakingKey,
            onEnsureLiveLog = onEnsureSubTaskLiveLog,
            onEnsureRuns = onEnsureSubTaskRuns,
            onEnsureMessages = { st -> onEnsureThreadMessages(toThreadTarget(st)) },
            onDraftChange = { st, txt -> onUpdateThreadDraft(toThreadTarget(st), txt) },
            onSendDirectMessage = { st, txt -> onSendDirectThreadMessage(toThreadTarget(st), txt) },
            onRetrySendMessage = { st -> onRetryThreadSend(toThreadTarget(st)) },
            onClearSendError = { st -> onClearThreadSendError(toThreadTarget(st)) },
            onDismiss = { detailTaskId = null },
            onPlayText = playOnDemand,
            onConfirmTask = { onConfirmTask(task.id) },
            onCancelTask = { onCancelTask(task.id) },
            onDeleteTask = { onDeleteTask(task.id) },
            onDecideApproval = onDecideApproval,
            onApproveSubTask = { subId -> onReviewSubTask(subId, true, "") },
            onRequestRejectSubTask = { st -> rejectTarget = st.id to task.title },
            onRetrySubTask = onRetrySubTask,
            onOpenThread = { st -> onOpenThread(toThreadTarget(st)) },
            onJumpSession = { st -> onJumpToTaskConversation(task, st) },
            onReportIssue = { st -> onReportTaskIssue(task, st) },
            onOpenAttachment = onOpenAttachment,
            onOpenWorkspaceFile = onOpenWorkspaceFile
        )
    }

    // AntigravityDetailBottomSheet is hosted globally in MainActivity so Dispatch, Projects & Thread open in place.

    rejectTarget?.let { (subId, title) ->
        RejectFeedbackBottomSheet(
            title = title,
            onDismiss = { rejectTarget = null },
            onConfirmReject = { comment -> onReviewSubTask(subId, false, comment) }
        )
    }
}

private val CardShape = RoundedCornerShape(16.dp)

@Composable
private fun SectionHeaderRow(
    title: String,
    badge: String = "",
    highlight: Boolean = false,
    expanded: Boolean? = null,
    onToggle: (() -> Unit)? = null,
    actionLabel: String? = null,
    onAction: (() -> Unit)? = null
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .then(if (onToggle != null) Modifier.clickable(onClick = onToggle) else Modifier)
            .padding(top = 6.dp, bottom = 2.dp, start = 2.dp, end = 2.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = title,
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold,
                color = if (highlight) VisorColors.TextPrimary else VisorColors.TextSecondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f, fill = false)
            )
            if (badge.isNotBlank()) {
                Spacer(Modifier.width(6.dp))
                Text(
                    text = badge,
                    fontSize = 11.5.sp,
                    color = if (highlight) VisorColors.Primary else VisorColors.TextMuted
                )
            }
        }
        if (actionLabel != null && onAction != null) {
            Text(
                text = actionLabel,
                fontSize = 12.sp,
                color = VisorColors.TextMuted,
                maxLines = 1,
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .clickable(onClick = onAction)
                    .padding(horizontal = 6.dp, vertical = 2.dp)
            )
        }
        if (expanded != null) {
            Icon(
                imageVector = if (expanded) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown,
                contentDescription = null,
                tint = VisorColors.TextMuted,
                modifier = Modifier.size(18.dp)
            )
        }
    }
}

@Composable
private fun GroupedSurface(content: @Composable () -> Unit) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(CardShape)
            .background(VisorColors.CardBg)
            .border(0.6.dp, VisorColors.CardBorder, CardShape)
    ) {
        content()
    }
}

/**
 * Calm Level-1 Active Task Card:
 * - Zero bare-X delete icon, zero clutter of 4-5 inline buttons
 * - Shows clear status, title, up to 3 lines of live preview, and at most ONE primary quick action
 * - Tap anywhere to open the layered TaskDetailBottomSheet
 */
@Composable
private fun CalmTaskCard(
    entry: UnifiedTaskItem,
    group: UnifiedTaskGroup,
    searchTokens: List<String>,
    liveLog: String = "",
    updatedAt: Long = 0,
    replyTargets: List<SubTaskDto>,
    onOpenReply: (SubTaskDto) -> Unit,
    pendingApprovals: List<ApprovalDto>,
    resolvedSession: ResolvedTaskConversation? = null,
    onJumpSession: () -> Unit = {},
    onOpenDetail: () -> Unit,
    nodes: List<NodeDto>,
    onOpenSub: (SubTaskDto) -> Unit,
    onConfirm: () -> Unit,
    onCancel: () -> Unit,
    onDecideApproval: (approvalId: String, approve: Boolean) -> Unit,
    onApproveSubTask: (subTaskId: String) -> Unit,
    onRetrySubTask: (subTaskId: String) -> Unit
) {
    val task = entry.task ?: return
    val primarySub = entry.primarySub
    val stage = entry.statusDetail
    val stageColor = when (stage) {
        "running" -> VisorColors.Primary
        "waiting_approval", "pending_review" -> VisorColors.Amber
        "failed" -> VisorColors.Coral
        else -> VisorColors.TextMuted
    }
    val borderColor = when (stage) {
        "waiting_approval" -> VisorColors.Amber.copy(alpha = 0.6f)
        "running" -> VisorColors.Primary.copy(alpha = 0.35f)
        "pending_review" -> VisorColors.Amber.copy(alpha = 0.35f)
        else -> VisorColors.CardBorder
    }
    val timeLabel = remember(entry.timestamp) { formatTimeHHmm(entry.timestamp) }
    val matchingApproval = pendingApprovals.forSubtask(task, primarySub)
    val reviewSub = primarySub?.takeIf { it.status == "pending_review" }
    val retrySub = primarySub?.takeIf { it.status == "failed" || it.status == "blocked" }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(CardShape)
            .background(VisorColors.CardBg)
            .border(0.7.dp, borderColor, CardShape)
            .clickable(onClick = onOpenDetail)
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 13.dp),
            verticalArrangement = Arrangement.spacedBy(7.dp)
        ) {
            // Top meta line (Status + Machine/Time — NO brutal X!)
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                when (stage) {
                    "running" -> CircularProgressIndicator(
                        modifier = Modifier.size(13.dp),
                        strokeWidth = 2.dp,
                        color = stageColor
                    )
                    "failed" -> Icon(
                        Icons.Default.ErrorOutline,
                        contentDescription = null,
                        tint = stageColor,
                        modifier = Modifier.size(14.dp)
                    )
                    else -> Box(
                        modifier = Modifier
                            .size(8.dp)
                            .clip(CircleShape)
                            .background(stageColor)
                    )
                }
                if (showCatalogStatus(entry, group)) {
                    Spacer(Modifier.width(7.dp))
                    Text(entry.statusLabel, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = stageColor, maxLines = 1)
                }
                Text(
                    listOf(if (task.subtasks.size > 1) task.destinationCount() else entry.machineName, timeLabel).filter { it.isNotBlank() }.joinToString(" · "),
                    modifier = Modifier.weight(1f).padding(horizontal = 5.dp),
                    fontSize = 11.5.sp,
                    color = VisorColors.TextMuted,
                    textAlign = TextAlign.End,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                Icon(
                    Icons.AutoMirrored.Filled.KeyboardArrowRight,
                    contentDescription = "查看详情",
                    tint = VisorColors.TextMuted.copy(alpha = 0.6f),
                    modifier = Modifier.size(16.dp)
                )
            }

            // Crisp Semantic Title (+ quiet project tag pill if bound to a workspace)
            Text(
                text = catalogTitle(entry.title, searchTokens),
                fontSize = 15.5.sp,
                lineHeight = 21.sp,
                fontWeight = FontWeight.SemiBold,
                color = VisorColors.TextPrimary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
            CatalogItemBadges(entry, group)
            if (task.subtasks.size > 1 && stage != "pending_confirm") {
                ComputerRows(task, nodes, onOpenSub = onOpenSub)
            }

            // Antigravity-desktop-style Live Activity Stream (seeds from backend liveActivity if WS buffer hasn't arrived yet)
            if (stage == "running") {
                val seededLiveLog = primarySub?.progressText(liveLog, null).orEmpty().ifBlank {
                    if (task.subtasks.size <= 1) entry.liveActivity else ""
                }
                AntigravityLivePreviewCard(
                    liveLog = seededLiveLog,
                    warning = primarySub?.progressWarning().orEmpty(),
                    updatedAt = maxOf(updatedAt, primarySub?.liveUpdatedAt ?: 0L),
                    agentTool = primarySub?.agentTool.orEmpty(),
                    executorType = primarySub?.executorType.orEmpty(),
                    showToolLabel = task.subtasks.size > 1,
                    showWorkspace = !group.hideProjectTag && entry.projectName.isBlank()
                )
            } else {
                // Concise Preview
                val preview = when {
                    stage == "waiting_approval" && matchingApproval != null ->
                        matchingApproval.description.ifBlank { matchingApproval.commandPreview }
                    stage == "failed" -> entry.errorText.ifBlank { entry.summaryText }
                    else -> entry.summaryText
                }
                if (preview.isNotBlank()) {
                    VisorMarkdownPreview(
                        markdown = preview,
                        fontSize = 13.sp,
                        lineHeight = 19.sp,
                        color = when (stage) {
                            "waiting_approval" -> VisorColors.Amber
                            "failed" -> VisorColors.Coral
                            else -> VisorColors.TextSecondary
                        },
                        maxLines = 3
                    )
                }
            }

            replyTargets.forEach { sub ->
                val label = if (task.subtasks.size > 1) "新回复 · ${sub.recipient}" else "查看新回复"
                Text(
                    "$label ›", fontSize = 13.sp, color = VisorColors.Primary,
                    maxLines = 1, overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.fillMaxWidth().clickable { onOpenReply(sub) }.padding(vertical = 7.dp)
                )
            }

            // At most ONE high-value quick action pill directly on the card (+ session jump pill)
            if (task.subtasks.size <= 1 || stage == "pending_confirm") when (stage) {
                "waiting_approval" -> if (matchingApproval != null) {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(top = 2.dp)) {
                        Button(
                            onClick = { onDecideApproval(matchingApproval.id, true) },
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                            modifier = Modifier.height(30.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                        ) { Text("允许继续", fontSize = 12.sp, fontWeight = FontWeight.SemiBold) }
                        TextButton(
                            onClick = { onDecideApproval(matchingApproval.id, false) },
                            contentPadding = PaddingValues(horizontal = 8.dp),
                            modifier = Modifier.height(30.dp)
                        ) { Text("拒绝", fontSize = 12.sp, color = VisorColors.Coral) }
                        Spacer(Modifier.weight(1f))
                        if (resolvedSession?.available == true) {
                            SessionJumpPill(resolved = resolvedSession, onClick = onJumpSession, compact = true)
                        }
                    }
                }
                "queued" -> if (task.status == "queued" && task.subtasks.size == 1) {
                    TextButton(onClick = onCancel, contentPadding = PaddingValues(horizontal = 4.dp)) {
                        Text("取消排队", fontSize = 13.sp, color = VisorColors.TextSecondary)
                    }
                }
                "pending_confirm" -> {
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(top = 2.dp)) {
                        Button(
                            onClick = onConfirm,
                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                            modifier = Modifier.height(30.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) { Text("立即派发", fontSize = 12.sp, fontWeight = FontWeight.SemiBold) }
                        TextButton(onClick = onCancel, modifier = Modifier.height(30.dp)) {
                            Text("取消", fontSize = 12.sp, color = VisorColors.TextMuted)
                        }
                        Spacer(Modifier.weight(1f))
                        if (resolvedSession?.available == true) {
                            SessionJumpPill(resolved = resolvedSession, onClick = onJumpSession, compact = true)
                        }
                    }
                }
                "pending_review" -> if (reviewSub != null) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Button(
                            onClick = { onApproveSubTask(reviewSub.id) },
                            contentPadding = PaddingValues(horizontal = 13.dp, vertical = 0.dp),
                            modifier = Modifier.height(30.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                        ) {
                            Icon(Icons.Default.Check, contentDescription = null, modifier = Modifier.size(13.dp))
                            Spacer(Modifier.width(4.dp))
                            Text("验收通过", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                        }
                        Spacer(Modifier.weight(1f))
                        if (resolvedSession?.available == true) {
                            SessionJumpPill(resolved = resolvedSession, onClick = onJumpSession, compact = true)
                        } else {
                            Text("点卡片查看全部或重做", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                        }
                    }
                }
                "running" -> {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = "停止",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.Coral,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.Coral.copy(alpha = 0.12f))
                                .clickable(onClick = onCancel)
                                .padding(horizontal = 11.dp, vertical = 4.dp)
                        )
                        Spacer(Modifier.weight(1f))
                        if (resolvedSession?.available == true) {
                            SessionJumpPill(resolved = resolvedSession, onClick = onJumpSession, compact = true)
                        } else {
                            Text("点卡片看详情", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                        }
                    }
                }
                "failed" -> if (retrySub != null) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Button(
                            onClick = { onRetrySubTask(retrySub.id) },
                            contentPadding = PaddingValues(horizontal = 13.dp, vertical = 0.dp),
                            modifier = Modifier.height(30.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) { Text("重试", fontSize = 12.sp, fontWeight = FontWeight.SemiBold) }
                        Spacer(Modifier.weight(1f))
                        if (resolvedSession?.available == true) {
                            SessionJumpPill(resolved = resolvedSession, onClick = onJumpSession, compact = true)
                        } else {
                            Text("点卡片可换工具重跑", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                        }
                    }
                }
                else -> if (resolvedSession?.available == true) {
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                        horizontalArrangement = Arrangement.End,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        SessionJumpPill(resolved = resolvedSession, onClick = onJumpSession, compact = true)
                    }
                }
            }
        }

        if (stage == "running") {
            LinearProgressIndicator(
                modifier = Modifier.fillMaxWidth().height(2.dp),
                color = VisorColors.Primary,
                trackColor = VisorColors.PrimarySoft
            )
        }
    }
}

/**
 * Compact Completed Task Row inside GroupedSurface:
 * Displays status, title, and concise 2-line result preview cleanly; tap opens TaskDetailBottomSheet.
 */
@Composable
private fun CompactCompletedTaskRow(
    entry: UnifiedTaskItem,
    group: UnifiedTaskGroup,
    searchTokens: List<String>,
    resolvedSession: ResolvedTaskConversation? = null,
    onJumpSession: () -> Unit = {},
    onClick: () -> Unit
) {
    val isCancelled = entry.statusDetail == "cancelled"
    val timeLabel = remember(entry.timestamp) { formatTimeHHmm(entry.timestamp) }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 16.dp, vertical = 12.dp),
        verticalAlignment = Alignment.Top
    ) {
        Icon(
            imageVector = if (isCancelled) Icons.Default.ErrorOutline else Icons.Default.CheckCircle,
            contentDescription = null,
            tint = if (isCancelled) VisorColors.TextMuted else VisorColors.Emerald,
            modifier = Modifier.padding(top = 2.dp).size(16.dp)
        )
        Spacer(Modifier.width(11.dp))
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = catalogTitle(entry.title, searchTokens),
                    fontSize = 14.5.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                Spacer(Modifier.width(8.dp))
                Text(timeLabel, fontSize = 11.sp, color = VisorColors.TextMuted)
            }
            CatalogItemBadges(entry, group, showStatus = showCatalogStatus(entry, group))
            if (entry.summaryText.isNotBlank()) {
                VisorMarkdownPreview(
                    markdown = entry.summaryText,
                    fontSize = 12.5.sp,
                    lineHeight = 18.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2
                )
            }
            if (resolvedSession?.available == true) {
                Row(
                    modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                    horizontalArrangement = Arrangement.End,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    SessionJumpPill(resolved = resolvedSession, onClick = onJumpSession, compact = true)
                }
            }
        }
    }
}

/**
 * Clean Personal Todo Row inside GroupedSurface:
 * Tap row to toggle done; subtle overflow menu ("···") for deleting — zero accidental bare X!
 */
@Composable
private fun CleanTodoRow(
    entry: UnifiedTaskItem,
    group: UnifiedTaskGroup,
    searchTokens: List<String>,
    onToggle: () -> Unit,
    onDelete: () -> Unit
) {
    val done = entry.statusDetail == "done"
    var menuExpanded by remember { mutableStateOf(false) }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onToggle)
            .padding(start = 16.dp, end = 6.dp, top = 12.dp, bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Icon(
            imageVector = if (done) Icons.Default.CheckCircle else Icons.Default.RadioButtonUnchecked,
            contentDescription = null,
            tint = if (done) VisorColors.Emerald else VisorColors.TextMuted,
            modifier = Modifier.size(20.dp)
        )
        Spacer(Modifier.width(12.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = catalogTitle(entry.title, searchTokens),
                fontSize = 14.5.sp,
                fontWeight = FontWeight.Medium,
                color = if (done) VisorColors.TextMuted else VisorColors.TextPrimary,
                textDecoration = if (done) TextDecoration.LineThrough else TextDecoration.None,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
            if (entry.summaryText.isNotBlank()) {
                Text(
                    text = entry.summaryText,
                    fontSize = 12.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
            }
            CatalogItemBadges(entry, group, showStatus = showCatalogStatus(entry, group))
        }
        Box {
            IconButton(onClick = { menuExpanded = true }, modifier = Modifier.size(32.dp)) {
                Icon(
                    Icons.Default.MoreHoriz,
                    contentDescription = "更多操作",
                    tint = VisorColors.TextMuted.copy(alpha = 0.65f),
                    modifier = Modifier.size(17.dp)
                )
            }
            DropdownMenu(
                expanded = menuExpanded,
                onDismissRequest = { menuExpanded = false },
                containerColor = VisorColors.CardBg
            ) {
                DropdownMenuItem(
                    text = { Text(if (done) "标为未完成" else "标为已完成", fontSize = 13.5.sp) },
                    onClick = {
                        menuExpanded = false
                        onToggle()
                    }
                )
                DropdownMenuItem(
                    text = { Text("删除待办", fontSize = 13.5.sp, color = VisorColors.Coral) },
                    onClick = {
                        menuExpanded = false
                        onDelete()
                    }
                )
            }
        }
    }
}

@Composable
private fun CompactAntigravityRow(
    entry: UnifiedTaskItem,
    group: UnifiedTaskGroup,
    searchTokens: List<String>,
    flatToolMode: Boolean = false,
    childrenExpanded: Boolean = false,
    showAllChildren: Boolean = false,
    onToggleChildren: () -> Unit = {},
    onShowMoreChildren: () -> Unit = {},
    onOpenChild: (UnifiedTaskItem) -> Unit = {},
    onOpenParent: (nodeId: String, parentId: String, parentAgent: String, parentTitle: String) -> Unit = { _, _, _, _ -> },
    onClick: () -> Unit
) {
    val isRunning = entry.statusDetail == "running"
    val visibleChildren = if (flatToolMode) emptyList() else entry.children
    val relBadge = remember(visibleChildren) { UnifiedTaskCatalog.formatChildRelationBadge(visibleChildren) }

    Column(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClick = onClick)
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.Top
        ) {
            Box(modifier = Modifier.padding(top = 4.dp)) {
                if (isRunning) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(12.dp),
                        strokeWidth = 1.8.dp,
                        color = VisorColors.Primary
                    )
                } else {
                    Box(
                        modifier = Modifier
                            .size(7.dp)
                            .clip(CircleShape)
                            .background(if (entry.isAttention) VisorColors.Amber else VisorColors.Emerald)
                    )
                }
            }
            Spacer(Modifier.width(11.dp))
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        text = catalogTitle(entry.title, searchTokens),
                        fontSize = 14.5.sp,
                        fontWeight = if (isRunning) FontWeight.SemiBold else FontWeight.Medium,
                        color = VisorColors.TextPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f)
                    )
                    Spacer(Modifier.width(6.dp))
                    val meta = buildList {
                        if (entry.stepCount > 0) add("${entry.stepCount}步")
                        if (entry.timestamp > 0) add(formatRelativeEpoch(entry.timestamp))
                    }.joinToString(" · ")
                    if (meta.isNotBlank()) {
                        Text(meta, fontSize = 11.sp, color = VisorColors.TextMuted)
                    }
                }
                CatalogItemBadges(entry, group, showStatus = showCatalogStatus(entry, group))
                if (entry.summaryText.isNotBlank()) {
                    VisorMarkdownPreview(
                        markdown = entry.summaryText,
                        fontSize = 12.5.sp,
                        lineHeight = 18.sp,
                        color = VisorColors.TextSecondary,
                        maxLines = 2
                    )
                }
                if (relBadge != null) {
                    val pillBg = when (relBadge.tone) {
                        "running" -> VisorColors.PrimarySoft
                        "blocked" -> VisorColors.AmberSoft
                        else -> VisorColors.SurfaceMuted
                    }
                    val pillFg = when (relBadge.tone) {
                        "running" -> VisorColors.Primary
                        "blocked" -> VisorColors.Amber
                        else -> VisorColors.TextSecondary
                    }
                    Row(
                        modifier = Modifier
                            .padding(top = 2.dp)
                            .clip(RoundedCornerShape(999.dp))
                            .background(pillBg)
                            .border(0.5.dp, VisorColors.CardBorder.copy(alpha = 0.7f), RoundedCornerShape(999.dp))
                            .clickable(onClick = onToggleChildren)
                            .padding(horizontal = 8.dp, vertical = 3.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp)
                    ) {
                        if (relBadge.tone != "idle") {
                            Box(
                                modifier = Modifier
                                    .size(5.dp)
                                    .clip(CircleShape)
                                    .background(pillFg)
                            )
                        }
                        Text(
                            text = "↳ ${relBadge.text}",
                            fontSize = 11.sp,
                            fontWeight = if (relBadge.tone == "idle") FontWeight.Medium else FontWeight.SemiBold,
                            color = pillFg,
                            maxLines = 1
                        )
                        Icon(
                            imageVector = if (childrenExpanded) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown,
                            contentDescription = if (childrenExpanded) "收起子任务" else "展开子任务",
                            tint = pillFg.copy(alpha = 0.8f),
                            modifier = Modifier.size(13.dp)
                        )
                    }
                } else if (entry.parentId.isNotBlank() && entry.nodeId.isNotBlank()) {
                    val relWord = if (entry.relationKind == "subagent") "子代理自" else "委派自"
                    val parentLabel = entry.parentTitle.ifBlank {
                        if (entry.parentAgent.equals("codex", true)) "Codex 父任务" else "Antigravity 父任务"
                    }
                    Text(
                        text = "↳ $relWord $parentLabel",
                        fontSize = 11.sp,
                        color = VisorColors.TextSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .clickable {
                                onOpenParent(entry.nodeId, entry.parentId, entry.parentAgent, parentLabel)
                            }
                            .padding(vertical = 1.dp, horizontal = 2.dp)
                    )
                }
            }
            Spacer(Modifier.width(4.dp))
            Icon(
                Icons.AutoMirrored.Filled.KeyboardArrowRight,
                contentDescription = null,
                tint = VisorColors.TextMuted.copy(alpha = 0.5f),
                modifier = Modifier.padding(top = 2.dp).size(16.dp)
            )
        }

        if (childrenExpanded && visibleChildren.isNotEmpty()) {
            val childCap = 5
            val shownChildren = if (showAllChildren || visibleChildren.size <= childCap) {
                visibleChildren
            } else {
                visibleChildren.take(childCap)
            }
            val hiddenCount = visibleChildren.size - shownChildren.size
            val guideColor = VisorColors.CardBorder
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 26.dp, end = 12.dp, bottom = 10.dp)
                    .drawBehind {
                        val stroke = 1.5.dp.toPx()
                        val padY = 4.dp.toPx()
                        if (size.height > padY * 2) {
                            drawLine(
                                color = guideColor,
                                start = Offset(stroke / 2f, padY),
                                end = Offset(stroke / 2f, size.height - padY),
                                strokeWidth = stroke
                            )
                        }
                    }
                    .padding(start = 11.dp),
                verticalArrangement = Arrangement.spacedBy(2.dp)
            ) {
                shownChildren.forEach { child ->
                    val cRun = child.statusDetail == "running"
                    val cBlk = child.isAttention
                    val isCodex = child.agentKey == "codex"
                    val agBadge = if (child.relationKind == "subagent" && child.agentKey == "antigravity") {
                        child.delegationTag.ifBlank { "子代理" }
                    } else {
                        child.agentLabel.ifBlank { "子任务" }
                    }
                    val cMeta = when {
                        cRun -> "执行中"
                        cBlk -> child.statusLabel.ifBlank { "待处理" }
                        child.timestamp > 0 -> formatRelativeEpoch(child.timestamp)
                        else -> ""
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(8.dp))
                            .clickable { onOpenChild(child) }
                            .padding(horizontal = 7.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(6.dp)
                                .clip(CircleShape)
                                .background(
                                    when {
                                        cRun -> VisorColors.Primary
                                        cBlk -> VisorColors.Amber
                                        else -> VisorColors.TextMuted.copy(alpha = 0.5f)
                                    }
                                )
                        )
                        Text(
                            text = agBadge,
                            fontSize = 10.sp,
                            fontWeight = FontWeight.Medium,
                            color = if (isCodex) VisorColors.Emerald else VisorColors.Primary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(4.dp))
                                .background(if (isCodex) VisorColors.EmeraldSoft else VisorColors.PrimarySoft)
                                .padding(horizontal = 5.dp, vertical = 1.dp)
                        )
                        Text(
                            text = catalogTitle(child.title, searchTokens),
                            fontSize = 12.5.sp,
                            color = VisorColors.TextPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f)
                        )
                        if (cMeta.isNotBlank()) {
                            Text(
                                text = cMeta,
                                fontSize = 10.5.sp,
                                fontWeight = if (cRun || cBlk) FontWeight.Medium else FontWeight.Normal,
                                color = when {
                                    cRun -> VisorColors.Primary
                                    cBlk -> VisorColors.Amber
                                    else -> VisorColors.TextMuted
                                }
                            )
                        }
                        Icon(
                            Icons.AutoMirrored.Filled.KeyboardArrowRight,
                            contentDescription = null,
                            tint = VisorColors.TextMuted.copy(alpha = 0.55f),
                            modifier = Modifier.size(14.dp)
                        )
                    }
                }
                if (hiddenCount > 0) {
                    Text(
                        text = "展开其余 $hiddenCount 个子任务",
                        fontSize = 11.5.sp,
                        color = VisorColors.TextSecondary,
                        modifier = Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .clickable(onClick = onShowMoreChildren)
                            .padding(horizontal = 7.dp, vertical = 4.dp)
                    )
                }
            }
        }
    }
}

private fun showCatalogStatus(entry: UnifiedTaskItem, group: UnifiedTaskGroup): Boolean =
    !group.hideStatusTag || entry.isAttention || entry.statusDetail == "cancelled"

@Composable
private fun catalogTitle(title: String, tokens: List<String>): AnnotatedString {
    val background = VisorColors.PrimarySoft
    val foreground = VisorColors.Primary
    return remember(title, tokens, background, foreground) {
        buildHighlightedText(title, tokens, background, foreground)
    }
}

@Composable
private fun CatalogItemBadges(entry: UnifiedTaskItem, group: UnifiedTaskGroup, showStatus: Boolean = false) {
    val showTool = !group.hideAgentTag
    val showProject = !group.hideProjectTag && entry.projectName.isNotBlank()
    if (!showTool && !showProject && !showStatus) return

    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp)
    ) {
        if (showStatus) {
            val color = when (entry.statusBucket) {
                "running" -> VisorColors.Primary
                "attention" -> if (entry.statusOrder == 0.5) VisorColors.Coral else VisorColors.Amber
                "done" -> if (entry.statusDetail == "done") VisorColors.Emerald else VisorColors.TextMuted
                else -> VisorColors.TextMuted
            }
            Text(entry.statusLabel, fontSize = 10.5.sp, maxLines = 1, softWrap = false, color = color)
        }
        if (showTool) {
            val (foreground, background) = when (entry.agentKey) {
                "gemini_codex" -> VisorColors.Primary to VisorColors.PrimarySoft
                "antigravity" -> VisorColors.Primary to VisorColors.PrimarySoft
                "codex" -> VisorColors.Emerald to VisorColors.EmeraldSoft
                "claude" -> VisorColors.Amber to VisorColors.AmberSoft
                "muse" -> VisorColors.Primary to VisorColors.PrimarySoft
                "omp" -> VisorColors.Emerald to VisorColors.EmeraldSoft
                else -> VisorColors.TextSecondary to VisorColors.SurfaceMuted
            }
            Text(
                text = entry.agentLabel,
                fontSize = 10.sp,
                fontWeight = FontWeight.SemiBold,
                color = foreground,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.widthIn(max = 94.dp)
                    .clip(RoundedCornerShape(6.dp))
                    .background(background)
                    .padding(horizontal = 6.dp, vertical = 1.5.dp)
            )
        }
        if (showProject) {
            ProjectTagBadge(
                projectName = entry.projectName,
                projectPath = entry.projectPath,
                modifier = Modifier.widthIn(max = 150.dp)
            )
        }
    }
}

@Composable
private fun EmptyHintBlock(title: String, subtitle: String) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = 56.dp, bottom = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Text(title, fontSize = 16.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
        Spacer(Modifier.height(6.dp))
        Text(subtitle, fontSize = 12.5.sp, color = VisorColors.TextMuted)
    }
}

@Composable
private fun EmptyStartersView(onPickStarter: (String) -> Unit) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(top = 48.dp, bottom = 20.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Text(
            text = "说一句话，交给电脑执行",
            fontSize = 17.sp,
            fontWeight = FontWeight.SemiBold,
            color = VisorColors.TextPrimary
        )
        Spacer(Modifier.height(6.dp))
        Text(
            text = "进度、结果与提醒会自动同步到这里",
            fontSize = 13.sp,
            color = VisorColors.TextMuted
        )
        Spacer(Modifier.height(22.dp))
        val starters = listOf(
            "现在电脑 Agent 跑了多少任务",
            "上报每台机器修了多少 bug",
            "查看电脑在线状态"
        )
        GroupedSurface {
            starters.forEachIndexed { idx, sample ->
                if (idx > 0) {
                    HorizontalDivider(
                        color = VisorColors.CardBorder,
                        thickness = 0.5.dp,
                        modifier = Modifier.padding(horizontal = 16.dp)
                    )
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable { onPickStarter(sample) }
                        .padding(horizontal = 16.dp, vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text(sample, fontSize = 14.sp, color = VisorColors.TextPrimary, modifier = Modifier.weight(1f))
                    Icon(
                        Icons.AutoMirrored.Filled.KeyboardArrowRight,
                        contentDescription = null,
                        tint = VisorColors.TextMuted,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }
        }
    }
}

private fun formatRelativeEpoch(epochSec: Long): String {
    val diff = (System.currentTimeMillis() / 1000L) - epochSec
    return when {
        diff < 60 -> "刚刚"
        diff < 3600 -> "${diff / 60}分钟前"
        diff < 86400 -> "${diff / 3600}小时前"
        else -> "${diff / 86400}天前"
    }
}

@Composable
private fun QuietSpeakButton(isPlaying: Boolean, onClick: () -> Unit) {
    Box(
        modifier = Modifier
            .size(28.dp)
            .clip(CircleShape)
            .background(if (isPlaying) VisorColors.Primary else Color.Transparent)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center
    ) {
        Icon(
            imageVector = if (isPlaying) Icons.Default.Stop else Icons.AutoMirrored.Filled.VolumeUp,
            contentDescription = if (isPlaying) "停止播报" else "点击播报",
            tint = if (isPlaying) Color.White else VisorColors.TextMuted,
            modifier = Modifier.size(16.dp)
        )
    }
}

private data class ParsedPlannerReply(
    val bodyMarkdown: String,
    val nextActions: List<String>
)

private fun parsePlannerReply(raw: String): ParsedPlannerReply {
    val lines = raw.replace("\r\n", "\n").lines()
    val bodyLines = mutableListOf<String>()
    val actions = mutableListOf<String>()
    var inFence = false

    for (line in lines) {
        val t = line.trim()
        if (t.startsWith("```") || t.startsWith("~~~")) {
            inFence = !inFence
            bodyLines.add(line)
            continue
        }
        if (!inFence && t.startsWith("👉")) {
            val act = t.removePrefix("👉").trim()
            if (act.isNotBlank()) actions.add(act)
            continue
        }
        if (!inFence && (t.startsWith("要不要") || t.startsWith("是否需要") || t.startsWith("需要我")) && t.length <= 64) {
            actions.add(t)
            continue
        }
        bodyLines.add(line)
    }

    return ParsedPlannerReply(
        bodyMarkdown = bodyLines.joinToString("\n").trim(),
        nextActions = actions
    )
}

@Composable
private fun StructuredPlannerReplyCard(
    rawText: String,
    isSpeaking: Boolean,
    onToggleSpeak: () -> Unit,
    onDismiss: () -> Unit,
    onRunFollowUp: (String) -> Unit
) {
    val parsed = remember(rawText) { parsePlannerReply(rawText) }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(18.dp))
            .background(VisorColors.CardBg)
            .border(0.8.dp, VisorColors.Primary.copy(alpha = 0.28f), RoundedCornerShape(18.dp))
            .padding(horizontal = 16.dp, vertical = 14.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        // Card Header
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            Box(
                modifier = Modifier
                    .size(7.dp)
                    .clip(CircleShape)
                    .background(VisorColors.Primary)
            )
            Text(
                text = "主控回复",
                fontSize = 12.5.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.Primary,
                modifier = Modifier.weight(1f)
            )
            QuietSpeakButton(
                isPlaying = isSpeaking,
                onClick = onToggleSpeak
            )
            Text(
                text = "收起",
                fontSize = 12.sp,
                color = VisorColors.TextMuted,
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .clickable(onClick = onDismiss)
                    .padding(horizontal = 8.dp, vertical = 4.dp)
            )
        }

        // Unified Markdown Reply Body
        if (parsed.bodyMarkdown.isNotBlank()) {
            VisorMarkdown(
                markdown = parsed.bodyMarkdown,
                density = MarkdownDensity.COMPACT,
                selectable = true
            )
        }

        // Actionable 1-Tap Follow-Up Suggestion Chips
        if (parsed.nextActions.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                parsed.nextActions.forEach { actionText ->
                    val plainAction = actionText.replace("**", "").replace("`", "").trim()
                    val commandToSend = plainAction
                        .removePrefix("要不要我")
                        .removePrefix("要不要")
                        .removePrefix("是否需要我")
                        .removePrefix("是否需要")
                        .removePrefix("需要我")
                        .trimEnd('？', '?', '吗')
                        .trim()
                        .ifBlank { plainAction }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(VisorColors.PrimarySoft)
                            .border(0.7.dp, VisorColors.Primary.copy(alpha = 0.35f), RoundedCornerShape(12.dp))
                            .clickable { onRunFollowUp(commandToSend) }
                            .padding(horizontal = 12.dp, vertical = 9.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Text(
                            text = "👉",
                            fontSize = 13.sp
                        )
                        VisorInlineMarkdownText(
                            text = actionText,
                            fontSize = 13.sp,
                            lineHeight = 18.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.Primary,
                            modifier = Modifier.weight(1f)
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun TargetChoice(label: String, selected: Boolean, modifier: Modifier, onClick: () -> Unit) {
    val ink = if (selected) VisorColors.Primary else VisorColors.TextSecondary
    Row(modifier.clip(RoundedCornerShape(12.dp))
        .background(if (selected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
        .clickable(onClick = onClick).padding(horizontal = 7.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
        Text(label, fontSize = 12.sp, fontWeight = FontWeight.Medium, maxLines = 1,
            overflow = TextOverflow.Ellipsis, color = ink, modifier = Modifier.weight(1f, fill = false))
        Icon(Icons.Default.KeyboardArrowDown, contentDescription = null, tint = ink, modifier = Modifier.size(14.dp))
    }
}
