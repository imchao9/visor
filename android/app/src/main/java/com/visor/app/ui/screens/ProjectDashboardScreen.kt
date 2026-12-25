package com.visor.app.ui.screens

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.AddPhotoAlternate
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import com.visor.app.ui.components.progressWarning
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.visor.app.data.ApprovalDto
import com.visor.app.data.AttachmentDto
import com.visor.app.data.LocalAgentTaskDto
import com.visor.app.data.ProjectDailyBucketDto
import com.visor.app.data.ProjectDetailResponse
import com.visor.app.data.ProjectLocalAgentDto
import com.visor.app.data.ProjectMessageItemDto
import com.visor.app.data.ProjectOverviewItemDto
import com.visor.app.data.ProjectOverviewResponse
import com.visor.app.data.ProjectTodoRunnerDto
import com.visor.app.data.TaskDto
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.ProjectDispatchReceipt
import com.visor.app.ui.ThreadTarget
import com.visor.app.ui.dispatchLabel
import com.visor.app.ui.components.threadTarget
import com.visor.app.ui.components.isManualStopReason
import androidx.compose.foundation.selection.selectable
import com.visor.app.ui.VoiceController
import com.visor.app.ui.components.ConversationFastScrubber
import com.visor.app.ui.components.ImageAttachmentHelper
import com.visor.app.ui.components.ImageAttachmentTray
import com.visor.app.ui.components.VisorMarkdown
import com.visor.app.ui.components.MAX_IMAGE_ATTACHMENTS
import com.visor.app.ui.components.MarkdownDensity
import com.visor.app.ui.components.PendingImageAttachment
import com.visor.app.ui.components.UnifiedTaskCatalog
import com.visor.app.ui.components.rememberDismissKeyboardOnScroll
import com.visor.app.ui.theme.VisorColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlin.math.max

private val ProjYmdFmt: DateTimeFormatter = DateTimeFormatter.ofPattern("yyyy-MM-dd")

@Composable
fun ProjectDashboardScreen(
    drafts: com.visor.app.ui.ComposerDrafts,
    state: VisorUiState,
    showBackButton: Boolean = true,
    onBack: () -> Unit,
    onRefreshOverview: () -> Unit,
    onOpenProject: (String) -> Unit,
    onCloseProject: () -> Unit,
    onRefreshDetail: () -> Unit,
    onJumpToComposer: (ProjectOverviewItemDto) -> Unit,
    onDispatchInProject: (ProjectOverviewItemDto, String, String, String, List<String>, Boolean, (Boolean) -> Unit) -> Unit,
    onTranscribeAudio: (wavBytes: ByteArray, onText: (String) -> Unit, onError: (String) -> Unit) -> Unit = { _, _, _ -> },
    onUploadAttachment: (bytes: ByteArray, fileName: String, mimeType: String, onSuccess: (AttachmentDto) -> Unit, onError: (String) -> Unit) -> Unit = { _, _, _, _, _ -> },
    onDismissDispatchReceipt: () -> Unit = {},
    onDecideApproval: (String, Boolean) -> Unit,
    onConfirmTask: (String) -> Unit,
    onApproveSubTask: (String) -> Unit,
    onRetrySubTask: (String) -> Unit,
    onCancelTask: (String) -> Unit,
    onOpenThread: (ThreadTarget) -> Unit,
    onOpenLocalAgent: (nodeId: String, task: LocalAgentTaskDto) -> Unit,
    onAddProjectTodo: (ProjectOverviewItemDto, String, (Boolean) -> Unit) -> Unit,
    onToggleTodo: (TaskDto) -> Unit = {},
    onExecuteTodo: (String) -> Unit = {},
    onRemoveTodoFromProject: (String) -> Unit = {},
    onDeleteTodo: (String) -> Unit = {},
    onStartTodoRunner: (ProjectOverviewItemDto, String) -> Unit = { _, _ -> },
    onStopTodoRunner: (ProjectOverviewItemDto) -> Unit = {},
    onOpenTaskById: (String) -> Unit = {}
) {
    androidx.activity.compose.BackHandler(enabled = state.activeProjectKey.isNotBlank() || showBackButton) {
        if (state.activeProjectKey.isNotBlank()) onCloseProject() else onBack()
    }
    var overviewQuery by rememberSaveable { mutableStateOf("") }
    if (state.activeProjectKey.isNotBlank()) {
        ProjectDetailView(
            detail = state.activeProjectDetail,
            loading = state.loadingProjectDetail,
            drafts = drafts,
            projectKey = state.activeProjectKey,
            targetLabel = state.activeProjectDetail?.project?.dispatchLabel(state.nodes).orEmpty(),
            approvals = state.activeProjectDetail?.pendingProjectApprovals(state.pendingApprovals).orEmpty(),
            reviewingIds = state.reviewingIds,
            onConfirmTask = onConfirmTask,
            transcribingVoice = state.transcribingVoice,
            defaultForceNewSession = state.forceNewSession,
            lastDispatchReceipt = state.lastProjectDispatchReceipt,
            onBack = onCloseProject,
            onRefresh = onRefreshDetail,
            onDispatch = onDispatchInProject,
            onTranscribeAudio = onTranscribeAudio,
            onUploadAttachment = onUploadAttachment,
            onDismissDispatchReceipt = onDismissDispatchReceipt,
            onAddProjectTodo = onAddProjectTodo,
            onToggleTodo = onToggleTodo,
            onExecuteTodo = onExecuteTodo,
            onRemoveTodoFromProject = onRemoveTodoFromProject,
            onDeleteTodo = onDeleteTodo,
            onStartTodoRunner = onStartTodoRunner,
            onStopTodoRunner = onStopTodoRunner,
            onOpenTaskById = onOpenTaskById,
            onDecideApproval = onDecideApproval,
            onApproveSubTask = onApproveSubTask,
            onRetrySubTask = onRetrySubTask,
            onCancelTask = onCancelTask,
            onOpenThread = onOpenThread,
            onOpenLocalAgent = onOpenLocalAgent
        )
    } else {
        ProjectOverviewView(
            overview = state.projectsOverview,
            loading = state.loadingProjects,
            showBackButton = showBackButton,
            searchQuery = overviewQuery,
            onSearchChange = { overviewQuery = it },
            onBack = onBack,
            onRefresh = onRefreshOverview,
            onOpenProject = onOpenProject,
            onJumpToComposer = onJumpToComposer
        )
    }
}

@Composable
private fun projectHealthStyle(health: String): Triple<String, Color, Color> = when (health) {
    "blocked" -> Triple("需立即处理", VisorColors.CoralSoft, VisorColors.Coral)
    "attention" -> Triple("待你处理", VisorColors.AmberSoft, VisorColors.Amber)
    "running" -> Triple("执行中", VisorColors.PrimarySoft, VisorColors.Primary)
    "healthy" -> Triple("进展正常", VisorColors.EmeraldSoft, VisorColors.Emerald)
    else -> Triple("暂无任务", VisorColors.SurfaceMuted, VisorColors.TextSecondary)
}

