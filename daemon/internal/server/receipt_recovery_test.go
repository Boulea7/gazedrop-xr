package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/transfer"
)

func TestEachReceiverHasOneDecisionWriter(t *testing.T) {
	if !transfer.ReceiptRecoverySupported {
		t.Skip("durable received files require POSIX private staging")
	}
	tmp := t.TempDir()
	cfg := Config{PeerID: "a", StagingDir: filepath.Join(tmp, "stage"), DownloadsDir: filepath.Join(tmp, "downloads"),
		InboxDir: filepath.Join(tmp, "inbox"), DisableMDNS: true, DisableScan: true, DisableNotify: true}
	first, next := New(cfg), New(cfg)
	if err := first.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer first.Stop()
	if next.Start(t.Context()) == nil {
		next.Stop()
		t.Fatal("two processes could decide on the same received files")
	}
	cfg.PeerID = "b"
	other := New(cfg)
	if err := other.Start(t.Context()); err != nil {
		t.Fatal("distinct receiver could not use its own subdirectory")
	}
	defer other.Stop()
	first.Stop()
	if err := next.Start(t.Context()); err != nil {
		t.Fatal("previous process did not release its receiver directory")
	}
	next.Stop()
}

func TestRestartRetainsFileConsentAndOriginalReceipt(t *testing.T) {
	if !transfer.ReceiptRecoverySupported {
		t.Skip("durable received files require POSIX private staging")
	}
	sender, _, _, _ := newTestNode(t, "sender", "Sender", "pico-space-pro")
	root := t.TempDir()
	cfg := Config{PeerID: "receiver", StagingDir: filepath.Join(root, "private"),
		DownloadsDir: filepath.Join(root, "downloads"), InboxDir: filepath.Join(root, "inbox"),
		DisableMDNS: true, DisableScan: true, DisableNotify: true}
	var active atomic.Pointer[Server]
	start := func() {
		t.Helper()
		service := New(cfg)
		ctx, cancel := context.WithCancel(t.Context())
		t.Cleanup(cancel)
		if err := service.Start(ctx); err != nil {
			t.Fatal(err)
		}
		active.Store(service)
	}
	start()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		active.Load().Handler().ServeHTTP(w, r)
	}))
	defer ts.Close()
	defer func() { active.Load().Stop() }()
	sess, err := sender.Handshake.InitiateWithPeer(t.Context(), ts.URL, sender.Registry.Self(), 300, true)
	if err != nil {
		t.Fatal("could not pair the two test devices")
	}
	const name = "原图-小溪.txt"
	payload := []byte("public test sample")
	send := func() model.TransferRecord {
		t.Helper()
		rec, err := sender.Transfer.SendFile(t.Context(), transfer.SendParams{TargetURL: ts.URL, PeerID: sess.PeerID,
			SessionID: sess.SessionID, SessionToken: sess.SessionToken, Sigil: sess.Sigil, Sender: sender.Registry.Self(),
			Filename: name, Kind: "file", Content: payload})
		if err != nil || rec.Status != "pending_approval" || !rec.SHA256Verified {
			t.Fatal("expected a verified pending transfer")
		}
		return rec
	}
	first, second := send(), send()
	list := func() map[string]model.InboxItem {
		t.Helper()
		resp, err := ts.Client().Get(ts.URL + "/api/v1/inbox")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result struct{ Items []model.InboxItem }
		if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&result) != nil {
			t.Fatal("owner inbox did not open")
		}
		items := map[string]model.InboxItem{}
		for _, item := range result.Items {
			if item.Transfer != nil {
				items[item.Transfer.TransferID] = item
			}
		}
		return items
	}
	pre := list()
	if len(pre) != 2 {
		t.Fatal("missing pending entries before restart")
	}
	active.Load().Stop()
	start()
	post := list()
	if len(post) != 2 {
		t.Fatalf("reopening the receiver lost pending files: got %d, want 2", len(post))
	}
	for _, id := range []string{first.TransferID, second.TransferID} {
		p, n := pre[id], post[id]
		if n.ID != p.ID || n.Status != "pending_approval" || n.ReceivedAt != p.ReceivedAt || n.Sigil != sess.Sigil ||
			n.Sender.PeerID != sender.Registry.Self().PeerID || n.Sender.DisplayName != "Sender" ||
			len(n.SigilNames) != 4 || n.Transfer.Filename != name {
			t.Fatal("reopening changed the identity, comparison or file shown for consent")
		}
	}
	if _, err := os.Stat(filepath.Join(cfg.DownloadsDir, name)); !os.IsNotExist(err) {
		t.Fatal("a pending file appeared in downloads")
	}
	call := func(method, path, body, sid, token string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if sid != "" {
			req.Header.Set("X-GazeDrop-Session", sid)
		}
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	status := func(resp *http.Response) int {
		t.Helper()
		defer resp.Body.Close()
		return resp.StatusCode
	}
	receipt := func(id string) model.TransferRecord {
		t.Helper()
		resp := call("GET", "/api/v1/transfers/"+id+"/receipt", "", sess.SessionID, sess.SessionToken)
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		var r model.TransferRecord
		if resp.StatusCode != http.StatusOK || err != nil || json.Unmarshal(body, &r) != nil || r.TransferID != id ||
			r.SessionID != sess.SessionID || !r.SHA256Verified || r.SHA256 != first.SHA256 || r.BytesSent != int64(len(payload)) ||
			r.SavedPath != "" || r.Sigil != "" || bytes.Contains(body, []byte(name)) {
			t.Fatal("original sender could not read a private, file-specific receipt")
		}
		return r
	}
	if r := receipt(first.TransferID); r.Status != "pending_approval" || r.RecipientDecision != "" {
		t.Fatal("pending consent appeared as a decision")
	}
	path := "/api/v1/transfers/" + first.TransferID + "/receipt"
	for _, invalid := range [][2]string{{sess.SessionID, ""}, {sess.SessionID, "unrelated"}, {"another", sess.SessionToken}} {
		if n := status(call("GET", path, "", invalid[0], invalid[1])); n != http.StatusUnauthorized {
			t.Fatalf("unrelated receipt was not refused: %d", n)
		}
	}
	if n := status(call("POST", "/api/v1/transfers/upload", "repeat", sess.SessionID, sess.SessionToken)); n != http.StatusUnauthorized {
		t.Fatal("receiver restart restored broader upload access")
	}
	for _, d := range []struct{ id, action string }{{first.TransferID, "approve"}, {second.TransferID, "reject"}} {
		if n := status(call("POST", "/api/v1/inbox/"+post[d.id].ID+"/"+d.action, "{}", "", "")); n != http.StatusOK {
			t.Fatalf("owner could not %s after reopening", d.action)
		}
	}
	active.Load().Stop()
	start()
	done := list()
	if len(done) != 2 || done[first.TransferID].Status != "saved" || done[second.TransferID].Status != "rejected" ||
		done[first.TransferID].ID != pre[first.TransferID].ID || done[second.TransferID].ID != pre[second.TransferID].ID {
		t.Fatal("owner's final consent records changed across restart")
	}
	if receipt(first.TransferID).RecipientDecision != "saved" || receipt(second.TransferID).RecipientDecision != "rejected" {
		t.Fatal("same-name receipts were lost or confused")
	}
	if status(call("POST", "/api/v1/inbox/"+pre[first.TransferID].ID+"/approve", "{}", "", "")) != http.StatusOK ||
		status(call("POST", "/api/v1/inbox/"+pre[second.TransferID].ID+"/reject", "{}", "", "")) != http.StatusOK ||
		status(call("POST", "/api/v1/inbox/"+pre[second.TransferID].ID+"/approve", "{}", "", "")) == http.StatusOK {
		t.Fatal("replaying the same owner action changed a prior decision")
	}
	got, err := os.ReadFile(filepath.Join(cfg.DownloadsDir, name))
	files, listErr := os.ReadDir(cfg.DownloadsDir)
	if err != nil || listErr != nil || !bytes.Equal(got, payload) || len(files) != 1 {
		t.Fatal("saved file was missing or rejecting created a duplicate")
	}
	if n := status(call("DELETE", "/api/v1/gaze/sessions/"+sess.SessionID, "", "", "")); n != http.StatusOK {
		t.Fatal("owner could not revoke read-only receipt access after restart")
	}
	active.Load().Stop()
	start()
	if n := status(call("GET", path, "", sess.SessionID, sess.SessionToken)); n != http.StatusUnauthorized {
		t.Fatal("a receiver restart restored revoked receipt access")
	}
}
