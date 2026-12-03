package dev.gazedrop.xr.network

import dev.gazedrop.xr.model.TransferRecord
import java.io.EOFException
import java.io.IOException
import java.io.InputStream
import java.io.OutputStream
import java.net.URLDecoder
import java.net.URLEncoder
import java.security.MessageDigest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.longOrNull

internal object FileTransferWire {
    val sha256Pattern = Regex("[0-9a-fA-F]{64}")
    private val unsafeName = Regex("""[\p{Cc}\p{Cf}<>:"|?*]""")

    fun safeName(name: String): String {
        val leaf = name.replace('\\', '/').substringAfterLast('/')
            .replace(unsafeName, "_").trim().trim('.').trim()
        if (leaf.isBlank()) return "file"
        val bytes = leaf.toByteArray(Charsets.UTF_8)
        if (bytes.size <= 180) return leaf
        // Trim at a UTF-8 boundary and retain the extension used by the system file picker.
        val suffix = leaf.substringAfterLast('.', "").takeIf { it.length in 1..12 }?.let { ".$it" }.orEmpty()
        var limit = 180 - suffix.toByteArray(Charsets.UTF_8).size
        while ((bytes[limit].toInt() and 0xC0) == 0x80) limit--
        return String(bytes, 0, limit, Charsets.UTF_8).trimEnd('.', ' ') + suffix
    }

    fun encodedName(name: String): String =
        URLEncoder.encode(safeName(name), "UTF-8").replace("+", "%20")
            .replace("*", "%2A").replace("%7E", "~")

    fun asciiHeader(value: String): String = value.map { if (it in ' '..'~') it else '_' }.joinToString("")

    fun receivedName(extended: String?, legacy: String?): String {
        val decoded = extended?.takeIf { it.isNotBlank() }?.let {
            // The extension uses URI encoding, so a literal '+' still represents a plus sign.
            runCatching { URLDecoder.decode(it.replace("+", "%2B"), "UTF-8") }.getOrNull()
        }
        return safeName(decoded ?: legacy.orEmpty())
    }

    fun copyAndHash(input: InputStream, output: OutputStream, length: Long): String {
        val hash = MessageDigest.getInstance("SHA-256")
        val buffer = ByteArray(64 * 1024)
        var remaining = length
        while (remaining > 0) {
            val size = input.read(buffer, 0, minOf(remaining, buffer.size.toLong()).toInt())
            if (size <= 0) throw EOFException("Transfer ended before the declared size")
            output.write(buffer, 0, size)
            hash.update(buffer, 0, size)
            remaining -= size
        }
        return hash.digest().joinToString("") { "%02x".format(it) }
    }

    fun verifiedReceipt(payload: JsonObject, digest: String, length: Long): TransferRecord {
        val record = GazeDropJsonCodec.parseTransferRecord(payload)
        // parseTransferRecord supplies zero defaults for snapshots. An empty file still needs explicit counts.
        if (!record.sha256Verified || !sha256Pattern.matches(digest) || !record.sha256.equals(digest, true) ||
            (payload["total_bytes"] as? JsonPrimitive)?.longOrNull != length ||
            (payload["bytes_sent"] as? JsonPrimitive)?.longOrNull != length ||
            record.transferId.isBlank() || record.status !in setOf("pending_approval", "completed")
        ) {
            throw IOException("The receiver did not confirm the file length and checksum")
        }
        return record
    }
}
