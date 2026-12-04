package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestSenderLabelBoundaries pins the G2 regression: senderLabel trimmed before
// the 128-rune cap but never after it, so a name whose 128th rune was a space
// came back with a trailing space. The receipt self-consistency check then
// rejected the persisted label and the upload failed deterministically after
// the bytes had already arrived.
func TestSenderLabelBoundaries(t *testing.T) {
	spaceAtCap := strings.Repeat("a", 127) + " " + strings.Repeat("b", 40)
	exactCapTrailingSpace := strings.Repeat("a", 127) + " "
	leadingTrailing := "   Alice Example  "
	controlAndFormat := "Al\x00ice‍Bob"
	ideographic := strings.Repeat("中", 130)
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "empty", raw: "", want: ""},
		{name: "whitespace only", raw: "   \t\n", want: ""},
		{name: "plain short", raw: "Alice", want: "Alice"},
		{name: "surrounding whitespace", raw: leadingTrailing, want: "Alice Example"},
		{name: "control and format runes removed", raw: controlAndFormat, want: "AliceBob"},
		{name: "128 runes exactly", raw: strings.Repeat("a", 128), want: strings.Repeat("a", 128)},
		{name: "128th rune is space with more name after", raw: spaceAtCap, want: strings.Repeat("a", 127)},
		{name: "exact cap ending in space", raw: exactCapTrailingSpace, want: strings.Repeat("a", 127)},
		{name: "trailing space beyond cap is trimmed first", raw: strings.Repeat("a", 128) + " ", want: strings.Repeat("a", 128)},
		{name: "unicode capped at 128 runes", raw: ideographic, want: strings.Repeat("中", 128)},
		{name: "internal spaces preserved", raw: "Alice  Bob", want: "Alice  Bob"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := senderLabel(tc.raw)
			if got != tc.want {
				t.Fatalf("senderLabel(%q) = %q (%d runes), want %q (%d runes)",
					tc.raw, got, len([]rune(got)), tc.want, len([]rune(tc.want)))
			}
			if len([]rune(got)) > 128 {
				t.Fatalf("label exceeds 128 runes: %d", len([]rune(got)))
			}
			if got != strings.TrimSpace(got) {
				t.Fatalf("label has surrounding whitespace: %q", got)
			}
			// The canonical label must be stable under a second application;
			// storedReceipt.validate relies on exactly this equality.
			if again := senderLabel(got); again != got {
				t.Fatalf("senderLabel is not idempotent: first=%q second=%q", got, again)
			}
		})
	}
}

