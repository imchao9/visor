package com.visor.app.ui.components

import com.visor.app.data.ApprovalDto
import com.visor.app.data.BlockerItemDto
import com.visor.app.data.ThreadMessageDto
import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.NodeDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import java.time.Instant
import java.time.ZoneId

enum class UnifiedItemSource { TASK, LOCAL_AGENT, TODO }

enum class UnifiedPrimaryTab(val key: String, val label: String) {
    ALL("all", "全部"),
    ATTENTION("attention", "需处理"),
    ACTIVE("active", "执行与排队"),
    TODO("todo", "待办"),
    DONE("done", "已完成")
}

enum class UnifiedGroupBy(val key: String, val label: String) {
    STATUS("status", "按状态"),
    PROJECT("project", "按项目"),
    AGENT("agent", "按工具"),
    TIME("time", "按时间")
}

enum class UnifiedSortBy(val key: String, val label: String) {
    DEFAULT("default", "智能优先"),
    UPDATED_DESC("updated_desc", "最近更新"),
    CREATED_DESC("created_desc", "最新创建")
}

enum class UnifiedStatusFilter(val key: String, val label: String) {
    ALL("all", "全部"),
    ATTENTION("attention", "需处理"),
    RUNNING("running", "执行中"),
    QUEUED("queued", "等待中"),
    IDLE("idle", "空闲"),
    DONE("done", "已完成"),
    FAILED("failed", "失败")
}

data class UnifiedFilterState(
    val groupBy: UnifiedGroupBy = UnifiedGroupBy.STATUS,
    val sortBy: UnifiedSortBy = UnifiedSortBy.DEFAULT,
    val statusFilter: UnifiedStatusFilter = UnifiedStatusFilter.ALL,
    val agentFilter: String = "all",
    val projectFilter: String = "all",
    val searchQuery: String = ""
) {
    fun hasActiveFilters(): Boolean =
        statusFilter != UnifiedStatusFilter.ALL || agentFilter != "all" ||
            projectFilter != "all" || searchQuery.isNotBlank()
}

data class UnifiedTaskItem(
    val uid: String,
    val source: UnifiedItemSource,
    val title: String,
    val rawTitle: String,
    val projectName: String,
    val projectPath: String,
    val agentKey: String,
    val agentLabel: String,
    val statusBucket: String,
    val statusDetail: String,
    val isAttention: Boolean,
    val statusOrder: Double,
    val statusLabel: String,
    val timestamp: Long,
    val createdAt: Long,
    val timeBucket: String,
    val summaryText: String,
    val machineName: String,
    val stepCount: Int,
    val liveActivity: String,
    val errorText: String,
    val nodeId: String,
    val nodeName: String,
    val localAgent: LocalAgentTaskDto? = null,
    val task: TaskDto? = null,
    val primarySub: SubTaskDto? = null,
    val parentId: String = "",
    val parentAgent: String = "",
    val parentTitle: String = "",
    val relationKind: String = "",
    val delegationTag: String = "",
    val children: List<UnifiedTaskItem> = emptyList(),
    val ownSearchBlob: String = "",
    val searchBlob: String
)

data class ChildRelationBadge(
    val text: String,
    val tone: String // "running" | "blocked" | "idle"
)

data class UnifiedAgentMeta(val key: String, val label: String)

data class UnifiedToolFacet(val key: String, val label: String, val count: Int)

data class UnifiedProjectFacet(
    val name: String,
    val count: Int,
    val runningCount: Int = 0,
    val latestTimestamp: Long = 0
)

data class UnifiedTaskGroup(
    val key: String,
    val title: String,
    val items: List<UnifiedTaskItem>,
    val defaultCollapsed: Boolean = false,
    val noCap: Boolean = false,
    val hideStatusTag: Boolean = false,
    val hideAgentTag: Boolean = false,
    val hideProjectTag: Boolean = false,
    val projectName: String = ""
) {
    fun visibleItems(hasSearch: Boolean, showAll: Boolean): List<UnifiedTaskItem> =
        if (noCap || hasSearch || showAll) items else items.take(UnifiedTaskCatalog.DEFAULT_GROUP_CAP)
}

object UnifiedTaskCatalog {
    const val DEFAULT_GROUP_CAP = 8

    private val whitespace = Regex("[\\s\\p{Z}]+")
    private val dedupSeparators = Regex("[\\s\\p{Z}\\-_.,，。：:()（）]+")
    private val signatureStages = setOf("running", "dispatched", "waiting_approval")
    private val failedStatuses = setOf("failed", "blocked")
    private val pendingReviewStatuses = setOf("pending_review", "pending_confirm")
    private val toolLabels = linkedMapOf(
        "gemini_codex" to "Gemini → Codex",
        "antigravity" to "Antigravity",
        "codex" to "Codex",
        "claude" to "Claude",
        "omp" to "OMP",
        "muse" to "Muse",
        "shell" to "Shell",
        "other" to "主控",
        "todo" to "备忘"
    )
    private val toolGroupLabels = toolLabels + mapOf(
        "claude" to "Claude Code",
        "muse" to "Muse Code",
        "shell" to "Shell / 命令行",
        "other" to "主控 / 其他",
        "todo" to "个人待办"
    )
    private val timeLabels = linkedMapOf(
        "today" to "今天", "yesterday" to "昨天", "week" to "近 7 天", "older" to "更早"
    )

