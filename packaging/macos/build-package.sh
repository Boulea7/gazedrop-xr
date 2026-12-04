#!/usr/bin/env bash
# Build the versioned GazeDrop XR macOS companion package (T10).
#
# Produces under packaging/macos/dist/:
#   gazedrop-macos-<version>-universal.tar.gz   (binaries + web build + installers)
#   GazeDrop-Companion-<version>.zip            (self-contained double-click .app)
#   SHA256SUMS                                  (checksums of the two artifacts)
#
# The version is read from daemon/internal/server/server.go (server.Version) and
# can be overridden with GAZEDROP_VERSION. Run on macOS with Go, Node/npm and
# the web dependencies installed (web/node_modules may be a symlink to the main
# checkout). No network access is performed by this script.
set -euo pipefail

PACKAGING_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$PACKAGING_DIR/../.." && pwd)"
DIST="$PACKAGING_DIR/dist"
BUILD="$DIST/build"
STAGE_ROOT="$DIST/stage"

VERSION="${GAZEDROP_VERSION:-}"
if [[ -z "$VERSION" ]]; then
  VERSION="$(sed -n -E 's/^const Version = "([^"]+)".*/\1/p' "$REPO_ROOT/daemon/internal/server/server.go" | head -n1)"
fi
if [[ -z "$VERSION" ]]; then
  echo "build-package: could not determine version (set GAZEDROP_VERSION)" >&2
  exit 1
fi

echo "==> GazeDrop macOS package version $VERSION"

# 1. Build the production web companion.
if [[ ! -d "$REPO_ROOT/web/node_modules" ]]; then
  echo "build-package: web/node_modules is missing." >&2
  echo "  Symlink it from the main checkout (ln -s <main>/web/node_modules $REPO_ROOT/web/node_modules)" >&2
  echo "  or run 'npm ci' in $REPO_ROOT/web." >&2
  exit 1
fi
echo "==> Building web companion (npm run build)"
( cd "$REPO_ROOT/web" && npm run build )
if [[ ! -f "$REPO_ROOT/web/dist/index.html" ]]; then
  echo "build-package: web build did not produce web/dist/index.html" >&2
  exit 1
fi

# 2. Cross-compile the Go daemon and CLI for arm64 + amd64.
mkdir -p "$BUILD"
build_arch() {
  local arch="$1"
  local outdir="$BUILD/bin-$arch"
  mkdir -p "$outdir"
  echo "==> Building Go binaries for darwin/$arch"
  (
    cd "$REPO_ROOT/daemon"
    CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" \
      go build -trimpath -ldflags="-s -w" -o "$outdir/gazedropd" ./cmd/gazedropd
    CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" \
      go build -trimpath -ldflags="-s -w" -o "$outdir/gazedrop" ./cmd/gazedrop
  )
}
build_arch arm64
build_arch amd64

ARCH="universal"
if command -v lipo >/dev/null 2>&1; then
  mkdir -p "$BUILD/bin-universal"
  lipo -create -output "$BUILD/bin-universal/gazedropd" \
    "$BUILD/bin-arm64/gazedropd" "$BUILD/bin-amd64/gazedropd"
  lipo -create -output "$BUILD/bin-universal/gazedrop" \
    "$BUILD/bin-arm64/gazedrop" "$BUILD/bin-amd64/gazedrop"
  echo "==> Created universal2 binaries"
else
  echo "build-package: lipo unavailable; shipping arm64 only" >&2
  ARCH="arm64"
  mkdir -p "$BUILD/bin-universal"
  cp "$BUILD/bin-arm64/gazedropd" "$BUILD/bin-universal/gazedropd"
  cp "$BUILD/bin-arm64/gazedrop" "$BUILD/bin-universal/gazedrop"
fi

PKG_NAME="gazedrop-macos-${VERSION}-${ARCH}"
STAGE="$STAGE_ROOT/$PKG_NAME"
rm -rf -- "$STAGE"
mkdir -p "$STAGE/bin" "$STAGE/web" "$STAGE/apps"

cp "$BUILD/bin-universal/gazedropd" "$STAGE/bin/gazedropd"
cp "$BUILD/bin-universal/gazedrop" "$STAGE/bin/gazedrop"
chmod +x "$STAGE/bin/gazedropd" "$STAGE/bin/gazedrop"

echo "==> Staging web build"
cp -R "$REPO_ROOT/web/dist/." "$STAGE/web/"

echo "==> Staging installers and docs"
cp "$PACKAGING_DIR/install.sh" "$STAGE/install.sh"
cp "$PACKAGING_DIR/uninstall.sh" "$STAGE/uninstall.sh"
cp "$PACKAGING_DIR/README.md" "$STAGE/README.md"
cp "$REPO_ROOT/scripts/gazedrop-up.sh" "$STAGE/gazedrop-up.sh"
cp "$REPO_ROOT/LICENSE" "$STAGE/LICENSE"
chmod +x "$STAGE/install.sh" "$STAGE/uninstall.sh" "$STAGE/gazedrop-up.sh"

# 3. Build the self-contained double-click .app bundle.
APP="$STAGE/apps/GazeDrop Companion.app"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources/companion/bin" "$APP/Contents/Resources/companion/web"
cp "$PACKAGING_DIR/app-launcher.sh" "$APP/Contents/MacOS/GazeDrop"
chmod +x "$APP/Contents/MacOS/GazeDrop"
sed "s/__GAZEDROP_VERSION__/${VERSION}/g" "$PACKAGING_DIR/Info.plist.template" > "$APP/Contents/Info.plist"
cp "$BUILD/bin-universal/gazedropd" "$APP/Contents/Resources/companion/bin/gazedropd"
cp "$BUILD/bin-universal/gazedrop" "$APP/Contents/Resources/companion/bin/gazedrop"
chmod +x "$APP/Contents/Resources/companion/bin/gazedropd" "$APP/Contents/Resources/companion/bin/gazedrop"
cp -R "$REPO_ROOT/web/dist/." "$APP/Contents/Resources/companion/web/"

if command -v iconutil >/dev/null 2>&1 && command -v sips >/dev/null 2>&1; then
  ICONSET="$BUILD/GazeDrop.iconset"
  rm -rf -- "$ICONSET"
  mkdir -p "$ICONSET"
  ICON_SRC="$REPO_ROOT/web/public/gazedrop-512.png"
  for spec in \
    "16 icon_16x16.png" "32 icon_16x16@2x.png" \
    "32 icon_32x32.png" "64 icon_32x32@2x.png" \
    "128 icon_128x128.png" "256 icon_128x128@2x.png" \
    "256 icon_256x256.png" "512 icon_256x256@2x.png" \
    "512 icon_512x512.png" "1024 icon_512x512@2x.png"; do
    set -- $spec
    sips -z "$1" "$1" "$ICON_SRC" --out "$ICONSET/$2" >/dev/null 2>&1 || true
  done
  if iconutil -c icns "$ICONSET" -o "$APP/Contents/Resources/GazeDrop.icns" 2>/dev/null; then
    echo "==> Generated GazeDrop.icns"
  else
    echo "build-package: iconutil failed; app bundle will use the default icon" >&2
  fi
fi

{
  echo "GazeDrop XR macOS companion"
  echo "version: $VERSION"
  echo "arch: $ARCH"
  echo "source_commit: $(git -C "$REPO_ROOT" rev-parse HEAD 2>/dev/null || echo unknown)"
  echo "built_at_utc: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "go: $(go version 2>/dev/null || echo unknown)"
  echo "node: $(node --version 2>/dev/null || echo unknown)"
} > "$STAGE/BUILDINFO.txt"

# 4. Checksums of every shipped payload file.
echo "==> Writing SHA256SUMS"
( cd "$STAGE" && find . -type f ! -name SHA256SUMS -print0 \
    | LC_ALL=C sort -z \
    | xargs -0 shasum -a 256 ) > "$STAGE/SHA256SUMS"

# 5. Tarball and standalone app zip.
mkdir -p "$DIST"
TARBALL="$DIST/${PKG_NAME}.tar.gz"
rm -f -- "$TARBALL"
tar -C "$STAGE_ROOT" -czf "$TARBALL" "$PKG_NAME"
echo "==> Tarball: $TARBALL ($(du -h "$TARBALL" | cut -f1))"

APP_ZIP="$DIST/GazeDrop-Companion-${VERSION}.zip"
rm -f -- "$APP_ZIP"
if command -v ditto >/dev/null 2>&1; then
  ditto -c -k --sequesterRsrc --keepParent "$APP" "$APP_ZIP"
  echo "==> App zip: $APP_ZIP ($(du -h "$APP_ZIP" | cut -f1))"
else
  ( cd "$STAGE/apps" && zip -qr "$APP_ZIP" "GazeDrop Companion.app" )
  echo "==> App zip (zip fallback): $APP_ZIP"
fi

( cd "$DIST" && shasum -a 256 "$(basename "$TARBALL")" "$(basename "$APP_ZIP")" ) > "$DIST/SHA256SUMS"
echo "==> Outer checksums: $DIST/SHA256SUMS"
cat "$DIST/SHA256SUMS"
echo "==> Package build complete."
