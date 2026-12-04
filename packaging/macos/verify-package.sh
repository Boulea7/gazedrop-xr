#!/usr/bin/env bash
# End-to-end verification for a built GazeDrop macOS package (T10 acceptance).
#
# Runs entirely in a short-lived temp directory with loopback-only daemons and
# never touches the user's real LaunchAgents, ~/.gazedrop or port 9499.
#
# Usage: packaging/macos/verify-package.sh [path-to-gazedrop-macos-*.tar.gz]
# With no argument it picks the newest tarball in packaging/macos/dist.
set -euo pipefail

PACKAGING_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DIST="$PACKAGING_DIR/dist"

TARBALL="${1:-}"
if [[ -z "$TARBALL" ]]; then
  TARBALL="$(ls -t "$DIST"/gazedrop-macos-*.tar.gz 2>/dev/null | head -n1 || true)"
fi
if [[ -z "$TARBALL" || ! -f "$TARBALL" ]]; then
  echo "verify-package: no package tarball found; run build-package.sh first." >&2
  exit 2
fi
TARBALL="$(cd "$(dirname "$TARBALL")" && pwd)/$(basename "$TARBALL")"
echo "==> Verifying $TARBALL"

WORK="$(mktemp -d /tmp/gd-pkg-verify.XXXXXX)"
echo "==> Work dir: $WORK"
PID_R="" PID_S="" PID_APP=""
cleanup() {
  for pid in "$PID_APP" "$PID_S" "$PID_R"; do
    if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
      kill "$pid" 2>/dev/null || true
    fi
  done
  sleep 0.5
  for pid in "$PID_APP" "$PID_S" "$PID_R"; do
    if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
      kill -9 "$pid" 2>/dev/null || true
    fi
  done
  rm -rf -- "$WORK"
}
trap cleanup EXIT

free_port() {
  python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1]); s.close()'
}

wait_health() {
  local url="$1" name="$2"
  for _ in $(seq 1 80); do
    if curl -sf "$url/api/v1/health" >/dev/null 2>&1; then
      echo "    $name healthy at $url"
      return 0
    fi
    sleep 0.25
  done
  echo "verify-package: $name did not become healthy at $url" >&2
  return 1
}

# 1. Extract and verify inner checksums.
mkdir -p "$WORK/pkg"
tar -xzf "$TARBALL" -C "$WORK/pkg"
PKG="$(find "$WORK/pkg" -mindepth 1 -maxdepth 1 -type d | head -n1)"
[[ -n "$PKG" ]] || { echo "verify-package: tarball has no top-level directory" >&2; exit 1; }
echo "==> Extracted package: $(basename "$PKG")"
( cd "$PKG" && shasum -c SHA256SUMS >/dev/null )
echo "==> Inner SHA256SUMS verified ($(grep -c '  \./' "$PKG/SHA256SUMS") files)"

# 2. Isolated install (no LaunchAgent, no ~/.local/bin links, isolated HOME).
export HOME="$WORK/home"
mkdir -p "$HOME"
PREFIX="$WORK/prefix"
STATE="$WORK/state"
PREFIX="$PREFIX" GAZEDROP_STATE_DIR="$STATE" GAZEDROP_NO_BIN_LINKS=1 \
  bash "$PKG/install.sh" >"$WORK/install.log"
INSTALLED="$PREFIX/current"
[[ -x "$INSTALLED/bin/gazedropd" ]] || { echo "verify-package: installed gazedropd missing" >&2; cat "$WORK/install.log"; exit 1; }
[[ -f "$INSTALLED/web/index.html" ]] || { echo "verify-package: installed web build missing" >&2; exit 1; }
echo "==> Isolated install OK at $INSTALLED"

# 3. LaunchAgent plist renders and lints.
PREFIX="$PREFIX" GAZEDROP_STATE_DIR="$STATE" bash "$PKG/install.sh" --print-launchd-plist \
  >"$WORK/com.gazedrop.companion.plist"
plutil -lint "$WORK/com.gazedrop.companion.plist"

# 4. Start receiver and sender daemons from the installed package.
PORT_R="$(free_port)"; PORT_S="$(free_port)"; PORT_APP="$(free_port)"
mkdir -p "$WORK/state-r"/{staging,inbox,downloads} "$WORK/state-s"/{staging,inbox,downloads}

