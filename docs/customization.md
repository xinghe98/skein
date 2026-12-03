# Customizing `skein` (`~/.skein/*.toml`)

`skein` separates every interaction, theme token, layout dimension, and lifecycle reaction behind declarative TOML configuration files. UI panels never hardcode keybindings, colors, or personal navigation habits; everything flows through `internal/config`, `internal/vim.ActionRegistry`, and `themes/*.toml`.

---

## 1. Directory Layout & Live Hot-Reload (`~/.skein`)

Set `$SKEIN_HOME` to override the default configuration root (`~/.skein`):

```text
~/.skein/
├── config.toml          # Language, theme, preset, IME policy, $EDITOR, layout, daemon/relay settings
├── keymap.toml          # Mode × Context bindings, remaps, pipelines, unbind masks, match_mode, which-key
├── hooks.toml           # Lifecycle EventBus triggers → sequential ActionRegistry pipelines
├── daemon.json          # Local daemon endpoint & loopback token (0600 permissions)
└── themes/
    └── my-theme.toml    # Custom color themes appended alongside built-in palettes
```

### Live File Watcher & Atomic Snapshot Rollback

When `skeindesktop` (`apps/desktop`) runs, `mygo.WatchFiles` monitors `$SKEIN_HOME` (`config.toml`, `keymap.toml`, `hooks.toml`, and `themes/`) with automatic debouncing:

1. **Valid edits apply live** without restarting the app or dropping active sessions, worktrees, or Ghostty PTY terminals.
2. **Invalid edits never crash or corrupt state**: `internal/config` and `internal/vim` validate syntax (`BurntSushi/toml`), hex color strings, enums, and action identifiers against a candidate snapshot first. On any failure, the **previous valid snapshot remains active** and `skein` emits structured `Diagnostic` items (`File`, `Line`, `Column`, `Code`, `Message`).
3. **Non-modal Diagnostic Banner (P1-3)**: Any validation or theme parse error renders a dismissible amber banner directly beneath the chat header showing `⚠ <file>:<line>:<col> <message>`, a reminder that the previous valid snapshot was retained, **`[Open in $EDITOR +<line>]`** (invoking your configured `editor`), and **`[✕ Dismiss]`**.

---

## 2. `config.toml` Reference

All fields are optional; omitted fields inherit safe defaults:

```toml
# UI locale: "auto" | "en-US" | "zh-CN"
language = "auto"

# Built-in ("T3 Dark", "Everforest", "Gruvbox", "T3 Light") or custom theme name from themes/*.toml
theme = "T3 Dark"

# Built-in keymap preset: "qwerty-hjkl" | "colemak-neui"
preset = "qwerty-hjkl"

# Per-session IME policy: "remember" | "off_on_normal" | "always_off"
ime_mode = "remember"

# External editor command for Diagnostic [Open in $EDITOR +<line>] and Conflict Recovery
# Supports {file} and {line} placeholders; when omitted, appends "+<line> <file>" (nvim/vim style).
editor = "nvim"

[layout]
sidebar_width = 248.0
right_panel_width = 440.0
terminal_height = 210.0

# Status bar style: "minimal" | "lualine" | "hidden"
statusbar = "minimal"

# Top workspace thread tabline visibility
show_tabline = false

[daemon]
loopback_listen = "127.0.0.1:0"
wss_listen = ""          # Optional direct TLS/WSS listener (e.g. "0.0.0.0:9443")
relay_url = ""           # Optional zero-telemetry E2EE Relay (e.g. "wss://relay.example.com")
relay_auto_bind = false  # Auto-register host with relay on daemon startup

[harnesses.codex]
binary = "codex"

[harnesses.agy]
binary = "agy"           # Arguments are locked by internal/adapter to: acp --stdio --disable-telemetry
```

> **Antigravity Compliance Note:** `skein` enforces `agy acp --stdio --disable-telemetry` inside `internal/adapter`. Never pass `-p` / `--print`.

### Status Bar Styles & Tabline

