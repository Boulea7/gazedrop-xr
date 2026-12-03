package dev.gazedrop.xr.ui.theme

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp

/**
 * Spatial ergonomics & Cyberpunk 2077 Kiroshi / Trisolaran Sophon design tokens:
 * - >= 60dp spatial hit targets
 * - >= 16dp action spacing & >= 24dp destructive action separation
 * - Concentric Cloud Crystal geometry (24dp outer / 16dp inner / 28dp pill)
 */
object GazeDropTokens {
    val MinHitTarget = 56.dp
    val PrimaryHitTarget = 60.dp
    val SpacingSm = 10.dp
    val SpacingMd = 16.dp
    val DestructiveGap = 24.dp
    val OuterRadius = 24.dp
    val InnerRadius = 16.dp
    val PillRadius = 28.dp
    val ConsentZOffset = 40.dp

    val TitleSp = 21.sp
    val HeadingSp = 17.sp
    val BodySp = 16.sp
    val MetaSp = 14.sp
}

object GazeDropPalette {
    val WindowGlass = Color(0xC8070D18)
    val PanelGlass = Color(0xD90B1424)
    val CardGlass = Color(0xE6101C30)
    val CardSelected = Color(0xEB132742)
    val ConsentBackdrop = Color(0x88030812)
    val ConsentGlass = Color(0xF2091526)

    val KiroshiCyan = Color(0xFF00F0FF)
    val KiroshiCyanDim = Color(0x6600F0FF)
    val SophonAmber = Color(0xFFFFB300)
    val SophonAmberDim = Color(0x66FFB300)
    val SignalEmerald = Color(0xFF2EE59D)
    val AlertCrimson = Color(0xFFFF4D6D)
    val HoloViolet = Color(0xFF9D7BFF)

    val BorderSubtle = Color(0x3800F0FF)
    val BorderBright = Color(0xAA00F0FF)
    val BorderAmber = Color(0xB8FFB300)

    val TextPrimary = Color(0xFFF3F8FF)
    val TextSecondary = Color(0xFFA7C0D9)
    val TextMuted = Color(0xFF6F8AA6)
    val TextOnAccent = Color(0xFF06101D)

    fun parseHexOrDefault(hex: String?, fallback: Color = KiroshiCyan): Color {
        if (hex.isNullOrBlank()) return fallback
        val clean = hex.trim().removePrefix("#")
        return runCatching {
            when (clean.length) {
                6 -> Color((0xFF000000L or clean.toLong(16)).toInt())
                8 -> Color(clean.toLong(16).toInt())
                else -> fallback
            }
        }.getOrDefault(fallback)
    }
}
