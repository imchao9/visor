package com.visor.app.v2.engine

import java.nio.ByteBuffer
import javax.crypto.Cipher
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

internal class SecureWire(token: String, salt: ByteArray, client: Boolean = true) {
    private val session = salt.copyOfRange(16, 32)
    private val tx = SecretKeySpec(key(token, if (client) "c2s" else "s2c", salt), "AES")
    private val rx = SecretKeySpec(key(token, if (client) "s2c" else "c2s", salt), "AES")
    private val encoder = Cipher.getInstance("AES/GCM/NoPadding")
    private val decoder = Cipher.getInstance("AES/GCM/NoPadding")
    private var seq = 0L
    private var high = 0L
    private var seen = 0L

    private fun iv(n: Long) = GCMParameterSpec(128, ByteBuffer.allocate(12).putInt(0).putLong(n).array())

    @Synchronized fun seal(data: ByteArray): ByteArray {
        check(++seq > 0)
        val packet = ByteBuffer.allocate(45 + data.size).putInt(0x49473031).put(data[0]).put(session).putLong(seq).array()
        encoder.init(Cipher.ENCRYPT_MODE, tx, iv(seq))
        encoder.updateAAD(packet, 0, 29)
        encoder.doFinal(data, 0, data.size, packet, 29)
        return packet
    }

    // Only the socket reader advances this window, after authentication.
    fun open(data: ByteArray, size: Int = data.size): ByteArray? {
        if (size <= 45 || size > data.size) return null
        val header = ByteBuffer.wrap(data)
        if (header.int != 0x49473031 || session.indices.any { data[5 + it] != session[it] }) return null
        val n = header.getLong(21)
        if (n <= 0 || high - n >= 64 || (n <= high && seen and (1L shl (high - n).toInt()) != 0L)) return null
        val plain = runCatching {
            decoder.init(Cipher.DECRYPT_MODE, rx, iv(n))
            decoder.updateAAD(data, 0, 29)
            decoder.doFinal(data, 29, size - 29)
        }.getOrNull() ?: return null
        if (plain[0] != data[4]) return null
        if (n > high) {
            seen = if (n - high >= 64) 0L else seen shl (n - high).toInt()
            high = n
        }
        seen = seen or (1L shl (high - n).toInt())
        return plain
    }

    companion object {
        fun key(token: String, label: String, salt: ByteArray): ByteArray =
            Mac.getInstance("HmacSHA256").run {
                init(SecretKeySpec(token.toByteArray(), "HmacSHA256"))
                update("Visor/UDP/1/$label".toByteArray())
                doFinal(salt)
            }
    }
}
