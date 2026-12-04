package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const recoveryPayload = "synthetic file held until the owner decides"
const fakeToken = "not-a-real-pairing-token-used-only-by-this-test"
const comparison = "90aaba13"

func receiptFixture(t *testing.T) (Options, ReceiveParams) {
	t.Helper()
	if !ReceiptRecoverySupported {
		t.Skip("this platform uses live consent without a persistent receipt journal")
	}
	tmp := t.TempDir()
	opts := Options{LocalPeerID: "test-receiver", StagingDir: filepath.Join(tmp, "staging"), DownloadsDir: filepath.Join(tmp, "downloads")}
	p := ReceiveParams{
		TransferID: "verified-file", SessionID: "original-session", SenderID: "original-sender", SenderName: "Private Sender",
		Kind: "file", Filename: "合成.txt", TotalBytes: int64(len(recoveryPayload)),
		ExpectedSHA256:  fmt.Sprintf("%x", sha256.Sum256([]byte(recoveryPayload))),
		ReceiptVerifier: ReceiptVerifier(fakeToken), ReceiptExpiresAt: time.Now().Add(time.Hour), ReceiptFingerprint: comparison,
		Sigil: "private-comparison-symbols", SigilSymbols: []string{"private-first-symbol"},
	}
	return opts, p
}

func receiveFixture(t *testing.T, m *Manager, p ReceiveParams) model.TransferRecord {
	t.Helper()
	rec, err := m.ReceiveStream(p, strings.NewReader(recoveryPayload))
	if err != nil || rec.Status != "pending_approval" {
		t.Fatalf("upload must reach the approval gate: %v (%s)", err, rec.Status)
	}
	return rec
}

func reopen(t *testing.T, opts Options, n int) (*Manager, []RestoredReceipt) {
	t.Helper()
	m := NewManager(opts)
	items, err := m.Restore()
	if err != nil || len(items) != n {
		t.Fatalf("recovered %d files, expected %d: %v", len(items), n, err)
	}
	return m, items
}

func TestVerifiedIncomingFileSurvivesManagerRestart(t *testing.T) {
	opts, p := receiptFixture(t)
	original := NewManager(opts)
	rec := receiveFixture(t, original, p)
	restarted, items := reopen(t, opts, 1)
	got, found := restarted.Get(rec.TransferID)
	if !found || got.Status != "pending_approval" || got.Filename != p.Filename || got.SessionID != p.SessionID ||
		got.PeerID != p.SenderID || got.PeerName != p.SenderName || got.SHA256 != p.ExpectedSHA256 || items[0].ComparisonFingerprint != comparison {
		t.Fatal("verified pending file or its original identity missing")
	}
	if _, err := os.Stat(opts.DownloadsDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a restart published a file before local consent")
	}
	path := filepath.Join(original.receiptDir(), rec.TransferID+receiptSuffix)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{fakeToken, p.ReceiptVerifier, p.Sigil, p.SigilSymbols[0], opts.DownloadsDir, opts.StagingDir} {
		if bytes.Contains(raw, []byte(forbidden)) {
			t.Fatal("journal retained unneeded private material")
		}
	}
	for _, pair := range [][2]string{{"new-session", fakeToken}, {p.SessionID, "new-token"}, {p.SessionID, ""}} {
		if _, managed, permitted := restarted.LookupReadOnlyReceipt(rec.TransferID, pair[0], pair[1]); !managed || permitted {
			t.Fatal("recovery must fence a different pairing")
		}
	}
	if _, managed, permitted := restarted.LookupReadOnlyReceipt("another-file", p.SessionID, fakeToken); managed || permitted {
		t.Fatal("receipt authority expanded to another file")
	}
	saved, err := restarted.FinalizePendingFile(rec.TransferID)
	if err != nil || saved.RecipientDecision != "saved" {
		t.Fatalf("save: %v", err)
	}
	data, err := os.ReadFile(saved.SavedPath)
	if err != nil || string(data) != recoveryPayload {
		t.Fatalf("saved bytes: %v", err)
	}
	after, items := reopen(t, opts, 1)
	raw, err = os.ReadFile(path)
	if err != nil || bytes.Contains(raw, []byte(p.SenderName)) || bytes.Contains(raw, []byte(comparison)) ||
		items[0].ComparisonFingerprint != "" || items[0].Record.SavedPath != "" || items[0].Record.PeerName != "" {
		t.Fatal("terminal record retained the comparison fingerprint")
	}
	remote, managed, allowed := after.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken)
	if !managed || !allowed || remote.RecipientDecision != "saved" || remote.SHA256 != p.ExpectedSHA256 ||
		remote.BytesSent != p.TotalBytes || remote.TotalBytes != p.TotalBytes || !remote.SHA256Verified ||
		remote.Filename != "" || remote.SavedPath != "" || remote.Sigil != "" || remote.PeerName != "" || remote.StagingPath != "" {
		t.Fatal("wrong scope or content in the remote receipt")
	}
	if _, err := after.FinalizePendingFile(rec.TransferID); err != nil {
		t.Fatal("idempotent save:", err)
	}
	if _, err := after.RejectPendingFile(rec.TransferID); err == nil {
		t.Fatal("reversed a committed decision")
	}
	files, _ := os.ReadDir(opts.DownloadsDir)
	if len(files) != 1 {
		t.Fatal("saved file twice")
	}
}

