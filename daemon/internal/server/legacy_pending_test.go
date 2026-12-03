//go:build darwin || linux

package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestLegacyStartupUsesOnlyOwnerDecisionRoutes(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "migration")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	item := model.InboxItem{ID: "inb-0011223344556677", Status: "pending_approval", Kind: "capsule", ReceivedAt: "2025-09-01T04:05:06Z", Capsule: &model.ContextCapsule{Summary: "synthetic"}}
	source, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, item.ID+".json"), source, 0600); err != nil {
		t.Fatal(err)
	}
	srv := New(Config{LegacyPendingDir: dir, InboxDir: filepath.Join(base, "approved"), StagingDir: filepath.Join(base, "stage"),
		DownloadsDir: filepath.Join(base, "downloads"), PeerID: "fixture", DisableMDNS: true, DisableScan: true, DisableNotify: true})
	defer srv.Stop()
	if err = srv.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	call := func(method, path, body string, owner bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr, r.Host = "127.0.0.1:20000", "127.0.0.1:24999"
		if !owner {
			r.Host = "peer.gazedrop.invalid"
		}
		w := httptest.NewRecorder()
		srv.Handler().ServeHTTP(w, r)
		return w
	}
	list := call("GET", "/api/v1/inbox", "", true)
	var snapshot struct {
		Items []model.InboxItem `json:"items"`
	}
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &snapshot) != nil || len(snapshot.Items) != 1 ||
		!snapshot.Items[0].RejectOnly || snapshot.Items[0].ID != item.ID || snapshot.Items[0].ReceivedAt != item.ReceivedAt {
		t.Fatal("legacy entry missing from private owner inbox")
	}
	path := "/api/v1/inbox/" + item.ID
	if w := call("GET", "/api/v1/inbox", "", false); w.Code != http.StatusForbidden {
		t.Fatal("peer could inspect owner inbox")
	}
	if w := call("POST", path+"/reject", "{}", false); w.Code != http.StatusForbidden || srv.Inbox.PendingCount() != 1 {
		t.Fatal("peer changed owner decision")
	}
	for _, action := range []string{"save", "dispatch"} {
		if w := call("POST", path+"/approve", `{"action":"`+action+`"}`, true); w.Code != http.StatusForbidden || srv.Inbox.PendingCount() != 1 {
			t.Error("legacy approval route accepted a decision")
		}
	}
	if w := call("POST", path+"/reject", "{}", true); w.Code != http.StatusOK || srv.Inbox.PendingCount() != 0 {
		t.Fatal("owner rejection failed")
	}
}
