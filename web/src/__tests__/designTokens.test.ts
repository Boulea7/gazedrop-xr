import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { contrastRatio, textContrastPairs, uiTokens, type UiTokenName } from '../designTokens'

const appCss = readFileSync(resolve(process.cwd(), 'src/styles/app.css'), 'utf8')

function camelToKebab(name: string) {
  return name.replace(/[A-Z]/g, (letter) => '-' + letter.toLowerCase())
}

describe('Web design tokens (T25)', () => {
  it('meets the declared WCAG contrast floor for every text pair', () => {
    const failures: string[] = []
    for (const pair of textContrastPairs) {
      const ratio = contrastRatio(uiTokens[pair.fg], uiTokens[pair.bg])
      if (ratio < pair.min) failures.push(`${pair.name}: ${ratio.toFixed(2)} < ${pair.min}`)
    }
    expect(failures).toEqual([])
  })

  it('keeps every mirrored token value in sync with the :root CSS custom property', () => {
    const missing: string[] = []
    for (const [name, hex] of Object.entries(uiTokens) as [UiTokenName, string][]) {
      const declaration = `--gd-${camelToKebab(name)}: ${hex};`
      if (!appCss.includes(declaration)) missing.push(declaration)
    }
    expect(missing).toEqual([])
  })

  it('computes known contrast ratios correctly', () => {
    expect(contrastRatio('#000000', '#ffffff')).toBeCloseTo(21, 1)
    expect(contrastRatio('#ffffff', '#ffffff')).toBeCloseTo(1, 2)
    // The old muted separator #858d96 on white was ~3.3 and failed AA;
    // the tokenized --gd-muted must clear 4.5 on white.
    expect(contrastRatio('#858d96', '#ffffff')).toBeLessThan(4.5)
    expect(contrastRatio(uiTokens.muted, uiTokens.white)).toBeGreaterThanOrEqual(4.5)
  })
})
