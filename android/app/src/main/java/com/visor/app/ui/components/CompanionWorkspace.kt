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
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.DeleteOutline
import androidx.compose.material.icons.filled.Edit
import androidx.compose.material.icons.filled.ErrorOutline
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.vector.ImageVector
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
import com.visor.app.data.CompanionContextDto
import com.visor.app.data.CompanionGuideCard
import com.visor.app.data.CompanionMessageDto
import com.visor.app.data.CompanionMessageRole
import com.visor.app.data.CompanionRole
import com.visor.app.data.CompanionSessionDto
import com.visor.app.data.GrowthGoalDto
import com.visor.app.ui.CompanionPaneState
import com.visor.app.ui.screens.VisorCard
import com.visor.app.ui.screens.formatTimeHHmm
import com.visor.app.ui.theme.VisorColors
import com.visor.app.ui.theme.VisorTheme
import kotlin.math.roundToInt

@Immutable
data class CompanionWorkspaceSpec(
    val title: String,
    val subtitle: String,
    val icon: ImageVector,
    val accentColor: Color,
    val accentSoftColor: Color,
    val emptyTitle: String,
    val emptyDescription: String,
    val guideSectionTitle: String,
    val inputPlaceholder: String,
    val thinkingHint: String,
    val loadingHint: String = "正在从服务端读取真实数据…"
)

