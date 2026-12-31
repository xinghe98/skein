# Skein iOS (Pure Native SwiftUI + Dynamic Island Live Activity)

100% pure native Swift 5.10 (`SWIFT_STRICT_CONCURRENCY: complete`) + SwiftUI iOS application (`SkeinApp`), `ActivityKit` Widget Extension (`SkeinLiveActivityWidget`), and `XCTest` verification suite (`SkeinTests`) — with **zero KMP / zero Compose Multiplatform / zero `WKWebView`** dependencies:

- **Go Client Core (`SkeinCore.xcframework`)**: Built from `pkg/mobile` via `gomobile bind`, owning multi-host transport (Local, SSH, Direct WSS, E2EE Relay), `after_seq` state projection, Layer 1 presenter computations, office preview/transfer, and remote PTY streaming.
- **Pure Native SwiftUI Application (`SkeinApp`)**:
  - `GomobileSwiftBridge.swift`: Maps all **142** Go `*Bridge` methods and **6** callback interfaces (`EventListener`, `PhaseEventListener`, `TokenListener`, `SyncProgressListener`, `SnapshotListener`, `PTYListener`) strictly from `protocol/mobile_contract_gen.json`.
  - `Core/`: `ProtocolModels.swift` & `ProtocolHelpers.swift` (tolerant wire DTOs, harness registry, model roles, `<skein_peer_message>` / `<skein_subagent_completed>` / `<skein_peer_watch_triggered>` XML parser, unified patch parser, Markdown AST guard), `SkeinI18n.swift`, `SkeinTheme.swift` (bundled `GeistVF.ttf` + 9 risk boundaries + WCAG contrast helpers), `SkeinSound.swift` (22,050 Hz PCM WAV synthesizer).
  - `State/`: `IosAppPreferences.swift` (31 upgrade-compatible `UserDefaults` keys), `IosSkeinClient.swift` (off-main-thread snapshot delta merging & background precomputation), `SkeinAppStore.swift` (`@MainActor ObservableObject` central store).
  - `UI/`: Pure native SwiftUI adaptive iPhone (`NavigationStack` + floating 4-tab bar) & iPad (`NavigationSplitView` rail) shell (`UI/Shell`), 6-mode `SessionsScreen` with pinning/drag-reorder/drafts/archived/remote directory browser (`UI/Sessions`), `ThreadTimelineScreen` with Markdown/Mermaid/math/inline-images/table-export/colleague-ledger/composer/telescoping-trays (`UI/Timeline`), `ReviewPanelContainer` with Smart Diff hunk apply/revert, inline annotations, file tree, Office XLSX/CSV/DOCX/image artifacts & snapshots, editable Plan, Commit/Merge (`UI/Review`), VT100/ANSI `RemotePtySheet` (`UI/PTY`), 9-boundary `ApprovalsScreen` & `ApprovalPeekSheet` (`UI/Approvals`), 4-transport `HostsScreen` & AVFoundation/CoreImage `PairingScreen` (`UI/Hosts`), `UsageScreen` & harness subscription quotas (`UI/Usage`), and categorized `SettingsScreen` (`UI/Settings`).
  - `Generated/SkeinStringsGen.swift`: Single-source generated bilingual catalog (`en-US` / `zh-CN`) from `locales/mobile/*.json`.
  - `KeychainTokenStore.swift`, `SwiftNotificationDriver.swift`, `SwiftLiveActivityDriver.swift`: Hardware Keychain (`"io.github.xinghe98.skein.tokens"` / `"skein.keychain.hosts.v1"`), `UNUserNotificationCenter` + APNs + `NWPathMonitor`, and `ActivityKit` Live Activity coordinator.
- **Native Dynamic Island & Lock Screen Widget (`SkeinLiveActivityWidget`)**:
  - `SkeinAgentActivityAttributes.swift`, `SkeinLiveActivityWidget.swift`, and auto-generated `SkeinWidgetColorsGen.swift` (all 6 themes + spacing/radius/motion/toast tokens from `design/tokens.json`, shared by both `SkeinApp` and `SkeinLiveActivityWidget`).

## Prerequisites (macOS)

- macOS 14+ with Xcode 15.4+ (iOS 16.2+ deployment target)
- [XcodeGen](https://github.com/yonaskolb/XcodeGen) (`brew install xcodegen`)
- Go 1.24+ with `gomobile` & `gobind` (`go install golang.org/x/mobile/cmd/gomobile@latest && gomobile init`)

## Build, Test & TestFlight Workflow

1. **Regenerate shared design tokens, iOS strings, mascots & mobile contract:**

   ```bash
   go run ./cmd/skein-gen --write
   go run ./cmd/skein-icongen
   ```

2. **Build the Go client XCFramework (`SkeinCore.xcframework`):**

   ```bash
   ./scripts/build-mobile-sdk.sh --target ios
   # equivalent:
   gomobile bind -target=ios,iossimulator -iosversion 16.2 -o apps/mobile/libs/SkeinCore.xcframework ./pkg/mobile
   ```

3. **Generate `Skein.xcodeproj`, build Release, and run `SkeinTests`:**

   ```bash
   xcodegen generate --spec apps/mobile/iosApp/project.yml
   xcodebuild -project apps/mobile/iosApp/Skein.xcodeproj -scheme Skein -configuration Release -destination 'generic/platform=iOS' CODE_SIGNING_ALLOWED=NO build
   xcodebuild -project apps/mobile/iosApp/Skein.xcodeproj -scheme Skein -destination 'platform=iOS Simulator,name=iPhone 16 Pro' CODE_SIGNING_ALLOWED=NO test
   ```

4. **Publish to TestFlight (pure Go + Xcode archive, zero Gradle/JDK required):**

   ```bash
   ./scripts/publish-ios-testflight.sh
   ```

5. **Deep Links Supported from Notifications, Dynamic Island & Lock Screen:**
   - `skein://approvals` — jumps straight into the Global Approval Queue when an agent is waiting for approval.
   - `skein://session/<sessionId>` — opens the active session timeline directly (including when an agent is waiting for user input/answers).

## Push Notifications (APNs) & Live Activity Push-to-Start

- `SkeinApp/Info.plist` enables `UIBackgroundModes` with `remote-notification` so APNs wakeups can refresh host tunnels cleanly.
- `SkeinApp/Skein.entitlements` (wired via `CODE_SIGN_ENTITLEMENTS` in `project.yml`) declares `aps-environment` (`development`, which Xcode overrides to `production` automatically on App Store/Ad-Hoc distribution signing) and `com.apple.developer.usernotifications.time-sensitive` (`true`) so Time Sensitive approval and error alerts are not silently downgraded on iOS 15+.
- To enable remote APNs alerts and iOS 17.2+ Live Activity Push-to-Start on a signed device build:
  1. Open the generated `Skein.xcodeproj` in Xcode, select the **Skein** target, and ensure signing is configured with your Apple Developer team and matching Provisioning Profile covering Push Notifications and Time Sensitive Notifications.
  2. Ensure the signing team and bundle identifier (`io.github.xinghe98.skein` by default) match your APNs `.p8` key configuration on your self-hosted relay.
  3. Debug builds automatically register tokens under the `sandbox` APNs environment, while Release builds register under `production`.
- Local simulator or unsigned builds without Push Notifications provisioning continue working cleanly: `SwiftLiveActivityDriver` automatically falls back from `pushType: .token` to local ActivityKit (`pushType: nil`), and APNs registration errors are logged non-fatally.
