package com.visor.app.ui.screens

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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.DateRange
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.DateRangePicker
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberDateRangePickerState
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
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.UsageDailyBucketDto
import com.visor.app.data.UsageModelStatDto
import com.visor.app.data.UsageProjectStatDto
import com.visor.app.data.UsageQuotaInfoDto
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.theme.VisorColors
import java.text.SimpleDateFormat
import java.util.Calendar
import java.util.Date
import java.util.Locale
import java.util.TimeZone
import kotlin.math.max

private val ClaudeBlue = Color(0xFF3B82F6)
private val AgyPurple = Color(0xFF8B5CF6)
private val OmpEmerald = Color(0xFF10B981)

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun UsageStatsScreen(
    state: VisorUiState,
    onSelectRange: (String) -> Unit,
    onSelectCustomRange: (startDate: String, endDate: String) -> Unit = { _, _ -> },
    onDrillDate: (String) -> Unit = {},
    onSelectAgentFilter: (String) -> Unit = {},
    onToggleAgentFilter: (String) -> Unit = {},
    onSelectModelFilter: (String) -> Unit = {},
    onToggleModelFilter: (String) -> Unit = {},
    onSelectProjectFilter: (String) -> Unit = {},
    onToggleProjectFilter: (String) -> Unit = {},
    onResetFilters: () -> Unit = {},
    onToggleTokenMode: () -> Unit = {},
    onToggleCurrency: () -> Unit,
    onRefresh: () -> Unit,
    onOpenProject: (String) -> Unit
) {
    val stats = state.usageStats
    val isCny = state.usageCurrencyCny
    val isNet = state.usageNetTokenMode

    var showDatePicker by remember { mutableStateOf(false) }
    var activePickerKind by remember { mutableStateOf<String?>(null) } // "agent" | "model" | "project"

    val hasAnyFilter = state.usageFilterAgent.isNotBlank() ||
        state.usageFilterModel.isNotBlank() ||
        state.usageFilterProject.isNotBlank()

    val availableAgents = remember(stats, state.usageFilterAgent) {
        val raw = stats?.filterOptions?.agents?.takeIf { it.isNotEmpty() }
            ?: stats?.byAgent?.map { it.agent }?.filter { it.isNotBlank() }
            ?: listOf("antigravity", "codex", "claude", "omp")
        val set = raw.map { it.lowercase(Locale.US) }.toMutableSet()
        if (state.usageFilterAgent.isNotBlank()) set.add(state.usageFilterAgent.lowercase(Locale.US))
        val order = listOf("antigravity", "codex", "claude", "omp")
        order.filter { it in set } + set.filter { it !in order }.sorted()
    }

    val availableModels = remember(stats, state.usageFilterModel) {
        val raw = stats?.filterOptions?.models?.takeIf { it.isNotEmpty() }
            ?: stats?.byModel?.map { it.model }?.filter { it.isNotBlank() }
            ?: emptyList()
        val dedup = linkedSetOf<String>()
        if (state.usageFilterModel.isNotBlank()) dedup.add(state.usageFilterModel)
        raw.forEach { if (it.isNotBlank()) dedup.add(it) }
        dedup.toList()
    }

    val availableProjects = remember(stats, state.usageFilterProject) {
        val raw = stats?.filterOptions?.projects?.takeIf { it.isNotEmpty() }
            ?: stats?.byProject?.map { it.project }?.filter { it.isNotBlank() }
            ?: emptyList()
        val dedup = linkedSetOf<String>()
        if (state.usageFilterProject.isNotBlank()) dedup.add(state.usageFilterProject)
        raw.forEach { if (it.isNotBlank()) dedup.add(it) }
        dedup.toList()
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        // Header
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = "统计",
                    fontSize = 22.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary
                )
                val subtitle = buildString {
                    if (!stats?.nodeName.isNullOrBlank()) {
                        append(stats?.nodeName)
                        append(" · ")
                    }
                    val startD = stats?.startDate.orEmpty()
                    val endD = stats?.endDate.orEmpty()
                    if (startD.isNotBlank() && endD.isNotBlank()) {
                        append(if (startD == endD) startD else "$startD ~ $endD")
                    } else {
                        append("Token、费用与项目活跃度")
                    }
                }
                Text(
                    text = subtitle,
                    fontSize = 12.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = if (isNet) VisorColors.PrimarySoft else VisorColors.SurfaceMuted,
                    modifier = Modifier.clickable { onToggleTokenMode() }
                ) {
                    Text(
                        text = if (isNet) "净增量" else "含缓存",
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = if (isNet) VisorColors.Primary else VisorColors.TextPrimary,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp)
                    )
                }
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = VisorColors.SurfaceMuted,
                    modifier = Modifier.clickable { onToggleCurrency() }
                ) {
                    Text(
                        text = if (isCny) "¥ CNY" else "$ USD",
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.TextPrimary,
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp)
                    )
                }
                IconButton(onClick = onRefresh, modifier = Modifier.size(34.dp)) {
                    Icon(
                        imageVector = Icons.Filled.Refresh,
                        contentDescription = "刷新统计",
                        tint = VisorColors.TextSecondary,
                        modifier = Modifier.size(20.dp)
                    )
                }
            }
        }

        // Scrollable Date Range Bar
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 2.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(VisorColors.SurfaceMuted)
                .horizontalScroll(rememberScrollState())
                .padding(3.dp),
            horizontalArrangement = Arrangement.spacedBy(2.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            val customLabel = remember(state.usageRange, state.usageStartDate, state.usageEndDate) {
                if (state.usageRange == "custom" && state.usageStartDate.length >= 10 && state.usageEndDate.length >= 10) {
                    val s = state.usageStartDate.substring(5).replace('-', '/')
                    val e = state.usageEndDate.substring(5).replace('-', '/')
                    if (s == e) s else "$s–$e"
                } else if (state.usageRange == "60d") {
                    "60天"
                } else {
                    "自定义"
                }
            }
            val ranges = listOf(
                "today" to "今日",
                "yesterday" to "昨日",
                "3d" to "近3天",
                "7d" to "7天",
                "30d" to "30天",
                "all" to "全部",
                "custom" to customLabel
            )
            ranges.forEach { (key, label) ->
                val active = state.usageRange == key || (key == "custom" && state.usageRange == "60d")
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (active) VisorColors.CardBg else Color.Transparent)
                        .clickable {
                            if (key == "custom") showDatePicker = true
                            else onSelectRange(key)
                        }
                        .padding(horizontal = 11.dp, vertical = 7.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    if (key == "custom") {
                        Icon(
                            imageVector = Icons.Filled.DateRange,
                            contentDescription = null,
                            tint = if (active) VisorColors.Primary else VisorColors.TextSecondary,
                            modifier = Modifier.size(13.dp)
                        )
                    }
                    Text(
                        text = label,
                        fontSize = 12.5.sp,
                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                        color = if (active) VisorColors.TextPrimary else VisorColors.TextSecondary,
                        maxLines = 1,
                        softWrap = false
                    )
                }
            }
        }

        Spacer(Modifier.height(6.dp))

        // Compact Multi-Dimensional Filter Chip Strip (Agent / Model / Project / Reset)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 2.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            UsageFilterChip(
                label = if (state.usageFilterAgent.isNotBlank()) {
                    "工具: ${usageAgentLabel(state.usageFilterAgent)}"
                } else {
                    "全部工具 ▾"
                },
                active = state.usageFilterAgent.isNotBlank(),
                dotColor = if (state.usageFilterAgent.isNotBlank()) usageAgentColor(state.usageFilterAgent) else null,
                onClick = { activePickerKind = "agent" }
            )
            UsageFilterChip(
                label = if (state.usageFilterModel.isNotBlank()) {
                    "模型: ${state.usageFilterModel.substringAfterLast('/')}"
                } else {
                    "全部模型 ▾"
                },
                active = state.usageFilterModel.isNotBlank(),
                onClick = { activePickerKind = "model" }
            )
            UsageFilterChip(
                label = if (state.usageFilterProject.isNotBlank()) {
                    "项目: ${state.usageFilterProject}"
                } else {
                    "全部项目 ▾"
                },
                active = state.usageFilterProject.isNotBlank(),
                onClick = { activePickerKind = "project" }
            )
            if (hasAnyFilter) {
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = VisorColors.SurfaceMuted,
                    modifier = Modifier.clickable { onResetFilters() }
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 10.dp, vertical = 6.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(3.dp)
                    ) {
                        Icon(
                            imageVector = Icons.Filled.Close,
                            contentDescription = "重置筛选",
                            tint = VisorColors.TextSecondary,
                            modifier = Modifier.size(13.dp)
                        )
                        Text(
                            text = "重置",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.TextSecondary
                        )
                    }
                }
            }
        }

        Spacer(Modifier.height(6.dp))

        when {
            state.usageStatsLoading && stats == null -> {
                Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        CircularProgressIndicator(color = VisorColors.Primary, strokeWidth = 2.5.dp, modifier = Modifier.size(28.dp))
                        Text("正在汇总本机 Token 与项目统计…", fontSize = 13.sp, color = VisorColors.TextSecondary)
                    }
                }
            }

            state.usageStatsError.isNotBlank() && stats == null -> {
                Box(modifier = Modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
                    Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text("加载统计失败", fontSize = 15.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Coral)
                        Text(state.usageStatsError, fontSize = 12.5.sp, color = VisorColors.TextSecondary)
                        TextButton(onClick = onRefresh) { Text("重试", color = VisorColors.Primary) }
                    }
                }
            }

            stats == null -> {
                Box(modifier = Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                    TextButton(onClick = onRefresh) { Text("加载本地统计", color = VisorColors.Primary) }
                }
            }

            else -> {
                val tot = stats.totals
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(horizontal = 16.dp, vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    if (state.usageStatsLoading) {
                        item("loading_banner") {
                            Row(
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 4.dp),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                CircularProgressIndicator(color = VisorColors.Primary, strokeWidth = 2.dp, modifier = Modifier.size(14.dp))
                                Text("正在更新筛选统计…", fontSize = 12.sp, color = VisorColors.TextSecondary)
                            }
                        }
                    }

                    // 2x2 KPI Grid
                    item("kpi_row_1") {
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            val netTot = tot.effectiveNetTokens()
                            val mainTok = if (isNet) netTot else tot.totalTokens
                            val (tokMain, tokYiBadge) = formatUsageTokenParts(mainTok)
                            val ampRatio = if (netTot > 0L && tot.totalTokens > (netTot * 1.15).toLong()) {
                                String.format(Locale.US, " (%.1f×)", tot.totalTokens.toDouble() / netTot.toDouble())
                            } else ""
                            UsageKpiCard(
                                modifier = Modifier.weight(1f),
                                label = if (isNet) "净增量 Token" else "总 Token",
                                value = tokMain,
                                valueBadge = tokYiBadge,
                                valueColor = VisorColors.Primary,
                                sub = if (isNet) {
                                    "含缓存 ${fmtCompactTokens(tot.totalTokens)}$ampRatio · 入 ${fmtCompactTokens(tot.inputTokens)} · 出 ${fmtCompactTokens(tot.outputTokens)}"
                                } else {
                                    "净增 ${fmtCompactTokens(netTot)} · 入 ${fmtCompactTokens(tot.inputTokens)} · 缓 ${fmtCompactTokens(tot.cacheReadTokens)} · 出 ${fmtCompactTokens(tot.outputTokens)}"
                                }
                            )
                            UsageKpiCard(
                                modifier = Modifier.weight(1f),
                                label = "估算费用",
                                value = fmtCost(tot.estimatedCostUsd, tot.estimatedCostCny, isCny),
                                valueColor = VisorColors.TextPrimary,
                                sub = "按公开列表价估算"
                            )
                        }
                    }

                    item("kpi_row_2") {
                        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            UsageKpiCard(
                                modifier = Modifier.weight(1f),
                                label = "缓存命中率",
                                value = String.format(Locale.US, "%.1f%%", tot.cacheHitRate),
                                valueColor = VisorColors.Emerald,
                                sub = "细粒度会话 ${stats.detailedSessions} 个",
                                progress = (tot.cacheHitRate / 100.0).toFloat().coerceIn(0f, 1f)
                            )
                            UsageKpiCard(
                                modifier = Modifier.weight(1f),
                                label = "项目与会话",
                                value = "${stats.activeProjects} 项目",
                                valueColor = VisorColors.TextPrimary,
                                sub = "${stats.totalSessions} 会话 · ${fmtCompactTokens(stats.totalSteps.toLong())} 步"
                            )
                        }
                    }

                    // Live Quotas (Antigravity + Codex + Claude Code)
                    val agyQuotas = stats.quotas.filter { it.agent == "antigravity" }
                    val claudeQuotas = stats.quotas.filter { it.agent == "claude" }
                    val codexQuotas = stats.quotas.filter { it.agent != "antigravity" && it.agent != "claude" }
                    if (agyQuotas.isNotEmpty()) {
                        item("agy_quotas_card") {
                            Surface(
                                shape = RoundedCornerShape(16.dp),
                                color = VisorColors.CardBg,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                            ) {
                                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                                            Box(Modifier.size(8.dp).clip(CircleShape).background(AgyPurple))
                                            Text("Antigravity 实时配额", fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                                        }
                                        Text("agy CLI", fontSize = 11.sp, color = VisorColors.TextMuted)
                                    }
                                    agyQuotas.forEach { q -> QuotaRow(q) }
                                }
                            }
                        }
                    }

                    if (claudeQuotas.isNotEmpty()) {
                        item("claude_quotas_card") {
                            Surface(
                                shape = RoundedCornerShape(16.dp),
                                color = VisorColors.CardBg,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                            ) {
                                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                                            Box(Modifier.size(8.dp).clip(CircleShape).background(ClaudeBlue))
                                            val planTag = claudeQuotas.firstOrNull { it.planType.isNotBlank() }?.planType?.uppercase(Locale.US)?.replace("_", " ").orEmpty()
                                            Text(
                                                text = if (planTag.isNotBlank()) "Claude Code 实时配额 ($planTag)" else "Claude Code 实时配额",
                                                fontSize = 14.sp,
                                                fontWeight = FontWeight.SemiBold,
                                                color = VisorColors.TextPrimary
                                            )
                                        }
                                        Text("OAuth", fontSize = 11.sp, color = VisorColors.TextMuted)
                                    }
                                    claudeQuotas.forEach { q -> QuotaRow(q) }
                                }
                            }
                        }
                    }

                    if (codexQuotas.isNotEmpty() || stats.codexResetCredits != null || stats.codexResetFeed != null) {
                        item("codex_quotas_card") {
                            Surface(
                                shape = RoundedCornerShape(16.dp),
                                color = VisorColors.CardBg,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                            ) {
                                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(7.dp)) {
                                            Box(Modifier.size(8.dp).clip(CircleShape).background(VisorColors.Primary))
                                            val planTag = codexQuotas.firstOrNull { it.planType.isNotBlank() }?.planType?.uppercase(Locale.US).orEmpty()
                                            Text(
                                                text = if (planTag.isNotBlank()) "Codex 实时配额 ($planTag)" else "Codex 实时配额",
                                                fontSize = 14.sp,
                                                fontWeight = FontWeight.SemiBold,
                                                color = VisorColors.TextPrimary
                                            )
                                        }
                                        val rc = stats.codexResetCredits
                                        if (rc != null && rc.availableCount > 0) {
                                            Surface(shape = RoundedCornerShape(999.dp), color = VisorColors.EmeraldSoft) {
                                                Text(
                                                    text = "重置券 ×${rc.availableCount}",
                                                    fontSize = 11.sp,
                                                    fontWeight = FontWeight.SemiBold,
                                                    color = VisorColors.Emerald,
                                                    modifier = Modifier.padding(horizontal = 8.dp, vertical = 2.dp)
                                                )
                                            }
                                        }
                                    }
                                    codexQuotas.forEach { q -> QuotaRow(q) }
                                    val rf = stats.codexResetFeed
                                    if (rf != null && rf.lastResetLabel.isNotBlank()) {
                                        HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp)
                                        Text(
                                            text = rf.lastResetLabel,
                                            fontSize = 11.5.sp,
                                            fontWeight = if (rf.resetToday) FontWeight.SemiBold else FontWeight.Normal,
                                            color = if (rf.resetToday) VisorColors.Emerald else VisorColors.TextMuted
                                        )
                                    }
                                }
                            }
                        }
                    }

                    // Active Agents Environment Strip (Tap to cross-filter)
                    if (stats.byAgent.isNotEmpty()) {
                        item("env_and_quotas") {
                            Surface(
                                shape = RoundedCornerShape(16.dp),
                                color = VisorColors.CardBg,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                            ) {
                                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Text("引擎消耗总览", fontSize = 14.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                                        Text("点击筛选", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                                    }
                                    stats.byAgent.forEach { a ->
                                        val isAct = state.usageFilterAgent.equals(a.agent, ignoreCase = true)
                                        val dotColor = usageAgentColor(a.agent)
                                        val rightText = if (a.tokenTracked) {
                                            "${fmtCompactTokens(a.tokens.displayTokens(isNet))} · ${fmtCost(a.tokens.estimatedCostUsd, a.tokens.estimatedCostCny, isCny)}"
                                        } else if (a.steps > 0) {
                                            "${fmtCompactTokens(a.steps.toLong())} 步 · ${a.sessions} 会话"
                                        } else {
                                            "${max(a.tasks, a.sessions)} 次"
                                        }
                                        Row(
                                            modifier = Modifier
                                                .fillMaxWidth()
                                                .clip(RoundedCornerShape(10.dp))
                                                .background(if (isAct) VisorColors.PrimarySoft else Color.Transparent)
                                                .clickable { onToggleAgentFilter(a.agent) }
                                                .padding(horizontal = 8.dp, vertical = 6.dp),
                                            verticalAlignment = Alignment.CenterVertically,
                                            horizontalArrangement = Arrangement.SpaceBetween
                                        ) {
                                            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.weight(1f)) {
                                                Box(Modifier.size(8.dp).clip(CircleShape).background(dotColor))
                                                Spacer(Modifier.width(8.dp))
                                                Column(modifier = Modifier.weight(1f)) {
                                                    Text(a.displayName.ifBlank { usageAgentLabel(a.agent) }, fontSize = 13.5.sp, fontWeight = FontWeight.Medium, color = VisorColors.TextPrimary)
                                                    val meta = listOf(a.activeModel, if (a.provider != "custom") a.provider else "").filter { it.isNotBlank() }.joinToString(" · ")
                                                    if (meta.isNotBlank()) {
                                                        Text(meta, fontSize = 11.5.sp, color = VisorColors.TextMuted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                                    }
                                                }
                                            }
                                            Text(rightText, fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextSecondary)
                                        }
                                    }
                                }
                            }
                        }
                    }

                    // Daily Token Trend (Tap a bar to drill down to that single day)
                    if (stats.daily.isNotEmpty()) {
                        item("daily_trend") {
                            val selectedSingleDay = if (state.usageRange == "custom" && state.usageStartDate == state.usageEndDate) {
                                state.usageStartDate
                            } else {
                                ""
                            }
                            DailyTrendCard(
                                daily = stats.daily,
                                isNetMode = isNet,
                                hasOmp = stats.daily.any { it.ompTokens > 0L } || stats.byAgent.any { it.agent == "omp" },
                                selectedDate = selectedSingleDay,
                                onTapDate = onDrillDate
                            )
                        }
                    }

                    // Project Ranking (Tap row to filter; right button opens project detail)
                    item("projects_rank") {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = VisorColors.CardBg,
                            modifier = Modifier
                                .fillMaxWidth()
                                .border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                        ) {
                            Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                    Text("项目消耗排行", fontSize = 14.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                                    Text("共 ${stats.activeProjects} 个 · 点按筛选", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                                }
                                if (stats.byProject.isEmpty()) {
                                    Text("当前筛选条件下暂无项目数据", fontSize = 13.sp, color = VisorColors.TextMuted)
                                } else {
                                    val sortedProjects = stats.byProject.sortedWith(
                                        compareByDescending<UsageProjectStatDto> { it.tokens.displayTokens(isNet) }
                                            .thenByDescending { it.steps }
                                    )
                                    val maxTok = max(1L, sortedProjects.maxOf { it.tokens.displayTokens(isNet) })
                                    val maxSteps = max(1, sortedProjects.maxOf { it.steps })
                                    sortedProjects.take(15).forEach { p ->
                                        ProjectRankRow(
                                            p = p,
                                            maxTokens = maxTok,
                                            maxSteps = maxSteps,
                                            isCny = isCny,
                                            isNetMode = isNet,
                                            selected = state.usageFilterProject.equals(p.project, ignoreCase = true),
                                            onFilterClick = { onToggleProjectFilter(p.project) },
                                            onOpenProject = { onOpenProject(p.project) }
                                        )
                                    }
                                }
                            }
                        }
                    }

                    // Model Breakdown (Tap row to filter)
                    if (stats.byModel.isNotEmpty()) {
                        item("models_rank") {
                            Surface(
                                shape = RoundedCornerShape(16.dp),
                                color = VisorColors.CardBg,
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                            ) {
                                Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                                    Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                                        Text("模型分布", fontSize = 14.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                                        Text("${stats.byModel.size} 个模型 · 点按筛选", fontSize = 11.5.sp, color = VisorColors.TextMuted)
                                    }
                                    val sortedModels = stats.byModel.sortedByDescending { it.tokens.displayTokens(isNet) }
                                    val maxM = max(1L, sortedModels.maxOf { it.tokens.displayTokens(isNet) })
                                    sortedModels.take(12).forEach { m ->
                                        ModelRankRow(
                                            m = m,
                                            maxTokens = maxM,
                                            isCny = isCny,
                                            isNetMode = isNet,
                                            selected = state.usageFilterModel.equals(m.model, ignoreCase = true),
                                            onClick = { onToggleModelFilter(m.model) }
                                        )
                                    }
                                }
                            }
                        }
                    }

                    if (stats.notes.isNotEmpty()) {
                        item("notes") {
                            Column(modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                stats.notes.forEach { n ->
                                    Text("· $n", fontSize = 11.5.sp, color = VisorColors.TextMuted, lineHeight = 16.sp)
                                }
                            }
                        }
                    }

                    item("bottom_spacer") { Spacer(Modifier.height(16.dp)) }
                }
            }
        }
    }

    // Custom Date Range Picker Dialog
    if (showDatePicker) {
        UsageCustomDateRangeDialog(
            initialStart = state.usageStartDate,
            initialEnd = state.usageEndDate,
            onQuickPreset = { startYmd, endYmd ->
                showDatePicker = false
                onSelectCustomRange(startYmd, endYmd)
            },
            onSelectPresetRange = { rng ->
                showDatePicker = false
                onSelectRange(rng)
            },
            onConfirm = { startYmd, endYmd ->
                showDatePicker = false
                onSelectCustomRange(startYmd, endYmd)
            },
            onDismiss = { showDatePicker = false }
        )
    }

    // Filter Picker Bottom Sheet (Agent / Model / Project)
    val pickerKind = activePickerKind
    if (pickerKind != null) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.78f).dp
        val title = when (pickerKind) {
            "agent" -> "按工具筛选"
            "model" -> "按模型筛选"
            else -> "按项目筛选"
        }
        val currentVal = when (pickerKind) {
            "agent" -> state.usageFilterAgent
            "model" -> state.usageFilterModel
            else -> state.usageFilterProject
        }
        val itemsList = when (pickerKind) {
            "agent" -> availableAgents
            "model" -> availableModels
            else -> availableProjects
        }
        var searchQuery by remember(pickerKind) { mutableStateOf("") }
        val filtered = remember(itemsList, searchQuery, pickerKind) {
            val q = searchQuery.trim().lowercase(Locale.US)
            if (q.isBlank()) itemsList
            else itemsList.filter { item ->
                val disp = if (pickerKind == "agent") usageAgentLabel(item) else item
                item.lowercase(Locale.US).contains(q) || disp.lowercase(Locale.US).contains(q)
            }
        }

        ModalBottomSheet(
            onDismissRequest = { activePickerKind = null },
            modifier = Modifier.heightIn(max = maxSheetHeight),
            sheetState = sheetState,
            containerColor = VisorColors.CardBg
        ) {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .navigationBarsPadding()
                    .imePadding()
                    .padding(horizontal = 16.dp, vertical = 4.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text(title, fontSize = 16.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                    if (currentVal.isNotBlank()) {
                        TextButton(onClick = {
                            when (pickerKind) {
                                "agent" -> onSelectAgentFilter("")
                                "model" -> onSelectModelFilter("")
                                else -> onSelectProjectFilter("")
                            }
                            activePickerKind = null
                        }) {
                            Text("清除", color = VisorColors.Primary)
                        }
                    }
                }
                if (pickerKind != "agent" && itemsList.size > 5) {
                    OutlinedTextField(
                        value = searchQuery,
                        onValueChange = { searchQuery = it },
                        singleLine = true,
                        placeholder = { Text("搜索${if (pickerKind == "model") "模型" else "项目"}…", fontSize = 13.sp) },
                        modifier = Modifier.fillMaxWidth(),
                        shape = RoundedCornerShape(12.dp)
                    )
                }
                LazyColumn(
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                    contentPadding = PaddingValues(bottom = 14.dp)
                ) {
                    item("all_option") {
                        FilterOptionRow(
                            label = when (pickerKind) {
                                "agent" -> "全部工具"
                                "model" -> "全部模型"
                                else -> "全部项目"
                            },
                            selected = currentVal.isBlank(),
                            dotColor = null,
                            onClick = {
                                when (pickerKind) {
                                    "agent" -> onSelectAgentFilter("")
                                    "model" -> onSelectModelFilter("")
                                    else -> onSelectProjectFilter("")
                                }
                                activePickerKind = null
                            }
                        )
                    }
                    items(filtered, key = { it }) { option ->
                        val disp = if (pickerKind == "agent") usageAgentLabel(option) else option
                        val sel = currentVal.equals(option, ignoreCase = true)
                        FilterOptionRow(
                            label = disp,
                            selected = sel,
                            dotColor = if (pickerKind == "agent") usageAgentColor(option) else null,
                            onClick = {
                                when (pickerKind) {
                                    "agent" -> onSelectAgentFilter(option)
                                    "model" -> onSelectModelFilter(option)
                                    else -> onSelectProjectFilter(option)
                                }
                                activePickerKind = null
                            }
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun UsageFilterChip(
    label: String,
    active: Boolean,
    dotColor: Color? = null,
    onClick: () -> Unit
) {
    Surface(
        shape = RoundedCornerShape(999.dp),
        color = if (active) VisorColors.PrimarySoft else VisorColors.CardBg,
        modifier = Modifier
            .border(
                width = 0.75.dp,
                color = if (active) VisorColors.Primary.copy(alpha = 0.45f) else VisorColors.CardBorder,
                shape = RoundedCornerShape(999.dp)
            )
            .clip(RoundedCornerShape(999.dp))
            .clickable(onClick = onClick)
    ) {
        Row(
            modifier = Modifier.padding(horizontal = 11.dp, vertical = 6.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(5.dp)
        ) {
            if (dotColor != null) {
                Box(Modifier.size(7.dp).clip(CircleShape).background(dotColor))
            }
            Text(
                text = label,
                fontSize = 12.sp,
                fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                color = if (active) VisorColors.Primary else VisorColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
    }
}

@Composable
private fun FilterOptionRow(
    label: String,
    selected: Boolean,
    dotColor: Color?,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(if (selected) VisorColors.PrimarySoft else Color.Transparent)
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 11.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            modifier = Modifier.weight(1f)
        ) {
            if (dotColor != null) {
                Box(Modifier.size(8.dp).clip(CircleShape).background(dotColor))
            }
            Text(
                text = label,
                fontSize = 14.sp,
                fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                color = if (selected) VisorColors.Primary else VisorColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
        if (selected) {
            Icon(
                imageVector = Icons.Filled.Check,
                contentDescription = null,
                tint = VisorColors.Primary,
                modifier = Modifier.size(18.dp)
            )
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun UsageCustomDateRangeDialog(
    initialStart: String,
    initialEnd: String,
    onQuickPreset: (String, String) -> Unit,
    onSelectPresetRange: (String) -> Unit,
    onConfirm: (String, String) -> Unit,
    onDismiss: () -> Unit
) {
    val startMs = remember(initialStart) { parseUtcYmdMillis(initialStart) }
    val endMs = remember(initialEnd) { parseUtcYmdMillis(initialEnd) }
    val pickerState = rememberDateRangePickerState(
        initialSelectedStartDateMillis = startMs,
        initialSelectedEndDateMillis = endMs
    )
    val canConfirm = pickerState.selectedStartDateMillis != null

    DatePickerDialog(
        onDismissRequest = onDismiss,
        confirmButton = {
            TextButton(
                enabled = canConfirm,
                onClick = {
                    val s = pickerState.selectedStartDateMillis ?: return@TextButton
                    val e = pickerState.selectedEndDateMillis ?: s
                    onConfirm(formatUtcYmd(s), formatUtcYmd(e))
                }
            ) {
                Text("应用", color = if (canConfirm) VisorColors.Primary else VisorColors.TextMuted)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss) {
                Text("取消", color = VisorColors.TextSecondary)
            }
        }
    ) {
        Column(modifier = Modifier.fillMaxWidth()) {
            // Quick shortcuts row
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState())
                    .padding(horizontal = 16.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                listOf(
                    "本周" to {
                        val (s, e) = computeLocalWeekRange(lastWeek = false)
                        onQuickPreset(s, e)
                    },
                    "上周" to {
                        val (s, e) = computeLocalWeekRange(lastWeek = true)
                        onQuickPreset(s, e)
                    },
                    "本月" to {
                        val (s, e) = computeLocalMonthRange()
                        onQuickPreset(s, e)
                    },
                    "近14天" to {
                        val (s, e) = computeLastNDaysRange(14)
                        onQuickPreset(s, e)
                    },
                    "近60天" to { onSelectPresetRange("60d") }
                ).forEach { (lbl, action) ->
                    Surface(
                        shape = RoundedCornerShape(999.dp),
                        color = VisorColors.SurfaceMuted,
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .clickable(onClick = action)
                    ) {
                        Text(
                            text = lbl,
                            fontSize = 12.sp,
                            fontWeight = FontWeight.Medium,
                            color = VisorColors.TextPrimary,
                            modifier = Modifier.padding(horizontal = 11.dp, vertical = 6.dp)
                        )
                    }
                }
            }
            DateRangePicker(
                state = pickerState,
                modifier = Modifier.weight(1f, fill = false),
                showModeToggle = false,
                title = {
                    Text(
                        text = "选择日期区间",
                        fontSize = 14.sp,
                        fontWeight = FontWeight.SemiBold,
                        modifier = Modifier.padding(horizontal = 20.dp, vertical = 4.dp)
                    )
                }
            )
        }
    }
}

private fun parseUtcYmdMillis(ymd: String): Long? {
    if (ymd.length != 10) return null
    return runCatching {
        val sdf = SimpleDateFormat("yyyy-MM-dd", Locale.US).apply {
            timeZone = TimeZone.getTimeZone("UTC")
        }
        sdf.parse(ymd)?.time
    }.getOrNull()
}

private fun formatUtcYmd(millis: Long): String {
    val sdf = SimpleDateFormat("yyyy-MM-dd", Locale.US).apply {
        timeZone = TimeZone.getTimeZone("UTC")
    }
    return sdf.format(Date(millis))
}

private fun formatLocalYmd(cal: Calendar): String {
    val sdf = SimpleDateFormat("yyyy-MM-dd", Locale.US)
    return sdf.format(cal.time)
}

private fun computeLocalWeekRange(lastWeek: Boolean): Pair<String, String> {
    val end = Calendar.getInstance()
    val dow = (end.get(Calendar.DAY_OF_WEEK) + 5) % 7 // Monday = 0
    if (lastWeek) {
        end.add(Calendar.DAY_OF_MONTH, -dow - 1)
        val start = (end.clone() as Calendar).apply { add(Calendar.DAY_OF_MONTH, -6) }
        return formatLocalYmd(start) to formatLocalYmd(end)
    }
    val start = (end.clone() as Calendar).apply { add(Calendar.DAY_OF_MONTH, -dow) }
    return formatLocalYmd(start) to formatLocalYmd(end)
}

private fun computeLocalMonthRange(): Pair<String, String> {
    val end = Calendar.getInstance()
    val start = (end.clone() as Calendar).apply { set(Calendar.DAY_OF_MONTH, 1) }
    return formatLocalYmd(start) to formatLocalYmd(end)
}

private fun computeLastNDaysRange(days: Int): Pair<String, String> {
    val end = Calendar.getInstance()
    val start = (end.clone() as Calendar).apply { add(Calendar.DAY_OF_MONTH, -(days - 1)) }
    return formatLocalYmd(start) to formatLocalYmd(end)
}

private fun usageAgentLabel(agent: String): String = when (agent.lowercase(Locale.US)) {
    "antigravity", "agy" -> "Antigravity"
    "codex" -> "Codex"
    "claude" -> "Claude"
    "omp" -> "OMP"
    else -> agent.ifBlank { "其他" }
}

@Composable
private fun usageAgentColor(agent: String): Color = when (agent.lowercase(Locale.US)) {
    "codex" -> VisorColors.Primary
    "claude" -> ClaudeBlue
    "omp" -> OmpEmerald
    else -> AgyPurple
}

@Composable
private fun UsageKpiCard(
    modifier: Modifier,
    label: String,
    value: String,
    valueBadge: String = "",
    valueColor: Color,
    sub: String,
    progress: Float? = null
) {
    Surface(
        shape = RoundedCornerShape(16.dp),
        color = VisorColors.CardBg,
        modifier = modifier.border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
    ) {
        Column(modifier = Modifier.padding(13.dp), verticalArrangement = Arrangement.spacedBy(5.dp)) {
            Text(label, fontSize = 12.sp, fontWeight = FontWeight.Medium, color = VisorColors.TextSecondary)
            Text(
                text = buildAnnotatedString {
                    append(value)
                    if (valueBadge.isNotBlank()) {
                        append(" ")
                        withStyle(
                            SpanStyle(
                                fontSize = 12.5.sp,
                                fontWeight = FontWeight.Medium,
                                color = VisorColors.TextSecondary
                            )
                        ) {
                            append(valueBadge)
                        }
                    }
                },
                fontSize = 21.sp,
                fontWeight = FontWeight.Bold,
                color = valueColor,
                lineHeight = 25.sp,
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
            if (progress != null) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(5.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.SurfaceMuted)
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth(progress.coerceIn(0f, 1f))
                            .fillMaxHeight()
                            .clip(RoundedCornerShape(999.dp))
                            .background(VisorColors.Emerald)
                    )
                }
            }
            Text(sub, fontSize = 11.sp, color = VisorColors.TextMuted, maxLines = 3, overflow = TextOverflow.Ellipsis, lineHeight = 15.sp)
        }
    }
}

@Composable
private fun QuotaRow(q: UsageQuotaInfoDto) {
    val rem = (if (q.remainingPercent > 0.0 || q.usedPercent == 100.0) q.remainingPercent else (100.0 - q.usedPercent))
        .toFloat().coerceIn(0f, 100f)
    val used = q.usedPercent.toFloat().coerceIn(0f, 100f)
    val barColor = when {
        rem <= 15f -> VisorColors.Coral
        rem <= 40f -> VisorColors.Amber
        else -> VisorColors.Emerald
    }
    val title = listOf(if (q.group != "Codex" && q.group != "Claude") q.group else "", q.label).filter { it.isNotBlank() }.joinToString(" · ")
        .ifBlank { "配额窗口" }
    val resetTxt = fmtQuotaResetCountdown(q.resetsAt)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Text(title, fontSize = 13.sp, fontWeight = FontWeight.Medium, color = VisorColors.TextPrimary, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            Spacer(Modifier.width(8.dp))
            Text(String.format(Locale.US, "剩余 %.1f%%", rem).replace(".0%", "%"), fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = barColor)
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(6.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(VisorColors.SurfaceMuted)
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth(rem / 100f)
                    .fillMaxHeight()
                    .clip(RoundedCornerShape(999.dp))
                    .background(barColor)
            )
        }
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            Text(String.format(Locale.US, "已用 %.1f%%", used).replace(".0%", "%"), fontSize = 11.sp, color = VisorColors.TextMuted)
            if (resetTxt.isNotBlank()) {
                Text(resetTxt, fontSize = 11.sp, color = VisorColors.TextMuted)
            }
        }
    }
}

private fun fmtQuotaResetCountdown(resetsAtSec: Long): String {
    if (resetsAtSec <= 0L) return ""
    val diff = resetsAtSec - (System.currentTimeMillis() / 1000L)
    if (diff <= 0L) return "即将重置"
    val days = diff / 86400L
    val hrs = (diff % 86400L) / 3600L
    if (days > 0L) return "${days}天${hrs}小时后重置"
    val mins = (diff % 3600L) / 60L
    return if (hrs > 0L) "${hrs}小时${mins}分后重置" else "${max(1L, mins)}分钟后重置"
}

@Composable
private fun DailyTrendCard(
    daily: List<UsageDailyBucketDto>,
    isNetMode: Boolean = false,
    hasOmp: Boolean = false,
    selectedDate: String = "",
    onTapDate: (String) -> Unit = {}
) {
    val visible = if (daily.size > 14) daily.takeLast(14) else daily
    val maxTok = max(1L, visible.maxOf { it.displayTotalTokens(isNetMode) })

    Surface(
        shape = RoundedCornerShape(16.dp),
        color = VisorColors.CardBg,
        modifier = Modifier
            .fillMaxWidth()
            .border(0.75.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
    ) {
        Column(modifier = Modifier.padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
                Text(
                    text = if (isNetMode) "每日净增量趋势" else "每日 Token 趋势",
                    fontSize = 14.5.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary
                )
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
                    LegendDot("Codex", VisorColors.Primary)
                    LegendDot("Agy", AgyPurple)
                    LegendDot("Claude", ClaudeBlue)
                    if (hasOmp) {
                        LegendDot("OMP", OmpEmerald)
                    }
                }
            }
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(110.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                verticalAlignment = Alignment.Bottom
            ) {
                val stride = if (visible.size > 8) 3 else 1
                visible.forEachIndexed { idx, b ->
                    val codexFrac = (b.displayCodexTokens(isNetMode).toFloat() / maxTok.toFloat()).coerceIn(0f, 1f)
                    val agyFrac = (b.displayAntigravityTokens(isNetMode).toFloat() / maxTok.toFloat()).coerceIn(0f, 1f)
                    val claudeFrac = (b.displayClaudeTokens(isNetMode).toFloat() / maxTok.toFloat()).coerceIn(0f, 1f)
                    val ompFrac = (b.displayOmpTokens(isNetMode).toFloat() / maxTok.toFloat()).coerceIn(0f, 1f)
                    val isSelectedDay = selectedDate.isNotBlank() && selectedDate == b.date
                    Column(
                        modifier = Modifier
                            .weight(1f)
                            .fillMaxHeight()
                            .clip(RoundedCornerShape(6.dp))
                            .background(if (isSelectedDay) VisorColors.PrimarySoft else Color.Transparent)
                            .clickable(enabled = b.date.isNotBlank()) { onTapDate(b.date) },
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.Bottom
                    ) {
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxWidth(),
                            contentAlignment = Alignment.BottomCenter
                        ) {
                            Column(
                                modifier = Modifier.fillMaxWidth(0.68f),
                                verticalArrangement = Arrangement.Bottom
                            ) {
                                if (ompFrac > 0.01f) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height((ompFrac * 82f).coerceAtLeast(3f).dp)
                                            .clip(RoundedCornerShape(topStart = 3.dp, topEnd = 3.dp))
                                            .background(OmpEmerald)
                                    )
                                }
                                if (claudeFrac > 0.01f) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height((claudeFrac * 82f).coerceAtLeast(3f).dp)
                                            .clip(RoundedCornerShape(2.dp))
                                            .background(ClaudeBlue)
                                    )
                                }
                                if (agyFrac > 0.01f) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height((agyFrac * 82f).coerceAtLeast(3f).dp)
                                            .clip(RoundedCornerShape(2.dp))
                                            .background(AgyPurple)
                                    )
                                }
                                if (codexFrac > 0.01f) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height((codexFrac * 82f).coerceAtLeast(3f).dp)
                                            .clip(RoundedCornerShape(3.dp))
                                            .background(VisorColors.Primary)
                                    )
                                }
                                if (codexFrac <= 0.01f && agyFrac <= 0.01f && claudeFrac <= 0.01f && ompFrac <= 0.01f && b.sessions > 0) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .height(3.dp)
                                            .clip(RoundedCornerShape(2.dp))
                                            .background(VisorColors.TextMuted.copy(alpha = 0.45f))
                                    )
                                }
                            }
                        }
                        Spacer(Modifier.height(4.dp))
                        val showLbl = idx % stride == 0 || idx == visible.lastIndex || isSelectedDay
                        Text(
                            text = if (showLbl) b.label.ifBlank { b.date.takeLast(5) } else "",
                            fontSize = 9.5.sp,
                            fontWeight = if (isSelectedDay) FontWeight.SemiBold else FontWeight.Normal,
                            color = if (isSelectedDay) VisorColors.Primary else VisorColors.TextMuted,
                            maxLines = 1
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun LegendDot(label: String, color: Color) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
        Box(Modifier.size(7.dp).clip(RoundedCornerShape(2.dp)).background(color))
        Text(label, fontSize = 11.sp, color = VisorColors.TextSecondary)
    }
}

