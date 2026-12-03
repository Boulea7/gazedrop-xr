package dev.gazedrop.xr.ui

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import com.pico.spatial.ui.platform.containers.LocalSpatialNavigator
import dev.gazedrop.xr.GAZEDROP_CAPSULE_WINDOW_ID
import dev.gazedrop.xr.state.GazeDropController

@Composable
fun GazeDropCapsuleInspectorWindow(controller: GazeDropController, modifier: Modifier = Modifier) {
    val navigator = LocalSpatialNavigator.current
    SharingWindow(controller, modifier, initialTab = SharingTab.INBOX, onExit = {
        navigator.closeWindowContainer(GAZEDROP_CAPSULE_WINDOW_ID, GAZEDROP_CAPSULE_WINDOW_ID)
    })
}
