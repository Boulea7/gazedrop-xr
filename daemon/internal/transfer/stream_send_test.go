package transfer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// TestSendFileStreamsSeekablePayload covers the T04 beam multipart path: a
// seekable stream is hashed once, rewound and uploaded without buffering the
// whole payload in memory, and the receiver gets the exact bytes and size.
func TestSendFileStreamsSeekablePayload(t *testing.T) {
	payload := bytes.Repeat([]byte("streaming-payload-"), 4096) // ~76 KiB
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])

	for _, tc := range []struct {
		name       string
		openStream func(t *testing.T) (io.ReadSeeker, int64, func())
	}{
		{
			name: "temp file with known size",
			openStream: func(t *testing.T) (io.ReadSeeker, int64, func()) {
				t.Helper()
				f, err := os.CreateTemp(t.TempDir(), "beam-stream-*.bin")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.Write(payload); err != nil {
					t.Fatal(err)
				}
				if _, err := f.Seek(0, io.SeekStart); err != nil {
					t.Fatal(err)
				}
				return f, int64(len(payload)), func() { _ = f.Close() }
			},
		},
		{
			name: "bytes reader without declared size",
			openStream: func(t *testing.T) (io.ReadSeeker, int64, func()) {
				t.Helper()
				return bytes.NewReader(payload), 0, func() {}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mgr := NewManager(Options{DownloadsDir: t.TempDir(), StagingDir: t.TempDir()})
			stream, size, closeStream := tc.openStream(t)
			defer closeStream()

			var received []byte
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				received, _ = io.ReadAll(r.Body)
				if got := r.Header.Get("X-GazeDrop-Size"); got != strconv.Itoa(len(payload)) {
					t.Errorf("X-GazeDrop-Size = %q, want %d", got, len(payload))
				}
				receipt := model.TransferRecord{
					TransferID: "stream-receipt-id", Status: "pending_approval",
					SHA256Verified: true, SHA256: digest,
					BytesSent: int64(len(payload)), TotalBytes: int64(len(payload)),
				}
				_ = json.NewEncoder(w).Encode(receipt)
			}))
			defer srv.Close()

			rec, err := mgr.SendFile(t.Context(), SendParams{
				TargetURL: srv.URL, SessionID: "stream-session", SessionToken: "stream-token",
				Filename: "stream.bin", Kind: "file", Stream: stream, StreamSize: size,
			})
			if err != nil {
				t.Fatalf("stream send failed: %v", err)
			}
			if rec.Status != "pending_approval" || !rec.SHA256Verified || rec.TotalBytes != int64(len(payload)) {
				t.Fatalf("unexpected record: %+v", rec)
			}
			if !bytes.Equal(received, payload) {
				t.Fatalf("receiver got %d bytes, want %d", len(received), len(payload))
			}
		})
	}
}
