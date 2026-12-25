package com.visor.app.ui.components

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Checkbox
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.ApprovalDto
import com.visor.app.data.BlockerItemDto
import com.visor.app.data.NodeDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.theme.VisorColors

/**
 * Unified attention/triage item merging approvals, blockers, pending_review completions,
 * and local IDE sessions awaiting decisions — matching Desktop #blockerDock semantics.
 */
data class AttentionTriageItem(
    val uid: String,
    val source: String, // "approval" | "task" | "local_agent"
    val priority: String, // "P0" | "P1" | "P2"
    val blockedType: String, // waiting_approval | need_decision | pending_confirm | pending_review | execution_failed | waiting_input
    val status: String,
    val title: String,
    val projectName: String,
    val projectPath: String = "",
    val agentTool: String = "",
    val nodeId: String = "",
    val nodeName: String = "",
    val taskId: String = "",
    val subTaskId: String = "",
    val conversationId: String = "",
    val approvalId: String = "",
    val blockerId: String = "",
    val reason: String = "",
    val sinceUnix: Long = 0L,
    val durationSeconds: Long = 0L,
    val runId: String = "",
    val pendingQuestionCount: Int = 0
) {
    val isPendingReview: Boolean
        get() = status == "pending_review" || blockedType == "pending_review"

    val canBatchReview: Boolean
        get() = isPendingReview && !isManualStop && subTaskId.isNotBlank() && runId.isNotBlank()

    val isManualStop: Boolean
        get() = isPendingReview && isManualStopReason(reason)
}

data class TriageQueueState(
    val active: Boolean = false,
    val uids: List<String> = emptyList(),
    val currentUid: String = "",
    val handledUids: Set<String> = emptySet(),
    val pausedAfterFollowup: Boolean = false,
    val total: Int = 0
)

fun isManualStopReason(text: String): Boolean {
    if (text.isBlank()) return false
    return text.contains("急停") ||
        text.contains("人工移动鼠标") ||
        text.contains("交还控制权")
}

private fun triagePriorityRank(prio: String): Int = when (prio.uppercase()) {
    "P0" -> 0
    "P1" -> 1
    "P2" -> 2
    else -> 9
}

internal fun AttentionTriageItem.stillReviewable(tasks: List<TaskDto>): Boolean {
    val task = tasks.singleOrNull { it.id == taskId } ?: return false
    val sub = task.subtasks.singleOrNull { it.id == subTaskId } ?: return false
    return canBatchReview && task.status !in setOf("done", "cancelled") &&
        sub.status == "pending_review" && sub.nodeId == nodeId && sub.latestRunId == runId &&
        !isManualStopReason(sub.summary) && sub.summary.ifBlank { task.blockedReason.ifBlank { task.description } }
            .ifBlank { "节点已执行完成，请确认产出结果" } == reason
}

