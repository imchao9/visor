package com.visor.app.ui.screens

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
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
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.saveable.rememberSaveable
import com.visor.app.ui.components.forSubtask
import com.visor.app.ui.components.threadTarget
import com.visor.app.ui.components.threadFiles
import com.visor.app.ui.components.recipient
import com.visor.app.ui.components.busy
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.layout.heightIn
import com.visor.app.ui.components.progressText
import com.visor.app.ui.components.startHint
import com.visor.app.ui.components.currentRun
import com.visor.app.ui.components.executionResult
import com.visor.app.ui.components.interventionHint
import com.visor.app.ui.components.failureReason
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.AddPhotoAlternate
import androidx.compose.material.icons.filled.ArrowDownward
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import com.visor.app.ui.components.progressWarning
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import com.visor.app.data.AttachmentDto
import com.visor.app.data.AttachmentPreviewTarget
import com.visor.app.data.RunDto
import com.visor.app.data.ScreenshotPolicyConfigDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.data.ThreadMessageDto
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.components.AttachmentMessageCard
import com.visor.app.ui.components.AttachmentUiHelper
import com.visor.app.ui.components.ConversationFastScrubber
import com.visor.app.ui.components.ConversationOutlineBottomSheet
import com.visor.app.ui.components.ConversationOutlineItem
import com.visor.app.ui.components.TriageQueueBar
import com.visor.app.ui.components.buildAttentionTriageItems
import com.visor.app.ui.components.isManualStopReason
import com.visor.app.ui.components.ImageAttachmentHelper
import com.visor.app.ui.components.ImageAttachmentTray
import com.visor.app.ui.components.MAX_IMAGE_ATTACHMENTS
import com.visor.app.ui.components.PendingImageAttachment
import com.visor.app.ui.components.RejectFeedbackBottomSheet
import com.visor.app.ui.components.RunScreenshotsAdaptiveSection
import com.visor.app.ui.components.ScreenshotPolicyUiHelper
import com.visor.app.ui.components.SessionJumpPill
import com.visor.app.ui.components.SubTaskAttachmentsStrip
import com.visor.app.ui.components.TaskConversationResolver
import com.visor.app.ui.components.AntigravityLiveDetailPanel
import com.visor.app.ui.components.AntigravityLivePreviewCard
import com.visor.app.ui.components.VisorMarkdown
import com.visor.app.ui.components.MarkdownDensity
import com.visor.app.ui.components.rememberDismissKeyboardOnScroll
import com.visor.app.ui.theme.VisorColors
import com.visor.app.ui.theme.VisorTheme
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

