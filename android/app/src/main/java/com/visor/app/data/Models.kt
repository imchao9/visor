package com.visor.app.data

import androidx.compose.runtime.Immutable
import com.google.gson.JsonElement
import com.google.gson.annotations.SerializedName

@Immutable
data class LocalProjectDto(
    val id: String = "",
    val name: String = "",
    val path: String = "",
    val paths: List<String> = emptyList(),
    val source: String = "antigravity",
    @SerializedName("running_count") val runningCount: Int = 0,
    @SerializedName("recent_count") val recentCount: Int = 0,
    @SerializedName("last_active_at") val lastActiveAt: Long = 0,
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = ""
)

internal fun LocalProjectDto.matchesSelection(other: LocalProjectDto?): Boolean {
    if (other == null) return false
    if (nodeId.isNotBlank() && other.nodeId.isNotBlank() && nodeId != other.nodeId) return false
    return if (path.isNotBlank() && other.path.isNotBlank()) path == other.path
    else id.isNotBlank() && id == other.id
}

internal fun List<NodeDto>.dispatchProjects(): List<LocalProjectDto> =
    sortedBy { it.status == "offline" }.flatMap { node ->
        node.projects.orEmpty().map { project ->
            project.copy(nodeId = node.id, nodeName = node.name.ifBlank { node.id })
        }
    }.distinctBy { it.nodeId to it.path.ifBlank { it.id } }

@Immutable
data class PendingQuestionDto(
    val question: String = "",
    val options: List<String> = emptyList(),
    @SerializedName("is_multi_select") val isMultiSelect: Boolean = false,
    @SerializedName("recommended_index") val recommendedIndex: Int = -1,
    val header: String = ""
)

@Immutable
data class PendingQuestionAnswerDto(
    @SerializedName("question_index") val questionIndex: Int = 0,
    @SerializedName("selected_indices") val selectedIndices: List<Int> = emptyList(),
    @SerializedName("selected_options") val selectedOptions: List<String> = emptyList(),
    @SerializedName("other_text") val otherText: String = "",
    val skipped: Boolean = false
)

@Immutable
data class LocalAgentRelationRefDto(
    val id: String = "",
    val agent: String = "",
    val title: String = "",
    val status: String = "",
    @SerializedName("is_blocked") val isBlocked: Boolean = false,
    @SerializedName("blocked_reason") val blockedReason: String = "",
    @SerializedName("relation_kind") val relationKind: String = "",
    @SerializedName("delegation_tag") val delegationTag: String = "",
    @SerializedName("updated_at") val updatedAt: Long = 0,
    @SerializedName("step_count") val stepCount: Int = 0
)

@Immutable
data class LocalAgentTaskDto(
    val id: String = "",
    val agent: String = "antigravity",
    val title: String = "",
    @SerializedName("clean_title") val cleanTitle: String = "",
    @SerializedName("raw_title") val rawTitle: String = "",
    val project: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    val summary: String = "",
    val status: String = "idle", // running | idle
    @SerializedName("step_count") val stepCount: Int = 0,
    @SerializedName("updated_at") val updatedAt: Long = 0,
    val blocked: Boolean = false,
    @SerializedName("is_blocked") val isBlocked: Boolean = false,
    @SerializedName("blocked_priority") val blockedPriority: String = "",
    @SerializedName("blocked_reason") val blockedReason: String = "",
    @SerializedName("action_required") val actionRequired: String = "",
    @SerializedName("pending_questions") val pendingQuestions: List<PendingQuestionDto> = emptyList(),
    @SerializedName("parent_id") val parentId: String = "",
    @SerializedName("parent_agent") val parentAgent: String = "",
    @SerializedName("parent_title") val parentTitle: String = "",
    @SerializedName("relation_kind") val relationKind: String = "",
    @SerializedName("delegation_tag") val delegationTag: String = "",
    @SerializedName("manual_status") val manualStatus: String = ""
)

@Immutable
data class AgyConvTurnDto(
    val role: String = "agent", // user | agent
    val text: String = "",
    @SerializedName("step_index") val stepIndex: Int = 0,
    val timestamp: Long = 0,
    val tools: List<String> = emptyList(),
    val focus: String = "",
    val kind: String = "",
    @SerializedName("has_error") val hasError: Boolean = false,
    @SerializedName("is_approval") val isApproval: Boolean = false,
    @SerializedName("is_completion") val isCompletion: Boolean = false
)

@Immutable
data class AgyConvMilestoneDto(
    @SerializedName("turn_index") val turnIndex: Int = 0,
    @SerializedName("step_index") val stepIndex: Int = 0,
    val kind: String = "agent",
    val label: String = "",
    val timestamp: Long = 0
)

@Immutable
data class AgyConvSummaryDto(
    val goal: String = "",
    @SerializedName("current_status") val currentStatus: String = "",
    val completed: List<String> = emptyList(),
    val blockers: List<String> = emptyList(),
    @SerializedName("next_decisions") val nextDecisions: List<String> = emptyList(),
    @SerializedName("generated_at") val generatedAt: Long = 0,
    @SerializedName("based_on_steps") val basedOnSteps: Int = 0
)

@Immutable
data class AgyConvDetailDto(
    @SerializedName("conversation_id") val conversationId: String = "",
    val agent: String = "",
    val title: String = "",
    @SerializedName("clean_title") val cleanTitle: String = "",
    @SerializedName("raw_title") val rawTitle: String = "",
    val project: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    val status: String = "idle",
    val killed: Boolean = false,
    @SerializedName("step_count") val stepCount: Int = 0,
    @SerializedName("updated_at") val updatedAt: Long = 0,
    @SerializedName("total_turns") val totalTurns: Int = 0,
    @SerializedName("window_offset") val windowOffset: Int = 0,
    @SerializedName("has_more") val hasMore: Boolean = false,
    val turns: List<AgyConvTurnDto> = emptyList(),
    val milestones: List<AgyConvMilestoneDto> = emptyList(),
    val summary: AgyConvSummaryDto? = null,
    @SerializedName("pending_questions") val pendingQuestions: List<PendingQuestionDto> = emptyList(),
    val parent: LocalAgentRelationRefDto? = null,
    val children: List<LocalAgentRelationRefDto> = emptyList(),
    @SerializedName("manual_status") val manualStatus: String = "",
    val error: String = ""
)

