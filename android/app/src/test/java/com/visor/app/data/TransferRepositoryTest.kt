package com.visor.app.data

import com.google.gson.Gson
import org.junit.Assert.*
import org.junit.Test
import java.io.File
import java.io.IOException
import java.io.InputStream

class TransferRepositoryTest {
    @Test fun filenameAndCacheStayUnderTransfers() {
        val item = TransferItemDto(id = "tx_1", filename = "../../\\秘密:文件?.jpg")
        assertEquals(File("cache/transfers/tx_1_秘密_文件_.jpg"), transferCacheFile(File("cache"), item))
        assertEquals("file", safeFilename(".."))
        assertEquals("file", safeFilename("folder/"))
        val long = safeFilename("图".repeat(150) + ".png")
        assertTrue(long.endsWith(".png") && long.toByteArray().size <= 126)
        assertThrows(IllegalArgumentException::class.java) {
            transferCacheFile(File("cache"), item.copy(id = "../bad"))
        }
    }

    @Test fun mimePrefersProviderThenExtension() {
        assertEquals("image/jpeg", transferMime("file.png", "image/jpeg"))
        assertEquals("image/png", transferMime("照片.PNG", null))
        assertEquals("video/mp4", transferMime("movie.MP4", "application/octet-stream"))
        assertEquals("application/octet-stream", transferMime("file", null))
    }

    @Test fun candidatesPreferIpv4ReplaceUdpPortAndDeduplicate() {
        val node = NodeDto(lanAddrs = listOf("[fd00::1]:18913", "192.168.1.2:9000", "192.168.1.2", ""))
        assertEquals(listOf("http://192.168.1.2:18914", "http://[fd00::1]:18914"), lanCandidates(node))
        assertEquals("http://192.168.1.2:20001", lanCandidates(node.copy(transferPort = 20001)).first())
        assertEquals(lanCandidates(node), lanCandidates(node.copy(transferPort = -1)))
        assertTrue(lanCandidates(node.copy(transferPort = 65536)).isEmpty())
    }

    @Test fun probeRetriesThenCachesOnlyForTheSameNodeAndThirtySeconds() {
        var now = 0L
        val cache = LanEndpointCache { now }
        val node = NodeDto(id = "n", lanToken = "test", lanAddrs = listOf("10.0.0.1", "10.0.0.2"))
        val calls = mutableListOf<String>()
        val selected = cache.select(node) {
            calls.add(it)
            if (calls.size == 1) throw IOException()
            true
        }
        assertEquals(lanCandidates(node), calls)
        assertEquals("http://10.0.0.2:18914", selected)
        now = 29_999_999_999L
        assertEquals(selected, cache.select(node) { error("unexpected probe") })
        assertNull(cache.select(node.copy(id = "other")) { false })
        assertNull(cache.select(node.copy(lanToken = "")) { error("missing token") })
        now++
        assertEquals("http://10.0.0.1:18914", cache.select(node) { true })
        cache.invalidate(node.id)
        assertNull(cache.select(node) { false })
    }

    @Test fun uploadAndDownloadPreservePrefixAndEncodeParameters() {
        val filename = "合照 +&?#.png"
        val cloud = uploadEndpoint("https://example.org/visor/", "n&1", filename, "image/png", 2)
        assertEquals("/visor/api/v1/transfers", cloud.encodedPath)
        assertEquals(filename, cloud.queryParameter("filename"))
        assertEquals("n&1", cloud.queryParameter("node_id"))
        assertEquals("2", cloud.queryParameter("batch_count"))
        assertEquals("android", cloud.queryParameter("source_device"))
        assertEquals("phone_to_mac", cloud.queryParameter("direction"))
        val lan = uploadEndpoint("http://192.168.1.2:18914", null, filename, "image/png", 2)
        assertEquals("/lan/transfer/upload", lan.encodedPath)
        assertEquals("2", lan.queryParameter("batch_count"))
        assertEquals("image/png", lan.queryParameter("mime_type"))
        assertEquals("https://example.org/visor/api/v1/transfers/t1/download",
            transferDownloadEndpoint("https://example.org/visor/", "t1"))
    }

    @Test fun streamReportsCumulativeChunksAndRejectsTruncation() {
        val bytes = ByteArray(131075) { it.toByte() }
        val result = java.io.ByteArrayOutputStream()
        val progress = mutableListOf<Long>()
        copyTransfer(bytes.inputStream(), bytes.size.toLong(), result::write) { n, total ->
            assertEquals(bytes.size.toLong(), total)
            progress.add(n)
        }
        assertArrayEquals(bytes, result.toByteArray())
        assertEquals(listOf(65536L, 131072L, 131075L), progress)
        assertThrows(IOException::class.java) {
            copyTransfer(bytes.inputStream(), 131076L, { _, _, _ -> }, { _, _ -> })
        }
    }

    @Test fun unknownLengthEnforcesLimitBeforeWritingOverflowChunk() {
        assertEquals(209715200L, MAX_TRANSFER_BYTES)
        val source = object : InputStream() {
            override fun read(): Int = error("expected a bounded bulk read")
            override fun read(b: ByteArray, off: Int, len: Int) = len
        }
        var written = 0L
        assertThrows(IllegalArgumentException::class.java) {
            copyTransfer(source, -1L, { _, _, count -> written += count }) { _, total -> assertEquals(-1L, total) }
        }
        assertEquals(MAX_TRANSFER_BYTES, written)
        assertThrows(IllegalArgumentException::class.java) {
            copyTransfer(source, MAX_TRANSFER_BYTES + 1, { _, _, _ -> fail() }, { _, _ -> })
        }
    }

    @Test fun clipboardSkipsRecentLocalAndRemoteHashes() {
        val hash = java.util.UUID.randomUUID().toString()
        assertFalse(ClipboardSyncHelper.shouldSkipAutoPush(hash))
        ClipboardSyncHelper.markPushed(hash)
        assertTrue(ClipboardSyncHelper.shouldSkipAutoPush(hash))
        ClipboardSyncHelper.markWrittenFromRemote("remote-$hash")
        assertTrue(ClipboardSyncHelper.shouldSkipAutoPush("remote-$hash"))
    }

    @Test fun acceptsDirectAndWrappedResponsesButNotAnEmptySuccess() {
        val gson = Gson()
        val direct = """{"id":"t-1","filename":"a.png"}"""
        assertEquals(parseTransferItem(gson, direct), parseTransferItem(gson, """{"item":$direct}"""))
        assertThrows(IllegalArgumentException::class.java) { parseTransferItem(gson, "{}") }
    }

    @Test fun goTransferFieldsRoundTrip() {
        val json = """{"items":[{"id":"tx","node_id":"n","direction":"mac_to_phone",
            "filename":"a.mp4","mime_type":"video/mp4","size_bytes":123,"sha256":"abc",
            "source_device":"mac","lan_path":"/lan/a","cloud_ready":true,"download_url":"/d",
            "local_path":"/local","created_at":1780000000000,"expires_at":1780086400000}]}"""
        val item = Gson().fromJson(json, TransferListRespDto::class.java).items.single()
        assertEquals(TransferItemDto("tx", "n", "mac_to_phone", "a.mp4", "video/mp4", 123L,
            "abc", "mac", "/lan/a", true, "/d", "/local", 1780000000000L, 1780086400000L), item)
        assertEquals(20001, Gson().fromJson("""{"transfer_port":20001}""", NodeDto::class.java).transferPort)
    }
}
