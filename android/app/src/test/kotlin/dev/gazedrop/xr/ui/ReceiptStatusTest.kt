package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.ReceiptEnd
import dev.gazedrop.xr.model.TransferRecord
import dev.gazedrop.xr.model.toOutgoingHistory
import org.junit.Assert.*
import org.junit.Test

class ReceiptStatusTest {
    private val file = OutgoingDelivery("attempt", "file.txt", "text/plain", "desk", "Desk", "start",
        phase = DeliveryPhase.VERIFYING, bytesSent = 5, totalBytes = 5, sessionId = "pair")
    private val proof = TransferRecord(transferId = "receiver-id", peerId = "desk", sessionId = "pair",
        status = "pending_approval", bytesSent = 5, totalBytes = 5, sha256 = "b".repeat(64), sha256Verified = true)

    @Test fun bothLocalesDistinguishClosedOfflineAndUnverifiedAtFullByteCount() {
        val pending = file.afterUpload(proof)
        val offline = pending.afterReceipt(null)
        val expired = offline.stopChecking(ReceiptEnd.PAIRING_EXPIRED)
        val closed = pending.stopChecking(ReceiptEnd.RECEIVER_CLOSED)
        val unverified = proof.copy(sha256Verified = false, receiptCheck = "access_ended").toOutgoingHistory()
        for (locale in AppLocale.entries) {
            val delivered = locale.text("已送达", "Delivered")
            for (confirmed in listOf(pending, offline, expired, closed)) {
                assertTrue(confirmed.statusTitle(locale).startsWith(delivered))
                assertFalse(confirmed.cardTitle(locale).contains(delivered))
                assertTrue(confirmed.statusTitle(locale).endsWith(confirmed.cardTitle(locale)))
                assertFalse(confirmed.statusTitle(locale).contains(locale.text("已保存", "Saved by recipient")))
            }
            assertFalse(file.statusTitle(locale).startsWith(delivered))
            assertFalse(unverified.statusTitle(locale).startsWith(delivered))
            assertEquals(unverified.cardTitle(locale), unverified.statusTitle(locale))
            assertNotEquals(expired.decisionNote(locale), closed.decisionNote(locale))
            assertNotEquals(offline.statusTitle(locale), closed.statusTitle(locale))
            val archived = proof.copy(receiptCheck = "access_ended").toOutgoingHistory()
            assertEquals(closed.statusTitle(locale), archived.statusTitle(locale))
            assertEquals(closed.decisionNote(locale), archived.decisionNote(locale))
        }
    }
}
