package com.visor.app.ui.screens

import android.Manifest
import android.app.Activity
import android.content.ClipboardManager
import android.content.Context
import android.content.ContextWrapper
import android.content.pm.ActivityInfo
import android.content.pm.PackageManager
import android.graphics.SurfaceTexture
import android.view.Surface
import android.view.TextureView
import android.view.WindowManager
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateCentroid
import androidx.compose.foundation.gestures.calculateCentroidSize
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.waitForUpOrCancellation
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.isImeVisible
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.ExitToApp
import androidx.compose.material.icons.filled.AddPhotoAlternate
import androidx.compose.material.icons.filled.CameraAlt
import androidx.compose.material.icons.filled.ChevronRight
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.DesktopMac
import androidx.compose.material.icons.filled.Fullscreen
import androidx.compose.material.icons.filled.GridView
import androidx.compose.material.icons.filled.Keyboard
import androidx.compose.material.icons.filled.Lock
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Monitor
import androidx.compose.material.icons.filled.MoreHoriz
import androidx.compose.material.icons.filled.PowerSettingsNew
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material.icons.filled.ScreenRotation
import androidx.compose.material.icons.filled.Stop
import androidx.compose.material.icons.filled.Terminal
import androidx.compose.material.icons.filled.TouchApp
import androidx.compose.material.icons.filled.Tune
import androidx.compose.material.icons.filled.Visibility
import androidx.compose.material.icons.filled.WbSunny
import androidx.compose.material.icons.filled.ZoomIn
import androidx.compose.material.icons.filled.ZoomOut
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.clipPath
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.ContextCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import com.visor.app.data.AttachmentDto
import com.visor.app.data.ComputerUseActionDto
import com.visor.app.data.DiagLogger
import com.visor.app.data.PrefsStore
import com.visor.app.data.RemoteGestureCatalog
import com.visor.app.data.RemoteGestureConfig
import com.visor.app.ui.H264HardwareDecoder
import com.visor.app.ui.VisorUiState
import com.visor.app.ui.VoiceController
import com.visor.app.ui.components.ImageAttachmentHelper
import com.visor.app.ui.components.ImageAttachmentTray
import com.visor.app.ui.components.MAX_IMAGE_ATTACHMENTS
import com.visor.app.ui.components.PendingImageAttachment
import com.visor.app.ui.components.RemoteGestureInsightsSheet
import com.visor.app.ui.theme.VisorColors
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.hypot
import kotlin.math.roundToInt
import kotlin.math.sign

private val UuBlue = Color(0xFFF26D3D)
private val UuRing = Color(0xFF2B2F3A)
private val UuFill = Color(0xD814161D)
private val UuDrawerBg = Color(0xF514161D)
private val UuCardBg = Color(0xFF1E212B)
private val UuCardBgSoft = Color(0xFF171922)

private enum class PortraitScrollAxis { NONE, VERTICAL, HORIZONTAL, FREE }

// Portrait direct-touch scroll tuning (matched to visor-capture's 14px-per-unit CoreGraphics pixel scroll):
private const val REMOTE_SCROLL_PX_PER_UNIT = 14f
private const val REMOTE_SCROLL_MAX_UNITS_PER_TICK = 24
private const val REMOTE_SCROLL_EMIT_INTERVAL_MS = 18L
private const val PORTRAIT_SCROLL_SLOP_DP = 10f
private const val PORTRAIT_SCROLL_AXIS_LOCK_RATIO = 1.6f
private const val PORTRAIT_FLING_MIN_SPEED_PTS = 240f
private const val PORTRAIT_FLING_MAX_SPEED_PTS = 4200f
private const val PORTRAIT_FLING_STOP_SPEED_PTS = 55f
private const val PORTRAIT_FLING_TICK_MS = 20L
private const val PORTRAIT_FLING_DECAY_PER_TICK = 0.87f
private const val PORTRAIT_FLING_MAX_DURATION_MS = 720L
private const val PORTRAIT_FLING_IDLE_CUTOFF_MS = 120L

/**
 * Shared coordinate mapper: converts outer viewport pixel coordinates (accounting for letterbox
 * centering, zoomScale around inner canvas center, and panOffset) into bounded [0, 1] remote
 * normalized coordinates. Reused by tap, long-press, drag, and portrait scroll injection.
 */
internal fun viewportPxToRemoteNorm(
    pos: Offset,
    viewportSize: IntSize,
    canvasSize: IntSize,
    zoomScale: Float,
    panOffset: Offset
): Offset {
    val vw = viewportSize.width.coerceAtLeast(1).toFloat()
    val vh = viewportSize.height.coerceAtLeast(1).toFloat()
    val cw = canvasSize.width.coerceAtLeast(1).toFloat()
    val ch = canvasSize.height.coerceAtLeast(1).toFloat()
    val scale = zoomScale.coerceAtLeast(0.01f)
    val padX = ((vw - cw) / 2f).coerceAtLeast(0f)
    val padY = ((vh - ch) / 2f).coerceAtLeast(0f)
    val cx = (pos.x - padX - panOffset.x - cw / 2f) / scale + cw / 2f
    val cy = (pos.y - padY - panOffset.y - ch / 2f) / scale + ch / 2f
    return Offset(
        x = (cx / cw).coerceIn(0f, 1f),
        y = (cy / ch).coerceIn(0f, 1f)
    )
}

/**
 * Converts an outer viewport finger displacement (px) into zoom-compensated remote display logical
 * point displacement, ensuring 1:1 finger-to-content scroll distance at any zoomScale (1x..4.5x).
 */
internal fun viewportDeltaToRemotePoints(
    deltaPx: Offset,
    canvasSize: IntSize,
    zoomScale: Float,
    remoteLogicalW: Float,
    remoteLogicalH: Float
): Offset {
    val scale = zoomScale.coerceAtLeast(0.01f)
    val scaledW = canvasSize.width.coerceAtLeast(1).toFloat() * scale
    val scaledH = canvasSize.height.coerceAtLeast(1).toFloat() * scale
    return Offset(
        x = (deltaPx.x / scaledW) * remoteLogicalW,
        y = (deltaPx.y / scaledH) * remoteLogicalH
    )
}

/**
 * NetEase UU Remote-grade Remote Control Experience:
 * 1. Enters directly in immersive landscape fullscreen (with one-tap Rotate to Portrait in 「操作」).
 * 2. Defaults to Direct Screen Touch (屏幕触控) — tap anywhere on the Mac screen directly, zero cursor clutter.
 *    Switch to Mouse Pointer (鼠标指针) anytime in the 「操作」 drawer.
 * 3. Defaults to Clean Minimal Sidebar (操作 / 键盘 / 显示桌面 / 所有窗口), keeping 100% of the Mac screen clean.
 *    Toggle 「启用按键映射」 to reveal the dual-rail UU office key buttons + compact 2x4 「功能」 grid.
 * 4. Right-side translucent dark glass 「操作」 drawer with Display / Multi-Monitor / Terminal / More / Power subpages.
 * 5. Dual-mode remote keyboard (手机键盘 system IME + 内置 Mac 电脑全键盘) + Visor native Voice Control.
 */
