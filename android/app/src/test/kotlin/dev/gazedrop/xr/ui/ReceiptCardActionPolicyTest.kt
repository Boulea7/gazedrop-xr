package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.DeliveryFailure
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.TransferRecord
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * T20: the failure/receipt card must offer the inline retry and receipt-query
 * actions under exactly the same conditions the outer FlowRow used, so moving
 * the buttons into the card does not change when they are available.
 */
class ReceiptCardActionPolicyTest {

    private val proof = TransferRecord(
        transferId = "receiver-id", peerId = "desk", sessionId = "pair",
        status = "pending_approval", bytesSent = 5, totalBytes = 5,
        sha256 = "b".repeat(64), sha256Verified = true,
    )

    private fun verifyingFile() = OutgoingDelivery(
        "attempt", "file.txt", "text/plain", "desk", "Desk", "start",
        phase = DeliveryPhase.VERIFYING, bytesSent = 5, totalBytes = 5, sessionId = "pair",
    )

    @Test
    fun awaitingDecisionOffersCheckReceipt() {
        val pending = verifyingFile().afterUpload(proof)
        val actions = receiptCardActions(pending, verified = true)
        assertTrue(ReceiptCardAction.CHECK_RECEIPT in actions)
        assertFalse(ReceiptCardAction.RETRY_SEND in actions)
    }

    @Test
    fun checkingStateKeepsCheckActionVisibleButMarksBusy() {
        val checking = verifyingFile().afterUpload(proof).copy(isCheckingReceipt = true)
        val actions = receiptCardActions(checking, verified = true)
        assertTrue(ReceiptCardAction.CHECK_RECEIPT in actions)
        assertTrue(checking.isCheckingReceipt)
    }

    @Test
    fun failedRetryableOffersRetryOnlyWhenSessionVerified() {
        val failed = OutgoingDelivery(
            "attempt", "file.zip", "application/zip", "desk", "Desk", "start",
            phase = DeliveryPhase.FAILED, failure = DeliveryFailure.DELIVERY_UNCONFIRMED,
            canRetry = true, sessionId = "pair",
        )
        assertTrue(ReceiptCardAction.RETRY_SEND in receiptCardActions(failed, verified = true))
        assertFalse(ReceiptCardAction.RETRY_SEND in receiptCardActions(failed, verified = false))
    }

    @Test
    fun tooLargeFailureNeverOffersRetry() {
        val tooLarge = OutgoingDelivery(
            "attempt", "big.bin", "application/octet-stream", "desk", "Desk", "start",
            phase = DeliveryPhase.FAILED, failure = DeliveryFailure.FILE_TOO_LARGE,
            canRetry = true, sessionId = "pair",
        )
        assertFalse(ReceiptCardAction.RETRY_SEND in receiptCardActions(tooLarge, verified = true))
    }

    @Test
    fun excerptFailureWithoutRetryDoesNotOfferFileRetry() {
        val excerptFailed = OutgoingDelivery(
            "attempt", "文字摘录", "text/plain", "desk", "Desk", "start",
            phase = DeliveryPhase.FAILED, failure = DeliveryFailure.EXCERPT_UNSUPPORTED,
            canRetry = false, isExcerpt = true, sessionId = "pair",
        )
        val actions = receiptCardActions(excerptFailed, verified = true)
        assertFalse(ReceiptCardAction.RETRY_SEND in actions)
        assertFalse(ReceiptCardAction.CHECK_RECEIPT in actions)
    }

    @Test
    fun settledStatesOfferNoCardActions() {
        // The live receipt wire uses "completed" for a saved transfer and "rejected" for a decline.
        val saved = verifyingFile().afterUpload(proof).afterReceipt(proof.copy(status = "completed"))
        assertEquals(emptySet<ReceiptCardAction>(), receiptCardActions(saved, verified = true))
        val declined = verifyingFile().afterUpload(proof).afterReceipt(proof.copy(status = "rejected"))
        assertEquals(emptySet<ReceiptCardAction>(), receiptCardActions(declined, verified = true))
    }
}