@Immutable
data class WakeTarget(val mac: String, val ip: String, val broadcast: String)

data class NodeDto(
    val id: String = "",
    val name: String = "",
    @SerializedName("group_name") val groupName: String = "",
    @SerializedName("role_tag") val roleTag: String = "技术",
    val os: String = "macos",
    val arch: String = "arm64",
    val hostname: String = "",
    val capabilities: List<String> = emptyList(),
    @SerializedName("omp_models") val ompModels: List<String> = emptyList(),
    val executors: List<String> = emptyList(),
    val status: String = "offline", // idle | busy | offline
    @SerializedName("cpu_percent") val cpuPercent: Double = 0.0,
    @SerializedName("mem_percent") val memPercent: Double = 0.0,
    @SerializedName("current_subtask_id") val currentSubTaskId: String = "",
    @SerializedName("current_summary") val currentSummary: String = "",
    @SerializedName("sandbox_root") val sandboxRoot: String = "",
    @SerializedName("screen_width") val screenWidth: Int = 0,
    @SerializedName("screen_height") val screenHeight: Int = 0,
    val displays: List<DisplayInfoDto> = emptyList(),
    @SerializedName("wake_targets") val wakeTargets: List<WakeTarget> = emptyList(),
    @SerializedName("lan_addrs") val lanAddrs: List<String> = emptyList(),
    @SerializedName("udp_port") val udpPort: Int = 0,
    @SerializedName("lan_token") val lanToken: String = "",
    @SerializedName("preview_url") val previewUrl: String = "",
    val projects: List<LocalProjectDto> = emptyList(),
    @SerializedName("local_agents") val localAgents: List<LocalAgentTaskDto> = emptyList(),
    @SerializedName("running_agent_count") val runningAgentCount: Int = 0,
    @SerializedName("today_agent_count") val todayAgentCount: Int = 0,
    @SerializedName("last_heartbeat_at") val lastHeartbeatAt: Long? = null,
    @SerializedName("last_active_at") val lastActiveAt: Long? = null,
    val version: String = "",
    @SerializedName("transfer_port") val transferPort: Int = 0
)

@Immutable
data class TransferItemDto(
    val id: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    val direction: String = "",
    val filename: String = "",
    @SerializedName("mime_type") val mimeType: String = "application/octet-stream",
    @SerializedName("size_bytes") val sizeBytes: Long = 0L,
    val sha256: String = "",
    @SerializedName("source_device") val sourceDevice: String = "",
    @SerializedName("lan_path") val lanPath: String = "",
    @SerializedName("cloud_ready") val cloudReady: Boolean = false,
    @SerializedName("download_url") val downloadUrl: String = "",
    @SerializedName("local_path") val localPath: String = "",
    @SerializedName("created_at") val createdAt: Long = 0L,
    @SerializedName("expires_at") val expiresAt: Long = 0L
)

data class TransferListRespDto(val items: List<TransferItemDto> = emptyList())

@Immutable
data class TaskDto(
    val id: String = "",
    val title: String = "",
    @SerializedName("clean_title") val cleanTitle: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    @SerializedName("linked_task_id") val linkedTaskId: String = "",
    @SerializedName("source_todo_id") val sourceTodoId: String = "",
    val description: String = "",
    val kind: String = "manual", // manual | single_agent | multi_split | multi_fanout
    @SerializedName("executor_type") val executorType: String = "",
    @SerializedName("agent_tool") val agentTool: String = "",
    val status: String = "todo",
    val blocked: Boolean = false,
    @SerializedName("blocked_reason") val blockedReason: String = "",
    @SerializedName("blocked_since") val blockedSince: Long? = null,
    @SerializedName("waiting_on") val waitingOn: String = "",
    @SerializedName("requires_confirm") val requiresConfirm: Boolean = false,
    @SerializedName("source_label") val sourceLabel: String = "灵镜 · 主控",
    @SerializedName("due_at") val dueAt: Long? = null,
    @SerializedName("created_at") val createdAt: Long = 0,
    @SerializedName("updated_at") val updatedAt: Long = 0,
    @SerializedName("completed_count") val completedCount: Int = 0,
    @SerializedName("total_count") val totalCount: Int = 0,
    val subtasks: List<SubTaskDto> = emptyList(),
    @SerializedName("display_summary") val displaySummary: String = "",
    @SerializedName("current_action") val currentAction: String = "",
    @SerializedName("step_count") val stepCount: Int = 0
)

@Immutable
data class AttachmentDto(
    val id: String = "",
    val name: String = "",
    @SerializedName("mime_type") val mimeType: String = "",
    @SerializedName("size_bytes") val sizeBytes: Long = 0,
    val url: String = "",
    @SerializedName("meta_url") val metaUrl: String = "",
    @SerializedName("content_url") val contentUrl: String = "",
    @SerializedName("source_kind") val sourceKind: String = "",
    @SerializedName("preview_kind") val previewKind: String = "",
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("run_id") val runId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("created_at") val createdAt: Long = 0
)

@Immutable
data class AttachmentMetaDto(
    val id: String = "",
    val name: String = "",
    @SerializedName("mime_type") val mimeType: String = "",
    @SerializedName("size_bytes") val sizeBytes: Long = 0,
    @SerializedName("preview_kind") val previewKind: String = "", // markdown | code | text | image | pdf | binary
    val language: String = "",
    @SerializedName("is_text") val isText: Boolean = false,
    @SerializedName("is_previewable") val isPreviewable: Boolean = true,
    val truncated: Boolean = false,
    @SerializedName("max_text_bytes") val maxTextBytes: Long = 512L * 1024L,
    @SerializedName("max_binary_bytes") val maxBinaryBytes: Long = 50L * 1024L * 1024L,
    @SerializedName("too_large") val tooLarge: Boolean = false,
    val etag: String = "",
    val sha256: String = "",
    @SerializedName("source_kind") val sourceKind: String = "",
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("run_id") val runId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    val url: String = "",
    @SerializedName("content_url") val contentUrl: String = "",
    @SerializedName("supports_range") val supportsRange: Boolean = true,
    @SerializedName("created_at") val createdAt: Long = 0
)