@OptIn(ExperimentalLayoutApi::class)
@Composable
fun ThreadScreen(
    state: VisorUiState,
    resolveArtifactUrl: (String) -> String,
    onBack: () -> Unit,
    onUploadAttachment: (bytes: ByteArray, fileName: String, mimeType: String, onSuccess: (AttachmentDto) -> Unit, onError: (String) -> Unit) -> Unit = { _, _, _, _, _ -> },
    onDraftChange: (String) -> Unit = {},
    onOpenRemote: (com.visor.app.data.NodeDto) -> Unit,
    onSwitch: (com.visor.app.ui.ThreadTarget) -> Unit,
    onCancelQueue: (String) -> Unit,
    onSendMessage: (content: String, attachmentIds: List<String>) -> Unit,
    onRetrySend: () -> Unit = {},
    onClearSendError: () -> Unit = {},
    onReviewSubTask: (subTaskId: String, approve: Boolean, comment: String) -> Unit,
    onRetrySubTask: (String) -> Unit,
    onDecideApproval: (approvalId: String, approve: Boolean) -> Unit = { _, _ -> },
    onStepTriage: (Int) -> Unit = {},
    onExitTriage: () -> Unit = {},
    onJumpToTaskConversation: (TaskDto, SubTaskDto?) -> Unit = { _, _ -> },
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit = {},
    onOpenWorkspaceFile: (path: String, taskId: String, subTaskId: String, nodeId: String) -> Unit = { _, _, _, _ -> }
) {
    val target = state.activeThread ?: return
    val scopeKey = target.scopeKey
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var activeTab by rememberSaveable(scopeKey) { mutableIntStateOf(0) } // 0 = 独立沟通线程, 1 = 执行记录 & 实时日志
    val inputText = state.threadDrafts[scopeKey].orEmpty()
    val queued = scopeKey in state.queuedFollowUps
    val sending = state.sendingThreadKeys.contains(scopeKey) || queued
    androidx.activity.compose.BackHandler { onBack() }
    val sendError = state.threadSendErrors[scopeKey]
    var showRejectSheet by remember(scopeKey) { mutableStateOf(false) }
    val pendingImages = remember(scopeKey) { mutableStateListOf<PendingImageAttachment>() }
    var attachError by remember(scopeKey) { mutableStateOf("") }
    val listState = rememberLazyListState()
    val focusManager = LocalFocusManager.current
    val imeVisible = WindowInsets.isImeVisible

    val parentTask = remember(state.tasks, target.taskId, target.subTaskId) {
        state.tasks.firstOrNull { t ->
            (target.taskId.isNotBlank() && t.id == target.taskId) ||
                (target.subTaskId.isNotBlank() && t.subtasks.any { it.id == target.subTaskId })
        }
    }
    val subTask = remember(state.tasks, target.subTaskId) {
        if (target.subTaskId.isBlank()) null
        else state.tasks.flatMap { it.subtasks }.firstOrNull { it.id == target.subTaskId }
    }
    val resolvedSession = remember(parentTask, subTask, state.nodes, state.convProbeCache) {
        if (parentTask != null && subTask != null) {
            TaskConversationResolver.resolve(parentTask, subTask, state.nodes, state.convProbeCache)
        } else null
    }
    val activeRun = subTask?.currentRun(state.activeSubTaskRuns)
    val showLiveInline = subTask?.status == "running"
    val startHint = subTask?.takeIf { it.status == "dispatched" }?.startHint().orEmpty()
    val progress = subTask?.progressText(state.liveLogBuffer, activeRun).orEmpty()
    val updatedAt = maxOf(subTask?.liveUpdatedAt ?: 0L, state.liveLogTimes[target.subTaskId] ?: 0L)
    val hint = subTask?.interventionHint().orEmpty().ifBlank { startHint }
    val result = if (hint.isBlank()) subTask?.executionResult(activeRun).orEmpty()
        else subTask?.failureReason(activeRun).orEmpty()

    val startUploadImage: (PendingImageAttachment) -> Unit = { item ->
        onUploadAttachment(
            item.bytes,
            item.name,
            item.mimeType,
            { uploaded ->
                val idx = pendingImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    pendingImages[idx] = pendingImages[idx].copy(status = "ready", attachmentId = uploaded.id, error = "")
                }
            },
            { err ->
                val idx = pendingImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    pendingImages[idx] = pendingImages[idx].copy(status = "error", error = err)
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

    var didInitialScroll by rememberSaveable(scopeKey) { mutableStateOf(false) }
    var unreadBelow by remember(scopeKey) { mutableStateOf(false) }
    var searchOpen by remember(scopeKey) { mutableStateOf(false) }
    var searchQuery by remember(scopeKey) { mutableStateOf("") }
    var searchCursor by remember(scopeKey) { mutableIntStateOf(0) }
    var outlineOpen by remember(scopeKey) { mutableStateOf(false) }

    val displayMessages = remember(state.threadMessages) {
        normalizeThreadMessagesForDisplay(state.threadMessages)
    }
    val files = remember(target, subTask, displayMessages, state.activeSubTaskRuns) {
        threadFiles(target, subTask, displayMessages, state.activeSubTaskRuns)
    }
    val msgIndexOffset = if (subTask != null && subTask.attachments.isNotEmpty()) 1 else 0
    val showResult = hint.isNotBlank() || (result.isNotBlank() && displayMessages.lastOrNull()?.content?.trim() != result)
    val totalChatItems = displayMessages.size + msgIndexOffset + (if (showLiveInline || showResult) 1 else 0)
    val searchMatches = remember(displayMessages, searchQuery) {
        val q = searchQuery.trim().lowercase()
        if (q.isEmpty()) emptyList()
        else displayMessages.indices.filter { idx -> displayMessages[idx].content.lowercase().contains(q) }
    }
    val outlineItems = remember(displayMessages, msgIndexOffset) {
        var promptNum = 0
        displayMessages.mapIndexedNotNull { idx, msg ->
            if (msg.sender == "controller") {
                promptNum++
                ConversationOutlineItem(
                    listIndex = idx + msgIndexOffset,
                    badge = "指令 #$promptNum",
                    preview = msg.content.replace('\n', ' ').trim().ifBlank { "（附件消息）" },
                    timeLabel = formatTimeHHmm(msg.createdAt)
                )
            } else null
        }
    }
    val boundProjectName = remember(parentTask, subTask) {
        subTask?.projectName?.ifBlank { parentTask?.projectName.orEmpty() }
            ?: parentTask?.projectName.orEmpty()
    }
    val boundWorkingDir = remember(parentTask, subTask) {
        subTask?.workingDir?.ifBlank { subTask.projectPath }?.ifBlank { parentTask?.projectPath.orEmpty() }
            ?: parentTask?.projectPath.orEmpty()
    }
    val boundSessionLabel = remember(subTask) {
        subTask?.sessionReuse?.label.orEmpty().ifBlank {
            when {
                subTask?.sessionReuse?.reused == true -> "复用会话"
                subTask?.sessionReuse?.forcedNew == true -> "新建会话"
                else -> ""
            }
        }
    }
    val boundToolLabel = remember(parentTask, subTask) {
        val raw = subTask?.agentTool.orEmpty().ifBlank { parentTask?.agentTool.orEmpty() }
        when (raw.lowercase()) {
            "antigravity" -> "Antigravity"
            "codex" -> "Codex"
            "gemini_codex" -> "Gemini→Codex"
            "claude" -> "Claude"
            "omp" -> "OMP"
            "muse" -> "Muse"
            "shell" -> "终端"
            else -> raw
        }
    }
    val isNearBottom by remember(totalChatItems) {
        derivedStateOf {
            if (totalChatItems <= 1) true
            else {
                val lastVisible = listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0
                lastVisible >= (totalChatItems - 2).coerceAtLeast(0)
            }
        }
    }

    LaunchedEffect(isNearBottom) {
        if (isNearBottom) unreadBelow = false
    }

    var keyboardWasVisible by remember(scopeKey) { mutableStateOf(false) }
    LaunchedEffect(totalChatItems, state.liveLogBuffer.length, imeVisible, activeTab) {
        val keyboardOpened = imeVisible && !keyboardWasVisible
        keyboardWasVisible = imeVisible
        if (activeTab == 0 && totalChatItems > 0) {
            val lastIdx = (totalChatItems - 1).coerceAtLeast(0)
            if (!didInitialScroll) {
                didInitialScroll = true
                listState.scrollToItem(lastIdx)
            } else if (keyboardOpened || isNearBottom) {
                listState.animateScrollToItem(lastIdx)
                unreadBelow = false
            } else {
                unreadBelow = true
            }
        }
    }

    val submitMsg = {
        val txt = inputText.trim()
        val hasImgs = pendingImages.isNotEmpty()
        when {
            sending -> Unit
            !hasImgs && txt.isBlank() -> Unit
            pendingImages.any { it.status == "uploading" } -> attachError = "图片正在上传中，请稍候…"
            pendingImages.any { it.status == "error" } -> attachError = "有图片上传失败，请重试或移除"
            else -> {
                val attIds = pendingImages.mapNotNull { it.attachmentId.takeIf(String::isNotBlank) }
                onSendMessage(txt, attIds)
                pendingImages.clear()
                attachError = ""
            }
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        // Apple Minimal Header
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .background(VisorColors.NavBg)
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 8.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                IconButton(onClick = onBack, modifier = Modifier.size(38.dp)) {
                    Icon(
                        Icons.AutoMirrored.Filled.ArrowBack,
                        contentDescription = "返回",
                        tint = VisorColors.TextPrimary,
                        modifier = Modifier.size(20.dp)
                    )
                }
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = parentTask?.cleanTitle?.ifBlank { parentTask.title }?.takeIf { it.isNotBlank() } ?: target.nodeName,
                        fontSize = 16.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.TextPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                    if (target.roleTag.isNotBlank()) {
                        Text(
                            text = subTask?.recipient ?: target.roleTag,
                            fontSize = 11.5.sp,
                            color = VisorColors.TextSecondary,
                            maxLines = 1
                        )
                    }
                }
                if (resolvedSession != null && resolvedSession.available && parentTask != null) {
                    SessionJumpPill(
                        resolved = resolvedSession,
                        onClick = { onJumpToTaskConversation(parentTask, subTask) },
                        compact = true
                    )
                    Spacer(Modifier.width(6.dp))
                }
                state.nodes.find { it.id == target.nodeId && it.status != "offline" }?.let { node ->
                    ThreadQuickNavChip("远控", accent = true) {
                        if (pendingImages.isEmpty()) onOpenRemote(node) else attachError = "请先发送或移除图片"
                    }
                    Spacer(Modifier.width(6.dp))
                }
                if (subTask != null) {
                    StatusPill(subTask.status)
                    Spacer(Modifier.width(8.dp))
                }
            }

            if (parentTask != null && parentTask.subtasks.size > 1 && subTask != null && !imeVisible) {
                Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState())
                    .padding(start = 12.dp, end = 12.dp, bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    parentTask.subtasks.forEachIndexed { index, sibling ->
                        ThreadQuickNavChip("${index + 1} · ${sibling.recipient}", sibling.id == subTask.id) {
                            if (pendingImages.isNotEmpty()) attachError = "请先发送或移除图片"
                            else if (sibling.id != subTask.id) onSwitch(sibling.threadTarget(parentTask.id))
                        }
                    }
                }
            } else if (!imeVisible && (boundProjectName.isNotBlank() || boundWorkingDir.isNotBlank() || boundToolLabel.isNotBlank() || boundSessionLabel.isNotBlank())) {
                val compactDir = remember(boundWorkingDir) {
                    val trimmed = boundWorkingDir.trimEnd('/', '\\')
                    if (trimmed.isBlank()) "" else {
                        val parts = trimmed.split('/').filter { it.isNotBlank() }
                        if (parts.size >= 2) "…/${parts.takeLast(2).joinToString("/")}" else trimmed
                    }
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState())
                        .padding(start = 16.dp, end = 16.dp, bottom = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    if (boundProjectName.isNotBlank() || compactDir.isNotBlank()) {
                        Row(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.PrimarySoft)
                                .padding(horizontal = 9.dp, vertical = 3.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp)
                        ) {
                            Icon(
                                imageVector = Icons.Default.Folder,
                                contentDescription = null,
                                tint = VisorColors.Primary,
                                modifier = Modifier.size(12.dp)
                            )
                            Text(
                                text = listOf(boundProjectName, compactDir.takeIf { it != boundProjectName && !it.endsWith("/$boundProjectName") })
                                    .filterNotNull()
                                    .filter { it.isNotBlank() }
                                    .joinToString(" · "),
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.Primary,
                                maxLines = 1
                            )
                        }
                    }
                    if (boundToolLabel.isNotBlank() && boundToolLabel != "auto") {
                        Text(
                            text = boundToolLabel,
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.TextSecondary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.SurfaceMuted)
                                .padding(horizontal = 8.dp, vertical = 3.dp)
                        )
                    }
                    if (boundSessionLabel.isNotBlank()) {
                        Text(
                            text = boundSessionLabel,
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.Emerald,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.EmeraldSoft)
                                .padding(horizontal = 8.dp, vertical = 3.dp)
                        )
                    }
                }
            }

            if (target.subTaskId.isNotBlank()) {
                AppleSegmentedControl(
                    options = listOf(
                        AppleSegmentOption("chat", "对话", badgeCount = state.threadMessages.size),
                        AppleSegmentOption("files", "文件", badgeCount = files.size),
                        AppleSegmentOption("runs", "执行", badgeCount = state.activeSubTaskRuns.size)
                    ),
                    selectedKey = listOf("chat", "runs", "files")[activeTab],
                    onSelect = { activeTab = when (it) { "chat" -> 0; "files" -> 2; else -> 1 } },
                    modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 10.dp)
                )
            }
            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp)
        }

        // Linear-inspired Triage Queue Progress Bar when reviewing attention items sequentially
        if (state.triageQueue.active) {
            val liveTriage = remember(state.blockers, state.pendingApprovals, state.tasks, state.nodes) {
                buildAttentionTriageItems(state.blockers, state.pendingApprovals, state.tasks, state.nodes)
            }
            TriageQueueBar(
                queue = state.triageQueue,
                liveItems = liveTriage,
                onStep = onStepTriage,
                onExit = onExitTriage
            )
        }

        // Pending approval action bar when waiting_approval
        val matchingApproval = parentTask?.let { state.pendingApprovals.forSubtask(it, subTask) }
        if (matchingApproval != null) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.CoralSoft)
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text(
                    text = matchingApproval.description.ifBlank { "等待高危操作授权审批" },
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.Coral,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                Button(
                    onClick = { onDecideApproval(matchingApproval.id, true) },
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                    modifier = Modifier.height(32.dp),
                    shape = RoundedCornerShape(999.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                ) {
                    Text("允许", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                }
                OutlinedButton(
                    onClick = { onDecideApproval(matchingApproval.id, false) },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                    modifier = Modifier.height(32.dp),
                    shape = RoundedCornerShape(999.dp)
                ) {
                    Text("拒绝", fontSize = 12.sp, color = VisorColors.Coral)
                }
            }
        }

        // Review bar when pending_review (distinguishes normal completion vs manual emergency stop)
        if (subTask != null && subTask.status == "pending_review") {
            val manualStop = isManualStopReason(subTask.summary)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(if (manualStop) VisorColors.AmberSoft else VisorColors.SurfaceMuted)
                    .padding(horizontal = 16.dp, vertical = 10.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text(
                    text = if (manualStop) "已自动急停并交还控制权" else "执行已完成，请确认产出结果",
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                    color = if (manualStop) VisorColors.Amber else VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                Button(
                    enabled = subTask.id !in state.reviewingIds,
                    onClick = { onReviewSubTask(subTask.id, true, "") },
                    contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                    modifier = Modifier.height(32.dp),
                    shape = RoundedCornerShape(999.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                ) {
                    Text(if (manualStop) "✓ 知道了" else "✓ 确认通过", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                }
                OutlinedButton(
                    enabled = subTask.id !in state.reviewingIds,
                    onClick = { showRejectSheet = true },
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                    modifier = Modifier.height(32.dp),
                    shape = RoundedCornerShape(999.dp)
                ) {
                    Text(if (manualStop) "重跑" else "重做", fontSize = 12.sp, color = VisorColors.TextSecondary)
                }
            }
        }

        if (activeTab == 0) {
            if (displayMessages.size >= 4 && (!imeVisible || searchOpen)) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(VisorColors.CanvasBg)
                        .padding(horizontal = 14.dp, vertical = 6.dp),
                    verticalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        if (outlineItems.isNotEmpty()) {
                            ThreadQuickNavChip("目录(${outlineItems.size})", accent = true) {
                                outlineOpen = true
                            }
                        }
                        ThreadQuickNavChip("最早") {
                            scope.launch { listState.animateScrollToItem(0) }
                        }
                        ThreadQuickNavChip("上条指令") {
                            scope.launch {
                                val cur = (listState.firstVisibleItemIndex - msgIndexOffset).coerceIn(0, displayMessages.lastIndex.coerceAtLeast(0))
                                val targetIdx = (cur - 1 downTo 0).firstOrNull { displayMessages[it].sender == "controller" }
                                    ?: displayMessages.indices.lastOrNull { displayMessages[it].sender == "controller" }
                                if (targetIdx != null) listState.animateScrollToItem(targetIdx + msgIndexOffset)
                            }
                        }
                        ThreadQuickNavChip("下条指令") {
                            scope.launch {
                                val cur = (listState.firstVisibleItemIndex - msgIndexOffset).coerceIn(0, displayMessages.lastIndex.coerceAtLeast(0))
                                val targetIdx = ((cur + 1)..displayMessages.lastIndex).firstOrNull { displayMessages[it].sender == "controller" }
                                    ?: displayMessages.indices.firstOrNull { displayMessages[it].sender == "controller" }
                                if (targetIdx != null) listState.animateScrollToItem(targetIdx + msgIndexOffset)
                            }
                        }
                        ThreadQuickNavChip("最新") {
                            scope.launch {
                                listState.animateScrollToItem((totalChatItems - 1).coerceAtLeast(0))
                                unreadBelow = false
                            }
                        }
                        ThreadQuickNavChip(if (searchOpen) "收起搜索" else "搜索") {
                            searchOpen = !searchOpen
                            if (!searchOpen) searchQuery = ""
                        }
                    }
                    if (searchOpen) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(VisorColors.SurfaceMuted)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            BasicTextField(
                                value = searchQuery,
                                onValueChange = {
                                    searchQuery = it
                                    searchCursor = 0
                                },
                                singleLine = true,
                                textStyle = TextStyle(fontSize = 12.5.sp, color = VisorColors.TextPrimary),
                                modifier = Modifier.weight(1f),
                                decorationBox = { inner ->
                                    if (searchQuery.isEmpty()) {
                                        Text("输入关键词快速定位对话…", fontSize = 12.sp, color = VisorColors.TextMuted)
                                    }
                                    inner()
                                }
                            )
                            if (searchQuery.isNotBlank()) {
                                Text(
                                    text = if (searchMatches.isEmpty()) "0/0" else "${searchCursor.coerceIn(0, searchMatches.lastIndex) + 1}/${searchMatches.size}",
                                    fontSize = 11.sp,
                                    color = VisorColors.TextMuted
                                )
                                ThreadQuickNavChip("↑") {
                                    if (searchMatches.isNotEmpty()) {
                                        searchCursor = (searchCursor - 1 + searchMatches.size) % searchMatches.size
                                        scope.launch { listState.animateScrollToItem(searchMatches[searchCursor] + msgIndexOffset) }
                                    }
                                }
                                ThreadQuickNavChip("↓") {
                                    if (searchMatches.isNotEmpty()) {
                                        searchCursor = (searchCursor + 1) % searchMatches.size
                                        scope.launch { listState.animateScrollToItem(searchMatches[searchCursor] + msgIndexOffset) }
                                    }
                                }
                            }
                        }
                    }
                }
            }
            val dismissKeyboardOnScroll = rememberDismissKeyboardOnScroll(focusManager)
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
            ) {
                LazyColumn(
                    state = listState,
                    modifier = Modifier
                        .fillMaxSize()
                        .nestedScroll(dismissKeyboardOnScroll),
                    contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 12.dp, bottom = 16.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    if (subTask != null && subTask.attachments.isNotEmpty()) {
                        item(key = "subtask_attachments_strip") {
                            SubTaskAttachmentsStrip(
                                attachments = subTask.attachments,
                                taskId = target.taskId,
                                subTaskId = subTask.id,
                                nodeId = target.nodeId,
                                resolveArtifactUrl = resolveArtifactUrl,
                                onOpenAttachment = onOpenAttachment
                            )
                        }
                    }
                    items(displayMessages, key = { it.id }) { msg ->
                        MessageBubble(
                            msg = msg,
                            resolveArtifactUrl = resolveArtifactUrl,
                            onOpenAttachment = onOpenAttachment,
                            onOpenFileLink = { filePath ->
                                onOpenWorkspaceFile(filePath, target.taskId, target.subTaskId, target.nodeId)
                            },
                            onQuote = { text ->
                                val quote = text.trim().take(600).prependIndent("> ")
                                onDraftChange(inputText + (if (inputText.isBlank()) "" else "\n") + quote + "\n")
                            },
                            onJumpConversation = if (parentTask != null && resolvedSession?.available == true) {
                                { onJumpToTaskConversation(parentTask, subTask) }
                            } else null
                        )
                    }
                    if (showLiveInline && subTask != null) {
                        item(key = "live_stream_inline_${subTask.latestRunId}") {
                            AntigravityLivePreviewCard(
                                liveLog = progress,
                                updatedAt = updatedAt,
                                warning = subTask.progressWarning(),
                                modifier = Modifier.clickable { activeTab = 1 },
                                agentTool = subTask.agentTool,
                                executorType = subTask.executorType
                            )
                        }
                    } else if (showResult) {
                        item(key = "execution_result") {
                            VisorCard(modifier = Modifier.fillMaxWidth()) {
                                Column(Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Text(hint.ifBlank { "执行结果" }, fontWeight = FontWeight.SemiBold,
                                        color = if (hint.isBlank() || startHint.isNotBlank()) VisorColors.TextPrimary else VisorColors.Coral)
                                    if (result.isNotBlank()) {
                                        VisorMarkdown(
                                            markdown = result,
                                            density = MarkdownDensity.COMPACT,
                                            selectable = true,
                                            onFileLinkClick = { onOpenWorkspaceFile(it, target.taskId, target.subTaskId, target.nodeId) }
                                        )
                                    }
                                    if (subTask != null && subTask.status in setOf("failed", "blocked")) {
                                        state.taskActionErrors[subTask.id]?.let {
                                            Text(it, fontSize = 13.sp, color = VisorColors.Coral)
                                        }
                                        Button(
                                            enabled = subTask.id !in state.retryingIds,
                                            onClick = { onRetrySubTask(subTask.id) }
                                        ) {
                                            Text(if (subTask.id in state.retryingIds) "正在重试…" else "重试")
                                        }
                                    }
                                    Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                                        Text("查看执行记录 ›", color = VisorColors.Primary, fontSize = 13.sp,
                                            modifier = Modifier.clickable { activeTab = 1 }.padding(vertical = 8.dp))
                                        if (files.isNotEmpty()) {
                                            Text("全部文件 ${files.size} ›", color = VisorColors.Primary, fontSize = 13.sp,
                                                modifier = Modifier.clickable { activeTab = 2 }.padding(vertical = 8.dp))
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                if (!isNearBottom && totalChatItems > 0) {
                    Row(
                        modifier = Modifier
                            .align(Alignment.BottomCenter)
                            .padding(bottom = 10.dp)
                            .clip(RoundedCornerShape(999.dp))
                            .background(VisorColors.CardBg)
                            .border(0.8.dp, VisorColors.Primary.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                            .clickable {
                                scope.launch {
                                    listState.animateScrollToItem((totalChatItems - 1).coerceAtLeast(0))
                                    unreadBelow = false
                                }
                            }
                            .padding(horizontal = 12.dp, vertical = 5.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp)
                    ) {
                        Icon(
                            imageVector = Icons.Default.ArrowDownward,
                            contentDescription = "回到最新消息",
                            tint = VisorColors.Primary,
                            modifier = Modifier.size(13.dp)
                        )
                        Text(
                            text = if (unreadBelow) "有新消息 · 回到最新" else "回到最新消息",
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.Primary
                        )
                    }
                }
                ConversationFastScrubber(
                    listState = listState,
                    totalItems = displayMessages.size,
                    itemIndexOffset = msgIndexOffset,
                    minItemsToShow = 6,
                    labelForIndex = { idx ->
                        val msg = displayMessages.getOrNull(idx)
                        val who = when (msg?.sender) {
                            "controller" -> "我"
                            "system" -> "系统"
                            else -> target.nodeName.ifBlank { "AI" }
                        }
                        val header = "第 ${idx + 1}/${displayMessages.size} 条 · $who"
                        val snippet = msg?.content.orEmpty().replace('\n', ' ').trim().take(48)
                        header to snippet
                    }
                )
            }

            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.7.dp)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.NavBg)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                if (subTask != null) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text(when {
                            queued -> "本机排队中 · 保持应用运行，最多 30 分钟"
                            subTask.busy -> "本轮完成后发送给 ${subTask.recipient}"
                            else -> "回复 ${subTask.recipient}"
                        }, fontSize = 12.sp, color = VisorColors.TextSecondary,
                            modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        if (queued) ThreadQuickNavChip("取消排队", true) { onCancelQueue(scopeKey) }
                    }
                }
                if (sendError != null) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(10.dp))
                            .background(VisorColors.CoralSoft)
                            .padding(horizontal = 10.dp, vertical = 7.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Text(
                            text = "发送失败：${sendError.message}",
                            fontSize = 12.sp,
                            color = VisorColors.Coral,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f)
                        )
                        Text(
                            text = "重试",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.Primary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.CardBg)
                                .clickable(enabled = !sending) { onRetrySend() }
                                .padding(horizontal = 9.dp, vertical = 3.dp)
                        )
                        Icon(
                            imageVector = Icons.Default.Close,
                            contentDescription = "关闭错误提示",
                            tint = VisorColors.Coral,
                            modifier = Modifier
                                .size(16.dp)
                                .clickable { onClearSendError() }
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
                    onDismissError = { attachError = "" }
                )
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Bottom,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(if (pendingImages.isNotEmpty()) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .clickable {
                                photoPickerLauncher.launch(
                                    PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)
                                )
                            },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            Icons.Default.AddPhotoAlternate,
                            contentDescription = "附加截图",
                            tint = if (pendingImages.isNotEmpty()) VisorColors.Primary else VisorColors.TextSecondary,
                            modifier = Modifier.size(19.dp)
                        )
                    }
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(22.dp))
                            .background(VisorColors.SurfaceMuted)
                            .padding(horizontal = 15.dp, vertical = 9.dp),
                        contentAlignment = Alignment.CenterStart
                    ) {
                        if (inputText.isEmpty()) {
                            Text(
                                text = if (pendingImages.isNotEmpty()) "补充说明（可选），随图发送…"
                                else if (target.subTaskId.isNotBlank()) "继续追问或补充要求…"
                                else "给 ${target.nodeName} 发送消息…",
                                fontSize = 14.5.sp,
                                color = VisorColors.TextMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                        BasicTextField(
                            value = inputText,
                            readOnly = queued,
                            onValueChange = onDraftChange,
                            modifier = Modifier.fillMaxWidth(),
                            textStyle = TextStyle(
                                fontSize = 14.5.sp,
                                lineHeight = 20.sp,
                                color = VisorColors.TextPrimary
                            ),
                            minLines = 1,
                            maxLines = 4,
                            cursorBrush = SolidColor(VisorColors.Primary),
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = { submitMsg() })
                        )
                    }
                    val canSendMsg = (inputText.isNotBlank() || pendingImages.isNotEmpty()) && !sending
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(if (canSendMsg) VisorColors.Primary else VisorColors.SurfaceMuted)
                            .clickable(enabled = canSendMsg) { submitMsg() },
                        contentAlignment = Alignment.Center
                    ) {
                        if (sending) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(16.dp),
                                strokeWidth = 2.dp,
                                color = VisorColors.Primary
                            )
                        } else {
                            Icon(
                                Icons.Default.ArrowUpward,
                                contentDescription = "发送",
                                tint = if (canSendMsg) Color.White else VisorColors.TextMuted,
                                modifier = Modifier.size(19.dp)
                            )
                        }
                    }
                }
            }
        } else if (activeTab == 2) {
            LazyColumn(Modifier.weight(1f).fillMaxWidth(), contentPadding = PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (files.isEmpty()) item {
                    Text("暂无文件。这里会汇总任务附件、对话文件和执行产物。", color = VisorColors.TextSecondary)
                }
                items(files) { file ->
                    AttachmentMessageCard(target = file, isControllerBubble = false,
                        resolveArtifactUrl = resolveArtifactUrl, compact = false, onClick = { onOpenAttachment(file) })
                    Text("引用到对话", color = VisorColors.Primary, fontSize = 13.sp,
                        modifier = Modifier.clickable {
                            onDraftChange(inputText + (if (inputText.isBlank()) "" else "\n") + "请查看本任务中的《${file.name}》，")
                            activeTab = 0
                        }.padding(8.dp))
                }
            }
        } else {
            LazyColumn(
                modifier = Modifier.weight(1f).fillMaxWidth(),
                contentPadding = PaddingValues(16.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                if (startHint.isNotBlank()) {
                    item { Text(startHint, color = VisorColors.TextSecondary, fontSize = 14.sp) }
                }
                if (showLiveInline) {
                    item(key = "progress_${subTask?.latestRunId}") {
                        AntigravityLiveDetailPanel(
                            liveLog = progress,
                            warning = subTask?.progressWarning().orEmpty(),
                            warningReason = subTask?.blockedReason.orEmpty(),
                            rawLog = state.liveLogBuffer.ifBlank { activeRun?.logText.orEmpty() },
                            updatedAt = updatedAt,
                            isRunning = true,
                            agentTool = subTask?.agentTool.orEmpty(),
                            executorType = subTask?.executorType.orEmpty(),
                            maxContentHeightDp = 320
                        )
                    }
                }

                items(state.activeSubTaskRuns, key = { it.id }) { run ->
                    RunHistoryCard(
                        run = run,
                        showLog = !showLiveInline || activeRun?.id != run.id,
                        taskId = target.taskId,
                        fallbackPolicy = state.screenshotPolicy,
                        resolveArtifactUrl = resolveArtifactUrl,
                        onOpenAttachment = onOpenAttachment,
                        onOpenFileLink = { filePath ->
                            onOpenWorkspaceFile(filePath, target.taskId, target.subTaskId, target.nodeId)
                        }
                    )
                }

                if (subTask != null && subTask.status in setOf("failed", "blocked", "done")) {
                    item {
                        Button(
                            enabled = subTask.id !in state.retryingIds,
                            onClick = { onRetrySubTask(subTask.id) },
                            modifier = Modifier.fillMaxWidth(),
                            shape = RoundedCornerShape(14.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) {
                            Text("重新派发并保留执行记录")
                        }
                    }
                }
            }
        }
    }

    if (showRejectSheet && subTask != null) {
        RejectFeedbackBottomSheet(
            title = subTask.title,
            onDismiss = { showRejectSheet = false },
            onConfirmReject = { comment -> onReviewSubTask(subTask.id, false, comment) }
        )
    }

    if (outlineOpen) {
        ConversationOutlineBottomSheet(
            title = "任务提问目录",
            items = outlineItems,
            currentListIndex = listState.firstVisibleItemIndex,
            onSelect = { targetIndex ->
                scope.launch { listState.animateScrollToItem(targetIndex) }
            },
            onDismiss = { outlineOpen = false }
        )
    }
}

