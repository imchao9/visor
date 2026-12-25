package com.visor.app.data

import com.google.gson.Gson
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException
import java.security.MessageDigest

data class CachedResult<T>(
    val data: T,
    val fromCache: Boolean = false
)

/**
 * Repository contract for reading attachment metadata, paginated UTF-8 text content,
 * and cached binary streams (images, PDFs, downloads) with offline disk cache fallback.
 */
interface AttachmentRepository {
    suspend fun resolveWorkspaceAttachment(
        path: String,
        taskId: String = "",
        subTaskId: String = "",
        nodeId: String = ""
    ): Result<AttachmentDto>

    suspend fun getMeta(target: AttachmentPreviewTarget): Result<CachedResult<AttachmentMetaDto>>

    suspend fun getTextContent(
        target: AttachmentPreviewTarget,
        offset: Long = 0L,
        limit: Long = 256L * 1024L
    ): Result<CachedResult<AttachmentTextContentDto>>

    suspend fun getOrDownloadBinaryFile(
        target: AttachmentPreviewTarget,
        meta: AttachmentMetaDto?,
        downloadMode: Boolean = false,
        onProgress: (Int) -> Unit = {}
    ): Result<CachedResult<File>>
}

class RemoteAttachmentRepository(
    private val api: VisorApi,
    private val cacheRootDir: File,
    private val maxCacheBytes: Long = 64L * 1024L * 1024L
) : AttachmentRepository {

    private val gson = Gson()

    override suspend fun resolveWorkspaceAttachment(
        path: String,
        taskId: String,
        subTaskId: String,
        nodeId: String
    ): Result<AttachmentDto> {
        val clean = path.trim()
        if (clean.isEmpty()) {
            return Result.failure(IllegalArgumentException("文件路径不能为空"))
        }
        return api.openWorkspaceAttachment(clean, taskId, subTaskId, nodeId)
    }

    override suspend fun getMeta(target: AttachmentPreviewTarget): Result<CachedResult<AttachmentMetaDto>> =
        withContext(Dispatchers.IO) {
            val cacheKey = buildCacheKey(target)
            val metaFile = File(cacheRootDir, "$cacheKey.meta.json")

            if (target.attachmentId.isNotBlank()) {
                val remote = api.getAttachmentMeta(target.attachmentId, target.taskId, target.subTaskId)
                if (remote.isSuccess) {
                    val dto = remote.getOrThrow()
                    writeJsonSafely(metaFile, dto)
                    return@withContext Result.success(CachedResult(dto, fromCache = false))
                }
                // Offline fallback to cached metadata if previously fetched
                readJsonSafely(metaFile, AttachmentMetaDto::class.java)?.let { cached ->
                    return@withContext Result.success(CachedResult(cached, fromCache = true))
                }
                return@withContext Result.failure(remote.exceptionOrNull() ?: IOException("读取附件信息失败"))
            }

            // Legacy artifact without attachment_id: synthesize metadata from target + cache if present
            readJsonSafely(metaFile, AttachmentMetaDto::class.java)?.let { cached ->
                return@withContext Result.success(CachedResult(cached, fromCache = true))
            }
            val inferredKind = target.previewKind.ifBlank { inferPreviewKindLocal(target.name, target.mimeType) }
            val inferred = AttachmentMetaDto(
                id = target.attachmentId,
                name = target.name.ifBlank { target.url.substringAfterLast('/').substringBefore('?').ifBlank { "attachment" } },
                mimeType = target.mimeType.ifBlank { inferMimeLocal(target.name, inferredKind) },
                sizeBytes = target.sizeBytes,
                previewKind = inferredKind,
                language = inferLanguageLocal(target.name),
                isText = inferredKind in setOf("markdown", "code", "text"),
                isPreviewable = inferredKind != "binary",
                url = target.url,
                contentUrl = target.url
            )
            Result.success(CachedResult(inferred, fromCache = false))
        }

    override suspend fun getTextContent(
        target: AttachmentPreviewTarget,
        offset: Long,
        limit: Long
    ): Result<CachedResult<AttachmentTextContentDto>> = withContext(Dispatchers.IO) {
        val cacheKey = buildCacheKey(target)
        val pageCacheFile = File(cacheRootDir, "${cacheKey}_text_${offset}_${limit}.json")

        if (target.attachmentId.isNotBlank()) {
            val remote = api.getAttachmentTextContent(
                attachmentId = target.attachmentId,
                offset = offset,
                limit = limit,
                taskId = target.taskId,
                subTaskId = target.subTaskId
            )
            if (remote.isSuccess) {
                val dto = remote.getOrThrow()
                writeJsonSafely(pageCacheFile, dto)
                trimCacheIfNeeded()
                return@withContext Result.success(CachedResult(dto, fromCache = false))
            }
            readJsonSafely(pageCacheFile, AttachmentTextContentDto::class.java)?.let { cached ->
                return@withContext Result.success(CachedResult(cached, fromCache = true))
            }
            return@withContext Result.failure(remote.exceptionOrNull() ?: IOException("加载文本内容失败"))
        }

        // Legacy URL fallback (only offset == 0)
        if (offset > 0) {
            return@withContext Result.success(
                CachedResult(
                    AttachmentTextContentDto(
                        name = target.name,
                        mimeType = target.mimeType,
                        offset = offset,
                        limit = limit,
                        hasMore = false,
                        content = ""
                    ),
                    fromCache = false
                )
            )
        }
        val rawRes = api.fetchRawText(target.url, maxBytes = limit)
        if (rawRes.isSuccess) {
            val (text, truncated) = rawRes.getOrThrow()
            val kind = target.previewKind.ifBlank { inferPreviewKindLocal(target.name, target.mimeType) }
            val dto = AttachmentTextContentDto(
                name = target.name,
                mimeType = target.mimeType.ifBlank { inferMimeLocal(target.name, kind) },
                previewKind = kind,
                language = inferLanguageLocal(target.name),
                sizeBytes = text.toByteArray(Charsets.UTF_8).size.toLong(),
                offset = 0,
                limit = limit,
                returnedBytes = text.toByteArray(Charsets.UTF_8).size.toLong(),
                truncated = truncated,
                hasMore = false,
                nextOffset = text.toByteArray(Charsets.UTF_8).size.toLong(),
                content = text
            )
            writeJsonSafely(pageCacheFile, dto)
            trimCacheIfNeeded()
            return@withContext Result.success(CachedResult(dto, fromCache = false))
        }
        readJsonSafely(pageCacheFile, AttachmentTextContentDto::class.java)?.let { cached ->
            return@withContext Result.success(CachedResult(cached, fromCache = true))
        }
        Result.failure(rawRes.exceptionOrNull() ?: IOException("加载附件内容失败"))
    }

    override suspend fun getOrDownloadBinaryFile(
        target: AttachmentPreviewTarget,
        meta: AttachmentMetaDto?,
        downloadMode: Boolean,
        onProgress: (Int) -> Unit
    ): Result<CachedResult<File>> = withContext(Dispatchers.IO) {
        cacheRootDir.mkdirs()
        val cacheKey = buildCacheKey(target)
        val safeName = sanitizeLocalFileName(meta?.name?.ifBlank { target.name } ?: target.name)
        val cachedFile = File(cacheRootDir, "${cacheKey}_$safeName")
        val stampFile = File(cacheRootDir, "$cacheKey.stamp")

        val expectedStamp = buildStamp(meta)
        if (cachedFile.exists() && cachedFile.length() > 0L) {
            val storedStamp = runCatching { stampFile.readText().trim() }.getOrDefault("")
            val sizeMatch = meta == null || meta.sizeBytes <= 0L || cachedFile.length() == meta.sizeBytes
            if ((expectedStamp.isNotBlank() && storedStamp == expectedStamp) || (expectedStamp.isBlank() && sizeMatch)) {
                cachedFile.setLastModified(System.currentTimeMillis())
                onProgress(100)
                return@withContext Result.success(CachedResult(cachedFile, fromCache = true))
            }
        }

        val dlRes = api.downloadAttachmentToFile(
            attachmentId = target.attachmentId,
            fallbackUrl = target.url.ifBlank { meta?.url.orEmpty() },
            destFile = cachedFile,
            download = downloadMode,
            onProgress = onProgress
        )
        if (dlRes.isSuccess) {
            if (expectedStamp.isNotBlank()) {
                runCatching { stampFile.writeText(expectedStamp) }
            }
            trimCacheIfNeeded()
            return@withContext Result.success(CachedResult(dlRes.getOrThrow(), fromCache = false))
        }
        // Network failed: fall back to any existing cached copy so offline viewing still works!
        if (cachedFile.exists() && cachedFile.length() > 0L) {
            onProgress(100)
            return@withContext Result.success(CachedResult(cachedFile, fromCache = true))
        }
        Result.failure(dlRes.exceptionOrNull() ?: IOException("下载附件失败"))
    }

    private fun buildCacheKey(target: AttachmentPreviewTarget): String {
        val raw = target.attachmentId.takeIf { it.isNotBlank() }
            ?: target.url.takeIf { it.isNotBlank() }
            ?: "${target.taskId}:${target.subTaskId}:${target.workspacePath}:${target.name}"
        val digest = MessageDigest.getInstance("SHA-256").digest(raw.toByteArray(Charsets.UTF_8))
        return digest.take(12).joinToString("") { "%02x".format(it) }
    }

    private fun buildStamp(meta: AttachmentMetaDto?): String {
        if (meta == null) return ""
        return when {
            meta.sha256.isNotBlank() -> "sha:${meta.sha256}"
            meta.etag.isNotBlank() -> "etag:${meta.etag}:${meta.sizeBytes}"
            meta.sizeBytes > 0 -> "sz:${meta.sizeBytes}:${meta.createdAt}"
            else -> ""
        }
    }

    private fun sanitizeLocalFileName(raw: String): String {
        val base = raw.trim().substringAfterLast('/').substringAfterLast('\\')
        if (base.isBlank()) return "attachment.bin"
        val cleaned = base.map { ch ->
            if (ch.isLetterOrDigit() || ch == '.' || ch == '-' || ch == '_' || ch in '\u4e00'..'\u9fff') ch else '_'
        }.joinToString("").trim('.', '_')
        return cleaned.ifBlank { "attachment.bin" }.take(64)
    }

    private fun writeJsonSafely(file: File, value: Any) {
        runCatching {
            cacheRootDir.mkdirs()
            val tmp = File(cacheRootDir, "${file.name}.tmp")
            tmp.writeText(gson.toJson(value), Charsets.UTF_8)
            if (file.exists()) file.delete()
            if (!tmp.renameTo(file)) {
                tmp.copyTo(file, overwrite = true)
                tmp.delete()
            }
        }
    }

    private fun <T> readJsonSafely(file: File, clazz: Class<T>): T? {
        if (!file.exists()) return null
        return runCatching {
            file.setLastModified(System.currentTimeMillis())
            gson.fromJson(file.readText(Charsets.UTF_8), clazz)
        }.getOrNull()
    }

    private fun trimCacheIfNeeded() {
        runCatching {
            val files = cacheRootDir.listFiles()?.filter { it.isFile } ?: return
            var total = files.sumOf { it.length() }
            if (total <= maxCacheBytes) return
            val targetLimit = (maxCacheBytes * 3L) / 4L
            for (f in files.sortedBy { it.lastModified() }) {
                if (total <= targetLimit) break
                val len = f.length()
                if (f.delete()) {
                    total -= len
                }
            }
        }
    }

    companion object {
        fun inferPreviewKindLocal(name: String, mimeType: String): String {
            val lowerName = name.lowercase().substringBefore('?')
            val lowerMime = mimeType.lowercase().substringBefore(';').trim()
            val ext = lowerName.substringAfterLast('.', "")
            return when {
                ext in setOf("md", "markdown", "mdx") || lowerMime in setOf("text/markdown", "text/x-markdown") -> "markdown"
                ext == "pdf" || lowerMime == "application/pdf" -> "pdf"
                ext in setOf("png", "jpg", "jpeg", "webp", "gif", "bmp", "ico", "heic", "avif") || lowerMime.startsWith("image/") -> "image"
                ext in setOf(
                    "go", "kt", "kts", "java", "swift", "js", "mjs", "cjs", "jsx", "ts", "tsx",
                    "py", "rb", "rs", "c", "h", "cc", "cpp", "hpp", "cs", "php", "sh", "bash", "zsh",
                    "sql", "json", "jsonl", "yaml", "yml", "toml", "xml", "html", "htm", "css", "scss",
                    "vue", "svelte", "proto", "graphql", "gradle", "diff", "patch", "ini", "conf", "cfg", "properties", "env"
                ) -> "code"
                lowerName in setOf("dockerfile", "makefile", "gemfile", "podfile", "jenkinsfile") -> "code"
                ext in setOf("txt", "text", "log", "out", "err", "csv", "tsv", "rst", "adoc") ||
                    lowerMime.startsWith("text/") ||
                    lowerMime in setOf("application/json", "application/xml", "application/yaml", "application/x-yaml", "application/javascript") -> "text"
                else -> "binary"
            }
        }

        fun inferLanguageLocal(name: String): String {
            val lowerName = name.lowercase().substringBefore('?')
            return when (lowerName.substringAfterLast('.', "")) {
                "md", "markdown", "mdx" -> "markdown"
                "go" -> "go"
                "kt", "kts" -> "kotlin"
                "java" -> "java"
                "swift" -> "swift"
                "js", "mjs", "cjs", "jsx" -> "javascript"
                "ts", "tsx" -> "typescript"
                "py" -> "python"
                "rb" -> "ruby"
                "rs" -> "rust"
                "c", "h" -> "c"
                "cc", "cpp", "hpp" -> "cpp"
                "cs" -> "csharp"
                "php" -> "php"
                "sh", "bash", "zsh" -> "bash"
                "sql" -> "sql"
                "json", "jsonl" -> "json"
                "yaml", "yml" -> "yaml"
                "toml" -> "toml"
                "xml", "html", "htm", "vue", "svelte" -> "html"
                "css", "scss" -> "css"
                "diff", "patch" -> "diff"
                "log" -> "log"
                else -> when (lowerName) {
                    "dockerfile" -> "dockerfile"
                    "makefile" -> "makefile"
                    else -> "text"
                }
            }
        }

        fun inferMimeLocal(name: String, previewKind: String): String = when (previewKind) {
            "markdown" -> "text/markdown; charset=utf-8"
            "pdf" -> "application/pdf"
            "image" -> when (name.lowercase().substringAfterLast('.', "")) {
                "png" -> "image/png"
                "webp" -> "image/webp"
                "gif" -> "image/gif"
                else -> "image/jpeg"
            }
            "code", "text" -> "text/plain; charset=utf-8"
            else -> "application/octet-stream"
        }
    }
}
