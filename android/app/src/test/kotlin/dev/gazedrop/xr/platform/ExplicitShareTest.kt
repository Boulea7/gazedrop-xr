package dev.gazedrop.xr.platform

import org.junit.Assert.*
import org.junit.Test

class ExplicitShareTest {
    private fun parse(mime: String? = "text/plain", stream: String? = null, attached: String? = null,
                      extra: String? = null, clip: String? = null, items: Int = 1, readable: Boolean = true) =
        explicitShare(mime, stream, attached, extra, clip, items) { readable }

    @Test fun textNeedsAnExplicitMatchingSourceAndHasNoFileFallback() {
        assertEquals(ExplicitShare.Text("a\n b"), parse(extra = "a\n b", items = 0))
        assertEquals(ExplicitShare.Text("a"), parse(clip = "a"))
        assertEquals(ExplicitShare.Text("a"), parse(mime = "text/plain; charset=utf-8", extra = "a", clip = "a"))
        assertNull(parse(extra = "a", clip = "different"))
        assertNull(parse(extra = "a", items = 2))
        assertNull(parse(mime = "text/html", extra = "HTML"))
        assertNull(parse(extra = "a".repeat(4097)))
    }

    @Test fun oneFileWithACaptionStaysAFileOnlyWhenTheOriginalGrantIsReadable() {
        assertEquals(ExplicitShare.File("document"), parse(stream = "document", attached = "document", extra = "caption"))
        assertEquals(ExplicitShare.File("image"), parse(mime = "image/png", attached = "image"))
        assertNull(parse(stream = "doc", attached = "other"))
        assertNull(parse(stream = "doc", extra = "caption", readable = false))
    }
}
