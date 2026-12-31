# skein 开发准则

无论你是哪个模型或 Agent，都请把 `skein` 当作**自己终身维护的项目**来对待：追求清晰、克制、可长期演进的设计，不写凑合的一次性补丁，不留隐蔽技术债。

## 工程与架构原则

- **高内聚、低耦合**：每个包与组件只承担单一清晰职责，通过小而稳定的接口协作；拒绝跨层直连、巨型 God 结构体和隐式全局状态。
- **前后端、多端与记忆处理严格分离**：
  - **三端纯原生视图层（`apps/`）**：
    - **桌面端**（`apps/desktop`：MyGo Native UI）为全仓**唯一允许引入 `github.com/egoist/mygo` 的目录**，其内部视图置于 `apps/desktop/internal/gui` 以由编译器物理封锁外部反向依赖；
    - **Android 端**（`apps/mobile/androidApp` + `apps/mobile/shared`：纯原生 Kotlin + Jetpack Compose，严禁承载 iOS KMP 编译目标）只做薄原生渲染与触屏/实况通知交互转发，通过 `pkg/mobile`（`gomobile` 导出 `skein-mobile.aar` 桥接层）复用 Go 客户端核心与 Layer 1 共享 Presenter；
    - **iOS 端**（`apps/mobile/iosApp`：100% 纯原生 Swift + SwiftUI `SkeinApp` 搭配 SwiftUI `ActivityKit`/`WidgetKit` 灵动岛扩展 `SkeinLiveActivityWidget`，零 KMP / 零 Compose Multiplatform 依赖）只做纯原生渲染与触屏/灵动岛交互转发，通过 `pkg/mobile`（`gomobile` 导出 `SkeinCore.xcframework` 与 `GomobileSwiftBridge.swift` 桥接层）复用 Go 客户端核心与 Layer 1 共享 Presenter；
    - **iOS 与 Android UI 层物理分离**：Android（Kotlin Jetpack Compose）与 iOS（Swift SwiftUI）的视图层各自纯原生独立编写，严禁通过 KMP / Compose Multiplatform 共享跨平台 UI 视图层；所有客户端 UI 层均不承载 Agent 编排、工作区操作、持久化/记忆处理或业务决策。
  - **后端引擎与记忆层**（`cmd/skeind` 及 `internal/{daemon,adapter,store,transport,worktree}`）独占会话状态机、事件溯源、历史/记忆存储、Git Worktree、远程控制与解耦的 E2EE 盲转发中继适配层（`internal/transport/relaybridge` + `internal/transport/almarelay`）；**严禁引入 `github.com/egoist/mygo` 或任何 GUI 依赖**。
  - **桌面端专属模态与插件核心**（`internal/vim`、`internal/plugin`）：保持零 UI 框架依赖、可独立单元测试，但**仅供桌面端（`apps/desktop`）使用**；移动端（`pkg/mobile`、`apps/mobile`）永久禁用且物理隔离 Vim 模式与 Lua 插件层，严禁引入 `internal/vim` 或 `internal/plugin`。
  - **共享协议与跨端客户端层**（`internal/client`、`pkg/protocol`、`pkg/mobile`）：保持零 UI 与零 Vim/插件依赖，独占跨端共享 Presenter（`internal/client/presenter.go`），可独立测试并同时服务桌面端与 `gomobile` 移动端桥接（Android `skein-mobile.aar` / iOS `SkeinCore.xcframework`，移动端仅复用 `internal/client` 与 `pkg/protocol`）。
