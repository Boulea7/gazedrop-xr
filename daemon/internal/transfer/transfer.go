package transfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/events"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/notify"
)

const (
	DefaultMaxBytes  int64 = 2 << 30 // 2 GiB
	DefaultChunkSize int64 = 256 << 10
)

// Options configures the Transfer Manager.
type Options struct {
	DownloadsDir     string
	StagingDir       string
	LocalPeerID      string
	MaxBytes         int64
	SyncClipboard    bool
	Hub              *events.Hub
	Notifier         *notify.Notifier
	HTTPClient       *http.Client
	OnPendingFile    func(rec model.TransferRecord, sigil string, sigilSymbols []string)
	OnReceiptExpired func(model.TransferRecord)
}

type byteRange struct{ start, end int64 }

type chunkSession struct {
	mu             sync.Mutex
	received       []byteRange
	sizeKnown      bool
	record         model.TransferRecord
	file           *os.File
	stagingPath    string
	expectedSHA256 string
	receipt        receiptAuthorization
	sigilSymbols   []string
	startedAt      time.Time
}

// Manager coordinates streaming and chunked LAN file/clipboard transfers.
type Manager struct {
	decisionMu      sync.Mutex
	recovered       map[string]storedReceipt
	revokedReceipts map[string]time.Time
	remoteReceipts  map[string]string
	mu              sync.RWMutex
	opts            Options
	records         map[string]*model.TransferRecord
	chunkUploads    map[string]*chunkSession
	httpClient      *http.Client
}

// NewManager creates a transfer manager with safe default paths.
func NewManager(opts Options) *Manager {
	home, _ := os.UserHomeDir()
	if strings.TrimSpace(opts.DownloadsDir) == "" {
		opts.DownloadsDir = filepath.Join(home, "Downloads", "GazeDrop")
	}
	if strings.TrimSpace(opts.StagingDir) == "" {
		opts.StagingDir = filepath.Join(home, ".gazedrop", "staging")
	}
	if opts.MaxBytes <= 0 {
		opts.MaxBytes = DefaultMaxBytes
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Minute}
	}
	return &Manager{
		opts:            opts,
		recovered:       make(map[string]storedReceipt),
		revokedReceipts: make(map[string]time.Time),
		remoteReceipts:  make(map[string]string),
		records:         make(map[string]*model.TransferRecord),
		chunkUploads:    make(map[string]*chunkSession),
		httpClient:      client,
	}
}

// ReceiveParams holds metadata for an inbound transfer.
type ReceiveParams struct {
	SizeKnown          bool
	TransferID         string
	SessionID          string
	Sigil              string
	SigilSymbols       []string
	SenderID           string
	SenderName         string
	Filename           string
	MimeType           string
	Kind               string
	TotalBytes         int64
	ExpectedSHA256     string
	ReceiptVerifier    string
	ReceiptExpiresAt   time.Time
	ReceiptFingerprint string
}

// SendParams holds parameters for an outbound file/clipboard transfer.
type SendParams struct {
	TransferID   string
	TargetURL    string
	PeerID       string
	PeerName     string
	SessionID    string
	SessionToken string
	Sigil        string
	Sender       model.IdentityCard
	FilePath     string
	Filename     string
	MimeType     string
	Kind         string
	Content      []byte
}

var transferIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var (
	ErrInvalidTransferID = errors.New("invalid transfer identifier")
	ErrTransferIDInUse   = errors.New("transfer identifier already in use")
)