@OptIn(ExperimentalMaterial3Api::class, ExperimentalLayoutApi::class, ExperimentalComposeUiApi::class)
@Composable
fun RemoteControlScreen(
    drafts: com.visor.app.ui.ComposerDrafts,
    state: VisorUiState,
    h264Decoder: H264HardwareDecoder,
    onBack: () -> Unit,
    onCaptureScreen: () -> Unit,
    onStartStream: (fps: Int, quality: Int, maxWidth: Int) -> Unit,
    onStopStream: () -> Unit,
    onSwitchDisplay: (Int) -> Unit,
    onSendInput: (ComputerUseActionDto) -> Unit,
    onRunTermCommand: (String) -> Unit,
    onTranscribeAudio: (wavBytes: ByteArray, onText: (String) -> Unit, onError: (String) -> Unit) -> Unit = { _, _, _ -> },
    onUploadAttachment: (bytes: ByteArray, fileName: String, mimeType: String, onSuccess: (AttachmentDto) -> Unit, onError: (String) -> Unit) -> Unit = { _, _, _, _, _ -> },
    onSendControllerCommand: (command: String, pointerX: Double, pointerY: Double, onResult: (String) -> Unit, onTaskCreated: (String) -> Unit) -> Unit = { _, _, _, _, _ -> },
    onSendAntigravityWithAttachments: (command: String, attachmentIds: List<String>, onResult: (String) -> Unit, onTaskCreated: (String) -> Unit, complete: (Boolean) -> Unit) -> Unit,
    onUploadDiag: (note: String, onDone: (String) -> Unit) -> Unit = { _, _ -> },
    onUpdateGestureConfig: (RemoteGestureConfig) -> Unit = {},
    onRecordUsage: (actionKey: String, source: String) -> Unit = { _, _ -> },
    onRefreshUsageSummary: () -> Unit = {},
    onOpenClipboard: () -> Unit = {},
    onPullMacClipboard: ((String) -> Unit) -> Unit = {},
    onPushPhoneClipboardAndPaste: ((String) -> Unit) -> Unit = {}
) {
    val node = state.remoteNode ?: return
    val context = LocalContext.current
    val prefs = remember(context) { PrefsStore(context) }
    val activity = remember(context) { context.findActivity() }
    val haptic = LocalHapticFeedback.current

    // Orientation preference persisted in PrefsStore:
    // "auto" (follow phone hold), "portrait" (direct-touch vertical workspace), "landscape" (UU fullscreen)
    var orientationMode by remember { mutableStateOf(prefs.remoteOrientationMode) }
    val setOrientationPref: (String) -> Unit = { mode ->
        orientationMode = mode
        prefs.remoteOrientationMode = mode
    }
    val controls = remember(context) { context.getSharedPreferences("remote_controls", android.content.Context.MODE_PRIVATE) }
    var pointerMode by remember(node.id) { mutableStateOf(controls.getBoolean("pointer:" + node.id, false)) }
    LaunchedEffect(node.id, pointerMode) { controls.edit().putBoolean("pointer:" + node.id, pointerMode).apply() }
    // Portrait dual-mode workbench: false = Overview (100% uncropped Mac top + built-in Trackpad), true = Zoomed Reading (full canvas + 1-finger pan/scroll)
    var portraitZoomMode by remember { mutableStateOf(false) }
    var pendingPortraitFocusX by remember { mutableStateOf<Float?>(null) }
    var trackpadCursorActive by remember { mutableStateOf(false) }
    var dragLockActive by remember { mutableStateOf(false) }
    var doubleTapDragging by remember { mutableStateOf(false) }
    var showGestureSheet by remember { mutableStateOf(false) }
    var gestureHudText by remember { mutableStateOf("") }
    var gestureHudSeq by remember { mutableIntStateOf(0) }
    var keyMappingEnabled by remember { mutableStateOf(false) }
    var viewOnlyMode by remember { mutableStateOf(false) }
    val gestureCfg = state.remoteGestureConfig
    val latestGestureCfg by rememberUpdatedState(gestureCfg)
    val latestOnRecordUsage by rememberUpdatedState(onRecordUsage)

    LaunchedEffect(gestureHudSeq) {
        if (gestureHudSeq > 0 && gestureHudText.isNotBlank()) {
            delay(850L)
            gestureHudText = ""
        }
    }

    val showGestureHud: (String) -> Unit = { msg ->
        if (msg.isNotBlank()) {
            gestureHudText = msg
            gestureHudSeq += 1
        }
    }
    var autoHideToolbar by remember { mutableStateOf(false) }

    // Right-side translucent 「操作」 drawer & subpages: root | antigravity | display | terminal | more | power
    var showOpDrawer by remember { mutableStateOf(false) }
    var drawerPage by remember { mutableStateOf("root") }
    val remoteScope = rememberCoroutineScope()
    var renderedDisplay by remember(node.id) { mutableIntStateOf(-1) }
    val displayForFrame by rememberUpdatedState(state.activeDisplayIndex)
    val hasPicture = if (state.remoteUsingH264) renderedDisplay == state.activeDisplayIndex else state.remoteScreenBitmap != null
    var slowConnect by remember(node.id, state.activeDisplayIndex) { mutableStateOf(false) }
    var reconnect by remember { mutableIntStateOf(0) }
    var remoteTextureView by remember { mutableStateOf<TextureView?>(null) }
    val remoteDraft = drafts.remote(node.id, state.activeDisplayIndex)
    val visibleDraft by rememberUpdatedState(remoteDraft)
    val remoteAgyImages = remoteDraft.images
    var remoteAgyInput by remoteDraft::text
    var remoteAttachError by remember(remoteDraft) { mutableStateOf("") }

    val startRemoteUpload: (PendingImageAttachment) -> Unit = { item ->
        onUploadAttachment(
            item.bytes,
            item.name,
            item.mimeType,
            { uploaded ->
                val idx = remoteAgyImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    remoteAgyImages[idx] = remoteAgyImages[idx].uploaded(uploaded.id)
                }
            },
            { err ->
                val idx = remoteAgyImages.indexOfFirst { it.localId == item.localId }
                if (idx >= 0) {
                    remoteAgyImages[idx] = remoteAgyImages[idx].copy(status = "error", error = err)
                }
                remoteAttachError = err
            }
        )
    }

    val remotePhotoPicker = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.PickMultipleVisualMedia(MAX_IMAGE_ATTACHMENTS)
    ) { uris ->
        if (uris.isEmpty()) return@rememberLauncherForActivityResult
        remoteAttachError = ""
        remoteScope.launch {
            for (uri in uris) {
                if (remoteAgyImages.size >= MAX_IMAGE_ATTACHMENTS) {
                    remoteAttachError = "单次最多附加 $MAX_IMAGE_ATTACHMENTS 张图片"
                    break
                }
                val prep = withContext(Dispatchers.IO) { ImageAttachmentHelper.prepareFromUri(context, uri) }
                prep.onSuccess { payload ->
                    val item = PendingImageAttachment(
                        name = payload.name,
                        mimeType = payload.mimeType,
                        bytes = payload.bytes,
                        previewBitmap = payload.previewBitmap,
                        status = "uploading"
                    )
                    remoteAgyImages.add(item)
                    startRemoteUpload(item)
                }.onFailure { e ->
                    remoteAttachError = e.message ?: "读取图片失败"
                }
            }
        }
    }

    val captureLiveRemoteFrame: () -> Unit = {
        if (remoteAgyImages.size >= MAX_IMAGE_ATTACHMENTS) {
            remoteAttachError = "单次最多附加 $MAX_IMAGE_ATTACHMENTS 张图片"
        } else {
            val liveBmp = if (state.remoteUsingH264) {
                runCatching { remoteTextureView?.bitmap }.getOrNull() ?: state.remoteScreenBitmap
            } else {
                state.remoteScreenBitmap ?: runCatching { remoteTextureView?.bitmap }.getOrNull()
            }
            if (liveBmp == null) {
                remoteAttachError = "当前画面尚未就绪，正在刷新一帧…"
                onCaptureScreen()
            } else {
                remoteAttachError = ""
                remoteScope.launch {
                    val prep = withContext(Dispatchers.IO) {
                        ImageAttachmentHelper.prepareFromBitmap(liveBmp, "remote_disp${state.activeDisplayIndex}")
                    }
                    prep.onSuccess { payload ->
                        val item = PendingImageAttachment(
                            name = payload.name,
                            mimeType = payload.mimeType,
                            bytes = payload.bytes,
                            previewBitmap = payload.previewBitmap,
                            status = "uploading"
                        )
                        remoteAgyImages.add(item)
                        startRemoteUpload(item)
                    }.onFailure { e ->
                        remoteAttachError = e.message ?: "截取远控画面失败"
                    }
                }
            }
        }
    }

    // Floating overlays
    var showCommonPanel by remember { mutableStateOf(false) }
    var showAppPanel by remember { mutableStateOf(false) }
    var showFuncGrid by remember { mutableStateOf(false) }
    var showQuickInput by remember { mutableStateOf(false) }
    var virtualKbMode by remember { mutableStateOf("phone") } // phone | mac

    // Sticky modifiers & Fn layer
    var cmdSticky by remember { mutableStateOf(false) }
    var ctrlSticky by remember { mutableStateOf(false) }
    var optSticky by remember { mutableStateOf(false) }
    var shiftSticky by remember { mutableStateOf(false) }
    var fnLayer by remember { mutableStateOf(false) }
    val phoneImeFocus = remember { FocusRequester() }
    val keyboardController = LocalSoftwareKeyboardController.current

    // Stream configuration: default 60fps + 高清 (5Mbps High Profile on LAN, matching UU Remote!)
    var targetFps by remember { mutableIntStateOf(60) }
    var streamMode by remember(node.id) { mutableStateOf(controls.getString("quality:" + node.id, null) ?: "hd") } // smooth | hd | uhd | eco | manual
    LaunchedEffect(node.id, streamMode) {
        if (streamMode != "manual") controls.edit().putString("quality:" + node.id, streamMode).apply()
    }
    val imeSentinel = " "
    var imeFieldValue by remember { mutableStateOf(TextFieldValue(imeSentinel, TextRange(1))) }
    var appToOpen by remember { mutableStateOf("") }
    var termCmd by remember { mutableStateOf("") }
    var diagNote by remember { mutableStateOf("") }

    // Draw-phase viewport, zoom/pan & predicted pointer motion state (0 recomposition on 120Hz gestures!)
    val viewportState = remember { RemoteViewportState() }
    val latestPredictLeadMs by rememberUpdatedState(adaptivePredictLeadMs(state.remoteTransportLabel))
    val canvasTapClassifier = remember(node.id, state.activeDisplayIndex, pointerMode, viewOnlyMode) { RemoteTapClassifier() }
    val trackpadTapClassifier = remember(node.id, state.activeDisplayIndex, pointerMode, viewOnlyMode) { RemoteTapClassifier() }
    var tapRippleIsDouble by remember { mutableStateOf(false) }

    fun triggerClickFeedback(norm: Offset, isDouble: Boolean) {
        if (viewOnlyMode) return
        tapRippleIsDouble = isDouble
        viewportState.tapRippleNorm = norm
        haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
    }

    LaunchedEffect(viewportState) {
        snapshotFlow { viewportState.tapRippleNorm }
            .collectLatest { ripple ->
                if (ripple != null) {
                    delay(260L)
                    viewportState.tapRippleNorm = null
                }
            }
    }

    // Drive 60~120Hz local pointer prediction, smoothing & fade ONLY while moving/settling (0 recompositions, 0% idle CPU)
    LaunchedEffect(viewportState) {
        snapshotFlow {
            viewportState.isPointerActive ||
                viewportState.needsVisualSettle ||
                viewportState.visualPointerAlpha > 0.01f
        }
            .distinctUntilChanged()
            .collectLatest { active ->
                if (!active) return@collectLatest
                while (true) {
                    val keepGoing = withFrameNanos { frameNanos ->
                        viewportState.stepVisualFrame(frameNanos, latestPredictLeadMs)
                    }
                    if (!keepGoing) break
                }
            }
    }

    // Live FPS telemetry
    var liveFps by remember { mutableIntStateOf(0) }
    var frameCounter by remember { mutableIntStateOf(0) }
    var lastFpsTick by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(state.remoteCapturedAt) {
        if (state.remoteCapturedAt > 0L) {
            frameCounter++
            val now = System.currentTimeMillis()
            if (now - lastFpsTick >= 1000L) {
                liveFps = frameCounter
                frameCounter = 0
                lastFpsTick = now
            }
        }
    }

    // Voice remote control state:
    // "dispatch"   = 下发执行任务 & 语音控机 (default on main toolbar!)
    // "type_enter" = 输入到当前焦点输入框并立即回车发送 (default inside phone keyboard bar!)
    // "type"       = 仅输入文字到光标处 (不回车)
    var voiceActionMode by remember { mutableStateOf("dispatch") }
    var voicePendingOverride by remember { mutableStateOf<String?>(null) }
    var voiceReportMode by remember { mutableStateOf(false) }
    var isVoiceListening by remember { mutableStateOf(false) }
    var isVoiceTranscribing by remember { mutableStateOf(false) }
    var voiceVolume by remember { mutableFloatStateOf(0f) }
    var voiceElapsedSec by remember { mutableIntStateOf(0) }
    var voicePartial by remember { mutableStateOf("") }
    var lastDictatedText by remember { mutableStateOf("") }
    var feedbackBanner by remember { mutableStateOf("") }
    var feedbackBannerSeq by remember { mutableIntStateOf(0) }
    val showFeedback: (String) -> Unit = { msg ->
        lastDictatedText = ""
        feedbackBanner = msg
        feedbackBannerSeq++
    }
    var voiceSessionSeq by remember { mutableIntStateOf(0) }
    var activeRemoteTaskId by remember { mutableStateOf<String?>(null) }
    var lastRemoteTaskFeedbackKey by remember { mutableStateOf("") }

    // Cancellable Portrait scroll inertia & zoomed canvas pan deceleration jobs
    var scrollFlingJob by remember { mutableStateOf<Job?>(null) }
    var panFlingJob by remember { mutableStateOf<Job?>(null) }

    LaunchedEffect(isVoiceListening) {
        if (isVoiceListening) {
            voiceElapsedSec = 0
            while (true) {
                delay(1000L)
                voiceElapsedSec++
            }
        } else {
            voiceElapsedSec = 0
        }
    }
    LaunchedEffect(lastDictatedText) {
        if (lastDictatedText.isNotBlank()) {
            delay(5500L)
            lastDictatedText = ""
        }
    }
    LaunchedEffect(feedbackBanner, feedbackBannerSeq) {
        if (feedbackBanner.isNotBlank()) {
            delay(if (feedbackBanner.length > 18) 5600L else 3200L)
            feedbackBanner = ""
        }
    }
    LaunchedEffect(state.tasks, activeRemoteTaskId) {
        val tid = activeRemoteTaskId ?: return@LaunchedEffect
        val task = state.tasks.firstOrNull { it.id == tid } ?: return@LaunchedEffect
        val sub = task.subtasks.firstOrNull()
        val st = sub?.status ?: task.status
        val sum = sub?.summary?.trim().orEmpty()
        val key = "$tid|$st|$sum"
        if (key == lastRemoteTaskFeedbackKey) return@LaunchedEffect
        when (st) {
            "done", "pending_review" -> {
                lastRemoteTaskFeedbackKey = key
                feedbackBanner = if (sum.isNotBlank()) "已完成：$sum" else "已完成：${task.title}"
                activeRemoteTaskId = null
            }
            "failed" -> {
                lastRemoteTaskFeedbackKey = key
                feedbackBanner = if (sum.isNotBlank()) "执行失败：$sum" else "执行失败：${task.title}"
                activeRemoteTaskId = null
            }
            "cancelled" -> {
                lastRemoteTaskFeedbackKey = key
                activeRemoteTaskId = null
            }
        }
    }
    LaunchedEffect(state.lastPlannerNote) {
        if (state.lastPlannerNote.isNotBlank()) feedbackBanner = state.lastPlannerNote
    }
    LaunchedEffect(state.toast) {
        val t = state.toast
        if (!t.isNullOrBlank()) showFeedback(t)
    }

    val displays = state.remoteDisplays

    val guardEditable: (() -> Unit) -> Unit = { block ->
        if (viewOnlyMode) {
            feedbackBanner = "当前为「仅观看」模式，可在操作面板关闭"
        } else {
            block()
        }
    }

    // Helper: send key with optional sticky modifiers (Cmd / Ctrl / Opt / Shift)
    val sendHotkey: (List<String>, String?) -> Unit = { keys, msg ->
        guardEditable {
            val mods = mutableListOf<String>()
            if (cmdSticky && !keys.contains("cmd")) mods.add("cmd")
            if (ctrlSticky && !keys.contains("ctrl")) mods.add("ctrl")
            if (optSticky && !keys.contains("opt") && !keys.contains("alt")) mods.add("opt")
            if (shiftSticky && !keys.contains("shift")) mods.add("shift")
            val finalKeys = mods + keys
            onSendInput(ComputerUseActionDto(action = "hotkey", display = state.activeDisplayIndex, keys = finalKeys))
            val usageKey = when (finalKeys.map { it.lowercase() }) {
                listOf("esc") -> "esc"
                listOf("enter"), listOf("return") -> "enter"
                listOf("backspace") -> "backspace"
                listOf("cmd", "z") -> "undo"
                listOf("cmd", "c") -> "copy"
                listOf("cmd", "v") -> "paste"
                listOf("cmd", "w") -> "close_tab"
                listOf("cmd", "tab") -> "cmd_tab"
                listOf("cmd", "space") -> "spotlight"
                listOf("cmd", "[") -> "browser_back"
                listOf("cmd", "]") -> "browser_forward"
                listOf("ctrl", "left") -> "space_prev"
                listOf("ctrl", "right") -> "space_next"
                else -> "hotkey"
            }
            latestOnRecordUsage(usageKey, "hotkey")
            if (cmdSticky) cmdSticky = false
            if (ctrlSticky) ctrlSticky = false
            if (optSticky) optSticky = false
            if (shiftSticky) shiftSticky = false
            if (!msg.isNullOrBlank()) feedbackBanner = msg
        }
    }

    // Paste Android phone clipboard (text OR image) directly into the focused Mac field
    val pastePhoneClipboard: () -> Unit = {
        guardEditable {
            latestOnRecordUsage("paste", "button")
            onPushPhoneClipboardAndPaste { msg ->
                feedbackBanner = msg
            }
        }
    }

    val pullMacClipboardNow: () -> Unit = {
        onPullMacClipboard { msg ->
            feedbackBanner = msg
        }
    }

    LaunchedEffect(state.clipboardLastSyncBanner) {
        if (state.clipboardLastSyncBanner.isNotBlank()) {
            feedbackBanner = state.clipboardLastSyncBanner
        }
    }

    // One-tap select-all + delete to clear the currently focused Mac input field
    val clearFocusedInput: () -> Unit = {
        guardEditable {
            remoteScope.launch {
                onSendInput(ComputerUseActionDto(action = "hotkey", display = state.activeDisplayIndex, keys = listOf("cmd", "a")))
                delay(45L)
                onSendInput(ComputerUseActionDto(action = "hotkey", display = state.activeDisplayIndex, keys = listOf("backspace")))
            }
            feedbackBanner = "已清空当前输入框"
        }
    }

    val latestDisplayIndex by rememberUpdatedState(state.activeDisplayIndex)
    val latestTransportLabel by rememberUpdatedState(state.remoteTransportLabel)
    val latestViewOnly by rememberUpdatedState(viewOnlyMode)
    val latestOnSendInput by rememberUpdatedState(onSendInput)
    val latestDragLockActive by rememberUpdatedState(dragLockActive)

    val pointerCoalescer = remember(remoteScope) {
        PointerInputCoalescer(
            scope = remoteScope,
            getDisplayIndex = { latestDisplayIndex },
            getTransportLabel = { latestTransportLabel },
            isViewOnly = { latestViewOnly },
            onBlockedViewOnly = { feedbackBanner = "当前为「仅观看」模式，可在操作面板关闭" },
            onSendInput = { act -> latestOnSendInput(act) }
        )
    }

    val sendMouseAt: (String, Double, Double) -> Unit = { action, xNorm, yNorm ->
        pointerCoalescer.emitDiscrete(action, xNorm, yNorm)
    }

    val sendMouseAtPointer: (String) -> Unit = { action ->
        sendMouseAt(action, viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
    }

    fun sendScrollAt(dy: Int, xNorm: Double, yNorm: Double, dx: Int = 0) {
        if (dy == 0 && dx == 0) return
        guardEditable {
            onSendInput(
                ComputerUseActionDto(
                    action = "scroll",
                    display = state.activeDisplayIndex,
                    xNorm = xNorm.coerceIn(0.0, 1.0),
                    yNorm = yNorm.coerceIn(0.0, 1.0),
                    deltaY = dy,
                    deltaX = dx
                )
            )
        }
    }

    val sendScrollAtPointer: (Int) -> Unit = { dy ->
        sendScrollAt(dy, viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
    }

    val scrollHoldRepeatMs = remember(state.remoteTransportLabel) {
        adaptiveScrollHoldIntervalMs(state.remoteTransportLabel)
    }

    val triggerShowDesktop: () -> Unit = {
        guardEditable {
            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            DiagLogger.log("ui", "trigger_show_desktop", mapOf("disp" to state.activeDisplayIndex))
            latestOnRecordUsage("show_desktop", "button")
            onSendInput(ComputerUseActionDto(action = "show_desktop", display = state.activeDisplayIndex))
            showFeedback("已切换显示桌面")
        }
    }

    val triggerMissionControl: () -> Unit = {
        guardEditable {
            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            DiagLogger.log("ui", "trigger_mission_control", mapOf("disp" to state.activeDisplayIndex))
            latestOnRecordUsage("mission_control", "button")
            onSendInput(ComputerUseActionDto(action = "mission_control", display = state.activeDisplayIndex))
            showFeedback("已切换调度中心（所有窗口）")
        }
    }

    val triggerGestureAction: (String, String) -> Unit = { actionKey, source ->
        val cleanKey = actionKey.trim().lowercase()
        if (cleanKey.isNotBlank() && cleanKey != "none") {
            val spec = RemoteGestureCatalog.specOf(cleanKey)
            when (cleanKey) {
                "toggle_keyboard" -> {
                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    latestOnRecordUsage("toggle_keyboard", source)
                    showQuickInput = !showQuickInput
                    showGestureHud(if (showQuickInput) "呼出键盘" else "收起键盘")
                }
                "switch_display" -> {
                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    latestOnRecordUsage("switch_display", source)
                    if (displays.size > 1) {
                        val nextIdx = (state.activeDisplayIndex % displays.size) + 1
                        onSwitchDisplay(nextIdx)
                        showGestureHud("切换至 屏$nextIdx")
                    } else {
                        showGestureHud("仅 1 个显示器")
                    }
                }
                else -> {
                    guardEditable {
                        val macAct = RemoteGestureCatalog.toMacAction(cleanKey, state.activeDisplayIndex)
                        if (macAct != null) {
                            haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                            latestOnRecordUsage(cleanKey, source)
                            DiagLogger.log("gesture", cleanKey, mapOf("src" to source, "disp" to state.activeDisplayIndex))
                            onSendInput(macAct)
                            showGestureHud(spec.shortHud)
                        }
                    }
                }
            }
        }
    }
    val latestTriggerGestureAction by rememberUpdatedState(triggerGestureAction)

    // Voice Command Dispatcher inside Remote Control (supports instant task dispatch, type+enter, or plain type)
    val handleRemoteVoiceText: (String) -> Unit = { spokenRaw ->
        val spokenClean = spokenRaw.trim().trimEnd('。', '！', '？', '，', '、', '.', '!', '?', ',', ' ')
        val effMode = voicePendingOverride ?: voiceActionMode
        voicePendingOverride = null
        if (spokenClean.isNotBlank()) {
            if (voiceReportMode) {
                voiceReportMode = false
                onUploadDiag(spokenClean) { msg -> feedbackBanner = msg }
            } else if (effMode == "type_enter") {
                guardEditable {
                    latestOnRecordUsage("voice_cmd", "button")
                    onSendInput(ComputerUseActionDto(action = "type_enter", display = state.activeDisplayIndex, text = spokenClean))
                    lastDictatedText = spokenClean
                    feedbackBanner = "已输入并发送：$spokenClean"
                }
            } else if (effMode == "type") {
                guardEditable {
                    latestOnRecordUsage("voice_cmd", "button")
                    onSendInput(ComputerUseActionDto(action = "type", display = state.activeDisplayIndex, text = spokenClean))
                    lastDictatedText = spokenClean
                    feedbackBanner = ""
                }
            } else {
                var norm = spokenClean
                for (prefix in listOf("请帮我", "请你", "帮我", "麻烦帮我", "麻烦", "给我", "请")) {
                    if (norm.startsWith(prefix) && norm.length > prefix.length + 1) {
                        norm = norm.removePrefix(prefix).trim()
                        break
                    }
                }
                norm = norm.trimEnd('。', '！', '？', '，', '、', '.', '!', '?', ',', ' ', '吧', '呀', '啊', '呢')
                val lower = norm.lowercase()
                when {
                    lower in setOf("回车", "确定", "确认", "换行", "enter", "按回车", "点回车") -> sendHotkey(listOf("enter"), "回车")
                    lower in setOf("返回", "退出", "取消", "esc", "按esc") -> sendHotkey(listOf("esc"), "Esc")
                    lower in setOf("删除", "退格", "回删", "删掉", "backspace") -> sendHotkey(listOf("backspace"), "退格")
                    lower in setOf("空格", "暂停", "播放", "space") -> sendHotkey(listOf("space"), "空格")
                    lower.contains("显示桌面") || lower == "回桌面" -> triggerShowDesktop()
                    lower.contains("所有窗口") || lower.contains("调度中心") -> triggerMissionControl()
                    lower.length <= 5 && lower.contains("复制") -> sendHotkey(listOf("cmd", "c"), "⌘C 复制")
                    lower.length <= 5 && lower.contains("粘贴") -> sendHotkey(listOf("cmd", "v"), "⌘V 粘贴")
                    lower in setOf("全选", "全部选中", "全选一下") -> sendHotkey(listOf("cmd", "a"), "⌘A 全选")
                    lower.length <= 5 && lower.contains("撤销") -> sendHotkey(listOf("cmd", "z"), "⌘Z 撤销")
                    lower.length <= 5 && lower.contains("保存") -> sendHotkey(listOf("cmd", "s"), "⌘S 保存")
                    lower.contains("关闭窗口") || lower == "关闭" || lower == "关掉" -> sendHotkey(listOf("cmd", "w"), "⌘W 关闭")
                    lower.contains("切应用") || lower.contains("切换应用") || lower.contains("切换窗口") -> sendHotkey(listOf("cmd", "tab"), "⌘Tab 切应用")
                    lower.contains("聚焦搜索") || lower.contains("spotlight") || lower == "搜索" -> sendHotkey(listOf("cmd", "space"), "Spotlight")
                    lower.length <= 8 && (lower.contains("向下滚") || lower.contains("往下翻") || lower.contains("往下滚") || lower.contains("向下翻") || lower.contains("下一页") || lower.contains("下滑")) -> {
                        sendScrollAtPointer(-8)
                        feedbackBanner = "向下滚动"
                    }
                    lower.length <= 8 && (lower.contains("向上滚") || lower.contains("往上翻") || lower.contains("往上滚") || lower.contains("向上翻") || lower.contains("上一页") || lower.contains("上滑")) -> {
                        sendScrollAtPointer(8)
                        feedbackBanner = "向上滚动"
                    }
                    lower in setOf("左键", "点击", "点一下", "单击", "点这里") -> {
                        sendMouseAtPointer("click")
                        feedbackBanner = "左键点击"
                    }
                    lower in setOf("右键", "点右键", "右键点击") -> {
                        sendMouseAtPointer("right_click")
                        feedbackBanner = "右键点击"
                    }
                    lower in setOf("双击", "双击一下") -> {
                        sendMouseAtPointer("double_click")
                        feedbackBanner = "双击"
                    }
                    lower.contains("切屏") || lower.contains("切换屏幕") -> {
                        if (displays.size > 1) {
                            val nextIdx = (state.activeDisplayIndex % displays.size) + 1
                            onSwitchDisplay(nextIdx)
                            feedbackBanner = "切到屏幕 $nextIdx"
                        }
                    }
                    lower.startsWith("输入") || lower.startsWith("打字") || lower.startsWith("发送文字") -> {
                        val content = norm.removePrefix("输入").removePrefix("打字").removePrefix("发送文字").trimStart('：', ':', ' ')
                        if (content.isNotBlank()) {
                            val withEnter = content.endsWith("并回车") || content.endsWith("然后回车")
                            val clean = content.removeSuffix("并回车").removeSuffix("然后回车").trim()
                            guardEditable {
                                onSendInput(
                                    ComputerUseActionDto(
                                        action = if (withEnter) "type_enter" else "type",
                                        display = state.activeDisplayIndex,
                                        text = clean
                                    )
                                )
                                feedbackBanner = "已输入：$clean"
                            }
                        }
                    }
                    (lower.startsWith("打开") || lower.startsWith("启动")) && norm.length <= 16 -> {
                        val rawApp = norm.removePrefix("打开").removePrefix("启动").trim().removeSuffix("一下").trim()
                        val appMap = mapOf(
                            "微信" to "WeChat", "飞书" to "Lark", "信息" to "Messages",
                            "浏览器" to "Google Chrome", "chrome" to "Google Chrome", "谷歌浏览器" to "Google Chrome",
                            "safari" to "Safari", "终端" to "Terminal", "访达" to "Finder",
                            "反重力" to "Antigravity", "antigravity" to "Antigravity",
                            "codex" to "Codex", "claude" to "Claude", "cursor" to "Cursor",
                            "备忘录" to "Notes", "设置" to "System Settings", "系统设置" to "System Settings"
                        )
                        val mapped = appMap[rawApp.lowercase()] ?: rawApp
                        guardEditable {
                            onSendInput(ComputerUseActionDto(action = "open_app", display = state.activeDisplayIndex, appName = mapped))
                            feedbackBanner = "打开 $mapped"
                        }
                    }
                    else -> {
                        feedbackBanner = "视觉识别并执行：$spokenClean"
                        onSendControllerCommand(
                            spokenClean,
                            viewportState.pointerX.toDouble(),
                            viewportState.pointerY.toDouble(),
                            { reply ->
                                feedbackBanner = reply.ifBlank { "已下发执行：$spokenClean" }
                            },
                            { taskId ->
                                activeRemoteTaskId = taskId
                                lastRemoteTaskFeedbackKey = ""
                            }
                        )
                    }
                }
            }
        }
    }

    val latestVoiceHandler by rememberUpdatedState(handleRemoteVoiceText)
    val latestTranscribe by rememberUpdatedState(onTranscribeAudio)

    val voiceController = remember(context) {
        VoiceController(
            context = context,
            onListeningChanged = { listening ->
                isVoiceListening = listening
                if (!listening) voiceVolume = 0f
            },
            onVolumeChanged = { vol -> voiceVolume = vol },
            onAudioCaptured = { wavBytes ->
                val seq = voiceSessionSeq
                isVoiceTranscribing = true
                lastDictatedText = ""
                latestTranscribe(
                    wavBytes,
                    { text ->
                        if (seq == voiceSessionSeq) {
                            isVoiceTranscribing = false
                            voicePartial = ""
                            latestVoiceHandler(text)
                        }
                    },
                    { err ->
                        if (seq == voiceSessionSeq) {
                            isVoiceTranscribing = false
                            voiceReportMode = false
                            feedbackBanner = err
                        }
                    }
                )
            },
            onError = { err ->
                isVoiceListening = false
                isVoiceTranscribing = false
                voiceReportMode = false
                feedbackBanner = err
            }
        )
    }

    DisposableEffect(voiceController) {
        onDispose { voiceController.destroy() }
    }

    val audioPermLauncher = rememberLauncherForActivityResult(
        contract = ActivityResultContracts.RequestPermission()
    ) { granted ->
        if (granted) {
            voiceSessionSeq++
            lastDictatedText = ""
            feedbackBanner = ""
            voiceController.startListening()
        } else {
            feedbackBanner = "需要麦克风权限才能使用语音"
        }
    }

    val startVoice: () -> Unit = {
        if (!isVoiceListening && !isVoiceTranscribing) {
            val granted = ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED
            if (granted) {
                voiceSessionSeq++
                lastDictatedText = ""
                feedbackBanner = ""
                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                voiceController.startListening()
            } else {
                audioPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
            }
        }
    }

    val stopVoiceAndSend: () -> Unit = {
        if (isVoiceListening) {
            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            voiceController.stopAndFinish()
        }
    }

    val cancelVoice: () -> Unit = {
        voiceSessionSeq++
        voiceReportMode = false
        isVoiceTranscribing = false
        voiceController.cancelListening()
        feedbackBanner = "已取消录音"
    }

    val triggerVoice = {
        when {
            isVoiceListening -> stopVoiceAndSend()
            isVoiceTranscribing -> cancelVoice()
            else -> startVoice()
        }
    }

    // Orientation & immersive fullscreen control ("auto" | "portrait" | "landscape")
    DisposableEffect(orientationMode, activity) {
        val win = activity?.window
        if (activity != null && win != null) {
            val controller = WindowCompat.getInsetsController(win, win.decorView)
            controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            when (orientationMode) {
                "landscape" -> {
                    activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                    controller.hide(WindowInsetsCompat.Type.systemBars())
                }
                "portrait" -> {
                    activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
                    controller.show(WindowInsetsCompat.Type.systemBars())
                }
                else -> {
                    activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_FULL_SENSOR
                }
            }
        }
        onDispose { }
    }

    DisposableEffect(Unit) {
        val win = activity?.window
        win?.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose {
            win?.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            if (activity != null && win != null) {
                activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
                WindowCompat.getInsetsController(win, win.decorView)
                    .show(WindowInsetsCompat.Type.systemBars())
            }
        }
    }

    LaunchedEffect(state.activeDisplayIndex) {
        scrollFlingJob?.cancel()
        scrollFlingJob = null
        panFlingJob?.cancel()
        panFlingJob = null
        pointerCoalescer.cancelPending()
        viewportState.resetViewport(resetPointer = true)
    }

    // Continuous adaptive UDP LAN/P2P + Cloud H.264 stream (60s keepalive)
    LaunchedEffect(hasPicture, streamMode, node.id, state.activeDisplayIndex) {
        slowConnect = false
        if (!hasPicture && streamMode != "manual") {
            delay(4500L)
            slowConnect = true
            reconnect++
        }
    }
    LaunchedEffect(streamMode, targetFps, node.id, state.activeDisplayIndex, state.wsConnected, reconnect) {
        if (streamMode == "manual") {
            onStopStream()
            return@LaunchedEffect
        }
        val (quality, maxWidth) = when (streamMode) {
            "uhd" -> 70 to 2560
            "hd" -> 58 to 1920
            "eco" -> 32 to 960
            else -> 42 to 1280
        }
        while (true) {
            onStartStream(targetFps, quality, maxWidth)
            delay(if (slowConnect && !hasPicture) 12_000L else 45_000L)
        }
    }

    DisposableEffect(node.id) {
        onDispose {
            scrollFlingJob?.cancel()
            scrollFlingJob = null
            panFlingJob?.cancel()
            panFlingJob = null
            if (dragLockActive || doubleTapDragging) {
                dragLockActive = false
                doubleTapDragging = false
                onSendInput(
                    ComputerUseActionDto(
                        action = "mouse_up",
                        display = latestDisplayIndex,
                        xNorm = viewportState.pointerX.toDouble().coerceIn(0.0, 1.0),
                        yNorm = viewportState.pointerY.toDouble().coerceIn(0.0, 1.0)
                    )
                )
            }
            pointerCoalescer.cancelPending()
            onStopStream()
        }
    }

    val activeDisplay = displays.firstOrNull { it.index == state.activeDisplayIndex }
        ?: displays.firstOrNull()

    val aspectRatio = remember(state.remoteScreenWidth, state.remoteScreenHeight, activeDisplay) {
        when {
            state.remoteScreenWidth > 0 && state.remoteScreenHeight > 0 ->
                (state.remoteScreenWidth.toFloat() / state.remoteScreenHeight.toFloat()).coerceIn(0.45f, 3.0f)
            activeDisplay != null && activeDisplay.width > 0 && activeDisplay.height > 0 ->
                (activeDisplay.width.toFloat() / activeDisplay.height.toFloat()).coerceIn(0.45f, 3.0f)
            else -> 16f / 10f
        }
    }

    val enterPortraitOverview: () -> Unit = {
        panFlingJob?.cancel()
        panFlingJob = null
        scrollFlingJob?.cancel()
        scrollFlingJob = null
        pendingPortraitFocusX = null
        portraitZoomMode = false
        viewportState.zoomScale = 1f
        viewportState.panOffset = Offset.Zero
    }

    val enterPortraitZoomAt: (Float) -> Unit = { focusXNorm ->
        panFlingJob?.cancel()
        panFlingJob = null
        val clampedX = focusXNorm.coerceIn(0f, 1f)
        if (!portraitZoomMode) {
            // Release drag lock if active when switching out of trackpad workbench
            if (dragLockActive) {
                dragLockActive = false
                pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                viewportState.finishPointerMotion(viewportState.pointerX, viewportState.pointerY)
            }
            portraitZoomMode = true
            pendingPortraitFocusX = clampedX
        } else {
            val targetScale = if (viewportState.zoomScale > 1.25f) viewportState.zoomScale else viewportState.computePortraitFillScale()
            val vw = viewportState.viewportSize.width.coerceAtLeast(1).toFloat()
            val maxPanX = ((viewportState.canvasSize.width * targetScale - vw) / 2f).coerceAtLeast(0f)
            val desiredPanX = (0.5f - clampedX) * 2f * maxPanX
            viewportState.zoomScale = targetScale
            viewportState.panOffset = viewportState.clampPan(Offset(desiredPanX, viewportState.panOffset.y), targetScale)
        }
    }

    val toggleZoom = {
        panFlingJob?.cancel()
        panFlingJob = null
        val curIsLandscape = viewportState.viewportSize.width > viewportState.viewportSize.height && !portraitZoomMode
        if (curIsLandscape) {
            if (viewportState.zoomScale > 1.1f) {
                viewportState.zoomScale = 1f
                viewportState.panOffset = Offset.Zero
                feedbackBanner = "画面 1:1 全景"
            } else {
                val s = 1.85f
                viewportState.zoomScale = s
                viewportState.panOffset = viewportState.clampPan(viewportState.panOffset, s)
                feedbackBanner = "画面已放大 1.8x"
            }
        } else if (portraitZoomMode || viewportState.zoomScale > 1.1f) {
            enterPortraitOverview()
            feedbackBanner = "全景工作台"
        } else {
            enterPortraitZoomAt(0.5f)
            feedbackBanner = "放大阅读（单指左右划看全屏）"
        }
    }

    androidx.activity.compose.BackHandler {
        when {
            showGestureSheet -> showGestureSheet = false
            showOpDrawer && drawerPage != "root" -> drawerPage = "root"
            showOpDrawer -> showOpDrawer = false
            showAppPanel -> showAppPanel = false
            showCommonPanel -> showCommonPanel = false
            showFuncGrid -> showFuncGrid = false
            showQuickInput -> showQuickInput = false
            portraitZoomMode || viewportState.zoomScale > 1.1f -> toggleZoom()
            else -> onBack()
        }
    }

    val remoteLogicalW = (activeDisplay?.width?.toFloat() ?: 0f).takeIf { it > 100f }
        ?: if (state.remoteScreenWidth > 0) state.remoteScreenWidth.toFloat().coerceIn(800f, 2560f) else 1440f
    val remoteLogicalH = (activeDisplay?.height?.toFloat() ?: 0f).takeIf { it > 100f }
        ?: (remoteLogicalW / aspectRatio).coerceIn(500f, 1600f)
    val latestRemoteLogicalW by rememberUpdatedState(remoteLogicalW)
    val latestRemoteLogicalH by rememberUpdatedState(remoteLogicalH)

    // Keep panOffset safely clamped whenever keyboard, trackpad, or display resolution changes viewport/canvas size
    LaunchedEffect(viewportState.viewportSize, viewportState.canvasSize) {
        if (viewportState.viewportSize.width > 1 && viewportState.canvasSize.width > 1) {
            if (viewportState.zoomScale <= 1.02f) {
                viewportState.panOffset = Offset.Zero
            } else {
                viewportState.panOffset = viewportState.clampPan(viewportState.panOffset, viewportState.zoomScale)
            }
        }
    }

    // Shared Mac Desktop Canvas composable:
    // - Direct Screen Touch (default):
    //   * Single tap ANYWHERE in the viewport (including zoomed top/bottom edges in Portrait!) = 0ms instant left click
    //   * Fast 2nd tap within 280ms = native Mac double_click
    //   * Long press = haptic right click
    //   * Portrait 1-finger swipe (vertical / horizontal / 2D) = zoom-compensated 1:1 remote page scroll + natural inertia (NEVER pans canvas!)
    //   * Portrait 2-finger pinch / drag = smooth focal-point 1x..4.5x zoom & canvas pan (strictly isolated from 1-finger page scroll!)
    //   * Landscape 1-finger drag at 1x = real mouse_down -> adaptive 8~14ms coalesced relative-delta mouse_drag -> exact final mouse_up + 120Hz local prediction!
    //   * Landscape 1-finger drag when zoomed = zero-recomposition 120fps GPU pan + natural damped momentum
    //   * Landscape 2-finger pinch = smooth focal-point 1x..4.5x zoom & pan; 2-finger vertical slide = silky trackpad scroll
    // - Mouse Pointer mode:
    //   * 1-finger drag drives 120Hz locally predicted cursor + adaptive 8~14ms coalesced relative-delta move/drag + exact lift sync
    val desktopCanvas: @Composable (Modifier, Boolean) -> Unit = { boxMod, isPortrait ->
        BoxWithConstraints(
            modifier = boxMod
                .background(Color.Black)
                .clipToBounds()
                .onSizeChanged { viewportState.viewportSize = it }
                .pointerInput(isPortrait, pointerMode, viewOnlyMode, state.activeDisplayIndex, hasPicture) {
                    if (!hasPicture) return@pointerInput
                    val touchSlop = viewConfiguration.touchSlop
                    val portraitScrollSlopPx = maxOf(touchSlop, PORTRAIT_SCROLL_SLOP_DP.dp.toPx())
                    val landscapeDirectDragSlopPx = maxOf(touchSlop * 1.25f, REMOTE_LANDSCAPE_DIRECT_DRAG_SLOP_MIN_DP.dp.toPx())
                    val doubleTapDragSlopPx = maxOf(touchSlop, REMOTE_DOUBLE_TAP_DRAG_SLOP_MIN_DP.dp.toPx())
                    val doubleTapTouchRadiusPx = if (pointerMode) {
                        REMOTE_TRACKPAD_DOUBLE_TAP_RADIUS_DP.dp.toPx()
                    } else {
                        REMOTE_DIRECT_DOUBLE_TAP_RADIUS_DP.dp.toPx()
                    }
                    val longPressTimeoutMs = viewConfiguration.longPressTimeoutMillis
                    awaitEachGesture {
                        val firstDown = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
                        scrollFlingJob?.cancel()
                        scrollFlingJob = null
                        panFlingJob?.cancel()
                        panFlingJob = null

                        val downTimeMs = firstDown.uptimeMillis
                        val downWallMs = System.currentTimeMillis()
                        var lastMoveWallMs = downWallMs
                        val velocityTracker = VelocityTracker()
                        velocityTracker.addPosition(firstDown.uptimeMillis, firstDown.position)

                        var movedPointer = false
                        var directDragging = false
                        var localDoubleTapDrag = false
                        var zoomPanning = false
                        var portraitScrolling = false
                        var scrollAxis = PortraitScrollAxis.NONE
                        var longPressGuarded = false
                        var zoomSession = false
                        var threeFingerSession = false
                        var threeFingerFired = false
                        var threeFingerPan = Offset.Zero
                        var maxPressedCount = 1
                        var twoFingerCentroid = Offset.Unspecified
                        var scrollAccumX = 0f
                        var scrollAccumY = 0f
                        var recordedScrollH = false
                        var recordedScrollV = false
                        var scrollRemPtsX = 0f
                        var scrollRemPtsY = 0f
                        var panAccum = Offset.Zero
                        var zoomAccum = 1f
                        var pastTouchSlop = false
                        var lastScrollEmitMs = 0L
                        var lastDragNorm = Offset(0.5f, 0.5f)
                        val threeFingerThresholdPx = 54.dp.toPx()

                        fun toNorm(pos: Offset): Offset = viewportState.toNorm(pos, size)

                        val downNorm = toNorm(firstDown.position)
                        val downPointerNorm = if (pointerMode) {
                            Offset(viewportState.pointerX, viewportState.pointerY)
                        } else {
                            downNorm
                        }

                        // Detect MacBook-style Double-Tap & Hold Drag on canvas (2nd press lands cleanly near last tap)
                        val gCfgInit = latestGestureCfg
                        val doubleTapDragCandidate = gCfgInit.gesturesEnabled &&
                            gCfgInit.doubleTapDragEnabled &&
                            !viewOnlyMode &&
                            canvasTapClassifier.isDoubleTapDragCandidate(
                                nowMs = downWallMs,
                                touchPos = firstDown.position,
                                pointerNorm = downPointerNorm,
                                maxTouchDistPx = doubleTapTouchRadiusPx,
                                isPointerRelative = pointerMode
                            )

                        fun flushPortraitScroll(forceTail: Boolean) {
                            val dyUnits = if (forceTail && abs(scrollRemPtsY) >= REMOTE_SCROLL_PX_PER_UNIT * 0.45f) {
                                (scrollRemPtsY / REMOTE_SCROLL_PX_PER_UNIT).roundToInt()
                                    .let { if (it == 0) sign(scrollRemPtsY).toInt() else it }
                                    .coerceIn(-REMOTE_SCROLL_MAX_UNITS_PER_TICK, REMOTE_SCROLL_MAX_UNITS_PER_TICK)
                            } else {
                                (scrollRemPtsY / REMOTE_SCROLL_PX_PER_UNIT).toInt()
                                    .coerceIn(-REMOTE_SCROLL_MAX_UNITS_PER_TICK, REMOTE_SCROLL_MAX_UNITS_PER_TICK)
                            }
                            val dxUnits = if (forceTail && abs(scrollRemPtsX) >= REMOTE_SCROLL_PX_PER_UNIT * 0.45f) {
                                (scrollRemPtsX / REMOTE_SCROLL_PX_PER_UNIT).roundToInt()
                                    .let { if (it == 0) sign(scrollRemPtsX).toInt() else it }
                                    .coerceIn(-REMOTE_SCROLL_MAX_UNITS_PER_TICK, REMOTE_SCROLL_MAX_UNITS_PER_TICK)
                            } else {
                                (scrollRemPtsX / REMOTE_SCROLL_PX_PER_UNIT).toInt()
                                    .coerceIn(-REMOTE_SCROLL_MAX_UNITS_PER_TICK, REMOTE_SCROLL_MAX_UNITS_PER_TICK)
                            }
                            if (dyUnits != 0 || dxUnits != 0) {
                                scrollRemPtsY = if (forceTail) 0f else (scrollRemPtsY - dyUnits * REMOTE_SCROLL_PX_PER_UNIT)
                                scrollRemPtsX = if (forceTail) 0f else (scrollRemPtsX - dxUnits * REMOTE_SCROLL_PX_PER_UNIT)
                                sendScrollAt(dyUnits, downNorm.x.toDouble(), downNorm.y.toDouble(), dxUnits)
                                if (dxUnits != 0 && !recordedScrollH) {
                                    recordedScrollH = true
                                    latestOnRecordUsage("scroll_h", "canvas")
                                }
                                if (dyUnits != 0 && !recordedScrollV) {
                                    recordedScrollV = true
                                    latestOnRecordUsage("scroll_v", "canvas")
                                }
                                lastScrollEmitMs = System.currentTimeMillis()
                            }
                        }

                        try {
                            do {
                                val event = awaitPointerEvent(PointerEventPass.Initial)
                                val pressedCount = event.changes.count { it.pressed }
                                if (pressedCount > maxPressedCount) maxPressedCount = pressedCount
                                if (pressedCount == 0) {
                                    if ((portraitScrolling || zoomPanning) && !zoomSession && !threeFingerSession) {
                                        event.changes.firstOrNull()?.let { upCh ->
                                            upCh.historical.forEach { h ->
                                                velocityTracker.addPosition(h.uptimeMillis, h.position)
                                            }
                                            velocityTracker.addPosition(upCh.uptimeMillis, upCh.position)
                                        }
                                    }
                                    if (pastTouchSlop || zoomSession || threeFingerSession || portraitScrolling) {
                                        event.changes.forEach { it.consume() }
                                    }
                                    break
                                }

                                // 3-Finger Mac Trackpad Gestures (Up/Down/Left/Right + 3-Finger Tap) on Canvas
                                val activeGCfg = latestGestureCfg
                                if ((pressedCount >= 3 || threeFingerSession) && activeGCfg.gesturesEnabled && activeGCfg.threeFingerEnabled) {
                                    if (!threeFingerSession) {
                                        canvasTapClassifier.reset()
                                        if (directDragging) {
                                            pointerCoalescer.flushAndFinishDrag(lastDragNorm.x, lastDragNorm.y)
                                            viewportState.finishPointerMotion(lastDragNorm.x, lastDragNorm.y)
                                            directDragging = false
                                        }
                                        if (movedPointer) {
                                            if (localDoubleTapDrag) {
                                                pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                                            } else {
                                                val act = if (latestDragLockActive) "mouse_drag" else "move"
                                                pointerCoalescer.flushAndFinishMove(viewportState.pointerX, viewportState.pointerY, act)
                                            }
                                            viewportState.finishPointerMotion(viewportState.pointerX, viewportState.pointerY)
                                            movedPointer = false
                                        }
                                        if (localDoubleTapDrag) {
                                            localDoubleTapDrag = false
                                            doubleTapDragging = false
                                        }
                                        zoomPanning = false
                                        portraitScrolling = false
                                        threeFingerSession = true
                                        zoomSession = true
                                    }
                                    if (pressedCount >= 3 && !threeFingerFired) {
                                        val pChange3 = event.calculatePan()
                                        threeFingerPan += pChange3
                                        if (threeFingerPan.getDistance() >= threeFingerThresholdPx) {
                                            threeFingerFired = true
                                            pastTouchSlop = true
                                            val chosenAction = if (abs(threeFingerPan.y) >= abs(threeFingerPan.x)) {
                                                if (threeFingerPan.y < 0f) activeGCfg.threeFingerUp else activeGCfg.threeFingerDown
                                            } else {
                                                if (threeFingerPan.x < 0f) activeGCfg.threeFingerLeft else activeGCfg.threeFingerRight
                                            }
                                            latestTriggerGestureAction(chosenAction, "gesture")
                                        }
                                    }
                                    // Consume ALL changes (including intermediate finger lifts) so detectTapGestures never fires a spurious 1-finger click/long-press
                                    event.changes.forEach { it.consume() }
                                    continue
                                }

                                if (pressedCount >= 2) {
                                    canvasTapClassifier.reset()
                                    if (directDragging) {
                                        pointerCoalescer.flushAndFinishDrag(lastDragNorm.x, lastDragNorm.y)
                                        viewportState.finishPointerMotion(lastDragNorm.x, lastDragNorm.y)
                                        directDragging = false
                                    }
                                    if (movedPointer) {
                                        if (localDoubleTapDrag) {
                                            pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                                        } else {
                                            val act = if (latestDragLockActive) "mouse_drag" else "move"
                                            pointerCoalescer.flushAndFinishMove(viewportState.pointerX, viewportState.pointerY, act)
                                        }
                                        viewportState.finishPointerMotion(viewportState.pointerX, viewportState.pointerY)
                                        movedPointer = false
                                    }
                                    if (localDoubleTapDrag) {
                                        localDoubleTapDrag = false
                                        doubleTapDragging = false
                                    }
                                    zoomPanning = false
                                    if (portraitScrolling) {
                                        portraitScrolling = false
                                        scrollAxis = PortraitScrollAxis.NONE
                                        scrollRemPtsX = 0f
                                        scrollRemPtsY = 0f
                                    }
                                    // Immediately lock into 2-finger session so lifting one finger never triggers 1-finger scroll/tap
                                    zoomSession = true
                                    val cNow = event.calculateCentroid(useCurrent = true)
                                    if (cNow != Offset.Unspecified) twoFingerCentroid = cNow
                                    val zChange = event.calculateZoom()
                                    val pChange = event.calculatePan()
                                    if (!pastTouchSlop) {
                                        zoomAccum *= zChange
                                        panAccum += pChange
                                        val centroidSize = event.calculateCentroidSize(useCurrent = false)
                                        val zoomMotion = abs(1f - zoomAccum) * centroidSize
                                        if (zoomMotion > touchSlop || panAccum.getDistance() > touchSlop) {
                                            pastTouchSlop = true
                                        }
                                    }
                                    if (pastTouchSlop) {
                                        if (isPortrait) {
                                            // Portrait: 2-finger pinch smoothly transitions between Overview (1x) and Zoomed Reading (1.1x..4.5x)
                                            val oldScale = viewportState.zoomScale
                                            val nextScale = (oldScale * zChange).coerceIn(1f, 4.5f)
                                            val oldCentroid = event.calculateCentroid(useCurrent = false)
                                            val newCentroid = event.calculateCentroid(useCurrent = true)
                                            if (nextScale <= 1.03f) {
                                                viewportState.zoomScale = 1f
                                                viewportState.panOffset = Offset.Zero
                                            } else {
                                                if (!portraitZoomMode && nextScale > 1.08f) {
                                                    portraitZoomMode = true
                                                    pendingPortraitFocusX = null
                                                }
                                                viewportState.panOffset = viewportState.computePinchPan(
                                                    oldScale = oldScale,
                                                    newScale = nextScale,
                                                    oldCentroid = oldCentroid,
                                                    newCentroid = newCentroid,
                                                    fallbackPanDelta = pChange
                                                )
                                                viewportState.zoomScale = nextScale
                                            }
                                        } else {
                                            val isPinching = abs(1f - zChange) > 0.016f || viewportState.zoomScale > 1.05f
                                            val allowHScroll = activeGCfg.gesturesEnabled && activeGCfg.twoFingerOmniScroll
                                            val isScrollGesture = !isPinching && !viewOnlyMode &&
                                                (allowHScroll || abs(pChange.y) > abs(pChange.x) * 1.15f)
                                            if (isScrollGesture) {
                                                // Smooth proportional 2-finger omni-directional scroll (Landscape, frame-aligned >=16ms)
                                                scrollAccumY += pChange.y
                                                if (allowHScroll) scrollAccumX += pChange.x
                                                val nowMs = System.currentTimeMillis()
                                                if ((abs(scrollAccumY) >= 12f || abs(scrollAccumX) >= 12f) && nowMs - lastScrollEmitMs >= 16L) {
                                                    val dy = (scrollAccumY / 10f).roundToInt().coerceIn(-12, 12)
                                                    val dx = if (allowHScroll) (scrollAccumX / 10f).roundToInt().coerceIn(-12, 12) else 0
                                                    if (dy != 0 || dx != 0) {
                                                        val scrollNorm = if (pointerMode) {
                                                            Offset(viewportState.pointerX, viewportState.pointerY)
                                                        } else {
                                                            val c = event.calculateCentroid(useCurrent = true)
                                                            if (c != Offset.Unspecified) toNorm(c) else Offset(viewportState.pointerX, viewportState.pointerY)
                                                        }
                                                        sendScrollAt(dy, scrollNorm.x.toDouble(), scrollNorm.y.toDouble(), dx)
                                                        if (dx != 0 && !recordedScrollH) {
                                                            recordedScrollH = true
                                                            latestOnRecordUsage("scroll_h", "gesture")
                                                        }
                                                        if (dy != 0 && !recordedScrollV) {
                                                            recordedScrollV = true
                                                            latestOnRecordUsage("scroll_v", "gesture")
                                                        }
                                                        lastScrollEmitMs = nowMs
                                                    }
                                                    if (dy != 0) scrollAccumY = 0f
                                                    if (dx != 0) scrollAccumX = 0f
                                                }
                                            } else {
                                                val oldScale = viewportState.zoomScale
                                                val nextScale = (oldScale * zChange).coerceIn(1f, 4.5f)
                                                val oldCentroid = event.calculateCentroid(useCurrent = false)
                                                val newCentroid = event.calculateCentroid(useCurrent = true)
                                                if (nextScale <= 1.02f) {
                                                    viewportState.zoomScale = 1f
                                                    viewportState.panOffset = Offset.Zero
                                                } else {
                                                    viewportState.panOffset = viewportState.computePinchPan(
                                                        oldScale = oldScale,
                                                        newScale = nextScale,
                                                        oldCentroid = oldCentroid,
                                                        newCentroid = newCentroid,
                                                        fallbackPanDelta = pChange
                                                    )
                                                    viewportState.zoomScale = nextScale
                                                }
                                            }
                                        }
                                    }
                                    // Consume ALL changes once 2+ fingers touch down so detectTapGestures cleanly cancels instead of firing a 1-finger click on finger lift
                                    event.changes.forEach { it.consume() }
                                } else if (zoomSession) {
                                    // Consume remaining single-finger lift/move after a 2-finger gesture ends
                                    event.changes.forEach { it.consume() }
                                } else {
                                    val change = event.changes.firstOrNull { it.pressed } ?: continue
                                    val delta = change.position - change.previousPosition
                                    if (delta != Offset.Zero) {
                                        lastMoveWallMs = System.currentTimeMillis()
                                        change.historical.forEach { h ->
                                            velocityTracker.addPosition(h.uptimeMillis, h.position)
                                        }
                                        velocityTracker.addPosition(change.uptimeMillis, change.position)

                                        var justEnteredSlop = false
                                        if (!pastTouchSlop) {
                                            panAccum += delta
                                            if (doubleTapDragCandidate && panAccum.getDistance() > doubleTapDragSlopPx) {
                                                pastTouchSlop = true
                                                justEnteredSlop = true
                                                canvasTapClassifier.reset()
                                                localDoubleTapDrag = true
                                                doubleTapDragging = true
                                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                                latestOnRecordUsage("double_tap_drag", "gesture")
                                                showGestureHud("双击按住拖拽中")
                                                if (!pointerMode) {
                                                    directDragging = true
                                                    lastDragNorm = downNorm
                                                    viewportState.beginPointerMotion(
                                                        startX = downNorm.x,
                                                        startY = downNorm.y,
                                                        isDrag = true,
                                                        uptimeMs = firstDown.uptimeMillis
                                                    )
                                                    pointerCoalescer.emitDiscrete(
                                                        "mouse_down",
                                                        downNorm.x.toDouble(),
                                                        downNorm.y.toDouble()
                                                    )
                                                } else {
                                                    movedPointer = true
                                                    viewportState.beginPointerMotion(
                                                        startX = viewportState.pointerX,
                                                        startY = viewportState.pointerY,
                                                        isDrag = true,
                                                        uptimeMs = firstDown.uptimeMillis
                                                    )
                                                    pointerCoalescer.emitDiscrete(
                                                        "mouse_down",
                                                        viewportState.pointerX.toDouble(),
                                                        viewportState.pointerY.toDouble()
                                                    )
                                                }
                                            } else if (isPortrait && !pointerMode && !viewOnlyMode) {
                                                if (!longPressGuarded && (change.uptimeMillis - downTimeMs) >= longPressTimeoutMs) {
                                                    longPressGuarded = true
                                                }
                                                val panDist = panAccum.getDistance()
                                                val vw = viewportState.viewportSize.width.coerceAtLeast(1).toFloat()
                                                val vh = viewportState.viewportSize.height.coerceAtLeast(1).toFloat()
                                                val maxPanX = ((viewportState.canvasSize.width * viewportState.zoomScale - vw) / 2f).coerceAtLeast(0f)
                                                val maxPanY = ((viewportState.canvasSize.height * viewportState.zoomScale - vh) / 2f).coerceAtLeast(0f)
                                                val ax = abs(panAccum.x)
                                                val ay = abs(panAccum.y)
                                                // Smart axis-aware Portrait gesture:
                                                // - Deeply zoomed (overflows vertically): 1-finger pans 2D freely like iOS Photos (triggers at touchSlop)
                                                // - Readable height-fit (overflows horizontally only): horizontal swipe pans Mac Left<->Right at 120Hz; vertical swipe scrolls Mac page 1:1!
                                                val shouldPanViewport = viewportState.zoomScale > 1.04f && (
                                                    maxPanY > 10f || (maxPanX > 10f && ax > ay * 0.92f)
                                                )
                                                val panTapGuardSlop = maxOf(touchSlop, 12.dp.toPx())
                                                val effectiveSlop = if (shouldPanViewport) panTapGuardSlop else portraitScrollSlopPx
                                                if (!longPressGuarded && panDist >= effectiveSlop) {
                                                    pastTouchSlop = true
                                                    canvasTapClassifier.reset()
                                                    if (shouldPanViewport) {
                                                        zoomPanning = true
                                                        val dist = panDist.coerceAtLeast(0.001f)
                                                        val excess = panAccum * ((dist - effectiveSlop) / dist).coerceAtLeast(0f)
                                                        if (excess != Offset.Zero) {
                                                            viewportState.panOffset = viewportState.clampPan(
                                                                viewportState.panOffset + excess,
                                                                viewportState.zoomScale
                                                            )
                                                        }
                                                        change.consume()
                                                        continue
                                                    }

                                                    portraitScrolling = true
                                                    scrollAxis = when {
                                                        ay >= ax * PORTRAIT_SCROLL_AXIS_LOCK_RATIO -> PortraitScrollAxis.VERTICAL
                                                        ax >= ay * PORTRAIT_SCROLL_AXIS_LOCK_RATIO -> PortraitScrollAxis.HORIZONTAL
                                                        else -> PortraitScrollAxis.FREE
                                                    }
                                                    viewportState.snapPointerExact(downNorm.x, downNorm.y)
                                                    val initPts = viewportDeltaToRemotePoints(
                                                        deltaPx = panAccum,
                                                        canvasSize = viewportState.canvasSize,
                                                        zoomScale = viewportState.zoomScale,
                                                        remoteLogicalW = latestRemoteLogicalW,
                                                        remoteLogicalH = latestRemoteLogicalH
                                                    )
                                                    if (scrollAxis != PortraitScrollAxis.HORIZONTAL) scrollRemPtsY += initPts.y
                                                    if (scrollAxis != PortraitScrollAxis.VERTICAL) scrollRemPtsX += initPts.x
                                                    flushPortraitScroll(forceTail = false)
                                                    change.consume()
                                                    continue
                                                }
                                            } else {
                                                val isLandscapeDirectDrag = !isPortrait && !pointerMode && viewportState.zoomScale <= 1.04f && !viewOnlyMode
                                                val moveThresholdPx = if (isLandscapeDirectDrag) landscapeDirectDragSlopPx else touchSlop
                                                if (panAccum.getDistance() > moveThresholdPx) {
                                                    pastTouchSlop = true
                                                    justEnteredSlop = true
                                                    canvasTapClassifier.reset()
                                                    if (isLandscapeDirectDrag) {
                                                        directDragging = true
                                                        lastDragNorm = downNorm
                                                        viewportState.beginPointerMotion(
                                                            startX = downNorm.x,
                                                            startY = downNorm.y,
                                                            isDrag = true,
                                                            uptimeMs = firstDown.uptimeMillis
                                                        )
                                                        pointerCoalescer.emitDiscrete(
                                                            "mouse_down",
                                                            downNorm.x.toDouble(),
                                                            downNorm.y.toDouble()
                                                        )
                                                    } else if (pointerMode && !viewOnlyMode) {
                                                        movedPointer = true
                                                        viewportState.beginPointerMotion(
                                                            startX = viewportState.pointerX,
                                                            startY = viewportState.pointerY,
                                                            isDrag = latestDragLockActive,
                                                            uptimeMs = firstDown.uptimeMillis
                                                        )
                                                    } else if (viewportState.zoomScale > 1.04f && (!isPortrait || viewOnlyMode)) {
                                                        zoomPanning = true
                                                        // Apply post-slop excess smoothly so pan never feels sticky on start
                                                        val dist = panAccum.getDistance().coerceAtLeast(0.001f)
                                                        val excess = panAccum * ((dist - touchSlop) / dist).coerceAtLeast(0f)
                                                        if (excess != Offset.Zero) {
                                                            viewportState.panOffset = viewportState.clampPan(
                                                                viewportState.panOffset + excess,
                                                                viewportState.zoomScale
                                                            )
                                                        }
                                                    }
                                                }
                                            }
                                        }

                                        if (pastTouchSlop) {
                                            val nowMs = System.currentTimeMillis()
                                            if (portraitScrolling && !viewOnlyMode) {
                                                val pts = viewportDeltaToRemotePoints(
                                                    deltaPx = delta,
                                                    canvasSize = viewportState.canvasSize,
                                                    zoomScale = viewportState.zoomScale,
                                                    remoteLogicalW = latestRemoteLogicalW,
                                                    remoteLogicalH = latestRemoteLogicalH
                                                )
                                                if (scrollAxis != PortraitScrollAxis.HORIZONTAL) scrollRemPtsY += pts.y
                                                if (scrollAxis != PortraitScrollAxis.VERTICAL) scrollRemPtsX += pts.x
                                                if (nowMs - lastScrollEmitMs >= REMOTE_SCROLL_EMIT_INTERVAL_MS) {
                                                    flushPortraitScroll(forceTail = false)
                                                }
                                                change.consume()
                                            } else if (pointerMode && !viewOnlyMode) {
                                                val w = (viewportState.canvasSize.width.coerceAtLeast(1).toFloat() * viewportState.zoomScale)
                                                val h = (viewportState.canvasSize.height.coerceAtLeast(1).toFloat() * viewportState.zoomScale)
                                                val startX = viewportState.pointerX
                                                val startY = viewportState.pointerY
                                                if (justEnteredSlop) {
                                                    val dist = panAccum.getDistance().coerceAtLeast(0.001f)
                                                    val effDeltaPx = panAccum * ((dist - touchSlop) / dist).coerceAtLeast(0f)
                                                    val nextX = (startX + (effDeltaPx.x * 1.35f) / w).coerceIn(0f, 1f)
                                                    val nextY = (startY + (effDeltaPx.y * 1.35f) / h).coerceIn(0f, 1f)
                                                    viewportState.onPointerSample(nextX, nextY, change.uptimeMillis)
                                                } else {
                                                    var prevPos = change.previousPosition
                                                    var curX = startX
                                                    var curY = startY
                                                    for (hist in change.historical) {
                                                        val hd = hist.position - prevPos
                                                        prevPos = hist.position
                                                        if (hd != Offset.Zero) {
                                                            curX = (curX + (hd.x * 1.35f) / w).coerceIn(0f, 1f)
                                                            curY = (curY + (hd.y * 1.35f) / h).coerceIn(0f, 1f)
                                                            viewportState.onPointerSample(curX, curY, hist.uptimeMillis)
                                                        }
                                                    }
                                                    val tail = change.position - prevPos
                                                    if (tail != Offset.Zero) {
                                                        curX = (curX + (tail.x * 1.35f) / w).coerceIn(0f, 1f)
                                                        curY = (curY + (tail.y * 1.35f) / h).coerceIn(0f, 1f)
                                                        viewportState.onPointerSample(curX, curY, change.uptimeMillis)
                                                    }
                                                }
                                                val nextX = viewportState.pointerX
                                                val nextY = viewportState.pointerY
                                                val dxNorm = nextX - startX
                                                val dyNorm = nextY - startY
                                                viewportState.autoFollowCursorInViewport(nextX, nextY)
                                                movedPointer = true
                                                if (dxNorm != 0f || dyNorm != 0f) {
                                                    pointerCoalescer.enqueueContinuous(
                                                        action = if (latestDragLockActive || localDoubleTapDrag) "mouse_drag" else "move",
                                                        xNorm = nextX,
                                                        yNorm = nextY,
                                                        dxNorm = dxNorm,
                                                        dyNorm = dyNorm,
                                                        nowNanos = System.nanoTime()
                                                    )
                                                }
                                                change.consume()
                                            } else if (directDragging) {
                                                for (hist in change.historical) {
                                                    val hn = toNorm(hist.position)
                                                    viewportState.onPointerSample(hn.x, hn.y, hist.uptimeMillis)
                                                }
                                                val n = toNorm(change.position)
                                                val dxNorm = n.x - lastDragNorm.x
                                                val dyNorm = n.y - lastDragNorm.y
                                                lastDragNorm = n
                                                viewportState.onPointerSample(n.x, n.y, change.uptimeMillis)
                                                if (dxNorm != 0f || dyNorm != 0f) {
                                                    pointerCoalescer.enqueueContinuous(
                                                        action = "mouse_drag",
                                                        xNorm = n.x,
                                                        yNorm = n.y,
                                                        dxNorm = dxNorm,
                                                        dyNorm = dyNorm,
                                                        nowNanos = System.nanoTime()
                                                    )
                                                }
                                                change.consume()
                                            } else if (zoomPanning && viewportState.zoomScale > 1.04f) {
                                                if (!justEnteredSlop) {
                                                    viewportState.panOffset = viewportState.clampPan(
                                                        viewportState.panOffset + delta,
                                                        viewportState.zoomScale
                                                    )
                                                }
                                                change.consume()
                                            }
                                        }
                                    }
                                }
                            } while (event.changes.any { it.pressed })

                            // If user pinched all the way back to 1x in Portrait zoomed mode, return cleanly to Overview Workbench
                            if (isPortrait && zoomSession && portraitZoomMode && viewportState.zoomScale <= 1.04f) {
                                portraitZoomMode = false
                                pendingPortraitFocusX = null
                                viewportState.zoomScale = 1f
                                viewportState.panOffset = Offset.Zero
                            }

                            // 3-Finger Tap & 2-Finger Tap Right-Click on Canvas (must be a clean tap without drag/zoom)
                            val postGCfg = latestGestureCfg
                            val gestureDurationMs = System.currentTimeMillis() - downWallMs
                            if (threeFingerSession && !threeFingerFired && !pastTouchSlop && gestureDurationMs <= 460L &&
                                postGCfg.gesturesEnabled && postGCfg.threeFingerEnabled
                            ) {
                                latestTriggerGestureAction(postGCfg.threeFingerTap, "gesture")
                            } else if (!threeFingerSession && maxPressedCount == 2 && !pastTouchSlop && gestureDurationMs <= 460L &&
                                postGCfg.gesturesEnabled && postGCfg.twoFingerTapRightClick && !viewOnlyMode
                            ) {
                                val rNorm = if (pointerMode) {
                                    Offset(viewportState.pointerX, viewportState.pointerY)
                                } else if (twoFingerCentroid != Offset.Unspecified) {
                                    toNorm(twoFingerCentroid)
                                } else {
                                    downNorm
                                }
                                if (!pointerMode) {
                                    viewportState.snapPointerExact(rNorm.x, rNorm.y)
                                    viewportState.tapRippleNorm = rNorm
                                }
                                haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                sendMouseAt("right_click", rNorm.x.toDouble(), rNorm.y.toDouble())
                                latestOnRecordUsage("right_click", "gesture")
                                showGestureHud("双指右键")
                            }

                            if (directDragging) {
                                pointerCoalescer.flushAndFinishDrag(lastDragNorm.x, lastDragNorm.y)
                                viewportState.finishPointerMotion(lastDragNorm.x, lastDragNorm.y)
                                directDragging = false
                                if (localDoubleTapDrag) {
                                    localDoubleTapDrag = false
                                    doubleTapDragging = false
                                }
                            } else if (portraitScrolling && !zoomSession && !viewOnlyMode) {
                                flushPortraitScroll(forceTail = true)
                                val recentlyMoved = (System.currentTimeMillis() - lastMoveWallMs) <= PORTRAIT_FLING_IDLE_CUTOFF_MS
                                if (recentlyMoved) {
                                    val rawVel = velocityTracker.calculateVelocity()
                                    val velPx = Offset(
                                        x = if (rawVel.x.isFinite()) rawVel.x else 0f,
                                        y = if (rawVel.y.isFinite()) rawVel.y else 0f
                                    )
                                    val remoteVel = viewportDeltaToRemotePoints(
                                        deltaPx = velPx,
                                        canvasSize = viewportState.canvasSize,
                                        zoomScale = viewportState.zoomScale,
                                        remoteLogicalW = latestRemoteLogicalW,
                                        remoteLogicalH = latestRemoteLogicalH
                                    )
                                    var vx = if (scrollAxis == PortraitScrollAxis.VERTICAL) 0f else remoteVel.x
                                    var vy = if (scrollAxis == PortraitScrollAxis.HORIZONTAL) 0f else remoteVel.y
                                    val speed = hypot(vx, vy)
                                    if (speed >= PORTRAIT_FLING_MIN_SPEED_PTS) {
                                        if (speed > PORTRAIT_FLING_MAX_SPEED_PTS) {
                                            val cap = PORTRAIT_FLING_MAX_SPEED_PTS / speed
                                            vx *= cap
                                            vy *= cap
                                        }
                                        val anchorX = downNorm.x.toDouble()
                                        val anchorY = downNorm.y.toDouble()
                                        scrollFlingJob?.cancel()
                                        scrollFlingJob = remoteScope.launch {
                                            var curVx = vx
                                            var curVy = vy
                                            var remX = 0f
                                            var remY = 0f
                                            var elapsed = 0L
                                            val dtSec = PORTRAIT_FLING_TICK_MS / 1000f
                                            while (elapsed < PORTRAIT_FLING_MAX_DURATION_MS &&
                                                hypot(curVx, curVy) >= PORTRAIT_FLING_STOP_SPEED_PTS
                                            ) {
                                                delay(PORTRAIT_FLING_TICK_MS)
                                                elapsed += PORTRAIT_FLING_TICK_MS
                                                remX += curVx * dtSec
                                                remY += curVy * dtSec
                                                val dyU = (remY / REMOTE_SCROLL_PX_PER_UNIT).toInt()
                                                    .coerceIn(-REMOTE_SCROLL_MAX_UNITS_PER_TICK, REMOTE_SCROLL_MAX_UNITS_PER_TICK)
                                                val dxU = (remX / REMOTE_SCROLL_PX_PER_UNIT).toInt()
                                                    .coerceIn(-REMOTE_SCROLL_MAX_UNITS_PER_TICK, REMOTE_SCROLL_MAX_UNITS_PER_TICK)
                                                if (dyU != 0 || dxU != 0) {
                                                    remY -= dyU * REMOTE_SCROLL_PX_PER_UNIT
                                                    remX -= dxU * REMOTE_SCROLL_PX_PER_UNIT
                                                    sendScrollAt(dyU, anchorX, anchorY, dxU)
                                                }
                                                curVx *= PORTRAIT_FLING_DECAY_PER_TICK
                                                curVy *= PORTRAIT_FLING_DECAY_PER_TICK
                                            }
                                        }
                                    }
                                }
                            } else if (movedPointer && !zoomSession && !viewOnlyMode) {
                                if (localDoubleTapDrag) {
                                    pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                                    localDoubleTapDrag = false
                                    doubleTapDragging = false
                                } else {
                                    val act = if (latestDragLockActive) "mouse_drag" else "move"
                                    pointerCoalescer.flushAndFinishMove(viewportState.pointerX, viewportState.pointerY, act)
                                }
                                viewportState.finishPointerMotion(viewportState.pointerX, viewportState.pointerY)
                                movedPointer = false
                            } else if (zoomPanning && !zoomSession && viewportState.zoomScale > 1.04f) {
                                // Silky frame-synced GPU pan deceleration after zoomed 1-finger flick
                                val recentlyMoved = (System.currentTimeMillis() - lastMoveWallMs) <= 100L
                                if (recentlyMoved) {
                                    val rawVel = velocityTracker.calculateVelocity()
                                    var vx = if (rawVel.x.isFinite()) rawVel.x else 0f
                                    var vy = if (rawVel.y.isFinite()) rawVel.y else 0f
                                    val speed = hypot(vx, vy)
                                    if (speed >= PAN_FLING_MIN_SPEED_PX) {
                                        if (speed > PAN_FLING_MAX_SPEED_PX) {
                                            val cap = PAN_FLING_MAX_SPEED_PX / speed
                                            vx *= cap
                                            vy *= cap
                                        }
                                        panFlingJob?.cancel()
                                        panFlingJob = remoteScope.launch {
                                            var curVx = vx
                                            var curVy = vy
                                            var prevNanos = 0L
                                            while (hypot(curVx, curVy) >= PAN_FLING_STOP_SPEED_PX &&
                                                viewportState.zoomScale > 1.02f
                                            ) {
                                                val keepGoing = withFrameNanos { frameNanos ->
                                                    val dtSec = if (prevNanos > 0L) {
                                                        ((frameNanos - prevNanos) / 1_000_000_000f).coerceIn(0.001f, 0.034f)
                                                    } else {
                                                        0.016f
                                                    }
                                                    prevNanos = frameNanos
                                                    val curPan = viewportState.panOffset
                                                    val nextPan = viewportState.clampPan(
                                                        Offset(curPan.x + curVx * dtSec, curPan.y + curVy * dtSec),
                                                        viewportState.zoomScale
                                                    )
                                                    viewportState.panOffset = nextPan
                                                    val decay = exp(-PAN_FLING_DECAY_PER_SEC * dtSec)
                                                    curVx *= decay
                                                    curVy *= decay
                                                    val movedX = abs(nextPan.x - curPan.x) > 0.1f
                                                    val movedY = abs(nextPan.y - curPan.y) > 0.1f
                                                    if (!movedX) curVx = 0f
                                                    if (!movedY) curVy = 0f
                                                    movedX || movedY
                                                }
                                                if (!keepGoing) break
                                            }
                                        }
                                    }
                                }
                            }
                        } finally {
                            // Safety guard: never leave macOS mouse button held down if rotation/navigation interrupts a drag
                            if (directDragging) {
                                pointerCoalescer.flushAndFinishDrag(lastDragNorm.x, lastDragNorm.y)
                                viewportState.finishPointerMotion(lastDragNorm.x, lastDragNorm.y)
                            } else if (movedPointer) {
                                if (localDoubleTapDrag) {
                                    pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                                } else {
                                    val act = if (latestDragLockActive) "mouse_drag" else "move"
                                    pointerCoalescer.flushAndFinishMove(viewportState.pointerX, viewportState.pointerY, act)
                                }
                                viewportState.finishPointerMotion(viewportState.pointerX, viewportState.pointerY)
                            }
                            if (localDoubleTapDrag) {
                                localDoubleTapDrag = false
                                doubleTapDragging = false
                            }
                        }
                    }
                }
                .pointerInput(isPortrait, pointerMode, viewOnlyMode, state.activeDisplayIndex, hasPicture) {
                    if (!hasPicture) return@pointerInput
                    val doubleTapTouchRadiusPx = if (pointerMode) {
                        REMOTE_TRACKPAD_DOUBLE_TAP_RADIUS_DP.dp.toPx()
                    } else {
                        REMOTE_DIRECT_DOUBLE_TAP_RADIUS_DP.dp.toPx()
                    }
                    // Placed on the FULL outer viewport (not the unscaled inner Box!) so zoomed Portrait
                    // top/bottom regions (chat box, menu bar, dock) receive 100% accurate taps & long-presses!
                    detectTapGestures(
                        onTap = { offset ->
                            if (viewOnlyMode) {
                                feedbackBanner = "当前为「仅观看」模式，可在操作面板关闭"
                                return@detectTapGestures
                            }
                            val norm = if (pointerMode) {
                                Offset(viewportState.pointerX, viewportState.pointerY)
                            } else {
                                viewportState.toNorm(offset, size)
                            }
                            if (!pointerMode) {
                                viewportState.snapPointerExact(norm.x, norm.y)
                            }
                            trackpadTapClassifier.reset()
                            val act = canvasTapClassifier.classifyTap(
                                nowMs = System.currentTimeMillis(),
                                touchPos = offset,
                                pointerNorm = norm,
                                maxTouchDistPx = doubleTapTouchRadiusPx,
                                isPointerRelative = pointerMode
                            )
                            triggerClickFeedback(norm, isDouble = act == "double_click")
                            latestOnRecordUsage(act, "canvas")
                            sendMouseAt(act, norm.x.toDouble(), norm.y.toDouble())
                        },
                        onLongPress = { offset ->
                            val norm = if (pointerMode) {
                                Offset(viewportState.pointerX, viewportState.pointerY)
                            } else {
                                viewportState.toNorm(offset, size)
                            }
                            canvasTapClassifier.reset()
                            trackpadTapClassifier.reset()
                            if (!pointerMode) {
                                viewportState.snapPointerExact(norm.x, norm.y)
                            }
                            if (!viewOnlyMode) {
                                tapRippleIsDouble = false
                                viewportState.tapRippleNorm = norm
                                haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                latestOnRecordUsage("right_click", "canvas")
                            }
                            sendMouseAt("right_click", norm.x.toDouble(), norm.y.toDouble())
                        }
                    )
                },
            contentAlignment = Alignment.Center
        ) {
            val containerRatio = if (maxHeight > 0.dp) maxWidth / maxHeight else aspectRatio
            val fitModifier = if (containerRatio > aspectRatio) {
                Modifier.fillMaxHeight().aspectRatio(aspectRatio, matchHeightConstraintsFirst = true)
            } else {
                Modifier.fillMaxWidth().aspectRatio(aspectRatio, matchHeightConstraintsFirst = false)
            }
            Box(
                modifier = fitModifier
                    .onSizeChanged { viewportState.canvasSize = it }
                    // Lambda graphicsLayer reads zoomScale/panOffset ONLY in Draw phase -> ZERO Compose recomposition during 120Hz pan/zoom!
                    .graphicsLayer {
                        scaleX = viewportState.zoomScale
                        scaleY = viewportState.zoomScale
                        translationX = viewportState.panOffset.x
                        translationY = viewportState.panOffset.y
                    },
                contentAlignment = Alignment.Center
            ) {
                // Hardware H.264 TextureView Surface
                AndroidView(
                    factory = { ctx ->
                        TextureView(ctx).apply {
                            isOpaque = true
                            remoteTextureView = this
                            surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                                private var boundSurface: Surface? = null
                                override fun onSurfaceTextureAvailable(st: SurfaceTexture, w: Int, h: Int) {
                                    boundSurface = Surface(st)
                                    h264Decoder.attachSurface(boundSurface)
                                }
                                override fun onSurfaceTextureSizeChanged(st: SurfaceTexture, w: Int, h: Int) {}
                                override fun onSurfaceTextureDestroyed(st: SurfaceTexture): Boolean {
                                    renderedDisplay = -1
                                    h264Decoder.attachSurface(null)
                                    boundSurface?.release()
                                    boundSurface = null
                                    return true
                                }
                                override fun onSurfaceTextureUpdated(st: SurfaceTexture) {
                                    if (renderedDisplay != displayForFrame) renderedDisplay = displayForFrame
                                }
                            }
                        }
                    },
                    modifier = Modifier.fillMaxSize()
                )

                val bmp = state.remoteScreenBitmap
                if (!state.remoteUsingH264 && bmp != null) {
                    Image(
                        bitmap = bmp.asImageBitmap(),
                        contentDescription = "远端 Mac 实时画面",
                        contentScale = ContentScale.FillBounds,
                        modifier = Modifier.fillMaxSize()
                    )
                } else if (!hasPicture) {
                    // UU-style centered dark loading card
                    Column(
                        modifier = Modifier
                            .clip(RoundedCornerShape(14.dp))
                            .background(Color(0xDD1A1D26))
                            .padding(horizontal = 24.dp, vertical = 18.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.spacedBy(10.dp)
                    ) {
                        CircularProgressIndicator(
                            modifier = Modifier.size(26.dp),
                            color = Color.White,
                            strokeWidth = 2.6.dp
                        )
                        Text(when {
                            streamMode == "manual" -> "手动模式 · 请在显示设置中刷新"
                            slowConnect -> "还没收到画面，正在重新连接"
                            else -> "正在连接电脑…"
                        }, color = Color.White, fontSize = 13.5.sp, fontWeight = FontWeight.Medium)
                        Text(
                            "${node.name} · ${state.remoteTransportLabel}",
                            color = Color.White.copy(alpha = 0.58f),
                            fontSize = 11.sp
                        )
                    }
                }
            }

            // Draw-phase-only 120Hz predicted local cursor & transient tap ripple (0 Compose recompositions, 0 per-frame Path allocs)
            val tapAccentColor = VisorColors.Primary
            val cursorArrowPath = remember { Path() }
            val cursorShadowPath = remember { Path() }
            Canvas(modifier = Modifier.fillMaxSize()) {
                if (viewportState.canvasSize.width <= 1 || viewportState.viewportSize.width <= 1) return@Canvas
                val ripple = viewportState.tapRippleNorm
                if (ripple != null) {
                    val pos = viewportState.normToScreenPx(ripple.x, ripple.y)
                    val radiusPx = (if (pointerMode || trackpadCursorActive) 6.dp else 7.dp).toPx()
                    drawCircle(color = tapAccentColor.copy(alpha = 0.16f), radius = radiusPx, center = pos)
                    drawCircle(
                        color = tapAccentColor.copy(alpha = 0.82f),
                        radius = radiusPx,
                        center = pos,
                        style = Stroke(width = 1.25.dp.toPx())
                    )
                    if (tapRippleIsDouble) {
                        drawCircle(
                            color = tapAccentColor.copy(alpha = 0.45f),
                            radius = radiusPx + 4.dp.toPx(),
                            center = pos,
                            style = Stroke(width = 1.dp.toPx())
                        )
                    }
                }

                val showPointerArrow = pointerMode || trackpadCursorActive
                val activeAlpha = viewportState.visualPointerAlpha
                val restAlpha = when {
                    !showPointerArrow -> 0f
                    dragLockActive -> 0.90f
                    else -> 0.34f
                }
                val cursorAlpha = maxOf(restAlpha, activeAlpha).coerceIn(0f, 1f)
                if (cursorAlpha > 0.01f) {
                    val pos = viewportState.normToScreenPx(
                        viewportState.visualPointerX,
                        viewportState.visualPointerY
                    )
                    if (!showPointerArrow) {
                        // Direct-touch 1x drag: sleek translucent precision lock-on ring (vanishes completely after lift)
                        val rOuter = 11.dp.toPx()
                        val rInner = 2.6.dp.toPx()
                        drawCircle(
                            color = tapAccentColor.copy(alpha = 0.18f * cursorAlpha),
                            radius = rOuter,
                            center = pos
                        )
                        drawCircle(
                            color = Color.White.copy(alpha = 0.92f * cursorAlpha),
                            radius = rOuter,
                            center = pos,
                            style = Stroke(width = 1.4.dp.toPx())
                        )
                        drawCircle(
                            color = tapAccentColor.copy(alpha = 0.95f * cursorAlpha),
                            radius = rInner,
                            center = pos
                        )
                    } else {
                        // Trackpad / Mouse Pointer mode: crisp macOS-style vector pointer anchored at exact tip `pos`
                        if (dragLockActive || viewportState.isDirectDragging) {
                            drawCircle(
                                color = tapAccentColor.copy(alpha = 0.24f * cursorAlpha),
                                radius = 9.dp.toPx(),
                                center = pos
                            )
                            drawCircle(
                                color = tapAccentColor.copy(alpha = 0.88f * cursorAlpha),
                                radius = 9.dp.toPx(),
                                center = pos,
                                style = Stroke(width = 1.3.dp.toPx())
                            )
                        }
                        val s = 1.dp.toPx()
                        val x = pos.x
                        val y = pos.y
                        val shX = x + 1.0f * s
                        val shY = y + 1.4f * s

                        cursorShadowPath.reset()
                        cursorShadowPath.moveTo(shX, shY)
                        cursorShadowPath.lineTo(shX, shY + 15.5f * s)
                        cursorShadowPath.lineTo(shX + 3.8f * s, shY + 12.1f * s)
                        cursorShadowPath.lineTo(shX + 6.7f * s, shY + 17.5f * s)
                        cursorShadowPath.lineTo(shX + 9.0f * s, shY + 16.3f * s)
                        cursorShadowPath.lineTo(shX + 6.1f * s, shY + 11.0f * s)
                        cursorShadowPath.lineTo(shX + 11.2f * s, shY + 10.6f * s)
                        cursorShadowPath.close()
                        drawPath(
                            path = cursorShadowPath,
                            color = Color.Black.copy(alpha = 0.30f * cursorAlpha)
                        )

                        cursorArrowPath.reset()
                        cursorArrowPath.moveTo(x, y)
                        cursorArrowPath.lineTo(x, y + 15.5f * s)
                        cursorArrowPath.lineTo(x + 3.8f * s, y + 12.1f * s)
                        cursorArrowPath.lineTo(x + 6.7f * s, y + 17.5f * s)
                        cursorArrowPath.lineTo(x + 9.0f * s, y + 16.3f * s)
                        cursorArrowPath.lineTo(x + 6.1f * s, y + 11.0f * s)
                        cursorArrowPath.lineTo(x + 11.2f * s, y + 10.6f * s)
                        cursorArrowPath.close()
                        drawPath(
                            path = cursorArrowPath,
                            color = Color(0xFF14161D).copy(alpha = 0.94f * cursorAlpha)
                        )
                        drawPath(
                            path = cursorArrowPath,
                            color = Color.White.copy(alpha = 0.96f * cursorAlpha),
                            style = Stroke(width = 1.35f * s)
                        )
                    }
                }
            }
        }
    }

    val showFps = if (state.remoteUsingH264) state.remoteLiveFps else liveFps

    // Root Adaptive Viewport
    BoxWithConstraints(
        modifier = Modifier
            .fillMaxSize()
            .background(Color.Black)
    ) {
        val isLandscape = maxWidth > maxHeight
        val imeVisible = WindowInsets.isImeVisible
        var imeWasVisibleForQuickInput by remember { mutableStateOf(false) }

        // Auto-close keyboard bar if user dismisses the Android system keyboard via Back/Hide key
        LaunchedEffect(imeVisible, showQuickInput, virtualKbMode) {
            if (showQuickInput && virtualKbMode == "phone") {
                if (imeVisible) {
                    imeWasVisibleForQuickInput = true
                    // Keep the tapped Mac input box visible right above the popped-up keyboard!
                    if (!isLandscape) {
                        delay(180L)
                        viewportState.autoFollowCursorInViewport(viewportState.pointerX, viewportState.pointerY)
                    }
                } else if (imeWasVisibleForQuickInput) {
                    imeWasVisibleForQuickInput = false
                    showQuickInput = false
                }
            } else {
                imeWasVisibleForQuickInput = false
            }
        }

        // Keep system bars synchronized when in "auto" sensor mode
        LaunchedEffect(isLandscape, orientationMode, activity) {
            scrollFlingJob?.cancel()
            scrollFlingJob = null
            panFlingJob?.cancel()
            panFlingJob = null
            val win = activity?.window
            if (activity != null && win != null && orientationMode == "auto") {
                val controller = WindowCompat.getInsetsController(win, win.decorView)
                if (isLandscape) controller.hide(WindowInsetsCompat.Type.systemBars())
                else controller.show(WindowInsetsCompat.Type.systemBars())
            }
            if (isLandscape) {
                portraitZoomMode = false
                pendingPortraitFocusX = null
                viewportState.zoomScale = 1f
                viewportState.panOffset = Offset.Zero
                trackpadCursorActive = false
                if (dragLockActive) {
                    dragLockActive = false
                    pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                }
            }
        }

        // Apply requested Portrait zoomed focus AFTER the viewport finishes expanding to full height!
        LaunchedEffect(
            isLandscape,
            portraitZoomMode,
            pendingPortraitFocusX,
            viewportState.viewportSize.height,
            viewportState.canvasSize.height
        ) {
            val focusX = pendingPortraitFocusX
            if (!isLandscape && portraitZoomMode && focusX != null &&
                viewportState.viewportSize.height > 100 && viewportState.canvasSize.height > 100
            ) {
                if (aspectRatio >= 1.05f && viewportState.viewportSize.height <= viewportState.canvasSize.height * 1.08f) {
                    // Wait one layout pass until Trackpad collapses and viewport expands to full height
                    return@LaunchedEffect
                }
                val targetScale = viewportState.computePortraitFillScale()
                val vw = viewportState.viewportSize.width.coerceAtLeast(1).toFloat()
                val maxPanX = ((viewportState.canvasSize.width * targetScale - vw) / 2f).coerceAtLeast(0f)
                val desiredPanX = (0.5f - focusX.coerceIn(0f, 1f)) * 2f * maxPanX
                viewportState.zoomScale = targetScale
                viewportState.panOffset = viewportState.clampPan(Offset(desiredPanX, 0f), targetScale)
                pendingPortraitFocusX = null
            }
        }

        if (isLandscape) {
            // === LANDSCAPE UU-REMOTE VIEWPORT ===
            Row(modifier = Modifier.fillMaxSize()) {
                // LEFT MARGIN / RAIL
                if (keyMappingEnabled) {
                    // Key Mapping ON: Left UU circular office rail (Esc / 常用 / Scroll / 左键+Cmd / 功能)
                    Box(
                        modifier = Modifier
                            .width(84.dp)
                            .fillMaxHeight()
                            .background(Color.Black)
                            .padding(vertical = 8.dp, horizontal = 5.dp)
                    ) {
                        UuTelemetryBlock(
                            transport = state.remoteTransportLabel,
                            fps = showFps,
                            kbps = state.remoteLiveKbps,
                            heightPx = state.remoteScreenHeight,
                            modifier = Modifier.align(Alignment.TopStart).padding(start = 2.dp, top = 2.dp)
                        )
                        Column(
                            modifier = Modifier.align(Alignment.Center).fillMaxHeight().padding(top = 20.dp, bottom = 4.dp),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.SpaceEvenly
                        ) {
                            UuCircleButton(label = "Esc", size = 44.dp) { sendHotkey(listOf("esc"), "Esc") }
                            UuCircleButton(
                                label = "常用",
                                active = showCommonPanel,
                                size = 44.dp
                            ) {
                                showCommonPanel = !showCommonPanel
                                showAppPanel = false
                                showFuncGrid = false
                            }
                            UuScrollPill(
                                holdRepeatIntervalMs = scrollHoldRepeatMs,
                                viewOnly = viewOnlyMode,
                                onScrollStep = { dy -> sendScrollAtPointer(dy) }
                            )
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(3.dp)
                            ) {
                                UuMouseButton(isRight = false, size = 44.dp) { sendMouseAtPointer("click") }
                                UuCircleButton(
                                    label = "Cmd",
                                    active = cmdSticky,
                                    size = 33.dp,
                                    fontSize = 9
                                ) {
                                    cmdSticky = !cmdSticky
                                    feedbackBanner = if (cmdSticky) "Cmd 已锁定（下次按键自动组合 ⌘）" else "Cmd 已取消"
                                }
                            }
                            UuCircleButton(
                                label = if (showFuncGrid) "✕" else "功能",
                                active = showFuncGrid,
                                size = 44.dp
                            ) {
                                showFuncGrid = !showFuncGrid
                                showCommonPanel = false
                                showAppPanel = false
                            }
                        }
                    }
                } else if (!autoHideToolbar) {
                    // Clean Mode (Default): minimal telemetry top-left + multi-display switcher + click-first scroll pill under left thumb
                    Column(
                        modifier = Modifier
                            .width(62.dp)
                            .fillMaxHeight()
                            .background(Color.Black)
                            .padding(vertical = 10.dp, horizontal = 5.dp),
                        horizontalAlignment = Alignment.CenterHorizontally
                    ) {
                        UuTelemetryBlock(
                            transport = state.remoteTransportLabel,
                            fps = showFps,
                            kbps = state.remoteLiveKbps,
                            heightPx = state.remoteScreenHeight,
                            modifier = Modifier.align(Alignment.Start)
                        )
                        Spacer(Modifier.weight(1f))
                        if (displays.size > 1) {
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(8.dp))
                                    .background(Color.White.copy(alpha = 0.12f))
                                    .clickable {
                                        val nextIdx = (state.activeDisplayIndex % displays.size) + 1
                                        onSwitchDisplay(nextIdx)
                                    }
                                    .padding(horizontal = 7.dp, vertical = 5.dp)
                            ) {
                                Text(
                                    "屏${state.activeDisplayIndex}/${displays.size}",
                                    color = Color.White.copy(alpha = 0.85f),
                                    fontSize = 10.sp,
                                    fontWeight = FontWeight.Medium
                                )
                            }
                            Spacer(Modifier.height(12.dp))
                        }
                        UuScrollPill(
                            holdRepeatIntervalMs = scrollHoldRepeatMs,
                            darkStyle = true,
                            viewOnly = viewOnlyMode,
                            onScrollStep = { dy -> sendScrollAtPointer(dy) }
                        )
                        Spacer(Modifier.height(4.dp))
                        Text(
                            text = "滚轮",
                            color = Color.White.copy(alpha = 0.62f),
                            fontSize = 10.sp,
                            maxLines = 1
                        )
                        Spacer(Modifier.height(14.dp))
                    }
                }

                // CENTER: 100% PURE MAC DESKTOP CANVAS
                desktopCanvas(Modifier.weight(1f).fillMaxHeight(), false)

                // RIGHT MARGIN / RAIL
                if (keyMappingEnabled) {
                    // Key Mapping ON: Right UU circular office rail + prominent Voice button at top
                    Column(
                        modifier = Modifier
                            .width(84.dp)
                            .fillMaxHeight()
                            .background(Color.Black)
                            .padding(vertical = 8.dp, horizontal = 6.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.SpaceEvenly
                    ) {
                        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                            UuIconCircleButton(
                                icon = Icons.Default.Tune,
                                desc = "操作",
                                active = showOpDrawer,
                                size = 34.dp
                            ) {
                                drawerPage = "root"
                                showOpDrawer = !showOpDrawer
                            }
                            UuVoiceCircleButton(
                                isListening = isVoiceListening,
                                isTranscribing = isVoiceTranscribing,
                                size = 34.dp,
                                onStart = startVoice,
                                onStop = stopVoiceAndSend,
                                onCancel = cancelVoice
                            )
                        }
                        UuCircleButton(label = "Back", size = 42.dp) { sendHotkey(listOf("backspace"), "退格") }
                        UuCircleButton(
                            label = "APP",
                            active = showAppPanel,
                            size = 42.dp
                        ) {
                            showAppPanel = !showAppPanel
                            showCommonPanel = false
                            showFuncGrid = false
                        }
                        UuScrollPill(
                            holdRepeatIntervalMs = scrollHoldRepeatMs,
                            viewOnly = viewOnlyMode,
                            onScrollStep = { dy -> sendScrollAtPointer(dy) }
                        )
                        UuMouseButton(isRight = false, size = 44.dp) { sendMouseAtPointer("click") }
                        UuMouseButton(isRight = true, size = 44.dp) { sendMouseAtPointer("right_click") }
                        Row(horizontalArrangement = Arrangement.spacedBy(5.dp)) {
                            UuIconCircleButton(
                                icon = Icons.Default.Keyboard,
                                desc = "键盘",
                                active = showQuickInput,
                                size = 35.dp
                            ) { showQuickInput = !showQuickInput }
                            val isZoomedIn by remember(viewportState) {
                                derivedStateOf { viewportState.zoomScale > 1.1f }
                            }
                            UuIconCircleButton(
                                icon = if (isZoomedIn) Icons.Default.ZoomOut else Icons.Default.ZoomIn,
                                desc = "缩放",
                                active = isZoomedIn,
                                size = 35.dp
                            ) { toggleZoom() }
                        }
                    }
                } else if (!autoHideToolbar) {
                    // Clean Mode (Default): Right sidebar puts 操作 / 语音 / 键盘 / 显示桌面 / 所有窗口 right under thumb!
                    Column(
                        modifier = Modifier
                            .width(68.dp)
                            .fillMaxHeight()
                            .background(Color.Black)
                            .padding(vertical = 10.dp, horizontal = 4.dp),
                        horizontalAlignment = Alignment.CenterHorizontally,
                        verticalArrangement = Arrangement.SpaceEvenly
                    ) {
                        UuSideToolItem(
                            icon = Icons.Default.Tune,
                            label = "操作",
                            active = showOpDrawer
                        ) {
                            drawerPage = "root"
                            showOpDrawer = !showOpDrawer
                        }
                        UuVoiceSideItem(
                            isListening = isVoiceListening,
                            isTranscribing = isVoiceTranscribing,
                            onStart = startVoice,
                            onStop = stopVoiceAndSend,
                            onCancel = cancelVoice
                        )
                        UuSideToolItem(
                            icon = Icons.Default.Keyboard,
                            label = "键盘",
                            active = showQuickInput
                        ) {
                            showQuickInput = !showQuickInput
                        }
                        UuSideToolItem(
                            icon = Icons.Default.DesktopMac,
                            label = "显示桌面"
                        ) { triggerShowDesktop() }
                        UuSideToolItem(
                            icon = Icons.Default.GridView,
                            label = "所有窗口"
                        ) { triggerMissionControl() }
                    }
                }
            }

            // When Auto-Hide Toolbar is ON, float BOTH prominent 「语音」 & 「操作」 pills at TopEnd
            if (autoHideToolbar && !keyMappingEnabled && !showOpDrawer) {
                Row(
                    modifier = Modifier
                        .align(Alignment.TopEnd)
                        .padding(top = 12.dp, end = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    UuVoiceCircleButton(
                        isListening = isVoiceListening,
                        isTranscribing = isVoiceTranscribing,
                        size = 38.dp,
                        onStart = startVoice,
                        onStop = stopVoiceAndSend,
                        onCancel = cancelVoice
                    )
                    Box(
                        modifier = Modifier
                            .size(38.dp)
                            .clip(CircleShape)
                            .background(Color(0x99161922))
                            .border(0.8.dp, Color.White.copy(alpha = 0.25f), CircleShape)
                            .clickable {
                                drawerPage = "root"
                                showOpDrawer = true
                            },
                        contentAlignment = Alignment.Center
                    ) {
                        Icon(Icons.Default.Tune, contentDescription = "操作", tint = Color.White, modifier = Modifier.size(18.dp))
                    }
                }
            }

            // Zoom reset chip in landscape when zoomed (isolated leaf composable -> 0 parent recompositions!)
            LandscapeZoomResetChip(
                viewportState = viewportState,
                visible = !showOpDrawer,
                onReset = {
                    panFlingJob?.cancel()
                    panFlingJob = null
                    viewportState.zoomScale = 1f
                    viewportState.panOffset = Offset.Zero
                },
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .padding(top = 8.dp)
            )
        } else {
            // === APPLE-INSPIRED MINIMAL PORTRAIT MODE (88%+ Pure Mac Screen, Fixed 5-Slot Dock, Zero Horizontal Scroll) ===
            var showPortraitTelemetry by remember { mutableStateOf(false) }

            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .background(Color(0xFF0A0B0F))
                    .statusBarsPadding()
                    .windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.ime))
            ) {
                // 1. Calm 44dp Apple-style Top Bar (tap centered title to peek network telemetry)
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(44.dp)
                        .background(Color(0xFF0A0B0F))
                        .padding(horizontal = 8.dp)
                ) {
                    IconButton(
                        onClick = onBack,
                        modifier = Modifier
                            .align(Alignment.CenterStart)
                            .size(36.dp)
                    ) {
                        Icon(
                            Icons.AutoMirrored.Filled.ArrowBack,
                            contentDescription = "返回",
                            tint = Color.White.copy(alpha = 0.92f),
                            modifier = Modifier.size(19.dp)
                        )
                    }

                    Column(
                        modifier = Modifier
                            .align(Alignment.Center)
                            .padding(horizontal = if (displays.size > 1) 112.dp else 48.dp)
                            .clip(RoundedCornerShape(999.dp))
                            .clickable(
                                interactionSource = remember { MutableInteractionSource() },
                                indication = null
                            ) { showPortraitTelemetry = !showPortraitTelemetry }
                            .padding(horizontal = 12.dp, vertical = 3.dp),
                        horizontalAlignment = Alignment.CenterHorizontally
                    ) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Box(
                                modifier = Modifier
                                    .size(6.5.dp)
                                    .clip(CircleShape)
                                    .background(
                                        if (state.remoteTransportLabel.startsWith("UDP")) Color(0xFF34D399)
                                        else Color(0xFFFBBF24)
                                    )
                            )
                            Text(
                                text = node.name,
                                color = Color.White,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.SemiBold,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                        if (showPortraitTelemetry) {
                            PortraitStreamStatusSubtitle(
                                transportLabel = state.remoteTransportLabel,
                                fps = showFps,
                                kbps = state.remoteLiveKbps,
                                viewportState = viewportState
                            )
                        }
                    }

                    Row(
                        modifier = Modifier.align(Alignment.CenterEnd),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(6.dp)
                    ) {
                        if (displays.size > 1) {
                            Box(
                                modifier = Modifier
                                    .clip(RoundedCornerShape(999.dp))
                                    .background(Color.White.copy(alpha = 0.10f))
                                    .clickable {
                                        val nextIdx = (state.activeDisplayIndex % displays.size) + 1
                                        onSwitchDisplay(nextIdx)
                                    }
                                    .padding(horizontal = 8.dp, vertical = 5.dp)
                            ) {
                                Text(
                                    "屏${state.activeDisplayIndex}/${displays.size}",
                                    color = Color.White.copy(alpha = 0.9f),
                                    fontSize = 10.5.sp,
                                    fontWeight = FontWeight.Medium
                                )
                            }
                        }
                        Box(
                            modifier = Modifier
                                .size(34.dp)
                                .clip(CircleShape)
                                .background(Color.White.copy(alpha = 0.09f))
                                .clickable { setOrientationPref("landscape") },
                            contentAlignment = Alignment.Center
                        ) {
                            Icon(
                                Icons.Default.Fullscreen,
                                contentDescription = "切换横屏",
                                tint = Color.White.copy(alpha = 0.9f),
                                modifier = Modifier.size(18.dp)
                            )
                        }
                    }
                }

                // 2. Stable Single-Slot Mac Display Canvas (NEVER destroys TextureView when toggling Overview <-> Zoomed!)
                val inOverviewWorkbench = !showQuickInput && !portraitZoomMode && aspectRatio >= 1.05f
                val portraitScreenMaxH = (this@BoxWithConstraints.maxHeight * 0.44f).coerceAtLeast(180.dp)
                val canvasModifier = if (inOverviewWorkbench) {
                    Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 10.dp, vertical = 4.dp)
                        .heightIn(max = portraitScreenMaxH)
                        .aspectRatio(aspectRatio, matchHeightConstraintsFirst = false)
                        .align(Alignment.CenterHorizontally)
                        .clip(RoundedCornerShape(14.dp))
                        .border(0.75.dp, Color.White.copy(alpha = 0.14f), RoundedCornerShape(14.dp))
                } else {
                    Modifier
                        .fillMaxWidth()
                        .weight(1f)
                }

                desktopCanvas(canvasModifier, true)

                // 3. Dedicated Non-Overlapping Viewport Strip (NEVER obscures Mac Dock or input boxes!)
                if (!showQuickInput && aspectRatio >= 1.05f) {
                    PortraitViewportStrip(
                        viewportState = viewportState,
                        isZoomedMode = portraitZoomMode,
                        onScrubTo = { targetCenterX ->
                            panFlingJob?.cancel()
                            panFlingJob = null
                            if (!portraitZoomMode) {
                                enterPortraitZoomAt(targetCenterX)
                            } else {
                                if (viewportState.zoomScale <= 1.08f) {
                                    viewportState.zoomScale = viewportState.computePortraitFillScale()
                                }
                                val vw = viewportState.viewportSize.width.coerceAtLeast(1).toFloat()
                                val curScaledW = (viewportState.canvasSize.width.coerceAtLeast(1).toFloat() * viewportState.zoomScale).coerceAtLeast(vw)
                                val desiredPanX = (0.5f - targetCenterX.coerceIn(0f, 1f)) * curScaledW
                                viewportState.panOffset = viewportState.clampPan(
                                    Offset(desiredPanX, viewportState.panOffset.y),
                                    viewportState.zoomScale
                                )
                            }
                        },
                        onSelectZone = { zone ->
                            when (zone) {
                                "left" -> enterPortraitZoomAt(0.0f)
                                "center" -> enterPortraitZoomAt(0.5f)
                                "right" -> enterPortraitZoomAt(1.0f)
                                else -> enterPortraitOverview()
                            }
                        }
                    )
                }

                // 4. Lower Ergonomic Deck: Built-In Apple Magic Trackpad in Overview Mode + Fixed 5-Button Apple Bottom Dock
                if (!showQuickInput) {
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .then(if (inOverviewWorkbench) Modifier.weight(1f) else Modifier)
                            .background(Color(0xFF0C0E14))
                    ) {
                        if (inOverviewWorkbench) {
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .weight(1f)
                                    .padding(start = 10.dp, end = 10.dp, top = 6.dp, bottom = 6.dp),
                                verticalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                PortraitVirtualTrackpad(
                                    dragLocked = dragLockActive,
                                    doubleTapDragging = doubleTapDragging,
                                    viewOnly = viewOnlyMode,
                                    gestureConfig = gestureCfg,
                                    tapClassifier = trackpadTapClassifier,
                                    getPointerNorm = { Offset(viewportState.pointerX, viewportState.pointerY) },
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .weight(1f),
                                    onMoveStart = { uptimeMs ->
                                        if (viewOnlyMode) return@PortraitVirtualTrackpad
                                        canvasTapClassifier.reset()
                                        trackpadCursorActive = true
                                        viewportState.beginPointerMotion(
                                            startX = viewportState.pointerX,
                                            startY = viewportState.pointerY,
                                            isDrag = dragLockActive || doubleTapDragging,
                                            uptimeMs = uptimeMs
                                        )
                                    },
                                    onMoveDelta = { dxNorm, dyNorm, uptimeMs ->
                                        if (viewOnlyMode) return@PortraitVirtualTrackpad
                                        trackpadCursorActive = true
                                        val prevX = viewportState.pointerX
                                        val prevY = viewportState.pointerY
                                        val nextX = (prevX + dxNorm).coerceIn(0f, 1f)
                                        val nextY = (prevY + dyNorm).coerceIn(0f, 1f)
                                        val effDx = nextX - prevX
                                        val effDy = nextY - prevY
                                        viewportState.onPointerSample(nextX, nextY, uptimeMs)
                                        viewportState.autoFollowCursorInViewport(nextX, nextY)
                                        if (effDx != 0f || effDy != 0f) {
                                            pointerCoalescer.enqueueContinuous(
                                                action = if (dragLockActive || doubleTapDragging) "mouse_drag" else "move",
                                                xNorm = nextX,
                                                yNorm = nextY,
                                                dxNorm = effDx,
                                                dyNorm = effDy
                                            )
                                        }
                                    },
                                    onMoveEnd = {
                                        if (viewOnlyMode) return@PortraitVirtualTrackpad
                                        pointerCoalescer.flushAndFinishMove(
                                            finalX = viewportState.pointerX,
                                            finalY = viewportState.pointerY,
                                            action = if (dragLockActive || doubleTapDragging) "mouse_drag" else "move"
                                        )
                                        viewportState.finishPointerMotion(viewportState.pointerX, viewportState.pointerY)
                                    },
                                    onDoubleTapDragStart = { uptimeMs ->
                                        if (viewOnlyMode) return@PortraitVirtualTrackpad
                                        trackpadCursorActive = true
                                        doubleTapDragging = true
                                        haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                        viewportState.beginPointerMotion(
                                            startX = viewportState.pointerX,
                                            startY = viewportState.pointerY,
                                            isDrag = true,
                                            uptimeMs = uptimeMs
                                        )
                                        pointerCoalescer.emitDiscrete(
                                            "mouse_down",
                                            viewportState.pointerX.toDouble(),
                                            viewportState.pointerY.toDouble()
                                        )
                                        latestOnRecordUsage("double_tap_drag", "gesture")
                                        showGestureHud("双击按住拖拽中")
                                    },
                                    onDoubleTapDragEnd = {
                                        if (doubleTapDragging) {
                                            doubleTapDragging = false
                                            if (!viewOnlyMode) {
                                                pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                                                viewportState.finishPointerMotion(viewportState.pointerX, viewportState.pointerY)
                                            }
                                        }
                                    },
                                    onTapClick = { isDouble ->
                                        if (viewOnlyMode) return@PortraitVirtualTrackpad
                                        trackpadCursorActive = true
                                        canvasTapClassifier.reset()
                                        val act = if (isDouble) "double_click" else "click"
                                        triggerClickFeedback(
                                            Offset(viewportState.pointerX, viewportState.pointerY),
                                            isDouble = isDouble
                                        )
                                        latestOnRecordUsage(act, "trackpad")
                                        sendMouseAt(act, viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
                                    },
                                    onTwoFingerTapRightClick = {
                                        if (viewOnlyMode) return@PortraitVirtualTrackpad
                                        trackpadCursorActive = true
                                        canvasTapClassifier.reset()
                                        trackpadTapClassifier.reset()
                                        haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                        latestOnRecordUsage("right_click", "gesture")
                                        sendMouseAt("right_click", viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
                                        showGestureHud("双指右键")
                                    },
                                    onScrollDelta = { dx, dy, isFirstX, isFirstY ->
                                        if (viewOnlyMode) return@PortraitVirtualTrackpad
                                        canvasTapClassifier.reset()
                                        sendScrollAt(dy, viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble(), dx)
                                        if (isFirstX) latestOnRecordUsage("scroll_h", "gesture")
                                        if (isFirstY) latestOnRecordUsage("scroll_v", "gesture")
                                    },
                                    onThreeFingerAction = { actKey ->
                                        canvasTapClassifier.reset()
                                        latestTriggerGestureAction(actKey, "gesture")
                                    }
                                )

                                // Clean 4-pill Apple tactile mouse bar (Left | Double | Right | Drag Lock)
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .weight(1.1f)
                                            .height(38.dp)
                                            .clip(RoundedCornerShape(11.dp))
                                            .background(Color(0xFF171A23))
                                            .border(0.6.dp, Color.White.copy(alpha = 0.11f), RoundedCornerShape(11.dp))
                                            .clickable {
                                                trackpadCursorActive = true
                                                canvasTapClassifier.reset()
                                                trackpadTapClassifier.reset()
                                                triggerClickFeedback(
                                                    Offset(viewportState.pointerX, viewportState.pointerY),
                                                    isDouble = false
                                                )
                                                if (!viewOnlyMode) latestOnRecordUsage("click", "button")
                                                sendMouseAt("click", viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
                                            },
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text("左键", color = Color.White.copy(alpha = 0.94f), fontSize = 13.sp, fontWeight = FontWeight.Medium)
                                    }
                                    Box(
                                        modifier = Modifier
                                            .weight(0.85f)
                                            .height(38.dp)
                                            .clip(RoundedCornerShape(11.dp))
                                            .background(Color(0xFF171A23))
                                            .border(0.6.dp, Color.White.copy(alpha = 0.11f), RoundedCornerShape(11.dp))
                                            .clickable {
                                                trackpadCursorActive = true
                                                canvasTapClassifier.reset()
                                                trackpadTapClassifier.reset()
                                                triggerClickFeedback(
                                                    Offset(viewportState.pointerX, viewportState.pointerY),
                                                    isDouble = true
                                                )
                                                if (!viewOnlyMode) latestOnRecordUsage("double_click", "button")
                                                sendMouseAt("double_click", viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
                                            },
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text("双击", color = Color.White.copy(alpha = 0.88f), fontSize = 12.5.sp, fontWeight = FontWeight.Medium)
                                    }
                                    Box(
                                        modifier = Modifier
                                            .weight(0.85f)
                                            .height(38.dp)
                                            .clip(RoundedCornerShape(11.dp))
                                            .background(Color(0xFF171A23))
                                            .border(0.6.dp, Color.White.copy(alpha = 0.11f), RoundedCornerShape(11.dp))
                                            .clickable {
                                                trackpadCursorActive = true
                                                canvasTapClassifier.reset()
                                                trackpadTapClassifier.reset()
                                                if (!viewOnlyMode) {
                                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                                    latestOnRecordUsage("right_click", "button")
                                                }
                                                sendMouseAt("right_click", viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
                                            },
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text("右键", color = Color.White.copy(alpha = 0.86f), fontSize = 12.5.sp, fontWeight = FontWeight.Medium)
                                    }
                                    Box(
                                        modifier = Modifier
                                            .weight(1.0f)
                                            .height(38.dp)
                                            .clip(RoundedCornerShape(11.dp))
                                            .background(if (dragLockActive) VisorColors.Primary else Color(0xFF171A23))
                                            .border(
                                                0.6.dp,
                                                if (dragLockActive) VisorColors.Primary else Color.White.copy(alpha = 0.11f),
                                                RoundedCornerShape(11.dp)
                                            )
                                            .clickable {
                                                if (!viewOnlyMode) {
                                                    trackpadCursorActive = true
                                                    canvasTapClassifier.reset()
                                                    trackpadTapClassifier.reset()
                                                    dragLockActive = !dragLockActive
                                                    if (dragLockActive) {
                                                        latestOnRecordUsage("drag", "button")
                                                        sendMouseAt("mouse_down", viewportState.pointerX.toDouble(), viewportState.pointerY.toDouble())
                                                    } else {
                                                        pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                                                    }
                                                    feedbackBanner = if (dragLockActive) "拖拽已按住（滑动触控板拖选）" else "已释放拖拽"
                                                }
                                            },
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text(
                                            if (dragLockActive) "松开" else "拖拽",
                                            color = Color.White,
                                            fontSize = 12.5.sp,
                                            fontWeight = if (dragLockActive) FontWeight.SemiBold else FontWeight.Medium
                                        )
                                    }
                                }
                            }
                        }

                        HorizontalDivider(color = Color.White.copy(alpha = 0.08f), thickness = 0.5.dp)

                        // Quick Edit Shortcut Strip in Portrait (no need to pop up full keyboard for Copy/Paste/SelectAll!)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .horizontalScroll(rememberScrollState())
                                .padding(horizontal = 10.dp, vertical = 5.dp),
                            horizontalArrangement = Arrangement.spacedBy(5.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            UuMiniKey("全选") { sendHotkey(listOf("cmd", "a"), "⌘A 全选") }
                            UuMiniKey("复制") { sendHotkey(listOf("cmd", "c"), "⌘C 复制") }
                            UuMiniKey("粘贴") { sendHotkey(listOf("cmd", "v"), "⌘V 粘贴") }
                            UuMiniKey("贴手机", accent = true) { pastePhoneClipboard() }
                            UuMiniKey("拉电脑") { pullMacClipboardNow() }
                            UuMiniKey("剪贴板", active = state.clipboardUnread > 0) { onOpenClipboard() }
                            UuMiniKey("撤销") { sendHotkey(listOf("cmd", "z"), "⌘Z 撤销") }
                            UuMiniKey("清空") { clearFocusedInput() }
                            UuMiniKey("回车") { sendHotkey(listOf("enter"), "回车") }
                            UuMiniKey("Esc") { sendHotkey(listOf("esc"), "Esc") }
                            UuMiniKey("切App") { sendHotkey(listOf("cmd", "tab"), "⌘Tab 切换应用") }
                            UuMiniKey("常用", active = showCommonPanel) { showCommonPanel = !showCommonPanel }
                        }

                        HorizontalDivider(color = Color.White.copy(alpha = 0.08f), thickness = 0.5.dp)

                        // Fixed 5-Slot Apple Bottom Dock (Zero horizontal scroll, ergonomic thumb reach)
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .height(60.dp)
                                .padding(horizontal = 10.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.SpaceEvenly
                        ) {
                            PortraitDockIconButton(
                                icon = Icons.Default.Keyboard,
                                label = "键盘",
                                active = showQuickInput,
                                onClick = { showQuickInput = true }
                            )
                            PortraitDockIconButton(
                                icon = if (portraitZoomMode) Icons.Default.ZoomOut else Icons.Default.ZoomIn,
                                label = if (portraitZoomMode) "全景" else "放大",
                                active = portraitZoomMode,
                                onClick = {
                                    if (portraitZoomMode) {
                                        enterPortraitOverview()
                                    } else {
                                        enterPortraitZoomAt(0.5f)
                                    }
                                }
                            )

                            // Centered Kinetic Vermilion Voice Orb
                            Box(
                                modifier = Modifier
                                    .size(44.dp)
                                    .clip(CircleShape)
                                    .background(if (isVoiceListening) Color(0xFFEF4444) else VisorColors.Primary)
                                    .border(
                                        1.dp,
                                        Color.White.copy(alpha = if (isVoiceListening) 0.45f else 0.16f),
                                        CircleShape
                                    )
                                    .clickable {
                                        if (!isVoiceListening && !isVoiceTranscribing) {
                                            voiceActionMode = "dispatch"
                                            voicePendingOverride = "dispatch"
                                        }
                                        triggerVoice()
                                    },
                                contentAlignment = Alignment.Center
                            ) {
                                Icon(
                                    imageVector = if (isVoiceListening) Icons.Default.Stop else Icons.Default.Mic,
                                    contentDescription = if (isVoiceListening) "停止语音" else "语音控机",
                                    tint = Color.White,
                                    modifier = Modifier.size(21.dp)
                                )
                            }

                            // Click-First Compact Scroll Control (▲ | ▼) right on the dock
                            Column(
                                horizontalAlignment = Alignment.CenterHorizontally,
                                verticalArrangement = Arrangement.spacedBy(2.dp)
                            ) {
                                Row(
                                    modifier = Modifier
                                        .height(30.dp)
                                        .clip(RoundedCornerShape(999.dp))
                                        .background(Color(0xFF1A1D26))
                                        .border(0.6.dp, Color.White.copy(alpha = 0.14f), RoundedCornerShape(999.dp)),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    TrackpadScrollStepButton(
                                        label = "▲",
                                        direction = 1,
                                        holdRepeatIntervalMs = scrollHoldRepeatMs,
                                        viewOnly = viewOnlyMode,
                                        width = 32.dp,
                                        fontSizeSp = 10,
                                        onScrollStep = { dy -> sendScrollAtPointer(dy) }
                                    )
                                    Box(
                                        modifier = Modifier
                                            .width(0.6.dp)
                                            .height(14.dp)
                                            .background(Color.White.copy(alpha = 0.14f))
                                    )
                                    TrackpadScrollStepButton(
                                        label = "▼",
                                        direction = -1,
                                        holdRepeatIntervalMs = scrollHoldRepeatMs,
                                        viewOnly = viewOnlyMode,
                                        width = 32.dp,
                                        fontSizeSp = 10,
                                        onScrollStep = { dy -> sendScrollAtPointer(dy) }
                                    )
                                }
                                Text(
                                    text = "滚轮",
                                    color = Color.White.copy(alpha = 0.62f),
                                    fontSize = 10.sp,
                                    maxLines = 1
                                )
                            }

                            PortraitDockIconButton(
                                icon = Icons.Default.MoreHoriz,
                                label = "更多",
                                active = showOpDrawer,
                                onClick = {
                                    drawerPage = "root"
                                    showOpDrawer = !showOpDrawer
                                }
                            )
                        }
                    }
                } else {
                    // Spacer reserve so the slim keyboard shortcut bar never covers the upper Mac screen!
                    Spacer(Modifier.height(if (virtualKbMode == "mac") 236.dp else 46.dp))
                }
            }
        }

        // === UU-Style Compact 2x4 Translucent 「功能」 Key Grid (matches c_49.png!) ===
        if (showFuncGrid && keyMappingEnabled && isLandscape) {
            Column(
                modifier = Modifier
                    .align(Alignment.BottomStart)
                    .padding(start = 90.dp, bottom = 14.dp)
                    .width(156.dp)
                    .clip(RoundedCornerShape(14.dp))
                    .background(Color(0xCC2A2E38))
                    .border(0.8.dp, Color.White.copy(alpha = 0.22f), RoundedCornerShape(14.dp))
            ) {
                val gridRows = listOf(
                    listOf("Shift" to "shift_sticky", "Ctrl" to "ctrl_sticky"),
                    listOf("Caps" to "caps", "Del" to "del"),
                    listOf("Opt" to "opt_sticky", "Enter" to "enter"),
                    listOf("PgUp" to "pageup", "PgDn" to "pagedown")
                )
                gridRows.forEachIndexed { rowIdx, pair ->
                    if (rowIdx > 0) {
                        HorizontalDivider(color = Color.White.copy(alpha = 0.14f), thickness = 0.6.dp)
                    }
                    Row(modifier = Modifier.fillMaxWidth().height(42.dp)) {
                        pair.forEachIndexed { colIdx, (lbl, code) ->
                            val isStickyActive = when (code) {
                                "shift_sticky" -> shiftSticky
                                "ctrl_sticky" -> ctrlSticky
                                "opt_sticky" -> optSticky
                                else -> false
                            }
                            if (colIdx > 0) {
                                Box(modifier = Modifier.width(0.6.dp).fillMaxHeight().background(Color.White.copy(alpha = 0.14f)))
                            }
                            Box(
                                modifier = Modifier
                                    .weight(1f)
                                    .fillMaxHeight()
                                    .background(if (isStickyActive) UuBlue.copy(alpha = 0.45f) else Color.Transparent)
                                    .clickable {
                                        when (code) {
                                            "shift_sticky" -> shiftSticky = !shiftSticky
                                            "ctrl_sticky" -> ctrlSticky = !ctrlSticky
                                            "opt_sticky" -> optSticky = !optSticky
                                            else -> sendHotkey(listOf(code), lbl)
                                        }
                                    },
                                contentAlignment = Alignment.Center
                            ) {
                                Text(
                                    lbl,
                                    color = Color.White,
                                    fontSize = 13.sp,
                                    fontWeight = if (isStickyActive) FontWeight.Bold else FontWeight.Medium
                                )
                            }
                        }
                    }
                }
            }
        }

        // Interactive Floating Voice Control Dock (Recording / Transcribing / Post-Dictation Enter / Status Toast)
        if (isVoiceListening || isVoiceTranscribing || lastDictatedText.isNotBlank() || feedbackBanner.isNotBlank()) {
            RemoteVoiceControlDock(
                isListening = isVoiceListening,
                isTranscribing = isVoiceTranscribing,
                voiceVolume = voiceVolume,
                elapsedSec = voiceElapsedSec,
                voiceActionMode = voiceActionMode,
                voiceReportMode = voiceReportMode,
                lastDictatedText = lastDictatedText,
                feedbackBanner = feedbackBanner,
                onStopDispatch = {
                    voicePendingOverride = "dispatch"
                    voiceActionMode = "dispatch"
                    stopVoiceAndSend()
                },
                onStopTypeEnter = {
                    // One-shot typing override only; NEVER lock future 「语音任务」 recordings into typing mode!
                    voicePendingOverride = "type_enter"
                    stopVoiceAndSend()
                },
                onStopReport = stopVoiceAndSend,
                onCancel = {
                    voicePendingOverride = null
                    cancelVoice()
                },
                onQuickEnter = {
                    sendHotkey(listOf("enter"), "回车")
                    lastDictatedText = ""
                },
                onQuickDispatchLast = {
                    val txt = lastDictatedText
                    lastDictatedText = ""
                    if (txt.isNotBlank()) {
                        feedbackBanner = "视觉识别并执行：$txt"
                        onSendControllerCommand(
                            txt,
                            viewportState.pointerX.toDouble(),
                            viewportState.pointerY.toDouble(),
                            { reply ->
                                feedbackBanner = reply.ifBlank { "已下发执行：$txt" }
                            },
                            { taskId ->
                                activeRemoteTaskId = taskId
                                lastRemoteTaskFeedbackKey = ""
                            }
                        )
                    }
                },
                onQuickUndo = {
                    sendHotkey(listOf("cmd", "z"), "已撤销")
                    lastDictatedText = ""
                },
                modifier = Modifier
                    .align(Alignment.TopCenter)
                    .padding(top = if (isLandscape) 10.dp else 54.dp, start = 14.dp, end = 14.dp)
            )
        }

        // Floating 「常用」 Shortcut Popover Panel
        if (showCommonPanel) {
            Column(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(bottom = if (isLandscape) 14.dp else 136.dp, start = 20.dp, end = 20.dp)
                    .clip(RoundedCornerShape(16.dp))
                    .background(Color(0xEE151820))
                    .border(1.dp, UuRing, RoundedCornerShape(16.dp))
                    .padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("常用快捷键", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                    Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White.copy(alpha = 0.7f), modifier = Modifier.size(16.dp).clickable { showCommonPanel = false })
                }
                Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    UuPillKey("贴手机剪贴板", accent = true) { pastePhoneClipboard() }
                    UuPillKey("拉电脑剪贴板") { pullMacClipboardNow() }
                    UuPillKey("跨端剪贴板") { showCommonPanel = false; onOpenClipboard() }
                    UuPillKey("清空输入框") { clearFocusedInput() }
                    listOf(
                        "⌘A 全选" to listOf("cmd", "a"),
                        "⌘C 复制" to listOf("cmd", "c"),
                        "⌘V 粘贴" to listOf("cmd", "v"),
                        "⌘X 剪切" to listOf("cmd", "x"),
                        "⌘Z 撤销" to listOf("cmd", "z"),
                        "⌘⇧Z 重做" to listOf("cmd", "shift", "z"),
                        "⇧⏎ 换行" to listOf("shift", "enter"),
                        "回车" to listOf("enter"),
                        "Esc" to listOf("esc"),
                        "Tab" to listOf("tab"),
                        "⌘S 保存" to listOf("cmd", "s"),
                        "⌘F 查找" to listOf("cmd", "f"),
                        "⌘K 命令" to listOf("cmd", "k"),
                        "⌃␣ 输入法" to listOf("ctrl", "space"),
                        "⌘W 关闭" to listOf("cmd", "w"),
                        "⌘Tab 切应用" to listOf("cmd", "tab"),
                        "⌘Space 搜索" to listOf("cmd", "space"),
                        "⌃C 中断" to listOf("ctrl", "c")
                    ).forEach { (lbl, keys) ->
                        UuPillKey(lbl) { sendHotkey(keys, lbl) }
                    }
                }
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    UuPillKey("↑") { sendHotkey(listOf("up"), null) }
                    UuPillKey("↓") { sendHotkey(listOf("down"), null) }
                    UuPillKey("←") { sendHotkey(listOf("left"), null) }
                    UuPillKey("→") { sendHotkey(listOf("right"), null) }
                    UuPillKey("显示桌面") {
                        triggerShowDesktop()
                        showCommonPanel = false
                    }
                    UuPillKey("所有窗口") {
                        triggerMissionControl()
                        showCommonPanel = false
                    }
                }
            }
        }

        // Floating 「APP」 Quick Switch & Launch Panel
        if (showAppPanel) {
            Column(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(bottom = if (isLandscape) 14.dp else 136.dp, start = 20.dp, end = 20.dp)
                    .clip(RoundedCornerShape(16.dp))
                    .background(Color(0xEE151820))
                    .border(1.dp, UuRing, RoundedCornerShape(16.dp))
                    .padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text("应用切换与启动", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                    Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White.copy(alpha = 0.7f), modifier = Modifier.size(16.dp).clickable { showAppPanel = false })
                }
                Row(modifier = Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    UuPillKey("⌘Tab 切换", accent = true) { sendHotkey(listOf("cmd", "tab"), "切换应用") }
                    listOf("Antigravity", "Claude", "Codex", "WeChat", "Terminal", "Google Chrome", "Finder").forEach { app ->
                        UuPillKey(app) {
                            guardEditable {
                                latestOnRecordUsage("open_app", "button")
                                onSendInput(ComputerUseActionDto(action = "open_app", display = state.activeDisplayIndex, appName = app))
                                feedbackBanner = "打开 $app"
                                showAppPanel = false
                            }
                        }
                    }
                }
            }
        }

        // === UU-Style Right-Side Translucent Dark Glass 「操作」 Drawer (smooth slide/fade animation!) ===
        AnimatedVisibility(
            visible = showOpDrawer,
            modifier = Modifier.fillMaxSize(),
            enter = fadeIn(tween(160)) + if (isLandscape) slideInHorizontally(tween(200)) { it / 2 } else slideInVertically(tween(200)) { it / 2 },
            exit = fadeOut(tween(130)) + if (isLandscape) slideOutHorizontally(tween(160)) { it / 2 } else slideOutVertically(tween(160)) { it / 2 }
        ) {
            Box(
                modifier = Modifier
                    .fillMaxSize()
                    .background(Color.Black.copy(alpha = 0.36f))
                    .clickable(
                        interactionSource = remember { MutableInteractionSource() },
                        indication = null
                    ) { showOpDrawer = false }
            ) {
                val drawerMod = if (isLandscape) {
                    Modifier
                        .align(Alignment.CenterEnd)
                        .fillMaxHeight()
                        .width(318.dp)
                        .padding(end = if (!autoHideToolbar && !keyMappingEnabled) 68.dp else 0.dp)
                        .background(UuDrawerBg)
                        .border(0.6.dp, Color.White.copy(alpha = 0.10f))
                        .clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null
                        ) {}
                } else {
                    Modifier
                        .align(Alignment.BottomCenter)
                        .fillMaxWidth()
                        .fillMaxHeight(0.72f)
                        .clip(RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp))
                        .background(UuDrawerBg)
                        .border(0.6.dp, Color.White.copy(alpha = 0.12f), RoundedCornerShape(topStart = 20.dp, topEnd = 20.dp))
                        .navigationBarsPadding()
                        .imePadding()
                        .clickable(
                            interactionSource = remember { MutableInteractionSource() },
                            indication = null
                        ) {}
                }

                Column(
                    modifier = drawerMod.padding(horizontal = 14.dp, vertical = 12.dp),
                    verticalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    when (drawerPage) {
                        "root" -> {
                            // Top status bar
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Text(
                                    text = "${node.name} · ${state.remoteTransportLabel}",
                                    color = Color(0xFFF59E0B),
                                    fontSize = 12.sp,
                                    fontWeight = FontWeight.Medium,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                    modifier = Modifier.weight(1f)
                                )
                                IconButton(
                                    onClick = { showOpDrawer = false },
                                    modifier = Modifier.size(26.dp)
                                ) {
                                    Icon(Icons.Default.Close, contentDescription = "关闭", tint = Color.White.copy(alpha = 0.75f), modifier = Modifier.size(16.dp))
                                }
                            }

                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .verticalScroll(rememberScrollState()),
                                verticalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                // Top 4 Square Quick Action Tiles (退出远控 | 旋转屏幕 | 仅观看 | 语音)
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    UuDrawerQuickTile(
                                        icon = Icons.AutoMirrored.Filled.ExitToApp,
                                        label = "退出远控",
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        showOpDrawer = false
                                        onBack()
                                    }
                                    UuDrawerQuickTile(
                                        icon = Icons.Default.ScreenRotation,
                                        label = if (isLandscape) "切竖屏" else "切横屏",
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        setOrientationPref(if (isLandscape) "portrait" else "landscape")
                                        showOpDrawer = false
                                    }
                                    UuDrawerQuickTile(
                                        icon = Icons.Default.Visibility,
                                        label = "仅观看",
                                        active = viewOnlyMode,
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        val nextViewOnly = !viewOnlyMode
                                        if (nextViewOnly && (dragLockActive || doubleTapDragging)) {
                                            dragLockActive = false
                                            doubleTapDragging = false
                                            pointerCoalescer.flushAndFinishDrag(viewportState.pointerX, viewportState.pointerY)
                                        }
                                        viewOnlyMode = nextViewOnly
                                        feedbackBanner = if (viewOnlyMode) "已开启仅观看（锁定触控防误触）" else "已恢复远程操控"
                                    }
                                    UuDrawerQuickTile(
                                        icon = if (isVoiceListening) Icons.Default.Stop else Icons.Default.Mic,
                                        label = "语音控机",
                                        active = isVoiceListening,
                                        activeBg = VisorColors.Primary,
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        showOpDrawer = false
                                        triggerVoice()
                                    }
                                }

                                // Quick Desktop / Mission Control Row right inside More sheet (1 tap away from Portrait Dock!)
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    UuDrawerQuickTile(
                                        icon = Icons.Default.DesktopMac,
                                        label = "显示桌面",
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        triggerShowDesktop()
                                        showOpDrawer = false
                                    }
                                    UuDrawerQuickTile(
                                        icon = Icons.Default.GridView,
                                        label = "所有窗口",
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        triggerMissionControl()
                                        showOpDrawer = false
                                    }
                                    UuDrawerQuickTile(
                                        icon = Icons.Default.ZoomIn,
                                        label = "缩放画面",
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        toggleZoom()
                                        showOpDrawer = false
                                    }
                                    UuDrawerQuickTile(
                                        icon = Icons.Default.TouchApp,
                                        label = "手势/统计",
                                        active = gestureCfg.gesturesEnabled,
                                        modifier = Modifier.weight(1f)
                                    ) {
                                        showOpDrawer = false
                                        showGestureSheet = true
                                    }
                                }

                                Text("操作", color = Color.White.copy(alpha = 0.55f), fontSize = 11.5.sp)

                                // 屏幕方向偏好 (跟随手机 | 竖屏单手 | 横屏全屏)
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                        .padding(10.dp),
                                    verticalArrangement = Arrangement.spacedBy(7.dp)
                                ) {
                                    Text("远控屏幕方向", color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Medium)
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(9.dp))
                                            .background(UuCardBgSoft)
                                            .padding(3.dp)
                                    ) {
                                        listOf(
                                            "auto" to "跟随手机",
                                            "portrait" to "竖屏单手",
                                            "landscape" to "横屏全屏"
                                        ).forEach { (k, lbl) ->
                                            Box(
                                                modifier = Modifier
                                                    .weight(1f)
                                                    .clip(RoundedCornerShape(7.dp))
                                                    .background(if (orientationMode == k) UuBlue else Color.Transparent)
                                                    .clickable { setOrientationPref(k) }
                                                    .padding(vertical = 6.dp),
                                                contentAlignment = Alignment.Center
                                            ) {
                                                Text(lbl, color = Color.White, fontSize = 11.5.sp, fontWeight = if (orientationMode == k) FontWeight.SemiBold else FontWeight.Normal)
                                            }
                                        }
                                    }
                                }

                                // 启用按键映射 Toggle Card
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                        .clickable { keyMappingEnabled = !keyMappingEnabled }
                                        .padding(horizontal = 12.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .size(26.dp)
                                            .clip(RoundedCornerShape(6.dp))
                                            .border(1.2.dp, Color.White.copy(alpha = 0.7f), RoundedCornerShape(6.dp)),
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text("A", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.Bold)
                                    }
                                    Spacer(Modifier.width(10.dp))
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text("启用按键映射", color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Medium)
                                        Text("显示两侧办公快捷圆键与滚轮", color = Color.White.copy(alpha = 0.48f), fontSize = 10.sp)
                                    }
                                    Switch(
                                        checked = keyMappingEnabled,
                                        onCheckedChange = { keyMappingEnabled = it },
                                        colors = SwitchDefaults.colors(
                                            checkedThumbColor = Color.White,
                                            checkedTrackColor = UuBlue,
                                            uncheckedThumbColor = Color.White,
                                            uncheckedTrackColor = Color(0xFF3E4452)
                                        )
                                    )
                                }

                                // 「屏幕触控」 | 「鼠标指针」 Segmented Control (UU signature!)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                        .padding(3.dp)
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .weight(1f)
                                            .clip(RoundedCornerShape(9.dp))
                                            .background(if (!pointerMode) UuBlue else Color.Transparent)
                                            .clickable {
                                                pointerMode = false
                                                feedbackBanner = "屏幕触控：点哪点哪"
                                            }
                                            .padding(vertical = 10.dp),
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text(
                                            "屏幕触控",
                                            color = Color.White,
                                            fontSize = 13.sp,
                                            fontWeight = if (!pointerMode) FontWeight.SemiBold else FontWeight.Normal
                                        )
                                    }
                                    Box(
                                        modifier = Modifier
                                            .weight(1f)
                                            .clip(RoundedCornerShape(9.dp))
                                            .background(if (pointerMode) UuBlue else Color.Transparent)
                                            .clickable {
                                                pointerMode = true
                                                feedbackBanner = "鼠标指针：滑屏移动光标"
                                            }
                                            .padding(vertical = 10.dp),
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text(
                                            "鼠标指针",
                                            color = Color.White,
                                            fontSize = 13.sp,
                                            fontWeight = if (pointerMode) FontWeight.SemiBold else FontWeight.Normal
                                        )
                                    }
                                }

                                // Navigation Rows (发图给 Antigravity / 显示 / 远程终端 / 更多 / 远程操作)
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                ) {
                                    UuDrawerNavRow(
                                        icon = Icons.Default.AddPhotoAlternate,
                                        title = "发图给 Antigravity",
                                        subtitle = if (remoteAgyImages.isNotEmpty()) "${remoteAgyImages.size}张待发" else "截屏/选图"
                                    ) { drawerPage = "antigravity" }
                                    HorizontalDivider(color = Color.White.copy(alpha = 0.08f), thickness = 0.6.dp)
                                    UuDrawerNavRow(
                                        icon = Icons.Default.Monitor,
                                        title = "显示",
                                        subtitle = (if (streamMode == "manual") "" else if (state.remoteTransportLabel == "Cloud H264")
                                            "云端上限 ${if (streamMode == "eco") 20 else targetFps.coerceIn(15, 24)} 帧 · "
                                            else "目标 $targetFps 帧 · ") + when (streamMode) {
                                            "uhd" -> "超清"; "hd" -> "高清"; "eco" -> "省流"; "manual" -> "手动"; else -> "流畅"
                                        }
                                    ) { drawerPage = "display" }
                                    HorizontalDivider(color = Color.White.copy(alpha = 0.08f), thickness = 0.6.dp)
                                    UuDrawerNavRow(
                                        icon = Icons.Default.Terminal,
                                        title = "远程终端",
                                        subtitle = "Shell"
                                    ) { drawerPage = "terminal" }
                                    HorizontalDivider(color = Color.White.copy(alpha = 0.08f), thickness = 0.6.dp)
                                    UuDrawerNavRow(
                                        icon = Icons.Default.MoreHoriz,
                                        title = "更多",
                                        subtitle = "${state.remoteLiveKbps}K"
                                    ) { drawerPage = "more" }
                                    HorizontalDivider(color = Color.White.copy(alpha = 0.08f), thickness = 0.6.dp)
                                    UuDrawerNavRow(
                                        icon = Icons.Default.PowerSettingsNew,
                                        title = "远程系统操作",
                                        subtitle = "锁屏/桌面"
                                    ) { drawerPage = "power" }
                                }
                            }
                        }

                        "antigravity" -> {
                            UuDrawerSubHeader(title = "发图给 Antigravity") { drawerPage = "root" }
                            Column(
                                modifier = Modifier
                                    .weight(1f)
                                    .imePadding()
                                    .verticalScroll(rememberScrollState()),
                                verticalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                Text(
                                    text = "将当前远控画面或手机相册截图直接发给 ${node.name} 的 Antigravity 分析与执行。",
                                    color = Color.White.copy(alpha = 0.62f),
                                    fontSize = 11.5.sp,
                                    lineHeight = 16.sp
                                )
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Button(
                                        onClick = captureLiveRemoteFrame,
                                        modifier = Modifier.weight(1f),
                                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                                        shape = RoundedCornerShape(10.dp),
                                        colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                                    ) {
                                        Icon(Icons.Default.CameraAlt, contentDescription = null, modifier = Modifier.size(15.dp))
                                        Spacer(Modifier.width(5.dp))
                                        Text("截当前屏", fontSize = 12.sp, maxLines = 1)
                                    }
                                    Button(
                                        onClick = {
                                            remotePhotoPicker.launch(
                                                PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)
                                            )
                                        },
                                        modifier = Modifier.weight(1f),
                                        contentPadding = PaddingValues(horizontal = 8.dp, vertical = 8.dp),
                                        shape = RoundedCornerShape(10.dp),
                                        colors = ButtonDefaults.buttonColors(containerColor = UuCardBg)
                                    ) {
                                        Icon(Icons.Default.AddPhotoAlternate, contentDescription = null, modifier = Modifier.size(15.dp))
                                        Spacer(Modifier.width(5.dp))
                                        Text("选照片", fontSize = 12.sp, maxLines = 1)
                                    }
                                }

                                // Reuses the shared ImageAttachmentTray component
                                ImageAttachmentTray(
                                    items = remoteAgyImages,
                                    errorText = remoteAttachError,
                                    darkGlass = true,
                                    onRemove = { lid -> remoteAgyImages.removeAll { it.localId == lid } },
                                    onRetry = { lid ->
                                        val idx = remoteAgyImages.indexOfFirst { it.localId == lid }
                                        if (idx >= 0) {
                                            val retrying = remoteAgyImages[idx].copy(status = "uploading", error = "")
                                            remoteAgyImages[idx] = retrying
                                            remoteAttachError = ""
                                            startRemoteUpload(retrying)
                                        }
                                    },
                                    onDismissError = { remoteAttachError = "" }
                                )

                                OutlinedTextField(
                                    value = remoteAgyInput,
                                    onValueChange = { remoteAgyInput = it },
                                    placeholder = {
                                        Text(
                                            "输入排查要求（可选，如：帮我分析这个报错并修复）…",
                                            fontSize = 12.sp,
                                            color = Color.White.copy(alpha = 0.42f)
                                        )
                                    },
                                    modifier = Modifier.fillMaxWidth(),
                                    minLines = 3,
                                    maxLines = 5,
                                    colors = OutlinedTextFieldDefaults.colors(
                                        focusedTextColor = Color.White,
                                        unfocusedTextColor = Color.White,
                                        focusedContainerColor = UuCardBg,
                                        unfocusedContainerColor = UuCardBg,
                                        focusedBorderColor = VisorColors.Primary,
                                        unfocusedBorderColor = UuRing
                                    ),
                                    shape = RoundedCornerShape(12.dp)
                                )

                                Button(
                                    enabled = !remoteDraft.sending && !state.sendingCommand,
                                    onClick = {
                                        val txt = remoteAgyInput.trim()
                                        when {
                                            txt.isBlank() && remoteAgyImages.isEmpty() -> {
                                                remoteAttachError = "请先截取当前画面、选择图片或输入指令"
                                            }
                                            remoteAgyImages.any { it.status == "uploading" } -> {
                                                remoteAttachError = "图片正在上传中，请稍候…"
                                            }
                                            remoteAgyImages.any { it.status == "error" } -> {
                                                remoteAttachError = "有图片上传失败，请重试或删除"
                                            }
                                            else -> {
                                                val ids = remoteAgyImages.mapNotNull { it.attachmentId.takeIf(String::isNotBlank) }
                                                remoteAttachError = ""
                                                remoteDraft.submit { complete ->
                                                    onSendAntigravityWithAttachments(
                                                        txt, ids,
                                                        { msg -> if (visibleDraft === remoteDraft) feedbackBanner = msg },
                                                        { tid -> if (visibleDraft === remoteDraft) activeRemoteTaskId = tid },
                                                        { accepted ->
                                                            complete(accepted)
                                                            if (visibleDraft === remoteDraft) {
                                                                if (!accepted) remoteAttachError = "发送未确认，已保留草稿。请先核对任务列表。"
                                                                else if (drawerPage == "antigravity" && remoteAgyInput.isBlank() && remoteAgyImages.isEmpty()) {
                                                                    showOpDrawer = false
                                                                    drawerPage = "root"
                                                                }
                                                            }
                                                        }
                                                    )
                                                }
                                            }
                                        }
                                    },
                                    modifier = Modifier.fillMaxWidth(),
                                    shape = RoundedCornerShape(11.dp),
                                    colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                                ) {
                                    Text(if (remoteDraft.sending) "发送中…" else "发送给 Antigravity 执行", fontSize = 13.sp, fontWeight = FontWeight.SemiBold)
                                }
                            }
                        }

                        "display" -> {
                            UuDrawerSubHeader(title = "显示") { drawerPage = "root" }
                            Column(
                                modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
                                verticalArrangement = Arrangement.spacedBy(12.dp)
                            ) {
                                Text("帧率与画面", color = Color.White.copy(alpha = 0.6f), fontSize = 12.sp)
                                // FPS selector (15 / 24 / 30 / 60)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(11.dp))
                                        .background(UuCardBg)
                                        .padding(3.dp)
                                ) {
                                    listOf(15, 24, 30, 60).forEach { fps ->
                                        Box(
                                            modifier = Modifier
                                                .weight(1f)
                                                .clip(RoundedCornerShape(8.dp))
                                                .background(if (targetFps == fps) UuBlue else Color.Transparent)
                                                .clickable { targetFps = fps }
                                                .padding(vertical = 8.dp),
                                            contentAlignment = Alignment.Center
                                        ) {
                                            Text("${fps}帧", color = Color.White, fontSize = 12.sp, fontWeight = if (targetFps == fps) FontWeight.SemiBold else FontWeight.Normal)
                                        }
                                    }
                                }

                                // Quality presets (流畅 / 高清 / 超清 / 省流 / 手动)
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(11.dp))
                                        .background(UuCardBg)
                                        .padding(3.dp)
                                ) {
                                    listOf(
                                        "smooth" to "流畅",
                                        "hd" to "高清",
                                        "uhd" to "超清",
                                        "eco" to "省流",
                                        "manual" to "手动"
                                    ).forEach { (mode, lbl) ->
                                        Box(
                                            modifier = Modifier
                                                .weight(1f)
                                                .clip(RoundedCornerShape(8.dp))
                                                .background(if (streamMode == mode) UuBlue else Color.Transparent)
                                                .clickable { streamMode = mode }
                                                .padding(vertical = 8.dp),
                                            contentAlignment = Alignment.Center
                                        ) {
                                            Text(lbl, color = Color.White, fontSize = 11.5.sp, fontWeight = if (streamMode == mode) FontWeight.SemiBold else FontWeight.Normal)
                                        }
                                    }
                                }

                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(10.dp))
                                        .background(UuCardBgSoft)
                                        .clickable { onCaptureScreen() }
                                        .padding(horizontal = 12.dp, vertical = 9.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Icon(Icons.Default.Refresh, contentDescription = null, tint = UuBlue, modifier = Modifier.size(16.dp))
                                    Spacer(Modifier.width(8.dp))
                                    Text("立即刷新一帧高清画面", color = Color.White, fontSize = 12.sp)
                                }

                                // Multi-Display Manager (matches UU c_19.png!)
                                Text("多显示屏管理", color = Color.White.copy(alpha = 0.6f), fontSize = 12.sp)
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                ) {
                                    val list = if (displays.isNotEmpty()) displays else listOf()
                                    if (list.isEmpty()) {
                                        Text(
                                            "显示屏 1（${state.remoteScreenWidth} × ${state.remoteScreenHeight}）",
                                            color = Color.White,
                                            fontSize = 12.5.sp,
                                            modifier = Modifier.padding(12.dp)
                                        )
                                    } else {
                                        list.forEachIndexed { idx, d ->
                                            val selected = state.activeDisplayIndex == d.index
                                            if (idx > 0) HorizontalDivider(color = Color.White.copy(alpha = 0.08f), thickness = 0.6.dp)
                                            Row(
                                                modifier = Modifier
                                                    .fillMaxWidth()
                                                    .clickable { onSwitchDisplay(d.index) }
                                                    .padding(horizontal = 12.dp, vertical = 11.dp),
                                                verticalAlignment = Alignment.CenterVertically
                                            ) {
                                                Box(
                                                    modifier = Modifier
                                                        .size(16.dp)
                                                        .clip(CircleShape)
                                                        .border(1.5.dp, if (selected) UuBlue else Color.White.copy(alpha = 0.45f), CircleShape),
                                                    contentAlignment = Alignment.Center
                                                ) {
                                                    if (selected) {
                                                        Box(modifier = Modifier.size(8.dp).clip(CircleShape).background(UuBlue))
                                                    }
                                                }
                                                Spacer(Modifier.width(10.dp))
                                                Column(modifier = Modifier.weight(1f)) {
                                                    Text(
                                                        "显示屏 ${d.index}（${d.name}）",
                                                        color = Color.White,
                                                        fontSize = 12.5.sp,
                                                        fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                                        maxLines = 1,
                                                        overflow = TextOverflow.Ellipsis
                                                    )
                                                    if (d.width > 0 && d.height > 0) {
                                                        Text(
                                                            "${d.width.toInt()} × ${d.height.toInt()}",
                                                            color = Color.White.copy(alpha = 0.5f),
                                                            fontSize = 10.5.sp
                                                        )
                                                    }
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                        }

                        "terminal" -> {
                            UuDrawerSubHeader(title = "远程终端") { drawerPage = "root" }
                            Column(
                                modifier = Modifier.weight(1f).imePadding(),
                                verticalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                Box(
                                    modifier = Modifier
                                        .weight(1f)
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(10.dp))
                                        .background(Color(0xFF0E1015))
                                        .verticalScroll(rememberScrollState())
                                        .padding(10.dp)
                                ) {
                                    Text(
                                        text = state.remoteTermLog.ifBlank { "$ 在此输入命令并在 ${node.name} 上执行…" },
                                        color = Color(0xFF86EFAC),
                                        fontFamily = FontFamily.Monospace,
                                        fontSize = 11.5.sp,
                                        lineHeight = 16.sp
                                    )
                                }
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    OutlinedTextField(
                                        value = termCmd,
                                        onValueChange = { termCmd = it },
                                        placeholder = { Text("输入命令…", fontSize = 12.sp, color = Color.White.copy(alpha = 0.4f)) },
                                        modifier = Modifier.weight(1f),
                                        singleLine = true,
                                        colors = OutlinedTextFieldDefaults.colors(
                                            focusedTextColor = Color.White,
                                            unfocusedTextColor = Color.White,
                                            focusedContainerColor = UuCardBg,
                                            unfocusedContainerColor = UuCardBg,
                                            focusedBorderColor = UuBlue,
                                            unfocusedBorderColor = UuRing
                                        ),
                                        shape = RoundedCornerShape(10.dp),
                                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                                        keyboardActions = KeyboardActions(onSend = {
                                            if (termCmd.isNotBlank()) {
                                                onRunTermCommand(termCmd)
                                                termCmd = ""
                                            }
                                        })
                                    )
                                    Button(
                                        onClick = {
                                            if (termCmd.isNotBlank()) {
                                                onRunTermCommand(termCmd)
                                                termCmd = ""
                                            }
                                        },
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                                        shape = RoundedCornerShape(10.dp),
                                        colors = ButtonDefaults.buttonColors(containerColor = UuBlue)
                                    ) { Text("执行", fontSize = 12.sp) }
                                }
                            }
                        }

                        "more" -> {
                            UuDrawerSubHeader(title = "更多") { drawerPage = "root" }
                            Column(
                                modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
                                verticalArrangement = Arrangement.spacedBy(10.dp)
                            ) {
                                // Live Network Telemetry Card
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                        .padding(12.dp),
                                    verticalArrangement = Arrangement.spacedBy(4.dp)
                                ) {
                                    Text("网络状态", color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Medium)
                                    Text(
                                        "链路：${state.remoteTransportLabel}  ·  ${showFps} FPS  ·  ${state.remoteLiveKbps} Kbps",
                                        color = Color(0xFF4ADE80),
                                        fontSize = 11.5.sp,
                                        fontFamily = FontFamily.Monospace
                                    )
                                    if (state.remoteScreenWidth > 0) {
                                        Text(
                                            "画面：${state.remoteScreenWidth} × ${state.remoteScreenHeight}",
                                            color = Color.White.copy(alpha = 0.6f),
                                            fontSize = 11.sp
                                        )
                                    }
                                }

                                // One-tap & Voice Diagnostic Blackbox Upload Card
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                        .padding(10.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Text("问题排查 · 语音/一键上报日志", color = Color.White, fontSize = 13.sp, fontWeight = FontWeight.Medium)
                                    Text(
                                        "自动打包手机操作轨迹、链路参数与 Mac 端坐标日志传给开发者排查",
                                        color = Color.White.copy(alpha = 0.52f),
                                        fontSize = 10.5.sp
                                    )
                                    Button(
                                        onClick = {
                                            if (isVoiceListening && voiceReportMode) {
                                                triggerVoice()
                                            } else {
                                                voiceReportMode = true
                                                showOpDrawer = false
                                                triggerVoice()
                                            }
                                        },
                                        enabled = !state.uploadingDiag,
                                        modifier = Modifier.fillMaxWidth(),
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                        shape = RoundedCornerShape(9.dp),
                                        colors = ButtonDefaults.buttonColors(
                                            containerColor = if (isVoiceListening && voiceReportMode) Color(0xFFEF4444) else VisorColors.Primary
                                        )
                                    ) {
                                        Icon(
                                            imageVector = if (isVoiceListening && voiceReportMode) Icons.Default.Stop else Icons.Default.Mic,
                                            contentDescription = null,
                                            modifier = Modifier.size(16.dp)
                                        )
                                        Spacer(Modifier.width(6.dp))
                                        Text(
                                            if (isVoiceListening && voiceReportMode) "说完点此立即上报" else "语音说出问题并上报",
                                            fontSize = 12.sp,
                                            fontWeight = FontWeight.SemiBold
                                        )
                                    }
                                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                        OutlinedTextField(
                                            value = diagNote,
                                            onValueChange = { diagNote = it },
                                            placeholder = { Text("简述现象（选填）", fontSize = 11.5.sp, color = Color.White.copy(alpha = 0.4f)) },
                                            modifier = Modifier.weight(1f),
                                            singleLine = true,
                                            colors = OutlinedTextFieldDefaults.colors(
                                                focusedTextColor = Color.White,
                                                unfocusedTextColor = Color.White,
                                                focusedContainerColor = UuCardBgSoft,
                                                unfocusedContainerColor = UuCardBgSoft,
                                                focusedBorderColor = UuBlue,
                                                unfocusedBorderColor = UuRing
                                            ),
                                            shape = RoundedCornerShape(9.dp)
                                        )
                                        Button(
                                            onClick = {
                                                val noteToSend = diagNote
                                                diagNote = ""
                                                onUploadDiag(noteToSend) { msg ->
                                                    feedbackBanner = msg
                                                }
                                            },
                                            enabled = !state.uploadingDiag,
                                            contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                                            shape = RoundedCornerShape(9.dp),
                                            colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                                        ) {
                                            Text(if (state.uploadingDiag) "上传中…" else "上报", fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                                        }
                                    }
                                }

                                // Auto-hide toolbar toggle
                                Row(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                        .clickable { autoHideToolbar = !autoHideToolbar }
                                        .padding(horizontal = 12.dp, vertical = 8.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text("自动隐藏工具栏", color = Color.White, fontSize = 13.sp)
                                        Text("隐藏左右栏以获得最大画面，点击右上角唤出", color = Color.White.copy(alpha = 0.48f), fontSize = 10.sp)
                                    }
                                    Switch(
                                        checked = autoHideToolbar,
                                        onCheckedChange = { autoHideToolbar = it },
                                        colors = SwitchDefaults.colors(
                                            checkedThumbColor = Color.White,
                                            checkedTrackColor = UuBlue,
                                            uncheckedThumbColor = Color.White,
                                            uncheckedTrackColor = Color(0xFF3E4452)
                                        )
                                    )
                                }

                                // Voice mode segmented toggle
                                Column(
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .clip(RoundedCornerShape(12.dp))
                                        .background(UuCardBg)
                                        .padding(10.dp),
                                    verticalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Text("默认语音动作", color = Color.White, fontSize = 13.sp)
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(9.dp))
                                            .background(UuCardBgSoft)
                                            .padding(3.dp)
                                    ) {
                                        listOf(
                                            "dispatch" to "下发任务",
                                            "type_enter" to "输入并⏎",
                                            "type" to "仅打字"
                                        ).forEach { (modeKey, modeLbl) ->
                                            Box(
                                                modifier = Modifier
                                                    .weight(1f)
                                                    .clip(RoundedCornerShape(7.dp))
                                                    .background(if (voiceActionMode == modeKey) VisorColors.Primary else Color.Transparent)
                                                    .clickable { voiceActionMode = modeKey }
                                                    .padding(vertical = 7.dp),
                                                contentAlignment = Alignment.Center
                                            ) {
                                                Text(modeLbl, color = Color.White, fontSize = 11.5.sp)
                                            }
                                        }
                                    }
                                }

                                // Quick launch any Mac App
                                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                    OutlinedTextField(
                                        value = appToOpen,
                                        onValueChange = { appToOpen = it },
                                        placeholder = { Text("打开应用（如 Cursor）", fontSize = 12.sp, color = Color.White.copy(alpha = 0.4f)) },
                                        modifier = Modifier.weight(1f),
                                        singleLine = true,
                                        colors = OutlinedTextFieldDefaults.colors(
                                            focusedTextColor = Color.White,
                                            unfocusedTextColor = Color.White,
                                            focusedContainerColor = UuCardBg,
                                            unfocusedContainerColor = UuCardBg,
                                            focusedBorderColor = UuBlue,
                                            unfocusedBorderColor = UuRing
                                        ),
                                        shape = RoundedCornerShape(10.dp),
                                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                                        keyboardActions = KeyboardActions(onSend = {
                                            if (appToOpen.isNotBlank()) {
                                                guardEditable {
                                                    onSendInput(ComputerUseActionDto(action = "open_app", display = state.activeDisplayIndex, appName = appToOpen.trim()))
                                                    feedbackBanner = "打开 ${appToOpen.trim()}"
                                                }
                                                appToOpen = ""
                                                showOpDrawer = false
                                            }
                                        })
                                    )
                                    Button(
                                        onClick = {
                                            if (appToOpen.isNotBlank()) {
                                                guardEditable {
                                                    onSendInput(ComputerUseActionDto(action = "open_app", display = state.activeDisplayIndex, appName = appToOpen.trim()))
                                                    feedbackBanner = "打开 ${appToOpen.trim()}"
                                                }
                                                appToOpen = ""
                                                showOpDrawer = false
                                            }
                                        },
                                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 4.dp),
                                        shape = RoundedCornerShape(10.dp),
                                        colors = ButtonDefaults.buttonColors(containerColor = UuBlue)
                                    ) { Text("启动", fontSize = 12.sp) }
                                }
                            }
                        }

                        "power" -> {
                            UuDrawerSubHeader(title = "远程系统操作") { drawerPage = "root" }
                            Column(
                                modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
                                verticalArrangement = Arrangement.spacedBy(8.dp)
                            ) {
                                UuDrawerActionRow(Icons.Default.DesktopMac, "显示桌面") {
                                    triggerShowDesktop()
                                    showOpDrawer = false
                                }
                                UuDrawerActionRow(Icons.Default.GridView, "展示所有窗口（调度中心）") {
                                    triggerMissionControl()
                                    showOpDrawer = false
                                }
                                UuDrawerActionRow(Icons.Default.WbSunny, "唤醒 Mac 屏幕") {
                                    guardEditable {
                                        onSendInput(ComputerUseActionDto(action = "wake_screen", display = state.activeDisplayIndex))
                                        feedbackBanner = "已发送唤醒指令"
                                    }
                                    showOpDrawer = false
                                }
                                UuDrawerActionRow(Icons.Default.Lock, "锁定 Mac 屏幕（⌃⌘Q）") {
                                    guardEditable {
                                        onSendInput(ComputerUseActionDto(action = "lock_screen", display = state.activeDisplayIndex))
                                        feedbackBanner = "已锁屏"
                                    }
                                    showOpDrawer = false
                                }
                            }
                        }
                    }
                }
            }
        }

        // === Dual-Mode Remote Keyboard Panel (smooth slide-up animation!) ===
        AnimatedVisibility(
            visible = showQuickInput,
            modifier = Modifier.align(Alignment.BottomCenter),
            enter = fadeIn(tween(140)) + slideInVertically(tween(180)) { it / 2 },
            exit = fadeOut(tween(110)) + slideOutVertically(tween(150)) { it / 2 }
        ) {
            LaunchedEffect(showQuickInput, virtualKbMode) {
                if (virtualKbMode == "phone") {
                    delay(80L)
                    runCatching { phoneImeFocus.requestFocus() }
                    keyboardController?.show()
                } else {
                    keyboardController?.hide()
                }
            }

            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .windowInsetsPadding(WindowInsets.navigationBars.union(WindowInsets.ime))
                    .background(Color(0xF5111319))
                    .border(0.6.dp, UuRing)
                    .padding(horizontal = 8.dp, vertical = 5.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp)
            ) {
                // Row 1: Phone/Mac switcher + High-Frequency Edit Keys FIRST (zero horizontal scroll to Copy/Paste/SelectAll!)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(5.dp)
                ) {
                    Row(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(Color(0xFF1F232D))
                            .padding(2.dp)
                    ) {
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (virtualKbMode == "phone") UuBlue else Color.Transparent)
                                .clickable { virtualKbMode = "phone" }
                                .padding(horizontal = 9.dp, vertical = 3.dp)
                        ) {
                            Text("手机", color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
                        }
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(999.dp))
                                .background(if (virtualKbMode == "mac") UuBlue else Color.Transparent)
                                .clickable { virtualKbMode = "mac" }
                                .padding(horizontal = 9.dp, vertical = 3.dp)
                        ) {
                            Text("Mac", color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
                        }
                    }

                    Row(
                        modifier = Modifier.weight(1f).horizontalScroll(rememberScrollState()),
                        horizontalArrangement = Arrangement.spacedBy(4.dp),
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        UuMiniKey("全选") { sendHotkey(listOf("cmd", "a"), "⌘A 全选") }
                        UuMiniKey("复制") { sendHotkey(listOf("cmd", "c"), "⌘C 复制") }
                        UuMiniKey("粘贴") { sendHotkey(listOf("cmd", "v"), "⌘V 粘贴") }
                        UuMiniKey("贴手机", accent = true) { pastePhoneClipboard() }
                        UuMiniKey("拉电脑") { pullMacClipboardNow() }
                        UuMiniKey("剪贴板", active = state.clipboardUnread > 0) { onOpenClipboard() }
                        UuMiniKey("撤销") { sendHotkey(listOf("cmd", "z"), "⌘Z 撤销") }
                        UuMiniKey("清空") { clearFocusedInput() }
                        UuMiniKey("剪切") { sendHotkey(listOf("cmd", "x"), "⌘X 剪切") }
                        UuMiniKey("重做") { sendHotkey(listOf("cmd", "shift", "z"), "⌘⇧Z 重做") }
                    }

                    IconButton(
                        onClick = {
                            keyboardController?.hide()
                            showQuickInput = false
                        },
                        modifier = Modifier.size(28.dp)
                    ) {
                        Icon(Icons.Default.Close, contentDescription = "收起键盘", tint = Color.White.copy(alpha = 0.8f), modifier = Modifier.size(16.dp))
                    }
                }

                // Row 2: Sticky Mac Modifiers + Dev/Chat Combos + Cursor Navigation
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .horizontalScroll(rememberScrollState()),
                    horizontalArrangement = Arrangement.spacedBy(4.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    UuMiniKey("⌘", active = cmdSticky) { cmdSticky = !cmdSticky }
                    UuMiniKey("⌃", active = ctrlSticky) { ctrlSticky = !ctrlSticky }
                    UuMiniKey("⌥", active = optSticky) { optSticky = !optSticky }
                    UuMiniKey("⇧", active = shiftSticky) { shiftSticky = !shiftSticky }
                    UuMiniKey("⇧⏎ 换行") { sendHotkey(listOf("shift", "enter"), "⇧⏎ 换行") }
                    UuMiniKey("Esc") { sendHotkey(listOf("esc"), "Esc") }
                    UuMiniKey("Tab") { sendHotkey(listOf("tab"), "Tab") }
                    UuMiniKey("中/英") { sendHotkey(listOf("ctrl", "space"), "⌃Space 切换输入法") }
                    UuMiniKey("⌘S") { sendHotkey(listOf("cmd", "s"), "⌘S 保存") }
                    UuMiniKey("⌘F") { sendHotkey(listOf("cmd", "f"), "⌘F 查找") }
                    UuMiniKey("⌘K") { sendHotkey(listOf("cmd", "k"), "⌘K 命令面板") }
                    UuMiniKey("⌘⇥") { sendHotkey(listOf("cmd", "tab"), "⌘Tab 切换应用") }
                    UuMiniKey("⌘W") { sendHotkey(listOf("cmd", "w"), "⌘W 关闭") }
                    UuMiniKey("⌃C") { sendHotkey(listOf("ctrl", "c"), "⌃C 中断") }
                    UuMiniKey("←") { sendHotkey(listOf("left"), null) }
                    UuMiniKey("→") { sendHotkey(listOf("right"), null) }
                    UuMiniKey("↑") { sendHotkey(listOf("up"), null) }
                    UuMiniKey("↓") { sendHotkey(listOf("down"), null) }
                    UuMiniKey("行首") { sendHotkey(listOf("cmd", "left"), "⌘← 行首") }
                    UuMiniKey("行尾") { sendHotkey(listOf("cmd", "right"), "⌘→ 行尾") }
                    UuMiniKey("⏎") { sendHotkey(listOf("enter"), null) }
                    UuMiniKey("⌫") { sendHotkey(listOf("backspace"), null) }
                }

                if (virtualKbMode == "phone") {
                    // Direct real-time IME bridge: NO duplicate phone text box!
                    // Typing on the phone's system keyboard streams straight to the focused Mac field.
                    val composingText = if (imeFieldValue.composition != null) {
                        imeFieldValue.text.removePrefix(imeSentinel)
                    } else ""
                    if (composingText.isNotBlank()) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .padding(top = 2.dp),
                            verticalAlignment = Alignment.CenterVertically
                        ) {
                            Text(
                                text = "输入中：$composingText",
                                color = Color.White.copy(alpha = 0.72f),
                                fontSize = 11.5.sp,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                        }
                    }
                    BasicTextField(
                        value = imeFieldValue,
                        onValueChange = { next ->
                            if (next.composition != null) {
                                imeFieldValue = next
                            } else if (next.text.isEmpty()) {
                                sendHotkey(listOf("backspace"), null)
                                imeFieldValue = TextFieldValue(imeSentinel, TextRange(1))
                            } else if (next.text != imeSentinel) {
                                val committed = when {
                                    next.text.startsWith(imeSentinel) -> next.text.substring(1)
                                    next.text.endsWith(imeSentinel) -> next.text.dropLast(1)
                                    else -> next.text
                                }
                                if (committed.isNotEmpty()) {
                                    val hasStickyMod = cmdSticky || ctrlSticky || optSticky || shiftSticky
                                    val singleChar = if (committed.length == 1) committed[0] else null
                                    val stickyKeyCode = if (hasStickyMod && singleChar != null && singleChar.code in 32..126) {
                                        if (singleChar == ' ') "space" else singleChar.lowercaseChar().toString()
                                    } else null

                                    if (stickyKeyCode != null) {
                                        val modSummary = buildString {
                                            if (cmdSticky) append("⌘")
                                            if (ctrlSticky) append("⌃")
                                            if (optSticky) append("⌥")
                                            if (shiftSticky) append("⇧")
                                            append(if (stickyKeyCode == "space") "Space" else stickyKeyCode.uppercase())
                                        }
                                        sendHotkey(listOf(stickyKeyCode), "已发送 $modSummary")
                                    } else {
                                        guardEditable {
                                            if (committed.endsWith("\n")) {
                                                val clean = committed.trimEnd('\n')
                                                if (clean.isNotEmpty()) {
                                                    onSendInput(ComputerUseActionDto(action = "type_enter", display = state.activeDisplayIndex, text = clean))
                                                } else {
                                                    sendHotkey(listOf("enter"), null)
                                                }
                                            } else {
                                                onSendInput(ComputerUseActionDto(action = "type", display = state.activeDisplayIndex, text = committed))
                                            }
                                        }
                                    }
                                }
                                imeFieldValue = TextFieldValue(imeSentinel, TextRange(1))
                            } else {
                                imeFieldValue = TextFieldValue(imeSentinel, TextRange(1))
                            }
                        },
                        modifier = Modifier
                            .size(1.dp)
                            .alpha(0f)
                            .focusRequester(phoneImeFocus),
                        singleLine = true,
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = {
                            val pending = imeFieldValue.text.removePrefix(imeSentinel)
                            if (pending.isNotEmpty()) {
                                guardEditable {
                                    onSendInput(ComputerUseActionDto(action = "type_enter", display = state.activeDisplayIndex, text = pending))
                                }
                            } else {
                                sendHotkey(listOf("enter"), null)
                            }
                            imeFieldValue = TextFieldValue(imeSentinel, TextRange(1))
                        })
                    )
                } else {
                    MacVirtualKeyboard(
                        fnLayer = fnLayer,
                        cmdActive = cmdSticky,
                        ctrlActive = ctrlSticky,
                        optActive = optSticky,
                        shiftActive = shiftSticky,
                        onToggleFn = { fnLayer = !fnLayer },
                        onToggleCmd = { cmdSticky = !cmdSticky },
                        onToggleCtrl = { ctrlSticky = !ctrlSticky },
                        onToggleOpt = { optSticky = !optSticky },
                        onToggleShift = { shiftSticky = !shiftSticky },
                        onPressKey = { keyCode -> sendHotkey(listOf(keyCode), null) }
                    )
                }
            }
        }

        // Lightweight non-blocking top-center Gesture HUD capsule (0.85s fade or active while double-tap dragging)
        AnimatedVisibility(
            visible = gestureHudText.isNotBlank() || doubleTapDragging,
            modifier = Modifier
                .align(Alignment.TopCenter)
                .padding(top = if (isLandscape) 14.dp else 56.dp),
            enter = fadeIn(tween(130)),
            exit = fadeOut(tween(180))
        ) {
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xD911141C))
                    .border(
                        0.8.dp,
                        if (doubleTapDragging) VisorColors.Primary.copy(alpha = 0.85f) else Color.White.copy(alpha = 0.16f),
                        RoundedCornerShape(999.dp)
                    )
                    .padding(horizontal = 13.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Icon(
                    imageVector = Icons.Default.TouchApp,
                    contentDescription = null,
                    tint = VisorColors.Primary,
                    modifier = Modifier.size(14.dp)
                )
                Text(
                    text = if (doubleTapDragging) "双击按住拖拽中" else gestureHudText,
                    color = Color.White,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1
                )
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
}