    private data class Status(val bucket: String, val order: Double, val label: String)

    private val taskStatuses = mapOf(
        "waiting_approval" to Status("attention", 0.0, "待你审批"),
        "failed" to Status("attention", 1.0, "执行失败"),
        "pending_review" to Status("attention", 2.0, "待验收"),
        "pending_confirm" to Status("attention", 3.0, "待确认派发"),
        "running" to Status("running", 4.0, "执行中"),
        "dispatched" to Status("queued", 4.5, "等待启动"),
        "queued" to Status("queued", 5.0, "排队等待"),
        "todo" to Status("idle", 6.0, "待办"),
        "idle" to Status("idle", 6.5, "可继续"),
        "done" to Status("done", 7.0, "已完成"),
        "cancelled" to Status("done", 8.0, "已取消")
    )

    fun toolLabel(key: String): String = toolLabels[key] ?: key

    fun detectAgentMeta(
        agent: String = "",
        id: String = "",
        executorType: String = "",
        kind: String = ""
    ): UnifiedAgentMeta {
        val tool = agent.trim().lowercase()
        val conversation = id.lowercase()
        val executor = executorType.trim().lowercase()
        val key = when {
            kind == "manual" -> "todo"
            tool == "gemini_codex" || "gemini_codex" in tool -> "gemini_codex"
            "codex" in tool || conversation.startsWith("codex_") || conversation.startsWith("cli_codex_") -> "codex"
            "claude" in tool || conversation.startsWith("claude_") || conversation.startsWith("cli_claude_") -> "claude"
            "muse" in tool || conversation.startsWith("muse_") || conversation.startsWith("cli_muse_") -> "muse"
            tool == "omp" || "omp" in tool || conversation.startsWith("omp_") || conversation.startsWith("cli_omp_") -> "omp"
            "antigravity" in tool || tool == "agy" -> "antigravity"
            tool == "shell" || executor == "shell" -> "shell"
            tool.isEmpty() && conversation.isEmpty() && executor == "cli" -> "antigravity"
            else -> "other"
        }
        val label = if (key == "other" && executor == "computer_use") "视觉" else toolLabel(key)
        return UnifiedAgentMeta(key, label)
    }

    fun parseSearchTokens(query: String): List<String> =
        query.lowercase().split(whitespace).filter { it.isNotEmpty() }

    fun matchesSearch(item: UnifiedTaskItem, tokens: List<String>): Boolean =
        tokens.all { it in item.searchBlob }

    private fun normDedupKey(title: String): String =
        title.lowercase().replace(dedupSeparators, "").take(20)

    private data class RunningSignature(val nodeId: String, val agentKey: String, val title: String)

    fun buildUnifiedItems(
        nodes: List<NodeDto>,
        tasks: List<TaskDto>,
        nowSec: Long = System.currentTimeMillis() / 1000L,
        zoneId: ZoneId = ZoneId.systemDefault(),
        pendingApprovals: List<ApprovalDto> = emptyList()
    ): List<UnifiedTaskItem> {
        val date = Instant.ofEpochSecond(nowSec).atZone(zoneId).toLocalDate()
        val today = date.atStartOfDay(zoneId).toEpochSecond()
        val yesterday = date.minusDays(1).atStartOfDay(zoneId).toEpochSecond()
        val week = date.minusDays(6).atStartOfDay(zoneId).toEpochSecond()
        val timeBucket: (Long) -> String = { timestamp ->
            when {
                timestamp <= 0 -> "older"
                timestamp >= today -> "today"
                timestamp >= yesterday -> "yesterday"
                timestamp >= week -> "week"
                else -> "older"
            }
        }
        val onlineNodes = nodes.filter { it.status != "offline" }
        val nodesById = nodes.associateBy { it.id }
        val approvalsByTask = pendingApprovals.filter { it.taskId.isNotBlank() }.groupBy { it.taskId }
        val approvalsBySub = pendingApprovals.filter { it.subTaskId.isNotBlank() }.groupBy { it.subTaskId }
        val linkedIds = mutableSetOf<String>()
        val signatures = mutableSetOf<RunningSignature>()

        val dispatched = tasks.map { task ->
            val approval = approvalsByTask[task.id]?.firstOrNull()
                ?: task.subtasks.firstNotNullOfOrNull { approvalsBySub[it.id]?.firstOrNull() }
            val stage = effectiveStage(task, approval != null)
            val titleKey = normDedupKey(task.cleanTitle.ifBlank { task.title })
            if (task.kind != "manual") {
                for (sub in task.subtasks) {
                    sub.externalConversationId?.takeIf { it.isNotBlank() }?.let { linkedIds += it }
                    if (sub.conversationId.isNotBlank()) linkedIds += sub.conversationId
                    if (stage in signatureStages && sub.nodeId.isNotBlank() && titleKey.length >= 4) {
                        signatures += RunningSignature(sub.nodeId, taskAgent(task, sub).key, titleKey)
                    }
                }
            }
            buildTaskItem(task, stage, approval, nodesById, timeBucket)
        }

        val localItems = onlineNodes
            .flatMap { node -> node.localAgents.map { node to it } }
            .sortedWith(compareByDescending<Pair<NodeDto, LocalAgentTaskDto>> { it.second.status == "running" }
                .thenByDescending { it.second.updatedAt })
            .mapNotNull { (node, agent) ->
                if (agent.id in linkedIds) return@mapNotNull null
                val item = buildLocalItem(agent, node, timeBucket)
                val titleKey = normDedupKey(item.title)
                if (agent.status == "running" && node.id.isNotBlank() && titleKey.length >= 4 &&
                    RunningSignature(node.id, item.agentKey, titleKey) in signatures
                ) null else item
            }
        return foldLocalAgentHierarchy(localItems, dispatched, timeBucket)
    }

