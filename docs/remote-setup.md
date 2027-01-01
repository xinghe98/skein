# `skein` Remote Setup, E2EE Relay & Pairing Guide

`skein` provides **zero-telemetry, account-free remote orchestration** across Windows, macOS, and Linux. Every remote transport channel connects your desktop client directly to your own headless `skeind` daemon—with no third-party cloud coordinator, no analytics SDK, and no plaintext relay access.

---

## 1. Architecture & Four Transport Channels

| Channel | Mode | Encryption & Identity | Typical Use Case |
| --- | --- | --- | --- |
| **1. Local Loopback** | `local` | `ws://127.0.0.1:<port>/ws` + 256-bit bearer token (`~/.skein/daemon.json`, mode `0600`) | Zero-config local workstation (`skeind` auto-discovered or auto-spawned) |
| **2. SSH Tunnel** | `ssh` | `golang.org/x/crypto/ssh` + strict `~/.ssh/known_hosts` verification + 15s keepalive | Cloud VMs, bastions, or headless Linux boxes with zero extra open ports |
| **3. Direct Pinned WSS** | `wss` | TLS 1.3 + self-signed **Ed25519** certificate pinned by `sha256:<64-hex>` leaf fingerprint | Tailscale / WireGuard / LAN direct low-latency streaming & PTY |
| **4. E2EE Blind Relay** | `relay` | Outbound tunnel via decoupled `internal/transport/relaybridge` + `yetone/alma-relay` adapter (`internal/transport/almarelay`) + end-to-end `X25519 + HKDF-SHA256 + ChaCha20-Poly1305` | Dual-NAT / cellular traversal when direct `wss://` cannot reach the host |

> **Automatic Direct-First Fallback**: A single `PairingBundle` (and its QR code) carries both `wss_url` and `relay`. When connecting, `internal/client.Pool` dials `wss_url` first (timeout default `4s`) and automatically falls back to `relay` **only** on network/timeout errors—never on certificate or key mismatch!

---

## 2. Building Static `skeind` Binaries (`CGO_ENABLED=0`)

`cmd/skeind` compiles as a static, zero-CGo, zero-UI binary (`go list -deps` has **zero** `github.com/egoist/mygo` dependencies).

### Cross-Compiling for Remote Linux Servers (from Windows PowerShell)

Use [`scripts/build-daemon-linux.ps1`](../scripts/build-daemon-linux.ps1) to build static `linux/amd64` and `linux/arm64` binaries into `build/linux/`:

```powershell
.\scripts\build-daemon-linux.ps1
```

This produces:
- `build/linux/skeind-linux-amd64` / `skeind-linux-arm64`

### Building Locally on macOS / Linux / Windows

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o skeind ./cmd/skeind
```

Verify full multi-OS compilation (`windows/amd64`, `darwin/arm64`, `darwin/amd64`, `linux/amd64`) with:

```powershell
.\scripts\check-cross-compile.ps1
```

### One-Click Headless Linux Server Deployment (`deploy/linux/`)

`deploy/linux/` provides a zero-telemetry, zero-CGo one-click deployment suite for headless `linux/amd64` and `linux/arm64` servers (supporting `systemd` user/system scopes, foreground `--no-systemd`, and Docker).

#### Option A: Push-Deploy from Your Local Workstation (Cross-Compile + SCP + SSH)

From **Windows PowerShell**:

```powershell
# Default SSH-tunnel-only mode (loopback 127.0.0.1:49100, zero open public ports):
.\deploy\linux\deploy-remote.ps1 -Target user@server-ip

# Direct TLS 1.3 pinned WSS + print scannable terminal QR code immediately:
.\deploy\linux\deploy-remote.ps1 -Target user@server-ip -Mode wss -Pair

# Dual-mode (Direct WSS + E2EE Relay fallback; key uploaded via 0600 file, never echoed):
.\deploy\linux\deploy-remote.ps1 -Target user@server-ip -Mode hybrid `
  -WssPublicUrl wss://skein.example.com:49280/ws `
  -RelayUrl https://relay.example.net -RelayKey $env:SKEIN_RELAY_KEY -Pair

