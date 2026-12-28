package com.visor.app

import com.visor.app.data.ClipboardItemDto
import com.visor.app.data.ClipboardSyncHelper
import com.visor.app.data.TransferItemDto
import com.visor.app.data.firstWebUrl
import java.io.File
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

// Leave a frame for dispatch and restoring the window flags before the 180 ms limit.
internal const val PORTAL_FOCUS_MS = 160L
internal const val PORTAL_TOAST_MS = 2_500L

internal class PortalTimer {
    private var remaining = PORTAL_TOAST_MS
    private var started: Long? = null

    fun resume(now: Long): Long {
        started = now
        return remaining
    }

    fun pause(now: Long) {
        val since = started ?: return
        remaining = (remaining - (now - since)).coerceAtLeast(0L)
        started = null
    }
}

internal fun portalSummary(text: String): String {
    val single = text.trim().replace(Regex("""\s+"""), " ")
    if (single.codePointCount(0, single.length) <= 120) return single
    return single.take(single.offsetByCodePoints(0, 120)) + "…"
}

internal data class ShelfItem private constructor(val clip: ClipboardItemDto?, val file: TransferItemDto?) {
    val key = if (file != null) "file:${file.id}" else "clip:${requireNotNull(clip).id}"
    val time = normalizeEpochMs(file?.createdAt ?: requireNotNull(clip).createdAt)
    val text = clip?.takeIf { it.kind == "text" }?.text
    val image = text == null && (file?.mimeType ?: clip?.mimeType.orEmpty()).startsWith("image/", true)
    val label = portalSummary(text ?: file?.filename ?: "Mac 图片").ifBlank { "未命名文件" }
    val url = text?.let(::firstWebUrl)
    val title = when {
        url != null -> "⚡ Mac 刚传来链接"
        text != null -> "⚡ Mac 刚复制文字"
        image -> "⚡ Mac 刚传来图片"
        else -> "⚡ Mac 刚传来文件"
    }

    // Opening a URL is always a separate, explicit action. The row copies the full original text.
    fun openTarget(openButton: Boolean) = url.takeIf { openButton }

    companion object {
        fun from(item: ClipboardItemDto, node: String): ShelfItem? {
            if (item.id.isBlank() || item.sourceDevice != "mac" ||
                node.isNotBlank() && item.sourceNodeId.isNotBlank() && item.sourceNodeId != node) return null
            if (item.kind == "text" && item.text.isNotBlank() ||
                item.kind == "image" && item.mimeType.startsWith("image/", true)) return ShelfItem(item, null)
            return null
        }

        fun from(item: TransferItemDto, node: String): ShelfItem? {
            if (item.id.isBlank() || item.direction != "mac_to_phone" || item.sourceDevice == "android" ||
                node.isNotBlank() && item.nodeId != node) return null
            return ShelfItem(null, item)
        }
    }
}

internal fun recentShelf(items: List<ShelfItem>) =
    items.sortedByDescending { it.time }.distinctBy { it.key }.take(6)

// Server IDs are opaque UUIDs. Only WS creations advance the local sequence.
// History, reconnect catch-up and opening the shelf never create a notification.
internal class PortalInbox {
    private val seen = linkedSetOf<String>()
    private val phoneHashes = linkedMapOf<String, Long>()
    private var sequence = 0L

    fun phoneWrite(hash: String, time: Long) {
        if (hash.isBlank()) return
        phoneHashes[hash] = normalizeEpochMs(time)
        if (phoneHashes.size > 64) phoneHashes.remove(phoneHashes.keys.first())
    }

    fun accept(item: ShelfItem, realtime: Boolean): Long? {
        if (!seen.add(item.key)) return null
        if (seen.size > 512) seen.remove(seen.first())
        if (!realtime) return null
        val clip = item.clip
        if (clip != null && clip.autoSync) {
            if (ClipboardSyncHelper.wasRecentlyPushed(clip.sha256)) return null
            val pushed = phoneHashes[clip.sha256]
            if (pushed != null && item.time - pushed in -999L..30_000L) return null
        }
        return ++sequence
    }
}

internal fun canShowIncoming(foreground: Boolean, live: Boolean, mode: PortalMode, touching: Boolean) =
    !foreground && live && mode == PortalMode.BAR && !touching

internal fun opensShelf(dx: Float, dy: Float, moving: Boolean) =
    !moving && (dx < -20f && -dx > kotlin.math.abs(dy) ||
        kotlin.math.abs(dx) < 10f && kotlin.math.abs(dy) < 10f)

// Bound the long edge too, so a narrow scrolling screenshot cannot defeat min-edge sampling.
internal fun portalSampleSize(width: Int, height: Int, target: Int): Int {
    if (width <= 0 || height <= 0 || target <= 0) return 1
    var sample = com.visor.app.data.computeThumbnailSampleSize(width, height, target)
    while (maxOf(width, height) / sample > target * 4) sample *= 2
    return sample
}

internal fun shouldRestorePortalFocus(focusApplied: Boolean, attached: Boolean) = focusApplied || attached

// Keep the drag source attached across configuration and feed changes. Hiding takes precedence.
internal class PortalDragGuard {
    var active = false
        private set
    private var pending = false

    fun begin() {
        active = true
        pending = false
    }

    fun defer(next: PortalMode): Boolean {
        if (!active || next == PortalMode.HIDDEN) return false
        pending = true
        return true
    }

    fun finish(): Boolean {
        active = false
        val refresh = pending
        pending = false
        return refresh
    }
}

internal suspend fun <T> portalLoadOrNull(load: suspend () -> T): T? {
    val result = try {
        load()
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }
    currentCoroutineContext().ensureActive()
    return result
}

// Prefetch and actions share a successful download. A failed attempt leaves no cached result.
internal class PortalFile(private val fetch: suspend () -> File) {
    private val mutex = Mutex()
    private var cached: File? = null

    suspend fun get(): File? = mutex.withLock {
        cached ?: portalLoadOrNull(fetch)?.also { cached = it }
    }
}

private val portalDigest = Regex("[0-9a-fA-F]{64}")

internal suspend fun preparePortalImage(dir: File, item: ClipboardItemDto, download: suspend () -> ByteArray): File {
    val ext = when (item.mimeType) {
        "image/jpeg", "image/jpg" -> "jpg"
        "image/webp" -> "webp"
        "image/gif" -> "gif"
        else -> "png"
    }
    val expected = item.sha256.takeIf { portalDigest.matches(it) }?.lowercase()
    fun target(hash: String) = File(dir, "mac-$hash.$ext")
    if (expected != null) {
        val cached = target(expected)
        if (cached.isFile && cached.length() > 0L) return cached
    }

    val bytes = download()
    currentCoroutineContext().ensureActive()
    check(bytes.isNotEmpty())
    val hash = ClipboardSyncHelper.sha256Hex(bytes)
    check(expected == null || expected == hash)
    val file = target(hash)
    dir.mkdirs()
    val temp = File.createTempFile("mac-", ".part", dir)
    try {
        temp.writeBytes(bytes)
        currentCoroutineContext().ensureActive()
        check(temp.renameTo(file))
        return file
    } finally {
        temp.delete()
    }
}

private fun normalizeEpochMs(ts: Long): Long = when {
    ts <= 0L -> 0L
    ts < 1_000_000_000_000L -> ts * 1000L
    else -> ts
}
