# `skein` Independent QA, Real-Window Automation & Security Compliance Audit Report

- **Audit Wave / Role**: Wave 3 / Step 3C (`sa-qa-audit`)
- **Date**: 2026-12-03
- **Module**: `github.com/xinghe98/skein`
- **Environment**: Windows (`windows/amd64`), Go `go1.27.3`, MyGo `v0.11.1`, `mygo-automation` `v0.11.1`, Direct3D 11 (`CGO_ENABLED=0`)
- **Overall Verdict**: **PASS** *(all hard architectural, security, cross-compilation, i18n, test, GPU frame-time, and real-window automation gates pass 100%; 3 low-severity non-blocking polish items documented in §7)*

---

## 1. Executive Gate Summary

| Audit Gate | Outcome | Evidence Summary |
| --- | --- | --- |
| **1. Real D3D11 Window Automation (`en-US` & `zh-CN`)** | **PASS** | `mygo-automation` over `C:\Users\mysta\.skein-qa.sock` (29 chars); verified localized chrome, theme cycle, preset toggle, `<C-p>`/`CmdOrCtrl+p` Picker + `Escape`, Remote Hosts + QR generation, tab switches, Flash jump (`s` -> `Esc`); 0 panics, 0 stderr errors, 0 lingering processes |
| **2. GPU Frame-Time & Memory Baseline (`MYGO_FRAME_STATS=all`)** | **PASS** | Cold Frame 1: `88.9 ms` (`skein-desktop.exe`) / `82.7 ms` (`skein-auto.exe`); Steady-state frames: **`1.0–3.2 ms`** (QR draw frame: `5.2 ms`, Picker open: `13.3 ms`); Peak Working Set: **`128.47–129.36 MB`** |
| **3. Multi-Host E2E & Non-Intrusive 4-Harness Probes** | **PASS** | `TestDaemonAndClientPoolEndToEndIntegration` (`1.83s`), `internal/client`, `pkg/mobile` PASS; `codex-cli 0.172.0`, `omp/19.1.1`, `opencode 1.19.6`, `agy 1.5.22` (`acp --help` verified; **zero `-p`/`--print`**) |
| **4. Cross-Platform `CGO_ENABLED=0` Build Matrix** | **PASS** | `windows/amd64`, `darwin/arm64`, `darwin/amd64`, `linux/amd64`, and `linux/arm64` static builds all succeeded (`scripts/check-cross-compile.ps1` & `scripts/build-daemon-linux.ps1`) |
| **5. `go vet` & Full Test Suite (`go test -count=1 ./...`)** | **PASS** | `go vet ./...` exit 0; all **19/19** testable Go packages passed (`apps/desktop` and `internal/transport/pairmodel` have `[no test files]`) |
| **6. Bilingual i18n Parity (`mygo i18n check`)** | **PASS** | `142 messages in en-US, zh-CN`, zero missing keys or placeholder mismatches |
| **7. Architecture & Security Red-Line Audit** | **PASS** | Zero `mygo` outside `apps/desktop`; zero Electron/WebView/`ui.Page`/JS bundlers; zero telemetry SDKs; zero runtime `agy -p`/`--print`; zero security modal bypasses |

---

## 2. Real Windows Direct3D 11 Window Automation (`mygo-automation`)

Built `build\qa\skein-auto.exe` (`28,165,120` bytes) with `-tags automation`, `CGO_ENABLED=0`, `GOTOOLCHAIN=auto`. Each session used an isolated `-home` directory and short socket path `C:\Users\mysta\.skein-qa.sock` (29 characters, strictly `< 108`), followed by `try ... finally` process termination and socket deletion.

