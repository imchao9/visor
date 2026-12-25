package com.visor.app

import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.NodeDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskConversationResolutionDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.components.ScreenshotPolicyUiHelper
import com.visor.app.ui.components.TaskConversationResolver
import com.visor.app.ui.components.TaskConversationState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TaskConversationResolverTest {

    private val onlineNode = NodeDto(
        id = "n1",
        name = "主力Mac",
        status = "idle",
        localAgents = listOf(
            LocalAgentTaskDto(
                id = "conv-exact-1",
                agent = "antigravity",
                title = "实现截图分级策略",
                cleanTitle = "实现截图分级策略",
                project = "Visor",
                projectId = "proj-visor",
                projectPath = "/Users/demo/Projects/Visor",
                status = "running",
                updatedAt = 1700000100L
            ),
            LocalAgentTaskDto(
                id = "conv-fuzzy-2",
                agent = "antigravity",
                title = "修复远程桌面推流延迟与卡顿",
                cleanTitle = "修复远程桌面推流延迟与卡顿",
                project = "Visor",
                projectId = "proj-visor",
                projectPath = "/Users/demo/Projects/Visor",
                status = "idle",
                updatedAt = 1700000200L
            ),
            LocalAgentTaskDto(
                id = "conv-other-proj",
                agent = "antigravity",
                title = "修复远程桌面推流延迟与卡顿",
                cleanTitle = "修复远程桌面推流延迟与卡顿",
                project = "OtherRepo",
                projectId = "proj-other",
                projectPath = "/Users/demo/Projects/OtherRepo",
                status = "running",
                updatedAt = 1700000300L
            )
        )
    )

    @Test
    fun exactProjectAndConversationIdTakesPriority() {
        val task = TaskDto(id = "t1", kind = "single_agent", title = "任意标题", projectName = "Visor")
        val sub = SubTaskDto(id = "s1", nodeId = "n1", projectId = "proj-visor", conversationId = "conv-exact-1", executorType = "desktop")
        val res = TaskConversationResolver.resolve(task, sub, listOf(onlineNode))
        assertTrue(res.available)
        assertEquals("exact", res.matchType)
        assertEquals(TaskConversationState.AVAILABLE_RUNNING, res.state)
        assertEquals("conv-exact-1", res.conversation?.id)
    }

    @Test
    fun fuzzyMatchByProjectAndTitleRejectsOtherProjectAndProvidesFallbackHint() {
        val task = TaskDto(
            id = "t2",
            kind = "single_agent",
            cleanTitle = "排查远程桌面推流延迟与卡顿问题",
            projectName = "Visor",
            projectPath = "/Users/demo/Projects/Visor"
        )
        val sub = SubTaskDto(id = "s2", nodeId = "n1", projectId = "proj-visor", executorType = "cli", agentTool = "antigravity", status = "done")
        val res = TaskConversationResolver.resolve(task, sub, listOf(onlineNode))
        assertTrue(res.available)
        assertEquals("fuzzy", res.matchType)
        assertEquals("conv-fuzzy-2", res.conversation?.id)
        assertTrue(res.fallbackHint.contains("模糊匹配"))
    }

    @Test
    fun offlineEndedAndShellStatesDisableJumpWithReason() {
        val task = TaskDto(id = "t3", kind = "single_agent", title = "测试任务", projectName = "Visor")
        val subExact = SubTaskDto(id = "s3", nodeId = "n1", conversationId = "conv-killed", executorType = "desktop")

        // Cached ended probe -> disabled
        val endedProbe = mapOf(
            "s3" to TaskConversationResolutionDto(
                taskId = "t3", subTaskId = "s3", available = false, state = "ended", reason = "关联的 Antigravity 会话已结束"
            )
        )
        val resEnded = TaskConversationResolver.resolve(task, subExact, listOf(onlineNode), endedProbe)
        assertFalse(resEnded.available)
        assertEquals(TaskConversationState.ENDED, resEnded.state)

        // Offline node -> disabled
        val resOffline = TaskConversationResolver.resolve(task, subExact, listOf(onlineNode.copy(status = "offline")))
        assertFalse(resOffline.available)
        assertEquals(TaskConversationState.NODE_OFFLINE, resOffline.state)

        // Shell task without conversationId -> disabled
        val subShell = SubTaskDto(id = "s4", nodeId = "n1", executorType = "shell", agentTool = "shell")
        val resShell = TaskConversationResolver.resolve(task, subShell, listOf(onlineNode))
        assertFalse(resShell.available)
        assertEquals(TaskConversationState.NOT_APPLICABLE, resShell.state)
    }

    @Test
    fun noScreenshotReasonAdaptsToTierAndExpiry() {
        val cliRule = ScreenshotPolicyUiHelper.defaultConfig().rules["cli"]
        val silentReason = ScreenshotPolicyUiHelper.describeNoScreenshotReason("cli", cliRule, "done", 0)
        assertTrue(silentReason.contains("命令行静默模式"))

        val expiredReason = ScreenshotPolicyUiHelper.describeNoScreenshotReason("desktop", null, "done", 3)
        assertTrue(expiredReason.contains("保留期"))
    }
}
