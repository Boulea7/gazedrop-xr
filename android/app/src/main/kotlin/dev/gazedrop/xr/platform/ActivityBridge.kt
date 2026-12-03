package dev.gazedrop.xr.platform

import android.net.Uri
import java.lang.ref.WeakReference

object ActivityBridge {
    interface Host {
        fun launchLocalFilePicker(): Boolean
    }

    private var hostRef: WeakReference<Host>? = null
    private var onFilePicked: ((Uri?) -> Unit)? = null

    fun attach(host: Host) { hostRef = WeakReference(host) }

    fun detach(host: Host) {
        if (hostRef?.get() === host) hostRef = null
    }

    fun requestFilePick(callback: (Uri?) -> Unit): Boolean {
        val host = hostRef?.get() ?: return false
        if (onFilePicked != null) return false
        onFilePicked = callback
        val launched = host.launchLocalFilePicker()
        if (!launched) onFilePicked = null
        return launched
    }

    fun deliverPickedUri(uri: Uri?) {
        val callback = onFilePicked
        onFilePicked = null
        callback?.invoke(uri)
    }
}