### 2.1 `en-US` Live Session (`-locale en-US`)
- **Window**: `w1 [content] "skein — Multi-Agent Control Plane"` (native `[content]` window, zero WebView).
- **Verified Initial Accessibility Chrome**:
  - Sidebar: `"Picker"` (`key=btn-open-picker`), `"Toggle sidebar"` (`key=btn-collapse-sidebar`), `"Search threads & files…"` (`key=sidebar-search`), `"Remote Hosts (2)"` (`key=btn-remote-hosts`), `"Settings · ~/.skein"` (`key=btn-sidebar-settings`)
  - Header & Controls: `"Theme: T3 Dark"` (`key=btn-cycle-theme`), `"Lang: en-US"` (`key=btn-toggle-locale`), `"Preset: qwerty-hjkl"` (`key=btn-toggle-preset`), `"+138 -7 Commit"` (`key=btn-commit-summary`), `"Toggle terminal drawer"` (`key=btn-toggle-terminal`), `"Toggle review panel"` (`key=btn-toggle-right`)
  - Timeline & Approvals: `"Thought · 1.4s"` (`key=thought-row-2`), `"Approve [y]"` (`key=btn-approve-once`), `"Always [a]"` (`key=btn-approve-session`), `"Deny [d]"` (`key=btn-approve-deny`)
  - Right Panel: `"Diff"` (`right-tab-0`), `"Files (2)"` (`right-tab-1`), `"Plan"` (`right-tab-2`), `"Keep"` (`btn-diff-keep`), `"Revert"` (`btn-diff-revert`), `"+ Add inline note"` (`btn-add-diff-note`), `"Send All Notes (1)"` (`btn-send-all-notes`)
- **Verified Interactive Flows (`--settle`)**:
  - `press key=btn-cycle-theme` → transitioned `"Theme: T3 Dark"` → `"Theme: Everforest"` and status bar `"0 Telemetry · Native GPU · Everforest"`.
  - `press key=btn-toggle-preset` → transitioned `"Preset: qwerty-hjkl"` → `"Preset: colemak-neui"` and status bar `"NORMAL · preset: colemak-neui · ctx: chat"`.
  - `press key=btn-open-picker` → opened `[dialog]` `"⌘ Quick Picker"` with `picker-query-input` focused and tabs `All`/`Threads`/`Files`/`Actions`/`Hosts`; `key Escape` closed cleanly back to root.
  - `key CmdOrCtrl+p` → opened Picker `[dialog]` via window shortcut; `key Escape` closed cleanly.
  - `press key=btn-remote-hosts` → opened `[dialog]`; `press key=btn-gen-pair-code` rendered `✓ Direct WSS`, `✓ E2EE Relay Fallback`, `[image] "Pairing QR code for SKN-4821-1037" key=pairing-qr-canvas`, `"SKN-4821-1037"`, `"Expires in 05:00"`, `[progress] value=1`; `press key=btn-remote-close` closed cleanly.
  - `press key=right-tab-1` / `right-tab-2` / `right-tab-0` → switched Files, Plan, and Diff views cleanly.
  - `type s` → transitioned status bar `NORMAL` → `OVERLAY` and rendered `"⚡ Flash Jump — type target letters (query: \"\") · Esc cancel"`; `key Escape` restored `NORMAL`.
- **Stderr / Exit**: Empty `en-stderr.log`, zero panics, zero lingering `skein-auto` processes.

### 2.2 `zh-CN` Live Session (`-locale zh-CN`)
- **Window**: `w1 [content] "skein — 多 Agent 编排控制面"`.
- **Verified Initial Localized Chrome**:
  - Sidebar & Header: `"快速跳转"`, `"切换左侧栏"`, `"搜索会话与文件…"`, `"新建会话"`, `"远端主机 (2)"`, `"设置 · ~/.skein"`, `"主题: T3 Dark"`, `"语言: zh-CN"`, `"键位: qwerty-hjkl"`, `"+138 -7 提交"`, `"切换底部终端抽屉"`, `"切换右侧审阅抽屉"`, `"离线回退"`
  - Timeline, Approvals & IME: `"思考 · 1.4s"`, `"已编辑 ssh.go & tls.go (+138 -7)"`, `"复制代码"`, `"允许一次 [y]"`, `"本会话允许 [a]"`, `"拒绝 [d]"`, `"中 IME"`, `"发送 ↵"`
  - Right Panel: `"差异"`, `"文件 (2)"`, `"计划"`, `"保留"`, `"还原"`, `"+ 添加行内批注"`, `"发送全部批注 (1)"`, `"回发 Agent"`, `"移除"`