func TestRestoredChunkAndRejectedReceiptAreDurable(t *testing.T) {
	opts, p := receiptFixture(t)
	p.Kind = "image"
	m := NewManager(opts)
	rec, _, err := m.InitChunked(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.WriteChunk(rec.TransferID, p.SessionID, 5, strings.NewReader(recoveryPayload[5:])); err != nil {
		t.Fatal(err)
	}
	if _, err := m.WriteChunk(rec.TransferID, p.SessionID, 0, strings.NewReader(recoveryPayload[:5])); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CompleteChunked(rec.TransferID, p.SessionID, p.ExpectedSHA256); err != nil {
		t.Fatal(err)
	}
	restarted, _ := reopen(t, opts, 1)
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if _, err := restarted.RejectPendingFile(rec.TransferID); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	after, items := reopen(t, opts, 1)
	if items[0].Record.Status != "rejected" || items[0].ComparisonFingerprint != "" {
		t.Fatal("lost rejection")
	}
	old, managed, permitted := after.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken)
	if !managed || !permitted || old.RecipientDecision != "rejected" {
		t.Fatal("lost authenticated rejection receipt")
	}
	if _, err := os.Stat(rec.StagingPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected bytes still staged")
	}
	if _, err := os.Stat(opts.DownloadsDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected bytes saved")
	}
	found, err := after.RevokeReceiptSession(p.SessionID)
	if err != nil || !found {
		t.Fatalf("revoke: %v", err)
	}
	after, _ = reopen(t, opts, 1)
	if _, managed, permitted := after.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken); !managed || permitted {
		t.Fatal("revoked proof survived restart")
	}
}