// === UU-Style Minimal Sidebar & Drawer Components ===

@Composable
private fun UuTelemetryBlock(
    transport: String,
    fps: Int,
    kbps: Int,
    heightPx: Int,
    modifier: Modifier = Modifier
) {
    Column(
        modifier = modifier,
        verticalArrangement = Arrangement.spacedBy(1.dp)
    ) {
        Text(
            text = transport,
            color = if (transport.startsWith("UDP")) Color(0xFF4ADE80).copy(alpha = 0.78f) else Color.White.copy(alpha = 0.48f),
            fontSize = 8.5.sp,
            fontFamily = FontFamily.Monospace
        )
        Text(
            text = "${fps}fps",
            color = Color.White.copy(alpha = 0.42f),
            fontSize = 8.5.sp,
            fontFamily = FontFamily.Monospace
        )
        Text(
            text = "${kbps}Kbps",
            color = Color.White.copy(alpha = 0.38f),
            fontSize = 8.sp,
            fontFamily = FontFamily.Monospace
        )
        if (heightPx > 0) {
            Text(
                text = "${heightPx}P",
                color = Color.White.copy(alpha = 0.38f),
                fontSize = 8.sp,
                fontFamily = FontFamily.Monospace
            )
        }
    }
}

@Composable
private fun Modifier.voiceTapOrHold(
    isListening: Boolean,
    isTranscribing: Boolean,
    onStart: () -> Unit,
    onStop: () -> Unit,
    onCancel: () -> Unit
): Modifier {
    val curListening by rememberUpdatedState(isListening)
    val curTranscribing by rememberUpdatedState(isTranscribing)
    val curStart by rememberUpdatedState(onStart)
    val curStop by rememberUpdatedState(onStop)
    val curCancel by rememberUpdatedState(onCancel)
    return this.pointerInput(Unit) {
        awaitEachGesture {
            awaitFirstDown(requireUnconsumed = false)
            if (curTranscribing) {
                waitForUpOrCancellation()
                curCancel()
                return@awaitEachGesture
            }
            if (curListening) {
                waitForUpOrCancellation()
                curStop()
                return@awaitEachGesture
            }
            val downMs = System.currentTimeMillis()
            curStart()
            waitForUpOrCancellation()
            val heldMs = System.currentTimeMillis() - downMs
            if (heldMs >= 450L && curListening) {
                curStop()
            }
        }
    }
}

