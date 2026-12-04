package dev.gazedrop.xr.network

import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.TransferRecord
import java.io.File
import java.net.InetAddress
import java.nio.file.Files
import java.time.Instant
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.OkHttpClient
import okhttp3.Request
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

/**
 * T03 / G1 Android side: the receiver's file receipt and the late approval survive the pairing
 * TTL (default 900s, hard clamp 3600s). Decisions stay queryable for the 24h retention window
 * with the same session-token proof; only the retention boundary drops them.
 */
class ReceiverDecisionRetentionTest {
    @get:Rule val folder = TemporaryFolder()

    private val loopback = InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1))

    private data class Harness(
        val server: LocalPeerReceiverServer,
        val scope: CoroutineScope,
        val target: String,
    )

    private fun startServer(clock: AtomicReference<Instant>, publish: (File, TransferRecord) -> String): Harness {
        val staging = folder.newFolder("staging")
        val server = LocalPeerReceiverServer(
            staging,
            publish,
            { IdentityCard(peerId = "receiver", displayName = "测试电脑") },
            {},
            {},
            clock = clock::get,
        )
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val port = requireNotNull(server.start(scope, 0, loopback))
        return Harness(server, scope, "http://127.0.0.1:$port")
    }

    @Test
    fun receiptAndLateApprovalSurvivePairingTtlAndRemainAuthenticated() = runBlocking {
        assertEquals(24L * 60 * 60, LocalPeerReceiverServer.RECEIPT_RETENTION_SECONDS)
        val start = Instant.now()
        val clock = AtomicReference(start)
        val downloads = folder.newFolder("downloads")
        val published = mutableListOf<File>()
        val harness = startServer(clock) { source, record ->
            val destination = Files.createTempFile(downloads.toPath(), "published-", record.filename)
            Files.newOutputStream(destination).use { out -> source.inputStream().use { it.copyTo(out) } }
            published += destination.toFile()
            destination.toString()
        }
        val client = GazeDropApiClient()
        val raw = OkHttpClient()
        val sender = IdentityCard(peerId = "sender", displayName = "测试头显")
        try {
            val session = client.performDirectX25519Handshake(harness.target, sender, expectedPeerId = "receiver").getOrThrow()
            val payload = "慢决策场景：接收方在配对过期 15 分钟后才点保存。".toByteArray(Charsets.UTF_8)
            val uploaded = client.uploadStreamDirect(
                harness.target, session, sender, "慢决策.txt", "text/plain", "file", payload.size.toLong(),
                X25519CyberSigil.sha256Hex(payload), true, { payload.inputStream() }, { _, _, _ -> },
            ).getOrThrow()
            val itemId = uploaded.transferId
            assertEquals("pending_approval", uploaded.status)

            // Advance well past the 900s pairing TTL but inside the 24h receipt window.
            clock.set(start.plusSeconds(901))
            // Any inbound request runs pruneExpiredSessions(); the old behaviour deleted the
            // session and every receipt keyed by it here.
            raw.newCall(Request.Builder().url("${harness.target}/api/v1/health").get().build()).execute().use {
                assertEquals(200, it.code)
            }

            // The receiver's late approval still publishes the staged bytes to Downloads.
            val location = harness.server.approveLocalFile(itemId)
            assertNotNull("late approval must publish", location)
            assertEquals(1, published.size)
            assertArrayEquals(payload, published.single().readBytes())

            // The sender can still read the saved decision with the original session token.
            val completed = client.fetchTransferReceipt(harness.target, session, itemId).getOrThrow()
            assertEquals("completed", completed.status)
            assertEquals("saved", completed.recipientDecision)

            // Raw wire check of the retained-auth path and its negative cases.
            fun rawReceipt(token: String?, sessionId: String = session.sessionId): Pair<Int, String> {
                val builder = Request.Builder().url("${harness.target}/api/v1/transfers/$itemId/receipt")
                    .header("X-GazeDrop-Session", sessionId)
                if (token != null) builder.header("Authorization", "Bearer $token")
                return raw.newCall(builder.build()).execute().use { it.code to it.body!!.string() }
            }
            val (code, body) = rawReceipt(session.sessionToken)
            assertEquals(200, code)
            val json = GazeDropJsonCodec.json.parseToJsonElement(body).jsonObject
            assertEquals("completed", json["status"]!!.jsonPrimitive.content)
            assertEquals("saved", json["recipient_decision"]!!.jsonPrimitive.content)

            assertEquals(403, rawReceipt("not-the-session-token").first)
            assertEquals(403, rawReceipt(null).first)
            assertEquals(403, rawReceipt(session.sessionToken, sessionId = "gd-other-session").first)

            // After the 24h retention window the receipt is pruned and access ends.
            clock.set(start.plusSeconds(LocalPeerReceiverServer.RECEIPT_RETENTION_SECONDS + 1))
            assertEquals(403, rawReceipt(session.sessionToken).first)
            assertTrue(client.fetchTransferReceipt(harness.target, session, itemId).isFailure)
        } finally {
            harness.server.stop()
            harness.scope.cancel()
        }
    }

    @Test
    fun expiredSessionDoesNotDeleteReceiptBeforeLateRejection() = runBlocking {
        val start = Instant.now()
        val clock = AtomicReference(start)
        val harness = startServer(clock) { _, _ -> error("rejected files are never published") }
        val client = GazeDropApiClient()
        val raw = OkHttpClient()
        val sender = IdentityCard(peerId = "sender-2", displayName = "Sender Two")
        try {
            val session = client.performDirectX25519Handshake(harness.target, sender, expectedPeerId = "receiver").getOrThrow()
            val payload = "reject-after-expiry".toByteArray()
            val uploaded = client.uploadStreamDirect(
                harness.target, session, sender, "later.txt", "text/plain", "file", payload.size.toLong(),
                X25519CyberSigil.sha256Hex(payload), true, { payload.inputStream() }, { _, _, _ -> },
            ).getOrThrow()
            clock.set(start.plusSeconds(3_601))
            raw.newCall(Request.Builder().url("${harness.target}/api/v1/self").get().build()).execute().use {
                assertEquals(200, it.code)
            }
            harness.server.rejectLocalFile(uploaded.transferId)
            val request = Request.Builder().url("${harness.target}/api/v1/transfers/${uploaded.transferId}/receipt")
                .header("X-GazeDrop-Session", session.sessionId)
                .header("Authorization", "Bearer ${session.sessionToken}").build()
            raw.newCall(request).execute().use { response ->
                assertEquals(200, response.code)
                val json = GazeDropJsonCodec.json.parseToJsonElement(response.body!!.string()).jsonObject
                assertEquals("rejected", json["status"]!!.jsonPrimitive.content)
                assertEquals("rejected", json["recipient_decision"]!!.jsonPrimitive.content)
            }
            // A second decision on the same item is a no-op.
            assertNull(harness.server.approveLocalFile(uploaded.transferId))
        } finally {
            harness.server.stop()
            harness.scope.cancel()
        }
    }
}
