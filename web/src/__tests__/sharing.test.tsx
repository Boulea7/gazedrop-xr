import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from '../App'
import { GazeDropDaemonClient } from '../api/client'
import type { GazeSession, IdentityCard, InboxItem, TransferRecord } from '../protocol/types'

const self: IdentityCard = { peer_id: 'here', display_name: 'Test Mac', device_kind: 'mac', avatar_color: '' }
const peer: IdentityCard = { peer_id: 'near', display_name: 'Test PICO', device_kind: 'pico-space-pro', avatar_color: '' }
const session: GazeSession = {
  session_id: 'test-session', peer_id: peer.peer_id, peer_name: peer.display_name,
  sigil: '◇ △ ○ □', status: 'locked', target_url: 'http://127.0.0.1:45678',
}
const receipt: TransferRecord = {
  transfer_id: 'sent', direction: 'send', kind: 'file', session_id: session.session_id,
  filename: 'hello.txt', peer_id: peer.peer_id, peer_name: peer.display_name,
  bytes_sent: 5, total_bytes: 5, percent: 100, speed_bps: 0, sha256: 'a'.repeat(64), sha256_verified: true,
  status: 'pending_approval',
}

async function view(items: InboxItem[] = []) {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('localStorage', { getItem: () => null, setItem() {} })
  const client = new GazeDropDaemonClient()
  vi.spyOn(client, 'getPeers').mockResolvedValue({ self, peers: [peer, self, peer], sessions: [] })
  vi.spyOn(client, 'getInbox').mockResolvedValue({ items })
  vi.spyOn(client, 'getTransfers').mockResolvedValue({ transfers: [] })
  vi.spyOn(client, 'connectWs').mockReturnValue({ close() {} } as WebSocket)
  vi.spyOn(client, 'lockPeer').mockResolvedValue(session)
  vi.spyOn(client, 'beamFile').mockResolvedValue(receipt)
  vi.spyOn(client, 'approveInbox').mockImplementation(async (id) => ({ id, kind: 'file', status: 'saved' }))
  vi.spyOn(client, 'rejectInbox').mockImplementation(async (id) => ({ id, kind: 'file', status: 'rejected' }))
  const node = document.createElement('div')
  document.body.append(node)
  const root = createRoot(node)
  await act(async () => root.render(<App client={client} />))
  return {
    node, client, close: () => act(() => root.unmount()),
    click: (label: string) => act(async () => {
      const button = [...node.querySelectorAll('button')].find((el) => el.textContent === label)
      expect(button, label).toBeDefined()
      button!.click()
    }),
  }
}

