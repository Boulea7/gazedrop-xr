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
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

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
	DownloadsDir   string
	StagingDir     string
	MaxBytes       int64
	RequireConsent bool
	SyncClipboard  bool
	Hub            *events.Hub
	Notifier       *notify.Notifier
	HTTPClient     *http.Client
	OnPendingFile  func(rec model.TransferRecord, sigil string, sigilSymbols []string)
}

type chunkSession struct {
	record         model.TransferRecord
	file           *os.File
	stagingPath    string
	expectedSHA256 string
	requireConsent bool
	sigilSymbols   []string
	startedAt      time.Time
}

// Manager coordinates streaming and chunked LAN file/clipboard transfers.
type Manager struct {
	mu           sync.RWMutex
	opts         Options
	records      map[string]*model.TransferRecord
	chunkUploads map[string]*chunkSession
	httpClient   *http.Client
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
		opts:         opts,
		records:      make(map[string]*model.TransferRecord),
		chunkUploads: make(map[string]*chunkSession),
		httpClient:   client,
	}
}

// ReceiveParams holds metadata for an inbound transfer.
type ReceiveParams struct {
	TransferID     string
	SessionID      string
	Sigil          string
	SigilSymbols   []string
	SenderID       string
	SenderName     string
	Filename       string
	MimeType       string
	Kind           string
	TotalBytes     int64
	ExpectedSHA256 string
	RequireConsent bool
}

// SendParams holds parameters for an outbound file/clipboard transfer.
type SendParams struct {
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
	RequireCons  bool
}

