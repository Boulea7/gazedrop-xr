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
