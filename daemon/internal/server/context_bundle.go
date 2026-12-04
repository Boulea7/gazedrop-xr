package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/contextbundle"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const contextBundlePath = "/api/v1/context-bundles"

var bundleIDHeaderPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

type contextBundleSelect struct {
	SessionRef          string `json:"session_ref"`
	Runtime             string `json:"runtime"`
	BundleSessionID     string `json:"session_id"`
	MessageLimit        int    `json:"message_limit"`
	IncludeDiff         *bool  `json:"include_diff"`
	IncludeFileExcerpts *bool  `json:"include_file_excerpts"`
	Summary             string `json:"summary"`
	PromptIntent        string `json:"prompt_intent"`
	TargetAgent         string `json:"target_agent"`
}

type contextBundleBeamRequest struct {
	contextBundleSelect
	PeerID    string `json:"peer_id"`
	TargetURL string `json:"target_url"`
	SessionID string `json:"session_id"` // established Gaze-Lock pairing session
}

func (s *Server) resolveBundleRef(r *http.Request, sel contextBundleSelect) (model.SessionRef, error) {
	if ref := strings.TrimSpace(sel.SessionRef); ref != "" {
		runtime, sessionID, ok := contextbundle.ParseSessionRef(ref)
		if !ok {
			return model.SessionRef{}, errors.New("invalid session_ref (want runtime:session-id)")
		}
		return s.BundleScanner.Find(r.Context(), runtime, sessionID)
	}
	runtime := strings.ToLower(strings.TrimSpace(sel.Runtime))
	sessionID := strings.TrimSpace(sel.BundleSessionID)
	if runtime == "" || sessionID == "" {
		return model.SessionRef{}, errors.New("session_ref or runtime+session_id is required")
	}
	return s.BundleScanner.Find(r.Context(), runtime, sessionID)
}

func bundlePackOptions(sel contextBundleSelect, ref model.SessionRef, sender model.CapsuleSender) contextbundle.PackOptions {
	includeDiff := true
	if sel.IncludeDiff != nil {
		includeDiff = *sel.IncludeDiff
	}
	includeExcerpts := true
	if sel.IncludeFileExcerpts != nil {
		includeExcerpts = *sel.IncludeFileExcerpts
	}
	return contextbundle.PackOptions{
		Ref:                 ref,
		MessageLimit:        sel.MessageLimit,
		IncludeDiff:         includeDiff,
		IncludeFileExcerpts: includeExcerpts,
		Sender:              sender,
		Summary:             sel.Summary,
		PromptIntent:        sel.PromptIntent,
		TargetAgent:         sel.TargetAgent,
	}
}

func decodeBundleMessages(b *contextbundle.Bundle) []model.BundleMessage {
	raw := b.Members["session/messages.jsonl"]
	var messages []model.BundleMessage
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var m model.BundleMessage
		if json.Unmarshal(line, &m) == nil {
			messages = append(messages, m)
		}
	}
	return messages
}

// GET /api/v1/context-bundle/sessions?cwd=... (loopback control plane).
func (s *Server) handleContextBundleSessions(w http.ResponseWriter, r *http.Request) {
	refs, err := s.BundleScanner.Scan(r.Context(), r.URL.Query().Get("cwd"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "scan agent sessions failed: "+err.Error())
		return
	}
	if refs == nil {
		refs = []model.SessionRef{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": refs})
}

// POST /api/v1/context-bundle/pack (loopback control plane): pack and return
// the manifest, normalized messages and redaction report for owner preview.
func (s *Server) handleContextBundlePack(w http.ResponseWriter, r *http.Request) {
	var sel contextBundleSelect
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&sel); err != nil {
		writeError(w, http.StatusBadRequest, "invalid context bundle pack JSON: "+err.Error())
		return
	}
	ref, err := s.resolveBundleRef(r, sel)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	self := s.Registry.Self()
	bundle, err := contextbundle.PackBundle(r.Context(), bundlePackOptions(sel, ref, model.CapsuleSender{
		PeerID:      self.PeerID,
		DisplayName: self.DisplayName,
		DeviceKind:  self.DeviceKind,
		AvatarColor: self.AvatarColor,
	}))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"bundle":           bundle.Manifest,
		"messages":         decodeBundleMessages(bundle),
		"redaction_report": bundle.Manifest.Redaction,
	})
}

