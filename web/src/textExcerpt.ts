import { pairingShapes } from './PairingCode'
import type { InboxItem } from './protocol/types'

export function isTextExcerpt(item: InboxItem) {
  return !item.reject_only && item.kind === 'capsule' && item.purpose === 'text_excerpt'
}

export function excerptText(item: InboxItem) {
  if (!isTextExcerpt(item) || !item.session_id || !item.sender?.peer_id || !pairingShapes(item) ||
      !item.capsule_id || item.capsule?.id !== item.capsule_id) return undefined
  const text = item.capsule.summary
  return typeof text === 'string' && text.length > 0 ? text : undefined
}

export function matchesExcerptReceipt(original: InboxItem, decision: InboxItem) {
  return isTextExcerpt(decision) && decision.capsule_id === original.capsule_id &&
    decision.session_id === original.session_id && decision.sender?.peer_id === original.sender?.peer_id &&
    (!decision.capsule || (decision.capsule.id === original.capsule_id && decision.capsule.summary === original.capsule?.summary))
}