// beginReceive reserves the transfer ID before exposing a private staging file.
func (m *Manager) beginReceive(params ReceiveParams) (model.TransferRecord, *os.File, time.Time, error) {
	var zero model.TransferRecord
	var started time.Time
	if params.TotalBytes < 0 || params.TotalBytes > m.opts.MaxBytes {
		return zero, nil, started, errors.New("invalid transfer size")
	}
	tid := strings.TrimSpace(params.TransferID)
	if tid == "" {
		tid = newTransferID()
	}
	if !transferIDPattern.MatchString(tid) {
		return zero, nil, started, ErrInvalidTransferID
	}
	if err := os.MkdirAll(m.opts.StagingDir, 0o700); err != nil {
		return zero, nil, started, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.records[tid]; exists {
		return zero, nil, started, ErrTransferIDInUse
	}
	dir := m.opts.StagingDir
	pattern := "gazedrop-*.part"
	if m.receiptAuthorization(params).key != "" {
		dir = m.receiptDir()
		pattern = "." + tid + ".upload-*.part"
		if !m.roomForUpload(dir, params) {
			return zero, nil, started, errors.New("receiver storage is full; resolve pending files before trying again")
		}
		if err := ensureReceiptDir(dir); err != nil {
			return zero, nil, started, err
		}
	}
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return zero, nil, started, err
	}
	started = time.Now().UTC()
	kind := normalizeKind(params.Kind)
	filename := SanitizeFilename(params.Filename, kind)
	mimeType := strings.TrimSpace(params.MimeType)
	if mimeType == "" {
		mimeType = detectMime(filename, kind)
	}
	rec := model.TransferRecord{TransferID: tid, Direction: "receive", Kind: kind,
		PeerID: params.SenderID, PeerName: params.SenderName, SessionID: params.SessionID,
		Sigil: params.Sigil, Filename: filename, MimeType: mimeType, TotalBytes: params.TotalBytes,
		StagingPath: f.Name(), Status: "in_progress", StartedAt: started.Format(time.RFC3339),
	}
	m.records[tid] = &rec
	return rec, f, started, nil
}

func (m *Manager) awaitApproval(rec model.TransferRecord, digest, expected string, size int64, started time.Time, symbols []string, auth receiptAuthorization) (model.TransferRecord, error) {
	rec.SHA256 = digest
	rec.SHA256Verified = expected != ""
	rec.TotalBytes = size
	rec.BytesSent = size
	rec.Status = "pending_approval"
	updateProgressMetrics(&rec, started, time.Now().UTC())
	rec.Percent = 100
	if auth.key != "" && rec.SHA256Verified {
		m.decisionMu.Lock()
		err := m.persistPending(&rec, auth)
		if err != nil {
			m.decisionMu.Unlock()
			return rec, err
		}
		m.putRecord(rec)
		m.decisionMu.Unlock()
	} else {
		m.putRecord(rec)
	}
	m.publish("transfer.completed", rec)
	if m.opts.OnPendingFile != nil {
		m.opts.OnPendingFile(rec, rec.Sigil, symbols)
	}
	return rec, nil
}