// TestSenderLabelReceiptSelfConsistency exercises the exact validate anchor
// from G2 for every boundary shape: a receipt built with senderLabel(raw) must
// pass storedReceipt.validate, and re-reading the journal must not drop it.
func TestSenderLabelReceiptSelfConsistency(t *testing.T) {
	if !ReceiptRecoverySupported {
		t.Skip("persistent receipt journal is unsupported on this platform")
	}
	rawNames := []string{
		strings.Repeat("a", 127) + " " + strings.Repeat("b", 40),
		strings.Repeat("a", 127) + " ",
		strings.Repeat("a", 128),
		"  " + strings.Repeat("长", 130) + "  ",
	}
	for i, raw := range rawNames {
		t.Run("shape-"+strconv.Itoa(i), func(t *testing.T) {
			tmp := t.TempDir()
			staging := filepath.Join(tmp, "staging")
			if err := os.MkdirAll(staging, 0o700); err != nil {
				t.Fatal(err)
			}
			m := NewManager(Options{
				LocalPeerID:  "label-receiver",
				StagingDir:   staging,
				DownloadsDir: filepath.Join(tmp, "downloads"),
			})
			label := senderLabel(raw)
			r := storedReceipt{
				Version: 1, ID: "label-check", Receiver: m.opts.LocalPeerID,
				Sender: "label-sender", SenderName: label, Session: "label-session",
				Filename: "note.txt", MIME: "text/plain", Kind: "file",
				Size: 1, Digest: strings.Repeat("ab", 32),
				Started: time.Now().UTC().Format(time.RFC3339), Received: time.Now().UTC(),
				TokenUntil: time.Now().Add(time.Hour).UTC(),
				State:      "pending", Stage: ".label-check.upload-1.part", Fingerprint: comparison,
			}
			if err := r.validate(m, r.ID); err != nil {
				t.Fatalf("pending receipt with canonical label %q failed validation: %v", label, err)
			}
			if err := ensureReceiptDir(m.receiptDir()); err != nil {
				t.Fatalf("ensure receipt dir: %v", err)
			}
			if err := m.writeReceipt(r); err != nil {
				t.Fatalf("write receipt: %v", err)
			}
			read, err := m.readReceipt(r.ID)
			if err != nil {
				t.Fatalf("read back receipt: %v", err)
			}
			if read.SenderName != label {
				t.Fatalf("journal label drifted: got %q want %q", read.SenderName, label)
			}
			rawJSON, err := os.ReadFile(filepath.Join(m.receiptDir(), r.ID+receiptSuffix))
			if err != nil {
				t.Fatal(err)
			}
			var onDisk struct {
				SenderName string `json:"sender_name"`
			}
			if err := json.Unmarshal(rawJSON, &onDisk); err != nil {
				t.Fatal(err)
			}
			if strings.HasSuffix(onDisk.SenderName, " ") {
				t.Fatalf("on-disk sender_name has trailing space: %q", onDisk.SenderName)
			}
		})
	}
}

// TestLongSpaceBoundaryLabelUploadSucceeds is the end-to-end G2 regression:
// the trigger name made persistPending fail after the full upload, so the
// sender received an error and no receipt existed for the decision.
func TestLongSpaceBoundaryLabelUploadSucceeds(t *testing.T) {
	if !ReceiptRecoverySupported {
		t.Skip("persistent receipt journal is unsupported on this platform")
	}
	payload := []byte("g2 label boundary payload")
	digest := sha256.Sum256(payload)
	rawName := strings.Repeat("a", 127) + " " + strings.Repeat("b", 40)

	tmp := t.TempDir()
	opts := Options{
		LocalPeerID:  "g2-receiver",
		StagingDir:   filepath.Join(tmp, "staging"),
		DownloadsDir: filepath.Join(tmp, "downloads"),
	}
	p := ReceiveParams{
		TransferID:         "g2-label-transfer",
		SessionID:          "g2-session",
		SenderID:           "g2-sender",
		SenderName:         rawName,
		Kind:               "file",
		Filename:           "g2.txt",
		TotalBytes:         int64(len(payload)),
		ExpectedSHA256:     hex.EncodeToString(digest[:]),
		ReceiptVerifier:    ReceiptVerifier(fakeToken),
		ReceiptExpiresAt:   time.Now().Add(time.Hour),
		ReceiptFingerprint: comparison,
	}
	m := NewManager(opts)
	rec, err := m.ReceiveStream(p, strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("upload with boundary sender label must succeed after bytes arrive: %v", err)
	}
	if rec.Status != "pending_approval" {
		t.Fatalf("status = %q, want pending_approval", rec.Status)
	}

	// The journal must contain the canonical label and remain queryable with
	// the original pairing capability.
	restarted := NewManager(opts)
	items, err := restarted.Restore()
	if err != nil || len(items) != 1 {
		t.Fatalf("restore: %v items=%d", err, len(items))
	}
	if items[0].Record.PeerName != senderLabel(rawName) {
		t.Fatalf("restored peer name %q want %q", items[0].Record.PeerName, senderLabel(rawName))
	}
	remote, managed, permitted := restarted.LookupReadOnlyReceipt(rec.TransferID, p.SessionID, fakeToken)
	if !managed || !permitted {
		t.Fatalf("boundary-label receipt not queryable: managed=%v permitted=%v", managed, permitted)
	}
	if remote.Status != "pending_approval" {
		t.Fatalf("remote receipt status = %q", remote.Status)
	}
}
