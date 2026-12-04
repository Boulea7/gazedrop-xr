import { createRoot } from 'react-dom/client'
import { act } from 'react'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it, vi } from 'vitest'
import { BrandMark } from '../BrandMark'
import { BRAND_ICON_SRC, PRODUCT_FULL_NAME, PRODUCT_SHORT_NAME } from '../brand'

vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)

// Vitest runs with the web/ package directory as cwd (see CI `working-directory: web`).
const manifestPath = resolve(process.cwd(), 'public/app.webmanifest')
const indexPath = resolve(process.cwd(), 'index.html')

function renderBrand() {
  const node = document.createElement('div')
  document.body.append(node)
  const root = createRoot(node)
  act(() => root.render(<BrandMark />))
  return { node, close: () => act(() => root.unmount()) }
}

describe('locked Web/PWA brand (T07)', () => {
  it('keeps the manifest name/short_name aligned with the brand constants', () => {
    const manifest = JSON.parse(readFileSync(manifestPath, 'utf8')) as {
      name: string; short_name: string
    }
    expect(manifest.name).toBe(PRODUCT_FULL_NAME)
    expect(manifest.short_name).toBe(PRODUCT_SHORT_NAME)
    expect(PRODUCT_FULL_NAME).toBe('GazeDrop XR')
    expect(PRODUCT_SHORT_NAME).toBe('GazeDrop')
  })

  it('uses the full product name in the HTML title and the slot icon link', () => {
    const html = readFileSync(indexPath, 'utf8')
    expect(html).toContain(`<title>${PRODUCT_FULL_NAME}</title>`)
    expect(html).toContain('rel="manifest" href="/app.webmanifest"')
    expect(html).toContain('href="/favicon.svg"')
  })

  it('renders the inbox tray mark with the short wordmark and no duplicated accessible name', () => {
    const page = renderBrand()
    try {
      const brand = page.node.querySelector('.brand')
      expect(brand).not.toBeNull()
      const icon = page.node.querySelector<HTMLImageElement>('img.brand-icon')
      expect(icon).not.toBeNull()
      expect(icon?.getAttribute('src')).toBe(BRAND_ICON_SRC)
      expect(icon?.getAttribute('alt')).toBe('')
      expect(icon?.getAttribute('aria-hidden')).toBe('true')
      expect(icon?.width).toBe(32)
      expect(page.node.querySelector('.brand-name')?.textContent).toBe(PRODUCT_SHORT_NAME)
    } finally {
      page.close()
      document.body.replaceChildren()
    }
  })
})