- **Verified Interactive Flows (`--settle`)**:
  - Theme cycle (`btn-cycle-theme`): `"主题: T3 Dark"` → `"主题: Everforest"`, status bar `"零遥测 · 原生 GPU · Everforest"`.
  - Preset toggle (`btn-toggle-preset`): `"键位: qwerty-hjkl"` → `"键位: colemak-neui"`, status bar `"NORMAL · 预设: colemak-neui · 上下文: chat"`.
  - Picker (`btn-open-picker` and `CmdOrCtrl+p` + `Escape`): opened `"⌘ 双栏快速跳转器"` with `"全部"` / `"会话"` / `"文件"` / `"动作"` / `"主机"` and `"↵ 选择 · ↑↓ 移动 · Esc 关闭"`.
  - Remote Hosts & QR (`btn-remote-hosts` → `btn-gen-pair-code` → `btn-remote-close`): rendered `"◎ 远端主机与零遥测配对"`, `"零遥测"`, `"✓ 直连 WSS"`, `"✓ E2EE 中继回退"`, `[image] "SKN-4821-1037 配对二维码" key=pairing-qr-canvas`, `"一次性配对码"`, `"SKN-4821-1037"`, `"剩余有效期 05:00"`.
  - Flash jump (`type s` → `key Escape`): rendered `"⚡ Flash 跳转 — 输入目标字符（当前: \"\"）· Esc 取消"` in `OVERLAY`, restored `NORMAL` on `Escape`.
- **Stderr / Cleanup**: Empty `zh-stderr.log`, zero crashes, `Get-Process skein*` count = `0`, `Test-Path C:\Users\mysta\.skein-qa.sock` = `False`.

---

## 3. GPU Frame-Time & Memory Baseline (`MYGO_FRAME_STATS=all`)

### 3.1 Clean Desktop Binary (`build\qa\skein-desktop.exe -autoclose-ms 2500`, `27,961,344` bytes)
- **Process Exit**: `0`
- **Memory**: `PeakWorkingSet64 = 129.36 MB`, `PrivateMemorySize64 = 101.94 MB`
- **Exact `MYGO_FRAME_STATS=all` Lines**:
```text
2026/12/03 22:52:24 mygo: frame 1 took 88.9 ms: build 2.6, layout 5.7, paint 8.0, present 72.1 (drawn on the GPU: 1962 instances in 64 batches (0 opaque; by class general 16, plain 8, fill 26, shadow 8, glyph 0, subpixel 6, image 0), 1 ops culled, 0 opaque cores), other 0.5; meanwhile the process made about 86634 allocations, 10054.3 KB, 200 text layouts; GC: 4 cycles ended, 0.5 ms of assists
2026/12/03 22:52:24 mygo: frame 2 took 2.1 ms: build 0.5, layout 0.5, paint 0.5, present 0.5 (drawn on the GPU: 2087 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 0.0; meanwhile the process made about 2668 allocations, 992.5 KB, 11 text layouts; no GC
```
*(MyGo renders purely on demand: 0 idle GPU/CPU spin during the remainder of the 2500 ms window.)*

