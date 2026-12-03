package dev.gazedrop.xr.ui

import android.content.Context
import android.content.ContextWrapper
import android.content.pm.PackageManager
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.ActivityResultRegistryOwner
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.LifecycleOwner
import androidx.lifecycle.findViewTreeLifecycleOwner
import com.pico.spatial.ui.platform.containers.LocalSpatialNavigator
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.spatial.*
import dev.gazedrop.xr.state.GazeDropController
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import dev.gazedrop.xr.ui.theme.glassSurface
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch

private sealed interface Picker {
    data object Names : Picker
    data object Menu : Picker
    data class Place(val peer: SpatialReceiver) : Picker
    data class Align(val peer: SpatialReceiver) : Picker
    data object Look : Picker
}

private const val SpatialPermission = "com.picovr.permission.SPATIAL_DATA"
private const val EyePermission = "com.picovr.permission.EYE_TRACKING"

private inline fun <reified T> Context.host(): T? {
    var host: Context = this
    while (true) {
        if (host is T) return host
        val base = (host as? ContextWrapper)?.baseContext ?: return null
        if (base === host) return null
        host = base
    }
}

private fun Picker.permissions() = if (this is Picker.Place) arrayOf(SpatialPermission) else arrayOf(SpatialPermission, EyePermission)

