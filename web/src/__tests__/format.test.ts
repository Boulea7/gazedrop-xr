import { describe, expect, it } from 'vitest'
import { formatFileSize } from '../format'
import type { Locale } from '../i18n'

// Boundary vectors mirror the native Android formatter
// `formatByteSize` (HolographicConsentGate.kt): binary 1024 cascade,
// one decimal KB/MB/GB with a dot and no grouping (Locale.US).
const PARITY_VECTORS: Array<[number, string]> = [
  [0, '0 B'],
  [5, '5 B'],
  [1023, '1023 B'],
  [1024, '1.0 KB'],
  [1536, '1.5 KB'],
  [1024 * 1024, '1.0 MB'],
  [Math.round(1.5 * 1024 * 1024), '1.5 MB'],
  [22_300_000, '21.3 MB'],
  [1024 * 1024 * 1024, '1.0 GB'],
  [Math.round(2.5 * 1024 * 1024 * 1024), '2.5 GB'],
]

describe('formatFileSize cross-platform unit parity (T25)', () => {
  it.each(PARITY_VECTORS)('formats %s bytes as %s (Android 1024 convention)', (bytes, expected) => {
    expect(formatFileSize(bytes)).toBe(expected)
  })

  it('renders identically in zh-CN and en, like the Android Locale.US formatter', () => {
    for (const bytes of [0, 1023, 1024, 1536, 22_300_000, 1_073_741_824]) {
      const zh = formatFileSize(bytes, 'zh-CN' as Locale)
      const en = formatFileSize(bytes, 'en' as Locale)
      expect(zh).toBe(en)
    }
  })

  it('treats invalid or negative input as zero bytes instead of throwing', () => {
    expect(formatFileSize(Number.NaN)).toBe('0 B')
    expect(formatFileSize(-42)).toBe('0 B')
  })
})
