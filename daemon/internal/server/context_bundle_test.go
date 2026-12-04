package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/contextbundle"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/scan"
)

// remoteBundleRefs extracts the inbox item id, bundle id and staging path from
// a /context-bundle/beam response's remote_inbox_item.
func remoteBundleRefs(t *testing.T, beam map[string]any) (itemID, bundleID, bundlePath string) {
	t.Helper()
	remote, _ := beam["remote_inbox_item"].(map[string]any)
	if remote == nil {
		t.Fatalf("beam response has no remote_inbox_item: %+v", beam)
	}
	itemID, _ = remote["id"].(string)
	bundlePath, _ = remote["bundle_path"].(string)
	if bm, ok := remote["bundle"].(map[string]any); ok {
		bundleID, _ = bm["bundle_id"].(string)
	}
	if itemID == "" || bundleID == "" {
		t.Fatalf("remote item missing ids: %+v", remote)
	}
	return itemID, bundleID, bundlePath
}

type bundleLaneNode struct {
	srv         *Server
	ts          *httptest.Server
	root        string
	bundleDir   string
	sessionRoot string
}

func newBundleLaneNode(t *testing.T, peerID string, dispatchFn capsule.BundleDispatchFunc) *bundleLaneNode {
	t.Helper()
	root := t.TempDir()
	bundleDir := filepath.Join(root, "bundles")
	sessionRoot := filepath.Join(root, "sessions")
	srv := New(Config{
		PeerID:             peerID,
		DisplayName:        "Bundle Lane " + peerID,
		DeviceKind:         "mac",
		DownloadsDir:       filepath.Join(root, "downloads"),
		StagingDir:         filepath.Join(root, "staging"),
		InboxDir:           filepath.Join(root, "inbox"),
		BundleDir:          bundleDir,
		ContextBundleRoots: contextbundle.Roots{ClaudeDir: sessionRoot},
		DisableMDNS:        true,
		DisableScan:        true,
		DisableNotify:      true,
		ScanOptions:        scan.Options{DisableAutoNet: true},
		BundleDispatchFn:   dispatchFn,
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() {
		srv.Stop()
		ts.Close()
	})
	return &bundleLaneNode{srv: srv, ts: ts, root: root, bundleDir: bundleDir, sessionRoot: sessionRoot}
}

func writeBundleLaneFixture(t *testing.T, n *bundleLaneNode, sid string) string {
	t.Helper()
	repo := filepath.Join(n.root, "repo-"+sid)
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-b", "feat/bundle-v2")
	fakeAnt := "sk" + "-ant-lane-fixture-00000000000000000000000000000000"
	mainPath := filepath.Join(repo, "main.go")
	if err := os.WriteFile(mainPath, []byte("package main\n// token="+fakeAnt+"\nfunc main(){}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "init")

	transcript := strings.Join([]string{
		`{"type":"ai-title","aiTitle":"Lane Session ` + sid + `","sessionId":"` + sid + `"}`,
		`{"type":"user","timestamp":"2026-12-04T05:00:00Z","sessionId":"` + sid + `","cwd":"` + repo + `","gitBranch":"feat/bundle-v2","uuid":"l1","message":{"role":"user","content":[{"type":"text","text":"Continue bundle lane test with key ` + fakeAnt + ` and ip 10.20.30.40."}]}}`,
		`{"type":"assistant","timestamp":"2026-12-04T05:01:00Z","sessionId":"` + sid + `","cwd":"` + repo + `","uuid":"l2","message":{"role":"assistant","content":[{"type":"text","text":"On it."},{"type":"tool_use","id":"ltu1","name":"Read","input":{"file_path":"main.go"}}]}}`,
		`{"type":"user","timestamp":"2026-12-04T05:01:30Z","sessionId":"` + sid + `","uuid":"l3","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"ltu1","content":[{"type":"text","text":"package main"}]}]}}`,
	}, "\n") + "\n"
	tp := filepath.Join(n.sessionRoot, "-Users-qa-lane-"+sid, sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(tp), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tp, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	return repo
}

func laneJSON(t *testing.T, method, url string, payload any, headers map[string]string, wantStatus int) map[string]any {
	t.Helper()
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if wantStatus != 0 && resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d want %d; body=%s", method, url, resp.StatusCode, wantStatus, string(raw))
	}
	var out map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func lanePair(t *testing.T, a, b *bundleLaneNode) model.GazeSession {
	t.Helper()
	out := laneJSON(t, http.MethodPost, a.ts.URL+"/api/v1/gaze/lock",
		map[string]any{"target_url": b.ts.URL}, nil, http.StatusOK)
	raw, _ := json.Marshal(out)
	var sess model.GazeSession
	if err := json.Unmarshal(raw, &sess); err != nil || sess.SessionID == "" || sess.Status != "locked" {
		t.Fatalf("pair failed: %+v err=%v", out, err)
	}
	return sess
}

// laneSessionToken reads the live session token in-process; GazeSession.Token
// is json:"-" so the HTTP lock response never carries it.
func laneSessionToken(t *testing.T, n *bundleLaneNode, sessionID string) string {
	t.Helper()
	sess, ok := n.srv.Handshake.Get(sessionID)
	if !ok {
		t.Fatalf("session %s missing on node", sessionID)
	}
	return sess.SessionToken
}

func TestContextBundlePackBeamApproveDispatchReject(t *testing.T) {
	var dispatchedAgent, dispatchedBundleDir, dispatchedHandoff, dispatchedSeed string
	dispatchFn := func(_ context.Context, agent, bundleDir, handoffPath, seedPath string) (string, error) {
		dispatchedAgent = agent
		dispatchedBundleDir = bundleDir
		dispatchedHandoff = handoffPath
		dispatchedSeed = seedPath
		return "bundle-dispatched:" + agent, nil
	}
	a := newBundleLaneNode(t, "gd-lane-a", nil)
	b := newBundleLaneNode(t, "gd-lane-b", dispatchFn)

	sid1 := "lane-session-one"
	writeBundleLaneFixture(t, a, sid1)
	sess := lanePair(t, a, b)

	// 1. Owner preview pack on A.
	pack := laneJSON(t, http.MethodPost, a.ts.URL+"/api/v1/context-bundle/pack",
		map[string]any{"session_ref": "claude-code:" + sid1, "message_limit": 10}, nil, http.StatusOK)
	bundleMap, _ := pack["bundle"].(map[string]any)
	if bundleMap == nil || bundleMap["version"] != model.BundleVersion {
		t.Fatalf("pack response missing v2 manifest: %+v", pack)
	}
	if msgs, _ := pack["messages"].([]any); len(msgs) < 2 {
		t.Fatalf("pack preview messages missing: %d", len(msgs))
	}
	report, _ := bundleMap["redaction"].(map[string]any)
	if secretHits, _ := report["secret_hits"].(float64); secretHits < 1 {
		t.Fatalf("pack report should count secret hits: %+v", report)
	}

	// 2. Beam A -> B over the locked pairing.
	beam := laneJSON(t, http.MethodPost, a.ts.URL+"/api/v1/context-bundle/beam",
		map[string]any{
			"target_url":    b.ts.URL,
			"session_id":    sess.SessionID,
			"session_ref":   "claude-code:" + sid1,
			"message_limit": 10,
		}, nil, http.StatusOK)
	itemID, bundleID, _ := remoteBundleRefs(t, beam)
	remote, _ := beam["remote_inbox_item"].(map[string]any)
	if remote["kind"] != model.BundleKind || remote["status"] != "pending_approval" {
		t.Fatalf("beam remote item wrong: %+v", remote)
	}

	// 3. B inbox lists the bundle with an on-disk staging directory.
	inbox := laneJSON(t, http.MethodGet, b.ts.URL+"/api/v1/inbox?status=pending_approval", nil, nil, http.StatusOK)
	items, _ := inbox["items"].([]any)
	var found map[string]any
	for _, it := range items {
		m := it.(map[string]any)
		if m["id"] == itemID {
			found = m
		}
	}
	if found == nil {
		t.Fatalf("bundle item not in B inbox: %+v", inbox)
	}
	bundlePath, _ := found["bundle_path"].(string)
	if bundlePath == "" {
		t.Fatal("bundle_path missing on inbox item")
	}
	if _, err := os.Stat(filepath.Join(bundlePath, "agctx.json")); err != nil {
		t.Fatalf("staged agctx.json missing: %v", err)
	}

	// 4. Owner save: moves staging into the final bundle store and renders docs.
	saved := laneJSON(t, http.MethodPost, b.ts.URL+"/api/v1/inbox/"+itemID+"/approve",
		map[string]any{"action": "save"}, nil, http.StatusOK)
	if saved["status"] != "saved" {
		t.Fatalf("save status = %v", saved["status"])
	}
	finalDir := filepath.Join(b.bundleDir, bundleID)
	for _, member := range []string{"agctx.json", "handoff.md", "seed-prompt.txt", "receipt.json", "session/messages.jsonl"} {
		if _, err := os.Stat(filepath.Join(finalDir, member)); err != nil {
			t.Errorf("saved bundle missing %s: %v", member, err)
		}
	}
	if _, err := os.Stat(filepath.Join(b.bundleDir, "staging", model.BundleTopDir, bundleID)); !os.IsNotExist(err) {
		t.Errorf("staging dir should be moved away, stat err=%v", err)
	}
	info, err := os.Stat(filepath.Join(finalDir, "agctx.json"))
	if err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("agctx perms wrong: %v %v", info, err)
	}

	// 5. Second bundle with explicit injected dispatch on B.
	sid2 := "lane-session-two"
	writeBundleLaneFixture(t, a, sid2)
	beam2 := laneJSON(t, http.MethodPost, a.ts.URL+"/api/v1/context-bundle/beam",
		map[string]any{"target_url": b.ts.URL, "session_id": sess.SessionID, "session_ref": "claude-code:" + sid2}, nil, http.StatusOK)
	itemID2, bundleID2, _ := remoteBundleRefs(t, beam2)
	dispatched := laneJSON(t, http.MethodPost, b.ts.URL+"/api/v1/inbox/"+itemID2+"/approve",
		map[string]any{"action": "dispatch", "target_agent": "codex"}, nil, http.StatusOK)
	if dispatched["status"] != "dispatched" || dispatched["dispatched_agent"] != "codex" {
		t.Fatalf("dispatch response wrong: %+v", dispatched)
	}
	if dispatchedAgent != "codex" || dispatchedBundleDir != filepath.Join(b.bundleDir, bundleID2) {
		t.Fatalf("BundleDispatchFn not wired: agent=%q dir=%q want %q", dispatchedAgent, dispatchedBundleDir, filepath.Join(b.bundleDir, bundleID2))
	}
	if _, err := os.Stat(dispatchedHandoff); err != nil {
		t.Fatalf("dispatch handoff missing: %v", err)
	}
	if _, err := os.Stat(dispatchedSeed); err != nil {
		t.Fatalf("dispatch seed missing: %v", err)
	}
	note, _ := dispatched["dispatch_note"].(string)
	if !strings.Contains(note, "bundle-dispatched:codex") {
		t.Fatalf("dispatch note missing injected marker: %q", note)
	}

	// 6. Third bundle rejected: item rejected and staging directory removed.
	sid3 := "lane-session-three"
	writeBundleLaneFixture(t, a, sid3)
	beam3 := laneJSON(t, http.MethodPost, a.ts.URL+"/api/v1/context-bundle/beam",
		map[string]any{"target_url": b.ts.URL, "session_id": sess.SessionID, "session_ref": "claude-code:" + sid3}, nil, http.StatusOK)
	itemID3, _, bundlePath3 := remoteBundleRefs(t, beam3)
	rejected := laneJSON(t, http.MethodPost, b.ts.URL+"/api/v1/inbox/"+itemID3+"/reject",
		map[string]any{"reason": "not needed"}, nil, http.StatusOK)
	if rejected["status"] != "rejected" {
		t.Fatalf("reject status = %v", rejected["status"])
	}
	if bundlePath3 != "" {
		if _, err := os.Stat(bundlePath3); !os.IsNotExist(err) {
			t.Errorf("rejected bundle staging should be removed: %v", err)
		}
	}

	// 7. Capability advertised on the public self face.
	self := laneJSON(t, http.MethodGet, b.ts.URL+"/api/v1/self", nil, nil, http.StatusOK)
	caps, _ := self["capabilities"].([]any)
	var hasCap bool
	for _, c := range caps {
		if c == model.ContextBundleCap {
			hasCap = true
		}
	}
	if !hasCap {
		t.Fatalf("self capabilities missing %s: %+v", model.ContextBundleCap, caps)
	}

	// 8. P2P endpoint auth and SHA negative cases against the live pairing.
	noAuthReq, _ := http.NewRequest(http.MethodPost, b.ts.URL+contextBundlePath, bytes.NewReader([]byte("not-a-tar")))
	noAuthResp, err := http.DefaultClient.Do(noAuthReq)
	if err != nil {
		t.Fatal(err)
	}
	noAuthResp.Body.Close()
	if noAuthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated bundle POST: want 401, got %d", noAuthResp.StatusCode)
	}
	badSHAHeaders := map[string]string{
		"X-GazeDrop-Session":   sess.SessionID,
		"Authorization":        "Bearer " + laneSessionToken(t, b, sess.SessionID),
		"X-GazeDrop-Bundle-ID": "agb-negative0001",
		"X-GazeDrop-SHA256":    strings.Repeat("0", 64),
		"Content-Type":         "application/gzip",
	}
	req, _ := http.NewRequest(http.MethodPost, b.ts.URL+contextBundlePath, bytes.NewReader([]byte("hello")))
	for k, v := range badSHAHeaders {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("bad SHA: want 422, got %d", resp.StatusCode)
	}
}

// TestContextBundleDispatchStagedByDefault guards the T43 invariant: without
// --dispatch-exec and without an injected dispatch fn, bundle dispatch only
// stages the seed prompt and returns the staged note (no agent execution).
func TestContextBundleDispatchStagedByDefault(t *testing.T) {
	a := newBundleLaneNode(t, "gd-lane-a2", nil)
	b := newBundleLaneNode(t, "gd-lane-b2", nil)
	sid := "lane-staged-session"
	writeBundleLaneFixture(t, a, sid)
	sess := lanePair(t, a, b)
	beam := laneJSON(t, http.MethodPost, a.ts.URL+"/api/v1/context-bundle/beam",
		map[string]any{"target_url": b.ts.URL, "session_id": sess.SessionID, "session_ref": "claude-code:" + sid}, nil, http.StatusOK)
	remote, _ := beam["remote_inbox_item"].(map[string]any)
	itemID, _ := remote["id"].(string)
	decided := laneJSON(t, http.MethodPost, b.ts.URL+"/api/v1/inbox/"+itemID+"/approve",
		map[string]any{"action": "dispatch", "target_agent": "claude-code"}, nil, http.StatusOK)
	if decided["status"] != "dispatched" {
		t.Fatalf("status = %v", decided["status"])
	}
	note, _ := decided["dispatch_note"].(string)
	if !strings.Contains(note, "staged") {
		t.Fatalf("default dispatch must stay staged, note=%q", note)
	}
}

func TestContextBundleRelayPolicyAndHeaders(t *testing.T) {
	// Policy table.
	parseURL := func(raw string) *url.URL {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	good := &http.Request{Method: http.MethodPost, URL: parseURL(contextBundlePath)}
	if !allowedPeerRequest(good) {
		t.Error("POST context-bundles should be allowed by relay policy")
	}
	for _, bad := range []*http.Request{
		{Method: http.MethodGet, URL: parseURL(contextBundlePath)},
		{Method: http.MethodPost, URL: parseURL(contextBundlePath + "?x=1")},
		{Method: http.MethodPost, URL: parseURL("/api/v1/context-bundle/pack")},
	} {
		if allowedPeerRequest(bad) {
			t.Errorf("relay should reject %s %s", bad.Method, bad.URL.Path)
		}
	}

	// End-to-end header forwarding through the relay.
	var gotHeaders http.Header
	var gotBody []byte
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeaders = r.Header.Clone()
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"id":"inb-relay","kind":"context_bundle","status":"pending_approval"}`))
	}))
	defer up.Close()

	tunnel := httptest.NewUnstartedServer(nil)
	h, err := NewPeerRelay(tunnel.Listener.Addr().String(), up.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	tunnel.Config.Handler = h
	tunnel.Start()
	defer tunnel.Close()

	req, _ := http.NewRequest(http.MethodPost, tunnel.URL+contextBundlePath, bytes.NewReader([]byte("tar-bytes")))
	req.Header.Set("Content-Type", "application/gzip")
	req.Header.Set("X-GazeDrop-Session", "gs-relay")
	req.Header.Set("Authorization", "Bearer token-relay")
	req.Header.Set("X-GazeDrop-Bundle-ID", "agb-relay-0001")
	req.Header.Set("X-GazeDrop-Bundle-Bytes", "9")
	req.Header.Set("X-GazeDrop-SHA256", strings.Repeat("a", 64))
	resp, err := tunnel.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("relay status = %d", resp.StatusCode)
	}
	if gotHeaders.Get("X-GazeDrop-Bundle-ID") != "agb-relay-0001" {
		t.Errorf("bundle id header not forwarded: %v", gotHeaders.Values("X-GazeDrop-Bundle-ID"))
	}
	if gotHeaders.Get("Authorization") != "Bearer token-relay" || gotHeaders.Get("X-GazeDrop-Session") != "gs-relay" {
		t.Errorf("auth headers not forwarded: %v", gotHeaders)
	}
	if string(gotBody) != "tar-bytes" {
		t.Errorf("relay body mangled: %q", string(gotBody))
	}
}
