package com.visor.app.data

import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.io.BufferedInputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.SocketException
import java.nio.charset.StandardCharsets
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference

class RemoteCompanionRepositoryTest {

    private lateinit var serverSocket: ServerSocket
    private lateinit var serverThread: Thread
    private val running = AtomicBoolean(false)
    private lateinit var baseUrl: String

    private val lastAuthHeader = AtomicReference<String>("")
    private val lastRequestPath = AtomicReference<String>("")
    private val lastRequestMethod = AtomicReference<String>("")
    private val lastRequestBody = AtomicReference<String>("")

    @Volatile
    private var nextStatusCode: Int = 200

    @Volatile
    private var nextResponseJson: String = "{}"

    @Before
    fun setUp() {
        serverSocket = ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"))
        baseUrl = "http://127.0.0.1:${serverSocket.localPort}"
        running.set(true)
        serverThread = Thread {
            while (running.get()) {
                val sock = try {
                    serverSocket.accept()
                } catch (_: SocketException) {
                    break
                } catch (_: Exception) {
                    break
                }
                sock.use { s ->
                    val input = BufferedInputStream(s.getInputStream())
                    val headerBuf = StringBuilder()
                    var prev = -1
                    var cur: Int
                    while (true) {
                        cur = input.read()
                        if (cur == -1) break
                        headerBuf.append(cur.toChar())
                        if (headerBuf.length >= 4 && headerBuf.endsWith("\r\n\r\n")) break
                        prev = cur
                    }
                    val headerLines = headerBuf.toString().split("\r\n").filter { it.isNotEmpty() }
                    if (headerLines.isNotEmpty()) {
                        val reqParts = headerLines[0].split(" ")
                        if (reqParts.size >= 2) {
                            lastRequestMethod.set(reqParts[0])
                            lastRequestPath.set(reqParts[1].substringBefore("?"))
                        }
                        var contentLen = 0
                        var auth = ""
                        for (line in headerLines.drop(1)) {
                            val idx = line.indexOf(':')
                            if (idx > 0) {
                                val k = line.substring(0, idx).trim()
                                val v = line.substring(idx + 1).trim()
                                if (k.equals("Authorization", ignoreCase = true)) auth = v
                                if (k.equals("Content-Length", ignoreCase = true)) contentLen = v.toIntOrNull() ?: 0
                            }
                        }
                        lastAuthHeader.set(auth)
                        val bodyBytes = if (contentLen > 0) {
                            val buf = ByteArray(contentLen)
                            var read = 0
                            while (read < contentLen) {
                                val n = input.read(buf, read, contentLen - read)
                                if (n <= 0) break
                                read += n
                            }
                            buf
                        } else {
                            ByteArray(0)
                        }
                        lastRequestBody.set(String(bodyBytes, StandardCharsets.UTF_8))

                        val respBytes = nextResponseJson.toByteArray(StandardCharsets.UTF_8)
                        val statusText = when (nextStatusCode) {
                            200 -> "OK"
                            201 -> "Created"
                            401 -> "Unauthorized"
                            404 -> "Not Found"
                            502 -> "Bad Gateway"
                            503 -> "Service Unavailable"
                            else -> "Error"
                        }
                        val respHead = "HTTP/1.1 $nextStatusCode $statusText\r\n" +
                            "Content-Type: application/json; charset=utf-8\r\n" +
                            "Content-Length: ${respBytes.size}\r\n" +
                            "Connection: close\r\n\r\n"
                        val out = s.getOutputStream()
                        out.write(respHead.toByteArray(StandardCharsets.US_ASCII))
                        out.write(respBytes)
                        out.flush()
                    }
                }
            }
        }
        serverThread.isDaemon = true
        serverThread.start()
    }

    @After
    fun tearDown() {
        running.set(false)
        runCatching { serverSocket.close() }
        runCatching { serverThread.join(1000) }
    }

    private fun createRepo(apiKey: String = "inst_test_key"): RemoteCompanionRepository =
        RemoteCompanionRepository(VisorApi(baseUrl = baseUrl, apiKey = apiKey))