- **交互皆可配置（桌面端）**：桌面端一切可操作功能通过统一 `ActionRegistry` 暴露，不在 UI 组件中写死快捷键或个人习惯；Android 与 iOS 各自专注符合平台人体工学的纯原生触屏手势与系统级实况通知/灵动岛交互。
- **跨平台与双语内建**：全链路支持 Windows / macOS / Linux 桌面与服务端及 Android / iOS 移动端（Go 平台差异收敛在 `*_windows.go` / `*_darwin.go` / `*_linux.go` 边界内）；支持简体中文（`zh-CN`）与美式英文（`en-US`），后端协议返回结构化错误码、前端文案统一走 i18n 单一真源目录（`apps/desktop/locales/*.json`、`locales/mobile/*.json` → `cmd/skein-gen` 同步生成 Android Kotlin 与 iOS Swift 词典），严禁在 UI 中散落硬编码文案或遥测营销词。
- **全端功能与 UI/UX 四层同步对等（Desktop ↔ Android ↔ iOS Parity）**：
  - 凡面向用户的业务能力、协议方法/事件、状态投影、工作流闭环、内置主题色板、设计系统 Token（间距/圆角/光学对比度/风险边界/动效节奏/合成提示音）及国际化文案（`zh-CN` / `en-US`），在桌面端（`apps/desktop`）、Android 端（`apps/mobile/androidApp` + `apps/mobile/shared`）或 iOS 端（`apps/mobile/iosApp`）任一端新增、修改或修复时，**必须在同一交付周期内同步在其余两端实现并跑通四层同步门禁**，严禁留下跨端功能残缺或体验漂移。
  - **唯一物理隔离豁免项**：仅豁免本准则明确物理隔离的桌面端专属模态与硬件交互——即 Vim 模态引擎（`internal/vim`）、Lua 插件层（`internal/plugin`）、物理键盘快捷键绑定（`ActionRegistry` 键位映射）与本机外部 `$EDITOR` 进程拉起（完整豁免清单记录于 `spec/parity-manifest.json`）。
  - **触屏原生等价呈现**：同步对等指**功能完备度、信息层级与 Skein 跨端设计纪律 100% 对等**，而非机械照搬桌面端鼠标悬停或窄浮层；Android 须采用纯原生 Jetpack Compose 触屏范式（自适应底部导航 / 平板分栏、确定性高度 `ModalBottomSheet`、最小 `48dp` 触控热区、防手势冲突分段视图及 Android 16 / ColorOS 流体云实况通知），iOS 须采用纯原生 SwiftUI 触屏范式（自适应 `NavigationStack` / `NavigationSplitView`、`.presentationDetents` 原生面板、最小 `44pt` 触控热区、原生手势及 `ActivityKit` 灵动岛）。
  - **四层防漂移交付核对清单**（操作手册见 `docs/cross-platform-workflow.md`）：
    1. **Layer 1 共享 Go 逻辑下沉**：业务与视图投影规则统一沉入 `pkg/protocol` / `internal/client/presenter.go` 并经 `pkg/mobile` 导出供 Android AAR 与 iOS XCFramework 共同调用，拒绝各端重复手写；
    2. **Layer 2 单一真源生成**：主题与尺寸只改 `design/tokens.json`、移动端文案只改 `locales/mobile/*.json`，改完必跑 `go run ./cmd/skein-gen --write` 同步生成桌面 Go（`tokens_gen.go`）、Android Kotlin（`SkeinTokensGen.kt`、`SkeinStringsGen.kt`）、iOS Swift（`SkeinWidgetColorsGen.swift`、`SkeinStringsGen.swift`）及 `protocol/mobile_contract_gen.json`；图标与吉祥物只改 `design/{logo,mascot}/`，改完必跑 `go run ./cmd/skein-icongen` 同步三端资源；
    3. **Layer 3 自动化门禁**：提交前必跑 `pwsh -NoProfile -File scripts/check-parity.ps1`、`scripts/check-cross-compile.ps1` 与 `go test ./cmd/skein-gen/...`（校验 0 生成漂移、Go ↔ Android Kotlin Stub ↔ iOS Swift 1:1 契约对齐、双语对称与禁遥测文案、`spec/parity-manifest.json` 三端 `desktop`/`android`/`ios` 完整性、零 KMP iOS 残留及物理隔离）；
    4. **Layer 4 三端测试门禁**：桌面端（Go tests）、Android 端（Gradle Unit Tests）与 iOS 端（Xcode `SkeinTests` XCTest）的 WCAG AA 对比度门禁、裸色静态 Lint 门禁、双语词条完整性及单元测试全绿。

## 不可违背的红线

