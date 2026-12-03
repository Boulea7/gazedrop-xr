package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const textExcerptPath = "/api/v1/capsules/text-excerpt"
const capsuleIDHeader = "X-GazeDrop-Capsule-ID"

var textReceiptPath = regexp.MustCompile(`^/api/v1/capsules/([a-zA-Z0-9_-]{1,64})/receipt$`)
var safeInboxID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

type excerptRelayContext struct{}

func textAuthHeaders(r *http.Request) bool {
	return len(r.Header.Values("X-GazeDrop-Session")) == 1 && strings.TrimSpace(r.Header.Get("X-GazeDrop-Session")) != "" &&
		len(r.Header.Values("Authorization")) == 1 && extractBearer(r.Header.Get("Authorization")) != "" && len(r.Header.Values("X-GazeDrop-Token")) == 0
}

func readTextSubmission(w http.ResponseWriter, r *http.Request) (capsule.TextExcerpt, []byte, bool) {
	var empty capsule.TextExcerpt
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if len(r.Header.Values("Content-Type")) != 1 || media != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "invalid_excerpt")
		return empty, nil, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, capsule.MaxExcerptBody))
	if err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			writeError(w, http.StatusRequestEntityTooLarge, "invalid_excerpt")
		} else {
			writeError(w, http.StatusBadRequest, "invalid_excerpt")
		}
		return empty, nil, false
	}
	e, err := capsule.DecodeTextExcerpt(raw)
	if err != nil || e.SessionID != r.Header.Get("X-GazeDrop-Session") {
		writeError(w, http.StatusBadRequest, "invalid_excerpt")
		return empty, nil, false
	}
	return e, raw, true
}

func (s *Server) handleTextExcerpt(w http.ResponseWriter, r *http.Request) {
	sess, err := s.verifyPeerSession(r, "")
	if !textAuthHeaders(r) || err != nil || sess.PeerID == "" {
		writeError(w, http.StatusUnauthorized, "pairing_required")
		return
	}
	e, _, ok := readTextSubmission(w, r)
	if !ok {
		return
	}
	receipt, err := s.Inbox.ReceiveTextExcerpt(e, sess, peerToken(r))
	if errors.Is(err, capsule.ErrExcerptPairing) {
		writeError(w, http.StatusUnauthorized, "pairing_required")
		return
	}
	if errors.Is(err, capsule.ErrExcerptCapacity) {
		writeError(w, http.StatusTooManyRequests, "excerpt_inbox_full")
		return
	}
	if err != nil {
		writeError(w, http.StatusConflict, "duplicate_excerpt")
		return
	}
	writeJSON(w, http.StatusAccepted, receipt)
}

func (s *Server) handleTextReceipt(w http.ResponseWriter, r *http.Request) {
	sess, err := s.verifyPeerSession(r, "")
	if !textAuthHeaders(r) || err != nil || sess.PeerID == "" {
		writeError(w, http.StatusUnauthorized, "pairing_required")
		return
	}
	if len(r.Header.Values(capsuleIDHeader)) != 1 {
		writeError(w, http.StatusNotFound, "receipt_not_found")
		return
	}
	rec, ok := s.Inbox.TextExcerptReceipt(r.PathValue("id"), r.Header.Get(capsuleIDHeader), sess, peerToken(r))
	if !ok {
		writeError(w, http.StatusNotFound, "receipt_not_found")
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// The relay checks the narrow body before forwarding it without consulting owner APIs. The authoritative daemon verifies the live original pairing.
func prepareTextRelay(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if !textAuthHeaders(r) {
		writeError(w, http.StatusUnauthorized, "pairing_required")
		return r, false
	}
	capID := r.Header.Get(capsuleIDHeader)
	if r.Method == http.MethodPost {
		e, raw, ok := readTextSubmission(w, r)
		if !ok {
			return r, false
		}
		capID = e.CapsuleID
		r.Body = io.NopCloser(bytes.NewReader(raw))
		r.ContentLength = int64(len(raw))
	} else if capID == "" || len(capID) > 36 {
		writeError(w, http.StatusNotFound, "receipt_not_found")
		return r, false
	}
	return r.WithContext(context.WithValue(r.Context(), excerptRelayContext{}, capID)), true
}

// A legacy or unexpected upstream response is never allowed to relay inbox content, local paths or credentials.
func filterTextRelayResponse(resp *http.Response) error {
	req := resp.Request
	code := resp.StatusCode
	expected := http.StatusOK
	if req.Method == http.MethodPost {
		expected = http.StatusAccepted
	}
	body := map[string]any{"error": "excerpt_unavailable", "status": code}
	var result any = body
	if code == expected {
		payload, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
		if err != nil || len(payload) > 4096 {
			return errors.New("invalid excerpt receipt")
		}
		x, ok := capsule.DecodeTextReceipt(payload)
		original, _ := req.Context().Value(excerptRelayContext{}).(string)
		if !ok || x.Kind != "capsule" || !safeInboxID.MatchString(x.ID) || x.CapsuleID != original || x.SessionID != req.Header.Get("X-GazeDrop-Session") {
			return errors.New("invalid excerpt receipt")
		}
		if req.Method == http.MethodPost {
			if x.Status != "pending_approval" {
				return errors.New("invalid excerpt delivery")
			}
		} else if req.URL.Path != "/api/v1/capsules/"+x.ID+"/receipt" || (x.Status != "pending_approval" && x.Status != "saved" && x.Status != "rejected") {
			return errors.New("invalid excerpt decision")
		}
		result = x
	} else if code < 400 || code > 599 {
		return errors.New("invalid excerpt response")
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(raw))
	resp.ContentLength = int64(len(raw))
	resp.Header = http.Header{"Content-Type": []string{"application/json; charset=utf-8"}}
	return nil
}

// Older companions may include local inventory in /self. Pass through only advertised public identity, including the capability list exactly as supplied.
func filterRelayIdentity(resp *http.Response) error {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32769))
	if err != nil || len(raw) > 32768 {
		return errors.New("invalid peer identity")
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return errors.New("invalid peer identity")
	}
	for key := range fields {
		switch key {
		case "peer_id", "display_name", "device_kind", "avatar_color", "port", "protocol_version", "capabilities": // Public protocol fields.
		case "active_agents":
			fields[key] = json.RawMessage("null") // Preserve the prior public output of this key.
		default:
			delete(fields, key)
		}
	}
	b, err := json.Marshal(fields)
	var identity model.IdentityCard
	if err != nil || json.Unmarshal(b, &identity) != nil {
		return errors.New("invalid peer identity")
	}
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(b))
	resp.ContentLength = int64(len(b))
	return nil
}
