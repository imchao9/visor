package com.visor.app.data

import com.google.gson.Gson
import com.visor.app.ui.components.AttachmentUiHelper
import com.visor.app.ui.components.CodeSyntaxHighlighter
import com.visor.app.ui.components.MdBlock
import com.visor.app.ui.components.parseMarkdownBlocks
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.BufferedInputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.SocketException
import java.nio.charset.StandardCharsets
import java.nio.file.Files
import java.util.concurrent.atomic.AtomicBoolean

class RemoteAttachmentRepositoryTest {

    private fun startMiniHttpServer(
        handler: (pathAndQuery: String) -> Triple<Int, String, ByteArray>
    ): Pair<ServerSocket, () -> Unit> {
        val ss = ServerSocket(0, 16, InetAddress.getByName("127.0.0.1"))
        val running = AtomicBoolean(true)
        val thread = Thread {
            while (running.get()) {
                val sock = try {
                    ss.accept()
                } catch (_: SocketException) {
                    break
                } catch (_: Exception) {
                    break
                }
                if (!running.get()) {
                    runCatching { sock.close() }
                    break
                }
                sock.use { s ->
                    val input = BufferedInputStream(s.getInputStream())
                    val headerBuf = StringBuilder()
                    while (true) {
                        val b = input.read()
                        if (b == -1) break
                        headerBuf.append(b.toChar())
                        if (headerBuf.length >= 4 && headerBuf.endsWith("\r\n\r\n")) break
                    }
                    val firstLine = headerBuf.toString().lineSequence().firstOrNull().orEmpty()
                    val target = firstLine.split(" ").getOrNull(1).orEmpty()
                    val (code, contentType, body) = handler(target)
                    val statusText = if (code == 200) "OK" else "Error"
                    val headers = "HTTP/1.1 $code $statusText\r\n" +
                        "Content-Type: $contentType\r\n" +
                        "Content-Length: ${body.size}\r\n" +
                        "Connection: close\r\n\r\n"
                    val out = s.getOutputStream()
                    out.write(headers.toByteArray(StandardCharsets.US_ASCII))
                    out.write(body)
                    out.flush()
                }
            }
        }
        thread.isDaemon = true
        thread.start()
        return ss to {
            running.set(false)
            runCatching { ss.close() }
            runCatching { thread.join(2_000) }
        }
    }

