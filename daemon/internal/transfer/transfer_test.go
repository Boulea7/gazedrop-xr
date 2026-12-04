package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/events"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/notify"
)

func TestSanitizeFilenamePreventsTraversal(t *testing.T) {
	got := SanitizeFilename("../../etc/passwd", "file")
	if got != "passwd" {
		t.Fatalf("expected passwd, got %q", got)
	}
	got2 := SanitizeFilename(".../.env", "file")
	if got2 != "env" {
		t.Fatalf("expected leading dot stripped, got %q", got2)
	}
	got3 := SanitizeFilename(`C:\Users\alice\shot.png`, "image")
	if got3 != "shot.png" {
		t.Fatalf("expected shot.png, got %q", got3)
	}
}

func TestReceiveStreamSHA256AndCollisionHandling(t *testing.T) {
	tmp := t.TempDir()
	downloads := filepath.Join(tmp, "Downloads", "GazeDrop")
	staging := filepath.Join(tmp, "staging")

	mgr := NewManager(Options{
		DownloadsDir: downloads,
		StagingDir:   staging,
		Hub:          events.NewHub(),
		Notifier:     notify.New(false),
	})

	payload := []byte("GazeDrop XR high-speed LAN payload — look-to-lock relay")
	sum := sha256.Sum256(payload)
	hexSum := hex.EncodeToString(sum[:])

	rec1, err := mgr.ReceiveStream(ReceiveParams{
		SenderID:       "gd-pico-1",
		SenderName:     "Space Pro",
		Filename:       "capture.txt",
		Kind:           "file",
		TotalBytes:     int64(len(payload)),
		ExpectedSHA256: hexSum,
	}, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("ReceiveStream 1 failed: %v", err)
	}
	if rec1.Status != "pending_approval" || !rec1.SHA256Verified || rec1.SHA256 != hexSum {
		t.Fatalf("unexpected receipt 1: %+v", rec1)
	}
	if _, err := os.Stat(filepath.Join(downloads, "capture.txt")); !os.IsNotExist(err) {
		t.Fatal("file became visible in Downloads before approval")
	}
	rec1, err = mgr.FinalizePendingFile(rec1.TransferID)
	if err != nil {
		t.Fatal(err)
	}
	diskBytes, err := os.ReadFile(rec1.SavedPath)
	if err != nil || !bytes.Equal(diskBytes, payload) {
		t.Fatalf("saved file mismatch: err=%v", err)
	}

	// Second receive with same name should auto-suffix without overwriting.
	rec2, err := mgr.ReceiveStream(ReceiveParams{
		SenderID:       "gd-pico-1",
		SenderName:     "Space Pro",
		Filename:       "capture.txt",
		Kind:           "file",
		TotalBytes:     int64(len(payload)),
		ExpectedSHA256: hexSum,
	}, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("ReceiveStream 2 failed: %v", err)
	}
	rec2, err = mgr.FinalizePendingFile(rec2.TransferID)
	if err != nil {
		t.Fatal(err)
	}
	if rec2.SavedPath == rec1.SavedPath {
		t.Fatalf("expected collision-safe unique path, got duplicate %q", rec2.SavedPath)
	}

	// Corrupted SHA-256 must fail and leave no saved file.
	if _, err := mgr.ReceiveStream(ReceiveParams{
		SenderID:       "gd-pico-1",
		Filename:       "bad.txt",
		TotalBytes:     int64(len(payload)),
		ExpectedSHA256: "0000000000000000000000000000000000000000000000000000000000000000",
	}, bytes.NewReader(payload)); err == nil {
		t.Fatalf("expected SHA-256 mismatch error")
	}
}