@Composable
private fun ThreadQuickNavChip(
    label: String,
    accent: Boolean = false,
    onClick: () -> Unit
) {
    Text(
        text = label,
        fontSize = 11.sp,
        fontWeight = FontWeight.Medium,
        color = if (accent) VisorColors.Primary else VisorColors.TextSecondary,
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(if (accent) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 4.dp)
    )
}

internal fun isDesktopHandoffPlaceholder(text: String): Boolean {
    val s = text.trim()
    if (s.isEmpty()) return false
    return (s.startsWith("已在 Antigravity 桌面端") ||
        s.startsWith("已通过桌面端 Antigravity") ||
        s.startsWith("已将指令转交 Antigravity 桌面端")) &&
        (s.contains("执行完成") || s.contains("提交指令") || s.contains("完成本轮执行") ||
            s.contains("暂未捕获到新回复") || s.contains("请点击跳到对应对话"))
}

internal fun isTransientFollowupAck(msg: ThreadMessageDto): Boolean {
    if (msg.sender != "system") return false
    val s = msg.content.trim()
    return s.startsWith("已收到追问，正在基于上下文继续执行")
}

internal fun formatDesktopHandoffLabel(text: String): String {
    val s = text.trim()
    val projMatch = Regex("（项目：([^）]+)）").find(s)
    val projSuffix = projMatch?.groupValues?.getOrNull(1)?.takeIf { it.isNotBlank() }?.let { " · $it" }.orEmpty()
    if (s.contains("暂未捕获到新回复")) {
        return "已转交 Antigravity 桌面端$projSuffix，暂未捕获到新回复"
    }
    val detailMatch = Regex("完成本轮执行[：:]\\s*(.+)$").find(s)
    val detail = detailMatch?.groupValues?.getOrNull(1)?.trim().orEmpty()
    if (detail.isNotEmpty()) {
        return "Antigravity 桌面端$projSuffix：$detail"
    }
    if (s.contains("提交指令")) {
        return "已提交至 Antigravity 桌面端$projSuffix"
    }
    return "已在 Antigravity 桌面端${projSuffix}执行完成"
}

