# `skein` Wave 1 详细技术设计与跨切片契约规范

> **状态**：待评审（Design Freeze Candidate）
> **前置基线**：Wave 0 已合入 `main`（`1fb2635`），冻结 `pkg/protocol`（`v1`）、`pkg/mobile`、`internal/adapter/adapter.go`、`internal/transport/transport.go`、`internal/relay/hub.go` 与 `apps/desktop` 原生冒烟窗口。
> **本阶段目标**：在不触碰任何 UI 层（`apps/**`）的前提下，通过 **4 个完全独立、零文件交集的并行子 Agent** 完成协议实测校准、SQLite 事件溯源与记忆存储、四通道零遥测远程传输（含 E2EE Relay）、Git Worktree/Patch 引擎及 Neovim 级自定义引擎。

---

## 1. 并行切片边界与零冲突矩阵

### 1.1 并行前 `go.mod` 统一锁定策略（消除并发写冲突）

为杜绝多个并行子 Agent 同时修改根目录 `go.mod` / `go.sum`，在派发 Wave 1 子 Agent 之前，由 **主会话（Coordinator）一次性写入并锁定** Wave 1 所需的全部纯 Go（`CGO_ENABLED=0`）依赖：

| 依赖模块 | 锁定版本 | 使用切片 | 零 CGo / 零 UI 说明 |
| --- | --- | --- | --- |
| `modernc.org/sqlite` | `v1.64.0` | Step 1B (`internal/store`) | 纯 Go SQLite 引擎，支持 Win/macOS/Linux 交叉编译 |
| `github.com/BurntSushi/toml` | `v1.6.0` | Step 1B (`internal/config`), Step 1D (`internal/vim`) | 纯 Go TOML 1.0 解析器（带行号元数据诊断） |
| `github.com/coder/websocket` | `v1.8.15` | Step 1B (`internal/transport`, `internal/relay`) | 纯 Go Context 原生 WebSocket，避免引入 `mygo` 插件包 |
| `golang.org/x/crypto` | `v0.57.0` | Step 1B (`internal/transport`) | 提供纯 Go `ssh` 客户端与 `chacha20poly1305` AEAD（配合标准库 `crypto/ecdh` + `crypto/hkdf`） |

> **铁律**：四个子 Agent 执行期间**均不得修改 `go.mod` 与 `go.sum`**，且不得在非 `apps/desktop` 包引入 `github.com/egoist/mygo`。

### 1.2 四切片文件所有权矩阵

```mermaid
flowchart LR
    subgraph Pre["扇出前预备 (Main)"]
        MOD["锁定 go.mod / go.sum 四项纯 Go 依赖"]
    end

    subgraph Fanout["Wave 1 四路并行子 Agent (零文件交集)"]
        S1A["Step 1A · sa-protocol-scout\n独占写: docs/harness-protocols.md"]
        S1B["Step 1B · sa-daemon-remote\n独占写: internal/{config,store,transport,relay}/**"]
        S1C["Step 1C · sa-git-worktree\n独占写: internal/worktree/**"]
        S1D["Step 1D · sa-vim-engine\n独占写: internal/vim/**"]
    end

    subgraph Gate["扇出后集成门禁 (Main)"]
        AUDIT["go vet + go test ./... + 零 mygo 依赖审计 + 三平台交叉编译 + 线性提交"]
    end

    MOD --> S1A & S1B & S1C & S1D --> AUDIT
```

| 切片 | 子 Agent 标识 | 独占读写范围 | 只读输入契约 | 严禁触碰范围 |
| --- | --- | --- | --- | --- |
| **Step 1A** | `sa-protocol-scout` | `docs/harness-protocols.md` | 本机四家 CLI、`pkg/protocol`、`internal/adapter/adapter.go` | 全仓 `.go` 源码、`go.mod`；**严禁运行 `agy -p` / `--print`** |
| **Step 1B** | `sa-daemon-remote` | `internal/config/**`、`internal/store/**`、`internal/transport/**`、`internal/relay/**` | `pkg/protocol` | `apps/**`、`cmd/**`、`internal/{adapter,worktree,vim}/**`、`go.mod` |
| **Step 1C** | `sa-git-worktree` | `internal/worktree/**` | `pkg/protocol` | `apps/**`、`cmd/**`、`internal/{adapter,config,store,transport,relay,vim}/**`、`go.mod` |
| **Step 1D** | `sa-vim-engine` | `internal/vim/**` | Go 标准库、`github.com/BurntSushi/toml` | `apps/**`、`pkg/**`、`cmd/**`、`internal/{adapter,config,store,transport,relay,worktree}/**`、`go.mod` |

---

## 2. Step 1A 详细设计：四家 Harness 协议实测与校准（`docs/harness-protocols.md`）

### 2.1 本机已探测二进制基线与跨平台解析规则

| Harness | 本机实测路径 | 跨平台可执行文件解析要求（供 Wave 2 驱动遵循） |
| --- | --- | --- |
| **Codex CLI** | `C:\Users\mysta\scoop\apps\nodejs-lts\current\bin\codex`（`.cmd` / `.ps1`） | Windows 下 `exec.LookPath` 优先解析 `.exe` / `.cmd`（禁止直接将 `.ps1` 传给 `exec.Command`），macOS/Linux 直接解析 PATH 二进制 |
| **OMP** | `C:\Users\mysta\AppData\Local\Tern\omp\bin\omp.exe` | 原生单文件可执行程序，直接 `exec.CommandContext` 启动 |
| **OpenCode** | `C:\Users\mysta\scoop\apps\nodejs-lts\current\bin\opencode`（`.cmd` / `.ps1`） | 同 Codex，Windows 下通过 `.exe` / `.cmd` shim 启动，隔离 `stderr` 日志流 |
| **Antigravity** | `C:\Users\mysta\AppData\Local\agy\bin\agy.exe` | 必须经 `adapter.ValidateAntigravityArgs` 校验，仅允许 `agy acp --stdio --disable-telemetry` |

