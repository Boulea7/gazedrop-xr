package handshake

import (
	"context"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func decodeHexMust(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("hex.DecodeString(%q): %v", s, err)
	}
	return b
}

// TestRFC7748VectorAndDeterministicCyberSigil proves that X25519 ECDH + HMAC-SHA256
// 4-symbol Cyber-Sigil, fingerprint, session token, and confirm proof are 100%
// deterministic across peers and match the RFC 7748 Section 6.1 official test vector.
func TestRFC7748VectorAndDeterministicCyberSigil(t *testing.T) {
	// Official RFC 7748 Section 6.1 X25519 test vector.
	alicePrivRaw := decodeHexMust(t, "77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a")
	alicePubWant := decodeHexMust(t, "8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a")
	bobPrivRaw := decodeHexMust(t, "5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb")
	bobPubWant := decodeHexMust(t, "de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f")
	sharedWant := decodeHexMust(t, "4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742")

	curve := ecdh.X25519()
	alicePriv, err := curve.NewPrivateKey(alicePrivRaw)
	if err != nil {
		t.Fatalf("NewPrivateKey(alice): %v", err)
	}
	bobPriv, err := curve.NewPrivateKey(bobPrivRaw)
	if err != nil {
		t.Fatalf("NewPrivateKey(bob): %v", err)
	}
	if hex.EncodeToString(alicePriv.PublicKey().Bytes()) != hex.EncodeToString(alicePubWant) {
		t.Fatalf("Alice RFC 7748 public key mismatch")
	}
	if hex.EncodeToString(bobPriv.PublicKey().Bytes()) != hex.EncodeToString(bobPubWant) {
		t.Fatalf("Bob RFC 7748 public key mismatch")
	}

	sharedAB, err := alicePriv.ECDH(bobPriv.PublicKey())
	if err != nil {
		t.Fatalf("Alice ECDH failed: %v", err)
	}
	sharedBA, err := bobPriv.ECDH(alicePriv.PublicKey())
	if err != nil {
		t.Fatalf("Bob ECDH failed: %v", err)
	}
	if hex.EncodeToString(sharedAB) != hex.EncodeToString(sharedWant) || hex.EncodeToString(sharedBA) != hex.EncodeToString(sharedWant) {
		t.Fatalf("RFC 7748 shared secret mismatch: AB=%x BA=%x want=%x", sharedAB, sharedBA, sharedWant)
	}

	nonceA := decodeHexMust(t, "000102030405060708090a0b0c0d0e0f")
	nonceB := decodeHexMust(t, "f0e0d0c0b0a090807060504030201000")
	sessionID := "gs-rfc7748-vector-001"

	matA, err := DeriveMaterial(sharedAB, alicePubWant, bobPubWant, nonceA, nonceB)
	if err != nil {
		t.Fatalf("DeriveMaterial(A): %v", err)
	}
	matB, err := DeriveMaterial(sharedBA, alicePubWant, bobPubWant, nonceA, nonceB)
	if err != nil {
		t.Fatalf("DeriveMaterial(B): %v", err)
	}

	// Independent reference calculation verifying exact wire spec formula.
	refSigilMAC := hmac.New(sha256.New, sharedWant)
	refSigilMAC.Write([]byte("gazedrop-v1:sigil:"))
	refSigilMAC.Write(alicePubWant)
	refSigilMAC.Write(bobPubWant)
	refSigilMAC.Write(nonceA)
	refSigilMAC.Write(nonceB)
	refSigilDigest := refSigilMAC.Sum(nil)

	var wantSymbols []string
	for i := 0; i < 4; i++ {
		wantSymbols = append(wantSymbols, SigilPalette[int(refSigilDigest[i]&0x0F)])
	}
	wantSigil := strings.Join(wantSymbols, " ")
	wantFP := hex.EncodeToString(refSigilDigest[:4])

	refTokenMAC := hmac.New(sha256.New, sharedWant)
	refTokenMAC.Write([]byte("gazedrop-v1:token:"))
	refTokenMAC.Write(alicePubWant)
	refTokenMAC.Write(bobPubWant)
	refTokenMAC.Write(nonceA)
	refTokenMAC.Write(nonceB)
	wantToken := hex.EncodeToString(refTokenMAC.Sum(nil))

	if matA.Sigil != wantSigil || matB.Sigil != wantSigil {
		t.Fatalf("sigil mismatch: A=%q B=%q want=%q", matA.Sigil, matB.Sigil, wantSigil)
	}
	if matA.SigilFingerprint != wantFP || matB.SigilFingerprint != wantFP || len(matA.SigilFingerprint) != 8 {
		t.Fatalf("fingerprint mismatch: A=%q B=%q want=%q", matA.SigilFingerprint, matB.SigilFingerprint, wantFP)
	}
	if matA.SessionToken != wantToken || matB.SessionToken != wantToken || len(matA.SessionToken) != 64 {
		t.Fatalf("session token mismatch: A=%q B=%q want=%q", matA.SessionToken, matB.SessionToken, wantToken)
	}
	proofA := ComputeConfirmProof(matA.SharedSecret, sessionID)
	proofB := ComputeConfirmProof(matB.SharedSecret, sessionID)
	if proofA != proofB || len(proofA) != 64 {
		t.Fatalf("confirm proof mismatch: A=%q B=%q", proofA, proofB)
	}

	// Lock against the normative Appendix A cross-platform test vector in docs/PROTOCOL.md.
	const (
		goldenSigil       = "◆ ⌘ △ ⬡"
		goldenFingerprint = "79739261"
		goldenToken       = "e782362398f9df42c4726f08d7c52afbf73cbaad90941954d51fe20c45a9ae9a"
		goldenConfirm     = "95e5cf64ad38dd9ff0188e7167f7d6b013b694b2fa8c06a00ea67786e07715ef"
	)
	if matA.Sigil != goldenSigil || matA.SigilFingerprint != goldenFingerprint ||
		matA.SessionToken != goldenToken || proofA != goldenConfirm {
		t.Fatalf("Appendix A vector drift: sigil=%q fp=%q tok=%q confirm=%q",
			matA.Sigil, matA.SigilFingerprint, matA.SessionToken, proofA)
	}

	// Domain separation: sigil digest, session token, and confirm proof MUST be distinct.
	if matA.SessionToken == hex.EncodeToString(refSigilDigest) {
		t.Fatalf("domain separation violated: session token equals sigil digest")
	}
	if matA.SessionToken == proofA {
		t.Fatalf("domain separation violated: session token equals confirm proof")
	}

	// Repeated derivations across 50 iterations must remain bit-exact.
	for i := 0; i < 50; i++ {
		again, err := DeriveMaterial(sharedAB, alicePubWant, bobPubWant, nonceA, nonceB)
		if err != nil {
			t.Fatalf("iteration %d failed: %v", i, err)
		}
		if again.Sigil != wantSigil || again.SigilFingerprint != wantFP || again.SessionToken != wantToken {
			t.Fatalf("non-deterministic derivation on iteration %d", i)
		}
	}
}

