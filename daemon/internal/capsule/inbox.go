package capsule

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
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/events"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/handshake"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/notify"
)

// FileDecisionHooks integrates consent-gated file transfers with the Inbox Consent Gate.
type FileDecisionHooks struct {
	Approve func(transferID string) (model.TransferRecord, error)
	Reject  func(transferID string) (model.TransferRecord, error)
}

// DispatchFunc optionally executes a local agent handoff after explicit receiver consent.
type DispatchFunc func(ctx context.Context, agent, capsulePath, handoffPath string, cap model.ContextCapsule) (string, error)

// BundleDispatchFunc executes a Bundle v2 seeded dispatch after explicit consent.
// bundleDir is the approved Bundle directory; handoffPath and seedPromptPath are
// rendered inside it. Implementations must honor the same staged/exec boundary
// as the v1 dispatch path.
type BundleDispatchFunc func(ctx context.Context, agent, bundleDir, handoffPath, seedPromptPath string) (string, error)

// InboxOptions configures the Consent-Gated Inbox Manager.
type InboxOptions struct {
	LocalPeerID      string
	InboxDir         string
	BundleDir        string
	DispatchExec     bool
	Hub              *events.Hub
	Notifier         *notify.Notifier
	HTTPClient       *http.Client
	FileHooks        FileDecisionHooks
	DispatchFn       DispatchFunc
	BundleDispatchFn BundleDispatchFunc
	PairingActive    func(string) bool
}

// ApproveOptions specifies the explicit receiver decision on a pending inbox item.
type ApproveOptions struct {
	Action      string // "save" | "dispatch"
	TargetAgent string // claude-code | codex | antigravity | persona | buffin | auto
}

// InboxManager enforces the Agent Capsule Consent Gate:
// received capsules are held in memory as pending_approval and are NEVER written
// to ~/.gazedrop/inbox/ or dispatched to any local Agent until explicitly approved.
type InboxManager struct {
	mu         sync.RWMutex
	opts       InboxOptions
	items      map[string]*model.InboxItem
	excerpts   map[string]excerptOrigin
	legacy     *legacyPendingStore
	httpClient *http.Client
}

// NewInboxManager creates a new consent-gated inbox manager.
func NewInboxManager(opts InboxOptions) *InboxManager {
	home, _ := os.UserHomeDir()
	if strings.TrimSpace(opts.InboxDir) == "" {
		opts.InboxDir = filepath.Join(home, ".gazedrop", "inbox")
	}
	if strings.TrimSpace(opts.BundleDir) == "" {
		opts.BundleDir = filepath.Join(home, ".gazedrop", "bundles")
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &InboxManager{
		opts:       opts,
		items:      make(map[string]*model.InboxItem),
		excerpts:   make(map[string]excerptOrigin),
		httpClient: client,
	}
}

// SetFileHooks attaches transfer finalization callbacks for consent-gated file beams.
func (m *InboxManager) SetFileHooks(hooks FileDecisionHooks) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opts.FileHooks = hooks
}

// ReceiveCapsule registers an incoming .agctx.json Context Capsule as pending_approval.
// It strictly does NOT touch ~/.gazedrop/inbox/ or spawn any agent.
func (m *InboxManager) ReceiveCapsule(cap model.ContextCapsule, sessionID, sigil string, sigilSymbols []string) model.InboxItem {
	if cap.Version == "" {
		cap.Version = model.CapsuleVersion
	}
	if cap.ID == "" {
		cap.ID = newCapsuleID()
	}
	if cap.Timestamp == "" {
		cap.Timestamp = model.NowRFC3339()
	}
	if sigil != "" && cap.Sender.Sigil == "" {
		cap.Sender.Sigil = sigil
	}
	SanitizeCapsule(&cap)

	item := model.InboxItem{
		ID:           newInboxID(),
		Kind:         "capsule",
		Status:       "pending_approval",
		SessionID:    sessionID,
		Sigil:        sigil,
		SigilSymbols: append([]string(nil), sigilSymbols...),
		SigilNames:   handshake.ComparisonNames(sigilSymbols),
		Sender:       cap.Sender,
		Capsule:      &cap,
		ReceivedAt:   model.NowRFC3339(),
	}

	m.mu.Lock()
	cp := item
	m.items[item.ID] = &cp
	m.mu.Unlock()

	m.publish("inbox.pending_approval", item)
	if m.opts.Notifier != nil {
		m.opts.Notifier.NotifyCapsulePending(cap.Sender.DisplayName, sigil, cap.RepoName, cap.Branch, cap.PromptIntent)
	}
	return item
}

