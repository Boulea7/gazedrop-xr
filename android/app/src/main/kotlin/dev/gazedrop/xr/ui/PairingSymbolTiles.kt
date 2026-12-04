package dev.gazedrop.xr.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.gazedrop.xr.R
import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_NAMES
import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_PALETTE

/**
 * T16: deterministic vector tiles for the four-symbol pairing code.
 *
 * The 16 entries are the wire contract: [id] and [glyph] mirror
 * [SIGIL_NAMES] / [SIGIL_PALETTE] (Go `handshake.SigilPalette`), and the
 * geometry plus the stable per-id [colorHex] mirror the Web T17 pool
 * (`web/src/PairingSymbols.tsx`). Shape is the primary recognition channel;
 * the color is a secondary channel so the five diamond-family symbols stay
 * distinguishable at 28-32dp without relying on system-font glyph fallback.
 *
 * Do not add, remove, reorder or rename entries here without a cross-layer
 * contract change (Go palette + Android tiles + Web tiles + protocol golden
 * vector).
 */
internal data class PairingSymbolTile(
    val id: String,
    val glyph: String,
    val colorHex: String,
    val drawableRes: Int,
    val resName: String,
)

internal object PairingSymbolTiles {
    val tiles: List<PairingSymbolTile> = listOf(
        tile("diamond", "◈", "#2F6DB3", R.drawable.gd_sigil_diamond),
        tile("hex", "⬡", "#0E8A86", R.drawable.gd_sigil_hex),
        tile("triangle", "△", "#9A6B14", R.drawable.gd_sigil_triangle),
        tile("command", "⌘", "#7350C2", R.drawable.gd_sigil_command),
        tile("hollow_diamond", "◇", "#C2542E", R.drawable.gd_sigil_hollow_diamond),
        tile("circle", "○", "#2E8B57", R.drawable.gd_sigil_circle),
        tile("target", "◎", "#C0392B", R.drawable.gd_sigil_target),
        tile("up_tri", "▲", "#1F6F8B", R.drawable.gd_sigil_up_tri),
        tile("down_tri", "▽", "#A05A2C", R.drawable.gd_sigil_down_tri),
        tile("solid_diamond", "◆", "#33414F", R.drawable.gd_sigil_solid_diamond),
        tile("dot", "●", "#D43F8D", R.drawable.gd_sigil_dot),
        tile("star4", "✦", "#D99A06", R.drawable.gd_sigil_star4),
        tile("sparkle", "✧", "#4F7FE0", R.drawable.gd_sigil_sparkle),
        tile("star5", "★", "#D35400", R.drawable.gd_sigil_star5),
        tile("lozenge", "❖", "#12967C", R.drawable.gd_sigil_lozenge),
        tile("prism", "⟐", "#6D4C41", R.drawable.gd_sigil_prism),
    )

    private fun tile(id: String, glyph: String, colorHex: String, drawableRes: Int) =
        PairingSymbolTile(id = id, glyph = glyph, colorHex = colorHex,
            drawableRes = drawableRes, resName = "gd_sigil_$id")

    val byId: Map<String, PairingSymbolTile> = tiles.associateBy { it.id }
    val byGlyph: Map<String, PairingSymbolTile> = tiles.associateBy { it.glyph }

    /**
     * Resolve the four code positions to tiles. Wire metadata carries the
     * stable ids ([names]); legacy/recovered payloads may only carry glyphs
     * ([symbols]), so glyph matching is the fallback. Repeated positions are
     * preserved (a code may contain the same symbol twice). Returns null when
     * any position cannot be mapped so the caller can fall back to the raw
     * glyph text.
     */
    fun resolve(names: List<String>, symbols: List<String>): List<PairingSymbolTile>? {
        if (names.size == CODE_LENGTH) {
            val named = names.map { byId[it] }
            if (named.all { it != null }) return named.map { requireNotNull(it) }
        }
        if (symbols.size == CODE_LENGTH) {
            val byGlyph = symbols.map { normalizeGlyph(it)?.let(byGlyph::get) }
            if (byGlyph.all { it != null }) return byGlyph.map { requireNotNull(it) }
        }
        return null
    }

    /** Strip whitespace and variation selectors so "◇️" matches "◇". */
    private fun normalizeGlyph(value: String): String? {
        val cleaned = value.filterNot { it.isWhitespace() || it == '︎' || it == '️' }
        return cleaned.takeIf { it.isNotEmpty() }
    }

    const val CODE_LENGTH = 4
}

/** Renders the four deterministic vector tiles at the locked 28-32dp size. */
@Composable
internal fun PairingSymbolTileRow(
    tiles: List<PairingSymbolTile>,
    modifier: Modifier = Modifier,
    tileSize: Dp = 30.dp,
) {
    Row(
        modifier = modifier,
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        tiles.forEach { tile ->
            Image(
                painter = painterResource(tile.drawableRes),
                contentDescription = null,
                modifier = Modifier.size(tileSize),
            )
        }
    }
}
