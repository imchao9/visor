package com.visor.app.ui.components

import com.google.gson.Gson
import com.visor.app.data.ApprovalDto
import com.visor.app.data.BlockerItemDto
import com.visor.app.data.ThreadMessageDto
import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.NodeDto
import com.visor.app.data.SubTaskDto
import com.visor.app.data.TaskDto
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZoneOffset

class UnifiedTaskCatalogTest {
    private val now = Instant.parse("2026-12-04T12:00:00Z").epochSecond
    private val dayStart = Instant.parse("2026-12-04T00:00:00Z").epochSecond

    @Test
    fun buildUnifiedItemsDeduplicatesLinkedConversationsAcrossBothWireFields() {
        val items = build(
            nodes = listOf(
                node("mac", local("external"), local("current"), local("solo")),
                node("offline", local("hidden")).copy(status = "offline")
            ),
            tasks = listOf(
                task("dispatched", status = "done").copy(
                    subtasks = listOf(
                        SubTaskDto(externalConversationId = "external"),
                        SubTaskDto(conversationId = "current")
                    )
                ),
                todo("personal").copy(subtasks = listOf(SubTaskDto(externalConversationId = "solo")))
            )
        ).associateBy { it.uid }

        assertEquals(setOf("task:dispatched", "task:personal", "ag:mac:solo"), items.keys)
        assertEquals(UnifiedItemSource.TASK, items.getValue("task:dispatched").source)
        assertEquals(UnifiedItemSource.TODO, items.getValue("task:personal").source)
        assertEquals(UnifiedItemSource.LOCAL_AGENT, items.getValue("ag:mac:solo").source)
    }

    @Test
    fun externalConversationIdFromJsonAlsoKeepsTheRemainingRowLinked() {
        val sub = Gson().fromJson(
            """{"id":"sub","node_id":"mac","external_conversation_id":"codex_external"}""",
            SubTaskDto::class.java
        )
        val nodes = listOf(node("mac", local("codex_external", agent = "codex")))
        val task = task("linked").copy(subtasks = listOf(sub))
        val item = build(nodes, listOf(task)).single()
        val resolved = TaskConversationResolver.resolve(task, item.primarySub, nodes)

        assertEquals("task:linked", item.uid)
        assertTrue(resolved.available)
        assertEquals("codex_external", resolved.conversation?.id)
    }

    @Test
    fun runningSignatureRequiresSameNodeToolAndTitleAndIgnoresShortTitles() {
        val items = build(
            nodes = listOf(
                node(
                    "mac",
                    local("duplicate", "Repair Login", status = "running"),
                    local("idleCopy", "Repair Login"),
                    local("otherTool", "Repair Login", agent = "claude", status = "running"),
                    local("approvalCopy", "Review：Metrics", agent = "claude", status = "running"),
                    local("short", "ABC", status = "running"),
                    local("queuedCopy", "Awaiting Slot", status = "running")
                ),
                node("studio", local("otherNode", "Repair Login", status = "running"))
            ),
            tasks = listOf(
                task("run", title = "REPAIR_login", status = "running").copy(subtasks = listOf(SubTaskDto(nodeId = "mac"))),
                task("approval", title = "Review Metrics", status = "running", agent = "").copy(
                    subtasks = listOf(SubTaskDto(id = "approval-sub", nodeId = "mac", targetApp = "Claude Code"))
                ),
                task("short", title = "ABC", status = "running").copy(subtasks = listOf(SubTaskDto(nodeId = "mac"))),
                task("queued", title = "Awaiting Slot").copy(subtasks = listOf(SubTaskDto(nodeId = "mac")))
            ),
            approvals = listOf(ApprovalDto(subTaskId = "approval-sub"))
        )
        assertEquals(
            setOf("ag:mac:idleCopy", "ag:mac:otherTool", "ag:mac:short", "ag:mac:queuedCopy", "ag:studio:otherNode"),
            items.filter { it.source == UnifiedItemSource.LOCAL_AGENT }.map { it.uid }.toSet()
        )
        assertEquals("waiting_approval", items.single { it.uid == "task:approval" }.statusDetail)
    }

