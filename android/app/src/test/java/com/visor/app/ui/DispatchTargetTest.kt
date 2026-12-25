package com.visor.app.ui

import com.visor.app.data.HttpStatusException
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.NodeDto
import org.junit.Assert.*
import org.junit.Test
import java.net.SocketTimeoutException
import java.net.ConnectException

class DispatchTargetTest {
    private val a = NodeDto(id = "a", name = "Mac A", status = "idle")
    private val b = NodeDto(id = "b", name = "Mac B", status = "offline")
    private val project = LocalProjectDto(id = "demo", name = "DemoApp", path = "/b/demo", nodeId = "b")
    private val state = VisorUiState(nodes = listOf(a, b), selectedProject = project, selectedNodeIds = setOf("b"))
    private val draft = ComposerDraft().apply { text = "检查登录" }

    @Test fun sameNamedProjectStaysOnItsOwner() {
        val req = state.homeCommand(draft)
        assertEquals(listOf("b"), req.targetNodeIds)
        assertEquals("/b/demo", req.workingDir)
        assertTrue(req.computerTarget(state.nodes).unavailable)
        assertEquals("Mac B", req.computerTarget(state.nodes).label)
        assertFalse(req.computerTarget(listOf(a, b.copy(status = "idle"))).unavailable)
        assertTrue(req.computerTarget(listOf(a)).unavailable)
    }

    @Test fun changingComputersResetsIncompatibleProjectOnly() {
        assertEquals(project, state.selectComputers(setOf("b")).selectedProject)
        val next = state.selectComputers(setOf("a"))
        assertNull(next.selectedProject)
        assertEquals(listOf("a"), next.homeCommand(draft).targetNodeIds)
        val multi = state.selectComputers(setOf("a", "b")).homeCommand(draft)
        assertEquals(listOf("a", "b"), multi.targetNodeIds)
        assertTrue(multi.computerTarget(state.nodes).notice.contains("排队"))
        assertFalse(multi.computerTarget(state.nodes).unavailable)
        assertTrue(state.selectComputers(emptySet()).homeCommand(draft).targetNodeIds.isEmpty())
    }

    @Test fun toolOverrideAndConfirmFollowThePreview() {
        draft.text = "/omp 检查登录"
        draft.confirm = true
        val req = state.copy(forceNewSession = true, selectedOmpModel = "local/model").homeCommand(draft)
        assertEquals("检查登录", req.command)
        assertEquals("omp", req.preferredTool)
        assertEquals("cli", req.preferredExecutor)
        assertEquals("local/model", req.model)
        assertTrue(req.requiresConfirm && req.forceNewSession)
        draft.original = "原文"
        assertEquals("auto", state.homeCommand(draft).preferredTool)
    }

    @Test fun automaticActionsKeepExistingControllerRouting() {
        draft.text = "查看电脑"
        assertFalse(VisorUiState().homeCommand(draft).directDispatch)
        assertTrue(state.homeCommand(draft).directDispatch)
    }

    @Test fun timeoutAndRejectionHaveDifferentRecoveryActions() {
        assertFalse(dispatchIssue(SocketTimeoutException()).canRetry)
        assertFalse(dispatchIssue(HttpStatusException(502, "gateway")).canRetry)
        assertFalse(dispatchIssue(HttpStatusException(403, "private")).canRetry)
        assertTrue(dispatchIssue(HttpStatusException(409, "conflict")).canRetry)
        assertTrue(dispatchIssue(ConnectException()).canRetry)
    }

    @Test fun clearingAnUnacknowledgedDraftRequiresTheSameRequest() {
        val request = state.homeCommand(draft)
        draft.failedDispatch = request to DispatchIssue.UNKNOWN
        assertFalse(draft.acknowledgeDispatch(request.copy(targetNodeIds = listOf("a"))))
        assertEquals("检查登录", draft.text)
        assertTrue(draft.acknowledgeDispatch(request))
        assertTrue(draft.text.isBlank())
        assertNull(draft.failedDispatch)
    }

    @Test fun editingTheDraftInvalidatesTheRetry() {
        val request = state.homeCommand(draft)
        draft.failedDispatch = request to DispatchIssue.REJECTED
        assertNotEquals(request, state.selectComputers(setOf("a")).homeCommand(draft))
        draft.text = "检查退出"
        assertNull(draft.failedDispatch)
    }
}
