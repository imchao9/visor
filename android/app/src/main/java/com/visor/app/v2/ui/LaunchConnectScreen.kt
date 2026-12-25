package com.visor.app.v2.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import androidx.compose.foundation.layout.displayCutoutPadding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.rounded.Add
import androidx.compose.material.icons.rounded.Dialpad
import androidx.compose.material.icons.rounded.QrCodeScanner
import androidx.compose.material.icons.rounded.Refresh
import androidx.compose.material.icons.rounded.SwapVert
import androidx.compose.material.icons.rounded.SystemUpdate
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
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
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.data.NodeDto
import com.visor.app.v2.engine.ConnectionPhase
import com.visor.app.v2.engine.VisorV2UiState
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanOptions

/**
 * Surface 1: Instant Connect Screen (Obsidian Optics pitch-black OLED aesthetic).
 * Normally flashes briefly while auto-connecting straight into the 4K Mac canvas.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun LaunchConnectScreen(
    state: VisorV2UiState,
    onConnectNode: (NodeDto) -> Unit,
    onWake: (NodeDto) -> Unit,
    onSelectNode: (String) -> Unit,
    onRefresh: () -> Unit,
    onBindWithCodeOrQr: (String) -> Unit,
    onSaveServer: (String, String) -> Unit,
    onInstallOta: () -> Unit,
    onOpenTransferClipboard: () -> Unit = {}
) {
    val context = LocalContext.current
    var showServerSheet by remember { mutableStateOf(false) }
    var showCodeSheet by remember { mutableStateOf(false) }

    val qrScannerLauncher = rememberLauncherForActivityResult(ScanContract()) { result ->
        val raw = result.contents?.trim().orEmpty()
        if (raw.isNotEmpty()) {
            HybridHaptics.click(context)
            onBindWithCodeOrQr(raw)
        }
    }

    val launchQrScan = {
        HybridHaptics.tick(context)
        val opts = ScanOptions().apply {
            setDesiredBarcodeFormats(ScanOptions.QR_CODE)
            setPrompt("对准 Mac「Visor」上的连接二维码")
            setBeepEnabled(false)
            setOrientationLocked(false)
            setBarcodeImageEnabled(false)
        }
        qrScannerLauncher.launch(opts)
    }

    val pulseTransition = rememberInfiniteTransition(label = "mac_pulse")
    val pulseAlpha by pulseTransition.animateFloat(
        initialValue = 0.35f,
        targetValue = 0.95f,
        animationSpec = infiniteRepeatable(
            animation = tween(1350, easing = FastOutSlowInEasing),
            repeatMode = RepeatMode.Reverse
        ),
        label = "pulse_alpha"
    )

    val isBusy = state.phase == ConnectionPhase.SEARCHING || state.phase == ConnectionPhase.CONNECTING

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(
                Brush.radialGradient(
                    colors = listOf(Color(0xFF0D0F13), HybridColors.PitchBlack),
                    radius = 1100f
                )
            )
            .statusBarsPadding()
            .displayCutoutPadding()
            .navigationBarsPadding()
    ) {
        // Subtle top-right actions (Refresh + Server/Pairing)
        Row(
            modifier = Modifier
                .align(Alignment.TopEnd)
                .padding(horizontal = 20.dp, vertical = 14.dp),
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            if (state.nodes.isNotEmpty()) {
                HairlineCircleButton(
                    onClick = {
                        HybridHaptics.tick(context)
                        onOpenTransferClipboard()
                    }
                ) {
                    Icon(
                        imageVector = Icons.Rounded.SwapVert,
                        contentDescription = "快传与剪贴板",
                        tint = HybridColors.AmberSignal,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }
            HairlineCircleButton(
                onClick = {
                    HybridHaptics.tick(context)
                    onRefresh()
                }
            ) {
                Icon(
                    imageVector = Icons.Rounded.Refresh,
                    contentDescription = "Refresh",
                    tint = HybridColors.MutedSilver,
                    modifier = Modifier.size(18.dp)
                )
            }
            HairlineCircleButton(
                onClick = {
                    HybridHaptics.tick(context)
                    showServerSheet = true
                }
            ) {
                Icon(
                    imageVector = Icons.Rounded.Add,
                    contentDescription = "Server",
                    tint = HybridColors.MutedSilver,
                    modifier = Modifier.size(18.dp)
                )
            }
        }

        // Centerpiece: MacBook wireframe + name + hairline telemetry pill
        val nodes = state.nodes
        if (nodes.isNotEmpty()) {
            val initialPage = nodes.indexOfFirst { it.id == state.selectedNodeId }.coerceAtLeast(0)
            val pagerState = rememberPagerState(initialPage = initialPage, pageCount = { nodes.size })

            LaunchedEffect(pagerState.currentPage, nodes) {
                nodes.getOrNull(pagerState.currentPage)?.let { onSelectNode(it.id) }
            }

            Column(
                modifier = Modifier
                    .align(Alignment.Center)
                    .fillMaxWidth(),
                horizontalAlignment = Alignment.CenterHorizontally
            ) {
                HorizontalPager(
                    state = pagerState,
                    modifier = Modifier.fillMaxWidth()
                ) { page ->
                    val node = nodes[page]
                    val online = node.status.lowercase() in listOf("online", "idle", "busy")
                    val waking = state.wakingId == node.id
                    val canWake = node.wakeTargets.isNotEmpty() && (!online ||
                        (state.phase == ConnectionPhase.ERROR && node.lanToken.isNotBlank() && state.selectedNodeId == node.id))
                    val statusPillText = when {
                        waking -> "等待 Mac 上线…"
                        canWake -> "唤醒 Mac"
                        state.phase == ConnectionPhase.CONNECTING && state.activeNodeId == node.id ->
                            if (node.lanToken.isBlank()) "请在 MAC 上点击允许" else "正在建立 4K HEVC 直连"
                        online && node.lanToken.isBlank() && node.lanAddrs.isNotEmpty() ->
                            "同局域网已发现 · 轻点一键配对"
                        online && node.lanAddrs.isNotEmpty() -> {
                            val rtt = if (state.telemetry.rttMs > 0) "${state.telemetry.rttMs}ms · " else ""
                            "P2P · ${rtt}READY"
                        }
                        online -> "在线 · 轻点直连"
                        else -> "离线"
                    }

                    MacCenterpieceCard(
                        title = node.name.ifBlank { "MacBook Pro" },
                        statusText = statusPillText,
                        dotColor = when {
                            state.phase == ConnectionPhase.CONNECTING && state.activeNodeId == node.id -> HybridColors.AmberSignal
                            waking -> HybridColors.AmberSignal
                            online -> HybridColors.LeicaRed
                            else -> HybridColors.DimSlate
                        },
                        wireAlpha = if (isBusy) pulseAlpha else if (online) 0.92f else 0.35f,
                        onTap = {
                            if (waking) return@MacCenterpieceCard
                            if (canWake) {
                                HybridHaptics.click(context)
                                onWake(node)
                            } else if (online) {
                                HybridHaptics.click(context)
                                onConnectNode(node)
                            } else {
                                HybridHaptics.tick(context)
                                onRefresh()
                            }
                        }
                    )
                }

                // Multi-Mac minimal dot indicator
                if (nodes.size > 1) {
                    Spacer(modifier = Modifier.height(28.dp))
                    Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                        repeat(nodes.size) { index ->
                            val selected = pagerState.currentPage == index
                            Box(
                                modifier = Modifier
                                    .size(if (selected) 16.dp else 5.dp, 5.dp)
                                    .clip(CircleShape)
                                    .background(if (selected) HybridColors.PureWhite else HybridColors.HairlineStrong)
                            )
                        }
                    }
                }
            }
        } else {
            val statusText = when {
                state.phase == ConnectionPhase.CONNECTING -> "正在绑定并连接..."
                state.phase == ConnectionPhase.SEARCHING -> "正在搜索局域网 MAC..."
                state.serverUrl.isBlank() -> "选择附近的 Mac 或扫码直连"
                !state.apiKeyConfigured -> "扫码或输入 6 位匹配码连接电脑"
                !state.errorMessage.isNullOrBlank() -> "连接异常 · 轻点重试"
                else -> "暂无在线 MAC · 扫码添加"
            }
            Box(modifier = Modifier.align(Alignment.Center)) {
                MacCenterpieceCard(
                    title = "Visor",
                    statusText = statusText,
                    dotColor = if (isBusy) HybridColors.AmberSignal else HybridColors.LeicaRed,
                    wireAlpha = if (isBusy) pulseAlpha else 0.55f,
                    onTap = {
                        HybridHaptics.tick(context)
                        if (!state.apiKeyConfigured) {
                            launchQrScan()
                        } else {
                            onRefresh()
                        }
                    }
                )
            }
        }

        // Bottom whisper: zero-friction QR scan & 6-digit bind pills + error note + OTA pill
        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .padding(horizontal = 24.dp, vertical = 22.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Row(
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = HybridColors.PureWhite,
                    modifier = Modifier.clickable { launchQrScan() }
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 18.dp, vertical = 11.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(7.dp)
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.QrCodeScanner,
                            contentDescription = "扫一扫",
                            tint = HybridColors.PitchBlack,
                            modifier = Modifier.size(16.dp)
                        )
                        Text(
                            text = "扫一扫连接",
                            style = HybridTypography.SegmentLabel.copy(
                                color = HybridColors.PitchBlack,
                                fontWeight = FontWeight.SemiBold
                            )
                        )
                    }
                }
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = HybridColors.ObsidianSurface,
                    border = BorderStroke(1.dp, HybridColors.HairlineStrong),
                    modifier = Modifier.clickable {
                        HybridHaptics.tick(context)
                        showCodeSheet = true
                    }
                ) {
                    Row(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 11.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(7.dp)
                    ) {
                        Icon(
                            imageVector = Icons.Rounded.Dialpad,
                            contentDescription = "匹配码",
                            tint = HybridColors.PureWhite,
                            modifier = Modifier.size(16.dp)
                        )
                        Text(
                            text = "6 位匹配码",
                            style = HybridTypography.SegmentLabel.copy(color = HybridColors.PureWhite)
                        )
                    }
                }
            }
            AnimatedVisibility(
                visible = !state.errorMessage.isNullOrBlank(),
                enter = fadeIn(),
                exit = fadeOut()
            ) {
                Text(
                    text = state.errorMessage.orEmpty(),
                    style = HybridTypography.TileLabel.copy(color = HybridColors.LeicaRed),
                    textAlign = TextAlign.Center,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }

            val otaRelease = state.ota.available
            if (otaRelease != null) {
                Surface(
                    shape = RoundedCornerShape(999.dp),
                    color = HybridColors.ObsidianSurface,
                    border = BorderStroke(1.dp, HybridColors.HairlineBorder),
                    modifier = Modifier.clickable(enabled = !state.ota.downloading) {
                        HybridHaptics.click(context)
                        onInstallOta()
                    }
                ) {
                    Column(
                        modifier = Modifier.padding(horizontal = 16.dp, vertical = 10.dp),
                        horizontalAlignment = Alignment.CenterHorizontally
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                        ) {
                            Icon(
                                imageVector = Icons.Rounded.SystemUpdate,
                                contentDescription = null,
                                tint = HybridColors.LeicaRed,
                                modifier = Modifier.size(15.dp)
                            )
                            Text(
                                text = if (state.ota.downloading) {
                                    "DOWNLOADING v${otaRelease.versionName} · ${state.ota.progress}%"
                                } else {
                                    "UPDATE AVAILABLE · v${otaRelease.versionName}"
                                },
                                style = HybridTypography.TelemetryMono.copy(color = HybridColors.PureWhite)
                            )
                        }
                        if (state.ota.downloading) {
                            Spacer(modifier = Modifier.height(6.dp))
                            LinearProgressIndicator(
                                progress = { (state.ota.progress / 100f).coerceIn(0f, 1f) },
                                modifier = Modifier
                                    .width(180.dp)
                                    .height(2.dp)
                                    .clip(CircleShape),
                                color = HybridColors.LeicaRed,
                                trackColor = HybridColors.HairlineBorder
                            )
                        }
                    }
                }
            }
        }
    }

    if (showCodeSheet) {
        BindCodeBottomSheet(
            onDismiss = { showCodeSheet = false },
            onSubmitCode = { code ->
                showCodeSheet = false
                onBindWithCodeOrQr(code)
            },
            onOpenAdvanced = {
                showCodeSheet = false
                showServerSheet = true
            }
        )
    }

    if (showServerSheet) {
        ServerPairingBottomSheet(
            initialUrl = state.serverUrl,
            onDismiss = { showServerSheet = false },
            onSave = { url, key ->
                showServerSheet = false
                onSaveServer(url, key)
            }
        )
    }
}

@Composable
private fun MacCenterpieceCard(
    title: String,
    statusText: String,
    dotColor: Color,
    wireAlpha: Float,
    onTap: () -> Unit
) {
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
                onClick = onTap
            )
            .padding(horizontal = 32.dp, vertical = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        // 1px Leica-precision MacBook Pro wireframe illustration
        MacBookWireframeIcon(
            alpha = wireAlpha,
            modifier = Modifier.size(width = 136.dp, height = 84.dp)
        )

        Spacer(modifier = Modifier.height(26.dp))

        Text(
            text = title,
            style = HybridTypography.DisplayTitle,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )

        Spacer(modifier = Modifier.height(14.dp))

        // Hairline telemetry pill
        Row(
            modifier = Modifier
                .clip(RoundedCornerShape(999.dp))
                .background(Color(0x0DFFFFFF))
                .border(1.dp, HybridColors.HairlineBorder, RoundedCornerShape(999.dp))
                .padding(horizontal = 14.dp, vertical = 7.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            Box(
                modifier = Modifier
                    .size(6.dp)
                    .clip(CircleShape)
                    .background(dotColor)
            )
            Text(
                text = statusText,
                style = HybridTypography.TelemetryMono.copy(color = HybridColors.PureWhite.copy(alpha = 0.86f))
            )
        }
    }
}

@Composable
private fun MacBookWireframeIcon(
    alpha: Float,
    modifier: Modifier = Modifier
) {
    Canvas(modifier = modifier) {
        val strokePx = 1.25.dp.toPx()
        val lineColor = HybridColors.PureWhite.copy(alpha = alpha)
        val innerColor = HybridColors.PureWhite.copy(alpha = alpha * 0.22f)

        val lidMarginX = size.width * 0.10f
        val lidWidth = size.width * 0.80f
        val lidHeight = size.height * 0.78f
        val lidCorner = 7.dp.toPx()

        // Outer display lid
        drawRoundRect(
            color = lineColor,
            topLeft = Offset(lidMarginX, 0f),
            size = Size(lidWidth, lidHeight),
            cornerRadius = CornerRadius(lidCorner, lidCorner),
            style = Stroke(width = strokePx)
        )

        // Subtle inner bezel frame
        val inset = 4.dp.toPx()
        drawRoundRect(
            color = innerColor,
            topLeft = Offset(lidMarginX + inset, inset),
            size = Size(lidWidth - inset * 2f, lidHeight - inset * 2f),
            cornerRadius = CornerRadius(3.dp.toPx(), 3.dp.toPx()),
            style = Stroke(width = strokePx * 0.75f)
        )

        // Unibody aluminum base deck
        val baseY = lidHeight + 4.dp.toPx()
        val baseHeight = 5.5.dp.toPx()
        val basePath = Path().apply {
            moveTo(0f, baseY)
            lineTo(size.width, baseY)
            lineTo(size.width - 5.dp.toPx(), baseY + baseHeight)
            lineTo(5.dp.toPx(), baseY + baseHeight)
            close()
        }
        drawPath(
            path = basePath,
            color = lineColor,
            style = Stroke(width = strokePx, cap = StrokeCap.Round, join = StrokeJoin.Round)
        )

        // Center thumb notch
        val notchW = size.width * 0.14f
        drawLine(
            color = lineColor.copy(alpha = alpha * 0.65f),
            start = Offset((size.width - notchW) / 2f, baseY + 2.dp.toPx()),
            end = Offset((size.width + notchW) / 2f, baseY + 2.dp.toPx()),
            strokeWidth = strokePx
        )
    }
}

@Composable
private fun HairlineCircleButton(
    onClick: () -> Unit,
    content: @Composable () -> Unit
) {
    Box(
        modifier = Modifier
            .size(38.dp)
            .clip(CircleShape)
            .background(Color(0x0DFFFFFF))
            .border(1.dp, HybridColors.HairlineBorder, CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center
    ) {
        content()
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ServerPairingBottomSheet(
    initialUrl: String,
    onDismiss: () -> Unit,
    onSave: (String, String) -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.84f).dp
    var urlText by remember(initialUrl) { mutableStateOf(initialUrl) }
    var keyText by remember { mutableStateOf("") }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = HybridColors.ObsidianDrawer,
        scrimColor = Color(0x99000000),
        dragHandle = {
            Box(
                modifier = Modifier
                    .padding(top = 12.dp, bottom = 6.dp)
                    .size(width = 36.dp, height = 3.5.dp)
                    .clip(CircleShape)
                    .background(HybridColors.HairlineStrong)
            )
        }
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .verticalScroll(rememberScrollState())
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 24.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            Text(
                text = "Connect Server",
                style = HybridTypography.DisplayTitle.copy(fontSize = 18.sp)
            )
            Text(
                text = "Leave blank for direct connections. Configure a relay for mobile data and updates.",
                style = HybridTypography.TileLabel.copy(fontSize = 12.sp)
            )

            OutlinedTextField(
                value = urlText,
                onValueChange = { urlText = it },
                label = { Text("Server URL", fontSize = 12.sp) },
                singleLine = true,
                modifier = Modifier.fillMaxWidth(),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = HybridColors.PureWhite,
                    unfocusedBorderColor = HybridColors.HairlineBorder,
                    focusedTextColor = HybridColors.PureWhite,
                    unfocusedTextColor = HybridColors.PureWhite
                )
            )

            OutlinedTextField(
                value = keyText,
                onValueChange = { keyText = it },
                label = { Text("API Key (leave blank to keep existing)", fontSize = 12.sp) },
                singleLine = true,
                visualTransformation = PasswordVisualTransformation(),
                modifier = Modifier.fillMaxWidth(),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = HybridColors.PureWhite,
                    unfocusedBorderColor = HybridColors.HairlineBorder,
                    focusedTextColor = HybridColors.PureWhite,
                    unfocusedTextColor = HybridColors.PureWhite
                )
            )

            Button(
                onClick = { onSave(urlText.trim(), keyText.trim()) },
                modifier = Modifier
                    .fillMaxWidth()
                    .height(46.dp),
                shape = RoundedCornerShape(12.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = HybridColors.PureWhite,
                    contentColor = HybridColors.PitchBlack
                )
            ) {
                Text("Save & Connect", fontWeight = FontWeight.SemiBold)
            }

            Spacer(modifier = Modifier.height(8.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun BindCodeBottomSheet(
    onDismiss: () -> Unit,
    onSubmitCode: (String) -> Unit,
    onOpenAdvanced: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.82f).dp
    var codeText by remember { mutableStateOf("") }
    val digits = codeText.filter { it.isDigit() }.take(6)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = HybridColors.ObsidianDrawer,
        scrimColor = Color(0x99000000),
        dragHandle = {
            Box(
                modifier = Modifier
                    .padding(top = 12.dp, bottom = 6.dp)
                    .size(width = 36.dp, height = 3.5.dp)
                    .clip(CircleShape)
                    .background(HybridColors.HairlineStrong)
            )
        }
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .verticalScroll(rememberScrollState())
                .navigationBarsPadding()
                .imePadding()
                .padding(horizontal = 24.dp, vertical = 12.dp),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            Text(
                text = "输入 6 位匹配码",
                style = HybridTypography.DisplayTitle.copy(fontSize = 18.sp)
            )
            Text(
                text = "在 Mac 打开 Visor 点击「连接手机 · 扫码」，输入显示的 6 位数字即可自动绑定，无需 API Key。",
                style = HybridTypography.TileLabel.copy(fontSize = 12.sp)
            )

            OutlinedTextField(
                value = digits,
                onValueChange = { input ->
                    val cleaned = input.filter { it.isDigit() }.take(6)
                    codeText = cleaned
                    if (cleaned.length == 6) {
                        onSubmitCode(cleaned)
                    }
                },
                label = { Text("6 位数字匹配码", fontSize = 12.sp) },
                placeholder = { Text("例如 849201", color = HybridColors.DimSlate) },
                singleLine = true,
                keyboardOptions = KeyboardOptions(
                    keyboardType = KeyboardType.Number,
                    imeAction = ImeAction.Done
                ),
                keyboardActions = KeyboardActions(
                    onDone = { if (digits.length == 6) onSubmitCode(digits) }
                ),
                modifier = Modifier.fillMaxWidth(),
                colors = OutlinedTextFieldDefaults.colors(
                    focusedBorderColor = HybridColors.PureWhite,
                    unfocusedBorderColor = HybridColors.HairlineBorder,
                    focusedTextColor = HybridColors.PureWhite,
                    unfocusedTextColor = HybridColors.PureWhite
                )
            )

            Button(
                onClick = { if (digits.length == 6) onSubmitCode(digits) },
                enabled = digits.length == 6,
                modifier = Modifier
                    .fillMaxWidth()
                    .height(46.dp),
                shape = RoundedCornerShape(12.dp),
                colors = ButtonDefaults.buttonColors(
                    containerColor = HybridColors.PureWhite,
                    contentColor = HybridColors.PitchBlack
                )
            ) {
                Text("绑定并连接", fontWeight = FontWeight.SemiBold)
            }

            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .clickable { onOpenAdvanced() }
                    .padding(vertical = 4.dp),
                contentAlignment = Alignment.Center
            ) {
                Text(
                    text = "高级：自定义服务器地址 / 手动 API Key",
                    style = HybridTypography.TileLabel.copy(color = HybridColors.MutedSilver)
                )
            }

            Spacer(modifier = Modifier.height(8.dp))
        }
    }
}
