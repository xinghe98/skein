// Package vim provides the zero-UI-dependency action registry, modal state,
// and layered keymap/preset engine shared across desktop and future clients.
//
// Wave 0 establishes the core ActionRegistry, Mode×Context dispatch, chord
// buffering, IME state policy, and built-in qwerty-hjkl / colemak-neui presets
// so UI widgets never hardcode keybindings. Wave 1D expands this package with
// TOML hot-reload, remaps/counts, pipelines, hooks, which-key, and Flash jump.
package vim

// Mode represents one of the modal interaction states.
type Mode string

const (
	ModeNormal    Mode = "NORMAL"
	ModeInsert    Mode = "INSERT"
	ModeVisual    Mode = "VISUAL"
	ModeOpPending Mode = "OP-PENDING"
	ModeCommand   Mode = "COMMAND"
	ModePicker    Mode = "PICKER"
	ModeTerminal  Mode = "TERMINAL"
	ModeDiffNote  Mode = "DIFF-NOTE"
	ModeOverlay   Mode = "OVERLAY"
)

// Context identifies the active panel/widget scope for layered key resolution.
type Context string

const (
	CtxGlobal     Context = "global"
	CtxChat       Context = "chat"
	CtxSidebar    Context = "sidebar"
	CtxTimeline   Context = "timeline"
	CtxDiff       Context = "diff"
	CtxComposer   Context = "composer"
	CtxPicker     Context = "picker"
	CtxCompletion Context = "completion"
	CtxApproval   Context = "approval"
	CtxPTY        Context = "pty"
	CtxOverlay    Context = "overlay"
)

// Preset identifies a declarative keymap preset.
type Preset string

const (
	PresetQwertyHJKL  Preset = "qwerty-hjkl"
	PresetColemakNEUI Preset = "colemak-neui"
)

// Canonical named Action IDs exposed through ActionRegistry.
const (
	ActionModeNormal   = "mode.normal"
	ActionModeInsert   = "mode.insert"
	ActionModeTerminal = "mode.terminal"

	ActionNavLeft     = "nav.left"
	ActionNavDown     = "nav.down"
	ActionNavUp       = "nav.up"
	ActionNavRight    = "nav.right"
	ActionNavDownFast = "nav.down_fast"
	ActionNavUpFast   = "nav.up_fast"

	ActionPaneLeft  = "pane.focus_left"
	ActionPaneDown  = "pane.focus_down"
	ActionPaneUp    = "pane.focus_up"
	ActionPaneRight = "pane.focus_right"

	ActionToggleSidebar    = "panel.toggle_sidebar"
	ActionToggleTerminal   = "panel.toggle_terminal"
	ActionToggleRightPanel = "panel.toggle_right_panel"

	ActionComposerSubmit  = "composer.submit"
	ActionComposerNewline = "composer.newline"

	ActionApprovalOnce    = "approval.approve_once"
	ActionApprovalSession = "approval.approve_session"
	ActionApprovalDeny    = "approval.deny"

	ActionPTYLeave = "pty.leave"

	ActionCycleTheme          = "app.cycle_theme"
	ActionToggleLocale        = "app.toggle_locale"
	ActionTogglePreset        = "app.toggle_preset"
	ActionNewThread           = "thread.new"
	ActionToggleIME           = "composer.toggle_ime"
	ActionFlashStart          = "nav.flash"
	ActionTimelineToggleFold  = "timeline.toggle_fold"
	ActionToggleCommitPopover = "worktree.toggle_commit_popover"
)
