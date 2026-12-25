package com.visor.app.ui.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.layout.widthIn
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
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.DeleteOutline
import androidx.compose.material.icons.filled.PlayArrow
import androidx.compose.material.icons.filled.PushPin
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.outlined.PushPin
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.nestedscroll.nestedScroll
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.LocalProjectDto
import com.visor.app.data.TaskDto
import com.visor.app.data.dispatchProjects
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.components.rememberDismissKeyboardOnScroll
import com.visor.app.ui.theme.VisorColors

private enum class TodoFilterTab(val label: String) {
    OPEN("待完成"),
    PERSONAL("个人"),
    BY_PROJECT("按项目"),
    DONE("已完成")
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TodosScreen(
    drafts: com.visor.app.ui.ComposerDrafts,
    state: VisorUiState,
    onRefresh: () -> Unit,
    onQuickAddTodo: (String, LocalProjectDto?, (Boolean) -> Unit) -> Unit,
    onToggleManual: (TaskDto) -> Unit,
    onTogglePinTodo: (String) -> Unit,
    onUpdateTodoContent: (String, String, String, () -> Unit) -> Unit,
    onUpdateTodoProject: (String, LocalProjectDto?) -> Unit,
    onStageTodoToAgent: (TaskDto) -> Unit,
    onExecuteTodo: (String) -> Unit,
    onOpenLinkedTask: (String) -> Unit,
    onDeleteTask: (String) -> Unit
) {
    val focusManager = LocalFocusManager.current
    val listState = rememberLazyListState()
    val dismissKeyboardOnScroll = rememberDismissKeyboardOnScroll(focusManager)
    val allProjects = remember(state.nodes) { state.nodes.dispatchProjects() }

    var activeTab by remember { mutableStateOf(TodoFilterTab.OPEN) }
    var searchOpen by remember { mutableStateOf(false) }
    var searchQuery by remember { mutableStateOf("") }
    val draft = drafts.quick
    var quickInput by draft::text
    var quickProject by drafts::quickProject
    var showQuickProjectPicker by remember { mutableStateOf(false) }
    var editingTodoId by remember { mutableStateOf<String?>(null) }

    val nowSec = remember(state.tasks.size, state.loading) { System.currentTimeMillis() / 1000L }
    val manualTasks = remember(state.tasks) {
        state.tasks.filter { it.kind == "manual" && it.status != "cancelled" }
    }
    val pinnedOrder = remember(state.pinnedTodoIds) {
        state.pinnedTodoIds.withIndex().associate { it.value to it.index }
    }
    val openAll = remember(manualTasks, pinnedOrder) {
        manualTasks.filter { it.status != "done" }.sortedWith(
            compareBy<TaskDto>(
                { if (pinnedOrder.containsKey(it.id)) 0 else 1 },
                { pinnedOrder[it.id] ?: Int.MAX_VALUE },
                { -(it.updatedAt.takeIf { ts -> ts > 0 } ?: it.createdAt) }
            )
        )
    }
    val personalOpen = remember(openAll) { openAll.filter { it.projectName.isBlank() } }
    val projectOpen = remember(openAll) { openAll.filter { it.projectName.isNotBlank() } }
    val doneAll = remember(manualTasks) {
        manualTasks.filter { it.status == "done" }.sortedByDescending { it.updatedAt.takeIf { ts -> ts > 0 } ?: it.createdAt }
    }

    val tokens = remember(searchQuery) {
        searchQuery.trim().lowercase().split(Regex("\\s+")).filter { it.isNotBlank() }
    }
    fun matchesSearch(t: TaskDto): Boolean {
        if (tokens.isEmpty()) return true
        val blob = listOf(t.title, t.cleanTitle, t.description, t.projectName).joinToString(" ").lowercase()
        return tokens.all { blob.contains(it) }
    }

    val groupedByProject = remember(openAll, tokens) {
        openAll.filter(::matchesSearch)
            .groupBy { it.projectName.ifBlank { "个人待办" } }
            .entries
            .sortedWith(compareBy<Map.Entry<String, List<TaskDto>>>({ it.key == "个人待办" }, { -it.value.size }, { it.key }))
    }
    val flatList = remember(activeTab, openAll, personalOpen, doneAll, tokens) {
        when (activeTab) {
            TodoFilterTab.OPEN -> openAll.filter(::matchesSearch)
            TodoFilterTab.PERSONAL -> personalOpen.filter(::matchesSearch)
            TodoFilterTab.DONE -> doneAll.filter(::matchesSearch)
            TodoFilterTab.BY_PROJECT -> emptyList()
        }
    }

    val editingTodo = remember(editingTodoId, state.tasks) {
        editingTodoId?.let { id -> state.tasks.firstOrNull { it.id == id } }
    }

    fun submitQuick() {
        val text = quickInput.trim()
        if (text.isBlank()) return
        draft.submit { complete ->
            onQuickAddTodo(text, quickProject) { saved ->
                complete(saved)
                if (saved && activeTab == TodoFilterTab.DONE) activeTab = TodoFilterTab.OPEN
            }
        }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        // 1. Crisp Header + Collapsible Search + Segmented Filter Pills
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "待办",
                    fontSize = 24.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                Box(
                    modifier = Modifier
                        .size(34.dp)
                        .clip(CircleShape)
                        .background(if (searchOpen || searchQuery.isNotBlank()) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                        .clickable {
                            if (searchOpen && searchQuery.isNotBlank()) {
                                searchQuery = ""
                            } else {
                                searchOpen = !searchOpen
                            }
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = if (searchOpen) Icons.Default.Close else Icons.Default.Search,
                        contentDescription = "搜索待办",
                        tint = if (searchOpen || searchQuery.isNotBlank()) VisorColors.Primary else VisorColors.TextSecondary,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }

            AnimatedVisibility(visible = searchOpen) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(VisorColors.SurfaceMuted)
                        .padding(horizontal = 12.dp, vertical = 8.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Icon(
                        Icons.Default.Search,
                        contentDescription = null,
                        tint = VisorColors.TextMuted,
                        modifier = Modifier.size(16.dp)
                    )
                    Box(modifier = Modifier.weight(1f)) {
                        if (searchQuery.isEmpty()) {
                            Text("搜索待办标题、备注或项目…", fontSize = 13.5.sp, color = VisorColors.TextMuted)
                        }
                        BasicTextField(
                            value = searchQuery,
                            onValueChange = { searchQuery = it },
                            singleLine = true,
                            textStyle = TextStyle(fontSize = 13.5.sp, color = VisorColors.TextPrimary),
                            cursorBrush = SolidColor(VisorColors.Primary),
                            modifier = Modifier.fillMaxWidth()
                        )
                    }
                    if (searchQuery.isNotEmpty()) {
                        Icon(
                            Icons.Default.Close,
                            contentDescription = "清空",
                            tint = VisorColors.TextSecondary,
                            modifier = Modifier
                                .size(16.dp)
                                .clickable { searchQuery = "" }
                        )
                    }
                }
            }

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(7.dp)
            ) {
                val counts = mapOf(
                    TodoFilterTab.OPEN to openAll.size,
                    TodoFilterTab.PERSONAL to personalOpen.size,
                    TodoFilterTab.BY_PROJECT to projectOpen.size,
                    TodoFilterTab.DONE to doneAll.size
                )
                TodoFilterTab.entries.forEach { tab ->
                    val selected = activeTab == tab
                    val cnt = counts[tab] ?: 0
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(if (selected) VisorColors.InkButtonBg else VisorColors.SurfaceMuted)
                            .clickable { activeTab = tab }
                            .padding(horizontal = 12.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp)
                    ) {
                        Text(
                            text = tab.label,
                            fontSize = 12.5.sp,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                            color = if (selected) VisorColors.InkButtonFg else VisorColors.TextSecondary
                        )
                        if (cnt > 0) {
                            Text(
                                text = cnt.toString(),
                                fontSize = 11.sp,
                                color = if (selected) VisorColors.InkButtonFg.copy(alpha = 0.78f) else VisorColors.TextMuted
                            )
                        }
                    }
                }
            }
        }

