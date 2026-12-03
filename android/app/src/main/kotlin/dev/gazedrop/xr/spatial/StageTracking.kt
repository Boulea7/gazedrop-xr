package dev.gazedrop.xr.spatial

import android.os.SystemClock
import com.pico.spatial.core.math.Vector3
import com.pico.spatial.tracking.DataProvider
import com.pico.spatial.tracking.controller.ControllerPose
import com.pico.spatial.tracking.controller.ControllerTrackingProvider
import com.pico.spatial.tracking.eye.EyeTrackingProvider
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collect
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

internal enum class SpatialProblem { OFFLINE, SESSION, CONTROL, EYE, ANCHOR, AMBIGUOUS, ALIGNMENT, PERMISSION, INTERRUPTED }
internal class StageUnavailable(val problem: SpatialProblem) : Exception()
internal fun Vector3.stagePoint() = StagePoint(x, y, z)

private suspend fun DataProvider<*>.startTracking(problem: SpatialProblem) {
    start()
    val started = withTimeoutOrNull(1_800) {
        while (state != DataProvider.State.STARTED || supportState != DataProvider.SupportState.SUPPORTED) {
            if (supportState in setOf(DataProvider.SupportState.DEVICE_NOT_SUPPORTED,
                    DataProvider.SupportState.WITHOUT_PERMISSION, DataProvider.SupportState.NOT_IN_FULL_SPACE)) throw StageUnavailable(problem)
            delay(45)
        }
        true
    }
    if (started != true) throw StageUnavailable(problem)
}

private suspend fun <T> withButton(block: suspend (ControllerTrackingProvider, Channel<Unit>) -> T): T {
    val provider = ControllerTrackingProvider()
    val clicks = Channel<Unit>(Channel.CONFLATED)
    val edge = ReleasedButton()
    val listener = ControllerTrackingProvider.ControllerActionListener { action ->
        if (synchronized(edge) { edge.press(action.right.aButtonPressed) }) clicks.trySend(Unit)
    }
    try {
        provider.startTracking(SpatialProblem.CONTROL)
        provider.addControllerActionListener(listener)
        return block(provider, clicks)
    } finally {
        runCatching { provider.removeControllerActionListener(listener) }
        runCatching { provider.stop() }
        clicks.close()
    }
}

internal suspend fun measuredControllerPose(): ControllerPose = withButton { provider, clicks ->
    coroutineScope {
        var latest: ControllerPose? = null
        var previous: StagePoint? = null
        var lastFrame = 0L
        var moved = 0L
        val started = SystemClock.elapsedRealtime()
        val frames = launch(start = CoroutineStart.UNDISPATCHED) {
            provider.dataFlow.collect { reading ->
                val pose = reading.right ?: run {
                    previous = null
                    latest = null
                    moved = 0L
                    return@collect
                }
                val point = pose.position.stagePoint()
                val q = pose.rotation
                val now = SystemClock.elapsedRealtime()
                if (point.valid && point.length in 0.06f..15f && q.isFinite() && q.length() in .9f..1.1f) {
                    val old = previous
                    if (old == null || (old - point).length > .009f) {
                        if (old != null) moved = now
                        previous = point
                    }
                    latest = pose
                    lastFrame = now
                } else {
                    previous = null
                    latest = null
                    moved = 0L
                }
            }
        }
        try {
            var confirmed: ControllerPose? = null
            while (confirmed == null) {
                val pressed = withTimeoutOrNull(120) { clicks.receive() } != null
                val now = SystemClock.elapsedRealtime()
                if (provider.state != DataProvider.State.STARTED || provider.supportState != DataProvider.SupportState.SUPPORTED ||
                    now - maxOf(started, lastFrame) > 2_400 || now - started > 45_000) throw StageUnavailable(SpatialProblem.CONTROL)
                if (pressed) {
                    if (latest == null || moved == 0L || now - moved > 4_000 || now - lastFrame > 220) throw StageUnavailable(SpatialProblem.CONTROL)
                    confirmed = latest
                }
            }
            confirmed
        } finally {
            frames.cancel()
        }
    }
}

internal suspend fun confirmedByEyes(
    marks: () -> Map<String, StagePoint>,
    aligned: () -> Set<String>,
    alignmentPeer: String?,
    highlight: (String?) -> Unit,
): String = withButton { controller, clicks ->
    coroutineScope {
        val eye = EyeTrackingProvider()
        val aim = StableEyeAim()
        var lastSignal = SystemClock.elapsedRealtime()
        var ambiguous = false
        var lastPoint: StagePoint? = null
        try {
            eye.startTracking(SpatialProblem.EYE)
            val frames = launch(start = CoroutineStart.UNDISPATCHED) {
                eye.dataFlow.collect { frame ->
                    val now = System.currentTimeMillis()
                    val origin = frame.eyePose.position.stagePoint()
                    val rotation = frame.eyePose.rotation
                    // A zero pose at the Stage floor is also emitted by some unavailable providers.
                    val valid = now - frame.timestamp in -15L..220L && origin.valid && origin.length > .06f &&
                        rotation.isFinite() && rotation.length() in .9f..1.1f
                    val points = marks()
                    val hit = if (valid) {
                        lastSignal = SystemClock.elapsedRealtime()
                        val direction = rotation.normalize().rotateVector(Vector3(0f, 0f, -1f)).stagePoint()
                        intersectMarks(origin, direction, points)
                    } else AimHit.None
                    val point = (hit as? AimHit.One)?.let { points[it.peerId] }
                    if (point != null && lastPoint?.let { (it - point).length > .025f } == true) aim.reset()
                    lastPoint = point
                    ambiguous = ambiguous || hit == AimHit.Ambiguous
                    aim.observe(hit, frame.timestamp, now)
                }
            }
            try {
                var confirmed: String? = null
                while (confirmed == null) {
                    val pressed = withTimeoutOrNull(100) { clicks.receive() } != null
                    val now = System.currentTimeMillis()
                    if (controller.state != DataProvider.State.STARTED || controller.supportState != DataProvider.SupportState.SUPPORTED)
                        throw StageUnavailable(SpatialProblem.CONTROL)
                    if (eye.state != DataProvider.State.STARTED || eye.supportState != DataProvider.SupportState.SUPPORTED ||
                        SystemClock.elapsedRealtime() - lastSignal > 2_400) throw StageUnavailable(SpatialProblem.EYE)
                    if (ambiguous) throw StageUnavailable(SpatialProblem.AMBIGUOUS)
                    val stable = aim.stableAt(now)
                    highlight(stable)
                    if (pressed) {
                        val current = stable?.let { marks()[it] }
                        if (current == null || lastPoint?.let { (it - current).length <= .025f } != true)
                            throw StageUnavailable(SpatialProblem.ALIGNMENT)
                        confirmed = if (alignmentPeer != null) stable?.takeIf { it == alignmentPeer }
                            else aim.explicitChoice(now, aligned(), true)
                        if (confirmed == null) throw StageUnavailable(SpatialProblem.ALIGNMENT)
                    }
                }
                confirmed
            } finally {
                frames.cancel()
            }
        } finally {
            runCatching { eye.stop() }
            highlight(null)
        }
    }
}
