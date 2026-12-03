package dev.gazedrop.xr.network

import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import java.io.ByteArrayOutputStream
import java.io.EOFException
import java.io.IOException
import java.net.InetAddress
import java.nio.file.Files
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class FileTransferTest {
    @get:Rule
    val folder = TemporaryFolder()

    @Test
    fun unicodeFilenameSurvivesBothHeaders() {
        val name = "项目笔记 + 50% ~ 🎧.txt"
        val encoded = FileTransferWire.encodedName(name)
        assertTrue(encoded.all { it.code in 33..126 })
        assertTrue("%20%2B%20" in encoded)
        assertEquals(name, FileTransferWire.receivedName(encoded, "old.txt"))
        assertEquals("a+b.txt", FileTransferWire.receivedName("a+b.txt", null))
        assertEquals("old.txt", FileTransferWire.receivedName("%", "old.txt"))
        assertEquals("笔记.txt", FileTransferWire.receivedName("folder%2F%E7%AC%94%E8%AE%B0.txt", null))
    }

    @Test
    fun truncatedStreamAndUnsupportedReceiptsFail() {
        val bytes = "hello".toByteArray()
        val digest = X25519CyberSigil.sha256Hex(bytes)
        assertThrows(EOFException::class.java) {
            FileTransferWire.copyAndHash(bytes.inputStream(), ByteArrayOutputStream(), 6)
        }
        val receipt = buildJsonObject {
            put("transfer_id", "receipt-1")
            put("session_id", "session")
            put("status", "pending_approval")
            put("sha256", digest)
            put("bytes_sent", 5)
            put("total_bytes", 5)
            put("sha256_verified", true)
        }
        assertEquals("pending_approval", FileTransferWire.verifiedReceipt(receipt, digest, 5, "session").status)
        for (field in listOf("bytes_sent", "total_bytes", "sha256", "sha256_verified", "session_id")) {
            assertThrows(IOException::class.java) {
                FileTransferWire.verifiedReceipt(JsonObject(receipt - field), digest, 5, "session")
            }
        }
        assertThrows(IOException::class.java) { FileTransferWire.verifiedReceipt(receipt, digest, 4, "session") }
        assertThrows(IOException::class.java) {
            FileTransferWire.verifiedReceipt(receipt, X25519CyberSigil.sha256Hex(byteArrayOf()), 5, "session")
        }
    }

    @Test
    fun pairedFileWaitsForConsentAndRemainsRetryable() = runBlocking {
        val sender = IdentityCard(peerId = "sender", displayName = "测试头显")
        val receiver = IdentityCard(peerId = "receiver", displayName = "测试电脑")
        val staging = folder.newFolder("staging")
        val downloads = folder.newFolder("downloads")
        val name = "会议笔记 +1.txt"
        val original = downloads.resolve(name).apply { writeText("existing") }
        val incoming = LinkedBlockingQueue<InboxItem>()
        var available = false
        val server = LocalPeerReceiverServer(
            staging, { source, record ->
                if (!available) throw IOException("Volume temporarily unavailable")
                val destination = Files.createTempFile(downloads.toPath(), "new-", record.filename)
                Files.newOutputStream(destination).use { output -> source.inputStream().use { it.copyTo(output) } }
                destination.toString()
            }, { receiver }, {}, { incoming.add(it) },
        )
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val port = server.start(scope, 0, InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1)))
        val url = "http://127.0.0.1:$port"
        val client = GazeDropApiClient()
        try {
            assertTrue(client.performDirectX25519Handshake(url, sender, expectedPeerId = "different").isFailure)
            val session = client.performDirectX25519Handshake(url, sender, expectedPeerId = "receiver").getOrThrow()
            val another = client.performDirectX25519Handshake(url, sender, expectedPeerId = "receiver").getOrThrow()
            val bytes = "local fixture".toByteArray()
            suspend fun send(payload: ByteArray) = client.uploadStreamDirect(
                url, session, sender, name, "text/plain", "file", payload.size.toLong(),
                X25519CyberSigil.sha256Hex(payload), true, { payload.inputStream() }, { _, _, _ -> },
            ).getOrThrow()

            val uploaded = send(bytes)
            val item = incoming.poll(2, TimeUnit.SECONDS) ?: error("No receiver decision")
            assertEquals(item.id, uploaded.transferId)
            assertEquals(name, item.transfer?.filename)
            assertEquals(sender.displayName, item.sender.displayName)
            assertEquals("pending_approval", uploaded.status)
            assertTrue(client.fetchTransferReceipt(url, another, item.id).isFailure)
            assertNull(server.approveLocalFile(item.id))
            assertEquals("pending_approval", client.fetchTransferReceipt(url, session, item.id).getOrThrow().status)
            assertEquals(1, staging.listFiles()!!.size)
            available = true
            val saved = java.io.File(checkNotNull(server.approveLocalFile(item.id)))
            assertArrayEquals(bytes, saved.readBytes())
            assertEquals("existing", original.readText())
            assertNull(server.approveLocalFile(item.id))
            val completed = client.fetchTransferReceipt(url, session, item.id).getOrThrow()
            assertEquals("completed", completed.status)
            assertEquals("saved", completed.recipientDecision)
            assertTrue(completed.savedPath.isEmpty())
            assertTrue(staging.listFiles()!!.isEmpty())

            val empty = send(byteArrayOf())
            server.rejectLocalFile(empty.transferId)
            val declined = client.fetchTransferReceipt(url, session, empty.transferId).getOrThrow()
            assertEquals("rejected", declined.status)
            assertEquals("rejected", declined.recipientDecision)
            assertTrue(staging.listFiles()!!.isEmpty())
        } finally {
            server.stop()
            scope.cancel()
        }
    }
}