func TestReceiptRecoveryIgnoresForeignLegacyAndUnverifiedStaging(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*ReceiveParams)
	}{
		{"clipboard", func(p *ReceiveParams) { p.Kind = "clipboard" }},
		{"capsule", func(p *ReceiveParams) { p.Kind = "capsule" }},
		{"missing-digest", func(p *ReceiveParams) { p.ExpectedSHA256 = "" }},
		{"missing-proof", func(p *ReceiveParams) { p.ReceiptVerifier = "" }},
		{"missing-comparison", func(p *ReceiveParams) { p.ReceiptFingerprint = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts, p := receiptFixture(t)
			tc.change(&p)
			receiveFixture(t, NewManager(opts), p)
			reopen(t, opts, 0)
		})
	}
	opts, p := receiptFixture(t)
	m := NewManager(opts)
	rec := receiveFixture(t, m, p)
	other := opts
	other.LocalPeerID = "other-receiver"
	reopen(t, other, 0)
	legacy := filepath.Join(opts.StagingDir, "gazedrop-legacy.part")
	if err := os.WriteFile(legacy, []byte("old upload"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rec.StagingPath, bytes.Repeat([]byte("x"), len(recoveryPayload)), 0600); err != nil {
		t.Fatal(err)
	}
	after, _ := reopen(t, opts, 0)
	if _, err := after.FinalizePendingFile(rec.TransferID); err == nil {
		t.Fatal("tampered bytes approved")
	}
	if err := after.PruneRecovered(time.Now().Add(48 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatal("touched unowned legacy staging")
	}
}

func TestReceiptSessionExpiryDoesNotDiscardTheOwnersFile(t *testing.T) {
	opts, p := receiptFixture(t)
	p.ReceiptExpiresAt = time.Now().Add(-time.Second)
	rec := receiveFixture(t, NewManager(opts), p)
	restarted, _ := reopen(t, opts, 1)
	// T02/G1 contract: the pairing TTL no longer gates the durable read-only
	// decision query; the HMAC-capable sender still sees the pending receipt
	// inside the 24h retention window after the session has expired.
	remote, managed, permitted := restarted.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken)
	if !managed || !permitted || remote.Status != "pending_approval" {
		t.Fatalf("durable receipt must remain queryable after pairing TTL: managed=%v permitted=%v remote=%+v", managed, permitted, remote)
	}
	if _, err := restarted.FinalizePendingFile(rec.TransferID); err != nil {
		t.Fatal("owner lost file:", err)
	}
	var expired []string
	opts.OnReceiptExpired = func(rec model.TransferRecord) { expired = append(expired, rec.TransferID) }
	after, _ := reopen(t, opts, 1)
	if err := after.PruneRecovered(time.Now().Add(receiptRetention)); err != nil {
		t.Fatal(err)
	}
	if len(expired) != 1 || expired[0] != rec.TransferID {
		t.Fatal("owner list did not forget expired receipt")
	}
	reopen(t, opts, 0)
	if _, err := os.Stat(filepath.Join(opts.DownloadsDir, p.Filename)); err != nil {
		t.Fatal("retention removed approved download")
	}
}

