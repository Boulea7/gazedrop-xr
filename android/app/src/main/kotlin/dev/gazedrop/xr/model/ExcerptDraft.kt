package dev.gazedrop.xr.model

import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.network.GazeDropJsonCodec
import java.time.Instant

internal const val EXCERPT_LIMIT = 4096

data class ExcerptPreview(val text: String, val redactions: Int)

data class ExcerptDraft(val text: String = "", val preview: ExcerptPreview? = null) {
    internal fun reviewed(): ExcerptDraft? {
        val (clean, changes) = GazeDropJsonCodec.previewExcerpt(text) ?: return null
        return ExcerptDraft(clean, ExcerptPreview(clean, changes))
    }
}

internal fun GazeDropUiState.withSharedExcerpt(value: String): GazeDropUiState? {
    if (isUploading) return null
    val reviewed = ExcerptDraft(value).reviewed() ?: return null
    return beginSystemShare().copy(composingExcerpt = true, excerptDraft = reviewed)
}

internal fun GazeDropUiState.excerptRecipient(preview: ExcerptPreview, peerId: String, sessionId: String, now: Instant): GazeSession? {
    if (!composingExcerpt || isUploading || currentOutgoing != null || excerptDraft.preview != preview ||
        selectedPeerId != peerId || selectedPeer?.peer?.peerId != peerId || confirmedSessionId != sessionId) return null
    val session = sessions[peerId] ?: return null
    if (session.peerId != peerId || session.sessionId != sessionId || session.status != "locked" ||
        session.sessionToken.isBlank() || !runCatching { Instant.parse(session.expiresAt).isAfter(now) }.getOrDefault(false)) return null
    val symbols = PairingSymbols.glyphs(PairingSymbols.visible(session.sigil, session.sigilSymbols))
    return session.takeIf { symbols.size == 4 && symbols.all(X25519CyberSigil.SIGIL_PALETTE::contains) &&
        (session.sigilSymbols.isEmpty() || session.sigilSymbols == symbols) && GazeDropJsonCodec.validateExcerpt(preview.text) }
}