- `"minimal"`: Compact left mode pill, active preset & focused context indicator, and zero-telemetry / native GPU / theme readout.
- `"lualine"`: Segmented mode pill, active host/branch badge, `preset`, focused `ctx`, active thread model & diff stats (`+add -del`), plus right telemetry/GPU/theme pill.
- `"hidden"`: Hides the bottom status bar for maximum viewport height.
- `show_tabline = true`: Displays clickable horizontal thread tabs across the top of the workspace area.

---

## 3. Custom Themes (`themes/*.toml`)

Drop any `.toml` file into `~/.skein/themes/`. Built-in themes are always available first (`T3 Dark`, `Everforest`, `Gruvbox`, `T3 Light`), followed by valid custom themes sorted by filename. Missing color keys automatically inherit sensible defaults from `T3 Dark` (when `dark = true`) or `T3 Light` (when `dark = false`).

Hex strings accept `#RRGGBB` or `#RRGGBBAA`. Invalid hex syntax or unknown TOML keys emit a line-numbered diagnostic in the P1-3 banner without interrupting your session.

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

---

## 4. Modal State Machine & Scopes

Every key chord resolves through **`Mode × Context`**, falling back to `(Mode, "global")` if no pane-specific rule exists.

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
| `mode.normal` | Return to `NORMAL` modal state | `<Esc>` |
| `mode.insert` | Enter `INSERT` mode in composer | `i` (`k` in `colemak-neui`) |
| `mode.terminal` | Focus Ghostty PTY drawer (`TERMINAL` mode) | `<Space>j` -> bottom drawer |
| `nav.left` | Navigate left / focus sidebar | `h` (`n` in `colemak-neui`) |
| `nav.down` | Next item in active pane | `j` (`e` in `colemak-neui`) |
| `nav.up` | Previous item in active pane | `k` (`u` in `colemak-neui`) |
| `nav.right` | Navigate right / focus diff or chat | `l` (`i` in `colemak-neui`) |
| `nav.down_fast` | Jump 5 items down (or `count * 5`) | `J` (`E` in `colemak-neui`) |
| `nav.up_fast` | Jump 5 items up (or `count * 5`) | `K` (`U` in `colemak-neui`) |
| `nav.line_start` | Jump to start of line or first item | `0` (`N` in `colemak-neui`) |
| `nav.line_end` | Jump to end of line or last item | `$` (`I` in `colemak-neui`) |
| `nav.top` | Jump to top item in pane/timeline | `gg` |
| `nav.bottom` | Jump to bottom item in pane/timeline | `G` |
| `nav.flash` | Start interactive Flash jump overlay | `s` |
| `pane.focus_left` | Focus sidebar pane | `<Space>h` (`<Space>n` in `colemak-neui`) |
| `pane.focus_down` | Focus bottom Ghostty PTY drawer | `<Space>j` (`<Space>e` in `colemak-neui`) |
| `pane.focus_up` | Focus center chat timeline | `<Space>k` (`<Space>u` in `colemak-neui`) |
| `pane.focus_right` | Focus right Diff / Files / Plan drawer | `<Space>l` (`<Space>i` in `colemak-neui`) |
| `panel.toggle_sidebar` | Toggle left sidebar | `tt`, `<Cmd-b>` |
| `panel.toggle_terminal` | Toggle bottom Ghostty PTY drawer | `<Space>ot`, `<Cmd-j>` |
| `panel.toggle_right_panel` | Toggle right review drawer | `<Space>gd`, `<Cmd-\>` |
| `picker.open` | Open Dual-Column Fuzzy Picker (`args.category`: `all`/`threads`/`files`/`actions`/`hosts`, case-insensitive) | `<Cmd-p>` |
| `command.open` | Open `:` command line bar | `:` (`;` in `colemak-neui`) |
| `composer.submit` | Submit composer prompt (`INSERT` mode) | `<Enter>` |
| `composer.newline` | Insert newline in composer (`INSERT` mode) | `<S-Enter>` |
| `composer.toggle_ime` | Toggle per-session IME preference | `<C-Space>` |
| `timeline.toggle_fold` | Expand/collapse Thought/WorkLog fold | `za`, `<Enter>` |
| `worktree.toggle_commit_popover` | Open/close Linear Merge commit popover | — (available for custom bind) |
| `diff.annotation_add` | Add inline note on current diff line | — |
| `diff.annotations_send_all` | Send all staged diff notes to agent | — |
| `diff.hunk_apply` | Keep/apply active diff hunk | — |
| `diff.hunk_revert` | Revert active diff hunk | — |
| `approval.approve_once` | Approve pending command once (`[y]`) | `y` |
| `approval.approve_session` | Always approve for session (`[a]`) | `a` |
| `approval.deny` | Deny pending command (`[d]`) | `d` |
| `pty.leave` | Exit Ghostty PTY `TERMINAL` mode to `NORMAL` | `<Esc><Esc>`, `<C-\><C-n>` |
| `app.cycle_theme` | Cycle built-in and custom `themes/*.toml` | `<Cmd-t>` |
| `app.toggle_locale` | Switch between `en-US` and `zh-CN` | `<Cmd-l>` |
| `app.toggle_preset` | Switch between `qwerty-hjkl` and `colemak-neui` | `<Cmd-m>` |
| `thread.new` | Create a new thread in active project | `<Cmd-n>` |
| `remote.hosts_open` | Open Remote Hosts & Zero-Telemetry Pairing modal | — |
| `editor.open` | Open active file or config in configured `$EDITOR` | — |
| `session.fork` | Fork the active session thread | — |