// AddPendingFile places a consent-gated file transfer into the Inbox Consent Gate.
func (m *InboxManager) AddPendingFile(rec model.TransferRecord, sigil string, sigilSymbols []string) model.InboxItem {
	item := m.fileInboxItem(rec, sigil, sigilSymbols)
	m.storeItem(item)
	m.publish("inbox.pending_approval", item)
	if m.opts.Notifier != nil {
		m.opts.Notifier.NotifyFilePending(rec.PeerName, sigil, rec.Filename, rec.TotalBytes)
	}
	return item
}

// RestoreFile rebuilds the original owner's entry without sending a new notification.
func (m *InboxManager) RestoreFile(rec model.TransferRecord, fingerprint string) {
	symbols := handshake.ComparisonSymbols(fingerprint)
	item := m.fileInboxItem(rec, strings.Join(symbols, " "), symbols)
	if item.Status == "pending_approval" && len(symbols) != 4 {
		item.RejectOnly = true
	}
	m.storeItem(item)
}

// ForgetFile discards expired metadata. A user-saved download lives independently.
func (m *InboxManager) ForgetFile(rec model.TransferRecord) {
	id := m.fileInboxID(rec)
	m.mu.Lock()
	delete(m.items, id)
	m.mu.Unlock()
	m.publish("inbox.expired", map[string]string{"id": id, "transfer_id": rec.TransferID})
}

func (m *InboxManager) fileInboxID(rec model.TransferRecord) string {
	// A stale button must never apply to another upload that reused the same transfer ID.
	identity, _ := json.Marshal([]string{m.opts.LocalPeerID, rec.TransferID, rec.SessionID, rec.PeerID, rec.SHA256, rec.StartedAt})
	sum := sha256.Sum256(identity)
	return fmt.Sprintf("file-%x", sum[:16])
}

func (m *InboxManager) fileInboxItem(rec model.TransferRecord, sigil string, symbols []string) model.InboxItem {
	status := rec.Status
	if status == "completed" && rec.RecipientDecision == "saved" {
		status = "saved"
	}
	return model.InboxItem{
		ID: m.fileInboxID(rec), Kind: rec.Kind, Status: status, SessionID: rec.SessionID,
		Sigil: sigil, SigilSymbols: append([]string(nil), symbols...), SigilNames: handshake.ComparisonNames(symbols),
		Sender:   model.CapsuleSender{PeerID: rec.PeerID, DisplayName: rec.PeerName, Sigil: sigil},
		Transfer: &rec, SavedPath: rec.SavedPath, ReceivedAt: rec.StartedAt, DecidedAt: rec.CompletedAt,
	}
}

