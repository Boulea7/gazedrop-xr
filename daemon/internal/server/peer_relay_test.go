package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/transfer"
)

func relayToTestServer(t *testing.T, upstream *httptest.Server) http.Handler {
	t.Helper()
	target := upstream.Listener.Addr().String()
	listen := "127.0.0.1:24997"
	if listen == target {
		listen = "127.0.0.1:24998"
	}
	h, err := NewPeerRelay(listen, target)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestPeerRelayEndpoints(t *testing.T) {
	for _, pair := range [][2]string{
		{"127.0.0.1:24997", "127.0.0.1:24999"},
		{"[::1]:1910", "127.0.0.1:1024"},
	} {
		if _, err := NewPeerRelay(pair[0], pair[1]); err != nil {
			t.Errorf("valid loopback endpoints: %v", err)
		}
	}
	for _, bad := range []string{"", ":24997", "localhost:24997", "0.0.0.0:24997", "[::]:24997", "192.0.2.1:24997", "127.0.0.1:80", "127.0.0.1:0", "127.0.0.1:65536", "[::1%zone]:24997", "http://127.0.0.1:24997"} {
		if _, err := NewPeerRelay(bad, "127.0.0.1:24999"); err == nil {
			t.Errorf("accepted listen address %q", bad)
		}
		if _, err := NewPeerRelay("127.0.0.1:24999", bad); err == nil {
			t.Errorf("accepted upstream address %q", bad)
		}
	}
	for _, same := range []string{"127.0.0.1:24997", "[::ffff:127.0.0.1]:24997"} {
		if _, err := NewPeerRelay("127.0.0.1:24997", same); err == nil {
			t.Error("accepted a forwarding loop")
		}
	}
}

func TestPeerRelayRoutePolicy(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Host != "peer.gazedrop.invalid" {
			t.Error("upstream received owner Host")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, "{}")
	}))
	defer up.Close()
	relay := relayToTestServer(t, up)
	for _, test := range []struct {
		method, path string
		allow        bool
	}{
		{"GET", "/api/v1/self", true}, {"GET", "/api/v1/health", true},
		{"POST", "/api/v1/handshake/init", true}, {"POST", "/api/v1/handshake/confirm", true},
		{"POST", "/api/v1/transfers/init", true}, {"POST", "/api/v1/transfers/upload", true},
		{"PUT", "/api/v1/transfers/Gd_x-1/chunk?offset=0", true},
		{"POST", "/api/v1/transfers/Gd_x-1/complete", true}, {"GET", "/api/v1/transfers/Gd_x-1/receipt", true},
		{"GET", "/", false}, {"GET", "/ws", false}, {"GET", "/api/v1/peers", false},
		{"POST", "/api/v1/peers/announce", false}, {"GET", "/api/v1/gaze/sessions", false},
		{"POST", "/api/v1/capsules/receive", false}, {"GET", "/api/v1/inbox", false},
		{"POST", "/api/v1/inbox/x/approve", false}, {"GET", "/api/v1/transfers/x/download", false},
		{"POST", "/api/v1/beam/file", false}, {"POST", "/api/v1/scan/analyze", false},
		{"PUT", "/api/v1/self", false}, {"GET", "/api/v1/handshake/init", false},
		{"OPTIONS", "/api/v1/self", false}, {"HEAD", "/api/v1/health", false},
		{"GET", "/api/v1/self/", false}, {"GET", "/api/v1//self", false},
		{"GET", "/api/v1/x/../self", false}, {"GET", "/api/v1/%73elf", false},
		{"GET", "/api/v1/transfers/a%2Fb/receipt", false}, {"GET", "/api/v1/self?", false},
		{"GET", "http://example.invalid/api/v1/self", false},
		{"PUT", "/api/v1/transfers/x/chunk?offset=-1", false}, {"POST", "/api/v1/transfers/x/chunk?offset=0", false},
		{"PUT", "/api/v1/transfers/x/chunk?offset=0&offset=1", false},
		{"PUT", "/api/v1/transfers/x/chunk?offset=%31", false}, {"PUT", "/api/v1/transfers/x/chunk", false},
		{"GET", "/api/v1/transfers/x/receipt?next=other", false},
	} {
		before := calls.Load()
		r := httptest.NewRequest(test.method, test.path, nil)
		r.Host, r.RemoteAddr = "127.0.0.1:24997", "127.0.0.1:20000"
		w := httptest.NewRecorder()
		relay.ServeHTTP(w, r)
		if (w.Code == http.StatusOK) != test.allow || (calls.Load() > before) != test.allow {
			t.Errorf("%s %s status %d, forwarded %t", test.method, test.path, w.Code, calls.Load() > before)
		}
	}
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.RemoteAddr = "192.0.2.1:10000" },
		func(r *http.Request) { r.Host = "example.invalid" },
		func(r *http.Request) { r.Header.Set("Origin", "http://localhost") },
		func(r *http.Request) { r.Header.Set("Upgrade", "websocket") },
		func(r *http.Request) { r.Header.Add("Authorization", "one"); r.Header.Add("Authorization", "two") },
	} {
		before := calls.Load()
		r := httptest.NewRequest("GET", "/api/v1/self", nil)
		r.Host, r.RemoteAddr = "127.0.0.1:24997", "127.0.0.1:20000"
		change(r)
		w := httptest.NewRecorder()
		relay.ServeHTTP(w, r)
		if w.Code < 400 || calls.Load() != before {
			t.Error("invalid request reached upstream")
		}
	}
}