@Immutable
data class AttachmentTextContentDto(
    val id: String = "",
    val name: String = "",
    @SerializedName("mime_type") val mimeType: String = "",
    @SerializedName("preview_kind") val previewKind: String = "",
    val language: String = "",
    @SerializedName("size_bytes") val sizeBytes: Long = 0,
    val offset: Long = 0,
    val limit: Long = 0,
    @SerializedName("returned_bytes") val returnedBytes: Long = 0,
    val truncated: Boolean = false,
    @SerializedName("has_more") val hasMore: Boolean = false,
    @SerializedName("next_offset") val nextOffset: Long = 0,
    @SerializedName("invalid_utf8_replaced") val invalidUtf8Replaced: Boolean = false,
    val content: String = ""
)

@Immutable
data class AttachmentPreviewTarget(
    val attachmentId: String = "",
    val name: String = "",
    val mimeType: String = "",
    val sizeBytes: Long = 0,
    val url: String = "",
    val previewKind: String = "",
    val taskId: String = "",
    val subTaskId: String = "",
    val nodeId: String = "",
    val workspacePath: String = ""
)

@Immutable
data class SessionReuseDecisionDto(
    val mode: String = "", // reused | new | forced_new | explicit | not_applicable
    val reused: Boolean = false,
    @SerializedName("forced_new") val forcedNew: Boolean = false,
    @SerializedName("session_id") val sessionId: String = "",
    @SerializedName("session_title") val sessionTitle: String = "",
    val agent: String = "",
    @SerializedName("project_id") val projectId: String = "",
    val label: String = ""
)

@Immutable
data class SubTaskDto(
    val id: String = "",
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    @SerializedName("node_role_tag") val nodeRoleTag: String = "",
    val title: String = "",
    val prompt: String = "",
    @SerializedName("executor_type") val executorType: String = "cli",
    @SerializedName("agent_tool") val agentTool: String = "",
    @SerializedName("target_app") val targetApp: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    @SerializedName("conversation_id") val conversationId: String = "",
    @SerializedName("working_dir") val workingDir: String = "",
    @SerializedName("use_worktree") val useWorktree: Boolean = false,
    val attachments: List<AttachmentDto> = emptyList(),
    val status: String = "queued",
    val blocked: Boolean = false,
    @SerializedName("blocked_reason") val blockedReason: String = "",
    @SerializedName("blocked_since") val blockedSince: Long? = null,
    @SerializedName("waiting_on") val waitingOn: String = "",
    val summary: String = "",
    @SerializedName("live_activity") val liveActivity: String = "",
    @SerializedName("live_step_count") val liveStepCount: Int = 0,
    @SerializedName("live_updated_at") val liveUpdatedAt: Long = 0,
    @SerializedName("current_action") val currentAction: String = "",
    @SerializedName("step_count") val stepCount: Int = 0,
    @SerializedName("started_at") val startedAt: Long = 0,
    @SerializedName("error_message") val errorMessage: String = "",
    @SerializedName("latest_run_id") val latestRunId: String = "",
    @SerializedName("message_count") val messageCount: Int = 0,
    @SerializedName("created_at") val createdAt: Long = 0,
    @SerializedName("updated_at") val updatedAt: Long = 0,
    @SerializedName("external_conversation_id") val externalConversationId: String? = null,
    @SerializedName("display_summary") val displaySummary: String = "",
    @SerializedName("session_reuse") val sessionReuse: SessionReuseDecisionDto? = null
)

@Immutable
data class ScreenshotPolicyRuleDto(
    val enabled: Boolean = false,
    val mode: String = "final_only", // key_steps | every_step | final_only | disabled
    @SerializedName("step_interval") val stepInterval: Int = 0,
    @SerializedName("min_interval_sec") val minIntervalSec: Int = 0,
    @SerializedName("capture_on_final") val captureOnFinal: Boolean = false,
    @SerializedName("capture_on_error") val captureOnError: Boolean = true,
    @SerializedName("terminal_text_snapshot") val terminalTextSnapshot: Boolean = false,
    val quality: Int = 70,
    @SerializedName("max_width") val maxWidth: Int = 1280,
    @SerializedName("max_count") val maxCount: Int = 1,
    @SerializedName("retention_hours") val retentionHours: Int = 168
)

@Immutable
data class ScreenshotPolicyConfigDto(
    val version: Int = 1,
    @SerializedName("updated_at") val updatedAt: Long = 0,
    val rules: Map<String, ScreenshotPolicyRuleDto> = emptyMap()
)

@Immutable
data class TaskConversationResolutionDto(
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    val available: Boolean = false,
    val state: String = "not_found",
    @SerializedName("match_type") val matchType: String = "none",
    val reason: String = "",
    @SerializedName("fallback_hint") val fallbackHint: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    @SerializedName("conversation_id") val conversationId: String = "",
    val conversation: LocalAgentTaskDto? = null
)

@Immutable
data class ArtifactDto(
    @SerializedName("attachment_id") val attachmentId: String = "",
    val name: String = "",
    @SerializedName("mime_type") val mimeType: String = "",
    @SerializedName("size_bytes") val sizeBytes: Long = 0,
    val url: String = "",
    val kind: String = "",
    val stage: String = "",
    val step: Int = 0,
    @SerializedName("captured_at") val capturedAt: Long = 0,
    @SerializedName("expires_at") val expiresAt: Long = 0,
    val expired: Boolean = false
)

@Immutable
data class RunStoryStageDto(
    val role: String = "",
    val title: String = "",
    val detail: String = "",
    val status: String = ""
)

@Immutable
data class RunStoryFileChangeDto(
    val path: String = "",
    val status: String = "",
    val added: Int = 0,
    val removed: Int = 0
)

@Immutable
data class RunStoryDto(
    val mode: String = "",
    val conclusion: String = "",
    val stages: List<RunStoryStageDto> = emptyList(),
    @SerializedName("changed_files") val changedFiles: List<RunStoryFileChangeDto> = emptyList(),
    @SerializedName("native_app") val nativeApp: String = "",
    @SerializedName("native_session") val nativeSession: String = "",
    @SerializedName("working_dir") val workingDir: String = "",
    @SerializedName("native_visible") val nativeVisible: Boolean = false
)

