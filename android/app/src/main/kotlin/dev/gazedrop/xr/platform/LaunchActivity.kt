package dev.gazedrop.xr.platform

import android.content.Intent
import android.os.Build
import android.os.Bundle
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.activity.result.contract.ActivityResultContracts
import com.pico.spatial.ui.platform.stub.SpatialLaunchActivity
import dev.gazedrop.xr.state.GazeDropController

class LaunchActivity : SpatialLaunchActivity(), ActivityBridge.Host {
    private var backCallback: OnBackInvokedCallback? = null

    private val openDocumentLauncher =
        registerForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            ActivityBridge.deliverPickedUri(uri)
        }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        ActivityBridge.attach(this)
        val controller = GazeDropController.getInstance(this)
        controller.startIfNeeded()
        controller.handleDeepLink(intent?.data)

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val cb = OnBackInvokedCallback {
                val handled = controller.handleSpatialBackAction()
                if (!handled) {
                    finish()
                }
            }
            backCallback = cb
            onBackInvokedDispatcher.registerOnBackInvokedCallback(
                OnBackInvokedDispatcher.PRIORITY_DEFAULT,
                cb,
            )
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        GazeDropController.getInstance(this).handleDeepLink(intent.data)
    }

    override fun onDestroy() {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            backCallback?.let { cb ->
                runCatching { onBackInvokedDispatcher.unregisterOnBackInvokedCallback(cb) }
            }
            backCallback = null
        }
        if (isFinishing) ActivityBridge.deliverPickedUri(null)
        ActivityBridge.detach(this)
        super.onDestroy()
    }

    override fun launchLocalFilePicker(): Boolean =
        runCatching { openDocumentLauncher.launch(arrayOf("*/*")) }.isSuccess
}