@Composable
private fun ProjectRankRow(
    p: UsageProjectStatDto,
    maxTokens: Long,
    maxSteps: Int,
    isCny: Boolean,
    isNetMode: Boolean = false,
    selected: Boolean = false,
    onFilterClick: () -> Unit,
    onOpenProject: () -> Unit
) {
    val tok = p.tokens.displayTokens(isNetMode)
    val altTok = if (isNetMode) p.tokens.totalTokens else p.tokens.effectiveNetTokens()
    val frac = if (tok > 0) (tok.toFloat() / maxTokens.toFloat()).coerceIn(0.03f, 1f)
    else (p.steps.toFloat() / maxSteps.toFloat()).coerceIn(0.03f, 1f)
    val singleAg = if (p.agents.size == 1) p.agents.first() else ""
    val barColor = when {
        tok == 0L -> AgyPurple
        singleAg == "claude" -> ClaudeBlue
        singleAg == "omp" -> OmpEmerald
        singleAg == "antigravity" -> AgyPurple
        else -> VisorColors.Primary
    }
    val rightText = if (tok > 0) {
        "${fmtCompactTokens(tok)} · ${fmtCost(p.tokens.estimatedCostUsd, p.tokens.estimatedCostCny, isCny)}"
    } else {
        "${fmtCompactTokens(p.steps.toLong())} 步"
    }
    val metaParts = buildList {
        add("${p.sessions} 会话")
        if (tok > 0L && altTok > 0L && altTok != tok) {
            add(if (isNetMode) "含缓存 ${fmtCompactTokens(altTok)}" else "净增 ${fmtCompactTokens(altTok)}")
        }
        if (p.steps > 0) add("${fmtCompactTokens(p.steps.toLong())} 步")
        if (p.tasks > 0) add("${p.tasks} 灵镜任务")
        if (p.tokens.cacheHitRate > 0) add(String.format(Locale.US, "缓存 %.0f%%", p.tokens.cacheHitRate))
    }

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(if (selected) VisorColors.PrimarySoft else Color.Transparent)
            .clickable(onClick = onFilterClick)
            .padding(horizontal = 6.dp, vertical = 6.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Text(
                text = p.project,
                fontSize = 13.5.sp,
                fontWeight = FontWeight.SemiBold,
                color = VisorColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f)
            )
            Spacer(Modifier.width(8.dp))
            Text(rightText, fontSize = 12.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(5.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(VisorColors.SurfaceMuted)
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth(frac)
                    .fillMaxHeight()
                    .clip(RoundedCornerShape(999.dp))
                    .background(barColor)
            )
        }
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text(
                text = metaParts.joinToString(" · "),
                fontSize = 11.5.sp,
                color = VisorColors.TextMuted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f)
            )
            Text(
                text = "详情 ↗",
                fontSize = 11.5.sp,
                fontWeight = FontWeight.Medium,
                color = VisorColors.Primary,
                modifier = Modifier
                    .clip(RoundedCornerShape(6.dp))
                    .clickable(onClick = onOpenProject)
                    .padding(horizontal = 6.dp, vertical = 1.dp)
            )
        }
    }
}

