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

internal class ReceiptAccessEnded : IOException("The receiver no longer accepts this pairing")

internal object FileTransferWire {
    val sha256Pattern = Regex("[0-9a-fA-F]{64}")
    val transferIdPattern = Regex("[A-Za-z0-9_-]{1,64}")
    const val maxFileBytes = 2L shl 30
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

    fun copyAndHash(input: InputStream, output: OutputStream, length: Long, onCopied: (Long) -> Unit = {}): String {
        val hash = MessageDigest.getInstance("SHA-256")
        val buffer = ByteArray(64 * 1024)
        var remaining = length
        var lastReport: Long? = null
        onCopied(0)
        while (remaining > 0) {
            val size = input.read(buffer, 0, minOf(remaining, buffer.size.toLong()).toInt())
            if (size <= 0) throw EOFException("Transfer ended before the declared size")
            output.write(buffer, 0, size)
            hash.update(buffer, 0, size)
            remaining -= size
            val now = System.nanoTime()
            if (lastReport == null || remaining == 0L || now - lastReport >= 100_000_000L) {
                onCopied(length - remaining)
                lastReport = now
            }
        }
        return hash.digest().joinToString("") { "%02x".format(it) }
    }

    private fun parsedReceipt(payload: JsonObject): TransferRecord {
        val record = GazeDropJsonCodec.parseTransferRecord(payload)
        // parseTransferRecord supplies zero defaults for snapshots. An empty file still needs explicit counts.
        val length = (payload["total_bytes"] as? JsonPrimitive)?.longOrNull
        if (length == null || length < 0 || (payload["bytes_sent"] as? JsonPrimitive)?.longOrNull != length ||
            !record.sha256Verified || !sha256Pattern.matches(record.sha256) || !transferIdPattern.matches(record.transferId)
        ) throw IOException("Incomplete file receipt")
        return record.copy(savedPath = "", error = "")
    }

    fun verifiedReceipt(payload: JsonObject, digest: String, length: Long, sessionId: String): TransferRecord {
        val record = parsedReceipt(payload)
        val legacy = record.status == "completed" && record.sessionId.isEmpty()
        if ((!legacy && record.sessionId != sessionId) || record.totalBytes != length ||
            !record.sha256.equals(digest, true) || record.status !in setOf("pending_approval", "completed")
        ) {
            throw IOException("The receiver did not confirm the file length and checksum")
        }
        // A POST response confirms that the file arrived. The receipt endpoint reports a later decision.
        return record.copy(recipientDecision = null)
    }

    fun decisionReceipt(payload: JsonObject, transferId: String, sessionId: String): TransferRecord {
        val record = parsedReceipt(payload)
        if (record.transferId != transferId || record.sessionId != sessionId ||
            record.status !in setOf("pending_approval", "completed", "rejected") ||
            (record.recipientDecision == "saved" && record.status != "completed") ||
            (record.recipientDecision == "rejected" && record.status != "rejected")
        ) throw IOException("Invalid decision for this file")
        return record
    }
}
