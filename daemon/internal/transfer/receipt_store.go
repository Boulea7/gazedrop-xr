package transfer

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const (
	receiptRetention = 24 * time.Hour
	maxReceipts      = 512
	maxPendingFiles  = 64
	maxReceiptJSON   = 8192
	receiptSuffix    = ".receipt.json"
)

var privateUploadName = regexp.MustCompile(`^\.([A-Za-z0-9_-]{1,64})\.upload-[0-9]+\.part$`)
var temporaryReceiptName = regexp.MustCompile(`^\.receipt-[0-9]+\.tmp$`)
var revokedReceiptName = regexp.MustCompile(`^\.revoked-[0-9a-f]{64}$`)

// RestoredReceipt contains the local owner's transfer information. Only a pending
// file retains the comparison fingerprint needed to approve the original sender.
type RestoredReceipt struct {
	Record                model.TransferRecord
	ComparisonFingerprint string
}

type receiptAuthorization struct {
	key, fingerprint string
	expires          time.Time
}

// This is a whitelist. Session tokens, pairing symbols, absolute paths and
// outgoing content must never appear in the receiver's journal.
type storedReceipt struct {
	Version     int       `json:"v"`
	ID          string    `json:"id"`
	Receiver    string    `json:"receiver"`
	Sender      string    `json:"sender"`
	SenderName  string    `json:"sender_name,omitempty"`
	Session     string    `json:"session"`
	Filename    string    `json:"filename"`
	MIME        string    `json:"mime,omitempty"`
	Kind        string    `json:"kind"`
	Size        int64     `json:"size"`
	Digest      string    `json:"sha256"`
	Started     string    `json:"started"`
	Received    time.Time `json:"received"`
	TokenUntil  time.Time `json:"token_until"`
	Proof       string    `json:"proof,omitempty"`
	State       string    `json:"state"`
	Fingerprint string    `json:"comparison,omitempty"`
	Stage       string    `json:"stage,omitempty"`
	Scratch     string    `json:"save_temp,omitempty"`
	Witness     string    `json:"save_inode,omitempty"`
	Collision   int       `json:"suffix,omitempty"`
	Decided     string    `json:"decided,omitempty"`
}

// ReceiptVerifier derives a transient upload credential. Only a second HMAC
// bound to this receiver, sender, session, file ID, hash and size reaches disk.
func ReceiptVerifier(token string) string {
	if token == "" {
		return ""
	}
	key := sha256.Sum256([]byte("GazeDrop file receipt v1\x00" + token))
	return hex.EncodeToString(key[:])
}

func (r storedReceipt) proof(key string) string {
	scope, _ := json.Marshal([]any{r.Receiver, r.Sender, r.Session, r.ID, r.Digest, r.Size})
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(scope)
	return hex.EncodeToString(mac.Sum(nil))
}

