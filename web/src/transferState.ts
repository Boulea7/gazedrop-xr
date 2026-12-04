import type { TransferRecord } from './protocol/types'

export type TransferPhase = 'preparing' | 'uploading' | 'sending' | 'receiving' | 'checking' |
  'pending' | 'pendingHere' | 'unavailable' | 'expired' | 'accessEnded' | 'delivered' | 'saved' | 'savedHere' |
  'rejected' | 'failed' | 'unverified' | 'unknown' | 'saving'

export function verified(record: TransferRecord) {
  return record.sha256_verified === true && /^[a-f0-9]{64}$/i.test(record.sha256) &&
    Number.isSafeInteger(record.total_bytes) && record.total_bytes >= 0 && record.bytes_sent === record.total_bytes
}

export function hasDeliveryReceipt(record: TransferRecord) {
  return record.direction === 'send' && Boolean(record.transfer_id && record.peer_id && record.session_id) &&
    ['pending_approval', 'completed', 'approved', 'saved', 'rejected'].includes(record.status) && verified(record)
}

export function receiptAccessEnded(check: TransferRecord['receipt_check']) {
  return check === 'access_ended' || check === 'pairing_expired'
}

export function sameReceipt(a: TransferRecord, b: TransferRecord) {
  return Boolean(a.transfer_id && a.peer_id && a.session_id) && a.transfer_id === b.transfer_id &&
    a.direction === b.direction && a.peer_id === b.peer_id && a.session_id === b.session_id &&
    a.total_bytes === b.total_bytes && a.sha256 === b.sha256 && verified(a) && verified(b)
}

export function mergeTransfer(previous: TransferRecord | undefined, next: TransferRecord, decisionChecked = false) {
  if (!previous || !sameReceipt(previous, next)) return next
  if (previous.recipient_decision && !next.recipient_decision) return previous
  // A fresh snapshot or a late network error cannot reopen access to this same receipt.
  if (next.status === 'pending_approval' && !next.recipient_decision && receiptAccessEnded(previous.receipt_check)) return previous
  // A legacy receiver can attest to saving in a later decision after the verified pending receipt.
  if (decisionChecked && previous.direction === 'send' && previous.status === 'pending_approval' && !next.recipient_decision) {
    if (next.status === 'completed' || next.status === 'saved') return { ...next, recipient_decision: 'saved' as const }
    if (next.status === 'rejected') return { ...next, recipient_decision: 'rejected' as const }
  }
  if (!decisionChecked && next.status === 'pending_approval' && previous.receipt_check && !next.receipt_check) {
    return { ...next, receipt_check: previous.receipt_check }
  }
  return next
}

export function recordPhase(record: TransferRecord): TransferPhase {
  if (record.status === 'failed') return 'failed'
  if (record.status === 'in_progress' || record.status === 'staging') {
    if (record.total_bytes > 0 && record.bytes_sent >= record.total_bytes) return 'checking'
    return record.direction === 'receive' ? 'receiving' : 'sending'
  }
  if (record.status === 'rejected' && record.direction !== 'send') return 'rejected'
  if ((record.direction === 'send' && (!record.transfer_id || !record.peer_id || !record.session_id)) || !verified(record)) return 'unverified'
  if (record.status === 'rejected' || record.recipient_decision === 'rejected') return 'rejected'
  if (['completed', 'saved', 'approved'].includes(record.status)) {
    if (record.direction === 'receive') return 'savedHere'
    return record.recipient_decision === 'saved' ? 'saved' : 'delivered'
  }
  if (record.status === 'pending_approval') {
    if (record.direction === 'receive') return 'pendingHere'
    if (record.receipt_check === 'pairing_expired') return 'expired'
    if (record.receipt_check === 'access_ended') return 'accessEnded'
    return record.receipt_check === 'unavailable' ? 'unavailable' : 'pending'
  }
  return 'unknown'
}

export function visiblePhase(phase: TransferPhase, online: boolean): TransferPhase {
  return !online && phase === 'pending' ? 'unavailable' : phase
}
