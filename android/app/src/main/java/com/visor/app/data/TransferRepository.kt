package com.visor.app.data

import android.content.ContentResolver
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.OpenableColumns
import com.google.gson.Gson
import com.google.gson.JsonObject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okio.BufferedSink
import java.io.File
import java.io.IOException
import java.io.InputStream
import java.net.Proxy
import java.net.URLConnection
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.TimeUnit

const val MAX_TRANSFER_BYTES = 200L * 1024 * 1024
const val LAN_PROBE_TIMEOUT_MS = 1800L
private const val BINARY = "application/octet-stream"

data class UploadOutcome(val item: TransferItemDto, val channel: String)
data class DownloadOutcome(val file: File, val channel: String)
data class SavedTransfer(val uri: Uri, val location: String)

internal fun transferId(id: String): String {
    require(id.matches(Regex("[a-zA-Z0-9_-]{1,128}"))) { "无效的传输编号" }
    return id
}

internal fun safeFilename(raw: String): String {
    val name = raw.substringAfterLast('/').substringAfterLast('\\')
        .replace(Regex("""[\p{Cntrl}:*?"<>|]"""), "_").trim(' ', '.').ifBlank { "file" }
    // Leave room for a 128-byte transfer ID and separator on Android filesystems.
    if (name.toByteArray().size <= 126) return name
    val extension = name.substringAfterLast('.', "").takeIf { it.length in 1..10 }?.let { ".$it" }.orEmpty()
    var stem = name.removeSuffix(extension).take(126)
    while ((stem + extension).toByteArray().size > 126) stem = stem.dropLast(1)
    return stem.trimEnd { it.isHighSurrogate() } + extension
}

internal fun transferMime(name: String, supplied: String?): String {
    val type = supplied?.toMediaTypeOrNull()
    if (type != null && type.subtype != "*" && type.toString() != BINARY) return "${type.type}/${type.subtype}"
    return when (name.substringAfterLast('.', "").lowercase()) {
        "heic" -> "image/heic"
        "webp" -> "image/webp"
        "mov" -> "video/quicktime"
        "mp4" -> "video/mp4"
        else -> URLConnection.guessContentTypeFromName(name.lowercase()) ?: BINARY
    }
}

internal fun transferCacheFile(cache: File, item: TransferItemDto) =
    File(cache, "transfers/${transferId(item.id)}_${safeFilename(item.filename)}")

internal fun transferDownloadEndpoint(server: String, id: String) =
    "${server.trimEnd('/')}/api/v1/transfers/${transferId(id)}/download"

internal fun lanCandidates(node: NodeDto): List<String> {
    val port = node.transferPort.takeIf { it > 0 } ?: 18914
    return node.lanAddrs.orEmpty().mapNotNull { address ->
        val addr = address.trim()
        val host = when {
            addr.startsWith("[") -> addr.substringAfter('[').substringBefore(']')
            addr.count { it == ':' } == 1 -> addr.substringBefore(':')
            else -> addr
        }
        runCatching { HttpUrl.Builder().scheme("http").host(host).port(port).build() }.getOrNull()
    }.distinct().sortedBy { ':' in it.host }.map { it.toString().trimEnd('/') }
}

internal class LanEndpointCache(private val clock: () -> Long = System::nanoTime) {
    private data class Hit(val base: String, val time: Long)
    private val hits = ConcurrentHashMap<String, Hit>()

    fun invalidate(nodeId: String) {
        hits.remove(nodeId)
    }

    fun select(node: NodeDto, ping: (String) -> Boolean): String? {
        if (node.lanToken.isBlank()) return null
        val candidates = lanCandidates(node)
        hits[node.id]?.let {
            if (it.base in candidates && clock() - it.time < TimeUnit.SECONDS.toNanos(30)) return it.base
        }
        for (base in candidates) {
            try {
                if (ping(base)) {
                    hits[node.id] = Hit(base, clock())
                    return base
                }
            } catch (_: IOException) { /* Try the next interface. */ }
        }
        return null
    }
}

