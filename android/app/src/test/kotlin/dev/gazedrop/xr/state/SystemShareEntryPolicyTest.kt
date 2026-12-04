package dev.gazedrop.xr.state

import android.net.FakeUri
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeLockPhase
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.PickedLocalFile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/**
 * T22 contract: an invalid system share or a cancelled picker leaves the existing selected
 * file, peer and confirmed pairing untouched (the controller only shows a notice). A genuinely
 * read payload is the only thing that replaces the draft, with the two entry modes keeping
 * different recipient semantics.
 */
class SystemShareEntryPolicyTest {
    private val now = Instant.parse("2026-12-04T12:00:00Z")
    private val peer = IdentityCard(peerId = "desk", displayName = "Desk")
    private val session = GazeSession(
        sessionId = "pair-1", peerId = peer.peerId, peerName = peer.displayName,
        sigil = "❖ ⬡ ✦ ⌘", sessionToken = "token-1",
        expiresAt = now.plusSeconds(900).toString(), status = "locked",
    )
    private val fileA = PickedLocalFile("a.txt", "text/plain", 10, FakeUri("content://test/a.txt", "/a.txt"))
    private val fileB = PickedLocalFile("b.png", "image/png", 20, FakeUri("content://test/b.png", "/b.png"))

    private fun readyDraft(): GazeDropUiState {
        val placements = RadarLayoutEngine.buildPlacements(listOf(peer), mapOf(peer.peerId to session), peer.peerId)
        return GazeDropUiState(
            selectedPeerId = peer.peerId,
            peers = placements,
            sessions = mapOf(peer.peerId to session),
            confirmedSessionId = session.sessionId,
            lockPhase = GazeLockPhase.LOCKED,
            pickedFile = fileA,
            systemShareRevision = 1L,
        )
    }

    @Test
    fun invalidShareOrCancelledPickPreservesFilePeerAndPairingExactly() {
        val ready = readyDraft()
        val unchanged = SystemShareEntryPolicy.rejectedOrCancelled(ready)
        // The policy is identity-preserving: the controller layers a banner on top via copy().
        assertSame(ready, unchanged)
        assertEquals(fileA, unchanged.pickedFile)
        assertEquals(peer.peerId, unchanged.selectedPeerId)
        assertEquals(session.sessionId, unchanged.confirmedSessionId)
        assertEquals(GazeLockPhase.LOCKED, unchanged.lockPhase)
        assertEquals(1L, unchanged.systemShareRevision)
        assertEquals(session, unchanged.activeSessionForSelected)

        // "Only a prompt": the banner update changes nothing in the draft/pairing fields.
        val prompted = ready.copy(bannerMessage = "请分享一份可读取的文件。", bannerIsError = true)
        assertEquals(fileA, prompted.pickedFile)
        assertEquals(peer.peerId, prompted.selectedPeerId)
        assertEquals(session.sessionId, prompted.confirmedSessionId)
        assertTrue(prompted.bannerIsError)
        // The send action remains backed by the original ready draft.
        val verified = prompted.activeSessionForSelected?.let { prompted.confirmedSessionId == it.sessionId } == true
        assertTrue(verified && prompted.pickedFile != null && prompted.selectedPeer != null)
    }

    @Test
    fun acceptedSystemShareReplacesFileAndStartsFreshRecipientConfirmation() {
        val after = SystemShareEntryPolicy.acceptedSystemFile(readyDraft(), fileB)
        assertEquals(fileB, after.pickedFile)
        assertNull(after.selectedPeerId)
        assertNull(after.confirmedSessionId)
        assertEquals(GazeLockPhase.IDLE, after.lockPhase)
        assertEquals(2L, after.systemShareRevision)
        assertTrue(after.peers.all { !it.isSelected })
        assertNull(after.activeSessionForSelected)
        assertFalse(after.bannerIsError)
        // The locked session record is retained in the map; selection is what the consent gate uses.
        assertTrue(after.sessions.containsKey(peer.peerId))
    }

    @Test
    fun acceptedInAppPickReplacesFileButKeepsConfirmedRecipient() {
        val after = SystemShareEntryPolicy.acceptedPickedFile(readyDraft(), fileB)
        assertEquals(fileB, after.pickedFile)
        assertEquals(peer.peerId, after.selectedPeerId)
        assertEquals(session.sessionId, after.confirmedSessionId)
        assertEquals(GazeLockPhase.LOCKED, after.lockPhase)
        assertEquals(1L, after.systemShareRevision)
        assertEquals(session, after.activeSessionForSelected)
        assertTrue(after.confirmedSessionId == after.activeSessionForSelected?.sessionId)
    }
}
