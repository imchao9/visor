package com.visor.app.ui.components

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.TouchApp
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.RemoteGestureCatalog
import com.visor.app.data.RemoteGestureConfig
import com.visor.app.data.RemoteUsageSummaryDto
import com.visor.app.ui.theme.VisorColors

/**
 * Shared Apple-style BottomSheet for configuring multi-finger Remote Control gestures
 * AND viewing privacy-safe high-frequency action telemetry insights.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun RemoteGestureInsightsSheet(
    config: RemoteGestureConfig,
    usageSummary: RemoteUsageSummaryDto,
    loadingUsage: Boolean,
    initialTab: String = "gestures", // "gestures" | "stats"
    onUpdateConfig: (RemoteGestureConfig) -> Unit,
    onRefreshUsage: () -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.86f).dp
    var activeTab by remember(initialTab) { mutableStateOf(initialTab) }
    var editingSlot by remember { mutableStateOf<String?>(null) } // up | down | left | right | tap

    LaunchedEffect(Unit) {
        onRefreshUsage()
    }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = VisorColors.CardBg
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .navigationBarsPadding()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.SpaceBetween
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(30.dp)
                            .clip(RoundedCornerShape(9.dp))
                            .background(VisorColors.PrimarySoft),
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(
                            imageVector = Icons.Default.TouchApp,
                            contentDescription = null,
                            tint = VisorColors.Primary,
                            modifier = Modifier.size(17.dp)
                        )
                    }
                    Column {
                        Text(
                            text = "远控手势与高频分析",
                            fontSize = 17.sp,
                            fontWeight = FontWeight.Bold,
                            color = VisorColors.TextPrimary
                        )
                        Text(
                            text = "画面区与竖屏触控板同步生效 · 按习惯自定义",
                            fontSize = 11.5.sp,
                            color = VisorColors.TextSecondary
                        )
                    }
                }
                if (activeTab == "stats") {
                    if (loadingUsage) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(16.dp),
                            strokeWidth = 1.8.dp,
                            color = VisorColors.Primary
                        )
                    } else {
                        Icon(
                            imageVector = Icons.Default.Refresh,
                            contentDescription = "刷新统计",
                            tint = VisorColors.TextSecondary,
                            modifier = Modifier
                                .size(22.dp)
                                .clickable { onRefreshUsage() }
                        )
                    }
                }
            }

            // 2-Segment Toggle: 手势设置 vs 高频统计
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .background(VisorColors.SurfaceMuted)
                    .padding(3.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                listOf("gestures" to "手势配置", "stats" to "高频统计 (${usageSummary.totalEvents})").forEach { (key, label) ->
                    val selected = activeTab == key
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(9.dp))
                            .background(if (selected) VisorColors.CardBg else Color.Transparent)
                            .clickable {
                                activeTab = key
                                editingSlot = null
                                if (key == "stats") onRefreshUsage()
                            }
                            .padding(vertical = 8.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = label,
                            fontSize = 13.sp,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                            color = if (selected) VisorColors.TextPrimary else VisorColors.TextSecondary
                        )
                    }
                }
            }

            if (activeTab == "gestures") {
                if (editingSlot != null) {
                    val slot = editingSlot!!
                    val slotTitle = when (slot) {
                        "up" -> "三指上滑"
                        "down" -> "三指下滑"
                        "left" -> "三指左滑"
                        "right" -> "三指右滑"
                        else -> "三指轻点"
                    }
                    val currentKey = when (slot) {
                        "up" -> config.threeFingerUp
                        "down" -> config.threeFingerDown
                        "left" -> config.threeFingerLeft
                        "right" -> config.threeFingerRight
                        else -> config.threeFingerTap
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween
                    ) {
                        Text(
                            text = "为「$slotTitle」选择动作",
                            fontSize = 14.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.TextPrimary
                        )
                        TextButton(onClick = { editingSlot = null }) {
                            Text("返回", fontSize = 13.sp, color = VisorColors.Primary)
                        }
                    }

                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(VisorColors.SurfaceMuted)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                    ) {
                        RemoteGestureCatalog.bindableActions.forEachIndexed { idx, spec ->
                            if (idx > 0) {
                                HorizontalDivider(
                                    color = VisorColors.CardBorder,
                                    thickness = 0.5.dp,
                                    modifier = Modifier.padding(horizontal = 14.dp)
                                )
                            }
                            val selected = spec.key == currentKey
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clickable {
                                        val next = when (slot) {
                                            "up" -> config.copy(threeFingerUp = spec.key)
                                            "down" -> config.copy(threeFingerDown = spec.key)
                                            "left" -> config.copy(threeFingerLeft = spec.key)
                                            "right" -> config.copy(threeFingerRight = spec.key)
                                            else -> config.copy(threeFingerTap = spec.key)
                                        }
                                        onUpdateConfig(next)
                                        editingSlot = null
                                    }
                                    .padding(horizontal = 14.dp, vertical = 11.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = spec.label,
                                        fontSize = 13.5.sp,
                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                        color = if (selected) VisorColors.Primary else VisorColors.TextPrimary
                                    )
                                    Text(
                                        text = spec.category,
                                        fontSize = 11.sp,
                                        color = VisorColors.TextMuted
                                    )
                                }
                                if (selected) {
                                    Icon(
                                        imageVector = Icons.Default.Check,
                                        contentDescription = null,
                                        tint = VisorColors.Primary,
                                        modifier = Modifier.size(18.dp)
                                    )
                                }
                            }
                        }
                    }
                } else {
                    // Master + Sub-feature switches
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(VisorColors.SurfaceMuted)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                    ) {
                        GestureSwitchRow(
                            title = "启用远控多指手势",
                            subtitle = "在横/竖屏画面区与 Magic Trackpad 同时生效",
                            checked = config.gesturesEnabled,
                            onCheckedChange = { onUpdateConfig(config.copy(gesturesEnabled = it)) }
                        )
                        if (config.gesturesEnabled) {
                            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp, modifier = Modifier.padding(horizontal = 14.dp))
                            GestureSwitchRow(
                                title = "双指全向滚屏（上下 + 左右）",
                                subtitle = "适配代码编辑器、表格与宽网页横向滚动",
                                checked = config.twoFingerOmniScroll,
                                onCheckedChange = { onUpdateConfig(config.copy(twoFingerOmniScroll = it)) }
                            )
                            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp, modifier = Modifier.padding(horizontal = 14.dp))
                            GestureSwitchRow(
                                title = "双指轻点触发右键",
                                subtitle = "画面区与竖屏触控板均可双指轻点右键",
                                checked = config.twoFingerTapRightClick,
                                onCheckedChange = { onUpdateConfig(config.copy(twoFingerTapRightClick = it)) }
                            )
                            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp, modifier = Modifier.padding(horizontal = 14.dp))
                            GestureSwitchRow(
                                title = "双击按住直接拖拽",
                                subtitle = "仿 MacBook 触控板：点两下不松手即可拖选文字或窗口",
                                checked = config.doubleTapDragEnabled,
                                onCheckedChange = { onUpdateConfig(config.copy(doubleTapDragEnabled = it)) }
                            )
                            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp, modifier = Modifier.padding(horizontal = 14.dp))
                            GestureSwitchRow(
                                title = "三指快捷系统手势",
                                subtitle = "三指四向滑动与轻点一键直达高频操作",
                                checked = config.threeFingerEnabled,
                                onCheckedChange = { onUpdateConfig(config.copy(threeFingerEnabled = it)) }
                            )
                        }
                    }

                    if (config.gesturesEnabled && config.threeFingerEnabled) {
                        Text(
                            text = "三指手势自定义映射（点任意项改绑）",
                            fontSize = 12.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.TextSecondary
                        )
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(14.dp))
                                .background(VisorColors.SurfaceMuted)
                                .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                        ) {
                            val slots = listOf(
                                Triple("up", "三指上滑", config.threeFingerUp),
                                Triple("down", "三指下滑", config.threeFingerDown),
                                Triple("left", "三指左滑", config.threeFingerLeft),
                                Triple("right", "三指右滑", config.threeFingerRight),
                                Triple("tap", "三指轻点", config.threeFingerTap)
                            )
                            slots.forEachIndexed { idx, (slotKey, slotName, actionKey) ->
                                if (idx > 0) {
                                    HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp, modifier = Modifier.padding(horizontal = 14.dp))
                                }
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clickable { editingSlot = slotKey }
                                        .padding(horizontal = 14.dp, vertical = 11.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Text(
                                        text = slotName,
                                        fontSize = 13.5.sp,
                                        fontWeight = FontWeight.Medium,
                                        color = VisorColors.TextPrimary,
                                        modifier = Modifier.weight(1f)
                                    )
                                    Text(
                                        text = RemoteGestureCatalog.specOf(actionKey).label,
                                        fontSize = 12.5.sp,
                                        color = if (actionKey == "none") VisorColors.TextMuted else VisorColors.Primary,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis
                                    )
                                    Spacer(Modifier.width(4.dp))
                                    Icon(
                                        imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
                                        contentDescription = null,
                                        tint = VisorColors.TextMuted,
                                        modifier = Modifier.size(16.dp)
                                    )
                                }
                            }
                        }
                        Text(
                            text = "提示：若手机系统开启了「三指下滑截屏」，可将「三指下滑」改绑或设为关闭以避免误触发系统截屏。",
                            fontSize = 11.sp,
                            color = VisorColors.TextMuted,
                            lineHeight = 16.sp
                        )
                    }
                }
            } else {
                // Tab 2: High-Frequency Usage Analytics & Recommendations
                val gestureCnt = usageSummary.bySource["gesture"] ?: 0
                val gesturePct = if (usageSummary.totalEvents > 0) (gestureCnt * 100) / usageSummary.totalEvents else 0
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    UsageStatTile("近 ${usageSummary.days} 天操作", "${usageSummary.totalEvents}", Modifier.weight(1f))
                    UsageStatTile("手势触发", "$gestureCnt", Modifier.weight(1f))
                    UsageStatTile("手势占比", "${gesturePct}%", Modifier.weight(1f))
                }

                if (usageSummary.gestureSuggestions.isNotEmpty()) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(VisorColors.PrimarySoft)
                            .border(0.6.dp, VisorColors.Primary.copy(alpha = 0.25f), RoundedCornerShape(14.dp))
                            .padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Text(
                            text = "基于你的操作习惯 · 手势推荐",
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.Primary
                        )
                        usageSummary.gestureSuggestions.forEach { sug ->
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Text(
                                    text = "• ${sug.reason.ifBlank { "${sug.label}（${sug.count}次）" }}",
                                    fontSize = 12.sp,
                                    color = VisorColors.TextPrimary,
                                    modifier = Modifier.weight(1f)
                                )
                                Text(
                                    text = "去绑定",
                                    fontSize = 11.5.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.Primary,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(VisorColors.CardBg)
                                        .clickable { activeTab = "gestures" }
                                        .padding(horizontal = 9.dp, vertical = 3.dp)
                                )
                            }
                        }
                    }
                }

                if (usageSummary.topActions.isEmpty()) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(VisorColors.SurfaceMuted)
                            .padding(vertical = 24.dp, horizontal = 16.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = "暂无操作统计数据。正常使用远控点击、滚屏、快捷键和手势后，这里会自动沉淀你的高频排行并生成专属推荐。",
                            fontSize = 12.5.sp,
                            color = VisorColors.TextSecondary,
                            lineHeight = 18.sp
                        )
                    }
                } else {
                    Text(
                        text = "最高频操作排行",
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                        color = VisorColors.TextSecondary
                    )
                    val maxCnt = (usageSummary.topActions.firstOrNull()?.count ?: 1).coerceAtLeast(1)
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(VisorColors.SurfaceMuted)
                            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                            .padding(12.dp),
                        verticalArrangement = Arrangement.spacedBy(10.dp)
                    ) {
                        usageSummary.topActions.take(10).forEachIndexed { idx, item ->
                            val frac = (item.count.toFloat() / maxCnt.toFloat()).coerceIn(0.06f, 1f)
                            val srcTag = when (item.topSource) {
                                "gesture" -> "手势"
                                "trackpad" -> "触控板"
                                "canvas" -> "画面"
                                "hotkey" -> "快捷键"
                                else -> "按钮"
                            }
                            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Text(
                                        text = "${idx + 1}. ${item.label}",
                                        fontSize = 13.sp,
                                        fontWeight = FontWeight.Medium,
                                        color = VisorColors.TextPrimary,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis,
                                        modifier = Modifier.weight(1f)
                                    )
                                    Text(
                                        text = srcTag,
                                        fontSize = 10.sp,
                                        color = if (item.topSource == "gesture") VisorColors.Primary else VisorColors.TextMuted,
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(6.dp))
                                            .background(VisorColors.CardBg)
                                            .padding(horizontal = 6.dp, vertical = 1.dp)
                                    )
                                    Spacer(Modifier.width(6.dp))
                                    Text(
                                        text = "${item.count} 次",
                                        fontSize = 12.sp,
                                        fontWeight = FontWeight.SemiBold,
                                        color = VisorColors.TextSecondary
                                    )
                                }
                                Box(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(5.dp)
                                        .clip(CircleShape)
                                        .background(VisorColors.CardBg)
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .fillMaxWidth(frac)
                                            .height(5.dp)
                                            .clip(CircleShape)
                                            .background(if (item.topSource == "gesture") VisorColors.Primary else VisorColors.Emerald)
                                    )
                                }
                            }
                        }
                    }
                }

                Text(
                    text = "隐私说明：仅记录操作类型、触发来源与频次，绝不采集任何键盘输入正文、网址或屏幕画面。",
                    fontSize = 11.sp,
                    color = VisorColors.TextMuted,
                    lineHeight = 16.sp
                )
            }

            Spacer(Modifier.height(8.dp))
        }
    }
}

@Composable
private fun GestureSwitchRow(
    title: String,
    subtitle: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(horizontal = 14.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        Column(modifier = Modifier.weight(1f)) {
            Text(title, fontSize = 13.5.sp, fontWeight = FontWeight.Medium, color = VisorColors.TextPrimary)
            Text(subtitle, fontSize = 11.sp, color = VisorColors.TextSecondary, lineHeight = 15.sp)
        }
        Switch(checked = checked, onCheckedChange = onCheckedChange)
    }
}

@Composable
private fun UsageStatTile(label: String, value: String, modifier: Modifier = Modifier) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(12.dp))
            .background(VisorColors.SurfaceMuted)
            .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(12.dp))
            .padding(vertical = 10.dp, horizontal = 8.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        Text(value, fontSize = 17.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
        Text(label, fontSize = 11.sp, color = VisorColors.TextMuted)
    }
}