func hexOfSize(s string, n int) bool {
	if len(s) != n*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func identityField(s string) bool {
	return s != "" && len(s) <= 256 && utf8.ValidString(s) && strings.TrimSpace(s) == s &&
		strings.IndexFunc(s, func(c rune) bool { return c < 0x20 || c == 0x7f }) < 0
}

// senderLabel canonicalizes a peer display name for the receiver journal.
// Control and format runes are dropped, surrounding whitespace is trimmed and
// the result is capped at 128 runes. Trimming runs again after the cap so a
// cut whose 128th rune is whitespace cannot leave a trailing space; the
// returned label is therefore idempotent under senderLabel and passes the
// self-consistency check in storedReceipt.validate.
func senderLabel(raw string) string {
	var b strings.Builder
	for _, c := range raw {
		if !unicode.IsControl(c) && !unicode.Is(unicode.Cf, c) {
			b.WriteRune(c)
		}
		if b.Len() >= 512 {
			break
		}
	}
	name := strings.TrimSpace(b.String())
	if runes := []rune(name); len(runes) > 128 {
		name = strings.TrimSpace(string(runes[:128]))
	}
	return name
}

func (m *Manager) receiptAuthorization(p ReceiveParams) receiptAuthorization {
	kind := strings.ToLower(strings.TrimSpace(p.Kind))
	if !ReceiptRecoverySupported || !identityField(m.opts.LocalPeerID) || !identityField(p.SenderID) || !identityField(p.SessionID) ||
		!hexOfSize(p.ReceiptVerifier, 32) || !hexOfSize(p.ReceiptFingerprint, 4) || p.ReceiptExpiresAt.IsZero() ||
		(kind != "" && kind != "file" && kind != "image") {
		return receiptAuthorization{}
	}
	return receiptAuthorization{key: p.ReceiptVerifier, fingerprint: strings.ToLower(p.ReceiptFingerprint), expires: p.ReceiptExpiresAt.UTC()}
}

func (m *Manager) receiptDir() string {
	hash := sha256.Sum256([]byte(m.opts.LocalPeerID))
	return filepath.Join(m.opts.StagingDir, fmt.Sprintf("receipts-v1-%x", hash[:16]))
}

// ReceiptDirectory identifies the private local namespace a serving daemon
// must hold exclusively. Unsupported receivers continue to use live consent.
func (m *Manager) ReceiptDirectory() string {
	if !ReceiptRecoverySupported || !identityField(m.opts.LocalPeerID) {
		return ""
	}
	return m.receiptDir()
}

func syncDirectory(path string) error {
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

func privateDirectory(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return errors.New("receipt directory must be private")
	}
	return nil
}

func ensureReceiptDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err == nil {
		return syncDirectory(filepath.Dir(dir))
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	return privateDirectory(dir)
}

// beginReceive holds the record lock until it has reserved the ID and file.
// Reserve the per-file limit for an upload whose size is still unknown.
func (m *Manager) roomForUpload(dir string, p ReceiveParams) bool {
	remaining := max(DefaultMaxBytes, m.opts.MaxBytes)
	count := 0
	for _, r := range m.records {
		if r.StagingPath == "" || filepath.Dir(r.StagingPath) != dir {
			continue
		}
		size := r.TotalBytes
		if r.Status == "in_progress" && size == 0 {
			size = m.opts.MaxBytes
		}
		remaining -= size
		count++
	}
	need := p.TotalBytes
	if need == 0 && !p.SizeKnown {
		need = m.opts.MaxBytes
	}
	return count < maxPendingFiles && need <= remaining
}

func (m *Manager) writeReceipt(r storedReceipt) error {
	dir := m.receiptDir()
	if err := privateDirectory(dir); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".receipt-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(r)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, r.ID+receiptSuffix)); err != nil {
		return err
	}
	return syncDirectory(dir)
}

func (m *Manager) persistPending(rec *model.TransferRecord, auth receiptAuthorization) error {
	if _, revoked := m.revokedReceipts[rec.SessionID]; revoked {
		return errors.New("file pairing was revoked during upload")
	}
	remaining, pending := max(DefaultMaxBytes, m.opts.MaxBytes), 0
	for _, r := range m.recovered {
		if r.pending() {
			remaining -= r.Size
			pending++
		}
	}
	if pending >= maxPendingFiles || len(m.recovered) >= maxReceipts || rec.TotalBytes > remaining {
		return errors.New("receiver storage is full; resolve pending files before trying again")
	}
	r := storedReceipt{
		Version: 1, ID: rec.TransferID, Receiver: m.opts.LocalPeerID, Sender: rec.PeerID, SenderName: senderLabel(rec.PeerName), Session: rec.SessionID,
		Filename: rec.Filename, MIME: rec.MimeType, Kind: rec.Kind, Size: rec.TotalBytes, Digest: rec.SHA256,
		State: "pending", Stage: filepath.Base(rec.StagingPath), Started: rec.StartedAt, Received: time.Now().UTC(),
		Fingerprint: auth.fingerprint, TokenUntil: auth.expires,
	}
	if len(r.MIME) > 255 {
		r.MIME = ""
	}
	r.Proof = r.proof(auth.key)
	if err := r.validate(m, r.ID); err != nil {
		return err
	}
	path := filepath.Join(m.receiptDir(), r.ID+receiptSuffix)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return ErrTransferIDInUse
		}
		return err
	}
	if err := m.writeReceipt(r); err != nil {
		return err
	}
	m.setRecovered(r)
	return nil
}

func (m *Manager) setRecovered(r storedReceipt) {
	m.mu.Lock()
	m.recovered[r.ID] = r
	m.mu.Unlock()
}

func (r storedReceipt) pending() bool { return r.State == "pending" || r.State == "saving" }

