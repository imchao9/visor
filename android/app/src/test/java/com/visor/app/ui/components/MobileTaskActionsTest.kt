package com.visor.app.ui.components

import com.visor.app.data.*
import org.junit.Assert.*
import org.junit.Test

class MobileTaskActionsTest {
    private val sub = SubTaskDto(id = "b", nodeId = "mac", latestRunId = "r", status = "running")
    private val task = TaskDto(id = "t", subtasks = listOf(sub.copy(id = "a"), sub))
    private val target = sub.threadTarget("t")

    @Test fun approvalCannotCrossSiblingsOrRuns() {
        val valid = ApprovalDto(id = "ok", taskId = "t", subTaskId = "b", nodeId = "mac", runId = "r")
        val wrong = listOf(valid.copy(id = "wrong", subTaskId = "a"), valid.copy(runId = "old"),
            valid.copy(taskId = "other"), valid.copy(nodeId = "pc"), valid.copy(subTaskId = ""))
        assertNull(wrong.forSubtask(task, sub))
        assertEquals(valid, (wrong + valid).forSubtask(task, sub))
        assertEquals(wrong.last(), listOf(wrong.last()).forSubtask(task.copy(subtasks = listOf(sub)), sub))
    }

    @Test fun onlySuccessfulSameRunMayContinue() {
        fun action(fresh: SubTaskDto) = followUpAction(target, "r", task.copy(subtasks = listOf(fresh)))
        listOf("running", "queued", "dispatched", "waiting_approval").forEach {
            assertEquals(FollowUpAction.WAIT, action(sub.copy(status = it)))
        }
        listOf("failed", "cancelled", "pending_review", "blocked").forEach {
            assertEquals(FollowUpAction.REVIEW, action(sub.copy(status = it)))
        }
        val done = sub.copy(status = "done")
        assertEquals(FollowUpAction.SEND, action(done))
        assertEquals(FollowUpAction.REVIEW, action(done.copy(latestRunId = "other")))
        assertEquals(FollowUpAction.REVIEW, action(done.copy(nodeId = "other")))
        assertEquals(FollowUpAction.REVIEW, action(done.copy(id = "a")))
    }

    @Test fun threadFilesMergeMultipleAttachmentsAndExcludeExpiredArtifacts() {
        val a = AttachmentDto(id = "1", name = "a.md")
        val b = AttachmentDto(id = "2", name = "b.txt")
        val run = RunDto(subTaskId = "b", artifacts = listOf(ArtifactDto(attachmentId = "3", name = "c.png"),
            ArtifactDto(attachmentId = "4", expired = true)))
        val files = threadFiles(target, sub.copy(attachments = listOf(a)),
            listOf(ThreadMessageDto(attachments = listOf(a, b))), listOf(run))
        assertEquals(listOf("1", "2", "3"), files.map { it.attachmentId })
        assertTrue(files.all { it.subTaskId == "b" && it.nodeId == "mac" })
    }
}