@Composable
private fun ProjectOverviewView(
    overview: ProjectOverviewResponse?,
    loading: Boolean,
    showBackButton: Boolean = true,
    searchQuery: String,
    onSearchChange: (String) -> Unit,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onOpenProject: (String) -> Unit,
    onJumpToComposer: (ProjectOverviewItemDto) -> Unit
) {
    var filter by rememberSaveable { mutableStateOf("all") } // all | attention | running
    var showAllIdle by rememberSaveable { mutableStateOf(false) }
    val scrollConnection = rememberDismissKeyboardOnScroll(LocalFocusManager.current)

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        val summary = overview?.summary
        val allProjects = overview?.projects.orEmpty()
        val activeCount = summary?.activeProjects ?: allProjects.count {
            it.runningCount + it.localAgentRunningCount > 0 || it.attentionCount > 0 || it.totalTaskCount > 0 || it.localAgentCount > 0
        }

        // Apple Large Title Header (zero redundant back arrow when shown as bottom Tab)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = if (showBackButton) 8.dp else 20.dp, end = 12.dp, top = 14.dp, bottom = 8.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            if (showBackButton) {
                IconButton(onClick = onBack) {
                    Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回", tint = VisorColors.TextPrimary)
                }
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "项目",
                    fontSize = if (showBackButton) 20.sp else 28.sp,
                    fontWeight = FontWeight.Bold,
                    letterSpacing = (-0.5).sp,
                    color = VisorColors.TextPrimary
                )
                val subLine = when {
                    allProjects.isEmpty() -> "同步电脑工作区后自动呈现"
                    activeCount > 0 -> "$activeCount 个活跃 · 共 ${allProjects.size} 个"
                    else -> "共 ${allProjects.size} 个工作区"
                }
                Text(subLine, fontSize = 12.sp, color = VisorColors.TextMuted)
            }
            IconButton(onClick = onRefresh) {
                if (loading) {
                    CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = VisorColors.Primary)
                } else {
                    Icon(Icons.Default.Refresh, contentDescription = "刷新", tint = VisorColors.TextSecondary)
                }
            }
        }

        if (overview == null && loading) {
            Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator(color = VisorColors.Primary)
            }
            return
        }

        val tokens = remember(searchQuery) { UnifiedTaskCatalog.parseSearchTokens(searchQuery) }
        val searched = remember(allProjects, tokens) {
            if (tokens.isEmpty()) allProjects else allProjects.filter { project ->
                val text = listOf(project.name, project.path, project.latestTitle, project.latestActivity)
                    .joinToString(" ").lowercase()
                tokens.all { it in text }
            }
        }
        val filtered = remember(searched, filter) {
            when (filter) {
                "attention" -> searched.filter { it.needsAttention() }
                "running" -> searched.filter { it.runningCount + it.localAgentRunningCount > 0 }
                else -> searched
            }
        }
        val isSearching = tokens.isNotEmpty()
        val (activeList, idleList) = remember(filtered, isSearching, filter) {
            if (isSearching || filter != "all") {
                filtered to emptyList()
            } else {
                val active = filtered.filter { p ->
                    p.runningCount + p.localAgentRunningCount > 0 ||
                        p.needsAttention() || p.queuedCount > 0 ||
                        p.totalTaskCount > 0 ||
                        p.todoOpenCount > 0 ||
                        (p.todoRunner != null && p.todoRunner.status != "stopped") ||
                        p.localAgentCount > 0 ||
                        p.messageCount > 0
                }
                val idle = filtered.filterNot { p -> active.any { it.key == p.key } }
                if (active.isEmpty()) filtered.take(8) to filtered.drop(8)
                else active to idle
            }
        }

        LazyColumn(
            modifier = Modifier.fillMaxSize().nestedScroll(scrollConnection),
            contentPadding = PaddingValues(horizontal = 16.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            item(key = "project_overview_search") {
                CatalogSearchField(searchQuery, onSearchChange, "搜索项目名或路径…")
            }
            item(key = "project_overview_filters") {
                val attCnt = searched.count { it.needsAttention() }
                val runCnt = searched.count { it.runningCount + it.localAgentRunningCount > 0 }
                AppleSegmentedControl(
                    options = listOf(
                        AppleSegmentOption("all", "全部", searched.size),
                        AppleSegmentOption("running", "进行中", runCnt),
                        AppleSegmentOption("attention", "需处理", attCnt, highlightDot = attCnt > 0)
                    ),
                    selectedKey = filter,
                    onSelect = { filter = it }
                )
            }

            if (filtered.isEmpty()) {
                item(key = "empty_projects") {
                    VisorCard(modifier = Modifier.fillMaxWidth()) {
                        Column(
                            modifier = Modifier.fillMaxWidth().padding(24.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Text("没有匹配的项目", fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                            if (tokens.isNotEmpty()) {
                                TextButton(onClick = { onSearchChange("") }) { Text("清空搜索") }
                            }
                        }
                    }
                }
            } else {
                if (activeList.isNotEmpty()) {
                    if (idleList.isNotEmpty()) {
                        item(key = "hdr_active_projects") {
                            Text(
                                text = "活跃与近期（${activeList.size}）",
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.TextMuted,
                                modifier = Modifier.padding(start = 4.dp, top = 2.dp)
                            )
                        }
                    }
                    item(key = "active_projects_group") {
                        VisorCard(modifier = Modifier.fillMaxWidth()) {
                            Column(modifier = Modifier.fillMaxWidth()) {
                                activeList.forEachIndexed { idx, proj ->
                                    if (idx > 0) {
                                        HorizontalDivider(
                                            color = VisorColors.CardBorder.copy(alpha = 0.65f),
                                            thickness = 0.5.dp,
                                            modifier = Modifier.padding(start = 32.dp)
                                        )
                                    }
                                    CompactProjectRow(
                                        project = proj,
                                        onOpen = { onOpenProject(proj.key) },
                                        onDispatch = { onJumpToComposer(proj) }
                                    )
                                }
                            }
                        }
                    }
                }

                if (idleList.isNotEmpty()) {
                    item(key = "idle_projects_toggle") {
                        VisorCard(
                            modifier = Modifier.fillMaxWidth(),
                            onClick = { showAllIdle = !showAllIdle }
                        ) {
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(horizontal = 14.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(
                                    text = if (showAllIdle) "收起其余 ${idleList.size} 个空闲项目" else "展开其余 ${idleList.size} 个空闲项目",
                                    fontSize = 13.5.sp,
                                    fontWeight = FontWeight.Medium,
                                    color = VisorColors.TextSecondary,
                                    modifier = Modifier.weight(1f)
                                )
                                Text(
                                    text = if (showAllIdle) "收起" else "展开 ›",
                                    fontSize = 12.5.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.Primary
                                )
                            }
                        }
                    }
                    if (showAllIdle) {
                        item(key = "idle_projects_group") {
                            VisorCard(modifier = Modifier.fillMaxWidth()) {
                                Column(modifier = Modifier.fillMaxWidth()) {
                                    idleList.forEachIndexed { idx, proj ->
                                        if (idx > 0) {
                                            HorizontalDivider(
                                                color = VisorColors.CardBorder.copy(alpha = 0.65f),
                                                thickness = 0.5.dp,
                                                modifier = Modifier.padding(start = 32.dp)
                                            )
                                        }
                                        CompactProjectRow(
                                            project = proj,
                                            onOpen = { onOpenProject(proj.key) },
                                            onDispatch = { onJumpToComposer(proj) }
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun CompactProjectRow(
    project: ProjectOverviewItemDto,
    onOpen: () -> Unit,
    onDispatch: () -> Unit
) {
    val (_, _, dotFg) = projectHealthStyle(project.health)
    val totalRun = project.runningCount + project.localAgentRunningCount
    val runner = project.todoRunner
    val statuses = buildList {
        if (project.waitingApprovalCount > 0) add("待审批 ${project.waitingApprovalCount}" to VisorColors.Coral)
        if (project.failedCount > 0) add("失败 ${project.failedCount}" to VisorColors.Coral)
        if (project.pendingReviewCount > 0) add("待验收 ${project.pendingReviewCount}" to VisorColors.Amber)
        if (project.pendingConfirmCount > 0) add("待派发 ${project.pendingConfirmCount}" to VisorColors.Primary)
        if (isEmpty() && project.needsAttention()) add("需处理" to VisorColors.Coral)
        if (runner?.status == "paused") add("队列已暂停" to VisorColors.Amber)
        if (totalRun > 0) add("执行中 $totalRun" to VisorColors.Primary)
        if (project.queuedCount > 0) add("排队 ${project.queuedCount}" to VisorColors.TextSecondary)
        if (project.todoOpenCount > 0) add("待办 ${project.todoOpenCount}" to VisorColors.Primary)
        if (runner?.status == "running") add("待办执行中" to VisorColors.Primary)
        if (runner?.status == "watching") add("持续监听待办" to VisorColors.Emerald)
    }
    val statusBadge = statuses.firstOrNull() ?: when {
        project.localAgentCount > 0 -> "${project.localAgentCount} 会话" to VisorColors.TextMuted
        project.doneCount > 0 -> "${project.doneCount} 已完成" to VisorColors.TextMuted
        else -> "" to VisorColors.TextMuted
    }
    val subtitle = if (runner != null && runner.status in setOf("running", "paused") && runner.lastMessage.isNotBlank()) {
        runner.lastMessage
    } else {
        project.latestActivity.ifBlank {
            project.nodeNames.firstOrNull().orEmpty().ifBlank {
                project.path.substringAfterLast('/').takeIf { it.isNotBlank() && it != project.name }.orEmpty()
            }
        }
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onOpen)
            .padding(horizontal = 14.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Box(
            modifier = Modifier
                .size(7.5.dp)
                .clip(CircleShape)
                .background(if (totalRun > 0 || project.attentionCount > 0 || project.health == "blocked") dotFg else VisorColors.Offline.copy(alpha = 0.55f))
        )
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(
                    text = project.name,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                if (statusBadge.first.isNotBlank()) {
                    Text(
                        text = statusBadge.first,
                        fontSize = 11.5.sp,
                        fontWeight = if (totalRun > 0 || project.attentionCount > 0) FontWeight.SemiBold else FontWeight.Normal,
                        color = statusBadge.second,
                        maxLines = 1
                    )
                }
            }
            val progress = statuses.drop(1).map { it.first }
            if (progress.isNotEmpty()) {
                Text(progress.joinToString(" · "), fontSize = 12.sp, color = VisorColors.TextSecondary,
                    maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            if (subtitle.isNotBlank()) {
                Text(
                    text = subtitle,
                    fontSize = 12.sp,
                    color = VisorColors.TextMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
            }
        }
        Text(
            text = "发任务",
            fontSize = 11.5.sp,
            fontWeight = FontWeight.SemiBold,
            color = VisorColors.Primary,
            modifier = Modifier
                .clip(RoundedCornerShape(999.dp))
                .background(VisorColors.PrimarySoft)
                .clickable(onClick = onDispatch)
                .padding(horizontal = 9.dp, vertical = 4.dp)
        )
        Icon(
            imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
            contentDescription = null,
            tint = VisorColors.TextMuted.copy(alpha = 0.7f),
            modifier = Modifier.size(16.dp)
        )
    }
}

@Composable
private fun ProjectKpiTile(
    value: String,
    label: String,
    valueColor: Color,
    modifier: Modifier = Modifier
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(13.dp))
            .background(VisorColors.CardBg)
            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(13.dp))
            .padding(horizontal = 10.dp, vertical = 10.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(2.dp)
    ) {
        Text(value, fontSize = 18.sp, fontWeight = FontWeight.Bold, color = valueColor)
        Text(label, fontSize = 10.5.sp, color = VisorColors.TextMuted, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
private fun ChartLegendDot(label: String, color: Color) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Box(modifier = Modifier.size(7.dp).clip(RoundedCornerShape(2.dp)).background(color))
        Text(label, fontSize = 11.sp, color = VisorColors.TextSecondary)
    }
}

@Composable
private fun ProjectStackedBarRow(
    project: ProjectOverviewItemDto,
    onClick: () -> Unit
) {
    val (_, _, dotFg) = projectHealthStyle(project.health)
    val done = project.doneCount
    val run = project.runningCount + project.localAgentRunningCount
    val fail = project.failedCount
    val att = max(0, project.attentionCount - fail)
    val queued = project.queuedCount
    val total = done + run + att + fail + queued

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(vertical = 5.dp, horizontal = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Box(modifier = Modifier.size(7.dp).clip(CircleShape).background(dotFg))
        Text(
            text = project.name,
            fontSize = 12.5.sp,
            fontWeight = FontWeight.SemiBold,
            color = VisorColors.TextPrimary,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.width(86.dp)
        )
        Row(
            modifier = Modifier
                .weight(1f)
                .height(9.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(VisorColors.SurfaceMuted)
        ) {
            if (total > 0) {
                if (done > 0) Box(Modifier.weight(done.toFloat()).fillMaxHeight().background(VisorColors.Emerald))
                if (run > 0) Box(Modifier.weight(run.toFloat()).fillMaxHeight().background(VisorColors.Primary))
                if (att > 0) Box(Modifier.weight(att.toFloat()).fillMaxHeight().background(VisorColors.Amber))
                if (fail > 0) Box(Modifier.weight(fail.toFloat()).fillMaxHeight().background(VisorColors.Coral))
                if (queued > 0) Box(Modifier.weight(queued.toFloat()).fillMaxHeight().background(VisorColors.TextMuted.copy(alpha = 0.45f)))
            }
        }
        Text(
            text = if (total > 0) "${project.progressPercent}%" else "—",
            fontSize = 11.5.sp,
            fontWeight = FontWeight.SemiBold,
            color = VisorColors.TextPrimary,
            modifier = Modifier.width(34.dp),
            textAlign = TextAlign.End
        )
        Text(
            text = "${project.messageCount}讯",
            fontSize = 10.5.sp,
            color = VisorColors.TextMuted
        )
    }
}

@Composable
private fun DailyPulseBarChart(
    series: List<ProjectDailyBucketDto>,
    mode: String, // portfolio | messages
    selectedDate: String,
    onSelectDate: (String) -> Unit
) {
    val maxVal = max(
        1,
        series.maxOfOrNull { d ->
            if (mode == "messages") max(d.userMsgCount, max(d.agentMsgCount, d.messageCount - d.userMsgCount))
            else max(d.messageCount, d.doneCount)
        } ?: 1
    )

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .height(108.dp),
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        verticalAlignment = Alignment.Bottom
    ) {
        series.forEach { d ->
            val isSel = selectedDate.isNotBlank() && selectedDate == d.date
            val leftVal = if (mode == "messages") d.userMsgCount else d.messageCount
            val rightVal = if (mode == "messages") max(d.agentMsgCount, d.messageCount - d.userMsgCount) else d.doneCount
            val leftColor = if (mode == "messages") VisorColors.InkButtonBg else VisorColors.Primary
            val rightColor = if (mode == "messages") VisorColors.Primary else VisorColors.Emerald

            val leftFrac = if (leftVal > 0) (leftVal.toFloat() / maxVal).coerceIn(0.12f, 1f) else 0f
            val rightFrac = if (rightVal > 0) (rightVal.toFloat() / maxVal).coerceIn(0.12f, 1f) else 0f

            Column(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxHeight()
                    .clip(RoundedCornerShape(8.dp))
                    .background(if (isSel) VisorColors.PrimarySoft else Color.Transparent)
                    .clickable(enabled = mode == "messages") { onSelectDate(d.date) }
                    .padding(horizontal = 2.dp, vertical = 4.dp),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.Bottom
            ) {
                if (mode == "messages" && d.doneCount > 0) {
                    Box(modifier = Modifier.size(6.dp).clip(CircleShape).background(VisorColors.Emerald))
                    Spacer(Modifier.height(2.dp))
                }
                Row(
                    modifier = Modifier.weight(1f).fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(3.dp, Alignment.CenterHorizontally),
                    verticalAlignment = Alignment.Bottom
                ) {
                    Box(
                        modifier = Modifier
                            .width(9.dp)
                            .fillMaxHeight(leftFrac)
                            .clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp))
                            .background(leftColor.copy(alpha = 0.88f))
                    )
                    Box(
                        modifier = Modifier
                            .width(9.dp)
                            .fillMaxHeight(rightFrac)
                            .clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp))
                            .background(rightColor.copy(alpha = 0.88f))
                    )
                }
                Spacer(Modifier.height(4.dp))
                Text(
                    text = d.label.ifBlank { d.date.takeLast(5) },
                    fontSize = 10.sp,
                    fontWeight = if (isSel || d.label == "今天") FontWeight.Bold else FontWeight.Normal,
                    color = if (isSel) VisorColors.Primary else VisorColors.TextMuted,
                    maxLines = 1
                )
            }
        }
    }
}

@Composable
private fun ProjectOverviewCard(
    project: ProjectOverviewItemDto,
    onOpen: () -> Unit,
    onDispatch: () -> Unit
) {
    val (hLabel, hBg, hFg) = projectHealthStyle(project.health)
    val totalRun = project.runningCount + project.localAgentRunningCount
    val activeScope = max(0, project.totalTaskCount - project.cancelledCount)

    VisorCard(modifier = Modifier.fillMaxWidth(), onClick = onOpen) {
        Column(
            modifier = Modifier.padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Box(modifier = Modifier.size(8.dp).clip(CircleShape).background(hFg))
                Spacer(Modifier.width(7.dp))
                Text(
                    text = project.name,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(hBg)
                        .padding(horizontal = 8.dp, vertical = 3.dp)
                ) {
                    Text(hLabel, fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = hFg)
                }
            }

            // Progress bar + stats
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .height(6.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.SurfaceMuted)
                ) {
                    val frac = (project.progressPercent / 100f).coerceIn(0f, 1f)
                    Box(
                        modifier = Modifier
                            .fillMaxHeight()
                            .fillMaxWidth(frac)
                            .background(if (project.health == "blocked") VisorColors.Coral else if (project.health == "healthy") VisorColors.Emerald else VisorColors.Primary)
                    )
                }
                Spacer(Modifier.width(10.dp))
                Text(
                    text = if (activeScope > 0) "${project.doneCount}/$activeScope (${project.progressPercent}%)" else "本机 ${project.localAgentCount} 会话",
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextSecondary
                )
            }

            Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                if (totalRun > 0) Text("执行中 $totalRun", fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Primary)
                if (project.waitingApprovalCount > 0) Text("待审批 ${project.waitingApprovalCount}", fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Amber)
                if (project.failedCount > 0) Text("失败 ${project.failedCount}", fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Coral)
                Text("消息 ${project.messageCount}", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                if (project.nodeNames.isNotEmpty()) {
                    Text(project.nodeNames.first(), fontSize = 11.5.sp, color = VisorColors.TextMuted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }

            if (project.latestActivity.isNotBlank()) {
                Text(
                    text = project.latestActivity,
                    fontSize = 12.5.sp,
                    lineHeight = 18.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(10.dp))
                        .background(VisorColors.CanvasBg)
                        .padding(horizontal = 10.dp, vertical = 7.dp)
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(
                    modifier = Modifier.clickable(onClick = onOpen),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text("进展与消息详情", fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Primary)
                    Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, contentDescription = null, tint = VisorColors.Primary, modifier = Modifier.size(16.dp))
                }
                OutlinedButton(
                    onClick = onDispatch,
                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                    modifier = Modifier.height(30.dp),
                    shape = RoundedCornerShape(999.dp)
                ) {
                    Text("+ 发任务", fontSize = 11.5.sp, color = VisorColors.TextPrimary)
                }
            }
        }
    }
}

@Composable
private fun ProjectDetailView(
    targetLabel: String,
    approvals: List<ApprovalDto>,
    reviewingIds: Set<String>,
    onConfirmTask: (String) -> Unit,
    detail: ProjectDetailResponse?,
    loading: Boolean,
    drafts: com.visor.app.ui.ComposerDrafts,
    projectKey: String,
    transcribingVoice: Boolean,
    defaultForceNewSession: Boolean,
    lastDispatchReceipt: ProjectDispatchReceipt?,
    onBack: () -> Unit,
    onRefresh: () -> Unit,
    onDispatch: (ProjectOverviewItemDto, String, String, String, List<String>, Boolean, (Boolean) -> Unit) -> Unit,
    onTranscribeAudio: (wavBytes: ByteArray, onText: (String) -> Unit, onError: (String) -> Unit) -> Unit,
    onUploadAttachment: (bytes: ByteArray, fileName: String, mimeType: String, onSuccess: (AttachmentDto) -> Unit, onError: (String) -> Unit) -> Unit,
    onDismissDispatchReceipt: () -> Unit,
    onAddProjectTodo: (ProjectOverviewItemDto, String, (Boolean) -> Unit) -> Unit,
    onToggleTodo: (TaskDto) -> Unit,
    onExecuteTodo: (String) -> Unit,
    onRemoveTodoFromProject: (String) -> Unit,
    onDeleteTodo: (String) -> Unit,
    onStartTodoRunner: (ProjectOverviewItemDto, String) -> Unit,
    onStopTodoRunner: (ProjectOverviewItemDto) -> Unit,
    onOpenTaskById: (String) -> Unit,
    onDecideApproval: (String, Boolean) -> Unit,
    onApproveSubTask: (String) -> Unit,
    onRetrySubTask: (String) -> Unit,
    onCancelTask: (String) -> Unit,
    onOpenThread: (ThreadTarget) -> Unit,
    onOpenLocalAgent: (nodeId: String, task: LocalAgentTaskDto) -> Unit
) {
    val context = LocalContext.current
    val focusManager = LocalFocusManager.current
    val scope = rememberCoroutineScope()
    val listState = rememberLazyListState()
    var subTab by rememberSaveable(projectKey) { mutableStateOf("conversations") } // conversations | todos
    val draft = drafts.project(projectKey, subTab == "todos")
    val sending = draft.sending
    var inputText by draft::text
    var preferredTool by draft::tool
    var forceNewSession by rememberSaveable(projectKey) { mutableStateOf(defaultForceNewSession) }
    var showToolPicker by remember { mutableStateOf(false) }
    var runnerTool by remember { mutableStateOf("auto") }
    val pendingImages = draft.images
    var attachError by remember(draft) { mutableStateOf("") }
    var isVoiceListening by remember { mutableStateOf(false) }
    var voiceHint by remember { mutableStateOf("") }

    val proj = detail?.project
    val allTodos = detail?.todos.orEmpty()
    val openTodos = remember(allTodos) { allTodos.filter { it.status != "done" && it.status != "cancelled" } }
    val doneTodos = remember(allTodos) { allTodos.filter { it.status == "done" } }
    val todoRunner = detail?.todoRunner ?: proj?.todoRunner
    val entries = remember(detail?.tasks, detail?.localAgents) { detail?.let(::projectEntries).orEmpty() }
    var filter by rememberSaveable(projectKey) { mutableStateOf(ProjectFilter.ALL) }
    val pendingApprovals = if (filter == ProjectFilter.ALL || filter == ProjectFilter.ACTION) approvals else emptyList()
    val unifiedConversations = remember(entries, filter) {
        if (filter == ProjectFilter.ALL) entries else entries.filter { it.filter == filter }
    }
    val resume = entries.firstOrNull { it.resumable }?.takeIf { filter == ProjectFilter.ALL }
    fun openEntry(entry: ProjectConvEntry) {
        when (entry) {
            is ProjectConvEntry.AgentEntry -> onOpenLocalAgent(entry.agent.nodeId, entry.agent.toLocalAgentTask())
            is ProjectConvEntry.TaskEntry -> {
                val sub = entry.sub
                if (sub != null && sub.nodeId.isNotBlank() && sub.id.isNotBlank()) {
                    onOpenThread(sub.threadTarget(entry.task.id))
                } else if (entry.status != "pending_confirm") onOpenTaskById(entry.task.id)
            }
        }
    }

    val startUploadImage: (PendingImageAttachment) -> Unit = { item ->
        onUploadAttachment(
            item.bytes,
            item.name,
            item.mimeType,
            { uploaded ->
                val idx = pendingImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    pendingImages[idx] = pendingImages[idx].uploaded(uploaded.id)
                }
            },
            { err ->
                val idx = pendingImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    pendingImages[idx] = pendingImages[idx].copy(status = "error", error = err)
                }
                attachError = err
            }
        )
    }

    val photoPickerLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickMultipleVisualMedia(MAX_IMAGE_ATTACHMENTS)
    ) { uris ->
        if (uris.isEmpty()) return@rememberLauncherForActivityResult
        attachError = ""
        scope.launch {
            for (uri in uris) {
                if (pendingImages.size >= MAX_IMAGE_ATTACHMENTS) {
                    attachError = "单次最多附加 $MAX_IMAGE_ATTACHMENTS 张图片"
                    break
                }
                val prep = withContext(Dispatchers.IO) { ImageAttachmentHelper.prepareFromUri(context, uri) }
                prep.onSuccess { payload ->
                    val item = PendingImageAttachment(
                        name = payload.name,
                        mimeType = payload.mimeType,
                        bytes = payload.bytes,
                        previewBitmap = payload.previewBitmap,
                        status = "uploading"
                    )
                    pendingImages.add(item)
                    startUploadImage(item)
                }.onFailure { e ->
                    attachError = e.message ?: "读取图片失败"
                }
            }
        }
    }

    val voiceController = remember(context, draft) {
        VoiceController(
            context = context,
            onListeningChanged = { isVoiceListening = it },
            onVolumeChanged = {},
            onAudioCaptured = { wav ->
                voiceHint = ""
                onTranscribeAudio(
                    wav,
                    draft.voiceResult(),
                    { err -> voiceHint = err }
                )
            },
            onError = { err -> voiceHint = err }
        )
    }

    DisposableEffect(voiceController) {
        onDispose { draft.invalidateVoice(); voiceController.destroy() }
    }

    val audioPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) voiceController.startListening()
        else voiceHint = "需要麦克风权限才能语音输入"
    }

    val startVoiceCapture: () -> Unit = {
        voiceHint = ""
        val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        if (granted) voiceController.startListening()
        else audioPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
    }

    val toolDisplayLabel: (String) -> String = { code ->
        when (code) {
            "antigravity" -> "Antigravity"
            "codex" -> "Codex"
            "gemini_codex" -> "Gemini→Codex"
            "claude" -> "Claude"
            "omp" -> "OMP"
            "muse" -> "Muse"
            "shell" -> "终端"
            else -> "智能自动"
        }
    }

    val submitComposer: () -> Unit = {
        val currentProj = proj
        if (currentProj != null && !sending) {
            val txt = inputText.trim()
            if (subTab == "todos") {
                if (txt.isNotBlank()) {
                    focusManager.clearFocus()
                    draft.submit { onAddProjectTodo(currentProj, txt, it) }
                }
            } else {
                val hasImgs = pendingImages.isNotEmpty()
                when {
                    !hasImgs && txt.isBlank() -> Unit
                    pendingImages.any { it.status == "uploading" } -> attachError = "图片正在上传中，请稍候…"
                    pendingImages.any { it.status == "error" } -> attachError = "有图片上传失败，请重试或移除"
                    else -> {
                        val attIds = pendingImages.mapNotNull { it.attachmentId.takeIf(String::isNotBlank) }
                        attachError = ""
                        showToolPicker = false
                        focusManager.clearFocus()
                        draft.submit { onDispatch(currentProj, txt, preferredTool, "auto", attIds, forceNewSession, it) }
                    }
                }
            }
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        // Clean Project Header (name + compact path + health pill + refresh)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 8.dp, vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            IconButton(onClick = onBack) {
                Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回项目列表", tint = VisorColors.TextPrimary)
            }
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = proj?.name?.ifBlank { "项目详情" } ?: "项目详情",
                    fontSize = 18.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                val pathHint = listOfNotNull(
                    proj?.nodeNames?.distinct()?.let { if (it.size > 1) "${it.size} 台电脑" else it.firstOrNull() },
                    proj?.path?.takeIf { it.isNotBlank() }?.let { compactProjectPath(it) }
                ).joinToString(" · ")
                if (pathHint.isNotBlank()) {
                    Text(
                        text = pathHint,
                        fontSize = 11.sp,
                        color = VisorColors.TextMuted,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                }
            }
            if (proj != null) {
                val (hLabel, hBg, hFg) = projectHealthStyle(proj.health)
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(hBg)
                        .padding(horizontal = 8.dp, vertical = 3.dp)
                ) {
                    Text(hLabel, fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = hFg)
                }
            }
            IconButton(onClick = onRefresh) {
                if (loading) {
                    CircularProgressIndicator(modifier = Modifier.size(18.dp), strokeWidth = 2.dp, color = VisorColors.Primary)
                } else {
                    Icon(Icons.Default.Refresh, contentDescription = "刷新", tint = VisorColors.TextSecondary)
                }
            }
        }
        HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)

        // Main Scrollable Feed (weight 1f so bottom composer stays strictly pinned above IME!)
        val dismissKeyboardOnScroll = rememberDismissKeyboardOnScroll(focusManager)
        val activeReceipt = lastDispatchReceipt?.takeIf { proj != null && it.projectKey == proj.key }
        val convHeaderCount = 2 + (if (activeReceipt != null) 1 else 0) + pendingApprovals.size +
            (if (resume != null) 1 else 0)
        var seenReceipt by rememberSaveable(projectKey) { mutableStateOf<Long?>(null) }
        LaunchedEffect(activeReceipt?.id) {
            if (activeReceipt != null && activeReceipt.id != seenReceipt) {
                seenReceipt = activeReceipt.id
                subTab = "conversations"
                filter = ProjectFilter.ALL
                listState.scrollToItem(0)
            }
        }

        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxSize()
                    .nestedScroll(dismissKeyboardOnScroll),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                if (proj == null) {
                    item(key = "proj_loading") {
                        Box(modifier = Modifier.fillMaxWidth().padding(48.dp), contentAlignment = Alignment.Center) {
                            if (loading) CircularProgressIndicator(color = VisorColors.Primary)
                            else TextButton(onClick = onRefresh) { Text("项目未加载，点此重试") }
                        }
                    }
                } else {
                    // Minimal 2-Tab Switcher: 对话 vs 待办 (removed redundant "消息流"!)
                    item(key = "project_subtab_switcher") {
                        AppleSegmentedControl(
                            options = listOf(
                                AppleSegmentOption(
                                    "conversations",
                                    "对话",
                                    entries.size,
                                    highlightDot = approvals.isNotEmpty() || entries.any { it.filter == ProjectFilter.ACTION }
                                ),
                                AppleSegmentOption(
                                    "todos",
                                    "待办",
                                    openTodos.size,
                                    highlightDot = todoRunner?.status == "running"
                                )
                            ),
                            selectedKey = subTab,
                            onSelect = { subTab = it; scope.launch { listState.scrollToItem(0) } }
                        )
                    }

                    if (subTab == "conversations") {
                        item(key = "project_filters") {
                            Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                ProjectFilter.entries.forEach { option ->
                                    val count = if (option == ProjectFilter.ALL) entries.size else entries.count { it.filter == option }
                                    if (count > 0 || filter == option || option == ProjectFilter.ALL) {
                                        val selected = option == filter
                                        Text("${option.label} $count", fontSize = 12.sp, fontWeight = FontWeight.Medium,
                                            color = if (selected) VisorColors.InkButtonFg else VisorColors.TextSecondary,
                                            modifier = Modifier.clip(RoundedCornerShape(99.dp))
                                                .background(if (selected) VisorColors.InkButtonBg else VisorColors.SurfaceMuted)
                                                .selectable(selected, onClick = {
                                                    filter = option
                                                    scope.launch { listState.scrollToItem(0) }
                                                }).padding(horizontal = 10.dp, vertical = 8.dp))
                                    }
                                }
                            }
                        }
                        // 1. Persistent Dispatch Confirmation Receipt (clear proof of exact landed project/node/session!)
                        if (activeReceipt != null) {
                            item(key = "proj_dispatch_receipt_${activeReceipt.id}") {
                                ProjectDispatchReceiptBanner(
                                    receipt = activeReceipt,
                                    onOpen = {
                                        if (activeReceipt.taskId.isNotBlank() && activeReceipt.subTaskId.isNotBlank()) {
                                            onOpenThread(
                                                ThreadTarget(
                                                    nodeId = activeReceipt.nodeId,
                                                    nodeName = activeReceipt.nodeName.ifBlank { activeReceipt.nodeId },
                                                    roleTag = "技术",
                                                    taskId = activeReceipt.taskId,
                                                    subTaskId = activeReceipt.subTaskId
                                                )
                                            )
                                        } else if (activeReceipt.taskId.isNotBlank()) {
                                            filter = ProjectFilter.ALL
                                            val index = entries.indexOfFirst { it is ProjectConvEntry.TaskEntry && it.task.id == activeReceipt.taskId }
                                            if (index >= 0) {
                                                val offset = 3 + approvals.size + if (entries.any { it.resumable }) 1 else 0
                                                scope.launch { listState.scrollToItem(offset + index) }
                                            } else onRefresh()
                                        }
                                    },
                                    onDismiss = onDismissDispatchReceipt
                                )
                            }
                        }

                        // 2. Pinned Pending Approvals (direct 1-tap action)
                        items(pendingApprovals, key = { "papr_${it.id}" }) { apr ->
                            ProjectPendingApprovalCard(
                                approval = apr,
                                onDecide = onDecideApproval
                            )
                        }

                        if (resume != null) {
                            item(key = "resume") {
                                Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(VisorColors.PrimarySoft)
                                    .clickable { openEntry(resume) }.padding(horizontal = 12.dp, vertical = 11.dp),
                                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Text("继续上次", color = VisorColors.Primary, fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                                    Text(resume.title, modifier = Modifier.weight(1f), maxLines = 1, overflow = TextOverflow.Ellipsis,
                                        color = VisorColors.TextPrimary, fontSize = 13.sp)
                                    Text("${resume.computer} ›", fontSize = 12.sp, color = VisorColors.TextSecondary,
                                        maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.widthIn(max = 96.dp))
                                }
                            }
                        }
                        // 3. Unified Conversations (Visor tasks + Local IDE/CLI Agent sessions)
                        if (unifiedConversations.isEmpty() && pendingApprovals.isEmpty()) {
                            item(key = "proj_conv_empty") {
                                VisorCard(modifier = Modifier.fillMaxWidth()) {
                                    Column(
                                        modifier = Modifier.fillMaxWidth().padding(22.dp),
                                        horizontalAlignment = Alignment.CenterHorizontally,
                                        verticalArrangement = Arrangement.spacedBy(4.dp)
                                    ) {
                                        Text(
                                            text = if (filter == ProjectFilter.ALL) "「${proj.name}」暂无对话" else "暂无${filter.label}记录",
                                            fontSize = 14.sp,
                                            fontWeight = FontWeight.SemiBold,
                                            color = VisorColors.TextPrimary
                                        )
                                        if (filter != ProjectFilter.ALL) {
                                            TextButton(onClick = { filter = ProjectFilter.ALL }) { Text("查看全部对话") }
                                        } else Text(
                                            text = "在下方输入新任务，发送到当前项目",
                                            fontSize = 12.sp,
                                            color = VisorColors.TextMuted,
                                            textAlign = TextAlign.Center
                                        )
                                    }
                                }
                            }
                        } else {
                            items(
                                items = unifiedConversations,
                                key = { it.key }
                            ) { entry ->
                                when (entry) {
                                    is ProjectConvEntry.TaskEntry -> {
                                        ProjectTaskItemCard(
                                            entry = entry,
                                            reviewing = entry.sub?.id in reviewingIds,
                                            onConfirm = onConfirmTask,
                                            onApprove = onApproveSubTask,
                                            onRetry = onRetrySubTask,
                                            onCancel = onCancelTask,
                                            onOpen = { openEntry(entry) }
                                        )
                                    }
                                    is ProjectConvEntry.AgentEntry -> {
                                        val ag = entry.agent
                                        VisorCard(
                                            modifier = Modifier.fillMaxWidth(),
                                            onClick = { onOpenLocalAgent(ag.nodeId, ag.toLocalAgentTask()) }
                                        ) {
                                            Column(modifier = Modifier.padding(13.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                                                Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                                                    Text(
                                                        text = ag.cleanTitle.ifBlank { ag.title.ifBlank { "本机 Agent 会话" } },
                                                        fontSize = 14.sp,
                                                        fontWeight = FontWeight.SemiBold,
                                                        color = VisorColors.TextPrimary,
                                                        maxLines = 2,
                                                        overflow = TextOverflow.Ellipsis,
                                                        modifier = Modifier.weight(1f)
                                                    )
                                                    Spacer(Modifier.width(8.dp))
                                                    StatusPill(ag.status)
                                                }
                                                if (ag.summary.isNotBlank()) {
                                                    Text(ag.summary, fontSize = 12.sp, color = VisorColors.TextSecondary, maxLines = 2, overflow = TextOverflow.Ellipsis)
                                                }
                                                Text(
                                                    text = listOf(ag.nodeName, ag.agent, formatTimeHHmm(ag.updatedAt))
                                                        .filter { it.isNotBlank() }
                                                        .joinToString(" · "),
                                                    fontSize = 11.sp,
                                                    color = VisorColors.TextMuted
                                                )
                                            }
                                        }
                                    }
                                }
                            }
                        }
                    } else {
                        // Todos Tab: Continuous Runner Console + Open/Done Todos
                        if (proj.key != "__unassigned__") {
                            item(key = "project_todo_runner_card") {
                                ProjectTodoRunnerCard(
                                    project = proj,
                                    runner = todoRunner,
                                    openCount = openTodos.size,
                                    doneCount = doneTodos.size,
                                    selectedTool = runnerTool,
                                    onSelectTool = { runnerTool = it },
                                    onStart = { onStartTodoRunner(proj, runnerTool) },
                                    onStop = { onStopTodoRunner(proj) },
                                    onOpenCurrentTask = { taskId -> onOpenTaskById(taskId) }
                                )
                            }
                        }
                        if (openTodos.isEmpty() && doneTodos.isEmpty()) {
                            item(key = "proj_todos_empty") {
                                VisorCard(modifier = Modifier.fillMaxWidth()) {
                                    Text(
                                        text = if (todoRunner?.status == "watching") {
                                            "持续监听已开启：在下方添加本项目待办后，系统将自动接力执行"
                                        } else {
                                            "当前项目暂无待办，在下方直接输入即可添加"
                                        },
                                        fontSize = 13.sp,
                                        color = VisorColors.TextMuted,
                                        modifier = Modifier.padding(18.dp)
                                    )
                                }
                            }
                        } else {
                            items(openTodos.withIndex().toList(), key = { "ptodo_${it.value.id}" }) { (idx, td) ->
                                val isCurrent = todoRunner?.status == "running" && todoRunner.currentTodoId == td.id
                                ProjectTodoItemCard(
                                    index = idx + 1,
                                    todo = td,
                                    isDone = false,
                                    isCurrent = isCurrent,
                                    onToggle = { onToggleTodo(td) },
                                    onExecute = { onExecuteTodo(td.id) },
                                    onOpenLinkedTask = { onOpenTaskById(td.linkedTaskId) },
                                    onRemoveFromProject = { onRemoveTodoFromProject(td.id) },
                                    onDelete = { onDeleteTodo(td.id) }
                                )
                            }
                            if (doneTodos.isNotEmpty()) {
                                item(key = "proj_todos_done_hdr") {
                                    Text(
                                        text = "已完成待办（${doneTodos.size}）",
                                        fontSize = 12.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = VisorColors.TextMuted,
                                        modifier = Modifier.padding(start = 4.dp, top = 4.dp)
                                    )
                                }
                                items(doneTodos, key = { "ptodo_done_${it.id}" }) { td ->
                                    ProjectTodoItemCard(
                                        index = null,
                                        todo = td,
                                        isDone = true,
                                        isCurrent = false,
                                        onToggle = { onToggleTodo(td) },
                                        onExecute = {},
                                        onOpenLinkedTask = { onOpenTaskById(td.linkedTaskId) },
                                        onRemoveFromProject = { onRemoveTodoFromProject(td.id) },
                                        onDelete = { onDeleteTodo(td.id) }
                                    )
                                }
                            }
                        }
                    }
                }
            }

            if (proj != null && subTab == "conversations" && unifiedConversations.size >= 8) {
                ConversationFastScrubber(
                    listState = listState,
                    totalItems = unifiedConversations.size,
                    itemIndexOffset = convHeaderCount,
                    minItemsToShow = 8,
                    labelForIndex = { idx ->
                        val item = unifiedConversations.getOrNull(idx)
                        val title = when (item) {
                            is ProjectConvEntry.TaskEntry -> item.task.cleanTitle.ifBlank { item.task.title }
                            is ProjectConvEntry.AgentEntry -> item.agent.cleanTitle.ifBlank { item.agent.title }
                            null -> ""
                        }
                        "第 ${idx + 1}/${unifiedConversations.size} 条" to title.take(40)
                    }
                )
            }
        }

        // Standard AGENTS.md Section 2 divider + unified project-locked bottom composer
        if (proj != null) {
            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(VisorColors.NavBg)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(7.dp)
            ) {
                if (subTab == "conversations") {
                    // Explicit Pre-Dispatch Target Strip: shows exact locked Project, Node, Tool & Session policy
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .horizontalScroll(rememberScrollState()),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        Row(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(VisorColors.PrimarySoft)
                                .padding(horizontal = 9.dp, vertical = 4.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(4.dp)
                        ) {
                            Icon(
                                imageVector = Icons.Default.Folder,
                                contentDescription = null,
                                tint = VisorColors.Primary,
                                modifier = Modifier.size(12.dp)
                            )
                            Text(
                                text = listOfNotNull(
                                    proj.name.takeIf { it.isNotBlank() },
                                    targetLabel.takeIf { it.isNotBlank() }
                                ).joinToString(" · "),
                                fontSize = 11.sp,
                                fontWeight = FontWeight.SemiBold,
                                color = VisorColors.Primary,
                                maxLines = 1
                            )
                        }
                        Text(
                            text = "工具：${toolDisplayLabel(preferredTool)} ▾",
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Medium,
                            color = if (preferredTool != "auto") VisorColors.Primary else VisorColors.TextSecondary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (showToolPicker || preferredTool != "auto") VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                                .clickable { showToolPicker = !showToolPicker }
                                .padding(horizontal = 9.dp, vertical = 4.dp)
                        )
                        Text(
                            text = if (forceNewSession) "新开会话" else "自动续聊",
                            fontSize = 11.sp,
                            fontWeight = FontWeight.Medium,
                            color = if (forceNewSession) VisorColors.Amber else VisorColors.TextSecondary,
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (forceNewSession) VisorColors.AmberSoft else VisorColors.SurfaceMuted)
                                .clickable { forceNewSession = !forceNewSession }
                                .padding(horizontal = 9.dp, vertical = 4.dp)
                        )
                    }

                    if (showToolPicker) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            listOf(
                                "auto" to "智能自动",
                                "antigravity" to "Antigravity",
                                "codex" to "Codex",
                                "gemini_codex" to "Gemini→Codex",
                                "claude" to "Claude",
                                "omp" to "OMP",
                                "muse" to "Muse",
                                "shell" to "终端"
                            ).forEach { (code, lbl) ->
                                val active = preferredTool == code
                                Text(
                                    text = lbl,
                                    fontSize = 11.sp,
                                    fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                                    color = if (active) Color.White else VisorColors.TextSecondary,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(if (active) VisorColors.Primary else VisorColors.SurfaceMuted)
                                        .clickable {
                                            preferredTool = code
                                            showToolPicker = false
                                        }
                                        .padding(horizontal = 10.dp, vertical = 5.dp)
                                )
                            }
                        }
                    }

                    if (isVoiceListening || transcribingVoice || voiceHint.isNotBlank()) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(if (isVoiceListening) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            if (isVoiceListening) {
                                Text("正在听你说…", fontSize = 12.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Primary, modifier = Modifier.weight(1f))
                                Text(
                                    text = "取消",
                                    fontSize = 12.sp,
                                    color = VisorColors.TextSecondary,
                                    modifier = Modifier.clickable { voiceController.cancelListening() }.padding(horizontal = 6.dp)
                                )
                                Text(
                                    text = "完成",
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Bold,
                                    color = VisorColors.Primary,
                                    modifier = Modifier.clickable { voiceController.stopAndFinish() }.padding(horizontal = 6.dp)
                                )
                            } else if (transcribingVoice) {
                                CircularProgressIndicator(modifier = Modifier.size(14.dp), strokeWidth = 2.dp, color = VisorColors.Primary)
                                Text("正在识别语音…", fontSize = 12.sp, color = VisorColors.TextPrimary)
                            } else {
                                Text(voiceHint, fontSize = 11.5.sp, color = VisorColors.Amber, modifier = Modifier.weight(1f))
                                Icon(
                                    Icons.Default.Close,
                                    contentDescription = "关闭提示",
                                    tint = VisorColors.TextMuted,
                                    modifier = Modifier.size(15.dp).clickable { voiceHint = "" }
                                )
                            }
                        }
                    }

                    ImageAttachmentTray(
                        items = pendingImages,
                        errorText = attachError,
                        onRemove = { lid -> pendingImages.removeAll { it.localId == lid } },
                        onRetry = { lid ->
                            val idx = pendingImages.indexOfFirst { it.localId == lid }
                            if (idx >= 0) {
                                val retrying = pendingImages[idx].copy(status = "uploading", error = "")
                                pendingImages[idx] = retrying
                                attachError = ""
                                startUploadImage(retrying)
                            }
                        },
                        onDismissError = { attachError = "" }
                    )
                }

                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.Bottom,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    if (subTab == "conversations") {
                        Box(
                            modifier = Modifier
                                .size(38.dp)
                                .clip(CircleShape)
                                .background(if (pendingImages.isNotEmpty()) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                                .clickable {
                                    photoPickerLauncher.launch(
                                        PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)
                                    )
                                },
                            contentAlignment = Alignment.Center
                        ) {
                            Icon(
                                imageVector = Icons.Default.AddPhotoAlternate,
                                contentDescription = "附加截图",
                                tint = if (pendingImages.isNotEmpty()) VisorColors.Primary else VisorColors.TextSecondary,
                                modifier = Modifier.size(19.dp)
                            )
                        }
                    }
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(22.dp))
                            .background(VisorColors.SurfaceMuted)
                            .padding(horizontal = 14.dp, vertical = 9.dp)
                    ) {
                        if (inputText.isEmpty()) {
                            Text(
                                text = if (subTab == "todos") "为「${proj.name}」记一条待办…"
                                else if (pendingImages.isNotEmpty()) "补充说明（可选），随图发给「${proj.name}」…"
                                else "给「${proj.name}」派发任务…",
                                fontSize = 14.sp,
                                color = VisorColors.TextMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                        BasicTextField(
                            value = inputText,
                            onValueChange = { inputText = it },
                            modifier = Modifier.fillMaxWidth(),
                            textStyle = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, color = VisorColors.TextPrimary),
                            minLines = 1,
                            maxLines = 4,
                            cursorBrush = SolidColor(if (subTab == "todos") VisorColors.Emerald else VisorColors.Primary),
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = { submitComposer() })
                        )
                    }
                    val hasContent = inputText.isNotBlank() || (subTab == "conversations" && pendingImages.isNotEmpty())
                    val isTodoTab = subTab == "todos"
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(
                                when {
                                    sending -> VisorColors.SurfaceMuted
                                    hasContent -> if (isTodoTab) VisorColors.Emerald else VisorColors.Primary
                                    !isTodoTab && isVoiceListening -> Color(0xFFEF4444)
                                    !isTodoTab -> VisorColors.InkButtonBg
                                    else -> VisorColors.SurfaceMuted
                                }
                            )
                            .clickable(enabled = !sending && (hasContent || !isTodoTab)) {
                                when {
                                    hasContent -> submitComposer()
                                    isVoiceListening -> voiceController.stopAndFinish()
                                    !isTodoTab && draft.canStartVoice() -> startVoiceCapture()
                                }
                            },
                        contentAlignment = Alignment.Center
                    ) {
                        if (sending) {
                            CircularProgressIndicator(modifier = Modifier.size(16.dp), strokeWidth = 2.dp, color = VisorColors.Primary)
                        } else if (hasContent || isTodoTab) {
                            Icon(
                                Icons.Default.ArrowUpward,
                                contentDescription = if (isTodoTab) "添加待办" else "派发任务",
                                tint = if (hasContent) Color.White else VisorColors.TextMuted,
                                modifier = Modifier.size(18.dp)
                            )
                        } else {
                            Icon(
                                imageVector = if (isVoiceListening) Icons.Default.Stop else Icons.Default.Mic,
                                contentDescription = if (isVoiceListening) "停止录音" else "语音输入",
                                tint = if (isVoiceListening) Color.White else VisorColors.InkButtonFg,
                                modifier = Modifier.size(18.dp)
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ProjectDispatchReceiptBanner(
    receipt: ProjectDispatchReceipt,
    onOpen: () -> Unit,
    onDismiss: () -> Unit
) {
    val hasWarn = receipt.blockedOrError.isNotBlank()
    val bg = if (hasWarn) VisorColors.AmberSoft else VisorColors.EmeraldSoft
    val fg = if (hasWarn) VisorColors.Amber else VisorColors.Emerald
    val dest = listOf(
        receipt.nodeName,
        receipt.projectName,
        compactProjectPath(receipt.workingDir).takeIf { it.isNotBlank() && !it.endsWith("/${receipt.projectName}") },
        receipt.agentTool.takeIf { it.isNotBlank() && it != "auto" },
        receipt.sessionLabel
    ).filterNotNull().filter { it.isNotBlank() }.joinToString(" · ")

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(bg)
            .border(0.7.dp, fg.copy(alpha = 0.4f), RoundedCornerShape(14.dp))
            .clickable(onClick = onOpen)
            .padding(horizontal = 12.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(9.dp)
    ) {
        Icon(
            imageVector = Icons.Default.CheckCircle,
            contentDescription = null,
            tint = fg,
            modifier = Modifier.size(18.dp)
        )
        Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                text = if (hasWarn) "已创建（${receipt.blockedOrError}）" else "已创建「${receipt.title}」",
                fontSize = 12.5.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            if (dest.isNotBlank()) {
                Text(
                    text = "$dest · 查看进度 ›",
                    fontSize = 11.sp,
                    color = fg,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }
        }
        IconButton(onClick = onDismiss, modifier = Modifier.size(24.dp)) {
            Icon(Icons.Default.Close, contentDescription = "关闭回执", tint = VisorColors.TextMuted, modifier = Modifier.size(15.dp))
        }
    }
}

@Composable
private fun ProjectPendingApprovalCard(
    approval: ApprovalDto,
    onDecide: (String, Boolean) -> Unit
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(VisorColors.AmberSoft)
            .border(0.7.dp, VisorColors.Amber.copy(alpha = 0.4f), RoundedCornerShape(14.dp))
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp)
    ) {
        Text(
            text = approval.toolName.ifBlank { "高危操作" } + " · 待你审批",
            fontSize = 13.sp,
            fontWeight = FontWeight.Bold,
            color = VisorColors.Amber
        )
        Text(
            text = approval.description.ifBlank { approval.commandPreview },
            fontSize = 12.5.sp,
            color = VisorColors.TextPrimary
        )
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            Button(
                onClick = { onDecide(approval.id, true) },
                modifier = Modifier.weight(1f).height(34.dp),
                shape = RoundedCornerShape(999.dp),
                contentPadding = PaddingValues(0.dp),
                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
            ) { Text("允许继续", fontSize = 12.sp, fontWeight = FontWeight.SemiBold) }
            OutlinedButton(
                onClick = { onDecide(approval.id, false) },
                modifier = Modifier.weight(1f).height(34.dp),
                shape = RoundedCornerShape(999.dp),
                contentPadding = PaddingValues(0.dp)
            ) { Text("拒绝中止", fontSize = 12.sp, color = VisorColors.Coral) }
        }
    }
}