// TestTranscriptBindingAndRoleOrderSensitivity proves that flipping any single bit in
// any transcript input or swapping initiator/responder roles changes derived material.
func TestTranscriptBindingAndRoleOrderSensitivity(t *testing.T) {
	shared := decodeHexMust(t, "4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742")
	initPub := decodeHexMust(t, "8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a")
	respPub := decodeHexMust(t, "de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f")
	nonceA := decodeHexMust(t, "000102030405060708090a0b0c0d0e0f")
	nonceB := decodeHexMust(t, "f0e0d0c0b0a090807060504030201000")

	base, err := DeriveMaterial(shared, initPub, respPub, nonceA, nonceB)
	if err != nil {
		t.Fatalf("base DeriveMaterial: %v", err)
	}

	flipBit := func(src []byte, idx int) []byte {
		cp := append([]byte(nil), src...)
		cp[idx] ^= 0x01
		return cp
	}

	cases := []struct {
		name              string
		s, ip, rp, na, nb []byte
	}{
		{"flip_shared", flipBit(shared, 0), initPub, respPub, nonceA, nonceB},
		{"flip_init_pub", shared, flipBit(initPub, 15), respPub, nonceA, nonceB},
		{"flip_resp_pub", shared, initPub, flipBit(respPub, 31), nonceA, nonceB},
		{"flip_nonce_a", shared, initPub, respPub, flipBit(nonceA, 7), nonceB},
		{"flip_nonce_b", shared, initPub, respPub, nonceA, flipBit(nonceB, 15)},
		{"swap_pubkeys", shared, respPub, initPub, nonceA, nonceB},
		{"swap_nonces", shared, initPub, respPub, nonceB, nonceA},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DeriveMaterial(tc.s, tc.ip, tc.rp, tc.na, tc.nb)
			if err != nil {
				t.Fatalf("DeriveMaterial(%s): %v", tc.name, err)
			}
			if got.SessionToken == base.SessionToken {
				t.Fatalf("%s produced identical session token!", tc.name)
			}
			if got.SigilFingerprint == base.SigilFingerprint {
				t.Fatalf("%s produced identical sigil fingerprint!", tc.name)
			}
		})
	}
}

