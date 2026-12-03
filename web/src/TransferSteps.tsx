import { Check, Clock, X } from 'lucide-react'
import { COPY, type Locale } from './i18n'

export function TransferSteps({ locale, complete, failed, waiting }: {
  locale: Locale; complete: number; failed: boolean; waiting: boolean
}) {
  const c = COPY[locale]
  const labels = [c.stepPair, c.stepFile, c.stepDeliver, c.stepReceive]
  return <ol className="transfer-steps" aria-label={c.steps}>
    {labels.map((label, index) => {
      const done = index < complete
      const current = index === complete
      const state = done ? 'done' : current ? (failed ? 'failed' : 'current') : 'upcoming'
      return <li key={index} className={state} aria-current={current ? 'step' : undefined}>
        <span aria-hidden="true" className="step-marker">
          {done ? <Check size={14} /> : current && failed ? <X size={14} /> : current && waiting ? <Clock size={13} /> : index + 1}
        </span>
        <span>{label}<span className="sr-only">{done && ' · ' + c.stepDone}{current && failed && ' · ' + c.stepStopped}</span></span>
      </li>
    })}
  </ol>
}
