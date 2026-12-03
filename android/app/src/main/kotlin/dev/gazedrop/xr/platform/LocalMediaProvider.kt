package dev.gazedrop.xr.platform

import android.content.ContentResolver
import android.content.Context
import android.content.res.AssetFileDescriptor
import android.graphics.Bitmap
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.CancellationSignal
import android.provider.OpenableColumns
import android.webkit.MimeTypeMap
import dev.gazedrop.xr.model.PickedLocalFile
import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream
import java.util.Locale
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import kotlin.math.roundToInt

class LocalMediaProvider(context: Context) {
    private val resolver = context.applicationContext.contentResolver

    fun describePickedUri(uri: Uri): PickedLocalFile? {
        if (uri.scheme != ContentResolver.SCHEME_CONTENT) return null
        return runCatching {
            var name = uri.lastPathSegment?.substringAfterLast('/') ?: "file"
            var size = -1L
            val columns = arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE)
            resolver.query(uri, columns, null, null, null)?.use { cursor ->
                if (cursor.moveToFirst()) {
                    val nameIndex = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                    val sizeIndex = cursor.getColumnIndex(OpenableColumns.SIZE)
                    if (nameIndex >= 0 && !cursor.isNull(nameIndex)) name = cursor.getString(nameIndex)
                    if (sizeIndex >= 0 && !cursor.isNull(sizeIndex)) size = cursor.getLong(sizeIndex)
                }
            }
            val mime = resolver.getType(uri)?.takeUnless { it == "application/octet-stream" }
                ?: MimeTypeMap.getSingleton().getMimeTypeFromExtension(name.substringAfterLast('.', "").lowercase(Locale.ROOT))
                ?: "application/octet-stream"
            PickedLocalFile(name, mime, size, uri)
        }.getOrNull()
    }

    fun openUriStream(uri: Uri): InputStream? {
        if (uri.scheme != ContentResolver.SCHEME_CONTENT) return null
        return runCatching { resolver.openInputStream(uri) }.getOrNull()
    }
}

private const val MAX_ENCODED_BYTES = 16 * 1024 * 1024
private const val MAX_STREAM_BYTES = 8 * 1024 * 1024

internal fun previewDimensions(width: Int, height: Int, requestedEdge: Int): Pair<Int, Int>? {
    if (width !in 1..32768 || height !in 1..32768 || width.toLong() * height > 80_000_000L || requestedEdge < 1) return null
    val longest = maxOf(width, height)
    val edge = minOf(longest, requestedEdge, 1536)
    return Pair(
        (width.toDouble() * edge / longest).roundToInt().coerceAtLeast(1),
        (height.toDouble() * edge / longest).roundToInt().coerceAtLeast(1),
    )
}

suspend fun loadPickedPreview(context: Context, file: PickedLocalFile, maxEdge: Int): Bitmap? {
    if (file.uri.scheme != ContentResolver.SCHEME_CONTENT || !file.mimeType.startsWith("image/", ignoreCase = true) ||
        file.sizeBytes > MAX_ENCODED_BYTES || maxEdge < 1
    ) return null

    val resolver = context.applicationContext.contentResolver
    return withContext(Dispatchers.IO) {
        suspendCancellableCoroutine { continuation ->
            val cancel = CancellationSignal()
            val opened = AtomicReference<AssetFileDescriptor?>()
            continuation.invokeOnCancellation {
                cancel.cancel()
                runCatching { opened.getAndSet(null)?.close() }
            }
            val bitmap = try {
                val descriptor = resolver.openAssetFileDescriptor(file.uri, "r", cancel)
                    ?: throw IOException("Selected image unavailable")
                val bytes = descriptor.use {
                    opened.set(it)
                    cancel.throwIfCanceled()
                    it.createInputStream().use { input -> readPreviewBytes(input, descriptor.length, cancel) }
                }
                opened.set(null)
                cancel.throwIfCanceled()
                // ImageDecoder applies encoded orientation (including mirrored EXIF transforms).
                ImageDecoder.decodeBitmap(ImageDecoder.createSource(bytes)) { decoder, info, _ ->
                    cancel.throwIfCanceled()
                    val target = previewDimensions(info.size.width, info.size.height, maxEdge)
                        ?: throw IOException("Image dimensions exceed preview limits")
                    decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                    decoder.setTargetSize(target.first, target.second)
                }
            } catch (_: Exception) {
                null
            } catch (_: OutOfMemoryError) {
                null
            } finally {
                opened.set(null)
            }
            continuation.resume(bitmap) { _, unused, _ -> unused?.recycle() }
        }
    }
}

private fun readPreviewBytes(input: InputStream, length: Long, cancel: CancellationSignal): ByteArray {
    if (length == 0L || length > MAX_ENCODED_BYTES) throw IOException("Image exceeds preview limit")
    if (length > 0) {
        val bytes = ByteArray(length.toInt())
        var offset = 0
        while (offset < bytes.size) {
            cancel.throwIfCanceled()
            val count = input.read(bytes, offset, minOf(64 * 1024, bytes.size - offset))
            if (count <= 0) throw IOException("Incomplete image")
            offset += count
        }
        return bytes
    }

    // A pipe-backed document may have no known length. Bound the stream before native decoding.
    val buffer = ByteArray(32 * 1024)
    val bytes = ByteArrayOutputStream()
    while (true) {
        cancel.throwIfCanceled()
        val count = input.read(buffer)
        if (count < 0) break
        if (count == 0 || bytes.size() + count > MAX_STREAM_BYTES) throw IOException("Image exceeds streaming preview limit")
        bytes.write(buffer, 0, count)
    }
    return bytes.toByteArray()
}