@Composable
private fun UuVoiceSideItem(
    isListening: Boolean,
    isTranscribing: Boolean,
    onStart: () -> Unit,
    onStop: () -> Unit,
    onCancel: () -> Unit
) {
    val bgColor = when {
        isListening -> Color(0xFFEF4444)
        isTranscribing -> VisorColors.Primary.copy(alpha = 0.72f)
        else -> VisorColors.Primary.copy(alpha = 0.22f)
    }
    val borderColor = when {
        isListening -> Color(0xFFFCA5A5)
        else -> VisorColors.Primary.copy(alpha = 0.78f)
    }
    Column(
        modifier = Modifier
            .clip(RoundedCornerShape(12.dp))
            .voiceTapOrHold(
                isListening = isListening,
                isTranscribing = isTranscribing,
                onStart = onStart,
                onStop = onStop,
                onCancel = onCancel
            )
            .padding(horizontal = 4.dp, vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(3.dp)
    ) {
        Box(
            modifier = Modifier
                .size(34.dp)
                .clip(CircleShape)
                .background(bgColor)
                .border(1.2.dp, borderColor, CircleShape),
            contentAlignment = Alignment.Center
        ) {
            if (isTranscribing) {
                CircularProgressIndicator(
                    modifier = Modifier.size(16.dp),
                    color = Color.White,
                    strokeWidth = 2.dp
                )
            } else {
                Icon(
                    imageVector = if (isListening) Icons.Default.Stop else Icons.Default.Mic,
                    contentDescription = if (isListening) "停止录音并发送" else "语音输入",
                    tint = if (isListening) Color.White else VisorColors.Primary,
                    modifier = Modifier.size(19.dp)
                )
            }
        }
        Text(
            text = when {
                isListening -> "停止"
                isTranscribing -> "识别中"
                else -> "语音"
            },
            color = when {
                isListening -> Color(0xFFFCA5A5)
                else -> VisorColors.Primary
            },
            fontSize = 10.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1
        )
    }
}

@Composable
private fun UuVoiceCircleButton(
    isListening: Boolean,
    isTranscribing: Boolean,
    size: Dp,
    onStart: () -> Unit,
    onStop: () -> Unit,
    onCancel: () -> Unit
) {
    val bgColor = when {
        isListening -> Color(0xFFEF4444)
        isTranscribing -> VisorColors.Primary.copy(alpha = 0.85f)
        else -> VisorColors.Primary
    }
    Box(
        modifier = Modifier
            .size(size)
            .clip(CircleShape)
            .background(bgColor)
            .border(
                1.2.dp,
                if (isListening) Color.White else Color.White.copy(alpha = 0.35f),
                CircleShape
            )
            .voiceTapOrHold(
                isListening = isListening,
                isTranscribing = isTranscribing,
                onStart = onStart,
                onStop = onStop,
                onCancel = onCancel
            ),
        contentAlignment = Alignment.Center
    ) {
        if (isTranscribing) {
            CircularProgressIndicator(
                modifier = Modifier.size(size * 0.44f),
                color = Color.White,
                strokeWidth = 2.dp
            )
        } else {
            Icon(
                imageVector = if (isListening) Icons.Default.Stop else Icons.Default.Mic,
                contentDescription = if (isListening) "停止并发送" else "语音输入",
                tint = Color.White,
                modifier = Modifier.size(size * 0.52f)
            )
        }
    }
}

@Composable
private fun RemoteVoiceControlDock(
    isListening: Boolean,
    isTranscribing: Boolean,
    voiceVolume: Float,
    elapsedSec: Int,
    voiceActionMode: String,
    voiceReportMode: Boolean,
    lastDictatedText: String,
    feedbackBanner: String,
    onStopDispatch: () -> Unit,
    onStopTypeEnter: () -> Unit,
    onStopReport: () -> Unit,
    onCancel: () -> Unit,
    onQuickEnter: () -> Unit,
    onQuickDispatchLast: () -> Unit,
    onQuickUndo: () -> Unit,
    modifier: Modifier = Modifier
) {
    when {
        isListening -> {
            val timer = String.format("%02d:%02d", elapsedSec / 60, elapsedSec % 60)
            Row(
                modifier = modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xF2151822))
                    .border(1.2.dp, Color(0xFFEF4444), RoundedCornerShape(999.dp))
                    .padding(start = 12.dp, end = 6.dp, top = 5.dp, bottom = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(7.dp)
            ) {
                // Live reactive 4-bar audio level meter so user sees mic input immediately
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                    modifier = Modifier.height(18.dp)
                ) {
                    val factors = listOf(0.55f, 1.0f, 0.8f, 0.45f)
                    factors.forEach { f ->
                        val h = (5f + (voiceVolume.coerceIn(0f, 1f) * 13f * f)).dp
                        Box(
                            modifier = Modifier
                                .width(3.dp)
                                .height(h)
                                .clip(RoundedCornerShape(999.dp))
                                .background(Color(0xFFEF4444))
                        )
                    }
                }
                Text(
                    text = timer,
                    color = Color.White,
                    fontSize = 12.sp,
                    fontFamily = FontFamily.Monospace,
                    fontWeight = FontWeight.SemiBold
                )
                if (voiceReportMode) {
                    Button(
                        onClick = onStopReport,
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                        modifier = Modifier.height(32.dp),
                        shape = RoundedCornerShape(999.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = Color(0xFFEF4444))
                    ) {
                        Text("停止并上报", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                    }
                } else {
                    // Primary: 下发任务 (Visual Computer Use & Controller); Secondary: 仅打字 (one-shot)
                    Button(
                        onClick = onStopDispatch,
                        contentPadding = PaddingValues(horizontal = 12.dp, vertical = 0.dp),
                        modifier = Modifier.height(32.dp),
                        shape = RoundedCornerShape(999.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = VisorColors.Primary)
                    ) {
                        Text("下发任务", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.SemiBold)
                    }
                    Button(
                        onClick = onStopTypeEnter,
                        contentPadding = PaddingValues(horizontal = 10.dp, vertical = 0.dp),
                        modifier = Modifier.height(32.dp),
                        shape = RoundedCornerShape(999.dp),
                        colors = ButtonDefaults.buttonColors(containerColor = Color(0xFF2B3140))
                    ) {
                        Text("仅打字", color = Color.White.copy(alpha = 0.9f), fontSize = 11.5.sp, fontWeight = FontWeight.Medium)
                    }
                }
                // Clear Cancel button with generous hit area
                Box(
                    modifier = Modifier
                        .height(32.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color.White.copy(alpha = 0.14f))
                        .clickable(onClick = onCancel)
                        .padding(horizontal = 9.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text("取消", color = Color.White.copy(alpha = 0.9f), fontSize = 11.5.sp, fontWeight = FontWeight.Medium)
                }
            }
        }

        isTranscribing -> {
            Row(
                modifier = modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xF0151822))
                    .border(1.dp, VisorColors.Primary.copy(alpha = 0.8f), RoundedCornerShape(999.dp))
                    .padding(start = 12.dp, end = 8.dp, top = 6.dp, bottom = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                CircularProgressIndicator(
                    modifier = Modifier.size(14.dp),
                    color = VisorColors.Primary,
                    strokeWidth = 2.dp
                )
                Text("正在识别语音…", color = Color.White, fontSize = 12.sp, fontWeight = FontWeight.Medium)
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color.White.copy(alpha = 0.14f))
                        .clickable(onClick = onCancel)
                        .padding(horizontal = 9.dp, vertical = 4.dp)
                ) {
                    Text("取消", color = Color.White.copy(alpha = 0.85f), fontSize = 11.sp)
                }
            }
        }

        lastDictatedText.isNotBlank() -> {
            val preview = if (lastDictatedText.length > 16) lastDictatedText.take(16) + "…" else lastDictatedText
            Row(
                modifier = modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xEE151822))
                    .border(0.9.dp, Color(0xFF4ADE80).copy(alpha = 0.65f), RoundedCornerShape(999.dp))
                    .padding(start = 12.dp, end = 6.dp, top = 5.dp, bottom = 5.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                Text(
                    text = if (voiceActionMode == "type_enter") "已发：$preview" else "已输：$preview",
                    color = Color.White,
                    fontSize = 11.5.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f, fill = false)
                )
                if (voiceActionMode != "type_enter") {
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(999.dp))
                            .background(UuBlue)
                            .clickable(onClick = onQuickEnter)
                            .padding(horizontal = 9.dp, vertical = 4.dp)
                    ) {
                        Text("⏎", color = Color.White, fontSize = 11.5.sp, fontWeight = FontWeight.SemiBold)
                    }
                }
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(VisorColors.Primary)
                        .clickable(onClick = onQuickDispatchLast)
                        .padding(horizontal = 9.dp, vertical = 4.dp)
                ) {
                    Text("下发任务", color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.SemiBold)
                }
                Box(
                    modifier = Modifier
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color.White.copy(alpha = 0.14f))
                        .clickable(onClick = onQuickUndo)
                        .padding(horizontal = 8.dp, vertical = 4.dp)
                ) {
                    Text("撤销", color = Color.White.copy(alpha = 0.85f), fontSize = 11.sp)
                }
            }
        }

        feedbackBanner.isNotBlank() -> {
            Row(
                modifier = modifier
                    .clip(RoundedCornerShape(999.dp))
                    .background(Color(0xCC12151C))
                    .padding(horizontal = 14.dp, vertical = 7.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = feedbackBanner,
                    color = Color.White,
                    fontSize = 12.sp,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
            }
        }
    }
}