    @Test
    fun normalizationKeepsPrimarySubAndMetadataAndUsesCreationFallback() {
        val running = SubTaskDto(
            id = "live",
            nodeId = "mac",
            nodeName = "Studio M4",
            agentTool = "Claude",
            status = "running",
            liveActivity = "Running Index Migration",
            liveStepCount = 12,
            errorMessage = "Example Error",
            displaySummary = "Migrated the rows"
        )
        val items = build(
            nodes = listOf(node("mac", local("untitled", title = "").copy(isBlocked = true, blockedPriority = "p0",
                blockedReason = "权限待确认", actionRequired = "允许读取"))),
            tasks = listOf(
                task("deploy", title = "Raw Deploy Headline", project = "Atlas", agent = "", updatedAt = 0, createdAt = now).copy(
                    cleanTitle = "Deploy Index",
                    projectPath = "/code/atlas",
                    subtasks = listOf(SubTaskDto(id = "queued"), running)
                ),
                todo("blank", title = ""),
                todo("projTodo", title = "补齐项目单测").copy(projectName = "Atlas", projectPath = "/code/atlas")
            )
        ).associateBy { it.uid }

        val dispatch = items.getValue("task:deploy")
        assertEquals("Deploy Index", dispatch.title)
        assertEquals("Raw Deploy Headline", dispatch.rawTitle)
        assertEquals("Atlas", dispatch.projectName)
        assertEquals("/code/atlas", dispatch.projectPath)
        assertEquals("running", dispatch.statusDetail)
        assertEquals("claude", dispatch.agentKey)
        assertEquals("Studio M4", dispatch.machineName)
        assertEquals("Migrated the rows", dispatch.summaryText)
        assertEquals(12, dispatch.stepCount)
        assertEquals(now, dispatch.timestamp)
        assertEquals(now, dispatch.createdAt)
        assertEquals(running, dispatch.primarySub)

        val manual = items.getValue("task:blank")
        assertEquals("未命名待办", manual.title)
        assertEquals("", manual.projectName)
        assertEquals("", manual.projectPath)
        assertEquals("todo", manual.agentKey)
        assertEquals("idle", manual.statusBucket)
        assertNull(manual.localAgent)

        val projTodo = items.getValue("task:projTodo")
        assertEquals("补齐项目单测", projTodo.title)
        assertEquals("Atlas", projTodo.projectName)
        assertEquals("/code/atlas", projTodo.projectPath)
        assertEquals(UnifiedItemSource.TODO, projTodo.source)

        val blocked = items.getValue("ag:mac:untitled")
        assertEquals("P0 阻塞", blocked.statusLabel)
        assertEquals("blocked", blocked.statusDetail)
        assertEquals("attention", blocked.statusBucket)
        assertEquals("权限待确认", blocked.errorText)
        assertEquals("允许读取", blocked.liveActivity)
        assertTrue(blocked.isAttention)
        assertNull(blocked.task)
    }

    @Test
    fun detectAgentMetaHandlesToolsExecutorAndConversationPrefixes() {
        with(UnifiedTaskCatalog) {
            assertEquals(UnifiedAgentMeta("antigravity", "Antigravity"), detectAgentMeta("AGY"))
            assertEquals("antigravity", detectAgentMeta(executorType = "CLI").key)
            assertEquals("codex", detectAgentMeta("OpenAI Codex").key)
            assertEquals("codex", detectAgentMeta("antigravity", id = "CLI_CODEX_123").key)
            assertEquals("claude", detectAgentMeta(id = "claude_123").key)
            assertEquals(UnifiedAgentMeta("claude", "Claude"), detectAgentMeta("Claude Code"))
            assertEquals("shell", detectAgentMeta(executorType = "shell").key)
            assertEquals("shell", detectAgentMeta("Shell").key)
            assertEquals(UnifiedAgentMeta("other", "视觉"), detectAgentMeta(executorType = "computer_use"))
            assertEquals(UnifiedAgentMeta("other", "主控"), detectAgentMeta())
            assertEquals(UnifiedAgentMeta("todo", "备忘"), detectAgentMeta("Codex", kind = "manual"))
        }
    }

