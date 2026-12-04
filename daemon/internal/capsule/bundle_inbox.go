package capsule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/handshake"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// BundleDirectory returns the configured Bundle store root (default
// ~/.gazedrop/bundles).
func (m *InboxManager) BundleDirectory() string {
	return m.opts.BundleDir
}

// RegisterBundle admits a received Bundle v2 into the consent gate as
// pending_approval. The extracted bundle directory already exists in the
// private staging area; nothing is moved into the final bundle store and no
// agent is started until the owner decides.
func (m *InboxManager) RegisterBundle(man *model.BundleManifest, bundleDir, sessionID, sigil string, symbols []string) model.InboxItem {
	if man == nil {
		man = &model.BundleManifest{Version: model.BundleVersion}
	}
	if man.Version == "" {
		man.Version = model.BundleVersion
	}
	if man.BundleID == "" {
		man.BundleID = newCapsuleID()
	}
	item := model.InboxItem{
		ID:           newInboxID(),
		Kind:         model.BundleKind,
		Status:       "pending_approval",
		SessionID:    sessionID,
		Sigil:        sigil,
		SigilSymbols: append([]string(nil), symbols...),
		SigilNames:   handshake.ComparisonNames(symbols),
		Sender:       man.Sender,
		Bundle:       man,
		BundlePath:   bundleDir,
		ReceivedAt:   model.NowRFC3339(),
	}
	m.storeItem(item)
	m.publish("inbox.pending_approval", item)
	if m.opts.Notifier != nil {
		m.opts.Notifier.NotifyCapsulePending(man.Sender.DisplayName, sigil, man.Source.RepoName, man.Source.Branch, man.Source.SessionTitle)
	}
	return item
}