private fun compactProjectPath(path: String): String {
    val clean = path.trim().trimEnd('/', '\\')
    if (clean.isBlank()) return ""
    val parts = clean.split('/').filter { it.isNotBlank() }
    return if (parts.size >= 2) "…/${parts.takeLast(2).joinToString("/")}" else clean
}

@Composable
private fun ProjectMessageBubbleRow(
    msg: ProjectMessageItemDto,
    onDecideApproval: (String, Boolean) -> Unit,
    onOpenThread: (ThreadTarget) -> Unit,
    onOpenLocalAgent: () -> Unit
) {
    val timeStr = remember(msg.createdAt) { formatTimeHHmm(msg.createdAt) }

    if (msg.kind == "approval") {
        val aprId = msg.id.removePrefix("apr_")
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(14.dp))
                .background(VisorColors.AmberSoft)
                .padding(12.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            Text(msg.title.ifBlank { "待你审批" }, fontSize = 13.sp, fontWeight = FontWeight.Bold, color = VisorColors.Amber)
            Text(msg.content, fontSize = 12.5.sp, color = VisorColors.TextPrimary)
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Button(
                    onClick = { onDecideApproval(aprId, true) },
                    modifier = Modifier.weight(1f).height(34.dp),
                    shape = RoundedCornerShape(999.dp),
                    contentPadding = PaddingValues(0.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                ) { Text("允许继续", fontSize = 12.sp, fontWeight = FontWeight.SemiBold) }
                OutlinedButton(
                    onClick = { onDecideApproval(aprId, false) },
                    modifier = Modifier.weight(1f).height(34.dp),
                    shape = RoundedCornerShape(999.dp),
                    contentPadding = PaddingValues(0.dp)
                ) { Text("拒绝中止", fontSize = 12.sp, color = VisorColors.Coral) }
            }
        }
        return
    }

    if (msg.kind == "milestone" || msg.kind == "agent_session" || msg.sender == "system") {
        VisorCard(
            modifier = Modifier.fillMaxWidth(),
            onClick = {
                if (msg.kind == "agent_session") {
                    onOpenLocalAgent()
                } else if (msg.taskId.isNotBlank() && msg.nodeId.isNotBlank()) {
                    onOpenThread(ThreadTarget(msg.nodeId, msg.nodeName.ifBlank { msg.nodeId }, "技术", msg.taskId, msg.subTaskId))
                }
            }
        ) {
            Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (msg.status.isNotBlank()) StatusPill(msg.status)
                    Text(
                        text = msg.title.ifBlank { "执行进展" },
                        fontSize = 12.5.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.TextPrimary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f)
                    )
                    Text(timeStr, fontSize = 11.sp, color = VisorColors.TextMuted)
                }
                VisorMarkdown(markdown = msg.content, density = MarkdownDensity.COMPACT)
            }
        }
        return
    }

    val isMe = msg.sender == "controller"
    Column(
        modifier = Modifier.fillMaxWidth(),
        horizontalAlignment = if (isMe) Alignment.End else Alignment.Start,
        verticalArrangement = Arrangement.spacedBy(3.dp)
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            Text(
                text = if (isMe) "我" else msg.nodeName.ifBlank { msg.agentTool.ifBlank { "电脑 Agent" } },
                fontSize = 11.sp,
                color = VisorColors.TextMuted
            )
            if (msg.title.isNotBlank() && msg.taskId.isNotBlank() && msg.nodeId.isNotBlank()) {
                Text(
                    text = msg.title,
                    fontSize = 10.5.sp,
                    color = VisorColors.Primary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier
                        .widthIn(max = 170.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.PrimarySoft)
                        .clickable {
                            onOpenThread(ThreadTarget(msg.nodeId, msg.nodeName.ifBlank { msg.nodeId }, "技术", msg.taskId, msg.subTaskId))
                        }
                        .padding(horizontal = 7.dp, vertical = 1.dp)
                )
            }
            Text(timeStr, fontSize = 10.5.sp, color = VisorColors.TextMuted)
        }
        Box(
            modifier = Modifier
                .widthIn(max = 310.dp)
                .clip(RoundedCornerShape(14.dp))
                .background(if (isMe) VisorColors.InkButtonBg else VisorColors.CardBg)
                .then(
                    if (!isMe) Modifier.border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                    else Modifier
                )
                .padding(horizontal = 12.dp, vertical = 9.dp)
        ) {
            if (isMe) {
                Text(msg.content, fontSize = 13.5.sp, lineHeight = 19.sp, color = VisorColors.InkButtonFg)
            } else {
                VisorMarkdown(markdown = msg.content, density = MarkdownDensity.COMPACT)
            }
        }
    }
}

