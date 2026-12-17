# Customizing `skein` (`~/.skein/*.toml`)

`skein` separates every desktop interaction, theme token, layout dimension, and lifecycle reaction behind declarative TOML configuration files, embedded ported Neovim plugins (`plugins/`), and a sandboxed pure-Go Lua plugin runtime. Desktop UI panels never hardcode keybindings, colors, or personal navigation habits; everything flows through `internal/config`, `internal/vim.ActionRegistry`, `plugins/`, `internal/plugin`, and `themes/*.toml`.

> **Desktop-Only Modal & Plugin Isolation:** `internal/vim`, `internal/plugin`, and `plugins/` (`plugins/flash`, `plugins/which-key`) are **desktop-exclusive (`apps/desktop`)** headless packages with zero `mygo` dependencies. The unified KMP mobile companion (`apps/mobile` for Android/iOS and the `pkg/mobile` `gomobile` bridge) **permanently disables and physically isolates Vim mode, ported plugins, and Lua plugins**, using pure native touch gestures and iOS Dynamic Island while reusing only `internal/client` + `pkg/protocol` (enforced by `TestMobileStrictlyForbidsVimAndPlugin`, `scripts/check-cross-compile.ps1`, and `scripts/check-parity.ps1`).

---

## 1. Directory Layout & Live Hot-Reload (`~/.skein`)

Set `$SKEIN_HOME` to override the default configuration root (`~/.skein`):

```text
~/.skein/
├── config.toml          # Language, theme, vim_mode, preset, match_mode, submit_focus, IME policy, $EDITOR, layout, notifications, approvals, [plugins], daemon/relay
├── keymap.toml          # Mode × Context bindings, remaps, pipelines, unbind masks, timeoutlen_ms, match_mode, which-key (also written atomically by the Shortcuts Editor)
├── hooks.toml           # Lifecycle EventBus triggers → sequential ActionRegistry pipelines
├── init.lua             # Optional Lua plugin entrypoint (sandboxed gopher-lua VM)
├── daemon.json          # Local daemon endpoint & loopback token (0600 permissions)
├── plugins/
│   ├── *.lua            # Single-file user Lua plugins & require()-able sub-modules
│   └── <id>/
│       └── init.lua     # Directory-layout user plugins & clean overrides for built-in ported plugins (e.g. flash/, which-key/)
└── themes/
    └── my-theme.toml    # Custom color themes appended alongside built-in palettes
```

### Live File Watcher & Atomic Snapshot Rollback

When `skein` (`apps/desktop`) runs, `mygo.WatchFiles` monitors `$SKEIN_HOME` (`config.toml`, `keymap.toml`, `hooks.toml`, `themes/*.toml`, `init.lua`, and `plugins/**/*.lua`) with automatic debouncing:

1. **Valid edits apply live** without restarting the app or dropping active sessions, worktrees, or Ghostty PTY terminals.
2. **Invalid edits never crash or corrupt state**: `internal/config`, `internal/vim`, and `internal/plugin` validate syntax (`BurntSushi/toml` / `gopher-lua`), unknown TOML keys (`ERR_CONFIG_UNKNOWN_KEY`), hex color strings, enums, remap cycles, and action identifiers against a candidate snapshot first. On any failure, the **previous valid snapshot remains active** and `skein` emits structured `Diagnostic` items (`File`, `Line`, `Column`, `Code`, `Message`).
3. **Non-modal Diagnostic Banner (P1-3)**: Any validation or theme parse error renders a dismissible amber banner directly beneath the chat header showing `⚠ <file>:<line>:<col> <message>`, a reminder that the previous valid snapshot was retained, **`[Open in $EDITOR +<line>]`** (invoking your configured `editor`), and **`[✕ Dismiss]`**.

---

## 2. `config.toml` Reference

All fields are optional; omitted fields inherit safe defaults:

```toml
# UI locale: "auto" | "en-US" | "zh-CN"
language = "auto"

# Built-in ("Skein Dark", "Everforest", "Gruvbox", "Skein Light", "Dusk Dark", "Dusk Light") or custom themes/*.toml
theme = "Skein Dark"

# Modal Vim engine toggle: true (Vim mode) | false (Standard mode)
vim_mode = true

# Built-in keymap preset: "qwerty-hjkl" | "colemak-neui"
preset = "qwerty-hjkl"

# Key matching mode: "logical" (OS layout translated runes) | "physical" (ANSI/HID scan codes)
match_mode = "logical"

# Focus destination after submitting a prompt: "timeline" | "composer"
submit_focus = "timeline"

# Per-session IME policy: "remember" | "off_on_normal" | "always_off"
ime_mode = "remember"

# External editor command for Diagnostic [Open in $EDITOR +<line>] and Conflict Recovery
# Supports {file} and {line} placeholders; when omitted, appends "+<line> <file>" (nvim/vim style).
editor = "nvim"

# Optional default harness for new threads: "" (auto) | "codex" | "omp" | "opencode" | "agy" | "droid"
default_harness = ""

[layout]
sidebar_width = 248.0
right_panel_width = 440.0
terminal_height = 210.0

# Status bar style: "minimal" | "lualine" | "hidden"
statusbar = "minimal"

# Top workspace thread tabline visibility
show_tabline = false

# Concentric inset card shell framing sidebar, timeline, and review panels as inset cards
inset_cards = true

# Default sidebar grouping: "attention" (Needs You / Working / Ready) | "projects" (By Project)
sidebar_view = "attention"

# Right-panel Files & Diff ordering: "smart" (Core -> Config & Docs -> Tests & Generated) | "alpha" (A-Z)
diff_order = "smart"

[notifications]
# Master toggle & per-event controls for restrained pure-Go synthesized notification chimes
sound_enabled = true
sound_on_done = true
sound_on_input = true
sound_on_attention = true

[approval]
# Risk-boundary policy: "boundary" | "ask_all"
mode = "boundary"

# Auto-approve workspace-contained file edits (workspace_write) in boundary / Auto-Edit / Full-Auto sessions.
# Outside-workspace writes, network access, secrets, destructive Git/RM, and general commands ALWAYS escalate.
auto_approve_workspace_writes = true

[plugins]
# Built-in ported or user plugin IDs to disable (e.g. ["flash", "which-key"])
# Toggling switches in Settings → Shortcuts & Input → Ported & Lua Plugins updates this list live.
disabled = []

[daemon]
loopback_listen = "127.0.0.1:0"
wss_listen = ""          # Optional static TLS/WSS bind (LAN/WireGuard QR pairing auto-starts WSS without editing config.toml)
wss_public_url = ""      # Optional external/DDNS WSS URL override (e.g. "wss://home.example.net:49280/ws") for port forwarding
relay_url = ""           # Optional self-hosted yetone/alma-relay base URL (e.g. "https://relay.example.net")
relay_key = ""           # Optional relay registration key / JWT (or set SKEIN_RELAY_KEY env var)
relay_auto_bind = false  # Auto-register host with relay on daemon startup

[harnesses.codex]
binary = "codex"

[harnesses.agy]          # "agy" and "antigravity" act as mutual fallback aliases
binary = "agy"           # Arguments are locked by internal/adapter to: acp --stdio --disable-telemetry

[harnesses.droid]        # "droid" and "factory" act as mutual fallback aliases
binary = "droid"         # Launched via: droid exec --output-format acp --cwd <worktree>
```

