package com.visor.app.data

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteGestureCatalogTest {

    @Test
    fun defaultConfigHasValidBindableActions() {
        val cfg = RemoteGestureConfig()
        val keys = RemoteGestureCatalog.bindableActions.map { it.key }.toSet()
        assertTrue(cfg.gesturesEnabled)
        assertTrue(cfg.threeFingerEnabled)
        assertTrue(cfg.twoFingerOmniScroll)
        assertTrue(cfg.twoFingerTapRightClick)
        assertTrue(cfg.doubleTapDragEnabled)
        assertTrue(cfg.threeFingerUp in keys)
        assertTrue(cfg.threeFingerDown in keys)
        assertTrue(cfg.threeFingerLeft in keys)
        assertTrue(cfg.threeFingerRight in keys)
        assertTrue(cfg.threeFingerTap in keys)
    }

    @Test
    fun toMacActionMapsNativeAndHotkeyActions() {
        val mc = RemoteGestureCatalog.toMacAction("mission_control", 2)
        assertNotNull(mc)
        assertEquals("mission_control", mc!!.action)
        assertEquals(2, mc.display)

        val spaceNext = RemoteGestureCatalog.toMacAction("space_next", 1)
        assertNotNull(spaceNext)
        assertEquals("hotkey", spaceNext!!.action)
        assertEquals(listOf("ctrl", "right"), spaceNext.keys)

        val spotlight = RemoteGestureCatalog.toMacAction("spotlight", 1)
        assertNotNull(spotlight)
        assertEquals(listOf("cmd", "space"), spotlight!!.keys)

        // Local UI actions must return null (handled directly in Compose)
        assertNull(RemoteGestureCatalog.toMacAction("toggle_keyboard", 1))
        assertNull(RemoteGestureCatalog.toMacAction("switch_display", 1))
        assertNull(RemoteGestureCatalog.toMacAction("none", 1))
    }

    @Test
    fun labelForActionCoversTelemetryKeys() {
        assertEquals("左右横向滚屏", RemoteGestureCatalog.labelForAction("scroll_h"))
        assertEquals("双击按住拖拽", RemoteGestureCatalog.labelForAction("double_tap_drag"))
        assertEquals("右键点击", RemoteGestureCatalog.labelForAction("right_click"))
    }
}
