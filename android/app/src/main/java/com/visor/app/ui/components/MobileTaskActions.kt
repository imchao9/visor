package com.visor.app.ui.components

import com.visor.app.data.ApprovalDto
import com.visor.app.data.AttachmentPreviewTarget
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.RunDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.data.ThreadMessageDto
import com.visor.app.ui.ThreadTarget

internal fun List<ApprovalDto>.forSubtask(task: TaskDto, sub: SubTaskDto?): ApprovalDto? {
    if (sub == null || sub.id.isBlank()) return null
    val candidates = filter {
        it.id.isNotBlank() && it.status == "pending" &&
            (it.taskId.isBlank() || it.taskId == task.id) &&
            (it.nodeId.isBlank() || it.nodeId == sub.nodeId) &&
            (it.runId.isBlank() || sub.latestRunId.isBlank() || it.runId == sub.latestRunId)
    }
    return candidates.firstOrNull { it.subTaskId == sub.id }
        ?: candidates.singleOrNull {
            it.subTaskId.isBlank() && it.taskId == task.id && task.subtasks.singleOrNull()?.id == sub.id
        }
}

internal fun SubTaskDto.threadTarget(parentId: String) =
    ThreadTarget(nodeId, nodeName.ifBlank { nodeId }, nodeRoleTag.ifBlank { "技术" }, parentId, id)

internal val SubTaskDto.recipient: String
    get() = listOf(agentTool.takeUnless { it == "auto" }.orEmpty(), nodeName.ifBlank { nodeId })
        .filter(String::isNotBlank).joinToString(" · ")

internal val SubTaskDto.busy: Boolean
    get() = status in setOf("running", "dispatched", "queued", "waiting_approval")

internal enum class FollowUpAction { WAIT, SEND, REVIEW }

internal fun followUpAction(target: ThreadTarget, originalRun: String, fresh: TaskDto): FollowUpAction {
    val sub = fresh.subtasks.singleOrNull { it.id == target.subTaskId } ?: return FollowUpAction.REVIEW
    if (target.taskId != fresh.id || sub.nodeId != target.nodeId || target.nodeId.isBlank() ||
        originalRun.isNotBlank() && originalRun != sub.latestRunId) return FollowUpAction.REVIEW
    return when {
        sub.busy -> FollowUpAction.WAIT
        sub.status == "done" -> FollowUpAction.SEND
        else -> FollowUpAction.REVIEW
    }
}

internal fun threadFiles(
    target: ThreadTarget, sub: SubTaskDto?, messages: List<ThreadMessageDto>, runs: List<RunDto>
): List<AttachmentPreviewTarget> {
    val files = mutableListOf<AttachmentPreviewTarget>()
    val task = target.taskId
    val id = target.subTaskId
    val node = target.nodeId
    sub?.attachments.orEmpty().forEach { files += AttachmentUiHelper.fromAttachment(it, task, id, node) }
    messages.forEach { msg ->
        if (msg.attachments.isEmpty()) AttachmentUiHelper.fromThreadMessage(msg)?.let { files += it }
        else msg.attachments.forEach { files += AttachmentUiHelper.fromAttachment(it, task, id, node) }
    }
    runs.filter { it.subTaskId.isBlank() || it.subTaskId == id }.forEach { run ->
        run.artifacts.filterNot { it.expired }.forEach {
            files += AttachmentUiHelper.fromArtifact(it, task, id, node)
        }
    }
    return files.filter { it.attachmentId.isNotBlank() || it.url.isNotBlank() }
        .distinctBy { it.attachmentId.ifBlank { it.url } }
}