# Smooth zero-config-overwrite upgrade / status / uninstall:
.\deploy\linux\deploy-remote.ps1 -Target user@server-ip -Upgrade
.\deploy\linux\deploy-remote.ps1 -Target user@server-ip -Status
.\deploy\linux\deploy-remote.ps1 -Target user@server-ip -Uninstall
```

From **macOS / Linux**:

```bash
./deploy/linux/deploy-remote.sh user@server-ip --mode wss --pair
./deploy/linux/deploy-remote.sh user@server-ip --upgrade
```

#### Option B: Run Directly on the Linux Server

```bash
# Inside a skein checkout (builds static binary locally and installs systemd service):
bash deploy/linux/install-skeind.sh --mode ssh

# From a prebuilt binary or custom self-hosted URL (+ optional SHA-256 verification):
bash deploy/linux/install-skeind.sh --binary ./skeind-linux-amd64 --mode wss --pair
bash deploy/linux/install-skeind.sh --url https://releases.example.net/skeind-linux-amd64 \
  --sha256 <64-hex> --mode relay --relay-url https://relay.example.net --pair

# System-wide systemd unit running under your dev account (keeps git/node/claude/codex/agy PATH):
sudo bash deploy/linux/install-skeind.sh --scope system --service-user "$USER" --mode wss --pair
```

Key security & operational guarantees:
- **Secret isolation**: `SKEIN_RELAY_KEY` is stored exclusively in `<home>/skeind.env` (`0600`) loaded via systemd `EnvironmentFile=`—never passed in `ExecStart` CLI flags or printed to logs.
- **Idempotent config**: Updating `[daemon]` backs up existing `config.toml` (`config.toml.bak.<timestamp>`) and preserves all non-`[daemon]` sections; `--upgrade` and `--keep-config` never touch `config.toml`.
- **Health verification**: Polls `<home>/daemon.json` and `GET http://<listen_addr>/healthz` before reporting success or issuing a pairing invite.
- **Reference templates**: See [`deploy/linux/skeind.service.tmpl`](../deploy/linux/skeind.service.tmpl), [`deploy/linux/Dockerfile`](../deploy/linux/Dockerfile), and [`deploy/linux/docker-compose.yml`](../deploy/linux/docker-compose.yml) for custom systemd or container deployments:

```bash
cd deploy/linux && docker compose up -d --build
docker compose exec skeind skeind pair invite -home /data/skein
```

---

## 3. Channel 1: Local Loopback Auto-Discovery

On startup, `apps/desktop` initializes `config.Manager` at `$SKEIN_HOME` (or `~/.skein`) and calls `Pool.ConnectLocal(ctx, homeDir, true, nil)`:

1. Probes `~/.skein/daemon.json` (`0600` file permissions) and verifies `GET http://<listen_addr>/healthz` within `1s`.
2. If no daemon is running, spawns `skeind -home <homeDir>` in detached background mode and polls up to `5s`.
3. If `skeind` is unavailable on startup, the desktop GUI degrades gracefully to the offline smoke workspace with an `offline fallback` status pill instead of crashing.

---

## 4. Channel 2: SSH Tunnel Forwarding

`internal/transport/ssh.go` forwards JSON-RPC 2.0 frames through an authenticated SSH channel to the remote host's loopback `skeind`:

- **Strict `known_hosts` enforcement**: `skein` refuses blind `InsecureIgnoreHostKey`. Ensure the remote SSH host key exists in `~/.ssh/known_hosts` (e.g., via `ssh-keyscan` or an initial interactive `ssh user@host` check).
- **Keepalive & Catch-up**: Sends keepalive probes every `15s`; 3 consecutive missed probes cleanly drop the tunnel and trigger reconnect + `after_seq` event replay.

On the remote machine, start `skeind` bound only to loopback:

```bash
./skeind -listen 127.0.0.1:49100
```

---

## 5. Channel 3: Zero-Config LAN / WireGuard / Tailscale Pinned `wss://`

### Zero-Config LAN & WireGuard QR Pairing (Default)

No `config.toml` edit is required for direct LAN or WireGuard pairing:

