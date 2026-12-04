package dev.gazedrop.xr.crypto

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class TrustStoreTest {
    @get:Rule val folder = TemporaryFolder()

    private var now = 1_700_000_000_000L
    private val clock: () -> Long = { now }

    private fun filePersistence(name: String = "trust.json"): FileTrustPersistence =
        FileTrustPersistence(folder.newFile(name))

    @Test
    fun pinReadUpdateAndListAreStable() {
        val store = TrustStore(InMemoryTrustPersistence(), clock)
        val first = store.pinIdentity("desk", "Desk Mac", "mac")
        now += 1_000
        val second = store.pinIdentity("headset-b", "PICO", "pico-space-pro")
        now += 1_000
        // Re-pinning the same peer updates lastSeen but keeps the original pin time/fingerprint.
        val updated = store.pinIdentity("desk", "Desk Mac", "mac")
        assertEquals(first.pinnedAtEpochMs, updated.pinnedAtEpochMs)
        assertEquals(now, updated.lastSeenEpochMs)
        assertEquals(first.fingerprint, updated.fingerprint)

        val peers = store.peers()
        assertEquals(listOf("desk", "headset-b"), peers.map { it.peerId }) // most recently seen first
        assertEquals("Desk Mac", store.get("desk")?.displayName)
        assertNotNull(store.get("headset-b"))
        assertTrue(store.integrityOk)
        assertEquals(PinVerification.Matched(updated), store.verify("desk", first.fingerprint))
    }

    @Test
    fun restartLoadsPinnedPeersAndPinningStillMatches() {
        val file = folder.newFile("restart-trust.json")
        val persistence = FileTrustPersistence(file)
        val firstStore = TrustStore(persistence, clock)
        val pinned = firstStore.pinIdentity("desk", "Desk Mac", "mac")
        firstStore.pinIdentity("phone", "Phone", "android")
        assertTrue(file.exists() && file.readText().contains("desk"))

        // A new process/store instance over the same file is the restart scenario.
        val restarted = TrustStore(FileTrustPersistence(file), clock)
        assertTrue(restarted.integrityOk)
        assertEquals(setOf("desk", "phone"), restarted.peers().map { it.peerId }.toSet())
        val check = restarted.verify("desk", TrustedPeer.fingerprintFor("desk", null))
        assertTrue(check is PinVerification.Matched)
        assertEquals(pinned.fingerprint, (check as PinVerification.Matched).peer.fingerprint)
    }

    @Test
    fun tamperedEntryFailsClosedAndLoadsNoPeers() {
        val file = folder.newFile("tampered-trust.json")
        val store = TrustStore(FileTrustPersistence(file), clock)
        store.pinIdentity("desk", "Desk Mac", "mac")

        val raw = file.readText()
        val tampered = raw.replace("\"displayName\":\"Desk Mac\"", "\"displayName\":\"Impostor\"")
        assertTrue("test setup must rewrite a field", tampered != raw)
        file.writeText(tampered)

        val attacked = TrustStore(FileTrustPersistence(file), clock)
        assertFalse(attacked.integrityOk)
        assertTrue(attacked.peers().isEmpty())
        assertEquals(PinVerification.IntegrityFailure, attacked.verify("desk", "whatever"))
    }

    @Test
    fun corruptJsonIsReportedAsIntegrityFailure() {
        val file = folder.newFile("corrupt-trust.json")
        file.writeText("{not valid json")
        val store = TrustStore(FileTrustPersistence(file), clock)
        assertFalse(store.integrityOk)
        assertEquals(PinVerification.IntegrityFailure, store.verify("desk", "fp"))
    }

    @Test
    fun verificationDistinguishesNewMatchAndKeyMismatch() {
        val store = TrustStore(InMemoryTrustPersistence(), clock)
        assertEquals(PinVerification.New("desk"), store.verify("desk", "fp"))

        val keyA = X25519CyberSigil.toBase64(X25519CyberSigil.generateKeyPair().publicKey)
        val pinned = store.pinIdentity("desk", "Desk", "mac", publicKeyBase64 = keyA)
        assertEquals(64, pinned.fingerprint.length)
        assertTrue(pinned.fingerprint.matches(Regex("[0-9a-f]{64}")))
        assertEquals(PinVerification.Matched(pinned), store.verifyIdentity("desk", keyA))

        val keyB = X25519CyberSigil.toBase64(X25519CyberSigil.generateKeyPair().publicKey)
        val mismatch = store.verifyIdentity("desk", keyB)
        assertTrue(mismatch is PinVerification.Mismatch)
        mismatch as PinVerification.Mismatch
        assertEquals("desk", mismatch.peerId)
        assertEquals(pinned.fingerprint, mismatch.expectedFingerprint)
        assertFalse(mismatch.presentedFingerprint == pinned.fingerprint)

        // A peer-id pin (no key) rejects a presented key fingerprint as a change.
        val idStore = TrustStore(InMemoryTrustPersistence(), clock)
        idStore.pinIdentity("laptop", "Laptop", "linux")
        val idFp = TrustedPeer.fingerprintFor("laptop", null)
        assertEquals(PinVerification.Matched(idStore.get("laptop")!!), idStore.verify("laptop", idFp))
        assertTrue(idStore.verifyIdentity("laptop", keyA) is PinVerification.Mismatch)
    }

    @Test
    fun revokeRemovesPinAndPersistsAcrossRestart() {
        val file = folder.newFile("revoke-trust.json")
        val store = TrustStore(FileTrustPersistence(file), clock)
        store.pinIdentity("desk", "Desk", "mac")
        assertTrue(store.revoke("desk"))
        assertFalse(store.revoke("desk"))
        assertNull(store.get("desk"))

        val restarted = TrustStore(FileTrustPersistence(file), clock)
        assertNull(restarted.get("desk"))
        assertEquals(PinVerification.New("desk"), restarted.verify("desk", TrustedPeer.fingerprintFor("desk", null)))
    }

    @Test
    fun fingerprintsAreDeterministicAndBindIdentity() {
        val key = X25519CyberSigil.toBase64(X25519CyberSigil.generateKeyPair().publicKey)
        assertEquals(
            TrustedPeer.fingerprintFor("desk", null),
            TrustedPeer.fingerprintFor("desk", null),
        )
        assertFalse(TrustedPeer.fingerprintFor("desk", null) == TrustedPeer.fingerprintFor("other", null))
        assertFalse(TrustedPeer.fingerprintFor("desk", null) == TrustedPeer.fingerprintFor("desk", key))
        // A malformed key falls back to the peer-id fingerprint rather than crashing.
        assertEquals(TrustedPeer.fingerprintFor("desk", "not-base64!!"), TrustedPeer.fingerprintFor("desk", null))
    }
}
