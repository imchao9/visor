package com.visor.app.ui.components

import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.screens.ProjectConvEntry
import com.visor.app.ui.screens.ProjectFilter
import com.visor.app.data.ControllerCommandResponse
import com.visor.app.data.NodeDto
import com.visor.app.ui.HomeReceipt
import com.visor.app.ui.homeReceipt
import com.visor.app.ui.record
import com.visor.app.ui.screens.receiptLabel
import com.visor.app.ui.withCreatedTask
import org.junit.Assert.*
import org.junit.Test

class DispatchReceiptTest {
    private val sent = SubTaskDto(id = "sent", nodeId = "a", nodeName = "A", status = "dispatched")
    private val queued = SubTaskDto(id = "wait", nodeId = "b", nodeName = "B", status = "queued")
    private val task = TaskDto(id = "pay", kind = "multi_fanout", status = "running", title = "支付回调", subtasks = listOf(sent, queued))
    private fun catalog(t: TaskDto) = UnifiedTaskCatalog.buildUnifiedItems(emptyList(), listOf(t)).single()

    @Test fun dispatchedWithoutRunStartIsNotRunningEvenWhenParentSaysRunning() {
        val item = catalog(task)
        assertEquals("dispatched", item.statusDetail)
        assertEquals("等待启动", item.statusLabel)
        assertEquals("等待启动", UnifiedTaskCatalog.focusGroups(listOf(item), emptyList()).single().title)
        assertTrue(UnifiedTaskCatalog.matchesTab(item, UnifiedPrimaryTab.ACTIVE))
    }

    @Test fun runningComputerWinsOverEarlierDispatchedComputer() {
        val mixed = task.copy(subtasks = listOf(sent, queued.copy(status = "running")))
        assertEquals("wait", catalog(mixed).primarySub?.id)
        assertEquals("等待启动 1 · 执行中 1", mixed.progressCounts())
    }

    @Test fun everyComputerCanBeFoundByNameOrTool() {
        val mixed = task.copy(subtasks = listOf(sent, queued.copy(nodeName = "Studio Max", agentTool = "claude")))
        assertTrue(catalog(mixed).searchBlob.contains("studio max", true))
        assertTrue(catalog(mixed).searchBlob.contains("claude", true))
    }

    @Test fun projectAndTaskDoNotCountDispatchedAsRunning() {
        assertEquals(ProjectFilter.QUEUED, ProjectConvEntry.TaskEntry(task, sent).filter)
        assertEquals("等待启动 1 · 排队中 1", task.progressCounts())
    }

    @Test fun onlyActualNewTasksProduceReceipts() {
        val response = ControllerCommandResponse(action = "dispatch_task", task = task,
            dispatchErrors = mapOf("wait" to "unavailable", "other" to "unrelated"))
        assertEquals(HomeReceipt(task.id, setOf("wait")), response.homeReceipt(false))
        assertNull(response.copy(task = null).homeReceipt(true))
        assertNull(response.copy(task = task.copy(kind = "manual")).homeReceipt(true))
        assertNull(response.copy(action = "confirm_task").homeReceipt(false))
    }

    @Test fun historyIsBoundedAndDoesNotDuplicateTaskIds() {
        val recent = listOf("1", "2", "3", "4", "2").fold(emptyList<HomeReceipt>()) { acc, id -> acc.record(HomeReceipt(id)) }
        assertEquals(listOf("2","4","3"), recent.map { it.taskId })
    }

    @Test fun offlineQueueAndDispatchFailuresClearWhenComputerStarts() {
        assertEquals("离线排队", queued.receiptLabel(NodeDto(status = "offline"), true))
        assertEquals("派发异常", queued.receiptLabel(null, true))
        assertEquals("执行中", queued.copy(status = "running").receiptLabel(null, true))
        assertEquals("待验收", queued.copy(status = "pending_review").receiptLabel(null, true))
    }

    @Test fun socketProgressSurvivesLateResponseForSameTask() {
        val live = task.copy(subtasks = listOf(sent.copy(status = "running"), queued))
        assertEquals(listOf(live), listOf(live).withCreatedTask(task))
        assertEquals(listOf(live), listOf(task).withCreatedTask(live))
    }
}