    @Test
    fun fetchesMetaPaginatedMarkdownPdfAndFallsBackToOfflineCache() = runTest {
        val mdPart1 = """
            # 灵镜移动端附件预览方案

            - 支持 Markdown 渲染
            - 支持代码行号与语法高亮

            | 类型 | 能力 |
            | --- | --- |
            | Markdown | 标题、列表、表格、代码块 |
            | PDF | 系统 PdfRenderer 渲染 |
        """.trimIndent() + "\n\n"
        val mdPart2 = """
            ## 核心代码示例

            ```kotlin
            fun preview(id: String) = println(id)
            ```

            参考 [Visor](https://example.com)
        """.trimIndent() + "\n"
        val mdPart1Bytes = mdPart1.toByteArray(Charsets.UTF_8).size
        val totalLen = (mdPart1 + mdPart2).toByteArray(Charsets.UTF_8).size
        val pdfBytes = "%PDF-1.4\n1 0 obj << /Type /Catalog >> endobj\n%%EOF\n".toByteArray(Charsets.US_ASCII)

        val (ss, stopServer) = startMiniHttpServer { target ->
            val path = target.substringBefore('?')
            val query = target.substringAfter('?', "")
            when (path) {
                "/api/v1/attachments/att_md123/meta" -> Triple(
                    200,
                    "application/json",
                    """
                        {
                          "id": "att_md123",
                          "name": "report.md",
                          "mime_type": "text/markdown; charset=utf-8",
                          "size_bytes": $totalLen,
                          "preview_kind": "markdown",
                          "language": "markdown",
                          "is_text": true,
                          "is_previewable": true,
                          "etag": "\"abc123\"",
                          "content_url": "/api/v1/attachments/att_md123/content"
                        }
                    """.trimIndent().toByteArray(Charsets.UTF_8)
                )

                "/api/v1/attachments/att_md123/content" -> {
                    val isSecondPage = query.contains("offset=$mdPart1Bytes")
                    val chunk = if (isSecondPage) mdPart2 else mdPart1
                    val offset = if (isSecondPage) mdPart1Bytes else 0
                    val chunkBytes = chunk.toByteArray(Charsets.UTF_8).size
                    val nextOff = offset + chunkBytes
                    val hasMore = !isSecondPage
                    Triple(
                        200,
                        "application/json",
                        """
                            {
                              "id": "att_md123",
                              "name": "report.md",
                              "mime_type": "text/markdown; charset=utf-8",
                              "preview_kind": "markdown",
                              "language": "markdown",
                              "size_bytes": $totalLen,
                              "offset": $offset,
                              "limit": 1024,
                              "returned_bytes": $chunkBytes,
                              "truncated": $hasMore,
                              "has_more": $hasMore,
                              "next_offset": $nextOff,
                              "content": ${Gson().toJson(chunk)}
                            }
                        """.trimIndent().toByteArray(Charsets.UTF_8)
                    )
                }

                "/api/v1/attachments/att_pdf123/meta" -> Triple(
                    200,
                    "application/json",
                    """
                        {
                          "id": "att_pdf123",
                          "name": "spec.pdf",
                          "mime_type": "application/pdf",
                          "size_bytes": ${pdfBytes.size},
                          "preview_kind": "pdf",
                          "is_text": false,
                          "is_previewable": true,
                          "etag": "\"pdf001\"",
                          "content_url": "/api/v1/attachments/att_pdf123/content"
                        }
                    """.trimIndent().toByteArray(Charsets.UTF_8)
                )

                "/api/v1/attachments/att_pdf123/content" -> Triple(200, "application/pdf", pdfBytes)

                else -> Triple(404, "application/json", """{"error":"not found"}""".toByteArray(Charsets.UTF_8))
            }
        }

        val cacheDir = Files.createTempDirectory("visor_att_cache_test").toFile()
        try {
            val api = VisorApi("http://127.0.0.1:${ss.localPort}")
            val repo = RemoteAttachmentRepository(api, cacheDir)

            val mdTarget = AttachmentPreviewTarget(
                attachmentId = "att_md123",
                name = "report.md",
                previewKind = "markdown"
            )

            // 1. Online meta & 2-page Markdown fetch
            val metaRes = repo.getMeta(mdTarget).getOrThrow()
            assertFalse("metaRes.fromCache", metaRes.fromCache)
            assertEquals("markdown", metaRes.data.previewKind)
            assertEquals("report.md", metaRes.data.name)

            val p1 = repo.getTextContent(mdTarget, offset = 0, limit = 1024).getOrThrow()
            assertFalse("p1.fromCache", p1.fromCache)
            assertTrue("p1.data.hasMore", p1.data.hasMore)
            assertEquals(mdPart1, p1.data.content)

            val p2 = repo.getTextContent(mdTarget, offset = p1.data.nextOffset, limit = 1024).getOrThrow()
            assertFalse("p2.data.hasMore", p2.data.hasMore)
            val fullMarkdown = p1.data.content + p2.data.content
            assertEquals(mdPart1 + mdPart2, fullMarkdown)

            // Verify VisorMarkdown AST parser handles headings, lists, tables, and code blocks cleanly
            val blocks = parseMarkdownBlocks(fullMarkdown)
            assertTrue("has Heading H1", blocks.any { it is MdBlock.Heading && it.level == 1 })
            assertTrue("has ListBlock", blocks.any { it is MdBlock.ListBlock })
            assertTrue("has TableBlock", blocks.any { it is MdBlock.TableBlock })
            assertTrue("has kotlin CodeBlock", blocks.any { it is MdBlock.CodeBlock && it.language == "kotlin" })

            // 2. Binary PDF download & immediate cache hit on second open
            val pdfTarget = AttachmentPreviewTarget(attachmentId = "att_pdf123", name = "spec.pdf", previewKind = "pdf")
            val pdfMeta = repo.getMeta(pdfTarget).getOrThrow().data
            val pdfDl1 = repo.getOrDownloadBinaryFile(pdfTarget, pdfMeta).getOrThrow()
            assertFalse("pdfDl1.fromCache", pdfDl1.fromCache)
            assertEquals(pdfBytes.size.toLong(), pdfDl1.data.length())

            val pdfDl2 = repo.getOrDownloadBinaryFile(pdfTarget, pdfMeta).getOrThrow()
            assertTrue("pdfDl2.fromCache", pdfDl2.fromCache)
            assertEquals(pdfDl1.data.absolutePath, pdfDl2.data.absolutePath)

            // 3. Stop server and verify offline disk cache fallback works for both Markdown & PDF!
            stopServer()

            val offlineMeta = repo.getMeta(mdTarget).getOrThrow()
            assertTrue("offlineMeta.fromCache", offlineMeta.fromCache)
            assertEquals("report.md", offlineMeta.data.name)

            val offlineP1 = repo.getTextContent(mdTarget, offset = 0, limit = 1024).getOrThrow()
            assertTrue("offlineP1.fromCache", offlineP1.fromCache)
            assertEquals(mdPart1, offlineP1.data.content)

            val offlinePdf = repo.getOrDownloadBinaryFile(pdfTarget, pdfMeta).getOrThrow()
            assertTrue("offlinePdf.fromCache", offlinePdf.fromCache)
            assertTrue("offlinePdf.data.exists", offlinePdf.data.exists())
        } finally {
            stopServer()
            cacheDir.deleteRecursively()
        }
    }

