package com.visor.app.data

import java.net.URI

private val webLink = Regex("""(?i)(?<![a-z0-9_/:=.\-])https?://[^\s<>「」【】《》。，！？、；：）‘’“”"'\\]+""")

fun firstWebUrl(text: String): String? = webLink.findAll(text).map { match ->
    val s = match.value.trimEnd('.', ',', '!', '?', ';', ':')
    var parens = s.count { it == ')' } - s.count { it == '(' }
    var brackets = s.count { it == ']' } - s.count { it == '[' }
    var end = s.length
    while (end > 0) {
        when (s[end - 1]) {
            ')' -> if (parens-- <= 0) break
            ']' -> if (brackets-- <= 0) break
            '}' -> Unit
            else -> break
        }
        end--
    }
    s.take(end)
}.firstOrNull { value ->
    runCatching {
        val uri = URI(value)
        uri.scheme.lowercase() in setOf("https", "http") && !uri.host.isNullOrBlank() &&
            uri.rawUserInfo == null && !uri.rawAuthority.endsWith(':') &&
            (uri.port == -1 || uri.port in 1..65535)
    }.getOrDefault(false)
}

data class DropInput(val text: String?, val streams: List<String>)

fun parseDrop(action: String?, text: String?, selection: String?, streams: List<String>): DropInput {
    val files = streams.distinct().filter { it.startsWith("content://") }.take(100)
    return when (action) {
        "android.intent.action.PROCESS_TEXT" -> DropInput(selection, emptyList())
        "android.intent.action.SEND" -> DropInput(text, files.take(1))
        "android.intent.action.SEND_MULTIPLE" -> DropInput(text, files)
        else -> DropInput(null, emptyList())
    }
}

fun LocalClipboardContent.request(node: String, auto: Boolean, paste: Boolean, open: Boolean = false): ClipboardPushReqDto {
    val image = this as? LocalClipboardContent.Image
    val text = (this as? LocalClipboardContent.Text)?.text
    return ClipboardPushReqDto(
        kind = if (image == null) "text" else "image", text = text, mimeType = image?.mimeType,
        imageB64 = image?.toBase64(), width = image?.width ?: 0, height = image?.height ?: 0,
        sha256 = sha256, targetNodeId = node, autoSync = auto, alsoPaste = paste,
        openUrl = if (open && !auto && !paste && text != null) firstWebUrl(text) else null
    )
}

internal fun resolveDropNode(nodes: List<NodeDto>, selected: String?): NodeDto {
    val online = nodes.filter { it.status != "offline" }
    return online.firstOrNull { !selected.isNullOrBlank() && it.id == selected }
        ?: online.firstOrNull() ?: error("暂无在线 Mac")
}