---

## 6. Declarative Keymaps (`keymap.toml`)

```toml
preset = "qwerty-hjkl"     # "qwerty-hjkl" | "colemak-neui"
leader = "<Space>"         # Normalized <Leader> expansion
which_key_delay_ms = 250   # Delay before bottom-right which-key hints appear
match_mode = "logical"     # "logical" (OS translated runes) | "physical" (ANSI/HID scan codes)
```

### Binding Capabilities

Each `[[bind]]` entry supports four mutually complementary mechanisms:

1. **Direct Action + Optional `args`**:
   ```toml
   [[bind]]
   mode = "NORMAL"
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

- **`which-key` (`<Space>` / `<Leader>`)**: Waiting `which_key_delay_ms` (default `250ms`) after any prefix chord pops up a bottom-right card listing immediate next keys and nested `+group` hints.
- **`Flash` (`s`)**: Press `s`, type any search prefix, and watch `skein` dim non-matching blocks (`0.38` alpha) while placing a high-contrast label badge (`[a]`, `[s]`, …) immediately **after** each matched word across the sidebar and timeline. Type the badge character to jump straight to that thread or message.
- **Command Bar (`:`)**: Built-in verbs include `:hosts`, `:pair`, `:picker`, `:files`, `:threads`, `:theme <name>`, `:locale <zh-CN|en-US>`, `:preset <name>`, `:reload`, `:q`, or any canonical `ActionID` (e.g. `:worktree.toggle_commit_popover`).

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

---

## 9. Complete Reference Preset: `xinghe98/neovim_lua` (`colemak-neui`)

For Colemak-DH (`n`/`e`/`u`/`i` home-row navigation, `k` for `INSERT`, `tt` sidebar toggle, `<Space>ot` terminal toggle, `;` command mode), use this verified starting setup:

### `~/.skein/config.toml`

```toml
language = "zh-CN"
theme = "Everforest Soft"
preset = "colemak-neui"
ime_mode = "off_on_normal"
editor = "nvim"

[layout]
sidebar_width = 256.0
right_panel_width = 460.0
terminal_height = 220.0
statusbar = "lualine"
show_tabline = true
```

### `~/.skein/keymap.toml`

```toml
preset = "colemak-neui"
leader = "<Space>"
which_key_delay_ms = 220
match_mode = "logical"

# Fast picker shortcuts mirroring Telescope/Snacks style
[[bind]]
mode = "NORMAL"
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

## 10. Lua Plugin Layer (`~/.skein/init.lua` & `plugins/*.lua`)