// ReceiveStream stages the payload for a local decision after checking its size and digest.
func (m *Manager) ReceiveStream(params ReceiveParams, body io.Reader) (model.TransferRecord, error) {
	if body == nil {
		return model.TransferRecord{}, errors.New("empty transfer body")
	}
	if params.ExpectedSHA256 == "" {
		params.ReceiptVerifier = ""
	}
	rec, f, started, err := m.beginReceive(params)
	if err != nil {
		return model.TransferRecord{}, err
	}
	m.publish("transfer.started", rec)
	hasher := sha256.New()
	limited := io.LimitReader(body, m.opts.MaxBytes+1)
	buf := make([]byte, 64*1024)
	var written int64
	lastEmit := started

	fail := func(cause error) (model.TransferRecord, error) {
		_ = f.Close()
		_ = os.Remove(rec.StagingPath)
		rec.StagingPath = ""
		rec.Status = "failed"
		rec.Error = cause.Error()
		rec.CompletedAt = model.NowRFC3339()
		m.putRecord(rec)
		m.publish("transfer.failed", rec)
		return rec, cause
	}

	for {
		n, rErr := limited.Read(buf)
		if n > 0 {
			written += int64(n)
			if (params.SizeKnown || params.TotalBytes > 0) && written > params.TotalBytes {
				return fail(errors.New("received byte count exceeds the declared size"))
			}
			if written > m.opts.MaxBytes {
				return fail(fmt.Errorf("transfer exceeds max allowed size (%d bytes)", m.opts.MaxBytes))
			}
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				return fail(fmt.Errorf("write staging file: %w", wErr))
			}
			_, _ = hasher.Write(buf[:n])
			rec.BytesSent = written

			now := time.Now().UTC()
			if now.Sub(lastEmit) >= 100*time.Millisecond {
				lastEmit = now
				updateProgressMetrics(&rec, started, now)
				m.putRecord(rec)
				m.publish("transfer.progress", rec)
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fail(fmt.Errorf("read upload stream: %w", rErr))
		}
	}

	if err := f.Sync(); err != nil {
		return fail(err)
	}
	if err := f.Close(); err != nil {
		return fail(err)
	}

	computedSHA := hex.EncodeToString(hasher.Sum(nil))
	expectedSHA := strings.ToLower(strings.TrimSpace(params.ExpectedSHA256))
	if expectedSHA != "" && computedSHA != expectedSHA {
		return fail(fmt.Errorf("sha256 mismatch: expected %s got %s", expectedSHA, computedSHA))
	}

	if (params.SizeKnown || params.TotalBytes > 0) && params.TotalBytes != written {
		return fail(errors.New("received byte count does not match the declared size"))
	}
	pending, err := m.awaitApproval(rec, computedSHA, expectedSHA, written, started, params.SigilSymbols, m.receiptAuthorization(params))
	if err != nil {
		return fail(err)
	}
	return pending, nil
}

// InitChunked stages the same receiver-owned transfer as a streamed upload.
func (m *Manager) InitChunked(params ReceiveParams) (model.TransferRecord, int64, error) {
	rec, f, started, err := m.beginReceive(params)
	if err != nil {
		return model.TransferRecord{}, 0, err
	}
	m.mu.Lock()
	m.chunkUploads[rec.TransferID] = &chunkSession{
		record: rec, file: f, stagingPath: f.Name(),
		expectedSHA256: strings.ToLower(strings.TrimSpace(params.ExpectedSHA256)),
		receipt:        m.receiptAuthorization(params),
		sizeKnown:      params.SizeKnown || params.TotalBytes > 0,
		sigilSymbols:   params.SigilSymbols, startedAt: started,
	}
	m.mu.Unlock()
	m.publish("transfer.started", rec)
	return rec, DefaultChunkSize, nil
}

func (m *Manager) ownedUpload(id, sessionID string) (*chunkSession, error) {
	m.mu.RLock()
	cs := m.chunkUploads[id]
	m.mu.RUnlock()
	if cs == nil || cs.record.SessionID != sessionID {
		return nil, errors.New("chunked transfer not found")
	}
	return cs, nil
}

// recordRange counts overlapping retries once and preserves support for out-of-order chunks.
func (cs *chunkSession) recordRange(start, end int64) {
	i := sort.Search(len(cs.received), func(i int) bool { return cs.received[i].end >= start })
	j := i
	for j < len(cs.received) && cs.received[j].start <= end {
		r := cs.received[j]
		start = min(start, r.start)
		end = max(end, r.end)
		cs.record.BytesSent -= r.end - r.start
		j++
	}
	cs.record.BytesSent += end - start
	if i == j {
		cs.received = append(cs.received, byteRange{})
		copy(cs.received[i+1:], cs.received[i:])
	} else {
		copy(cs.received[i+1:], cs.received[j:])
		cs.received = cs.received[:len(cs.received)-(j-i-1)]
	}
	cs.received[i] = byteRange{start: start, end: end}
}

