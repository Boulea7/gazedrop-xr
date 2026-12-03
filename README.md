# GazeDrop XR

> **「不戴 PICO Space Pro 的是面壁者，戴上 Space Pro 的是三体人。」**  
> ***"Without PICO Space Pro, you're a Wallfacer. Put on Space Pro, and you're a Trisolaran."***

**Kiroshi Gaze-Lock LAN AirDrop & Trisolaran AI Agent Context Telepathy for PICO Space Pro (PICO OS 6 Spatial Compose + WebSpatial React 2.0 + Go Daemon & MCP)**  
**面向 PICO Space Pro（PICO OS 6 原生空间应用 + WebSpatial 2.0 + Go 守护进程与 MCP）的眼神锁定局域网隔空投送与 AI Agent 上下文意念互通引擎**

[![MIT License](https://img.shields.io/badge/License-MIT-00f0ff.svg)](LICENSE)
[![PICO OS 6](https://img.shields.io/badge/PICO%20OS%206-Spatial%20Compose%206.3.4-f59e0b.svg)](#pico-os-6-spatial-architecture)
[![WebSpatial 2.0](https://img.shields.io/badge/WebSpatial-React%202.0-38bdf8.svg)](#quickstart-mac--pico-space-pro)
[![Go Daemon & MCP](https://img.shields.io/badge/gazedropd-Go%20%2B%20MCP-10b981.svg)](#agent-skill--mcp-integration)
[![PXRC-Package-R1001](https://img.shields.io/badge/PXRC--R1001-3--Layer%201024px%20Icon-22c55e.svg)](android/app/src/main/res/drawable/)
[![Android 16 16KB ELF](https://img.shields.io/badge/Android%2016-arm64--v8a%20%7C%2016KB%20ELF-6366f1.svg)](android/app/build.gradle.kts)
[![PICO Space Program 2026](https://img.shields.io/badge/PICO%20Space%20Program-2026%20Ready-ec4899.svg)](docs/CONTEST_SUBMISSION_KIT.md)

[English](#english) | [中文说明](#中文说明) | [Protocol Spec](docs/PROTOCOL.md) | [Vibe Lab 参赛提审包](docs/CONTEST_SUBMISSION_KIT.md) | [Agent Skill](skills/gazedrop/SKILL.md)

---

## Real On-Headset VR / MR Demo · 实机空间演示

<!-- VR_DEMO_SHOWCASE_START -->
> **Real PICO Space Pro (`B3110` / PICO OS 6) spatial captures & interactive `1920×1080 @ 30fps` VR demo video (privacy-scrubbed)** — download the full H.264 showcase MP4, Release/Debug APKs, `gazedropd` daemon binaries, and Vibe Lab posters from [**GitHub Release `v0.1.0`**](https://github.com/Boulea7/gazedrop-xr/releases/tag/v0.1.0).  
> **PICO Space Pro 真实头显交互实录（已严格隐私脱敏）** — 完整高清实机 MP4、APK 与 `gazedropd` 守护进程请前往 [**GitHub Release `v0.1.0`**](https://github.com/Boulea7/gazedrop-xr/releases/tag/v0.1.0) 下载！

![GazeDrop XR — PICO Space Pro Real On-Headset VR Interactive Preview](docs/media/gazedrop-xr-preview.webp)

| X25519 对视锁与智子光弧 · Gaze-Lock & Neon Sophon Arc | `+40dp Z` 三体全息同意门禁 · Floating Holographic Consent Gate |
| :---: | :---: |
| ![GazeDrop XR X25519 Gaze-Lock and Sophon Arc](docs/media/gazedrop-xr-locked-poster.png) | ![GazeDrop XR +40dp Z Holographic Consent Gate](docs/media/gazedrop-xr-poster.png) |
| Kiroshi 局域网光学雷达自动发现本机 AI Agent、1.0s 对视触发 X25519 零信任四符文与智子能量弧 | 接收端浮出 `+40dp Z` 物理悬浮确认门，明确展示仓库 Diff 与意图，零静默执行 |

> **PICO Vibe Lab / Space Program 2026 提审素材**：宽幅海报 [`android/assets/banner-wide-2560x1440.png`](android/assets/banner-wide-2560x1440.png)（`2560×1440`）、方形海报 [`android/assets/banner-square-1024x1024.png`](android/assets/banner-square-1024x1024.png)（`1024×1024`）、`<3 min` 路演分镜与评审映射见 [`docs/CONTEST_SUBMISSION_KIT.md`](docs/CONTEST_SUBMISSION_KIT.md)。
<!-- VR_DEMO_SHOWCASE_END -->

---

<a id="english"></a>

## English

**GazeDrop XR** turns eye contact and spatial focus on a local network into an instant, cryptographically verified bridge for both **files** and **AI Agent Context Capsules** — with zero cloud relays and zero silent execution.

Two people wearing **PICO Space Pro** (or glancing toward a colleague's Mac/workstation on the same LAN) lock onto each other via a **1.0s Kiroshi Gaze-Lock Ring**, verify a matching **4-symbol Cyber-Sigil (`◈ ⬡ △ ⌘`)** derived from ephemeral X25519 ECDH, and pinch-beam a screenshot, build artifact, or structured **Agent Context Capsule (`.agctx.json`)**. On the receiving headset, a floating **`+40dp Z` Holographic Consent Gate** rises forward so the recipient can inspect the sender, sigil, Git diff summary, and prompt intent before choosing **Save**, **Dispatch to My Agent**, or **Reject**.

### Signature Experience

1. **Kiroshi / Sophon LAN Peer Radar (`1240×760dp` Translucent Cyber-Glass)**
   - Automatically discovers real LAN peers via mDNS (`_gazedrop._tcp.local.`) **and** the local Mac companion daemon (`127.0.0.1:9499` over wireless `adb reverse`).
   - Displays each peer's live avatar halo, device kind (`pico-space-pro` / `mac` / `linux` / `windows`), active Git repo/branch basename, and live detected AI Agent badges (`Claude Code`, `Codex`, `Antigravity`, `OpenLark`, `Persona`, `Buffin`).
2. **Look-to-Lock / Mutual Gaze Pairing ("对视一下，意念互通")**
   - Full Space MR Stage (`GazeDropSophonStage`) + Shared Space Radar Lock.
   - Gaze-dwell (1.0s Kiroshi Lock Ring) or tap triggers an ephemeral **X25519 ECDH** handshake and renders an identical **4-symbol Cyber-Sigil (`◈ ⬡ △ ⌘`)** on both ends for instant visual MITM verification.
3. **High-Speed LAN File, Screenshot & Context Capsule Beam**
   - Pick any local file, screenshot (`/sdcard/Pictures/`), clipboard image, or live workspace Context Capsule and pinch-beam it across a glowing **neon Sophon data-stream arc**.
   - Streams chunked payloads over LAN HTTP/WS with live MB/s throughput, **SHA-256 verification**, auto-save into `~/Downloads/GazeDrop/`, and native macOS notifications.
4. **Floating `+40dp Z` Holographic Consent Gate (Trisolaran Telepathy)**
   - Inbound files and `.agctx.json` Context Capsules NEVER auto-execute.
   - A translucent cyan/amber Holographic Consent Card elevates `+40dp` in Z-space showing sender identity, Cyber-Sigil, repo/diff stat, key files, and `prompt_intent` with explicit **`[Save File/Context]`**, **`[Dispatch to My Agent]`**, and **`[Reject]`** controls.
5. **Kiroshi Optical World & Object Scanner ("歧路司万物扫描")**
   - Aim your gaze or 6DoF Space Controller at any physical object, screen, device label, or QR code to capture an FOV frame (`POST /api/v1/scan/analyze`).
   - Floats a translucent Kiroshi Dossier card (entity name, specs, detected text, background summary) powered by local **Ollama / MLX VLM**, configured Vision APIs, or honest local EXIF/QR inspection (zero fabricated scans), with 1-pinch beaming to a locked peer or your own AI Agent.
6. **1-Command Agent Skill & Built-in MCP Server (`gazedrop mcp`)**
   - Any **Claude Code**, **Codex**, or **Antigravity** session can list peers, beam files, pack redacted Context Capsules (`gazedrop pack`), analyze optical scans (`gazedrop_scan_analyze`), and handle consent-gated dispatches directly via stdio MCP.
7. **Seamless Ecosystem Handoff**
   - Handles `gazedrop://beam?peer=...` deep links from [**NetSight MR**](https://github.com/Boulea7/netsight-mr) and integrates with [**pico-space-pro-kit**](https://github.com/Boulea7/pico-space-pro-kit) (`spacepro gazedrop`).

---

### Architecture

```mermaid
flowchart LR
  subgraph PeerA["Peer A — PICO Space Pro / Mac"]
    HUD_A["PICO OS 6 Spatial APK\n(Kiroshi Radar + Sophon Stage\n+ 1.0s Gaze-Lock Ring)"]
    WEB_A["WebSpatial React 2.0\nCompanion HUD"]
    AG_A["Local AI Agents\n(Claude Code / Codex /\nAntigravity / Persona / Buffin)"]
    D_A["gazedropd (:9499)\nGo Daemon + CLI + MCP"]
  end

  subgraph LAN["Zero-Cloud LAN Fabric (_gazedrop._tcp.local.)"]
    MDNS["mDNS Discovery\nSafe Identity Card\n(Active Agents + Repo Basename)"]
    ECDH["X25519 ECDH Handshake\nDeterministic 4-Symbol Cyber-Sigil\n(◈ ⬡ △ ⌘)"]
    BEAM["Chunked File Stream (SHA-256)\n& Redacted .agctx.json Capsule"]
  end

  subgraph PeerB["Peer B — Colleague Space Pro / Mac"]
    D_B["gazedropd (:9499)\nReceiver Engine & Inbox"]
    GATE["Floating +40dp Z\nHolographic Consent Gate\n(Save / Dispatch / Reject)"]
    AG_B["Receiver AI Agent\n(~/.gazedrop/inbox/ +\nExplicit Handoff)"]
  end

  HUD_A <-->|"127.0.0.1:9499 (adb reverse)\nor LAN HTTP + /ws"| D_A
  WEB_A <-->|"REST + /ws"| D_A
  AG_A <-->|"gazedrop mcp (stdio)"| D_A

  D_A <--> MDNS
  D_B <--> MDNS
  D_A <-->|"POST /api/v1/handshake/init + confirm"| ECDH
  ECDH <--> D_B
  D_A -->|"POST /api/v1/transfers/upload\nPOST /api/v1/capsules/receive"| BEAM
  BEAM --> D_B

  D_B -->|"WS inbox.pending_approval"| GATE
  GATE -->|"User Approves Dispatch"| AG_B
```

---

### Protocol Summary (Gaze-Lock + Context Capsule)

| Layer | Specification |
| :--- | :--- |
| **Discovery** | mDNS `_gazedrop._tcp.local.` (`v=1`, `id`, `name`, `kind`, `color`, `caps`, `agents`) + loopback `127.0.0.1:9499` + Space Pro optional LAN receiver `:9498` |
| **Handshake** | Ephemeral X25519 ECDH (`POST /api/v1/handshake/init` + `/confirm`, local shortcut `POST /api/v1/gaze/lock`) → HMAC-derived `session_token` |
| **Cyber-Sigil** | `HMAC-SHA256(shared, "gazedrop-v1:sigil:" \|\| initPub \|\| respPub \|\| nonceA \|\| nonceB)` → 4 symbols from 16-glyph palette (`◈ ⬡ △ ⌘ ...`) |
| **File Beam** | Streaming & chunked HTTP (`POST /api/v1/transfers/upload`, `/init` + `/chunk` + `/complete`) + live `/ws` `transfer.progress` + `X-GazeDrop-SHA256` verification → `~/Downloads/GazeDrop/` |
| **Context Capsule** | `.agctx.json` (`version: "1.0"`): `{ id, sender, repo_name, branch, git_diff_stat, summary, key_files, file_excerpts?, prompt_intent, target_agent?, redactions, timestamp }` |
| **Consent Gate** | All inbound capsules enter `pending_approval` → receiver explicitly calls `POST /api/v1/inbox/{id}/approve` (`save` / `dispatch`) or `/reject` |

See the full wire specification in [`docs/PROTOCOL.md`](docs/PROTOCOL.md).

---

### Quickstart: Mac + PICO Space Pro

#### 1. Start `gazedropd` on Your Mac (or Linux Workstation)

```bash
git clone https://github.com/Boulea7/gazedrop-xr.git
cd gazedrop-xr

# Build daemon/bin/gazedropd and daemon/bin/gazedrop
make build-daemon

# Launch the LAN discovery + transfer + consent daemon on :9499
./daemon/bin/gazedropd --listen :9499
```

Check your live Identity Card (including auto-detected running AI Agents):

```bash
./daemon/bin/gazedrop peers
curl -s http://127.0.0.1:9499/api/v1/self | python3 -m json.tool
```

#### 2. Install & Connect on PICO Space Pro (PICO OS 6)

```bash
# Build the 16 KB ELF-aligned arm64-v8a Spatial APK
cd android
./gradlew assembleDebug

# Install wirelessly (recommended) or over USB ADB
adb -s 127.0.0.1:15555 install -r -g app/build/outputs/apk/debug/app-debug.apk

# Expose your Mac's :9499 gazedropd directly into the headset
adb -s 127.0.0.1:15555 reverse tcp:9499 tcp:9499

# Launch GazeDrop XR
adb -s 127.0.0.1:15555 shell am start -n dev.gazedrop.xr/.platform.LaunchActivity
```

*(Using USB ADB? Omit `-s 127.0.0.1:15555` — note that if you already run a persistent wireless bridge on `127.0.0.1:15555`, always target it explicitly so USB `UsbFfs` does not clobber wireless reverse ports.)*

#### 3. Optional: Launch the WebSpatial React 2.0 Companion

```bash
cd web
npm install
npm run dev
```

Open `http://127.0.0.1:5179/` (connects directly to `http://127.0.0.1:9499`, supporting both Simplified Chinese `简体中文` and English).

---

### Agent Skill & MCP Integration

Let your **Claude Code**, **Codex**, or **Antigravity** agent discover LAN peers, pack redacted Context Capsules, and beam files/tasks in one command:

```bash
# Claude Code one-command MCP setup
claude mcp add gazedrop -- /path/to/gazedrop-xr/daemon/bin/gazedrop mcp
```

Or copy [`skills/gazedrop/SKILL.md`](skills/gazedrop/SKILL.md) into your Agent's skills directory (`~/.claude/skills/gazedrop/`, `~/.codex/skills/gazedrop/`, or `~/.agents/skills/gazedrop/`).

Exposed MCP tools:
- `gazedrop_list_peers`
- `gazedrop_send_file`
- `gazedrop_send_context`
- `gazedrop_inbox_list`
- `gazedrop_approve_dispatch`
- `gazedrop_scan_analyze`

---

### PICO OS 6 Spatial Architecture

- **Native PICO Spatial Compose (`com.pico.spatial:bom:6.3.4`)**: Multi-window architecture featuring `DefaultWindowContainer` (`1240×760dp`) Kiroshi Radar, detached secondary **`GazeDropCapsuleWindow`** for side-by-side Context Capsule diff/file/Kiroshi-scan inspection, Full Space MR `Stage` (`GazeDropSophonStage`), and `+40dp Z` Holographic Consent Card.
- **Multimodal Input & 6DoF Space Controllers**: Supports Eye Tracking + Pinch, **6DoF Space Controller** ray Lock/Scan/Beam (`ControllerTrackingProvider`), tactile **HyperSense haptic feedback** on lock & beam commit (zero hover buzz), and **`OnBackInvokedCallback`** (Y/B unlocks or dismisses modals cleanly instead of closing the app).
- **Bilingual Localization (`zh-CN` default on Chinese locales + `en`)**: Complete string localization and smooth spring/fade/elevation spatial animations.
- **PICO Store / Android 16 Compliance**: `arm64-v8a` only, `useLegacyPackaging = false`, verified **16 KB ELF page alignment** (`PT_LOAD` `p_align == 0x4000` & `zipalign -c -P 16 4`), **`PXRC-Package-R1001` 3-layer `1024×1024` spatial launcher icon** (`alpha == 255` opaque inscribed circle), `vibelab.yaml`, and `gazedrop://beam?peer=...` deep-link support.
- **Zero-Cloud Privacy**: All discovery, X25519 handshakes, file chunks, and `.agctx.json` Context Capsules stay strictly on your local network.

---

<a id="中文说明"></a>

## 中文说明

> **「不戴 PICO Space Pro 的是面壁者，戴上 Space Pro 的是三体人。」**

**GazeDrop XR** 是一款专为 **PICO Space Pro（PICO OS 6 / Android 16）** 与 **Mac / Linux / Windows** 打造的开源局域网空间投送与 **AI Agent 上下文意念互通**工具。全程 100% 局域网直连、零云端中转、零静默执行。

当两名同事在同一局域网内戴上 PICO Space Pro（或注视身边同事的 Mac / 头显），只需**对视凝视 1 秒**触发 Kiroshi 光学锁定环，双方通过临时 **X25519 ECDH** 协商出一致的 **4 符号光学印记（Cyber-Sigil，如 `◈ ⬡ △ ⌘`）**，即可捏合拖拽，将本机文件、截屏或结构化的 **Agent 上下文胶囊（`.agctx.json`）** 沿霓虹智子光束实时投送给对方。接收端眼前将向前浮起 **`+40dp Z` 全息同意门控卡片**，清晰展示发送者、印记、仓库与 Diff 摘要以及任务意图，由本人显式选择 **保存文件/上下文**、**派发给我的 Agent** 或 **拒绝**。

### 核心能力

1. **Kiroshi / 智子局域网节点雷达（`1240×760dp` 半透明暗色空间玻璃）**
   - 同时通过 Android `NsdManager`（mDNS `_gazedrop._tcp.local.`）与本机伴侣守护进程（`127.0.0.1:9499`，支持无线 `adb reverse`）实时发现局域网内的 Mac 与 PICO Space Pro 节点。
   - 即时展示对方设备类型、头像光环、当前 Git 仓库名与分支（绝不泄露文件内容或密钥），以及正在运行的 AI Agent 徽章（`Claude Code`、`Codex`、`Antigravity`、`OpenLark`、`Persona`、`Buffin`）。
2. **对视一下，意念互通（Look-to-Lock 眼神锁定配对）**
   - 支持共享空间雷达点击/凝视锁定与全空间 MR 舞台（`GazeDropSophonStage`）。
   - 1.0 秒 Kiroshi 锁定环触发临时 X25519 密钥协商，双方本地独立计算出完全一致的 4 符号 Cyber-Sigil（`◈ ⬡ △ ⌘`），肉眼核对即可防局域网中间人攻击。
3. **高速局域网文件、截屏与 Agent 上下文胶囊投送**
   - 支持本机文件、系统截屏、剪贴板图像，或直接从已连接的 Mac `gazedropd` 打包当前工作区上下文（`gazedrop pack`，自动脱敏潜在密钥）。
   - 分块流式传输，伴随实时 MB/s 智子光弧进度动画与 SHA-256 校验回执，自动保存至 `~/Downloads/GazeDrop/` 并触发 macOS 系统通知。
4. **`+40dp Z` 悬浮全息同意门控（三体式受控意念互通）**
   - 任何收到的文件或 `.agctx.json` 上下文胶囊都严格进入 `pending_approval` 状态，绝不静默执行。
   - 接收方在悬浮卡片上核对发送者、印记、代码变更摘要与 `prompt_intent` 后，一键点击 **`[保存文件/上下文]`**、**`[派发给我的 Agent]`** 或 **`[拒绝]`**。
5. **歧路司万物扫描（Kiroshi Optical World Scanner）**
   - 注视或用 6DoF 手柄指向现实中的物体、屏幕、设备铭牌或二维码即可捕获 FOV 画面并调用 `POST /api/v1/scan/analyze`，浮现 2077 风格 Kiroshi 情报档案卡片（规格参数、文本识别与背景说明）。
   - 自动优先接入本机 **Ollama / MLX 视觉大模型** → 可配置云端 Vision API → 本机图像/EXIF/二维码诚实检测回退（绝无伪造硬编码数据），支持一键将扫描结果投送给对视好友或自己的 AI Agent。
6. **多窗口协作与 6DoF 手柄支持**
   - 原生支持可分离的 **`GazeDropCapsuleWindow`** 副窗口进行代码 Diff、文件与扫描档案并排审阅；完整接入 6DoF 空间手柄射线锁定/扫描、HyperSense 触觉反馈（悬停零误震）与 Y/B 返回键拦截。
7. **一键启用 Agent Skill 与内置 MCP Server（`gazedrop mcp`）**
   - 配合 [`skills/gazedrop/SKILL.md`](skills/gazedrop/SKILL.md) 与内置 `gazedrop mcp`，Claude Code / Codex / Antigravity 用户一条命令即可获得局域网跨人跨设备文件、扫描情报与任务胶囊互通能力。
8. **生态联动**
   - 支持 `gazedrop://beam?peer=...` 深度链接，可从 [NetSight MR](https://github.com/Boulea7/netsight-mr) 光学扫描器一键跳转锁定投送，并与 [pico-space-pro-kit](https://github.com/Boulea7/pico-space-pro-kit) 的 `spacepro gazedrop` 命令深度整合。

### 快速开始（Mac + PICO Space Pro）

```bash
# 1. 克隆并构建 Go 守护进程与 CLI
git clone https://github.com/Boulea7/gazedrop-xr.git
cd gazedrop-xr
make build-daemon

# 2. 启动局域网守护进程（监听 :9499，广播 _gazedrop._tcp.local.）
./daemon/bin/gazedropd --listen :9499

# 3. 无线安装空间 APK 并映射 :9499 端口到 PICO Space Pro
(cd android && ./gradlew assembleDebug)
adb -s 127.0.0.1:15555 install -r -g android/app/build/outputs/apk/debug/app-debug.apk
adb -s 127.0.0.1:15555 reverse tcp:9499 tcp:9499
adb -s 127.0.0.1:15555 shell am start -n dev.gazedrop.xr/.platform.LaunchActivity

# 4. 一条命令为 Claude Code 注册 MCP（更多客户端见 skills/gazedrop/SKILL.md）
claude mcp add gazedrop -- "$(pwd)/daemon/bin/gazedrop" mcp
```

### 开源协议

本项目基于 [MIT License](LICENSE) 开源。
