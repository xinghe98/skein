package vim

// ActionStep represents a single step inside a sequential action pipeline.
type ActionStep struct {
	Action string            `toml:"action"`
	Args   map[string]string `toml:"args"`
}

// BindingRule declares a Mode × Context key sequence mapping to a direct ActionID,
// a multi-step Pipeline, a key-to-key RHS sequence (noremap by default, or remap),
// or an explicit Unbind mask.
type BindingRule struct {
	Mode        Mode
	Context     Context
	Sequence    string
	ActionID    string
	Args        map[string]string
	Pipeline    []ActionStep
	RHS         string
	Remap       bool
	Unbind      bool
	Description string
}

// BuiltinBaseCanonicalRules returns the canonical qwerty-hjkl base key table
// used both for PresetQwertyHJKL and as the immutable resolution target when
// expanding noremap (Remap == false) RHS key sequences.
func BuiltinBaseCanonicalRules() []BindingRule {
	return BuiltinPresetRules(PresetQwertyHJKL)
}

// BuiltinPresetRules returns the declarative rule table for qwerty-hjkl or colemak-neui.
// Colemak-NEUI mirrors xinghe98/neovim_lua:
//   - n/e/u/i directional motion, E/U fast 5-step vertical motion, N/I line bounds
//   - k enters INSERT mode (replacing i, since i is right-motion)
//   - <Space>n/e/u/i focuses panes, tt toggles sidebar, <Space>ot toggles terminal
func BuiltinPresetRules(p Preset) []BindingRule {
	common := []BindingRule{
		// Composer INSERT mode bindings (never hardcoded in UI widgets)
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Enter>", ActionID: ActionComposerSubmit, Description: "Submit prompt"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<S-Enter>", ActionID: ActionComposerNewline, Description: "Insert newline"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Cmd-S-Enter>", ActionID: ActionComposerQueue, Description: "Queue follow-up message"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<A-Enter>", ActionID: ActionComposerQueue, Description: "Queue follow-up message"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Cmd-Enter>", ActionID: ActionComposerSteer, Description: "Steer active turn"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<C-Space>", ActionID: ActionToggleIME, Description: "Toggle IME"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<C-Space>", ActionID: ActionToggleIME, Description: "Toggle IME"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},

		// Active turn control
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>tx", ActionID: ActionTurnStop, Description: "Stop active turn"},

		// Modal exit bindings across transient/selection modes
		{Mode: ModePicker, Context: CtxSidebar, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModePicker, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeDiffNote, Context: CtxDiff, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeDiffNote, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeCommand, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeOverlay, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},

		// Terminal PTY escape chords (<Esc><Esc> or <C-\><C-n> -> NORMAL)
		{Mode: ModeTerminal, Context: CtxPTY, Sequence: "<Esc><Esc>", ActionID: ActionPTYLeave, Description: "Leave terminal input"},
		{Mode: ModeTerminal, Context: CtxGlobal, Sequence: "<Esc><Esc>", ActionID: ActionPTYLeave, Description: "Leave terminal input"},
		{Mode: ModeTerminal, Context: CtxPTY, Sequence: "<C-\\><C-n>", ActionID: ActionPTYLeave, Description: "Leave terminal input"},
		{Mode: ModeTerminal, Context: CtxGlobal, Sequence: "<C-\\><C-n>", ActionID: ActionPTYLeave, Description: "Leave terminal input"},

		// Timeline fold & Flash jump
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "za", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "za", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "zT", ActionID: ActionTimelineToggleTools, Description: "Toggle tool/worklog fold"},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "zT", ActionID: ActionTimelineToggleTools, Description: "Toggle tool/worklog fold"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<Enter>", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "<Enter>", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "s", ActionID: ActionFlashStart, Description: "Flash jump"},

		// Attention triage, diff ordering, session handoff, and editable plan mode
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "]a", ActionID: ActionJumpNextNeedsYou, Description: "Jump to next thread needing attention"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>sv", ActionID: ActionSidebarCycleView, Description: "Cycle sidebar attention/project view"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "go", ActionID: ActionDiffToggleOrder, Description: "Toggle smart/alphabetical diff order"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>do", ActionID: ActionDiffToggleOrder, Description: "Toggle smart/alphabetical diff order"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>sh", ActionID: ActionSessionHandoff, Description: "Goal-directed session handoff"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>pe", ActionID: ActionPlanEditToggle, Description: "Toggle editable plan mode"},

		// Canonical line, document, and command motions across NORMAL / VISUAL / OP-PENDING
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "0", ActionID: ActionNavLineStart, Description: "Start of line"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "0", ActionID: ActionNavLineStart, Description: "Start of line"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "0", ActionID: ActionNavLineStart, Description: "Start of line"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "$", ActionID: ActionNavLineEnd, Description: "End of line"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "$", ActionID: ActionNavLineEnd, Description: "End of line"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "$", ActionID: ActionNavLineEnd, Description: "End of line"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "gg", ActionID: ActionNavTop, Description: "Go to top"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "gg", ActionID: ActionNavTop, Description: "Go to top"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "gg", ActionID: ActionNavTop, Description: "Go to top"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "G", ActionID: ActionNavBottom, Description: "Go to bottom"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "G", ActionID: ActionNavBottom, Description: "Go to bottom"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "G", ActionID: ActionNavBottom, Description: "Go to bottom"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: ":", ActionID: ActionCommandOpen, Description: "Command line"},

		// Approval quick decisions in NORMAL mode
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "y", ActionID: ActionApprovalOnce, Description: "Approve once"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "a", ActionID: ActionApprovalSession, Description: "Approve for session"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "d", ActionID: ActionApprovalDeny, Description: "Deny request"},

		// Panel & drawer toggles
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "tt", ActionID: ActionToggleSidebar, Description: "Toggle sidebar"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>ot", ActionID: ActionToggleTerminal, Description: "Toggle terminal"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>gd", ActionID: ActionToggleRightPanel, Description: "Toggle right panel"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-b>", ActionID: ActionToggleSidebar, Description: "Toggle sidebar"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-b>", ActionID: ActionToggleSidebar, Description: "Toggle sidebar"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-j>", ActionID: ActionToggleTerminal, Description: "Toggle terminal"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-j>", ActionID: ActionToggleTerminal, Description: "Toggle terminal"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-\\>", ActionID: ActionToggleRightPanel, Description: "Toggle right panel"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-\\>", ActionID: ActionToggleRightPanel, Description: "Toggle right panel"},

		// App-wide quick switches (also work in INSERT when modified with Cmd/Ctrl)
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-t>", ActionID: ActionCycleTheme, Description: "Cycle theme"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-t>", ActionID: ActionCycleTheme, Description: "Cycle theme"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-l>", ActionID: ActionToggleLocale, Description: "Toggle locale"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-l>", ActionID: ActionToggleLocale, Description: "Toggle locale"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-m>", ActionID: ActionTogglePreset, Description: "Toggle preset"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-m>", ActionID: ActionTogglePreset, Description: "Toggle preset"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-n>", ActionID: ActionNewThread, Description: "New thread"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-n>", ActionID: ActionNewThread, Description: "New thread"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-p>", ActionID: ActionPickerOpen, Description: "Open picker"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-p>", ActionID: ActionPickerOpen, Description: "Open picker"},
	}

	if p == PresetColemakNEUI {
		colemak := []BindingRule{
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "k", ActionID: ActionModeInsert, Description: "Insert mode"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "n", ActionID: ActionNavLeft, Description: "Navigate left"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "e", ActionID: ActionNavDown, Description: "Navigate down"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "u", ActionID: ActionNavUp, Description: "Navigate up"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "i", ActionID: ActionNavRight, Description: "Navigate right"},
			{Mode: ModeVisual, Context: CtxGlobal, Sequence: "n", ActionID: ActionNavLeft, Description: "Navigate left"},
			{Mode: ModeVisual, Context: CtxGlobal, Sequence: "e", ActionID: ActionNavDown, Description: "Navigate down"},
			{Mode: ModeVisual, Context: CtxGlobal, Sequence: "u", ActionID: ActionNavUp, Description: "Navigate up"},
			{Mode: ModeVisual, Context: CtxGlobal, Sequence: "i", ActionID: ActionNavRight, Description: "Navigate right"},
			{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "n", ActionID: ActionNavLeft, Description: "Navigate left"},
			{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "e", ActionID: ActionNavDown, Description: "Navigate down"},
			{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "u", ActionID: ActionNavUp, Description: "Navigate up"},
			{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "i", ActionID: ActionNavRight, Description: "Navigate right"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "E", ActionID: ActionNavDownFast, Description: "Fast down"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "U", ActionID: ActionNavUpFast, Description: "Fast up"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "N", RHS: "0", Description: "Start of line"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "I", RHS: "$", Description: "End of line"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: ";", RHS: ":", Description: "Command line"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>n", ActionID: ActionPaneLeft, Description: "Focus left pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>e", ActionID: ActionPaneDown, Description: "Focus down pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>u", ActionID: ActionPaneUp, Description: "Focus up pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>i", ActionID: ActionPaneRight, Description: "Focus right pane"},
		}
		return append(common, colemak...)
	}

	qwerty := []BindingRule{
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "i", ActionID: ActionModeInsert, Description: "Insert mode"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "h", ActionID: ActionNavLeft, Description: "Navigate left"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "j", ActionID: ActionNavDown, Description: "Navigate down"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "k", ActionID: ActionNavUp, Description: "Navigate up"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "l", ActionID: ActionNavRight, Description: "Navigate right"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "h", ActionID: ActionNavLeft, Description: "Navigate left"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "j", ActionID: ActionNavDown, Description: "Navigate down"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "k", ActionID: ActionNavUp, Description: "Navigate up"},
		{Mode: ModeVisual, Context: CtxGlobal, Sequence: "l", ActionID: ActionNavRight, Description: "Navigate right"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "h", ActionID: ActionNavLeft, Description: "Navigate left"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "j", ActionID: ActionNavDown, Description: "Navigate down"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "k", ActionID: ActionNavUp, Description: "Navigate up"},
		{Mode: ModeOpPending, Context: CtxGlobal, Sequence: "l", ActionID: ActionNavRight, Description: "Navigate right"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "J", ActionID: ActionNavDownFast, Description: "Fast down"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "K", ActionID: ActionNavUpFast, Description: "Fast up"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>h", ActionID: ActionPaneLeft, Description: "Focus left pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>j", ActionID: ActionPaneDown, Description: "Focus down pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>k", ActionID: ActionPaneUp, Description: "Focus up pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>l", ActionID: ActionPaneRight, Description: "Focus right pane"},
	}
	return append(common, qwerty...)
}
