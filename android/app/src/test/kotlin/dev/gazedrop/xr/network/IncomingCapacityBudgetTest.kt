package dev.gazedrop.xr.network

import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.IdentityCard
import java.net.InetAddress
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.MediaType.Companion.toMediaType
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

/**
 * T40: inbound staging capacity governance. The production budget is 64 entries / 2 GiB;
 * exhaustion must answer HTTP 507 `pending_storage_full` (explicit rejection, the accepted
 * alternative to oldest-entry reclamation), and undecided entries keep occupying the budget
 * until the receiver approves or rejects them.
 */
class IncomingCapacityBudgetTest {
    @get:Rule val folder = TemporaryFolder()
    private val loopback = InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1))
    private val jsonMedia = "application/octet-stream".toMediaType()

    @Test
    fun budgetConstantsMatchTheSpec() {
        assertEquals(64, IncomingFileStaging.DEFAULT_MAX_ENTRIES)
        assertEquals(2L shl 30, IncomingFileStaging.DEFAULT_MAX_BYTES)
    }

    @Test
    fun oversizedUploadGets507WithBudgetError() = runBlocking {
        val stagingDir = folder.newFolder("staging-byte")
        val staging = IncomingFileStaging(stagingDir, maxBytes = 16, maxEntries = 8)
        val server = LocalPeerReceiverServer(
            stagingDir, { _, _ -> error("no approval in this test") },
            { IdentityCard(peerId = "receiver", displayName = "Receiver") }, {}, {},
            staging = staging,
        )
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val port = requireNotNull(server.start(scope, 0, loopback))
        val target = "http://127.0.0.1:$port"
        val client = GazeDropApiClient()
        val raw = OkHttpClient()
        try {
            val session = client.performDirectX25519Handshake(
                target, IdentityCard(peerId = "sender", displayName = "Sender"), expectedPeerId = "receiver",
            ).getOrThrow()
            val body = "x".repeat(100).toByteArray()
            val request = Request.Builder().url("$target/api/v1/transfers/upload")
                .header("X-GazeDrop-Session", session.sessionId)
                .header("Authorization", "Bearer ${session.sessionToken}")
                .header("X-GazeDrop-Filename", "budget.txt")
                .header("X-GazeDrop-Filename-UTF8", FileTransferWire.encodedName("budget.txt"))
                .header("X-GazeDrop-Mime", "text/plain")
                .header("X-GazeDrop-Size", body.size.toString())
                .header("X-GazeDrop-SHA256", X25519CyberSigil.sha256Hex(body))
                .header("X-GazeDrop-Kind", "file")
                .post(body.toRequestBody(jsonMedia))
                .build()
            raw.newCall(request).execute().use { response ->
                assertEquals(507, response.code)
                assertTrue(response.body!!.string().contains("pending_storage_full"))
            }
        } finally {
            server.stop()
            scope.cancel()
        }
    }

    @Test
    fun undecidedEntriesFillTheEntryBudgetAndFurtherUploadsGet507() = runBlocking {
        val stagingDir = folder.newFolder("staging-entries")
        val inbox = LinkedBlockingQueue<dev.gazedrop.xr.model.InboxItem>()
        val staging = IncomingFileStaging(stagingDir, maxBytes = 64, maxEntries = 1)
        val server = LocalPeerReceiverServer(
            stagingDir, { _, _ -> error("no approval in this test") },
            { IdentityCard(peerId = "receiver", displayName = "Receiver") },
            {}, { inbox.add(it) }, staging = staging,
        )
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val port = requireNotNull(server.start(scope, 0, loopback))
        val target = "http://127.0.0.1:$port"
        val client = GazeDropApiClient()
        val sender = IdentityCard(peerId = "sender", displayName = "Sender")
        try {
            val session = client.performDirectX25519Handshake(target, sender, expectedPeerId = "receiver").getOrThrow()
            val first = "first".toByteArray()
            val uploaded = client.uploadStreamDirect(
                target, session, sender, "first.txt", "text/plain", "file", first.size.toLong(),
                X25519CyberSigil.sha256Hex(first), true, { first.inputStream() }, { _, _, _ -> },
            ).getOrThrow()
            assertEquals("pending_approval", uploaded.status)
            val item = inbox.poll(2, TimeUnit.SECONDS) ?: error("first consent item missing")
            assertEquals(uploaded.transferId, item.id)

            val second = "second".toByteArray()
            val failure = client.uploadStreamDirect(
                target, session, sender, "second.txt", "text/plain", "file", second.size.toLong(),
                X25519CyberSigil.sha256Hex(second), true, { second.inputStream() }, { _, _, _ -> },
            )
            assertTrue("second upload must be rejected by the entry budget, got $failure", failure.isFailure)
            assertTrue(failure.exceptionOrNull()?.message.orEmpty().contains("507"))
            // The undecided first entry still occupies the single slot and its staged file remains.
            assertEquals(1, stagingDir.listFiles()?.size)
        } finally {
            server.stop()
            scope.cancel()
        }
    }
}
