package capsule

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

const sampleExcerptID = "73ea2c28-2668-4dbf-a4c2-5635fb5d37f0"

func TestTextExcerptClosedSchemaAndPreview(t *testing.T) {
	env := func(text string) []byte {
		s, _ := json.Marshal(text)
		return []byte(`{"kind":"text_excerpt","session_id":"pair-test","capsule":{"id":"` + sampleExcerptID + `","summary":` + string(s) + `}}`)
	}
	for _, summary := range []string{"   测试\r\n🟦   ", strings.Repeat("é", 2048), "已清洗 [REDACTED_SECRET]", string(rune(0xfffd))} {
		v, err := DecodeTextExcerpt(env(summary))
		if err != nil || v.Summary != summary {
			t.Fatal("valid preview changed")
		}
	}
	valid := string(env("sample"))
	bad := []string{
		string(env("\t \n")), string(env("raw\u0000control")), string(env("raw\u0085control")),
		string(env(strings.Repeat("é", 2049))), string(env("Bearer " + strings.Repeat("v", 22))),
		valid + `{}`, strings.Replace(valid, "-4dbf-", "-7dbf-", 1),
		strings.Replace(valid, `"summary":`, `"summary":"hidden","summary":`, 1),
		strings.Replace(valid, `"id":`, `"target_agent":"","id":`, 1),
		strings.Replace(valid, `"kind":`, `"Kind":`, 1),
		strings.Replace(valid, `"capsule":`, `"repo_name":"anything","capsule":`, 1),
		strings.Replace(valid, `"sample"`, `"\uD800"`, 1),
		strings.Replace(valid, `"sample"`, `"\uDC02"`, 1),
		strings.Replace(valid, `"sample"`, `"`+string([]byte{0xff})+`"`, 1),
	}
	for i, raw := range bad {
		if _, err := DecodeTextExcerpt([]byte(raw)); err != ErrInvalidExcerpt {
			t.Errorf("accepted invalid excerpt case %d", i)
		}
	}
	pair := strings.Replace(valid, `"sample"`, `"\uD83D\uDE42"`, 1)
	if got, err := DecodeTextExcerpt([]byte(pair)); err != nil || got.Summary != "🙂" {
		t.Fatal("valid escaped pair failed")
	}
}

