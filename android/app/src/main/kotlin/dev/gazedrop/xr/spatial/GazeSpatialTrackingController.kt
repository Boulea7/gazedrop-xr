package dev.gazedrop.xr.spatial

import com.pico.spatial.core.math.EulerAngles
import com.pico.spatial.core.math.Quat
import com.pico.spatial.core.math.Vector3
import com.pico.spatial.sense.world.WorldTrackingManager
import com.pico.spatial.sense.world.WorldTrackingResult
import com.pico.spatial.tracking.controller.ControllerAction
import com.pico.spatial.tracking.controller.ControllerActionData
import com.pico.spatial.tracking.controller.ControllerTrackingProvider
import com.pico.spatial.tracking.eye.EyeTrackingProvider
import com.pico.spatial.tracking.hand.HandTrackingProvider
import com.pico.spatial.tracking.hmd.HMDTrackingProvider
import dev.gazedrop.xr.model.RadarPeerPlacement
import dev.gazedrop.xr.model.SpatialTrackingSnapshot
import java.util.UUID
import kotlin.math.asin
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.sqrt
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch

/**
 * Pure 3D gaze-ray / face-pose intersection & spatial radar layout helper (JVM unit-testable).
 */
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

/**
 * Extensible SpatialML Face/Pose framing hook for Full Space MR mutual eye-contact detection.
 */
interface SpatialMlPeerFramingHook {
    val statusLabel: String
    fun suggestPeerIdForGaze(yawDeg: Float, pitchDeg: Float, peers: List<RadarPeerPlacement>): String?
}

class DefaultSpatialMlPeerFramingHook : SpatialMlPeerFramingHook {
    override val statusLabel: String = "SpatialML Face/Pose Framing Ready"

    override fun suggestPeerIdForGaze(
        yawDeg: Float,
        pitchDeg: Float,
        peers: List<RadarPeerPlacement>,
    ): String? {
        if (peers.isEmpty()) return null
        val yawRad = Math.toRadians(yawDeg.toDouble())
        val pitchRad = Math.toRadians(pitchDeg.toDouble())
        val ray = GazeSpatialMath.GazeRay(
            originX = 0f,
            originY = 0f,
            originZ = 0f,
            dirX = (kotlin.math.sin(yawRad) * cos(pitchRad)).toFloat(),
            dirY = kotlin.math.sin(pitchRad).toFloat(),
            dirZ = (-cos(yawRad) * cos(pitchRad)).toFloat(),
        )
        return GazeSpatialMath.findGazeTargetPeerId(ray, peers, maxAngleDeg = 18f)
    }
}

/**
 * Unified PICO OS 6 Tracking + WorldAnchor controller for Full Space MR Stage (`GazeDropSophonStage`):
 * - Eye Gaze (`EyeTrackingProvider`) & Head Pose (`HMDTrackingProvider`) drive 1.0s Look-to-Lock
 * - Hand Pinch (`HandTrackingProvider`) & Space Controller Trigger (`ControllerTrackingProvider`)
 *   drive Pinch-Drag File/Context Beam commit!
 * - All native PICO SDK calls are safely guarded so the APK never crashes on emulators or non-Stage views.
 */
