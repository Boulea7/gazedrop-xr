package dev.gazedrop.xr.state

import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.*
import java.time.Instant
import java.io.File
import java.nio.file.Files
import java.util.UUID
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class ExcerptDraftTest {
    @get:Rule val temporary = TemporaryFolder()
    private val now = Instant.parse("2026-12-04T12:00:00Z")
    private val peer = IdentityCard(peerId = "fixture-desk", displayName = "Fixture")
    private val symbols = X25519CyberSigil.SIGIL_PALETTE.take(4)
    private val session = GazeSession(sessionId = "pair", peerId = peer.peerId, peerName = peer.displayName,
        sigil = symbols.joinToString(" "), sigilSymbols = symbols, sessionToken = "fixture",
        expiresAt = now.plusSeconds(120).toString())
    private val sessions = mapOf(peer.peerId to session)
    private val draft = ExcerptDraft("line one\n  line two").reviewed()!!
    private val original = GazeDropUiState(
        composingExcerpt = true, excerptDraft = draft, selectedPeerId = peer.peerId,
        peers = RadarLayoutEngine.buildPlacements(listOf(peer), sessions, peer.peerId),
        sessions = sessions, confirmedSessionId = session.sessionId,
    )

    @Test fun systemTextIsStagedOnlyAfterValidationAndNeedsSeparateRecipientConfirmation() {
        for (bad in listOf(" ", "x".repeat(4097), "中".repeat(1366), "a\u0000b", "\ud800")) {
            assertNull(original.withSharedExcerpt(bad))
        }
        assertEquals("pair", original.confirmedSessionId)
        assertEquals(draft, original.excerptDraft)
        val clean = original.withSharedExcerpt("  public\nBearer " + "Z".repeat(22) + "\n ")!!
        assertTrue(clean.composingExcerpt)
        assertNull(clean.selectedPeer)
        assertNull(clean.confirmedSessionId)
        assertNull(clean.currentOutgoing)
        assertNotNull(clean.excerptDraft.preview)
        assertEquals("  public\nBearer [REDACTED_SECRET]\n ", clean.excerptDraft.preview?.text)
        assertEquals(1, clean.excerptDraft.preview?.redactions)
        assertEquals(clean.excerptDraft.preview?.text, clean.excerptDraft.text)
    }

    @Test fun sendingRequiresTheDisplayedTextAndTheExactConfirmedUnexpiredFourSymbolPeer() {
        val preview = draft.preview!!
        fun authorized(st: GazeDropUiState, p: ExcerptPreview = preview, sid: String = "pair", peerId: String = peer.peerId) =
            st.excerptRecipient(p, peerId, sid, now)
        assertEquals(session, authorized(original))
        assertNull(authorized(original, ExcerptPreview("other", 0)))
        assertNull(authorized(original, sid = "different"))
        assertNull(authorized(original, peerId = "different"))
        assertNull(authorized(original.copy(confirmedSessionId = null)))
        assertNull(authorized(original.copy(composingExcerpt = false)))
        val invalid = session.copy(sigil = "□", sigilSymbols = emptyList())
        assertNull(authorized(original.copy(sessions = mapOf(peer.peerId to invalid))))
        val expired = original.copy(sessions = mapOf(peer.peerId to session.copy(expiresAt = now.toString())))
        assertNull(authorized(expired))
        assertEquals(preview, expired.excerptDraft.preview)
    }

    @Test fun onlyMatchedTypedDecisionCanConfirmASaveOrARejection() {
        val outgoing = OutgoingDelivery(attemptId = "attempt", filename = "Text excerpt", mimeType = "text/plain",
            peerId = peer.peerId, peerName = peer.displayName, startedAt = now.toString(), sessionId = "pair", isExcerpt = true)
        val row = InboxItem(id = "inbox", kind = "text_excerpt", sessionId = "pair", capsuleId = "note")
        val early = outgoing.afterExcerptUpload(InboxItem(id = "early", kind = "capsule", status = "delivered"), "note")
        assertEquals(DeliveryPhase.DELIVERED, early.phase)
        assertEquals(early, early.afterExcerptReceipt(row.copy(status = "saved"), "note"))
        val pending = outgoing.afterExcerptUpload(row, "note")
        assertEquals(DeliveryPhase.AWAITING_DECISION, pending.phase)
        for (wrong in listOf(row.copy(id = "other"), row.copy(sessionId = "other"), row.copy(capsuleId = "other"),
            row.copy(kind = "capsule"))) {
            assertEquals(DeliveryPhase.RECEIPT_UNAVAILABLE, pending.afterExcerptReceipt(wrong.copy(status = "saved"), "note").phase)
        }
        assertEquals(DeliveryPhase.SAVED, pending.afterExcerptReceipt(row.copy(status = "saved"), "note").phase)
        assertEquals(DeliveryPhase.DECLINED, pending.afterExcerptReceipt(row.copy(status = "rejected"), "note").phase)
        val expired = pending.stopChecking(ReceiptEnd.PAIRING_EXPIRED)
        assertEquals(DeliveryPhase.DELIVERED, expired.phase)
        assertTrue(expired.deliveryAcknowledged)
        assertEquals(ReceiptEnd.PAIRING_EXPIRED, expired.receiptEnd)
    }

    @Test fun explicitSaveWritesExactUtf8AndRetryDoesNotDuplicateOrOverwrite() {
        val dir = temporary.newFolder("inbox")
        val text = "  first\r\n\t汉字  "
        val id = "hd-${UUID.randomUUID()}"
        val path = writeAcceptedExcerpt(dir, id, text)
        assertArrayEquals(text.toByteArray(), File(path).readBytes())
        assertEquals(path, writeAcceptedExcerpt(dir, id, text))
        assertEquals(text, readAcceptedExcerpt(dir, id))
        assertThrows(java.io.IOException::class.java) { writeAcceptedExcerpt(dir, id, "different") }
        assertThrows(IllegalArgumentException::class.java) { writeAcceptedExcerpt(dir, "../escape", text) }
        assertEquals(1, dir.walkTopDown().count { it.isFile })
    }

    @Test fun archivedExcerptsArePagedNewestFirstAndReopenWithTheFullText() {
        val dir = temporary.newFolder("library")
        assertTrue(savedExcerptPage(dir).entries.isEmpty())
        assertTrue(dir.listFiles()!!.isEmpty())
        val ids = (0..22).map { n ->
            val id = "hd-${UUID.randomUUID()}"
            val text = "Entry $n\n  full body\t行\r\n"
            val file = File(writeAcceptedExcerpt(dir, id, text))
            assertTrue(file.setLastModified(1700000000000 + n * 1000L))
            id
        }
        val first = savedExcerptPage(dir)
        assertEquals(ids.reversed().take(20), first.entries.map { it.id })
        assertEquals("Entry 22", first.entries.first().title)
        val second = savedExcerptPage(dir, first.next)
        assertEquals(ids.take(3).reversed(), second.entries.map { it.id })
        assertNull(second.next)
        assertEquals(first, savedExcerptPage(File(dir.absolutePath)))
        assertEquals("Entry 22\n  full body\t行\r\n", readAcceptedExcerpt(File(dir.absolutePath), ids.last()))
    }

    @Test fun libraryIgnoresOldPrivateCapsulesOtherFilesSymlinksAndUnapprovedContent() {
        val dir = temporary.newFolder("private")
        val id = "hd-${UUID.randomUUID()}"
        val valid = File(writeAcceptedExcerpt(dir, id, "accepted"))
        val folder = valid.parentFile!!
        val outside = File(folder.parent, "hd-${UUID.randomUUID()}.txt").apply { writeText("old") }
        File(folder, "legacy.agctx.json").writeText("{}")
        File(folder, "notes.txt").writeText("other")
        File(folder, "hd-${UUID.randomUUID()}.txt").writeText("x".repeat(4097))
        File(folder, "hd-${UUID.randomUUID()}.txt").writeBytes(byteArrayOf(-1))
        Files.createSymbolicLink(File(folder, "hd-${UUID.randomUUID()}.txt").toPath(), outside.toPath())
        assertEquals(listOf(id), savedExcerptPage(dir).entries.map { it.id })
        assertNull(readAcceptedExcerpt(dir, outside.nameWithoutExtension))
        assertNull(readAcceptedExcerpt(dir, "../../escape"))
        assertEquals("old", outside.readText())
    }

    @Test fun receiptExpiryDropsOnlyTheExcerptRowsAndLeavesSavedFilesAvailable() {
        val generic = InboxItem(id = "legacy", kind = "capsule")
        val pending = InboxItem(id = "p", kind = "text_excerpt", receivedAt = now.minusSeconds(60).toString())
        val saved = InboxItem(id = "s", kind = "text_excerpt", status = "saved", decidedAt = now.minusSeconds(1800).toString())
        val rows = listOf(generic, pending, saved, pending.copy(receivedAt = now.minusSeconds(86400).toString()),
            saved.copy(decidedAt = now.minusSeconds(3600).toString()))
        assertEquals(listOf(generic, pending, saved), rows.pruneExcerptRows(now))
    }
}
