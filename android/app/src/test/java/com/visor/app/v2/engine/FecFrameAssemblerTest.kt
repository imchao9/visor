package com.visor.app.v2.engine

import java.nio.ByteBuffer
import org.junit.Assert.*
import org.junit.Test

class FecFrameAssemblerTest {
    @Test fun twoMiBIdrSpansSlowNetworkAndShortCodecBuffers() {
        val au = ByteArray(2 * 1024 * 1024) { (it * 7).toByte() }
        val count = (au.size + 1179) / 1180
        val assembler = FecFrameAssembler { fail("premature expiry") }
        var frame: FecFrameAssembler.Frame? = null
        repeat(count) { i ->
            val len = minOf(1180, au.size - 1180 * i)
            val packet = ByteBuffer.allocate(14 + len).putInt(0x494e5354).putInt(1)
                .putShort(i.toShort()).putShort(count.toShort()).put(3).put(1)
                .put(au, i * 1180, len).array()
            frame = assembler.accept(packet, i * 500L / count)
        }
        val idr = checkNotNull(frame)
        assertTrue(idr.key)
        assertArrayEquals(au, idr.bytes)
        val out = ByteBuffer.allocate(au.size)
        assertTrue(submitAccessUnit(idr.bytes, true, { 256 * 1024 - 1 }) { offset, count, partial ->
            assertEquals(offset + count < au.size, partial)
            out.put(idr.bytes, offset, count)
        })
        assertArrayEquals(au, out.array())
        assertFalse(submitAccessUnit(au, true, { 0 }) { _, _, _ -> fail() })
        assertTrue(runCatching {
            submitAccessUnit(au, true, { if (it == 0) 1 else 0 }) { _, _, _ -> }
        }.isFailure)
    }

    @Test fun unsupportedPartialAndEmptyNeverReachCodecOrAdvanceReference() {
        val chain = ReferenceChainGuard()
        var submissions = 0
        var acquisitions = 0
        var requests = 0
        var rate = 32000
        val abr = BitrateController()
        fun submit(id: Int, size: Int) {
            val complete = submitAccessUnit(ByteArray(size), false, { acquisitions++; 1024 }) { _, count, partial ->
                assertFalse(partial)
                assertEquals(size, count)
                submissions++
            }
            chain.finish(id, complete) {
                requests++
                rate = abr.next(rate, 32000, 0, 1f, id * 200L)
            }
        }
        chain.submitted(1)
        submit(2, 2 * 1024 * 1024)
        assertFalse(chain.accepts(3, false))
        assertEquals(20800, rate)
        submit(4, 0)
        assertFalse(chain.accepts(5, false))
        assertEquals(1, acquisitions)
        assertEquals(0, submissions)
        assertEquals(2, requests)
        assertTrue(chain.accepts(6, true))
        submit(6, 1024)
        assertEquals(1, submissions)
        assertTrue(chain.accepts(7, false))
    }

    private val parts = List(7) { i -> ByteArray(if (i == 6) 13 else 1180) { (it + i).toByte() } }
    private val expected = parts.fold(byteArrayOf()) { all, part -> all + part }

    private fun data(i: Int, id: Int = 9, count: Int = 7) =
        ByteBuffer.allocate(14 + parts[i].size).putInt(0x494e5354).putInt(id)
            .putShort(i.toShort()).putShort(count.toShort()).put(3).put(1).put(parts[i]).array()

    private fun parity(start: Int): ByteArray {
        val group = parts.drop(start).take(4)
        val xor = ByteArray(group.maxOf { it.size })
        var length = 0
        for (part in group) {
            length = length xor part.size
            for (i in part.indices) xor[i] = (xor[i].toInt() xor part[i].toInt()).toByte()
        }
        return ByteBuffer.allocate(14 + xor.size).putInt(0x49464543).putInt(9)
            .putShort(start.toShort()).put(group.size.toByte()).put(3).putShort(length.toShort()).put(xor).array()
    }

    @Test fun authenticatedRecoveryForEveryLoss() {
        for (lost in parts.indices) {
            val a = FecFrameAssembler()
            val tx = SecureWire("fixture", ByteArray(32), false)
            val rx = SecureWire("fixture", ByteArray(32))
            for (i in parts.indices) {
                val packet = tx.seal(data(i))
                if (i != lost) assertNull(a.accept(rx.open(packet)!!, 0))
            }
            val recovery = tx.seal(parity(lost / 4 * 4))
            assertArrayEquals(expected, a.accept(rx.open(recovery)!!, 1)!!.bytes)
            assertNull(rx.open(recovery))
        }
    }

    @Test fun reorderedAndDuplicate() {
        val a = FecFrameAssembler()
        for (i in listOf(6, 5, 5, 4, 2, 1, 0)) assertNull(a.accept(data(i), 1))
        val frame = a.accept(data(3), 2)!!
        assertArrayEquals(expected, frame.bytes)
        assertTrue(frame.key)
        assertNull(a.accept(parity(4), 3))
        assertEquals(0, a.fecRecoveredCount)
    }

    @Test fun shortTailRecoveredImmediately() {
        val a = FecFrameAssembler()
        repeat(6) { assertNull(a.accept(data(it), 0)) }
        assertArrayEquals(expected, a.accept(parity(4), 0)!!.bytes)
        assertEquals(1, a.fecRecoveredCount)
    }

    @Test fun parityFirstAndMultipleGroups() {
        val a = FecFrameAssembler()
        a.accept(parity(4), 0)
        a.accept(parity(0), 0)
        for (i in listOf(0, 2, 4, 6)) assertNull(a.accept(data(i), 0))
        assertArrayEquals(expected, a.accept(data(3), 0)!!.bytes)
        assertEquals(2, a.fecRecoveredCount)
    }

    @Test fun twoMissingExpireAt65WithoutFurtherPackets() {
        var requests = 0
        val a = FecFrameAssembler { requests++ }
        a.accept(data(1), 5)
        a.accept(data(3), 5)
        a.accept(parity(0), 5)
        a.expire(69)
        assertEquals(0, requests)
        a.expire(70)
        a.expire(71)
        assertNull(a.accept(data(0, count = 1), 72))
        assertEquals(1, requests)
        assertEquals(0, a.fecRecoveredCount)
    }

    @Test fun malformedAndOversizedFrames() {
        val a = FecFrameAssembler()
        assertNull(a.accept(data(0, count = 65535), 0))
        assertNull(a.accept(data(0).copyOf(9000), 0))
        for (n in 0..14) assertNull(a.accept(data(0), 0, n))
        assertNull(a.accept(parity(0).apply { this[10] = 0 }, 1))
        assertArrayEquals(parts[0], a.accept(data(0, count = 1), 2)!!.bytes)
    }

    @Test fun parityAloneForSingleton() {
        val p = ByteBuffer.allocate(17).putInt(0x49464543).putInt(7).putShort(0)
            .put(1).put(3).putShort(3).put(byteArrayOf(1,2,3)).array()
        val a = FecFrameAssembler()
        assertArrayEquals(byteArrayOf(1,2,3), a.accept(p, 0)!!.bytes)
        assertEquals(1, a.fecRecoveredCount)
    }

    @Test fun legacyAndUnsignedWrap() {
        val a = FecFrameAssembler()
        val ih = ByteBuffer.allocate(14).putShort(0x4948).putInt(-1).putShort(0).putShort(1)
            .put(1).putShort(2).put(42).array()
        assertEquals(2, a.accept(ih, 0)!!.display)
        assertNotNull(a.accept(data(0, 0, 1), 1))
        assertNull(a.accept(ih, 2))
    }
}
