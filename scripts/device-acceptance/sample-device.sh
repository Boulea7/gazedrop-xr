#!/usr/bin/env bash
# Sample PICO headset metrics during the T12 30-minute acceptance run.
#
# This helper is run by the owner during the real-device campaign (U8); the
# partition agents are not allowed to run adb. It only reads metrics and writes
# evidence files under <out-dir>; it never installs, starts or stops the app.
#
# Usage:
#   scripts/device-acceptance/sample-device.sh <adb-serial> <out-dir> [interval-s] [duration-s]
# Example:
#   scripts/device-acceptance/sample-device.sh <SERIAL> qa/t12-run-1 10 1800
#
# In a second terminal capture the full logcat:
#   adb -s <SERIAL> logcat -v threadtime > qa/t12-run-1/logcat.txt
set -euo pipefail

SERIAL="${1:-}"
OUT="${2:-}"
INTERVAL="${3:-10}"
DURATION="${4:-1800}"
PKG="dev.gazedrop.xr"

if [[ -z "$SERIAL" || -z "$OUT" ]]; then
  echo "Usage: $0 <adb-serial> <out-dir> [interval-seconds] [duration-seconds]" >&2
  exit 2
fi
if ! command -v adb >/dev/null 2>&1; then
  echo "sample-device: adb not found on PATH (use the Android SDK platform-tools)." >&2
  exit 2
fi

mkdir -p "$OUT"
STAMP="$(date -u +%Y%m%dT%H%M%SZ)"
CSV="$OUT/samples-${STAMP}.csv"
echo "timestamp_utc,elapsed_s,pid,total_pss_kb,fd_count" > "$CSV"

adb -s "$SERIAL" shell dumpsys gfxinfo "$PKG" > "$OUT/gfxinfo-start-${STAMP}.txt" 2>&1 || true

START_EPOCH="$(date +%s)"
echo "sample-device: serial=<redacted> out=$OUT interval=${INTERVAL}s duration=${DURATION}s"
while :; do
  NOW_EPOCH="$(date +%s)"
  ELAPSED=$((NOW_EPOCH - START_EPOCH))
  if [[ "$ELAPSED" -ge "$DURATION" ]]; then
    break
  fi

  PID="$(adb -s "$SERIAL" shell pidof "$PKG" 2>/dev/null | tr -d '\r' | awk '{print $1}' || true)"
  PSS=""
  FD=""
  if [[ -n "$PID" ]]; then
    MEM="$(adb -s "$SERIAL" shell dumpsys meminfo "$PKG" 2>/dev/null || true)"
    PSS="$(printf '%s\n' "$MEM" | awk '/TOTAL PSS:/ {for (i=1;i<=NF;i++) if ($i=="PSS:") {print $(i+1); exit}}')"
    FD="$(adb -s "$SERIAL" shell "ls /proc/${PID}/fd 2>/dev/null | wc -l" 2>/dev/null | tr -d '\r ' || true)"
    printf '%s\n' "$MEM" > "$OUT/meminfo-elapsed-${ELAPSED}s.txt"
  fi
  echo "$(date -u +%Y-%m-%dT%H:%M:%SZ),${ELAPSED},${PID:-},${PSS:-},${FD:-}" >> "$CSV"
  sleep "$INTERVAL"
done

adb -s "$SERIAL" shell dumpsys gfxinfo "$PKG" > "$OUT/gfxinfo-end-${STAMP}.txt" 2>&1 || true
adb -s "$SERIAL" logcat -b crash -d > "$OUT/crash-buffer-${STAMP}.txt" 2>&1 || true
adb -s "$SERIAL" shell dumpsys activity exit-info "$PKG" > "$OUT/exit-info-${STAMP}.txt" 2>&1 || true

echo "sample-device: wrote $CSV and snapshots under $OUT"
echo "sample-device: remember to keep the separate logcat capture and to redact"
echo "               serials, IP addresses and personal names before archiving."
