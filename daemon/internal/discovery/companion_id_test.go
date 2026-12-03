package discovery

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestDefaultCompanionIdentitySurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	var group sync.WaitGroup
	ids := make([]string, 8)
	for i := range ids {
		group.Go(func() {
			id, err := CompanionPeerID(dir)
			if err != nil {
				t.Error(err)
			}
			ids[i] = id
		})
	}
	group.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatal("concurrent starts announced different receivers")
		}
	}
	other, err := CompanionPeerID(t.TempDir())
	if err != nil || other == ids[0] {
		t.Fatal("independent staging directories shared an identity")
	}
	if err := os.WriteFile(filepath.Join(dir, "companion-id"), []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CompanionPeerID(dir); err == nil {
		t.Fatal("silently replaced an unreadable receiver identity")
	}
}
