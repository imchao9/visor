package com.visor.app.ui.screens

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.AutoAwesome
import androidx.compose.material.icons.filled.BugReport
import androidx.compose.material.icons.filled.Cloud
import androidx.compose.material.icons.filled.Devices
import androidx.compose.material.icons.filled.Image
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Notifications
import androidx.compose.material.icons.filled.PhoneAndroid
import androidx.compose.material.icons.filled.Public
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.filled.SystemUpdate
import androidx.compose.material.icons.filled.TouchApp
import androidx.compose.material.icons.filled.Videocam
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.visor.app.data.BrainSettingsDto
import com.visor.app.data.DiagLogger
import com.visor.app.data.RemoteGestureConfig
import com.visor.app.data.ScreenshotPolicyConfigDto
import com.visor.app.data.ScreenshotPolicyRuleDto
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.VoiceController
import com.visor.app.ui.components.RemoteGestureInsightsSheet
import com.visor.app.ui.components.ScreenshotPolicyUiHelper
import com.visor.app.ui.theme.VisorColors

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun MeScreen(
    state: VisorUiState,
    onSaveConnection: (url: String, apiKey: String, socks5: String) -> Unit,
    onTestHealth: () -> Unit,
    onGeneratePairCode: () -> Unit,
    onSaveBrainSettings: (BrainSettingsDto) -> Unit,
    onSaveScreenshotPolicy: (ScreenshotPolicyConfigDto) -> Unit = {},
    onToggleBlockerNotifications: (Boolean) -> Unit = {},
    onCheckUpdate: () -> Unit,
    onInstallUpdate: () -> Unit,
    onUploadDiag: (note: String) -> Unit = {},
    onToggleShakeToReport: (Boolean) -> Unit = {},
    onStartReportMode: () -> Unit = {},
    onFinishReportMode: () -> Unit = {},
    onTranscribeAudio: (wavBytes: ByteArray, onText: (String) -> Unit, onError: (String) -> Unit) -> Unit = { _, _, _ -> },
    onUpdateGestureConfig: (RemoteGestureConfig) -> Unit = {},
    onRefreshUsageSummary: () -> Unit = {}
) {
    val context = LocalContext.current
    val clipboard = LocalClipboardManager.current

    var urlInput by remember(state.serverUrl) { mutableStateOf(state.serverUrl) }
    var apiKeyInput by remember(state.apiKey) { mutableStateOf(state.apiKey) }
    var socks5Input by remember(state.socks5Proxy) { mutableStateOf(state.socks5Proxy) }
    var diagNoteInput by remember { mutableStateOf("") }
    var voiceReporting by remember { mutableStateOf(false) }
    var voiceReportStatus by remember { mutableStateOf("") }

    var llmBaseUrl by remember(state.brainSettings.baseUrl) { mutableStateOf(state.brainSettings.baseUrl) }
    var llmApiKey by remember { mutableStateOf("") }
    var llmModel by remember(state.brainSettings.model) { mutableStateOf(state.brainSettings.model) }
    var llmVisionModel by remember(state.brainSettings.visionModel) { mutableStateOf(state.brainSettings.visionModel) }
    var llmVisionProvider by remember(state.brainSettings.visionProvider) {
        mutableStateOf(state.brainSettings.visionProvider.ifBlank { "auto" })
    }
    var llmVisionBaseUrl by remember(state.brainSettings.visionBaseUrl) { mutableStateOf(state.brainSettings.visionBaseUrl) }
    var llmVisionApiKey by remember { mutableStateOf("") }
    var llmVisionMaxSteps by remember(state.brainSettings.visionMaxSteps) {
        mutableStateOf(state.brainSettings.visionMaxSteps.coerceIn(1, 30))
    }
    var editingPolicy by remember(state.screenshotPolicy) {
        mutableStateOf(
            if (state.screenshotPolicy.rules.isEmpty()) ScreenshotPolicyUiHelper.defaultConfig()
            else state.screenshotPolicy
        )
    }

    // iOS Settings progressive disclosure sheets (0 exposed inputs on landing!)
    var activeSheet by remember { mutableStateOf<String?>(null) } // feedback | pair | connection | ai | proxy
    var showGestureSheet by remember { mutableStateOf(false) }

    val diagVoice = remember(context) {
        VoiceController(
            context = context,
            onListeningChanged = { voiceReporting = it },
            onVolumeChanged = {},
            onAudioCaptured = { wav ->
                voiceReportStatus = "正在识别并自动上报…"
                onTranscribeAudio(
                    wav,
                    { text ->
                        voiceReportStatus = ""
                        val clean = text.trim()
                        if (clean.isNotBlank()) {
                            diagNoteInput = clean
                            onUploadDiag(clean)
                            activeSheet = null
                        } else {
                            voiceReportStatus = "没听清，请再说一次"
                        }
                    },
                    { err -> voiceReportStatus = err }
                )
            },
            onError = { err -> voiceReportStatus = err }
        )
    }
    DisposableEffect(diagVoice) {
        onDispose { diagVoice.destroy() }
    }
    val audioPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) diagVoice.startListening()
        else voiceReportStatus = "需要麦克风权限才能语音报问题"
    }
    val toggleVoiceReport = {
        if (voiceReporting) {
            diagVoice.stopAndFinish()
        } else {
            voiceReportStatus = ""
            val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
            if (granted) diagVoice.startListening()
            else audioPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
        }
    }

    val hostSummary = remember(state.serverUrl) {
        state.serverUrl
            .removePrefix("https://")
            .removePrefix("http://")
            .substringBefore("/")
            .ifBlank { "未配置" }
    }

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(VisorColors.CanvasBg)
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 20.dp, vertical = 14.dp),
        verticalArrangement = Arrangement.spacedBy(18.dp)
    ) {
        // Apple Large Title
        Text(
            text = "我的",
            fontSize = 28.sp,
            fontWeight = FontWeight.Bold,
            letterSpacing = (-0.4).sp,
            color = VisorColors.TextPrimary
        )

        // Hero Identity & Version Card (iOS Apple ID style header card)
        VisorCard(modifier = Modifier.fillMaxWidth()) {
            Column(
                modifier = Modifier.padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                val upd = state.availableUpdate
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    VisorOrb(size = 46.dp)
                    Spacer(Modifier.width(14.dp))
                    Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        Text(
                            text = "灵镜 · Visor",
                            fontSize = 17.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.TextPrimary
                        )
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(6.5.dp)
                                    .clip(CircleShape)
                                    .background(if (state.wsConnected) VisorColors.Emerald else VisorColors.Offline)
                            )
                            val versionDisplay = "v${state.appVersionName} · 第${state.appVersionCode}版"
                            Text(
                                text = if (state.wsConnected) "已连接 · ${state.nodes.size} 台设备 · $versionDisplay"
                                else "未连接 · $versionDisplay",
                                fontSize = 12.5.sp,
                                color = VisorColors.TextSecondary
                            )
                        }
                    }
                    if (upd != null) {
                        Spacer(Modifier.width(8.dp))
                        Button(
                            onClick = onInstallUpdate,
                            enabled = !state.downloadingUpdate,
                            contentPadding = PaddingValues(horizontal = 13.dp, vertical = 4.dp),
                            modifier = Modifier.height(32.dp),
                            shape = RoundedCornerShape(999.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) {
                            Text(
                                text = if (state.downloadingUpdate) "${state.downloadProgress}%" else "更新 v${upd.versionName} (#${upd.versionCode})",
                                fontSize = 12.sp,
                                fontWeight = FontWeight.SemiBold
                            )
                        }
                    }
                }
                if (upd != null && upd.notes.isNotBlank()) {
                    Text(
                        text = upd.notes,
                        fontSize = 12.sp,
                        lineHeight = 17.sp,
                        color = VisorColors.TextSecondary
                    )
                }
                if (state.downloadingUpdate) {
                    LinearProgressIndicator(
                        progress = { state.downloadProgress / 100f },
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(4.dp)
                            .clip(RoundedCornerShape(999.dp)),
                        color = VisorColors.Primary,
                        trackColor = VisorColors.PrimarySoft
                    )
                }
            }
        }

        // Section 1: Diagnostics & Feedback
        val recSec = state.reportModeSeconds
        val recTimer = String.format("%02d:%02d", recSec / 60, recSec % 60)
        InsetGroupedSection(
            title = "问题排查与反馈",
            footer = "已记录最近 ${DiagLogger.count()} 条操作轨迹（闪退自动上报，不含密码与文本）"
        ) {
            SettingsToggleRow(
                icon = Icons.Default.Videocam,
                iconTint = if (state.reportModeRecording) Color(0xFFEF4444) else VisorColors.Primary,
                iconBg = if (state.reportModeRecording) Color(0x1FEF4444) else VisorColors.PrimarySoft,
                title = if (state.reportModeRecording) "问题上报模式 · 录屏中 $recTimer" else "问题上报模式",
                subtitle = "开启即自动录屏，复现后点顶部悬浮条直接上传",
                checked = state.reportModeRecording,
                enabled = !state.reportModeFinalizing && !state.uploadingDiag,
                checkedTrackColor = Color(0xFFEF4444),
                onCheckedChange = { on -> if (on) onStartReportMode() else onFinishReportMode() }
            )
            if (state.reportModeRecording) {
                Box(modifier = Modifier.padding(start = 14.dp, end = 14.dp, bottom = 12.dp)) {
                    Button(
                        onClick = onFinishReportMode,
                        enabled = !state.reportModeFinalizing,
                        modifier = Modifier
                            .fillMaxWidth()
                            .height(38.dp),
                        shape = RoundedCornerShape(12.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = Color(0xFFEF4444))
                    ) {
                        Text(
                            text = if (state.reportModeFinalizing) "正在生成录屏视频…" else "结束录屏并打包上传 ($recTimer)",
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = Color.White
                        )
                    }
                }
            }
            InsetSettingsDivider()
            SettingsToggleRow(
                icon = Icons.Default.PhoneAndroid,
                iconTint = VisorColors.Amber,
                iconBg = VisorColors.AmberSoft,
                title = "摇一摇原地反馈",
                subtitle = "连续来回摇动弹出顶部确认条，点选后再上报（防误触）",
                checked = state.shakeToReport,
                onCheckedChange = onToggleShakeToReport
            )
            InsetSettingsDivider()
            SettingsNavRow(
                icon = Icons.Default.BugReport,
                iconTint = VisorColors.Primary,
                iconBg = VisorColors.PrimarySoft,
                title = "快速反馈问题",
                value = if (state.uploadingDiag) "上报中…" else "语音 / 文字",
                onClick = { activeSheet = "feedback" }
            )
        }

        // Section 2: Devices & Connection
        InsetGroupedSection(title = "设备与连接") {
            SettingsNavRow(
                icon = Icons.Default.Devices,
                iconTint = VisorColors.InkButtonFg,
                iconBg = VisorColors.InkButtonBg,
                title = "添加 Mac 节点",
                value = state.pairCode?.code ?: "配对码",
                valueColor = if (state.pairCode != null) VisorColors.Primary else VisorColors.TextSecondary,
                onClick = { activeSheet = "pair" }
            )
            InsetSettingsDivider()
            SettingsNavRow(
                icon = Icons.Default.Cloud,
                iconTint = if (state.wsConnected) VisorColors.Emerald else VisorColors.TextSecondary,
                iconBg = if (state.wsConnected) VisorColors.EmeraldSoft else VisorColors.SurfaceMuted,
                title = "服务连接",
                value = hostSummary,
                valueColor = if (state.wsConnected) VisorColors.Emerald else VisorColors.TextSecondary,
                onClick = { activeSheet = "connection" }
            )
        }

        // Section 3: Advanced & Updates
        InsetGroupedSection(title = "高级") {
            SettingsToggleRow(
                icon = Icons.Default.Notifications,
                iconTint = VisorColors.Primary,
                iconBg = VisorColors.PrimarySoft,
                title = "阻塞提醒通知",
                subtitle = "任务阻塞时触发本机通知（同一项最多每 ${state.notificationSettings.cooldownMinutes} 分钟一次）",
                checked = state.notificationSettings.enabled,
                onCheckedChange = onToggleBlockerNotifications
            )
            InsetSettingsDivider()
            SettingsNavRow(
                icon = Icons.Default.AutoAwesome,
                iconTint = VisorColors.Primary,
                iconBg = VisorColors.PrimarySoft,
                title = "主控 AI 与 Computer Use",
                value = if (state.brainSettings.hasVisionApiKey || state.brainSettings.visionBaseUrl.isNotBlank())
                    state.brainSettings.visionModel.ifBlank { "独立视觉" }
                else
                    state.brainSettings.model.ifBlank { "默认" },
                onClick = { activeSheet = "ai" }
            )
            InsetSettingsDivider()
            SettingsNavRow(
                icon = Icons.Default.TouchApp,
                iconTint = if (state.remoteGestureConfig.gesturesEnabled) VisorColors.Primary else VisorColors.TextSecondary,
                iconBg = if (state.remoteGestureConfig.gesturesEnabled) VisorColors.PrimarySoft else VisorColors.SurfaceMuted,
                title = "远控手势与高频分析",
                value = if (state.remoteGestureConfig.gesturesEnabled) "已开启" else "已关闭",
                valueColor = if (state.remoteGestureConfig.gesturesEnabled) VisorColors.Primary else VisorColors.TextSecondary,
                onClick = { showGestureSheet = true }
            )
            InsetSettingsDivider()
            SettingsNavRow(
                icon = Icons.Default.Image,
                iconTint = VisorColors.Primary,
                iconBg = VisorColors.PrimarySoft,
                title = "截图回传策略",
                value = "分级 v${state.screenshotPolicy.version}",
                onClick = {
                    editingPolicy = if (state.screenshotPolicy.rules.isEmpty()) {
                        ScreenshotPolicyUiHelper.defaultConfig()
                    } else state.screenshotPolicy
                    activeSheet = "screenshot_policy"
                }
            )
            InsetSettingsDivider()
            SettingsNavRow(
                icon = Icons.Default.Public,
                iconTint = VisorColors.TextSecondary,
                iconBg = VisorColors.SurfaceMuted,
                title = "网络代理",
                value = state.socks5Proxy.ifBlank { "未启用" },
                onClick = { activeSheet = "proxy" }
            )
            InsetSettingsDivider()
            SettingsNavRow(
                icon = Icons.Default.SystemUpdate,
                iconTint = VisorColors.Emerald,
                iconBg = VisorColors.EmeraldSoft,
                title = "检查更新",
                value = when {
                    state.checkingUpdate -> "检查中…"
                    state.availableUpdate != null -> "新版本 v${state.availableUpdate.versionName} · 第${state.availableUpdate.versionCode}版"
                    else -> "v${state.appVersionName} · 第${state.appVersionCode}版"
                },
                valueColor = if (state.availableUpdate != null) VisorColors.Primary else VisorColors.TextSecondary,
                showChevron = false,
                onClick = {
                    if (state.availableUpdate != null) onInstallUpdate() else onCheckUpdate()
                }
            )
        }

        Spacer(Modifier.height(24.dp))
    }

    // === Progressive-Disclosure iOS Settings Sheets ===

    if (activeSheet != null) {
        val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
        val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.84f).dp
        ModalBottomSheet(
            onDismissRequest = { activeSheet = null },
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
                    .padding(horizontal = 20.dp, vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp)
            ) {
                when (activeSheet) {
                    "feedback" -> {
                        Text("快速反馈问题", fontSize = 18.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
                        Text(
                            "会自动附带最近 ${DiagLogger.count()} 条操作轨迹与运行状态，便于快速定位问题。",
                            fontSize = 12.5.sp,
                            color = VisorColors.TextSecondary
                        )
                        Button(
                            onClick = toggleVoiceReport,
                            enabled = !state.uploadingDiag,
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(46.dp),
                            shape = RoundedCornerShape(14.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = if (voiceReporting) Color(0xFFEF4444) else VisorColors.Primary
                            )
                        ) {
                            Icon(
                                imageVector = if (voiceReporting) Icons.Default.Stop else Icons.Default.Mic,
                                contentDescription = null,
                                modifier = Modifier.size(18.dp)
                            )
                            Spacer(Modifier.width(6.dp))
                            Text(
                                text = when {
                                    voiceReporting -> "正在听你说问题…说完点此上报"
                                    state.uploadingDiag -> "正在上报…"
                                    else -> "按一下，直接语音报问题"
                                },
                                fontSize = 14.sp,
                                fontWeight = FontWeight.SemiBold
                            )
                        }
                        if (voiceReportStatus.isNotBlank()) {
                            Text(voiceReportStatus, fontSize = 12.sp, color = VisorColors.Primary)
                        }
                        OutlinedTextField(
                            value = diagNoteInput,
                            onValueChange = { diagNoteInput = it },
                            label = { Text("或文字简述问题") },
                            modifier = Modifier.fillMaxWidth(),
                            minLines = 2,
                            maxLines = 4,
                            shape = RoundedCornerShape(14.dp)
                        )
                        Button(
                            onClick = {
                                onUploadDiag(diagNoteInput)
                                diagNoteInput = ""
                                activeSheet = null
                            },
                            enabled = !state.uploadingDiag,
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(44.dp),
                            shape = RoundedCornerShape(14.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = VisorColors.InkButtonBg,
                                contentColor = VisorColors.InkButtonFg
                            )
                        ) {
                            Text("立即上报诊断包", fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }

                    "pair" -> {
                        Text("添加 Mac 节点", fontSize = 18.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
                        Text(
                            "生成 6 位配对码后，在你的 Mac 上粘贴配对命令即可上线。",
                            fontSize = 12.5.sp,
                            color = VisorColors.TextSecondary
                        )
                        Button(
                            onClick = onGeneratePairCode,
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(46.dp),
                            shape = RoundedCornerShape(14.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = VisorColors.InkButtonBg,
                                contentColor = VisorColors.InkButtonFg
                            )
                        ) {
                            Text("生成 6 位配对码", fontSize = 14.5.sp, fontWeight = FontWeight.SemiBold)
                        }
                        state.pairCode?.let { pc ->
                            val pairCmd = "./visor-daemon --server ${state.serverUrl} --pair ${pc.code} --name 小A"
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(14.dp))
                                    .background(VisorColors.PrimarySoft)
                                    .border(0.7.dp, VisorColors.Primary.copy(alpha = 0.25f), RoundedCornerShape(14.dp))
                                    .padding(horizontal = 16.dp, vertical = 12.dp),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(
                                    text = pc.code,
                                    fontSize = 28.sp,
                                    fontWeight = FontWeight.Bold,
                                    letterSpacing = 6.sp,
                                    color = VisorColors.Primary,
                                    modifier = Modifier.weight(1f)
                                )
                                TextButton(onClick = { clipboard.setText(AnnotatedString(pairCmd)) }) {
                                    Text("复制命令", fontSize = 13.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.Primary)
                                }
                            }
                        }
                    }

                    "connection" -> {
                        Text("服务连接", fontSize = 18.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
                        OutlinedTextField(
                            value = urlInput,
                            onValueChange = { urlInput = it },
                            label = { Text("服务器地址") },
                            placeholder = { Text("https://relay.example.com") },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            shape = RoundedCornerShape(14.dp)
                        )
                        OutlinedTextField(
                            value = apiKeyInput,
                            onValueChange = { apiKeyInput = it },
                            label = { Text("访问密钥") },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            shape = RoundedCornerShape(14.dp)
                        )
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                            Button(
                                onClick = {
                                    onSaveConnection(urlInput, apiKeyInput, socks5Input)
                                    activeSheet = null
                                },
                                modifier = Modifier
                                    .weight(1f)
                                    .height(44.dp),
                                shape = RoundedCornerShape(14.dp),
                                colors = ButtonDefaults.buttonColors(
                                    containerColor = VisorColors.InkButtonBg,
                                    contentColor = VisorColors.InkButtonFg
                                )
                            ) { Text("保存", fontWeight = FontWeight.SemiBold) }
                            OutlinedButton(
                                onClick = onTestHealth,
                                modifier = Modifier
                                    .weight(1f)
                                    .height(44.dp),
                                shape = RoundedCornerShape(14.dp)
                            ) { Text("测试连通") }
                        }
                    }

                    "ai" -> {
                        Text("主控 AI 与 Computer Use", fontSize = 18.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
                        Text(
                            "文本主控规划模型",
                            fontSize = 12.5.sp,
                            fontWeight = FontWeight.SemiBold,
                            color = VisorColors.TextSecondary
                        )
                        OutlinedTextField(
                            value = llmBaseUrl,
                            onValueChange = { llmBaseUrl = it },
                            label = { Text("主控 API Base URL") },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            shape = RoundedCornerShape(14.dp)
                        )
                        OutlinedTextField(
                            value = llmApiKey,
                            onValueChange = { llmApiKey = it },
                            label = { Text(if (state.brainSettings.hasApiKey) "主控 API Key（已配置，留空保持不变）" else "主控 API Key") },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            shape = RoundedCornerShape(14.dp)
                        )
                        OutlinedTextField(
                            value = llmModel,
                            onValueChange = { llmModel = it },
                            label = { Text("规划模型（如 deepseek-chat）") },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            shape = RoundedCornerShape(14.dp)
                        )

                        // Dedicated Computer Use Vision Model Section (Gemini First)
                        Column(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(16.dp))
                                .background(VisorColors.SurfaceMuted)
                                .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(16.dp))
                                .padding(14.dp),
                            verticalArrangement = Arrangement.spacedBy(10.dp)
                        ) {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.SpaceBetween
                            ) {
                                Text(
                                    "Computer Use 独立视觉模型",
                                    fontSize = 13.5.sp,
                                    fontWeight = FontWeight.SemiBold,
                                    color = VisorColors.TextPrimary
                                )
                                val dedicated = state.brainSettings.hasVisionApiKey || state.brainSettings.visionBaseUrl.isNotBlank()
                                Text(
                                    text = if (dedicated) "已独立配置" else "复用主控",
                                    fontSize = 11.sp,
                                    fontWeight = FontWeight.Medium,
                                    color = if (dedicated) VisorColors.Emerald else VisorColors.TextMuted,
                                    modifier = Modifier
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(if (dedicated) VisorColors.EmeraldSoft else VisorColors.CardBg)
                                        .padding(horizontal = 8.dp, vertical = 2.dp)
                                )
                            }
                            Text(
                                "优先支持 Gemini 原生桌面 Computer Use（自带意图说明与安全确认），配置后不影响 DeepSeek 文本主控。",
                                fontSize = 11.5.sp,
                                color = VisorColors.TextSecondary,
                                lineHeight = 16.sp
                            )
                            // One-tap Gemini Presets
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(6.dp)
                            ) {
                                listOf(
                                    Triple("⚡ Gemini 4 Hydrogen", "gemini_cu", "gemini-4-hydrogen"),
                                    Triple("Gemini 3.8 Flash", "gemini_cu", "gemini-3.8-flash"),
                                    Triple("Gemini 2.5 Flash", "gemini", "gemini-2.5-flash")
                                ).forEach { (label, prov, mdl) ->
                                    val active = llmVisionProvider == prov && llmVisionModel.equals(mdl, ignoreCase = true)
                                    Text(
                                        text = label,
                                        fontSize = 11.5.sp,
                                        fontWeight = if (active) FontWeight.SemiBold else FontWeight.Medium,
                                        color = if (active) VisorColors.Primary else VisorColors.TextPrimary,
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(999.dp))
                                            .background(if (active) VisorColors.PrimarySoft else VisorColors.CardBg)
                                            .border(
                                                0.6.dp,
                                                if (active) VisorColors.Primary else VisorColors.CardBorder,
                                                RoundedCornerShape(999.dp)
                                            )
                                            .clickable {
                                                llmVisionProvider = prov
                                                llmVisionModel = mdl
                                                llmVisionBaseUrl = "https://generativelanguage.googleapis.com"
                                                if (llmVisionMaxSteps < 20) llmVisionMaxSteps = 24
                                            }
                                            .padding(horizontal = 10.dp, vertical = 5.dp)
                                    )
                                }
                            }
                            // Protocol Selector
                            Row(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .horizontalScroll(rememberScrollState()),
                                horizontalArrangement = Arrangement.spacedBy(6.dp)
                            ) {
                                listOf(
                                    "auto" to "自动识别",
                                    "gemini_cu" to "Gemini 原生控屏",
                                    "gemini" to "Gemini 多模态",
                                    "openai" to "OpenAI 兼容"
                                ).forEach { (key, label) ->
                                    val selected = llmVisionProvider == key
                                    Text(
                                        text = label,
                                        fontSize = 11.sp,
                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                        color = if (selected) Color.White else VisorColors.TextSecondary,
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(8.dp))
                                            .background(if (selected) VisorColors.Primary else VisorColors.CardBg)
                                            .clickable { llmVisionProvider = key }
                                            .padding(horizontal = 9.dp, vertical = 5.dp)
                                    )
                                }
                            }
                            OutlinedTextField(
                                value = llmVisionModel,
                                onValueChange = { llmVisionModel = it },
                                label = { Text("视觉 / Computer Use 模型") },
                                modifier = Modifier.fillMaxWidth(),
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp)
                            )
                            OutlinedTextField(
                                value = llmVisionBaseUrl,
                                onValueChange = { llmVisionBaseUrl = it },
                                label = { Text("独立视觉 Base URL（Gemini 留空默认官方地址）") },
                                modifier = Modifier.fillMaxWidth(),
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp)
                            )
                            OutlinedTextField(
                                value = llmVisionApiKey,
                                onValueChange = { llmVisionApiKey = it },
                                label = {
                                    Text(
                                        if (state.brainSettings.hasVisionApiKey) "独立视觉 API Key（已配置，留空保持不变）"
                                        else "独立视觉 API Key（如 Gemini AI Studio Key）"
                                    )
                                },
                                modifier = Modifier.fillMaxWidth(),
                                singleLine = true,
                                shape = RoundedCornerShape(12.dp)
                            )
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp)
                            ) {
                                Text("最大步数", fontSize = 12.sp, color = VisorColors.TextSecondary)
                                Spacer(Modifier.weight(1f))
                                listOf(12, 16, 24, 30).forEach { steps ->
                                    val sel = llmVisionMaxSteps == steps
                                    Text(
                                        text = "${steps}步",
                                        fontSize = 11.5.sp,
                                        fontWeight = if (sel) FontWeight.SemiBold else FontWeight.Normal,
                                        color = if (sel) VisorColors.Primary else VisorColors.TextSecondary,
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(8.dp))
                                            .background(if (sel) VisorColors.PrimarySoft else VisorColors.CardBg)
                                            .clickable { llmVisionMaxSteps = steps }
                                            .padding(horizontal = 9.dp, vertical = 4.dp)
                                    )
                                }
                            }
                            if (state.brainSettings.hasVisionApiKey || state.brainSettings.visionBaseUrl.isNotBlank()) {
                                TextButton(
                                    onClick = {
                                        onSaveBrainSettings(
                                            BrainSettingsDto(
                                                baseUrl = llmBaseUrl,
                                                model = llmModel,
                                                visionModel = llmVisionModel,
                                                visionProvider = "auto",
                                                clearVisionBaseUrl = true,
                                                clearVisionApiKey = true
                                            )
                                        )
                                        llmVisionProvider = "auto"
                                        llmVisionBaseUrl = ""
                                        llmVisionApiKey = ""
                                    },
                                    contentPadding = PaddingValues(0.dp)
                                ) {
                                    Text("清除独立视觉配置（恢复复用主控）", fontSize = 12.sp, color = VisorColors.TextSecondary)
                                }
                            }
                        }

                        Button(
                            onClick = {
                                onSaveBrainSettings(
                                    BrainSettingsDto(
                                        baseUrl = llmBaseUrl,
                                        apiKey = llmApiKey,
                                        model = llmModel,
                                        visionModel = llmVisionModel,
                                        visionProvider = llmVisionProvider,
                                        visionBaseUrl = llmVisionBaseUrl,
                                        visionApiKey = llmVisionApiKey,
                                        visionMaxSteps = llmVisionMaxSteps
                                    )
                                )
                                llmApiKey = ""
                                llmVisionApiKey = ""
                                activeSheet = null
                            },
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(44.dp),
                            shape = RoundedCornerShape(14.dp),
                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                        ) { Text("保存模型配置", fontWeight = FontWeight.SemiBold) }
                    }

                    "screenshot_policy" -> {
                        Text("截图回传策略（按执行器分级）", fontSize = 18.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
                        Text(
                            "服务端统一管理并下发至所有 Mac 节点，节点本地可按需覆盖。",
                            fontSize = 12.5.sp,
                            color = VisorColors.TextSecondary
                        )
                        val tierSpecs = listOf(
                            Triple("desktop", "桌面 App（Antigravity/Codex/Claude）", "关键步骤截图 + 结束态截图"),
                            Triple("computer_use", "视觉操控（Computer Use）", "每步截图，清晰度与回放优先"),
                            Triple("cli", "CLI（命令行静默）", "过程零截图，结束/异常可选终端快照"),
                            Triple("shell", "Shell（命令行脚本）", "过程零截图，结束/异常可选终端快照")
                        )
                        val defaults = ScreenshotPolicyUiHelper.defaultConfig().rules
                        fun updateTier(key: String, transform: (ScreenshotPolicyRuleDto) -> ScreenshotPolicyRuleDto) {
                            val curRule = editingPolicy.rules[key] ?: defaults[key] ?: ScreenshotPolicyRuleDto()
                            editingPolicy = editingPolicy.copy(
                                rules = editingPolicy.rules + (key to transform(curRule))
                            )
                        }
                        tierSpecs.forEach { (key, title, desc) ->
                            val rule = editingPolicy.rules[key] ?: defaults[key] ?: ScreenshotPolicyRuleDto()
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .clip(RoundedCornerShape(14.dp))
                                    .background(VisorColors.CanvasBg)
                                    .border(0.6.dp, VisorColors.CardBorder, RoundedCornerShape(14.dp))
                                    .padding(12.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(title, fontSize = 13.5.sp, fontWeight = FontWeight.SemiBold, color = VisorColors.TextPrimary)
                                        Text(desc, fontSize = 11.5.sp, color = VisorColors.TextSecondary)
                                    }
                                    Switch(
                                        checked = rule.enabled,
                                        onCheckedChange = { on ->
                                            updateTier(key) {
                                                val nextMode = if (!on && it.mode != "disabled") "final_only"
                                                else if (on && (it.mode == "final_only" || it.mode == "disabled")) {
                                                    if (key == "computer_use") "every_step" else "key_steps"
                                                } else it.mode
                                                it.copy(enabled = on, mode = nextMode)
                                            }
                                        }
                                    )
                                }
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.SpaceBetween,
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Text(
                                        text = "模式：${ScreenshotPolicyUiHelper.formatExecutorPolicyTag(key, rule)} · 质量 ${rule.quality} · 上限 ${rule.maxCount} · 保留 ${rule.retentionHours}h",
                                        fontSize = 11.sp,
                                        color = VisorColors.TextMuted,
                                        modifier = Modifier.weight(1f)
                                    )
                                }
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    OutlinedButton(
                                        onClick = { updateTier(key) { it.copy(captureOnFinal = !it.captureOnFinal) } },
                                        shape = RoundedCornerShape(999.dp),
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                        modifier = Modifier.height(30.dp)
                                    ) {
                                        Text(
                                            if (rule.captureOnFinal) "结束态：开" else "结束态：关",
                                            fontSize = 11.sp,
                                            color = if (rule.captureOnFinal) VisorColors.Primary else VisorColors.TextMuted
                                        )
                                    }
                                    OutlinedButton(
                                        onClick = { updateTier(key) { it.copy(captureOnError = !it.captureOnError) } },
                                        shape = RoundedCornerShape(999.dp),
                                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                        modifier = Modifier.height(30.dp)
                                    ) {
                                        Text(
                                            if (rule.captureOnError) "异常态：开" else "异常态：关",
                                            fontSize = 11.sp,
                                            color = if (rule.captureOnError) VisorColors.Primary else VisorColors.TextMuted
                                        )
                                    }
                                    if (key == "cli" || key == "shell") {
                                        OutlinedButton(
                                            onClick = { updateTier(key) { it.copy(terminalTextSnapshot = !it.terminalTextSnapshot) } },
                                            shape = RoundedCornerShape(999.dp),
                                            contentPadding = PaddingValues(horizontal = 10.dp, vertical = 2.dp),
                                            modifier = Modifier.height(30.dp)
                                        ) {
                                            Text(
                                                if (rule.terminalTextSnapshot) "文本快照：开" else "文本快照：关",
                                                fontSize = 11.sp,
                                                color = if (rule.terminalTextSnapshot) VisorColors.Emerald else VisorColors.TextMuted
                                            )
                                        }
                                    }
                                }
                            }
                        }
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp), modifier = Modifier.fillMaxWidth()) {
                            Button(
                                onClick = {
                                    onSaveScreenshotPolicy(editingPolicy)
                                    activeSheet = null
                                },
                                modifier = Modifier
                                    .weight(1f)
                                    .height(44.dp),
                                shape = RoundedCornerShape(14.dp),
                                colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                            ) { Text("保存并下发", fontWeight = FontWeight.SemiBold) }
                            OutlinedButton(
                                onClick = {
                                    val def = ScreenshotPolicyUiHelper.defaultConfig()
                                    editingPolicy = def
                                    onSaveScreenshotPolicy(def)
                                    activeSheet = null
                                },
                                modifier = Modifier.height(44.dp),
                                shape = RoundedCornerShape(14.dp)
                            ) { Text("恢复默认", fontSize = 13.sp, color = VisorColors.TextSecondary) }
                        }
                    }

                    "proxy" -> {
                        Text("网络代理（SOCKS5）", fontSize = 18.sp, fontWeight = FontWeight.Bold, color = VisorColors.TextPrimary)
                        Text(
                            "仅在特殊网络环境下需要配置，留空表示直连。",
                            fontSize = 12.5.sp,
                            color = VisorColors.TextSecondary
                        )
                        OutlinedTextField(
                            value = socks5Input,
                            onValueChange = { socks5Input = it },
                            label = { Text("SOCKS5 地址") },
                            placeholder = { Text("127.0.0.1:15555") },
                            modifier = Modifier.fillMaxWidth(),
                            singleLine = true,
                            shape = RoundedCornerShape(14.dp)
                        )
                        Button(
                            onClick = {
                                onSaveConnection(urlInput, apiKeyInput, socks5Input)
                                activeSheet = null
                            },
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(44.dp),
                            shape = RoundedCornerShape(14.dp),
                            colors = ButtonDefaults.buttonColors(
                                containerColor = VisorColors.InkButtonBg,
                                contentColor = VisorColors.InkButtonFg
                            )
                        ) { Text("保存代理配置", fontWeight = FontWeight.SemiBold) }
                    }
                }
                Spacer(Modifier.height(10.dp))
            }
        }
    }

    if (showGestureSheet) {
        RemoteGestureInsightsSheet(
            config = state.remoteGestureConfig,
            usageSummary = state.remoteUsageSummary,
            loadingUsage = state.loadingRemoteUsage,
            onUpdateConfig = onUpdateGestureConfig,
            onRefreshUsage = onRefreshUsageSummary,
            onDismiss = { showGestureSheet = false }
        )
    }
}
