package com.visor.app.data

import android.content.Context
import androidx.compose.runtime.Immutable
import com.google.gson.Gson
import com.google.gson.annotations.SerializedName
import com.google.gson.reflect.TypeToken

@Immutable
data class RemoteGestureConfig(
    val gesturesEnabled: Boolean = true,
    val threeFingerEnabled: Boolean = true,
    val twoFingerOmniScroll: Boolean = true,
    val twoFingerTapRightClick: Boolean = true,
    val doubleTapDragEnabled: Boolean = true,
    val threeFingerUp: String = "mission_control",
    val threeFingerDown: String = "show_desktop",
    val threeFingerLeft: String = "space_next",
    val threeFingerRight: String = "space_prev",
    val threeFingerTap: String = "spotlight"
)

@Immutable
data class RemoteGestureActionSpec(
    val key: String,
    val label: String,
    val shortHud: String,
    val category: String
)

object RemoteGestureCatalog {
    val bindableActions: List<RemoteGestureActionSpec> = listOf(
        RemoteGestureActionSpec("mission_control", "调度中心 (Mission Control)", "调度中心", "系统窗口"),
        RemoteGestureActionSpec("show_desktop", "显示桌面", "显示桌面", "系统窗口"),
        RemoteGestureActionSpec("app_windows", "当前应用全部窗口", "应用窗口", "系统窗口"),
        RemoteGestureActionSpec("space_next", "下一个桌面空间 (Ctrl+→)", "桌面 →", "系统窗口"),
        RemoteGestureActionSpec("space_prev", "上一个桌面空间 (Ctrl+←)", "← 桌面", "系统窗口"),
        RemoteGestureActionSpec("cmd_tab", "切换应用 (⌘Tab)", "⌘Tab 切应用", "系统窗口"),
        RemoteGestureActionSpec("spotlight", "Spotlight 搜索 (⌘Space)", "⌘Space 搜索", "效率"),
        RemoteGestureActionSpec("browser_back", "后退 (⌘[)", "← 后退", "浏览与编辑"),
        RemoteGestureActionSpec("browser_forward", "前进 (⌘])", "前进 →", "浏览与编辑"),
        RemoteGestureActionSpec("esc", "退出 / 取消 (Esc)", "Esc", "浏览与编辑"),
        RemoteGestureActionSpec("undo", "撤销 (⌘Z)", "⌘Z 撤销", "浏览与编辑"),
        RemoteGestureActionSpec("copy", "复制 (⌘C)", "⌘C 复制", "浏览与编辑"),
        RemoteGestureActionSpec("paste", "粘贴 (⌘V)", "⌘V 粘贴", "浏览与编辑"),
        RemoteGestureActionSpec("close_tab", "关闭标签页 (⌘W)", "⌘W 关闭", "浏览与编辑"),
        RemoteGestureActionSpec("toggle_keyboard", "呼出 / 收起键盘", "切换键盘", "远控工具"),
        RemoteGestureActionSpec("switch_display", "切换显示器", "切换显示器", "远控工具"),
        RemoteGestureActionSpec("none", "关闭此手势", "已禁用", "禁用")
    )

    private val labelByKey: Map<String, RemoteGestureActionSpec> = bindableActions.associateBy { it.key }

    fun specOf(key: String): RemoteGestureActionSpec =
        labelByKey[key] ?: RemoteGestureActionSpec(key, key, key, "其他")

    fun labelForAction(key: String): String = when (key) {
        "click" -> "单击左键"
        "double_click" -> "双击"
        "right_click" -> "右键点击"
        "drag" -> "拖拽移动 / 选区"
        "double_tap_drag" -> "双击按住拖拽"
        "scroll_v" -> "上下滚屏"
        "scroll_h" -> "左右横向滚屏"
        "type_text" -> "文本输入"
        "enter" -> "回车发送"
        "backspace" -> "退格删除"
        "open_app" -> "切换 / 打开应用"
        "voice_cmd" -> "语音操控"
        else -> labelByKey[key]?.label ?: key
    }

