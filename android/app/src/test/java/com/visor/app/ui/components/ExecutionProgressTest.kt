package com.visor.app.ui.components

import org.junit.Assert.*
import org.junit.Test
import com.visor.app.data.RunDto
import com.visor.app.data.SubTaskDto

class ExecutionProgressTest {
    @Test fun numericLimitsAreNotACompletionPercentage() {
        val parsed = parseLiveExecutionStream("Step 2 · 查找订单\nStep 4/16: 检查 — 正在核对页面")
        assertEquals(listOf("第 2 步", "第 4 步 · 检查"), parsed.steps.map { it.badge })
        assertEquals("正在核对页面", parsed.steps.last().text)
    }

    @Test fun backgroundMetadataCannotReplaceAnAction() {
        val input = "Step 9: 检查项目目录\n[StoryJSON] {}\nprovider: test\ntokens used\n2356"
        val parsed = parseLiveExecutionStream(input)
        assertEquals("检查项目目录", parsed.steps.last().text)
        assertEquals(5, parsed.rawLineCount)
    }

    @Test fun explicitFailureSurvivesParsingAndCannotBecomeSuccess() {
        val steps = parseLiveExecutionStream("Step 1: 检查登录\n↳ Command exited with code 1\n已完成页面检查").steps
        assertEquals(listOf(LiveStepKind.ACTION, LiveStepKind.ERROR, LiveStepKind.DONE), steps.map { it.kind })
    }

    @Test fun repeatedFramesAndHyphensDoNotInventActions() {
        val line = "Step 5: 执行命令 check-app --local"
        val steps = parseLiveExecutionStream("$line\n$line").steps
        assertEquals("执行命令 check-app --local", steps.single().text)
    }

    @Test fun resultIsLimitedToTheActiveAttemptAndTerminalStates() {
        val sub = SubTaskDto(status = "pending_review", latestRunId = "new")
        val runs = listOf(RunDto(id = "old", summary = "旧结果"), RunDto(id = "new", resultText = "本次结果"))
        assertEquals("本次结果", sub.executionResult(sub.currentRun(runs)))
        assertEquals("", sub.executionResult(sub.currentRun(runs.take(1))))
        assertEquals("", sub.copy(status = "running").executionResult(runs.last()))
        assertEquals("摘要", sub.copy(summary = "摘要").executionResult(runs.last()))
    }

    @Test fun blockedHintsRequireExplicitStatusAndReason() {
        val sub = SubTaskDto(status = "blocked", waitingOn = "heartbeat_timeout")
        assertTrue(sub.interventionHint().contains("电脑"))
        assertFalse(sub.copy(waitingOn = "").interventionHint().contains("电脑"))
        assertEquals("", sub.copy(status = "done").interventionHint())
        assertEquals("原因", sub.failureReason(RunDto(errorMessage = "原因")))
    }

    @Test fun fallbackActivityRemainsVisibleWithoutSocketOrNumber() {
        val sub = SubTaskDto(liveActivity = "检查目录")
        assertEquals("检查目录", parseLiveExecutionStream(sub.progressText("", null)).steps.single().text)
        assertEquals("第 3 步", parseLiveExecutionStream(sub.copy(liveStepCount = 3).progressText("", null)).steps.single().badge)
    }

    @Test fun heartbeatTimeoutKeepsRunningStatusAndClearsOnRecovery() {
        val sub = SubTaskDto(status = "running", waitingOn = "heartbeat_timeout", blocked = true)
        assertTrue(sub.progressWarning().contains("超时"))
        assertEquals("", sub.copy(blocked = false).progressWarning())
        assertEquals("", sub.copy(status = "done").progressWarning())
        assertEquals("", sub.copy(status = "waiting_approval").progressWarning())
    }

    @Test fun emergencyStopRemainsVisibleAfterStructuredSteps() {
        val steps = parseLiveExecutionStream("第 1 步：打开页面\n第 2 步前检测到鼠标移动，已自动急停").steps
        assertEquals("第 1 步", steps.first().badge)
        assertEquals(LiveStepKind.ERROR, steps.last().kind)
    }
}