// WriteChunk serializes writes and completion for each paired transfer.
func (m *Manager) WriteChunk(id, sessionID string, offset int64, body io.Reader) (model.TransferRecord, error) {
	cs, err := m.ownedUpload(id, sessionID)
	if err != nil {
		return model.TransferRecord{}, err
	}
	const maxChunk = 16 << 20
	data, err := io.ReadAll(io.LimitReader(body, maxChunk+1))
	if err != nil {
		return model.TransferRecord{}, err
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	limit := m.opts.MaxBytes
	if cs.sizeKnown {
		limit = cs.record.TotalBytes
	}
	if cs.file == nil || len(data) > maxChunk || offset < 0 || offset > limit-int64(len(data)) {
		return model.TransferRecord{}, errors.New("chunk out of range or transfer already closed")
	}
	if len(data) > 0 {
		if _, err := cs.file.WriteAt(data, offset); err != nil {
			return model.TransferRecord{}, err
		}
		cs.recordRange(offset, offset+int64(len(data)))
	}
	updateProgressMetrics(&cs.record, cs.startedAt, time.Now().UTC())
	m.putRecord(cs.record)
	m.publish("transfer.progress", cs.record)
	return cs.record, nil
}

func (m *Manager) CompleteChunked(id, sessionID, expectedSHA256 string) (model.TransferRecord, error) {
	cs, err := m.ownedUpload(id, sessionID)
	if err != nil {
		return model.TransferRecord{}, err
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.file == nil {
		return model.TransferRecord{}, errors.New("transfer already closed")
	}
	// Missing bytes can still be sent after a premature completion request.
	if len(cs.received) > 1 || (len(cs.received) == 1 && cs.received[0].start != 0) ||
		(cs.sizeKnown && cs.record.BytesSent != cs.record.TotalBytes) {
		return model.TransferRecord{}, errors.New("transfer still has missing bytes")
	}
	want := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if want == "" {
		want = cs.expectedSHA256
	}
	h := sha256.New()
	f := cs.file
	size, readErr := io.Copy(h, io.NewSectionReader(f, 0, cs.record.BytesSent))
	syncErr := f.Sync()
	closeErr := f.Close()
	cs.file = nil
	m.mu.Lock()
	delete(m.chunkUploads, id)
	m.mu.Unlock()
	digest := hex.EncodeToString(h.Sum(nil))
	err = errors.Join(readErr, syncErr, closeErr)
	if err == nil && ((want != "" && want != digest) || (cs.expectedSHA256 != "" && cs.expectedSHA256 != digest)) {
		err = errors.New("sha256 mismatch")
	}
	if err == nil {
		var pending model.TransferRecord
		pending, err = m.awaitApproval(cs.record, digest, want, size, cs.startedAt, cs.sigilSymbols, cs.receipt)
		if err == nil {
			return pending, nil
		}
	}
	_ = os.Remove(cs.stagingPath)
	cs.record.Status = "failed"
	cs.record.StagingPath = ""
	cs.record.Error = err.Error()
	cs.record.CompletedAt = model.NowRFC3339()
	m.putRecord(cs.record)
	m.publish("transfer.failed", cs.record)
	return cs.record, err
}

// FinalizePendingFile moves a previously staged consent-gated file into ~/Downloads/GazeDrop/.
func (m *Manager) FinalizePendingFile(transferID string) (model.TransferRecord, error) {
	m.decisionMu.Lock()
	defer m.decisionMu.Unlock()
	if r, ok := m.recovered[transferID]; ok {
		return m.decideRecovered(r, true)
	}
	m.mu.RLock()
	recPtr, ok := m.records[transferID]
	var rec model.TransferRecord
	if ok {
		rec = *recPtr
	}
	m.mu.RUnlock()
	if !ok {
		return model.TransferRecord{}, errors.New("transfer not found")
	}
	if rec.Status != "pending_approval" {
		return rec, fmt.Errorf("transfer is not pending approval (status=%s)", rec.Status)
	}
	return m.finalizeToDownloads(rec, rec.StagingPath)
}

// RejectPendingFile removes a staged consent-gated file without saving it to Downloads.
func (m *Manager) RejectPendingFile(transferID string) (model.TransferRecord, error) {
	m.decisionMu.Lock()
	defer m.decisionMu.Unlock()
	if r, ok := m.recovered[transferID]; ok {
		return m.decideRecovered(r, false)
	}
	m.mu.Lock()
	recPtr, ok := m.records[transferID]
	if !ok {
		m.mu.Unlock()
		return model.TransferRecord{}, errors.New("transfer not found")
	}
	if recPtr.Status != "pending_approval" {
		m.mu.Unlock()
		return model.TransferRecord{}, errors.New("transfer is no longer pending approval")
	}
	if recPtr.StagingPath != "" {
		if err := os.Remove(recPtr.StagingPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			m.mu.Unlock()
			return model.TransferRecord{}, err
		}
		recPtr.StagingPath = ""
	}
	recPtr.Status = "rejected"
	recPtr.RecipientDecision = "rejected"
	recPtr.CompletedAt = model.NowRFC3339()
	rec := *recPtr
	m.mu.Unlock()
	m.publish("transfer.failed", rec)
	return rec, nil
}

func (m *Manager) finalizeToDownloads(rec model.TransferRecord, stagingPath string) (model.TransferRecord, error) {
	if err := os.MkdirAll(m.opts.DownloadsDir, 0o755); err != nil {
		return rec, fmt.Errorf("create downloads dir: %w", err)
	}
	destPath, err := saveUnique(stagingPath, m.opts.DownloadsDir, rec.Filename)
	if err != nil {
		return rec, err
	}

	rec.SavedPath = destPath
	rec.StagingPath = ""
	rec.Status = "completed"
	rec.RecipientDecision = "saved"
	rec.CompletedAt = model.NowRFC3339()
	m.putRecord(rec)
	m.publish("transfer.completed", rec)

	if rec.Kind == "clipboard" && m.opts.SyncClipboard && rec.TotalBytes <= 1<<20 && strings.HasPrefix(rec.MimeType, "text/") {
		if raw, err := os.ReadFile(destPath); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = notify.WriteClipboardText(ctx, string(raw))
			cancel()
		}
	}

	if m.opts.Notifier != nil {
		m.opts.Notifier.Notify(
			"GazeDrop XR",
			fmt.Sprintf("Beamed from %s", rec.PeerName),
			fmt.Sprintf("%s (%s) saved to GazeDrop", filepath.Base(destPath), humanBytes(rec.TotalBytes)),
		)
	}
	return rec, nil
}

// SendFile streams a local file or in-memory bytes to a peer with real-time progress and SHA-256 verification.
func (m *Manager) SendFile(ctx context.Context, params SendParams) (model.TransferRecord, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(params.TargetURL), "/")
	if baseURL == "" || params.SessionID == "" || params.SessionToken == "" {
		return model.TransferRecord{}, errors.New("a paired destination is required")
	}
	tid := params.TransferID
	if tid == "" {
		tid = newTransferID()
	} else if !transferIDPattern.MatchString(tid) {
		return model.TransferRecord{}, ErrInvalidTransferID
	}

	var (
		totalBytes int64
		shaHex     string
		filename   string
		bodyReader io.ReadCloser
	)

	kind := normalizeKind(params.Kind)
	if params.FilePath != "" {
		info, err := os.Stat(params.FilePath)
		if err != nil {
			return model.TransferRecord{}, fmt.Errorf("stat file: %w", err)
		}
		if info.IsDir() {
			return model.TransferRecord{}, errors.New("cannot beam a directory directly; pass a file")
		}
		totalBytes = info.Size()
		if totalBytes > m.opts.MaxBytes {
			return model.TransferRecord{}, fmt.Errorf("file exceeds max transfer limit (%d bytes)", m.opts.MaxBytes)
		}
		sum, err := hashFileSHA256(params.FilePath)
		if err != nil {
			return model.TransferRecord{}, err
		}
		shaHex = sum
		filename = params.Filename
		if strings.TrimSpace(filename) == "" {
			filename = filepath.Base(params.FilePath)
		}
		f, err := os.Open(params.FilePath)
		if err != nil {
			return model.TransferRecord{}, err
		}
		bodyReader = f
	} else {
		sum := sha256.Sum256(params.Content)
		shaHex = hex.EncodeToString(sum[:])
		totalBytes = int64(len(params.Content))
		filename = params.Filename
		bodyReader = io.NopCloser(bytes.NewReader(params.Content))
	}
	defer bodyReader.Close()

	safeName := SanitizeFilename(filename, kind)
	mimeType := strings.TrimSpace(params.MimeType)
	if mimeType == "" {
		mimeType = detectMime(safeName, kind)
	}

	started := time.Now().UTC()
	rec := model.TransferRecord{
		TransferID: tid,
		Direction:  "send",
		Kind:       kind,
		PeerID:     params.PeerID,
		PeerName:   params.PeerName,
		SessionID:  params.SessionID,
		Sigil:      params.Sigil,
		Filename:   safeName,
		MimeType:   mimeType,
		TotalBytes: totalBytes,
		SHA256:     shaHex,
		Status:     "in_progress",
		StartedAt:  started.Format(time.RFC3339),
	}
	if rec.PeerName == "" {
		rec.PeerName = params.PeerID
	}
	m.mu.Lock()
	if _, exists := m.records[tid]; exists {
		m.mu.Unlock()
		return model.TransferRecord{}, ErrTransferIDInUse
	}
	initial := rec
	m.records[tid] = &initial
	m.mu.Unlock()
	m.publish("transfer.started", rec)

	pr := &progressReader{
		r:        bodyReader,
		total:    totalBytes,
		lastEmit: started,
		onUpdate: func(sent int64, now time.Time) {
			m.mu.Lock()
			defer m.mu.Unlock()
			current := *m.records[tid]
			if current.Status == "in_progress" {
				current.BytesSent = sent
				updateProgressMetrics(&current, started, now)
				m.records[tid] = &current
				// A late reader update must not follow a failure that ended the request.
				m.publish("transfer.progress", current)
			}
		},
	}
	fail := func(cause error) (model.TransferRecord, error) {
		m.mu.Lock()
		failed := *m.records[tid]
		failed.Status = "failed"
		failed.Error = cause.Error()
		failed.CompletedAt = model.NowRFC3339()
		m.records[tid] = &failed
		m.mu.Unlock()
		m.publish("transfer.failed", failed)
		return failed, cause
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/transfers/upload", pr)
	if err != nil {
		return fail(err)
	}
	req.ContentLength = totalBytes
	if totalBytes == 0 {
		req.Body = http.NoBody
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-GazeDrop-Transfer-ID", tid)
	req.Header.Set("X-GazeDrop-Sender-ID", params.Sender.PeerID)
	req.Header.Set("X-GazeDrop-Sender-Name", params.Sender.DisplayName)
	req.Header.Set("X-GazeDrop-Filename", strings.Map(func(r rune) rune {
		if r > 126 {
			return '_'
		}
		return r
	}, safeName))
	req.Header.Set("X-GazeDrop-Filename-UTF8", url.PathEscape(safeName))
	req.Header.Set("X-GazeDrop-Mime", mimeType)
	req.Header.Set("X-GazeDrop-Size", strconv.FormatInt(totalBytes, 10))
	req.Header.Set("X-GazeDrop-SHA256", shaHex)
	req.Header.Set("X-GazeDrop-Kind", kind)
	req.Header.Set("X-GazeDrop-Require-Consent", "true")
	req.Header.Set("X-GazeDrop-Session", params.SessionID)
	req.Header.Set("Authorization", "Bearer "+params.SessionToken)

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return fail(fmt.Errorf("beam upload failed: %w", err))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fail(fmt.Errorf("peer rejected transfer (HTTP %d)", resp.StatusCode))
	}

	remoteReceipt, verified := readVerifiedReceipt(resp.Body, shaHex, totalBytes)
	if !verified || (remoteReceipt.SessionID != "" && remoteReceipt.SessionID != params.SessionID) ||
		(remoteReceipt.Status != "pending_approval" && remoteReceipt.Status != "completed") {
		return fail(errors.New("peer did not provide a verified transfer receipt"))
	}
	if remoteReceipt.Status == "pending_approval" {
		m.mu.Lock()
		m.remoteReceipts[tid] = remoteReceipt.TransferID
		m.mu.Unlock()
	}
	now := time.Now().UTC()
	rec.BytesSent = totalBytes
	updateProgressMetrics(&rec, started, now)
	rec.Percent = 100
	rec.SHA256Verified = true
	if remoteReceipt.Status == "pending_approval" {
		rec.Status = "pending_approval"
	} else {
		rec.Status = "completed"
	}
	rec.CompletedAt = now.Format(time.RFC3339)
	m.putRecord(rec)
	m.publish("transfer.completed", rec)
	return rec, nil
}

func readVerifiedReceipt(body io.Reader, digest string, size int64) (model.TransferRecord, bool) {
	// An omitted byte count cannot prove delivery of an empty file.
	var wire struct {
		model.TransferRecord
		Sent  *int64 `json:"bytes_sent"`
		Total *int64 `json:"total_bytes"`
	}
	err := json.NewDecoder(io.LimitReader(body, 64*1024)).Decode(&wire)
	if err != nil || wire.Sent == nil || wire.Total == nil {
		return model.TransferRecord{}, false
	}
	receipt := wire.TransferRecord
	receipt.BytesSent, receipt.TotalBytes = *wire.Sent, *wire.Total
	return receipt, transferIDPattern.MatchString(receipt.TransferID) && receipt.SHA256Verified &&
		strings.EqualFold(receipt.SHA256, digest) && receipt.BytesSent == size && receipt.TotalBytes == size
}

// RefreshReceipt asks the original receiver for its local decision. Unreachable
// and older peers leave the sender's last known delivery state intact.
func (m *Manager) RefreshReceipt(ctx context.Context, rec model.TransferRecord, session model.GazeSession) (model.TransferRecord, error) {
	m.mu.RLock()
	id := m.remoteReceipts[rec.TransferID]
	m.mu.RUnlock()
	if id == "" || rec.Status != "pending_approval" || rec.Direction != "send" ||
		session.SessionID != rec.SessionID || !session.MatchesDestination(rec.PeerID, session.TargetURL) {
		return rec, errors.New("no paired receipt available")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, session.TargetURL+"/api/v1/transfers/"+url.PathEscape(id)+"/receipt", nil)
	if err != nil {
		return rec, err
	}
	req.Header.Set("X-GazeDrop-Session", session.SessionID)
	req.Header.Set("Authorization", "Bearer "+session.SessionToken)
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return rec, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return rec, errors.New("receipt unavailable on receiver")
	}
	remote, verified := readVerifiedReceipt(resp.Body, rec.SHA256, rec.TotalBytes)
	if !verified || remote.TransferID != id || remote.SessionID != session.SessionID {
		return rec, errors.New("invalid receiver receipt")
	}
	var decision string
	switch remote.Status {
	case "pending_approval":
		latest, _ := m.Get(rec.TransferID)
		return latest, nil
	case "completed":
		decision = "saved"
	case "rejected":
		decision = "rejected"
	default:
		return rec, errors.New("unknown receiver decision")
	}
	if remote.RecipientDecision != "" && remote.RecipientDecision != decision {
		return rec, errors.New("inconsistent receiver decision")
	}
	rec.RecipientDecision = decision
	rec.Status = remote.Status
	rec.CompletedAt = model.NowRFC3339()
	m.mu.Lock()
	if existing := m.records[rec.TransferID]; existing.Status != "pending_approval" {
		decided := *existing
		m.mu.Unlock()
		return decided, nil
	}
	delete(m.remoteReceipts, rec.TransferID)
	cp := rec
	m.records[rec.TransferID] = &cp
	m.mu.Unlock()
	m.publish("transfer.completed", rec)
	return rec, nil
}

