package dev.gazedrop.xr.network

import dev.gazedrop.xr.model.IdentityCard
import kotlinx.coroutines.runBlocking
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.*
import org.junit.Test

class CompanionDiscoveryTest {
    @Test
    fun restrictedCompanionUsesOnlyPublicIdentity() = runBlocking {
        val paths = mutableListOf<String>()
        val transport = OkHttpClient.Builder().addInterceptor { chain ->
            val path = chain.request().url.encodedPath
            paths.add(path)
            val available = path == "/api/v1/self"
            Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1)
                .code(if (available) 200 else 404).message("fixture")
                .body((if (available) """{"peer_id":"computer","display_name":"Desk"}""" else "{}")
                    .toResponseBody("application/json".toMediaType())).build()
        }.build()
        val client = GazeDropApiClient(transport)
        val peers = client.discoverCompanion("http://127.0.0.1:9499", IdentityCard("pico", "PICO"))
        assertEquals(listOf("/api/v1/peers", "/api/v1/self"), paths)
        assertEquals("computer", peers.single().peerId)
        assertTrue(peers.single().isCompanionHost)
    }
}
