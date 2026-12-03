package dev.gazedrop.xr

import androidx.compose.ui.unit.dp
import com.pico.spatial.ui.design.PicoTheme
import com.pico.spatial.ui.foundation.dsl.DefaultWindowContainer
import com.pico.spatial.ui.foundation.dsl.Form
import com.pico.spatial.ui.foundation.dsl.Immersion
import com.pico.spatial.ui.foundation.dsl.SpatialAppScope
import com.pico.spatial.ui.foundation.dsl.Stage
import com.pico.spatial.ui.foundation.dsl.WindowContainer
import com.pico.spatial.ui.foundation.dsl.WindowContainerSize
import com.pico.spatial.ui.foundation.dsl.WorldScale
import com.pico.spatial.ui.platform.resize.ContainerResizeType
import dev.gazedrop.xr.state.GazeDropController
import dev.gazedrop.xr.ui.GazeDropCapsuleInspectorWindow
import dev.gazedrop.xr.ui.GazeDropHudScreen
import dev.gazedrop.xr.ui.GazeDropSophonStageScreen

const val GAZEDROP_CAPSULE_WINDOW_ID = "GazeDropCapsuleWindow"
const val GAZEDROP_SOPHON_STAGE_ID = "GazeDropSophonStage"

/**
 * PICO OS 6 Spatial Compose 6.3.4 Multi-Window + Full Space Stage App:
 * 1. DefaultWindowContainer (`GazeDropRadarDeck`, 1240x760dp):
 *    Kiroshi / Sophon LAN Peer Radar, X25519 Gaze-Lock Ring, Pinch-Drag Beam Deck,
 *    Kiroshi Optical Scanner, and Floating +40dp Z Holographic Consent Gate.
 * 2. WindowContainer (`GazeDropCapsuleWindow`, 720x560dp):
 *    Detached side-by-side Context Capsule diff / file / Kiroshi Dossier inspector window.
 * 3. Stage (`GazeDropSophonStage`):
 *    Full Space Mixed Reality Stage for Look-to-Lock mutual gaze pairing, optical scan & hand-pinch beaming.
 */
fun gazeDropSpatialApp(
    scope: SpatialAppScope,
    controller: GazeDropController,
) = with(scope) {
    DefaultWindowContainer {
        PicoTheme {
            GazeDropHudScreen(controller = controller)
        }
    }

    WindowContainer(
        id = GAZEDROP_CAPSULE_WINDOW_ID,
        resizeType = ContainerResizeType.Automatic,
        defaultSize = WindowContainerSize(width = 720.dp, height = 560.dp, depth = 0.dp),
        form = Form.Planar,
        worldScale = WorldScale.Dynamic,
        enableMaterialBackground = true,
    ) {
        PicoTheme {
            GazeDropCapsuleInspectorWindow(controller = controller)
        }
    }

    Stage(
        id = GAZEDROP_SOPHON_STAGE_ID,
        immersion = Immersion(0, 0, 100),
    ) {
        PicoTheme {
            GazeDropSophonStageScreen(controller = controller)
        }
    }
}
