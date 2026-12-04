package contextbundle

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func initGitRepo(t *testing.T, repo string) {
	t.Helper()
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "feat/bundle-v2")
}

// bundleTranscript contains synthetic secrets/PII across message text, tool
// args and tool results. Tokens are assembled at runtime so the repo
// zero-leak audit never sees a literal credential pattern in test source.
func bundleTranscript(t *testing.T, dir, sid, repo string) string {
	t.Helper()
	fakeAnt := "sk" + "-ant-api03-bundlefixture00000000000000000000000000000000"
	fakeGH := "ghp" + "_bundlefixture0000000000000000000000"
	homePath := "/Users/" + "qa-bundle-user/work/demo"
	lines := []string{
		`{"type":"ai-title","aiTitle":"Bundle E2E Session","sessionId":"` + sid + `"}`,
		`{"type":"user","timestamp":"2026-12-04T03:00:00Z","sessionId":"` + sid + `","cwd":"` + repo + `","gitBranch":"feat/bundle-v2","uuid":"b1","message":{"role":"user","content":[{"type":"text","text":"Use key ` + fakeAnt + ` and call me at 13800138000 from qa@example.com on qa-mac.local; path ` + homePath + `; peer 192.0.2.42 / 10.20.30.40; serial PB311020260101ABC."}]}}`,
		`{"type":"assistant","timestamp":"2026-12-04T03:01:00Z","sessionId":"` + sid + `","cwd":"` + repo + `","uuid":"b2","message":{"role":"assistant","content":[{"type":"text","text":"Packing now."},{"type":"tool_use","id":"btu1","name":"Bash","input":{"command":"curl -H Authorization: Bearer ` + fakeGH + ` http://10.20.30.40"}},{"type":"tool_use","id":"btu2","name":"Read","input":{"file_path":"main.go"}}]}}`,
		`{"type":"user","timestamp":"2026-12-04T03:01:30Z","sessionId":"` + sid + `","uuid":"b3","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"btu1","content":[{"type":"text","text":"ro.serialno: PB311020260101ABC\nok"}]}]}}`,
		`{"type":"assistant","timestamp":"2026-12-04T03:02:00Z","sessionId":"` + sid + `","uuid":"b4","message":{"role":"assistant","content":[{"type":"text","text":"Done."}]}}`,
	}
	path := filepath.Join(dir, "projects", "encoded-repo", sid+".jsonl")
	writeFile(t, path, joinLines(lines))
	return path
}