func TestChunkedTransferAndConsentGate(t *testing.T) {
	tmp := t.TempDir()
	downloads := filepath.Join(tmp, "Downloads", "GazeDrop")
	staging := filepath.Join(tmp, "staging")

	var pendingID string
	mgr := NewManager(Options{
		DownloadsDir: downloads,
		StagingDir:   staging,
		Notifier:     notify.New(false),
		OnPendingFile: func(rec model.TransferRecord, _ string, _ []string) {
			pendingID = rec.TransferID
		},
	})
	_ = pendingID

	part1 := []byte("0123456789abcdef")
	part2 := []byte("fedcba9876543210")
	full := append(append([]byte(nil), part1...), part2...)
	sum := sha256.Sum256(full)
	hexSum := hex.EncodeToString(sum[:])

	rec, _, err := mgr.InitChunked(ReceiveParams{
		SenderID:       "gd-pico-2",
		SessionID:      "session-a",
		SenderName:     "Space Pro",
		Filename:       "chunked.bin",
		TotalBytes:     int64(len(full)),
		ExpectedSHA256: hexSum,
	})
	if err != nil {
		t.Fatalf("InitChunked failed: %v", err)
	}
	if _, err := mgr.WriteChunk(rec.TransferID, "session-a", 0, bytes.NewReader(part1)); err != nil {
		t.Fatalf("WriteChunk 1 failed: %v", err)
	}
	if _, err := mgr.WriteChunk(rec.TransferID, "session-a", int64(len(part1)), bytes.NewReader(part2)); err != nil {
		t.Fatalf("WriteChunk 2 failed: %v", err)
	}
	completed, err := mgr.CompleteChunked(rec.TransferID, "session-a", hexSum)
	if err != nil {
		t.Fatalf("CompleteChunked failed: %v", err)
	}
	if completed.Status != "pending_approval" {
		t.Fatalf("expected pending_approval, got %q", completed.Status)
	}
	if _, err := os.Stat(filepath.Join(downloads, "chunked.bin")); !os.IsNotExist(err) {
		t.Fatalf("file should not exist in Downloads before consent approval")
	}

	finalRec, err := mgr.FinalizePendingFile(rec.TransferID)
	if err != nil {
		t.Fatalf("FinalizePendingFile failed: %v", err)
	}
	if finalRec.Status != "completed" {
		t.Fatalf("expected completed after approval, got %q", finalRec.Status)
	}
	gotBytes, err := os.ReadFile(finalRec.SavedPath)
	if err != nil || !bytes.Equal(gotBytes, full) {
		t.Fatalf("chunked reassembly mismatch")
	}
}

func TestSendRequiresMatchingReceipt(t *testing.T) {
	mgr := NewManager(Options{DownloadsDir: t.TempDir(), StagingDir: t.TempDir()})
	payload := []byte("fixture")
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	good := model.TransferRecord{
		TransferID: "receiver-owned-id", Status: "pending_approval", SHA256Verified: true, SHA256: digest,
		BytesSent: int64(len(payload)), TotalBytes: int64(len(payload)),
	}
	for _, test := range []struct {
		name         string
		edit         func(*model.TransferRecord)
		wantVerified bool
	}{
		{"pending", func(*model.TransferRecord) {}, true},
		{"legacy completed is delivery only", func(r *model.TransferRecord) { r.Status = "completed" }, true},
		{"immediate decision is not a separate receipt", func(r *model.TransferRecord) { r.Status, r.RecipientDecision = "completed", "saved" }, true},
		{"wrong pairing", func(r *model.TransferRecord) { r.SessionID = "another-session" }, false},
		{"missing digest", func(r *model.TransferRecord) { r.SHA256 = "" }, false},
		{"different digest", func(r *model.TransferRecord) { r.SHA256 = strings.Repeat("0", 64) }, false},
		{"unverified", func(r *model.TransferRecord) { r.SHA256Verified = false }, false},
		{"wrong size", func(r *model.TransferRecord) { r.BytesSent-- }, false},
		{"unknown status", func(r *model.TransferRecord) { r.Status = "unknown" }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			receipt := good
			test.edit(&receipt)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-GazeDrop-Require-Consent") != "true" {
					t.Error("receiver confirmation was not requested")
				}
				received, err := io.ReadAll(r.Body)
				if err != nil || !bytes.Equal(received, payload) {
					t.Error("incomplete synthetic payload")
				}
				json.NewEncoder(w).Encode(receipt)
			}))
			defer srv.Close()
			got, err := mgr.SendFile(t.Context(), SendParams{TargetURL: srv.URL, SessionID: "paired-test", SessionToken: "test-fixture", Filename: "notes.txt", Content: payload})
			if (err == nil) != test.wantVerified || got.SHA256Verified != test.wantVerified || got.RecipientDecision != "" {
				t.Fatalf("verified %v error %v", got.SHA256Verified, err)
			}
		})
	}
}

