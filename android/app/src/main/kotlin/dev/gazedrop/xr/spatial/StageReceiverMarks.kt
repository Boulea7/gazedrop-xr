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
    private val cleanup = context.applicationContext.getSharedPreferences("stage_anchor_cleanup", Context.MODE_PRIVATE)
    private var closed = false

    private fun pending() = cleanup.getStringSet("remove", emptySet()).orEmpty().toMutableSet()

    private fun rememberRemoval(id: UUID): Boolean {
        val ids = pending()
        ids.add(id.toString())
        return cleanup.edit().putStringSet("remove", ids).commit()
    }

    private suspend fun remove(id: UUID) {
        if (WorldTrackingManager.removeAnchor(id) is WorldTrackingResult.Success) {
            val ids = pending()
            ids.remove(id.toString())
            cleanup.edit().putStringSet("remove", ids).apply()
        }
    }

    // Called only after the wearer has entered the marker flow and granted spatial permission.
    suspend fun prepare() {
        val live = entries.values.map { it.uuid.toString() }.toSet()
        for (raw in pending() - live) {
            val id = runCatching { UUID.fromString(raw) }.getOrNull() ?: continue
            remove(id)
        }
        if (closed || pending().size >= 12) throw StageUnavailable(SpatialProblem.ANCHOR)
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
            val remembered = rememberRemoval(id)
            if (!remembered || !point.valid || (point - pose.position.stagePoint()).length > .18f || closed || caller?.isActive != true) {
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
            entries.entries.removeAll { it.value.uuid !in located && it.value.uuid !in changed }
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
