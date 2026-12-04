package contextbundle

import (
	"os"
	"path/filepath"
	"testing"
)

// writeFile creates parent dirs and writes content with 0600.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// syntheticClaudeTranscript builds a small Claude Code JSONL fixture with
// metadata, conversation, tool use/result and a thinking block (which must be
// excluded from normalized messages).
func syntheticClaudeTranscript(t *testing.T, dir, sessionID, repo string) string {
	t.Helper()
	path := filepath.Join(dir, "-Users-qa-demo-project", sessionID+".jsonl")
	lines := []string{
		`{"type":"ai-title","aiTitle":"Fixture Bundle Session","sessionId":"` + sessionID + `"}`,
		`{"type":"user","timestamp":"2026-12-04T01:00:00Z","sessionId":"` + sessionID + `","cwd":"` + repo + `","gitBranch":"feat/bundle-v2","uuid":"u1","message":{"role":"user","content":[{"type":"text","text":"Please pack the current session."}]}}`,
		`{"type":"assistant","timestamp":"2026-12-04T01:01:00Z","sessionId":"` + sessionID + `","cwd":"` + repo + `","gitBranch":"feat/bundle-v2","uuid":"u2","message":{"role":"assistant","content":[{"type":"thinking","text":"internal reasoning must not be packed"},{"type":"text","text":"I will inspect the code."},{"type":"tool_use","id":"tu1","name":"Read","input":{"file_path":"daemon/internal/contextbundle/bundle.go"}}]}}`,
		`{"type":"user","timestamp":"2026-12-04T01:01:30Z","sessionId":"` + sessionID + `","cwd":"` + repo + `","uuid":"u3","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu1","content":[{"type":"text","text":"package contextbundle // read result"}]}]}}`,
		`{"type":"assistant","timestamp":"2026-12-04T01:02:00Z","sessionId":"` + sessionID + `","cwd":"` + repo + `","uuid":"u4","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}`,
	}
	writeFile(t, path, joinLines(lines))
	return path
}

func syntheticCodexTranscript(t *testing.T, dir, sessionID, repo string) string {
	t.Helper()
	path := filepath.Join(dir, "2026", "12", "04", "rollout-2026-12-04T01-00-00-"+sessionID+".jsonl")
	lines := []string{
		`{"type":"session_meta","timestamp":"2026-12-04T01:00:00.000Z","payload":{"session_id":"` + sessionID + `","cwd":"` + repo + `","timestamp":"2026-12-04T01:00:00.000Z"}}`,
		`{"type":"response_item","ordinal":1,"timestamp":"2026-12-04T01:00:01.000Z","payload":{"type":"message","role":"user","id":"c1","content":[{"type":"input_text","text":"Codex task one"}]}}`,
		`{"type":"response_item","ordinal":2,"timestamp":"2026-12-04T01:00:02.000Z","payload":{"type":"reasoning","id":"c2","content":[{"type":"reasoning","text":"hidden reasoning"}]}}`,
		`{"type":"response_item","ordinal":3,"timestamp":"2026-12-04T01:00:03.000Z","payload":{"type":"function_call","id":"c3","call_id":"fc1","name":"shell","arguments":"{\"command\":\"go test ./...\"}"}}`,
		`{"type":"response_item","ordinal":4,"timestamp":"2026-12-04T01:00:04.000Z","payload":{"type":"function_call_output","id":"c4","call_id":"fc1","output":"ok  github.com/x/daemon"}}`,
		`{"type":"response_item","ordinal":5,"timestamp":"2026-12-04T01:00:05.000Z","payload":{"type":"agent_message","id":"c5","content":[{"type":"output_text","text":"Codex finished."}]}}`,
		`{"type":"compacted","timestamp":"2026-12-04T01:05:00Z","payload":{"message":"compacted earlier work summary"}}`,
	}
	writeFile(t, path, joinLines(lines))
	return path
}

func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
