package com.visor.app.ui.screens

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material3.Card
import androidx.compose.material3.CardDefaults
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.ui.theme.VisorColors
import com.visor.app.ui.theme.VisorTheme
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

private val SharedCardShape = RoundedCornerShape(16.dp)
private val SharedPillShape = RoundedCornerShape(999.dp)
private val TimeHHmmFormatter: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")

data class AppleSegmentOption(
    val key: String,
    val label: String,
    val badgeCount: Int = 0,
    val highlightDot: Boolean = false
)

/**
 * Geometric Visor emblem: Carbon squircle with Kinetic Vermilion signal dot.
 */
@Composable
fun VisorOrb(size: Dp = 32.dp) {
    Box(
        modifier = Modifier
            .size(size)
            .clip(RoundedCornerShape(size * 0.28f))
            .background(VisorColors.InkButtonBg),
        contentAlignment = Alignment.Center
    ) {
        Box(
            modifier = Modifier
                .size(size * 0.36f)
                .clip(CircleShape)
                .background(VisorColors.Primary)
        )
    }
}

@Composable
fun VisorCard(
    modifier: Modifier = Modifier,
    onClick: (() -> Unit)? = null,
    content: @Composable ColumnScope.() -> Unit
) {
    val colors = CardDefaults.cardColors(containerColor = VisorColors.CardBg)
    val border = BorderStroke(0.55.dp, VisorColors.CardBorder)
    val elevation = CardDefaults.cardElevation(defaultElevation = 0.dp)
    if (onClick != null) {
        Card(
            onClick = onClick,
            modifier = modifier,
            shape = SharedCardShape,
            colors = colors,
            border = border,
            elevation = elevation,
            content = content
        )
    } else {
        Card(
            modifier = modifier,
            shape = SharedCardShape,
            colors = colors,
            border = border,
            elevation = elevation,
            content = content
        )
    }
}

/**
 * iOS-style Segmented Control with spring-animated floating thumb.
 * Equal-width segments prevent horizontal-scroll truncation and keep filters calm & scannable.
 */
@Composable
fun AppleSegmentedControl(
    options: List<AppleSegmentOption>,
    selectedKey: String,
    onSelect: (String) -> Unit,
    modifier: Modifier = Modifier
) {
    if (options.isEmpty()) return
    val selectedIdx = options.indexOfFirst { it.key == selectedKey }.coerceAtLeast(0)
    val isDark = VisorTheme.colors.isDark
    val trackShape = RoundedCornerShape(11.dp)
    val thumbShape = RoundedCornerShape(8.5.dp)

    BoxWithConstraints(
        modifier = modifier
            .fillMaxWidth()
            .height(36.dp)
            .clip(trackShape)
            .background(VisorColors.SurfaceMuted)
            .border(0.5.dp, VisorColors.CardBorder.copy(alpha = 0.65f), trackShape)
            .padding(3.dp)
    ) {
        val segWidth = maxWidth / options.size
        val thumbOffset by animateDpAsState(
            targetValue = segWidth * selectedIdx,
            animationSpec = spring(
                dampingRatio = 0.86f,
                stiffness = Spring.StiffnessMediumLow
            ),
            label = "segment_thumb_x"
        )

        Box(
            modifier = Modifier
                .offset(x = thumbOffset)
                .width(segWidth)
                .fillMaxHeight()
                .then(
                    if (!isDark) {
                        Modifier.shadow(1.5.dp, thumbShape, ambientColor = Color.Black.copy(alpha = 0.08f))
                    } else {
                        Modifier
                    }
                )
                .clip(thumbShape)
                .background(VisorColors.CardBg)
                .border(0.5.dp, VisorColors.CardBorder.copy(alpha = if (isDark) 0.9f else 0.45f), thumbShape)
        )

        Row(modifier = Modifier.fillMaxSize()) {
            options.forEach { opt ->
                val selected = opt.key == selectedKey
                val textColor by animateColorAsState(
                    targetValue = if (selected) VisorColors.TextPrimary else VisorColors.TextSecondary,
                    animationSpec = tween(140),
                    label = "segment_txt"
                )
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(thumbShape)
                        .clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null
                        ) { onSelect(opt.key) },
                    contentAlignment = Alignment.Center
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(4.dp)
                    ) {
                        if (opt.highlightDot) {
                            Box(
                                modifier = Modifier
                                    .size(5.dp)
                                    .clip(CircleShape)
                                    .background(VisorColors.Primary)
                            )
                        }
                        Text(
                            text = if (opt.badgeCount > 0) "${opt.label} ${opt.badgeCount}" else opt.label,
                            color = textColor,
                            fontSize = 12.5.sp,
                            fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Medium,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis
                        )
                    }
                }
            }
        }
    }
}

/**
 * iOS Inset Grouped Settings Section (calm section header + 16dp grouped card + optional quiet footer).
 */
@Composable
fun InsetGroupedSection(
    modifier: Modifier = Modifier,
    title: String? = null,
    footer: String? = null,
    content: @Composable ColumnScope.() -> Unit
) {
    Column(modifier = modifier.fillMaxWidth()) {
        if (!title.isNullOrBlank()) {
            Text(
                text = title,
                fontSize = 12.sp,
                fontWeight = FontWeight.Medium,
                color = VisorColors.TextSecondary,
                modifier = Modifier.padding(start = 16.dp, bottom = 6.dp)
            )
        }
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(SharedCardShape)
                .background(VisorColors.CardBg)
                .border(0.55.dp, VisorColors.CardBorder, SharedCardShape),
            content = content
        )
        if (!footer.isNullOrBlank()) {
            Text(
                text = footer,
                fontSize = 11.5.sp,
                lineHeight = 16.sp,
                color = VisorColors.TextMuted,
                modifier = Modifier.padding(start = 16.dp, end = 16.dp, top = 6.dp)
            )
        }
    }
}

