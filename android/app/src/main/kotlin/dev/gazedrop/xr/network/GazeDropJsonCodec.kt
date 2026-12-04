package dev.gazedrop.xr.network

import dev.gazedrop.xr.model.ActiveAgentInfo
import dev.gazedrop.xr.model.CapsuleSender
import dev.gazedrop.xr.model.ContextCapsule
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.model.KiroshiScanResult
import dev.gazedrop.xr.model.KiroshiScanSpec
import dev.gazedrop.xr.model.PairingSymbols
import dev.gazedrop.xr.model.TransferRecord
import java.io.IOException
import java.nio.ByteBuffer
import java.nio.charset.CharacterCodingException
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.booleanOrNull
import kotlinx.serialization.json.buildJsonArray
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import kotlinx.serialization.json.put

/**
 * Schema-exact JSON codec matching `proto/gazedrop.proto` and `gazedropd :9499` REST/WS payloads.
 */
object GazeDropJsonCodec {
    val json = Json {
        ignoreUnknownKeys = true
        isLenient = true
        encodeDefaults = true
    }

    data class PeersSnapshot(
        val self: IdentityCard?,
        val peers: List<IdentityCard>,
        val sessions: List<GazeSession>,
        val inbox: List<InboxItem>,
        val transfers: List<TransferRecord>,
        val pendingInboxCount: Int,
    )

    data class HandshakeInitWireResponse(
        val sessionId: String,
        val responderPeerId: String,
        val responderName: String,
        val responderKind: String,
        val responderPubB64: String,
        val nonceBB64: String,
        val sigil: String,
        val sigilSymbols: List<String>,
        val sigilNames: List<String>,
        val sigilFingerprint: String,
        val status: String,
        val expiresAt: String,
    )

    data class WsEnvelope(
        val type: String,
        val timestamp: String,
        val payload: JsonElement?,
    )

    fun parseWsEnvelope(raw: String): WsEnvelope? = runCatching {
        val obj = json.parseToJsonElement(raw).jsonObject
        WsEnvelope(
            type = obj.str("type"),
            timestamp = obj.str("timestamp"),
            payload = obj["payload"],
        )
    }.getOrNull()

    fun parseInboxList(obj: JsonObject): List<InboxItem> =
        (obj["items"] ?: obj["inbox"])?.asArr()?.mapNotNull { it.asObj()?.let(::parseInboxItem) } ?: emptyList()

    fun parsePeersSnapshot(obj: JsonObject): PeersSnapshot {
        val self = obj["self"]?.asObj()?.let { parseIdentityCard(it, isCompanionHost = true) }
        val peers = obj["peers"]?.asArr()?.mapNotNull { it.asObj()?.let(::parseIdentityCard) } ?: emptyList()
        val sessions = obj["sessions"]?.asArr()?.mapNotNull { it.asObj()?.let(::parseGazeSession) } ?: emptyList()
        val inbox = parseInboxList(obj)
        val transfers = obj["transfers"]?.asArr()?.mapNotNull { it.asObj()?.let(::parseTransferRecord) } ?: emptyList()
        val pending = obj.int("pending_inbox_count") ?: obj.int("pending_count") ?: inbox.count { it.status == "pending_approval" }
        return PeersSnapshot(
            self = self,
            peers = peers,
            sessions = sessions,
            inbox = inbox,
            transfers = transfers,
            pendingInboxCount = pending,
        )
    }

