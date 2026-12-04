package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/scan"
	"github.com/gorilla/websocket"
)

func newTestNode(t *testing.T, peerID, name, kind string) (*Server, *httptest.Server, string, string) {
	t.Helper()
	tmp := t.TempDir()
	downloads := filepath.Join(tmp, "Downloads", "GazeDrop")
	staging := filepath.Join(tmp, "staging")
	inbox := filepath.Join(tmp, "inbox")

	srv := New(Config{
		PeerID:        peerID,
		DisplayName:   name,
		DeviceKind:    kind,
		DownloadsDir:  downloads,
		StagingDir:    staging,
		InboxDir:      inbox,
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
		ScanOptions:   scan.Options{DisableAutoNet: true},
		DispatchFn: func(_ context.Context, agent, capPath, _ string, _ model.ContextCapsule) (string, error) {
			return "dispatched-test:" + agent + ":" + filepath.Base(capPath), nil
		},
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		srv.Stop()
		ts.Close()
	})
	return srv, ts, downloads, inbox
}

func TestEndToEndPeerGazeLockFileAndCapsuleConsent(t *testing.T) {
	srvA, tsA, _, _ := newTestNode(t, "gd-pico-a", "Space Pro Alpha", "pico-space-pro")
	srvB, tsB, downloadsB, inboxB := newTestNode(t, "gd-mac-b", "StudioMac", "mac")
	_ = srvA
	_ = srvB

	// Subscribe to B's live WebSocket event stream.
	wsURL := "ws" + strings.TrimPrefix(tsB.URL, "http") + "/ws"
	wsConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("WS connect failed: %v", err)
	}
	defer wsConn.Close()

	// First WS message must be snapshot.
	var snap model.WsEvent
	_ = wsConn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := wsConn.ReadJSON(&snap); err != nil || snap.Type != "snapshot" {
		t.Fatalf("expected initial snapshot WS event, got %+v err=%v", snap, err)
	}

	// 1. Node A initiates Mutual X25519 Gaze-Lock against Node B.
	lockBody := bytes.NewBufferString(`{"target_url":"` + tsB.URL + `"}`)
	resp, err := http.Post(tsA.URL+"/api/v1/gaze/lock", "application/json", lockBody)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("gaze lock failed: err=%v status=%v", err, resp)
	}
	var sessA model.GazeSession
	_ = json.NewDecoder(resp.Body).Decode(&sessA)
	resp.Body.Close()

	if sessA.Status != "locked" || len(sessA.SigilSymbols) != 4 {
		t.Fatalf("expected locked session with 4-symbol sigil, got %+v", sessA)
	}
	sessB, ok := srvB.Handshake.Get(sessA.SessionID)
	if !ok || sessB.Sigil != sessA.Sigil {
		t.Fatalf("cyber-sigil mismatch between nodes: A=%q B=%q", sessA.Sigil, sessB.Sigil)
	}

	// 2. Node A beams a real local file to Node B over the locked session.
	// T04: beam/file no longer accepts a caller-named server file_path; the
	// owner CLI/Web upload the bytes as multipart/form-data with the explicit
	// session established by gaze/lock above.
	wantName := "会议摘要 + 1.txt"
	wantBytes := []byte("Real PICO Space Pro Kiroshi capture payload 2026")
	var beamBody bytes.Buffer
	beamForm := multipart.NewWriter(&beamBody)
	for name, value := range map[string]string{
		"target_url": tsB.URL,
		"session_id": sessA.SessionID,
	} {
		if err := beamForm.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	beamPart, err := beamForm.CreateFormFile("file", wantName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := beamPart.Write(wantBytes); err != nil {
		t.Fatal(err)
	}
	if err := beamForm.Close(); err != nil {
		t.Fatal(err)
	}
	resp, err = http.Post(tsA.URL+"/api/v1/beam/file", beamForm.FormDataContentType(), &beamBody)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("beam file failed: err=%v status=%v", err, resp)
	}
	var sentRec model.TransferRecord
	_ = json.NewDecoder(resp.Body).Decode(&sentRec)
	resp.Body.Close()
	if sentRec.Status != "pending_approval" || !sentRec.SHA256Verified {
		t.Fatalf("expected verified delivery awaiting approval, got %+v", sentRec)
	}

	savedFile := filepath.Join(downloadsB, wantName)
	if _, err := os.Stat(savedFile); !os.IsNotExist(err) {
		t.Fatal("file saved before approval")
	}
	items := srvB.Inbox.List("pending_approval")
	if len(items) != 1 || items[0].Transfer == nil || items[0].Transfer.Filename != filepath.Base(savedFile) {
		t.Fatal("verified UTF-8 filename missing from inbox")
	}
	approval, err := http.Post(tsB.URL+"/api/v1/inbox/"+items[0].ID+"/approve", "application/json", strings.NewReader(`{"action":"save"}`))
	if err != nil {
		t.Fatal(err)
	}
	approval.Body.Close()
	if approval.StatusCode != http.StatusOK {
		t.Fatalf("approval status %d", approval.StatusCode)
	}

	poll, err := http.Get(tsA.URL + "/api/v1/transfers/" + sentRec.TransferID)
	if err != nil {
		t.Fatal(err)
	}
	var confirmed model.TransferRecord
	err = json.NewDecoder(poll.Body).Decode(&confirmed)
	poll.Body.Close()
	if err != nil || confirmed.Status != "completed" || confirmed.SavedPath != "" {
		t.Fatalf("sender did not see receiver's decision: %s (%v)", confirmed.Status, err)
	}
	gotBytes, err := os.ReadFile(savedFile)
	if err != nil || !bytes.Equal(gotBytes, wantBytes) {
		t.Fatalf("received file mismatch on Node B: err=%v", err)
	}

	// 3. Node A beams a Trisolaran Agent Context Capsule to Node B.
	capReq, _ := json.Marshal(map[string]any{
		"target_url":    tsB.URL,
		"session_id":    sessA.SessionID,
		"repo_name":     "gazedrop-xr",
		"branch":        "main",
		"summary":       "Added X25519 Gaze-Lock",
		"prompt_intent": "Verify Kotlin sigil derivation matches Go",
		"target_agent":  "claude-code",
	})
	resp, err = http.Post(tsA.URL+"/api/v1/beam/capsule", "application/json", bytes.NewReader(capReq))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("beam capsule failed: err=%v status=%v", err, resp)
	}
	var beamCapResp struct {
		Sent            bool            `json:"sent"`
		RemoteInboxItem model.InboxItem `json:"remote_inbox_item"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&beamCapResp)
	resp.Body.Close()

	if !beamCapResp.Sent || beamCapResp.RemoteInboxItem.Status != "pending_approval" {
		t.Fatalf("expected pending_approval remote inbox item, got %+v", beamCapResp)
	}
	if beamCapResp.RemoteInboxItem.Sigil != sessA.Sigil {
		t.Fatalf("expected verified sigil on received capsule: want %q got %q", sessA.Sigil, beamCapResp.RemoteInboxItem.Sigil)
	}

	// Verify ~/.gazedrop/inbox is still untouched before approval!
	if entries, err := os.ReadDir(inboxB); err == nil && len(entries) > 0 {
		t.Fatalf("inbox dir must be empty before receiver consent approval")
	}

	// 4. Node B receiver explicitly approves + dispatches the pending capsule.
	approveBody := bytes.NewBufferString(`{"action":"dispatch","target_agent":"claude-code"}`)
	resp, err = http.Post(tsB.URL+"/api/v1/inbox/"+beamCapResp.RemoteInboxItem.ID+"/approve", "application/json", approveBody)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("approve inbox failed: err=%v status=%v", err, resp)
	}
	var approved model.InboxItem
	_ = json.NewDecoder(resp.Body).Decode(&approved)
	resp.Body.Close()
	if approved.Status != "dispatched" || approved.SavedPath == "" || approved.DispatchedAgent != "claude-code" {
		t.Fatalf("unexpected approved item: %+v", approved)
	}
	if _, err := os.Stat(approved.SavedPath); err != nil {
		t.Fatalf("approved .agctx.json missing: %v", err)
	}

	// 5. Verify live WebSocket events arrived on Node B (gaze_lock + transfer + inbox events).
	seenTypes := make(map[string]bool)
	_ = wsConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	for i := 0; i < 24; i++ {
		var evt model.WsEvent
		if err := wsConn.ReadJSON(&evt); err != nil {
			break
		}
		seenTypes[evt.Type] = true
		if seenTypes["gaze_lock.established"] && seenTypes["transfer.completed"] && seenTypes["inbox.pending_approval"] && seenTypes["inbox.dispatched"] {
			break
		}
	}
	for _, wantEvt := range []string{"gaze_lock.established", "transfer.completed", "inbox.pending_approval", "inbox.dispatched"} {
		if !seenTypes[wantEvt] {
			t.Fatalf("missing expected WS event %q; saw %v", wantEvt, seenTypes)
		}
	}
}

func TestLocalControlGuardRejectsNonLoopbackRequests(t *testing.T) {
	srv := New(Config{
		PeerID:        "gd-mac-guard",
		DisplayName:   "GuardMac",
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
	})
	defer srv.Stop()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/inbox", nil)
	req.RemoteAddr = "192.168.1.99:54321"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback control call, got %d", rec.Code)
	}

	// A legacy control token still requires a loopback connection.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/inbox", nil)
	req2.RemoteAddr = "192.168.1.99:54321"
	req2.Header.Set("X-GazeDrop-Control-Token", "test-control-secret")
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("remote control status with legacy token: %d", rec2.Code)
	}

	// Non-loopback scan analyze must also be blocked with 403.
	reqScan := httptest.NewRequest(http.MethodPost, "/api/v1/scan/analyze", bytes.NewBufferString(`{"image_base64":"AA=="}`))
	reqScan.RemoteAddr = "192.168.1.99:54321"
	recScan := httptest.NewRecorder()
	srv.Handler().ServeHTTP(recScan, reqScan)
	if recScan.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback /api/v1/scan/analyze, got %d", recScan.Code)
	}
}

func TestKiroshiScanAnalyzeEndpoint(t *testing.T) {
	_, ts, _, _ := newTestNode(t, "gd-mac-scan", "StudioMac", "mac")

	img := image.NewRGBA(image.Rect(0, 0, 32, 18))
	img.SetRGBA(4, 4, color.RGBA{R: 0, G: 240, B: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}

	reqBody, _ := json.Marshal(model.KiroshiScanRequest{
		ImageBase64: base64.StdEncoding.EncodeToString(buf.Bytes()),
		Hint:        "Spatial Display",
		Locale:      "zh-CN",
	})
	resp, err := http.Post(ts.URL+"/api/v1/scan/analyze", "application/json", bytes.NewReader(reqBody))
	if err != nil {
		t.Fatalf("POST /api/v1/scan/analyze failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}

	var res model.KiroshiScanResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatalf("decode scan result failed: %v", err)
	}
	if res.ID == "" || res.EntityName != "Spatial Display" || res.AnalyzerBackend != "local-image-inspect" {
		t.Fatalf("unexpected scan response: %+v", res)
	}
	if len(res.Specs) < 3 || len(res.LoreTags) == 0 || len(res.SuggestedActions) == 0 {
		t.Fatalf("expected populated specs/lore_tags/suggested_actions, got %+v", res)
	}
}

func TestFileDecisionBelongsToPairedReceiver(t *testing.T) {
	a, _, _, _ := newTestNode(t, "sender-test", "Phone", "pico-space-pro")
	b, tsB, downloads, _ := newTestNode(t, "receiver-test", "Desk", "mac")
	c, _, _, _ := newTestNode(t, "other-test", "Other", "mac")
	pair := func(client *Server) model.GazeSession {
		t.Helper()
		s, err := client.Handshake.InitiateWithPeer(t.Context(), tsB.URL, client.Registry.Self(), 900, true)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	owner, other := pair(a), pair(c)
	request := func(method, path, body string, pairing *model.GazeSession, headers map[string]string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "192.0.2.1:50000"
		if pairing != nil {
			r.Header.Set("X-GazeDrop-Session", pairing.SessionID)
			r.Header.Set("Authorization", "Bearer "+pairing.SessionToken)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		b.Handler().ServeHTTP(w, r)
		return w
	}
	for _, endpoint := range []struct{ method, path, body string }{
		{"POST", "/api/v1/transfers/upload", "hello"}, {"POST", "/api/v1/transfers/init", "{}"},
		{"PUT", "/api/v1/transfers/unknown/chunk?offset=0", "hello"},
		{"POST", "/api/v1/transfers/unknown/complete", "{}"},
		{"GET", "/api/v1/transfers/unknown/receipt", ""},
	} {
		if w := request(endpoint.method, endpoint.path, endpoint.body, nil, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without pairing returned %d", endpoint.method, endpoint.path, w.Code)
		}
	}

	payload := "hello"
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))
	setup := request("POST", "/api/v1/transfers/init", `{"filename":"notes.txt","total_bytes":5,"sha256":"`+hash+`"}`, &owner, nil)
	var initialized struct {
		Transfer model.TransferRecord `json:"transfer"`
	}
	if setup.Code != http.StatusCreated || json.Unmarshal(setup.Body.Bytes(), &initialized) != nil {
		t.Fatalf("chunk initialization status %d", setup.Code)
	}
	base := "/api/v1/transfers/" + initialized.Transfer.TransferID
	if w := request("PUT", base+"/chunk?offset=0", payload, &other, nil); w.Code == http.StatusOK {
		t.Fatal("different pairing wrote chunk")
	}
	if w := request("POST", base+"/complete", "{}", &other, nil); w.Code == http.StatusOK {
		t.Fatal("different pairing completed transfer")
	}
	if w := request("GET", base+"/receipt", "", &other, nil); w.Code != http.StatusNotFound {
		t.Fatalf("receipt visibility %d", w.Code)
	}
	if w := request("PUT", base+"/chunk?offset=2", payload[2:], &owner, nil); w.Code != http.StatusOK {
		t.Fatal("valid out-of-order chunk rejected")
	}
	if w := request("POST", base+"/complete", "{}", &owner, nil); w.Code == http.StatusOK {
		t.Fatal("accepted incomplete file")
	}
	if w := request("PUT", base+"/chunk?offset=0", payload[:2], &owner, nil); w.Code != http.StatusOK {
		t.Fatal("missing range retry failed")
	}
	if w := request("POST", base+"/complete", "{}", &owner, nil); w.Code != http.StatusOK {
		t.Fatalf("complete status %d", w.Code)
	}
	items := b.Inbox.List("pending_approval")
	if len(items) != 1 || items[0].Sender.PeerID != a.Registry.Self().PeerID {
		t.Fatal("missing receiver decision")
	}
	if _, err := b.Inbox.Reject(items[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	rejected := request("GET", base+"/receipt", "", &owner, nil)
	var receipt model.TransferRecord
	if json.Unmarshal(rejected.Body.Bytes(), &receipt) != nil || receipt.Status != "rejected" || receipt.SavedPath != "" || receipt.SHA256 != hash || !receipt.SHA256Verified {
		t.Fatalf("rejection receipt status %d, decision %q", rejected.Code, receipt.Status)
	}
	if entries, err := os.ReadDir(downloads); !os.IsNotExist(err) && (err != nil || len(entries) > 0) {
		t.Fatal("rejected file reached Downloads")
	}
	if ok, _ := filepath.Glob(filepath.Join(b.cfg.StagingDir, "*.part")); len(ok) != 0 {
		t.Fatal("rejected file left staging data")
	}
	if _, err := a.ensureOutboundSession(t.Context(), a.Registry.Self().PeerID, tsB.URL, owner.SessionID); err == nil {
		t.Fatal("outbound session used for another peer")
	}
	if _, err := a.ensureOutboundSession(t.Context(), owner.PeerID, tsB.URL+"/other", owner.SessionID); err == nil {
		t.Fatal("outbound session used for another endpoint")
	}
	a.Handshake.Revoke(owner.SessionID)
	if _, err := a.ensureOutboundSession(t.Context(), owner.PeerID, tsB.URL, owner.SessionID); err == nil {
		t.Fatal("revoked explicit pairing was recreated")
	}
}

func TestLoopbackControlRoutesUseLoopbackBrowserOrigins(t *testing.T) {
	b, _, _, _ := newTestNode(t, "test", "Desk", "mac")
	for _, path := range []string{"/api/v1/peers", "/api/v1/inbox", "/api/v1/gaze/sessions", "/ws"} {
		for _, test := range []struct {
			addr, host, origin string
			want               int
		}{
			{"192.0.2.1:1234", "192.0.2.2:9499", "", 403},
			{"127.0.0.1:1234", "unrelated.example:9499", "", 403},
			{"127.0.0.1:1234", "127.0.0.1:9499", "https://unrelated.example", 403},
		} {
			r := httptest.NewRequest("GET", path, nil)
			r.RemoteAddr = test.addr
			r.Host = test.host
			r.Header.Set("Origin", test.origin)
			w := httptest.NewRecorder()
			b.Handler().ServeHTTP(w, r)
			if w.Code != test.want {
				t.Errorf("%s status %d", path, w.Code)
			}
		}
	}
}
