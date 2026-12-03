package dev.gazedrop.xr.model

private val receiptSha256 = Regex("[a-fA-F0-9]{64}")

enum class DeliveryPhase {
    PREPARING, TRANSFERRING, VERIFYING, AWAITING_DECISION, RECEIPT_UNAVAILABLE,
    DELIVERED, SAVED, DECLINED, FAILED, UNKNOWN,
}

enum class DeliveryFailure { FILE_UNREADABLE, FILE_TOO_LARGE, PAIRING_EXPIRED, DELIVERY_UNCONFIRMED }

data class OutgoingDelivery(
    val attemptId: String,
    val filename: String,
    val mimeType: String,
    val peerId: String,
    val peerName: String,
    val startedAt: String,
    val phase: DeliveryPhase = DeliveryPhase.PREPARING,
    val bytesSent: Long? = null,
    val totalBytes: Long? = null,
    val speedBytesPerSecond: Double? = null,
    val receiptId: String? = null,
    val isCheckingReceipt: Boolean = false,
    val canRetry: Boolean = false,
    val failure: DeliveryFailure? = null,
    internal val sessionId: String = "",
    internal val verifiedSha256: String? = null,
) {
    val isUploading: Boolean
        get() = phase == DeliveryPhase.PREPARING || phase == DeliveryPhase.TRANSFERRING || phase == DeliveryPhase.VERIFYING

    internal val awaitsDecision: Boolean
        get() = phase == DeliveryPhase.AWAITING_DECISION || phase == DeliveryPhase.RECEIPT_UNAVAILABLE

    val canCheckReceipt: Boolean
        get() = awaitsDecision && !isCheckingReceipt

    internal fun afterUpload(receipt: TransferRecord): OutgoingDelivery = copy(
        // Some older receivers return "completed" as soon as the bytes arrive.
        phase = if (receipt.status == "pending_approval") DeliveryPhase.AWAITING_DECISION else DeliveryPhase.DELIVERED,
        bytesSent = receipt.bytesSent,
        totalBytes = receipt.totalBytes,
        speedBytesPerSecond = null,
        receiptId = receipt.transferId,
        verifiedSha256 = receipt.sha256,
    )

    internal fun afterReceipt(receipt: TransferRecord?): OutgoingDelivery {
        if (!awaitsDecision) return this
        val matches = receipt != null && receipt.transferId == receiptId && receipt.sessionId == sessionId &&
            receipt.sha256Verified && verifiedSha256 != null && verifiedSha256.equals(receipt.sha256, ignoreCase = true) &&
            receipt.bytesSent == totalBytes && receipt.totalBytes == totalBytes
        val next = when (receipt?.status.takeIf { matches }) {
            "pending_approval" -> DeliveryPhase.AWAITING_DECISION
            "completed" -> DeliveryPhase.SAVED
            "rejected" -> DeliveryPhase.DECLINED
            else -> DeliveryPhase.RECEIPT_UNAVAILABLE
        }
        return copy(phase = next, isCheckingReceipt = false)
    }

    internal fun stopChecking() =
        if (awaitsDecision) copy(phase = DeliveryPhase.UNKNOWN, isCheckingReceipt = false) else this

    internal fun matchesHistory(record: TransferRecord) =
        receiptId == record.transferId && sessionId == record.sessionId && peerId == record.peerId
}

internal fun TransferRecord.toOutgoingHistory(): OutgoingDelivery {
    val verified = transferId.isNotBlank() && sessionId.isNotBlank() && peerId.isNotBlank() &&
        sha256Verified && receiptSha256.matches(sha256) && totalBytes >= 0 && bytesSent == totalBytes
    val phase = when {
        status == "failed" -> DeliveryPhase.FAILED
        !verified -> DeliveryPhase.UNKNOWN
        status in setOf("completed", "saved", "approved") && recipientDecision == "saved" -> DeliveryPhase.SAVED
        status == "rejected" && recipientDecision != "saved" -> DeliveryPhase.DECLINED
        recipientDecision != null -> DeliveryPhase.UNKNOWN
        status in setOf("pending_approval", "completed", "delivered", "saved", "approved") -> DeliveryPhase.DELIVERED
        else -> DeliveryPhase.UNKNOWN
    }
    return OutgoingDelivery(
        attemptId = "history/${peerId.length}:$peerId/${sessionId.length}:$sessionId/$transferId",
        filename = filename, mimeType = mimeType, peerId = peerId, peerName = peerName,
        startedAt = startedAt, sessionId = sessionId, phase = phase, receiptId = transferId,
        bytesSent = bytesSent.takeIf { it > 0 || it == 0L && verified },
        totalBytes = totalBytes.takeIf { it > 0 || it == 0L && verified },
    )
}