// A task may have the same project on several computers. Only reopen a unique
// match on this subtask's computer, never a similarly named directory.
internal fun SubTaskDto.registeredProject(
    task: TaskDto,
    projects: List<LocalProjectDto>
): LocalProjectDto? {
    if (nodeId.isBlank() || task.id.isBlank() || (taskId.isNotBlank() && taskId != task.id)) return null
    val path = projectPath.ifBlank { workingDir }.ifBlank { task.projectPath }.trimEnd('/')
    val id = projectId.ifBlank { task.projectId }
    if (path.isBlank() && id.isBlank()) return null
    return projects.singleOrNull {
        it.nodeId == nodeId && (path.isBlank() || it.path.trimEnd('/') == path) &&
            (id.isBlank() || it.id == id)
    }
}

internal fun SubTaskDto.currentRun(runs: List<RunDto>?): RunDto? {
    val candidates = runs.orEmpty().filter {
        (it.subTaskId.isBlank() || it.subTaskId == id) && (it.nodeId.isBlank() || it.nodeId == nodeId)
    }
    return if (latestRunId.isNotBlank()) candidates.firstOrNull { it.id == latestRunId }
        else candidates.firstOrNull()
}

internal fun SubTaskDto.progressText(log: String, run: RunDto?): String = log.ifBlank {
    run?.stepLogs.orEmpty().joinToString("\n").ifBlank {
        run?.logText.orEmpty().takeLast(12000).ifBlank {
            val activity = liveActivity.ifBlank { currentAction }
            val step = if (liveActivity.isNotBlank()) liveStepCount else stepCount
            if (step > 0 && activity.isNotBlank() && !activity.startsWith("Step ", true) && !activity.startsWith("第")) {
                "Step $step: $activity"
            } else activity
        }
    }
}

internal fun SubTaskDto.executionResult(run: RunDto?): String {
    if (status !in setOf("done", "pending_review", "failed", "blocked")) return ""
    return sequenceOf(summary, run?.story?.conclusion, run?.summary, run?.resultText)
        .filterNotNull().map { it.trim() }.firstOrNull { it.isNotEmpty() }.orEmpty()
}

// Heartbeat timeout sets blocked without changing the running status.
internal fun SubTaskDto.progressWarning(): String {
    if (!blocked || status !in setOf("running", "dispatched")) return ""
    return when (waitingOn) {
        "heartbeat_timeout" -> "进度超时，请检查电脑是否在线"
        "user_input" -> "执行受阻，请补充信息"
        else -> "执行受阻，请查看原因"
    }
}

internal fun SubTaskDto.failureReason(run: RunDto?): String =
    if (status in setOf("failed", "blocked")) errorMessage.ifBlank { blockedReason }.ifBlank { run?.errorMessage.orEmpty() }
    else ""

internal fun SubTaskDto.interventionHint(): String {
    if (status !in setOf("failed", "blocked")) return ""
    return when (waitingOn) {
        "heartbeat_timeout" -> "请先检查电脑是否在线，再决定是否重试"
        "user_input" -> "请补充任务所需的信息"
        "external_dependency" -> "请先确认外部依赖是否可用"
        "retry_exhausted" -> "已用完自动重试次数，请检查失败原因"
        "user_approval", "user_confirm" -> "请检查待确认的操作"
        else -> if (status == "blocked") "任务受阻，请检查执行记录" else "执行失败，请检查执行记录"
    }
}

internal fun SubTaskDto.startHint(): String = progressWarning().ifBlank { "已派发，等待电脑启动任务" }

internal fun SubTaskDto.deliveryLabel(): String = when {
    status == "pending_confirm" -> "待派发"
    status == "waiting_approval" -> "待审批"
    status == "pending_review" -> "待验收"
    status == "done" -> "已完成"
    status == "cancelled" -> "已取消"
    status == "failed" || status == "blocked" || (blocked && status != "queued") -> "需处理"
    status == "running" -> "执行中"
    status == "dispatched" -> "等待启动"
    status == "queued" -> "排队中"
    else -> "待更新"
}

internal fun TaskDto.progressCounts(): String {
    val counts = subtasks.groupingBy { it.deliveryLabel() }.eachCount()
    return counts.entries.joinToString(" · ") { (label, n) -> "$label $n" }
}
