package com.visor.app.v2.engine

import androidx.compose.runtime.Immutable
import com.visor.app.data.ClipboardItemDto
import com.visor.app.data.TransferItemDto
import com.visor.app.data.AndroidReleaseDto
import com.visor.app.data.NodeDto
import com.visor.app.data.PrefsStore

enum class StreamMode(val label: String) {
    OFFICE("Office"), CINEMA("Cinema"), GAME("Game")
}

enum class TouchMode(val label: String) {
    DIRECT("指哪点哪"),
    TRACKPAD("触控板")
}

enum class DisplayPreset(val label: String) {
    AUTO_FIT("Auto Fit"), NATIVE_4K("Native 4K"), MAC_SCREEN("Mac Screen")
}

enum class ConnectionPhase { DISCONNECTED, SEARCHING, CONNECTING, LIVE, ERROR }

data class TelemetryState(
    val resolutionLabel: String = "4K",
    val streamWidth: Int = 0,
    val streamHeight: Int = 0,
    val fps: Int = 0,
    val targetFps: Int = 60,
    val rttMs: Int = 0,
    val jitterMs: Int = 0,
    val bitrateMbps: Float = 0f,
    val targetBitrateMbps: Float = 0f,
    val lossPercent: Float = 0f,
    val transportLabel: String = "DIRECT",
    val endpoint: String = "",
    val codecLabel: String = "HEVC",
    val audioActive: Boolean = false,
    val micBridgeReady: Boolean = false,
    val virtualDisplayActive: Boolean = false,
    val fecRecoveredCount: Int = 0
) {
    fun formattedLine(): String {
        val rateStr = if (bitrateMbps >= 0.1f) String.format(java.util.Locale.US, "%.1f Mbps", bitrateMbps) else "-- Mbps"
        val lossStr = String.format(java.util.Locale.US, "%.1f%%", lossPercent)
        return "$resolutionLabel $codecLabel · ${fps} FPS · $rateStr · ${rttMs}ms · 丢包 $lossStr"
    }

    fun compactHudLine(): String {
        val rateStr = String.format(java.util.Locale.US, "%.1fM", bitrateMbps)
        val lossStr = String.format(java.util.Locale.US, "%.1f%%", lossPercent)
        return "$resolutionLabel $codecLabel · ${fps}/${targetFps}fps · $rateStr · ${rttMs}ms · $lossStr · $transportLabel"
    }
}

data class SkydiveVoiceState(
    val isListening: Boolean = false,
    val amplitude: Float = 0f,
    val statusText: String = "Skydive · Listening",
    val micPermissionMissing: Boolean = false
)

data class OtaUpdateState(
    val available: AndroidReleaseDto? = null,
    val checking: Boolean = false,
    val downloading: Boolean = false,
    val progress: Int = 0
)

data class VisorV2UiState(
    val curtain: Boolean = false,
    val wakingId: String? = null,
    val phase: ConnectionPhase = ConnectionPhase.SEARCHING,
    val serverUrl: String = PrefsStore.DEFAULT_SERVER_URL,
    val apiKeyConfigured: Boolean = false,
    val nodes: List<NodeDto> = emptyList(),
    val selectedNodeId: String? = null,
    val activeNodeName: String = "MacBook Pro",
    val activeNodeId: String? = null,
    val errorMessage: String? = null,
    val mode: StreamMode = StreamMode.OFFICE,
    val touchMode: TouchMode = TouchMode.DIRECT,
    val displayPreset: DisplayPreset = DisplayPreset.MAC_SCREEN,
    val fillScreen: Boolean = false,
    val autoKeyboard: Boolean = true,
    val showHudOverlay: Boolean = false,
    val portraitSplitMode: Boolean = true,
    val frontAppBundleId: String = "",
    val frontAppName: String = "",
    val isLandscape: Boolean = false,
    val audioMuted: Boolean = false,
    val telemetry: TelemetryState = TelemetryState(),
    val skyEngine: String = "mini",
    val skydive: SkydiveVoiceState = SkydiveVoiceState(),
    val ota: OtaUpdateState = OtaUpdateState(),
    val zoomScale: Float = 1f,
    val zoomPanX: Float = 0f,
    val zoomPanY: Float = 0f,
    val cursorNormX: Float = 0.5f,
    val cursorNormY: Float = 0.5f,
    val desktopWidth: Int = 1920,
    val desktopHeight: Int = 1080,
    val macTextFocusedSeq: Long = 0L,
    val macTextFocused: Boolean = false,
    val toast: String? = null,
    val transferClipboard: TransferClipboardState = TransferClipboardState(),
    val targetFps: Int = 60,
    val physicalDisplayIndex: Int = 1
)

@Immutable
data class ActiveTransferTask(
    val localId: String,
    val filename: String,
    val direction: String,
    val progress: Float = 0f,
    val channel: String = "",
    val done: Boolean = false,
    val error: String? = null
)

@Immutable
data class TransferClipboardState(
    val transfers: List<TransferItemDto> = emptyList(),
    val loadingTransfers: Boolean = false,
    val activeTasks: List<ActiveTransferTask> = emptyList(),
    val clipboardItems: List<ClipboardItemDto> = emptyList(),
    val loadingClipboard: Boolean = false,
    val screenshots: Boolean = true,
    val paste: Boolean = false,
    val web: String? = null,
    val file: Boolean = false,
    val openTransfers: Boolean = false,
    val autoClipboardSync: Boolean = true,
    val pendingSharedUris: List<String> = emptyList()
)
