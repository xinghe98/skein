# Skein Cross-Platform Synchronization Workflow (3 Native Frontends · 4 Sync Layers)

`skein` maintains full feature and design parity across **three physically separated pure-native** UI frontends backed by a single Go core:

1. **Desktop (`apps/desktop`)** — Go + MyGo Native UI (`D3D11` / `Metal` / `OpenGL`, `CGO_ENABLED=0`)
2. **Android (`apps/mobile/androidApp` + `apps/mobile/shared`)** — Pure Kotlin + Jetpack Compose backed by `skein-mobile.aar` (`gomobile`), plus Android 16 / ColorOS Fluid Cloud live notifications (zero iOS KMP targets)
3. **iOS (`apps/mobile/iosApp`)** — 100% Pure Swift + SwiftUI (`SkeinApp`) + SwiftUI `ActivityKit` Dynamic Island Widget Extension (`SkeinLiveActivityWidget`) backed directly by `SkeinCore.xcframework` (`gomobile`) and `GomobileSwiftBridge.swift` (zero KMP / zero Compose Multiplatform dependencies)

Desktop-only exemptions are strictly limited to physically isolated desktop modalities: `internal/vim`, `internal/plugin`, hardware keyboard keymaps, and local `$EDITOR` process launching.

---

## The 4 Synchronization Layers

### Layer 1 — Shared Go Logic & Presenter (`pkg/protocol` + `internal/client` + `pkg/mobile`)
Never duplicate non-trivial business or view-projection rules across Go, Kotlin, and Swift. Put pure rules once in Go:
- Protocol & diff primitives: `pkg/protocol/{boundary,diff_order,patch}.go`
- State projection & presenter rules: `internal/client/presenter.go`
  - `BuildInterleavedTimeline`
  - `BuildAttentionBuckets`
  - `ValidateLinearMerge`
  - `RankWorktreeFiles`
  - `WindowPlanSteps`
  - `ComputeLiveActivityState`
- Mobile facade: `pkg/mobile/{bridge,pty,office_bridge,update_bridge,harness_upgrade_bridge,snapshot_coalescer}.go` (strictly `gomobile`-compatible scalar/string/`[]byte`/error signatures consumed identically by Android `skein-mobile.aar` and iOS `SkeinCore.xcframework`)

### Layer 2 — Single-Source Assets + Code Generators (`cmd/skein-gen`, `cmd/skein-icongen`)
Edit only the canonical source files, then run `go run ./cmd/skein-gen --write` (tokens/i18n/contract) or `go run ./cmd/skein-icongen` (app icons & mascot illustrations):

| Canonical Source | Generator | Generated / Synced Targets |
| --- | --- | --- |
| `design/tokens.json` | `cmd/skein-gen` | `apps/desktop/internal/gui/tokens_gen.go`<br>`apps/mobile/shared/src/commonMain/kotlin/.../ui/theme/SkeinTokensGen.kt`<br>`apps/mobile/iosApp/SkeinLiveActivityWidget/SkeinWidgetColorsGen.swift` |
| `locales/mobile/{en-US,zh-CN}.json` | `cmd/skein-gen` | `apps/mobile/shared/src/commonMain/kotlin/.../i18n/SkeinStringsGen.kt`<br>`apps/mobile/iosApp/SkeinApp/Generated/SkeinStringsGen.swift` |
| `pkg/mobile/*.go` (Go AST) | `cmd/skein-gen` | `protocol/mobile_contract_gen.json` |
| `design/logo/skein-master.png` | `cmd/skein-icongen` | `apps/desktop/resources/icon*.png`<br>`apps/mobile/androidApp/src/main/res/{drawable,mipmap}-*/ic_launcher*`<br>`apps/mobile/iosApp/SkeinApp/Assets.xcassets/AppIcon.appiconset/AppIcon.png` |
| `design/mascot/*.png` | `cmd/skein-icongen` | `apps/desktop/internal/gui/mascot/{welcome,empty,sidebar_working,sidebar_needs_input}.png`<br>`apps/mobile/shared/src/commonMain/composeResources/drawable/mascot_*.png`<br>`apps/mobile/iosApp/SkeinApp/Assets.xcassets/mascot_*.imageset/mascot_*.png` |

Verify zero drift at any time with:

```bash
go run ./cmd/skein-gen --check
go test ./cmd/skein-gen/... ./cmd/skein-icongen/...
```

### Layer 3 — Machine-Enforced Parity Gates (`spec/parity-manifest.json` + `scripts/check-parity.ps1` + `cmd/skein-gen`)
Run the automated 6-gate verifier before every commit or PR:

```powershell
pwsh -NoProfile -File scripts/check-parity.ps1
# In CI / PR reviews, also enforce diff pairing against main (only runs with -CheckGitDiff):
pwsh -NoProfile -File scripts/check-parity.ps1 -CheckGitDiff -BaseRef main
# Cross-platform pure-Go subset (runs on macOS/Linux/Windows without pwsh):
go test -count=1 ./cmd/skein-gen/...
```

