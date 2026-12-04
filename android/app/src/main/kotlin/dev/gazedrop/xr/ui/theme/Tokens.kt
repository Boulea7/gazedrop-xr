package dev.gazedrop.xr.ui.theme

import androidx.compose.ui.graphics.Color

/**
 * T24: single source of design tokens for the native GazeDrop client.
 *
 * The semantic names and hex values mirror the Web T25 token contract
 * (`web/src/designTokens.ts` and `docs/iterate/contracts/D-T25.md` in the D
 * worktree), so the PICO HUD and the React companion share one palette and
 * one WCAG contrast rule. Compose [Color] values are derived from the hex
 * constants; the hex strings stay plain Kotlin so the contrast policy can be
 * unit-tested on the JVM without Android graphics.
 *
 * Naming follows the Web `--gd-*` tokens where the meaning is identical.
 * Android-only glass/brush tokens stay in [GazeDropPalette] and are built from
 * the color constants here.
 */
internal object GazeColorTokens {
    // Text
    const val InkHex = "#202329"
    const val SecondaryHex = "#515A65"
    const val MutedHex = "#616B77"

    // Surfaces and lines
    const val WhiteHex = "#FFFFFF"
    const val PaperHex = "#FFFFFF"
    const val InsetHex = "#F1F3F5"
    const val SurfaceHex = "#F6F7F8"
    const val SurfaceAltHex = "#ECEEF0"
    const val SelectedHex = "#E5EDF7"
    const val LineHex = "#DDE1E5"
    const val FocusHex = "#2F66B8"

    // Brand blue and the deep-blue primary CTA direction (white label on top).
    const val AccentHex = "#205B89"
    const val PrimaryDeepStartHex = "#3C627C"
    const val PrimaryDeepMidHex = "#21435D"
    const val PrimaryDeepEndHex = "#15374F"

    // Status colors, aligned with the Web T25 status tokens.
    const val SuccessInkHex = "#357465"
    const val SuccessDeepHex = "#2F6757"
    const val WaitingInkHex = "#8A5A12"
    const val DangerInkHex = "#843A2E"
    const val DangerHex = "#913C32"
    const val DangerBgHex = "#FAF0EE"

    // Count badge (T30) and progress meter (T18/T29).
    const val CountInkHex = "#FFFFFF"
    const val CountBgHex = "#313943"
    const val MeterTrackHex = "#DCE5EB"
    const val ProgressStartHex = "#638BA5"
    const val ProgressEndHex = "#205B89"

    val Ink: Color = Color(argbInt(InkHex))
    val Secondary: Color = Color(argbInt(SecondaryHex))
    val Muted: Color = Color(argbInt(MutedHex))
    val White: Color = Color(argbInt(WhiteHex))
    val Paper: Color = Color(argbInt(PaperHex))
    val Inset: Color = Color(argbInt(InsetHex))
    val Surface: Color = Color(argbInt(SurfaceHex))
    val SurfaceAlt: Color = Color(argbInt(SurfaceAltHex))
    val Selected: Color = Color(argbInt(SelectedHex))
    val Line: Color = Color(argbInt(LineHex))
    val Focus: Color = Color(argbInt(FocusHex))
    val Accent: Color = Color(argbInt(AccentHex))
    val PrimaryDeepStart: Color = Color(argbInt(PrimaryDeepStartHex))
    val PrimaryDeepMid: Color = Color(argbInt(PrimaryDeepMidHex))
    val PrimaryDeepEnd: Color = Color(argbInt(PrimaryDeepEndHex))
    val SuccessInk: Color = Color(argbInt(SuccessInkHex))
    val SuccessDeep: Color = Color(argbInt(SuccessDeepHex))
    val WaitingInk: Color = Color(argbInt(WaitingInkHex))
    val DangerInk: Color = Color(argbInt(DangerInkHex))
    val Danger: Color = Color(argbInt(DangerHex))
    val DangerBg: Color = Color(argbInt(DangerBgHex))
    val CountInk: Color = Color(argbInt(CountInkHex))
    val CountBg: Color = Color(argbInt(CountBgHex))
    val MeterTrack: Color = Color(argbInt(MeterTrackHex))
    val ProgressStart: Color = Color(argbInt(ProgressStartHex))
    val ProgressEnd: Color = Color(argbInt(ProgressEndHex))

