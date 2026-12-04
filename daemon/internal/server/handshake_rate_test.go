package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/handshake"
)

// TestHandshakeInitRateLimitedPerIP verifies the T41 flood gate: after the
// per-IP quota is consumed, /handshake/init returns 429 before doing any
// JSON decode or X25519 key generation, and other IPs keep their own quota.
func TestHandshakeInitRateLimitedPerIP(t *testing.T) {
	srv := New(Config{
		PeerID:           "gd-rate-node",
		DisplayName:      "RateMac",
		DeviceKind:       "mac",
		DownloadsDir:     t.TempDir(),
		StagingDir:       t.TempDir(),
		InboxDir:         t.TempDir(),
		DisableMDNS:      true,
		DisableScan:      true,
		DisableNotify:    true,
		HandshakeLimiter: handshake.NewRateLimiter(2, time.Minute),
	})
	defer srv.Stop()

	postInit := func(remoteAddr string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/handshake/init", nil)
		req.RemoteAddr = remoteAddr
		req.Host = "127.0.0.1:9499"
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	// Empty bodies pass the limiter but fail JSON decoding with 400; the quota
	// is consumed by the allowance decision.
	if code := postInit("203.0.113.7:5000"); code != http.StatusBadRequest {
		t.Fatalf("first init status %d, want 400 (decode failure after rate allow)", code)
	}
	if code := postInit("203.0.113.7:5001"); code != http.StatusBadRequest {
		t.Fatalf("second init status %d, want 400", code)
	}
	if code := postInit("203.0.113.7:5002"); code != http.StatusTooManyRequests {
		t.Fatalf("third init status %d, want 429", code)
	}
	if code := postInit("203.0.113.7:5003"); code != http.StatusTooManyRequests {
		t.Fatalf("fourth init status %d, want 429", code)
	}
	// A different source IP is independently quotaed.
	if code := postInit("203.0.113.8:5000"); code != http.StatusBadRequest {
		t.Fatalf("other IP init status %d, want 400 not rate-limited", code)
	}
}

// TestSelfEndpointMinimizesLANFace verifies T41 health/self minimization:
// non-loopback callers receive the privacy-default display name and no OS
// hostname or local agent activity, while the loopback owner face keeps the
// full identity.
func TestSelfEndpointMinimizesLANFace(t *testing.T) {
	srv := New(Config{
		PeerID:        "gd-self-privacy",
		DeviceKind:    "mac",
		DownloadsDir:  t.TempDir(),
		StagingDir:    t.TempDir(),
		InboxDir:      t.TempDir(),
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
	})
	defer srv.Stop()

	getSelf := func(remoteAddr, host string) map[string]any {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/self", nil)
		req.RemoteAddr = remoteAddr
		req.Host = host
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("self status %d body=%s", rec.Code, rec.Body.String())
		}
		var card map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
			t.Fatal(err)
		}
		return card
	}

	lan := getSelf("192.0.2.5:4000", "192.0.2.1:9499")
	if lan["peer_id"] != "gd-self-privacy" {
		t.Fatalf("LAN self must keep peer_id for receipt peer-match: %v", lan["peer_id"])
	}
	name, _ := lan["display_name"].(string)
	if name == "" || !containsPrefix(name, "GazeDrop Mac-") {
		t.Fatalf("LAN self display_name must be the privacy default, got %q", name)
	}
	if h, ok := lan["hostname"].(string); ok && h != "" {
		t.Fatalf("LAN self must not expose OS hostname, got %q", h)
	}
	if agents, ok := lan["active_agents"].([]any); ok && len(agents) != 0 {
		t.Fatal("LAN self must not expose active agents")
	}
	if raw, exists := lan["active_agents"]; exists && raw != nil {
		t.Fatalf("LAN self active_agents must be null/empty, got %v", raw)
	}
	caps, _ := lan["capabilities"].([]any)
	if len(caps) == 0 {
		t.Fatal("LAN self must still advertise capabilities")
	}

	owner := getSelf("127.0.0.1:4001", "127.0.0.1:9499")
	if h, _ := owner["hostname"].(string); h == "" {
		t.Fatal("loopback owner self should retain the local hostname")
	}
}

func containsPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}
