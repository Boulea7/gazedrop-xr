package dev.gazedrop.xr.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import com.pico.spatial.ui.platform.containers.LocalSpatialNavigator
import dev.gazedrop.xr.state.GazeDropController
import kotlinx.coroutines.launch

@Composable
fun GazeDropSophonStageScreen(controller: GazeDropController, modifier: Modifier = Modifier) {
    val navigator = LocalSpatialNavigator.current
    val scope = rememberCoroutineScope()
    Box(modifier.fillMaxSize().padding(24.dp), contentAlignment = Alignment.Center) {
        SharingWindow(controller, Modifier.fillMaxWidth(.82f).heightIn(max = 720.dp),
            onExit = { scope.launch { navigator.closeStage() } })
    }
}