func TestInterruptedSaveRequiresTheExactPublishedInode(t *testing.T) {
	for _, published := range []bool{false, true} {
		t.Run(fmt.Sprintf("published-%v", published), func(t *testing.T) {
			opts, p := receiptFixture(t)
			m := NewManager(opts)
			rec := receiveFixture(t, m, p)
			r := m.recovered[rec.TransferID]
			r.State = "saving"
			if err := m.saveIntent(r); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(opts.DownloadsDir, 0700); err != nil {
				t.Fatal(err)
			}
			dest := filepath.Join(opts.DownloadsDir, p.Filename)
			if published {
				if err := os.Link(rec.StagingPath, dest); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(dest, []byte(recoveryPayload), 0600); err != nil {
				t.Fatal(err)
			}
			after, items := reopen(t, opts, 1)
			if (items[0].Record.Status == "completed") != published {
				t.Fatal("a name or digest was mistaken for a save")
			}
			if _, err := after.FinalizePendingFile(rec.TransferID); err != nil {
				t.Fatal(err)
			}
			files, err := os.ReadDir(opts.DownloadsDir)
			expected := 2
			if published {
				expected = 1
			}
			if err != nil || len(files) != expected {
				t.Fatal("saved duplicate or overwrote collision", err)
			}
		})
	}
}

func TestRecoveryRejectsSymlinksForeignRecordsAndOversizeMetadata(t *testing.T) {
	for _, change := range []string{"symlink", "receiver", "session", "stage", "oversize"} {
		t.Run(change, func(t *testing.T) {
			opts, p := receiptFixture(t)
			m := NewManager(opts)
			rec := receiveFixture(t, m, p)
			r := m.recovered[rec.TransferID]
			path := filepath.Join(m.receiptDir(), rec.TransferID+receiptSuffix)
			switch change {
			case "symlink":
				if err := os.Rename(rec.StagingPath, rec.StagingPath+".original"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(rec.StagingPath+".original", rec.StagingPath); err != nil {
					t.Fatal(err)
				}
			case "oversize":
				if err := os.WriteFile(path, bytes.Repeat([]byte("x"), maxReceiptJSON+1), 0600); err != nil {
					t.Fatal(err)
				}
			default:
				switch change {
				case "receiver":
					r.Receiver = "foreign"
				case "session":
					r.Session = ""
				case "stage":
					r.Stage = "../outside"
				}
				raw, _ := json.Marshal(r)
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			reopen(t, opts, 0)
		})
	}
}

func TestNamedContextFileRecoversAsBytesWithoutInterpretation(t *testing.T) {
	opts, p := receiptFixture(t)
	p.Filename, p.Kind = "文件.AGCTX.JSON", "file"
	p.SenderName = "一\u0000二\u202E" + strings.Repeat("名", 160)
	original := NewManager(opts)
	rec := receiveFixture(t, original, p)
	restarted, items := reopen(t, opts, 1)
	if got := items[0].Record; got.Kind != "file" || got.PeerName != "一二"+strings.Repeat("名", 126) {
		t.Fatal("typed file or display label changed on restart")
	}
	saved, err := restarted.FinalizePendingFile(rec.TransferID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(saved.SavedPath)
	if err != nil || string(raw) != recoveryPayload {
		t.Fatal("ordinary file did not retain its exact unparsed bytes")
	}
}

func TestRecoveryBoundsAbandonedReservationsAndActualBytes(t *testing.T) {
	opts, p := receiptFixture(t)
	p.TotalBytes = DefaultMaxBytes/2 + 1
	p.ReceiptExpiresAt = time.Now().Add(time.Minute)
	m := NewManager(opts)
	first, _, err := m.InitChunked(p)
	if err != nil {
		t.Fatal(err)
	}
	p.TransferID = "other-large-upload"
	if _, _, err := m.InitChunked(p); err == nil {
		t.Fatal("accepted more bytes than the spool can hold")
	}
	if err := m.PruneRecovered(p.ReceiptExpiresAt); err != nil {
		t.Fatal(err)
	}
	stopped, _ := m.Get(first.TransferID)
	if stopped.Status != "failed" || stopped.StagingPath != "" {
		t.Fatal("abandoned upload still occupies the intake")
	}
	p.TotalBytes, p.TransferID = 1, "wrong-size"
	if _, err := m.ReceiveStream(p, strings.NewReader(recoveryPayload)); err == nil {
		t.Fatal("accepted data beyond the reservation")
	}
	p.SenderName = ""
	p.TotalBytes, p.TransferID = int64(len(recoveryPayload)), "after-cleanup"
	receiveFixture(t, m, p)
	_, restored := reopen(t, opts, 1)
	if restored[0].Record.PeerName != p.SenderID {
		t.Fatal("missing name must use the authenticated original peer ID")
	}
}

func TestReceiptBindsEachFileEvenWithinOneSession(t *testing.T) {
	opts, a := receiptFixture(t)
	m := NewManager(opts)
	receiveFixture(t, m, a)
	b := a
	b.TransferID = "same-name-second"
	receiveFixture(t, m, b)
	ar, br := m.recovered[a.TransferID], m.recovered[b.TransferID]
	if ar.Proof == br.Proof {
		t.Fatal("receipt credentials can be swapped between files")
	}
	for _, change := range []func(*storedReceipt){
		func(r *storedReceipt) { r.Receiver += "-x" }, func(r *storedReceipt) { r.Sender += "-x" },
		func(r *storedReceipt) { r.Session += "-x" }, func(r *storedReceipt) { r.Size++ },
		func(r *storedReceipt) { r.Digest = strings.Repeat("a", 64) },
	} {
		mod := ar
		change(&mod)
		if mod.proof(ReceiptVerifier(fakeToken)) == ar.Proof {
			t.Fatal("omitted field from receipt binding")
		}
	}
	if _, err := m.FinalizePendingFile(a.TransferID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RejectPendingFile(b.TransferID); err != nil {
		t.Fatal(err)
	}
	restarted, _ := reopen(t, opts, 2)
	gotA, _, okA := restarted.LookupReadOnlyReceipt(a.TransferID, a.SessionID, fakeToken)
	gotB, _, okB := restarted.LookupReadOnlyReceipt(b.TransferID, b.SessionID, fakeToken)
	if !okA || !okB || gotA.RecipientDecision != "saved" || gotB.RecipientDecision != "rejected" {
		t.Fatal("crossed decisions for same-name files")
	}
}

func TestUnsupportedReceiverRetainsLiveFileConsent(t *testing.T) {
	if ReceiptRecoverySupported {
		t.Skip("this platform uses the persistent receiver journal")
	}
	tmp := t.TempDir()
	opts := Options{LocalPeerID: "receiver", DownloadsDir: filepath.Join(tmp, "downloads"), StagingDir: filepath.Join(tmp, "stage")}
	m := NewManager(opts)
	p := ReceiveParams{TransferID: "sample", SessionID: "session", SenderID: "sender", Kind: "file", Filename: "sample.txt",
		ExpectedSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(recoveryPayload))), ReceiptVerifier: ReceiptVerifier(fakeToken),
		ReceiptFingerprint: comparison, ReceiptExpiresAt: time.Now().Add(time.Hour)}
	rec := receiveFixture(t, m, p)
	if m.ReceiptDirectory() != "" {
		t.Fatal("unsupported receiver provisioned a journal")
	}
	if _, err := m.FinalizePendingFile(rec.TransferID); err != nil {
		t.Fatal(err)
	}
	items, err := m.Restore()
	if err != nil || len(items) != 0 {
		t.Fatal("unsupported receiver tried to restore a persistent journal")
	}
}

func TestCrashDuringRevocationFencesEveryOriginalReceipt(t *testing.T) {
	opts, p := receiptFixture(t)
	before := NewManager(opts)
	receiveFixture(t, before, p)
	q := p
	q.TransferID = "another-original-file"
	receiveFixture(t, before, q)
	// Stop after the atomic session fence but before the per-file erasures.
	if err := before.markRevoked(p.SessionID); err != nil {
		t.Fatal(err)
	}
	after, records := reopen(t, opts, 2)
	for _, item := range records {
		rec := item.Record
		if rec.Status != "pending_approval" {
			t.Fatal("revocation discarded owner's pending decision")
		}
		if _, managed, allowed := after.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken); !managed || allowed {
			t.Fatal("partially erased session remained readable")
		}
	}
}

func TestInterruptedCrossVolumeSaveUsesPreparedFileIdentity(t *testing.T) {
	opts, p := receiptFixture(t)
	m := NewManager(opts)
	rec := receiveFixture(t, m, p)
	if err := os.MkdirAll(opts.DownloadsDir, 0700); err != nil {
		t.Fatal(err)
	}
	r := m.recovered[rec.TransferID]
	r.State, r.Scratch = "saving", ".gazedrop-save-0123456789abcdeffedcba9876543210.part"
	tmp := filepath.Join(opts.DownloadsDir, r.Scratch)
	if err := verifiedCopy(rec.StagingPath, tmp, r.Size, r.Digest); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(tmp)
	if err != nil {
		t.Fatal(err)
	}
	r.Witness = fileIdentity(st)
	if err := m.saveIntent(r); err != nil {
		t.Fatal(err)
	}
	if err := renameExclusive(tmp, r.destination(opts.DownloadsDir)); err != nil {
		t.Fatal(err)
	}
	_, items := reopen(t, opts, 1)
	if items[0].Record.RecipientDecision != "saved" {
		t.Fatal("lost the committed cross-volume download")
	}
	data, err := os.ReadFile(r.destination(opts.DownloadsDir))
	if err != nil || string(data) != recoveryPayload {
		t.Fatal("published incomplete destination")
	}
}

func TestVerifiedEmptyChunkedFileRetainsConsent(t *testing.T) {
	opts, p := receiptFixture(t)
	p.SizeKnown, p.TotalBytes, p.ExpectedSHA256 = true, 0, ""
	m := NewManager(opts)
	item, _, err := m.InitChunked(p)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(nil))
	if _, err := m.CompleteChunked(item.TransferID, p.SessionID, digest); err != nil {
		t.Fatal(err)
	}
	restarted, items := reopen(t, opts, 1)
	if items[0].Record.SHA256 != digest || !items[0].Record.SHA256Verified || items[0].Record.TotalBytes != 0 {
		t.Fatal("empty file lost its verification")
	}
	out, err := restarted.FinalizePendingFile(item.TransferID)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Stat(out.SavedPath)
	if err != nil || f.Size() != 0 {
		t.Fatal("empty file not saved on explicit consent")
	}
}
