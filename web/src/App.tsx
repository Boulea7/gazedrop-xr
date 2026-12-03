import { useEffect, useRef, useState } from 'react'
import { ChevronLeft, Glasses, Monitor, TabletSmartphone } from 'lucide-react'
import { FileDrop, FileGlyph, formatFileSize } from './FileDrop'
import { TransferSteps } from './TransferSteps'
import { GazeDropDaemonClient } from './api/client'
import { COPY, detectDefaultLocale, saveLocale, type CopyKey, type Locale } from './i18n'
import type { GazeSession, IdentityCard, InboxItem, TransferRecord } from './protocol/types'
import { nearbyPeers, usableSession, useCompanion } from './useCompanion'

const localClient = new GazeDropDaemonClient()
type Tab = 'send' | 'inbox' | 'activity'
type DeviceKind = 'mac' | 'headset' | 'windows' | 'linux' | 'device'

function deviceKind(card: IdentityCard): DeviceKind {
  if (card.device_kind === 'pico-space-pro') return 'headset'
  if (card.device_kind === 'mac' || card.device_kind === 'windows' || card.device_kind === 'linux') return card.device_kind
  return 'device'
}

function DeviceGlyph({ card }: { card: IdentityCard }) {
  const kind = deviceKind(card)
  const Icon = kind === 'headset' ? Glasses : kind === 'device' ? TabletSmartphone : Monitor
  return <span className="device-icon" aria-hidden="true"><Icon size={28} strokeWidth={1.55} /></span>
}

function recordedState(record: TransferRecord): CopyKey {
  switch (record.status) {
    case 'pending_approval': return 'pending'
    case 'approved':
    case 'saved': return 'saved'
    case 'completed': return record.direction === 'send' ? 'sent' : 'received'
    case 'failed': return 'failed'
    case 'rejected': return 'rejected'
    case 'in_progress':
    case 'staging': return 'transfer'
    default: return 'unknown'
  }
}

function verified(record: TransferRecord) {
  return record.sha256_verified && /^[a-f0-9]{64}$/i.test(record.sha256)
}

function Empty({ title, hint }: { title: string; hint: string }) {
  return <div className="empty"><h2>{title}</h2><p>{hint}</p></div>
}

