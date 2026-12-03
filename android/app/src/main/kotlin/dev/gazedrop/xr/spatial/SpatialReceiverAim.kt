package dev.gazedrop.xr.spatial

import kotlin.math.sqrt

internal data class StagePoint(val x: Float, val y: Float, val z: Float) {
    val length get() = sqrt(x * x + y * y + z * z)
    val valid get() = x.isFinite() && y.isFinite() && z.isFinite()
    operator fun minus(other: StagePoint) = StagePoint(x - other.x, y - other.y, z - other.z)
    fun dot(other: StagePoint) = x * other.x + y * other.y + z * other.z
}

internal sealed interface AimHit {
    data object None : AimHit
    data object Ambiguous : AimHit
    data class One(val peerId: String) : AimHit
}

internal fun intersectMarks(origin: StagePoint, direction: StagePoint, marks: Map<String, StagePoint>): AimHit {
    val length = direction.length
    if (!origin.valid || !length.isFinite() || length < 0.001f) return AimHit.None
    var candidate: String? = null
    for ((id, point) in marks) {
        val offset = point - origin
        val distance = offset.length
        val depth = offset.dot(direction) / length
        if (!distance.isFinite() || depth !in 0.18f..6f) continue
        // A physical spot is at most 14 cm wide in radius, with a tighter cone nearby.
        val radius = minOf(0.14f, depth * 0.11f)
        if (distance * distance - depth * depth > radius * radius) continue
        if (candidate != null) return AimHit.Ambiguous
        candidate = id
    }
    return candidate?.let(AimHit::One) ?: AimHit.None
}

// Only the target and timing of consecutive fresh frames are retained.
internal class StableEyeAim {
    private var first = 0L
    private var last = 0L
    private var count = 0
    private var current: String? = null

    fun reset() {
        current = null
        count = 0
        first = 0
        last = 0
    }

    fun observe(hit: AimHit, timestampMs: Long, nowMs: Long) {
        if (hit !is AimHit.One || nowMs - timestampMs !in -15L..220L || timestampMs <= last) {
            reset()
            return
        }
        if (current != hit.peerId || timestampMs - last > 180) {
            first = timestampMs
            count = 0
        }
        current = hit.peerId
        last = timestampMs
        count++
    }

    fun stableAt(nowMs: Long): String? =
        current?.takeIf { count >= 4 && last - first >= 140 && nowMs - last in -15L..220L }

    fun explicitChoice(nowMs: Long, aligned: Set<String>, buttonPressed: Boolean): String? =
        stableAt(nowMs)?.takeIf { buttonPressed && it in aligned }
}

// A button held while entering a mode cannot confirm that mode.
internal class ReleasedButton {
    private var armed = false
    fun press(down: Boolean): Boolean {
        val accept = armed && down
        armed = !down
        return accept
    }
}
