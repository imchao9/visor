package com.visor.app.ui.components

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.provider.OpenableColumns
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.visor.app.ui.theme.VisorColors
import java.io.ByteArrayOutputStream
import java.util.UUID
import kotlin.math.max
import kotlin.math.roundToInt

const val MAX_IMAGE_ATTACHMENTS = 6
private const val MAX_RAW_IMAGE_BYTES = 15 * 1024 * 1024
private const val MAX_IMAGE_EDGE_PX = 1920

data class PendingImageAttachment(
    val localId: String = UUID.randomUUID().toString(),
    val name: String,
    val mimeType: String,
    val bytes: ByteArray,
    val previewBitmap: Bitmap?,
    val status: String = "uploading", // uploading | ready | error
    val attachmentId: String = "",
    val error: String = "",
    val sizeBytes: Long = bytes.size.toLong()
) {
    // Keep the thumbnail and server ID, not a second full-size copy in every project.
    fun uploaded(id: String) = if (id.isNotBlank()) {
        copy(status = "ready", attachmentId = id, error = "", bytes = byteArrayOf())
    } else copy(status = "error", error = "图片上传未确认，请重试")
}

data class PreparedImagePayload(
    val name: String,
    val mimeType: String,
    val bytes: ByteArray,
    val previewBitmap: Bitmap?
)

object ImageAttachmentHelper {
    private val allowedMimes = setOf("image/png", "image/jpeg", "image/jpg", "image/webp", "image/gif")

    fun prepareFromUri(context: Context, uri: Uri): Result<PreparedImagePayload> {
        return runCatching {
            val resolver = context.contentResolver
            val rawMime = resolver.getType(uri)?.lowercase().orEmpty()
            val displayName = queryDisplayName(context, uri).ifBlank { "photo_${System.currentTimeMillis()}.jpg" }
            val extOk = displayName.lowercase().let {
                it.endsWith(".png") || it.endsWith(".jpg") || it.endsWith(".jpeg") || it.endsWith(".webp") || it.endsWith(".gif")
            }
            if (rawMime.isNotBlank() && rawMime !in allowedMimes && !extOk) {
                throw IllegalArgumentException("仅支持 PNG / JPG / WebP / GIF 图片格式")
            }
            val rawBytes = resolver.openInputStream(uri)?.use { it.readBytes() }
                ?: throw IllegalArgumentException("无法读取所选图片")
            if (rawBytes.isEmpty()) throw IllegalArgumentException("图片文件为空")
            if (rawBytes.size > MAX_RAW_IMAGE_BYTES) {
                throw IllegalArgumentException("图片「$displayName」超过 15MB 限制")
            }
            val decoded = BitmapFactory.decodeByteArray(rawBytes, 0, rawBytes.size)
                ?: throw IllegalArgumentException("无法解析图片「$displayName」，请选择有效图片")

            val (outBytes, outMime, outName) = compressIfNeeded(rawBytes, decoded, rawMime, displayName)
            val thumb = makeThumb(decoded, 240)
            if (thumb !== decoded) decoded.recycle()
            PreparedImagePayload(
                name = outName,
                mimeType = outMime,
                bytes = outBytes,
                previewBitmap = thumb
            )
        }
    }

    fun prepareFromBitmap(bitmap: Bitmap, namePrefix: String = "remote_screen"): Result<PreparedImagePayload> {
        return runCatching {
            val scaled = scaleDownIfNeeded(bitmap, MAX_IMAGE_EDGE_PX)
            val baos = ByteArrayOutputStream()
            scaled.compress(Bitmap.CompressFormat.JPEG, 86, baos)
            val bytes = baos.toByteArray()
            val thumb = makeThumb(scaled, 240)
            if (scaled !== bitmap && scaled !== thumb) scaled.recycle()
            PreparedImagePayload(
                name = "${namePrefix}_${System.currentTimeMillis()}.jpg",
                mimeType = "image/jpeg",
                bytes = bytes,
                previewBitmap = thumb
            )
        }
    }

    private fun compressIfNeeded(
        rawBytes: ByteArray,
        decoded: Bitmap,
        rawMime: String,
        origName: String
    ): Triple<ByteArray, String, String> {
        val maxSide = max(decoded.width, decoded.height)
        if (rawMime == "image/gif" && rawBytes.size <= 8 * 1024 * 1024) {
            return Triple(rawBytes, "image/gif", origName)
        }
        if (maxSide <= MAX_IMAGE_EDGE_PX && rawBytes.size <= 1_500_000) {
            val effMime = when (rawMime) {
                "image/png", "image/jpeg", "image/webp" -> rawMime
                "image/jpg" -> "image/jpeg"
                else -> "image/jpeg"
            }
            return Triple(rawBytes, effMime, origName)
        }
        val scaled = scaleDownIfNeeded(decoded, MAX_IMAGE_EDGE_PX)
        val baos = ByteArrayOutputStream()
        scaled.compress(Bitmap.CompressFormat.JPEG, 84, baos)
        if (scaled !== decoded) scaled.recycle()
        val base = origName.substringBeforeLast('.', origName)
        return Triple(baos.toByteArray(), "image/jpeg", "$base.jpg")
    }

    private fun scaleDownIfNeeded(src: Bitmap, maxEdge: Int): Bitmap {
        val w = src.width
        val h = src.height
        val longest = max(w, h)
        if (longest <= maxEdge || longest <= 0) return src
        val ratio = maxEdge.toFloat() / longest.toFloat()
        val nw = max(1, (w * ratio).roundToInt())
        val nh = max(1, (h * ratio).roundToInt())
        return Bitmap.createScaledBitmap(src, nw, nh, true)
    }

