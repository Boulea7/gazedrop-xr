package dev.gazedrop.xr.network

import android.content.Context
import android.os.Environment
import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.CapsuleSender
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.model.TransferRecord
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.OutputStream
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.time.Instant
import java.util.UUID
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put

/**
 * Lightweight zero-dependency LAN P2P receiver bound on port 9498 (never colliding with
 * `adb reverse tcp:9499`!). Enables any Mac or colleague's Space Pro on LAN to run authentic
 * X25519 Gaze-Lock handshakes and beam files or Trisolaran Agent Context Capsules directly
 * into this headset's Floating +40dp Z Holographic Consent Gate.
 */
class LocalPeerReceiverServer(
    private val context: Context,
    private val selfProvider: () -> IdentityCard,
    private val onSessionEstablished: (GazeSession) -> Unit,
    private val onIncomingConsentItem: (InboxItem) -> Unit,
) {
    private data class ActiveInboundSession(
        val session: GazeSession,
        val confirmProof: String,
    )

    private val sessions = ConcurrentHashMap<String, ActiveInboundSession>()
    private val pendingFiles = ConcurrentHashMap<String, File>()
    private var serverSocket: ServerSocket? = null
    private var acceptJob: Job? = null

    val boundPort: Int?
        get() = serverSocket?.localPort?.takeIf { it > 0 }

    fun start(scope: CoroutineScope, preferredPort: Int = 9498): Int? {
        stop()
        val socket = runCatching {
            ServerSocket().apply {
                reuseAddress = true
                bind(InetSocketAddress(preferredPort))
            }
        }.getOrElse {
            runCatching {
                ServerSocket().apply {
                    reuseAddress = true
                    bind(InetSocketAddress(0))
                }
            }.getOrNull()
        } ?: return null

        serverSocket = socket
        acceptJob = scope.launch(Dispatchers.IO) {
            while (isActive && !socket.isClosed) {
                val client = runCatching { socket.accept() }.getOrNull() ?: break
                launch(Dispatchers.IO) { handleClient(client) }
            }
        }
        return socket.localPort
    }

    fun stop() {
        acceptJob?.cancel()
        acceptJob = null
        runCatching { serverSocket?.close() }
        serverSocket = null
    }

    fun approveLocalFile(itemId: String): String? {
        val staged = pendingFiles.remove(itemId) ?: return null
        val targetDir = File(
            context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: context.filesDir,
            "GazeDrop",
        ).apply { mkdirs() }
        val cleanName = staged.name.substringAfter('_', staged.name)
        val dest = File(targetDir, cleanName)
        return runCatching {
            staged.copyTo(dest, overwrite = true)
            staged.delete()
            dest.absolutePath
        }.getOrNull()
    }

    fun rejectLocalFile(itemId: String) {
        pendingFiles.remove(itemId)?.delete()
    }

    private fun handleClient(socket: Socket) {
        socket.use { sock ->
            sock.soTimeout = 15_000
            val input = BufferedInputStream(sock.getInputStream())
            val output = sock.getOutputStream()

            val requestLine = readAsciiLine(input) ?: return
            val parts = requestLine.split(' ')
            if (parts.size < 2) return
            val method = parts[0].uppercase()
            val path = parts[1].substringBefore('?')

            val headers = LinkedHashMap<String, String>()
            while (true) {
                val line = readAsciiLine(input) ?: break
                if (line.isEmpty()) break
                val colon = line.indexOf(':')
                if (colon > 0) {
                    headers[line.substring(0, colon).trim().lowercase()] = line.substring(colon + 1).trim()
                }
            }
            val contentLength = headers["content-length"]?.toLongOrNull()?.coerceAtLeast(0L) ?: 0L

            when {
                method == "GET" && (path == "/api/v1/health" || path == "/api/v1/self") -> {
                    val selfJson = GazeDropJsonCodec.encodeIdentityCard(selfProvider()).toString()
                    writeJsonResponse(output, 200, selfJson)
                }

                method == "POST" && path == "/api/v1/handshake/init" -> {
                    val bodyBytes = readFixedBytes(input, contentLength.coerceAtMost(64 * 1024L))
                    handleHandshakeInit(bodyBytes, output)
                }

                method == "POST" && path == "/api/v1/handshake/confirm" -> {
                    val bodyBytes = readFixedBytes(input, contentLength.coerceAtMost(16 * 1024L))
                    handleHandshakeConfirm(bodyBytes, output)
                }

                method == "POST" && path == "/api/v1/capsules/receive" -> {
                    val bodyBytes = readFixedBytes(input, contentLength.coerceAtMost(2 * 1024 * 1024L))
                    handleReceiveCapsule(headers, bodyBytes, output)
                }

                method == "POST" && path == "/api/v1/transfers/upload" -> {
                    handleReceiveUpload(headers, input, contentLength, output)
                }

                else -> writeJsonResponse(output, 404, """{"error":"not_found"}""")
            }
        }
    }

    private fun handleHandshakeInit(bodyBytes: ByteArray, output: OutputStream) {
        val reqObj = runCatching {
            GazeDropJsonCodec.json.parseToJsonElement(bodyBytes.toString(Charsets.UTF_8)).jsonObject
        }.getOrNull() ?: return writeJsonResponse(output, 400, """{"error":"invalid_json"}""")

        val sessionId = reqObj["session_id"]?.jsonPrimitive?.content.orEmpty()
            .ifBlank { "gd-${UUID.randomUUID().toString().take(12)}" }
        val initPeerId = reqObj["initiator_peer_id"]?.jsonPrimitive?.content.orEmpty()
        val initName = reqObj["initiator_name"]?.jsonPrimitive?.content.orEmpty().ifBlank { initPeerId }
        val initKind = reqObj["initiator_kind"]?.jsonPrimitive?.content.orEmpty().ifBlank { "mac" }
        val initPubB64 = reqObj["initiator_pub_b64"]?.jsonPrimitive?.content.orEmpty()
        val nonceAB64 = reqObj["nonce_a_b64"]?.jsonPrimitive?.content.orEmpty()
        val ttlSec = (reqObj["ttl_seconds"]?.jsonPrimitive?.intOrNull ?: 900).coerceIn(60, 3600)

        val initPub = runCatching { X25519CyberSigil.fromBase64(initPubB64) }.getOrNull()
        val nonceA = runCatching { X25519CyberSigil.fromBase64(nonceAB64) }.getOrNull()
        if (initPub == null || initPub.size != 32 || nonceA == null || nonceA.size != 16) {
            return writeJsonResponse(output, 400, """{"error":"invalid_x25519_params"}""")
        }

        val respKp = X25519CyberSigil.generateKeyPair()
        val nonceB = X25519CyberSigil.randomBytes(16)
        val derived = runCatching {
            X25519CyberSigil.deriveHandshake(
                privateKey32 = respKp.privateKey,
                peerPublicKey32 = initPub,
                initiatorPub32 = initPub,
                responderPub32 = respKp.publicKey,
                nonceA16 = nonceA,
                nonceB16 = nonceB,
                sessionId = sessionId,
            )
        }.getOrNull() ?: return writeJsonResponse(output, 400, """{"error":"ecdh_failed"}""")

        val now = Instant.now()
        val expiresAt = now.plusSeconds(ttlSec.toLong()).toString()
        val self = selfProvider()

        val gazeSession = GazeSession(
            sessionId = sessionId,
            peerId = initPeerId,
            peerName = initName,
            peerKind = initKind,
            sigil = derived.sigil,
            sigilSymbols = derived.sigilSymbols,
            sigilNames = derived.sigilNames,
            sigilFingerprint = derived.sigilFingerprint,
            status = "awaiting_confirm",
            createdAt = now.toString(),
            expiresAt = expiresAt,
            sessionToken = derived.sessionToken,
        )
        sessions[sessionId] = ActiveInboundSession(gazeSession, derived.confirmProof)

        val respJson = buildJsonObject {
            put("session_id", sessionId)
            put("responder_peer_id", self.peerId)
            put("responder_name", self.displayName)
            put("responder_kind", self.deviceKind)
            put("responder_pub_b64", X25519CyberSigil.toBase64(respKp.publicKey))
            put("nonce_b_b64", X25519CyberSigil.toBase64(nonceB))
            put("sigil", derived.sigil)
            put("sigil_symbols", buildJsonArray { derived.sigilSymbols.forEach { add(kotlinx.serialization.json.JsonPrimitive(it)) } })
            put("sigil_names", buildJsonArray { derived.sigilNames.forEach { add(kotlinx.serialization.json.JsonPrimitive(it)) } })
            put("sigil_fingerprint", derived.sigilFingerprint)
            put("status", "awaiting_confirm")
            put("expires_at", expiresAt)
        }.toString()
        writeJsonResponse(output, 200, respJson)
    }

    private fun handleHandshakeConfirm(bodyBytes: ByteArray, output: OutputStream) {
        val reqObj = runCatching {
            GazeDropJsonCodec.json.parseToJsonElement(bodyBytes.toString(Charsets.UTF_8)).jsonObject
        }.getOrNull() ?: return writeJsonResponse(output, 400, """{"error":"invalid_json"}""")

        val sessionId = reqObj["session_id"]?.jsonPrimitive?.content.orEmpty()
        val proof = reqObj["proof"]?.jsonPrimitive?.content.orEmpty()
        val active = sessions[sessionId] ?: return writeJsonResponse(output, 404, """{"error":"session_not_found"}""")

        if (!constantTimeEquals(active.confirmProof, proof)) {
            return writeJsonResponse(output, 403, """{"error":"invalid_proof"}""")
        }
        val locked = active.session.copy(status = "locked")
        sessions[sessionId] = active.copy(session = locked)
        onSessionEstablished(locked)

        val respJson = buildJsonObject {
            put("session_id", locked.sessionId)
            put("status", "locked")
            put("sigil", locked.sigil)
            put("expires_at", locked.expiresAt)
        }.toString()
        writeJsonResponse(output, 200, respJson)
    }

    private fun handleReceiveCapsule(headers: Map<String, String>, bodyBytes: ByteArray, output: OutputStream) {
        val reqObj = runCatching {
            GazeDropJsonCodec.json.parseToJsonElement(bodyBytes.toString(Charsets.UTF_8)).jsonObject
        }.getOrNull() ?: return writeJsonResponse(output, 400, """{"error":"invalid_json"}""")

        val sessionId = headers["x-gazedrop-session"]
            ?: reqObj["session_id"]?.jsonPrimitive?.content.orEmpty()
        val session = validateBearerIfSessionExists(sessionId, headers)
            ?: return writeJsonResponse(output, 403, """{"error":"invalid_session_token"}""")

        val capsuleObj = reqObj["capsule"]?.jsonObject ?: reqObj
        val capsule = GazeDropJsonCodec.parseContextCapsule(capsuleObj)
        val itemId = "hd-${UUID.randomUUID().toString().take(10)}"
        val item = InboxItem(
            id = itemId,
            kind = "capsule",
            status = "pending_approval",
            sessionId = sessionId,
            sigil = session.sigil.ifBlank { capsule.sender.sigil },
            sigilSymbols = session.sigilSymbols.ifEmpty { capsule.sender.sigil.split(' ').filter { it.isNotBlank() } },
            sender = capsule.sender.copy(
                peerId = capsule.sender.peerId.ifBlank { session.peerId },
                displayName = capsule.sender.displayName.ifBlank { session.peerName },
                sigil = session.sigil.ifBlank { capsule.sender.sigil },
            ),
            capsule = capsule,
            receivedAt = Instant.now().toString(),
            isLocalHeadsetInbox = true,
        )
        onIncomingConsentItem(item)
        writeJsonResponse(output, 200, """{"id":"$itemId","status":"pending_approval","sigil":"${item.sigil}"}""")
    }

    private fun handleReceiveUpload(
        headers: Map<String, String>,
        input: BufferedInputStream,
        contentLength: Long,
        output: OutputStream,
    ) {
        val sessionId = headers["x-gazedrop-session"].orEmpty()
        val session = validateBearerIfSessionExists(sessionId, headers)
            ?: return writeJsonResponse(output, 403, """{"error":"invalid_session_token"}""")

        val rawName = headers["x-gazedrop-filename"].orEmpty().ifBlank { "beam-${System.currentTimeMillis()}.bin" }
        val safeName = rawName.replace(Regex("""[^A-Za-z0-9._\-\u4E00-\u9FFF]"""), "_").take(96)
        val mime = headers["x-gazedrop-mime"].orEmpty().ifBlank { "application/octet-stream" }
        val kind = headers["x-gazedrop-kind"].orEmpty().ifBlank { "file" }
        val expectedSha = headers["x-gazedrop-sha256"].orEmpty().lowercase()
        val senderId = headers["x-gazedrop-sender-id"].orEmpty().ifBlank { session.peerId }
        val senderName = headers["x-gazedrop-sender-name"].orEmpty().ifBlank { session.peerName.ifBlank { "LAN Peer" } }

        val stageDir = File(context.cacheDir, "gazedrop_pending").apply { mkdirs() }
        val itemId = "hdf-${UUID.randomUUID().toString().take(10)}"
        val stagedFile = File(stageDir, "${itemId}_$safeName")

        val digest = java.security.MessageDigest.getInstance("SHA-256")
        var written = 0L
        stagedFile.outputStream().use { out ->
            val buf = ByteArray(64 * 1024)
            var remaining = contentLength
            while (remaining > 0L) {
                val toRead = minOf(buf.size.toLong(), remaining).toInt()
                val n = input.read(buf, 0, toRead)
                if (n <= 0) break
                out.write(buf, 0, n)
                digest.update(buf, 0, n)
                written += n
                remaining -= n
            }
        }
        val actualSha = with(X25519CyberSigil) { digest.digest().toHexLower() }
        val verified = expectedSha.isBlank() || expectedSha == actualSha
        if (!verified) {
            stagedFile.delete()
            return writeJsonResponse(output, 400, """{"error":"sha256_mismatch"}""")
        }

        pendingFiles[itemId] = stagedFile
        val transfer = TransferRecord(
            transferId = itemId,
            direction = "receive",
            kind = kind,
            peerId = senderId,
            peerName = senderName,
            sessionId = sessionId,
            sigil = session.sigil,
            filename = safeName,
            mimeType = mime,
            bytesSent = written,
            totalBytes = written,
            percent = 100.0,
            sha256 = actualSha,
            sha256Verified = verified,
            status = "pending_approval",
            startedAt = Instant.now().toString(),
            completedAt = Instant.now().toString(),
        )
        val item = InboxItem(
            id = itemId,
            kind = kind,
            status = "pending_approval",
            sessionId = sessionId,
            sigil = session.sigil,
            sigilSymbols = session.sigilSymbols,
            sender = CapsuleSender(
                peerId = senderId,
                displayName = senderName,
                deviceKind = session.peerKind,
                sigil = session.sigil,
            ),
            transfer = transfer,
            receivedAt = Instant.now().toString(),
            isLocalHeadsetInbox = true,
        )
        onIncomingConsentItem(item)
        val respJson = buildJsonObject {
            put("transfer_id", itemId)
            put("filename", safeName)
            put("bytes_sent", written)
            put("total_bytes", written)
            put("percent", 100.0)
            put("sha256", actualSha)
            put("sha256_verified", verified)
            put("status", "pending_approval")
        }.toString()
        writeJsonResponse(output, 200, respJson)
    }

    private fun validateBearerIfSessionExists(sessionId: String, headers: Map<String, String>): GazeSession? {
        if (sessionId.isBlank()) return null
        val active = sessions[sessionId] ?: return null
        if (active.session.status != "locked") return null

        val expiresAt = runCatching { Instant.parse(active.session.expiresAt) }.getOrNull()
        if (expiresAt != null && Instant.now().isAfter(expiresAt)) {
            sessions.remove(sessionId)
            return null
        }

        val auth = headers["authorization"].orEmpty().trim()
        if (!auth.startsWith("Bearer ", ignoreCase = true)) return null
        val token = auth.substring(7).trim()
        if (token.isEmpty() || active.session.sessionToken.isBlank()) return null
        if (!constantTimeEquals(active.session.sessionToken, token)) return null

        return active.session
    }

    private fun constantTimeEquals(a: String, b: String): Boolean {
        if (a.length != b.length) return false
        var diff = 0
        for (i in a.indices) diff = diff or (a[i].code xor b[i].code)
        return diff == 0
    }

    private fun readAsciiLine(input: BufferedInputStream): String? {
        val baos = ByteArrayOutputStream()
        var prev = -1
        while (true) {
            val b = input.read()
            if (b == -1) return if (baos.size() == 0) null else baos.toString("ISO-8859-1")
            if (b == '\n'.code) {
                val raw = baos.toByteArray()
                val len = if (prev == '\r'.code && raw.isNotEmpty()) raw.size - 1 else raw.size
                return String(raw, 0, len, Charsets.ISO_8859_1)
            }
            baos.write(b)
            prev = b
        }
    }

    private fun readFixedBytes(input: BufferedInputStream, len: Long): ByteArray {
        val out = ByteArray(len.toInt())
        var offset = 0
        while (offset < out.size) {
            val n = input.read(out, offset, out.size - offset)
            if (n <= 0) break
            offset += n
        }
        return if (offset == out.size) out else out.copyOf(offset)
    }

    private fun writeJsonResponse(output: OutputStream, statusCode: Int, jsonBody: String) {
        val reason = when (statusCode) {
            200 -> "OK"
            400 -> "Bad Request"
            403 -> "Forbidden"
            404 -> "Not Found"
            else -> "Error"
        }
        val bytes = jsonBody.toByteArray(Charsets.UTF_8)
        val header = "HTTP/1.1 $statusCode $reason\r\n" +
            "Content-Type: application/json; charset=utf-8\r\n" +
            "Content-Length: ${bytes.size}\r\n" +
            "Connection: close\r\n\r\n"
        output.write(header.toByteArray(Charsets.US_ASCII))
        output.write(bytes)
        output.flush()
    }
}
