import { BRAND_ICON_SIZE, BRAND_ICON_SRC, PRODUCT_SHORT_NAME } from './brand'

// Locked header brand mark: the original three-layer inbox tray SVG plus the
// short wordmark. The icon is decorative here because the wordmark carries
// the name for assistive technology.
export function BrandMark() {
  return (
    <div className="brand">
      <img
        className="brand-icon"
        src={BRAND_ICON_SRC}
        width={BRAND_ICON_SIZE}
        height={BRAND_ICON_SIZE}
        alt=""
        aria-hidden="true"
        draggable={false}
      />
      <span className="brand-name">{PRODUCT_SHORT_NAME}</span>
    </div>
  )
}
