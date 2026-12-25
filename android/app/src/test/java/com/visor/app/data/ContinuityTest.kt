package com.visor.app.data

import org.junit.Assert.*
import org.junit.Test

class ContinuityTest {
    @Test fun links() {
        assertEquals("https://example.org/a(b)", firstWebUrl("分享「https://example.org/a(b))。」复制口令"))
        assertEquals("http://example.com/a?q=b", firstWebUrl("标题 http://example.com/a?q=b， https://second.org"))
        listOf("file:///tmp/foo", "javascript:https://evil", "--https://evil", "x://https://evil",
            "https://user@host", "http://-bad.com", "https://x:99999", "http:///oops").forEach { assertNull(firstWebUrl(it)) }
    }

    @Test fun screenshots() {
        assertTrue(isScreenshot("DCIM/Screenshots/1.jpg", 10, false))
        assertTrue(isScreenshot("Pictures/截屏.png", 0, false))
        assertFalse(isScreenshot("Screenshot", 11, false))
        assertFalse(isScreenshot("Screenshot", 1, true))
        assertFalse(isScreenshot("Camera/photo.jpg", 1, false))
        val seen = ScreenshotDedup()
        assertTrue(seen.accept("a", "1", 0))
        assertFalse(seen.accept("b", "1", 1))
        assertFalse(seen.accept("a", "2", 2))
        assertTrue(seen.accept("a", "1", 15))
    }

    @Test fun intentInputs() {
        val streams = listOf("file:///a", "content://a", "content://b", "content://b")
        assertEquals(DropInput("原文", listOf("content://a")), parseDrop("android.intent.action.SEND", "原文", null, streams))
        assertEquals(2, parseDrop("android.intent.action.SEND_MULTIPLE", null, null, streams).streams.size)
        assertEquals(DropInput("选词", emptyList()), parseDrop("android.intent.action.PROCESS_TEXT", null, "选词", streams))
        assertNull(parseDrop("other", "foo", null, streams).text)
    }

    @Test fun onlineTargetFallback() {
        val a = NodeDto(id = "a", status = "idle")
        val b = NodeDto(id = "b", status = "busy")
        val nodes = listOf(NodeDto(id = "old", status = "offline"), a, b)
        for (selected in listOf(null, "", "old", "missing")) assertEquals(a, resolveDropNode(nodes, selected))
        assertEquals(b, resolveDropNode(nodes, "b"))
        assertEquals("暂无在线 Mac", runCatching { resolveDropNode(nodes.take(1), "old") }.exceptionOrNull()?.message)
    }
}
