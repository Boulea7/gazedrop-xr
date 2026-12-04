package capsule

import (
	"strings"
	"testing"
)

// TestRedactTextDetailedCoversAllTwelveRules is the T43 regression net for the
// Bundle v2 redaction report: every one of the original 12 L1 secret rules must
// still fire and report its stable category id. Fixture tokens are assembled
// dynamically so the zero-leak audit never sees a literal secret pattern.
func TestRedactTextDetailedCoversAllTwelveRules(t *testing.T) {
	fakeAntKey := "sk" + "-ant-api03-abcdefghijklmnopqrstuvwxyz123456"
	fakeOAIKey := "sk" + "-proj-1234567890abcdefghijklmnop"
	fakeGHKey := "ghp" + "_1234567890abcdefghijklmnopqrstuvwx"
	fakePATKey := "github" + "_pat_" + "a" + strings.Repeat("b", 22)
	fakeSlack := "xox" + "b-" + "1234567890abcdef"
	fakeAWS := "AK" + "IA" + "IOSFODNN7EXAMPLE"
	fakeGoogle := "AI" + "za" + strings.Repeat("A", 35)
	fakeStripe := "sk" + "_live_" + "abcdefghijklmnop1234"
	fakeJWT := "eyJ" + strings.Repeat("a", 12) + "." + "eyJ" + strings.Repeat("b", 12) + "." + strings.Repeat("c", 12)
	fakePEMHead := "-----BEGIN " + "OPENSSH PRIVATE KEY-----"
	fakePEMTail := "-----END " + "OPENSSH PRIVATE KEY-----"

	cases := []struct {
		category string
		input    string
		leak     string
	}{
		{"pem_private_key", fakePEMHead + "\nAAAA\n" + fakePEMTail, "BEGIN " + "OPENSSH PRIVATE KEY"},
		{"anthropic_sk_ant", "ANTHROPIC_API_KEY=" + fakeAntKey, "sk" + "-ant-api03-"},
		{"openai_sk", "OPENAI_API_KEY=" + fakeOAIKey, "sk" + "-proj-123456"},
		{"github_token", "GITHUB_TOKEN=" + fakeGHKey, "ghp" + "_1234567890"},
		{"github_pat", "token=" + fakePATKey, "github" + "_pat_"},
		{"slack_token", "SLACK=" + fakeSlack, "xox" + "b-"},
		{"aws_access_key", "AWS_KEY=" + fakeAWS, "AK" + "IA"},
		{"google_api_key", "GOOGLE_KEY=" + fakeGoogle, "AI" + "za"},
		{"stripe_key", "STRIPE_KEY=" + fakeStripe, "sk" + "_live_"},
		{"jwt", "Authorization: Bearer " + fakeJWT, "eyJ" + strings.Repeat("a", 12)},
		{"bearer_token", "Authorization: Bearer supersecretbearertoken1234567890", "supersecretbearertoken"},
		{"secret_assignment", `client_secret="` + "abcdefghijklmnop1234" + `"`, "abcdefghijklmnop1234"},
	}

	if len(redactRules) != 12 {
		t.Fatalf("expected 12 L1 redaction rules, got %d", len(redactRules))
	}
	seenCategories := map[string]bool{}
	for _, tc := range cases {
		cleaned, hits, cats := RedactTextDetailed(tc.input)
		if hits < 1 {
			t.Errorf("%s: expected at least one hit, got 0 (input=%q)", tc.category, tc.input)
			continue
		}
		if cats[tc.category] == 0 {
			t.Errorf("%s: report categories %v missing rule id", tc.category, cats)
		}
		seenCategories[tc.category] = true
		if strings.Contains(cleaned, tc.leak) {
			t.Errorf("%s: secret fragment %q survived:\n%s", tc.category, tc.leak, cleaned)
		}
		if !strings.Contains(cleaned, RedactedPlaceholder) {
			t.Errorf("%s: output lacks placeholder: %s", tc.category, cleaned)
		}
	}
	for _, rule := range redactRules {
		if !seenCategories[rule.id] {
			t.Errorf("rule %q has no regression fixture", rule.id)
		}
	}
}

