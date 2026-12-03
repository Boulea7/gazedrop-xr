package dev.gazedrop.xr.ui

import androidx.compose.ui.semantics.SemanticsConfiguration
import androidx.compose.ui.semantics.SemanticsProperties
import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_NAMES
import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_PALETTE
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.PairingSymbols
import dev.gazedrop.xr.network.GazeDropJsonCodec
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class PairingCodeSemanticsTest {
    private val symbols = listOf("◇", "✦", "◇", "⟐")
    private val names = listOf("hollow_diamond", "star4", "hollow_diamond", "prism")
    private val raw = symbols.joinToString(" ")
    private val chinese = "配对码，从左到右，空心菱形、实心四角星、空心菱形、中心带点的菱形。"
    private val english = "Pairing code, left to right, hollow diamond, solid four-pointed star, hollow diamond, diamond with a central dot."

    @Test fun pairingRowProvidesOneOrderedLocalizedAccessibilityDescription() {
        for ((locale, expected) in listOf(AppLocale.ZH_CN to chinese, AppLocale.EN to english)) {
            val semantics = SemanticsConfiguration().apply(pairingCodeSemantics(raw, symbols, names, locale))
            assertEquals(listOf(expected), semantics[SemanticsProperties.ContentDescription])
        }
        assertEquals(raw, PairingSymbols.visible(raw, symbols))
        assertEquals(chinese, PairingSymbols.spoken("◇✦\uFE0F◇⟐", emptyList(), emptyList(), AppLocale.ZH_CN))
    }

    @Test fun allProtocolShapesHaveDistinctSpokenNamesInBothLanguages() {
        for (locale in AppLocale.values()) {
            val descriptions = SIGIL_PALETTE.mapIndexed { index, symbol ->
                PairingSymbols.spoken(symbol.repeat(4), List(4) { symbol }, List(4) { SIGIL_NAMES[index] }, locale)
            }
            assertEquals(16, descriptions.distinct().size)
        }
    }

    @Test fun recoveredInboxUsesNamesOrSymbolsAndRejectsInconsistentMetadata() {
        fun parse(fields: String) = GazeDropJsonCodec.parseInboxItem(
            GazeDropJsonCodec.json.parseToJsonElement("""{"id":"sample",$fields}""").jsonObject)
        val recovered = parse(""""sigil_symbols":["◇","✦","◇","⟐"],"sigil_names":["hollow_diamond","star4","hollow_diamond","prism"]""")
        assertEquals(raw, recovered.sigil)
        assertEquals(names, recovered.sigilNames)
        assertEquals(english, PairingSymbols.spoken(recovered.sigil, recovered.sigilSymbols, recovered.sigilNames, AppLocale.EN))
        val legacy = parse(""""sigil":"◇✦◇⟐"""")
        assertEquals(english, PairingSymbols.spoken(legacy.sigil, legacy.sigilSymbols, legacy.sigilNames, AppLocale.EN))
        val invalid = listOf(
            """"sigil":"◇ ✦ ◇ ⟐","sigil_names":["circle","star4","hollow_diamond","prism"]""",
            """"sigil":"◇ ✦ ◇ ⟐","sigil_names":["hollow_diamond","star4"]""",
            """"sigil":"◇ ✦ ◇ ⟐","sigil_symbols":["◇",{},"✦","◇","⟐"]""",
            """"sigil":"◇ ✦ ◇ ?"""",
        )
        for (fields in invalid) {
            val item = parse(fields)
            assertTrue(PairingSymbols.spoken(item.sigil, item.sigilSymbols, item.sigilNames, AppLocale.EN).contains("names unavailable"))
        }
        assertEquals("", parse(""""sigil_names":["hollow_diamond","star4","hollow_diamond","prism"]""").sigil)
    }
}
