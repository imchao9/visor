package com.visor.app.ui

import com.visor.app.data.ControllerCommandRequest
import com.visor.app.data.ControllerCommandResponse
import com.visor.app.data.TaskDto
import com.visor.app.data.HttpStatusException
import com.visor.app.data.NodeDto
import com.visor.app.data.ProjectOverviewItemDto
import java.net.ConnectException
import java.net.UnknownHostException

private val instantCommand = Regex(
    """^(?:记(?:个|一条|一下)?待办|待办[：:\s]|备忘[：:\s]|todo[：:\s]|提醒我|别忘(?:了|记)|帮我记一下|确认发送|确认派发|取消发送|验收通过|全部通过|重派失败|允许审批|拒绝审批|现在电脑|查看电脑|上报.*bug|打开.*控屏|有什么待办|我的待办)""",
    RegexOption.IGNORE_CASE
)

// Preview and submit the same instruction, including overrides typed into the input.
internal fun VisorUiState.homeCommand(draft: ComposerDraft): ControllerCommandRequest {
    val raw = draft.text.trim()
    val override = if (draft.original == null) when (raw.substringBefore(' ', "").lowercase()) {
        "/gc", "/gemini-codex" -> "gemini_codex"
        "/muse" -> "muse"
        "/omp" -> "omp"
        else -> null
    } else null
    val command = if (override != null) raw.substringAfter(' ').trim() else raw
    val tool = override ?: draft.tool
    val executor = if (tool in setOf("gemini_codex", "muse", "omp")) "cli" else draft.executor
    val owner = selectedProject?.nodeId?.takeIf { it.isNotBlank() }
    val targets = if (owner != null) listOf(owner) else selectedNodeIds.toList()
    return ControllerCommandRequest(
        command = command, preferredTool = tool, preferredExecutor = executor,
        targetNodeIds = targets, projectId = selectedProject?.id.orEmpty(),
        projectName = selectedProject?.name.orEmpty(), workingDir = selectedProject?.path.orEmpty(),
        directDispatch = draft.original != null || tool != "auto" || executor != "auto" ||
            selectedProject != null || draft.images.isNotEmpty() || !instantCommand.containsMatchIn(command),
        requiresConfirm = draft.confirm,
        attachmentIds = draft.images.mapNotNull { it.attachmentId.takeIf(String::isNotBlank) },
        forceNewSession = forceNewSession, sourceTodoId = stagedTodo?.todoId.orEmpty(),
        model = if (tool == "omp") selectedOmpModel else ""
    )
}

internal data class ComputerTarget(val label: String, val notice: String = "", val unavailable: Boolean = false)

internal fun ControllerCommandRequest.computerTarget(nodes: List<NodeDto>): ComputerTarget {
    val explicit = targetNodeIds.isNotEmpty()
    val targets = if (explicit) nodes.filter { it.id in targetNodeIds } else nodes
    if (explicit && targets.size != targetNodeIds.size) {
        return ComputerTarget("电脑已失联", "找不到所选电脑，请重新选择或刷新列表", true)
    }
    val label = when {
        targets.size == 1 -> targets.first().name.ifBlank { "目标电脑" }
        explicit -> "已选 ${targets.size} 台"
        else -> "自动选电脑"
    }
    val offline = targets.count { it.status == "offline" }
    if (offline == 0 || !directDispatch) return ComputerTarget(label)
    if (explicit && (projectId.isNotBlank() || workingDir.isNotBlank() || projectName.isNotBlank()) && offline == targets.size) {
        return ComputerTarget(label, "项目电脑离线，上线后再发送，或更换项目", true)
    }
    if (!explicit && offline != targets.size) return ComputerTarget(label)
    return ComputerTarget(label, if (targets.size == 1) "电脑离线，发送后排队" else "${offline} 台离线，离线任务将排队")
}

internal fun VisorUiState.selectComputers(ids: Set<String>): VisorUiState {
    val owner = selectedProject?.nodeId.orEmpty()
    val keep = owner.isBlank() || ids == setOf(owner)
    return copy(selectedNodeIds = ids, selectedProject = selectedProject.takeIf { keep })
}

enum class DispatchIssue(val message: String, val canRetry: Boolean) {
    OFFLINE("未连接到服务，草稿已保留", true),
    REJECTED("派发未成功，请核对项目和电脑", true),
    ACCESS("无权派发，请检查服务连接", false),
    UNKNOWN("未收到回执，请先核对任务列表", false)
}

internal fun dispatchIssue(error: Throwable): DispatchIssue = when {
    error is ConnectException || error is UnknownHostException -> DispatchIssue.OFFLINE
    error is HttpStatusException && error.code in setOf(401, 403) -> DispatchIssue.ACCESS
    error is HttpStatusException && error.code in setOf(400, 404, 409, 422, 429) -> DispatchIssue.REJECTED
    else -> DispatchIssue.UNKNOWN
}

internal fun ProjectOverviewItemDto.dispatchTargetIds(nodes: List<NodeDto>): List<String> {
    val owners = nodeIds.orEmpty().filter { it.isNotBlank() }.distinct()
    val onlineIds = nodes.filter { it.status != "offline" }.map { it.id }.toSet()
    return owners.filter { it in onlineIds }.ifEmpty { owners.take(1) }
}

internal fun ProjectOverviewItemDto.dispatchLabel(nodes: List<NodeDto>): String {
    val ids = dispatchTargetIds(nodes)
    if (ids.isEmpty()) return "自动选电脑"
    val names = ids.map { id -> nodes.firstOrNull { it.id == id }?.name.orEmpty().ifBlank { id } }
    if (ids.size > 1) return "${ids.size} 台电脑 · " + names.joinToString("、")
    return names.single() + if (nodes.any { it.id == ids.single() && it.status == "offline" }) "（离线）" else ""
}

// Keep only identifiers. The task list remains authoritative for progress and actions.
data class HomeReceipt(val taskId: String, val dispatchIssues: Set<String> = emptySet())

internal fun ControllerCommandResponse.homeReceipt(direct: Boolean): HomeReceipt? {
    val created = task ?: return null
    if (created.id.isBlank() || created.kind == "manual" || (!direct && action != "dispatch_task")) return null
    val issues = created.subtasks.orEmpty().map { it.id }.filter { it in dispatchErrors.orEmpty() }.toSet()
    return HomeReceipt(created.id, issues)
}

internal fun List<HomeReceipt>.record(receipt: HomeReceipt): List<HomeReceipt> =
    (listOf(receipt) + filterNot { it.taskId == receipt.taskId }).take(3)

// A run.started or a review can arrive over the socket before the create request returns.
internal fun List<TaskDto>.withCreatedTask(created: TaskDto): List<TaskDto> {
    val existing = firstOrNull { it.id == created.id }
    val keepLive = existing != null && (existing.updatedAt > created.updatedAt ||
        (existing.updatedAt == created.updatedAt && existing.subtasks.any { live ->
            live.status in setOf("running", "waiting_approval", "pending_review", "failed", "done", "cancelled") &&
                created.subtasks.any { it.id == live.id && it.status in setOf("queued", "dispatched", "pending_confirm") }
        }))
    return listOf(if (keepLive) requireNotNull(existing) else created) + filterNot { it.id == created.id }
}