> **Harness Aliases, Antigravity Compliance & Unknown-Key Guard:** `skein` enforces `agy acp --stdio --disable-telemetry` inside `internal/adapter` (never `-p` / `--print`), `[harnesses.agy]` / `[harnesses.antigravity]` and `[harnesses.droid]` / `[harnesses.factory]` act as mutual fallback aliases via `config.HarnessBinary`, and `default_harness` accepts `"codex"`, `"omp"`, `"opencode"`, `"agy"`, or `"droid"` (or `""` for automatic selection). Any misspelled or unknown key in `config.toml` triggers `ERR_CONFIG_UNKNOWN_KEY` with exact line numbers and preserves the previous valid snapshot.

### Status Bar, Layout & View Options (`[layout]`)

- `statusbar`:
  - `"minimal"` (default): Compact left mode pill, active context readout (`ctx: ...`), pending numeric count, and active host/connection phase on the right.
  - `"lualine"`: Segmented mode pill, active context badge, active thread branch & diff stats (`+add -del`), pending numeric count, and right host/connection phase readout.
  - `"hidden"`: Hides the bottom status bar for maximum viewport height.
- `show_tabline`: When `true`, displays clickable numbered session tabs across the top of the workspace area.
- `inset_cards` (default `true`): Enables the concentric inset-card shell framing the sidebar, main timeline, and right review panel (toggleable at runtime via `ui.toggle_inset_cards`).
- `sidebar_view` (default `"attention"`):
  - `"attention"`: Attention Triage buckets — **`Needs You`** (approvals/errors with contextual blocking subtitles), **`Working`**, and **`Ready`**.
  - `"projects"`: Groups threads hierarchically under their opened **Projects** with host capsules.
- `diff_order` (default `"smart"`):
  - `"smart"`: Surfaces **`Core Changes`** first (production code sorted by `additions + deletions` desc), then **`Config & Docs`** (`supporting`), and mutes **`Tests & Generated`** (tests, lockfiles, snapshots, `*_gen.go`, fixtures) at the bottom.
  - `"alpha"`: Deterministic alphabetical path order (`A–Z`).

### Notification Sounds (`[notifications]`)

`skein` synthesizes subtle, click-free 22050Hz 16-bit mono PCM WAV cues purely in Go (`apps/desktop/internal/gui/sound.go`, zero CGo, zero bundled audio assets) with raised-cosine attack/release envelopes:

- `sound_enabled` (default `true`): Master toggle (also toggleable via `ui.toggle_sound`).
- `sound_on_done` (default `true`): Plays `done` (gentle settling downward fourth, ~180ms) on turn completion.
- `sound_on_input` (default `true`): Plays `needs_input` (attentive rising fourth, ~190ms) when an approval or user input is needed.
- `sound_on_attention` (default `true`): Plays `attention` (low downward pair, ~210ms) on errors or blocked failures.

In headless test mode, `SoundPlayer` never touches OS audio APIs and records cues into a bounded 64-entry history for deterministic assertions.

### Risk-Boundary Approval Policy (`[approval]`)

`pkg/protocol/boundary.go` (`ClassifyApprovalBoundary`) classifies every permission request against the session's workspace root into one of 6 canonical boundaries:

| Boundary | Examples | Behavior in `mode = "boundary"` |
| :--- | :--- | :--- |
| `workspace_write` | File edits strictly inside the session worktree | Auto-approved when `auto_approve_workspace_writes = true` (or `auto_edit` / `full_auto` access mode) |
| `outside_workspace` | Paths or `cwd` escaping the workspace root | **Always escalates** to the approval tray (`Needs You`) |
| `network` | `curl`, `wget`, `ssh`, `scp`, `nc`, `http(s)://` URLs, or `ApprovalNetwork` | **Always escalates** |
| `secrets` | `.env`, `.ssh`, `id_rsa`, `id_ed25519`, `.aws`, `.npmrc`, `credentials`, `token`, `secret`, `keychain` | **Always escalates** |
| `destructive_git` | `git push --force`/`-f`, `git reset --hard`, `git rebase`, `git clean -fd`, destructive `rm -rf` | **Always escalates** |
| `command` | General shell execution requests | **Always escalates** |

Setting `mode = "ask_all"` and `auto_approve_workspace_writes = false` forces explicit interactive confirmation for every request, including workspace-contained edits.

---

## 3. Built-in & Custom Themes (`themes/*.toml`) + Design-Token Standards

### 6 Built-in Themes

Built-in themes are always registered first in canonical `BuiltinThemes()` order (`apps/desktop/internal/gui/themes.go`), followed by valid custom `~/.skein/themes/*.toml` files sorted by filename:

| Order | Theme Name | Polarity | Accent | Surface Character |
| :---: | :--- | :--- | :--- | :--- |
| 1 | `Skein Dark` (default) | Dark | `#939dff` | Deep slate studio chrome (`#0f1115` / `#181b22`) |
| 2 | `Everforest` | Dark | `#b8d094` | Soft low-fatigue forest green (`#272e33` / `#2e383c`) |
| 3 | `Gruvbox` | Dark | `#fabd2f` | Warm retro amber charcoal (`#1d2021` / `#282828`) |
| 4 | `Skein Light` | Light | `#4338ca` | Crisp cool daylight (`#f8fafc` / `#ffffff`) |
| 5 | `Dusk Dark` | Dark | `#a890c4` | Neutral near-black inset cards (`#0b0b0d` / `#121215`) with optical alpha text |
| 6 | `Dusk Light` | Light | `#6b46b5` | Crisp cool-mist sidebar (`#f7f8fa` / `#ffffff`) with optical alpha text |

Drop any `.toml` file into `~/.skein/themes/` to add custom themes. Missing color keys inherit defaults from `Skein Dark` (when `dark = true`) or `Skein Light` (when `dark = false`), and `finalizeThemeSpec` derives all semantic `SurfaceTokens` automatically.

Hex strings accept `#RGB`, `#RRGGBB`, or `#RRGGBBAA`. Invalid hex syntax or unknown TOML keys emit a line-numbered diagnostic in the P1-3 banner without interrupting your session.

### All 25 Supported Fields

```toml
name = "Nordic Smoke"
dark = true

# Core chrome & surfaces
accent        = "#88c0d0"
background    = "#2e3440"
surface       = "#3b4252"
surface_hover = "#434c5e"
border        = "#4c566a"
text          = "#eceff4"
text_muted    = "#d8dee9"
sidebar_bg    = "#272c36"
header_bg     = "#2e3440"
composer_bg   = "#3b4252"

# Mode status pills
status_normal    = "#88c0d0"
status_insert    = "#a3be8c"
status_term      = "#ebcb8b"
status_visual    = "#b48ead"
status_command   = "#d08770"
status_overlay   = "#81a1c1"
status_pill_text = "#2e3440"

# Flash jump badges (high contrast recommended)
flash_label_bg = "#ebcb8b"
flash_label_fg = "#2e3440"

# Semantic status & diff badges
badge_success  = "#a3be8c"
badge_warning  = "#ebcb8b"
badge_addition = "#a3be8c"
badge_deletion = "#e06c75"
```

### Design-Token Static Lint (AST) & WCAG 2.1 AA Standards

`apps/desktop/internal/gui` enforces visual consistency and accessibility in automated `go test` gates:

