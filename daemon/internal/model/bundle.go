package model

import "time"

// Context Bundle v2 (.agctx bundle) protocol types.
//
// A Bundle v2 is a runtime-neutral, consent-gated tar.gz container that carries
// a real recent agent session (normalized messages), git workspace state,
// touched/open files and a redaction report. It is additive to the v1
// single-JSON ContextCapsule: version "1.0" capsules keep working unchanged and
// peers advertise the "context_bundle_v2" capability before the tar lane is used.
const (
	BundleVersion          = "2.0"
	BundleKind             = "context_bundle"
	ContextBundleCap       = "context_bundle_v2"
	BundleTopDir           = "gazedrop-context"
	BundleMaxWireBytes     = 8 << 20 // 8 MiB tar.gz wire limit
	BundleMaxExtractBytes  = 32 << 20
	BundleDefaultMessages  = 30
	BundleMaxMessages      = 50
	BundleMaxMessageBytes  = 8192
	BundleToolResultBytes  = 2048
	BundleFileExcerptBytes = 8192
	BundleMaxOpenFiles     = 12
	BundleDiffBudgetBytes  = 256 << 10
	BundlePendingTTL       = 24 * time.Hour
)

// BundleManifest is the agctx.json manifest at the root of a Bundle v2 tar.
// It extends the v1 ContextCapsule vocabulary (summary/prompt_intent/target_agent)
// with the session source, selection window and redaction report.
type BundleManifest struct {
	Version      string          `json:"version"` // always BundleVersion ("2.0")
	BundleID     string          `json:"bundle_id"`
	ID           string          `json:"id"` // cap-<16hex>, mirrors the v1 capsule id space
	CreatedAt    string          `json:"created_at"`
	Sender       CapsuleSender   `json:"sender"`
	Source       BundleSource    `json:"source"`
	Selection    BundleSelection `json:"selection"`
	Summary      string          `json:"summary"`
	PromptIntent string          `json:"prompt_intent"`
	TargetAgent  string          `json:"target_agent,omitempty"`
	Redaction    BundleRedaction `json:"redaction"`
	Capabilities []string        `json:"capabilities"`
}

// BundleSource identifies the native agent runtime and workspace the bundle
// was captured from. WorkspaceRoot is an absolute local path: it is required
// for receiver-side repository mapping and only travels inside a paired,
// consent-gated bundle; it is never advertised over mDNS or /api/v1/self.
type BundleSource struct {
	Runtime        string `json:"runtime"` // claude-code | codex | antigravity
	SessionID      string `json:"session_id"`
	SessionTitle   string `json:"session_title"`
	WorkspaceRoot  string `json:"workspace_root"`
	RepoName       string `json:"repo_name"`
	RepoRemote     string `json:"repo_remote,omitempty"` // credentials stripped
	Branch         string `json:"branch"`
	HeadCommit     string `json:"head_commit,omitempty"`
	Dirty          bool   `json:"dirty"`
	LastActivityAt string `json:"last_activity_at,omitempty"`
}

// BundleSelection records the window and inclusion choices used at pack time.
type BundleSelection struct {
	MessageLimit        int           `json:"message_limit"`
	MessageCount        int           `json:"message_count"`
	OpenFiles           []OpenFile    `json:"open_files"`
	IncludeDiff         bool          `json:"include_diff"`
	IncludeFileExcerpts bool          `json:"include_file_excerpts"`
	Budgets             BundleBudgets `json:"budgets"`
}

// OpenFile is a recently touched or git-changed workspace file. Cursor data is
// populated only when the source transcript records it; otherwise omitted.
type OpenFile struct {
	Path       string      `json:"path"` // repository-relative path
	Kind       string      `json:"kind,omitempty"`
	Cursor     *FileCursor `json:"cursor,omitempty"`
	Selection  string      `json:"selection,omitempty"`
	ModifiedAt string      `json:"modified_at,omitempty"`
}

// FileCursor is a line/column position inside an open file.
type FileCursor struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}

// BundleBudgets documents the truncation limits applied while packing.
type BundleBudgets struct {
	MaxMessageBytes int   `json:"max_message_bytes"`
	MaxMessages     int   `json:"max_messages"`
	MaxBundleBytes  int64 `json:"max_bundle_bytes"`
}

// BundleRedaction is the per-category scrub report stored as redaction-report.json
// and mirrored in agctx.json. The receiver appends its own second-pass counts.
type BundleRedaction struct {
	SecretHits       int            `json:"secret_hits"`
	PIIHits          int            `json:"pii_hits"`
	FilteredFiles    int            `json:"filtered_files"`
	RulesVersion     string         `json:"rules_version"`
	SecretCategories map[string]int `json:"secret_categories,omitempty"`
	PIICategories    map[string]int `json:"pii_categories,omitempty"`
	ReceiverAppended bool           `json:"receiver_appended,omitempty"`
}

// BundleMessage is one runtime-neutral normalized record in session/messages.jsonl.
// Role is one of user | assistant | tool | system. Reasoning/thinking blocks are
// never packed by default.
type BundleMessage struct {
	Seq       int              `json:"seq"`
	TS        string           `json:"ts,omitempty"`
	Role      string           `json:"role"`
	Text      string           `json:"text,omitempty"`
	ToolCalls []BundleToolCall `json:"tool_calls,omitempty"`
	SourceRef string           `json:"source_ref,omitempty"`
}

// BundleToolCall is a normalized tool invocation with redacted arguments and a
// truncated result excerpt correlated by the native call id when available.
type BundleToolCall struct {
	Name          string `json:"name"`
	ArgsRedacted  string `json:"args_redacted,omitempty"`
	ResultExcerpt string `json:"result_excerpt,omitempty"`
}

// SessionRef is a local agent session discovered by the scanner. It deliberately
// carries no message bodies; bodies are read only when the owner explicitly
// selects a session for packing. TranscriptPath is local-only and is omitted
// from any P2P payload (the manifest carries the native session id instead).
type SessionRef struct {
	Runtime        string `json:"runtime"`
	SessionID      string `json:"session_id"`
	Title          string `json:"title"`
	CWD            string `json:"cwd"`
	RepoName       string `json:"repo_name,omitempty"`
	Branch         string `json:"branch,omitempty"`
	MessageCount   int    `json:"message_count"`
	LastActivityAt string `json:"last_activity_at,omitempty"`
	TranscriptPath string `json:"transcript_path,omitempty"`
}
