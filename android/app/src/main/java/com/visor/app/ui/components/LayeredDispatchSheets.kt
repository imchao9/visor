package com.visor.app.ui.components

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
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Chat
import androidx.compose.material.icons.automirrored.filled.VolumeUp
import androidx.compose.material.icons.filled.AddPhotoAlternate
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.BugReport
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.DeleteOutline
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import com.visor.app.data.ApprovalDto
import com.visor.app.data.AttachmentPreviewTarget
import com.visor.app.data.FleetReportDto
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.NodeDto
import com.visor.app.data.RunDto
import com.visor.app.data.ScreenshotPolicyConfigDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskConversationResolutionDto
import com.visor.app.data.TaskDto
import com.visor.app.data.ThreadMessageDto
import com.visor.app.data.matchesSelection
import com.visor.app.ui.ThreadSendError
import com.visor.app.ui.screens.StatusPill
import com.visor.app.ui.screens.formatTimeHHmm
import com.visor.app.ui.theme.VisorColors
import com.visor.app.ui.theme.VisorTheme

/**
 * Layered Task Detail BottomSheet (Level 2 progressive disclosure):
 * Keeps the main feed ultra-scannable while giving full output, follow-up, approval, retry,
 * tool switching, issue reporting, and safe confirmed deletion in one calm sheet.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun TaskDetailBottomSheet(
    primarySub: SubTaskDto?,
    onSelectSub: (String) -> Unit,
    project: LocalProjectDto?,
    onReuseProject: (LocalProjectDto) -> Unit,
    queued: Boolean,
    onCancelQueue: () -> Unit,
    task: TaskDto,
    nodes: List<NodeDto> = emptyList(),
    convProbeCache: Map<String, TaskConversationResolutionDto> = emptyMap(),
    screenshotPolicy: ScreenshotPolicyConfigDto = ScreenshotPolicyUiHelper.defaultConfig(),
    runsBySubTask: Map<String, List<RunDto>> = emptyMap(),
    resolveArtifactUrl: (String) -> String = { it },
    pendingApprovals: List<ApprovalDto>,
    liveLogs: Map<String, String> = emptyMap(),
    liveLogTimes: Map<String, Long> = emptyMap(),
    messages: List<ThreadMessageDto> = emptyList(),
    draftText: String = "",
    sendingMessage: Boolean = false,
    sendError: ThreadSendError? = null,
    retrying: Boolean = false,
    reviewing: Boolean = false,
    actionError: String? = null,
    speakingKey: String?,
    onEnsureLiveLog: (subTaskId: String) -> Unit = {},
    onEnsureRuns: (subTaskId: String) -> Unit = {},
    onEnsureMessages: (SubTaskDto) -> Unit = {},
    onDraftChange: (SubTaskDto, String) -> Unit = { _, _ -> },
    onSendDirectMessage: (SubTaskDto, String) -> Unit = { _, _ -> },
    onRetrySendMessage: (SubTaskDto) -> Unit = {},
    onClearSendError: (SubTaskDto) -> Unit = {},
    onDismiss: () -> Unit,
    onPlayText: (key: String, text: String) -> Unit,
    onConfirmTask: () -> Unit,
    onCancelTask: () -> Unit,
    onDeleteTask: () -> Unit,
    onDecideApproval: (approvalId: String, approve: Boolean) -> Unit,
    onApproveSubTask: (subTaskId: String) -> Unit,
    onRequestRejectSubTask: (SubTaskDto) -> Unit,
    onRetrySubTask: (subTaskId: String, agentTool: String) -> Unit,
    onOpenThread: (SubTaskDto) -> Unit,
    onJumpSession: (SubTaskDto) -> Unit = {},
    onReportIssue: (SubTaskDto) -> Unit,
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit = {},
    onOpenWorkspaceFile: (path: String, taskId: String, subTaskId: String, nodeId: String) -> Unit = { _, _, _, _ -> }
) {
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.86f).dp
    var confirmDelete by remember { mutableStateOf(false) }
    val scrollState = rememberScrollState()
    val focusManager = LocalFocusManager.current

    val dismissGuard = rememberSheetDismissGuard(dismissThreshold = 72.dp, scrollCooldownMs = 180L)
    val isAtTop: () -> Boolean = { scrollState.value <= 0 }
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { target -> dismissGuard.confirmSheetValueChange(target, isAtTop()) }
    )
    val contentNestedScroll = remember(dismissGuard, focusManager) {
        createSheetContentNestedScrollConnection(dismissGuard, isAtTop, focusManager)
    }

    LaunchedEffect(primarySub?.id) {
        scrollState.scrollTo(0)
    }
    LaunchedEffect(primarySub?.id, primarySub?.latestRunId, primarySub?.status) {
        if (primarySub != null) {
            onEnsureMessages(primarySub)
            onEnsureRuns(primarySub.id)
        }
    }

    var prevMsgCount by remember(task.id, primarySub?.id) { mutableStateOf(messages.size) }
    LaunchedEffect(primarySub?.id, messages.size) {
        val isNearBottom = scrollState.maxValue == 0 || (scrollState.maxValue - scrollState.value) <= 180
        val hasNewMsg = messages.size > prevMsgCount
        prevMsgCount = messages.size
        if (hasNewMsg && isNearBottom) {
            scrollState.animateScrollTo(scrollState.maxValue)
        }
    }

    val submitInlineMsg = {
        val targetSub = primarySub
        val txt = draftText.trim()
        if (targetSub != null && txt.isNotEmpty() && !sendingMessage && !queued) {
            onSendDirectMessage(targetSub, txt)
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = VisorColors.CardBg,
        dragHandle = { GuardedSheetDragHandle(dismissGuard, isAtTop) }
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                // Keep the sheet anchor stable while history loads. The dialog's actual
                // height can be smaller than the activity when the keyboard is open.
                .layout { measurable, constraints ->
                    val limit = minOf(
                        (maxSheetHeight - 32.dp).roundToPx(),
                        (constraints.maxHeight * 0.83f).toInt()
                    ).coerceAtLeast(constraints.minHeight)
                    val child = measurable.measure(constraints.copy(minHeight = limit, maxHeight = limit))
                    layout(child.width, child.height) { child.placeRelative(0, 0) }
                }
                .navigationBarsPadding()
                .imePadding()
                .observeSheetTouch(dismissGuard, onHandle = false, isAtTop = isAtTop)
        ) {
            // Header: Status pill + timestamp + explicit close
            Row(
                modifier = Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                StatusPill(if (task.status == "pending_confirm") task.status else primarySub?.status ?: task.status)
                val meta = buildList {
                    if (task.subtasks.size > 1) {
                        add("已完成 ${task.subtasks.count { it.status == "done" }}/${task.subtasks.size}")
                    } else primarySub?.nodeName?.takeIf { it.isNotBlank() }?.let { add(it) }
                    primarySub?.agentTool?.takeIf { it.isNotBlank() && it != "auto" }?.let {
                        add(if (it == "gemini_codex") "Gemini → Codex" else it)
                    }
                    val t = formatTimeHHmm(task.createdAt)
                    if (t.isNotBlank()) add(t)
                }.joinToString(" · ")
                if (meta.isNotBlank()) {
                    Text(
                        meta,
                        fontSize = 12.sp,
                        color = VisorColors.TextMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f)
                    )
                } else {
                    Spacer(Modifier.weight(1f))
                }
                IconButton(
                    onClick = {
                        dismissGuard.requestExplicitDismiss()
                        onDismiss()
                    },
                    modifier = Modifier.size(28.dp)
                ) {
                    Icon(
                        imageVector = Icons.Default.Close,
                        contentDescription = "关闭任务详情",
                        tint = VisorColors.TextMuted,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }

            // Keep the destination and title visible while the body scrolls.
            val display = remember(task.id, task.title, task.cleanTitle, task.projectName, task.projectPath, task.description, primarySub?.workingDir) {
                TaskDisplayFormat.formatTask(task)
            }
            Text(
                text = display.title,
                modifier = Modifier.padding(horizontal = 20.dp, vertical = 4.dp),
                maxLines = 2,
                overflow = TextOverflow.Ellipsis,
                fontSize = 18.sp,
                lineHeight = 24.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary
            )
            if (task.subtasks.size > 1 || (primarySub == null && task.subtasks.isNotEmpty())) {
                Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState())
                    .padding(horizontal = 18.dp, vertical = 5.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    task.subtasks.forEachIndexed { index, sub ->
                        val selected = sub.id == primarySub?.id
                        val name = sub.nodeName.ifBlank { nodes.find { it.id == sub.nodeId }?.name.orEmpty() }
                        Row(Modifier.clip(RoundedCornerShape(12.dp))
                            .background(if (selected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .clickable(enabled = !selected) {
                                focusManager.clearFocus()
                                onSelectSub(sub.id)
                            }.padding(horizontal = 10.dp, vertical = 7.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                            Text("${index + 1} · ${name.ifBlank { "子任务" }}", fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = if (selected) VisorColors.Primary else VisorColors.TextPrimary)
                            StatusPill(sub.status)
                        }
                    }
                }
            }
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f)
                    .nestedScroll(contentNestedScroll)
                    .verticalScroll(scrollState)
                    .padding(horizontal = 20.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp)
            ) {
            if (primarySub == null && task.subtasks.isNotEmpty()) {
                Text("执行目标已变化，请重新选择子任务", color = VisorColors.TextSecondary, fontSize = 13.sp)
            }
            val projectName = project?.name ?: primarySub?.projectName.orEmpty().ifBlank { display.projectName }
            if (projectName.isNotBlank() || project != null) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.weight(1f)) {
                        ProjectTagBadge(projectName = projectName,
                            projectPath = project?.path ?: primarySub?.workingDir.orEmpty().ifBlank { display.projectPath })
                    }
                    if (project != null) {
                        Text("在此项目新建任务", fontSize = 13.sp, color = VisorColors.Primary,
                            fontWeight = FontWeight.SemiBold, modifier = Modifier.clickable {
                                focusManager.clearFocus()
                                onReuseProject(project)
                            }.padding(horizontal = 6.dp, vertical = 8.dp))
                    }
                }
            }
            var showRequest by remember(task.id) { mutableStateOf(false) }
            if (task.description.isNotBlank() && task.description.trim() != display.title.trim()) {
                Text(if (showRequest) "收起原始要求 ↑" else "查看原始要求 ↓",
                    fontSize = 13.sp, color = VisorColors.TextSecondary,
                    modifier = Modifier.clickable { showRequest = !showRequest }.padding(vertical = 6.dp))
                if (showRequest) Box(
                    modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
                        .background(VisorColors.SurfaceMuted)
                        .padding(horizontal = 12.dp, vertical = 10.dp)
                ) {
                    VisorMarkdown(
                        markdown = task.description,
                        density = MarkdownDensity.COMPACT,
                        textColorOverride = VisorColors.TextSecondary,
                        selectable = true
                    )
                }
            }

            // Pending confirm bar
            if (task.status == "pending_confirm") {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    Button(
                        onClick = {
                            onConfirmTask()
                            onDismiss()
                        },
                        modifier = Modifier.weight(1f).height(42.dp),
                        shape = RoundedCornerShape(999.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                    ) { Text("立即派发", fontSize = 14.sp, fontWeight = FontWeight.SemiBold) }
                    OutlinedButton(
                        onClick = {
                            onCancelTask()
                            onDismiss()
                        },
                        modifier = Modifier.height(42.dp),
                        shape = RoundedCornerShape(999.dp)
                    ) { Text("取消派发", fontSize = 13.sp, color = VisorColors.TextSecondary) }
                }
            }

            // SubTasks execution output & actions
            val activeRun = primarySub?.let { it.currentRun(runsBySubTask[it.id]) }
            val latestStory = activeRun?.story?.takeIf { primarySub?.status in setOf("done", "pending_review", "failed", "blocked") }
            if (latestStory != null) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(14.dp))
                        .background(VisorColors.SurfaceMuted)
                        .padding(14.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Text(
                        text = if (latestStory.mode == "gemini_codex") "✦ Gemini 委托 Codex 执行报告" else "✦ 任务执行结论",
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.Primary
                    )
                    if (latestStory.conclusion.isNotBlank()) {
                        Text(
                            text = latestStory.conclusion,
                            fontSize = 13.5.sp,
                            lineHeight = 20.sp,
                            color = VisorColors.TextPrimary
                        )
                    }
                    latestStory.stages.forEach { stage ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            verticalAlignment = Alignment.Top
                        ) {
                            val roleLabel = when (stage.role.lowercase()) {
                                "gemini" -> "Gemini"
                                "codex" -> "Codex"
                                "antigravity" -> "Antigravity"
                                else -> "步骤"
                            }
                            Text(
                                text = when (stage.status) {
                                    "failed" -> "✕ $roleLabel"
                                    "done", "completed", "success" -> "✓ $roleLabel"
                                    else -> roleLabel
                                },
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = if (stage.role.lowercase() == "codex") VisorColors.Emerald else VisorColors.Primary
                            )
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = stage.title,
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.TextPrimary
                                )
                                if (stage.detail.isNotBlank()) {
                                    Text(
                                        text = stage.detail,
                                        fontSize = 11.5.sp,
                                        color = VisorColors.TextSecondary
                                    )
                                }
                            }
                        }
                    }
                    if (latestStory.changedFiles.isNotEmpty()) {
                        Text(
                            text = "改动了 ${latestStory.changedFiles.size} 个文件：" +
                                latestStory.changedFiles.take(4).joinToString("、") { it.path.substringAfterLast('/') },
                            fontSize = 11.5.sp,
                            color = VisorColors.TextMuted
                        )
                    }
                }
            }

            primarySub?.let { st ->
                val apr = pendingApprovals.forSubtask(task, st)
                Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    // Approval card if waiting_approval
                    if (st.status == "waiting_approval" && apr != null) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(14.dp))
                                .background(VisorColors.AmberSoft)
                                .padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            Text(
                                text = "高危操作待审批：${apr.description.ifBlank { "敏感操作" }}",
                                fontSize = 13.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.Amber
                            )
                            if (apr.commandPreview.isNotBlank()) {
                                Text(
                                    text = apr.commandPreview,
                                    fontSize = 12.5.sp,
                                    color = VisorColors.TextPrimary
                                )
                            }
                            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                                Button(
                                    onClick = { onDecideApproval(apr.id, true) },
                                    modifier = Modifier.weight(1f).height(38.dp),
                                    shape = RoundedCornerShape(999.dp),
                                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                                ) { Text("允许继续", fontSize = 13.sp, fontWeight = FontWeight.SemiBold) }
                                OutlinedButton(
                                    onClick = { onDecideApproval(apr.id, false) },
                                    modifier = Modifier.weight(1f).height(38.dp),
                                    shape = RoundedCornerShape(999.dp)
                                ) { Text("拒绝中止", fontSize = 13.sp, color = VisorColors.Coral) }
                            }
                        }
                    }

                    // Seed existing run log once if task is already mid-run when sheet opens
                    val liveLog = st.progressText(liveLogs[st.id].orEmpty(), activeRun)
                    val isSubRunning = st.status == "running"
                    LaunchedEffect(st.id, st.latestRunId, isSubRunning) {
                        if (isSubRunning && liveLogs[st.id].isNullOrBlank()) {
                            onEnsureLiveLog(st.id)
                        }
                    }

                    // Antigravity-desktop-style Live Execution Feed (structured timeline by default + 1-tap raw log toggle)
                    var showHistory by remember(st.id, st.latestRunId) { mutableStateOf(false) }
                    if (st.status == "dispatched") {
                        Text(st.startHint(), color = VisorColors.TextPrimary, fontSize = 14.sp)
                        if (st.blockedReason.isNotBlank()) Text(st.blockedReason, color = VisorColors.TextSecondary, fontSize = 13.sp)
                    }
                    if (!isSubRunning && liveLog.isNotBlank() && st.status !in setOf("dispatched", "queued", "pending_confirm")) {
                        Text(if (showHistory) "收起执行过程 ↑" else "查看执行过程 ↓",
                            fontSize = 13.sp, color = VisorColors.Primary,
                            modifier = Modifier.clickable { showHistory = !showHistory }.padding(vertical = 6.dp))
                    }
                    if (isSubRunning || showHistory) {
                        androidx.compose.runtime.key(st.id, st.latestRunId) {
                        AntigravityLiveDetailPanel(
                            liveLog = liveLog,
                            isRunning = isSubRunning,
                            warning = st.progressWarning(),
                            warningReason = st.blockedReason,
                            updatedAt = maxOf(st.liveUpdatedAt, liveLogTimes[st.id] ?: 0L),
                            rawLog = liveLogs[st.id].orEmpty().ifBlank { activeRun?.logText.orEmpty() },
                            agentTool = st.agentTool,
                            executorType = st.executorType,
                            maxContentHeightDp = 200
                        )
                        }
                    }

                    // Failed / Blocked prominent error callout
                    val errDetail = st.failureReason(activeRun)
                    val intervention = st.interventionHint()
                    if (intervention.isNotBlank()) {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(VisorColors.CoralSoft)
                                .padding(horizontal = 12.dp, vertical = 9.dp),
                            verticalArrangement = Arrangement.spacedBy(3.dp)
                        ) {
                            Text(intervention, fontSize = 12.5.sp, fontWeight = FontWeight.Bold, color = VisorColors.Coral)
                            if (errDetail.isNotBlank()) Text(errDetail, fontSize = 12.5.sp, lineHeight = 18.sp, color = VisorColors.Coral)
                        }
                    }

                    // Execution Output Summary Card
                    val result = st.executionResult(activeRun)
                    if (!isSubRunning && st.status !in setOf("pending_confirm", "waiting_approval")) {
                    val outText = when {
                        st.status == "queued" -> UnifiedTaskCatalog.queueHint(
                            nodes.firstOrNull { it.id == st.nodeId }, st.blockedReason.ifBlank { task.blockedReason }
                        )
                        result == latestStory?.conclusion?.trim() || result == errDetail.trim() -> ""
                        else -> result
                    }
                    if (outText.isNotBlank()) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(VisorColors.CanvasBg)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                            .padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(
                                text = if (st.status == "queued") "排队原因" else "执行结果",
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.TextMuted,
                                modifier = Modifier.weight(1f)
                            )
                            if (st.status != "queued" && outText.isNotBlank()) {
                                val isPlaying = speakingKey == "sheet_${st.id}"
                                Row(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(if (isPlaying) VisorColors.Primary else VisorColors.SurfaceMuted)
                                        .clickable { onPlayText("sheet_${st.id}", outText) }
                                        .padding(horizontal = 9.dp, vertical = 4.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                                ) {
                                    Icon(
                                        imageVector = if (isPlaying) Icons.Default.Stop else Icons.AutoMirrored.Filled.VolumeUp,
                                        contentDescription = "朗读",
                                        tint = if (isPlaying) Color.White else VisorColors.TextSecondary,
                                        modifier = Modifier.size(13.dp)
                                    )
                                    Text(
                                        text = if (isPlaying) "停止" else "朗读",
                                        fontSize = 11.sp,
                                        color = if (isPlaying) Color.White else VisorColors.TextSecondary
                                    )
                                }
                            }
                        }
                        VisorMarkdown(
                            markdown = outText,
                            density = MarkdownDensity.DEFAULT,
                            isStreaming = isSubRunning,
                            selectable = true,
                            onFileLinkClick = { filePath ->
                                onOpenWorkspaceFile(filePath, task.id, st.id, st.nodeId)
                            }
                        )
                    }
                    }
                    }

                    // Clickable SubTask Attachments (Markdown, Code, Images, PDFs, Files)
                    if (st.attachments.isNotEmpty()) {
                        SubTaskAttachmentsStrip(
                            attachments = st.attachments,
                            taskId = task.id,
                            subTaskId = st.id,
                            nodeId = st.nodeId,
                            resolveArtifactUrl = resolveArtifactUrl,
                            onOpenAttachment = onOpenAttachment
                        )
                    }

                    // Adaptive Execution Screenshots / File Artifacts / Terminal Snapshot / Policy Placeholder
                    val latestRun = activeRun
                    if (latestRun != null) {
                        RunScreenshotsAdaptiveSection(
                            run = latestRun,
                            displayedResult = result,
                            displayedError = errDetail,
                            fallbackPolicy = screenshotPolicy,
                            resolveArtifactUrl = resolveArtifactUrl,
                            taskId = task.id,
                            onOpenAttachment = onOpenAttachment
                        )
                    } else {
                        val fallbackRun = RunDto(
                            executorType = st.executorType.ifBlank { task.executorType },
                            status = st.status
                        )
                        RunScreenshotsAdaptiveSection(
                            run = fallbackRun,
                            fallbackPolicy = screenshotPolicy,
                            resolveArtifactUrl = resolveArtifactUrl,
                            taskId = task.id,
                            onOpenAttachment = onOpenAttachment
                        )
                    }

                    // Antigravity Conversation Jump Bar (exact project_id+conversation_id -> fuzzy project+title)
                    val resolvedSession = remember(task, st, nodes, convProbeCache) {
                        TaskConversationResolver.resolve(task, st, nodes, convProbeCache)
                    }
                    if (resolvedSession.available) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(VisorColors.CanvasBg)
                                .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(12.dp))
                                .padding(horizontal = 12.dp, vertical = 9.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(
                                    text = "关联会话",
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.TextPrimary
                                )
                                val subHint = when {
                                    resolvedSession.matchType == "fuzzy" -> resolvedSession.fallbackHint
                                    resolvedSession.conversation?.title?.isNotBlank() == true -> resolvedSession.conversation.title
                                    else -> "查看对应的执行会话"
                                }
                                Text(
                                    text = subHint,
                                    fontSize = 11.sp,
                                    color = VisorColors.TextSecondary,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis
                                )
                            }
                            SessionJumpPill(
                                resolved = resolvedSession,
                                onClick = {
                                    onDismiss()
                                    onJumpSession(st)
                                },
                                compact = false
                            )
                        }
                    }

                    if (!actionError.isNullOrBlank() && st.status in setOf("failed", "blocked", "pending_review", "done")) {
                        Text(actionError, fontSize = 13.sp, color = VisorColors.Coral)
                    }
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        when (st.status) {
                            "queued" -> if (task.status == "queued" && task.subtasks.size == 1) {
                                OutlinedButton(onClick = { onCancelTask(); onDismiss() },
                                    modifier = Modifier.weight(1f).height(40.dp)) {
                                    Text("取消排队", fontSize = 13.sp, color = VisorColors.Coral)
                                }
                            }
                            "running", "dispatched" -> {
                                OutlinedButton(
                                    onClick = {
                                        onCancelTask()
                                        onDismiss()
                                    },
                                    modifier = Modifier.weight(1f).height(40.dp),
                                    shape = RoundedCornerShape(999.dp)
                                ) {
                                    Icon(Icons.Default.Stop, contentDescription = null, tint = VisorColors.Coral, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(4.dp))
                                    Text(if (task.subtasks.size > 1) "停止全部执行" else "停止执行", fontSize = 13.sp, color = VisorColors.Coral)
                                }
                            }
                            "pending_review" -> {
                                Button(
                                    onClick = { onApproveSubTask(st.id) },
                                    enabled = !reviewing,
                                    modifier = Modifier.weight(1f).height(40.dp),
                                    shape = RoundedCornerShape(999.dp),
                                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                                ) {
                                    Icon(Icons.Default.Check, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(4.dp))
                                    Text(if (reviewing) "提交中…" else if (isManualStopReason(st.summary)) "知道了" else "验收通过", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                                }
                                OutlinedButton(
                                    enabled = !reviewing,
                                    onClick = {
                                        onDismiss()
                                        onRequestRejectSubTask(st)
                                    },
                                    modifier = Modifier.weight(1f).height(40.dp),
                                    shape = RoundedCornerShape(999.dp)
                                ) {
                                    Text("带意见重做", fontSize = 13.sp, color = VisorColors.Coral)
                                }
                            }
                            "failed", "blocked" -> {
                                Button(
                                    onClick = { onRetrySubTask(st.id, "") },
                                    enabled = !retrying,
                                    modifier = Modifier.weight(1f).height(40.dp),
                                    shape = RoundedCornerShape(999.dp),
                                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                                ) {
                                    Icon(Icons.Default.Refresh, contentDescription = null, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(4.dp))
                                    Text(if (retrying) "正在重试…" else "重试", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                                }
                                val alt = when (st.agentTool.lowercase()) {
                                    "claude" -> "antigravity" to "改用 Antigravity"
                                    "codex" -> "antigravity" to "改用 Antigravity"
                                    "antigravity" -> "codex" to "改用 Codex"
                                    else -> null
                                }
                                if (alt != null) {
                                    OutlinedButton(
                                        onClick = { onRetrySubTask(st.id, alt.first) },
                                        enabled = !retrying,
                                        contentPadding = PaddingValues(horizontal = 6.dp),
                                        modifier = Modifier.weight(1f).height(40.dp),
                                        shape = RoundedCornerShape(999.dp)
                                    ) {
                                        Text(alt.second, fontSize = 12.5.sp, color = VisorColors.Primary)
                                    }
                                }
                            }
                            "done" -> {
                                Button(
                                    onClick = { onDismiss(); onOpenThread(st) },
                                    modifier = Modifier.weight(1f).height(40.dp),
                                    contentPadding = PaddingValues(horizontal = 8.dp),
                                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                                ) {
                                    Text("继续对话", fontSize = 13.sp)
                                }
                                OutlinedButton(
                                    contentPadding = PaddingValues(horizontal = 8.dp),
                                    onClick = {
                                        onDismiss()
                                        onRequestRejectSubTask(st)
                                    },
                                    modifier = Modifier.weight(1f).height(40.dp),
                                    shape = RoundedCornerShape(999.dp)
                                ) {
                                    Text("补充要求重跑", fontSize = 13.sp, color = VisorColors.TextPrimary)
                                }
                            }
                        }

                    }

                    // Quiet secondary footer (Report Issue + Safe Confirmed Delete — zero brutal bare X!)
                    Row(
                        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        TextButton(
                            onClick = {
                                onDismiss()
                                onReportIssue(st)
                            }
                        ) {
                            Icon(Icons.Default.BugReport, contentDescription = null, tint = VisorColors.TextMuted, modifier = Modifier.size(15.dp))
                            Spacer(Modifier.width(4.dp))
                            Text("反馈该任务问题", fontSize = 12.5.sp, color = VisorColors.TextMuted)
                        }
                        TextButton(onClick = { confirmDelete = true }) {
                            Icon(Icons.Default.DeleteOutline, contentDescription = null, tint = VisorColors.Coral.copy(alpha = 0.85f), modifier = Modifier.size(15.dp))
                            Spacer(Modifier.width(4.dp))
                            Text(if (task.subtasks.size > 1) "删除整个任务" else "删除任务", fontSize = 12.5.sp, color = VisorColors.Coral.copy(alpha = 0.85f))
                        }
                    }
                }
            }

            if (task.subtasks.isEmpty()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.End
                ) {
                    TextButton(onClick = { confirmDelete = true }) {
                        Icon(Icons.Default.DeleteOutline, contentDescription = null, tint = VisorColors.Coral, modifier = Modifier.size(15.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("删除任务", fontSize = 13.sp, color = VisorColors.Coral)
                    }
                }
            } else if (primarySub != null) {
                // Inline Multi-Turn Task Dialogue History
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = if (messages.isNotEmpty()) "任务对话 · ${messages.size} 条" else "任务对话",
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.TextSecondary,
                            modifier = Modifier.weight(1f)
                        )
                    }

                    if (messages.isEmpty()) {
                        Text(
                            text = "直接在下方输入即可继续追问或补充要求",
                            fontSize = 12.5.sp,
                            color = VisorColors.TextMuted
                        )
                    } else {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            messages.takeLast(16).forEach { msg ->
                                InlineTaskMessageBubble(
                                    msg = msg,
                                    resolveArtifactUrl = resolveArtifactUrl,
                                    onOpenAttachment = onOpenAttachment,
                                    onOpenFileLink = { filePath ->
                                        onOpenWorkspaceFile(filePath, task.id, primarySub?.id.orEmpty(), primarySub?.nodeId.orEmpty())
                                    }
                                )
                            }
                        }
                    }
                }
            }

            Spacer(Modifier.height(6.dp))
            }

            // Docked Direct Reply Input Bar inside TaskDetailBottomSheet (always enabled regardless of task status)
            if (primarySub != null) {
                HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.7.dp)
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(VisorColors.NavBg)
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text(if (queued) "已在本机排队 · 保持应用运行" else
                            (if (primarySub.busy) "完成后发送给 " else "回复 ") + primarySub.recipient,
                            color = VisorColors.TextSecondary, fontSize = 12.sp, maxLines = 1,
                            overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                        if (queued) {
                            Text("取消排队", color = VisorColors.Primary, fontSize = 13.sp,
                                modifier = Modifier.clickable(onClick = onCancelQueue).padding(5.dp))
                        }
                        Text("完整对话与日志 ›", color = VisorColors.Primary, fontSize = 13.sp,
                            modifier = Modifier.clickable { onDismiss(); onOpenThread(primarySub) }.padding(5.dp))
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
                                    .clickable(enabled = !sendingMessage) { onRetrySendMessage(primarySub) }
                                    .padding(horizontal = 9.dp, vertical = 3.dp)
                            )
                            Icon(
                                imageVector = Icons.Default.Close,
                                contentDescription = "关闭错误提示",
                                tint = VisorColors.Coral,
                                modifier = Modifier
                                    .size(16.dp)
                                    .clickable { onClearSendError(primarySub) }
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.Bottom,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(22.dp))
                                .background(VisorColors.SurfaceMuted)
                                .padding(horizontal = 15.dp, vertical = 9.dp),
                            contentAlignment = Alignment.CenterStart
                        ) {
                            if (draftText.isEmpty()) {
                                Text(
                                    text = "继续追问或补充要求…",
                                    fontSize = 14.sp,
                                    color = VisorColors.TextMuted,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis
                                )
                            }
                            androidx.compose.runtime.key(primarySub.id) {
                                BasicTextField(
                                value = draftText,
                                readOnly = queued,
                                onValueChange = { onDraftChange(primarySub, it) },
                                modifier = Modifier.fillMaxWidth(),
                                textStyle = TextStyle(
                                    fontSize = 14.sp,
                                    lineHeight = 20.sp,
                                    color = VisorColors.TextPrimary
                                ),
                                minLines = 1,
                                maxLines = 4,
                                cursorBrush = SolidColor(VisorColors.Primary),
                                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                                keyboardActions = KeyboardActions(onSend = { submitInlineMsg() })
                                )
                            }
                        }
                        val canSend = draftText.isNotBlank() && !sendingMessage && !queued
                        Box(
                            modifier = Modifier
                                .size(38.dp)
                                .clip(CircleShape)
                                .background(if (canSend) VisorColors.Primary else VisorColors.SurfaceMuted)
                                .clickable(enabled = canSend) { submitInlineMsg() },
                            contentAlignment = Alignment.Center
                        ) {
                            if (sendingMessage) {
                                CircularProgressIndicator(
                                    modifier = Modifier.size(16.dp),
                                    strokeWidth = 2.dp,
                                    color = VisorColors.Primary
                                )
                            } else {
                                Icon(
                                    imageVector = Icons.Default.ArrowUpward,
                                    contentDescription = "发送",
                                    tint = if (canSend) Color.White else VisorColors.TextMuted,
                                    modifier = Modifier.size(19.dp)
                                )
                            }
                        }
                    }
                }
            }
        }
    }

    if (confirmDelete) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            containerColor = VisorColors.CardBg,
            title = { Text("删除这条任务？", color = VisorColors.TextPrimary, fontSize = 17.sp, fontWeight = FontWeight.Bold) },
            text = {
                Text(
                    if (task.status in setOf("running", "waiting_approval", "dispatched"))
                        "任务仍在执行中，删除会同时停止电脑上的进程并移除记录。"
                    else "删除后将从任务列表中移除，此操作不可撤销。",
                    fontSize = 13.5.sp,
                    color = VisorColors.TextSecondary
                )
            },
            confirmButton = {
                Button(
                    onClick = {
                        confirmDelete = false
                        onDeleteTask()
                        onDismiss()
                    },
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Coral)
                ) { Text("确认删除") }
            },
            dismissButton = {
                TextButton(onClick = { confirmDelete = false }) {
                    Text("保留", color = VisorColors.TextSecondary)
                }
            }
        )
    }
}

@Composable
private fun InlineTaskMessageBubble(
    msg: ThreadMessageDto,
    resolveArtifactUrl: (String) -> String = { it },
    onOpenAttachment: (AttachmentPreviewTarget) -> Unit = {},
    onOpenFileLink: (String) -> Unit = {}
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
                fontSize = 11.sp,
                color = VisorColors.TextMuted,
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(VisorColors.SurfaceMuted)
                    .padding(horizontal = 10.dp, vertical = 4.dp)
            )
        }
        return
    }
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = if (isController) Arrangement.End else Arrangement.Start
    ) {
        Column(
            modifier = Modifier
                .clip(RoundedCornerShape(14.dp))
                .background(if (isController) VisorColors.InkButtonBg else VisorColors.CanvasBg)
                .then(
                    if (!isController) Modifier.border(0.55.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                    else Modifier
                )
                .padding(horizontal = 12.dp, vertical = 8.dp)
        ) {
            val attTarget = AttachmentUiHelper.fromThreadMessage(msg)
            if (msg.msgType == "artifact" && attTarget != null) {
                AttachmentMessageCard(
                    target = attTarget,
                    isControllerBubble = isController,
                    resolveArtifactUrl = resolveArtifactUrl,
                    compact = true,
                    onClick = { onOpenAttachment(attTarget) }
                )
            } else {
                VisorMarkdown(
                    markdown = msg.content,
                    density = MarkdownDensity.COMPACT,
                    onDarkSurface = if (isController) !VisorTheme.colors.isDark else null,
                    textColorOverride = if (isController) VisorColors.InkButtonFg else null,
                    selectable = true,
                    onFileLinkClick = onOpenFileLink
                )
            }
            val timeStr = formatTimeHHmm(msg.createdAt)
            if (timeStr.isNotBlank()) {
                Spacer(Modifier.height(3.dp))
                Text(
                    text = timeStr,
                    color = if (isController) VisorColors.InkButtonFg.copy(alpha = 0.65f) else VisorColors.TextMuted,
                    fontSize = 9.5.sp
                )
            }
        }
    }
}

/**
 * Unified Composer Options BottomSheet:
 * Replaces 3 stacked horizontal chip bars above the input box with one structured, calm sheet.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComposerOptionsBottomSheet(
    toolsOnly: Boolean = false,
    composerMode: String,
    selectedProject: LocalProjectDto?,
    recentProjects: List<LocalProjectDto>,
    preferredTool: String,
    preferredExec: String,
    requiresConfirm: Boolean,
    forceNewSession: Boolean,
    photoCount: Int = 0,
    canOptimizePrompt: Boolean = false,
    onOptimizePrompt: (() -> Unit)? = null,
    onPickPhotos: (() -> Unit)? = null,
    onModeChange: (String) -> Unit,
    onSelectProject: (LocalProjectDto?) -> Unit,
    onOpenFullProjectPicker: () -> Unit,
    onToolChange: (String) -> Unit,
    onExecChange: (String) -> Unit,
    ompModels: List<String> = emptyList(),
    selectedOmpModel: String = "",
    onSelectOmpModel: (String) -> Unit = {},
    onRequiresConfirmChange: (Boolean) -> Unit,
    onForceNewSessionChange: (Boolean) -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.80f).dp

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = VisorColors.CardBg
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight - 48.dp)
                .navigationBarsPadding()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp)
        ) {
            Text(
                text = if (toolsOnly) "执行工具与方式" else "添加与执行选项",
                fontSize = 17.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary
            )

            if (!toolsOnly) {
                // 0. Quick Photo / Screenshot attachment row (iMessage-style "+" first action)
                if (onPickPhotos != null && composerMode == "agent") {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(VisorColors.SurfaceMuted)
                            .clickable {
                                onDismiss()
                                onPickPhotos()
                            }
                            .padding(horizontal = 14.dp, vertical = 12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(32.dp)
                                .clip(RoundedCornerShape(9.dp))
                                .background(VisorColors.PrimarySoft),
                            contentAlignment = Alignment.Center
                        ) {
                            Icon(
                                imageVector = Icons.Default.AddPhotoAlternate,
                                contentDescription = null,
                                tint = VisorColors.Primary,
                                modifier = Modifier.size(18.dp)
                            )
                        }
                        Column(modifier = Modifier.weight(1f)) {
                            Text(
                                text = if (photoCount > 0) "继续添加截图或照片（已选 $photoCount 张）" else "添加截图或照片",
                                fontSize = 14.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.TextPrimary
                            )
                            Text(
                                text = "直接附带图片发给电脑或 Antigravity 分析",
                                fontSize = 12.sp,
                                color = VisorColors.TextSecondary
                            )
                        }
                    }
                }

                // 1. Mode Switcher (发布任务 vs 问主控 vs 记个人待办)
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("输入去向", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextMuted)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                        OptionPill(
                            label = "发布任务",
                            selected = composerMode == "agent",
                            onClick = { onModeChange("agent") },
                            modifier = Modifier.weight(1f)
                        )
                        OptionPill(
                            label = "问主控",
                            selected = composerMode == "ask",
                            onClick = {
                                onModeChange("ask")
                                onDismiss()
                            },
                            modifier = Modifier.weight(1f)
                        )
                        OptionPill(
                            label = "记待办",
                            selected = composerMode == "todo",
                            onClick = {
                                onModeChange("todo")
                            },
                            modifier = Modifier.weight(1f)
                        )
                    }
                }

                if (composerMode == "agent" && canOptimizePrompt && onOptimizePrompt != null) {
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(VisorColors.PrimarySoft)
                            .clickable {
                                onDismiss()
                                onOptimizePrompt()
                            }
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = "✨ 优化当前提示词（确认后再发布）",
                            fontSize = 13.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.Primary
                        )
                    }
                }

                if (composerMode == "agent" || composerMode == "todo") {
                    // 2. Project Context (optional for both agent dispatch and todos)
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                            Text(
                                text = if (composerMode == "todo") "归属项目（可选）" else "执行项目",
                                fontSize = 12.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.TextMuted,
                                modifier = Modifier.weight(1f)
                            )
                            if (recentProjects.isNotEmpty()) {
                                Text(
                                    text = "全部项目 ›",
                                    fontSize = 12.5.sp,
                                    fontWeight = FontWeight.Medium,
                                    color = VisorColors.Primary,
                                    modifier = Modifier.clickable {
                                        onDismiss()
                                        onOpenFullProjectPicker()
                                    }
                                )
                            }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                            OptionPill(
                                label = if (composerMode == "todo") "无项目" else "自动匹配",
                                selected = selectedProject == null,
                                onClick = { onSelectProject(null) },
                                modifier = Modifier.weight(1f)
                            )
                            recentProjects.take(2).forEach { proj ->
                                OptionPill(
                                    label = proj.name,
                                    selected = proj.matchesSelection(selectedProject),
                                    onClick = { onSelectProject(proj) },
                                    modifier = Modifier.weight(1f),
                                    subtitle = proj.nodeName
                                )
                            }
                        }
                        if (recentProjects.size > 2) {
                            Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
                                recentProjects.drop(2).take(3).forEach { proj ->
                                    OptionPill(
                                        label = proj.name,
                                        selected = proj.matchesSelection(selectedProject),
                                        onClick = { onSelectProject(proj) },
                                        modifier = Modifier.weight(1f),
                                        subtitle = proj.nodeName
                                    )
                                }
                            }
                        }
                    }
                }

            }

            if (composerMode == "agent") {
                // 3. AI Tool
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("执行工具", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextMuted)
                    val tools = listOf(
                        "auto" to "智能自动",
                        "gemini_codex" to "Gemini → Codex",
                        "antigravity" to "Antigravity",
                        "codex" to "Codex",
                        "claude" to "Claude",
                        "omp" to "OMP",
                        "muse" to "Muse",
                        "shell" to "终端"
                    )
                    tools.chunked(3).forEach { rowTools ->
                        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            rowTools.forEach { (k, lbl) ->
                                OptionPill(label = lbl, selected = preferredTool == k, onClick = { onToolChange(k) })
                            }
                        }
                    }
                    if (preferredTool == "gemini_codex") {
                        Text(
                            text = "Gemini 架构拆解并委托 Codex 写代码，完成后由 Gemini 自动复核总结",
                            fontSize = 11.5.sp,
                            color = VisorColors.Primary
                        )
                    }
                    if (preferredTool == "omp") {
                        Text(
                            text = "独立本地模型额度 · 通过 OMP ACP / CLI 执行",
                            fontSize = 11.5.sp,
                            color = VisorColors.Emerald
                        )
                        if (ompModels.isNotEmpty()) {
                            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text("OMP 模型（可选）", fontSize = 12.sp, fontWeight = FontWeight.Medium, color = VisorColors.TextMuted)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .horizontalScroll(rememberScrollState()),
                                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                                ) {
                                    OptionPill(
                                        label = "默认模型",
                                        selected = selectedOmpModel.isBlank(),
                                        onClick = { onSelectOmpModel("") }
                                    )
                                    ompModels.forEach { m ->
                                        val shortName = if ("/" in m) m.substringAfter("/") else m
                                        OptionPill(
                                            label = shortName,
                                            selected = selectedOmpModel == m,
                                            onClick = { onSelectOmpModel(m) }
                                        )
                                    }
                                }
                            }
                        }
                    }
                }

                // 4. Execution Mode & Confirm toggle
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("运行方式", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextMuted)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        listOf("auto" to "自动", "cli" to "命令行", "desktop" to "桌面端", "computer_use" to "视觉").forEach { (k, lbl) ->
                            OptionPill(label = lbl, selected = preferredExec == k, onClick = { onExecChange(k) })
                        }
                    }
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(12.dp))
                            .background(VisorColors.SurfaceMuted)
                            .clickable { onRequiresConfirmChange(!requiresConfirm) }
                            .padding(horizontal = 14.dp, vertical = 11.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Column(modifier = Modifier.weight(1f)) {
                            Text("派发前先核对", fontSize = 13.5.sp, fontWeight = FontWeight.Medium, color = VisorColors.TextPrimary)
                            Text(
                                if (requiresConfirm) "生成计划后等你点确认再执行" else "发完即刻执行，减少确认步骤",
                                fontSize = 11.5.sp,
                                color = VisorColors.TextMuted
                            )
                        }
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (requiresConfirm) VisorColors.Primary else VisorColors.CardBg)
                                .border(0.7.dp, if (requiresConfirm) VisorColors.Primary else VisorColors.CardBorder, RoundedCornerShape(999.dp))
                                .padding(horizontal = 10.dp, vertical = 4.dp)
                        ) {
                            Text(
                                if (requiresConfirm) "已开启" else "直接发",
                                fontSize = 11.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = if (requiresConfirm) Color.White else VisorColors.TextSecondary
                            )
                        }
                    }
                }

                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text("会话", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextMuted)
                    Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        OptionPill(
                            label = "优先复用会话",
                            selected = !forceNewSession,
                            onClick = { onForceNewSessionChange(false) }
                        )
                        OptionPill(
                            label = "强制新建会话",
                            selected = forceNewSession,
                            onClick = { onForceNewSessionChange(true) }
                        )
                    }
                }
            }

            Button(
                onClick = onDismiss,
                modifier = Modifier.fillMaxWidth().height(42.dp),
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.InkButtonBg)
            ) {
                Text("完成", color = VisorColors.InkButtonFg, fontWeight = FontWeight.SemiBold)
            }
            Spacer(Modifier.height(6.dp))
        }
    }
}

@Composable
private fun OptionPill(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    subtitle: String = ""
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(999.dp))
            .background(if (selected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
            .border(
                0.8.dp,
                if (selected) VisorColors.Primary else VisorColors.CardBorder,
                RoundedCornerShape(999.dp)
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 13.dp, vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Text(
            text = label,
            fontSize = 12.5.sp,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            color = if (selected) VisorColors.Primary else VisorColors.TextSecondary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
        if (subtitle.isNotBlank()) {
            Text(subtitle, fontSize = 10.5.sp, color = VisorColors.TextMuted, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    }
}

/**
 * Layered Fleet Report BottomSheet:
 * Keeps analytics out of the flat task feed and dismisses naturally by swiping down.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FleetReportBottomSheet(
    report: FleetReportDto,
    isSpeaking: Boolean,
    onToggleSpeak: () -> Unit,
    onChangePeriod: (String) -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.84f).dp

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = VisorColors.CardBg
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .navigationBarsPadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(
                    "${report.periodLabel}战报",
                    fontSize = 18.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                listOf("today" to "今日", "7d" to "7天", "all" to "累计").forEach { (p, lbl) ->
                    val active = report.period == p
                    Text(
                        text = lbl,
                        fontSize = 12.5.sp,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                        color = if (active) VisorColors.Primary else VisorColors.TextMuted,
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(if (active) VisorColors.PrimarySoft else Color.Transparent)
                            .clickable { onChangePeriod(p) }
                            .padding(horizontal = 9.dp, vertical = 4.dp)
                    )
                }
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(16.dp))
                    .background(VisorColors.CanvasBg)
                    .padding(vertical = 14.dp, horizontal = 10.dp),
                horizontalArrangement = Arrangement.SpaceEvenly
            ) {
                StatCell("已完成", report.totalDone, VisorColors.Emerald)
                StatCell("修 Bug", report.totalBugDone, VisorColors.Primary)
                StatCell("待确认", report.totalPendingReview, VisorColors.Amber)
                StatCell("进行中", report.totalRunning, VisorColors.TextPrimary)
            }

            report.nodes.forEach { nr ->
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(VisorColors.SurfaceMuted)
                        .padding(horizontal = 14.dp, vertical = 11.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(8.dp)
                            .clip(CircleShape)
                            .background(
                                when (nr.status) {
                                    "idle" -> VisorColors.Emerald
                                    "busy" -> VisorColors.Primary
                                    else -> VisorColors.Offline
                                }
                            )
                    )
                    Spacer(Modifier.width(10.dp))
                    Text(
                        nr.nodeName,
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        color = VisorColors.TextPrimary,
                        modifier = Modifier.weight(1f)
                    )
                    Text(
                        "完成 ${nr.doneCount} · 修Bug ${nr.bugDoneCount}",
                        fontSize = 12.5.sp,
                        color = VisorColors.TextSecondary
                    )
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                OutlinedButton(
                    onClick = onToggleSpeak,
                    modifier = Modifier.weight(1f).height(42.dp),
                    shape = RoundedCornerShape(999.dp)
                ) {
                    Icon(
                        if (isSpeaking) Icons.Default.Stop else Icons.AutoMirrored.Filled.VolumeUp,
                        contentDescription = null,
                        tint = VisorColors.TextPrimary,
                        modifier = Modifier.size(16.dp)
                    )
                    Spacer(Modifier.width(6.dp))
                    Text(if (isSpeaking) "停止播报" else "语音播报", color = VisorColors.TextPrimary, fontSize = 13.sp)
                }
                Button(
                    onClick = onDismiss,
                    modifier = Modifier.weight(1f).height(42.dp),
                    shape = RoundedCornerShape(999.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.InkButtonBg)
                ) {
                    Text("收起", color = VisorColors.InkButtonFg, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                }
            }
            Spacer(Modifier.height(6.dp))
        }
    }
}

@Composable
private fun StatCell(label: String, value: Int, color: Color) {
    Column(horizontalAlignment = Alignment.CenterHorizontally) {
        Text(value.toString(), fontSize = 20.sp, fontWeight = FontWeight.Bold, color = color)
        Spacer(Modifier.height(2.dp))
        Text(label, fontSize = 11.5.sp, color = VisorColors.TextMuted)
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComputerPickerSheet(
    nodes: List<NodeDto>,
    selection: Set<String>,
    project: LocalProjectDto?,
    onSelect: (Set<String>) -> Unit,
    onDismiss: () -> Unit
) {
    val owner = project?.nodeId.orEmpty()
    var chosen by remember(selection, owner) { mutableStateOf(selection) }
    var multi by remember { mutableStateOf(selection.size > 1) }
    val maxHeight = (LocalConfiguration.current.screenHeightDp * 0.80f).dp
    val clearsProject = owner.isNotBlank() && chosen != setOf(owner)
    val invalid = chosen.any { id -> nodes.none { it.id == id } }
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true),
        containerColor = VisorColors.CardBg
    ) {
        Column(Modifier.fillMaxWidth().heightIn(max = maxHeight - 48.dp)
            .navigationBarsPadding().imePadding().padding(horizontal = 20.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text("选择执行电脑", fontSize = 17.sp, fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary, modifier = Modifier.weight(1f))
                Text(if (multi) "改为单选" else "多选", color = VisorColors.Primary,
                    modifier = Modifier.clickable {
                        multi = !multi
                        if (!multi && chosen.size > 1) chosen = emptySet()
                    }.padding(8.dp))
            }
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(6.dp)) {
                ComputerChoice("自动选择", "由主控根据任务选择", chosen.isEmpty()) { chosen = emptySet() }
                nodes.sortedBy { it.status == "offline" }.forEach { node ->
                    val online = when (node.status) {
                        "offline" -> "离线"
                        "busy" -> "忙碌"
                        else -> "在线"
                    }
                    ComputerChoice(node.name.ifBlank { node.id },
                        if (node.id == owner) "$online · ${project?.name}" else online, node.id in chosen) {
                        chosen = when {
                            !multi -> setOf(node.id)
                            node.id in chosen -> chosen - node.id
                            else -> chosen + node.id
                        }
                    }
                }
            }
            if (clearsProject || invalid || chosen.size > 1) {
                Text(when {
                    invalid -> "部分电脑已不可用，请重新选择"
                    clearsProject -> "切换电脑将解除「${project?.name}」的项目限定，保留草稿"
                    else -> "任务将分别发送到 ${chosen.size} 台电脑"
                }, fontSize = 13.sp, color = VisorColors.Amber)
            }
            Button(enabled = !invalid, onClick = { onSelect(chosen); onDismiss() },
                modifier = Modifier.fillMaxWidth().height(44.dp),
                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.InkButtonBg)) {
                Text(if (clearsProject) "切换电脑并解除项目限定" else "完成", color = VisorColors.InkButtonFg)
            }
        }
    }
}

@Composable
private fun ComputerChoice(name: String, note: String, selected: Boolean, onClick: () -> Unit) {
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp))
        .background(if (selected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
        .clickable(onClick = onClick).padding(horizontal = 14.dp, vertical = 14.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(name, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            Text(note, color = VisorColors.TextSecondary, fontSize = 12.sp,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
        }
        if (selected) Icon(Icons.Default.Check, contentDescription = "已选中", tint = VisorColors.Primary)
    }
}