    private fun foldLocalAgentHierarchy(
        localItems: List<UnifiedTaskItem>,
        dispatched: List<UnifiedTaskItem>,
        timeBucket: (Long) -> String
    ): List<UnifiedTaskItem> {
        val localByNodeConv = mutableMapOf<String, UnifiedTaskItem>()
        for (it in localItems) {
            val ag = it.localAgent ?: continue
            if (it.nodeId.isNotBlank() && ag.id.isNotBlank()) {
                localByNodeConv["${it.nodeId}:${ag.id}"] = it
            }
        }
        val taskByNodeConv = mutableMapOf<String, UnifiedTaskItem>()
        for (it in dispatched) {
            val t = it.task ?: continue
            if (it.source != UnifiedItemSource.TASK) continue
            for (sub in t.subtasks) {
                val ext = sub.externalConversationId.orEmpty().ifBlank { sub.conversationId }
                if (sub.nodeId.isNotBlank() && ext.isNotBlank()) {
                    taskByNodeConv["${sub.nodeId}:$ext"] = it
                }
            }
        }

        val childrenByRootUid = mutableMapOf<String, MutableList<UnifiedTaskItem>>()
        val foldedChildUids = mutableSetOf<String>()
        for (it in localItems) {
            val ag = it.localAgent ?: continue
            if (it.parentId.isBlank() || it.nodeId.isBlank()) continue
            val visited = mutableSetOf(ag.id)
            var curParentId = it.parentId
            var rootParent: UnifiedTaskItem? = null
            while (curParentId.isNotBlank() && visited.add(curParentId)) {
                val lp = localByNodeConv["${it.nodeId}:$curParentId"]
                if (lp != null) {
                    rootParent = lp
                    curParentId = lp.parentId
                    continue
                }
                val tp = taskByNodeConv["${it.nodeId}:$curParentId"]
                if (tp != null) {
                    rootParent = tp
                }
                break
            }
            if (rootParent != null && rootParent.uid != it.uid) {
                val directParent = localByNodeConv["${it.nodeId}:${it.parentId}"]
                    ?: taskByNodeConv["${it.nodeId}:${it.parentId}"]
                val enrichedChild = it.copy(
                    parentTitle = it.parentTitle.ifBlank { directParent?.title.orEmpty() },
                    parentAgent = it.parentAgent.ifBlank { directParent?.agentKey.orEmpty() }
                )
                childrenByRootUid.getOrPut(rootParent.uid) { mutableListOf() }.add(enrichedChild)
                foldedChildUids += it.uid
            }
        }

        val childComparator = compareByDescending<UnifiedTaskItem> { it.statusDetail == "running" }
            .thenByDescending { it.isAttention }
            .thenByDescending { it.timestamp }

        val combined = (localItems + dispatched).distinctBy { it.uid }
        return combined.mapNotNull { item ->
            if (item.uid in foldedChildUids) return@mapNotNull null
            val rawChildren = childrenByRootUid[item.uid].orEmpty()
            if (rawChildren.isEmpty()) return@mapNotNull item
            val sortedChildren = rawChildren.sortedWith(childComparator)
            val runningChildren = sortedChildren.filter { it.statusDetail == "running" }
            val blockedChildren = sortedChildren.filter { it.isAttention }
            val latestTs = maxOf(item.timestamp, sortedChildren.maxOfOrNull { it.timestamp } ?: 0L)
            val ownBlob = item.ownSearchBlob.ifBlank { item.searchBlob }
            val mergedBlob = (listOf(ownBlob) + sortedChildren.map { it.ownSearchBlob.ifBlank { it.searchBlob } })
                .filter { it.isNotBlank() }
                .joinToString(" ")

            var updated = item.copy(
                children = sortedChildren,
                timestamp = latestTs,
                timeBucket = timeBucket(latestTs),
                ownSearchBlob = ownBlob,
                searchBlob = mergedBlob
            )
            if (updated.source == UnifiedItemSource.LOCAL_AGENT) {
                if (!updated.isAttention && blockedChildren.isNotEmpty()) {
                    updated = updated.copy(
                        isAttention = true,
                        statusBucket = "attention",
                        statusDetail = "blocked",
                        statusOrder = 1.6,
                        statusLabel = "子任务待处理",
                        liveActivity = updated.liveActivity.ifBlank {
                            blockedChildren.first().liveActivity.ifBlank { blockedChildren.first().summaryText.ifBlank { "委派子任务等待处理" } }
                        }
                    )
                } else if (updated.statusBucket == "idle" && runningChildren.isNotEmpty()) {
                    val runChild = runningChildren.first()
                    updated = updated.copy(
                        statusBucket = "running",
                        statusDetail = "running",
                        statusOrder = 4.2,
                        statusLabel = "执行中",
                        liveActivity = updated.liveActivity.ifBlank {
                            "已委派 ${runChild.agentLabel.ifBlank { "子任务" }} 执行中 · ${runChild.title}"
                        }
                    )
                }
            }
            updated
        }
    }

