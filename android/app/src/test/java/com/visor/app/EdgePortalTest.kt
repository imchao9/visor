package com.visor.app

import com.visor.app.v2.engine.StreamProtocol
import org.junit.Assert.*
import org.junit.Test

class EdgePortalTest {
    @Test fun overlayFlagsNeverBlockSystemScreenshots() {
        val flags = portalOverlayFlags()
        assertEquals(0, flags and android.view.WindowManager.LayoutParams.FLAG_SECURE)
    }

    @Test fun hiddenWinsAndDropResets() {
        assertEquals(PortalMode.HIDDEN, portalMode(true, false, true, true))
        assertEquals(PortalMode.HIDDEN, portalMode(false, true, false, true))
        assertEquals(PortalMode.DROP, portalMode(false, false, true, true))
        assertEquals(PortalMode.SHELF, portalMode(false, false, false, true))
        assertEquals(PortalMode.BAR, portalMode(false, false, false, false))
    }

    @Test fun dropFiltersUrisAndKeepsUnicode() {
        assertNull(portalDrop(emptyList(), listOf("file:///x", "http://example.org")))
        val input = portalDrop(listOf("中文", "A"), listOf("content://test/a", "content://test/a"))!!
        assertEquals("中文\nA", input.text)
        assertEquals(listOf("content://test/a"), input.streams)
    }

    @Test fun savedMacScreenshotDoesNotBounceBack() {
        assertFalse(com.visor.app.data.isScreenshot("Pictures/Visor/Screenshot.png", 1, false))
        assertTrue(com.visor.app.data.isScreenshot("Pictures/Screenshots/Screenshot.png", 1, false))
    }

    @Test fun dualEngineWireFormat() {
        for (engine in listOf("mini", "openai")) {
            for (cmd in listOf("ENGINE $engine", "TEXT@$engine 打开 Terminal 🧪", "START@$engine", "TOGGLE@$engine")) {
                assertEquals("SKYDIVE fixture $cmd", StreamProtocol.skydive("fixture", cmd))
            }
        }
        for (bad in listOf("TEXT@other a", "ENGINE bad", "TEXT@mini ", "TEXT x\nSTOP", "TEXT " + "中".repeat(2700))) {
            assertTrue(runCatching { StreamProtocol.skydive("fixture", bad) }.isFailure)
        }
    }
}
