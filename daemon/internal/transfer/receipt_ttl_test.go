package transfer

import (
	"os"
	"strings"
	"testing"
	"time"
)

// TestReceiptDecisionQueryOutlivesPairingTTL pins the T02/G1 Go-side contract:
// a receipt whose pairing TTL has elapsed but which is still inside the 24h
// retention window and whose HMAC capability matches remains queryable. The
// sender must learn a slow receiver decision (including a save made long after
// the 900s pairing cap) instead of being permanently unknown.
func TestReceiptDecisionQueryOutlivesPairingTTL(t *testing.T) {
	if !ReceiptRecoverySupported {
		t.Skip("persistent receipt journal is unsupported on this platform")
	}
	opts, p := receiptFixture(t)
	// Model a pairing credential whose clamped TTL (max 900s) already elapsed
	// before the slow decision happens. The receipt journal still lives 24h.
	p.ReceiptExpiresAt = time.Now().Add(-time.Minute)
	m := NewManager(opts)
	rec := receiveFixture(t, m, p)

	remote, managed, permitted := m.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken)
	if !managed || !permitted {
		t.Fatalf("HMAC-valid query past pairing TTL must be permitted: managed=%v permitted=%v", managed, permitted)
	}
	if remote.Status != "pending_approval" || remote.RecipientDecision != "" {
		t.Fatalf("late pending query returned %+v", remote)
	}

	// The capability is the HMAC token, not the live session: wrong token and
	// wrong session must still be rejected even though the TTL gate is gone.
	if _, managed, permitted := m.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, "not-the-token"); !managed || permitted {
		t.Fatalf("wrong token must be denied: managed=%v permitted=%v", managed, permitted)
	}
	if _, managed, permitted := m.LookupReadOnlyReceipt(rec.TransferID, "other-session", fakeToken); !managed || permitted {
		t.Fatalf("wrong session must be denied: managed=%v permitted=%v", managed, permitted)
	}
	if _, managed, permitted := m.LookupReadOnlyReceipt("missing-id", p.SessionID, fakeToken); managed || permitted {
		t.Fatalf("unknown receipt must not be managed: managed=%v permitted=%v", managed, permitted)
	}

	// The receiver owner approves after the pairing TTL has expired.
	saved, err := m.FinalizePendingFile(rec.TransferID)
	if err != nil || saved.RecipientDecision != "saved" || saved.Status != "completed" {
		t.Fatalf("late approval must still persist and save: %+v err=%v", saved, err)
	}

	// The original sender can now read the committed decision within 24h.
	remote, managed, permitted = m.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken)
	if !managed || !permitted {
		t.Fatalf("committed decision past pairing TTL must be queryable: managed=%v permitted=%v", managed, permitted)
	}
	if remote.Status != "completed" || remote.RecipientDecision != "saved" || !remote.SHA256Verified {
		t.Fatalf("late decision receipt wrong: %+v", remote)
	}
}

// TestReceiptRejectionQueryOutlivesPairingTTL covers the rejected branch with
// an expired pairing TTL, matching the T03 contract on the Android side.
func TestReceiptRejectionQueryOutlivesPairingTTL(t *testing.T) {
	if !ReceiptRecoverySupported {
		t.Skip("persistent receipt journal is unsupported on this platform")
	}
	opts, p := receiptFixture(t)
	p.ReceiptExpiresAt = time.Now().Add(-2 * time.Hour)
	m := NewManager(opts)
	rec := receiveFixture(t, m, p)

	if _, err := m.RejectPendingFile(rec.TransferID); err != nil {
		t.Fatalf("late rejection: %v", err)
	}
	remote, managed, permitted := m.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken)
	if !managed || !permitted {
		t.Fatalf("rejected decision past TTL must be queryable: managed=%v permitted=%v", managed, permitted)
	}
	if remote.Status != "rejected" || remote.RecipientDecision != "rejected" {
		t.Fatalf("expected rejected receipt, got %+v", remote)
	}
}

// TestReceiptQueryDeniedAfterRetention verifies the 24h outer bound still
// applies independently of the pairing TTL decoupling.
func TestReceiptQueryDeniedAfterRetention(t *testing.T) {
	if !ReceiptRecoverySupported {
		t.Skip("persistent receipt journal is unsupported on this platform")
	}
	tmp := t.TempDir()
	staging := tmp + "/staging"
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	m := NewManager(Options{LocalPeerID: "retention-receiver", StagingDir: staging, DownloadsDir: tmp + "/downloads"})
	now := time.Now().UTC()
	r := storedReceipt{
		Version: 1, ID: "old-receipt", Receiver: m.opts.LocalPeerID,
		Sender: "old-sender", SenderName: "Old Sender", Session: "old-session",
		Filename: "old.txt", MIME: "text/plain", Kind: "file", Size: 1,
		Digest:   strings.Repeat("ab", 32),
		Started:  now.Add(-25 * time.Hour).Format(time.RFC3339),
		Received: now.Add(-25 * time.Hour), TokenUntil: now.Add(-25 * time.Hour),
		State: "pending", Stage: ".old-receipt.upload-1.part", Fingerprint: comparison,
	}
	r.Proof = r.proof(ReceiptVerifier(fakeToken))
	if err := ensureReceiptDir(m.receiptDir()); err != nil {
		t.Fatal(err)
	}
	if err := m.writeReceipt(r); err != nil {
		t.Fatal(err)
	}
	m.setRecovered(r)

	if _, managed, permitted := m.LookupReadOnlyReceipt(r.ID, r.Session, fakeToken); !managed || permitted {
		t.Fatalf("receipt past 24h retention must be denied: managed=%v permitted=%v", managed, permitted)
	}
	if err := m.PruneRecovered(time.Now()); err != nil {
		t.Fatalf("prune expired receipts: %v", err)
	}
	m.mu.RLock()
	_, gone := m.recovered[r.ID]
	m.mu.RUnlock()
	if gone {
		t.Fatal("expired receipt was not pruned")
	}
}

// TestRevokedReceiptSessionDeniedPastTTL confirms explicit revocation remains
// an immediate fence even after the pairing TTL would otherwise have expired.
func TestRevokedReceiptSessionDeniedPastTTL(t *testing.T) {
	if !ReceiptRecoverySupported {
		t.Skip("persistent receipt journal is unsupported on this platform")
	}
	opts, p := receiptFixture(t)
	p.ReceiptExpiresAt = time.Now().Add(-time.Hour)
	m := NewManager(opts)
	rec := receiveFixture(t, m, p)

	found, err := m.RevokeReceiptSession(p.SessionID)
	if err != nil || !found {
		t.Fatalf("revoke session: found=%v err=%v", found, err)
	}
	if _, managed, permitted := m.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken); !managed || permitted {
		t.Fatalf("revoked session receipt must stay denied: managed=%v permitted=%v", managed, permitted)
	}
}
