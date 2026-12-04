import type {
  AgentSessionRef,
  BundlePackResult,
  ContextCapsule,
  GazeSession,
  InboxItem,
  KiroshiScanResult,
  PeersSnapshot,
  TransferRecord,
  WsEnvelope,
} from '../protocol/types'

export const DEFAULT_DAEMON_URL = 'http://127.0.0.1:9499'

// Thrown when an upload XHR is aborted by the user's cancel action. Callers
// distinguish this from a network failure so the UI can return to a retryable
// state without showing an error alert (T39).
export class UploadAbortedError extends Error {
  constructor() {
    super('Upload cancelled')
    this.name = 'UploadAbortedError'
  }
}

export function isUploadAbortError(error: unknown): boolean {
  return error instanceof UploadAbortedError || (error instanceof DOMException && error.name === 'AbortError')
}

function loopbackOrigin(address: string) {
  try {
    const url = new URL(address)
    const local = url.hostname === 'localhost' || url.hostname === '[::1]' || /^127(?:\.\d{1,3}){3}$/.test(url.hostname)
    if (local && (url.protocol === 'http:' || url.protocol === 'https:') && !url.username && !url.password) return url.origin
  } catch {
    // Sandboxed and file URLs have no usable local HTTP origin.
  }
  return ''
}

export class GazeDropDaemonClient {
  readonly baseUrl: string

  constructor(baseUrl = typeof location === 'undefined' ? DEFAULT_DAEMON_URL : location.origin) {
    this.baseUrl = loopbackOrigin(baseUrl)
  }

  private endpoint(path: string) {
    if (!this.baseUrl) throw new Error('Open GazeDrop on a loopback address.')
    return this.baseUrl + path
  }

  private async requestJson<T>(path: string, init?: RequestInit): Promise<T> {
    const resp = await fetch(this.endpoint(path), {
      ...init,
      redirect: 'error',
      headers: {
        ...(init?.body instanceof FormData ? {} : { 'Content-Type': 'application/json' }),
        ...(init?.headers ?? {}),
      },
    })
    if (!resp.ok) {
      const txt = await resp.text().catch(() => '')
      throw new Error(`HTTP ${resp.status}: ${txt || resp.statusText}`)
    }
    return (await resp.json()) as T
  }

  async getPeers(): Promise<PeersSnapshot> {
    return this.requestJson<PeersSnapshot>('/api/v1/peers')
  }

  async getInbox(): Promise<{ items?: InboxItem[]; inbox?: InboxItem[] }> {
    return this.requestJson('/api/v1/inbox')
  }

  async getTransfers(): Promise<{ transfers?: TransferRecord[] }> {
    return this.requestJson('/api/v1/transfers')
  }

  async getTransfer(id: string): Promise<TransferRecord> {
    return this.requestJson(`/api/v1/transfers/${encodeURIComponent(id)}`)
  }

  async lockPeer(peerId: string, targetUrl?: string): Promise<GazeSession> {
    return this.requestJson<GazeSession>('/api/v1/gaze/lock', {
      method: 'POST',
      body: JSON.stringify({
        peer_id: peerId,
        ...(targetUrl ? { target_url: targetUrl } : {}),
        auto_confirm: true,
      }),
    })
  }

  async releaseSession(sessionId: string): Promise<void> {
    await this.requestJson(`/api/v1/gaze/sessions/${encodeURIComponent(sessionId)}`, {
      method: 'DELETE',
    })
  }

  async packWorkspaceCapsule(params: {
    summary?: string
    prompt_intent?: string
    target_agent?: string
  }): Promise<ContextCapsule> {
    return this.requestJson<ContextCapsule>('/api/v1/capsule/pack', {
      method: 'POST',
      body: JSON.stringify({
        ...params,
        include_excerpts: true,
      }),
    })
  }

  async beamCapsule(params: {
    peer_id: string
    session_id?: string
    capsule?: ContextCapsule
    summary?: string
    prompt_intent?: string
    target_agent?: string
  }): Promise<unknown> {
    return this.requestJson('/api/v1/beam/capsule', {
      method: 'POST',
      body: JSON.stringify(params),
    })
  }

  // Context Bundle v2 (C-T43) control-plane surface. These mirror the frozen
  // daemon endpoints; the inbox card consumes the `bundle` manifest on inbox
  // items, while the pack/beam methods back the owner-side session handoff.
  async listAgentSessions(cwd?: string): Promise<{ sessions?: AgentSessionRef[] }> {
    const query = cwd ? `?cwd=${encodeURIComponent(cwd)}` : ''
    return this.requestJson(`/api/v1/context-bundle/sessions${query}`)
  }

  async packContextBundle(params: {
    session_ref?: string
    runtime?: string
    session_id?: string
    message_limit?: number
    include_diff?: boolean
    include_file_excerpts?: boolean
    summary?: string
    prompt_intent?: string
    target_agent?: string
  }): Promise<BundlePackResult> {
    return this.requestJson<BundlePackResult>('/api/v1/context-bundle/pack', {
      method: 'POST',
      body: JSON.stringify(params),
    })
  }

