package com.visor.app.v2.engine

import com.visor.app.data.NodeDto
import com.visor.app.data.WakeTarget
import org.junit.Assert.*
import org.junit.Test

class FerryTest {
    private fun ByteArray.hex() = joinToString("") { "%02x".format(it) }

    @Test fun interoperableAead() {
        val salt = ByteArray(32) { it.toByte() }
        assertEquals("f070944149ca511f9d0d0c805134f71f8fb864a84d29f8624e0d2d5556d57086",
            SecureWire.key("fixture", "c2s", salt).hex())
        val a = SecureWire("fixture", salt)
        val b = SecureWire("fixture", salt, false)
        val data = a.seal("INPUT 42".toByteArray())
        assertEquals("4947303149101112131415161718191a1b1c1d1e1f000000000000000172e47075079534eb170cbafde9420c7a5a7daab057b792e4", data.hex())
        assertNull(a.open(data))
        for (i in data.indices) {
            val altered = data.clone()
            altered[i] = (altered[i].toInt() xor 1).toByte()
            assertNull(b.open(altered))
        }
        assertEquals("second", String(b.open(a.seal("second".toByteArray()))!!))
        assertEquals("INPUT 42", String(b.open(data)!!))
        assertNull(b.open(data))
        val old = a.seal(data)
        repeat(64) { assertNotNull(b.open(a.seal(data))) }
        assertNull(b.open(old))
    }

    @Test fun magicAndCache() {
        val target = WakeTarget("02:01:02:03:04:05", "192.168.2.12", "192.168.3.255")
        val data = Wake.packet(target.mac)
        assertEquals(102, data.size)
        assertEquals("ff".repeat(6) + "020102030405".repeat(16), data.hex())
        for (bad in listOf("01:01:02:03:04:05", "00:00:00:00:00:00", "ab")) {
            assertFalse(Wake.valid(target.copy(mac = bad)))
        }
        val node = NodeDto(id = "a", name = "Mac", lanToken = "fixture", wakeTargets = listOf(target))
        val encoded = Wake.encode(node)
        assertFalse(encoded.contains("fixture"))
        assertEquals(node.copy(lanToken = ""), Wake.decode(encoded))
    }
}