@Composable
private fun ProjectTaskItemCard(
    entry: ProjectConvEntry.TaskEntry,
    reviewing: Boolean,
    onConfirm: (String) -> Unit,
    onApprove: (String) -> Unit,
    onRetry: (String) -> Unit,
    onCancel: (String) -> Unit,
    onOpen: () -> Unit
) {
    val task = entry.task
    val sub = entry.sub
    val isRunning = entry.filter == ProjectFilter.RUNNING
    val liveAct = sub?.liveActivity?.ifBlank { sub.currentAction }.orEmpty()
    val liveStep = max(sub?.liveStepCount ?: 0, sub?.stepCount ?: 0)

    VisorCard(
        modifier = Modifier.fillMaxWidth(),
        onClick = onOpen
    ) {
        Column(modifier = Modifier.padding(13.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Row(modifier = Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = task.cleanTitle.ifBlank { task.title },
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                Spacer(Modifier.width(8.dp))
                StatusPill(entry.status)
            }
            val warning = sub?.progressWarning().orEmpty()
            if (warning.isNotBlank()) {
                Text(warning, fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Coral)
            }
            if (isRunning && liveAct.isNotBlank()) {
                Text(
                    text = if (liveStep > 0) "第 $liveStep 步 · $liveAct" else liveAct,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.Primary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            } else {
                val summary = when (entry.status) {
                    "failed", "blocked" -> sub?.errorMessage.orEmpty().ifBlank { sub?.blockedReason.orEmpty() }
                        .ifBlank { sub?.summary.orEmpty() }.ifBlank { task.blockedReason }
                    "queued" -> sub?.blockedReason.orEmpty().ifBlank { task.blockedReason }.ifBlank { "等待电脑接收" }
                    "pending_confirm" -> task.description
                    else -> sub?.summary.orEmpty().ifBlank { task.displaySummary }
                }
                if (summary.isNotBlank()) Text(
                    text = summary,
                    fontSize = 12.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                val toolTag = sub?.agentTool.orEmpty().ifBlank { task.agentTool }.takeIf { it.isNotBlank() && it != "auto" }
                val reuseTag = sub?.sessionReuse?.label.orEmpty().ifBlank {
                    when {
                        sub?.sessionReuse?.reused == true -> "复用会话"
                        sub?.sessionReuse?.forcedNew == true -> "新建会话"
                        else -> ""
                    }
                }
                val metaText = listOfNotNull(
                    sub?.nodeName?.ifBlank { sub.nodeId }?.takeIf { it.isNotBlank() },
                    toolTag,
                    reuseTag.takeIf { it.isNotBlank() },
                    formatTimeHHmm(entry.updated).takeIf { it.isNotBlank() }
                ).joinToString(" · ")
                Text(
                    text = metaText,
                    fontSize = 11.sp,
                    color = VisorColors.TextMuted,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f)
                )
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    if (entry.status == "pending_confirm") {
                        TextButton(onClick = { onConfirm(task.id) }) { Text("确认派发") }
                    }
                    if (isRunning && task.subtasks.size == 1) {
                        OutlinedButton(
                            onClick = { onCancel(task.id) },
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                            modifier = Modifier.height(28.dp),
                            shape = RoundedCornerShape(999.dp)
                        ) { Text("停止", fontSize = 11.5.sp, color = VisorColors.Coral) }
                    }
                    if (entry.status == "pending_review" && sub != null && sub.id.isNotBlank()) {
                        Button(
                            onClick = { onApprove(sub.id) }, enabled = !reviewing,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                            modifier = Modifier.height(28.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Emerald)
                        ) { Text(if (reviewing) "处理中…" else if (isManualStopReason(sub.summary)) "知道了" else "验收通过", fontSize = 11.5.sp) }
                    }
                    if (sub != null && sub.id.isNotBlank() && entry.status in setOf("failed", "blocked")) {
                        Button(
                            onClick = { onRetry(sub.id) },
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                            modifier = Modifier.height(28.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) { Text("重试", fontSize = 11.5.sp) }
                    }
                }
            }
        }
    }
}

@Composable
private fun ProjectTodoRunnerCard(
    project: ProjectOverviewItemDto,
    runner: ProjectTodoRunnerDto?,
    openCount: Int,
    doneCount: Int,
    selectedTool: String,
    onSelectTool: (String) -> Unit,
    onStart: () -> Unit,
    onStop: () -> Unit,
    onOpenCurrentTask: (String) -> Unit
) {
    val status = runner?.status ?: "stopped"
    val isRunning = status == "running"
    val isWatching = status == "watching"
    val isPaused = status == "paused"
    val isActive = isRunning || isWatching

    val (pillLabel, pillBg, pillFg) = when {
        isRunning -> Triple("持续执行中", VisorColors.PrimarySoft, VisorColors.Primary)
        isWatching -> Triple("持续监听新待办", VisorColors.EmeraldSoft, VisorColors.Emerald)
        isPaused -> Triple("队列已暂停", VisorColors.AmberSoft, VisorColors.Amber)
        else -> Triple("项目待办", VisorColors.SurfaceMuted, VisorColors.TextSecondary)
    }

    val statusText = when {
        isRunning -> runner?.lastMessage?.ifBlank { "正在执行：${runner.currentTodoTitle}" }.orEmpty()
        isWatching -> runner?.lastMessage?.ifBlank { "当前待办已全部完成，新增待办将自动接力执行" }.orEmpty()
        isPaused -> runner?.lastError?.ifBlank { runner.lastMessage }.orEmpty().ifBlank { "执行受阻已暂停，处理后可恢复继续" }
        openCount > 0 -> "共 $openCount 条未完成待办，开启持续执行将按顺序自动跑完并监听新增待办"
        else -> "给「${project.name}」添加待办后，可一键开启持续自动执行"
    }

    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(13.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(pillBg)
                        .padding(horizontal = 8.dp, vertical = 3.dp)
                ) {
                    Text(pillLabel, fontSize = 11.sp, fontWeight = FontWeight.SemiBold, color = pillFg)
                }
                Text(
                    text = "待办 $openCount · 完成 $doneCount",
                    fontSize = 11.5.sp,
                    color = VisorColors.TextMuted,
                    modifier = Modifier.weight(1f)
                )
                if (isActive) {
                    OutlinedButton(
                        onClick = onStop,
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                        modifier = Modifier.height(28.dp),
                        shape = RoundedCornerShape(999.dp)
                    ) { Text("停止", fontSize = 11.5.sp, color = VisorColors.Coral) }
                } else {
                    Button(
                        onClick = onStart,
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                        modifier = Modifier.height(28.dp),
                        shape = RoundedCornerShape(999.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                    ) { Text(if (isPaused) "恢复继续" else "▶ 持续执行", fontSize = 11.5.sp) }
                }
            }

            Text(
                text = statusText,
                fontSize = 12.sp,
                color = if (isPaused) VisorColors.Coral else VisorColors.TextSecondary,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )

            if (isRunning && !runner?.currentTaskId.isNullOrBlank()) {
                Text(
                    text = "查看当前执行进度 ›",
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.Primary,
                    modifier = Modifier.clickable { onOpenCurrentTask(runner!!.currentTaskId) }
                )
            } else if (!isActive) {
                Row(
                    modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    listOf(
                        "auto" to "智能自动",
                        "gemini_codex" to "Gemini→Codex",
                        "antigravity" to "Antigravity",
                        "codex" to "Codex",
                        "claude" to "Claude"
                    ).forEach { (k, lbl) ->
                        val active = selectedTool == k
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (active) VisorColors.PrimarySoft else VisorColors.CanvasBg)
                                .border(0.6.dp, if (active) VisorColors.Primary else VisorColors.CardBorder, RoundedCornerShape(999.dp))
                                .clickable { onSelectTool(k) }
                                .padding(horizontal = 9.dp, vertical = 4.dp)
                        ) {
                            Text(
                                text = lbl,
                                fontSize = 11.sp,
                                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
                                color = if (active) VisorColors.Primary else VisorColors.TextSecondary
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ProjectTodoItemCard(
    index: Int?,
    todo: TaskDto,
    isDone: Boolean,
    isCurrent: Boolean,
    onToggle: () -> Unit,
    onExecute: () -> Unit,
    onOpenLinkedTask: () -> Unit,
    onRemoveFromProject: () -> Unit,
    onDelete: () -> Unit
) {
    VisorCard(modifier = Modifier.fillMaxWidth()) {
        Column(modifier = Modifier.padding(12.dp), verticalArrangement = Arrangement.spacedBy(7.dp)) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                if (index != null) {
                    Text(
                        text = if (isCurrent) "●" else "$index",
                        fontSize = 11.5.sp,
                        fontWeight = FontWeight.Bold,
                        color = if (isCurrent) VisorColors.Primary else VisorColors.TextMuted
                    )
                }
                Box(
                    modifier = Modifier
                        .size(20.dp)
                        .clip(CircleShape)
                        .background(if (isDone) VisorColors.Emerald else Color.Transparent)
                        .border(1.5.dp, if (isDone) VisorColors.Emerald else VisorColors.TextMuted, CircleShape)
                        .clickable(onClick = onToggle),
                    contentAlignment = Alignment.Center
                ) {
                    if (isDone) {
                        Text("✓", fontSize = 11.sp, fontWeight = FontWeight.Bold, color = Color.White)
                    }
                }
                Text(
                    text = todo.cleanTitle.ifBlank { todo.title },
                    fontSize = 14.sp,
                    fontWeight = if (isDone) FontWeight.Normal else FontWeight.Medium,
                    color = if (isDone) VisorColors.TextMuted else VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f),
                    maxLines = 3,
                    overflow = TextOverflow.Ellipsis
                )
                if (isCurrent) {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(VisorColors.PrimarySoft)
                            .padding(horizontal = 7.dp, vertical = 2.dp)
                    ) {
                        Text("执行中", fontSize = 10.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Primary)
                    }
                }
            }

            if (todo.description.isNotBlank() && todo.description.trim() != todo.title.trim()) {
                Text(
                    text = todo.description,
                    fontSize = 12.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = formatTimeHHmm(todo.createdAt),
                    fontSize = 11.sp,
                    color = VisorColors.TextMuted
                )
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
                    if (todo.linkedTaskId.isNotBlank()) {
                        Text(
                            text = "查看执行 ›",
                            fontSize = 11.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.Primary,
                            modifier = Modifier.clickable(onClick = onOpenLinkedTask).padding(horizontal = 4.dp, vertical = 2.dp)
                        )
                    }
                    if (!isDone && !isCurrent) {
                        Button(
                            onClick = onExecute,
                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                            modifier = Modifier.height(26.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) { Text("执行", fontSize = 11.sp) }
                    }
                    Text(
                        text = "移出项目",
                        fontSize = 11.5.sp,
                        color = VisorColors.TextSecondary,
                        modifier = Modifier.clickable(onClick = onRemoveFromProject).padding(horizontal = 4.dp, vertical = 2.dp)
                    )
                    Text(
                        text = "删除",
                        fontSize = 11.5.sp,
                        color = VisorColors.Coral,
                        modifier = Modifier.clickable(onClick = onDelete).padding(horizontal = 4.dp, vertical = 2.dp)
                    )
                }
            }
        }
    }
}

private fun formatUnixYmd(unixSec: Long): String {
    if (unixSec <= 0L) return ""
    return Instant.ofEpochSecond(unixSec)
        .atZone(ZoneId.systemDefault())
        .format(ProjYmdFmt)
}
