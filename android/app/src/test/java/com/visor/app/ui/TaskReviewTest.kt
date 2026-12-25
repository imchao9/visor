package com.visor.app.ui

import com.visor.app.data.BlockerItemDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.data.ThreadMessageDto
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class TaskReviewTest {
    private val ids = listOf("first", "second")
    private val state = VisorUiState(
        tasks = listOf(TaskDto(status = "pending_review", subtasks = ids.map { SubTaskDto(id = it, status = "pending_review") })),
        blockers = ids.map { BlockerItemDto(subTaskId = it) },
        recentReplies = ids.associateWith { ThreadMessageDto(id = it, subTaskId = it) }
    )

    @Test
    fun partialBatchOnlyRemovesSuccessfulReviews() {
        val partial = state.afterReview(setOf("first"), state.recentReplies, approve = true)
        assertEquals("pending_review", partial.tasks.single().status)
        assertEquals(listOf("done", "pending_review"), partial.tasks.single().subtasks.map { it.status })
        assertEquals(listOf("second"), partial.blockers.map { it.subTaskId })
        assertEquals(setOf("second"), partial.recentReplies.keys)
        val done = partial.afterReview(setOf("second"), partial.recentReplies, approve = true)
        assertEquals("done", done.tasks.single().status)
        assertTrue(done.recentReplies.isEmpty())
    }

    @Test
    fun lateReplySurvivesApprovalAndRejection() {
        val latest = state.copy(recentReplies = state.recentReplies + ("first" to ThreadMessageDto(id = "new", subTaskId = "first")))
        for (approve in listOf(false, true)) {
            val result = latest.afterReview(ids.toSet(), state.recentReplies, approve)
            assertEquals("new", result.recentReplies.values.single().id)
            if (!approve) assertEquals(state.tasks, result.tasks)
        }
    }

    @Test
    fun rejectionReportsRedispatchFailureWithoutShowingRawError() {
        assertEquals("已打回，尚未成功重派，请查看任务状态", rejectionNotice(mapOf("redispatch_error" to "offline"), "修改"))
        assertEquals("已附带修改要求并重新派发", rejectionNotice(mapOf("redispatch_error" to ""), "修改"))
    }
}