        // 2. Single-scroll calm Todo list
        PullToRefreshBox(
            isRefreshing = state.loading,
            onRefresh = onRefresh,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
        ) {
            LazyColumn(
                state = listState,
                modifier = Modifier
                    .fillMaxSize()
                    .nestedScroll(dismissKeyboardOnScroll),
                contentPadding = PaddingValues(horizontal = 16.dp, vertical = 6.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                if (activeTab == TodoFilterTab.BY_PROJECT) {
                    if (groupedByProject.isEmpty()) {
                        item(key = "empty_proj") {
                            TodoCalmEmptyCard(
                                title = if (tokens.isNotEmpty()) "没有匹配的待办" else "还没有未完成待办",
                                subtitle = "直接在下方记一条，回车立即保存"
                            )
                        }
                    } else {
                        groupedByProject.forEach { (projTitle, list) ->
                            item(key = "hdr_$projTitle") {
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .padding(horizontal = 4.dp, vertical = 2.dp),
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                                ) {
                                    Text(
                                        text = projTitle,
                                        fontSize = 12.5.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = VisorColors.TextSecondary
                                    )
                                    Text(
                                        text = list.size.toString(),
                                        fontSize = 11.5.sp,
                                        color = VisorColors.TextMuted
                                    )
                                }
                            }
                            item(key = "card_$projTitle") {
                                TodoGroupCard(
                                    items = list,
                                    pinnedSet = pinnedOrder.keys,
                                    nowSec = nowSec,
                                    showProjectTag = false,
                                    onToggle = onToggleManual,
                                    onOpenEdit = { editingTodoId = it.id },
                                    onOpenLinked = onOpenLinkedTask
                                )
                            }
                        }
                    }
                } else {
                    if (flatList.isEmpty()) {
                        item(key = "empty_flat") {
                            TodoCalmEmptyCard(
                                title = when {
                                    tokens.isNotEmpty() -> "没有匹配的待办"
                                    activeTab == TodoFilterTab.DONE -> "还没有已完成待办"
                                    else -> "待办清空了"
                                },
                                subtitle = if (tokens.isNotEmpty()) "换个关键词试试" else "在底部直接记一条，回车连录，点开可编辑或转给 Agent"
                            )
                        }
                    } else {
                        item(key = "todo_main_card") {
                            TodoGroupCard(
                                items = flatList,
                                pinnedSet = pinnedOrder.keys,
                                nowSec = nowSec,
                                showProjectTag = activeTab != TodoFilterTab.PERSONAL,
                                onToggle = onToggleManual,
                                onOpenEdit = { editingTodoId = it.id },
                                onOpenLinked = onOpenLinkedTask
                            )
                        }
                    }
                }
                item(key = "bottom_spacer") { Spacer(Modifier.height(10.dp)) }
            }
        }

