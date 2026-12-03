package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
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
	srcFile := filepath.Join(t.TempDir(), "kiroshi-capture.txt")
	wantBytes := []byte("Real PICO Space Pro Kiroshi capture payload 2026")
	if err := os.WriteFile(srcFile, wantBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	beamReq, _ := json.Marshal(map[string]any{
		"target_url": tsB.URL,
		"session_id": sessA.SessionID,
		"file_path":  srcFile,
	})
	resp, err = http.Post(tsA.URL+"/api/v1/beam/file", "application/json", bytes.NewReader(beamReq))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("beam file failed: err=%v status=%v", err, resp)
	}
	var sentRec model.TransferRecord
	_ = json.NewDecoder(resp.Body).Decode(&sentRec)
	resp.Body.Close()
	if sentRec.Status != "completed" || !sentRec.SHA256Verified {
		t.Fatalf("expected completed sha256-verified file transfer, got %+v", sentRec)
	}

	savedFile := filepath.Join(downloadsB, "kiroshi-capture.txt")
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
	for i := 0; i < 12; i++ {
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
		ControlToken:  "test-control-secret",
	})
	defer srv.Stop()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/inbox", nil)
	req.RemoteAddr = "192.168.1.99:54321"
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback control call, got %d", rec.Code)
	}

	// Same call with valid control token succeeds.
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/inbox", nil)
	req2.RemoteAddr = "192.168.1.99:54321"
	req2.Header.Set("X-GazeDrop-Control-Token", "test-control-secret")
	rec2 := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid control token, got %d", rec2.Code)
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