// TestDeriveMaterialAndHandleInitRejectMalformedOrLowOrderInputs exercises adversarial
// length, encoding, and RFC 7748 low-order curve point attacks.
func TestDeriveMaterialAndHandleInitRejectMalformedOrLowOrderInputs(t *testing.T) {
	valid32 := make([]byte, 32)
	valid32[0] = 9
	valid16 := make([]byte, 16)

	if _, err := DeriveMaterial(valid32[:31], valid32, valid32, valid16, valid16); err == nil {
		t.Fatalf("expected error for 31-byte shared secret")
	}
	if _, err := DeriveMaterial(valid32, valid32[:16], valid32, valid16, valid16); err == nil {
		t.Fatalf("expected error for short initPub")
	}
	if _, err := DeriveMaterial(valid32, valid32, valid32[:16], valid16, valid16); err == nil {
		t.Fatalf("expected error for short respPub")
	}
	if _, err := DeriveMaterial(valid32, valid32, valid32, valid16[:8], valid16); err == nil {
		t.Fatalf("expected error for short nonceA")
	}
	if _, err := DeriveMaterial(valid32, valid32, valid32, valid16, valid16[:15]); err == nil {
		t.Fatalf("expected error for short nonceB")
	}

	self := model.IdentityCard{PeerID: "gd-mac-resp", DisplayName: "ResponderMac", DeviceKind: "mac"}
	mgr := NewManager(nil)

	curve := ecdh.X25519()
	goodPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	goodPubB64 := base64.StdEncoding.EncodeToString(goodPriv.PublicKey().Bytes())
	goodNonceB64 := base64.StdEncoding.EncodeToString(valid16)

	// RFC 7748 low-order Curve25519 public keys that must yield all-zero shared secret & fail.
	lowOrderHex := []string{
		"0000000000000000000000000000000000000000000000000000000000000000", // 0
		"0100000000000000000000000000000000000000000000000000000000000000", // 1
		"e0eb7a7c3b41b8ae1656e3faf19fc46ada098deb9c32b1fd866205165f49b800", // order 8
		"5f9c95bca3508c24b1d0b1559c83ef5b04445cc4581c8e86d8224eddd09f1157", // order 8
		"ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f", // p - 1
	}

	badReqs := []struct {
		name string
		req  model.HandshakeInitRequest
	}{
		{
			name: "missing_session_id",
			req: model.HandshakeInitRequest{
				InitiatorPeerID: "gd-a",
				InitiatorPubB64: goodPubB64,
				NonceAB64:       goodNonceB64,
			},
		},
		{
			name: "missing_peer_id",
			req: model.HandshakeInitRequest{
				SessionID:       "gs-1",
				InitiatorPubB64: goodPubB64,
				NonceAB64:       goodNonceB64,
			},
		},
		{
			name: "corrupt_pub_base64",
			req: model.HandshakeInitRequest{
				SessionID:       "gs-2",
				InitiatorPeerID: "gd-a",
				InitiatorPubB64: "%%%not-base64%%%",
				NonceAB64:       goodNonceB64,
			},
		},
		{
			name: "short_pub_key",
			req: model.HandshakeInitRequest{
				SessionID:       "gs-3",
				InitiatorPeerID: "gd-a",
				InitiatorPubB64: base64.StdEncoding.EncodeToString(make([]byte, 16)),
				NonceAB64:       goodNonceB64,
			},
		},
		{
			name: "wrong_nonce_len",
			req: model.HandshakeInitRequest{
				SessionID:       "gs-4",
				InitiatorPeerID: "gd-a",
				InitiatorPubB64: goodPubB64,
				NonceAB64:       base64.StdEncoding.EncodeToString(make([]byte, 8)),
			},
		},
	}
	for i, h := range lowOrderHex {
		badReqs = append(badReqs, struct {
			name string
			req  model.HandshakeInitRequest
		}{
			name: "low_order_point_" + string(rune('0'+i)),
			req: model.HandshakeInitRequest{
				SessionID:       "gs-low-" + string(rune('0'+i)),
				InitiatorPeerID: "gd-attacker",
				InitiatorPubB64: base64.StdEncoding.EncodeToString(decodeHexMust(t, h)),
				NonceAB64:       goodNonceB64,
			},
		})
	}

	for _, tc := range badReqs {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := mgr.HandleInit(tc.req, self); err == nil {
				t.Fatalf("HandleInit(%s) unexpectedly succeeded", tc.name)
			}
		})
	}
	if len(mgr.List()) != 0 {
		t.Fatalf("failed HandleInit calls must not store sessions; got %d", len(mgr.List()))
	}
}

