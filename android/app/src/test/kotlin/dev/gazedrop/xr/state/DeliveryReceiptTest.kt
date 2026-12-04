package dev.gazedrop.xr.state

import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.ReceiptEnd
import dev.gazedrop.xr.model.TransferRecord
import dev.gazedrop.xr.model.toOutgoingHistory
import dev.gazedrop.xr.network.GazeDropJsonCodec
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.*
import org.junit.Test

class DeliveryReceiptTest {
    private val file = OutgoingDelivery(
        attemptId = "first", filename = "notes.txt", mimeType = "text/plain", peerId = "desk", peerName = "Desk",
        startedAt = "2026-01-02T00:00:00Z", sessionId = "pair",
    )
    private val receipt = TransferRecord(
        transferId = "receipt", sessionId = "pair", peerId = "desk", filename = "notes.txt",
        sha256 = "a".repeat(64), sha256Verified = true, bytesSent = 5, totalBytes = 5, status = "pending_approval",
    )

    @Test fun initialCompletedMeansDeliveredEvenWhenPeerIncludesAMarker() {
        val completed = receipt.copy(status = "completed", recipientDecision = "saved")
        val legacy = file.afterUpload(completed)
        assertEquals(DeliveryPhase.DELIVERED, legacy.phase)
        assertFalse(legacy.canCheckReceipt)
        assertEquals(legacy, legacy.afterReceipt(completed))
    }

    @Test fun decisionRequiresOriginalPendingIdSessionHashAndBothByteCounts() {
        val waiting = file.afterUpload(receipt)
        val saved = receipt.copy(status = "completed")
        assertEquals(DeliveryPhase.AWAITING_DECISION, waiting.phase)
        assertTrue(waiting.canCheckReceipt)
        assertFalse(waiting.copy(isCheckingReceipt = true).canCheckReceipt)
        for (invalid in listOf(
            saved.copy(transferId = "other"), saved.copy(sessionId = "other"), saved.copy(sha256 = "b".repeat(64)),
            saved.copy(bytesSent = 4), saved.copy(totalBytes = 4), saved.copy(sha256Verified = false), null,
        )) {
            val offline = waiting.afterReceipt(invalid)
            assertEquals(DeliveryPhase.RECEIPT_UNAVAILABLE, offline.phase)
            assertTrue(offline.canCheckReceipt)
            assertEquals(DeliveryPhase.AWAITING_DECISION, offline.afterReceipt(receipt).phase)
            assertEquals(DeliveryPhase.SAVED, offline.afterReceipt(saved).phase)
        }
        val declined = waiting.afterReceipt(receipt.copy(status = "rejected"))
        assertEquals(DeliveryPhase.DECLINED, declined.phase)
        assertEquals(declined, declined.afterReceipt(saved))
        val expired = waiting.stopChecking(ReceiptEnd.PAIRING_EXPIRED)
        assertEquals(DeliveryPhase.DELIVERED, expired.phase)
        assertTrue(expired.deliveryAcknowledged)
        assertEquals(ReceiptEnd.PAIRING_EXPIRED, expired.receiptEnd)
        assertFalse(expired.canCheckReceipt)
        assertEquals(expired, expired.afterReceipt(saved))
    }

    @Test fun aLateResponseOrClosureKeepsTheLastVerifiedDeliveryAndDecision() {
        val pending = file.afterUpload(receipt)
        val savedReceipt = receipt.copy(status = "completed")
        val applySave: (OutgoingDelivery) -> OutgoingDelivery = { it.afterReceipt(savedReceipt) }
        val offline = pending.finishReceiptCheck(pairingCurrent = true, receiverClosed = false, applyReceipt = null)
        assertEquals(DeliveryPhase.RECEIPT_UNAVAILABLE, offline.phase)
        assertTrue(offline.deliveryAcknowledged && offline.canCheckReceipt)
        val expired = offline.finishReceiptCheck(false, false, applySave)
        val closed = offline.finishReceiptCheck(true, true, null)
        assertEquals(ReceiptEnd.PAIRING_EXPIRED, expired.receiptEnd)
        assertEquals(ReceiptEnd.RECEIVER_CLOSED, closed.receiptEnd)
        for (ended in listOf(expired, closed)) {
            assertEquals(DeliveryPhase.DELIVERED, ended.phase)
            assertTrue(ended.deliveryAcknowledged)
            assertFalse(ended.canCheckReceipt || ended.isCheckingReceipt)
            assertEquals(ended, ended.finishReceiptCheck(true, false, applySave))
        }
        val saved = offline.finishReceiptCheck(true, false, applySave)
        val declined = pending.afterReceipt(receipt.copy(status = "rejected"))
        for (decided in listOf(saved, declined)) {
            assertEquals(decided, decided.finishReceiptCheck(false, true, null))
            assertEquals(decided, decided.finishReceiptCheck(true, false, null))
            assertEquals(decided, decided.stopChecking(ReceiptEnd.RECEIVER_CLOSED))
        }
        val noProof = file.copy(phase = DeliveryPhase.AWAITING_DECISION, bytesSent = 5, totalBytes = 5)
        assertFalse(noProof.canCheckReceipt)
        assertEquals(DeliveryPhase.UNKNOWN, noProof.stopChecking(ReceiptEnd.PAIRING_EXPIRED).phase)
    }