@Immutable
data class RunDto(
    val id: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    val attempt: Int = 1,
    @SerializedName("executor_type") val executorType: String = "",
    val status: String = "",
    @SerializedName("exit_code") val exitCode: Int = 0,
    @SerializedName("log_text") val logText: String = "",
    val artifacts: List<ArtifactDto> = emptyList(),
    @SerializedName("screenshot_policy") val screenshotPolicy: ScreenshotPolicyRuleDto? = null,
    val story: RunStoryDto? = null,
    @SerializedName("no_screenshot_reason") val noScreenshotReason: String = "",
    val summary: String = "",
    @SerializedName("result_text") val resultText: String = "",
    @SerializedName("step_logs") val stepLogs: List<String> = emptyList(),
    @SerializedName("artifact_paths") val artifactPaths: List<String> = emptyList(),
    @SerializedName("error_message") val errorMessage: String = "",
    @SerializedName("started_at") val startedAt: Long = 0,
    @SerializedName("finished_at") val finishedAt: Long? = null
)

@Immutable
data class ThreadMessageDto(
    val id: String = "",
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    val sender: String = "controller",
    @SerializedName("msg_type") val msgType: String = "text",
    val content: String = "",
    @SerializedName("attachment_id") val attachmentId: String = "",
    val attachments: List<AttachmentDto> = emptyList(),
    @SerializedName("created_at") val createdAt: Long = 0
)

data class PairCodeDto(
    val code: String = "",
    @SerializedName("expires_at") val expiresAt: Long = 0,
    val used: Boolean = false
)

data class HealthDto(
    val status: String = "",
    val service: String = "",
    val version: String = "",
    @SerializedName("nodes_total") val nodesTotal: Int = 0,
    @SerializedName("nodes_online") val nodesOnline: Int = 0
)

data class CreateSubTaskInput(
    @SerializedName("node_id") val nodeId: String,
    val title: String = "",
    val prompt: String = "",
    @SerializedName("executor_type") val executorType: String = "cli",
    @SerializedName("agent_tool") val agentTool: String = "",
    @SerializedName("target_app") val targetApp: String = ""
)

data class CreateTaskRequest(
    val title: String,
    val description: String = "",
    val kind: String, // manual | single_agent | multi_split | multi_fanout
    @SerializedName("executor_type") val executorType: String = "",
    @SerializedName("agent_tool") val agentTool: String = "",
    @SerializedName("target_app") val targetApp: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    @SerializedName("conversation_id") val conversationId: String = "",
    @SerializedName("working_dir") val workingDir: String = "",
    @SerializedName("use_worktree") val useWorktree: Boolean = false,
    @SerializedName("requires_confirm") val requiresConfirm: Boolean = false,
    @SerializedName("source_label") val sourceLabel: String = "灵镜 · 主控",
    @SerializedName("node_ids") val nodeIds: List<String> = emptyList(),
    @SerializedName("capability_tag") val capabilityTag: String = "",
    val subtasks: List<CreateSubTaskInput> = emptyList()
)

data class VoiceTurnDto(
    val role: String,
    val text: String
)

data class ControllerCommandRequest(
    val command: String,
    @SerializedName("preferred_tool") val preferredTool: String = "auto",
    @SerializedName("preferred_executor") val preferredExecutor: String = "auto",
    @SerializedName("target_node_ids") val targetNodeIds: List<String> = emptyList(),
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("working_dir") val workingDir: String = "",
    @SerializedName("direct_dispatch") val directDispatch: Boolean = false,
    @SerializedName("requires_confirm") val requiresConfirm: Boolean = true,
    @SerializedName("voice_mode") val voiceMode: Boolean = false,
    @SerializedName("from_remote") val fromRemote: Boolean = false,
    @SerializedName("active_display") val activeDisplay: Int = 0,
    @SerializedName("pointer_x") val pointerX: Double = 0.0,
    @SerializedName("pointer_y") val pointerY: Double = 0.0,
    @SerializedName("attachment_ids") val attachmentIds: List<String> = emptyList(),
    val history: List<VoiceTurnDto> = emptyList(),
    @SerializedName("force_new_session") val forceNewSession: Boolean = false,
    @SerializedName("source_todo_id") val sourceTodoId: String = "",
    val model: String = ""
)

data class OptimizePromptRequest(
    val command: String,
    @SerializedName("preferred_tool") val preferredTool: String = "auto",
    @SerializedName("preferred_executor") val preferredExecutor: String = "auto",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("working_dir") val workingDir: String = ""
)

data class OptimizePromptResponse(
    @SerializedName("original_prompt") val originalPrompt: String = "",
    @SerializedName("optimized_prompt") val optimizedPrompt: String = "",
    @SerializedName("suggested_title") val suggestedTitle: String = "",
    val reason: String = "",
    val model: String = "",
    @SerializedName("latency_ms") val latencyMs: Long = 0
)

@Immutable
data class NodeTaskBriefDto(
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("task_id") val taskId: String = "",
    val title: String = "",
    val status: String = "",
    val summary: String = "",
    @SerializedName("is_bug_fix") val isBugFix: Boolean = false,
    @SerializedName("updated_at") val updatedAt: Long = 0
)

@Immutable
data class NodeTaskReportDto(
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    @SerializedName("role_tag") val roleTag: String = "",
    val status: String = "offline",
    @SerializedName("cpu_percent") val cpuPercent: Double = 0.0,
    @SerializedName("mem_percent") val memPercent: Double = 0.0,
    @SerializedName("current_summary") val currentSummary: String = "",
    @SerializedName("total_tasks") val totalTasks: Int = 0,
    @SerializedName("done_count") val doneCount: Int = 0,
    @SerializedName("bug_done_count") val bugDoneCount: Int = 0,
    @SerializedName("pending_review_count") val pendingReviewCount: Int = 0,
    @SerializedName("running_count") val runningCount: Int = 0,
    @SerializedName("failed_count") val failedCount: Int = 0,
    @SerializedName("queued_count") val queuedCount: Int = 0,
    @SerializedName("recent_tasks") val recentTasks: List<NodeTaskBriefDto> = emptyList()
)