### 3.2 Active Multi-Frame Interaction Run (`skein-auto.exe`, `zh-CN`, theme cycle + Picker + Remote Hosts + QR + tab switches)
- **Memory**: `PeakWorkingSet64 = 128.47 MB`, `PrivateMemorySize64 = 145.31 MB`
- **Exact `MYGO_FRAME_STATS=all` Lines**:
```text
2026/12/03 22:52:39 mygo: frame 1 took 82.7 ms: build 1.5, layout 7.8, paint 8.0, present 64.3 (drawn on the GPU: 1809 instances in 64 batches (0 opaque; by class general 16, plain 8, fill 26, shadow 8, glyph 0, subpixel 6, image 0), 1 ops culled, 0 opaque cores), other 1.0; meanwhile the process made about 82841 allocations, 8803.2 KB, 200 text layouts; GC: 3 cycles ended, 0.5 ms of assists
2026/12/03 22:52:39 mygo: frame 2 took 3.1 ms: build 0.0, layout 1.0, paint 1.6, present 0.5 (drawn on the GPU: 1897 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 0.0; meanwhile the process made about 1933 allocations, 726.0 KB, 11 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 3 took 2.7 ms: build 0.5 (2 passes), layout 0.6, paint 0.5, present 0.5 (drawn on the GPU: 1905 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 0.5; meanwhile the process made about 1376 allocations, 105.7 KB, 4 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 4 took 1.0 ms: build 0.0, layout 0.0, paint 0.5, present 0.5 (drawn on the GPU: 1905 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 0.0; meanwhile the process made about 903 allocations, 86.6 KB, 0 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 5 took 13.3 ms: build 0.5 (2 passes), layout 5.8, paint 2.1, present 0.5 (drawn on the GPU: 2026 instances in 89 batches (0 opaque; by class general 19, plain 9, fill 38, shadow 16, glyph 0, subpixel 7, image 0), 76 ops culled, 0 opaque cores), other 4.4; meanwhile the process made about 30392 allocations, 5531.6 KB, 211 text layouts; GC: 1 cycles ended, 0.0 ms of assists
2026/12/03 22:52:39 mygo: frame 6 took 2.6 ms: build 1.0, layout 0.0, paint 0.5, present 0.5 (drawn on the GPU: 2026 instances in 89 batches (0 opaque; by class general 19, plain 9, fill 38, shadow 16, glyph 0, subpixel 7, image 0), 76 ops culled, 0 opaque cores), other 0.5; meanwhile the process made about 873 allocations, 286.9 KB, 0 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 7 took 6.8 ms: build 0.0 (2 passes), layout 0.0, paint 0.6, present 1.0 (drawn on the GPU: 1905 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 5.2; meanwhile the process made about 2024 allocations, 274.9 KB, 0 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 8 took 1.0 ms: build 0.0, layout 0.5, paint 0.0, present 0.5 (drawn on the GPU: 1905 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 0.0; meanwhile the process made about 1605 allocations, 95.0 KB, 0 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 9 took 5.2 ms: build 0.0 (2 passes), layout 1.0, paint 1.0, present 1.0 (drawn on the GPU: 1775 instances in 86 batches (0 opaque; by class general 19, plain 9, fill 33, shadow 16, glyph 0, subpixel 9, image 0), 69 ops culled, 0 opaque cores), other 2.1; meanwhile the process made about 7905 allocations, 378.3 KB, 36 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 10 took 5.2 ms: build 1.0 (2 passes), layout 1.0, paint 1.0, present 2.1 (drawn on the GPU: 4175 instances in 89 batches (0 opaque; by class general 20, plain 10, fill 34, shadow 16, glyph 0, subpixel 9, image 0), 69 ops culled, 0 opaque cores), other 0.0; meanwhile the process made about 8516 allocations, 5847.0 KB, 12 text layouts; GC: 1 cycles ended, 0.0 ms of assists
2026/12/03 22:52:39 mygo: frame 11 took 2.7 ms: build 0.0 (2 passes), layout 0.5, paint 0.5, present 0.5 (drawn on the GPU: 1905 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 1.1; meanwhile the process made about 639 allocations, 218.5 KB, 0 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 12 took 1.5 ms: build 0.5, layout 0.0, paint 0.5, present 0.5 (drawn on the GPU: 1905 instances in 68 batches (0 opaque; by class general 18, plain 8, fill 27, shadow 8, glyph 0, subpixel 7, image 0), 1 ops culled, 0 opaque cores), other 0.0; meanwhile the process made about 1329 allocations, 91.3 KB, 0 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 13 took 2.6 ms: build 0.0 (2 passes), layout 1.0, paint 0.0, present 1.0 (drawn on the GPU: 1339 instances in 53 batches (0 opaque; by class general 12, plain 4, fill 25, shadow 8, glyph 0, subpixel 4, image 0), 1 ops culled, 0 opaque cores), other 0.5; meanwhile the process made about 2781 allocations, 132.1 KB, 14 text layouts; no GC
2026/12/03 22:52:39 mygo: frame 14 took 3.2 ms: build 0.0 (2 passes), layout 1.0, paint 1.0, present 0.6 (drawn on the GPU: 1409 instances in 53 batches (0 opaque; by class general 12, plain 4, fill 25, shadow 8, glyph 0, subpixel 4, image 0), 1 ops culled, 0 opaque cores), other 0.5; meanwhile the process made about 1828 allocations, 187.2 KB, 10 text layouts; no GC
```
Steady-state interaction frames stay well within the `8.33 ms` (120Hz) frame budget (`1.0–3.2 ms` steady, `5.2 ms` with native QR GPU fill of `4,175` instances).

