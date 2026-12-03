package capsule

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const TextExcerptKind = "text_excerpt"
const MaxExcerptBody = 32 << 10
const MaxExcerptBytes = 4096
const maxPendingExcerpts = 64
const maxStoredExcerpts = 256
const pendingExcerptTTL = 24 * time.Hour
const decidedExcerptTTL = time.Hour

var (
	ErrInvalidExcerpt   = errors.New("invalid_excerpt")
	ErrDuplicateExcerpt = errors.New("duplicate_excerpt")
	ErrExcerptPairing   = errors.New("pairing_required")
	ErrExcerptCapacity  = errors.New("excerpt_inbox_full")
	ErrExcerptAction    = errors.New("text excerpts can only be saved or rejected")
	uuidPattern         = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

type TextExcerpt struct{ SessionID, CapsuleID, Summary string }

type TextReceipt struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	SessionID string `json:"session_id"`
	CapsuleID string `json:"capsule_id"`
	Status    string `json:"status"`
}

type excerptOrigin struct {
	authUntil time.Time
	keepUntil time.Time
	inboxID   string
	tokenHash [sha256.Size]byte
	published os.FileInfo
}

// The closed schema prevents dispatch or workspace metadata from acquiring a text-only label.
func DecodeTextExcerpt(raw []byte) (TextExcerpt, error) {
	var kind, session, cap, id, summary json.RawMessage
	var result TextExcerpt
	var bodyKind string
	if len(raw) > MaxExcerptBody || !utf8.Valid(raw) ||
		!exactFields(raw, map[string]*json.RawMessage{"kind": &kind, "session_id": &session, "capsule": &cap}) ||
		!exactFields(cap, map[string]*json.RawMessage{"id": &id, "summary": &summary}) {
		return TextExcerpt{}, ErrInvalidExcerpt
	}
	if json.Unmarshal(kind, &bodyKind) != nil || bodyKind != TextExcerptKind || json.Unmarshal(session, &result.SessionID) != nil ||
		result.SessionID == "" || len(result.SessionID) > 64 || json.Unmarshal(id, &result.CapsuleID) != nil || !uuidPattern.MatchString(result.CapsuleID) {
		return TextExcerpt{}, ErrInvalidExcerpt
	}
	if json.Unmarshal(summary, &result.Summary) != nil || !validEscapedSurrogates(summary) || len(result.Summary) > MaxExcerptBytes ||
		strings.TrimSpace(result.Summary) == "" || strings.IndexFunc(result.Summary, forbiddenExcerptControl) >= 0 {
		return TextExcerpt{}, ErrInvalidExcerpt
	}
	if clean, _ := RedactText(result.Summary); clean != result.Summary {
		return TextExcerpt{}, ErrInvalidExcerpt
	}
	return result, nil
}

// A compact relay receipt must never contain owner metadata or duplicate spellings of the decision.
func DecodeTextReceipt(raw []byte) (TextReceipt, bool) {
	var id, kind, session, capID, status json.RawMessage
	if !exactFields(raw, map[string]*json.RawMessage{"id": &id, "kind": &kind, "session_id": &session, "capsule_id": &capID, "status": &status}) {
		return TextReceipt{}, false
	}
	var rec TextReceipt
	if json.Unmarshal(id, &rec.ID) != nil || json.Unmarshal(kind, &rec.Kind) != nil || json.Unmarshal(session, &rec.SessionID) != nil ||
		json.Unmarshal(capID, &rec.CapsuleID) != nil || json.Unmarshal(status, &rec.Status) != nil {
		return TextReceipt{}, false
	}
	return rec, true
}

func forbiddenExcerptControl(r rune) bool {
	return r != '\t' && r != '\r' && r != '\n' && unicode.IsControl(r)
}

// encoding/json accepts duplicate fields and case-insensitive aliases when decoding into a struct.
func exactFields(raw []byte, fields map[string]*json.RawMessage) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	start, err := d.Token()
	if err != nil || start != json.Delim('{') {
		return false
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return false
		}
		name, ok := key.(string)
		dst := fields[name]
		if !ok || dst == nil || *dst != nil || d.Decode(dst) != nil {
			return false
		}
	}
	end, err := d.Token()
	if err != nil || end != json.Delim('}') {
		return false
	}
	for _, value := range fields {
		if *value == nil {
			return false
		}
	}
	_, err = d.Token()
	return err == io.EOF
}

// encoding/json replaces an isolated UTF-16 surrogate with U+FFFD. A sender must preview the actual text saved.
func validEscapedSurrogates(raw []byte) bool {
	for i := 1; i < len(raw)-1; i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if raw[i] != 'u' {
			continue
		}
		v := hex4(raw[i+1 : i+5])
		i += 4
		if v >= 0xD800 && v <= 0xDBFF {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			lo := hex4(raw[i+3 : i+7])
			if lo < 0xDC00 || lo > 0xDFFF {
				return false
			}
			i += 6
		} else if v >= 0xDC00 && v <= 0xDFFF {
			return false
		}
	}
	return true
}

func hex4(s []byte) int { n, _ := strconv.ParseUint(string(s), 16, 16); return int(n) }