@Immutable
data class FleetReportDto(
    val period: String = "all",
    @SerializedName("period_label") val periodLabel: String = "累计",
    @SerializedName("generated_at") val generatedAt: Long = 0,
    @SerializedName("total_nodes") val totalNodes: Int = 0,
    @SerializedName("online_nodes") val onlineNodes: Int = 0,
    @SerializedName("total_tasks") val totalTasks: Int = 0,
    @SerializedName("total_done") val totalDone: Int = 0,
    @SerializedName("total_bug_done") val totalBugDone: Int = 0,
    @SerializedName("total_pending_review") val totalPendingReview: Int = 0,
    @SerializedName("total_running") val totalRunning: Int = 0,
    @SerializedName("total_failed") val totalFailed: Int = 0,
    val nodes: List<NodeTaskReportDto> = emptyList(),
    @SerializedName("summary_text") val summaryText: String = ""
)

data class ControllerCommandResponse(
    val action: String = "",
    val task: TaskDto? = null,
    val report: FleetReportDto? = null,
    @SerializedName("planner_mode") val plannerMode: String = "",
    val explanation: String = "",
    @SerializedName("speech_text") val speechText: String = "",
    @SerializedName("open_remote_node_id") val openRemoteNodeId: String = "",
    @SerializedName("selected_project") val selectedProject: LocalProjectDto? = null,
    @SerializedName("clear_project") val clearProject: Boolean = false,
    @SerializedName("agy_detail") val agyDetail: AgyConvDetailDto? = null,
    @SerializedName("dispatch_errors") val dispatchErrors: Map<String, String> = emptyMap(),
    @SerializedName("session_reuse") val sessionReuse: SessionReuseDecisionDto? = null
)

@Immutable
data class BrainSettingsDto(
    @SerializedName("base_url") val baseUrl: String = "https://api.openai.com/v1",
    @SerializedName("api_key") val apiKey: String = "",
    @SerializedName("has_api_key") val hasApiKey: Boolean = false,
    val model: String = "gpt-4o-mini",
    @SerializedName("vision_model") val visionModel: String = "gemini-4-hydrogen",
    @SerializedName("vision_provider") val visionProvider: String = "auto",
    @SerializedName("vision_base_url") val visionBaseUrl: String = "",
    @SerializedName("vision_api_key") val visionApiKey: String = "",
    @SerializedName("has_vision_api_key") val hasVisionApiKey: Boolean = false,
    @SerializedName("vision_max_steps") val visionMaxSteps: Int = 16,
    @SerializedName("clear_vision_base_url") val clearVisionBaseUrl: Boolean = false,
    @SerializedName("clear_vision_api_key") val clearVisionApiKey: Boolean = false
)

@Immutable
data class DisplayInfoDto(
    val index: Int = 1,
    val name: String = "Display 1",
    val x: Double = 0.0,
    val y: Double = 0.0,
    val width: Double = 1440.0,
    val height: Double = 900.0
)

data class ComputerUseActionDto(
    val action: String, // screenshot | click | double_click | right_click | move | mouse_down | mouse_drag | mouse_up | scroll | type | hotkey | open_app | wait
    val display: Int = 1,
    @SerializedName("x_norm") val xNorm: Double = 0.0,
    @SerializedName("y_norm") val yNorm: Double = 0.0,
    @SerializedName("dx_norm") val dxNorm: Double? = null,
    @SerializedName("dy_norm") val dyNorm: Double? = null,
    @SerializedName("seq") val seq: Long? = null,
    val text: String = "",
    val keys: List<String> = emptyList(),
    @SerializedName("delta_y") val deltaY: Int = 0,
    @SerializedName("delta_x") val deltaX: Int = 0,
    @SerializedName("app_name") val appName: String = ""
)

data class WSEnvelope(
    val type: String = "",
    @SerializedName("req_id") val reqId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("run_id") val runId: String = "",
    val timestamp: Long = 0,
    val payload: JsonElement? = null
)

data class RemoteScreenFrameDto(
    val display: Int = 1,
    val displays: List<DisplayInfoDto> = emptyList(),
    val width: Int = 0,
    val height: Int = 0,
    val format: String = "jpeg",
    @SerializedName("key_frame") val keyFrame: Boolean = false,
    @SerializedName("data_b64") val dataB64: String = "",
    @SerializedName("frame_hash") val frameHash: String = "",
    val unchanged: Boolean = false,
    @SerializedName("captured_at") val capturedAt: Long = 0
)

data class AsrTranscribeResponse(
    val text: String = "",
    @SerializedName("duration_ms") val durationMs: Long = 0
)

@Immutable
data class ApprovalDto(
    val id: String = "",
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("run_id") val runId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    @SerializedName("tool_name") val toolName: String = "",
    val description: String = "",
    @SerializedName("command_preview") val commandPreview: String = "",
    val status: String = "pending",
    @SerializedName("created_at") val createdAt: Long = 0
)

data class ApprovalsResponse(val approvals: List<ApprovalDto> = emptyList())

data class RemoteTermOutputDto(
    @SerializedName("session_id") val sessionId: String = "",
    val chunk: String = "",
    @SerializedName("exit_code") val exitCode: Int = 0,
    val done: Boolean = false
)

data class RunLogEventDto(
    val stream: String = "stdout",
    val chunk: String = ""
)

@Immutable
data class AndroidReleaseDto(
    @SerializedName("version_code") val versionCode: Int = 0,
    @SerializedName("version_name") val versionName: String = "",
    val notes: String = "",
    @SerializedName("download_url") val downloadUrl: String = "",
    val sha256: String = "",
    @SerializedName("size_bytes") val sizeBytes: Long = 0,
    @SerializedName("published_at") val publishedAt: Long = 0
)

data class NodesResponse(val nodes: List<NodeDto> = emptyList())
data class TasksResponse(val tasks: List<TaskDto> = emptyList())
data class CreateTaskResponse(val task: TaskDto? = null)
data class RunsResponse(val runs: List<RunDto> = emptyList())
data class MessagesResponse(val messages: List<ThreadMessageDto> = emptyList())

data class AgySendMessageResponse(
    val ok: Boolean = false,
    @SerializedName("conversation_id") val conversationId: String = "",
    val task: TaskDto? = null,
    @SerializedName("sent_at") val sentAt: Long = 0
)

