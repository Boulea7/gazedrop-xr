//go:build darwin || linux

package capsule

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const testLegacyID = "inb-0123456789abcdef"

func privateTestDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func legacyTestItem() model.InboxItem {
	return model.InboxItem{
		ID: testLegacyID, Kind: "capsule", Status: "pending_approval", ReceivedAt: "2025-01-02T00:12:34.123456+08:00",
		Sender: model.CapsuleSender{PeerID: "old-peer", DisplayName: "测试设备", Sigil: "old display symbol"},
		Capsule: &model.ContextCapsule{Version: "1", ID: "original-capsule", Timestamp: "2025-01-01T12:00:00Z",
			Sender:   model.CapsuleSender{PeerID: "old-peer", DisplayName: "测试设备", Sigil: "original author symbol"},
			RepoName: "sample", Summary: "一条合成旧记录", FileExcerpts: map[string]string{"text": "dummy"}},
	}
}

func exportLegacyItem(t *testing.T, dir string, item model.InboxItem) []byte {
	t.Helper()
	raw, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, testLegacyID+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestLegacyPendingKeepsOriginalUntilExplicitRejection(t *testing.T) {
	dir := privateTestDir(t)
	replica := privateTestDir(t)
	inbox := privateTestDir(t)
	original := legacyTestItem()
	raw := exportLegacyItem(t, dir, original)
	exportLegacyItem(t, replica, original)
	manager := NewInboxManager(InboxOptions{InboxDir: inbox, DispatchFn: func(context.Context, string, string, string, model.ContextCapsule) (string, error) {
		t.Error("legacy content was dispatched")
		return "", nil
	}})
	defer manager.CloseLegacyPending()
	if err := manager.ImportLegacyPending(dir); err != nil {
		t.Fatal(err)
	}
	expected := original
	expected.RejectOnly = true
	got, ok := manager.Get(testLegacyID)
	if !ok || !reflect.DeepEqual(got, expected) {
		t.Fatal("original pending identity, time, or content changed")
	}
	for _, action := range []string{"", "save", "dispatch"} {
		if _, err := manager.Approve(t.Context(), testLegacyID, ApproveOptions{Action: action}); !errors.Is(err, ErrLegacyApproval) {
			t.Errorf("allowed legacy approval %q", action)
		}
	}
	if entries, err := os.ReadDir(inbox); err != nil || len(entries) != 0 {
		t.Fatal("legacy approval wrote a payload")
	}
	if got, err := os.ReadFile(filepath.Join(dir, testLegacyID+".json")); err != nil || !bytes.Equal(raw, got) {
		t.Fatal("pending source was modified")
	}
	second := NewInboxManager(InboxOptions{})
	if err := second.ImportLegacyPending(dir); err == nil {
		second.CloseLegacyPending()
		t.Fatal("second live writer admitted")
	}

	// Existing valid new arrivals retain their usual owner consent behavior.
	newItem := manager.ReceiveCapsule(*original.Capsule, "new-pairing", "verified-code", []string{"1", "2", "3", "4"})
	if newItem.RejectOnly {
		t.Fatal("normal arrival marked legacy")
	}
	if _, err := manager.Approve(t.Context(), newItem.ID, ApproveOptions{Action: "save"}); err != nil {
		t.Fatal(err)
	}
	rejected, err := manager.Reject(testLegacyID, "owner rejected")
	if err != nil || rejected.Status != "rejected" || rejected.Capsule != nil {
		t.Fatalf("rejection failed: %v", err)
	}
	if _, err = os.Stat(filepath.Join(dir, testLegacyID+".json")); !os.IsNotExist(err) {
		t.Fatal("source still pending")
	}
	for _, copy := range []string{filepath.Join(dir, "rejected", testLegacyID+".json"), filepath.Join(replica, testLegacyID+".json")} {
		if got, err := os.ReadFile(copy); err != nil || !bytes.Equal(raw, got) {
			t.Fatal("private source or archive changed")
		}
	}
	manager.CloseLegacyPending()
	after := NewInboxManager(InboxOptions{})
	if err := after.ImportLegacyPending(dir); err != nil {
		t.Fatal(err)
	}
	if after.PendingCount() != 0 {
		t.Fatal("rejected entry returned after restart")
	}
	after.CloseLegacyPending()
	exportLegacyItem(t, dir, original)
	if err := after.ImportLegacyPending(dir); err != nil {
		t.Fatal(err)
	}
	defer after.CloseLegacyPending()
	if after.PendingCount() != 0 {
		t.Fatal("restored stale export revived a rejection")
	}
}

func TestLegacyArchiveFailurePreservesDecision(t *testing.T) {
	for _, failure := range []string{"archive conflict", "changed source", "moved archive"} {
		t.Run(failure, func(t *testing.T) {
			dir := privateTestDir(t)
			orig := legacyTestItem()
			exportLegacyItem(t, dir, orig)
			m := NewInboxManager(InboxOptions{})
			defer m.CloseLegacyPending()
			if err := m.ImportLegacyPending(dir); err != nil {
				t.Fatal(err)
			}
			switch failure {
			case "archive conflict":
				if err := os.WriteFile(filepath.Join(dir, "rejected", testLegacyID+".json"), []byte("sentinel"), 0600); err != nil {
					t.Fatal(err)
				}
			case "changed source":
				changed := legacyTestItem()
				changed.Capsule.Summary = "other synthetic text"
				exportLegacyItem(t, dir, changed)
			case "moved archive":
				if err := os.Rename(filepath.Join(dir, "rejected"), filepath.Join(dir, "old")); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(privateTestDir(t), filepath.Join(dir, "rejected")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := m.Reject(testLegacyID, "no"); err == nil {
				t.Fatal("accepted failed archival")
			}
			want := orig
			want.RejectOnly = true
			got, ok := m.Get(testLegacyID)
			if !ok || !reflect.DeepEqual(got, want) {
				t.Fatal("failed archive changed the in-memory pending item")
			}
			if _, err := os.Stat(filepath.Join(dir, testLegacyID+".json")); err != nil {
				t.Fatal("failed archive moved the source")
			}
			if failure == "archive conflict" {
				kept, err := os.ReadFile(filepath.Join(dir, "rejected", testLegacyID+".json"))
				if err != nil || string(kept) != "sentinel" {
					t.Fatal("existing archive overwritten")
				}
			}
		})
	}
}

func TestLegacyDisallowsOtherStatesAndIdentities(t *testing.T) {
	if _, err := decodeLegacyItem([]byte(`{"id":"inb-0123456789abcdef","kind":"capsule","status":"pending_approval","capsule":{},"received_at":"2025-01-02T00:00:00Z","session_id":"former","session_id":""}`), testLegacyID); err == nil {
		t.Fatal("accepted ambiguous original session state")
	}
	for _, change := range []func(*model.InboxItem){
		func(x *model.InboxItem) { x.ID = "../../sample" },
		func(x *model.InboxItem) { x.Status = "saved" },
		func(x *model.InboxItem) { x.Kind = "file" },
		func(x *model.InboxItem) { x.SessionID = "session" },
		func(x *model.InboxItem) { x.Sigil = "code" },
		func(x *model.InboxItem) { x.SigilSymbols = []string{"1"} },
		func(x *model.InboxItem) { x.SavedPath = "/sensitive" },
		func(x *model.InboxItem) { x.Transfer = &model.TransferRecord{} },
		func(x *model.InboxItem) { x.Capsule = nil },
		func(x *model.InboxItem) { x.ReceivedAt = "unknown" },
	} {
		dir := privateTestDir(t)
		x := legacyTestItem()
		change(&x)
		exportLegacyItem(t, dir, x)
		m := NewInboxManager(InboxOptions{})
		if err := m.ImportLegacyPending(dir); err == nil {
			m.CloseLegacyPending()
			t.Fatal("accepted invalid original state")
		}
		if m.PendingCount() != 0 {
			t.Fatal("invalid state was loaded")
		}
	}
	dir := privateTestDir(t)
	if err := os.WriteFile(filepath.Join(dir, "unrelated.json"), []byte("ignored"), 0600); err != nil {
		t.Fatal(err)
	}
	m := NewInboxManager(InboxOptions{})
	if err := m.ImportLegacyPending(dir); err != nil {
		t.Fatal(err)
	}
	defer m.CloseLegacyPending()
	if m.PendingCount() != 0 {
		t.Fatal("unknown file imported")
	}
}

func TestLegacyRejectsUnsafePathsAndModes(t *testing.T) {
	for _, which := range []string{"relative", "traversal", "directory mode", "directory link", "parent link", "file link", "archive link", "file mode", "hard link", "invalid JSON"} {
		t.Run(which, func(t *testing.T) {
			dir := privateTestDir(t)
			item := legacyTestItem()
			name := testLegacyID + ".json"
			raw := exportLegacyItem(t, dir, item)
			source := filepath.Join(dir, name)
			path := dir
			var err error
			switch which {
			case "relative":
				path = "relative"
			case "traversal":
				path = dir + "/../" + filepath.Base(dir)
			case "directory mode":
				err = os.Chmod(dir, 0750)
			case "directory link":
				path = filepath.Join(privateTestDir(t), "alias")
				err = os.Symlink(dir, path)
			case "parent link":
				link := filepath.Join(privateTestDir(t), "alias")
				err = os.Symlink(filepath.Dir(dir), link)
				path = filepath.Join(link, filepath.Base(dir))
			case "file link":
				outside := filepath.Join(privateTestDir(t), name)
				if err = os.WriteFile(outside, raw, 0600); err == nil {
					if err = os.Remove(source); err == nil {
						err = os.Symlink(outside, source)
					}
				}
			case "archive link":
				err = os.Symlink(privateTestDir(t), filepath.Join(dir, "rejected"))
			case "file mode":
				err = os.Chmod(source, 0640)
			case "hard link":
				err = os.Link(source, filepath.Join(privateTestDir(t), name))
			case "invalid JSON":
				err = os.WriteFile(source, []byte("{} {}"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			m := NewInboxManager(InboxOptions{})
			if err := m.ImportLegacyPending(path); err == nil {
				m.CloseLegacyPending()
				t.Fatal("unsafe source accepted")
			}
			if m.PendingCount() != 0 {
				t.Fatal("unsafe source loaded")
			}
		})
	}
}