// Get returns a transfer record by ID.
func (m *Manager) Get(id string) (model.TransferRecord, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.records[id]
	if !ok {
		return model.TransferRecord{}, false
	}
	return *rec, true
}

// List returns transfer records sorted newest first.
func (m *Manager) List() []model.TransferRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]model.TransferRecord, 0, len(m.records))
	for _, rec := range m.records {
		out = append(out, *rec)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].StartedAt > out[j].StartedAt
	})
	return out
}

func (m *Manager) putRecord(rec model.TransferRecord) {
	m.mu.Lock()
	cp := rec
	m.records[rec.TransferID] = &cp
	m.mu.Unlock()
}

func (m *Manager) publish(eventType string, payload any) {
	if m.opts.Hub != nil {
		m.opts.Hub.Publish(eventType, payload)
	}
}

type progressReader struct {
	r        io.Reader
	sent     int64
	total    int64
	lastEmit time.Time
	onUpdate func(sent int64, now time.Time)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.sent += int64(n)
		now := time.Now().UTC()
		if p.sent == p.total || now.Sub(p.lastEmit) >= 100*time.Millisecond {
			p.lastEmit = now
			if p.onUpdate != nil {
				p.onUpdate(p.sent, now)
			}
		}
	}
	return n, err
}

func updateProgressMetrics(rec *model.TransferRecord, started, now time.Time) {
	if rec.TotalBytes > 0 {
		pct := (float64(rec.BytesSent) / float64(rec.TotalBytes)) * 100
		if pct > 100 {
			pct = 100
		}
		rec.Percent = pct
	}
	elapsed := now.Sub(started).Seconds()
	if elapsed > 0.001 {
		rec.SpeedBPS = float64(rec.BytesSent) / elapsed
	}
}

