#!/usr/bin/env bash
# One-command aggregate gate for GazeDrop XR (T45).
# Runs the same checks as .github/workflows/ci.yml plus the local script tests
# and zero-leak audit, in dependency order:
#   1. toolchain check (scripts/check-toolchain.sh)
#   2. repository scripts: unittest discovery + zero-leak audit
#   3. Go daemon: go vet + race tests (daemon/)
#   4. Web companion: typecheck + vitest + production build (web/)
#   5. Android: releaseSigningStatus + testDebugUnitTest + lintDebug + assembleDebug
#
# Usage:
#   scripts/run-all-checks.sh [--skip-go] [--skip-web] [--skip-android]
#                             [--skip-scripts] [--keep-going] [--help]
#
# Environment:
#   JAVA_HOME / ANDROID_HOME   defaults match the local machine convention
#   GRADLE_ARGS                extra Gradle arguments, e.g.
#                              GRADLE_ARGS='--offline --max-workers=2'
#   GD_GO_TMPDIR               short TMPDIR for Go tests (default /tmp/gazedrop-go-test)
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SKIP_GO=0; SKIP_WEB=0; SKIP_ANDROID=0; SKIP_SCRIPTS=0; KEEP_GOING=0

for arg in "$@"; do
  case "$arg" in
    --skip-go) SKIP_GO=1 ;;
    --skip-web) SKIP_WEB=1 ;;
    --skip-android) SKIP_ANDROID=1 ;;
    --skip-scripts) SKIP_SCRIPTS=1 ;;
    --keep-going) KEEP_GOING=1 ;;
    --help|-h)
      grep '^#' "$0" | sed 's/^# \{0,1\}//'
      exit 0 ;;
    *) echo "run-all-checks: unknown argument: $arg" >&2; exit 2 ;;
  esac
done

# T45: pin JDK 21 for the Gradle build even when the ambient profile exports a
# different mise default (e.g. Temurin 25). The stable temurin-21 symlink is
# preferred; fall back to the versioned directory, then to an ambient JAVA_HOME.
PINNED_JAVA_HOME="$HOME/.local/share/mise/installs/java/temurin-21"
PINNED_JAVA_FALLBACK="$HOME/.local/share/mise/installs/java/temurin-21.0.13.1+2.0.LTS"
if [[ -x "$PINNED_JAVA_HOME/bin/java" ]]; then
  export JAVA_HOME="$PINNED_JAVA_HOME"
elif [[ -x "$PINNED_JAVA_FALLBACK/bin/java" ]]; then
  export JAVA_HOME="$PINNED_JAVA_FALLBACK"
elif [[ -n "${JAVA_HOME:-}" && -x "$JAVA_HOME/bin/java" ]]; then
  :
else
  export JAVA_HOME="$PINNED_JAVA_HOME"
fi
export ANDROID_HOME="${ANDROID_HOME:-$HOME/Library/Android/sdk}"
export PATH="$JAVA_HOME/bin:$PATH"

STAGE_FAILED=()
run_stage() {
  local name="$1"; shift
  echo
  echo "==================================================================="
  echo "== STAGE: $name"
  echo "==================================================================="
  if "$@"; then
    echo "== STAGE OK: $name"
  else
    echo "== STAGE FAILED: $name" >&2
    STAGE_FAILED+=("$name")
    if [[ "$KEEP_GOING" != "1" ]]; then
      echo "run-all-checks: stopping at first failure (use --keep-going to run all)." >&2
      exit 1
    fi
  fi
}

# 1. Toolchain ----------------------------------------------------------------
run_stage "toolchain" bash "$ROOT_DIR/scripts/check-toolchain.sh"

# 2. Repository Python scripts + hygiene --------------------------------------
if [[ "$SKIP_SCRIPTS" != "1" ]]; then
  run_stage "scripts-tests" bash -c "cd '$ROOT_DIR' && python3 -m unittest discover -s scripts/tests"
  run_stage "zero-leak-audit" python3 "$ROOT_DIR/scripts/zero-leak-audit.py"
else
  echo "== SKIP scripts stage"
fi

# 3. Go -----------------------------------------------------------------------
if [[ "$SKIP_GO" != "1" ]]; then
  GO_TMP="${GD_GO_TMPDIR:-/tmp/gazedrop-go-test}"
  mkdir -p "$GO_TMP"
  run_stage "go-vet-and-race-tests" bash -c \
    "cd '$ROOT_DIR/daemon' && TMPDIR='$GO_TMP' go vet ./... && TMPDIR='$GO_TMP' go test -race -count=1 ./..."
else
  echo "== SKIP go stage"
fi

# 4. Web ----------------------------------------------------------------------
if [[ "$SKIP_WEB" != "1" ]]; then
  if [[ ! -d "$ROOT_DIR/web/node_modules" ]]; then
    echo "run-all-checks: web/node_modules missing; symlink from the main checkout or run npm ci." >&2
    exit 1
  fi
  run_stage "web-typecheck-test-build" bash -c \
    "cd '$ROOT_DIR/web' && npm run typecheck && npm test && npm run build"
else
  echo "== SKIP web stage"
fi

# 5. Android ------------------------------------------------------------------
if [[ "$SKIP_ANDROID" != "1" ]]; then
  GRADLE_ARGS="${GRADLE_ARGS:-}"
  run_stage "android-signing-status" bash -c \
    "cd '$ROOT_DIR/android' && ./gradlew releaseSigningStatus --no-daemon $GRADLE_ARGS"
  run_stage "android-unit-lint-debug" bash -c \
    "cd '$ROOT_DIR/android' && ./gradlew testDebugUnitTest lintDebug assembleDebug --no-daemon $GRADLE_ARGS"
else
  echo "== SKIP android stage"
fi

echo
echo "==================================================================="
if [[ "${#STAGE_FAILED[@]}" -eq 0 ]]; then
  echo "ALL CHECKS PASSED for GazeDrop XR ($(date -u +%Y-%m-%dT%H:%M:%SZ))"
  echo "  JAVA_HOME=$JAVA_HOME"
  echo "  ANDROID_HOME=$ANDROID_HOME"
  exit 0
fi
echo "GATE FINISHED WITH FAILURES: ${STAGE_FAILED[*]}" >&2
exit 1