fun buildAttentionTriageItems(
    blockers: List<BlockerItemDto>,
    pendingApprovals: List<ApprovalDto>,
    tasks: List<TaskDto>,
    nodes: List<NodeDto>,
    nowUnix: Long = System.currentTimeMillis() / 1000L
): List<AttentionTriageItem> {
    val out = ArrayList<AttentionTriageItem>()
    val seenUids = HashSet<String>()
    val blockerBySub = blockers.filter { it.subTaskId.isNotBlank() }.associateBy { it.subTaskId }
    val blockerByTask = blockers.filter { it.taskId.isNotBlank() && it.subTaskId.isBlank() }.associateBy { it.taskId }
    val blockerByConv = blockers
        .filter { it.nodeId.isNotBlank() && it.conversationId.isNotBlank() }
        .associateBy { "${it.nodeId}:${it.conversationId}" }
    val usedBlockerIds = HashSet<String>()

    // 1. P0 Pending Approvals
    val approvals = pendingApprovals.filter { it.status == "pending" && it.id.isNotBlank() }
    for (apr in approvals) {
        val uid = "approval:${apr.id}"
        if (!seenUids.add(uid)) continue
        val linked = blockers.firstOrNull { it.approvalId == apr.id }
            ?: (blockerBySub[apr.subTaskId] ?: blockerByTask[apr.taskId])?.takeIf { it.status == "waiting_approval" }
        if (linked != null) usedBlockerIds.add(linked.id)
        val task = tasks.firstOrNull { it.id == apr.taskId }
        val since = if (apr.createdAt > 0L) apr.createdAt else (linked?.blockedSince ?: nowUnix)
        out.add(
            AttentionTriageItem(
                uid = uid,
                source = "approval",
                priority = "P0",
                blockedType = "waiting_approval",
                status = "waiting_approval",
                title = task?.cleanTitle?.ifBlank { task.title } ?: apr.description.ifBlank { apr.toolName.ifBlank { "高危操作审批" } },
                projectName = task?.projectName?.ifBlank { linked?.projectName.orEmpty() }.orEmpty().ifBlank { "未归类项目" },
                projectPath = task?.projectPath.orEmpty(),
                agentTool = apr.toolName,
                nodeId = apr.nodeId,
                nodeName = apr.nodeName,
                taskId = apr.taskId,
                subTaskId = apr.subTaskId,
                approvalId = apr.id,
                blockerId = linked?.id.orEmpty(),
                reason = "等待授权：${apr.commandPreview.ifBlank { apr.description }.ifBlank { "高危操作" }}",
                sinceUnix = since,
                durationSeconds = (nowUnix - since).coerceAtLeast(0L)
            )
        )
    }

    // 2. Local IDE sessions awaiting decision / blocked / manually marked attention
    for (node in nodes) {
        for (ag in node.localAgents) {
            val manual = ag.manualStatus.lowercase()
            if (manual == "done" || manual == "archived") continue
            val hasQs = ag.pendingQuestions.isNotEmpty()
            val isAttention = hasQs || ag.isBlocked || ag.blocked || ag.status == "blocked" || manual == "attention"
            if (!isAttention) continue
            val uid = "local:${node.id}:${ag.id}"
            if (!seenUids.add(uid)) continue
            val linked = blockerByConv["${node.id}:${ag.id}"]
            if (linked != null) usedBlockerIds.add(linked.id)
            val since = when {
                linked != null && linked.blockedSince > 0L -> linked.blockedSince
                ag.updatedAt > 0L -> ag.updatedAt
                else -> nowUnix
            }
            out.add(
                AttentionTriageItem(
                    uid = uid,
                    source = "local_agent",
                    priority = if (hasQs) "P1" else if (manual == "attention" && !ag.isBlocked && !ag.blocked) "P2" else "P1",
                    blockedType = if (hasQs) "need_decision" else "waiting_input",
                    status = ag.status.ifBlank { "blocked" },
                    title = ag.cleanTitle.ifBlank { ag.title }.ifBlank { "本机 Agent 会话" },
                    projectName = ag.project.ifBlank { "未归类项目" },
                    projectPath = ag.projectPath,
                    agentTool = ag.agent,
                    nodeId = node.id,
                    nodeName = node.name,
                    conversationId = ag.id,
                    blockerId = linked?.id.orEmpty(),
                    reason = ag.blockedReason.ifBlank { linked?.blockedReason.orEmpty() }.ifBlank {
                        if (hasQs) "Agent 正在等待你确认方案决策" else ag.summary.ifBlank { "等待你查看或补充输入" }
                    },
                    sinceUnix = since,
                    durationSeconds = (nowUnix - since).coerceAtLeast(0L),
                    pendingQuestionCount = ag.pendingQuestions.size
                )
            )
        }
    }

    // 3. Dispatched tasks in pending_confirm / blocked / failed / pending_review
    for (t in tasks) {
        if (t.kind == "manual" || t.status == "done" || t.status == "cancelled") continue
        val actionable = setOf("waiting_approval", "blocked", "failed", "pending_review")
        // Confirmation is task-wide. All other decisions belong to an individual subtask.
        val targets: List<SubTaskDto?> = when {
            t.status == "pending_confirm" -> listOf(t.subtasks.singleOrNull())
            else -> t.subtasks.filter { it.status in actionable }.ifEmpty {
                if (t.status in actionable) listOf(null) else emptyList()
            }
        }
        for (sub in targets) {
            val effectiveStatus = if (t.status == "pending_confirm") t.status else sub?.status ?: t.status
            if (effectiveStatus == "waiting_approval" && approvals.any { apr ->
                    if (sub == null) apr.taskId == t.id
                    else apr.subTaskId == sub.id || (apr.subTaskId.isBlank() && apr.taskId == t.id && t.subtasks.size == 1)
                }) continue
            val uid = if (sub != null && t.subtasks.size > 1) "sub:${sub.id}" else "task:${t.id}"
            if (!seenUids.add(uid)) continue
            val linked = sub?.let { blockerBySub[it.id] } ?: blockerByTask[t.id]?.takeIf {
                targets.size == 1 && (sub == null || it.nodeId.isBlank() || it.nodeId == sub.nodeId)
            }
            if (linked != null) usedBlockerIds.add(linked.id)
            val prio = when (effectiveStatus) {
                "waiting_approval" -> "P0"
                "pending_review" -> "P2"
                else -> "P1"
            }
            val bType = when (effectiveStatus) {
                "waiting_approval" -> "waiting_approval"
                "pending_confirm" -> "pending_confirm"
                "blocked" -> "waiting_input"
                "failed" -> "execution_failed"
                "pending_review" -> "pending_review"
                else -> "waiting_input"
            }
            val since = when {
                linked != null && linked.blockedSince > 0L -> linked.blockedSince
                sub != null && sub.updatedAt > 0L -> sub.updatedAt
                t.updatedAt > 0L -> t.updatedAt
                else -> t.createdAt.takeIf { it > 0L } ?: nowUnix
            }
            val reason = when (effectiveStatus) {
                "pending_review" -> sub?.summary?.ifBlank { t.blockedReason.ifBlank { t.description } }.orEmpty().ifBlank { "节点已执行完成，请确认产出结果" }
                "failed" -> sub?.errorMessage?.ifBlank { sub.summary }.orEmpty().ifBlank { "任务执行失败，等待排查或重试" }
                "pending_confirm" -> t.description.ifBlank { "等待你确认后派发执行" }
                else -> sub?.blockedReason.orEmpty().ifBlank { sub?.errorMessage.orEmpty() }
                    .ifBlank { linked?.blockedReason.orEmpty() }.ifBlank { t.blockedReason }
                    .ifBlank { sub?.summary.orEmpty() }.ifBlank { "等待你介入处理" }
            }
            out.add(
                AttentionTriageItem(
                    uid = uid,
                    source = "task",
                    priority = prio,
                    blockedType = bType,
                    status = effectiveStatus,
                    title = t.cleanTitle.ifBlank { t.title }.ifBlank { "未命名任务" },
                    projectName = t.projectName.ifBlank { linked?.projectName.orEmpty() }.ifBlank { "未归类项目" },
                    projectPath = t.projectPath.ifBlank { sub?.workingDir.orEmpty() },
                    agentTool = t.agentTool.ifBlank { sub?.agentTool.orEmpty() },
                    nodeId = sub?.nodeId.orEmpty().ifBlank { linked?.nodeId.orEmpty() },
                    nodeName = sub?.nodeName.orEmpty().ifBlank { nodes.firstOrNull { it.id == sub?.nodeId }?.name.orEmpty() }
                        .ifBlank { linked?.nodeName.orEmpty() },
                    taskId = t.id,
                    subTaskId = sub?.id.orEmpty(),
                    runId = sub?.latestRunId.orEmpty(),
                    conversationId = sub?.conversationId.orEmpty(),
                    blockerId = linked?.id.orEmpty(),
                    reason = reason,
                    sinceUnix = since,
                    durationSeconds = (nowUnix - since).coerceAtLeast(0L)
                )
            )
        }
    }

    // 4. Any remaining persisted blockers not yet represented
    for (b in blockers) {
        if (b.id in usedBlockerIds) continue
        val owner = tasks.firstOrNull { it.id == b.taskId }
        if (owner?.status in setOf("done", "cancelled")) continue
        if (b.taskId.isNotBlank() && b.subTaskId.isBlank() && out.any { it.taskId == b.taskId }) continue
        if (owner?.subtasks?.any { it.id == b.subTaskId && it.status in setOf("done", "cancelled") } == true) continue
        val uid = if (b.kind == "local_session" && b.nodeId.isNotBlank() && b.conversationId.isNotBlank()) {
            "local:${b.nodeId}:${b.conversationId}"
        } else if (b.subTaskId.isNotBlank()) {
            if (out.any { it.subTaskId == b.subTaskId }) continue
            "sub:${b.subTaskId}"
        } else if (b.taskId.isNotBlank()) {
            "task:${b.taskId}"
        } else {
            "blocker:${b.id}"
        }
        if (!seenUids.add(uid)) continue
        val prio = when {
            b.waitingOn == "user_approval" || b.status == "waiting_approval" -> "P0"
            b.status == "pending_review" -> "P2"
            else -> "P1"
        }
        val bType = when {
            b.waitingOn == "user_approval" || b.status == "waiting_approval" -> "waiting_approval"
            b.status == "pending_review" -> "pending_review"
            b.status == "failed" -> "execution_failed"
            else -> "waiting_input"
        }
        val since = b.blockedSince.takeIf { it > 0L } ?: b.updatedAt.takeIf { it > 0L } ?: nowUnix
        out.add(
            AttentionTriageItem(
                uid = uid,
                source = if (b.kind == "local_session") "local_agent" else "task",
                priority = prio,
                blockedType = bType,
                status = b.status,
                title = b.sessionTitle.ifBlank { "未命名会话" },
                projectName = b.projectName.ifBlank { "未归类项目" },
                projectPath = b.projectPath,
                agentTool = b.agentTool,
                nodeId = b.nodeId,
                nodeName = b.nodeName,
                taskId = b.taskId,
                subTaskId = b.subTaskId,
                conversationId = b.conversationId,
                approvalId = b.approvalId,
                blockerId = b.id,
                reason = b.blockedReason.ifBlank { "任务处于阻塞态，等待处理" },
                sinceUnix = since,
                durationSeconds = b.blockedDurationSeconds.takeIf { it > 0L } ?: (nowUnix - since).coerceAtLeast(0L)
            )
        )
    }

    return out.sortedWith(
        compareBy<AttentionTriageItem> { triagePriorityRank(it.priority) }
            .thenByDescending { it.durationSeconds }
            .thenBy { it.sinceUnix }
            .thenBy { it.uid }
    )
}