internal fun uploadEndpoint(base: String, nodeId: String?, name: String, mime: String, batch: Int): HttpUrl {
    val url = base.toHttpUrl().newBuilder()
    if (nodeId == null) {
        url.addPathSegments("lan/transfer/upload")
    } else {
        url.addPathSegments("api/v1/transfers").addQueryParameter("node_id", nodeId)
            .addQueryParameter("direction", "phone_to_mac").addQueryParameter("source_device", "android")
    }
    return url.addQueryParameter("batch_count", batch.toString())
        .addQueryParameter("filename", name).addQueryParameter("mime_type", mime).build()
}

internal fun parseTransferItem(gson: Gson, json: String): TransferItemDto {
    val root = gson.fromJson(json, JsonObject::class.java)
    val item = gson.fromJson(root.get("item") ?: root, TransferItemDto::class.java)
    transferId(item.id)
    return item
}

internal fun copyTransfer(
    input: InputStream, total: Long, write: (ByteArray, Int, Int) -> Unit,
    progress: (Long, Long) -> Unit
) {
    require(total <= MAX_TRANSFER_BYTES) { "文件超过 200 MiB" }
    val buffer = ByteArray(64 * 1024)
    var sent = 0L
    while (true) {
        val count = input.read(buffer)
        if (count < 0) break
        sent += count
        require(sent <= MAX_TRANSFER_BYTES) { "文件超过 200 MiB" }
        if (total >= 0 && sent > total) throw IOException("文件长度不符")
        write(buffer, 0, count)
        progress(sent, total)
    }
    if (total >= 0 && sent != total) throw IOException("文件不完整")
}

internal class ContentUriStreamingRequestBody(
    private val contentResolver: ContentResolver,
    private val uri: Uri,
    private val mediaType: MediaType?,
    private val contentLength: Long,
    private val onProgress: (Long, Long) -> Unit
) : RequestBody() {
    override fun contentType() = mediaType
    override fun contentLength() = contentLength
    override fun isOneShot() = true
    override fun writeTo(sink: BufferedSink) {
        val source = contentResolver.openInputStream(uri) ?: throw IOException("无法打开文件")
        source.use { copyTransfer(it, contentLength, { b, off, len -> sink.write(b, off, len) }, onProgress) }
    }
}

class TransferRepository(private val context: Context, cloudClient: OkHttpClient = OkHttpClient()) {
    private val resolver get() = context.contentResolver
    private val gson = Gson()
    private val cloud = cloudClient.newBuilder().connectTimeout(10, TimeUnit.SECONDS)
        .readTimeout(120, TimeUnit.SECONDS).writeTimeout(120, TimeUnit.SECONDS)
        .followRedirects(false).build()
    private val direct = cloud.newBuilder().proxy(Proxy.NO_PROXY).build()
    private val probe = direct.newBuilder().callTimeout(LAN_PROBE_TIMEOUT_MS, TimeUnit.MILLISECONDS).build()
    private val endpoints = LanEndpointCache()
    private val channels by lazy { context.getSharedPreferences("transfer_channels", Context.MODE_PRIVATE) }

    private suspend fun probeLanBaseUrl(node: NodeDto): String? {
        val job = currentCoroutineContext()
        return endpoints.select(node) { base ->
            job.ensureActive()
            val request = Request.Builder().url("$base/lan/transfer/ping")
                .header("X-Visor-Token", node.transferCredential()).build()
            probe.newCall(request).execute().use { it.isSuccessful }
        }
    }

