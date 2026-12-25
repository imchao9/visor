package com.visor.app.ui.screens

import com.visor.app.data.ApprovalDto
import com.visor.app.data.NodeDto
import com.visor.app.data.ProjectDetailResponse
import com.visor.app.data.ProjectLocalAgentDto
import com.visor.app.data.ProjectOverviewItemDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.dispatchLabel
import com.visor.app.ui.dispatchTargetIds
import org.junit.Assert.*
import org.junit.Test

class ProjectFeedTest {
    private val done = SubTaskDto(id = "a", nodeId = "A", status = "done", updatedAt = 20)
    private val pending = SubTaskDto(id = "b", nodeId = "B", status = "pending_review", updatedAt = 25)
    private val task = TaskDto(id = "t", kind = "multi_fanout", status = "pending_review",
        subtasks = listOf(done, pending))
    private val detail = ProjectDetailResponse(tasks = listOf(task))

    @Test fun eachComputerHasItsOwnStatusTargetAndRow() {
        val rows = projectEntries(detail).filterIsInstance<ProjectConvEntry.TaskEntry>()
        assertEquals(listOf("b", "a"), rows.map { it.sub?.id })
        assertEquals(2, rows.map { it.key }.distinct().size)
        assertEquals(ProjectFilter.ACTION, rows.first().filter)
        assertEquals("B", rows.first().computer)
        assertEquals("A", rows.single { it.resumable }.computer)
    }

    @Test fun failedAndQueuedWorkAreNotArchivedOrReportedAsRunning() {
        val states = listOf("done", "queued", "running", "failed", "pending_review", "waiting_approval")
        val rows = projectEntries(detail.copy(tasks = states.map {
            task.copy(id = it, status = it, subtasks = listOf(done.copy(status = it)))
        }))
        assertEquals(listOf("waiting_approval", "failed", "pending_review", "running", "queued", "done"), rows.map { it.status })
        assertEquals(1, rows.count { it.filter == ProjectFilter.RUNNING })
        assertEquals(1, rows.count { it.filter == ProjectFilter.QUEUED })
    }

    @Test fun resumeChoosesLatestValidThreadNotCancelledWork() {
        val agent = ProjectLocalAgentDto(id = "thread", nodeId = "B", status = "idle", updatedAt = 50)
        val rows = projectEntries(detail.copy(tasks = listOf(task,
            task.copy(id = "x", status = "cancelled", subtasks = listOf(done.copy(updatedAt = 100)))),
            localAgents = listOf(agent, agent.copy(id = "", updatedAt = 200))))
        assertEquals("session:B:thread", rows.first { it.resumable }.key)
        assertFalse(rows.single { it.status == "cancelled" }.resumable)
    }

    @Test fun confirmationBelongsToTheWholeTaskAndApprovalsStayInTheirProject() {
        val confirmation = projectEntries(detail.copy(tasks = listOf(task.copy(status = "pending_confirm")))).single()
        assertEquals("pending_confirm", confirmation.status)
        val a = ApprovalDto(id = "1", taskId = "t")
        val b = a.copy(id = "2")
        assertEquals(listOf(a, b), detail.copy(approvals = listOf(a))
            .pendingProjectApprovals(listOf(a, b, a.copy(id = "3", taskId = "other"))))
    }

    @Test fun targetLabelUsesSameOnlineComputersAsDispatch() {
        val project = ProjectOverviewItemDto(nodeIds = listOf("A","B","B"), pendingReviewCount = 1)
        val a = NodeDto(id = "A", name = "Mac A", status = "idle")
        val b = NodeDto(id = "B", name = "Mac B", status = "idle")
        val nodes = listOf(a,b)
        assertTrue(project.needsAttention())
        assertEquals(listOf("A","B"), project.dispatchTargetIds(nodes))
        assertEquals("2 台电脑 · Mac A、Mac B", project.dispatchLabel(nodes))
        assertEquals("Mac B", project.dispatchLabel(listOf(a.copy(status = "offline"),b)))
        assertEquals("Mac A（离线）", project.dispatchLabel(nodes.map { it.copy(status = "offline") }))
    }
}
