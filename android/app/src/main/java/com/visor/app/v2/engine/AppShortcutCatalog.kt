package com.visor.app.v2.engine

data class MacShortcutAction(
    val label: String,
    val keyLabel: String,
    val combo: String,
    val isSingleKey: Boolean = false,
    val accent: Boolean = false
)

data class AppShortcutProfile(
    val id: String,
    val displayName: String,
    val actions: List<MacShortcutAction>
)

/**
 * Context-aware Mac shortcut deck: automatically adapts thumb-zone 1-tap actions
 * to whichever macOS app is currently in the foreground (Antigravity, ChatGPT, Browser, IDE, Terminal, Chat).
 */
object AppShortcutCatalog {
    private val antigravity = AppShortcutProfile(
        id = "antigravity",
        displayName = "Antigravity",
        actions = listOf(
            MacShortcutAction("发消息", "⏎", "return", isSingleKey = true),
            MacShortcutAction("上个对话", "⇧⌘[", "shift+cmd+["),
            MacShortcutAction("下个对话", "⇧⌘]", "shift+cmd+]"),
            MacShortcutAction("返回", "⌃-", "ctrl+-"),
            MacShortcutAction("新对话", "⌘N", "cmd+n"),
            MacShortcutAction("搜对话", "⌘K", "cmd+k"),
            MacShortcutAction("Agent", "⌘I", "cmd+i"),
            MacShortcutAction("换行", "⇧⏎", "shift+return"),
            MacShortcutAction("停止", "Esc", "escape", isSingleKey = true),
            MacShortcutAction("关标签", "⌘W", "cmd+w"),
            MacShortcutAction("全窗口", "调度", "mission_control"),
            MacShortcutAction("退程序", "⌘Q", "cmd+q", accent = true)
        )
    )

    private val chatgpt = AppShortcutProfile(
        id = "chatgpt",
        displayName = "ChatGPT",
        actions = listOf(
            MacShortcutAction("发消息", "⏎", "return", isSingleKey = true),
            MacShortcutAction("新对话", "⌘N", "cmd+n"),
            MacShortcutAction("搜对话", "⌘K", "cmd+k"),
            MacShortcutAction("换行", "⇧⏎", "shift+return"),
            MacShortcutAction("复制", "⌘C", "cmd+c"),
            MacShortcutAction("粘贴", "⌘V", "cmd+v"),
            MacShortcutAction("停止", "Esc", "escape", isSingleKey = true),
            MacShortcutAction("关窗", "⌘W", "cmd+w"),
            MacShortcutAction("全窗口", "调度", "mission_control"),
            MacShortcutAction("退程序", "⌘Q", "cmd+q", accent = true)
        )
    )

    private val browser = AppShortcutProfile(
        id = "browser",
        displayName = "浏览器",
        actions = listOf(
            MacShortcutAction("返回", "⌘[", "cmd+["),
            MacShortcutAction("关标签", "⌘W", "cmd+w"),
            MacShortcutAction("新标签", "⌘T", "cmd+t"),
            MacShortcutAction("上个标签", "⇧⌘[", "shift+cmd+["),
            MacShortcutAction("下个标签", "⇧⌘]", "shift+cmd+]"),
            MacShortcutAction("刷新", "⌘R", "cmd+r"),
            MacShortcutAction("地址栏", "⌘L", "cmd+l"),
            MacShortcutAction("恢复标签", "⇧⌘T", "shift+cmd+t"),
            MacShortcutAction("退全屏", "Esc", "escape", isSingleKey = true),
            MacShortcutAction("全窗口", "⌃↑", "ctrl+up"),
            MacShortcutAction("退程序", "⌘Q", "cmd+q", accent = true)
        )
    )

    private val editor = AppShortcutProfile(
        id = "editor",
        displayName = "编辑器",
        actions = listOf(
            MacShortcutAction("命令", "⇧⌘P", "shift+cmd+p"),
            MacShortcutAction("搜文件", "⌘P", "cmd+p"),
            MacShortcutAction("返回", "⌃-", "ctrl+-"),
            MacShortcutAction("保存", "⌘S", "cmd+s"),
            MacShortcutAction("撤销", "⌘Z", "cmd+z"),
            MacShortcutAction("终端", "⌃`", "ctrl+grave"),
            MacShortcutAction("关标签", "⌘W", "cmd+w"),
            MacShortcutAction("全窗口", "⌃↑", "ctrl+up"),
            MacShortcutAction("退程序", "⌘Q", "cmd+q", accent = true)
        )
    )

