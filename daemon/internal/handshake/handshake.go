package handshake

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const (
	DefaultTTLSeconds = 300
	MinTTLSeconds     = 30
	// MaxTTLSeconds bounds the live pairing session (init/confirm and the
	// upload window). It deliberately does not bound durable receiver receipt
	// decision queries: those are authorized by the receipt HMAC and kept for
	// transfer.receiptRetention (24h), so a slow owner decision past the
	// pairing TTL remains observable to the original sender (G1/T02).
	MaxTTLSeconds  = 900
	NonceLen       = 16
	X25519KeyLen   = 32
)

// SigilPalette defines the 16 high-contrast geometric glyphs used for 4-symbol Cyber-Sigils.
var SigilPalette = [16]string{
	"◈", "⬡", "△", "⌘",
	"◇", "○", "◎", "▲",
	"▽", "◆", "●", "✦",
	"✧", "★", "❖", "⟐",
}

// SigilNames provides ASCII-safe canonical icon identifiers matching SigilPalette indices.
var SigilNames = [16]string{
	"diamond", "hex", "triangle", "command",
	"hollow_diamond", "circle", "target", "up_tri",
	"down_tri", "solid_diamond", "dot", "star4",
	"sparkle", "star5", "lozenge", "prism",
}

// DerivedMaterial contains deterministic Cyber-Sigil and authentication keys derived from X25519 ECDH.
type DerivedMaterial struct {
	Sigil            string
	SigilSymbols     []string
	SigilNames       []string
	SigilFingerprint string
	SessionToken     string
	SharedSecret     []byte
}

// DeriveMaterial computes the deterministic 4-symbol Cyber-Sigil and short-lived session token.
// Both peers independently derive identical output from the X25519 shared secret and handshake transcript.
func DeriveMaterial(sharedSecret, initPub, respPub, nonceA, nonceB []byte) (DerivedMaterial, error) {
	if len(sharedSecret) != X25519KeyLen {
		return DerivedMaterial{}, errors.New("invalid X25519 shared secret length")
	}
	if len(initPub) != X25519KeyLen || len(respPub) != X25519KeyLen {
		return DerivedMaterial{}, errors.New("invalid X25519 public key length")
	}
	if len(nonceA) != NonceLen || len(nonceB) != NonceLen {
		return DerivedMaterial{}, errors.New("invalid handshake nonce length")
	}

	sigilMac := hmac.New(sha256.New, sharedSecret)
	sigilMac.Write([]byte("gazedrop-v1:sigil:"))
	sigilMac.Write(initPub)
	sigilMac.Write(respPub)
	sigilMac.Write(nonceA)
	sigilMac.Write(nonceB)
	sigilDigest := sigilMac.Sum(nil)

	fingerprint := hex.EncodeToString(sigilDigest[:4])
	symbols := ComparisonSymbols(fingerprint)

	tokenMac := hmac.New(sha256.New, sharedSecret)
	tokenMac.Write([]byte("gazedrop-v1:token:"))
	tokenMac.Write(initPub)
	tokenMac.Write(respPub)
	tokenMac.Write(nonceA)
	tokenMac.Write(nonceB)
	sessionToken := hex.EncodeToString(tokenMac.Sum(nil))

	secretCopy := make([]byte, len(sharedSecret))
	copy(secretCopy, sharedSecret)

	return DerivedMaterial{
		Sigil:            strings.Join(symbols, " "),
		SigilSymbols:     symbols,
		SigilNames:       ComparisonNames(symbols),
		SigilFingerprint: fingerprint,
		SessionToken:     sessionToken,
		SharedSecret:     secretCopy,
	}, nil
}

// ComparisonSymbols reconstructs the public four-symbol display, which cannot authorize a request.
func ComparisonSymbols(fingerprint string) []string {
	if len(fingerprint) != 8 {
		return nil
	}
	b, err := hex.DecodeString(fingerprint)
	if err != nil {
		return nil
	}
	symbols := make([]string, len(b))
	for i, v := range b {
		symbols[i] = SigilPalette[v&15]
	}
	return symbols
}

