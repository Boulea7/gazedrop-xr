// Deterministic vector tiles for the four-symbol pairing code (T17).
//
// The 16 ids/glyphs/order are the wire contract: they mirror
// daemon/internal/handshake/handshake.go SigilPalette and SigilNames
// (pinned by the Appendix A golden vector "◆ ⌘ △ ⬡" in Go tests and
// docs/PROTOCOL.md). Do not add, remove, reorder or rename entries here without
// a cross-layer contract change (Go palette + Android tiles + protocol vector).
//
// Every symbol is drawn as inline SVG (no system-font glyph fallback) so the
// Mac companion and the PICO headset render the same geometry at any size.
// The stable per-id color is a secondary channel (shape stays primary); the
// Android T16 PairingSymbolTiles should mirror these ids and colors.

export interface PairingSymbolDef {
  readonly id: string
  readonly glyph: string
  readonly zh: string
  readonly en: string
  readonly color: string
}

export const PAIRING_SYMBOLS: readonly PairingSymbolDef[] = [
  { id: 'diamond', glyph: '◈', zh: '菱形套菱形', en: 'diamond inside a diamond', color: '#2f6db3' },
  { id: 'hex', glyph: '⬡', zh: '空心六边形', en: 'hollow hexagon', color: '#0e8a86' },
  { id: 'triangle', glyph: '△', zh: '空心上三角', en: 'hollow upward triangle', color: '#9a6b14' },
  { id: 'command', glyph: '⌘', zh: '指令键符号', en: 'Command symbol', color: '#7350c2' },
  { id: 'hollow_diamond', glyph: '◇', zh: '空心菱形', en: 'hollow diamond', color: '#c2542e' },
  { id: 'circle', glyph: '○', zh: '空心圆', en: 'hollow circle', color: '#2e8b57' },
  { id: 'target', glyph: '◎', zh: '同心圆', en: 'concentric circles', color: '#c0392b' },
  { id: 'up_tri', glyph: '▲', zh: '实心上三角', en: 'solid upward triangle', color: '#1f6f8b' },
  { id: 'down_tri', glyph: '▽', zh: '空心下三角', en: 'hollow downward triangle', color: '#a05a2c' },
  { id: 'solid_diamond', glyph: '◆', zh: '实心菱形', en: 'solid diamond', color: '#33414f' },
  { id: 'dot', glyph: '●', zh: '实心圆', en: 'solid circle', color: '#d43f8d' },
  { id: 'star4', glyph: '✦', zh: '实心四角星', en: 'solid four-pointed star', color: '#d99a06' },
  { id: 'sparkle', glyph: '✧', zh: '空心四角星', en: 'hollow four-pointed star', color: '#4f7fe0' },
  { id: 'star5', glyph: '★', zh: '实心五角星', en: 'solid five-pointed star', color: '#d35400' },
  { id: 'lozenge', glyph: '❖', zh: '四瓣菱形', en: 'four-part diamond', color: '#12967c' },
  { id: 'prism', glyph: '⟐', zh: '中心带点的菱形', en: 'diamond with a central dot', color: '#6d4c41' },
]

const byGlyph = new Map(PAIRING_SYMBOLS.map((symbol) => [symbol.glyph, symbol]))
const byId = new Map(PAIRING_SYMBOLS.map((symbol) => [symbol.id, symbol]))

export function pairingSymbolByGlyph(glyph: string): PairingSymbolDef | undefined {
  return byGlyph.get(glyph)
}

export function pairingSymbolById(id: string): PairingSymbolDef | undefined {
  return byId.get(id)
}

const STROKE = 2.4
const JOINS = { strokeLinejoin: 'round' as const, strokeLinecap: 'round' as const }

function TileGeometry({ id, color }: { id: string; color: string }) {
  switch (id) {
    case 'diamond':
      return <>
        <polygon points="16,3 29,16 16,29 3,16" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
        <polygon points="16,10.5 21.5,16 16,21.5 10.5,16" fill={color} />
      </>
    case 'hex':
      return <polygon points="9.5,3.5 22.5,3.5 28.5,16 22.5,28.5 9.5,28.5 3.5,16" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
    case 'triangle':
      return <polygon points="16,4.5 27.5,27 4.5,27" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
    case 'command':
      // Lucide Command geometry (24 grid) scaled into the 32 grid.
      return <g transform="scale(1.3333)">
        <path d="M18 3a3 3 0 0 0-3 3v12a3 3 0 0 0 3 3 3 3 0 0 0 3-3 3 3 0 0 0-3-3H6a3 3 0 0 0-3 3 3 3 0 0 0 3 3 3 3 0 0 0 3-3V6a3 3 0 0 0-3-3 3 3 0 0 0-3 3 3 3 0 0 0 3 3h12"
          fill="none" stroke={color} strokeWidth={2} {...JOINS} />
      </g>
    case 'hollow_diamond':
      return <polygon points="16,4 28,16 16,28 4,16" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
    case 'circle':
      return <circle cx="16" cy="16" r="12.5" fill="none" stroke={color} strokeWidth={STROKE} />
    case 'target':
      return <>
        <circle cx="16" cy="16" r="12.5" fill="none" stroke={color} strokeWidth={STROKE} />
        <circle cx="16" cy="16" r="5.2" fill="none" stroke={color} strokeWidth={STROKE} />
      </>
    case 'up_tri':
      return <polygon points="16,5 27.5,26.5 4.5,26.5" fill={color} stroke={color} strokeWidth={STROKE} {...JOINS} />
    case 'down_tri':
      return <polygon points="16,27.5 4.5,5.5 27.5,5.5" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
    case 'solid_diamond':
      return <polygon points="16,4 28,16 16,28 4,16" fill={color} stroke={color} strokeWidth={STROKE} {...JOINS} />
    case 'dot':
      return <circle cx="16" cy="16" r="11" fill={color} />
    case 'star4':
      return <polygon points="16,3 18.4,13.6 29,16 18.4,18.4 16,29 13.6,18.4 3,16 13.6,13.6" fill={color} stroke={color} strokeWidth={1.4} {...JOINS} />
    case 'sparkle':
      return <polygon points="16,3 18.4,13.6 29,16 18.4,18.4 16,29 13.6,18.4 3,16 13.6,13.6" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
    case 'star5':
      return <polygon points="16,3 19.1,11.7 28.4,12 21,17.6 23.6,26.5 16,21.3 8.4,26.5 11,17.6 3.6,12 12.9,11.7" fill={color} stroke={color} strokeWidth={1.2} {...JOINS} />
    case 'lozenge':
      return <>
        <polygon points="16,4 28,16 16,28 4,16" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
        <line x1="10.2" y1="10.2" x2="21.8" y2="21.8" stroke={color} strokeWidth={STROKE} {...JOINS} />
        <line x1="21.8" y1="10.2" x2="10.2" y2="21.8" stroke={color} strokeWidth={STROKE} {...JOINS} />
      </>
    case 'prism':
      return <>
        <polygon points="16,4 28,16 16,28 4,16" fill="none" stroke={color} strokeWidth={STROKE} {...JOINS} />
        <circle cx="16" cy="16" r="2.7" fill={color} />
      </>
    default:
      return null
  }
}

export function PairingSymbol({ id, className }: { id: string; className?: string }) {
  const def = pairingSymbolById(id)
  if (!def) return null
  return (
    <span className={'pairing-tile' + (className ? ' ' + className : '')} data-symbol-id={id} aria-hidden="true">
      <svg viewBox="0 0 32 32" focusable="false" aria-hidden="true">
        <TileGeometry id={id} color={def.color} />
      </svg>
    </span>
  )
}