    @Test
    fun searchSplitsWhitespaceAndRequiresAllTokensAcrossFields() {
        val item = build(
            tasks = listOf(
                task("search", title = "Update dashboard", project = "Northstar").copy(
                    projectPath = "/Work/Repo",
                    displaySummary = "A+B migration",
                    subtasks = listOf(SubTaskDto(
                        nodeName = "Studio", liveActivity = "Validating", errorMessage = "Timeout", status = "failed"
                    ))
                )
            )
        ).single()

        with(UnifiedTaskCatalog) {
            assertEquals(listOf("northstar", "a+b", "studio"), parseSearchTokens(" \tNORTHSTAR\nA+B　Studio "))
            assertTrue(matchesSearch(item, parseSearchTokens("dashboard NORTHSTAR /work/repo a+b studio validating timeout 执行失败")))
            assertFalse(matchesSearch(item, parseSearchTokens("dashboard missing")))
            assertFalse(matchesSearch(item, parseSearchTokens("dashboard ab")))
            assertTrue(matchesSearch(item, parseSearchTokens(" \n　 ")))
        }
    }

    @Test
    fun statusGroupsUseMacPriorityAndDefaultCollapseRules() {
        val catalog = build(
            nodes = listOf(node("mac", *Array(5) {
                local("idle$it").copy(updatedAt = if (it == 4) now - 2 * 86400 else now)
            })),
            tasks = listOf(
                task("failed", status = "failed", updatedAt = now),
                task("approval", status = "waiting_approval", updatedAt = now - 60),
                task("run", status = "running"),
                todo("open"),
                task("done", status = "done"),
                task("cancel", status = "cancelled")
            )
        )
        val groups = group(catalog, UnifiedGroupBy.STATUS)
        assertEquals(listOf("需你处理", "正在执行", "个人待办", "最近 24h 可继续会话", "已完成"), groups.map { it.title })
        assertEquals(listOf("task:approval", "task:failed"), groups[0].uids())
        assertTrue(groups[0].noCap)
        assertTrue(groups[1].noCap)
        assertTrue(groups[2].hideAgentTag && groups[2].hideStatusTag)
        assertTrue(groups[3].defaultCollapsed)
        assertEquals("ag:mac:idle4", groups[3].items.last().uid)
        assertTrue(groups[4].defaultCollapsed)
        assertEquals(listOf("task:done", "task:cancel"), groups[4].uids())
        assertFalse(group(catalog.filter { it.statusDetail == "done" }, UnifiedGroupBy.STATUS).single().defaultCollapsed)
        assertFalse(group(catalog.filter { it.statusDetail != "running" && !it.isAttention }, UnifiedGroupBy.STATUS)[1].defaultCollapsed)
        assertFalse(group(catalog.filter { it.uid != "ag:mac:idle4" }, UnifiedGroupBy.STATUS)[3].defaultCollapsed)
    }

    @Test
    fun projectGroupsRunFirstThenUseActivityAndPutSpecialGroupsLast() {
        val catalog = build(tasks = listOf(
            task("running", status = "running", project = "Run", updatedAt = now - 40),
            task("two", status = "done", project = "Recent", updatedAt = now - 1),
            task("three", status = "done", project = "Middle", updatedAt = now - 2),
            task("four", status = "done", project = "Earlier", updatedAt = now - 3),
            task("unassigned", status = "running", updatedAt = now),
            todo("open", updatedAt = now - 10)
        ))
        val groups = group(catalog, UnifiedGroupBy.PROJECT)
        assertEquals(listOf("Run", "Recent", "Middle", "Earlier", "未归属项目", "个人待办"), groups.map { it.title })
        assertTrue(groups.all { it.hideProjectTag })
        assertTrue(groups.first().noCap)
        assertFalse(groups[2].defaultCollapsed)
        assertTrue(groups[3].defaultCollapsed)
        assertFalse(groups[4].defaultCollapsed)
        assertTrue(groups[5].defaultCollapsed)
    }