@Composable
private fun UuSideToolItem(
    icon: ImageVector,
    label: String,
    active: Boolean = false,
    activeColor: Color = UuBlue,
    onClick: () -> Unit
) {
    Column(
        modifier = Modifier
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 6.dp, vertical = 6.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Icon(
            imageVector = icon,
            contentDescription = label,
            tint = if (active) activeColor else Color.White.copy(alpha = 0.88f),
            modifier = Modifier.size(22.dp)
        )
        Text(
            text = label,
            color = if (active) activeColor else Color.White.copy(alpha = 0.72f),
            fontSize = 10.sp,
            maxLines = 1
        )
    }
}

@Composable
private fun UuDrawerQuickTile(
    icon: ImageVector,
    label: String,
    modifier: Modifier = Modifier,
    active: Boolean = false,
    activeBg: Color = UuBlue,
    onClick: () -> Unit
) {
    Column(
        modifier = modifier
            .clip(RoundedCornerShape(12.dp))
            .background(if (active) activeBg else UuCardBg)
            .clickable(onClick = onClick)
            .padding(vertical = 10.dp, horizontal = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(5.dp)
    ) {
        Icon(icon, contentDescription = label, tint = Color.White, modifier = Modifier.size(20.dp))
        Text(label, color = Color.White, fontSize = 10.5.sp, maxLines = 1)
    }
}

@Composable
private fun UuDrawerNavRow(
    icon: ImageVector,
    title: String,
    subtitle: String = "",
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Icon(icon, contentDescription = title, tint = Color.White.copy(alpha = 0.86f), modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(10.dp))
        Text(title, color = Color.White, fontSize = 13.sp, modifier = Modifier.weight(1f))
        if (subtitle.isNotBlank()) {
            Text(subtitle, color = Color.White.copy(alpha = 0.48f), fontSize = 11.5.sp)
            Spacer(Modifier.width(4.dp))
        }
        Icon(Icons.Default.ChevronRight, contentDescription = null, tint = Color.White.copy(alpha = 0.45f), modifier = Modifier.size(16.dp))
    }
}

