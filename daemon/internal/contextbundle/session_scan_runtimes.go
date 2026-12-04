package contextbundle

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// ErrSessionNotFound is returned when the requested runtime/session is absent
// from the local session stores.
var ErrSessionNotFound = errors.New("agent session not found in local session stores")

// ---- Claude Code -----------------------------------------------------------

type claudeScanRecord struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	SessionID string          `json:"sessionId"`
	CWD       string          `json:"cwd"`
	GitBranch string          `json:"gitBranch"`
	AITitle   string          `json:"aiTitle"`
	Message   json.RawMessage `json:"message"`
}

type claudeMessageRole struct {
	Role string `json:"role"`
}

func scanClaudeSessions(_ context.Context, root string) ([]model.SessionRef, error) {
	if strings.TrimSpace(root) == "" {
		return nil, nil
	}
	var out []model.SessionRef
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return nil // unreadable store entries must not break the listing
		}
		if d.IsDir() || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		ref, ok := scanClaudeFile(path)
		if ok {
			out = append(out, ref)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func scanClaudeFile(path string) (model.SessionRef, bool) {
	ref := model.SessionRef{Runtime: RuntimeClaude, SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), TranscriptPath: path}
	var title string
	var lastTS string
	count := 0
	_ = scanJSONL(path, func(line []byte) error {
		var rec claudeScanRecord
		if !parseJSONLine(line, &rec) {
			return nil
		}
		if rec.SessionID != "" {
			ref.SessionID = rec.SessionID
		}
		if rec.CWD != "" {
			ref.CWD = rec.CWD
		}
		if rec.GitBranch != "" {
			ref.Branch = rec.GitBranch
		}
		if rec.Type == "ai-title" && rec.AITitle != "" && title == "" {
			title = rec.AITitle
		}
		if rec.Timestamp > lastTS {
			lastTS = rec.Timestamp
		}
		if len(rec.Message) > 0 {
			var role claudeMessageRole
			if json.Unmarshal(rec.Message, &role) == nil && (role.Role == "user" || role.Role == "assistant" || role.Role == "system") {
				count++
			}
		}
		return nil
	})
	if count == 0 && title == "" {
		return model.SessionRef{}, false
	}
	ref.Title = title
	ref.MessageCount = count
	ref.LastActivityAt = lastTS
	if ref.CWD != "" {
		ref.RepoName = filepath.Base(ref.CWD)
	}
	return ref, true
}

// ---- Codex -----------------------------------------------------------------

type codexScanRecord struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	Payload   json.RawMessage `json:"payload"`
}

type codexMetaPayload struct {
	Type      string `json:"type"`
	SessionID string `json:"session_id"`
	ID        string `json:"id"`
	CWD       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
}

type codexItemPayload struct {
	Type    string              `json:"type"`
	Role    string              `json:"role"`
	Content []codexContentBlock `json:"content"`
}

type codexContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func scanCodexSessions(_ context.Context, root string) ([]model.SessionRef, error) {
	if strings.TrimSpace(root) == "" {
		return nil, nil
	}
	var out []model.SessionRef
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return nil
		}
		if d.IsDir() || !strings.HasPrefix(filepath.Base(path), "rollout-") || !strings.HasSuffix(path, ".jsonl") {
			return nil
		}
		ref, ok := scanCodexFile(path)
		if ok {
			out = append(out, ref)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func scanCodexFile(path string) (model.SessionRef, bool) {
	ref := model.SessionRef{Runtime: RuntimeCodex, SessionID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), TranscriptPath: path}
	var title string
	var lastTS string
	count := 0
	_ = scanJSONL(path, func(line []byte) error {
		var rec codexScanRecord
		if !parseJSONLine(line, &rec) {
			return nil
		}
		if rec.Timestamp > lastTS {
			lastTS = rec.Timestamp
		}
		var meta codexMetaPayload
		if json.Unmarshal(rec.Payload, &meta) == nil && (rec.Type == "session_meta" || meta.Type == "session_meta") {
			if meta.SessionID != "" {
				ref.SessionID = meta.SessionID
			} else if meta.ID != "" {
				ref.SessionID = meta.ID
			}
			if meta.CWD != "" {
				ref.CWD = meta.CWD
			}
			if meta.Timestamp > lastTS {
				lastTS = meta.Timestamp
			}
		}
		if rec.Type == "response_item" {
			var item codexItemPayload
			if json.Unmarshal(rec.Payload, &item) != nil {
				return nil
			}
			switch item.Type {
			case "message", "agent_message":
				if item.Type == "message" && item.Role == "developer" {
					return nil
				}
				count++
				if title == "" && item.Role == "user" {
					title = firstBlockText(item.Content)
				}
			}
		}
		return nil
	})
	if count == 0 {
		return model.SessionRef{}, false
	}
	if title == "" {
		title = ref.SessionID
	}
	ref.Title = truncateRunes(strings.TrimSpace(title), 80)
	ref.MessageCount = count
	ref.LastActivityAt = lastTS
	if ref.CWD != "" {
		ref.RepoName = filepath.Base(ref.CWD)
	}
	return ref, true
}

func firstBlockText(blocks []codexContentBlock) string {
	for _, b := range blocks {
		if strings.TrimSpace(b.Text) != "" {
			return b.Text
		}
	}
	return ""
}

// ---- Antigravity (best effort) ---------------------------------------------

// scanAntigravitySessions only recognizes JSONL transcripts in the Antigravity
// data roots. The shipped Electron/SQLite layout varies by version; when no
// JSONL conversation is readable we return nothing rather than guessing.
// Recognized files are normalized with the Claude/Codex shape detectors and
// relabeled as Antigravity refs so cwd/count metadata stays consistent.
func scanAntigravitySessions(_ context.Context, root string) ([]model.SessionRef, error) {
	if strings.TrimSpace(root) == "" {
		return nil, nil
	}
	if _, err := os.Stat(root); err != nil {
		return nil, nil
	}
	var out []model.SessionRef
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(strings.ToLower(path), ".jsonl") {
			return nil
		}
		if ref, ok := scanClaudeFile(path); ok {
			ref.Runtime = RuntimeAntigravity
			out = append(out, ref)
			return nil
		}
		if ref, ok := scanCodexFile(path); ok {
			ref.Runtime = RuntimeAntigravity
			out = append(out, ref)
		}
		return nil
	})
	return out, nil
}
