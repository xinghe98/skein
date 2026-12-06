# `skein` 实施计划（全栈纯 Go + MyGo Native UI）

> **模块**：`github.com/xinghe98/skein`（Go `1.27.3` + 桌面端 `github.com/egoist/mygo v0.11.1` + 移动端 `apps/mobile` Compose Multiplatform KMP + 原生 SwiftUI 灵动岛）
> **核心定位**：**跨平台（Windows / macOS / Linux）原生 120fps 桌面 GUI + 统一移动端（Android + iOS KMP 与 iOS `ActivityKit` 灵动岛）+ 零遥测全场景远程控制（含 E2EE Relay 穿透）+ Neovim 级深度自定义 + 中英双语（`zh-CN` / `en-US`）**的多 Agent 编排控制面（界面与交互遵循 **T3 骨架 × Zeron 工艺 × Amp 注意力分诊**，通过四层同步体系保障桌面与移动零漂移）。

---

## 1. 硬约束（Hard Invariants）

| 约束域 | 架构决策 | 红线 |
| --- | --- | --- |
| **统一控制面** | Go `skeind` 以结构化协议驱动四家 Harness（ACP + 原生 JSON-RPC/NDJSON），归一化时间线、WorkLog、Tool Call、审批流与 Diff；仅在 OAuth/交互命令时按需开启 Ghostty `libghostty-vt` PTY 逃生舱 | 绝不抓取 ANSI 屏幕拼凑主会话状态 |
| **零遥测远程（四通道一等公民）** | 本机回环 WS（256-bit Token `0600`）+ 内置 SSH 隧道转发 + Tailscale/WireGuard 自托管 `wss://`（Ed25519 自签证书 SHA-256 指纹钉扎）+ **预留 E2EE 盲转发 Relay（`TransportRelay` / `cmd/skein-relay`，双端出站穿透 NAT/蜂窝网，可自托管或填自定义 Relay URL）**；单张配对码/QR 可同时携带直连 `wss://` 与 Relay 回退参数 | 代码级零遥测、无分析 SDK、无云账号锁定；Relay 仅盲转发端到端加密（X25519 + ChaCha20-Poly1305）密文，中继严禁解密或落盘明文 |
| **原生图形渲染** | 桌面端全栈纯 Go + **MyGo Native UI（`package ui`）**（Windows D3D11 + DirectWrite，macOS Metal，Linux OpenGL，`CGO_ENABLED=0`）；移动端采用 **Compose Multiplatform（KMP Android + iOS `:shared`）** + 原生 SwiftUI（iOS `ActivityKit` 灵动岛 Widget Extension） | **严禁 Electron 与任何 WebView（含禁止调用 MyGo 的 `Page` / `WebView` / `WKWebView` / Bun 前端链路）** |
| **多端与前后端物理隔离** | `apps/desktop` 为全仓唯一依赖 `mygo` 的目录（`apps/desktop/internal/gui` 编译器级隔离）；`cmd/skeind`、`cmd/skein-relay`、`internal/*`、`pkg/protocol`、`pkg/mobile` 全部保持零 UI 依赖；`internal/vim` 与 `internal/plugin` 为**桌面端专属零 UI 依赖模态与插件核心**，移动端永久禁用且物理隔离 Vim 模式，仅复用 `internal/client` 与 `pkg/protocol` | `go list -deps ./cmd/skeind ./cmd/skein-relay ./pkg/... ./internal/...` 严禁包含 `mygo`；`go list -deps ./pkg/mobile/...` 及 `apps/mobile` 严禁包含 `internal/vim` 或 `internal/plugin` |
| **Neovim 级自定义（桌面端专属）** | 全局 `ActionRegistry` + Mode×Context 分层 Keymap/Remap/Unbind/多步管线 + `~/.skein/*.toml` 热重载 + 零 CGo Lua 插件层（`internal/plugin`）+ 生命周期 Hooks + 外部工具集成；默认 `qwerty-hjkl`，内置 `colemak-neui`（以 `xinghe98/neovim_lua` 为黄金表达力基准） | 严禁把桌面交互或默认快捷键写死在 UI 组件里；`INSERT` 默认 `Enter` 发送 / `Shift+Enter` 换行（均可覆盖）；移动端纯原生触屏与灵动岛交互、不承载任何 Vim 模态 |
| **跨平台（Win / macOS / Linux + Android / iOS）** | `cmd/skeind`、`cmd/skein-relay` 与 `apps/desktop` 全桌面 **`CGO_ENABLED=0`** 支持 Windows / macOS / Linux；`pkg/mobile` 严格遵循 `gomobile bind` 类型约束，导出 AAR / XCFramework 供统一 `apps/mobile`（KMP Android + iOS + SwiftUI 灵动岛）调用 | 严禁在业务逻辑中硬编码 Windows 路径分隔符、`im-select.exe` 或单平台系统调用；CI/验收必跑三平台 `GOOS=windows|darwin|linux` 交叉编译检查与 `scripts/check-parity.ps1` |
| **国际化（`zh-CN` / `en-US`）** | 桌面端接入 MyGo 原生 `i18n`（`apps/desktop/locales/{en-US,zh-CN}.json`）；移动端统一由 `locales/mobile/{en-US,zh-CN}.json` 经 `cmd/skein-gen` 生成 KMP `SkeinStringsGen.kt`；`config.toml` 支持 `language = "auto" \| "zh-CN" \| "en-US"` 热切换 | 后端 `skeind`、`skein-relay`、`pkg/protocol` 与 `pkg/mobile` 保持语言无关（输出结构化错误码与参数）；UI 禁止散落硬编码文案与遥测营销词 |
| **Antigravity 合规** | 仅调用官方 `agy acp --stdio --disable-telemetry`，复用本机 OAuth 登录态 | **严禁调用 `agy -p` / `--print`**，写入单元测试与静态审计防回归 |
| **全端四层同步对等** | 除物理隔离的桌面专属 Vim/Lua 插件与硬件键盘/`$EDITOR` 外，所有功能、协议扩展、6 套内置主题、设计 Token 与 UI/UX 改进均通过四层体系（Layer 1 `internal/client/presenter.go` + Layer 2 `cmd/skein-gen` + Layer 3 `spec/parity-manifest.json` / `scripts/check-parity.ps1` + Layer 4 `AGENTS.md` / `docs/cross-platform-workflow.md`）在 `apps/desktop` 与 `apps/mobile` 同步落盘 | 严禁“只做一端、另一端留缺口”；共享纯规则统一沉入 `pkg/protocol` 与 `internal/client/presenter.go`，主题与词条只改单一真源 |

