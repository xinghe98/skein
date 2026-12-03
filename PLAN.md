# `skein` 实施计划（全栈纯 Go + MyGo Native UI）

> **模块**：`github.com/xinghe98/skein`（Go `1.27.3` + `github.com/egoist/mygo v0.11.1`）
> **核心定位**：**跨平台（Windows / macOS / Linux）原生 120fps 桌面 GUI + 零遥测远程控制优先 + Neovim 级深度自定义 + 中英双语（`zh-CN` / `en-US`）**的多 Agent 编排控制面（页面排布复刻 T3 Code，TUI 暂不作为 MVP，二期平滑对接移动端远程伴侣）。

---

## 1. 硬约束（Hard Invariants）

| 约束域 | 架构决策 | 红线 |
| --- | --- | --- |
| **统一控制面** | Go `skeind` 以结构化协议驱动四家 Harness（ACP + 原生 JSON-RPC/NDJSON），归一化时间线、WorkLog、Tool Call、审批流与 Diff；仅在 OAuth/交互命令时按需开启 Ghostty `libghostty-vt` PTY 逃生舱 | 绝不抓取 ANSI 屏幕拼凑主会话状态 |
| **零遥测远程（Phase 1 一等公民）** | 本机回环 WS（256-bit Token `0600`）+ 内置 SSH 隧道转发 + Tailscale/WireGuard 自托管 `wss://`（Ed25519 自签证书 SHA-256 指纹钉扎 + 配对码/QR），支持本地与多台远端主机同屏管理 | 代码级零遥测、无分析 SDK、无云账号、无第三方 Relay |
| **原生图形渲染** | 全栈纯 Go + **MyGo Native UI（`package ui`）**：Windows 直连 Direct3D 11 + DirectWrite + DirectComposition，macOS Metal，Linux OpenGL；桌面端 `CGO_ENABLED=0`，编译 `< 1s` | **严禁 Electron 与任何 WebView（含禁止调用 MyGo 的 `Page` / `WebView` / Bun 前端链路）** |
| **前后端与记忆解耦** | `cmd/skeind` 独占编排、事件溯源与记忆持久化；`internal/client` 与 `internal/vim` 保持零 UI 依赖；`internal/gui` 为极薄视图投影层 | `go list -deps ./cmd/skeind` 静态审计严禁包含 `mygo` 或任何 UI 包 |
| **Neovim 级自定义** | 全局 `ActionRegistry` + Mode×Context 分层 Keymap/Remap/Unbind/多步管线 + `~/.skein/*.toml` 热重载 + 生命周期 Hooks + 外部工具集成；默认 `qwerty-hjkl`，内置 `colemak-neui`（以 `xinghe98/neovim_lua` 为黄金表达力基准） | 严禁把交互或默认快捷键写死在 UI 组件里；`INSERT` 默认 `Enter` 发送 / `Shift+Enter` 换行（均可覆盖） |
| **跨平台（Win / macOS / Linux）** | `cmd/skeind` 与 `cmd/skein` 全桌面 **`CGO_ENABLED=0`** 支持 Windows（Direct3D 11 + DirectWrite + ConPTY）、macOS（Metal + CoreText + Unix PTY + `Cmd` 修饰符）、Linux（OpenGL/GTK3 + 多核 CPU Fallback + Unix PTY）；平台差异严格隔离在 `*_windows.go` / `*_darwin.go` / `*_linux.go` | 严禁在业务逻辑中硬编码 Windows 路径分隔符、`im-select.exe` 或单平台系统调用；CI/验收必跑三平台 `GOOS=windows|darwin|linux` 交叉编译检查 |
| **国际化（`zh-CN` / `en-US`）** | 接入 MyGo 原生 `i18n`（`locales/en-US.json` + `locales/zh-CN.json`，ICU MessageFormat 强类型代码生成，同步本地化 MyGo 内置控件）；`config.toml` 支持 `language = "auto" \| "zh-CN" \| "en-US"` 热切换 | 后端 `skeind` 与 `pkg/protocol` 保持语言无关（输出结构化错误码与参数）；UI 禁止散落硬编码中文/英文文案，双语词条缺漏纳入单元测试校验 |
| **Antigravity 合规** | 仅调用官方 `agy acp --stdio --disable-telemetry`，复用本机 OAuth 登录态 | **严禁调用 `agy -p` / `--print`**，写入单元测试与静态审计防回归 |

