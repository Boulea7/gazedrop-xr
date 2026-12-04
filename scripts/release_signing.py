#!/usr/bin/env python3
"""Android release-signature verification helpers for GazeDrop XR (T08).

The module is intentionally dependency-free so the same code is unit-tested by
``scripts/tests/test_release_signing.py`` and invoked through
``scripts/verify-release-signature.sh`` in CI and by the release owner.
"""

from __future__ import annotations

import argparse
import os
import pathlib
import re
import shutil
import subprocess
import sys
from dataclasses import dataclass

CERT_DN_RE = re.compile(r"certificate DN:\s*(?P<dn>.+?)\s*$", re.IGNORECASE | re.MULTILINE)
DEBUG_DN_RE = re.compile(r"(?:^|,\s*)CN\s*=\s*Android Debug", re.IGNORECASE)


@dataclass(frozen=True)
class CertReport:
    certificate_dns: tuple[str, ...]
    debug_cert_indexes: tuple[int, ...]

    @property
    def has_debug_certificate(self) -> bool:
        return bool(self.debug_cert_indexes)


def is_android_debug_certificate(dn: str) -> bool:
    """Return True for the well-known Android debug signing certificate DN."""
    return bool(DEBUG_DN_RE.search(dn or ""))


def parse_apksigner_output(output: str) -> CertReport:
    """Extract signer certificate DNs from ``apksigner verify --print-certs``."""
    dns = tuple(m.group("dn").strip() for m in CERT_DN_RE.finditer(output or ""))
    debug_indexes = tuple(i for i, dn in enumerate(dns) if is_android_debug_certificate(dn))
    return CertReport(certificate_dns=dns, debug_cert_indexes=debug_indexes)


def find_apksigner(android_home: str | pathlib.Path | None = None) -> pathlib.Path | None:
    """Locate apksigner under ANDROID_HOME/build-tools or on PATH."""
    home = pathlib.Path(android_home or os.environ.get("ANDROID_HOME") or os.environ.get("ANDROID_SDK_ROOT") or "")
    if str(home):
        build_tools = home / "build-tools"
        if build_tools.is_dir():
            candidates = [p / "apksigner" for p in build_tools.iterdir() if (p / "apksigner").is_file()]
            if candidates:
                def version_key(path: pathlib.Path) -> tuple[int, ...]:
                    parts = re.findall(r"\d+", path.parent.name)
                    return tuple(int(x) for x in parts) or (0,)

                return sorted(candidates, key=version_key, reverse=True)[0]
    on_path = shutil.which("apksigner")
    return pathlib.Path(on_path) if on_path else None


def verify_apk(apk_path: str | pathlib.Path, *, require_non_debug: bool = False,
               android_home: str | pathlib.Path | None = None) -> int:
    apk = pathlib.Path(apk_path)
    if not apk.is_file():
        print(f"ERROR: APK not found: {apk}", file=sys.stderr)
        return 3

    apksigner = find_apksigner(android_home)
    if apksigner is None:
        print(
            "ERROR: apksigner not found. Set ANDROID_HOME (e.g. "
            "$HOME/Library/Android/sdk) or install Android SDK build-tools.",
            file=sys.stderr,
        )
        return 3

    cmd = [str(apksigner), "verify", "--verbose", "--print-certs", str(apk)]
    print(f"$ {' '.join(cmd)}")
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=180)
    output = (proc.stdout or "") + (proc.stderr or "")
    print(output.strip())

    if proc.returncode != 0:
        print(f"SIGNATURE INVALID: apksigner exited {proc.returncode} for {apk}", file=sys.stderr)
        return 1

    report = parse_apksigner_output(output)
    if not report.certificate_dns:
        print("ERROR: apksigner reported no certificate DN; cannot classify signer.", file=sys.stderr)
        return 1

    for index, dn in enumerate(report.certificate_dns):
        kind = "ANDROID DEBUG (not store-ready)" if index in report.debug_cert_indexes else "release/other"
        print(f"Signer #{index + 1}: {dn}  [{kind}]")

    if require_non_debug and report.has_debug_certificate:
        print(
            "FAIL: APK is signed with the Android debug certificate. Configure the "
            "production keystore (android/keystore.properties or GAZEDROP_KEYSTORE_* "
            "env) and rebuild the release APK.",
            file=sys.stderr,
        )
        return 2

    print(f"OK: {apk.name} signature verified"
          + ("; all signers are non-debug." if require_non_debug else "."))
    return 0


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Verify a GazeDrop Android APK signature.")
    sub = parser.add_subparsers(dest="command", required=True)

    verify = sub.add_parser("verify-apk", help="Run apksigner and classify the signer certificate.")
    verify.add_argument("apk", help="Path to the APK file.")
    verify.add_argument("--require-non-debug", action="store_true",
                        help="Fail if any signer certificate is the Android debug cert.")
    verify.add_argument("--android-home", default=None, help="Override ANDROID_HOME.")

    args = parser.parse_args(argv)
    if args.command == "verify-apk":
        return verify_apk(args.apk, require_non_debug=args.require_non_debug,
                          android_home=args.android_home)
    parser.error(f"unknown command: {args.command}")
    return 2


if __name__ == "__main__":
    sys.exit(main())
