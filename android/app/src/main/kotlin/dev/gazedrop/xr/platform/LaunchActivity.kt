package dev.gazedrop.xr.platform

import android.Manifest
import android.content.Intent
import android.content.pm.PackageManager
import android.os.Build
import android.os.Bundle
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.content.ContextCompat
import com.pico.spatial.ui.platform.stub.SpatialLaunchActivity
import dev.gazedrop.xr.state.GazeDropController

/**
 * Spatial entry Activity handling:
 * - Deep link handoff `gazedrop://beam?peer=...&host=...&name=...&kind=...` from NetSight MR
 * - Real Android Storage Access Framework (`OpenDocument`) local file picking
 * - Real Camera frame capture (`TakePicturePreview`) for Kiroshi Optical Object Scan
 * - Runtime media/camera permission requests
 * - 6DoF controller Y/B Back interception via `OnBackInvokedCallback` (dismiss overlays / unlock before exiting)
 */
class LaunchActivity : SpatialLaunchActivity(), ActivityBridge.Host {
    private var backCallback: OnBackInvokedCallback? = null

    private val openDocumentLauncher =
        registerForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
            ActivityBridge.deliverPickedUri(uri)
        }

    private val cameraSnapshotLauncher =
        registerForActivityResult(ActivityResultContracts.TakePicturePreview()) { bitmap ->
            ActivityBridge.deliverCameraBitmap(bitmap)
        }

    private val permissionsLauncher =
        registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
            GazeDropController.getInstance(this).refreshLocalMedia()
        }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        ActivityBridge.attach(this)
        val controller = GazeDropController.getInstance(this)
        controller.startIfNeeded()
        controller.handleDeepLink(intent?.data)
        requestRuntimePermissionsIfNeeded()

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
        ActivityBridge.detach(this)
        super.onDestroy()
    }

    override fun launchLocalFilePicker() {
        runCatching {
            openDocumentLauncher.launch(arrayOf("*/*"))
        }
    }

    override fun launchCameraSnapshotForScan() {
        runCatching {
            cameraSnapshotLauncher.launch(null)
        }
    }

    override fun requestRuntimePermissionsIfNeeded() {
        val needed = buildList {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                if (ContextCompat.checkSelfPermission(this@LaunchActivity, Manifest.permission.READ_MEDIA_IMAGES)
                    != PackageManager.PERMISSION_GRANTED
                ) {
                    add(Manifest.permission.READ_MEDIA_IMAGES)
                }
            } else {
                if (ContextCompat.checkSelfPermission(this@LaunchActivity, Manifest.permission.READ_EXTERNAL_STORAGE)
                    != PackageManager.PERMISSION_GRANTED
                ) {
                    add(Manifest.permission.READ_EXTERNAL_STORAGE)
                }
            }
            if (ContextCompat.checkSelfPermission(this@LaunchActivity, Manifest.permission.CAMERA)
                != PackageManager.PERMISSION_GRANTED
            ) {
                add(Manifest.permission.CAMERA)
            }
        }
        if (needed.isNotEmpty()) {
            runCatching { permissionsLauncher.launch(needed.toTypedArray()) }
        }
    }
}
