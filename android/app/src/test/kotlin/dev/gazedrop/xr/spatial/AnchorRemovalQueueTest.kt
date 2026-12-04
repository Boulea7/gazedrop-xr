package dev.gazedrop.xr.spatial

import java.util.UUID
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * T33 / review M2 regression: the durable anchor-removal set used to hard-lock
 * the spatial flow once it held 12 UUIDs that could not be deleted. These tests
 * cover the reclamation/cap policy and the persistence round-trip that the
 * Android-coupled [StageReceiverMarks] cannot exercise in a JVM test.
 */
class AnchorRemovalQueueTest {

    private class FakeStore : AnchorRemovalQueue.Store {
        var saved: Set<String> = emptySet()
        var saveCount = 0
        override fun load(): Set<String> = saved
        override fun save(values: Set<String>) {
            saveCount++
            saved = values.toSet()
        }
    }

    private fun uuid(index: Int): UUID =
        UUID.fromString("00000000-0000-4000-8000-%012d".format(index))

    @Test
    fun remembersAndReloadsTheDurableSetRoundTrip() {
        val store = FakeStore()
        val queue = AnchorRemovalQueue(store)
        queue.remember(uuid(1))
        queue.remember(uuid(2))
        assertEquals(2, queue.size())
        assertTrue(store.saved.contains(uuid(1).toString()))

        val reloaded = AnchorRemovalQueue(store)
        assertEquals(setOf(uuid(1).toString(), uuid(2).toString()), reloaded.pending())
    }

    @Test
    fun acknowledgePrunesTheSetAndPersists() {
        val store = FakeStore()
        val queue = AnchorRemovalQueue(store)
        queue.remember(uuid(1))
        queue.remember(uuid(2))

        queue.acknowledge(uuid(1))

        assertEquals(setOf(uuid(2).toString()), queue.pending())
        assertFalse(store.saved.contains(uuid(1).toString()))
        assertTrue(store.saved.contains(uuid(2).toString()))
    }

    @Test
    fun staleIdsExcludeLiveMarksAndMalformedEntries() {
        val store = FakeStore().apply {
            saved = setOf(uuid(1).toString(), uuid(2).toString(), "not-a-uuid", "")
        }
        val queue = AnchorRemovalQueue(store)

        val stale = queue.staleIds(live = setOf(uuid(1)))

        assertEquals(listOf(uuid(2)), stale)
    }

    @Test
    fun deletingMoreThanCapReclaimsTheSetAndNeverLocks() {
        val store = FakeStore()
        val queue = AnchorRemovalQueue(store)
        // 13 stuck UUIDs: SDK deletes keep failing, so nothing is acknowledged.
        for (i in 0..12) queue.remember(uuid(i))
        assertEquals(13, queue.size())

        val evicted = queue.reclaim(live = emptySet())

        // The oldest excess entry is reclaimed; the backlog is bounded at the cap.
        assertEquals(listOf(uuid(0)), evicted)
        assertEquals(AnchorRemovalQueue.MAX_PENDING, queue.size())
        assertFalse(queue.pending().contains(uuid(0).toString()))
        assertTrue(queue.pending().contains(uuid(12).toString()))

        // A second wave of stuck entries is reclaimed the same way; placement stays usable.
        for (i in 13..20) queue.remember(uuid(i))
        val secondEviction = queue.reclaim(live = emptySet())
        assertEquals(8, secondEviction.size)
        assertEquals(AnchorRemovalQueue.MAX_PENDING, queue.size())
        assertTrue(queue.pending().contains(uuid(20).toString()))
        assertFalse(queue.pending().contains(uuid(1).toString()))

        queue.remember(uuid(99))
        assertEquals(AnchorRemovalQueue.MAX_PENDING + 1, queue.size())
        // The flow gate no longer exists: reclaim always returns and bounds the set.
        queue.reclaim(live = emptySet())
        assertEquals(AnchorRemovalQueue.MAX_PENDING, queue.size())
    }

    @Test
    fun capCountsOnlyStaleEntriesSoLiveMarksAreNeverEvicted() {
        val store = FakeStore()
        val queue = AnchorRemovalQueue(store)
        for (i in 0..12) queue.remember(uuid(i))
        // Two of the thirteen UUIDs are bound to live marks.
        val live = setOf(uuid(0), uuid(1))

        val evicted = queue.reclaim(live = live)

        // Stale backlog is 11 <= 12: nothing is evicted and live entries survive.
        assertTrue(evicted.isEmpty())
        assertEquals(13, queue.size())
        assertTrue(queue.pending().contains(uuid(0).toString()))
        assertTrue(queue.pending().contains(uuid(1).toString()))
    }

    @Test
    fun successfulDeletesAndObservedGoneAreReclaimedTogether() {
        val store = FakeStore()
        val queue = AnchorRemovalQueue(store)
        queue.remember(uuid(1))
        queue.remember(uuid(2))
        queue.remember(uuid(3))

        val evicted = queue.reclaim(
            live = emptySet(),
            deleted = setOf(uuid(1)),
            observedGone = setOf(uuid(2)),
        )

        assertTrue(evicted.isEmpty())
        assertEquals(setOf(uuid(3).toString()), queue.pending())
    }

    @Test
    fun malformedPersistedEntriesArePrunedDuringReclaim() {
        val store = FakeStore().apply { saved = setOf("garbage", uuid(1).toString()) }
        val queue = AnchorRemovalQueue(store)

        queue.reclaim(live = emptySet())

        assertEquals(setOf(uuid(1).toString()), queue.pending())
    }
}
