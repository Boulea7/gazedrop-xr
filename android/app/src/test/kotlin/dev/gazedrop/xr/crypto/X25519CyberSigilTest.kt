package dev.gazedrop.xr.crypto

import dev.gazedrop.xr.crypto.X25519CyberSigil.toHexLower
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class X25519CyberSigilTest {
    private fun hexToBytes(hex: String): ByteArray {
        val clean = hex.replace(" ", "")
        return ByteArray(clean.length / 2) { i ->
            clean.substring(i * 2, i * 2 + 2).toInt(16).toByte()
        }
    }

    @Test
    fun rfc7748Section61TestVectorMatchesByteForByte() {
        // RFC 7748 Section 6.1 official Alice / Bob X25519 test vector
        val alicePriv = hexToBytes("77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
        val expectedAlicePub = hexToBytes("8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a")
        val bobPriv = hexToBytes("5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb")
        val expectedBobPub = hexToBytes("de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f")
        val expectedShared = hexToBytes("4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742")

        val alicePub = X25519CyberSigil.publicKeyFromPrivate(alicePriv)
        val bobPub = X25519CyberSigil.publicKeyFromPrivate(bobPriv)

        assertArrayEquals(expectedAlicePub, alicePub)
        assertArrayEquals(expectedBobPub, bobPub)

        val sharedA = X25519CyberSigil.x25519(alicePriv, bobPub)
        val sharedB = X25519CyberSigil.x25519(bobPriv, alicePub)

        assertArrayEquals(expectedShared, sharedA)
        assertArrayEquals(expectedShared, sharedB)
    }

    @Test
    fun initiatorAndResponderDeriveIdenticalCyberSigilTokenAndProof() {
        val initKp = X25519CyberSigil.generateKeyPair()
        val respKp = X25519CyberSigil.generateKeyPair()
        val nonceA = X25519CyberSigil.randomBytes(16)
        val nonceB = X25519CyberSigil.randomBytes(16)
        val sessionId = "gd-test-session-01"

        val initDerived = X25519CyberSigil.deriveHandshake(
            privateKey32 = initKp.privateKey,
            peerPublicKey32 = respKp.publicKey,
            initiatorPub32 = initKp.publicKey,
            responderPub32 = respKp.publicKey,
            nonceA16 = nonceA,
            nonceB16 = nonceB,
            sessionId = sessionId,
        )
        val respDerived = X25519CyberSigil.deriveHandshake(
            privateKey32 = respKp.privateKey,
            peerPublicKey32 = initKp.publicKey,
            initiatorPub32 = initKp.publicKey,
            responderPub32 = respKp.publicKey,
            nonceA16 = nonceA,
            nonceB16 = nonceB,
            sessionId = sessionId,
        )

        assertEquals(initDerived.sigil, respDerived.sigil)
        assertEquals(initDerived.sigilSymbols, respDerived.sigilSymbols)
        assertEquals(4, initDerived.sigilSymbols.size)
        assertEquals(initDerived.sigilNames, respDerived.sigilNames)
        assertEquals(initDerived.sessionToken, respDerived.sessionToken)
        assertEquals(initDerived.confirmProof, respDerived.confirmProof)
        assertEquals(initDerived.sigilFingerprint, respDerived.sigilFingerprint)
        assertEquals(8, initDerived.sigilFingerprint.length)
        assertEquals(64, initDerived.sessionToken.length)
        assertEquals(64, initDerived.confirmProof.length)
        assertEquals(initDerived.sharedSecret.toHexLower(), respDerived.sharedSecret.toHexLower())
    }

    @Test
    fun redactsCommonSecretsCleanly() {
        val synthKey = listOf("sk", "synthetic0123456789012345").joinToString("-")
        val synthBearer = "Bearer " + "sampleJwtPayload1234567890"
        val raw = "token=$synthKey and $synthBearer"
        val (redacted, count) = X25519CyberSigil.redactPotentialSecrets(raw)
        assertTrue(count >= 2)
        assertTrue(!redacted.contains("synthetic0123"))
        assertTrue(!redacted.contains("sampleJwtPayload"))
    }
}
