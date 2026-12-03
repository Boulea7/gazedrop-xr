package dev.gazedrop.xr.platform

import android.app.Application
import com.pico.spatial.ui.foundation.dsl.launch
import dev.gazedrop.xr.gazeDropSpatialApp
import dev.gazedrop.xr.state.GazeDropController

class GazeDropApplication : Application() {
    override fun onCreate() {
        super.onCreate()
        val controller = GazeDropController.getInstance(this)
        controller.startIfNeeded()
        launch {
            gazeDropSpatialApp(scope = this, controller = controller)
        }
    }
}
