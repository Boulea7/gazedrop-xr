package dev.gazedrop.xr.network

import dev.gazedrop.xr.model.ContextCapsule
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import java.io.IOException
import java.net.InetAddress
import java.time.Instant
import java.util.UUID
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class ManualExcerptWireTest {
    @get:Rule val folder = TemporaryFolder()
    private val media = "application/json".toMediaType()
    private val endpoint = "http://127.0.0.1:9499"
    private val pair = GazeSession("pair", "peer", "Peer", targetUrl = endpoint, sigil = "fixture",
        sessionToken = "fixture", expiresAt = Instant.now().plusSeconds(120).toString())

    private fun reply(req: Request, code: Int, text: String, redirect: String? = null): Response =
        Response.Builder().protocol(Protocol.HTTP_1_1).request(req).code(code).message("fixture")
            .apply { if (redirect != null) header("Location", redirect) }
            .body(text.toResponseBody(media)).build()

    @Test fun previewKeepsExactTextAndMatchesTheSentBytes() {
        val exact = "  摘录🍊\r\n\t第二行  "
        assertEquals(exact to 0, GazeDropJsonCodec.previewExcerpt(exact))
        assertTrue(GazeDropJsonCodec.validateExcerpt(exact))
        assertTrue(GazeDropJsonCodec.validateExcerpt("字".repeat(1365) + "x"))
        assertNull(GazeDropJsonCodec.previewExcerpt("字".repeat(1366)))
        assertNull(GazeDropJsonCodec.previewExcerpt(" \t\n"))
        assertNull(GazeDropJsonCodec.previewExcerpt("a\u0000b"))
        assertNull(GazeDropJsonCodec.previewExcerpt("\uD83C"))
        val assignment = "client_secret=" + "x".repeat(19)
        assertEquals("client_secret=[REDACTED_SECRET]" to 1, GazeDropJsonCodec.previewExcerpt(assignment))
        assertFalse(GazeDropJsonCodec.validateExcerpt(assignment))
        assertTrue(GazeDropJsonCodec.validateExcerpt("client_secret=[REDACTED_SECRET]"))
    }

    @Test fun outgoingUsesOnlyManualFieldsAndOldResponsesNeverProveSave() = runBlocking {
        val uuid = UUID.randomUUID().toString()
        val capsule = ContextCapsule(id = uuid, summary = "预览\n原文", repoName = "never-send",
            gitDiffStat = "never-send", promptIntent = "never-send", targetAgent = "never-send",
            fileExcerpts = mapOf("never-send" to "never-send"))
        var code = 202
        var response = """{"id":"inb-old","status":"pending_approval","sigil":"fixture"}"""
        var calls = 0
        var probes = 0
        var identity = """{"peer_id":"peer","capabilities":["text_excerpt"]}"""
        val app = GazeDropApiClient(OkHttpClient.Builder().addInterceptor { chain ->
            val req = chain.request()
            if (req.method == "GET") {
                probes++
                assertEquals("/api/v1/self", req.url.encodedPath)
                assertNull(req.header("Authorization"))
                assertNull(req.header("X-GazeDrop-Session"))
                assertNull(req.body)
                return@addInterceptor reply(req,200,identity)
            }
            calls++
            assertEquals("/api/v1/capsules/text-excerpt", req.url.encodedPath)
            assertEquals("POST",req.method)
            assertEquals(pair.sessionId, req.header("X-GazeDrop-Session"))
            assertEquals("Bearer ${pair.sessionToken}", req.header("Authorization"))
            val sink = Buffer()
            req.body!!.writeTo(sink)
            val body = GazeDropJsonCodec.excerptObject(sink.readByteArray())
            assertEquals(setOf("kind","session_id","capsule"),body.keys)
            assertEquals("text_excerpt",body["kind"]!!.jsonPrimitive.content)
            val payload = body["capsule"]!!.jsonObject
            assertEquals(setOf("id","summary"),payload.keys)
            assertEquals(uuid, payload["id"]!!.jsonPrimitive.content)
            assertEquals(capsule.summary,payload["summary"]!!.jsonPrimitive.content)
            reply(req,code,response,if(code==307) "http://127.0.0.1:8000/elsewhere" else null)
        }.build())
        val early=app.sendCapsuleDirect(endpoint,pair,capsule).getOrThrow()
        assertEquals("delivered",early.status)
        assertTrue(early.capsuleId.isEmpty())
        response="""{"id":"inb-old","status":"saved"}"""
        assertTrue(app.sendCapsuleDirect(endpoint,pair,capsule).isFailure)
        response="""{"id":"inb-new","kind":"capsule","status":"pending_approval","session_id":"pair","capsule_id":"$uuid"}"""
        assertEquals(uuid,app.sendCapsuleDirect(endpoint,pair,capsule).getOrThrow().capsuleId)
        code=404
        assertTrue(app.sendCapsuleDirect(endpoint,pair,capsule).exceptionOrNull() is ExcerptUnsupportedException)
        code=405
        assertTrue(app.sendCapsuleDirect(endpoint,pair,capsule).exceptionOrNull() is ExcerptUnsupportedException)
        code=307
        assertTrue(app.sendCapsuleDirect(endpoint,pair,capsule).isFailure)
        assertTrue(app.sendCapsuleDirect("http://127.0.0.1:9498",pair,capsule).isFailure)
        assertTrue(app.sendCapsuleDirect(endpoint,pair.copy(expiresAt=Instant.EPOCH.toString()),capsule).isFailure)
        assertTrue(app.sendCapsuleDirect(endpoint,pair.copy(sessionToken=""),capsule).isFailure)
        identity="""{"peer_id":"peer","capabilities":["file_beam"]}"""
        assertTrue(app.sendCapsuleDirect(endpoint,pair,capsule).exceptionOrNull() is ExcerptUnsupportedException)
        identity="""{"peer_id":"different","capabilities":["text_excerpt"]}"""
        assertTrue(app.sendCapsuleDirect(endpoint,pair,capsule).exceptionOrNull() is IOException)
        assertEquals(8,probes)
        assertEquals(6,calls)
    }

    @Test fun receiptRequiresIdSessionCapsuleAndAnExplicitDecision() {
        val uuid = UUID.randomUUID().toString()
        val body = buildJsonObject {
            put("id","inb-demo"); put("session_id",pair.sessionId); put("kind","capsule")
            put("capsule_id",uuid); put("status","saved")
        }
        assertEquals("saved",GazeDropJsonCodec.decodeExcerptReceipt(body,pair,uuid,"inb-demo").status)
        assertThrows(IOException::class.java){GazeDropJsonCodec.decodeExcerptReceipt(body,pair,uuid)}
        for ((key, value) in mapOf("id" to "inb-other","kind" to "file","session_id" to "other",
            "capsule_id" to UUID.randomUUID().toString(),"status" to "dispatched")) {
            assertThrows(IOException::class.java){GazeDropJsonCodec.decodeExcerptReceipt(JsonObject(body+ (key to JsonPrimitive(value))),pair,uuid,"inb-demo")}
            assertThrows(IOException::class.java){GazeDropJsonCodec.decodeExcerptReceipt(JsonObject(body-key),pair,uuid,"inb-demo")}
        }
    }

    @Test fun pendingAndFinalReceiptsAreBoundedAndExpireWithoutTouchingPrivateFiles() = runBlocking {
        val sender = IdentityCard("sender", "Sender")
        val inbox = IdentityCard("device", "Device", capabilities = listOf("text_excerpt"))
        val dir = folder.newFolder("limited-stage")
        val retained = folder.newFile("owner-saved.txt").apply { writeText("owner file") }
        val now = AtomicReference(Instant.now())
        val server = LocalPeerReceiverServer(dir, { _, _ -> error("No download") }, { inbox }, {}, {}, clock = now::get)
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val port = requireNotNull(server.start(scope, 0, InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1))))
        val target = "http://127.0.0.1:$port"
        val client = GazeDropApiClient()
        val direct = OkHttpClient()
        try {
            var session = client.performDirectX25519Handshake(target, sender, expectedPeerId = inbox.peerId).getOrThrow()
            fun submit(uuid: String = UUID.randomUUID().toString()): Pair<Int, String?> {
                val body = buildJsonObject {
                    put("kind", "text_excerpt")
                    put("session_id", session.sessionId)
                    put("capsule", buildJsonObject { put("id", uuid); put("summary", "test") })
                }
                val request = Request.Builder().url("$target/api/v1/capsules/text-excerpt")
                    .header("Authorization", "Bearer ${session.sessionToken}")
                    .header("X-GazeDrop-Session", session.sessionId).post(body.toString().toRequestBody(media)).build()
                return direct.newCall(request).execute().use { response ->
                    response.code to GazeDropJsonCodec.excerptObject(response.body!!.bytes())["id"]?.jsonPrimitive?.content
                }
            }
            val pending = List(64) {
                val uuid = UUID.randomUUID().toString()
                val (code, item) = submit(uuid)
                assertEquals(202, code)
                checkNotNull(item) to uuid
            }
            assertEquals(409,submit(pending.first().second).first)
            assertEquals(429,submit().first)
            for ((id, uuid) in pending) assertTrue(server.recordExcerptDecision(id,uuid,false))
            repeat(192) {
                val uuid = UUID.randomUUID().toString()
                val (code, item) = submit(uuid)
                assertEquals(202,code)
                assertTrue(server.recordExcerptDecision(checkNotNull(item), uuid, true))
            }
            assertEquals(429,submit().first)
            now.updateAndGet { it.plusSeconds(3601) }
            assertTrue(client.fetchCapsuleReceipt(target,session,pending[0].first,pending[0].second).isFailure)
            session = client.performDirectX25519Handshake(target, sender, expectedPeerId = inbox.peerId).getOrThrow()
            val uuid = UUID.randomUUID().toString()
            val (code, item) = submit(uuid)
            assertEquals(202,code)
            now.updateAndGet { it.plusSeconds(24 * 3600L + 1) }
            assertFalse(server.recordExcerptDecision(checkNotNull(item), uuid, true) { fail("Expired item invoked the save") })
            assertEquals("owner file", retained.readText())
        } finally {
            server.stop()
            scope.cancel()
        }
    }

    @Test fun pairedReceiverExposesOnlyOriginalSendersReceiptAfterLocalDecision() = runBlocking {
        val sender=IdentityCard("sender","发送方")
        val receiver=IdentityCard("receiver","接收方", capabilities=listOf("text_excerpt"))
        val inbox=LinkedBlockingQueue<InboxItem>()
        val server=LocalPeerReceiverServer(folder.newFolder("stage"), { _, _ -> error("Not a download") },
            { receiver }, {}, { inbox.add(it) })
        val scope=CoroutineScope(SupervisorJob()+Dispatchers.IO)
        val loopback=InetAddress.getByAddress(byteArrayOf(127,0,0,1))
        val base="http://127.0.0.1:${requireNotNull(server.start(scope,0,loopback))}"
        val client=GazeDropApiClient()
        val raw=OkHttpClient()
        try {
            val one=client.performDirectX25519Handshake(base,sender,expectedPeerId=receiver.peerId).getOrThrow()
            val two=client.performDirectX25519Handshake(base,sender,expectedPeerId=receiver.peerId).getOrThrow()
            val draft=ContextCapsule(summary="  未改写的中文 🍊\n")
            val delivered=client.sendCapsuleDirect(base,one,draft).getOrThrow()
            val item=checkNotNull(inbox.poll(2,TimeUnit.SECONDS))
            assertEquals(item.id,delivered.id)
            assertEquals("text_excerpt",item.kind)
            assertEquals(one.sessionId,item.sessionId)
            assertEquals(sender.peerId,item.sender.peerId)
            assertEquals(draft.summary,item.capsule?.summary)
            assertTrue(GazeDropJsonCodec.isExcerptId(item.capsuleId))
            assertEquals("pending_approval",client.fetchCapsuleReceipt(base,one,item.id,item.capsuleId).getOrThrow().status)
            assertTrue(client.fetchCapsuleReceipt(base,two,item.id,item.capsuleId).isFailure)
            assertTrue(client.fetchCapsuleReceipt(base,one.copy(sessionToken="different"),item.id,item.capsuleId).isFailure)
            assertTrue(client.fetchCapsuleReceipt(base,one,item.id,UUID.randomUUID().toString()).isFailure)
            assertTrue(client.fetchCapsuleReceipt(base,one,"not-the-item",item.capsuleId).isFailure)
            val receiptUrl="$base/api/v1/capsules/${item.id}/receipt"
            val request=Request.Builder().url(receiptUrl).header("X-GazeDrop-Session",one.sessionId)
                .header("Authorization","Bearer ${one.sessionToken}")
            raw.newCall(request.build()).execute().use{assertEquals(404,it.code)}
            raw.newCall(request.header("X-GazeDrop-Capsule-ID",item.capsuleId).build()).execute().use {
                assertEquals(setOf("id","kind","session_id","capsule_id","status"),GazeDropJsonCodec.excerptObject(it.body!!.bytes()).keys)
            }
            val rawBody=buildJsonObject {
                put("kind","text_excerpt"); put("session_id",one.sessionId)
                put("capsule",buildJsonObject { put("id",UUID.randomUUID().toString()); put("summary","synthetic"); put("target_agent","never") })
            }.toString().toRequestBody(media)
            for ((route,status) in mapOf("text-excerpt" to 400,"receive" to 404)) {
                raw.newCall(request.url("$base/api/v1/capsules/$route").post(rawBody).build()).execute().use {assertEquals(status,it.code)}
            }
            assertTrue(inbox.isEmpty())
            assertFalse(server.recordExcerptDecision(item.id,UUID.randomUUID().toString(),true))
            val savedCopy = folder.root.resolve("accepted-excerpt.txt")
            assertThrows(IOException::class.java) {
                server.recordExcerptDecision(item.id, item.capsuleId, true) { throw IOException("fixture save failed") }
            }
            assertEquals("pending_approval", client.fetchCapsuleReceipt(base, one, item.id, item.capsuleId).getOrThrow().status)
            assertTrue(server.recordExcerptDecision(item.id, item.capsuleId, true) { savedCopy.writeText(draft.summary) })
            assertEquals(draft.summary, savedCopy.readText())
            assertFalse(server.recordExcerptDecision(item.id,item.capsuleId,false))
            assertEquals("saved",client.fetchCapsuleReceipt(base,one,item.id,item.capsuleId).getOrThrow().status)
            val next=client.sendCapsuleDirect(base,one,draft).getOrThrow()
            assertTrue(server.recordExcerptDecision(next.id,next.capsuleId,false))
            assertFalse(server.recordExcerptDecision(next.id, next.capsuleId, true) { fail("Rejected item invoked the save") })
            assertEquals("rejected",client.fetchCapsuleReceipt(base,one,next.id,next.capsuleId).getOrThrow().status)
        } finally {
            server.stop()
            scope.cancel()
        }
    }
}
