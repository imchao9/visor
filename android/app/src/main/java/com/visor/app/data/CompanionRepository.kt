package com.visor.app.data

/**
 * Contract for Companion (Growth Mentor & Assistant) backed by real Visor Go server endpoints:
 * - GET    /api/v1/companions/{role}/context
 * - GET    /api/v1/companions/{role}/sessions
 * - POST   /api/v1/companions/{role}/sessions
 * - POST   /api/v1/companions/{role}/messages
 * - DELETE /api/v1/companions/sessions/{sessionId}
 * - GET    /api/v1/companions/sessions/{sessionId}/messages
 * - POST   /api/v1/companions/sessions/{sessionId}/messages
 * - GET    /api/v1/companions/mentor/goals
 * - POST   /api/v1/companions/mentor/goals
 * - PATCH  /api/v1/companions/mentor/goals/{id}
 * - DELETE /api/v1/companions/mentor/goals/{id}
 */
interface CompanionRepository {
    suspend fun getContext(role: CompanionRole): Result<CompanionContextDto>

    suspend fun listSessions(role: CompanionRole): Result<List<CompanionSessionDto>>

    suspend fun createSession(
        role: CompanionRole,
        title: String = "",
        topicTag: String = ""
    ): Result<CompanionSessionDto>

    suspend fun getMessages(sessionId: String): Result<List<CompanionMessageDto>>

    suspend fun sendMessage(
        role: CompanionRole,
        sessionId: String,
        content: String,
        contextTags: List<String> = emptyList()
    ): Result<SendCompanionMessageResponse>

    suspend fun deleteSession(sessionId: String): Result<Unit>

    suspend fun listGrowthGoals(): Result<List<GrowthGoalDto>>

    suspend fun createGrowthGoal(req: CreateGrowthGoalRequest): Result<GrowthGoalDto>

    suspend fun updateGrowthGoal(goalId: String, req: UpdateGrowthGoalRequest): Result<GrowthGoalDto>

    suspend fun deleteGrowthGoal(goalId: String): Result<Unit>
}

/**
 * Production repository delegating exclusively to the real Visor backend API.
 * Never falls back to local mocks or hardcoded replies on failure.
 */
class RemoteCompanionRepository(
    private val api: VisorApi
) : CompanionRepository {

    override suspend fun getContext(role: CompanionRole): Result<CompanionContextDto> =
        api.getCompanionContext(role.apiValue)

    override suspend fun listSessions(role: CompanionRole): Result<List<CompanionSessionDto>> =
        api.listCompanionSessions(role.apiValue)

    override suspend fun createSession(
        role: CompanionRole,
        title: String,
        topicTag: String
    ): Result<CompanionSessionDto> =
        api.createCompanionSession(role.apiValue, title, topicTag)

    override suspend fun getMessages(sessionId: String): Result<List<CompanionMessageDto>> {
        val sid = sessionId.trim()
        if (sid.isEmpty()) {
            return Result.failure(IllegalArgumentException("会话 ID 不能为空"))
        }
        return api.getCompanionMessages(sid)
    }

    override suspend fun sendMessage(
        role: CompanionRole,
        sessionId: String,
        content: String,
        contextTags: List<String>
    ): Result<SendCompanionMessageResponse> {
        val trimmed = content.trim()
        if (trimmed.isEmpty()) {
            return Result.failure(IllegalArgumentException("消息内容不能为空"))
        }
        return api.sendCompanionMessage(
            role = role.apiValue,
            sessionId = sessionId.trim(),
            content = trimmed,
            contextTags = contextTags
        )
    }

    override suspend fun deleteSession(sessionId: String): Result<Unit> {
        val sid = sessionId.trim()
        if (sid.isEmpty()) {
            return Result.failure(IllegalArgumentException("会话 ID 不能为空"))
        }
        return api.deleteCompanionSession(sid)
    }

    override suspend fun listGrowthGoals(): Result<List<GrowthGoalDto>> =
        api.listMentorGoals()

    override suspend fun createGrowthGoal(req: CreateGrowthGoalRequest): Result<GrowthGoalDto> {
        if (req.title.trim().isEmpty()) {
            return Result.failure(IllegalArgumentException("目标标题不能为空"))
        }
        return api.createMentorGoal(req)
    }

    override suspend fun updateGrowthGoal(goalId: String, req: UpdateGrowthGoalRequest): Result<GrowthGoalDto> {
        val id = goalId.trim()
        if (id.isEmpty()) {
            return Result.failure(IllegalArgumentException("目标 ID 不能为空"))
        }
        return api.updateMentorGoal(id, req)
    }

    override suspend fun deleteGrowthGoal(goalId: String): Result<Unit> {
        val id = goalId.trim()
        if (id.isEmpty()) {
            return Result.failure(IllegalArgumentException("目标 ID 不能为空"))
        }
        return api.deleteMentorGoal(id)
    }
}