    /**
     * Resolves a gesture action key into a direct macOS ComputerUseActionDto when applicable.
     * Returns null for local UI actions ("toggle_keyboard", "switch_display", "none") handled in Compose.
     */
    fun toMacAction(key: String, displayIndex: Int): ComputerUseActionDto? = when (key) {
        "mission_control" -> ComputerUseActionDto(action = "mission_control", display = displayIndex)
        "show_desktop" -> ComputerUseActionDto(action = "show_desktop", display = displayIndex)
        "app_windows" -> ComputerUseActionDto(action = "app_windows", display = displayIndex)
        "space_next" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("ctrl", "right"))
        "space_prev" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("ctrl", "left"))
        "cmd_tab" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "tab"))
        "spotlight" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "space"))
        "browser_back" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "["))
        "browser_forward" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "]"))
        "esc" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("esc"))
        "undo" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "z"))
        "copy" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "c"))
        "paste" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "v"))
        "close_tab" -> ComputerUseActionDto(action = "hotkey", display = displayIndex, keys = listOf("cmd", "w"))
        else -> null
    }
}

data class RemoteUsageDeltaDto(
    @SerializedName("action_key") val actionKey: String,
    val label: String,
    val source: String,
    val count: Int
)

data class RemoteUsageUploadRequest(
    val events: List<RemoteUsageDeltaDto>
)

@Immutable
data class RemoteUsageActionStatDto(
    @SerializedName("action_key") val actionKey: String = "",
    val label: String = "",
    val count: Int = 0,
    @SerializedName("share_pct") val sharePct: Double = 0.0,
    @SerializedName("top_source") val topSource: String = "",
    @SerializedName("last_used_at") val lastUsedAt: Long = 0L
)

@Immutable
data class RemoteUsageSuggestionDto(
    @SerializedName("action_key") val actionKey: String = "",
    val label: String = "",
    val count: Int = 0,
    val reason: String = ""
)

@Immutable
data class RemoteUsageSummaryDto(
    val days: Int = 30,
    @SerializedName("total_events") val totalEvents: Int = 0,
    @SerializedName("by_source") val bySource: Map<String, Int> = emptyMap(),
    @SerializedName("top_actions") val topActions: List<RemoteUsageActionStatDto> = emptyList(),
    @SerializedName("gesture_suggestions") val gestureSuggestions: List<RemoteUsageSuggestionDto> = emptyList()
)

/**
 * Privacy-safe, zero-latency local accumulator for remote-control action frequency.
 * Only tracks action keys + trigger sources (never text inputs or screen contents).
 */
class RemoteUsageTracker(context: Context) {
    private val prefs = context.getSharedPreferences("visor_remote_usage", Context.MODE_PRIVATE)
    private val gson = Gson()
    private val lock = Any()

    // Pending unsynced counts keyed by "actionKey|source"
    private val pending = LinkedHashMap<String, MutableDelta>()
    // Local cumulative counts persisted so user gets instant insights even offline
    private val localTotals = LinkedHashMap<String, MutableDelta>()

    private data class MutableDelta(
        val actionKey: String,
        var label: String,
        val source: String,
        var count: Int,
        var lastUsedAt: Long
    )

    init {
        loadLocalTotals()
    }

    fun record(actionKey: String, source: String, label: String = RemoteGestureCatalog.labelForAction(actionKey)) {
        val normKey = actionKey.trim().lowercase()
        val normSrc = source.trim().lowercase().ifBlank { "button" }
        if (normKey.isBlank() || normKey == "none") return
        val now = System.currentTimeMillis() / 1000L
        val composite = "$normKey|$normSrc"
        synchronized(lock) {
            val p = pending[composite]
            if (p != null) {
                p.count += 1
                p.lastUsedAt = now
            } else {
                pending[composite] = MutableDelta(normKey, label, normSrc, 1, now)
            }
            val l = localTotals[composite]
            if (l != null) {
                l.count += 1
                l.lastUsedAt = now
            } else {
                localTotals[composite] = MutableDelta(normKey, label, normSrc, 1, now)
            }
            saveLocalTotalsLocked()
        }
    }