// TestInitiateWithPeerRejectsMITMTamperedSigilAndFingerprint proves an initiator aborts
// immediately if a MITM responder tampers with the Cyber-Sigil, fingerprint, or curve key.
func TestInitiateWithPeerRejectsMITMTamperedSigilAndFingerprint(t *testing.T) {
	nodeA := model.IdentityCard{PeerID: "gd-pico-a", DisplayName: "SpaceProA", DeviceKind: "pico-space-pro"}
	nodeB := model.IdentityCard{PeerID: "gd-mac-b", DisplayName: "StudioMacB", DeviceKind: "mac"}

	modes := []string{"tamper_sigil", "tamper_fingerprint", "low_order_resp_key", "bad_nonce_b"}
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			realResponder := NewManager(nil)
			confirmCalled := false

			mux := http.NewServeMux()
			mux.HandleFunc("POST /api/v1/handshake/init", func(w http.ResponseWriter, r *http.Request) {
				var req model.HandshakeInitRequest
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				resp, _, err := realResponder.HandleInit(req, nodeB)
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				switch mode {
				case "tamper_sigil":
					if resp.Sigil == "◈ ◈ ◈ ◈" {
						resp.Sigil = "⬡ ⬡ ⬡ ⬡"
					} else {
						resp.Sigil = "◈ ◈ ◈ ◈"
					}
				case "tamper_fingerprint":
					if resp.SigilFingerprint == "deadbeef" {
						resp.SigilFingerprint = "cafebabe"
					} else {
						resp.SigilFingerprint = "deadbeef"
					}
				case "low_order_resp_key":
					resp.ResponderPubB64 = base64.StdEncoding.EncodeToString(make([]byte, 32))
				case "bad_nonce_b":
					resp.NonceBB64 = base64.StdEncoding.EncodeToString(make([]byte, 4))
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(resp)
			})
			mux.HandleFunc("POST /api/v1/handshake/confirm", func(w http.ResponseWriter, r *http.Request) {
				confirmCalled = true
				http.Error(w, "should not be reached", http.StatusInternalServerError)
			})

			ts := httptest.NewServer(mux)
			defer ts.Close()

			mgrA := NewManager(ts.Client())
			if _, err := mgrA.InitiateWithPeer(context.Background(), ts.URL, nodeA, 120, true); err == nil {
				t.Fatalf("InitiateWithPeer(%s) must reject tampered handshake response", mode)
			}
			if confirmCalled {
				t.Fatalf("InitiateWithPeer(%s) sent confirm proof despite tampered init response!", mode)
			}
			if len(mgrA.List()) != 0 {
				t.Fatalf("InitiateWithPeer(%s) must not persist rejected session", mode)
			}
		})
	}
}