1. **Concentric Geometry & Optical Compensation (`tokens.go`)**:
   - **Concentric corners**: Nested containers compute inner radii via `NestedRadius(outer, inset) = max(0, outer - inset)` (preserving `RadiusPill = 999`), paired with `EvenInset` for equal four-edge container padding and `ControlTrayWidth(composerMaxW, step)` (`-24px` per step, `240px` floor) for stacked composer trays.
   - **Optical alpha text hierarchy**: `DeriveOpticalTextMuted` composites muted ink from primary text over surface starting at `0.66` alpha (dark) / `0.68` alpha (light) and deterministically hardens opacity upward whenever needed to guarantee `>= 4.5:1`.
   - **Light/dark irradiation compensation**: Light strokes bloom perceptually on dark backgrounds, so dark themes render slightly thinner strokes (`GlyphStrokeDark = 1.17`, active border `1.5` DIP) while light themes step up (`GlyphStrokeLight = 1.45`, active border `2.0` DIP).
2. **WCAG 2.1 AA Contrast Gate (`wcag_test.go`)**:
   - `TestBuiltinThemesMeetWCAGAAAndQRContrast` verifies `>= 4.5:1` contrast across every foreground/background surface, muted text, semantic status token (`StatusWorking`, `StatusNeedsInput`, `StatusApproval`, `StatusPlan`, `StatusDone`, `StatusFailed`, `StatusMuted`), alpha pill, banner, settings tile, and modal control in all **6 built-in themes**, plus `>= 15:1` QR foreground/background contrast (`#111318` on `#ffffff`) and a 4-module quiet zone (`ISO/IEC 18004`).
   - `TestCustomTOMLThemeTokensMeetWCAGAA` verifies that custom `themes/*.toml` palettes automatically pass WCAG 2.1 AA after `finalizeThemeSpec` token derivation.
3. **AST Design-Token Static Lint (`design_lint_test.go`)**:
   - `AuditDesignTokens` parses every non-test `apps/desktop/internal/gui/*.go` file with `go/parser` + `go/ast` and fails CI on any raw `ui.Hex(...)`, `ui.RGB(...)`, `ui.RGBA(...)`, or `ui.Oklch(...)` literal outside `themes.go`, `tokens.go`, and `qr.go` (unless explicitly annotated on that line with `// design-lint:allow`).

---

## 4. Modal State Machine, Buffer Model & Scopes

Every desktop key chord resolves through **`Mode × Context`**, falling back to `(Mode, "global")` if no pane-specific rule exists. (Mobile clients do not support Vim mode and are physically isolated from `internal/vim`.)

### Buffer-Centric Interaction Flow (`Timeline` ↔ `Composer`)

1. **`Timeline` as the Default Primary Buffer**: Desktop sessions rest in `Timeline NORMAL` (`context = "timeline"`), letting you scroll messages (`j`/`k`, `J`/`K`, `gg`/`G`), toggle `Thought` / `WorkLog` folds (`za`, `<Enter>`), jump via Flash (`s`), and handle approvals (`<Leader>ay` / `<Leader>aa` / `<Leader>ad`) with zero accidental text input.
2. **`i` Enters `Composer INSERT` Directly**: Pressing `i` (`k` in `colemak-neui`) from the `Timeline` buffer automatically focuses `ChatComposer` and enters `INSERT` mode (`context = "composer"`).
3. **Single `<Esc>` Stays in `Composer NORMAL`**: Pressing `<Esc>` once inside `Composer INSERT` transitions to **`Composer NORMAL`** (`mode = "NORMAL"`, `context = "composer"`) rather than immediately ejecting focus—so you can edit/navigate locally in the composer and press `i` again without losing cursor context. To return from `Composer NORMAL` back up to the primary `Timeline` buffer, press **`<Leader>k`** (`<Space>k`, or `<Space>u` in `colemak-neui`) or **`<C-w>k`** (`<C-w>u` in `colemak-neui`).
4. **Configurable Post-Submit Focus (`submit_focus`)**: Submitting a prompt (`<Enter>` in `Composer INSERT`) moves focus to `Timeline NORMAL` when `submit_focus = "timeline"` (default), or keeps focus in `Composer` when `submit_focus = "composer"`.

### 9 Canonical Modes

| Mode | Meaning |
| :--- | :--- |
| `NORMAL` | Default zero-IME navigation, thread switching, approvals, pane jumps, and chords |
| `INSERT` | Composer text editing (`InputMethod` unlocked according to `ime_mode`) |
| `VISUAL` | Multi-item / range selection |
| `OP-PENDING` | Operator-pending motion state |
| `COMMAND` | Bottom `:` command bar (`:hosts`, `:picker`, `:theme <name>`, `:reload`, `:preset ...`, or any Action ID) |
| `PICKER` | Dual-column fuzzy picker (`<C-p>` / `<Cmd-p>`) |
| `TERMINAL` | Embedded Ghostty PTY raw keyboard passthrough (`<Esc><Esc>` or `<C-\><C-n>` exits to `NORMAL`) |
| `DIFF-NOTE` | Inline diff review note composer |
| `OVERLAY` | Active Flash jump labels or modal dialog overlays (Note: Security Blocking Modal eats `<Esc>`) |

### 11 Canonical Contexts

`global`, `chat`, `sidebar`, `timeline`, `diff`, `composer`, `picker`, `completion`, `approval`, `pty`, `overlay`

---

## 5. `ActionRegistry` Reference (Complete Action IDs)

All actions below are exposed in `internal/vim/mode.go`, wired into `apps/desktop/internal/gui/app.go`, searchable inside the Dual-Column Fuzzy Picker (`Actions` tab), and invocable from keybindings, `pipeline` steps, hooks, or `:command`:

