package com.visor.app.v2.engine

import android.os.Build
import com.google.gson.JsonObject
import com.google.gson.JsonParser
import com.visor.app.data.NodeDto
import java.io.IOException
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.SocketTimeoutException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext

class LanPairClient internal constructor(private val destination: String, private val port: Int) {
    constructor() : this("255.255.255.255", 18923)

    class Credentials(val node: NodeDto, val serverUrl: String, val apiKey: String)
    class Denied : IOException()
    internal sealed class Reply {
        object Waiting : Reply()
        object Rejected : Reply()
        class Approved(val credentials: Credentials) : Reply()
    }

    suspend fun discover(timeoutMs: Long = 1500L): List<NodeDto> = withContext(Dispatchers.IO) {
        val found = linkedMapOf<String, NodeDto>()
        DatagramSocket().use { socket ->
            socket.broadcast = true
            val broadcast = InetSocketAddress(destination, port)
            val start = now()
            val end = start + timeoutMs
            var sent = 0
            val packet = DatagramPacket(ByteArray(16384), 16384)
            while (now() < end) {
                currentCoroutineContext().ensureActive()
                if (sent < 3 && now() >= start + sent * 250L) {
                    val data = "VISOR_DISCOVER_V2".toByteArray()
                    socket.send(DatagramPacket(data, data.size, broadcast))
                    sent++
                }
                val until = if (sent < 3) minOf(end, start + sent * 250L) else end
                val text = receive(socket, packet, until) ?: continue
                val node = parseHere(text, packet.address.hostAddress ?: continue) ?: continue
                found.putIfAbsent(node.id, node)
            }
        }
        found.values.toList()
    }

    suspend fun requestPair(hostIp: String, deviceName: String = Build.MODEL,
                            timeoutMs: Long = 32000L): Credentials = withContext(Dispatchers.IO) {
        require(ipv4(hostIp))
        val box = PairBox()
        val nonce = box.nonce
        val safe = deviceName.replace(Regex("[^\\p{L}\\p{N} ._()-]"), "_")
            .trim().take(48).ifBlank { "Android" }
        DatagramSocket().use { socket ->
            socket.connect(InetAddress.getByName(hostIp), port)
            val request = "PAIR_REQ $nonce $safe".toByteArray()
            socket.send(DatagramPacket(request, request.size))
            val packet = DatagramPacket(ByteArray(16384), 16384)
            val end = now() + timeoutMs
            while (now() < end) {
                currentCoroutineContext().ensureActive()
                val text = receive(socket, packet, end) ?: continue
                when (val reply = parseReply(box.unwrap(text) ?: continue, nonce, hostIp)) {
                    is Reply.Approved -> return@withContext reply.credentials
                    Reply.Rejected -> throw Denied()
                    Reply.Waiting, null -> continue
                }
            }
            throw SocketTimeoutException()
        }
    }

    private fun receive(socket: DatagramSocket, packet: DatagramPacket, until: Long): String? {
        socket.soTimeout = (until - now()).coerceIn(1L, 100L).toInt()
        packet.length = packet.data.size
        try { socket.receive(packet) } catch (_: SocketTimeoutException) { return null }
        return String(packet.data, 0, packet.length, Charsets.UTF_8).trim()
    }

    companion object {
        private fun now() = System.nanoTime() / 1_000_000
        private fun ipv4(ip: String) = ip.split('.').let { parts ->
            parts.size == 4 && parts.all { it.toIntOrNull() in 0..255 && it.toInt().toString() == it }
        }

        private fun JsonObject.field(key: String) = get(key)?.takeIf {
            it.isJsonPrimitive && it.asJsonPrimitive.isString
        }?.asString?.trim().orEmpty()

        private fun parseNode(json: JsonObject, host: String, token: String): NodeDto {
            require(ipv4(host))
            val id = json.field("node_id")
            require(id.isNotEmpty())
            val addrs = json.get("lan_addrs")?.takeIf { it.isJsonArray }?.asJsonArray?.mapNotNull {
                val addr = it.asString
                addr.takeIf { ipv4(addr.substringBefore(':')) &&
                    (':' !in addr || addr.substringAfter(':').toIntOrNull() in 1..65535) }
            }.orEmpty()
            val port = json.get("udp_port")?.asInt?.takeIf { it in 1..65535 }
                ?: addrs.firstNotNullOfOrNull { it.substringAfter(':', "").toIntOrNull() }
                ?: error("Missing stream port")
            val endpoints = listOf("$host:$port") + addrs.map { if (':' in it) it else "$it:$port" }
            return NodeDto(id = id, name = json.field("name").ifBlank { "Mac" }, status = "online",
                wakeTargets = json.get("wake_targets")?.takeIf { it.isJsonArray }?.asJsonArray?.map {
                    com.google.gson.Gson().fromJson(it, com.visor.app.data.WakeTarget::class.java)
                }.orEmpty(), lanToken = token, udpPort = port, lanAddrs = endpoints.distinct())
        }

        internal fun parseHere(text: String, host: String): NodeDto? = runCatching {
            if (!text.startsWith("VISOR_HERE ")) return null
            parseNode(JsonParser.parseString(text.substringAfter(' ')).asJsonObject, host, "")
        }.getOrNull()

        internal fun parseReply(text: String, nonce: String, host: String): Reply? {
            if (text == "PAIR_WAIT" || text == "PAIR_WAIT $nonce") return Reply.Waiting
            if (text == "PAIR_DENIED $nonce") return Reply.Rejected
            val prefix = "PAIR_OK $nonce "
            if (!text.startsWith(prefix)) return null
            return runCatching {
                val json = JsonParser.parseString(text.removePrefix(prefix)).asJsonObject
                val token = json.field("lan_token")
                require(token.isNotEmpty() && token.none { it.isWhitespace() })
                Reply.Approved(Credentials(parseNode(json, host, token),
                    json.field("server_url"), json.field("api_key")))
            }.getOrNull()
        }

        internal fun merge(local: List<NodeDto>, cloud: List<NodeDto>, cached: NodeDto?): List<NodeDto> {
            val known = cloud.associateBy { it.id }
            val nearby = local.map { found ->
                val saved = known[found.id]?.takeIf { it.lanToken.isNotBlank() && it.lanAddrs.isNotEmpty() }
                    ?: cached?.takeIf { it.id == found.id }
                // Discovery is unauthenticated. Never forward a saved token to an advertised third party.
                if (saved == null) found else {
                    val trusted = saved.lanAddrs.map { if (':' in it) it else "$it:${saved.udpPort}" }
                    val matched = found.lanAddrs.filter { it in trusted }
                    if (matched.isEmpty()) found else found.copy(lanToken = saved.lanToken,
                        lanAddrs = (matched + trusted).distinct())
                }
            }
            return (nearby + cloud).distinctBy { it.id }
        }
    }
}
