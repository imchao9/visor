package com.visor.app.data

import androidx.compose.runtime.Immutable
import com.google.gson.annotations.SerializedName

/**
 * Companion capability role shared across Assistant (execution-focused)
 * and Mentor (coaching / reflection-focused) experiences.
 */
enum class CompanionRole(
    val apiValue: String,
    val displayName: String,
    val badgeLabel: String
) {
    ASSISTANT(
        apiValue = "assistant",
        displayName = "助理",
        badgeLabel = "执行助理"
    ),
    MENTOR(
        apiValue = "mentor",
        displayName = "导师",
        badgeLabel = "成长导师"
    );

    companion object {
        fun fromApiValue(value: String): CompanionRole =
            entries.firstOrNull { it.apiValue.equals(value.trim(), ignoreCase = true) } ?: ASSISTANT
    }
}

enum class CompanionMessageRole(val apiValue: String) {
    USER("user"),
    COMPANION("assistant"),
    SYSTEM("system")
}

enum class CompanionMessageStatus(val apiValue: String) {
    SENDING("sending"),
    SENT("sent"),
    ERROR("error")
}

@Immutable
data class CompanionGuideCard(
    val id: String = "",
    val role: String = CompanionRole.MENTOR.apiValue,
    val title: String = "",
    val subtitle: String = "",
    val prompt: String = "",
    val tag: String = "",
    val grounded: Boolean = false
) {
    fun companionRole(): CompanionRole = CompanionRole.fromApiValue(role)
}

@Immutable
data class CompanionMessageDto(
    val id: String = "",
    @SerializedName("session_id") val sessionId: String = "",
    val role: String = CompanionMessageRole.COMPANION.apiValue, // user | assistant | system
    val content: String = "",
    @SerializedName("created_at") val createdAt: Long = 0L, // Unix epoch seconds
    val status: String = CompanionMessageStatus.SENT.apiValue, // sending | sent | error
    val suggestions: List<String> = emptyList(),
    val meta: Map<String, String> = emptyMap()
)

@Immutable
data class CompanionSessionDto(
    val id: String = "",
    val role: String = CompanionRole.ASSISTANT.apiValue, // assistant | mentor
    val title: String = "",
    val summary: String = "",
    @SerializedName("topic_tag") val topicTag: String = "",
    val pinned: Boolean = false,
    @SerializedName("unread_count") val unreadCount: Int = 0,
    @SerializedName("message_count") val messageCount: Int = 0,
    @SerializedName("created_at") val createdAt: Long = 0L,
    @SerializedName("updated_at") val updatedAt: Long = 0L,
    val messages: List<CompanionMessageDto> = emptyList()
)

@Immutable
data class GrowthGoalDto(
    val id: String = "",
    val title: String = "",
    val description: String = "",
    val category: String = "能力跃迁",
    val progress: Int = 0, // 0..100
    val status: String = "active", // active | completed | paused
    @SerializedName("target_date") val targetDate: Long? = null,
    val notes: String = "",
    @SerializedName("created_at") val createdAt: Long = 0L,
    @SerializedName("updated_at") val updatedAt: Long = 0L
)

@Immutable
data class CompanionContextMetricsDto(
    @SerializedName("tasks_total") val tasksTotal: Int = 0,
    @SerializedName("tasks_done") val tasksDone: Int = 0,
    @SerializedName("tasks_running") val tasksRunning: Int = 0,
    @SerializedName("tasks_failed") val tasksFailed: Int = 0,
    @SerializedName("tasks_pending_review") val tasksPendingReview: Int = 0,
    @SerializedName("pending_approvals") val pendingApprovals: Int = 0,
    @SerializedName("running_local_agents") val runningLocalAgents: Int = 0,
    @SerializedName("bug_done_7d") val bugDone7d: Int = 0,
    @SerializedName("todos_total") val todosTotal: Int = 0,
    @SerializedName("todos_done") val todosDone: Int = 0,
    @SerializedName("goals_total") val goalsTotal: Int = 0,
    @SerializedName("goals_completed") val goalsCompleted: Int = 0,
    @SerializedName("goals_avg_progress") val goalsAvgProgress: Int = 0,
    @SerializedName("active_projects") val activeProjects: Int = 0,
    @SerializedName("online_nodes") val onlineNodes: Int = 0,
    @SerializedName("companion_sessions") val companionSessions: Int = 0
)

@Immutable
data class CompanionRecentTaskDto(
    val id: String = "",
    val title: String = "",
    @SerializedName("project_name") val projectName: String = "",
    val kind: String = "",
    val status: String = "",
    val summary: String = "",
    @SerializedName("updated_at") val updatedAt: Long = 0L
)

@Immutable
data class CompanionContextDto(
    val role: String = CompanionRole.MENTOR.apiValue,
    @SerializedName("model_configured") val modelConfigured: Boolean = false,
    @SerializedName("model_name") val modelName: String = "",
    @SerializedName("generated_at") val generatedAt: Long = 0L,
    val metrics: CompanionContextMetricsDto = CompanionContextMetricsDto(),
    val goals: List<GrowthGoalDto> = emptyList(),
    @SerializedName("open_todos") val openTodos: List<CompanionRecentTaskDto> = emptyList(),
    @SerializedName("recent_tasks") val recentTasks: List<CompanionRecentTaskDto> = emptyList(),
    @SerializedName("active_projects") val activeProjects: List<String> = emptyList(),
    @SerializedName("guide_cards") val guideCards: List<CompanionGuideCard> = emptyList()
)

data class CreateCompanionSessionRequest(
    val role: String,
    val title: String = "",
    @SerializedName("topic_tag") val topicTag: String = ""
)

data class SendCompanionMessageRequest(
    @SerializedName("session_id") val sessionId: String = "",
    val role: String,
    val content: String,
    @SerializedName("context_tags") val contextTags: List<String> = emptyList()
)

data class CompanionSessionsResponse(
    val sessions: List<CompanionSessionDto> = emptyList()
)

data class CompanionMessagesResponse(
    val messages: List<CompanionMessageDto> = emptyList()
)

data class SendCompanionMessageResponse(
    @SerializedName("user_message") val userMessage: CompanionMessageDto,
    @SerializedName("reply_message") val replyMessage: CompanionMessageDto,
    val session: CompanionSessionDto? = null
)

data class GrowthGoalsResponse(
    val goals: List<GrowthGoalDto> = emptyList()
)

data class CreateGrowthGoalRequest(
    val title: String,
    val description: String = "",
    val category: String = "能力跃迁",
    val progress: Int = 0,
    val notes: String = ""
)

data class UpdateGrowthGoalRequest(
    val title: String? = null,
    val description: String? = null,
    val category: String? = null,
    val progress: Int? = null,
    val status: String? = null,
    val notes: String? = null
)