// ReceiveStream streams an incoming file/clipboard upload directly to staging,
// verifies SHA-256, emits live progress events, and saves or stages for consent.
func (m *Manager) ReceiveStream(params ReceiveParams, body io.Reader) (model.TransferRecord, error) {
	if body == nil {
		return model.TransferRecord{}, errors.New("empty transfer body")
	}
	if err := os.MkdirAll(m.opts.StagingDir, 0o700); err != nil {
		return model.TransferRecord{}, fmt.Errorf("create staging dir: %w", err)
	}

	tid := strings.TrimSpace(params.TransferID)
	if tid == "" {
		tid = newTransferID()
	}
	kind := normalizeKind(params.Kind)
	safeName := SanitizeFilename(params.Filename, kind)
	mimeType := strings.TrimSpace(params.MimeType)
	if mimeType == "" {
		mimeType = detectMime(safeName, kind)
	}
	senderName := strings.TrimSpace(params.SenderName)
	if senderName == "" {
		senderName = params.SenderID
	}
	if senderName == "" {
		senderName = "LAN Peer"
	}

	stagingPath := filepath.Join(m.opts.StagingDir, tid+"-"+safeName+".part")
	f, err := os.OpenFile(stagingPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return model.TransferRecord{}, fmt.Errorf("open staging file: %w", err)
	}

	started := time.Now().UTC()
	rec := model.TransferRecord{
		TransferID:  tid,
		Direction:   "receive",
		Kind:        kind,
		PeerID:      params.SenderID,
		PeerName:    senderName,
		SessionID:   params.SessionID,
		Sigil:       params.Sigil,
		Filename:    safeName,
		MimeType:    mimeType,
		TotalBytes:  params.TotalBytes,
		StagingPath: stagingPath,
		Status:      "in_progress",
		StartedAt:   started.Format(time.RFC3339),
	}
	m.putRecord(rec)
	m.publish("transfer.started", rec)

	hasher := sha256.New()
	limited := io.LimitReader(body, m.opts.MaxBytes+1)
	buf := make([]byte, 64*1024)
	var written int64
	lastEmit := started

	fail := func(cause error) (model.TransferRecord, error) {
		_ = f.Close()
		_ = os.Remove(stagingPath)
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
			if written > m.opts.MaxBytes {
				return fail(fmt.Errorf("transfer exceeds max allowed size (%d bytes)", m.opts.MaxBytes))
			}
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				return fail(fmt.Errorf("write staging file: %w", wErr))
			}
			_, _ = hasher.Write(buf[:n])

			now := time.Now().UTC()
			if now.Sub(lastEmit) >= 100*time.Millisecond {
				lastEmit = now
				rec.BytesSent = written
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

	now := time.Now().UTC()
	rec.BytesSent = written
	if rec.TotalBytes <= 0 {
		rec.TotalBytes = written
	}
	rec.SHA256 = computedSHA
	rec.SHA256Verified = true
	updateProgressMetrics(&rec, started, now)
	rec.Percent = 100

	needConsent := m.opts.RequireConsent || params.RequireConsent
	if needConsent {
		rec.Status = "pending_approval"
		m.putRecord(rec)
		if m.opts.OnPendingFile != nil {
			m.opts.OnPendingFile(rec, params.Sigil, params.SigilSymbols)
		}
		return rec, nil
	}

	return m.finalizeToDownloads(rec, stagingPath)
}

// InitChunked starts a resumable chunked upload session.
func (m *Manager) InitChunked(params ReceiveParams) (model.TransferRecord, int64, error) {
	if err := os.MkdirAll(m.opts.StagingDir, 0o700); err != nil {
		return model.TransferRecord{}, 0, err
	}
	if params.TotalBytes > m.opts.MaxBytes {
		return model.TransferRecord{}, 0, fmt.Errorf("file size exceeds max allowed (%d bytes)", m.opts.MaxBytes)
	}

	tid := strings.TrimSpace(params.TransferID)
	if tid == "" {
		tid = newTransferID()
	}
	kind := normalizeKind(params.Kind)
	safeName := SanitizeFilename(params.Filename, kind)
	mimeType := strings.TrimSpace(params.MimeType)
	if mimeType == "" {
		mimeType = detectMime(safeName, kind)
	}
	senderName := strings.TrimSpace(params.SenderName)
	if senderName == "" {
		senderName = params.SenderID
	}
	if senderName == "" {
		senderName = "LAN Peer"
	}

	stagingPath := filepath.Join(m.opts.StagingDir, tid+"-"+safeName+".part")
	f, err := os.OpenFile(stagingPath, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o600)
	if err != nil {
		return model.TransferRecord{}, 0, err
	}

	started := time.Now().UTC()
	rec := model.TransferRecord{
		TransferID:  tid,
		Direction:   "receive",
		Kind:        kind,
		PeerID:      params.SenderID,
		PeerName:    senderName,
		SessionID:   params.SessionID,
		Sigil:       params.Sigil,
		Filename:    safeName,
		MimeType:    mimeType,
		TotalBytes:  params.TotalBytes,
		StagingPath: stagingPath,
		Status:      "in_progress",
		StartedAt:   started.Format(time.RFC3339),
	}

	m.mu.Lock()
	cp := rec
	m.records[tid] = &cp
	m.chunkUploads[tid] = &chunkSession{
		record:         rec,
		file:           f,
		stagingPath:    stagingPath,
		expectedSHA256: strings.ToLower(strings.TrimSpace(params.ExpectedSHA256)),
		requireConsent: m.opts.RequireConsent || params.RequireConsent,
		sigilSymbols:   params.SigilSymbols,
		startedAt:      started,
	}
	m.mu.Unlock()

	m.publish("transfer.started", rec)
	return rec, DefaultChunkSize, nil
}

// WriteChunk writes a byte slice at a given offset for an active chunked transfer.
func (m *Manager) WriteChunk(transferID string, offset int64, body io.Reader) (model.TransferRecord, error) {
	if offset < 0 {
		return model.TransferRecord{}, errors.New("negative chunk offset")
	}

	m.mu.RLock()
	cs, ok := m.chunkUploads[transferID]
	m.mu.RUnlock()
	if !ok {
		return model.TransferRecord{}, errors.New("chunked transfer not found")
	}

	data, err := io.ReadAll(io.LimitReader(body, 16<<20)) // max 16 MiB per single chunk request
	if err != nil {
		return model.TransferRecord{}, err
	}
	if offset+int64(len(data)) > m.opts.MaxBytes {
		return model.TransferRecord{}, fmt.Errorf("chunk exceeds max file size (%d)", m.opts.MaxBytes)
	}

	if _, err := cs.file.WriteAt(data, offset); err != nil {
		return model.TransferRecord{}, err
	}

	now := time.Now().UTC()
	m.mu.Lock()
	end := offset + int64(len(data))
	if end > cs.record.BytesSent {
		cs.record.BytesSent = end
	}
	updateProgressMetrics(&cs.record, cs.startedAt, now)
	rec := cs.record
	cp := rec
	m.records[transferID] = &cp
	m.mu.Unlock()

	m.publish("transfer.progress", rec)
	return rec, nil
}

// CompleteChunked verifies SHA-256 and finalizes a chunked upload.
func (m *Manager) CompleteChunked(transferID, expectedSHA256 string) (model.TransferRecord, error) {
	m.mu.Lock()
	cs, ok := m.chunkUploads[transferID]
	if ok {
		delete(m.chunkUploads, transferID)
	}
	m.mu.Unlock()
	if !ok {
		return model.TransferRecord{}, errors.New("chunked transfer not found")
	}

	_ = cs.file.Sync()
	if _, err := cs.file.Seek(0, io.SeekStart); err != nil {
		_ = cs.file.Close()
		return model.TransferRecord{}, err
	}

	h := sha256.New()
	size, err := io.Copy(h, cs.file)
	_ = cs.file.Close()
	if err != nil {
		_ = os.Remove(cs.stagingPath)
		return model.TransferRecord{}, err
	}

	computed := hex.EncodeToString(h.Sum(nil))
	want := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if want == "" {
		want = cs.expectedSHA256
	}
	if want != "" && want != computed {
		_ = os.Remove(cs.stagingPath)
		cs.record.Status = "failed"
		cs.record.Error = fmt.Sprintf("sha256 mismatch: expected %s got %s", want, computed)
		cs.record.CompletedAt = model.NowRFC3339()
		m.putRecord(cs.record)
		m.publish("transfer.failed", cs.record)
		return cs.record, errors.New(cs.record.Error)
	}

	now := time.Now().UTC()
	cs.record.BytesSent = size
	if cs.record.TotalBytes <= 0 {
		cs.record.TotalBytes = size
	}
	cs.record.SHA256 = computed
	cs.record.SHA256Verified = true
	updateProgressMetrics(&cs.record, cs.startedAt, now)
	cs.record.Percent = 100

	if cs.requireConsent {
		cs.record.Status = "pending_approval"
		m.putRecord(cs.record)
		if m.opts.OnPendingFile != nil {
			m.opts.OnPendingFile(cs.record, cs.record.Sigil, cs.sigilSymbols)
		}
		return cs.record, nil
	}

	return m.finalizeToDownloads(cs.record, cs.stagingPath)
}

// FinalizePendingFile moves a previously staged consent-gated file into ~/Downloads/GazeDrop/.
func (m *Manager) FinalizePendingFile(transferID string) (model.TransferRecord, error) {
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
	m.mu.Lock()
	recPtr, ok := m.records[transferID]
	if !ok {
		m.mu.Unlock()
		return model.TransferRecord{}, errors.New("transfer not found")
	}
	if recPtr.StagingPath != "" {
		_ = os.Remove(recPtr.StagingPath)
		recPtr.StagingPath = ""
	}
	recPtr.Status = "rejected"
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
	destPath := UniqueDestPath(m.opts.DownloadsDir, rec.Filename)
	if err := moveFile(stagingPath, destPath); err != nil {
		rec.Status = "failed"
		rec.Error = err.Error()
		m.putRecord(rec)
		m.publish("transfer.failed", rec)
		return rec, err
	}

	rec.SavedPath = destPath
	rec.StagingPath = ""
	rec.Status = "completed"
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
	if baseURL == "" {
		return model.TransferRecord{}, errors.New("target URL is required")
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

	tid := newTransferID()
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
	m.putRecord(rec)
	m.publish("transfer.started", rec)

	pr := &progressReader{
		r:        bodyReader,
		started:  started,
		lastEmit: started,
		onUpdate: func(sent int64, now time.Time) {
			rec.BytesSent = sent
			updateProgressMetrics(&rec, started, now)
			m.putRecord(rec)
			m.publish("transfer.progress", rec)
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/transfers/upload", pr)
	if err != nil {
		rec.Status = "failed"
		rec.Error = err.Error()
		m.putRecord(rec)
		m.publish("transfer.failed", rec)
		return rec, err
	}
	req.ContentLength = totalBytes
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-GazeDrop-Transfer-ID", tid)
	req.Header.Set("X-GazeDrop-Sender-ID", params.Sender.PeerID)
	req.Header.Set("X-GazeDrop-Sender-Name", params.Sender.DisplayName)
	req.Header.Set("X-GazeDrop-Filename", safeName)
	req.Header.Set("X-GazeDrop-Mime", mimeType)
	req.Header.Set("X-GazeDrop-Size", strconv.FormatInt(totalBytes, 10))
	req.Header.Set("X-GazeDrop-SHA256", shaHex)
	req.Header.Set("X-GazeDrop-Kind", kind)
	if params.RequireCons {
		req.Header.Set("X-GazeDrop-Require-Consent", "true")
	}
	if params.SessionID != "" {
		req.Header.Set("X-GazeDrop-Session", params.SessionID)
	}
	if params.SessionToken != "" {
		req.Header.Set("Authorization", "Bearer "+params.SessionToken)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		rec.Status = "failed"
		rec.Error = err.Error()
		rec.CompletedAt = model.NowRFC3339()
		m.putRecord(rec)
		m.publish("transfer.failed", rec)
		return rec, fmt.Errorf("beam upload failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		err = fmt.Errorf("peer rejected transfer (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
		rec.Status = "failed"
		rec.Error = err.Error()
		rec.CompletedAt = model.NowRFC3339()
		m.putRecord(rec)
		m.publish("transfer.failed", rec)
		return rec, err
	}

	var remoteReceipt model.TransferRecord
	_ = json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&remoteReceipt)
	if remoteReceipt.SHA256 != "" && !strings.EqualFold(remoteReceipt.SHA256, shaHex) {
		err = fmt.Errorf("peer receipt sha256 mismatch: local=%s remote=%s", shaHex, remoteReceipt.SHA256)
		rec.Status = "failed"
		rec.Error = err.Error()
		rec.CompletedAt = model.NowRFC3339()
		m.putRecord(rec)
		m.publish("transfer.failed", rec)
		return rec, err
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
	started  time.Time
	lastEmit time.Time
	onUpdate func(sent int64, now time.Time)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.sent += int64(n)
		now := time.Now().UTC()
		if now.Sub(p.lastEmit) >= 100*time.Millisecond {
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
		b.WriteRune(r)
		if b.Len() >= 180 {
			break
		}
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

// UniqueDestPath avoids clobbering existing files in Downloads/GazeDrop.
func UniqueDestPath(dir, filename string) string {
	candidate := filepath.Join(dir, filename)
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	ext := filepath.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	for i := 1; i < 10000; i++ {
		next := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(next); errors.Is(err, os.ErrNotExist) {
			return next
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d%s", base, time.Now().UnixNano(), ext))
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	// Cross-device fallback: copy + remove.
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	_ = os.Remove(src)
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
