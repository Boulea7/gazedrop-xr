package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.DeliveryFailure
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.ReceiptEnd
import dev.gazedrop.xr.model.TransferRecord
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

/**
 * T18 guards for the receipt-card status semantics:
 *  - waiting / receipt-unavailable / delivered / unknown / saved / declined /
 *    failed cards never get a determinate byte track (the old bug showed a
 *    full 100% bar on the waiting card);
 *  - each phase gets the matching tone and icon kind, so decline/unknown are
 *    icon + colored text instead of a green "verified delivery" check;
 *  - the new help-circle vector resource is a valid 24dp vector.
 */
class ReceiptStatusPresentationTest {

    private val proof = TransferRecord(
        transferId = "receiver-id", peerId = "desk", sessionId = "pair",
        status = "pending_approval", bytesSent = 5, totalBytes = 5,
        sha256 = "b".repeat(64), sha256Verified = true,
    )

    private fun verifyingFile() = OutgoingDelivery(
        "attempt", "file.txt", "text/plain", "desk", "Desk", "start",
        phase = DeliveryPhase.VERIFYING, bytesSent = 5, totalBytes = 5, sessionId = "pair",
    )

    private fun failedDelivery() = OutgoingDelivery(
        "attempt", "big.bin", "application/octet-stream", "desk", "Desk", "start",
        phase = DeliveryPhase.FAILED, failure = DeliveryFailure.DELIVERY_UNCONFIRMED,
        canRetry = true, sessionId = "pair",
    )

    @Test
    fun waitingCardWithFullByteCountHasNoMeter() {
        val waiting = verifyingFile().afterUpload(proof) // AWAITING_DECISION, bytes == total
        assertEquals(DeliveryPhase.AWAITING_DECISION, waiting.phase)
        assertEquals(ReceiptMeterKind.HIDDEN, receiptMeterPolicy(waiting).kind)
        assertEquals(ReceiptStatusTone.WAITING, receiptStatusTone(waiting.phase))
        assertEquals(ReceiptStatusIconKind.CLOCK, receiptStatusIconKind(waiting.phase))
    }

    @Test
    fun everyNonTransferringPhaseHidesTheMeter() {
        val pending = verifyingFile().afterUpload(proof)
        val offline = pending.afterReceipt(null)
        val expired = offline.stopChecking(ReceiptEnd.PAIRING_EXPIRED)
        val closed = pending.stopChecking(ReceiptEnd.RECEIVER_CLOSED)
        val saved = pending.afterReceipt(proof.copy(status = "completed"))
        val declined = pending.afterReceipt(proof.copy(status = "rejected"))
        val unknown = pending.afterReceipt(null).copy(phase = DeliveryPhase.UNKNOWN)
        for (delivery in listOf(
            verifyingFile(), // VERIFYING at full bytes
            pending, offline, expired, closed, saved, declined, unknown, failedDelivery(),
            OutgoingDelivery("p", "p", "text/plain", "d", "D", "t", phase = DeliveryPhase.PREPARING),
        )) {
            assertEquals(
                "Meter must be hidden for ${delivery.phase}",
                ReceiptMeterKind.HIDDEN,
                receiptMeterPolicy(delivery).kind,
            )
        }
    }

    @Test
    fun declinedAndUnknownUseDistinctDangerAndUnknownIcons() {
        val declined = verifyingFile().afterUpload(proof)
            .afterReceipt(proof.copy(status = "rejected"))
        assertEquals(DeliveryPhase.DECLINED, declined.phase)
        assertEquals(ReceiptStatusTone.DANGER, receiptStatusTone(declined.phase))
        assertEquals(ReceiptStatusIconKind.CROSS, receiptStatusIconKind(declined.phase))

        val unknown = OutgoingDelivery(
            "u", "file.bin", "application/octet-stream", "desk", "Desk", "start",
            phase = DeliveryPhase.UNKNOWN,
        )
        assertEquals(ReceiptStatusTone.UNKNOWN, receiptStatusTone(unknown.phase))
        assertEquals(ReceiptStatusIconKind.HELP_CIRCLE, receiptStatusIconKind(unknown.phase))

        val saved = verifyingFile().afterUpload(proof).afterReceipt(proof.copy(status = "completed"))
        assertEquals(ReceiptStatusTone.SUCCESS, receiptStatusTone(saved.phase))
        assertEquals(ReceiptStatusIconKind.CHECK_CIRCLE, receiptStatusIconKind(saved.phase))
    }

    @Test
    fun transferringMeterReportsRealFractionOnly() {
        val partial = OutgoingDelivery(
            "t", "file.zip", "application/zip", "desk", "Desk", "start",
            phase = DeliveryPhase.TRANSFERRING, bytesSent = 3, totalBytes = 10,
        )
        val policy = receiptMeterPolicy(partial)
        assertEquals(ReceiptMeterKind.DETERMINATE, policy.kind)
        assertEquals(0.3f, policy.fraction, 1e-6f)

        val zero = partial.copy(bytesSent = 0)
        assertEquals(0f, receiptMeterPolicy(zero).fraction, 0f)

        val full = partial.copy(bytesSent = 10)
        assertEquals(1f, receiptMeterPolicy(full).fraction, 0f)

        val noTotal = partial.copy(totalBytes = null)
        assertEquals(ReceiptMeterKind.HIDDEN, receiptMeterPolicy(noTotal).kind)
        val negativeBytes = partial.copy(bytesSent = -1)
        assertEquals(ReceiptMeterKind.HIDDEN, receiptMeterPolicy(negativeBytes).kind)
    }

    @Test
    fun activePhasesHaveNoStatusIconButKeepAccentTone() {
        for (phase in listOf(
            DeliveryPhase.PREPARING, DeliveryPhase.TRANSFERRING, DeliveryPhase.VERIFYING,
        )) {
            assertEquals(ReceiptStatusIconKind.NONE, receiptStatusIconKind(phase))
            assertEquals(ReceiptStatusTone.ACTIVE, receiptStatusTone(phase))
        }
        // The resource mapping for the icon kinds is non-zero except NONE.
        assertEquals(0, receiptStatusIconRes(ReceiptStatusIconKind.NONE))
        for (kind in ReceiptStatusIconKind.entries.filter { it != ReceiptStatusIconKind.NONE }) {
            assertNotEquals(0, receiptStatusIconRes(kind))
        }
    }

    @Test
    fun helpCircleVectorIsAValid24dpVector() {
        val file = File("src/main/res/drawable/gd_help_circle.xml")
        assertTrue("gd_help_circle.xml must exist", file.isFile)
        val doc = DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }
            .newDocumentBuilder().parse(file)
        val vector = doc.getElementsByTagName("vector").item(0) as Element
        assertEquals("24", vector.getAttribute("android:viewportWidth"))
        assertEquals("24", vector.getAttribute("android:viewportHeight"))
        val paths = doc.getElementsByTagName("path")
        assertTrue("help-circle needs circle + question paths", paths.length >= 3)
    }
}
