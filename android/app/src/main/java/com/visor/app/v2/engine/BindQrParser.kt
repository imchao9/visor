package com.visor.app.v2.engine

import java.net.URI
import java.net.URLDecoder

data class ParsedBindPayload(
    val code: String,
    val serverUrl: String? = null,
    val lanAddr: String? = null,
    val directNode: String? = null
)

object BindQrParser {
    /**
     * Parses either:
     * - QR URI: visor://bind?c=849201&s=https://relay.example.com&l=10.20.40.50:18912
     * - Plain 6-digit code: "849201" or "849 201"
     */
    fun parse(raw: String): ParsedBindPayload? {
        val trimmed = raw.trim()
        if (trimmed.isEmpty()) return null

        val digitsOnly = trimmed.filter { it.isDigit() }
        if (digitsOnly.length == 6 && trimmed.all { it.isDigit() || it.isWhitespace() || it == '-' }) {
            return ParsedBindPayload(code = digitsOnly)
        }

        val uri = runCatching { URI(trimmed) }.getOrNull() ?: return null
        if (!uri.scheme.equals("visor", ignoreCase = true)) return null
        if (!uri.host.equals("bind", ignoreCase = true) && !uri.path.equals("/bind", ignoreCase = true)) {
            return null
        }
        val query = uri.rawQuery.orEmpty()
        if (query.isBlank()) return null

        val params = mutableMapOf<String, String>()
        query.split("&").forEach { pair ->
            val idx = pair.indexOf('=')
            if (idx > 0) {
                val k = pair.substring(0, idx)
                val v = runCatching { URLDecoder.decode(pair.substring(idx + 1), "UTF-8") }
                    .getOrDefault(pair.substring(idx + 1))
                params[k] = v.trim()
            }
        }
        if ("direct" in params) {
            val id = params["direct"]?.takeIf { it.matches(Regex("[a-zA-Z0-9_-]{1,80}")) } ?: return null
            val addr = params["l"] ?: return null
            val ip = addr.substringBefore(':').split('.').map { it.toIntOrNull() ?: return null }
            if (ip.size != 4 || ip.any { it !in 0..255 } || ip.joinToString(".") != addr.substringBefore(':') ||
                addr.substringAfter(':', "").toIntOrNull() !in 1..65535) return null
            if (!(ip[0] == 10 || ip[0] == 172 && ip[1] in 16..31 ||
                    ip[0] == 192 && ip[1] == 168 || ip[0] == 100 && ip[1] in 64..127)) return null
            return ParsedBindPayload("", lanAddr = addr, directNode = id)
        }
        val code = (params["c"] ?: params["code"]).orEmpty().filter { it.isDigit() }
        if (code.length != 6) return null

        val server = (params["s"] ?: params["server"])?.trim()?.trimEnd('/')?.takeIf {
            it.startsWith("http://") || it.startsWith("https://")
        }
        val lan = (params["l"] ?: params["lan"])?.trim()?.takeIf { it.isNotBlank() }
        return ParsedBindPayload(code = code, serverUrl = server, lanAddr = lan)
    }
}
