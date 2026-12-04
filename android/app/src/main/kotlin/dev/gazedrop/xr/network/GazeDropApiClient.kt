package dev.gazedrop.xr.network

import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.ContextCapsule
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.model.KiroshiScanResult
import dev.gazedrop.xr.model.TransferRecord
import java.io.IOException
import java.io.InputStream
import java.time.Instant
import java.util.UUID
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import okhttp3.Call
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.BufferedSink

/**
 * Real REST + WebSocket client for GazeDrop XR:
 * - Connects to companion `gazedropd` (`http://127.0.0.1:9499` via wireless `adb reverse`)
 * - Connects directly to LAN peers (`http://<lan-host>:<port>`) strictly verified by [LanHostGuard]
 * - Executes authentic RFC 7748 X25519 ECDH handshakes + 4-symbol Cyber-Sigil mutual verification
 * - Streams files/screenshots/clipboard with real byte/speed progress & SHA-256 verification
 */
class GazeDropApiClient(
    baseClient: OkHttpClient = OkHttpClient.Builder()
        .connectTimeout(4, TimeUnit.SECONDS)
        .readTimeout(20, TimeUnit.SECONDS)
        .writeTimeout(60, TimeUnit.SECONDS)
        .pingInterval(15, TimeUnit.SECONDS)
        .build(),
) {
    private val lanTransport = LanTransport(baseClient.dns)
    private val http = lanTransport.client(baseClient)
    private val jsonMedia = "application/json; charset=utf-8".toMediaType()

    private fun requireAllowed(url: String) {
        if (!LanHostGuard.isAllowedLanOrLoopbackUrl(url)) {
            throw SecurityException("Blocked non-LAN cleartext endpoint: $url")
        }
    }

    private fun requirePairedSession(baseUrl: String, session: GazeSession) {
        require(session.status == "locked" && session.sessionId.isNotBlank() && session.peerId.isNotBlank() && session.sessionToken.isNotBlank() &&
            session.targetUrl.trimEnd('/') == baseUrl.trimEnd('/') &&
            Instant.parse(session.expiresAt).isAfter(Instant.now())
        ) { "Pair the selected device again" }
    }

    suspend fun discoverCompanion(baseUrl: String, announce: IdentityCard?): List<IdentityCard> =
        withContext(Dispatchers.IO) {
            requireAllowed(baseUrl)
            val base = baseUrl.trimEnd('/')
            fun read(path: String): JsonObject? = runCatching {
                val request = Request.Builder().url("$base/api/v1/$path").get().build()
                http.newCall(request).execute().use { response ->
                    if (!response.isSuccessful) return@runCatching null
                    GazeDropJsonCodec.json.parseToJsonElement(response.body?.string().orEmpty()).jsonObject
                }
            }.getOrNull()

            val snapshot = read("peers")?.let { runCatching { GazeDropJsonCodec.parsePeersSnapshot(it) }.getOrNull() }
            val host = snapshot?.self
            if (host != null && host.peerId.isNotBlank()) {
                if (announce != null) announceSelf(base, announce)
                return@withContext listOf(host.copy(isCompanionHost = true)) + snapshot.peers
            }
            // A dedicated file tunnel exposes only its own public identity.
            val identity = read("self")?.let { GazeDropJsonCodec.parseIdentityCard(it, isCompanionHost = true) }
            listOfNotNull(identity?.takeIf { it.peerId.isNotBlank() })
        }

    suspend fun fetchInbox(baseUrl: String): Result<List<InboxItem>> =
        withContext(Dispatchers.IO) {
            runCatching {
                val url = "${baseUrl.trimEnd('/')}/api/v1/inbox"
                requireAllowed(url)
                val req = Request.Builder().url(url).get().build()
                http.newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) throw IOException("GET /api/v1/inbox failed: HTTP ${resp.code}")
                    val body = resp.body?.string().orEmpty()
                    val obj = GazeDropJsonCodec.json.parseToJsonElement(body).jsonObject
                    GazeDropJsonCodec.parseInboxList(obj)
                }
            }
        }

    suspend fun fetchTransfers(baseUrl: String): Result<List<TransferRecord>> =
        withContext(Dispatchers.IO) {
            runCatching {
                val url = "${baseUrl.trimEnd('/')}/api/v1/transfers"
                requireAllowed(url)
                val req = Request.Builder().url(url).get().build()
                http.newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) throw IOException("GET /api/v1/transfers failed: HTTP ${resp.code}")
                    val body = resp.body?.string().orEmpty()
                    val obj = GazeDropJsonCodec.json.parseToJsonElement(body).jsonObject
                    GazeDropJsonCodec.parsePeersSnapshot(obj).transfers
                }
            }
        }

    suspend fun announceSelf(baseUrl: String, selfCard: IdentityCard): Result<Unit> =
        withContext(Dispatchers.IO) {
            runCatching {
                val url = "${baseUrl.trimEnd('/')}/api/v1/peers/announce"
                requireAllowed(url)
                val payload = GazeDropJsonCodec.encodeIdentityCard(selfCard).toString()
                val req = Request.Builder()
                    .url(url)
                    .post(payload.toRequestBody(jsonMedia))
                    .build()
                http.newCall(req).execute().use { resp ->
                    if (!resp.isSuccessful) throw IOException("POST /api/v1/peers/announce failed: HTTP ${resp.code}")
                }
            }
        }

    /**
     * Direct peer-to-peer X25519 ECDH Gaze-Lock handshake:
     * 1. Generates ephemeral X25519 keypair + 16-byte nonceA
     * 2. POST /api/v1/handshake/init -> receives responder ephemeral pub + nonceB + responder sigil
     * 3. Independently computes X25519 shared secret, 4-symbol Cyber-Sigil, session token & confirm proof
     * 4. Verifies mutual sigil equality before confirming
     * 5. POST /api/v1/handshake/confirm with HMAC proof
     */
    suspend fun performDirectX25519Handshake(
        targetBaseUrl: String,
        selfCard: IdentityCard,
        ttlSeconds: Int = 900,
        expectedPeerId: String? = null,
    ): Result<GazeSession> = withContext(Dispatchers.IO) {
        runCatching {
            requireAllowed(targetBaseUrl)
            val base = lanTransport.pinPeer(targetBaseUrl.toHttpUrl()).toString().trimEnd('/')

            val sessionId = "gd-${UUID.randomUUID().toString().take(12)}"
            val kp = X25519CyberSigil.generateKeyPair()
            val nonceA = X25519CyberSigil.randomBytes(16)

            val initPayload = buildJsonObject {
                put("session_id", sessionId)
                put("initiator_peer_id", selfCard.peerId)
                put("initiator_name", selfCard.displayName)
                put("initiator_kind", selfCard.deviceKind)
                put("initiator_pub_b64", X25519CyberSigil.toBase64(kp.publicKey))
                put("nonce_a_b64", X25519CyberSigil.toBase64(nonceA))
                put("ttl_seconds", ttlSeconds)
            }.toString()

            val initReq = Request.Builder()
                .url("$base/api/v1/handshake/init")
                .post(initPayload.toRequestBody(jsonMedia))
                .build()

            val initRespObj = http.newCall(initReq).execute().use { resp ->
                if (!resp.isSuccessful) throw IOException("Handshake init failed: HTTP ${resp.code}")
                GazeDropJsonCodec.json.parseToJsonElement(resp.body?.string().orEmpty()).jsonObject
            }
            val wire = GazeDropJsonCodec.parseHandshakeInitResponse(initRespObj)
            if (wire.sessionId != sessionId || wire.responderPeerId.isBlank() ||
                (expectedPeerId != null && expectedPeerId != wire.responderPeerId)
            ) throw IOException("The responding device does not match the selected peer")
            val responderPub = X25519CyberSigil.fromBase64(wire.responderPubB64)
            val nonceB = X25519CyberSigil.fromBase64(wire.nonceBB64)

            val derived = X25519CyberSigil.deriveHandshake(
                privateKey32 = kp.privateKey,
                peerPublicKey32 = responderPub,
                initiatorPub32 = kp.publicKey,
                responderPub32 = responderPub,
                nonceA16 = nonceA,
                nonceB16 = nonceB,
                sessionId = sessionId,
            )

            if (wire.sigil != derived.sigil) {
                throw SecurityException("Pairing verification failed")
            }

            val confirmPayload = buildJsonObject {
                put("session_id", sessionId)
                put("proof", derived.confirmProof)
            }.toString()

            val confirmReq = Request.Builder()
                .url("$base/api/v1/handshake/confirm")
                .post(confirmPayload.toRequestBody(jsonMedia))
                .build()

            val confirmObj = http.newCall(confirmReq).execute().use { resp ->
                if (!resp.isSuccessful) throw IOException("Handshake confirm failed: HTTP ${resp.code}")
                GazeDropJsonCodec.json.parseToJsonElement(resp.body?.string().orEmpty()).jsonObject
            }

            val expiresAt = confirmObj["expires_at"]?.jsonPrimitive?.content.orEmpty()
            if (confirmObj["session_id"]?.jsonPrimitive?.content != sessionId ||
                confirmObj["status"]?.jsonPrimitive?.content != "locked" ||
                confirmObj["sigil"]?.jsonPrimitive?.content != derived.sigil ||
                !Instant.parse(expiresAt).isAfter(Instant.now())
            ) throw IOException("The receiver did not confirm this pairing")

            GazeSession(
                sessionId = sessionId,
                peerId = wire.responderPeerId,
                peerName = wire.responderName,
                peerKind = wire.responderKind,
                targetUrl = base,
                sigil = derived.sigil,
                sigilSymbols = derived.sigilSymbols,
                sigilNames = derived.sigilNames,
                sigilFingerprint = derived.sigilFingerprint,
                status = "locked",
                expiresAt = expiresAt,
                sessionToken = derived.sessionToken,
            )
        }
    }

    /**
     * Companion daemon shortcut for locking a LAN peer via `127.0.0.1:9499/api/v1/gaze/lock`
     * (useful when release network security policy blocks raw RFC1918 IP cleartext from headset).
     */
    suspend fun companionLockPeer(
        companionUrl: String,
        peerId: String,
        targetUrl: String?,
    ): Result<GazeSession> = withContext(Dispatchers.IO) {
        runCatching {
            val url = "${companionUrl.trimEnd('/')}/api/v1/gaze/lock"
            requireAllowed(url)
            val body = buildJsonObject {
                if (peerId.isNotBlank()) put("peer_id", peerId)
                if (!targetUrl.isNullOrBlank()) put("target_url", targetUrl)
                put("auto_confirm", true)
            }.toString()
            val req = Request.Builder().url(url).post(body.toRequestBody(jsonMedia)).build()
            http.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) throw IOException("POST /api/v1/gaze/lock failed: HTTP ${resp.code}")
                val obj = GazeDropJsonCodec.json.parseToJsonElement(resp.body?.string().orEmpty()).jsonObject
                GazeDropJsonCodec.parseGazeSession(obj)
            }
        }
    }

    suspend fun releaseSession(baseUrl: String, sessionId: String): Result<Unit> =
        withContext(Dispatchers.IO) {
            runCatching {
                val url = "${baseUrl.trimEnd('/')}/api/v1/gaze/sessions/$sessionId"
                requireAllowed(url)
                val req = Request.Builder().url(url).delete().build()
                http.newCall(req).execute().use { }
            }
        }

    /**
     * Streams raw file / screenshot / clipboard bytes directly to a locked peer's `/api/v1/transfers/upload`
     * The final progress callback means the complete request body has been flushed.
     */
    suspend fun uploadStreamDirect(
        targetBaseUrl: String,
        session: GazeSession,
        sender: IdentityCard,
        filename: String,
        mimeType: String,
        kind: String,
        totalBytes: Long,
        sha256: String,
        requireConsent: Boolean,
        openInputStream: () -> InputStream,
        onProgress: (bytesSent: Long, totalBytes: Long, speedBytesPerSecond: Double) -> Unit,
        onCallReady: (Call) -> Unit = {},
    ): Result<TransferRecord> = withContext(Dispatchers.IO) {
        runCatching {
            val url = "${targetBaseUrl.trimEnd('/')}/api/v1/transfers/upload"
            requirePairedSession(targetBaseUrl, session)
            require(requireConsent) { "File sharing requires recipient approval" }
            require(totalBytes in 0..FileTransferWire.maxFileBytes && FileTransferWire.sha256Pattern.matches(sha256)) {
                "File details unavailable"
            }
            val safeName = FileTransferWire.safeName(filename)
            val streamingBody = object : RequestBody() {
                override fun contentType() = mimeType.toMediaTypeOrNull() ?: "application/octet-stream".toMediaType()
                override fun contentLength(): Long = totalBytes
                override fun isOneShot(): Boolean = true

                override fun writeTo(sink: BufferedSink) {
                    val buf = ByteArray(64 * 1024)
                    var sent = 0L
                    val startedNs = System.nanoTime()
                    var lastEmitNs = startedNs
                    openInputStream().use { input ->
                        while (sent < totalBytes) {
                            val read = input.read(buf, 0, minOf(buf.size.toLong(), totalBytes - sent).toInt())
                            if (read <= 0) throw IOException("Selected file ended before its measured length")
                            sink.write(buf, 0, read)
                            sent += read
                            val now = System.nanoTime()
                            if (sent < totalBytes && now - lastEmitNs >= 50_000_000L) {
                                onProgress(sent, totalBytes, sent * 1_000_000_000.0 / (now - startedNs).coerceAtLeast(1))
                                lastEmitNs = now
                            }
                        }
                        if (input.read() != -1) throw IOException("Selected file grew after it was measured")
                    }
                    sink.flush()
                    val elapsedNs = (System.nanoTime() - startedNs).coerceAtLeast(1)
                    onProgress(sent, totalBytes, sent * 1_000_000_000.0 / elapsedNs)
                }
            }

            val reqBuilder = Request.Builder()
                .url(url)
                .header("X-GazeDrop-Session", session.sessionId)
                .header("X-GazeDrop-Sender-ID", sender.peerId)
                .header("X-GazeDrop-Sender-Name", FileTransferWire.asciiHeader(sender.displayName))
                .header("X-GazeDrop-Filename", FileTransferWire.asciiHeader(safeName))
                .header("X-GazeDrop-Filename-UTF8", FileTransferWire.encodedName(safeName))
                .header("X-GazeDrop-Mime", mimeType)
                .header("X-GazeDrop-Size", totalBytes.toString())
                .header("X-GazeDrop-SHA256", sha256)
                .header("X-GazeDrop-Kind", kind)
                .post(streamingBody)

            reqBuilder.header("Authorization", "Bearer ${session.sessionToken}")
                .header("X-GazeDrop-Require-Consent", "true")

            // T37/M3: expose the live OkHttp call so the controller can cancel it immediately
            // (closing the socket) when the user stops the transfer; coroutine cancellation alone
            // cannot interrupt the blocking execute()/streaming write.
            val call = http.newCall(reqBuilder.build())
            onCallReady(call)
            call.execute().use { resp ->
                if (!resp.isSuccessful) throw IOException("Upload failed (HTTP ${resp.code})")
                FileTransferWire.verifiedReceipt(resp.receiptObject(), sha256, totalBytes, session.sessionId)
            }
        }
    }

    suspend fun fetchTransferReceipt(
        baseUrl: String,
        session: GazeSession,
        transferId: String,
    ): Result<TransferRecord> = withContext(Dispatchers.IO) {
        runCatching {
            requirePairedSession(baseUrl, session)
            require(FileTransferWire.transferIdPattern.matches(transferId))
            val url = baseUrl.trimEnd('/').toHttpUrl().newBuilder()
                .addPathSegments("api/v1/transfers").addPathSegment(transferId).addPathSegment("receipt").build()
            val request = Request.Builder().url(url)
                .header("X-GazeDrop-Session", session.sessionId)
                .header("Authorization", "Bearer ${session.sessionToken}").build()
            http.newCall(request).execute().use { response ->
                if (!response.isSuccessful) {
                    if (response.closesFileReceipt() && receiptPeerMatches(baseUrl, session.peerId)) throw ReceiptAccessEnded()
                    throw IOException("Receipt unavailable (HTTP ${response.code})")
                }
                FileTransferWire.decisionReceipt(response.receiptObject(), transferId, session.sessionId)
            }
        }
    }

    // A temporary gateway may also answer 401 or 403. Only an explicit peer denial ends polling.
    private fun Response.closesFileReceipt(): Boolean {
        if (code != 401 && code != 403 && code != 410) return false
        val fields = smallJson(1024) ?: return false
        val status = fields["status"]
        if (status != null && (status !is JsonPrimitive || status.isString || status.intOrNull != code)) return false
        val reason = fields["error"] as? JsonPrimitive ?: return false
        return reason.isString && reason.content in setOf("invalid or expired Gaze-Lock session token", "invalid_session_token", "receipt_access_ended")
    }

    // The same LAN address can later belong to a different device. Its rejection says nothing about the original receipt.
    private fun receiptPeerMatches(baseUrl: String, peerId: String): Boolean {
        val url = baseUrl.toHttpUrl().newBuilder().addPathSegments("api/v1/self").build()
        val call = http.newCall(Request.Builder().url(url).get().build())
        call.timeout().timeout(3, TimeUnit.SECONDS)
        return call.execute().use { response ->
            if (response.code != 200) return@use false
            val id = response.smallJson(16 * 1024)?.get("peer_id") as? JsonPrimitive
            id?.isString == true && id.content == peerId
        }
    }

    private fun Response.smallJson(limit: Int): JsonObject? {
        val content = body ?: return null
        val type = content.contentType()
        if (type?.type != "application" || type.subtype != "json") return null
        val source = content.source()
        if (source.request(limit.toLong() + 1)) return null
        return try {
            Json.parseToJsonElement(source.readUtf8()) as? JsonObject
        } catch (_: IllegalArgumentException) { null }
    }

    private fun Response.receiptObject(): JsonObject {
        val source = body?.source() ?: throw IOException("Missing file receipt")
        if (source.request(64L * 1024 + 1)) throw IOException("File receipt exceeds size limit")
        return GazeDropJsonCodec.json.parseToJsonElement(source.readUtf8()).jsonObject
    }

    /**
     * Pulls a live, secret-redacted workspace Context Capsule from the connected Mac `gazedropd`.
     */
    suspend fun packWorkspaceCapsule(
        companionUrl: String,
        cwd: String? = null,
        summary: String? = null,
        promptIntent: String? = null,
        targetAgent: String? = null,
    ): Result<ContextCapsule> = withContext(Dispatchers.IO) {
        runCatching {
            val url = "${companionUrl.trimEnd('/')}/api/v1/capsule/pack"
            requireAllowed(url)
            val payload = buildJsonObject {
                if (!cwd.isNullOrBlank()) put("cwd", cwd)
                if (!summary.isNullOrBlank()) put("summary", summary)
                if (!promptIntent.isNullOrBlank()) put("prompt_intent", promptIntent)
                if (!targetAgent.isNullOrBlank()) put("target_agent", targetAgent)
                put("include_excerpts", true)
            }.toString()
            val req = Request.Builder().url(url).post(payload.toRequestBody(jsonMedia)).build()
            http.newCall(req).execute().use { resp ->
                val body = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) throw IOException("POST /api/v1/capsule/pack failed (HTTP ${resp.code}): $body")
                val obj = GazeDropJsonCodec.json.parseToJsonElement(body).jsonObject
                GazeDropJsonCodec.parseContextCapsule(obj)
            }
        }
    }

    /** Sends only the final text from the owner's preview to this paired device's passive inbox. */
    suspend fun sendCapsuleDirect(
        targetBaseUrl: String,
        session: GazeSession,
        capsule: ContextCapsule,
    ): Result<InboxItem> = withContext(Dispatchers.IO) {
        runCatching {
            requirePairedSession(targetBaseUrl, session)
            requireAllowed(targetBaseUrl)
            require(GazeDropJsonCodec.validateExcerpt(capsule.summary)) { "Preview the excerpt before sending" }
            val base = targetBaseUrl.trimEnd('/')
            val capability = Request.Builder().url("$base/api/v1/self").get().build()
            http.newCall(capability).execute().use { response ->
                if (response.code == 404 || response.code == 405) throw ExcerptUnsupportedException()
                if (response.code != 200) throw IOException("Could not verify the receiving device")
                val identity = response.excerptReceipt()
                val peer = identity["peer_id"] as? JsonPrimitive
                if (peer?.isString != true || peer.content != session.peerId) throw IOException("The receiving device has changed")
                val features = identity["capabilities"] as? JsonArray
                if (features?.any { it is JsonPrimitive && it.isString && it.content == "text_excerpt" } != true) {
                    throw ExcerptUnsupportedException()
                }
            }
            requirePairedSession(base, session)
            val id = capsule.id.takeIf(GazeDropJsonCodec::isExcerptId) ?: UUID.randomUUID().toString()
            val payload = buildJsonObject {
                put("kind", "text_excerpt")
                put("session_id", session.sessionId)
                put("capsule", buildJsonObject {
                    put("id", id)
                    put("summary", capsule.summary)
                })
            }
            val request = Request.Builder()
                .url("$base/api/v1/capsules/text-excerpt")
                .header("X-GazeDrop-Session", session.sessionId)
                .header("Authorization", "Bearer ${session.sessionToken}")
                .post(payload.toString().toRequestBody(jsonMedia))
                .build()
            http.newCall(request).execute().use { response ->
                if (response.code == 404 || response.code == 405) throw ExcerptUnsupportedException()
                if (response.code !in setOf(200, 201, 202)) throw IOException("Excerpt delivery failed (HTTP ${response.code})")
                GazeDropJsonCodec.decodeExcerptReceipt(response.excerptReceipt(), session, id)
            }
        }
    }

    suspend fun fetchCapsuleReceipt(
        targetBaseUrl: String,
        session: GazeSession,
        itemId: String,
        capsuleId: String,
    ): Result<InboxItem> = withContext(Dispatchers.IO) {
        runCatching {
            requirePairedSession(targetBaseUrl, session)
            requireAllowed(targetBaseUrl)
            require(GazeDropJsonCodec.excerptInboxId.matches(itemId) && GazeDropJsonCodec.isExcerptId(capsuleId))
            val url = targetBaseUrl.toHttpUrl().newBuilder().addPathSegments("api/v1/capsules")
                .addPathSegment(itemId).addPathSegment("receipt").build()
            val request = Request.Builder().url(url)
                .header("X-GazeDrop-Session", session.sessionId)
                .header("Authorization", "Bearer ${session.sessionToken}")
                .header("X-GazeDrop-Capsule-ID", capsuleId)
                .get().build()
            http.newCall(request).execute().use { response ->
                if (response.code in setOf(401, 403, 404, 405, 410)) throw ReceiptAccessEnded()
                if (response.code != 200) throw IOException("Excerpt decision unavailable (HTTP ${response.code})")
                GazeDropJsonCodec.decodeExcerptReceipt(response.excerptReceipt(), session, capsuleId, itemId)
            }
        }
    }

    private fun Response.excerptReceipt(): JsonObject {
        val responseBody = body ?: throw IOException("Missing excerpt receipt")
        val type = responseBody.contentType()
        if (type?.type != "application" || type.subtype != "json") throw IOException("Invalid excerpt receipt type")
        val source = responseBody.source()
        if (source.request(GazeDropJsonCodec.excerptEnvelopeBytes.toLong() + 1)) throw IOException("Excerpt receipt exceeds size limit")
        return GazeDropJsonCodec.excerptObject(source.readByteArray())
    }

    suspend fun approveInboxItem(
        companionUrl: String,
        itemId: String,
        action: String,
        targetAgent: String?,
    ): Result<InboxItem> = withContext(Dispatchers.IO) {
        runCatching {
            val url = "${companionUrl.trimEnd('/')}/api/v1/inbox/$itemId/approve"
            requireAllowed(url)
            val body = buildJsonObject {
                put("action", action)
                if (!targetAgent.isNullOrBlank()) put("target_agent", targetAgent)
            }.toString()
            val req = Request.Builder().url(url).post(body.toRequestBody(jsonMedia)).build()
            http.newCall(req).execute().use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) throw IOException("Approve failed (HTTP ${resp.code}): $text")
                val obj = GazeDropJsonCodec.json.parseToJsonElement(text).jsonObject
                GazeDropJsonCodec.parseInboxItem(obj)
            }
        }
    }

    suspend fun rejectInboxItem(
        companionUrl: String,
        itemId: String,
        // C-T42: no hardcoded English reason in a zh environment. The daemon
        // stores the reason verbatim and does not localize it; the empty string
        // is the locale-neutral default, and callers may pass a localized one.
        reason: String = "",
    ): Result<InboxItem> = withContext(Dispatchers.IO) {
        runCatching {
            val url = "${companionUrl.trimEnd('/')}/api/v1/inbox/$itemId/reject"
            requireAllowed(url)
            val body = buildJsonObject { put("reason", reason) }.toString()
            val req = Request.Builder().url(url).post(body.toRequestBody(jsonMedia)).build()
            http.newCall(req).execute().use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) throw IOException("Reject failed (HTTP ${resp.code}): $text")
                val obj = GazeDropJsonCodec.json.parseToJsonElement(text).jsonObject
                GazeDropJsonCodec.parseInboxItem(obj)
            }
        }
    }

    suspend fun analyzeKiroshiScan(
        companionUrl: String,
        imageBase64: String,
        hint: String? = null,
        locale: String = "zh-CN",
    ): Result<KiroshiScanResult> = withContext(Dispatchers.IO) {
        runCatching {
            val url = "${companionUrl.trimEnd('/')}/api/v1/scan/analyze"
            requireAllowed(url)
            val body = buildJsonObject {
                put("image_base64", imageBase64)
                if (!hint.isNullOrBlank()) put("hint", hint)
                put("locale", locale)
            }.toString()
            val req = Request.Builder().url(url).post(body.toRequestBody(jsonMedia)).build()
            http.newCall(req).execute().use { resp ->
                val text = resp.body?.string().orEmpty()
                if (!resp.isSuccessful) throw IOException("POST /api/v1/scan/analyze failed (HTTP ${resp.code}): $text")
                val obj = GazeDropJsonCodec.json.parseToJsonElement(text).jsonObject
                GazeDropJsonCodec.parseKiroshiScanResult(obj)
            }
        }
    }

    fun openEventWebSocket(
        companionUrl: String,
        onOpen: () -> Unit,
        onEvent: (GazeDropJsonCodec.WsEnvelope) -> Unit,
        onClosedOrError: (Throwable?) -> Unit,
    ): WebSocket? {
        val wsUrl = companionUrl
            .trimEnd('/')
            .replaceFirst("http://", "ws://")
            .replaceFirst("https://", "wss://") + "/ws"
        if (!LanHostGuard.isAllowedLanOrLoopbackUrl(wsUrl)) return null
        val req = Request.Builder().url(wsUrl).build()
        return http.newWebSocket(
            req,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    onOpen()
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    GazeDropJsonCodec.parseWsEnvelope(text)?.let(onEvent)
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    onClosedOrError(t)
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    onClosedOrError(null)
                }
            },
        )
    }
}

class ExcerptUnsupportedException : IOException("This receiver does not support text excerpts")
