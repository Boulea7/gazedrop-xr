package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/handshake"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const manualID = "10000000-0000-4000-8000-000000000009"

func postExcerptBytes(sess, id, summary string) []byte {
	raw, _ := json.Marshal(map[string]any{"kind": "text_excerpt", "session_id": sess, "capsule": map[string]string{"id": id, "summary": summary}})
	return raw
}
func textRequest(m, base, path string, pair model.GazeSession, id string, body []byte) *http.Request {
	req, _ := http.NewRequest(m, base+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GazeDrop-Session", pair.SessionID)
	req.Header.Set("Authorization", "Bearer "+pair.SessionToken)
	if id != "" {
		req.Header.Set(capsuleIDHeader, id)
	}
	return req
}
func textCall(t *testing.T, client *http.Client, r *http.Request, want int) []byte {
	t.Helper()
	res, err := client.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d", r.Method, r.URL.Path, res.StatusCode, want)
	}
	return raw
}
func assertTextReceipt(t *testing.T, b []byte, expected capsule.TextReceipt) capsule.TextReceipt {
	t.Helper()
	var result capsule.TextReceipt
	var fields map[string]any
	if json.Unmarshal(b, &result) != nil || json.Unmarshal(b, &fields) != nil || len(fields) != 5 || result.ID == "" {
		t.Fatal("nonminimal receipt")
	}
	if expected.ID == "" {
		expected.ID = result.ID
	}
	if result != expected {
		t.Fatal("receipt association or status changed")
	}
	return result
}

func TestTextExcerptPairedLimitedRelay(t *testing.T) {
	sender, _, _, _ := newTestNode(t, "synthetic-source", "Source", "pico-space-pro")
	receiver, up, _, dir := newTestNode(t, "synthetic-dest", "Receiver", "mac")
	tunnel := httptest.NewUnstartedServer(nil)
	h, err := NewPeerRelay(tunnel.Listener.Addr().String(), up.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	tunnel.Config.Handler = h
	tunnel.Start()
	t.Cleanup(tunnel.Close)
	client := tunnel.Client()
	pair := func() model.GazeSession {
		p, err := sender.Handshake.InitiateWithPeer(t.Context(), tunnel.URL, sender.Registry.Self(), 900, true)
		if err != nil || p.Status != "locked" {
			t.Fatalf("pair: %v", err)
		}
		return p
	}
	first := pair()
	confirm, _ := receiver.Handshake.Get(first.SessionID)
	if confirm.Sigil != first.Sigil {
		t.Fatal("pairing code differs")
	}
	const selected = "  产品草稿\r\n🟦 明天确认。  "
	send := func(s model.GazeSession, raw []byte, code int) []byte {
		return textCall(t, client, textRequest("POST", tunnel.URL, textExcerptPath, s, "", raw), code)
	}
	get := func(s model.GazeSession, item, id string, code int) []byte {
		return textCall(t, client, textRequest("GET", tunnel.URL, "/api/v1/capsules/"+item+"/receipt", s, id, nil), code)
	}
	decide := func(id, path, payload string, code int) []byte {
		req, _ := http.NewRequest("POST", up.URL+"/api/v1/inbox/"+id+"/"+path, strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		return textCall(t, up.Client(), req, code)
	}
	pending := capsule.TextReceipt{Kind: "capsule", CapsuleID: manualID, SessionID: first.SessionID, Status: "pending_approval"}
	raw := postExcerptBytes(first.SessionID, manualID, selected)
	pending = assertTextReceipt(t, send(first, raw, 202), pending)
	assertTextReceipt(t, get(first, pending.ID, manualID, 200), pending)
	item, _ := receiver.Inbox.Get(pending.ID)
	if item.Purpose != "text_excerpt" || item.Sender.PeerID != "synthetic-source" || item.Capsule.Summary != selected || item.CapsuleID != manualID {
		t.Fatal("owner view lacks authenticated preview")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) > 0 {
		t.Fatal("persisted before approval")
	}
	send(first, raw, 409)
	get(first, pending.ID, "wrong", 404)
	get(first, pending.ID, "", 404)
	other := pair()
	get(other, pending.ID, manualID, 404)
	get(first, "missing", manualID, 404)
	bad := first
	bad.SessionToken = "wrong"
	get(bad, pending.ID, manualID, 401)
	decide(pending.ID, "approve", `{"action":"dispatch"}`, 403)
	decide(pending.ID, "approve", `{"action":"save","target_agent":"auto"}`, 403)
	decide(pending.ID, "approve", `{}`, 403)
	decide(pending.ID, "approve", `{"action":"save","target_agent":4}`, 400)
	decide(pending.ID, "approve", `{"action":"save"} {}`, 400)
	assertTextReceipt(t, get(first, pending.ID, manualID, 200), pending)
	decide(pending.ID, "approve", `{"action":"save"}`, 200)
	pending.Status = "saved"
	assertTextReceipt(t, get(first, pending.ID, manualID, 200), pending)
	file := filepath.Join(dir, pending.ID+".txt")
	data, err := os.ReadFile(file)
	info, serr := os.Stat(file)
	if err != nil || string(data) != selected || serr != nil || info.Mode().Perm() != 0600 {
		t.Fatal("selected bytes or save permission mismatch")
	}
	decide(pending.ID, "reject", `{}`, 400)
	id2 := "20000000-0000-4000-8000-000000000009"
	rejected := assertTextReceipt(t, send(first, postExcerptBytes(first.SessionID, id2, selected), 202), capsule.TextReceipt{CapsuleID: id2, SessionID: first.SessionID, Kind: "capsule", Status: "pending_approval"})
	decide(rejected.ID, "reject", `{}`, 200)
	rejected.Status = "rejected"
	assertTextReceipt(t, get(first, rejected.ID, id2, 200), rejected)
	local, _ := receiver.Inbox.Get(rejected.ID)
	if local.Capsule != nil || local.Purpose != "text_excerpt" || local.CapsuleID != id2 {
		t.Fatal("rejected body survives or owner association lost")
	}
	if _, err = os.Stat(filepath.Join(dir, rejected.ID+".txt")); !os.IsNotExist(err) {
		t.Fatal("rejected file saved")
	}
	send(other, postExcerptBytes(other.SessionID, id2, selected), 409)
	textCall(t, client, textRequest("POST", tunnel.URL, "/api/v1/capsules/receive", first, "", raw), 404)
	textCall(t, client, textRequest("GET", tunnel.URL, "/api/v1/inbox", first, "", nil), 404)
	receiver.Handshake.Revoke(first.SessionID)
	get(first, pending.ID, manualID, 401)
}

type localTextTransport struct{ receiver http.Handler }

func (h localTextTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := req.Clone(req.Context())
	r.RemoteAddr = "127.0.0.1:37483"
	w := httptest.NewRecorder()
	h.receiver.ServeHTTP(w, r)
	return w.Result(), nil
}
func TestTextReceiptExpiresWithPairing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dst := New(Config{PeerID: "fixture-destination", InboxDir: t.TempDir(), DisableMDNS: true, DisableScan: true, DisableNotify: true})
		cli := &http.Client{Transport: localTextTransport{dst.Handler()}}
		sender := handshake.NewManager(cli)
		peer := model.IdentityCard{PeerID: "fixture-source", DisplayName: "Fixture", DeviceKind: "mac"}
		pair, err := sender.InitiateWithPeer(t.Context(), "http://fixture.invalid", peer, 30, true)
		if err != nil {
			t.Fatal("pair creation failed", err)
		}
		raw := textCall(t, cli, textRequest("POST", "http://fixture.invalid", textExcerptPath, pair, "", postExcerptBytes(pair.SessionID, manualID, "fixture")), 202)
		var r capsule.TextReceipt
		json.Unmarshal(raw, &r)
		time.Sleep(31 * time.Second)
		textCall(t, cli, textRequest("GET", "http://fixture.invalid", "/api/v1/capsules/"+r.ID+"/receipt", pair, manualID, nil), 401)
	})
}

