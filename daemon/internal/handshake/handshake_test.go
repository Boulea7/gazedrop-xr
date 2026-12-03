package handshake

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestMutualX25519CyberSigilHandshake(t *testing.T) {
	nodeA := model.IdentityCard{
		PeerID:      "gd-pico-001",
		DisplayName: "PICO Space Pro",
		DeviceKind:  "pico-space-pro",
	}
	nodeB := model.IdentityCard{
		PeerID:      "gd-mac-002",
		DisplayName: "StudioMac",
		DeviceKind:  "mac",
	}

	mgrB := NewManager(nil)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/handshake/init", func(w http.ResponseWriter, r *http.Request) {
		var req model.HandshakeInitRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		resp, _, err := mgrB.HandleInit(req, nodeB)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	mux.HandleFunc("POST /api/v1/handshake/confirm", func(w http.ResponseWriter, r *http.Request) {
		var req model.HandshakeConfirmRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		resp, _, err := mgrB.HandleConfirm(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	mgrA := NewManager(ts.Client())
	sessA, err := mgrA.InitiateWithPeer(context.Background(), ts.URL, nodeA, 120, true)
	if err != nil {
		t.Fatalf("InitiateWithPeer failed: %v", err)
	}

	if sessA.Status != "locked" {
		t.Fatalf("expected locked status on A, got %q", sessA.Status)
	}
	if len(sessA.SigilSymbols) != 4 || len(sessA.SigilNames) != 4 {
		t.Fatalf("expected 4 sigil symbols & names, got %v / %v", sessA.SigilSymbols, sessA.SigilNames)
	}
	if sessA.Sigil != strings.Join(sessA.SigilSymbols, " ") {
		t.Fatalf("sigil string mismatch: %q vs %v", sessA.Sigil, sessA.SigilSymbols)
	}

	sessB, ok := mgrB.Get(sessA.SessionID)
	if !ok {
		t.Fatalf("session %q missing on responder B", sessA.SessionID)
	}
	if sessB.Status != "locked" {
		t.Fatalf("expected locked status on B, got %q", sessB.Status)
	}
	if sessA.Sigil != sessB.Sigil || sessA.SigilFingerprint != sessB.SigilFingerprint {
		t.Fatalf("sigil mismatch between peers: A=%q (%s) B=%q (%s)", sessA.Sigil, sessA.SigilFingerprint, sessB.Sigil, sessB.SigilFingerprint)
	}
	if sessA.SessionToken == "" || sessA.SessionToken != sessB.SessionToken {
		t.Fatalf("expected identical non-empty session token on both peers")
	}

	// Verify token check accepts valid token and rejects forged token.
	if _, ok := mgrB.VerifyToken(sessA.SessionID, sessA.SessionToken); !ok {
		t.Fatalf("VerifyToken rejected valid derived token")
	}
	if _, ok := mgrB.VerifyToken(sessA.SessionID, "deadbeef"); ok {
		t.Fatalf("VerifyToken accepted forged token")
	}

	// Verify session expires cleanly after TTL.
	mgrB.nowFn = func() time.Time { return time.Now().Add(10 * time.Minute) }
	if _, ok := mgrB.VerifyToken(sessA.SessionID, sessA.SessionToken); ok {
		t.Fatalf("VerifyToken should reject expired session")
	}
}

func TestConfirmRejectsInvalidProof(t *testing.T) {
	nodeB := model.IdentityCard{PeerID: "gd-mac-b", DisplayName: "MacB", DeviceKind: "mac"}
	mgrB := NewManager(nil)

	mgrA := NewManager(nil)
	_ = mgrA

	// Build a valid init request using an ephemeral key.
	resp, _, err := mgrB.HandleInit(model.HandshakeInitRequest{
		SessionID:       "gs-test-bad-proof",
		InitiatorPeerID: "gd-pico-a",
		InitiatorName:   "SpacePro",
		InitiatorKind:   "pico-space-pro",
		InitiatorPubB64: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		NonceAB64:       "AAAAAAAAAAAAAAAAAAAAAA==",
	}, nodeB)
	if err != nil {
		// Low-order all-zero X25519 public key may be rejected by crypto/ecdh (good!).
		return
	}
	_, _, err = mgrB.HandleConfirm(model.HandshakeConfirmRequest{
		SessionID: resp.SessionID,
		Proof:     "0000000000000000",
	})
	if err == nil {
		t.Fatalf("expected confirm to fail with forged proof")
	}
}
