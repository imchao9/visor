package com.visor.app.data

import android.Manifest
import android.content.ContentResolver
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.provider.MediaStore
import android.provider.MediaStore.Images.Media
import android.util.Size
import androidx.compose.runtime.Immutable
import androidx.core.content.ContextCompat
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlin.math.min

const val RECENT_SCREENSHOT_BADGE_WINDOW_SEC = 300L
const val PORTAL_RECENT_PHOTO_WINDOW_SEC = 600L

@Immutable
data class RecentMediaItem(
    val id: Long,
    val uriString: String,
    val displayName: String,
    val relativePath: String,
    val mimeType: String,
    val dateAddedSec: Long,
    val isScreenshot: Boolean
)

internal data class RecentMediaCandidate(
    val id: Long,
    val uriString: String,
    val displayName: String,
    val relativePath: String,
    val mimeType: String,
    val dateAddedSec: Long,
    val isPending: Boolean = false,
    val isTrashed: Boolean = false
)

internal fun isVisorSavedMedia(relativePath: String, displayName: String): Boolean {
    val fullPath = "$relativePath/$displayName"
    return fullPath.contains("Pictures/Visor/", ignoreCase = true)
}

internal fun isRecentScreenshotPath(relativePath: String, displayName: String): Boolean {
    if (isVisorSavedMedia(relativePath, displayName)) return false
    val combined = "$relativePath/$displayName"
    return combined.contains("screenshot", ignoreCase = true) || combined.contains("截屏")
}

internal fun shouldIncludeRecentMedia(
    relativePath: String,
    displayName: String,
    isPending: Boolean,
    isTrashed: Boolean
): Boolean {
    if (isPending || isTrashed) return false
    if (isVisorSavedMedia(relativePath, displayName)) return false
    return true
}

internal fun selectRecentMedia(
    candidates: List<RecentMediaCandidate>,
    nowSec: Long,
    limit: Int = 10,
    maxAgeSec: Long? = null
): List<RecentMediaItem> {
    if (limit <= 0) return emptyList()
    return candidates
        .asSequence()
        .filter { shouldIncludeRecentMedia(it.relativePath, it.displayName, it.isPending, it.isTrashed) }
        .filter { item ->
            if (maxAgeSec == null) true
            else (nowSec - item.dateAddedSec) in 0L..maxAgeSec
        }
        .sortedWith(compareByDescending<RecentMediaCandidate> { it.dateAddedSec }.thenByDescending { it.id })
        .take(limit)
        .map {
            RecentMediaItem(
                id = it.id,
                uriString = it.uriString,
                displayName = it.displayName,
                relativePath = it.relativePath,
                mimeType = it.mimeType,
                dateAddedSec = it.dateAddedSec,
                isScreenshot = isRecentScreenshotPath(it.relativePath, it.displayName)
            )
        }
        .toList()
}

fun isScreenshotBadgeEligible(
    item: RecentMediaItem,
    nowSec: Long,
    windowSec: Long = RECENT_SCREENSHOT_BADGE_WINDOW_SEC
): Boolean = item.isScreenshot && (nowSec - item.dateAddedSec) in 0L..windowSec

fun isPortalQuickPhotoEligible(
    item: RecentMediaItem,
    nowSec: Long,
    windowSec: Long = PORTAL_RECENT_PHOTO_WINDOW_SEC
): Boolean = (nowSec - item.dateAddedSec) in 0L..windowSec

internal fun computeThumbnailSampleSize(width: Int, height: Int, targetPx: Int): Int {
    if (width <= 0 || height <= 0 || targetPx <= 0) return 1
    var sample = 1
    val minEdge = min(width, height)
    while (minEdge / (sample * 2) >= targetPx) {
        sample *= 2
    }
    return sample
}

enum class ImageAccessLevel {
    NONE,
    PARTIAL,
    FULL
}

internal fun resolveImageAccessLevel(
    sdkInt: Int,
    fullImagesGranted: Boolean,
    visualUserSelectedGranted: Boolean
): ImageAccessLevel = when {
    fullImagesGranted -> ImageAccessLevel.FULL
    sdkInt >= 34 && visualUserSelectedGranted -> ImageAccessLevel.PARTIAL
    else -> ImageAccessLevel.NONE
}

fun getImageAccessLevel(context: Context): ImageAccessLevel {
    val fullGranted = ContextCompat.checkSelfPermission(context, imagePermission) == PackageManager.PERMISSION_GRANTED
    val partialGranted = Build.VERSION.SDK_INT >= 34 &&
        ContextCompat.checkSelfPermission(
            context,
            Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED
        ) == PackageManager.PERMISSION_GRANTED
    return resolveImageAccessLevel(
        sdkInt = Build.VERSION.SDK_INT,
        fullImagesGranted = fullGranted,
        visualUserSelectedGranted = partialGranted
    )
}

fun hasFullImageReadPermission(context: Context): Boolean =
    getImageAccessLevel(context) == ImageAccessLevel.FULL

fun hasAnyImageReadPermission(context: Context): Boolean =
    getImageAccessLevel(context) != ImageAccessLevel.NONE