// ComparisonNames gives each displayed symbol its canonical spoken identifier.
func ComparisonNames(symbols []string) []string {
	if len(symbols) != 4 {
		return nil
	}
	names := make([]string, len(symbols))
	for i, symbol := range symbols {
		index := slices.Index(SigilPalette[:], symbol)
		if index < 0 {
			return nil
		}
		names[i] = SigilNames[index]
	}
	return names
}

// ComputeConfirmProof calculates the HMAC-SHA256 proof binding a session_id to the shared secret.
func ComputeConfirmProof(sharedSecret []byte, sessionID string) string {
	mac := hmac.New(sha256.New, sharedSecret)
	mac.Write([]byte("gazedrop-v1:confirm:"))
	mac.Write([]byte(sessionID))
	return hex.EncodeToString(mac.Sum(nil))
}

type sessionRecord struct {
	session      model.GazeSession
	sharedSecret []byte
	expiresAt    time.Time
}

// Manager maintains ephemeral X25519 Gaze-Lock sessions.
type Manager struct {
	mu         sync.RWMutex
	sessions   map[string]*sessionRecord
	httpClient *http.Client
	nowFn      func() time.Time
}

// NewManager creates a new handshake manager.
func NewManager(httpClient *http.Client) *Manager {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	return &Manager{
		sessions:   make(map[string]*sessionRecord),
		httpClient: httpClient,
		nowFn:      time.Now,
	}
}

// clampTTL normalizes a requested pairing lifetime to [MinTTLSeconds,
// MaxTTLSeconds], defaulting to DefaultTTLSeconds for non-positive requests.
// The clamped value expires the in-memory handshake session only; persisted
// receipt decisions outlive it under the 24h receipt retention contract.
func clampTTL(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = DefaultTTLSeconds
	}
	if seconds < MinTTLSeconds {
		seconds = MinTTLSeconds
	}
	if seconds > MaxTTLSeconds {
		seconds = MaxTTLSeconds
	}
	return time.Duration(seconds) * time.Second
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

func newSessionID() (string, error) {
	b, err := randomBytes(12)
	if err != nil {
		return "", err
	}
	return "gs-" + hex.EncodeToString(b), nil
}

