package com.visor.app.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.DesktopMac
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import coil.compose.AsyncImage
import com.visor.app.data.NodeDto
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.ThreadTarget
import com.visor.app.ui.theme.VisorColors

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NodesScreen(
    state: VisorUiState,
    resolveArtifactUrl: (String) -> String,
    onRefresh: () -> Unit,
    onOpenRemote: (NodeDto) -> Unit,
    onOpenThread: (ThreadTarget) -> Unit,
    onGoDispatch: () -> Unit
) {
    val onlineCount = remember(state.nodes) { state.nodes.count { it.status != "offline" } }
    val grouped = remember(state.nodes) {
        state.nodes.groupBy { it.groupName.ifBlank { "我的电脑" } }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
    ) {
        // Apple Large Title Header
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clickable { onRefresh() }
                .padding(start = 20.dp, end = 20.dp, top = 14.dp, bottom = 10.dp),
            verticalArrangement = Arrangement.spacedBy(3.dp)
        ) {
            Text(
                text = "设备",
                fontSize = 28.sp,
                fontWeight = FontWeight.Bold,
                letterSpacing = (-0.4).sp,
                color = VisorColors.TextPrimary
            )
            Text(
                text = if (state.nodes.isEmpty()) "尚未配对电脑"
                else "$onlineCount / ${state.nodes.size} 台在线 · 点桌面预览直达远控",
                fontSize = 12.5.sp,
                color = VisorColors.TextSecondary
            )
        }

        PullToRefreshBox(
            isRefreshing = state.loading,
            onRefresh = onRefresh,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
        ) {
            LazyColumn(
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = 20.dp, end = 20.dp, top = 4.dp, bottom = 28.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp)
            ) {
                if (state.nodes.isEmpty()) {
                    item {
                        VisorCard(modifier = Modifier.fillMaxWidth()) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .padding(vertical = 36.dp, horizontal = 20.dp),
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Icon(
                                    imageVector = Icons.Outlined.Computer,
                                    contentDescription = null,
                                    tint = VisorColors.TextMuted,
                                    modifier = Modifier.size(32.dp)
                                )
                                Text(
                                    text = "还没有连接的 Mac",
                                    fontSize = 15.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.TextPrimary
                                )
                                Text(
                                    text = "前往「我的 → 添加 Mac 节点」生成配对码",
                                    fontSize = 12.5.sp,
                                    color = VisorColors.TextSecondary
                                )
                            }
                        }
                    }
                } else {
                    grouped.forEach { (groupName, groupNodes) ->
                        if (grouped.size > 1) {
                            item(key = "header_$groupName") {
                                Text(
                                    text = groupName,
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Medium,
                                    color = VisorColors.TextSecondary,
                                    modifier = Modifier.padding(start = 6.dp, top = 4.dp)
                                )
                            }
                        }
                        items(groupNodes, key = { it.id }, contentType = { "node_card" }) { node ->
                            AppleDeviceHeroCard(
                                node = node,
                                previewUrl = resolveArtifactUrl(node.previewUrl),
                                onOpenRemote = { if (node.status != "offline") onOpenRemote(node) },
                                onOpenThread = {
                                    onOpenThread(
                                        ThreadTarget(
                                            nodeId = node.id,
                                            nodeName = node.name,
                                            roleTag = node.roleTag
                                        )
                                    )
                                }
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun AppleDeviceHeroCard(
    node: NodeDto,
    previewUrl: String,
    onOpenRemote: () -> Unit,
    onOpenThread: () -> Unit
) {
    val online = node.status != "offline"
    val cardShape = RoundedCornerShape(18.dp)

    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(cardShape)
            .background(VisorColors.CardBg)
            .border(0.55.dp, VisorColors.CardBorder, cardShape)
    ) {
        // Hero Live Desktop Preview (tap anywhere on preview to jump straight into remote control)
        if (online && previewUrl.isNotBlank()) {
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(164.dp)
                    .background(Color(0xFF0E1016))
                    .clickable(onClick = onOpenRemote)
            ) {
                AsyncImage(
                    model = previewUrl,
                    contentDescription = "${node.name} 实时桌面",
                    contentScale = ContentScale.Crop,
                    modifier = Modifier.fillMaxSize()
                )
                // Frosted floating live status badge
                Row(
                    modifier = Modifier
                        .align(Alignment.TopStart)
                        .padding(10.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color(0xCC111319))
                        .border(0.5.dp, Color.White.copy(alpha = 0.16f), RoundedCornerShape(999.dp))
                        .padding(horizontal = 9.dp, vertical = 4.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp)
                ) {
                    if (node.status == "busy") {
                        CircularProgressIndicator(
                            modifier = Modifier.size(10.dp),
                            strokeWidth = 1.5.dp,
                            color = VisorColors.Primary
                        )
                    } else {
                        Box(
                            modifier = Modifier
                                .size(6.5.dp)
                                .clip(CircleShape)
                                .background(Color(0xFF34D399))
                        )
                    }
                    Text(
                        text = buildList {
                            if (node.runningAgentCount > 0) add("${node.runningAgentCount} Agent")
                            else add("在线")
                            if (node.displays.size > 1) add("${node.displays.size} 屏")
                        }.joinToString(" · "),
                        color = Color.White,
                        fontSize = 11.sp,
                        fontWeight = FontWeight.Medium
                    )
                }
            }
        }

        // Clean Device Identity Row
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clickable(onClick = if (online) onOpenRemote else onOpenThread)
                .padding(horizontal = 16.dp, vertical = 14.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(RoundedCornerShape(10.dp))
                    .background(if (online) VisorColors.PrimarySoft else VisorColors.SurfaceMuted),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = Icons.Outlined.Computer,
                    contentDescription = null,
                    tint = if (online) VisorColors.Primary else VisorColors.Offline,
                    modifier = Modifier.size(19.dp)
                )
            }
            Spacer(Modifier.width(12.dp))
            Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = node.name,
                    fontSize = 15.5.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = VisorColors.TextPrimary,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp)
                ) {
                    if (!online || previewUrl.isBlank()) {
                        Box(
                            modifier = Modifier
                                .size(6.5.dp)
                                .clip(CircleShape)
                                .background(if (online) VisorColors.Emerald else VisorColors.Offline)
                        )
                    }
                    Text(
                        text = node.currentSummary.ifBlank { formatNodeIdleText(node.status, node.lastActiveAt) },
                        fontSize = 12.5.sp,
                        color = VisorColors.TextSecondary,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                }
            }
        }

        // Crisp 2-Action Apple Footer (Remote Control | Message)
        HorizontalDivider(color = VisorColors.CardBorder, thickness = 0.5.dp)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(44.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Row(
                modifier = Modifier
                    .weight(1f)
                    .height(44.dp)
                    .clickable(enabled = online, onClick = onOpenRemote),
                horizontalArrangement = Arrangement.Center,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Icon(
                    imageVector = Icons.Default.DesktopMac,
                    contentDescription = "远程控制",
                    tint = if (online) VisorColors.Primary else VisorColors.TextMuted,
                    modifier = Modifier.size(16.dp)
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = if (online) "远程控制" else "设备离线",
                    fontSize = 13.5.sp,
                    fontWeight = FontWeight.SemiBold,
                    color = if (online) VisorColors.Primary else VisorColors.TextMuted
                )
            }
            Box(
                modifier = Modifier
                    .width(0.5.dp)
                    .height(22.dp)
                    .background(VisorColors.CardBorder)
            )
            Row(
                modifier = Modifier
                    .weight(1f)
                    .height(44.dp)
                    .clickable(onClick = onOpenThread),
                horizontalArrangement = Arrangement.Center,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Icon(
                    imageVector = Icons.Outlined.ChatBubbleOutline,
                    contentDescription = "发消息",
                    tint = VisorColors.TextSecondary,
                    modifier = Modifier.size(16.dp)
                )
                Spacer(Modifier.width(6.dp))
                Text(
                    text = "对话",
                    fontSize = 13.5.sp,
                    fontWeight = FontWeight.Medium,
                    color = VisorColors.TextPrimary
                )
            }
        }
    }
}
