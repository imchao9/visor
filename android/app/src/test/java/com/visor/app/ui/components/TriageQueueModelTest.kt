package com.visor.app.ui.components

import com.visor.app.data.ApprovalDto
import com.visor.app.data.BlockerItemDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TriageQueueModelTest {

    @Test
    fun `manual stop detection distinguishes emergency stop from normal review`() {
        assertTrue(isManualStopReason("第 6 步前检测到本机人工移动鼠标（位移 218pt），已自动急停并交还控制权"))
        assertFalse(isManualStopReason("已在 Antigravity 桌面端执行完成，请点击跳到对应对话查看详情"))
    }

    @Test
    fun `buildAttentionTriageItems orders P0 approvals before P2 reviews and marks stop semantics`() {
        val now = 2_000_000L
        val apr = ApprovalDto(
            id = "apr_1",
            taskId = "task_apr",
            subTaskId = "sub_apr",
            nodeId = "node_1",
            nodeName = "主力Mac",
            toolName = "shell",
            description = "rm -rf /tmp/test",
            createdAt = now - 60
        )
        val normalReview = TaskDto(
            id = "task_rev_1",
            title = "四个项目的裁决",
            kind = "single_agent",
            status = "pending_review",
            projectName = "Visor",
            updatedAt = now - 3600,
            subtasks = listOf(
                SubTaskDto(
                    id = "sub_rev_1",
                    taskId = "task_rev_1",
                    nodeId = "node_1",
                    status = "pending_review",
                    summary = "已在 Antigravity 桌面端执行完成",
                    updatedAt = now - 3600
                )
            )
        )
        val stopReview = TaskDto(
            id = "task_rev_2",
            title = "竖屏模式优化",
            kind = "single_agent",
            status = "pending_review",
            updatedAt = now - 1800,
            subtasks = listOf(
                SubTaskDto(
                    id = "sub_rev_2",
                    taskId = "task_rev_2",
                    nodeId = "node_1",
                    status = "pending_review",
                    summary = "第 6 步前检测到本机人工移动鼠标（位移 218pt），已自动急停并交还控制权",
                    updatedAt = now - 1800
                )
            )
        )

        val items = buildAttentionTriageItems(
            blockers = emptyList(),
            pendingApprovals = listOf(apr),
            tasks = listOf(normalReview, stopReview),
            nodes = emptyList(),
            nowUnix = now
        )

        assertEquals(3, items.size)
        assertEquals("P0", items[0].priority)
        assertEquals("apr_1", items[0].approvalId)

        assertEquals("P2", items[1].priority)
        assertEquals("task:task_rev_1", items[1].uid)
        assertTrue(items[1].isPendingReview)
        assertFalse(items[1].isManualStop)

        assertEquals("P2", items[2].priority)
        assertEquals("task:task_rev_2", items[2].uid)
        assertTrue(items[2].isPendingReview)
        assertTrue(items[2].isManualStop)
    }

    private val review = SubTaskDto(id = "review", nodeId = "A", status = "pending_review", summary = "页面检查通过", latestRunId = "first")
    private val failure = SubTaskDto(id = "failure", nodeId = "B", status = "failed", errorMessage = "提交超时")
    private val pair = TaskDto(id = "pair", kind = "multi_fanout", status = "failed", subtasks = listOf(review, failure))

    @Test fun mixedTargetsRetainDistinctActionsEvenWhenOnlyOneHasABlocker() {
        val blocker = BlockerItemDto(id = "b", taskId = pair.id, subTaskId = failure.id, status = "failed")
        val items = buildAttentionTriageItems(listOf(blocker), emptyList(), listOf(pair), emptyList())
        assertEquals(listOf("failure", "review"), items.map { it.subTaskId })
        assertEquals(listOf("提交超时", "页面检查通过"), items.map { it.reason })
        assertEquals(listOf("b", ""), items.map { it.blockerId })
        assertEquals(2, items.distinctBy { it.uid }.size)
    }

    @Test fun differentApprovalsOnSameTaskRemainReachable() {
        val approvals = listOf(review, failure).map {
            ApprovalDto(id = "approval-" + it.id, taskId = pair.id, subTaskId = it.id, nodeId = it.nodeId)
        }
        val t = pair.copy(subtasks = pair.subtasks.map { it.copy(status = "waiting_approval") })
        val items = buildAttentionTriageItems(emptyList(), approvals, listOf(t), emptyList())
        assertEquals(approvals.map { it.id }.toSet(), items.map { it.approvalId }.toSet())
        assertEquals(2, items.size)
    }

    @Test fun batchSkipsStaleResultsAndManualStops() {
        val row = buildAttentionTriageItems(emptyList(), emptyList(), listOf(pair), emptyList()).single { it.isPendingReview }
        assertTrue(row.stillReviewable(listOf(pair)))
        for (changed in listOf(review.copy(status = "done"), review.copy(latestRunId = "second"),
            review.copy(nodeId = "B"), review.copy(summary = "不同结果"))) {
            assertFalse(row.stillReviewable(listOf(pair.copy(subtasks = listOf(changed)))))
        }
        assertFalse(row.copy(reason = "已交还控制权").canBatchReview)
        assertFalse(row.copy(runId = "").canBatchReview)
        assertFalse(row.stillReviewable(listOf(pair.copy(status = "cancelled"))))
    }

    @Test fun inboxDoesNotRepeatReviewsOrHideRunningSiblings() {
        val single = TaskDto(id = "one", kind = "single_agent", status = "pending_review",
            subtasks = listOf(review.copy(id = "one-review")))
        val running = failure.copy(status = "running")
        val tasks = listOf(single, pair.copy(status = "running", subtasks = listOf(review, running)))
        val inbox = buildAttentionTriageItems(emptyList(), emptyList(), tasks, emptyList())
        val catalog = UnifiedTaskCatalog.buildUnifiedItems(emptyList(), tasks)
        val groups = UnifiedTaskCatalog.focusGroups(catalog, emptyList(), inbox)
        assertEquals(2, inbox.size)
        assertEquals("running", groups.single().items.single().statusDetail)
        assertEquals(running.id, groups.single().items.single().primarySub?.id)
    }

    @Test fun oldBlockerCannotResurfaceAnAcceptedResult() {
        val old = BlockerItemDto(id = "b", taskId = pair.id, subTaskId = review.id, status = "pending_review")
        val t = pair.copy(subtasks = listOf(review.copy(status = "done"), failure))
        val inbox = buildAttentionTriageItems(listOf(old), emptyList(), listOf(t), emptyList())
        assertEquals(failure.id, inbox.single().subTaskId)
    }
}