---

## 2. 系统分层架构

```mermaid
flowchart TB
    subgraph ThinUI["薄前端 UI 层 (cmd/skein + internal/gui · MyGo Native UI D3D11/DirectWrite)"]
        SHELL["T3 Code 排布外壳: Sidebar / ChatHeader / MessagesTimeline / Composer / BranchToolbar / TerminalDrawer / RightPanelTabs"]
        WIDGETS["内置重组件: ui/markdown · ui/editor.DiffView(+Annotations) · plugins/terminal(Ghostty) · ui/command"]
    end

    subgraph HeadlessClient["零 UI 依赖交互与客户端层 (可独立测试 & 复用于 Phase 2 移动端)"]
        VIM["internal/vim: ActionRegistry · Mode×Context Keymap/Remap/Unbind/Pipeline · Flash · which-key · Hooks · 记忆 IME"]
        CLI["internal/client: 多主机 WS/WSS 连接池 · 证书指纹钉扎 · SSH 隧道 · after_seq 追帧 · 响应式状态投影"]
    end

    subgraph Contract["纯 Go 共享契约"]
        PROTO["pkg/protocol (JSON-RPC 2.0 / Canonical Events / Capabilities / Pairing) + protocol/fixtures/*.json"]
    end

    subgraph Transport["Phase 1 零遥测传输层"]
        LOC["本机回环 WS + 256-bit Token (~/.skein/daemon.json 0600)"]
        SSH["远端模式 A: SSH 隧道转发 (零开放端口)"]
        WSS["远端模式 B: Tailscale/WireGuard wss:// + Ed25519 指纹钉扎"]
    end

    subgraph Backend["无头后端引擎与记忆层 (cmd/skeind · 零 mygo/UI 依赖 · ~15MB 静态单文件)"]
        HUB["WS/WSS RPC Router & Cursor Event Hub"]
        ORCH["Session Orchestrator · Multi-Agent Bus · Global Approval Queue"]
        WT["Git Worktree Manager & Unified Patch Diff Provider"]
        STORE["事件溯源与会话/记忆持久化 (modernc.org/sqlite · 零 CGo · after_seq & digest)"]
        ADP["Harness Adapters: acp (OpenCode+agy) · codex (app-server) · omp (--mode rpc) · pty (ConPTY/Unix)"]
    end

    SHELL --> WIDGETS
    SHELL --> VIM
    SHELL --> CLI
    WIDGETS --> CLI
    CLI --> PROTO
    CLI --> LOC & SSH & WSS
    LOC & SSH & WSS --> HUB
    HUB --> PROTO & ORCH & WT
    ORCH --> STORE & ADP
```

---

## 3. 四大 Harness 协议接入矩阵

| Harness | 启动命令 | Go 驱动模块 | 协议 | 关键细节与约束 |
| --- | --- | --- | --- | --- |
| **OpenCode** | `opencode acp --cwd <wt>` | `internal/adapter/acp` | ACP (JSON-RPC 2.0 / stdio) | 使用 `github.com/coder/acp-go-sdk`；隔离 stderr 日志 |
| **Antigravity** | `agy acp --stdio --disable-telemetry` | `internal/adapter/acp` | ACP (JSON-RPC 2.0 / stdio) | **严禁传 `-p`/`--print`**；OAuth 交互登录走 PTY 跑 `agy acp --login` |
| **Codex CLI** | `codex app-server --listen stdio://` | `internal/adapter/codex` | JSON-RPC 2.0 (NDJSON / stdio) | 映射 `initialize`/`thread/*`/`turn/*`、Steer、Diff 与审批；Wave 1A 用 `generate-json-schema` 校准 |
| **OMP (`oh-my-pi`)** | `omp --mode rpc --cwd <wt>` | `internal/adapter/omp` | NDJSON / stdio (非 JSON-RPC) | 处理 `ready` 帧、`RpcCommand`/`RpcResponse`、`rpc_chunk` Base64 分片重组与扩展 UI 回调 |
| **PTY 逃生舱** | Shell / OAuth / 外部工具 | `internal/adapter/pty` | ConPTY / Unix PTY + WS 字节流 | 桥接 MyGo `plugins/terminal`（Ghostty `libghostty-vt` + `Options.Conn` + `ResizeByConn`） |

