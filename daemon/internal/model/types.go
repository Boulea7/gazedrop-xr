package model

import "time"

const (
	ProtocolVersion = "1"
	MDNSServiceType = "_gazedrop._tcp"
	MDNSDomain      = "local."
	DefaultPort     = 9499
	CapsuleVersion  = "1.0"
)

// ActiveAgent describes a detected live AI agent process on the node.
// It intentionally excludes full file paths, CLI arguments, env vars, or file contents.
type ActiveAgent struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Status      string `json:"status"` // active | idle
	RepoName    string `json:"repo_name,omitempty"`
	Branch      string `json:"branch,omitempty"`
}

// IdentityCard is the safe public identity broadcast over mDNS and HTTP /api/v1/self.
type IdentityCard struct {
	PeerID          string        `json:"peer_id"`
	DisplayName     string        `json:"display_name"`
	DeviceKind      string        `json:"device_kind"` // pico-space-pro | mac | linux | windows
	AvatarColor     string        `json:"avatar_color"`
	Hostname        string        `json:"hostname,omitempty"`
	Addresses       []string      `json:"addresses,omitempty"`
	Port            int           `json:"port"`
	ActiveAgents    []ActiveAgent `json:"active_agents"`
	Capabilities    []string      `json:"capabilities"`
	ProtocolVersion string        `json:"protocol_version"`
	LastSeen        string        `json:"last_seen"`
	Source          string        `json:"source,omitempty"` // self | mdns | announce | owner_forward
}

// HandshakeInitRequest initiates an ephemeral X25519 Gaze-Lock session with a peer.
type HandshakeInitRequest struct {
	SessionID       string `json:"session_id"`
	InitiatorPeerID string `json:"initiator_peer_id"`
	InitiatorName   string `json:"initiator_name"`
	InitiatorKind   string `json:"initiator_kind"`
	InitiatorPubB64 string `json:"initiator_pub_b64"`
	NonceAB64       string `json:"nonce_a_b64"`
	TTLSeconds      int    `json:"ttl_seconds,omitempty"`
}

// HandshakeInitResponse is returned by the responder with its ephemeral X25519 public key
// and the deterministic 4-symbol Cyber-Sigil derived from the shared secret.
type HandshakeInitResponse struct {
	SessionID        string   `json:"session_id"`
	ResponderPeerID  string   `json:"responder_peer_id"`
	ResponderName    string   `json:"responder_name"`
	ResponderKind    string   `json:"responder_kind"`
	ResponderPubB64  string   `json:"responder_pub_b64"`
	NonceBB64        string   `json:"nonce_b_b64"`
	Sigil            string   `json:"sigil"`
	SigilSymbols     []string `json:"sigil_symbols"`
	SigilNames       []string `json:"sigil_names"`
	SigilFingerprint string   `json:"sigil_fingerprint"`
	Status           string   `json:"status"` // awaiting_confirm | locked
	ExpiresAt        string   `json:"expires_at"`
}

// HandshakeConfirmRequest proves possession of the derived X25519 shared secret.
type HandshakeConfirmRequest struct {
	SessionID string `json:"session_id"`
	Proof     string `json:"proof"`
}

// HandshakeConfirmResponse confirms that both peers share the same Gaze-Lock session.
type HandshakeConfirmResponse struct {
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	Sigil     string `json:"sigil"`
	ExpiresAt string `json:"expires_at"`
}

// GazeSession is the public view of an active or pending Gaze-Lock session.
// SessionToken is omitted from JSON serialization by default so it is never leaked over LAN/WS.
type GazeSession struct {
	SessionID        string   `json:"session_id"`
	PeerID           string   `json:"peer_id"`
	PeerName         string   `json:"peer_name"`
	PeerKind         string   `json:"peer_kind,omitempty"`
	TargetURL        string   `json:"target_url,omitempty"`
	Sigil            string   `json:"sigil"`
	SigilSymbols     []string `json:"sigil_symbols"`
	SigilNames       []string `json:"sigil_names"`
	SigilFingerprint string   `json:"sigil_fingerprint"`
	Status           string   `json:"status"` // awaiting_confirm | locked | closed | expired
	CreatedAt        string   `json:"created_at"`
	ExpiresAt        string   `json:"expires_at"`
	SessionToken     string   `json:"-"`
}

// MatchesDestination binds an outbound transfer to the exact endpoint used during pairing.
func (s GazeSession) MatchesDestination(peerID, targetURL string) bool {
	return s.Status == "locked" && s.TargetURL != "" && s.TargetURL == targetURL &&
		(peerID == "" || s.PeerID == peerID)
}

// CapsuleSender identifies who beamed a Trisolaran Agent Context Capsule.
type CapsuleSender struct {
	PeerID      string `json:"peer_id"`
	DisplayName string `json:"display_name"`
	DeviceKind  string `json:"device_kind,omitempty"`
	AvatarColor string `json:"avatar_color,omitempty"`
	Sigil       string `json:"sigil,omitempty"`
}

// ContextCapsule is the structured .agctx.json payload for Trisolaran Agent Context Telepathy.
type ContextCapsule struct {
	Version      string            `json:"version"`
	ID           string            `json:"id,omitempty"`
	Sender       CapsuleSender     `json:"sender"`
	RepoName     string            `json:"repo_name"`
	Branch       string            `json:"branch"`
	GitDiffStat  string            `json:"git_diff_stat"`
	Summary      string            `json:"summary"`
	KeyFiles     []string          `json:"key_files"`
	FileExcerpts map[string]string `json:"file_excerpts,omitempty"`
	PromptIntent string            `json:"prompt_intent"`
	TargetAgent  string            `json:"target_agent,omitempty"`
	Redactions   int               `json:"redactions,omitempty"`
	Timestamp    string            `json:"timestamp"`
}

