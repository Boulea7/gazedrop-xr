#!/usr/bin/env bash
set -euo pipefail

# Launcher for the GazeDrop daemon. Supports two layouts (T10 alignment):
#   * Repository checkout: scripts/gazedrop-up.sh, binary at daemon/bin/gazedropd
#     (built on demand) and the web build at web/dist (served via --web-dir when
#     present).
#   * Packaged macOS companion: gazedrop-up.sh at the package root next to
#     bin/gazedropd and web/ (produced by packaging/macos/build-package.sh).
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

if [[ -x "${SCRIPT_DIR}/bin/gazedropd" ]]; then
  ROOT_DIR="${SCRIPT_DIR}"
  BIN="${ROOT_DIR}/bin/gazedropd"
  WEB_DIR="${ROOT_DIR}/web"
elif [[ -x "${SCRIPT_DIR}/../daemon/bin/gazedropd" || -d "${SCRIPT_DIR}/../daemon" ]]; then
  ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
  BIN="${ROOT_DIR}/daemon/bin/gazedropd"
  WEB_DIR="${ROOT_DIR}/web/dist"
else
  ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
  BIN="${ROOT_DIR}/daemon/bin/gazedropd"
  WEB_DIR="${ROOT_DIR}/web/dist"
fi

LISTEN="${GAZEDROP_LISTEN:-:9499}"
LOG_DIR="${HOME}/Library/Logs/gazedrop-xr"
LOG_FILE="${LOG_DIR}/gazedropd.log"

# Allow --listen <addr> or --listen=<addr> passed in "$@" to override GAZEDROP_LISTEN for health checks.
HAS_LISTEN_ARG=0
HAS_WEB_DIR_ARG=0
PREV_IS_LISTEN=0
for arg in "$@"; do
  if [[ "${PREV_IS_LISTEN}" == "1" ]]; then
    LISTEN="${arg}"
    PREV_IS_LISTEN=0
    continue
  fi
  case "${arg}" in
    --listen|-listen)
      HAS_LISTEN_ARG=1
      PREV_IS_LISTEN=1
      ;;
    --listen=*|-listen=*)
      HAS_LISTEN_ARG=1
      LISTEN="${arg#*=}"
      ;;
    --web-dir|-web-dir)
      HAS_WEB_DIR_ARG=1
      ;;
    --web-dir=*|-web-dir=*)
      HAS_WEB_DIR_ARG=1
      ;;
  esac
done

PORT="${LISTEN##*:}"
if [[ -z "${PORT}" || ! "${PORT}" =~ ^[0-9]+$ ]]; then
  PORT="9499"
fi
HEALTH_URL="http://127.0.0.1:${PORT}/api/v1/health"

if [[ ! -x "${BIN}" ]]; then
  echo "Building gazedropd..."
  (cd "${ROOT_DIR}/daemon" && mkdir -p bin && go build -trimpath -ldflags="-s -w" -o bin/gazedropd ./cmd/gazedropd)
fi

if curl -sf "${HEALTH_URL}" >/dev/null 2>&1; then
  echo "gazedropd is already running on ${HEALTH_URL%/api/v1/health}"
  curl -s "${HEALTH_URL}"
  echo
  exit 0
fi

mkdir -p "${LOG_DIR}"
CMD_ARGS=()
if [[ "${HAS_LISTEN_ARG}" == "0" ]]; then
  CMD_ARGS+=(--listen "${LISTEN}")
fi
# Serve the bundled/built web companion on the same port unless the caller
# explicitly chose a web directory (or no web build exists).
if [[ "${HAS_WEB_DIR_ARG}" == "0" && -f "${WEB_DIR}/index.html" ]]; then
  CMD_ARGS+=(--web-dir "${WEB_DIR}")
  echo "Serving web companion from ${WEB_DIR}"
fi
# C-T04 optional loopback control token: export GAZEDROP_CONTROL_TOKEN in the
# environment (inherited by the daemon) or pass --control-token <secret> in
# "$@" below; gazedropd then requires the X-GazeDrop-Control-Token header on
# control routes. The /api/v1/health readiness probe stays unauthenticated.
nohup "${BIN}" "${CMD_ARGS[@]}" "$@" </dev/null >"${LOG_FILE}" 2>&1 &
PID=$!

for _ in $(seq 1 20); do
  if curl -sf "${HEALTH_URL}" >/dev/null 2>&1; then
    echo "gazedropd started (PID ${PID}, health: ${HEALTH_URL}, log: ${LOG_FILE})"
    curl -s "${HEALTH_URL}"
    echo
    if [[ -f "${WEB_DIR}/index.html" ]]; then
      echo "Web companion: http://127.0.0.1:${PORT}/"
    fi
    exit 0
  fi
  sleep 0.25
done

echo "gazedropd failed to become healthy at ${HEALTH_URL} within 5s; tail of ${LOG_FILE}:" >&2
tail -n 30 "${LOG_FILE}" >&2 || true
exit 1
