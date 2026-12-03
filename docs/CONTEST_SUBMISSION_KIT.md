# GazeDrop XR — PICO Vibe Lab & Space Program 2026 Submission Kit

> **CN Vibe Lab Prefix / 中国区参赛标题前缀**: `【PICO Space Program 参赛作品】GazeDrop XR —「面壁者 vs 三体人」眼神互传、歧路司万物扫描与 AI Agent 意念互通`  
> **Global Devpost Track**: Android Track (Kotlin Spatial Compose 6.3.4) · *Best Agentic Workflow* · *Most Viral on Social*  
> **Repository**: `https://github.com/Boulea7/gazedrop-xr` (MIT License, Open-Source Protocol + Go Daemon + MCP Server)

---

## 1. README Showcase Badges

```markdown
[![License: MIT](https://img.shields.io/badge/License-MIT-00f0ff.svg)](LICENSE)
[![PICO OS 6](https://img.shields.io/badge/PICO%20OS%206-Spatial%20Compose%206.3.4-f59e0b.svg)](android/vibelab.yaml)
[![MCP Ready](https://img.shields.io/badge/gazedropd-Go%201.24%20%2B%20MCP%20Server-10b981.svg)](skills/gazedrop/SKILL.md)
[![PXRC-Package-R1001](https://img.shields.io/badge/PXRC--R1001-3--Layer%201024px%20Icon-22c55e.svg)](android/app/src/main/res/drawable/)
[![Android 16 16KB ELF](https://img.shields.io/badge/Android%2016-arm64--v8a%20%7C%2016KB%20ELF-6366f1.svg)](android/app/build.gradle.kts)
[![PICO Space Program 2026](https://img.shields.io/badge/PICO%20Space%20Program-2026%20Ready-ec4899.svg)](docs/CONTEST_SUBMISSION_KIT.md)
```

---

## 2. Award Rubric Alignment (CN 100-Pt + Global 4×25%)

| Criterion | GazeDrop XR Implementation |
| :--- | :--- |
| **Breakthrough Spatial Concept** | Solves PICO Space Pro's missing cross-device/cross-app drag-and-drop AND brings two iconic sci-fi fantasies to life: **Trisolaran Mutual-Gaze Agent Telepathy** ("不戴 Space Pro 的是面壁者，戴上 Space Pro 的是三体人") + **Kiroshi Optical World/Object Scanner** ("歧路司万物扫描"). |
| **Cryptographic Trust & Explicit Consent** | Ephemeral **X25519 ECDH** handshake generates an identical **4-symbol Cyber-Sigil** (`◈ ⬡ △ ⌘`) on both peers; incoming files/capsules ALWAYS pause in memory behind a floating **`+40dp Z` Holographic Consent Gate** (`[保存文件/上下文]` / `[派发给我的 Agent]` / `[拒绝]`) with dual-sided 14-family secret redaction — zero silent remote execution. |
| **Multi-Window & Real Hardware** | Primary `GazeDropRadarDeck` + detached **`GazeDropCapsuleWindow`** for side-by-side `.agctx.json` diff/file/scan dossier review + `GazeDropSophonStage` MR optical scanner; supports eye+pinch, bare hands, and 6DoF Space Controller triggers/haptics + `OnBackInvokedCallback`. |
| **Agentic Ecosystem Value** | Ships a zero-dep Go daemon (`gazedropd :9499`), CLI (`gazedrop pack/send`), built-in stdio **MCP server (`gazedrop mcp`, 6 tools incl. `gazedrop_scan_analyze`)**, RFC-grade `docs/PROTOCOL.md`, and turnkey `skills/gazedrop/SKILL.md`. |
| **Package & Release Hygiene** | `arm64-v8a`, 16 KB ELF aligned (`PT_LOAD 0x4000`, `ZIP_STORED`), `PXRC-Package-R1001` 3-layer `1024×1024` icon (`layer_0` `minAlpha == 255`), official `android/vibelab.yaml`, `spatial-lint --strict` 0/0, zero-leak audited. |

---

## 3. `<3 Min` Real On-Headset Demo Shotlist (`02:45` Total)

| Timecode | Segment | Exact On-Headset Action & Narration |
| :---: | :--- | :--- |
| **`0:00 – 0:15`** | **Spatial Wonder Hook** | Open GazeDrop XR on Space Pro: Kiroshi/Sophon LAN Peer Radar immediately surfaces real nearby Mac & Space Pro nodes with live `Claude Code` / `Codex` / `Antigravity` / `Persona` / `Buffin` badges. Lock onto a peer (`1.0s` Kiroshi ring) -> identical 4-symbol Cyber-Sigil (`○ ▽ ❖ ⌘`) + luminous Sophon arc light up -> pinch-beam a file & `.agctx.json` context capsule. |
| **`0:15 – 0:45`** | **Kiroshi Optical World Scanner** | Toggle **歧路司万物扫描** -> look at a physical desk object/screen -> trigger scan -> live 2077 Kiroshi Dossier card floats beside the object with real vision/metadata specs + 1-pinch **"投送给好友 / 发给我的 Agent"**. |
| **`0:45 – 1:45`** | **Consent Gate & Multi-Window Agent Handoff** | Show the receiving **`+40dp Z` Holographic Consent Gate** hovering cleanly in front -> open detached **`GazeDropCapsuleWindow`** to inspect the redacted diff/file side-by-side -> tap `[派发给我的 Agent]` -> show verified dispatch receipt & SHA-256 checksum. |
| **`1:45 – 2:20`** | **Protocol, Redaction & MCP** | Show the mDNS `_gazedrop._tcp` + X25519 + `gazedrop mcp` Mermaid architecture, adversarial `go test -race ./...` security tests, and `spatial-lint --strict` 0/0 pass. |
| **`2:20 – 2:45`** | **1-Command Setup & Closing** | Show `./scripts/gazedrop-up.sh` + `gazedrop mcp` + Space Pro APK launch; close with MIT open-source invitation. |

---

## 4. Vibe Lab Media & Verification Asset Checklist

- [x] `PXRC-Package-R1001` 3-layer `1024×1024` icon (`icon_3d_layer_0/1/2.png` + `icon_3d_sdf_0/1/2.png`, `layer_0` `minAlpha == 255`)
- [x] `2560×1440` Wide Showcase Banner (`android/assets/banner-wide-2560x1440.png`) derived from verified real on-headset capture (`spacepro system preflight` PASS)
- [x] `1024×1024` Square Showcase Banner (`android/assets/banner-square-1024x1024.png`) derived from verified real on-headset capture (`spacepro system preflight` PASS)
- [x] Real on-headset privacy-scrubbed VR demo MP4 (`gazedrop-xr-showcase.mp4`, `1920×1080 @ 30fps`) attached to GitHub Release `v0.1.0` + `<1.8 MB` animated WebP preview (`docs/media/gazedrop-xr-preview.webp`) embedded in `README.md`
- [x] `spacepro system preflight` (5/5 OK), `spatial-lint --strict` (41 files, 0/0), & zero-leak privacy audit passed
