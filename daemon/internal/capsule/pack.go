package capsule

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// PackOptions configures capturing a workspace into a redacted .agctx.json Context Capsule.
type PackOptions struct {
	CWD             string
	Sender          model.CapsuleSender
	Summary         string
	PromptIntent    string
	TargetAgent     string
	KeyFiles        []string
	IncludeExcerpts bool
	MaxFiles        int
	MaxExcerptBytes int
}

// PackWorkspace inspects a git/project directory and constructs a clean, secret-redacted ContextCapsule.
func PackWorkspace(ctx context.Context, opts PackOptions) (model.ContextCapsule, error) {
	cwd := strings.TrimSpace(opts.CWD)
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return model.ContextCapsule{}, fmt.Errorf("resolve working directory: %w", err)
		}
	}
	absCWD, err := filepath.Abs(cwd)
	if err != nil {
		return model.ContextCapsule{}, err
	}
	info, err := os.Stat(absCWD)
	if err != nil || !info.IsDir() {
		return model.ContextCapsule{}, fmt.Errorf("cwd %q is not a readable directory", absCWD)
	}

	maxFiles := opts.MaxFiles
	if maxFiles <= 0 {
		maxFiles = 12
	}
	maxExcerpt := opts.MaxExcerptBytes
	if maxExcerpt <= 0 {
		maxExcerpt = 2048
	}

	gitCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	repoRoot := runGit(gitCtx, absCWD, "rev-parse", "--show-toplevel")
	baseDir := absCWD
	repoName := filepath.Base(absCWD)
	branch := "workspace"
	diffStat := ""
	keyFiles := append([]string(nil), opts.KeyFiles...)
	latestCommit := ""

	if repoRoot != "" {
		baseDir = repoRoot
		repoName = filepath.Base(repoRoot)
		if b := runGit(gitCtx, repoRoot, "rev-parse", "--abbrev-ref", "HEAD"); b != "" {
			branch = b
		}
		latestCommit = runGit(gitCtx, repoRoot, "log", "-1", "--pretty=%s")

		var statParts []string
		if ds := runGit(gitCtx, repoRoot, "diff", "--stat"); ds != "" {
			statParts = append(statParts, ds)
		}
		if cs := runGit(gitCtx, repoRoot, "diff", "--cached", "--stat"); cs != "" {
			statParts = append(statParts, "[staged]\n"+cs)
		}
		if len(statParts) == 0 {
			if st := runGit(gitCtx, repoRoot, "status", "--short"); st != "" {
				statParts = append(statParts, st)
			} else if hs := runGit(gitCtx, repoRoot, "show", "--stat", "--oneline", "-n", "1"); hs != "" {
				statParts = append(statParts, hs)
			}
		}
		diffStat = strings.Join(statParts, "\n")

		if len(keyFiles) == 0 {
			keyFiles = collectGitKeyFiles(gitCtx, repoRoot, maxFiles)
		}
	}

	if len(keyFiles) > maxFiles {
		keyFiles = keyFiles[:maxFiles]
	}

	summary := strings.TrimSpace(opts.Summary)
	if summary == "" {
		if latestCommit != "" {
			summary = fmt.Sprintf("%s (%s): %s [%d key files]", repoName, branch, latestCommit, len(keyFiles))
		} else {
			summary = fmt.Sprintf("Workspace snapshot of %s on %s (%d key files)", repoName, branch, len(keyFiles))
		}
	}

	intent := strings.TrimSpace(opts.PromptIntent)
	if intent == "" {
		intent = fmt.Sprintf("Review current changes in %s (%s) and continue the next step.", repoName, branch)
	}

	var excerpts map[string]string
	if opts.IncludeExcerpts && len(keyFiles) > 0 {
		excerpts = make(map[string]string)
		for _, rel := range keyFiles {
			if IsSensitiveFilename(rel) {
				continue
			}
			full := filepath.Join(baseDir, filepath.Clean(rel))
			// Guard against path traversal outside baseDir.
			relCheck, relErr := filepath.Rel(baseDir, full)
			if relErr != nil || strings.HasPrefix(relCheck, "..") {
				continue
			}
			raw, err := readTextExcerpt(full, maxExcerpt)
			if err != nil || raw == "" {
				continue
			}
			excerpts[rel] = raw
		}
	}

	cap := model.ContextCapsule{
		Version:      model.CapsuleVersion,
		ID:           newCapsuleID(),
		Sender:       opts.Sender,
		RepoName:     repoName,
		Branch:       branch,
		GitDiffStat:  diffStat,
		Summary:      summary,
		KeyFiles:     keyFiles,
		FileExcerpts: excerpts,
		PromptIntent: intent,
		TargetAgent:  strings.TrimSpace(opts.TargetAgent),
		Timestamp:    model.NowRFC3339(),
	}
	SanitizeCapsule(&cap)
	return cap, nil
}

func collectGitKeyFiles(ctx context.Context, repoRoot string, limit int) []string {
	seen := make(map[string]struct{})
	out := make([]string, 0, limit)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || len(out) >= limit {
			return
		}
		if IsSensitiveFilename(p) {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}

	// 1. Unstaged & staged changes + untracked files (preserve leading status columns!).
	if porcelain := runGitRaw(ctx, repoRoot, "status", "--porcelain"); porcelain != "" {
		for _, line := range strings.Split(porcelain, "\n") {
			if len(line) < 4 {
				continue
			}
			pathPart := strings.TrimSpace(line[3:])
			if idx := strings.Index(pathPart, " -> "); idx >= 0 {
				pathPart = strings.TrimSpace(pathPart[idx+4:])
			}
			pathPart = strings.Trim(pathPart, `"`)
			add(pathPart)
		}
	}

	// 2. If working tree is clean, pick files from HEAD commit.
	if len(out) == 0 {
		if recent := runGit(ctx, repoRoot, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"); recent != "" {
			for _, line := range strings.Split(recent, "\n") {
				add(line)
			}
		}
	}
	return out
}

func runGit(ctx context.Context, dir string, args ...string) string {
	return strings.TrimSpace(runGitRaw(ctx, dir, args...))
}

func runGitRaw(ctx context.Context, dir string, args ...string) string {
	fullArgs := append([]string{"-C", dir}, args...)
	out, err := exec.CommandContext(ctx, "git", fullArgs...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\r\n")
}

func readTextExcerpt(path string, maxBytes int) (string, error) {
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
	if !utf8.Valid(chunk) || strings.ContainsRune(string(chunk), '\x00') {
		return "", nil
	}
	return string(chunk), nil
}

func newCapsuleID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "cap-" + hex.EncodeToString(b)
}
