#!/usr/bin/env bash
# GazeDrop XR macOS companion installer (T10).
#
# Run from an extracted package directory, e.g.
#   tar xzf gazedrop-macos-0.1.0-universal.tar.gz
#   cd gazedrop-macos-0.1.0-universal
#   ./install.sh                 # install to ~/.gazedrop, no auto-start
#   ./install.sh --launchd       # also register a user LaunchAgent on port 9499
#
# Isolated/test installs:
#   PREFIX=/tmp/gd-prefix GAZEDROP_STATE_DIR=/tmp/gd-state ./install.sh
#   ./install.sh --print-launchd-plist   # render the plist to stdout only
set -euo pipefail

PKG_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PREFIX="${PREFIX:-$HOME/.gazedrop}"
STATE_DIR="${GAZEDROP_STATE_DIR:-$HOME/Library/Application Support/GazeDrop}"
PORT="${GAZEDROP_PORT:-9499}"
WITH_LAUNCHD=0
PRINT_PLIST=0
NO_BIN_LINKS="${GAZEDROP_NO_BIN_LINKS:-0}"

for arg in "$@"; do
  case "$arg" in
    --launchd) WITH_LAUNCHD=1 ;;
    --print-launchd-plist) PRINT_PLIST=1 ;;
    --no-bin-links) NO_BIN_LINKS=1 ;;
    --help|-h)
      cat <<'EOF'
Usage: ./install.sh [--launchd] [--no-bin-links] [--print-launchd-plist]

Environment:
  PREFIX              Install root (default: $HOME/.gazedrop)
  GAZEDROP_STATE_DIR  State/log/download directory (default:
                      $HOME/Library/Application Support/GazeDrop)
  GAZEDROP_PORT       Loopback port for the companion (default: 9499)
  GAZEDROP_NO_BIN_LINKS=1  Do not link gazedrop into ~/.local/bin
EOF
      exit 0 ;;
    *) echo "install.sh: unknown argument: $arg" >&2; exit 2 ;;
  esac
done

PLIST_LABEL="dev.gazedrop.companion"
PLIST_PATH="$HOME/Library/LaunchAgents/${PLIST_LABEL}.plist"

detect_version() {
  local base v
  base="$(basename "$PKG_DIR")"
  v="${base#gazedrop-macos-}"
  v="${v%%-universal}"
  v="${v%%-arm64}"
  v="${v%%-x86_64}"
  printf '%s' "${GAZEDROP_VERSION:-$v}"
}
VERSION="$(detect_version)"

render_plist() {
  cat <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>${PLIST_LABEL}</string>
  <key>ProgramArguments</key>
  <array>
    <string>${PREFIX}/current/bin/gazedropd</string>
    <string>--listen</string><string>127.0.0.1:${PORT}</string>
    <string>--web-dir</string><string>${PREFIX}/current/web</string>
    <string>--staging-dir</string><string>${STATE_DIR}/staging</string>
    <string>--inbox-dir</string><string>${STATE_DIR}/inbox</string>
    <string>--downloads-dir</string><string>${STATE_DIR}/downloads</string>
    <string>--no-mdns</string>
    <string>--no-agent-scan</string>
    <string>--no-notify</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><false/>
  <key>StandardOutPath</key><string>${STATE_DIR}/logs/gazedropd.log</string>
  <key>StandardErrorPath</key><string>${STATE_DIR}/logs/gazedropd.log</string>
</dict>
</plist>
EOF
}

if [[ "$PRINT_PLIST" == "1" ]]; then
  render_plist
  exit 0
fi

for required in bin/gazedropd bin/gazedrop web/index.html; do
  if [[ ! -e "$PKG_DIR/$required" ]]; then
    echo "install.sh: package payload missing $required (looked in $PKG_DIR)" >&2
    exit 1
  fi
done

TARGET="$PREFIX/versions/$VERSION"
mkdir -p "$PREFIX/versions"
if [[ -e "$TARGET" ]]; then
  echo "install.sh: replacing existing $TARGET"
  rm -rf -- "$TARGET"
fi
mkdir -p "$TARGET"
for item in bin web apps gazedrop-up.sh README.md LICENSE SHA256SUMS uninstall.sh; do
  if [[ -e "$PKG_DIR/$item" ]]; then
    cp -R "$PKG_DIR/$item" "$TARGET/"
  fi
done
chmod +x "$TARGET/bin/gazedropd" "$TARGET/bin/gazedrop" "$TARGET/gazedrop-up.sh" 2>/dev/null || true
ln -sfn "$TARGET" "$PREFIX/current"

# Quarantine attributes from a downloaded archive can make Gatekeeper block the
# unsigned local binaries; clearing them on the installed copy is safe for a
# package the reviewer extracted and verified with SHA256SUMS.
xattr -dr com.apple.quarantine "$TARGET" 2>/dev/null || true

if [[ "$NO_BIN_LINKS" != "1" ]]; then
  mkdir -p "$HOME/.local/bin"
  ln -sfn "$PREFIX/current/bin/gazedrop" "$HOME/.local/bin/gazedrop"
  ln -sfn "$PREFIX/current/bin/gazedropd" "$HOME/.local/bin/gazedropd"
  echo "install.sh: linked gazedrop and gazedropd into $HOME/.local/bin"
fi

mkdir -p "$STATE_DIR/staging" "$STATE_DIR/inbox" "$STATE_DIR/downloads" "$STATE_DIR/logs"

if [[ "$WITH_LAUNCHD" == "1" ]]; then
  mkdir -p "$HOME/Library/LaunchAgents"
  render_plist > "$PLIST_PATH"
  launchctl unload "$PLIST_PATH" 2>/dev/null || true
  launchctl load "$PLIST_PATH"
  echo "install.sh: registered and started LaunchAgent $PLIST_LABEL"
  echo "install.sh: log at $STATE_DIR/logs/gazedropd.log"
fi

cat <<EOF

GazeDrop XR companion $VERSION installed.
  Web companion : http://127.0.0.1:${PORT}/
  Install root  : $TARGET (symlink $PREFIX/current)
  Received files: $STATE_DIR/downloads
EOF
if [[ "$WITH_LAUNCHD" != "1" ]]; then
  cat <<EOF
  Start manually: $PREFIX/current/gazedrop-up.sh
  Auto-start     : re-run with --launchd (writes $PLIST_PATH)
EOF
fi