1. Click **`Generate Pairing Code`** in Desktop (**Sidebar / Settings → `◎ Remote Hosts`**) or Mobile (**`Hosts` → `Invite`**).
2. `skeind` automatically hot-starts a TLS 1.3 `wss://` listener on `0.0.0.0:49280` (falling back to an ephemeral port if `49280` is busy) with a long-lived self-signed **Ed25519** certificate in `~/.skein/tls/server.crt` and `~/.skein/tls/server.key` (`0600`), computing its `sha256:<64-hex>` leaf fingerprint.
3. `skeind` discovers the host's real LAN and WireGuard/Tailscale IPv4 addresses—automatically filtering out WSL, Hyper-V, Docker, and Clash/Mihomo `198.18.0.0/15` virtual TUN adapters—and renders a ready-to-scan QR code. When both LAN and VPN interfaces are detected, multi-NIC address pills let you switch the active `wss_url` and immediately re-encode a compact QR code.
4. **Automatic Restart Persistence & Safe Loopback Return**: Once at least one device is paired, `skeind` automatically restores the WSS listener on the same port and pinned Ed25519 certificate after restarts. Revoking all paired devices automatically returns `skeind` to loopback-only mode.

### Optional Static Bind or External Public URL (DDNS / Port Forwarding)

If you prefer a fixed interface bind or expose `skeind` behind DDNS / router port forwarding, configure `wss_listen` and/or `wss_public_url` in `~/.skein/config.toml` or via CLI flags:

```toml
# ~/.skein/config.toml on the remote host
[daemon]
loopback_listen = "127.0.0.1:0"
wss_listen = "100.84.12.9:49280"
wss_public_url = ""  # Optional external/DDNS override, e.g. "wss://home.example.net:49280/ws"
```

Or launch directly:

```bash
./skeind -wss-listen 100.84.12.9:49280
# Or advertise a custom DDNS / external port-forwarded WSS URL:
./skeind -wss-listen 0.0.0.0:49280 -wss-public-url wss://home.example.net:49280/ws
```

Clients always enforce `TLS 1.3` and verify the pinned `sha256:<64-hex>` leaf certificate fingerprint inside `tls.Config.VerifyConnection` in constant time.

---

## 6. Channel 4: Self-Hosted Zero-Telemetry E2EE Relay (`yetone/alma-relay`)

