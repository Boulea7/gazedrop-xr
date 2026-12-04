package dev.gazedrop.xr.ui

import dev.gazedrop.xr.model.AppLocale
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

/**
 * T30 guards for the unified list/count presentation: the circular inbox badge
 * label caps at 99+ with exact localized semantics, excerpt rows toggle through
 * one open row, the chevron rotates with expansion, and the chevron vector
 * resource is present.
 */
class SavedExcerptListPresentationTest {

    @Test
    fun countBadgeLabelCapsAt99Plus() {
        assertEquals("", inboxCountBadgeLabel(0))
        assertEquals("1", inboxCountBadgeLabel(1))
        assertEquals("3", inboxCountBadgeLabel(3))
        assertEquals("99", inboxCountBadgeLabel(99))
        assertEquals("99+", inboxCountBadgeLabel(100))
        assertEquals("99+", inboxCountBadgeLabel(240))
    }

    @Test
    fun countDescriptionIsLocalizedAndHandlesSingularPlural() {
        val zhOne = inboxCountDescription(1, AppLocale.ZH_CN)
        val enOne = inboxCountDescription(1, AppLocale.EN)
        val enMany = inboxCountDescription(3, AppLocale.EN)
        assertTrue(zhOne, zhOne.contains("1") && zhOne.contains("请求"))
        assertEquals("1 pending incoming request", enOne)
        assertEquals("3 pending incoming requests", enMany)
        assertNotEquals(zhOne, enOne)
    }

    @Test
    fun excerptToggleKeepsAtMostOneOpenRow() {
        assertEquals("a", toggleSavedExcerptSelection(null, "a"))
        assertEquals(null, toggleSavedExcerptSelection("a", "a"))
        assertEquals("b", toggleSavedExcerptSelection("a", "b"))
        assertEquals("a", toggleSavedExcerptSelection("b", "a"))
    }

    @Test
    fun chevronRotationAndStateDescriptionFollowExpansion() {
        assertEquals(0f, savedExcerptChevronRotation(false), 0f)
        assertEquals(180f, savedExcerptChevronRotation(true), 0f)
        assertEquals(
            "已折叠摘录内容",
            savedExcerptExpandedStateDescription(false, AppLocale.ZH_CN),
        )
        assertEquals(
            "Excerpt content expanded",
            savedExcerptExpandedStateDescription(true, AppLocale.EN),
        )
    }

    @Test
    fun chevronVectorIsAValid24dpIcon() {
        val file = File("src/main/res/drawable/gd_chevron_down.xml")
        assertTrue(file.isFile)
        val doc = DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }
            .newDocumentBuilder().parse(file)
        val vector = doc.documentElement as Element
        assertEquals("24", vector.getAttributeNS("http://schemas.android.com/apk/res/android", "viewportWidth"))
        assertEquals(1, doc.getElementsByTagName("path").length)
    }
}
