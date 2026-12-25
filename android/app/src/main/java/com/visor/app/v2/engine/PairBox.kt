package com.visor.app.v2.engine

import java.security.KeyFactory
import java.security.KeyPairGenerator
import java.security.spec.ECGenParameterSpec
import java.security.spec.X509EncodedKeySpec
import java.util.Base64
import javax.crypto.Cipher
import javax.crypto.KeyAgreement
import javax.crypto.Mac
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec

// Fresh ephemeral P-256 keys protect the approved pairing reply on the LAN.
internal class PairBox {
    private val keys = KeyPairGenerator.getInstance("EC").apply {
        initialize(ECGenParameterSpec("secp256r1"))
    }.generateKeyPair()
    val nonce: String = Base64.getUrlEncoder().withoutPadding().encodeToString(keys.public.encoded)

    internal fun cipher(peer: String, request: String, iv: ByteArray, mode: Int): Cipher {
        val publicKey = KeyFactory.getInstance("EC").generatePublic(X509EncodedKeySpec(Base64.getUrlDecoder().decode(peer)))
        val secret = KeyAgreement.getInstance("ECDH").run {
            init(keys.private)
            doPhase(publicKey, true)
            generateSecret()
        }
        val key = Mac.getInstance("HmacSHA256").run {
            init(SecretKeySpec(secret, "HmacSHA256"))
            doFinal("Visor/UDP/1/pair$request".toByteArray())
        }
        return Cipher.getInstance("AES/GCM/NoPadding").apply {
            init(mode, SecretKeySpec(key, "AES"), GCMParameterSpec(128, iv))
            updateAAD(request.toByteArray())
        }
    }

    fun unwrap(text: String): String? {
        if (!text.startsWith("PAIR_OK ")) return text
        val prefix = "PAIR_OK $nonce "
        if (!text.startsWith(prefix)) return null
        return runCatching {
            val (peer, encoded) = text.removePrefix(prefix).split('.', limit = 2)
            val data = Base64.getUrlDecoder().decode(encoded)
            val cipher = cipher(peer, nonce, data.copyOfRange(0, 12), Cipher.DECRYPT_MODE)
            prefix + String(cipher.doFinal(data, 12, data.size - 12), Charsets.UTF_8)
        }.getOrNull()
    }
}