data class AgyConvAnswerResponse(
    @SerializedName("conversation_id") val conversationId: String = "",
    val delivered: Boolean = false,
    val method: String = "",
    val verified: Boolean = false,
    val message: String = "",
    val error: String = ""
)

@Immutable
data class BlockerItemDto(
    val id: String = "",
    val kind: String = "subtask", // subtask | task | local_session
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    @SerializedName("conversation_id") val conversationId: String = "",
    @SerializedName("agent_tool") val agentTool: String = "",
    @SerializedName("approval_id") val approvalId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    @SerializedName("session_title") val sessionTitle: String = "",
    val status: String = "blocked",
    val blocked: Boolean = true,
    @SerializedName("blocked_reason") val blockedReason: String = "",
    @SerializedName("blocked_since") val blockedSince: Long = 0,
    @SerializedName("blocked_duration_seconds") val blockedDurationSeconds: Long = 0,
    @SerializedName("blocked_duration_text") val blockedDurationText: String = "",
    @SerializedName("waiting_on") val waitingOn: String = "",
    @SerializedName("waiting_on_label") val waitingOnLabel: String = "",
    @SerializedName("last_step_summary") val lastStepSummary: String = "",
    @SerializedName("updated_at") val updatedAt: Long = 0
)

data class BlockerListResponse(
    val blockers: List<BlockerItemDto> = emptyList(),
    val count: Int = 0,
    @SerializedName("generated_at") val generatedAt: Long = 0
)

data class ResolveBlockerResponse(
    val ok: Boolean = false,
    val resolved: Boolean = false,
    val id: String = "",
    val kind: String = "",
    @SerializedName("resolved_at") val resolvedAt: Long = 0
)

@Immutable
data class NotificationSettingsDto(
    val enabled: Boolean = true,
    @SerializedName("cooldown_minutes") val cooldownMinutes: Int = 30,
    @SerializedName("server_native_available") val serverNativeAvailable: Boolean = false
)

@Immutable
data class ProjectDailyBucketDto(
    val date: String = "",
    val label: String = "",
    @SerializedName("done_count") val doneCount: Int = 0,
    @SerializedName("active_count") val activeCount: Int = 0,
    @SerializedName("message_count") val messageCount: Int = 0,
    @SerializedName("user_msg_count") val userMsgCount: Int = 0,
    @SerializedName("agent_msg_count") val agentMsgCount: Int = 0
)

@Immutable
data class ProjectLocalAgentDto(
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    val id: String = "",
    val agent: String = "antigravity",
    val title: String = "",
    @SerializedName("clean_title") val cleanTitle: String = "",
    val project: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    val summary: String = "",
    val status: String = "idle",
    @SerializedName("step_count") val stepCount: Int = 0,
    @SerializedName("updated_at") val updatedAt: Long = 0
) {
    fun toLocalAgentTask(): LocalAgentTaskDto = LocalAgentTaskDto(
        id = id,
        agent = agent,
        title = title,
        cleanTitle = cleanTitle,
        project = project,
        projectId = projectId,
        projectPath = projectPath,
        summary = summary,
        status = status,
        stepCount = stepCount,
        updatedAt = updatedAt
    )
}

@Immutable
data class ProjectOverviewItemDto(
    val key: String = "",
    @SerializedName("project_id") val projectId: String = "",
    val name: String = "",
    val path: String = "",
    val source: String = "",
    @SerializedName("node_ids") val nodeIds: List<String> = emptyList(),
    @SerializedName("node_names") val nodeNames: List<String> = emptyList(),
    val health: String = "idle", // blocked | attention | running | healthy | idle
    @SerializedName("progress_percent") val progressPercent: Int = 0,
    @SerializedName("running_count") val runningCount: Int = 0,
    @SerializedName("waiting_approval_count") val waitingApprovalCount: Int = 0,
    @SerializedName("failed_count") val failedCount: Int = 0,
    @SerializedName("pending_review_count") val pendingReviewCount: Int = 0,
    @SerializedName("pending_confirm_count") val pendingConfirmCount: Int = 0,
    @SerializedName("queued_count") val queuedCount: Int = 0,
    @SerializedName("done_count") val doneCount: Int = 0,
    @SerializedName("cancelled_count") val cancelledCount: Int = 0,
    @SerializedName("total_task_count") val totalTaskCount: Int = 0,
    @SerializedName("attention_count") val attentionCount: Int = 0,
    @SerializedName("local_agent_running_count") val localAgentRunningCount: Int = 0,
    @SerializedName("local_agent_count") val localAgentCount: Int = 0,
    @SerializedName("todo_open_count") val todoOpenCount: Int = 0,
    @SerializedName("todo_done_count") val todoDoneCount: Int = 0,
    @SerializedName("todo_runner") val todoRunner: ProjectTodoRunnerDto? = null,
    @SerializedName("message_count") val messageCount: Int = 0,
    @SerializedName("tool_counts") val toolCounts: Map<String, Int> = emptyMap(),
    @SerializedName("latest_title") val latestTitle: String = "",
    @SerializedName("latest_activity") val latestActivity: String = "",
    @SerializedName("last_active_at") val lastActiveAt: Long = 0,
    @SerializedName("daily_activity") val dailyActivity: List<ProjectDailyBucketDto> = emptyList()
)

@Immutable
data class ProjectOverviewSummaryDto(
    @SerializedName("total_projects") val totalProjects: Int = 0,
    @SerializedName("active_projects") val activeProjects: Int = 0,
    @SerializedName("attention_projects") val attentionProjects: Int = 0,
    @SerializedName("total_running") val totalRunning: Int = 0,
    @SerializedName("total_attention") val totalAttention: Int = 0,
    @SerializedName("total_done_today") val totalDoneToday: Int = 0,
    @SerializedName("total_done") val totalDone: Int = 0,
    @SerializedName("total_messages") val totalMessages: Int = 0
)

@Immutable
data class ProjectOverviewResponse(
    val summary: ProjectOverviewSummaryDto = ProjectOverviewSummaryDto(),
    @SerializedName("activity_series") val activitySeries: List<ProjectDailyBucketDto> = emptyList(),
    val projects: List<ProjectOverviewItemDto> = emptyList()
)

