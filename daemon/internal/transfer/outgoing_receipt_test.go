package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/events"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestReceiptDenialRequiresKnownProtocolError(t *testing.T) {
	const known = `{"error":"receipt_access_ended"}`
	for _, tc := range []struct {
		name, contentType, body string
		status                  int
		ended                   bool
	}{
		{"Go", "application/json; charset=utf-8", `{"error":"invalid or expired Gaze-Lock session token","status":401}`, 401, true},
		{"Android", "application/json", `{"error":"invalid_session_token"}`, 403, true},
		{"receipt expired", "application/json", known, 410, true},
		{"proxy", "text/html", known, 403, false},
		{"gateway login", "application/json", `{"error":"login required"}`, 401, false},
		{"wrong status", "application/json", `{"error":"invalid_session_token","status":401}`, 403, false},
		{"non-numeric status", "application/json", `{"error":"invalid_session_token","status":"403"}`, 403, false},
		{"invalid suffix", "application/json", known + "!", 401, false},
		{"two values", "application/json", known + known, 401, false},
		{"too large", "application/json", known + strings.Repeat(" ", 1024), 401, false},
		{"boundary", "application/json", known + strings.Repeat(" ", 1024-len(known)), 401, true},
		{"unknown route", "application/json", known, 404, false},
		{"server error", "application/json", known, 502, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: http.Header{"Content-Type": {tc.contentType}}, ContentLength: -1}
			if got := receiptAccessEnded(resp); got != tc.ended {
				t.Fatalf("interpreted denial as %v, want %v", got, tc.ended)
			}
		})
	}
}

func TestReceiptPeerIdentityRequiresOriginalAnonymousEndpoint(t *testing.T) {
	var redirected atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected.Add(1)
	}))
	defer other.Close()
	for _, tc := range []struct {
		name, contentType, body string
		status                  int
		match                   bool
	}{
		{"original", "application/json; charset=utf-8", `{"peer_id":"original"}`, 200, true},
		{"reused endpoint", "application/json", `{"peer_id":"different"}`, 200, false},
		{"missing self", "application/json", `{}`, 404, false},
		{"redirect", "application/json", `{"peer_id":"original"}`, 307, false},
		{"proxy", "text/html", `{"peer_id":"original"}`, 200, false},
		{"too large", "application/json", `{"peer_id":"original"}` + strings.Repeat(" ", 16*1024), 200, false},
		{"trailing input", "application/json", `{"peer_id":"original"}{}`, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.RequestURI() != "/api/v1/self" || r.Header.Get("Authorization") != "" || r.Header.Get("X-GazeDrop-Session") != "" || r.Header.Get("Cookie") != "" {
					t.Error("expected an anonymous public identity lookup")
				}
				w.Header().Set("Content-Type", tc.contentType)
				w.Header().Set("Location", other.URL)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer peer.Close()
			jar, _ := cookiejar.New(nil)
			target, _ := url.Parse(peer.URL)
			jar.SetCookies(target, []*http.Cookie{{Name: "test", Value: "fixture"}})
			mgr := NewManager(Options{DownloadsDir: t.TempDir(), StagingDir: t.TempDir(), HTTPClient: &http.Client{Jar: jar}})
			if got := mgr.receiptPeerMatches(t.Context(), peer.URL, "original"); got != tc.match {
				t.Fatalf("identity match %v, want %v", got, tc.match)
			}
		})
	}
	if redirected.Load() != 0 {
		t.Fatal("identity probe followed a redirect")
	}
}

