package com.visor.app.ui.components

import com.visor.app.data.ArtifactDto
import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.NodeDto
import com.visor.app.data.ScreenshotPolicyConfigDto
import com.visor.app.data.ScreenshotPolicyRuleDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskConversationResolutionDto
import com.visor.app.data.TaskDto
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min

enum class TaskConversationState {
    AVAILABLE_RUNNING,
    AVAILABLE_IDLE,
    PROBE_NEEDED,
    ENDED,
    NOT_FOUND,
    NODE_OFFLINE,
    NOT_STARTED,
    NOT_APPLICABLE
}

data class ResolvedTaskConversation(
    val available: Boolean,
    val needsProbe: Boolean = false,
    val state: TaskConversationState,
    val matchType: String = "none", // exact | fuzzy | none
    val nodeId: String = "",
    val conversation: LocalAgentTaskDto? = null,
    val reason: String = "",
    val fallbackHint: String = ""
)

object TaskConversationResolver {

    fun resolve(
        task: TaskDto,
        sub: SubTaskDto?,
        nodes: List<NodeDto>,
        probeCache: Map<String, TaskConversationResolutionDto> = emptyMap()
    ): ResolvedTaskConversation {
        if (task.kind == "manual" || sub == null) {
            return ResolvedTaskConversation(
                available = false,
                state = TaskConversationState.NOT_APPLICABLE,
                reason = "个人待办不关联 Antigravity 会话"
            )
        }

        val convId = sub.conversationId.trim().ifBlank { sub.externalConversationId.orEmpty().trim() }
        val projId = sub.projectId.trim()
        val tool = sub.agentTool.ifBlank { task.agentTool }.trim().lowercase()
        val execType = sub.executorType.ifBlank { task.executorType }.trim().lowercase()

        if (convId.isBlank()) {
            if (tool.isNotBlank() && tool != "antigravity" && tool != "auto") {
                return ResolvedTaskConversation(
                    available = false,
                    state = TaskConversationState.NOT_APPLICABLE,
                    reason = "该任务由其他工具执行，未关联 Antigravity 会话"
                )
            }
            if ((execType == "shell" || execType == "computer_use") && tool != "antigravity") {
                return ResolvedTaskConversation(
                    available = false,
                    state = TaskConversationState.NOT_APPLICABLE,
                    reason = "Shell / 视觉操控任务不关联 Antigravity 会话"
                )
            }
        }

        val node = nodes.firstOrNull { it.id == sub.nodeId }
        if (node == null || node.status == "offline") {
            return ResolvedTaskConversation(
                available = false,
                state = TaskConversationState.NODE_OFFLINE,
                reason = "目标电脑离线，无法定位 Antigravity 会话"
            )
        }

        // Priority 1: exact association via project_id + conversation_id
        if (convId.isNotBlank()) {
            var exact: LocalAgentTaskDto? = null
            for (ag in node.localAgents) {
                if (ag.id == convId) {
                    if (projId.isBlank() || ag.projectId == projId || exact == null) {
                        exact = ag
                    }
                }
            }
            if (exact != null) {
                if (exact.status == "ended" || exact.status == "killed") {
                    return ResolvedTaskConversation(
                        available = false,
                        state = TaskConversationState.ENDED,
                        matchType = "exact",
                        nodeId = node.id,
                        conversation = exact,
                        reason = "关联的 Antigravity 会话已结束"
                    )
                }
                return ResolvedTaskConversation(
                    available = true,
                    state = if (exact.status == "running") TaskConversationState.AVAILABLE_RUNNING else TaskConversationState.AVAILABLE_IDLE,
                    matchType = "exact",
                    nodeId = node.id,
                    conversation = exact
                )
            }

            val probed = probeCache[sub.id]
            if (probed != null) {
                return if (probed.available && probed.conversation != null) {
                    ResolvedTaskConversation(
                        available = true,
                        state = if (probed.state == "available_running") TaskConversationState.AVAILABLE_RUNNING else TaskConversationState.AVAILABLE_IDLE,
                        matchType = probed.matchType.ifBlank { "exact" },
                        nodeId = node.id,
                        conversation = probed.conversation,
                        fallbackHint = probed.fallbackHint
                    )
                } else {
                    ResolvedTaskConversation(
                        available = false,
                        state = if (probed.state == "ended") TaskConversationState.ENDED else TaskConversationState.NOT_FOUND,
                        matchType = "exact",
                        nodeId = node.id,
                        reason = probed.reason.ifBlank { "关联会话已结束或不存在" }
                    )
                }
            }

            // Explicit conversation_id on online node outside top-25 cache -> live-probe on tap
            return ResolvedTaskConversation(
                available = true,
                needsProbe = true,
                state = TaskConversationState.PROBE_NEEDED,
                matchType = "exact",
                nodeId = node.id,
                reason = "点击校验并跳转关联的 Antigravity 会话"
            )
        }

        // Priority 2: fuzzy match by project + title
        val taskWorkDir = sub.workingDir.ifBlank { task.projectPath }.trim().trimEnd('/')
        val taskProjName = task.projectName.ifBlank { taskWorkDir.substringAfterLast('/', "") }.trim()
        val hasTaskProj = (projId.isNotBlank() && !projId.startsWith("sandbox:")) || taskProjName.isNotBlank() || taskWorkDir.isNotBlank()
        val taskTitle = task.cleanTitle.ifBlank { task.title }.ifBlank { sub.title }

        var best: LocalAgentTaskDto? = null
        var bestScore = 0.0
        for (ag in node.localAgents) {
            if (!isAntigravityAgent(ag) || ag.status == "ended" || ag.status == "killed") continue
            val (projMatch, projConflict) = matchProject(projId, taskProjName, taskWorkDir, ag)
            if (hasTaskProj && projConflict) continue

            val agTitle = ag.cleanTitle.ifBlank { ag.title }.ifBlank { ag.rawTitle }
            val sim = titleSimilarity(taskTitle, agTitle)
            if (hasTaskProj) {
                if (!projMatch || sim < 0.35) continue
            } else if (sim < 0.60) {
                continue
            }

            var score = sim + (if (projMatch) 0.45 else 0.0) + (if (ag.status == "running") 0.05 else 0.0)
            if (task.updatedAt > 0L && ag.updatedAt > 0L) {
                val diffHrs = abs(ag.updatedAt - task.updatedAt) / 3600.0
                if (diffHrs < 24.0) {
                    score += 0.05 * (1.0 - diffHrs / 24.0)
                }
            }
            if (score > bestScore) {
                bestScore = score
                best = ag
            }
        }

        if (best != null) {
            return ResolvedTaskConversation(
                available = true,
                state = if (best.status == "running") TaskConversationState.AVAILABLE_RUNNING else TaskConversationState.AVAILABLE_IDLE,
                matchType = "fuzzy",
                nodeId = node.id,
                conversation = best,
                fallbackHint = "未记录精确会话 ID，已按项目与标题模糊匹配定位"
            )
        }

        if (sub.status in setOf("queued", "pending_confirm")) {
            return ResolvedTaskConversation(
                available = false,
                state = TaskConversationState.NOT_STARTED,
                reason = "任务尚未启动，暂未生成 Antigravity 会话"
            )
        }
        return ResolvedTaskConversation(
            available = false,
            state = TaskConversationState.NOT_FOUND,
            reason = "会话已结束或不存在（未在活跃 Antigravity 会话中匹配到）"
        )
    }

