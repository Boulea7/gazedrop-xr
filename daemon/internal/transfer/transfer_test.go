package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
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

	payload := []byte("GazeDrop XR high-speed LAN payload — 面壁者 vs 三体人")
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
	if rec1.Status != "completed" || !rec1.SHA256Verified || rec1.SHA256 != hexSum {
		t.Fatalf("unexpected receipt 1: %+v", rec1)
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
		DownloadsDir:   downloads,
		StagingDir:     staging,
		RequireConsent: true,
		Notifier:       notify.New(false),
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
		SenderName:     "Space Pro",
		Filename:       "chunked.bin",
		TotalBytes:     int64(len(full)),
		ExpectedSHA256: hexSum,
		RequireConsent: true,
	})
	if err != nil {
		t.Fatalf("InitChunked failed: %v", err)
	}
	if _, err := mgr.WriteChunk(rec.TransferID, 0, bytes.NewReader(part1)); err != nil {
		t.Fatalf("WriteChunk 1 failed: %v", err)
	}
	if _, err := mgr.WriteChunk(rec.TransferID, int64(len(part1)), bytes.NewReader(part2)); err != nil {
		t.Fatalf("WriteChunk 2 failed: %v", err)
	}
	completed, err := mgr.CompleteChunked(rec.TransferID, hexSum)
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
