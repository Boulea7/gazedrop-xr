package dev.gazedrop.xr.network

import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.atomic.AtomicReference

/**
 * C-T42 seam: the headset client must not send a hardcoded English rejection
 * reason from a Chinese-locale HUD. With no explicit reason the wire body is
 * the locale-neutral `{"reason":""}`; a caller-supplied localized reason is
 * forwarded verbatim. A minimal loopback HTTP server (raw sockets, no extra
 * test dependencies) captures the exact request body.
 */
class RejectReasonContractTest {
    private lateinit var serverSocket: ServerSocket
    private lateinit var serverThread: Thread
    private val lastBody = AtomicReference<String?>(null)

    @Before
    fun startLoopbackServer() {
        serverSocket = ServerSocket(0, 5, InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1)))
        serverThread = Thread {
            while (!Thread.currentThread().isInterrupted) {
                val socket = try {
                    serverSocket.accept()
                } catch (_: Exception) {
                    break
                }
                runCatching { handleConnection(socket) }
                runCatching { socket.close() }
            }
        }.apply { isDaemon = true; name = "reject-reason-http"; start() }
    }

    @After
    fun stopLoopbackServer() {
        serverThread.interrupt()
        runCatching { serverSocket.close() }
    }

    private fun handleConnection(socket: Socket) {
        socket.soTimeout = 10_000
        val input = BufferedInputStream(socket.getInputStream())
        var contentLength = 0
        while (true) {
            val line = readAsciiLine(input) ?: return
            if (line.isEmpty()) break
            if (line.startsWith("Content-Length:", ignoreCase = true)) {
                contentLength = line.substringAfter(':').trim().toIntOrNull() ?: 0
            }
        }
        val bodyBytes = ByteArray(contentLength)
        var read = 0
        while (read < contentLength) {
            val n = input.read(bodyBytes, read, contentLength - read)
            if (n == -1) break
            read += n
        }
        lastBody.set(String(bodyBytes, 0, read, Charsets.UTF_8))

        val response = """{"id":"item-1","kind":"file","status":"rejected","received_at":"2026-12-04T12:00:00Z"}"""
        val responseBytes = response.toByteArray(Charsets.UTF_8)
        val head = "HTTP/1.1 200 OK\r\n" +
            "Content-Type: application/json; charset=utf-8\r\n" +
            "Content-Length: ${responseBytes.size}\r\n" +
            "Connection: close\r\n\r\n"
        val output = socket.getOutputStream()
        output.write(head.toByteArray(Charsets.ISO_8859_1))
        output.write(responseBytes)
        output.flush()
    }

    private fun readAsciiLine(input: BufferedInputStream): String? {
        val out = ByteArrayOutputStream()
        while (true) {
            val b = input.read()
            if (b == -1) return if (out.size() == 0) null else out.toString("ISO-8859-1")
            if (b == '\n'.code) return out.toString("ISO-8859-1").removeSuffix("\r")
            out.write(b)
        }
    }

    @Test
    fun defaultRejectReasonIsLocaleNeutralEmpty() = runBlocking {
        val url = "http://127.0.0.1:${serverSocket.localPort}"
        val result = GazeDropApiClient().rejectInboxItem(url, "item-1")
        assertTrue("reject call should succeed: ${result.exceptionOrNull()}", result.isSuccess)
        assertEquals("""{"reason":""}""", lastBody.get())
    }

    @Test
    fun explicitLocalizedReasonIsForwardedVerbatim() = runBlocking {
        val url = "http://127.0.0.1:${serverSocket.localPort}"
        val reason = "已在头显收件箱拒绝"
        val result = GazeDropApiClient().rejectInboxItem(url, "item-1", reason)
        assertTrue("reject call should succeed: ${result.exceptionOrNull()}", result.isSuccess)
        assertEquals("""{"reason":"$reason"}""", lastBody.get())
    }
}