| Action ID | Description | Default Key(s) (`qwerty-hjkl`) |
| :--- | :--- | :--- |
| `mode.normal` | Switch to `NORMAL` mode (in `Composer INSERT`, stays in `Composer NORMAL`) | `<Esc>` |
| `mode.insert` | Focus `ChatComposer` and enter `INSERT` mode | `i` (`k` in `colemak-neui`) |
| `mode.terminal` | Focus Ghostty PTY drawer (`TERMINAL` mode) | `<Leader>j`, `<C-w>j` -> bottom drawer |
| `nav.left` | Navigate left / collapse item in active pane | `h` (`n` in `colemak-neui`) |
| `nav.down` | Next item in active buffer (`Timeline` default) | `j` (`e` in `colemak-neui`) |
| `nav.up` | Previous item in active buffer (`Timeline` default) | `k` (`u` in `colemak-neui`) |
| `nav.right` | Navigate right / expand item in active pane | `l` (`i` in `colemak-neui`) |
| `nav.down_fast` | Jump 5 items down (or `count * 5`) | `J` (`E` in `colemak-neui`) |
| `nav.up_fast` | Jump 5 items up (or `count * 5`) | `K` (`U` in `colemak-neui`) |
| `nav.line_start` | Jump to start of line or first item | `0` (`N` in `colemak-neui`) |
| `nav.line_end` | Jump to end of line or last item | `$` (`I` in `colemak-neui`) |
| `nav.top` | Jump to top item in pane/timeline | `gg` |
| `nav.bottom` | Jump to bottom item in pane/timeline | `G` |
| `nav.flash` | Start interactive Flash jump overlay (`plugins/flash`) | `s` (Layer 2 built-in plugin default) |
| `whichkey.show` | Reveal which-key popup immediately for pending prefix (`plugins/which-key`) | — (activates automatically after `delay_ms`; bindable e.g. to `<Leader>?`) |
| `nav.next_needs_you` | Jump to next thread in `Needs You` attention bucket (`NORMAL` / `global`) | `]a` |
| `pane.focus_left` | Focus sidebar pane | `<Leader>h`, `<C-w>h` (`<Leader>n`, `<C-w>n` in `colemak-neui`) |
| `pane.focus_down` | Focus composer / bottom Ghostty PTY drawer | `<Leader>j`, `<C-w>j` (`<Leader>e`, `<C-w>e` in `colemak-neui`) |
| `pane.focus_up` | Return/focus primary `Timeline` buffer (e.g. from `Composer NORMAL`) | `<Leader>k`, `<C-w>k` (`<Leader>u`, `<C-w>u` in `colemak-neui`) |
| `pane.focus_right` | Focus right Diff / Files / Plan drawer | `<Leader>l`, `<C-w>l` (`<Leader>i`, `<C-w>i` in `colemak-neui`) |
| `panel.toggle_sidebar` | Toggle left sidebar | `tt`, `<Cmd-b>` |
| `panel.toggle_terminal` | Toggle bottom Ghostty PTY drawer | `<Space>ot`, `<Cmd-j>` |
| `panel.toggle_right_panel` | Toggle right review drawer | `<Space>gd`, `<Cmd-\>` |
| `sidebar.view_attention` | Switch sidebar to Attention Triage view (`Needs You / Working / Ready`) | — (available for custom bind) |
| `sidebar.view_projects` | Switch sidebar to By Project view | — (available for custom bind) |
| `sidebar.cycle_view` | Cycle sidebar between Attention Triage and By Project views (`NORMAL` / `global`) | `<Space>sv` |
| `picker.open` | Open Dual-Column Fuzzy Picker (`args.category`: `all`/`threads`/`files`/`actions`/`hosts`, case-insensitive) | `<Cmd-p>` |
| `command.open` | Open `:` command line bar | `:` (`;` in `colemak-neui`) |
| `composer.submit` | Submit composer prompt / interrupt per active turn state (`INSERT` / `composer`) | `<Enter>` |
| `composer.newline` | Insert newline in composer (`INSERT` / `composer`) | `<S-Enter>` |
| `composer.queue` | Queue follow-up prompt into session FIFO queue (`INSERT` / `composer`) | `<Cmd-S-Enter>`, `<A-Enter>` |
| `composer.steer` | Steer active running turn mid-flight (`INSERT` / `composer`, requires `Capabilities.CanSteer`) | `<Cmd-Enter>` |
| `composer.toggle_ime` | Toggle per-session IME preference (`INSERT`) | `<C-Space>` |
| `completion.next` | Select next `@` or `/` completion candidate (`INSERT` / `completion`) | `<Tab>`, `<Down>`, `<C-n>` |
| `completion.prev` | Select previous `@` or `/` completion candidate (`INSERT` / `completion`) | `<S-Tab>`, `<Up>`, `<C-p>` |
| `completion.accept` | Confirm selected `@` or `/` completion candidate (`INSERT` / `completion`) | `<Enter>` |
| `completion.dismiss` | Dismiss `@` or `/` completion menu without leaving `INSERT` (`INSERT` / `completion`) | `<C-e>` |
| `turn.stop` | Stop / cancel active running turn (`NORMAL` / `global`) | `<Space>tx` |
| `timeline.toggle_fold` | Expand/collapse Thought fold (`NORMAL` / `timeline` & `chat`) | `za`, `<Enter>` |
| `timeline.toggle_tools` | Expand/collapse grouped tool call & subagent worklog chips (`NORMAL` / `timeline` & `chat`) | `zT` |
| `worktree.toggle_commit_popover` | Open/close Linear Merge commit popover | — (available for custom bind) |
| `diff.annotation_add` | Add inline note on current diff line | — |
| `diff.annotations_send_all` | Send all staged diff notes to agent in one batch | — |
| `diff.hunk_apply` | Keep/apply active diff hunk | — |
| `diff.hunk_revert` | Revert active diff hunk | — |
| `diff.toggle_order` | Toggle diff file ordering between Smart (`smart`) and A–Z (`alpha`) | `go` (`diff`), `<Leader>do` (`global`) |
| `plan.toggle_edit` | Toggle Shift-Left editable mode in right-panel Plan tab (`NORMAL` / `global`) | `<Leader>pe` |
| `timeline.center_view` | Center viewport on focused timeline message (`NORMAL` / `timeline`) | `zz` |
| `timeline.top_align` | Align focused timeline message to top of viewport (`NORMAL` / `timeline`) | `zt` |
| `timeline.bottom_align` | Align focused timeline message to bottom of viewport (`NORMAL` / `timeline`) | `zb` |
| `approval.approve_once` | Approve pending command once (`[y]` in `approval`) | `<Leader>ay` (`y` in `approval`) |
| `approval.approve_session` | Always approve for session (`[a]` in `approval`) | `<Leader>aa` (`a` in `approval`) |
| `approval.deny` | Deny pending command (`[d]` in `approval`) | `<Leader>ad` (`d` in `approval`) |
| `approval.focus` | Focus pending approval tray | `<Leader>ap` |
| `pty.leave` | Exit Ghostty PTY `TERMINAL` mode to `NORMAL` | `<Esc><Esc>`, `<C-\><C-n>` |
| `ui.toggle_inset_cards` | Toggle concentric inset card shell framing (`layout.inset_cards`) | — (available for custom bind) |
| `ui.toggle_sound` | Toggle synthesized notification chimes (`notifications.sound_enabled`) | — (available for custom bind) |
| `app.cycle_theme` | Cycle built-in (6) and custom `themes/*.toml` | `<Cmd-t>` |
| `app.toggle_locale` | Switch between `en-US` and `zh-CN` | `<Cmd-l>` |
| `app.toggle_preset` | Switch between `qwerty-hjkl` and `colemak-neui` | `<Cmd-m>` |
| `mode.toggle_vim` | Switch between Vim modal mode and Standard mode | — (available for custom bind) |
| `app.open_project` | Open local/remote project modal (desktop default) | `<Cmd-o>` |
| `app.settings_open` | Open/toggle in-place Settings view (desktop default) | `<Cmd-,>` |
| `app.settings_close` | Close Settings and return to workspace | — |
| `app.shortcuts_open` | Open VS Code-style Keyboard Shortcuts Editor (`Settings → Shortcuts & Input`, desktop default) | `<Cmd-S-k>` |
| `thread.new` | Create a new thread in active project | `<Cmd-n>` |
| `harness.refresh_models` | Refresh live model catalogs from connected harnesses | — |
| `remote.hosts_open` | Open Hosts & Pairing settings page | — |
| `editor.open` | Open active file or config in configured `$EDITOR` | — |

> **Note:** All default bindings for canonical workspace actions (`<Cmd-S-Enter>`, `<A-Enter>`, `<Cmd-Enter>`, `<Leader>tx`, `]a`, `<Leader>sv`, `go`, `<Leader>do`, `zT`, `<Leader>pe`) are non-conflicting and identical in both `qwerty-hjkl` and `colemak-neui` (`timeline.toggle_tools` uses `zT` while lowercase `zt` performs `timeline.top_align` alongside `zz`/`zb`); `sidebar.view_attention`, `sidebar.view_projects`, `ui.toggle_inset_cards`, `ui.toggle_sound`, `mode.toggle_vim`, and `whichkey.show` are registered unbound by default for custom bindings (via the Keyboard Shortcuts Editor, `keymap.toml`, or Lua), Picker, or `:command`. Every default binding — including Layer 2 built-in plugin defaults (`s` → `nav.flash`) and Layer 3 desktop defaults (`<Cmd-,>`, `<Cmd-o>`, `<Cmd-S-k>`) — can be remapped or suppressed via `unbind = true` in `keymap.toml` or `skein.keymap.del(...)` in Lua.

---