    fun expandForToolView(items: List<UnifiedTaskItem>): List<UnifiedTaskItem> = buildList {
        val seen = mutableSetOf<String>()
        for (item in items) {
            if (seen.add(item.uid)) add(item)
            for (child in item.children) {
                if (seen.add(child.uid)) add(child)
            }
        }
    }

    fun formatChildRelationBadge(children: List<UnifiedTaskItem>): ChildRelationBadge? {
        if (children.isEmpty()) return null
        val total = children.size
        val running = children.count { it.statusDetail == "running" }
        val blocked = children.count { it.isAttention }
        val labels = children.map { it.agentLabel.ifBlank { "子代理" } }.distinct()
        val singleAgent = if (labels.size == 1) labels.first() else ""
        val allAgySubagents = children.all { it.relationKind == "subagent" && it.agentKey == "antigravity" }
        val unit = when {
            allAgySubagents -> "子代理"
            singleAgent.isNotBlank() -> "$singleAgent 子任务"
            else -> "子任务"
        }
        return when {
            blocked > 0 -> ChildRelationBadge(
                text = if (singleAgent.isNotBlank()) "$singleAgent $blocked 项待处理" else "$total 子任务 · $blocked 待处理",
                tone = "blocked"
            )
            running > 0 -> ChildRelationBadge(
                text = when {
                    total == 1 -> "${singleAgent.ifBlank { "子任务" }} 执行中"
                    singleAgent.isNotBlank() -> "$singleAgent $running/$total 执行中"
                    else -> "$total 子任务 · $running 执行中"
                },
                tone = "running"
            )
            else -> ChildRelationBadge(text = "$total 个$unit", tone = "idle")
        }
    }

    fun matchesOwnSearch(item: UnifiedTaskItem, tokens: List<String>): Boolean {
        if (tokens.isEmpty()) return true
        val blob = item.ownSearchBlob.ifBlank { item.searchBlob }
        return tokens.all { it in blob }
    }

    private fun effectiveStage(task: TaskDto, hasPendingApproval: Boolean): String = when {
        task.kind == "manual" -> if (task.status == "done") "done" else "todo"
        task.status == "pending_confirm" || task.status == "done" || task.status == "cancelled" -> task.status
        hasPendingApproval || task.status == "waiting_approval" || task.subtasks.any { it.status == "waiting_approval" } -> "waiting_approval"
        // The server counts dispatched children in the parent's running total before run.started.
        task.subtasks.any { it.status == "running" } -> "running"
        task.subtasks.any { it.status == "dispatched" } || task.status == "dispatched" -> "dispatched"
        task.status == "running" -> "running"
        task.status == "pending_review" || task.subtasks.any { it.status == "pending_review" } -> "pending_review"
        task.status in failedStatuses || task.subtasks.any { it.status in failedStatuses } -> "failed"
        else -> "queued"
    }

    private fun taskAgent(task: TaskDto, sub: SubTaskDto?): UnifiedAgentMeta =
        detectAgentMeta(
            agent = task.agentTool.ifBlank { sub?.agentTool.orEmpty().ifBlank { sub?.targetApp.orEmpty() } },
            executorType = task.executorType.ifBlank { sub?.executorType.orEmpty() },
            kind = task.kind
        )

