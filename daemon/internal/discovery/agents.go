package discovery

import (
	"bytes"
	"context"
	"net"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

type agentMatcher struct {
	Name        string
	DisplayName string
	Port        int
	Match       func(comm, args string) bool
}

var knownAgents = []agentMatcher{
	{
		Name:        "claude-code",
		DisplayName: "Claude Code",
		Match: func(comm, args string) bool {
			c := strings.ToLower(filepath.Base(comm))
			a := strings.ToLower(args)
			if c == "claude" {
				return true
			}
			return strings.Contains(a, "@anthropic-ai/claude-code") || strings.Contains(a, "/bin/claude")
		},
	},
	{
		Name:        "codex",
		DisplayName: "Codex",
		Match: func(comm, args string) bool {
			c := strings.ToLower(filepath.Base(comm))
			a := strings.ToLower(args)
			if c == "codex" {
				return true
			}
			return strings.Contains(a, "@openai/codex") || strings.Contains(a, "/bin/codex")
		},
	},
	{
		Name:        "antigravity",
		DisplayName: "Antigravity",
		Match: func(comm, args string) bool {
			c := strings.ToLower(filepath.Base(comm))
			a := strings.ToLower(args)
			return c == "antigravity" || c == "agy" ||
				strings.Contains(a, "/macos/antigravity") ||
				strings.Contains(a, "antigravity.app") ||
				strings.Contains(a, "/antigravity/bin/") ||
				strings.Contains(a, "agy-macos-bridge")
		},
	},
	{
		Name:        "openlark",
		DisplayName: "OpenLark",
		Port:        3333,
		Match: func(comm, args string) bool {
			a := strings.ToLower(args)
			return strings.Contains(a, "open-lark") || strings.Contains(a, "openlark")
		},
	},
	{
		Name:        "persona",
		DisplayName: "Persona",
		Port:        18660,
		Match: func(comm, args string) bool {
			a := strings.ToLower(args)
			return strings.Contains(a, "persona-hub") || strings.Contains(a, "persona-daemon")
		},
	},
	{
		Name:        "buffin",
		DisplayName: "Buffin",
		Port:        19514,
		Match: func(comm, args string) bool {
			c := strings.ToLower(filepath.Base(comm))
			a := strings.ToLower(args)
			return c == "buffin" || strings.Contains(a, "/buffin")
		},
	},
}

type procEntry struct {
	PID  int
	Comm string
	Args string
}

// DetectActiveAgents inspects live local AI agent processes and companion ports safely.
// It never exposes command-line arguments, env vars, full paths, or file contents.
func DetectActiveAgents(ctx context.Context) []model.ActiveAgent {
	scanCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()

	procs := listLocalProcesses(scanCtx)
	found := MatchProcessesToAgents(procs)

	// Enrich detected CLI agents with safe git repo basename + branch (never full path).
	for name, ag := range found {
		if ag.pid > 0 && (name == "claude-code" || name == "codex" || name == "antigravity") {
			if cwd := lookupProcessCWD(scanCtx, ag.pid); cwd != "" {
				repo, branch := safeGitRepoSummary(scanCtx, cwd)
				ag.agent.RepoName = repo
				ag.agent.Branch = branch
				found[name] = ag
			}
		}
	}

	// Probe companion local daemon loopback ports for OpenLark/Persona/Buffin if not matched via ps.
	for _, m := range knownAgents {
		if m.Port <= 0 {
			continue
		}
		if _, exists := found[m.Name]; exists {
			continue
		}
		if probeLoopbackPort(m.Port, 120*time.Millisecond) {
			found[m.Name] = matchedAgent{
				agent: model.ActiveAgent{
					Name:        m.Name,
					DisplayName: m.DisplayName,
					Status:      "active",
				},
			}
		}
	}

	result := make([]model.ActiveAgent, 0, len(found))
	for _, entry := range found {
		result = append(result, entry.agent)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].Name < result[j].Name
	})
	return result
}

type matchedAgent struct {
	agent model.ActiveAgent
	pid   int
}

// MatchProcessesToAgents maps raw process rows to deduplicated safe ActiveAgent descriptors.
func MatchProcessesToAgents(procs []procEntry) map[string]matchedAgent {
	found := make(map[string]matchedAgent)
	for _, p := range procs {
		lowerArgs := strings.ToLower(p.Args)
		// Never match gazedrop itself or grep/ps probes.
		if strings.Contains(lowerArgs, "gazedrop") || strings.HasPrefix(strings.ToLower(filepath.Base(p.Comm)), "ps") {
			continue
		}
		for _, m := range knownAgents {
			if _, exists := found[m.Name]; exists {
				continue
			}
			if m.Match(p.Comm, p.Args) {
				found[m.Name] = matchedAgent{
					pid: p.PID,
					agent: model.ActiveAgent{
						Name:        m.Name,
						DisplayName: m.DisplayName,
						Status:      "active",
					},
				}
			}
		}
	}
	return found
}

func listLocalProcesses(ctx context.Context) []procEntry {
	if runtime.GOOS == "windows" {
		return nil
	}
	out, err := exec.CommandContext(ctx, "ps", "-eo", "pid=,command=").Output()
	if err != nil {
		return nil
	}
	return parsePSOutput(string(out))
}

func parsePSOutput(raw string) []procEntry {
	lines := strings.Split(raw, "\n")
	out := make([]procEntry, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		pidEnd := strings.IndexAny(line, " \t")
		if pidEnd <= 0 {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(line[:pidEnd]))
		if err != nil || pid <= 0 {
			continue
		}
		rest := strings.TrimSpace(line[pidEnd:])
		if rest == "" {
			continue
		}
		fields := strings.Fields(rest)
		comm := fields[0]
		out = append(out, procEntry{PID: pid, Comm: comm, Args: rest})
	}
	return out
}

func lookupProcessCWD(ctx context.Context, pid int) string {
	if runtime.GOOS == "windows" || pid <= 0 {
		return ""
	}
	cmd := exec.CommandContext(ctx, "lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n/") {
			return strings.TrimSpace(line[1:])
		}
	}
	return ""
}

func safeGitRepoSummary(ctx context.Context, dir string) (repoName, branch string) {
	if dir == "" {
		return "", ""
	}
	gitCtx, cancel := context.WithTimeout(ctx, 800*time.Millisecond)
	defer cancel()

	rootOut, err := exec.CommandContext(gitCtx, "git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return "", ""
	}
	root := strings.TrimSpace(string(rootOut))
	if root == "" {
		return "", ""
	}
	repoName = sanitizeShortLabel(filepath.Base(root), 64)

	branchOut, err := exec.CommandContext(gitCtx, "git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err == nil {
		branch = sanitizeShortLabel(strings.TrimSpace(string(branchOut)), 64)
	}
	return repoName, branch
}

func sanitizeShortLabel(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	var b bytes.Buffer
	for _, r := range s {
		if r < 32 || r == 127 {
			continue
		}
		b.WriteRune(r)
		if b.Len() >= maxLen {
			break
		}
	}
	return b.String()
}

func probeLoopbackPort(port int, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