func TestExcerptCapabilityAndPrivateRelay(t *testing.T) {
	_, up, _, _ := newTestNode(t, "test-capability", "Test Mac", "mac")
	relay := httptest.NewServer(relayToTestServer(t, up))
	defer relay.Close()
	res, err := relay.Client().Get(relay.URL + "/api/v1/self")
	if err != nil {
		t.Fatal(err)
	}
	var card model.IdentityCard
	err = json.NewDecoder(res.Body).Decode(&card)
	res.Body.Close()
	if err != nil || card.PeerID != "test-capability" || !slices.Contains(card.Capabilities, capsule.TextExcerptKind) || len(card.ActiveAgents) != 0 {
		t.Fatal("missing advertised excerpt support or private identity data exposed")
	}
	var calls atomic.Int32
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/self" {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"peer_id":"legacy","capabilities":["context_capsule"],"active_agents":[{"name":"private"}],"private_path":"not_public"}`)
			return
		}
		calls.Add(1)
		http.Error(w, "unexpected upstream diagnostic", 404)
	}))
	defer old.Close()
	oldRelay := httptest.NewServer(relayToTestServer(t, old))
	defer oldRelay.Close()
	resp, err := oldRelay.Client().Get(oldRelay.URL + "/api/v1/self")
	if err != nil {
		t.Fatal(err)
	}
	public, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if bytes.Contains(public, []byte("private")) || bytes.Contains(public, []byte("text_excerpt")) || !bytes.Contains(public, []byte("context_capsule")) {
		t.Fatal("legacy relay manufactured capabilities or disclosed local information")
	}
	if calls.Load() != 0 {
		t.Fatal("discovery transmitted content")
	}
	s := model.GazeSession{SessionID: "sid", SessionToken: "test-only"}
	raw := postExcerptBytes(s.SessionID, manualID, "sample")
	invalid := bytes.Replace(raw, []byte(`"summary":`), []byte(`"prompt_intent":"private","summary":`), 1)
	textCall(t, oldRelay.Client(), textRequest("POST", oldRelay.URL, textExcerptPath, s, "", invalid), 400)
	textCall(t, oldRelay.Client(), textRequest("POST", oldRelay.URL, textExcerptPath, s, "", bytes.Repeat([]byte{' '}, capsule.MaxExcerptBody+1)), 413)
	textCall(t, oldRelay.Client(), textRequest("POST", oldRelay.URL, "/api/v1/capsules/receive", s, "", raw), 404)
	if calls.Load() != 0 {
		t.Fatal("relay forwarded an invalid or general-purpose capsule")
	}
	answer := textCall(t, oldRelay.Client(), textRequest("POST", oldRelay.URL, textExcerptPath, s, "", raw), 404)
	if calls.Load() != 1 || bytes.Contains(answer, []byte("unexpected upstream diagnostic")) {
		t.Fatal("legacy 404 leaked private error or retried another endpoint")
	}
}
