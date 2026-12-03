#!/usr/bin/env python3
"""Zero-leak security & public repo hygiene audit for GazeDrop XR."""

from __future__ import annotations

import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent

SKIP_DIRS = {
    ".git",
    ".gradle",
    "build",
    "dist",
    "node_modules",
    "bin",
    ".idea",
}

SKIP_EXTS = {
    ".png",
    ".jpg",
    ".jpeg",
    ".webp",
    ".gif",
    ".mp4",
    ".apk",
    ".aab",
    ".jar",
    ".keystore",
    ".so",
    ".ico",
    ".pdf",
    ".zip",
    ".gz",
    ".woff",
    ".woff2",
    ".ttf",
}

PATTERNS = [
    ("PEM private key", re.compile(r"-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----")),
    ("Anthropic API key", re.compile(r"\bsk-ant-[A-Za-z0-9_-]{16,}\b")),
    ("OpenAI API key", re.compile(r"\bsk-(?:proj-)?[A-Za-z0-9_-]{24,}\b")),
    ("GitHub PAT", re.compile(r"\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}\b")),
    ("GitHub fine-grained PAT", re.compile(r"\bgithub_pat_[A-Za-z0-9_]{22,}\b")),
    ("AWS Access Key ID", re.compile(r"\bAKIA[0-9A-Z]{16}\b")),
    ("Google API key", re.compile(r"\bAIza[0-9A-Za-z_-]{35}\b")),
    ("Slack token", re.compile(r"\bxox[baprs]-[A-Za-z0-9-]{10,}\b")),
    ("Personal macOS home path", re.compile(r"/Users/[A-Za-z0-9._-]+/Developer")),
]

# Zero allowlist exemptions: test fixtures construct synthetic tokens dynamically.
ALLOW_SECRET_TEST_PATHS: set[str] = set()


def should_skip(path: pathlib.Path) -> bool:
    for part in path.parts:
        if part in SKIP_DIRS:
            return True
    return path.suffix.lower() in SKIP_EXTS


def main() -> int:
    findings: list[str] = []
    scanned = 0

    for path in sorted(ROOT.rglob("*")):
        if not path.is_file():
            continue
        rel = path.relative_to(ROOT).as_posix()
        if should_skip(path.relative_to(ROOT)):
            continue
        if rel == "scripts/zero-leak-audit.py":
            continue
        try:
            text = path.read_text(encoding="utf-8", errors="strict")
        except (UnicodeDecodeError, OSError):
            continue
        scanned += 1
        for label, regex in PATTERNS:
            if rel in ALLOW_SECRET_TEST_PATHS and label != "Personal macOS home path":
                continue
            for idx, line in enumerate(text.splitlines(), start=1):
                if regex.search(line):
                    findings.append(f"{rel}:{idx}: {label}")

    if findings:
        print(f"AUDIT FAILED ({len(findings)} finding(s) across {scanned} files):")
        for item in findings:
            print(f"  - {item}")
        return 1

    print(f"AUDIT CLEAN: {scanned} files scanned, 0 leaks found.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