/**
 * Linear-inspired compact queue progress bar pinned at the top of ThreadScreen and
 * AntigravityDetailBottomSheet when triaging attention items one-by-one.
 */
@Composable
fun TriageQueueBar(
    queue: TriageQueueState,
    liveItems: List<AttentionTriageItem>,
    onStep: (Int) -> Unit,
    onExit: () -> Unit,
    modifier: Modifier = Modifier
) {
    if (!queue.active) return
    val remaining = remember(queue.uids, queue.handledUids, liveItems) {
        val byUid = liveItems.associateBy { it.uid }
        val ordered = ArrayList<AttentionTriageItem>()
        val seen = HashSet<String>()
        for (uid in queue.uids) {
            if (uid in queue.handledUids || !seen.add(uid)) continue
            byUid[uid]?.let { ordered.add(it) }
        }
        for (item in liveItems) {
            if (item.uid in queue.handledUids || !seen.add(item.uid)) continue
            ordered.add(item)
        }
        ordered
    }
    val handledCount = queue.handledUids.size
    val curIdx = remaining.indexOfFirst { it.uid == queue.currentUid }
    val total = maxOf(queue.total, handledCount + remaining.size, 1)
    val stepNum = (handledCount + if (curIdx >= 0) curIdx + 1 else 1).coerceIn(1, total)
    val curItem = if (curIdx >= 0) remaining[curIdx] else liveItems.firstOrNull { it.uid == queue.currentUid }
    val targetFraction = ((handledCount + if (curIdx >= 0) 0.35f else 1f) / total.toFloat()).coerceIn(0.08f, 1f)
    val animatedProgress by animateFloatAsState(
        targetValue = targetFraction,
        animationSpec = tween(durationMillis = 220),
        label = "triageProgress"
    )
    val canStep = remaining.size > 1

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(VisorColors.PrimarySoft.copy(alpha = 0.45f))
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 14.dp, vertical = 7.dp),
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
                text = "逐条处理",
                fontSize = 12.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary
            )
            Box(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(VisorColors.CardBg)
                    .border(0.8.dp, VisorColors.CardBorder, RoundedCornerShape(999.dp))
                    .padding(horizontal = 7.dp, vertical = 1.dp)
            ) {
                Text(
                    text = "$stepNum / $total",
                    fontSize = 11.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.Primary
                )
            }
            curItem?.priority?.takeIf { it.isNotBlank() }?.let { prio ->
                val (bg, fg) = when (prio) {
                    "P0" -> VisorColors.CoralSoft to VisorColors.Coral
                    "P1" -> VisorColors.AmberSoft to VisorColors.Amber
                    else -> VisorColors.SurfaceMuted to VisorColors.TextSecondary
                }
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(bg)
                        .padding(horizontal = 6.dp, vertical = 1.dp)
                ) {
                    Text(prio, fontSize = 10.sp, fontWeight = FontWeight.Bold, color = fg)
                }
            }
            Text(
                text = when {
                    queue.pausedAfterFollowup -> "已追问 · 点跳过继续"
                    remaining.size > 1 -> "确认后切下一条"
                    else -> "最后一条"
                },
                fontSize = 11.sp,
                color = VisorColors.TextSecondary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f)
            )
            OutlinedButton(
                onClick = { onStep(1) },
                enabled = canStep,
                contentPadding = PaddingValues(horizontal = 9.dp, vertical = 0.dp),
                modifier = Modifier.height(26.dp),
                shape = RoundedCornerShape(999.dp),
                border = BorderStroke(0.8.dp, VisorColors.CardBorder)
            ) {
                Text("跳过 ›", fontSize = 11.sp, color = VisorColors.TextPrimary)
            }
            Text(
                text = "退出",
                fontSize = 11.sp,
                color = VisorColors.TextSecondary,
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .clickable(onClick = onExit)
                    .padding(horizontal = 6.dp, vertical = 4.dp)
            )
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(2.dp)
                .background(VisorColors.CardBorder.copy(alpha = 0.6f))
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth(animatedProgress)
                    .fillMaxHeight()
                    .background(VisorColors.Primary)
            )
        }
    }
}

