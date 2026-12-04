import { FileGlyph } from './FileDrop'
import { ExcerptPreview } from './InboxRequest'
import { PairingCode, pairingText } from './PairingCode'
import { COPY, type Locale } from './i18n'
import type { InboxItem } from './protocol/types'

// C-T43 / D follow-up seam: render a consent-gated Context Bundle v2 inbox
// item from the manifest already carried on the InboxItem JSON. The daemon
// keeps message bodies inside the staged bundle directory; the card shows the
// frozen manifest metadata (source workspace, selection counts, redaction
// report, open files, summary and intent) and reuses the same pairing-code
// and approve/reject decision boundary as files and text excerpts.
export function bundleTitle(item: InboxItem, locale: Locale): string {
  const c = COPY[locale]
  const source = item.bundle?.source
  const repoRef = [source?.repo_name, source?.branch].filter((part): part is string => Boolean(part)).join(' @ ')
  return source?.session_title?.trim() || repoRef || c.bundleTitleFallback
}

export function BundleRequest({ item, locale, busy, saving, onDecide }: {
  item: InboxItem
  locale: Locale
  busy: boolean
  saving: boolean
  onDecide: (item: InboxItem, save: boolean) => void
}) {
  const c = COPY[locale]
  const bundle = item.bundle
  const decline = <button type="button" className="secondary" disabled={busy} onClick={() => onDecide(item, false)}>{c.reject}</button>

  if (!bundle) {
    // Defensive fallback for a malformed/partial item: still allow the
    // locale-neutral decline path instead of rendering a blank card.
    return <li className="row"><div className="row-copy"><p>{c.bundleTitleFallback}</p></div>{decline}</li>
  }

  const paired = Boolean(item.session_id && pairingText(item))
  const redaction = bundle.redaction
  const files = (bundle.selection.open_files ?? []).slice(0, 12)
  const meta = [
    bundle.source.runtime,
    bundle.source.repo_name ? `${c.bundleRepo} ${bundle.source.repo_name}` : '',
    bundle.source.branch ? `${c.bundleBranch} ${bundle.source.branch}` : '',
    `${c.bundleMessages} ${bundle.selection.message_count}`,
  ].filter(Boolean).join(' · ')
  const redactionClean = redaction.secret_hits === 0 && redaction.pii_hits === 0

  return <li className="incoming bundle-incoming">
    <div className="row">
      <FileGlyph type="application/gzip" />
      <div className="row-copy">
        <strong>{bundleTitle(item, locale)}</strong>
        <p>{c.from} {item.sender?.display_name || item.sender?.peer_id || c.none} · {meta}</p>
      </div>
      <span className="bundle-kind-tag">{c.bundleKind}</span>
    </div>

    <div className="bundle-chips" aria-label={c.bundleRedaction}>
      {bundle.source.dirty && <span className="bundle-chip bundle-chip-waiting">{c.bundleDirty}</span>}
      <span className="bundle-chip">{c.bundleMessages} · {bundle.selection.message_count}</span>
      <span className={'bundle-chip' + (redaction.secret_hits > 0 ? ' bundle-chip-hit' : '')}>
        {c.bundleSecretHits} · {redaction.secret_hits}
      </span>
      <span className={'bundle-chip' + (redaction.pii_hits > 0 ? ' bundle-chip-hit' : '')}>
        {c.bundlePiiHits} · {redaction.pii_hits}
      </span>
      {redaction.receiver_appended && <span className="bundle-chip bundle-chip-ok">{c.bundleReceiverScrub}</span>}
    </div>

    {bundle.summary && (
      <section className="bundle-section">
        <h3>{c.bundleSummary}</h3>
        <ExcerptPreview text={bundle.summary} locale={locale} label={c.bundleSummary} />
      </section>
    )}
    {bundle.prompt_intent && (
      <section className="bundle-section">
        <h3>{c.bundleIntent}</h3>
        <ExcerptPreview text={bundle.prompt_intent} locale={locale} label={c.bundleIntent} />
      </section>
    )}
    {files.length > 0 && (
      <section className="bundle-section">
        <h3>{c.bundleFiles} ({files.length})</h3>
        <ul className="bundle-files">
          {files.map((file) => (
            <li key={file.path}>
              <code>{file.path}</code>
              {file.kind && <span className="bundle-file-kind">{file.kind}</span>}
            </li>
          ))}
        </ul>
      </section>
    )}
    <p className="bundle-redaction-note">
      {c.bundleRedaction}: {redaction.rules_version || 'gazedrop-redact-2'}
      {redactionClean ? ` · ${c.bundleRedactionClean}` : ''}
    </p>

    {paired
      ? <div className="matched"><span>{c.code}</span><strong><PairingCode value={item} locale={locale} /></strong></div>
      : <p className="notice">{c.noCode}</p>}
    <div className="actions">
      <button type="button" className="primary" disabled={busy || !paired} onClick={() => onDecide(item, true)}>
        {saving ? c.saving : c.saveBundle}
      </button>
      {decline}
    </div>
  </li>
}