---

## 4. Multi-Host E2E, Full Go Test Suite & Non-Intrusive Harness Probes

### 4.1 Multi-Host E2E & Core Package Checks
- `go test -count=1 -v ./internal/daemon/... -run TestDaemonAndClientPoolEndToEndIntegration`: **PASS** (`1.83s`)
- `go test -count=1 ./internal/client/... ./pkg/mobile/...`: **PASS** (`1.410s` / `0.973s`)
- `go vet ./...`: **Exit 0** (zero diagnostics)
- `go test -count=1 ./...`: **19/19 testable packages PASS** (plus 2 packages with `[no test files]`):
  - `apps/desktop` (`[no test files]`), `apps/desktop/internal/gui` (`5.296s`), `apps/desktop/locales` (`0.434s`), `cmd/skein-relay` (`1.757s`), `cmd/skeind` (`1.288s`), `internal/adapter` (`0.475s`), `internal/adapter/acp` (`1.032s`), `internal/adapter/codex` (`4.816s`), `internal/adapter/omp` (`1.095s`), `internal/adapter/pty` (`0.834s`), `internal/client` (`1.701s`), `internal/config` (`0.455s`), `internal/daemon` (`11.604s`), `internal/relay` (`0.842s`), `internal/store` (`0.653s`), `internal/transport` (`0.548s`), `internal/transport/pairmodel` (`[no test files]`), `internal/vim` (`0.401s`), `internal/worktree` (`17.653s`), `pkg/mobile` (`0.961s`), `pkg/protocol` (`0.384s`).

### 4.2 Non-Intrusive 4-Harness Local Probes
Executed strictly with read-only `--version` (and `acp --help` for `agy`; **never `-p` / `--print`**):

| Harness | Command Probed | Observed Output | Driver Resolution Check |
| --- | --- | --- | --- |
| **Codex** | `C:\Users\mysta\scoop\apps\nodejs-lts\current\bin\codex.cmd --version` | `codex-cli 0.172.0` | `internal/adapter/codex/driver.go` probes `.exe`/`.cmd`/`.bat` via `PATH` & `scoop` fallback dirs |
| **OMP** | `C:\Users\mysta\AppData\Local\Tern\omp\bin\omp.exe --version` | `omp/19.1.1` | `internal/adapter/omp/driver.go` probes `PATH` & `%LOCALAPPDATA%\Tern\omp\bin` |
| **OpenCode** | `C:\Users\mysta\scoop\apps\nodejs-lts\current\bin\opencode.cmd --version` | `1.19.6` | `internal/adapter/process.go` resolves `PATH` `.cmd` and unwraps `opencode.exe` if present |
| **Antigravity** | `C:\Users\mysta\AppData\Local\agy\bin\agy.exe --version` & `acp --help` | `1.5.22`; `acp` flags include `--stdio` and `--disable-telemetry` | `internal/adapter/acp/driver.go` probes `%LOCALAPPDATA%\agy\bin` with `["--version"]` only |

---

## 5. Cross-Platform `CGO_ENABLED=0` Binary Matrix

Verified via `scripts/check-cross-compile.ps1` and `scripts/build-daemon-linux.ps1`:

