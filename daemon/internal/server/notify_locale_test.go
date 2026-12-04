package server

import (
	"testing"

	"github.com/Boulea7/gazedrop-xr/daemon/internal/notify"
)

// TestServerWiresNotifyLocale verifies T42 locale plumbing from Config into the
// shared Notifier used by the inbox and transfer subsystems.
func TestServerWiresNotifyLocale(t *testing.T) {
	en := New(Config{
		PeerID:        "gd-notify-en",
		DisplayName:   "NotifyEn",
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
		NotifyLocale:  "en",
	})
	defer en.Stop()
	if en.Notifier == nil || en.Notifier.Locale != notify.LocaleEN {
		t.Fatalf("expected English notifier locale, got %+v", en.Notifier)
	}

	zh := New(Config{
		PeerID:        "gd-notify-zh",
		DisplayName:   "NotifyZh",
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
		NotifyLocale:  "zh-CN",
	})
	defer zh.Stop()
	if zh.Notifier == nil || zh.Notifier.Locale != notify.LocaleZH {
		t.Fatalf("expected Chinese notifier locale, got %+v", zh.Notifier)
	}

	// Empty explicit locale resolves via environment/default and must be a
	// supported locale.
	auto := New(Config{
		PeerID:        "gd-notify-auto",
		DisplayName:   "NotifyAuto",
		DisableMDNS:   true,
		DisableScan:   true,
		DisableNotify: true,
	})
	defer auto.Stop()
	if auto.Notifier == nil || (auto.Notifier.Locale != notify.LocaleZH && auto.Notifier.Locale != notify.LocaleEN) {
		t.Fatalf("expected resolved supported locale, got %q", auto.Notifier.Locale)
	}
}