export function App({ client = localClient }: { client?: GazeDropDaemonClient }) {
  const [locale, setLocale] = useState<Locale>(detectDefaultLocale)
  const c = COPY[locale]
  const { snapshot, status, refreshing, refresh, acceptEvent } = useCompanion(client)
  const [tab, setTab] = useState<Tab>('send')
  const [selection, setSelection] = useState<GazeSession | null>(null)
  const [confirmed, setConfirmed] = useState(false)
  const [file, setFile] = useState<File | null>(null)
  const [pairing, setPairing] = useState<string | null>(null)
  const [sending, setSending] = useState(false)
  const [receipt, setReceipt] = useState<TransferRecord | null>(null)
  const [deciding, setDeciding] = useState<string | null>(null)
  const [inboxResult, setInboxResult] = useState<{ name: string; saved: boolean } | null>(null)
  const [error, setError] = useState<CopyKey | null>(null)
  const pairingBusy = useRef(false)
  const sendingBusy = useRef(false)
  const decisionBusy = useRef(false)
  const peers = nearbyPeers(snapshot)
  const online = status === 'online'
  const selectedPeer = peers.find((p) => selection?.peer_id === p.peer_id)
  const pending = (snapshot.inbox ?? []).filter((item) => item.status === 'pending_approval')
  const transfers = snapshot.transfers ?? []
  const latestReceipt = receipt && (transfers.find((item) =>
    item.transfer_id === receipt.transfer_id && item.direction === 'send' &&
    item.peer_id === receipt.peer_id && item.session_id === receipt.session_id &&
    item.sha256 === receipt.sha256 && verified(item)) ?? receipt)
  const inbound = (snapshot.sessions ?? []).filter((session) => !session.target_url && usableSession(session))
  const sendProgress = sending && selection && file
    ? transfers.find((item) => item.direction === 'send' && item.status === 'in_progress' &&
      item.session_id === selection.session_id && item.filename === file.name)
    : undefined

  useEffect(() => {
    document.documentElement.lang = locale
    saveLocale(locale)
  }, [locale])

  useEffect(() => {
    // Pairing limits when an upload can start. An upload in flight and its receipt have their own lifetime.
    if (!selection || sending || receipt) return
    const expire = () => {
      if (sendingBusy.current) return
      setSelection(null)
      setConfirmed(false)
      setFile(null)
      setError('errSession')
    }
    const known = snapshot.sessions.some((session) =>
      session.session_id === selection.session_id && session.peer_id === selection.peer_id &&
      session.sigil === selection.sigil && usableSession(session))
    if (!known || !selectedPeer || !online) {
      expire()
      return
    }
    if (!selection.expires_at) return
    const timer = window.setTimeout(expire, Math.max(0, Date.parse(selection.expires_at) - Date.now()))
    return () => window.clearTimeout(timer)
  }, [selection, snapshot.sessions, selectedPeer, online, sending, receipt])

  function clearSelection() {
    setConfirmed(false)
    setSelection(null)
    setReceipt(null)
    setFile(null)
  }

  async function pair(peer: IdentityCard) {
    if (pairingBusy.current || sendingBusy.current || !online) return
    pairingBusy.current = true
    setPairing(peer.peer_id)
    setError(null)
    clearSelection()
    try {
      const session = await client.lockPeer(peer.peer_id)
      if (!usableSession(session) || !session.target_url || session.peer_id !== peer.peer_id) {
        setError('errSession')
        return
      }
      acceptEvent({ type: 'gaze_lock.established', payload: session })
      setSelection(session)
    } catch {
      setError('errPair')
    } finally {
      pairingBusy.current = false
      setPairing(null)
    }
  }

  async function unpair() {
    if (!selection || sendingBusy.current || pairingBusy.current) return
    if (!usableSession(selection)) {
      clearSelection()
      setError(null)
      return
    }
    pairingBusy.current = true
    setPairing(selection.peer_id)
    setError(null)
    try {
      await client.releaseSession(selection.session_id)
      acceptEvent({ type: 'gaze_lock.closed', payload: selection })
      clearSelection()
    } catch {
      setError('errDisconnect')
    } finally {
      pairingBusy.current = false
      setPairing(null)
    }
  }

  function chooseFile(next: File) {
    if (!confirmed || sendingBusy.current) return
    setFile(next)
    setReceipt(null)
    setError(null)
  }

  async function sendFile() {
    if (!selection || !selectedPeer || !file || !confirmed || !online || sendingBusy.current) return
    if (!usableSession(selection)) {
      clearSelection()
      setError('errSession')
      return
    }
    setError(null)
    setReceipt(null)
    sendingBusy.current = true
    setSending(true)
    try {
      const record = await client.beamFile({
        peer_id: selection.peer_id, session_id: selection.session_id, file, require_consent: true,
      })
      if (!record.transfer_id || record.direction !== 'send' || record.peer_id !== selection.peer_id ||
          record.session_id !== selection.session_id || record.total_bytes !== file.size ||
          record.bytes_sent !== file.size || !['pending_approval', 'completed'].includes(record.status) || !verified(record)) {
        setError('errReceipt')
        return
      }
      acceptEvent({ type: 'transfer.completed', payload: record })
      setReceipt(record)
      setFile(null)
    } catch {
      setError('errSend')
    } finally {
      sendingBusy.current = false
      setSending(false)
    }
  }

  async function decide(item: InboxItem, save: boolean) {
    if (!online || decisionBusy.current || item.status !== 'pending_approval') return
    if (save && (item.reject_only || !item.sigil?.trim() || !item.session_id)) return
    decisionBusy.current = true
    setError(null)
    setInboxResult(null)
    setDeciding(item.id)
    try {
      const updated = save ? await client.approveInbox(item.id, 'save') : await client.rejectInbox(item.id)
      if (updated.id !== item.id || updated.status !== (save ? 'saved' : 'rejected')) {
        setError('errDecision')
        return
      }
      acceptEvent({ type: 'inbox.decided', payload: updated })
      setInboxResult({ name: item.reject_only ? '' : item.transfer?.filename ?? '', saved: save })
    } catch {
      setError('errDecision')
    } finally {
      decisionBusy.current = false
      setDeciding(null)
      void refresh()
    }
  }

  const title = tab === 'send' ? (selectedPeer?.display_name || selection?.peer_name || c.nearby) : c[tab]
  return (
    <div className="app">
      <header className="topbar">
        <div className="top-inner">
          <div className="brand"><img src="/favicon.svg" width="30" height="30" alt="" /><span>GazeDrop</span></div>
          <nav className="tabs" aria-label={c.navigation}>
            {(['send', 'inbox', 'activity'] as const).map((name) => (
              <button key={name} type="button" aria-current={tab === name ? 'page' : undefined} onClick={() => {
                setTab(name)
                setError(null)
                setInboxResult(null)
              }}>
                {c[name]}{name === 'inbox' && pending.length > 0 && <span className="count">{pending.length}</span>}
              </button>
            ))}
          </nav>
          <button type="button" className="quiet language" aria-label={c.language} onClick={() => setLocale(locale === 'en' ? 'zh-CN' : 'en')}>
            {locale === 'en' ? '中文' : 'English'}
          </button>
        </div>
      </header>
      <main className="content">
        <div className="local-state" role="status"><span className={'dot ' + status} />{snapshot.self?.display_name || c.localDevice}<span className="state-separator">/</span>{c[status]}</div>
        {tab === 'send' && selection && <button className="back" onClick={unpair} disabled={sending || Boolean(pairing)}><ChevronLeft size={18} aria-hidden="true" />{c.back}</button>}
        <div className="heading">
          <h1>{title}</h1>
          {(!selection || tab !== 'send') && <button type="button" className="secondary" disabled={refreshing} onClick={() => void refresh()}>
            {refreshing ? c.refreshing : online ? c.refresh : c.reconnect}
          </button>}
        </div>
        {status === 'offline' && <p role="status" className="notice">{c.offlineHint}</p>}
        {error && <p className="notice error" role="alert">{c[error]}</p>}

        {((tab === 'send' && !selection) || tab === 'inbox') && inbound
          .filter((session) => !pending.some((item) => item.session_id === session.session_id))
          .map((session) => <div className="inbound-code" key={session.session_id}>
            <div><strong>{session.peer_name}</strong><p>{c.incomingPair}</p></div>
            <span className="sigil small">{session.sigil}</span>
          </div>)}

        {tab === 'send' && !selection && <>
          {peers.length > 0 && <p className="intro">{c.nearbyHint}</p>}
          {peers.length === 0 ? <Empty title={c.noPeers} hint={c.nearbyHint} /> :
            <ul className="list">{peers.map((peer) => <li className="row" key={peer.peer_id}>
              <DeviceGlyph card={peer} />
              <div className="row-copy"><strong>{peer.display_name}</strong><p>{c[deviceKind(peer)]}</p></div>
              <button type="button" className="secondary" disabled={!online || Boolean(pairing)} onClick={() => void pair(peer)}>
                {pairing === peer.peer_id ? c.pairing : c.pair}
              </button>
            </li>)}</ul>}
        </>}

        {tab === 'send' && selection && <>
          <TransferSteps locale={locale}
            complete={latestReceipt ? (['saved', 'completed', 'approved'].includes(latestReceipt.status) ? 4 : 3) : file ? 2 : confirmed ? 1 : 0}
            waiting={latestReceipt?.status === 'pending_approval'}
            failed={error === 'errSend' || error === 'errReceipt' || latestReceipt?.status === 'failed' || latestReceipt?.status === 'rejected'} />
          {!latestReceipt && <p className="intro">{confirmed ? c.selectHint : c.compareHint}</p>}
          {!confirmed ? <section className="pair-sheet">
            <h2>{c.compare}</h2><p className="sigil">{selection.sigil}</p>
            <div className="actions"><button type="button" className="primary" onClick={() => setConfirmed(true)}>{c.confirmed}</button>
              <button type="button" className="secondary" disabled={Boolean(pairing)} onClick={unpair}>{c.cancel}</button></div>
          </section> : <>
            {!latestReceipt && <FileDrop file={file} locale={locale} disabled={sending} onFile={chooseFile} />}
            {file && <div className="actions"><button className="primary" type="button" disabled={!online || sending} onClick={() => void sendFile()}>
              {sending ? c.sending : c.sendFile}
            </button></div>}
            {sending && <div className="progress" role="status"><label>{sendProgress ? c.transfer : c.preparing}
              {sendProgress && <span className="progress-amount">{Math.floor(sendProgress.percent)}% · {formatFileSize(sendProgress.bytes_sent, locale)} / {formatFileSize(sendProgress.total_bytes, locale)}</span>}
              <progress max="100" value={sendProgress?.percent} /></label></div>}
            {latestReceipt && <>
              <div className="delivery" role="status">
                <FileGlyph type={latestReceipt.mime_type} />
                <div><strong>{latestReceipt.status === 'completed' ? c.acceptedByPeer : c[recordedState(latestReceipt)]}</strong>
                  <p>{latestReceipt.filename} · {formatFileSize(latestReceipt.total_bytes, locale)} · {verified(latestReceipt) ? c.verified : c.unverified}</p></div>
              </div>
              <button type="button" className="secondary" onClick={() => setReceipt(null)}>{c.anotherFile}</button>
            </>}
          </>}
        </>}

        {tab === 'inbox' && <>
          {inboxResult && <p className="notice" role="status">{inboxResult.saved ? c.saved : c.rejected}{inboxResult.name && ' · ' + inboxResult.name}</p>}
          {pending.some((item) => !item.reject_only) && <p className="intro">{c.inboxHint}</p>}
          {pending.length === 0 ? <Empty title={c.noInbox} hint={c.noInboxHint} /> :
            <ul className="list">{pending.map((item) => item.reject_only ? <li className="row" key={item.id}>
              <div className="row-copy"><p>{c.legacyRequest}</p></div>
              <button type="button" className="secondary" disabled={!online || Boolean(deciding)} onClick={() => void decide(item, false)}>{c.reject}</button>
            </li> : <li className="incoming" key={item.id}>
              <div className="row"><FileGlyph type={item.transfer?.mime_type} /><div className="row-copy">
                <strong>{item.transfer?.filename || (item.kind === 'capsule' ? c.contextFile : c.file)}</strong>
                <p>{c.from} {item.sender?.display_name || c.none}{item.transfer && ' · ' + formatFileSize(item.transfer.total_bytes, locale)}</p>
              </div></div>
              {item.session_id && item.sigil ? <div className="matched"><span>{c.code}</span><strong>{item.sigil}</strong></div> : <p className="notice">{c.noCode}</p>}
              <div className="actions"><button type="button" className="primary" disabled={!online || Boolean(deciding) || !item.session_id || !item.sigil?.trim()}
                onClick={() => void decide(item, true)}>{deciding === item.id ? c.saving : c.save}</button>
                <button type="button" className="secondary" disabled={!online || Boolean(deciding)} onClick={() => void decide(item, false)}>{c.reject}</button></div>
            </li>)}</ul>}
        </>}

        {tab === 'activity' && (transfers.length === 0 ? <Empty title={c.noActivity} hint={c.noActivityHint} /> :
          <ul className="list">{transfers.map((item) => <li className="row activity" key={item.transfer_id}>
            <FileGlyph type={item.mime_type} /><div className="row-copy"><strong>{item.filename || c.file}</strong>
              <p>{item.direction === 'send' ? c.to : c.from} {item.peer_name || c.none} · {formatFileSize(item.total_bytes, locale)}</p>
              {item.status === 'in_progress' && <progress aria-label={c.transfer} value={item.percent} max="100" />}
            </div><div className="record-status"><strong>{c[recordedState(item)]}</strong>
              {['pending_approval', 'saved', 'completed'].includes(item.status) && <p>{verified(item) ? c.verified : c.unverified}</p>}
            </div>
          </li>)}</ul>)}
      </main>
    </div>
  )
}