fun hasImageReadPermission(context: Context): Boolean =
    hasAnyImageReadPermission(context)

suspend fun queryRecentImages(
    context: Context,
    limit: Int = 10,
    maxAgeSec: Long? = null
): List<RecentMediaItem> = withContext(Dispatchers.IO) {
    if (!hasImageReadPermission(context) || limit <= 0) return@withContext emptyList()
    val nowSec = System.currentTimeMillis() / 1000L
    val modern = Build.VERSION.SDK_INT >= 29
    val api30 = Build.VERSION.SDK_INT >= 30
    val projection = mutableListOf(
        Media._ID,
        Media.DATE_ADDED,
        Media.DISPLAY_NAME,
        Media.MIME_TYPE,
        if (modern) Media.RELATIVE_PATH else @Suppress("DEPRECATION") Media.DATA
    ).apply {
        if (modern) add(Media.IS_PENDING)
        if (api30) add(MediaStore.MediaColumns.IS_TRASHED)
    }.toTypedArray()

    val selection = if (maxAgeSec != null) "${Media.DATE_ADDED} >= ?" else null
    val selectionArgs = if (maxAgeSec != null) arrayOf((nowSec - maxAgeSec).coerceAtLeast(0L).toString()) else null
    val scanLimit = (limit * 3).coerceAtLeast(24)
    val candidates = mutableListOf<RecentMediaCandidate>()

    val cursor = runCatching {
        if (api30) {
            val queryArgs = Bundle().apply {
                putStringArray(ContentResolver.QUERY_ARG_SORT_COLUMNS, arrayOf(Media.DATE_ADDED, Media._ID))
                putInt(ContentResolver.QUERY_ARG_SORT_DIRECTION, ContentResolver.QUERY_SORT_DIRECTION_DESCENDING)
                putInt(ContentResolver.QUERY_ARG_LIMIT, scanLimit)
                if (selection != null) {
                    putString(ContentResolver.QUERY_ARG_SQL_SELECTION, selection)
                    putStringArray(ContentResolver.QUERY_ARG_SQL_SELECTION_ARGS, selectionArgs)
                }
            }
            context.contentResolver.query(Media.EXTERNAL_CONTENT_URI, projection, queryArgs, null)
        } else {
            context.contentResolver.query(
                Media.EXTERNAL_CONTENT_URI,
                projection,
                selection,
                selectionArgs,
                "${Media.DATE_ADDED} DESC, ${Media._ID} DESC"
            )
        }
    }.getOrNull() ?: return@withContext emptyList()

    cursor.use { c ->
        while (c.moveToNext() && candidates.size < scanLimit) {
            val id = c.getLong(0)
            val dateAdded = c.getLong(1)
            val displayName = c.getString(2).orEmpty()
            val mimeType = c.getString(3).orEmpty().ifBlank { "image/jpeg" }
            val path = c.getString(4).orEmpty()
            val isPending = modern && c.getInt(5) != 0
            val isTrashed = api30 && c.getInt(6) != 0
            val uri = ContentUris.withAppendedId(Media.EXTERNAL_CONTENT_URI, id)
            candidates.add(
                RecentMediaCandidate(
                    id = id,
                    uriString = uri.toString(),
                    displayName = displayName,
                    relativePath = path,
                    mimeType = mimeType,
                    dateAddedSec = dateAdded,
                    isPending = isPending,
                    isTrashed = isTrashed
                )
            )
        }
    }

    selectRecentMedia(candidates = candidates, nowSec = nowSec, limit = limit, maxAgeSec = maxAgeSec)
}

suspend fun loadMediaThumbnail(
    context: Context,
    uri: Uri,
    targetPx: Int = 180
): Bitmap? = withContext(Dispatchers.IO) {
    if (Build.VERSION.SDK_INT >= 29) {
        val systemThumb = runCatching {
            context.contentResolver.loadThumbnail(uri, Size(targetPx, targetPx), null)
        }.getOrNull()
        if (systemThumb != null) return@withContext systemThumb
    }

    runCatching {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        context.contentResolver.openInputStream(uri)?.use { stream ->
            BitmapFactory.decodeStream(stream, null, bounds)
        }
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return@runCatching null
        val opts = BitmapFactory.Options().apply {
            inSampleSize = computeThumbnailSampleSize(bounds.outWidth, bounds.outHeight, targetPx)
            inPreferredConfig = Bitmap.Config.RGB_565
        }
        val decoded = context.contentResolver.openInputStream(uri)?.use { stream ->
            BitmapFactory.decodeStream(stream, null, opts)
        } ?: return@runCatching null
        val maxEdge = maxOf(decoded.width, decoded.height)
        if (maxEdge <= targetPx * 2) return@runCatching decoded
        val scale = (targetPx * 2f) / maxEdge.toFloat()
        val scaled = Bitmap.createScaledBitmap(
            decoded,
            (decoded.width * scale).toInt().coerceAtLeast(1),
            (decoded.height * scale).toInt().coerceAtLeast(1),
            true
        )
        if (scaled !== decoded) decoded.recycle()
        scaled
    }.getOrNull()
}