// Approve records explicit receiver consent to save (and optionally dispatch) a pending inbox item.
func (m *InboxManager) Approve(ctx context.Context, itemID string, opts ApproveOptions) (model.InboxItem, error) {
	action := strings.ToLower(strings.TrimSpace(opts.Action))
	if action == "" {
		action = "save"
	}
	if action != "save" && action != "dispatch" {
		return model.InboxItem{}, fmt.Errorf("invalid approve action %q (want save or dispatch)", action)
	}

	m.mu.Lock()
	ptr, ok := m.items[itemID]
	if !ok {
		m.mu.Unlock()
		return model.InboxItem{}, errors.New("inbox item not found")
	}
	if ptr.Purpose == TextExcerptKind {
		if opts.Action != "save" || opts.TargetAgent != "" {
			m.mu.Unlock()
			return model.InboxItem{}, ErrExcerptAction
		}
		item, err := m.decideExcerptLocked(ptr, "saved")
		m.mu.Unlock()
		if err == nil {
			m.publish("inbox.approved", item)
		}
		return item, err
	}
	if ptr.Kind == model.BundleKind || ptr.Bundle != nil {
		if ptr.Status != "pending_approval" {
			item := *ptr
			m.mu.Unlock()
			if item.Status == "saved" && action == "save" {
				return item, nil
			}
			return item, fmt.Errorf("inbox item already decided (status=%s)", item.Status)
		}
		item := *ptr
		m.mu.Unlock()
		return m.approveBundle(ctx, item, opts)
	}
	if ptr.RejectOnly {
		m.mu.Unlock()
		return model.InboxItem{}, ErrLegacyApproval
	}
	if ptr.Status != "pending_approval" {
		item := *ptr
		m.mu.Unlock()
		if item.Transfer != nil && item.Status == "saved" && action == "save" {
			return item, nil
		}
		return item, fmt.Errorf("inbox item already decided (status=%s)", item.Status)
	}
	item := *ptr
	fileHooks := m.opts.FileHooks
	m.mu.Unlock()

	// Consent-gated file transfer approval.
	if item.Kind != "capsule" {
		if item.Transfer == nil || fileHooks.Approve == nil {
			return model.InboxItem{}, errors.New("file transfer approval hook unavailable")
		}
		finalRec, err := fileHooks.Approve(item.Transfer.TransferID)
		if err != nil {
			return model.InboxItem{}, err
		}
		item.Transfer = &finalRec
		item.SavedPath = finalRec.SavedPath
		item.Status = "saved"
		item.DecidedAt = model.NowRFC3339()
		m.storeFileDecision(&item)
		m.publish("inbox.approved", item)
		return item, nil
	}

	if item.Capsule == nil {
		return model.InboxItem{}, errors.New("capsule payload missing")
	}

	// Write approved capsule into ~/.gazedrop/inbox/<id>.agctx.json with owner-only permissions.
	if err := os.MkdirAll(m.opts.InboxDir, 0o700); err != nil {
		return model.InboxItem{}, fmt.Errorf("create inbox dir: %w", err)
	}
	capsulePath := filepath.Join(m.opts.InboxDir, item.ID+".agctx.json")
	rawJSON, err := json.MarshalIndent(item.Capsule, "", "  ")
	if err != nil {
		return model.InboxItem{}, err
	}
	if err := os.WriteFile(capsulePath, append(rawJSON, '\n'), 0o600); err != nil {
		return model.InboxItem{}, fmt.Errorf("write capsule file: %w", err)
	}

	item.SavedPath = capsulePath
	item.DecidedAt = model.NowRFC3339()

	if action == "save" {
		item.Status = "saved"
		m.storeItem(item)
		m.publish("inbox.approved", item)
		return item, nil
	}

	// Action == "dispatch": write structured handoff prompt and invoke safe local Agent adapter.
	agent := resolveTargetAgent(opts.TargetAgent, item.Capsule.TargetAgent)
	handoffPath := filepath.Join(m.opts.InboxDir, item.ID+".handoff.md")
	handoffDoc := renderHandoffMarkdown(item, capsulePath, agent)
	if err := os.WriteFile(handoffPath, []byte(handoffDoc), 0o600); err != nil {
		return model.InboxItem{}, fmt.Errorf("write handoff file: %w", err)
	}

	var note string
	if m.opts.DispatchFn != nil {
		var err error
		note, err = m.opts.DispatchFn(ctx, agent, capsulePath, handoffPath, *item.Capsule)
		if err != nil {
			return model.InboxItem{}, fmt.Errorf("agent dispatch failed: %w", err)
		}
	} else {
		note = m.dispatchToLocalAgent(ctx, agent, capsulePath, handoffPath, *item.Capsule)
	}

	item.Status = "dispatched"
	item.DispatchedAgent = agent
	item.HandoffPath = handoffPath
	item.DispatchNote = note
	// Persist an auditable dispatch receipt alongside the approved capsule.
	receiptPath := filepath.Join(m.opts.InboxDir, item.ID+".receipt.json")
	if receiptRaw, err := json.MarshalIndent(map[string]any{
		"inbox_id":      item.ID,
		"capsule_id":    item.Capsule.ID,
		"agent":         agent,
		"saved_path":    capsulePath,
		"handoff_path":  handoffPath,
		"dispatch_note": note,
		"dispatched_at": item.DecidedAt,
	}, "", "  "); err == nil {
		_ = os.WriteFile(receiptPath, append(receiptRaw, '\n'), 0o600)
	}
	m.storeItem(item)
	m.publish("inbox.dispatched", item)
	return item, nil
}