    /** `#RRGGBB` token -> the ARGB int consumed by [Color] (opaque alpha). */
    private fun argbInt(hex: String): Int =
        ("FF" + hex.removePrefix("#")).toLong(radix = 16).toInt()
}

/** WCAG 2.1 relative luminance for a `#RRGGBB` token color (sRGB). */
internal fun relativeLuminanceHex(hex: String): Double {
    val normalized = hex.removePrefix("#")
    require(normalized.length == 6) { "Expected #RRGGBB, got $hex" }
    fun channel(offset: Int): Double {
        val value = normalized.substring(offset, offset + 2).toInt(16) / 255.0
        return if (value <= 0.03928) value / 12.92 else Math.pow((value + 0.055) / 1.055, 2.4)
    }
    return 0.2126 * channel(0) + 0.7152 * channel(2) + 0.0722 * channel(4)
}

/** WCAG 2.1 contrast ratio between two `#RRGGBB` colors, in `1.0..21.0`. */
internal fun contrastRatioHex(fgHex: String, bgHex: String): Double {
    val lighter = maxOf(relativeLuminanceHex(fgHex), relativeLuminanceHex(bgHex))
    val darker = minOf(relativeLuminanceHex(fgHex), relativeLuminanceHex(bgHex))
    return (lighter + 0.05) / (darker + 0.05)
}

/** A text/icon pair that must satisfy the WCAG AA normal-text floor. */
internal data class TextContrastPair(
    val name: String,
    val fgHex: String,
    val bgHex: String,
    val minRatio: Double = WCAG_AA_NORMAL_TEXT,
)

internal const val WCAG_AA_NORMAL_TEXT = 4.5

/**
 * Every foreground/background pair used for readable text or meaningful
 * status/count labels in the native HUD. The matching Web list lives in
 * `web/src/designTokens.ts`; keep the two lists semantically aligned.
 */
internal val textContrastPairs: List<TextContrastPair> = listOf(
    TextContrastPair("primary ink text on paper", GazeColorTokens.InkHex, GazeColorTokens.PaperHex),
    TextContrastPair("secondary text on paper", GazeColorTokens.SecondaryHex, GazeColorTokens.PaperHex),
    TextContrastPair("muted text on paper", GazeColorTokens.MutedHex, GazeColorTokens.PaperHex),
    TextContrastPair("white label on primary CTA light gradient stop", GazeColorTokens.WhiteHex, GazeColorTokens.PrimaryDeepStartHex),
    TextContrastPair("white label on primary CTA mid gradient stop", GazeColorTokens.WhiteHex, GazeColorTokens.PrimaryDeepMidHex),
    TextContrastPair("white label on primary CTA deep gradient stop", GazeColorTokens.WhiteHex, GazeColorTokens.PrimaryDeepEndHex),
    TextContrastPair("white label on accent blue", GazeColorTokens.WhiteHex, GazeColorTokens.AccentHex),
    TextContrastPair("success status label on paper", GazeColorTokens.SuccessInkHex, GazeColorTokens.PaperHex),
    TextContrastPair("deep success label on paper", GazeColorTokens.SuccessDeepHex, GazeColorTokens.PaperHex),
    TextContrastPair("waiting status label on paper", GazeColorTokens.WaitingInkHex, GazeColorTokens.PaperHex),
    TextContrastPair("danger status label on paper", GazeColorTokens.DangerInkHex, GazeColorTokens.PaperHex),
    TextContrastPair("error banner text on paper", GazeColorTokens.DangerHex, GazeColorTokens.PaperHex),
    TextContrastPair("danger text on danger surface", GazeColorTokens.DangerInkHex, GazeColorTokens.DangerBgHex),
    TextContrastPair("count numeral on count badge", GazeColorTokens.CountInkHex, GazeColorTokens.CountBgHex),
)
