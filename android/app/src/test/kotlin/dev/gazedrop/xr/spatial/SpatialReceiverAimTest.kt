package dev.gazedrop.xr.spatial

import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.state.RadarLayoutEngine
import java.time.Instant
import org.junit.Assert.*
import org.junit.Test

class SpatialReceiverAimTest {
    private val eye = StagePoint(0f, 1.6f, 0f)
    private val straight = StagePoint(0f, 0f, -1f)
    private val mac = StagePoint(0f, 1.6f, -1f)
    private val other = StagePoint(.55f, 1.6f, -1f)

    @Test fun intersectsOnlyRealPositionsInFrontOfEye() {
        val positions = mapOf("mac" to mac, "other" to other)
        assertEquals(AimHit.One("mac"), intersectMarks(eye, straight, positions))
        assertEquals(AimHit.One("other"), intersectMarks(eye, other - eye, positions))
        assertEquals(AimHit.None, intersectMarks(eye, StagePoint(0f, 0f, 1f), positions))
        assertEquals(AimHit.None, intersectMarks(eye, straight, emptyMap()))
        assertEquals(AimHit.None, intersectMarks(eye, StagePoint(Float.NaN, 0f, 0f), positions))
        assertEquals(AimHit.Ambiguous, intersectMarks(eye, straight, positions + ("behind" to StagePoint(.04f, 1.6f, -2f))))
    }

    @Test fun lookingAndButtonAloneCannotChooseEvenWhenAligned() {
        val aim = StableEyeAim()
        val start = 100_000L
        for (t in listOf(0L, 50L, 100L, 160L)) aim.observe(AimHit.One("mac"), start+t, start+t)
        assertEquals("mac", aim.stableAt(start + 170))
        assertNull(aim.explicitChoice(start + 170, setOf("mac"), false))
        assertNull(aim.explicitChoice(start + 170, emptySet(), true))
        assertEquals("mac", aim.explicitChoice(start + 170, setOf("mac"), true))
        assertNull(aim.explicitChoice(start + 450, setOf("mac"), true))
        aim.observe(AimHit.Ambiguous, start + 180, start + 180)
        assertNull(aim.explicitChoice(start + 190, setOf("mac"), true))
        aim.observe(AimHit.None, start + 200, start + 200)
        assertNull(aim.explicitChoice(start + 200, setOf("mac"), true))
    }

    @Test fun repeatedStaleOrMovedGazeRequiresNewSamplesAndButtonRelease() {
        val aim = StableEyeAim()
        for (t in listOf(1000L, 1050L, 1100L, 1160L)) aim.observe(AimHit.One("a"), t, t)
        aim.observe(AimHit.One("b"), 1210, 1210)
        assertNull(aim.stableAt(1210))
        repeat(9) { aim.observe(AimHit.One("b"), 1210, 1210) }
        assertNull(aim.stableAt(1210))
        aim.observe(AimHit.One("b"), 1210, 1700)
        assertNull(aim.stableAt(1700))
        val input = ReleasedButton()
        assertFalse(input.press(true))
        assertFalse(input.press(false))
        assertTrue(input.press(true))
        assertFalse(input.press(true))
    }

    @Test fun onlyExplicitlyComparedOnlineSessionCanBindItsOriginalPeer() {
        val now = Instant.now()
        val peer = IdentityCard("receiver", "Private example")
        val session = GazeSession("pair", peer.peerId, peer.displayName, targetUrl="http://127.0.0.1:9499", sigil="synthetic",
            expiresAt=now.plusSeconds(300).toString(), sessionToken="unit-test-only")
        val peers = RadarLayoutEngine.buildPlacements(listOf(peer), mapOf(peer.peerId to session), peer.peerId)
        val state = GazeDropUiState(peers=peers, selectedPeerId=peer.peerId, sessions=mapOf(peer.peerId to session), confirmedSessionId="pair")
        val chosen = requireNotNull(SpatialReceiver.confirmed(state))
        assertTrue(chosen.availableIn(state,now))
        assertNull(SpatialReceiver.confirmed(state.copy(confirmedSessionId=null)))
        assertNull(SpatialReceiver.confirmed(state.copy(selectedPeerId=null)))
        assertFalse(chosen.availableIn(state.copy(peers=emptyList()),now))
        assertFalse(chosen.availableIn(state,now.plusSeconds(301)))
        assertFalse(chosen.availableIn(state.copy(sessions=mapOf(peer.peerId to session.copy(sessionId="re-paired"))),now))
        assertFalse(chosen.availableIn(state.copy(sessions=mapOf(peer.peerId to session.copy(targetUrl="http://127.0.0.1:9500"))),now))
    }
}