func TestPackBundleStructureRedactionAndRoundTrip(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	initGitRepo(t, repo)
	// macOS /tmp is a symlink to /private/tmp; git reports the resolved root.
	repoReal, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatal(err)
	}

	fakeAnt := "sk" + "-ant-api03-bundlefixture00000000000000000000000000000000"
	mainGo := filepath.Join(repo, "main.go")
	writeFile(t, mainGo, "package main\n// documentation range 192.0.2.99\nfunc main() {}\n")
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "init bundle")
	// Dirty change carrying a synthetic secret; the RFC5737 address is code
	// fixture data and must survive L1-only file/diff scrubbing.
	writeFile(t, mainGo, "package main\n// api_key="+fakeAnt+"\n// documentation range 192.0.2.99\nfunc main() {}\n")
	writeFile(t, filepath.Join(repo, ".env"), "SECRET_KEY=topsecret123456\n")

	sessionDir := filepath.Join(root, "sessions")
	sid := "bundle-e2e-session-id"
	transcript := bundleTranscript(t, sessionDir, sid, repo)
	ref := model.SessionRef{
		Runtime: RuntimeClaude, SessionID: sid, Title: "Bundle E2E Session",
		CWD: repo, TranscriptPath: transcript, LastActivityAt: "2026-12-04T03:02:00Z",
	}
	fixedNow := func() time.Time { return time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC) }

	bundle, err := PackBundle(context.Background(), PackOptions{
		Ref:                 ref,
		MessageLimit:        30,
		IncludeDiff:         true,
		IncludeFileExcerpts: true,
		Sender:              model.CapsuleSender{PeerID: "gd-test-a", DisplayName: "Test Mac", DeviceKind: "mac"},
		Now:                 fixedNow,
	})
	if err != nil {
		t.Fatalf("PackBundle: %v", err)
	}

	man := bundle.Manifest
	if man.Version != model.BundleVersion || !strings.HasPrefix(man.BundleID, "agb-") || !strings.HasPrefix(man.ID, "cap-") {
		t.Fatalf("bad manifest ids/version: %+v", man)
	}
	if man.CreatedAt != "2026-12-04T04:00:00Z" {
		t.Fatalf("created_at not injected: %q", man.CreatedAt)
	}
	if man.Source.Runtime != RuntimeClaude || man.Source.SessionID != sid || man.Source.WorkspaceRoot != repoReal {
		t.Fatalf("bad source: %+v (want root %s)", man.Source, repoReal)
	}
	if man.Source.Branch != "feat/bundle-v2" || man.Source.HeadCommit == "" || !man.Source.Dirty {
		t.Fatalf("git source fields wrong: %+v", man.Source)
	}
	if !slices.Contains(man.Capabilities, "messages") || !slices.Contains(man.Capabilities, "diff") ||
		!slices.Contains(man.Capabilities, "open_files") || !slices.Contains(man.Capabilities, "excerpts") {
		t.Fatalf("capabilities wrong: %v", man.Capabilities)
	}
	if man.Selection.MessageCount != 3 {
		t.Fatalf("message count = %d, want 3 (tool-result record folded into its call)", man.Selection.MessageCount)
	}
	if len(man.Selection.OpenFiles) == 0 {
		t.Fatal("open files empty")
	}

	requiredMembers := []string{
		"agctx.json", "redaction-report.json",
		"session/messages.jsonl", "session/summary.md",
		"workspace/git-status.txt", "workspace/git.diff", "workspace/open-files.json",
		"files/main.go",
	}
	for _, name := range requiredMembers {
		if _, ok := bundle.Members[name]; !ok {
			t.Errorf("missing bundle member %s", name)
		}
	}
	for name := range bundle.Members {
		if strings.Contains(name, ".env") {
			t.Errorf("sensitive .env member leaked into bundle: %s", name)
		}
	}

	report := man.Redaction
	if report.SecretHits < 2 { // transcript tokens + main.go secret + bearer-ish gh token
		t.Errorf("expected secret hits >=2, got %d (%+v)", report.SecretHits, report.SecretCategories)
	}
	if report.PIIHits < 6 {
		t.Errorf("expected PII hits >=6, got %d (%+v)", report.PIIHits, report.PIICategories)
	}
	if report.FilteredFiles < 1 {
		t.Errorf("expected filtered files >=1 (.env), got %d", report.FilteredFiles)
	}
	if report.RulesVersion != "gazedrop-redact-2" {
		t.Errorf("rules version = %q", report.RulesVersion)
	}

	msgJSONL := string(bundle.Members["session/messages.jsonl"])
	for _, leak := range []string{
		fakeAnt, "ghp" + "_bundlefixture0000000000000000000000",
		"192.0.2.42", "10.20.30.40", "/Users/qa-bundle-user",
		"qa@example.com", "qa-mac.local", "13800138000", "PB311020260101ABC",
	} {
		if strings.Contains(msgJSONL, leak) {
			t.Errorf("session member leaks %q", leak)
		}
	}
	if !strings.Contains(msgJSONL, capsule.RedactedPlaceholder) || !strings.Contains(msgJSONL, "<private-ip>") {
		t.Errorf("session member lacks redaction placeholders")
	}

	// Code excerpt keeps RFC5737 fixture IP (L3 IP rules are session-only)
	// but the embedded secret is scrubbed by L1.
	fileMember := string(bundle.Members["files/main.go"])
	if !strings.Contains(fileMember, "192.0.2.99") {
		t.Error("code excerpt should retain documentation IP fixture")
	}
	if strings.Contains(fileMember, fakeAnt) {
		t.Error("secret leaked in files/main.go excerpt")
	}
	diffMember := string(bundle.Members["workspace/git.diff"])
	if strings.Contains(diffMember, fakeAnt) {
		t.Error("secret leaked in git.diff")
	}

	// Sigil stamping rewrites the manifest member.
	bundle.SetSenderSigil("◈ ⬡ △ ⌘")
	if bundle.Manifest.Sender.Sigil != "◈ ⬡ △ ⌘" || !strings.Contains(string(bundle.Members["agctx.json"]), "◈ ⬡ △ ⌘") {
		t.Fatal("SetSenderSigil did not update manifest member")
	}

	// Tar round trip through the safe unpacker.
	tarBytes, err := bundle.TarBytes()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(tarBytes[:2]), "\x1f\x8b") {
		t.Fatal("TarBytes is not gzip")
	}
	dest := filepath.Join(root, "received")
	result, err := UnpackTarGz(bytes.NewReader(tarBytes), dest)
	if err != nil {
		t.Fatalf("UnpackTarGz: %v", err)
	}
	if result.Manifest.BundleID != man.BundleID || result.Dir == "" {
		t.Fatalf("unpack result mismatch: %+v", result.Manifest)
	}
	merged, err := RescrubBundleDir(result.Dir)
	if err != nil {
		t.Fatalf("RescrubBundleDir: %v", err)
	}
	if !merged.ReceiverAppended {
		t.Fatal("receiver report not marked appended")
	}

	// Walk every extracted text member and assert no synthetic leak survives
	// the sender pack + receiver second pass.
	leaks := []string{
		fakeAnt, "ghp" + "_bundlefixture0000000000000000000000",
		"192.0.2.42", "10.20.30.40", "/Users/qa-bundle-user",
		"qa@example.com", "qa-mac.local", "13800138000", "PB311020260101ABC",
		"topsecret123456",
	}
	_ = filepath.WalkDir(result.Dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		raw, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		text := string(raw)
		for _, leak := range leaks {
			if strings.Contains(text, leak) {
				t.Errorf("extracted %s leaks %q", filepath.Base(path), leak)
			}
		}
		info, ierr := d.Info()
		if ierr == nil && info.Mode().Perm()&0o077 != 0 {
			t.Errorf("member %s has overly open perms %v", path, info.Mode().Perm())
		}
		return nil
	})
}

