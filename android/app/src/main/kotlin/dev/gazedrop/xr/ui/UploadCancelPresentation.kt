package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.OutgoingDelivery

/**
 * T38: visibility policy for the in-card stop (cancel) action on the outgoing
 * receipt card. The stop action exists while the transfer is in an active
 * phase — preparing (hashing/reading), streaming bytes, or post-flush
 * verification — because the B-zone T37 cancel handle aborts the live OkHttp
 * call and cancels the upload job at any of these points. Once the delivery is
 * awaiting a decision, settled or failed, the card's receipt/retry actions
 * own the state and a stop button would be meaningless.
 *
 * The click wiring calls `GazeDropController.cancelActiveTransfer()`
 * (state/GazeDropController.kt, B-zone T37 commit a3b91d7); cancellation parks
 * the delivery as FAILED with DeliveryFailure.CANCELLED and the T20 retry
 * action becomes available again when the picked file and verified session are
 * still intact (B-zone TransferRetryPolicy).
 */
internal fun receiptCancelAvailable(progress: OutgoingDelivery): Boolean =
    progress.phase == DeliveryPhase.PREPARING ||
        progress.phase == DeliveryPhase.TRANSFERRING ||
        progress.phase == DeliveryPhase.VERIFYING
