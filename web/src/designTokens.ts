// Web design tokens (T25). The CSS custom properties in styles/app.css `:root`
// are the runtime single source; this mirror exists so contrast and parity
// rules can be unit-tested. Names are the Web side of the cross-platform
// token naming aligned with Android T24 (see
// docs/iterate/contracts/D-T25.md in the D worktree).

export const uiTokens = {
  ink: '#202329',
  secondary: '#515a65',
  muted: '#616b77',
  line: '#dde1e5',
  surface: '#f6f7f8',
  surfaceAlt: '#eceef0',
  focus: '#2f66b8',
  primaryInk: '#16414b',
  primaryStart: '#e4f2f2',
  primaryEnd: '#c8e2e5',
  countInk: '#ffffff',
  countBg: '#313943',
  dangerInk: '#843a2e',
  dangerBg: '#faf0ee',
  successInk: '#357465',
  successStart: '#84b7a3',
  successEnd: '#488677',
  stoppedInk: '#855437',
  stoppedStart: '#c7c3bb',
  stoppedEnd: '#a19b92',
  waitingInk: '#8a5a12',
  waitingStart: '#e3b968',
  waitingEnd: '#c08a2e',
  waitingTrackStart: '#e7d6b2',
  waitingTrackMid: '#f3ead6',
  waitingTrackEnd: '#faf5e9',
  progressStart: '#64aeb8',
  progressEnd: '#397887',
  white: '#ffffff',
} as const

export type UiTokenName = keyof typeof uiTokens

// WCAG 2.1 relative luminance (sRGB).
export function relativeLuminance(hex: string): number {
  const normalized = hex.replace('#', '')
  const channels = [0, 2, 4].map((offset) => {
    const channel = parseInt(normalized.slice(offset, offset + 2), 16) / 255
    return channel <= 0.03928 ? channel / 12.92 : Math.pow((channel + 0.055) / 1.055, 2.4)
  })
  return 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2]
}

// Contrast ratio between two hex colors, 1..21.
export function contrastRatio(fg: string, bg: string): number {
  const lighter = Math.max(relativeLuminance(fg), relativeLuminance(bg))
  const darker = Math.min(relativeLuminance(fg), relativeLuminance(bg))
  return (lighter + 0.05) / (darker + 0.05)
}

// Text/background pairs that must meet WCAG AA for normal text (>= 4.5:1).
export const textContrastPairs: ReadonlyArray<{ name: string; fg: UiTokenName; bg: UiTokenName; min: number }> = [
  { name: 'primary ink on white', fg: 'ink', bg: 'white', min: 4.5 },
  { name: 'secondary text on white', fg: 'secondary', bg: 'white', min: 4.5 },
  { name: 'secondary text on surface', fg: 'secondary', bg: 'surface', min: 4.5 },
  { name: 'muted separator on white', fg: 'muted', bg: 'white', min: 4.5 },
  { name: 'muted text on surface', fg: 'muted', bg: 'surface', min: 4.5 },
  { name: 'primary button label on gradient end', fg: 'primaryInk', bg: 'primaryEnd', min: 4.5 },
  { name: 'primary button label on gradient start', fg: 'primaryInk', bg: 'primaryStart', min: 4.5 },
  { name: 'count badge text on dark badge', fg: 'countInk', bg: 'countBg', min: 4.5 },
  { name: 'error text on error surface', fg: 'dangerInk', bg: 'dangerBg', min: 4.5 },
  { name: 'success icon/label on white', fg: 'successInk', bg: 'white', min: 4.5 },
  { name: 'stopped icon/label on white', fg: 'stoppedInk', bg: 'white', min: 4.5 },
  { name: 'waiting icon/label on white', fg: 'waitingInk', bg: 'white', min: 4.5 },
  { name: 'focus ring is graphical (not asserted here)', fg: 'focus', bg: 'white', min: 3 },
]
