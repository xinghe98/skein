# skein for iOS and iPadOS (`apps/ios`)

Native **Swift 5.10 + SwiftUI** companion client for `skein` (iOS 17.0+).

## Architecture and Strict Boundaries

- **Pure Native SwiftUI UI**: Adaptive iPhone (`TabView`) and iPadOS (`NavigationSplitView`) layouts with zero embedded browser views, zero telemetry SDKs, and zero agent orchestration or Git logic.
- **Shared Go Core (`pkg/mobile` via `gomobile`)**: All JSON-RPC 2.0 framing, TLS Ed25519/SHA-256 certificate fingerprint pinning (`wss://`), zero-telemetry E2EE blind-forwarding Relay (`X25519-ChaCha20Poly1305`), and gapless `after_seq` catch-up live in `github.com/xinghe98/skein/pkg/mobile`.
- **Keychain Credential Persistence**: Persistent 256-bit bearer access tokens issued via `auth.pair` are stored in iOS Keychain using `kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly`.
- **Wire Reference**: Golden schemas and fixtures reside in `../../protocol/{schema/v1,fixtures}`.

## Directory Layout

```text
apps/ios/
├── Package.swift
├── project.yml
├── Info.plist
├── Frameworks/
│   └── SkeinMobile.xcframework/          # Generated on macOS via gomobile bind (gitignored)
├── Sources/SkeinIOS/
│   ├── Models/ProtocolModels.swift
│   ├── Security/KeychainTokenStore.swift
│   ├── Bridge/
│   │   ├── SkeinBridgeProtocol.swift
│   │   ├── GomobileBridgeAdapter.swift
│   │   ├── DemoPreviewBridgeAdapter.swift
│   │   └── MobileClientStore.swift
│   ├── Theme/SkeinTheme.swift
│   ├── Localization/L10n.swift
│   ├── Resources/
│   │   ├── Localizable.xcstrings
│   │   └── Assets.xcassets/
│   └── Views/
│       ├── SkeinApp.swift
│       ├── HostListView.swift
│       ├── QRScannerView.swift
│       ├── SessionDigestListView.swift
│       ├── ThreadTimelineView.swift
│       ├── ApprovalSheet.swift
│       ├── SecurityBlockingSheet.swift
│       └── SettingsView.swift
└── Tests/SkeinIOSTests/
    ├── ProtocolFixtureTests.swift
    └── MobileClientStoreTests.swift
```

## Building `SkeinMobile.xcframework` (macOS + Xcode)

Run from the repository root on macOS:

```bash
go install golang.org/x/mobile/cmd/gomobile@latest
gomobile init
gomobile bind -target=ios,iossimulator -o apps/ios/Frameworks/SkeinMobile.xcframework ./pkg/mobile
```

`GomobileBridgeAdapter.swift` uses `#if canImport(SkeinMobile)`. Before `SkeinMobile.xcframework` is generated, the app compiles cleanly in Demo and SwiftUI `#Preview` modes and reports an explicit error if live connection is attempted without the framework.

## Running in Xcode (macOS)

### Option A: XcodeGen (`project.yml`)

```bash
cd apps/ios
brew install xcodegen
xcodegen generate
open Skein.xcodeproj
```

Select the `Skein` scheme and an iPhone or iPad iOS 17+ simulator, then press **Cmd+R** to run or **Cmd+U** to run unit tests (`SkeinIOSTests`).

### Option B: Swift Package Manager (`Package.swift`)

```bash
cd apps/ios
open Package.swift
```

In Xcode, select the `SkeinIOS` target and an iOS 17+ simulator destination to run **SwiftUI `#Preview`s** on any view in `Sources/SkeinIOS/Views/`.

## Running Tests (macOS)

With Xcode installed on macOS:

```bash
cd apps/ios
xcodebuild test \
  -project Skein.xcodeproj \
  -scheme Skein \
  -destination 'platform=iOS Simulator,name=iPhone 15'
```

Or via SwiftPM against an iOS Simulator destination:

```bash
cd apps/ios
swift test --disable-sandbox
```

Note: `Package.swift` declares `platforms: [.iOS(.v17)]`, so building and running Swift/Xcode tests requires macOS with Xcode 15.4+ and the iOS 17+ SDK/Simulator.
