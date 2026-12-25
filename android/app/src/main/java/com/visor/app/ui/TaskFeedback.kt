package com.visor.app.ui

import com.visor.app.data.HttpStatusException
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.components.isManualStopReason
import com.visor.app.ui.components.progressWarning
import com.visor.app.ui.components.threadTarget

data class TaskNotice(
    val taskId: String,
    val subId: String,
    val nodeId: String,
    val runId: String,
    val title: String,
    val message: String,
    val action: String = "查看"
)

internal fun TaskNotice.resolve(tasks: List<TaskDto>): ThreadTarget? {
    val task = tasks.singleOrNull { it.id == taskId } ?: return null
    val sub = task.subtasks.singleOrNull {
        it.id == subId && it.nodeId == nodeId && it.latestRunId == runId
    } ?: return null
    return sub.threadTarget(task.id)
}

internal fun SubTaskDto.notice(parent: TaskDto, accepted: Boolean = false): TaskNotice? {
    if (id.isBlank() || nodeId.isBlank() || parent.id.isBlank()) return null
    val reason = when {
        accepted && status == "done" -> "已验收"
        status == "pending_review" && isManualStopReason(summary) -> "已急停，请检查"
        status == "pending_review" -> "待验收"
        status == "done" -> "执行完成"
        status == "failed" -> "执行失败"
        status == "blocked" -> "执行受阻"
        progressWarning().isNotBlank() -> if (waitingOn == "heartbeat_timeout") "进度超时" else "执行受阻"
        else -> return null
    }
    val name = nodeName.ifBlank { "电脑" }
    val text = parent.cleanTitle.ifBlank { parent.title }.ifBlank { title }.ifBlank { "任务" }
    return TaskNotice(parent.id, id, nodeId, latestRunId, reason,
        "$name · ${text.take(36)}", if (accepted) "继续对话" else "查看")
}

// One decision can arrive both as a task and a subtask event, with different timestamps.
internal class TaskNotices {
    private val active = linkedMapOf<String, TaskNotice>()
    @Synchronized fun changed(parent: TaskDto, sub: SubTaskDto): TaskNotice? {
        val next = sub.notice(parent)
        val last = active[sub.id]
        if (next == null) {
            active.remove(sub.id)
            return null
        }
        if (last?.runId == next.runId && last.taskId == next.taskId && last.nodeId == next.nodeId &&
            last.title == next.title) return null
        active[sub.id] = next
        if (active.size > 128) active.remove(active.keys.first())
        return next
    }
}

internal fun SubTaskDto.canRetryFrom(previous: SubTaskDto): Boolean =
    id.isNotBlank() && id == previous.id && nodeId == previous.nodeId && latestRunId == previous.latestRunId &&
        status == previous.status && status in setOf("failed", "blocked", "done")

internal fun SubTaskDto.confirmedRetry(response: Map<*, *>): String? {
    val run = response["run"] as? Map<*, *> ?: return null
    val child = response["subtask"] as? Map<*, *> ?: return null
    val next = run["id"] as? String ?: return null
    return next.takeIf {
        it.isNotBlank() && it != latestRunId && child["id"] == id && child["node_id"] == nodeId &&
            child["latest_run_id"] == it && run["subtask_id"] == id && run["node_id"] == nodeId
    }
}

internal fun SubTaskDto.confirmedReview(response: Map<*, *>): Boolean {
    val child = response["subtask"] as? Map<*, *> ?: return false
    return child["id"] == id && child["node_id"] == nodeId && child["status"] == "done" &&
        (child["latest_run_id"] as? String).orEmpty() == latestRunId
}

internal fun retryFailure(error: Throwable): String = when {
    error is HttpStatusException && error.code == 409 -> "电脑暂时无法接收，请检查连接后重试"
    error is HttpStatusException && error.code in setOf(401, 403) -> "没有重试权限，请检查服务连接"
    else -> "未确认重派结果，请先刷新状态，避免重复执行"
}
