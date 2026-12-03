package discovery

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

type peerResponse func(*http.Request) (*http.Response, error)

func (f peerResponse) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestOwnerForwardUsesIndependentLeaseAndLiveLANFallback(t *testing.T) {
	now := time.Now().UTC()
	var events []model.IdentityCard
	reg := NewRegistry(Options{PeerID: "self", DisableMDNS: true, DisableScan: true, PeerTTL: 90 * time.Second,
		OnPeerUpdated: func(card model.IdentityCard) { events = append(events, card) }})
	const id = "gd-pico-fixture"
	lan := model.IdentityCard{PeerID: id, Hostname: "fixture.local", Addresses: []string{"192.0.2.5"}, Port: 9498, Source: "mdns"}
	forward := model.IdentityCard{PeerID: id, Hostname: "fixture.local", Addresses: []string{"127.0.0.1"}, Port: 24998, Source: "user-supplied"}
	if !reg.upsertPeer(lan, false, false, now) || !reg.upsertPeer(forward, false, true, now.Add(time.Second)) {
		t.Fatal("failed to register both routes")
	}
	reg.upsertPeer(lan, false, false, now.Add(40*time.Second))
	// The 45-second owner heartbeat renews its own route.
	reg.upsertPeer(forward, false, true, now.Add(45*time.Second))
	lan.Port = 9497
	reg.upsertPeer(lan, false, false, now.Add(130*time.Second))
	if len(events) != 3 || events[2].Source != OwnerForwardSource {
		t.Fatal("hidden LAN update replaced the visible route")
	}
	if url, card, ok := reg.ResolvePeerURL(id, ""); !ok || url != "http://127.0.0.1:24998" || card.Hostname != "127.0.0.1" {
		t.Fatal("owner forward not preferred")
	}
	if lost := reg.ReapExpired(now.Add(134 * time.Second)); len(lost) != 0 {
		t.Fatal("fresh forward expired early")
	}
	if lost := reg.ReapExpired(now.Add(135 * time.Second)); len(lost) != 0 {
		t.Fatal("peer lost despite a live secondary observation")
	}
	if url, card, ok := reg.ResolvePeerURL(id, ""); !ok || url != "http://192.0.2.5:9497" || card.Source != "mdns" {
		t.Fatal("owner lease was renewed by ordinary discovery")
	}
	if len(events) != 4 || events[3].Port != 9497 {
		t.Fatal("WebSocket subscribers were not told of the fallback")
	}
	if lost := reg.ReapExpired(now.Add(221 * time.Second)); len(lost) != 1 {
		t.Fatal("stale fallback did not expire")
	}
	// An ordinary announcement can also trigger the fallback without waiting for the reaper.
	reg.upsertPeer(forward, false, true, now.Add(-100*time.Second))
	reg.upsertPeer(lan, false, false, now)
	if url, _, ok := reg.ResolvePeerURL(id, ""); !ok || url != "http://192.0.2.5:9497" {
		t.Fatal("announcement did not replace expired forward")
	}
}

func TestHydrationCannotReplaceOwnerRoute(t *testing.T) {
	now := time.Now().UTC()
	lan := model.IdentityCard{PeerID: "headset", Addresses: []string{"192.0.2.5"}, Port: 9498, Source: "mdns"}
	forward := model.IdentityCard{PeerID: "headset", Addresses: []string{"::1"}, Port: 24998}
	upstream := lan
	upstream.DisplayName = "Hydrated LAN display name"
	upstream.Source = OwnerForwardSource
	raw, err := json.Marshal(upstream)
	if err != nil {
		t.Fatal(err)
	}
	reg := NewRegistry(Options{PeerID: "self", DisableMDNS: true, DisableScan: true, PeerTTL: 90 * time.Second,
		HTTPClient: &http.Client{Transport: peerResponse(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != "http://192.0.2.5:9498/api/v1/self" {
				t.Error("hydrated wrong endpoint")
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(raw))), Header: make(http.Header)}, nil
		})}})
	reg.upsertPeer(forward, false, true, now.Add(-60*time.Second))
	reg.hydratePeer(lan)
	list := reg.ListPeers()
	if len(list) != 1 || list[0].Source != OwnerForwardSource || list[0].Port != 24998 {
		t.Fatal("hydrated response displaced owner route")
	}
	reg.ReapExpired(now.Add(31 * time.Second))
	if card, ok := reg.GetPeer("headset"); !ok || card.Source != "mdns" || card.Port != 9498 || card.DisplayName != upstream.DisplayName {
		t.Fatal("hydration did not remain an independently expiring LAN observation")
	}
	if reg.UpsertPeer(forward, false) {
		t.Fatal("ordinary update could create a local route")
	}
	reg.upsertPeer(forward, false, true, now.Add(-91*time.Second))
	reg.ReapExpired(now.Add(200 * time.Second))
	if _, ok := reg.GetPeer("headset"); ok {
		t.Fatal("stale forwarding-only peer retained")
	}
}
