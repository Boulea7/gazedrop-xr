import { describe, expect, it, vi } from 'vitest'
import { DEFAULT_DAEMON_URL, GazeDropDaemonClient } from '../api/client'
import { COPY } from '../i18n'

describe('GazeDrop WebSpatial client & i18n', () => {
  it('ships complete Simplified Chinese and English dictionaries', () => {
    expect(COPY['zh-CN'].consentSave).toContain('保存')
    expect(COPY['zh-CN'].consentDispatch).toContain('Agent')
    expect(COPY['zh-CN'].consentReject).toBe('拒绝')
    expect(COPY.en.consentSave).toContain('Save')
    expect(COPY.en.consentDispatch).toContain('Dispatch')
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
})