    @Test
    fun parsesStructuredAndLegacyThreadMessageAttachmentsAndHighlightsCode() {
        val structured = ThreadMessageDto(
            id = "m1",
            taskId = "t1",
            subTaskId = "s1",
            nodeId = "n1",
            msgType = "artifact",
            content = "design.md|/artifacts/runs/r1/design.md",
            attachmentId = "att_001",
            attachments = listOf(
                AttachmentDto(
                    id = "att_001",
                    name = "design.md",
                    mimeType = "text/markdown; charset=utf-8",
                    sizeBytes = 2048,
                    url = "/artifacts/runs/r1/design.md",
                    previewKind = "markdown"
                )
            )
        )
        val parsed = AttachmentUiHelper.fromThreadMessage(structured)
        assertNotNull(parsed)
        assertEquals("att_001", parsed!!.attachmentId)
        assertEquals("markdown", parsed.previewKind)
        assertEquals(2048L, parsed.sizeBytes)

        val legacy = ThreadMessageDto(
            id = "m2",
            msgType = "artifact",
            content = "summary.pdf|/artifacts/runs/r1/summary.pdf"
        )
        val parsedLegacy = AttachmentUiHelper.fromThreadMessage(legacy)
        assertNotNull(parsedLegacy)
        assertEquals("pdf", parsedLegacy!!.previewKind)
        assertEquals("PDF", AttachmentUiHelper.badgeLabel(parsedLegacy.name, parsedLegacy.previewKind))

        val goLine = CodeSyntaxHighlighter.highlightLine("func main() { // ok", "go", isDark = false)
        assertTrue(goLine.spanStyles.isNotEmpty())
        val jsonLine = CodeSyntaxHighlighter.highlightLine("""  "enabled": true""", "json", isDark = true)
        assertTrue(jsonLine.spanStyles.size >= 2)
    }
}