- **能力位图（`Capabilities`）**：`can_steer`、`can_fork`、`can_resume`、`supports_thinking`、`supports_approvals`、`supports_model_switch`、`supports_cancel`。UI 严格按能力位图渲染，不写死 Harness 名称分支。

---

## 4. 页面排布（复刻 T3 Code）与深度自定义体系

### 4.1 页面排布（对齐 `pingdotgg/t3code`）

```text
┌─ Sidebar (可折叠) ──────┬─ ChatHeader (44px 单行极简) ───────────────────────────────────────────────┐
│ sk  skein        ‹ › ◧ │ ◧ api-srv / SSH 保活与指纹钉扎  [devbox·SSH]   [+138 -7 Commit▾] [nvim] ⌨ ◨│
│ 🔍 Search…       <C-p>  ├───────────────────────────────────────────┬─ RightPanelTabs (按需右侧抽屉) ──┤
│                         │                                           │ [Diff] Files(2) Plan          ✕ │
│ ▾ skein [local]      +  │         ┌──────────────────────────────┐  │ M internal/transport/ssh.go     │
│   ● MyGo 手感冒烟   8m  │         │ @tls.go @ssh.go              │  │ @@ -22,5 +22,8 @@  [Keep|Revert]│
│   ○ ActionRegistry  2h  │         │ 给远端补齐 SSH 保活与指纹校验 │  │ - c, err := ssh.Dial(...)       │
│                         │         └──────────────────────────────┘  │ + c, err := dialWithTimeout(..) │
│ ▾ api-srv [devbox]   +  │   │ ▸ Thought · 1.4s                      │ + go keepAliveLoop(ctx, c, 15s) │
│  ▸! SSH 保活与指纹 +138 │   │ ▾ Edited ssh.go & tls.go (+138 -7)    │ ┌─ 💬 行内批注 · L24 ─────────┐ │
│   ● OAuth 死锁排查 now  │                                           │ │ 失败 3 次触发 after_seq 补帧 │ │
│                         │   已完成远端自签 Ed25519 指纹钉扎与保活：  │ └─────────── [粘贴] [回发Agent]┘ │
│ ▾ trainer [lab·WSS]  +  │   • 握手阶段核验 SHA-256，零云中转零遥测   │                                 │
│   ○ 评测导出脚本    1d  │   [▤ 2 files changed +138 -7 →]           │                                 │
│                         │                                           │                                 │
│                         │   ┌─ ⚠ 需要审批: go test -race ... [y/a/d]┤                                 │
│                         │   ┌────────────────────────────────────┐  │                                 │
│                         │   │ 悬浮圆角 ChatComposer 输入框        │  │                                 │
│                         │   │ [● omp v19] [Ask▾]  Enter发送 [↵] │  │                                 │
│                         │   └────────────────────────────────────┘  │                                 │
│ ─────────────────────── │   ⬡ devbox(SSH) · ⊞ wt-auth · ⎇ feat/wss  │                                 │
│ ◎ Remote Hosts (2) 0Tel ├───────────────────────────────────────────┘                                 │
│ ⚙ Settings · ~/.skein   │ ▸ Bottom TerminalDrawer (按需底部 Ghostty PTY 抽屉，默认收起)                │
├─ NORMAL · preset: qwerty-hjkl · ctx: chat ────────────────────────────────── 0 Telemetry · D3D11 120Hz┤
```

