package dev.gazedrop.xr.platform

import android.content.Intent
import android.net.Uri
import androidx.core.content.IntentCompat
import dev.gazedrop.xr.model.EXCERPT_LIMIT

internal sealed interface ExplicitShare<out T> {
    data class File<T>(val uri: T) : ExplicitShare<T>
    data class Text(val value: String) : ExplicitShare<Nothing>
}

internal fun explicitIntentShare(intent: Intent, canRead: (Uri) -> Boolean): ExplicitShare<Uri>? = runCatching {
    if (intent.action != Intent.ACTION_SEND) return@runCatching null
    val stream = IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java)
    val clip = intent.clipData
    if (clip != null && clip.itemCount != 1) return@runCatching null
    val item = clip?.getItemAt(0)
    if (item?.intent != null) return@runCatching null
    explicitShare(intent.type, stream, item?.uri, intent.getCharSequenceExtra(Intent.EXTRA_TEXT),
        item?.text, clip?.itemCount ?: 0, canRead)
}.getOrNull()

internal fun <T : Any> explicitShare(
    mime: String?, stream: T?, attached: T?, extraText: CharSequence?, clipText: CharSequence?,
    clipCount: Int, canRead: (T) -> Boolean,
): ExplicitShare<T>? {
    if (clipCount !in 0..1 || (stream != null && attached != null && stream != attached)) return null
    val uri = stream ?: attached
    if (uri != null) return uri.takeIf(canRead)?.let { ExplicitShare.File(it) }
    if (!mime?.substringBefore(';')?.trim().equals("text/plain", ignoreCase = true)) return null
    if ((extraText?.length ?: 0) > EXCERPT_LIMIT || (clipText?.length ?: 0) > EXCERPT_LIMIT) return null
    val text = (extraText ?: clipText)?.toString() ?: return null
    if (clipText != null && !text.contentEquals(clipText)) return null
    return ExplicitShare.Text(text)
}
