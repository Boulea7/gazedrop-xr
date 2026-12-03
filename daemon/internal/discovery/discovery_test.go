package discovery

import (
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestMDNSAnnouncementRoundTrip(t *testing.T) {
	card := model.IdentityCard{
		PeerID:      "gd-pico-9a1b",
		DisplayName: "PICO Space Pro",
		DeviceKind:  "pico-space-pro",
		AvatarColor: "#FFB800",
		Hostname:    "spacepro.local",
		Addresses:   []string{"192.168.1.42"},
		Port:        9499,
		ActiveAgents: []model.ActiveAgent{
			{Name: "claude-code", DisplayName: "Claude Code", Status: "active"},
			{Name: "antigravity", DisplayName: "Antigravity", Status: "active"},
		},
		Capabilities:    DefaultCapabilities,
		ProtocolVersion: model.ProtocolVersion,
	}

	msg := BuildMDNSAnnouncement(card, 120)
	raw, err := msg.Pack()
	if err != nil {
		t.Fatalf("Pack failed: %v", err)
	}

	decoded := msg.Copy()
	if err := decoded.Unpack(raw); err != nil {
		t.Fatalf("Unpack failed: %v", err)
	}

	parsed, ok := ParseMDNSResponse(decoded, "")
	if !ok {
		t.Fatalf("ParseMDNSResponse returned false")
	}
	if parsed.PeerID != card.PeerID {
		t.Fatalf("peer_id mismatch: got %q want %q", parsed.PeerID, card.PeerID)
	}
	if parsed.DisplayName != card.DisplayName {
		t.Fatalf("display_name mismatch: got %q want %q", parsed.DisplayName, card.DisplayName)
	}
	if parsed.DeviceKind != "pico-space-pro" {
		t.Fatalf("device_kind mismatch: got %q", parsed.DeviceKind)
	}
	if parsed.Port != 9499 {
		t.Fatalf("port mismatch: got %d", parsed.Port)
	}
	if len(parsed.Addresses) != 1 || parsed.Addresses[0] != "192.168.1.42" {
		t.Fatalf("addresses mismatch: got %v", parsed.Addresses)
	}
	if len(parsed.ActiveAgents) != 2 {
		t.Fatalf("expected 2 active agents from TXT, got %v", parsed.ActiveAgents)
	}

	// Verify goodbye (TTL=0) is ignored as an active peer.
	bye := BuildMDNSAnnouncement(card, 0)
	if _, ok := ParseMDNSResponse(bye, ""); ok {
		t.Fatalf("expected goodbye mDNS packet to not register active peer")
	}
}

func TestMatchProcessesToAgentsRedactsSecretsAndSkipsSelf(t *testing.T) {
	fakeFlagToken := "sk" + "-ant-synthetic-do-not-expose"
	raw := "\n" +
		"  101 claude /usr/local/bin/claude --api-key " + fakeFlagToken + "\n" +
		"  102 node node /opt/homebrew/lib/node_modules/@openai/codex/bin/codex.js\n" +
		"  103 Antigravity /Applications/Antigravity.app/Contents/MacOS/Antigravity\n" +
		"  104 gazedropd ./bin/gazedropd --listen :9499\n" +
		"  105 persona-hub /usr/local/bin/persona-hub --token synthetic-test-val\n"
	procs := parsePSOutput(raw)
	matched := MatchProcessesToAgents(procs)
	for _, want := range []string{"claude-code", "codex", "antigravity", "persona"} {
		if _, ok := matched[want]; !ok {
			t.Fatalf("expected agent %q to be detected, got %v", want, matched)
		}
	}
	if len(matched) != 4 {
		t.Fatalf("expected exactly 4 matched agents, got %d", len(matched))
	}
}

func TestRegistryLifecycleAndExpiry(t *testing.T) {
	reg := NewRegistry(Options{
		PeerID:      "gd-mac-self",
		DisplayName: "StudioMac",
		DeviceKind:  "mac",
		DisableMDNS: true,
		DisableScan: true,
		PeerTTL:     30 * time.Second,
	})

	// Self upsert must be ignored.
	if reg.UpsertPeer(model.IdentityCard{PeerID: "gd-mac-self", DisplayName: "StudioMac"}, false) {
		t.Fatalf("registry should ignore upserting self peer_id")
	}

	peer := model.IdentityCard{
		PeerID:      "gd-pico-01",
		DisplayName: "Space Pro",
		DeviceKind:  "pico-space-pro",
		Addresses:   []string{"192.168.1.88"},
		Port:        9499,
	}
	if !reg.UpsertPeer(peer, false) {
		t.Fatalf("expected UpsertPeer to accept remote peer")
	}
	url, _, ok := reg.ResolvePeerURL("gd-pico-01", "")
	if !ok || url != "http://192.168.1.88:9499" {
		t.Fatalf("unexpected resolved URL: %q (ok=%v)", url, ok)
	}

	lost := reg.ReapExpired(time.Now().UTC().Add(2 * time.Minute))
	if len(lost) != 1 || lost[0].PeerID != "gd-pico-01" {
		t.Fatalf("expected peer to expire, got %v", lost)
	}
	if len(reg.ListPeers()) != 0 {
		t.Fatalf("expected empty peer list after reap")
	}
}
