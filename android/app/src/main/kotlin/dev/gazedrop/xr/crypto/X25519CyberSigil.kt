package dev.gazedrop.xr.crypto

import java.io.InputStream
import java.io.IOException
import java.math.BigInteger
import java.security.MessageDigest
import java.security.SecureRandom
import java.util.Base64
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

internal class FileSizeLimitExceeded : IOException("File exceeds the transfer size limit")

/**
 * Pure RFC 7748 X25519 ECDH + GazeDrop v1 4-Symbol Cyber-Sigil derivation.
 *
 * Pure BigInteger Curve25519 Montgomery ladder ensures 100% identical interop with Go's
 * `crypto/ecdh.X25519()` across Android API 32 (where JCA X25519 is unavailable) through
 * Android 16 (PICO Space Pro) and JVM unit tests.
 */
object X25519CyberSigil {
    private val P: BigInteger = BigInteger.ONE.shiftLeft(255).subtract(BigInteger.valueOf(19))
    private val A24: BigInteger = BigInteger.valueOf(121665)
    private val BASE_POINT_U: ByteArray = ByteArray(32).also { it[0] = 9 }
    private val rng = SecureRandom()

    val SIGIL_PALETTE: List<String> = listOf(
        "◈", "⬡", "△", "⌘",
        "◇", "○", "◎", "▲",
        "▽", "◆", "●", "✦",
        "✧", "★", "❖", "⟐",
    )

    val SIGIL_NAMES: List<String> = listOf(
        "diamond", "hex", "triangle", "command",
        "hollow_diamond", "circle", "target", "up_tri",
        "down_tri", "solid_diamond", "dot", "star4",
        "sparkle", "star5", "lozenge", "prism",
    )

    data class KeyPair(
        val privateKey: ByteArray,
        val publicKey: ByteArray,
    )

    data class DerivedHandshake(
        val sharedSecret: ByteArray,
        val sigil: String,
        val sigilSymbols: List<String>,
        val sigilNames: List<String>,
        val sigilFingerprint: String,
        val sessionToken: String,
        val confirmProof: String,
    )

    fun randomBytes(length: Int): ByteArray = ByteArray(length).also { rng.nextBytes(it) }

    fun generateKeyPair(): KeyPair {
        val priv = randomBytes(32)
        clampScalar(priv)
        val pub = x25519(priv, BASE_POINT_U)
        return KeyPair(privateKey = priv, publicKey = pub)
    }

    fun publicKeyFromPrivate(privateKey32: ByteArray): ByteArray {
        require(privateKey32.size == 32) { "X25519 private key must be 32 bytes" }
        return x25519(privateKey32, BASE_POINT_U)
    }

    /**
     * RFC 7748 Section 5 X25519(k, u) returning 32-byte little-endian shared secret.
     */
    fun x25519(scalar32: ByteArray, uCoord32: ByteArray): ByteArray {
        require(scalar32.size == 32) { "X25519 scalar must be 32 bytes" }
        require(uCoord32.size == 32) { "X25519 u-coordinate must be 32 bytes" }

        val kBytes = scalar32.copyOf()
        clampScalar(kBytes)
        val uBytes = uCoord32.copyOf()
        uBytes[31] = (uBytes[31].toInt() and 0x7F).toByte()

        val k = decodeLittleEndian(kBytes)
        val u = decodeLittleEndian(uBytes).mod(P)

        var x1 = u
        var x2 = BigInteger.ONE
        var z2 = BigInteger.ZERO
        var x3 = u
        var z3 = BigInteger.ONE
        var swap = 0

        for (t in 254 downTo 0) {
            val kt = if (k.testBit(t)) 1 else 0
            swap = swap xor kt
            if (swap != 0) {
                val tx = x2; x2 = x3; x3 = tx
                val tz = z2; z2 = z3; z3 = tz
            }
            swap = kt

            val a = x2.add(z2).mod(P)
            val aa = a.multiply(a).mod(P)
            val b = x2.subtract(z2).mod(P)
            val bb = b.multiply(b).mod(P)
            val e = aa.subtract(bb).mod(P)
            val c = x3.add(z3).mod(P)
            val d = x3.subtract(z3).mod(P)
            val da = d.multiply(a).mod(P)
            val cb = c.multiply(b).mod(P)

            val sumDaCb = da.add(cb).mod(P)
            x3 = sumDaCb.multiply(sumDaCb).mod(P)
            val diffDaCb = da.subtract(cb).mod(P)
            z3 = x1.multiply(diffDaCb.multiply(diffDaCb).mod(P)).mod(P)
            x2 = aa.multiply(bb).mod(P)
            z2 = e.multiply(aa.add(A24.multiply(e).mod(P)).mod(P)).mod(P)
        }
        if (swap != 0) {
            val tx = x2; x2 = x3; x3 = tx
            val tz = z2; z2 = z3; z3 = tz
        }

        val result = x2.multiply(z2.modPow(P.subtract(BigInteger.valueOf(2)), P)).mod(P)
        return encodeLittleEndian32(result)
    }

