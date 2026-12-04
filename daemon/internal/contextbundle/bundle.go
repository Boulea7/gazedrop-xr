package contextbundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// ErrBundleTooLarge is returned when assembled members exceed the bundle budget.
var ErrBundleTooLarge = errors.New("context bundle exceeds the configured byte budget")

// PackOptions controls PackBundle.
type PackOptions struct {
	Ref                 model.SessionRef
	MessageLimit        int
	IncludeDiff         bool
	IncludeFileExcerpts bool
	Sender              model.CapsuleSender
	Summary             string
	PromptIntent        string
	TargetAgent         string
	MaxBundleBytes      int64
	Now                 func() time.Time
}

// Bundle is the assembled v2 container: the manifest plus tar-relative members
// (paths relative to the bundle root, e.g. "agctx.json").
type Bundle struct {
	Manifest  model.BundleManifest
	Members   map[string][]byte
	TarPrefix string // gazedrop-context/<bundle_id>
}

func newBundleID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// PackBundle extracts the selected session and assembles the redacted Bundle
// members in memory. The caller streams or stores the result via WriteTarGz.
func PackBundle(ctx context.Context, opts PackOptions) (*Bundle, error) {
	if strings.TrimSpace(opts.Ref.TranscriptPath) == "" {
		return nil, errors.New("session reference is missing transcript path")
	}
	if _, err := os.Stat(opts.Ref.TranscriptPath); err != nil {
		return nil, fmt.Errorf("read session transcript: %w", err)
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	maxBundle := opts.MaxBundleBytes
	if maxBundle <= 0 {
		maxBundle = model.BundleMaxWireBytes
	}
	includeDiff := opts.IncludeDiff
	includeExcerpts := opts.IncludeFileExcerpts

	messages, compacted, err := ExtractSession(ctx, opts.Ref, opts.MessageLimit)
	if err != nil {
		return nil, err
	}

	ws := inspectGitWorkspace(ctx, opts.Ref.CWD, includeDiff)

	openFiles := buildOpenFiles(ws, messages)
	acc := newRedactionAccumulator()
	acc.report.FilteredFiles = countSensitiveCandidates(ws, messages)
	ScrubMessages(messages, acc)

	title := strings.TrimSpace(opts.Ref.Title)
	if title == "" {
		title = truncateRunes(strings.TrimSpace(firstMessageText(messages)), 80)
	}
	title = acc.scrubSession(title)

	summary := strings.TrimSpace(opts.Summary)
	if summary == "" {
		summary = defaultSummary(opts.Ref, title, len(messages), ws)
	}
	summary = acc.scrubSession(summary)

	intent := strings.TrimSpace(opts.PromptIntent)
	if intent == "" {
		intent = defaultIntent(opts.Ref, ws)
	}
	intent = acc.scrubSession(intent)

	remote := capsule.StripRemoteCredentials(ws.Remote)
	if remote != ws.Remote {
		acc.noteCredentialStrip()
	}
	remote = acc.scrubWorkspace(remote)

	bundleID := newBundleID("agb-")
	capsuleID := newBundleID("cap-")
	createdAt := now().UTC().Format(time.RFC3339)

	manifest := model.BundleManifest{
		Version:   model.BundleVersion,
		BundleID:  bundleID,
		ID:        capsuleID,
		CreatedAt: createdAt,
		Sender:    opts.Sender,
		Source: model.BundleSource{
			Runtime:        opts.Ref.Runtime,
			SessionID:      opts.Ref.SessionID,
			SessionTitle:   title,
			WorkspaceRoot:  ws.Root,
			RepoName:       firstNonEmpty(ws.RepoName(), opts.Ref.RepoName, filepath.Base(ws.Root)),
			RepoRemote:     remote,
			Branch:         firstNonEmpty(ws.Branch, opts.Ref.Branch),
			HeadCommit:     ws.HeadCommit,
			Dirty:          ws.Dirty,
			LastActivityAt: opts.Ref.LastActivityAt,
		},
		Selection: model.BundleSelection{
			MessageLimit:        effectiveMessageLimit(opts.MessageLimit),
			MessageCount:        len(messages),
			OpenFiles:           openFiles,
			IncludeDiff:         includeDiff,
			IncludeFileExcerpts: includeExcerpts,
			Budgets: model.BundleBudgets{
				MaxMessageBytes: model.BundleMaxMessageBytes,
				MaxMessages:     model.BundleMaxMessages,
				MaxBundleBytes:  maxBundle,
			},
		},
		Summary:      summary,
		PromptIntent: intent,
		TargetAgent:  strings.TrimSpace(opts.TargetAgent),
		Capabilities: bundleCapabilities(includeDiff, includeExcerpts, len(openFiles) > 0),
	}

	members := make(map[string][]byte)

	// session/messages.jsonl
	var msgBuf bytes.Buffer
	enc := json.NewEncoder(&msgBuf)
	enc.SetEscapeHTML(false)
	for i := range messages {
		if err := enc.Encode(messages[i]); err != nil {
			return nil, err
		}
	}
	members["session/messages.jsonl"] = msgBuf.Bytes()

	// workspace/git-status.txt
	members["workspace/git-status.txt"] = []byte(acc.scrubWorkspace(ws.StatusText))

	// workspace/git.diff
	if includeDiff && ws.Diff != "" {
		members["workspace/git.diff"] = []byte(acc.scrubWorkspace(ws.Diff))
	}

	// workspace/open-files.json
	openJSON, err := json.MarshalIndent(openFiles, "", "  ")
	if err != nil {
		return nil, err
	}
	members["workspace/open-files.json"] = []byte(acc.scrubWorkspace(string(openJSON)))

	// files/<rel> short excerpts / small file contents (L1 only).
	if includeExcerpts {
		for _, of := range openFiles {
			rel := of.Path
			if capsule.IsSensitiveFilename(rel) {
				acc.addFilteredFile()
				continue
			}
			full := filepath.Join(ws.Root, filepath.FromSlash(rel))
			relCheck, err := filepath.Rel(ws.Root, full)
			if err != nil || strings.HasPrefix(relCheck, "..") {
				acc.addFilteredFile()
				continue
			}
			raw, err := readBundleFileExcerpt(full, model.BundleFileExcerptBytes)
			if err != nil || raw == "" {
				continue
			}
			members["files/"+rel] = []byte(acc.scrubWorkspace(raw))
		}
	}

	// Finalize the report only after every member has been scrubbed.
	finalReport := acc.finalize()
	manifest.Redaction = finalReport

	// session/summary.md (counts the compacted summary scrub too).
	compactedClean := acc.scrubSession(compacted)
	members["session/summary.md"] = []byte(renderSummaryMarkdown(manifest, messages, compactedClean))

	reportJSON, err := json.MarshalIndent(finalReport, "", "  ")
	if err != nil {
		return nil, err
	}
	members["redaction-report.json"] = append(reportJSON, '\n')

	manifestJSON, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, err
	}
	members["agctx.json"] = append(manifestJSON, '\n')

	// Budget check over member payloads (tar overhead is bounded by headers).
	var total int64
	for _, b := range members {
		total += int64(len(b))
	}
	if total > maxBundle {
		return nil, fmt.Errorf("%w: %d bytes > %d", ErrBundleTooLarge, total, maxBundle)
	}

	return &Bundle{
		Manifest:  manifest,
		Members:   members,
		TarPrefix: filepath.ToSlash(filepath.Join(model.BundleTopDir, bundleID)),
	}, nil
}

