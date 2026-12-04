package dev.gazedrop.xr.brand

import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.ui.BrandMark
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

/**
 * T47 guards for the locked native header brand mark: the `gd_brand_mark`
 * vector exists with the 32-grid inbox-slot geometry and the brand palette,
 * the [BrandMark] registry resolves the resource, and its standalone
 * description is localized in both languages while keeping the product name.
 * The launcher adaptive-icon resolution/pixels are locked by
 * [LauncherIconTest] and scripts/test_icon.py.
 */
class BrandMarkContractTest {
    private val res = File("src/main/res")
    private val androidNs = "http://schemas.android.com/apk/res/android"

    @Test
    fun headerMarkVectorIsLockedWellFormedAndUsesBrandPalette() {
        assertEquals("gd_brand_mark", BrandMark.RES_NAME)
        assertTrue("header mark resource id must resolve", BrandMark.headerRes != 0)

        val file = File(res, "drawable/${BrandMark.RES_NAME}.xml")
        assertTrue("${BrandMark.RES_NAME}.xml must exist", file.isFile)
        val doc = DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }
            .newDocumentBuilder().parse(file)
        val vector = doc.documentElement
        assertEquals("vector", vector.tagName)
        assertEquals("32", (vector as Element).getAttributeNS(androidNs, "viewportWidth"))
        assertEquals("32", vector.getAttributeNS(androidNs, "viewportHeight"))

        val paths = doc.getElementsByTagName("path")
        assertTrue("brand mark needs sheet/aperture/pocket/lip paths", paths.length >= 5)
        val fills = (0 until paths.length).map {
            (paths.item(it) as Element).getAttributeNS(androidNs, "fillColor").uppercase()
        }
        // Folded indigo sheet and pale-blue glass pocket from brand/gazedrop.svg.
        assertTrue("sheet brand blue missing: $fills", fills.contains("#254585"))
        assertTrue("pocket glass blue missing: $fills", fills.contains("#527B9F"))
    }

    @Test
    fun markDescriptionIsLocalizedAndKeepsProductName() {
        val zh = BrandMark.contentDescription(AppLocale.ZH_CN)
        val en = BrandMark.contentDescription(AppLocale.EN)
        assertTrue(zh, zh.contains("GazeDrop"))
        assertTrue(en, en.contains("GazeDrop"))
        assertNotEquals("Chinese and English descriptions must differ", zh, en)
    }
}
