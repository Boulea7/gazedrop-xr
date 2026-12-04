import { Check, CircleAlert, Clock3, X } from 'lucide-react'
import { FileGlyph, FilePreview } from './FileDrop'
import { formatFileSize } from './format'
import { COPY, type CopyKey, type Locale } from './i18n'
import type { TransferPhase } from './transferState'

const labels: Record<TransferPhase, CopyKey> = {
  preparing: 'preparing', uploading: 'uploadLocal', sending: 'sendingPeer', receiving: 'receivingPeer',
  checking: 'checking', pending: 'waitSave', pendingHere: 'saveHere', saving: 'localSaving',
  unavailable: 'offlineReceipt', expired: 'expiredReceipt', accessEnded: 'decisionUnknown', delivered: 'deliveredOnly', saved: 'savedPeer',
  savedHere: 'savedHere', rejected: 'rejected', failed: 'failed', unverified: 'unverified', unknown: 'unknown',
}

export function phaseLabel(phase: TransferPhase, locale: Locale) { return COPY[locale][labels[phase]] }

const decisions: Partial<Record<TransferPhase, [CopyKey, CopyKey?]>> = {
  pending: ['waitingDecision', 'waitingGuidance'], unavailable: ['unavailableDecision', 'unavailableGuidance'],
  expired: ['decisionUnknown', 'expiredGuidance'], accessEnded: ['decisionUnknown', 'endedGuidance'],
  delivered: ['decisionUnknown', 'legacyGuidance'], saved: ['savedPeer'], rejected: ['recipientDeclined'],
}

export function DeliveryReceipt({ phase, locale, compact = false }: { phase: TransferPhase; locale: Locale; compact?: boolean }) {
  const c = COPY[locale]
  const decision = decisions[phase]
  if (!decision) return null
  const [title, guidance] = decision
  return <div className={'delivery-receipt' + (compact ? ' receipt-compact' : '')}>
    <p className="delivery-fact"><span className="delivery-light" aria-hidden="true" />{c.deliveryFact}<span className="receipt-check">{c.verified}</span></p>
    <strong className="phase-name" role={compact ? undefined : 'status'} aria-atomic={compact ? undefined : true}>{c[title]}</strong>
    {guidance && <p className="receipt-guidance">{c[guidance]}</p>}
  </div>
}

export function TransferProgress({ phase, name, size, type, file, locale, bytes, total, checksum, outgoingReceipt, compact = false }: {
  phase: TransferPhase; name?: string; size?: number; type?: string; file?: File; locale: Locale
  bytes?: number; total?: number; checksum?: boolean; outgoingReceipt?: boolean; compact?: boolean
}) {
  const c = COPY[locale]
  const moving = ['uploading', 'sending', 'receiving'].includes(phase)
  const reading = moving && bytes != null && total != null && total > 0 && Number.isFinite(bytes)
  const percent = reading ? Math.min(100, Math.max(0, Math.floor(bytes / total * 100))) : undefined
  const saved = phase === 'saved' || phase === 'savedHere'
  const waiting = phase === 'pending' || phase === 'pendingHere'
  const stopped = ['failed', 'unverified', 'unknown', 'expired', 'unavailable'].includes(phase)
  // Only a genuinely complete delivery/save may fill the track to 100%.
  // Decision and terminal-non-success states (waiting, rejected, unknown,
  // failed, expired, unavailable) keep an empty track: a full bar next to
  // "waiting/declined/unconfirmed" reads as a completed transfer (T19).
  const complete = saved || phase === 'delivered'
  const active = moving || phase === 'checking' || phase === 'preparing' || phase === 'saving'
  const filled = percent ?? (complete ? 100 : 0)
  const tone = saved ? 'saved' : phase === 'rejected' ? 'rejected' : stopped ? 'stopped' : waiting ? 'waiting' : 'neutral'
  const Mark = saved ? Check : phase === 'rejected' ? X : stopped ? CircleAlert : waiting ? Clock3 : null
  const note = phase === 'checking' ? c.checkSize : phase === 'delivered' ? c.legacyReceipt :
    phase === 'expired' ? c.lastDelivered + ' ' + c.verifyHelp : phase === 'unavailable' ? c.lastDelivered + ' ' + c.continueChecking :
    phase === 'unverified' || phase === 'unknown' ? c.verifyHelp : phase === 'failed' ? c.errSend : undefined
  const fileInfo = !compact && name && <div className="flow-file">
      <div className="flow-art">{file ? <FilePreview file={file} /> : <FileGlyph type={type} />}</div>
      <div><strong>{name}</strong>{size != null && size >= 0 && <small>{formatFileSize(size, locale)}</small>}</div>
    </div>
  if (outgoingReceipt && decisions[phase]) return <section className="transfer-flow received-at-peer" aria-label={c.steps}>
    {fileInfo}<DeliveryReceipt phase={phase} locale={locale} />
  </section>
  return <section className={'transfer-flow ' + tone + (compact ? ' compact' : '')} aria-label={c.steps}>
    {fileInfo}
    <div className="flow-reading">
      <strong className="phase-name" role={phase === 'failed' || phase === 'unverified' ? 'alert' : 'status'} aria-atomic="true">
        {Mark && <Mark size={18} strokeWidth={1.8} aria-hidden="true" />}{phaseLabel(phase, locale)}
      </strong>
      {percent != null && <span className="flow-number" aria-hidden="true">{percent}<small>%</small></span>}
    </div>
    <div className={'flow-track' + (active && percent == null ? ' indeterminate' : '')}
      role={active ? 'progressbar' : undefined} aria-hidden={active ? undefined : true}
      aria-label={active ? c.steps : undefined} aria-valuemin={active ? 0 : undefined} aria-valuemax={active ? 100 : undefined}
      aria-valuenow={percent} aria-valuetext={active && percent == null ? phaseLabel(phase, locale) : undefined}>
      <span className="flow-fill" style={{ width: filled + '%' }} />
    </div>
    {(reading || note || checksum) && <div className="flow-caption">
      {reading && <span>{formatFileSize(Math.max(0, Math.min(bytes, total)), locale)} / {formatFileSize(total, locale)}</span>}
      {note && <span>{note}</span>}
      {checksum && <span className="flow-check">{c.verified}</span>}
    </div>}
  </section>
}