// Reject discards a pending inbox item cleanly without writing anything to ~/.gazedrop/inbox/.
func (m *InboxManager) Reject(itemID, reason string) (model.InboxItem, error) {
	m.mu.Lock()
	ptr, ok := m.items[itemID]
	if !ok {
		m.mu.Unlock()
		return model.InboxItem{}, errors.New("inbox item not found")
	}
	if ptr.Purpose == TextExcerptKind {
		item, err := m.decideExcerptLocked(ptr, "rejected")
		m.mu.Unlock()
		if err == nil {
			m.publish("inbox.rejected", item)
		}
		return item, err
	}
	if ptr.Kind == model.BundleKind || ptr.Bundle != nil {
		item := *ptr
		m.mu.Unlock()
		return m.rejectBundle(item, reason)
	}
	if ptr.Status != "pending_approval" {
		item := *ptr
		m.mu.Unlock()
		if item.Transfer != nil && item.Status == "rejected" {
			return item, nil
		}
		return item, fmt.Errorf("inbox item already decided (status=%s)", item.Status)
	}
	item := *ptr
	if item.RejectOnly && item.Kind == "capsule" {
		if m.legacy == nil || m.legacy.archive(itemID) != nil {
			m.mu.Unlock()
			return item, errors.New("could not archive legacy inbox item; decision was not applied")
		}
		item.Status = "rejected"
		item.RejectReason = strings.TrimSpace(reason)
		item.DecidedAt = model.NowRFC3339()
		item.Capsule = nil
		*ptr = item
		m.mu.Unlock()
		m.publish("inbox.rejected", item)
		return item, nil
	}
	fileHooks := m.opts.FileHooks
	m.mu.Unlock()

	if item.Kind != "capsule" && item.Transfer != nil && fileHooks.Reject != nil {
		rejectedRec, err := fileHooks.Reject(item.Transfer.TransferID)
		if err != nil {
			return item, err
		}
		item.Transfer = &rejectedRec
	}

	item.Status = "rejected"
	item.RejectReason = strings.TrimSpace(reason)
	item.DecidedAt = model.NowRFC3339()
	// Scrub capsule payload from memory once rejected.
	item.Capsule = nil
	if item.Transfer != nil {
		m.storeFileDecision(&item)
	} else {
		m.storeItem(item)
	}
	m.publish("inbox.rejected", item)
	return item, nil
}

func (m *InboxManager) storeFileDecision(item *model.InboxItem) {
	item.Sigil, item.Sender.Sigil = "", ""
	item.SigilSymbols, item.SigilNames = nil, nil
	item.Transfer.Sigil = ""
	m.mu.Lock()
	defer m.mu.Unlock()
	// A delayed save response must not reinsert a receipt that expired meanwhile.
	if existing, ok := m.items[item.ID]; ok {
		*existing = *item
	}
}