    private suspend fun <T> io(block: suspend () -> T): Result<T> = withContext(Dispatchers.IO) {
        try {
            Result.success(block())
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    private data class Metadata(val name: String, val size: Long, val mime: String)

    private fun metadata(uri: Uri): Metadata {
        var name: String? = null
        var size = -1L
        val columns = arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)
        runCatching {
            resolver.query(uri, columns, null, null, null)?.use { cursor ->
                if (cursor.moveToFirst()) {
                    cursor.getColumnIndex(columns[0]).takeIf { it >= 0 }?.let { name = cursor.getString(it) }
                    cursor.getColumnIndex(columns[1]).takeIf { it >= 0 && !cursor.isNull(it) }
                        ?.let { size = cursor.getLong(it).coerceAtLeast(-1L) }
                }
            }
        }
        val filename = safeFilename(name.orEmpty().ifBlank { uri.lastPathSegment.orEmpty() })
        return Metadata(filename, size, transferMime(filename, runCatching { resolver.getType(uri) }.getOrNull()))
    }

    // Called on IO while the receiving Activity still owns the temporary read grant.
    internal fun stageDrop(uri: Uri, directory: File): Uri {
        val (name, size) = metadata(uri)
        check(directory.mkdirs())
        val cached = File(directory, name)
        val source = resolver.openInputStream(uri) ?: throw IOException("无法打开分享文件")
        source.use { input ->
            cached.outputStream().use { output ->
                copyTransfer(input, size, output::write) { _, _ -> }
            }
        }
        return androidx.core.content.FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", cached)
    }

    suspend fun displayName(uri: Uri): String = withContext(Dispatchers.IO) { metadata(uri).name }

    suspend fun uploadUriToMac(
        uri: Uri, node: NodeDto, serverUrl: String, apiKey: String, batchCount: Int = 1,
        onProgress: (sentBytes: Long, totalBytes: Long) -> Unit = { _, _ -> }
    ): Result<UploadOutcome> = io {
        val (name, size, mime) = metadata(uri)
        require(size <= MAX_TRANSFER_BYTES) { "文件超过 200 MiB" }
        val job = currentCoroutineContext()
        val body = ContentUriStreamingRequestBody(resolver, uri, mime.toMediaTypeOrNull(), size) { n, total ->
            job.ensureActive()
            onProgress(n, total)
        }
        fun send(base: String, lan: Boolean): UploadOutcome {
            job.ensureActive()
            val request = Request.Builder().url(uploadEndpoint(base, if (lan) null else node.id, name, mime, batchCount))
                .apply {
                    if (lan) header("X-Visor-Token", node.transferCredential())
                    else header("Authorization", "Bearer $apiKey")
                }.post(body).build()
            return (if (lan) direct else cloud).newCall(request).execute().use { response ->
                if (!response.isSuccessful) throw HttpStatusException(response.code, "上传失败 HTTP ${response.code}")
                val item = parseTransferItem(gson, response.peekBody(256 * 1024L).string())
                UploadOutcome(item, if (lan) "LAN" else "CLOUD")
            }
        }
        probeLanBaseUrl(node)?.let { base ->
            try {
                return@io send(base, true)
            } catch (e: IOException) {
                endpoints.invalidate(node.id)
                if (apiKey.isBlank() || serverUrl.isBlank()) throw e
            }
        }
        require(apiKey.isNotBlank() && serverUrl.isNotBlank()) { "云端未配置" }
        send(serverUrl, false)
    }

    suspend fun downloadTransferToCache(
        item: TransferItemDto, node: NodeDto?, serverUrl: String, apiKey: String,
        onProgress: (receivedBytes: Long, totalBytes: Long) -> Unit = { _, _ -> }
    ): Result<DownloadOutcome> = io {
        val file = transferCacheFile(context.cacheDir, item)
        if (item.sizeBytes > 0 && file.isFile && file.length() == item.sizeBytes) {
            return@io DownloadOutcome(file, channels.getString(item.id, null) ?: "CACHE")
        }
        val directory = requireNotNull(file.parentFile)
        directory.mkdirs()
        val job = currentCoroutineContext()
        fun receive(url: String, lan: Boolean): DownloadOutcome {
            job.ensureActive()
            val request = Request.Builder().url(url).apply {
                if (lan) header("X-Visor-Token", requireNotNull(node).transferCredential())
                else header("Authorization", "Bearer $apiKey")
            }.build()
            val part = File.createTempFile("transfer-", ".part", directory)
            try {
                (if (lan) direct else cloud).newCall(request).execute().use { response ->
                    if (!response.isSuccessful) throw IOException("下载失败 HTTP ${response.code}")
                    val body = response.body ?: throw IOException("没有文件内容")
                    val total = item.sizeBytes.takeIf { it > 0 } ?: body.contentLength()
                    part.outputStream().use { out ->
                        copyTransfer(body.byteStream(), total, out::write) { n, length ->
                            job.ensureActive()
                            onProgress(n, length)
                        }
                    }
                }
                job.ensureActive()
                if (!part.renameTo(file)) throw IOException("无法保存缓存")
                val channel = if (lan) "LAN" else "CLOUD"
                channels.edit().putString(item.id, channel).apply()
                return DownloadOutcome(file, channel)
            } finally {
                part.delete()
            }
        }
        if (node != null && item.lanPath.isNotBlank() && (item.nodeId.isBlank() || node.id == item.nodeId)) {
            probeLanBaseUrl(node)?.let { base ->
                try {
                    return@io receive("$base/${item.lanPath.trimStart('/')}", true)
                } catch (e: IOException) {
                    endpoints.invalidate(node.id)
                    if (!item.cloudReady) throw e
                }
            }
        }
        require(item.cloudReady && apiKey.isNotBlank()) { "请连接 Mac 所在局域网" }
        val url = if (item.downloadUrl.isBlank()) transferDownloadEndpoint(serverUrl, item.id)
            else "${serverUrl.trimEnd('/')}/${item.downloadUrl.trimStart('/')}"
        receive(url, false)
    }

    // file_paths.xml exposes attachments/, while the canonical cache stays in transfers/.
    suspend fun shareableFile(file: File): File = withContext(Dispatchers.IO) {
        val directory = File(context.cacheDir, "attachments/transfers").apply { mkdirs() }
        val dest = File(directory, file.name)
        val temp = File.createTempFile("share-", ".part", directory)
        try {
            check(temp.delete())
            try {
                java.nio.file.Files.createLink(temp.toPath(), file.toPath())
            } catch (_: IOException) {
                file.copyTo(temp)
            }
            check(temp.renameTo(dest))
            dest
        } finally {
            temp.delete()
        }
    }

    suspend fun saveFileToMediaStore(file: File, filename: String, mimeType: String): Result<SavedTransfer> = io {
        val name = safeFilename(filename)
        val mime = transferMime(name, mimeType)
        val image = mime.startsWith("image/")
        val video = mime.startsWith("video/")
        val modern = Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q
        val canWriteLegacyMedia = context.checkSelfPermission(android.Manifest.permission.WRITE_EXTERNAL_STORAGE) ==
            android.content.pm.PackageManager.PERMISSION_GRANTED
        if (!modern && ((!image && !video) || !canWriteLegacyMedia)) {
            val dir = requireNotNull(context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS))
            val dest = File.createTempFile("Visor-", "-$name", dir)
            try {
                file.copyTo(dest, overwrite = true)
                return@io SavedTransfer(Uri.fromFile(dest), "应用下载目录")
            } catch (e: Exception) {
                dest.delete()
                throw e
            }
        }
        val collection = when {
            image -> MediaStore.Images.Media.EXTERNAL_CONTENT_URI
            video -> MediaStore.Video.Media.EXTERNAL_CONTENT_URI
            else -> MediaStore.Downloads.EXTERNAL_CONTENT_URI
        }
        val directory = when {
            image -> Environment.DIRECTORY_PICTURES
            video -> Environment.DIRECTORY_MOVIES
            else -> Environment.DIRECTORY_DOWNLOADS
        }
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, name)
            put(MediaStore.MediaColumns.MIME_TYPE, mime)
            if (modern) {
                put(MediaStore.MediaColumns.RELATIVE_PATH, "$directory/Visor")
                put(MediaStore.MediaColumns.IS_PENDING, 1)
            }
        }
        val uri = resolver.insert(collection, values) ?: throw IOException("无法创建文件")
        try {
            val output = resolver.openOutputStream(uri) ?: throw IOException("无法写入文件")
            output.use { out -> file.inputStream().use { it.copyTo(out, 64 * 1024) } }
            if (modern) {
                values.clear()
                values.put(MediaStore.MediaColumns.IS_PENDING, 0)
                check(resolver.update(uri, values, null, null) > 0)
            }
            SavedTransfer(uri, if (image || video) "手机相册 · Visor" else "下载目录 · Visor")
        } catch (e: Exception) {
            runCatching { resolver.delete(uri, null, null) }
            throw e
        }
    }
}

private fun NodeDto.transferCredential(): String =
    if (lanToken.length == 64) com.visor.app.v2.engine.SecureWire.key(lanToken, "transfer", byteArrayOf())
        .joinToString("") { "%02x".format(it) }
    else lanToken
