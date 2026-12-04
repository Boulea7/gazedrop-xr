#!/usr/bin/env bash
# Toolchain checker for GazeDrop XR (T45).
# Verifies the pinned local toolchain used by the repository gates and prints a
# readable table. Exits non-zero when a required tool is missing or the JDK
# major version is not 21 (the version used by CI and the Gradle build).
#
# Environment overrides:
#   JAVA_HOME          JDK root (default: mise temurin-21, then PATH java)
#   ANDROID_HOME       Android SDK root (default: $HOME/Library/Android/sdk)
#   GO_BIN / NODE_BIN  explicit binaries (default: PATH lookup)
set -uo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FAILURES=0
WARNINGS=0

# Colors are disabled when output is not a TTY.
if [[ -t 1 ]]; then
  C_OK=$'\033[32m'; C_WARN=$'\033[33m'; C_FAIL=$'\033[31m'; C_RESET=$'\033[0m'
else
  C_OK=""; C_WARN=""; C_FAIL=""; C_RESET=""
fi

record() { # status(OK|WARN|FAIL) tool required found note
  local status="$1" tool="$2" required="$3" found="$4" note="${5:-}"
  local color="$C_OK"
  case "$status" in
    WARN) color="$C_WARN"; WARNINGS=$((WARNINGS + 1)) ;;
    FAIL) color="$C_FAIL"; FAILURES=$((FAILURES + 1)) ;;
  esac
  printf '%s[%s]%s %-14s required: %-22s found: %s %s\n' \
    "$color" "$status" "$C_RESET" "$tool" "$required" "$found" "$note"
}

version_of_java() {
  local java_bin="$1"
  "$java_bin" -version 2>&1 | awk -F '"' '/version/ {print $2; exit}'
}

major_version() {
  local v="$1"
  # Strip leading non-digits and take the first numeric component; handle
  # "1.8.0" legacy and "21.0.13" modern schemes.
  v="${v#v}"
  local first="${v%%.*}"
  if [[ "$first" == "1" ]]; then
    local rest="${v#1.}"
    printf '%s' "${rest%%.*}"
  else
    printf '%s' "$first"
  fi
}

echo "GazeDrop XR toolchain check (repo: $ROOT_DIR)"
echo "---------------------------------------------"

# --- JDK 21 (required) -------------------------------------------------------
JAVA_BIN=""
if [[ -n "${JAVA_HOME:-}" && -x "$JAVA_HOME/bin/java" ]]; then
  JAVA_BIN="$JAVA_HOME/bin/java"
elif [[ -x "$HOME/.local/share/mise/installs/java/temurin-21/bin/java" ]]; then
  JAVA_BIN="$HOME/.local/share/mise/installs/java/temurin-21/bin/java"
elif command -v java >/dev/null 2>&1; then
  JAVA_BIN="$(command -v java)"
fi
if [[ -n "$JAVA_BIN" ]]; then
  JAVA_VERSION="$(version_of_java "$JAVA_BIN" || true)"
  JAVA_MAJOR="$(major_version "$JAVA_VERSION")"
  if [[ "$JAVA_MAJOR" == "21" ]]; then
    record OK "JDK" "temurin 21" "$JAVA_VERSION ($JAVA_BIN)"
  else
    record FAIL "JDK" "major 21" "$JAVA_VERSION" "set JAVA_HOME to a Temurin 21 install"
  fi
else
  record FAIL "JDK" "JDK 21" "not found" "install via mise: mise install java/temurin-21"
fi

# --- Go (minimum from daemon/go.mod) -----------------------------------------
GO_BIN="${GO_BIN:-$(command -v go || true)}"
GO_REQUIRED="1.22"
if [[ -f "$ROOT_DIR/daemon/go.mod" ]]; then
  GO_REQUIRED="$(awk '/^go / {print $2; exit}' "$ROOT_DIR/daemon/go.mod")"
fi
if [[ -n "$GO_BIN" && -x "$GO_BIN" ]]; then
  GO_VERSION="$("$GO_BIN" version 2>/dev/null | awk '{print $3}' | sed 's/^go//')"
  GO_MAJOR_MINOR="$(printf '%s' "$GO_VERSION" | awk -F. '{print $1"."$2}')"
  if [[ "$(printf '%s\n%s\n' "$GO_REQUIRED" "$GO_MAJOR_MINOR" | sort -V | head -n1)" == "$GO_REQUIRED" && "$GO_MAJOR_MINOR" != "$GO_REQUIRED" ]]; then
    record OK "Go" ">= $GO_REQUIRED (go.mod)" "$GO_VERSION"
  elif [[ "$GO_MAJOR_MINOR" == "$GO_REQUIRED" ]]; then
    record OK "Go" "== $GO_REQUIRED (go.mod)" "$GO_VERSION"
  else
    record WARN "Go" ">= $GO_REQUIRED (go.mod)" "$GO_VERSION" "newer toolchain recommended"
  fi
