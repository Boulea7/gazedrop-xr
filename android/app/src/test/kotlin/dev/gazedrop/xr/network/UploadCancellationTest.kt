package dev.gazedrop.xr.network

import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.TransferRecord
import java.io.BufferedInputStream
import java.io.ByteArrayOutputStream
import java.io.InputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.time.Instant
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.Call
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * T37/M3 network side: cancelling the live OkHttp call (the handle the controller stores)
 * aborts a mid-stream upload immediately, closes the loopback connection (the server sees EOF
 * or a reset after only partial bytes), and the upload coroutine terminates with a failure
 * result instead of hanging until the whole file is sent.
 */
class UploadCancellationTest {

    private class SlowInputStream(private val total: Long) : InputStream() {
        private var sent = 0L
        override fun read(): Int {
            if (sent >= total) return -1
            Thread.sleep(10)
            sent += 1
            return 0
        }

        override fun read(b: ByteArray, off: Int, len: Int): Int {
            if (sent >= total) return -1
            val n = minOf(len.toLong(), 16L * 1024, total - sent).toInt()
            Thread.sleep(10)
            sent += n
            return n
        }
    }

    private class SlowUploadServer {
        val serverSocket = ServerSocket(0, 1, InetAddress.getByAddress(byteArrayOf(127, 0, 0, 1)))
        val port: Int get() = serverSocket.localPort
        val firstBodyBytes = CountDownLatch(1)
        val connectionEnded = CountDownLatch(1)
        @Volatile var bytesRead = 0L
            private set

        private val thread = Thread {
            runCatching {
                serverSocket.accept().use { socket ->
                    socket.soTimeout = 15_000
                    val input = BufferedInputStream(socket.getInputStream())
                    // Request line + headers, terminated by an empty line.
                    while (true) {
                        val line = readAsciiLine(input) ?: break
                        if (line.isEmpty()) break
                    }
                    val buffer = ByteArray(8_192)
                    try {
                        while (true) {
                            val n = input.read(buffer)
                            if (n == -1) break
                            bytesRead += n
                            firstBodyBytes.countDown()
                        }
                    } catch (_: Exception) {
                        // Connection reset/closed by the cancelled client.
                    }
                }
            }
            connectionEnded.countDown()
        }.apply { isDaemon = true; name = "slow-upload-server"; start() }

        fun close() = runCatching { serverSocket.close() }

        private fun readAsciiLine(input: BufferedInputStream): String? {
            val out = ByteArrayOutputStream()
            while (true) {
                val b = input.read()
                if (b == -1) return if (out.size() == 0) null else out.toString("ISO-8859-1")
                if (b == '\n'.code) return out.toString("ISO-8859-1").removeSuffix("\r")
                out.write(b)
            }
        }
    }

    @Test
    fun cancellingLiveCallAbortsUploadAndClosesSocket() = runBlocking {
        val server = SlowUploadServer()
        val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
        val client = GazeDropApiClient()
        val callReady = CountDownLatch(1)
        val callRef = AtomicReference<Call>()
        val captured = AtomicReference<Result<TransferRecord>?>(null)
        val payloadSize = 4L * 1024 * 1024
        val session = GazeSession(
            sessionId = "cancel-pair", peerId = "server-peer", peerName = "Slow Server",
            targetUrl = "http://127.0.0.1:${server.port}", sigil = "fixture",
            sessionToken = "cancel-token", expiresAt = Instant.now().plusSeconds(300).toString(),
            status = "locked",
        )
        val sender = IdentityCard(peerId = "sender", displayName = "Sender")
        val job = scope.launch {
            captured.set(
                client.uploadStreamDirect(
                    targetBaseUrl = session.targetUrl,
                    session = session,
                    sender = sender,
                    filename = "big.bin",
                    mimeType = "application/octet-stream",
                    kind = "file",
                    totalBytes = payloadSize,
                    sha256 = X25519CyberSigil.sha256Hex(ByteArray(1)),
                    requireConsent = true,
                    openInputStream = { SlowInputStream(payloadSize) },
                    onProgress = { _, _, _ -> },
                    onCallReady = { call -> callRef.set(call); callReady.countDown() },
                ),
            )
        }
        try {
            assertTrue("upload call should be created", callReady.await(5, TimeUnit.SECONDS))
            assertTrue("server should receive body bytes", server.firstBodyBytes.await(5, TimeUnit.SECONDS))
            // The controller's cancelActiveTransfer cancels the stored OkHttp call handle first;
            // that is what aborts the blocking stream and closes the socket immediately.
            callRef.get()?.cancel()
            withTimeout(10_000) { job.join() }
            assertFalse("upload job must finish after the call is cancelled", job.isActive)

            val result = captured.get()
            assertTrue("upload must terminate with a failure result, got $result", result?.isFailure == true)

            assertTrue("server connection should end after cancel", server.connectionEnded.await(5, TimeUnit.SECONDS))
            assertTrue("only a partial body may reach the server, read=${server.bytesRead}",
                server.bytesRead in 1 until payloadSize)
        } finally {
            server.close()
            scope.cancel()
        }
    }
}
