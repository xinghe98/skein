// Package vim provides the zero-UI-dependency modal editing engine, action
// registry, modal text buffer, and layered keymap/preset runtime for the
// desktop client.
//
// It manages the core ActionRegistry, Mode×Context dispatch, timeoutlen chord
// disambiguation, IME state policy, modal Buffer editing/selection, built-in
// qwerty-hjkl / colemak-neui presets, TOML hot-reload, remaps/counts,
// pipelines, and lifecycle hooks. Interactive features such as Flash jump and
// which-key hints are hosted as ported plugins in top-level plugins/.
package vim

import "strings"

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

// ParseModeAlias resolves either a canonical Mode name ("NORMAL", "INSERT", ...)
// or a single-letter Neovim-style mode alias ("n", "i", "v", "o", "c", "t").
func ParseModeAlias(raw string) (Mode, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", false
	}
	if m := Mode(strings.ToUpper(trimmed)); IsValidMode(m) {
		return m, true
	}
	switch strings.ToLower(trimmed) {
	case "n":
		return ModeNormal, true
	case "i":
		return ModeInsert, true
	case "v":
		return ModeVisual, true
	case "o":
		return ModeOpPending, true
	case "c":
		return ModeCommand, true
	case "t":
		return ModeTerminal, true
	default:
		return "", false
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

	ActionPaneLeft     = "pane.focus_left"
	ActionPaneDown     = "pane.focus_down"
	ActionPaneUp       = "pane.focus_up"
	ActionPaneRight    = "pane.focus_right"
	ActionPaneTimeline = "pane.focus_timeline"
	ActionPaneComposer = "pane.focus_composer"
	ActionPaneCycle    = "pane.focus_cycle"
	ActionPanePrev     = "pane.focus_prev"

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

	ActionCompletionNext    = "completion.next"
	ActionCompletionPrev    = "completion.prev"
	ActionCompletionAccept  = "completion.accept"
	ActionCompletionDismiss = "completion.dismiss"

	ActionSidebarViewAttention   = "sidebar.view_attention"
	ActionSidebarViewProjects    = "sidebar.view_projects"
	ActionSidebarViewStatus      = "sidebar.view_status"
	ActionSidebarViewHost        = "sidebar.view_host"
	ActionSidebarViewHarness     = "sidebar.view_harness"
	ActionSidebarViewRecent      = "sidebar.view_recent"
	ActionSidebarSortUpdated     = "sidebar.sort_updated"
	ActionSidebarSortCreated     = "sidebar.sort_created"
	ActionSidebarSortManual      = "sidebar.sort_manual"
	ActionSidebarToggleGroupMenu = "sidebar.toggle_group_menu"
	ActionSidebarCycleView       = "sidebar.cycle_view"
	ActionJumpNextNeedsYou       = "nav.next_needs_you"

	ActionApprovalOnce            = "approval.approve_once"
	ActionApprovalSession         = "approval.approve_session"
	ActionApprovalDeny            = "approval.deny"
	ActionApprovalFocus           = "approval.focus"
	ActionApprovalPeekToggle      = "approval.peek_toggle"
	ActionApprovalPeekNext        = "approval.peek_next"
	ActionApprovalPeekPrev        = "approval.peek_prev"
	ActionApprovalPeekDefer       = "approval.peek_defer"
	ActionApprovalPeekJumpSession = "approval.peek_jump_session"

	ActionDiffAddNote      = "diff.annotation_add"
	ActionDiffSendAllNotes = "diff.annotations_send_all"
	ActionDiffApplyHunk    = "diff.hunk_apply"
	ActionDiffRevertHunk   = "diff.hunk_revert"
	ActionDiffToggleOrder  = "diff.toggle_order"
	ActionDiffHunkNext     = "diff.hunk_next"
	ActionDiffHunkPrev     = "diff.hunk_prev"
	ActionDiffFileNext     = "diff.file_next"
	ActionDiffFilePrev     = "diff.file_prev"

	ActionPTYLeave = "pty.leave"

	ActionCycleTheme          = "app.cycle_theme"
	ActionToggleLocale        = "app.toggle_locale"
	ActionTogglePreset        = "app.toggle_preset"
	ActionToggleVimMode       = "mode.toggle_vim"
	ActionNewThread           = "thread.new"
	ActionToggleIME           = "composer.toggle_ime"
	ActionFlashStart          = "nav.flash"
	ActionWhichKeyShow        = "whichkey.show"
	ActionShortcutsOpen       = "app.shortcuts_open"
	ActionTimelineToggleFold  = "timeline.toggle_fold"
	ActionTimelineToggleTools = "timeline.toggle_tools"
	ActionToggleCommitPopover = "worktree.toggle_commit_popover"
	ActionPlanEditToggle      = "plan.toggle_edit"
	ActionToggleInsetCards    = "ui.toggle_inset_cards"
	ActionToggleSound         = "ui.toggle_sound"

	ActionTimelineScrollDown = "timeline.scroll_down"
	ActionTimelineScrollUp   = "timeline.scroll_up"
	ActionTimelineHalfDown   = "timeline.scroll_half_down"
	ActionTimelineHalfUp     = "timeline.scroll_half_up"
	ActionTimelinePageDown   = "timeline.scroll_page_down"
	ActionTimelinePageUp     = "timeline.scroll_page_up"
	ActionTimelineCenter     = "timeline.center_view"
	ActionTimelineTopAlign   = "timeline.top_align"
	ActionTimelineBotAlign   = "timeline.bottom_align"
	ActionTimelineMsgNext    = "timeline.msg_next"
	ActionTimelineMsgPrev    = "timeline.msg_prev"
	ActionTimelineCodeNext   = "timeline.code_next"
	ActionTimelineCodePrev   = "timeline.code_prev"
	ActionTimelineYankMsg    = "timeline.yank_msg"
	ActionTimelineYankCode   = "timeline.yank_code"
	ActionTimelineVisualChar = "timeline.visual_char"
	ActionTimelineVisualLine = "timeline.visual_line"

	ActionSearchForward  = "search.forward"
	ActionSearchBackward = "search.backward"
	ActionSearchNext     = "search.next"
	ActionSearchPrev     = "search.prev"

	ActionBufInsertAfter     = "buf.insert_after"
	ActionBufInsertLineStart = "buf.insert_line_start"
	ActionBufInsertLineEnd   = "buf.insert_line_end"
	ActionBufOpenBelow       = "buf.open_below"
	ActionBufOpenAbove       = "buf.open_above"

	ActionSidebarSearch       = "sidebar.search_focus"
	ActionSidebarRename       = "sidebar.rename_thread"
	ActionSidebarToggleFold   = "sidebar.toggle_fold"
	ActionSessionSleep        = "session.sleep"
	ActionSessionToggleUnread = "session.toggle_unread"
	ActionSessionToggleMute   = "session.toggle_mute"
	ActionSessionTogglePin    = "session.toggle_pin"
	ActionSessionDelete       = "session.delete"
	ActionSessionSelect1      = "session.select_1"
	ActionSessionSelect2      = "session.select_2"
	ActionSessionSelect3      = "session.select_3"
	ActionSessionSelect4      = "session.select_4"
	ActionSessionSelect5      = "session.select_5"
	ActionSessionSelect6      = "session.select_6"
	ActionSessionSelect7      = "session.select_7"
	ActionSessionSelect8      = "session.select_8"
	ActionSessionSelect9      = "session.select_9"

	ActionRightTabNext  = "right.tab_next"
	ActionRightTabPrev  = "right.tab_prev"
	ActionRightTabDiff  = "right.tab_diff"
	ActionRightTabFiles = "right.tab_files"
	ActionRightTabPlan  = "right.tab_plan"
)