else
  record FAIL "Go" "go $GO_REQUIRED+" "not found" "install Go or activate mise"
fi

# --- Node.js (Vite 6 requires Node 20+; CI pins 22) --------------------------
NODE_BIN="${NODE_BIN:-$(command -v node || true)}"
if [[ -n "$NODE_BIN" && -x "$NODE_BIN" ]]; then
  NODE_VERSION="$("$NODE_BIN" --version 2>/dev/null | sed 's/^v//')"
  NODE_MAJOR="${NODE_VERSION%%.*}"
  if [[ "$NODE_MAJOR" -ge 20 ]]; then
    note=""
    [[ "$NODE_MAJOR" != "22" ]] && note="CI uses Node 22; local newer is usually fine"
    record OK "Node" ">= 20 (CI: 22)" "v$NODE_VERSION" "$note"
  else
    record FAIL "Node" ">= 20" "v$NODE_VERSION" "upgrade Node for Vite 6"
  fi
  NPM_BIN="$(command -v npm || true)"
  if [[ -n "$NPM_BIN" ]]; then
    record OK "npm" "bundled with Node" "$(npm --version 2>/dev/null || echo unknown)"
  else
    record WARN "npm" "on PATH" "not found" "web gates need npm"
  fi
else
  record FAIL "Node" ">= 20" "not found" "install Node 22 via mise"
fi

# --- Python 3 (script tests + zero-leak audit) -------------------------------
PYTHON_BIN="$(command -v python3 || true)"
if [[ -n "$PYTHON_BIN" ]]; then
  PY_VERSION="$("$PYTHON_BIN" --version 2>&1 | awk '{print $2}')"
  PY_MAJOR="${PY_VERSION%%.*}"; PY_MINOR="$(printf '%s' "$PY_VERSION" | awk -F. '{print $2}')"
  if [[ "$PY_MAJOR" -gt 3 || ( "$PY_MAJOR" == "3" && "$PY_MINOR" -ge 9 ) ]]; then
    record OK "Python" ">= 3.9" "$PY_VERSION"
  else
    record FAIL "Python" ">= 3.9" "$PY_VERSION"
  fi
else
  record FAIL "Python" "python3" "not found"
fi

# --- Android SDK --------------------------------------------------------------
ANDROID_SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-$HOME/Library/Android/sdk}}"
if [[ -d "$ANDROID_SDK" ]]; then
  record OK "ANDROID_HOME" "SDK root" "$ANDROID_SDK"
  for component in "platforms/android-35" "build-tools/35.0.0"; do
    if [[ -e "$ANDROID_SDK/$component" ]]; then
      record OK "Android SDK" "$component" "present"
    else
      record WARN "Android SDK" "$component" "missing" \
        "install via sdkmanager \"$component\" (CI installs it)"
    fi
  done
  if [[ -x "$ANDROID_SDK/platform-tools/adb" ]] || command -v adb >/dev/null 2>&1; then
    record OK "adb" "platform-tools" "available"
  else
    record WARN "adb" "platform-tools" "not found" "only needed for device acceptance (T12)"
  fi
else
  record FAIL "ANDROID_HOME" "Android SDK root" "$ANDROID_SDK" \
    "set ANDROID_HOME or install the SDK to $HOME/Library/Android/sdk"
fi

# --- Web dependencies ---------------------------------------------------------
if [[ -d "$ROOT_DIR/web/node_modules" ]]; then
  record OK "web/node_modules" "installed" "present"
else
  record WARN "web/node_modules" "installed or symlinked" "missing" \
    "symlink from the main checkout or run npm ci in web/"
fi

echo "---------------------------------------------"
if [[ "$FAILURES" -gt 0 ]]; then
  echo "TOOLCHAIN CHECK FAILED: $FAILURES required problem(s), $WARNINGS warning(s)." >&2
  exit 1
fi
echo "TOOLCHAIN CHECK OK: 0 failures, $WARNINGS warning(s)."
exit 0