// HandleInit processes an incoming X25519 Gaze-Lock handshake from a remote peer.
func (m *Manager) HandleInit(req model.HandshakeInitRequest, self model.IdentityCard) (model.HandshakeInitResponse, model.GazeSession, error) {
	if strings.TrimSpace(req.SessionID) == "" {
		return model.HandshakeInitResponse{}, model.GazeSession{}, errors.New("session_id is required")
	}
	if strings.TrimSpace(req.InitiatorPeerID) == "" {
		return model.HandshakeInitResponse{}, model.GazeSession{}, errors.New("initiator_peer_id is required")
	}
	initPubRaw, err := base64.StdEncoding.DecodeString(req.InitiatorPubB64)
	if err != nil || len(initPubRaw) != X25519KeyLen {
		return model.HandshakeInitResponse{}, model.GazeSession{}, errors.New("invalid initiator_pub_b64")
	}
	nonceA, err := base64.StdEncoding.DecodeString(req.NonceAB64)
	if err != nil || len(nonceA) != NonceLen {
		return model.HandshakeInitResponse{}, model.GazeSession{}, errors.New("invalid nonce_a_b64")
	}

	curve := ecdh.X25519()
	initPubKey, err := curve.NewPublicKey(initPubRaw)
	if err != nil {
		return model.HandshakeInitResponse{}, model.GazeSession{}, fmt.Errorf("parse initiator X25519 key: %w", err)
	}
	respPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return model.HandshakeInitResponse{}, model.GazeSession{}, fmt.Errorf("generate responder X25519 key: %w", err)
	}
	shared, err := respPriv.ECDH(initPubKey)
	if err != nil {
		return model.HandshakeInitResponse{}, model.GazeSession{}, fmt.Errorf("compute X25519 ECDH: %w", err)
	}
	nonceB, err := randomBytes(NonceLen)
	if err != nil {
		return model.HandshakeInitResponse{}, model.GazeSession{}, err
	}

	respPubRaw := respPriv.PublicKey().Bytes()
	mat, err := DeriveMaterial(shared, initPubRaw, respPubRaw, nonceA, nonceB)
	if err != nil {
		return model.HandshakeInitResponse{}, model.GazeSession{}, err
	}

	now := m.nowFn().UTC()
	ttl := clampTTL(req.TTLSeconds)
	exp := now.Add(ttl)

	peerName := strings.TrimSpace(req.InitiatorName)
	if peerName == "" {
		peerName = req.InitiatorPeerID
	}

	sess := model.GazeSession{
		SessionID:        req.SessionID,
		PeerID:           req.InitiatorPeerID,
		PeerName:         peerName,
		PeerKind:         req.InitiatorKind,
		Sigil:            mat.Sigil,
		SigilSymbols:     mat.SigilSymbols,
		SigilNames:       mat.SigilNames,
		SigilFingerprint: mat.SigilFingerprint,
		Status:           "awaiting_confirm",
		CreatedAt:        now.Format(time.RFC3339),
		ExpiresAt:        exp.Format(time.RFC3339),
		SessionToken:     mat.SessionToken,
	}

	m.mu.Lock()
	m.pruneLocked(now)
	if _, exists := m.sessions[sess.SessionID]; exists {
		m.mu.Unlock()
		return model.HandshakeInitResponse{}, model.GazeSession{}, errors.New("pairing identifier already in use")
	}
	m.sessions[sess.SessionID] = &sessionRecord{
		session:      sess,
		sharedSecret: mat.SharedSecret,
		expiresAt:    exp,
	}
	m.mu.Unlock()

	resp := model.HandshakeInitResponse{
		SessionID:        sess.SessionID,
		ResponderPeerID:  self.PeerID,
		ResponderName:    self.DisplayName,
		ResponderKind:    self.DeviceKind,
		ResponderPubB64:  base64.StdEncoding.EncodeToString(respPubRaw),
		NonceBB64:        base64.StdEncoding.EncodeToString(nonceB),
		Sigil:            mat.Sigil,
		SigilSymbols:     mat.SigilSymbols,
		SigilNames:       mat.SigilNames,
		SigilFingerprint: mat.SigilFingerprint,
		Status:           sess.Status,
		ExpiresAt:        sess.ExpiresAt,
	}
	return resp, sess, nil
}

// HandleConfirm validates the peer's HMAC proof and marks the session locked.
func (m *Manager) HandleConfirm(req model.HandshakeConfirmRequest) (model.HandshakeConfirmResponse, model.GazeSession, error) {
	if strings.TrimSpace(req.SessionID) == "" || strings.TrimSpace(req.Proof) == "" {
		return model.HandshakeConfirmResponse{}, model.GazeSession{}, errors.New("session_id and proof are required")
	}

	now := m.nowFn().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)

	rec, ok := m.sessions[req.SessionID]
	if !ok {
		return model.HandshakeConfirmResponse{}, model.GazeSession{}, errors.New("session not found or expired")
	}
	expected := ComputeConfirmProof(rec.sharedSecret, req.SessionID)
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(req.Proof)), []byte(expected)) != 1 {
		return model.HandshakeConfirmResponse{}, model.GazeSession{}, errors.New("invalid handshake confirm proof")
	}
	rec.session.Status = "locked"
	return model.HandshakeConfirmResponse{
		SessionID: rec.session.SessionID,
		Status:    rec.session.Status,
		Sigil:     rec.session.Sigil,
		ExpiresAt: rec.session.ExpiresAt,
	}, rec.session, nil
}

