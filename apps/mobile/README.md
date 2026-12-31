# skein Mobile (`apps/mobile` — Compose Multiplatform KMP + iOS Dynamic Island)

Unified mobile client for **Android** and **iOS** sharing one Compose Multiplatform codebase (`:shared`), backed by the zero-UI Go client core (`pkg/mobile` via `gomobile`) and a thin native SwiftUI `ActivityKit` Dynamic Island Widget Extension on iOS.

## Architecture
- **`:shared` (`apps/mobile/shared/`)**:
  - `commonMain`: 100% pure multiplatform Kotlin/Compose UI, state hub (`SkeinAppViewModel` / `SkeinAppStore`), Layer 1 Go Presenter integration, single-source generated design tokens (`SkeinTokensGen.kt`) and 500-key bilingual catalog (`SkeinStringsGen.kt`), 4-transport Remote PTY ANSI terminal, Diff/Files/Plan review panes, Attention/Projects triage, Peer collaboration, and 7-boundary Global Approvals. Zero `android.*` / `java.*` / `R.string` / `WebView` / `internal/vim` / `internal/plugin`.
  - `androidMain`: `GomobileBridgeClient`, `KeystoreTokenStore` (AES-256-GCM hardware Keystore), CameraX + ZXing QR scanner/encoder, `AudioTrack` PCM synthesizer, `AndroidLiveActivityBridge`.
  - `androidGomobileStub`: Compile-time Kotlin stub aligned 1:1 with all 94 methods & 6 callback interfaces in `protocol/mobile_contract_gen.json`. Automatically excluded whenever `apps/mobile/libs/skein-mobile.aar` exists.
  - `iosMain`: `SkeinRootViewController`, `handleSkeinDeepLink`, `IosBridgeRegistry`, `IosBridgeClient`, `IosTokenStore`, `IosLiveActivityBridge`.
- **`:androidApp` (`apps/mobile/androidApp/`)**: Thin Android launcher host (`MainActivity`, manifest with `skein://` deep-link intent filter, adaptive launcher icons, R8 `go.**` ProGuard keep rules).
- **`iosApp/` (`apps/mobile/iosApp/`)**: Thin native SwiftUI host (`SkeinApp`, 94-method `GomobileSwiftBridge.swift`, `KeychainTokenStore.swift`, `SwiftLiveActivityDriver.swift`) + embedded `SkeinLiveActivityWidget` extension (`ActivityKit` Compact/Minimal/Expanded Dynamic Island + Lock Screen banner using generated `SkeinWidgetColorsGen.swift`). See [iosApp/README.md](iosApp/README.md).

## Building & Testing (Android / KMP Shared)

### 1. Stub Mode (No NDK / `gomobile` required)
```powershell
cd apps/mobile
.\gradlew.bat :shared:testDebugUnitTest :androidApp:assembleDebug --no-daemon
```

### 2. Real Go Core Mode (Linked `skein-mobile.aar`)
From repo root:
```powershell
pwsh -NoProfile -File scripts/build-mobile-sdk.ps1
cd apps/mobile
.\gradlew.bat :shared:testDebugUnitTest :androidApp:assembleDebug --no-daemon
```
When `apps/mobile/libs/skein-mobile.aar` is present, Gradle automatically sets `BuildConfig.HAS_GOMOBILE_AAR = true`, links the real Go AAR, and excludes `androidGomobileStub`.

### 3. Single-Source Codegen & Cross-Platform Parity Gates
From repo root:
```powershell
go run ./cmd/skein-gen --write
pwsh -NoProfile -File scripts/check-parity.ps1
```