### 2.2 非侵入探测方法与必产出的校准表结构

1. **Codex (`codex app-server`)**：
   - 在临时目录执行 `codex app-server generate-json-schema --out <temp_dir>`，提取精确 JSON Schema：
   - 核准方法名与载荷字段：`initialize` → `initialized`、`thread/start`、`thread/resume`、`thread/fork`、`turn/start`、`turn/steer`、`turn/interrupt`、流式通知（消息增量、思考增量、工具执行、文件补丁）以及服务端反向审批请求帧格式。
2. **OMP (`omp --mode rpc`)**：
   - 核准非 JSON-RPC 的 NDJSON 协议帧：启动后首帧 `ready`、请求帧 `RpcCommand`（`id` / `type` / 参数）、响应帧 `RpcResponse`、大载荷分片帧 `rpc_chunk`（Base64 重组边界与序号规则）、流式事件帧、扩展 UI / 审批回调协议及中断指令。
3. **OpenCode (`opencode acp`) & Antigravity (`agy acp --stdio --disable-telemetry`)**：
   - 结合 `--help` 输出与 `github.com/coder/acp-go-sdk v0.20.0` 标准定义，核准两家在 `initialize` 协商出的 `agentCapabilities` 差异、模型切换扩展字段、`session/request_permission` 选项枚举与 `DecisionApproveOnce` / `DecisionApproveSession` / `DecisionDeny` 的双向映射。
4. **交付物验收要求（`docs/harness-protocols.md`）**：
   - 每家独立章节包含：启动参数与环境变量、帧分隔符约定、握手时序图、完整入站/出站 JSON 样例、到 `pkg/protocol.EventType`（16 类标准事件）的逐字段映射表、7 位 `protocol.Capabilities` 静态+动态判定表、以及子进程退出的三段式清理策略（关 `stdin` → 平台信号 → 超时强杀）。

---

## 3. Step 1B 详细设计：配置、SQLite 事件溯源存储与四通道远程层

### 3.1 `internal/config`：`~/.skein/` 配置目录与校验回退

- **目录布局与权限契约**：
  - 根目录优先级：`$SKEIN_HOME` 非空时优先，否则取 `os.UserHomeDir() + "/.skein"`（目录权限 `0700`）。
  - 敏感凭据文件强制 `0600`（Unix `chmod 0600`；Windows 继承用户私有目录 ACL 并在读取时校验非空）：
    - `daemon.json`（`protocol.DaemonEndpointFile`：PID、回环监听地址、256-bit Token）
    - `tls/server.crt`、`tls/server.key`（自签 Ed25519 证书与私钥）
    - `relay_identity.json`（Host 静态 X25519 密钥对与已注册 Route 元数据）
    - `paired_tokens.json` 或存入 SQLite `paired_clients` 表
- **`config.toml` 结构定义**：

```toml
# ~/.skein/config.toml
language = "auto"          # "auto" | "zh-CN" | "en-US"
theme = "T3 Dark"          # "T3 Dark" | "Everforest" | "Gruvbox" | "T3 Light" | 自定义主题名
preset = "qwerty-hjkl"     # "qwerty-hjkl" | "colemak-neui"
ime_mode = "remember"      # "remember" | "off_on_normal"
editor = "nvim"            # 外部编辑器命令模板，支持 "{file}" 与 "+{line}"

[layout]
sidebar_width = 248.0
right_panel_width = 440.0
terminal_height = 210.0
statusbar = "minimal"      # "minimal" | "lualine" | "hidden"
show_tabline = false

[daemon]
loopback_listen = "127.0.0.1:0"
wss_listen = ""            # 例如 "100.84.12.9:49280"（空表示仅开启本机回环）
relay_url = ""             # 例如 "wss://relay.example.net/v1/route"（可选自建或自定义 E2EE Relay）
relay_auto_bind = false

[harnesses.agy]
binary = ""                # 可选覆盖路径；参数由 adapter 层硬锁为 acp --stdio --disable-telemetry
```

- **核心 Go 接口（`internal/config/config.go`）**：

```go
package config

type Diagnostic struct {
    File    string
    Line    int
    Column  int
    Code    string
    Message string
}

type Snapshot struct {
    HomeDir string
    Config  AppConfig
}

type Manager struct { /* 持有原子指针 atomic.Pointer[Snapshot]，解析失败保留上一份有效配置 */ }

func ResolveHomeDir() (string, error)
func NewManager(homeDir string) (*Manager, []Diagnostic, error)
func (m *Manager) Current() *Snapshot
func (m *Manager) Reload() (*Snapshot, []Diagnostic, error)
func WriteDaemonEndpoint(homeDir string, ep protocol.DaemonEndpointFile) error
func ReadDaemonEndpoint(homeDir string) (protocol.DaemonEndpointFile, error)
```