// RepoName returns the workspace root basename.
func (ws *gitWorkspace) RepoName() string {
	if ws == nil || ws.Root == "" {
		return ""
	}
	return filepath.Base(ws.Root)
}

func effectiveMessageLimit(requested int) int {
	if requested <= 0 {
		return model.BundleDefaultMessages
	}
	if requested > model.BundleMaxMessages {
		return model.BundleMaxMessages
	}
	return requested
}

func bundleCapabilities(includeDiff, includeExcerpts, hasOpenFiles bool) []string {
	caps := []string{"messages"}
	if includeDiff {
		caps = append(caps, "diff")
	}
	if hasOpenFiles {
		caps = append(caps, "open_files")
	}
	if includeExcerpts {
		caps = append(caps, "excerpts")
	}
	return caps
}

func defaultSummary(ref model.SessionRef, title string, count int, ws *gitWorkspace) string {
	repo := firstNonEmpty(ws.RepoName(), ref.RepoName)
	branch := firstNonEmpty(ws.Branch, ref.Branch)
	if title != "" {
		return fmt.Sprintf("%s session %s — %s (%s@%s), %d recent normalized messages",
			ref.Runtime, shortID(ref.SessionID), title, repo, branch, count)
	}
	return fmt.Sprintf("%s session %s in %s (%s): %d recent normalized messages",
		ref.Runtime, shortID(ref.SessionID), repo, branch, count)
}

