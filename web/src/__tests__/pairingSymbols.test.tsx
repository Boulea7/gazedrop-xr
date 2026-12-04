import { createRoot } from 'react-dom/client'
import { act, type ReactElement } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PairingCode, pairingDescription, pairingText } from '../PairingCode'
import { PAIRING_SYMBOLS, PairingSymbol } from '../PairingSymbols'
import type { Locale } from '../i18n'

vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)

// Exact wire contract from daemon/internal/handshake/handshake.go
// SigilPalette / SigilNames; the Appendix A golden vector is "◆ ⌘ △ ⬡"
// (pinned by handshake security_test.go and docs/PROTOCOL.md).
const WIRE_GLYPHS = ['◈', '⬡', '△', '⌘', '◇', '○', '◎', '▲', '▽', '◆', '●', '✦', '✧', '★', '❖', '⟐']
const WIRE_IDS = ['diamond', 'hex', 'triangle', 'command', 'hollow_diamond', 'circle', 'target', 'up_tri',
  'down_tri', 'solid_diamond', 'dot', 'star4', 'sparkle', 'star5', 'lozenge', 'prism']

function render(element: ReactElement) {
  const node = document.createElement('div')
  document.body.append(node)
  const root = createRoot(node)
  act(() => root.render(element))
  return { node, close: () => act(() => root.unmount()) }
}

afterEach(() => { document.body.replaceChildren() })

describe('pairing symbol vector pool (T17)', () => {
  it('matches the Go SigilPalette/SigilNames one-to-one in order', () => {
    expect(PAIRING_SYMBOLS.map((s) => s.glyph)).toEqual(WIRE_GLYPHS)
    expect(PAIRING_SYMBOLS.map((s) => s.id)).toEqual(WIRE_IDS)
    expect(PAIRING_SYMBOLS).toHaveLength(16)
  })

  it('has unique ids, glyphs, spoken labels and per-symbol colors', () => {
    expect(new Set(PAIRING_SYMBOLS.map((s) => s.id)).size).toBe(16)
    expect(new Set(PAIRING_SYMBOLS.map((s) => s.glyph)).size).toBe(16)
    expect(new Set(PAIRING_SYMBOLS.map((s) => s.zh)).size).toBe(16)
    expect(new Set(PAIRING_SYMBOLS.map((s) => s.en)).size).toBe(16)
    expect(new Set(PAIRING_SYMBOLS.map((s) => s.color)).size).toBe(16)
  })

  it('renders every symbol as a distinct inline SVG tile with deterministic geometry', () => {
    const page = render(
      <div>{PAIRING_SYMBOLS.map((s) => <PairingSymbol key={s.id} id={s.id} />)}</div>,
    )
    try {
      const tiles = page.node.querySelectorAll('.pairing-tile')
      expect(tiles).toHaveLength(16)
      const geometries = new Set<string>()
      for (const tile of tiles) {
        expect(tile.getAttribute('data-symbol-id')).toBeTruthy()
        const svg = tile.querySelector('svg')
        expect(svg).not.toBeNull()
        expect(svg?.getAttribute('viewBox')).toBe('0 0 32 32')
        // No font glyph is used: each tile is made of vector shapes.
        expect(tile.textContent).toBe('')
        geometries.add(svg?.innerHTML ?? '')
      }
      expect(geometries.size).toBe(16)
      // Snapshot locks the vector markup for the whole pool.
      expect(page.node.innerHTML).toMatchSnapshot('all sixteen vector tiles')
    } finally {
      page.close()
    }
  })

  it.each([
    ['zh-CN', '配对码，从左到右，实心菱形、指令键符号、空心上三角、空心六边形。'],
    ['en', 'Pairing code, left to right, solid diamond, Command symbol, hollow upward triangle, hollow hexagon.'],
  ] as [Locale, string][])(
    'renders the Appendix A golden vector %s as four ordered tiles with the spoken description',
    (locale, expected) => {
    const value = { sigil: '◆ ⌘ △ ⬡', sigil_symbols: ['◆', '⌘', '△', '⬡'], sigil_names: ['solid_diamond', 'command', 'triangle', 'hex'] }
    expect(pairingDescription(value, locale)).toBe(expected)
    expect(pairingText(value)).toBe('◆ ⌘ △ ⬡')
    const page = render(<PairingCode value={value} locale={locale} />)
    try {
      const code = page.node.querySelector<HTMLElement>('[role=img]')!
      expect(code.getAttribute('aria-label')).toBe(expected)
      const ids = [...code.querySelectorAll('.pairing-tile')].map((t) => t.getAttribute('data-symbol-id'))
      expect(ids).toEqual(['solid_diamond', 'command', 'triangle', 'hex'])
      expect(code.querySelectorAll('svg')).toHaveLength(4)
      // The raw code stays available as text for tests and text-based fallbacks.
      expect(code.querySelector('.sr-only')?.textContent).toBe('◆ ⌘ △ ⬡')
      expect(code.textContent).toBe('◆ ⌘ △ ⬡')
      expect(page.node.innerHTML).toMatchSnapshot(`golden vector ${locale}`)
    } finally {
      page.close()
    }
  })

  it('keeps repeated symbols and falls back to glyph text when names conflict', () => {
    const repeated = { sigil: '◇ ✦ ◇ ⟐', sigil_symbols: ['◇', '✦', '◇', '⟐'],
      sigil_names: ['hollow_diamond', 'star4', 'hollow_diamond', 'prism'] }
    const page = render(<PairingCode value={repeated} locale="zh-CN" />)
    try {
      expect([...page.node.querySelectorAll('.pairing-tile')].map((t) => t.getAttribute('data-symbol-id')))
        .toEqual(['hollow_diamond', 'star4', 'hollow_diamond', 'prism'])
    } finally {
      page.close()
    }
    const conflicting = { sigil: '◇ ✦ ◇ ⟐', sigil_names: ['circle', 'star4', 'hollow_diamond', 'prism'] }
    const fallback = render(<PairingCode value={conflicting} locale="zh-CN" />)
    try {
      expect(fallback.node.querySelector('.pairing-tile')).toBeNull()
      expect(fallback.node.querySelector('.sigil-glyphs')?.textContent).toBe('◇ ✦ ◇ ⟐')
      expect(fallback.node.querySelector('[role=img]')?.getAttribute('aria-label')).toContain('名称无法核对')
    } finally {
      fallback.close()
    }
  })
})
