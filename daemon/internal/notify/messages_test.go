package notify

import (
	"strings"
	"testing"
)

func TestResolveLocale(t *testing.T) {
	// Clear every environment source so the default is deterministic.
	for _, key := range []string{"GAZEDROP_LOCALE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		t.Setenv(key, "")
	}
	if got := ResolveLocale(""); got != LocaleZH {
		t.Fatalf("empty environment must default to zh-CN, got %q", got)
	}
	if got := ResolveLocale("en-US"); got != LocaleEN {
		t.Fatalf("explicit en-US -> %q", got)
	}
	if got := ResolveLocale("zh-Hant"); got != LocaleZH {
		t.Fatalf("explicit zh-Hant -> %q", got)
	}
	if got := ResolveLocale("fr-FR"); got != LocaleZH {
		t.Fatalf("unsupported explicit locale must fall back to zh-CN, got %q", got)
	}

	t.Setenv("LANG", "en_US.UTF-8")
	if got := ResolveLocale(""); got != LocaleEN {
		t.Fatalf("LANG=en_US.UTF-8 -> %q", got)
	}
	t.Setenv("LC_ALL", "zh_CN.UTF-8")
	if got := ResolveLocale(""); got != LocaleZH {
		t.Fatalf("LC_ALL=zh_CN.UTF-8 must take precedence over LANG, got %q", got)
	}
	t.Setenv("GAZEDROP_LOCALE", "en")
	if got := ResolveLocale(""); got != LocaleEN {
		t.Fatalf("GAZEDROP_LOCALE must take precedence, got %q", got)
	}
}

func TestRedactNotificationFilename(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"plain", "report.pdf", "report.pdf"},
		{"unix path", "/home/tester/Documents/secret-id_rsa", "secret-id_rsa"},
		{"macos path", "/Users/tester/Documents/secret-id_rsa", "secret-id_rsa"},
		{"windows path", `C:\Users\tester\Documents\报告.txt`, "报告.txt"},
		{"empty", "", ""},
		{"whitespace", "   ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := RedactNotificationFilename(tc.in); got != tc.want {
				t.Fatalf("RedactNotificationFilename(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	long := strings.Repeat("密", 60) + ".zip"
	redacted := RedactNotificationFilename("/home/owner/" + long)
	if len([]rune(redacted)) > 24 {
		t.Fatalf("redacted name too long: %d runes", len([]rune(redacted)))
	}
	if !strings.HasSuffix(redacted, "…") {
		t.Fatalf("truncated name must end with ellipsis, got %q", redacted)
	}
	if strings.Contains(redacted, "/") || strings.Contains(redacted, `\`) {
		t.Fatalf("redacted name must not contain path separators: %q", redacted)
	}
}

func TestNotificationTemplatesBilingual(t *testing.T) {
	sigil := "◈ ⬡ △ ⌘"
	filename := "会议摘要 + 1.txt"
	for _, locale := range []Locale{LocaleZH, LocaleEN} {
		msgs := NewMessages(locale)
		pending := msgs.FilePending("StudioMac", sigil, filename, 15*1024*1024)
		saved := msgs.FileSaved("StudioMac", 15*1024*1024)
		capsule := msgs.CapsulePending("Codex", sigil, "gazedrop-xr", "main", "Run unit tests")

		all := pending.Title + "|" + pending.Subtitle + "|" + pending.Body +
			"||" + saved.Title + "|" + saved.Subtitle + "|" + saved.Body +
			"||" + capsule.Title + "|" + capsule.Subtitle + "|" + capsule.Body

		if !strings.Contains(pending.Subtitle, sigil) || !strings.Contains(capsule.Subtitle, sigil) {
			t.Errorf("[%s] sigil missing from subtitles: %q / %q", locale, pending.Subtitle, capsule.Subtitle)
		}
		if !strings.Contains(pending.Body, HumanSize(15*1024*1024)) || !strings.Contains(saved.Body, HumanSize(15*1024*1024)) {
			t.Errorf("[%s] size missing from bodies: %q / %q", locale, pending.Body, saved.Body)
		}

		if locale == LocaleZH {
			for _, want := range []string{"文件待确认", "已保存", "上下文胶囊待确认", "配对码", "等待你的同意", "已保存到 GazeDrop"} {
				if !strings.Contains(all, want) {
					t.Errorf("[zh] template missing %q\nfull: %s", want, all)
				}
			}
			// The redacted Chinese file name (short enough here) is shown in the
			// consent nudge; the saved nudge never carries a file name.
			if !strings.Contains(pending.Body, filename) {
				t.Errorf("[zh] pending body should carry the redacted short name: %q", pending.Body)
			}
			if strings.Contains(saved.Body, filename) {
				t.Errorf("[zh] saved notification must not carry the file name: %q", saved.Body)
			}
		} else {
			for _, want := range []string{"File consent required", "Saved", "Context capsule consent required", "code", "waiting for your consent", "saved to GazeDrop"} {
				if !strings.Contains(all, want) {
					t.Errorf("[en] template missing %q\nfull: %s", want, all)
				}
			}
			if strings.Contains(saved.Body, filename) {
				t.Errorf("[en] saved notification must not carry the file name: %q", saved.Body)
			}
		}
	}
}

// TestFileNotificationPolicyNoFullFilename is the T42 policy assertion: even
// for an adversarial long path/name, no rendered file notification may contain
// the full path or the untruncated file name.
func TestFileNotificationPolicyNoFullFilename(t *testing.T) {
	longName := strings.Repeat("机密文件名", 20) + ".zip" // 100+ runes
	adversarial := "/srv/gazedrop-secret-staging/" + longName
	uniqueTail := longName[len(longName)-12:]

	for _, locale := range []Locale{LocaleZH, LocaleEN} {
		msgs := NewMessages(locale)
		pending := msgs.FilePending("Peer", "◈", adversarial, 1024)
		saved := msgs.FileSaved("Peer", 1024)
		for label, text := range map[string]string{
			"pending-title":    pending.Title,
			"pending-subtitle": pending.Subtitle,
			"pending-body":     pending.Body,
			"saved-title":      saved.Title,
			"saved-subtitle":   saved.Subtitle,
			"saved-body":       saved.Body,
		} {
			if strings.Contains(text, adversarial) {
				t.Errorf("[%s/%s] notification leaks full path: %q", locale, label, text)
			}
			if strings.Contains(text, uniqueTail) {
				t.Errorf("[%s/%s] notification leaks untruncated file name tail: %q", locale, label, text)
			}
		}
		if !strings.Contains(pending.Body, "…") {
			t.Errorf("[%s] pending body should use the redaction ellipsis for a long name: %q", locale, pending.Body)
		}
	}
}

func TestEventMethodsNilAndDisabledSafe(t *testing.T) {
	var nilNotifier *Notifier
	nilNotifier.NotifyFilePending("p", "c", "f.txt", 1)
	nilNotifier.NotifyFileSaved("p", 1)
	nilNotifier.NotifyCapsulePending("s", "c", "r", "b", "i")

	disabled := NewWithLocale(false, LocaleZH)
	disabled.NotifyFilePending("p", "c", "f.txt", 1)
	disabled.NotifyFileSaved("p", 1)
	disabled.NotifyCapsulePending("s", "c", "r", "b", "i")
	if disabled.Locale != LocaleZH {
		t.Fatalf("disabled notifier locale = %q", disabled.Locale)
	}
}
