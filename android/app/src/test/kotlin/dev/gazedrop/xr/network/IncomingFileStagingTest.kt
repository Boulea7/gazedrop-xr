package dev.gazedrop.xr.network

import java.util.concurrent.TimeUnit
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class IncomingFileStagingTest {
    @get:Rule val temp = TemporaryFolder()

    @Test
    fun reservesConcurrentSizesAndKeepsLiveDecisions() {
        val dir = temp.newFolder("incoming")
        val storage = IncomingFileStaging(dir, maxBytes = 8, maxEntries = 2)
        val first = checkNotNull(storage.reserve(5))
        assertNull(storage.reserve(4))
        val last = checkNotNull(storage.reserve(3))
        first.writeBytes(ByteArray(5))
        first.setLastModified(System.currentTimeMillis() - TimeUnit.DAYS.toMillis(3))
        assertNull(storage.reserve(0))
        assertTrue(first.exists())
        storage.discard(last)
        assertNotNull(storage.reserve(3))
        assertTrue(first.exists())
    }

    @Test
    fun reclaimsOnlyOldOwnedOrphans() {
        val dir = temp.newFolder("incoming")
        val date = System.currentTimeMillis() - TimeUnit.DAYS.toMillis(2)
        val firstProcess = IncomingFileStaging(dir, maxBytes = 4, maxEntries = 3)
        val orphan = checkNotNull(firstProcess.reserve(4)).apply { writeBytes(ByteArray(4)) }
        val previousFormat = dir.resolve("hdf-old.part").apply { writeText("keep"); setLastModified(date) }
        val restarted = IncomingFileStaging(dir, maxBytes = 4, maxEntries = 3)
        assertNull(restarted.reserve(1))
        orphan.setLastModified(date)
        assertNotNull(restarted.reserve(4))
        assertFalse(orphan.exists())
        assertEquals("keep", previousFormat.readText())
    }
}
