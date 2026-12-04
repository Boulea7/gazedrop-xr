package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.RadarPeerPlacement
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * T15: the device row overflow menu exposes Forget for the persisted tunnel
 * and Remember only for a verified local invitation; ordinary discovered
 * peers have no row menu (the broader trust store is T14).
 */
class PeerRowMenuPolicyTest {

    private fun placement(
        source: String,
        peerId: String = "tunnel-1",
        session: GazeSession? = null,
    ) = RadarPeerPlacement(
        peer = IdentityCard(
            peerId = peerId,
            displayName = "Mac workstation",
            deviceKind = "mac",
            addresses = listOf("127.0.0.1"),
            port = 24997,
            source = source,
        ),
        angleRad = 0f,
        radiusFrac = 1f,
        normX = 0.5f,
        normY = 0.5f,
        worldX = 0f,
        worldY = 0f,
        worldZ = -1f,
        session = session,
        isSelected = false,
        isLocked = session != null,
    )

    private fun confirmedSession(sessionId: String = "pair-1") = GazeSession(
        sessionId = sessionId,
        peerId = "tunnel-1",
        peerName = "Mac workstation",
        targetUrl = "http://127.0.0.1:24997",
        sigil = "synthetic",
        expiresAt = Instant.now().plusSeconds(300).toString(),
        sessionToken = "unit-test-only",
        status = "locked",
    )

    @Test
    fun savedTunnelRowOffersForget() {
        val actions = peerRowActions(placement(source = "saved_tunnel"), confirmedSessionId = null)
        assertEquals(setOf(PeerRowAction.FORGET_CONNECTION), actions)
    }

    @Test
    fun verifiedInvitationRowOffersRemember() {
        val session = confirmedSession()
        val actions = peerRowActions(
            placement(source = "local_invitation", session = session),
            confirmedSessionId = session.sessionId,
        )
        assertEquals(setOf(PeerRowAction.REMEMBER_CONNECTION), actions)
        assertFalse(PeerRowAction.FORGET_CONNECTION in actions)
    }

    @Test
    fun invitationBeforeCodesMatchHasNoMenuAction() {
        val session = confirmedSession()
        // Session exists but the user has not tapped "Codes match" yet.
        val actions = peerRowActions(
            placement(source = "local_invitation", session = session),
            confirmedSessionId = null,
        )
        assertTrue(actions.isEmpty())
    }

    @Test
    fun ordinaryDiscoveredPeerHasNoRowMenu() {
        assertEquals(emptySet<PeerRowAction>(), peerRowActions(placement(source = "mdns"), confirmedSessionId = null))
        val companion = placement(source = "companion", session = confirmedSession())
        assertEquals(emptySet<PeerRowAction>(), peerRowActions(companion, confirmedSessionId = "pair-1"))
    }
}