    @Test
    fun `getContext parses real metrics, goals, and grounded guide cards`() = runTest {
        nextStatusCode = 200
        nextResponseJson = """
            {
              "role": "mentor",
              "model_configured": true,
              "model_name": "deepseek-chat",
              "generated_at": 1764780000,
              "metrics": {
                "tasks_total": 6,
                "tasks_done": 4,
                "tasks_failed": 1,
                "todos_total": 3,
                "todos_done": 1,
                "goals_total": 1,
                "goals_avg_progress": 55,
                "companion_sessions": 2
              },
              "goals": [
                {
                  "id": "goal_1",
                  "title": "掌握高并发架构复盘方法",
                  "category": "架构设计",
                  "progress": 55,
                  "status": "active"
                }
              ],
              "active_projects": ["Visor"],
              "guide_cards": [
                {
                  "id": "ctx_goal_1",
                  "role": "mentor",
                  "title": "推进目标：掌握高并发架构复盘方法",
                  "subtitle": "当前进度 55%",
                  "prompt": "结合我的目标帮我诊断",
                  "tag": "学习进度",
                  "grounded": true
                }
              ]
            }
        """.trimIndent()

        val repo = createRepo()
        val ctx = repo.getContext(CompanionRole.MENTOR).getOrThrow()

        assertEquals("Bearer inst_test_key", lastAuthHeader.get())
        assertEquals("GET", lastRequestMethod.get())
        assertEquals("/api/v1/companions/mentor/context", lastRequestPath.get())
        assertTrue(ctx.modelConfigured)
        assertEquals("deepseek-chat", ctx.modelName)
        assertEquals(6, ctx.metrics.tasksTotal)
        assertEquals(55, ctx.metrics.goalsAvgProgress)
        assertEquals(1, ctx.goals.size)
        assertTrue(ctx.guideCards.first().grounded)
    }

    @Test
    fun `sendMessage routes new session vs existing session and returns real llm metadata`() = runTest {
        nextStatusCode = 200
        nextResponseJson = """
            {
              "user_message": {
                "id": "cmsg_u1",
                "session_id": "mentor_sess_real1",
                "role": "user",
                "content": "帮我复盘任务",
                "created_at": 1764780001,
                "status": "sent"
              },
              "reply_message": {
                "id": "cmsg_a1",
                "session_id": "mentor_sess_real1",
                "role": "assistant",
                "content": "结合你在 Visor 中的 1 条失败任务，先拆解 2 个核心问题。",
                "created_at": 1764780002,
                "status": "sent",
                "suggestions": ["检查重连逻辑"],
                "meta": {"source": "llm", "model": "deepseek-chat"}
              },
              "session": {
                "id": "mentor_sess_real1",
                "role": "mentor",
                "title": "Visor 任务复盘",
                "summary": "拆解失败任务核心问题",
                "topic_tag": "深度复盘",
                "message_count": 2,
                "messages": []
              }
            }
        """.trimIndent()

        val repo = createRepo()

        // Blank sessionId -> POST /api/v1/companions/mentor/messages
        val res1 = repo.sendMessage(CompanionRole.MENTOR, "", "帮我复盘任务").getOrThrow()
        assertEquals("/api/v1/companions/mentor/messages", lastRequestPath.get())
        assertEquals("llm", res1.replyMessage.meta["source"])
        assertEquals("deepseek-chat", res1.replyMessage.meta["model"])

        // Existing sessionId -> POST /api/v1/companions/sessions/{id}/messages
        repo.sendMessage(CompanionRole.MENTOR, "mentor_sess_real1", "继续深入").getOrThrow()
        assertEquals("/api/v1/companions/sessions/mentor_sess_real1/messages", lastRequestPath.get())
    }