- **配置热重载诊断与 UI 告警条契约（P1-3）**：
  - `internal/config` 与 `internal/vim` 统一使用同一诊断模型 `Diagnostic{File, Line, Column, Code, Message}`；当 `config.toml`、`keymap.toml` 或 `hooks.toml` 热重载校验失败时，保留上一份有效配置快照，并通过回调/状态投影向 UI 通知全部诊断条目。
  - 前端在 `ChatHeader` 正下方渲染非模态琥珀色诊断告警条（`⚠ <file>:<line>:<col> <message> — 已保留上一份有效配置`），提供 **`[在 $EDITOR +<line> 中打开]`** 与 **`[✕ 忽略]`** 两个动作，禁止静默吞错。

---

### 3.2 `internal/store`：零 CGo SQLite 事件溯源与记忆持久化

- **连接池与并发策略**：
  - 驱动：`modernc.org/sqlite`（`sql.Open("sqlite", dsn)`）。
  - 初始化必执 Pragmas：`PRAGMA journal_mode = WAL; PRAGMA synchronous = NORMAL; PRAGMA foreign_keys = ON; PRAGMA busy_timeout = 5000;`
  - 读写分离句柄：`writeDB`（`SetMaxOpenConns(1)`，串行化事务追加与单调 `seq` 分配）+ `readDB`（`SetMaxOpenConns(4)`，支持并发 `ReplayEvents`、`ListSessions`、`GetSessionDigest` 零阻塞读取）。

- **SQLite v1 DDL 表结构（`internal/store/migrations/001_init.sql`）**：

```sql
CREATE TABLE IF NOT EXISTS schema_migrations (
    version       INTEGER PRIMARY KEY,
    applied_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS projects (
    id             TEXT PRIMARY KEY,
    host_id        TEXT NOT NULL,
    name           TEXT NOT NULL,
    root_path      TEXT NOT NULL UNIQUE,
    default_branch TEXT NOT NULL DEFAULT 'main',
    created_at_ms  INTEGER NOT NULL,
    updated_at_ms  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS worktrees (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    path          TEXT NOT NULL UNIQUE,
    branch        TEXT NOT NULL,
    base_branch   TEXT NOT NULL DEFAULT '',
    head_commit   TEXT NOT NULL DEFAULT '',
    additions     INTEGER NOT NULL DEFAULT 0,
    deletions     INTEGER NOT NULL DEFAULT 0,
    changed_files INTEGER NOT NULL DEFAULT 0,
    is_main       INTEGER NOT NULL DEFAULT 0,
    dirty         INTEGER NOT NULL DEFAULT 0,
    updated_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS sessions (
    id                    TEXT PRIMARY KEY,
    project_id            TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    worktree_id           TEXT NOT NULL,
    host_id               TEXT NOT NULL,
    parent_session_id     TEXT NOT NULL DEFAULT '',
    title                 TEXT NOT NULL,
    harness               TEXT NOT NULL,
    model                 TEXT NOT NULL DEFAULT '',
    access_mode           TEXT NOT NULL DEFAULT 'ask',
    status                TEXT NOT NULL DEFAULT 'idle',
    capabilities_json     TEXT NOT NULL DEFAULT '{}',
    resume_token          TEXT NOT NULL DEFAULT '',
    last_seq              INTEGER NOT NULL DEFAULT 0,
    session_seq           INTEGER NOT NULL DEFAULT 0,
    unread_approvals      INTEGER NOT NULL DEFAULT 0,
    additions             INTEGER NOT NULL DEFAULT 0,
    deletions             INTEGER NOT NULL DEFAULT 0,
    summary               TEXT NOT NULL DEFAULT '',
    active_tool           TEXT NOT NULL DEFAULT '',
    pending_approval_json TEXT NOT NULL DEFAULT '',
    archived              INTEGER NOT NULL DEFAULT 0,
    created_at_ms         INTEGER NOT NULL,
    updated_at_ms         INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_sessions_project_updated
    ON sessions(project_id, archived, updated_at_ms DESC);

-- 全局单调递增事件日志：seq 为跨会话全局游标，支撑断线重连 after_seq 零漏帧追赶
CREATE TABLE IF NOT EXISTS session_events (
    seq           INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id    TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
    session_seq   INTEGER NOT NULL,
    turn_id       TEXT NOT NULL DEFAULT '',
    event_type    TEXT NOT NULL,
    payload_json  TEXT NOT NULL,
    created_at_ms INTEGER NOT NULL,
    UNIQUE(session_id, session_seq)
);

CREATE INDEX IF NOT EXISTS idx_session_events_session_seq
    ON session_events(session_id, seq ASC);

-- 结构化会话/项目记忆表（由后端独占维护，不污染前端层）
CREATE TABLE IF NOT EXISTS session_memories (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL,
    session_id    TEXT NOT NULL DEFAULT '',
    scope         TEXT NOT NULL, -- 'project' | 'session' | 'preference'
    mem_key       TEXT NOT NULL,
    content       TEXT NOT NULL,
    tags_json     TEXT NOT NULL DEFAULT '[]',
    updated_at_ms INTEGER NOT NULL,
    UNIQUE(project_id, session_id, scope, mem_key)
);

-- 远端配对签发的设备令牌表（存 SHA-256 令牌摘要，不落盘明文 Token）
CREATE TABLE IF NOT EXISTS paired_clients (
    id               TEXT PRIMARY KEY,
    client_name      TEXT NOT NULL,
    client_platform  TEXT NOT NULL,
    token_sha256_hex TEXT NOT NULL UNIQUE,
    issued_at_ms     INTEGER NOT NULL,
    last_seen_at_ms  INTEGER NOT NULL,
    revoked          INTEGER NOT NULL DEFAULT 0
);
```

- **核心 Go 接口（`internal/store/store.go`）**：