    @Test
    fun agentGroupsRaiseRunningToolsAndUseCanonicalOrderAndCollapseRules() {
        val catalog = build(tasks = listOf(
            task("agy", status = "done", agent = "antigravity"),
            task("codex", status = "done"),
            task("claude", status = "done", agent = "claude"),
            task("shell", status = "running", agent = "shell"),
            task("vision", status = "failed", agent = "", executor = "computer_use"),
            todo("todo")
        ))
        val groups = group(catalog, UnifiedGroupBy.AGENT)
        assertEquals(listOf("Shell / 命令行", "Antigravity", "Codex", "Claude Code", "主控 / 其他", "个人待办"), groups.map { it.title })
        assertTrue(groups.all { it.hideAgentTag })
        assertFalse(groups.first().noCap)
        assertEquals(listOf(false, false, false, true, true, true), groups.map { it.defaultCollapsed })
    }

    @Test
    fun timeGroupsUseLocalDayBoundariesAndCollapseOnlyInactiveOlderGroups() {
        val catalog = build(tasks = listOf(
            task("today", status = "done", updatedAt = dayStart),
            task("yesterday", status = "done", updatedAt = dayStart - 1),
            task("week", status = "done", updatedAt = dayStart - 6 * 86400),
            task("older", status = "done", updatedAt = dayStart - 6 * 86400 - 1),
            task("unknown", status = "done", updatedAt = 0, createdAt = 0)
        ))
        val groups = group(catalog, UnifiedGroupBy.TIME)
        assertEquals(listOf("今天", "昨天", "近 7 天", "更早"), groups.map { it.title })
        assertEquals(listOf("task:older", "task:unknown"), groups.last().uids())
        assertTrue(groups.last().defaultCollapsed)
        assertFalse(group(catalog.filter { it.timeBucket == "older" }, UnifiedGroupBy.TIME).single().defaultCollapsed)
        val olderRunning = catalog.map {
            if (it.uid == "task:older") it.copy(statusBucket = "running", statusDetail = "running") else it
        }
        assertFalse(group(olderRunning, UnifiedGroupBy.TIME).last().defaultCollapsed)

        val zone = ZoneId.of("America/Los_Angeles")
        val monday = LocalDate.of(2026, 3, 9).atStartOfDay(zone).toEpochSecond()
        val sunday = LocalDate.of(2026, 3, 8).atStartOfDay(zone).toEpochSecond()
        val dst = UnifiedTaskCatalog.buildUnifiedItems(
            emptyList(), listOf(task("saturday", updatedAt = sunday - 1)), monday, zone
        ).single()
        assertEquals("week", dst.timeBucket)
    }

    @Test
    fun sortModesReorderMembersWithinEachGrouping() {
        val catalog = build(tasks = listOf(
            task("approval", status = "waiting_approval", project = "Atlas", updatedAt = now - 10, createdAt = now - 90),
            task("review", status = "pending_review", project = "Atlas", updatedAt = now - 1, createdAt = now - 80),
            task("confirm", status = "pending_confirm", project = "Atlas", updatedAt = now - 20, createdAt = now - 30)
        ))
        for (dimension in UnifiedGroupBy.entries) {
            assertEquals(listOf("task:review", "task:approval", "task:confirm"),
                group(catalog, dimension, UnifiedSortBy.UPDATED_DESC).single().uids())
            assertEquals(listOf("task:confirm", "task:review", "task:approval"),
                group(catalog, dimension, UnifiedSortBy.CREATED_DESC).single().uids())
            val smartOrder = if (dimension == UnifiedGroupBy.TIME) {
                listOf("task:review", "task:approval", "task:confirm")
            } else {
                listOf("task:approval", "task:review", "task:confirm")
            }
            assertEquals(smartOrder, group(catalog, dimension).single().uids())
        }
    }

