package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.DeliveryFailure
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.OutgoingDelivery
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * T38 guards for the in-card stop action visibility. The button must appear
 * for every active upload phase (including preparing hashing and
 * post-flush verification) and must never appear once the delivery has reached
 * a decision or terminal state; the click target is the B-zone T37
 * `GazeDropController.cancelActiveTransfer()` seam.
 */
class UploadStopActionPolicyTest {

    private fun delivery(phase: DeliveryPhase, failure: DeliveryFailure? = null) = OutgoingDelivery(
        attemptId = "attempt",
        filename = "file.zip",
        mimeType = "application/zip",
        peerId = "desk",
        peerName = "Desk",
        startedAt = "2026-12-04T00:00:00Z",
        phase = phase,
        bytesSent = if (phase == DeliveryPhase.TRANSFERRING) 3 else null,
        totalBytes = 10,
        failure = failure,
        sessionId = "pair",
    )

    @Test
    fun stopIsAvailableInEveryActiveUploadPhase() {
        for (phase in listOf(
            DeliveryPhase.PREPARING,
            DeliveryPhase.TRANSFERRING,
            DeliveryPhase.VERIFYING,
        )) {
            assertTrue("stop should be available in $phase", receiptCancelAvailable(delivery(phase)))
        }
    }

    @Test
    fun stopIsHiddenAfterDecisionOrSettlement() {
        for (phase in listOf(
            DeliveryPhase.AWAITING_DECISION,
            DeliveryPhase.RECEIPT_UNAVAILABLE,
            DeliveryPhase.DELIVERED,
            DeliveryPhase.SAVED,
            DeliveryPhase.DECLINED,
            DeliveryPhase.UNKNOWN,
        )) {
            assertFalse("stop must be hidden in $phase", receiptCancelAvailable(delivery(phase)))
        }
    }

    @Test
    fun stopIsHiddenForFailedCancelledOrOtherwiseFailedCards() {
        assertFalse(receiptCancelAvailable(delivery(DeliveryPhase.FAILED, DeliveryFailure.DELIVERY_UNCONFIRMED)))
        // B T37 parks user cancellation as FAILED + CANCELLED; the card then
        // offers T20 retry rather than another stop action.
        assertFalse(receiptCancelAvailable(delivery(DeliveryPhase.FAILED, DeliveryFailure.CANCELLED)))
    }
}