@Composable
private fun ModelRankRow(
    m: UsageModelStatDto,
    maxTokens: Long,
    isCny: Boolean,
    isNetMode: Boolean = false,
    selected: Boolean = false,
    onClick: () -> Unit = {}
) {
    val mTok = m.tokens.displayTokens(isNetMode)
    val altTok = if (isNetMode) m.tokens.totalTokens else m.tokens.effectiveNetTokens()
    val frac = (mTok.toFloat() / maxTokens.toFloat()).coerceIn(0.03f, 1f)
    val barColor = usageAgentColor(m.agent)
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(10.dp))
            .background(if (selected) VisorColors.PrimarySoft else Color.Transparent)
            .clickable(onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 6.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalAlignment = Alignment.CenterVertically) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                modifier = Modifier.weight(1f)
            ) {
                Text(
                    text = m.model,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false)
                )
                Surface(shape = RoundedCornerShape(6.dp), color = VisorColors.SurfaceMuted) {
                    Text(
                        text = usageAgentLabel(m.agent),
                        fontSize = 10.sp,
                        color = VisorColors.TextSecondary,
                        modifier = Modifier.padding(horizontal = 5.dp, vertical = 1.dp)
                    )
                }
            }
            Spacer(Modifier.width(8.dp))
            Text(
                text = "${fmtCompactTokens(mTok)} · ${fmtCost(m.tokens.estimatedCostUsd, m.tokens.estimatedCostCny, isCny)}",
                fontSize = 12.sp,
                fontWeight = FontWeight.SemiBold,
                color = VisorColors.TextSecondary
            )
        }
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .height(4.5.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(VisorColors.SurfaceMuted)
        ) {
            Box(
                modifier = Modifier
                    .fillMaxWidth(frac)
                    .fillMaxHeight()
                    .clip(RoundedCornerShape(999.dp))
                    .background(barColor)
            )
        }
        val sub = buildString {
            append("${m.sessions} 会话")
            if (mTok > 0L && altTok > 0L && altTok != mTok) {
                append(if (isNetMode) " · 含缓存 ${fmtCompactTokens(altTok)}" else " · 净增 ${fmtCompactTokens(altTok)}")
            }
            if (m.tokens.cacheHitRate > 0) {
                append(String.format(Locale.US, " · 缓存 %.1f%%", m.tokens.cacheHitRate))
            }
        }
        Text(sub, fontSize = 11.sp, color = VisorColors.TextMuted)
    }
}

