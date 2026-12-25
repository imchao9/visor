package com.visor.app.ui

import com.visor.app.data.HttpStatusException
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import org.junit.Assert.*
import org.junit.Test

class TaskFeedbackTest {
    private val sub = SubTaskDto(id = "s", nodeId = "b", taskId = "t", latestRunId = "r", status = "failed")
    private val task = TaskDto(id = "t", title = "check", subtasks = listOf(sub))
    private val notices = TaskNotices()

    @Test fun duplicatedEventsDoNotRepeatButNewRunsDo() {
        assertEquals("执行失败", notices.changed(task, sub)?.title)
        assertNull(notices.changed(task, sub.copy(summary = "more details")))
        assertNotNull(notices.changed(task, sub.copy(latestRunId = "2")))
        assertNotNull(notices.changed(task, sub.copy(id = "other", nodeId = "A")))
    }

    @Test fun warningResetsOnRecovery() {
        val timeout = sub.copy(status = "running", blocked = true, waitingOn = "heartbeat_timeout")
        assertEquals("进度超时", notices.changed(task, timeout)?.title)
        assertNull(notices.changed(task, timeout))
        assertNull(notices.changed(task, timeout.copy(blocked = false)))
        assertNotNull(notices.changed(task, timeout))
    }

    @Test fun noticeCannotJumpToDifferentComputerOrRun() {
        val notice = sub.notice(task)!!
        assertEquals(sub.id, notice.resolve(listOf(task))?.subTaskId)
        assertNull(notice.copy(nodeId = "a").resolve(listOf(task)))
        assertNull(notice.copy(runId = "old").resolve(listOf(task)))
        assertNull(notice.copy(taskId = "other").resolve(listOf(task)))
        assertNull(notice.resolve(listOf(task.copy(subtasks = listOf(sub, sub)))))
    }

    @Test fun manualStopAndAcceptanceAreSeparated() {
        val pending = sub.copy(status = "pending_review")
        assertEquals("待验收", pending.notice(task)?.title)
        assertEquals("已急停，请检查", pending.copy(summary = "已交还控制权").notice(task)?.title)
        assertEquals("继续对话", sub.copy(status = "done").notice(task, accepted = true)?.action)
    }

    @Test fun staleRetryMustStop() {
        assertTrue(sub.canRetryFrom(sub))
        assertFalse(sub.copy(status = "running").canRetryFrom(sub))
        assertFalse(sub.copy(nodeId = "a").canRetryFrom(sub))
        assertFalse(sub.copy(latestRunId = "next").canRetryFrom(sub))
        assertFalse(sub.copy(status = "done").canRetryFrom(sub))
    }

    @Test fun retryNeedsTwoMatchingReceipts() {
        val child = mapOf("id" to "s", "node_id" to "b", "latest_run_id" to "new")
        val run = mapOf("id" to "new", "subtask_id" to "s", "node_id" to "b")
        val receipt = mapOf("run" to run, "subtask" to child)
        assertEquals("new", sub.confirmedRetry(receipt))
        assertNull(sub.confirmedRetry(receipt - "subtask"))
        assertNull(sub.confirmedRetry(receipt + ("run" to (run + ("node_id" to "a")))))
        assertNull(sub.copy(latestRunId = "new").confirmedRetry(receipt))
    }

    @Test fun approvalRequiresSameRunAndDone() {
        val child = mapOf("id" to "s", "node_id" to "b", "latest_run_id" to "r", "status" to "done")
        assertTrue(sub.confirmedReview(mapOf("subtask" to child)))
        assertFalse(sub.copy(latestRunId = "new").confirmedReview(mapOf("subtask" to child)))
        assertFalse(sub.confirmedReview(mapOf("subtask" to child - "status")))
    }

    @Test fun retryErrorsDoNotExposeServiceDetails() {
        assertTrue(retryFailure(HttpStatusException(409, "private")).contains("检查连接"))
        assertTrue(retryFailure(HttpStatusException(403, "private")).contains("权限"))
        assertTrue(retryFailure(Exception("private")).contains("避免重复执行"))
        assertFalse(retryFailure(Exception("private")).contains("private"))
    }
}