// TestTamperedExpiredRevokedAndCrossSessionTokensRejected thoroughly exercises
// token validation, confirm proof replay, TTL clamping, exact boundary expiry,
// revocation, and JSON confidentiality of SessionToken.
func TestTamperedExpiredRevokedAndCrossSessionTokensRejected(t *testing.T) {
	baseTime := time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)
	now := baseTime

	nodeB := model.IdentityCard{PeerID: "gd-mac-b", DisplayName: "StudioMac", DeviceKind: "mac"}
	mgrB := NewManager(nil)
	mgrB.nowFn = func() time.Time { return now }

	establish := func(t *testing.T, peerID string, ttl int) (model.GazeSession, []byte) {
		t.Helper()
		curve := ecdh.X25519()
		privA, err := curve.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		nonceA := make([]byte, NonceLen)
		if _, err := rand.Read(nonceA); err != nil {
			t.Fatal(err)
		}
		sid, err := newSessionID()
		if err != nil {
			t.Fatal(err)
		}
		resp, sessB, err := mgrB.HandleInit(model.HandshakeInitRequest{
			SessionID:       sid,
			InitiatorPeerID: peerID,
			InitiatorName:   "Peer-" + peerID,
			InitiatorKind:   "pico-space-pro",
			InitiatorPubB64: base64.StdEncoding.EncodeToString(privA.PublicKey().Bytes()),
			NonceAB64:       base64.StdEncoding.EncodeToString(nonceA),
			TTLSeconds:      ttl,
		}, nodeB)
		if err != nil {
			t.Fatalf("HandleInit: %v", err)
		}
		respPubRaw, _ := base64.StdEncoding.DecodeString(resp.ResponderPubB64)
		nonceB, _ := base64.StdEncoding.DecodeString(resp.NonceBB64)
		respPub, err := curve.NewPublicKey(respPubRaw)
		if err != nil {
			t.Fatal(err)
		}
		shared, err := privA.ECDH(respPub)
		if err != nil {
			t.Fatal(err)
		}
		mat, err := DeriveMaterial(shared, privA.PublicKey().Bytes(), respPubRaw, nonceA, nonceB)
		if err != nil {
			t.Fatal(err)
		}
		if mat.Sigil != resp.Sigil || mat.SessionToken != sessB.SessionToken {
			t.Fatalf("derived mismatch between peers")
		}
		return sessB, shared
	}

	// 1. Verify TTL clamping: 5s -> MinTTLSeconds (30s), 99999s -> MaxTTLSeconds (900s), 0 -> DefaultTTLSeconds (300s).
	sessMin, sharedMin := establish(t, "gd-min", 5)
	sessMax, sharedMax := establish(t, "gd-max", 99999)
	sessDef, _ := establish(t, "gd-def", 0)

	checkExp := func(label string, sess model.GazeSession, wantSec int) {
		t.Helper()
		exp, err := time.Parse(time.RFC3339, sess.ExpiresAt)
		if err != nil {
			t.Fatalf("%s parse expires_at: %v", label, err)
		}
		gotSec := int(exp.Sub(baseTime).Seconds())
		if gotSec != wantSec {
			t.Fatalf("%s TTL clamp mismatch: got %ds want %ds", label, gotSec, wantSec)
		}
	}
	checkExp("minTTL", sessMin, MinTTLSeconds)
	checkExp("maxTTL", sessMax, MaxTTLSeconds)
	checkExp("defTTL", sessDef, DefaultTTLSeconds)

	// 2. Confidentiality: GazeSession JSON MUST NEVER serialize SessionToken.
	rawJSON, err := json.Marshal(sessMin)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), sessMin.SessionToken) || strings.Contains(string(rawJSON), "session_token") {
		t.Fatalf("GazeSession JSON leaked session_token: %s", string(rawJSON))
	}

	// 3. Adversarial confirm proofs: forged, truncated, empty, cross-session replay.
	proofMin := ComputeConfirmProof(sharedMin, sessMin.SessionID)
	proofMax := ComputeConfirmProof(sharedMax, sessMax.SessionID)
	flippedProof := flipLastHexChar(proofMin)

	for _, badProof := range []string{"", " ", proofMin[:32], flippedProof, proofMax} {
		if _, _, err := mgrB.HandleConfirm(model.HandshakeConfirmRequest{
			SessionID: sessMin.SessionID,
			Proof:     badProof,
		}); err == nil {
			t.Fatalf("HandleConfirm accepted invalid/cross-session proof %q", badProof)
		}
	}
	// Unknown session must fail even with non-empty proof.
	if _, _, err := mgrB.HandleConfirm(model.HandshakeConfirmRequest{
		SessionID: "gs-nonexistent",
		Proof:     proofMin,
	}); err == nil {
		t.Fatalf("HandleConfirm accepted unknown session")
	}
	// Valid confirm succeeds and locks session.
	confResp, locked, err := mgrB.HandleConfirm(model.HandshakeConfirmRequest{
		SessionID: sessMin.SessionID,
		Proof:     proofMin,
	})
	if err != nil || confResp.Status != "locked" || locked.Status != "locked" {
		t.Fatalf("valid HandleConfirm failed: err=%v resp=%+v", err, confResp)
	}

	// 4. Adversarial VerifyToken checks: valid vs bit-flipped, truncated, padded, uppercase, cross-session.
	if _, ok := mgrB.VerifyToken(sessMin.SessionID, sessMin.SessionToken); !ok {
		t.Fatalf("VerifyToken rejected valid token before expiry")
	}
	badTokens := []struct {
		name string
		sid  string
		tok  string
	}{
		{"empty_sid", "", sessMin.SessionToken},
		{"empty_tok", sessMin.SessionID, ""},
		{"unknown_sid", "gs-unknown", sessMin.SessionToken},
		{"bit_flipped_tok", sessMin.SessionID, flipLastHexChar(sessMin.SessionToken)},
		{"truncated_tok", sessMin.SessionID, sessMin.SessionToken[:63]},
		{"extended_tok", sessMin.SessionID, sessMin.SessionToken + "0"},
		{"uppercase_tok", sessMin.SessionID, strings.ToUpper(sessMin.SessionToken)},
		{"cross_session_tok", sessMin.SessionID, sessMax.SessionToken},
		{"confirm_proof_as_tok", sessMin.SessionID, proofMin},
	}
	for _, tc := range badTokens {
		if _, ok := mgrB.VerifyToken(tc.sid, tc.tok); ok {
			t.Fatalf("VerifyToken(%s) accepted invalid token!", tc.name)
		}
	}

	// 5. Exact boundary expiry: valid at T+29s, EXPIRED at exact T+30s.
	now = baseTime.Add(29 * time.Second)
	if _, ok := mgrB.VerifyToken(sessMin.SessionID, sessMin.SessionToken); !ok {
		t.Fatalf("session should still be valid 1s before expiry")
	}
	now = baseTime.Add(30 * time.Second)
	if _, ok := mgrB.VerifyToken(sessMin.SessionID, sessMin.SessionToken); ok {
		t.Fatalf("session MUST expire at exact expiresAt boundary (T+30s)")
	}
	if _, ok := mgrB.Get(sessMin.SessionID); ok {
		t.Fatalf("expired session must be pruned from Get()")
	}

	// Confirming an expired unconfirmed session must also fail.
	now = baseTime.Add(301 * time.Second)
	if _, _, err := mgrB.HandleConfirm(model.HandshakeConfirmRequest{
		SessionID: sessDef.SessionID,
		Proof:     "anything",
	}); err == nil {
		t.Fatalf("HandleConfirm must reject expired session")
	}

	// The second session cannot authorize data until its proof is confirmed.
	if _, ok := mgrB.VerifyToken(sessMax.SessionID, sessMax.SessionToken); ok {
		t.Fatal("pending session authorized file access")
	}
	if _, _, err := mgrB.HandleConfirm(model.HandshakeConfirmRequest{SessionID: sessMax.SessionID, Proof: proofMax}); err != nil {
		t.Fatal(err)
	}
	// 6. Immediate revocation of active session invalidates VerifyToken and FindActiveByPeer.
	if _, ok := mgrB.VerifyToken(sessMax.SessionID, sessMax.SessionToken); !ok {
		t.Fatalf("sessMax should still be valid at T+301s")
	}
	revoked, ok := mgrB.Revoke(sessMax.SessionID)
	if !ok || revoked.Status != "closed" {
		t.Fatalf("Revoke failed: ok=%v status=%q", ok, revoked.Status)
	}
	if _, ok := mgrB.VerifyToken(sessMax.SessionID, sessMax.SessionToken); ok {
		t.Fatalf("revoked session token must be immediately rejected")
	}
	if _, ok := mgrB.FindActiveByPeer("gd-max", ""); ok {
		t.Fatalf("revoked session must not appear in FindActiveByPeer")
	}
}