// ActionSessionSelectForSlot returns the canonical session.select_N action ID
// for 1-based sidebar shortcut slot 1..9, or "" when slot is out of range.
func ActionSessionSelectForSlot(slot int) string {
	switch slot {
	case 1:
		return ActionSessionSelect1
	case 2:
		return ActionSessionSelect2
	case 3:
		return ActionSessionSelect3
	case 4:
		return ActionSessionSelect4
	case 5:
		return ActionSessionSelect5
	case 6:
		return ActionSessionSelect6
	case 7:
		return ActionSessionSelect7
	case 8:
		return ActionSessionSelect8
	case 9:
		return ActionSessionSelect9
	default:
		return ""
	}
}

// SessionSelectSlotForAction returns the 1-based shortcut slot (1..9) for a
// canonical session.select_N action ID.
func SessionSelectSlotForAction(actionID string) (int, bool) {
	switch actionID {
	case ActionSessionSelect1:
		return 1, true
	case ActionSessionSelect2:
		return 2, true
	case ActionSessionSelect3:
		return 3, true
	case ActionSessionSelect4:
		return 4, true
	case ActionSessionSelect5:
		return 5, true
	case ActionSessionSelect6:
		return 6, true
	case ActionSessionSelect7:
		return 7, true
	case ActionSessionSelect8:
		return 8, true
	case ActionSessionSelect9:
		return 9, true
	default:
		return 0, false
	}
}
