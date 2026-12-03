package dev.gazedrop.xr.platform

import android.graphics.Bitmap
import android.net.Uri
import java.lang.ref.WeakReference

/**
 * Weak-reference bridge between Compose Spatial UI buttons and `LaunchActivity`'s
 * `ActivityResultContracts.OpenDocument`, `TakePicturePreview` (Kiroshi Optical Scan),
 * and runtime permission requests.
 */
object ActivityBridge {
    interface Host {
        fun launchLocalFilePicker()
        fun launchCameraSnapshotForScan()
        fun requestRuntimePermissionsIfNeeded()
    }

    private var hostRef: WeakReference<Host>? = null
    private var onFilePickedCallback: ((Uri) -> Unit)? = null
    private var onSnapshotCapturedCallback: ((Bitmap) -> Unit)? = null

    fun attach(host: Host) {
        hostRef = WeakReference(host)
    }

    fun detach(host: Host) {
        if (hostRef?.get() === host) {
            hostRef = null
        }
    }

    fun requestFilePick(onPicked: (Uri) -> Unit): Boolean {
        onFilePickedCallback = onPicked
        val host = hostRef?.get() ?: return false
        host.launchLocalFilePicker()
        return true
    }

    fun requestCameraSnapshot(onCaptured: (Bitmap) -> Unit): Boolean {
        onSnapshotCapturedCallback = onCaptured
        val host = hostRef?.get() ?: return false
        host.launchCameraSnapshotForScan()
        return true
    }

    fun requestPermissions(): Boolean {
        val host = hostRef?.get() ?: return false
        host.requestRuntimePermissionsIfNeeded()
        return true
    }

    fun deliverPickedUri(uri: Uri?) {
        if (uri != null) {
            onFilePickedCallback?.invoke(uri)
        }
        onFilePickedCallback = null
    }

    fun deliverCameraBitmap(bitmap: Bitmap?) {
        if (bitmap != null) {
            onSnapshotCapturedCallback?.invoke(bitmap)
        }
        onSnapshotCapturedCallback = null
    }
}