        // 3. Dedicated Thumb-Zone Todo Quick-Capture Bar (strict 3-part Column layout!)
        HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.6.dp)
        Surface(color = VisorColors.NavBg) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 14.dp, vertical = 9.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    // Compact project归属 chip
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(if (quickProject != null) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .widthIn(max = 110.dp).clickable(enabled = !draft.sending) { showQuickProjectPicker = true }
                            .padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(3.dp)
                    ) {
                        Text(
                            text = quickProject?.name ?: "个人",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            color = if (quickProject != null) VisorColors.Primary else VisorColors.TextSecondary,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis
                        )
                    }

                    // Spacious pill input
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(22.dp))
                            .background(VisorColors.SurfaceMuted)
                            .padding(horizontal = 14.dp, vertical = 9.dp),
                        contentAlignment = Alignment.CenterStart
                    ) {
                        if (quickInput.isEmpty()) {
                            Text(
                                text = "记一条待办，回车连续添加…",
                                fontSize = 14.5.sp,
                                color = VisorColors.TextMuted,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                        BasicTextField(
                            value = quickInput,
                            onValueChange = { quickInput = it },
                            textStyle = TextStyle(fontSize = 14.5.sp, color = VisorColors.TextPrimary),
                            cursorBrush = SolidColor(VisorColors.Primary),
                            maxLines = 3,
                            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                            keyboardActions = KeyboardActions(onSend = { submitQuick() }),
                            modifier = Modifier.fillMaxWidth()
                        )
                    }

                    val canSend = quickInput.isNotBlank() && !draft.sending
                    Box(
                        modifier = Modifier
                            .size(36.dp)
                            .clip(CircleShape)
                            .background(if (canSend) VisorColors.Primary else VisorColors.SurfaceMuted)
                            .clickable(enabled = canSend) { submitQuick() },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Default.Add,
                            contentDescription = "保存待办",
                            tint = if (canSend) Color.White else VisorColors.TextMuted,
                            modifier = Modifier.size(20.dp)
                        )
                    }
                }
            }
        }
    }

    // Quick Project Picker Sheet for new todo
    if (showQuickProjectPicker) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        val maxH = (LocalConfiguration.current.screenHeightDp * 0.72f).dp
        ModalBottomSheet(
            onDismissRequest = { showQuickProjectPicker = false },
            sheetState = sheetState,
            containerColor = VisorColors.CardBg
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(max = maxH)
                    .navigationBarsPadding()
                    .imePadding()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 20.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text("新待办归属", fontSize = 16.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
                TodoProjectOptionRow(
                    label = "个人待办（不归属项目）",
                    selected = quickProject == null,
                    onClick = {
                        quickProject = null
                        showQuickProjectPicker = false
                    }
                )
                allProjects.forEach { proj ->
                    val isSel = quickProject?.let { it.id == proj.id && it.name == proj.name } == true
                    TodoProjectOptionRow(
                        label = proj.name,
                        selected = isSel,
                        onClick = {
                            quickProject = proj
                            showQuickProjectPicker = false
                        }
                    )
                }
                Spacer(Modifier.height(14.dp))
            }
        }
    }

    // Bounded Todo Edit & Agent Incubation BottomSheet (strictly <= 86% screen height + verticalScroll + imePadding)
    if (editingTodo != null) {
        TodoDetailEditSheet(
            todo = editingTodo,
            isPinned = pinnedOrder.containsKey(editingTodo.id),
            allProjects = allProjects,
            onDismiss = { editingTodoId = null },
            onTogglePin = { onTogglePinTodo(editingTodo.id) },
            onSaveContent = { newTitle, newDesc ->
                onUpdateTodoContent(editingTodo.id, newTitle, newDesc) {
                    editingTodoId = null
                }
            },
            onSelectProject = { proj -> onUpdateTodoProject(editingTodo.id, proj) },
            onStageToAgent = {
                editingTodoId = null
                onStageTodoToAgent(editingTodo)
            },
            onExecuteNow = {
                editingTodoId = null
                onExecuteTodo(editingTodo.id)
            },
            onOpenLinked = { lid ->
                editingTodoId = null
                onOpenLinkedTask(lid)
            },
            onDelete = {
                editingTodoId = null
                onDeleteTask(editingTodo.id)
            }
        )
    }
}