## 6. Declarative Keymaps (`keymap.toml`), 5-Layer Precedence & Shortcuts Editor

### 5-Layer Binding Precedence

Key bindings merge deterministically across **5 ordered layers** (lowest → highest priority; higher layers override or `unbind` lower layers on the same `(Mode, Context, Sequence)` slot):

| Layer | `BindingSource` | Origin | Notes |
| :---: | :--- | :--- | :--- |
| **L1** | `preset` | Built-in `qwerty-hjkl` or `colemak-neui` preset | Base directional motions, pane focus, timeline, diff, approval, and composer rules |
| **L2** | `builtin_plugin` | Embedded ported plugins (`plugins/<id>/init.lua`) | e.g. `plugins/flash/init.lua` binding `s` → `nav.flash` (skipped when disabled or overridden by user) |
| **L3** | `app` | Desktop application defaults (`apps/desktop`) | `<Cmd-,>` (`app.settings_open`), `<Cmd-o>` (`app.open_project`), `<Cmd-S-k>` (`app.shortcuts_open`) |
| **L4** | `toml` | `~/.skein/keymap.toml` | User declarative `[[bind]]` / `unbind = true` rules and all edits saved from the Shortcuts Editor |
| **L5** | `plugin` | User Lua scripts (`~/.skein/init.lua`, `~/.skein/plugins/**`) | Highest-priority dynamic `skein.keymap.set` / `skein.keymap.del` rules (including user overrides of built-in plugins) |

Layers **L1–L3** form the immutable default baseline (`DefaultBindings()`): unbinding a default-layer chord in the UI writes an `unbind = true` mask to **L4** (`keymap.toml`), and resetting restores L1–L3 cleanly.

### VS Code-Style Keyboard Shortcuts Editor (`Settings → Shortcuts & Input`)

Open the interactive Keyboard Shortcuts Editor via **`Settings → Shortcuts & Input`**, the direct shortcut **`<Cmd-S-k>`** (`Cmd+Shift+K` on macOS, `Ctrl+Shift+K` on Windows/Linux), or the `:` command bar (**`:shortcuts`**, **`:keymap`**, or **`:keymaps`**).

- **Available in Both Vim Mode and Standard Mode**: Works identically whether `vim_mode = true` or `vim_mode = false`, listing **every registered action** in `ActionRegistry` (both bound and unbound) with five columns: Action & Description (plus plugin/conflict badges), Keybinding pill, Scope (`Mode · Context`), Source badge, and Row Actions.
- **Filter Tabs & Smart Search Tokens**:
  - Switch between **`All`**, **`Bound`**, **`Unbound`**, **`Custom`**, and **`Conflicts`** (shown automatically when overlapping bindings exist).
  - Type smart search tokens directly into the search bar (combinable with free-text queries matching action IDs, localized descriptions, keys, scopes, sources, or plugin owners):
    - `@unbound` (alias `@unset`) — registered actions with no active keybinding
    - `@bound` — active bindings
    - `@custom` (aliases `@source:user`, `@toml`) — bindings customized in `keymap.toml` or user Lua plugins (including actions with unbound defaults)
    - `@conflict` (alias `@conflicts`) — bindings sharing an exact or prefix-overlapping sequence with another action in the same mode and overlapping context
    - `@plugin` (alias `@plugins`) — bindings or actions provided by built-in ported plugins or user Lua plugins
- **Live Key Recording & Manual Sequence Input**:
  - Click any row's keycap pill, unbound dash, **`Edit`**, **`Set`**, or **`+`** button to open the **Keybinding Recorder** modal.
  - **Live Recording** starts immediately on open and captures both single chords and multi-key sequences (auto-normalizing a leading leader key to `<Leader>` in Vim mode, and normalizing `Ctrl+key` to portable `<Cmd-...>` for Standard/global bindings on Windows/Linux). Press `<Backspace>` to pop the last chord token, `<Enter>` to save, or `<Esc>` to cancel.
  - **Manual Sequence Input**: Click into the sequence field to edit any chord string directly (e.g. `<Leader>pf`, `<C-w>k`, `<Cmd-S-k>`), and pick the target **Mode** (`NORMAL`, `INSERT`, `Both (NORMAL + INSERT)`, `VISUAL`, `TERMINAL`, `OVERLAY`) and **Context** (`global`, `timeline`, `composer`, `sidebar`, `diff`, `approval`, `pty`, `overlay`).
- **Real-Time Conflict Detection**: Evaluates exact and prefix overlaps (`vim.Engine.FindConflicts`) across the selected mode(s) and overlapping contexts as you record or edit, surfacing an inline `⚠` conflict banner before saving and a `!` tooltip badge on conflicting rows.
- **`+` Additional Binding, Unbind & Reset**:
  - **`+`**: Add an extra chord binding to an already-bound action without replacing its existing shortcut.
  - **Unbind / Remove**: Removing a custom `keymap.toml` entry deletes that `[[bind]]` block; removing a default-layer binding (L1–L3) writes an `unbind = true` mask to `keymap.toml`.
  - **Reset / Reset All**: Per-action **`Reset`** removes that action's custom binds and default-slot unbind masks from `keymap.toml`; **`Reset All`** strips all `[[bind]]` overrides while preserving top-level header fields (`preset`, `leader`, `match_mode`, `timeoutlen_ms`, `which_key_delay_ms`) and comments.
- **Atomic Comment-Preserving Writeback**: Every UI change patches `~/.skein/keymap.toml` in place (preserving your hand-written comments and unrelated rules), dry-run validates the candidate TOML in an isolated `vim.Engine`, writes atomically via temp file + rename, and hot-reloads live. If `keymap.toml` currently has a syntax diagnostic, UI edits refuse to overwrite it until you fix the error via **`Open keymap.toml`** (`$EDITOR`).

### `keymap.toml` Format Reference

```toml
preset = "qwerty-hjkl"     # "qwerty-hjkl" | "colemak-neui"
leader = "<Space>"         # Normalized <Leader> expansion
which_key_delay_ms = 250   # Delay before bottom-right which-key hints appear (overrides plugins/which-key delay_ms)
timeoutlen_ms = 500        # Multi-key chord sequence timeout in milliseconds
match_mode = "logical"     # "logical" (OS translated runes) | "physical" (ANSI/HID scan codes)
```

### Mode Names & Short Aliases

In `[[bind]]` rules (and `[hook.filter]`), `mode` accepts either **Neovim-style short aliases** (`"n"` → `NORMAL`, `"i"` → `INSERT`, `"v"` → `VISUAL`, `"t"` → `TERMINAL`, `"c"` → `COMMAND`, `"o"` → `OP-PENDING`) or any of the 9 canonical mode names (`NORMAL`, `INSERT`, `VISUAL`, `OP-PENDING`, `COMMAND`, `PICKER`, `TERMINAL`, `DIFF-NOTE`, `OVERLAY`).

### Binding Capabilities

Each `[[bind]]` entry supports four mutually complementary mechanisms:

1. **Direct Action + Optional `args`**:
   ```toml
   [[bind]]
   mode = "n"
   context = "global"
   keys = "<Leader>pf"
   action = "picker.open"
   desc = "Fuzzy pick files"
   args = { category = "files" }
   ```

2. **`noremap` (Default) vs Recursive `remap`**:
   - By default (`remap = false`), `rhs` expands against the **canonical `qwerty-hjkl` base table**, never against other user remaps — preventing infinite loops when swapping keys (`n`/`e`/`u`/`i`).
   - Set `remap = true` explicitly when you want RHS expansion to chain through user bindings (guarded at `maxRemapDepth = 16`).
   ```toml
   [[bind]]
   mode = "NORMAL"
   context = "global"
   keys = "H"
   rhs = "0"
   remap = false
   desc = "Line start"
   ```

