package com.visor.app.ui.components

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.FormatListBulleted
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.ui.theme.VisorColors
import kotlinx.coroutines.launch
import kotlin.math.roundToInt

@Immutable
data class ConversationOutlineItem(
    val listIndex: Int,
    val badge: String,
    val preview: String,
    val timeLabel: String = "",
    val isAccent: Boolean = false
)

/**
 * Right-edge draggable Fast Scrubber for long conversations (ThreadScreen & AntigravityDetailBottomSheet).
 * Dragging or tapping along the rail jumps instantly to any turn with a floating preview bubble.
 */
@Composable
fun BoxScope.ConversationFastScrubber(
    listState: LazyListState,
    totalItems: Int,
    itemIndexOffset: Int = 0,
    minItemsToShow: Int = 6,
    labelForIndex: (Int) -> Pair<String, String>
) {
    if (totalItems < minItemsToShow) return

    val scope = rememberCoroutineScope()
    val haptic = LocalHapticFeedback.current
    val density = LocalDensity.current
    var trackHeightPx by remember { mutableFloatStateOf(1f) }
    var isDragging by remember { mutableStateOf(false) }
    var dragFraction by remember { mutableFloatStateOf(0f) }
    var lastHapticIndex by remember { mutableIntStateOf(-1) }

    val maxIdx = (totalItems - 1).coerceAtLeast(1)
    val thumbHeightDp = 42.dp
    val thumbHeightPx = with(density) { thumbHeightDp.toPx() }

    val listFraction by remember(listState, totalItems, itemIndexOffset) {
        derivedStateOf {
            val idx = (listState.firstVisibleItemIndex - itemIndexOffset).coerceIn(0, maxIdx)
            (idx.toFloat() / maxIdx.toFloat()).coerceIn(0f, 1f)
        }
    }

    val activeFraction = if (isDragging) dragFraction else listFraction
    val activeIdx = (activeFraction * maxIdx).roundToInt().coerceIn(0, maxIdx)
    val usableTrackPx = (trackHeightPx - thumbHeightPx).coerceAtLeast(1f)
    val thumbTopPx = (activeFraction * usableTrackPx).roundToInt()

    fun scrubToY(yPx: Float) {
        val frac = ((yPx - thumbHeightPx * 0.5f) / usableTrackPx).coerceIn(0f, 1f)
        dragFraction = frac
        val target = (frac * maxIdx).roundToInt().coerceIn(0, maxIdx)
        if (target != lastHapticIndex) {
            lastHapticIndex = target
            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            scope.launch {
                listState.scrollToItem(target + itemIndexOffset)
            }
        }
    }

    // Floating turn preview bubble beside thumb while scrubbing
    AnimatedVisibility(
        visible = isDragging,
        enter = fadeIn(),
        exit = fadeOut(),
        modifier = Modifier
            .align(Alignment.TopEnd)
            .padding(top = 16.dp, end = 28.dp)
            .offset { IntOffset(0, thumbTopPx.coerceIn(0, usableTrackPx.roundToInt())) }
    ) {
        val (title, preview) = remember(activeIdx, totalItems) { labelForIndex(activeIdx) }
        Column(
            modifier = Modifier
                .widthIn(min = 110.dp, max = 220.dp)
                .clip(RoundedCornerShape(12.dp))
                .background(VisorColors.CardBg.copy(alpha = 0.96f))
                .border(0.8.dp, VisorColors.Primary.copy(alpha = 0.65f), RoundedCornerShape(12.dp))
                .padding(horizontal = 11.dp, vertical = 7.dp),
            verticalArrangement = Arrangement.spacedBy(2.dp)
        ) {
            Text(
                text = title,
                fontSize = 11.5.sp,
                fontWeight = FontWeight.Bold,
                color = VisorColors.Primary,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            if (preview.isNotBlank()) {
                Text(
                    text = preview,
                    fontSize = 11.sp,
                    color = VisorColors.TextSecondary,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    lineHeight = 15.sp
                )
            }
        }
    }

    // Right-edge touch rail
    Box(
        modifier = Modifier
            .align(Alignment.CenterEnd)
            .fillMaxHeight()
            .width(24.dp)
            .padding(vertical = 16.dp)
            .onSizeChanged { trackHeightPx = it.height.toFloat().coerceAtLeast(1f) }
            .pointerInput(totalItems, itemIndexOffset) {
                detectTapGestures { offset ->
                    scrubToY(offset.y)
                }
            }
            .pointerInput(totalItems, itemIndexOffset) {
                detectVerticalDragGestures(
                    onDragStart = { offset ->
                        isDragging = true
                        lastHapticIndex = -1
                        scrubToY(offset.y)
                    },
                    onDragEnd = { isDragging = false },
                    onDragCancel = { isDragging = false },
                    onVerticalDrag = { change, _ ->
                        change.consume()
                        scrubToY(change.position.y)
                    }
                )
            }
    ) {
        // Subtle vertical track line while dragging
        if (isDragging) {
            Box(
                modifier = Modifier
                    .align(Alignment.CenterEnd)
                    .padding(end = 5.dp)
                    .width(2.dp)
                    .fillMaxHeight()
                    .clip(RoundedCornerShape(999.dp))
                    .background(VisorColors.Primary.copy(alpha = 0.22f))
            )
        }
        // Draggable pill thumb
        Box(
            modifier = Modifier
                .align(Alignment.TopEnd)
                .padding(end = 3.dp)
                .offset { IntOffset(0, thumbTopPx) }
                .width(if (isDragging) 7.dp else 4.5.dp)
                .height(thumbHeightDp)
                .clip(RoundedCornerShape(999.dp))
                .background(
                    if (isDragging) VisorColors.Primary
                    else VisorColors.TextMuted.copy(alpha = 0.42f)
                )
        )
    }
}

/**
 * Compact Prompt Outline / Turn Directory BottomSheet:
 * Lists all user prompts / key turns so users can jump straight to any round in 1 tap.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ConversationOutlineBottomSheet(
    title: String = "对话目录",
    items: List<ConversationOutlineItem>,
    currentListIndex: Int,
    onSelect: (Int) -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.78f).dp
    val outlineListState = rememberLazyListState()

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        modifier = Modifier.heightIn(max = maxSheetHeight),
        sheetState = sheetState,
        containerColor = VisorColors.CardBg
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 18.dp, vertical = 4.dp)
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Icon(
                    imageVector = Icons.Default.FormatListBulleted,
                    contentDescription = null,
                    tint = VisorColors.Primary,
                    modifier = Modifier.size(18.dp)
                )
                Text(
                    text = title,
                    fontSize = 16.sp,
                    fontWeight = FontWeight.Bold,
                    color = VisorColors.TextPrimary,
                    modifier = Modifier.weight(1f)
                )
                Text(
                    text = "${items.size} 条定位点",
                    fontSize = 12.sp,
                    color = VisorColors.TextMuted
                )
                IconButton(onClick = onDismiss, modifier = Modifier.size(28.dp)) {
                    Icon(Icons.Default.Close, contentDescription = "关闭", tint = VisorColors.TextMuted, modifier = Modifier.size(18.dp))
                }
            }
            Spacer(Modifier.height(8.dp))
            HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp)

            if (items.isEmpty()) {
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(vertical = 32.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text("暂无可定位的提问记录", fontSize = 13.sp, color = VisorColors.TextMuted)
                }
            } else {
                LazyColumn(
                    state = outlineListState,
                    modifier = Modifier
                        .fillMaxWidth()
                        .weight(1f, fill = false),
                    contentPadding = PaddingValues(vertical = 8.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp)
                ) {
                    items(items, key = { "${it.listIndex}_${it.badge}" }) { entry ->
                        val isNearCurrent = kotlin.math.abs(entry.listIndex - currentListIndex) <= 1
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(
                                    when {
                                        isNearCurrent -> VisorColors.PrimarySoft
                                        entry.isAccent -> VisorColors.CoralSoft.copy(alpha = 0.55f)
                                        else -> Color.Transparent
                                    }
                                )
                                .clickable {
                                    onSelect(entry.listIndex)
                                    onDismiss()
                                }
                                .padding(horizontal = 12.dp, vertical = 10.dp),
                            verticalAlignment = Alignment.Top,
                            horizontalArrangement = Arrangement.spacedBy(10.dp)
                        ) {
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(
                                        when {
                                            entry.isAccent -> VisorColors.CoralSoft
                                            isNearCurrent -> VisorColors.Primary
                                            else -> VisorColors.SurfaceMuted
                                        }
                                    )
                                    .padding(horizontal = 8.dp, vertical = 3.dp)
                            ) {
                                Text(
                                    text = entry.badge,
                                    fontSize = 11.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = when {
                                        entry.isAccent -> VisorColors.Coral
                                        isNearCurrent -> Color.White
                                        else -> VisorColors.TextSecondary
                                    }
                                )
                            }
                            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                                Text(
                                    text = entry.preview,
                                    fontSize = 13.sp,
                                    lineHeight = 18.sp,
                                    fontWeight = if (isNearCurrent) FontWeight.SemiBold else FontWeight.Normal,
                                    color = VisorColors.TextPrimary,
                                    maxLines = 2,
                                    overflow = TextOverflow.Ellipsis
                                )
                                if (entry.timeLabel.isNotBlank()) {
                                    Text(
                                        text = entry.timeLabel,
                                        fontSize = 10.5.sp,
                                        color = VisorColors.TextMuted
                                    )
                                }
                            }
                        }
                    }
                }
            }
            Spacer(Modifier.height(10.dp))
        }
    }
}
