package dev.gazedrop.xr.spatial

import com.pico.spatial.core.math.Quat
import com.pico.spatial.core.math.Vector3
import dev.gazedrop.xr.model.RadarPeerPlacement
import kotlin.math.asin
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.sqrt

// Geometry for the legacy radar layout. Real Stage selection uses only measured anchors.
object GazeSpatialMath {
    data class GazeRay(
        val originX: Float,
        val originY: Float,
        val originZ: Float,
        val dirX: Float,
        val dirY: Float,
        val dirZ: Float,
    )

    fun rotateForward(q: Quat): Vector3 = q.rotateVector(Vector3(0f, 0f, -1f)).normalize()

    fun quatToYawPitchDeg(q: Quat): Pair<Float, Float> {
        val fwd = rotateForward(q)
        val yaw = Math.toDegrees(atan2(fwd.x.toDouble(), (-fwd.z).toDouble())).toFloat()
        val pitch = Math.toDegrees(asin(fwd.y.coerceIn(-1f, 1f).toDouble())).toFloat()
        return yaw to pitch
    }

    /**
     * Finds the closest spatial peer node within [maxAngleDeg] of the user's Eye Gaze / Head / Controller ray.
     */
    fun findGazeTargetPeerId(
        ray: GazeRay,
        peers: List<RadarPeerPlacement>,
        maxAngleDeg: Float = 16f,
    ): String? {
        val len = sqrt(ray.dirX * ray.dirX + ray.dirY * ray.dirY + ray.dirZ * ray.dirZ)
        if (len < 1e-5f) return null
        val dx = ray.dirX / len
        val dy = ray.dirY / len
        val dz = ray.dirZ / len
        val minDot = cos(Math.toRadians(maxAngleDeg.toDouble())).toFloat()

        var bestId: String? = null
        var bestDot = minDot
        for (node in peers) {
            val vx = node.worldX - ray.originX
            val vy = node.worldY - ray.originY
            val vz = node.worldZ - ray.originZ
            val dist = sqrt(vx * vx + vy * vy + vz * vz)
            if (dist < 0.1f) continue
            val dot = (vx * dx + vy * dy + vz * dz) / dist
            if (dot >= bestDot) {
                bestDot = dot
                bestId = node.peer.peerId
            }
        }
        return bestId
    }
}
