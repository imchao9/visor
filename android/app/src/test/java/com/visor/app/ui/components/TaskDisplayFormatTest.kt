package com.visor.app.ui.components

import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class TaskDisplayFormatTest {

    @Test
    fun cleansLongPathAndTemplatePrefixFromLegacyLocalAgentTask() {
        val dto = LocalAgentTaskDto(
            id = "7dae0b89-3663-4479-9721-b29b8b13ffa3",
            title = "在项目 /Users/demo/projects/Visor 中完成一项功能扩展：为 App 增加「助理（Assistant）」和「导师（Mentor）」两个能力，并优先采用「新增选项卡（Tab）」的入口形态落地。",
            summary = "在项目 /Users/demo/projects/Visor 中完成一项功能扩展：为 App 增加「助理（Assistant）」和「导师（Mentor）」两个能力，并优先采用「新增选项卡（Tab）」的入口形态落地。",
            project = "Visor",
            projectPath = "/Users/demo/projects/Visor"
        )

        val info = TaskDisplayFormat.formatLocalAgentTask(dto)
        assertEquals("为 App 增加「助理」和「导师」两个能力", info.title)
        assertEquals("Visor", info.projectName)
        assertEquals("/Users/demo/projects/Visor", info.projectPath)
        assertFalse(info.title.contains("/Users/"))
        assertFalse(info.summary.contains("/Users/"))
    }

    @Test
    fun cleansTemplatePrefixOnlyPromptWithoutPath() {
        val dto = LocalAgentTaskDto(
            id = "b99c6dea",
            title = "请在当前 Visor 项目中处理用户刚刚提交的一条「问题上报」：",
            summary = "请在当前 Visor 项目中处理用户刚刚提交的一条「问题上报」：",
            project = "Visor"
        )

        val info = TaskDisplayFormat.formatLocalAgentTask(dto)
        assertEquals("处理用户刚刚提交的一条「问题上报」", info.title)
        assertEquals("", info.summary)
    }

    @Test
    fun handlesSuperLongSummaryAndPreservesBackendCleanTitle() {
        val longSummary = "在项目 /Users/demo/projects/Visor 中完成了全部改动：新增了统一标题清洗规则与数据库 clean_title 字段入库，并移除了列表标题里的 /Users/demo/projects/Visor 长路径前缀，同时对 Android 列表行、项目标签与 Mac 客户端做了同步适配和单测验证，还补充了历史脏数据的自动回填、弱网环境下的多行截断边界保护以及完整路径点击弹窗复制能力。"
        val task = TaskDto(
            id = "task_123",
            title = "在项目 /Users/demo/projects/Visor 中排查并修复一个 UI 交互 bug",
            cleanTitle = "修复：远控界面展示窗口按钮无响应",
            projectName = "Visor",
            projectPath = "/Users/demo/projects/Visor",
            subtasks = listOf(
                SubTaskDto(
                    id = "sub_1",
                    workingDir = "/Users/demo/projects/Visor",
                    summary = longSummary
                )
            )
        )

        val info = TaskDisplayFormat.formatTask(task)
        assertEquals("修复：远控界面展示窗口按钮无响应", info.title)
        assertEquals("Visor", info.projectName)
        assertFalse(info.summary.contains("/Users/"))
        assertTrue("Expected truncated summary ending with ellipsis, got: ${info.summary}", info.summary.endsWith("…"))
        assertTrue(info.summary.length <= 142)
    }

    @Test
    fun deduplicatesSummaryWhenMatchingTitleWithParenthetical() {
        val dto = LocalAgentTaskDto(
            id = "eb45c613",
            title = "在项目 /Users/demo/projects/Visor 中排查并修复一个交互 bug：在「任务界面」（任务详情 / 会话详情页）里，用户没有办法直接在该对话框里继续发送消息。",
            summary = "在项目 /Users/demo/projects/Visor 中排查并修复一个交互 bug：在「任务界面」（任务详情 / 会话详情页）里，用户没有办法直接在该对话框里继续发送消息。",
            project = "Visor",
            projectPath = "/Users/demo/projects/Visor"
        )
        val info = TaskDisplayFormat.formatLocalAgentTask(dto)
        assertEquals("修复：在「任务界面」里，用户没有办法直接在该对话框里继续发送消息", info.title)
        assertEquals("", info.summary)
    }

    @Test
    fun fallsBackCleanlyWhenOnlyRawPathIsPresent() {
        val info = TaskDisplayFormat.cleanTitle(
            rawTitle = "在项目 /Users/demo/projects/Visor 中",
            fallbackText = ""
        )
        assertEquals("Visor 任务", info.title)
        assertEquals("Visor", info.projectName)
        assertEquals("/Users/demo/projects/Visor", info.projectPath)
    }
}
