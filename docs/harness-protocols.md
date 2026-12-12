# Skein Harness Wire Protocols & Adapter Specification

> **Status**: Verified Normative Specification (Wave 1 / Step 1A)  
> **Target Module**: `github.com/xinghe98/skein` (`internal/adapter/*` -> `pkg/protocol`)  
> **Evidence Baseline**:
> - **Codex CLI**: `codex-cli 0.172.0` (`codex app-server generate-json-schema` + live stdio handshake probe)
> - **OMP**: `omp/19.1.1` (embedded `omp://rpc.md`, `omp://approval-mode.md`, compiled JS RPC dispatcher inspection + live `--mode rpc` stdio probe)
> - **OpenCode**: `1.19.6` (`opencode acp --help` + live `initialize` / `session/new` stdio probe)
> - **Antigravity**: `1.5.22` (`agy.exe --version` + `agy.exe acp --help` — strict zero `-p`/`--print` compliance)
> - **Factory Droid**: `1.17.2` (`droid --version` + live `droid exec --output-format acp --cwd <cwd>` `initialize` / `_factory/models/list` / `session/new` stdio probe)
> - **ACP Go SDK**: `github.com/coder/acp-go-sdk v0.20.0` (`ProtocolVersionNumber = 1`, `SchemaVersion = "1.32.0"`)

This document specifies the exact subprocess invocation, wire framing, JSON schemas, capability negotiation, bidirectional approval correlation, canonical `pkg/protocol` event normalization, and shutdown lifecycle for all five structured agent harnesses supported by `skeind`. Wave 2 adapter implementations (`internal/adapter/acp`, `internal/adapter/codex`, `internal/adapter/omp`) MUST conform strictly to these rules.

---

## 1. Cross-Platform Subprocess Lifecycle, Executable Resolution & Isolation

### 1.1 Cross-Platform Executable Resolution Table

On Windows, Node.js / Scoop / npm global `bin` directories place **three** sibling files side-by-side for npm-packaged CLIs (`codex`, `opencode`):
1. `<name>` (extensionless POSIX `#!/bin/sh` script — fails on Windows `CreateProcess` with `%1 is not a valid Win32 application`)
2. `<name>.ps1` (PowerShell script — **MUST NEVER** be passed directly to `exec.CommandContext`, and fails under restricted execution policies)
3. `<name>.cmd` (Windows batch shim — valid `CreateProcess` target via `cmd.exe`, which spawns child `node.exe` or native `.exe`)

| `protocol.HarnessKind` | Logical Binary | Verified Local Version | macOS / Linux Resolution (`PATH` + Fallbacks) | Windows Resolution Priority (`.exe` > `.cmd` > `.bat` ONLY) | Underlying Child Process on Windows |
| --- | --- | --- | --- | --- | --- |
| `HarnessCodex` (`"codex"`) | `codex` | `codex-cli 0.172.0` | `exec.LookPath("codex")`, `~/.npm-global/bin/codex`, `/opt/homebrew/bin/codex`, `/usr/local/bin/codex` | `codex.exe` -> `codex.cmd` -> `codex.bat` (verified: `...\nodejs-lts\current\bin\codex.cmd`) | `cmd.exe` -> `node.exe ...\node_modules\@openai\codex\bin\codex.js` |
| `HarnessOMP` (`"omp"`) | `omp` | `omp/19.1.1` | `exec.LookPath("omp")`, `~/.local/bin/omp`, `/opt/homebrew/bin/omp` | `omp.exe` -> `omp.cmd` -> `omp.bat` (verified: `%LOCALAPPDATA%\Tern\omp\bin\omp.exe`) | Native Bun-compiled `omp.exe` (direct child, no wrapper) |
| `HarnessOpenCode` (`"opencode"`) | `opencode` | `1.19.6` | `exec.LookPath("opencode")`, `~/.opencode/bin/opencode`, `/opt/homebrew/bin/opencode` | `opencode.exe` -> `opencode.cmd` -> `opencode.bat` (verified: `...\nodejs-lts\current\bin\opencode.cmd` or direct `...\node_modules\opencode-ai\bin\opencode.exe`) | `cmd.exe` -> `opencode.exe` (or direct `opencode.exe` if unwrapped) |
| `HarnessAntigravity` (`"agy"`) | `agy` | `1.5.22` | `exec.LookPath("agy")`, `~/.local/bin/agy`, `/Applications/Antigravity.app/Contents/Resources/app/bin/agy` | `agy.exe` -> `agy.cmd` -> `agy.bat` (verified: `%LOCALAPPDATA%\agy\bin\agy.exe`) | Native `agy.exe` |
| `HarnessDroid` (`"droid"`) | `droid` | `1.17.2` | `exec.LookPath("droid")`, `~/bin/droid`, `~/.local/bin/droid`, `~/.factory/bin/droid`, `/opt/homebrew/bin/droid`, `/usr/local/bin/droid` | `droid.exe` -> `droid.cmd` -> `droid.bat` (fallbacks: `~/bin`, `~/.local/bin`, `~/.factory/bin`, `%LOCALAPPDATA%\factory\bin`, `%APPDATA%\npm`) | Native `droid.exe` (direct child) |

#### Normative `ResolveHarnessBinary` Rules (`internal/adapter`)

1. **Strict Windows Extension Allowlist**: On `runtime.GOOS == "windows"`, `ResolveHarnessBinary(override string, baseName string, fallbackDirs []string)` MUST ignore system `PATHEXT` entries such as `.PS1`, `.VBS`, or `.JS`, and MUST probe strictly in the order **`.exe` -> `.cmd` -> `.bat`**.
2. **`SessionConfig.BinaryOverride` Sanitization**:
   - If a user supplies `BinaryOverride` on Windows without an extension (e.g. `C:\Users\...\bin\codex`), check `override + ".exe"`, `override + ".cmd"`, `override + ".bat"` before rejecting.
   - If `strings.EqualFold(filepath.Ext(override), ".ps1")`, check sibling `.exe` / `.cmd` in the same directory; if none exists, return `protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrHarnessUnavailable, "PowerShell .ps1 shims cannot be executed directly; use .exe or .cmd", ...)`.
3. **Optional Direct `.exe` Fast-Path for `opencode.cmd`**: On Windows, if the resolved path is `<dir>\opencode.cmd` and `<dir>\node_modules\opencode-ai\bin\opencode.exe` exists on disk, the adapter MAY invoke `opencode.exe` directly to eliminate intermediate `cmd.exe` process-wrapping overhead.

### 1.2 `stderr` Ring-Buffer Isolation

All five harnesses write non-protocol diagnostics to `stderr`:
- **Codex** writes Rust `tracing` lines (e.g. `2026-... ERROR codex_app_server_transport::transport: ...`) to `stderr`.
- **OMP** mirrors session persistence warnings/errors (`process.stderr.write(...)`) to `stderr`.
- **OpenCode / Antigravity / Droid** write runtime warnings, stack traces, and `--print-logs` output to `stderr`.

**Mandatory Rule**:
- `cmd.Stdout` MUST be exclusively owned by the NDJSON protocol reader (`io.ReadCloser`). **NEVER** merge `cmd.Stderr` into `cmd.Stdout`.
- `cmd.Stderr` MUST be attached to a thread-safe bounded circular ring buffer (`64 KiB` per session). When a subprocess exits non-zero or fails handshake, attach the UTF-8 tail (up to `4 KiB`, sanitized) in `RPCError.Args["stderr_tail"]` when emitting `EventSessionError` or returning `ErrHarnessUnavailable`.

### 1.3 Antigravity Compliance Gate (Non-Negotiable Red Line)

Per `AGENTS.md` Red Line #3 and `internal/adapter/adapter.go`:
1. Antigravity MUST ONLY be invoked with `args := adapter.AntigravityACPArgs()` (`[]string{"acp", "--stdio", "--disable-telemetry"}`, plus optional workspace flags `--add-dir <path>` if needed).
2. Every spawn site for `protocol.HarnessAntigravity` MUST call `if err := adapter.ValidateAntigravityArgs(args); err != nil { return nil, err }` **immediately prior to `exec.CommandContext`**, even during `Driver.Probe` (where `Probe` uses ONLY `[]string{"--version"}` via a dedicated read-only version probe helper, **NEVER** `-p` or `--print`).
3. Passing `-p`, `--print`, `-p=...`, or `--print=...` is unconditionally blocked with `CodePolicyViolation` (`-32009`) and `ErrAntigravityPrintBlocked` (`"ERR_ANTIGRAVITY_PRINT_BLOCKED"`).

### 1.4 Subprocess Environment Hygiene

Construct `cmd.Env` from `os.Environ()` overlaid with deterministic headless defaults, then overlaid with `cfg.ExtraEnv`:

| Variable | Value | Purpose |
| --- | --- | --- |
| `NO_COLOR` | `"1"` | Suppresses ANSI escape sequences in diagnostic messages and tool outputs |
| `TERM` | `"dumb"` | Prevents harnesses or child tools from probing TTY capabilities |
| `CI` | *(preserve user env; do NOT force `"true"`)* | Some harnesses alter git/test tool behavior if `CI=true` is forced |
| `PI_NO_TITLE` | `"1"` *(OMP only)* | Prevents terminal title OSC sequences |
| `OPENCODE_DISABLE_AUTOUPDATE` | `"1"` *(OpenCode only)* | Prevents background self-update stalls on headless/stdio startup |

### 1.5 3-Stage Graceful Subprocess Shutdown & Windows Job Object Containment

Every `SessionHandle.Close()` implementation MUST execute a deterministic 3-stage teardown so neither orphan `node.exe`/`opencode.exe` grandchildren nor zombie processes survive session closure or `skeind` shutdown:

