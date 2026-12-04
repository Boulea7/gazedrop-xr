// Single source of truth for the Web/PWA brand lockup.
//
// PRODUCT_FULL_NAME is the store/PWA installation name (matches the Android
// store display name and app.webmanifest "name"); PRODUCT_SHORT_NAME is the
// compact wordmark used in the header and the manifest "short_name".
// The cross-layer T05 rename (pending the user's final naming decision) owns
// any future product rename; until then every web surface reads these values
// and the brand consistency test pins them against index.html and the manifest.
export const PRODUCT_FULL_NAME = 'GazeDrop XR'
export const PRODUCT_SHORT_NAME = 'GazeDrop'
export const BRAND_ICON_SRC = '/favicon.svg?v=2'
export const BRAND_ICON_SIZE = 32