    @Test fun historyHonorsReceiptEndOnlyWithAPreviousVerifiedPendingAndNoExplicitDecision() {
        for ((wire, reason) in mapOf("access_ended" to ReceiptEnd.RECEIVER_CLOSED, "pairing_expired" to ReceiptEnd.PAIRING_EXPIRED)) {
            val record = receipt.copy(receiptCheck = wire)
            val delivered = record.toOutgoingHistory()
            assertEquals(DeliveryPhase.DELIVERED, delivered.phase)
            assertEquals(reason, delivered.receiptEnd)
            assertTrue(delivered.deliveryAcknowledged)
            assertFalse(delivered.canCheckReceipt)
            val unknown = record.copy(sha256Verified = false).toOutgoingHistory()
            assertEquals(DeliveryPhase.UNKNOWN, unknown.phase)
            assertFalse(unknown.deliveryAcknowledged)
            assertNull(unknown.receiptEnd)
            assertEquals(DeliveryPhase.SAVED, record.copy(status = "completed", recipientDecision = "saved").toOutgoingHistory().phase)
            assertEquals(DeliveryPhase.DECLINED, record.copy(status = "rejected").toOutgoingHistory().phase)
            assertNull(record.copy(status = "completed", recipientDecision = "saved").toOutgoingHistory().receiptEnd)
        }
        assertNull(receipt.copy(receiptCheck = "new_unsupported_value").toOutgoingHistory().receiptEnd)
    }

    @Test fun aPriorDecisionNeverReplacesTheCurrentFileEvenWithIdenticalNamesAndRemoteIds() {
        val other = file.copy(attemptId = "second", peerId = "phone", sessionId = "pair-2")
        var state = GazeDropUiState().startOutgoing(file.afterUpload(receipt)).startOutgoing(other)
        assertTrue(state.isUploading)
        assertNull(state.currentOutgoing?.bytesSent)
        state = state.updateOutgoing("first") { it.afterReceipt(receipt.copy(status = "rejected")) }
        assertEquals(other, state.currentOutgoing)
        state = state.updateOutgoing("second") { it.afterUpload(receipt.copy(sessionId = "pair-2")) }
        assertEquals(DeliveryPhase.AWAITING_DECISION, state.currentOutgoing?.phase)
        assertFalse(state.isUploading)
        val draft = state.beginSystemShare()
        assertNull(draft.currentOutgoing)
        assertEquals(2, draft.outgoingHistory.size)
        assertTrue(draft.outgoingHistory.first().canCheckReceipt)
    }

    @Test fun historyKeepsDistinctSessionsAndOlderCompletedRemainsDelivered() {
        val active = file.afterUpload(receipt)
        val old = receipt.copy(sessionId = "old", status = "completed")
        val saved = old.copy(sessionId = "even-older", recipientDecision = "saved")
        val state = GazeDropUiState(transfers = listOf(receipt, old, saved, old.copy(direction = "receive")))
            .startOutgoing(active)
        assertEquals(listOf(DeliveryPhase.AWAITING_DECISION, DeliveryPhase.DELIVERED, DeliveryPhase.SAVED),
            state.outgoingHistory.map { it.phase })
    }

    @Test fun historicalDecisionsRequireAConsistentVerifiedReceipt() {
        val saved = receipt.copy(status = "completed", recipientDecision = "saved")
        for (incomplete in listOf(
            saved.copy(sha256Verified = false), saved.copy(sha256 = "short"), saved.copy(bytesSent = 4),
            saved.copy(transferId = ""), saved.copy(sessionId = ""), saved.copy(peerId = ""),
            saved.copy(status = "pending_approval"), saved.copy(status = "rejected"),
            saved.copy(totalBytes = -1, bytesSent = -1),
        )) assertEquals(DeliveryPhase.UNKNOWN, incomplete.toOutgoingHistory().phase)
        val missingCounts = GazeDropJsonCodec.parseTransferRecord(buildJsonObject {
            put("transfer_id", "historical")
            put("session_id", "pair")
            put("peer_id", "peer")
            put("sha256", "a".repeat(64))
            put("sha256_verified", true)
            put("recipient_decision", "saved")
            put("status", "completed")
        }).toOutgoingHistory()
        assertEquals(DeliveryPhase.UNKNOWN, missingCounts.phase)
        assertNull(missingCounts.totalBytes)
        val priorPending = receipt.toOutgoingHistory()
        assertEquals(DeliveryPhase.DELIVERED, priorPending.phase)
        assertFalse(priorPending.canCheckReceipt)
        assertEquals(DeliveryPhase.DECLINED, receipt.copy(status = "rejected").toOutgoingHistory().phase)
    }
}
