# GazeDrop XR Wire Protocol & Security Specification (v1)

| Field | Value |
| :--- | :--- |
| **Specification ID** | `GAZEDROP-PROTO-1` |
| **Wire Protocol Version** | `1` (Daemon `v0.1.0`, Context Capsule Schema `1.0`, MCP `2024-11-05`) |
| **Canonical Schema** | [`proto/gazedrop.proto`](../proto/gazedrop.proto) |
| **mDNS Service Type** | `_gazedrop._tcp.local.` (RFC 6762 / RFC 6763) |
| **Default Ports** | `:9499` (`gazedropd` companion loopback & LAN P2P); `:9498` (PICO Space Pro optional P2P LAN receiver) |
| **Normative References** | RFC 2119, RFC 8174, RFC 3339, RFC 5737, RFC 6762, RFC 6763, RFC 7748, RFC 2104, FIPS 180-4 |

The key words **MUST**, **MUST NOT**, **REQUIRED**, **SHALL**, **SHALL NOT**, **SHOULD**, **SHOULD NOT**, **RECOMMENDED**, **MAY**, and **OPTIONAL** in this document are to be interpreted as described in BCP 14 (RFC 2119 and RFC 8174).

All example IPv4 addresses in this specification use RFC 5737 documentation blocks (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`). Implementations MUST NOT embed private user hostnames, credentials, or production IPs into protocol fixtures.

---

## 1. Architecture & Trust Boundaries

GazeDrop XR separates network traffic into two strictly enforced trust planes:

1. **LAN Peer-to-Peer Plane (`0.0.0.0:9499`, headset optional `:9498`)**:
   - Exposes public presence (`GET /api/v1/health`, `GET /api/v1/self`, `POST /api/v1/peers/announce`), ephemeral X25519 Gaze-Lock handshakes (`POST /api/v1/handshake/{init,confirm}`), verified file/clipboard uploads (`POST /api/v1/transfers/*`), and untrusted Context Capsule intake (`POST /api/v1/capsules/receive`).
   - The PICO Space Pro headset connects to a companion Mac/Linux/Windows `gazedropd` via `127.0.0.1:9499` (e.g., over USB or wireless `adb reverse tcp:9499 tcp:9499`) and MAY host an optional direct LAN receiver on `:9498` so it never collides with `adb reverse tcp:9499`.
2. **Local Control Plane (`127.0.0.1:9499` / `[::1]:9499`)**:
   - Governs sensitive host actions: peer topology & WebSocket telemetry (`GET /ws`, `GET /api/v1/peers`), initiating/revoking sessions, outbound file/clipboard/capsule beaming, workspace packing, **Inbox Consent Gate inspection & approval/rejection**, and **Kiroshi Optical Scan analysis**.
   - Every local-control endpoint requires a loopback connection and loopback Host. The daemon returns `403 Forbidden` to remote callers, including holders of the former control token. An SSH local forward can carry owner traffic to loopback.
   - A P2P X25519 `session_token` MUST NEVER grant access to local-control endpoints.

```mermaid
sequenceDiagram
    autonumber
    participant HUD as PICO Space Pro HUD (Loopback)
    participant A as Peer A gazedropd (:9499)
    participant B as Peer B gazedropd (:9499)
    participant Gate as Peer B Consent Gate (Local Control)

    Note over A,B: Phase 1 — mDNS Discovery (_gazedrop._tcp.local.) + /api/v1/self hydration
    HUD->>A: POST /api/v1/gaze/lock (peer_id or target_url)
    A->>B: POST /api/v1/handshake/init (ephemeral X25519 initPub, nonceA, ttl)
    B-->>A: 200 OK (respPub, nonceB, 4-symbol Cyber-Sigil, 8-hex sigil_fingerprint)
    Note over A,B: Both derive shared = X25519, sigil, fingerprint, session_token, confirm_proof
    A->>A: Verify resp.sigil == local.sigil AND resp.fingerprint == local.fingerprint
    A->>B: POST /api/v1/handshake/confirm (session_id, HMAC confirm_proof)
    B-->>A: 200 OK (status: "locked")

    Note over A,B: Phase 2 — Beam File or Redacted .agctx.json Context Capsule
    A->>A: PackWorkspace + SanitizeCapsule (scrub secrets, block sensitive files)
    A->>B: POST /api/v1/capsules/receive (X-GazeDrop-Session + Bearer session_token)
    B->>B: Constant-time token check + Re-run SanitizeCapsule
    B-->>A: 202 Accepted (InboxItem status: "pending_approval", zero disk writes)
    B-->>Gate: WS event "inbox.pending_approval" (renders +40dp Z Holographic Gate)

    Note over Gate,B: Phase 3 — Mandatory Explicit Receiver Consent
    Gate->>B: POST /api/v1/inbox/{id}/approve {action: "save"|"dispatch", target_agent}
    B->>B: Write 0600 ~/.gazedrop/inbox/{id}.agctx.json (+ .handoff.md & .receipt.json)
    B-->>Gate: 200 OK (status: "saved" | "dispatched")
```

### CORS & Cleartext Transport Guardrails

- **Daemon CORS allowlist**: `gazedropd` MUST only reflect `Access-Control-Allow-Origin` for HTTP, HTTPS or Capacitor origins with an exact loopback host. It rejects other browser origins before handling the request.
- **Client LAN Host Guard**: Mobile/XR clients (e.g., `LanHostGuard` on PICO OS 6) MUST restrict cleartext `http://` and `ws://` requests to loopback (`127.0.0.1`, `::1`, `localhost`), `.local` mDNS names, RFC 1918 private IPv4 (`10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16`), link-local IPv6 (`fe80::/10`), and ULA IPv6 (`fc00::/7`), rejecting public IPs and suffix-spoofed hostnames (such as `192.0.2.10.attacker.example` or `127.0.0.1.nip.io`).

---

## 2. LAN Discovery (`_gazedrop._tcp.local.`) & Live Identity Card

### 2.1 RFC 6762 / RFC 6763 DNS-SD Wire Format

Every LAN-visible node advertises and browses `_gazedrop._tcp.local.` over IPv4 multicast `224.0.0.251:5353`:

- **Instance Name (`PTR` target / `SRV` & `TXT` owner)**: `<sanitized-peer-id>._gazedrop._tcp.local.` where `<sanitized-peer-id>` contains only `[A-Za-z0-9_-]`, max 60 bytes, trimmed of leading/trailing `-`.
- **Target Hostname (`SRV` target / `A` owner)**: `<sanitized-hostname>.local.`
- **Resource Records in Announcement (`Response=true, Authoritative=true`)**:
  - `Answer`: `PTR` (`_gazedrop._tcp.local.` -> instance, `Class=IN`), `SRV` (`Class=IN|0x8000` cache-flush, `Priority=0`, `Weight=0`, `Port=<listen_port>`), `TXT` (`Class=IN|0x8000` cache-flush).
  - `Extra`: One `A` record (`Class=IN|0x8000`) per eligible local IPv4 address.
- **Timing & Lifecycle**:
  - Startup sends an immediate announcement (`TTL=120`) and `PTR` browse query, followed by a confirmation announcement at `1.2s`.
  - Steady-state re-announces every `25s` (`TTL=120`) and sends `PTR` browse queries every `15s`.
  - Graceful shutdown MUST send a goodbye packet with `TTL=0`. Receivers MUST treat any `PTR`/`SRV`/`TXT` record with `TTL=0` as a goodbye and MUST NOT register it as an active peer.
  - Discovered peers not refreshed within `PeerTTL` (default `90s`, reaped every `15s`) are evicted and trigger a `peer.lost` WebSocket event.

### 2.2 mDNS TXT Record Keys

TXT entries MUST use `key=value` UTF-8 strings. Decoders MUST normalize keys to lowercase and trim surrounding whitespace.

| Key | Required | Format / Limit | Example | Description |
| :--- | :---: | :--- | :--- | :--- |
| `v` | YES | Decimal string | `1` | GazeDrop wire protocol version |
| `id` | YES | `gd-<kind>-<8hex>` or stable ID | `gd-mac-9a7c3f12` | Unique peer identifier (self-announcements MUST be ignored) |
| `name` | YES | UTF-8, truncated to `<= 48` runes | `Workstation Mac` | Human-readable node display name |
| `kind` | YES | `pico-space-pro` \| `mac` \| `linux` \| `windows` | `mac` | Device form factor |
| `color` | YES | `#RRGGBB` | `#00F0FF` | Radar halo accent color (`#FFB800` headset, `#00F0FF` Mac, `#38F8A6` Linux, `#7C6CFF` fallback) |
| `caps` | YES | Comma-separated tokens | `file_beam,context_capsule,agent_dispatch` | Supported protocol capabilities |
| `agents` | Legacy | Comma-separated agent slugs | — | Accepted from older advertisements. Current senders omit local agent activity. |

### 2.3 Address Filtering, Hydration & Unicast Fallback

- **Interface Hygiene**: Nodes SHOULD prioritize primary physical LAN interfaces (`en0`, `en1`, `eth0`, `wlan0`, `wl*`) with RFC 1918 addresses, and MUST filter out loopback, link-local, RFC 2544 TUN fake-IP space (`198.18.0.0/15`), `/31` point-to-point links, and virtual/tunnel interfaces (`utun*`, `awdl*`, `llw*`, `bridge*`, `vmenet*`, `feth*`, `docker*`, `tailscale*`, `ap*`, `anpi*`, `gif*`, `stf*`, `lo*`, `vmnet*`, `vnic*`).
- **HTTP Hydration**: Upon discovering a peer via mDNS with at least one IPv4 address, the registry asynchronously fetches `GET http://<ip>:<port>/api/v1/self` (timeout `2.5s`, body cap `128 KiB`) to resolve device identity and capabilities. LAN responses omit local agent activity, repository names and branches.
- **Unicast Fallback**: On Wi-Fi networks with AP isolation or multicast filtering, peers MAY register directly via `POST /api/v1/peers/announce` with their `IdentityCard` JSON (if `addresses` is empty, the receiver infers the non-loopback remote IP from TCP `RemoteAddr`).

### 2.4 `IdentityCard` & `ActiveAgent` Schema (Privacy-Safe Presence)

```json
{
  "peer_id": "gd-mac-9a7c3f12",
  "display_name": "Workstation Mac",
  "device_kind": "mac",
  "avatar_color": "#00F0FF",
  "hostname": "workstation.local",
  "addresses": ["192.0.2.42"],
  "port": 9499,
  "active_agents": [
    {
      "name": "claude-code",
      "display_name": "Claude Code",
      "status": "active",
      "repo_name": "gazedrop-xr",
      "branch": "main"
    }
  ],
  "capabilities": ["file_beam", "context_capsule", "agent_dispatch"],
  "protocol_version": "1",
  "last_seen": "2026-12-03T04:30:00Z",
  "source": "mdns"
}
```

- **Supported `ActiveAgent.name` values**: `claude-code`, `codex`, `antigravity`, `openlark` (loopback probe `:3333`), `persona` (loopback probe `:18660`), `buffin` (loopback probe `:19514`).
- **Privacy Requirement**: `ActiveAgent` MUST ONLY contain the agent slug, display name, status (`active` | `idle`), sanitized git repository **basename** (`<= 64` printable bytes), and current git **branch** (`<= 64` printable bytes). Implementations MUST NEVER expose full directory paths, process command-line arguments, environment variables, or file contents in `IdentityCard`.

---

## 3. Mutual Gaze-Lock X25519 ECDH & Cyber-Sigil Derivation

When Peer A initiates a Gaze-Lock (e.g., 1.0s Kiroshi dwell ring or manual peer selection) against Peer B, both peers establish an ephemeral authenticated session with a mutually verifiable 4-symbol visual **Cyber-Sigil**.

### 3.1 Handshake Exchange

1. **Initiator (`POST /api/v1/handshake/init`)**:
   - Peer A generates a fresh ephemeral X25519 private key `initPriv` (32 bytes), derives `initPub32 = X25519(initPriv, 9)`, generates a CSPRNG 16-byte `nonceA16`, and generates a unique `session_id` (e.g., `gs-<24hex>`).
   - Peer A sends:
     ```json
     {
       "session_id": "gs-0123456789abcdef01234567",
       "initiator_peer_id": "gd-pico-a1b2c3d4",
       "initiator_name": "Space Pro",
       "initiator_kind": "pico-space-pro",
       "initiator_pub_b64": "<base64(initPub32)>",
       "nonce_a_b64": "<base64(nonceA16)>",
       "ttl_seconds": 300
     }
     ```
2. **Responder Validation & Key Agreement**:
   - Peer B MUST validate non-empty `session_id` and `initiator_peer_id`, standard Base64 decoding of `initPub32` (exact length `32` bytes) and `nonceA16` (exact length `16` bytes).
   - Peer B generates a fresh ephemeral X25519 keypair (`respPriv`, `respPub32`) and CSPRNG 16-byte `nonceB16`, then computes `shared = X25519(respPriv, initPub32)` per RFC 7748 Section 5.
   - **Low-Order Point Rejection**: Both Peer B and Peer A MUST reject any peer public key whose X25519 output is the all-zero 32-byte point (RFC 7748 Section 6.1 contributor check).
   - Peer B clamps `ttl_seconds` to `[30, 900]` (default `300` when `<= 0`), stores the session in status `"awaiting_confirm"`, and returns:
     ```json
     {
       "session_id": "gs-0123456789abcdef01234567",
       "responder_peer_id": "gd-mac-9a7c3f12",
       "responder_name": "Workstation Mac",
       "responder_kind": "mac",
       "responder_pub_b64": "<base64(respPub32)>",
       "nonce_b_b64": "<base64(nonceB16)>",
       "sigil": "◆ ⌘ △ ⬡",
       "sigil_symbols": ["◆", "⌘", "△", "⬡"],
       "sigil_names": ["solid_diamond", "command", "triangle", "hex"],
       "sigil_fingerprint": "79739261",
       "status": "awaiting_confirm",
       "expires_at": "2026-12-03T04:35:00Z"
     }
     ```
3. **Initiator Verification & Confirmation (`POST /api/v1/handshake/confirm`)**:
   - Peer A decodes `respPub32` (32 bytes) and `nonceB16` (16 bytes), computes `shared = X25519(initPriv, respPub32)`, and independently derives `sigil`, `sigil_fingerprint`, `session_token`, and `confirm_proof`.
   - **MITM Abort**: If `resp.sigil` is non-empty and `resp.sigil != local.sigil`, OR `resp.sigil_fingerprint` is non-empty and `resp.sigil_fingerprint != local.sigil_fingerprint`, Peer A MUST abort immediately without sending `/handshake/confirm` and without persisting the session.
   - Peer A sends `{ "session_id": "...", "proof": "<confirm_proof>" }` to `POST /api/v1/handshake/confirm`.
   - Peer B verifies `proof` in constant time (`subtle.ConstantTimeCompare` against lowercase hex) and rejects unknown, expired, or invalid proofs with `401 Unauthorized`. On success, both peers transition the session to `status: "locked"`.

### 3.2 Normative Cyber-Sigil, Fingerprint, Token & Proof Formulas

Let `transcript = initPub32 || respPub32 || nonceA16 || nonceB16` (exact length `96` bytes, always ordered Initiator then Responder).

```text
sigilDigest       = HMAC-SHA256(key = shared, msg = "gazedrop-v1:sigil:" || transcript)
sigil_symbols[i]  = SigilPalette[sigilDigest[i] & 0x0F]     for i in 0, 1, 2, 3
sigil_names[i]    = SigilNames[sigilDigest[i] & 0x0F]       for i in 0, 1, 2, 3
sigil             = sigil_symbols[0] || " " || sigil_symbols[1] || " " || sigil_symbols[2] || " " || sigil_symbols[3]
sigil_fingerprint = lowercase_hex(sigilDigest[0:4])         // EXACTLY 4 bytes = 8 lowercase hex chars

session_token     = lowercase_hex(HMAC-SHA256(key = shared, msg = "gazedrop-v1:token:" || transcript))
confirm_proof     = lowercase_hex(HMAC-SHA256(key = shared, msg = "gazedrop-v1:confirm:" || UTF8(session_id)))
```

#### Normative 16-Symbol `SigilPalette` & `SigilNames`

| Nibble (`0x0`–`0xF`) | Glyph | Unicode | Canonical `SigilNames` ID |
| :---: | :---: | :---: | :--- |
| `0x0` | `◈` | `U+25C8` | `diamond` |
| `0x1` | `⬡` | `U+2B21` | `hex` |
| `0x2` | `△` | `U+25B3` | `triangle` |
| `0x3` | `⌘` | `U+2318` | `command` |
| `0x4` | `◇` | `U+25C7` | `hollow_diamond` |
| `0x5` | `○` | `U+25CB` | `circle` |
| `0x6` | `◎` | `U+25CE` | `target` |
| `0x7` | `▲` | `U+25B2` | `up_tri` |
| `0x8` | `▽` | `U+25BD` | `down_tri` |
| `0x9` | `◆` | `U+25C6` | `solid_diamond` |
| `0xA` | `●` | `U+25CF` | `dot` |
| `0xB` | `✦` | `U+2726` | `star4` |
| `0xC` | `✧` | `U+2727` | `sparkle` |
| `0xD` | `★` | `U+2605` | `star5` |
| `0xE` | `❖` | `U+2756` | `lozenge` |
| `0xF` | `⟐` | `U+27D0` | `prism` |

> **Interoperability Note**: All implementations (Go, Kotlin, TypeScript) MUST truncate `sigil_fingerprint` to `sigilDigest[0:4]` (**8 lowercase hex characters**) so cross-platform `InitiateWithPeer` verification succeeds identically.

### 3.3 Session Token Confidentiality, Expiry & Verification

- **Never Serialize `session_token`**: `GazeSession` objects returned by `/api/v1/peers`, `/api/v1/gaze/sessions`, `/api/v1/gaze/lock`, or `/ws` MUST omit `session_token` (`json:"-"` in Go) so session tokens never leak over telemetry feeds or logs.
- **Exact Boundary Expiry**: Sessions are valid ONLY while `now < expires_at`. At `now >= expires_at`, `VerifyToken`, `Get`, `HandleConfirm`, and `List` MUST prune and reject the session.
- **Immediate Revocation**: `DELETE /api/v1/gaze/sessions/{id}` MUST immediately delete the session record, emit `gaze_lock.closed` (`status: "closed"`), and reject any subsequent use of its `session_token`.
- **Authenticated P2P Requests**: On `POST /api/v1/transfers/*` and `POST /api/v1/capsules/receive`, peers attach `X-GazeDrop-Session: <session_id>` (or JSON `session_id`) together with `Authorization: Bearer <session_token>` (or `X-GazeDrop-Token: <session_token>`). Every peer transfer requires a confirmed session. The receiver MUST verify `(session_id, token)` in constant time against an active non-expired session and MUST return `401 Unauthorized` if the session or token is missing, mismatched, expired, pending or revoked. Only an owner on loopback can import a legacy context capsule without a session.

---

## 4. High-Speed LAN File & Clipboard Beam

### 4.1 Single-Shot Streaming Upload (`POST /api/v1/transfers/upload`)

Accepts either raw streaming bytes (`Content-Type: application/octet-stream` or file MIME) or `multipart/form-data` with a `file` part.

| Header | Required | Description |
| :--- | :---: | :--- |
| `X-GazeDrop-Session` | Yes | Confirmed pairing ID |
| `Authorization` | Yes | `Bearer <session_token>` (alternative: `X-GazeDrop-Token`) |
| `X-GazeDrop-Transfer-ID` | Optional | Client-supplied transfer ID (server generates `tr-<16hex>` if omitted) |
| `X-GazeDrop-Sender-ID` | Optional | Legacy sender hint. Identity comes from the paired session. |
| `X-GazeDrop-Sender-Name` | Optional | Legacy display hint. The receiver shows the name from the paired session. |
| `X-GazeDrop-Filename` | Optional | ASCII fallback filename, sanitized before saving |
| `X-GazeDrop-Filename-UTF8` | Optional | Percent-encoded UTF-8 filename. Takes precedence over the ASCII fallback. Literal plus signs remain plus signs. |
| `X-GazeDrop-Mime` | Optional | MIME type (auto-detected from extension/kind if omitted) |
| `X-GazeDrop-Size` | Optional | Expected byte length (falls back to `Content-Length`) |
| `X-GazeDrop-SHA256` | Recommended | Lowercase hex SHA-256 checksum verified on stream completion |
| `X-GazeDrop-Kind` | Optional | `file` (default) \| `clipboard` \| `image` |
| `X-GazeDrop-Require-Consent` | Optional | Sent as `true` for compatibility. The receiver always waits for local approval. |

### 4.2 Resumable Chunked Upload

1. `POST /api/v1/transfers/init`: JSON `{ transfer_id?, session_id?, sender_id?, sender_name?, filename, mime_type?, kind?, total_bytes, sha256?, require_consent? }` -> `201 Created` `{ transfer, chunk_size }` (default `chunk_size = 262144` bytes).
2. `PUT /api/v1/transfers/{id}/chunk?offset=<N>`: Raw chunk body (`offset >= 0`, max `16 MiB` per chunk request, total `<= MaxBytes` default `2 GiB`) -> `200 OK` updated `TransferRecord` + `transfer.progress` WS event.
3. `POST /api/v1/transfers/{id}/complete`: Optional JSON `{ sha256? }` -> checks coverage and SHA-256 and stages the file with `pending_approval`. Chunk and completion requests must use the original pairing. A missing range can be retried before completion.

### 4.3 Integrity, Filename Sanitization & Filesystem Safety

- The receiver sets `sha256_verified` after comparing its calculated SHA-256 with the supplied digest. A verified delivery requires a matching digest, an affirmative verification flag and explicit `bytes_sent` and `total_bytes` matching the source length, including zero for an empty file.
- **SHA-256 Integrity**: If an expected SHA-256 is provided and does not match the received bytes, the receiver MUST delete the staged `.part` file, emit `transfer.failed`, and return `422 Unprocessable Entity`.
- **Path Traversal Prevention (`SanitizeFilename`)**: Implementations MUST normalize `\` to `/`, take `filepath.Base`, strip control characters (`< 0x20`, `0x7F`), `/`, `\`, `:`, truncate to `180` bytes, strip leading `.` characters, and fall back to a safe timestamped name (`gazedrop-<unix>.bin`, `clipboard-<unix>.txt`, `screenshot-<unix>.png`) if empty, `.`, or `..`.
- **Atomic Staging & Collision Protection**: Incoming bytes MUST stage in a uniquely named private `.part` file in `~/.gazedrop/staging/` (`0o600` in `0o700` dir) before moving to `~/Downloads/GazeDrop/`. Existing files MUST NOT be overwritten; collisions append ` (1)`, ` (2)`, etc. before the file extension.

### 4.4 Companion progress and recipient decisions

An owner may pass `transfer_id` to `POST /api/v1/beam/file` as a JSON field or multipart form field. The daemon generates an ID when omitted. A supplied ID must match `[A-Za-z0-9_-]{1,64}`. An invalid ID returns HTTP `400`. An ID already present in this daemon returns `409` and preserves the original transfer. Use the local ID to follow its WebSocket events or refresh its record, including when two windows send identically named files.

Uploading a form to the local daemon stages the browser's file for sending. Outbound `transfer.progress` reports the bytes read for the peer request. `pending_approval` means the peer has verified and staged the file. A legacy receiver can return `completed` on the initial upload. This confirms delivery when the digest and lengths match. The recipient's decision remains unknown.

For a staged file the sender queries `GET /api/v1/transfers/{id}/receipt` using the original pairing and the **receiver's ID** from the upload response. The receiver omits private paths. After a local save succeeds or the owner rejects the offer, its `recipient_decision` is `saved` or `rejected`. A sender can also establish that decision with an older receiver by following a verified `pending_approval` with a `completed` or `rejected` receipt matching the receiver ID, pairing ID, digest and both byte counts. A transfer marked `failed` records an error during transfer or verification.

The local `GET /api/v1/transfers/{id}` refreshes pending outbound receipts. The transfer retains its verified delivery until the original receiver confirms a decision. A temporary I/O error, an unknown HTTP response (including 404 or 5xx), or an invalid receipt sets `receipt_check=unavailable` and permits retry. The sender records `pairing_expired` when its original local pairing ends, or `access_ended` when the original receipt endpoint returns HTTP 401, 403 or 410 with a matching GazeDrop JSON error (`invalid_session_token`, `invalid or expired Gaze-Lock session token`, or `receipt_access_ended`) and an anonymous `GET /api/v1/self` at that same endpoint confirms the original peer ID. A different or unavailable identity leaves the lookup retryable. These two states stop further remote lookups and remain visible in owner snapshots. An already-running check may still supply a verified final decision. Successful checks omit `receipt_check`. Older daemons may omit either optional field.

---

## 5. Trisolaran Agent Context Capsule (`.agctx.json`) Schema

Context Capsules package structured AI workspace state for peer-to-peer handoff without transmitting raw credentials or full repository trees.

### 5.1 JSON Schema (`version: "1.0"`)

```json
{
  "version": "1.0",
  "id": "cap-7a4b9e10c2d8f301",
  "sender": {
    "peer_id": "gd-mac-9a7c3f12",
    "display_name": "Workstation Mac",
    "device_kind": "mac",
    "avatar_color": "#00F0FF",
    "sigil": "◆ ⌘ △ ⬡"
  },
  "repo_name": "gazedrop-xr",
  "branch": "main",
  "git_diff_stat": " 2 files changed, 84 insertions(+), 12 deletions(-)",
  "summary": "Hardened X25519 Cyber-Sigil verification and Consent Gate boundaries.",
  "key_files": [
    "daemon/internal/handshake/handshake.go",
    "daemon/internal/capsule/inbox.go"
  ],
  "file_excerpts": {
    "daemon/internal/handshake/handshake.go": "// optional redacted UTF-8 excerpt (<= 2048 bytes)..."
  },
  "prompt_intent": "Review the X25519 session expiry boundary tests and confirm Android interop.",
  "target_agent": "claude-code",
  "redactions": 1,
  "timestamp": "2026-12-03T04:30:00Z"
}
```

| Field | Type | Required | Constraints & Semantics |
| :--- | :--- | :---: | :--- |
| `version` | `string` | YES | MUST be `"1.0"` |
| `id` | `string` | YES | Unique capsule ID (`cap-<16hex>`) |
| `sender` | `CapsuleSender` | YES | `peer_id`, `display_name`, `device_kind?`, `avatar_color?`, `sigil?` |
| `repo_name` | `string` | YES | Git repository or directory **basename only** (never full host path) |
| `branch` | `string` | YES | Current git branch (or `"workspace"` outside git) |
| `git_diff_stat` | `string` | YES | Redacted `git diff --stat` / `--cached` / `status --short` summary |
| `summary` | `string` | YES | Redacted human/agent summary of current state |
| `key_files` | `string[]` | YES | Relative paths (`<= 12` by default); sensitive filenames MUST be stripped |
| `file_excerpts` | `map<string,string>` | NO | Optional redacted UTF-8 text excerpts (`<= 2048` bytes each); binary/NUL & traversal paths excluded |
| `prompt_intent` | `string` | YES | Redacted instructions describing what the receiver's Agent should do next |
| `target_agent` | `string` | NO | Preferred receiver agent (`claude-code` \| `codex` \| `antigravity` \| `persona` \| `buffin` \| `auto`) |
| `redactions` | `int` | NO | Cumulative count of scrubbed secret matches and filtered sensitive files |
| `timestamp` | `string` | YES | RFC 3339 UTC timestamp |

### 5.2 Mandatory Dual-Sided Secret Redaction & Sensitive File Filter

Both the **sender** (`PackWorkspace`, `SendCapsule`) and the **receiver** (`ReceiveCapsule`) MUST execute `SanitizeCapsule` across `summary`, `git_diff_stat`, `prompt_intent`, `key_files`, and `file_excerpts`:

1. **Redacted Secret Classes** (replaced with `[REDACTED_SECRET]`):
   - Multi-line PEM private key blocks (`-----BEGIN [A-Z0-9 ]*PRIVATE KEY----- ... -----END ...-----`)
   - Anthropic API keys (`sk-ant-...`), OpenAI keys (`sk-...`, `sk-proj-...`)
   - GitHub tokens (`ghp_`, `gho_`, `ghu_`, `ghs_`, `ghr_`, `github_pat_`)
   - Slack tokens (`xox[baprs]-...`), AWS Access Key IDs (`AKIA...`), Google API keys (`AIza...`), Stripe keys (`sk_live_`, `sk_test_`, `rk_live_`, `rk_test_`)
   - Compact JWS/JWT tokens (`eyJ... . eyJ... . ...`)
   - HTTP `Bearer <token>` values (`>= 16` token chars)
   - Key/value assignments (`api_key`, `secret_key`, `access_token`, `auth_token`, `client_secret`, `password`, `passwd`, `private_key`, `cookie`) with values `>= 8` chars.
2. **Blocked Sensitive Filenames & Directories** (MUST NEVER appear in `key_files` or `file_excerpts`):
   - Exact basenames: `.env`, `.env.*`, `tailcat.addr`, `.npmrc`, `.netrc`, `.pypirc`, `kubeconfig`, `credentials.json`, `secrets.json`, `sessions.json`
   - Prefixes: `id_rsa*`, `id_ed25519*`, `id_ecdsa*`
   - Extensions: `.pem`, `.key`, `.p12`, `.pfx`, `.jks`, `.keystore`, `.kdbx`
   - Path segments: `.ssh/`, `.gnupg/`, `.aws/`
3. **Path Containment & Binary Guard**: When reading `file_excerpts`, `PackWorkspace` MUST resolve `filepath.Rel(baseDir, filepath.Join(baseDir, filepath.Clean(rel)))` and skip any path starting with `..`, as well as any file containing invalid UTF-8 or NUL (`0x00`) bytes.

---

## 6. Consent-Gated Remote Agent Dispatch Security Model

GazeDrop XR enforces a strict **Zero Silent Execution** security boundary for all inbound Agent Context Capsules and consent-gated files.

### 6.1 Normative Security Invariants

1. **Unapproved Capsules MUST NEVER Execute or Write to Inbox**:
   - `POST /api/v1/capsules/receive` MUST always stage the sanitized capsule strictly in memory with `status: "pending_approval"` and return `202 Accepted`.
   - Any spoofed `status`, `action`, or `auto_approve` fields in the untrusted request body MUST be ignored.
   - Before explicit receiver approval, the daemon MUST NOT create or write any file under `~/.gazedrop/inbox/` and MUST NOT invoke any local Agent CLI—even when started with `--dispatch-exec`.
2. **Local Control Plane Isolation**:
   - Only local-control callers (loopback `127.0.0.1` / `::1`) MAY call `GET /api/v1/inbox`, `POST /api/v1/inbox/{id}/approve`, or `POST /api/v1/inbox/{id}/reject`.
   - A remote LAN peer—even one holding a valid X25519 Gaze-Lock `session_token`—MUST receive `403 Forbidden` if it attempts to approve, reject, or list the receiver's inbox.
3. **Single-Decision Terminal State Machine**:
   ```text
   pending_approval ──(approve: action="save")──────▶ saved       (terminal)
                    ──(approve: action="dispatch")──▶ dispatched  (terminal)
                    ──(reject)──────────────────────▶ rejected    (terminal)
   ```
   - Once an `InboxItem` leaves `pending_approval`, any subsequent `approve` or `reject` call MUST fail (`400 Bad Request`). In particular, a `saved` or `rejected` item MUST NOT be escalated to `dispatched`, and a `dispatched` item MUST NOT be replayed.
4. **Explicit Action Semantics & Safe Execution**:
   - **`action: "save"`** (default when omitted): Creates `~/.gazedrop/inbox/` with mode `0o700`, writes ONLY `<id>.agctx.json` with mode `0o600`, sets `status: "saved"`, emits `inbox.approved`, and MUST NOT write `.handoff.md` or invoke any Agent. (For consent-gated file beams, moves the verified staged file into `~/Downloads/GazeDrop/`.)
   - **`action: "dispatch"`**: Writes `<id>.agctx.json`, `<id>.handoff.md`, and an auditable `<id>.receipt.json` (all `0o600`) inside `~/.gazedrop/inbox/`, sets `status: "dispatched"`, and emits `inbox.dispatched`.
     - **Default safe mode (`--dispatch-exec=false`)**: Stages all three files without spawning any external process and returns a `dispatch_note` describing the staged handoff path.
     - **Opt-in auto-exec mode (`--dispatch-exec=true`)**: Executes ONLY allowlisted agent binaries (`claude`, `codex`, `agy`, `persona-hub`, `buffin`) via discrete `argv` (zero shell invocation, 20s context timeout).
   - **`reject`**: Scrubs `item.Capsule = nil` from memory, deletes any staged file (for file transfers), writes zero files to `~/.gazedrop/inbox/`, sets `status: "rejected"`, and emits `inbox.rejected`.
   - Any `action` other than `""`, `"save"`, or `"dispatch"` on `/approve` MUST be rejected with `400 Bad Request`.

---

### Hand-selected text excerpts

Before sending any body, the client reads `GET /api/v1/self` from the exact paired destination and requires both its expected `peer_id` and an advertised `text_excerpt` capability. The peer-only relay passes through this capability only when the upstream advertises it. Legacy peers without the capability receive no excerpt body.

Clients use `POST /api/v1/capsules/text-excerpt` only after the user selects a paired recipient and accepts a preview of the selected text. The envelope has exactly four values across its two objects. Both `Authorization: Bearer <pairing-token>` and `X-GazeDrop-Session` must identify that same active pairing.

```json
{
  "kind": "text_excerpt",
  "session_id": "<original pairing ID>",
  "capsule": {
    "id": "cc0b7800-6726-4ccc-8a00-e61787ccd9dd",
    "summary": "Meeting notes\nConfirm the draft tomorrow."
  }
}
```

The client generates a new canonical lowercase UUIDv4 for each confirmed share. The input and the redacted preview both fit in 4,096 UTF-8 bytes. The server accepts up to 32 KiB of `application/json`, including JSON escapes. It requires nonblank text, allows tabs and CR/LF, rejects other ISO control characters, keeps whitespace and line endings, and rejects text that would still change under `RedactText`. Unknown, duplicate, or missing fields are rejected. A duplicate retained capsule ID returns `409` without creating another item. A receiver accepts up to 64 pending items and up to 256 excerpt records in total. A full inbox returns `429` while continuing to process existing decisions. A receiver that does not implement this route returns `404` or `405`. The sender keeps its draft and never retries the legacy general-purpose capsule route.

A successful POST returns `202` and only the following values. A pending receipt confirms delivery to the consent inbox. An older implementation which acknowledges delivery but cannot return a final receipt leaves the save outcome unknown.

```json
{"id":"<receiver inbox ID>","kind":"capsule","session_id":"<original pairing ID>","capsule_id":"cc0b7800-6726-4ccc-8a00-e61787ccd9dd","status":"pending_approval"}
```

`GET /api/v1/capsules/{id}/receipt` returns the same five fields and one of `pending_approval`, `saved`, or `rejected`. It requires the same pairing token and session header plus `X-GazeDrop-Capsule-ID` with the original UUID. Invalid or expired credentials return `401`. Another valid pairing or incorrect item association returns `404`. Excerpt receipts exist in memory for this daemon process and can only be read while the original pairing is active. Private pending excerpts expire after 24 hours without a decision. Final metadata expires after one hour. Either decision immediately releases the staged text. Expiration removes no user-saved file.

The owner's inbox identifies these entries with `purpose: "text_excerpt"` and keeps `capsule_id` and the authenticated peer identity through the decision. The receiver can explicitly save to a private `<inbox-id>.txt` with the exact preview bytes, or reject and discard the body without writing a file. A save receipt is issued after the write succeeds. Dispatch and target-agent parameters are refused for this item. The restricted peer relay exposes the excerpt endpoint and the original sender's receipt. General-purpose legacy capsule submission and owner controls keep their existing access rules.

---

## 7. Kiroshi Optical World / Object Scan API

`POST /api/v1/scan/analyze` provides local-control optical inspection for PICO Space Pro passthrough captures, CLI images, and MCP tool calls.

### 7.1 Endpoint Contract & Payload Validation

- **Scope**: Local control ONLY (`requireLocalControl`; non-loopback requests MUST return `403 Forbidden`).
- **Limits**: Request body capped at `24 MiB`; decoded image payload capped at `16 MiB` (`16,777,216` bytes).
- **Request (`KiroshiScanRequest`)**:
  ```json
  {
    "image_base64": "data:image/png;base64,iVBORw0KGgo...",
    "image_path": "",
    "hint": "Workstation display",
    "locale": "zh-CN"
  }
  ```
  - At least one of `image_base64` (raw standard/unpadded Base64 or `data:<mime>;base64,...` URI) or `image_path` MUST be provided.
  - Invalid JSON, missing image source, malformed Base64, 0-byte payload, non-existent `image_path`, directory `image_path`, empty file, or payload exceeding `16 MiB` MUST return `400 Bad Request`.
- **Response (`200 OK`, `KiroshiScanResult`)**:
  ```json
  {
    "id": "scan-a1b2c3d4e5f6",
    "entity_name": "Optical Capture (PNG 1920x1080)",
    "category": "local-optical-inspect",
    "confidence": 0.65,
    "summary": "Completed honest local image & metadata inspection...",
    "specs": [
      { "label": "Resolution", "value": "1920 × 1080 (16:9)" },
      { "label": "Format", "value": "PNG (image/png)" },
      { "label": "Size / Digest", "value": "42.3 KB · sha256:9f86d081" },
      { "label": "Dominant Tone", "value": "#00F0FF (balanced exposure)" }
    ],
    "lore_tags": ["LOCAL_INSPECT", "ZERO_HALLUCINATION", "PNG"],
    "detected_text": "",
    "suggested_actions": [
      "Beam scan dossier to locked peer",
      "Dispatch scan capsule to local AI Agent",
      "Run `ollama pull qwen2.5vl` or set Vision API key for semantic VLM scans"
    ],
    "analyzer_backend": "local-image-inspect"
  }
  ```

### 7.2 Normative Real Backend Chain & Zero-Hallucination Guarantee

`gazedropd` resolves vision backends strictly in the order below. If an upstream backend is unreachable, returns a non-2xx status, or returns unparseable/empty JSON, the analyzer MUST fail over cleanly to the next tier:

| Priority | `analyzer_backend` Format | Configuration / Environment |
| :---: | :--- | :--- |
| 1 | `ollama:<model>` | `OLLAMA_HOST` (default `http://127.0.0.1:11434`), `GAZEDROP_OLLAMA_VISION_MODEL` or auto-detected via `GET /api/tags` (`qwen2.5vl`, `qwen3-vl`, `qwen2-vl`, `llama3.2-vision`, `minicpm-v`, `llava`, `gemma3`, `moondream`, `pixtral`, `internvl`, `*vision*`, `*-vl`) |
| 2 | `local-vlm:<model>` | `GAZEDROP_VLM_URL` / `MLX_VLM_URL` + `GAZEDROP_VLM_MODEL` / `MLX_VLM_MODEL` (OpenAI-compatible `/chat/completions`) |
| 3 | `openai:<model>` | `OPENAI_API_KEY`, `OPENAI_BASE_URL` (default `https://api.openai.com/v1`), `GAZEDROP_OPENAI_VISION_MODEL` (default `gpt-4o-mini`) |
| 4 | `gemini:<model>` | `GEMINI_API_KEY`, `GEMINI_BASE_URL` (default `https://generativelanguage.googleapis.com`), `GAZEDROP_GEMINI_VISION_MODEL` (default `gemini-2.5-flash`) |
| 5 | `doubao:<model>` | `DOUBAO_API_KEY` / `ARK_API_KEY`, `DOUBAO_BASE_URL` (default `https://ark.cn-beijing.volces.com/api/v3`), `DOUBAO_VISION_MODEL` / `DOUBAO_VISION_ENDPOINT` |
| 6 | `local-image-inspect` | Always-available honest Go fallback using `image.DecodeConfig`, pixel tone sampling, SHA-256 prefix, and PNG `tEXt` chunk metadata extraction |

- **Zero Fabricated Objects**: The `local-image-inspect` fallback MUST ONLY report verifiably computed image properties (dimensions, aspect ratio, format, byte size, SHA-256 digest prefix, dominant RGB hex & exposure tier, user `hint`, and redacted PNG `tEXt` metadata). For decodable images it returns `confidence: 0.65`; for arbitrary non-image bytes it returns `confidence: 0.42` with `"Unclassified Optical Payload"` / `"未知视觉捕获载荷"`. It MUST NEVER return hardcoded/fake object names or specifications.
- **Output Sanitization**: Before returning `200 OK` and broadcasting `scan.completed` over `/ws`, `finalizeResult` MUST clamp `confidence` into `[0.0, 1.0]`, replace `nil` slices with empty JSON arrays `[]`, and run `capsule.RedactText` on `summary`, `detected_text`, and every `specs[i].value`.

---

## 8. Complete REST API & WebSocket Event Reference

### 8.1 LAN Peer-to-Peer Endpoints

| Method & Path | Auth | Success | Description |
| :--- | :--- | :---: | :--- |
| `GET /api/v1/health` | Public | `200` | `HealthResponse` (`status`, `service`, `version`, `peer_id`, `port`, `uptime_seconds`, `peer_count`, `pending_inbox`, `protocol_version`) |
| `GET /api/v1/self` | Public | `200` | Node's privacy-safe `IdentityCard` |
| `POST /api/v1/peers/announce` | Public | `200` | Unicast `IdentityCard` registration (`{ ok, added, peer }`) |
| `POST /api/v1/handshake/init` | Public | `200` | Begin ephemeral X25519 Gaze-Lock -> `HandshakeInitResponse` |
| `POST /api/v1/handshake/confirm` | HMAC proof | `200` | Confirm shared secret possession -> `HandshakeConfirmResponse` (`status: "locked"`) |
| `POST /api/v1/transfers/upload` | Paired session | `201` | Streaming raw or multipart upload -> `TransferRecord` (`422` on SHA-256 mismatch) |
| `POST /api/v1/transfers/init` | Paired session | `201` | Initialize resumable chunked transfer -> `{ transfer, chunk_size }` |
| `PUT /api/v1/transfers/{id}/chunk?offset=N` | Paired session | `200` | Write chunk at byte offset `N` -> `TransferRecord` |
| `POST /api/v1/transfers/{id}/complete` | Paired session | `200` | Verify SHA-256 & finalize chunked transfer (`422` on mismatch) |
| `GET /api/v1/transfers/{id}/receipt` | Original paired session | `200` | Receiver decision and verified file metadata |
| `POST /api/v1/capsules/text-excerpt` | Original paired sender | `202` | Stage the previewed 4,096-byte text for local save or rejection |
| `GET /api/v1/capsules/{id}/receipt` | Original paired sender plus capsule ID | `200` | Minimal text delivery and save/reject status |
| `POST /api/v1/capsules/receive` | Paired session* | `202` | Stage sanitized `.agctx.json` capsule as `pending_approval` -> `InboxItem` |

\* A legacy context capsule submitted by the loopback owner still enters the local approval inbox.

### 8.2 Local Control Plane Endpoints (`requireLocalControl`)

| Method & Path | Success | Description |
| :--- | :---: | :--- |
| `GET /ws` | `101` | Real-time JSON WebSocket event stream |
| `GET /api/v1/peers` | `200` | `{ self, peers, sessions, pending_inbox_count }` |
| `GET /api/v1/gaze/sessions` | `200` | `{ sessions }` (active non-expired sessions, `session_token` omitted) |
| `POST /api/v1/gaze/lock` | `200` | `{ peer_id?, target_url?, ttl_seconds?, auto_confirm?: true }` -> `GazeSession` |
| `DELETE /api/v1/gaze/sessions/{id}` | `200` | Immediately revoke active session -> `{ ok: true, session }` |
| `POST /api/v1/beam/file` | `200` | Outbound file/text beam with optional `transfer_id` (JSON or `multipart/form-data`) -> `TransferRecord` |
| `POST /api/v1/beam/clipboard` | `200` | Outbound clipboard beam -> `TransferRecord` |
| `POST /api/v1/capsule/pack` | `200` | Pack & redact workspace into `ContextCapsule` |
| `POST /api/v1/beam/capsule` | `200` | Pack (if needed) & beam capsule to peer's Consent Gate -> `{ sent, session, capsule, remote_inbox_item }` |
| `GET /api/v1/transfers` | `200` | `{ transfers }` sorted newest first |
| `GET /api/v1/transfers/{id}` | `200` | Local `TransferRecord` with the latest available recipient decision |
| `GET /api/v1/transfers/{id}/download` | `200` | Stream saved received file as attachment |
| `GET /api/v1/inbox` | `200` | `{ items, pending_count }` (supports `?status=pending_approval\|saved\|dispatched\|rejected`) |
| `POST /api/v1/inbox/{id}/approve` | `200` | `{ action?: "save"\|"dispatch", target_agent? }` -> `InboxItem` |
| `POST /api/v1/inbox/{id}/reject` | `200` | `{ reason? }` -> `InboxItem` |
| `POST /api/v1/scan/analyze` | `200` | Kiroshi optical analysis -> `KiroshiScanResult` |

### 8.3 WebSocket Event Stream (`GET /ws`)

All messages use the `WsEvent` JSON envelope (`{ "type": string, "timestamp": RFC3339, "payload": object }`):

| Event `type` | Trigger & Payload |
| :--- | :--- |
| `snapshot` | Sent immediately upon WebSocket connect: `{ self, peers, sessions, inbox, transfers }` |
| `peer.updated` / `peer.lost` | `IdentityCard` on mDNS/announce upsert or `PeerTTL` expiration |
| `gaze_lock.pending` / `gaze_lock.established` / `gaze_lock.closed` | `GazeSession` across handshake init, confirm, and revocation |
| `transfer.started` / `transfer.progress` / `transfer.completed` / `transfer.failed` | `TransferRecord` with the local ID and byte counts. Stream progress is throttled to 100 ms intervals with a final outbound byte update. `transfer.completed` can carry `pending_approval`. Read `status` and `recipient_decision` for the outcome. |
| `inbox.pending_approval` / `inbox.approved` / `inbox.dispatched` / `inbox.rejected` | `InboxItem` driving the `+40dp Z` Holographic Consent Gate |
| `scan.completed` | `KiroshiScanResult` emitted upon successful `POST /api/v1/scan/analyze` |

---

## 9. Built-in MCP Server (`gazedrop mcp`) & Deep Links

### 9.1 Model Context Protocol (`stdio` JSON-RPC 2.0)

`gazedrop mcp [--daemon-url URL] [--control-token TOKEN]` implements newline-delimited JSON-RPC 2.0 (`protocolVersion: "2024-11-05"`, `serverInfo: { name: "gazedrop-xr", version: "0.1.0" }`) supporting `initialize`, `ping`, `tools/list`, and `tools/call` across 6 tools backed by local-control REST calls:

| Tool Name | Backed Endpoint | Summary |
| :--- | :--- | :--- |
| `gazedrop_list_peers` | `GET /api/v1/peers` | Local Identity Card, LAN peers, Gaze-Lock sessions, pending inbox count |
| `gazedrop_send_file` | `POST /api/v1/beam/file` | Auto Gaze-Lock & SHA-256 verified file/text beam |
| `gazedrop_send_context` | `POST /api/v1/beam/capsule` | Pack redacted `.agctx.json` capsule & beam to peer Consent Gate |
| `gazedrop_inbox_list` | `GET /api/v1/inbox` | Inspect pending/approved/dispatched/rejected inbox items |
| `gazedrop_approve_dispatch` | `POST /api/v1/inbox/{id}/{approve,reject}` | Explicit receiver consent decision (`save`, `dispatch`, or `reject`) |
| `gazedrop_scan_analyze` | `POST /api/v1/scan/analyze` | Kiroshi optical analysis on base64 frame or local image path |

### 9.2 Cross-App Deep Links (`gazedrop://beam`)

The PICO OS 6 app (`dev.gazedrop.xr`) registers the custom URI scheme:

```text
gazedrop://beam?peer=<peer_id_or_name>&host=<optional_lan_ip>&name=<optional_display_name>&kind=<optional_device_kind>&addr=<optional_host_port>
```

Used by companion spatial tools (such as NetSight MR's Kiroshi Optics Scanner) to jump directly into GazeDrop XR with the target LAN peer pre-selected on the Sophon Radar.

---

## 10. Security Considerations & Threat Model

| Threat | Mitigation in `GAZEDROP-PROTO-1` |
| :--- | :--- |
| **LAN MITM / Peer Spoofing** | Ephemeral X25519 ECDH binds both peers' public keys and 16-byte nonces into a deterministic 4-symbol visual Cyber-Sigil (`16^4 = 65,536` glyphs) + 32-bit hex fingerprint verified out-of-band on both devices before confirming. |
| **Low-Order Curve Point Attack** | RFC 7748 all-zero shared secrets are unconditionally rejected by both initiator and responder before key derivation. |
| **Session Token Theft / Replay / Expiry** | Tokens are 256-bit domain-separated HMACs verified in constant time, excluded from all JSON/WS serialization (`json:"-"`), strictly bounded by `[30s, 900s]` TTL, and immediately revocable. |
| **Unauthorized Remote Code Execution** | Inbound Context Capsules can NEVER write to `~/.gazedrop/inbox/` or launch an Agent without explicit local-control approval; remote peers get `403 Forbidden` on `/api/v1/inbox/*`; default `--dispatch-exec=false` stages only; `--dispatch-exec=true` uses allowlisted discrete `argv` with no shell. |
| **Accidental Credential / Secret Leakage** | Dual-sided `SanitizeCapsule` (sender + receiver) scrubs PEM keys, major cloud/AI/GitHub/JWT/Bearer tokens, and filters `.env`/key/SSH/AWS files; `PackWorkspace` enforces `baseDir` containment and skips binary files; `KiroshiScanResult` redacts secrets in metadata/OCR output. |
| **Filesystem Traversal & Clobbering** | `SanitizeFilename` strips traversal segments, control chars, and leading dots; uploads verify SHA-256 in `0o600` staging files before collision-safe moves into `~/Downloads/GazeDrop/`. |
| **Transport Confidentiality Scope** | GazeDrop v1 is designed for trusted local LANs and loopback `adb reverse` tunnels. Because LAN HTTP payloads are authenticated via X25519-derived session tokens rather than TLS-encrypted on the wire, deployments spanning untrusted or shared public networks SHOULD wrap peer links in TLS or an encrypted mesh (e.g., WireGuard/Tailscale). |

---

## Appendix A: Normative RFC 7748 X25519 & Cyber-Sigil Test Vector

Implementations (Go, Kotlin, TypeScript, Rust) MUST reproduce these exact outputs bit-for-bit using the official RFC 7748 Section 6.1 X25519 keys:

```text
Inputs:
  initPriv          = 77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a
  initPub32         = 8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a
  respPriv          = 5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb
  respPub32         = de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f
  sharedSecret      = 4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742
  nonceA16          = 000102030405060708090a0b0c0d0e0f
  nonceB16          = f0e0d0c0b0a090807060504030201000
  session_id        = "gs-rfc7748-vector-001"

Expected Normative Outputs:
  sigilDigest       = 797392616d0a7390a9800f86ece93211a3689a9410407982942eb3afc883bebd
  sigil_symbols     = ["◆", "⌘", "△", "⬡"]
  sigil_names       = ["solid_diamond", "command", "triangle", "hex"]
  sigil             = "◆ ⌘ △ ⬡"
  sigil_fingerprint = "79739261"
  session_token     = "e782362398f9df42c4726f08d7c52afbf73cbaad90941954d51fe20c45a9ae9a"
  confirm_proof     = "95e5cf64ad38dd9ff0188e7167f7d6b013b694b2fa8c06a00ea67786e07715ef"
```

Verified automatically by `TestRFC7748VectorAndDeterministicCyberSigil` in [`daemon/internal/handshake/security_test.go`](../daemon/internal/handshake/security_test.go).