internal fun normalizeThreadMessagesForDisplay(raw: List<ThreadMessageDto>): List<ThreadMessageDto> {
    if (raw.isEmpty()) return emptyList()
    val out = mutableListOf<ThreadMessageDto>()
    for (i in raw.indices) {
        val m = raw[i]
        if (isTransientFollowupAck(m) && i < raw.lastIndex) {
            continue
        }
        val isHandoff = m.sender != "controller" && m.sender != "system" && m.msgType != "artifact" &&
            isDesktopHandoffPlaceholder(m.content)
        if (isHandoff) {
            val prev = out.lastOrNull()
            if (prev != null &&
                prev.sender != "controller" &&
                prev.sender != "system" &&
                isDesktopHandoffPlaceholder(prev.content) &&
                prev.content.trim() == m.content.trim()
            ) {
                out[out.lastIndex] = m
                continue
            }
        }
        out.add(m)
    }
    return out
}

@Composable
private fun MessageBubble(
    msg: ThreadMessageDto,
    resolveArtifactUrl: (String) -> String,
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit,
    onOpenFileLink: (String) -> Unit,
    onQuote: (String) -> Unit,
    onJumpConversation: (() -> Unit)? = null
) {
    val isSystem = msg.sender == "system"
    val isController = msg.sender == "controller"
    if (isSystem) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp),
            horizontalArrangement = Arrangement.Center
        ) {
            Text(
                text = msg.content,
                fontSize = 11.5.sp,
                color = VisorColors.TextMuted,
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(VisorColors.SurfaceMuted)
                    .padding(horizontal = 12.dp, vertical = 5.dp)
            )
        }
        return
    }
    if (!isController && msg.msgType != "artifact" && isDesktopHandoffPlaceholder(msg.content)) {
        Row(
            modifier = Modifier.fillMaxWidth().padding(vertical = 2.dp),
            horizontalArrangement = Arrangement.Center
        ) {
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(VisorColors.SurfaceMuted)
                    .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(999.dp))
                    .padding(horizontal = 12.dp, vertical = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text(
                    text = formatDesktopHandoffLabel(msg.content),
                    fontSize = 11.5.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false)
                )
                if (onJumpConversation != null) {
                    Text(
                        text = "查看原对话 ›",
                        fontSize = 11.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.Primary,
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(VisorColors.PrimarySoft)
                            .clickable { onJumpConversation() }
                            .padding(horizontal = 8.dp, vertical = 2.dp)
                    )
                }
            }
        }
        return
    }
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = if (isController) Arrangement.End else Arrangement.Start
    ) {
        Column(
            modifier = Modifier
                .clip(RoundedCornerShape(18.dp))
                .background(if (isController) VisorColors.InkButtonBg else VisorColors.CardBg)
                .then(
                    if (!isController) Modifier.border(0.55.dp, VisorColors.CardBorder, RoundedCornerShape(18.dp))
                    else Modifier
                )
                .padding(horizontal = 14.dp, vertical = 10.dp)
        ) {
            val attachments = if (msg.attachments.isEmpty()) listOfNotNull(AttachmentUiHelper.fromThreadMessage(msg))
                else msg.attachments.map { AttachmentUiHelper.fromAttachment(it, msg.taskId, msg.subTaskId, msg.nodeId) }
            attachments.forEach { attachmentTarget ->
                AttachmentMessageCard(
                    target = attachmentTarget,
                    isControllerBubble = isController,
                    resolveArtifactUrl = resolveArtifactUrl,
                    compact = false,
                    onClick = { onOpenAttachment(attachmentTarget) }
                )
            }
            if (msg.msgType != "artifact" || attachments.isEmpty()) {
                VisorMarkdown(
                    markdown = msg.content,
                    density = MarkdownDensity.DEFAULT,
                    onDarkSurface = if (isController) !VisorTheme.colors.isDark else null,
                    textColorOverride = if (isController) VisorColors.InkButtonFg else null,
                    selectable = true,
                    onFileLinkClick = onOpenFileLink
                )
            }
            if (!isController && msg.msgType != "artifact" && msg.content.isNotBlank()) {
                Text("引用回复", fontSize = 12.sp, color = VisorColors.Primary,
                    modifier = Modifier.clickable { onQuote(msg.content) }.padding(vertical = 5.dp))
            }
            Spacer(Modifier.height(4.dp))
            Text(
                text = formatTimeHHmm(msg.createdAt),
                color = if (isController) VisorColors.InkButtonFg.copy(alpha = 0.65f) else VisorColors.TextMuted,
                fontSize = 10.sp
            )
        }
    }
}

