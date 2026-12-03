package dev.gazedrop.xr.network

import java.net.URI

/**
 * Zero-DNS LAN / Loopback host safety validator.
 * Rejects public internet hosts and spoofed suffixes (e.g. `192.168.1.10.attacker.com`)
 * before GazeDrop ever sends cleartext HTTP traffic.
 */
object LanHostGuard {
    fun isAllowedLanOrLoopbackUrl(rawUrl: String): Boolean {
        val uri = runCatching { URI(rawUrl.trim()) }.getOrNull() ?: return false
        val scheme = uri.scheme?.lowercase() ?: return false
        if (scheme == "https" || scheme == "wss") return !uri.host.isNullOrBlank()
        if (scheme != "http" && scheme != "ws") return false
        val host = uri.host?.trim()?.removePrefix("[")?.removeSuffix("]") ?: return false
        return isPrivateOrLoopbackHost(host)
    }

    fun isPrivateOrLoopbackHost(rawHost: String): Boolean {
        val host = rawHost.trim().lowercase().removePrefix("[").removeSuffix("]")
        if (host.isEmpty()) return false
        if (host == "localhost" || host == "127.0.0.1" || host == "::1") return true
        if (host.endsWith(".local") && !host.contains("..")) return true

        val ipv4 = parseIpv4Bytes(host)
        if (ipv4 != null) {
            val a = ipv4[0]
            val b = ipv4[1]
            return when {
                a == 127 -> true // Loopback 127.0.0.0/8
                a == 10 -> true // RFC1918 10.0.0.0/8
                a == 172 && b in 16..31 -> true // RFC1918 172.16.0.0/12
                a == 192 && b == 168 -> true // RFC1918 192.168.0.0/16
                a == 169 && b == 254 -> true // Link-local 169.254.0.0/16
                a == 100 && b in 64..127 -> true // Tailscale / CGNAT 100.64.0.0/10
                else -> false
            }
        }

        val ipv6 = parseIpv6Bytes(host)
        if (ipv6 != null) {
            return isPrivateOrLoopbackIpv6(ipv6)
        }
        return false
    }

    private fun parseIpv4Bytes(host: String): IntArray? {
        val labels = host.split('.')
        if (labels.size != 4) return null
        if (!labels.all { it.isNotEmpty() && it.length <= 3 && it.all(Char::isDigit) }) return null
        val out = IntArray(4)
        for (i in 0 until 4) {
            val v = labels[i].toIntOrNull() ?: return null
            if (v !in 0..255) return null
            out[i] = v
        }
        return out
    }

    private fun parseIpv6Bytes(host: String): ByteArray? {
        val stripped = host.substringBefore('%')
        if (!stripped.contains(':')) return null
        val halves = stripped.split("::")
        if (halves.size > 2) return null

        val left = if (halves[0].isEmpty()) emptyList() else halves[0].split(':')
        val right = if (halves.size == 2 && halves[1].isNotEmpty()) halves[1].split(':') else emptyList()
        val missing = 8 - (left.size + right.size)
        if (halves.size == 1 && missing != 0) return null
        if (halves.size == 2 && missing < 1) return null

        val groups = ArrayList<Int>(8)
        for (g in left) {
            val v = g.toIntOrNull(16) ?: return null
            if (v !in 0..0xFFFF) return null
            groups.add(v)
        }
        repeat(missing) { groups.add(0) }
        for (g in right) {
            val v = g.toIntOrNull(16) ?: return null
            if (v !in 0..0xFFFF) return null
            groups.add(v)
        }
        if (groups.size != 8) return null
        val bytes = ByteArray(16)
        for (i in 0 until 8) {
            bytes[i * 2] = ((groups[i] ushr 8) and 0xFF).toByte()
            bytes[i * 2 + 1] = (groups[i] and 0xFF).toByte()
        }
        return bytes
    }

    private fun isPrivateOrLoopbackIpv6(bytes: ByteArray): Boolean {
        if (bytes.size != 16) return false
        val isLoopback = (0..14).all { bytes[it] == 0.toByte() } && bytes[15] == 1.toByte()
        if (isLoopback) return true
        val b0 = bytes[0].toInt() and 0xFF
        val b1 = bytes[1].toInt() and 0xFF
        // fc00::/7 ULA
        if ((b0 and 0xFE) == 0xFC) return true
        // fe80::/10 link-local
        if (b0 == 0xFE && (b1 and 0xC0) == 0x80) return true
        return false
    }
}
