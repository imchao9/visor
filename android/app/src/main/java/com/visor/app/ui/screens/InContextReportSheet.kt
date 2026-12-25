package com.visor.app.ui.screens

import android.Manifest
import android.content.pm.PackageManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.CloudUpload
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.filled.Videocam
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import com.visor.app.ui.InContextReportTarget
import com.visor.app.ui.VoiceController
import com.visor.app.ui.theme.VisorColors

/**
 * In-Context Floating Voice & Screenshot Bug Report Sheet:
 * Renders directly over ANY current screen (Task list, Thread, Remote Control, Voice Live) without ever navigating away!
 * Auto-captures the exact scene screenshot, binds current task/subtask context, and auto-starts voice recording.
 */
@Composable
fun InContextReportSheet(
    target: InContextReportTarget,
    uploading: Boolean,
    onDismiss: () -> Unit,
    onTranscribeAudio: (wavBytes: ByteArray, onText: (String) -> Unit, onError: (String) -> Unit) -> Unit,
    onSubmit: (note: String) -> Unit,
    onStartVideoReport: (() -> Unit)? = null
) {
    val context = LocalContext.current
    var noteInput by remember(target.id) { mutableStateOf(target.initialNote) }
    var isListening by remember(target.id) { mutableStateOf(false) }
    var statusText by remember(target.id) { mutableStateOf("") }

    LaunchedEffect(target.id, target.initialNote) {
        if (noteInput.isBlank() && target.initialNote.isNotBlank()) {
            noteInput = target.initialNote
        }
    }

    val voiceCtrl = remember(context, target.id) {
        VoiceController(
            context = context,
            onListeningChanged = { isListening = it },
            onVolumeChanged = {},
            onAudioCaptured = { wav ->
                statusText = "正在识别并提交现场报告…"
                onTranscribeAudio(
                    wav,
                    { spoken ->
                        statusText = ""
                        val clean = spoken.trim()
                        if (clean.isNotBlank()) {
                            onSubmit(clean)
                        } else {
                            statusText = "没听清，可以再说一次或直接点「仅传现场」"
                        }
                    },
                    { err -> statusText = err }
                )
            },
            onError = { err -> statusText = err }
        )
    }

    DisposableEffect(voiceCtrl) {
        onDispose { voiceCtrl.destroy() }
    }

    val permLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) voiceCtrl.startListening()
        else statusText = "未开启麦克风权限，可打字或直接上传现场截图"
    }

    val recordAudioPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { _ ->
        // Even if audio permission is denied, gracefully start screen recording (video-only fallback)
        voiceCtrl.cancelListening()
        onStartVideoReport?.invoke()
    }

    // Auto-start voice capture immediately so Shake -> Speak -> Tap is completely effortless!
    LaunchedEffect(target.id) {
        if (target.autoStartVoice) {
            val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
            if (granted) {
                voiceCtrl.startListening()
            }
        }
    }

    val hasVideo = target.videoFilePath.isNotBlank()
    val videoSizeLabel = remember(target.videoSizeBytes) {
        when {
            target.videoSizeBytes >= 1024 * 1024 -> String.format("%.1f MB", target.videoSizeBytes / (1024f * 1024f))
            target.videoSizeBytes > 0 -> "${(target.videoSizeBytes / 1024L).coerceAtLeast(1)} KB"
            else -> ""
        }
    }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black.copy(alpha = 0.52f))
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null
            ) {
                if (!uploading) {
                    voiceCtrl.cancelListening()
                    onDismiss()
                }
            }
    ) {
        val maxSheetHeight = (LocalConfiguration.current.screenHeightDp * 0.84f).dp
        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth()
                .heightIn(max = maxSheetHeight)
                .clip(RoundedCornerShape(topStart = 22.dp, topEnd = 22.dp))
                .background(Color(0xFF141720))
                .border(0.8.dp, Color.White.copy(alpha = 0.14f), RoundedCornerShape(topStart = 22.dp, topEnd = 22.dp))
                .navigationBarsPadding()
                .imePadding()
                .verticalScroll(rememberScrollState())
                .clickable(
                    interactionSource = remember { MutableInteractionSource() },
                    indication = null
                ) {}
                .padding(horizontal = 18.dp, vertical = 14.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            // Header + Scene Screenshot / Video Thumbnail
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(12.dp)
            ) {
                val bmp = target.screenshotBitmap
                if (bmp != null) {
                    Box(
                        modifier = Modifier
                            .size(width = 54.dp, height = 74.dp)
                            .clip(RoundedCornerShape(8.dp))
                            .border(
                                1.dp,
                                if (hasVideo) Color(0xFFEF4444).copy(alpha = 0.9f) else VisorColors.Primary.copy(alpha = 0.8f),
                                RoundedCornerShape(8.dp)
                            )
                    ) {
                        Image(
                            bitmap = bmp.asImageBitmap(),
                            contentDescription = "已截取当前现场画面",
                            contentScale = ContentScale.Crop,
                            modifier = Modifier.fillMaxSize()
                        )
                        if (hasVideo) {
                            Row(
                                modifier = Modifier
                                    .align(Alignment.BottomCenter)
                                    .fillMaxWidth()
                                    .background(Color(0xCCEF4444))
                                    .padding(vertical = 2.dp),
                                horizontalArrangement = Arrangement.Center,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Icon(
                                    imageVector = Icons.Default.Videocam,
                                    contentDescription = null,
                                    tint = Color.White,
                                    modifier = Modifier.size(10.dp)
                                )
                                Spacer(Modifier.width(2.dp))
                                Text(
                                    text = "${target.videoDurationSec}s",
                                    color = Color.White,
                                    fontSize = 9.5.sp,
                                    fontWeight = FontWeight.Bold
                                )
                            }
                        }
                    }
                }
                Column(modifier = Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                    Text(
                        text = if (hasVideo) "问题录屏已就绪" else "原地现场反馈",
                        color = Color.White,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.Bold
                    )
                    Text(
                        text = target.contextLabel,
                        color = if (hasVideo) Color(0xFFFCA5A5) else VisorColors.Primary,
                        fontSize = 12.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                    Text(
                        text = when {
                            hasVideo -> buildString {
                                append(if (target.hasAudio) "已打包 ${target.videoDurationSec}s 有声录屏（画面+声音）" else "已打包 ${target.videoDurationSec}s MP4 录屏")
                                if (videoSizeLabel.isNotBlank()) append(" ($videoSizeLabel)")
                                append(" + 日志")
                                if (target.transcribingNarration) append(" · 正在转写口述…")
                            }
                            bmp != null -> "已锁定当前画面截图 + App 日志 + Mac 轨迹"
                            else -> "已锁定当前页面上下文 + App 日志 + Mac 轨迹"
                        },
                        color = Color.White.copy(alpha = 0.58f),
                        fontSize = 11.sp
                    )
                }
                IconButton(
                    onClick = {
                        if (!uploading) {
                            voiceCtrl.cancelListening()
                            onDismiss()
                        }
                    },
                    modifier = Modifier.size(30.dp)
                ) {
                    Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White.copy(alpha = 0.75f))
                }
            }

            if (hasVideo) {
                // Primary 1-tap direct upload button for Screen Recording Report Mode
                Button(
                    onClick = {
                        voiceCtrl.cancelListening()
                        onSubmit(noteInput.trim())
                    },
                    enabled = !uploading && !isListening,
                    modifier = Modifier.fillMaxWidth().height(48.dp),
                    shape = RoundedCornerShape(14.dp),
                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                ) {
                    Icon(
                        imageVector = Icons.Default.CloudUpload,
                        contentDescription = null,
                        modifier = Modifier.size(20.dp)
                    )
                    Spacer(Modifier.width(8.dp))
                    Text(
                        text = if (uploading) "正在上传录屏视频与诊断日志…" else "一键上传录屏与日志",
                        fontSize = 14.5.sp,
                        fontWeight = FontWeight.SemiBold
                    )
                }

                // Secondary optional Voice Note button
                OutlinedButton(
                    onClick = {
                        if (isListening) {
                            voiceCtrl.stopAndFinish()
                        } else {
                            statusText = ""
                            val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
                            if (granted) voiceCtrl.startListening()
                            else permLauncher.launch(Manifest.permission.RECORD_AUDIO)
                        }
                    },
                    enabled = !uploading,
                    modifier = Modifier.fillMaxWidth().height(42.dp),
                    shape = RoundedCornerShape(12.dp),
                    colors = ButtonDefaults.outlinedButtonColors(
                        containerColor = if (isListening) Color(0x33EF4444) else Color.Transparent,
                        contentColor = if (isListening) Color(0xFFFCA5A5) else Color.White.copy(alpha = 0.88f)
                    )
                ) {
                    Icon(
                        imageVector = if (isListening) Icons.Default.Stop else Icons.Default.Mic,
                        contentDescription = null,
                        modifier = Modifier.size(17.dp)
                    )
                    Spacer(Modifier.width(6.dp))
                    Text(
                        text = if (isListening) "正在听你补充…说完点此立即上传" else "或按一下语音补充说明（选填）",
                        fontSize = 13.sp,
                        fontWeight = FontWeight.Medium
                    )
                }
            } else {
                // Primary Giant Voice Button (auto-recording for Shake / Task Card report!)
                Button(
                    onClick = {
                        if (isListening) {
                            voiceCtrl.stopAndFinish()
                        } else {
                            statusText = ""
                            val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
                            if (granted) voiceCtrl.startListening()
                            else permLauncher.launch(Manifest.permission.RECORD_AUDIO)
                        }
                    },
                    enabled = !uploading,
                    modifier = Modifier.fillMaxWidth().height(48.dp),
                    shape = RoundedCornerShape(14.dp),
                    colors = ButtonDefaults.buttonColors(
                        containerColor = if (isListening) Color(0xFFEF4444) else VisorColors.Primary
                    )
                ) {
                    Icon(
                        imageVector = if (isListening) Icons.Default.Stop else Icons.Default.Mic,
                        contentDescription = null,
                        modifier = Modifier.size(20.dp)
                    )
                    Spacer(Modifier.width(8.dp))
                    Text(
                        text = when {
                            uploading -> "正在上传现场截图与日志…"
                            isListening -> "正在听你说问题…说完点此立即上报"
                            else -> "按一下，直接语音说问题"
                        },
                        fontSize = 14.sp,
                        fontWeight = FontWeight.SemiBold
                    )
                }

                if (onStartVideoReport != null) {
                    OutlinedButton(
                        onClick = {
                            voiceCtrl.cancelListening()
                            val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
                            if (granted) {
                                onStartVideoReport()
                            } else {
                                recordAudioPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
                            }
                        },
                        enabled = !uploading,
                        modifier = Modifier.fillMaxWidth().height(42.dp),
                        shape = RoundedCornerShape(12.dp),
                        colors = ButtonDefaults.outlinedButtonColors(
                            containerColor = Color(0x22EF4444),
                            contentColor = Color(0xFFFCA5A5)
                        )
                    ) {
                        Icon(
                            imageVector = Icons.Default.Videocam,
                            contentDescription = null,
                            modifier = Modifier.size(18.dp)
                        )
                        Spacer(Modifier.width(6.dp))
                        Text(
                            text = "边说边录屏复现（同步录画面 + 声音）",
                            fontSize = 13.sp,
                            fontWeight = FontWeight.SemiBold
                        )
                    }
                }
            }

            if (statusText.isNotBlank()) {
                Text(statusText, color = Color(0xFFF59E0B), fontSize = 12.sp)
            }

            // Optional Text Input (+ Submit button when not in video mode, or quick send when typed)
            Row(
                modifier = Modifier.fillMaxWidth(),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                OutlinedTextField(
                    value = noteInput,
                    onValueChange = { noteInput = it },
                    placeholder = { Text(if (hasVideo) "或打字补充一句说明（选填）" else "或打字补充一句（可不填）", fontSize = 12.5.sp, color = Color.White.copy(alpha = 0.42f)) },
                    modifier = Modifier.weight(1f),
                    singleLine = true,
                    colors = OutlinedTextFieldDefaults.colors(
                        focusedTextColor = Color.White,
                        unfocusedTextColor = Color.White,
                        focusedContainerColor = Color(0xFF1F2330),
                        unfocusedContainerColor = Color(0xFF1F2330),
                        focusedBorderColor = VisorColors.Primary,
                        unfocusedBorderColor = Color(0xFF33394A)
                    ),
                    shape = RoundedCornerShape(12.dp)
                )
                if (!hasVideo || noteInput.isNotBlank()) {
                    OutlinedButton(
                        onClick = {
                            voiceCtrl.cancelListening()
                            onSubmit(noteInput.trim())
                        },
                        enabled = !uploading,
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                        shape = RoundedCornerShape(12.dp)
                    ) {
                        Text(
                            if (noteInput.isBlank()) "直接上传" else "发送",
                            color = Color.White,
                            fontSize = 12.5.sp
                        )
                    }
                }
            }
        }
    }
}
