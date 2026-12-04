package dev.gazedrop.xr.spatial

import android.content.Context
import androidx.compose.runtime.mutableStateMapOf
import com.pico.spatial.sense.base.AnchorUpdate
import com.pico.spatial.sense.world.WorldAnchor
import com.pico.spatial.sense.world.WorldTrackingManager
import com.pico.spatial.sense.world.WorldTrackingResult
import com.pico.spatial.tracking.controller.ControllerPose
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

internal data class ReceiverMark(
    val peer: SpatialReceiver, val uuid: UUID, val point: StagePoint, val aligned: Boolean = false,
)

internal class StageReceiverMarks(context: Context) {
    val entries = mutableStateMapOf<String, ReceiverMark>()
    // Only UUIDs awaiting SDK removal survive interruptions. No peer binding, pose or eye data is stored.
    private val removalQueue = AnchorRemovalQueue(SharedPrefsAnchorRemovalStore(context))
    private var closed = false

    private suspend fun remove(id: UUID) {
        // T33/M2: only a confirmed Success prunes the durable outbox here; anchors
        // reported gone by subscription/load paths are pruned via reclaim(). The
        // queue cap in prepare() guarantees a stuck error set cannot lock the flow.
        val result = try {
            WorldTrackingManager.removeAnchor(id)
        } catch (_: Throwable) {
            null
        }
        if (result is WorldTrackingResult.Success) removalQueue.acknowledge(id)
    }

    // Called only after the wearer has entered the marker flow and granted spatial permission.
    suspend fun prepare() {
        if (closed) throw StageUnavailable(SpatialProblem.ANCHOR)
        val live = entries.values.map { it.uuid }.toSet()
        for (id in removalQueue.staleIds(live)) remove(id)
        // Reclaim successful acks, observed-gone/malformed entries and any backlog
        // past the cap. This replaces the old hard `pending().size >= 12` gate (T33).
        removalQueue.reclaim(live)
    }

    suspend fun place(peer: SpatialReceiver, pose: ControllerPose) {
        val caller = currentCoroutineContext()[Job]
        // The native create callback can arrive after a mode was closed. Account for
        // and retire the returned UUID even when the original UI no longer exists.
        withContext(NonCancellable) {
            val result = WorldTrackingManager.createAnchor(pose.position, pose.rotation.toEulerAngles(), "")
            val anchor = (result as? WorldTrackingResult.Success)?.data ?: throw StageUnavailable(SpatialProblem.ANCHOR)
            val id = anchor.anchorUUID
            val point = anchor.transform.position.stagePoint()
            removalQueue.remember(id)
            if (!point.valid || (point - pose.position.stagePoint()).length > .18f || closed || caller?.isActive != true) {
                remove(id)
                if (closed || caller?.isActive == false) throw CancellationException()
                throw StageUnavailable(SpatialProblem.ANCHOR)
            }
            val old = entries.put(peer.id, ReceiverMark(peer, id, point))
            if (old != null && old.uuid != id) remove(old.uuid)
        }
    }

    suspend fun <T> withLocalizedMarks(block: suspend () -> T): T = coroutineScope {
        if (entries.isEmpty() || closed) throw StageUnavailable(SpatialProblem.ANCHOR)
        // Subscribe before loading so recentering and removals also reach an active gaze selection.
        val changed = mutableSetOf<UUID>()
        val subscription = WorldTrackingManager.subscribeAnchorUpdate { update ->
            launch(Dispatchers.Main.immediate) {
                if (!isActive || closed) return@launch
                val anchor = update.anchor
                if (entries.values.none { it.uuid == anchor.anchorUUID }) return@launch
                changed += anchor.anchorUUID
                updateMark(anchor, update.event == AnchorUpdate.Event.REMOVED)
            }
        }
        try {
            val wanted = entries.values.map { it.uuid }.toTypedArray()
            val response = WorldTrackingManager.loadAnchor(wanted)
            val anchors = (response as? WorldTrackingResult.Success)?.data ?: throw StageUnavailable(SpatialProblem.ANCHOR)
            val located = anchors.mapTo(mutableSetOf()) { it.anchorUUID }
            for (anchor in anchors) if (anchor.anchorUUID !in changed) updateMark(anchor, false)
            val dropped = entries.entries
                .filter { it.value.uuid !in located && it.value.uuid !in changed }
                .map { it.value.uuid }
                .toSet()
            entries.entries.removeAll { it.value.uuid !in located && it.value.uuid !in changed }
            // The load diff no longer reports these anchors; prune the durable outbox too (T33/M2).
            removalQueue.reclaim(live = entries.values.map { it.uuid }.toSet(), observedGone = dropped)
            if (entries.isEmpty()) throw StageUnavailable(SpatialProblem.ANCHOR)
            block()
        } finally {
            subscription.cancel()
        }
    }

    private fun updateMark(anchor: WorldAnchor, removed: Boolean) {
        val old = entries.values.firstOrNull { it.uuid == anchor.anchorUUID } ?: return
        val position = anchor.transform.position.stagePoint()
        if (removed || !position.valid) {
            entries.remove(old.peer.id)
            // The SDK delivered a REMOVED event; the durable deletion outbox can prune this UUID (T33/M2).
            if (removed) removalQueue.acknowledge(anchor.anchorUUID)
        } else if (position != old.point) {
            entries[old.peer.id] = old.copy(point = position, aligned = old.aligned && (position - old.point).length < .07f)
        }
    }

    fun markAligned(id: String) {
        val mark = entries[id] ?: throw StageUnavailable(SpatialProblem.ANCHOR)
        entries[id] = mark.copy(aligned = true)
    }

    fun close() {
        closed = true
        val ours = entries.values.map { it.uuid }
        entries.clear()
        // No tracking provider lives in this scope. Failed SDK deletes are retried
        // on the next user-initiated placement, without enumerating other anchors.
        CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate).launch {
            for (id in ours) runCatching { remove(id) }
        }
    }
}
