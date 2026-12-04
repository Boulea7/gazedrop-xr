#!/usr/bin/env bash
# GazeDrop XR macOS companion uninstaller (T10).
# Removes the LaunchAgent (if registered), ~/.local/bin symlinks that point into
# PREFIX, and the PREFIX/current symlink. Versioned installs and the state
# directory are kept unless --purge is given.
set -euo pipefail

PREFIX="${PREFIX:-$HOME/.gazedrop}"
STATE_DIR="${GAZEDROP_STATE_DIR:-$HOME/Library/Application Support/GazeDrop}"
PLIST_LABEL="dev.gazedrop.companion"
PLIST_PATH="$HOME/Library/LaunchAgents/${PLIST_LABEL}.plist"
PURGE=0

for arg in "$@"; do
  case "$arg" in
    --purge) PURGE=1 ;;
    --help|-h)
      echo "Usage: ./uninstall.sh [--purge]"
      echo "  --purge  also remove $PREFIX and $STATE_DIR"
      exit 0 ;;
    *) echo "uninstall.sh: unknown argument: $arg" >&2; exit 2 ;;
  esac
done

if [[ -f "$PLIST_PATH" ]]; then
  launchctl unload "$PLIST_PATH" 2>/dev/null || true
  rm -f -- "$PLIST_PATH"
  echo "uninstall: removed LaunchAgent $PLIST_PATH"
fi

for link in "$HOME/.local/bin/gazedrop" "$HOME/.local/bin/gazedropd"; do
  if [[ -L "$link" ]]; then
    target="$(readlink "$link" || true)"
    case "$target" in
      "$PREFIX"/*)
        rm -f -- "$link"
        echo "uninstall: removed symlink $link -> $target"
        ;;
    esac
  fi
done

if [[ -L "$PREFIX/current" ]]; then
  rm -f -- "$PREFIX/current"
  echo "uninstall: removed $PREFIX/current"
fi

if [[ "$PURGE" == "1" ]]; then
  if [[ -d "$PREFIX" ]]; then
    rm -rf -- "$PREFIX"
    echo "uninstall: removed $PREFIX"
  fi
  if [[ -d "$STATE_DIR" ]]; then
    rm -rf -- "$STATE_DIR"
    echo "uninstall: removed state directory $STATE_DIR"
  fi
else
  echo "uninstall: kept versioned installs under $PREFIX/versions and state at $STATE_DIR"
  echo "uninstall: run with --purge to delete them."
fi

echo "GazeDrop XR companion uninstalled."