// InitiateWithPeer establishes an ephemeral X25519 Gaze-Lock session against a remote peer URL.
func (m *Manager) InitiateWithPeer(ctx context.Context, targetURL string, self model.IdentityCard, ttlSeconds int, autoConfirm bool) (model.GazeSession, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	if baseURL == "" {
		return model.GazeSession{}, errors.New("target URL is required")
	}

	curve := ecdh.X25519()
	initPriv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return model.GazeSession{}, fmt.Errorf("generate initiator X25519 key: %w", err)
	}
	nonceA, err := randomBytes(NonceLen)
	if err != nil {
		return model.GazeSession{}, err
	}
	sessionID, err := newSessionID()
	if err != nil {
		return model.GazeSession{}, err
	}

	initPubRaw := initPriv.PublicKey().Bytes()
	initReq := model.HandshakeInitRequest{
		SessionID:       sessionID,
		InitiatorPeerID: self.PeerID,
		InitiatorName:   self.DisplayName,
		InitiatorKind:   self.DeviceKind,
		InitiatorPubB64: base64.StdEncoding.EncodeToString(initPubRaw),
		NonceAB64:       base64.StdEncoding.EncodeToString(nonceA),
		TTLSeconds:      ttlSeconds,
	}

	bodyBytes, err := json.Marshal(initReq)
	if err != nil {
		return model.GazeSession{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/handshake/init", bytes.NewReader(bodyBytes))
	if err != nil {
		return model.GazeSession{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	httpResp, err := m.httpClient.Do(httpReq)
	if err != nil {
		return model.GazeSession{}, fmt.Errorf("handshake init request failed: %w", err)
	}
	defer httpResp.Body.Close()
	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return model.GazeSession{}, fmt.Errorf("peer rejected pairing initialization (HTTP %d)", httpResp.StatusCode)
	}

	var initResp model.HandshakeInitResponse
	if err := json.NewDecoder(io.LimitReader(httpResp.Body, 64*1024)).Decode(&initResp); err != nil {
		return model.GazeSession{}, fmt.Errorf("decode handshake init response: %w", err)
	}

	if initResp.SessionID != sessionID || strings.TrimSpace(initResp.ResponderPeerID) == "" {
		return model.GazeSession{}, errors.New("peer returned an unrelated pairing")
	}
	respPubRaw, err := base64.StdEncoding.DecodeString(initResp.ResponderPubB64)
	if err != nil || len(respPubRaw) != X25519KeyLen {
		return model.GazeSession{}, errors.New("peer returned invalid responder_pub_b64")
	}
	nonceB, err := base64.StdEncoding.DecodeString(initResp.NonceBB64)
	if err != nil || len(nonceB) != NonceLen {
		return model.GazeSession{}, errors.New("peer returned invalid nonce_b_b64")
	}

	respPubKey, err := curve.NewPublicKey(respPubRaw)
	if err != nil {
		return model.GazeSession{}, fmt.Errorf("parse responder X25519 key: %w", err)
	}
	shared, err := initPriv.ECDH(respPubKey)
	if err != nil {
		return model.GazeSession{}, fmt.Errorf("compute initiator ECDH: %w", err)
	}

	mat, err := DeriveMaterial(shared, initPubRaw, respPubRaw, nonceA, nonceB)
	if err != nil {
		return model.GazeSession{}, err
	}
	if initResp.Sigil != mat.Sigil {
		return model.GazeSession{}, errors.New("peer pairing codes do not match")
	}
	if initResp.SigilFingerprint != "" && initResp.SigilFingerprint != mat.SigilFingerprint {
		return model.GazeSession{}, fmt.Errorf("cyber-sigil fingerprint mismatch")
	}

	now := m.nowFn().UTC()
	exp := now.Add(clampTTL(ttlSeconds))
	if parsed, err := time.Parse(time.RFC3339, initResp.ExpiresAt); err == nil && parsed.After(now) {
		exp = parsed
	}

	status := "awaiting_confirm"
	if autoConfirm {
		proof := ComputeConfirmProof(mat.SharedSecret, sessionID)
		confirmBody, _ := json.Marshal(model.HandshakeConfirmRequest{
			SessionID: sessionID,
			Proof:     proof,
		})
		cReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/handshake/confirm", bytes.NewReader(confirmBody))
		if err != nil {
			return model.GazeSession{}, err
		}
		cReq.Header.Set("Content-Type", "application/json")
		cResp, err := m.httpClient.Do(cReq)
		if err != nil {
			return model.GazeSession{}, fmt.Errorf("handshake confirm request failed: %w", err)
		}
		defer cResp.Body.Close()
		if cResp.StatusCode < 200 || cResp.StatusCode >= 300 {
			return model.GazeSession{}, fmt.Errorf("peer rejected pairing confirmation (HTTP %d)", cResp.StatusCode)
		}
		var confirmation model.HandshakeConfirmResponse
		if err := json.NewDecoder(io.LimitReader(cResp.Body, 16*1024)).Decode(&confirmation); err != nil ||
			confirmation.SessionID != sessionID || confirmation.Status != "locked" || confirmation.Sigil != mat.Sigil {
			return model.GazeSession{}, errors.New("peer did not confirm the negotiated pairing")
		}
		status = "locked"
	}

	peerName := strings.TrimSpace(initResp.ResponderName)
	if peerName == "" {
		peerName = initResp.ResponderPeerID
	}
	sess := model.GazeSession{
		SessionID:        sessionID,
		PeerID:           initResp.ResponderPeerID,
		PeerName:         peerName,
		PeerKind:         initResp.ResponderKind,
		TargetURL:        baseURL,
		Sigil:            mat.Sigil,
		SigilSymbols:     mat.SigilSymbols,
		SigilNames:       mat.SigilNames,
		SigilFingerprint: mat.SigilFingerprint,
		Status:           status,
		CreatedAt:        now.Format(time.RFC3339),
		ExpiresAt:        exp.Format(time.RFC3339),
		SessionToken:     mat.SessionToken,
	}

	m.mu.Lock()
	m.pruneLocked(now)
	m.sessions[sess.SessionID] = &sessionRecord{
		session:      sess,
		sharedSecret: mat.SharedSecret,
		expiresAt:    exp,
	}
	m.mu.Unlock()

	return sess, nil
}

// VerifyToken checks whether (sessionID, token) matches an active non-expired Gaze-Lock session.
func (m *Manager) VerifyToken(sessionID, token string) (model.GazeSession, bool) {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(token) == "" {
		return model.GazeSession{}, false
	}
	now := m.nowFn().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)

	rec, ok := m.sessions[sessionID]
	if !ok || rec.session.Status != "locked" {
		return model.GazeSession{}, false
	}
	if subtle.ConstantTimeCompare([]byte(token), []byte(rec.session.SessionToken)) != 1 {
		return model.GazeSession{}, false
	}
	return rec.session, true
}

// Get returns a session by ID if still valid.
func (m *Manager) Get(sessionID string) (model.GazeSession, bool) {
	now := m.nowFn().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)

	rec, ok := m.sessions[sessionID]
	if !ok {
		return model.GazeSession{}, false
	}
	return rec.session, true
}