    @Test
    fun `sendMessage fails explicitly on 503 or 502 and never falls back to local mock`() = runTest {
        val repo = createRepo()

        // 503 LLM not configured
        nextStatusCode = 503
        nextResponseJson = """{"error":"尚未配置大模型 API Key，请先前往「我的 → 大脑与视觉模型」配置后重试","code":"llm_not_configured"}"""
        val res503 = repo.sendMessage(CompanionRole.MENTOR, "", "你好导师")
        assertTrue(res503.isFailure)
        assertTrue(res503.exceptionOrNull()?.message?.contains("API Key") == true)

        // 502 Upstream LLM failure
        nextStatusCode = 502
        nextResponseJson = """{"error":"大模型服务调用失败: HTTP 401: invalid api key","code":"llm_upstream_error"}"""
        val res502 = repo.sendMessage(CompanionRole.MENTOR, "mentor_sess_1", "再试一次")
        assertTrue(res502.isFailure)
        assertTrue(res502.exceptionOrNull()?.message?.contains("HTTP 401") == true)
    }

    @Test
    fun `network outage returns explicit failure instead of mock`() = runTest {
        val deadRepo = RemoteCompanionRepository(VisorApi(baseUrl = "http://127.0.0.1:1"))
        val sessionsRes = deadRepo.listSessions(CompanionRole.MENTOR)
        val sendRes = deadRepo.sendMessage(CompanionRole.MENTOR, "", "测试断网")
        assertTrue(sessionsRes.isFailure)
        assertTrue(sendRes.isFailure)
    }

    @Test
    fun `goal CRUD hits real mentor goal endpoints`() = runTest {
        val repo = createRepo()

        nextStatusCode = 201
        nextResponseJson = """{"id":"goal_abc","title":"强化系统设计","category":"架构设计","progress":30,"status":"active"}"""
        val created = repo.createGrowthGoal(CreateGrowthGoalRequest(title = "强化系统设计", category = "架构设计", progress = 30)).getOrThrow()
        assertEquals("POST", lastRequestMethod.get())
        assertEquals("/api/v1/companions/mentor/goals", lastRequestPath.get())
        assertEquals("goal_abc", created.id)

        nextStatusCode = 200
        nextResponseJson = """{"id":"goal_abc","title":"强化系统设计","category":"架构设计","progress":80,"status":"active"}"""
        val updated = repo.updateGrowthGoal("goal_abc", UpdateGrowthGoalRequest(progress = 80)).getOrThrow()
        assertEquals("PATCH", lastRequestMethod.get())
        assertEquals("/api/v1/companions/mentor/goals/goal_abc", lastRequestPath.get())
        assertEquals(80, updated.progress)

        nextStatusCode = 200
        nextResponseJson = """{"deleted":true,"id":"goal_abc"}"""
        repo.deleteGrowthGoal("goal_abc").getOrThrow()
        assertEquals("DELETE", lastRequestMethod.get())
        assertEquals("/api/v1/companions/mentor/goals/goal_abc", lastRequestPath.get())
    }

    @Test
    fun `sendMessage rejects blank content locally before hitting network`() = runTest {
        val repo = createRepo()
        val res = repo.sendMessage(CompanionRole.MENTOR, "", "   ")
        assertTrue(res.isFailure)
        assertEquals("", lastRequestPath.get())
    }

    @Test
    fun `test-only FakeCompanionRepository keeps pure unit testing decoupled`() = runTest {
        val fake = FakeCompanionRepository()
        val g = fake.createGrowthGoal(CreateGrowthGoalRequest(title = "测试目标", progress = 50)).getOrThrow()
        val ctx = fake.getContext(CompanionRole.MENTOR).getOrThrow()
        assertEquals(1, ctx.metrics.goalsTotal)
        assertEquals(50, ctx.metrics.goalsAvgProgress)
        fake.deleteGrowthGoal(g.id).getOrThrow()
        assertFalse(fake.listGrowthGoals().getOrThrow().any { it.id == g.id })
    }

