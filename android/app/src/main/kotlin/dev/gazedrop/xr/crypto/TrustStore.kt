package dev.gazedrop.xr.crypto

import java.io.File
import java.security.MessageDigest
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.Json

/**
 * T14 — persistent trust store and public-key pinning for remembered GazeDrop peers.
 *
 * Trust model (TOFU + pinning, aligned with the consent-first four-symbol flow):
 *  - The first time a peer is paired and the wearer confirms the four symbols, the peer's
 *    stable identity fingerprint is pinned. The out-of-band symbol comparison is the trust
 *    anchor; the store never grants trust by itself.
 *  - On later launches/reconnects the remembered peer is still listed (T15 renders offline
 *    rows) and [verify] compares the presented stable fingerprint with the pin. A match means
 *    the same remembered device; a mismatch (different stable key/identity) fails closed and
 *    forces a fresh four-symbol verification rather than silent reuse.
 *  - Today the wire handshake uses ephemeral X25519 keys per session, so the stable fingerprint
 *    is derived from the persisted peer id. When the protocol advertises a long-term identity
 *    public key ([TrustedPeer.publicKeyBase64]), the fingerprint is key-bound automatically.
 *
 * Persistence is integrity-checked: the blob carries a SHA-256 checksum over the canonical
 * entries JSON. Corruption or tampering makes the store fail closed ([PinVerification.IntegrityFailure])
 * and load no peers; a full forgery that recomputes the checksum is outside the local
 * tamper-detection threat model and is still caught by the per-pairing symbol check.
 */
@Serializable
data class TrustedPeer(
    val peerId: String,
    val displayName: String = "",
    val deviceKind: String = "",
    val publicKeyBase64: String? = null,
    val fingerprint: String,
    val pinnedAtEpochMs: Long,
    val lastSeenEpochMs: Long,
) {
    companion object {
        /** Stable pin fingerprint for a peer: key-bound when a long-term key is known, else peer-id-bound. */
        fun fingerprintFor(peerId: String, publicKeyBase64: String?): String {
            val keyHash = publicKeyBase64?.takeIf { it.isNotBlank() }?.let { encoded ->
                runCatching { X25519CyberSigil.sha256Hex(X25519CyberSigil.fromBase64(encoded)) }.getOrNull()
            }
            val material = if (keyHash != null) {
                "gazedrop-trust-key-v1|$keyHash"
            } else {
                "gazedrop-trust-id-v1|${peerId.trim()}"
            }
            return X25519CyberSigil.sha256Hex(material.toByteArray(Charsets.UTF_8))
        }

        fun fromIdentity(
            peerId: String,
            displayName: String = "",
            deviceKind: String = "",
            publicKeyBase64: String? = null,
            nowEpochMs: Long,
        ): TrustedPeer = TrustedPeer(
            peerId = peerId,
            displayName = displayName,
            deviceKind = deviceKind,
            publicKeyBase64 = publicKeyBase64,
            fingerprint = fingerprintFor(peerId, publicKeyBase64),
            pinnedAtEpochMs = nowEpochMs,
            lastSeenEpochMs = nowEpochMs,
        )
    }
}

/** Storage seam so the trust store is unit-testable with in-memory or file persistence. */
interface TrustPersistence {
    fun loadRaw(): String?
    fun saveRaw(raw: String)
}

class InMemoryTrustPersistence : TrustPersistence {
    @Volatile
    private var raw: String? = null
    override fun loadRaw(): String? = raw
    override fun saveRaw(raw: String) {
        this.raw = raw
    }
}

/** File-backed persistence used by JVM tests and any non-Android host. */
class FileTrustPersistence(private val file: File) : TrustPersistence {
    override fun loadRaw(): String? = file.takeIf { it.isFile }?.readText(Charsets.UTF_8)

    override fun saveRaw(raw: String) {
        file.parentFile?.mkdirs()
        file.writeText(raw, Charsets.UTF_8)
    }
}

/** Android SharedPreferences backing for the production controller. */
class SharedPreferencesTrustPersistence(private val prefs: android.content.SharedPreferences) : TrustPersistence {
    override fun loadRaw(): String? = prefs.getString(KEY, null)

    override fun saveRaw(raw: String) {
        prefs.edit().putString(KEY, raw).apply()
    }

    companion object {
        const val KEY = "trusted_peers_blob_v1"
    }
}

sealed interface PinVerification {
    /** The presented fingerprint matches the pin for this peer. */
    data class Matched(val peer: TrustedPeer) : PinVerification

    /** No pin exists yet; the caller may pin after successful out-of-band symbol verification. */
    data class New(val peerId: String) : PinVerification

    /** A pinned peer presented a different stable fingerprint (key/identity change or impersonation). */
    data class Mismatch(
        val peerId: String,
        val expectedFingerprint: String,
        val presentedFingerprint: String,
    ) : PinVerification