func TestEmptyFileReceiptRequiresExplicitByteCounts(t *testing.T) {
	sum := sha256.Sum256(nil)
	digest := hex.EncodeToString(sum[:])
	for _, tc := range []struct {
		counts string
		valid  bool
	}{
		{``, false},
		{`,"bytes_sent":0`, false},
		{`,"total_bytes":0`, false},
		{`,"bytes_sent":0,"total_bytes":null`, false},
		{`,"bytes_sent":0,"total_bytes":0`, true},
	} {
		body := fmt.Sprintf(`{"transfer_id":"empty","sha256_verified":true,"sha256":%q%s}`, digest, tc.counts)
		if _, valid := readVerifiedReceipt(strings.NewReader(body), digest, 0); valid != tc.valid {
			t.Errorf("explicit counts %q: valid=%v", tc.counts, valid)
		}
	}
}

func TestReceiptDecisionMustBelongToTheDeliveredFile(t *testing.T) {
	payload := []byte("sample")
	sum := sha256.Sum256(payload)
	delivered := model.TransferRecord{TransferID: "receiver-own-id", SessionID: "pair", Status: "pending_approval", SHA256Verified: true, SHA256: hex.EncodeToString(sum[:]), TotalBytes: 6, BytesSent: 6}
	for name, modify := range map[string]func(*model.TransferRecord){
		"different file":       func(r *model.TransferRecord) { r.TransferID = "other" },
		"different pairing":    func(r *model.TransferRecord) { r.SessionID = "other" },
		"missing pairing":      func(r *model.TransferRecord) { r.SessionID = "" },
		"different checksum":   func(r *model.TransferRecord) { r.SHA256 = strings.Repeat("c", 64) },
		"different size":       func(r *model.TransferRecord) { r.TotalBytes++ },
		"different byte count": func(r *model.TransferRecord) { r.BytesSent++ },
		"different peer":       func(r *model.TransferRecord) { r.PeerID = "other" },
		"wrong direction":      func(r *model.TransferRecord) { r.Direction = "send" },
		"pending with decision": func(r *model.TransferRecord) {
			r.Status, r.RecipientDecision = "pending_approval", "saved"
		},
		"conflicting decision": func(r *model.TransferRecord) { r.RecipientDecision = "rejected" },
	} {
		t.Run(name, func(t *testing.T) {
			other := delivered
			other.Status = "completed"
			modify(&other)
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					json.NewEncoder(w).Encode(delivered)
				} else {
					json.NewEncoder(w).Encode(other)
				}
			}))
			defer peer.Close()
			mgr := NewManager(Options{DownloadsDir: t.TempDir(), StagingDir: t.TempDir()})
			rec, err := mgr.SendFile(t.Context(), SendParams{TargetURL: peer.URL, SessionID: delivered.SessionID, SessionToken: "fixture", Content: payload})
			if err != nil {
				t.Fatal(err)
			}
			session := model.GazeSession{TargetURL: peer.URL, Status: "locked", SessionID: delivered.SessionID, SessionToken: "fixture"}
			if _, err := mgr.RefreshReceipt(t.Context(), rec, session); err == nil {
				t.Fatal("accepted unrelated decision")
			}
			if original, ok := mgr.Get(rec.TransferID); !ok || original.Status != "pending_approval" || original.RecipientDecision != "" {
				t.Fatal("lost last confirmed delivery")
			}
		})
	}
}

func TestConcurrentApprovalPreservesSameNames(t *testing.T) {
	mgr := NewManager(Options{DownloadsDir: t.TempDir(), StagingDir: t.TempDir()})
	const n = 8
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		payload := fmt.Sprintf("note-%d", i)
		rec, err := mgr.ReceiveStream(ReceiveParams{Filename: "本地文件.txt", SessionID: "paired"}, strings.NewReader(payload))
		if err != nil {
			t.Fatal(err)
		}
		if rec.SHA256Verified {
			t.Fatal("missing sender checksum was marked verified")
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			saved, err := mgr.FinalizePendingFile(rec.TransferID)
			if err != nil {
				t.Error(err)
				return
			}
			got, err := os.ReadFile(saved.SavedPath)
			if err != nil || string(got) != payload {
				t.Error("approved file lost its original bytes")
			}
		}()
	}
	wg.Wait()
	files, err := os.ReadDir(mgr.opts.DownloadsDir)
	if err != nil || len(files) != n {
		t.Fatalf("got %d files after %d approvals", len(files), n)
	}
}