"$INSTALLED/bin/gazedropd" \
  --listen "127.0.0.1:${PORT_R}" --web-dir "$INSTALLED/web" \
  --peer-id gd-f-verify-receiver --name "F Verify Receiver" --kind mac \
  --staging-dir "$WORK/state-r/staging" --inbox-dir "$WORK/state-r/inbox" \
  --downloads-dir "$WORK/state-r/downloads" \
  --no-mdns --no-agent-scan --no-notify \
  >"$WORK/receiver.log" 2>&1 &
PID_R=$!

"$INSTALLED/bin/gazedropd" \
  --listen "127.0.0.1:${PORT_S}" --web-dir "$INSTALLED/web" \
  --peer-id gd-f-verify-sender --name "F Verify Sender" --kind mac \
  --staging-dir "$WORK/state-s/staging" --inbox-dir "$WORK/state-s/inbox" \
  --downloads-dir "$WORK/state-s/downloads" \
  --no-mdns --no-agent-scan --no-notify \
  >"$WORK/sender.log" 2>&1 &
PID_S=$!

wait_health "http://127.0.0.1:${PORT_R}" "receiver"
wait_health "http://127.0.0.1:${PORT_S}" "sender"

# 5. The packaged daemon serves the real built web companion on the same port.
curl -fsS "http://127.0.0.1:${PORT_R}/" -o "$WORK/index.html"
grep -q 'id="root"' "$WORK/index.html"
ENTRY_JS="$(grep -oE 'assets/[A-Za-z0-9_-]+-[A-Za-z0-9_-]+\.js' "$WORK/index.html" | head -n1)"
[[ -n "$ENTRY_JS" ]] || { echo "verify-package: no hashed JS entry in index.html" >&2; exit 1; }
curl -fsS -o /dev/null "http://127.0.0.1:${PORT_R}/${ENTRY_JS}"
curl -fsS "http://127.0.0.1:${PORT_R}/app.webmanifest" -o "$WORK/manifest.json"
python3 -c 'import json,sys; m=json.load(open(sys.argv[1])); assert m.get("name") and m.get("short_name")' "$WORK/manifest.json"
echo "==> Web companion served: /, $ENTRY_JS, app.webmanifest all OK"

# 6. Real file transfer between the two packaged daemons, then receiver approval.
mkdir -p "$WORK/send"
TESTFILE="$WORK/send/验收 测试文件.txt"
python3 - "$TESTFILE" <<'PY'
import os, sys
path = sys.argv[1]
with open(path, "wb") as f:
    f.write("GazeDrop F-partition package verification\n".encode("utf-8"))
    f.write(os.urandom(262144))
PY
SRC_SHA="$(shasum -a 256 "$TESTFILE" | awk '{print $1}')"
echo "==> Sending test file ($(stat -f%z "$TESTFILE") bytes, sha256=$SRC_SHA)"

"$INSTALLED/bin/gazedrop" send "$TESTFILE" \
  --daemon-url "http://127.0.0.1:${PORT_S}" \
  --url "http://127.0.0.1:${PORT_R}" --require-consent --json \
  >"$WORK/send.json" 2>"$WORK/send.err" || {
    echo "verify-package: gazedrop send failed" >&2
    cat "$WORK/send.err" >&2 || true
    tail -n 30 "$WORK/sender.log" >&2 || true
    exit 1
  }
python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); assert r.get("sha256_verified") or r.get("SHA256Verified") or r.get("status")' "$WORK/send.json"

ITEM_ID=""
for _ in $(seq 1 40); do
  "$INSTALLED/bin/gazedrop" inbox --pending --json \
    --daemon-url "http://127.0.0.1:${PORT_R}" >"$WORK/inbox.json" 2>/dev/null || true
  ITEM_ID="$(python3 - "$WORK/inbox.json" <<'PY'
import json, sys
try:
    data = json.load(open(sys.argv[1]))
except Exception:
    print(""); raise SystemExit
items = data.get("items", data if isinstance(data, list) else [])
for item in items:
    if item.get("status") in ("pending_approval", "pending"):
        print(item.get("id", "")); break