    private fun buildTaskItem(
        task: TaskDto,
        stage: String,
        approval: ApprovalDto?,
        nodesById: Map<String, NodeDto>,
        timeBucket: (Long) -> String
    ): UnifiedTaskItem {
        val todo = task.kind == "manual"
        val subs = task.subtasks
        val primarySub = subs.firstOrNull { it.status == "waiting_approval" }
            ?: subs.firstOrNull { approval != null && it.id.isNotBlank() && it.id == approval.subTaskId }
            ?: subs.firstOrNull { it.status == "running" }
            ?: subs.firstOrNull { it.status == "dispatched" }
            ?: subs.firstOrNull { it.status == "pending_review" }
            ?: subs.firstOrNull { it.status in failedStatuses }
            ?: subs.firstOrNull { it.status == "queued" }
            ?: subs.firstOrNull()
        val display = if (todo) {
            TaskDisplayInfo(
                title = task.cleanTitle.ifBlank { task.title }.trim().ifBlank { "未命名待办" },
                summary = "",
                projectName = task.projectName.trim(),
                projectPath = task.projectPath.trim()
            )
        } else {
            TaskDisplayFormat.cleanTitle(
                rawTitle = task.cleanTitle.ifBlank { task.title },
                fallbackText = task.description,
                projectName = task.projectName,
                projectPath = task.projectPath.ifBlank { subs.firstOrNull()?.workingDir.orEmpty() },
                defaultFallback = "未命名任务"
            )
        }
        val projectPath = display.projectPath.ifBlank { if (todo) task.projectPath.trim() else primarySub?.workingDir.orEmpty() }
        val agent = taskAgent(task, primarySub)
        val status = taskStatuses.getValue(stage)
        val timestamp = task.updatedAt.takeIf { it > 0 } ?: task.createdAt
        val rawSummary = task.displaySummary.ifBlank {
            primarySub?.displaySummary.orEmpty().ifBlank { primarySub?.summary.orEmpty() }
        }.ifBlank { task.description }
        val nodeId = primarySub?.nodeId.orEmpty()
        val node = nodesById[nodeId]
        val machine = primarySub?.nodeName.orEmpty().ifBlank { node?.name.orEmpty() }.ifBlank { nodeId }
        val summary = if (stage == "dispatched") {
            primarySub?.startHint() ?: "已派发，等待电脑启动任务"
        } else if (stage == "queued") {
            queueHint(node, primarySub?.blockedReason.orEmpty().ifBlank { task.blockedReason })
        } else {
            TaskDisplayFormat.cleanSummary(rawSummary, display.title, display.projectName, projectPath)
        }
        val activity = task.currentAction.ifBlank {
            primarySub?.liveActivity.orEmpty().ifBlank { primarySub?.currentAction.orEmpty() }
        }
        val error = primarySub?.errorMessage.orEmpty().ifBlank {
            primarySub?.blockedReason.orEmpty().ifBlank { task.blockedReason }
        }
        val blob = searchBlob(
            display.title, task.title, task.description, display.projectName, projectPath,
            agent.label, agent.key, machine, rawSummary, summary, activity, error, status.label, status.bucket, stage,
            subs.joinToString(" ") { sub ->
                val name = sub.nodeName.ifBlank { nodesById[sub.nodeId]?.name.orEmpty() }
                "$name ${sub.agentTool} ${sub.title} ${sub.deliveryLabel()}"
            }
        )
        return UnifiedTaskItem(
            uid = "task:${task.id}",
            source = if (todo) UnifiedItemSource.TODO else UnifiedItemSource.TASK,
            title = display.title,
            rawTitle = task.title,
            projectName = display.projectName,
            projectPath = projectPath,
            agentKey = agent.key,
            agentLabel = agent.label,
            statusBucket = status.bucket,
            statusDetail = stage,
            isAttention = status.bucket == "attention",
            statusOrder = status.order,
            statusLabel = status.label,
            timestamp = timestamp,
            createdAt = task.createdAt,
            timeBucket = timeBucket(timestamp),
            summaryText = summary,
            machineName = machine,
            stepCount = maxOf(task.stepCount, primarySub?.liveStepCount ?: 0, primarySub?.stepCount ?: 0),
            liveActivity = activity,
            errorText = error,
            nodeId = nodeId,
            nodeName = machine,
            task = task,
            primarySub = primarySub,
            ownSearchBlob = blob,
            searchBlob = blob
        )
    }

    private fun buildLocalItem(
        agentTask: LocalAgentTaskDto,
        node: NodeDto,
        timeBucket: (Long) -> String
    ): UnifiedTaskItem {
        val display = TaskDisplayFormat.formatLocalAgentTask(agentTask)
        val agent = detectAgentMeta(agentTask.agent.ifBlank { "antigravity" }, agentTask.id)
        val running = agentTask.status == "running"
        val manual = agentTask.manualStatus.trim().lowercase()
        val manualDone = manual == "done"
        val manualArchived = manual == "archived"
        val manualAttention = manual == "attention"
        val blocked = !manualDone && !manualArchived && (agentTask.isBlocked || agentTask.blocked || agentTask.status == "blocked")
        val priority = agentTask.blockedPriority.ifBlank { "P1" }.uppercase()
        val stage = when {
            manualDone -> "done"
            manualArchived -> "cancelled"
            manualAttention -> "pending_review"
            blocked -> "blocked"
            running -> "running"
            else -> "idle"
        }
        val status = when {
            manualDone -> Status("done", 7.0, "已完成")
            manualArchived -> Status("done", 8.0, "已归档")
            manualAttention -> Status("attention", 2.0, "待处理")
            blocked -> Status("attention", if (priority == "P0") 0.5 else 1.5, "$priority 阻塞")
            else -> taskStatuses.getValue(stage)
        }
        val isAtt = !manualDone && !manualArchived && (manualAttention || blocked)
        val summary = if (blocked) agentTask.blockedReason.ifBlank { display.summary } else display.summary
        val activity = when {
            blocked -> agentTask.actionRequired.ifBlank { agentTask.blockedReason }.ifBlank { "等待你介入处理" }
            running -> display.summary.take(72).ifBlank { "正在本机执行…" }
            else -> ""
        }
        val rawTitle = agentTask.rawTitle.ifBlank { agentTask.title }
        val machine = node.name.ifBlank { node.id }
        val error = if (blocked) agentTask.blockedReason else ""
        val blob = searchBlob(
            display.title, rawTitle, agentTask.title, display.projectName, display.projectPath,
            agent.label, agent.key, machine, agentTask.summary, summary, activity, error, status.label,
            agentTask.parentTitle, agentTask.delegationTag,
            if (blocked) "待处理 阻塞 $priority" else "",
            if (running) "执行中 运行中 running" else "可继续 空闲 idle"
        )
        return UnifiedTaskItem(
            uid = "ag:${node.id}:${agentTask.id}",
            source = UnifiedItemSource.LOCAL_AGENT,
            title = display.title,
            rawTitle = rawTitle,
            projectName = display.projectName,
            projectPath = display.projectPath,
            agentKey = agent.key,
            agentLabel = agent.label,
            statusBucket = status.bucket,
            statusDetail = stage,
            isAttention = isAtt,
            statusOrder = status.order,
            statusLabel = status.label,
            timestamp = agentTask.updatedAt,
            createdAt = 0,
            timeBucket = timeBucket(agentTask.updatedAt),
            summaryText = summary,
            machineName = machine,
            stepCount = agentTask.stepCount,
            liveActivity = activity,
            errorText = error,
            nodeId = node.id,
            nodeName = node.name,
            localAgent = agentTask,
            parentId = agentTask.parentId,
            parentAgent = agentTask.parentAgent,
            parentTitle = agentTask.parentTitle,
            relationKind = agentTask.relationKind,
            delegationTag = agentTask.delegationTag,
            ownSearchBlob = blob,
            searchBlob = blob
        )
    }

