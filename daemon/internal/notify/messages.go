package notify

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Locale is the language used for native desktop notifications.
type Locale string

const (
	// LocaleZH is the product default (GazeDrop's primary language is Chinese).
	LocaleZH Locale = "zh-CN"
	// LocaleEN is English.
	LocaleEN Locale = "en"
)

// ResolveLocale resolves the notification language from an explicit value,
// then the GAZEDROP_LOCALE / LC_ALL / LC_MESSAGES / LANG environment, falling
// back to zh-CN.
func ResolveLocale(explicit string) Locale {
	if l := NormalizeLocale(explicit); l != "" {
		return l
	}
	for _, key := range []string{"GAZEDROP_LOCALE", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			if l := NormalizeLocale(value); l != "" {
				return l
			}
		}
	}
	return LocaleZH
}

// NormalizeLocale maps a locale tag or environment value to a supported
// Locale. Unknown values return "".
func NormalizeLocale(value string) Locale {
	v := strings.ToLower(strings.TrimSpace(value))
	switch {
	case strings.HasPrefix(v, "zh"):
		return LocaleZH
	case strings.HasPrefix(v, "en"):
		return LocaleEN
	default:
		return ""
	}
}

// Notification is a localized title/subtitle/body triple ready for the native
// notifier.
type Notification struct {
	Title    string
	Subtitle string
	Body     string
}

// Messages holds the localized notification templates for one locale.
type Messages struct {
	Locale Locale
}

// NewMessages returns the templates for locale, defaulting to zh-CN.
func NewMessages(locale Locale) Messages {
	if NormalizeLocale(string(locale)) == "" {
		locale = LocaleZH
	}
	return Messages{Locale: locale}
}

// RedactNotificationFilename applies the notification minimal-information
// policy to a file name: any directory component is stripped (only the base
// name is kept) and the result is capped at 24 runes with an ellipsis. Native
// notifications can linger on the lock screen or appear in screen shares, so
// a full path or long file name must never reach them.
func RedactNotificationFilename(filename string) string {
	name := strings.TrimSpace(filename)
	if name == "" {
		return ""
	}
	// Strip both Unix and Windows-style directory separators (the value may
	// originate from a peer on either OS).
	if idx := strings.LastIndexAny(name, `/\`); idx >= 0 {
		name = name[idx+1:]
	}
	name = strings.TrimSpace(name)
	runes := []rune(name)
	const maxRunes = 24
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return name
}

// HumanSize formats a byte count with binary (1024) units for notifications.
func HumanSize(n int64) string {
	if n < 1024 {
		return strconv.FormatInt(n, 10) + " B"
	}
	value := float64(n)
	units := []string{"KB", "MB", "GB", "TB"}
	i := -1
	for value >= 1024 && i < len(units)-1 {
		value /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", value, units[i])
}

func peerOrLocalized(locale Locale, peer string) string {
	if strings.TrimSpace(peer) != "" {
		return strings.TrimSpace(peer)
	}
	if locale == LocaleEN {
		return "LAN peer"
	}
	return "局域网设备"
}

// FilePending is the consent-gate nudge for an incoming file. The file name is
// passed through RedactNotificationFilename so the notification never carries
// a full path or an unbounded name; size is always included.
func (m Messages) FilePending(peerName, sigil, filename string, size int64) Notification {
	peer := peerOrLocalized(m.Locale, peerName)
	code := strings.TrimSpace(sigil)
	label := RedactNotificationFilename(filename)
	sizeText := HumanSize(size)
	if m.Locale == LocaleEN {
		subtitle := "From " + peer
		if code != "" {
			subtitle += " · code " + code
		}
		body := "A file is waiting for your consent"
		if label != "" {
			body = "“" + label + "” is waiting for your consent"
		}
		body += " (" + sizeText + "). Open GazeDrop to review."
		return Notification{
			Title:    "GazeDrop · File consent required",
			Subtitle: subtitle,
			Body:     body,
		}
	}
	subtitle := "来自 " + peer
	if code != "" {
		subtitle += " · 配对码 " + code
	}
	body := "有文件等待你的同意"
	if label != "" {
		body = "「" + label + "」等待你的同意"
	}
	body += "（" + sizeText + "）。打开 GazeDrop 查看。"
	return Notification{
		Title:    "GazeDrop · 文件待确认",
		Subtitle: subtitle,
		Body:     body,
	}
}

// FileSaved is the completion nudge after the owner approved a file. It is
// intentionally minimal: no file name or path, only the counterpart and size.
func (m Messages) FileSaved(peerName string, size int64) Notification {
	peer := peerOrLocalized(m.Locale, peerName)
	sizeText := HumanSize(size)
	if m.Locale == LocaleEN {
		return Notification{
			Title:    "GazeDrop · Saved",
			Subtitle: "File from " + peer,
			Body:     "File saved to GazeDrop (" + sizeText + ").",
		}
	}
	return Notification{
		Title:    "GazeDrop · 已保存",
		Subtitle: "来自 " + peer + " 的文件",
		Body:     "文件已保存到 GazeDrop（" + sizeText + "）。",
	}
}

// CapsulePending is the consent nudge for an incoming Agent context capsule.
// It carries workspace metadata (repo/branch/intent), never file paths.
func (m Messages) CapsulePending(senderName, sigil, repo, branch, intent string) Notification {
	sender := peerOrLocalized(m.Locale, senderName)
	code := strings.TrimSpace(sigil)
	repo = strings.TrimSpace(repo)
	branch = strings.TrimSpace(branch)
	intent = strings.TrimSpace(intent)
	location := repo
	if branch != "" {
		if location != "" {
			location += " (" + branch + ")"
		} else {
			location = branch
		}
	}
	if m.Locale == LocaleEN {
		subtitle := "Context capsule from " + sender
		if code != "" {
			subtitle += " · code " + code
		}
		body := "A context capsule is waiting for your consent"
		if location != "" {
			body += ": " + location
		}
		if intent != "" {
			body += " — " + intent
		}
		body += "."
		return Notification{
			Title:    "GazeDrop · Context capsule consent required",
			Subtitle: subtitle,
			Body:     body,
		}
	}
	subtitle := "来自 " + sender + " 的上下文胶囊"
	if code != "" {
		subtitle += " · 配对码 " + code
	}
	body := "有上下文胶囊等待你的同意"
	if location != "" {
		body += "：" + location
	}
	if intent != "" {
		body += " — " + intent
	}
	body += "。"
	return Notification{
		Title:    "GazeDrop · 上下文胶囊待确认",
		Subtitle: subtitle,
		Body:     body,
	}
}
