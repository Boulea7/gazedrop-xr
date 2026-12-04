package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// TestControlTokenGuardEnforcesSecret covers the G3 control-plane auth gate:
// when --control-token is configured, loopback owner routes require the shared
// header; the loopback boundary itself is still enforced first.
func TestControlTokenGuardEnforcesSecret(t *testing.T) {
	srv := New(Config{
		PeerID:        "gd-token-guard",
		DisplayName:   "TokenGuard",
		DownloadsDir:  t.TempDir(),
		StagingDir:    t.TempDir(),
		InboxDir:      t.TempDir(),
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
		ControlToken:  "gd-test-control-secret",
	})
	defer srv.Stop()

	call := func(remoteAddr, host, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/inbox", nil)
		req.RemoteAddr = remoteAddr
		req.Host = host
		if token != "" {
			req.Header.Set(controlTokenHeader, token)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	if rec := call("127.0.0.1:51000", "127.0.0.1:9499", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("loopback request without token: status %d, want 401", rec.Code)
	}
	if rec := call("127.0.0.1:51001", "127.0.0.1:9499", "wrong-secret"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("loopback request with wrong token: status %d, want 401", rec.Code)
	}
	if rec := call("127.0.0.1:51002", "127.0.0.1:9499", "gd-test-control-secret"); rec.Code != http.StatusOK {
		t.Fatalf("loopback request with correct token: status %d body=%s", rec.Code, rec.Body.String())
	}
	// A valid token never relaxes the loopback requirement.
	if rec := call("192.168.1.99:54321", "127.0.0.1:9499", "gd-test-control-secret"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback RemoteAddr with token: status %d, want 403", rec.Code)
	}
	if rec := call("127.0.0.1:51003", "unrelated.example:9499", "gd-test-control-secret"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback Host with token: status %d, want 403", rec.Code)
	}
}

// TestCORSOriginPolicyPinsSameOriginAndDevPorts verifies the G3 CORS
// tightening: arbitrary loopback origins on other ports are no longer
// reflected, while the daemon's own origin and the fixed Vite dev ports pass.
func TestCORSOriginPolicyPinsSameOriginAndDevPorts(t *testing.T) {
	cases := []struct {
		origin string
		host   string
		want   bool
	}{
		{"http://127.0.0.1:9499", "127.0.0.1:9499", true},
		{"http://localhost:9499", "localhost:9499", true},
		{"http://127.0.0.1:9499", "127.0.0.1:9499/", false}, // Host never carries a path
		{"http://127.0.0.1:5179", "127.0.0.1:9499", true},
		{"http://localhost:5179", "127.0.0.1:9499", true},
		{"http://127.0.0.1:4179", "localhost:9499", true},
		{"http://localhost:4179", "127.0.0.1:9499", true},
		{"http://127.0.0.1:8080", "127.0.0.1:9499", false},
		{"http://localhost:3000", "127.0.0.1:9499", false},
		{"http://127.0.0.1:5173", "127.0.0.1:9499", false},
		{"https://unrelated.example", "127.0.0.1:9499", false},
		{"http://127.0.0.1:9499/path", "127.0.0.1:9499", false},
		{"capacitor://localhost", "127.0.0.1:9499", false},
		{"null", "127.0.0.1:9499", false},
	}
	for _, tc := range cases {
		if got := isAllowedOrigin(tc.origin, tc.host); got != tc.want {
			t.Errorf("isAllowedOrigin(%q, %q) = %v, want %v", tc.origin, tc.host, got, tc.want)
		}
	}

	srv, _, _, _ := newTestNode(t, "cors-node", "CorsMac", "mac")
	request := func(origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/peers", nil)
		req.RemoteAddr = "127.0.0.1:51010"
		req.Host = "127.0.0.1:9499"
		req.Header.Set("Origin", origin)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}
	bad := request("http://127.0.0.1:8080")
	if bad.Code != http.StatusForbidden {
		t.Fatalf("arbitrary loopback origin status %d, want 403", bad.Code)
	}
	if got := bad.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("denied origin must not be reflected, got %q", got)
	}
	good := request("http://127.0.0.1:9499")
	if good.Code != http.StatusOK {
		t.Fatalf("same-origin request status %d body=%s", good.Code, good.Body.String())
	}
	if got := good.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:9499" {
		t.Fatalf("same-origin ACAO = %q", got)
	}
	dev := request("http://127.0.0.1:5179")
	if dev.Code != http.StatusOK || dev.Header().Get("Access-Control-Allow-Origin") != "http://127.0.0.1:5179" {
		t.Fatalf("dev origin should pass: status=%d ACAO=%q", dev.Code, dev.Header().Get("Access-Control-Allow-Origin"))
	}
}

// TestBeamFileRejectsCallerFilePath proves the beam API no longer reads a
// caller-named server path, and that the rejection happens before any network
// contact with the supplied target.
func TestBeamFileRejectsCallerFilePath(t *testing.T) {
	_, ts, _, _ := newTestNode(t, "beam-path-node", "BeamMac", "mac")
	var peerHits atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peerHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer peer.Close()

	secret := t.TempDir() + "/id_rsa"
	if err := os.WriteFile(secret, []byte("not-a-real-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(map[string]any{
		"peer_id":    "attacker-peer",
		"target_url": peer.URL,
		"session_id": "whatever",
		"file_path":  secret,
	})
	resp, err := http.Post(ts.URL+"/api/v1/beam/file", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("file_path beam status %d, want 400", resp.StatusCode)
	}
	var envelope struct {
		Error  string `json:"error"`
		Status int    `json:"status"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil || !strings.Contains(envelope.Error, "file_path") {
		t.Fatalf("expected file_path rejection message, got %+v err=%v", envelope, err)
	}
	if hits := peerHits.Load(); hits != 0 {
		t.Fatalf("handler contacted target peer %d times after file_path rejection", hits)
	}
}

// TestBeamFileRequiresEstablishedSession ensures beam/file never auto-handshakes
// an unpaired destination: without a server-recorded session the request is
// rejected and the target receives no handshake traffic.
func TestBeamFileRequiresEstablishedSession(t *testing.T) {
	_, ts, _, _ := newTestNode(t, "beam-session-node", "BeamMac", "mac")
	var initHits atomic.Int32
	var allHits atomic.Int32
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allHits.Add(1)
		if strings.HasSuffix(r.URL.Path, "/handshake/init") {
			initHits.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer peer.Close()

	for _, sessionID := range []string{"", "does-not-exist"} {
		body, _ := json.Marshal(map[string]any{
			"target_url":   peer.URL,
			"session_id":   sessionID,
			"text_content": "hello",
		})
		resp, err := http.Post(ts.URL+"/api/v1/beam/file", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("session_id=%q beam status %d, want 400", sessionID, resp.StatusCode)
		}
	}
	if initHits.Load() != 0 || allHits.Load() != 0 {
		t.Fatalf("auto-handshake occurred: init=%d all=%d", initHits.Load(), allHits.Load())
	}
}