```go
package store

type MemoryEntry struct {
    ID        string
    ProjectID string
    SessionID string
    Scope     string
    Key       string
    Content   string
    Tags      []string
    UpdatedAt time.Time
}

type Store struct { /* writeDB + readDB + currentSeq atomic.Uint64 */ }

func Open(ctx context.Context, dbPath string) (*Store, error) // 支持 ":memory:" 或临时文件单测
func (s *Store) Close() error
func (s *Store) CurrentSeq() uint64

// 项目、工作树与会话生命周期
func (s *Store) UpsertProject(ctx context.Context, p protocol.Project) error
func (s *Store) ListProjects(ctx context.Context) ([]protocol.Project, error)
func (s *Store) UpsertWorktree(ctx context.Context, wt protocol.WorktreeInfo) error
func (s *Store) ListWorktrees(ctx context.Context, projectID string) ([]protocol.WorktreeInfo, error)
func (s *Store) CreateSession(ctx context.Context, sess protocol.Session) error
func (s *Store) UpdateSession(ctx context.Context, sess protocol.Session) error
func (s *Store) GetSession(ctx context.Context, sessionID string) (protocol.Session, error)
func (s *Store) ListSessions(ctx context.Context, projectID string, includeArchived bool) ([]protocol.Session, error)
func (s *Store) GetSessionDigest(ctx context.Context, sessionID string) (protocol.SessionDigest, error)

// 原子事件追加（同一事务内分配全局 seq + session_seq 并同步更新 sessions 摘要列）
// 注意：payload 内若携带可选 `client_msg_id` 字段须原样持久化于 `payload_json`，供客户端 `after_seq` 追帧时做乐观更新幂等去重
func (s *Store) AppendEvent(ctx context.Context, sessionID, turnID string, typ protocol.EventType, payload any) (protocol.EventEnvelope, error)
func (s *Store) ReplayEvents(ctx context.Context, params protocol.ReplayEventsParams) (protocol.ReplayEventsResult, error)

// 记忆与远端设备鉴权
func (s *Store) UpsertMemory(ctx context.Context, m MemoryEntry) error
func (s *Store) ListMemories(ctx context.Context, projectID, scope string) ([]MemoryEntry, error)
func (s *Store) RecordPairedToken(ctx context.Context, id, clientName, platform, tokenSHA256Hex string) error
func (s *Store) VerifyPairedToken(ctx context.Context, rawToken string) (bool, error)
```

- **断线 `after_seq` 追帧期间的 UI 同步指示与乐观去重契约（P1-6）**：
  - 当客户端重连且 `localLastSeq < handshake.CurrentSeq` 正在分页拉取 `events.replay` 时，`ChatHeader` 主机胶囊进入脉冲同步态（如 `[devbox·SSH ↻ 同步中 1200/1260]`），同时**临时禁用 `PendingApproval` 审批横幅的 `[y]/[a]/[d]` 按钮**并提示正在同步最新状态，防止对已过期审批误点击触发 `ERR_APPROVAL_EXPIRED`，直到 `HasMore == false` 追平当帧立即解锁。
  - 弱网下 `turn.start` / `turn.steer` 的本地乐观气泡携带 `client_msg_id`；后端 `AppendEvent` 原样透传该字段至 `payload_json`，客户端追帧回放命中同一 `client_msg_id` 时将乐观气泡平滑替换为服务端 `seq` 正式消息；若追平后仍未确认则提示 `[! 未送达 · 点击重发]`。

---

### 3.3 `internal/transport` + `internal/relay`：四通道零遥测传输与 E2EE 盲转发握手

在 Wave 0 已冻结的 `transport.Stream` / `transport.Dialer` / `transport.Registry` 之上，Step 1B 完整实现四个拨号器与服务端监听器：

1. **通道 1 — `local`（`internal/transport/local.go`）**：
   - `skeind` 启动时使用 `crypto/rand` 生成 32 字节（64 hex 字符）Token，写入 `~/.skein/daemon.json`（`0600`）。
   - 客户端拨号 `ws://127.0.0.1:<port>/ws`，在 HTTP Header `Authorization: Bearer <token>`（及首帧 `auth.handshake`）中采用 `subtle.ConstantTimeCompare` 恒定时间比对。
2. **通道 2 — `ssh`（`internal/transport/ssh.go`）**：
   - 基于 `golang.org/x/crypto/ssh`：支持指定私钥文件与本机 SSH Agent，强制校验 `known_hosts`（首次未知主机返回结构化指纹确认错误，拒绝盲目 `InsecureIgnoreHostKey`）。
   - 连接成功后通过 `sshClient.Dial("tcp", remoteLoopbackAddr)` 转发至远端 `skeind` 的 `127.0.0.1` 回环端口，并启动后台 `keepAliveLoop(ctx, 15*time.Second, maxMiss=3)`。