internal fun formatUsageTokenParts(totalTokens: Long): Pair<String, String> {
    val compact = fmtCompactTokens(totalTokens)
    val badge = if (totalTokens >= 100_000_000L) {
        String.format(Locale.US, "(%.1f亿)", totalTokens / 1e8)
    } else {
        ""
    }
    return compact to badge
}

internal fun fmtCompactTokens(n: Long): String {
    val v = max(0L, n).toDouble()
    return when {
        v >= 1_000_000_000.0 -> String.format(Locale.US, "%.2fB", v / 1_000_000_000.0).replace(".00B", "B")
        v >= 1_000_000.0 -> String.format(Locale.US, "%.2fM", v / 1_000_000.0).replace(".00M", "M")
        v >= 1_000.0 -> String.format(Locale.US, "%.1fK", v / 1_000.0).replace(".0K", "K")
        else -> n.toString()
    }
}

private fun fmtCost(usd: Double, cny: Double, isCny: Boolean): String {
    val v = if (isCny) (if (cny > 0) cny else usd * 7.25) else usd
    val sym = if (isCny) "¥" else "$"
    return when {
        v >= 100.0 -> String.format(Locale.US, "%s%.0f", sym, v)
        v >= 1.0 -> String.format(Locale.US, "%s%.2f", sym, v)
        v >= 0.01 -> String.format(Locale.US, "%s%.3f", sym, v)
        v > 0.0 -> String.format(Locale.US, "%s%.4f", sym, v)
        else -> "${sym}0.00"
    }
}
