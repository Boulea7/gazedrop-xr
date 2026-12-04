package dev.gazedrop.xr.ui

import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_NAMES
import dev.gazedrop.xr.crypto.X25519CyberSigil.SIGIL_PALETTE
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

/**
 * T16 guards for the native pairing-symbol vector tiles:
 *  - the 16 tile ids/glyphs are exactly the wire palette (Go SigilPalette /
 *    [SIGIL_PALETTE]) and the per-id colors match the Web T17 pool golden
 *    values (docs/iterate/contracts/A-T16.md);
 *  - ids, glyphs and colors are pairwise unique;
 *  - every tile ships a valid 32x32 VectorDrawable whose painted colors match
 *    the registry and whose geometry signature is unique (the five diamond
 *    family members keep distinct structural markers instead of near-duplicate
 *    glyphs relying on system fonts);
 *  - [PairingSymbolTiles.resolve] prefers wire names, falls back to glyphs and
 *    preserves repeated positions.
 */
class PairingSymbolTilesTest {

    private val res = File("src/main/res/drawable")
    private val androidNs = "http://schemas.android.com/apk/res/android"

    // Golden per-id colors from web/src/PairingSymbols.tsx (T17).
    private val webColors = mapOf(
        "diamond" to "#2F6DB3",
        "hex" to "#0E8A86",
        "triangle" to "#9A6B14",
        "command" to "#7350C2",
        "hollow_diamond" to "#C2542E",
        "circle" to "#2E8B57",
        "target" to "#C0392B",
        "up_tri" to "#1F6F8B",
        "down_tri" to "#A05A2C",
        "solid_diamond" to "#33414F",
        "dot" to "#D43F8D",
        "star4" to "#D99A06",
        "sparkle" to "#4F7FE0",
        "star5" to "#D35400",
        "lozenge" to "#12967C",
        "prism" to "#6D4C41",
    )

