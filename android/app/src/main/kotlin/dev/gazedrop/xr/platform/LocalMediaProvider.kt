package dev.gazedrop.xr.platform

import android.content.ClipboardManager
import android.content.ContentUris
import android.content.Context
import android.net.Uri
import android.os.Environment
import android.provider.MediaStore
import android.provider.OpenableColumns
import dev.gazedrop.xr.model.LocalScreenshotItem
import dev.gazedrop.xr.model.PickedLocalFile
import java.io.File
import java.io.InputStream
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * Reads REAL local files, Space Pro screenshots (`/sdcard/Pictures/Screenshots`, `MediaStore`),
 * and Android clipboard text. Zero fake hardcoded demo files.
 */
class LocalMediaProvider(private val context: Context) {
    private val appContext = context.applicationContext

    suspend fun loadRecentScreenshots(limit: Int = 12): List<LocalScreenshotItem> =
        withContext(Dispatchers.IO) {
            val fromMediaStore = queryMediaStoreScreenshots(limit)
            if (fromMediaStore.isNotEmpty()) return@withContext fromMediaStore
            scanScreenshotDirectories(limit)
        }

    fun readClipboardText(): String {
        val cm = appContext.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager ?: return ""
        val clip = runCatching { cm.primaryClip }.getOrNull() ?: return ""
        if (clip.itemCount <= 0) return ""
        return runCatching { clip.getItemAt(0).coerceToText(appContext)?.toString().orEmpty() }.getOrDefault("")
    }

    fun describePickedUri(uri: Uri): PickedLocalFile? = runCatching {
        val cr = appContext.contentResolver
        var displayName = uri.lastPathSegment?.substringAfterLast('/') ?: "beam-file"
        var size = -1L
        cr.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { cursor ->
            if (cursor.moveToFirst()) {
                val nameIdx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                val sizeIdx = cursor.getColumnIndex(OpenableColumns.SIZE)
                if (nameIdx >= 0 && !cursor.isNull(nameIdx)) displayName = cursor.getString(nameIdx)
                if (sizeIdx >= 0 && !cursor.isNull(sizeIdx)) size = cursor.getLong(sizeIdx)
            }
        }
        val mime = cr.getType(uri) ?: guessMimeFromName(displayName)
        PickedLocalFile(
            displayName = displayName,
            mimeType = mime,
            sizeBytes = size.coerceAtLeast(0L),
            uri = uri,
        )
    }.getOrNull()

    fun openScreenshotStream(item: LocalScreenshotItem): InputStream? = runCatching {
        when {
            item.contentUri != null -> appContext.contentResolver.openInputStream(item.contentUri)
            !item.filePath.isNullOrBlank() -> File(item.filePath).inputStream()
            else -> null
        }
    }.getOrNull()

    fun openUriStream(uri: Uri): InputStream? = runCatching {
        appContext.contentResolver.openInputStream(uri)
    }.getOrNull()

    private fun queryMediaStoreScreenshots(limit: Int): List<LocalScreenshotItem> = runCatching {
        val out = ArrayList<LocalScreenshotItem>()
        val projection = arrayOf(
            MediaStore.Images.Media._ID,
            MediaStore.Images.Media.DISPLAY_NAME,
            MediaStore.Images.Media.MIME_TYPE,
            MediaStore.Images.Media.SIZE,
            MediaStore.Images.Media.DATE_MODIFIED,
        )
        val sortOrder = "${MediaStore.Images.Media.DATE_MODIFIED} DESC"
        appContext.contentResolver.query(
            MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
            projection,
            null,
            null,
            sortOrder,
        )?.use { c ->
            val idCol = c.getColumnIndexOrThrow(MediaStore.Images.Media._ID)
            val nameCol = c.getColumnIndexOrThrow(MediaStore.Images.Media.DISPLAY_NAME)
            val mimeCol = c.getColumnIndexOrThrow(MediaStore.Images.Media.MIME_TYPE)
            val sizeCol = c.getColumnIndexOrThrow(MediaStore.Images.Media.SIZE)
            val modCol = c.getColumnIndexOrThrow(MediaStore.Images.Media.DATE_MODIFIED)

            while (c.moveToNext() && out.size < limit) {
                val id = c.getLong(idCol)
                val name = c.getString(nameCol) ?: "screenshot_$id.png"
                val mime = c.getString(mimeCol) ?: guessMimeFromName(name)
                val size = c.getLong(sizeCol)
                val mod = c.getLong(modCol)
                if (size <= 0L) continue
                val uri = ContentUris.withAppendedId(MediaStore.Images.Media.EXTERNAL_CONTENT_URI, id)
                out.add(
                    LocalScreenshotItem(
                        id = "ms-$id",
                        displayName = name,
                        mimeType = mime,
                        sizeBytes = size,
                        contentUri = uri,
                        modifiedEpochSec = mod,
                    ),
                )
            }
        }
        out
    }.getOrDefault(emptyList())

    private fun scanScreenshotDirectories(limit: Int): List<LocalScreenshotItem> {
        val dirs = listOf(
            File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES), "Screenshots"),
            File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DCIM), "Screenshots"),
            Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_PICTURES),
        )
        val files = dirs
            .filter { it.exists() && it.isDirectory && it.canRead() }
            .flatMap { dir ->
                dir.listFiles()?.filter { f ->
                    f.isFile && f.length() > 0L && (
                        f.name.endsWith(".png", ignoreCase = true) ||
                            f.name.endsWith(".jpg", ignoreCase = true) ||
                            f.name.endsWith(".jpeg", ignoreCase = true) ||
                            f.name.endsWith(".webp", ignoreCase = true)
                        )
                }.orEmpty()
            }
            .distinctBy { it.absolutePath }
            .sortedByDescending { it.lastModified() }
            .take(limit)

        return files.map { f ->
            LocalScreenshotItem(
                id = "fs-${f.absolutePath.hashCode()}",
                displayName = f.name,
                mimeType = guessMimeFromName(f.name),
                sizeBytes = f.length(),
                filePath = f.absolutePath,
                modifiedEpochSec = f.lastModified() / 1000L,
            )
        }
    }

    private fun guessMimeFromName(name: String): String = when (name.substringAfterLast('.', "").lowercase()) {
        "png" -> "image/png"
        "jpg", "jpeg" -> "image/jpeg"
        "webp" -> "image/webp"
        "mp4" -> "video/mp4"
        "json" -> "application/json"
        "txt", "md", "log" -> "text/plain"
        "pdf" -> "application/pdf"
        else -> "application/octet-stream"
    }
}
