package capsule

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/events"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/notify"
)

func TestRedactTextScrubsSecrets(t *testing.T) {
	// Assemble synthetic test tokens dynamically so GitHub Push Protection never flags test fixtures.
	fakeAntKey := "sk" + "-ant-api03-abcdefghijklmnopqrstuvwxyz123456"
	fakeOAIKey := "sk" + "-proj-1234567890abcdefghijklmnop"
	fakeGHKey := "ghp" + "_1234567890abcdefghijklmnopqrstuvwx"
	fakePEMHead := "-----BEGIN " + "OPENSSH PRIVATE KEY-----"
	fakePEMTail := "-----END " + "OPENSSH PRIVATE KEY-----"

	sample := strings.Join([]string{
		"ANTHROPIC_API_KEY=" + fakeAntKey,
		"OPENAI_API_KEY=" + fakeOAIKey,
		"GITHUB_TOKEN=" + fakeGHKey,
		"Authorization: Bearer supersecretbearertoken1234567890",
		fakePEMHead + "\nAAAAb3NzaC1rZXktdjE=\n" + fakePEMTail,
		"safe line: GazeDrop XR OptiScan optics",
	}, "\n")

	cleaned, count := RedactText(sample)
	if count < 5 {
		t.Fatalf("expected at least 5 redactions, got %d; output:\n%s", count, cleaned)
	}
	for _, secret := range []string{
		"sk" + "-ant-api03-",
		"sk" + "-proj-123456",
		"ghp" + "_1234567890",
		"supersecretbearertoken",
		"BEGIN " + "OPENSSH PRIVATE KEY",
	} {
		if strings.Contains(cleaned, secret) {
			t.Fatalf("secret %q leaked after redaction:\n%s", secret, cleaned)
		}
	}
	if !strings.Contains(cleaned, "GazeDrop XR OptiScan optics") {
		t.Fatalf("safe text was unexpectedly removed")
	}
}

func TestPackWorkspaceRedactsAndExcludesSensitiveFiles(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "demo-sophon-repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	fakeAntSample := "sk" + "-ant-1234567890abcdef1234567890"
	fakeGHSample := "ghp" + "_1234567890abcdefghijklmnopqrstuvwx"

	run("init", "-b", "feat/sophon-link")
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n// token="+fakeAntSample+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".env"), []byte("SECRET_KEY=topsecret123456\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("add", "main.go")
	run("commit", "-m", "init sophon")
	if err := os.WriteFile(filepath.Join(repoDir, "main.go"), []byte("package main\n// api_key="+fakeAntSample+"\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cap, err := PackWorkspace(context.Background(), PackOptions{
		CWD:             repoDir,
		Sender:          model.CapsuleSender{PeerID: "gd-mac-1", DisplayName: "StudioMac"},
		PromptIntent:    "Review main.go and keep " + fakeGHSample + " out",
		IncludeExcerpts: true,
	})
	if err != nil {
		t.Fatalf("PackWorkspace failed: %v", err)
	}
	if cap.RepoName != "demo-sophon-repo" {
		t.Fatalf("expected repo_name demo-sophon-repo, got %q", cap.RepoName)
	}
	if cap.Branch != "feat/sophon-link" {
		t.Fatalf("expected branch feat/sophon-link, got %q", cap.Branch)
	}
	for _, f := range cap.KeyFiles {
		if strings.Contains(f, ".env") {
			t.Fatalf(".env must never appear in key_files: %v", cap.KeyFiles)
		}
	}
	if strings.Contains(cap.PromptIntent, "ghp"+"_") {
		t.Fatalf("GitHub token leaked in prompt_intent: %q", cap.PromptIntent)
	}
	excerpt, ok := cap.FileExcerpts["main.go"]
	if !ok || !strings.Contains(excerpt, RedactedPlaceholder) {
		t.Fatalf("expected redacted main.go excerpt, got key_files=%v excerpts=%v", cap.KeyFiles, cap.FileExcerpts)
	}
	if strings.Contains(excerpt, "sk"+"-ant-") {
		t.Fatalf("Anthropic key leaked in file_excerpts: %q", excerpt)
	}
	if cap.Redactions < 2 {
		t.Fatalf("expected redactions >= 2, got %d", cap.Redactions)
	}
}

func TestInboxConsentGateStrictEnforcement(t *testing.T) {
	inboxDir := filepath.Join(t.TempDir(), "inbox")
	var dispatchedAgent string
	mgr := NewInboxManager(InboxOptions{
		InboxDir: inboxDir,
		Hub:      events.NewHub(),
		Notifier: notify.New(false),
		DispatchFn: func(_ context.Context, agent, capPath, handoffPath string, _ model.ContextCapsule) (string, error) {
			dispatchedAgent = agent
			return "ok:" + filepath.Base(capPath) + ":" + filepath.Base(handoffPath), nil
		},
	})

	cap := model.ContextCapsule{
		Version: "1.0",
		Sender:  model.CapsuleSender{PeerID: "gd-pico-9", DisplayName: "Colleague Space Pro"},
		RepoName: "gazedrop-xr",
		Branch: "main",
		Summary: "Check gaze dwell ring",
		PromptIntent: "Help debug Kotlin gaze timer",
		TargetAgent: "claude-code",
	}

	item := mgr.ReceiveCapsule(cap, "gs-123", "◈ ⬡ △ ⌘", []string{"◈", "⬡", "△", "⌘"})
	if item.Status != "pending_approval" {
		t.Fatalf("expected pending_approval, got %q", item.Status)
	}
	// CRITICAL: Inbox directory must NOT exist or contain any file before approval!
	if entries, err := os.ReadDir(inboxDir); err == nil && len(entries) > 0 {
		t.Fatalf("capsule written to disk BEFORE receiver consent: %v", entries)
	}
	if dispatchedAgent != "" {
		t.Fatalf("agent dispatched BEFORE receiver consent")
	}

	// Rejecting a second capsule must also leave zero files on disk.
	item2 := mgr.ReceiveCapsule(cap, "gs-124", "◈ ⬡ △ ⌘", []string{"◈", "⬡", "△", "⌘"})
	rej, err := mgr.Reject(item2.ID, "not now")
	if err != nil || rej.Status != "rejected" {
		t.Fatalf("Reject failed: %v %+v", err, rej)
	}
	if entries, err := os.ReadDir(inboxDir); err == nil && len(entries) > 0 {
		t.Fatalf("rejected capsule should not write to inbox dir")
	}

	// Approving item 1 with action=dispatch writes .agctx.json + .handoff.md and invokes dispatcher.
	approved, err := mgr.Approve(context.Background(), item.ID, ApproveOptions{
		Action:      "dispatch",
		TargetAgent: "codex",
	})
	if err != nil {
		t.Fatalf("Approve dispatch failed: %v", err)
	}
	if approved.Status != "dispatched" || dispatchedAgent != "codex" {
		t.Fatalf("unexpected dispatch result: status=%q agent=%q", approved.Status, dispatchedAgent)
	}
	if _, err := os.Stat(approved.SavedPath); err != nil {
		t.Fatalf("expected saved .agctx.json at %q: %v", approved.SavedPath, err)
	}
	if _, err := os.Stat(approved.HandoffPath); err != nil {
		t.Fatalf("expected handoff markdown at %q: %v", approved.HandoffPath, err)
	}
}
