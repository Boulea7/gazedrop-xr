package dev.gazedrop.xr.state

import dev.gazedrop.xr.model.EXCERPT_LIMIT
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.network.GazeDropJsonCodec
import java.io.File
import java.io.IOException
import java.nio.ByteBuffer
import java.nio.file.Files
import java.nio.file.LinkOption.NOFOLLOW_LINKS
import java.nio.file.attribute.BasicFileAttributes
import java.time.Duration
import java.time.Instant
import java.util.PriorityQueue

internal data class SavedExcerptEntry(val id: String, val modifiedAt: Long, val size: Int, val title: String = "")
internal data class SavedExcerptPage(val entries: List<SavedExcerptEntry>, val next: SavedExcerptEntry?)

private val localExcerptId = Regex("hd-[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}")
private val newestFirst = compareByDescending<SavedExcerptEntry> { it.modifiedAt }.thenBy { it.id }
private const val pageSize = 20

private fun excerptFolder(filesDir: File, create: Boolean): File? {
    val parent = File(filesDir, "gazedrop_inbox")
    val folder = File(parent, "excerpts")
    for (directory in listOf(parent, folder)) {
        if (create && !directory.exists()) directory.mkdir()
        if (!Files.isDirectory(directory.toPath(), NOFOLLOW_LINKS)) return null
    }
    return folder
}

internal fun readAcceptedExcerpt(filesDir: File, inboxId: String): String? {
    if (!localExcerptId.matches(inboxId)) return null
    val directory = excerptFolder(filesDir, create = false) ?: return null
    val path = File(directory, "$inboxId.txt").toPath()
    return try {
        val info = Files.readAttributes(path, BasicFileAttributes::class.java, NOFOLLOW_LINKS)
        if (!info.isRegularFile || info.size() !in 1..EXCERPT_LIMIT.toLong()) return null
        val buffer = ByteArray(EXCERPT_LIMIT + 1)
        var size = 0
        Files.newInputStream(path, NOFOLLOW_LINKS).use { stream ->
            while (size < buffer.size) {
                val n = stream.read(buffer, size, buffer.size - size)
                if (n <= 0) break
                size += n
            }
        }
        if (size.toLong() != info.size()) return null
        Charsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(buffer, 0, size)).toString()
            .takeIf(GazeDropJsonCodec::validateExcerpt)
    } catch (_: IOException) {
        null
    }
}

internal fun savedExcerptPage(filesDir: File, before: SavedExcerptEntry? = null): SavedExcerptPage {
    val folder = excerptFolder(filesDir, create = false) ?: return SavedExcerptPage(emptyList(), null)
    val latest = PriorityQueue(newestFirst.reversed())
    Files.newDirectoryStream(folder.toPath(), "*.txt").use { paths ->
        for (path in paths) {
            val id = path.fileName.toString().removeSuffix(".txt")
            if (!localExcerptId.matches(id)) continue
            val info = runCatching { Files.readAttributes(path, BasicFileAttributes::class.java, NOFOLLOW_LINKS) }.getOrNull() ?: continue
            if (!info.isRegularFile || info.size() !in 1..EXCERPT_LIMIT.toLong()) continue
            val entry = SavedExcerptEntry(id, info.lastModifiedTime().toMillis(), info.size().toInt())
            if (before != null && newestFirst.compare(entry, before) <= 0) continue
            latest.add(entry)
            if (latest.size > pageSize + 1) latest.remove()
        }
    }
    val sorted = latest.sortedWith(newestFirst)
    val page = sorted.take(pageSize)
    val entries = page.mapNotNull { entry ->
        val sample = readAcceptedExcerpt(filesDir, entry.id) ?: return@mapNotNull null
        val firstLine = sample.lineSequence().map(String::trim).firstOrNull { it.isNotEmpty() }.orEmpty()
        val end = firstLine.offsetByCodePoints(0, minOf(firstLine.codePointCount(0, firstLine.length), 40))
        entry.copy(title = firstLine.take(end))
    }
    return SavedExcerptPage(entries, page.lastOrNull()?.takeIf { sorted.size > pageSize })
}

internal fun writeAcceptedExcerpt(filesDir: File, inboxId: String, text: String): String {
    require(localExcerptId.matches(inboxId) && GazeDropJsonCodec.validateExcerpt(text))
    val dir = excerptFolder(filesDir, create = true) ?: throw IOException("Excerpt folder unavailable")
    val destination = File(dir, "$inboxId.txt")
    if (destination.exists()) {
        if (readAcceptedExcerpt(filesDir, inboxId) == text) return destination.absolutePath
        throw IOException("Another excerpt already uses that name")
    }
    val temporary = File.createTempFile("excerpt-", ".pending", dir)
    try {
        temporary.outputStream().use { stream ->
            stream.write(text.toByteArray(Charsets.UTF_8))
            stream.fd.sync()
        }
        // move without REPLACE_EXISTING, preserving other items on a naming collision.
        Files.move(temporary.toPath(), destination.toPath())
        return destination.absolutePath
    } finally {
        temporary.delete()
    }
}

internal fun List<InboxItem>.pruneExcerptRows(now: Instant): List<InboxItem> = filter { item ->
    if (item.kind != "text_excerpt") return@filter true
    val pending = item.status == "pending_approval"
    val time = runCatching { Instant.parse(if (pending) item.receivedAt else item.decidedAt) }.getOrNull()
    time != null && time.isAfter(now.minus(if (pending) Duration.ofHours(24) else Duration.ofHours(1)))
}