@Composable
private fun TodoGroupCard(
    items: List<TaskDto>,
    pinnedSet: Set<String>,
    nowSec: Long,
    showProjectTag: Boolean,
    onToggle: (TaskDto) -> Unit,
    onOpenEdit: (TaskDto) -> Unit,
    onOpenLinked: (String) -> Unit
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(VisorColors.CardBg)
            .border(0.8.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
    ) {
        items.forEachIndexed { idx, todo ->
            val isDone = todo.status == "done"
            val isPinned = pinnedSet.contains(todo.id)
            val ts = todo.createdAt.takeIf { it > 0 } ?: todo.updatedAt
            val ageSec = if (ts > 0) (nowSec - ts).coerceAtLeast(0L) else 0L
            val isStale = !isDone && ageSec >= 3L * 86400L
            val ageLabel = formatTodoRelativeAge(ageSec)

            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .background(if (isPinned && !isDone) VisorColors.PrimarySoft.copy(alpha = 0.35f) else Color.Transparent)
                    .clickable { onOpenEdit(todo) }
                    .padding(horizontal = 14.dp, vertical = 11.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(11.dp)
            ) {
                // Touch-friendly check circle
                Box(
                    modifier = Modifier
                        .size(22.dp)
                        .clip(CircleShape)
                        .background(if (isDone) VisorColors.Emerald else Color.Transparent)
                        .border(
                            width = 1.6.dp,
                            color = if (isDone) VisorColors.Emerald else VisorColors.TextMuted.copy(alpha = 0.7f),
                            shape = CircleShape
                        )
                        .clickable { onToggle(todo) },
                    contentAlignment = Alignment.Center
                ) {
                    if (isDone) {
                        Icon(
                            Icons.Default.Check,
                            contentDescription = "已完成",
                            tint = Color.White,
                            modifier = Modifier.size(14.dp)
                        )
                    }
                }

                Column(
                    modifier = Modifier.weight(1f),
                    verticalArrangement = Arrangement.spacedBy(2.dp)
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        if (isPinned && !isDone) {
                            Icon(
                                Icons.Default.PushPin,
                                contentDescription = "已置顶",
                                tint = VisorColors.Primary,
                                modifier = Modifier.size(13.dp)
                            )
                        }
                        Text(
                            text = todo.title.ifBlank { todo.cleanTitle },
                            fontSize = 14.5.sp,
                            fontWeight = if (isPinned && !isDone) FontWeight.SemiBold else FontWeight.Medium,
                            color = if (isDone) VisorColors.TextMuted else VisorColors.TextPrimary,
                            textDecoration = if (isDone) TextDecoration.LineThrough else TextDecoration.None,
                            maxLines = 2,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f, fill = false)
                        )
                    }
                    val noteLine = todo.description.trim().lineSequence().firstOrNull()?.trim().orEmpty()
                    val hasSubRow = noteLine.isNotBlank() || (showProjectTag && todo.projectName.isNotBlank()) || todo.linkedTaskId.isNotBlank()
                    if (hasSubRow) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            if (showProjectTag && todo.projectName.isNotBlank()) {
                                Text(
                                    text = todo.projectName,
                                    fontSize = 11.sp,
                                    color = VisorColors.TextSecondary,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(VisorColors.SurfaceMuted)
                                        .padding(horizontal = 6.dp, vertical = 1.dp)
                                )
                            }
                            if (todo.linkedTaskId.isNotBlank()) {
                                Text(
                                    text = "查看执行 ›",
                                    fontSize = 11.sp,
                                    fontWeight = FontWeight.Medium,
                                    color = VisorColors.Primary,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(VisorColors.PrimarySoft)
                                        .clickable { onOpenLinked(todo.linkedTaskId) }
                                        .padding(horizontal = 6.dp, vertical = 1.dp)
                                )
                            }
                            if (noteLine.isNotBlank()) {
                                Text(
                                    text = noteLine,
                                    fontSize = 12.sp,
                                    color = VisorColors.TextMuted,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis
                                )
                            }
                        }
                    }
                }

                if (ageLabel.isNotBlank()) {
                    Text(
                        text = ageLabel,
                        fontSize = 11.5.sp,
                        fontWeight = if (isStale) FontWeight.Medium else FontWeight.Normal,
                        color = if (isStale) VisorColors.Amber else VisorColors.TextMuted
                    )
                }
            }
            if (idx < items.lastIndex) {
                HorizontalDivider(
                    color = VisorColors.CardBorder.copy(alpha = 0.7f),
                    thickness = 0.6.dp,
                    modifier = Modifier.padding(start = 47.dp)
                )
            }
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TodoDetailEditSheet(
    todo: TaskDto,
    isPinned: Boolean,
    allProjects: List<LocalProjectDto>,
    onDismiss: () -> Unit,
    onTogglePin: () -> Unit,
    onSaveContent: (String, String) -> Unit,
    onSelectProject: (LocalProjectDto?) -> Unit,
    onStageToAgent: () -> Unit,
    onExecuteNow: () -> Unit,
    onOpenLinked: (String) -> Unit,
    onDelete: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxH = (LocalConfiguration.current.screenHeightDp * 0.86f).dp
    var title by remember(todo.id, todo.title) { mutableStateOf(todo.title) }
    var notes by remember(todo.id, todo.description) { mutableStateOf(todo.description) }
    val isDone = todo.status == "done"
    val dirty = title.trim() != todo.title.trim() || notes != todo.description

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = VisorColors.CardBg
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxH)
                .navigationBarsPadding()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 8.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "编辑待办",
                    fontSize = 17.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (isPinned) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                        .clickable { onTogglePin() }
                        .padding(horizontal = 10.dp, vertical = 5.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    Icon(
                        imageVector = if (isPinned) Icons.Default.PushPin else Icons.Outlined.PushPin,
                        contentDescription = null,
                        tint = if (isPinned) VisorColors.Primary else VisorColors.TextSecondary,
                        modifier = Modifier.size(14.dp)
                    )
                    Text(
                        text = if (isPinned) "已置顶" else "置顶",
                        fontSize = 12.sp,
                        color = if (isPinned) VisorColors.Primary else VisorColors.TextSecondary
                    )
                }
            }

            OutlinedTextField(
                value = title,
                onValueChange = { title = it },
                label = { Text("标题") },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(12.dp),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = VisorColors.Primary,
                    unfocusedBorderColor = VisorColors.CardBorder
                )
            )

            OutlinedTextField(
                value = notes,
                onValueChange = { notes = it },
                label = { Text("备注 / 给 Agent 的补充要求") },
                placeholder = { Text("补充背景、链接或验收标准…", color = VisorColors.TextMuted) },
                minLines = 2,
                maxLines = 5,
                modifier = Modifier.fillMaxWidth(),
                shape = RoundedCornerShape(12.dp),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = VisorColors.Primary,
                    unfocusedBorderColor = VisorColors.CardBorder
                )
            )

            // Project chips
            Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                Text("归属项目", fontSize = 12.sp, color = VisorColors.TextSecondary)
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    val isPersonal = todo.projectName.isBlank()
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(if (isPersonal) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                            .clickable { onSelectProject(null) }
                            .padding(horizontal = 11.dp, vertical = 5.dp)
                    ) {
                        Text(
                            "个人待办",
                            fontSize = 12.sp,
                            color = if (isPersonal) VisorColors.Primary else VisorColors.TextSecondary,
                            fontWeight = if (isPersonal) FontWeight.SemiBold else FontWeight.Normal
                        )
                    }
                    allProjects.forEach { proj ->
                        val selected = todo.projectName.equals(proj.name, ignoreCase = true)
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (selected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
                                .clickable { onSelectProject(proj) }
                                .padding(horizontal = 11.dp, vertical = 5.dp)
                        ) {
                            Text(
                                proj.name,
                                fontSize = 12.sp,
                                color = if (selected) VisorColors.Primary else VisorColors.TextSecondary,
                                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal
                            )
                        }
                    }
                }
            }

            // Primary actions: Save + Stage to Agent / Execute
            if (dirty) {
                Button(
                    onClick = { onSaveContent(title, notes) },
                    modifier = Modifier.fillMaxWidth().height(42.dp),
                    shape = RoundedCornerShape(999.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.InkButtonBg, contentColor = VisorColors.InkButtonFg)
                ) {
                    Text("保存修改", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                }
            }

            if (!isDone) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    OutlinedButton(
                        onClick = {
                            if (dirty) onSaveContent(title, notes)
                            onStageToAgent()
                        },
                        modifier = Modifier.weight(1f).height(40.dp),
                        shape = RoundedCornerShape(999.dp)
                    ) {
                        Icon(Icons.AutoMirrored.Filled.ArrowForward, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("转给 Agent", fontSize = 13.sp, maxLines = 1)
                    }
                    Button(
                        onClick = {
                            if (dirty) onSaveContent(title, notes)
                            onExecuteNow()
                        },
                        modifier = Modifier.weight(1f).height(40.dp),
                        shape = RoundedCornerShape(999.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary, contentColor = Color.White)
                    ) {
                        Icon(Icons.Default.PlayArrow, contentDescription = null, modifier = Modifier.size(16.dp))
                        Spacer(Modifier.width(4.dp))
                        Text("直接执行", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
                    }
                }
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                if (todo.linkedTaskId.isNotBlank()) {
                    TextButton(onClick = { onOpenLinked(todo.linkedTaskId) }) {
                        Text("查看关联执行 ›", color = VisorColors.Primary, fontSize = 13.sp)
                    }
                } else {
                    Spacer(Modifier.width(1.dp))
                }
                TextButton(onClick = onDelete) {
                    Icon(Icons.Default.DeleteOutline, contentDescription = null, tint = VisorColors.Coral, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(4.dp))
                    Text("删除待办", color = VisorColors.Coral, fontSize = 13.sp)
                }
            }
            Spacer(Modifier.height(10.dp))
        }
    }
}

@Composable
private fun TodoProjectOptionRow(label: String, selected: Boolean, onClick: () -> Unit) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(if (selected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = label,
            fontSize = 14.sp,
            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
            color = if (selected) VisorColors.Primary else VisorColors.TextPrimary,
            modifier = Modifier.weight(1f)
        )
        if (selected) {
            Icon(Icons.Default.Check, contentDescription = null, tint = VisorColors.Primary, modifier = Modifier.size(18.dp))
        }
    }
}

@Composable
private fun TodoCalmEmptyCard(title: String, subtitle: String) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(VisorColors.CardBg)
            .border(0.8.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
            .padding(horizontal = 20.dp, vertical = 32.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp)
    ) {
        Text(title, fontSize = 15.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
        Text(subtitle, fontSize = 12.5.sp, color = VisorColors.TextSecondary)
    }
}

private fun formatTodoRelativeAge(ageSec: Long): String {
    if (ageSec < 60) return "刚刚"
    val mins = ageSec / 60
    if (mins < 60) return "${mins}分钟前"
    val hrs = mins / 60
    if (hrs < 24) return "${hrs}小时前"
    val days = hrs / 24
    return "${days}天前"
}
