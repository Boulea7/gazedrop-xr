package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/discovery"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

func TestOnlyOwnerCanAnnounceForward(t *testing.T) {
	s := New(Config{PeerID: "self", DisableMDNS: true, DisableNotify: true, DisableScan: true})
	defer s.Stop()
	owner := "127.0.0.1:24999"
	local := "127.0.0.1:23000"
	lan := "192.0.2.6:40000"
	call := func(card model.IdentityCard, from, host, origin string) int {
		data, err := json.Marshal(card)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "/api/v1/peers/announce", bytes.NewReader(data))
		r.Host, r.RemoteAddr = host, from
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		r.Header.Set("X-Forwarded-Host", owner)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		return w.Code
	}
	pin := model.IdentityCard{PeerID: "headset", Addresses: []string{"127.0.0.1"}, Hostname: "fixture.local", Port: 24998, Source: discovery.OwnerForwardSource}
	for _, test := range []struct{ from, host, origin string }{
		{lan, owner, ""}, {local, "peer.gazedrop.invalid", ""}, {local, owner, "http://localhost:3100"}, {local, owner, "https://example.invalid"},
	} {
		if status := call(pin, test.from, test.host, test.origin); status != http.StatusForbidden {
			t.Errorf("non-owner local route status %d", status)
		}
	}
	if _, ok := s.Registry.GetPeer(pin.PeerID); ok {
		t.Fatal("non-owner created an entry")
	}
	for _, alter := range []func(*model.IdentityCard){
		func(c *model.IdentityCard) { c.Port = 22 }, func(c *model.IdentityCard) { c.Port = 65536 }, func(c *model.IdentityCard) { c.PeerID = "../fixture" },
		func(c *model.IdentityCard) { c.PeerID = "self" }, func(c *model.IdentityCard) { c.Addresses = []string{"127.0.0.1", "192.0.2.5"} },
		func(c *model.IdentityCard) { c.Addresses = []string{"localhost"} }, func(c *model.IdentityCard) { c.Addresses = []string{"0.0.0.0"} },
	} {
		bad := pin
		alter(&bad)
		if status := call(bad, local, owner, ""); status != http.StatusBadRequest {
			t.Errorf("invalid local route status %d", status)
		}
	}
	regular := model.IdentityCard{PeerID: pin.PeerID, Addresses: []string{"192.0.2.23"}, Port: 9498, Source: discovery.OwnerForwardSource}
	if status := call(regular, lan, owner, ""); status != http.StatusOK {
		t.Fatalf("ordinary LAN status %d", status)
	}
	if card, _ := s.Registry.GetPeer(pin.PeerID); card.Source != "announce" || card.Port != 9498 {
		t.Fatal("public announcement spoofed owner source")
	}
	pin.Source = "mdns"
	if status := call(pin, local, owner, "http://"+owner); status != http.StatusOK {
		t.Fatalf("actual owner status %d", status)
	}
	if status := call(regular, lan, "peer.gazedrop.invalid", ""); status != http.StatusOK {
		t.Fatal("LAN observation refused during owner lease")
	}
	if url, card, ok := s.Registry.ResolvePeerURL(pin.PeerID, ""); !ok || url != "http://127.0.0.1:24998" || card.Source != discovery.OwnerForwardSource {
		t.Fatal("ordinary LAN update displaced a local owner route")
	}
}