@Immutable
data class ProjectMessageItemDto(
    val id: String = "",
    val kind: String = "message", // message | milestone | approval | agent_session
    val sender: String = "", // controller | node | system | agent
    @SerializedName("msg_type") val msgType: String = "text",
    val title: String = "",
    val content: String = "",
    @SerializedName("task_id") val taskId: String = "",
    @SerializedName("subtask_id") val subTaskId: String = "",
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    @SerializedName("agent_tool") val agentTool: String = "",
    val status: String = "",
    @SerializedName("created_at") val createdAt: Long = 0
)

@Immutable
data class ProjectTodoRunnerDto(
    @SerializedName("project_key") val projectKey: String = "",
    @SerializedName("project_id") val projectId: String = "",
    @SerializedName("project_name") val projectName: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    val status: String = "stopped", // running | watching | paused | stopped
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("agent_tool") val agentTool: String = "auto",
    @SerializedName("executor_type") val executorType: String = "auto",
    @SerializedName("auto_advance") val autoAdvance: Boolean = true,
    @SerializedName("keep_watching") val keepWatching: Boolean = true,
    @SerializedName("stop_on_error") val stopOnError: Boolean = true,
    @SerializedName("current_todo_id") val currentTodoId: String = "",
    @SerializedName("current_todo_title") val currentTodoTitle: String = "",
    @SerializedName("current_task_id") val currentTaskId: String = "",
    @SerializedName("completed_count") val completedCount: Int = 0,
    @SerializedName("open_todo_count") val openTodoCount: Int = 0,
    @SerializedName("last_error") val lastError: String = "",
    @SerializedName("last_message") val lastMessage: String = "",
    @SerializedName("started_at") val startedAt: Long = 0,
    @SerializedName("updated_at") val updatedAt: Long = 0
)

data class ProjectTodoRunnerResponse(
    val runner: ProjectTodoRunnerDto? = null
)

data class ExecuteTodoResponse(
    val task: TaskDto? = null,
    val todo: TaskDto? = null
)

@Immutable
data class ProjectDetailResponse(
    val project: ProjectOverviewItemDto = ProjectOverviewItemDto(),
    val tasks: List<TaskDto> = emptyList(),
    val todos: List<TaskDto> = emptyList(),
    @SerializedName("todo_runner") val todoRunner: ProjectTodoRunnerDto? = null,
    @SerializedName("local_agents") val localAgents: List<ProjectLocalAgentDto> = emptyList(),
    val approvals: List<ApprovalDto> = emptyList(),
    val messages: List<ProjectMessageItemDto> = emptyList(),
    @SerializedName("activity_series") val activitySeries: List<ProjectDailyBucketDto> = emptyList()
)

@Immutable
data class UsageTokenTotalsDto(
    @SerializedName("input_tokens") val inputTokens: Long = 0,
    @SerializedName("output_tokens") val outputTokens: Long = 0,
    @SerializedName("cache_read_tokens") val cacheReadTokens: Long = 0,
    @SerializedName("cache_write_tokens") val cacheWriteTokens: Long = 0,
    @SerializedName("reasoning_tokens") val reasoningTokens: Long = 0,
    @SerializedName("total_tokens") val totalTokens: Long = 0,
    @SerializedName("net_tokens") val netTokens: Long = 0,
    @SerializedName("cache_hit_rate") val cacheHitRate: Double = 0.0,
    @SerializedName("estimated_cost_usd") val estimatedCostUsd: Double = 0.0,
    @SerializedName("estimated_cost_cny") val estimatedCostCny: Double = 0.0
) {
    fun effectiveNetTokens(): Long {
        if (netTokens > 0L || (totalTokens == 0L && cacheReadTokens == 0L)) return netTokens
        val diff = totalTokens - cacheReadTokens
        if (totalTokens > 0L && diff >= 0L) return diff
        return (inputTokens + cacheWriteTokens + outputTokens).coerceAtLeast(0L)
    }

    fun displayTokens(netMode: Boolean): Long = if (netMode) effectiveNetTokens() else totalTokens
}

@Immutable
data class UsageAgentStatDto(
    val agent: String = "",
    @SerializedName("display_name") val displayName: String = "",
    @SerializedName("active_model") val activeModel: String = "",
    val provider: String = "",
    val sessions: Int = 0,
    val steps: Int = 0,
    val tasks: Int = 0,
    @SerializedName("token_tracked") val tokenTracked: Boolean = true,
    val note: String = "",
    val tokens: UsageTokenTotalsDto = UsageTokenTotalsDto()
)

@Immutable
data class UsageModelStatDto(
    val agent: String = "",
    val model: String = "",
    val sessions: Int = 0,
    val requests: Int = 0,
    val tokens: UsageTokenTotalsDto = UsageTokenTotalsDto()
)

@Immutable
data class UsageProjectStatDto(
    val project: String = "",
    @SerializedName("project_path") val projectPath: String = "",
    val sessions: Int = 0,
    val steps: Int = 0,
    val tasks: Int = 0,
    val agents: List<String> = emptyList(),
    @SerializedName("last_active_at") val lastActiveAt: Long = 0,
    val tokens: UsageTokenTotalsDto = UsageTokenTotalsDto()
)

@Immutable
data class UsageDailyBucketDto(
    val date: String = "",
    val label: String = "",
    @SerializedName("codex_tokens") val codexTokens: Long = 0,
    @SerializedName("claude_tokens") val claudeTokens: Long = 0,
    @SerializedName("antigravity_tokens") val antigravityTokens: Long = 0,
    @SerializedName("omp_tokens") val ompTokens: Long = 0,
    @SerializedName("total_tokens") val totalTokens: Long = 0,
    @SerializedName("cache_read_tokens") val cacheReadTokens: Long = 0,
    @SerializedName("net_codex_tokens") val netCodexTokens: Long = 0,
    @SerializedName("net_claude_tokens") val netClaudeTokens: Long = 0,
    @SerializedName("net_antigravity_tokens") val netAntigravityTokens: Long = 0,
    @SerializedName("net_omp_tokens") val netOmpTokens: Long = 0,
    @SerializedName("net_total_tokens") val netTotalTokens: Long = 0,
    val sessions: Int = 0,
    val steps: Int = 0,
    @SerializedName("estimated_cost_usd") val estimatedCostUsd: Double = 0.0,
    @SerializedName("estimated_cost_cny") val estimatedCostCny: Double = 0.0
) {
    private fun hasNetBreakdown(): Boolean =
        netTotalTokens > 0L || cacheReadTokens > 0L ||
            netCodexTokens > 0L || netClaudeTokens > 0L || netAntigravityTokens > 0L || netOmpTokens > 0L

    fun displayCodexTokens(netMode: Boolean): Long = if (netMode && hasNetBreakdown()) netCodexTokens else codexTokens
    fun displayClaudeTokens(netMode: Boolean): Long = if (netMode && hasNetBreakdown()) netClaudeTokens else claudeTokens
    fun displayAntigravityTokens(netMode: Boolean): Long = if (netMode && hasNetBreakdown()) netAntigravityTokens else antigravityTokens
    fun displayOmpTokens(netMode: Boolean): Long = if (netMode && hasNetBreakdown()) netOmpTokens else ompTokens
    fun displayTotalTokens(netMode: Boolean): Long = if (netMode && hasNetBreakdown()) netTotalTokens else totalTokens
}