func (r storedReceipt) validate(m *Manager, id string) error {
	invalid := errors.New("invalid receiver receipt")
	if r.Version != 1 || r.Receiver != m.opts.LocalPeerID || !transferIDPattern.MatchString(id) || r.ID != id ||
		!identityField(r.Sender) || r.SenderName != senderLabel(r.SenderName) || !identityField(r.Session) || !hexOfSize(r.Digest, 32) ||
		r.Size < 0 || r.Size > m.opts.MaxBytes || r.Received.IsZero() || r.TokenUntil.IsZero() ||
		(r.Proof != "" && !hexOfSize(r.Proof, 32)) || len(r.MIME) > 255 ||
		(r.Kind != "file" && r.Kind != "image") || r.Filename != SanitizeFilename(r.Filename, r.Kind) ||
		r.Collision < 0 || r.Collision > maxSaveCollisions {
		return invalid
	}
	if _, err := time.Parse(time.RFC3339, r.Started); err != nil {
		return invalid
	}
	if r.Stage != "" {
		if match := privateUploadName.FindStringSubmatch(r.Stage); len(match) != 2 || match[1] != id {
			return invalid
		}
	}
	if r.pending() {
		if r.Stage == "" || !hexOfSize(r.Fingerprint, 4) || r.Decided != "" {
			return invalid
		}
	} else if (r.State != "saved" && r.State != "rejected") || r.Fingerprint != "" || r.SenderName != "" {
		return invalid
	} else if _, err := time.Parse(time.RFC3339, r.Decided); err != nil {
		return invalid
	}
	if r.Scratch != "" && (r.State == "pending" || !scratchName.MatchString(r.Scratch)) {
		return invalid
	}
	if r.Witness != "" && (r.State != "saving" || r.Scratch == "" || len(r.Witness) > 40) {
		return invalid
	}
	return nil
}

// The peer lookup is a whitelist distinct from the owner's view: display
// names, filenames, comparison material and local paths never cross this API.
func (r storedReceipt) peerRecord() model.TransferRecord {
	rec := model.TransferRecord{TransferID: r.ID, Direction: "receive", SessionID: r.Session,
		BytesSent: r.Size, TotalBytes: r.Size, Percent: 100, SHA256: r.Digest, SHA256Verified: true, Status: "pending_approval"}
	switch r.State {
	case "saved":
		rec.Status, rec.RecipientDecision = "completed", "saved"
	case "rejected":
		rec.Status, rec.RecipientDecision = "rejected", "rejected"
	}
	return rec
}

func (r storedReceipt) localRecord(m *Manager) model.TransferRecord {
	rec := r.peerRecord()
	rec.Kind, rec.PeerID, rec.Filename, rec.MimeType = r.Kind, r.Sender, r.Filename, r.MIME
	rec.StartedAt, rec.CompletedAt = r.Started, r.Decided
	if r.pending() {
		rec.StagingPath = filepath.Join(m.receiptDir(), r.Stage)
		rec.PeerName = r.SenderName
		if rec.PeerName == "" {
			rec.PeerName = r.Sender
		}
	}
	return rec
}

func privateFile(path string, limit int64) (*os.File, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Mode().Perm()&0o077 != 0 || before.Size() > limit {
		return nil, errors.New("incomplete or nonprivate receipt data")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(before, opened) {
		f.Close()
		return nil, errors.New("receipt data changed")
	}
	return f, nil
}

func (m *Manager) verifyStaged(r storedReceipt) error {
	f, err := privateFile(filepath.Join(m.receiptDir(), r.Stage), r.Size)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, r.Size+1))
	if err != nil {
		return err
	}
	if n != r.Size || hex.EncodeToString(h.Sum(nil)) != r.Digest {
		return errors.New("staged file no longer matches its verified receipt")
	}
	return nil
}

func (m *Manager) readReceipt(id string) (storedReceipt, error) {
	var r storedReceipt
	f, err := privateFile(filepath.Join(m.receiptDir(), id+receiptSuffix), maxReceiptJSON)
	if err != nil {
		return r, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxReceiptJSON+1))
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return r, err
	}
	return r, r.validate(m, id)
}

func revocationName(session string) string {
	sum := sha256.Sum256([]byte(session))
	return fmt.Sprintf(".revoked-%x", sum)
}

// One durable marker fences every file of the session, including a crash
// halfway through erasing the individual receipt proofs.
func (m *Manager) markRevoked(session string) error {
	dir := m.receiptDir()
	if err := privateDirectory(dir); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, revocationName(session)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return err
	}
	return syncDirectory(dir)
}

