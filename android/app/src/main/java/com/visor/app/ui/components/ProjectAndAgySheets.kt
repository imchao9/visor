package com.visor.app.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.ArrowDownward
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.FolderOff
import androidx.compose.material.icons.filled.Forum
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.SwapVert
import androidx.compose.material.icons.filled.WarningAmber
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.nestedscroll.NestedScrollConnection
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.AgyConvDetailDto
import com.visor.app.data.AgyConvSummaryDto
import com.visor.app.data.AgyConvTurnDto
import com.visor.app.data.LocalAgentRelationRefDto
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.PendingQuestionAnswerDto
import com.visor.app.data.PendingQuestionDto
import com.visor.app.data.matchesSelection
import com.visor.app.ui.AgySendError
import com.visor.app.ui.theme.VisorColors
import kotlinx.coroutines.launch
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

internal val LocalProjectPickerProjects = staticCompositionLocalOf<List<LocalProjectDto>?> { null }

/**
 * Antigravity-inspired searchable Project Picker bottom sheet.
 * Strictly applies skipPartiallyExpanded = true and navigationBarsPadding().imePadding() per AGENTS.md.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ProjectPickerBottomSheet(
    projects: List<LocalProjectDto>,
    selectedProject: LocalProjectDto?,
    onSelect: (LocalProjectDto?) -> Unit,
    onDismiss: () -> Unit
) {
    val availableProjects = LocalProjectPickerProjects.current ?: projects
    val listState = rememberLazyListState()
    val focusManager = LocalFocusManager.current
    val dismissGuard = rememberSheetDismissGuard(dismissThreshold = 72.dp, scrollCooldownMs = 180L)
    val isAtTop: () -> Boolean = {
        listState.firstVisibleItemIndex == 0 && listState.firstVisibleItemScrollOffset == 0
    }
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { target -> dismissGuard.confirmSheetValueChange(target, isAtTop()) }
    )
    val contentNestedScroll = remember(dismissGuard, focusManager) {
        createSheetContentNestedScrollConnection(dismissGuard, isAtTop, focusManager)
    }
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.84f).dp
    var query by remember { mutableStateOf("") }

    val filtered = remember(availableProjects, query) {
        val q = query.trim().lowercase()
        if (q.isBlank()) availableProjects
        else availableProjects.filter { p ->
            p.name.lowercase().contains(q) || p.path.lowercase().contains(q) || p.nodeName.lowercase().contains(q)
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
                .heightIn(max = maxSheetHeight - 32.dp)
                .navigationBarsPadding()
                .imePadding()
                .observeSheetTouch(dismissGuard, onHandle = false, isAtTop = isAtTop)
                .padding(horizontal = 18.dp, vertical = 4.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "选择执行项目",
                    fontSize = 17.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = "${availableProjects.size} 个项目",
                    fontSize = 12.sp,
                    color = VisorColors.TextMuted
                )
            }
            Spacer(Modifier.height(10.dp))

            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                placeholder = { Text("搜索项目名、路径或节点…", fontSize = 13.sp, color = VisorColors.TextMuted) },
                leadingIcon = {
                    Icon(
                        Icons.Default.Search,
                        contentDescription = null,
                        tint = VisorColors.TextMuted,
                        modifier = Modifier.size(18.dp)
                    )
                },
                trailingIcon = {
                    if (query.isNotEmpty()) {
                        IconButton(onClick = { query = "" }, modifier = Modifier.size(28.dp)) {
                            Icon(Icons.Default.Close, contentDescription = "清空", modifier = Modifier.size(16.dp))
                        }
                    }
                },
                singleLine = true,
                shape = RoundedCornerShape(12.dp),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = VisorColors.Primary,
                    unfocusedBorderColor = VisorColors.CardBorder,
                    focusedContainerColor = VisorColors.SurfaceMuted,
                    unfocusedContainerColor = VisorColors.SurfaceMuted
                ),
                modifier = Modifier.fillMaxWidth()
            )
            Spacer(Modifier.height(10.dp))

            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .nestedScroll(contentNestedScroll),
                verticalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                if (filtered.isEmpty()) {
                    item {
                        Box(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(vertical = 28.dp),
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = if (availableProjects.isEmpty()) "暂未同步到电脑项目，请确保主力 Mac 已在线" else "未找到匹配项目",
                                fontSize = 13.sp,
                                color = VisorColors.TextMuted
                            )
                        }
                    }
                } else {
                    items(filtered, key = { "${it.nodeId.length}:${it.nodeId}${it.path.ifBlank { it.id }}" }) { proj ->
                        val isSelected = proj.matchesSelection(selectedProject)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(if (isSelected) VisorColors.PrimarySoft else Color.Transparent)
                                .clickable {
                                    onSelect(proj)
                                    onDismiss()
                                }
                                .padding(horizontal = 12.dp, vertical = 11.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(10.dp)
                        ) {
                            Icon(
                                imageVector = Icons.Default.Folder,
                                contentDescription = null,
                                tint = if (isSelected) VisorColors.Primary else VisorColors.TextSecondary,
                                modifier = Modifier.size(19.dp)
                            )
                            Column(modifier = Modifier.weight(1f)) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                                ) {
                                    Text(
                                        text = proj.name,
                                        fontSize = 14.sp,
                                        fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
                                        color = if (isSelected) VisorColors.Primary else VisorColors.TextPrimary,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f, fill = false)
                                    )
                                    if (proj.runningCount > 0) {
                                        Row(
                                            modifier = Modifier
                                                .clip(RoundedCornerShape(999.dp))
                                                .background(VisorColors.Primary.copy(alpha = 0.14f))
                                                .padding(horizontal = 6.dp, vertical = 2.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.spacedBy(3.dp)
                                        ) {
                                            Box(
                                                modifier = Modifier
                                                    .size(5.dp)
                                                    .clip(CircleShape)
                                                    .background(VisorColors.Primary)
                                            )
                                            Text(
                                                text = "运行 ${proj.runningCount}",
                                                fontSize = 10.sp,
                                                fontWeight = FontWeight.SemiBold,
                                                color = VisorColors.Primary
                                            )
                                        }
                                    } else if (proj.source == "sandbox") {
                                        Text(
                                            text = "本地目录",
                                            fontSize = 10.sp,
                                            color = VisorColors.TextMuted
                                        )
                                    }
                                }
                                val location = listOf(proj.nodeName, compactHomePath(proj.path))
                                    .filter { it.isNotBlank() }.joinToString(" · ")
                                if (location.isNotBlank()) {
                                    Text(
                                        text = location,
                                        fontSize = 11.sp,
                                        color = VisorColors.TextMuted,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis
                                    )
                                }
                            }
                            if (isSelected) {
                                Icon(
                                    imageVector = Icons.Default.Check,
                                    contentDescription = "已选中",
                                    tint = VisorColors.Primary,
                                    modifier = Modifier.size(18.dp)
                                )
                            }
                        }
                    }
                }
            }

            Spacer(Modifier.height(6.dp))
            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .clickable {
                        onSelect(null)
                        onDismiss()
                    }
                    .padding(horizontal = 12.dp, vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Icon(
                    imageVector = Icons.Default.FolderOff,
                    contentDescription = null,
                    tint = VisorColors.TextMuted,
                    modifier = Modifier.size(18.dp)
                )
                Text(
                    text = "不限定项目（按指令自动匹配）",
                    fontSize = 13.sp,
                    color = if (selectedProject == null) VisorColors.Primary else VisorColors.TextSecondary,
                    fontWeight = if (selectedProject == null) FontWeight.SemiBold else FontWeight.Normal,
                    modifier = Modifier.weight(1f)
                )
                if (selectedProject == null) {
                    Icon(
                        imageVector = Icons.Default.Check,
                        contentDescription = null,
                        tint = VisorColors.Primary,
                        modifier = Modifier.size(17.dp)
                    )
                }
            }
            Spacer(Modifier.height(10.dp))
        }
    }
}

/**
 * Antigravity live conversation detail sheet with 2 switchable views:
 * 1. "IDE 对话" — Real turn-by-turn IDE dialogue (default reverse-chronological: latest first!)
 * 2. "进度总结" — AI-generated executive brief (goal, current progress, blockers & clickable next decisions)
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun AntigravityDetailBottomSheet(
    detail: AgyConvDetailDto,
    nodeId: String = "",
    loading: Boolean,
    loadingSummary: Boolean = false,
    summaryError: String = "",
    optimisticTurns: List<AgyConvTurnDto> = emptyList(),
    draftText: String = "",
    sending: Boolean = false,
    sendError: AgySendError? = null,
    answeringDecision: Boolean = false,
    decisionError: String = "",
    onDraftChange: (String) -> Unit = {},
    onSendMessage: (String) -> Unit = {},
    onSubmitDecision: (List<PendingQuestionAnswerDto>, String) -> Unit = { _, _ -> },
    onRetrySend: () -> Unit = {},
    onClearSendError: () -> Unit = {},
    onRefreshSummary: () -> Unit = {},
    onDismiss: () -> Unit,
    onDispatchInProject: (projectId: String, projectName: String, projectPath: String, prefillPrompt: String) -> Unit,
    onOpenWorkspaceFile: (path: String, nodeId: String) -> Unit = { _, _ -> },
    onOpenRelatedConversation: (nodeId: String, ref: LocalAgentRelationRefDto) -> Unit = { _, _ -> },
    onUpdateStatus: (String) -> Unit = {},
    triageQueue: TriageQueueState = TriageQueueState(),
    triageItems: List<AttentionTriageItem> = emptyList(),
    onTriageStep: (Int) -> Unit = {},
    onExitTriage: () -> Unit = {}
) {
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.86f).dp
    val isRunning = detail.status == "running"
    var viewMode by remember(detail.conversationId) { mutableStateOf("dialogue") } // dialogue | summary
    var newestFirst by remember(detail.conversationId) { mutableStateOf(false) }
    val dialogueListState = rememberLazyListState()
    val summaryListState = rememberLazyListState()
    val scope = rememberCoroutineScope()
    val focusManager = LocalFocusManager.current
    val imeVisible = WindowInsets.isImeVisible

    val dismissGuard = rememberSheetDismissGuard(dismissThreshold = 72.dp, scrollCooldownMs = 180L)
    val isActiveListAtTop: () -> Boolean = {
        val activeState = if (viewMode == "summary") summaryListState else dialogueListState
        activeState.firstVisibleItemIndex == 0 && activeState.firstVisibleItemScrollOffset == 0
    }
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { target -> dismissGuard.confirmSheetValueChange(target, isActiveListAtTop()) }
    )
    val contentNestedScroll = remember(dismissGuard, focusManager, viewMode) {
        createSheetContentNestedScrollConnection(dismissGuard, isActiveListAtTop, focusManager)
    }

    val mergedTurns = remember(detail.turns, optimisticTurns) {
        if (optimisticTurns.isEmpty()) detail.turns
        else detail.turns + optimisticTurns
    }
    val orderedTurns = remember(mergedTurns, newestFirst) {
        if (newestFirst) mergedTurns.asReversed() else mergedTurns
    }

    var didInitialScroll by remember(detail.conversationId) { mutableStateOf(false) }
    var prevOptimisticCount by remember(detail.conversationId) { mutableIntStateOf(optimisticTurns.size) }
    var unreadBelow by remember(detail.conversationId) { mutableStateOf(false) }
    var searchOpen by remember(detail.conversationId) { mutableStateOf(false) }
    var searchQuery by remember(detail.conversationId) { mutableStateOf("") }
    var searchCursor by remember(detail.conversationId) { mutableIntStateOf(0) }
    var outlineOpen by remember(detail.conversationId) { mutableStateOf(false) }
    var restoredHint by remember(detail.conversationId) { mutableStateOf("") }

    val turnIndexOffset = if (detail.pendingQuestions.isNotEmpty()) 1 else 0
    val outlineItems = remember(orderedTurns, turnIndexOffset) {
        var promptNum = 0
        orderedTurns.mapIndexedNotNull { idx, turn ->
            when {
                turn.role == "user" -> {
                    promptNum++
                    ConversationOutlineItem(
                        listIndex = idx + turnIndexOffset,
                        badge = "指令 #$promptNum",
                        preview = turn.text.replace('\n', ' ').trim().ifBlank { "（空指令）" },
                        timeLabel = if (turn.timestamp > 0) formatClockTime(turn.timestamp) else "",
                        isAccent = false
                    )
                }
                turn.hasError || turn.isApproval -> {
                    ConversationOutlineItem(
                        listIndex = idx + turnIndexOffset,
                        badge = if (turn.isApproval) "待确认" else "异常",
                        preview = turn.text.replace('\n', ' ').trim().take(90),
                        timeLabel = if (turn.timestamp > 0) formatClockTime(turn.timestamp) else "",
                        isAccent = true
                    )
                }
                else -> null
            }
        }
    }

    val searchMatches = remember(orderedTurns, searchQuery) {
        val q = searchQuery.trim().lowercase()
        if (q.isEmpty()) emptyList()
        else orderedTurns.indices.filter { idx -> orderedTurns[idx].text.lowercase().contains(q) }
    }

    val isNearLatest by remember(newestFirst, orderedTurns.size) {
        derivedStateOf {
            if (orderedTurns.isEmpty()) true
            else if (newestFirst) {
                dialogueListState.firstVisibleItemIndex <= 1
            } else {
                val lastVisible = dialogueListState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0
                lastVisible >= (orderedTurns.lastIndex - 1).coerceAtLeast(0)
            }
        }
    }

    LaunchedEffect(isNearLatest) {
        if (isNearLatest) unreadBelow = false
    }

    LaunchedEffect(dialogueListState.firstVisibleItemIndex, orderedTurns.size, newestFirst) {
        if (didInitialScroll && orderedTurns.size >= 12 && detail.conversationId.isNotBlank()) {
            val nearLatest = if (newestFirst) dialogueListState.firstVisibleItemIndex <= 1 else {
                val lastVis = dialogueListState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0
                lastVis >= (orderedTurns.lastIndex - 1).coerceAtLeast(0)
            }
            val anchorIdx = dialogueListState.firstVisibleItemIndex.coerceIn(0, orderedTurns.lastIndex.coerceAtLeast(0))
            AgyReadingPosMemory.save(detail.conversationId, anchorIdx, nearLatest)
        }
    }

    LaunchedEffect(orderedTurns.size, optimisticTurns.size, newestFirst, viewMode, imeVisible) {
        if (viewMode == "dialogue" && orderedTurns.isNotEmpty()) {
            val targetIdx = if (newestFirst) 0 else orderedTurns.lastIndex
            val userJustSent = optimisticTurns.size > prevOptimisticCount
            prevOptimisticCount = optimisticTurns.size
            if (!didInitialScroll) {
                didInitialScroll = true
                if (detail.pendingQuestions.isNotEmpty()) {
                    dialogueListState.scrollToItem(0)
                } else {
                    val saved = AgyReadingPosMemory.get(detail.conversationId)
                    if (saved != null && !saved.atLatest && orderedTurns.size >= 12 && saved.index in 1 until orderedTurns.lastIndex) {
                        dialogueListState.scrollToItem(saved.index)
                        restoredHint = "已恢复上次阅读位置（第 ${saved.index + 1}/${orderedTurns.size} 轮）"
                    } else {
                        dialogueListState.scrollToItem(targetIdx)
                    }
                }
            } else if (userJustSent || imeVisible || isNearLatest) {
                dialogueListState.animateScrollToItem(targetIdx)
                unreadBelow = false
            } else {
                unreadBelow = true
            }
        }
    }

    LaunchedEffect(newestFirst) {
        if (didInitialScroll && viewMode == "dialogue" && orderedTurns.isNotEmpty()) {
            val targetIdx = if (newestFirst) 0 else orderedTurns.lastIndex
            dialogueListState.scrollToItem(targetIdx)
            unreadBelow = false
        }
    }

    val submitReply = {
        val text = draftText.trim()
        if (text.isNotEmpty() && !sending) {
            viewMode = "dialogue"
            onSendMessage(text)
        }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = VisorColors.CardBg,
        dragHandle = { GuardedSheetDragHandle(dismissGuard, isActiveListAtTop) }
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .navigationBarsPadding()
                .imePadding()
                .observeSheetTouch(dismissGuard, onHandle = false, isAtTop = isActiveListAtTop)
        ) {
            if (triageQueue.active) {
                TriageQueueBar(
                    queue = triageQueue,
                    liveItems = triageItems,
                    onStep = onTriageStep,
                    onExit = onExitTriage
                )
            }
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .padding(horizontal = 18.dp, vertical = 4.dp)
            ) {
                // Header: Live Status + Project + Step Count + New Task shortcut + explicit Close
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    if (isRunning) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(11.dp),
                            strokeWidth = 1.8.dp,
                            color = VisorColors.Primary
                        )
                    } else {
                        Box(
                            modifier = Modifier
                                .size(8.dp)
                                .clip(CircleShape)
                                .background(VisorColors.Emerald)
                        )
                    }
                    val agentLabel = resolveAgentDisplayLabel(detail.agent, detail.conversationId)
                    val manualSt = detail.manualStatus.trim().lowercase()
                    var statusMenuOpen by remember(detail.conversationId) { mutableStateOf(false) }
                    val statusLabel = when (manualSt) {
                        "done" -> "已完成"
                        "attention" -> "待处理"
                        "archived" -> "已归档"
                        else -> if (isRunning) "实时传输中" else "空闲"
                    }
                    val statusColor = when (manualSt) {
                        "done" -> VisorColors.Emerald
                        "attention" -> VisorColors.Amber
                        "archived" -> VisorColors.TextMuted
                        else -> if (isRunning) VisorColors.Primary else VisorColors.TextSecondary
                    }
                    val statusBg = when (manualSt) {
                        "done" -> VisorColors.EmeraldSoft
                        "attention" -> VisorColors.AmberSoft
                        "archived" -> VisorColors.SurfaceMuted
                        else -> if (isRunning) VisorColors.PrimarySoft else VisorColors.SurfaceMuted
                    }
                    Box {
                        Row(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(statusBg)
                                .clickable { statusMenuOpen = true }
                                .padding(horizontal = 8.dp, vertical = 3.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(3.dp)
                        ) {
                            Text(
                                text = "$agentLabel · $statusLabel",
                                fontSize = 11.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = statusColor,
                                maxLines = 1
                            )
                            Icon(
                                imageVector = Icons.Default.KeyboardArrowDown,
                                contentDescription = "修改会话状态",
                                tint = statusColor,
                                modifier = Modifier.size(13.dp)
                            )
                        }
                        DropdownMenu(
                            expanded = statusMenuOpen,
                            onDismissRequest = { statusMenuOpen = false }
                        ) {
                            val opts = listOf(
                                "auto" to (if (isRunning) "自动跟随（实时执行中）" else "自动跟随（空闲/可继续）"),
                                "done" to "标记为「已完成」",
                                "attention" to "标记为「待处理」",
                                "archived" to "归档隐藏"
                            )
                            opts.forEach { (key, label) ->
                                val selected = (key == "auto" && manualSt.isBlank()) || key == manualSt
                                DropdownMenuItem(
                                    text = {
                                        Text(
                                            text = if (selected) "✓ $label" else label,
                                            fontSize = 13.sp,
                                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                            color = if (selected) VisorColors.Primary else VisorColors.TextPrimary
                                        )
                                    },
                                    onClick = {
                                        statusMenuOpen = false
                                        onUpdateStatus(key)
                                    }
                                )
                            }
                        }
                    }
                    if (!isRunning && manualSt != "done") {
                        Text(
                            text = "✓ 完成",
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.Emerald,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.EmeraldSoft)
                                .clickable { onUpdateStatus("done") }
                                .padding(horizontal = 7.dp, vertical = 3.dp)
                        )
                    }
                    if (detail.project.isNotBlank()) {
                        Text(
                            text = "· ${detail.project}",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.TextPrimary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f)
                        )
                    } else {
                        Spacer(Modifier.weight(1f))
                    }
                    if (detail.stepCount > 0) {
                        Text(
                            text = "${detail.stepCount} 步",
                            fontSize = 11.sp,
                            color = VisorColors.TextMuted
                        )
                    }
                    if (detail.projectPath.isNotBlank() || detail.project.isNotBlank()) {
                        Text(
                            text = "新任务",
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.Primary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.PrimarySoft)
                                .clickable {
                                    dismissGuard.requestExplicitDismiss()
                                    onDispatchInProject(detail.projectId, detail.project, detail.projectPath, "")
                                    onDismiss()
                                }
                                .padding(horizontal = 9.dp, vertical = 3.dp)
                        )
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
                            contentDescription = "关闭对话",
                            tint = VisorColors.TextMuted,
                            modifier = Modifier.size(18.dp)
                        )
                    }
                }

                val display = remember(detail.conversationId, detail.title, detail.cleanTitle, detail.rawTitle, detail.project, detail.projectPath) {
                    TaskDisplayFormat.formatAgyDetail(detail)
                }
                Spacer(Modifier.height(6.dp))
                Text(
                    text = display.title.ifBlank { "未命名会话" },
                    fontSize = 16.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
                if (display.projectName.isNotBlank() || display.projectPath.isNotBlank()) {
                    Spacer(Modifier.height(5.dp))
                    ProjectTagBadge(
                        projectName = display.projectName,
                        projectPath = display.projectPath
                    )
                }

                // Minimal parent breadcrumb / collapsible delegated subtasks strip
                if (detail.parent != null || detail.children.isNotEmpty()) {
                    Spacer(Modifier.height(8.dp))
                    AgyDetailRelationStrip(
                        convId = detail.conversationId,
                        parent = detail.parent,
                        children = detail.children,
                        onOpenRelated = { ref -> onOpenRelatedConversation(nodeId, ref) }
                    )
                }

                Spacer(Modifier.height(10.dp))

                // 2-Mode Segmented Control: IDE 对话 vs 进度与决策总结
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(VisorColors.SurfaceMuted)
                        .padding(3.dp),
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    AgyModeSegment(
                        label = "IDE 对话",
                        icon = Icons.Default.Forum,
                        selected = viewMode == "dialogue",
                        badge = if (mergedTurns.isNotEmpty()) "${mergedTurns.size}" else "",
                        modifier = Modifier.weight(1f),
                        onClick = { viewMode = "dialogue" }
                    )
                    AgyModeSegment(
                        label = "进度与决策",
                        icon = Icons.Default.AutoAwesome,
                        selected = viewMode == "summary",
                        badge = if (loadingSummary) "…" else if (detail.summary != null) "已总结" else "",
                        modifier = Modifier.weight(1f),
                        onClick = {
                            viewMode = "summary"
                            if (detail.summary == null && !loadingSummary) {
                                onRefreshSummary()
                            }
                        }
                    )
                }

                Spacer(Modifier.height(10.dp))

                if (viewMode == "dialogue") {
                    when {
                        loading && mergedTurns.isEmpty() -> {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .height(200.dp),
                                contentAlignment = Alignment.Center
                            ) {
                                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(24.dp),
                                        strokeWidth = 2.2.dp,
                                        color = VisorColors.Primary
                                    )
                                    Spacer(Modifier.height(8.dp))
                                    Text("正在从主力 Mac 读取 IDE 对话记录…", fontSize = 12.sp, color = VisorColors.TextMuted)
                                }
                            }
                        }

                        detail.error.isNotBlank() && mergedTurns.isEmpty() -> {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 24.dp),
                                contentAlignment = Alignment.Center
                            ) {
                                Text("未能读取对话详情：${detail.error}", fontSize = 13.sp, color = VisorColors.Coral)
                            }
                        }

                        mergedTurns.isEmpty() -> {
                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 24.dp),
                                contentAlignment = Alignment.Center
                            ) {
                                Text("该会话暂无历史轮次，可在下方直接发送消息继续对话", fontSize = 13.sp, color = VisorColors.TextMuted)
                            }
                        }

                        else -> {
                            // Chronological / Reverse-Chronological Order Toggle Bar
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(bottom = 6.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                val shownTotal = maxOf(detail.totalTurns, mergedTurns.size)
                                val totalLabel = if (shownTotal > mergedTurns.size)
                                    "最近 ${mergedTurns.size} 轮 · 共 $shownTotal 轮"
                                else
                                    "共 ${mergedTurns.size} 轮对话"
                                Text(
                                    text = totalLabel,
                                    fontSize = 11.5.sp,
                                    color = VisorColors.TextMuted,
                                    modifier = Modifier.weight(1f)
                                )
                                Row(
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(VisorColors.SurfaceMuted)
                                        .clickable { newestFirst = !newestFirst }
                                        .padding(horizontal = 9.dp, vertical = 4.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(3.dp)
                                ) {
                                    Icon(
                                        imageVector = Icons.Default.SwapVert,
                                        contentDescription = "切换顺序",
                                        tint = VisorColors.Primary,
                                        modifier = Modifier.size(13.dp)
                                    )
                                    Text(
                                        text = if (newestFirst) "最新在前" else "时间正序",
                                        fontSize = 11.sp,
                                        fontWeight = FontWeight.Medium,
                                        color = VisorColors.Primary
                                    )
                                }
                            }

                            // Quick Jump & Keyword Search Bar for Long Sessions
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .horizontalScroll(rememberScrollState())
                                    .padding(bottom = 6.dp),
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                if (outlineItems.isNotEmpty()) {
                                    AgyNavChip("目录(${outlineItems.size})", accent = true) {
                                        outlineOpen = true
                                    }
                                }
                                AgyNavChip("最早") {
                                    scope.launch {
                                        val idx = if (newestFirst) orderedTurns.lastIndex else 0
                                        if (idx >= 0) dialogueListState.animateScrollToItem(idx + turnIndexOffset)
                                    }
                                }
                                AgyNavChip("上条指令") {
                                    scope.launch {
                                        val cur = (dialogueListState.firstVisibleItemIndex - turnIndexOffset).coerceIn(0, orderedTurns.lastIndex.coerceAtLeast(0))
                                        val target = if (newestFirst) {
                                            ((cur + 1)..orderedTurns.lastIndex).firstOrNull { orderedTurns[it].role == "user" }
                                                ?: orderedTurns.indices.firstOrNull { orderedTurns[it].role == "user" }
                                        } else {
                                            (cur - 1 downTo 0).firstOrNull { orderedTurns[it].role == "user" }
                                                ?: orderedTurns.indices.lastOrNull { orderedTurns[it].role == "user" }
                                        }
                                        if (target != null) dialogueListState.animateScrollToItem(target + turnIndexOffset)
                                    }
                                }
                                AgyNavChip("下条指令") {
                                    scope.launch {
                                        val cur = (dialogueListState.firstVisibleItemIndex - turnIndexOffset).coerceIn(0, orderedTurns.lastIndex.coerceAtLeast(0))
                                        val target = if (newestFirst) {
                                            (cur - 1 downTo 0).firstOrNull { orderedTurns[it].role == "user" }
                                                ?: orderedTurns.indices.lastOrNull { orderedTurns[it].role == "user" }
                                        } else {
                                            ((cur + 1)..orderedTurns.lastIndex).firstOrNull { orderedTurns[it].role == "user" }
                                                ?: orderedTurns.indices.firstOrNull { orderedTurns[it].role == "user" }
                                        }
                                        if (target != null) dialogueListState.animateScrollToItem(target + turnIndexOffset)
                                    }
                                }
                                val hasErr = orderedTurns.any { it.hasError || it.isApproval }
                                if (hasErr) {
                                    AgyNavChip("下个报错", accent = true) {
                                        scope.launch {
                                            val cur = (dialogueListState.firstVisibleItemIndex - turnIndexOffset).coerceIn(0, orderedTurns.lastIndex.coerceAtLeast(0))
                                            val target = ((cur + 1)..orderedTurns.lastIndex).firstOrNull { orderedTurns[it].hasError || orderedTurns[it].isApproval }
                                                ?: orderedTurns.indices.firstOrNull { orderedTurns[it].hasError || orderedTurns[it].isApproval }
                                            if (target != null) dialogueListState.animateScrollToItem(target + turnIndexOffset)
                                        }
                                    }
                                }
                                AgyNavChip("最新") {
                                    scope.launch {
                                        val idx = if (newestFirst) 0 else orderedTurns.lastIndex
                                        if (idx >= 0) dialogueListState.animateScrollToItem(idx + turnIndexOffset)
                                        unreadBelow = false
                                    }
                                }
                                AgyNavChip(if (searchOpen) "收起搜索" else "搜索") {
                                    searchOpen = !searchOpen
                                    if (!searchOpen) searchQuery = ""
                                }
                            }
                            if (searchOpen) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(bottom = 6.dp)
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
                                        textStyle = androidx.compose.ui.text.TextStyle(fontSize = 12.5.sp, color = VisorColors.TextPrimary),
                                        modifier = Modifier.weight(1f),
                                        decorationBox = { inner ->
                                            if (searchQuery.isEmpty()) {
                                                Text("输入关键词搜索会话…", fontSize = 12.sp, color = VisorColors.TextMuted)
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
                                        AgyNavChip("↑") {
                                            if (searchMatches.isNotEmpty()) {
                                                searchCursor = (searchCursor - 1 + searchMatches.size) % searchMatches.size
                                                scope.launch { dialogueListState.animateScrollToItem(searchMatches[searchCursor] + turnIndexOffset) }
                                            }
                                        }
                                        AgyNavChip("↓") {
                                            if (searchMatches.isNotEmpty()) {
                                                searchCursor = (searchCursor + 1) % searchMatches.size
                                                scope.launch { dialogueListState.animateScrollToItem(searchMatches[searchCursor] + turnIndexOffset) }
                                            }
                                        }
                                    }
                                }
                            }
                            if (restoredHint.isNotBlank()) {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(bottom = 6.dp)
                                        .clip(RoundedCornerShape(8.dp))
                                        .background(VisorColors.PrimarySoft)
                                        .padding(horizontal = 10.dp, vertical = 5.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Text(restoredHint, fontSize = 11.sp, color = VisorColors.Primary, modifier = Modifier.weight(1f))
                                    Text(
                                        "回最新",
                                        fontSize = 11.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = VisorColors.Primary,
                                        modifier = Modifier.clickable {
                                            restoredHint = ""
                                            scope.launch {
                                                val idx = if (newestFirst) 0 else orderedTurns.lastIndex
                                                if (idx >= 0) dialogueListState.animateScrollToItem(idx)
                                            }
                                        }
                                    )
                                }
                            }

                            Box(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .weight(1f, fill = false)
                            ) {
                                LazyColumn(
                                    state = dialogueListState,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .nestedScroll(contentNestedScroll),
                                    verticalArrangement = Arrangement.spacedBy(8.dp),
                                    contentPadding = PaddingValues(bottom = 12.dp)
                                ) {
                                    if (detail.pendingQuestions.isNotEmpty()) {
                                        item(key = "pending_decision_card") {
                                            AgyPendingDecisionCard(
                                                convId = detail.conversationId,
                                                questions = detail.pendingQuestions,
                                                submitting = answeringDecision,
                                                errorText = decisionError,
                                                onSubmit = onSubmitDecision,
                                                onFallbackSendText = onSendMessage
                                            )
                                        }
                                    }
                                    items(
                                        count = orderedTurns.size,
                                        key = { idx ->
                                            val t = orderedTurns[idx]
                                            "${t.role}_${t.stepIndex}_${t.timestamp}_${t.text.length}_$idx"
                                        }
                                    ) { idx ->
                                        val turn = orderedTurns[idx]
                                        val isLiveTop = isRunning && turn.role != "user" &&
                                            ((newestFirst && idx == 0) || (!newestFirst && idx == orderedTurns.lastIndex))
                                        AgyIdeTurnCard(
                                            turn = turn,
                                            agentLabel = resolveAgentDisplayLabel(detail.agent, detail.conversationId),
                                            isLiveActive = isLiveTop,
                                            onOpenFileLink = if (nodeId.isNotBlank()) {
                                                { filePath -> onOpenWorkspaceFile(filePath, nodeId) }
                                            } else null
                                        )
                                    }
                                }

                                if (!isNearLatest) {
                                    Row(
                                        modifier = Modifier
                                            .align(Alignment.BottomCenter)
                                            .padding(bottom = 8.dp)
                                            .clip(RoundedCornerShape(999.dp))
                                            .background(VisorColors.CardBg)
                                            .border(0.8.dp, VisorColors.Primary.copy(alpha = 0.45f), RoundedCornerShape(999.dp))
                                            .clickable {
                                                scope.launch {
                                                    val targetIdx = if (newestFirst) 0 else orderedTurns.lastIndex
                                                    if (targetIdx >= 0) dialogueListState.animateScrollToItem(targetIdx)
                                                    unreadBelow = false
                                                }
                                            }
                                            .padding(horizontal = 12.dp, vertical = 5.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(4.dp)
                                    ) {
                                        Icon(
                                            imageVector = if (newestFirst) Icons.Default.ArrowUpward else Icons.Default.ArrowDownward,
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
                                    listState = dialogueListState,
                                    totalItems = orderedTurns.size,
                                    itemIndexOffset = turnIndexOffset,
                                    minItemsToShow = 6,
                                    labelForIndex = { idx ->
                                        val turn = orderedTurns.getOrNull(idx)
                                        val roleTag = if (turn?.role == "user") "我" else resolveAgentDisplayLabel(detail.agent, detail.conversationId)
                                        val header = "第 ${idx + 1}/${orderedTurns.size} 轮 · $roleTag"
                                        val snippet = turn?.text.orEmpty().replace('\n', ' ').trim().take(48)
                                        header to snippet
                                    }
                                )
                            }
                        }
                    }
                } else {
                    // Mode 2: Executive Progress & Next-Decision Summary
                    AgySummaryModeView(
                        summary = detail.summary,
                        loading = loading || loadingSummary,
                        error = summaryError,
                        listState = summaryListState,
                        nestedScrollConnection = contentNestedScroll,
                        onRefresh = onRefreshSummary,
                        onPickDecision = { decisionText ->
                            onDraftChange(decisionText)
                            viewMode = "dialogue"
                        },
                        modifier = Modifier.weight(1f, fill = false)
                    )
                }
            }

            // Docked Direct Multi-Turn Reply Composer (always enabled regardless of idle/running status)
            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.7.dp)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.NavBg)
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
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
                                text = "继续在该会话中发消息…",
                                fontSize = 14.sp,
                                color = VisorColors.TextMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                        BasicTextField(
                            value = draftText,
                            onValueChange = onDraftChange,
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
                            keyboardActions = KeyboardActions(onSend = { submitReply() })
                        )
                    }
                    val canSend = draftText.isNotBlank() && !sending
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(if (canSend) VisorColors.Primary else VisorColors.SurfaceMuted)
                            .clickable(enabled = canSend) { submitReply() },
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

    if (outlineOpen) {
        ConversationOutlineBottomSheet(
            title = "会话提问目录",
            items = outlineItems,
            currentListIndex = dialogueListState.firstVisibleItemIndex,
            onSelect = { targetIndex ->
                scope.launch { dialogueListState.animateScrollToItem(targetIndex) }
            },
            onDismiss = { outlineOpen = false }
        )
    }
}

@Composable
private fun AgyModeSegment(
    label: String,
    icon: androidx.compose.ui.graphics.vector.ImageVector,
    selected: Boolean,
    badge: String,
    modifier: Modifier = Modifier,
    onClick: () -> Unit
) {
    Row(
        modifier = modifier
            .clip(RoundedCornerShape(9.dp))
            .background(if (selected) VisorColors.CardBg else Color.Transparent)
            .then(
                if (selected) Modifier.border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(9.dp))
                else Modifier
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.Center
    ) {
        Icon(
            imageVector = icon,
            contentDescription = null,
            tint = if (selected) VisorColors.Primary else VisorColors.TextMuted,
            modifier = Modifier.size(15.dp)
        )
        Spacer(Modifier.width(5.dp))
        Text(
            text = label,
            fontSize = 13.sp,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
            color = if (selected) VisorColors.TextPrimary else VisorColors.TextSecondary
        )
        if (badge.isNotBlank()) {
            Spacer(Modifier.width(5.dp))
            Text(
                text = badge,
                fontSize = 10.sp,
                fontWeight = FontWeight.Medium,
                color = if (selected) VisorColors.Primary else VisorColors.TextMuted,
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(if (selected) VisorColors.PrimarySoft else VisorColors.CardBg.copy(alpha = 0.65f))
                    .padding(horizontal = 5.dp, vertical = 1.dp)
            )
        }
    }
}

internal fun resolveAgentDisplayLabel(agent: String, convId: String = ""): String {
    val norm = agent.trim().lowercase()
    return when {
        norm == "codex" || convId.startsWith("codex_") || convId.startsWith("cli_codex_") -> "Codex"
        norm == "claude" || convId.startsWith("claude_") || convId.startsWith("cli_claude_") -> "Claude Code"
        norm == "muse" || convId.startsWith("muse_") || convId.startsWith("cli_muse_") -> "Muse Code"
        norm == "omp" || convId.startsWith("omp_") || convId.startsWith("cli_omp_") -> "OMP"
        norm == "antigravity" || norm.isBlank() -> "Antigravity"
        else -> agent.replaceFirstChar { it.uppercase() }
    }
}

@Composable
private fun AgyIdeTurnCard(
    turn: AgyConvTurnDto,
    agentLabel: String = "Antigravity",
    isLiveActive: Boolean = false,
    onOpenFileLink: ((String) -> Unit)? = null
) {
    val isUser = turn.role == "user"
    val metaText = remember(turn.stepIndex, turn.timestamp) {
        buildList {
            if (turn.timestamp > 0) add(formatClockTime(turn.timestamp))
            if (turn.stepIndex > 0) add("#${turn.stepIndex}")
        }.joinToString(" · ")
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(
                when {
                    isUser -> VisorColors.PrimarySoft
                    isLiveActive -> VisorColors.PrimarySoft.copy(alpha = 0.45f)
                    else -> VisorColors.CanvasBg
                }
            )
            .border(
                if (isLiveActive) 1.dp else 0.7.dp,
                when {
                    isLiveActive -> VisorColors.Primary.copy(alpha = 0.65f)
                    isUser -> VisorColors.Primary.copy(alpha = 0.28f)
                    else -> VisorColors.CardBorder
                },
                RoundedCornerShape(12.dp)
            )
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically
        ) {
            if (isLiveActive) {
                CircularProgressIndicator(
                    modifier = Modifier.size(10.dp),
                    strokeWidth = 1.6.dp,
                    color = VisorColors.Primary
                )
            } else {
                Box(
                    modifier = Modifier
                        .size(6.dp)
                        .clip(CircleShape)
                        .background(if (isUser) VisorColors.Primary else VisorColors.Emerald)
                )
            }
            Spacer(Modifier.width(6.dp))
            Text(
                text = when {
                    isUser -> "你"
                    isLiveActive -> "$agentLabel · 实时执行中"
                    else -> agentLabel
                },
                fontSize = 11.5.sp,
                fontWeight = FontWeight.SemiBold,
                color = if (isUser || isLiveActive) VisorColors.Primary else VisorColors.TextSecondary,
                modifier = Modifier.weight(1f)
            )
            if (metaText.isNotBlank()) {
                Text(
                    text = metaText,
                    fontSize = 10.5.sp,
                    color = VisorColors.TextMuted
                )
            }
        }

        // Compact IDE-style tool call badges (e.g. 运行命令 ×5 · 查看文件 ×2)
        if (!isUser && turn.tools.isNotEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(5.dp)
            ) {
                turn.tools.forEach { toolBadge ->
                    Text(
                        text = toolBadge,
                        fontSize = 10.5.sp,
                        color = VisorColors.TextSecondary,
                        modifier = Modifier
                            .clip(RoundedCornerShape(6.dp))
                            .background(VisorColors.CardBg)
                            .border(0.5.dp, VisorColors.CardBorder, RoundedCornerShape(6.dp))
                            .padding(horizontal = 6.dp, vertical = 2.dp)
                    )
                }
            }
        }

        VisorMarkdown(
            markdown = turn.text,
            density = MarkdownDensity.COMPACT,
            isStreaming = isLiveActive,
            selectable = true,
            onFileLinkClick = onOpenFileLink
        )
    }
}

@Composable
private fun AgySummaryModeView(
    summary: AgyConvSummaryDto?,
    loading: Boolean,
    error: String,
    listState: LazyListState = rememberLazyListState(),
    nestedScrollConnection: NestedScrollConnection? = null,
    onRefresh: () -> Unit,
    onPickDecision: (String) -> Unit,
    modifier: Modifier = Modifier
) {
    Column(modifier = modifier.fillMaxWidth()) {
    when {
        loading && summary == null -> {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(220.dp),
                contentAlignment = Alignment.Center
            ) {
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(24.dp),
                        strokeWidth = 2.2.dp,
                        color = VisorColors.Primary
                    )
                    Spacer(Modifier.height(10.dp))
                    Text("AI 正在梳理整场会话进展与下一步决策…", fontSize = 12.5.sp, color = VisorColors.TextMuted)
                }
            }
        }

        summary == null -> {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = 28.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Text(
                    text = if (error.isNotBlank()) "生成总结失败：$error" else "暂未生成会话总结",
                    fontSize = 13.sp,
                    color = if (error.isNotBlank()) VisorColors.Coral else VisorColors.TextMuted
                )
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.PrimarySoft)
                        .clickable(onClick = onRefresh)
                        .padding(horizontal = 14.dp, vertical = 7.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp)
                ) {
                    Icon(Icons.Default.Refresh, contentDescription = null, tint = VisorColors.Primary, modifier = Modifier.size(14.dp))
                    Text("立即生成总结", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Primary)
                }
            }
        }

        else -> {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                val basis = buildList {
                    if (summary.basedOnSteps > 0) add("基于第 ${summary.basedOnSteps} 步")
                    if (summary.generatedAt > 0) add(formatClockTime(summary.generatedAt))
                }.joinToString(" · ")
                Text(
                    text = if (basis.isNotBlank()) "AI 会话简报 · $basis" else "AI 会话简报",
                    fontSize = 11.5.sp,
                    color = VisorColors.TextMuted,
                    modifier = Modifier.weight(1f)
                )
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.SurfaceMuted)
                        .clickable(enabled = !loading, onClick = onRefresh)
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    if (loading) {
                        CircularProgressIndicator(modifier = Modifier.size(11.dp), strokeWidth = 1.6.dp, color = VisorColors.Primary)
                    } else {
                        Icon(Icons.Default.Refresh, contentDescription = "重新总结", tint = VisorColors.Primary, modifier = Modifier.size(13.dp))
                    }
                    Text(
                        text = if (loading) "刷新中…" else "重新总结",
                        fontSize = 11.sp,
                        fontWeight = FontWeight.Medium,
                        color = VisorColors.Primary
                    )
                }
            }

            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .then(
                        if (nestedScrollConnection != null) Modifier.nestedScroll(nestedScrollConnection)
                        else Modifier
                    ),
                verticalArrangement = Arrangement.spacedBy(10.dp),
                contentPadding = PaddingValues(bottom = 8.dp)
            ) {
                // 1. 会话目标
                if (summary.goal.isNotBlank()) {
                    item(key = "sum_goal") {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(VisorColors.CanvasBg)
                                .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(12.dp))
                                .padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(5.dp)
                        ) {
                            Text("会话目标", fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextMuted)
                            VisorMarkdown(
                                markdown = summary.goal,
                                density = MarkdownDensity.COMPACT,
                                selectable = true
                            )
                        }
                    }
                }

                // 2. 当前进度
                if (summary.currentStatus.isNotBlank()) {
                    item(key = "sum_status") {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(VisorColors.PrimarySoft)
                                .border(0.7.dp, VisorColors.Primary.copy(alpha = 0.3f), RoundedCornerShape(12.dp))
                                .padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(5.dp)
                        ) {
                            Text("当前进度", fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Primary)
                            VisorMarkdown(
                                markdown = summary.currentStatus,
                                density = MarkdownDensity.COMPACT,
                                selectable = true
                            )
                        }
                    }
                }

                // 3. 已完成进展
                if (summary.completed.isNotEmpty()) {
                    item(key = "sum_completed") {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(VisorColors.CanvasBg)
                                .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(12.dp))
                                .padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Text("已完成里程碑", fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Emerald)
                            summary.completed.forEach { itemText ->
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(7.dp),
                                    verticalAlignment = Alignment.Top
                                ) {
                                    Icon(
                                        imageVector = Icons.Default.CheckCircle,
                                        contentDescription = null,
                                        tint = VisorColors.Emerald,
                                        modifier = Modifier.padding(top = 3.dp).size(14.dp)
                                    )
                                    VisorMarkdown(
                                        markdown = itemText,
                                        density = MarkdownDensity.COMPACT,
                                        modifier = Modifier.weight(1f)
                                    )
                                }
                            }
                        }
                    }
                }

                // 4. 卡点与待配合
                if (summary.blockers.isNotEmpty()) {
                    item(key = "sum_blockers") {
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(VisorColors.AmberSoft)
                                .border(0.6.dp, VisorColors.Amber.copy(alpha = 0.35f), RoundedCornerShape(12.dp))
                                .padding(12.dp),
                            verticalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Text("当前卡点 / 待确认", fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Amber)
                            summary.blockers.forEach { blk ->
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(7.dp),
                                    verticalAlignment = Alignment.Top
                                ) {
                                    Icon(
                                        imageVector = Icons.Default.WarningAmber,
                                        contentDescription = null,
                                        tint = VisorColors.Amber,
                                        modifier = Modifier.padding(top = 3.dp).size(14.dp)
                                    )
                                    VisorMarkdown(
                                        markdown = blk,
                                        density = MarkdownDensity.COMPACT,
                                        modifier = Modifier.weight(1f)
                                    )
                                }
                            }
                        }
                    }
                }

                // 5. 下一步决策建议 (1-tap prefill into composer!)
                if (summary.nextDecisions.isNotEmpty()) {
                    item(key = "sum_decisions") {
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Text(
                                text = "下一步决策（点击可填入指令框）",
                                fontSize = 11.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.TextSecondary,
                                modifier = Modifier.padding(start = 2.dp)
                            )
                            summary.nextDecisions.forEach { dec ->
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(VisorColors.CardBg)
                                        .border(0.8.dp, VisorColors.Primary.copy(alpha = 0.35f), RoundedCornerShape(12.dp))
                                        .clickable { onPickDecision(dec) }
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    VisorInlineMarkdownText(
                                        text = dec,
                                        fontSize = 13.sp,
                                        lineHeight = 18.5.sp,
                                        fontWeight = FontWeight.Medium,
                                        color = VisorColors.TextPrimary,
                                        modifier = Modifier.weight(1f)
                                    )
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
                                        contentDescription = "采用",
                                        tint = VisorColors.Primary,
                                        modifier = Modifier.size(18.dp)
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }
    }
    }
}

private fun formatClockTime(epochSec: Long): String {
    return runCatching {
        SimpleDateFormat("HH:mm", Locale.getDefault()).format(Date(epochSec * 1000L))
    }.getOrDefault("")
}

fun compactHomePath(path: String): String {
    val clean = path.trim()
    val idx = clean.indexOf("/Users/")
    if (idx == 0) {
        val parts = clean.split("/")
        if (parts.size > 3) {
            return "~/" + parts.drop(3).joinToString("/")
        }
    }
    return clean
}

private data class AgyReadingPos(val index: Int, val atLatest: Boolean)

private object AgyReadingPosMemory {
    private val map = LinkedHashMap<String, AgyReadingPos>(32, 0.75f, true)

    @Synchronized
    fun save(convId: String, index: Int, atLatest: Boolean) {
        if (convId.isBlank()) return
        map[convId] = AgyReadingPos(index, atLatest)
        if (map.size > 40) {
            val it = map.entries.iterator()
            if (it.hasNext()) {
                it.next()
                it.remove()
            }
        }
    }

    @Synchronized
    fun get(convId: String): AgyReadingPos? = map[convId]
}

@Composable
private fun AgyNavChip(
    label: String,
    accent: Boolean = false,
    onClick: () -> Unit
) {
    Text(
        text = label,
        fontSize = 11.sp,
        fontWeight = FontWeight.Medium,
        color = if (accent) VisorColors.Coral else VisorColors.TextSecondary,
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(if (accent) VisorColors.CoralSoft else VisorColors.SurfaceMuted)
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 4.dp)
    )
}

@Composable
private fun AgyPendingDecisionCard(
    convId: String,
    questions: List<PendingQuestionDto>,
    submitting: Boolean,
    errorText: String,
    onSubmit: (List<PendingQuestionAnswerDto>, String) -> Unit,
    onFallbackSendText: (String) -> Unit
) {
    val qKey = remember(convId, questions) {
        convId + ":" + questions.joinToString("|") { it.question + ":" + it.options.size }
    }
    var selectedMap by remember(qKey) { mutableStateOf<Map<Int, Set<Int>>>(emptyMap()) }
    var otherMap by remember(qKey) { mutableStateOf<Map<Int, String>>(emptyMap()) }
    var skippedSet by remember(qKey) { mutableStateOf<Set<Int>>(emptySet()) }
    var collapsed by remember(qKey) { mutableStateOf(false) }
    var localHint by remember(qKey) { mutableStateOf("") }

    fun stripRecLabel(opt: String): Pair<Boolean, String> {
        val trimmed = opt.trim()
        val isRec = trimmed.startsWith("(Recommended)", ignoreCase = true) ||
            trimmed.startsWith("（Recommended）", ignoreCase = true) ||
            trimmed.contains("(Recommended)", ignoreCase = true) ||
            trimmed.contains("（推荐）") || trimmed.contains("(推荐)")
        val clean = trimmed
            .replace(Regex("^\\(recommended\\)\\s*", RegexOption.IGNORE_CASE), "")
            .replace(Regex("^（recommended）\\s*", RegexOption.IGNORE_CASE), "")
            .trim()
            .ifBlank { trimmed }
        return isRec to clean
    }

    fun buildPayload(): Pair<List<PendingQuestionAnswerDto>, String> {
        val answers = questions.mapIndexed { qIdx, q ->
            val skipped = skippedSet.contains(qIdx)
            val indices = if (skipped) emptyList() else selectedMap[qIdx].orEmpty().sorted()
            val opts = indices.mapNotNull { q.options.getOrNull(it) }
            val other = if (skipped) "" else otherMap[qIdx].orEmpty().trim()
            PendingQuestionAnswerDto(
                questionIndex = qIdx,
                selectedIndices = indices,
                selectedOptions = opts,
                otherText = other,
                skipped = skipped
            )
        }
        val summary = buildString {
            answers.forEachIndexed { idx, a ->
                val q = questions.getOrNull(idx)
                if (isNotEmpty()) append('\n')
                if (q != null && q.question.isNotBlank()) {
                    append("Q${idx + 1}: ${q.question.trim()}\n")
                }
                if (a.skipped) {
                    append("A${idx + 1}: （跳过，由你按推荐方案决定）")
                } else {
                    val chosen = (a.selectedOptions + listOfNotNull(a.otherText.takeIf { it.isNotBlank() }))
                    append("A${idx + 1}: ${if (chosen.isEmpty()) "（按推荐方案继续）" else chosen.joinToString("；")}")
                }
            }
        }
        return answers to summary
    }

    val answeredCount = questions.indices.count { qIdx ->
        skippedSet.contains(qIdx) ||
            selectedMap[qIdx].orEmpty().isNotEmpty() ||
            otherMap[qIdx].orEmpty().isNotBlank()
    }
    val hasAnyRec = questions.any { it.recommendedIndex >= 0 || it.options.any { o -> stripRecLabel(o).first } }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(VisorColors.SurfaceMuted)
            .border(1.dp, VisorColors.Primary.copy(alpha = 0.35f), RoundedCornerShape(14.dp))
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                modifier = Modifier.weight(1f)
            ) {
                Text(
                    text = "待你决策 · ${questions.size} 题",
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.Primary,
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.PrimarySoft)
                        .padding(horizontal = 8.dp, vertical = 2.dp)
                )
                Text(
                    text = "已选 $answeredCount/${questions.size}",
                    fontSize = 11.sp,
                    color = VisorColors.TextMuted
                )
            }
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                if (!collapsed && hasAnyRec && !submitting) {
                    AgyNavChip("选推荐") {
                        val next = mutableMapOf<Int, Set<Int>>()
                        questions.forEachIndexed { idx, q ->
                            val rec = when {
                                q.recommendedIndex in q.options.indices -> q.recommendedIndex
                                else -> q.options.indexOfFirst { stripRecLabel(it).first }.takeIf { it >= 0 } ?: 0
                            }
                            if (rec in q.options.indices) next[idx] = setOf(rec)
                        }
                        selectedMap = next
                        skippedSet = emptySet()
                        localHint = ""
                    }
                }
                AgyNavChip(if (collapsed) "展开" else "收起") {
                    collapsed = !collapsed
                }
            }
        }

        if (collapsed) {
            Text(
                text = questions.firstOrNull()?.question.orEmpty(),
                fontSize = 12.sp,
                color = VisorColors.TextSecondary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
            return@Column
        }

        questions.forEachIndexed { qIdx, q ->
            val isSkipped = skippedSet.contains(qIdx)
            val chosenSet = selectedMap[qIdx].orEmpty()
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(11.dp))
                    .background(VisorColors.CardBg)
                    .border(0.8.dp, VisorColors.CardBorder, RoundedCornerShape(11.dp))
                    .padding(10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.Top
                ) {
                    Text(
                        text = if (questions.size > 1) "${qIdx + 1}/${questions.size} ${q.question}" else q.question,
                        fontSize = 12.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = if (isSkipped) VisorColors.TextMuted else VisorColors.TextPrimary,
                        modifier = Modifier.weight(1f)
                    )
                    Spacer(Modifier.width(6.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            text = if (q.isMultiSelect) "多选" else "单选",
                            fontSize = 10.sp,
                            color = VisorColors.TextMuted,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.SurfaceMuted)
                                .padding(horizontal = 6.dp, vertical = 2.dp)
                        )
                        Text(
                            text = if (isSkipped) "已跳过" else "跳过",
                            fontSize = 10.5.sp,
                            color = if (isSkipped) VisorColors.Primary else VisorColors.TextSecondary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.SurfaceMuted)
                                .clickable(enabled = !submitting) {
                                    if (isSkipped) {
                                        skippedSet = skippedSet - qIdx
                                    } else {
                                        skippedSet = skippedSet + qIdx
                                        selectedMap = selectedMap - qIdx
                                        otherMap = otherMap - qIdx
                                    }
                                    localHint = ""
                                }
                                .padding(horizontal = 7.dp, vertical = 2.dp)
                        )
                    }
                }

                q.options.forEachIndexed { optIdx, optRaw ->
                    val (isRecRaw, optText) = stripRecLabel(optRaw)
                    val isRec = isRecRaw || q.recommendedIndex == optIdx
                    val isSelected = !isSkipped && chosenSet.contains(optIdx)
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(9.dp))
                            .background(if (isSelected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .border(
                                width = if (isSelected) 1.dp else 0.7.dp,
                                color = if (isSelected) VisorColors.Primary else VisorColors.CardBorder,
                                shape = RoundedCornerShape(9.dp)
                            )
                            .clickable(enabled = !submitting) {
                                skippedSet = skippedSet - qIdx
                                val nextSet = if (q.isMultiSelect) {
                                    if (chosenSet.contains(optIdx)) chosenSet - optIdx else chosenSet + optIdx
                                } else {
                                    setOf(optIdx)
                                }
                                selectedMap = selectedMap + (qIdx to nextSet)
                                localHint = ""
                            }
                            .padding(horizontal = 9.dp, vertical = 7.dp),
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(18.dp)
                                .clip(RoundedCornerShape(5.dp))
                                .background(if (isSelected) VisorColors.Primary else VisorColors.CardBg),
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = "${optIdx + 1}",
                                fontSize = 10.5.sp,
                                fontWeight = FontWeight.Bold,
                                color = if (isSelected) Color.White else VisorColors.TextSecondary
                            )
                        }
                        Text(
                            text = if (isRec) "【推荐】$optText" else optText,
                            fontSize = 12.sp,
                            lineHeight = 17.sp,
                            color = VisorColors.TextPrimary,
                            modifier = Modifier.weight(1f)
                        )
                    }
                }

                OutlinedTextField(
                    value = otherMap[qIdx].orEmpty(),
                    onValueChange = { v ->
                        otherMap = otherMap + (qIdx to v)
                        if (v.isNotBlank()) skippedSet = skippedSet - qIdx
                        localHint = ""
                    },
                    enabled = !submitting,
                    singleLine = true,
                    placeholder = {
                        Text("其他（自定义补充说明，可选）…", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                    },
                    textStyle = TextStyle(fontSize = 12.sp, color = VisorColors.TextPrimary),
                    modifier = Modifier.fillMaxWidth(),
                    shape = RoundedCornerShape(8.dp),
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedBorderColor = VisorColors.Primary,
                        unfocusedBorderColor = VisorColors.CardBorder
                    )
                )
            }
        }

        if (localHint.isNotBlank()) {
            Text(text = localHint, fontSize = 11.5.sp, color = VisorColors.Coral)
        }
        if (errorText.isNotBlank()) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .background(VisorColors.CoralSoft)
                    .padding(9.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Text(text = errorText, fontSize = 11.5.sp, color = VisorColors.Coral)
                AgyNavChip("改用文本追问发送", accent = true) {
                    val (_, summary) = buildPayload()
                    if (summary.isNotBlank()) onFallbackSendText(summary)
                }
            }
        }

        Button(
            onClick = {
                val missing = questions.indices.firstOrNull { idx ->
                    !skippedSet.contains(idx) &&
                        selectedMap[idx].orEmpty().isEmpty() &&
                        otherMap[idx].orEmpty().isBlank()
                }
                if (missing != null) {
                    localHint = "请先为第 ${missing + 1} 题选择选项、填写说明或点击跳过"
                    return@Button
                }
                val (answers, summary) = buildPayload()
                onSubmit(answers, summary)
            },
            enabled = !submitting,
            modifier = Modifier.fillMaxWidth(),
            shape = RoundedCornerShape(10.dp),
            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
        ) {
            if (submitting) {
                CircularProgressIndicator(
                    modifier = Modifier.size(14.dp),
                    strokeWidth = 2.dp,
                    color = Color.White
                )
                Spacer(Modifier.width(6.dp))
                Text("正在提交决策…", fontSize = 13.sp, color = Color.White)
            } else {
                Text("提交决策并继续", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = Color.White)
            }
        }
    }
}

@Composable
private fun AgyDetailRelationStrip(
    convId: String,
    parent: LocalAgentRelationRefDto?,
    children: List<LocalAgentRelationRefDto>,
    onOpenRelated: (LocalAgentRelationRefDto) -> Unit
) {
    var expanded by remember(convId) { mutableStateOf(false) }
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(VisorColors.SurfaceMuted.copy(alpha = 0.72f))
            .border(0.5.dp, VisorColors.CardBorder, RoundedCornerShape(10.dp))
            .padding(horizontal = 10.dp, vertical = 7.dp),
        verticalArrangement = Arrangement.spacedBy(5.dp)
    ) {
        if (parent != null && parent.id.isNotBlank()) {
            val pLabel = resolveAgentDisplayLabel(parent.agent, parent.id)
            val pTitle = parent.title.ifBlank { "父任务" }
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(7.dp))
                    .clickable { onOpenRelated(parent) }
                    .padding(vertical = 2.dp, horizontal = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Text(
                    text = "← 回到父任务",
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.Primary
                )
                Text(
                    text = pLabel,
                    fontSize = 10.5.sp,
                    fontWeight = FontWeight.Medium,
                    color = if (parent.agent.equals("codex", true)) VisorColors.Emerald else VisorColors.Primary,
                    modifier = Modifier
                        .clip(RoundedCornerShape(5.dp))
                        .background(
                            if (parent.agent.equals("codex", true)) VisorColors.EmeraldSoft else VisorColors.PrimarySoft
                        )
                        .padding(horizontal = 5.dp, vertical = 1.dp)
                )
                Text(
                    text = pTitle,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
            }
        }
        if (children.isNotEmpty()) {
            val runningCount = children.count { it.status == "running" }
            val blockedCount = children.count { it.isBlocked }
            val statusHint = when {
                blockedCount > 0 -> " · $blockedCount 待处理"
                runningCount > 0 -> " · $runningCount 执行中"
                else -> ""
            }
            val hintColor = when {
                blockedCount > 0 -> VisorColors.Amber
                runningCount > 0 -> VisorColors.Primary
                else -> VisorColors.TextMuted
            }
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(7.dp))
                    .clickable { expanded = !expanded }
                    .padding(vertical = 2.dp, horizontal = 2.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Text(
                    text = "↳ 委派子任务 · ${children.size} 项",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.TextSecondary
                )
                if (statusHint.isNotBlank()) {
                    Text(
                        text = statusHint,
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = hintColor
                    )
                }
                Spacer(Modifier.weight(1f))
                Text(
                    text = if (expanded) "收起" else "查看",
                    fontSize = 11.sp,
                    color = VisorColors.TextMuted
                )
                Icon(
                    imageVector = if (expanded) Icons.Default.KeyboardArrowUp else Icons.Default.KeyboardArrowDown,
                    contentDescription = null,
                    tint = VisorColors.TextMuted,
                    modifier = Modifier.size(15.dp)
                )
            }
            if (expanded) {
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(max = 156.dp)
                        .verticalScroll(rememberScrollState())
                        .padding(start = 6.dp),
                    verticalArrangement = Arrangement.spacedBy(3.dp)
                ) {
                    children.forEach { child ->
                        val cRun = child.status == "running"
                        val cBlk = child.isBlocked
                        val cAgentLabel = if (child.relationKind == "subagent" && child.agent.equals("antigravity", true)) {
                            child.delegationTag.ifBlank { "子代理" }
                        } else {
                            resolveAgentDisplayLabel(child.agent, child.id)
                        }
                        val isCodex = child.agent.equals("codex", true) || child.id.startsWith("codex_")
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(7.dp))
                                .clickable { onOpenRelated(child) }
                                .padding(horizontal = 6.dp, vertical = 5.dp),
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
                                text = cAgentLabel,
                                fontSize = 10.sp,
                                fontWeight = FontWeight.Medium,
                                color = if (isCodex) VisorColors.Emerald else VisorColors.Primary,
                                modifier = Modifier
                                    .clip(RoundedCornerShape(4.dp))
                                    .background(if (isCodex) VisorColors.EmeraldSoft else VisorColors.PrimarySoft)
                                    .padding(horizontal = 5.dp, vertical = 1.dp)
                            )
                            Text(
                                text = child.title.ifBlank { child.delegationTag.ifBlank { "未命名子任务" } },
                                fontSize = 12.sp,
                                color = VisorColors.TextPrimary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis,
                                modifier = Modifier.weight(1f)
                            )
                            if (cRun || cBlk) {
                                Text(
                                    text = if (cRun) "执行中" else "待处理",
                                    fontSize = 10.5.sp,
                                    fontWeight = FontWeight.Medium,
                                    color = if (cRun) VisorColors.Primary else VisorColors.Amber
                                )
                            }
                            Icon(
                                imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
                                contentDescription = null,
                                tint = VisorColors.TextMuted.copy(alpha = 0.6f),
                                modifier = Modifier.size(14.dp)
                            )
                        }
                    }
                }
            }
        }
    }
}