    @Test
    fun `assistant getContext parses operational metrics, open todos, and grounded cards`() = runTest {
        nextStatusCode = 200
        nextResponseJson = """
            {
              "role": "assistant",
              "model_configured": true,
              "model_name": "deepseek-flash",
              "generated_at": 1764781000,
              "metrics": {
                "tasks_total": 5,
                "tasks_done": 3,
                "tasks_running": 1,
                "tasks_failed": 1,
                "tasks_pending_review": 0,
                "pending_approvals": 2,
                "running_local_agents": 3,
                "todos_total": 4,
                "todos_done": 1,
                "online_nodes": 1,
                "companion_sessions": 1
              },
              "open_todos": [
                {
                  "id": "todo_1",
                  "title": "核对今晚发版说明",
                  "kind": "manual",
                  "status": "todo",
                  "summary": "同步 Android 与服务端版本号"
                }
              ],
              "active_projects": ["Visor"],
              "guide_cards": [
                {
                  "id": "ctx_asst_approvals",
                  "role": "assistant",
                  "title": "核对 2 项待审批操作",
                  "subtitle": "逐条评估高危命令",
                  "prompt": "梳理待审批项",
                  "tag": "风险确认",
                  "grounded": true
                }
              ]
            }
        """.trimIndent()

        val repo = createRepo()
        val ctx = repo.getContext(CompanionRole.ASSISTANT).getOrThrow()

        assertEquals("Bearer inst_test_key", lastAuthHeader.get())
        assertEquals("GET", lastRequestMethod.get())
        assertEquals("/api/v1/companions/assistant/context", lastRequestPath.get())
        assertEquals("assistant", ctx.role)
        assertTrue(ctx.modelConfigured)
        assertEquals(2, ctx.metrics.pendingApprovals)
        assertEquals(3, ctx.metrics.runningLocalAgents)
        assertEquals(1, ctx.openTodos.size)
        assertEquals("核对今晚发版说明", ctx.openTodos.first().title)
        assertTrue(ctx.guideCards.first().grounded)
    }

    @Test
    fun `assistant sendMessage and error states hit real endpoints with zero mock fallback`() = runTest {
        val repo = createRepo()

        // 1. New assistant session -> POST /api/v1/companions/assistant/messages
        nextStatusCode = 200
        nextResponseJson = """
            {
              "user_message": {
                "id": "cmsg_au1",
                "session_id": "assistant_sess_1",
                "role": "user",
                "content": "帮我梳理今天优先级",
                "created_at": 1764781001,
                "status": "sent"
              },
              "reply_message": {
                "id": "cmsg_aa1",
                "session_id": "assistant_sess_1",
                "role": "assistant",
                "content": "优先处理 2 项待审批命令，再推进待办「核对今晚发版说明」。",
                "created_at": 1764781002,
                "status": "sent",
                "suggestions": ["起草发布简报"],
                "meta": {"source": "llm", "role": "assistant", "model": "deepseek-flash"}
              },
              "session": {
                "id": "assistant_sess_1",
                "role": "assistant",
                "title": "今日优先级梳理",
                "summary": "先处理待审批与待办",
                "topic_tag": "日程规划",
                "message_count": 2,
                "messages": []
              }
            }
        """.trimIndent()

        val resp = repo.sendMessage(CompanionRole.ASSISTANT, "", "帮我梳理今天优先级").getOrThrow()
        assertEquals("/api/v1/companions/assistant/messages", lastRequestPath.get())
        assertEquals("llm", resp.replyMessage.meta["source"])
        assertEquals("assistant", resp.replyMessage.meta["role"])

        // 2. Follow-up turn -> POST /api/v1/companions/sessions/{id}/messages
        repo.sendMessage(CompanionRole.ASSISTANT, "assistant_sess_1", "起草发布简报").getOrThrow()
        assertEquals("/api/v1/companions/sessions/assistant_sess_1/messages", lastRequestPath.get())

        // 3. 503 when LLM unconfigured -> explicit failure (no mock reply)
        nextStatusCode = 503
        nextResponseJson = """{"error":"尚未配置大模型 API Key，请先前往「我的 → 主控 AI 与视觉模型」配置后重试","code":"llm_not_configured"}"""
        val err503 = repo.sendMessage(CompanionRole.ASSISTANT, "", "你好助理")
        assertTrue(err503.isFailure)
        assertTrue(err503.exceptionOrNull()?.message?.contains("API Key") == true)
    }
}