afterEach(() => { document.body.replaceChildren(); vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('file sharing', () => {
  it('requires an explicit code check before choosing a file, and requires receipt consent', async () => {
    const page = await view()
    try {
      expect(page.node.querySelectorAll('.list li')).toHaveLength(1)
      expect(page.client.lockPeer).not.toHaveBeenCalled()
      await page.click('配对')
      expect(page.node.textContent).toContain(session.sigil)
      expect(page.node.querySelector('input[type=file]')).toBeNull()
      await page.click('配对码一致')
      const input = page.node.querySelector<HTMLInputElement>('input[type=file]')!
      const file = new File(['hello'], 'hello.txt')
      Object.defineProperty(input, 'files', { value: [file] })
      await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })) })
      await page.click('发送文件')
      expect(page.client.beamFile).toHaveBeenCalledWith({ file, peer_id: peer.peer_id, session_id: session.session_id, require_consent: true })
      expect(page.node.textContent).toContain('等待对方确认')
      expect(page.node.textContent).toContain('SHA-256 已核对')
      expect(page.node.querySelector('input[type=file]')).toBeNull()
      await page.click('再发一个文件')
      expect(page.node.querySelector('input[type=file]')).not.toBeNull()
    } finally { await page.close() }
  })

  it.each([
    ['completed', true, true],
    ['completed', false, false],
    ['rejected', true, false],
  ] as const)('handles an immediate %s receipt with checksum verification %s', async (status, checksum, accepted) => {
    const page = await view()
    try {
      vi.mocked(page.client.beamFile).mockResolvedValue({ ...receipt, status, sha256_verified: checksum })
      await page.click('配对')
      await page.click('配对码一致')
      const input = page.node.querySelector<HTMLInputElement>('input[type=file]')!
      Object.defineProperty(input, 'files', { value: [new File(['hello'], receipt.filename)] })
      await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })) })
      await page.click('发送文件')
      expect(page.client.beamFile).toHaveBeenCalledWith(expect.objectContaining({ require_consent: true }))
      if (accepted) {
        expect(page.node.querySelector('[role=alert]')).toBeNull()
        expect(page.node.querySelector('.delivery')?.textContent).toContain('对方已接收')
      } else {
        expect(page.node.querySelector('[role=alert]')?.textContent).toContain('回执与这次传输不符')
        expect(page.node.querySelector('.delivery')).toBeNull()
      }
    } finally { await page.close() }
  })

  it('does not report a verified delivery when the receiving app returns no checksum', async () => {
    const page = await view()
    try {
      vi.mocked(page.client.beamFile).mockResolvedValue({ ...receipt, sha256: '', sha256_verified: false })
      await page.click('配对')
      await page.click('配对码一致')
      const input = page.node.querySelector<HTMLInputElement>('input[type=file]')!
      Object.defineProperty(input, 'files', { value: [new File(['hello'], 'hello.txt')] })
      await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })) })
      await page.click('发送文件')
      expect(page.node.querySelector('[role=alert]')?.textContent).toContain('回执与这次传输不符')
      expect(page.node.textContent).not.toContain('SHA-256 已核对')
    } finally { await page.close() }
  })

  it('keeps the upload and its eventual receipt visible when pairing expires in flight', async () => {
    vi.useFakeTimers()
    const page = await view()
    try {
      vi.mocked(page.client.lockPeer).mockResolvedValue({ ...session, expires_at: new Date(Date.now() + 1000).toISOString() })
      let finishUpload!: (value: TransferRecord) => void
      vi.mocked(page.client.beamFile).mockImplementation(() => new Promise((resolve) => { finishUpload = resolve }))
      vi.spyOn(page.client, 'getTransfer').mockResolvedValue({ ...receipt, status: 'completed' })
      await page.click('配对')
      await page.click('配对码一致')
      const input = page.node.querySelector<HTMLInputElement>('input[type=file]')!
      Object.defineProperty(input, 'files', { value: [new File(['hello'], 'hello.txt')] })
      await act(async () => { input.dispatchEvent(new Event('change', { bubbles: true })) })
      await page.click('发送文件')
      await act(async () => { await vi.advanceTimersByTimeAsync(1001) })
      expect(page.node.textContent).toContain('正在发送')
      expect(page.node.querySelector('[role=alert]')).toBeNull()
      await act(async () => { finishUpload(receipt) })
      expect(page.node.textContent).toContain('等待对方确认')
      await act(async () => { await vi.advanceTimersByTimeAsync(1200) })
      expect(page.node.querySelector('.delivery')?.textContent).toContain('对方已接收')
      await page.click('再发一个文件')
      expect(page.node.textContent).toContain('请重新核对设备')
      expect(page.node.querySelector('input[type=file]')).toBeNull()
      expect(page.client.beamFile).toHaveBeenCalledTimes(1)
    } finally {
      await page.close()
      vi.useRealTimers()
    }
  })

  it('refuses to send to a different device after pairing', async () => {
    const page = await view()
    try {
      vi.mocked(page.client.lockPeer).mockResolvedValue({ ...session, peer_id: 'different' })
      await page.click('配对')
      expect(page.node.querySelector('[role=alert]')?.textContent).toContain('配对已失效')
      expect(page.node.querySelector('input[type=file]')).toBeNull()
    } finally { await page.close() }
  })

  it('waits for a local decision and only allows saving an item with a pairing code', async () => {
    const item = { id: 'request', kind: 'file' as const, status: 'pending_approval' as const, session_id: 'local', sigil: '△ ◇ ○ □' }
    const page = await view([item, { ...item, id: 'unsigned', sigil: '' }])
    try {
      await page.click('收件箱2')
      expect(page.client.approveInbox).not.toHaveBeenCalled()
      const save = [...page.node.querySelectorAll('button')].filter((el) => el.textContent === '确认保存')
      expect(save[1].disabled).toBe(true)
      await act(async () => { save[0].click() })
      expect(page.client.approveInbox).toHaveBeenCalledWith('request', 'save')
      expect(page.client.rejectInbox).not.toHaveBeenCalled()
    } finally { await page.close() }
  })

  it('offers only an explicit decline for a legacy item without displaying its metadata', async () => {
    const page = await view([{
      id: 'legacy-request', kind: 'file', status: 'pending_approval', reject_only: true,
      session_id: session.session_id, sigil: session.sigil, transfer: receipt,
      sender: { peer_id: 'old-peer', display_name: 'Synthetic legacy sender', device_kind: 'mac' },
    }])
    try {
      await page.click('收件箱1')
      expect(page.node.textContent).toContain('旧版请求，需对方重新配对')
      for (const hidden of ['Synthetic legacy sender', receipt.filename, session.sigil, '确认保存']) {
        expect(page.node.textContent).not.toContain(hidden)
      }
      expect(page.client.rejectInbox).not.toHaveBeenCalled()
      await page.click('拒绝')
      expect(page.client.rejectInbox).toHaveBeenCalledWith('legacy-request')
      expect(page.client.approveInbox).not.toHaveBeenCalled()
      expect(page.node.textContent).not.toContain(receipt.filename)
    } finally { await page.close() }
  })
})

describe('selected-file previews', () => {
  it('opens only a matching raster signature and revokes the URL when the selection changes', async () => {
    const previewUrl = 'blob:http://localhost/test-preview'
    const createUrl = vi.fn(() => previewUrl)
    const revokeUrl = vi.fn()
    class TestURL extends URL {
      static createObjectURL = createUrl
      static revokeObjectURL = revokeUrl
    }
    vi.stubGlobal('URL', TestURL)
    const page = await view()
    try {
      await page.click('配对')
      await page.click('配对码一致')
      const input = page.node.querySelector<HTMLInputElement>('input[type=file]')!
      const pick = (file: File) => act(async () => {
        Object.defineProperty(input, 'files', { value: [file], configurable: true })
        input.dispatchEvent(new Event('change', { bubbles: true }))
      })
      const png = new File([new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10])], 'picture.png', { type: 'image/png' })
      await pick(png)
      await act(async () => { await vi.waitFor(() => expect(createUrl).toHaveBeenCalledWith(png)) })
      expect(page.node.querySelector('.picked-photo')?.getAttribute('src')).toBe(previewUrl)
      const svg = new File(['<svg></svg>'], 'drawing.svg', { type: 'image/svg+xml' })
      await pick(svg)
      expect(revokeUrl).toHaveBeenCalledWith(previewUrl)
      expect(page.node.querySelector('.picked-photo')).toBeNull()
      expect(page.node.textContent).toContain('drawing.svg')
      expect(createUrl).toHaveBeenCalledTimes(1)
    } finally { await page.close() }
  })
})
