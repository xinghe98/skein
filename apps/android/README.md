# skein for Android (`apps/android`)

Native **Kotlin + Jetpack Compose** companion client for `skein` (zero WebView, zero telemetry, offline ZXing QR pairing, AndroidKeyStore AES-GCM token storage, and E2EE Relay support).

## Architecture & Boundaries

- **UI Layer (`ui/`)**: Thin native Jetpack Compose interface (Hosts management, offline CameraX + ZXing QR pairing scanner, SessionDigest live list, streaming Markdown + Thought + WorkLog + ToolCall timeline, Global Approval Queue with `syncing_seq` lockout & haptic feedback, non-dismissible security fingerprint verification modal, and Settings).
- **Theme & Localization**: Exact palette match for desktop built-in themes (`T3 Dark`, `T3 Light`, `Everforest`, `Gruvbox`) and full bilingual `en-US` / `zh-CN` string resources (`Auto`, `en-US`, `zh-CN`).
- **Shared Core SDK (`pkg/mobile` via `gomobile`)**: When `apps/android/libs/skein-mobile.aar` exists, Gradle links it automatically. When the AAR is absent, Gradle compiles `app/src/gomobileStub/kotlin` matching `io.github.xinghe98.skein.core.mobile.{Mobile,Bridge,EventListener,PhaseEventListener,TokenListener,SyncProgressListener}` 1:1 with `pkg/mobile/bridge.go`, and the app also provides an interactive **Demo Preview Mode** in Settings.
- **Wire Reference**: Shared schemas and golden fixtures live in `../../protocol/{schema/v1,fixtures}` and are verified by `ProtocolFixturesTest`.

## Directory Layout

```text
apps/android/
├── settings.gradle.kts
├── build.gradle.kts
├── gradle.properties
├── gradlew / gradlew.bat
├── libs/
│   └── skein-mobile.aar            # Optional gomobile AAR (gitignored)
└── app/
    ├── build.gradle.kts
    └── src/
        ├── gomobileStub/kotlin/io/github/xinghe98/skein/core/mobile/MobileBindings.kt
        ├── main/
        │   ├── AndroidManifest.xml
        │   ├── kotlin/io/github/xinghe98/skein/
        │   │   ├── SkeinApplication.kt
        │   │   ├── MainActivity.kt
        │   │   ├── bridge/SkeinMobileClient.kt
        │   │   ├── i18n/SkeinErrorLocalizer.kt
        │   │   ├── protocol/ProtocolModels.kt
        │   │   ├── security/TokenStore.kt
        │   │   ├── state/SkeinAppViewModel.kt
        │   │   └── ui/{theme,components,screens}/
        │   └── res/{values,values-zh-rCN,xml,drawable,mipmap-anydpi-v26}/
        └── test/kotlin/io/github/xinghe98/skein/
            ├── MarkdownRendererTest.kt
            ├── ProtocolFixturesTest.kt
            └── SkeinAppViewModelTest.kt
```

## Building the Optional Go Mobile AAR

```powershell
gomobile bind -target=android -androidapi 26 -javapkg=io.github.xinghe98.skein.core -o apps/android/libs/skein-mobile.aar ./pkg/mobile
```

If `apps/android/libs/skein-mobile.aar` is present, Gradle automatically switches from `src/gomobileStub/kotlin` to the compiled AAR (`BuildConfig.HAS_GOMOBILE_AAR == true`).

## Running Unit Tests, Previews, and Debug APK Build

From `apps/android`:

```powershell
.\gradlew.bat testDebugUnitTest assembleDebug
```

Compose `@Preview` composables are included across `HostsScreen.kt`, `PairingScreen.kt`, `SessionsScreen.kt`, `ThreadTimelineScreen.kt`, `ApprovalsScreen.kt`, `SecurityBlockingDialog.kt`, `SettingsScreen.kt`, and `SkeinAppScaffold.kt` for Android Studio Design/Split inspection.