    private fun searchBlob(vararg fields: String): String =
        fields.filter { it.isNotBlank() }.joinToString(" ").lowercase()

    private fun matchesStatus(item: UnifiedTaskItem, filter: UnifiedStatusFilter): Boolean = when (filter) {
        UnifiedStatusFilter.ALL -> true
        UnifiedStatusFilter.ATTENTION -> item.isAttention
        UnifiedStatusFilter.FAILED, UnifiedStatusFilter.DONE -> item.statusDetail == filter.key
        else -> item.statusBucket == filter.key
    }

    private fun projectKey(item: UnifiedTaskItem): String =
        item.projectName.ifBlank { if (item.source == UnifiedItemSource.TODO) "__todo__" else "__unassigned__" }

    private fun filterItems(
        items: List<UnifiedTaskItem>,
        filters: UnifiedFilterState,
        tokens: List<String>
    ): List<UnifiedTaskItem> = items.filter {
        matchesStatus(it, filters.statusFilter) &&
            (filters.agentFilter == "all" || it.agentKey == filters.agentFilter) &&
            (filters.projectFilter == "all" || projectKey(it) == filters.projectFilter) &&
            matchesSearch(it, tokens)
    }

    fun filterItems(items: List<UnifiedTaskItem>, filters: UnifiedFilterState): List<UnifiedTaskItem> =
        filterItems(items, filters, parseSearchTokens(filters.searchQuery))

    fun computeStatusCounts(items: List<UnifiedTaskItem>, filters: UnifiedFilterState): Map<UnifiedStatusFilter, Int> {
        val matches = filterItems(items, filters.copy(statusFilter = UnifiedStatusFilter.ALL))
        return UnifiedStatusFilter.entries.associateWith { status -> matches.count { matchesStatus(it, status) } }
    }

    fun computeToolFacets(items: List<UnifiedTaskItem>, filters: UnifiedFilterState): List<UnifiedToolFacet> {
        val counts = filterItems(expandForToolView(items), filters.copy(agentFilter = "all")).groupingBy { it.agentKey }.eachCount()
        return toolLabels.mapNotNull { (key, label) ->
            val count = counts[key] ?: 0
            if (count > 0 || filters.agentFilter == key) UnifiedToolFacet(key, label, count) else null
        }
    }

    fun computeProjectFacets(items: List<UnifiedTaskItem>, filters: UnifiedFilterState): List<UnifiedProjectFacet> {
        val projects = filterItems(items, filters.copy(projectFilter = "all"))
            .filter { it.projectName.isNotBlank() }
            .groupBy { it.projectName }
            .map { (name, members) ->
                UnifiedProjectFacet(name, members.size, members.count { it.statusBucket == "running" }, members.maxOf { it.timestamp })
            }
            .sortedWith(compareByDescending<UnifiedProjectFacet> { it.runningCount > 0 }
                .thenByDescending { it.latestTimestamp }.thenBy { it.name })
        val selected = filters.projectFilter
        return if (selected !in setOf("all", "__todo__", "__unassigned__") && projects.none { it.name == selected }) {
            listOf(UnifiedProjectFacet(selected, 0)) + projects
        } else {
            projects
        }
    }

    fun queueHint(node: NodeDto?, reason: String): String = when {
        node?.status == "offline" -> "电脑离线，上线后自动开始"
        reason.isNotBlank() -> reason
        else -> "任务已排队，等待电脑接收"
    }

    fun completedTasks(items: List<UnifiedTaskItem>): List<UnifiedTaskItem> =
        items.filter { it.source != UnifiedItemSource.TODO && matchesTab(it, UnifiedPrimaryTab.DONE) }

