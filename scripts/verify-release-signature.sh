#!/usr/bin/env bash
# Verify a GazeDrop Android APK signature and classify the signer certificate.
#
# Usage:
#   scripts/verify-release-signature.sh <app-release.apk> [--require-non-debug]
#
# With --require-non-debug the script exits non-zero when the APK is signed
# with the well-known Android debug certificate (the T08 release gate).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec python3 "${SCRIPT_DIR}/release_signing.py" verify-apk "$@"