class GazeSpatialTrackingController(
    private val mlFramingHook: SpatialMlPeerFramingHook = DefaultSpatialMlPeerFramingHook(),
) {
    private val _snapshot = MutableStateFlow(
        SpatialTrackingSnapshot(spatialMlHookStatus = mlFramingHook.statusLabel),
    )
    val snapshot: StateFlow<SpatialTrackingSnapshot> = _snapshot.asStateFlow()

    private var hmdProvider: HMDTrackingProvider? = null
    private var eyeProvider: EyeTrackingProvider? = null
    private var handProvider: HandTrackingProvider? = null
    private var controllerProvider: ControllerTrackingProvider? = null
    private var trackingJob: Job? = null

    private var lastPinched = false
    private var lastTrigger = false

    fun start(
        scope: CoroutineScope,
        peersProvider: () -> List<RadarPeerPlacement>,
        onGazePeerHover: (String?) -> Unit,
        onPinchOrTriggerCommit: () -> Unit,
    ) {
        stop()
        trackingJob = scope.launch {
            val hmd = runCatching { HMDTrackingProvider().also { it.start() } }.getOrNull()
            val eye = runCatching { EyeTrackingProvider().also { it.start() } }.getOrNull()
            val hand = runCatching { HandTrackingProvider().also { it.start() } }.getOrNull()
            val ctrl = runCatching { ControllerTrackingProvider().also { it.start() } }.getOrNull()

            hmdProvider = hmd
            eyeProvider = eye
            handProvider = hand
            controllerProvider = ctrl

            _snapshot.value = _snapshot.value.copy(
                hmdTrackingActive = hmd != null,
                eyeTrackingActive = eye != null,
                handTrackingActive = hand != null,
                controllerConnected = ctrl != null,
                fullSpaceActive = true,
                spatialMlHookStatus = mlFramingHook.statusLabel,
            )

            ctrl?.let { c ->
                runCatching {
                    c.addControllerActionListener(
                        object : ControllerTrackingProvider.ControllerActionListener {
                            override fun onControllerAction(action: ControllerActionData) {
                                val a: ControllerAction? = action.right ?: action.left
                                val pressed = a?.triggerPressed == true || (a?.triggerValue ?: 0f) > 0.78f
                                val rising = pressed && !lastTrigger
                                lastTrigger = pressed
                                _snapshot.value = _snapshot.value.copy(
                                    controllerConnected = true,
                                    pinchCommitted = pressed,
                                )
                                if (rising) onPinchOrTriggerCommit()
                            }
                        },
                    )
                }
            }

            eye?.let { eyeTrack ->
                launch {
                    runCatching {
                        eyeTrack.dataFlow.collect { data ->
                            val pose = data.eyePose
                            val (yaw, pitch) = GazeSpatialMath.quatToYawPitchDeg(pose.rotation)
                            val fwd = GazeSpatialMath.rotateForward(pose.rotation)
                            val ray = GazeSpatialMath.GazeRay(
                                originX = pose.position.x,
                                originY = pose.position.y,
                                originZ = pose.position.z,
                                dirX = fwd.x,
                                dirY = fwd.y,
                                dirZ = fwd.z,
                            )
                            val hit = GazeSpatialMath.findGazeTargetPeerId(ray, peersProvider())
                                ?: mlFramingHook.suggestPeerIdForGaze(yaw, pitch, peersProvider())
                            _snapshot.value = _snapshot.value.copy(
                                eyeTrackingActive = true,
                                headYawDeg = yaw,
                                headPitchDeg = pitch,
                                gazePointNormX = (0.5f + (yaw / 60f)).coerceIn(0.1f, 0.9f),
                                gazePointNormY = (0.5f - (pitch / 45f)).coerceIn(0.15f, 0.85f),
                            )
                            onGazePeerHover(hit)
                        }
                    }
                }
            }

            hmd?.let { hmdTrack ->
                launch {
                    runCatching {
                        hmdTrack.dataFlow.collect { data ->
                            if (_snapshot.value.eyeTrackingActive) return@collect
                            val pose = data.hmdPose
                            val (yaw, pitch) = GazeSpatialMath.quatToYawPitchDeg(pose.rotation)
                            val hit = mlFramingHook.suggestPeerIdForGaze(yaw, pitch, peersProvider())
                            _snapshot.value = _snapshot.value.copy(
                                hmdTrackingActive = true,
                                headYawDeg = yaw,
                                headPitchDeg = pitch,
                                gazePointNormX = (0.5f + (yaw / 60f)).coerceIn(0.1f, 0.9f),
                                gazePointNormY = (0.5f - (pitch / 45f)).coerceIn(0.15f, 0.85f),
                            )
                            onGazePeerHover(hit)
                        }
                    }
                }
            }

            hand?.let { handTrack ->
                launch {
                    runCatching {
                        handTrack.dataFlow.collect { data ->
                            val rVal = data.rightPinch?.takeIf { it.isReady }?.pinchValue ?: 0f
                            val lVal = data.leftPinch?.takeIf { it.isReady }?.pinchValue ?: 0f
                            val strength = maxOf(rVal, lVal)
                            val pinched = strength >= 0.84f
                            val rising = pinched && !lastPinched
                            lastPinched = pinched
                            _snapshot.value = _snapshot.value.copy(
                                handTrackingActive = true,
                                pinchStrength = strength,
                                pinchCommitted = pinched,
                            )
                            if (rising) onPinchOrTriggerCommit()
                        }
                    }
                }
            }
        }
    }

    suspend fun pinPeerWorldAnchor(peerName: String, x: Float, y: Float, z: Float): String {
        val nativeUuid = runCatching {
            val result = WorldTrackingManager.createAnchor(
                position = Vector3(x, y, z),
                rotation = EulerAngles(0f, 0f, 0f),
                name = "gazedrop-$peerName",
            )
            when (result) {
                is WorldTrackingResult.Success -> result.data?.anchorUUID?.toString()
                else -> null
            }
        }.getOrNull()
        return nativeUuid ?: "local-anchor-${UUID.randomUUID().toString().take(8)}"
    }

    fun stop() {
        trackingJob?.cancel()
        trackingJob = null
        runCatching { hmdProvider?.stop() }
        runCatching { eyeProvider?.stop() }
        runCatching { handProvider?.stop() }
        runCatching { controllerProvider?.stop() }
        hmdProvider = null
        eyeProvider = null
        handProvider = null
        controllerProvider = null
        _snapshot.value = _snapshot.value.copy(fullSpaceActive = false)
    }
}