    fun focusGroups(
        items: List<UnifiedTaskItem>,
        blockers: List<BlockerItemDto>,
        inbox: List<AttentionTriageItem> = emptyList()
    ): List<UnifiedTaskGroup> {
        val blockedTasks = (blockers.map { it.taskId } + inbox.map { it.taskId }).filter { it.isNotBlank() }.toSet()
        val blockedSessions = (blockers.map { it.nodeId to it.conversationId } +
            inbox.filter { it.source == "local_agent" }.map { it.nodeId to it.conversationId })
            .filter { it.second.isNotBlank() }.toSet()
        val attention = items.filter {
            it.isAttention && it.source != UnifiedItemSource.TODO &&
                it.task?.id !in blockedTasks && (it.nodeId to it.localAgent?.id) !in blockedSessions
        }
        return buildList {
            if (attention.isNotEmpty()) add(UnifiedTaskGroup("st:attention", "需你处理", attention, noCap = true))
            addAll(buildTabGroups(UnifiedPrimaryTab.ACTIVE, items))
        }
    }

    // A reply belongs to one thread. Never infer its recipient from the task's first subtask.
    fun repliesByTask(tasks: List<TaskDto>, replies: Collection<ThreadMessageDto>): Map<String, List<Pair<SubTaskDto, ThreadMessageDto>>> {
        if (replies.isEmpty()) return emptyMap()
        val byId = tasks.associateBy { it.id }
        return replies.toList().asReversed().mapNotNull { msg ->
            byId[msg.taskId]?.subtasks?.singleOrNull {
                it.id.isNotBlank() && it.id == msg.subTaskId && it.nodeId == msg.nodeId
            }?.let { it to msg }
        }.groupBy { (_, msg) -> msg.taskId }
    }

    fun matchesTab(item: UnifiedTaskItem, tab: UnifiedPrimaryTab): Boolean = when (tab) {
        UnifiedPrimaryTab.ALL -> true
        UnifiedPrimaryTab.ATTENTION -> item.isAttention
        UnifiedPrimaryTab.ACTIVE -> item.source != UnifiedItemSource.TODO &&
            (item.statusBucket == "running" || item.statusBucket == "queued")
        UnifiedPrimaryTab.TODO -> item.source == UnifiedItemSource.TODO
        UnifiedPrimaryTab.DONE -> item.statusDetail == "done"
    }

    fun groupUnifiedItems(
        items: List<UnifiedTaskItem>,
        groupBy: UnifiedGroupBy,
        sortBy: UnifiedSortBy = UnifiedSortBy.DEFAULT
    ): List<UnifiedTaskGroup> = when (groupBy) {
        UnifiedGroupBy.STATUS -> statusGroups(items, sortBy)
        UnifiedGroupBy.PROJECT -> projectGroups(items, sortBy)
        UnifiedGroupBy.AGENT -> agentGroups(items, sortBy)
        UnifiedGroupBy.TIME -> timeGroups(items, sortBy)
    }

    fun buildTabGroups(
        tab: UnifiedPrimaryTab,
        items: List<UnifiedTaskItem>,
        sortBy: UnifiedSortBy = UnifiedSortBy.DEFAULT
    ): List<UnifiedTaskGroup> {
        val matches = items.filter { matchesTab(it, tab) }
        val byStatus = matches.groupBy { it.statusDetail }
        fun withStatus(status: String) = byStatus[status].orEmpty()
        val groups = when (tab) {
            UnifiedPrimaryTab.ALL -> return statusGroups(matches, sortBy)
            UnifiedPrimaryTab.ATTENTION -> listOf(
                UnifiedTaskGroup("att:apr", "待你审批", withStatus("waiting_approval"), noCap = true),
                UnifiedTaskGroup("att:fail", "执行失败 · 需重试", withStatus("failed"), noCap = true),
                UnifiedTaskGroup("att:review", "待验收与待派发", matches.filter { it.statusDetail in pendingReviewStatuses }, noCap = true),
                UnifiedTaskGroup("att:blocked", "阻塞会话", withStatus("blocked"), noCap = true)
            )
            UnifiedPrimaryTab.ACTIVE -> listOf(
                UnifiedTaskGroup("act:running", "正在执行", withStatus("running"), noCap = true, hideStatusTag = true),
                UnifiedTaskGroup("act:dispatched", "等待启动", withStatus("dispatched"), noCap = true, hideStatusTag = true),
                UnifiedTaskGroup("act:queued", "排队等待", withStatus("queued"), noCap = true, hideStatusTag = true)
            )
            UnifiedPrimaryTab.TODO -> listOf(
                UnifiedTaskGroup("todo:open", "待完成", withStatus("todo"), noCap = true, hideStatusTag = true, hideAgentTag = true),
                UnifiedTaskGroup("todo:done", "已完成待办", withStatus("done"),
                    defaultCollapsed = withStatus("todo").isNotEmpty(), hideStatusTag = true, hideAgentTag = true)
            )
            UnifiedPrimaryTab.DONE -> return timeGroups(matches, sortBy)
        }
        return sortGroups(groups, sortBy)
    }