func TestPeerRelayStreamsOnlyPeerHeaders(t *testing.T) {
	first := bytes.Repeat([]byte{0, 127, 255, 13}, 512)
	last := []byte{255, 0, 32}
	firstReceived := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "peer.gazedrop.invalid" || r.URL.Path != "/api/v1/transfers/upload" ||
			len(r.Header.Values("Authorization")) != 1 || r.Header.Get("Authorization") != "Bearer synthetic" ||
			r.Header.Get("X-GazeDrop-Session") != "session" || r.Header.Get("X-GazeDrop-Filename-UTF8") != "%E6%9C%88.bin" ||
			r.ContentLength != int64(len(first)+len(last)) {
			t.Error("peer metadata or fixed host changed")
		}
		for _, key := range []string{"Forwarded", "X-Forwarded-Host", "X-Forwarded-For", "X-Forwarded-Proto", "Cookie", "X-GazeDrop-Control-Token", "Proxy-Authorization"} {
			if r.Header.Get(key) != "" {
				t.Errorf("forwarded %s", key)
			}
		}
		buf := make([]byte, len(first))
		_, err := io.ReadFull(r.Body, buf)
		if err != nil || !bytes.Equal(buf, first) {
			t.Error("first binary block changed")
		}
		close(firstReceived)
		rest, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(rest, last) {
			t.Error("last binary block changed")
		}
		w.Header().Set("Location", "/private")
		w.Header().Set("X-GazeDrop-Token", "synthetic")
		w.WriteHeader(http.StatusEarlyHints)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Trailer", "X-GazeDrop-Session")
		w.Header().Set("Set-Cookie", "private=synthetic")
		w.Header().Set("Authorization", "synthetic")
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "{}")
		w.Header().Set("X-GazeDrop-Session", "synthetic")
	}))
	defer up.Close()
	tunnel := httptest.NewServer(relayToTestServer(t, up))
	defer tunnel.Close()
	reader, writer := io.Pipe()
	defer writer.Close()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, tunnel.URL+"/api/v1/transfers/upload", reader)
	if err != nil {
		t.Fatal(err)
	}
	r.ContentLength = int64(len(first) + len(last))
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("Authorization", "Bearer synthetic")
	r.Header.Set("X-GazeDrop-Session", "session")
	r.Header.Set("X-GazeDrop-Filename-UTF8", "%E6%9C%88.bin")
	for _, key := range []string{"Forwarded", "X-Forwarded-Host", "X-Forwarded-For", "X-Forwarded-Proto", "Cookie", "X-GazeDrop-Control-Token", "Proxy-Authorization"} {
		r.Header.Set(key, "synthetic")
	}
	trace := &httptrace.ClientTrace{Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
		t.Errorf("unexpected upstream interim response %d", code)
		return nil
	}}
	r = r.WithContext(httptrace.WithClientTrace(r.Context(), trace))
	client := &http.Client{Timeout: 8 * time.Second}
	done := make(chan error, 1)
	go func() {
		resp, err := client.Do(r)
		if err == nil {
			content, readErr := io.ReadAll(resp.Body)
			resp.Body.Close()
			if readErr != nil || string(content) != "{}" || resp.StatusCode != http.StatusCreated {
				t.Error("missing complete JSON receipt")
			}
			for _, key := range []string{"Location", "Set-Cookie", "Authorization", "X-GazeDrop-Token", "X-GazeDrop-Session"} {
				if resp.Header.Get(key) != "" || resp.Trailer.Get(key) != "" {
					t.Errorf("returned %s", key)
				}
			}
		}
		done <- err
	}()
	if _, err := writer.Write(first); err != nil {
		t.Fatal(err)
	}
	select {
	case <-firstReceived:
	case <-time.After(5 * time.Second):
		writer.CloseWithError(io.ErrClosedPipe)
		<-done
		t.Fatal("relay waited for the complete upload before forwarding the first block")
	}
	if _, err := writer.Write(last); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestPeerRelayRejectsRedirectOrNonProtocolResponse(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusOK} {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Location", "/private")
			w.WriteHeader(status)
			io.WriteString(w, "private")
		}))
		relay := relayToTestServer(t, up)
		r := httptest.NewRequest("GET", "/api/v1/self", nil)
		r.Host, r.RemoteAddr = "127.0.0.1:24997", "127.0.0.1:20000"
		w := httptest.NewRecorder()
		relay.ServeHTTP(w, r)
		up.Close()
		if w.Code != http.StatusBadGateway || w.Header().Get("Location") != "" || strings.Contains(w.Body.String(), "private") {
			t.Fatal("non-protocol response leaked")
		}
	}
}