    /** The persisted trust blob is corrupt or tampered; trust is withheld until re-pinning. */
    data object IntegrityFailure : PinVerification
}

class TrustStore(
    private val persistence: TrustPersistence,
    private val clock: () -> Long = { System.currentTimeMillis() },
) {
    private val json = Json { ignoreUnknownKeys = true }
    private val peers = LinkedHashMap<String, TrustedPeer>()

    @Volatile
    var integrityOk: Boolean = true
        private set

    init {
        load()
    }

    @Synchronized
    fun peers(): List<TrustedPeer> = peers.values.sortedByDescending { it.lastSeenEpochMs }

    @Synchronized
    fun get(peerId: String): TrustedPeer? = peers[peerId]

    @Synchronized
    fun pin(peer: TrustedPeer): TrustedPeer {
        val existing = peers[peer.peerId]
        val merged = if (existing == null) {
            peer
        } else {
            val stableKey = peer.publicKeyBase64 ?: existing.publicKeyBase64
            peer.copy(
                pinnedAtEpochMs = existing.pinnedAtEpochMs,
                lastSeenEpochMs = clock(),
                publicKeyBase64 = stableKey,
                // Keep the original pin fingerprint unless the new record carries a real key.
                fingerprint = if (existing.publicKeyBase64 != null && peer.publicKeyBase64 == null) {
                    existing.fingerprint
                } else {
                    peer.fingerprint
                },
            )
        }
        peers[peer.peerId] = merged
        persist()
        return merged
    }

    fun pinIdentity(
        peerId: String,
        displayName: String = "",
        deviceKind: String = "",
        publicKeyBase64: String? = null,
    ): TrustedPeer = pin(
        TrustedPeer.fromIdentity(
            peerId = peerId,
            displayName = displayName,
            deviceKind = deviceKind,
            publicKeyBase64 = publicKeyBase64,
            nowEpochMs = clock(),
        ),
    )

    @Synchronized
    fun touch(peerId: String) {
        val current = peers[peerId] ?: return
        peers[peerId] = current.copy(lastSeenEpochMs = clock())
        persist()
    }

    @Synchronized
    fun revoke(peerId: String): Boolean {
        val removed = peers.remove(peerId) != null
        if (removed) persist()
        return removed
    }

    /**
     * Verify a reconnecting peer's presented stable fingerprint against the pin.
     * Unknown ids are TOFU candidates; [PinVerification.Mismatch] must block silent reuse and
     * route the user through the four-symbol re-verification.
     */
    @Synchronized
    fun verify(peerId: String, presentedFingerprint: String): PinVerification {
        if (!integrityOk) return PinVerification.IntegrityFailure
        val pinned = peers[peerId] ?: return PinVerification.New(peerId)
        return if (constantTimeEquals(pinned.fingerprint, presentedFingerprint)) {
            PinVerification.Matched(pinned)
        } else {
            PinVerification.Mismatch(peerId, pinned.fingerprint, presentedFingerprint)
        }
    }

    fun verifyIdentity(peerId: String, publicKeyBase64: String?): PinVerification =
        verify(peerId, TrustedPeer.fingerprintFor(peerId, publicKeyBase64))

    private fun load() {
        val raw = runCatching { persistence.loadRaw() }.getOrNull() ?: return
        if (raw.isBlank()) return
        val blob = runCatching { json.decodeFromString<TrustStoreBlob>(raw) }.getOrNull()
        if (blob == null) {
            integrityOk = false
            return
        }
        val entriesJson = json.encodeToString(ListSerializer(TrustedPeer.serializer()), blob.entries)
        val expectedChecksum = X25519CyberSigil.sha256Hex(entriesJson.toByteArray(Charsets.UTF_8))
        if (!constantTimeEquals(blob.checksum, expectedChecksum)) {
            integrityOk = false
            peers.clear()
            return
        }
        peers.putAll(blob.entries.associateBy { it.peerId })
    }

    private fun persist() {
        val entries = peers.values.toList()
        val entriesJson = json.encodeToString(ListSerializer(TrustedPeer.serializer()), entries)
        val checksum = X25519CyberSigil.sha256Hex(entriesJson.toByteArray(Charsets.UTF_8))
        val blob = TrustStoreBlob(version = BLOB_VERSION, entries = entries, checksum = checksum)
        persistence.saveRaw(json.encodeToString(TrustStoreBlob.serializer(), blob))
    }

    private fun constantTimeEquals(a: String, b: String): Boolean =
        MessageDigest.isEqual(a.toByteArray(Charsets.UTF_8), b.toByteArray(Charsets.UTF_8))

    @Serializable
    private data class TrustStoreBlob(
        val version: Int,
        val entries: List<TrustedPeer>,
        val checksum: String,
    )

    private companion object {
        const val BLOB_VERSION = 1
    }
}
