package com.visor.app.v2.engine

import java.nio.ByteBuffer

object StreamProtocol {
    data class Ack(
        val display: Int, val width: Int, val height: Int, val codec: String,
        val audio: Boolean, val fec: Boolean, val mic: Boolean, val vd: Boolean,
        val inAck: Boolean, val v2: Boolean, val abr: Boolean = false, val opus: Boolean = false
    )

    fun hello(token: String, display: Int, fps: Int, bitrateKbps: Int, maxWidth: Int,
              codec: String, audio: Boolean, fec: Boolean, vd: String, opus: Boolean = true) =
        "HELLO $token $display $fps $bitrateKbps $maxWidth codec=$codec " +
            "audio=${if (audio) 1 else 0} fec=${if (fec) 1 else 0} vd=$vd abr=1 opus=${if (audio && opus) 1 else 0}"

    fun parseAck(line: String): Ack? {
        val fields = line.trim().split(Regex("\\s+"))
        if (fields.size < 4 || fields[0] != "ACK") return null
        val display = fields[1].toIntOrNull()?.takeIf { it in 1..255 } ?: return null
        val w = fields[2].toIntOrNull()?.takeIf { it in 1..16384 } ?: return null
        val h = fields[3].toIntOrNull()?.takeIf { it in 1..16384 } ?: return null
        val codec = fields.firstOrNull { it.startsWith("CODEC=") }?.substringAfter('=') ?: "h264"
        if (codec != "hevc" && codec != "h264") return null
        return Ack(display, w, h, codec, "AUDIO=1" in fields, "FEC=1" in fields,
            "MIC=1" in fields, "VD=1" in fields, "INACK" in fields, "V2" in fields, "ABR=1" in fields, "OPUS=1" in fields)
    }

    fun bitrate(token: String, kbps: Int) = "BITRATE $token $kbps".toByteArray()

    fun ping(token: String, clientMs: Long) = "PING $token $clientMs"
    fun pongRtt(line: String, nowMs: Long, sentMs: Long): Int? {
        if (line != "PONG $sentMs" && line != "PONG") return null
        return (nowMs - sentMs).takeIf { it in 0..Int.MAX_VALUE.toLong() }?.toInt()
    }

    fun skydive(token: String, command: String): String {
        val verb = command.substringBefore(' ')
        val op = verb.substringBefore('@')
        val arg = command.substringAfter(' ', "")
        val engines = setOf("mini", "openai")
        require('@' !in verb || verb.substringAfter('@') in engines)
        require(command.none { it == '\r' || it == '\n' || it == '\u0000' })
        require(when (op) {
            "ENGINE" -> verb == op && arg in engines
            "QUERY" -> command == op
            "TEXT" -> arg.isNotBlank() && arg.toByteArray().size <= 8000
            "START", "STOP", "TOGGLE" -> command == verb
            else -> false
        }) { "指令无效或超过 8000 字节" }
        return "SKYDIVE $token $command"
    }

    fun skydiveAck(line: String) = line.takeIf { it.startsWith("SKYDIVE_ACK ") }
        ?.substringAfter(' ')?.trim()?.takeIf { it.isNotEmpty() }

    fun transport(ip: String): String {
        val octets = ip.split('.').map { it.toIntOrNull() ?: return "DIRECT" }
        if (octets.size != 4 || octets.any { it !in 0..255 }) return "DIRECT"
        val (a, b) = octets
        return when {
            a == 100 && b in 64..127 -> "TAILSCALE"
            a == 10 || a == 172 && b in 16..31 || a == 192 && b == 168 -> "LAN"
            else -> "DIRECT"
        }
    }
}

/** Single receiver thread. Parity can precede data, but only INST supplies the frame count. */
class FecFrameAssembler(private val onPli: () -> Unit = {}) {
    data class Frame(val id: Int, val bytes: ByteArray, val key: Boolean, val display: Int)
    private data class Group(val start: Int, val size: Int, val xorLength: Int, val bytes: ByteArray)
    private class Slot(val born: Long) {
        var progress = born
        var count = 0
        var display = 1
        var key = false
        var memory = 0
        val parts = HashMap<Int, ByteArray>()
        val groups = HashMap<Int, Group>()
        val byPart = HashMap<Int, Group>()
    }

