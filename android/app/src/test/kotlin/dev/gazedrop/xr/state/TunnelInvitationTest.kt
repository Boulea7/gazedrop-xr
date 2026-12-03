package dev.gazedrop.xr.state

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class TunnelInvitationTest {
    @Test
    fun invitesOnlySpecificPeersThroughALoopbackPort() {
        val peer = localTunnelPeer("qa-desktop", "127.0.0.1", 23990, "QA")
        assertEquals("http://127.0.0.1:23990", peer?.primaryTargetUrl())
        assertEquals("qa-desktop", peer?.peerId)
        assertNull(localTunnelPeer(null, "127.0.0.1", 23990, null))
        assertNull(localTunnelPeer("../peer", "127.0.0.1", 23990, null))
        assertNull(localTunnelPeer("qa", "127.0.0.1", 80, null))
        assertNull(localTunnelPeer("qa", "192.168.1.20", 23990, null))
    }
}