    private val terminal = AppShortcutProfile(
        id = "terminal",
        displayName = "终端",
        actions = listOf(
            MacShortcutAction("中断", "⌃C", "ctrl+c", accent = true),
            MacShortcutAction("清屏", "⌘K", "cmd+k"),
            MacShortcutAction("上条", "↑", "up", isSingleKey = true),
            MacShortcutAction("回车", "⏎", "return", isSingleKey = true),
            MacShortcutAction("补全", "Tab", "tab", isSingleKey = true),
            MacShortcutAction("新标签", "⌘T", "cmd+t"),
            MacShortcutAction("粘贴", "⌘V", "cmd+v"),
            MacShortcutAction("关标签", "⌘W", "cmd+w"),
            MacShortcutAction("全窗口", "⌃↑", "ctrl+up")
        )
    )

    private val imChat = AppShortcutProfile(
        id = "chat",
        displayName = "消息",
        actions = listOf(
            MacShortcutAction("发送", "⏎", "return", isSingleKey = true),
            MacShortcutAction("搜索", "⌘F", "cmd+f"),
            MacShortcutAction("上个会话", "⇧⌃Tab", "shift+ctrl+tab"),
            MacShortcutAction("下个会话", "⌃Tab", "ctrl+tab"),
            MacShortcutAction("复制", "⌘C", "cmd+c"),
            MacShortcutAction("粘贴", "⌘V", "cmd+v"),
            MacShortcutAction("关窗", "⌘W", "cmd+w"),
            MacShortcutAction("全窗口", "⌃↑", "ctrl+up")
        )
    )

    private val general = AppShortcutProfile(
        id = "general",
        displayName = "Mac",
        actions = listOf(
            MacShortcutAction("关窗口", "⌘W", "cmd+w"),
            MacShortcutAction("退程序", "⌘Q", "cmd+q", accent = true),
            MacShortcutAction("全窗口", "⌃↑", "ctrl+up"),
            MacShortcutAction("返回", "⌘[", "cmd+["),
            MacShortcutAction("退全屏", "Esc", "escape", isSingleKey = true),
            MacShortcutAction("全屏", "⌃⌘F", "ctrl+cmd+f"),
            MacShortcutAction("搜应用", "⌘␣", "cmd+space"),
            MacShortcutAction("复制", "⌘C", "cmd+c"),
            MacShortcutAction("粘贴", "⌘V", "cmd+v")
        )
    )

    fun resolve(bundleId: String, appName: String): AppShortcutProfile {
        val bid = bundleId.lowercase()
        val name = appName.lowercase()
        val base = when {
            "antigravity" in bid || "antigravity" in name -> antigravity
            bid.startsWith("com.openai.") || "chatgpt" in name || "skydive" in name || "codex" in name -> chatgpt
            "chrome" in bid || "safari" in bid || "edge" in bid || "firefox" in bid ||
                "browser" in bid || "ego.lite" in bid || "arc" in name -> browser
            "vscode" in bid || "cursor" in bid || "xcode" in bid || "jetbrains" in bid ||
                "t3" in name || "code" in name -> editor
            "terminal" in bid || "iterm" in bid || "warp" in bid || "kitty" in bid ||
                "alacritty" in bid || "anaconda" in name || "conda" in name -> terminal
            "wechat" in bid || "lark" in bid || "feishu" in bid ||
                "slack" in bid || "telegram" in bid || "微信" in appName || "信息" in appName || "飞书" in appName -> imChat
            else -> general
        }
        val label = appName.trim().takeIf { it.isNotBlank() && it.length <= 14 } ?: base.displayName
        return base.copy(displayName = label)
    }

    /** Context-safe Back action: browser -> ⌘[, IDE/Antigravity -> ⌃-, everywhere else -> Esc (never outdents code!). */
    fun backActionFor(bundleId: String, appName: String): MacShortcutAction {
        val profile = resolve(bundleId, appName)
        return when (profile.id) {
            "browser" -> MacShortcutAction("后退", "⌘[", "cmd+[")
            "antigravity", "editor" -> MacShortcutAction("返回", "⌃-", "ctrl+-")
            else -> MacShortcutAction("返回", "Esc", "escape", isSingleKey = true)
        }
    }
}
