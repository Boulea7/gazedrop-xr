import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App } from '../App'
import { GazeDropDaemonClient } from '../api/client'
import type { InboxItem } from '../protocol/types'

const bundleItem: InboxItem = {
  id: 'bundle-1',
  kind: 'context_bundle',
  status: 'pending_approval',
  session_id: 'gaze-session-1',
  sigil: '◆ ⌘ △ ⬡',
  sigil_symbols: ['◆', '⌘', '△', '⬡'],
  sigil_names: ['solid_diamond', 'command', 'triangle', 'hex'],
  sender: { peer_id: 'agent-mac', display_name: 'Codex on StudioMac', device_kind: 'mac' },
  received_at: '2026-12-04T12:00:00Z',
  bundle: {
    version: '2.0',
    bundle_id: 'agb-0123456789abcdef',
    id: 'cap-bundle-1',
    created_at: '2026-12-04T12:00:00Z',
    source: {
      runtime: 'claude-code',
      session_id: 'claude-uuid-1',
      session_title: 'Refactor receipt retention tests',
      repo_name: 'gazedrop-xr',
      branch: 'ux/consent-first-sharing',
      dirty: true,
      last_activity_at: '2026-12-04T11:59:00Z',
    },
    selection: {
      message_limit: 30,
      message_count: 24,
      include_diff: true,
      include_file_excerpts: true,
      open_files: [
        { path: 'daemon/internal/capsule/bundle_inbox.go', kind: 'modified' },
        { path: 'web/src/BundleRequest.tsx', kind: 'created' },
      ],
    },
    summary: 'The session covered Bundle v2 inbox rendering and redaction regressions.',
    prompt_intent: 'Continue wiring the Web bundle card and run the full gate.',
    target_agent: 'claude-code',
    redaction: { secret_hits: 2, pii_hits: 1, filtered_files: 3, rules_version: 'gazedrop-redact-2', receiver_appended: true },
    capabilities: ['context_bundle_v2'],
  },
}

async function view(items: InboxItem[] = [bundleItem]) {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  vi.stubGlobal('localStorage', { getItem: () => null, setItem() {} })
  const client = new GazeDropDaemonClient()
  vi.spyOn(client, 'getPeers').mockResolvedValue({
    self: { peer_id: 'here', display_name: 'Test Mac', device_kind: 'mac', avatar_color: '' },
    peers: [], sessions: [],
  })
  vi.spyOn(client, 'getInbox').mockResolvedValue({ items })
  vi.spyOn(client, 'getTransfers').mockResolvedValue({ transfers: [] })
  vi.spyOn(client, 'connectWs').mockReturnValue({ close() {} } as WebSocket)
  vi.spyOn(client, 'approveInbox').mockImplementation(async (id) => ({ id, kind: 'context_bundle', status: 'saved' }))
  vi.spyOn(client, 'rejectInbox').mockImplementation(async (id) => ({ id, kind: 'context_bundle', status: 'rejected' }))
  const node = document.createElement('div')
  document.body.append(node)
  const root = createRoot(node)
  await act(async () => root.render(<App client={client} />))
  const clickButton = (predicate: (button: HTMLButtonElement) => boolean) => act(async () => {
    const button = [...node.querySelectorAll('button')].find(predicate)
    expect(button, 'button should exist').toBeDefined()
    button!.click()
  })
  const openInbox = () => clickButton((b) => b.closest('nav.tabs') != null && b.textContent?.includes('收件箱') === true)
  return {
    node, client,
    close: () => act(() => root.unmount()),
    clickButton,
    openInbox,
  }
}

afterEach(() => { document.body.replaceChildren(); sessionStorage.clear(); vi.restoreAllMocks(); vi.unstubAllGlobals() })

describe('C-T43 Context Bundle v2 inbox card', () => {
  it('renders the frozen manifest summary, redaction chips, files and pairing tiles', async () => {
    const page = await view()
    try {
      await page.openInbox()
      const card = page.node.querySelector('.bundle-incoming')
      expect(card).not.toBeNull()
      const text = card!.textContent ?? ''
      expect(text).toContain('Refactor receipt retention tests')
      expect(text).toContain('gazedrop-xr')
      expect(text).toContain('ux/consent-first-sharing')
      expect(text).toContain('claude-code')
      expect(text).toContain('24')
      expect(text).toContain('daemon/internal/capsule/bundle_inbox.go')
      expect(text).toContain('web/src/BundleRequest.tsx')
      expect(text).toContain('gazedrop-redact-2')
      expect(text).toContain('接收端已二次脱敏')
      expect(text).toContain('The session covered Bundle v2 inbox rendering')
      expect(page.node.querySelectorAll('.bundle-files li')).toHaveLength(2)
      // The golden four-code sequence renders as vector tiles with the zh spoken names.
      const pairing = page.node.querySelector('.matched [role=img]')
      expect(pairing).not.toBeNull()
      expect(pairing?.getAttribute('aria-label')).toContain('实心菱形')
      expect(page.node.querySelectorAll('.matched .pairing-tile')).toHaveLength(4)
      // Save uses the existing approve/save boundary; decline uses reject.
      await page.clickButton((b) => b.textContent === '保存 Bundle')
      expect(page.client.approveInbox).toHaveBeenCalledWith('bundle-1', 'save')
      await page.clickButton((b) => b.textContent === '拒绝')
      expect(page.client.rejectInbox).toHaveBeenCalledWith('bundle-1')
    } finally { await page.close() }
  })

  it('localizes the bundle card and confirmation in English', async () => {
    const page = await view()
    try {
      await page.clickButton((b) => b.textContent === 'English')
      await page.clickButton((b) => b.closest('nav.tabs') != null && b.textContent?.includes('Inbox') === true)
      const card = page.node.querySelector('.bundle-incoming')
      expect(card).not.toBeNull()
      expect(card!.textContent).toContain('Agent context bundle')
      expect(card!.textContent).toContain('Session messages')
      expect(card!.textContent).toContain('Secret hits')
      expect(card!.textContent).toContain('PII hits')
      expect(card!.textContent).toContain('Receiver second-pass redaction applied')
      expect(page.node.querySelector('.matched [role=img]')?.getAttribute('aria-label')).toContain('solid diamond')
      await page.clickButton((b) => b.textContent === 'Save bundle')
      expect(page.client.approveInbox).toHaveBeenCalledWith('bundle-1', 'save')
      // The result notice replaces the generic transfer progress banner.
      expect(page.node.querySelector('.notice[role=status]')?.textContent).toContain('saved to the local bundles store')
    } finally { await page.close() }
  })

  it('falls back to a decline-only row when the manifest payload is missing', async () => {
    const broken: InboxItem = { ...bundleItem, bundle: undefined }
    const page = await view([broken])
    try {
      await page.openInbox()
      expect(page.node.querySelector('.bundle-incoming')).toBeNull()
      expect(page.node.textContent).toContain('Agent 上下文 Bundle')
      await page.clickButton((b) => b.textContent === '拒绝')
      expect(page.client.rejectInbox).toHaveBeenCalledWith('bundle-1')
    } finally { await page.close() }
  })
})