1. **零 Electron / 零 WebView / iOS 与 Android UI 层各自纯原生**：桌面端仅使用 MyGo Native UI（`package ui`），严禁启用 WebView / `Page` / 前端构建链；Android 端仅使用纯原生 Kotlin + Jetpack Compose（`apps/mobile/androidApp` + `apps/mobile/shared`），iOS 端仅使用纯原生 Swift + SwiftUI（`apps/mobile/iosApp` 含 `SkeinLiveActivityWidget` 灵动岛扩展），iOS 与 Android UI 层物理分离、严禁在 iOS 引入 KMP / Compose Multiplatform（`SkeinShared`），全平台严禁引入 `WebView` / `WKWebView` / `UIWebView`。
2. **零遥测 / 端到端受控远程**：不引入任何分析 SDK 或云账号锁定；远程连接支持本机回环、SSH 隧道、Tailscale/WireGuard 自托管 `wss://`，以及**零遥测端到端加密（E2EE）盲转发 Relay**（经解耦 Provider 抽象 `internal/transport/relaybridge` 默认对接可自托管的 `yetone/alma-relay` Node / Cloudflare Workers 适配器 `internal/transport/almarelay`，双端出站穿透 NAT；中继节点仅转发不透明 E2EE AEAD 密文，无权解密明文载荷，宿主机桥接层对明文 HTTP 严格返回 `403`、仅放行 `/__skein_e2e__` E2EE WebSocket 隧道）。
3. **Antigravity 合规**：仅调用官方 `agy acp --stdio --disable-telemetry`，**严禁调用 `agy -p` / `--print`**。
4. **三端同步演进（禁止跨端功能欠账）**：除物理隔离的桌面专属 Vim/Lua 插件与硬件键盘/`$EDITOR` 交互外，所有功能、协议扩展、主题与 UI/UX 实现均须在 `apps/desktop`（桌面）、`apps/mobile/{androidApp,shared}`（Android）与 `apps/mobile/iosApp`（iOS）三端同步实现并通过 `scripts/check-parity.ps1` 与 `go test ./cmd/skein-gen/...` 验收门禁，严禁以“先做一端、另一端后续再补”为由留下跨端断层。
5. **版本单调递增（每次 push 前全仓版本号 +0.0.1）**：每次 `git push` 之前，必须先把本项目的所有对外版本号按语义化补丁位统一 +0.0.1（如 `0.1.0` → `0.1.1`；带后缀的保留后缀，如 `0.1.0-wave2` → `0.1.1-wave2`），同一次交付内所有版本号必须完全一致，严禁只改一端或漏改；递增后再提交、再 push、再打包，严禁先 push 后补版本号。
   - **必须同步递增的版本真源**（逐项核对，缺一不可）：
     - 后端 / CLI：`cmd/skeind/main.go`（`daemonVersion`）、`internal/daemon/daemon.go`（`cfg.DaemonVersion` 为空时的兜底字面量）、`internal/client/pool.go`（`defaultClientVersion`）、`internal/peercli/client.go`（`peerClientVersion`）。
     - 桌面端：`apps/desktop/mygo.json`（`version`）、`apps/desktop/internal/gui/settings.go`（`desktopAppVersion`）、`scripts/publish-desktop-update.ps1`（文件名兜底值）。
     - Android 端：`apps/mobile/androidApp/build.gradle.kts` 与 `apps/mobile/shared/build.gradle.kts`（`versionName` 兜底值）、`scripts/publish-mobile-update.ps1`（`-VersionName` 默认值与文件名兜底值）。
     - iOS 端：`apps/mobile/iosApp/project.yml`（`MARKETING_VERSION`）、`apps/mobile/iosApp/SkeinApp/State/SkeinAppStore.swift`（`appVersion`）。
     - Android `versionCode` 由 `publish-mobile-update.ps1` 依据历史 manifest 单调自增，严禁手工修改。
   - **不参与递增**：单元测试与测试夹具（`*_test.go`、`androidUnitTest/**`、`SkeinTests/**`、`protocol/fixtures/**` 等）中的示例版本、`DemoPreviewBridgeClient.kt` 演示数据、`docs/**` 协议样例、`plugins/*/plugin.toml` 插件版本与任何第三方依赖版本，一律保持原值。
   - **固定交付顺序**：递增全部版本 → 跑 `check-parity.ps1`、`check-cross-compile.ps1` 与三端单测 → 版本递增与功能改动并入同一提交 → `push` → 打包发布（Android 走 `scripts/publish-mobile-update.ps1` 产出签名 Release APK 并发布；iOS 走 `scripts/publish-ios-testflight.sh` 归档签名并上传 TestFlight；涉及桌面交付时按 `apps/desktop/mygo.json` 版本产出安装包）。

## 项目上下文

- 模块：`github.com/xinghe98/skein`
- 完整架构与跨端同步流程见 `docs/cross-platform-workflow.md`；自定义体系见 `docs/customization.md`；Harness 协议见 `docs/harness-protocols.md`。