@Composable
private fun UuDrawerSubHeader(title: String, onBack: () -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        verticalAlignment = Alignment.CenterVertically
    ) {
        IconButton(onClick = onBack, modifier = Modifier.size(28.dp)) {
            Icon(Icons.AutoMirrored.Filled.ArrowBack, contentDescription = "返回", tint = Color.White, modifier = Modifier.size(18.dp))
        }
        Spacer(Modifier.width(4.dp))
        Text(title, color = Color.White, fontSize = 14.sp, fontWeight = FontWeight.SemiBold)
    }
}

@Composable
private fun UuDrawerActionRow(
    icon: ImageVector,
    title: String,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(12.dp))
            .background(UuCardBg)
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 13.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        Icon(icon, contentDescription = title, tint = Color.White.copy(alpha = 0.9f), modifier = Modifier.size(18.dp))
        Spacer(Modifier.width(10.dp))
        Text(title, color = Color.White, fontSize = 13.sp)
    }
}

// === NetEase UU Remote Custom Circular Assistive Controls ===

@Composable
private fun UuCircleButton(
    label: String,
    active: Boolean = false,
    size: Dp = 44.dp,
    fontSize: Int = 12,
    onClick: () -> Unit
) {
    Box(
        modifier = Modifier
            .size(size)
            .clip(CircleShape)
            .background(if (active) UuBlue.copy(alpha = 0.28f) else UuFill)
            .border(1.2.dp, if (active) UuBlue else UuRing, CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = label,
            color = if (active) Color.White else Color.White.copy(alpha = 0.88f),
            fontSize = fontSize.sp,
            fontWeight = FontWeight.Medium
        )
    }
}