    fun parseIdentityCard(obj: JsonObject, isCompanionHost: Boolean = false): IdentityCard {
        val agents = obj["active_agents"]?.asArr()?.mapNotNull { elem ->
            val a = elem.asObj() ?: return@mapNotNull null
            ActiveAgentInfo(
                name = a.str("name"),
                displayName = a.str("display_name").ifBlank { a.str("name") },
                status = a.str("status").ifBlank { "active" },
                repoName = a.str("repo_name"),
                branch = a.str("branch"),
            )
        } ?: emptyList()

        return IdentityCard(
            peerId = obj.str("peer_id"),
            displayName = obj.str("display_name").ifBlank { obj.str("hostname").ifBlank { obj.str("peer_id") } },
            deviceKind = obj.str("device_kind").ifBlank { "mac" },
            avatarColor = obj.str("avatar_color").ifBlank { "#00F0FF" },
            hostname = obj.str("hostname"),
            addresses = obj.strList("addresses"),
            port = obj.int("port") ?: 9499,
            activeAgents = agents,
            capabilities = obj.strList("capabilities").ifEmpty { listOf("file_beam", "context_capsule", "agent_dispatch") },
            protocolVersion = obj.str("protocol_version").ifBlank { "1" },
            lastSeen = obj.str("last_seen"),
            source = obj.str("source").ifBlank { if (isCompanionHost) "self" else "mdns" },
            isCompanionHost = isCompanionHost,
        )
    }

    fun encodeIdentityCard(card: IdentityCard): JsonObject = buildJsonObject {
        put("peer_id", card.peerId)
        put("display_name", card.displayName)
        put("device_kind", card.deviceKind)
        put("avatar_color", card.avatarColor)
        put("hostname", card.hostname)
        put("addresses", buildJsonArray { card.addresses.forEach { add(JsonPrimitive(it)) } })
        put("port", card.port)
        put("active_agents", buildJsonArray {
            card.activeAgents.forEach { agent ->
                add(buildJsonObject {
                    put("name", agent.name)
                    put("display_name", agent.displayName)
                    put("status", agent.status)
                    put("repo_name", agent.repoName)
                    put("branch", agent.branch)
                })
            }
        })
        put("capabilities", buildJsonArray { card.capabilities.forEach { add(JsonPrimitive(it)) } })
        put("protocol_version", card.protocolVersion)
        put("last_seen", card.lastSeen)
        put("source", card.source)
    }

    fun parseHandshakeInitResponse(obj: JsonObject): HandshakeInitWireResponse = HandshakeInitWireResponse(
        sessionId = obj.str("session_id"),
        responderPeerId = obj.str("responder_peer_id"),
        responderName = obj.str("responder_name"),
        responderKind = obj.str("responder_kind").ifBlank { "mac" },
        responderPubB64 = obj.str("responder_pub_b64"),
        nonceBB64 = obj.str("nonce_b_b64"),
        sigil = obj.str("sigil"),
        sigilSymbols = obj.strList("sigil_symbols"),
        sigilNames = obj.strList("sigil_names"),
        sigilFingerprint = obj.str("sigil_fingerprint"),
        status = obj.str("status").ifBlank { "awaiting_confirm" },
        expiresAt = obj.str("expires_at"),
    )

    fun parseGazeSession(obj: JsonObject): GazeSession {
        val sigil = obj.str("sigil")
        val symbols = obj.sigilList("sigil_symbols").ifEmpty { PairingSymbols.glyphs(sigil) }
        return GazeSession(
            sessionId = obj.str("session_id"),
            peerId = obj.str("peer_id"),
            peerName = obj.str("peer_name"),
            peerKind = obj.str("peer_kind").ifBlank { "mac" },
            targetUrl = obj.str("target_url"),
            sigil = PairingSymbols.visible(sigil, symbols),
            sigilSymbols = symbols,
            sigilNames = obj.sigilList("sigil_names"),
            sigilFingerprint = obj.str("sigil_fingerprint"),
            status = obj.str("status").ifBlank { "locked" },
            createdAt = obj.str("created_at"),
            expiresAt = obj.str("expires_at"),
            sessionToken = obj.str("session_token"),
        )
    }

    private val excerptId = Regex("[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")
    internal val excerptInboxId = Regex("[A-Za-z0-9_-]{1,64}")
    internal const val excerptEnvelopeBytes = 32 * 1024
    private const val excerptTextBytes = 4096
    private const val redacted = "[REDACTED_SECRET]"