Beyond declarative TOML files, `skein` embeds a pure-Go, zero-CGo `gopher-lua` runtime (`internal/plugin`) for programmable keymaps, custom actions, dynamic lifecycle hooks, and lightweight local state.

### Directory Layout & Deterministic Load Order

```text
~/.skein/
├── init.lua             # Optional entrypoint loaded first on startup / hot-reload
└── plugins/
    ├── 01_maps.lua      # Auto-loaded in lexicographical filename order after init.lua
    ├── helpers.lua      # Loadable via require("helpers") (executed once & cached per VM)
    └── sub/
        └── mod.lua      # Subdirectory modules loadable via require("sub.mod")
```

- Missing `init.lua` or `plugins/` directories are completely valid: reloading an empty directory cleanly clears prior Lua actions, keymaps, and hooks without error.
- **Binding Precedence**: `builtin preset` → `keymap.toml` → `Lua plugins`. Reloading `keymap.toml` preserves active Lua plugin bindings on top, and unloading/clearing Lua scripts restores underlying TOML and preset bindings intact.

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
  - `skein.state.config()`: returns a read-only snapshot table `{ language, theme, preset, ime_mode, editor }`
- **`skein.notify(level, msg)`** & **`skein.log(msg)`**: Forward user-visible notifications/logs (`"info"`, `"warn"`, `"error"`, etc.) to the host UI callback.
- **`skein.kv.get(key)`** & **`skein.kv.set(key, value)`**: Safe VM-isolated KV store supporting `nil` (delete), booleans, numbers, strings, and non-cyclic tables; writes staged during reload roll back atomically if loading fails.
- **`skein.clock()`**: Returns monotonic wall-anchored timestamp seconds (and elapsed monotonic seconds as a second return value) without exposing `os`.

### Sandbox Boundaries & Execution Timeouts

To keep plugins deterministic, fast, and free of host-escape or CGo hazards:

- **Restricted VM**: Uses `gopher-lua` with `SkipOpenLibs: true`, opening **only** `base`, `table`, `string`, and `math` (`CallStackSize = 120`, `RegistrySize = 4096`).
- **Blocked Libraries & Globals**: `os`, `io`, `package`, `debug`, `channel`, `coroutine`, `dofile`, `loadfile`, `load`, `loadstring`, and `module` are never loaded or are explicitly stripped (`nil`).
- **Jailed `require(mod)`**: Resolves only `.lua` modules strictly inside `~/.skein/plugins/` using `filepath.Clean`, `filepath.Rel`, and `filepath.EvalSymlinks` verification—blocking `..` traversals, absolute/drive paths, circular loads, and symlinks escaping `plugins/`.
- **Execution Timeouts**: Each script executes under a `1s` load timeout (`LoadTimeout`), and every runtime action or hook callback runs under a `250ms` timeout (`CallbackTimeout`) enforced via `LState.SetContext`.

### Atomic Hot-Reload & Structured Diagnostics

Every `Reload()` builds and runs a fresh candidate VM in isolation before touching live `vim.Engine` or `ActionRegistry` state:

- **All-or-nothing commit**: Only when every script and registration succeeds does `skein` swap the active VM, update `ActionRegistry` and plugin keybindings, install the `"plugin.lua"` hook listener, close the old VM, and clear diagnostics.
- **Full rollback on error**: Any failure leaves the previous working VM, bindings, actions, hooks, and staged KV values 100% intact and emits 1-based `config.Diagnostic` entries:
  - `ERR_LUA_SYNTAX`: Lua parse/compilation error (`File`, `Line`, `Column`)
  - `ERR_LUA_RUNTIME`: Uncaught runtime error or disallowed `require`
  - `ERR_LUA_TIMEOUT`: Script or callback exceeded `LoadTimeout` / `CallbackTimeout`
  - `ERR_LUA_INVALID_API`: Invalid mode, context, target, or event in `skein.keymap.*`, `skein.action.register`, or `skein.on`
  - `ERR_LUA_IO`: Unreadable script path or symlink escaping `plugins/`
