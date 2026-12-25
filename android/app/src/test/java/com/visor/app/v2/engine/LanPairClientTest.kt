package com.visor.app.v2.engine

import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.SocketTimeoutException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import org.junit.Assert.*
import org.junit.Test

class LanPairClientTest {
    private val host = "127.0.0.1"
    private val info = """{"node_id":"mac","name":"工作室","udp_port":23456,"lan_addrs":["10.0.0.1:23456"]}"""
    private val paired = info.dropLast(1) +
        ""","lan_token":"fixture","server_url":"https://example.invalid","api_key":"test-only"}"""

    @Test fun discoveryNeverImportsSecretsAndUsesReplySource() {
        val node = LanPairClient.parseHere("VISOR_HERE $paired", host)!!
        assertEquals("mac", node.id)
        assertEquals("工作室", node.name)
        assertEquals("online", node.status)
        assertEquals("", node.lanToken)
        assertEquals(listOf("$host:23456", "10.0.0.1:23456"), node.lanAddrs)
        assertNull(LanPairClient.parseHere("VISOR_HERE {}", host))
        assertNull(LanPairClient.parseHere("VISOR_HERE {", host))
        assertNull(LanPairClient.parseHere("PAIR_OK x $paired", host))
    }

    @Test fun waitingDeniedAndApprovedAreNonceBound() {
        fun parse(text: String) = LanPairClient.parseReply(text, "abc", host)
        assertSame(LanPairClient.Reply.Waiting, parse("PAIR_WAIT abc"))
        assertNull(parse("PAIR_DENIED wrong"))
        assertNull(parse("PAIR_OK wrong $paired"))
        assertNull(parse("PAIR_OK abc $info"))
        assertSame(LanPairClient.Reply.Rejected, parse("PAIR_DENIED abc"))
        val reply = parse("PAIR_OK abc $paired") as LanPairClient.Reply.Approved
        assertEquals("https://example.invalid", reply.credentials.serverUrl)
        assertEquals("test-only", reply.credentials.apiKey)
        assertEquals("fixture", reply.credentials.node.lanToken)
    }

    @Test fun nearbyCardBecomesDirectAfterPairingOrCloudLookup() {
        val local = LanPairClient.parseHere("VISOR_HERE $info", host)!!
        val saved = local.copy(status = "offline", lanToken = "fixture", lanAddrs = listOf("$host:23456"))
        assertTrue(LanPairClient.merge(listOf(local), emptyList(), null).single().lanToken.isEmpty())
        for (nodes in listOf(
            LanPairClient.merge(listOf(local), emptyList(), saved),
            LanPairClient.merge(listOf(local), listOf(saved), null)
        )) {
            assertEquals("online", nodes.single().status)
            assertEquals("fixture", nodes.single().lanToken)
            assertEquals(saved.lanAddrs, nodes.single().lanAddrs)
        }
        val spoof = local.copy(lanAddrs = listOf("10.0.0.9:1234"))
        assertTrue(LanPairClient.merge(listOf(spoof), emptyList(), saved).single().lanToken.isEmpty())
    }

    private fun DatagramSocket.request(): DatagramPacket {
        soTimeout = 2000
        return DatagramPacket(ByteArray(2048), 2048).also { receive(it) }
    }

    private fun DatagramSocket.respond(packet: DatagramPacket, reply: String) {
        val bytes = reply.toByteArray()
        send(DatagramPacket(bytes, bytes.size, packet.socketAddress))
    }

    @Test fun realUdpDiscoveryDeduplicatesThreeProbes() = runBlocking {
        DatagramSocket(0, InetAddress.getByName(host)).use { socket ->
            val client = LanPairClient(host, socket.localPort)
            val peer = async(Dispatchers.IO) {
                repeat(3) {
                    val probe = socket.request()
                    assertEquals("VISOR_DISCOVER_V2", String(probe.data, 0, probe.length))
                    socket.respond(probe, "VISOR_HERE $info")
                }
            }
            val nodes = client.discover(900)
            peer.await()
            assertEquals("mac", nodes.single().id)
        }
    }

    @Test fun realUdpWaitThenApproveOrDeny() = runBlocking {
        DatagramSocket(0, InetAddress.getByName(host)).use { socket ->
            val client = LanPairClient(host, socket.localPort)
            for (approve in listOf(false, true)) {
                val peer = async(Dispatchers.IO) {
                    val packet = socket.request()
                    val fields = String(packet.data, 0, packet.length).split(' ', limit = 3)
                    assertEquals("PAIR_REQ", fields.first())
                    assertEquals("Xiaomi 15_Ultra", fields.last())
                    val nonce = fields[1]
                    socket.respond(packet, "PAIR_WAIT $nonce")
                    socket.respond(packet, "PAIR_OK wrong $paired")
                    val box = PairBox()
                    val iv = ByteArray(12).also { java.security.SecureRandom().nextBytes(it) }
                    val cipher = box.cipher(nonce, nonce, iv, javax.crypto.Cipher.ENCRYPT_MODE)
                    val encoded = java.util.Base64.getUrlEncoder().withoutPadding().encodeToString(iv + cipher.doFinal(paired.toByteArray()))
                    socket.respond(packet, if (approve) "PAIR_OK $nonce ${box.nonce}.$encoded" else "PAIR_DENIED $nonce")
                }
                val result = runCatching { client.requestPair(host, "Xiaomi 15\nUltra", 1500) }
                peer.await()
                if (approve) assertEquals("mac", result.getOrThrow().node.id)
                else assertTrue(result.exceptionOrNull() is LanPairClient.Denied)
            }
            val timeout = runCatching { client.requestPair(host, "device", 80) }
            assertTrue(timeout.exceptionOrNull() is SocketTimeoutException)
        }
    }
}