    @Test
    fun groupCapShowsAllForSearchExpandedGroupsOrUncappedGroups() {
        val catalog = build(tasks = List(10) { task("done$it", status = "done") } +
            List(10) { task("running$it", status = "running") })
        val groups = group(catalog, UnifiedGroupBy.STATUS)
        val running = groups.first()
        val done = groups.last()
        assertEquals(10, running.visibleItems(hasSearch = false, showAll = false).size)
        assertEquals(8, done.visibleItems(hasSearch = false, showAll = false).size)
        assertEquals(10, done.visibleItems(hasSearch = false, showAll = true).size)
        assertEquals(10, done.visibleItems(hasSearch = true, showAll = false).size)
    }

    @Test
    fun facetCountsExcludeOnlyTheirOwnDimensionAndKeepSelectedZeroValues() {
        val catalog = build(tasks = listOf(
            task("a1", title = "Match Build", status = "failed", project = "Atlas"),
            task("a2", title = "Match Build", status = "running", project = "Atlas"),
            task("a3", title = "Match Build", status = "failed", project = "Atlas", agent = "claude"),
            task("b1", title = "Match Build", status = "failed", project = "Beacon"),
            task("b2", title = "Match Build", status = "done", project = "Beacon", agent = "shell"),
            task("hidden", title = "Different title", status = "failed", project = "Atlas"),
            todo("todo", title = "Match Build")
        ))
        val filters = UnifiedFilterState(
            statusFilter = UnifiedStatusFilter.FAILED,
            agentFilter = "codex",
            projectFilter = "Atlas",
            searchQuery = "build MATCH"
        )

        with(UnifiedTaskCatalog) {
            assertEquals(listOf("task:a1"), filterItems(catalog, filters).map { it.uid })
            assertEquals(
                mapOf(
                    UnifiedStatusFilter.ALL to 2, UnifiedStatusFilter.ATTENTION to 1,
                    UnifiedStatusFilter.RUNNING to 1, UnifiedStatusFilter.QUEUED to 0, UnifiedStatusFilter.IDLE to 0,
                    UnifiedStatusFilter.DONE to 0, UnifiedStatusFilter.FAILED to 1
                ),
                computeStatusCounts(catalog, filters)
            )
            assertEquals(listOf("codex" to 1, "claude" to 1),
                computeToolFacets(catalog, filters).map { it.key to it.count })
            assertEquals(listOf("Atlas" to 1, "Beacon" to 1),
                computeProjectFacets(catalog, filters).map { it.name to it.count })
            assertEquals(0, computeToolFacets(catalog, filters.copy(agentFilter = "shell")).single { it.key == "shell" }.count)
            assertEquals(UnifiedProjectFacet("Missing", 0),
                computeProjectFacets(catalog, filters.copy(projectFilter = "Missing")).first())
            assertEquals(listOf("task:todo"), filterItems(catalog, UnifiedFilterState(projectFilter = "__todo__")).map { it.uid })
        }
    }

    @Test
    fun projectFacetsUseRunningBeforeRecencyAndOmitUnnamedProjects() {
        val catalog = build(tasks = listOf(
            task("active", status = "running", project = "Run", updatedAt = now - 100),
            task("queued", project = "Run", updatedAt = now - 90),
            task("new", status = "done", project = "New", updatedAt = now),
            task("older", status = "done", project = "Older", updatedAt = now - 20),
            task("unnamed", status = "running"),
            todo("todo")
        ))
        val facets = UnifiedTaskCatalog.computeProjectFacets(catalog, UnifiedFilterState())
        assertEquals(listOf("Run", "New", "Older"), facets.map { it.name })
        assertEquals(UnifiedProjectFacet("Run", 2, 1, now - 90), facets.first())
    }

