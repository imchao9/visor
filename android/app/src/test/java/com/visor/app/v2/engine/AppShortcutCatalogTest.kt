package com.visor.app.v2.engine

import org.junit.Assert.*
import org.junit.Test

class AppShortcutCatalogTest {
    @Test fun resolvesAntigravityAndMajorApps() {
        val agy = AppShortcutCatalog.resolve("com.google.antigravity", "Antigravity")
        assertEquals("antigravity", agy.id)
        assertEquals("Antigravity", agy.displayName)
        assertTrue(agy.actions.any { it.combo == "return" })
        assertTrue(agy.actions.any { it.combo == "shift+cmd+[" })
        assertTrue(agy.actions.any { it.combo == "ctrl+-" })
        assertEquals("ctrl+-", AppShortcutCatalog.backActionFor("com.google.antigravity", "Antigravity").combo)
        assertEquals("cmd+[", AppShortcutCatalog.backActionFor("com.google.Chrome", "Chrome").combo)
        assertEquals("escape", AppShortcutCatalog.backActionFor("com.apple.finder", "Finder").combo)

        val gpt = AppShortcutCatalog.resolve("com.openai.codex", "ChatGPT")
        assertEquals("chatgpt", gpt.id)
        assertTrue(gpt.actions.any { it.combo == "cmd+n" })

        val chrome = AppShortcutCatalog.resolve("com.google.Chrome", "Google Chrome")
        assertEquals("browser", chrome.id)
        assertTrue(chrome.actions.any { it.combo == "cmd+t" })

        val warp = AppShortcutCatalog.resolve("dev.warp.Warp-Stable", "Warp")
        assertEquals("terminal", warp.id)
        assertTrue(warp.actions.any { it.combo == "ctrl+c" })

        val fallback = AppShortcutCatalog.resolve("com.apple.finder", "Finder")
        assertEquals("general", fallback.id)
        assertEquals("Finder", fallback.displayName)
    }
}
