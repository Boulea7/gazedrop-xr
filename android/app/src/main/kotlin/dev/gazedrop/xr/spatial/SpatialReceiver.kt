package dev.gazedrop.xr.spatial

import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.network.GazeDropJsonCodec
import dev.gazedrop.xr.network.LanTransport
import java.time.Instant
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.OkHttpClient
import okhttp3.Request

internal data class SpatialReceiver(val id: String, val sessionId: String, val displayName: String, val endpoint: String) {
    fun availableIn(state: GazeDropUiState, now: Instant = Instant.now()): Boolean {
        val session = state.sessions[id] ?: return false
        return !state.isUploading && state.peers.any { it.peer.peerId == id } &&
            session.peerId == id && session.sessionId == sessionId && session.targetUrl == endpoint &&
            session.status == "locked" && session.sessionToken.isNotBlank() &&
            runCatching { Instant.parse(session.expiresAt).isAfter(now) }.getOrDefault(false)
    }

    companion object {
        fun confirmed(state: GazeDropUiState): SpatialReceiver? {
            val id = state.selectedPeerId ?: return null
            val session = state.sessions[id] ?: return null
            if (session.sessionId.isBlank() || session.sessionId != state.confirmedSessionId || session.targetUrl.isBlank()) return null
            return SpatialReceiver(id, session.sessionId, session.peerName.ifBlank { id }, session.targetUrl)
                .takeIf { it.availableIn(state) }
        }
    }
}

internal class SpatialPeerCheck {
    private val http = OkHttpClient.Builder().callTimeout(3, TimeUnit.SECONDS).build().let { LanTransport(it.dns).client(it) }

    // Only the pinned endpoint of the already reviewed session is addressed.
    // No sensor readings, anchor identifiers, pairing material or local identity are sent.
    suspend fun online(peer: SpatialReceiver): Boolean = withContext(Dispatchers.IO) {
        try {
            val url = peer.endpoint.toHttpUrl().newBuilder().addPathSegments("api/v1/self").build()
            http.newCall(Request.Builder().url(url).get().build()).execute().use { response ->
                val body = response.body
                if (!response.isSuccessful || body == null) return@use false
                val source = body.source()
                if (source.request(16_385)) return@use false
                val card = GazeDropJsonCodec.json.parseToJsonElement(source.readUtf8()).jsonObject
                card["peer_id"]?.jsonPrimitive?.content == peer.id
            }
        } catch (_: java.io.IOException) {
            false
        } catch (_: IllegalArgumentException) {
            false
        }
    }
}
