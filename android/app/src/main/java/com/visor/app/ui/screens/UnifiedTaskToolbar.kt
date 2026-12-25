package com.visor.app.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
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
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Search
import androidx.compose.material.icons.filled.Sort
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.ui.components.GuardedSheetDragHandle
import com.visor.app.ui.components.UnifiedFilterState
import com.visor.app.ui.components.UnifiedGroupBy
import com.visor.app.ui.components.UnifiedPrimaryTab
import com.visor.app.ui.components.UnifiedProjectFacet
import com.visor.app.ui.components.UnifiedSortBy
import com.visor.app.ui.components.UnifiedStatusFilter
import com.visor.app.ui.components.UnifiedTaskCatalog
import com.visor.app.ui.components.UnifiedTaskItem
import com.visor.app.ui.components.createSheetContentNestedScrollConnection
import com.visor.app.ui.components.observeSheetTouch
import com.visor.app.ui.components.rememberSheetDismissGuard
import com.visor.app.ui.theme.VisorColors

@Composable
internal fun CatalogSearchField(
    query: String,
    onQueryChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier
) {
    val focusManager = LocalFocusManager.current
    val shape = RoundedCornerShape(14.dp)
    BasicTextField(
        value = query,
        onValueChange = onQueryChange,
        singleLine = true,
        textStyle = TextStyle(color = VisorColors.TextPrimary, fontSize = 13.sp),
        cursorBrush = SolidColor(VisorColors.Primary),
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        keyboardActions = KeyboardActions(onSearch = { focusManager.clearFocus() }),
        modifier = modifier.fillMaxWidth()
            .clip(shape)
            .background(VisorColors.SurfaceMuted)
            .border(0.6.dp, VisorColors.CardBorder, shape),
        decorationBox = { innerTextField ->
            Row(
                modifier = Modifier.fillMaxWidth().heightIn(min = 38.dp).padding(start = 12.dp, end = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Icon(Icons.Default.Search, contentDescription = null, tint = VisorColors.TextMuted, modifier = Modifier.size(16.dp))
                Box(Modifier.weight(1f).padding(vertical = 6.dp)) {
                    if (query.isEmpty()) {
                        Text(placeholder, color = VisorColors.TextMuted, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                    innerTextField()
                }
                if (query.isNotEmpty()) {
                    Box(
                        modifier = Modifier.size(34.dp).clip(CircleShape)
                            .clickable(role = Role.Button) { onQueryChange("") },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(Icons.Default.Close, contentDescription = "清空搜索", tint = VisorColors.TextSecondary, modifier = Modifier.size(15.dp))
                    }
                }
            }
        }
    )
}

internal fun buildHighlightedText(
    text: String,
    tokens: List<String>,
    highlightBg: Color,
    highlightFg: Color
): AnnotatedString {
    val words = tokens.filter { it.isNotEmpty() }.distinct().sortedByDescending { it.length }
    if (words.isEmpty() || text.isEmpty()) return AnnotatedString(text)
    val pattern = Regex(words.joinToString("|") { Regex.escape(it) }, RegexOption.IGNORE_CASE)
    return buildAnnotatedString {
        append(text)
        for (match in pattern.findAll(text)) {
            addStyle(SpanStyle(background = highlightBg, color = highlightFg), match.range.first, match.range.last + 1)
        }
    }
}

@Composable
internal fun DispatchPrimaryTabs(
    tab: UnifiedPrimaryTab,
    counts: Map<UnifiedPrimaryTab, Int>,
    hasFailure: Boolean,
    onTabChange: (UnifiedPrimaryTab) -> Unit,
    modifier: Modifier = Modifier
) {
    Row(
        modifier = modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(3.dp)
    ) {
        UnifiedPrimaryTab.entries.forEach { option ->
            val count = counts[option] ?: 0
            val dot = when {
                count == 0 -> null
                option == UnifiedPrimaryTab.ATTENTION -> if (hasFailure) VisorColors.Coral else VisorColors.Amber
                option == UnifiedPrimaryTab.ACTIVE -> VisorColors.Primary
                else -> null
            }
            CatalogPill(option.label, tab == option, count.takeIf { it > 0 }, dot) { onTabChange(option) }
        }
    }
}

@Composable
internal fun DispatchCatalogToolbar(
    items: List<UnifiedTaskItem>,
    filters: UnifiedFilterState,
    groupCount: Int,
    allExpanded: Boolean,
    onFiltersChange: (UnifiedFilterState) -> Unit,
    onToggleGroups: () -> Unit,
    onOpenProjects: () -> Unit
) {
    val statusCounts = remember(items, filters) { UnifiedTaskCatalog.computeStatusCounts(items, filters) }
    val tools = remember(items, filters) { UnifiedTaskCatalog.computeToolFacets(items, filters) }
    val projects = remember(items, filters) { UnifiedTaskCatalog.computeProjectFacets(items, filters) }
    val showTools = tools.size >= 2 || filters.agentFilter != "all"
    val showProjects = projects.size >= 2 || filters.projectFilter != "all"
    val overflowProjects = projects.drop(6)
    var sortOpen by remember { mutableStateOf(false) }

    Column(verticalArrangement = Arrangement.spacedBy(5.dp)) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(4.dp)
        ) {
            Row(
                modifier = Modifier.weight(1f).horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(3.dp)
            ) {
                UnifiedGroupBy.entries.forEach { option ->
                    CatalogPill(option.label, filters.groupBy == option) {
                        onFiltersChange(filters.copy(groupBy = option))
                    }
                }
            }
            Box {
                Box(
                    Modifier.size(34.dp).clip(CircleShape)
                        .background(if (filters.sortBy == UnifiedSortBy.DEFAULT) VisorColors.SurfaceMuted else VisorColors.PrimarySoft)
                        .clickable(role = Role.Button) { sortOpen = true },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(Icons.Default.Sort, "排序 · ${filters.sortBy.label}", tint = VisorColors.TextPrimary, modifier = Modifier.size(17.dp))
                }
                DropdownMenu(
                    expanded = sortOpen,
                    onDismissRequest = { sortOpen = false },
                    containerColor = VisorColors.CardBg
                ) {
                    UnifiedSortBy.entries.forEach { option ->
                        DropdownMenuItem(
                            text = { Text(option.label, color = VisorColors.TextPrimary, maxLines = 1) },
                            trailingIcon = {
                                if (filters.sortBy == option) {
                                    Icon(Icons.Default.Check, contentDescription = "已选中", tint = VisorColors.Primary)
                                }
                            },
                            onClick = {
                                sortOpen = false
                                onFiltersChange(filters.copy(sortBy = option))
                            }
                        )
                    }
                }
            }
            if (groupCount > 1) {
                CatalogPill(if (allExpanded) "全部收起" else "全部展开", onClick = onToggleGroups)
            }
        }

        Row(
            modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(4.dp)
        ) {
            UnifiedStatusFilter.entries.forEach { option ->
                val dot = when (option) {
                    UnifiedStatusFilter.ALL -> null
                    UnifiedStatusFilter.ATTENTION -> VisorColors.Amber
                    UnifiedStatusFilter.RUNNING -> VisorColors.Primary
                    UnifiedStatusFilter.QUEUED, UnifiedStatusFilter.IDLE -> VisorColors.TextMuted
                    UnifiedStatusFilter.DONE -> VisorColors.Emerald
                    UnifiedStatusFilter.FAILED -> VisorColors.Coral
                }
                CatalogPill(option.label, filters.statusFilter == option, statusCounts[option], dot) {
                    onFiltersChange(filters.copy(statusFilter = option))
                }
            }
        }

        if (showTools || showProjects) {
            Row(
                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp)
            ) {
                if (showTools) {
                    Text("工具", fontSize = 11.sp, color = VisorColors.TextMuted)
                    tools.forEach { tool ->
                        val selected = filters.agentFilter == tool.key
                        CatalogPill(tool.label, selected, tool.count) {
                            onFiltersChange(filters.copy(agentFilter = if (selected) "all" else tool.key))
                        }
                    }
                }
                if (showProjects) {
                    Text("项目", fontSize = 11.sp, color = VisorColors.TextMuted)
                    projects.take(6).forEach { project ->
                        val selected = filters.projectFilter == project.name
                        CatalogPill(project.name, selected, project.count, VisorColors.Primary.takeIf { project.runningCount > 0 }) {
                            onFiltersChange(filters.copy(projectFilter = if (selected) "all" else project.name))
                        }
                    }
                    if (overflowProjects.isNotEmpty()) {
                        CatalogPill("更多项目 (+${overflowProjects.size})", overflowProjects.any { it.name == filters.projectFilter }) {
                            onOpenProjects()
                        }
                    }
                }
            }
        }
    }
}

