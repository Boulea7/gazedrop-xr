package dev.gazedrop.xr.ui

import org.junit.Assert.assertEquals
import org.junit.Test

/**
 * T28: the nearby-device list must consume the live NSD scanning state —
 * existing rows stay visible, the first scan shows a skeleton, and the empty
 * pane only appears once scanning has finished with no peers.
 */
class PeerListPresentationTest {

    @Test
    fun existingPeersAlwaysRenderContentEvenWhileScanning() {
        assertEquals(PeerListPresentation.CONTENT, peerListPresentation(peerCount = 1, nsdScanning = true))
        assertEquals(PeerListPresentation.CONTENT, peerListPresentation(peerCount = 7, nsdScanning = false))
    }

    @Test
    fun emptyListWhileScanningShowsSkeleton() {
        assertEquals(PeerListPresentation.SKELETON, peerListPresentation(peerCount = 0, nsdScanning = true))
    }

    @Test
    fun emptyListWhenIdleShowsEmptyPane() {
        assertEquals(PeerListPresentation.EMPTY, peerListPresentation(peerCount = 0, nsdScanning = false))
    }
}