3. **通道 3 — `wss`（`internal/transport/wss.go` + `pairing.go`）**：
   - 自动生成自签 **Ed25519** 证书（有效期 10 年，计算 `sha256:<hex(sha256(cert.Raw))>` 指纹）。
   - 客户端 `tls.Config` 固定 `MinVersion: tls.VersionTLS13`，在 `VerifyConnection` 钩子中严格比对配对钉扎的 `sha256:` 指纹（不匹配立即中断并返回 `protocol.ErrCertFingerprintMismatch`，其 `RPCError.Args` 必须携带 `{"host": hostName, "expected": pinnedHex, "actual": actualHex}`）。
   - `PairingManager` 暴露 `CreateBundle(ctx)`（对应桌面端配对请求 `auth.pair_invite`）、`ListPairedClients(ctx)` 与 `RevokePairedClient(ctx, id)`：生成一次性配对码 `SKN-XXXX-XXXX`（TTL 5 分钟，连续输错 5 次立即作废重签），调用 `auth.pair` 兑换持久化 256-bit Bearer Token（服务端仅存 SHA-256 哈希于 `paired_clients`）。
   - **桌面与移动端配对及指纹异常契约（P1-4 & P1-5）**：
     - 桌面端配对弹窗需展示双模 QR 码、`SKN-XXXX-XXXX` 短码、**5:00 实时倒计时进度条**（失效后自动置灰并提示 `[重新生成配对码]`），以及包含通道标识（`✓ Direct WSS` / `✓ E2EE Relay Fallback`）。
     - `pkg/mobile.Bridge` 必须在 `RegisterPairingJSON` 时持久化保存 `bundle.OneTimeCode` 与 `bundle.ExpiresAt`（暴露 `PendingOneTimeCode(hostID)` 与 `PendingPairingExpiresAtUnixMs(hostID)`）以完成后续 `auth.pair` 令牌兑换；移动端连接状态回调需向 Kotlin/Swift 传递细粒度相位（`connecting_wss` | `fallback_relay` | `syncing_seq` | `live` | `disconnected`）与结构化错误参数 `errArgsJSON`。
     - 当出现 `ErrCertFingerprintMismatch` 或 `ErrRelayE2EEAuthFailed` 时，`RPCError.Args` 统一返回 `{"host", "expected", "actual"}`；前端**严禁提供一键“忽略风险继续连接”**，必须弹出高危安全阻断模态框，以 4 字符分组等宽字体对比展示 `expected` 与 `actual` 指纹，仅提供 **`[重新输入配对码 / 扫码更新主机钉扎]`** 安全恢复路径。
4. **通道 4 — `relay`（`internal/transport/relay_e2ee.go` + `internal/relay/ws_server.go`）**：
   - **安全目标**：穿透双端 NAT / 5G 蜂窝网；中继服务器 `skein-relay` 仅做基于 `RouteID` 的内存盲转发，**无私钥、无明文、无账号、无遥测**。
   - **密码学套件（`X25519-ChaCha20Poly1305`，零额外依赖）**：
     - 密钥交换：Go 标准库 `crypto/ecdh.X25519()` + `crypto/hkdf`（`SHA-256`）
     - 对称 AEAD：`golang.org/x/crypto/chacha20poly1305`（12 字节 Nonce）

```mermaid
sequenceDiagram
    participant Host as skeind (HostStaticPriv/Pub)
    participant Relay as skein-relay (盲转发节点)
    participant Client as Client / Mobile (持有扫码得到的 HostStaticPub)

    Host->>Relay: WS 连接 + RelayEnvelope{type:"relay.bind", role:"host", route_id}
    Client->>Relay: WS 连接 + RelayEnvelope{type:"relay.bind", role:"client", route_id}
    Relay-->>Host: RelayEnvelope{type:"relay.ready", route_id}
    Relay-->>Client: RelayEnvelope{type:"relay.ready", route_id}

    Note over Client,Host: E2EE 双向握手帧均封装在 relay.ciphertext 或握手中转帧内，绑定 HostStaticPub 防中间人替换
    Client->>Host: ClientHello (ClientEphPubX25519)
    Host->>Client: HostHello (HostEphPubX25519 + Proof AEAD[ikm = ECDH(Eph,Eph) || ECDH(ClientEph,HostStatic)])
    Note over Client,Host: HKDF-SHA256 派生方向分离密钥 k_c2h / k_h2c；AAD = route_id || sender_role || seq
    Client->>Relay: RelayEnvelope{type:"relay.ciphertext", seq:1, nonce, ciphertext}
    Relay->>Host: 盲转发原样密文帧（不解密、不落盘）
```

   - **重放与反射防护**：两个方向独立维护严格递增 `uint64` `seq`（写入 12 字节 Nonce 的低 8 字节，高 4 字节固定方向标识 `0x01`/`0x02`），并将 `route_id || sender_role || seq` 作为 AEAD `AdditionalData`；接收端拒绝任何 `seq <= lastRecvSeq` 的重放或乱序帧，篡改或 `HostStaticPub` 校验失败立即返回携带 `{"host", "expected", "actual"}` 的 `protocol.ErrRelayE2EEAuthFailed`。

---

## 4. Step 1C 详细设计：Git Worktree 与 Patch Diff 引擎（`internal/worktree`）

### 4.1 跨平台 Git 执行守卫

