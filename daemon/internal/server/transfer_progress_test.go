package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestCompanionCorrelatesSameNameProgressAndReceiptDecisions(t *testing.T) {
	sender, local, _, _ := newTestNode(t, "sender", "Sender", "mac")
	receiver, _, _, _ := newTestNode(t, "receiver", "Receiver", "pico-space-pro")
	var pauseReceipts atomic.Bool
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if pauseReceipts.Load() && strings.HasSuffix(r.URL.Path, "/receipt") {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		receiver.Handler().ServeHTTP(w, r)
	}))
	defer remote.Close()
	session, err := sender.Handshake.InitiateWithPeer(t.Context(), remote.URL, sender.Registry.Self(), 900, true)
	if err != nil {
		t.Fatal(err)
	}
	send := func(id string, wantStatus int) {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for name, value := range map[string]string{"transfer_id": id, "target_url": remote.URL, "session_id": session.SessionID} {
			if err := form.WriteField(name, value); err != nil {
				t.Fatal(err)
			}
		}
		file, err := form.CreateFormFile("file", "same.txt")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte("sample")); err != nil {
			t.Fatal(err)
		}
		if err := form.Close(); err != nil {
			t.Fatal(err)
		}
		resp, err := local.Client().Post(local.URL+"/api/v1/beam/file", form.FormDataContentType(), &body)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != wantStatus {
			t.Fatalf("%s returned %d, want %d", id, resp.StatusCode, wantStatus)
		}
		if wantStatus == http.StatusOK {
			var rec model.TransferRecord
			if err := json.NewDecoder(resp.Body).Decode(&rec); err != nil || rec.TransferID != id || rec.Status != "pending_approval" || rec.RecipientDecision != "" {
				t.Fatalf("invalid initial receipt for %s", id)
			}
		}
	}
	check := func(id, status, decision, lookup string) {
		t.Helper()
		resp, err := local.Client().Get(local.URL + "/api/v1/transfers/" + id)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var rec model.TransferRecord
		if err := json.NewDecoder(resp.Body).Decode(&rec); err != nil || resp.StatusCode != http.StatusOK || rec.TransferID != id || rec.Status != status || rec.RecipientDecision != decision || rec.ReceiptCheck != lookup {
			t.Fatalf("%s got status=%q decision=%q check=%q", id, rec.Status, rec.RecipientDecision, rec.ReceiptCheck)
		}
	}
	events, cancel := sender.Hub.Subscribe()
	defer cancel()
	send("same-1", http.StatusOK)
	send("same-2", http.StatusOK)
	send("same-3", http.StatusOK)
	send("same-1", http.StatusConflict)
	send("invalid id", http.StatusBadRequest)
	progress := map[string]int64{}
	for len(events) > 0 {
		event := <-events
		if record, ok := event.Payload.(model.TransferRecord); ok && event.Type == "transfer.progress" && record.Status == "in_progress" {
			progress[record.TransferID] = record.BytesSent
		}
	}
	if len(progress) != 3 || progress["same-1"] != 6 || progress["same-2"] != 6 || progress["same-3"] != 6 {
		t.Fatal("progress was lost or attributed to another upload")
	}
	pauseReceipts.Store(true)
	check("same-1", "pending_approval", "", "unavailable")
	pauseReceipts.Store(false)
	check("same-1", "pending_approval", "", "")
	items := receiver.Inbox.List("pending_approval")
	if len(items) != 3 {
		t.Fatalf("got %d offers after a duplicate request", len(items))
	}
	for _, item := range items {
		switch item.Transfer.TransferID {
		case "same-1":
			_, err = receiver.Inbox.Approve(t.Context(), item.ID, capsule.ApproveOptions{Action: "save"})
		case "same-2":
			_, err = receiver.Inbox.Reject(item.ID, "declined")
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	check("same-1", "completed", "saved", "")
	check("same-2", "rejected", "rejected", "")
	sender.Handshake.Revoke(session.SessionID)
	check("same-1", "completed", "saved", "")
	check("same-3", "pending_approval", "", "pairing_expired")
}
