package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.RadarPeerPlacement

/**
 * T15: per-row overflow menu actions for the nearby-device list. The persisted
 * loopback tunnel ("saved_tunnel") can be forgotten from its own row instead of
 * a floating full-width button; a verified local invitation offers "Remember
 * this connection" from the row as well as from the pairing panel.
 *
 * The broader trust-store / cross-restart pinning model is T14 (state/crypto
 * partition); this policy only wires the existing controller actions.
 */
internal enum class PeerRowAction { FORGET_CONNECTION, REMEMBER_CONNECTION }

internal fun peerRowActions(
    placement: RadarPeerPlacement,
    confirmedSessionId: String?,
): Set<PeerRowAction> = buildSet {
    when (placement.peer.source) {
        "saved_tunnel" -> add(PeerRowAction.FORGET_CONNECTION)
        "local_invitation" -> {
            val session = placement.session
            if (session != null && session.sessionId == confirmedSessionId && session.status == "locked") {
                add(PeerRowAction.REMEMBER_CONNECTION)
            }
        }
    }
}
