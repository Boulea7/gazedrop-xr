import type { Locale } from './i18n'

// File-size formatting shared by every Web surface (T25).
//
// The convention is binary (1024) with one decimal for KB/MB/GB and a fixed
// dot decimal separator / no thousands grouping, matching the native
// Android formatter `formatByteSize` in
// android/app/src/main/kotlin/dev/gazedrop/xr/ui/HolographicConsentGate.kt
// (`String.format(Locale.US, "%.1f KB", bytes / 1024.0)` and the same
// cascade). The headset and the Mac companion therefore show the same size
// for the same byte count; the locale argument is accepted for call-site
// consistency but the unit rendering is intentionally locale-independent.
export function formatFileSize(bytes: number, _locale?: Locale): string {
  const value = Number.isFinite(bytes) ? Math.max(0, Math.trunc(bytes)) : 0
  if (value < 1024) return `${value} B`
  const kb = value / 1024
  if (kb < 1024) return `${kb.toFixed(1)} KB`
  const mb = kb / 1024
  if (mb < 1024) return `${mb.toFixed(1)} MB`
  const gb = mb / 1024
  return `${gb.toFixed(1)} GB`
}