@Composable
internal fun CatalogFilterResult(matched: Int, total: Int, onClear: () -> Unit) {
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
        Text("命中 $matched / $total 项", Modifier.weight(1f), color = VisorColors.TextSecondary, fontSize = 12.sp, maxLines = 1)
        TextButton(onClick = onClear) {
            Text("清空筛选", maxLines = 1, color = VisorColors.Primary, fontSize = 12.sp)
        }
    }
}

@Composable
internal fun EmptyCatalogResult(conditions: List<String>, onClear: () -> Unit) {
    VisorCard(Modifier.fillMaxWidth()) {
        Column(
            modifier = Modifier.fillMaxWidth().padding(16.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            Text("没有匹配的会话或任务", color = VisorColors.TextPrimary, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
            Text(conditions.joinToString(" · "), color = VisorColors.TextSecondary, fontSize = 12.sp, maxLines = 3, overflow = TextOverflow.Ellipsis)
            Button(onClick = onClear) { Text("清空筛选条件") }
        }
    }
}

@Composable
private fun CatalogPill(
    label: String,
    isSelected: Boolean = false,
    count: Int? = null,
    dot: Color? = null,
    onClick: () -> Unit
) {
    val shape = RoundedCornerShape(999.dp)
    Row(
        modifier = Modifier.clip(shape)
            .background(if (isSelected) VisorColors.PrimarySoft else VisorColors.SurfaceMuted)
            .semantics { this.selected = isSelected }
            .clickable(role = Role.Button, onClick = onClick)
            .heightIn(min = 32.dp)
            .padding(horizontal = 6.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(3.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        if (dot != null) Box(Modifier.size(5.dp).clip(CircleShape).background(dot))
        Text(
            label,
            color = if (isSelected) VisorColors.Primary else VisorColors.TextSecondary,
            fontSize = 11.sp,
            fontWeight = if (isSelected) FontWeight.SemiBold else FontWeight.Medium,
            maxLines = 1,
            softWrap = false,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.widthIn(max = 112.dp)
        )
        if (count != null) {
            Text(
                if (count > 999) "999+" else count.toString(),
                color = if (isSelected) VisorColors.Primary else VisorColors.TextMuted,
                fontSize = 10.sp,
                maxLines = 1,
                softWrap = false
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun CatalogProjectFilterSheet(
    projects: List<UnifiedProjectFacet>,
    selectedProject: String,
    onSelect: (String) -> Unit,
    onDismiss: () -> Unit
) {
    val focusManager = LocalFocusManager.current
    val listState = rememberLazyListState()
    val guard = rememberSheetDismissGuard()
    val isAtTop = remember(listState) { { !listState.canScrollBackward } }
    val sheetState = rememberModalBottomSheetState(
        skipPartiallyExpanded = true,
        confirmValueChange = { guard.confirmSheetValueChange(it, isAtTop()) }
    )
    val connection = remember(guard, isAtTop, focusManager) {
        createSheetContentNestedScrollConnection(guard, isAtTop, focusManager)
    }
    val maxHeight = (LocalConfiguration.current.screenHeightDp * 0.86f).dp
    var query by remember { mutableStateOf("") }
    val visibleProjects = remember(projects, query) {
        val tokens = UnifiedTaskCatalog.parseSearchTokens(query)
        projects.filter { project -> tokens.all { it in project.name.lowercase() } }
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        modifier = Modifier.heightIn(max = maxHeight),
        sheetState = sheetState,
        containerColor = VisorColors.CardBg,
        dragHandle = { GuardedSheetDragHandle(guard, isAtTop) }
    ) {
        Column(
            Modifier.fillMaxWidth().heightIn(max = maxHeight).navigationBarsPadding().imePadding()
                .observeSheetTouch(guard, onHandle = false, isAtTop = isAtTop)
                .padding(horizontal = 16.dp),
            verticalArrangement = Arrangement.spacedBy(6.dp)
        ) {
            Text("更多项目", color = VisorColors.TextPrimary, fontSize = 17.sp, fontWeight = FontWeight.SemiBold)
            CatalogSearchField(query, { query = it }, "搜索项目名")
            LazyColumn(
                state = listState,
                modifier = Modifier.fillMaxWidth().weight(1f, fill = false).nestedScroll(connection)
            ) {
                if (visibleProjects.isEmpty()) {
                    item { Text("没有匹配项目", color = VisorColors.TextMuted, modifier = Modifier.padding(vertical = 12.dp)) }
                }
                items(visibleProjects, key = { it.name }) { project ->
                    val isSelected = project.name == selectedProject
                    Row(
                        modifier = Modifier.fillMaxWidth().clip(RoundedCornerShape(8.dp))
                            .background(if (isSelected) VisorColors.PrimarySoft else Color.Transparent)
                            .semantics { this.selected = isSelected }
                            .clickable(role = Role.Button) { onSelect(if (isSelected) "all" else project.name) }
                            .padding(horizontal = 12.dp, vertical = 10.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Text(project.name, Modifier.weight(1f), color = VisorColors.TextPrimary, fontSize = 13.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(project.count.toString(), color = VisorColors.TextMuted, fontSize = 12.sp)
                        if (isSelected) Icon(Icons.Default.Check, "已选中", tint = VisorColors.Primary, modifier = Modifier.size(16.dp))
                    }
                }
            }
            TextButton(
                onClick = {
                    guard.requestExplicitDismiss()
                    onDismiss()
                },
                modifier = Modifier.align(Alignment.End)
            ) {
                Text("关闭")
            }
        }
    }
}
