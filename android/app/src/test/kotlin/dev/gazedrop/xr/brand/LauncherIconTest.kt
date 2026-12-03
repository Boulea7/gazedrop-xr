package dev.gazedrop.xr.brand

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.assertEquals
import org.junit.Test
import org.w3c.dom.Element

class LauncherIconTest {
    private val res = File("src/main/res")
    private val android = "http://schemas.android.com/apk/res/android"

    private fun xml(file: File) = DocumentBuilderFactory.newInstance().apply {
        isNamespaceAware = true
    }.newDocumentBuilder().parse(file)

    @Test fun launchersResolveToTheSameSpatialIdentity() {
        val manifest = xml(File("src/main/AndroidManifest.xml"))
        val app = manifest.getElementsByTagName("application").item(0) as Element
        for (attribute in listOf("icon", "roundIcon")) {
            assertEquals("@mipmap/ic_spatial_launcher", app.getAttributeNS(android, attribute))
        }
        val meta = app.getElementsByTagName("meta-data")
        val refs = (0 until meta.length).map { meta.item(it) as Element }.associate {
            it.getAttributeNS(android, "name") to it.getAttributeNS(android, "resource")
        }
        val arrays = xml(res.resolve("values/drawables_3d.xml")).getElementsByTagName("array")
        val values = (0 until arrays.length).map { arrays.item(it) as Element }.associate { entry ->
            val list = entry.getElementsByTagName("item")
            entry.getAttribute("name") to (0 until list.length).map { list.item(it).textContent.trim() }
        }
        for ((key, prefix) in listOf("icon.3d.list" to "icon_3d_layer", "icon.sdf.list" to "icon_3d_sdf")) {
            val array = refs.getValue(key).removePrefix("@array/")
            assertEquals(listOf(2, 1, 0).map { "@drawable/${prefix}_$it" }, values.getValue(array))
        }
        for (api in listOf(26, 33)) {
            val adaptive = xml(res.resolve("mipmap-anydpi-v$api/ic_spatial_launcher.xml"))
            val parts = if (api == 33) listOf("background", "foreground", "monochrome") else listOf("background", "foreground")
            for (part in parts) {
                val element = adaptive.getElementsByTagName(part).item(0) as Element
                assertEquals("@drawable/gazedrop_launcher_$part", element.getAttributeNS(android, "drawable"))
            }
        }
    }
}