1. **左栏可折叠 `Sidebar`**：顶部品牌与历史前后退 + 快捷搜索 + 按 **Project（带主机胶囊）→ Threads** 分组 + 底部 `Remote Hosts` / `Settings`。
2. **顶部单行 `ChatHeader`（44px）**：左 `Project / Thread` 面包屑（支持内联重命名）+ 主机胶囊；右 `+N -N Commit▾`、外部 `$EDITOR` 入口、底部终端抽屉与右侧抽屉开关。
3. **居中限宽 `MessagesTimeline` + 悬浮圆角 `ChatComposer` + `BranchToolbar`**：紧凑 `WorkLog`、流式 `ui/markdown`、紧贴输入框上沿的 `PendingApproval` 动作条、以及输入框正下方的 `主机 / Worktree / 分支 / IME` 上下文条。
4. **底部按需 `TerminalDrawer`**：Ghostty `libghostty-vt` PTY 抽屉（默认收起）。
5. **右侧按需 `RightPanelTabs`**：`Diff`（MyGo `editor.DiffView` + 单 Hunk Keep/Revert + 行内 `Annotations` 批注）、`Files`、`Plan`。
6. **底边 22px 可配 Vim 状态条**：可在 `~/.skein/config.toml` 配为 `minimal` / `lualine` / `hidden`，亦支持按需开启顶部序号标签栏。

### 4.2 Neovim 级深度自定义能力（零硬编码）

- **全局 Action Registry**：移动/编辑/OP-PENDING、面板/抽屉/标签页控制、树过滤与重命名、双栏 Picker、Flash 跳转、Diff Hunk 审阅与行内批注回发、审批、书签、PTY 与外部工具（如浮窗 `lazygit`、`$EDITOR`）全部注册为具名 Action。
- **Mode × Context 分层 Keymap & Remap 引擎（`internal/vim`）**：
  - 9 模态 × 面板上下文（`global` / `sidebar` / `timeline` / `diff` / `composer` / `picker` / `completion` / `approval` / `pty` / `overlay`）；
  - 支持带参 Action、`remap` 重映射/计数宏（如 `n → h`、`U → 5k`、`<Esc><Esc> → pty.leave`）、多步 Action 管线、`unbind` 禁用默认键、自动派生 `which-key`、逻辑键匹配（兼容 OS/AHK Colemak 映射）。
- **热重载声明式配置家族（`~/.skein/`）**：`config.toml`（行为/布局/状态栏/`language = "auto" | "zh-CN" | "en-US"`/跨平台 `ime_mode = "remember"`）、`keymap.toml`（支持 `<Cmd-...>` 自动在 macOS 映射 Command、Win/Linux 映射 Ctrl）、`hooks.toml`（生命周期事件钩子，类 `autocmd`）、`themes/*.toml`（内置 T3 Dark / Everforest / Gruvbox / T3 Light）；通过 `mygo.WatchFiles` 热重载，错误配置友好提示并保留上一份有效配置。
- **黄金验收基准**：默认 `qwerty-hjkl`，内置纯声明式 `colemak-neui` Preset——无需改动一行 Go 源码即可完整承载 `xinghe98/neovim_lua` 的核心与插件级习惯。Phase 2 可基于同一 `ActionRegistry` + `EventBus` 平滑叠加零 CGo Lua 脚本插件层。

---

## 5. 仓库目录规划

```text
skein/
├── AGENTS.md                       # 精简开发准则与架构红线
├── PLAN.md                         # 本实施计划
├── go.mod                          # module github.com/xinghe98/skein (go 1.27.3, mygo v0.11.1)
├── mygo.json                       # MyGo Native UI 元数据与 i18n 配置（无 package.json / 无 Bun）
├── locales/
│   ├── en-US.json                  # 英文（en-US）源词条目录（ARB / ICU MessageFormat）
│   └── zh-CN.json                  # 简体中文（zh-CN）词条目录（与 en-US 键集合强校验）
├── protocol/
│   ├── schema/v1/                  # JSON-RPC 2.0、Canonical Events、Remote Pairing 规范
│   └── fixtures/                   # 黄金 JSON 回归样本
├── pkg/
│   └── protocol/                   # 前后端共享协议 DTO + 黄金样本测试（零外部依赖）
├── cmd/
│   ├── skeind/                     # 无头后端引擎（零 mygo 依赖，~15MB 静态单文件）
│   └── skein/                      # MyGo Native UI 桌面入口（含 //go:build automation 钩子）
├── internal/
│   ├── config/                     # ~/.skein/{config,keymap,hooks}.toml、themes、daemon.json (0600)、热重载校验
│   ├── store/                      # modernc.org/sqlite 事件溯源、会话与记忆持久化、after_seq & digest
│   ├── transport/                  # 本机回环 WS、自签 Ed25519 WSS + SHA-256 指纹钉扎、SSH 隧道
│   ├── worktree/                   # Git Worktree 生命周期、状态统计、Unified Patch Diff、线性合入
│   ├── daemon/                     # RPC Router、Event Hub、Session Orchestrator、Global Approval Queue
│   ├── adapter/                    # adapter.go + acp/ (OpenCode+agy) + codex/ + omp/ + pty/
│   ├── vim/                        # 零 UI 依赖：ActionRegistry、Keymap/Remap/Unbind/Pipeline、Hooks、Flash、which-key、记忆 IME、双 Preset
│   ├── client/                     # 零 UI 依赖：多主机 WS/WSS 连接池、证书校验、SSH 隧道、after_seq 追帧、状态投影与 PTY Conn
│   └── gui/                        # 薄 MyGo Native UI 视图（T3 Code 排布 + 热重载 + ui.NewTester 无头测试）
├── scripts/
│   ├── build-daemon-linux.ps1      # 交叉编译远端 Linux amd64/arm64 零依赖 skeind
│   └── check-cross-compile.ps1     # 三平台（windows/darwin/linux）CGO_ENABLED=0 编译矩阵校验
└── docs/
    ├── harness-protocols.md        # Wave 1A 实测的四家协议字段校准表
    ├── remote-setup.md             # SSH / Tailscale 零遥测远端部署与配对手册
    └── customization.md            # Action Registry、keymap.toml、hooks 与主题定制手册
```