@Composable
private fun UuIconCircleButton(
    icon: ImageVector,
    desc: String,
    active: Boolean = false,
    accentColor: Color = UuBlue,
    size: Dp = 44.dp,
    onClick: () -> Unit
) {
    Box(
        modifier = Modifier
            .size(size)
            .clip(CircleShape)
            .background(if (active) accentColor.copy(alpha = 0.30f) else UuFill)
            .border(1.2.dp, if (active) accentColor else UuRing, CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center
    ) {
        Icon(
            imageVector = icon,
            contentDescription = desc,
            tint = if (active) accentColor else Color.White.copy(alpha = 0.9f),
            modifier = Modifier.size(size * 0.48f)
        )
    }
}

@Composable
private fun UuMouseButton(
    isRight: Boolean,
    size: Dp = 46.dp,
    onClick: () -> Unit
) {
    Box(
        modifier = Modifier
            .size(size)
            .clip(CircleShape)
            .background(UuFill)
            .border(1.2.dp, UuRing, CircleShape)
            .clickable(onClick = onClick),
        contentAlignment = Alignment.Center
    ) {
        Canvas(modifier = Modifier.size(size * 0.52f)) {
            val w = this.size.width
            val h = this.size.height
            val mouseW = w * 0.72f
            val mouseH = h * 0.94f
            val left = (w - mouseW) / 2f
            val top = (h - mouseH) / 2f
            val corner = CornerRadius(mouseW * 0.48f, mouseW * 0.48f)

            val bodyPath = Path().apply {
                addRoundRect(
                    androidx.compose.ui.geometry.RoundRect(
                        rect = Rect(left, top, left + mouseW, top + mouseH),
                        cornerRadius = corner
                    )
                )
            }
            drawPath(bodyPath, color = Color(0xFFE5E7EB))
            clipPath(bodyPath) {
                val quadLeft = if (isRight) left + mouseW / 2f else left
                drawRect(
                    color = UuBlue,
                    topLeft = Offset(quadLeft, top),
                    size = Size(mouseW / 2f, mouseH * 0.46f)
                )
            }
            drawLine(
                color = Color(0xFF1E222B),
                start = Offset(left, top + mouseH * 0.46f),
                end = Offset(left + mouseW, top + mouseH * 0.46f),
                strokeWidth = 2.2f
            )
            drawLine(
                color = Color(0xFF1E222B),
                start = Offset(left + mouseW / 2f, top),
                end = Offset(left + mouseW / 2f, top + mouseH * 0.46f),
                strokeWidth = 2.2f
            )
            drawRoundRect(
                color = Color(0xFF1E222B),
                topLeft = Offset(left + mouseW / 2f - 2.4f, top + mouseH * 0.14f),
                size = Size(4.8f, mouseH * 0.22f),
                cornerRadius = CornerRadius(3f, 3f)
            )
            drawPath(bodyPath, color = Color(0xFF1E222B), style = Stroke(width = 1.6f))
        }
    }
}

/**
 * Deterministic click-first vertical scroll pill with weak-network-adaptive slow hold-repeat
 * and bounded displacement-step swipe (never velocity-runaway on laggy links).
 */
@Composable
private fun UuScrollPill(
    holdRepeatIntervalMs: Long,
    onScrollStep: (Int) -> Unit,
    modifier: Modifier = Modifier,
    darkStyle: Boolean = false,
    viewOnly: Boolean = false
) {
    var pressedDir by remember { mutableIntStateOf(0) }
    var isHoldRepeating by remember { mutableStateOf(false) }
    var swipeIndicatorFrac by remember { mutableFloatStateOf(0f) }

    val scope = rememberCoroutineScope()
    val haptic = LocalHapticFeedback.current
    val latestOnScrollStep by rememberUpdatedState(onScrollStep)
    val latestRepeatMs by rememberUpdatedState(holdRepeatIntervalMs)
    val latestViewOnly by rememberUpdatedState(viewOnly)
    val activeHoldJob = remember { arrayOfNulls<Job>(1) }

    DisposableEffect(Unit) {
        onDispose {
            activeHoldJob[0]?.cancel()
            activeHoldJob[0] = null
        }
    }

    val pillShape = RoundedCornerShape(if (darkStyle) 16.dp else 999.dp)
    val bgColor = if (darkStyle) Color(0xFF171A21) else Color(0xFFE5E7EB)
    val borderColor = when {
        pressedDir != 0 -> VisorColors.Primary.copy(alpha = if (isHoldRepeating) 0.95f else 0.78f)
        darkStyle -> Color.White.copy(alpha = 0.14f)
        else -> Color(0xFF1E222B)
    }
    val borderWidth = if (darkStyle) 1.dp else 1.4.dp

    Box(
        modifier = modifier
            .width(if (darkStyle) 44.dp else 36.dp)
            .height(if (darkStyle) 96.dp else 58.dp)
            .clip(pillShape)
            .background(bgColor)
            .border(borderWidth, borderColor, pillShape)
            .pointerInput(darkStyle) {
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    down.consume()

                    val halfH = size.height / 2f
                    val initialDir = if (down.position.y < halfH) 1 else -1
                    val dragSlopPx = 14.dp.toPx()
                    val stepPx = (if (darkStyle) 22.dp else 18.dp).toPx()
                    val cancelSlopX = 48.dp.toPx()

                    pressedDir = initialDir
                    isHoldRepeating = false
                    swipeIndicatorFrac = 0f

                    var hasDragged = false
                    var holdTriggered = false
                    var cancelled = false
                    var prevY = down.position.y
                    var swipeAccumPx = 0f

                    activeHoldJob[0]?.cancel()
                    activeHoldJob[0] = if (!latestViewOnly) {
                        scope.launch {
                            delay(SCROLL_HOLD_INITIAL_DELAY_MS)
                            if (!hasDragged && !cancelled) {
                                holdTriggered = true
                                isHoldRepeating = true
                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                latestOnScrollStep(initialDir * SCROLL_HOLD_STEP_UNITS)
                                while (true) {
                                    delay(latestRepeatMs.coerceAtLeast(90L))
                                    if (hasDragged || cancelled) break
                                    latestOnScrollStep(initialDir * SCROLL_HOLD_STEP_UNITS)
                                }
                            }
                        }
                    } else {
                        null
                    }

                    try {
                        while (true) {
                            val event = awaitPointerEvent()
                            val change = event.changes.firstOrNull { it.id == down.id }
                            if (change == null || !change.pressed) break

                            val totalDx = abs(change.position.x - down.position.x)
                            val totalDy = change.position.y - down.position.y

                            if (!hasDragged && totalDx > cancelSlopX && totalDx > abs(totalDy)) {
                                cancelled = true
                                activeHoldJob[0]?.cancel()
                                activeHoldJob[0] = null
                                pressedDir = 0
                                isHoldRepeating = false
                                break
                            }

                            if (!hasDragged && abs(totalDy) > dragSlopPx) {
                                hasDragged = true
                                activeHoldJob[0]?.cancel()
                                activeHoldJob[0] = null
                                isHoldRepeating = false
                                swipeAccumPx = 0f
                                prevY = change.position.y
                            }

                            if (hasDragged) {
                                val dy = change.position.y - prevY
                                prevY = change.position.y
                                change.consume()
                                swipeAccumPx += dy
                                swipeIndicatorFrac = (swipeAccumPx / stepPx).coerceIn(-1f, 1f)
                                var emittedSteps = 0
                                var lastStepDir = 0
                                while (abs(swipeAccumPx) >= stepPx && emittedSteps < 3) {
                                    // Dragging up (-Y, toward ▲) scrolls up (+units); down (+Y, toward ▼) scrolls down (-units)
                                    val stepDir = if (swipeAccumPx < 0f) 1 else -1
                                    swipeAccumPx += stepDir * stepPx
                                    lastStepDir = stepDir
                                    emittedSteps++
                                }
                                if (abs(swipeAccumPx) > stepPx * 3f) {
                                    swipeAccumPx = swipeAccumPx.coerceIn(-stepPx, stepPx)
                                }
                                if (emittedSteps > 0) {
                                    pressedDir = lastStepDir
                                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    latestOnScrollStep(lastStepDir * emittedSteps * SCROLL_SWIPE_STEP_UNITS)
                                }
                            }
                        }
                    } finally {
                        activeHoldJob[0]?.cancel()
                        activeHoldJob[0] = null
                        pressedDir = 0
                        isHoldRepeating = false
                        swipeIndicatorFrac = 0f
                    }

                    if (!cancelled && !hasDragged && !holdTriggered) {
                        haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                        latestOnScrollStep(initialDir * SCROLL_TAP_STEP_UNITS)
                    }
                }
            }
    ) {
        val activeFill = VisorColors.Primary.copy(alpha = if (isHoldRepeating) 0.34f else 0.22f)
        val idleArrowColor = if (darkStyle) Color.White.copy(alpha = 0.88f) else Color(0xFF181A20)
        val activeArrowColor = if (darkStyle) Color.White else VisorColors.Primary

        Column(
            modifier = Modifier.fillMaxSize(),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .background(if (pressedDir > 0) activeFill else Color.Transparent),
                contentAlignment = Alignment.Center
            ) {
                Text(
                    text = "▲",
                    color = if (pressedDir > 0) activeArrowColor else idleArrowColor,
                    fontSize = if (darkStyle) 11.sp else 9.sp,
                    fontWeight = FontWeight.Bold
                )
            }
            Box(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(if (darkStyle) 10.dp else 7.dp),
                contentAlignment = Alignment.Center
            ) {
                if (darkStyle) {
                    Box(
                        modifier = Modifier
                            .width(18.dp)
                            .height(0.7.dp)
                            .background(Color.White.copy(alpha = 0.12f))
                    )
                }
                Box(
                    modifier = Modifier
                        .offset(y = (swipeIndicatorFrac * if (darkStyle) 3f else 2f).dp)
                        .size(4.5.dp)
                        .clip(CircleShape)
                        .background(
                            when {
                                pressedDir != 0 -> VisorColors.Primary
                                darkStyle -> Color.White.copy(alpha = 0.42f)
                                else -> Color(0xFF181A20)
                            }
                        )
                )
            }
            Box(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .background(if (pressedDir < 0) activeFill else Color.Transparent),
                contentAlignment = Alignment.Center
            ) {
                Text(
                    text = "▼",
                    color = if (pressedDir < 0) activeArrowColor else idleArrowColor,
                    fontSize = if (darkStyle) 11.sp else 9.sp,
                    fontWeight = FontWeight.Bold
                )
            }
        }
    }
}

@Composable
private fun TrackpadScrollStepButton(
    label: String,
    direction: Int,
    holdRepeatIntervalMs: Long,
    viewOnly: Boolean = false,
    width: Dp = 38.dp,
    fontSizeSp: Int = 14,
    onScrollStep: (Int) -> Unit
) {
    var isPressed by remember { mutableStateOf(false) }
    var isHoldRepeating by remember { mutableStateOf(false) }

    val scope = rememberCoroutineScope()
    val haptic = LocalHapticFeedback.current
    val latestOnScrollStep by rememberUpdatedState(onScrollStep)
    val latestRepeatMs by rememberUpdatedState(holdRepeatIntervalMs)
    val latestViewOnly by rememberUpdatedState(viewOnly)
    val activeHoldJob = remember { arrayOfNulls<Job>(1) }

    DisposableEffect(Unit) {
        onDispose {
            activeHoldJob[0]?.cancel()
            activeHoldJob[0] = null
        }
    }

    Box(
        modifier = Modifier
            .width(width)
            .fillMaxHeight()
            .background(
                if (isPressed) {
                    VisorColors.Primary.copy(alpha = if (isHoldRepeating) 0.34f else 0.22f)
                } else {
                    Color.Transparent
                }
            )
            .pointerInput(direction) {
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    down.consume()

                    val slopPx = 18.dp.toPx()
                    isPressed = true
                    isHoldRepeating = false
                    var holdTriggered = false
                    var cancelled = false

                    activeHoldJob[0]?.cancel()
                    activeHoldJob[0] = if (!latestViewOnly) {
                        scope.launch {
                            delay(SCROLL_HOLD_INITIAL_DELAY_MS)
                            if (!cancelled) {
                                holdTriggered = true
                                isHoldRepeating = true
                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                latestOnScrollStep(direction * SCROLL_HOLD_STEP_UNITS)
                                while (true) {
                                    delay(latestRepeatMs.coerceAtLeast(90L))
                                    if (cancelled) break
                                    latestOnScrollStep(direction * SCROLL_HOLD_STEP_UNITS)
                                }
                            }
                        }
                    } else {
                        null
                    }

                    try {
                        while (true) {
                            val event = awaitPointerEvent()
                            val change = event.changes.firstOrNull { it.id == down.id }
                            if (change == null || !change.pressed) break
                            val p = change.position
                            if (p.x < -slopPx || p.x > size.width + slopPx || p.y < -slopPx || p.y > size.height + slopPx) {
                                cancelled = true
                                activeHoldJob[0]?.cancel()
                                activeHoldJob[0] = null
                                isPressed = false
                                isHoldRepeating = false
                                break
                            }
                        }
                    } finally {
                        activeHoldJob[0]?.cancel()
                        activeHoldJob[0] = null
                        isPressed = false
                        isHoldRepeating = false
                    }

                    if (!cancelled && !holdTriggered) {
                        haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                        latestOnScrollStep(direction * SCROLL_TAP_STEP_UNITS)
                    }
                }
            },
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = label,
            color = if (isPressed) Color.White else Color.White.copy(alpha = 0.85f),
            fontSize = fontSizeSp.sp,
            fontWeight = FontWeight.Bold
        )
    }
}

