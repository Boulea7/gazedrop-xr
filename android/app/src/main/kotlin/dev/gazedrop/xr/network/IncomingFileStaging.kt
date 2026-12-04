package dev.gazedrop.xr.network

import java.io.File
import java.nio.file.Files
import java.nio.file.LinkOption
import java.util.UUID
import java.util.concurrent.TimeUnit

/** Reservations cover simultaneous uploads and verified files still waiting for a decision. */
internal class IncomingFileStaging(
    private val directory: File,
    private val maxBytes: Long = DEFAULT_MAX_BYTES,
    private val maxEntries: Int = DEFAULT_MAX_ENTRIES,
) {
    private val reservations = mutableMapOf<File, Long>()
    private val managedName = Regex("incoming-[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}\\.part")

    companion object {
        /** T40 capacity budget: at most 64 undecided/in-flight inbound entries. */
        internal const val DEFAULT_MAX_ENTRIES = 64

        /** T40 capacity budget: at most 2 GiB of staged inbound bytes. */
        internal const val DEFAULT_MAX_BYTES: Long = 2L shl 30
    }

    @Synchronized
    fun reserve(size: Long): File? {
        if (size !in 0L..maxBytes || (!directory.isDirectory && !directory.mkdirs())) return null
        val files = directory.listFiles() ?: return null
        val cutoff = System.currentTimeMillis() - TimeUnit.DAYS.toMillis(1)
        var orphanBytes = 0L
        var orphanCount = 0
        for (file in files) {
            if (file in reservations || !managedName.matches(file.name) ||
                !Files.isRegularFile(file.toPath(), LinkOption.NOFOLLOW_LINKS)) continue
            // Only our own unreferenced partial files can expire. A live receiver decision never expires here.
            if (file.lastModified() < cutoff && file.delete()) continue
            orphanBytes += file.length()
            orphanCount++
        }
        val promised = reservations.entries.sumOf { (file, capacity) -> (capacity - file.length()).coerceAtLeast(0) }
        if (reservations.size + orphanCount >= maxEntries ||
            size > maxBytes - reservations.values.sum() - orphanBytes ||
            size > directory.usableSpace - promised - (64L shl 20)
        ) return null

        val file = File(directory, "incoming-${UUID.randomUUID()}.part")
        if (!file.createNewFile()) return null
        reservations[file] = size
        return file
    }

    @Synchronized
    fun discard(file: File) {
        if (reservations.remove(file) != null) file.delete()
    }
}