---

## 2. 系统分层架构

```mermaid
flowchart TB
    subgraph Clients["二元原生视图层 (apps/)"]
        DESK["apps/desktop: MyGo Native UI (D3D11/Metal/GL · Attention Triage / Inset Cards / Diff-First / Ghostty PTY)"]
        MOBAPP["apps/mobile: Compose Multiplatform KMP (:shared Android+iOS + :androidApp + iosApp SwiftUI Dynamic Island)"]
    end

    subgraph DesktopModal["桌面端专属零 UI 依赖模态与插件核心 (移动端永久禁用且物理隔离)"]
        VIM["internal/vim: ActionRegistry · Mode×Context Keymap/Remap/Unbind/Pipeline · Flash · Hooks · 记忆 IME"]
        PLG["internal/plugin: 零 CGo gopher-lua 沙箱插件层 · skein.* API · 热重载原子回滚"]
    end

    subgraph HeadlessCore["跨端共享客户端与 gomobile 桥接核心 (零 UI / 零 Vim 依赖)"]
        MOB["pkg/mobile: gomobile 兼容桥接门面 (AAR / XCFramework · 严禁依赖 internal/vim 与 internal/plugin)"]
        CLI["internal/client: 多主机连接池 · 指纹钉扎 · SSH 隧道 · Relay E2EE · after_seq 追帧 · 状态投影"]
    end

    subgraph Contract["跨语言共享契约"]
        PROTO["pkg/protocol + protocol/{schema/v1,fixtures}/*.json (JSON-RPC 2.0 / Events / Risk Boundaries / Handoff / E2EE Relay)"]
    end

    subgraph Transport["零遥测四通道传输层 (internal/transport + internal/relay)"]
        LOC["模式 1: 本机回环 WS + 256-bit Token (~/.skein/daemon.json 0600)"]
        SSH["模式 2: SSH 隧道转发 (零开放端口)"]
        WSS["模式 3: Tailscale/WireGuard 直连 wss:// + Ed25519 指纹钉扎"]
        REL["模式 4 (预留): 零遥测 E2EE 盲转发 Relay (cmd/skein-relay · 双端出站穿透 NAT/蜂窝网)"]
    end

    subgraph Backend["无头后端引擎与记忆层 (cmd/skeind · 零 mygo/UI 依赖)"]
        HUB["WS/WSS/Relay RPC Router & Cursor Event Hub"]
        ORCH["Session Orchestrator (FIFO Turn Queue / Handoff / Editable Plan / Risk-Boundary Approval Queue)"]
        WT["Git Worktree Manager & Unified Patch Diff Provider"]
        STORE["事件溯源与会话/记忆持久化 (modernc.org/sqlite · 零 CGo · after_seq & digest)"]
        ADP["Harness Adapters: acp (OpenCode+agy) · codex (app-server) · omp (--mode rpc) · pty (ConPTY/Unix)"]
    end

    DESK --> VIM & PLG & CLI
    PLG --> VIM
    MOBAPP --> MOB
    MOB --> CLI & PROTO
    CLI --> PROTO
    CLI --> LOC & SSH & WSS & REL
    LOC & SSH & WSS & REL --> HUB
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

## 4. 页面排布（T3 骨架 × Zeron 工艺 × Amp 注意力分诊）与深度自定义体系

### 4.1 桌面设计演进：T3 骨架 × Zeron 工艺 × Amp 注意力分诊

桌面端在保留 T3 Code 高密度工作台骨架的基础上，吸收 Zeron 的原生卡片工艺与光学工程纪律，以及 Amp 的注意力分诊与交接心智模型，形成面向多 Agent 并行编排的长期演进设计：

```text
╭─ Sidebar Card (可折叠) ────╮ ╭─ Main Workspace Card (Zeron v3 同心圆角内嵌卡片外壳) ───────────────────────────────────╮
│ sk  skein      + Ctrl+P ◧ │ │ ◧ api-srv / SSH 保活与指纹钉扎 [devbox·SSH] [⎇ feat/wss·源] [+138 -7 Commit▾] [Handoff] ◨│
│ [Attention | Projects] <S>│ ├──────────────────────────────────────────┬─ RightPanelTabs (按需右侧审阅卡片) ───────────┤
│ 🔍 Search…                │ ││                                         │ [Diff] Files(2) Plan               [Smart|A–Z] ✕│
│                           │ ││        ┌─────────────────────────────┐  │ ▸ Core Changes (1)   ▸ Config & Docs (1)     │
│ ▾ Needs You (1)       ]a  │ ││        │ @tls.go @ssh.go             │  │ M internal/transport/ssh.go        +138 -7   │
│  ▸! SSH 保活与指纹    +138│ ││        │ 给远端补齐 SSH 保活与指纹校验 │  │ @@ -22,5 +22,8 @@            [Keep | Revert] │
│     Approval: curl https… │ ││        └─────────────────────────────┘  │ - c, err := ssh.Dial(...)                    │
│                           │ ││ ▸ Thought · 1.4s   ▸ 3 tool calls [zT]  │ + c, err := dialWithTimeout(...)             │
│ ▾ Working (1)             │ ││ ▸ [Agent] Subagent · 2 files inspected  │ + go keepAliveLoop(ctx, c, 15s)              │
│   ● OAuth 死锁排查    now │ ││ 已完成远端自签 Ed25519 指纹钉扎与保活：  │ ┌─ 💬 行内批注 · L24 ───────────────────────┐ │
│     Running · feat/oauth  │ ││ • 握手阶段核验 SHA-256，断线自动追帧     │ │ 失败 3 次触发 after_seq 补帧               │ │
│                           │ ││ [▤ 2 files changed +138 -7 →]           │ └──────────────── [Send to Agent] [Dismiss] ┘ │
│ ▾ Ready (2)               │ ││  ╭─ Plan · 2/3 (阶梯收窄托盘 -48px) ─╮  │ [Send All Notes (2)]   PlanTab: [Edit <S>pe] │
│   ○ MyGo 手感冒烟      8m │ ││  ╭─ Queued (1) [Steer now|✕] (-24px) ╮  │                                              │
│     skein · main          │ ││  ╭─ ⚠ [Network Access] curl… [y/a/d] ╮  │                                              │
│   ○ ActionRegistry     2h │ ││ ┌─────────────────────────────────────┐ │                                              │
│     skein · main          │ ││ │ 悬浮圆角 ChatComposer (显式四动词)   │ │                                              │
│                           │ ││ │ [● omp] [Auto-Edit▾] [Queue][Steer] │ │                                              │
│                           │ ││ │ Enter发送 · ⌘↵转向 · ⌘⇧↵排队 [Stop] │ │                                              │
│                           │ ││ └─────────────────────────────────────┘ │                                              │
│ ───────────────────────── │ │   ⬡ devbox(SSH) · ⊞ wt-auth · ⎇ feat/wss │                                              │
│ ⚙ Settings          Ctrl+,│ ├──────────────────────────────────────────┴──────────────────────────────────────────────┤
╰───────────────────────────╯ │ ▸ Bottom TerminalDrawer (按需底部 Ghostty PTY 抽屉，默认收起)                             │
╰─────────────────────────────┴─────────────────────────────────────────────────────────────────────────────────────────╯
├─ NORMAL · ctx: timeline ────────────────────────────────────────────────────────────────────────── devbox · live ─────┤
```

#### 核心设计支柱

1. **注意力优先侧栏与会话来源上下文（Amp Attention Triage & Source Context）**：
   - **双视图侧栏**：默认 `Attention` 视图（`layout.sidebar_view = "attention"`）将所有会话按阻塞优先级分为 **`Needs You`**（含上下文阻断副标题：`Approval: ...` / `Error: ...`，`NORMAL` 下按 `]a` 一键跳往下一待办）、**`Working`**（`Running · <branch>`）与 **`Ready`**（`<project> · <branch>`）；按 `<Space>sv`（或 `sidebar.view_attention` / `sidebar.view_projects`）可随时在 `Attention` 与 **`By Project`** 分组视图间切换。
   - **不可变来源上下文（`SessionSourceContext`）**：会话创建时快照 `repo_root`、`worktree_path`、`branch`、`head_sha` 与 `captured_at`，与磁盘当前 live checkout 解耦，外部切分支不会静默改写历史会话的分支归属。
   - **单一低噪设置入口**：侧栏底部仅保留 `⚙ Settings`（`<Cmd-,>`），将外观、快捷键、项目、远端主机与扫码配对统一收口至 6 页式就地设置视图，主工作区彻底移除杂乱的顶栏设置控件与营销角标。

2. **Zeron 级视觉与工程纪律（Zeron Craft & Static Quality Gates）**：
   - **6 套内置主题（全量 WCAG 2.1 AA 校验）**：`T3 Dark`、`Everforest`、`Gruvbox`、`T3 Light`、`Zeron Dark`、`Zeron Light`（顺序与 `BuiltinThemes()` 一致）；`wcag_test.go` 自动化校验所有内置及自定义 `themes/*.toml` 主题的文本、弱化文本、状态徽章与弹窗对比度 `>= 4.5:1`，以及配对二维码 `>= 15:1` 对比度与 4 模块静区。
   - **同心圆角与内嵌卡片外壳（`tokens.go`）**：以 `NestedRadius(outer, inset) = max(0, outer - inset)`（胶囊保持 `RadiusPill`）和 `EvenInset` 约束嵌套层级；Zeron v3 圆角内嵌卡片外壳（`layout.inset_cards = true`）将侧栏、主工作区与审阅抽屉呈现为呼吸感清晰的内嵌卡片。
   - **光学 Alpha 文本层级与明暗辐照度补偿**：`DeriveOpticalTextMuted` 从主墨水色按光学 Alpha（暗色 `0.66` / 亮色 `0.68`）合成弱化文本，并确定性上调不透明度以保证 WCAG AA `>= 4.5:1`；针对暗底亮线视觉膨胀效应，矢量线宽按明暗自动补偿（`GlyphStrokeDark = 1.17` vs `GlyphStrokeLight = 1.45`；活跃边框 `1.5` vs `2.0` DIP）。
   - **阶梯收窄 Composer 托盘（Telescoping Trays）**：锚定于悬浮 Composer 上方的 Plan 进度、FIFO 排队消息与风险审批托盘通过 `ControlTrayWidth(composerMaxW, step)` 按每层 `-24px`（下限 `240px`）逐级收窄叠放，视觉层次分明且不遮挡主时间线。
   - **AST 设计 Token 静态 Lint（`design_lint_test.go`）**：基于 `go/parser` + `go/ast` 扫描 `apps/desktop/internal/gui` 非测试 Go 源码，禁止在 `themes.go` / `tokens.go` / `qr.go` 之外出现裸 `ui.Hex` / `ui.RGB` / `ui.RGBA` / `ui.Oklch` 调用（除非行尾显式标注 `// design-lint:allow`）。
   - **克制的纯 Go 合成通知提示音（`sound.go`）**：零外部音频资源与零 CGo，实时合成平滑余弦包络 22050Hz 16-bit 单声道 PCM WAV，覆盖任务完成（`done`）、需输入/审批（`needs_input`）与错误/阻断（`attention`）三组轻柔音型，通过 `[notifications]` 四项开关（`sound_enabled` / `sound_on_done` / `sound_on_input` / `sound_on_attention`）细粒度控制；无头测试模式零 OS 音频调用并记录最近 64 条回放。
   - **Tier-0 CJK IME 与选区回归门禁**：Windows/macOS/Linux 下中文输入法组合态（`InputMethod`、`<C-Space>` 按会话记忆、`@`/`/` ASCII Guard）与 CJK 文本选区、换行编辑列为桌面端最高优先级（Tier-0）阻断门禁。

3. **社区共识交互闭环（Diff-First · Shift-Left Plan · 4-Verb Composer · Handoff · Risk Boundaries）**：
   - **Diff 优先审阅与智能排序**：右侧 `RightPanelTabs`（`Diff` / `Files(N)` / `Plan`）支持 `Smart` 与 `A–Z` 两种文件排序（`layout.diff_order`，快捷键 `go` / `<Space>do`）；`Smart` 模式按 **`Core Changes`**（核心源码按改动行数降序）→ **`Config & Docs`**（配置/文档/脚本）→ **`Tests & Generated`**（测试/锁文件/快照/生成物弱化置底）组织；支持单 Hunk `Keep` / `Revert` 与多条行内批注暂存后一键批量回发（`turn.submit_annotations`）。
   - **左移可编辑 Plan 标签页（Shift-Left Plan）**：右侧 `Plan` 标签页支持 `<Space>pe` 切换编辑态，在执行前/执行中直接增删改步骤并通过 `plan.update` 持久化或通知 Agent 按修订计划执行。
   - **显式四动词 Composer**：在 `INSERT` 与运行态彻底消除单键歧义——**`Send/Interrupt`**（`<Enter>` → `turn.start`）、**`Queue`**（`<Cmd-S-Enter>` / `<A-Enter>` → `turn.queue` FIFO 队列，支持托盘内 `Steer now` 提升或 `Remove` 出队）、**`Steer`**（`<Cmd-Enter>` → `turn.steer`，严格按 `Capabilities.CanSteer` 控制）与 **`Stop`**（`<Space>tx` → `turn.cancel`）。
   - **目标导向可编辑 Handoff**：`<Space>sh` 打开 Handoff 模态框，用户输入下一会话目标并自由编辑自动生成的交接 Prompt，经 `session.handoff` 派生干净子会话，避免长上下文漂移与污染。
   - **风险边界审批升级（Risk-Boundary Escalation）**：`pkg/protocol/boundary.go` 将每次审批自动归类为 6 类边界：`workspace_write`、`outside_workspace`、`network`、`secrets`、`destructive_git` 与 `command`。在默认 `[approval] mode = "boundary"` 下，工作区内写文件（`workspace_write`）可在 `auto_approve_workspace_writes = true`（或 `auto_edit` / `full_auto` 会话）中自动放行；越出工作区路径、外网访问、敏感凭证（`.env`/`.ssh`/Token 等）、破坏性 Git/RM 与通用命令始终升级拦截并展示风险边界徽章。
   - **折叠工具/子代理芯片与左侧轮次导览条**：时间线将连续工具调用折叠为紧凑工作摘要芯片（`zT` 展开/收起工具组，`za` 折叠/展开思考过程），子代理执行标注 `Agent` 徽章；左侧边沿提供轮次迷你导览条（Turn Minimap Rail）辅助快速定位长会话轮次。

4. **显式范围延后（Out of Scope for Current Iteration）**：
   - **Multi-Repo Tasks（跨仓库联合任务）**：按当前产品决策**明确延后**，不纳入本轮实现；每个会话仍严格绑定单一 Project 与独立 Git Worktree，确保 Diff 审阅、线性合入与风险边界判定的语义清晰可控。

### 4.2 Neovim 级深度自定义能力（零硬编码）

- **全局 Action Registry**：移动/编辑/OP-PENDING、注意力分诊跳转（`nav.next_needs_you`）、侧栏视图切换、显式四动词 Composer 控制（`composer.queue` / `composer.steer` / `turn.stop`）、面板/抽屉/内嵌卡片/提示音开关、双栏 Picker、Flash 跳转、Diff 智能排序与 Hunk 审阅/批量批注回发、可编辑 Plan、目标导向 Handoff、审批、PTY 与外部 `$EDITOR` 全部注册为具名 Action。
- **Mode × Context 分层 Keymap & Remap 引擎（`internal/vim`）**：
  - 9 模态 × 11 面板上下文（`global` / `chat` / `sidebar` / `timeline` / `diff` / `composer` / `picker` / `completion` / `approval` / `pty` / `overlay`）；
  - 支持带参 Action、`noremap` 默认防循环重映射 / 显式递归 `remap`、数字计数、多步 Action 管线、`unbind` 禁用默认键、自动派生 `which-key`、逻辑/物理键匹配（兼容 OS/AHK Colemak 映射）。
- **热重载声明式配置家族 + 零 CGo Lua 插件层（`~/.skein/`）**：
  - `config.toml`（语言/主题/预设/跨平台 `ime_mode`/`$EDITOR`/`[layout]` 含 `inset_cards`·`sidebar_view`·`diff_order`/`[notifications]` 提示音开关/`[approval]` 风险边界策略/`[daemon]`/`[harnesses]`）；
  - `keymap.toml`（支持 `<Cmd-...>` 自动在 macOS 映射 Command、Win/Linux 映射 Ctrl）、`hooks.toml`（6 类生命周期事件钩子）、`themes/*.toml`（内置 `T3 Dark` / `Everforest` / `Gruvbox` / `T3 Light` / `Zeron Dark` / `Zeron Light` + 自定义主题）；
  - `init.lua` + `plugins/*.lua`（`internal/plugin` 纯 Go 零 CGo `gopher-lua` 沙箱，支持 `skein.keymap.*` / `skein.action.*` / `skein.on` / `skein.kv`，原子重载与失败回滚）；
  - 全家族通过 `mygo.WatchFiles` 热重载，错误配置在非模态诊断横幅提示源码行列并提供 `[Open in $EDITOR +<line>]`，同时原子保留上一份有效快照。
- **黄金验收基准**：默认 `qwerty-hjkl`，内置纯声明式 `colemak-neui` Preset——无需改动一行 Go 源码即可完整承载 `xinghe98/neovim_lua` 的核心与插件级习惯。完整契约见 [docs/customization.md](docs/customization.md)。

---

## 5. 仓库目录规划（Polyglot Monorepo：Go + Kotlin + Swift）

```text
skein/
├── AGENTS.md                       # 开发准则、物理隔离边界与架构红线
├── PLAN.md                         # 本实施计划
├── go.mod                          # module github.com/xinghe98/skein (go 1.27.3, mygo v0.11.1)
├── protocol/                       # 跨语言唯一协议源（Go / Kotlin / Swift 共享校验）
│   ├── schema/v1/                  # JSON-RPC 2.0、Canonical Events、Pairing、E2EE Relay 规范
│   └── fixtures/                   # 黄金 JSON 回归样本（含 Relay 密文信封）
├── pkg/
│   ├── protocol/                   # 前后端共享协议 DTO + 黄金样本测试（零外部依赖）
│   └── mobile/                     # gomobile 兼容桥接门面（零 mygo/vim/plugin 依赖，导出 Android AAR / iOS XCFramework）
├── cmd/
│   ├── skeind/                     # 无头后端引擎（零 mygo 依赖，静态单文件）
│   └── skein-relay/                # 自托管零遥测 E2EE 盲转发中继服务（零 mygo 依赖，穿透双端 NAT）
├── internal/
│   ├── config/                     # ~/.skein/{config,keymap,hooks}.toml、themes、daemon.json (0600)、热重载校验
│   ├── store/                      # modernc.org/sqlite 事件溯源、会话与记忆持久化、after_seq & digest
│   ├── transport/                  # 四通道传输抽象：local WS、SSH 隧道、直连 WSS（指纹钉扎）、E2EE Relay
│   ├── relay/                      # 零遥测 E2EE 盲转发路由表、双端出站配对与密文流桥接核心
│   ├── worktree/                   # Git Worktree 生命周期、状态统计、Unified Patch Diff、线性合入
│   ├── daemon/                     # RPC Router、Event Hub、Session Orchestrator、Global Approval Queue
│   ├── adapter/                    # adapter.go + acp/ (OpenCode+agy) + codex/ + omp/ + pty/
│   ├── vim/                        # 桌面端专属零 UI 依赖模态核心（移动端物理隔离禁用）：ActionRegistry、Keymap/Remap/Unbind/Pipeline、Hooks、Flash、which-key、记忆 IME
│   ├── plugin/                     # 桌面端专属零 UI 依赖 Lua 插件层（移动端物理隔离禁用）：gopher-lua 沙箱、skein.* API、热重载回滚
│   └── client/                     # 跨端零 UI/零 Vim 依赖：多主机连接池（含 Relay 回退）、证书校验、SSH 隧道、after_seq 追帧、状态投影
├── apps/
│   ├── desktop/                    # 桌面端（全仓唯一允许依赖 github.com/egoist/mygo 的目录）
│   │   ├── mygo.json               # MyGo Native UI 元数据与 i18n 配置（无 package.json / 无 Bun）
│   │   ├── main.go                 # 桌面端入口（支持 go run ./apps/desktop 与 mygo dev apps/desktop）
│   │   ├── automation.go           # //go:build automation 真窗口自动化钩子
│   │   ├── locales/                # 桌面端双语词条目录（en-US.json / zh-CN.json / catalog_gen.go）
│   │   └── internal/gui/           # 薄 MyGo Native UI 视图（tokens/6 主题/AST lint/WCAG AA/Smart Diff/合成提示音/内嵌卡片）
│   ├── android/                    # 原生 Android 客户端目录（Phase 2：Kotlin + Jetpack Compose + gomobile AAR）
│   └── ios/                        # 原生 iOS 客户端目录（Phase 2：Swift + SwiftUI + gomobile XCFramework）
├── scripts/
│   ├── build-daemon-linux.ps1      # 交叉编译远端 Linux amd64/arm64 零依赖 skeind 与 skein-relay
│   └── check-cross-compile.ps1     # 静态审计（非 desktop 零 mygo 依赖 + 移动端零 vim/plugin 物理隔离）+ 三平台 CGO_ENABLED=0 编译矩阵校验
└── docs/
    ├── harness-protocols.md        # Wave 1A 实测的四家协议字段校准表
    ├── remote-setup.md             # SSH / Tailscale WSS / 自托管 E2EE Relay 远端部署与配对手册
    └── customization.md            # Action Registry、keymap.toml、hooks 与主题定制手册
```

---

## 6. 分波次多切片实施步骤（Phase 1 + Phase 2）

### Wave 0：底座初始化、多端目录分区、契约冻结与 Windows 手感冒烟（主 Agent 串行）
- **Step 0.1 — 多端脚手架初始化**：初始化 `git`、根 `go.mod`、桌面端专属目录 `apps/desktop/{mygo.json,locales}`、移动端预留目录 `apps/{android,ios}` 与 `gomobile` 桥接包 `pkg/mobile`。
- **Step 0.2 — 公共契约与 Relay 预留冻结**：冻结 `pkg/protocol`（含语言无关结构化错误码、`TransportRelay`、双模配对与 E2EE Relay 信封）、`protocol/schema/v1/`、`protocol/fixtures/*.json`、`internal/transport` 四模式拨号接口、`internal/relay` + `cmd/skein-relay` 盲转发骨架与 `internal/adapter/adapter.go`，跑通全部契约单测。
- **Step 0.3 — T3 Code 排布 Windows 原生冒烟窗口**：跑起 `apps/desktop`（Sidebar + ChatHeader + 居中流式 `ui/markdown` + 悬浮 Composer/BranchToolbar + 右侧按需 `DiffView` + 底部按需终端 + 主题 / `zh-CN`↔`en-US` 双语 / `qwerty-hjkl`↔`colemak-neui` 热切换 + `InputMethod(false)` + `Enter` 发送 / `Shift+Enter` 换行），用 `MYGO_FRAME_STATS=all` 输出帧耗，并验证 `cmd/skeind`、`cmd/skein-relay` 与 `apps/desktop` 的 `GOOS=windows|darwin|linux` 交叉编译及非桌面包零 `mygo` 依赖审计通过。
- **验收门禁**：本机实测窗口流畅度与手感满意后再并行扇出 Wave 1。
- *不派子 Agent 理由*：涉及 Go 1.27.3 工具链自动解析、MyGo 拉取、多端目录物理边界确立、本机 Direct3D 11 窗口实测与全局公共契约冻结，所有后续切片强依赖本波次。

### Wave 1：核心底座与自定义引擎（4 切片完全独立，并行扇出）
- **Step 1A（`sa-protocol-scout`）— 四家 Harness 协议实测与 Schema 校准**：实测 `codex app-server generate-json-schema`、`omp --mode rpc`、`opencode acp`、`agy acp --stdio --disable-telemetry`（严禁 `-p`），输出 `docs/harness-protocols.md`。
- **Step 1B（`sa-daemon-remote`）— 存储、记忆与零遥测远程传输层（含 Relay 通道）**：实现 `internal/config`、`internal/store`（`modernc.org/sqlite`、事件溯源、会话/记忆持久化、`after_seq`、`digest`）、`internal/transport`（回环 WS Token `0600`、自签 Ed25519 `wss://` + 指纹钉扎、SSH 隧道、E2EE Relay 拨号与出站注册接口）及 `internal/relay` 盲转发路由；单元测试全绿。
- **Step 1C（`sa-git-worktree`）— Git Worktree 与 Patch Diff 引擎**：实现 `internal/worktree`（仓库识别、worktree 生命周期、状态统计、标准 Unified Patch 输出直连 `editor.ParsePatch` / `SetPatchFiles`、线性合入）；临时仓库单测全绿。
- **Step 1D（`sa-vim-engine`）— Neovim 级自定义引擎**：实现零 UI 依赖的 `internal/vim`（Action Registry、Hooks、9 模态 Mode×Context Keymap/Remap/Unbind/Pipeline、逻辑键匹配、`which-key`、Flash 算法、记忆 IME、TOML 校验热重载回退、`qwerty-hjkl` + `colemak-neui` 双 Preset）；`go test -race ./internal/vim` 高覆盖全绿。

### Wave 2：四家 Harness 驱动与无头守护进程（4 切片并行扇出，依赖 Wave 0 + 1A）
- **Step 2A（`sa-adapter-acp`）— 统一 ACP Adapter**：基于 `coder/acp-go-sdk` 实现 `internal/adapter/acp`（`opencode acp` + `agy acp --stdio --disable-telemetry`），内置禁 `-p`/`--print` 硬守卫单测。
- **Step 2B（`sa-adapter-codex`）— Codex Adapter**：对照 Step 1A Schema 实现 `internal/adapter/codex`（`thread/*`、`turn/*`、Steer、Diff 与审批回调）。
- **Step 2C（`sa-adapter-omp`）— OMP Adapter**：对照 Step 1A 校准表实现 `internal/adapter/omp`（`ready` 握手、`RpcCommand`/`RpcResponse`、`rpc_chunk` 重组与扩展 UI 请求）。
- **Step 2D（`sa-daemon-core-pty`）— Daemon Core、跨平台 PTY 流与多平台发布**：组装 `internal/daemon`（RPC Router、Event Hub、多会话编排、Global Approval Queue）、`internal/adapter/pty`（`pty_windows.go` ConPTY + `pty_unix.go` macOS/Linux PTY 双向流，统一适配 `terminal.Options.Conn`）、`cmd/skeind`、`cmd/skein-relay` 与 `scripts/build-daemon-linux.ps1` / `scripts/check-cross-compile.ps1`（验证 `CGO_ENABLED=0` 下三平台静态编译且零 `mygo` 依赖）。

### Wave 3：桌面端全功能组装与真窗口验收
- **Step 3A（`sa-go-client`，可与 Wave 2 末段并行）— 多主机客户端、Relay 回退与移动端桥接门面**：实现零 UI 依赖的 `internal/client`（多主机并发 WS/WSS/SSH/Relay 连接池、直连优先失败回退 E2EE Relay、证书指纹校验、本机 `skeind` 自动发现与拉起、`after_seq` 追帧、响应式状态投影与 PTY `Conn` 封装），并接通 `pkg/mobile` `gomobile` 桥接接口；Mock Server 单测全绿。
- **Step 3B（`sa-mygo-gui`）— MyGo Native UI 完整跨平台桌面应用**：在 `apps/desktop` 完整落地 T3 Code 排布（Sidebar / ChatHeader / 居中 Timeline+WorkLog / 悬浮 Composer+PendingApproval+BranchToolbar / 底部 Ghostty TerminalDrawer / 右侧 RightPanelTabs[Diff+行内批注/Files/Plan] / 可配 Vim 状态条）、完整双语词条、双栏 Picker、Flash、`which-key`、主题与 `~/.skein/*.toml` 热重载，以及 `ui.NewTester` 无头全量测试与 `//go:build automation` 入口。
- **Step 3C（`sa-qa-audit`）— 真窗口自动化、跨平台/双语校验与安全合规审计**：通过 `mygo-automation` 驱动真实 Windows 窗口截图与交互回归（分别校验 `zh-CN` 与 `en-US` 渲染）；联调本地 + 模拟远端 WSS/SSH/Relay 多主机；非侵入烟雾测试 4 家 Harness；运行 `scripts/check-cross-compile.ps1` 核验三平台 `CGO_ENABLED=0` 全绿；静态审计确认**非 `apps/desktop` 包零依赖 `mygo`**、全仓**零 WebView/Electron/遥测/`agy -p`**、UI 无硬编码未国际化文案；输出 `MYGO_FRAME_STATS` 帧耗与内存基线。

### Phase 2（后续演进，不阻塞 Phase 1）
- **统一 KMP 移动端控制面与 iOS 原生灵动岛（`apps/mobile`）**：移动端收敛为单一 **Compose Multiplatform（KMP）** 工程（`:shared` 共享 Android + iOS UI/状态 + `:androidApp` 薄壳 + `iosApp` 薄原生 Swift 宿主与 SwiftUI `ActivityKit` 灵动岛 Widget Extension），永久禁用且物理隔离 Vim 模式与 Lua 插件层；通过 `gomobile bind` 将 `pkg/mobile`（复用 `pkg/protocol` + `internal/client` + `presenter.go` + E2EE Relay + `after_seq` 追帧）编译为 Android `.aar` 与 iOS `.xcframework`，实现与桌面端功能与设计纪律 100% 对等（含 Attention/Projects 分诊、Draft 建会话、多轮混合 Harness 时间线、Peer 协作、阶梯托盘、四动词 Composer 与 3 个零跳动 BottomSheet、Diff Hunk Keep/Revert 与行内批注、Smart Files、可编辑 Plan、Commit/Merge、7 类风险边界全局审批、配对扫码/邀请生成与设备吊销、6 套 WCAG AA 主题、合成提示音、非 Vim Quick Picker、四通道 Remote PTY 逃生舱与 iOS 灵动岛实况状态），并由 `cmd/skein-gen`、`spec/parity-manifest.json` 与 `scripts/check-parity.ps1` 自动化守护跨端同步。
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
