package com.visor.app.v2.engine

import com.google.gson.Gson
import com.visor.app.data.NodeDto
import com.visor.app.data.WakeTarget
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress

internal object Wake {
    private val gson = Gson()
    private val macPattern = Regex("([0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}")

    fun packet(mac: String): ByteArray {
        require(macPattern.matches(mac))
        val bytes = mac.split(':').map { it.toInt(16).toByte() }
        require(bytes.first().toInt() and 1 == 0 && bytes.any { it != 0.toByte() })
        return ByteArray(102) { if (it < 6) -1 else bytes[it % 6] }
    }

    private fun local(address: String): Boolean {
        val p = address.split('.').map { it.toIntOrNull()?.takeIf { n -> n in 0..255 } ?: return false }
        return p.size == 4 && (p[0] == 10 || p[0] == 172 && p[1] in 16..31 ||
            p[0] == 192 && p[1] == 168 || p[0] == 100 && p[1] in 64..127)
    }

    fun valid(target: WakeTarget) = runCatching {
        packet(target.mac)
        local(target.ip) && local(target.broadcast)
    }.getOrDefault(false)

    // Cache only wake metadata, never a cloud credential.
    fun encode(node: NodeDto): String = gson.toJson(NodeDto(id = node.id, name = node.name,
        status = "offline", lanAddrs = node.lanAddrs, wakeTargets = node.wakeTargets.filter(::valid)))
    fun decode(raw: String) = runCatching { gson.fromJson(raw, NodeDto::class.java) }
        .getOrNull()?.takeIf { it.wakeTargets.isNotEmpty() }

    fun send(node: NodeDto): Boolean {
        var sent = false
        DatagramSocket().use { socket ->
            socket.broadcast = true
            repeat(3) {
                for (target in node.wakeTargets.filter(::valid)) {
                    val bytes = packet(target.mac)
                    val hosts = node.lanAddrs.map { it.substringBefore(':') }.filter(::local) +
                        listOf("255.255.255.255", target.broadcast, target.ip)
                    for (host in hosts.distinct()) for (port in listOf(9, 7)) {
                        runCatching {
                            socket.send(DatagramPacket(bytes, bytes.size, InetAddress.getByName(host), port))
                            sent = true
                        }
                    }
                }
                Thread.sleep(90)
            }
        }
        return sent
    }
}