func TestUnpackRejectsTraversalAndSymlink(t *testing.T) {
	makeTarGz := func(t *testing.T, mutate func(tw *tar.Writer)) []byte {
		t.Helper()
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		tw := tar.NewWriter(gz)
		mutate(tw)
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}

	// Raw ../ segment must be rejected.
	evil := makeTarGz(t, func(tw *tar.Writer) {
		hdr := &tar.Header{Name: "gazedrop-context/agb-x/../../escape.txt", Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte("x"))
	})
	if _, err := UnpackTarGz(bytes.NewReader(evil), t.TempDir()); !errors.Is(err, ErrUnsafeBundle) {
		t.Fatalf("traversal archive: want ErrUnsafeBundle, got %v", err)
	}

	// Symlink members must be rejected.
	link := makeTarGz(t, func(tw *tar.Writer) {
		hdr := &tar.Header{Name: "gazedrop-context/agb-x/link", Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := UnpackTarGz(bytes.NewReader(link), t.TempDir()); !errors.Is(err, ErrUnsafeBundle) {
		t.Fatalf("symlink archive: want ErrUnsafeBundle, got %v", err)
	}
}

func TestPackBundleBudgetEnforced(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	initGitRepo(t, repo)
	sid := "budget-sid"
	transcript := syntheticClaudeTranscript(t, filepath.Join(root, "sessions"), sid, repo)
	ref := model.SessionRef{Runtime: RuntimeClaude, SessionID: sid, TranscriptPath: transcript, CWD: repo}
	_, err := PackBundle(context.Background(), PackOptions{Ref: ref, MaxBundleBytes: 1})
	if !errors.Is(err, ErrBundleTooLarge) {
		t.Fatalf("want ErrBundleTooLarge, got %v", err)
	}
}
