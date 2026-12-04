import { useEffect, useRef, useState } from 'react'
import { ChevronLeft, Glasses, Monitor, TabletSmartphone, X } from 'lucide-react'
import { FileDrop, FileGlyph } from './FileDrop'
import { formatFileSize } from './format'
import { InboxRequest, SavedExcerpt } from './InboxRequest'
import { BundleRequest } from './BundleRequest'
import { excerptText, isTextExcerpt, matchesExcerptReceipt } from './textExcerpt'
import { DeliveryReceipt, phaseLabel, TransferProgress } from './TransferProgress'
import { PairingCode, pairingText } from './PairingCode'
import { BrandMark } from './BrandMark'
import { hasDeliveryReceipt, receiptAccessEnded, recordPhase, sameReceipt, verified, visiblePhase, type TransferPhase } from './transferState'
import { GazeDropDaemonClient, isUploadAbortError } from './api/client'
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

const focusKey = 'gazedrop.currentTransfer'
function readFocusedId() {
  try { return sessionStorage.getItem(focusKey) } catch { return null }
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
  const [focusedId, setFocusedId] = useState<string | null>(readFocusedId)
  const [upload, setUpload] = useState<{ bytes: number; total?: number } | null>(null)
  const [sendError, setSendError] = useState<'unknown' | 'unverified' | null>(null)
  const [sendCancelled, setSendCancelled] = useState(false)
  const [receipt, setReceipt] = useState<TransferRecord | null>(null)
  const [deciding, setDeciding] = useState<{ id: string; save: boolean } | null>(null)
  const [inboxResult, setInboxResult] = useState<{
    id: string; saved: boolean; name?: string; record?: TransferRecord; excerpt?: boolean; text?: string; sender?: string; bundle?: boolean
  } | null>(null)
  const [error, setError] = useState<CopyKey | null>(null)
  const pairingBusy = useRef(false)
  const sendingBusy = useRef(false)
  const decisionBusy = useRef(false)
  // Handle for the in-flight upload XHR (T39); abort() cancels the request.
  const uploadController = useRef<AbortController | null>(null)
  const peers = nearbyPeers(snapshot)
  const online = status === 'online'
  const selectedPeer = peers.find((p) => selection?.peer_id === p.peer_id)
  const pairedSession = selection && snapshot.sessions.find((s) => s.session_id === selection.session_id &&
    s.peer_id === selection.peer_id && pairingText(s) === pairingText(selection))
  const pending = (snapshot.inbox ?? []).filter((item) => item.status === 'pending_approval')
  const transfers = snapshot.transfers ?? []
  const focusedRecord = transfers.find((r) => r.transfer_id === focusedId && r.direction === 'send')
  const currentRecord = receipt ? (focusedRecord && sameReceipt(receipt, focusedRecord) ? focusedRecord : receipt)
    : !selection ? focusedRecord : focusedRecord && focusedRecord.peer_id === selection.peer_id &&
      focusedRecord.session_id === selection.session_id && focusedRecord.total_bytes === file?.size ? focusedRecord : undefined
  const resumed = !selection && Boolean(currentRecord)
  const inbound = (snapshot.sessions ?? []).filter((session) => !session.target_url && usableSession(session))
  const receiving = transfers.filter((r) => r.direction === 'receive' && ['in_progress', 'staging'].includes(r.status) &&
    !pending.some((item) => item.transfer?.transfer_id === r.transfer_id) && r.transfer_id !== inboxResult?.record?.transfer_id)
  const waitingForDaemon = upload && upload.total != null && upload.bytes >= upload.total
  const phase: TransferPhase | null = sendError && (!currentRecord || ['in_progress', 'staging'].includes(currentRecord.status)) ? sendError : currentRecord ? recordPhase(currentRecord) :
    sending ? (waitingForDaemon ? 'preparing' : upload ? 'uploading' : 'preparing') : null
  const sendPhase = phase && visiblePhase(phase, online)

  function focusTransfer(id: string | null) {
    setFocusedId(id)
    try {
      if (id) sessionStorage.setItem(focusKey, id)
      else sessionStorage.removeItem(focusKey)
    } catch { /* The current transfer remains available in this tab. */ }
  }

  useEffect(() => {
    document.documentElement.lang = locale
    saveLocale(locale)
  }, [locale])

  // Cancel any in-flight upload XHR if the companion view unmounts.
  useEffect(() => () => { uploadController.current?.abort() }, [])

  useEffect(() => {
    if (inboxResult?.excerpt && !snapshot.inbox?.some((item) => item.id === inboxResult.id && isTextExcerpt(item))) {
      setInboxResult(null)
    }
  }, [inboxResult, snapshot.inbox])

  useEffect(() => {
    // Pairing limits when an upload can start. An upload in flight and its receipt have their own lifetime.
    if (!selection || sending || receipt || sendError || currentRecord) return
    const expire = () => {
      if (sendingBusy.current) return
      setSelection(null)
      setConfirmed(false)
      setFile(null)
      setError('errSession')
    }
    if (!pairedSession || !usableSession(pairedSession) || !selectedPeer || !online) {
      expire()
      return
    }
    if (!selection.expires_at) return
    const timer = window.setTimeout(expire, Math.max(0, Date.parse(selection.expires_at) - Date.now()))
    return () => window.clearTimeout(timer)
  }, [selection, pairedSession, selectedPeer, online, sending, receipt, sendError, currentRecord])

  function nextFile() {
    setFile(null)
    setReceipt(null)
    setUpload(null)
    setSendError(null)
    setSendCancelled(false)
    focusTransfer(null)
  }

  function clearSelection() {
    setConfirmed(false)
    setSelection(null)
    nextFile()
  }

  function startAnotherTransfer() {
    setError(null)
    const paired = selection && selectedPeer && online && pairedSession && usableSession(selection) && usableSession(pairedSession)
    if (paired && !receiptAccessEnded(currentRecord?.receipt_check)) nextFile()
    else clearSelection()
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
    if (sendingBusy.current || pairingBusy.current) return
    // The receiver can still save after the sender returns to Nearby.
    if (!selection || focusedId || transfers.some((r) =>
      r.direction === 'send' && r.session_id === selection.session_id && r.status === 'pending_approval')) {
      clearSelection()
      setError(null)
      return
    }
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
    setSendCancelled(false)
  }

  function cancelSend() {
    // The XHR is wired to this controller's signal in client.beamFile.
    if (sendingBusy.current) uploadController.current?.abort()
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
    setSendError(null)
    setSendCancelled(false)
    setUpload(null)
    const requestId = crypto.randomUUID?.()
    focusTransfer(requestId ?? null)
    const controller = new AbortController()
    uploadController.current = controller
    sendingBusy.current = true
    setSending(true)
    try {
      const record = await client.beamFile({
        peer_id: selection.peer_id, session_id: selection.session_id, transfer_id: requestId, file, require_consent: true,
      }, (bytes, total) => setUpload({ bytes, total }), controller.signal)
      if (!record.transfer_id || record.direction !== 'send' || record.peer_id !== selection.peer_id ||
          record.session_id !== selection.session_id || record.total_bytes !== file.size ||
          !['pending_approval', 'completed', 'rejected', 'saved'].includes(record.status) || !verified(record)) {
        setSendError('unverified')
        return
      }
      focusTransfer(record.transfer_id)
      acceptEvent({ type: 'transfer.completed', payload: record })
      setReceipt(record)
    } catch (err) {
      if (isUploadAbortError(err)) {
        // User pressed stop: keep the selected file and return to the ready
        // state so the same file can be sent again (T39).
        setSendCancelled(true)
        setUpload(null)
      } else {
        setSendError('unknown')
      }
    } finally {
      sendingBusy.current = false
      setSending(false)
      if (uploadController.current === controller) uploadController.current = null
    }
  }

  async function decide(item: InboxItem, save: boolean) {
    if (!online || decisionBusy.current || item.status !== 'pending_approval') return
    if (save && (item.reject_only || !pairingText(item) || !item.session_id)) return
    const excerpt = isTextExcerpt(item)
    const text = excerpt ? excerptText(item) : undefined
    if (save && excerpt && text === undefined) return
    decisionBusy.current = true
    setError(null)
    setInboxResult(null)
    setDeciding({ id: item.id, save })
    try {
      const updated = save ? await client.approveInbox(item.id, 'save') : await client.rejectInbox(item.id)
      if (updated.id !== item.id || updated.status !== (save ? 'saved' : 'rejected') ||
          (excerpt && (!matchesExcerptReceipt(item, updated) || (save && !updated.saved_path)))) {
        setError('errDecision')
        return
      }
      acceptEvent({ type: 'inbox.decided', payload: updated })
      const isBundle = item.kind === 'context_bundle'
      setInboxResult(isBundle
        ? { id: item.id, saved: save, bundle: true }
        : excerpt ? { id: item.id, excerpt: true, saved: save, text: save ? text : undefined, sender: item.sender?.display_name || item.sender?.peer_id } :
        { id: item.id, saved: save, name: item.reject_only ? undefined : item.transfer?.filename,
          record: item.reject_only ? undefined : updated.transfer ?? item.transfer })
    } catch {
      setError('errDecision')
    } finally {
      decisionBusy.current = false
      setDeciding(null)
      void refresh()
    }
  }

  const title = tab === 'send' ? (selectedPeer?.display_name || selection?.peer_name || currentRecord?.peer_name || c.nearby) : c[tab]
  return (
    <div className="app">
      <header className="topbar">
        <div className="top-inner">
          <BrandMark />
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
        {tab === 'send' && (selection || resumed) && <button className="back" onClick={unpair} disabled={sending || Boolean(pairing)}><ChevronLeft size={18} aria-hidden="true" />{c.back}</button>}
        <div className="heading">
          <h1>{title}</h1>
          {((!selection && !resumed) || tab !== 'send') && <button type="button" className="secondary" disabled={refreshing} onClick={() => void refresh()}>
            {refreshing ? c.refreshing : online ? c.refresh : c.reconnect}
          </button>}
        </div>
        {status === 'offline' && <p role="status" className="notice">{c.offlineHint}</p>}
        {error && <p className="notice error" role="alert">{c[error]}</p>}

        {((tab === 'send' && !selection && !resumed) || tab === 'inbox') && inbound
          .filter((session) => !pending.some((item) => item.session_id === session.session_id) && !receiving.some((r) => r.session_id === session.session_id))
          .map((session) => <div className="inbound-code" key={session.session_id}>
            <div><strong>{session.peer_name}</strong><p>{c.incomingPair}</p></div>
            <span className="sigil small"><PairingCode value={session} locale={locale} /></span>
          </div>)}

        {tab === 'send' && !selection && !resumed && <>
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

        {tab === 'send' && (selection || resumed) && <>
          {sendCancelled && <p className="notice" role="status">{c.uploadCancelled}</p>}
          {sendPhase ? <>
            <TransferProgress phase={sendPhase} locale={locale} file={file ?? undefined}
              name={file?.name ?? currentRecord?.filename} size={file?.size ?? currentRecord?.total_bytes}
              type={file?.type ?? currentRecord?.mime_type} bytes={currentRecord?.bytes_sent ?? upload?.bytes}
              total={currentRecord?.total_bytes ?? upload?.total} checksum={currentRecord && verified(currentRecord)}
              outgoingReceipt={currentRecord && hasDeliveryReceipt(currentRecord)} />
            {sending && <div className="actions upload-actions">
              <button type="button" className="secondary cancel-upload" onClick={cancelSend}>
                <X size={16} strokeWidth={2} aria-hidden="true" />{c.cancelUpload}
              </button>
            </div>}
            {!sending && !['sending', 'checking', 'receiving', 'preparing', 'uploading'].includes(sendPhase) && <div className="actions">
              {sendPhase === 'failed' && selection && file && usableSession(selection) && <button type="button" className="primary" disabled={!online} onClick={() => void sendFile()}>{c.retryFile}</button>}
              <button type="button" className="secondary" onClick={startAnotherTransfer}>{c.anotherFile}</button>
            </div>}
          </> : !confirmed && selection ? <section className="pair-sheet">
            <h2>{c.compare}</h2><p>{c.compareHint}</p><p className="sigil"><PairingCode value={selection} locale={locale} /></p>
            <div className="actions"><button type="button" className="primary" onClick={() => setConfirmed(true)}>{c.confirmed}</button>
              <button type="button" className="secondary" disabled={Boolean(pairing)} onClick={unpair}>{c.cancel}</button></div>
          </section> : <>
            <p className="intro">{c.selectHint}</p>
            <FileDrop file={file} locale={locale} disabled={sending} onFile={chooseFile} />
            {file && <div className="actions"><button className="primary" type="button" disabled={!online || sending} onClick={() => void sendFile()}>{c.sendFile}</button></div>}
          </>}
        </>}

        {tab === 'inbox' && <>
          {inboxResult?.bundle && <p className="notice" role="status">{inboxResult.saved ? c.bundleSaved : c.bundleRejected}</p>}
          {inboxResult?.excerpt && (inboxResult.saved && inboxResult.text !== undefined ?
            <SavedExcerpt key={inboxResult.id} text={inboxResult.text} sender={inboxResult.sender} locale={locale} /> :
            <p className="notice" role="status">{c.excerptRejected}</p>)}
          {inboxResult && !inboxResult.excerpt && !inboxResult.bundle && <TransferProgress locale={locale} phase={inboxResult.saved ? 'savedHere' : 'rejected'}
            name={inboxResult.name} size={inboxResult.record?.total_bytes} type={inboxResult.record?.mime_type}
            checksum={inboxResult.record && verified(inboxResult.record)} />}
          {receiving.map((r) => <TransferProgress key={r.transfer_id} locale={locale} phase={recordPhase(r)}
            name={r.filename} size={r.total_bytes} type={r.mime_type} bytes={r.bytes_sent} total={r.total_bytes} />)}
          {pending.length === 0 && !inboxResult && receiving.length === 0 && inbound.length === 0 && <Empty title={c.noInbox} hint={c.noInboxHint} />}
          {pending.length > 0 && <ul className="list">{pending.map((item) => item.kind === 'context_bundle' ?
            <BundleRequest key={item.id} item={item} locale={locale}
              busy={!online || Boolean(deciding)} saving={deciding?.id === item.id && deciding.save} onDecide={decide} /> :
            <InboxRequest key={item.id} item={item} locale={locale}
              busy={!online || Boolean(deciding)} saving={deciding?.id === item.id && deciding.save} onDecide={decide} />)}</ul>}
        </>}

        {tab === 'activity' && (transfers.length === 0 ? <Empty title={c.noActivity} hint={c.noActivityHint} /> :
          <ul className="list">{transfers.map((item) => <li className="row activity" key={item.transfer_id}>
            <FileGlyph type={item.mime_type} /><div className="row-copy"><strong>{item.filename || c.file}</strong>
              <p>{item.direction === 'send' ? c.to : c.from} {item.peer_name || c.none} · {formatFileSize(item.total_bytes, locale)}</p>
              {['in_progress', 'staging'].includes(item.status) && <TransferProgress locale={locale} compact
                phase={recordPhase(item)} bytes={item.bytes_sent} total={item.total_bytes} />}
            </div>{hasDeliveryReceipt(item) ? <DeliveryReceipt locale={locale} compact phase={visiblePhase(recordPhase(item), online)} /> : <div className="record-status">{!['in_progress', 'staging'].includes(item.status) && <strong>{phaseLabel(recordPhase(item), locale)}</strong>}
              {['pending_approval', 'saved', 'completed'].includes(item.status) && <p>{verified(item) ? c.verified : c.unverified}</p>}
            </div>}
          </li>)}</ul>)}
      </main>
    </div>
  )
}