    fun drainPendingDeltas(): List<RemoteUsageDeltaDto> = synchronized(lock) {
        if (pending.isEmpty()) return emptyList()
        val out = pending.values.map {
            RemoteUsageDeltaDto(
                actionKey = it.actionKey,
                label = it.label,
                source = it.source,
                count = it.count
            )
        }
        pending.clear()
        out
    }

    fun restoreFailedDeltas(deltas: List<RemoteUsageDeltaDto>) {
        if (deltas.isEmpty()) return
        val now = System.currentTimeMillis() / 1000L
        synchronized(lock) {
            deltas.forEach { d ->
                val composite = "${d.actionKey}|${d.source}"
                val p = pending[composite]
                if (p != null) {
                    p.count += d.count
                } else {
                    pending[composite] = MutableDelta(d.actionKey, d.label, d.source, d.count, now)
                }
            }
        }
    }

    fun buildLocalSummary(): RemoteUsageSummaryDto = synchronized(lock) {
        if (localTotals.isEmpty()) return RemoteUsageSummaryDto()
        var total = 0
        val bySource = LinkedHashMap<String, Int>()
        data class Agg(
            val key: String,
            var label: String,
            var total: Int = 0,
            var topSource: String = "",
            var topSrcCnt: Int = 0,
            var btnCnt: Int = 0,
            var lastUsedAt: Long = 0L
        )
        val byAction = LinkedHashMap<String, Agg>()
        localTotals.values.forEach { d ->
            total += d.count
            bySource[d.source] = (bySource[d.source] ?: 0) + d.count
            val a = byAction.getOrPut(d.actionKey) { Agg(d.actionKey, d.label) }
            a.total += d.count
            if (d.count > a.topSrcCnt) {
                a.topSrcCnt = d.count
                a.topSource = d.source
            }
            if (d.source == "button" || d.source == "hotkey") {
                a.btnCnt += d.count
            }
            if (d.lastUsedAt > a.lastUsedAt) a.lastUsedAt = d.lastUsedAt
        }
        val sorted = byAction.values.sortedWith(
            compareByDescending<Agg> { it.total }.thenByDescending { it.lastUsedAt }
        )
        val bindableSet = RemoteGestureCatalog.bindableActions.map { it.key }.toSet()
        val topActions = sorted.take(20).map { a ->
            val pct = if (total > 0) ((a.total * 1000.0) / total).toInt() / 10.0 else 0.0
            RemoteUsageActionStatDto(
                actionKey = a.key,
                label = a.label.ifBlank { RemoteGestureCatalog.labelForAction(a.key) },
                count = a.total,
                sharePct = pct,
                topSource = a.topSource,
                lastUsedAt = a.lastUsedAt
            )
        }
        val suggestions = sorted
            .filter { it.key in bindableSet && it.btnCnt >= 3 && it.topSource != "gesture" }
            .take(4)
            .map { a ->
                RemoteUsageSuggestionDto(
                    actionKey = a.key,
                    label = a.label,
                    count = a.btnCnt,
                    reason = "本机已通过按钮触发 ${a.btnCnt} 次，推荐绑定到三指手势"
                )
            }
        RemoteUsageSummaryDto(
            days = 30,
            totalEvents = total,
            bySource = bySource,
            topActions = topActions,
            gestureSuggestions = suggestions
        )
    }

    private fun loadLocalTotals() {
        val raw = prefs.getString(KEY_LOCAL_TOTALS, null) ?: return
        runCatching {
            val type = object : TypeToken<List<MutableDelta>>() {}.type
            val list: List<MutableDelta> = gson.fromJson(raw, type) ?: return
            synchronized(lock) {
                list.forEach { d ->
                    localTotals["${d.actionKey}|${d.source}"] = d
                }
            }
        }
    }

    private fun saveLocalTotalsLocked() {
        runCatching {
            prefs.edit().putString(KEY_LOCAL_TOTALS, gson.toJson(localTotals.values.toList())).apply()
        }
    }

    companion object {
        private const val KEY_LOCAL_TOTALS = "local_usage_totals_v1"
    }
}