/**
 * Shared three-part conversation workspace for Mentor and Assistant tabs.
 * Backed exclusively by real Visor backend APIs & real LLM calls (zero local mocks).
 * Strictly follows Visor AGENTS.md IME rules:
 * Column { MessageList(weight(1f)); HorizontalDivider; InputBar } + auto-scroll + focus dismiss.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class)
@Composable
fun CompanionWorkspace(
    paneState: CompanionPaneState,
    spec: CompanionWorkspaceSpec,
    onSelectSession: (String) -> Unit,
    onStartNewSession: () -> Unit,
    onSendMessage: (String) -> Unit,
    onRetrySend: () -> Unit,
    onDismissSendError: () -> Unit,
    onDeleteSession: (String) -> Unit,
    onRetryLoad: () -> Unit,
    onClearError: () -> Unit,
    onOpenModelSettings: () -> Unit,
    onOpenDispatch: (() -> Unit)? = null,
    onCreateGoal: ((title: String, description: String, category: String, progress: Int, onDone: () -> Unit) -> Unit)? = null,
    onUpdateGoal: ((goalId: String, title: String?, description: String?, category: String?, progress: Int?, status: String?, onDone: () -> Unit) -> Unit)? = null,
    onDeleteGoal: ((goalId: String) -> Unit)? = null
) {
    val focusManager = LocalFocusManager.current
    val listState = rememberLazyListState()
    val imeVisible = WindowInsets.isImeVisible

    var inputText by rememberSaveable(paneState.role.apiValue) { mutableStateOf("") }
    var showSessionsSheet by remember { mutableStateOf(false) }
    var showGoalSheet by remember { mutableStateOf(false) }
    var editingGoal by remember { mutableStateOf<GrowthGoalDto?>(null) }

    val activeSession = remember(paneState.sessions, paneState.activeSessionId) {
        paneState.sessions.firstOrNull { it.id == paneState.activeSessionId }
    }
    val inConversationView = paneState.activeSessionId != null || paneState.messages.isNotEmpty()

    LaunchedEffect(paneState.messages.size, paneState.sending, paneState.sendError, imeVisible) {
        if (paneState.messages.isNotEmpty() || paneState.sending || !paneState.sendError.isNullOrBlank()) {
            val total = listState.layoutInfo.totalItemsCount
            val lastVisible = listState.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0
            val nearBottom = total <= 1 || lastVisible >= (total - 2).coerceAtLeast(0)
            if (nearBottom || paneState.sending || imeVisible) {
                val lastIdx = (total - 1).coerceAtLeast(0)
                listState.animateScrollToItem(lastIdx)
            }
        }
    }

    val submitInput: () -> Unit = {
        val text = inputText.trim()
        if (text.isNotEmpty() && !paneState.sending) {
            onSendMessage(text)
            inputText = ""
            focusManager.clearFocus()
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        // 1. Paper & Carbon Editorial Header with real backend model indicator
        CompanionHeader(
            spec = spec,
            paneState = paneState,
            hasActiveConversation = inConversationView,
            onRefresh = onRetryLoad,
            onOpenModelSettings = onOpenModelSettings,
            onOpenSessions = {
                focusManager.clearFocus()
                showSessionsSheet = true
            },
            onStartNewSession = {
                focusManager.clearFocus()
                onStartNewSession()
            }
        )

        // Explicit banner when real backend LLM API key is not configured yet
        if (paneState.context != null && !paneState.context.modelConfigured) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.AmberSoft)
                    .padding(horizontal = 16.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Text(
                    text = "服务端尚未配置大模型 API Key，配置后即可使用真实模型对话",
                    fontSize = 12.sp,
                    lineHeight = 17.sp,
                    color = VisorColors.Amber,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = "去配置 ›",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.Amber,
                    modifier = Modifier
                        .clickable(onClick = onOpenModelSettings)
                        .padding(vertical = 2.dp)
                )
            }
        }

        // Explicit load/sync error banner with one-tap Retry
        if (!paneState.error.isNullOrBlank()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.CoralSoft)
                    .padding(horizontal = 16.dp, vertical = 9.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Text(
                    text = paneState.error,
                    fontSize = 12.5.sp,
                    lineHeight = 17.sp,
                    color = VisorColors.Coral,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = "重试",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.Coral,
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.Coral.copy(alpha = 0.14f))
                        .clickable(onClick = onRetryLoad)
                        .padding(horizontal = 10.dp, vertical = 4.dp)
                )
                Text(
                    text = "关闭",
                    fontSize = 12.sp,
                    color = VisorColors.Coral.copy(alpha = 0.8f),
                    modifier = Modifier.clickable(onClick = onClearError)
                )
            }
        }

        // 2. Scrollable Real-Data Overview / Conversation Area
        val dismissKeyboardOnScroll = rememberDismissKeyboardOnScroll(focusManager)
        LazyColumn(
            state = listState,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .nestedScroll(dismissKeyboardOnScroll),
            contentPadding = PaddingValues(start = 18.dp, end = 18.dp, top = 8.dp, bottom = 18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            if (!inConversationView) {
                if (paneState.loading && paneState.context == null && paneState.sessions.isEmpty()) {
                    item(key = "initial_loading") {
                        CompanionLoadingCard(spec = spec, text = spec.loadingHint)
                    }
                } else if (paneState.context == null && paneState.sessions.isEmpty() && !paneState.error.isNullOrBlank()) {
                    item(key = "initial_error") {
                        CompanionLoadErrorCard(
                            error = paneState.error,
                            accentColor = spec.accentColor,
                            onRetry = onRetryLoad
                        )
                    }
                } else {
                    item(key = "empty_hero") {
                        CompanionEmptyHeroCard(spec = spec, context = paneState.context)
                    }

                    // Executive Assistant real-time operational snapshot (open todos, active tasks, approvals, online nodes)
                    if (paneState.role == CompanionRole.ASSISTANT && paneState.context != null) {
                        item(key = "assistant_real_snapshot") {
                            AssistantRealDataCard(
                                context = paneState.context,
                                accentColor = spec.accentColor,
                                accentSoftColor = spec.accentSoftColor,
                                sending = paneState.sending,
                                onAskTodo = { todoTitle ->
                                    focusManager.clearFocus()
                                    onSendMessage("请结合我当前的任务与设备状态，帮我把待办「$todoTitle」拆解成可直接推进的下一步清单。")
                                },
                                onOpenDispatch = onOpenDispatch
                            )
                        }
                    }

                    // Growth Mentor real-data progress snapshot & learning goals
                    if (paneState.role == CompanionRole.MENTOR && paneState.context != null) {
                        item(key = "mentor_real_snapshot") {
                            MentorRealDataCard(
                                context = paneState.context,
                                accentColor = spec.accentColor,
                                accentSoftColor = spec.accentSoftColor
                            )
                        }

                        if (onCreateGoal != null && onUpdateGoal != null && onDeleteGoal != null) {
                            item(key = "mentor_goals_header") {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(top = 4.dp, start = 2.dp, end = 2.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Text(
                                        text = "学习与成长目标",
                                        fontSize = 12.5.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = VisorColors.TextSecondary,
                                        modifier = Modifier.weight(1f)
                                    )
                                    Row(
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(999.dp))
                                            .background(spec.accentSoftColor)
                                            .clickable(enabled = !paneState.savingGoal) {
                                                focusManager.clearFocus()
                                                editingGoal = null
                                                showGoalSheet = true
                                            }
                                            .padding(horizontal = 10.dp, vertical = 4.dp),
                                        verticalAlignment = Alignment.CenterVertically,
                                        horizontalArrangement = Arrangement.spacedBy(3.dp)
                                    ) {
                                        Icon(
                                            imageVector = Icons.Default.Add,
                                            contentDescription = "添加学习目标",
                                            tint = spec.accentColor,
                                            modifier = Modifier.size(13.dp)
                                        )
                                        Text(
                                            text = "添加目标",
                                            fontSize = 11.5.sp,
                                            fontWeight = FontWeight.SemiBold,
                                            color = spec.accentColor
                                        )
                                    }
                                }
                            }

                            val goals = paneState.context.goals
                            if (goals.isEmpty()) {
                                item(key = "mentor_goals_empty") {
                                    VisorCard(modifier = Modifier.fillMaxWidth()) {
                                        Text(
                                            text = "当前尚未登记学习/成长目标。添加后，导师会结合你的目标进度与真实任务记录为你追踪复盘。",
                                            fontSize = 12.5.sp,
                                            lineHeight = 18.sp,
                                            color = VisorColors.TextMuted,
                                            modifier = Modifier.padding(horizontal = 15.dp, vertical = 13.dp)
                                        )
                                    }
                                }
                            } else {
                                items(goals, key = { "goal_${it.id}" }) { goal ->
                                    MentorGoalItemCard(
                                        goal = goal,
                                        accentColor = spec.accentColor,
                                        accentSoftColor = spec.accentSoftColor,
                                        busy = paneState.savingGoal || paneState.sending,
                                        onQuickBump = {
                                            val next = (goal.progress + 10).coerceAtMost(100)
                                            onUpdateGoal(goal.id, null, null, null, next, null) {}
                                        },
                                        onEdit = {
                                            focusManager.clearFocus()
                                            editingGoal = goal
                                            showGoalSheet = true
                                        },
                                        onAskMentor = {
                                            focusManager.clearFocus()
                                            onSendMessage("结合我的学习目标「${goal.title}」（当前进度 ${goal.progress}%）和近期真实任务记录，帮我诊断下一步最关键的突破点。")
                                        },
                                        onDelete = { onDeleteGoal(goal.id) }
                                    )
                                }
                            }
                        }
                    }

                    if (paneState.guideCards.isNotEmpty()) {
                        item(key = "guide_section_header") {
                            Text(
                                text = spec.guideSectionTitle,
                                fontSize = 12.5.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.TextSecondary,
                                modifier = Modifier.padding(top = 4.dp, start = 2.dp)
                            )
                        }
                        items(paneState.guideCards, key = { it.id }) { card ->
                            CompanionGuideCardItem(
                                card = card,
                                accentColor = spec.accentColor,
                                accentSoftColor = spec.accentSoftColor,
                                enabled = !paneState.sending,
                                onClick = {
                                    focusManager.clearFocus()
                                    onSendMessage(card.prompt)
                                }
                            )
                        }
                    }

                    if (paneState.sessions.isNotEmpty()) {
                        item(key = "recent_sessions_header") {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(top = 6.dp, start = 2.dp, end = 2.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(
                                    text = "最近会话",
                                    fontSize = 12.5.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.TextSecondary,
                                    modifier = Modifier.weight(1f)
                                )
                                Text(
                                    text = "全部 ${paneState.sessions.size} ›",
                                    fontSize = 12.sp,
                                    color = VisorColors.TextMuted,
                                    modifier = Modifier.clickable { showSessionsSheet = true }
                                )
                            }
                        }
                        items(paneState.sessions.take(3), key = { "recent_${it.id}" }) { session ->
                            RecentSessionPreviewCard(
                                session = session,
                                accentColor = spec.accentColor,
                                accentSoftColor = spec.accentSoftColor,
                                onClick = { onSelectSession(session.id) }
                            )
                        }
                    }
                }

                if (!paneState.sendError.isNullOrBlank()) {
                    item(key = "send_error_empty") {
                        CompanionSendErrorCard(
                            error = paneState.sendError,
                            failedDraft = paneState.failedDraft,
                            showConfigAction = paneState.sendError.contains("API Key") || paneState.sendError.contains("配置"),
                            onRetry = onRetrySend,
                            onDismiss = onDismissSendError,
                            onOpenModelSettings = onOpenModelSettings
                        )
                    }
                }
            } else {
                if (activeSession != null) {
                    item(key = "active_session_banner") {
                        ActiveSessionBanner(
                            session = activeSession,
                            accentColor = spec.accentColor,
                            accentSoftColor = spec.accentSoftColor
                        )
                    }
                }

                if (paneState.messagesLoading && paneState.messages.isEmpty()) {
                    item(key = "messages_loading") {
                        CompanionLoadingCard(spec = spec, text = "正在加载历史对话记录…")
                    }
                } else if (paneState.messages.isEmpty() && !paneState.sending) {
                    item(key = "session_empty_hint") {
                        VisorCard(modifier = Modifier.fillMaxWidth()) {
                            Text(
                                text = "该会话暂无消息记录，请在下方输入问题开始真实对话。",
                                fontSize = 13.sp,
                                color = VisorColors.TextSecondary,
                                modifier = Modifier.padding(16.dp)
                            )
                        }
                    }
                }

                items(paneState.messages, key = { it.id }) { message ->
                    CompanionMessageBubble(
                        message = message,
                        spec = spec,
                        sending = paneState.sending,
                        onSuggestionClick = { prompt ->
                            if (!paneState.sending) {
                                focusManager.clearFocus()
                                onSendMessage(prompt)
                            }
                        }
                    )
                }

                if (paneState.sending) {
                    item(key = "thinking_indicator") {
                        CompanionThinkingBubble(spec = spec)
                    }
                }

                if (!paneState.sendError.isNullOrBlank()) {
                    item(key = "send_error_in_chat") {
                        CompanionSendErrorCard(
                            error = paneState.sendError,
                            failedDraft = paneState.failedDraft,
                            showConfigAction = paneState.sendError.contains("API Key") || paneState.sendError.contains("配置"),
                            onRetry = onRetrySend,
                            onDismiss = onDismissSendError,
                            onOpenModelSettings = onOpenModelSettings
                        )
                    }
                }
            }
        }

        // 3. Standard Divider & Multi-line Input Bar
        HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.7.dp)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .background(VisorColors.NavBg)
                .padding(horizontal = 12.dp, vertical = 8.dp),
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
                if (inputText.isEmpty()) {
                    Text(
                        text = spec.inputPlaceholder,
                        fontSize = 14.5.sp,
                        color = VisorColors.TextMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                }
                BasicTextField(
                    value = inputText,
                    onValueChange = { inputText = it },
                    modifier = Modifier.fillMaxWidth(),
                    textStyle = TextStyle(
                        fontSize = 14.5.sp,
                        lineHeight = 20.sp,
                        color = VisorColors.TextPrimary
                    ),
                    minLines = 1,
                    maxLines = 4,
                    cursorBrush = SolidColor(spec.accentColor),
                    keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(onSend = { submitInput() })
                )
            }
            val canSend = inputText.isNotBlank() && !paneState.sending
            Box(
                modifier = Modifier
                    .size(38.dp)
                    .clip(CircleShape)
                    .background(if (canSend) spec.accentColor else VisorColors.SurfaceMuted)
                    .clickable(enabled = canSend) { submitInput() },
                contentAlignment = Alignment.Center
            ) {
                if (paneState.sending) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(16.dp),
                        strokeWidth = 2.dp,
                        color = spec.accentColor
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

    if (showSessionsSheet) {
        val sessionsListState = rememberLazyListState()
        val dismissGuard = rememberSheetDismissGuard(dismissThreshold = 72.dp, scrollCooldownMs = 180L)
        val isAtTop: () -> Boolean = {
            sessionsListState.firstVisibleItemIndex == 0 && sessionsListState.firstVisibleItemScrollOffset == 0
        }
        val sheetState = rememberModalBottomSheetState(
            skipPartiallyExpanded = true,
            confirmValueChange = { target -> dismissGuard.confirmSheetValueChange(target, isAtTop()) }
        )
        val contentNestedScroll = remember(dismissGuard) {
            createSheetContentNestedScrollConnection(dismissGuard, isAtTop)
        }
        ModalBottomSheet(
            onDismissRequest = { showSessionsSheet = false },
            sheetState = sheetState,
            containerColor = VisorColors.CardBg,
            dragHandle = { GuardedSheetDragHandle(dismissGuard, isAtTop) }
        ) {
            CompanionSessionsSheetContent(
                spec = spec,
                sessions = paneState.sessions,
                activeSessionId = paneState.activeSessionId,
                listState = sessionsListState,
                dismissGuard = dismissGuard,
                isAtTop = isAtTop,
                nestedScrollConnection = contentNestedScroll,
                onSelect = { id ->
                    dismissGuard.requestExplicitDismiss()
                    showSessionsSheet = false
                    onSelectSession(id)
                },
                onCreateNew = {
                    dismissGuard.requestExplicitDismiss()
                    showSessionsSheet = false
                    onStartNewSession()
                },
                onDelete = onDeleteSession
            )
        }
    }

    if (showGoalSheet && onCreateGoal != null && onUpdateGoal != null) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        ModalBottomSheet(
            onDismissRequest = { showGoalSheet = false },
            sheetState = sheetState,
            containerColor = VisorColors.CardBg
        ) {
            MentorGoalEditorSheetContent(
                existing = editingGoal,
                accentColor = spec.accentColor,
                saving = paneState.savingGoal,
                onSave = { title, desc, cat, prog ->
                    val cur = editingGoal
                    if (cur == null) {
                        onCreateGoal(title, desc, cat, prog) { showGoalSheet = false }
                    } else {
                        onUpdateGoal(cur.id, title, desc, cat, prog, null) { showGoalSheet = false }
                    }
                }
            )
        }
    }
}

@Composable
private fun CompanionHeader(
    spec: CompanionWorkspaceSpec,
    paneState: CompanionPaneState,
    hasActiveConversation: Boolean,
    onRefresh: () -> Unit,
    onOpenModelSettings: () -> Unit,
    onOpenSessions: () -> Unit,
    onStartNewSession: () -> Unit
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .padding(start = 20.dp, end = 16.dp, top = 14.dp, bottom = 10.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text(
                text = spec.title,
                fontSize = 28.sp,
                fontWeight = FontWeight.Bold,
                letterSpacing = (-0.4).sp,
                color = VisorColors.TextPrimary
            )
            val ctx = paneState.context
            if (ctx != null) {
                Spacer(Modifier.width(8.dp))
                val pillBg = if (ctx.modelConfigured) spec.accentSoftColor else VisorColors.AmberSoft
                val pillFg = if (ctx.modelConfigured) spec.accentColor else VisorColors.Amber
                val pillText = if (ctx.modelConfigured) {
                    ctx.modelName.ifBlank { "真实模型" }
                } else {
                    "未配置模型"
                }
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(pillBg)
                        .clickable(enabled = !ctx.modelConfigured, onClick = onOpenModelSettings)
                        .padding(horizontal = 8.dp, vertical = 3.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(6.dp)
                            .clip(CircleShape)
                            .background(pillFg)
                    )
                    Text(
                        text = pillText,
                        fontSize = 10.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = pillFg,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                }
            }
            Spacer(Modifier.weight(1f))
            Box(
                modifier = Modifier
                    .size(32.dp)
                    .clip(CircleShape)
                    .background(VisorColors.SurfaceMuted)
                    .clickable(enabled = !paneState.loading, onClick = onRefresh),
                contentAlignment = Alignment.Center
            ) {
                if (paneState.loading) {
                    CircularProgressIndicator(
                        modifier = Modifier.size(14.dp),
                        strokeWidth = 1.8.dp,
                        color = spec.accentColor
                    )
                } else {
                    Icon(
                        imageVector = Icons.Default.Refresh,
                        contentDescription = "刷新真实数据",
                        tint = VisorColors.TextSecondary,
                        modifier = Modifier.size(16.dp)
                    )
                }
            }
            Spacer(Modifier.width(6.dp))
            Row(
                modifier = Modifier
                    .height(32.dp)
                    .clip(RoundedCornerShape(999.dp))
                    .background(VisorColors.SurfaceMuted)
                    .clickable(onClick = onOpenSessions)
                    .padding(horizontal = 11.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp)
            ) {
                Icon(
                    imageVector = Icons.Outlined.Forum,
                    contentDescription = "会话列表",
                    tint = VisorColors.TextSecondary,
                    modifier = Modifier.size(14.dp)
                )
                Text(
                    text = if (paneState.sessions.isEmpty()) "会话" else "会话 ${paneState.sessions.size}",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.TextPrimary
                )
            }
            if (hasActiveConversation) {
                Spacer(Modifier.width(6.dp))
                Box(
                    modifier = Modifier
                        .size(32.dp)
                        .clip(CircleShape)
                        .background(spec.accentSoftColor)
                        .clickable(onClick = onStartNewSession),
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = Icons.Default.Add,
                        contentDescription = "开启新对话",
                        tint = spec.accentColor,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }
        }
        Text(
            text = spec.subtitle,
            fontSize = 12.5.sp,
            color = VisorColors.TextSecondary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

@Composable
private fun CompanionEmptyHeroCard(
    spec: CompanionWorkspaceSpec,
    context: CompanionContextDto?
) {
    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp, vertical = 18.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                Box(
                    modifier = Modifier
                        .size(40.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(spec.accentSoftColor),
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = spec.icon,
                        contentDescription = null,
                        tint = spec.accentColor,
                        modifier = Modifier.size(21.dp)
                    )
                }
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = spec.emptyTitle,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.TextPrimary
                    )
                    Spacer(Modifier.height(2.dp))
                    val statusSubtitle = when {
                        context == null -> "已接入服务端真实上下文"
                        context.modelConfigured -> "已接入真实数据与模型 · ${context.modelName}"
                        else -> "已读取真实数据 · 待配置服务端大模型"
                    }
                    Text(
                        text = statusSubtitle,
                        fontSize = 11.5.sp,
                        color = VisorColors.TextMuted
                    )
                }
            }
            Text(
                text = spec.emptyDescription,
                fontSize = 13.5.sp,
                lineHeight = 20.sp,
                color = VisorColors.TextSecondary
            )
        }
    }
}

@Composable
private fun AssistantRealDataCard(
    context: CompanionContextDto,
    accentColor: Color,
    accentSoftColor: Color,
    sending: Boolean,
    onAskTodo: (String) -> Unit,
    onOpenDispatch: (() -> Unit)?
) {
    val m = context.metrics
    val openTodosCount = (m.todosTotal - m.todosDone).coerceAtLeast(context.openTodos.size)
    val activeWorkCount = m.tasksRunning + m.runningLocalAgents
    val attentionCount = m.pendingApprovals + m.tasksPendingReview
    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 15.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "实时工作台状态",
                    fontSize = 13.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                if (onOpenDispatch != null && (attentionCount > 0 || activeWorkCount > 0)) {
                    Text(
                        text = "去灵镜处理 ›",
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = accentColor,
                        modifier = Modifier.clickable(onClick = onOpenDispatch)
                    )
                } else {
                    Text(
                        text = "实时读取自服务端",
                        fontSize = 11.sp,
                        color = VisorColors.TextMuted
                    )
                }
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                MentorMetricTile(
                    label = "未完成待办",
                    value = "$openTodosCount",
                    modifier = Modifier.weight(1f)
                )
                MentorMetricTile(
                    label = "活跃任务",
                    value = "$activeWorkCount",
                    modifier = Modifier.weight(1f)
                )
                MentorMetricTile(
                    label = "待确认",
                    value = "$attentionCount",
                    modifier = Modifier.weight(1f)
                )
                MentorMetricTile(
                    label = "在线设备",
                    value = "${m.onlineNodes}",
                    modifier = Modifier.weight(1f)
                )
            }
            val statusNotes = buildList {
                if (m.pendingApprovals > 0) add("待审批高危操作 ${m.pendingApprovals} 项")
                if (m.tasksPendingReview > 0) add("待验收任务 ${m.tasksPendingReview} 个")
                if (m.tasksFailed > 0) add("失败/阻塞 ${m.tasksFailed} 个")
                if (m.runningLocalAgents > 0) add("本机 Agent 运行中 ${m.runningLocalAgents} 个")
                if (m.bugDone7d > 0) add("近 7 天修 Bug ${m.bugDone7d} 个")
            }
            Text(
                text = if (statusNotes.isNotEmpty()) {
                    statusNotes.joinToString(" · ")
                } else if (m.tasksTotal == 0 && m.todosTotal == 0) {
                    "当前暂无待办与派发任务，可直接输入需求或让助理帮你规划今日事项"
                } else {
                    "当前无待审批或阻塞事项 · 累计完成任务 ${m.tasksDone}/${m.tasksTotal}"
                },
                fontSize = 11.5.sp,
                lineHeight = 16.sp,
                color = if (m.pendingApprovals > 0 || m.tasksFailed > 0) VisorColors.Amber else VisorColors.TextSecondary
            )
            if (context.openTodos.isNotEmpty()) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    Text(
                        text = "待推进个人待办 · 点一下让助理拆解",
                        fontSize = 11.sp,
                        color = VisorColors.TextMuted
                    )
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        context.openTodos.take(4).forEach { todo ->
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(VisorColors.SurfaceMuted)
                                    .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(999.dp))
                                    .clickable(enabled = !sending) { onAskTodo(todo.title) }
                                    .padding(horizontal = 10.dp, vertical = 4.dp)
                            ) {
                                Text(
                                    text = todo.title,
                                    fontSize = 11.5.sp,
                                    color = VisorColors.TextPrimary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis
                                )
                            }
                        }
                    }
                }
            }
            if (context.activeProjects.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    context.activeProjects.take(8).forEach { proj ->
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(accentSoftColor)
                                .padding(horizontal = 9.dp, vertical = 3.dp)
                        ) {
                            Text(
                                text = proj,
                                fontSize = 11.sp,
                                fontWeight = FontWeight.Medium,
                                color = accentColor
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MentorRealDataCard(
    context: CompanionContextDto,
    accentColor: Color,
    accentSoftColor: Color
) {
    val m = context.metrics
    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 15.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "真实实战与学习进度",
                    fontSize = 13.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = "实时读取自服务端",
                    fontSize = 11.sp,
                    color = VisorColors.TextMuted
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                MentorMetricTile(
                    label = "完成任务",
                    value = "${m.tasksDone}/${m.tasksTotal}",
                    modifier = Modifier.weight(1f)
                )
                MentorMetricTile(
                    label = "个人待办",
                    value = "${m.todosDone}/${m.todosTotal}",
                    modifier = Modifier.weight(1f)
                )
                MentorMetricTile(
                    label = "学习进度",
                    value = if (m.goalsTotal > 0) "${m.goalsAvgProgress}%" else "0 项",
                    modifier = Modifier.weight(1f)
                )
                MentorMetricTile(
                    label = "复盘会话",
                    value = "${m.companionSessions}",
                    modifier = Modifier.weight(1f)
                )
            }
            val subFacts = buildList {
                if (m.bugDone7d > 0) add("近 7 天修 Bug ${m.bugDone7d} 个")
                if (m.tasksFailed > 0) add("待复盘失败任务 ${m.tasksFailed} 个")
                if (m.tasksPendingReview > 0) add("待验收 ${m.tasksPendingReview} 个")
                if (m.onlineNodes > 0) add("在线节点 ${m.onlineNodes} 台")
            }
            if (subFacts.isNotEmpty()) {
                Text(
                    text = subFacts.joinToString(" · "),
                    fontSize = 11.5.sp,
                    color = VisorColors.TextSecondary
                )
            }
            if (context.activeProjects.isNotEmpty()) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    context.activeProjects.take(8).forEach { proj ->
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(accentSoftColor)
                                .padding(horizontal = 9.dp, vertical = 3.dp)
                        ) {
                            Text(
                                text = proj,
                                fontSize = 11.sp,
                                fontWeight = FontWeight.Medium,
                                color = accentColor
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MentorMetricTile(
    label: String,
    value: String,
    modifier: Modifier = Modifier
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(10.dp))
            .background(VisorColors.SurfaceMuted)
            .padding(horizontal = 8.dp, vertical = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(2.dp)
    ) {
        Text(
            text = value,
            fontSize = 15.sp,
            fontWeight = FontWeight.Bold,
            color = VisorColors.TextPrimary,
            maxLines = 1
        )
        Text(
            text = label,
            fontSize = 10.5.sp,
            color = VisorColors.TextMuted,
            maxLines = 1
        )
    }
}

@Composable
private fun MentorGoalItemCard(
    goal: GrowthGoalDto,
    accentColor: Color,
    accentSoftColor: Color,
    busy: Boolean,
    onQuickBump: () -> Unit,
    onEdit: () -> Unit,
    onAskMentor: () -> Unit,
    onDelete: () -> Unit
) {
    val isCompleted = goal.status == "completed" || goal.progress >= 100
    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 15.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(accentSoftColor)
                        .padding(horizontal = 7.dp, vertical = 2.dp)
                ) {
                    Text(
                        text = goal.category.ifBlank { "能力跃迁" },
                        fontSize = 10.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = accentColor
                    )
                }
                Text(
                    text = goal.title,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = if (isCompleted) "已完成" else "${goal.progress}%",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Bold,
                    color = if (isCompleted) VisorColors.Emerald else accentColor
                )
            }
            if (goal.description.isNotBlank()) {
                Text(
                    text = goal.description,
                    fontSize = 12.sp,
                    lineHeight = 17.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }
            LinearProgressIndicator(
                progress = { (goal.progress.coerceIn(0, 100)) / 100f },
                modifier = Modifier
                    .fillMaxWidth()
                    .height(5.dp)
                    .clip(RoundedCornerShape(999.dp)),
                color = accentColor,
                trackColor = VisorColors.SurfaceMuted
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                if (!isCompleted) {
                    Text(
                        text = "+10%",
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = accentColor,
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(accentSoftColor)
                            .clickable(enabled = !busy, onClick = onQuickBump)
                            .padding(horizontal = 10.dp, vertical = 4.dp)
                    )
                }
                Text(
                    text = "请导师诊断",
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.SurfaceMuted)
                        .clickable(enabled = !busy, onClick = onAskMentor)
                        .padding(horizontal = 10.dp, vertical = 4.dp)
                )
                Spacer(Modifier.weight(1f))
                IconButton(
                    onClick = onEdit,
                    enabled = !busy,
                    modifier = Modifier.size(28.dp)
                ) {
                    Icon(
                        imageVector = Icons.Default.Edit,
                        contentDescription = "编辑目标",
                        tint = VisorColors.TextMuted,
                        modifier = Modifier.size(16.dp)
                    )
                }
                IconButton(
                    onClick = onDelete,
                    enabled = !busy,
                    modifier = Modifier.size(28.dp)
                ) {
                    Icon(
                        imageVector = Icons.Default.DeleteOutline,
                        contentDescription = "删除目标",
                        tint = VisorColors.TextMuted,
                        modifier = Modifier.size(16.dp)
                    )
                }
            }
        }
    }
}

@Composable
private fun CompanionLoadingCard(
    spec: CompanionWorkspaceSpec,
    text: String
) {
    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp, vertical = 22.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            CircularProgressIndicator(
                modifier = Modifier.size(18.dp),
                strokeWidth = 2.dp,
                color = spec.accentColor
            )
            Text(
                text = text,
                fontSize = 13.5.sp,
                color = VisorColors.TextSecondary
            )
        }
    }
}

@Composable
private fun CompanionLoadErrorCard(
    error: String,
    accentColor: Color,
    onRetry: () -> Unit
) {
    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 18.dp, vertical = 20.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Icon(
                    imageVector = Icons.Default.ErrorOutline,
                    contentDescription = null,
                    tint = VisorColors.Coral,
                    modifier = Modifier.size(20.dp)
                )
                Text(
                    text = "无法加载真实服务端数据",
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary
                )
            }
            Text(
                text = error,
                fontSize = 13.sp,
                lineHeight = 19.sp,
                color = VisorColors.Coral
            )
            Button(
                onClick = onRetry,
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = accentColor)
            ) {
                Text("重新加载", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = Color.White)
            }
        }
    }
}

@Composable
private fun CompanionSendErrorCard(
    error: String,
    failedDraft: String?,
    showConfigAction: Boolean,
    onRetry: () -> Unit,
    onDismiss: () -> Unit,
    onOpenModelSettings: () -> Unit
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(VisorColors.CoralSoft)
            .border(0.8.dp, VisorColors.Coral.copy(alpha = 0.45f), RoundedCornerShape(16.dp))
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            Icon(
                imageVector = Icons.Default.ErrorOutline,
                contentDescription = null,
                tint = VisorColors.Coral,
                modifier = Modifier.size(16.dp)
            )
            Text(
                text = "真实模型回复失败",
                fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold,
                color = VisorColors.Coral
            )
        }
        Text(
            text = error,
            fontSize = 12.5.sp,
            lineHeight = 18.sp,
            color = VisorColors.TextPrimary
        )
        if (!failedDraft.isNullOrBlank()) {
            Text(
                text = "原消息：$failedDraft",
                fontSize = 12.sp,
                color = VisorColors.TextSecondary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
        }
        Row(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Button(
                onClick = onRetry,
                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
                modifier = Modifier.height(32.dp),
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Coral)
            ) {
                Text("重试发送", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = Color.White)
            }
            if (showConfigAction) {
                OutlinedButton(
                    onClick = onOpenModelSettings,
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                    modifier = Modifier.height(32.dp),
                    shape = RoundedCornerShape(999.dp)
                ) {
                    Text("配置模型", fontSize = 12.sp, color = VisorColors.TextPrimary)
                }
            }
            Spacer(Modifier.weight(1f))
            Text(
                text = "取消",
                fontSize = 12.sp,
                color = VisorColors.TextMuted,
                modifier = Modifier
                    .clickable(onClick = onDismiss)
                    .padding(horizontal = 6.dp, vertical = 4.dp)
            )
        }
    }
}

@Composable
private fun CompanionGuideCardItem(
    card: CompanionGuideCard,
    accentColor: Color,
    accentSoftColor: Color,
    enabled: Boolean,
    onClick: () -> Unit
) {
    VisorCard(
        modifier = Modifier.fillMaxWidth(),
        onClick = if (enabled) onClick else null
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 15.dp, vertical = 13.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(accentSoftColor)
                            .padding(horizontal = 7.dp, vertical = 2.dp)
                    ) {
                        Text(
                            text = card.tag.ifBlank { "建议" },
                            fontSize = 10.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = accentColor
                        )
                    }
                    Text(
                        text = card.title,
                        fontSize = 14.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.TextPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                }
                Text(
                    text = card.subtitle,
                    fontSize = 12.5.sp,
                    lineHeight = 18.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }
            Spacer(Modifier.width(8.dp))
            Icon(
                imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
                contentDescription = null,
                tint = VisorColors.TextMuted,
                modifier = Modifier.size(18.dp)
            )
        }
    }
}

@Composable
private fun RecentSessionPreviewCard(
    session: CompanionSessionDto,
    accentColor: Color,
    accentSoftColor: Color,
    onClick: () -> Unit
) {
    VisorCard(
        modifier = Modifier.fillMaxWidth(),
        onClick = onClick
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 15.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(5.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text(
                    text = session.title,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                if (session.topicTag.isNotBlank()) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(accentSoftColor)
                            .padding(horizontal = 7.dp, vertical = 2.dp)
                    ) {
                        Text(
                            text = session.topicTag,
                            fontSize = 10.sp,
                            fontWeight = FontWeight.Medium,
                            color = accentColor
                        )
                    }
                }
            }
            Text(
                text = session.summary.ifBlank { "共 ${session.messageCount} 条消息 · 点击继续对话" },
                fontSize = 12.5.sp,
                color = VisorColors.TextSecondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
    }
}

@Composable
private fun ActiveSessionBanner(
    session: CompanionSessionDto,
    accentColor: Color,
    accentSoftColor: Color
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(VisorColors.SurfaceMuted)
            .padding(horizontal = 12.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        if (session.topicTag.isNotBlank()) {
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(accentSoftColor)
                    .padding(horizontal = 7.dp, vertical = 2.dp)
            ) {
                Text(
                    text = session.topicTag,
                    fontSize = 10.5.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = accentColor
                )
            }
        }
        Text(
            text = session.title,
            fontSize = 12.5.sp,
            fontWeight = FontWeight.Medium,
            color = VisorColors.TextSecondary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f)
        )
    }
}

@Composable
private fun CompanionMessageBubble(
    message: CompanionMessageDto,
    spec: CompanionWorkspaceSpec,
    sending: Boolean,
    onSuggestionClick: (String) -> Unit
) {
    val isUser = message.role == CompanionMessageRole.USER.apiValue

    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = if (isUser) Alignment.End else Alignment.Start
    ) {
        Column(
            modifier = Modifier
                .clip(RoundedCornerShape(18.dp))
                .background(if (isUser) VisorColors.InkButtonBg else VisorColors.CardBg)
                .then(
                    if (!isUser) Modifier.border(0.55.dp, VisorColors.CardBorder, RoundedCornerShape(18.dp))
                    else Modifier
                )
                .padding(horizontal = 14.dp, vertical = 10.dp)
        ) {
            if (!isUser) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    modifier = Modifier.padding(bottom = 6.dp)
                ) {
                    Icon(
                        imageVector = spec.icon,
                        contentDescription = null,
                        tint = spec.accentColor,
                        modifier = Modifier.size(14.dp)
                    )
                    Text(
                        text = spec.title,
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = spec.accentColor
                    )
                }
            }
            VisorMarkdown(
                markdown = message.content,
                density = MarkdownDensity.DEFAULT,
                onDarkSurface = if (isUser) !VisorTheme.colors.isDark else null,
                textColorOverride = if (isUser) VisorColors.InkButtonFg else null,
                selectable = true
            )
            val timeText = formatTimeHHmm(message.createdAt)
            val modelLabel = if (!isUser) message.meta["model"].orEmpty() else ""
            val footerText = buildString {
                if (timeText.isNotBlank()) append(timeText)
                if (modelLabel.isNotBlank()) {
                    if (isNotEmpty()) append(" · ")
                    append(modelLabel)
                }
            }
            if (footerText.isNotBlank()) {
                Spacer(Modifier.height(4.dp))
                Text(
                    text = footerText,
                    color = if (isUser) VisorColors.InkButtonFg.copy(alpha = 0.65f) else VisorColors.TextMuted,
                    fontSize = 10.sp
                )
            }
        }

        if (!isUser && message.suggestions.isNotEmpty()) {
            Spacer(Modifier.height(8.dp))
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                message.suggestions.forEach { chipText ->
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(VisorColors.CardBg)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(999.dp))
                            .clickable(enabled = !sending) { onSuggestionClick(chipText) }
                            .padding(horizontal = 12.dp, vertical = 6.dp)
                    ) {
                        Text(
                            text = chipText,
                            fontSize = 12.sp,
                            color = VisorColors.TextPrimary,
                            maxLines = 1
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun CompanionThinkingBubble(spec: CompanionWorkspaceSpec) {
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(16.dp))
            .background(VisorColors.CardBg)
            .border(0.55.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        CircularProgressIndicator(
            modifier = Modifier.size(14.dp),
            strokeWidth = 2.dp,
            color = spec.accentColor
        )
        Text(
            text = spec.thinkingHint,
            fontSize = 12.5.sp,
            color = VisorColors.TextSecondary
        )
    }
}

@Composable
private fun CompanionSessionsSheetContent(
    spec: CompanionWorkspaceSpec,
    sessions: List<CompanionSessionDto>,
    activeSessionId: String?,
    listState: LazyListState = rememberLazyListState(),
    dismissGuard: SheetDismissGuardState? = null,
    isAtTop: () -> Boolean = { true },
    nestedScrollConnection: NestedScrollConnection? = null,
    onSelect: (String) -> Unit,
    onCreateNew: () -> Unit,
    onDelete: (String) -> Unit
) {
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.82f).dp
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(max = maxSheetHeight)
            .navigationBarsPadding()
            .imePadding()
            .then(
                if (dismissGuard != null) Modifier.observeSheetTouch(dismissGuard, onHandle = false, isAtTop = isAtTop)
                else Modifier
            )
            .padding(horizontal = 20.dp, vertical = 6.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text(
                text = "${spec.title}会话",
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary,
                modifier = Modifier.weight(1f)
            )
            Button(
                onClick = onCreateNew,
                contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                modifier = Modifier.height(32.dp),
                shape = RoundedCornerShape(999.dp),
                colors = ButtonDefaults.buttonColors(containerColor = spec.accentColor)
            ) {
                Icon(
                    imageVector = Icons.Default.Add,
                    contentDescription = null,
                    tint = Color.White,
                    modifier = Modifier.size(15.dp)
                )
                Spacer(Modifier.width(4.dp))
                Text("新对话", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = Color.White)
            }
        }

        if (sessions.isEmpty()) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(vertical = 28.dp),
                contentAlignment = Alignment.Center
            ) {
                Text(
                    text = "暂无历史会话，点击上方「新对话」开始吧",
                    fontSize = 13.sp,
                    color = VisorColors.TextMuted
                )
            }
        } else {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxWidth()
                    .weight(1f, fill = false)
                    .then(
                        if (nestedScrollConnection != null) Modifier.nestedScroll(nestedScrollConnection)
                        else Modifier
                    ),
                contentPadding = PaddingValues(bottom = 16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                items(sessions, key = { it.id }) { session ->
                    val isSelected = session.id == activeSessionId
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(if (isSelected) spec.accentSoftColor else VisorColors.SurfaceMuted)
                            .border(
                                width = if (isSelected) 1.dp else 0.5.dp,
                                color = if (isSelected) spec.accentColor.copy(alpha = 0.55f) else VisorColors.CardBorder,
                                shape = RoundedCornerShape(14.dp)
                            )
                            .clickable { onSelect(session.id) }
                            .padding(start = 14.dp, end = 6.dp, top = 11.dp, bottom = 11.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Column(
                            modifier = Modifier.weight(1f),
                            verticalArrangement = Arrangement.spacedBy(3.dp)
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp)
                            ) {
                                Text(
                                    text = session.title,
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.TextPrimary,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f, fill = false)
                                )
                                val timeText = formatTimeHHmm(session.updatedAt)
                                if (timeText.isNotBlank()) {
                                    Text(
                                        text = timeText,
                                        fontSize = 11.sp,
                                        color = VisorColors.TextMuted
                                    )
                                }
                            }
                            Text(
                                text = session.summary.ifBlank { "${session.messageCount} 条消息" },
                                fontSize = 12.sp,
                                color = VisorColors.TextSecondary,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                        IconButton(
                            onClick = { onDelete(session.id) },
                            modifier = Modifier.size(34.dp)
                        ) {
                            Icon(
                                imageVector = Icons.Default.DeleteOutline,
                                contentDescription = "删除会话",
                                tint = VisorColors.TextMuted,
                                modifier = Modifier.size(18.dp)
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun MentorGoalEditorSheetContent(
    existing: GrowthGoalDto?,
    accentColor: Color,
    saving: Boolean,
    onSave: (title: String, description: String, category: String, progress: Int) -> Unit
) {
    var title by remember(existing?.id) { mutableStateOf(existing?.title.orEmpty()) }
    var description by remember(existing?.id) { mutableStateOf(existing?.description.orEmpty()) }
    var category by remember(existing?.id) { mutableStateOf(existing?.category?.ifBlank { "能力跃迁" } ?: "能力跃迁") }
    var progress by remember(existing?.id) { mutableFloatStateOf((existing?.progress ?: 0).toFloat()) }

    val categories = listOf("能力跃迁", "架构设计", "工程效率", "产品判断", "知识学习")
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.84f).dp

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(max = maxSheetHeight)
            .navigationBarsPadding()
            .imePadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp, vertical = 8.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)
    ) {
        Text(
            text = if (existing == null) "添加学习与成长目标" else "更新目标进度",
            fontSize = 18.sp,
            fontWeight = FontWeight.Bold,
            color = VisorColors.TextPrimary
        )

        OutlinedTextField(
            value = title,
            onValueChange = { title = it },
            label = { Text("目标名称") },
            placeholder = { Text("例如：系统掌握高并发与异步调度架构") },
            singleLine = true,
            modifier = Modifier.fillMaxWidth()
        )

        OutlinedTextField(
            value = description,
            onValueChange = { description = it },
            label = { Text("衡量标准 / 阶段产出（可选）") },
            placeholder = { Text("例如：完成 3 次核心模块压测与复盘文档") },
            minLines = 2,
            maxLines = 3,
            modifier = Modifier.fillMaxWidth()
        )

        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            categories.forEach { cat ->
                val selected = category == cat
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (selected) accentColor else VisorColors.SurfaceMuted)
                        .clickable { category = cat }
                        .padding(horizontal = 11.dp, vertical = 6.dp)
                ) {
                    Text(
                        text = cat,
                        fontSize = 12.sp,
                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                        color = if (selected) Color.White else VisorColors.TextSecondary
                    )
                }
            }
        }

        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "当前完成进度",
                    fontSize = 13.sp,
                    color = VisorColors.TextSecondary,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = "${progress.roundToInt()}%",
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Bold,
                    color = accentColor
                )
            }
            Slider(
                value = progress,
                onValueChange = { progress = it },
                valueRange = 0f..100f,
                steps = 19,
                colors = SliderDefaults.colors(
                    thumbColor = accentColor,
                    activeTrackColor = accentColor
                )
            )
        }

        Button(
            onClick = { onSave(title, description, category, progress.roundToInt()) },
            enabled = title.trim().isNotEmpty() && !saving,
            modifier = Modifier
                .fillMaxWidth()
                .height(44.dp),
            shape = RoundedCornerShape(12.dp),
            colors = ButtonDefaults.buttonColors(containerColor = accentColor)
        ) {
            Text(
                text = if (saving) "正在保存到服务端…" else if (existing == null) "保存目标" else "更新进度",
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
                color = Color.White
            )
        }
        Spacer(Modifier.height(6.dp))
    }
}
