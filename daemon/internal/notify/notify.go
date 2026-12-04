package notify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Notifier delivers native desktop notifications without shell interpolation.
type Notifier struct {
	Enabled bool
	Locale  Locale
}

// New creates a Notifier with the locale resolved from the environment and the
// zh-CN product default. On macOS it uses osascript; on other platforms it is
// a safe no-op.
func New(enabled bool) *Notifier {
	return NewWithLocale(enabled, ResolveLocale(""))
}

// NewWithLocale creates a Notifier using an explicit locale; an empty or
// unsupported locale falls back to environment resolution.
func NewWithLocale(enabled bool, locale Locale) *Notifier {
	if NormalizeLocale(string(locale)) == "" {
		locale = ResolveLocale("")
	}
	return &Notifier{Enabled: enabled, Locale: locale}
}

// Notify displays a native macOS notification with safely escaped AppleScript literals.
func (n *Notifier) Notify(title, subtitle, body string) {
	if n == nil || !n.Enabled || runtime.GOOS != "darwin" {
		return
	}
	script := fmt.Sprintf(
		`display notification %q with title %q subtitle %q`,
		sanitizeAppleScriptText(body, 220),
		sanitizeAppleScriptText(title, 80),
		sanitizeAppleScriptText(subtitle, 100),
	)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, "osascript", "-e", script).Run()
}

func sanitizeAppleScriptText(s string, maxLen int) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > maxLen {
		return string(runes[:maxLen-1]) + "…"
	}
	return s
}

// ReadClipboardText reads plain text from the local OS clipboard.
func ReadClipboardText(ctx context.Context) (string, error) {
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "pbpaste")
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("pbpaste failed: %w", err)
		}
		return string(out), nil
	case "linux":
		for _, spec := range [][]string{{"wl-paste", "-n"}, {"xclip", "-o", "-selection", "clipboard"}} {
			if _, err := exec.LookPath(spec[0]); err == nil {
				out, err := exec.CommandContext(ctx, spec[0], spec[1:]...).Output()
				if err == nil {
					return string(out), nil
				}
			}
		}
		return "", errors.New("no clipboard utility (wl-paste/xclip) found")
	default:
		return "", fmt.Errorf("clipboard read unsupported on %s", runtime.GOOS)
	}
}

// WriteClipboardText writes plain text to the local OS clipboard.
func WriteClipboardText(ctx context.Context, text string) error {
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "pbcopy")
		cmd.Stdin = bytes.NewBufferString(text)
		return cmd.Run()
	case "linux":
		for _, spec := range [][]string{{"wl-copy"}, {"xclip", "-i", "-selection", "clipboard"}} {
			if _, err := exec.LookPath(spec[0]); err == nil {
				cmd := exec.CommandContext(ctx, spec[0], spec[1:]...)
				cmd.Stdin = bytes.NewBufferString(text)
				return cmd.Run()
			}
		}
		return errors.New("no clipboard utility (wl-copy/xclip) found")
	default:
		return fmt.Errorf("clipboard write unsupported on %s", runtime.GOOS)
	}
}
