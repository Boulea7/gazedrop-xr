package dev.gazedrop.xr.network

import android.content.ContentValues
import android.content.Context
import android.os.Environment
import android.provider.MediaStore
import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.CapsuleSender
import dev.gazedrop.xr.model.ContextCapsule
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.model.IncomingFileProgress
import dev.gazedrop.xr.model.TransferRecord
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.EOFException
import java.io.File
import java.io.IOException
import java.io.OutputStream
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.ServerSocket
import java.net.Socket
import java.security.MessageDigest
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
class LocalPeerReceiverServer internal constructor(
    stagingDirectory: File,
    private val publishDownload: (File, TransferRecord) -> String,
    private val selfProvider: () -> IdentityCard,
    private val onSessionEstablished: (GazeSession) -> Unit,
    private val onIncomingConsentItem: (InboxItem) -> Unit,
    private val onIncomingProgress: (String, IncomingFileProgress?) -> Unit = { _, _ -> },
    private val clock: () -> Instant = { Instant.now() },
    // T40: inject a budgeted staging instance in tests; production uses the 64-entry / 2 GiB defaults.
    private val staging: IncomingFileStaging = IncomingFileStaging(stagingDirectory),
) {
    constructor(
        context: Context,
        selfProvider: () -> IdentityCard,
        onSessionEstablished: (GazeSession) -> Unit,
        onIncomingConsentItem: (InboxItem) -> Unit,
        onIncomingProgress: (String, IncomingFileProgress?) -> Unit = { _, _ -> },
    ) : this(
        File(context.cacheDir, "gazedrop_pending"),
        { file, record -> saveDownload(context, file, record) },
        selfProvider, onSessionEstablished, onIncomingConsentItem, onIncomingProgress,
    )

    private data class ActiveInboundSession(
        val session: GazeSession,
        val confirmProof: String,
    )

    private val sessions = ConcurrentHashMap<String, ActiveInboundSession>()
    private data class PendingFile(val file: File, val record: TransferRecord)

    private val pendingFiles = ConcurrentHashMap<String, PendingFile>()
    private val receipts = ConcurrentHashMap<String, TransferRecord>()
    // G1/T03: a receiver may approve long after the pairing TTL (max 1h) lapses. The file
    // receipt and the sender's token digest therefore outlive the session for a fixed 24h
    // decision window, so the slow decision stays queryable and authenticated.
    private data class ReceiptRetention(val tokenDigest: String, val retainUntil: Instant)
    private val receiptRetention = ConcurrentHashMap<String, ReceiptRetention>()
    private data class ExcerptKey(val sessionId: String, val capsuleId: String)
    private data class ExcerptReceipt(
        val itemId: String, val senderTokenHash: String?, val retainUntil: Instant, val status: String = "pending_approval",
    )
    private val excerptReceipts = mutableMapOf<ExcerptKey, ExcerptReceipt>()

    private var serverSocket: ServerSocket? = null
    private var acceptJob: Job? = null

    val boundPort: Int?
        get() = serverSocket?.localPort?.takeIf { it > 0 }

    fun start(scope: CoroutineScope, preferredPort: Int = 9498, bindAddress: InetAddress? = null): Int? {
        stop()
        val socket = runCatching {
            ServerSocket().apply {
                reuseAddress = true
                bind(InetSocketAddress(bindAddress, preferredPort))
            }
        }.getOrElse {
            runCatching {
                ServerSocket().apply {
                    reuseAddress = true
                    bind(InetSocketAddress(bindAddress, 0))
                }
            }.getOrNull()
        } ?: return null

        serverSocket = socket
        acceptJob = scope.launch(Dispatchers.IO) {
            while (isActive && !socket.isClosed) {
                val client = runCatching { socket.accept() }.getOrNull() ?: break
                launch(Dispatchers.IO) {
                    // A disconnected socket or malformed request must not cancel the listener.
                    runCatching { handleClient(client) }
                }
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

    @Synchronized
    fun approveLocalFile(itemId: String): String? {
        val pending = pendingFiles[itemId] ?: return null
        // Keep the staging entry until publishing succeeds so the same request can be retried.
        val location = runCatching { publishDownload(pending.file, pending.record) }.getOrNull() ?: return null
        pendingFiles.remove(itemId)
        staging.discard(pending.file)
        receipts.computeIfPresent(itemId) { _, previous -> previous.copy(status = "completed", recipientDecision = "saved") }
        return location
    }

    @Synchronized
    fun rejectLocalFile(itemId: String) {
        val pending = pendingFiles.remove(itemId) ?: return
        staging.discard(pending.file)
        receipts.computeIfPresent(itemId) { _, previous -> previous.copy(status = "rejected", recipientDecision = "rejected") }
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

            pruneExpiredSessions()
            val headers = LinkedHashMap<String, String>()
            var headerCount = 0
            while (true) {
                val line = readAsciiLine(input) ?: break
                if (line.isEmpty()) break
                if (++headerCount > 96) return writeJsonResponse(output, 400, """{"error":"invalid_headers"}""")
                val colon = line.indexOf(':')
                if (colon > 0) {
                    val key = line.substring(0, colon).trim().lowercase()
                    if (key in setOf("authorization", "content-length", "x-gazedrop-session", "x-gazedrop-capsule-id") && key in headers) {
                        return writeJsonResponse(output, 400, """{"error":"repeated_header"}""")
                    }
                    headers[key] = line.substring(colon + 1).trim()
                }
            }
            val contentLength = headers["content-length"]?.toLongOrNull() ?: -1L
            if (method == "POST" && (contentLength < 0 || headers.containsKey("transfer-encoding"))) {
                return writeJsonResponse(output, 411, """{"error":"content_length_required"}""")
            }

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

                method == "POST" && parts[1] == "/api/v1/capsules/text-excerpt" -> {
                    val session = authenticatedSession(headers["x-gazedrop-session"].orEmpty(), headers)
                        ?: return writeJsonResponse(output, 403, """{"error":"invalid_session_token"}""")
                    if (headers["content-type"]?.substringBefore(';')?.trim()?.lowercase() != "application/json") {
                        return writeJsonResponse(output, 415, """{"error":"json_required"}""")
                    }
                    if (contentLength !in 1L..GazeDropJsonCodec.excerptEnvelopeBytes.toLong()) {
                        return writeJsonResponse(output, 413, """{"error":"excerpt_size"}""")
                    }
                    val capsule = runCatching {
                        GazeDropJsonCodec.decodeManualExcerpt(
                            GazeDropJsonCodec.excerptObject(readFixedBytes(input, contentLength)), session.sessionId,
                        )
                    }.getOrNull() ?: return writeJsonResponse(output, 400, """{"error":"invalid_excerpt"}""")
                    receiveExcerpt(session, capsule, output)
                }

                method == "GET" && parts[1] == path && path.startsWith("/api/v1/capsules/") && path.endsWith("/receipt") -> {
                    val id = path.removePrefix("/api/v1/capsules/").removeSuffix("/receipt")
                    val session = authenticatedSession(headers["x-gazedrop-session"].orEmpty(), headers)
                        ?: return writeJsonResponse(output, 403, """{"error":"invalid_session_token"}""")
                    val capsuleId = headers["x-gazedrop-capsule-id"].orEmpty()
                    val key = ExcerptKey(session.sessionId, capsuleId)
                    val receipt = synchronized(excerptReceipts) { excerptReceipts[key] }
                    if (!GazeDropJsonCodec.excerptInboxId.matches(id) || !GazeDropJsonCodec.isExcerptId(capsuleId) ||
                        receipt == null || receipt.itemId != id || receipt.senderTokenHash == null ||
                        !constantTimeEquals(receipt.senderTokenHash, tokenDigest(session))
                    ) return writeJsonResponse(output, 404, """{"error":"receipt_not_found"}""")
                    writeExcerptReceipt(output, key, receipt, 200)
                }

                method == "GET" && path.startsWith("/api/v1/transfers/") && path.endsWith("/receipt") -> {
                    val itemId = path.removePrefix("/api/v1/transfers/").removeSuffix("/receipt")
                    val sessionId = headers["x-gazedrop-session"].orEmpty()
                    val session = authenticatedSession(sessionId, headers)
                    when {
                        session != null -> {
                            val receipt = receipts[itemId]?.takeIf { it.sessionId == session.sessionId }
                                ?: return writeJsonResponse(output, 404, """{"error":"receipt_not_found"}""")
                            writeReceipt(output, receipt)
                        }
                        // Pairing TTL expired but the 24h decision window is open: the sender
                        // still proves possession of the session token via its retained digest.
                        authorizeRetainedReceipt(itemId, sessionId, headers) ->
                            writeReceipt(output, checkNotNull(receipts[itemId]))
                        else -> writeJsonResponse(output, 403, """{"error":"invalid_session_token"}""")
                    }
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

        val now = clock()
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
        if (initPeerId.isBlank()) {
            return writeJsonResponse(output, 400, """{"error":"invalid_peer"}""")
        }
        if (sessions.putIfAbsent(sessionId, ActiveInboundSession(gazeSession, derived.confirmProof)) != null) {
            return writeJsonResponse(output, 409, """{"error":"session_already_exists"}""")
        }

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
        val active = sessions[sessionId]?.takeIf { isCurrent(it.session) }
            ?: return writeJsonResponse(output, 404, """{"error":"session_not_found"}""")

        if (!constantTimeEquals(active.confirmProof, proof)) {
            return writeJsonResponse(output, 403, """{"error":"invalid_proof"}""")
        }
        val locked = active.session.copy(status = "locked")
        if (active.session.status != "locked") {
            if (!sessions.replace(sessionId, active, active.copy(session = locked))) {
                return writeJsonResponse(output, 409, """{"error":"pairing_changed"}""")
            }
            onSessionEstablished(locked)
        }

        val respJson = buildJsonObject {
            put("session_id", locked.sessionId)
            put("status", "locked")
            put("sigil", locked.sigil)
            put("expires_at", locked.expiresAt)
        }.toString()
        writeJsonResponse(output, 200, respJson)
    }

    /** A failed private save leaves the receipt pending so the owner can retry. */
    fun recordExcerptDecision(
        itemId: String,
        capsuleId: String,
        saved: Boolean,
        beforeCommit: () -> Unit = {},
    ): Boolean = synchronized(excerptReceipts) {
        pruneExcerptReceipts()
        val entry = excerptReceipts.entries.firstOrNull { it.value.itemId == itemId && it.key.capsuleId == capsuleId }
            ?: return@synchronized false
        if (entry.value.status != "pending_approval") return@synchronized false
        beforeCommit()
        entry.setValue(entry.value.copy(status = if (saved) "saved" else "rejected", retainUntil = clock().plusSeconds(3600)))
        true
    }

    private fun receiveExcerpt(session: GazeSession, capsule: ContextCapsule, output: OutputStream) {
        val key = ExcerptKey(session.sessionId, capsule.id)
        val receipt = synchronized(excerptReceipts) {
            if (key in excerptReceipts) return writeJsonResponse(output, 409, """{"error":"duplicate_excerpt"}""")
            if (excerptReceipts.size >= 256 || excerptReceipts.values.count { it.status == "pending_approval" } >= 64) {
                return writeJsonResponse(output, 429, """{"error":"inbox_full"}""")
            }
            val pending = ExcerptReceipt("hd-${UUID.randomUUID()}", tokenDigest(session), clock().plusSeconds(24 * 3600L))
            val item = InboxItem(
                id = pending.itemId, kind = "text_excerpt", status = pending.status,
                capsuleId = capsule.id, sessionId = session.sessionId, sigil = session.sigil,
                sigilSymbols = session.sigilSymbols, sigilNames = session.sigilNames,
                sender = CapsuleSender(peerId = session.peerId, displayName = session.peerName, deviceKind = session.peerKind),
                capsule = capsule, receivedAt = Instant.now().toString(), isLocalHeadsetInbox = true,
            )
            excerptReceipts[key] = pending
            try {
                onIncomingConsentItem(item)
            } catch (_: Exception) {
                excerptReceipts.remove(key)
                return writeJsonResponse(output, 500, """{"error":"inbox_unavailable"}""")
            }
            pending
        }
        writeExcerptReceipt(output, key, receipt, 202)
    }

    private fun tokenDigest(session: GazeSession): String = tokenDigest(session.sessionToken)

    private fun writeExcerptReceipt(output: OutputStream, key: ExcerptKey, receipt: ExcerptReceipt, code: Int) {
        val body = buildJsonObject {
            put("id", receipt.itemId)
            put("kind", "capsule")
            put("session_id", key.sessionId)
            put("capsule_id", key.capsuleId)
            put("status", receipt.status)
        }
        writeJsonResponse(output, code, body.toString())
    }

    private fun handleReceiveUpload(
        headers: Map<String, String>,
        input: BufferedInputStream,
        contentLength: Long,
        output: OutputStream,
    ) {
        val sessionId = headers["x-gazedrop-session"].orEmpty()
        val session = authenticatedSession(sessionId, headers)
            ?: return writeJsonResponse(output, 403, """{"error":"invalid_session_token"}""")

        val safeName = FileTransferWire.receivedName(headers["x-gazedrop-filename-utf8"], headers["x-gazedrop-filename"])
        val mime = headers["x-gazedrop-mime"].orEmpty().ifBlank { "application/octet-stream" }
        val kind = headers["x-gazedrop-kind"]?.takeIf { it in setOf("image", "clipboard") } ?: "file"
        val expectedSha = headers["x-gazedrop-sha256"].orEmpty()
        val declaredSize = headers["x-gazedrop-size"]
        if (contentLength > (2L shl 30) ||
            (declaredSize != null && declaredSize.toLongOrNull() != contentLength)
        ) return writeJsonResponse(output, 400, """{"error":"invalid_file_size"}""")
        if (!FileTransferWire.sha256Pattern.matches(expectedSha)) {
            return writeJsonResponse(output, 400, """{"error":"sha256_required"}""")
        }

        val itemId = "hdf-${UUID.randomUUID()}"
        val stagedFile = runCatching { staging.reserve(contentLength) }.getOrNull()
            ?: return writeJsonResponse(output, 507, """{"error":"pending_storage_full"}""")
        val progress = IncomingFileProgress(itemId, sessionId, safeName, mime, session.peerName, 0, contentLength)
        val actualSha = try {
            stagedFile.outputStream().use { file ->
                FileTransferWire.copyAndHash(input, file, contentLength) { count ->
                    onIncomingProgress(itemId, progress.copy(bytesReceived = count))
                }
            }
        } catch (err: IOException) {
            staging.discard(stagedFile)
            return writeJsonResponse(output, 400, """{"error":"incomplete_upload"}""")
        } finally {
            onIncomingProgress(itemId, null)
        }
        if (!actualSha.equals(expectedSha, ignoreCase = true)) {
            staging.discard(stagedFile)
            return writeJsonResponse(output, 400, """{"error":"sha256_mismatch"}""")
        }

        val transfer = TransferRecord(
            transferId = itemId,
            direction = "receive",
            kind = kind,
            peerId = session.peerId,
            peerName = session.peerName,
            sessionId = sessionId,
            sigil = session.sigil,
            filename = safeName,
            mimeType = mime,
            bytesSent = contentLength,
            totalBytes = contentLength,
            percent = 100.0,
            sha256 = actualSha,
            sha256Verified = true,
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
            sigilNames = session.sigilNames,
            sender = CapsuleSender(
                peerId = session.peerId,
                displayName = session.peerName,
                deviceKind = session.peerKind,
                sigil = session.sigil,
            ),
            transfer = transfer,
            receivedAt = Instant.now().toString(),
            isLocalHeadsetInbox = true,
        )
        pendingFiles[itemId] = PendingFile(stagedFile, transfer)
        receipts[itemId] = transfer
        receiptRetention[itemId] = ReceiptRetention(
            tokenDigest = tokenDigest(session),
            retainUntil = clock().plusSeconds(RECEIPT_RETENTION_SECONDS),
        )
        onIncomingConsentItem(item)
        writeReceipt(output, transfer)
    }

    private fun writeReceipt(output: OutputStream, record: TransferRecord) {
        val json = buildJsonObject {
            put("transfer_id", record.transferId)
            put("session_id", record.sessionId)
            put("filename", record.filename)
            put("bytes_sent", record.bytesSent)
            put("total_bytes", record.totalBytes)
            put("percent", record.percent)
            put("sha256", record.sha256)
            put("sha256_verified", record.sha256Verified)
            put("status", record.status)
            record.recipientDecision?.let { put("recipient_decision", it) }
        }
        writeJsonResponse(output, 200, json.toString())
    }

    private fun isCurrent(session: GazeSession): Boolean =
        Instant.parse(session.expiresAt).isAfter(clock())

    private fun pruneExpiredSessions() {
        val now = clock()
        sessions.forEach { (id, active) ->
            if (!isCurrent(active.session)) sessions.remove(id, active)
        }
        // G1/T03: receipt lifetime is independent of the pairing TTL. Only the 24h retention
        // window removes file receipts; an expired session must not delete pending/decided receipts.
        receipts.entries.removeIf { (id, _) ->
            val retention = receiptRetention[id]
            retention == null || !retention.retainUntil.isAfter(now)
        }
        receiptRetention.entries.removeIf { !it.value.retainUntil.isAfter(now) }
        synchronized(excerptReceipts) { pruneExcerptReceipts() }
    }

    /**
     * Authenticates a receipt query after the pairing session has expired. The retained value is
     * only the SHA-256 digest of the session token (same material as excerpt receipts), and the
     * check is constant-time. The receipt must belong to the session id carried in the header.
     */
    private fun authorizeRetainedReceipt(itemId: String, sessionId: String, headers: Map<String, String>): Boolean {
        if (sessionId.isBlank()) return false
        val retention = receiptRetention[itemId] ?: return false
        if (!retention.retainUntil.isAfter(clock())) return false
        val record = receipts[itemId] ?: return false
        if (record.sessionId != sessionId) return false
        val token = bearerToken(headers) ?: return false
        return constantTimeEquals(retention.tokenDigest, tokenDigest(token))
    }

    private fun bearerToken(headers: Map<String, String>): String? {
        val auth = headers["authorization"].orEmpty().trim()
        if (!auth.startsWith("Bearer ", ignoreCase = true)) return null
        return auth.substring(7).trim().takeIf { it.isNotEmpty() }
    }

    private fun tokenDigest(token: String): String =
        X25519CyberSigil.sha256Hex(token.toByteArray(Charsets.UTF_8))

    // Holds only receipt metadata. User-approved private files have an independent lifetime.
    private fun pruneExcerptReceipts() {
        val now = clock()
        val entries = excerptReceipts.iterator()
        while (entries.hasNext()) {
            val entry = entries.next()
            if (!entry.value.retainUntil.isAfter(now)) entries.remove()
            else if (entry.value.senderTokenHash != null) {
                val live = sessions[entry.key.sessionId]?.session
                if (live == null || !isCurrent(live)) entry.setValue(entry.value.copy(senderTokenHash = null))
            }
        }
    }

    private fun authenticatedSession(sessionId: String, headers: Map<String, String>): GazeSession? {
        if (sessionId.isBlank()) return null
        val active = sessions[sessionId] ?: return null
        if (active.session.status != "locked") return null

        if (!isCurrent(active.session)) return null

        val token = bearerToken(headers) ?: return null
        if (active.session.sessionToken.isBlank()) return null
        if (!constantTimeEquals(active.session.sessionToken, token)) return null

        return active.session
    }

    private fun constantTimeEquals(a: String, b: String): Boolean {
        return MessageDigest.isEqual(a.toByteArray(Charsets.UTF_8), b.toByteArray(Charsets.UTF_8))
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
            if (baos.size() >= 8 * 1024) throw IOException("Request header is too long")
            baos.write(b)
            prev = b
        }
    }

    private fun readFixedBytes(input: BufferedInputStream, len: Long): ByteArray {
        val out = ByteArray(len.toInt())
        var offset = 0
        while (offset < out.size) {
            val n = input.read(out, offset, out.size - offset)
            if (n <= 0) throw EOFException("Incomplete request")
            offset += n
        }
        return out
    }

    private fun writeJsonResponse(output: OutputStream, statusCode: Int, jsonBody: String) {
        val reason = when (statusCode) {
            200 -> "OK"
            202 -> "Accepted"
            409 -> "Conflict"
            413 -> "Payload Too Large"
            415 -> "Unsupported Media Type"
            429 -> "Too Many Requests"
            500 -> "Internal Server Error"
            400 -> "Bad Request"
            403 -> "Forbidden"
            404 -> "Not Found"
            507 -> "Insufficient Storage"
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

    companion object {
        /** How long a file receipt stays queryable after upload, independent of pairing TTL (G1/T03). */
        internal const val RECEIPT_RETENTION_SECONDS: Long = 24L * 60 * 60
    }
}

private fun saveDownload(context: Context, source: File, record: TransferRecord): String {
    val resolver = context.contentResolver
    val values = ContentValues().apply {
        put(MediaStore.Downloads.DISPLAY_NAME, record.filename)
        put(MediaStore.Downloads.MIME_TYPE, record.mimeType.substringBefore(';'))
        put(MediaStore.Downloads.RELATIVE_PATH, "${Environment.DIRECTORY_DOWNLOADS}/GazeDrop/")
        put(MediaStore.Downloads.IS_PENDING, 1)
    }
    // Insert reserves a fresh item and MediaStore chooses a unique filename when one already exists.
    val collection = MediaStore.Downloads.getContentUri(MediaStore.VOLUME_EXTERNAL_PRIMARY)
    val uri = resolver.insert(collection, values) ?: throw IOException("Downloads is unavailable")
    try {
        val out = resolver.openOutputStream(uri) ?: throw IOException("Cannot open download")
        out.use { target ->
            source.inputStream().use { input ->
                if (input.copyTo(target) != record.totalBytes) throw IOException("Incomplete save")
            }
        }
        val visible = ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }
        if (resolver.update(uri, visible, null, null) != 1) throw IOException("Could not publish download")
        return uri.toString()
    } catch (error: Exception) {
        runCatching { resolver.delete(uri, null, null) }
        throw error
    }
}