// SendBundleTar posts a Bundle tar.gz stream to a paired peer's P2P bundle
// endpoint with the bundle id, SHA-256 and byte-count headers.
func (m *InboxManager) SendBundleTar(ctx context.Context, targetURL, sessionID, sessionToken, bundleID, sha256Hex string, tarBytes []byte) (model.InboxItem, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(targetURL), "/")
	if baseURL == "" {
		return model.InboxItem{}, errors.New("target URL is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/context-bundles", bytes.NewReader(tarBytes))
	if err != nil {
		return model.InboxItem{}, err
	}
	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("X-GazeDrop-Bundle-ID", bundleID)
	req.Header.Set("X-GazeDrop-SHA256", sha256Hex)
	req.Header.Set("X-GazeDrop-Bundle-Bytes", strconv.Itoa(len(tarBytes)))
	if sessionID != "" {
		req.Header.Set("X-GazeDrop-Session", sessionID)
	}
	if sessionToken != "" {
		req.Header.Set("Authorization", "Bearer "+sessionToken)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		return model.InboxItem{}, fmt.Errorf("bundle beam request failed: %w", err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return model.InboxItem{}, fmt.Errorf("peer rejected bundle (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var remoteItem model.InboxItem
	if err := json.Unmarshal(respBytes, &remoteItem); err != nil {
		return model.InboxItem{}, fmt.Errorf("decode peer bundle receipt: %w", err)
	}
	return remoteItem, nil
}

func (m *InboxManager) approveBundle(ctx context.Context, item model.InboxItem, opts ApproveOptions) (model.InboxItem, error) {
	action := strings.ToLower(strings.TrimSpace(opts.Action))
	if action == "" {
		action = "save"
	}
	if action != "save" && action != "dispatch" {
		return model.InboxItem{}, fmt.Errorf("invalid approve action %q (want save or dispatch)", action)
	}
	man := item.Bundle
	if man == nil {
		return model.InboxItem{}, errors.New("bundle payload missing")
	}
	srcDir := strings.TrimSpace(item.BundlePath)
	stagingRoot := filepath.Join(m.opts.BundleDir, "staging")
	if srcDir == "" || !withinPath(stagingRoot, srcDir) {
		return model.InboxItem{}, errors.New("bundle staging path is outside the bundle store")
	}
	finalDir := filepath.Join(m.opts.BundleDir, man.BundleID)
	if _, err := os.Stat(finalDir); err == nil {
		return model.InboxItem{}, errors.New("bundle destination already exists")
	}
	if err := os.MkdirAll(m.opts.BundleDir, 0o700); err != nil {
		return model.InboxItem{}, fmt.Errorf("create bundle store: %w", err)
	}
	if err := os.Rename(srcDir, finalDir); err != nil {
		return model.InboxItem{}, fmt.Errorf("finalize bundle directory: %w", err)
	}
	// Remove the now-empty staging prefixes; failures are harmless because
	// other pending bundles may still live under staging/.
	_ = os.Remove(filepath.Join(stagingRoot, model.BundleTopDir))
	_ = os.Remove(stagingRoot)

	handoffPath := filepath.Join(finalDir, "handoff.md")
	if err := os.WriteFile(handoffPath, []byte(renderBundleHandoffMarkdown(item, man, finalDir)), 0o600); err != nil {
		return model.InboxItem{}, fmt.Errorf("write bundle handoff: %w", err)
	}
	seedPath := filepath.Join(finalDir, "seed-prompt.txt")
	seedPrompt := renderBundleSeedPrompt(man, finalDir, handoffPath)
	if err := os.WriteFile(seedPath, []byte(seedPrompt), 0o600); err != nil {
		return model.InboxItem{}, fmt.Errorf("write seed prompt: %w", err)
	}

	item.BundlePath = finalDir
	item.SavedPath = finalDir
	item.HandoffPath = handoffPath
	item.DecidedAt = model.NowRFC3339()

	if action == "save" {
		item.Status = "saved"
		m.storeItem(item)
		m.publish("inbox.approved", item)
		m.writeBundleReceipt(finalDir, item, man, "saved", "", "")
		return item, nil
	}

	agent := resolveTargetAgent(opts.TargetAgent, man.TargetAgent)
	var note string
	var err error
	if m.opts.BundleDispatchFn != nil {
		note, err = m.opts.BundleDispatchFn(ctx, agent, finalDir, handoffPath, seedPath)
	} else {
		note = m.dispatchBundleToLocalAgent(ctx, agent, finalDir, handoffPath, seedPath)
	}
	if err != nil {
		return model.InboxItem{}, fmt.Errorf("agent dispatch failed: %w", err)
	}
	item.Status = "dispatched"
	item.DispatchedAgent = agent
	item.DispatchNote = note
	m.storeItem(item)
	m.publish("inbox.dispatched", item)
	m.writeBundleReceipt(finalDir, item, man, "dispatch", agent, note)
	return item, nil
}

func (m *InboxManager) rejectBundle(item model.InboxItem, reason string) (model.InboxItem, error) {
	dir := strings.TrimSpace(item.BundlePath)
	item.Status = "rejected"
	item.RejectReason = strings.TrimSpace(reason)
	item.DecidedAt = model.NowRFC3339()
	item.Bundle = nil
	item.BundlePath = ""
	item.SavedPath = ""
	m.storeItem(item)
	m.publish("inbox.rejected", item)
	if dir != "" && withinPath(m.opts.BundleDir, dir) {
		_ = os.RemoveAll(dir)
	}
	return item, nil
}

// PruneBundles removes pending Bundle items older than the 24h decision
// retention and deletes their private staging directories.
func (m *InboxManager) PruneBundles(now time.Time) {
	var removedIDs []string
	var removedDirs []string
	m.mu.Lock()
	for id, ptr := range m.items {
		if ptr.Kind != model.BundleKind || ptr.Status != "pending_approval" || ptr.Bundle == nil {
			continue
		}
		received, err := time.Parse(time.RFC3339, ptr.ReceivedAt)
		if err != nil || now.Sub(received) < model.BundlePendingTTL {
			continue
		}
		if ptr.BundlePath != "" {
			removedDirs = append(removedDirs, ptr.BundlePath)
		}
		delete(m.items, id)
		removedIDs = append(removedIDs, id)
	}
	m.mu.Unlock()
	for _, id := range removedIDs {
		m.publish("inbox.expired", map[string]string{"id": id})
	}
	for _, dir := range removedDirs {
		if withinPath(m.opts.BundleDir, dir) {
			_ = os.RemoveAll(dir)
		}
	}
}

func (m *InboxManager) writeBundleReceipt(bundleDir string, item model.InboxItem, man *model.BundleManifest, decision, agent, note string) {
	receipt := map[string]any{
		"inbox_id":      item.ID,
		"bundle_id":     man.BundleID,
		"capsule_id":    man.ID,
		"kind":          model.BundleKind,
		"decision":      decision,
		"agent":         agent,
		"bundle_path":   bundleDir,
		"handoff_path":  item.HandoffPath,
		"dispatch_note": note,
		"decided_at":    item.DecidedAt,
	}
	raw, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(bundleDir, "receipt.json"), append(raw, '\n'), 0o600)
}

// dispatchBundleToLocalAgent mirrors the v1 safe staging/execution semantics:
// discrete argv (no shell), default staged-only behavior and a 20s timeout for
// the optional auto-exec path. The seed prompt carries the normalized session
// window and workspace mapping hints.
func (m *InboxManager) dispatchBundleToLocalAgent(ctx context.Context, agent, bundleDir, handoffPath, seedPath string) string {
	seedBytes, _ := os.ReadFile(seedPath)
	seedPrompt := strings.TrimSpace(string(seedBytes))
	if seedPrompt == "" {
		seedPrompt = fmt.Sprintf("Read %s and continue the handed-off GazeDrop Bundle.", handoffPath)
	}

	var bin string
	var args []string
	switch agent {
	case "claude-code":
		bin = "claude"
		args = []string{"-p", seedPrompt}
	case "codex":
		bin = "codex"
		args = []string{"exec", seedPrompt}
	case "antigravity":
		bin = "agy"
		args = []string{"--prompt", seedPrompt}
	case "persona":
		bin = "persona-hub"
		args = []string{"handoff", bundleDir}
	case "buffin":
		bin = "buffin"
		args = []string{"handoff", bundleDir}
	default:
		return fmt.Sprintf("Handoff queued for %s at %s", agent, handoffPath)
	}

	binPath, err := exec.LookPath(bin)
	if err != nil {
		return fmt.Sprintf("Queued bundle handoff for %s (%s not in PATH): %s", agent, bin, handoffPath)
	}
	if !m.opts.DispatchExec {
		return fmt.Sprintf("Approved & staged bundle for %s (%s); seed prompt at %s (start daemon with --dispatch-exec to auto-launch)", agent, binPath, seedPath)
	}

	execCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(execCtx, binPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("Dispatched bundle to %s (exit note: %v); handoff saved at %s", agent, err, handoffPath)
	}
	preview := strings.TrimSpace(string(out))
	if len(preview) > 240 {
		preview = preview[:240] + "…"
	}
	if preview == "" {
		return fmt.Sprintf("Dispatched bundle cleanly to %s; handoff at %s", agent, handoffPath)
	}
	return fmt.Sprintf("Dispatched bundle to %s: %s", agent, preview)
}

func renderBundleSeedPrompt(man *model.BundleManifest, bundleDir, handoffPath string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("You are resuming a handed-off agent session from GazeDrop Bundle %s (runtime %s, native session %s).\n",
		man.BundleID, man.Source.Runtime, man.Source.SessionID))
	b.WriteString(fmt.Sprintf("Read %s first, then %s/session/messages.jsonl (last %d normalized messages) and %s/workspace/git.diff.\n",
		handoffPath, bundleDir, man.Selection.MessageCount, bundleDir))
	if man.Source.WorkspaceRoot != "" {
		b.WriteString(fmt.Sprintf("Original workspace: %s @ %s (%s). ", man.Source.WorkspaceRoot, man.Source.Branch, man.Source.HeadCommit))
		b.WriteString("If this machine has a checkout of the same repository, work in that local checkout; otherwise ask the owner for the local checkout path before editing.\n")
	}
	b.WriteString(fmt.Sprintf("Continue this intent: %s\n", man.PromptIntent))
	b.WriteString("Do not re-ask what the bundle already answers; restate your plan in 3 bullets then proceed.\n")
	return b.String()
}

func renderBundleHandoffMarkdown(item model.InboxItem, man *model.BundleManifest, bundleDir string) string {
	var b strings.Builder
	b.WriteString("# GazeDrop XR — Agent Context Bundle Handoff (v2)\n\n")
	b.WriteString(fmt.Sprintf("- **Inbox ID**: `%s`\n", item.ID))
	b.WriteString(fmt.Sprintf("- **Bundle ID**: `%s`\n", man.BundleID))
	b.WriteString(fmt.Sprintf("- **Target Agent**: `%s`\n", resolveTargetAgent("", man.TargetAgent)))
	b.WriteString(fmt.Sprintf("- **Sender**: %s (`%s`, `%s`)\n", man.Sender.DisplayName, man.Sender.PeerID, man.Sender.DeviceKind))
	if item.Sigil != "" {
		b.WriteString(fmt.Sprintf("- **Cyber-Sigil**: `%s`\n", item.Sigil))
	}
	b.WriteString(fmt.Sprintf("- **Runtime**: %s (`%s`)\n", man.Source.Runtime, man.Source.SessionID))
	b.WriteString(fmt.Sprintf("- **Session title**: %s\n", man.Source.SessionTitle))
	b.WriteString(fmt.Sprintf("- **Repository**: %s (branch `%s`%s, dirty=%v)\n",
		man.Source.RepoName, man.Source.Branch, headShort(man.Source.HeadCommit), man.Source.Dirty))
	if man.Source.RepoRemote != "" {
		b.WriteString(fmt.Sprintf("- **Remote**: `%s`\n", man.Source.RepoRemote))
	}
	b.WriteString(fmt.Sprintf("- **Bundle directory**: `%s`\n", bundleDir))
	b.WriteString(fmt.Sprintf("- **Received**: %s\n\n", item.ReceivedAt))

	b.WriteString("## Contents\n\n")
	b.WriteString("- `agctx.json` — bundle manifest and selection/redaction metadata\n")
	b.WriteString("- `session/messages.jsonl` — normalized recent messages (user/assistant/tool/system)\n")
	b.WriteString("- `session/summary.md` — session title, compaction summary and conversation digest\n")
	b.WriteString("- `workspace/git-status.txt` — branch, head, remote and porcelain status\n")
	if man.Selection.IncludeDiff {
		b.WriteString("- `workspace/git.diff` — unstaged and staged diff (budget-truncated, redacted)\n")
	}
	b.WriteString("- `workspace/open-files.json` — touched/changed files with kinds and mtimes\n")
	if man.Selection.IncludeFileExcerpts {
		b.WriteString("- `files/` — redacted short excerpts of key files\n")
	}
	b.WriteString(fmt.Sprintf("- `redaction-report.json` — %d secret hits, %d PII hits, %d filtered files (receiver pass appended=%v)\n\n",
		man.Redaction.SecretHits, man.Redaction.PIIHits, man.Redaction.FilteredFiles, man.Redaction.ReceiverAppended))

	b.WriteString("## Prompt Intent\n\n")
	b.WriteString(man.PromptIntent + "\n\n")
	b.WriteString("## Summary\n\n")
	b.WriteString(man.Summary + "\n\n")

	if len(man.Selection.OpenFiles) > 0 {
		b.WriteString("## Open / Changed Files\n\n")
		for _, f := range man.Selection.OpenFiles {
			b.WriteString("- `" + f.Path + "`")
			if f.Kind != "" {
				b.WriteString(" (" + f.Kind + ")")
			}
			if f.ModifiedAt != "" {
				b.WriteString(" — " + f.ModifiedAt)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	b.WriteString("## Resume\n\n")
	b.WriteString("The seeded continuation prompt is written to `seed-prompt.txt`. ")
	b.WriteString("With dispatch enabled the daemon launches the selected local Agent with that prompt; ")
	b.WriteString("otherwise copy the prompt into the Agent running in the matching local checkout.\n")
	return b.String()
}

func headShort(head string) string {
	if head == "" {
		return ""
	}
	if len(head) > 12 {
		return " @ `" + head[:12] + "`"
	}
	return " @ `" + head + "`"
}

func withinPath(base, target string) bool {
	baseAbs, err1 := filepath.Abs(base)
	targetAbs, err2 := filepath.Abs(target)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(baseAbs), filepath.Clean(targetAbs))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