// TransferRecord tracks an inbound or outbound file/clipboard/image transfer.
type TransferRecord struct {
	TransferID     string  `json:"transfer_id"`
	Direction      string  `json:"direction"` // send | receive
	Kind           string  `json:"kind"`      // file | clipboard | image
	PeerID         string  `json:"peer_id,omitempty"`
	PeerName       string  `json:"peer_name,omitempty"`
	SessionID      string  `json:"session_id,omitempty"`
	Sigil          string  `json:"sigil,omitempty"`
	Filename       string  `json:"filename"`
	MimeType       string  `json:"mime_type"`
	BytesSent      int64   `json:"bytes_sent"`
	TotalBytes     int64   `json:"total_bytes"`
	Percent        float64 `json:"percent"`
	SpeedBPS       float64 `json:"speed_bps"`
	SHA256         string  `json:"sha256,omitempty"`
	SHA256Verified bool    `json:"sha256_verified"`
	SavedPath      string  `json:"saved_path,omitempty"`
	StagingPath    string  `json:"-"`
	Status         string  `json:"status"` // pending | in_progress | pending_approval | completed | failed | rejected
	// A legacy receiver can report completed immediately after upload, before the owner saves it.
	RecipientDecision string `json:"recipient_decision,omitempty"` // saved | rejected
	// Latest local lookup of a verified delivery whose recipient decision is still unknown.
	ReceiptCheck string `json:"receipt_check,omitempty"` // unavailable | access_ended | pairing_expired
	Error        string `json:"error,omitempty"`
	StartedAt    string `json:"started_at"`
	CompletedAt  string `json:"completed_at,omitempty"`
}

// InboxItem represents a received Context Capsule or consent-gated file awaiting explicit approval.
type InboxItem struct {
	Purpose      string          `json:"purpose,omitempty"`
	CapsuleID    string          `json:"capsule_id,omitempty"`
	ID           string          `json:"id"`
	Kind         string          `json:"kind"`   // capsule | file | clipboard
	Status       string          `json:"status"` // pending_approval | saved | dispatched | rejected
	RejectOnly   bool            `json:"reject_only,omitempty"`
	SessionID    string          `json:"session_id,omitempty"`
	Sigil        string          `json:"sigil,omitempty"`
	SigilSymbols []string        `json:"sigil_symbols,omitempty"`
	SigilNames   []string        `json:"sigil_names,omitempty"`
	Sender       CapsuleSender   `json:"sender"`
	Capsule      *ContextCapsule `json:"capsule,omitempty"`
	// Bundle is the v2 Context Bundle manifest for Kind=="context_bundle" items.
	Bundle          *BundleManifest `json:"bundle,omitempty"`
	BundlePath      string          `json:"bundle_path,omitempty"` // staging dir before decision, final bundle dir after save
	Transfer        *TransferRecord `json:"transfer,omitempty"`
	SavedPath       string          `json:"saved_path,omitempty"`
	DispatchedAgent string          `json:"dispatched_agent,omitempty"`
	HandoffPath     string          `json:"handoff_path,omitempty"`
	DispatchNote    string          `json:"dispatch_note,omitempty"`
	RejectReason    string          `json:"reject_reason,omitempty"`
	ReceivedAt      string          `json:"received_at"`
	DecidedAt       string          `json:"decided_at,omitempty"`
}

// KiroshiScanRequest submits an FOV frame or local image for Kiroshi optical analysis.
type KiroshiScanRequest struct {
	ImageBase64 string `json:"image_base64,omitempty"`
	ImagePath   string `json:"image_path,omitempty"`
	Hint        string `json:"hint,omitempty"`
	Locale      string `json:"locale,omitempty"`
}

// KiroshiScanSpec is a structured technical attribute rendered in the Kiroshi dossier HUD.
type KiroshiScanSpec struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// KiroshiScanResult is the structured dossier returned by POST /api/v1/scan/analyze.
type KiroshiScanResult struct {
	ID               string            `json:"id"`
	EntityName       string            `json:"entity_name"`
	Category         string            `json:"category"`
	Confidence       float64           `json:"confidence"`
	Summary          string            `json:"summary"`
	Specs            []KiroshiScanSpec `json:"specs"`
	LoreTags         []string          `json:"lore_tags"`
	DetectedText     string            `json:"detected_text"`
	SuggestedActions []string          `json:"suggested_actions"`
	AnalyzerBackend  string            `json:"analyzer_backend"`
}

// WsEvent is the real-time JSON envelope broadcast over /ws.
type WsEvent struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Payload   any    `json:"payload"`
}

// PeersResponse is returned by GET /api/v1/peers.
type PeersResponse struct {
	Self              IdentityCard   `json:"self"`
	Peers             []IdentityCard `json:"peers"`
	Sessions          []GazeSession  `json:"sessions"`
	PendingInboxCount int            `json:"pending_inbox_count"`
}

// HealthResponse is returned by GET /api/v1/health.
type HealthResponse struct {
	Status          string `json:"status"`
	Service         string `json:"service"`
	Version         string `json:"version"`
	PeerID          string `json:"peer_id"`
	DisplayName     string `json:"display_name"`
	DeviceKind      string `json:"device_kind"`
	Port            int    `json:"port"`
	UptimeSeconds   int64  `json:"uptime_seconds"`
	PeerCount       int    `json:"peer_count"`
	PendingInbox    int    `json:"pending_inbox"`
	ProtocolVersion string `json:"protocol_version"`
}

// NowRFC3339 returns the current UTC timestamp in RFC3339 format.
func NowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}