    /**
     * Exact GazeDrop v1 handshake derivation matching Go `daemon/internal/handshake/`:
     * - `sigilDigest = HMAC-SHA256(shared, "gazedrop-v1:sigil:" || initPub32 || respPub32 || nonceA16 || nonceB16)`
     * - `sigil_symbols[i] = Palette[sigilDigest[i] & 0x0F]` for i in 0..3
     * - `session_token = hex(HMAC-SHA256(shared, "gazedrop-v1:token:" || initPub32 || respPub32 || nonceA16 || nonceB16))`
     * - `confirm_proof = hex(HMAC-SHA256(shared, "gazedrop-v1:confirm:" || session_id))`
     */
    fun deriveHandshake(
        privateKey32: ByteArray,
        peerPublicKey32: ByteArray,
        initiatorPub32: ByteArray,
        responderPub32: ByteArray,
        nonceA16: ByteArray,
        nonceB16: ByteArray,
        sessionId: String,
    ): DerivedHandshake {
        val shared = x25519(privateKey32, peerPublicKey32)
        require(shared.any { it != 0.toByte() }) { "Rejected low-order X25519 peer public key" }

        val transcript = initiatorPub32 + responderPub32 + nonceA16 + nonceB16
        val sigilDigest = hmacSha256(shared, "gazedrop-v1:sigil:".toByteArray(Charsets.UTF_8) + transcript)
        val tokenDigest = hmacSha256(shared, "gazedrop-v1:token:".toByteArray(Charsets.UTF_8) + transcript)
        val confirmDigest = hmacSha256(shared, ("gazedrop-v1:confirm:$sessionId").toByteArray(Charsets.UTF_8))

        val symbols = (0 until 4).map { idx -> SIGIL_PALETTE[sigilDigest[idx].toInt() and 0x0F] }
        val names = (0 until 4).map { idx -> SIGIL_NAMES[sigilDigest[idx].toInt() and 0x0F] }

        return DerivedHandshake(
            sharedSecret = shared,
            sigil = symbols.joinToString(" "),
            sigilSymbols = symbols,
            sigilNames = names,
            sigilFingerprint = sigilDigest.take(4).toByteArray().toHexLower(),
            sessionToken = tokenDigest.toHexLower(),
            confirmProof = confirmDigest.toHexLower(),
        )
    }

    fun hmacSha256(key: ByteArray, message: ByteArray): ByteArray {
        val mac = Mac.getInstance("HmacSHA256")
        mac.init(SecretKeySpec(key, "HmacSHA256"))
        return mac.doFinal(message)
    }

    fun sha256Hex(bytes: ByteArray): String =
        MessageDigest.getInstance("SHA-256").digest(bytes).toHexLower()

    fun sha256Hex(input: InputStream, maxBytes: Long = Long.MAX_VALUE, checkActive: () -> Unit = {}): Pair<String, Long> {
        val md = MessageDigest.getInstance("SHA-256")
        val buf = ByteArray(64 * 1024)
        var total = 0L
        while (true) {
            checkActive()
            val read = input.read(buf)
            if (read < 0) break
            if (read == 0) throw IOException("Could not read the whole file")
            if (read > maxBytes - total) throw FileSizeLimitExceeded()
            md.update(buf, 0, read)
            total += read
        }
        return md.digest().toHexLower() to total
    }

    fun toBase64(bytes: ByteArray): String = Base64.getEncoder().encodeToString(bytes)

    fun fromBase64(value: String): ByteArray = Base64.getDecoder().decode(value.trim())

    fun ByteArray.toHexLower(): String {
        val chars = CharArray(size * 2)
        val hex = "0123456789abcdef"
        for (i in indices) {
            val v = this[i].toInt() and 0xFF
            chars[i * 2] = hex[v ushr 4]
            chars[i * 2 + 1] = hex[v and 0x0F]
        }
        return String(chars)
    }

    /**
     * Redacts common API keys / Bearer tokens / PEM blocks before creating local capsules.
     */
    fun redactPotentialSecrets(input: String): Pair<String, Int> {
        var count = 0
        var out = input
        val patterns = listOf(
            Regex("""(?i)(sk-[A-Za-z0-9_-]{16,})"""),
            Regex("""(?i)(gh[pousr]_[A-Za-z0-9]{20,})"""),
            Regex("""(?i)(bearer\s+[A-Za-z0-9._~+/=-]{16,})"""),
            Regex("""(?i)(-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----)"""),
            Regex("""(?i)((?:api[_-]?key|secret|token|password)\s*[:=]\s*["']?[A-Za-z0-9._~+/=-]{12,}["']?)"""),
        )
        for (regex in patterns) {
            out = regex.replace(out) {
                count++
                "[REDACTED]"
            }
        }
        return out to count
    }

    private fun clampScalar(scalar: ByteArray) {
        scalar[0] = (scalar[0].toInt() and 248).toByte()
        scalar[31] = (scalar[31].toInt() and 127).toByte()
        scalar[31] = (scalar[31].toInt() or 64).toByte()
    }

    private fun decodeLittleEndian(bytes: ByteArray): BigInteger {
        val reversed = ByteArray(bytes.size)
        for (i in bytes.indices) {
            reversed[bytes.size - 1 - i] = bytes[i]
        }
        return BigInteger(1, reversed)
    }

    private fun encodeLittleEndian32(value: BigInteger): ByteArray {
        val out = ByteArray(32)
        val raw = value.toByteArray()
        var outIdx = 0
        for (i in raw.size - 1 downTo 0) {
            if (outIdx >= 32) break
            out[outIdx++] = raw[i]
        }
        return out
    }
}