3. **Numeric Counts**:
   In `NORMAL`, `VISUAL`, and `OP-PENDING`, typing digits (`5j`, `12e`, `3G`) accumulates `count` before motion/fast-motion actions.

4. **Sequential Action Pipelines (`[[bind.pipeline]]`)**:
   Chain multiple actions atomically on a single chord:
   ```toml
   [[bind]]
   mode = "NORMAL"
   context = "global"
   keys = "<Leader>qr"
   desc = "Add diff note and open diff review"
   [[bind.pipeline]]
   action = "diff.annotation_add"
   [[bind.pipeline]]
   action = "pane.focus_right"
   ```

5. **Unbind Masks (`unbind = true`)**:
   Suppress an inherited preset chord in a mode/context without affecting other rules:
   ```toml
   [[bind]]
   mode = "NORMAL"
   context = "global"
   keys = "<Leader>gd"
   unbind = true
   ```

### Interactive Overlays & `:command` Bar

- **`which-key` (`plugins/which-key`)**: Waiting `which_key_delay_ms` (default `250ms`) after any prefix chord (such as `<Space>` / `<Leader>`, `<C-w>`, `z`, `[`, `]`) pops up a bottom-right card listing immediate next keys and nested `+group` hints. You can also bind the `whichkey.show` action (e.g. to `<Leader>?`) to reveal the popup immediately.
- **`Flash` (`plugins/flash`, default `s`)**: Press `s`, type any search prefix, and watch `skein` dim non-matching blocks (`0.38` alpha) while placing a high-contrast label badge (`[a]`, `[s]`, …) immediately **after** each matched word across the sidebar, timeline, and Files tree. Type the badge character to jump straight to that thread, message, or file.
- **Command Bar (`:`)**: Built-in verbs include `:settings`, `:shortcuts` / `:keymap` / `:keymaps`, `:hosts`, `:pair`, `:open`, `:picker`, `:files`, `:threads`, `:theme <name>`, `:locale <zh-CN|en-US>`, `:preset <name>`, `:reload`, `:q`, or any canonical `ActionID` (e.g. `:worktree.toggle_commit_popover`, `:whichkey.show`).

---

## 7. Lifecycle EventBus (`hooks.toml`)

`hooks.toml` reacts automatically to 6 lifecycle events:

- `SessionCreated`
- `TurnStarted`
- `TurnCompleted`
- `ApprovalRequested`
- `DiffUpdated`
- `ModeChanged`

Each `[[hook]]` matches an optional `[hook.filter]` (`context`, `mode`, `harness`, where `""` or `"*"` acts as a wildcard) and runs a `[[hook.pipeline]]` (with recursion depth guarded at `maxHookDepth = 8`):

```toml
[[hook]]
event = "DiffUpdated"
[hook.filter]
context = "*"
mode = "NORMAL"
[[hook.pipeline]]
action = "panel.toggle_right_panel"
```

---

## 8. IME Policy & ASCII Guard

- **`ime_mode = "remember"` (default)**: Remembers per-thread `INSERT`-mode IME preference (`<C-Space>` toggles `IME: ON` / `IME: OFF`), while returning to `NORMAL` cleanly suppresses CJK composition so modal single-key shortcuts never pop an IME candidate box.
- **`ime_mode = "off_on_normal"`**: Automatically forces per-session IME state off whenever leaving `INSERT` -> `NORMAL`.
- **`ime_mode = "always_off"`**: Keeps composition suppressed unless toggled manually.
- **ASCII Guard (`@` / `/`)**: Typing `@` (file mention) or `/` (slash command) inside the composer pauses active IME composition cleanly via `ComposeAsciiGuard()` so mention/command tokens never break on full-width punctuation (`＠` / `、`).
- **Tier-0 CJK Regression Gate**: CJK IME preedit/commit stability, `<C-Space>` per-session memory, and multi-byte text selection/newline handling are maintained as Tier-0 desktop regression gates.

---

## 9. Complete Reference Preset: `xinghe98/neovim_lua` (`colemak-neui`)

For Colemak-DH (`n`/`e`/`u`/`i` home-row navigation, `k` for `INSERT`, `tt` sidebar toggle, `<Space>ot` terminal toggle, `;` command mode), use this verified starting setup:

### `~/.skein/config.toml`

```toml
language = "zh-CN"
theme = "Everforest Soft"
preset = "colemak-neui"
match_mode = "logical"
submit_focus = "timeline"
ime_mode = "off_on_normal"
editor = "nvim"

[layout]
sidebar_width = 256.0
right_panel_width = 460.0
terminal_height = 220.0
statusbar = "lualine"
show_tabline = true
inset_cards = true
sidebar_view = "attention"
diff_order = "smart"

[notifications]
sound_enabled = true
sound_on_done = true
sound_on_input = true
sound_on_attention = true

[approval]
mode = "boundary"
auto_approve_workspace_writes = true
```

### `~/.skein/keymap.toml`

```toml
preset = "colemak-neui"
leader = "<Space>"
which_key_delay_ms = 220
timeoutlen_ms = 500
match_mode = "logical"

# Fast picker shortcuts mirroring Telescope/Snacks style (short mode alias "n" = NORMAL)
[[bind]]
mode = "n"
context = "global"
keys = "<Leader>ff"
action = "picker.open"
desc = "Pick files & diffs"
args = { category = "files" }

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>ft"
action = "picker.open"
desc = "Pick threads"
args = { category = "threads" }

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>fa"
action = "picker.open"
desc = "Pick actions"
args = { category = "actions" }

# Commit popover on <Leader>cm
[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>cm"
action = "worktree.toggle_commit_popover"
desc = "Linear merge worktree"

# Inline diff hunk keep/revert in review panel
[[bind]]
mode = "NORMAL"
context = "diff"
keys = "<Leader>ga"
action = "diff.hunk_apply"
desc = "Keep active diff hunk"

[[bind]]
mode = "NORMAL"
context = "diff"
keys = "<Leader>gr"
action = "diff.hunk_revert"
desc = "Revert active diff hunk"

[[bind]]
mode = "NORMAL"
context = "diff"
keys = "gn"
action = "diff.annotation_add"
desc = "Add inline review note"

# Clear search / return focus cleanly from anywhere
[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>nh"
action = "mode.normal"
desc = "Refocus root normal state"
```

### `~/.skein/hooks.toml`

```toml
# Open bottom terminal focus hint when an approval arrives while on chat
[[hook]]
event = "ApprovalRequested"
[hook.filter]
context = "composer"
mode = "INSERT"
[[hook.pipeline]]
action = "mode.normal"
```

### `~/.skein/themes/everforest-soft.toml`

```toml
name = "Everforest Soft"
dark = true
accent = "#a7c080"
background = "#293136"
surface = "#333c43"
surface_hover = "#3a464c"
border = "#4f585e"
text = "#d3c6aa"
text_muted = "#9da9a0"
sidebar_bg = "#232a2e"
header_bg = "#2d353b"
composer_bg = "#333c43"
status_normal = "#a7c080"
status_insert = "#7fbbb3"
status_term = "#dbbc7f"
status_visual = "#d699b6"
status_command = "#e69875"
status_overlay = "#83c092"
status_pill_text = "#232a2e"
flash_label_bg = "#e69875"
flash_label_fg = "#232a2e"
badge_success = "#a7c080"
badge_warning = "#dbbc7f"
badge_addition = "#a7c080"
badge_deletion = "#f28b8d"
```

