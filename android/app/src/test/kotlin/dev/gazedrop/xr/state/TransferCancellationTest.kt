package dev.gazedrop.xr.state

import android.net.FakeUri
import dev.gazedrop.xr.model.DeliveryFailure
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeLockPhase
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.PickedLocalFile
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.Instant

/**
 * T37/M3 state side: cancelling an in-flight upload parks the delivery in the explicit
 * CANCELLED failed state and the retry-availability rule makes it retryable while the draft
 * (file + confirmed unexpired peer) is intact.
 */
class TransferCancellationTest {
    private val now = Instant.now()
    private val peer = IdentityCard(peerId = "desk", displayName = "Desk")
    private val session = GazeSession(
        sessionId = "pair-1", peerId = peer.peerId, peerName = peer.displayName,
        sigil = "❖ ⬡ ✦ ⌘", sessionToken = "token-1",
        expiresAt = now.plusSeconds(900).toString(), status = "locked",
    )
    private val fileA = PickedLocalFile("big.bin", "application/octet-stream", 4_000_000,
        FakeUri("content://test/big.bin", "/big.bin"))

    private fun readyState(delivery: OutgoingDelivery): GazeDropUiState {
        val placements = RadarLayoutEngine.buildPlacements(listOf(peer), mapOf(peer.peerId to session), peer.peerId)
        val ready = GazeDropUiState(
            selectedPeerId = peer.peerId,
            peers = placements,
            sessions = mapOf(peer.peerId to session),
            confirmedSessionId = session.sessionId,
            lockPhase = GazeLockPhase.LOCKED,
            pickedFile = fileA,
        )
        return ready.startOutgoing(delivery)
    }

    private fun uploadingDelivery(phase: DeliveryPhase = DeliveryPhase.TRANSFERRING) = OutgoingDelivery(
        attemptId = "attempt-1", filename = "big.bin", mimeType = "application/octet-stream",
        peerId = peer.peerId, peerName = peer.displayName, startedAt = now.toString(),
        sessionId = session.sessionId, phase = phase, bytesSent = 1_200_000, totalBytes = 4_000_000,
    )

    @Test
    fun cancellationParksUploadingDeliveryAsCancelledFailure() {
        val cancelled = uploadingDelivery().cancelledByUser()
        assertEquals(DeliveryPhase.FAILED, cancelled.phase)
        assertEquals(DeliveryFailure.CANCELLED, cancelled.failure)
        assertFalse(cancelled.isUploading)
        assertEquals(null, cancelled.speedBytesPerSecond)
        // A cancellation applied after the transfer already left the uploading phases is a no-op.
        val decided = uploadingDelivery(DeliveryPhase.AWAITING_DECISION).copy(receiptId = "hdf-1")
        assertEquals(decided, decided.cancelledByUser())
    }

    @Test
    fun cancelledFileTransferBecomesRetryableWithIntactDraft() {
        val state = readyState(uploadingDelivery())
        val afterCancel = state.updateOutgoing("attempt-1") { it.cancelledByUser() }.withRetryAvailability()
        val current = requireNotNull(afterCancel.currentOutgoing)
        assertEquals(DeliveryPhase.FAILED, current.phase)
        assertEquals(DeliveryFailure.CANCELLED, current.failure)
        assertTrue("cancelled transfer must be retryable", current.canRetry)
        // The draft and pairing that retryOutgoing -> beamActivePayload needs are still present.
        assertEquals(fileA, afterCancel.pickedFile)
        assertEquals(peer.peerId, afterCancel.selectedPeerId)
        assertEquals(session.sessionId, afterCancel.confirmedSessionId)
        assertEquals(session, afterCancel.activeSessionForSelected)
    }

    @Test
    fun cancelledTransferIsNotRetryableWhenPairingExpiredOrFileGone() {
        val expiredSession = session.copy(expiresAt = Instant.now().minusSeconds(10).toString())
        val placements = RadarLayoutEngine.buildPlacements(listOf(peer), mapOf(peer.peerId to expiredSession), peer.peerId)
        val expiredState = GazeDropUiState(
            selectedPeerId = peer.peerId, peers = placements,
            sessions = mapOf(peer.peerId to expiredSession), confirmedSessionId = session.sessionId,
            lockPhase = GazeLockPhase.LOCKED, pickedFile = fileA,
        ).startOutgoing(uploadingDelivery())
        val afterExpired = expiredState.updateOutgoing("attempt-1") { it.cancelledByUser() }.withRetryAvailability()
        assertFalse(requireNotNull(afterExpired.currentOutgoing).canRetry)

        val noFile = readyState(uploadingDelivery()).copy(pickedFile = null)
        val afterNoFile = noFile.updateOutgoing("attempt-1") { it.cancelledByUser() }.withRetryAvailability()
        assertFalse(requireNotNull(afterNoFile.currentOutgoing).canRetry)
    }

    @Test
    fun cancelledExcerptDoesNotClaimFileRetry() {
        val excerpt = uploadingDelivery().copy(isExcerpt = true, mimeType = "text/plain", filename = "note.txt")
        val state = readyState(excerpt)
        val after = state.updateOutgoing("attempt-1") { it.cancelledByUser() }.withRetryAvailability()
        // The file-retry rule excludes excerpts; the UI routes them back to the excerpt draft.
        assertFalse(requireNotNull(after.currentOutgoing).canRetry)
    }
}
