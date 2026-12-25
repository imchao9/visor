package com.visor.app.ui.screens

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.PackageManager
import android.view.WindowManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CallEnd
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.MicOff
import androidx.compose.material.icons.filled.NotificationsActive
import androidx.compose.material.icons.filled.NotificationsOff
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.visor.app.data.LocalProjectDto
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.LivePhase
import com.visor.app.ui.VoiceLiveEngine
import com.visor.app.ui.components.VisorMarkdown
import com.visor.app.ui.components.MarkdownDensity
import com.visor.app.ui.components.ProjectPickerBottomSheet
import com.visor.app.ui.theme.VisorColors

private val LiveBg = Color(0xFF0B0C10)
private val LiveSurface = Color(0xFF151821)
private val LiveBorder = Color(0xFF272C3A)
private val LiveAmber = Color(0xFFF59E0B)
private val LiveEmerald = Color(0xFF10B981)

/**
 * Eyes-Free Hands-Free 「语音 Live」 Executive Mode:
 * - Auto-listens with adaptive VAD (no need to touch the screen or hold a button!)
 * - Speaks concise Chinese status briefings, task execution results, and proactive completion/approval alerts
 * - Tap the giant central orb anytime to interrupt (Barge-in) or finish speaking immediately
 */
@Composable
fun VoiceLiveScreen(
    state: VisorUiState,
    onClose: () -> Unit,
    onToggleAutoAnnounce: () -> Unit,
    onSelectProject: (LocalProjectDto?) -> Unit = {},
    onTranscribeAudio: (wavBytes: ByteArray, onText: (String) -> Unit, onError: (String) -> Unit) -> Unit,
    onSendLiveUtterance: (String) -> Unit,
    onConsumePendingSpeech: () -> Unit
) {
    val context = LocalContext.current
    val activity = remember(context) { context.findActivityLive() }
    val listState = rememberLazyListState()

    var phase by remember { mutableStateOf(LivePhase.IDLE) }
    var volume by remember { mutableFloatStateOf(0f) }
    var isMuted by remember { mutableStateOf(false) }
    var statusTip by remember { mutableStateOf("") }
    var showProjectPicker by remember { mutableStateOf(false) }

    val smoothVol by animateFloatAsState(
        targetValue = volume,
        animationSpec = tween(90),
        label = "liveVol"
    )

    val onlineNodes = remember(state.nodes) { state.nodes.filter { it.status != "offline" } }
    val allProjects = remember(state.nodes) {
        state.nodes.flatMap { it.projects }.distinctBy { it.path.ifBlank { it.id } }
    }
    val runningAgyNames = remember(onlineNodes) {
        onlineNodes.flatMap { it.localAgents }
            .filter { it.status == "running" }
            .map { ag -> ag.project.ifBlank { ag.title } }
            .filter { it.isNotBlank() }
            .distinct()
            .take(2)
    }
    val totalRunningAgents = remember(onlineNodes) { onlineNodes.sumOf { it.runningAgentCount } }

    val engine = remember(context) {
        VoiceLiveEngine(
            context = context,
            onPhaseChanged = { phase = it },
            onVolumeChanged = { volume = it },
            onUtteranceCaptured = { wavBytes ->
                statusTip = "正在识别语音…"
                onTranscribeAudio(
                    wavBytes,
                    { spoken ->
                        statusTip = ""
                        val clean = spoken.trim().trimEnd('。', '！', '？', '.', '!', '?')
                        if (clean.isNotBlank()) {
                            onSendLiveUtterance(clean)
                        } else {
                            // Empty/noise capture -> resume listening seamlessly
                            statusTip = ""
                        }
                    },
                    { err ->
                        statusTip = err
                    }
                )
            },
            onError = { err -> statusTip = err }
        )
    }

    // Keep screen awake during hands-free session
    DisposableEffect(Unit) {
        val win = activity?.window
        win?.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose {
            win?.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            engine.destroy()
        }
    }

    val startWithGreeting = remember(onlineNodes.size, totalRunningAgents, runningAgyNames, state.selectedProject) {
        {
            val greeting = buildString {
                if (onlineNodes.isEmpty()) {
                    append("语音 Live 已连接，目前没有在线电脑，你可以先记待办。")
                } else {
                    append("${onlineNodes.first().name}已连上。")
                    if (runningAgyNames.isNotEmpty()) {
                        append("Antigravity 正在跑 ${runningAgyNames.joinToString("和")}。")
                    } else if (totalRunningAgents > 0) {
                        append("本地正在运行 $totalRunningAgents 个任务。")
                    }
                    state.selectedProject?.let { p ->
                        append("当前锁定在 ${p.name} 项目。")
                    }
                    append("想了解哪个项目进展，或者派什么活，直接说。")
                }
            }
            engine.startSession(welcomeSpeech = greeting)
        }
    }

    val permLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) {
            startWithGreeting()
        } else {
            statusTip = "需要麦克风权限才能进入语音 Live"
        }
    }

    // Auto-start hands-free session immediately on entry
    LaunchedEffect(Unit) {
        val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
        if (granted) {
            startWithGreeting()
        } else {
            permLauncher.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    // Play incoming AI reply or proactive task/approval announcement via TTS
    LaunchedEffect(state.livePendingSpeech) {
        val speech = state.livePendingSpeech ?: return@LaunchedEffect
        onConsumePendingSpeech()
        statusTip = ""
        engine.speak(speech.text)
    }

    // If thinking finished without pending speech (e.g., empty ASR or network error), resume listening
    LaunchedEffect(state.liveThinking, statusTip) {
        if (!state.liveThinking && phase == LivePhase.THINKING && state.livePendingSpeech == null) {
            kotlinx.coroutines.delay(450L)
            if (!state.liveThinking && phase == LivePhase.THINKING && state.livePendingSpeech == null) {
                engine.resumeListeningAfterTurn()
            }
        }
    }

    // Auto-scroll live transcript to newest turn
    LaunchedEffect(state.liveMessages.size) {
        if (state.liveMessages.isNotEmpty()) {
            listState.animateScrollToItem(state.liveMessages.lastIndex)
        }
    }

    val infinite = rememberInfiniteTransition(label = "orbPulse")
    val pulse by infinite.animateFloat(
        initialValue = 0.92f,
        targetValue = 1.08f,
        animationSpec = infiniteRepeatable(
            animation = tween(1400, easing = FastOutSlowInEasing),
            repeatMode = RepeatMode.Reverse
        ),
        label = "pulseVal"
    )

    val phaseHeadline = when (phase) {
        LivePhase.LISTENING -> "正在听你说…"
        LivePhase.USER_SPEAKING -> "听到你在说话，说完停顿即发送"
        LivePhase.THINKING -> statusTip.ifBlank { "正在思考与执行…" }
        LivePhase.AI_SPEAKING -> "正在向你汇报（点圆球可打断）"
        LivePhase.MUTED -> "已静音（点圆球恢复聆听）"
        LivePhase.IDLE -> statusTip.ifBlank { "正在连接语音 Live…" }
    }

    val orbPrimary = when (phase) {
        LivePhase.USER_SPEAKING -> VisorColors.Primary
        LivePhase.AI_SPEAKING -> Color(0xFFFF7A45)
        LivePhase.THINKING -> LiveAmber
        LivePhase.MUTED -> Color(0xFF475569)
        else -> Color(0xFFE85D2A)
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(LiveBg)
            .statusBarsPadding()
            .navigationBarsPadding()
            .padding(horizontal = 20.dp, vertical = 12.dp),
        horizontalAlignment = Alignment.CenterHorizontally
    ) {
        // 1. Minimal Executive Top Bar
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                modifier = Modifier.weight(1f)
            ) {
                Box(
                    modifier = Modifier
                        .size(9.dp)
                        .clip(CircleShape)
                        .background(if (onlineNodes.isNotEmpty()) LiveEmerald else Color(0xFF64748B))
                )
                Column {
                    Text("语音 Live", color = Color.White, fontSize = 16.sp, fontWeight = FontWeight.Bold)
                    Text(
                        if (onlineNodes.isEmpty()) "无在线电脑" else "${onlineNodes.first().name} 在线 · 免看屏对话办公",
                        color = Color.White.copy(alpha = 0.55f),
                        fontSize = 11.sp
                    )
                }
            }

            // Proactive Auto-Announce Toggle (speaks automatically when tasks finish or need approval)
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(if (state.voiceLiveAutoAnnounce) VisorColors.Primary.copy(alpha = 0.22f) else LiveSurface)
                    .border(
                        0.8.dp,
                        if (state.voiceLiveAutoAnnounce) VisorColors.Primary else LiveBorder,
                        RoundedCornerShape(999.dp)
                    )
                    .clickable(onClick = onToggleAutoAnnounce)
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                Icon(
                    imageVector = if (state.voiceLiveAutoAnnounce) Icons.Default.NotificationsActive else Icons.Default.NotificationsOff,
                    contentDescription = "主动汇报",
                    tint = if (state.voiceLiveAutoAnnounce) VisorColors.Primary else Color.White.copy(alpha = 0.55f),
                    modifier = Modifier.size(14.dp)
                )
                Text(
                    if (state.voiceLiveAutoAnnounce) "主动汇报" else "仅问询",
                    color = if (state.voiceLiveAutoAnnounce) Color.White else Color.White.copy(alpha = 0.6f),
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium
                )
            }

            Spacer(Modifier.width(6.dp))
            IconButton(
                onClick = {
                    engine.stopSession()
                    onClose()
                },
                modifier = Modifier.size(34.dp)
            ) {
                Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White.copy(alpha = 0.75f))
            }
        }

        Spacer(Modifier.height(10.dp))

        // Active Project Context Pill inside Live (tap to pick or say "切到 XX 项目")
        if (allProjects.isNotEmpty() || state.selectedProject != null) {
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(if (state.selectedProject != null) VisorColors.Primary.copy(alpha = 0.2f) else LiveSurface)
                    .border(
                        0.8.dp,
                        if (state.selectedProject != null) VisorColors.Primary else LiveBorder,
                        RoundedCornerShape(999.dp)
                    )
                    .clickable { showProjectPicker = true }
                    .padding(horizontal = 12.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(5.dp)
            ) {
                Icon(
                    imageVector = Icons.Default.Folder,
                    contentDescription = "项目",
                    tint = if (state.selectedProject != null) VisorColors.Primary else Color.White.copy(alpha = 0.7f),
                    modifier = Modifier.size(14.dp)
                )
                Text(
                    text = state.selectedProject?.let { "当前项目：${it.name}" } ?: "全部项目（点此或口头切换）",
                    color = Color.White.copy(alpha = 0.9f),
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium
                )
                Icon(
                    imageVector = Icons.Default.KeyboardArrowDown,
                    contentDescription = null,
                    tint = Color.White.copy(alpha = 0.6f),
                    modifier = Modifier.size(15.dp)
                )
            }
            Spacer(Modifier.height(6.dp))
        }

        // 2. Giant Eyes-Free Reactive Soundwave Orb (tap anywhere to interrupt / force-send / unmute!)
        Box(
            modifier = Modifier
                .size(216.dp)
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null
                ) {
                    when (phase) {
                        LivePhase.AI_SPEAKING -> engine.interruptAndListen()
                        LivePhase.USER_SPEAKING -> engine.forceFinishUtterance()
                        LivePhase.MUTED -> {
                            isMuted = false
                            engine.setMuted(false)
                        }
                        else -> engine.interruptAndListen()
                    }
                },
            contentAlignment = Alignment.Center
        ) {
            Canvas(modifier = Modifier.fillMaxSize()) {
                val center = Offset(size.width / 2f, size.height / 2f)
                val baseR = size.minDimension * 0.28f
                val reactiveBoost = when (phase) {
                    LivePhase.USER_SPEAKING -> smoothVol * 42f
                    LivePhase.LISTENING -> smoothVol * 20f
                    LivePhase.AI_SPEAKING -> (pulse - 0.92f) * 140f
                    LivePhase.THINKING -> (pulse - 0.92f) * 90f
                    else -> 0f
                }

                // Outer soft ambient aura
                drawCircle(
                    brush = Brush.radialGradient(
                        colors = listOf(orbPrimary.copy(alpha = 0.36f), Color.Transparent),
                        center = center,
                        radius = baseR * 1.9f + reactiveBoost
                    ),
                    radius = baseR * 1.9f + reactiveBoost,
                    center = center
                )
                // Mid breathing acoustic ring
                drawCircle(
                    color = orbPrimary.copy(alpha = 0.22f),
                    radius = baseR * 1.32f * pulse + reactiveBoost * 0.6f,
                    center = center
                )
                // Core luminous orb
                drawCircle(
                    brush = Brush.radialGradient(
                        colors = listOf(Color(0xFFFFB26B), orbPrimary, Color(0xFFB93815)),
                        center = Offset(center.x - baseR * 0.25f, center.y - baseR * 0.25f),
                        radius = baseR * 1.25f
                    ),
                    radius = baseR + reactiveBoost * 0.28f,
                    center = center
                )
            }

            Icon(
                imageVector = when (phase) {
                    LivePhase.AI_SPEAKING -> Icons.Default.GraphicEq
                    LivePhase.MUTED -> Icons.Default.MicOff
                    LivePhase.USER_SPEAKING -> Icons.Default.Mic
                    else -> Icons.Default.GraphicEq
                },
                contentDescription = null,
                tint = Color.White,
                modifier = Modifier.size(38.dp)
            )
        }

        Spacer(Modifier.height(6.dp))
        Text(
            text = phaseHeadline,
            color = Color.White.copy(alpha = 0.92f),
            fontSize = 15.sp,
            fontWeight = FontWeight.SemiBold,
            textAlign = TextAlign.Center
        )
        if (statusTip.isNotBlank() && phase != LivePhase.THINKING) {
            Spacer(Modifier.height(4.dp))
            Text(statusTip, color = LiveAmber, fontSize = 12.sp, textAlign = TextAlign.Center)
        }

        Spacer(Modifier.height(14.dp))

        // 3. Subtle Live Transcript (for glancing anytime without breaking eyes-free flow)
        LazyColumn(
            state = listState,
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .clip(RoundedCornerShape(18.dp))
                .background(LiveSurface.copy(alpha = 0.65f))
                .border(0.6.dp, LiveBorder, RoundedCornerShape(18.dp))
                .padding(horizontal = 14.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
            contentPadding = PaddingValues(vertical = 4.dp)
        ) {
            if (state.liveMessages.isEmpty()) {
                item {
                    Column(
                        modifier = Modifier.fillMaxWidth().padding(vertical = 18.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        Text(
                            "直接开口说话即可，不用按任何按钮",
                            color = Color.White.copy(alpha = 0.72f),
                            fontSize = 13.5.sp,
                            fontWeight = FontWeight.Medium
                        )
                        Text(
                            "试试说：「汇报一下进度」「电脑在跑哪些任务」「有什么待办」「记个待办明早10点评审」「让主力Mac打开微信」「反馈问题：xxx」",
                            color = Color.White.copy(alpha = 0.42f),
                            fontSize = 12.sp,
                            lineHeight = 18.sp,
                            textAlign = TextAlign.Center
                        )
                    }
                }
            } else {
                items(state.liveMessages, key = { it.id }) { msg ->
                    val isUser = msg.role == "user"
                    Column(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalAlignment = if (isUser) Alignment.End else Alignment.Start
                    ) {
                        Text(
                            text = if (isUser) "你" else if (msg.isProactive) "灵镜 · 主动汇报" else "灵镜",
                            color = if (msg.isProactive) LiveAmber else Color.White.copy(alpha = 0.45f),
                            fontSize = 10.5.sp,
                            modifier = Modifier.padding(horizontal = 4.dp, vertical = 2.dp)
                        )
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(14.dp))
                                .background(
                                    when {
                                        isUser -> VisorColors.Primary.copy(alpha = 0.88f)
                                        msg.isProactive -> Color(0xFF2B2214)
                                        else -> Color(0xFF202430)
                                    }
                                )
                                .padding(horizontal = 12.dp, vertical = 9.dp)
                        ) {
                            if (isUser) {
                                Text(
                                    text = msg.text,
                                    color = Color.White,
                                    fontSize = 13.5.sp,
                                    lineHeight = 19.sp
                                )
                            } else {
                                VisorMarkdown(
                                    markdown = msg.text,
                                    density = MarkdownDensity.COMPACT,
                                    onDarkSurface = true
                                )
                            }
                        }
                    }
                }
            }
        }

        Spacer(Modifier.height(10.dp))

        // 4. Optional Quick-Prompt Chips (for silent environments or 1-tap briefings)
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState()),
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            listOf(
                "Antigravity进展" to "Antigravity 现在正在跑什么任务？各自做到哪一步了？",
                "项目列表" to "我电脑上最近活跃的项目有哪些？",
                "整体汇报" to "给我自然汇报一下现在电脑和任务的整体情况",
                "我的待办" to "我还有哪些待办事项？",
                "批准审批" to "批准执行"
            ).forEach { (label, cmd) ->
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(LiveSurface)
                        .border(0.8.dp, LiveBorder, RoundedCornerShape(999.dp))
                        .clickable {
                            engine.setThinking()
                            onSendLiveUtterance(cmd)
                        }
                        .padding(horizontal = 12.dp, vertical = 7.dp)
                ) {
                    Text(label, color = Color.White.copy(alpha = 0.82f), fontSize = 12.sp)
                }
            }
        }

        Spacer(Modifier.height(14.dp))

        // 5. Bottom 3 Giant Blind-Friendly Controls (Mute | Interrupt/Talk | Hang Up)
        Row(
            modifier = Modifier.fillMaxWidth().padding(bottom = 8.dp),
            horizontalArrangement = Arrangement.SpaceEvenly,
            verticalAlignment = Alignment.CenterVertically
        ) {
            // Mute / Unmute
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(5.dp)) {
                Box(
                    modifier = Modifier
                        .size(58.dp)
                        .clip(CircleShape)
                        .background(if (isMuted) Color.White else LiveSurface)
                        .border(1.dp, LiveBorder, CircleShape)
                        .clickable {
                            isMuted = !isMuted
                            engine.setMuted(isMuted)
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = if (isMuted) Icons.Default.MicOff else Icons.Default.Mic,
                        contentDescription = if (isMuted) "取消静音" else "静音",
                        tint = if (isMuted) Color.Black else Color.White,
                        modifier = Modifier.size(24.dp)
                    )
                }
                Text(if (isMuted) "已静音" else "静音", color = Color.White.copy(alpha = 0.65f), fontSize = 11.sp)
            }

            // Center Primary Action: Interrupt AI or Force-Send Speech
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(5.dp)) {
                Box(
                    modifier = Modifier
                        .size(68.dp)
                        .clip(CircleShape)
                        .background(
                            when (phase) {
                                LivePhase.AI_SPEAKING -> LiveAmber
                                LivePhase.USER_SPEAKING -> VisorColors.Primary
                                else -> Color(0xFF232836)
                            }
                        )
                        .border(1.4.dp, Color.White.copy(alpha = 0.22f), CircleShape)
                        .clickable {
                            when (phase) {
                                LivePhase.AI_SPEAKING -> engine.interruptAndListen()
                                LivePhase.USER_SPEAKING -> engine.forceFinishUtterance()
                                LivePhase.MUTED -> {
                                    isMuted = false
                                    engine.setMuted(false)
                                }
                                else -> engine.interruptAndListen()
                            }
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = when (phase) {
                            LivePhase.AI_SPEAKING -> Icons.Default.Stop
                            else -> Icons.Default.GraphicEq
                        },
                        contentDescription = "说话或打断",
                        tint = Color.White,
                        modifier = Modifier.size(28.dp)
                    )
                }
                Text(
                    when (phase) {
                        LivePhase.AI_SPEAKING -> "点此打断"
                        LivePhase.USER_SPEAKING -> "立即发送"
                        else -> "开口即说"
                    },
                    color = Color.White.copy(alpha = 0.85f),
                    fontSize = 11.5.sp,
                    fontWeight = FontWeight.Medium
                )
            }

            // End Live Session
            Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(5.dp)) {
                Box(
                    modifier = Modifier
                        .size(58.dp)
                        .clip(CircleShape)
                        .background(Color(0xFFEF4444))
                        .clickable {
                            engine.stopSession()
                            onClose()
                        },
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = Icons.Default.CallEnd,
                        contentDescription = "退出语音 Live",
                        tint = Color.White,
                        modifier = Modifier.size(24.dp)
                    )
                }
                Text("结束", color = Color.White.copy(alpha = 0.65f), fontSize = 11.sp)
            }
        }
    }

    if (showProjectPicker) {
        ProjectPickerBottomSheet(
            projects = allProjects,
            selectedProject = state.selectedProject,
            onSelect = { proj -> onSelectProject(proj) },
            onDismiss = { showProjectPicker = false }
        )
    }
}

private tailrec fun Context.findActivityLive(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivityLive()
    else -> null
}
