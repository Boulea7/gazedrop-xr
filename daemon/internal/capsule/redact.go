package capsule

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const RedactedPlaceholder = "[REDACTED_SECRET]"

type redactRule struct {
	re          *regexp.Regexp
	replacement string
}

var redactRules = []redactRule{
	{
		re:          regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{16,}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`),
		replacement: RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`(?i)\b(Bearer\s+)[A-Za-z0-9._~+/=-]{16,}`),
		replacement: "${1}" + RedactedPlaceholder,
	},
	{
		re:          regexp.MustCompile(`(?i)((?:api[_-]?key|secret[_-]?key|access[_-]?token|auth[_-]?token|client[_-]?secret|password|passwd|private[_-]?key|cookie)\s*[:=]\s*['"]?)([^\s'",;]{8,})`),
		replacement: "${1}" + RedactedPlaceholder,
	},
}

// RedactText scrubs potential API keys, private keys, JWTs, and secret assignments.
func RedactText(input string) (string, int) {
	if input == "" {
		return "", 0
	}
	out := input
	total := 0
	for _, rule := range redactRules {
		matches := rule.re.FindAllStringIndex(out, -1)
		if len(matches) == 0 {
			continue
		}
		total += len(matches)
		out = rule.re.ReplaceAllString(out, rule.replacement)
	}
	return out, total
}

// IsSensitiveFilename reports whether a relative path likely contains credentials or private keys.
func IsSensitiveFilename(relPath string) bool {
	norm := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(relPath), "\\", "/"))
	if norm == "" {
		return true
	}
	base := filepath.Base(norm)
	if base == ".env" || strings.HasPrefix(base, ".env.") ||
		base == "tailcat.addr" || base == ".npmrc" || base == ".netrc" ||
		base == ".pypirc" || base == "kubeconfig" || base == "credentials.json" ||
		base == "secrets.json" || base == "sessions.json" {
		return true
	}
	if strings.HasPrefix(base, "id_rsa") || strings.HasPrefix(base, "id_ed25519") || strings.HasPrefix(base, "id_ecdsa") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, part := range strings.Split(norm, "/") {
		if part == ".ssh" || part == ".gnupg" || part == ".aws" {
			return true
		}
	}
	return false
}

// SanitizeCapsule redacts secrets across all text fields and filters out sensitive key files.
func SanitizeCapsule(c *model.ContextCapsule) int {
	if c == nil {
		return 0
	}
	total := 0

	var n int
	c.Summary, n = RedactText(c.Summary)
	total += n
	c.GitDiffStat, n = RedactText(c.GitDiffStat)
	total += n
	c.PromptIntent, n = RedactText(c.PromptIntent)
	total += n

	if len(c.KeyFiles) > 0 {
		cleanFiles := make([]string, 0, len(c.KeyFiles))
		for _, f := range c.KeyFiles {
			if IsSensitiveFilename(f) {
				total++
				continue
			}
			cleanFiles = append(cleanFiles, f)
		}
		c.KeyFiles = cleanFiles
	} else {
		c.KeyFiles = []string{}
	}

	if len(c.FileExcerpts) > 0 {
		cleanExcerpts := make(map[string]string, len(c.FileExcerpts))
		for k, v := range c.FileExcerpts {
			if IsSensitiveFilename(k) {
				total++
				continue
			}
			redacted, cnt := RedactText(v)
			total += cnt
			cleanExcerpts[k] = redacted
		}
		c.FileExcerpts = cleanExcerpts
	}

	c.Redactions += total
	return total
}
