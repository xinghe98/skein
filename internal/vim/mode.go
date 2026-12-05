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

// MatchMode controls whether KeyEvent dispatch matches OS-translated logical
// characters or physical ANSI/HID key positions.
type MatchMode string

const (
	MatchLogical  MatchMode = "logical"
	MatchPhysical MatchMode = "physical"
)

// IsValidMode reports whether m is one of the 9 canonical modal states.
func IsValidMode(m Mode) bool {
	switch m {
	case ModeNormal, ModeInsert, ModeVisual, ModeOpPending,
		ModeCommand, ModePicker, ModeTerminal, ModeDiffNote, ModeOverlay:
		return true
	default:
		return false
	}
}

// IsValidContext reports whether ctx is one of the 11 canonical UI scopes.
func IsValidContext(ctx Context) bool {
	switch ctx {
	case CtxGlobal, CtxChat, CtxSidebar, CtxTimeline, CtxDiff,
		CtxComposer, CtxPicker, CtxCompletion, CtxApproval, CtxPTY, CtxOverlay:
		return true
	default:
		return false
	}
}

// IsValidPreset reports whether p is a supported built-in keymap preset.
func IsValidPreset(p Preset) bool {
	return p == PresetQwertyHJKL || p == PresetColemakNEUI
}

// IsValidMatchMode reports whether m is a supported key event match mode.
func IsValidMatchMode(m MatchMode) bool {
	return m == MatchLogical || m == MatchPhysical
}

// Canonical named Action IDs exposed through ActionRegistry.
const (
	ActionModeNormal   = "mode.normal"
	ActionModeInsert   = "mode.insert"
	ActionModeTerminal = "mode.terminal"

	ActionNavLeft      = "nav.left"
	ActionNavDown      = "nav.down"
	ActionNavUp        = "nav.up"
	ActionNavRight     = "nav.right"
	ActionNavDownFast  = "nav.down_fast"
	ActionNavUpFast    = "nav.up_fast"
	ActionNavLineStart = "nav.line_start"
	ActionNavLineEnd   = "nav.line_end"
	ActionNavTop       = "nav.top"
	ActionNavBottom    = "nav.bottom"

	ActionPaneLeft  = "pane.focus_left"
	ActionPaneDown  = "pane.focus_down"
	ActionPaneUp    = "pane.focus_up"
	ActionPaneRight = "pane.focus_right"

	ActionToggleSidebar    = "panel.toggle_sidebar"
	ActionToggleTerminal   = "panel.toggle_terminal"
	ActionToggleRightPanel = "panel.toggle_right_panel"

	ActionPickerOpen  = "picker.open"
	ActionCommandOpen = "command.open"

	ActionComposerSubmit  = "composer.submit"
	ActionComposerNewline = "composer.newline"
	ActionComposerQueue   = "composer.queue"
	ActionComposerSteer   = "composer.steer"
	ActionTurnStop        = "turn.stop"

	ActionSidebarViewAttention = "sidebar.view_attention"
	ActionSidebarViewProjects  = "sidebar.view_projects"
	ActionSidebarCycleView     = "sidebar.cycle_view"
	ActionJumpNextNeedsYou     = "nav.next_needs_you"

	ActionApprovalOnce    = "approval.approve_once"
	ActionApprovalSession = "approval.approve_session"
	ActionApprovalDeny    = "approval.deny"

	ActionDiffAddNote      = "diff.annotation_add"
	ActionDiffSendAllNotes = "diff.annotations_send_all"
	ActionDiffApplyHunk    = "diff.hunk_apply"
	ActionDiffRevertHunk   = "diff.hunk_revert"
	ActionDiffToggleOrder  = "diff.toggle_order"

	ActionPTYLeave = "pty.leave"

	ActionCycleTheme          = "app.cycle_theme"
	ActionToggleLocale        = "app.toggle_locale"
	ActionTogglePreset        = "app.toggle_preset"
	ActionNewThread           = "thread.new"
	ActionToggleIME           = "composer.toggle_ime"
	ActionFlashStart          = "nav.flash"
	ActionTimelineToggleFold  = "timeline.toggle_fold"
	ActionTimelineToggleTools = "timeline.toggle_tools"
	ActionToggleCommitPopover = "worktree.toggle_commit_popover"
	ActionSessionHandoff      = "session.handoff"
	ActionPlanEditToggle      = "plan.toggle_edit"
	ActionToggleInsetCards    = "ui.toggle_inset_cards"
	ActionToggleSound         = "ui.toggle_sound"
)
