package com.visor.app.v2.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.rounded.HelpOutline
import androidx.compose.material.icons.automirrored.rounded.VolumeOff
import androidx.compose.material.icons.automirrored.rounded.VolumeUp
import androidx.compose.material.icons.rounded.AspectRatio
import androidx.compose.material.icons.rounded.BugReport
import androidx.compose.material.icons.rounded.Keyboard
import androidx.compose.material.icons.rounded.LockOpen
import androidx.compose.material.icons.rounded.LinkOff
import androidx.compose.material.icons.rounded.MonitorHeart
import androidx.compose.material.icons.rounded.Smartphone
import androidx.compose.material.icons.rounded.SwapVert
import androidx.compose.material.icons.rounded.SystemUpdate
import androidx.compose.material.icons.rounded.TouchApp
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.v2.engine.DisplayPreset
import com.visor.app.v2.engine.VisorV2UiState
import com.visor.app.v2.engine.StreamMode
import com.visor.app.v2.engine.TouchMode

/**
 * Surface 3: Jobs-Minimal Obsidian Control Sheet.
 * Default view = strictly 3 calm layers (zero scrolling, zero clutter):
 *  1) 3-Segment Mode Switcher (办公 / 观影 / 游戏)
 *  2) 4 Essential Toggles (铺满 / 竖屏台 / 声音 / 浮窗)
 *  3) 1-Line Live Network Summary (tap to reveal full 6-metric Leica grid & rare utilities) + Subtle Disconnect.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun QuickControlDrawer(
    onPip: (() -> Unit)?,
    onCurtain: () -> Unit,
    state: VisorV2UiState,
    initialKeyboardOpen: Boolean = false,
    onDismiss: () -> Unit,
    onSelectMode: (StreamMode) -> Unit,
    onToggleTouchMode: () -> Unit,
    onToggleFillScreen: () -> Unit,
    onToggleAutoKeyboard: () -> Unit,
    onToggleHudOverlay: () -> Unit,
    onTogglePortraitSplit: () -> Unit,
    onSelectDisplayPreset: (DisplayPreset) -> Unit,
    onCycleDisplay: () -> Unit,
    onOpenKeyboard: () -> Unit,
    onOpenMac: () -> Unit,
    onWake: () -> Unit,
    onSelectSky: (String) -> Unit,
    onSilentSky: () -> Unit,
    onTriggerSkydive: () -> Unit,
    onToggleMute: () -> Unit,
    onDisconnect: () -> Unit,
    onShowGuide: () -> Unit,
    onSendText: (String) -> Unit,
    onSendKey: (String) -> Unit,
    onSendHotkey: (String) -> Unit,
    onCheckUpdate: () -> Unit,
    onInstallUpdate: () -> Unit,
    onUploadDiagnostics: () -> Unit,
    onOpenTransferClipboard: (Int) -> Unit = {},
    onSelectTargetFps: (Int) -> Unit = {},
    onSelectPhysicalDisplay: (Int, String) -> Unit = { _, _ -> }
) {
    val context = LocalContext.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.80f).dp
    var detailsExpanded by remember { mutableStateOf(false) }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = HybridColors.ObsidianDrawer,
        scrimColor = Color(0x66000000),
        shape = RoundedCornerShape(topStart = 26.dp, topEnd = 26.dp),
        dragHandle = {
            Column(
                modifier = Modifier.fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally
            ) {
                Box(
                    modifier = Modifier
                        .padding(top = 12.dp, bottom = 8.dp)
                        .size(width = 36.dp, height = 3.5.dp)
                        .clip(CircleShape)
                        .background(HybridColors.HairlineStrong)
                )
            }
        }
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .verticalScroll(rememberScrollState())
                .navigationBarsPadding().imePadding()
                .padding(horizontal = 20.dp, vertical = 6.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                DrawerActionTile(Icons.Rounded.Keyboard, "Mac 全键盘", true, Modifier.weight(1f)) {
                    HybridHaptics.tick(context)
                    onOpenMac()
                }
                DrawerActionTile(Icons.Rounded.LockOpen, "唤醒锁屏", true, Modifier.weight(1f)) {
                    HybridHaptics.tick(context)
                    onWake()
                }
                DrawerActionTile(Icons.Rounded.Smartphone, "系统输入法", false, Modifier.weight(1f)) {
                    HybridHaptics.tick(context)
                    onOpenKeyboard()
                }
            }
            Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(14.dp))
                .background(HybridColors.ObsidianSurface).padding(10.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("Skydive 助手", color = HybridColors.PureWhite, fontSize = 13.sp)
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    for ((id, label) in listOf("mini" to "MiniSkydive", "openai" to "OpenAI Skydive")) {
                        Box(Modifier.weight(1f).clip(CircleShape)
                            .background(if (state.skyEngine == id) Color(0xFFE85D2A) else HybridColors.ObsidianElevated)
                            .clickable { onSelectSky(id) }.padding(vertical = 8.dp), contentAlignment = Alignment.Center) {
                            Text(label, color = HybridColors.PureWhite, fontSize = 12.sp)
                        }
                    }
                }
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceAround) {
                    Text("⌨ 发文字指令", Modifier.clickable(onClick = onSilentSky).padding(7.dp),
                        color = HybridColors.PureWhite, fontSize = 13.sp)
                    Text("🎙 语音唤醒", Modifier.clickable(onClick = onTriggerSkydive).padding(7.dp),
                        color = HybridColors.PureWhite, fontSize = 13.sp)
                }
            }
            // 1. 3-Segment Mode Switcher: 办公 | 观影 | 游戏
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(HybridColors.ObsidianSurface)
                    .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(14.dp))
                    .padding(4.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                StreamMode.entries.forEach { mode ->
                    val selected = state.mode == mode
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(10.dp))
                            .background(if (selected) HybridColors.ObsidianElevated else Color.Transparent)
                            .then(
                                if (selected) {
                                    Modifier.border(1.dp, HybridColors.HairlineStrong, RoundedCornerShape(10.dp))
                                } else {
                                    Modifier
                                }
                            )
                            .clickable {
                                HybridHaptics.tick(context)
                                onSelectMode(mode)
                            }
                            .padding(vertical = 10.dp),
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        if (selected) {
                            Box(
                                modifier = Modifier
                                    .padding(end = 6.dp)
                                    .size(5.dp)
                                    .clip(CircleShape)
                                    .background(HybridColors.LeicaRed)
                            )
                        }
                        Text(
                            text = when (mode) {
                                StreamMode.OFFICE -> "办公"
                                StreamMode.CINEMA -> "观影"
                                StreamMode.GAME -> "游戏"
                            },
                            style = HybridTypography.SegmentLabel.copy(
                                color = if (selected) HybridColors.PureWhite else HybridColors.MutedSilver
                            )
                        )
                    }
                }
            }

            // 1.2 Refresh Rate Segmented Pill: 60Hz | 90Hz | 120Hz ProMotion
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .background(HybridColors.ObsidianSurface)
                    .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(12.dp))
                    .padding(3.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                val fpsChoices = listOf(
                    60 to "60Hz 稳帧",
                    90 to "90Hz 丝滑",
                    120 to "120Hz 极致"
                )
                fpsChoices.forEach { (fps, label) ->
                    val selected = state.targetFps == fps
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(9.dp))
                            .background(if (selected) HybridColors.ObsidianElevated else Color.Transparent)
                            .border(
                                width = if (selected) 1.dp else 0.dp,
                                color = if (selected) HybridColors.AmberSignal.copy(alpha = 0.55f) else Color.Transparent,
                                shape = RoundedCornerShape(9.dp)
                            )
                            .clickable {
                                HybridHaptics.tick(context)
                                onSelectTargetFps(fps)
                            }
                            .padding(vertical = 7.dp),
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = label,
                            style = HybridTypography.TelemetryMono.copy(
                                color = if (selected) HybridColors.PureWhite else HybridColors.MutedSilver,
                                fontSize = 11.sp
                            ),
                            maxLines = 1
                        )
                    }
                }
            }

            // 1.5 Display Target Segmented Pill: Physical Displays (incl. MacBook Retina!) + True 4K Virtual Display
            val activeNode = state.nodes.firstOrNull { it.id == (state.activeNodeId ?: state.selectedNodeId) }
            val physicalDisplays = activeNode?.displays.orEmpty()
                .filter { !it.name.contains("Visor", ignoreCase = true) }
                .take(3)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .background(HybridColors.ObsidianSurface)
                    .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(12.dp))
                    .padding(3.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                if (physicalDisplays.size >= 2) {
                    physicalDisplays.forEach { disp ->
                        val selected = state.displayPreset == DisplayPreset.MAC_SCREEN && state.physicalDisplayIndex == disp.index
                        val shortLabel = when {
                            disp.name.contains("Retina", ignoreCase = true) || disp.name.contains("内建") -> "Retina #${disp.index}"
                            disp.index == 1 -> "主屏 #1"
                            else -> "外接 #${disp.index}"
                        }
                        Row(
                            modifier = Modifier
                                .weight(1f)
                                .clip(RoundedCornerShape(9.dp))
                                .background(if (selected) HybridColors.ObsidianElevated else Color.Transparent)
                                .border(
                                    width = if (selected) 1.dp else 0.dp,
                                    color = if (selected) HybridColors.HairlineStrong else Color.Transparent,
                                    shape = RoundedCornerShape(9.dp)
                                )
                                .clickable {
                                    HybridHaptics.tick(context)
                                    onSelectPhysicalDisplay(disp.index, disp.name.ifBlank { shortLabel })
                                }
                                .padding(vertical = 9.dp),
                            horizontalArrangement = Arrangement.Center,
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Text(
                                text = shortLabel,
                                style = HybridTypography.SegmentLabel.copy(
                                    color = if (selected) HybridColors.PureWhite else HybridColors.MutedSilver,
                                    fontSize = 12.sp
                                ),
                                maxLines = 1
                            )
                        }
                    }
                } else {
                    val selected = state.displayPreset == DisplayPreset.MAC_SCREEN
                    Row(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(9.dp))
                            .background(if (selected) HybridColors.ObsidianElevated else Color.Transparent)
                            .border(
                                width = if (selected) 1.dp else 0.dp,
                                color = if (selected) HybridColors.HairlineStrong else Color.Transparent,
                                shape = RoundedCornerShape(9.dp)
                            )
                            .clickable {
                                HybridHaptics.tick(context)
                                onSelectDisplayPreset(DisplayPreset.MAC_SCREEN)
                            }
                            .padding(vertical = 9.dp),
                        horizontalArrangement = Arrangement.Center,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = "Mac 主屏",
                            style = HybridTypography.SegmentLabel.copy(
                                color = if (selected) HybridColors.PureWhite else HybridColors.MutedSilver
                            ),
                            maxLines = 1
                        )
                    }
                }
                val vdSelected = state.displayPreset == DisplayPreset.AUTO_FIT
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(9.dp))
                        .background(if (vdSelected) HybridColors.ObsidianElevated else Color.Transparent)
                        .border(
                            width = if (vdSelected) 1.dp else 0.dp,
                            color = if (vdSelected) HybridColors.LiveEmerald.copy(alpha = 0.55f) else Color.Transparent,
                            shape = RoundedCornerShape(9.dp)
                        )
                        .clickable {
                            HybridHaptics.tick(context)
                            onSelectDisplayPreset(DisplayPreset.AUTO_FIT)
                        }
                        .padding(vertical = 9.dp),
                    horizontalArrangement = Arrangement.Center,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    if (vdSelected) {
                        Box(
                            modifier = Modifier
                                .padding(end = 5.dp)
                                .size(5.dp)
                                .clip(CircleShape)
                                .background(HybridColors.LiveEmerald)
                        )
                    }
                    Text(
                        text = if (state.telemetry.virtualDisplayActive) "真4K扩展 · 活跃" else "真4K扩展屏",
                        style = HybridTypography.SegmentLabel.copy(
                            color = if (vdSelected) HybridColors.PureWhite else HybridColors.MutedSilver,
                            fontSize = 12.sp
                        ),
                        maxLines = 1
                    )
                }
            }

            // 2. Strictly 4 Essential Toggles (zero clutter!)
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                DrawerActionTile(
                    icon = Icons.Rounded.AspectRatio,
                    label = if (state.fillScreen) "已铺满" else "铺满屏",
                    active = state.fillScreen,
                    modifier = Modifier.weight(1f),
                    onClick = {
                        HybridHaptics.tick(context)
                        onToggleFillScreen()
                    }
                )
                DrawerActionTile(
                    icon = Icons.Rounded.Smartphone,
                    label = if (state.portraitSplitMode) "竖屏台" else "纯画布",
                    active = state.portraitSplitMode,
                    modifier = Modifier.weight(1f),
                    onClick = {
                        HybridHaptics.tick(context)
                        onTogglePortraitSplit()
                    }
                )
                DrawerActionTile(
                    icon = if (state.audioMuted) Icons.AutoMirrored.Rounded.VolumeOff else Icons.AutoMirrored.Rounded.VolumeUp,
                    label = if (state.audioMuted) "已静音" else "声音开",
                    active = !state.audioMuted,
                    modifier = Modifier.weight(1f),
                    onClick = {
                        HybridHaptics.tick(context)
                        onToggleMute()
                    }
                )
                DrawerActionTile(
                    icon = Icons.Rounded.MonitorHeart,
                    label = "网络浮窗",
                    active = state.showHudOverlay,
                    modifier = Modifier.weight(1f),
                    onClick = {
                        HybridHaptics.tick(context)
                        onToggleHudOverlay()
                    }
                )
            }

            // 2.5 Cross-Device Transfer & Bidirectional Clipboard 1-Tap Strip
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(13.dp))
                        .background(HybridColors.ObsidianSurface)
                        .border(1.dp, HybridColors.AmberSignal.copy(alpha = 0.42f), RoundedCornerShape(13.dp))
                        .clickable {
                            HybridHaptics.click(context)
                            onDismiss()
                            onOpenTransferClipboard(0)
                        }
                        .padding(horizontal = 12.dp, vertical = 11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Icon(
                        imageVector = Icons.Rounded.SwapVert,
                        contentDescription = "互传图片视频",
                        tint = HybridColors.AmberSignal,
                        modifier = Modifier.size(17.dp)
                    )
                    Text(
                        text = "发图 / 视频 / 文件",
                        style = HybridTypography.SegmentLabel.copy(fontSize = 12.5.sp),
                        maxLines = 1
                    )
                }
                Row(
                    modifier = Modifier
                        .weight(1f)
                        .clip(RoundedCornerShape(13.dp))
                        .background(HybridColors.ObsidianSurface)
                        .border(1.dp, HybridColors.LiveEmerald.copy(alpha = 0.38f), RoundedCornerShape(13.dp))
                        .clickable {
                            HybridHaptics.click(context)
                            onDismiss()
                            onOpenTransferClipboard(1)
                        }
                        .padding(horizontal = 12.dp, vertical = 11.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    Box(
                        modifier = Modifier
                            .size(6.dp)
                            .clip(CircleShape)
                            .background(
                                if (state.transferClipboard.autoClipboardSync) HybridColors.LiveEmerald
                                else HybridColors.DimSlate
                            )
                    )
                    Text(
                        text = "跨端剪贴板",
                        style = HybridTypography.SegmentLabel.copy(fontSize = 12.5.sp),
                        maxLines = 1
                    )
                }
            }

            // Optional 1-line OTA update banner ONLY when a newer version is available
            val availOta = state.ota.available
            if (availOta != null) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(12.dp))
                        .background(HybridColors.LeicaRedSoft)
                        .border(1.dp, HybridColors.LeicaRed.copy(alpha = 0.65f), RoundedCornerShape(12.dp))
                        .clickable(enabled = !state.ota.downloading) {
                            HybridHaptics.click(context)
                            onInstallUpdate()
                        }
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.SystemUpdate,
                            contentDescription = null,
                            tint = HybridColors.LeicaRed,
                            modifier = Modifier.size(16.dp)
                        )
                        Text(
                            text = if (state.ota.downloading) {
                                "正在下载 v${availOta.versionName} (${state.ota.progress}%)"
                            } else {
                                "新版本 v${availOta.versionName} 可用"
                            },
                            style = HybridTypography.SegmentLabel.copy(fontSize = 12.5.sp)
                        )
                    }
                    if (!state.ota.downloading) {
                        Text(
                            text = "立即更新",
                            style = HybridTypography.TelemetryMono.copy(color = HybridColors.LeicaRed)
                        )
                    }
                }
            }

            // 3. Quiet 1-Line Live Network Bar (tap to expand Leica 6-metric telemetry + rare advanced items)
            val t = state.telemetry
            val linkDotColor = when {
                t.lossPercent >= 3f || t.rttMs >= 60 -> HybridColors.LeicaRed
                t.lossPercent >= 0.8f || t.rttMs >= 25 -> Color(0xFFF5A623)
                else -> HybridColors.LiveEmerald
            }
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(HybridColors.ObsidianSurface)
                    .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(14.dp))
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clickable {
                            HybridHaptics.tick(context)
                            detailsExpanded = !detailsExpanded
                        },
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.SpaceBetween
                ) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(7.dp),
                        modifier = Modifier.weight(1f)
                    ) {
                        Box(
                            modifier = Modifier
                                .size(6.dp)
                                .clip(CircleShape)
                                .background(linkDotColor)
                        )
                        Text(
                            text = t.compactHudLine(),
                            style = HybridTypography.TelemetryMono.copy(
                                color = HybridColors.PureWhite,
                                fontSize = 10.5.sp
                            ),
                            maxLines = 1
                        )
                    }
                    Text(
                        text = if (detailsExpanded) "收起" else "高级 ›",
                        style = HybridTypography.TelemetryMono.copy(
                            color = HybridColors.MutedSilver,
                            fontSize = 10.5.sp
                        )
                    )
                }

                AnimatedVisibility(visible = detailsExpanded) {
                    val pixelLabel = if (t.streamWidth > 0 && t.streamHeight > 0) {
                        "${t.streamWidth}×${t.streamHeight}"
                    } else {
                        t.resolutionLabel
                    }
                    val rateActual = String.format(java.util.Locale.US, "%.1f", t.bitrateMbps)
                    val rateTarget = if (t.targetBitrateMbps > 0f) {
                        String.format(java.util.Locale.US, "/%.0fM", t.targetBitrateMbps)
                    } else {
                        " Mbps"
                    }
                    val lossStr = String.format(java.util.Locale.US, "%.1f%%", t.lossPercent)
                    val routeHost = t.endpoint.substringBefore(':').ifBlank { t.transportLabel }

                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(7.dp)
                        ) {
                            TelemetryMetricCell("画质 / 编码", "$pixelLabel · ${t.codecLabel}", Modifier.weight(1f))
                            TelemetryMetricCell("实时帧率", "${t.fps} / ${t.targetFps} FPS", Modifier.weight(1f))
                            TelemetryMetricCell("码率", "${rateActual}${rateTarget}", Modifier.weight(1f))
                        }
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(7.dp)
                        ) {
                            TelemetryMetricCell("延迟 / 抖动", "${t.rttMs}ms · ±${t.jitterMs}ms", Modifier.weight(1f))
                            TelemetryMetricCell("丢包 / FEC", "$lossStr · 补${t.fecRecoveredCount}", Modifier.weight(1f))
                            TelemetryMetricCell("节点链路", "${t.transportLabel} · $routeHost", Modifier.weight(1f))
                        }
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState()),
                            horizontalArrangement = Arrangement.spacedBy(7.dp)
                        ) {
                            MiniUtilityPill(
                                icon = Icons.Rounded.TouchApp,
                                label = state.touchMode.label,
                                onClick = {
                                    HybridHaptics.tick(context)
                                    onToggleTouchMode()
                                }
                            )
                            MiniUtilityPill(
                                icon = Icons.Rounded.Keyboard,
                                label = if (state.autoKeyboard) "自动键盘：开" else "自动键盘：关",
                                onClick = {
                                    HybridHaptics.tick(context)
                                    onToggleAutoKeyboard()
                                }
                            )
                            MiniUtilityPill(
                                icon = Icons.Rounded.SystemUpdate,
                                label = if (state.ota.checking) "检查中..." else "检查更新",
                                onClick = {
                                    HybridHaptics.tick(context)
                                    onCheckUpdate()
                                }
                            )
                            MiniUtilityPill(
                                icon = Icons.Rounded.BugReport,
                                label = "上报诊断",
                                onClick = {
                                    HybridHaptics.tick(context)
                                    onUploadDiagnostics()
                                }
                            )
                            MiniUtilityPill(
                                icon = Icons.AutoMirrored.Rounded.HelpOutline,
                                label = "手势指南",
                                onClick = {
                                    HybridHaptics.tick(context)
                                    onDismiss()
                                    onShowGuide()
                                }
                            )
                        }
                    }
                }
            }

            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly) {
                if (onPip != null) MiniUtilityPill(Icons.Rounded.Smartphone, "盯屏小窗") {
                    onDismiss()
                    onPip()
                }
                MiniUtilityPill(Icons.Rounded.AspectRatio, if (state.curtain) "解除隐私黑屏" else "隐私黑屏", onCurtain)
            }

            // 4. Clean bottom Disconnect action (clearly separated from toggles)
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .background(HybridColors.ObsidianSurface)
                    .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(12.dp))
                    .clickable {
                        HybridHaptics.click(context)
                        onDismiss()
                        onDisconnect()
                    }
                    .padding(vertical = 11.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Icon(
                    imageVector = Icons.Rounded.LinkOff,
                    contentDescription = "断开连接",
                    tint = HybridColors.LeicaRed,
                    modifier = Modifier.size(16.dp)
                )
                Text(
                    text = "断开连接",
                    color = HybridColors.LeicaRed,
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium
                )
            }

            Spacer(modifier = Modifier.height(4.dp))
        }
    }
}

@Composable
private fun DrawerActionTile(
    icon: ImageVector,
    label: String,
    active: Boolean,
    modifier: Modifier = Modifier,
    onClick: () -> Unit
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(14.dp))
            .background(if (active) HybridColors.ObsidianElevated else HybridColors.ObsidianSurface)
            .border(
                1.dp,
                if (active) HybridColors.HairlineStrong else HybridColors.HairlineBorder,
                RoundedCornerShape(14.dp)
            )
            .clickable(onClick = onClick)
            .padding(vertical = 13.dp, horizontal = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(7.dp)
    ) {
        Icon(
            imageVector = icon,
            contentDescription = label,
            tint = if (active) HybridColors.PureWhite else HybridColors.MutedSilver,
            modifier = Modifier.size(20.dp)
        )
        Text(
            text = label,
            style = HybridTypography.TileLabel.copy(
                color = if (active) HybridColors.PureWhite else HybridColors.MutedSilver
            ),
            maxLines = 1
        )
    }
}

@Composable
private fun TelemetryMetricCell(
    label: String,
    value: String,
    modifier: Modifier = Modifier
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(9.dp))
            .background(Color(0x66060708))
            .padding(horizontal = 8.dp, vertical = 6.dp),
        verticalArrangement = Arrangement.spacedBy(2.dp)
    ) {
        Text(
            text = label,
            style = HybridTypography.TelemetryMono.copy(color = HybridColors.DimSlate, fontSize = 9.5.sp),
            maxLines = 1
        )
        Text(
            text = value,
            style = HybridTypography.TelemetryMono.copy(color = HybridColors.PureWhite, fontSize = 10.5.sp),
            maxLines = 1
        )
    }
}

@Composable
private fun MiniUtilityPill(
    icon: ImageVector,
    label: String,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(Color(0x66060708))
            .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(999.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 10.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(5.dp)
    ) {
        Icon(
            imageVector = icon,
            contentDescription = label,
            tint = HybridColors.MutedSilver,
            modifier = Modifier.size(13.dp)
        )
        Text(
            text = label,
            style = HybridTypography.TileLabel.copy(color = HybridColors.PureWhite, fontSize = 11.sp)
        )
    }
}
