package dev.gazedrop.xr.network

import java.io.ByteArrayOutputStream
import java.io.EOFException
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class IncomingProgressTest {
    @Test
    fun reportsOnlyBytesAlreadyCopiedToStaging() {
        val input = ByteArray(192 * 1024) { index -> (index % 217).toByte() }
        val staged = ByteArrayOutputStream()
        val readings = mutableListOf<Long>()
        FileTransferWire.copyAndHash(input.inputStream(), staged, input.size.toLong()) { count ->
            assertEquals(staged.size().toLong(), count)
            readings.add(count)
        }
        assertEquals(0L, readings.first())
        assertTrue(readings.any { it in 1 until input.size.toLong() })
        assertEquals(input.size.toLong(), readings.last())
        assertArrayEquals(input, staged.toByteArray())
    }

    @Test
    fun zeroLengthAndTruncatedUploadsNeverReportUnwrittenBytes() {
        val empty = mutableListOf<Long>()
        FileTransferWire.copyAndHash(byteArrayOf().inputStream(), ByteArrayOutputStream(), 0L, empty::add)
        assertEquals(listOf(0L), empty)
        val partial = mutableListOf<Long>()
        assertThrows(EOFException::class.java) {
            FileTransferWire.copyAndHash(byteArrayOf(4, 5).inputStream(), ByteArrayOutputStream(), 3L, partial::add)
        }
        assertEquals(listOf(0L, 2L), partial)
    }
}