If both your `skeind` workstation and client sit behind strict NATs or mobile carrier networks, `skein` integrates with external blind-forwarding relays behind a decoupled provider abstraction (`internal/transport/relaybridge`), shipping with `internal/transport/almarelay` as its default adapter for [`yetone/alma-relay`](https://github.com/yetone/alma-relay).

### Deploying `yetone/alma-relay`

Self-host [`https://github.com/yetone/alma-relay`](https://github.com/yetone/alma-relay) using either of its two editions:

- **Node.js edition** on any reachable VPS (typically behind Caddy/Nginx TLS termination at `https://relay.example.net`, optionally setting `RELAY_REGISTRATION_KEY` to restrict which daemons may register tunnels).
- **Cloudflare Workers edition** deployed to your own Cloudflare account (`wrangler deploy`) for globally routed edge NAT traversal with zero server maintenance.

`skein` intentionally does not ship a Go relay binary inside `cmd/`: your relay instance remains completely independent and replaceable via `internal/transport/relaybridge`.

### Configuring `skeind`

Configure `skeind` to maintain an outbound tunnel to your `yetone/alma-relay` instance in `~/.skein/config.toml`:

```toml
# ~/.skein/config.toml on the remote host
[daemon]
wss_listen = "100.84.12.9:49280"
relay_url = "https://relay.example.net"
relay_key = ""           # Optional RELAY_REGISTRATION_KEY / JWT (or set SKEIN_RELAY_KEY env var)
relay_auto_bind = true
```

Or pass flags (and/or `SKEIN_RELAY_KEY`) directly on the CLI:

```bash
export SKEIN_RELAY_KEY="<optional-registration-key-or-jwt>"
./skeind -wss-listen 100.84.12.9:49280 -relay-url https://relay.example.net
# Or explicitly via -relay-key:
./skeind -wss-listen 100.84.12.9:49280 -relay-url https://relay.example.net -relay-key "$SKEIN_RELAY_KEY"
```

### Multi-Client Multiplexing & Strict E2EE-Only Enforcement

- **Multi-client multiplexing**: A single outbound daemon tunnel registered with `yetone/alma-relay` multiplexes concurrent desktop and mobile clients simultaneously, isolating each client behind its own ephemeral session keys and independent stream.
- **Strict E2EE-only host bridge**: Although `alma-relay` supports generic HTTP and WebSocket proxying, `skeind`'s host-side bridge (`internal/transport/almarelay`) enforces a hard zero-plaintext policy:
  - Every plaintext HTTP request arriving through the relay is rejected unconditionally with **`403 Forbidden`**.
  - Only WebSocket upgrades targeting **`/__skein_e2e__`** are accepted; non-`/__skein_e2e__` WebSocket paths are rejected immediately.

### Cryptographic Guarantees

- `skeind` generates a static **X25519** identity (`~/.skein/relay_identity.json`, `0600`) and embeds its public key (`host_public_key_x25519`), `route_id`, and `relay_url` (`https://relay.example.net`) in the `PairingBundle`.
- Each client connection over `/__skein_e2e__` executes an authenticated ephemeral-static X25519 handshake (`ECDH(ClientEph, HostEph) || ECDH(ClientEph, HostStatic)` -> `HKDF-SHA256`), then encrypts every RPC/PTY frame using **ChaCha20-Poly1305** with a 12-byte directional nonce.
- The `yetone/alma-relay` instance forwards only opaque AEAD ciphertext frames and has **zero access** to session transcripts, bearer tokens, or private keys.

### Direct Apple APNs for iOS Background Alerts & Real-Time Dynamic Island

Because iOS suspends background sockets seconds after leaving the app, real-time Dynamic Island updates and background completion/approval alerts require APNs delivery. `skeind` supports **direct HTTP/2 Apple APNs** using your own Apple Developer `.p8` Auth Key—working seamlessly over direct LAN / Tailscale / WireGuard **without** needing a push-capable relay (when direct APNs is not configured, `skeind` automatically falls back to relay push if available):

```toml
# ~/.skein/config.toml on the host running skeind
[daemon]
apns_key_path = "~/.skein/AuthKey_XXXXXXXXXX.p8"
apns_key_id = "XXXXXXXXXX"
apns_team_id = "YYYYYYYYYY"
apns_topic = "io.github.xinghe98.skein"
```

Equivalent flags / environment variables:
- `-apns-key-path` / `SKEIN_APNS_KEY_PATH` (or inline PEM via `SKEIN_APNS_KEY_PEM`)
- `-apns-key-id` / `SKEIN_APNS_KEY_ID`
- `-apns-team-id` / `SKEIN_APNS_TEAM_ID`
- `-apns-topic` / `SKEIN_APNS_TOPIC`

Privacy invariant: APNs payloads stay strictly sanitized (host/project label, lifecycle phase, risk boundary, and numeric plan progress `done/total` only; prompts, session titles, commands, plan step text, and assistant output are never sent to Apple APNs).

---

## 7. Zero-Config QR Pairing, 5:00 TTL & Device Management

1. On the host desktop (or connected host), open **Sidebar / Settings → `◎ Remote Hosts`**. No manual `config.toml` edit is required for LAN or WireGuard pairing.
2. Click **`Generate Pairing Code`** (`auth.pair_invite`). If TLS 1.3 WSS is not already running, `skeind` automatically hot-starts it on `0.0.0.0:49280` (falling back to an ephemeral port if busy) and detects reachable LAN / WireGuard host IPs (excluding WSL, Hyper-V, Docker, and Clash/Mihomo `198.18.0.0/15` TUN adapters).
3. The modal displays:
   - A native GPU-rendered **QR code** encoding a compact `PairingBundle` JSON (`wss_url` + optional `relay` endpoint + certificate/public-key pins).
   - The active **`wss://` endpoint** and—when multiple LAN / WireGuard interfaces exist—interactive **multi-NIC address switcher chips** (`host:port`) that re-encode the QR code and Copy Bundle JSON with the selected address on the spot.
   - A one-time short code **`SKN-XXXX-XXXX`** (valid for **5:00**; invalidated automatically after 5 failed attempts).
   - A live **5:00 countdown timer & progress bar** (graying out upon expiry with **`Regenerate Pairing Code`**).
   - Transport capability pills: **`✓ Direct WSS`** and **`✓ E2EE Relay Fallback`**.
4. On the mobile companion (camera QR scan) or remote desktop client (**`◎ Remote Hosts`** → paste `PairingBundle` JSON), exchange the one-time code (`auth.pair`) for a persistent 256-bit bearer token (the server stores only its SHA-256 hash in SQLite `paired_clients`). Once at least one device is paired, `skeind` automatically restores WSS on the same port and pinned Ed25519 certificate across restarts.
5. Under **`Paired Devices`**, review issued devices and click **`Revoke`** (`auth.paired_revoke`) at any time to immediately invalidate a device's bearer token. Revoking all paired devices returns `skeind` to loopback-only mode unless `wss_listen` is explicitly configured.

### Headless Terminal Pairing CLI (`skeind pair`)

On headless Linux servers without a desktop UI, manage pairing directly from SSH:

```bash
# Generate a 5-minute PairingBundle, short code, and scannable terminal QR code:
skeind pair invite
skeind pair invite -wss-url wss://home.example.net:49280/ws
skeind pair invite -json -no-qr

# List or revoke paired devices:
skeind pair list
skeind pair revoke -id <client_id>
```

---

## 8. Security Recovery: Fingerprint Mismatch (`No-Bypass` Policy)

If a remote peer's TLS certificate fingerprint (`ErrCertFingerprintMismatch`) or Relay X25519 identity proof (`ErrRelayE2EEAuthFailed`) does not match your pinned record:

- **Hard Security Invariant**: `skein` immediately aborts the connection (and **never** silently falls back to Relay on a WSS certificate mismatch!).
- A non-bypassable **Security Alert: Peer Verification Failed** modal opens displaying the `Expected (Pinned)` vs `Actual (Received)` fingerprints in 4-character grouped monospace blocks.
- **No "Ignore risk & continue" or "Trust anyway" button exists.** Your only options are:
  1. **`Re-enter Pairing Code / Update Host Pin`** — if you intentionally rotated the host's certificate/key, re-pair using a fresh out-of-band `PairingBundle`.
  2. **`Disconnect & Close`** — terminate the untrusted connection attempt safely.

---

## 9. Reconnect `after_seq` Catch-up & Optimistic Retry

- During reconnection, if the client cursor `localLastSeq < CurrentSeq`, the host enters `syncing_seq`.
- `ChatHeader` displays **`↻ Syncing <local>/<target>`** and the pending approval banner **disables `[Approve [y]]` / `[Always [a]]` / `[Deny [d]]`** (`↻ Syncing missed events… approvals temporarily locked`) to prevent clicking stale approvals.
- Locally submitted prompts render immediately as optimistic bubbles. If a disconnect prevented server persistence before catch-up finished, the bubble displays **`! Not delivered · Click to Retry`**, allowing idempotent resend with the exact original `client_msg_id`.

---

## 10. Unified Mobile Companion (`apps/mobile` + `pkg/mobile`)

The unified **Compose Multiplatform (KMP)** mobile companion (`apps/mobile`, targeting **Android** via `:androidApp` and **iOS** via `iosApp` + native SwiftUI `ActivityKit` Dynamic Island) reuses the exact same Go client core via `pkg/mobile` (`gomobile bind` exporting `apps/mobile/libs/skein-mobile.aar` and `apps/mobile/libs/SkeinCore.xcframework`), supporting camera QR scanning and invite generation for dual-mode `PairingBundle` codes, automatic LAN/Tailscale WSS -> cellular E2EE Relay switching, `after_seq` digest sync, 7-boundary approval cards, 4-transport Remote PTY escape hatch, and real-time Dynamic Island progress tracking. See [cross-platform-workflow.md](cross-platform-workflow.md) for the 4-layer synchronization workflow.

---

## 11. Unified Multi-Platform Self-Update Distribution (LAN Linux Server -> Desktop & Mobile)

Any running `skeind` host—such as a headless LAN Linux server—can act as a self-hosted update distributor for every desktop and mobile client connected to it.

### How Push Distribution Works

- **Automatic catalog watch & push**: `skeind` automatically watches `~/.skein/updates/manifest.json` (polling every 3s, or immediately via `skeind updates refresh`) and pushes `app.update_available` notifications to every connected desktop and mobile client.
- **No extra HTTP server or open port**: Release metadata and bounded binary chunks stream over your existing authenticated **Pinned WSS / WireGuard**, **SSH Tunnel**, **Local Loopback**, or **E2EE Blind Relay** connection—no separate download server, firewall rule, or third-party host is required.
- **Per-target filtering & SHA-256 verification**: Each client filters `manifest.json` strictly to its own target identifier, downloads chunks atomically, and verifies the full package SHA-256 digest before installing.

### Supported Targets in `manifest.json`

| Target Key | Platform | Package Format & Contents |
| --- | --- | --- |
| `android` | Android | Signed release `.apk` |
| `ios` | iOS | External release link (`external_url`) |
| `desktop-windows-amd64` | Windows (`x86_64`) | `.zip` archive containing `skein.exe` + `skeind.exe` |
| `desktop-darwin-arm64` | macOS (Apple Silicon) | `.tar.gz` archive containing `skein` + `skeind` (`0755`) |
| `desktop-darwin-amd64` | macOS (Intel) | `.tar.gz` archive containing `skein` + `skeind` (`0755`) |
| `desktop-linux-amd64` | Linux (`x86_64`) | `.tar.gz` archive containing `skein` + `skeind` (`0755`) |

### One-Click Multi-Platform Build & Remote Linux Push

From a Windows workstation checkout, use [`scripts/publish-all-updates.ps1`](../scripts/publish-all-updates.ps1) and [`scripts/publish-desktop-update.ps1`](../scripts/publish-desktop-update.ps1):

```powershell
# Build Android + Desktop (Windows/macOS/Linux), upgrade remote skeind, push to remote ~/.skein/updates/, and broadcast update:
.\scripts\publish-all-updates.ps1 -RemoteTarget user@server-ip

# Desktop-only publish & first-time local Windows install into %LOCALAPPDATA%\Programs\skein:
.\scripts\publish-desktop-update.ps1 -InstallLocal
.\scripts\publish-all-updates.ps1 -RemoteTarget user@server-ip -SkipMobile
```

`publish-all-updates.ps1` uploads each archive atomically (`*.tmp` -> `mv -f`), merges `manifest.json` while preserving untouched targets on the remote host, prunes stale archives per target (retaining the 2 most recent), and triggers `skeind updates refresh` on the server so connected clients receive `app.update_available` immediately.

When `windows/amd64` is included and `mygo` is available on `PATH`, `publish-desktop-update.ps1` and `publish-all-updates.ps1` also automatically generate the standard Windows NSIS installer at `dist/skein-setup-<version>-amd64.exe` (bundling `skein.exe`, `skeind.exe`, `ghostty-vt.dll`, icons, and shortcuts) and pack the exact same icon-embedded `skein.exe` (with `desktopAppBuildCode` and `desktopAppGitCommit` injected via `MYGO_LDFLAGS`) into the self-update `.zip`. Pass `-SkipInstaller` to skip generating the NSIS `.exe` installer.

### Desktop Self-Update & Dev-Build Protection

- **Daily installed desktop clients**: Clients installed in a user-writable directory (e.g., `%LOCALAPPDATA%\Programs\skein`, `/Applications/skein.app`, `~/.local/bin`) self-update in one click—verifying SHA-256, replacing both `skein` and its companion `skeind` atomically, and restarting cleanly.
- **Dev-build safety guard**: Development builds run from `build/debug` or via `go run` are automatically protected against accidental self-overwrite so local development binaries are never replaced by a hosted release.

### Optional LAN Web Download Portal (`deploy/linux/ota/`, Default Port `8091`)

For first-time installations on new phones/laptops (or manual rollback), `publish-all-updates.ps1 -RemoteTarget ...` also publishes a static multi-platform download page to a standalone `nginx:alpine` container (`~/skein-ota`, port `8091`, physically isolated from `~/.skein` secrets).

```powershell
# Standalone publish / container bootstrap using existing local builds (~/.skein/updates + dist/skein-setup-*.exe):
.\scripts\publish-web-ota.ps1 -RemoteTarget lcg@192.168.31.9

# Attach an iOS TestFlight / IPA / itms-services:// link:
.\scripts\publish-web-ota.ps1 -RemoteTarget lcg@192.168.31.9 -IosUrl "https://testflight.apple.com/join/XXXXXX"

# Skip Web OTA sync during publish-all-updates:
.\scripts\publish-all-updates.ps1 -RemoteTarget lcg@192.168.31.9 -SkipWebOta
```

Published endpoints on `http://<host>:8091`:
- `/` — Responsive multi-platform download page (Android APK, Windows NSIS `.exe` + portable `.zip`, macOS drag-and-drop `.dmg` with `skein.app` + `/Applications` link, iOS link/IPA, Linux `.tar.gz`, OS auto-detection, SHA-256 copy, and historical rollback list).
- `/version.json` — Machine-readable manifest & history.
- `/latest.apk`, `/latest-windows-setup.exe`, `/latest-windows.zip`, `/latest-macos-arm64.dmg`, `/latest-linux-amd64.tar.gz` — Non-cached floating symlinks to the latest build per platform.
