package dev.gazedrop.xr.model

private val receiptSha256 = Regex("[a-fA-F0-9]{64}")

enum class DeliveryPhase {
    PREPARING, TRANSFERRING, VERIFYING, AWAITING_DECISION, RECEIPT_UNAVAILABLE,
    DELIVERED, SAVED, DECLINED, FAILED, UNKNOWN,
}

enum class DeliveryFailure { FILE_UNREADABLE, FILE_TOO_LARGE, PAIRING_EXPIRED, DELIVERY_UNCONFIRMED, EXCERPT_UNSUPPORTED, CANCELLED }

enum class ReceiptEnd { PAIRING_EXPIRED, RECEIVER_CLOSED }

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
    val isExcerpt: Boolean = false,
    internal val sessionId: String = "",
    internal val verifiedSha256: String? = null,
    val receiptEnd: ReceiptEnd? = null,
    internal val acknowledgedExcerptId: String? = null,
) {
    val deliveryAcknowledged: Boolean
        get() = !receiptId.isNullOrBlank() && sessionId.isNotBlank() && peerId.isNotBlank() &&
            if (isExcerpt) !acknowledgedExcerptId.isNullOrBlank()
            else verifiedSha256 != null && receiptSha256.matches(verifiedSha256) &&
                totalBytes != null && totalBytes >= 0 && bytesSent == totalBytes

    val isUploading: Boolean
        get() = phase == DeliveryPhase.PREPARING || phase == DeliveryPhase.TRANSFERRING || phase == DeliveryPhase.VERIFYING

    /**
     * T37/M3: a user-initiated cancel parks an in-flight transfer in an explicit failed state
     * that the retry availability rule can turn into a retryable draft. Already-decided phases
     * are left untouched (cancelling the upload job never reaches them).
     */
    internal fun cancelledByUser(): OutgoingDelivery =
        if (isUploading) {
            copy(phase = DeliveryPhase.FAILED, speedBytesPerSecond = null, failure = DeliveryFailure.CANCELLED)
        } else this

    internal val awaitsDecision: Boolean
        get() = phase == DeliveryPhase.AWAITING_DECISION || phase == DeliveryPhase.RECEIPT_UNAVAILABLE

    val canCheckReceipt: Boolean
        get() = awaitsDecision && deliveryAcknowledged && !isCheckingReceipt

    internal fun afterUpload(receipt: TransferRecord): OutgoingDelivery {
        // The wire has compared the digest and actual stream size. A legacy POST may omit the session in its completed reply.
        require(receipt.transferId.isNotBlank() && receipt.sha256Verified && receiptSha256.matches(receipt.sha256) &&
            receipt.bytesSent >= 0 && receipt.bytesSent == receipt.totalBytes &&
            (totalBytes == null || totalBytes == receipt.totalBytes) &&
            (receipt.sessionId == sessionId || receipt.sessionId.isEmpty() && receipt.status == "completed") &&
            receipt.status in setOf("pending_approval", "completed"))
        return copy(
            phase = if (receipt.status == "pending_approval") DeliveryPhase.AWAITING_DECISION else DeliveryPhase.DELIVERED,
            bytesSent = receipt.bytesSent, totalBytes = receipt.totalBytes, speedBytesPerSecond = null,
            receiptId = receipt.transferId, verifiedSha256 = receipt.sha256,
        )
    }

    internal fun afterReceipt(receipt: TransferRecord?): OutgoingDelivery {
        if (!awaitsDecision) return this
        if (!deliveryAcknowledged) return copy(phase = DeliveryPhase.UNKNOWN, isCheckingReceipt = false)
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

    internal fun stopChecking(reason: ReceiptEnd): OutgoingDelivery {
        if (!awaitsDecision) return this
        return if (deliveryAcknowledged) copy(phase = DeliveryPhase.DELIVERED, receiptEnd = reason, isCheckingReceipt = false)
        else copy(phase = DeliveryPhase.UNKNOWN, isCheckingReceipt = false)
    }

    internal fun finishReceiptCheck(pairingCurrent: Boolean, receiverClosed: Boolean,
                                    applyReceipt: ((OutgoingDelivery) -> OutgoingDelivery)?): OutgoingDelivery = when {
        !awaitsDecision -> this
        !pairingCurrent -> stopChecking(ReceiptEnd.PAIRING_EXPIRED)
        receiverClosed -> stopChecking(ReceiptEnd.RECEIVER_CLOSED)
        applyReceipt != null -> applyReceipt(this)
        else -> copy(phase = DeliveryPhase.RECEIPT_UNAVAILABLE, isCheckingReceipt = false)
    }

    internal fun afterExcerptUpload(item: InboxItem, capsuleId: String) = when {
        item.id.isNotBlank() && item.status == "pending_approval" && item.kind == "text_excerpt" &&
            item.sessionId == sessionId && item.capsuleId == capsuleId ->
            copy(phase = DeliveryPhase.AWAITING_DECISION, receiptId = item.id, acknowledgedExcerptId = capsuleId)
        item.kind == "capsule" && item.status == "delivered" && item.id.isNotBlank() ->
            copy(phase = DeliveryPhase.DELIVERED, receiptId = item.id, acknowledgedExcerptId = capsuleId)
        else -> copy(phase = DeliveryPhase.FAILED, failure = DeliveryFailure.DELIVERY_UNCONFIRMED)
    }

    internal fun afterExcerptReceipt(item: InboxItem?, capsuleId: String): OutgoingDelivery {
        if (!isExcerpt || !awaitsDecision) return this
        if (!deliveryAcknowledged) return copy(phase = DeliveryPhase.UNKNOWN, isCheckingReceipt = false)
        val matches = item != null && item.id == receiptId && item.sessionId == sessionId && item.capsuleId == capsuleId && capsuleId == acknowledgedExcerptId
            && item.kind == "text_excerpt"
        val next = when (item?.status.takeIf { matches }) {
            "pending_approval" -> DeliveryPhase.AWAITING_DECISION
            "saved" -> DeliveryPhase.SAVED
            "rejected" -> DeliveryPhase.DECLINED
            else -> DeliveryPhase.RECEIPT_UNAVAILABLE
        }
        return copy(phase = next, isCheckingReceipt = false)
    }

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
    val end = if (phase == DeliveryPhase.DELIVERED && status == "pending_approval") when (receiptCheck) {
        "access_ended" -> ReceiptEnd.RECEIVER_CLOSED
        "pairing_expired" -> ReceiptEnd.PAIRING_EXPIRED
        else -> null
    } else null
    return OutgoingDelivery(
        attemptId = "history/${peerId.length}:$peerId/${sessionId.length}:$sessionId/$transferId",
        filename = filename, mimeType = mimeType, peerId = peerId, peerName = peerName,
        startedAt = startedAt, sessionId = sessionId, phase = phase, receiptId = transferId,
        receiptEnd = end,
        verifiedSha256 = sha256.takeIf { verified && phase !in setOf(DeliveryPhase.UNKNOWN, DeliveryPhase.FAILED) },
        bytesSent = bytesSent.takeIf { it > 0 || it == 0L && verified },
        totalBytes = totalBytes.takeIf { it > 0 || it == 0L && verified },
    )
}