private enum class InboxFilter(val label: String) {
    ALL("全部"), ACTION("需介入"), REVIEW("待验收")
}

private val AttentionTriageItem.filter: InboxFilter
    get() = if (isPendingReview && !isManualStop) InboxFilter.REVIEW else InboxFilter.ACTION

private val AttentionTriageItem.label: String
    get() = when {
        isManualStop -> "已急停"
        isPendingReview -> "待验收"
        blockedType == "waiting_approval" -> "待审批"
        blockedType == "pending_confirm" -> "待派发"
        blockedType == "execution_failed" -> "执行失败"
        pendingQuestionCount > 0 -> "待决策"
        else -> "待处理"
    }

private val AttentionTriageItem.contextLine: String
    get() = listOf(nodeName.ifBlank { nodeId }, projectName.takeUnless { it == "未归类项目" }.orEmpty())
        .filter { it.isNotBlank() }.joinToString(" · ")

// The home list owns scrolling. Keep the initial selection short enough to see running work.
@Composable
fun BlockerAggregationCard(
    items: List<AttentionTriageItem>,
    resolvingIds: Set<String>,
    reviewingIds: Set<String>,
    onStartTriage: () -> Unit,
    onOpenItem: (AttentionTriageItem) -> Unit,
    onApproveSubTask: (String) -> Unit,
    onDecideApproval: (String, Boolean) -> Unit,
    onConfirmTask: (String) -> Unit,
    onResolveBlocker: (String) -> Unit,
    onBatchApproveReviews: (List<AttentionTriageItem>) -> Unit,
    modifier: Modifier = Modifier
) {
    if (items.isEmpty()) return
    val reviews = items.filter { it.filter == InboxFilter.REVIEW }
    val batch = reviews.filter { it.canBatchReview }
    var filter by remember { mutableStateOf(InboxFilter.ALL) }
    var expanded by remember(filter) { mutableStateOf(false) }
    var selection by remember { mutableStateOf<List<AttentionTriageItem>?>(null) }
    var approval by remember { mutableStateOf<AttentionTriageItem?>(null) }
    val mixed = reviews.isNotEmpty() && reviews.size < items.size
    LaunchedEffect(mixed) { if (!mixed) filter = InboxFilter.ALL }
    val visible = if (!mixed || filter == InboxFilter.ALL) items else items.filter { it.filter == filter }
    val shown = if (expanded) visible else visible.take(2)
    Column(modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(VisorColors.CardBg)
        .border(0.8.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 4.dp),
            verticalAlignment = Alignment.CenterVertically) {
            Text("待你处理 ${items.size}", fontWeight = FontWeight.Bold, fontSize = 15.sp,
                color = VisorColors.TextPrimary, modifier = Modifier.weight(1f))
            if (batch.size > 1 && filter != InboxFilter.ACTION) {
                InboxLink("批量验收", enabled = reviewingIds.isEmpty()) { selection = batch }
            }
            if (items.size > 1 && filter == InboxFilter.ALL) InboxLink("逐条处理 ›", color = VisorColors.TextSecondary, onClick = onStartTriage)
        }
        if (mixed) {
            Row(Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 6.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                InboxFilter.entries.forEach { option ->
                    val count = when (option) {
                        InboxFilter.ALL -> items.size
                        InboxFilter.ACTION -> items.size - reviews.size
                        InboxFilter.REVIEW -> reviews.size
                    }
                    val active = filter == option
                    Text("${option.label} $count", fontSize = 12.sp, fontWeight = FontWeight.Medium,
                        color = if (active) VisorColors.Primary else VisorColors.TextSecondary,
                        modifier = Modifier.clip(RoundedCornerShape(99.dp))
                            .background(if (active) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .selectable(active, onClick = { filter = option })
                            .padding(horizontal = 10.dp, vertical = 7.dp))
                }
            }
        }
        shown.forEach { item ->
            key(item.uid) {
                HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)
                val color = when {
                    item.priority == "P0" || item.status == "failed" -> VisorColors.Coral
                    item.filter == InboxFilter.REVIEW -> VisorColors.Emerald
                    else -> VisorColors.Amber
                }
                Column(Modifier.fillMaxWidth().clickable { onOpenItem(item) }
                    .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(item.label, color = color, fontWeight = FontWeight.SemiBold, fontSize = 12.sp)
                        Text(item.title, fontWeight = FontWeight.SemiBold, fontSize = 14.sp, maxLines = 1,
                            overflow = TextOverflow.Ellipsis, color = VisorColors.TextPrimary, modifier = Modifier.weight(1f))
                    }
                    Text(item.reason, maxLines = 2, overflow = TextOverflow.Ellipsis, fontSize = 13.sp, lineHeight = 18.sp,
                        color = if (item.status == "failed") color else VisorColors.TextSecondary)
                    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        Text(item.contextLine, modifier = Modifier.weight(1f), fontSize = 12.sp, maxLines = 1,
                            overflow = TextOverflow.Ellipsis, color = VisorColors.TextMuted)
                        val open = when {
                            item.source == "approval" -> "查看会话"
                            item.isPendingReview -> "查看结果"
                            item.status == "failed" -> "查看并重试"
                            item.pendingQuestionCount > 0 -> "立即决策"
                            else -> "查看详情"
                        }
                        InboxLink(open) { onOpenItem(item) }
                        when {
                            item.source == "approval" -> InboxLink("审批", color) { approval = item }
                            item.status == "pending_confirm" && item.taskId.isNotBlank() ->
                                InboxLink("立即派发") { onConfirmTask(item.taskId) }
                            item.isPendingReview && item.subTaskId.isNotBlank() -> {
                                val busy = item.subTaskId in reviewingIds
                                InboxLink(if (busy) "处理中…" else if (item.isManualStop) "知道了" else "验收通过",
                                    VisorColors.Emerald, !busy) { onApproveSubTask(item.subTaskId) }
                            }
                            item.blockerId.isNotBlank() && item.approvalId.isBlank() ->
                                InboxLink("标记处理", VisorColors.TextSecondary, item.blockerId !in resolvingIds) {
                                    onResolveBlocker(item.blockerId)
                                }
                        }
                    }
                }
            }
        }
        if (visible.size > 2) {
            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)
            Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                InboxLink(if (expanded) "收起 ↑" else "查看其余 ${visible.size - 2} 项 ↓") { expanded = !expanded }
            }
        }
    }
    selection?.let { snapshot ->
        BatchReviewDialog(snapshot, batch, onDismiss = { selection = null }) { selected ->
            selection = null
            onBatchApproveReviews(selected)
        }
    }
    approval?.let { item ->
        val current = items.any { it.approvalId == item.approvalId && it.reason == item.reason }
        AlertDialog(onDismissRequest = { approval = null }, title = { Text("确认高危操作") },
            text = { Text(if (current) "${item.title}\n${item.contextLine}\n${item.reason}" else "审批已更新，请重新查看",
                modifier = Modifier.heightIn(max = 260.dp).verticalScroll(rememberScrollState())) },
            confirmButton = {
                TextButton(enabled = current, onClick = { approval = null; onDecideApproval(item.approvalId, true) }) { Text("允许继续") }
            },
            dismissButton = {
                TextButton(onClick = { approval = null; if (current) onDecideApproval(item.approvalId, false) }) {
                    Text(if (current) "拒绝中止" else "关闭")
                }
            })
    }
}