- 所有 `git` 子进程统一注入环境变量：`LC_ALL=C`、`GIT_TERMINAL_PROMPT=0`，并附带 `-c core.quotepath=false`（防止中文路径被转义为 `\346\265...` 八进制序列，保证 `editor.ParsePatch` 解析到的文件名与真实 UTF-8 路径完全一致）。
- Patch 路径分隔符统一归一化为正斜杠 `/`；前端在右侧 `Diff` 顶栏与 `Files` 列表展示深层中文路径时采用**文件名主次分离渲染**（`path.Base` 粗体优先完整展示，`path.Dir` 弱化次级展示），避免长路径右侧截断遮挡真实文件名。
- **双阶段安全清理与 Windows 长路径/句柄占用处理（P1-7）**：
  - `worktree.Manager.Remove` 执行清理前先触发会话/PTY 回收回调，优雅关闭绑定在该 `worktreePath` 下的空闲会话与 Ghostty PTY 句柄；
  - Windows 下删除深层目录遇到 `MAX_PATH (260)` 报错时，自动回退使用 `\\?\` 扩展长路径清理残留目录；若仍遇到外部进程导致的 `ERROR_SHARING_VIOLATION` 句柄锁，返回结构化错误并在 `RPCError.Args` 中携带 `{"locked_path": path}`，供前端展示 `[关闭关联终端并重试]` / `[仅解绑会话保留目录]`。
- **合并历史红线与原子回滚/冲突恢复契约（P0-4）**：
  - `MergeLinear` 仅提供 `MergeSquash`（`git merge --squash <branch>` + 必填语义化提交标题校验，拒绝为空或以 `Merge branch` 开头的默认标题）与 `MergeRebaseFF`（`git rebase <target>` + `git merge --ff-only`）两种线性策略，物理阻断裸 Merge Commit。
  - **原子失败回滚保证**：一旦 `MergeLinear` 在执行 `git merge --squash`、`git commit` 或 `git rebase` 过程中发生非零退出或冲突，**必须在返回错误前自动执行 `git merge --abort` / `git reset --merge` / `git rebase --abort`**，确保目标主分支（`main`）绝不处于半合并脏状态。
  - **结构化冲突返回与前端合入浮层**：冲突或工作区未干净时返回 `*protocol.RPCError`（`protocol.ErrWorktreeConflict` / `protocol.ErrWorktreeDirty`），其 `Args` 必须携带 `strategy`、`source_branch`、`target_branch`、`conflicted_files`（`[]string`）与 `reason`；前端 `ChatHeader` 的 `[+N -N Commit ▾]` 按钮展开**线性合入浮层（Linear Merge Popover）**，支持选择 `Squash & Commit` / `Rebase & Fast-Forward`、实时校验语义化 Commit Message，并在 `ERR_WORKTREE_CONFLICT` 时渲染冲突文件清单及 **`[交由当前 Agent 在 Worktree 内解决冲突]`** / **`[在 $EDITOR 中打开]`** 一键恢复卡片。

### 4.2 核心 Go 接口（`internal/worktree/manager.go`）

```go
package worktree

type MergeStrategy string

const (
    MergeSquash   MergeStrategy = "squash"
    MergeRebaseFF MergeStrategy = "rebase_ff"
)

type CreateOptions struct {
    RepoRoot   string
    WorktreeDir string // 目标检出路径
    Branch     string  // 新建或检出分支名
    BaseRef    string  // 默认取仓库默认分支 HEAD
}

type MergeOptions struct {
    RepoRoot      string
    SourceBranch  string
    TargetBranch  string // 默认 "main"
    Strategy      MergeStrategy
    CommitMessage string // MergeSquash 时必填，且禁止以 "Merge branch" 开头
}

type Manager struct {
    GitBinary string // 为空时自动 LookPath("git")
}

func NewManager(gitBinary string) *Manager

