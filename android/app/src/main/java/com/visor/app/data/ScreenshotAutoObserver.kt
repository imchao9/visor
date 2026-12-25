package com.visor.app.data

import android.Manifest
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.database.ContentObserver
import android.net.Uri
import android.os.Build
import android.provider.MediaStore.Images.Media
import kotlinx.coroutines.*

val imagePermission get() = if (Build.VERSION.SDK_INT >= 33) Manifest.permission.READ_MEDIA_IMAGES
    else Manifest.permission.READ_EXTERNAL_STORAGE

fun isScreenshot(path: String, ageSeconds: Long, pending: Boolean) =
    !pending && ageSeconds in 0..10 && !path.contains("Pictures/Visor/", true) &&
        (path.contains("screenshot", true) || path.contains("截屏"))

class ScreenshotDedup {
    private val entries = mutableMapOf<String, Long>()
    @Synchronized fun seen(uri: String, now: Long) = entries[uri]?.let { now - it <= 12 } == true

    @Synchronized fun accept(uri: String, hash: String, now: Long): Boolean {
        entries.entries.removeAll { now - it.value > 12 }
        if (uri in entries || hash in entries) return false
        entries[uri] = now
        entries[hash] = now
        return true
    }
}

class ScreenshotAutoObserver(private val context: Context, private val scope: CoroutineScope,
                             private val send: (LocalClipboardContent.Image) -> Unit) : ContentObserver(null) {
    private val resolver = context.contentResolver
    private val dedup = ScreenshotDedup()
    private var registered = false
    private var scan: Job? = null
    private var since = 0L

    fun enable(enabled: Boolean) {
        val want = enabled && context.checkSelfPermission(imagePermission) == PackageManager.PERMISSION_GRANTED
        if (registered == want) return
        if (want) {
            since = System.currentTimeMillis() / 1000
            registered = runCatching { resolver.registerContentObserver(Media.EXTERNAL_CONTENT_URI, true, this) }.isSuccess
        } else {
            registered = false
            scan?.cancel()
            runCatching { resolver.unregisterContentObserver(this) }
        }
    }

    override fun onChange(selfChange: Boolean, uri: Uri?) {
        scope.launch {
            if (!registered) return@launch
            scan?.cancel()
            scan = scope.launch(Dispatchers.IO) {
                delay(120)
                runCatching { query() }
            }
        }
    }

    private suspend fun query() {
        val now = System.currentTimeMillis() / 1000
        val modern = Build.VERSION.SDK_INT >= 29
        val columns = mutableListOf(Media._ID, Media.DATE_ADDED, Media.DISPLAY_NAME, Media.MIME_TYPE,
            if (modern) Media.RELATIVE_PATH else Media.DATA)
        if (modern) columns.add(Media.IS_PENDING)
        resolver.query(Media.EXTERNAL_CONTENT_URI, columns.toTypedArray(), "date_added >= ?",
            arrayOf(maxOf(since, now - 10).toString()), "date_added ASC")?.use { c ->
            while (c.moveToNext()) {
                if (!isScreenshot(c.getString(4).orEmpty() + "/" + c.getString(2), now - c.getLong(1),
                        modern && c.getInt(5) != 0)) continue
                val uri = ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, c.getLong(0))
                if (dedup.seen(uri.toString(), now)) continue
                val image = ClipboardSyncHelper.decodeAndCompressImageUri(context, uri, c.getString(3).orEmpty()) ?: continue
                withContext(Dispatchers.Main) {
                    if (registered && dedup.accept(uri.toString(), image.sha256, now)) send(image)
                }
            }
        }
    }
}