@Composable
fun GazeDropSophonStageScreen(controller: GazeDropController, modifier: Modifier = Modifier) {
    val navigator = LocalSpatialNavigator.current
    val scope = rememberCoroutineScope()
    val context = LocalContext.current
    val treeOwner = LocalView.current.findViewTreeLifecycleOwner()
    val lifecycle = (treeOwner ?: context.host<LifecycleOwner>())?.lifecycle
    val permissionOwner = context.host<ActivityResultRegistryOwner>() ?: treeOwner as? ActivityResultRegistryOwner
    val state by controller.state.collectAsState()
    val locale = state.locale
    val check = remember { SpatialPeerCheck() }
    var generation by remember { mutableStateOf(0) }
    val marks = remember(generation) { StageReceiverMarks(context) }
    var mode by remember { mutableStateOf<Picker>(Picker.Names) }
    var pending by remember { mutableStateOf<Picker?>(null) }
    var granted by remember { mutableStateOf<Picker?>(null) }
    var resumed by remember(lifecycle) { mutableStateOf(lifecycle?.currentState == Lifecycle.State.RESUMED) }
    var launcher by remember { mutableStateOf<ActivityResultLauncher<Array<String>>?>(null) }
    var message by remember { mutableStateOf<SpatialProblem?>(null) }
    var chosen by remember { mutableStateOf<String?>(null) }
    var hovered by remember { mutableStateOf<String?>(null) }
    var localized by remember { mutableStateOf(false) }
    val tracking = remember { arrayOfNulls<Job>(1) }

    fun names(reason: SpatialProblem? = null) {
        tracking[0]?.cancel()
        mode = Picker.Names
        pending = null
        granted = null
        hovered = null
        localized = false
        message = reason
        chosen = null
    }

    DisposableEffect(marks) { onDispose { marks.close() } }
    DisposableEffect(lifecycle) {
        val observer = LifecycleEventObserver { _, event ->
            resumed = lifecycle?.currentState == Lifecycle.State.RESUMED
            if (event == Lifecycle.Event.ON_PAUSE && mode !in listOf(Picker.Names, Picker.Menu)) names(SpatialProblem.INTERRUPTED)
            if (event == Lifecycle.Event.ON_STOP && pending == null && granted == null) {
                names()
                generation++
            }
        }
        lifecycle?.addObserver(observer)
        onDispose {
            lifecycle?.removeObserver(observer)
            tracking[0]?.cancel()
        }
    }
    DisposableEffect(permissionOwner) {
        val registered = permissionOwner?.activityResultRegistry?.register(
            "gazedrop-stage-spatial-permissions", ActivityResultContracts.RequestMultiplePermissions(),
        ) {
            val request = pending
            pending = null
            if (request != null && request.permissions().all { context.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED })
                granted = request
            else if (request != null) names(SpatialProblem.PERMISSION)
        }
        launcher = registered
        onDispose { registered?.unregister() }
    }
    LaunchedEffect(granted, resumed) {
        if (resumed) granted?.let { mode = it; granted = null }
    }
    fun start(next: Picker) {
        if (!resumed) { names(SpatialProblem.INTERRUPTED); return }
        if (pending != null) return
        message = null
        chosen = null
        val missing = next.permissions().filter { context.checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED }
        if (missing.isEmpty()) {
            mode = next
        } else {
            val prompt = launcher
            if (prompt == null) { names(SpatialProblem.PERMISSION); return }
            pending = next
            try { prompt.launch(missing.toTypedArray()) } catch (_: RuntimeException) { names(SpatialProblem.PERMISSION) }
        }
    }

    LaunchedEffect(mode, marks, resumed) {
        val action = mode
        if (!resumed || action == Picker.Names || action == Picker.Menu) return@LaunchedEffect
        val job = currentCoroutineContext()[Job]
        tracking[0] = job
        try {
            if (action.permissions().any { context.checkSelfPermission(it) != PackageManager.PERMISSION_GRANTED })
                throw StageUnavailable(SpatialProblem.PERMISSION)
            if (action is Picker.Place) {
                if (SpatialReceiver.confirmed(controller.state.value) != action.peer) throw StageUnavailable(SpatialProblem.SESSION)
                marks.prepare()
                val pose = measuredControllerPose()
                if (SpatialReceiver.confirmed(controller.state.value) != action.peer || !check.online(action.peer)) throw StageUnavailable(SpatialProblem.OFFLINE)
                currentCoroutineContext().ensureActive()
                if (SpatialReceiver.confirmed(controller.state.value) != action.peer) throw StageUnavailable(SpatialProblem.SESSION)
                marks.place(action.peer, pose)
                mode = Picker.Menu
            } else {
                val alignment = (action as? Picker.Align)?.peer
                fun available() = marks.entries.values.filter { it.peer.availableIn(controller.state.value) }
                if (available().isEmpty() || (alignment != null && available().none { it.peer == alignment }))
                    throw StageUnavailable(SpatialProblem.SESSION)
                val picked = marks.withLocalizedMarks {
                    if (available().isEmpty()) throw StageUnavailable(SpatialProblem.ANCHOR)
                    localized = true
                    confirmedByEyes(
                        marks = { available().associate { it.peer.id to it.point } },
                        aligned = { available().filter { it.aligned }.mapTo(mutableSetOf()) { it.peer.id } },
                        alignmentPeer = alignment?.id, highlight = { hovered = it },
                    )
                }
                val mark = marks.entries[picked]?.takeIf { it.peer.availableIn(controller.state.value) }
                    ?: throw StageUnavailable(SpatialProblem.SESSION)
                if (alignment != null) {
                    if (mark.peer != alignment) throw StageUnavailable(SpatialProblem.ALIGNMENT)
                    marks.markAligned(picked)
                    mode = Picker.Menu
                } else {
                    if (!mark.aligned || !check.online(mark.peer)) throw StageUnavailable(SpatialProblem.OFFLINE)
                    currentCoroutineContext().ensureActive()
                    if (!mark.peer.availableIn(controller.state.value)) throw StageUnavailable(SpatialProblem.SESSION)
                    controller.selectPeer(picked)
                    chosen = mark.peer.displayName
                    mode = Picker.Names
                }
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (unavailable: StageUnavailable) {
            message = unavailable.problem
            mode = Picker.Names
        } catch (_: SecurityException) {
            message = SpatialProblem.PERMISSION
            mode = Picker.Names
        } catch (_: RuntimeException) {
            message = SpatialProblem.ANCHOR
            mode = Picker.Names
        } catch (_: LinkageError) {
            message = SpatialProblem.ANCHOR
            mode = Picker.Names
        } finally {
            if (tracking[0] === job) {
                tracking[0] = null
                hovered = null
                localized = false
            }
        }
    }

    when (val panel = mode) {
        Picker.Names -> Box(modifier.fillMaxSize().padding(18.dp), contentAlignment = Alignment.Center) {
            Column(Modifier.fillMaxWidth(.84f).heightIn(max = 760.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(14.dp, Alignment.End), verticalAlignment = Alignment.CenterVertically) {
                    val note = message?.description(locale) ?: chosen?.let { locale.text("已选择 $it", "Selected $it") }
                    note?.let { text -> Box(Modifier.weight(1f)) { DetailText(text) } }
                    FileAction(locale.text("空间选设备", "Choose by location"), { chosen = null; message = null; mode = Picker.Menu })
                }
                SharingWindow(controller, Modifier.weight(1f).fillMaxWidth(), onExit = { scope.launch { navigator.closeStage() } })
            }
        }
        Picker.Menu -> Box(modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
            val selected = SpatialReceiver.confirmed(state)
            val marked = selected?.let { marks.entries[it.id] }?.takeIf { it.peer == selected }
            Column(Modifier.widthIn(max = 580.dp).fillMaxWidth().glassSurface(RoundedCornerShape(GazeDropTokens.InnerRadius)).padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp)) {
                SectionTitle(locale.text("按位置选择设备", "Choose by location"))
                DetailText(selected?.let { locale.text("已核对的接收设备 · ${it.displayName}", "Verified device · ${it.displayName}") }
                    ?: locale.text("先按名称选中设备，再核对两端的配对码。", "Choose a device by name and compare its pairing code first."))
                if (selected != null) {
                    FileAction(if (marked == null) locale.text("标记设备位置", "Mark device location") else locale.text("重新标记位置", "Move the mark"),
                        { start(Picker.Place(selected)) }, enabled = pending == null)
                }
                if (marked != null && !marked.aligned) {
                    DetailText(locale.text("完成系统眼动校准后，注视标记，并用右手柄 A 键核对。", "After system eye calibration, look at the mark and press A on the right controller."))
                    FileAction(locale.text("核对注视位置", "Check eye alignment"), { start(Picker.Align(marked.peer)) }, primary = true, enabled = pending == null)
                }
                if (marks.entries.values.any { it.aligned && it.peer.availableIn(state) }) {
                    FileAction(locale.text("用视线选择设备", "Choose with gaze"), { start(Picker.Look) }, primary = true, enabled = pending == null)
                }
                FileAction(locale.text("按名称选择", "Choose by name"), { names() })
            }
        }
        else -> {
            val title = when (panel) {
                is Picker.Place -> locale.text("标记 ${panel.peer.displayName}", "Mark ${panel.peer.displayName}")
                is Picker.Align -> locale.text("核对 ${panel.peer.displayName} 的位置", "Check the mark for ${panel.peer.displayName}")
                else -> hovered?.let { marks.entries[it]?.peer?.displayName } ?: locale.text("注视已标记的设备", "Look at a marked device")
            }
            val hint = if (panel is Picker.Place) locale.text("轻移右手柄到设备旁，保持在该处，松开 A 后按一次。", "Move the right controller beside the device, hold it there, then release and press A.")
                else locale.text("注视设备旁的光点，松开右手柄 A 后按一次。", "Look at the dot beside the device, then release and press A on the right controller.")
            StageMarkScene(
                points = if (localized) marks.entries.values.filter { it.peer.availableIn(state) }.associate { it.peer.id to it.point } else emptyMap(),
                onUnavailable = { names(SpatialProblem.ANCHOR) },
            ) {
                Column(Modifier.widthIn(max = 500.dp).glassSurface(RoundedCornerShape(GazeDropTokens.InnerRadius)).padding(18.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    SectionTitle(title)
                    DetailText(hint)
                    FileAction(locale.text("按名称选择", "Choose by name"), { names() })
                }
            }
        }
    }
}

private fun SpatialProblem.description(locale: AppLocale) = when (this) {
    SpatialProblem.OFFLINE, SpatialProblem.SESSION -> locale.text("接收设备或配对已失效，请按名称重新选择。", "The device or pairing is unavailable. Choose by name.")
    SpatialProblem.CONTROL -> locale.text("没有可靠的右手柄位姿，请按名称选择。", "Right controller tracking is unavailable. Choose by name.")
    SpatialProblem.EYE, SpatialProblem.ALIGNMENT -> locale.text("未能核对注视位置，请按名称选择。", "Eye alignment could not be verified. Choose by name.")
    SpatialProblem.AMBIGUOUS -> locale.text("两个设备位置重叠，请按名称选择。", "Two marks overlap. Choose the device by name.")
    SpatialProblem.ANCHOR -> locale.text("设备位置不可用，请按名称选择。", "The device location is unavailable. Choose by name.")
    SpatialProblem.PERMISSION -> locale.text("空间选择所需权限未开启，请按名称选择。", "Spatial selection permission is unavailable. Choose by name.")
    SpatialProblem.INTERRUPTED -> locale.text("空间选择已停止，请按名称选择。", "Spatial selection stopped. Choose by name.")
}
