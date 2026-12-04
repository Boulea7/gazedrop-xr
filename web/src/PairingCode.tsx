import type { Locale } from './i18n'
import { PAIRING_SYMBOLS, PairingSymbol, pairingSymbolByGlyph, type PairingSymbolDef } from './PairingSymbols'

type PairingFields = { sigil?: string; sigil_symbols?: string[]; sigil_names?: string[] }

// Wire names and glyphs follow handshake.SigilNames and SigilPalette; the
// vector tile geometry/colors live in PairingSymbols (T17).
const glyph = (s: string) => s.replace(/[\s︎️]/gu, '')

function matchesIfPresent(declared: string[] | undefined, expected: string[], normalize = (s: string) => s) {
  if (declared == null) return true
  if (!Array.isArray(declared)) return false
  return declared.length === 0 || (declared.length === 4 &&
    declared.every((value, index) => typeof value === 'string' && normalize(value) === expected[index]))
}

export function pairingText({ sigil, sigil_symbols: symbols }: PairingFields) {
  if (typeof sigil === 'string' && sigil.trim()) return sigil
  return Array.isArray(symbols) && symbols.length === 4 && symbols.every((s) => typeof s === 'string' && pairingSymbolByGlyph(glyph(s)))
    ? symbols.join(' ') : ''
}

export function pairingShapes(fields: PairingFields): PairingSymbolDef[] | undefined {
  const symbols = Array.from(glyph(pairingText(fields)))
  const entries = symbols.map((s) => pairingSymbolByGlyph(s)).filter((entry): entry is PairingSymbolDef => entry !== undefined)
  // A label must describe exactly what both people see, including any repeated symbols.
  if (symbols.length !== 4 || entries.length !== 4 || !matchesIfPresent(fields.sigil_symbols, symbols, glyph) ||
      !matchesIfPresent(fields.sigil_names, entries.map((entry) => entry.id))) return undefined
  return entries
}

export function pairingDescription(fields: PairingFields, locale: Locale) {
  const entries = pairingShapes(fields)
  if (!entries) return locale === 'zh-CN' ? '配对码的符号名称无法核对，请对照两台设备上的符号。' :
    'Pairing code names unavailable. Compare the symbols on both devices.'
  return locale === 'zh-CN' ? '配对码，从左到右，' + entries.map((entry) => entry.zh).join('、') + '。' :
    'Pairing code, left to right, ' + entries.map((entry) => entry.en).join(', ') + '.'
}

export function PairingCode({ value, locale }: { value: PairingFields; locale: Locale }) {
  const description = pairingDescription(value, locale)
  const text = pairingText(value)
  const entries = pairingShapes(value)
  return (
    <span role="img" aria-label={description} title={description} lang={locale} dir="ltr" className="pairing-code">
      {entries ? (
        <span className="sigil-tiles" aria-hidden="true">
          {entries.map((entry, index) => <PairingSymbol key={`${entry.id}-${index}`} id={entry.id} />)}
        </span>
      ) : (
        <span className="sigil-glyphs">{text}</span>
      )}
      <span className="sr-only">{text}</span>
    </span>
  )
}

// Re-exported for tests and the shared-pool contract check.
export { PAIRING_SYMBOLS }