func TestExcerptCapacityLifecycleAndFailedSave(t *testing.T) {
	dir := t.TempDir()
	m := NewInboxManager(InboxOptions{InboxDir: dir})
	now := time.Now()
	session := model.GazeSession{SessionID: "sid", PeerID: "peer", ExpiresAt: now.Add(time.Minute).UTC().Format(time.RFC3339Nano)}
	offer := func(i int) (TextReceipt, error) {
		return m.ReceiveTextExcerpt(TextExcerpt{SessionID: "sid", CapsuleID: fmt.Sprintf("10000000-0000-4000-8000-%012x", i), Summary: "approved text"}, session, "proof")
	}
	var first TextReceipt
	for i := range maxPendingExcerpts {
		r, err := offer(i)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = r
		}
	}
	if _, err := offer(999); err != ErrExcerptCapacity {
		t.Fatal("pending limit missing")
	}
	if _, err := m.Approve(t.Context(), first.ID, ApproveOptions{Action: "save"}); err != nil {
		t.Fatal(err)
	}
	saved, _ := m.Get(first.ID)
	if saved.Capsule != nil {
		t.Fatal("saved text retained")
	}
	extra, err := offer(999)
	if err != nil {
		t.Fatal(err)
	}
	for i := maxPendingExcerpts; i < maxStoredExcerpts-1; i++ {
		if _, err := m.Reject(extra.ID, ""); err != nil {
			t.Fatal(err)
		}
		extra, err = offer(i)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.Reject(extra.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := offer(888); err != ErrExcerptCapacity {
		t.Fatal("aggregate limit missing")
	}
	m.PruneTextExcerpts(now.Add(2 * time.Minute))
	if _, ok := m.TextExcerptReceipt(first.ID, first.CapsuleID, session, "proof"); ok {
		t.Fatal("expired token remains usable")
	}
	if m.excerpts[first.CapsuleID].tokenHash != ([sha256.Size]byte{}) {
		t.Fatal("expired token hash retained")
	}
	m.PruneTextExcerpts(now.Add(2 * time.Hour))
	if _, ok := m.Get(first.ID); ok {
		t.Fatal("terminal metadata retained")
	}
	if _, ok := m.Get(extra.ID); ok {
		t.Fatal("rejected metadata retained")
	}
	if _, err := os.Stat(saved.SavedPath); err != nil {
		t.Fatal("pruning removed owner file")
	}
	if m.PendingCount() != maxPendingExcerpts-1 {
		t.Fatal("pending text removed on auth expiry")
	}
	m.PruneTextExcerpts(now.Add(25 * time.Hour))
	if m.PendingCount() != 0 || len(m.excerpts) != 0 {
		t.Fatal("unanswered excerpts not released")
	}
	badDir := filepath.Join(dir, "not-a-dir")
	os.WriteFile(badDir, []byte("existing"), 0600)
	m = NewInboxManager(InboxOptions{InboxDir: badDir})
	r, err := offer(222)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Approve(t.Context(), r.ID, ApproveOptions{Action: "save"}); err == nil {
		t.Fatal("failed write marked saved")
	}
	got, _ := m.Get(r.ID)
	if got.Status != "pending_approval" || got.Capsule == nil {
		t.Fatal("failed write lost pending preview")
	}
}

func TestExcerptCompetingDecisions(t *testing.T) {
	for range 15 {
		m := NewInboxManager(InboxOptions{InboxDir: t.TempDir()})
		s := model.GazeSession{SessionID: "sid", PeerID: "peer", ExpiresAt: time.Now().Add(time.Hour).Format(time.RFC3339Nano)}
		r, _ := m.ReceiveTextExcerpt(TextExcerpt{SessionID: s.SessionID, CapsuleID: sampleExcerptID, Summary: "one decision"}, s, "dummy")
		ch := make(chan error, 2)
		go func() { _, err := m.Approve(t.Context(), r.ID, ApproveOptions{Action: "save"}); ch <- err }()
		go func() { _, err := m.Reject(r.ID, ""); ch <- err }()
		a, b := <-ch, <-ch
		if (a == nil) == (b == nil) {
			t.Fatal("expected one winning terminal decision")
		}
		out, _ := m.Get(r.ID)
		list, _ := os.ReadDir(m.opts.InboxDir)
		if out.Status == "rejected" && len(list) > 0 || out.Status == "saved" && len(list) != 1 {
			t.Fatal("final receipt disagrees with disk")
		}
	}
}

func TestExcerptPublicationReconcilesOnlyItsOwnFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "item.txt")
	var proof os.FileInfo
	if err := saveExcerpt(path, "approved", &proof); err != nil {
		t.Fatal(err)
	}
	if proof == nil {
		t.Fatal("missing temporary publication identity")
	}
	if err := saveExcerpt(path, "approved", &proof); err != nil {
		t.Fatal("did not finish existing linked receipt", err)
	}
	other := filepath.Join(dir, "other.txt")
	if err := os.WriteFile(other, []byte("owner selected"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	if err := saveExcerpt(path, "approved", &proof); !errors.Is(err, os.ErrExist) {
		t.Fatal("reused a different file")
	}
	if err := removePartialExcerpt(path, proof); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != "owner selected" {
		t.Fatal("removed a replacement file")
	}
}

func TestExcerptCannotArriveOrBeSavedPastItsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		m := NewInboxManager(InboxOptions{InboxDir: t.TempDir()})
		s := model.GazeSession{SessionID: "local", PeerID: "peer", ExpiresAt: now.Add(time.Second).Format(time.RFC3339Nano)}
		e := TextExcerpt{SessionID: s.SessionID, CapsuleID: sampleExcerptID, Summary: "legitimate preview"}
		r, err := m.ReceiveTextExcerpt(e, s, "fixture")
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		if _, err = m.ReceiveTextExcerpt(e, s, "fixture"); err != ErrExcerptPairing {
			t.Fatal("expired pairing accepted submission")
		}
		time.Sleep(pendingExcerptTTL)
		if _, err = m.Approve(t.Context(), r.ID, ApproveOptions{Action: "save"}); err == nil {
			t.Fatal("expired pending excerpt could be saved")
		}
		files, _ := os.ReadDir(m.opts.InboxDir)
		if len(files) > 0 {
			t.Fatal("expired preview saved a file")
		}
	})
}