---

## 6. 分波次多切片实施步骤（Phase 1 + Phase 2）

### Wave 0：底座初始化、契约冻结与 Windows 手感冒烟（主 Agent 串行）
- **Step 0.1 — 脚手架初始化**：初始化 `git`、`go.mod`（`github.com/xinghe98/skein`、`go 1.27.3` via `GOTOOLCHAIN=auto`、锁定 `mygo v0.11.1`）、`mygo.json`（开启 `i18n: { dir: "locales", source: "en-US" }`）以及 `locales/{en-US,zh-CN}.json` 基础词条。
- **Step 0.2 — 公共契约冻结**：冻结 `pkg/protocol`（含语言无关结构化错误码）、`protocol/schema/v1/`、`protocol/fixtures/*.json` 与 `internal/adapter/adapter.go`，跑通 `go test ./pkg/protocol`。
- **Step 0.3 — T3 Code 排布 Windows 原生冒烟窗口**：跑起最小 `cmd/skein`（Sidebar + ChatHeader + 居中流式 `ui/markdown` + 悬浮 Composer/BranchToolbar + 右侧按需 `DiffView` + 底部按需终端 + 主题 / `zh-CN`↔`en-US` 双语 / `qwerty-hjkl`↔`colemak-neui` 热切换 + `InputMethod(false)` + `Enter` 发送 / `Shift+Enter` 换行），用 `MYGO_FRAME_STATS=all` 输出帧耗，并验证 `cmd/skeind` 与 `cmd/skein` 的 `GOOS=windows|darwin|linux` 交叉编译通过。
- **验收门禁**：本机实测窗口流畅度与手感满意后再并行扇出 Wave 1。
- *不派子 Agent 理由*：涉及 Go 1.27.3 工具链自动解析、MyGo 拉取、本机 Direct3D 11 窗口实测与全局公共契约冻结，所有后续切片强依赖本波次。

### Wave 1：核心底座与自定义引擎（4 切片完全独立，并行扇出）
- **Step 1A（`sa-protocol-scout`）— 四家 Harness 协议实测与 Schema 校准**：实测 `codex app-server generate-json-schema`、`omp --mode rpc`、`opencode acp`、`agy acp --stdio --disable-telemetry`（严禁 `-p`），输出 `docs/harness-protocols.md`。
- **Step 1B（`sa-daemon-remote`）— 存储、记忆与零遥测远程传输层**：实现 `internal/config`、`internal/store`（`modernc.org/sqlite`、事件溯源、会话/记忆持久化、`after_seq`、`digest`）与 `internal/transport`（回环 WS Token `0600`、自签 Ed25519 `wss://` + 指纹钉扎与配对码/QR、SSH 隧道）；单元测试全绿。
- **Step 1C（`sa-git-worktree`）— Git Worktree 与 Patch Diff 引擎**：实现 `internal/worktree`（仓库识别、worktree 生命周期、状态统计、标准 Unified Patch 输出直连 `editor.ParsePatch` / `SetPatchFiles`、线性合入）；临时仓库单测全绿。
- **Step 1D（`sa-vim-engine`）— Neovim 级自定义引擎**：实现零 UI 依赖的 `internal/vim`（Action Registry、Hooks、9 模态 Mode×Context Keymap/Remap/Unbind/Pipeline、逻辑键匹配、`which-key`、Flash 算法、记忆 IME、TOML 校验热重载回退、`qwerty-hjkl` + `colemak-neui` 双 Preset）；`go test -race ./internal/vim` 高覆盖全绿。

