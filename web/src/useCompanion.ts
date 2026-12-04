import { useCallback, useEffect, useRef, useState } from 'react'
import type { GazeDropDaemonClient } from './api/client'
import type { GazeSession, IdentityCard, InboxItem, PeersSnapshot, TransferRecord, WsEnvelope } from './protocol/types'
import { isTextExcerpt } from './textExcerpt'
import { hasDeliveryReceipt, mergeTransfer, receiptAccessEnded, sameReceipt } from './transferState'
import { pairingText } from './PairingCode'

export function usableSession(session: GazeSession, now = Date.now()) {
  return Boolean(session.session_id && session.peer_id && pairingText(session)) &&
    session.status === 'locked' && (!session.expires_at || Date.parse(session.expires_at) > now)
}

export function nearbyPeers(snapshot: PeersSnapshot): IdentityCard[] {
  const peers = new Map<string, IdentityCard>()
  for (const peer of snapshot.peers ?? []) {
    if (peer.peer_id && peer.peer_id !== snapshot.self?.peer_id) peers.set(peer.peer_id, peer)
  }
  return [...peers.values()].sort((a, b) => a.display_name.localeCompare(b.display_name))
}

function insert<T>(items: T[] = [], item: T, key: keyof T) {
  return [item, ...items.filter((old) => old[key] !== item[key])]
}

const initialSnapshot: PeersSnapshot = { peers: [], sessions: [], inbox: [], transfers: [] }

function updateSnapshot(state: PeersSnapshot, event: WsEnvelope): PeersSnapshot {
  const { type, payload } = event
  if (!payload) return state
  if (type === 'snapshot') {
    const snap = payload as PeersSnapshot
    return { ...snap, peers: snap.peers ?? [], sessions: snap.sessions ?? [], inbox: snap.inbox ?? [],
      transfers: (snap.transfers ?? []).map((r) => mergeTransfer(state.transfers?.find((p) => p.transfer_id === r.transfer_id), r)) }
  }
  if (type.startsWith('transfer.')) {
    const item = payload as TransferRecord
    const previous = state.transfers?.find((p) => p.transfer_id === item.transfer_id)
    if (type === 'transfer.receipt' && (!previous || !sameReceipt(previous, item))) return state
    if (previous && (previous.peer_id !== item.peer_id || previous.session_id !== item.session_id ||
        previous.direction !== item.direction || (previous.sha256 && item.sha256 && previous.sha256 !== item.sha256))) return state
    return item.transfer_id ? { ...state, transfers: insert(state.transfers, mergeTransfer(previous, item, type === 'transfer.receipt'), 'transfer_id') } : state
  }
  if (type === 'inbox.expired') {
    const { id, transfer_id } = payload as { id?: string; transfer_id?: string }
    if (!id) return state
    if (transfer_id === undefined) {
      const match = state.inbox?.find((item) => item.id === id && isTextExcerpt(item) && item.capsule_id)
      return match ? { ...state, inbox: state.inbox?.filter((item) => item !== match) } : state
    }
    if (!transfer_id) return state
    const match = state.inbox?.find((item) => item.id === id && item.transfer?.transfer_id === transfer_id &&
      item.transfer.direction === 'receive')
    if (!match) return state
    return { ...state, inbox: state.inbox?.filter((item) => item !== match),
      transfers: state.transfers?.filter((item) => item.direction !== 'receive' || item.transfer_id !== transfer_id) }
  }
  if (type.startsWith('inbox.')) {
    const item = payload as InboxItem
    return item.id ? { ...state, inbox: insert(state.inbox, item, 'id') } : state
  }
  if (type === 'peer.updated') return { ...state, peers: insert(state.peers, payload as IdentityCard, 'peer_id') }
  if (type === 'peer.lost') return { ...state, peers: state.peers.filter((peer) => peer.peer_id !== (payload as IdentityCard).peer_id) }
  if (type === 'gaze_lock.established') return { ...state, sessions: insert(state.sessions, payload as GazeSession, 'session_id') }
  if (type === 'gaze_lock.closed') return { ...state, sessions: state.sessions.filter((s) => s.session_id !== (payload as GazeSession).session_id) }
  return state
}

export function useCompanion(client: GazeDropDaemonClient) {
  const [snapshot, setSnapshot] = useState(initialSnapshot)
  const [status, setStatus] = useState<'online' | 'offline' | 'connecting'>('connecting')
  const [refreshing, setRefreshing] = useState(false)
  const epoch = useRef(0)
  const eventCount = useRef(0)
  const streaming = useRef(false)
  const acceptEvent = useCallback((event: WsEnvelope) => {
    eventCount.current++
    setSnapshot((current) => updateSnapshot(current, event))
  }, [])

  const refresh = useCallback(async () => {
    const id = ++epoch.current
    const start = eventCount.current
    setRefreshing(true)
    try {
      const [devices, inbox, transfers] = await Promise.all([client.getPeers(), client.getInbox(), client.getTransfers()])
      if (id !== epoch.current) return
      // A newer socket update takes precedence over a snapshot already in flight.
      if (start === eventCount.current) {
        setSnapshot((current) => updateSnapshot(current, { type: 'snapshot', payload: {
          ...devices, peers: devices.peers ?? [], sessions: devices.sessions ?? [],
          inbox: inbox.items ?? inbox.inbox ?? [], transfers: transfers.transfers ?? [],
        } }))
      }
      setStatus('online')
    } catch {
      if (id === epoch.current && !streaming.current) setStatus('offline')
    } finally {
      if (id === epoch.current) setRefreshing(false)
    }
  }, [client])

  useEffect(() => {
    let active = true
    let socket: WebSocket | undefined
    let retry: number
    const connect = () => {
      const handlers = {
        onOpen: () => {
          if (!active) return
          streaming.current = true
          setStatus('online')
        },
        onEvent: (event: WsEnvelope) => { if (active) acceptEvent(event) },
        onClose: () => {
          if (!active) return
          streaming.current = false
          void refresh()
          retry = window.setTimeout(connect, 4000)
        },
      }
      try {
        socket = client.connectWs(handlers)
      } catch {
        setStatus('offline')
      }
    }
    void refresh()
    connect()
    return () => {
      active = false
      streaming.current = false
      epoch.current++
      window.clearTimeout(retry)
      socket?.close()
    }
  }, [acceptEvent, client, refresh])

  // The recipient decides after the upload finishes; the local daemon tracks that receipt by ID.
  const pendingIds = JSON.stringify((snapshot.transfers ?? [])
    .filter((item) => item.status === 'pending_approval' && hasDeliveryReceipt(item) && !receiptAccessEnded(item.receipt_check))
    .map((item) => item.transfer_id).sort())
  useEffect(() => {
    const ids = JSON.parse(pendingIds) as string[]
    if (!ids.length || status !== 'online') return
    let active = true
    let next: number
    let index = 0
    const check = async () => {
      const id = ids[index++ % ids.length]
      try {
        const result = await client.getTransfer(id)
        if (active && result.transfer_id === id && result.direction === 'send') {
          acceptEvent({ type: 'transfer.receipt', payload: result })
        }
      } catch {
        // A missing peer can still decide when it reconnects.
      } finally {
        if (active) next = window.setTimeout(check, 3000)
      }
    }
    next = window.setTimeout(check, 1200)
    return () => { active = false; window.clearTimeout(next) }
  }, [acceptEvent, client, pendingIds, status])

  return { snapshot, status, refreshing, refresh, acceptEvent }
}