    @Test
    fun primaryTabsSplitApprovalsFailuresBlockedSessionsRunningQueuedAndTodos() {
        val catalog = build(
            nodes = listOf(node("mac", local("blocked").copy(blocked = true), local("running", status = "running"), local("idle"))),
            tasks = listOf(
                task("approval", status = "waiting_approval"),
                task("failed", status = "blocked"),
                task("review", status = "pending_review"),
                task("confirm", status = "pending_confirm"),
                task("running", status = "running"),
                task("queued"),
                task("done", status = "done", updatedAt = dayStart - 1),
                task("cancelled", status = "cancelled"),
                todo("open"),
                todo("finished", status = "done")
            )
        )

        with(UnifiedTaskCatalog) {
            val attention = buildTabGroups(UnifiedPrimaryTab.ATTENTION, catalog)
            assertEquals(listOf("待你审批", "执行失败 · 需重试", "待验收与待派发", "阻塞会话"), attention.map { it.title })
            assertEquals(
                listOf(listOf("task:approval"), listOf("task:failed"), listOf("task:review", "task:confirm"), listOf("ag:mac:blocked")),
                attention.map { it.uids() }
            )
            val active = buildTabGroups(UnifiedPrimaryTab.ACTIVE, catalog)
            assertEquals(listOf("正在执行", "排队等待"), active.map { it.title })
            assertEquals(setOf("ag:mac:running", "task:running"), active.first().uids().toSet())
            assertEquals(listOf("task:queued"), active.last().uids())

            val todos = buildTabGroups(UnifiedPrimaryTab.TODO, catalog)
            assertEquals(listOf("待完成", "已完成待办"), todos.map { it.title })
            assertEquals(listOf(listOf("task:open"), listOf("task:finished")), todos.map { it.uids() })
            assertTrue(todos.last().defaultCollapsed)
            assertFalse(buildTabGroups(UnifiedPrimaryTab.TODO, catalog.filter { it.statusDetail != "todo" }).single().defaultCollapsed)

            val done = buildTabGroups(UnifiedPrimaryTab.DONE, catalog)
            assertEquals(listOf("今天", "昨天"), done.map { it.title })
            assertEquals(listOf(listOf("task:finished"), listOf("task:done")), done.map { it.uids() })
        }
    }

    @Test
    fun buildUnifiedItemsFoldsDelegatedChildrenBubblesStatusAndSupportsToolExpansion() {
        val parent = local("agy-parent", title = "落地任务关系视图", agent = "antigravity", status = "idle")
            .copy(updatedAt = now - 600)
        val runningCodex = local("codex_child1", title = "实现 Daemon 关系发现", agent = "codex", status = "running")
            .copy(
                parentId = "agy-parent",
                parentAgent = "antigravity",
                relationKind = "delegated",
                delegationTag = "codex-relations",
                updatedAt = now - 10
            )
        val idleCodex = local("codex_child2", title = "补齐协议单测", agent = "codex", status = "idle")
            .copy(
                parentId = "agy-parent",
                parentAgent = "antigravity",
                relationKind = "delegated",
                updatedAt = now - 300
            )
        val grandChild = local("codex_grand1", title = "代码审查子代理", agent = "codex", status = "idle")
            .copy(
                parentId = "codex_child1",
                parentAgent = "codex",
                relationKind = "subagent",
                updatedAt = now - 120
            )
        // Self-cycle guard
        val cyclic = local("agy-cycle", title = "循环保护会话", agent = "antigravity", status = "idle")
            .copy(parentId = "agy-cycle")

        val catalog = build(nodes = listOf(node("mac", parent, runningCodex, idleCodex, grandChild, cyclic)))
        assertEquals(setOf("ag:mac:agy-parent", "ag:mac:agy-cycle"), catalog.map { it.uid }.toSet())

        val root = catalog.single { it.uid == "ag:mac:agy-parent" }
        assertEquals(3, root.children.size)
        assertEquals("ag:mac:codex_child1", root.children.first().uid)
        assertEquals("落地任务关系视图", root.children.first().parentTitle)
        // Idle parent bubbles to running because delegated Codex child is running
        assertEquals("running", root.statusBucket)
        assertEquals("running", root.statusDetail)
        assertEquals(now - 10, root.timestamp)
        // Search on child keyword hits parent, while matchesOwnSearch distinguishes child-only hit
        val tokens = UnifiedTaskCatalog.parseSearchTokens("Daemon 关系发现")
        assertTrue(UnifiedTaskCatalog.matchesSearch(root, tokens))
        assertFalse(UnifiedTaskCatalog.matchesOwnSearch(root, tokens))

        val badge = UnifiedTaskCatalog.formatChildRelationBadge(root.children)
        assertEquals("Codex 1/3 执行中", badge?.text)
        assertEquals("running", badge?.tone)

        // Tool view expansion surfaces folded Codex children
        val flat = UnifiedTaskCatalog.expandForToolView(catalog)
        val codexOnly = UnifiedTaskCatalog.filterItems(flat, UnifiedFilterState(agentFilter = "codex"))
        assertEquals(3, codexOnly.size)
        assertTrue(codexOnly.all { it.parentTitle.isNotBlank() })
    }

