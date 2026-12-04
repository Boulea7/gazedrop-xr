package contextbundle

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestExtractClaudeWindowRolesAndToolCorrelation(t *testing.T) {
	dir := t.TempDir()
	sid := "claude-extract-1"
	repo := filepath.Join(dir, "repo")
	path := syntheticClaudeTranscript(t, dir, sid, repo)
	ref := model.SessionRef{Runtime: RuntimeClaude, SessionID: sid, TranscriptPath: path, CWD: repo}

	msgs, compacted, err := ExtractSession(context.Background(), ref, 0)
	if err != nil {
		t.Fatal(err)
	}
	if compacted != "" {
		t.Fatalf("claude fixture has no compaction summary, got %q", compacted)
	}
	// The tool_result-only user record is folded into the correlated tool
	// call, so the fixture yields 3 normalized messages (u1, u2, u4).
	if len(msgs) != 3 {
		t.Fatalf("expected 3 normalized messages, got %d: %+v", len(msgs), msgs)
	}
	var sawThinking bool
	for _, m := range msgs {
		if strings.Contains(m.Text, "internal reasoning") {
			sawThinking = true
		}
	}
	if sawThinking {
		t.Fatal("thinking block leaked into normalized messages")
	}
	var call *model.BundleToolCall
	for _, m := range msgs {
		for i := range m.ToolCalls {
			if m.ToolCalls[i].Name == "Read" {
				call = &m.ToolCalls[i]
			}
		}
	}
	if call == nil {
		t.Fatal("Read tool call missing")
	}
	if !strings.Contains(call.ArgsRedacted, "bundle.go") {
		t.Fatalf("tool args lost: %q", call.ArgsRedacted)
	}
	if call.ResultExcerpt != "package contextbundle // read result" {
		t.Fatalf("tool result not correlated: %q", call.ResultExcerpt)
	}

	// Last-N window keeps the newest messages and preserves original seq.
	windowed, _, err := ExtractSession(context.Background(), ref, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(windowed) != 2 {
		t.Fatalf("expected window of 2, got %d", len(windowed))
	}
	if windowed[0].Seq != 2 || windowed[1].Seq != 3 {
		t.Fatalf("expected original seq 2,3, got %d,%d", windowed[0].Seq, windowed[1].Seq)
	}

	// Limit is clamped to the hard maximum.
	big, _, err := ExtractSession(context.Background(), ref, 999)
	if err != nil {
		t.Fatal(err)
	}
	if len(big) > model.BundleMaxMessages {
		t.Fatalf("message limit not clamped: %d", len(big))
	}
}

func TestExtractCodexNormalizationAndCompaction(t *testing.T) {
	dir := t.TempDir()
	sid := "codex-extract-1"
	path := syntheticCodexTranscript(t, dir, sid, filepath.Join(dir, "repo"))
	ref := model.SessionRef{Runtime: RuntimeCodex, SessionID: sid, TranscriptPath: path}

	msgs, compacted, err := ExtractSession(context.Background(), ref, 30)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(compacted, "compacted earlier work summary") {
		t.Fatalf("compaction summary missing: %q", compacted)
	}
	roles := map[string]int{}
	var shellCall *model.BundleToolCall
	for _, m := range msgs {
		roles[m.Role]++
		if strings.Contains(m.Text, "hidden reasoning") {
			t.Fatal("Codex reasoning leaked")
		}
		for i := range m.ToolCalls {
			if m.ToolCalls[i].Name == "shell" {
				shellCall = &m.ToolCalls[i]
			}
		}
	}
	if roles["user"] != 1 || roles["assistant"] < 2 {
		t.Fatalf("unexpected roles: %+v", roles)
	}
	if shellCall == nil || !strings.Contains(shellCall.ArgsRedacted, "go test") {
		t.Fatalf("shell call missing args: %+v", shellCall)
	}
	if !strings.Contains(shellCall.ResultExcerpt, "ok  github.com/x/daemon") {
		t.Fatalf("codex tool output not correlated: %q", shellCall.ResultExcerpt)
	}
}

func TestScrubMessagesRedactsSessionFields(t *testing.T) {
	acc := newRedactionAccumulator()
	msgs := []model.BundleMessage{{
		Seq: 1, Role: "user",
		Text: "token " + "sk" + "-ant-abcdefghijklmnopqrstuvwxyz123456 and ip 192.0.2.77",
		ToolCalls: []model.BundleToolCall{{
			Name:          "Bash",
			ArgsRedacted:  "curl http://10.0.0.5/health",
			ResultExcerpt: "home at /Users/" + "secretuser/project",
		}},
	}}
	ScrubMessages(msgs, acc)
	joined := msgs[0].Text + msgs[0].ToolCalls[0].ArgsRedacted + msgs[0].ToolCalls[0].ResultExcerpt
	for _, leak := range []string{"sk" + "-ant-", "192.0.2.77", "10.0.0.5", "/Users/secretuser"} {
		if strings.Contains(joined, leak) {
			t.Fatalf("leak %q after ScrubMessages: %s", leak, joined)
		}
	}
	if acc.report.SecretHits < 1 || acc.report.PIIHits < 3 {
		t.Fatalf("unexpected report counts: %+v", acc.report)
	}
}

func TestTruncateRunesAndBytes(t *testing.T) {
	s := strings.Repeat("界", 100)
	out := truncateRunes(s, 10)
	if utf8RuneCount(out) > 10+len([]rune(truncationMarker)) {
		t.Fatalf("rune truncation too long: %d", utf8RuneCount(out))
	}
	if !strings.HasSuffix(out, truncationMarker) {
		t.Fatalf("missing marker: %q", out)
	}
	b := truncateBytes(strings.Repeat("a", 100), 20)
	if len(b) > 20 {
		t.Fatalf("byte truncation too long: %d", len(b))
	}
}

func utf8RuneCount(s string) int {
	return len([]rune(s))
}