### Wave 2：四家 Harness 驱动与无头守护进程（4 切片并行扇出，依赖 Wave 0 + 1A）
- **Step 2A（`sa-adapter-acp`）— 统一 ACP Adapter**：基于 `coder/acp-go-sdk` 实现 `internal/adapter/acp`（`opencode acp` + `agy acp --stdio --disable-telemetry`），内置禁 `-p`/`--print` 硬守卫单测。
- **Step 2B（`sa-adapter-codex`）— Codex Adapter**：对照 Step 1A Schema 实现 `internal/adapter/codex`（`thread/*`、`turn/*`、Steer、Diff 与审批回调）。
- **Step 2C（`sa-adapter-omp`）— OMP Adapter**：对照 Step 1A 校准表实现 `internal/adapter/omp`（`ready` 握手、`RpcCommand`/`RpcResponse`、`rpc_chunk` 重组与扩展 UI 请求）。
- **Step 2D（`sa-daemon-core-pty`）— Daemon Core、跨平台 PTY 流与多平台发布**：组装 `internal/daemon`（RPC Router、Event Hub、多会话编排、Global Approval Queue）、`internal/adapter/pty`（`pty_windows.go` ConPTY + `pty_unix.go` macOS/Linux PTY 双向流，统一适配 `terminal.Options.Conn`）、`cmd/skeind` 与 `scripts/build-daemon-linux.ps1` / `scripts/check-cross-compile.ps1`（验证 `CGO_ENABLED=0` 下 Windows / macOS / Linux 三平台静态编译且零 `mygo` 依赖）。

### Wave 3：桌面端全功能组装与真窗口验收
- **Step 3A（`sa-go-client`，可与 Wave 2 末段并行）— 多主机客户端与状态仓库**：实现零 UI 依赖的 `internal/client`（多主机并发 WS/WSS 连接池、证书指纹校验、本机 `skeind` 自动发现与拉起、SSH 隧道生命周期、`after_seq` 追帧、响应式状态投影与 PTY `Conn` 封装）；Mock Server `-race` 单测全绿。
- **Step 3B（`sa-mygo-gui`）— MyGo Native UI 完整跨平台桌面应用**：实现薄视图层 `internal/gui` 与 `cmd/skein`，完整落地 T3 Code 排布（Sidebar / ChatHeader / 居中 Timeline+WorkLog / 悬浮 Composer+PendingApproval+BranchToolbar / 底部 Ghostty TerminalDrawer / 右侧 RightPanelTabs[Diff+行内批注/Files/Plan] / 可配 Vim 状态条）、完整 `locales/{en-US,zh-CN}.json` 双语词条（含词条完备性单测与 `language` 热切换）、双栏 Picker、Flash、`which-key`、主题与 `~/.skein/*.toml` 热重载，以及 `ui.NewTester` 无头全量测试与 `//go:build automation` 入口。
- **Step 3C（`sa-qa-audit`）— 真窗口自动化、跨平台/双语校验与安全合规审计**：通过 `mygo-automation` 驱动真实 Windows 窗口截图与交互回归（分别校验 `zh-CN` 与 `en-US` 渲染）；联调本地 + 模拟远端 WSS/SSH 双主机；非侵入烟雾测试 4 家 Harness；运行 `scripts/check-cross-compile.ps1` 核验 Windows / macOS / Linux 三平台 `CGO_ENABLED=0` 全绿；静态审计确认 **`cmd/skeind` 零依赖 `mygo`**、全仓**零 WebView/Electron/遥测/`agy -p`**、UI 无硬编码未国际化文案；输出 `MYGO_FRAME_STATS` 帧耗与内存基线。

