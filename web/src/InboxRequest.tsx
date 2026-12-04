import { useId, useLayoutEffect, useRef, useState } from 'react'
import { FileGlyph } from './FileDrop'
import { formatFileSize } from './format'
import { COPY, type Locale } from './i18n'
import { PairingCode, pairingText } from './PairingCode'
import type { InboxItem } from './protocol/types'
import { TransferProgress } from './TransferProgress'
import { excerptText, isTextExcerpt } from './textExcerpt'
import { verified } from './transferState'

export function ExcerptPreview({ text, locale, label }: { text: string; locale: Locale; label?: string }) {
  const c = COPY[locale]
  const id = useId()
  const body = useRef<HTMLDivElement>(null)
  const [expanded, setExpanded] = useState(false)
  const [overflows, setOverflows] = useState(false)
  useLayoutEffect(() => {
    const element = body.current
    if (!element || expanded) return
    const measure = () => setOverflows(element.scrollHeight > element.clientHeight + 1)
    measure()
    if (typeof ResizeObserver !== 'function') return
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    return () => observer.disconnect()
  }, [text, expanded])

  return <>
    <div className={'excerpt-body' + (expanded ? ' expanded' : '')} ref={body} id={id}
      role="region" aria-label={label ?? c.excerptBody} tabIndex={overflows && !expanded ? 0 : undefined} dir="auto">{text}</div>
    {(expanded || overflows) && <button className="quiet excerpt-toggle" type="button" aria-controls={id}
      aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>{expanded ? c.collapseExcerpt : c.expandExcerpt}</button>}
  </>
}

export function SavedExcerpt({ text, sender, locale }: {
  text: string; sender?: string; locale: Locale
}) {
  const c = COPY[locale]
  const [copy, setCopy] = useState<'ready' | 'copied' | 'manual'>('ready')
  async function copyText() {
    try {
      await navigator.clipboard.writeText(text)
      setCopy('copied')
    } catch { setCopy('manual') }
  }
  return <div className="saved-excerpt">
    <strong role="status">{c.excerptSaved}</strong>
    <p>{c.from} {sender || c.none}</p>
    {copy === 'manual' && <ExcerptPreview text={text} locale={locale} />}
    <button type="button" className="secondary" onClick={() => void copyText()} aria-live="polite">{copy === 'copied' ? c.copied : c.copyText}</button>
    {copy === 'manual' && <p role="status">{c.copyManually}</p>}
  </div>
}

export function InboxRequest({ item, locale, busy, saving, onDecide }: {
  item: InboxItem; locale: Locale; busy: boolean; saving: boolean; onDecide: (item: InboxItem, save: boolean) => void
}) {
  const c = COPY[locale]
  const decline = <button type="button" className="secondary" disabled={busy} onClick={() => onDecide(item, false)}>{c.reject}</button>
  if (item.reject_only) return <li className="row"><div className="row-copy"><p>{c.legacyRequest}</p></div>{decline}</li>

  const excerpt = isTextExcerpt(item)
  const text = excerpt ? excerptText(item) : undefined
  const transfer = excerpt ? undefined : item.transfer
  const paired = Boolean(item.session_id && pairingText(item))
  const title = excerpt ? c.excerpt : transfer?.filename || (item.kind === 'capsule' ? c.contextFile : c.file)
  const sender = item.sender?.display_name || (excerpt ? item.sender?.peer_id : undefined)
  return <li className="incoming">
    <div className="row"><FileGlyph type={excerpt ? 'text/plain' : transfer?.mime_type} /><div className="row-copy">
      <strong>{title}</strong><p>{c.from} {sender || c.none}{transfer && ' · ' + formatFileSize(transfer.total_bytes, locale)}</p>
    </div></div>
    {text !== undefined && <ExcerptPreview text={text} locale={locale} />}
    {excerpt && paired && text === undefined && <p className="notice">{c.invalidExcerpt}</p>}
    {transfer && <TransferProgress locale={locale} compact phase={saving ? 'saving' : 'pendingHere'} checksum={verified(transfer)} />}
    {paired ? <div className="matched"><span>{c.code}</span><strong><PairingCode value={item} locale={locale} /></strong></div> : <p className="notice">{c.noCode}</p>}
    <div className="actions"><button type="button" className="primary" disabled={busy || !paired || (excerpt && text === undefined)}
      onClick={() => onDecide(item, true)}>{saving ? c.saving : excerpt ? c.saveExcerpt : c.save}</button>{decline}</div>
  </li>
}