    private fun statusGroups(items: List<UnifiedTaskItem>, sortBy: UnifiedSortBy): List<UnifiedTaskGroup> {
        val byBucket = items.groupBy { it.statusBucket }
        val (todos, idle) = byBucket["idle"].orEmpty().partition { it.source == UnifiedItemSource.TODO }
        val attention = byBucket["attention"].orEmpty()
        val running = byBucket["running"].orEmpty()
        val (sent, queued) = byBucket["queued"].orEmpty().partition { it.statusDetail == "dispatched" }
        val hasPriority = attention.isNotEmpty() || running.isNotEmpty() || sent.isNotEmpty() || queued.isNotEmpty()
        // Keep the desktop's reported idle sessions together, including older resumable sessions.
        return sortGroups(listOf(
            UnifiedTaskGroup("st:attention", "需你处理", attention, noCap = true),
            UnifiedTaskGroup("st:running", "正在执行", running, noCap = true),
            UnifiedTaskGroup("st:dispatched", "等待启动", sent, noCap = true, hideStatusTag = true),
            UnifiedTaskGroup("st:queued", "排队等待", queued, noCap = true, hideStatusTag = true),
            UnifiedTaskGroup("st:todo", "个人待办", todos, hideStatusTag = true, hideAgentTag = true),
            UnifiedTaskGroup("st:idle", "最近 24h 可继续会话", idle,
                defaultCollapsed = hasPriority && idle.size > 4, hideStatusTag = true),
            UnifiedTaskGroup("st:done", "已完成", byBucket["done"].orEmpty(),
                defaultCollapsed = byBucket.keys.any { it != "done" }, hideStatusTag = true)
        ), sortBy)
    }

    private fun projectGroups(items: List<UnifiedTaskItem>, sortBy: UnifiedSortBy): List<UnifiedTaskGroup> =
        items.groupBy {
            // Separate the special groups from real project names, even when the name is identical.
            when {
                it.projectName.isNotBlank() -> "proj:named:${it.projectName}"
                it.source == UnifiedItemSource.TODO -> "proj:todo"
                else -> "proj:unassigned"
            }
        }.map { (key, members) ->
            val name = members.first().projectName
            val title = name.ifBlank { if (key == "proj:todo") "个人待办" else "未归属项目" }
            UnifiedTaskGroup(key, title, members, noCap = hasRunning(members), hideProjectTag = true, projectName = name)
        }.sortedWith(compareBy<UnifiedTaskGroup> { it.projectName.isBlank() }
            .thenByDescending { it.noCap }.thenByDescending { group -> group.items.maxOf { it.timestamp } }.thenBy { it.title })
            .let { collapseInactiveTail(it, sortBy) }

    private fun agentGroups(items: List<UnifiedTaskItem>, sortBy: UnifiedSortBy): List<UnifiedTaskGroup> {
        val byTool = items.groupBy { it.agentKey }
        val groups = toolGroupLabels.mapNotNull { (key, title) ->
            byTool[key]?.let { UnifiedTaskGroup("aggrp:$key", title, it, hideAgentTag = true) }
        }.sortedByDescending { hasRunning(it.items) }
        return collapseInactiveTail(groups, sortBy)
    }

    private fun collapseInactiveTail(groups: List<UnifiedTaskGroup>, sortBy: UnifiedSortBy): List<UnifiedTaskGroup> =
        groups.mapIndexed { index, group ->
            group.copy(
                items = sortItems(group.items, sortBy),
                defaultCollapsed = groups.size > 4 && index >= 3 && !hasRunning(group.items)
            )
        }

    private fun timeGroups(items: List<UnifiedTaskItem>, sortBy: UnifiedSortBy): List<UnifiedTaskGroup> {
        val byTime = items.groupBy { it.timeBucket }
        val hasRecent = byTime.keys.any { it != "older" }
        return timeLabels.mapNotNull { (key, label) ->
            val members = byTime[key] ?: return@mapNotNull null
            UnifiedTaskGroup(
                key = "time:$key",
                title = label,
                items = sortItems(members, sortBy, byTime = true),
                defaultCollapsed = key == "older" && hasRecent && !hasRunning(members)
            )
        }
    }

    private fun hasRunning(items: List<UnifiedTaskItem>): Boolean = items.any { it.statusBucket == "running" }

    private fun sortGroups(groups: List<UnifiedTaskGroup>, sortBy: UnifiedSortBy): List<UnifiedTaskGroup> =
        groups.filter { it.items.isNotEmpty() }.map { it.copy(items = sortItems(it.items, sortBy)) }

    private fun sortItems(
        items: List<UnifiedTaskItem>,
        sortBy: UnifiedSortBy,
        byTime: Boolean = false
    ): List<UnifiedTaskItem> {
        val order = when (sortBy) {
            UnifiedSortBy.UPDATED_DESC -> compareByDescending<UnifiedTaskItem> { it.timestamp }
            UnifiedSortBy.CREATED_DESC -> compareByDescending<UnifiedTaskItem> { it.createdAt.takeIf { time -> time > 0 } ?: it.timestamp }
                .thenByDescending { it.timestamp }
            UnifiedSortBy.DEFAULT -> if (byTime) {
                compareByDescending<UnifiedTaskItem> {
                    when {
                        it.isAttention -> 2
                        it.statusBucket == "running" -> 1
                        else -> 0
                    }
                }.thenByDescending { it.timestamp }
            } else {
                compareBy<UnifiedTaskItem> { it.statusOrder }.thenByDescending { it.timestamp }
            }
        }
        return items.sortedWith(order)
    }
}
