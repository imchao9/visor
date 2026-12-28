package com.visor.app.data

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.util.Base64
import androidx.core.content.FileProvider
import java.io.ByteArrayOutputStream
import java.io.File
import java.security.MessageDigest
import kotlin.math.max
import kotlin.math.roundToInt

sealed class LocalClipboardContent {
    abstract val sha256: String

    data class Text(
        val text: String,
        override val sha256: String
    ) : LocalClipboardContent()

    data class Image(
        val mimeType: String,
        val bytes: ByteArray,
        val width: Int,
        val height: Int,
        override val sha256: String
    ) : LocalClipboardContent() {
        fun toBase64(): String = Base64.encodeToString(bytes, Base64.NO_WRAP)
    }
}

object ClipboardSyncHelper {
    const val MAX_TEXT_BYTES = 256 * 1024
    const val MAX_IMAGE_BYTES = 5 * 1024 * 1024
    private const val MAX_IMAGE_EDGE = 2048
    private const val MAX_CACHED_IMAGE_FILES = 20

    private val lock = Any()
    private val recentWrittenHashes = LinkedHashMap<String, Long>()
    private val recentPushedHashes = LinkedHashMap<String, Long>()
    private var lastPushedHash: String = ""
    private var lastPushedAtMs: Long = 0L

    fun sha256Hex(bytes: ByteArray): String {
        val digest = MessageDigest.getInstance("SHA-256").digest(bytes)
        val sb = StringBuilder(digest.size * 2)
        for (b in digest) {
            sb.append(String.format("%02x", b))
        }
        return sb.toString()
    }

    fun isRecentlyWrittenFromRemote(hash: String, ttlMs: Long = 12_000L): Boolean {
        if (hash.isBlank()) return false
        val now = System.currentTimeMillis()
        synchronized(lock) {
            pruneOldLocked(now, ttlMs)
            val ts = recentWrittenHashes[hash] ?: return false
            return (now - ts) <= ttlMs
        }
    }

    fun markWrittenFromRemote(hash: String) {
        if (hash.isBlank()) return
        val now = System.currentTimeMillis()
        synchronized(lock) {
            recentWrittenHashes[hash] = now
            pruneOldLocked(now, 30_000L)
        }
    }

    fun shouldSkipAutoPush(hash: String, dedupeWindowMs: Long = 10_000L): Boolean {
        if (hash.isBlank()) return true
        if (isRecentlyWrittenFromRemote(hash)) return true
        val now = System.currentTimeMillis()
        synchronized(lock) {
            if (hash == lastPushedHash && (now - lastPushedAtMs) < dedupeWindowMs) {
                return true
            }
            return false
        }
    }

    fun markPushed(hash: String) {
        if (hash.isBlank()) return
        synchronized(lock) {
            lastPushedHash = hash
            lastPushedAtMs = System.currentTimeMillis()
            // Both HTTP send paths reach this point even if the event socket is reconnecting.
            recentPushedHashes.remove(hash)
            recentPushedHashes[hash] = lastPushedAtMs
            if (recentPushedHashes.size > 64) recentPushedHashes.remove(recentPushedHashes.keys.first())
        }
    }

    internal fun wasRecentlyPushed(hash: String, nowMs: Long = System.currentTimeMillis()): Boolean =
        synchronized(lock) {
            val sent = recentPushedHashes[hash] ?: return@synchronized false
            nowMs - sent in 0L..30_000L
        }

    private fun pruneOldLocked(now: Long, ttlMs: Long) {
        val it = recentWrittenHashes.entries.iterator()
        while (it.hasNext()) {
            val e = it.next()
            if (now - e.value > ttlMs) it.remove()
        }
    }

    fun readPhoneClipboard(context: Context, includeImage: Boolean = true, automatic: Boolean = false, snapshot: ClipData? = null): LocalClipboardContent? {
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return null
        val clip = snapshot ?: runCatching { cm.primaryClip }.getOrNull() ?: return null
        if (clip.itemCount <= 0) return null

        // The same extras key can be supplied by password managers on older releases.
        if (clip.description?.extras?.getBoolean("android.content.extra.IS_SENSITIVE", false) == true) return null

        val item = clip.getItemAt(0)
        // Our FileProvider images may be re-encoded on read, changing their SHA-256.
        if (automatic && item.uri?.authority == "${context.packageName}.fileprovider") {
            val path = item.uri?.pathSegments.orEmpty()
            if (path.firstOrNull() == "clipboard" || path.take(2) == listOf("attachments", "transfers")) return null
        }
        if (includeImage) {
            val uri = item.uri
            if (uri != null) {
                val resolvedMime = runCatching { context.contentResolver.getType(uri) }.getOrNull()
                    ?: clip.description?.let { desc ->
                        (0 until desc.mimeTypeCount).map { desc.getMimeType(it) }.firstOrNull { it.startsWith("image/") }
                    }
                if (resolvedMime != null && resolvedMime.startsWith("image/")) {
                    val img = decodeAndCompressImageUri(context, uri, resolvedMime)
                    if (img != null) return img
                }
            }
        }

        // Do not expose a provider URI as clipboard text if its image grant expired.
        if (item.uri?.scheme == "content" && item.text.isNullOrBlank()) return null
        val text = runCatching { item.coerceToText(context)?.toString() }.getOrNull().orEmpty()
        if (text.isBlank()) return null
        val bytes = text.toByteArray(Charsets.UTF_8)
        if (bytes.size > MAX_TEXT_BYTES) return null
        return LocalClipboardContent.Text(text = text, sha256 = sha256Hex(bytes))
    }