@Composable
private fun InboxLink(label: String, color: Color = VisorColors.Primary, enabled: Boolean = true, onClick: () -> Unit) {
    Text(label, color = if (enabled) color else VisorColors.TextMuted, fontSize = 13.sp,
        fontWeight = FontWeight.SemiBold, modifier = Modifier.clickable(enabled = enabled, onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 9.dp))
}

@Composable
private fun BatchReviewDialog(
    snapshot: List<AttentionTriageItem>,
    live: List<AttentionTriageItem>,
    onDismiss: () -> Unit,
    onConfirm: (List<AttentionTriageItem>) -> Unit
) {
    var checked by remember { mutableStateOf(emptySet<String>()) }
    val current = live.associateBy { it.uid }
    val valid = snapshot.filter { old ->
        val item = current[old.uid]
        item != null && item.taskId == old.taskId && item.subTaskId == old.subTaskId &&
            item.nodeId == old.nodeId && item.runId == old.runId && item.reason == old.reason
    }
    val selected = valid.filter { it.uid in checked }
    AlertDialog(onDismissRequest = onDismiss,
        title = { Text("选择要验收的结果", fontSize = 18.sp) },
        text = {
            Column {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Text("已选 ${selected.size} / ${valid.size}", modifier = Modifier.weight(1f))
                    val all = selected.size == valid.size
                    InboxLink(if (all) "清空选择" else "全选", enabled = valid.isNotEmpty()) {
                        checked = if (all) emptySet() else valid.map { it.uid }.toSet()
                    }
                }
                Column(Modifier.heightIn(max = 280.dp).verticalScroll(rememberScrollState())) {
                    snapshot.forEach { item ->
                        val enabled = item in valid
                        val selectedItem = enabled && item.uid in checked
                        HorizontalDivider(color = VisorColors.CardBorder)
                        Row(Modifier.fillMaxWidth().toggleable(selectedItem, enabled = enabled) { value ->
                            checked = if (value) checked + item.uid else checked - item.uid
                        }.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            Checkbox(checked = selectedItem, enabled = enabled, onCheckedChange = null)
                            Column {
                                Text(item.title, fontWeight = FontWeight.SemiBold)
                                Text(item.contextLine, fontSize = 12.sp, color = VisorColors.TextSecondary)
                                Text(if (enabled) item.reason else "结果已更新，已排除", fontSize = 13.sp)
                            }
                        }
                    }
                }
            }
        },
        confirmButton = { TextButton(enabled = selected.isNotEmpty(), onClick = { onConfirm(selected) }) {
            Text("通过所选 ${selected.size} 项")
        } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("取消") } })
}