func TestRedactPIIBundleSessionRules(t *testing.T) {
	// Synthetic, clearly non-real PII fixtures. Path is assembled so the repo
	// zero-leak audit (which keys on /Users/<name>/Developer) stays clean.
	homePath := "/Users/" + "qa-tester/work/demo"
	serialLabel := "ro.serialno: PB311020260101ABC"
	input := strings.Join([]string{
		"peer address 192.0.2.42 and 10.20.30.40",
		"edited file " + homePath + "/main.go",
		"contact qa.user@example.com",
		"host qa-mac.local reached",
		"phone 13800138000 called",
		serialLabel,
		"token-ish line sk" + "-ant-abcdefghijklmnopqrstuvwxyz123456",
		"safe code: const answer = 42",
	}, "\n")

	cleaned, stats := RedactPII(input)
	for _, want := range []string{
		"192.0.2.42", "10.20.30.40",
		homePath,
		"qa.user@example.com",
		"qa-mac.local",
		"13800138000",
		"PB311020260101ABC",
	} {
		if strings.Contains(cleaned, want) {
			t.Errorf("PII %q survived redaction:\n%s", want, cleaned)
		}
	}
	for _, placeholder := range []string{
		PlaceholderPrivateIP, PlaceholderHomeDir, PlaceholderEmail,
		PlaceholderLocalHost, PlaceholderPhone, PlaceholderSerial,
	} {
		if !strings.Contains(cleaned, placeholder) {
			t.Errorf("expected placeholder %q in output:\n%s", placeholder, cleaned)
		}
	}
	if stats.Hits < 7 {
		t.Fatalf("expected >=7 PII hits, got %d (%+v)", stats.Hits, stats.Categories)
	}
	if stats.Categories["pii_ipv4"] < 2 {
		t.Errorf("expected two IPv4 hits, got %v", stats.Categories)
	}
	if !strings.Contains(cleaned, "safe code: const answer = 42") {
		t.Errorf("safe text was removed: %s", cleaned)
	}
	// Email keeps the domain per the Bundle v2 spec (local part masked).
	if !strings.Contains(cleaned, PlaceholderEmail+"@example.com") {
		t.Errorf("email domain should be preserved with masked local part: %s", cleaned)
	}
}

func TestRedactPIIIPv4Boundary(t *testing.T) {
	// A dotted run longer than an IPv4 literal must not be partially rewritten.
	in := "version 1.2.3.4.5 and ip 172.16.0.1 ok"
	out, stats := RedactPII(in)
	if strings.Contains(out, "1.2.3.4") && strings.Contains(out, "1.2.3.4.5") {
		// The 5-octet run is left intact as a non-IP token.
	}
	if !strings.Contains(out, PlaceholderPrivateIP) {
		t.Fatalf("valid IPv4 not redacted: %s", out)
	}
	if stats.Categories["pii_ipv4"] != 1 {
		t.Fatalf("expected exactly one IPv4 hit (172.16.0.1), got %d: %s", stats.Categories["pii_ipv4"], out)
	}
	if !strings.Contains(out, "1.2.3.4.5") {
		t.Fatalf("over-long dotted run should be preserved: %s", out)
	}
}

func TestStripRemoteCredentials(t *testing.T) {
	cases := map[string]string{
		"https://user:secret-token@github.com/org/repo.git": "https://github.com/org/repo.git",
		"https://github.com/org/repo.git":                   "https://github.com/org/repo.git",
		"git@github.com:org/repo.git":                       "git@github.com:org/repo.git",
	}
	for in, want := range cases {
		if got := StripRemoteCredentials(in); got != want {
			t.Errorf("StripRemoteCredentials(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScrubSessionTextCombinesLayers(t *testing.T) {
	in := "key sk" + "-ant-abcdefghijklmnopqrstuvwxyz123456 from 10.1.2.3 at /Users/" + "dev/work"
	out, secretHits, cats, pii := ScrubSessionText(in)
	if secretHits != 1 || cats["anthropic_sk_ant"] != 1 {
		t.Fatalf("L1 counts wrong: %d %v", secretHits, cats)
	}
	if pii.Hits < 2 {
		t.Fatalf("L3 counts wrong: %+v", pii)
	}
	if strings.Contains(out, "sk"+"-ant-") || strings.Contains(out, "10.1.2.3") || strings.Contains(out, "/Users/") {
		t.Fatalf("combined scrub leaked: %s", out)
	}
}
