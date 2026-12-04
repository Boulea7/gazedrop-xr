package contextbundle

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestScannerListsClaudeCodexAndAntigravity(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "work", "demo-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	claudeRoot := filepath.Join(root, "home", ".claude", "projects")
	codexRoot := filepath.Join(root, "home", ".codex", "sessions")
	agRoot := filepath.Join(root, "home", ".gemini", "antigravity")

	claudeSID := "11111111-1111-4111-8111-111111111111"
	codexSID := "22222222-2222-4222-8222-222222222222"
	syntheticClaudeTranscript(t, claudeRoot, claudeSID, repo)
	syntheticCodexTranscript(t, codexRoot, codexSID, repo)
	writeFile(t, filepath.Join(agRoot, "sessions", "agy-chat.jsonl"),
		`{"type":"ai-title","aiTitle":"AGY best effort","sessionId":"agy-1"}`+"\n"+
			`{"type":"user","timestamp":"2026-12-04T02:00:00Z","sessionId":"agy-1","cwd":"`+repo+`","uuid":"a1","message":{"role":"user","content":[{"type":"text","text":"Antigravity hello"}]}}`+"\n")

	scanner := NewScanner(Roots{
		ClaudeDir:       claudeRoot,
		CodexDir:        codexRoot,
		AntigravityDirs: []string{agRoot},
	})
	refs, err := scanner.Scan(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	byRuntime := map[string]model.SessionRef{}
	for _, ref := range refs {
		byRuntime[ref.Runtime] = ref
	}
	if len(byRuntime) != 3 {
		t.Fatalf("expected 3 runtime refs, got %d: %+v", len(byRuntime), refs)
	}
	cl := byRuntime[RuntimeClaude]
	if cl.SessionID != claudeSID || cl.Title != "Fixture Bundle Session" || cl.Branch != "feat/bundle-v2" ||
		cl.RepoName != "demo-repo" || cl.MessageCount != 4 || cl.TranscriptPath == "" {
		t.Fatalf("unexpected claude ref: %+v", cl)
	}
	cx := byRuntime[RuntimeCodex]
	if cx.SessionID != codexSID || cx.RepoName != "demo-repo" || cx.MessageCount != 2 {
		t.Fatalf("unexpected codex ref: %+v", cx)
	}
	ag := byRuntime[RuntimeAntigravity]
	if ag.SessionID != "agy-1" || ag.MessageCount != 1 || ag.Title != "AGY best effort" || ag.CWD != repo {
		t.Fatalf("unexpected antigravity ref: %+v", ag)
	}

	// Find by runtime + id.
	found, err := scanner.Find(context.Background(), RuntimeCodex, codexSID)
	if err != nil || found.Runtime != RuntimeCodex {
		t.Fatalf("Find failed: %+v %v", found, err)
	}
	if _, err := scanner.Find(context.Background(), RuntimeClaude, "does-not-exist"); err == nil {
		t.Fatal("expected ErrSessionNotFound")
	}

	// cwd filter keeps the shared repo session and excludes an unrelated one.
	otherRepo := filepath.Join(root, "work", "other-repo")
	syntheticClaudeTranscript(t, claudeRoot, "33333333-3333-4333-8333-333333333333", otherRepo)
	filtered, err := scanner.Scan(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range filtered {
		if !cwdMatches(ref.CWD, repo) {
			t.Fatalf("filter leaked ref cwd=%q", ref.CWD)
		}
	}
	if len(filtered) < 3 {
		t.Fatalf("expected at least the three repo sessions under filter, got %d", len(filtered))
	}
}

func TestParseSessionRef(t *testing.T) {
	okCases := map[string][2]string{
		"claude-code:abc-123": {"claude-code", "abc-123"},
		"claude:uuid-x":       {"claude-code", "uuid-x"},
		"codex:rollout-1":     {"codex", "rollout-1"},
		"agy:session-9":       {"antigravity", "session-9"},
	}
	for in, want := range okCases {
		rt, id, ok := ParseSessionRef(in)
		if !ok || rt != want[0] || id != want[1] {
			t.Errorf("ParseSessionRef(%q) = %q,%q,%v", in, rt, id, ok)
		}
	}
	for _, bad := range []string{"", "nope:id", "claude-code:", "just-a-ref"} {
		if _, _, ok := ParseSessionRef(bad); ok {
			t.Errorf("ParseSessionRef(%q) should fail", bad)
		}
	}
}