Gates checked:
1. `cmd/skein-gen --check` zero generated-file drift across all 6 generated outputs.
2. Layer 1 Go Presenter (`6/6`) and core Pool/PTY/Peer/Pair Bridge exports (`12/12`: hydration, PTY, pair, peer, hunk apply/revert) in `pkg/mobile`.
3. 1:1 contract parity across `protocol/mobile_contract_gen.json` ↔ Android `MobileBindings.kt` stub ↔ iOS `GomobileSwiftBridge.swift` (`6/6` callback interface declarations/conformances, `142/142` Bridge methods, zero stale Swift cases).
4. `en-US` / `zh-CN` key symmetry, zero telemetry marketing copy, and zero internal framework/library copy across desktop and mobile catalogs.
5. `spec/parity-manifest.json` file-existence & tri-native feature-mapping integrity (`desktop`, `android`, and `ios` arrays required on every parity feature, plus zero `SkeinShared` / KMP iOS coupling).
6. Optional `-CheckGitDiff` guard (disabled unless `-CheckGitDiff` is passed):
   - Collects changed paths from `git diff` against the `merge-base` of `-BaseRef` and `HEAD` (covering branch commits plus staged/unstaged working-tree edits) together with untracked non-ignored files (`git ls-files --others --exclude-standard`).
   - Classifies UI changes per frontend: Desktop `apps/desktop/{internal/gui,locales}` (excluding vim/input_router/plugin/tests/`_gen.go`), Android `androidApp/src/main/kotlin` and `shared/src/{commonMain,androidMain}/kotlin` (excluding `*Test(s).kt`, `*_Gen.kt`, `DemoPreviewBridgeClient.kt`), and iOS `apps/mobile/iosApp/{SkeinApp,SkeinLiveActivityWidget}` (excluding `Test(s).swift`, `/Generated/`, `/Assets.xcassets/`).
   - Applies symmetric tri-platform pairing: non-exempt UI changes on any one frontend require non-exempt UI changes on both other frontends. Exemptions apply per file only when that exact path is listed in `desktop_only_exemptions[].paths` (or under an array entry explicitly ending in `/`), or in a single-platform `mobile_only_native_surfaces` entry whose other platform array is empty (`android: []` exempts its listed `ios` files; `ios: []` exempts its listed `android` files). Editing `spec/parity-manifest.json`, shared Go code, or locales never grants a blanket pass.

The pure-Go `go test ./cmd/skein-gen/...` run covers generated-file zero drift, the same Layer 1/core Bridge method and contract parity checks (Gates 2–3), catalog parity, manifest path integrity, mobile physical-isolation checks (forbidden WebView/vim/plugin references, `SkeinShared` / `iosMain` / `iosArm64` KMP iOS tokens and `iosMain`/`iosTest` directory absence), and a static iOS `skeinTr(...)` / `.key(...)` placeholder-argument check. It does **not** run Gate 6 git-diff pairing — use `pwsh -File scripts/check-parity.ps1 -CheckGitDiff` for that.

### Layer 4 — Standard Change Playbooks

#### A. Changing a Theme Color, Spacing, Radius, or Optical Token
1. Edit `design/tokens.json`.
2. Run `go run ./cmd/skein-gen --write`.
3. Update `apps/desktop/internal/gui/{tokens,themes}.go` if desktop theme definitions consume new fields.
4. Run `go test ./cmd/skein-gen/... ./apps/desktop/internal/gui`, Android `:shared:testDebugUnitTest`, and iOS `xcodebuild test` (`SkeinTests` runs `SkeinThemeWcagTests` + `DesignLintTests` across all 6 palettes).

#### B. Adding or Updating a User-Facing Feature / Protocol RPC
1. Implement daemon/protocol changes in `pkg/protocol` / `internal/daemon` / `internal/client`.
2. Export `gomobile`-safe method(s) on `pkg/mobile/bridge.go` (or companion `*_bridge.go` / `pty.go`).
3. Run `go run ./cmd/skein-gen --write` to refresh `protocol/mobile_contract_gen.json`.
4. Update all three native UI frontends in the same delivery cycle:
   - **Desktop UI**: `apps/desktop/internal/gui/` + `apps/desktop/locales/{en-US,zh-CN}.json`
   - **Mobile shared i18n**: `locales/mobile/{en-US,zh-CN}.json` → re-run `go run ./cmd/skein-gen --write` (updates both `SkeinStringsGen.kt` and `SkeinStringsGen.swift`)
   - **Android UI (Jetpack Compose)**: `apps/mobile/shared/src/` + `MobileBindings.kt` + `GomobileBridgeClient.kt`
   - **iOS UI (Pure SwiftUI)**: `apps/mobile/iosApp/SkeinApp/` + `GomobileSwiftBridge.swift` + `IosSkeinClient.swift` / `SkeinAppStore.swift`
   - **Manifest**: `spec/parity-manifest.json` (`desktop`, `android`, and `ios` file lists).
5. Run the full verification matrix:
   ```bash
   go run ./cmd/skein-gen --check
   go test -count=1 ./pkg/... ./internal/... ./cmd/... ./apps/desktop/...
   # Android (requires Android SDK):
   (cd apps/mobile && ./gradlew :shared:testDebugUnitTest :androidApp:assembleDebug --no-daemon)
   # iOS (macOS + Xcode):
   xcodegen generate --spec apps/mobile/iosApp/project.yml
   xcodebuild -project apps/mobile/iosApp/Skein.xcodeproj -scheme Skein -configuration Release -destination 'generic/platform=iOS' CODE_SIGNING_ALLOWED=NO build
   xcodebuild -project apps/mobile/iosApp/Skein.xcodeproj -scheme Skein -destination 'platform=iOS Simulator,name=iPhone 16 Pro' CODE_SIGNING_ALLOWED=NO test
   ```

#### C. Updating iOS Dynamic Island / Live Activity
1. Keep state derivation in `internal/client/presenter.go` (`ComputeLiveActivityState`) — never compute approval priority or plan totals inside SwiftUI views.
2. `SkeinAppStore` pushes `LiveActivityPayload` through `SwiftLiveActivityDriver` → `ActivityKit`.
3. `SkeinLiveActivityWidget.swift` and `SkeinApp` consume **only** `SkeinWidgetPalette.forThemeId(_:)` and `SkeinWidgetTokens.*` generated from `design/tokens.json` (zero raw hex/system colors).
