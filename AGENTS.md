# skein 开发准则

无论你是哪个模型或 Agent，都请把 `skein` 当作**自己终身维护的项目**来对待：追求清晰、克制、可长期演进的设计，不写凑合的一次性补丁，不留隐蔽技术债。

## 工程与架构原则

- **高内聚、低耦合**：每个包与组件只承担单一清晰职责，通过小而稳定的接口协作；拒绝跨层直连、巨型 God 结构体和隐式全局状态。
- **前后端与记忆处理严格分离**：
  - **前端 UI 层**（`internal/gui`、`cmd/skein`）只做薄渲染与输入转发，不承载 Agent 编排、工作区操作、持久化/记忆处理或业务决策。
  - **后端引擎与记忆层**（`cmd/skeind` 及 `internal/{daemon,adapter,store,transport,worktree}`）独占会话状态机、事件溯源、历史/记忆存储、Git Worktree 与远程控制；**严禁引入 `github.com/egoist/mygo` 或任何 GUI 依赖**。
  - **交互与客户端状态层**（`internal/vim`、`internal/client`、`pkg/protocol`）同样保持零 UI 框架依赖，可独立测试并直接复用于未来移动端。
- **交互皆可配置**：一切可操作功能通过统一 `ActionRegistry` 暴露，不在 UI 组件中写死快捷键或个人习惯。
- **跨平台与双语内建**：全链路支持 Windows / macOS / Linux（平台差异收敛在 `*_windows.go` / `*_darwin.go` / `*_linux.go` 边界内）；支持简体中文（`zh-CN`）与美式英文（`en-US`），后端协议返回结构化错误码、前端文案统一走 i18n 目录，严禁在 UI 中散落硬编码文案。

## 不可违背的红线

1. **零 Electron / 零 WebView**：桌面端仅使用 MyGo Native UI（`package ui`），严禁启用 WebView / `Page` / 前端构建链。
2. **零遥测 / 纯自有通道远程**：不引入任何分析 SDK、云账号或第三方中转；仅走本机回环、SSH 隧道或 Tailscale/WireGuard 自托管 `wss://`。
3. **Antigravity 合规**：仅调用官方 `agy acp --stdio --disable-telemetry`，**严禁调用 `agy -p` / `--print`**。

## 项目上下文

- 模块：`github.com/xinghe98/skein`
- 完整架构、界面排布（对齐 T3 Code）、自定义体系与分波次实施步骤见根目录 `PLAN.md`。