@Composable
private fun UuPillKey(
    label: String,
    active: Boolean = false,
    accent: Boolean = false,
    onClick: () -> Unit
) {
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(999.dp))
            .background(
                when {
                    active -> UuBlue.copy(alpha = 0.30f)
                    accent -> UuBlue
                    else -> Color.White.copy(alpha = 0.12f)
                }
            )
            .border(
                width = 0.8.dp,
                color = if (active) UuBlue else Color.White.copy(alpha = 0.22f),
                shape = RoundedCornerShape(999.dp)
            )
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 6.dp)
    ) {
        Text(
            text = label,
            color = Color.White,
            fontSize = 12.sp,
            fontWeight = if (active || accent) FontWeight.SemiBold else FontWeight.Medium
        )
    }
}

@Composable
private fun UuMiniKey(
    label: String,
    active: Boolean = false,
    accent: Boolean = false,
    onClick: () -> Unit
) {
    val bg = when {
        active -> UuBlue
        accent -> VisorColors.Primary.copy(alpha = 0.24f)
        else -> Color(0xFF232732)
    }
    val borderColor = when {
        active -> UuBlue
        accent -> VisorColors.Primary.copy(alpha = 0.72f)
        else -> Color(0xFF3A3F4D)
    }
    Box(
        modifier = Modifier
            .clip(RoundedCornerShape(8.dp))
            .background(bg)
            .border(0.6.dp, borderColor, RoundedCornerShape(8.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 9.dp, vertical = 6.dp),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = label,
            color = if (accent && !active) Color(0xFFFFB08E) else Color.White,
            fontSize = 11.5.sp,
            fontWeight = if (active || accent) FontWeight.Bold else FontWeight.Medium
        )
    }
}

@Composable
private fun MacVirtualKeyboard(
    fnLayer: Boolean,
    cmdActive: Boolean,
    ctrlActive: Boolean,
    optActive: Boolean,
    shiftActive: Boolean,
    onToggleFn: () -> Unit,
    onToggleCmd: () -> Unit,
    onToggleCtrl: () -> Unit,
    onToggleOpt: () -> Unit,
    onToggleShift: () -> Unit,
    onPressKey: (String) -> Unit
) {
    val row1 = if (fnLayer) {
        listOf(
            "Esc" to "esc", "F1" to "f1", "F2" to "f2", "F3" to "f3", "F4" to "f4", "F5" to "f5",
            "F6" to "f6", "F7" to "f7", "F8" to "f8", "F9" to "f9", "F10" to "f10", "F11" to "f11", "F12" to "f12"
        )
    } else {
        listOf(
            "`" to "`", "1" to "1", "2" to "2", "3" to "3", "4" to "4", "5" to "5",
            "6" to "6", "7" to "7", "8" to "8", "9" to "9", "0" to "0", "-" to "-", "=" to "="
        )
    }
    val row2 = listOf("q", "w", "e", "r", "t", "y", "u", "i", "o", "p", "[", "]")
    val row3 = listOf("a", "s", "d", "f", "g", "h", "j", "k", "l", ";", "'")
    val row4 = listOf("z", "x", "c", "v", "b", "n", "m", ",", ".", "/")

    Column(
        modifier = Modifier.fillMaxWidth().padding(top = 2.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp)
    ) {
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
            row1.forEach { (lbl, code) ->
                MacKeyCap(lbl, Modifier.weight(1f)) { onPressKey(code) }
            }
            MacKeyCap("⌫", Modifier.weight(1.45f), special = true, repeatable = true) { onPressKey("backspace") }
        }
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
            MacKeyCap("Tab", Modifier.weight(1.35f), special = true) { onPressKey("tab") }
            row2.forEach { ch ->
                val lbl = if (shiftActive && ch[0].isLetter()) ch.uppercase() else ch
                MacKeyCap(lbl, Modifier.weight(1f)) { onPressKey(ch) }
            }
        }
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
            MacKeyCap("⌃", Modifier.weight(1.4f), special = true, active = ctrlActive, onClick = onToggleCtrl)
            row3.forEach { ch ->
                val lbl = if (shiftActive && ch[0].isLetter()) ch.uppercase() else ch
                MacKeyCap(lbl, Modifier.weight(1f)) { onPressKey(ch) }
            }
            MacKeyCap("⏎", Modifier.weight(1.55f), accent = true) { onPressKey("enter") }
        }
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
            MacKeyCap("⇧", Modifier.weight(1.6f), special = true, active = shiftActive, onClick = onToggleShift)
            row4.forEach { ch ->
                val lbl = if (shiftActive && ch[0].isLetter()) ch.uppercase() else ch
                MacKeyCap(lbl, Modifier.weight(1f)) { onPressKey(ch) }
            }
            MacKeyCap("↑", Modifier.weight(1.2f), special = true, repeatable = true) { onPressKey("up") }
        }
        Row(modifier = Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(3.dp)) {
            MacKeyCap("Fn", Modifier.weight(1.2f), special = true, active = fnLayer, onClick = onToggleFn)
            MacKeyCap("⌘", Modifier.weight(1.45f), special = true, active = cmdActive, onClick = onToggleCmd)
            MacKeyCap("⌥", Modifier.weight(1.25f), special = true, active = optActive, onClick = onToggleOpt)
            MacKeyCap("Space", Modifier.weight(4.4f)) { onPressKey("space") }
            MacKeyCap("←", Modifier.weight(1.1f), special = true, repeatable = true) { onPressKey("left") }
            MacKeyCap("↓", Modifier.weight(1.1f), special = true, repeatable = true) { onPressKey("down") }
            MacKeyCap("→", Modifier.weight(1.1f), special = true, repeatable = true) { onPressKey("right") }
        }
    }
}

@Composable
private fun MacKeyCap(
    label: String,
    modifier: Modifier = Modifier,
    special: Boolean = false,
    accent: Boolean = false,
    active: Boolean = false,
    repeatable: Boolean = false,
    onClick: () -> Unit
) {
    val latestOnClick by rememberUpdatedState(onClick)
    val scope = rememberCoroutineScope()
    var pressed by remember { mutableStateOf(false) }
    val bg = when {
        active -> UuBlue
        accent -> VisorColors.Primary
        pressed -> Color(0xFF474E61)
        special -> Color(0xFF232733)
        else -> Color(0xFF313644)
    }
    Box(
        modifier = modifier
            .height(35.dp)
            .clip(RoundedCornerShape(6.dp))
            .background(bg)
            .border(0.5.dp, Color.White.copy(alpha = if (active || pressed) 0.35f else 0.10f), RoundedCornerShape(6.dp))
            .then(
                if (repeatable) {
                    Modifier.pointerInput(Unit) {
                        awaitEachGesture {
                            awaitFirstDown(requireUnconsumed = false)
                            pressed = true
                            latestOnClick()
                            val repeatJob = scope.launch {
                                delay(340L)
                                while (true) {
                                    latestOnClick()
                                    delay(65L)
                                }
                            }
                            try {
                                waitForUpOrCancellation()
                            } finally {
                                repeatJob.cancel()
                                pressed = false
                            }
                        }
                    }
                } else {
                    Modifier.clickable(onClick = onClick)
                }
            ),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = label,
            color = Color.White,
            fontSize = if (label.length >= 3) 10.sp else 12.5.sp,
            fontWeight = if (active || accent || special) FontWeight.SemiBold else FontWeight.Medium,
            maxLines = 1
        )
    }
}

private tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

@Composable
private fun LandscapeZoomResetChip(
    viewportState: RemoteViewportState,
    visible: Boolean,
    onReset: () -> Unit,
    modifier: Modifier = Modifier
) {
    val zoomTenths by remember(viewportState) {
        derivedStateOf { (viewportState.zoomScale * 10f).roundToInt() }
    }
    if (visible && zoomTenths > 10) {
        Box(
            modifier = modifier
                .clip(RoundedCornerShape(999.dp))
                .background(Color(0xBB161922))
                .border(0.8.dp, UuBlue.copy(alpha = 0.7f), RoundedCornerShape(999.dp))
                .clickable(onClick = onReset)
                .padding(horizontal = 12.dp, vertical = 4.dp)
        ) {
            Text(
                "${String.format("%.1f", zoomTenths / 10f)}x · 点击复原",
                color = Color.White,
                fontSize = 11.sp,
                fontWeight = FontWeight.Medium
            )
        }
    }
}

@Composable
private fun PortraitStreamStatusSubtitle(
    transportLabel: String,
    fps: Int,
    kbps: Int,
    viewportState: RemoteViewportState
) {
    val zoomTenths by remember(viewportState) {
        derivedStateOf { (viewportState.zoomScale * 10f).roundToInt() }
    }
    Text(
        "$transportLabel · ${fps}fps · ${kbps}Kbps · ${String.format("%.1f", zoomTenths / 10f)}x",
        color = if (transportLabel.startsWith("UDP")) Color(0xFF4ADE80) else Color.White.copy(alpha = 0.6f),
        fontSize = 10.sp,
        maxLines = 1
    )
}

/**
 * Dedicated non-overlapping Apple-style Viewport Strip for Portrait dual-mode control.
 * Never obscures the Mac Dock or bottom inputs; seamlessly switches between Overview (全景) and Left/Center/Right zoomed views.
 * Reads zoomScale/panOffset strictly inside Canvas DrawScope -> 0 parent recompositions!
 */
@Composable
private fun PortraitViewportStrip(
    viewportState: RemoteViewportState,
    isZoomedMode: Boolean,
    onScrubTo: (Float) -> Unit,
    onSelectZone: (String) -> Unit,
    modifier: Modifier = Modifier
) {
    val activeZone by remember(viewportState, isZoomedMode) {
        derivedStateOf {
            if (!isZoomedMode || viewportState.zoomScale <= 1.06f) {
                "all"
            } else {
                val scale = viewportState.zoomScale
                val vw = viewportState.viewportSize.width.coerceAtLeast(1).toFloat()
                val cwScaled = (viewportState.canvasSize.width.coerceAtLeast(1).toFloat() * scale).coerceAtLeast(vw)
                val visibleFrac = (vw / cwScaled).coerceIn(0.18f, 1f)
                val center = (0.5f - viewportState.panOffset.x / cwScaled).coerceIn(visibleFrac / 2f, 1f - visibleFrac / 2f)
                when {
                    center < 0.34f -> "left"
                    center > 0.66f -> "right"
                    else -> "center"
                }
            }
        }
    }

    Row(
        modifier = modifier
            .fillMaxWidth()
            .background(Color(0xFF0C0E14))
            .padding(horizontal = 12.dp, vertical = 6.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp)
    ) {
        // Slim 16:9 interactive horizontal scrubber track
        val minimapAccent = VisorColors.Primary
        Box(
            modifier = Modifier
                .weight(1f)
                .height(24.dp)
                .clip(RoundedCornerShape(999.dp))
                .background(Color(0xFF171A23))
                .border(0.6.dp, Color.White.copy(alpha = 0.11f), RoundedCornerShape(999.dp))
                .pointerInput(Unit) {
                    awaitEachGesture {
                        val down = awaitFirstDown(requireUnconsumed = false)
                        onScrubTo((down.position.x / size.width.coerceAtLeast(1).toFloat()).coerceIn(0f, 1f))
                        do {
                            val ev = awaitPointerEvent()
                            val p = ev.changes.firstOrNull { it.pressed }
                            if (p != null) {
                                onScrubTo((p.position.x / size.width.coerceAtLeast(1).toFloat()).coerceIn(0f, 1f))
                                p.consume()
                            }
                        } while (ev.changes.any { it.pressed })
                    }
                }
        ) {
            Canvas(modifier = Modifier.fillMaxSize()) {
                val w = size.width
                val h = size.height
                val scale = if (isZoomedMode) viewportState.zoomScale else 1f
                val vw = viewportState.viewportSize.width.coerceAtLeast(1).toFloat()
                val cwScaled = (viewportState.canvasSize.width.coerceAtLeast(1).toFloat() * scale).coerceAtLeast(vw)
                val visibleFrac = if (scale <= 1.06f) 1f else (vw / cwScaled).coerceIn(0.18f, 1f)
                val viewCenterNorm = if (scale <= 1.06f) 0.5f else (0.5f - viewportState.panOffset.x / cwScaled).coerceIn(visibleFrac / 2f, 1f - visibleFrac / 2f)

                drawLine(Color.White.copy(alpha = 0.07f), Offset(w / 3f, 4f), Offset(w / 3f, h - 4f), strokeWidth = 1f)
                drawLine(Color.White.copy(alpha = 0.07f), Offset(w * 2f / 3f, 4f), Offset(w * 2f / 3f, h - 4f), strokeWidth = 1f)

                val sliceW = (w * visibleFrac).coerceIn(20f, w)
                val sliceLeft = ((viewCenterNorm * w) - sliceW / 2f).coerceIn(0f, w - sliceW)
                drawRoundRect(
                    color = minimapAccent.copy(alpha = if (scale <= 1.06f) 0.16f else 0.30f),
                    topLeft = Offset(sliceLeft + 2f, 2.5f),
                    size = Size((sliceW - 4f).coerceAtLeast(10f), h - 5f),
                    cornerRadius = CornerRadius(h / 2f, h / 2f)
                )
                drawRoundRect(
                    color = minimapAccent.copy(alpha = if (scale <= 1.06f) 0.55f else 0.95f),
                    topLeft = Offset(sliceLeft + 2f, 2.5f),
                    size = Size((sliceW - 4f).coerceAtLeast(10f), h - 5f),
                    cornerRadius = CornerRadius(h / 2f, h / 2f),
                    style = Stroke(width = 1.3f)
                )
            }
        }

        // Compact 4-way segmented zone pills (全景 | 左 | 中 | 右)
        Row(
            modifier = Modifier
                .clip(RoundedCornerShape(999.dp))
                .background(Color(0xFF171A23))
                .border(0.6.dp, Color.White.copy(alpha = 0.10f), RoundedCornerShape(999.dp))
                .padding(2.dp),
            horizontalArrangement = Arrangement.spacedBy(2.dp)
        ) {
            listOf("all" to "全景", "left" to "左", "center" to "中", "right" to "右").forEach { (key, lbl) ->
                val sel = activeZone == key
                Box(
                    modifier = Modifier
                        .height(22.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(if (sel) VisorColors.Primary else Color.Transparent)
                        .clickable { onSelectZone(key) }
                        .padding(horizontal = 9.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(
                        text = lbl,
                        color = if (sel) Color.White else Color.White.copy(alpha = 0.72f),
                        fontSize = 10.5.sp,
                        fontWeight = if (sel) FontWeight.SemiBold else FontWeight.Normal
                    )
                }
            }
        }
    }
}

@Composable
private fun PortraitDockIconButton(
    icon: ImageVector,
    label: String,
    active: Boolean = false,
    onClick: () -> Unit
) {
    Column(
        modifier = Modifier
            .clip(RoundedCornerShape(12.dp))
            .clickable(
                interactionSource = remember { MutableInteractionSource() },
                indication = null,
                onClick = onClick
            )
            .padding(horizontal = 8.dp, vertical = 4.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(2.dp)
    ) {
        Box(
            modifier = Modifier
                .size(30.dp)
                .clip(CircleShape)
                .background(if (active) VisorColors.Primary.copy(alpha = 0.22f) else Color.Transparent),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                imageVector = icon,
                contentDescription = label,
                tint = if (active) VisorColors.Primary else Color.White.copy(alpha = 0.86f),
                modifier = Modifier.size(20.dp)
            )
        }
        Text(
            text = label,
            color = if (active) VisorColors.Primary else Color.White.copy(alpha = 0.62f),
            fontSize = 10.sp,
            fontWeight = if (active) FontWeight.SemiBold else FontWeight.Normal,
            maxLines = 1
        )
    }
}

/**
 * MacBook-style one-hand virtual trackpad for Portrait remote control:
 * - 1-finger slide: 120Hz local cursor tracking + adaptive 8~14ms coalesced relative-delta network sync
 * - 1-finger tap / double-tap: instant Left Click / Double Click
 * - 1-finger double-tap & hold drag: native MacBook drag/selection without pressing Drag Lock
 * - 2-finger slide: smooth omni-directional Mac trackpad scroll (vertical + horizontal)
 * - 2-finger tap: Mac Right Click
 * - 3-finger swipe / tap: customizable macOS trackpad gestures (Mission Control / Desktop / Spaces / Spotlight)
 */
@OptIn(ExperimentalComposeUiApi::class)
@Composable
private fun PortraitVirtualTrackpad(
    dragLocked: Boolean,
    doubleTapDragging: Boolean,
    viewOnly: Boolean,
    gestureConfig: RemoteGestureConfig,
    tapClassifier: RemoteTapClassifier,
    getPointerNorm: () -> Offset,
    modifier: Modifier = Modifier,
    onMoveStart: (uptimeMs: Long) -> Unit,
    onMoveDelta: (dxNorm: Float, dyNorm: Float, uptimeMs: Long) -> Unit,
    onMoveEnd: () -> Unit,
    onDoubleTapDragStart: (uptimeMs: Long) -> Unit,
    onDoubleTapDragEnd: () -> Unit,
    onTapClick: (isDouble: Boolean) -> Unit,
    onTwoFingerTapRightClick: () -> Unit,
    onScrollDelta: (dx: Int, dy: Int, firstH: Boolean, firstV: Boolean) -> Unit,
    onThreeFingerAction: (actionKey: String) -> Unit
) {
    var hasInteracted by remember { mutableStateOf(false) }
    val latestGetPointerNorm by rememberUpdatedState(getPointerNorm)
    val latestOnMoveStart by rememberUpdatedState(onMoveStart)
    val latestOnMoveDelta by rememberUpdatedState(onMoveDelta)
    val latestOnMoveEnd by rememberUpdatedState(onMoveEnd)
    val latestOnDoubleTapDragStart by rememberUpdatedState(onDoubleTapDragStart)
    val latestOnDoubleTapDragEnd by rememberUpdatedState(onDoubleTapDragEnd)
    val latestOnTapClick by rememberUpdatedState(onTapClick)
    val latestOnTwoFingerTapRightClick by rememberUpdatedState(onTwoFingerTapRightClick)
    val latestOnScrollDelta by rememberUpdatedState(onScrollDelta)
    val latestOnThreeFingerAction by rememberUpdatedState(onThreeFingerAction)
    val latestGestureConfig by rememberUpdatedState(gestureConfig)

    val anyDragActive = dragLocked || doubleTapDragging

    Box(
        modifier = modifier
            .clip(RoundedCornerShape(16.dp))
            .background(Color(0xFF13161E))
            .border(
                width = if (anyDragActive) 1.2.dp else 0.7.dp,
                color = if (anyDragActive) VisorColors.Primary.copy(alpha = 0.85f) else Color.White.copy(alpha = 0.10f),
                shape = RoundedCornerShape(16.dp)
            )
            .pointerInput(dragLocked, viewOnly) {
                val touchSlop = viewConfiguration.touchSlop
                val trackpadSlop = maxOf(touchSlop * 0.9f, REMOTE_TRACKPAD_MOVE_SLOP_MIN_DP.dp.toPx())
                val doubleTapDragSlop = maxOf(trackpadSlop, REMOTE_DOUBLE_TAP_DRAG_SLOP_MIN_DP.dp.toPx())
                val doubleTapRadiusPx = REMOTE_TRACKPAD_DOUBLE_TAP_RADIUS_DP.dp.toPx()
                val densityPx = density.coerceAtLeast(1f)
                val threeFingerThresholdPx = 54.dp.toPx()
                awaitEachGesture {
                    val firstDown = awaitFirstDown(requireUnconsumed = false)
                    val downWallMs = System.currentTimeMillis()
                    val initCfg = latestGestureConfig
                    val downPointerNorm = latestGetPointerNorm()
                    val doubleTapDragCandidate = initCfg.gesturesEnabled &&
                        initCfg.doubleTapDragEnabled &&
                        !dragLocked &&
                        !viewOnly &&
                        tapClassifier.isDoubleTapDragCandidate(
                            nowMs = downWallMs,
                            touchPos = firstDown.position,
                            pointerNorm = downPointerNorm,
                            maxTouchDistPx = doubleTapRadiusPx,
                            isPointerRelative = true
                        )

                    var maxFingers = 1
                    var moved = false
                    var movedCursor = false
                    var localDoubleTapDrag = false
                    var threeFingerSession = false
                    var threeFingerFired = false
                    var threeFingerPan = Offset.Zero
                    var accum = Offset.Zero
                    var scrollAccumX = 0f
                    var scrollAccumY = 0f
                    var recordedScrollH = false
                    var recordedScrollV = false
                    var lastScrollEmitMs = 0L
                    var lastTrackUptimeMs = firstDown.uptimeMillis
                    var smoothedSpeedDp = 0f
                    var canceledBySystem = false

                    fun emitTrackpadStep(stepPx: Offset, uptimeMs: Long) {
                        if (stepPx == Offset.Zero) return
                        val w = size.width.coerceAtLeast(1).toFloat()
                        val h = size.height.coerceAtLeast(1).toFloat()
                        val dtMs = (uptimeMs - lastTrackUptimeMs).coerceIn(1L, 80L)
                        lastTrackUptimeMs = uptimeMs
                        val stepDp = hypot(stepPx.x, stepPx.y) / densityPx
                        val instSpeedDp = stepDp / (dtMs / 1000f)
                        smoothedSpeedDp = if (smoothedSpeedDp == 0f) {
                            instSpeedDp
                        } else {
                            smoothedSpeedDp * 0.62f + instSpeedDp * 0.38f
                        }
                        // Refresh-rate-independent MacBook-style velocity curve:
                        // slow glide (<140 dp/s) = ~1.0x pixel precision; brisk swipe (~900+ dp/s) = up to 1.85x.
                        val accel = (1.0f + ((smoothedSpeedDp - 140f) / 920f).coerceIn(0f, 0.85f))
                        latestOnMoveDelta((stepPx.x / w) * 1.15f * accel, (stepPx.y / h) * 1.05f * accel, uptimeMs)
                    }

                    try {
                        do {
                            val ev = awaitPointerEvent()
                            val active = ev.changes.filter { it.pressed }
                            if (active.size > maxFingers) maxFingers = active.size
                            val gCfg = latestGestureConfig

                            if ((active.size >= 3 || threeFingerSession) && gCfg.gesturesEnabled && gCfg.threeFingerEnabled) {
                                tapClassifier.reset()
                                if (!threeFingerSession) {
                                    if (localDoubleTapDrag) {
                                        latestOnDoubleTapDragEnd()
                                        localDoubleTapDrag = false
                                        movedCursor = false
                                    } else if (movedCursor) {
                                        latestOnMoveEnd()
                                        movedCursor = false
                                    }
                                    threeFingerSession = true
                                    hasInteracted = true
                                }
                                if (active.size >= 3 && !threeFingerFired) {
                                    val p3 = ev.calculatePan()
                                    threeFingerPan += p3
                                    if (threeFingerPan.getDistance() >= threeFingerThresholdPx) {
                                        threeFingerFired = true
                                        moved = true
                                        val chosen = if (abs(threeFingerPan.y) >= abs(threeFingerPan.x)) {
                                            if (threeFingerPan.y < 0f) gCfg.threeFingerUp else gCfg.threeFingerDown
                                        } else {
                                            if (threeFingerPan.x < 0f) gCfg.threeFingerLeft else gCfg.threeFingerRight
                                        }
                                        latestOnThreeFingerAction(chosen)
                                    }
                                }
                                ev.changes.forEach { if (it.pressed) it.consume() }
                                continue
                            }

                            if (active.size >= 2) {
                                tapClassifier.reset()
                                if (localDoubleTapDrag) {
                                    latestOnDoubleTapDragEnd()
                                    localDoubleTapDrag = false
                                    movedCursor = false
                                } else if (movedCursor) {
                                    latestOnMoveEnd()
                                    movedCursor = false
                                }
                                val pan = ev.calculatePan()
                                if (pan != Offset.Zero) {
                                    accum += pan
                                    if (accum.getDistance() > touchSlop) {
                                        moved = true
                                        hasInteracted = true
                                        val allowH = gCfg.gesturesEnabled && gCfg.twoFingerOmniScroll
                                        scrollAccumY += pan.y
                                        if (allowH) scrollAccumX += pan.x
                                        val nowMs = System.currentTimeMillis()
                                        if ((abs(scrollAccumY) >= 12f || abs(scrollAccumX) >= 12f) && nowMs - lastScrollEmitMs >= 16L) {
                                            val dy = (scrollAccumY / 9f).roundToInt().coerceIn(-12, 12)
                                            val dx = if (allowH) (scrollAccumX / 9f).roundToInt().coerceIn(-12, 12) else 0
                                            if (dy != 0 || dx != 0) {
                                                val firstH = dx != 0 && !recordedScrollH
                                                val firstV = dy != 0 && !recordedScrollV
                                                if (firstH) recordedScrollH = true
                                                if (firstV) recordedScrollV = true
                                                latestOnScrollDelta(dx, dy, firstH, firstV)
                                                lastScrollEmitMs = nowMs
                                            }
                                            if (dy != 0) scrollAccumY = 0f
                                            if (dx != 0) scrollAccumX = 0f
                                        }
                                        ev.changes.forEach { it.consume() }
                                    }
                                }
                            } else if (active.size == 1 && maxFingers == 1) {
                                val ch = active[0]
                                val d = ch.position - ch.previousPosition
                                if (d != Offset.Zero) {
                                    var justActivated = false
                                    if (!moved) {
                                        accum += d
                                        val dist = accum.getDistance()
                                        val activateSlop = if (doubleTapDragCandidate) doubleTapDragSlop else trackpadSlop
                                        if (dist > activateSlop) {
                                            moved = true
                                            movedCursor = true
                                            justActivated = true
                                            hasInteracted = true
                                            tapClassifier.reset()
                                            lastTrackUptimeMs = firstDown.uptimeMillis
                                            smoothedSpeedDp = 0f
                                            if (doubleTapDragCandidate) {
                                                localDoubleTapDrag = true
                                                latestOnDoubleTapDragStart(firstDown.uptimeMillis)
                                            } else {
                                                latestOnMoveStart(firstDown.uptimeMillis)
                                            }
                                            val excess = accum * ((dist - activateSlop) / dist).coerceAtLeast(0f)
                                            emitTrackpadStep(excess, ch.uptimeMillis)
                                            ch.consume()
                                        }
                                    }
                                    if (movedCursor && !justActivated) {
                                        var prevPos = ch.previousPosition
                                        for (hist in ch.historical) {
                                            val hd = hist.position - prevPos
                                            prevPos = hist.position
                                            emitTrackpadStep(hd, hist.uptimeMillis)
                                        }
                                        val tail = ch.position - prevPos
                                        emitTrackpadStep(tail, ch.uptimeMillis)
                                        ch.consume()
                                    }
                                }
                            }
                            if (!ev.changes.any { it.pressed } && ev.changes.any { it.isConsumed }) {
                                canceledBySystem = true
                            }
                        } while (ev.changes.any { it.pressed })

                        if (localDoubleTapDrag) {
                            latestOnDoubleTapDragEnd()
                            localDoubleTapDrag = false
                            movedCursor = false
                        } else if (movedCursor) {
                            latestOnMoveEnd()
                            movedCursor = false
                        }

                        if (canceledBySystem) {
                            tapClassifier.reset()
                        } else {
                            val endCfg = latestGestureConfig
                            val gestureMs = System.currentTimeMillis() - downWallMs
                            if (threeFingerSession && !threeFingerFired && !moved && gestureMs <= 460L &&
                                endCfg.gesturesEnabled && endCfg.threeFingerEnabled
                            ) {
                                latestOnThreeFingerAction(endCfg.threeFingerTap)
                            } else if (!moved && !threeFingerSession) {
                                hasInteracted = true
                                if (maxFingers == 2) {
                                    if (gestureMs <= 460L && endCfg.gesturesEnabled && endCfg.twoFingerTapRightClick) {
                                        latestOnTwoFingerTapRightClick()
                                    }
                                } else if (maxFingers == 1) {
                                    if (viewOnly) {
                                        tapClassifier.reset()
                                    } else {
                                        val act = tapClassifier.classifyTap(
                                            nowMs = System.currentTimeMillis(),
                                            touchPos = firstDown.position,
                                            pointerNorm = latestGetPointerNorm(),
                                            maxTouchDistPx = doubleTapRadiusPx,
                                            isPointerRelative = true
                                        )
                                        latestOnTapClick(act == "double_click")
                                    }
                                }
                            }
                        }
                    } finally {
                        if (localDoubleTapDrag) {
                            latestOnDoubleTapDragEnd()
                        } else if (movedCursor) {
                            latestOnMoveEnd()
                        }
                    }
                }
            },
        contentAlignment = Alignment.Center
    ) {
        // Subtle tactile Force-Touch deck cue
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(4.dp)
        ) {
            if (doubleTapDragging) {
                Text(
                    text = "双击按住拖拽中 · 松手即释放",
                    color = VisorColors.Primary,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold
                )
            } else if (dragLocked) {
                Text(
                    text = "拖拽已按住 · 滑动拖选窗口或文字",
                    color = VisorColors.Primary,
                    fontSize = 12.sp,
                    fontWeight = FontWeight.SemiBold
                )
            } else if (!hasInteracted) {
                Text(
                    text = "Magic Trackpad",
                    color = Color.White.copy(alpha = 0.34f),
                    fontSize = 13.sp,
                    fontWeight = FontWeight.Medium
                )
                Text(
                    text = "单指移光标 · 双击按住拖拽 · 双指全向滚屏/右键 · 三指手势",
                    color = Color.White.copy(alpha = 0.22f),
                    fontSize = 10.sp
                )
            } else {
                Box(
                    modifier = Modifier
                        .width(38.dp)
                        .height(3.dp)
                        .clip(RoundedCornerShape(999.dp))
                        .background(Color.White.copy(alpha = 0.10f))
                )
            }
        }
    }
}