    private fun isAntigravityAgent(ag: LocalAgentTaskDto): Boolean {
        val a = ag.agent.trim().lowercase()
        val id = ag.id.trim().lowercase()
        if (a == "codex" || a == "claude" || a == "muse" || a == "omp" || id.startsWith("codex_") || id.startsWith("claude_") || id.startsWith("muse_") || id.startsWith("omp_") || id.startsWith("cli_")) {
            return false
        }
        return a.isBlank() || a == "antigravity"
    }

    private fun matchProject(
        taskProjId: String,
        taskProjName: String,
        taskWorkDir: String,
        ag: LocalAgentTaskDto
    ): Pair<Boolean, Boolean> {
        val agPid = ag.projectId.trim()
        val agPath = ag.projectPath.trim().trimEnd('/')
        val agName = ag.project.ifBlank { agPath.substringAfterLast('/', "") }.trim()
        val hasAgProj = (agPid.isNotBlank() && agPid != "default-cli-project") || agName.isNotBlank() || agPath.isNotBlank()
        if (!hasAgProj) return false to false

        if (taskProjId.isNotBlank() && !taskProjId.startsWith("sandbox:") && agPid.isNotBlank() && taskProjId.equals(agPid, ignoreCase = true)) {
            return true to false
        }
        if (taskWorkDir.isNotBlank() && agPath.isNotBlank()) {
            if (taskWorkDir == agPath || taskWorkDir.startsWith("$agPath/") || agPath.startsWith("$taskWorkDir/")) {
                return true to false
            }
        }
        if (taskProjName.isNotBlank() && agName.isNotBlank() && taskProjName.equals(agName, ignoreCase = true)) {
            return true to false
        }
        return false to true
    }

    internal fun normalizeText(raw: String): String = buildString {
        for (ch in raw.trim().lowercase()) {
            if (ch.isLetterOrDigit()) append(ch)
        }
    }

    internal fun titleSimilarity(a: String, b: String): Double {
        val na = normalizeText(a)
        val nb = normalizeText(b)
        if (na.isEmpty() || nb.isEmpty()) return 0.0
        if (na == nb) return 1.0
        val minLen = min(na.length, nb.length)
        val maxLen = max(na.length, nb.length)
        if (minLen >= 4 && (na.contains(nb) || nb.contains(na))) {
            return 0.65 + 0.35 * (minLen.toDouble() / maxLen.toDouble())
        }
        if (na.length < 2 || nb.length < 2) return 0.0
        val ba = HashMap<String, Int>(na.length)
        for (i in 0 until na.length - 1) {
            val g = na.substring(i, i + 2)
            ba[g] = (ba[g] ?: 0) + 1
        }
        var inter = 0
        for (i in 0 until nb.length - 1) {
            val g = nb.substring(i, i + 2)
            val cnt = ba[g] ?: 0
            if (cnt > 0) {
                inter++
                ba[g] = cnt - 1
            }
        }
        return (2.0 * inter) / ((na.length - 1) + (nb.length - 1)).toDouble()
    }
}