func (m *Manager) DetectRepo(ctx context.Context, path string) (repoRoot, defaultBranch string, err error)
func (m *Manager) List(ctx context.Context, repoRoot string) ([]protocol.WorktreeInfo, error)
func (m *Manager) Create(ctx context.Context, opts CreateOptions) (protocol.WorktreeInfo, error)
func (m *Manager) Diff(ctx context.Context, worktreePath string) (protocol.DiffUpdatedPayload, error)
func (m *Manager) ApplyPatchHunk(ctx context.Context, worktreePath, unifiedPatch string, reverse bool) error
func (m *Manager) MergeLinear(ctx context.Context, opts MergeOptions) error
func (m *Manager) Remove(ctx context.Context, repoRoot, worktreePath string, deleteBranch bool) error
```

- **单测验收要求**：在 `t.TempDir()` 中动态初始化真实临时 Git 仓库，完整覆盖：含中文文件名的新增/修改/删除 Unified Patch 生成（校验输出格式与 `git apply` 双向可逆）、工作树创建与状态统计、单 Hunk 正向应用与反向还原（Revert）、`MergeSquash` 与 `MergeRebaseFF` 线性历史校验（确认 `git log --merges` 为空）、以及安全清理。

---

## 5. Step 1D 详细设计：Neovim 级零硬编码自定义引擎（`internal/vim`）

### 5.1 向后兼容契约（保障 `apps/desktop` 零修改无缝编译）

Step 1D 在 `internal/vim` 原地演进升级，**必须完整保留** Wave 0 已导出的标识符与方法签名：
- 类型与常量：`Mode`（9 模态）、`Context`（11 上下文）、`Preset`（`PresetQwertyHJKL` / `PresetColemakNEUI`）及全部 `Action*` 常量；
- 方法：`NewActionRegistry()`、`NewEngine(reg)`、`Engine.Registry()`、`Mode()`、`SetMode()`、`Context()`、`SetContext()`、`Preset()`、`SetPreset()`、`TogglePreset()`、`InputMethodEnabled()`、`InsertHintKey()`、`NavHintKeys()`、`Dispatch(now, chord)`、`NormalizeKey(...)`。

### 5.2 核心机制深化设计

1. **`noremap` vs `remap` 与数字计数前缀（对齐 `xinghe98/neovim_lua`）**：
   - **计数累加器**：在 `NORMAL` / `VISUAL` / `OP-PENDING` 下，前导 `[1-9][0-9]*`（注意单独的 `0` 在无前导计数时代表行首动作 `nav.line_start`，有前导计数如 `10j` 时作为数字累加）自动记入 `count`，在动作触发时通过 `args["count"]`（如 `"5"`）传入 `ActionFunc`。
   - **`noremap`（默认 `true`）与 `remap` 区分**：
     - 当 `colemak-neui` 定义 `U -> 5k`（`noremap = true`）且同时定义 `k -> mode.insert` 时，`5k` 严格针对**基准默认键表（Base Canonical Table）**展开为 `count=5` + `nav.up`，绝不误触发 `colemak` 覆盖后的 `k -> mode.insert`！
     - 当用户显式配置 `remap = true` 时，允许映射到另一自定义键序列，但加载期通过有向图环检测与运行时 `maxRemapDepth = 16` 双重防护死循环。
2. **多步管线（`Pipeline`）、带参 Action 与 `unbind`**：
   - 单条按键规则可绑定：
     - 单个 `action = "panel.toggle_sidebar"` + 可选 `args = { ... }`；
     - 多步串行 `pipeline = [{ action = "..." }, { action = "..." }]`（任一步返回 error 则中止管线）；
     - `unbind = true`：显式屏蔽预设中的默认绑定（对齐 `vim.keymap.del`）。
3. **逻辑键与物理键双匹配（`match_mode`）**：
   - `KeyEvent` 支持携带 `LogicalKey` 与 `PhysicalKey`（USB HID / ANSI 键位），用户在系统层已开 AHK/OS Colemak 时可切 `match_mode = "physical"` 或保持默认 `"logical"`，避免双重重映射。
4. **自动派生 `which-key` 提示树（`internal/vim/whichkey.go`）**：
   - 当存在未完成的多键前缀（如 `<Space>`、`g`、`t`、`[`、`]`）且停留超过 `WhichKeyDelay`（默认 `250ms`），`Engine.PendingHints()` 按键名字典序返回当前 `(Mode, Context)` 下所有可达的下一跳候选 `[]KeyHint{Key, Label, IsGroup}`。
5. **纯算法 `Flash` 跳转标签生成器与零遮挡视觉规范（`internal/vim/flash.go` — P1-1）**：
   - 新增 `ActionFlashStart = "nav.flash"`（默认绑定 `s`），进入 `ModeOverlay`（子状态 `flash`）并在 `Engine` 暴露 `FlashQuery() string` 与 `FlashTargets() []FlashTarget{SourceID string, ByteOffset int, MatchLen int, Label string}`。
   - 输入可见文本块切片 `[]FlashSource{ID string, Text string}` 与搜索词 `query`，大小写智能匹配（`smartcase`）产出命中点列表，并从主行键池（`qwerty` 用 `asdfghjklqwertyuiopzxcvbnm`，`colemak-neui` 优先 `arstdhneioqwfpgjluyzxcvbkm`）分配无冲突标签——**自动剔除在原文匹配位置紧跟出现的下一个字符**（与 `folke/flash.nvim` 一致，确保继续输入搜索词与按标签跳转永不冲突）。
   - **视觉对比度与零遮挡规范**：Flash 激活时将所有未命中文本块降噪至透明度 `0.38`，仅保持命中词 `1.0` 原亮高亮；高对比度标签胶囊（`FlashLabelBg` + `FlashLabelFg` + 1px 描边）**锚定于命中词末尾紧邻的下一个字符位置**，避免遮挡命中词本身。
6. **会话级记忆输入法状态机与 ASCII Guard（`internal/vim/ime.go` — P1-2）**：
   - `IMEMemory` 按 `targetID`（如 `sessionID` 或 `"composer"` / `"picker"`）持久化记录每个会话的输入法开关偏好；新增 `ActionToggleIME = "composer.toggle_ime"`（默认 `INSERT` 下 `<C-Space>`，亦可点击 `ChatComposer` 右下角 `[中 IME]` / `[EN 直通]` 高辨识度状态胶囊显式切换）。
   - 暴露 `Engine.EffectiveIME(targetID, currentTokenPrefix string) bool`：在 `NORMAL` / `VISUAL` / `OP-PENDING` 下强制返回 `false`；在 `INSERT` 下恢复该 `targetID` 记忆值，但当光标位于未闭合的词首 `@`（文件引用）或 `/`（斜杠命令）token 内时**临时返回 `false`（ASCII Guard）**，避免输入 `@ssh.go` 或 `/plan` 时触发中文拼音候选框，token 闭合（遇到空白或换行）后无缝恢复会话记忆。
7. **终端透传、输入框模态同步与上下文焦点视觉规范（P0-1 ~ P0-3）**：
   - **`ModeTerminal` `<Esc>` 超时透传**：在 `TERMINAL` 模式下，第一下 `<Esc>` 仅开启 `250ms` 前缀等待窗口；若超时未按第二下 `<Esc>` 则向 PTY 子进程补发 `0x1b`（单次 `ESC`），连按 `<Esc><Esc>` 或 `<C-\><C-n>` 立即触发 `ActionPTYLeave` 返回 `NORMAL`；点击 PTY 外部面板统一调用 `returnToNormalFocus(ctx)` 退出终端/输入框模态并恢复根键盘焦点。
   - **输入框双向模态同步与上下文分发**：搜索框（`ModePicker`）、Diff 行内批注（`ModeDiffNote`）、内联重命名（`ModeInsert`）与 Vim 引擎双向绑定并支持 `<Esc>` 退回 `NORMAL`；`nav.down` / `nav.up` 等导航动作严格按当前 `Context`（`CtxSidebar` / `CtxTimeline` / `CtxDiff`）分发到对应列表或视图，且在 `NORMAL` 模式下为当前活跃面板 Header 绘制 `1.5px` 强调色底边作为焦点视觉指示。
8. **声明式 `keymap.toml` / `hooks.toml` 加载与热重载回退（`internal/vim/toml_config.go` — P1-3）**：

```toml
# ~/.skein/keymap.toml 示例
preset = "colemak-neui"
leader = "<Space>"
which_key_delay_ms = 250
match_mode = "logical"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>l"
unbind = true

