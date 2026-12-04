---
name: gazedrop
description: Enable consent-first LAN peer-to-peer file, screenshot, and AI Agent Context Capsule relay between Macs and PICO Space Pro headsets via `gazedropd`, the `gazedrop` CLI, and `gazedrop mcp`. Use when the user wants to discover nearby Macs/Space Pro peers, beam files or screenshots, pack and send an Agent Context Capsule (`.agctx.json`), inspect inbound GazeDrop requests, or set up GazeDrop XR in one command.
---

# GazeDrop XR — Relay Peer-to-Peer File & Agent Context Beaming

> 对视即锁、隔空闪传：文件、扫描档案与 Agent 上下文在设备之间直接接力。  
> Look-to-lock LAN AirDrop, OptiScan object scanning & consent-gated Agent Context Capsule relay for **PICO Space Pro** (`dev.gazedrop.xr`) + **macOS / Linux / Windows** (`gazedropd :9499`).

## One-Command Bootstrap (Claude Code / Codex / Antigravity)

Run this once on the user's Mac/Linux workstation to build the daemon/CLI, start `gazedropd` on `:9499`, and expose it to a connected PICO Space Pro over wireless/USB ADB reverse:

```bash
# 1. Build gazedropd + gazedrop (from repo root)
make build-daemon

# 2. Launch gazedropd in the background (advertises _gazedrop._tcp.local. on :9499)
nohup ./daemon/bin/gazedropd --listen :9499 </dev/null >/tmp/gazedropd.log 2>&1 &

# 3. Verify daemon health & auto-detected local AI agents
curl -sf http://127.0.0.1:9499/api/v1/health && echo
curl -sf http://127.0.0.1:9499/api/v1/self && echo

# 4. Tunnel :9499 to PICO Space Pro (prefer wireless 127.0.0.1:15555 if active; do NOT overwrite wireless with USB!)
if adb devices | grep -q "127.0.0.1:15555"; then
  adb -s 127.0.0.1:15555 reverse tcp:9499 tcp:9499
elif adb devices | awk 'NR>1 && $2=="device" {found=1} END{exit !found}'; then
  adb reverse tcp:9499 tcp:9499
fi
```

## Register `gazedrop mcp` (1 Command)

### Claude Code
```bash
claude mcp add gazedrop -- /path/to/gazedrop-xr/daemon/bin/gazedrop mcp
```

### Codex / Antigravity (`mcp_config.json`)
```json
{
  "mcpServers": {
    "gazedrop": {
      "command": "/path/to/gazedrop-xr/daemon/bin/gazedrop",
      "args": ["mcp"],
      "env": {
        "GAZEDROP_URL": "http://127.0.0.1:9499"
      }
    }
  }
}
```

*(Replace `/path/to/gazedrop-xr` with the local checkout path where `daemon/bin/gazedrop` was built.)*

## MCP Tool Contract

Once `gazedrop mcp` is registered, prefer calling its structured tools directly:

1. **`gazedrop_list_peers`** `[Read-only]` — Lists discovered LAN & loopback peers with `peer_id`, `display_name`, `device_kind`, `active_agents`, `active_repo`/`active_branch`, `locked`, and `sigil`.
2. **`gazedrop_send_file`** `[Write — ask user if peer/file is ambiguous]` — Establishes X25519 Gaze-Lock (if not yet locked) and streams a local file/screenshot with SHA-256 verification.
3. **`gazedrop_send_context`** `[Write — ask user before beaming]` — Packs a secret-redacted `.agctx.json` Context Capsule from the workspace (`cwd`, summary, key files, prompt intent) and beams it to the peer's Consent Gate.
4. **`gazedrop_inbox_list`** `[Read-only]` — Lists inbound files and Context Capsules (`pending_approval`, `saved`, `dispatched`, `rejected`).
5. **`gazedrop_approve_dispatch`** `[Write — requires explicit user approval]` — Saves an inbound file/capsule, dispatches a capsule to a chosen local agent (`claude-code`, `codex`, `antigravity`, `persona`, `buffin`) with real receipt tracking, or rejects it.
6. **`gazedrop_scan_analyze`** `[Read-only]` — Runs OptiScan Optical Object/World Scanner analysis (`POST /api/v1/scan/analyze`) via local Ollama/MLX VLM, configured Vision API, or local image/EXIF/QR inspection.

## CLI Quick Reference (`gazedrop`)

```bash
# Check local daemon status & auto-detected AI agents
gazedrop status

# Discover nearby Macs and PICO Space Pro headsets
gazedrop peers

# Establish X25519 Gaze-Lock and print the 4-symbol Cyber-Sigil
gazedrop lock --to <peer_id>

# Pack a redacted Context Capsule for the current Git workspace
gazedrop pack --cwd . --intent "Review handshake expiry and run Android tests"

# Beam a file, screenshot, or clipboard snippet to a peer
gazedrop send ./screenshot.png --to <peer_id>
gazedrop send --clipboard --to <peer_id>

# Pack and beam a Context Capsule to a peer's Consent Gate
gazedrop beam-context --to <peer_id> --cwd . --intent "Continue PR review"

# Inspect inbound Consent Gate items
gazedrop inbox --pending

# Approve or reject an inbound item (only after explicit user confirmation)
gazedrop approve <item_id>
gazedrop approve <item_id> --dispatch --agent claude-code
gazedrop reject <item_id> --reason "Not expected"

# Run OptiScan optical world/object analysis on an image or FOV capture
gazedrop scan ./capture.png --hint "workstation monitor" --locale zh-CN

# Stream real-time WebSocket events
gazedrop watch

# Run the stdio MCP server
gazedrop mcp
```

## Hard Safety Guardrails

1. **Explicit Consent Gate Only:** NEVER auto-approve or auto-dispatch inbound Context Capsules from another peer without explicit confirmation from the local user. Always show the sender name, 4-symbol Cyber-Sigil (`◈ ⬡ △ ⌘`), repo/branch summary, and `prompt_intent` first.
2. **Verify Cyber-Sigil:** Before sending sensitive source context to a new LAN peer, confirm the 4-symbol Cyber-Sigil matches on both endpoints.
3. **Zero Secret Leakage:** Never pack or send `.env` files, private keys, API tokens, cookies, credentials, or confidential company/enterprise materials to personal/external peers. Inspect the packed capsule summary before beaming.
4. **Wireless ADB Tunnel Hygiene:** On setups with a persistent wireless PICO Space Pro bridge (`127.0.0.1:15555`), always target `-s 127.0.0.1:15555` for `adb reverse tcp:9499 tcp:9499` instead of running bare USB `adb reverse` which can disrupt active wireless port mappings.
5. **100% Local LAN:** GazeDrop XR uses zero cloud relays. If a peer is missing on LAN, verify both devices are on the same Wi-Fi/subnet (mDNS `_gazedrop._tcp.local.`) or connected via `adb reverse tcp:9499 tcp:9499`.