object ScreenshotPolicyUiHelper {
    fun defaultConfig(): ScreenshotPolicyConfigDto = ScreenshotPolicyConfigDto(
        version = 2,
        rules = mapOf(
            "desktop" to ScreenshotPolicyRuleDto(
                enabled = false, mode = "disabled", stepInterval = 0, minIntervalSec = 0,
                captureOnFinal = false, captureOnError = false, terminalTextSnapshot = false,
                quality = 70, maxWidth = 1280, maxCount = 1, retentionHours = 168
            ),
            "computer_use" to ScreenshotPolicyRuleDto(
                enabled = true, mode = "every_step", stepInterval = 1, minIntervalSec = 0,
                captureOnFinal = true, captureOnError = true, terminalTextSnapshot = false,
                quality = 78, maxWidth = 1440, maxCount = 24, retentionHours = 168
            ),
            "cli" to ScreenshotPolicyRuleDto(
                enabled = false, mode = "final_only", stepInterval = 0, minIntervalSec = 0,
                captureOnFinal = false, captureOnError = true, terminalTextSnapshot = true,
                quality = 60, maxWidth = 1280, maxCount = 1, retentionHours = 72
            ),
            "shell" to ScreenshotPolicyRuleDto(
                enabled = false, mode = "final_only", stepInterval = 0, minIntervalSec = 0,
                captureOnFinal = false, captureOnError = true, terminalTextSnapshot = true,
                quality = 60, maxWidth = 1280, maxCount = 1, retentionHours = 72
            )
        )
    )

    fun formatExecutorPolicyTag(executorType: String, rule: ScreenshotPolicyRuleDto?): String {
        val k = executorType.trim().lowercase().ifBlank { "cli" }
        val execLabel = when (k) {
            "desktop" -> "桌面 App"
            "computer_use" -> "视觉操控"
            "shell" -> "Shell"
            else -> "CLI"
        }
        if (rule == null) return execLabel
        if (!rule.enabled && (k == "cli" || k == "shell")) return "$execLabel · 静默模式"
        val modeLabel = when (rule.mode) {
            "key_steps" -> "关键步骤"
            "every_step" -> "每步回传"
            "final_only" -> "仅结束/异常"
            "disabled" -> "关闭截图"
            else -> rule.mode
        }
        return "$execLabel · $modeLabel"
    }

    fun stageLabel(art: ArtifactDto): String = when (art.stage) {
        "submitted" -> "提交态"
        "step" -> if (art.step > 0) "Step ${art.step}" else "过程"
        "progress" -> "进展"
        "approval" -> "审批"
        "error" -> "异常态"
        "final" -> "结束态"
        else -> art.name.ifBlank { "截图" }
    }

    fun describeNoScreenshotReason(
        executorType: String,
        rule: ScreenshotPolicyRuleDto?,
        runStatus: String,
        expiredCount: Int
    ): String {
        val k = executorType.trim().lowercase().ifBlank { "cli" }
        if (expiredCount > 0) {
            val hrs = rule?.retentionHours?.takeIf { it > 0 }?.let { "（${it} 小时）" }.orEmpty()
            return "该次执行的 $expiredCount 份截图已超过保留期${hrs}并自动清理"
        }
        val eff = rule ?: defaultConfig().rules[k] ?: defaultConfig().rules["cli"]!!
        if ((k == "cli" || k == "shell") && !eff.enabled) {
            return when {
                eff.captureOnError && eff.captureOnFinal -> "命令行静默模式：执行过程不采集截图，结束后按策略生成终端快照"
                eff.captureOnError -> "命令行静默模式：正常执行不采集截图，仅异常失败时采集一次终端快照以节省流量"
                else -> "命令行静默模式：策略已关闭截图回传，请直接查看执行日志与结果摘要"
            }
        }
        if (k == "desktop" && !eff.enabled && !eff.captureOnFinal && !eff.captureOnError) {
            return "桌面端默认关闭自动截图：已结构化回传执行结果与步骤，请查看摘要或跳转对应对话"
        }
        if (!eff.enabled && !eff.captureOnFinal && !eff.captureOnError) {
            return "当前 $k 执行器的截图回传策略已关闭"
        }
        if (runStatus in setOf("running", "queued", "dispatched")) {
            return if (eff.mode == "every_step") {
                "视觉操控每步截图已启用，等待首个操作步骤回传画面"
            } else {
                "已按分级策略启用截图，达到关键步骤或结束态后自动回传"
            }
        }
        return "本次执行未产生截图（可能是历史任务或未触发截图条件）"
    }
}