    // The preview uses the same patterns and replacement as the companion's capsule.RedactText.
    private val excerptSecrets = listOf(
        Regex("""(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----"""),
        Regex("""\bsk-ant-[A-Za-z0-9_-]{16,}\b"""),
        Regex("""\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}\b"""),
        Regex("""\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b"""),
        Regex("""\bgithub_pat_[A-Za-z0-9_]{22,}\b"""),
        Regex("""\bxox[baprs]-[A-Za-z0-9-]{10,}\b"""),
        Regex("""\bAKIA[0-9A-Z]{16}\b"""),
        Regex("""\bAIza[0-9A-Za-z_-]{35}\b"""),
        Regex("""\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b"""),
        Regex("""\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b"""),
        Regex("""(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{16,}"""),
        Regex("""(?i)((?:api[_-]?key|secret[_-]?key|access[_-]?token|auth[_-]?token|client[_-]?secret|password|passwd|private[_-]?key|cookie)\s*[:=]\s*['"]?)([^\s'",;]{8,})"""),
    )

    fun previewExcerpt(text: String): Pair<String, Int>? {
        if (text.length > excerptTextBytes || text.isBlank() ||
            text.any { it.isISOControl() && it !in "\r\n\t" } ||
            !Charsets.UTF_8.newEncoder().canEncode(text) || text.toByteArray().size > excerptTextBytes
        ) return null
        var clean = text
        var replacements = 0
        for (rule in excerptSecrets) {
            clean = rule.replace(clean) { match ->
                val replacement = (if (match.groups.size > 1) match.groupValues[1] else "") + redacted
                if (replacement != match.value) replacements++
                replacement
            }
        }
        return if (clean.toByteArray().size <= excerptTextBytes) clean to replacements else null
    }

    fun validateExcerpt(text: String): Boolean = previewExcerpt(text)?.first == text

    internal fun isExcerptId(id: String): Boolean = excerptId.matches(id)

