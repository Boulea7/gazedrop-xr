package dev.gazedrop.xr.network

import java.net.InetAddress
import java.net.Proxy
import java.net.UnknownHostException
import okhttp3.Dns
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import org.junit.Assert.*
import org.junit.Test

class LanTransportTest {
    private val v4 = InetAddress.getByAddress(byteArrayOf(10, 20, 30, 40))
    private val v6 = InetAddress.getByAddress("fd000000000000000000000000000042".chunked(2).map { it.toInt(16).toByte() }.toByteArray())
    private val publicIp = InetAddress.getByAddress(byteArrayOf(8, 8, 8, 8))

    @Test
    fun localNumericEndpointsNeverConsultSystemDns() {
        val route = LanTransport(object : Dns {
            override fun lookup(hostname: String): List<InetAddress> = error("Unexpected DNS lookup for $hostname")
        })
        assertEquals(listOf(v4), route.lookup("0a141e28.peer.gazedrop.invalid"))
        assertEquals(listOf(v6), route.lookup("fd000000000000000000000000000042.peer.gazedrop.invalid"))
        assertEquals(listOf(v4), route.lookup("10.20.30.40"))
        for (host in listOf("08080808.peer.gazedrop.invalid", "wrong.peer.gazedrop.invalid", "public.invalid", "8.8.8.8")) {
            assertThrows(UnknownHostException::class.java) { route.lookup(host) }
        }
        val client = route.client(OkHttpClient.Builder().followRedirects(true).build())
        assertEquals(Proxy.NO_PROXY, client.proxy)
        assertFalse(client.followRedirects)
        assertFalse(client.followSslRedirects)
    }

    @Test
    fun namedPeerIsPinnedToItsValidatedPrivateAddress() {
        var answers = listOf(v6, v4)
        val route = LanTransport(object : Dns {
            override fun lookup(hostname: String): List<InetAddress> {
                assertEquals("desk.local", hostname)
                return answers
            }
        })
        val url = "http://desk.local:9499/".toHttpUrl()
        val pinned = route.pinPeer(url)
        assertEquals("10.20.30.40", pinned.host)
        assertEquals(9499, pinned.port)
        answers = listOf(v4, publicIp)
        assertThrows(UnknownHostException::class.java) { route.pinPeer(url) }
        assertEquals(listOf(v4), route.lookup(pinned.host))
        assertFalse(LanHostGuard.isAllowedLanOrLoopbackUrl("https://public.invalid"))
    }
}
