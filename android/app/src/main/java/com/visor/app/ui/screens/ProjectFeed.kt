package com.visor.app.ui.screens

import com.visor.app.data.ApprovalDto
import com.visor.app.data.ProjectDetailResponse
import com.visor.app.data.ProjectLocalAgentDto
import com.visor.app.data.ProjectOverviewItemDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto

internal enum class ProjectFilter(val label: String) {
    ALL("全部"), ACTION("需处理"), RUNNING("执行中"), QUEUED("等待中"), HISTORY("历史")
}

internal sealed class ProjectConvEntry(val key: String, val status: String, val updated: Long) {
    class TaskEntry(val task: TaskDto, val sub: SubTaskDto?) : ProjectConvEntry(
        "task:${task.id}:${sub?.id.orEmpty()}",
        if (task.status in setOf("cancelled", "done", "pending_confirm")) task.status else sub?.status ?: task.status,
        sub?.updatedAt?.takeIf { it > 0 } ?: task.updatedAt.takeIf { it > 0 } ?: task.createdAt
    )
    class AgentEntry(val agent: ProjectLocalAgentDto) :
        ProjectConvEntry("session:${agent.nodeId}:${agent.id}", agent.status, agent.updatedAt)

    val title: String get() = when (this) {
        is TaskEntry -> task.cleanTitle.ifBlank { task.title }.ifBlank { "未命名任务" }
        is AgentEntry -> agent.cleanTitle.ifBlank { agent.title }.ifBlank { "本机会话" }
    }
    val computer: String get() = when (this) {
        is TaskEntry -> sub?.nodeName.orEmpty().ifBlank { sub?.nodeId.orEmpty() }
        is AgentEntry -> agent.nodeName.ifBlank { agent.nodeId }
    }
    val filter: ProjectFilter get() = when (status) {
        "waiting_approval", "pending_confirm", "blocked", "failed", "pending_review" -> ProjectFilter.ACTION
        "running", "in_progress" -> ProjectFilter.RUNNING
        "queued", "dispatched" -> ProjectFilter.QUEUED
        else -> ProjectFilter.HISTORY
    }
    val resumable: Boolean get() = updated > 0 && when (this) {
        is TaskEntry -> status == "done" && sub?.status == "done" && sub.id.isNotBlank() &&
            sub.nodeId.isNotBlank() && task.id.isNotBlank()
        is AgentEntry -> status == "idle" && agent.id.isNotBlank() && agent.nodeId.isNotBlank()
    }
}

internal fun projectEntries(detail: ProjectDetailResponse): List<ProjectConvEntry> {
    val rows = buildList {
        for (task in detail.tasks) {
            if (task.kind == "manual") continue
            if (task.subtasks.isEmpty() || task.status == "pending_confirm") {
                add(ProjectConvEntry.TaskEntry(task, task.subtasks.singleOrNull()))
            } else {
                task.subtasks.forEach { add(ProjectConvEntry.TaskEntry(task, it)) }
            }
        }
        detail.localAgents.forEach { add(ProjectConvEntry.AgentEntry(it)) }
    }
    return rows.distinctBy { it.key }.sortedWith(
        compareBy<ProjectConvEntry> { it.filter.ordinal }
            .thenBy { when (it.status) {
                "waiting_approval" -> 0
                "blocked", "failed" -> 1
                else -> 2
            } }
            .thenByDescending { it.updated }
    )
}

internal fun ProjectDetailResponse.pendingProjectApprovals(live: List<ApprovalDto>): List<ApprovalDto> {
    val ids = tasks.map { it.id }.filter { it.isNotBlank() }.toSet()
    return (live.filter { it.taskId in ids } + approvals)
        .distinctBy { it.id }.filter { it.status == "pending" && it.id.isNotBlank() }
}

internal fun ProjectOverviewItemDto.needsAttention() =
    attentionCount > 0 || health in setOf("blocked", "attention") ||
        pendingReviewCount + pendingConfirmCount + failedCount + waitingApprovalCount > 0