func (m *InboxManager) ReceiveTextExcerpt(e TextExcerpt, session model.GazeSession, token string) (TextReceipt, error) {
	sender := model.CapsuleSender{PeerID: session.PeerID, DisplayName: session.PeerName, DeviceKind: session.PeerKind}
	item := model.InboxItem{
		ID: newInboxID(), Kind: "capsule", Purpose: TextExcerptKind, CapsuleID: e.CapsuleID, Status: "pending_approval",
		SessionID: session.SessionID, Sender: sender, Sigil: session.Sigil, SigilSymbols: session.SigilSymbols, SigilNames: session.SigilNames,
		ReceivedAt: model.NowRFC3339(), Capsule: &model.ContextCapsule{Version: model.CapsuleVersion, ID: e.CapsuleID, Summary: e.Summary, Sender: sender},
	}
	now := time.Now()
	authUntil, err := time.Parse(time.RFC3339, session.ExpiresAt)
	if err != nil || !authUntil.After(now) || e.SessionID != session.SessionID || session.PeerID == "" || token == "" ||
		(m.opts.PairingActive != nil && !m.opts.PairingActive(session.SessionID)) {
		return TextReceipt{}, ErrExcerptPairing
	}
	m.PruneTextExcerpts(now)
	m.mu.Lock()
	if _, exists := m.excerpts[e.CapsuleID]; exists {
		m.mu.Unlock()
		return TextReceipt{}, ErrDuplicateExcerpt
	}
	pending := 0
	for _, origin := range m.excerpts {
		if m.items[origin.inboxID].Status == "pending_approval" {
			pending++
		}
	}
	if len(m.excerpts) >= maxStoredExcerpts || pending >= maxPendingExcerpts {
		m.mu.Unlock()
		return TextReceipt{}, ErrExcerptCapacity
	}
	m.excerpts[e.CapsuleID] = excerptOrigin{inboxID: item.ID, tokenHash: sha256.Sum256([]byte(token)), authUntil: authUntil, keepUntil: now.Add(pendingExcerptTTL)}
	copy := item
	m.items[item.ID] = &copy
	m.mu.Unlock()
	m.publish("inbox.pending_approval", item)
	return excerptReceipt(item), nil
}

func (m *InboxManager) TextExcerptReceipt(inboxID, capsuleID string, session model.GazeSession, token string) (TextReceipt, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	owner, ok := m.excerpts[capsuleID]
	item := m.items[inboxID]
	digest := sha256.Sum256([]byte(token))
	now := time.Now()
	if !ok || !owner.authUntil.After(now) || !owner.keepUntil.After(now) || owner.inboxID != inboxID || item == nil ||
		item.SessionID != session.SessionID || item.Sender.PeerID != session.PeerID || subtle.ConstantTimeCompare(owner.tokenHash[:], digest[:]) != 1 {
		return TextReceipt{}, false
	}
	return excerptReceipt(*item), true
}

func excerptReceipt(item model.InboxItem) TextReceipt {
	return TextReceipt{ID: item.ID, Kind: "capsule", SessionID: item.SessionID, CapsuleID: item.CapsuleID, Status: item.Status}
}

// The lock spans the small save so a concurrent reject cannot discard a file already approved by its owner.
func (m *InboxManager) decideExcerptLocked(item *model.InboxItem, decision string) (model.InboxItem, error) {
	origin := m.excerpts[item.CapsuleID]
	if !origin.keepUntil.After(time.Now()) {
		return model.InboxItem{}, errors.New("excerpt expired")
	}
	if item.Status == decision {
		return *item, nil
	}
	if item.Status != "pending_approval" || item.Capsule == nil {
		return model.InboxItem{}, errors.New("excerpt already decided")
	}
	path := filepath.Join(m.opts.InboxDir, item.ID+".txt")
	if decision == "saved" {
		err := saveExcerpt(path, item.Capsule.Summary, &origin.published)
		m.excerpts[item.CapsuleID] = origin
		if err != nil {
			return model.InboxItem{}, err
		}
		item.SavedPath = path
	} else if origin.published != nil {
		if err := removePartialExcerpt(path, origin.published); err != nil {
			return model.InboxItem{}, err
		}
	}
	origin.published = nil
	item.Capsule = nil
	origin.keepUntil = time.Now().Add(decidedExcerptTTL)
	m.excerpts[item.CapsuleID] = origin
	item.Status = decision
	item.DecidedAt = model.NowRFC3339()
	return *item, nil
}

// The pending decision outlives receipt authorization so a disconnected sender cannot force a local save or rejection.
func (m *InboxManager) PruneTextExcerpts(now time.Time) {
	var removed []string
	m.mu.Lock()
	for id, origin := range m.excerpts {
		if !origin.keepUntil.After(now) {
			delete(m.items, origin.inboxID)
			delete(m.excerpts, id)
			removed = append(removed, origin.inboxID)
			continue
		}
		if origin.tokenHash != ([sha256.Size]byte{}) && (!origin.authUntil.After(now) || (m.opts.PairingActive != nil && !m.opts.PairingActive(m.items[origin.inboxID].SessionID))) {
			origin.tokenHash = [sha256.Size]byte{}
			m.excerpts[id] = origin
		}
	}
	m.mu.Unlock()
	for _, id := range removed {
		m.publish("inbox.expired", map[string]string{"id": id})
	}
}

// Remember the linked inode until its directory is synced. A retry can finish this save without replacing an unrelated file.
func saveExcerpt(path, text string, published *os.FileInfo) error {
	dir := filepath.Dir(path)
	if *published != nil {
		current, err := os.Lstat(path)
		switch {
		case err == nil && os.SameFile(*published, current):
			return syncExcerptDirectory(dir)
		case errors.Is(err, os.ErrNotExist):
			*published = nil
		case err != nil:
			return err
		default:
			return os.ErrExist
		}
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".excerpt-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	info, err := f.Stat()
	if err == nil {
		_, err = f.WriteString(text)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Link(f.Name(), path); err != nil {
		return err
	}
	*published = info
	return syncExcerptDirectory(dir)
}

func removePartialExcerpt(path string, published os.FileInfo) error {
	file, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !os.SameFile(published, file) {
		return nil
	} // The owner replaced the destination after the original link attempt.
	if err = os.Remove(path); err != nil {
		return err
	}
	return syncExcerptDirectory(filepath.Dir(path))
}

func syncExcerptDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