---

## 10. Ported Plugins (`plugins/`) & Lua Plugin Layer (`~/.skein/init.lua` & `plugins/`)

Beyond declarative TOML files, `skein` ships embedded ported Neovim plugins in the top-level `plugins/` directory and embeds a pure-Go, zero-CGo `gopher-lua` runtime (`internal/plugin`) for programmable keymaps, custom actions, dynamic lifecycle hooks, and lightweight local state.

### Built-in Ported Plugins Directory (`plugins/`)

Built-in ported plugins live in repo top-level `plugins/<id>/`, have zero `mygo` dependencies (audited by `scripts/check-cross-compile.ps1`), are physically isolated from mobile (`pkg/mobile` and `apps/mobile`), and are embedded into the desktop binary via `//go:embed` (`plugins/plugins.go`):

```text
plugins/
├── plugins.go               # //go:embed loader, Manifest parser, BuiltinPlugins() / LookupBuiltin()
├── flash/                   # Ported from folke/flash.nvim
│   ├── plugin.toml          # Bilingual manifest (id = "flash", provides_actions = ["nav.flash"])
│   ├── init.lua             # Default skein.flash.configure(...) + Layer 2 binding: s → nav.flash
│   └── flash.go             # Headless smartcase matcher, continuation-safe labeler & overlay Runtime
└── which-key/               # Ported from folke/which-key.nvim
    ├── plugin.toml          # Bilingual manifest (id = "which-key", provides_actions = ["whichkey.show"])
    ├── init.lua             # Default skein.whichkey.configure({ delay_ms = 250, groups = { ... } })
    └── whichkey.go          # Headless pending prefix hint engine, group resolver & keep-alive Runtime
```

- **`plugins/flash/`** (ported from `folke/flash.nvim`):
  - Configures `skein.flash.configure({ labels_qwerty, labels_colemak, smartcase })` and registers the Layer 2 (`builtin_plugin`) default binding `s` → `nav.flash` in `NORMAL` / `global`.
  - Preserves the `flash.nvim` continuation-character invariant so jump labels never collide with characters immediately following any match.
- **`plugins/which-key/`** (ported from `folke/which-key.nvim`):
  - Configures `skein.whichkey.configure({ delay_ms, groups })` with `delay_ms = 250` and 9 semantic prefix groups (`<Leader>a`, `<Leader>g`, `<Leader>o`, `<Leader>p`, `[`, `]`, `z`, `y`, `<C-w>`).
  - Provides the `whichkey.show` action (the popup appears automatically after `delay_ms` on any incomplete prefix, and `whichkey.show` can be bound manually—for example to `<Leader>?`—via the Shortcuts Editor, `keymap.toml`, or a `~/.skein/plugins/which-key/init.lua` override).

### User Plugins Directory Layout, Overrides & Enablement

User scripts in `~/.skein/` support **both directory layout and single-file layout**:

```text
~/.skein/
├── init.lua                 # Optional entrypoint loaded first among user scripts (Layer 5)
└── plugins/
    ├── flash/
    │   └── init.lua         # Clean user override for embedded built-in `flash` plugin
    ├── which-key/
    │   └── init.lua         # Clean user override for embedded built-in `which-key` plugin
    ├── my-tool/
    │   ├── init.lua         # Directory-layout user plugin (supports require("my-tool.helper"))
    │   └── helper.lua
    ├── 01_maps.lua          # Single-file user plugin (auto-loaded in deterministic ID order)
    └── helpers.lua          # Loadable via require("helpers") (executed once & cached per VM)
```

- **Overriding a Built-in Ported Plugin**:
  - Drop `~/.skein/plugins/flash/init.lua` (or `~/.skein/plugins/which-key/init.lua`), or click **`Customize`** next to any built-in plugin in **`Settings → Shortcuts & Input → Ported & Lua Plugins`**. Clicking **`Customize`** seeds `~/.skein/plugins/<id>/init.lua` with the embedded script (never overwriting an existing file) and opens it in `$EDITOR`.
  - When a user override exists for a built-in plugin ID, `skein` skips the embedded Layer 2 script, marks the plugin **`Overridden`** in Settings, and runs your override script cleanly in Layer 5 (`plugin`). Deleting the override file restores the embedded built-in default on hot-reload.
- **Enabling & Disabling Plugins (`config.toml` `[plugins]`)**:
  - Toggle any built-in ported or user plugin live via the switch in **`Settings → Shortcuts & Input → Ported & Lua Plugins`**, or edit `~/.skein/config.toml` directly:
    ```toml
    [plugins]
    disabled = ["flash", "which-key"]
    ```
  - Disabling a built-in plugin turns off its runtime (`flashRuntime` / `whichKeyRuntime`) and omits its Layer 2 keybindings cleanly without editing `keymap.toml`.
- **Deterministic Load Order & 5-Layer Precedence**:
  1. Enabled, non-overridden embedded built-in plugins (`plugins/<id>/init.lua`) run in sorted ID order, contributing **L2 (`builtin_plugin`)** bindings.
  2. `~/.skein/init.lua` runs next, followed by discovered user plugins (`~/.skein/plugins/*.lua` and `~/.skein/plugins/<id>/init.lua`) in deterministic case-insensitive ID order, contributing **L5 (`plugin`)** bindings.
  - Missing `init.lua` or `~/.skein/plugins/` directories are completely valid: reloading an empty user directory keeps enabled built-in ported plugins active while clearing prior user Lua actions, keymaps, and hooks without error.
  - **5-Layer Binding Precedence**: `Preset` (**L1**) < `Built-in Ported Plugin` (**L2**) < `App Defaults` (**L3**) < `keymap.toml` (**L4**) < `User Lua Plugin` (**L5**). Reloading `keymap.toml` preserves active L5 user Lua bindings on top, and unloading/clearing user Lua scripts restores L1–L4 bindings intact.

### `skein.*` API Reference

#### 1. Keymaps (`skein.keymap`)

- **`skein.keymap.set(modeOrModes, keys, target, opts)`**:
  - `modeOrModes`: a single string or 1-based array of strings. Supports short aliases (`"n"` → `NORMAL`, `"i"` → `INSERT`, `"v"` → `VISUAL`, `"t"` → `TERMINAL`, `"c"` → `COMMAND`, `"o"` → `OP-PENDING`) and all 9 canonical mode names (`NORMAL`, `INSERT`, `VISUAL`, `OP-PENDING`, `COMMAND`, `PICKER`, `TERMINAL`, `DIFF-NOTE`, `OVERLAY`).
  - `keys`: non-empty chord sequence (`"<Leader>pf"`, `"tt"`, `"<C-Space>"`, etc.).
  - `target`:
    - **Lua function**: `function(args) ... end` — synthesizes a `lua.keymap.<n>` action in `ActionRegistry` (`args` receives `count` plus any `opts.args`). Return `false, "reason"` or call `error(...)` to report failure.
    - **String**: Action ID by default (e.g. `"picker.open"`), or key-to-key RHS macro when `opts.rhs == true` or `opts.remap ~= nil` (`remap = false` is `noremap` against the canonical `qwerty-hjkl` table; `remap = true` chains through active bindings).
    - **Pipeline array**: `{{ action = "...", args = { ... } }, ...}`.
  - `opts` (optional table): `context` (default `"global"`, validated against the 11 canonical contexts), `desc`, `args` (string/number/boolean map), `rhs` (boolean), `remap` (boolean).