[[bind]]
mode = "NORMAL"
context = "diff"
keys = "<Leader>as"
action = "diff.annotations_send_all"
args = { submit = "false" }

[[bind]]
mode = "NORMAL"
context = "diff"
keys = "<Leader>aS"
pipeline = [
  { action = "diff.annotations_send_all", args = { submit = "true" } },
  { action = "pane.focus_up" }
]
```

```toml
# ~/.skein/hooks.toml 示例
[[hook]]
event = "ApprovalRequested" # SessionCreated | TurnStarted | TurnCompleted | ApprovalRequested | DiffUpdated | ModeChanged
filter = { context = "*" }
pipeline = [
  { action = "ui.notify_approval" }
]
```

   - `Engine.LoadTOML(keymapBytes, hooksBytes []byte) ([]Diagnostic, error)`：统一使用 `Diagnostic{File, Line, Column, Code, Message}`（与 `internal/config` 对齐），并在 `Engine` 暴露 `Diagnostics() []Diagnostic` 与 `OnDiagnostics(func([]Diagnostic))` 订阅回调；若存在未知模态、未知语法、循环 `remap` 或 TOML 解析错误，**保持引擎当前生效的键位与钩子快照原封不动**，同时由桌面端在 `ChatHeader` 下方渲染非模态热重载告警条（含一键 `$EDITOR +<line>` 定位按钮）。

---

## 6. Wave 1 集成验收门禁（Execution Gate）

四个并行子 Agent 全部返回后，由主会话统一执行以下 5 道门禁：

1. **协议校准文档核验**：确认 `docs/harness-protocols.md` 完整覆盖四家真实实测字段，且全仓检索无任何 `agy -p` / `agy --print` 调用。
2. **静态架构红线审计**：`go list -deps ./cmd/skeind ./cmd/skein-relay ./pkg/... ./internal/...` 结果**零 `github.com/egoist/mygo`**。
3. **全仓单元与并发测试**：`go vet ./...` 与 `go test -v ./...` 全绿（覆盖 SQLite 事务追帧、E2EE Relay 篡改/重放拦截、临时 Git 仓库 Worktree/Patch/线性合入、Vim `noremap`/`remap`/`unbind`/`Flash`/`TOML` 回退及桌面端 `ui.NewTester` 兼容性）。
4. **三平台零 CGo 交叉编译**：执行 `scripts/check-cross-compile.ps1`，确认 `windows/amd64`、`darwin/arm64`、`darwin/amd64`、`linux/amd64` 下 `skeind`、`skein-relay`、`apps/desktop` 全部 `CGO_ENABLED=0` 编译通过。
5. **线性 Git 历史提交**：确认 `git status` 干净后，在 `main` 生成清晰语义化提交，进入 Wave 2。

---

## 7. 子 Agent 与模型清单（Wave 1 执行分工确认）

> **环境模型可用性核对说明**：当前主会话实际运行模型为 **Gemini 4 Carbon（High 推理档位）**。`invoke_subagent` 工具支持 `inherit` / `pro` / `flash` / `flash_lite` 四个档位：`inherit` 确定继承主会话的 **Gemini 4 Carbon（High 推理档位）**；`flash` 路由至当前环境可用的轻量快速模型档位（工具层未暴露底层子版本号，如实标注）。执行阶段派发前先通过 `define_subagent` 注册专用角色，派发后逐一核对实际运行模型与本表一致。

| 子 Agent 标识 | 子 Agent 类型 / 角色 | 负责切片与独占范围 | 运行模型（含推理档位） | 选择依据 |
| --- | --- | --- | --- | --- |
| `main (Coordinator)` | 主会话 / 架构统筹与集成验收 | 预锁定 `go.mod` 依赖、扇出调度、跨切片验收与线性提交 | **Gemini 4 Carbon（High 推理档位）** | 持有完整仓库上下文，把控依赖锁定、零 UI 渗入审计与三平台交叉编译门禁 |
| `sa-protocol-scout` | 自定义 `protocol-inspector`（只读命令探测 + 文档写入） | Wave 1 / Step 1A：`docs/harness-protocols.md` | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 需精确对齐 4 家异构协议 Schema 细节并严格遵守禁 `agy -p` 合规边界 |
| `sa-daemon-remote` | 自定义 `go-engineer`（可读写测试） | Wave 1 / Step 1B：`internal/{config,store,transport,relay}/**` | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 涉及 SQLite WAL 读写分离、TLS 指纹钉扎、SSH 隧道保活与 `X25519-ChaCha20Poly1305` E2EE 握手安全 |
| `sa-git-worktree` | 自定义 `go-engineer`（可读写测试） | Wave 1 / Step 1C：`internal/worktree/**` | `flash`（环境轻量快速档位；底层小版本号由宿主路由，无法硬锁具体子版本） | 模块边界高度自包含，以标准 Git CLI 调用、Unified Patch 解析校验与线性合入守卫为主 |
| `sa-vim-engine` | 自定义 `go-engineer`（可读写测试） | Wave 1 / Step 1D：`internal/vim/**` | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 需精确实现 `noremap`/`remap` 环检测、计数前缀、`Flash` 标签无冲突算法、TOML 回退及与 Wave 0 GUI 的无缝兼容 |