// POST /api/v1/context-bundle/beam (loopback control plane): pack the selected
// local session and stream the tar to an already-paired peer. It never
// auto-pairs: the caller must establish a Gaze-Lock session first (same
// discipline as /api/v1/beam/file after T04).
func (s *Server) handleContextBundleBeam(w http.ResponseWriter, r *http.Request) {
	var req contextBundleBeamRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid context bundle beam JSON: "+err.Error())
		return
	}
	resolvedURL, peerCard, ok := s.Registry.ResolvePeerURL(req.PeerID, req.TargetURL)
	if !ok {
		writeError(w, http.StatusNotFound, "peer not found; pass valid peer_id or target_url")
		return
	}
	sess, err := s.requireOutboundSession(peerCard.PeerID, resolvedURL, strings.TrimSpace(req.SessionID))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	ref, err := s.resolveBundleRef(r, req.contextBundleSelect)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	self := s.Registry.Self()
	bundle, err := contextbundle.PackBundle(r.Context(), bundlePackOptions(req.contextBundleSelect, ref, model.CapsuleSender{
		PeerID:      self.PeerID,
		DisplayName: self.DisplayName,
		DeviceKind:  self.DeviceKind,
		AvatarColor: self.AvatarColor,
	}))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	bundle.SetSenderSigil(sess.Sigil)
	tarBytes, err := bundle.TarBytes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "render bundle tar: "+err.Error())
		return
	}
	sum := sha256.Sum256(tarBytes)
	remoteItem, err := s.Inbox.SendBundleTar(r.Context(), resolvedURL, sess.SessionID, sess.SessionToken,
		bundle.Manifest.BundleID, hex.EncodeToString(sum[:]), tarBytes)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sent":              true,
		"session":           sess,
		"bundle":            bundle.Manifest,
		"remote_inbox_item": remoteItem,
	})
}

// POST /api/v1/context-bundles (P2P paired face): receive the tar.gz stream,
// verify size/SHA-256, safely unpack into private staging, run the receiver
// redaction pass and register a consent-gated context_bundle inbox item.
func (s *Server) handleContextBundleReceive(w http.ResponseWriter, r *http.Request) {
	sess, err := s.verifyPeerSession(r, "")
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	bundleID := strings.TrimSpace(r.Header.Get("X-GazeDrop-Bundle-ID"))
	shaHeader := strings.TrimSpace(r.Header.Get("X-GazeDrop-SHA256"))
	if !bundleIDHeaderPattern.MatchString(bundleID) {
		writeError(w, http.StatusBadRequest, "valid X-GazeDrop-Bundle-ID header required")
		return
	}
	if shaHeader != "" && !regexp.MustCompile(`^[0-9a-fA-F]{64}$`).MatchString(shaHeader) {
		writeError(w, http.StatusBadRequest, "invalid X-GazeDrop-SHA256 header")
		return
	}

	bundleDir := s.Inbox.BundleDirectory()
	stagingRoot := filepath.Join(bundleDir, "staging")
	if err := os.MkdirAll(stagingRoot, 0o700); err != nil {
		writeError(w, http.StatusInternalServerError, "create bundle staging: "+err.Error())
		return
	}
	tmp, err := os.CreateTemp(stagingRoot, ".bundle-upload-*.tar.gz")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "create staging file: "+err.Error())
		return
	}
	tmpName := tmp.Name()
	cleanupTemp := true
	defer func() {
		if cleanupTemp {
			_ = os.Remove(tmpName)
		}
	}()

	r.Body = http.MaxBytesReader(w, r.Body, model.BundleMaxWireBytes)
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, hasher), r.Body)
	closeErr := tmp.Close()
	if copyErr != nil {
		var maxErr *http.MaxBytesError
		if errors.As(copyErr, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "bundle exceeds the 8 MiB limit")
			return
		}
		writeError(w, http.StatusBadRequest, "read bundle stream: "+copyErr.Error())
		return
	}
	if closeErr != nil {
		writeError(w, http.StatusInternalServerError, "close staging file: "+closeErr.Error())
		return
	}
	if sizeHdr := strings.TrimSpace(r.Header.Get("X-GazeDrop-Bundle-Bytes")); sizeHdr != "" {
		if declared, err := strconv.ParseInt(sizeHdr, 10, 64); err == nil && declared != n {
			_ = os.Remove(tmpName)
			writeError(w, http.StatusBadRequest, "bundle byte count header does not match body")
			return
		}
	}
	if shaHeader != "" {
		got := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(got, shaHeader) {
			_ = os.Remove(tmpName)
			writeError(w, http.StatusUnprocessableEntity, "bundle SHA-256 mismatch")
			return
		}
	}

	unpackFile, err := os.Open(tmpName)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "reopen bundle staging: "+err.Error())
		return
	}
	result, err := contextbundle.UnpackTarGz(unpackFile, stagingRoot)
	_ = unpackFile.Close()
	if err != nil {
		_ = os.RemoveAll(filepath.Join(stagingRoot, model.BundleTopDir, bundleID))
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	report, err := contextbundle.RescrubBundleDir(result.Dir)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "receiver redaction pass failed: "+err.Error())
		return
	}
	result.Manifest.Redaction = report

	// The authenticated pairing identity is authoritative for the sender card.
	if sess.PeerID != "" {
		result.Manifest.Sender.PeerID = sess.PeerID
	}
	if sess.PeerName != "" {
		result.Manifest.Sender.DisplayName = sess.PeerName
	}
	if sess.PeerKind != "" {
		result.Manifest.Sender.DeviceKind = sess.PeerKind
	}
	result.Manifest.Sender.Sigil = sess.Sigil
	if err := contextbundle.WriteManifest(result.Dir, result.Manifest); err != nil {
		writeError(w, http.StatusInternalServerError, "persist bundle manifest: "+err.Error())
		return
	}

	item := s.Inbox.RegisterBundle(&result.Manifest, result.Dir, sess.SessionID, sess.Sigil, sess.SigilSymbols)
	cleanupTemp = false
	_ = os.Remove(tmpName)
	writeJSON(w, http.StatusAccepted, item)
}