| Target (`CGO_ENABLED=0`) | `skeind` Size | `skein-relay` Size | `apps/desktop` Size | Status |
| --- | --- | --- | --- | --- |
| `windows/amd64` | `14.32 MB` | `6.91 MB` | `26.57 MB` | **OK** |
| `darwin/arm64` | `13.4 MB` | `6.35 MB` | `24.38 MB` | **OK** |
| `darwin/amd64` | `14.25 MB` | `6.88 MB` | `26.36 MB` | **OK** |
| `linux/amd64` | `14.13 MB` | `6.71 MB` | `25.47 MB` | **OK** |
| `linux/arm64` | `13.25 MB` | `6.19 MB` | *(headless Linux build script)* | **OK** |

---

## 6. Architecture, Security & i18n Compliance Matrix

| Red-Line Invariant | Verification Method | Result |
| --- | --- | --- |
| **Zero `github.com/egoist/mygo` outside `apps/desktop`** | `go list -deps ./cmd/skeind ./cmd/skein-relay ./pkg/... ./internal/... \| Select-String "mygo"` | **PASS** (0 matches) |
| **Zero Electron / WebView / `ui.Page` / JS Bundlers** | `rg -n -i "(electron\|webview\|ui\.Page\|NewPage\(\|package\.json\|webpack\|vite\.config\|esbuild)" apps/ cmd/ pkg/ internal/ scripts/` | **PASS** (`mygo.json` has `"webview": false`; only comments/docs referencing "zero WebView") |
| **Zero Telemetry SDKs / Analytics Endpoints** | `rg` across `go.mod`, `apps/`, `cmd/`, `pkg/`, `internal/` | **PASS** (0 SDKs/endpoints; only `ZeroTelemetry: true` flags and `--disable-telemetry`) |
| **Strict Antigravity Compliance (Zero `agy -p` / `--print`)** | `rg` across entire repo + inspection of `internal/adapter/adapter.go`, `internal/adapter/acp/driver.go`, `internal/adapter/pty/pty.go` | **PASS** (`ValidateAntigravityArgs` & `validatePTYCommandCompliance` block `-p`/`--print` with `ErrAntigravityPrintBlocked`) |
| **P1-5 Non-Bypassable Security Blocking Modal** | Inspection of `apps/desktop/internal/gui/overlays.go:977-1063`, `app.go:1697-1703`, `internal/client/pool.go:784-800`, `internal/transport/{wss,ssh,relay_e2ee}.go` | **PASS** (`ErrCertFingerprintMismatch` & `ErrRelayE2EEAuthFailed` forbid fallback & `<Esc>`; modal exposes **only** `Disconnect & Close` and `Re-enter Pairing Code / Update Host Pin`; zero `InsecureIgnoreHostKey`; `InsecureSkipVerify` in `wss.go`/`pty_conn.go` enforces constant-time SHA-256 `VerifyConnection` leaf pin) |
| **Bilingual Parity (`en-US` / `zh-CN`)** | `mygo.exe i18n check apps/desktop` | **PASS** (`142 messages in en-US, zh-CN`, 0 errors) |

---

## 7. Non-Blocking Observations (Low-Severity Polish Items)

No red-line, security, stability, or build blockers were found. The following three minor polish items are recorded for Coordinator follow-up:

1. **Pairing Modal Copy Button No-Op**: `apps/desktop/internal/gui/overlays.go:881-888` (`btn-copy-pair-code`) evaluates `_ = b.OneTimeCode` on click without copying `b.OneTimeCode` to the system clipboard.
2. **Harness Override Key Doc/Code Mismatch**: `docs/customization.md:72` documents `[harnesses.antigravity]`, whereas `cmd/skeind/drivers.go:16` reads `cfg.Harnesses["agy"].Binary` (no alias fallback between `"antigravity"` and `"agy"`).
3. **Picker Action Subtitles in `zh-CN`**: `apps/desktop/internal/gui/picker.go:101` renders `spec.Description` from `ActionRegistry` (`app.go:900-1058`), which currently remains in English under `zh-CN` while all Picker UI chrome, categories, tabs, and hosts are localized.
