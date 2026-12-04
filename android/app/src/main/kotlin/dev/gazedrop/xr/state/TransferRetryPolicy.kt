package dev.gazedrop.xr.state

import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.GazeDropUiState
import java.time.Instant

/**
 * T37/M3 — decides whether a failed file delivery can be retried from the current draft.
 *
 * Retry is available only when the failed attempt is a non-excerpt file transfer, the original
 * picked file is still present, and the selected peer still has a confirmed, unexpired pairing
 * matching the delivery's peer and session. Cancellation parks the delivery as
 * [dev.gazedrop.xr.model.DeliveryFailure.CANCELLED] and this rule flips `canRetry` so the HUD
 * retry action (and T38's stop-then-retry flow) is reachable.
 */
internal fun GazeDropUiState.withRetryAvailability(): GazeDropUiState {
    val delivery = currentOutgoing?.takeIf { !it.isExcerpt && it.phase == DeliveryPhase.FAILED } ?: return this
    val session = activeSessionForSelected
    val sessionCurrent = session != null && runCatching {
        Instant.parse(session.expiresAt).isAfter(Instant.now())
    }.getOrDefault(false)
    val retry = pickedFile != null && session != null && sessionCurrent &&
        selectedPeerId == delivery.peerId &&
        session.peerId == delivery.peerId && confirmedSessionId == session.sessionId
    return if (retry == delivery.canRetry) this else updateOutgoing(delivery.attemptId) { it.copy(canRetry = retry) }
}
