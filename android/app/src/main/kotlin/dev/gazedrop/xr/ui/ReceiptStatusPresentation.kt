package dev.gazedrop.xr.ui

import androidx.compose.ui.graphics.Color
import dev.gazedrop.xr.R
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors

/**
 * T18: phase-aware status presentation for the outgoing receipt card.
 *
 * The old card reused one green "verified delivery" check row for every
 * acknowledged state, so a waiting decision (or even a decline) looked like
 * a completed transfer, and the byte meter could read as a full track on
 * non-transfer states. These pure policies decide the icon, tone and meter
 * kind; the Composable only renders the result.
 */
internal enum class ReceiptStatusTone { ACTIVE, SUCCESS, WAITING, DANGER, UNKNOWN }

internal fun receiptStatusTone(phase: DeliveryPhase): ReceiptStatusTone = when (phase) {
    DeliveryPhase.SAVED -> ReceiptStatusTone.SUCCESS
    DeliveryPhase.DECLINED, DeliveryPhase.FAILED -> ReceiptStatusTone.DANGER
    DeliveryPhase.AWAITING_DECISION, DeliveryPhase.RECEIPT_UNAVAILABLE -> ReceiptStatusTone.WAITING
    DeliveryPhase.UNKNOWN, DeliveryPhase.DELIVERED -> ReceiptStatusTone.UNKNOWN
    DeliveryPhase.PREPARING, DeliveryPhase.TRANSFERRING, DeliveryPhase.VERIFYING -> ReceiptStatusTone.ACTIVE
}

internal fun ReceiptStatusTone.color(): Color = when (this) {
    ReceiptStatusTone.ACTIVE -> Colors.Accent
    ReceiptStatusTone.SUCCESS -> Colors.Success
    ReceiptStatusTone.WAITING -> Colors.Waiting
    ReceiptStatusTone.DANGER -> Colors.Error
    // Uncertain states use the same amber as waiting rather than the neutral
    // ink, so "unknown" never reads as a settled success.
    ReceiptStatusTone.UNKNOWN -> Colors.Waiting
}

/** Symbol kind for the status icon; [NONE] keeps the title row icon-free. */
internal enum class ReceiptStatusIconKind { NONE, CHECK_CIRCLE, CROSS, CLOCK, HELP_CIRCLE }

internal fun receiptStatusIconKind(phase: DeliveryPhase): ReceiptStatusIconKind = when (phase) {
    DeliveryPhase.SAVED -> ReceiptStatusIconKind.CHECK_CIRCLE
    DeliveryPhase.DECLINED, DeliveryPhase.FAILED -> ReceiptStatusIconKind.CROSS
    DeliveryPhase.AWAITING_DECISION, DeliveryPhase.RECEIPT_UNAVAILABLE -> ReceiptStatusIconKind.CLOCK
    DeliveryPhase.UNKNOWN, DeliveryPhase.DELIVERED -> ReceiptStatusIconKind.HELP_CIRCLE
    DeliveryPhase.PREPARING, DeliveryPhase.TRANSFERRING, DeliveryPhase.VERIFYING -> ReceiptStatusIconKind.NONE
}

internal fun receiptStatusIconRes(kind: ReceiptStatusIconKind): Int = when (kind) {
    ReceiptStatusIconKind.NONE -> 0
    ReceiptStatusIconKind.CHECK_CIRCLE -> R.drawable.gd_check_circle
    ReceiptStatusIconKind.CROSS -> R.drawable.gd_x
    ReceiptStatusIconKind.CLOCK -> R.drawable.gd_clock
    ReceiptStatusIconKind.HELP_CIRCLE -> R.drawable.gd_help_circle
}

internal enum class ReceiptMeterKind { HIDDEN, DETERMINATE }

/**
 * Meter policy for the receipt card. A filled byte track is only shown while
 * bytes are actually streaming ([DeliveryPhase.TRANSFERRING]). Waiting for the
 * recipient's decision, receipt-unavailable, delivered/unknown, saved,
 * declined and failed cards render no progress track at all — in particular a
 * waiting card whose bytes happen to equal the total must never show a 100%
 * filled bar. PREPARING/VERIFYING indeterminate motion is owned by T29.
 */
internal data class ReceiptMeterPolicy(
    val kind: ReceiptMeterKind,
    val fraction: Float = 0f,
)

internal fun receiptMeterPolicy(progress: OutgoingDelivery): ReceiptMeterPolicy {
    if (progress.phase != DeliveryPhase.TRANSFERRING) return ReceiptMeterPolicy(ReceiptMeterKind.HIDDEN)
    val bytes = progress.bytesSent
    val total = progress.totalBytes
    if (bytes == null || bytes < 0L || total == null || total <= 0L) {
        return ReceiptMeterPolicy(ReceiptMeterKind.HIDDEN)
    }
    val fraction = (bytes.toDouble() / total).coerceIn(0.0, 1.0).toFloat()
    return ReceiptMeterPolicy(ReceiptMeterKind.DETERMINATE, fraction)
}
