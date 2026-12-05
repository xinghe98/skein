# skein 开发准则

无论你是哪个模型或 Agent，都请把 `skein` 当作**自己终身维护的项目**来对待：追求清晰、克制、可长期演进的设计，不写凑合的一次性补丁，不留隐蔽技术债。

## 工程与架构原则

- **高内聚、低耦合**：每个包与组件只承担单一清晰职责，通过小而稳定的接口协作；拒绝跨层直连、巨型 God 结构体和隐式全局状态。
- **前后端、多端与记忆处理严格分离**：
  - **多端视图层（`apps/`）**：
    - **桌面端**（`apps/desktop`：MyGo Native UI）为全仓**唯一允许引入 `github.com/egoist/mygo` 的目录**，其内部视图置于 `apps/desktop/internal/gui` 以由编译器物理封锁外部反向依赖；
    - **移动端**（`apps/android` 原生 Kotlin/Jetpack Compose、`apps/ios` 原生 Swift/SwiftUI）只做薄原生渲染与手势转发，通过 `pkg/mobile`（`gomobile` 导出桥接层）复用 Go 客户端核心；
    - 所有客户端 UI 层均不承载 Agent 编排、工作区操作、持久化/记忆处理或业务决策。
  - **后端引擎、中继与记忆层**（`cmd/skeind`、`cmd/skein-relay` 及 `internal/{daemon,adapter,store,transport,relay,worktree}`）独占会话状态机、事件溯源、历史/记忆存储、Git Worktree、远程控制与 E2EE 盲转发中继；**严禁引入 `github.com/egoist/mygo` 或任何 GUI 依赖**。
  - **桌面端专属模态与插件核心**（`internal/vim`、`internal/plugin`）：保持零 UI 框架依赖、可独立单元测试，但**仅供桌面端（`apps/desktop`）使用**；移动端（`pkg/mobile`、`apps/android`、`apps/ios`）永久禁用且物理隔离 Vim 模式与 Lua 插件层，严禁引入 `internal/vim` 或 `internal/plugin`。
  - **共享协议与跨端客户端层**（`internal/client`、`pkg/protocol`、`pkg/mobile`）：保持零 UI 与零 Vim/插件依赖，可独立测试并同时服务桌面端与 `gomobile` 移动端桥接（Kotlin AAR / Swift XCFramework，移动端仅复用 `internal/client` 与 `pkg/protocol`）。
- **交互皆可配置（桌面端）**：桌面端一切可操作功能通过统一 `ActionRegistry` 暴露，不在 UI 组件中写死快捷键或个人习惯；移动端专注纯原生触屏手势交互。
- **跨平台与双语内建**：全链路支持 Windows / macOS / Linux 桌面与服务端及后续 Android / iOS 移动端（Go 平台差异收敛在 `*_windows.go` / `*_darwin.go` / `*_linux.go` 边界内）；支持简体中文（`zh-CN`）与美式英文（`en-US`），后端协议返回结构化错误码、前端文案统一走 i18n 目录，严禁在 UI 中散落硬编码文案。

## 不可违背的红线

1. **零 Electron / 零 WebView**：桌面端仅使用 MyGo Native UI（`package ui`），严禁启用 WebView / `Page` / 前端构建链；移动端采用原生 Kotlin（Jetpack Compose）与 Swift（SwiftUI）。
2. **零遥测 / 端到端受控远程**：不引入任何分析 SDK 或云账号锁定；远程连接支持本机回环、SSH 隧道、Tailscale/WireGuard 自托管 `wss://`，以及**零遥测端到端加密（E2EE）盲转发 Relay**（`cmd/skein-relay`，支持自建或填写自定义兼容 Relay 地址，双端出站穿透 NAT，中继节点仅转发 AEAD 密文、无权解密明文载荷）。
3. **Antigravity 合规**：仅调用官方 `agy acp --stdio --disable-telemetry`，**严禁调用 `agy -p` / `--print`**。

## 项目上下文

- 模块：`github.com/xinghe98/skein`
- 完整架构、界面排布（对齐 T3 Code）、自定义体系与分波次实施步骤见根目录 `PLAN.md`。