    private val slots = linkedMapOf<Int, Slot>()
    private var last: Int? = null
    var fecRecoveredCount = 0
        private set

    fun expire(nowMs: Long) {
        val iterator = slots.iterator()
        while (iterator.hasNext()) {
            val entry = iterator.next()
            val slot = entry.value
            // Large IDRs may take >65 ms on the wire. Only valid new fragments
            // extend their deadline. A stalled frame still requests PLI after 65 ms.
            val since = if (slot.key && slot.count > 256) slot.progress else slot.born
            if (nowMs - since >= 65 || nowMs - slot.born >= 1000) {
                if (last == null || entry.key - last!! > 0) last = entry.key
                iterator.remove()
                onPli()
            }
        }
    }

    fun accept(packet: ByteArray, nowMs: Long, length: Int = packet.size): Frame? {
        expire(nowMs)
        if (length !in 14..minOf(packet.size, 8192)) return null
        val b = ByteBuffer.wrap(packet, 0, length)
        val legacy = b.getShort(0).toInt() == 0x4948
        val magic = b.int
        val fec = magic == 0x49464543
        if (legacy) b.position(2)
        else if ((!fec && magic != 0x494e5354) || length == 14) return null
        val id = b.int
        if (last?.let { id - it <= 0 } == true) return null
        val index = b.short.toInt() and 65535
        val n = if (fec) b.get().toInt() and 255 else b.short.toInt() and 65535
        val flags = b.get().toInt()
        val field = if (legacy || fec) b.short.toInt() and 65535 else b.get().toInt() and 255
        if (n !in 1..4096 || (if (fec) index + n > 4096 else index >= n)) return null
        val slot = slots.getOrPut(id) {
            if (slots.size >= 6) {
                val oldest = slots.keys.first()
                slots.remove(oldest)
                if (last == null || oldest - last!! > 0) last = oldest
                onPli()
            }
            Slot(nowMs)
        }
        if (fec && index in slot.groups || !fec && index in slot.parts) return null
        if (slot.memory + b.remaining() > 8 * 1024 * 1024) {
            slots.remove(id)
            onPli()
            return null
        }
        slot.memory += b.remaining()
        val data = packet.copyOfRange(b.position(), length)
        val firstData = !fec && slot.count == 0
        if (fec) {
            val group = Group(index, n, field, data)
            slot.groups[index] = group
            for (i in index until index + n) slot.byPart[i] = group
            // A singleton first group is a complete one-fragment AU on Slice 1.
            if (slot.count == 0 && index == 0 && n == 1) {
                slot.count = 1
                slot.key = flags and 1 != 0
            }
        } else {
            if (slot.count != 0 && (slot.count != n || slot.display != field)) return null
            slot.count = n
            slot.display = field
            slot.key = flags and 1 != 0
            slot.parts[index] = data
        }
        slot.progress = nowMs
        if (slot.count == 0) return null
        // Revisit all early parity on the first INST only.
        if (firstData) slot.groups.values.forEach { recover(slot, it) }
        else slot.byPart[index]?.let { recover(slot, it) }
        if (slot.parts.size != slot.count) return null
        val frame = ByteBuffer.allocate(slot.parts.values.sumOf { it.size })
        repeat(slot.count) { frame.put(slot.parts.getValue(it)) }
        last = id
        val obsolete = slots.keys.filter { it - id <= 0 }
        obsolete.forEach { slots.remove(it) }
        if (!slot.key && obsolete.size > 1) onPli()
        return Frame(id, frame.array(), slot.key, slot.display)
    }

    private fun recover(slot: Slot, group: Group) {
        if (group.start + group.size > slot.count) return
        var missing = -1
        var size = group.xorLength
        val range = group.start until group.start + group.size
        for (i in range) {
            val part = slot.parts[i]
            if (part == null) {
                if (missing >= 0) return
                missing = i
            } else {
                if (part.size > group.bytes.size) return
                size = size xor part.size
            }
        }
        if (missing < 0 || size !in 1..group.bytes.size) return
        val result = group.bytes.copyOf(size)
        for (i in range) {
            val part = slot.parts[i] ?: continue
            for (j in 0 until minOf(size, part.size)) {
                result[j] = (result[j].toInt() xor part[j].toInt()).toByte()
            }
        }
        slot.parts[missing] = result
        fecRecoveredCount++
    }
}
