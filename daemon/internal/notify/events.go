package notify

// High-level localized notification events used by the transfer and inbox
// subsystems. Each builds the locale template and delegates to the sanitizing
// native sender. The methods are nil-safe and no-op when notifications are
// disabled or the platform has no native notifier.

// NotifyFilePending nudges the owner about an incoming file awaiting consent.
// The file name is redacted by the template policy.
func (n *Notifier) NotifyFilePending(peerName, sigil, filename string, size int64) {
	if n == nil || !n.Enabled {
		return
	}
	msg := NewMessages(n.Locale).FilePending(peerName, sigil, filename, size)
	n.Notify(msg.Title, msg.Subtitle, msg.Body)
}

// NotifyFileSaved confirms an approved file was saved. It carries no file name.
func (n *Notifier) NotifyFileSaved(peerName string, size int64) {
	if n == nil || !n.Enabled {
		return
	}
	msg := NewMessages(n.Locale).FileSaved(peerName, size)
	n.Notify(msg.Title, msg.Subtitle, msg.Body)
}

// NotifyCapsulePending nudges the owner about an incoming Agent context capsule.
func (n *Notifier) NotifyCapsulePending(senderName, sigil, repo, branch, intent string) {
	if n == nil || !n.Enabled {
		return
	}
	msg := NewMessages(n.Locale).CapsulePending(senderName, sigil, repo, branch, intent)
	n.Notify(msg.Title, msg.Subtitle, msg.Body)
}