@Composable
fun InsetSettingsDivider(startIndent: Dp = 54.dp) {
    HorizontalDivider(
        color = VisorColors.CardBorder.copy(alpha = 0.7f),
        thickness = 0.5.dp,
        modifier = Modifier.padding(start = startIndent)
    )
}

@Composable
fun SettingsNavRow(
    icon: ImageVector,
    iconTint: Color,
    iconBg: Color,
    title: String,
    subtitle: String? = null,
    value: String? = null,
    valueColor: Color = VisorColors.TextSecondary,
    showChevron: Boolean = true,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Box(
            modifier = Modifier
                .size(30.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(iconBg),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = iconTint,
                modifier = Modifier.size(17.dp)
            )
        }
        Spacer(Modifier.width(12.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = title,
                fontSize = 15.sp,
                fontWeight = FontWeight.Medium,
                color = VisorColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(1.dp))
                Text(
                    text = subtitle,
                    fontSize = 12.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }
        }
        if (!value.isNullOrBlank()) {
            Spacer(Modifier.width(8.dp))
            Text(
                text = value,
                fontSize = 13.sp,
                color = valueColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
        if (showChevron) {
            Spacer(Modifier.width(4.dp))
            Icon(
                imageVector = Icons.AutoMirrored.Filled.KeyboardArrowRight,
                contentDescription = null,
                tint = VisorColors.TextMuted,
                modifier = Modifier.size(18.dp)
            )
        }
    }
}

@Composable
fun SettingsToggleRow(
    icon: ImageVector,
    iconTint: Color,
    iconBg: Color,
    title: String,
    subtitle: String? = null,
    checked: Boolean,
    enabled: Boolean = true,
    checkedTrackColor: Color = VisorColors.Primary,
    onCheckedChange: (Boolean) -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(enabled = enabled) { onCheckedChange(!checked) }
            .padding(horizontal = 14.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Box(
            modifier = Modifier
                .size(30.dp)
                .clip(RoundedCornerShape(8.dp))
                .background(iconBg),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                imageVector = icon,
                contentDescription = null,
                tint = iconTint,
                modifier = Modifier.size(17.dp)
            )
        }
        Spacer(Modifier.width(12.dp))
        Column(modifier = Modifier.weight(1f)) {
            Text(
                text = title,
                fontSize = 15.sp,
                fontWeight = FontWeight.Medium,
                color = VisorColors.TextPrimary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            if (!subtitle.isNullOrBlank()) {
                Spacer(Modifier.height(1.dp))
                Text(
                    text = subtitle,
                    fontSize = 12.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }
        }
        Spacer(Modifier.width(8.dp))
        Switch(
            checked = checked,
            enabled = enabled,
            onCheckedChange = onCheckedChange,
            colors = SwitchDefaults.colors(
                checkedThumbColor = Color.White,
                checkedTrackColor = checkedTrackColor,
                uncheckedThumbColor = Color.White,
                uncheckedTrackColor = VisorColors.SurfaceMuted,
                uncheckedBorderColor = VisorColors.CardBorder
            )
        )
    }
}

@Composable
fun StatusPill(status: String) {
    val (label, bg, fg) = when (status) {
        "pending_confirm" -> Triple("待确认派发", VisorColors.AmberSoft, VisorColors.Amber)
        "queued" -> Triple("排队等待", VisorColors.SurfaceMuted, VisorColors.TextSecondary)
        "dispatched" -> Triple("等待启动", VisorColors.SurfaceMuted, VisorColors.TextSecondary)
        "running", "in_progress" -> Triple("执行中", VisorColors.PrimarySoft, VisorColors.Primary)
        "waiting_approval" -> Triple("待你审批", VisorColors.AmberSoft, VisorColors.Amber)
        "pending_review" -> Triple("待验收", VisorColors.AmberSoft, VisorColors.Amber)
        "done" -> Triple("已完成", VisorColors.EmeraldSoft, VisorColors.Emerald)
        "failed" -> Triple("执行失败", VisorColors.CoralSoft, VisorColors.Coral)
        "blocked" -> Triple("已阻塞", VisorColors.CoralSoft, VisorColors.Coral)
        "cancelled" -> Triple("已取消", VisorColors.SurfaceMuted, VisorColors.TextSecondary)
        "idle" -> Triple("可继续", VisorColors.SurfaceMuted, VisorColors.TextSecondary)
        "todo" -> Triple("待办", VisorColors.SurfaceMuted, VisorColors.TextSecondary)
        else -> Triple(status, VisorColors.SurfaceMuted, VisorColors.TextSecondary)
    }
    Box(
        modifier = Modifier
            .clip(SharedPillShape)
            .background(bg)
            .padding(horizontal = 9.dp, vertical = 3.5.dp)
    ) {
        Text(label, color = fg, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
    }
}

fun formatTimeHHmm(unixSec: Long): String {
    if (unixSec <= 0L) return ""
    return Instant.ofEpochSecond(unixSec)
        .atZone(ZoneId.systemDefault())
        .format(TimeHHmmFormatter)
}

fun formatNodeIdleText(status: String, lastActiveAt: Long?): String {
    if (status == "offline") return "离线"
    if (status == "busy") return "工作中"
    if (lastActiveAt != null && lastActiveAt > 0) {
        val hours = (System.currentTimeMillis() / 1000L - lastActiveAt) / 3600L
        if (hours >= 1) {
            return "近 $hours 小时无任务"
        }
    }
    return "空闲"
}