    @Test
    fun manualStatusOverrideMovesLocalSessionIntoDoneOrAttention() {
        val doneLocal = local("agy-done", title = "Release New App Update", agent = "antigravity", status = "idle")
            .copy(manualStatus = "done", isBlocked = true, blockedReason = "old")
        val attLocal = local("agy-att", title = "跟进上线验收", agent = "antigravity", status = "idle")
            .copy(manualStatus = "attention")
        val catalog = build(nodes = listOf(node("mac", doneLocal, attLocal))).associateBy { it.uid }

        val doneItem = catalog.getValue("ag:mac:agy-done")
        assertEquals("done", doneItem.statusBucket)
        assertEquals("done", doneItem.statusDetail)
        assertEquals("已完成", doneItem.statusLabel)
        assertFalse(doneItem.isAttention)
        assertTrue(UnifiedTaskCatalog.matchesTab(doneItem, UnifiedPrimaryTab.DONE))

        val attItem = catalog.getValue("ag:mac:agy-att")
        assertEquals("attention", attItem.statusBucket)
        assertEquals("待处理", attItem.statusLabel)
        assertTrue(attItem.isAttention)
        assertTrue(UnifiedTaskCatalog.matchesTab(attItem, UnifiedPrimaryTab.ATTENTION))
    }

    @Test
    fun cancelledQueueIsNotACountedCompletion() {
        val catalog = build(tasks = listOf(task("done", status = "done"), task("cancel", status = "cancelled"), todo("memo", status = "done")))
        with(UnifiedTaskCatalog) {
            val completed = completedTasks(catalog)
            assertEquals(listOf("task:done"), completed.map { it.uid })
            assertEquals(completed.size, buildTabGroups(UnifiedPrimaryTab.DONE, completed).sumOf { it.items.size })
            assertEquals(2, computeStatusCounts(catalog, UnifiedFilterState())[UnifiedStatusFilter.DONE])
        }
    }

    @Test
    fun offlineQueueNeverCountsAsExecutingOnHomeOrInFilters() {
        val nodes = listOf(node("other"), node("mac").copy(status = "offline"))
        val queued = task("wait").copy(subtasks = listOf(
            SubTaskDto(id = "old", status = "done"), SubTaskDto(id = "slot", nodeId = "mac")
        ))
        val items = build(nodes, listOf(queued, task("run", status = "running"), task("review", status = "pending_review")))
        with(UnifiedTaskCatalog) {
            val focus = focusGroups(items, emptyList())
            assertEquals(listOf("需你处理", "正在执行", "排队等待"), focus.map { it.title })
            assertEquals(listOf("task:review", "task:run", "task:wait"), focus.flatMap { it.uids() })
            assertEquals(focus.map { it.uids() }, group(items, UnifiedGroupBy.STATUS).map { it.uids() })
            val waiting = focus.last().items.single()
            assertEquals("mac", waiting.machineName)
            assertEquals("slot", waiting.primarySub?.id)
            assertEquals("电脑离线，上线后自动开始", waiting.summaryText)
            assertEquals("task:run", filterItems(items, UnifiedFilterState(statusFilter = UnifiedStatusFilter.RUNNING)).single().uid)
            assertEquals(waiting, filterItems(items, UnifiedFilterState(statusFilter = UnifiedStatusFilter.QUEUED)).single())
            assertEquals("排队等待", focusGroups(listOf(waiting), emptyList()).single().title)
        }
    }