    private fun makeThumb(src: Bitmap, maxEdge: Int): Bitmap = scaleDownIfNeeded(src, maxEdge)

    private fun queryDisplayName(context: Context, uri: Uri): String {
        return runCatching {
            context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.getString(0).orEmpty() else ""
            }.orEmpty()
        }.getOrDefault("")
    }

    fun formatBytes(bytes: Long): String = when {
        bytes < 1024L -> "${bytes}B"
        bytes < 1024L * 1024L -> "${bytes / 1024L}KB"
        else -> String.format("%.1fMB", bytes / (1024.0 * 1024.0))
    }
}

/**
 * Shared IM-style Image Attachment Tray reused across DispatchScreen, ThreadScreen,
 * and RemoteControlScreen's right-side Antigravity drawer.
 */
@Composable
fun ImageAttachmentTray(
    items: List<PendingImageAttachment>,
    errorText: String = "",
    darkGlass: Boolean = false,
    onRemove: (localId: String) -> Unit,
    onRetry: (localId: String) -> Unit,
    onDismissError: () -> Unit = {},
    modifier: Modifier = Modifier
) {
    if (items.isEmpty() && errorText.isBlank()) return

    Column(
        modifier = modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(6.dp)
    ) {
        if (errorText.isNotBlank()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(10.dp))
                    .background(if (darkGlass) Color(0x44DC2626) else VisorColors.CoralSoft)
                    .padding(horizontal = 10.dp, vertical = 6.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                Text(
                    text = errorText,
                    fontSize = 11.5.sp,
                    color = if (darkGlass) Color(0xFFFCA5A5) else VisorColors.Coral,
                    modifier = Modifier.weight(1f),
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis
                )
                Icon(
                    imageVector = Icons.Default.Close,
                    contentDescription = "关闭提示",
                    tint = if (darkGlass) Color(0xFFFCA5A5) else VisorColors.Coral,
                    modifier = Modifier
                        .size(15.dp)
                        .clickable(onClick = onDismissError)
                )
            }
        }

        if (items.isNotEmpty()) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                items.forEach { item ->
                    val borderColor = when {
                        item.status == "error" -> VisorColors.Coral
                        darkGlass -> Color.White.copy(alpha = 0.2f)
                        else -> VisorColors.CardBorder
                    }
                    Box(
                        modifier = Modifier
                            .size(64.dp)
                            .clip(RoundedCornerShape(12.dp))
                            .border(1.dp, borderColor, RoundedCornerShape(12.dp))
                            .background(if (darkGlass) Color(0xFF262A34) else VisorColors.SurfaceMuted)
                    ) {
                        if (item.previewBitmap != null) {
                            Image(
                                bitmap = item.previewBitmap.asImageBitmap(),
                                contentDescription = item.name,
                                contentScale = ContentScale.Crop,
                                modifier = Modifier.fillMaxSize()
                            )
                        }
                        when (item.status) {
                            "uploading" -> {
                                Box(
                                    modifier = Modifier
                                        .fillMaxSize()
                                        .background(Color.Black.copy(alpha = 0.45f)),
                                    contentAlignment = Alignment.Center
                                ) {
                                    CircularProgressIndicator(
                                        modifier = Modifier.size(20.dp),
                                        strokeWidth = 2.dp,
                                        color = Color.White
                                    )
                                }
                            }
                            "error" -> {
                                Box(
                                    modifier = Modifier
                                        .fillMaxSize()
                                        .background(Color(0xCCDC2626))
                                        .clickable { onRetry(item.localId) },
                                    contentAlignment = Alignment.Center
                                ) {
                                    Column(horizontalAlignment = Alignment.CenterHorizontally) {
                                        Icon(
                                            imageVector = Icons.Default.Refresh,
                                            contentDescription = "重试",
                                            tint = Color.White,
                                            modifier = Modifier.size(16.dp)
                                        )
                                        Text("重试", color = Color.White, fontSize = 10.sp, fontWeight = FontWeight.SemiBold)
                                    }
                                }
                            }
                            else -> {
                                Box(
                                    modifier = Modifier
                                        .align(Alignment.BottomCenter)
                                        .fillMaxWidth()
                                        .background(Color.Black.copy(alpha = 0.56f))
                                        .padding(horizontal = 3.dp, vertical = 1.dp),
                                    contentAlignment = Alignment.Center
                                ) {
                                    Text(
                                        text = ImageAttachmentHelper.formatBytes(item.sizeBytes),
                                        color = Color.White,
                                        fontSize = 9.sp,
                                        maxLines = 1
                                    )
                                }
                            }
                        }

                        // Top-right delete button
                        Box(
                            modifier = Modifier
                                .align(Alignment.TopEnd)
                                .padding(3.dp)
                                .size(18.dp)
                                .clip(CircleShape)
                                .background(Color.Black.copy(alpha = 0.72f))
                                .clickable { onRemove(item.localId) },
                            contentAlignment = Alignment.Center
                        ) {
                            Icon(
                                imageVector = Icons.Default.Close,
                                contentDescription = "移除图片",
                                tint = Color.White,
                                modifier = Modifier.size(12.dp)
                            )
                        }
                    }
                }
            }
        }
    }
}