func defaultIntent(ref model.SessionRef, ws *gitWorkspace) string {
	repo := firstNonEmpty(ws.RepoName(), ref.RepoName)
	branch := firstNonEmpty(ws.Branch, ref.Branch)
	return fmt.Sprintf("Resume the handed-off %s session in %s (%s). Read handoff.md, session/messages.jsonl and workspace/git.diff first; continue the task without re-asking what the bundle already answers.",
		ref.Runtime, repo, branch)
}

func shortID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:8]
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func readBundleFileExcerpt(path string, maxBytes int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if n == 0 && err != nil {
		return "", err
	}
	chunk := buf[:n]
	if !utf8.Valid(chunk) || bytes.ContainsRune(chunk, 0) {
		return "", nil
	}
	return string(chunk), nil
}

// countSensitiveCandidates counts git-changed and tool-touched paths that the
// sensitive-filename filter removes from the Bundle (reported to the owner).
func countSensitiveCandidates(ws *gitWorkspace, messages []model.BundleMessage) int {
	count := 0
	seen := make(map[string]struct{})
	consider := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		key := strings.ToLower(p)
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		if capsule.IsSensitiveFilename(p) {
			count++
		}
	}
	if ws != nil {
		for _, p := range ws.ChangedFiles {
			consider(p)
		}
	}
	for _, m := range messages {
		for _, tc := range m.ToolCalls {
			for _, p := range toolCallFilePaths(tc.Name, tc.ArgsRedacted) {
				consider(p)
			}
		}
	}
	return count
}

// buildOpenFiles merges git-changed paths with files touched by tool calls in
// the selected message window, filters sensitive names and keeps the most
// recently modified ≤ model.BundleMaxOpenFiles entries.
func buildOpenFiles(ws *gitWorkspace, messages []model.BundleMessage) []model.OpenFile {
	type candidate struct {
		rel    string
		fromTx bool
	}
	merged := make(map[string]struct{})
	var candidates []candidate
	add := func(rel string) {
		rel = strings.TrimSpace(rel)
		if rel == "" || capsule.IsSensitiveFilename(rel) {
			return
		}
		if _, ok := merged[rel]; ok {
			return
		}
		merged[rel] = struct{}{}
		candidates = append(candidates, candidate{rel: rel})
	}

	if ws != nil {
		for _, p := range ws.ChangedFiles {
			if rel, ok := relToRoot(ws.Root, p); ok {
				add(rel)
			}
		}
	}
	for _, m := range messages {
		for _, tc := range m.ToolCalls {
			for _, p := range toolCallFilePaths(tc.Name, tc.ArgsRedacted) {
				if ws != nil {
					if rel, ok := relToRoot(ws.Root, p); ok {
						add(rel)
						continue
					}
				}
				// Already a repo-relative path.
				clean := filepath.ToSlash(filepath.Clean(p))
				if clean != "." && !strings.HasPrefix(clean, "../") && !filepath.IsAbs(clean) {
					add(clean)
				}
			}
		}
	}

	open := make([]model.OpenFile, 0, len(candidates))
	for _, c := range candidates {
		of := model.OpenFile{Path: c.rel, Kind: strings.TrimPrefix(filepath.Ext(c.rel), ".")}
		if ws != nil && ws.Root != "" {
			if info, err := os.Stat(filepath.Join(ws.Root, filepath.FromSlash(c.rel))); err == nil {
				of.ModifiedAt = info.ModTime().UTC().Format(time.RFC3339)
			}
		}
		open = append(open, of)
	}
	sort.SliceStable(open, func(i, j int) bool {
		if open[i].ModifiedAt != open[j].ModifiedAt {
			return open[i].ModifiedAt > open[j].ModifiedAt
		}
		return open[i].Path < open[j].Path
	})
	if len(open) > model.BundleMaxOpenFiles {
		open = open[:model.BundleMaxOpenFiles]
	}
	if open == nil {
		open = []model.OpenFile{}
	}
	return open
}

// toolCallFilePaths extracts file paths from known file-editing tool inputs.
// Args at this stage are still raw normalized JSON (scrubbing happens after
// open-file collection).
func toolCallFilePaths(name, argsJSON string) []string {
	lower := strings.ToLower(name)
	fileTool := strings.Contains(lower, "read") || strings.Contains(lower, "edit") ||
		strings.Contains(lower, "write") || strings.Contains(lower, "multi") ||
		strings.Contains(lower, "notebook") || strings.Contains(lower, "file")
	if !fileTool || strings.TrimSpace(argsJSON) == "" {
		return nil
	}
	var args map[string]any
	if json.Unmarshal([]byte(argsJSON), &args) != nil {
		return nil
	}
	var paths []string
	for _, key := range []string{"file_path", "filePath", "path", "notebook_path", "filename"} {
		if v, ok := args[key].(string); ok && strings.TrimSpace(v) != "" {
			paths = append(paths, v)
		}
	}
	return paths
}

