package contextbundle

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// gitWorkspace is the deterministic git state captured for a Bundle.
type gitWorkspace struct {
	Root            string
	Branch          string
	HeadCommit      string
	HeadSubject     string
	Remote          string
	Dirty           bool
	StatusPorcelain string
	StatusText      string
	Diff            string
	ChangedFiles    []string
}

func runGitText(ctx context.Context, dir string, args ...string) string {
	gitCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	full := append([]string{"-C", dir}, args...)
	out, err := exec.CommandContext(gitCtx, "git", full...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\r\n")
}

// inspectGitWorkspace collects branch/head/remote/status/diff for the session
// workspace. Every git invocation is read-only and time-bounded.
func inspectGitWorkspace(ctx context.Context, cwd string, includeDiff bool) *gitWorkspace {
	ws := &gitWorkspace{Root: strings.TrimSpace(cwd)}
	if ws.Root == "" {
		if wd, err := filepath.Abs("."); err == nil {
			ws.Root = wd
		}
	}
	if abs, err := filepath.Abs(ws.Root); err == nil {
		ws.Root = abs
	}

	root := runGitText(ctx, ws.Root, "rev-parse", "--show-toplevel")
	if root != "" {
		ws.Root = root
	}
	ws.Branch = runGitText(ctx, ws.Root, "rev-parse", "--abbrev-ref", "HEAD")
	ws.HeadCommit = strings.TrimSpace(runGitText(ctx, ws.Root, "rev-parse", "HEAD"))
	ws.HeadSubject = runGitText(ctx, ws.Root, "log", "-1", "--pretty=%s")
	ws.Remote = strings.TrimSpace(runGitText(ctx, ws.Root, "remote", "get-url", "origin"))
	ws.StatusPorcelain = runGitText(ctx, ws.Root, "status", "--porcelain")
	ws.Dirty = strings.TrimSpace(ws.StatusPorcelain) != ""
	ws.ChangedFiles = parsePorcelainPaths(ws.StatusPorcelain)

	var statusBuilder strings.Builder
	statusBuilder.WriteString("# GazeDrop Bundle git status\n")
	statusBuilder.WriteString("branch: " + orPlaceholder(ws.Branch) + "\n")
	statusBuilder.WriteString("head_commit: " + orPlaceholder(ws.HeadCommit) + "\n")
	statusBuilder.WriteString("head_subject: " + orPlaceholder(ws.HeadSubject) + "\n")
	statusBuilder.WriteString("remote: " + orPlaceholder(ws.Remote) + "\n")
	statusBuilder.WriteString("dirty: " + boolString(ws.Dirty) + "\n")
	statusBuilder.WriteString("\n## git status --porcelain\n")
	statusBuilder.WriteString(ws.StatusPorcelain)
	if ws.StatusPorcelain != "" {
		statusBuilder.WriteString("\n")
	}
	ws.StatusText = statusBuilder.String()

	if includeDiff {
		var diffBuilder strings.Builder
		if unstaged := runGitText(ctx, ws.Root, "diff", "--no-color", "--no-ext-diff"); unstaged != "" {
			diffBuilder.WriteString("## unstaged diff\n")
			diffBuilder.WriteString(unstaged)
			diffBuilder.WriteString("\n")
		}
		if staged := runGitText(ctx, ws.Root, "diff", "--cached", "--no-color", "--no-ext-diff"); staged != "" {
			diffBuilder.WriteString("## staged diff\n")
			diffBuilder.WriteString(staged)
			diffBuilder.WriteString("\n")
		}
		ws.Diff = truncateBytes(diffBuilder.String(), model.BundleDiffBudgetBytes)
	}
	return ws
}

func orPlaceholder(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)"
	}
	return s
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// parsePorcelainPaths extracts repository-relative paths from `git status
// --porcelain` output, including rename targets and quoted paths.
func parsePorcelainPaths(porcelain string) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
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
	return out
}

// relToRoot makes a transcript-reported path repository-relative when possible.
func relToRoot(root, p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", false
	}
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(root, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", false
		}
		return filepath.ToSlash(filepath.Clean(rel)), true
	}
	clean := filepath.ToSlash(filepath.Clean(p))
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}
