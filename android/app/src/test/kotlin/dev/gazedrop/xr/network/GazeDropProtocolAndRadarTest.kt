package dev.gazedrop.xr.network

import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.spatial.GazeSpatialMath
import dev.gazedrop.xr.state.RadarLayoutEngine
import kotlinx.serialization.json.jsonObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class GazeDropProtocolAndRadarTest {
    @Test
    fun systemShareRequiresChoosingARecipientAndCheckingTheirCodeAgain() {
        val peer = IdentityCard(peerId = "peer", displayName = "Test peer")
        val session = GazeSession(sessionId = "session", peerId = peer.peerId, peerName = peer.displayName, sigil = "◇")
        val sessions = mapOf(peer.peerId to session)
        val paired = GazeDropUiState(
            peers = RadarLayoutEngine.buildPlacements(listOf(peer), sessions, peer.peerId),
            selectedPeerId = peer.peerId, sessions = sessions, confirmedSessionId = session.sessionId,
        )
        val shared = paired.beginSystemShare()
        assertNull(shared.selectedPeer)
        assertNull(shared.activeSessionForSelected)
        assertNull(shared.confirmedSessionId)
        assertFalse(shared.peers.single().isSelected)
        assertFalse(shared.beamArc.active)
        assertEquals(session, shared.copy(selectedPeerId = peer.peerId).activeSessionForSelected)
        assertEquals(2L, shared.beginSystemShare().systemShareRevision)
    }

    @Test
    fun lanHostGuardAllowsPrivateAndRejectsPublicOrSpoofedHosts() {
        assertTrue(LanHostGuard.isAllowedLanOrLoopbackUrl("http://127.0.0.1:9499/api/v1/peers"))
        assertTrue(LanHostGuard.isAllowedLanOrLoopbackUrl("http://localhost:9499/ws"))
        assertTrue(LanHostGuard.isAllowedLanOrLoopbackUrl("http://studiomac.local:9499/api/v1/self"))
        assertTrue(LanHostGuard.isAllowedLanOrLoopbackUrl("http://192.168.1.42:9499/api/v1/handshake/init"))
        assertTrue(LanHostGuard.isAllowedLanOrLoopbackUrl("http://10.0.0.8:9499/api/v1/self"))
        assertTrue(LanHostGuard.isAllowedLanOrLoopbackUrl("http://[fe80::1]:9499/api/v1/self"))
        assertTrue(LanHostGuard.isAllowedLanOrLoopbackUrl("http://[fd12:3456::1]:9499/api/v1/self"))

        // Spoofed suffix and public IPs must NEVER be allowed over cleartext HTTP
        assertFalse(LanHostGuard.isAllowedLanOrLoopbackUrl("http://192.168.1.10.attacker.com:9499/api/v1/self"))
        assertFalse(LanHostGuard.isAllowedLanOrLoopbackUrl("http://127.0.0.1.nip.io:9499/api/v1/self"))
        assertFalse(LanHostGuard.isAllowedLanOrLoopbackUrl("http://8.8.8.8:9499/api/v1/self"))
        assertFalse(LanHostGuard.isAllowedLanOrLoopbackUrl("http://example.com:9499/api/v1/self"))
    }

    @Test
    fun parsesDaemonPeersSnapshotAndKiroshiScanResult() {
        val rawPeers = """
            {
              "self": {
                "peer_id": "mac-studio",
                "display_name": "StudioMac",
                "device_kind": "mac",
                "avatar_color": "#00F0FF",
                "hostname": "studiomac.local",
                "addresses": ["192.168.1.10"],
                "port": 9499,
                "active_agents": [
                  {"name":"claude-code","display_name":"Claude Code","status":"active","repo_name":"gazedrop-xr","branch":"main"}
                ],
                "capabilities": ["file_beam","context_capsule","agent_dispatch"],
                "protocol_version": "1"
              },
              "peers": [],
              "sessions": [
                {
                  "session_id": "gd-01",
                  "peer_id": "mac-studio",
                  "peer_name": "StudioMac",
                  "sigil": "◈ ⬡ △ ⌘",
                  "sigil_symbols": ["◈","⬡","△","⌘"],
                  "status": "locked"
                }
              ],
              "pending_inbox_count": 1
            }
        """.trimIndent()

        val obj = GazeDropJsonCodec.json.parseToJsonElement(rawPeers).jsonObject
        val snap = GazeDropJsonCodec.parsePeersSnapshot(obj)
        assertNotNull(snap.self)
        assertEquals("StudioMac", snap.self?.displayName)
        assertEquals(1, snap.self?.activeAgents?.size)
        assertEquals("Claude Code", snap.self?.activeAgents?.first()?.displayName)
        assertEquals(1, snap.sessions.size)
        assertEquals("◈ ⬡ △ ⌘", snap.sessions.first().sigil)
        assertEquals(1, snap.pendingInboxCount)

        val scanJson = """
            {
              "id": "scan-1",
              "entity_name": "PICO Space Pro",
              "category": "XR Headset",
              "confidence": 0.94,
              "summary": "Flagship Spatial MR headset",
              "specs": [{"label":"SoC","value":"Snapdragon 8 Elite"}],
              "lore_tags": ["kiroshi","spatial"],
              "detected_text": "B3110",
              "suggested_actions": ["Beam to Claude Code"],
              "analyzer_backend": "ollama-llava"
            }
        """.trimIndent()
        val scan = GazeDropJsonCodec.parseKiroshiScanResult(
            GazeDropJsonCodec.json.parseToJsonElement(scanJson).jsonObject,
        )
        assertEquals("PICO Space Pro", scan.entityName)
        assertEquals("ollama-llava", scan.analyzerBackend)
        assertEquals(1, scan.specs.size)

        val inboxItemsJson = """
            {
              "items": [
                {
                  "id": "inb-01",
                  "kind": "capsule",
                  "status": "pending_approval",
                  "sigil": "◈ ⬡ △ ⌘",
                  "sender": {"peer_id":"mac-studio","display_name":"StudioMac","device_kind":"mac"}
                }
              ],
              "pending_count": 1
            }
        """.trimIndent()
        val parsedInbox = GazeDropJsonCodec.parseInboxList(
            GazeDropJsonCodec.json.parseToJsonElement(inboxItemsJson).jsonObject,
        )
        assertEquals(1, parsedInbox.size)
        assertEquals("inb-01", parsedInbox.first().id)
        assertEquals("pending_approval", parsedInbox.first().status)
    }

    @Test
    fun radarLayoutDeepLinkAndGazeIntersectionWorkAccurately() {
        val mac = IdentityCard(
            peerId = "mac-studio",
            displayName = "StudioMac",
            deviceKind = "mac",
            hostname = "studiomac.local",
            addresses = listOf("192.168.1.50"),
            isCompanionHost = true,
        )
        val friend = IdentityCard(
            peerId = "sp-colleague",
            displayName = "Colleague Space Pro",
            deviceKind = "pico-space-pro",
            addresses = listOf("192.168.1.88"),
        )
        val sessions = mapOf(
            "mac-studio" to GazeSession(
                sessionId = "s1",
                peerId = "mac-studio",
                peerName = "StudioMac",
                sigil = "◈ ⬡ △ ⌘",
                status = "locked",
            ),
        )

        val placements = RadarLayoutEngine.buildPlacements(listOf(friend, mac), sessions, "mac-studio")
        assertEquals(2, placements.size)
        assertEquals("mac-studio", placements.first().peer.peerId)
        assertTrue(placements.first().isLocked)

        val matchedByIp = RadarLayoutEngine.matchDeepLinkPeer(listOf(mac, friend), null, "192.168.1.88", null)
        assertEquals("sp-colleague", matchedByIp?.peerId)

        val matchedByName = RadarLayoutEngine.matchDeepLinkPeer(listOf(mac, friend), "StudioMac", null, null)
        assertEquals("mac-studio", matchedByName?.peerId)

        // Direct ray aimed straight at first peer's world coordinates must hit it
        val target = placements.first()
        val hit = GazeSpatialMath.findGazeTargetPeerId(
            ray = GazeSpatialMath.GazeRay(0f, 0f, 0f, target.worldX, target.worldY, target.worldZ),
            peers = placements,
            maxAngleDeg = 12f,
        )
        assertEquals(target.peer.peerId, hit)

        // Ray pointing backwards (+Z) must miss
        val miss = GazeSpatialMath.findGazeTargetPeerId(
            ray = GazeSpatialMath.GazeRay(0f, 0f, 0f, 0f, 0f, 1f),
            peers = placements,
            maxAngleDeg = 12f,
        )
        assertNull(miss)
    }
}