// Restore reopens only this receiver's verified file receipts. Legacy .part files
// without a journal have no identity, integrity or consent metadata to recover.
func (m *Manager) Restore() ([]RestoredReceipt, error) {
	if !ReceiptRecoverySupported || !identityField(m.opts.LocalPeerID) {
		return nil, nil
	}
	dir := m.receiptDir()
	if err := privateDirectory(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	m.decisionMu.Lock()
	defer m.decisionMu.Unlock()
	now := time.Now()
	var out []RestoredReceipt
	revoked := map[string]bool{}
	for _, entry := range entries {
		if revokedReceiptName.MatchString(entry.Name()) {
			revoked[entry.Name()] = true
		}
	}
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), receiptSuffix)
		if !ok || !entry.Type().IsRegular() || !transferIDPattern.MatchString(id) {
			continue
		}
		r, err := m.readReceipt(id)
		if err != nil {
			// A partial, unreadable or foreign record cannot authorize an owner decision.
			continue
		}
		if !now.Before(r.Received.Add(receiptRetention)) {
			if err := m.deleteReceipt(r); err != nil {
				return nil, err
			}
			continue
		}
		if len(out) >= maxReceipts {
			break
		}
		if r.Proof != "" && revoked[revocationName(r.Session)] {
			r.Proof = ""
			if err := m.writeReceipt(r); err != nil {
				return nil, err
			}
		}
		if r.pending() {
			if err := m.verifyStaged(r); err != nil {
				continue
			}
			if r.State == "saving" {
				r, err = m.reconcileSave(r)
				if err != nil {
					return nil, err
				}
			}
		}
		if !r.pending() {
			r = m.cleanDecision(r)
		}
		rec := r.localRecord(m)
		m.setRecovered(r)
		m.putRecord(rec)
		out = append(out, RestoredReceipt{Record: rec, ComparisonFingerprint: r.Fingerprint})
	}
	return out, m.removeOrphans(entries, now)
}

// LookupReadOnlyReceipt never authorizes access to another receipt or endpoint.
// managed=true forbids a caller falling back to a subsequently paired session.
//
// The durable decision query is decoupled from the short pairing TTL: once the
// receiver journal holds a verified receipt, the original sender may read the
// pending/saved/rejected decision for the full receiptRetention (24h) window by
// presenting the same HMAC capability. The pairing TTL (clamped to 900s in the
// handshake package) only bounds the live session used for uploads and the
// fallback session-token check in the HTTP handler. Revocation still clears the
// proof and fences the session immediately.
func (m *Manager) LookupReadOnlyReceipt(id, session, token string) (record model.TransferRecord, managed, permitted bool) {
	m.mu.RLock()
	r, ok := m.recovered[id]
	_, revoked := m.revokedReceipts[r.Session]
	m.mu.RUnlock()
	if !ok {
		return record, false, false
	}
	now := time.Now()
	if revoked || r.Session != session || token == "" || r.Proof == "" ||
		!now.Before(r.Received.Add(receiptRetention)) ||
		!hmac.Equal([]byte(r.Proof), []byte(r.proof(ReceiptVerifier(token)))) {
		return record, true, false
	}
	return r.peerRecord(), true, true
}

// RevokeReceiptSession removes old bearer verification and also fences uploads
// that passed the handshake before revocation but have not finished staging.
func (m *Manager) RevokeReceiptSession(session string) (bool, error) {
	if !ReceiptRecoverySupported || !identityField(session) || !identityField(m.opts.LocalPeerID) {
		return false, nil
	}
	m.decisionMu.Lock()
	defer m.decisionMu.Unlock()
	m.mu.Lock()
	m.revokedReceipts[session] = time.Now().Add(receiptRetention)
	m.mu.Unlock()
	found := false
	marked := false
	for _, r := range m.recovered {
		if r.Session != session {
			continue
		}
		found = true
		if r.Proof == "" {
			continue
		}
		if !marked {
			if err := m.markRevoked(session); err != nil {
				return true, err
			}
			marked = true
		}
		r.Proof = ""
		if err := m.writeReceipt(r); err != nil {
			return found, err
		}
		m.setRecovered(r)
	}
	return found, nil
}