// Each poll starts against the same pending file. Gates order the responses
// without sleeps and exercise both the returned copy and the published record.
func TestConcurrentFileReceiptDecisionWins(t *testing.T) {
	for _, test := range []struct {
		first, second, finalStatus, finalCheck, finalDecision string
	}{
		{"access_ended", "saved", "completed", "", "saved"},
		{"saved", "access_ended", "completed", "", "saved"},
		{"rejected", "unavailable", "rejected", "", "rejected"},
		{"access_ended", "pending", "pending_approval", "access_ended", ""},
		{"pairing_expired", "rejected", "rejected", "", "rejected"},
		{"pairing_expired", "unavailable", "pending_approval", "pairing_expired", ""},
		{"rejected", "saved", "rejected", "", "rejected"},
	} {
		t.Run(test.first+"_then_"+test.second, func(t *testing.T) {
			payload := []byte("test")
			sum := sha256.Sum256(payload)
			receipt := model.TransferRecord{
				TransferID: "receiver-id", SessionID: "pair", PeerID: "sender", Direction: "receive",
				Status: "pending_approval", SHA256Verified: true, SHA256: hex.EncodeToString(sum[:]), BytesSent: 4, TotalBytes: 4,
			}
			gates := make(chan chan string, 3)
			var selfChecks atomic.Int32
			peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/api/v1/self":
					selfChecks.Add(1)
					io.WriteString(w, `{"peer_id":"receiver"}`)
				case "/api/v1/transfers/upload":
					json.NewEncoder(w).Encode(receipt)
				case "/api/v1/transfers/receiver-id/receipt":
					if r.Header.Get("Authorization") != "Bearer fixture" || r.Header.Get("X-GazeDrop-Session") != "pair" {
						t.Error("wrong receipt pairing")
					}
					gate := make(chan string, 1)
					gates <- gate
					select {
					case result := <-gate:
						reply := receipt
						switch result {
						case "access_ended":
							w.WriteHeader(401)
							io.WriteString(w, `{"error":"invalid_session_token"}`)
							return
						case "unavailable":
							w.WriteHeader(503)
							return
						case "saved":
							reply.Status, reply.RecipientDecision = "completed", "saved"
						case "rejected":
							reply.Status, reply.RecipientDecision = "rejected", "rejected"
						case "pending":
						default:
							t.Errorf("unexpected test outcome %q", result)
						}
						json.NewEncoder(w).Encode(reply)
					case <-r.Context().Done():
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer peer.Close()
			hub := events.NewHub()
			mgr := NewManager(Options{DownloadsDir: t.TempDir(), StagingDir: t.TempDir(), LocalPeerID: "sender", Hub: hub})
			sess := model.GazeSession{SessionID: "pair", SessionToken: "fixture", Status: "locked", TargetURL: peer.URL, PeerID: "receiver"}
			rec, err := mgr.SendFile(t.Context(), SendParams{TargetURL: peer.URL, SessionID: "pair", SessionToken: "fixture", PeerID: "receiver", Content: payload})
			if err != nil {
				t.Fatal(err)
			}
			updates, cancel := hub.Subscribe()
			defer cancel()
			poll := func() (chan string, chan model.TransferRecord) {
				done := make(chan model.TransferRecord, 1)
				go func() { state, _ := mgr.RefreshReceipt(t.Context(), rec, sess); done <- state }()
				return <-gates, done
			}
			var first chan string
			var done chan model.TransferRecord
			if test.first != "pairing_expired" {
				first, done = poll()
			}
			second, finished := poll()
			if first == nil {
				latest, _ := mgr.RefreshReceipt(t.Context(), rec, model.GazeSession{})
				if latest.ReceiptCheck != "pairing_expired" {
					t.Fatal("local closure missing")
				}
			} else {
				first <- test.first
				<-done
			}
			second <- test.second
			last := <-finished
			assertResult := func(r model.TransferRecord) {
				t.Helper()
				if r.Status != test.finalStatus || r.RecipientDecision != test.finalDecision || r.ReceiptCheck != test.finalCheck || r.SHA256 != receipt.SHA256 || !r.SHA256Verified || r.TotalBytes != 4 || r.BytesSent != 4 {
					t.Fatalf("status=%q decision=%q access=%q", r.Status, r.RecipientDecision, r.ReceiptCheck)
				}
			}
			assertResult(last)
			assertResult(mgr.List()[0])
			var finalEvent model.TransferRecord
			for len(updates) > 0 {
				finalEvent = (<-updates).Payload.(model.TransferRecord)
			}
			assertResult(finalEvent)
			// A stale UI request must return from local state, even with the old session.
			latest, err := mgr.RefreshReceipt(t.Context(), rec, sess)
			if err != nil {
				t.Fatal(err)
			}
			assertResult(latest)
			var wantProbes int32
			if test.first == "access_ended" {
				wantProbes = 1
			}
			if len(gates) != 0 || selfChecks.Load() != wantProbes {
				t.Fatal("extra outbound lookup after closure")
			}
		})
	}
}

func TestReceiptRefreshKeepsOriginalPairingAndDestination(t *testing.T) {
	var calls atomic.Int32
	sum := sha256.Sum256(nil)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			calls.Add(1)
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"transfer_id":"original","session_id":"pair","status":"pending_approval","bytes_sent":0,"total_bytes":0,"sha256_verified":true,"sha256":"%x"}`, sum)
	}))
	defer peer.Close()
	m := NewManager(Options{DownloadsDir: t.TempDir(), StagingDir: t.TempDir()})
	rec, err := m.SendFile(t.Context(), SendParams{TargetURL: peer.URL, PeerID: "receiver", SessionID: "pair", SessionToken: "original-token"})
	if err != nil {
		t.Fatal(err)
	}
	paired := model.GazeSession{SessionID: "pair", SessionToken: "original-token", Status: "locked", TargetURL: peer.URL, PeerID: "receiver"}
	for _, change := range []func(*model.GazeSession){
		func(s *model.GazeSession) { s.PeerID = "other" },
		func(s *model.GazeSession) { s.TargetURL = peer.URL + "/different" },
		func(s *model.GazeSession) { s.SessionID = "different" },
		func(s *model.GazeSession) { s.SessionToken = "new-token" },
	} {
		sess := paired
		change(&sess)
		got, err := m.RefreshReceipt(t.Context(), rec, sess)
		if err == nil || got.ReceiptCheck != "unavailable" || got.Status != "pending_approval" || got.RecipientDecision != "" {
			t.Fatal("accepted replacement pairing")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("contacted an unbound destination")
	}
}