PY
)"
  [[ -n "$ITEM_ID" ]] && break
  sleep 0.25
done
[[ -n "$ITEM_ID" ]] || { echo "verify-package: receiver never listed a pending item"; cat "$WORK/receiver.log"; exit 1; }
echo "==> Receiver pending item: $ITEM_ID"

"$INSTALLED/bin/gazedrop" approve "$ITEM_ID" \
  --daemon-url "http://127.0.0.1:${PORT_R}" >"$WORK/approve.json" 2>"$WORK/approve.err" || {
    echo "verify-package: approve failed" >&2
    cat "$WORK/approve.err" >&2 || true
    exit 1
  }

SAVED_SHA=""
for _ in $(seq 1 40); do
  while IFS= read -r f; do
    h="$(shasum -a 256 "$f" | awk '{print $1}')"
    if [[ "$h" == "$SRC_SHA" ]]; then SAVED_SHA="$h"; break; fi
  done < <(find "$WORK/state-r/downloads" -type f -not -name '.*' 2>/dev/null)
  [[ -n "$SAVED_SHA" ]] && break
  sleep 0.25
done
[[ "$SAVED_SHA" == "$SRC_SHA" ]] || {
  echo "verify-package: saved file hash mismatch (src=$SRC_SHA saved=$SAVED_SHA)" >&2
  find "$WORK/state-r/downloads" -type f -exec ls -l {} \; >&2 || true
  exit 1
}
echo "==> Transfer + approval OK; saved file SHA-256 matches source"

# 7. The self-contained .app launcher starts the daemon and serves the web UI.
APP="$PKG/apps/GazeDrop Companion.app"
[[ -x "$APP/Contents/MacOS/GazeDrop" ]] || { echo "verify-package: app launcher not executable" >&2; exit 1; }
plutil -lint "$APP/Contents/Info.plist" >/dev/null
[[ -x "$APP/Contents/Resources/companion/bin/gazedropd" ]]
GAZEDROP_NO_OPEN=1 GAZEDROP_PORT="$PORT_APP" GAZEDROP_HOST=127.0.0.1 \
  GAZEDROP_STATE_DIR="$WORK/app-state" HOME="$WORK/home" \
  "$APP/Contents/MacOS/GazeDrop" >"$WORK/app.log" 2>&1 &
PID_APP=$!
wait_health "http://127.0.0.1:${PORT_APP}" "companion.app"
curl -fsS -o /dev/null "http://127.0.0.1:${PORT_APP}/app.webmanifest"
kill "$PID_APP" 2>/dev/null || true
wait "$PID_APP" 2>/dev/null || true
PID_APP=""
for _ in $(seq 1 20); do
  if ! curl -sf "http://127.0.0.1:${PORT_APP}/api/v1/health" >/dev/null 2>&1; then break; fi
  sleep 0.25
done
if curl -sf "http://127.0.0.1:${PORT_APP}/api/v1/health" >/dev/null 2>&1; then
  echo "verify-package: app daemon still listening after launcher termination" >&2
  exit 1
fi
echo "==> GazeDrop Companion.app launcher lifecycle OK"

# 8. Uninstaller removes the symlink and (with --purge) the prefix.
PREFIX="$PREFIX" HOME="$HOME" bash "$PKG/uninstall.sh" >"$WORK/uninstall.log"
[[ ! -e "$PREFIX/current" ]] || { echo "verify-package: current symlink survived uninstall" >&2; exit 1; }
[[ -d "$PREFIX/versions" ]] || { echo "verify-package: versions dir should be kept without --purge" >&2; exit 1; }
PREFIX="$PREFIX" HOME="$HOME" bash "$PKG/uninstall.sh" --purge >"$WORK/uninstall-purge.log"
[[ ! -d "$PREFIX" ]] || { echo "verify-package: prefix survived --purge" >&2; exit 1; }
echo "==> Uninstaller (keep + --purge) OK"

echo
echo "PACKAGING VERIFY OK: install, loopback probe, web bundle, real transfer with"
echo "approval and SHA-256 match, .app lifecycle, checksums and uninstall all passed."