// SanitizeFilename strips traversal segments, control chars, and leading dots.
func SanitizeFilename(raw, kind string) string {
	s := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	s = filepath.Base(s)
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r == 127 || r == '/' || r == '\\' || r == ':' {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > 180 {
			break
		}
		b.WriteRune(r)
	}
	clean := strings.TrimLeft(strings.TrimSpace(b.String()), ".")
	if clean == "" || clean == "." || clean == ".." {
		switch kind {
		case "clipboard":
			return fmt.Sprintf("clipboard-%d.txt", time.Now().Unix())
		case "image":
			return fmt.Sprintf("screenshot-%d.png", time.Now().Unix())
		default:
			return fmt.Sprintf("gazedrop-%d.bin", time.Now().Unix())
		}
	}
	return clean
}

// Reserve the destination atomically. On one volume a hard link publishes the
// completed file immediately; other volumes use an exclusively created copy.
func saveUnique(src, dir, filename string) (string, error) {
	ext := filepath.Ext(filename)
	for i := 0; ; i++ {
		name := filename
		if i > 0 {
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(filename, ext), i, ext)
		}
		dst := filepath.Join(dir, name)
		err := os.Link(src, dst)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			err = copyExclusive(src, dst)
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_ = os.Remove(src)
		return dst, nil
	}
}

func copyExclusive(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	if err := errors.Join(copyErr, out.Close()); err != nil {
		_ = os.Remove(dst)
		return err
	}
	return nil
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func normalizeKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "clipboard":
		return "clipboard"
	case "image":
		return "image"
	default:
		return "file"
	}
}

func detectMime(filename, kind string) string {
	if ext := filepath.Ext(filename); ext != "" {
		if m := mime.TypeByExtension(ext); m != "" {
			return m
		}
	}
	if kind == "clipboard" {
		return "text/plain; charset=utf-8"
	}
	if kind == "image" {
		return "image/png"
	}
	return "application/octet-stream"
}

func newTransferID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "tx-" + hex.EncodeToString(b)
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
