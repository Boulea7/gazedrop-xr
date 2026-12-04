package dev.gazedrop.xr.brand

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.w3c.dom.Element

/**
 * T06 guard: the Android launcher label is one canonical name in both the
 * default (English) and Simplified Chinese resources, and the manifest wires
 * the application label to that resource. The store-facing name in
 * android/vibelab.yaml is owned by the release partition; the cross-zone
 * alignment is recorded in docs/iterate/contracts/A-T06.md.
 *
 * When the T05 rename wave lands the user-chosen name, update
 * [CANONICAL_APP_NAME] together with the resource values and the store config.
 */
class AppNameContractTest {
    private val res = File("src/main/res")
    private val androidNamespace = "http://schemas.android.com/apk/res/android"

    private fun parseXml(file: File) = DocumentBuilderFactory.newInstance().apply {
        isNamespaceAware = true
    }.newDocumentBuilder().parse(file)

    private fun appName(file: File): String {
        val strings = parseXml(file).getElementsByTagName("string")
        for (i in 0 until strings.length) {
            val element = strings.item(i) as Element
            if (element.getAttribute("name") == "app_name") {
                return element.textContent.trim()
            }
        }
        throw AssertionError("app_name string resource missing in ${file.path}")
    }

    @Test
    fun launcherNameIsCanonicalAndIdenticalAcrossLocales() {
        val defaultName = appName(File(res, "values/strings.xml"))
        val chineseName = appName(File(res, "values-zh-rCN/strings.xml"))

        assertEquals(CANONICAL_APP_NAME, defaultName)
        assertEquals("Simplified Chinese app_name must not drift from the canonical label",
            CANONICAL_APP_NAME, chineseName)
        assertTrue("app_name must be non-blank", defaultName.isNotBlank())
        assertTrue("app_name must be a single display token",
            defaultName.none { it.isWhitespace() })
    }

    @Test
    fun manifestApplicationLabelReferencesAppNameResource() {
        val manifest = parseXml(File("src/main/AndroidManifest.xml"))
        val application = manifest.getElementsByTagName("application").item(0) as Element
        assertEquals("@string/app_name", application.getAttributeNS(androidNamespace, "label"))
    }

    private companion object {
        const val CANONICAL_APP_NAME = "GazeDrop"
    }
}
