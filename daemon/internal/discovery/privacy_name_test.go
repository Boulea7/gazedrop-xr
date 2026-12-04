package discovery

import (
	"os"
	"strings"
	"testing"
)

func TestPrivacyDisplayNameShapeAndStability(t *testing.T) {
	cases := []struct {
		kind   string
		peerID string
		want   string
	}{
		{"mac", "gd-abc123", "GazeDrop Mac-"},
		{"pico-space-pro", "gd-pico-9a1b", "GazeDrop PICO-"},
		{"linux", "gd-lnx", "GazeDrop Linux-"},
		{"windows", "gd-win", "GazeDrop Windows-"},
		{"", "gd-x", "GazeDrop Device-"},
	}
	for _, tc := range cases {
		got := PrivacyDisplayName(tc.kind, tc.peerID)
		if !strings.HasPrefix(got, tc.want) {
			t.Errorf("PrivacyDisplayName(%q,%q) = %q, want prefix %q", tc.kind, tc.peerID, got, tc.want)
		}
		suffix := strings.TrimPrefix(got, tc.want)
		if len(suffix) != 4 || strings.ToUpper(suffix) != suffix {
			t.Errorf("suffix %q must be 4 uppercase hex chars", suffix)
		}
		if again := PrivacyDisplayName(tc.kind, tc.peerID); again != got {
			t.Errorf("privacy name not stable: %q vs %q", got, again)
		}
		if !IsPrivacyDefaultName(got, tc.kind, tc.peerID) {
			t.Errorf("IsPrivacyDefaultName did not recognize %q", got)
		}
	}
	// Different peer IDs must get different suffixes (distinguishable devices).
	if PrivacyDisplayName("mac", "gd-one") == PrivacyDisplayName("mac", "gd-two") {
		t.Fatal("distinct peer IDs produced the same privacy display name")
	}
}

// TestRegistryDefaultDisplayNameMasksHostname is the T41 privacy regression:
// with no explicit --name, the advertised default must not embed the OS
// hostname, which on a personal machine can contain the owner's name or org.
func TestRegistryDefaultDisplayNameMasksHostname(t *testing.T) {
	rawHost, err := os.Hostname()
	if err != nil {
		t.Skipf("os.Hostname unavailable: %v", err)
	}
	reg := NewRegistry(Options{
		PeerID:      "gd-privacy-test",
		DeviceKind:  "mac",
		DisableMDNS: true,
		DisableScan: true,
		PeerTTL:     defaultPeerTTL,
	})
	self := reg.Self()
	if !IsPrivacyDefaultName(self.DisplayName, "mac", "gd-privacy-test") {
		t.Fatalf("default DisplayName %q is not the privacy form", self.DisplayName)
	}
	// The raw OS hostname (and its common separators) must not appear in the
	// human-visible broadcast name.
	hostTokens := strings.FieldsFunc(strings.ToLower(rawHost), func(r rune) bool {
		return r == '-' || r == '.' || r == '_' || r == ' '
	})
	for _, token := range hostTokens {
		if len(token) >= 3 && strings.Contains(strings.ToLower(self.DisplayName), token) {
			t.Fatalf("default display name %q leaks hostname token %q from %q", self.DisplayName, token, rawHost)
		}
	}
	txt := EncodeTXT(self)
	var nameRecord string
	for _, kv := range txt {
		if strings.HasPrefix(kv, "name=") {
			nameRecord = strings.TrimPrefix(kv, "name=")
		}
	}
	if nameRecord != self.DisplayName {
		t.Fatalf("TXT name=%q does not match self DisplayName %q", nameRecord, self.DisplayName)
	}
	if strings.Contains(strings.ToLower(nameRecord), strings.ToLower(strings.TrimSuffix(rawHost, ".local"))) {
		t.Fatalf("mDNS TXT name leaks raw hostname %q", rawHost)
	}
}

// TestRegistryKeepsExplicitDisplayName ensures an owner-chosen --name is not
// replaced by the privacy default (informed choice wins).
func TestRegistryKeepsExplicitDisplayName(t *testing.T) {
	reg := NewRegistry(Options{
		PeerID:      "gd-explicit-name",
		DisplayName: "  My Studio Mac  ",
		DeviceKind:  "mac",
		DisableMDNS: true,
		DisableScan: true,
		PeerTTL:     defaultPeerTTL,
	})
	if got := reg.Self().DisplayName; got != "  My Studio Mac  " {
		t.Fatalf("explicit DisplayName must be preserved verbatim, got %q", got)
	}
}
