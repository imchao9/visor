package com.visor.app.ui

import com.visor.app.data.LocalProjectDto
import com.visor.app.data.RunDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.components.currentRun
import com.visor.app.ui.components.progressCounts
import com.visor.app.ui.components.progressText
import com.visor.app.ui.components.registeredProject
import com.visor.app.ui.components.threadTarget
import org.junit.Assert.*
import org.junit.Test

class TaskDetailTest {
    private val a = SubTaskDto(id = "a", taskId = "t", nodeId = "A", status = "running", latestRunId = "new")
    private val b = a.copy(id = "b", nodeId = "B", status = "pending_review")
    private val task = TaskDto(id = "t", projectId = "p", subtasks = listOf(a, b))
    private val project = LocalProjectDto(id = "p", nodeId = "B", name = "App", path = "/B/App")
    private val run = RunDto(id = "new", subTaskId = "a", nodeId = "A", logText = "raw")

    @Test fun projectRequiresUniqueComputerAndDirectory() {
        val projects = listOf(project, project.copy(nodeId = "A", path = "/A/App"))
        assertEquals(project, b.registeredProject(task, projects))
        assertNull(b.registeredProject(task, projects.drop(1)))
        assertNull(b.copy(workingDir = "/A/App").registeredProject(task, projects))
        val ambiguous = projects + project.copy(path = "/other/App")
        assertNull(b.registeredProject(task, ambiguous))
        assertEquals(project, b.copy(projectPath = "/B/App/").registeredProject(task, ambiguous))
        assertNull(b.copy(projectName = "App").registeredProject(task.copy(projectId = ""), projects))
    }

    @Test fun progressAndDraftKeysFollowTheSelectedSubtask() {
        assertEquals("执行中 1 · 待验收 1", task.progressCounts())
        assertNotEquals(a.threadTarget("t").scopeKey, b.threadTarget("t").scopeKey)
        assertEquals("B", b.threadTarget("t").nodeId)
    }

    @Test fun oldOrForeignRunNeverSuppliesTheCurrentReport() {
        val stale = listOf(run.copy(id = "old"), run.copy(nodeId = "B"), run.copy(subTaskId = "b"))
        assertNull(a.currentRun(stale))
        assertEquals(run, a.currentRun(stale + run))
        assertEquals("live", a.progressText("live", run))
        assertEquals("step", a.progressText("", run.copy(stepLogs = listOf("step"))))
        assertEquals("raw", a.progressText("", run))
    }

    @Test fun retryResetsOnlyItsOwnOutputAndKeepsDrafts() {
        val before = VisorUiState(
            tasks = listOf(task.copy(subtasks = listOf(a.copy(latestRunId = "old"), b))),
            liveSubTaskLogs = mapOf("a" to "old", "b" to "kept"),
            activeThread = a.threadTarget("t"), liveLogBuffer = "old", activeSubTaskRuns = listOf(run),
            runsBySubTask = mapOf("a" to listOf(run)), threadDrafts = mapOf("sub:a" to "draft")
        )
        val after = before.withTaskUpdates(listOf(task))
        assertEquals(mapOf("b" to "kept"), after.liveSubTaskLogs)
        assertEquals(before.threadDrafts, after.threadDrafts)
        assertTrue(after.runsBySubTask.isEmpty() && after.liveLogBuffer.isEmpty() && after.activeSubTaskRuns.isEmpty())
        assertEquals(before, before.withTaskUpdates(before.tasks))
    }
}
