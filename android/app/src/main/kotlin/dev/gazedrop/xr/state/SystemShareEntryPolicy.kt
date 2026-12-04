package dev.gazedrop.xr.state

import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.PickedLocalFile

/**
 * T22 / ux10 / M1 — policy for entries into the send draft from a system share
 * (`ACTION_SEND`) or the in-app file picker.
 *
 * The HUD can already hold a ready consent-first draft: a picked file plus a selected peer
 * with a confirmed, unexpired pairing. An unusable entry — a non-file share, unsupported or
 * oversized text, a URI that cannot be read, or a cancelled picker — must only raise a notice.
 * It must never cancel the pairing or wipe the existing file/peer/pairing draft.
 *
 * Only a payload that was actually read replaces the draft:
 *  - a system share starts a fresh share revision ([GazeDropUiState.beginSystemShare]), so the
 *    recipient is re-confirmed through the four-symbol consent flow;
 *  - the in-app picker uses [GazeDropUiState.clearOutgoingFocus] and keeps the current recipient.
 */
internal object SystemShareEntryPolicy {
    /** Invalid share or cancelled pick: the state (file, peer, pairing) is preserved unchanged. */
    fun rejectedOrCancelled(state: GazeDropUiState): GazeDropUiState = state

    /** A readable file arrived through an ACTION_SEND system share intent. */
    fun acceptedSystemFile(state: GazeDropUiState, file: PickedLocalFile): GazeDropUiState =
        state.beginSystemShare().copy(
            pickedFile = file,
            composingExcerpt = false,
            bannerMessage = null,
            bannerIsError = false,
        )

    /** A readable file was chosen through the in-app picker; the confirmed recipient is kept. */
    fun acceptedPickedFile(state: GazeDropUiState, file: PickedLocalFile): GazeDropUiState =
        state.clearOutgoingFocus().copy(
            pickedFile = file,
            composingExcerpt = false,
            bannerMessage = null,
            bannerIsError = false,
        )
}
