package dev.gazedrop.xr.network

import dev.gazedrop.xr.crypto.FileSizeLimitExceeded
import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.junit.Assert.*
import org.junit.Test

class OutgoingTransferWireTest {
    private val emptyHash = X25519CyberSigil.sha256Hex(byteArrayOf())
    private val emptyReceipt = buildJsonObject {
        put("transfer_id", "receipt")
        put("session_id", "pair")
        put("status", "completed")
        put("bytes_sent", 0)
        put("total_bytes", 0)
        put("sha256", emptyHash)
        put("sha256_verified", true)
        put("recipient_decision", "saved")
    }

    @Test fun initialMarkerIsDiscardedAndAnExplicitlyDifferentSessionFails() {
        val legacy = JsonObject(emptyReceipt - "session_id")
        assertNull(FileTransferWire.verifiedReceipt(legacy, emptyHash, 0, "pair").recipientDecision)
        assertNull(FileTransferWire.verifiedReceipt(emptyReceipt, emptyHash, 0, "pair").recipientDecision)
        assertThrows(IOException::class.java) { FileTransferWire.verifiedReceipt(emptyReceipt, emptyHash, 0, "other") }
    }

    @Test fun evenAnEmptyDecisionNeedsExplicitMatchingCountsAndSession() {
        assertEquals("saved", FileTransferWire.decisionReceipt(emptyReceipt, "receipt", "pair").recipientDecision)
        for (missing in listOf("bytes_sent", "total_bytes", "sha256", "sha256_verified", "transfer_id", "session_id")) {
            assertThrows(IOException::class.java) {
                FileTransferWire.decisionReceipt(JsonObject(emptyReceipt - missing), "receipt", "pair")
            }
        }
        val changed = JsonObject(emptyReceipt + ("status" to JsonPrimitive("rejected")))
        assertThrows(IOException::class.java) { FileTransferWire.decisionReceipt(changed, "receipt", "pair") }
        assertThrows(IOException::class.java) { FileTransferWire.decisionReceipt(emptyReceipt, "other", "pair") }
        assertThrows(IOException::class.java) { FileTransferWire.decisionReceipt(emptyReceipt, "receipt", "other") }
    }

    @Test fun preflightMeasuresTheActualStreamAndStopsAtTheLimit() {
        val input = byteArrayOf(1, 2, 3)
        assertEquals(X25519CyberSigil.sha256Hex(input) to 3L, X25519CyberSigil.sha256Hex(input.inputStream(), 3))
        assertThrows(FileSizeLimitExceeded::class.java) { X25519CyberSigil.sha256Hex(input.inputStream(), 2) }
    }

    @Test fun onlyARecognizedPeerDenialClosesAFileReceipt() = runBlocking {
        val target = "http://127.0.0.1:18009"
        val session = GazeSession(sessionId = "pair", peerId = "desk", targetUrl = target, sessionToken = "fixture",
            peerName = "Desk", sigil = "fixture", expiresAt = Instant.now().plusSeconds(120).toString())
        suspend fun error(code: Int, text: String, type: String = "application/json", peer: String = "desk"): Throwable? {
            val http = OkHttpClient.Builder().addInterceptor { chain ->
                assertEquals("GET", chain.request().method)
                val result = Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).message("fixture")
                if (chain.request().url.encodedPath == "/api/v1/self") {
                    assertNull(chain.request().header("Authorization"))
                    assertNull(chain.request().header("X-GazeDrop-Session"))
                    result.code(200).body("""{"peer_id":"$peer"}""".toResponseBody("application/json".toMediaType())).build()
                } else {
                    assertEquals("/api/v1/transfers/receipt/receipt", chain.request().url.encodedPath)
                    result.code(code).body(text.toResponseBody(type.toMediaType())).build()
                }
            }.build()
            return GazeDropApiClient(http).fetchTransferReceipt(target, session, "receipt").exceptionOrNull()
        }
        val go = """{"error":"invalid or expired Gaze-Lock session token","status":401}"""
        val headset = """{"error":"invalid_session_token"}"""
        val ended = """{"error":"receipt_access_ended"}"""
        assertTrue(error(401, go) is ReceiptAccessEnded)
        assertTrue(error(403, headset) is ReceiptAccessEnded)
        assertTrue(error(410, ended) is ReceiptAccessEnded)
        val temporary = listOf(error(403, go), error(401, "<html>Sign in</html>", "text/html"),
            error(404, headset), error(502, ended), error(403, """{"error":"proxy_login_required"}"""),
            error(403, "{"), error(403, " ".repeat(1025) + headset), error(401, go, peer = "another-desk"))
        assertTrue(temporary.all { it is IOException && it !is ReceiptAccessEnded })
    }

    @Test fun companionHistoryPreservesOnlyKnownReceiptCheckValues() {
        fun parsed(value: String) = GazeDropJsonCodec.parseTransferRecord(
            JsonObject(emptyReceipt + ("receipt_check" to JsonPrimitive(value)))).receiptCheck
        assertEquals("access_ended", parsed("access_ended"))
        assertEquals("pairing_expired", parsed("pairing_expired"))
        assertEquals("unavailable", parsed("unavailable"))
        assertNull(parsed("saved"))
        assertNull(GazeDropJsonCodec.parseTransferRecord(emptyReceipt).receiptCheck)
    }

    @Test fun verificationStartsOnlyAfterTheMeasuredBodyHasBeenWritten() = runBlocking {
        val target = "http://127.0.0.1:9499"
        val session = GazeSession(sessionId = "pair", peerId = "desk", peerName = "Desk", sigil = "fixture",
            targetUrl = target, sessionToken = "fixture", expiresAt = Instant.now().plusSeconds(120).toString())
        val sender = IdentityCard("sender", "Sender")
        val progress = mutableListOf<Pair<Long, Long>>()
        var size = 0L
        var hash = emptyHash
        val http = OkHttpClient.Builder().addInterceptor { chain ->
            val body = checkNotNull(chain.request().body)
            assertTrue(body.isOneShot())
            val sink = Buffer()
            body.writeTo(sink)
            assertEquals(size, sink.size)
            assertEquals(size to size, progress.last())
            val payload = JsonObject(emptyReceipt + mapOf(
                "bytes_sent" to JsonPrimitive(size), "total_bytes" to JsonPrimitive(size), "sha256" to JsonPrimitive(hash),
            ))
            Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1)
                .code(200).message("fixture").body(payload.toString().toResponseBody("application/json".toMediaType())).build()
        }.build()
        val client = GazeDropApiClient(http)
        suspend fun send(bytes: ByteArray, measuredSize: Long): Boolean {
            progress.clear()
            size = measuredSize
            hash = X25519CyberSigil.sha256Hex(bytes)
            return client.uploadStreamDirect(target, session, sender, "file", "text/plain", "file", size, hash, true,
                { bytes.inputStream() }, { sent, total, _ -> progress.add(sent to total) }).isSuccess
        }
        assertTrue(send(byteArrayOf(), 0))
        assertEquals(listOf(0L to 0L), progress)
        assertTrue(send(byteArrayOf(1, 2), 2))
        assertFalse(send(byteArrayOf(1), 2))
        assertFalse(progress.contains(2L to 2L))
        assertFalse(send(byteArrayOf(1, 2), 1))
        assertFalse(progress.contains(1L to 1L))
    }
}
