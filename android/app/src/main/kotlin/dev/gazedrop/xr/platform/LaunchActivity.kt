package dev.gazedrop.xr.platform

import android.content.ContentResolver
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.Process
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.content.IntentCompat
import androidx.core.os.BundleCompat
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
        if (savedInstanceState == null || intent?.action != Intent.ACTION_SEND) {
            handleLaunchIntent(intent)
        } else if (controller.state.value.systemShareRevision == 0L) {
            BundleCompat.getParcelable(savedInstanceState, "shareDraft", Uri::class.java)?.let {
                controller.prepareSharedFile(it.takeIf(::canReadSharedUri))
            }
        }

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
        handleLaunchIntent(intent)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        val state = GazeDropController.getInstance(this).state.value
        if (intent?.action == Intent.ACTION_SEND && !state.beamArc.active) {
            outState.putParcelable("shareDraft", state.pickedFile?.uri)
        }
        super.onSaveInstanceState(outState)
    }

    private fun handleLaunchIntent(intent: Intent?) {
        val controller = GazeDropController.getInstance(this)
        when (intent?.action) {
            Intent.ACTION_SEND -> controller.prepareSharedFile(runCatching {
                val stream = IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java)
                val clip = intent.clipData
                if (clip != null && clip.itemCount != 1) return@runCatching null
                val attached = clip?.getItemAt(0)?.uri
                if (stream != null && attached != null && stream != attached) return@runCatching null
                (stream ?: attached)?.takeIf(::canReadSharedUri)
            }.getOrNull())
            else -> controller.handleDeepLink(intent?.data)
        }
    }

    private fun canReadSharedUri(uri: Uri): Boolean =
        uri.scheme == ContentResolver.SCHEME_CONTENT && !uri.authority.isNullOrBlank() &&
            checkUriPermission(uri, Process.myPid(), Process.myUid(), Intent.FLAG_GRANT_READ_URI_PERMISSION) ==
                PackageManager.PERMISSION_GRANTED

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