  async beamContextBundle(params: {
    // Native agent session selector, e.g. "claude-code:<uuid>".
    session_ref?: string
    runtime?: string
    session_id?: string
    message_limit?: number
    include_diff?: boolean
    include_file_excerpts?: boolean
    summary?: string
    prompt_intent?: string
    target_agent?: string
    peer_id: string
    target_url?: string
    // Established Gaze-Lock pairing session (JSON `session_id` on the wire).
    lock_session_id?: string
  }): Promise<unknown> {
    const { lock_session_id, ...body } = params
    return this.requestJson('/api/v1/context-bundle/beam', {
      method: 'POST',
      body: JSON.stringify({ ...body, ...(lock_session_id ? { session_id: lock_session_id } : {}) }),
    })
  }

  async beamFile(params: {
    file: File
    peer_id: string
    session_id?: string
    transfer_id?: string
    require_consent?: boolean
  }, onUpload?: (loaded: number, total?: number) => void, signal?: AbortSignal): Promise<TransferRecord> {
    const form = new FormData()
    form.append('file', params.file)
    form.append('peer_id', params.peer_id)
    if (params.session_id) form.append('session_id', params.session_id)
    if (params.transfer_id) form.append('transfer_id', params.transfer_id)
    if (params.require_consent) form.append('require_consent', 'true')
    if (onUpload && typeof XMLHttpRequest !== 'undefined') {
      const url = this.endpoint('/api/v1/beam/file')
      return new Promise((resolve, reject) => {
        if (signal?.aborted) {
          reject(new UploadAbortedError())
          return
        }
        const request = new XMLHttpRequest()
        request.open('POST', url)
        request.responseType = 'json'
        request.upload.onprogress = (event) => onUpload(event.loaded, event.lengthComputable ? event.total : undefined)
        const detachSignal = () => signal?.removeEventListener('abort', onSignalAbort)
        const onSignalAbort = () => {
          // abort() fires the XHR 'abort' event, which rejects with UploadAbortedError.
          try { request.abort() } catch { /* The request may already be done. */ }
        }
        signal?.addEventListener('abort', onSignalAbort, { once: true })
        request.onload = () => {
          detachSignal()
          if (request.responseURL === url && request.status >= 200 && request.status < 300 && request.response) resolve(request.response)
          else reject(new Error('The local transfer request did not return a receipt.'))
        }
        request.onerror = () => { detachSignal(); reject(new Error('Local transfer connection interrupted.')) }
        request.ontimeout = () => { detachSignal(); reject(new Error('Local transfer request timed out.')) }
        request.onabort = () => { detachSignal(); reject(new UploadAbortedError()) }
        request.send(form)
      })
    }
    return this.requestJson<TransferRecord>('/api/v1/beam/file', {
      method: 'POST',
      body: form,
    })
  }

  async beamClipboard(params: {
    peer_id: string
    session_id?: string
    text: string
  }): Promise<TransferRecord> {
    return this.requestJson<TransferRecord>('/api/v1/beam/clipboard', {
      method: 'POST',
      body: JSON.stringify(params),
    })
  }

  async approveInbox(
    id: string,
    action: 'save' | 'dispatch',
    targetAgent?: string,
  ): Promise<InboxItem> {
    return this.requestJson<InboxItem>(`/api/v1/inbox/${encodeURIComponent(id)}/approve`, {
      method: 'POST',
      body: JSON.stringify({
        action,
        ...(targetAgent ? { target_agent: targetAgent } : {}),
      }),
    })
  }

  // C-T42: the Web companion no longer sends a hardcoded English rejection
  // reason. The daemon stores the reason verbatim and does not localize it, so
  // the locale-neutral empty string is the contract-safe default; callers with
  // a localized reason may still pass one explicitly.
  async rejectInbox(id: string, reason = ''): Promise<InboxItem> {
    return this.requestJson<InboxItem>(`/api/v1/inbox/${encodeURIComponent(id)}/reject`, {
      method: 'POST',
      body: JSON.stringify({ reason }),
    })
  }

  async analyzeScan(params: {
    image_base64: string
    hint?: string
    locale?: string
  }): Promise<KiroshiScanResult> {
    return this.requestJson<KiroshiScanResult>('/api/v1/scan/analyze', {
      method: 'POST',
      body: JSON.stringify(params),
    })
  }

  wsUrl(): string {
    return this.endpoint('/ws').replace(/^http/i, 'ws')
  }

  connectWs(handlers: {
    onOpen: () => void
    onEvent: (env: WsEnvelope) => void
    onClose: () => void
  }): WebSocket {
    const socket = new WebSocket(this.wsUrl())
    socket.onopen = handlers.onOpen
    socket.onmessage = (evt) => {
      try {
        const parsed = JSON.parse(String(evt.data)) as WsEnvelope
        handlers.onEvent(parsed)
      } catch {
        // Ignore non-JSON frames cleanly
      }
    }
    socket.onclose = handlers.onClose
    socket.onerror = () => socket.close()
    return socket
  }
}