func TestPeerRelayPairsAndTransfersWithOwnerDecision(t *testing.T) {
	sender, _, _, _ := newTestNode(t, "test-headset", "Headset", "pico-space-pro")
	receiver, upstream, downloads, _ := newTestNode(t, "test-mac", "Mac", "mac")
	tunnel := httptest.NewServer(relayToTestServer(t, upstream))
	defer tunnel.Close()
	for _, path := range []string{"/api/v1/health", "/api/v1/self"} {
		resp, err := tunnel.Client().Get(tunnel.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		err = json.NewDecoder(resp.Body).Decode(&fields)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("peer discovery %s failed", path)
		}
		if path == "/api/v1/health" && (len(fields) != 3 || string(fields["status"]) != "\"ok\"") {
			t.Error("owner health details returned")
		}
		if path == "/api/v1/self" && (string(fields["peer_id"]) != "\"test-mac\"" || string(fields["active_agents"]) != "null") {
			t.Error("wrong public identity")
		}
	}
	s, err := sender.Handshake.InitiateWithPeer(t.Context(), tunnel.URL, sender.Registry.Self(), 900, true)
	if err != nil || s.Status != "locked" || s.PeerID != "test-mac" {
		t.Fatalf("relay pairing failed: %v", err)
	}
	remote, ok := receiver.Handshake.Get(s.SessionID)
	if !ok || s.Sigil != remote.Sigil {
		t.Fatal("failed to match both pairing codes")
	}
	want := []byte{0, 225, 23, 222}
	const filename = "月球.bin"
	rec, err := sender.Transfer.SendFile(t.Context(), transfer.SendParams{
		TargetURL: tunnel.URL, PeerID: s.PeerID, SessionID: s.SessionID, SessionToken: s.SessionToken, Sigil: s.Sigil,
		Sender: sender.Registry.Self(), Filename: filename, Kind: "file", Content: want,
	})
	if err != nil || rec.Status != "pending_approval" || !rec.SHA256Verified {
		t.Fatalf("paired relay upload failed: %v", err)
	}
	dest := filepath.Join(downloads, filename)
	if _, err = os.Stat(dest); !os.IsNotExist(err) {
		t.Error("file saved before local approval")
	}
	items := receiver.Inbox.List("pending_approval")
	if len(items) != 1 || items[0].Transfer == nil || items[0].Transfer.Filename != filename {
		t.Fatal("incorrect consent item")
	}
	if _, err = receiver.Inbox.Approve(t.Context(), items[0].ID, capsule.ApproveOptions{Action: "save"}); err != nil {
		t.Fatal(err)
	}
	decision, err := sender.Transfer.RefreshReceipt(t.Context(), rec, s)
	if err != nil || decision.Status != "completed" || decision.SavedPath != "" {
		t.Fatalf("paired decision unavailable: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, want) {
		t.Error("approved file bytes changed")
	}
}