// FindActiveByPeer finds the newest active Gaze-Lock session for a peer_id or target_url.
func (m *Manager) FindActiveByPeer(peerID, targetURL string) (model.GazeSession, bool) {
	now := m.nowFn().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)

	var best *sessionRecord
	normTarget := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	for _, rec := range m.sessions {
		if !rec.session.MatchesDestination(peerID, normTarget) {
			continue
		}
		if best == nil || rec.expiresAt.After(best.expiresAt) {
			best = rec
		}
	}
	if best == nil {
		return model.GazeSession{}, false
	}
	return best.session, true
}

// List returns all active non-expired sessions sorted by CreatedAt descending.
func (m *Manager) List() []model.GazeSession {
	now := m.nowFn().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneLocked(now)

	out := make([]model.GazeSession, 0, len(m.sessions))
	for _, rec := range m.sessions {
		out = append(out, rec.session)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out
}

// Revoke removes a session immediately.
func (m *Manager) Revoke(sessionID string) (model.GazeSession, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.sessions[sessionID]
	if !ok {
		return model.GazeSession{}, false
	}
	sess := rec.session
	sess.Status = "closed"
	delete(m.sessions, sessionID)
	return sess, true
}

func (m *Manager) pruneLocked(now time.Time) {
	for id, rec := range m.sessions {
		if !rec.expiresAt.After(now) {
			delete(m.sessions, id)
		}
	}
}
