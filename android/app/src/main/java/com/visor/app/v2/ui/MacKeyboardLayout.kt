package com.visor.app.v2.ui

internal data class MacKey(
    val id: String,
    val label: String = id,
    val units: Float = 1f,
    val shifted: String? = null
) {
    val letter = id.length == 1 && id[0] in 'a'..'z'
    val repeatable = id in setOf("backspace", "del", "space", "left", "up", "down", "right")
}

private fun printable(base: String, shifted: String) = base.zip(shifted) { a, b ->
    MacKey(a.toString(), shifted = b.toString())
}
private fun letters(row: String) = printable(row, row.uppercase())

internal val macRows = listOf(
    listOf(MacKey("escape", "Esc", 1.18f)) + (1..12).map { MacKey("f$it", "F$it") } +
        MacKey("del", "⌦ Del", 1.65f),
    printable("`1234567890-=", "~!@#$%^&*()_+") + MacKey("backspace", "⌫", 1.7f),
    listOf(MacKey("tab", "Tab", 1.5f)) + letters("qwertyuiop") + printable("[]\\", "{}|"),
    listOf(MacKey("caps", "Caps", 1.85f)) + letters("asdfghjkl") + printable(";'", ":\"") +
        MacKey("return", "⏎ Return", 2.55f),
    listOf(MacKey("shift", "⇧ Shift", 2.3f)) + letters("zxcvbnm") + printable(",./", "<>?") +
        MacKey("shift", "⇧", 2.3f),
    listOf(MacKey("fn"), MacKey("ctrl", "⌃"), MacKey("alt", "⌥"), MacKey("cmd", "⌘", 1.3f),
        MacKey("space", "Space", 4.2f), MacKey("cmd", "⌘", 1.3f), MacKey("alt", "⌥"),
        MacKey("left", "←"), MacKey("up", "↑"), MacKey("down", "↓"), MacKey("right", "→"))
)

internal enum class KeyMode { Off, Once, Locked }

internal data class MacModifiers(
    val once: Set<String> = emptySet(),
    val locked: Set<String> = emptySet(),
    val caps: Boolean = false,
    private val last: String? = null,
    private val lastAt: Long = 0
) {
    fun mode(id: String) = when {
        id in locked || (id == "caps" && caps) -> KeyMode.Locked
        id in once -> KeyMode.Once
        else -> KeyMode.Off
    }

    private fun shifted(key: MacKey) = (mode("shift") != KeyMode.Off) xor (caps && key.letter)

    fun face(key: MacKey) = if (shifted(key)) key.shifted ?: key.label else key.label

    // Caps is virtual. Do not toggle the host's physical latch or shift punctuation.
    fun chord(key: MacKey): List<String> = modifiers.filter {
        if (it == "shift") shifted(key) else mode(it) != KeyMode.Off
    } + key.id

    fun press(id: String, now: Long): MacModifiers = when {
        id == "caps" -> copy(caps = !caps, last = null)
        id == "wake" -> MacModifiers()
        id !in modifiers -> copy(once = emptySet(), last = null)
        id in locked -> copy(locked = locked - id, last = null)
        id in once && last == id && now - lastAt in 0..300L ->
            copy(once = once - id, locked = locked + id, last = null)
        id in once -> copy(once = once - id, last = null)
        else -> copy(once = once + id, last = id, lastAt = now)
    }

    companion object {
        val modifiers = listOf("fn", "ctrl", "alt", "shift", "cmd")
    }
}
