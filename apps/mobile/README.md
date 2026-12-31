# skein Mobile (`apps/mobile` — Separated Pure-Native Android Jetpack Compose & iOS SwiftUI)

Mobile clients for **Android** and **iOS** with **physically separated native UI layers**, both backed by the zero-UI Go client core (`pkg/mobile` via `gomobile`) and single-source generated design tokens & bilingual strings (`cmd/skein-gen`):

- **Android (`androidApp/` + `shared/`)** — Pure Kotlin + Jetpack Compose (`skein-mobile.aar`), Android 16 / ColorOS Fluid Cloud live updates, zero iOS KMP targets.
- **iOS (`iosApp/`)** — 100% Pure Swift + SwiftUI (`SkeinApp`) + SwiftUI `ActivityKit` Dynamic Island Widget Extension (`SkeinLiveActivityWidget`) consuming `SkeinCore.xcframework` directly (zero KMP / zero Compose Multiplatform dependencies). See [iosApp/README.md](iosApp/README.md).

## Architecture
- **Android UI & State (`apps/mobile/shared/` + `apps/mobile/androidApp/`)**:
  - `shared/src/commonMain` + `shared/src/androidMain`: Pure Android Jetpack Compose UI, state hub (`SkeinAppViewModel`), Layer 1 Go Presenter integration, single-source generated design tokens (`SkeinTokensGen.kt`) and bilingual catalog (`SkeinStringsGen.kt`), `GomobileBridgeClient`, `KeystoreTokenStore` (AES-256-GCM hardware Keystore), CameraX + ZXing QR scanner/encoder, `AudioTrack` PCM synthesizer, and `AndroidLiveActivityBridge`. Zero `WebView` / `internal/vim` / `internal/plugin`.
  - `shared/src/androidGomobileStub`: Compile-time Kotlin stub aligned 1:1 with all 142 methods & 6 callback interfaces in `protocol/mobile_contract_gen.json`. Automatically excluded whenever `apps/mobile/libs/skein-mobile.aar` exists.
  - `androidApp`: Thin Android launcher host (`MainActivity`, manifest with `skein://` deep-link intent filter, adaptive launcher icons, R8 `go.**` ProGuard keep rules).
- **iOS Pure Native SwiftUI (`apps/mobile/iosApp/`)**:
  - `SkeinApp`: Pure native Swift 5.10 (`SWIFT_STRICT_CONCURRENCY: complete`) + SwiftUI UI across all screens (`Sessions`, `ThreadTimeline`, `Review` Diff/Files/Artifacts/Plan/CommitMerge, `RemotePty`, `Approvals`, `Hosts` & QR Pairing, `Usage` & Quotas, `Settings`), `SkeinAppStore` + off-main-thread `IosSkeinClient`, 142-method `GomobileSwiftBridge.swift`, `KeychainTokenStore.swift`, `SwiftNotificationDriver.swift`, `SwiftLiveActivityDriver.swift`, and generated `SkeinStringsGen.swift`. Zero `SkeinShared` / `WKWebView` / `UIWebView`.
  - `SkeinLiveActivityWidget`: `ActivityKit` Compact/Minimal/Expanded Dynamic Island + Lock Screen banner sharing generated `SkeinWidgetColorsGen.swift`.
  - `SkeinTests`: Native `XCTest` suite enforcing 6-palette WCAG 2.1 AA contrast, zero raw colors, zero forbidden architecture/telemetry tokens, bilingual catalog & error-code completeness, peer XML parsing, and VT100/ANSI screen buffer parity.

## Building & Testing

### 1. Android (Jetpack Compose)
```powershell
# Stub mode (no NDK / gomobile required):
cd apps/mobile
.\gradlew.bat :shared:testDebugUnitTest :androidApp:assembleDebug --no-daemon

# Real Go core mode (links apps/mobile/libs/skein-mobile.aar):
pwsh -NoProfile -File scripts/build-mobile-sdk.ps1
cd apps/mobile
.\gradlew.bat :shared:testDebugUnitTest :androidApp:assembleDebug --no-daemon
```

### 2. iOS (Pure Native SwiftUI — macOS + Xcode)
```bash
./scripts/build-mobile-sdk.sh --target ios
xcodegen generate --spec apps/mobile/iosApp/project.yml
xcodebuild -project apps/mobile/iosApp/Skein.xcodeproj -scheme Skein -configuration Release -destination 'generic/platform=iOS' CODE_SIGNING_ALLOWED=NO build
xcodebuild -project apps/mobile/iosApp/Skein.xcodeproj -scheme Skein -destination 'platform=iOS Simulator,name=iPhone 16 Pro' CODE_SIGNING_ALLOWED=NO test
```

### 3. Single-Source Codegen & Cross-Platform Parity Gates
From repo root:
```bash
go run ./cmd/skein-gen --write
go test ./cmd/skein-gen/... ./cmd/skein-icongen/...
```