1. **Stage 1 — Protocol EOF (`0 ms` .. `1500 ms`)**:
   - Cancel active turn/permission contexts locally.
   - Close `stdin` (`_ = stdinPipe.Close()`).
   - **CRITICAL**: Keep the `stdout` reader goroutine draining until `io.EOF`! (OMP explicitly waits to flush pending output frames before exiting on `stdin` EOF; closing or abandoning `stdout` without reading deadlocks OMP's graceful exit.)
   - Wait up to `1500 ms` on `cmd.Wait()`.
2. **Stage 2 — Soft Termination Signal (`1500 ms` .. `3500 ms`)**:
   - **Unix (`darwin`, `linux`)**: Put child in its own process group at spawn (`SysProcAttr{Setpgid: true}`) and send `syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)`.
   - **Windows (`windows`)**: Spawn with `SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW}` and send `GenerateConsoleCtrlEvent(CTRL_BREAK_EVENT, uint32(cmd.Process.Pid))`.
   - Wait up to `2000 ms` on `cmd.Wait()`.
3. **Stage 3 — Hard Kill & Process-Tree Sweep (`>= 3500 ms`)**:
   - **Unix**: `syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)`.
   - **Windows**: Assign every spawned subprocess handle at startup to a per-session Windows Job Object configured with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE` (`CloseHandle(jobHandle)` atomically terminates `cmd.exe` AND its child `node.exe` / `opencode.exe` / grandchild tool processes). If Job Object creation fails in restricted sandboxes, fall back to `cmd.Process.Kill()` + `exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()`.

---

## 2. Unified `protocol.Capabilities` & `protocol.AccessMode` Matrices

### 2.1 Static Probe Baseline + Dynamic Session Capability Matrix

UI components in `apps/*` render controls strictly from `session.Capabilities` (`pkg/protocol/capabilities.go`), never branching on `HarnessKind`. Adapters MUST advertise the **Static Probe Baseline** in `Driver.Probe()` and refine capabilities dynamically during `StartSession()` handshake, emitting `EventSessionUpdated` whenever capabilities or active model/mode change.

| Capability Field (`pkg/protocol`) | Codex (`codex app-server`) | OMP (`omp --mode rpc`) | OpenCode ACP (`opencode acp`) | Antigravity ACP (`agy acp`) | Factory Droid ACP (`droid exec --output-format acp`) | Dynamic Renegotiation Source |
| --- | --- | --- | --- | --- | --- | --- |
| `CanSteer` (`can_steer`) | **`true`** (`turn/steer`) | **`true`** (`{"type":"steer"}`) | **`false`** *(unless `_session/steering` or `promptWhileRunning` advertised)* | **`true`** *(concurrent `session/prompt` steer)* | **Dynamic (`true` on v1.17.2)** *(concurrent `session/prompt` via `_meta.factory.promptWhileRunning`)* | ACP: `initResp.Meta.steering.supported` or `initResp.AgentCapabilities.Meta.factory.promptWhileRunning` (always `true` for Antigravity) |
| `CanResume` (`can_resume`) | **`true`** (`thread/resume`) | **`true`** (`--resume` / `switch_session` / `open_session`) | **Dynamic** (`true` on v1.19.6) | **Dynamic** | **Dynamic** (`true` on v1.17.2: `loadSession` + `sessionCapabilities.resume`) | ACP: `initResp.AgentCapabilities.LoadSession \|\| initResp.AgentCapabilities.SessionCapabilities.Resume != nil` |
| `SupportsThinking` (`supports_thinking`) | **`true`** (`item/reasoning/*`) | **`true`** (`thinking_delta` + `thinkingLevels`) | **`true`** (`agent_thought_chunk`) | **`true`** (`agent_thought_chunk`) | **`true`** (`agent_thought_chunk` + `reasoning_effort` configOption) | Codex: model `supportedReasoningEfforts`; OMP: `state.thinkingLevels`; ACP: `agent_thought_chunk` + `category == "thought_level"` / `id == "reasoning_effort"` |
| `SupportsApprovals` (`supports_approvals`) | **`true`** (`item/*/requestApproval`) | **`true`** (`extension_ui_request`) | **`true`** (`session/request_permission`) | **`true`** (`session/request_permission`) | **`true`** (`session/request_permission`) | Static `true` across all 5 structured harnesses |
| `SupportsModelSwitch` (`supports_model_switch`) | **`true`** (`turn/start.model` + `model/list`) | **`true`** (`set_model` + `get_available_models`) | **Dynamic** (`true` when `model` configOption present) | **Dynamic** (`true` when `model` configOption present) | **Dynamic** (`true` on v1.17.2; `model` configOption + `_factory/models/list`) | ACP: `NewSessionResponse.ConfigOptions` contains a `select` with `Category == "model"` or `Id == "model"` |
| `SupportsCancel` (`supports_cancel`) | **`true`** (`turn/interrupt`) | **`true`** (`{"type":"abort"}`) | **`true`** (`session/cancel`) | **`true`** (`session/cancel`) | **`true`** (`session/cancel`) | Static `true` across all 5 structured harnesses |

### 2.2 `protocol.AccessMode` Wire Mapping Across All 5 Harnesses

| `protocol.AccessMode` | Semantic Contract in Skein | Codex (`approvalPolicy` + `sandbox`) | OMP (`--approval-mode` + Adapter Policy) | OpenCode ACP (`mode` ConfigOption / Permission Policy) | Antigravity ACP (`mode` ConfigOption / `SetSessionMode` + Permission Policy) | Factory Droid ACP (`autonomy_level` ConfigOption + Permission Policy) |
| --- | --- | --- | --- | --- | --- | --- |
| `AccessAsk` (`"ask"`) | Read-only tools auto-run; file edits, shell commands, network & mutating MCP prompt user | `approvalPolicy: "untrusted"`, `sandbox: "workspace-write"` | `--approval-mode default`; forward all `extension_ui_request` prompts to `ApprovalGate` | Mode `"build"` (default); forward all `session/request_permission` calls to `ApprovalGate` | Default agent mode; forward all `session/request_permission` calls to `ApprovalGate` | `autonomy_level: "normal"` (synced immediately after `session/new` even if Droid defaults to `"auto-medium"`); forward `session/request_permission` to `ApprovalGate` |
| `AccessAutoEdit` (`"auto_edit"`) | Workspace file edits auto-approved; shell commands & external actions prompt user | `approvalPolicy: "on-request"`, `sandbox: "workspace-write"` (auto-accept `item/fileChange/requestApproval` inside `WorktreePath`) | `--approval-mode autoEdit` (or `--approval-mode default` + adapter auto-approves workspace file-edit prompts) | Mode `"build"`; adapter auto-selects `allow_once` when `ToolCall.Kind == "edit"` inside `WorktreePath`, forwards `execute`/external to `ApprovalGate` | Adapter auto-selects `allow_once` when `ToolCall.Kind == "edit"` inside `WorktreePath`, forwards `execute`/external to `ApprovalGate` | `autonomy_level: "auto-low"` (fallback `"normal"`); adapter also auto-approves workspace-contained edits and escalates external/shell actions |
| `AccessFullAuto` (`"full_auto"`) | Autonomous execution within session policy without interactive blocks | `approvalPolicy: "never"`, `sandbox: "danger-full-access"` (or `"workspace-write"` if host-restricted) | `--approval-mode yolo` (or adapter auto-approves all tool approval `extension_ui_request`s) | Mode `"build"`; adapter auto-selects `allow_once` on `session/request_permission` | Adapter auto-selects `allow_once` on `session/request_permission` | `autonomy_level: "auto-high"` (fallback `"auto-medium"`, `"auto-low"`); adapter auto-selects `allow_once` on `session/request_permission` |
| `AccessPlan` (`"plan"`) | Read-only exploration & structured plan authoring; mutating edits/commands denied | `approvalPolicy: "untrusted"`, `sandbox: "read-only"` | `--approval-mode plan` (read-only system prompt & policy) | `SetSessionConfigOption(configId="mode", value="plan")` (verified on OpenCode 1.19.6); reject mutating `RequestPermission` | Switch to `"plan"` mode if advertised in `ConfigOptions`/`Modes`; reject mutating `RequestPermission` | `autonomy_level: "spec"` (`SetSessionConfigOption(configId="autonomy_level", value="spec")`); reject mutating `RequestPermission` |

### 2.3 `ContextAttachment` & `InlineAnnotation` Serialization Contract

When `TurnRequest.Attachments` or `SteerRequest.Annotations` are non-empty:
- **Codex**:
  - Image files (`Kind == "file"` with `.png`/`.jpg`/`.jpeg`/`.webp`/`.gif` extension): encode as native `{"type": "localImage", "path": "<absPath>"}` in `input[]`.
  - Code files (`Kind == "file"` without range): encode as native `{"type": "mention", "name": "<basename>", "path": "<absPath>"}` plus optional fenced snippet if `Content != ""`.
  - Ranges & diff annotations (`Kind == "range" | "diff_annotation"` or `InlineAnnotation`): format deterministic XML-tagged context blocks prepended to the text `UserInput` (`<context_attachment path="..." lines="10-25">...</context_attachment>` / `<diff_review_note file="..." side="new" line="42">...</diff_review_note>`).
- **OMP**:
  - Inline base64 images (`images: [{"type": "image", "data": "<base64>", "mimeType": "image/png"}]`) + `@relative/path` or `<context_attachment>` blocks in `message`.
- **OpenCode ACP / Antigravity ACP / Factory Droid ACP**:
  - When `initResp.AgentCapabilities.PromptCapabilities.EmbeddedContext == true` (verified `true` on OpenCode 1.19.6 and Factory Droid 1.17.2): encode `ContextAttachment` as `acp.ResourceBlock(acp.EmbeddedResourceResource{TextResourceContents: &acp.TextResourceContents{Uri: "file:///...", Text: content}})` or `acp.ResourceLinkBlock(name, fileURI)`.
  - When `PromptCapabilities.Image == true`: encode image attachments via `acp.ImageBlock(base64Data, mimeType)`.
  - Otherwise fall back to `acp.TextBlock(...)` with deterministic `<context_attachment>` formatting.

---

## 3. Harness 1: Codex (`codex app-server --stdio`)

### 3.1 Invocation, Environment & Wire Framing Nuances

- **Binary**: `codex` (verified: `codex-cli 0.172.0`)
- **Exact CLI Args**:
  ```text
  codex app-server --listen stdio:// -c analytics.enabled=false
  ```
  *(Note: `--listen stdio://` is the default transport of `codex app-server`; `--stdio` is also accepted by `codex-cli 0.172.0` as an alias. Analytics are disabled by default in `app-server` unless `--analytics-default-enabled` is passed, and `-c analytics.enabled=false` locks it off explicitly.)*
- **Working Directory**: `cmd.Dir = cfg.WorktreePath`
- **Framing Delimiter**: Newline-delimited JSON (`\n`), UTF-8, single compact JSON object per line.
- **CRITICAL WIRE NUANCES (Verified Live & via Generated Schemas)**:
  1. **Outbound Frames OMIT `"jsonrpc": "2.0"`**: Unlike standard JSON-RPC 2.0 servers, `codex app-server` omits the `"jsonrpc"` key on all responses, server notifications, and server->client requests (verified in `JSONRPCMessage.json` and live probe). Inbound client frames MAY omit `"jsonrpc"` or include `"jsonrpc": "2.0"`. **The Go decoder MUST NOT require `jsonrpc == "2.0"`**.
  2. **Zero Blank Lines on `stdin`**: Writing an empty `\n` causes `codex_app_server_transport` to emit `Failed to deserialize JSONRPCMessage: EOF while parsing a value at line 1 column 0` on `stderr`. Never send trailing blank lines.
  3. **Scanner Buffer Size**: Set `bufio.Scanner` buffer to `1 MiB` initial / `32 MiB` max to accommodate large `turn/diff/updated` unified patches and `model/list` catalogs.
  4. **Mandatory `initialized` Gate**: Server rejects any request sent before the client sends `{"method": "initialized"}` after receiving the `initialize` response.

### 3.2 Handshake, Turn, Steer & Approval Sequence Diagram

```mermaid
sequenceDiagram
    autonumber
    participant S as skeind (CodexAdapter)
    participant C as codex app-server (stdio)
    participant G as ApprovalGate / UI

    S->>C: {"id":1,"method":"initialize","params":{"clientInfo":{"name":"skein","title":"Skein","version":"0.1.0"},"capabilities":{"experimentalApi":true}}}
    C-->>S: {"id":1,"result":{"userAgent":"...","codexHome":"...","platformFamily":"windows","platformOs":"windows"}}
    S->>C: {"method":"initialized"}

    S->>C: {"id":2,"method":"model/list","params":{"includeHidden":false}}
    C-->>S: {"id":2,"result":{"data":[{"id":"gpt-5.3-codex","displayName":"GPT-5.3 Codex","isDefault":true,...}],"nextCursor":null}}

    alt New Session (ResumeToken == "")
        S->>C: {"id":3,"method":"thread/start","params":{"cwd":"...","model":"...","approvalPolicy":"on-request","sandbox":"workspace-write","approvalsReviewer":"user"}}
        C-->>S: {"id":3,"result":{"thread":{"id":"thr_abc",...},"model":"...","approvalPolicy":"on-request","sandbox":{"type":"workspaceWrite",...}}}
        C-->>S: {"method":"thread/started","params":{"thread":{"id":"thr_abc",...}}}
    else Resume Session (ResumeToken != "")
        S->>C: {"id":3,"method":"thread/resume","params":{"threadId":"thr_abc","cwd":"..."}}
        C-->>S: {"id":3,"result":{"thread":{"id":"thr_abc",...},...}}
    end

    S->>C: {"id":4,"method":"turn/start","params":{"threadId":"thr_abc","input":[{"type":"text","text":"Fix failing test"}]}}
    C-->>S: {"id":4,"result":{"turn":{"id":"turn_1","status":"inProgress","items":[],"error":null}}}
    C-->>S: {"method":"turn/started","params":{"threadId":"thr_abc","turn":{"id":"turn_1","status":"inProgress","items":[]}}}

    C-->>S: {"method":"item/started","params":{"threadId":"thr_abc","turnId":"turn_1","item":{"type":"reasoning","id":"rs_1","summary":[],"content":[]}}}
    C-->>S: {"method":"item/reasoning/summaryTextDelta","params":{"threadId":"thr_abc","turnId":"turn_1","itemId":"rs_1","summaryIndex":0,"delta":"Inspecting test..."}}

    C-->>S: {"method":"item/started","params":{"threadId":"thr_abc","turnId":"turn_1","item":{"type":"commandExecution","id":"call_1","command":"go test ./...","cwd":"...","status":"inProgress","commandActions":[]}}}
    C->>S: {"id":90,"method":"item/commandExecution/requestApproval","params":{"threadId":"thr_abc","turnId":"turn_1","itemId":"call_1","command":"go test ./...","cwd":"...","reason":"Needs shell execution"}}
    S->>G: Emit(approval.requested) + RequestApproval(...)
    G-->>S: ApprovalResolution{Decision: "approve_once"}
    S-->>C: {"id":90,"result":{"decision":"accept"}}
    S->>G: Emit(approval.resolved)
    C-->>S: {"method":"serverRequest/resolved","params":{"threadId":"thr_abc","requestId":90}}

    C-->>S: {"method":"item/commandExecution/outputDelta","params":{"threadId":"thr_abc","turnId":"turn_1","itemId":"call_1","delta":"ok  \tpkg/protocol\t0.04s\n"}}
    C-->>S: {"method":"item/completed","params":{"threadId":"thr_abc","turnId":"turn_1","item":{"type":"commandExecution","id":"call_1","status":"completed","exitCode":0,"durationMs":420,...}}}

    opt Mid-Turn Steer
        S->>C: {"id":5,"method":"turn/steer","params":{"threadId":"thr_abc","expectedTurnId":"turn_1","input":[{"type":"text","text":"Also add edge-case test"}]}}
        C-->>S: {"id":5,"result":{"turnId":"turn_1"}}
    end

    C-->>S: {"method":"turn/diff/updated","params":{"threadId":"thr_abc","turnId":"turn_1","diff":"diff --git a/foo_test.go b/foo_test.go\n..."}}
    C-->>S: {"method":"item/started","params":{"threadId":"thr_abc","turnId":"turn_1","item":{"type":"agentMessage","id":"msg_1","text":"","phase":"final_answer"}}}
    C-->>S: {"method":"item/agentMessage/delta","params":{"threadId":"thr_abc","turnId":"turn_1","itemId":"msg_1","delta":"Fixed and verified."}}
    C-->>S: {"method":"item/completed","params":{"threadId":"thr_abc","turnId":"turn_1","item":{"type":"agentMessage","id":"msg_1","text":"Fixed and verified.","phase":"final_answer"}}}
    C-->>S: {"method":"thread/tokenUsage/updated","params":{"threadId":"thr_abc","turnId":"turn_1","tokenUsage":{"last":{"inputTokens":1240,"outputTokens":310,"reasoningOutputTokens":95,"cachedInputTokens":800,"totalTokens":1550},"total":{...}}}}
    C-->>S: {"method":"turn/completed","params":{"threadId":"thr_abc","turn":{"id":"turn_1","status":"completed","durationMs":3120,"items":[],"error":null}}}
```

### 3.3 Verified Wire Frame Examples (Codex `v2` Schema)

#### Client -> Server Requests & Notifications

```json
{"id":1,"method":"initialize","params":{"clientInfo":{"name":"skein","title":"Skein","version":"0.1.0"},"capabilities":{"experimentalApi":true}}}
```
```json
{"method":"initialized"}
```
```json
{"id":2,"method":"thread/start","params":{"cwd":"C:\\Users\\mysta\\Documents\\skein","model":"gpt-5.3-codex","approvalPolicy":"on-request","sandbox":"workspace-write","approvalsReviewer":"user"}}
```
```json
{"id":3,"method":"thread/resume","params":{"threadId":"01972e4a-8c90-7b12-9a11-3f44d28b1c01","cwd":"C:\\Users\\mysta\\Documents\\skein"}}
```
```json
{"id":4,"method":"thread/fork","params":{"threadId":"01972e4a-8c90-7b12-9a11-3f44d28b1c01","cwd":"C:\\Users\\mysta\\Documents\\skein-wt2"}}
```
```json
{"id":5,"method":"turn/start","params":{"threadId":"01972e4a-8c90-7b12-9a11-3f44d28b1c01","input":[{"type":"text","text":"Refactor adapter binary lookup"}],"effort":"high"}}
```
```json
{"id":6,"method":"turn/steer","params":{"threadId":"01972e4a-8c90-7b12-9a11-3f44d28b1c01","expectedTurnId":"turn_01","input":[{"type":"text","text":"Reject .ps1 shims on Windows"}]}}
```
```json
{"id":7,"method":"turn/interrupt","params":{"threadId":"01972e4a-8c90-7b12-9a11-3f44d28b1c01","turnId":"turn_01"}}
```

#### Server -> Client Responses, Notifications & Approval Requests (Note: No `"jsonrpc"` field)

```json
{"id":1,"result":{"userAgent":"skein/0.172.0 (Windows 10.0.26300; x86_64) dumb (skein; 0.1.0)","codexHome":"C:\\Users\\mysta\\.codex","platformFamily":"windows","platformOs":"windows"}}
```
```json
{"method":"turn/plan/updated","params":{"threadId":"01972e4a-8c90-7b12-9a11-3f44d28b1c01","turnId":"turn_01","explanation":"Updating Windows lookup","plan":[{"step":"Probe .exe/.cmd/.bat","status":"inProgress"},{"step":"Add unit tests","status":"pending"}]}}
```
```json
{"id":42,"method":"item/fileChange/requestApproval","params":{"threadId":"01972e4a-8c90-7b12-9a11-3f44d28b1c01","turnId":"turn_01","itemId":"fc_09","reason":"Write outside sandbox root","grantRoot":"C:\\Users\\mysta\\Documents\\skein"}}
```
```json
{"id":42,"result":{"decision":"acceptForSession"}}
```

### 3.4 Exhaustive Mapping to All 16 `pkg/protocol.EventType` Constants

| # | `protocol.EventType` | Go Payload Struct | Codex Wire Source (`method` / `item.type`) | Exact Field-by-Field Mapping Rules |
| --- | --- | --- | --- | --- |
| 1 | `EventSessionCreated` (`"session.created"`) | `protocol.Session` | Emitted by `skeind` orchestrator after `thread/start` or `thread/fork` returns | Store `result.thread.id` as adapter `ResumeToken`; populate `Model: result.model`, `Capabilities` from Codex capability matrix |
| 2 | `EventSessionUpdated` (`"session.updated"`) | `protocol.Session` | `thread/name/updated` (`params.threadName`), `thread/status/changed`, `SetModel`, `SetAccessMode` | Update `Session.Title` from `params.threadName`; update `Session.Status` (`active` -> `running`, `active` + `waitingOnApproval` flag -> `waiting_approval`, `idle` -> `idle`, `systemError` -> `error`) |
| 3 | `EventTurnStarted` (`"turn.started"`) | `TurnStartedPayload` | `StartTurn` + `turn/started` (`params.turn.id`) | `TurnID`: `req.TurnID` (correlate internal `req.TurnID` <-> Codex `params.turn.id`); `Prompt`: `req.Prompt`; `Attachments`: `req.Attachments` |
| 4 | `EventTurnSteered` (`"turn.steered"`) | `TurnSteeredPayload` | `SteerTurn` -> `turn/steer` (`expectedTurnId`: active Codex `turn.id`) | `TurnID`: `req.TurnID`; `Instruction`: `req.Instruction`; `Annotations`: `req.Annotations` |
| 5 | `EventTurnCompleted` (`"turn.completed"`) | `TurnCompletedPayload` | `turn/completed` + latest cached `thread/tokenUsage/updated` (`tokenUsage.last`) | `StopReason`: `turn.status == "completed"` -> `"end_turn"`, `"interrupted"` -> `"cancelled"`, `"failed"` -> `"error"` (unless `turn.error.codexErrorInfo == "contextWindowExceeded"` -> `"max_tokens"`). `DurationMs`: `*turn.durationMs`. `Usage`: `{InputTokens: last.inputTokens, OutputTokens: last.outputTokens, ReasoningTokens: last.reasoningOutputTokens, CachedTokens: last.cachedInputTokens}` |
| 6 | `EventMessageDelta` (`"message.delta"`) | `MessageDeltaPayload` | `item/agentMessage/delta` | `MessageID`: `params.itemId`; `Role`: `protocol.RoleAssistant`; `Delta`: `params.delta` |
| 7 | `EventMessageCompleted` (`"message.completed"`) | `MessageCompletedPayload` | `item/completed` where `item.type == "agentMessage"` | `MessageID`: `item.id`; `Role`: `protocol.RoleAssistant`; `Content`: `item.text` |
| 8 | `EventThoughtDelta` (`"thought.delta"`) | `ThoughtDeltaPayload` | `item/reasoning/summaryTextDelta`, `item/reasoning/textDelta`, and `item/completed` (`item.type == "reasoning"`) | `ThoughtID`: `params.itemId`; `Delta`: `params.delta` (prefer `summaryTextDelta`; if `textDelta` also streams, emit both in arrival order); on `item/completed`, emit final `ThoughtDeltaPayload{ThoughtID: item.id, Completed: true, DurationMs: completedAtMs - startedAtMs}` |
| 9 | `EventWorkLogEntry` (`"worklog.entry"`) | `WorkLogPayload` | `item/started` & `item/completed` for `commandExecution`, `fileChange`, `webSearch`, `collabAgentToolCall`, `subAgentActivity` | `EntryID`: `item.id`; `Kind`: `"command"` (`commandExecution`), `"edit"` (`fileChange`), `"search"` (`webSearch` or `commandActions` with `"search"`), `"read"` (`commandActions` all `"read"`), `"subagent"` (`collabAgentToolCall`/`subAgentActivity`). `Status`: `"inProgress"` -> `"running"`, `"completed"` -> `"done"`, `"failed"\|"declined"` -> `"failed"`. Compute `Additions`/`Deletions`/`FilePaths` from `fileChange.changes[].diff` |
| 10 | `EventToolCallStarted` (`"tool.started"`) | `ToolCallPayload` | `item/started` (`commandExecution`, `fileChange`, `mcpToolCall`, `dynamicToolCall`, `webSearch`, `imageView`) | `ToolCallID`: `item.id`; `Name`: `"bash"` (`commandExecution`), `"apply_patch"` (`fileChange`), `item.server + "/" + item.tool` (`mcpToolCall`), `item.tool` (`dynamicToolCall`), `"web_search"` (`webSearch`). `Kind`: `"execute"` / `"edit"` / `"mcp"` / `"search"` / `"read"` / `"other"`. `Input`: marshaled JSON of `{command,cwd}` / `{changes}` / `item.arguments`. `Locations`: extracted from `fileChange.changes[].path` or `imageView.path`. `Status`: `"running"` |
| 11 | `EventToolCallUpdated` (`"tool.updated"`) | `ToolCallUpdatePayload` | `item/commandExecution/outputDelta`, `item/fileChange/patchUpdated`, `mcpToolCall/progress`, and `item/completed` | Streaming: `ToolCallID: params.itemId`, `Status: "running"`, `OutputDelta: params.delta`. On `item/completed`: `Status`: `"completed"` -> `"done"`, `"failed"\|"declined"` -> `"failed"`; compute `Additions`/`Deletions` from `fileChange.changes` |
| 12 | `EventDiffUpdated` (`"diff.updated"`) | `DiffUpdatedPayload` | `turn/diff/updated` (`params.diff`) | `WorktreeID`: session's `WorktreeID`; `Patch`: `params.diff` (full turn-level unified git diff); parse `diff --git` headers & `+`/`-` hunk lines to populate `Files []DiffFileStat` (`Status`: `"M"\|"A"\|"D"\|"R"`), `TotalAdditions`, and `TotalDeletions` |
| 13 | `EventPlanUpdated` (`"plan.updated"`) | `PlanUpdatedPayload` | `turn/plan/updated` (`params.plan[]`) | Map each `TurnPlanStep{step, status}` (`idx` -> `ID: fmt.Sprintf("step-%d", idx+1)`), `Title: s.step`, `Status`: `"pending"` -> `"pending"`, `"inProgress"` -> `"in_progress"`, `"completed"` -> `"done"` |
| 14 | `EventApprovalRequested` (`"approval.requested"`) | `ApprovalRequest` | Server->client requests: `item/commandExecution/requestApproval`, `item/fileChange/requestApproval`, `item/permissions/requestApproval`, `mcpServer/elicitation/request` | `ApprovalID`: `params.approvalId` if non-empty else `fmt.Sprintf("codex-req-%v", msg.ID)`; `ToolCallID`: `params.itemId`; `Kind`: `"command"` (or `"network"` if `params.networkApprovalContext != nil`), `"file_edit"`, `"mcp"`. Populate `Command`, `Cwd`, `FilePath` (from cached `fileChange` item or `grantRoot`), `Patch` (from cached `fileChange` item), `ReasonCode`: `params.reason`, `Options`: `[approve_once, approve_session, deny]` |
| 15 | `EventApprovalResolved` (`"approval.resolved"`) | `ApprovalResolution` | Emitted when `ApprovalGate.RequestApproval` resolves OR when `serverRequest/resolved` arrives | Populate `ApprovalID`, `SessionID`, `Decision`, `Note`, `ResolvedAt` |
| 16 | `EventSessionError` (`"session.error"`) | `SessionErrorPayload` | `error` notification (`params.error`, `params.willRetry`) or fatal JSON-RPC error / unexpected exit | `Recoverable`: `params.willRetry` (or `true` for turn-scoped rate-limit/context error where `app-server` stays alive, `false` on subprocess crash). Map `params.error.message` & `codexErrorInfo` into `protocol.RPCError{Code: protocol.CodeInternalError, ErrorCode: protocol.ErrInternal, ...}` |

### 3.5 Bidirectional Approval Decision Mapping (Codex)

| Incoming Server->Client Method | `DecisionApproveOnce` (`"approve_once"`) | `DecisionApproveSession` (`"approve_session"`) | `DecisionDeny` (`"deny"`) | Turn Cancelled While Waiting |
| --- | --- | --- | --- | --- |
| `item/commandExecution/requestApproval` | `{"decision": "accept"}` | `{"decision": "acceptForSession"}` | `{"decision": "decline"}` | `{"decision": "cancel"}` |
| `item/fileChange/requestApproval` | `{"decision": "accept"}` | `{"decision": "acceptForSession"}` | `{"decision": "decline"}` | `{"decision": "cancel"}` |
| `item/permissions/requestApproval` | `{"permissions": <params.permissions>, "scope": "turn"}` | `{"permissions": <params.permissions>, "scope": "session"}` | `{"permissions": {}, "scope": "turn"}` | `{"permissions": {}, "scope": "turn"}` |
| `mcpServer/elicitation/request` | `{"action": "accept", "content": {}}` | `{"action": "accept", "content": {}}` | `{"action": "decline", "content": null}` | `{"action": "cancel", "content": null}` |

> **Why `"decline"` vs `"cancel"`**: In Codex `v2`, `"decline"` rejects the specific tool call while allowing the LLM to recover and continue the current turn; `"cancel"` aborts/interrupts the entire turn. Map user `[d]` (`DecisionDeny`) to `"decline"`, and map `CancelTurn` / `Close` to `"cancel"`.

---

## 4. Harness 2: OMP (`omp --mode rpc`)

### 4.1 Invocation, Environment & Critical `--no-ui` vs `--approval-mode` Rule

- **Binary**: `omp` / `omp.exe` (verified: `omp/19.1.1`)
- **Exact CLI Args**:
  - **New session**:
    ```text
    omp --mode rpc --cwd <WorktreePath> --approval-mode <default|autoEdit|plan|yolo>
    ```
  - **Resumed session** (`cfg.ResumeToken != ""`):
    ```text
    omp --mode rpc --cwd <WorktreePath> --approval-mode <default|autoEdit|plan|yolo> --resume <ResumeToken>
    ```
  - **Probe (`Driver.Probe`)**: `omp --version` (returns `omp/19.1.1` on stdout in `< 150 ms`).
- **CRITICAL `--no-ui` TRAP (Verified in `omp://rpc.md` & `omp.exe` `k0e`)**:
  - **NEVER pass `--no-ui` when tool approvals (`SupportsApprovals`) are desired!** Under `--no-ui`, OMP sets `uiContext: undefined` on the extension runner and causes any tool requiring approval to **fail closed** with an immediate `"requires approval but no interactive UI is available"` error instead of emitting `extension_ui_request`.
  - Without `--no-ui`, `--mode rpc` binds `class de` (the headless JSON RPC UI bridge) so tool approvals emit `extension_ui_request` (`method: "select"`), while fire-and-forget UI frames (`notify`, `setStatus`, `setWidget`, `setTitle`, `set_editor_text`) can be safely ignored without any response.

### 4.2 NDJSON Framing & Protocol v2 `rpc_chunk` Base64 Reassembly

OMP uses a custom JSON envelope protocol (NOT JSON-RPC 2.0) delimited by `\n` (`LF`; `CRLF` tolerated on `stdin`).

1. **`ready` Handshake Frame (First frame emitted by `omp` on `stdout`)**:
   ```json
   {"type":"ready","protocolVersion":1,"supportedProtocolVersions":[1,2],"maxFrameBytes":1048576,"maxReassembledFrameBytes":67108864,"supportsBashExcludeFromContext":true}
   ```
2. **Immediate Protocol v2 Upgrade + Delta Filter**:
   Upon reading `"type": "ready"`, if `supportedProtocolVersions` contains `2`, the adapter MUST immediately send:
   ```json
   {"id":"init-proto","type":"negotiate_protocol","protocolVersion":2}
   {"id":"init-filter","type":"set_event_filter","events":null,"messageUpdates":"delta"}
   {"id":"init-state","type":"get_state"}
   ```
   - `negotiate_protocol` v2 enables Base64 chunking for `stdout` frames larger than `1 MiB` (`1,048,576` bytes) up to `64 MiB` (`67,108,864` bytes), preventing `frame_too_large` drops on large diffs or tool outputs.
   - `set_event_filter` with `"messageUpdates": "delta"` strips redundant `assistantMessageEvent.partial` full-message snapshots from every streaming token delta, cutting wire bandwidth by >90%.
   - `get_state` retrieves `sessionId`, `sessionFile` (used as `ResumeToken`), `model`, and `thinkingLevels`.
3. **`rpc_chunk` Reassembly State Machine**:
   When a single serialized `stdout` frame exceeds `maxFrameBytes` (`1,048,576`), OMP emits `count` contiguous `rpc_chunk` frames (`count >= 2`):
   ```json
   {"type":"rpc_chunk","chunkId":"rpc-1","index":0,"count":7,"byteLength":1600042,"data":"eyJ0eXBlIjoidG9vbF9leGVjdXRpb25fZW5kIi..."}
   ```
   **Normative Reassembly Rules**:
   - No other frames interleave between `index: 0` and `index: count - 1` of the same `chunkId`.
   - Enforce `count >= 2`, `0 < byteLength <= maxReassembledFrameBytes` (`67,108,864`), contiguous `index` starting at `0`, matching `(chunkId, count, byteLength)` across all chunks, Base64-decode each `data` slice, verify total decoded byte length equals `byteLength`, validate UTF-8 (`utf8.Valid`), and pass the reassembled `[]byte` into the standard frame dispatcher.
   - Inbound (`stdin`) frames are NEVER chunked and MUST stay `< 1,048,576` bytes.

### 4.3 Handshake, Turn, Steer & Approval Sequence Diagram

```mermaid
sequenceDiagram
    autonumber
    participant S as skeind (OMPAdapter)
    participant O as omp --mode rpc (stdio)
    participant G as ApprovalGate / UI

    O-->>S: {"type":"ready","protocolVersion":1,"supportedProtocolVersions":[1,2],"maxFrameBytes":1048576,"maxReassembledFrameBytes":67108864,"supportsBashExcludeFromContext":true}
    S->>O: {"id":"init-1","type":"negotiate_protocol","protocolVersion":2}
    O-->>S: {"id":"init-1","type":"response","command":"negotiate_protocol","success":true,"data":{"protocolVersion":2}}
    S->>O: {"id":"init-2","type":"set_event_filter","events":null,"messageUpdates":"delta"}
    O-->>S: {"id":"init-2","type":"response","command":"set_event_filter","success":true,"data":{"events":null,"messageUpdates":"delta"}}
    S->>O: {"id":"init-3","type":"get_state"}
    O-->>S: {"id":"init-3","type":"response","command":"get_state","success":true,"data":{"sessionId":"...","sessionFile":"...","model":{...},"thinkingLevels":["off","low","medium","high"]}}

    S->>O: {"id":"turn-1","type":"prompt","message":"Run unit tests and fix failures"}
    O-->>S: {"id":"turn-1","type":"response","command":"prompt","success":true,"data":{"agentInvoked":true}}
    O-->>S: {"type":"agent_start"}
    O-->>S: {"type":"turn_start"}
    O-->>S: {"type":"message_start","messageId":"msg_a1","message":{"role":"assistant",...}}
    O-->>S: {"type":"message_update","messageId":"msg_a1","assistantMessageEvent":{"type":"thinking_delta","contentIndex":0,"delta":"Checking tests..."}}
    O-->>S: {"type":"message_update","messageId":"msg_a1","assistantMessageEvent":{"type":"toolcall_end","contentIndex":1,"toolCall":{"id":"tc_1","name":"bash","arguments":{"command":"go test ./..."}}}}
    O-->>S: {"type":"message_end","messageId":"msg_a1","message":{"role":"assistant",...}}

    O-->>S: {"type":"tool_execution_start","toolCallId":"tc_1","toolName":"bash","args":{"command":"go test ./..."},"intent":"Run Go tests"}
    O->>S: {"type":"extension_ui_request","id":"ui-1","method":"select","title":"Allow tool: bash\nCommand:\n  ? go test ./...","options":["Approve","Approve bash for this session","Deny"]}
    S->>G: Emit(approval.requested) + RequestApproval(...)
    G-->>S: ApprovalResolution{Decision: "approve_once"}
    S->>O: {"type":"extension_ui_response","id":"ui-1","value":"Approve"}
    S->>G: Emit(approval.resolved)

    O-->>S: {"type":"tool_execution_update","toolCallId":"tc_1","toolName":"bash","args":{"command":"go test ./..."},"partialResult":{"content":[{"type":"text","text":"ok  \tpkg/protocol\n"}]}}
    O-->>S: {"type":"tool_execution_end","toolCallId":"tc_1","toolName":"bash","result":{"content":[{"type":"text","text":"ok  \tpkg/protocol\n"}],"details":{}},"isError":false}

    opt Mid-Turn Steer
        S->>O: {"id":"steer-1","type":"steer","message":"Check race detector too"}
        O-->>S: {"id":"steer-1","type":"response","command":"steer","success":true}
    end

    O-->>S: {"type":"turn_end","message":{...},"toolResults":[...]}
    O-->>S: {"type":"agent_end","messages":[...],"isTerminal":true,"yielded":true,"awaitingAsyncWork":false}
    O-->>S: {"type":"prompt_result","id":"turn-1","agentInvoked":true,"status":"completed","sessionSettled":true}
    O-->>S: {"type":"session_settled"}
```

### 4.4 Verified Wire Frame Examples (OMP `v19.1.1`)

#### Inbound `RpcCommand` Frames (`skeind` -> `omp` `stdin`)

```json
{"id":"req-1","type":"prompt","message":"Implement adapter binary lookup","images":[]}
```
```json
{"id":"req-2","type":"steer","message":"Prefer .exe over .cmd on Windows"}
```
```json
{"id":"req-3","type":"abort"}
```
```json
{"id":"req-4","type":"set_model","provider":"anthropic","modelId":"claude-sonnet-4-5","thinkingLevel":"high"}
```
```json
{"id":"req-5","type":"get_available_models"}
```
```json
{"id":"req-6","type":"fork","entryId":"entry_01j9x"}
```
```json
{"id":"req-7","type":"switch_session","sessionPath":"C:\\Users\\mysta\\.omp\\agent\\sessions\\...\\session.jsonl"}
```
```json
{"type":"extension_ui_response","id":"ui-1","value":"Approve bash for this session"}
```

> **`set_model` ID Splitting Rule**: Skein represents OMP model IDs as `"<provider>/<modelId>"` (e.g. `"anthropic/claude-sonnet-4-5"`). `SetModel(ctx, modelID)` MUST split on the first `"/"` (`provider, id, ok := strings.Cut(modelID, "/")`) before sending `{"type": "set_model", "provider": provider, "modelId": id}`.

#### Outbound `RpcResponse`, `AgentEvent` & Lifecycle Frames (`omp` `stdout` -> `skeind`)

```json
{"id":"init-3","type":"response","command":"get_state","success":true,"data":{"model":null,"thinkingLevel":"medium","thinkingLevels":["off","minimal","low","medium","high"],"isStreaming":false,"isSettled":true,"isCompacting":false,"steeringMode":"one-at-a-time","followUpMode":"one-at-a-time","interruptMode":"immediate","sessionId":"14275b56aa5675a6","sessionFile":"C:\\Users\\mysta\\.omp\\...\\14275b56aa5675a6.jsonl","autoCompactionEnabled":true,"cacheWarmingMode":"off","messageCount":0,"queuedMessageCount":0,"queuedMessages":{"steering":[],"followUp":[]},"todoPhases":[]}}
```
```json
{"type":"message_update","messageId":"msg_01","assistantMessageEvent":{"type":"text_delta","contentIndex":0,"delta":"Here is the fix:"}}
```
```json
{"type":"prompt_result","id":"req-1","agentInvoked":true,"status":"completed","sessionSettled":true}
```

### 4.5 Exhaustive Mapping to All 16 `pkg/protocol.EventType` Constants

| # | `protocol.EventType` | Go Payload Struct | OMP Wire Source (`type` / `assistantMessageEvent.type`) | Exact Field-by-Field Mapping Rules |
| --- | --- | --- | --- | --- |
| 1 | `EventSessionCreated` (`"session.created"`) | `protocol.Session` | Orchestrator after `ready` + `get_state` response | Persist `data.sessionFile` (or `data.sessionId` if ephemeral) as `ResumeToken`; set `Model` from `data.model.provider + "/" + data.model.id` |
| 2 | `EventSessionUpdated` (`"session.updated"`) | `protocol.Session` | `set_model` response, `extension_ui_request` (`method: "setTitle"`), `SetAccessMode` | Update `Session.Title` when `method == "setTitle"`, `Session.Model` on `set_model` |
| 3 | `EventTurnStarted` (`"turn.started"`) | `TurnStartedPayload` | `StartTurn` (`prompt` response with `success: true`) | `TurnID`: `req.TurnID` (correlate `prompt` command `id = req.TurnID` with terminal `prompt_result.id`); `Prompt`: `req.Prompt`; `Attachments`: `req.Attachments` |
| 4 | `EventTurnSteered` (`"turn.steered"`) | `TurnSteeredPayload` | `SteerTurn` (`steer` response with `success: true`) | `TurnID`: `req.TurnID`; `Instruction`: `req.Instruction`; `Annotations`: `req.Annotations` |
| 5 | `EventTurnCompleted` (`"turn.completed"`) | `TurnCompletedPayload` | `prompt_result` (`id == req.TurnID`) (and wait for `session_settled` if `sessionSettled == false`) | `StopReason`: `status == "completed"` -> `"end_turn"` (unless last assistant `message.stopReason == "length"` -> `"max_tokens"`), `status == "aborted"` -> `"cancelled"`, `status == "error"` -> `"error"`. Sum per-turn `message_end` `message.usage` (`input`, `output`, `cacheRead`) into `TokenUsage` |
| 6 | `EventMessageDelta` (`"message.delta"`) | `MessageDeltaPayload` | `message_update` where `assistantMessageEvent.type == "text_delta"` | `MessageID`: `frame.messageId`; `Role`: `protocol.RoleAssistant`; `Delta`: `assistantMessageEvent.delta` |
| 7 | `EventMessageCompleted` (`"message.completed"`) | `MessageCompletedPayload` | `message_end` where `message.role == "assistant"` (if text blocks non-empty) | `MessageID`: `frame.messageId`; `Role`: `protocol.RoleAssistant`; `Content`: concatenation of `message.content[]` items with `type == "text"` |
| 8 | `EventThoughtDelta` (`"thought.delta"`) | `ThoughtDeltaPayload` | `message_update` where `assistantMessageEvent.type` in `{"thinking_delta", "thinking_end"}` | `ThoughtID`: `fmt.Sprintf("%s-th-%d", frame.messageId, ev.contentIndex)`; `Delta`: `ev.delta` on `thinking_delta`; `Completed: true` on `thinking_end` |
| 9 | `EventWorkLogEntry` (`"worklog.entry"`) | `WorkLogPayload` | `tool_execution_start`, `tool_execution_end`, `subagent_lifecycle` | `EntryID`: `toolCallId` (or `subagentId`); `Kind`: `"edit"` (`edit`/`write`/`ast_edit`), `"read"` (`read`), `"search"` (`grep`/`find`/`ast_grep`/`web_search`), `"command"` (`bash`/`python`), `"subagent"` (`task` / `subagent_lifecycle`). `Title`: `intent` if non-empty else `toolName`; `Status`: `"running"` -> `"done"` (`!isError`) / `"failed"` (`isError`) |
| 10 | `EventToolCallStarted` (`"tool.started"`) | `ToolCallPayload` | `tool_execution_start` (`{toolCallId, toolName, args, intent}`) | `ToolCallID`: `toolCallId`; `Name`: `toolName`; `Kind`: `"read"` (`read`), `"edit"` (`edit`/`write`/`ast_edit`), `"execute"` (`bash`/`python`), `"search"` (`grep`/`find`/`ast_grep`), `"mcp"` (`strings.HasPrefix(toolName, "mcp__")`), else `"other"`; `Input`: raw JSON of `args`; `Locations`: extract `args.path` if string; `Status`: `"running"` |
| 11 | `EventToolCallUpdated` (`"tool.updated"`) | `ToolCallUpdatePayload` | `tool_execution_update`, `tool_stream_update`, `tool_execution_end` | Streaming: extract text from `partialResult.content[]` as incremental `OutputDelta` (`Status: "running"`). End: `Status: "done"` (`!isError`) or `"failed"` (`isError`), extract final text delta & diff stats from `result.details` |
| 12 | `EventDiffUpdated` (`"diff.updated"`) | `DiffUpdatedPayload` | After any mutating `tool_execution_end` (`edit`, `write`, `ast_edit`, `bash`) or `turn_end` | Run worktree diff snapshot (`git diff HEAD` via `internal/worktree` helper or extract `result.details.diff`) and emit `DiffUpdatedPayload` when patch hash changes |
| 13 | `EventPlanUpdated` (`"plan.updated"`) | `PlanUpdatedPayload` | `todo_write` `tool_execution_end` or `get_state.data.todoPhases` | Flatten `todoPhases[].tasks[]` into `[]PlanStep{ID: task.id, Title: task.content, Status: mapTodoStatus(task.status)}` (`"pending"`, `"in_progress"`, `"completed"` -> `"done"`) |
| 14 | `EventApprovalRequested` (`"approval.requested"`) | `ApprovalRequest` | `extension_ui_request` where `method == "select"` (title starts with `"Allow tool:"`) or `method == "confirm"` | `ApprovalID`: `frame.id`; parse `Allow tool: <toolName>` & `Reason: ...` & `Command:` from `frame.title`; correlate with latest active `toolCallId` for `<toolName>`; `Kind`: `"command"` (`bash`/`python`), `"file_edit"` (`edit`/`write`/`ast_edit`), `"mcp"` (`mcp__*`), `"network"` (`fetch`/`web_search`); `Options`: `[approve_once, approve_session, deny]` (omit `approve_session` if no session/always option exists in `frame.options`) |
| 15 | `EventApprovalResolved` (`"approval.resolved"`) | `ApprovalResolution` | Emitted upon sending `extension_ui_response` or receiving `extension_ui_request` (`method: "cancel"`, `targetId`) | Populate `ApprovalID`, `SessionID`, `Decision`, `ResolvedAt` |
| 16 | `EventSessionError` (`"session.error"`) | `SessionErrorPayload` | `prompt_result` (`status == "error"`), `extension_error`, `notice` (`level == "error"`), or `response` (`success == false`) | Map `prompt_result.error` (`category`, `transient`, `message`) to `SessionErrorPayload{Recoverable: err.transient || processAlive, Error: RPCError{...}}` |

### 4.6 Bidirectional Approval Decision Mapping (Verified in `omp.exe` `k0e` / `w9e` / `v9e`)

In `--mode rpc`, OMP's tool approval dialog (`k0e`) calls `ui.select(title, options)` (`method: "select"`), where `options` is ordered as:
`[...grantLabels, ...grantAlwaysLabels, ("Approve Once" | "Approve"), ?("Approve <subject> for this session"), "Deny"]`.

To answer `extension_ui_request` (`id: reqID`):

| `protocol.ApprovalDecision` | `method == "select"` Exact Selection Algorithm (`{"type":"extension_ui_response","id":reqID,"value":...}`) | `method == "confirm"` Response |
| --- | --- | --- |
| `DecisionApproveOnce` (`"approve_once"`) | 1. Match exact `"Approve Once"` or `"Approve"` in `options`<br>2. Fallback: first option starting with `"Approve "` and NOT ending with `"for this session"` and NOT starting with `"Always "` | `{"type":"extension_ui_response","id":reqID,"confirmed":true}` |
| `DecisionApproveSession` (`"approve_session"`) | 1. Match option with `strings.HasPrefix(opt, "Approve ") && strings.HasSuffix(opt, " for this session")`<br>2. Fallback: first option starting with `"Always Approve"`<br>3. Fallback: `DecisionApproveOnce` match | `{"type":"extension_ui_response","id":reqID,"confirmed":true}` |
| `DecisionDeny` (`"deny"`) | Match `"Deny"` in `options` (`{"type":"extension_ui_response","id":reqID,"value":"Deny"}`), or if absent send `{"type":"extension_ui_response","id":reqID,"cancelled":true}` | `{"type":"extension_ui_response","id":reqID,"confirmed":false}` |

- **Server-Initiated Dialog Cancellation**: If OMP aborts or times out a pending request, it emits `{"type": "extension_ui_request", "id": "ui-2", "method": "cancel", "targetId": "ui-1"}`. The adapter MUST cancel its pending `ApprovalGate.RequestApproval` for `"ui-1"` and MUST NOT send an `extension_ui_response` for `"ui-2"`.
- **Non-Approval Dialog Safety**: If an extension emits `method: "input"`, `"editor"`, `"ask"`, or `"form"` while running headless without a custom form handler, respond immediately with `{"type": "extension_ui_response", "id": reqID, "cancelled": true}` so the agent turn never hangs.

### 4.7 `SetAccessMode` & Shutdown Specifics (OMP)

- **`SetAccessMode(ctx, mode)`**: OMP has no `set_approval_mode` RPC command.
  - Switching between `AccessAsk`, `AccessAutoEdit`, and `AccessFullAuto`: if `omp` was started with `--approval-mode default`, update the adapter's in-memory `accessMode` atomically and auto-resolve matching `extension_ui_request` frames in-process with zero restart!
  - Switching into or out of `AccessPlan` (when session is idle): gracefully close the current `omp` process (`stdin.Close()` + stdout drain) and respawn `omp --mode rpc --cwd <WorktreePath> --approval-mode <mappedFlag> --resume <sessionFile>` so OMP injects/removes its native read-only plan system prompt seamlessly.
- **Shutdown**: Always keep reading `stdout` until `io.EOF` after `stdin.Close()` (Stage 1) before escalating to Stage 2/3.

---

## 5. Harnesses 3, 4 & 5: OpenCode ACP (`opencode acp`), Antigravity ACP (`agy acp --stdio --disable-telemetry`) & Factory Droid ACP (`droid exec --output-format acp`)

OpenCode, Antigravity, and Factory Droid all implement the **Agent Client Protocol (ACP) v1** (`ProtocolVersionNumber = 1`, JSON-RPC 2.0 over `\n`-delimited stdio) and share a single unified `internal/adapter/acp` package parameterized by a thin `HarnessProfile` (`opencode` vs `agy` vs `droid`).

### 5.1 Per-Harness CLI Invocations & Transport Rules

| Property | OpenCode ACP (`protocol.HarnessOpenCode`) | Antigravity ACP (`protocol.HarnessAntigravity`) | Factory Droid ACP (`protocol.HarnessDroid`) |
| --- | --- | --- | --- |
| **Verified Version** | `1.19.6` | `1.5.22` | `1.17.2` |
| **Version Probe Args** | `opencode --version` | `agy --version` *(NEVER `-p` or `--print`)* | `droid --version` |
| **Session Spawn Args** | `[]string{"acp", "--cwd", cfg.WorktreePath}` | `adapter.AntigravityACPArgs()` -> `[]string{"acp", "--stdio", "--disable-telemetry"}` | `[]string{"exec", "--output-format", "acp", "--cwd", cfg.WorktreePath}` *(NEVER `--disable-builtin-skills`)* |
| **Pre-Spawn Gate** | Standard binary path check | **MANDATORY `adapter.ValidateAntigravityArgs(args)`** | Standard binary path check |
| **Working Directory** | `cmd.Dir = cfg.WorktreePath` | `cmd.Dir = cfg.WorktreePath` | `cmd.Dir = cfg.WorktreePath` |
| **Extra Env Vars** | `NO_COLOR=1`, `TERM=dumb`, `OPENCODE_DISABLE_AUTOUPDATE=1` | `NO_COLOR=1`, `TERM=dumb` | `NO_COLOR=1`, `TERM=dumb` |
| **Framing** | Standard JSON-RPC 2.0 (`"jsonrpc": "2.0"`) over NDJSON (`\n`). Managed by `acp.NewClientSideConnection(client, stdin, stdout)` (`1 MiB` initial / `10 MiB` max line scanner buffer, `1024`-entry ordered notification queue). | Identical | Identical |

### 5.2 Handshake, Session Setup, Prompt, Permission & Cancel Sequence Diagram

```mermaid
sequenceDiagram
    autonumber
    participant S as skeind (ACPAdapter)
    participant A as opencode acp / agy acp (stdio)
    participant G as ApprovalGate / UI

    Note over S: If kind == "agy": MUST pass adapter.ValidateAntigravityArgs(args)

    S->>A: {"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":1,"clientInfo":{"name":"skein","title":"Skein","version":"0.1.0"},"clientCapabilities":{"fs":{"readTextFile":false,"writeTextFile":false},"terminal":false,"session":{"configOptions":{"boolean":{}},"notices":{}},"elicitation":{"form":{},"url":{}}}}}
    A-->>S: {"jsonrpc":"2.0","id":1,"result":{"protocolVersion":1,"agentInfo":{"name":"OpenCode","version":"1.19.6"},"agentCapabilities":{"loadSession":true,"promptCapabilities":{"embeddedContext":true,"image":true},"sessionCapabilities":{"close":{},"fork":{},"list":{},"resume":{}}}}}

    alt New Session (ResumeToken == "")
        S->>A: {"jsonrpc":"2.0","id":2,"method":"session/new","params":{"cwd":"C:\\...\\skein","mcpServers":[]}}
        A-->>S: {"jsonrpc":"2.0","id":2,"result":{"sessionId":"ses_123","configOptions":[{"id":"model","name":"Model","category":"model","type":"select","currentValue":"anthropic/claude-sonnet-4-5","options":[...]},{"id":"mode","name":"Mode","category":"mode","type":"select","currentValue":"build","options":[{"value":"build","name":"build"},{"value":"plan","name":"plan"}]}]}}
        A-->>S: {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_123","update":{"sessionUpdate":"available_commands_update","availableCommands":[...]}}}
    else Resume Session (ResumeToken != "")
        Note over S,A: Prefer session/resume if SessionCapabilities.Resume != nil, else session/load if LoadSession == true
        S->>A: {"jsonrpc":"2.0","id":2,"method":"session/resume","params":{"sessionId":"ses_123","cwd":"C:\\...\\skein","mcpServers":[]}}
        A-->>S: {"jsonrpc":"2.0","id":2,"result":{"configOptions":[...]}}
    end

    opt Initial Model or Plan Mode Selection
        S->>A: {"jsonrpc":"2.0","id":3,"method":"session/set_config_option","params":{"sessionId":"ses_123","configId":"mode","value":"plan"}}
        A-->>S: {"jsonrpc":"2.0","id":3,"result":{"configOptions":[...]}}
    end

    S->>A: {"jsonrpc":"2.0","id":4,"method":"session/prompt","params":{"sessionId":"ses_123","prompt":[{"type":"text","text":"Explain adapter contract"}]}}
    A-->>S: {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_123","update":{"sessionUpdate":"agent_thought_chunk","content":{"type":"text","text":"Reading adapter.go..."}}}}
    A-->>S: {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_123","update":{"sessionUpdate":"tool_call","toolCallId":"call_1","title":"Execute `go test ./...`","name":"bash","kind":"execute","status":"pending","rawInput":{"command":"go test ./..."}}}}

    A->>S: {"jsonrpc":"2.0","id":10,"method":"session/request_permission","params":{"sessionId":"ses_123","toolCall":{"toolCallId":"call_1","title":"Execute `go test ./...`","kind":"execute","status":"pending","rawInput":{"command":"go test ./..."}},"options":[{"optionId":"allow-once","name":"Allow once","kind":"allow_once"},{"optionId":"allow-always","name":"Always allow","kind":"allow_always"},{"optionId":"reject-once","name":"Reject","kind":"reject_once"}]}}
    S->>G: Emit(approval.requested) + RequestApproval(...)
    G-->>S: ApprovalResolution{Decision: "approve_once"}
    S-->>A: {"jsonrpc":"2.0","id":10,"result":{"outcome":{"outcome":"selected","optionId":"allow-once"}}}
    S->>G: Emit(approval.resolved)

    A-->>S: {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_123","update":{"sessionUpdate":"tool_call_update","toolCallId":"call_1","status":"completed","content":[{"type":"content","content":{"type":"text","text":"PASS"}}]}}}
    A-->>S: {"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"ses_123","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"All tests pass."}}}}
    A-->>S: {"jsonrpc":"2.0","id":4,"result":{"stopReason":"end_turn","usage":{"inputTokens":980,"outputTokens":145,"thoughtTokens":60,"totalTokens":1185}}}
```

### 5.3 Critical Behavioral & Capability Nuances (OpenCode vs Antigravity)

1. **Advertise `Fs: false` and `Terminal: false` in `ClientCapabilities`**:
   - Both `opencode` and `agy` carry rich built-in worktree filesystem and shell execution engines constrained to the `cwd` passed in `session/new` (`cfg.WorktreePath`), while still calling `session/request_permission` before sensitive edits/commands!
   - Advertising `Fs: {ReadTextFile: false, WriteTextFile: false}` and `Terminal: false` avoids forcing `skeind` to re-implement agent-side PTY lifecycle or line-clamped file readers while keeping 100% tool call telemetry (`tool_call` / `tool_call_update`) and permission gating (`session/request_permission`).
2. **`session/resume` vs `session/load`**:
   - Check `initResp.AgentCapabilities.SessionCapabilities.Resume != nil` first -> call `conn.ResumeSession(...)` (fast resume without replaying the entire historical message stream as `session/update` notifications, since `skeind`'s SQLite event store already holds transcript history!).
   - Else if `initResp.AgentCapabilities.LoadSession == true` -> call `conn.LoadSession(...)` while suppressing duplicate historical `user_message_chunk` / `agent_message_chunk` emissions until `LoadSession` returns!
3. **Model & Mode Switching (`ConfigOptions` vs Legacy `Modes`)**:
   - **Verified on OpenCode 1.19.6**: `NewSessionResponse.Modes` is `nil`; both `"model"` (`category: "model"`) and `"mode"` (`category: "mode"`, options `"build"` / `"plan"`) are returned inside `NewSessionResponse.ConfigOptions`!
   - Therefore, for BOTH OpenCode and Antigravity:
     - **Model list extraction**: inspect `ConfigOptions` for `Select != nil && (Select.Category != nil && *Select.Category == acp.SessionConfigOptionCategoryModel || Select.Id == "model")`. Flatten `Ungrouped` or `Grouped` options into `[]protocol.ModelInfo`. (Fallback if `NewSessionResponse.Models != nil`: read `Models.AvailableModels`.)
     - **`SetModel(ctx, modelID)`**: call `conn.SetSessionConfigOption` with `ConfigId` set to the discovered model option ID (e.g. `"model"`) and `Value: acp.SessionConfigValueId(modelID)`.
     - **`SetAccessMode(ctx, mode)`**: look up a mode `ConfigOption` (`Category == "mode"` or `Id == "mode"`) first -> call `conn.SetSessionConfigOption` (`"plan"` for `AccessPlan`, `"build"`/`"code"`/`"default"` for non-plan); else if `NewSessionResponse.Modes != nil` -> call `conn.SetSessionMode`. Always update the adapter's local permission auto-responder policy for `AccessAsk` / `AccessAutoEdit` / `AccessFullAuto` / `AccessPlan`.
4. **Cumulative `PromptResponse.Usage` Accounting**:
   - Per ACP schema `1.32.0` (`types_gen.go` lines 15146-15153), `Usage.InputTokens`, `OutputTokens`, `ThoughtTokens`, and `CachedReadTokens` are **session-cumulative totals across all turns** (`"Total input tokens across all turns"`).
   - The ACP adapter MUST store `prevUsage acp.Usage` per session and compute per-turn deltas (`max(0, curr.InputTokens - prev.InputTokens)`, etc.) when populating `TurnCompletedPayload.Usage` (falling back to `curr` if `curr.TotalTokens < prev.TotalTokens`, e.g., after context compaction/reset).

5. **Factory Droid ACP Specifics (Verified Live on `droid 1.17.2`)**:
   - **Launch Args**: `droid exec --output-format acp --cwd <WorktreePath>`. **NEVER** pass `--disable-builtin-skills` — Droid explicitly forbids that flag in ACP mode.
   - **Zero-Ghost Model Discovery (`_factory/models/list`)**: When `initResp.AgentCapabilities.Meta["factory"].modelsList == true`, `DiscoverModels` calls `_factory/models/list` (`params: {}`) directly instead of `session/new` so discovery does not create empty session files in `~/.factory/sessions/`. Disabled models (`disabled: true`) are skipped, models whose only supported reasoning effort is `"none"` or `"off"` (such as `"auto"`) are normalized to non-reasoning (`Efforts: nil`), provider names are derived from model IDs first (preventing Factory-proxied DeepSeek/GLM/Kimi/Qwen/Mistral/MiniMax/Nemotron models from collapsing into `"Factory"`), and the default model is read best-effort from `$FACTORY_HOME/settings.json` / `~/.factory/settings.json` (fallback `"claude-opus-5-5"`). On JSON-RPC `-32601` (`MethodNotFound`), discovery falls back cleanly to `session/options` -> `session/new`.
   - **Per-Model Reasoning Metadata (`_meta.factory`)**: On `session/new`, Droid returns `configOptions` for `autonomy_level` (`category: "mode"`), `model` (`category: "model"`, each option carrying `_meta.factory.{supportedReasoningEfforts, defaultReasoningEffort}`), and `reasoning_effort` (`category: "thought_level"`). `extractACPModels` prioritizes per-model `_meta.factory` efforts and preserves model IDs like `qwen3.8-max` without stripping `-max`.
   - **Autonomy-Level Access Mode Sync**: Droid's `autonomy_level` options (`normal`, `spec`, `auto-low`, `auto-medium`, `auto-high`) map bidirectionally with `protocol.AccessMode` (`AccessAsk` <-> `normal`, `AccessPlan` <-> `spec`, `AccessAutoEdit` <-> `auto-low`, `AccessFullAuto` <-> `auto-high`/`auto-medium`). Because Droid's `session/new` may default to `"auto-medium"`, `startACPSession` immediately synchronizes `autonomy_level` upstream to the requested `AccessMode` (default `AccessAsk` -> `"normal"`).
   - **Mid-Turn Steering (`promptWhileRunning`)**: When `initResp.AgentCapabilities.Meta["factory"].promptWhileRunning == true`, the session enables `CanSteer = true` and delivers mid-turn `SteerTurn` instructions via concurrent `session/prompt` calls.
   - **Context Fingerprint**: Tracks the resolved `droid` binary, `~/.factory/{settings.json, auth.v2.keyring, host.json}` (intentionally excluding `org-managed-settings.cache.json`, whose mtime is rewritten on every `droid exec` startup), optional `$XDG_CONFIG_HOME/factory/settings.json` / `$FACTORY_HOME/settings.json`, and provider/Factory API key environment variables (`FACTORY_API_KEY`, `FACTORY_HOME`, `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, `GEMINI_API_KEY`, `XAI_API_KEY`, `DEEPSEEK_API_KEY`, `OPENROUTER_API_KEY`).

### 5.4 Exhaustive Mapping to All 16 `pkg/protocol.EventType` Constants

| # | `protocol.EventType` | Go Payload Struct | ACP Wire Source (`ClientSideConnection` / `SessionUpdate`) | Exact Field-by-Field Mapping Rules |
| --- | --- | --- | --- | --- |
| 1 | `EventSessionCreated` (`"session.created"`) | `protocol.Session` | Orchestrator after `Initialize` + `NewSession` | Persist `string(newSess.SessionId)` as `ResumeToken`; populate `Capabilities` dynamically from `initResp.AgentCapabilities` + `newSess.ConfigOptions` |
| 2 | `EventSessionUpdated` (`"session.updated"`) | `protocol.Session` | `u.SessionInfoUpdate`, `u.CurrentModeUpdate`, `u.ConfigOptionUpdate`, `SetModel`, `SetAccessMode` | On `SessionInfoUpdate`: if `title, ok := u.SessionInfoUpdate.Title.Value(); ok`, update `Session.Title`. On `ConfigOptionUpdate` / `CurrentModeUpdate`: refresh active `Model`, `AccessMode`, and `Capabilities` |
| 3 | `EventTurnStarted` (`"turn.started"`) | `TurnStartedPayload` | `StartTurn` (immediately before calling `conn.Prompt` on turn goroutine) | `TurnID`: `req.TurnID`; `Prompt`: `req.Prompt`; `Attachments`: `req.Attachments` |
| 4 | `EventTurnSteered` (`"turn.steered"`) | `TurnSteeredPayload` | *Unsupported in ACP v1 (`CanSteer == false`)* | Return `protocol.NewRPCError(protocol.CodeCapabilityUnsupported, protocol.ErrCapabilityUnsupported, "ACP harness does not support mid-turn steering", nil)` |
| 5 | `EventTurnCompleted` (`"turn.completed"`) | `TurnCompletedPayload` | `conn.Prompt` return (`PromptResponse{StopReason, Usage}`) | Synthesize `EventMessageCompleted` first if an assistant message buffer is open; then map `StopReason`: `end_turn` -> `"end_turn"`, `cancelled` -> `"cancelled"`, `max_tokens` -> `"max_tokens"`, `max_turn_requests`\|`refusal` -> `"error"`. Compute per-turn `TokenUsage` delta from `resp.Usage` |
| 6 | `EventMessageDelta` (`"message.delta"`) | `MessageDeltaPayload` | `u.AgentMessageChunk` (`Content.Text != nil`) | Generate deterministic per-segment `MessageID` (incrementing when tool calls interleave between assistant text blocks); `Role`: `protocol.RoleAssistant`; `Delta`: `u.AgentMessageChunk.Content.Text.Text` (also append to turn message buffer) |
| 7 | `EventMessageCompleted` (`"message.completed"`) | `MessageCompletedPayload` | Flushed when an `AgentMessageChunk` stream transitions to `ToolCall` or when `conn.Prompt` finishes | `MessageID`: active `MessageID`; `Role`: `protocol.RoleAssistant`; `Content`: accumulated text of that message segment |
| 8 | `EventThoughtDelta` (`"thought.delta"`) | `ThoughtDeltaPayload` | `u.AgentThoughtChunk` (`Content.Text != nil`) | `ThoughtID`: current turn's active thought segment ID; `Delta`: `u.AgentThoughtChunk.Content.Text.Text`; emit `Completed: true` when transitioning out of `AgentThoughtChunk` |
| 9 | `EventWorkLogEntry` (`"worklog.entry"`) | `WorkLogPayload` | `u.ToolCall`, `u.ToolCallUpdate`, `u.SubagentUpdate` | `EntryID`: `string(ToolCallId)`; `Kind`: `"edit"` (`edit`/`delete`/`move`), `"read"` (`read`), `"search"` (`search`/`fetch`), `"command"` (`execute`), `"subagent"` (`SubagentUpdate`). `Title`: `tc.Title`; `Status`: `pending`\|`in_progress` -> `"running"`, `completed` -> `"done"`, `failed` -> `"failed"` |
| 10 | `EventToolCallStarted` (`"tool.started"`) | `ToolCallPayload` | `u.ToolCall` (`*acp.SessionUpdateToolCall`) | `ToolCallID`: `string(tc.ToolCallId)`; `Name`: `*tc.Name` if `tc.Name != nil` else `tc.Title`; `Kind`: `read`->`"read"`, `edit`\|`delete`\|`move`->`"edit"`, `execute`->`"execute"`, `search`->`"search"`, else `"other"` (or `"mcp"` if name prefixed `mcp`); `Input`: `tc.RawInput`; `Locations`: map `tc.Locations[]` (`Line *int64` -> `StartLine: int(*loc.Line)`); `Status`: `"pending"` if `tc.Status == "pending"` else `"running"` |
| 11 | `EventToolCallUpdated` (`"tool.updated"`) | `ToolCallUpdatePayload` | `u.ToolCallUpdate` (`*acp.SessionToolCallUpdate`) | Unwrap `Patch[T]` via `.Value()`! Map `Status`: `pending`->`"pending"`, `in_progress`->`"running"`, `completed`->`"done"`, `failed`->`"failed"`. Extract text from `Content` (`c.Content.Content.Text.Text`) or `RawOutput` into `OutputDelta`; compute `Additions`/`Deletions` from `c.Diff` blocks |
| 12 | `EventDiffUpdated` (`"diff.updated"`) | `DiffUpdatedPayload` | `u.ToolCall` / `u.ToolCallUpdate` carrying `ToolCallContentDiff` (`{Path, OldText, NewText}`) + worktree git diff | Synthesize unified patch hunks from `ToolCallContentDiff` (or query `git diff HEAD` in `WorktreePath` on `completed` `edit`/`execute` tool calls) and emit `DiffUpdatedPayload` |
| 13 | `EventPlanUpdated` (`"plan.updated"`) | `PlanUpdatedPayload` | `u.Plan` (`Entries []PlanEntry`) or `u.PlanUpdate` (`Plan.Items`) | Replace full plan slice: `ID: fmt.Sprintf("step-%d", i+1)`, `Title: entry.Content`, `Status`: `pending`->`"pending"`, `in_progress`->`"in_progress"`, `completed`->`"done"` |
| 14 | `EventApprovalRequested` (`"approval.requested"`) | `ApprovalRequest` | `Client.RequestPermission(ctx, acp.RequestPermissionRequest)` | Generate UUID/monotonic `ApprovalID`; `ToolCallID`: `string(params.ToolCall.ToolCallId)`; infer `Kind` from `params.ToolCall.Kind.Value()` (`execute`->`"command"`, `edit`\|`delete`\|`move`->`"file_edit"`, `fetch`->`"network"`, else `"mcp"`/`"command"`); extract `Command`/`Cwd`/`FilePath` from `params.ToolCall.RawInput.Value()` and `Locations.Value()`; `Options`: map available `params.Options[].Kind` |
| 15 | `EventApprovalResolved` (`"approval.resolved"`) | `ApprovalResolution` | Emitted immediately when `RequestPermission` returns (selected or cancelled) | Populate `ApprovalID`, `SessionID`, `Decision`, `ResolvedAt` |
| 16 | `EventSessionError` (`"session.error"`) | `SessionErrorPayload` | `u.Notice` (`Severity == "error"`), non-cancellation `*acp.RequestError` from `Prompt`, or `<-conn.Done()` unexpected disconnect | Convert `*acp.RequestError` (`Code`, `Message`, `Data`) into `SessionErrorPayload{Recoverable: !isDisconnected, Error: RPCError{...}}` |

### 5.5 Bidirectional Permission Decision Mapping & Cancellation Rule (ACP)

1. **Mapping `protocol.ApprovalDecision` -> `acp.RequestPermissionOutcome`**:
   - **`DecisionApproveOnce` (`"approve_once"`)**: Select first `opt` in `params.Options` with `opt.Kind == acp.PermissionOptionKindAllowOnce` (`"allow_once"`), fallback `acp.PermissionOptionKindAllowAlways` (`"allow_always"`) -> `acp.NewRequestPermissionOutcomeSelected(opt.OptionId)`.
   - **`DecisionApproveSession` (`"approve_session"`)**: Select first `opt` with `opt.Kind == acp.PermissionOptionKindAllowAlways` (`"allow_always"`), fallback `acp.PermissionOptionKindAllowOnce` (`"allow_once"`) -> `acp.NewRequestPermissionOutcomeSelected(opt.OptionId)`.
   - **`DecisionDeny` (`"deny"`)**: Select first `opt` with `opt.Kind == acp.PermissionOptionKindRejectOnce` (`"reject_once"`), fallback `acp.PermissionOptionKindRejectAlways` (`"reject_always"`), fallback `acp.NewRequestPermissionOutcomeCancelled()`.
2. **MANDATORY Cancellation Contract (`session/cancel` + Pending Permissions)**:
   - Per ACP v1.32.0 specification (`types_gen.go` line 8075): *"The client MUST respond to all pending `session/request_permission` requests for the turn with the `cancelled` outcome when sending `session/cancel`."*
   - Therefore, `CancelTurn(ctx, turnID)` MUST:
     1. Cancel all in-flight `RequestPermission` wait contexts for `sessionId` so each immediately returns `acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}`, `nil`.
     2. Send `conn.Cancel(ctx, acp.CancelNotification{SessionId: sid})`.
     3. Wait for the in-flight `conn.Prompt(...)` call to return (`PromptResponse{StopReason: acp.StopReasonCancelled}`). Note that `ClientSideConnection.Prompt(ctx, ...)` also automatically sends `CancelNotification` if its `ctx` is cancelled (`client_gen.go` lines 258-261).

---

## 6. `github.com/coder/acp-go-sdk v0.20.0` Exact Go Cheat Sheet

Wave 2 `sa-adapter-acp` MUST use these exact symbols from `github.com/coder/acp-go-sdk` `v0.20.0` (`import acp "github.com/coder/acp-go-sdk"`).

### 6.1 Five `v0.20.0` Compile/Runtime Rules That Differ From `v0.19.0` or Older Drafts

1. **NO `SetSessionModel` Method Exists**: `ClientSideConnection` has `SetSessionConfigOption` and `SetSessionMode`, NOT `SetSessionModel`. Model switching uses `SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{SessionId: sid, ConfigId: modelCfgID, Value: acp.SessionConfigValueId(modelID)}}`.
2. **Optional Update Fields Are `acp.Patch[T]`, NOT Pointers**: Every optional field on `acp.ToolCallUpdate`, `acp.SessionToolCallUpdate`, and `acp.SessionSessionInfoUpdate` (`Title`, `Name`, `Kind`, `Status`, `Content`, `Locations`, `RawInput`, `RawOutput`, `Meta`) is `acp.Patch[T]`. Read with `val, ok := field.Value()` or `ptr := field.Ptr()`. Treat `IsNull()` on `ToolCallUpdate` fields identically to `IsUnset()`.
3. **`RawInput`, `RawOutput`, and `RequestError.Data` Are `json.RawMessage`**: Never type-assert them to `map[string]any`! Check `len(raw) > 0` before `json.Unmarshal(raw, &dst)`. On `ToolCallUpdate`, unwrap the patch first: `if raw, ok := u.RawInput.Value(); ok && len(raw) > 0 { ... }`.
4. **`_meta` Is `acp.Meta`**: Read metadata keys via `var v string; err := meta.Get("key", &v)` (`errors.Is(err, acp.ErrMetaKeyNotFound)` when absent).
5. **64-Bit Integers Everywhere**: `Usage.{InputTokens, OutputTokens, TotalTokens}` and `SessionUsageUpdate.{Used, Size}` are `int64`. `Usage.{ThoughtTokens, CachedReadTokens, CachedWriteTokens}`, `ToolCallLocation.Line`, `ReadTextFileRequest.{Line, Limit}`, and `WaitForTerminalExitResponse.ExitCode` are `*int64`.

### 6.2 Complete `acp.Client` + Optional Interface Implementation Template

```go
package acpdriver

import (
	"context"
	"encoding/json"

	acp "github.com/coder/acp-go-sdk"
	"github.com/xinghe98/skein/pkg/protocol"
)

type acpClientBridge struct {
	// session state, EventSink, ApprovalGate, pending permission cancel map...
}

// Compile-time interface assertions against github.com/coder/acp-go-sdk v0.20.0:
var (
	_ acp.Client                         = (*acpClientBridge)(nil)
	_ acp.ClientUnstableAuthStatusUpdate = (*acpClientBridge)(nil)
)

// 1. Core streaming callback (20 union variants on acp.SessionUpdate)
func (b *acpClientBridge) SessionUpdate(ctx context.Context, params acp.SessionNotification) error {
	u := params.Update
	switch {
	case u.AgentMessageChunk != nil:
		if tb := u.AgentMessageChunk.Content.Text; tb != nil {
			// Emit protocol.EventMessageDelta{Delta: tb.Text}
		}
	case u.AgentThoughtChunk != nil:
		if tb := u.AgentThoughtChunk.Content.Text; tb != nil {
			// Emit protocol.EventThoughtDelta{Delta: tb.Text}
		}
	case u.ToolCall != nil:
		tc := u.ToolCall
		name := tc.Title
		if tc.Name != nil && *tc.Name != "" {
			name = *tc.Name
		}
		_ = name // Emit protocol.EventToolCallStarted & protocol.EventWorkLogEntry
	case u.ToolCallUpdate != nil:
		tu := u.ToolCallUpdate
		status, hasStatus := tu.Status.Value()
		content, hasContent := tu.Content.Value()
		locations, hasLocs := tu.Locations.Value()
		rawOut, hasRawOut := tu.RawOutput.Value()
		_, _, _, _, _, _, _, _ = status, hasStatus, content, hasContent, locations, hasLocs, rawOut, hasRawOut
		// Emit protocol.EventToolCallUpdated (& EventDiffUpdated if ToolCallContentDiff present)
	case u.Plan != nil:
		// u.Plan.Entries ([]acp.PlanEntry{Content, Priority, Status}) -> protocol.EventPlanUpdated
	case u.PlanUpdate != nil:
		if items := u.PlanUpdate.Plan.Items; items != nil {
			// items.Entries -> protocol.EventPlanUpdated
		}
	case u.SessionInfoUpdate != nil:
		if title, ok := u.SessionInfoUpdate.Title.Value(); ok {
			_ = title // Update session title -> protocol.EventSessionUpdated
		}
	case u.ConfigOptionUpdate != nil:
		// Refresh u.ConfigOptionUpdate.ConfigOptions -> protocol.EventSessionUpdated
	case u.CurrentModeUpdate != nil:
		// u.CurrentModeUpdate.CurrentModeId -> protocol.EventSessionUpdated
	case u.Notice != nil:
		// u.Notice.Severity ("info"|"warning"|"error"), u.Notice.Title, u.Notice.Description
	case u.SubagentUpdate != nil:
		// Optional worklog entry of kind "subagent"
	case u.UsageUpdate != nil,
		u.AvailableCommandsUpdate != nil,
		u.UserMessageChunk != nil,
		u.PlanRemoved != nil,
		u.CompactionUpdate != nil,
		u.CompactionSummaryChunk != nil,
		u.PromptSuggestionsUpdate != nil,
		u.SessionMessage != nil,
		u.SessionMessageChunk != nil:
		// Handled or safely ignored
	}
	return nil
}

// 2. Permission gate callback
func (b *acpClientBridge) RequestPermission(ctx context.Context, params acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	// Register turn-scoped cancel func so CancelTurn resolves with Cancelled outcome!
	// Extract metadata safely via Patch[T].Value():
	title, _ := params.ToolCall.Title.Value()
	kind, _ := params.ToolCall.Kind.Value()
	rawInput, _ := params.ToolCall.RawInput.Value()
	locs, _ := params.ToolCall.Locations.Value()
	_, _, _, _ = title, kind, rawInput, locs

	// After ApprovalGate.RequestApproval(reqCtx, approvalReq):
	var decision protocol.ApprovalDecision = protocol.DecisionApproveOnce
	return acp.RequestPermissionResponse{
		Outcome: selectPermissionOutcome(params.Options, decision),
	}, nil
}

func selectPermissionOutcome(options []acp.PermissionOption, d protocol.ApprovalDecision) acp.RequestPermissionOutcome {
	findKind := func(targets ...acp.PermissionOptionKind) (acp.PermissionOptionId, bool) {
		for _, target := range targets {
			for _, opt := range options {
				if opt.Kind == target {
					return opt.OptionId, true
				}
			}
		}
		return "", false
	}
	switch d {
	case protocol.DecisionApproveOnce:
		if id, ok := findKind(acp.PermissionOptionKindAllowOnce, acp.PermissionOptionKindAllowAlways); ok {
			return acp.NewRequestPermissionOutcomeSelected(id)
		}
	case protocol.DecisionApproveSession:
		if id, ok := findKind(acp.PermissionOptionKindAllowAlways, acp.PermissionOptionKindAllowOnce); ok {
			return acp.NewRequestPermissionOutcomeSelected(id)
		}
	case protocol.DecisionDeny:
		if id, ok := findKind(acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways); ok {
			return acp.NewRequestPermissionOutcomeSelected(id)
		}
	}
	return acp.NewRequestPermissionOutcomeCancelled()
}

// 3. Remaining acp.Client methods (stubbed with MethodNotFound when Fs=false & Terminal=false)
func (b *acpClientBridge) ReadTextFile(context.Context, acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	return acp.ReadTextFileResponse{}, acp.NewMethodNotFound(acp.ClientMethodFsReadTextFile)
}
func (b *acpClientBridge) WriteTextFile(context.Context, acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	return acp.WriteTextFileResponse{}, acp.NewMethodNotFound(acp.ClientMethodFsWriteTextFile)
}
func (b *acpClientBridge) CreateTerminal(context.Context, acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	return acp.CreateTerminalResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalCreate)
}
func (b *acpClientBridge) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalKill)
}
func (b *acpClientBridge) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalOutput)
}
func (b *acpClientBridge) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalRelease)
}
func (b *acpClientBridge) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, acp.NewMethodNotFound(acp.ClientMethodTerminalWaitForExit)
}
func (b *acpClientBridge) CreateElicitation(context.Context, acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	return acp.CreateElicitationResponse{Decline: &acp.CreateElicitationDecline{Action: "decline"}}, nil
}
func (b *acpClientBridge) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}
func (b *acpClientBridge) UnstableAuthStatusUpdate(context.Context, acp.UnstableAuthStatusUpdateNotification) error {
	return nil
}

