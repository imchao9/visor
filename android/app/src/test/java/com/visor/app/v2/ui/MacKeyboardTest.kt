package com.visor.app.v2.ui

import com.visor.app.data.ComputerUseActionDto
import com.visor.app.v2.engine.KeyboardDelivery
import com.visor.app.v2.engine.GestureInputController
import com.visor.app.v2.engine.VisorV2UiState
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.*
import org.junit.Test

class MacKeyboardTest {
    private val keys = macRows.flatten()
    private fun key(id: String) = keys.first { it.id == id }

    @Test fun ansiRowsAndRepeatKeys() {
        val rows = listOf(
            listOf("escape") + (1..12).map { "f$it" } + listOf("del"),
            "`1234567890-=".map { it.toString() } + "backspace",
            listOf("tab") + "qwertyuiop[]\\".map { it.toString() },
            listOf("caps") + "asdfghjkl;'".map { it.toString() } + "return",
            listOf("shift") + "zxcvbnm,./".map { it.toString() } + "shift",
            listOf("fn","ctrl","alt","cmd","space","cmd","alt","left","up","down","right")
        )
        assertEquals(rows, macRows.map { row -> row.map { it.id } })
        assertEquals(78, keys.size)
        assertEquals(setOf("backspace","del","space","left","up","down","right"),
            keys.filter { it.repeatable }.map { it.id }.toSet())
    }

    @Test fun shiftedSymbolsAndCapsMatchWire() {
        val off = MacModifiers()
        val shift = off.press("shift", 0)
        val caps = off.press("caps", 0)
        val both = caps.press("shift", 1)
        val printable = keys.filter { it.shifted != null }
        assertEquals("~!@#$%^&*()_+QWERTYUIOP{}|ASDFGHJKL:\"ZXCVBNM<>?",
            printable.joinToString("") { shift.face(it) })
        assertEquals((33..126).map { it.toChar().toString() }.toSet(),
            printable.flatMap { listOf(off.face(it), shift.face(it)) }.toSet())
        for (k in printable) {
            assertEquals(listOf(k.id), off.chord(k))
            assertEquals(listOf("shift", k.id), shift.chord(k))
            assertEquals(if (k.letter) shift.face(k) else k.id, caps.face(k))
            assertEquals(if (k.letter) off.chord(k) else shift.chord(k), both.chord(k))
        }
        assertEquals("a", caps.press("caps", 2).face(key("a")))
        assertEquals(listOf("shift","="), shift.chord(key("=")))
    }

    @Test fun oneShotLockAndRelease() {
        for (id in MacModifiers.modifiers) {
            val once = MacModifiers().press(id, 100)
            assertEquals(KeyMode.Once, once.mode(id))
            assertEquals(KeyMode.Off, once.press("a", 160).mode(id))
            assertEquals(KeyMode.Off, once.press(id, 401).mode(id))
            val lock = once.press(id, 400)
            assertEquals(KeyMode.Locked, lock.press("a", 440).mode(id))
            assertEquals(KeyMode.Off, lock.press(id, 450).mode(id))
            assertEquals(KeyMode.Off, lock.press("wake", 450).mode(id))
        }
        val cmd = MacModifiers().press("cmd", 2)
        assertEquals(listOf("cmd","space"), cmd.chord(key("space")))
        assertEquals(listOf("ctrl","cmd","q"), cmd.press("ctrl", 4).chord(key("q")))
        assertEquals(listOf("alt","cmd","escape"), cmd.press("alt", 4).chord(key("escape")))
        assertEquals(listOf("ctrl","c"), MacModifiers().press("ctrl", 0).chord(key("c")))
        assertEquals(listOf("cmd","v"), cmd.press("cmd", 4).press("shift", 6).press("a", 7).chord(key("v")))
    }

    @Test fun lostPacketDoesNotLetReturnOvertakeInput() {
        val delivery = KeyboardDelivery()
        val sent = mutableListOf<Int>()
        assertTrue(delivery.deliver(10) {
            sent += 10
            delivery.acknowledge(if (sent.size == 1) 9 else 10)
        })
        assertTrue(delivery.deliver(11) { sent += 11; delivery.acknowledge(11) })
        assertEquals(listOf(10,10,11), sent)
        val ticket = delivery.generation
        val start = System.nanoTime()
        var errors = 0
        assertFalse(delivery.deliver(12, onTimeout = { errors++ }) { delivery.acknowledge(11) })
        assertEquals(1, errors)
        assertTrue(System.nanoTime() - start >= 1_100_000_000L)
        assertNotEquals(ticket, delivery.generation)
        assertFalse(delivery.reset(ticket))
        assertFalse(delivery.deliver(13, ticket) { fail("stale Return") })
    }

    @Test fun resetCancelsFlightAndLateAck() {
        val delivery = KeyboardDelivery()
        val ticket = delivery.generation
        var sends = 0
        assertFalse(delivery.deliver(1, ticket) {
            sends++
            delivery.reset()
        })
        assertEquals(1, sends)
        assertFalse(delivery.reset(ticket))
        assertTrue(delivery.deliver(2) {
            sends++
            delivery.acknowledge(if (sends == 2) 1 else 2)
        })
        assertEquals(3, sends)
    }

    @Test fun gestureTransportAndFittedVideo() {
        val actions = mutableListOf<ComputerUseActionDto>()
        val state = MutableStateFlow(VisorV2UiState(serverUrl = "", desktopWidth = 1600, desktopHeight = 1000,
            fillScreen = true, zoomScale = 2f, zoomPanX = 30f))
        val g = GestureInputController(state) { actions.add(it) }
        g.wakeScreen()
        g.onMacChord(listOf("shift","="))
        g.onKeyPress("+")
        g.onTextInput(" Aa!+ ")
        g.onKeyPress("return")
        assertEquals(listOf("wake_screen","press_key","press_key","type","hotkey"), actions.map { it.action })
        assertEquals(listOf("shift","="), actions[1].keys)
        assertEquals(listOf("+"), actions[2].keys)
        assertEquals(" Aa!+ ", actions[3].text)
        g.onTextInput("x".repeat(1025), enter = true)
        assertEquals(listOf("type", "type_enter"), actions.takeLast(2).map { it.action })
        assertEquals(listOf("return"), actions[4].keys)
        assertEquals(0.5f to 0.5f, g.screenToDesktopNorm(360f,90f,720f,180f,fit = true))
        assertNull(g.screenToDesktopNorm(20f,90f,720f,180f,fit = true))
        assertEquals(2f, state.value.zoomScale)
    }
}