// SendCapsule beams a redacted ContextCapsule to a peer's /api/v1/capsules/receive endpoint.
func (m *InboxManager) SendCapsule(ctx context.Context, targetURL, sessionID, sessionToken string, cap model.ContextCapsule) (model.InboxItem, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	if baseURL == "" {
		return model.InboxItem{}, errors.New("target URL is required")
	}
	if cap.Version == "" {
		cap.Version = model.CapsuleVersion
	}
	if cap.ID == "" {
		cap.ID = newCapsuleID()
	}
	if cap.Timestamp == "" {
		cap.Timestamp = model.NowRFC3339()
	}
	SanitizeCapsule(&cap)

	envelope := struct {
		SessionID string               `json:"session_id,omitempty"`
		Capsule   model.ContextCapsule `json:"capsule"`
	}{
		SessionID: sessionID,
		Capsule:   cap,
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		return model.InboxItem{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/capsules/receive", bytes.NewReader(raw))
	if err != nil {
		return model.InboxItem{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if sessionID != "" {
		req.Header.Set("X-GazeDrop-Session", sessionID)
	}
	if sessionToken != "" {
		req.Header.Set("Authorization", "Bearer "+sessionToken)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return model.InboxItem{}, fmt.Errorf("capsule beam request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return model.InboxItem{}, fmt.Errorf("peer rejected capsule (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	var remoteItem model.InboxItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128*1024)).Decode(&remoteItem); err != nil {
		return model.InboxItem{}, fmt.Errorf("decode peer capsule receipt: %w", err)
	}
	return remoteItem, nil
}

// List returns inbox items filtered by optional status ("pending_approval", "saved", etc.).
func (m *InboxManager) List(statusFilter string) []model.InboxItem {
	m.PruneTextExcerpts(time.Now())
	m.mu.RLock()
	defer m.mu.RUnlock()
	filter := strings.TrimSpace(statusFilter)
	out := make([]model.InboxItem, 0, len(m.items))
	for _, it := range m.items {
		if filter != "" && it.Status != filter {
			continue
		}
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ReceivedAt > out[j].ReceivedAt
	})
	return out
}

// Get returns an inbox item by ID.
func (m *InboxManager) Get(id string) (model.InboxItem, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	it, ok := m.items[id]
	if !ok {
		return model.InboxItem{}, false
	}
	return *it, true
}

// PendingCount returns the number of items currently awaiting receiver consent.
func (m *InboxManager) PendingCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for _, it := range m.items {
		if it.Status == "pending_approval" {
			n++
		}
	}
	return n
}

func (m *InboxManager) storeItem(item model.InboxItem) {
	m.mu.Lock()
	cp := item
	m.items[item.ID] = &cp
	m.mu.Unlock()
}

func (m *InboxManager) publish(eventType string, payload any) {
	if m.opts.Hub != nil {
		m.opts.Hub.Publish(eventType, payload)
	}
}

func resolveTargetAgent(requested, hint string) string {
	for _, candidate := range []string{requested, hint} {
		c := strings.ToLower(strings.TrimSpace(candidate))
		if c != "" && c != "auto" {
			return c
		}
	}
	// Auto-pick first installed local agent CLI.
	for _, spec := range []struct {
		name string
		bin  string
	}{
		{"claude-code", "claude"},
		{"codex", "codex"},
		{"antigravity", "agy"},
		{"persona", "persona-hub"},
		{"buffin", "buffin"},
	} {
		if _, err := exec.LookPath(spec.bin); err == nil {
			return spec.name
		}
	}
	return "claude-code"
}

func (m *InboxManager) dispatchToLocalAgent(ctx context.Context, agent, capsulePath, handoffPath string, cap model.ContextCapsule) string {
	promptRef := fmt.Sprintf("GazeDrop Context Capsule saved at %s (handoff brief: %s). Repo: %s (%s). Intent: %s",
		capsulePath, handoffPath, cap.RepoName, cap.Branch, cap.PromptIntent)

	var bin string
	var args []string
	switch agent {
	case "claude-code":
		bin = "claude"
		args = []string{"-p", promptRef}
	case "codex":
		bin = "codex"
		args = []string{"exec", promptRef}
	case "antigravity":
		bin = "agy"
		args = []string{"--prompt", promptRef}
	case "persona":
		bin = "persona-hub"
		args = []string{"handoff", capsulePath}
	case "buffin":
		bin = "buffin"
		args = []string{"handoff", capsulePath}
	default:
		return fmt.Sprintf("Handoff queued for %s at %s", agent, handoffPath)
	}

	binPath, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Sprintf("Queued handoff for %s (%s not in PATH): %s", agent, bin, handoffPath)
	}
	if !m.opts.DispatchExec {
		return fmt.Sprintf("Approved & staged for %s (%s); run `%s` with handoff %s (start daemon with --dispatch-exec to auto-launch)", agent, binPath, bin, handoffPath)
	}

	// Safe non-shell execution (discrete argv, detached with timeout guard).
	execCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(execCtx, binPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("Dispatched to %s (exit note: %v); handoff saved at %s", agent, err, handoffPath)
	}
	preview := strings.TrimSpace(string(out))
	if len(preview) > 240 {
		preview = preview[:240] + "…"
	}
	if preview == "" {
		return fmt.Sprintf("Dispatched cleanly to %s; handoff at %s", agent, handoffPath)
	}
	return fmt.Sprintf("Dispatched to %s: %s", agent, preview)
}

func renderHandoffMarkdown(item model.InboxItem, capsulePath, agent string) string {
	cap := item.Capsule
	var b strings.Builder
	b.WriteString("# GazeDrop XR — Agent Context Capsule Handoff\n\n")
	b.WriteString(fmt.Sprintf("- **Inbox ID**: `%s`\n", item.ID))
	b.WriteString(fmt.Sprintf("- **Target Agent**: `%s`\n", agent))
	b.WriteString(fmt.Sprintf("- **Sender**: %s (`%s`, `%s`)\n", cap.Sender.DisplayName, cap.Sender.PeerID, cap.Sender.DeviceKind))
	if item.Sigil != "" {
		b.WriteString(fmt.Sprintf("- **Cyber-Sigil**: `%s`\n", item.Sigil))
	}
	b.WriteString(fmt.Sprintf("- **Repository**: `%s` (branch `%s`)\n", cap.RepoName, cap.Branch))
	b.WriteString(fmt.Sprintf("- **Capsule JSON**: `%s`\n", capsulePath))
	b.WriteString(fmt.Sprintf("- **Received**: %s\n\n", item.ReceivedAt))
	b.WriteString("## Prompt Intent\n\n")
	b.WriteString(cap.PromptIntent + "\n\n")
	b.WriteString("## Summary\n\n")
	b.WriteString(cap.Summary + "\n\n")
	if len(cap.KeyFiles) > 0 {
		b.WriteString("## Key Files\n\n")
		for _, f := range cap.KeyFiles {
			b.WriteString("- `" + f + "`\n")
		}
		b.WriteString("\n")
	}
	if cap.GitDiffStat != "" {
		b.WriteString("## Git Diff Stat\n\n```text\n")
		b.WriteString(cap.GitDiffStat)
		b.WriteString("\n```\n")
	}
	return b.String()
}

func newInboxID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "inb-" + hex.EncodeToString(b)
}