    fun writeTextToPhoneClipboard(context: Context, text: String, knownHash: String = ""): Boolean {
        if (text.isEmpty()) return false
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return false
        val hash = knownHash.ifBlank { sha256Hex(text.toByteArray(Charsets.UTF_8)) }
        markWrittenFromRemote(hash)
        return runCatching {
            cm.setPrimaryClip(ClipData.newPlainText("Visor", text))
            true
        }.getOrDefault(false)
    }

    fun writeImageBytesToPhoneClipboard(
        context: Context,
        itemId: String,
        mimeType: String,
        bytes: ByteArray,
        knownHash: String = ""
    ): Boolean {
        if (bytes.isEmpty() || bytes.size > MAX_IMAGE_BYTES) return false
        val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return false
        val hash = knownHash.ifBlank { sha256Hex(bytes) }
        markWrittenFromRemote(hash)
        return runCatching {
            val dir = File(context.cacheDir, "clipboard").apply { mkdirs() }
            pruneCachedClipboardFiles(dir)
            val ext = when (mimeType.lowercase()) {
                "image/jpeg", "image/jpg" -> "jpg"
                "image/webp" -> "webp"
                "image/gif" -> "gif"
                else -> "png"
            }
            val safeId = itemId.replace(Regex("[^a-zA-Z0-9_-]"), "").ifBlank { "clip_${System.currentTimeMillis()}" }
            val outFile = File(dir, "$safeId.$ext")
            outFile.writeBytes(bytes)
            val uri: Uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", outFile)
            cm.setPrimaryClip(ClipData.newUri(context.contentResolver, "Visor Image", uri))
            true
        }.getOrDefault(false)
    }

    private fun pruneCachedClipboardFiles(dir: File) {
        val files = dir.listFiles()?.sortedByDescending { it.lastModified() } ?: return
        if (files.size <= MAX_CACHED_IMAGE_FILES) return
        files.drop(MAX_CACHED_IMAGE_FILES).forEach { runCatching { it.delete() } }
    }

    fun decodeAndCompressImageUri(context: Context, uri: Uri, rawMime: String): LocalClipboardContent.Image? {
        val rawBytes = runCatching {
            context.contentResolver.openInputStream(uri)?.use { input ->
                val out = ByteArrayOutputStream()
                val buffer = ByteArray(32768)
                while (true) {
                    val n = input.read(buffer)
                    if (n < 0) break
                    if (out.size() + n > 4 * MAX_IMAGE_BYTES) return null
                    out.write(buffer, 0, n)
                }
                out.toByteArray()
            }
        }.getOrNull() ?: return null
        if (rawBytes.isEmpty()) return null

        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(rawBytes, 0, rawBytes.size, bounds)
        val origW = bounds.outWidth
        val origH = bounds.outHeight
        if (origW <= 0 || origH <= 0) return null

        // Fast path: already small PNG/JPEG/WebP within dimension & byte ceiling
        val normMime = rawMime.lowercase()
        if (rawBytes.size <= MAX_IMAGE_BYTES && max(origW, origH) <= MAX_IMAGE_EDGE &&
            (normMime == "image/png" || normMime == "image/jpeg" || normMime == "image/webp")
        ) {
            return LocalClipboardContent.Image(
                mimeType = normMime,
                bytes = rawBytes,
                width = origW,
                height = origH,
                sha256 = sha256Hex(rawBytes)
            )
        }

        // Downscale + compress until <= 5MB
        var sampleSize = 1
        while (max(origW / sampleSize, origH / sampleSize) > MAX_IMAGE_EDGE * 2) {
            sampleSize *= 2
        }
        val opts = BitmapFactory.Options().apply { inSampleSize = sampleSize }
        val decoded = BitmapFactory.decodeByteArray(rawBytes, 0, rawBytes.size, opts) ?: return null
        var bmp = decoded
        val maxEdge = max(bmp.width, bmp.height)
        if (maxEdge > MAX_IMAGE_EDGE) {
            val scale = MAX_IMAGE_EDGE.toFloat() / maxEdge.toFloat()
            val nw = max(1, (bmp.width * scale).roundToInt())
            val nh = max(1, (bmp.height * scale).roundToInt())
            bmp = Bitmap.createScaledBitmap(bmp, nw, nh, true)
            if (bmp !== decoded) decoded.recycle()
        }

        try {
            // Try PNG first if not huge, else step JPEG quality
            if (normMime == "image/png") {
                val pngOut = ByteArrayOutputStream()
                bmp.compress(Bitmap.CompressFormat.PNG, 100, pngOut)
                val pngBytes = pngOut.toByteArray()
                if (pngBytes.size <= MAX_IMAGE_BYTES) {
                    return LocalClipboardContent.Image(
                        mimeType = "image/png",
                        bytes = pngBytes,
                        width = bmp.width,
                        height = bmp.height,
                        sha256 = sha256Hex(pngBytes)
                    )
                }
            }
            for (q in intArrayOf(88, 76, 62, 48)) {
                val jpgOut = ByteArrayOutputStream()
                bmp.compress(Bitmap.CompressFormat.JPEG, q, jpgOut)
                val jpgBytes = jpgOut.toByteArray()
                if (jpgBytes.size <= MAX_IMAGE_BYTES) {
                    return LocalClipboardContent.Image(
                        mimeType = "image/jpeg",
                        bytes = jpgBytes,
                        width = bmp.width,
                        height = bmp.height,
                        sha256 = sha256Hex(jpgBytes)
                    )
                }
            }
            return null
        } finally {
            bmp.recycle()
        }
    }
}