// Helper: Outbound Connection, Handshake, ConfigOption Model/Mode Switch & Prompt
func exampleOutboundCalls(ctx context.Context, conn *acp.ClientSideConnection, cwd string) error {
	initResp, err := conn.Initialize(ctx, acp.InitializeRequest{
		ProtocolVersion: acp.ProtocolVersionNumber,
		ClientInfo: &acp.Implementation{
			Name:    "skein",
			Title:   acp.Ptr("Skein"),
			Version: "0.1.0",
		},
		ClientCapabilities: acp.ClientCapabilities{
			Fs:       acp.FileSystemCapabilities{ReadTextFile: false, WriteTextFile: false},
			Terminal: false,
			Session: &acp.ClientSessionCapabilities{
				ConfigOptions: &acp.SessionConfigOptionsCapabilities{
					Boolean: &acp.BooleanConfigOptionCapabilities{},
				},
				Notices: &acp.NoticeCapabilities{},
			},
			Elicitation: &acp.ElicitationCapabilities{
				Form: &acp.ElicitationFormCapabilities{},
				Url:  &acp.ElicitationUrlCapabilities{},
			},
		},
	})
	if err != nil {
		return err
	}
	_ = initResp

	sessResp, err := conn.NewSession(ctx, acp.NewSessionRequest{
		Cwd:        cwd,
		McpServers: []acp.McpServer{},
	})
	if err != nil {
		return err
	}

	// Switch model via SetSessionConfigOption:
	_, err = conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
		ValueId: &acp.SetSessionConfigOptionValueId{
			SessionId: sessResp.SessionId,
			ConfigId:  acp.SessionConfigId("model"),
			Value:     acp.SessionConfigValueId("anthropic/claude-sonnet-4-5"),
		},
	})
	if err != nil {
		return err
	}

	// Run prompt turn:
	promptResp, err := conn.Prompt(ctx, acp.PromptRequest{
		SessionId: sessResp.SessionId,
		Prompt:    []acp.ContentBlock{acp.TextBlock("Hello")},
	})
	if err != nil {
		return err
	}
	_ = json.RawMessage(nil)
	_ = promptResp.StopReason
	return nil
}
```

### 6.3 Exact `ClientSideConnection` Method Reference (`v0.20.0`)

| Operation | Exact Go Call Signature on `*acp.ClientSideConnection` | Wire JSON-RPC Method |
| --- | --- | --- |
| Handshake | `Initialize(ctx, acp.InitializeRequest) (acp.InitializeResponse, error)` | `"initialize"` |
| Create Session | `NewSession(ctx, acp.NewSessionRequest) (acp.NewSessionResponse, error)` | `"session/new"` |
| Fast Resume Session | `ResumeSession(ctx, acp.ResumeSessionRequest) (acp.ResumeSessionResponse, error)` | `"session/resume"` |
| Replay Load Session | `LoadSession(ctx, acp.LoadSessionRequest) (acp.LoadSessionResponse, error)` | `"session/load"` |
| Fork Session | `UnstableForkSession(ctx, acp.UnstableForkSessionRequest) (acp.UnstableForkSessionResponse, error)` | `"session/fork"` |
| Close Session | `CloseSession(ctx, acp.CloseSessionRequest) (acp.CloseSessionResponse, error)` | `"session/close"` |
| Run Turn | `Prompt(ctx, acp.PromptRequest) (acp.PromptResponse, error)` | `"session/prompt"` |
| Cancel Active Turn | `Cancel(ctx, acp.CancelNotification) error` | `"session/cancel"` *(notification)* |
| Switch Model / Config | `SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest) (acp.SetSessionConfigOptionResponse, error)` | `"session/set_config_option"` |
| Switch Legacy Mode | `SetSessionMode(ctx, acp.SetSessionModeRequest) (acp.SetSessionModeResponse, error)` | `"session/set_mode"` |
| Peer Disconnect Watch | `Done() <-chan struct{}` | *(closes on stdout EOF / scanner error)* |