// TestHandshakeManagerConcurrentAccessRaceFree hammers Manager from concurrent goroutines
// to verify race safety under `go test -race`.
func TestHandshakeManagerConcurrentAccessRaceFree(t *testing.T) {
	mgr := NewManager(nil)
	self := model.IdentityCard{PeerID: "gd-mac-conc", DisplayName: "ConcMac", DeviceKind: "mac"}
	curve := ecdh.X25519()

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			priv, err := curve.GenerateKey(rand.Reader)
			if err != nil {
				t.Errorf("GenerateKey: %v", err)
				return
			}
			nonce := make([]byte, NonceLen)
			_, _ = rand.Read(nonce)
			sid, _ := newSessionID()
			resp, sess, err := mgr.HandleInit(model.HandshakeInitRequest{
				SessionID:       sid,
				InitiatorPeerID: "gd-peer",
				InitiatorName:   "Peer",
				InitiatorKind:   "pico-space-pro",
				InitiatorPubB64: base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()),
				NonceAB64:       base64.StdEncoding.EncodeToString(nonce),
				TTLSeconds:      60,
			}, self)
			if err != nil {
				t.Errorf("HandleInit(%d): %v", idx, err)
				return
			}
			respPubRaw, _ := base64.StdEncoding.DecodeString(resp.ResponderPubB64)
			respPub, _ := curve.NewPublicKey(respPubRaw)
			shared, _ := priv.ECDH(respPub)
			proof := ComputeConfirmProof(shared, sid)

			_, _, _ = mgr.HandleConfirm(model.HandshakeConfirmRequest{SessionID: sid, Proof: proof})
			_, _ = mgr.VerifyToken(sid, sess.SessionToken)
			_ = mgr.List()
			_, _ = mgr.FindActiveByPeer("gd-peer", "")
			if idx%2 == 0 {
				_, _ = mgr.Revoke(sid)
			}
		}(i)
	}
	wg.Wait()
}

func flipLastHexChar(s string) string {
	if s == "" {
		return "0"
	}
	last := s[len(s)-1]
	repl := byte('0')
	if last == '0' {
		repl = '1'
	}
	return s[:len(s)-1] + string(repl)
}
