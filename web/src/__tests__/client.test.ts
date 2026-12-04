import { describe, expect, it, vi } from 'vitest'
import { DEFAULT_DAEMON_URL, GazeDropDaemonClient } from '../api/client'
import { COPY } from '../i18n'
import { isRasterHeader } from '../FileDrop'

describe('GazeDrop WebSpatial client & i18n', () => {
  it('ships matching dictionaries with receive and decline actions in both languages', () => {
    expect(Object.keys(COPY.en).sort()).toEqual(Object.keys(COPY['zh-CN']).sort())
    expect(COPY['zh-CN'].save).toContain('保存')
    expect(COPY['zh-CN'].reject).toBe('拒绝')
    expect(COPY.en.save.toLowerCase()).toContain('save')
    expect(COPY.en.reject).toBe('Decline')
  })

  it('rejects misleading picture types and never previews SVG or HTML', () => {
    const source = new TextEncoder().encode('<svg xmlns="http://www.w3.org/2000/svg">')
    expect(isRasterHeader('image/png', source)).toBe(false)
    expect(isRasterHeader('image/jpeg', source)).toBe(false)
    expect(isRasterHeader('image/svg+xml', source)).toBe(false)
    expect(isRasterHeader('text/html', source)).toBe(false)
    expect(isRasterHeader('image/jpeg', new Uint8Array([255, 216, 255]))).toBe(true)
  })

  it('derives exact ws://127.0.0.1:9499/ws endpoint and calls /api/v1/gaze/lock', async () => {
    const client = new GazeDropDaemonClient(DEFAULT_DAEMON_URL)
    expect(client.wsUrl()).toBe('ws://127.0.0.1:9499/ws')

    const mockFetch = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({
        session_id: 'gd-123',
        peer_id: 'mac-studio',
        peer_name: 'StudioMac',
        sigil: '◈ ⬡ △ ⌘',
        status: 'locked',
      }),
    })
    vi.stubGlobal('fetch', mockFetch)

    const session = await client.lockPeer('mac-studio')
    expect(session.sigil).toBe('◈ ⬡ △ ⌘')
    expect(mockFetch).toHaveBeenCalledWith(
      'http://127.0.0.1:9499/api/v1/gaze/lock',
      expect.objectContaining({ method: 'POST' }),
    )
    vi.unstubAllGlobals()
  })

  it('keeps browser HTTP and socket requests on the loopback page origin, including a nondefault port', async () => {
    const mockFetch = vi.fn().mockResolvedValue({ ok: true, json: async () => ({ peers: [] }) })
    vi.stubGlobal('fetch', mockFetch)
    vi.stubGlobal('location', new URL('https://[::1]:43127/?daemon=https://example.invalid#ignored'))
    try {
      const client = new GazeDropDaemonClient()
      expect(client.wsUrl()).toBe('wss://[::1]:43127/ws')
      await client.getPeers()
      expect(mockFetch).toHaveBeenCalledWith('https://[::1]:43127/api/v1/peers', expect.objectContaining({ redirect: 'error' }))
      expect(new GazeDropDaemonClient('http://127.0.0.1:43210').wsUrl()).toBe('ws://127.0.0.1:43210/ws')
    } finally { vi.unstubAllGlobals() }
  })

  it('makes no control requests from a nonlocal site or to an injected nonlocal address', async () => {
    const mockFetch = vi.fn()
    vi.stubGlobal('fetch', mockFetch)
    vi.stubGlobal('location', new URL('https://example.invalid/?daemon=http://localhost:9499'))
    try {
      for (const client of [new GazeDropDaemonClient(), new GazeDropDaemonClient('https://localhost.example.invalid')]) {
        expect(() => client.wsUrl()).toThrow('loopback')
        await expect(client.getPeers()).rejects.toThrow('loopback')
      }
      expect(mockFetch).not.toHaveBeenCalled()
    } finally { vi.unstubAllGlobals() }
  })

  it('sends a locale-neutral empty reject reason by default (C-T42)', async () => {
    const mockFetch = vi.fn().mockResolvedValue({
      ok: true,
      json: async () => ({ id: 'item-1', kind: 'file', status: 'rejected' }),
    })
    vi.stubGlobal('fetch', mockFetch)
    try {
      const client = new GazeDropDaemonClient(DEFAULT_DAEMON_URL)
      const updated = await client.rejectInbox('item-1')
      expect(updated.status).toBe('rejected')
      expect(mockFetch).toHaveBeenCalledWith(
        'http://127.0.0.1:9499/api/v1/inbox/item-1/reject',
        expect.objectContaining({ method: 'POST', body: JSON.stringify({ reason: '' }) }),
      )
      await client.rejectInbox('item-2', '在网页伴侣中拒绝')
      expect(mockFetch).toHaveBeenLastCalledWith(
        'http://127.0.0.1:9499/api/v1/inbox/item-2/reject',
        expect.objectContaining({ body: JSON.stringify({ reason: '在网页伴侣中拒绝' }) }),
      )
    } finally { vi.unstubAllGlobals() }
  })
})
