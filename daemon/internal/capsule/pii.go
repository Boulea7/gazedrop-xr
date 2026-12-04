package capsule

import (
	"regexp"
	"strings"
)

// PIIRulesVersion identifies the L3 session/PII rule set added for Bundle v2.
const PIIRulesVersion = "gazedrop-pii-1"

// PIIPlaceholder values are category-stable so previews and reports can explain
// what was masked without revealing the original value.
const (
	PlaceholderPrivateIP = "<private-ip>"
	PlaceholderHomeDir   = "~"
	PlaceholderEmail     = "<email>"
	PlaceholderLocalHost = "<host>.local"
	PlaceholderPhone     = "<phone>"
	PlaceholderSerial    = "<serial>"
)

// PIIStats summarizes L3 hits by category.
type PIIStats struct {
	Hits       int
	Categories map[string]int
}

var (
	// IPv4 with validated octets; boundary filtering is done manually because
	// RE2 has no look-around and we must not match a prefix of a longer digit run.
	ipv4Octet          = `(?:25[0-5]|2[0-4][0-9]|1[0-9][0-9]|[1-9]?[0-9])`
	ipv4Pattern        = regexp.MustCompile(`(?:` + ipv4Octet + `\.){3}` + ipv4Octet)
	ipv6Pattern        = regexp.MustCompile(`(?i)(?:[0-9a-f]{1,4}:){2,7}[0-9a-f]{1,4}|::(?:[0-9a-f]{1,4}:)*[0-9a-f]{1,4}|[0-9a-f]{1,4}::(?:[0-9a-f]{1,4}:)*[0-9a-f]{1,4}`)
	homePathPattern    = regexp.MustCompile(`/Users/[A-Za-z0-9._-]+`)
	emailPattern       = regexp.MustCompile(`([A-Za-z0-9._%+-]+)(@[A-Za-z0-9.-]+\.[A-Za-z]{2,})`)
	localHostPattern   = regexp.MustCompile(`\b[A-Za-z0-9][A-Za-z0-9-]{0,62}\.local\b`)
	phonePattern       = regexp.MustCompile(`\b1[3-9][0-9]{9}\b`)
	serialLabelPattern = regexp.MustCompile(`(?i)(\b(?:ro\.serialno|serial(?:_?number)?|device[ _-]?serial|pico[ _-]?serial)\b\s*["']?\s*[:=]\s*["']?)([A-Za-z0-9][A-Za-z0-9._-]{5,})`)
	serialTokenPattern = regexp.MustCompile(`\bPB\d{6,}[A-Z0-9-]*\b|\bP[A-Z]?\d{8,}[A-Z0-9-]*\b`)
	remoteCredPattern  = regexp.MustCompile(`(https?://)[^/\s@]+@`)
)

func addPII(stats *PIIStats, category string, n int) {
	if n <= 0 {
		return
	}
	stats.Hits += n
	if stats.Categories == nil {
		stats.Categories = make(map[string]int)
	}
	stats.Categories[category] += n
}

// RedactPII scrubs session-specific PII: IP literals, macOS home directories,
// email local parts, .local hostnames, mobile numbers and device serials.
// It is intentionally applied to conversation/summary text only; code and
// diff members keep L1 secret scrubbing so documentation fixture addresses
// (e.g. RFC5737 192.0.2.x) are not rewritten inside source excerpts.
func RedactPII(input string) (string, PIIStats) {
	var stats PIIStats
	if input == "" {
		return "", stats
	}
	out := input

	// IPv4 uses index-based boundary filtering (RE2 has no look-around).
	out, n4 := redactIPv4(out)
	addPII(&stats, "pii_ipv4", n4)

	if n := len(ipv6Pattern.FindAllString(out, -1)); n > 0 {
		out = ipv6Pattern.ReplaceAllString(out, PlaceholderPrivateIP)
		addPII(&stats, "pii_ipv6", n)
	}
	if n := len(homePathPattern.FindAllString(out, -1)); n > 0 {
		out = homePathPattern.ReplaceAllString(out, PlaceholderHomeDir)
		addPII(&stats, "pii_home_path", n)
	}
	if n := len(emailPattern.FindAllString(out, -1)); n > 0 {
		out = emailPattern.ReplaceAllString(out, PlaceholderEmail+"${2}")
		addPII(&stats, "pii_email", n)
	}
	if n := len(localHostPattern.FindAllString(out, -1)); n > 0 {
		out = localHostPattern.ReplaceAllString(out, PlaceholderLocalHost)
		addPII(&stats, "pii_local_hostname", n)
	}
	if n := len(phonePattern.FindAllString(out, -1)); n > 0 {
		out = phonePattern.ReplaceAllString(out, PlaceholderPhone)
		addPII(&stats, "pii_phone", n)
	}
	if n := len(serialLabelPattern.FindAllString(out, -1)); n > 0 {
		out = serialLabelPattern.ReplaceAllString(out, "${1}"+PlaceholderSerial)
		addPII(&stats, "pii_serial", n)
	}
	if n := len(serialTokenPattern.FindAllString(out, -1)); n > 0 {
		out = serialTokenPattern.ReplaceAllString(out, PlaceholderSerial)
		addPII(&stats, "pii_serial", n)
	}
	return out, stats
}

// redactIPv4 performs boundary-aware replacement so a candidate embedded in a
// longer numeric/dotted run (e.g. a version or a 5-octet sequence) is left alone.
func redactIPv4(input string) (string, int) {
	matches := ipv4Pattern.FindAllStringIndex(input, -1)
	if len(matches) == 0 {
		return input, 0
	}
	var b strings.Builder
	b.Grow(len(input))
	pos := 0
	count := 0
	for _, m := range matches {
		start, end := m[0], m[1]
		if start > 0 {
			c := input[start-1]
			if c >= '0' && c <= '9' || c == '.' {
				continue
			}
		}
		if end < len(input) {
			c := input[end]
			if c >= '0' && c <= '9' || c == '.' {
				continue
			}
		}
		b.WriteString(input[pos:start])
		b.WriteString(PlaceholderPrivateIP)
		pos = end
		count++
	}
	b.WriteString(input[pos:])
	if count == 0 {
		return input, 0
	}
	return b.String(), count
}

// StripRemoteCredentials removes userinfo (often an embedded token) from git
// remote URLs, e.g. https://user:token@github.com/org/repo.git ->
// https://github.com/org/repo.git.
func StripRemoteCredentials(remote string) string {
	return remoteCredPattern.ReplaceAllString(strings.TrimSpace(remote), "${1}")
}

// ScrubSessionText applies L1 secret rules followed by L3 PII rules to
// conversation-derived text and returns aggregated category counts.
func ScrubSessionText(input string) (string, int, map[string]int, PIIStats) {
	secretClean, secretHits, secretCats := RedactTextDetailed(input)
	piiClean, pii := RedactPII(secretClean)
	return piiClean, secretHits, secretCats, pii
}

// ScrubWorkspaceText applies only L1 secret rules to git diff/status and file
// excerpts: those members are code/workspace text where IP-shaped test fixtures
// must not be rewritten.
func ScrubWorkspaceText(input string) (string, int, map[string]int) {
	return RedactTextDetailed(input)
}
