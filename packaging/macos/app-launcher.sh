#!/usr/bin/env bash
# Launcher inside "GazeDrop Companion.app" (T10).
# Starts the bundled gazedropd with the bundled web build on a loopback port,
# waits for the health probe, then opens the companion in the default browser.
# The script stays alive and forwards termination to the daemon so quitting the
# app stops the companion. GAZEDROP_NO_OPEN=1 skips opening the browser (used by
# automated package verification).
set -euo pipefail

CONTENTS_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COMPANION_DIR="$CONTENTS_DIR/Resources/companion"
BIN="$COMPANION_DIR/bin/gazedropd"
PORT="${GAZEDROP_PORT:-9499}"
HOST="${GAZEDROP_HOST:-127.0.0.1}"
STATE_DIR="${GAZEDROP_STATE_DIR:-$HOME/Library/Application Support/GazeDrop}"
BASE_URL="http://${HOST}:${PORT}"

if [[ ! -x "$BIN" ]]; then
  echo "GazeDrop Companion: bundled daemon not found at $BIN" >&2
  exit 1
fi

mkdir -p "$STATE_DIR/staging" "$STATE_DIR/inbox" "$STATE_DIR/downloads" "$STATE_DIR/logs"

DAEMON_PID=""
cleanup() {
  if [[ -n "$DAEMON_PID" ]] && kill -0 "$DAEMON_PID" 2>/dev/null; then
    kill "$DAEMON_PID" 2>/dev/null || true
    for _ in $(seq 1 20); do
      kill -0 "$DAEMON_PID" 2>/dev/null || break
      sleep 0.1
    done
    kill -9 "$DAEMON_PID" 2>/dev/null || true
  fi
}
trap cleanup TERM INT EXIT

if curl -sf "${BASE_URL}/api/v1/health" >/dev/null 2>&1; then
  echo "GazeDrop daemon already healthy at ${BASE_URL}"
else
  "$BIN" \
    --listen "${HOST}:${PORT}" \
    --web-dir "$COMPANION_DIR/web" \
    --staging-dir "$STATE_DIR/staging" \
    --inbox-dir "$STATE_DIR/inbox" \
    --downloads-dir "$STATE_DIR/downloads" \
    --no-mdns \
    --no-agent-scan \
    --no-notify \
    >>"$STATE_DIR/logs/gazedropd.log" 2>&1 &
  DAEMON_PID=$!

  healthy=0
  for _ in $(seq 1 60); do
    if curl -sf "${BASE_URL}/api/v1/health" >/dev/null 2>&1; then
      healthy=1
      break
    fi
    if ! kill -0 "$DAEMON_PID" 2>/dev/null; then
      echo "GazeDrop daemon exited early; recent log:" >&2
      tail -n 40 "$STATE_DIR/logs/gazedropd.log" >&2 || true
      exit 1
    fi
    sleep 0.25
  done
  if [[ "$healthy" != "1" ]]; then
    echo "GazeDrop daemon did not become healthy at ${BASE_URL}" >&2
    tail -n 40 "$STATE_DIR/logs/gazedropd.log" >&2 || true
    exit 1
  fi
fi

if [[ "${GAZEDROP_NO_OPEN:-0}" != "1" ]]; then
  open "${BASE_URL}/" || true
fi

# Keep the app process alive; the trap stops the daemon on quit.
wait "$DAEMON_PID" 2>/dev/null || true
