import type { Locale } from './i18n'

type PairingFields = { sigil?: string; sigil_symbols?: string[]; sigil_names?: string[] }

// Wire names and glyphs follow handshake.SigilNames and SigilPalette.
const shapes = [
  ['◈', 'diamond', '菱形套菱形', 'diamond inside a diamond'],
  ['⬡', 'hex', '空心六边形', 'hollow hexagon'],
  ['△', 'triangle', '空心上三角', 'hollow upward triangle'],
  ['⌘', 'command', '指令键符号', 'Command symbol'],
  ['◇', 'hollow_diamond', '空心菱形', 'hollow diamond'],
  ['○', 'circle', '空心圆', 'hollow circle'],
  ['◎', 'target', '同心圆', 'concentric circles'],
  ['▲', 'up_tri', '实心上三角', 'solid upward triangle'],
  ['▽', 'down_tri', '空心下三角', 'hollow downward triangle'],
  ['◆', 'solid_diamond', '实心菱形', 'solid diamond'],
  ['●', 'dot', '实心圆', 'solid circle'],
  ['✦', 'star4', '实心四角星', 'solid four-pointed star'],
  ['✧', 'sparkle', '空心四角星', 'hollow four-pointed star'],
  ['★', 'star5', '实心五角星', 'solid five-pointed star'],
  ['❖', 'lozenge', '四瓣菱形', 'four-part diamond'],
  ['⟐', 'prism', '中心带点的菱形', 'diamond with a central dot'],
] as const
const byGlyph = new Map<string, typeof shapes[number]>(shapes.map((shape) => [shape[0], shape]))
const glyph = (s: string) => s.replace(/[\s\uFE0E\uFE0F]/gu, '')

function matchesIfPresent(declared: string[] | undefined, expected: string[], normalize = (s: string) => s) {
  if (declared == null) return true
  if (!Array.isArray(declared)) return false
  return declared.length === 0 || (declared.length === 4 &&
    declared.every((value, index) => typeof value === 'string' && normalize(value) === expected[index]))
}

export function pairingText({ sigil, sigil_symbols: symbols }: PairingFields) {
  if (typeof sigil === 'string' && sigil.trim()) return sigil
  return Array.isArray(symbols) && symbols.length === 4 && symbols.every((s) => typeof s === 'string' && byGlyph.has(glyph(s)))
    ? symbols.join(' ') : ''
}

export function pairingShapes(fields: PairingFields) {
  const symbols = Array.from(glyph(pairingText(fields)))
  const entries = symbols.map((s) => byGlyph.get(s)).filter((entry) => entry !== undefined)
  // A label must describe exactly what both people see, including any repeated symbols.
  if (symbols.length !== 4 || entries.length !== 4 || !matchesIfPresent(fields.sigil_symbols, symbols, glyph) ||
      !matchesIfPresent(fields.sigil_names, entries.map((entry) => entry[1]))) return undefined
  return entries
}

export function pairingDescription(fields: PairingFields, locale: Locale) {
  const entries = pairingShapes(fields)
  if (!entries) return locale === 'zh-CN' ? '配对码的符号名称无法核对，请对照两台设备上的符号。' :
    'Pairing code names unavailable. Compare the symbols on both devices.'
  return locale === 'zh-CN' ? '配对码，从左到右，' + entries.map((entry) => entry[2]).join('、') + '。' :
    'Pairing code, left to right, ' + entries.map((entry) => entry[3]).join(', ') + '.'
}

export function PairingCode({ value, locale }: { value: PairingFields; locale: Locale }) {
  const description = pairingDescription(value, locale)
  return <span role="img" aria-label={description} title={description} lang={locale} dir="ltr">{pairingText(value)}</span>
}
