package transfer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// The receiver can allocate its own ID. Keep its original endpoint and pairing
// alongside that ID, even when a new pairing later advertises the same peer.
type outgoingReceipt struct {
	id, targetURL, senderID, tokenVerifier string
}

func matchesReceiptSender(rec model.TransferRecord, senderID string) bool {
	// Older and privacy-minimised receipts omit these optional fields. On an
	// incoming record peer_id, when present, identifies the original sender.
	return (rec.Direction == "" || rec.Direction == "receive") && (rec.PeerID == "" || rec.PeerID == senderID)
}

func receiptCheckEnded(check string) bool {
	return check == "access_ended" || check == "pairing_expired"
}

// A proxy or older receiver can also return HTTP 401, 403 or 410. Only the
// original GazeDrop endpoint's small, complete JSON denial ends a lookup.
func receiptAccessEnded(resp *http.Response) bool {
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusGone {
		return false
	}
	envelope := receiptJSONObject(resp, 1024)
	if code, present := envelope["status"]; present && string(code) != strconv.Itoa(resp.StatusCode) {
		return false
	}
	var message string
	if json.Unmarshal(envelope["error"], &message) != nil {
		return false
	}
	switch message {
	case "invalid or expired Gaze-Lock session token", "invalid_session_token", "receipt_access_ended":
		return true
	}
	return false
}

// A reused address can return a genuine GazeDrop denial for another device.
func (m *Manager) receiptPeerMatches(ctx context.Context, targetURL, expectedID string) bool {
	if expectedID == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL+"/api/v1/self", nil)
	if err != nil || req.URL.User != nil {
		return false
	}
	client := *m.httpClient
	client.Jar = nil
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	card := receiptJSONObject(resp, 16*1024)
	var peerID string
	return json.Unmarshal(card["peer_id"], &peerID) == nil && peerID == expectedID
}

func receiptJSONObject(resp *http.Response, limit int64) map[string]json.RawMessage {
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" || resp.ContentLength > limit {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	var obj map[string]json.RawMessage
	if err != nil || int64(len(body)) > limit || json.Unmarshal(body, &obj) != nil {
		return nil
	}
	return obj
}

// RefreshReceipt returns the latest local record, including when the remote
// lookup fails. A missing or closed original session ends further lookups.
func (m *Manager) RefreshReceipt(ctx context.Context, rec model.TransferRecord, session model.GazeSession) (model.TransferRecord, error) {
	m.mu.RLock()
	current := m.records[rec.TransferID]
	if current != nil {
		rec = *current
	}
	grant := m.remoteReceipts[rec.TransferID]
	m.mu.RUnlock()
	if current == nil {
		return rec, errors.New("transfer not found")
	}
	if rec.Direction != "send" || rec.Status != "pending_approval" || receiptCheckEnded(rec.ReceiptCheck) {
		return rec, nil
	}
	if session.SessionID == "" || (session.SessionID == rec.SessionID && session.Status != "locked") {
		return m.recordReceiptResult(rec.TransferID, "pairing_expired", ""), nil
	}
	unavailable := func(err error) (model.TransferRecord, error) {
		latest := m.recordReceiptResult(rec.TransferID, "unavailable", "")
		if latest.Status != "pending_approval" || receiptCheckEnded(latest.ReceiptCheck) {
			return latest, nil
		}
		return latest, err
	}
	if grant.id == "" || session.SessionID != rec.SessionID || !session.MatchesDestination(rec.PeerID, grant.targetURL) ||
		ReceiptVerifier(session.SessionToken) != grant.tokenVerifier {
		return unavailable(errors.New("no matching paired receipt"))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, grant.targetURL+"/api/v1/transfers/"+url.PathEscape(grant.id)+"/receipt", nil)
	if err != nil {
		return unavailable(err)
	}
	req.Header.Set("X-GazeDrop-Session", session.SessionID)
	req.Header.Set("Authorization", "Bearer "+session.SessionToken)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return unavailable(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if receiptAccessEnded(resp) {
			latest, _ := m.Get(rec.TransferID)
			if latest.Status != "pending_approval" || receiptCheckEnded(latest.ReceiptCheck) {
				return latest, nil
			}
			if m.receiptPeerMatches(ctx, grant.targetURL, rec.PeerID) {
				return m.recordReceiptResult(rec.TransferID, "access_ended", ""), nil
			}
		}
		return unavailable(errors.New("receipt unavailable on receiver"))
	}
	remote, verified := readVerifiedReceipt(resp.Body, rec.SHA256, rec.TotalBytes)
	if !verified || remote.TransferID != grant.id || remote.SessionID != rec.SessionID || !matchesReceiptSender(remote, grant.senderID) {
		return unavailable(errors.New("invalid receiver receipt"))
	}
	var decision string
	switch remote.Status {
	case "pending_approval":
	case "completed":
		decision = "saved"
	case "rejected":
		decision = "rejected"
	default:
		return unavailable(errors.New("unknown receiver decision"))
	}
	if remote.RecipientDecision != "" && remote.RecipientDecision != decision {
		return unavailable(errors.New("inconsistent receiver decision"))
	}
	return m.recordReceiptResult(rec.TransferID, "", decision), nil
}

// An already-running authenticated lookup may deliver a real saved/rejected
// decision after another lookup lost access. Nothing can replace that decision.
func (m *Manager) recordReceiptResult(id, check, decision string) model.TransferRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec := m.records[id]
	if rec.Status != "pending_approval" || (decision == "" && (receiptCheckEnded(rec.ReceiptCheck) || rec.ReceiptCheck == check)) {
		return *rec
	}
	rec.ReceiptCheck = check
	if decision != "" {
		rec.RecipientDecision = decision
		rec.Status = "completed"
		if decision == "rejected" {
			rec.Status = "rejected"
		}
		rec.CompletedAt = model.NowRFC3339()
	}
	if decision != "" || receiptCheckEnded(check) {
		delete(m.remoteReceipts, id)
	}
	// Publish while holding the same lock as the record so observers receive
	// the concurrent updates in the same order as a local snapshot.
	m.publish("transfer.completed", *rec)
	return *rec
}
