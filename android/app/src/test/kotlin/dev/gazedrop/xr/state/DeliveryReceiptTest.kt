package dev.gazedrop.xr.state

import dev.gazedrop.xr.model.BeamArcState
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.TransferRecord
import org.junit.Assert.*
import org.junit.Test

class DeliveryReceiptTest {
    @Test
    fun repeatedNamesFollowTheVerifiedTransferId() {
        val old = TransferRecord(transferId = "old", peerId = "desk", filename = "notes.txt", status = "rejected")
        val new = old.copy(transferId = "new", status = "pending_approval")
        val arc = BeamArcState(active = true, targetPeerId = "desk", payloadLabel = "notes.txt")
        val state = GazeDropUiState(beamArc = arc, transfers = listOf(old, new))
        assertNull(state.currentOutgoingReceipt)
        assertNull(state.copy(beamArc = arc.copy(active = false)).currentOutgoingReceipt)
        val verified = arc.copy(active = false, verifiedReceipt = true, receiptId = new.transferId)
        assertEquals(new, state.copy(beamArc = verified).currentOutgoingReceipt)
    }
}
