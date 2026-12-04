package dev.gazedrop.xr.ui.theme

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * T24 guards: the native design tokens are a single source and every
 * foreground/background pair used for text or meaningful labels meets WCAG AA
 * (>= 4.5:1 for normal text). The token hex values are aligned by name with
 * the Web T25 `designTokens.ts` contract (docs/iterate/contracts/D-T25.md).
 */
class ThemeTokenContrastTest {

    @Test
    fun contrastMathMatchesKnownVectors() {
        assertEquals(21.0, contrastRatioHex("#000000", "#FFFFFF"), 0.05)
        assertEquals(1.0, contrastRatioHex("#FFFFFF", "#FFFFFF"), 0.001)
        // The deprecated weak secondary gray from the UX review (~3.4:1 on white)
        // must stay below the AA floor so nobody reintroduces it as a text token.
        assertTrue(contrastRatioHex("#858D96", "#FFFFFF") < WCAG_AA_NORMAL_TEXT)
    }

    @Test
    fun everyDeclaredTextPairMeetsAa() {
        val failures = textContrastPairs.filter { pair ->
            contrastRatioHex(pair.fgHex, pair.bgHex) < pair.minRatio
        }
        assertTrue(
            "Token pairs below WCAG AA: " + failures.joinToString {
                "${it.name} ${it.fgHex} on ${it.bgHex} = " +
                    "%.2f".format(contrastRatioHex(it.fgHex, it.bgHex))
            },
            failures.isEmpty(),
        )
    }

    @Test
    fun coreTextTokensAreDistinctAndAlignedWithWebContract() {
        // Lock the D-T25 cross-platform values so a future native-only drift
        // fails this test and forces an explicit contract update.
        assertEquals("#202329", GazeColorTokens.InkHex)
        assertEquals("#515A65", GazeColorTokens.SecondaryHex)
        assertEquals("#616B77", GazeColorTokens.MutedHex)
        assertEquals("#DDE1E5", GazeColorTokens.LineHex)
        assertEquals("#2F66B8", GazeColorTokens.FocusHex)
        assertEquals("#8A5A12", GazeColorTokens.WaitingInkHex)
        assertEquals("#357465", GazeColorTokens.SuccessInkHex)
        assertEquals("#843A2E", GazeColorTokens.DangerInkHex)
        assertEquals("#313943", GazeColorTokens.CountBgHex)
        assertEquals("#FFFFFF", GazeColorTokens.CountInkHex)
        // The palette aliases expose the same Compose colors as the tokens.
        assertEquals(GazeColorTokens.Ink, GazeDropPalette.Ink)
        assertEquals(GazeColorTokens.Secondary, GazeDropPalette.Secondary)
        assertEquals(GazeColorTokens.CountBg, GazeDropPalette.CountBg)
    }

    @Test
    fun primaryCtaKeepsDeepBlueWithWhiteLabelContrast() {
        // T24 acceptance: the primary CTA is the deep-blue direction with a
        // white label; even the lightest gradient stop must pass AA for white.
        for (stop in listOf(
            GazeColorTokens.PrimaryDeepStartHex,
            GazeColorTokens.PrimaryDeepMidHex,
            GazeColorTokens.PrimaryDeepEndHex,
            GazeColorTokens.AccentHex,
        )) {
            assertTrue(
                "White on $stop must meet AA, got %.2f".format(contrastRatioHex("#FFFFFF", stop)),
                contrastRatioHex("#FFFFFF", stop) >= WCAG_AA_NORMAL_TEXT,
            )
        }
    }
}