func renderSummaryMarkdown(man model.BundleManifest, messages []model.BundleMessage, compacted string) string {
	var b strings.Builder
	b.WriteString("# Agent Context Bundle — Session Summary\n\n")
	b.WriteString(fmt.Sprintf("- **Bundle**: `%s`\n", man.BundleID))
	b.WriteString(fmt.Sprintf("- **Runtime**: %s (`%s`)\n", man.Source.Runtime, man.Source.SessionID))
	b.WriteString(fmt.Sprintf("- **Title**: %s\n", man.Source.SessionTitle))
	b.WriteString(fmt.Sprintf("- **Repository**: %s (branch `%s`%s)\n", man.Source.RepoName, man.Source.Branch, headSuffix(man.Source.HeadCommit)))
	b.WriteString(fmt.Sprintf("- **Messages in window**: %d (limit %d)\n", man.Selection.MessageCount, man.Selection.MessageLimit))
	b.WriteString(fmt.Sprintf("- **Last activity**: %s\n", firstNonEmpty(man.Source.LastActivityAt, "unknown")))
	if man.Redaction.SecretHits+man.Redaction.PIIHits > 0 {
		b.WriteString(fmt.Sprintf("- **Redaction**: %d secret hits, %d PII hits, %d filtered files\n",
			man.Redaction.SecretHits, man.Redaction.PIIHits, man.Redaction.FilteredFiles))
	}
	b.WriteString("\n## Prompt Intent\n\n")
	b.WriteString(man.PromptIntent + "\n\n")
	if strings.TrimSpace(compacted) != "" {
		b.WriteString("## Runtime Compaction Summary\n\n")
		b.WriteString(truncateRunes(compacted, 4096) + "\n\n")
	}
	b.WriteString("## Recent Conversation (normalized)\n\n")
	for _, m := range messages {
		b.WriteString(fmt.Sprintf("### #%d %s%s\n", m.Seq, m.Role, tsSuffix(m.TS)))
		if strings.TrimSpace(m.Text) != "" {
			b.WriteString(m.Text + "\n\n")
		}
		for _, tc := range m.ToolCalls {
			b.WriteString(fmt.Sprintf("- tool `%s` args: `%s`\n", tc.Name, oneLine(tc.ArgsRedacted)))
			if strings.TrimSpace(tc.ResultExcerpt) != "" {
				b.WriteString("  result: " + oneLine(truncateRunes(tc.ResultExcerpt, 512)) + "\n")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

func headSuffix(head string) string {
	if head == "" {
		return ""
	}
	if len(head) > 12 {
		return " @ `" + head[:12] + "`"
	}
	return " @ `" + head + "`"
}

func tsSuffix(ts string) string {
	if ts == "" {
		return ""
	}
	return " (" + ts + ")"
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// WriteTarGz writes the Bundle as a gzip-compressed tar stream.
func (b *Bundle) WriteTarGz(w io.Writer) error {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	now := time.Now()
	names := make([]string, 0, len(b.Members))
	for name := range b.Members {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		payload := b.Members[name]
		hdr := &tar.Header{
			Name:     b.TarPrefix + "/" + name,
			Mode:     0o600,
			Size:     int64(len(payload)),
			ModTime:  now,
			Typeflag: tar.TypeReg,
			Format:   tar.FormatPAX,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if _, err := tw.Write(payload); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

// TarBytes renders the full tar.gz in memory (Bundles are budgeted at 8 MiB).
func (b *Bundle) TarBytes() ([]byte, error) {
	var buf bytes.Buffer
	if err := b.WriteTarGz(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// SetSenderSigil stamps the paired Cyber-Sigil onto the manifest and rewrites
// the agctx.json member so the archived manifest matches the transport session.
func (b *Bundle) SetSenderSigil(sigil string) {
	b.Manifest.Sender.Sigil = strings.TrimSpace(sigil)
	raw, err := json.MarshalIndent(b.Manifest, "", "  ")
	if err != nil {
		return
	}
	b.Members["agctx.json"] = append(raw, '\n')
}
