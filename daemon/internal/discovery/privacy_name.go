package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// privacyKindLabel maps the internal device kind to a short, language-neutral
// label used in the privacy-safe default display name.
func privacyKindLabel(deviceKind string) string {
	switch strings.ToLower(strings.TrimSpace(deviceKind)) {
	case "mac":
		return "Mac"
	case "pico-space-pro", "pico":
		return "PICO"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	case "android":
		return "Android"
	default:
		return "Device"
	}
}

// PrivacyDisplayName returns a non-identifying default display name for a node
// whose owner has not explicitly chosen one. It pairs the device kind with a
// stable four-hex-character suffix derived from the peer ID, so several
// GazeDrop devices on one LAN stay distinguishable while the OS hostname
// (which may embed a real name or organization) is never broadcast as the
// display name. The same peer ID always yields the same suffix.
func PrivacyDisplayName(deviceKind, peerID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(peerID)))
	suffix := strings.ToUpper(hex.EncodeToString(sum[:2]))
	return "GazeDrop " + privacyKindLabel(deviceKind) + "-" + suffix
}

// IsPrivacyDefaultName reports whether name matches the PrivacyDisplayName
// shape for the given kind/peer (used by tests and future migration logic).
func IsPrivacyDefaultName(name, deviceKind, peerID string) bool {
	return strings.TrimSpace(name) == PrivacyDisplayName(deviceKind, peerID)
}
