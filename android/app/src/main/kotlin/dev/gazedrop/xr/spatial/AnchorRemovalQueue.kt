package dev.gazedrop.xr.spatial

import android.content.Context
import java.util.UUID

/**
 * Durable best-effort outbox of anchor UUIDs that still need SDK deletion.
 *
 * T33 (review M2 / C-M4): the previous implementation wrote every created
 * anchor UUID into a SharedPreferences string set and made [StageReceiverMarks.prepare]
 * throw [StageUnavailable] once the set reached 12 entries. UUIDs whose
 * `removeAnchor` kept returning an error (or whose anchor had already vanished
 * from the SDK) were never pruned, so the spatial marker flow stayed locked
 * until app data was cleared.
 *
 * The queue keeps insertion order in memory, persists through [Store], and:
 *  - acknowledges UUIDs after a successful SDK delete or an observed REMOVED /
 *    load-diff disappearance;
 *  - drops malformed entries;
 *  - counts only entries not bound to a live mark against [MAX_PENDING];
 *  - evicts the oldest stale entries past the cap instead of blocking the flow.
 * Evicted deletions are abandoned best-effort: marks are session-scoped and
 * [StageReceiverMarks.close] also retires the anchors it still owns. The exact
 * SDK return code for removing an already-deleted UUID is confirmed on device
 * during the T12 acceptance campaign.
 */
internal class AnchorRemovalQueue(private val store: Store) {

    interface Store {
        fun load(): Set<String>
        fun save(values: Set<String>)
    }

    private val ids = LinkedHashSet<String>(store.load().filter { it.isNotBlank() })

    fun pending(): Set<String> = ids.toSet()

    fun size(): Int = ids.size

    fun remember(id: UUID) {
        ids.add(id.toString())
        persist()
    }

    /** The SDK confirmed deletion, or an anchor update/load diff reported it gone. */
    fun acknowledge(id: UUID) {
        if (ids.remove(id.toString())) persist()
    }

    fun acknowledgeAll(idsToAck: Collection<UUID>) {
        var changed = false
        for (id in idsToAck) {
            if (ids.remove(id.toString())) changed = true
        }
        if (changed) persist()
    }

    /** Valid queued UUIDs that are not currently bound to a live mark, in insertion order. */
    fun staleIds(live: Set<UUID>): List<UUID> = ids.mapNotNull { raw ->
        runCatching { UUID.fromString(raw) }.getOrNull()
    }.filter { it !in live }

    fun pruneMalformed() {
        val before = ids.size
        ids.removeAll { runCatching { UUID.fromString(it) }.isFailure }
        if (ids.size != before) persist()
    }

    /**
     * Reclaim the outbox after a cleanup pass.
     *
     * @param live UUIDs currently bound to [ReceiverMark] entries; these are
     *  active anchors and never count toward the deletion backlog.
     * @param deleted UUIDs whose `removeAnchor` returned Success.
     * @param observedGone UUIDs the anchor subscription or load diff no longer reports.
     * @return the oldest stale UUIDs evicted because the backlog stayed above
     *  [MAX_PENDING]; the caller does not need to delete them again.
     */
    fun reclaim(
        live: Set<UUID>,
        deleted: Set<UUID> = emptySet(),
        observedGone: Set<UUID> = emptySet(),
    ): List<UUID> {
        acknowledgeAll(deleted + observedGone)
        pruneMalformed()
        val stale = staleIds(live)
        val excess = if (stale.size > MAX_PENDING) stale.take(stale.size - MAX_PENDING) else emptyList()
        if (excess.isNotEmpty()) {
            excess.forEach { ids.remove(it.toString()) }
            persist()
        }
        return excess
    }

    private fun persist() = store.save(ids.toSet())

    companion object {
        /** Ceiling for UUIDs genuinely awaiting SDK deletion, not live marks. */
        const val MAX_PENDING = 12
    }
}

/** SharedPreferences-backed [AnchorRemovalQueue.Store] using the legacy key. */
internal class SharedPrefsAnchorRemovalStore(context: Context) : AnchorRemovalQueue.Store {
    private val prefs = context.applicationContext
        .getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    override fun load(): Set<String> =
        prefs.getStringSet(KEY_REMOVE, emptySet()).orEmpty().toSet()

    override fun save(values: Set<String>) {
        // commit() so a process death right after anchor creation keeps the outbox.
        prefs.edit().putStringSet(KEY_REMOVE, values).commit()
    }

    companion object {
        const val PREFS_NAME = "stage_anchor_cleanup"
        const val KEY_REMOVE = "remove"
    }
}
