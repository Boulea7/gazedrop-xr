import { createRoot } from 'react-dom/client'
import { act, type ReactElement } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TransferProgress } from '../TransferProgress'
import type { TransferPhase } from '../transferState'

vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)

function renderProgress(phase: TransferPhase, extra: Record<string, unknown> = {}) {
  const node = document.createElement('div')
  document.body.append(node)
  const root = createRoot(node)
  const element = (
    <TransferProgress phase={phase} locale="zh-CN" name="photo.jpg" size={22_300_000}
      type="image/jpeg" checksum {...extra} />
  ) as ReactElement
  act(() => root.render(element))
  const section = node.querySelector<HTMLElement>('.transfer-flow')!
  const fill = node.querySelector<HTMLElement>('.flow-fill')!
  return {
    node, section, fill,
    close: () => act(() => root.unmount()),
  }
}

afterEach(() => { document.body.replaceChildren() })

describe('TransferProgress status semantics (T19)', () => {
  it.each([
    ['pending', 'waiting'],
    ['pendingHere', 'waiting'],
    ['rejected', 'rejected'],
    ['unknown', 'stopped'],
    ['failed', 'stopped'],
    ['unverified', 'stopped'],
    ['expired', 'stopped'],
    ['unavailable', 'stopped'],
  ] as [TransferPhase, string][])(
    'does not paint a full 100% track for %s (tone %s)',
    (phase, tone) => {
      const page = renderProgress(phase)
      try {
        expect(page.section.classList.contains(tone)).toBe(true)
        expect(page.fill.style.width).toBe('0%')
        expect(page.node.querySelector('[aria-valuenow="100"]')).toBeNull()
        // The state is carried by the icon + label, not by a full bar.
        expect(page.node.querySelector('.phase-name')?.textContent?.length).toBeGreaterThan(0)
        expect(page.node.querySelector('.phase-name svg')).not.toBeNull()
      } finally {
        page.close()
      }
    },
  )

  it('gives the waiting state its own color tone and clock mark', () => {
    const page = renderProgress('pending')
    try {
      expect(page.section.classList.contains('waiting')).toBe(true)
      expect(page.node.querySelector('.phase-name')?.textContent).toContain('等待对方保存')
      // Lucide clock icon carries the waiting affordance.
      expect(page.node.querySelector('.phase-name svg.lucide-clock-3, .phase-name svg')).not.toBeNull()
    } finally {
      page.close()
    }
  })

  it('still fills the track for real byte progress and verified success', () => {
    const uploading = renderProgress('uploading', { bytes: 7_400_000, total: 22_300_000, checksum: false })
    try {
      expect(uploading.fill.style.width).toBe(`${Math.floor((7_400_000 / 22_300_000) * 100)}%`)
      expect(uploading.node.querySelector('[role=progressbar]')?.getAttribute('aria-valuenow')).toBe('33')
    } finally {
      uploading.close()
    }
    const saved = renderProgress('saved')
    try {
      expect(saved.section.classList.contains('saved')).toBe(true)
      expect(saved.fill.style.width).toBe('100%')
    } finally {
      saved.close()
    }
  })

  it('keeps the indeterminate shimmer for preparing/checking without a fake percent', () => {
    for (const phase of ['preparing', 'checking'] as TransferPhase[]) {
      const page = renderProgress(phase, { checksum: false })
      try {
        const track = page.node.querySelector('.flow-track')!
        expect(track.classList.contains('indeterminate')).toBe(true)
        expect(page.fill.style.width).toBe('0%')
        expect(track.getAttribute('aria-valuenow')).toBeNull()
      } finally {
        page.close()
      }
    }
  })
})
