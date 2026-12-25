package com.visor.app.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.NodeDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.HomeReceipt
import com.visor.app.ui.components.UnifiedTaskCatalog
import com.visor.app.ui.components.deliveryLabel
import com.visor.app.ui.components.progressCounts
import com.visor.app.ui.theme.VisorColors

internal fun TaskDto.destinationCount(): String {
    val computers = subtasks.map { it.nodeId }.filter(String::isNotBlank).distinct()
    return if (computers.size == subtasks.size) "${computers.size} 台电脑" else "${subtasks.size} 个子任务"
}

internal fun SubTaskDto.receiptLabel(node: NodeDto?, dispatchIssue: Boolean): String = when {
    status == "queued" && node?.status == "offline" -> "离线排队"
    status == "queued" && dispatchIssue -> "派发异常"
    status == "dispatched" && dispatchIssue && latestRunId.isBlank() -> "派发异常"
    else -> deliveryLabel()
}

@Composable
internal fun RecentDispatches(
    receipts: List<Pair<HomeReceipt, TaskDto>>,
    nodes: List<NodeDto>,
    onOpen: (TaskDto, SubTaskDto?) -> Unit,
    onDismiss: () -> Unit
) {
    val newest = receipts.first().first.taskId
    var expanded by rememberSaveable(newest) { mutableStateOf(false) }
    val shape = RoundedCornerShape(16.dp)
    Column(Modifier.fillMaxWidth().clip(shape).background(VisorColors.CardBg)
        .border(0.7.dp, VisorColors.Primary.copy(alpha = .36f), shape)
        .padding(start = 14.dp, end = 12.dp, bottom = 6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text("最近派发", color = VisorColors.Primary, fontSize = 13.sp,
                fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
            if (receipts.size > 1) {
                Text(if (expanded) "收起" else "另 ${receipts.size - 1} 项 ↓", fontSize = 13.sp,
                    color = VisorColors.TextSecondary, modifier = Modifier.clickable { expanded = !expanded }
                        .padding(horizontal = 12.dp, vertical = 12.dp))
            }
            Box(Modifier.size(40.dp).clickable(onClick = onDismiss), contentAlignment = Alignment.Center) {
                Icon(Icons.Default.Close, "隐藏最近派发", tint = VisorColors.TextMuted, modifier = Modifier.size(16.dp))
            }
        }
        for ((index, pair) in receipts.withIndex()) {
            if (index > 0 && !expanded) break
            val (receipt, task) = pair
            if (index > 0) HorizontalDivider(color = VisorColors.CardBorder, modifier = Modifier.padding(vertical = 8.dp))
            val title = task.cleanTitle.ifBlank { task.title }.ifBlank { "新任务" }
            val meta = listOf(task.projectName, formatTimeHHmm(task.createdAt)).filter(String::isNotBlank)
            Text(title, fontWeight = FontWeight.SemiBold, fontSize = 15.sp, maxLines = 2,
                overflow = TextOverflow.Ellipsis, color = VisorColors.TextPrimary)
            if (meta.isNotEmpty()) Text(meta.joinToString(" · "), fontSize = 12.sp,
                color = VisorColors.TextSecondary, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (task.subtasks.isEmpty() || task.status == "pending_confirm") {
                Text(if (task.status == "pending_confirm") "待确认派发 ›" else "查看任务 ›",
                    color = VisorColors.Primary, fontSize = 14.sp,
                    modifier = Modifier.fillMaxWidth().clickable { onOpen(task, task.subtasks.singleOrNull()) }
                        .padding(vertical = 12.dp))
            } else {
                ComputerRows(task, nodes, receipt.dispatchIssues) { onOpen(task, it) }
            }
        }
    }
}

@Composable
internal fun ComputerRows(
    task: TaskDto,
    nodes: List<NodeDto>,
    issues: Set<String> = emptySet(),
    onOpenSub: (SubTaskDto) -> Unit
) {
    var expanded by rememberSaveable(task.id) { mutableStateOf(false) }
    val subs = task.subtasks
    if (subs.size > 3) {
        Text(task.progressCounts(), color = VisorColors.TextSecondary, fontSize = 12.sp)
    }
    for ((index, sub) in subs.withIndex()) {
        if (!expanded && index >= 3) break
        val node = nodes.firstOrNull { it.id == sub.nodeId }
        val name = sub.nodeName.ifBlank { node?.name.orEmpty() }.ifBlank { "电脑 ${index + 1}" }
        val tool = sub.agentTool.ifBlank { task.agentTool }.takeUnless { it == "auto" }.orEmpty()
        val label = sub.receiptLabel(node, sub.id in issues)
        val color = when (label) {
            "派发异常", "需处理" -> VisorColors.Coral
            "待审批", "待验收", "待派发" -> VisorColors.Amber
            "执行中" -> VisorColors.Primary
            "已完成" -> VisorColors.Emerald
            else -> VisorColors.TextSecondary
        }
        val title = if (subs.size > 1) "${index + 1} · $name" else name
        Row(Modifier.fillMaxWidth().heightIn(min = 44.dp).clickable { onOpenSub(sub) },
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(listOf(title, UnifiedTaskCatalog.toolLabel(tool)).filter(String::isNotBlank).joinToString(" · "),
                color = VisorColors.TextPrimary, fontSize = 13.sp, maxLines = 2,
                overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            Text("$label  ›", fontSize = 13.sp, color = color, fontWeight = FontWeight.Medium)
        }
    }
    if (subs.size > 3) {
        Text(if (expanded) "收起" else "查看全部 ${subs.size} 项 ↓", fontSize = 13.sp, color = VisorColors.Primary,
            modifier = Modifier.clickable { expanded = !expanded }.padding(vertical = 10.dp))
    }
}
