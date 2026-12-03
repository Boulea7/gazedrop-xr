import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { DEFAULT_DAEMON_URL, GazeDropDaemonClient } from './api/client'
import { COPY, detectDefaultLocale, type Locale } from './i18n'
import type {
  ContextCapsule,
  GazeSession,
  IdentityCard,
  InboxItem,
  KiroshiScanResult,
  PeersSnapshot,
  TransferRecord,
  WsEnvelope,
} from './protocol/types'

const AGENTS = [
  { id: 'claude-code', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
  { id: 'antigravity', label: 'Antigravity' },
  { id: 'persona', label: 'Persona' },
  { id: 'buffin', label: 'Buffin' },
]

function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  const kb = n / 1024
  if (kb < 1024) return `${kb.toFixed(1)} KB`
  return `${(kb / 1024).toFixed(2)} MB`
}

function fileToBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const res = String(reader.result || '')
      const comma = res.indexOf(',')
      resolve(comma >= 0 ? res.slice(comma + 1) : res)
    }
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(file)
  })
}

export function App() {
  const client = useMemo(() => new GazeDropDaemonClient(DEFAULT_DAEMON_URL), [])
  const [locale, setLocale] = useState<Locale>(() => detectDefaultLocale())
  const copy = COPY[locale]

  const [connStatus, setConnStatus] = useState<'connecting' | 'online' | 'offline'>('connecting')
  const [selfCard, setSelfCard] = useState<IdentityCard | null>(null)
  const [peers, setPeers] = useState<IdentityCard[]>([])
  const [sessions, setSessions] = useState<Record<string, GazeSession>>({})
  const [inbox, setInbox] = useState<InboxItem[]>([])
  const [transfers, setTransfers] = useState<TransferRecord[]>([])
  const [selectedPeerId, setSelectedPeerId] = useState<string | null>(null)
  const [dwellPeerId, setDwellPeerId] = useState<string | null>(null)
  const [dwellProgress, setDwellProgress] = useState<number>(0)

  const [activeTab, setActiveTab] = useState<'capsule' | 'file' | 'scan'>('capsule')
  const [capsuleDraft, setCapsuleDraft] = useState<ContextCapsule>({
    version: '1.0',
    repo_name: '',
    branch: '',
    git_diff_stat: '',
    summary: '',
    prompt_intent: '',
    target_agent: 'claude-code',
  })
  const [packing, setPacking] = useState(false)
  const [pickedFile, setPickedFile] = useState<File | null>(null)
  const [clipboardText, setClipboardText] = useState('')
  const [requireConsent, setRequireConsent] = useState(false)

  const [scanHint, setScanHint] = useState('')
  const [scanning, setScanning] = useState(false)
  const [scanResult, setScanResult] = useState<KiroshiScanResult | null>(null)
  const [dispatchAgent, setDispatchAgent] = useState('claude-code')
  const [toast, setToast] = useState<{ text: string; error?: boolean } | null>(null)

  const dwellTimerRef = useRef<number | null>(null)
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  const scanInputRef = useRef<HTMLInputElement | null>(null)

  useEffect(() => {
    document.documentElement.lang = locale
  }, [locale])

  const applySnapshot = useCallback((snap: PeersSnapshot) => {
    if (snap.self) setSelfCard(snap.self)
    const combined: IdentityCard[] = []
    if (snap.self) combined.push(snap.self)
    for (const p of snap.peers ?? []) {
      if (!combined.some((x) => x.peer_id === p.peer_id)) {
        combined.push(p)
      }
    }
    setPeers(combined)
    setSelectedPeerId((prev) =>
      prev && combined.some((p) => p.peer_id === prev) ? prev : combined[0]?.peer_id ?? null,
    )
    const map: Record<string, GazeSession> = {}
    for (const s of snap.sessions ?? []) {
      if (s.status === 'locked') map[s.peer_id] = s
    }
    setSessions((prev) => ({ ...prev, ...map }))
    if (snap.inbox) setInbox(snap.inbox)
    if (snap.transfers) setTransfers(snap.transfers)
  }, [])

  const refreshAll = useCallback(async () => {
    try {
      const snap = await client.getPeers()
      applySnapshot(snap)
      setConnStatus('online')
      const [inb, tr] = await Promise.all([
        client.getInbox().catch(() => null),
        client.getTransfers().catch(() => null),
      ])
      if (inb) setInbox(inb.items ?? inb.inbox ?? [])
      if (tr?.transfers) setTransfers(tr.transfers)
    } catch {
      setConnStatus('offline')
    }
  }, [applySnapshot, client])

  useEffect(() => {
    let closed = false
    let socket: WebSocket | null = null
    let retryMs = 1500
    let retryTimer: number | null = null

    const connect = () => {
      if (closed) return
      socket = client.connectWs({
        onOpen: () => {
          retryMs = 1500
          setConnStatus('online')
        },
        onEvent: (env: WsEnvelope) => {
          if (env.type === 'snapshot' && env.payload) {
            applySnapshot(env.payload as PeersSnapshot)
          } else if (env.type === 'peer.updated' && env.payload) {
            const card = env.payload as IdentityCard
            setPeers((prev) => [...prev.filter((p) => p.peer_id !== card.peer_id), card])
          } else if (env.type === 'peer.lost' && env.payload) {
            const lostId = (env.payload as { peer_id?: string }).peer_id
            if (lostId) setPeers((prev) => prev.filter((p) => p.peer_id !== lostId))
          } else if (env.type === 'gaze_lock.established' && env.payload) {
            const sess = env.payload as GazeSession
            setSessions((prev) => ({ ...prev, [sess.peer_id]: sess }))
          } else if (env.type === 'gaze_lock.closed' && env.payload) {
            const sid = (env.payload as { session_id?: string }).session_id
            if (sid) {
              setSessions((prev) => {
                const next = { ...prev }
                for (const k of Object.keys(next)) {
                  if (next[k].session_id === sid) delete next[k]
                }
                return next
              })
            }
          } else if (env.type.startsWith('inbox.') && env.payload) {
            const item = env.payload as InboxItem
            setInbox((prev) => [item, ...prev.filter((x) => x.id !== item.id)])
          } else if (env.type.startsWith('transfer.') && env.payload) {
            const rec = env.payload as TransferRecord
            if (rec.transfer_id) {
              setTransfers((prev) => [rec, ...prev.filter((x) => x.transfer_id !== rec.transfer_id)].slice(0, 20))
            }
          }
        },
        onClose: () => {
          if (closed) return
          setConnStatus('offline')
          retryTimer = window.setTimeout(() => {
            retryMs = Math.min(retryMs * 1.6, 10000)
            connect()
          }, retryMs)
        },
      })
    }

    void refreshAll()
    connect()

    return () => {
      closed = true
      if (retryTimer) window.clearTimeout(retryTimer)
      socket?.close()
    }
  }, [applySnapshot, client, refreshAll])

  const selectedPeer = peers.find((p) => p.peer_id === selectedPeerId) ?? peers[0] ?? null
  const activeSession = selectedPeer ? sessions[selectedPeer.peer_id] ?? null : null
  const pendingConsent = inbox.filter((i) => i.status === 'pending_approval')
  const activeConsent = pendingConsent[0] ?? null

  const lockPeer = useCallback(
    async (peer: IdentityCard) => {
      setSelectedPeerId(peer.peer_id)
      try {
        const sess = await client.lockPeer(peer.peer_id)
        setSessions((prev) => ({ ...prev, [peer.peer_id]: { ...sess, peer_id: peer.peer_id, status: 'locked' } }))
        setToast({ text: `${copy.lockedBadge}: ${peer.display_name} · ${sess.sigil}` })
      } catch {
        setToast({ text: copy.errLockFailed, error: true })
      }
    },
    [client, copy.errLockFailed, copy.lockedBadge],
  )

  const startHoverDwell = (peer: IdentityCard) => {
    if (sessions[peer.peer_id]?.status === 'locked') return
    if (dwellTimerRef.current) window.clearInterval(dwellTimerRef.current)
    setDwellPeerId(peer.peer_id)
    setSelectedPeerId(peer.peer_id)
    const started = performance.now()
    dwellTimerRef.current = window.setInterval(() => {
      const p = Math.min(1, (performance.now() - started) / 1000)
      setDwellProgress(p)
      if (p >= 1) {
        if (dwellTimerRef.current) window.clearInterval(dwellTimerRef.current)
        dwellTimerRef.current = null
        setDwellPeerId(null)
        void lockPeer(peer)
      }
    }, 32)
  }

  const cancelHoverDwell = () => {
    if (dwellTimerRef.current) window.clearInterval(dwellTimerRef.current)
    dwellTimerRef.current = null
    setDwellPeerId(null)
    setDwellProgress(0)
  }

  const handlePackWorkspace = async () => {
    setPacking(true)
    try {
      const packed = await client.packWorkspaceCapsule({
        summary: capsuleDraft.summary || undefined,
        prompt_intent: capsuleDraft.prompt_intent || undefined,
        target_agent: capsuleDraft.target_agent || 'claude-code',
      })
      setCapsuleDraft(packed)
      setToast({ text: `✓ ${packed.repo_name}@${packed.branch}` })
    } catch {
      setToast({ text: copy.errPackFailed, error: true })
    } finally {
      setPacking(false)
    }
  }

  const handleBeamCapsule = async () => {
    if (!selectedPeer || !activeSession) {
      setToast({ text: copy.lockFirst, error: true })
      return
    }
    try {
      await client.beamCapsule({
        peer_id: selectedPeer.peer_id,
        session_id: activeSession.session_id,
        capsule: {
          ...capsuleDraft,
          repo_name: capsuleDraft.repo_name || 'workspace',
          branch: capsuleDraft.branch || 'main',
        },
        summary: capsuleDraft.summary,
        prompt_intent: capsuleDraft.prompt_intent,
        target_agent: capsuleDraft.target_agent,
      })
      setToast({ text: `◈ ${selectedPeer.display_name} ← ${capsuleDraft.repo_name || 'capsule'}.agctx.json` })
      void refreshAll()
    } catch {
      setToast({ text: copy.errBeamCapsuleFailed, error: true })
    }
  }

  const handleBeamFile = async (fileToSend?: File, peerOverride?: IdentityCard) => {
    const target = peerOverride ?? selectedPeer
    const sess = target ? sessions[target.peer_id] : null
    const file = fileToSend ?? pickedFile
    if (!target || !sess) {
      setToast({ text: copy.lockFirst, error: true })
      return
    }
    if (!file) return
    try {
      const rec = await client.beamFile({
        file,
        peer_id: target.peer_id,
        session_id: sess.session_id,
        require_consent: requireConsent,
      })
      setTransfers((prev) => [rec, ...prev.filter((x) => x.transfer_id !== rec.transfer_id)])
      setToast({ text: `✓ ${file.name} → ${target.display_name} (SHA-256)` })
    } catch {
      setToast({ text: copy.errBeamFileFailed, error: true })
    }
  }

  const handleBeamClipboard = async () => {
    if (!selectedPeer || !activeSession) {
      setToast({ text: copy.lockFirst, error: true })
      return
    }
    if (!clipboardText.trim()) return
    try {
      const rec = await client.beamClipboard({
        peer_id: selectedPeer.peer_id,
        session_id: activeSession.session_id,
        text: clipboardText,
      })
      setTransfers((prev) => [rec, ...prev])
      setToast({ text: `✓ ${copy.clipboardSentLabel} ${selectedPeer.display_name}` })
    } catch {
      setToast({ text: copy.errBeamClipboardFailed, error: true })
    }
  }

  const handleScanImage = async (file: File) => {
    setScanning(true)
    try {
      const b64 = await fileToBase64(file)
      const res = await client.analyzeScan({
        image_base64: b64,
        hint: scanHint || undefined,
        locale,
      })
      setScanResult(res)
      setToast({ text: `◈ ${res.entity_name} (${res.analyzer_backend})` })
    } catch {
      setToast({ text: copy.errScanFailed, error: true })
    } finally {
      setScanning(false)
    }
  }

  const handleBeamDossier = async () => {
    if (!scanResult || !selectedPeer || !activeSession) {
      setToast({ text: copy.lockFirst, error: true })
      return
    }
    try {
      await client.beamCapsule({
        peer_id: selectedPeer.peer_id,
        session_id: activeSession.session_id,
        capsule: {
          version: '1.0',
          repo_name: 'kiroshi-dossier',
          branch: scanResult.category || 'optical-scan',
          git_diff_stat: scanResult.specs.map((s) => `${s.label}: ${s.value}`).join(' | '),
          summary: `${scanResult.entity_name} — ${scanResult.summary}`,
          key_files: scanResult.lore_tags,
          prompt_intent: `Analyze Kiroshi scan dossier for ${scanResult.entity_name}. ${scanResult.detected_text || ''}`,
          target_agent: capsuleDraft.target_agent || 'claude-code',
        },
      })
      setToast({ text: `◈ ${scanResult.entity_name} → ${selectedPeer.display_name}` })
      void refreshAll()
    } catch {
      setToast({ text: copy.errBeamDossierFailed, error: true })
    }
  }

  const placedPeers = useMemo(() => {
    const count = peers.length
    return peers.map((peer, idx) => {
      const angleDeg =
        count === 1 ? -90 : count === 2 ? (idx === 0 ? -125 : -55) : -140 + (280 * idx) / Math.max(1, count - 1)
      const rad = (angleDeg * Math.PI) / 180
      const radius = idx === 0 ? 31 : 36
      const xPct = Math.min(82, Math.max(18, 50 + Math.cos(rad) * radius))
      const yPct = Math.min(76, Math.max(18, 50 + Math.sin(rad) * radius))
      return { peer, xPct, yPct }
    })
  }, [peers])

  const selectedPlacement = placedPeers.find((p) => p.peer.peer_id === selectedPeer?.peer_id) ?? null

  return (
    <div className="gd-shell">
      <header className="gd-header">
        <div className="gd-brand">
          <div className="gd-emblem">◈</div>
          <div>
            <div className="gd-title">{copy.appTitle}</div>
            <div className="gd-tagline">{copy.tagline}</div>
          </div>
        </div>

        <div className="gd-header-actions">
          <span
            className="gd-status-pill"
            style={{
              color:
                connStatus === 'online'
                  ? 'var(--gd-emerald)'
                  : connStatus === 'connecting'
                    ? 'var(--gd-amber)'
                    : 'var(--gd-crimson)',
            }}
          >
            <span className="gd-dot" />
            {connStatus === 'online'
              ? copy.statusOnline
              : connStatus === 'connecting'
                ? copy.statusConnecting
                : copy.statusOffline}
          </span>
          <button className="gd-pill-btn" onClick={() => void refreshAll()}>
            {copy.rescan}
          </button>
          <button
            className="gd-pill-btn amber-outline"
            onClick={() => setLocale((l) => (l === 'zh-CN' ? 'en' : 'zh-CN'))}
          >
            {locale === 'zh-CN' ? 'EN' : '中文'}
          </button>
        </div>
      </header>

      {toast && (
        <div className={`gd-toast ${toast.error ? 'error' : ''}`}>
          <span>{toast.text}</span>
          <button
            style={{ background: 'none', border: 'none', color: 'inherit', cursor: 'pointer', fontWeight: 700 }}
            onClick={() => setToast(null)}
          >
            ✕
          </button>
        </div>
      )}

      <main className="gd-grid">
        {/* LEFT: Kiroshi LAN Peer Radar */}
        <section className="gd-panel">
          <div>
            <div className="gd-section-title">{copy.radarTitle}</div>
            <div className="gd-section-sub">{copy.radarSubtitle}</div>
          </div>

          <div className="gd-radar-stage">
            <svg className="gd-radar-svg" viewBox="0 0 100 100" preserveAspectRatio="none">
              <circle cx="50" cy="52" r="16" fill="none" stroke="rgba(0,240,255,0.22)" strokeWidth="0.35" />
              <circle cx="50" cy="52" r="30" fill="none" stroke="rgba(0,240,255,0.28)" strokeWidth="0.35" />
              <circle cx="50" cy="52" r="44" fill="none" stroke="rgba(0,240,255,0.38)" strokeWidth="0.4" />
              <line x1="6" y1="52" x2="94" y2="52" stroke="rgba(0,240,255,0.14)" strokeWidth="0.3" />
              <line x1="50" y1="8" x2="50" y2="96" stroke="rgba(0,240,255,0.14)" strokeWidth="0.3" />
              <line
                className="gd-sweep-arm"
                x1="50"
                y1="52"
                x2="50"
                y2="8"
                stroke="#00f0ff"
                strokeWidth="0.65"
                strokeLinecap="round"
              />
              {selectedPlacement && activeSession && (
                <path
                  d={`M 50 88 Q ${(50 + selectedPlacement.xPct) / 2 + 12} ${Math.min(50, selectedPlacement.yPct) - 10} ${selectedPlacement.xPct} ${selectedPlacement.yPct}`}
                  fill="none"
                  stroke="url(#sophonArc)"
                  strokeWidth="0.85"
                  strokeDasharray="2.5 1.4"
                />
              )}
              <defs>
                <linearGradient id="sophonArc" x1="0%" y1="100%" x2="100%" y2="0%">
                  <stop offset="0%" stopColor="#00f0ff" />
                  <stop offset="100%" stopColor="#ffb300" />
                </linearGradient>
              </defs>
            </svg>

            {placedPeers.length === 0 ? (
              <div
                style={{
                  position: 'absolute',
                  inset: 0,
                  display: 'grid',
                  placeItems: 'center',
                  padding: 24,
                  textAlign: 'center',
                }}
              >
                <div style={{ maxWidth: 340 }}>
                  <div style={{ color: 'var(--gd-cyan)', fontWeight: 700, marginBottom: 6 }}>{copy.radarEmptyTitle}</div>
                  <div style={{ color: 'var(--gd-text-sec)', fontSize: 13 }}>{copy.radarEmptyHint}</div>
                </div>
              </div>
            ) : (
              placedPeers.map(({ peer, xPct, yPct }) => {
                const sess = sessions[peer.peer_id]
                const locked = sess?.status === 'locked'
                const selected = selectedPeer?.peer_id === peer.peer_id
                const isDwelling = dwellPeerId === peer.peer_id

                return (
                  <div
                    key={peer.peer_id}
                    className={`gd-peer-node ${locked ? 'locked' : ''} ${selected ? 'selected' : ''}`}
                    style={{ left: `${xPct}%`, top: `${yPct}%` }}
                    onMouseEnter={() => startHoverDwell(peer)}
                    onMouseLeave={cancelHoverDwell}
                    onClick={() => (selected && !locked ? void lockPeer(peer) : setSelectedPeerId(peer.peer_id))}
                    onDragOver={(e) => e.preventDefault()}
                    onDrop={(e) => {
                      e.preventDefault()
                      const dropped = e.dataTransfer.files?.[0]
                      if (dropped) void handleBeamFile(dropped, peer)
                    }}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                      <strong style={{ fontSize: 14 }}>{peer.display_name}</strong>
                      <span style={{ fontSize: 11, color: locked ? 'var(--gd-amber)' : 'var(--gd-cyan)' }}>
                        {locked ? copy.lockedBadge : peer.device_kind}
                      </span>
                    </div>
                    {locked && sess && (
                      <div
                        style={{
                          marginTop: 4,
                          fontFamily: 'ui-monospace, monospace',
                          fontWeight: 700,
                          color: 'var(--gd-amber)',
                          fontSize: 13,
                        }}
                      >
                        {sess.sigil}
                      </div>
                    )}
                    {isDwelling && (
                      <div style={{ marginTop: 4, height: 4, borderRadius: 4, background: 'rgba(255,255,255,0.12)' }}>
                        <div
                          style={{
                            width: `${Math.round(dwellProgress * 100)}%`,
                            height: '100%',
                            borderRadius: 4,
                            background: 'linear-gradient(90deg,#00f0ff,#ffb300)',
                          }}
                        />
                      </div>
                    )}
                    {peer.active_agents && peer.active_agents.length > 0 && (
                      <div className="gd-agent-row">
                        {peer.active_agents.slice(0, 3).map((a) => (
                          <span key={a.name} className="gd-agent-chip">
                            {a.display_name || a.name}
                          </span>
                        ))}
                      </div>
                    )}
                  </div>
                )
              })
            )}

            <div className="gd-self-beacon">
              ✦ {selfCard?.display_name ?? 'GazeDrop WebSpatial'} · {copy.selfLabel}
            </div>
          </div>

          <div className="gd-sigil-bar">
            <div>
              <div style={{ fontSize: 12, color: activeSession ? 'var(--gd-amber)' : 'var(--gd-cyan)', fontWeight: 600 }}>
                {activeSession ? copy.sigilCaption : selectedPeer?.display_name ?? copy.radarEmptyTitle}
              </div>
              {activeSession ? (
                <div className="gd-sigil-glyphs">{activeSession.sigil}</div>
              ) : (
                <div style={{ fontSize: 12, color: 'var(--gd-text-muted)' }}>{copy.dropOntoPeerHint}</div>
              )}
            </div>
            {activeSession ? (
              <button
                className="gd-pill-btn danger"
                onClick={async () => {
                  await client.releaseSession(activeSession.session_id)
                  setSessions((prev) => {
                    const next = { ...prev }
                    if (selectedPeer) delete next[selectedPeer.peer_id]
                    return next
                  })
                }}
              >
                {copy.unlock}
              </button>
            ) : (
              <button
                className="gd-pill-btn primary"
                disabled={!selectedPeer}
                onClick={() => selectedPeer && void lockPeer(selectedPeer)}
              >
                {copy.lookToLock}
              </button>
            )}
          </div>
        </section>

        {/* RIGHT: Sophon Beam Deck */}
        <section className="gd-panel">
          <div className="gd-section-title" style={{ color: 'var(--gd-amber)' }}>
            {copy.deckTitle}
          </div>

          <div className="gd-tabs">
            <button className={`gd-tab ${activeTab === 'capsule' ? 'active' : ''}`} onClick={() => setActiveTab('capsule')}>
              {copy.tabCapsule}
            </button>
            <button className={`gd-tab ${activeTab === 'file' ? 'active' : ''}`} onClick={() => setActiveTab('file')}>
              {copy.tabFile}
            </button>
            <button className={`gd-tab ${activeTab === 'scan' ? 'active' : ''}`} onClick={() => setActiveTab('scan')}>
              {copy.tabScan}
            </button>
          </div>

          {activeTab === 'capsule' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10, flex: 1 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                <button className="gd-pill-btn" disabled={packing} onClick={() => void handlePackWorkspace()}>
                  {packing ? copy.packing : copy.packWorkspace}
                </button>
                {capsuleDraft.repo_name && (
                  <span style={{ fontFamily: 'ui-monospace, monospace', fontSize: 12, color: 'var(--gd-emerald)' }}>
                    ✓ {capsuleDraft.repo_name}@{capsuleDraft.branch || 'main'}
                  </span>
                )}
              </div>

              <div className="gd-field">
                <label>{copy.summaryLabel}</label>
                <textarea
                  className="gd-textarea"
                  rows={2}
                  value={capsuleDraft.summary}
                  placeholder={copy.summaryPlaceholder}
                  onChange={(e) => setCapsuleDraft((c) => ({ ...c, summary: e.target.value }))}
                />
              </div>

              <div className="gd-field">
                <label>{copy.promptLabel}</label>
                <textarea
                  className="gd-textarea"
                  rows={2}
                  value={capsuleDraft.prompt_intent}
                  placeholder={copy.promptPlaceholder}
                  onChange={(e) => setCapsuleDraft((c) => ({ ...c, prompt_intent: e.target.value }))}
                />
              </div>

              <div className="gd-field">
                <label>{copy.targetAgentLabel}</label>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
                  {AGENTS.map((a) => (
                    <button
                      key={a.id}
                      type="button"
                      className={`gd-pill-btn gd-chip-btn ${capsuleDraft.target_agent === a.id ? 'amber' : ''}`}
                      onClick={() => setCapsuleDraft((c) => ({ ...c, target_agent: a.id }))}
                    >
                      {a.label}
                    </button>
                  ))}
                </div>
              </div>

              <button className="gd-pill-btn amber" disabled={!activeSession} onClick={() => void handleBeamCapsule()}>
                {copy.beamCapsule}
              </button>
            </div>
          )}

          {activeTab === 'file' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10, flex: 1 }}>
              <input
                ref={fileInputRef}
                type="file"
                style={{ display: 'none' }}
                onChange={(e) => setPickedFile(e.target.files?.[0] ?? null)}
              />
              <button
                type="button"
                className="gd-dropzone"
                onClick={() => fileInputRef.current?.click()}
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  e.preventDefault()
                  const f = e.dataTransfer.files?.[0]
                  if (f) setPickedFile(f)
                }}
              >
                <div style={{ fontSize: 14, color: 'var(--gd-text-sec)' }}>
                  {pickedFile ? `📄 ${pickedFile.name} (${formatBytes(pickedFile.size)})` : copy.pickFileHint}
                </div>
              </button>

              <label style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12, color: 'var(--gd-text-sec)' }}>
                <input
                  type="checkbox"
                  checked={requireConsent}
                  onChange={(e) => setRequireConsent(e.target.checked)}
                />
                {copy.requireConsent}
              </label>

              <button
                className="gd-pill-btn primary"
                disabled={!activeSession || !pickedFile}
                onClick={() => void handleBeamFile()}
              >
                {copy.beamFile}
              </button>

              <div className="gd-field">
                <label>{copy.clipboardLabel}</label>
                <textarea
                  className="gd-textarea"
                  rows={2}
                  value={clipboardText}
                  placeholder={copy.clipboardPlaceholder}
                  onChange={(e) => setClipboardText(e.target.value)}
                />
              </div>
              <button
                className="gd-pill-btn amber-outline"
                disabled={!activeSession || !clipboardText.trim()}
                onClick={() => void handleBeamClipboard()}
              >
                {copy.beamClipboard}
              </button>
            </div>
          )}

          {activeTab === 'scan' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10, flex: 1 }}>
              <div className="gd-section-title">{copy.scanTitle}</div>
              <input
                className="gd-input"
                value={scanHint}
                placeholder={copy.scanHintPlaceholder}
                onChange={(e) => setScanHint(e.target.value)}
              />
              <input
                ref={scanInputRef}
                type="file"
                accept="image/*"
                style={{ display: 'none' }}
                onChange={(e) => {
                  const f = e.target.files?.[0]
                  if (f) void handleScanImage(f)
                }}
              />
              <button className="gd-pill-btn primary" disabled={scanning} onClick={() => scanInputRef.current?.click()}>
                {scanning ? copy.scanning : copy.scanPickImage}
              </button>

              {scanResult && (
                <div
                  style={{
                    padding: 12,
                    borderRadius: 14,
                    background: 'var(--gd-bg-card)',
                    border: '1px solid rgba(255,179,0,0.65)',
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 6,
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                    <strong style={{ color: 'var(--gd-amber)' }}>{scanResult.entity_name}</strong>
                    <span style={{ fontSize: 12, color: 'var(--gd-cyan)' }}>
                      {scanResult.category} · {Math.round(scanResult.confidence * 100)}%
                    </span>
                  </div>
                  <div style={{ fontSize: 13 }}>{scanResult.summary}</div>
                  {scanResult.specs.slice(0, 4).map((s) => (
                    <div key={s.label} style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                      <span style={{ color: 'var(--gd-text-muted)' }}>{s.label}</span>
                      <span style={{ fontFamily: 'ui-monospace, monospace' }}>{s.value}</span>
                    </div>
                  ))}
                  <button
                    className="gd-pill-btn amber"
                    disabled={!activeSession}
                    onClick={() => void handleBeamDossier()}
                  >
                    {copy.beamDossier}
                  </button>
                </div>
              )}
            </div>
          )}

          <div>
            <div style={{ fontSize: 12, color: 'var(--gd-text-muted)', marginBottom: 6 }}>{copy.recentReceipts}</div>
            <div className="gd-receipt-list">
              {transfers.length === 0 ? (
                <div style={{ fontSize: 12, color: 'var(--gd-text-muted)' }}>{copy.noReceipts}</div>
              ) : (
                transfers.slice(0, 5).map((t) => (
                  <div key={t.transfer_id} className="gd-receipt-row">
                    <span>
                      {t.filename} ({formatBytes(t.total_bytes)})
                    </span>
                    <span style={{ color: t.sha256_verified ? 'var(--gd-emerald)' : 'var(--gd-amber)', fontWeight: 700 }}>
                      {t.sha256_verified ? 'SHA-256 ✓' : t.status}
                    </span>
                  </div>
                ))
              )}
            </div>
          </div>
        </section>
      </main>

      {/* FLOATING +40px Z HOLOGRAPHIC CONSENT GATE (WebSpatial enable-xr) */}
      {activeConsent && (
        <div className="gd-consent-backdrop">
          <div className="gd-consent-card" enable-xr>
            <div style={{ fontFamily: 'ui-monospace, monospace', fontSize: 12, color: 'var(--gd-amber)', fontWeight: 700 }}>
              {copy.consentBadge}
            </div>
            <div style={{ fontSize: 21, fontWeight: 700 }}>
              {activeConsent.capsule ? copy.consentTitleCapsule : copy.consentTitleFile}
            </div>
            <div className="gd-sigil-bar">
              <div>
                <div style={{ fontSize: 11, color: 'var(--gd-text-muted)' }}>{copy.consentFrom}</div>
                <div style={{ fontWeight: 600 }}>{activeConsent.sender?.display_name ?? activeConsent.sender?.peer_id}</div>
              </div>
              <div style={{ textAlign: 'right' }}>
                <div style={{ fontSize: 11, color: 'var(--gd-text-muted)' }}>{copy.consentSigil}</div>
                <div style={{ fontFamily: 'ui-monospace, monospace', fontSize: 20, color: 'var(--gd-cyan)', fontWeight: 700 }}>
                  {activeConsent.sigil || '◈ ⬡ △ ⌘'}
                </div>
              </div>
            </div>

            {activeConsent.capsule ? (
              <div style={{ padding: 12, borderRadius: 12, background: 'rgba(6,14,27,0.8)', fontSize: 13, display: 'flex', flexDirection: 'column', gap: 6 }}>
                <div style={{ fontFamily: 'ui-monospace, monospace', color: 'var(--gd-cyan)' }}>
                  {activeConsent.capsule.repo_name} @ {activeConsent.capsule.branch}
                </div>
                <div>{activeConsent.capsule.summary}</div>
                <div style={{ color: 'var(--gd-amber)' }}>{activeConsent.capsule.prompt_intent}</div>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', marginTop: 4 }}>
                  {AGENTS.map((a) => (
                    <button
                      key={a.id}
                      type="button"
                      className={`gd-pill-btn gd-chip-btn ${dispatchAgent === a.id ? 'primary' : ''}`}
                      onClick={() => setDispatchAgent(a.id)}
                    >
                      {a.label}
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              activeConsent.transfer && (
                <div style={{ padding: 12, borderRadius: 12, background: 'rgba(6,14,27,0.8)', fontSize: 13 }}>
                  <strong>{activeConsent.transfer.filename}</strong> · {formatBytes(activeConsent.transfer.total_bytes)}
                </div>
              )
            )}

            <div style={{ display: 'flex', gap: 12, alignItems: 'center' }}>
              <button
                className="gd-pill-btn primary"
                style={{ flex: 1 }}
                onClick={async () => {
                  const updated = await client.approveInbox(activeConsent.id, 'save')
                  setInbox((prev) => prev.map((x) => (x.id === updated.id ? updated : x)))
                }}
              >
                {copy.consentSave}
              </button>
              {activeConsent.capsule && (
                <button
                  className="gd-pill-btn amber"
                  style={{ flex: 1.1 }}
                  onClick={async () => {
                    const updated = await client.approveInbox(activeConsent.id, 'dispatch', dispatchAgent)
                    setInbox((prev) => prev.map((x) => (x.id === updated.id ? updated : x)))
                  }}
                >
                  {copy.consentDispatch}
                </button>
              )}
              <button
                className="gd-pill-btn danger"
                style={{ marginLeft: 12 }}
                onClick={async () => {
                  const updated = await client.rejectInbox(activeConsent.id)
                  setInbox((prev) => prev.map((x) => (x.id === updated.id ? updated : x)))
                }}
              >
                {copy.consentReject}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  )
}