    private fun parseVector(name: String): Element {
        val file = File(res, "$name.xml")
        assertTrue("vector $name must exist at ${file.path}", file.isFile)
        return DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }
            .newDocumentBuilder().parse(file).documentElement
    }

    private fun Element.androidAttr(name: String): String? = getAttributeNS(androidNs, name)

    @Test
    fun tileRegistryMirrorsWirePaletteAndWebColorContract() {
        val tiles = PairingSymbolTiles.tiles
        assertEquals(16, tiles.size)
        assertEquals(SIGIL_NAMES, tiles.map { it.id })
        assertEquals(SIGIL_PALETTE, tiles.map { it.glyph })
        assertEquals(webColors.keys.toList(), tiles.map { it.id })
        for (tile in tiles) {
            assertEquals(webColors[tile.id], tile.colorHex.uppercase())
            assertTrue("${tile.id} drawable res must be resolved", tile.drawableRes != 0)
            assertEquals("gd_sigil_${tile.id}", tile.resName)
        }
        assertEquals(16, tiles.map { it.id }.toSet().size)
        assertEquals(16, tiles.map { it.glyph }.toSet().size)
        assertEquals(16, tiles.map { it.colorHex }.toSet().size)
    }

    @Test
    fun everyVectorIsValidAndPaintsOnlyItsContractColor() {
        for (tile in PairingSymbolTiles.tiles) {
            val vector = parseVector(tile.resName)
            assertEquals("vector", vector.tagName)
            assertEquals("32", vector.androidAttr("viewportWidth"))
            assertEquals("32", vector.androidAttr("viewportHeight"))
            val paths = vector.getElementsByTagName("path")
            assertTrue("${tile.resName} needs at least one path", paths.length >= 1)
            for (i in 0 until paths.length) {
                val path = paths.item(i) as Element
                for (attr in listOf("fillColor", "strokeColor")) {
                    val value = path.androidAttr(attr)?.takeIf { it.isNotBlank() } ?: continue
                    if (value.startsWith("@")) continue // transparent / theme reference
                    assertEquals(
                        "${tile.resName} $attr must use the contract color",
                        tile.colorHex.uppercase(), value.uppercase(),
                    )
                }
            }
        }
    }

    @Test
    fun geometrySignaturesAreAllDistinct() {
        val signatures = PairingSymbolTiles.tiles.map { tile ->
            val vector = parseVector(tile.resName)
            val parts = mutableListOf<String>()
            val paths = vector.getElementsByTagName("path")
            for (i in 0 until paths.length) {
                val path = paths.item(i) as Element
                val data = path.androidAttr("pathData")!!.replace(Regex("\\s+"), " ").trim()
                parts += data + "|fill=" + path.androidAttr("fillColor") +
                    "|stroke=" + path.androidAttr("strokeColor") +
                    "|w=" + path.androidAttr("strokeWidth")
            }
            tile.id to parts.joinToString(";;")
        }
        assertEquals(16, signatures.map { it.second }.toSet().size)
    }

    @Test
    fun diamondFamilyKeepsDistinctStructuralMarkers() {
        // The pool historically had five near-identical diamonds. The vector
        // tiles differentiate them by structure (inner mark / fill / cross /
        // dot), not just by a system font glyph.
        fun pathCount(id: String) = parseVector("gd_sigil_$id").getElementsByTagName("path").length
        assertEquals(2, pathCount("diamond"))          // outer diamond + inner diamond
        assertEquals(1, pathCount("hollow_diamond"))  // single hollow outline
        assertEquals(1, pathCount("solid_diamond"))   // single filled diamond
        assertEquals(3, pathCount("lozenge"))          // outline + two cross lines
        assertEquals(2, pathCount("prism"))            // outline + central dot

        val solid = parseVector("gd_sigil_solid_diamond")
            .getElementsByTagName("path").item(0) as Element
        assertEquals("#33414F", solid.androidAttr("fillColor")?.uppercase())
        val hollow = parseVector("gd_sigil_hollow_diamond")
            .getElementsByTagName("path").item(0) as Element
        assertEquals("@android:color/transparent", hollow.androidAttr("fillColor"))
    }

    @Test
    fun resolveUsesNamesThenGlyphsAndPreservesRepeats() {
        // A pairing code is exactly four positions drawn from the 16-entry pool.
        val fourNames = SIGIL_NAMES.take(4)
        val fourGlyphs = SIGIL_PALETTE.take(4)
        val byNames = PairingSymbolTiles.resolve(fourNames, emptyList())
        assertNotNull(byNames)
        assertEquals(fourNames, byNames!!.map { it.id })

        val byGlyphs = PairingSymbolTiles.resolve(emptyList(), fourGlyphs)
        assertNotNull(byGlyphs)
        assertEquals(fourNames, byGlyphs!!.map { it.id })

        // Repeated positions are valid pairing codes.
        val repeated = PairingSymbolTiles.resolve(
            listOf("hollow_diamond", "star4", "hollow_diamond", "prism"),
            listOf("◇", "✦", "◇", "⟐"),
        )
        assertEquals(
            listOf("hollow_diamond", "star4", "hollow_diamond", "prism"),
            repeated!!.map { it.id },
        )

        // Variation selectors on legacy glyphs still map.
        val legacy = PairingSymbolTiles.resolve(
            emptyList(), listOf("◇️", "✦", "◇", "⟐"),
        )
        assertEquals(listOf("hollow_diamond", "star4", "hollow_diamond", "prism"),
            legacy!!.map { it.id })

        // Unknown metadata falls back to null so the UI renders raw glyph text.
        assertNull(PairingSymbolTiles.resolve(listOf("nope", "star4", "hollow_diamond", "prism"), emptyList()))
        assertNull(PairingSymbolTiles.resolve(emptyList(), listOf("?", "✦", "◇", "⟐")))
        assertNull(PairingSymbolTiles.resolve(listOf("only", "two"), emptyList()))
    }
}
