# skein for iOS (`apps/ios`)

> **Phase 2 Reserved Target** — Native **Swift + SwiftUI** companion client for `skein`.

## Architecture & Boundaries

- **UI Layer (Swift / SwiftUI)**: Thin native iOS/iPadOS interface (`@Observable` `@MainActor` view models, `AVCaptureSession` QR pairing scanner, tactile approval banners, `SessionDigest` list, streaming Markdown view, short steer composer). Contains zero Harness orchestration or Git logic.
- **Shared Core SDK (`pkg/mobile` via `gomobile`)**: All JSON-RPC 2.0 framing, Ed25519 SHA-256 certificate fingerprint pinning (`wss://`), zero-telemetry **E2EE Relay** (`X25519-ChaCha20Poly1305`) cellular NAT traversal, and `after_seq` cursor catch-up are shared from Go (`github.com/xinghe98/skein/pkg/mobile`).
- **Wire Reference**: Shared schemas and golden fixtures live in `../../protocol/{schema/v1,fixtures}`.

## Planned Directory Layout

```text
apps/ios/
├── Package.swift                   # Or Skein.xcodeproj
├── Frameworks/
│   └── SkeinMobile.xcframework/    # Generated on macOS via gomobile bind (gitignored)
└── Sources/SkeinIOS/
    ├── SkeinApp.swift
    ├── Bridge/MobileClientStore.swift
    ├── Views/{HostListView,ThreadTimelineView,ApprovalSheet,QRScannerView}.swift
    └── Resources/Localizable.xcstrings
```

## Building the Go Mobile XCFramework (Phase 2, macOS + Xcode)

```bash
gomobile bind -target=ios,iossimulator -o apps/ios/Frameworks/SkeinMobile.xcframework ./pkg/mobile
```
