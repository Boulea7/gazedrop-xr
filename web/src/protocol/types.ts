export interface ActiveAgentInfo {
  name: string
  display_name: string
  status: string
  repo_name?: string
  branch?: string
}

export interface IdentityCard {
  peer_id: string
  display_name: string
  device_kind: 'pico-space-pro' | 'mac' | 'linux' | 'windows' | string
  avatar_color: string
  hostname?: string
  addresses?: string[]
  port?: number
  active_agents?: ActiveAgentInfo[]
  capabilities?: string[]
  protocol_version?: string
  last_seen?: string
  source?: string
}

export interface GazeSession {
  session_id: string
  peer_id: string
  peer_name: string
  peer_kind?: string
  target_url?: string
  sigil: string
  sigil_symbols?: string[]
  sigil_names?: string[]
  sigil_fingerprint?: string
  status: 'awaiting_confirm' | 'locked' | 'closed' | 'expired' | string
  created_at?: string
  expires_at?: string
}

export interface CapsuleSender {
  peer_id: string
  display_name: string
  device_kind: string
  avatar_color?: string
  sigil?: string
}

export interface ContextCapsule {
  version: string
  id?: string
  sender?: CapsuleSender
  repo_name: string
  branch: string
  git_diff_stat: string
  summary: string
  key_files?: string[]
  file_excerpts?: Record<string, string>
  prompt_intent: string
  target_agent?: string
  redactions?: number
  timestamp?: string
}

// Context Bundle v2 (C-T43): the manifest mirrored from agctx.json inside a
// consent-gated tar.gz. Field names match daemon/internal/model/bundle.go;
// do not rename JSON keys (the wire contract is frozen by C-T43).
export interface BundleSource {
  runtime: string
  session_id: string
  session_title?: string
  workspace_root?: string
  repo_name?: string
  repo_remote?: string
  branch?: string
  head_commit?: string
  dirty?: boolean
  last_activity_at?: string
}

export interface BundleOpenFile {
  path: string
  kind?: string
  cursor?: { line: number; col: number }
  selection?: string
  modified_at?: string
}

export interface BundleRedaction {
  secret_hits: number
  pii_hits: number
  filtered_files: number
  rules_version: string
  secret_categories?: Record<string, number>
  pii_categories?: Record<string, number>
  receiver_appended?: boolean
}

export interface BundleSelection {
  message_limit: number
  message_count: number
  open_files?: BundleOpenFile[]
  include_diff: boolean
  include_file_excerpts: boolean
}

export interface BundleManifest {
  version: string
  bundle_id: string
  id?: string
  created_at?: string
  sender?: CapsuleSender
  source: BundleSource
  selection: BundleSelection
  summary?: string
  prompt_intent?: string
  target_agent?: string
  redaction: BundleRedaction
  capabilities?: string[]
}

export interface AgentSessionRef {
  runtime: string
  session_id: string
  title: string
  cwd: string
  repo_name?: string
  branch?: string
  message_count: number
  last_activity_at?: string
  transcript_path?: string
}

export interface BundlePackResult {
  bundle: BundleManifest
  messages?: BundleMessage[]
  redaction_report?: BundleRedaction
}

export interface BundleMessageToolCall {
  name: string
  args_redacted?: string
  result_excerpt?: string
}

export interface BundleMessage {
  seq: number
  ts?: string
  role: 'user' | 'assistant' | 'tool' | 'system' | string
  text?: string
  tool_calls?: BundleMessageToolCall[]
  source_ref?: string
}

export interface TransferRecord {
  transfer_id: string
  direction: 'send' | 'receive' | string
  kind: 'file' | 'clipboard' | 'image' | 'capsule' | string
  peer_id: string
  peer_name: string
  session_id?: string
  sigil?: string
  filename: string
  mime_type?: string
  bytes_sent: number
  total_bytes: number
  percent: number
  speed_bps: number
  sha256: string
  sha256_verified: boolean
  recipient_decision?: 'saved' | 'rejected'
  receipt_check?: 'unavailable' | 'pairing_expired' | 'access_ended'
  saved_path?: string
  status: string
  error?: string
  started_at?: string
  completed_at?: string
}

export interface InboxItem {
  id: string
  reject_only?: boolean
  kind: 'capsule' | 'file' | 'clipboard' | string
  purpose?: string
  capsule_id?: string
  status: 'pending_approval' | 'saved' | 'dispatched' | 'rejected' | string
  session_id?: string
  sigil?: string
  sigil_symbols?: string[]
  sigil_names?: string[]
  sender?: CapsuleSender
  capsule?: ContextCapsule
  bundle?: BundleManifest
  transfer?: TransferRecord
  saved_path?: string
  dispatched_agent?: string
  handoff_path?: string
  dispatch_note?: string
  received_at?: string
  decided_at?: string
}

export interface KiroshiScanSpec {
  label: string
  value: string
}

export interface KiroshiScanResult {
  id: string
  entity_name: string
  category: string
  confidence: number
  summary: string
  specs: KiroshiScanSpec[]
  lore_tags: string[]
  detected_text?: string
  suggested_actions?: string[]
  analyzer_backend: string
}

export interface PeersSnapshot {
  self?: IdentityCard
  peers: IdentityCard[]
  sessions: GazeSession[]
  inbox?: InboxItem[]
  transfers?: TransferRecord[]
  pending_inbox_count?: number
}

export interface WsEnvelope {
  type: string
  timestamp?: string
  payload?: unknown
}
