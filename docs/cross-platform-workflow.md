# Skein Cross-Platform Synchronization Workflow (2 Frontends · 4 Sync Layers)

`skein` maintains full feature and design parity across **two** UI frontends backed by a single Go core:

1. **Desktop (`apps/desktop`)** — Go + MyGo Native UI (`D3D11` / `Metal` / `OpenGL`, `CGO_ENABLED=0`)
2. **Mobile (`apps/mobile`)** — Compose Multiplatform (KMP `shared` for Android + iOS) + thin native Android host (`androidApp`) + thin native Swift iOS host & SwiftUI `ActivityKit` Dynamic Island Widget Extension (`iosApp`)

Desktop-only exemptions are strictly limited to physically isolated desktop modalities: `internal/vim`, `internal/plugin`, hardware keyboard keymaps, and local `$EDITOR` process launching.

---

## The 4 Synchronization Layers

### Layer 1 — Shared Go Logic & Presenter (`pkg/protocol` + `internal/client` + `pkg/mobile`)
Never duplicate non-trivial business or view-projection rules across Go and Kotlin/Swift. Put pure rules once in Go:
- Protocol & diff primitives: `pkg/protocol/{boundary,diff_order,patch}.go`
- State projection & presenter rules: `internal/client/presenter.go`
  - `BuildInterleavedTimeline`
  - `BuildAttentionBuckets`
  - `ValidateLinearMerge`
  - `RankWorktreeFiles`
  - `WindowPlanSteps`
  - `ComputeLiveActivityState`
- Mobile facade: `pkg/mobile/{bridge,pty,snapshot_coalescer}.go` (strictly `gomobile`-compatible scalar/string/`[]byte`/error signatures)

### Layer 2 — Single-Source Assets + Code Generators (`cmd/skein-gen`, `cmd/skein-icongen`)
Edit only the canonical source files, then run `go run ./cmd/skein-gen --write` (tokens/i18n/contract) or `go run ./cmd/skein-icongen` (app icons & mascot illustrations):

| Canonical Source | Generator | Generated / Synced Targets |
| --- | --- | --- |
| `design/tokens.json` | `cmd/skein-gen` | `apps/desktop/internal/gui/tokens_gen.go`<br>`apps/mobile/shared/src/commonMain/kotlin/.../ui/theme/SkeinTokensGen.kt`<br>`apps/mobile/iosApp/SkeinLiveActivityWidget/SkeinWidgetColorsGen.swift` |
| `locales/mobile/{en-US,zh-CN}.json` | `cmd/skein-gen` | `apps/mobile/shared/src/commonMain/kotlin/.../i18n/SkeinStringsGen.kt` |
| `pkg/mobile/*.go` (Go AST) | `cmd/skein-gen` | `protocol/mobile_contract_gen.json` |
| `design/logo/skein-master.png` | `cmd/skein-icongen` | `apps/desktop/resources/icon*.png`<br>`apps/mobile/androidApp/src/main/res/{drawable,mipmap}-*/ic_launcher*` |
| `design/mascot/*.png` | `cmd/skein-icongen` | `apps/desktop/internal/gui/mascot/{welcome,empty}.png`<br>`apps/mobile/shared/src/commonMain/composeResources/drawable/{mascot_welcome,mascot_empty}.png` |

Verify zero drift at any time with:

```powershell
go run ./cmd/skein-gen --check
go test ./cmd/skein-icongen/...
```

### Layer 3 — Machine-Enforced Parity Gates (`spec/parity-manifest.json` + `scripts/check-parity.ps1`)
Run the automated 6-gate verifier before every commit or PR:

```powershell
pwsh -NoProfile -File scripts/check-parity.ps1
# In CI / PR reviews, also enforce diff pairing against main:
pwsh -NoProfile -File scripts/check-parity.ps1 -CheckGitDiff -BaseRef main
```

Gates checked:
1. `cmd/skein-gen --check` zero generated-file drift.
2. Layer 1 Go Presenter (`6/6`) and core Pool/PTY/Peer/Pair RPC coverage in `pkg/mobile`.
3. 1:1 contract parity across `protocol/mobile_contract_gen.json` ↔ KMP `MobileBindings.kt` stub ↔ iOS `GomobileSwiftBridge.swift` (`6/6` callback interfaces, `94/94` Bridge methods).
4. `en-US` / `zh-CN` key symmetry and zero telemetry marketing copy across desktop and mobile catalogs.
5. `spec/parity-manifest.json` file-existence & feature-mapping integrity.
6. Optional `-CheckGitDiff` guard rejecting non-exempt desktop UI changes without companion mobile/shared updates.

### Layer 4 — Standard Change Playbooks

#### A. Changing a Theme Color, Spacing, Radius, or Optical Token
1. Edit `design/tokens.json`.
2. Run `go run ./cmd/skein-gen --write`.
3. Update `apps/desktop/internal/gui/{tokens,themes}.go` if desktop theme definitions consume new fields.
4. Run `go test ./cmd/skein-gen/... ./apps/desktop/internal/gui` and `.\gradlew.bat :shared:testDebugUnitTest` (WCAG 2.1 AA + 6-theme 26-token cross-target assertions run automatically).

#### B. Adding or Updating a User-Facing Feature / Protocol RPC
1. Implement daemon/protocol changes in `pkg/protocol` / `internal/daemon` / `internal/client`.
2. Export `gomobile`-safe method(s) on `pkg/mobile/bridge.go` (or `pty.go`).
3. Run `go run ./cmd/skein-gen --write` to refresh `protocol/mobile_contract_gen.json`.
4. Update:
   - Desktop UI (`apps/desktop/internal/gui/`) + `apps/desktop/locales/{en-US,zh-CN}.json`
   - Mobile KMP shared UI (`apps/mobile/shared/src/commonMain/`) + `locales/mobile/{en-US,zh-CN}.json` → re-run `go run ./cmd/skein-gen --write`
   - KMP Stub (`MobileBindings.kt`) + `GomobileBridgeClient.kt` + `IosBridgeClient.kt` + iOS `GomobileSwiftBridge.swift`
   - `spec/parity-manifest.json` if introducing a new feature area or file.
5. Run the full verification matrix:
   ```powershell
   go run ./cmd/skein-gen --check
   pwsh -NoProfile -File scripts/check-parity.ps1
   pwsh -NoProfile -File scripts/check-cross-compile.ps1
   go test -count=1 ./pkg/... ./internal/... ./cmd/... ./apps/desktop/...
   pwsh -NoProfile -File scripts/build-mobile-sdk.ps1
   cd apps/mobile; .\gradlew.bat :shared:testDebugUnitTest :androidApp:assembleDebug --no-daemon
   ```

#### C. Updating iOS Dynamic Island / Live Activity
1. Keep state derivation in `internal/client/presenter.go` (`ComputeLiveActivityState`) — never compute approval priority or plan totals inside SwiftUI views.
2. `SkeinAppViewModel` pushes `LiveActivityPayload` JSON through `LiveActivityBridge` → `SwiftLiveActivityDriver` → `ActivityKit`.
3. `SkeinLiveActivityWidget.swift` consumes **only** `SkeinWidgetPalette.forThemeId(_:)` and `SkeinWidgetTokens.*` generated from `design/tokens.json` (zero raw hex literals).