- **`skein.keymap.del(modeOrModes, keys, opts)`**:
  - Unbinds `(mode, context, keys)` across one or more modes (`opts.context` defaults to `"global"`).

```lua
-- Lua callback keymap in the diff pane
skein.keymap.set("n", "<Leader>rn", function(args)
  skein.notify("info", "Reviewing with count=" .. (args.count or "1"))
end, { context = "diff", desc = "Notify diff review" })

-- Multi-mode noremap macro
skein.keymap.set({ "n", "v" }, "H", "0", { remap = false, desc = "Line start" })

-- Multi-step ActionRegistry pipeline
skein.keymap.set("n", "<Leader>qr", {
  { action = "diff.annotation_add" },
  { action = "pane.focus_right" },
}, { desc = "Annotate & focus diff" })
```

#### 2. Actions (`skein.action`)

- **`skein.action.register(id, desc, fn)`**: Registers a named action into `vim.ActionRegistry` (searchable in Picker / `:command` and usable from TOML or Lua bindings).
- **`skein.action.exec(id, argsTable)`**: Synchronously invokes any Go or Lua action by ID; returns `true` on success or `false, errMsg` on failure. Same-goroutine re-entrant loops (`Lua -> skein.action.exec -> Engine.SetMode -> ModeChanged -> Lua`) execute safely without deadlocking via a pure-Go goroutine-aware re-entrant lock.

#### 3. Lifecycle Hooks (`skein.on` / `skein.autocmd`)

- **`skein.on(event, [filter], fn)`** (aliased as **`skein.autocmd`**):
  - Subscribes to the 6 canonical lifecycle events: `SessionCreated`, `TurnStarted`, `TurnCompleted`, `ApprovalRequested`, `DiffUpdated`, `ModeChanged`.
  - Optional `filter`: `{ context = "...", mode = "...", harness = "..." }` (`""` or `"*"` acts as a wildcard; `mode` accepts both short aliases and canonical names).
  - Callback receives `{ event, mode, context, harness, ...meta }`. Guarded by the shared `maxHookDepth = 8` recursion cap.

```lua
skein.on("ApprovalRequested", { context = "chat", harness = "codex" }, function(ev)
  skein.notify("warn", "Approval requested for " .. ev.harness)
end)
```

#### 4. State, Notifications, KV Store & Clock

- **`skein.state`**:
  - `skein.state.mode()`, `skein.state.context()`, `skein.state.preset()`, `skein.state.leader()`
  - `skein.state.config()`: returns a read-only snapshot table `{ language, theme, preset, match_mode, submit_focus, ime_mode, editor }`
  - `skein.state.workspace()`: returns a read-only snapshot table copy of the active desktop workspace context (such as active session ID, focused/open pane names, composer non-empty draft state, and worktree metadata; returns `{}` when no workspace snapshot callback is attached)
- **`skein.notify(level, msg)`** & **`skein.log(msg)`**: Forward user-visible notifications/logs (`"info"`, `"warn"`, `"error"`, etc.) to the host UI callback.
- **`skein.kv.get(key)`** & **`skein.kv.set(key, value)`**: Safe VM-isolated KV store supporting `nil` (delete), booleans, numbers, strings, and non-cyclic tables; writes staged during reload roll back atomically if loading fails.
- **`skein.clock()`**: Returns monotonic wall-anchored timestamp seconds (and elapsed monotonic seconds as a second return value) without exposing `os`.

#### 5. Ported Plugin Configuration (`skein.flash` & `skein.whichkey`)

- **`skein.flash.configure(opts)`**:
  - `labels_qwerty` (string): home-row-first label alphabet used under `qwerty-hjkl` (default `"asdfghjklqwertyuiopzxcvbnm"`).
  - `labels_colemak` (string): home-row-first label alphabet used under `colemak-neui` (default `"arstdhneioqwfpgjluyzxcvbkm"`).
  - `smartcase` (boolean): case-insensitive search until an uppercase rune is typed (default `true`).
  - Unknown keys fail validation with `ERR_LUA_INVALID_API` and roll back atomically.
- **`skein.whichkey.configure(opts)`**:
  - `delay_ms` (non-negative integer): hold delay in milliseconds before the popup appears (default `250`; an explicit `which_key_delay_ms` in `keymap.toml` takes precedence).
  - `groups` (table): maps prefix chord strings (e.g. `"<Leader>a"`, `"<C-w>"`, `"z"`) to either a display string (`"+git"`) or `{ id = "...", label = "..." }`.

```lua
-- Example ~/.skein/plugins/flash/init.lua override
skein.flash.configure({
  labels_qwerty = "asdfghjklqwertyuiopzxcvbnm",
  labels_colemak = "arstdhneioqwfpgjluyzxcvbkm",
  smartcase = true,
})
skein.keymap.set("n", "f", "nav.flash", { context = "global", desc = "Flash jump" })

-- Example ~/.skein/plugins/which-key/init.lua override
skein.whichkey.configure({
  delay_ms = 180,
  groups = {
    ["<Leader>g"] = { id = "diff", label = "+git/diff" },
    ["<Leader>f"] = "+find",
  },
})
skein.keymap.set("n", "<Leader>?", "whichkey.show", { context = "global", desc = "Show which-key popup" })
```

### Sandbox Boundaries & Execution Timeouts

To keep plugins deterministic, fast, and free of host-escape or CGo hazards:

- **Restricted VM**: Uses `gopher-lua` with `SkipOpenLibs: true`, opening **only** `base`, `table`, `string`, and `math` (`CallStackSize = 120`, `RegistrySize = 4096`).
- **Blocked Libraries & Globals**: `os`, `io`, `package`, `debug`, `channel`, `coroutine`, `dofile`, `loadfile`, `load`, `loadstring`, and `module` are never loaded or are explicitly stripped (`nil`).
- **Jailed `require(mod)`**: Resolves `.lua` files (`<mod>.lua`) or directory modules (`<mod>/init.lua`) strictly inside `~/.skein/plugins/` using `filepath.Clean`, `filepath.Rel`, and `filepath.EvalSymlinks` verification—blocking `..` traversals, absolute/drive paths, circular loads, and symlinks escaping `plugins/`.
- **Execution Timeouts**: Each script executes under a `1s` load timeout (`LoadTimeout`), and every runtime action or hook callback runs under a `250ms` timeout (`CallbackTimeout`) enforced via `LState.SetContext`.

### Atomic Hot-Reload & Structured Diagnostics

Every `Reload()` builds and runs a fresh candidate VM in isolation before touching live `vim.Engine` or `ActionRegistry` state:

- **All-or-nothing commit**: Only when every script and registration succeeds does `skein` swap the active VM, update `ActionRegistry` and plugin keybindings, install the `"plugin.lua"` hook listener, close the old VM, and clear diagnostics.
- **Full rollback on error**: Any failure leaves the previous working VM, bindings, actions, hooks, and staged KV values 100% intact and emits 1-based `config.Diagnostic` entries:
  - `ERR_LUA_SYNTAX`: Lua parse/compilation error (`File`, `Line`, `Column`)
  - `ERR_LUA_RUNTIME`: Uncaught runtime error or disallowed `require`
  - `ERR_LUA_TIMEOUT`: Script or callback exceeded `LoadTimeout` / `CallbackTimeout`
  - `ERR_LUA_INVALID_API`: Invalid mode, context, target, event, or `remap = true` self/mutual keymap cycle in `skein.keymap.*`, `skein.action.register`, or `skein.on`
  - `ERR_LUA_IO`: Unreadable script path or symlink escaping `plugins/`