@Immutable
data class UsageFilterOptionsDto(
    val agents: List<String> = emptyList(),
    val models: List<String> = emptyList(),
    val projects: List<String> = emptyList()
)

@Immutable
data class UsageQuotaInfoDto(
    val agent: String = "",
    val group: String = "",
    val label: String = "",
    val window: String = "",
    @SerializedName("plan_type") val planType: String = "",
    @SerializedName("used_percent") val usedPercent: Double = 0.0,
    @SerializedName("remaining_percent") val remainingPercent: Double = 0.0,
    @SerializedName("window_minutes") val windowMinutes: Int = 0,
    @SerializedName("resets_at") val resetsAt: Long = 0,
    val source: String = ""
)

@Immutable
data class UsageResetCreditInfoDto(
    @SerializedName("available_count") val availableCount: Int = 0,
    @SerializedName("next_expires_at") val nextExpiresAt: Long = 0,
    val title: String = ""
)

@Immutable
data class UsageResetFeedInfoDto(
    @SerializedName("reset_today") val resetToday: Boolean = false,
    @SerializedName("last_reset_at") val lastResetAt: Long = 0,
    @SerializedName("last_reset_label") val lastResetLabel: String = ""
)

@Immutable
data class UsageStatsRespDto(
    val range: String = "7d",
    @SerializedName("start_date") val startDate: String = "",
    @SerializedName("end_date") val endDate: String = "",
    @SerializedName("filter_agent") val filterAgent: String = "",
    @SerializedName("filter_model") val filterModel: String = "",
    @SerializedName("filter_project") val filterProject: String = "",
    @SerializedName("filter_options") val filterOptions: UsageFilterOptionsDto? = null,
    @SerializedName("node_id") val nodeId: String = "",
    @SerializedName("node_name") val nodeName: String = "",
    @SerializedName("generated_at") val generatedAt: Long = 0,
    val totals: UsageTokenTotalsDto = UsageTokenTotalsDto(),
    @SerializedName("total_sessions") val totalSessions: Int = 0,
    @SerializedName("total_steps") val totalSteps: Int = 0,
    @SerializedName("total_tasks") val totalTasks: Int = 0,
    @SerializedName("active_projects") val activeProjects: Int = 0,
    @SerializedName("automation_sessions") val automationSessions: Int = 0,
    @SerializedName("detailed_sessions") val detailedSessions: Int = 0,
    @SerializedName("by_agent") val byAgent: List<UsageAgentStatDto> = emptyList(),
    @SerializedName("by_model") val byModel: List<UsageModelStatDto> = emptyList(),
    @SerializedName("by_project") val byProject: List<UsageProjectStatDto> = emptyList(),
    val daily: List<UsageDailyBucketDto> = emptyList(),
    val quotas: List<UsageQuotaInfoDto> = emptyList(),
    @SerializedName("codex_reset_credits") val codexResetCredits: UsageResetCreditInfoDto? = null,
    @SerializedName("codex_reset_feed") val codexResetFeed: UsageResetFeedInfoDto? = null,
    val notes: List<String> = emptyList(),
    val error: String = ""
)

@Immutable
data class ClipboardItemDto(
    val id: String = "",
    val kind: String = "text", // "text" | "image"
    val text: String = "",
    val preview: String = "",
    @SerializedName("mime_type") val mimeType: String = "",
    @SerializedName("image_url") val imageUrl: String = "",
    @SerializedName("node_image_url") val nodeImageUrl: String = "",
    val width: Int = 0,
    val height: Int = 0,
    @SerializedName("size_bytes") val sizeBytes: Long = 0,
    val sha256: String = "",
    @SerializedName("source_device") val sourceDevice: String = "",
    @SerializedName("source_node_id") val sourceNodeId: String = "",
    @SerializedName("source_name") val sourceName: String = "",
    @SerializedName("target_node_id") val targetNodeId: String = "",
    @SerializedName("auto_sync") val autoSync: Boolean = false,
    @SerializedName("created_at") val createdAt: Long = 0
)

data class ClipboardPushReqDto(
    @SerializedName("open_url") val openUrl: String? = null,
    val kind: String = "text",
    val text: String? = null,
    @SerializedName("mime_type") val mimeType: String? = null,
    @SerializedName("image_b64") val imageB64: String? = null,
    val width: Int = 0,
    val height: Int = 0,
    val sha256: String? = null,
    @SerializedName("source_device") val sourceDevice: String = "android",
    @SerializedName("source_name") val sourceName: String = "Android 手机",
    @SerializedName("target_node_id") val targetNodeId: String? = null,
    @SerializedName("auto_sync") val autoSync: Boolean = false,
    @SerializedName("also_paste") val alsoPaste: Boolean = false
)

data class ClipboardListRespDto(
    val items: List<ClipboardItemDto> = emptyList(),
    val limit: Int = 30
)

data class ClipboardPushRespDto(
    val item: ClipboardItemDto? = null,
    val deduped: Boolean = false
)

data class ClipboardPullRespDto(
    val empty: Boolean = false,
    val item: ClipboardItemDto? = null
)

data class ClipboardClearedEventDto(
    @SerializedName("deleted_id") val deletedId: String = ""
)
