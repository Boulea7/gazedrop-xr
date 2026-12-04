// Package contextbundle implements Agent Context Bundle v2: scanning local
// Claude Code / Codex (best-effort Antigravity) session transcripts,
// normalizing recent messages, assembling the redacted tar.gz Bundle and
// safely unpacking received Bundles.
//
// The package is runtime-neutral and read-only against user session stores;
// it never calls a model API to summarize. All outgoing text passes the
// capsule L1 secret rules plus the L3 session PII rules.
package contextbundle

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const (
	RuntimeClaude      = "claude-code"
	RuntimeCodex       = "codex"
	RuntimeAntigravity = "antigravity"
)

// Roots overrides the native session store locations. Tests inject temp dirs;
// the zero value uses the current user's real home directories.
type Roots struct {
	ClaudeDir       string   // ~/.claude/projects
	CodexDir        string   // ~/.codex/sessions
	AntigravityDirs []string // ~/.gemini/antigravity and ~/Library/Application Support/Antigravity
}

// DefaultRoots returns the machine-native session store roots.
func DefaultRoots() Roots {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		home = "."
	}
	return Roots{
		ClaudeDir: filepath.Join(home, ".claude", "projects"),
		CodexDir:  filepath.Join(home, ".codex", "sessions"),
		AntigravityDirs: []string{
			filepath.Join(home, ".gemini", "antigravity"),
			filepath.Join(home, "Library", "Application Support", "Antigravity"),
		},
	}
}

// Scanner lists local agent sessions without reading message bodies into the
// result set (only titles, workspace metadata and counts).
type Scanner struct {
	roots Roots
}

// NewScanner creates a Scanner. An empty Roots falls back to DefaultRoots.
func NewScanner(roots Roots) *Scanner {
	if strings.TrimSpace(roots.ClaudeDir) == "" && strings.TrimSpace(roots.CodexDir) == "" && len(roots.AntigravityDirs) == 0 {
		roots = DefaultRoots()
	}
	return &Scanner{roots: roots}
}

// ParseSessionRef parses the "runtime:session-id" selector used by the CLI
// and MCP. Session ids are UUIDs/rollout ids and never contain a colon.
func ParseSessionRef(ref string) (runtime, sessionID string, ok bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", "", false
	}
	rt, id, found := strings.Cut(ref, ":")
	rt = strings.ToLower(strings.TrimSpace(rt))
	id = strings.TrimSpace(id)
	if !found || id == "" {
		return "", "", false
	}
	switch rt {
	case "claude", "claude-code", "claudecode":
		return RuntimeClaude, id, true
	case "codex":
		return RuntimeCodex, id, true
	case "antigravity", "agy", "gemini":
		return RuntimeAntigravity, id, true
	default:
		return "", "", false
	}
}

// Scan lists sessions from all configured runtimes, newest activity first.
// cwdFilter, when non-empty, keeps only sessions whose workspace is the same
// directory or below it.
func (s *Scanner) Scan(ctx context.Context, cwdFilter string) ([]model.SessionRef, error) {
	var refs []model.SessionRef

	claudeRefs, err := scanClaudeSessions(ctx, s.roots.ClaudeDir)
	if err != nil {
		return nil, err
	}
	refs = append(refs, claudeRefs...)

	codexRefs, err := scanCodexSessions(ctx, s.roots.CodexDir)
	if err != nil {
		return nil, err
	}
	refs = append(refs, codexRefs...)

	for _, root := range s.roots.AntigravityDirs {
		agRefs, err := scanAntigravitySessions(ctx, root)
		if err != nil {
			return nil, err
		}
		refs = append(refs, agRefs...)
	}

	filter := strings.TrimSpace(cwdFilter)
	if filter != "" {
		filterAbs, err := filepath.Abs(filter)
		if err == nil {
			filter = filepath.Clean(filterAbs)
		}
		kept := refs[:0]
		for _, ref := range refs {
			if cwdMatches(ref.CWD, filter) {
				kept = append(kept, ref)
			}
		}
		refs = kept
	}

	sort.SliceStable(refs, func(i, j int) bool {
		return activityTime(refs[i].LastActivityAt).After(activityTime(refs[j].LastActivityAt))
	})
	return refs, nil
}

// Find returns the session ref for a runtime + native session id.
func (s *Scanner) Find(ctx context.Context, runtime, sessionID string) (model.SessionRef, error) {
	refs, err := s.Scan(ctx, "")
	if err != nil {
		return model.SessionRef{}, err
	}
	for _, ref := range refs {
		if ref.Runtime == runtime && ref.SessionID == sessionID {
			return ref, nil
		}
	}
	return model.SessionRef{}, ErrSessionNotFound
}

func cwdMatches(sessionCWD, filter string) bool {
	sessionCWD = strings.TrimSpace(sessionCWD)
	if sessionCWD == "" {
		return false
	}
	sc, err := filepath.Abs(sessionCWD)
	if err != nil {
		sc = filepath.Clean(sessionCWD)
	}
	fc, err := filepath.Abs(filter)
	if err != nil {
		fc = filepath.Clean(filter)
	}
	rel, err := filepath.Rel(fc, filepath.Clean(sc))
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func activityTime(ts string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000Z"} {
		if t, err := time.Parse(layout, strings.TrimSpace(ts)); err == nil {
			return t
		}
	}
	return time.Time{}
}

// scanJSONL streams a JSONL file line by line with an enlarged buffer.
func scanJSONL(path string, fn func(line []byte) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 16<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		if err := fn(append([]byte(nil), line...)); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func parseJSONLine(line []byte, dst any) bool {
	return json.Unmarshal(line, dst) == nil
}
