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
//   - <Leader>n/e/u/i and <C-w>n/e/u/i focus panes, tt toggles sidebar, <Leader>ot toggles terminal
func BuiltinPresetRules(p Preset) []BindingRule {
	common := []BindingRule{
		// Composer bindings (never hardcoded in UI widgets)
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Enter>", ActionID: ActionComposerSubmit, Description: "Submit prompt"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Enter>", ActionID: ActionComposerSubmit, Description: "Submit prompt"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<S-Enter>", ActionID: ActionComposerNewline, Description: "Insert newline"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<C-j>", ActionID: ActionComposerNewline, Description: "Insert newline"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Cmd-S-Enter>", ActionID: ActionComposerQueue, Description: "Queue follow-up message"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<A-Enter>", ActionID: ActionComposerQueue, Description: "Queue follow-up message"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<C-Enter>", ActionID: ActionComposerSteer, Description: "Steer active turn"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-Enter>", ActionID: ActionComposerSteer, Description: "Steer active turn"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Cmd-Enter>", ActionID: ActionComposerSteer, Description: "Steer active turn"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Cmd-Enter>", ActionID: ActionComposerSteer, Description: "Steer active turn"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<C-Space>", ActionID: ActionToggleIME, Description: "Toggle IME"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<C-Space>", ActionID: ActionToggleIME, Description: "Toggle IME"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<C-[>", ActionID: ActionModeNormal, Description: "Normal mode"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<C-[>", ActionID: ActionModeNormal, Description: "Normal mode"},

		// Composer @ / / completion popup bindings (never hardcoded in UI widgets)
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<Tab>", ActionID: ActionCompletionNext, Description: "Next completion item"},
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<S-Tab>", ActionID: ActionCompletionPrev, Description: "Previous completion item"},
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<Down>", ActionID: ActionCompletionNext, Description: "Next completion item"},
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<Up>", ActionID: ActionCompletionPrev, Description: "Previous completion item"},
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<C-n>", ActionID: ActionCompletionNext, Description: "Next completion item"},
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<C-p>", ActionID: ActionCompletionPrev, Description: "Previous completion item"},
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<Enter>", ActionID: ActionCompletionAccept, Description: "Accept completion item"},
		{Mode: ModeInsert, Context: CtxCompletion, Sequence: "<C-e>", ActionID: ActionCompletionDismiss, Description: "Dismiss completion menu"},

		// Active turn control
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>tx", ActionID: ActionTurnStop, Description: "Stop active turn"},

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

		// Timeline fold, scroll, align, message/code navigation, yank, visual, search & insert-entry
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "za", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "za", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "zT", ActionID: ActionTimelineToggleTools, Description: "Toggle tool/worklog fold"},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "zT", ActionID: ActionTimelineToggleTools, Description: "Toggle tool/worklog fold"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<Enter>", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "<Enter>", ActionID: ActionTimelineToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<C-d>", ActionID: ActionTimelineHalfDown, Description: "Scroll half page down"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<C-u>", ActionID: ActionTimelineHalfUp, Description: "Scroll half page up"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<C-f>", ActionID: ActionTimelinePageDown, Description: "Scroll page down"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<C-b>", ActionID: ActionTimelinePageUp, Description: "Scroll page up"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "zz", ActionID: ActionTimelineCenter, Description: "Center view"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "zt", ActionID: ActionTimelineTopAlign, Description: "Align top"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "zb", ActionID: ActionTimelineBotAlign, Description: "Align bottom"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "]]", ActionID: ActionTimelineMsgNext, Description: "Next message"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "[[", ActionID: ActionTimelineMsgPrev, Description: "Previous message"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "]c", ActionID: ActionTimelineCodeNext, Description: "Next code block"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "[c", ActionID: ActionTimelineCodePrev, Description: "Previous code block"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "yy", ActionID: ActionTimelineYankMsg, Description: "Yank message"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "yc", ActionID: ActionTimelineYankCode, Description: "Yank code block"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "v", ActionID: ActionTimelineVisualChar, Description: "Visual char selection"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "V", ActionID: ActionTimelineVisualLine, Description: "Visual line selection"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "/", ActionID: ActionSearchForward, Description: "Search forward"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "?", ActionID: ActionSearchBackward, Description: "Search backward"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "a", ActionID: ActionBufInsertAfter, Description: "Insert after cursor"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "A", ActionID: ActionBufInsertLineEnd, Description: "Insert at line end"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "o", ActionID: ActionBufOpenBelow, Description: "Open line below"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "O", ActionID: ActionBufOpenAbove, Description: "Open line above"},

		// Sidebar NORMAL bindings
		{Mode: ModeNormal, Context: CtxSidebar, Sequence: "/", ActionID: ActionSidebarSearch, Description: "Search threads"},
		{Mode: ModeNormal, Context: CtxSidebar, Sequence: "r", ActionID: ActionSidebarRename, Description: "Rename thread"},
		{Mode: ModeNormal, Context: CtxSidebar, Sequence: "p", ActionID: ActionSessionTogglePin, Description: "Pin or unpin thread"},
		{Mode: ModeNormal, Context: CtxSidebar, Sequence: "za", ActionID: ActionSidebarToggleFold, Description: "Toggle fold"},
		{Mode: ModeNormal, Context: CtxSidebar, Sequence: "<Enter>", ActionID: ActionPaneTimeline, Description: "Focus timeline"},

		// Right panel / Diff NORMAL bindings
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "[t", ActionID: ActionRightTabPrev, Description: "Previous right tab"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "]t", ActionID: ActionRightTabNext, Description: "Next right tab"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "]c", ActionID: ActionDiffHunkNext, Description: "Next diff hunk"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "[c", ActionID: ActionDiffHunkPrev, Description: "Previous diff hunk"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "]f", ActionID: ActionDiffFileNext, Description: "Next diff file"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "[f", ActionID: ActionDiffFilePrev, Description: "Previous diff file"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "ga", ActionID: ActionDiffApplyHunk, Description: "Apply diff hunk"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "gr", ActionID: ActionDiffRevertHunk, Description: "Revert diff hunk"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "gn", ActionID: ActionDiffAddNote, Description: "Add diff note"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "gS", ActionID: ActionDiffSendAllNotes, Description: "Send all diff notes"},

		// Attention triage, diff ordering, and editable plan mode
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "]a", ActionID: ActionJumpNextNeedsYou, Description: "Jump to next thread needing attention"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>sv", ActionID: ActionSidebarCycleView, Description: "Cycle sidebar attention/project view"},
		{Mode: ModeNormal, Context: CtxDiff, Sequence: "go", ActionID: ActionDiffToggleOrder, Description: "Toggle smart/alphabetical diff order"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>do", ActionID: ActionDiffToggleOrder, Description: "Toggle smart/alphabetical diff order"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>pe", ActionID: ActionPlanEditToggle, Description: "Toggle editable plan mode"},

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

		// Approval decisions & Approval Peek: <Leader>a* globally, quick controls in CtxApproval
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>ay", ActionID: ActionApprovalOnce, Description: "Approve once"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>aa", ActionID: ActionApprovalSession, Description: "Approve for session"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>ad", ActionID: ActionApprovalDeny, Description: "Deny request"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>ap", ActionID: ActionApprovalFocus, Description: "Focus approval"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>ak", ActionID: ActionApprovalPeekToggle, Description: "Toggle approval peek"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>an", ActionID: ActionApprovalPeekNext, Description: "Next pending approval"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>aN", ActionID: ActionApprovalPeekPrev, Description: "Previous pending approval"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>az", ActionID: ActionApprovalPeekDefer, Description: "Defer pending approval"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>aj", ActionID: ActionApprovalPeekJumpSession, Description: "Jump to approval session"},
		{Mode: ModeNormal, Context: CtxApproval, Sequence: "y", ActionID: ActionApprovalOnce, Description: "Approve once"},
		{Mode: ModeNormal, Context: CtxApproval, Sequence: "a", ActionID: ActionApprovalSession, Description: "Approve for session"},
		{Mode: ModeNormal, Context: CtxApproval, Sequence: "d", ActionID: ActionApprovalDeny, Description: "Deny request"},
		{Mode: ModeNormal, Context: CtxApproval, Sequence: "<Tab>", ActionID: ActionApprovalPeekNext, Description: "Next pending approval"},
		{Mode: ModeNormal, Context: CtxApproval, Sequence: "<S-Tab>", ActionID: ActionApprovalPeekPrev, Description: "Previous pending approval"},
		{Mode: ModeNormal, Context: CtxApproval, Sequence: "x", ActionID: ActionApprovalPeekDefer, Description: "Defer pending approval"},
		{Mode: ModeNormal, Context: CtxApproval, Sequence: "<Enter>", ActionID: ActionApprovalPeekJumpSession, Description: "Jump to approval session"},

		// Window cycle & previous pane (<C-w>w / <C-w>p) in global and composer NORMAL
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>w", ActionID: ActionPaneCycle, Description: "Cycle focus pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>w", ActionID: ActionPaneCycle, Description: "Cycle focus pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>p", ActionID: ActionPanePrev, Description: "Focus previous pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>p", ActionID: ActionPanePrev, Description: "Focus previous pane"},

		// Panel & drawer toggles
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "tt", ActionID: ActionToggleSidebar, Description: "Toggle sidebar"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>ot", ActionID: ActionToggleTerminal, Description: "Toggle terminal"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>gd", ActionID: ActionToggleRightPanel, Description: "Toggle right panel"},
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
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-S-Backspace>", ActionID: ActionSessionDelete, Description: "Delete active session"},

		// Quick session switching by visible sidebar slot (Ctrl+1..9 on Windows/Linux, Cmd+1..9 on macOS)
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-1>", ActionID: ActionSessionSelect1, Description: "Switch to session #1"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-1>", ActionID: ActionSessionSelect1, Description: "Switch to session #1"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-2>", ActionID: ActionSessionSelect2, Description: "Switch to session #2"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-2>", ActionID: ActionSessionSelect2, Description: "Switch to session #2"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-3>", ActionID: ActionSessionSelect3, Description: "Switch to session #3"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-3>", ActionID: ActionSessionSelect3, Description: "Switch to session #3"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-4>", ActionID: ActionSessionSelect4, Description: "Switch to session #4"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-4>", ActionID: ActionSessionSelect4, Description: "Switch to session #4"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-5>", ActionID: ActionSessionSelect5, Description: "Switch to session #5"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-5>", ActionID: ActionSessionSelect5, Description: "Switch to session #5"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-6>", ActionID: ActionSessionSelect6, Description: "Switch to session #6"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-6>", ActionID: ActionSessionSelect6, Description: "Switch to session #6"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-7>", ActionID: ActionSessionSelect7, Description: "Switch to session #7"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-7>", ActionID: ActionSessionSelect7, Description: "Switch to session #7"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-8>", ActionID: ActionSessionSelect8, Description: "Switch to session #8"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-8>", ActionID: ActionSessionSelect8, Description: "Switch to session #8"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-9>", ActionID: ActionSessionSelect9, Description: "Switch to session #9"},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-9>", ActionID: ActionSessionSelect9, Description: "Switch to session #9"},
	}

	if p == PresetColemakNEUI {
		colemak := []BindingRule{
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "k", ActionID: ActionModeInsert, Description: "Insert mode"},
			{Mode: ModeNormal, Context: CtxTimeline, Sequence: "K", ActionID: ActionBufInsertLineStart, Description: "Insert at line start"},
			{Mode: ModeNormal, Context: CtxTimeline, Sequence: "=", ActionID: ActionSearchNext, Description: "Next search match"},
			{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<C-g>", ActionID: ActionSearchNext, Description: "Next search match"},
			{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<C-t>", ActionID: ActionSearchPrev, Description: "Previous search match"},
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
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>n", ActionID: ActionPaneLeft, Description: "Focus left pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>e", ActionID: ActionPaneDown, Description: "Focus down pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>u", ActionID: ActionPaneUp, Description: "Focus up pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>i", ActionID: ActionPaneRight, Description: "Focus right pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>n", ActionID: ActionPaneLeft, Description: "Focus left pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>e", ActionID: ActionPaneDown, Description: "Focus down pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>u", ActionID: ActionPaneUp, Description: "Focus up pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>i", ActionID: ActionPaneRight, Description: "Focus right pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>n", ActionID: ActionPaneLeft, Description: "Focus left pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>e", ActionID: ActionPaneDown, Description: "Focus down pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>u", ActionID: ActionPaneUp, Description: "Focus up pane"},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>i", ActionID: ActionPaneRight, Description: "Focus right pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>n", ActionID: ActionPaneLeft, Description: "Focus left pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>e", ActionID: ActionPaneDown, Description: "Focus down pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>u", ActionID: ActionPaneUp, Description: "Focus up pane"},
			{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>i", ActionID: ActionPaneRight, Description: "Focus right pane"},
		}
		return append(common, colemak...)
	}

	qwerty := []BindingRule{
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "i", ActionID: ActionModeInsert, Description: "Insert mode"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "I", ActionID: ActionBufInsertLineStart, Description: "Insert at line start"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "n", ActionID: ActionSearchNext, Description: "Next search match"},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "N", ActionID: ActionSearchPrev, Description: "Previous search match"},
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
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>h", ActionID: ActionPaneLeft, Description: "Focus left pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>j", ActionID: ActionPaneDown, Description: "Focus down pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>k", ActionID: ActionPaneUp, Description: "Focus up pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Leader>l", ActionID: ActionPaneRight, Description: "Focus right pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>h", ActionID: ActionPaneLeft, Description: "Focus left pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>j", ActionID: ActionPaneDown, Description: "Focus down pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>k", ActionID: ActionPaneUp, Description: "Focus up pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<Leader>l", ActionID: ActionPaneRight, Description: "Focus right pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>h", ActionID: ActionPaneLeft, Description: "Focus left pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>j", ActionID: ActionPaneDown, Description: "Focus down pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>k", ActionID: ActionPaneUp, Description: "Focus up pane"},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<C-w>l", ActionID: ActionPaneRight, Description: "Focus right pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>h", ActionID: ActionPaneLeft, Description: "Focus left pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>j", ActionID: ActionPaneDown, Description: "Focus down pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>k", ActionID: ActionPaneUp, Description: "Focus up pane"},
		{Mode: ModeNormal, Context: CtxComposer, Sequence: "<C-w>l", ActionID: ActionPaneRight, Description: "Focus right pane"},
	}
	return append(common, qwerty...)
}
