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
import androidx.core.os.BundleCompat
import com.pico.spatial.ui.platform.stub.SpatialLaunchActivity
import dev.gazedrop.xr.network.GazeDropJsonCodec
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
            if (savedInstanceState.getBoolean("pendingSharedExcerpt")) handleLaunchIntent(intent)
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
        if (intent?.action == Intent.ACTION_SEND && !state.isUploading) {
            if (state.composingExcerpt) {
                // The system still owns the original share. Keep its text out of saved-instance storage.
                val original = intent?.let { explicitIntentShare(it, ::canReadSharedUri) as? ExplicitShare.Text }
                val matches = original?.let { GazeDropJsonCodec.previewExcerpt(it.value)?.first == state.excerptDraft.text } == true
                outState.putBoolean("pendingSharedExcerpt", matches && state.currentOutgoing == null)
            } else {
                outState.putParcelable("shareDraft", state.pickedFile?.uri)
            }
        }
        super.onSaveInstanceState(outState)
    }

    private fun handleLaunchIntent(intent: Intent?) {
        val controller = GazeDropController.getInstance(this)
        when (intent?.action) {
            Intent.ACTION_SEND -> when (val shared = explicitIntentShare(intent, ::canReadSharedUri)) {
                is ExplicitShare.File -> controller.prepareSharedFile(shared.uri)
                is ExplicitShare.Text -> controller.prepareSharedExcerpt(shared.value)
                null -> controller.reportInvalidShare()
            }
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
