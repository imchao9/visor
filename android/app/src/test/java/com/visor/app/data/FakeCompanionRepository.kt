package com.visor.app.data

import java.util.concurrent.atomic.AtomicLong

/**
 * Test-only in-memory fake implementing [CompanionRepository].
 * Strictly restricted to `src/test` so production runtime paths never depend on mocks.
 */
class FakeCompanionRepository(
    private val clock: () -> Long = { 1_700_000_000L }
) : CompanionRepository {
    private val seq = AtomicLong(1L)
    private val sessions = LinkedHashMap<String, CompanionSessionDto>()
    private val goals = LinkedHashMap<String, GrowthGoalDto>()
    var nextError: Throwable? = null

    override suspend fun getContext(role: CompanionRole): Result<CompanionContextDto> {
        nextError?.let { return Result.failure(it) }
        val goalList = goals.values.toList()
        val avg = if (goalList.isEmpty()) 0 else goalList.sumOf { it.progress } / goalList.size
        return Result.success(
            CompanionContextDto(
                role = role.apiValue,
                modelConfigured = true,
                modelName = "test-fake-model",
                generatedAt = clock(),
                metrics = CompanionContextMetricsDto(
                    goalsTotal = goalList.size,
                    goalsAvgProgress = avg,
                    companionSessions = sessions.values.count { it.role == role.apiValue }
                ),
                goals = goalList
            )
        )
    }

    override suspend fun listSessions(role: CompanionRole): Result<List<CompanionSessionDto>> {
        nextError?.let { return Result.failure(it) }
        return Result.success(sessions.values.filter { it.role == role.apiValue })
    }

    override suspend fun createSession(role: CompanionRole, title: String, topicTag: String): Result<CompanionSessionDto> {
        nextError?.let { return Result.failure(it) }
        val now = clock()
        val id = "${role.apiValue}_test_${seq.incrementAndGet()}"
        val sess = CompanionSessionDto(
            id = id,
            role = role.apiValue,
            title = title.ifBlank { "测试会话" },
            topicTag = topicTag,
            createdAt = now,
            updatedAt = now
        )
        sessions[id] = sess
        return Result.success(sess)
    }

    override suspend fun getMessages(sessionId: String): Result<List<CompanionMessageDto>> {
        nextError?.let { return Result.failure(it) }
        val s = sessions[sessionId] ?: return Result.failure(IllegalArgumentException("session not found"))
        return Result.success(s.messages)
    }

    override suspend fun sendMessage(
        role: CompanionRole,
        sessionId: String,
        content: String,
        contextTags: List<String>
    ): Result<SendCompanionMessageResponse> {
        nextError?.let { return Result.failure(it) }
        val now = clock()
        val sid = sessionId.ifBlank { "${role.apiValue}_test_${seq.incrementAndGet()}" }
        val existing = sessions[sid]
        val userMsg = CompanionMessageDto(
            id = "u_${seq.incrementAndGet()}",
            sessionId = sid,
            role = CompanionMessageRole.USER.apiValue,
            content = content,
            createdAt = now
        )
        val replyMsg = CompanionMessageDto(
            id = "a_${seq.incrementAndGet()}",
            sessionId = sid,
            role = CompanionMessageRole.COMPANION.apiValue,
            content = "test reply: $content",
            createdAt = now,
            meta = mapOf("source" to "test_fake")
        )
        val updated = (existing ?: CompanionSessionDto(id = sid, role = role.apiValue, title = content, createdAt = now))
            .copy(updatedAt = now, messages = (existing?.messages ?: emptyList()) + listOf(userMsg, replyMsg))
        sessions[sid] = updated
        return Result.success(SendCompanionMessageResponse(userMsg, replyMsg, updated))
    }

    override suspend fun deleteSession(sessionId: String): Result<Unit> {
        nextError?.let { return Result.failure(it) }
        sessions.remove(sessionId)
        return Result.success(Unit)
    }

    override suspend fun listGrowthGoals(): Result<List<GrowthGoalDto>> {
        nextError?.let { return Result.failure(it) }
        return Result.success(goals.values.toList())
    }

    override suspend fun createGrowthGoal(req: CreateGrowthGoalRequest): Result<GrowthGoalDto> {
        nextError?.let { return Result.failure(it) }
        val now = clock()
        val g = GrowthGoalDto(
            id = "goal_${seq.incrementAndGet()}",
            title = req.title,
            description = req.description,
            category = req.category,
            progress = req.progress,
            createdAt = now,
            updatedAt = now
        )
        goals[g.id] = g
        return Result.success(g)
    }

    override suspend fun updateGrowthGoal(goalId: String, req: UpdateGrowthGoalRequest): Result<GrowthGoalDto> {
        nextError?.let { return Result.failure(it) }
        val existing = goals[goalId] ?: return Result.failure(IllegalArgumentException("goal not found"))
        val updated = existing.copy(
            title = req.title ?: existing.title,
            description = req.description ?: existing.description,
            category = req.category ?: existing.category,
            progress = req.progress ?: existing.progress,
            status = req.status ?: existing.status,
            updatedAt = clock()
        )
        goals[goalId] = updated
        return Result.success(updated)
    }

    override suspend fun deleteGrowthGoal(goalId: String): Result<Unit> {
        nextError?.let { return Result.failure(it) }
        goals.remove(goalId)
        return Result.success(Unit)
    }
}
