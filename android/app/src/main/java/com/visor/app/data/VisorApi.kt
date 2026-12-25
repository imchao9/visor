package com.visor.app.data

import com.google.gson.Gson
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MultipartBody
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.asRequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.io.IOException
import java.net.InetSocketAddress
import java.net.Proxy
import java.net.URLEncoder
import java.util.concurrent.TimeUnit

internal class HttpStatusException(val code: Int, message: String) : IOException(message)

class VisorApi(
    private var baseUrl: String,
    private var apiKey: String = "",
    private var socks5Proxy: String = ""
) {
    private val gson = Gson()
    private val jsonType = "application/json; charset=utf-8".toMediaType()

    private var client: OkHttpClient = buildClient(socks5Proxy)

    private var activeWs: WebSocket? = null
    private var shouldReconnect = false
    private var lastStateCb: ((Boolean) -> Unit)? = null
    private var lastEventCb: ((WSEnvelope) -> Unit)? = null
    private val reconnectHandler by lazy { android.os.Handler(android.os.Looper.getMainLooper()) }
    private var reconnectDelayMs = 2000L
    private var wsConnectedNow = false

    private var llmClient: OkHttpClient = buildLlmClient(client)

    private fun buildLlmClient(base: OkHttpClient): OkHttpClient =
        base.newBuilder()
            .readTimeout(75, TimeUnit.SECONDS)
            .writeTimeout(30, TimeUnit.SECONDS)
            .build()

    private fun buildClient(proxySpec: String): OkHttpClient {
        val builder = OkHttpClient.Builder()
            .connectTimeout(8, TimeUnit.SECONDS)
            .readTimeout(20, TimeUnit.SECONDS)
            .writeTimeout(20, TimeUnit.SECONDS)
            .pingInterval(25, TimeUnit.SECONDS)
        val trimmed = proxySpec.trim()
        if (trimmed.contains(":")) {
            val parts = trimmed.split(":", limit = 2)
            val port = parts[1].toIntOrNull()
            if (parts[0].isNotBlank() && port != null && port in 1..65535) {
                builder.proxy(Proxy(Proxy.Type.SOCKS, InetSocketAddress(parts[0], port)))
            }
        }
        return builder.build()
    }

    fun updateConnection(url: String, key: String, socks5: String) {
        baseUrl = url.trim().trimEnd('/')
        apiKey = key.trim()
        if (socks5.trim() != socks5Proxy) {
            socks5Proxy = socks5.trim()
            client = buildClient(socks5Proxy)
            llmClient = buildLlmClient(client)
        }
    }

    fun currentBaseUrl(): String = baseUrl
    fun currentApiKey(): String = apiKey
    fun rawOkHttpClient(): OkHttpClient = client

    suspend fun listTransfers(nodeId: String = "", limit: Int = 30): Result<TransferListRespDto> =
        execute(getReq("/api/v1/transfers?node_id=${URLEncoder.encode(nodeId, "UTF-8")}&limit=$limit"),
            TransferListRespDto::class.java)

    suspend fun deleteTransfer(id: String): Result<Map<*, *>> =
        execute(deleteReq("/api/v1/transfers/${transferId(id)}"), Map::class.java)

    fun transferDownloadUrl(id: String): String = transferDownloadEndpoint(baseUrl, id)

    fun resolveArtifactUrl(path: String): String {
        if (path.isBlank()) return ""
        val full = if (path.startsWith("http://") || path.startsWith("https://")) path
        else "$baseUrl${if (path.startsWith("/")) path else "/$path"}"
        if (apiKey.isBlank()) return full
        val sep = if (full.contains("?")) "&" else "?"
        val encoded = URLEncoder.encode(apiKey, "UTF-8")
        return "$full${sep}token=$encoded"
    }

    private suspend fun <T> execute(request: Request, clazz: Class<T>): Result<T> =
        executeWithClient(client, request, clazz)

    private suspend fun <T> executeWithClient(
        httpClient: OkHttpClient,
        request: Request,
        clazz: Class<T>
    ): Result<T> =
        withContext(Dispatchers.IO) {
            try {
                httpClient.newCall(request).execute().use { resp ->
                    val bodyStr = resp.body?.string().orEmpty()
                    if (!resp.isSuccessful) {
                        val errMsg = runCatching {
                            gson.fromJson(bodyStr, Map::class.java)["error"]?.toString()
                        }.getOrNull()?.takeIf { it.isNotBlank() } ?: "HTTP ${resp.code}"
                        return@withContext Result.failure(HttpStatusException(resp.code, errMsg))
                    }
                    val parsed = gson.fromJson(bodyStr, clazz)
                        ?: return@withContext Result.failure(IOException("服务端返回空数据"))
                    Result.success(parsed)
                }
            } catch (e: Exception) {
                Result.failure(e)
            }
        }

    private fun Request.Builder.withAuth(): Request.Builder {
        if (apiKey.isNotBlank()) {
            header("Authorization", "Bearer $apiKey")
        }
        return this
    }

    private fun getReq(path: String): Request =
        Request.Builder().url("$baseUrl$path").withAuth().get().build()

    private fun postReq(path: String, payload: Any = emptyMap<String, Any>()): Request =
        Request.Builder()
            .url("$baseUrl$path")
            .withAuth()
            .post(gson.toJson(payload).toRequestBody(jsonType))
            .build()

    private fun patchReq(path: String, payload: Any): Request =
        Request.Builder()
            .url("$baseUrl$path")
            .withAuth()
            .patch(gson.toJson(payload).toRequestBody(jsonType))
            .build()

    private fun putReq(path: String, payload: Any): Request =
        Request.Builder()
            .url("$baseUrl$path")
            .withAuth()
            .put(gson.toJson(payload).toRequestBody(jsonType))
            .build()

    private fun deleteReq(path: String): Request =
        Request.Builder()
            .url("$baseUrl$path")
            .withAuth()
            .delete()
            .build()

    suspend fun health(): Result<HealthDto> =
        execute(getReq("/api/v1/health"), HealthDto::class.java)

    suspend fun listNodes(): Result<List<NodeDto>> =
        execute(getReq("/api/v1/nodes"), NodesResponse::class.java).map { it.nodes }

    suspend fun listTasks(kind: String = "all", status: String = "all"): Result<List<TaskDto>> =
        execute(getReq("/api/v1/tasks?kind=$kind&status=$status"), TasksResponse::class.java).map { it.tasks }

    suspend fun getProjectsOverview(): Result<ProjectOverviewResponse> =
        execute(getReq("/api/v1/projects/overview"), ProjectOverviewResponse::class.java)

    suspend fun getProjectDetail(key: String): Result<ProjectDetailResponse> {
        val enc = java.net.URLEncoder.encode(key, "UTF-8")
        return execute(getReq("/api/v1/projects/detail?key=$enc"), ProjectDetailResponse::class.java)
    }

    suspend fun getTask(taskId: String): Result<TaskDto> =
        execute(getReq("/api/v1/tasks/$taskId"), TaskDto::class.java)

    suspend fun createTask(req: CreateTaskRequest): Result<TaskDto> =
        execute(postReq("/api/v1/tasks", req), CreateTaskResponse::class.java).mapCatching {
            it.task?.takeIf { task -> task.id.isNotBlank() } ?: throw IOException("未确认创建任务，已保留输入")
        }

    suspend fun updateManualTaskStatus(taskId: String, status: String): Result<TaskDto> =
        execute(patchReq("/api/v1/tasks/$taskId", mapOf("status" to status)), TaskDto::class.java)

    suspend fun updateManualTaskContent(
        taskId: String,
        title: String,
        description: String
    ): Result<TaskDto> =
        execute(
            patchReq(
                "/api/v1/tasks/$taskId",
                mapOf("title" to title, "description" to description)
            ),
            TaskDto::class.java
        )

    suspend fun updateManualTaskProject(
        taskId: String,
        projectId: String = "",
        projectName: String = "",
        projectPath: String = "",
        clearProject: Boolean = false
    ): Result<TaskDto> {
        val body = if (clearProject) {
            mapOf("clear_project" to true)
        } else {
            mapOf(
                "project_id" to projectId,
                "project_name" to projectName,
                "project_path" to projectPath
            )
        }
        return execute(patchReq("/api/v1/tasks/$taskId", body), TaskDto::class.java)
    }

    suspend fun executeTodo(
        taskId: String,
        agentTool: String = "auto",
        executorType: String = "auto"
    ): Result<ExecuteTodoResponse> =
        execute(
            postReq(
                "/api/v1/tasks/$taskId/execute",
                mapOf("agent_tool" to agentTool, "executor_type" to executorType)
            ),
            ExecuteTodoResponse::class.java
        )

    suspend fun startProjectTodoRunner(
        projectKey: String,
        projectId: String = "",
        projectName: String = "",
        projectPath: String = "",
        agentTool: String = "auto"
    ): Result<ProjectTodoRunnerDto?> =
        execute(
            postReq(
                "/api/v1/projects/todo-runner/start",
                mapOf(
                    "project_key" to projectKey,
                    "project_id" to projectId,
                    "project_name" to projectName,
                    "project_path" to projectPath,
                    "agent_tool" to agentTool,
                    "auto_advance" to true,
                    "keep_watching" to true,
                    "stop_on_error" to true
                )
            ),
            ProjectTodoRunnerResponse::class.java
        ).map { it.runner }

    suspend fun stopProjectTodoRunner(
        projectKey: String,
        projectId: String = "",
        projectName: String = "",
        projectPath: String = "",
        cancelCurrent: Boolean = false
    ): Result<ProjectTodoRunnerDto?> =
        execute(
            postReq(
                "/api/v1/projects/todo-runner/stop",
                mapOf(
                    "project_key" to projectKey,
                    "project_id" to projectId,
                    "project_name" to projectName,
                    "project_path" to projectPath,
                    "cancel_current" to cancelCurrent
                )
            ),
            ProjectTodoRunnerResponse::class.java
        ).map { it.runner }

    suspend fun confirmTask(taskId: String): Result<TaskDto> =
        execute(postReq("/api/v1/tasks/$taskId/confirm"), CreateTaskResponse::class.java).mapCatching {
            it.task ?: throw IOException("empty task response")
        }

    suspend fun cancelTask(taskId: String): Result<TaskDto> =
        execute(postReq("/api/v1/tasks/$taskId/cancel"), TaskDto::class.java)

    suspend fun deleteTask(taskId: String): Result<Map<*, *>> =
        execute(deleteReq("/api/v1/tasks/$taskId"), Map::class.java)

    suspend fun cleanupStaleTasks(): Result<Map<*, *>> =
        execute(postReq("/api/v1/tasks/cleanup"), Map::class.java)

    suspend fun retrySubTask(
        subTaskId: String,
        agentTool: String = "",
        executorType: String = ""
    ): Result<Map<*, *>> {
        val body = buildMap<String, String> {
            if (agentTool.isNotBlank()) put("agent_tool", agentTool)
            if (executorType.isNotBlank()) put("executor_type", executorType)
        }
        val req = if (body.isEmpty()) postReq("/api/v1/subtasks/$subTaskId/retry")
        else postReq("/api/v1/subtasks/$subTaskId/retry", body)
        return execute(req, Map::class.java)
    }

    suspend fun reviewSubTask(subTaskId: String, action: String, comment: String = ""): Result<Map<*, *>> =
        execute(
            postReq("/api/v1/subtasks/$subTaskId/review", mapOf("action" to action, "comment" to comment)),
            Map::class.java
        )

    suspend fun listRuns(subTaskId: String): Result<List<RunDto>> =
        execute(getReq("/api/v1/subtasks/$subTaskId/runs"), RunsResponse::class.java).map { it.runs }

    suspend fun listMessages(nodeId: String, taskId: String = "", subTaskId: String = ""): Result<List<ThreadMessageDto>> {
        val qs = buildList {
            if (taskId.isNotBlank()) add("task_id=$taskId")
            if (subTaskId.isNotBlank()) add("subtask_id=$subTaskId")
        }.joinToString("&")
        val suffix = if (qs.isNotEmpty()) "?$qs" else ""
        return execute(getReq("/api/v1/nodes/$nodeId/messages$suffix"), MessagesResponse::class.java)
            .map { it.messages }
    }

    suspend fun uploadAttachment(bytes: ByteArray, fileName: String, mimeType: String): Result<AttachmentDto> {
        val body = MultipartBody.Builder()
            .setType(MultipartBody.FORM)
            .addFormDataPart(
                "file",
                fileName.ifBlank { "image.jpg" },
                bytes.toRequestBody(mimeType.ifBlank { "image/jpeg" }.toMediaType())
            )
            .build()
        val req = Request.Builder()
            .url("$baseUrl/api/v1/attachments")
            .withAuth()
            .post(body)
            .build()
        return execute(req, AttachmentDto::class.java)
    }

    suspend fun getAttachmentMeta(
        attachmentId: String,
        taskId: String = "",
        subTaskId: String = ""
    ): Result<AttachmentMetaDto> {
        val qs = buildList {
            if (taskId.isNotBlank()) add("task_id=${URLEncoder.encode(taskId, "UTF-8")}")
            if (subTaskId.isNotBlank()) add("subtask_id=${URLEncoder.encode(subTaskId, "UTF-8")}")
        }.joinToString("&")
        val suffix = if (qs.isNotEmpty()) "?$qs" else ""
        return execute(getReq("/api/v1/attachments/$attachmentId/meta$suffix"), AttachmentMetaDto::class.java)
    }

    suspend fun getAttachmentTextContent(
        attachmentId: String,
        offset: Long = 0L,
        limit: Long = 512L * 1024L,
        taskId: String = "",
        subTaskId: String = ""
    ): Result<AttachmentTextContentDto> {
        val qs = buildList {
            add("format=json")
            add("offset=${offset.coerceAtLeast(0L)}")
            add("limit=${limit.coerceAtLeast(1024L)}")
            if (taskId.isNotBlank()) add("task_id=${URLEncoder.encode(taskId, "UTF-8")}")
            if (subTaskId.isNotBlank()) add("subtask_id=${URLEncoder.encode(subTaskId, "UTF-8")}")
        }.joinToString("&")
        return execute(
            getReq("/api/v1/attachments/$attachmentId/content?$qs"),
            AttachmentTextContentDto::class.java
        )
    }

    suspend fun openWorkspaceAttachment(
        path: String,
        taskId: String = "",
        subTaskId: String = "",
        nodeId: String = ""
    ): Result<AttachmentDto> =
        execute(
            postReq(
                "/api/v1/attachments/workspace-open",
                buildMap<String, Any> {
                    put("path", path)
                    if (taskId.isNotBlank()) put("task_id", taskId)
                    if (subTaskId.isNotBlank()) put("subtask_id", subTaskId)
                    if (nodeId.isNotBlank()) put("node_id", nodeId)
                }
            ),
            AttachmentDto::class.java
        )

    fun resolveAttachmentContentUrl(attachmentId: String, fallbackUrl: String = "", download: Boolean = false): String {
        val rawPath = if (attachmentId.isNotBlank()) {
            val base = "/api/v1/attachments/$attachmentId/content"
            if (download) "$base?download=1" else base
        } else {
            fallbackUrl
        }
        return resolveArtifactUrl(rawPath)
    }

    suspend fun downloadAttachmentToFile(
        attachmentId: String,
        fallbackUrl: String,
        destFile: java.io.File,
        download: Boolean = false,
        onProgress: (Int) -> Unit = {}
    ): Result<java.io.File> = withContext(Dispatchers.IO) {
        val path = if (attachmentId.isNotBlank()) {
            val base = "/api/v1/attachments/$attachmentId/content"
            if (download) "$base?download=1" else base
        } else {
            fallbackUrl
        }
        if (path.isBlank()) {
            return@withContext Result.failure(IOException("附件地址为空"))
        }
        val tmpFile = java.io.File(destFile.parentFile, "${destFile.name}.part")
        val dlResult = downloadFile(path, tmpFile, onProgress)
        dlResult.mapCatching { downloaded ->
            if (destFile.exists()) destFile.delete()
            if (!downloaded.renameTo(destFile)) {
                downloaded.copyTo(destFile, overwrite = true)
                downloaded.delete()
            }
            destFile
        }.onFailure {
            runCatching { tmpFile.delete() }
        }
    }

    suspend fun fetchRawText(urlPath: String, maxBytes: Long = 512L * 1024L): Result<Pair<String, Boolean>> =
        withContext(Dispatchers.IO) {
            try {
                if (urlPath.isBlank()) return@withContext Result.failure(IOException("附件地址为空"))
                val fullUrl = if (urlPath.startsWith("http://") || urlPath.startsWith("https://")) urlPath
                else "$baseUrl${if (urlPath.startsWith("/")) urlPath else "/$urlPath"}"
                val req = Request.Builder().url(fullUrl).withAuth().get().build()
                client.newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) {
                        return@withContext Result.failure(IOException("读取附件失败 HTTP ${resp.code}"))
                    }
                    val body = resp.body ?: return@withContext Result.failure(IOException("附件内容为空"))
                    val limitInt = maxBytes.coerceIn(1024L, 2L * 1024L * 1024L).toInt()
                    val buf = java.io.ByteArrayOutputStream()
                    val chunk = ByteArray(16 * 1024)
                    var truncated = false
                    body.byteStream().use { input ->
                        while (true) {
                            val n = input.read(chunk)
                            if (n <= 0) break
                            val remaining = limitInt - buf.size()
                            if (remaining <= 0) {
                                truncated = true
                                break
                            }
                            if (n > remaining) {
                                buf.write(chunk, 0, remaining)
                                truncated = true
                                break
                            }
                            buf.write(chunk, 0, n)
                        }
                    }
                    val headerTrunc = resp.header("X-Attachment-Truncated")?.equals("true", ignoreCase = true) == true
                    val text = buf.toByteArray().toString(Charsets.UTF_8)
                    Result.success(text to (truncated || headerTrunc))
                }
            } catch (e: Exception) {
                Result.failure(e)
            }
        }

    suspend fun sendMessage(
        nodeId: String,
        content: String,
        taskId: String = "",
        subTaskId: String = "",
        attachmentIds: List<String> = emptyList()
    ): Result<ThreadMessageDto> =
        execute(
            postReq(
                "/api/v1/nodes/$nodeId/messages",
                buildMap<String, Any> {
                    put("task_id", taskId)
                    put("subtask_id", subTaskId)
                    put("content", content)
                    if (attachmentIds.isNotEmpty()) put("attachment_ids", attachmentIds)
                }
            ),
            ThreadMessageDto::class.java
        )

    suspend fun createPairCode(): Result<PairCodeDto> =
        execute(postReq("/api/v1/pair-codes"), PairCodeDto::class.java)

    suspend fun requestScreenCapture(
        nodeId: String,
        display: Int = 1,
        quality: Int = 60,
        maxWidth: Int = 1280,
        lastHash: String = ""
    ): Result<Map<*, *>> =
        execute(
            postReq(
                "/api/v1/nodes/$nodeId/screen",
                mapOf(
                    "display" to display,
                    "quality" to quality,
                    "max_width" to maxWidth,
                    "last_hash" to lastHash
                )
            ),
            Map::class.java
        )

    suspend fun listApprovals(status: String = "pending"): Result<List<ApprovalDto>> =
        execute(getReq("/api/v1/approvals?status=$status"), ApprovalsResponse::class.java).map { it.approvals }

    suspend fun decideApproval(approvalId: String, decision: String, comment: String = ""): Result<ApprovalDto> =
        execute(
            postReq("/api/v1/approvals/$approvalId/decide", mapOf("decision" to decision, "comment" to comment)),
            ApprovalDto::class.java
        )

    suspend fun sendRemoteInput(nodeId: String, action: ComputerUseActionDto): Result<Map<*, *>> =
        execute(postReq("/api/v1/nodes/$nodeId/input", action), Map::class.java)

    suspend fun runRemoteTerm(nodeId: String, command: String, sessionId: String = ""): Result<Map<*, *>> =
        execute(
            postReq("/api/v1/nodes/$nodeId/term", mapOf("command" to command, "session_id" to sessionId)),
            Map::class.java
        )

    suspend fun sendControllerCommand(req: ControllerCommandRequest): Result<ControllerCommandResponse> =
        execute(postReq("/api/v1/controller/command", req), ControllerCommandResponse::class.java)

    suspend fun optimizePrompt(req: OptimizePromptRequest): Result<OptimizePromptResponse> =
        execute(postReq("/api/v1/controller/optimize-prompt", req), OptimizePromptResponse::class.java)

    suspend fun getNodeReport(period: String = "all"): Result<FleetReportDto> =
        execute(getReq("/api/v1/reports/nodes?period=$period"), FleetReportDto::class.java)

    suspend fun getAgyConvDetail(nodeId: String, convId: String): Result<AgyConvDetailDto> =
        execute(getReq("/api/v1/nodes/$nodeId/antigravity/conversations/$convId"), AgyConvDetailDto::class.java)

    suspend fun updateAgyConvStatus(
        nodeId: String,
        convId: String,
        status: String,
        stepCount: Int = 0,
        updatedAt: Long = 0
    ): Result<Map<*, *>> {
        val body = mapOf(
            "status" to status,
            "step_count" to stepCount,
            "updated_at" to updatedAt
        )
        return execute(
            putReq("/api/v1/nodes/$nodeId/antigravity/conversations/$convId/status", body),
            Map::class.java
        )
    }

    suspend fun summarizeAgyConv(nodeId: String, convId: String, force: Boolean = false): Result<AgyConvSummaryDto> {
        val qs = if (force) "?force=1" else ""
        return execute(
            postReq("/api/v1/nodes/$nodeId/antigravity/conversations/$convId/summary$qs"),
            AgyConvSummaryDto::class.java
        )
    }

    suspend fun sendAgyConvMessage(
        nodeId: String,
        convId: String,
        content: String,
        title: String = "",
        projectId: String = "",
        projectName: String = "",
        workingDir: String = "",
        attachmentIds: List<String> = emptyList()
    ): Result<AgySendMessageResponse> =
        execute(
            postReq(
                "/api/v1/nodes/$nodeId/antigravity/conversations/$convId/messages",
                buildMap<String, Any> {
                    put("content", content)
                    if (title.isNotBlank()) put("title", title)
                    if (projectId.isNotBlank()) put("project_id", projectId)
                    if (projectName.isNotBlank()) put("project_name", projectName)
                    if (workingDir.isNotBlank()) put("working_dir", workingDir)
                    if (attachmentIds.isNotEmpty()) put("attachment_ids", attachmentIds)
                }
            ),
            AgySendMessageResponse::class.java
        )

    suspend fun answerAgyConv(
        nodeId: String,
        convId: String,
        agent: String = "antigravity",
        title: String = "",
        projectId: String = "",
        projectName: String = "",
        workingDir: String = "",
        questions: List<PendingQuestionDto> = emptyList(),
        answers: List<PendingQuestionAnswerDto> = emptyList(),
        summaryText: String = ""
    ): Result<AgyConvAnswerResponse> =
        execute(
            postReq(
                "/api/v1/nodes/$nodeId/antigravity/conversations/$convId/answer",
                buildMap<String, Any> {
                    if (agent.isNotBlank()) put("agent", agent)
                    if (title.isNotBlank()) put("title", title)
                    if (projectId.isNotBlank()) put("project_id", projectId)
                    if (projectName.isNotBlank()) put("project_name", projectName)
                    if (workingDir.isNotBlank()) put("working_dir", workingDir)
                    if (questions.isNotEmpty()) put("questions", questions)
                    put("answers", answers)
                    if (summaryText.isNotBlank()) put("summary_text", summaryText)
                }
            ),
            AgyConvAnswerResponse::class.java
        )

    suspend fun transcribeWav(wavBytes: ByteArray): Result<AsrTranscribeResponse> {
        val req = Request.Builder()
            .url("$baseUrl/api/v1/asr/transcribe")
            .withAuth()
            .post(wavBytes.toRequestBody("audio/wav".toMediaType()))
            .build()
        return executeWithClient(client.newBuilder().callTimeout(18, TimeUnit.SECONDS).build(), req, AsrTranscribeResponse::class.java)
    }

    suspend fun getBrainSettings(): Result<BrainSettingsDto> =
        execute(getReq("/api/v1/settings/brain"), BrainSettingsDto::class.java)

    suspend fun saveBrainSettings(cfg: BrainSettingsDto): Result<BrainSettingsDto> =
        execute(putReq("/api/v1/settings/brain", cfg), BrainSettingsDto::class.java)

    suspend fun getScreenshotPolicy(): Result<ScreenshotPolicyConfigDto> =
        execute(getReq("/api/v1/settings/screenshot-policy"), ScreenshotPolicyConfigDto::class.java)

    suspend fun saveScreenshotPolicy(cfg: ScreenshotPolicyConfigDto): Result<ScreenshotPolicyConfigDto> =
        execute(putReq("/api/v1/settings/screenshot-policy", cfg), ScreenshotPolicyConfigDto::class.java)

    suspend fun listBlockers(): Result<List<BlockerItemDto>> =
        execute(getReq("/api/blockers"), BlockerListResponse::class.java).map { it.blockers }

    suspend fun resolveBlocker(id: String, note: String = ""): Result<ResolveBlockerResponse> {
        val body = if (note.isNotBlank()) mapOf("note" to note) else emptyMap<String, Any>()
        return execute(postReq("/api/blockers/$id/resolve", body), ResolveBlockerResponse::class.java)
    }

    suspend fun getNotificationSettings(): Result<NotificationSettingsDto> =
        execute(getReq("/api/settings/notifications"), NotificationSettingsDto::class.java)

    suspend fun saveNotificationSettings(enabled: Boolean, cooldownMinutes: Int = 30): Result<NotificationSettingsDto> =
        execute(
            putReq("/api/settings/notifications", mapOf("enabled" to enabled, "cooldown_minutes" to cooldownMinutes)),
            NotificationSettingsDto::class.java
        )

    suspend fun resolveTaskConversation(taskId: String, subTaskId: String = ""): Result<TaskConversationResolutionDto> {
        val qs = if (subTaskId.isNotBlank()) "?subtask_id=$subTaskId" else ""
        return execute(getReq("/api/v1/tasks/$taskId/conversation$qs"), TaskConversationResolutionDto::class.java)
    }

    // --- Real Companion (Growth Mentor & Assistant) + Growth Goals ---

    suspend fun getCompanionContext(role: String): Result<CompanionContextDto> =
        execute(getReq("/api/v1/companions/$role/context"), CompanionContextDto::class.java)

    suspend fun listCompanionSessions(role: String): Result<List<CompanionSessionDto>> =
        execute(getReq("/api/v1/companions/$role/sessions"), CompanionSessionsResponse::class.java)
            .map { it.sessions.orEmpty() }

    suspend fun createCompanionSession(
        role: String,
        title: String = "",
        topicTag: String = ""
    ): Result<CompanionSessionDto> =
        execute(
            postReq(
                "/api/v1/companions/$role/sessions",
                CreateCompanionSessionRequest(role = role, title = title, topicTag = topicTag)
            ),
            CompanionSessionDto::class.java
        )

    suspend fun getCompanionMessages(sessionId: String): Result<List<CompanionMessageDto>> =
        execute(getReq("/api/v1/companions/sessions/$sessionId/messages"), CompanionMessagesResponse::class.java)
            .map { it.messages.orEmpty() }

    suspend fun sendCompanionMessage(
        role: String,
        sessionId: String,
        content: String,
        contextTags: List<String> = emptyList()
    ): Result<SendCompanionMessageResponse> {
        val path = if (sessionId.isNotBlank()) {
            "/api/v1/companions/sessions/$sessionId/messages"
        } else {
            "/api/v1/companions/$role/messages"
        }
        val req = postReq(
            path,
            SendCompanionMessageRequest(
                sessionId = sessionId,
                role = role,
                content = content,
                contextTags = contextTags
            )
        )
        return executeWithClient(llmClient, req, SendCompanionMessageResponse::class.java)
    }

    suspend fun deleteCompanionSession(sessionId: String): Result<Unit> =
        execute(deleteReq("/api/v1/companions/sessions/$sessionId"), Map::class.java).map { Unit }

    suspend fun listMentorGoals(): Result<List<GrowthGoalDto>> =
        execute(getReq("/api/v1/companions/mentor/goals"), GrowthGoalsResponse::class.java)
            .map { it.goals.orEmpty() }

    suspend fun createMentorGoal(req: CreateGrowthGoalRequest): Result<GrowthGoalDto> =
        execute(postReq("/api/v1/companions/mentor/goals", req), GrowthGoalDto::class.java)

    suspend fun updateMentorGoal(goalId: String, req: UpdateGrowthGoalRequest): Result<GrowthGoalDto> =
        execute(patchReq("/api/v1/companions/mentor/goals/$goalId", req), GrowthGoalDto::class.java)

    suspend fun deleteMentorGoal(goalId: String): Result<Unit> =
        execute(deleteReq("/api/v1/companions/mentor/goals/$goalId"), Map::class.java).map { Unit }

    suspend fun getLatestAndroidRelease(): Result<AndroidReleaseDto> =
        execute(getReq("/api/v1/releases/android/latest"), AndroidReleaseDto::class.java)

    suspend fun downloadFile(
        urlPath: String,
        destFile: java.io.File,
        onProgress: (Int) -> Unit
    ): Result<java.io.File> = withContext(Dispatchers.IO) {
        try {
            val fullUrl = if (urlPath.startsWith("http://") || urlPath.startsWith("https://")) urlPath
            else "$baseUrl${if (urlPath.startsWith("/")) urlPath else "/$urlPath"}"
            val req = Request.Builder().url(fullUrl).withAuth().get().build()
            client.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) {
                    return@withContext Result.failure(IOException("下载失败 HTTP ${resp.code}"))
                }
                val body = resp.body ?: return@withContext Result.failure(IOException("下载内容为空"))
                val total = body.contentLength()
                destFile.parentFile?.mkdirs()
                var downloaded = 0L
                var lastPct = -1
                body.byteStream().use { input ->
                    destFile.outputStream().use { output ->
                        val buf = ByteArray(16 * 1024)
                        while (true) {
                            val n = input.read(buf)
                            if (n <= 0) break
                            output.write(buf, 0, n)
                            downloaded += n
                            if (total > 0) {
                                val pct = ((downloaded * 100L) / total).toInt().coerceIn(0, 100)
                                if (pct != lastPct) {
                                    lastPct = pct
                                    onProgress(pct)
                                }
                            }
                        }
                    }
                }
                onProgress(100)
                Result.success(destFile)
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    fun isWsConnected(): Boolean = wsConnectedNow

    fun wsQueuedBytes(): Long = activeWs?.queueSize() ?: 0L

    fun sendWsEnvelope(type: String, nodeId: String, payload: Any = emptyMap<String, Any>()): Boolean {
        val ws = activeWs ?: return false
        if (!wsConnectedNow) return false
        val envelope = mapOf(
            "type" to type,
            "node_id" to nodeId,
            "timestamp" to (System.currentTimeMillis() / 1000L),
            "payload" to payload
        )
        return runCatching { ws.send(gson.toJson(envelope)) }.getOrDefault(false)
    }

    suspend fun submitDiagnosticReport(payload: Map<String, Any?>): Result<Map<String, Any>> {
        @Suppress("UNCHECKED_CAST")
        return execute(postReq("/api/v1/diagnostics/report", payload), Map::class.java) as Result<Map<String, Any>>
    }

    suspend fun uploadDiagnosticVideo(
        reportId: String,
        videoFile: java.io.File,
        durationSec: Int
    ): Result<Map<String, Any>> = withContext(Dispatchers.IO) {
        try {
            val req = Request.Builder()
                .url("$baseUrl/api/v1/diagnostics/$reportId/video?duration=$durationSec")
                .withAuth()
                .post(videoFile.asRequestBody("video/mp4".toMediaType()))
                .build()
            val uploadClient = client.newBuilder()
                .writeTimeout(90, TimeUnit.SECONDS)
                .readTimeout(60, TimeUnit.SECONDS)
                .build()
            uploadClient.newCall(req).execute().use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) {
                    return@withContext Result.failure(IOException("视频上传失败 HTTP ${resp.code}: $text"))
                }
                @Suppress("UNCHECKED_CAST")
                val parsed = gson.fromJson(text, Map::class.java) as? Map<String, Any> ?: emptyMap()
                Result.success(parsed)
            }
        } catch (e: Exception) {
            Result.failure(e)
        }
    }

    fun ensureWebSocketConnected() {
        if (wsConnectedNow) return
        val sc = lastStateCb ?: return
        val ec = lastEventCb ?: return
        connectWebSocket(sc, ec)
    }

    fun connectWebSocket(
        onStateChanged: (Boolean) -> Unit,
        onEvent: (WSEnvelope) -> Unit
    ) {
        lastStateCb = onStateChanged
        lastEventCb = onEvent
        shouldReconnect = true
        reconnectHandler.removeCallbacksAndMessages(null)
        activeWs?.close(1000, "reconnect")
        activeWs = null

        var wsUrl = baseUrl
            .replaceFirst("https://", "wss://")
            .replaceFirst("http://", "ws://") + "/ws/app"
        if (apiKey.isNotBlank()) {
            wsUrl += "?token=${URLEncoder.encode(apiKey, "UTF-8")}"
        }
        val req = Request.Builder().url(wsUrl).withAuth().build()
        activeWs = client.newWebSocket(req, object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                wsConnectedNow = true
                reconnectDelayMs = 2000L
                onStateChanged(true)
            }

            override fun onMessage(webSocket: WebSocket, text: String) {
                runCatching { gson.fromJson(text, WSEnvelope::class.java) }
                    .onSuccess { onEvent(it) }
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                if (activeWs === webSocket) {
                    wsConnectedNow = false
                    onStateChanged(false)
                    scheduleReconnect()
                }
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                if (activeWs === webSocket) {
                    wsConnectedNow = false
                    onStateChanged(false)
                    scheduleReconnect()
                }
            }
        })
    }

    private fun scheduleReconnect() {
        if (!shouldReconnect) return
        val delay = reconnectDelayMs
        reconnectDelayMs = (reconnectDelayMs * 2).coerceAtMost(15000L)
        reconnectHandler.removeCallbacksAndMessages(null)
        reconnectHandler.postDelayed({
            if (shouldReconnect && !wsConnectedNow) {
                val sc = lastStateCb ?: return@postDelayed
                val ec = lastEventCb ?: return@postDelayed
                connectWebSocket(sc, ec)
            }
        }, delay)
    }

    fun disconnectWebSocket() {
        shouldReconnect = false
        wsConnectedNow = false
        reconnectHandler.removeCallbacksAndMessages(null)
        activeWs?.close(1000, "disconnect")
        activeWs = null
    }

    suspend fun recordRemoteUsage(events: List<RemoteUsageDeltaDto>): Result<Unit> {
        if (events.isEmpty()) return Result.success(Unit)
        return execute(postReq("/api/v1/telemetry/remote-usage", RemoteUsageUploadRequest(events)), Map::class.java).map { Unit }
    }

    suspend fun getRemoteUsageSummary(days: Int = 30): Result<RemoteUsageSummaryDto> =
        execute(getReq("/api/v1/telemetry/remote-usage?days=${days.coerceIn(1, 90)}"), RemoteUsageSummaryDto::class.java)

    suspend fun getUsageStats(
        range: String = "7d",
        startDate: String = "",
        endDate: String = "",
        agent: String = "",
        model: String = "",
        project: String = "",
        refresh: Boolean = false
    ): Result<UsageStatsRespDto> {
        val params = buildList {
            add("range=" + URLEncoder.encode(range.ifBlank { "7d" }, "UTF-8"))
            if (range == "custom") {
                if (startDate.isNotBlank()) add("from=" + URLEncoder.encode(startDate.trim(), "UTF-8"))
                if (endDate.isNotBlank()) add("to=" + URLEncoder.encode(endDate.trim(), "UTF-8"))
            }
            if (agent.isNotBlank()) add("agent=" + URLEncoder.encode(agent.trim(), "UTF-8"))
            if (model.isNotBlank()) add("model=" + URLEncoder.encode(model.trim(), "UTF-8"))
            if (project.isNotBlank()) add("project=" + URLEncoder.encode(project.trim(), "UTF-8"))
            if (refresh) add("refresh=1")
        }
        val q = "?" + params.joinToString("&")
        return execute(getReq("/api/v1/stats/usage$q"), UsageStatsRespDto::class.java)
    }

    fun <T> parsePayload(env: WSEnvelope, clazz: Class<T>): T? =
        runCatching { gson.fromJson(env.payload, clazz) }.getOrNull()

    suspend fun getClipboardHistory(limit: Int = 30): Result<ClipboardListRespDto> =
        execute(getReq("/api/v1/clipboard?limit=${limit.coerceIn(1, 50)}"), ClipboardListRespDto::class.java)

    suspend fun pushClipboard(req: ClipboardPushReqDto): Result<ClipboardPushRespDto> =
        execute(postReq("/api/v1/clipboard", req), ClipboardPushRespDto::class.java)

    suspend fun pullNodeClipboard(nodeId: String, includeImage: Boolean = true): Result<ClipboardPullRespDto> =
        execute(
            postReq("/api/v1/nodes/$nodeId/clipboard/pull", mapOf("include_image" to includeImage)),
            ClipboardPullRespDto::class.java
        )

    suspend fun deleteClipboardItem(id: String): Result<Map<*, *>> {
        val req = Request.Builder().url("$baseUrl/api/v1/clipboard/$id").withAuth().delete().build()
        return execute(req, Map::class.java)
    }

    suspend fun clearClipboardHistory(): Result<Map<*, *>> {
        val req = Request.Builder().url("$baseUrl/api/v1/clipboard").withAuth().delete().build()
        return execute(req, Map::class.java)
    }

    data class ClientBindRespDto(
        @com.google.gson.annotations.SerializedName("client_token") val clientToken: String = "",
        @com.google.gson.annotations.SerializedName("binding_id") val bindingId: String = "",
        @com.google.gson.annotations.SerializedName("node_id") val nodeId: String = "",
        @com.google.gson.annotations.SerializedName("node_name") val nodeName: String = "",
        val node: NodeDto? = null
    )

    suspend fun bindClientWithCode(
        serverUrl: String,
        code: String,
        clientId: String,
        clientName: String,
        existingToken: String = ""
    ): Result<ClientBindRespDto> {
        val targetBase = serverUrl.trim().trimEnd('/').ifBlank { baseUrl }
        val payload = gson.toJson(
            mapOf(
                "code" to code.trim(),
                "client_id" to clientId,
                "client_name" to clientName,
                "existing_token" to existingToken
            )
        )
        val req = Request.Builder()
            .url("$targetBase/api/v1/clients/bind")
            .post(payload.toRequestBody(jsonType))
            .build()
        return execute(req, ClientBindRespDto::class.java)
    }

    suspend fun downloadArtifactBytes(path: String, maxBytes: Int = 5 * 1024 * 1024): Result<ByteArray> =
        withContext(Dispatchers.IO) {
            try {
                val url = resolveArtifactUrl(path)
                if (url.isBlank()) return@withContext Result.failure(IOException("empty artifact url"))
                val req = Request.Builder().url(url).withAuth().get().build()
                client.newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) {
                        return@withContext Result.failure(IOException("HTTP ${resp.code}"))
                    }
                    val body = resp.body ?: return@withContext Result.failure(IOException("empty body"))
                    val bytes = body.bytes()
                    if (bytes.size > maxBytes) {
                        return@withContext Result.failure(IOException("文件超过大小上限"))
                    }
                    Result.success(bytes)
                }
            } catch (e: Exception) {
                Result.failure(e)
            }
        }
}