@Composable
private fun RunHistoryCard(
    run: RunDto,
    showLog: Boolean,
    taskId: String,
    fallbackPolicy: ScreenshotPolicyConfigDto,
    resolveArtifactUrl: (String) -> String,
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit,
    onOpenFileLink: (String) -> Unit
) {
    val execType = run.executorType.ifBlank { "cli" }
    val effRule = run.screenshotPolicy ?: fallbackPolicy.rules[execType.lowercase()]
    val policyTag = ScreenshotPolicyUiHelper.formatExecutorPolicyTag(execType, effRule)

    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Text(
                        "第 ${run.attempt} 次执行",
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Bold,
                        color = VisorColors.TextPrimary
                    )
                    Text(
                        text = policyTag,
                        fontSize = 11.sp,
                        color = VisorColors.TextMuted
                    )
                }
                StatusPill(run.status)
            }
            if (run.summary.isNotBlank()) {
                VisorMarkdown(
                    markdown = run.summary,
                    density = MarkdownDensity.COMPACT,
                    textColorOverride = VisorColors.TextSecondary,
                    selectable = true,
                    onFileLinkClick = onOpenFileLink
                )
            }
            RunScreenshotsAdaptiveSection(
                run = run,
                fallbackPolicy = fallbackPolicy,
                resolveArtifactUrl = resolveArtifactUrl,
                taskId = taskId,
                onOpenAttachment = onOpenAttachment
            )
            val log = run.logText.ifBlank { run.stepLogs.joinToString("\n") }
            if (showLog && log.isNotBlank()) {
                var expanded by remember(run.id) { mutableStateOf(false) }
                Text(if (expanded) "收起日志 ↑" else "查看日志 ↓", color = VisorColors.Primary,
                    modifier = Modifier.clickable { expanded = !expanded }.padding(vertical = 8.dp))
                if (expanded) {
                    Text(
                        log,
                        modifier = Modifier.fillMaxWidth().heightIn(max = 280.dp)
                            .clip(RoundedCornerShape(10.dp)).background(VisorColors.TerminalBg)
                            .verticalScroll(rememberScrollState()).padding(10.dp),
                        color = VisorColors.TerminalText,
                        fontFamily = FontFamily.Monospace,
                        fontSize = 11.sp
                    )
                }
            }
        }
    }
}