func (m *Manager) deleteReceipt(r storedReceipt) error {
	if r.Stage != "" {
		if err := removeIfPresent(filepath.Join(m.receiptDir(), r.Stage)); err != nil {
			return err
		}
	}
	if r.Scratch != "" {
		if err := removeIfPresent(filepath.Join(m.opts.DownloadsDir, r.Scratch)); err != nil {
			return err
		}
	}
	if err := removeIfPresent(filepath.Join(m.receiptDir(), r.ID+receiptSuffix)); err != nil {
		return err
	}
	return syncDirectory(m.receiptDir())
}

// PruneRecovered drops local receipts after 24 hours. It never touches saved
// Downloads, legacy staging or another receiver's namespace.
func (m *Manager) PruneRecovered(now time.Time) error {
	if !ReceiptRecoverySupported || !identityField(m.opts.LocalPeerID) {
		return nil
	}
	// A sender cannot complete an abandoned chunk upload after the original
	// pairing expires. Release its bounded storage reservation and open file.
	m.expireChunkUploads(now)
	m.decisionMu.Lock()
	m.mu.Lock()
	for id, until := range m.revokedReceipts {
		if !now.Before(until) {
			delete(m.revokedReceipts, id)
		}
	}
	m.mu.Unlock()
	if err := privateDirectory(m.receiptDir()); err != nil {
		m.decisionMu.Unlock()
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var expired []model.TransferRecord
	var cleanup error
	for _, r := range m.recovered {
		if now.Before(r.Received.Add(receiptRetention)) {
			if !r.pending() {
				m.cleanDecision(r)
			}
			continue
		}
		if err := m.deleteReceipt(r); err != nil {
			cleanup = errors.Join(cleanup, err)
			continue
		}
		expired = append(expired, r.localRecord(m))
		m.mu.Lock()
		delete(m.recovered, r.ID)
		delete(m.records, r.ID)
		m.mu.Unlock()
	}
	entries, err := os.ReadDir(m.receiptDir())
	if err == nil {
		cleanup = errors.Join(cleanup, m.removeOrphans(entries, now))
	} else if !errors.Is(err, os.ErrNotExist) {
		cleanup = errors.Join(cleanup, err)
	}
	m.decisionMu.Unlock()
	if m.opts.OnReceiptExpired != nil {
		for _, rec := range expired {
			m.opts.OnReceiptExpired(rec)
		}
	}
	return cleanup
}

func (m *Manager) expireChunkUploads(now time.Time) {
	var expired []*chunkSession
	m.mu.RLock()
	for _, cs := range m.chunkUploads {
		if cs.receipt.key != "" && !now.Before(cs.receipt.expires) {
			expired = append(expired, cs)
		}
	}
	m.mu.RUnlock()
	for _, cs := range expired {
		cs.mu.Lock()
		if cs.file != nil {
			cs.file.Close()
			_ = removeIfPresent(cs.stagingPath)
			cs.file = nil
			rec := cs.record
			rec.Status, rec.StagingPath, rec.Error, rec.CompletedAt = "failed", "", "pairing expired before upload completed", model.NowRFC3339()
			m.mu.Lock()
			delete(m.chunkUploads, rec.TransferID)
			m.records[rec.TransferID] = &rec
			m.mu.Unlock()
			m.publish("transfer.failed", rec)
		}
		cs.mu.Unlock()
	}
}

func (m *Manager) removeOrphans(entries []os.DirEntry, now time.Time) error {
	live := map[string]bool{}
	m.mu.RLock()
	for _, rec := range m.records {
		if rec.StagingPath != "" {
			live[rec.StagingPath] = true
		}
	}
	m.mu.RUnlock()
	var cleanup error
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(m.receiptDir(), name)
		if id, ok := strings.CutSuffix(name, receiptSuffix); ok && transferIDPattern.MatchString(id) {
			if _, active := m.recovered[id]; active {
				continue
			}
		} else if live[path] || (!privateUploadName.MatchString(name) && !temporaryReceiptName.MatchString(name) && !revokedReceiptName.MatchString(name)) {
			continue
		}
		info, err := entry.Info()
		if err == nil && !now.Before(info.ModTime().Add(receiptRetention)) {
			cleanup = errors.Join(cleanup, removeIfPresent(path))
		}
	}
	return cleanup
}

func removeIfPresent(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return err
	}
	err = os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