    @Test
    fun onlineQueueDoesNotClaimOfflineAndBlockedItemsAreNotRepeated() {
        val waiting = task("wait").copy(subtasks = listOf(SubTaskDto(nodeId = "mac")))
        val items = build(listOf(node("mac")), listOf(waiting, task("blocked", status = "blocked"), todo("memo")))
        val groups = UnifiedTaskCatalog.focusGroups(items, listOf(BlockerItemDto(taskId = "blocked")))
        assertEquals("任务已排队，等待电脑接收", groups.single().items.single().summaryText)
        assertEquals("等待资源", UnifiedTaskCatalog.queueHint(null, "等待资源"))
    }

    @Test
    fun repliesKeepTheExactTaskSubtaskAndNode() {
        val subs = listOf(SubTaskDto(id = "s1", nodeId = "a"), SubTaskDto(id = "s2", nodeId = "b"))
        val parent = task("t", status = "pending_review").copy(subtasks = subs)
        val msg = ThreadMessageDto(taskId = "t", subTaskId = "s2", nodeId = "b", content = "结果")
        val grouped = UnifiedTaskCatalog.repliesByTask(listOf(parent), listOf(
            msg.copy(nodeId = "a"), msg.copy(taskId = "gone"), msg.copy(subTaskId = "unknown"),
            msg.copy(subTaskId = "s1", nodeId = "a"), msg
        ))
        assertEquals(setOf("t"), grouped.keys)
        assertEquals(listOf("s2", "s1"), grouped.getValue("t").map { it.first.id })
    }

    @Test
    fun sessionShortcutNeedsAnAvailableSessionOrAnExactProbe() {
        val task = task("t", status = "running")
        val sub = SubTaskDto(id = "s", nodeId = "mac", status = "running", agentTool = "auto")
        val nodes = listOf(node("mac"))
        assertFalse(TaskConversationResolver.resolve(task, sub, nodes).available)
        assertFalse(TaskConversationResolver.resolve(task, sub.copy(agentTool = "codex"), nodes).available)
        val probe = TaskConversationResolver.resolve(task, sub.copy(conversationId = "known"), nodes)
        assertTrue(probe.available && probe.needsProbe)
    }

    private fun build(
        nodes: List<NodeDto> = emptyList(),
        tasks: List<TaskDto> = emptyList(),
        approvals: List<ApprovalDto> = emptyList()
    ) = UnifiedTaskCatalog.buildUnifiedItems(nodes, tasks, now, ZoneOffset.UTC, approvals)

    private fun group(items: List<UnifiedTaskItem>, by: UnifiedGroupBy, sort: UnifiedSortBy = UnifiedSortBy.DEFAULT) =
        UnifiedTaskCatalog.groupUnifiedItems(items, by, sort)

    private fun UnifiedTaskGroup.uids() = items.map { it.uid }

    private fun node(id: String, vararg agents: LocalAgentTaskDto) =
        NodeDto(id = id, name = id, status = "idle", localAgents = agents.toList())

    private fun local(id: String, title: String = id, agent: String = "codex", status: String = "idle") =
        LocalAgentTaskDto(id = id, agent = agent, title = title, status = status, updatedAt = now)

    private fun task(
        id: String,
        title: String = id,
        status: String = "queued",
        project: String = "",
        agent: String = "codex",
        executor: String = "cli",
        updatedAt: Long = now,
        createdAt: Long = now - 60
    ) = TaskDto(
        id = id, title = title, projectName = project, kind = "single_agent", status = status, agentTool = agent,
        executorType = executor, updatedAt = updatedAt, createdAt = createdAt
    )

    private fun todo(id: String, title: String = id, status: String = "todo", updatedAt: Long = now) =
        TaskDto(id = id, title = title, status = status, updatedAt = updatedAt)
}