### Phase 2（后续演进，不阻塞 Phase 1）
- **移动端远程伴侣（类 Orca）**：复用 `pkg/protocol` + `internal/client`，用 `mygo build -platform android|ios`（Metal / OpenGL ES + 内置二维码扫描配对）构建触屏审批、流式 `digest` 摘要与短指令伴侣。
- **零 CGo Lua 脚本插件层**：基于 Phase 1 的 `ActionRegistry` + `EventBus` 平滑外挂纯 Go `gopher-lua`，支持像 `init.lua` 一样编写动态条件脚本。

---

## 7. 子 Agent 与模型清单

> **环境模型可用性核对说明**：计划初稿制定时主会话模型为 Gemini 4 Neon（XHigh），当前执行会话已由用户切换为 **Gemini 4 Carbon（High 推理档位）**。`invoke_subagent` 的 `Model` 参数提供 `inherit` / `pro` / `flash` / `flash_lite`：`inherit` 确定继承当前主会话模型 **Gemini 4 Carbon（High 推理档位）**；`flash` 路由至环境轻量快速档位（工具枚举未暴露底层子版本号，如实注明）。

| 子 Agent 标识 | 类型 / 角色 | 负责切片与波次 | 运行模型（含档位） | 选择依据 |
| --- | --- | --- | --- | --- |
| `main (Coordinator)` | 主 Agent / 架构统筹 | Wave 0（Step 0.1–0.3）、各波次集成与交付核验 | **Gemini 4 Carbon（High 推理档位）** | 统筹全局架构、MyGo Windows 首跑冒烟、公共契约冻结与跨切片验收 |
| `sa-protocol-scout` | 自定义 `protocol-inspector`（只读探测） | Wave 1 / Step 1A | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 精确解析 4 家真实协议 Schema 并严守禁 `agy -p` 红线 |
| `sa-daemon-remote` | 自定义 `go-engineer` | Wave 1 / Step 1B | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 涉及 TLS 指纹钉扎、256-bit 鉴权、SSH 隧道安全、事件溯源与记忆存储 |
| `sa-git-worktree` | 自定义 `go-engineer` | Wave 1 / Step 1C | `flash`（轻量快速档位；无法锁定小版本号） | 范围独立，标准 Git CLI 封装与 Unified Patch 输出 |
| `sa-vim-engine` | 自定义 `go-engineer` | Wave 1 / Step 1D | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 保障 ActionRegistry、Mode×Context Remap/Unbind/Pipeline、Hooks、Flash 与热重载达到 Neovim 级深度 |
| `sa-adapter-acp` | 自定义 `go-engineer` | Wave 2 / Step 2A | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 对齐 `coder/acp-go-sdk` 双向回调并内置禁 `-p` 硬守卫 |
| `sa-adapter-codex` | 自定义 `go-engineer` | Wave 2 / Step 2B | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 精确映射 Thread/Turn/Steer/Approval 异步双向 JSON-RPC 流 |
| `sa-adapter-omp` | 自定义 `go-engineer` | Wave 2 / Step 2C | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 处理非 JSON-RPC 帧、`rpc_chunk` Base64 重组与扩展 UI 请求 |
| `sa-daemon-core-pty` | 自定义 `go-engineer` | Wave 2 / Step 2D | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 多 goroutine 扇出背压、审批唤醒、ConPTY 流桥接与零 UI 依赖边界 |
| `sa-go-client` | 自定义 `go-engineer` | Wave 3 / Step 3A | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 多主机并发重连、证书指纹验证、追帧状态投影与二期移动端复用边界 |
| `sa-mygo-gui` | 自定义 `go-engineer` | Wave 3 / Step 3B | `inherit` → **Gemini 4 Carbon（High 推理档位）** | T3 Code 排布落地、与 ActionRegistry/配置热重载彻底解耦、`DiffView` 行内批注与 Ghostty PTY 集成 |
| `sa-qa-audit` | 自定义 `security-reviewer` | Wave 3 / Step 3C | `inherit` → **Gemini 4 Carbon（High 推理档位）** | 独立把关真窗口自动化验收、零 UI 渗入 `skeind`、零遥测/零 WebView/禁 `agy -p` 与性能基线 |