    internal fun excerptObject(bytes: ByteArray): JsonObject {
        if (bytes.size > excerptEnvelopeBytes) throw IOException("Excerpt message is too large")
        val text = try {
            Charsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(bytes)).toString()
        } catch (_: CharacterCodingException) {
            throw IOException("Invalid excerpt encoding")
        }
        return Json.parseToJsonElement(text) as? JsonObject ?: throw IOException("Invalid excerpt message")
    }

    private fun JsonObject.textField(key: String): String? =
        (get(key) as? JsonPrimitive)?.takeIf { it.isString }?.content

    internal fun decodeManualExcerpt(body: JsonObject, sessionId: String): ContextCapsule {
        val payload = body["capsule"] as? JsonObject ?: throw IOException("Missing manual excerpt")
        val id = payload.textField("id").orEmpty()
        val text = payload.textField("summary").orEmpty()
        if (body.keys != setOf("kind", "session_id", "capsule") || body.textField("kind") != "text_excerpt" ||
            body.textField("session_id") != sessionId || payload.keys != setOf("id", "summary") ||
            !isExcerptId(id) || !validateExcerpt(text)
        ) throw IOException("Invalid manual excerpt")
        return ContextCapsule(id = id, summary = text)
    }

    internal fun decodeExcerptReceipt(
        body: JsonObject,
        session: GazeSession,
        capsuleId: String,
        expectedItemId: String? = null,
    ): InboxItem {
        val id = body.textField("id").orEmpty()
        val status = body.textField("status")
        if (!excerptInboxId.matches(id) || (expectedItemId != null && id != expectedItemId) ||
            !isExcerptId(capsuleId)
        ) throw IOException("Unrelated excerpt receipt")
        if ("capsule_id" !in body && expectedItemId == null) {
            if (status != "pending_approval" || ("kind" in body && body.textField("kind") != "capsule") ||
                ("session_id" in body && body.textField("session_id") != session.sessionId) ||
                ("sigil" in body && body.textField("sigil") != session.sigil) ||
                ("capsule" in body && (body["capsule"] as? JsonObject)?.textField("id") != capsuleId)
            ) throw IOException("Invalid early excerpt acknowledgement")
            return InboxItem(id = id, kind = "capsule", status = "delivered")
        }
        if (body.textField("kind") != "capsule" || body.textField("session_id") != session.sessionId ||
            body.textField("capsule_id") != capsuleId || status !in setOf("pending_approval", "saved", "rejected") ||
            (expectedItemId == null && status != "pending_approval")
        ) throw IOException("Invalid excerpt decision")
        return InboxItem(
            id = id, kind = "text_excerpt", sessionId = session.sessionId, capsuleId = capsuleId,
            capsule = ContextCapsule(id = capsuleId), status = requireNotNull(status),
        )
    }

    fun parseCapsuleSender(obj: JsonObject): CapsuleSender = CapsuleSender(
        peerId = obj.str("peer_id"),
        displayName = obj.str("display_name"),
        deviceKind = obj.str("device_kind").ifBlank { "mac" },
        avatarColor = obj.str("avatar_color").ifBlank { "#00F0FF" },
        sigil = obj.str("sigil"),
    )

    fun parseContextCapsule(obj: JsonObject): ContextCapsule {
        val excerpts = obj["file_excerpts"]?.asObj()?.mapValues { (_, v) ->
            v.jsonPrimitive.content
        } ?: emptyMap()
        return ContextCapsule(
            version = obj.str("version").ifBlank { "1.0" },
            id = obj.str("id"),
            sender = obj["sender"]?.asObj()?.let(::parseCapsuleSender) ?: CapsuleSender(),
            repoName = obj.str("repo_name"),
            branch = obj.str("branch"),
            gitDiffStat = obj.str("git_diff_stat"),
            summary = obj.str("summary"),
            keyFiles = obj.strList("key_files"),
            fileExcerpts = excerpts,
            promptIntent = obj.str("prompt_intent"),
            targetAgent = obj.str("target_agent"),
            redactions = obj.int("redactions") ?: 0,
            timestamp = obj.str("timestamp"),
        )
    }

    fun encodeContextCapsule(c: ContextCapsule): JsonObject = buildJsonObject {
        put("version", c.version)
        if (c.id.isNotBlank()) put("id", c.id)
        put("sender", buildJsonObject {
            put("peer_id", c.sender.peerId)
            put("display_name", c.sender.displayName)
            put("device_kind", c.sender.deviceKind)
            put("avatar_color", c.sender.avatarColor)
            put("sigil", c.sender.sigil)
        })
        put("repo_name", c.repoName)
        put("branch", c.branch)
        put("git_diff_stat", c.gitDiffStat)
        put("summary", c.summary)
        put("key_files", buildJsonArray { c.keyFiles.forEach { add(JsonPrimitive(it)) } })
        if (c.fileExcerpts.isNotEmpty()) {
            put("file_excerpts", buildJsonObject {
                c.fileExcerpts.forEach { (k, v) -> put(k, v) }
            })
        }
        put("prompt_intent", c.promptIntent)
        if (c.targetAgent.isNotBlank()) put("target_agent", c.targetAgent)
        put("redactions", c.redactions)
        if (c.timestamp.isNotBlank()) put("timestamp", c.timestamp)
    }

    fun parseTransferRecord(obj: JsonObject): TransferRecord = TransferRecord(
        transferId = obj.str("transfer_id"),
        direction = obj.str("direction").ifBlank { "send" },
        kind = obj.str("kind").ifBlank { "file" },
        peerId = obj.str("peer_id"),
        peerName = obj.str("peer_name"),
        sessionId = obj.str("session_id"),
        sigil = obj.str("sigil"),
        filename = obj.str("filename"),
        mimeType = obj.str("mime_type").ifBlank { "application/octet-stream" },
        bytesSent = obj.lng("bytes_sent") ?: 0L,
        totalBytes = obj.lng("total_bytes") ?: 0L,
        percent = obj.dbl("percent") ?: 0.0,
        speedBps = obj.dbl("speed_bps") ?: 0.0,
        sha256 = obj.str("sha256"),
        sha256Verified = obj.bool("sha256_verified") == true && obj.lng("bytes_sent") != null && obj.lng("total_bytes") != null,
        savedPath = obj.str("saved_path"),
        status = obj.str("status").ifBlank { "pending" },
        recipientDecision = obj.str("recipient_decision").takeIf { it == "saved" || it == "rejected" },
        receiptCheck = obj.str("receipt_check").takeIf { it == "unavailable" || it == "access_ended" || it == "pairing_expired" },
        error = obj.str("error"),
        startedAt = obj.str("started_at"),
        completedAt = obj.str("completed_at"),
    )

    fun parseInboxItem(obj: JsonObject, isLocalHeadsetInbox: Boolean = false): InboxItem {
        val sigil = obj.str("sigil")
        val symbols = obj.sigilList("sigil_symbols").ifEmpty { PairingSymbols.glyphs(sigil) }
        return InboxItem(
            id = obj.str("id"),
            capsuleId = obj.str("capsule_id"),
            kind = obj.str("kind").ifBlank { "capsule" },
            status = obj.str("status").ifBlank { "pending_approval" },
            sessionId = obj.str("session_id"),
            sigil = PairingSymbols.visible(sigil, symbols),
            sigilSymbols = symbols,
            sigilNames = obj.sigilList("sigil_names"),
            sender = obj["sender"]?.asObj()?.let(::parseCapsuleSender) ?: CapsuleSender(),
            capsule = obj["capsule"]?.asObj()?.let(::parseContextCapsule),
            transfer = obj["transfer"]?.asObj()?.let(::parseTransferRecord),
            savedPath = obj.str("saved_path"),
            dispatchedAgent = obj.str("dispatched_agent"),
            handoffPath = obj.str("handoff_path"),
            dispatchNote = obj.str("dispatch_note"),
            rejectReason = obj.str("reject_reason"),
            receivedAt = obj.str("received_at"),
            decidedAt = obj.str("decided_at"),
            isLocalHeadsetInbox = isLocalHeadsetInbox,
        )
    }

    fun parseKiroshiScanResult(obj: JsonObject): KiroshiScanResult {
        val specs = obj["specs"]?.asArr()?.mapNotNull { elem ->
            val s = elem.asObj() ?: return@mapNotNull null
            KiroshiScanSpec(label = s.str("label"), value = s.str("value"))
        } ?: emptyList()
        return KiroshiScanResult(
            id = obj.str("id"),
            entityName = obj.str("entity_name"),
            category = obj.str("category"),
            confidence = obj.dbl("confidence") ?: 0.0,
            summary = obj.str("summary"),
            specs = specs,
            loreTags = obj.strList("lore_tags"),
            detectedText = obj.str("detected_text"),
            suggestedActions = obj.strList("suggested_actions"),
            analyzerBackend = obj.str("analyzer_backend"),
        )
    }

    private fun JsonElement.asObj(): JsonObject? = this as? JsonObject
    private fun JsonElement.asArr(): JsonArray? = this as? JsonArray
    private fun JsonObject.str(key: String): String =
        (this[key] as? JsonPrimitive)?.takeIf { it.isString || it.content != "null" }?.content ?: ""
    private fun JsonObject.int(key: String): Int? = (this[key] as? JsonPrimitive)?.intOrNull
    private fun JsonObject.lng(key: String): Long? = (this[key] as? JsonPrimitive)?.longOrNull
    private fun JsonObject.dbl(key: String): Double? = (this[key] as? JsonPrimitive)?.doubleOrNull
    private fun JsonObject.bool(key: String): Boolean? = (this[key] as? JsonPrimitive)?.booleanOrNull
    private fun JsonObject.strList(key: String): List<String> =
        (this[key] as? JsonArray)?.mapNotNull { (it as? JsonPrimitive)?.content } ?: emptyList()

    // Preserve positions in malformed metadata so a broken row cannot shift the spoken code.
    private fun JsonObject.sigilList(key: String): List<String> = when (val value = this[key]) {
        null, JsonNull -> emptyList()
        is JsonArray -> value.map { (it as? JsonPrimitive)?.takeIf { part -> part.isString }?.content.orEmpty() }
        else -> listOf("")
    }
}
