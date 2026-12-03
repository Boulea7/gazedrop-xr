package dev.gazedrop.xr.platform

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PickedPreviewSizeTest {
    @Test
    fun fitsLandscapeAndPortraitWithoutEnlarging() {
        assertEquals(960 to 640, previewDimensions(6000, 4000, 960))
        assertEquals(640 to 960, previewDimensions(4000, 6000, 960))
        assertEquals(48 to 32, previewDimensions(48, 32, 960))
        assertEquals(1536 to 1, previewDimensions(10000, 1, Int.MAX_VALUE))
    }

    @Test
    fun skipsInvalidAndOversizedRasters() {
        assertNull(previewDimensions(0, 720, 512))
        assertNull(previewDimensions(1, 1, 0))
        assertNull(previewDimensions(12000, 12000, 1024))
        assertNull(previewDimensions(Int.MAX_VALUE, 1, 1024))
    }
}
