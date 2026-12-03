package vim

// BindingRule declares a single Mode × Context key sequence to ActionID mapping.
type BindingRule struct {
	Mode     Mode
	Context  Context
	Sequence string
	ActionID string
}

// BuiltinPresetRules returns the declarative rule table for qwerty-hjkl or colemak-neui.
// Colemak-NEUI mirrors xinghe98/neovim_lua:
//   - n/e/u/i directional motion, E/U fast 5-step vertical motion
//   - k enters INSERT mode (replacing i, since i is right-motion)
//   - <Space>n/e/u/i focuses panes, tt toggles sidebar, <Space>ot toggles terminal
func BuiltinPresetRules(p Preset) []BindingRule {
	common := []BindingRule{
		// Composer INSERT mode bindings (never hardcoded in UI widgets)
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Enter>", ActionID: ActionComposerSubmit},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<S-Enter>", ActionID: ActionComposerNewline},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<C-Space>", ActionID: ActionToggleIME},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<C-Space>", ActionID: ActionToggleIME},
		{Mode: ModeInsert, Context: CtxComposer, Sequence: "<Esc>", ActionID: ActionModeNormal},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal},

		// Picker & Diff inline note modal exit bindings
		{Mode: ModePicker, Context: CtxSidebar, Sequence: "<Esc>", ActionID: ActionModeNormal},
		{Mode: ModePicker, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal},
		{Mode: ModeDiffNote, Context: CtxDiff, Sequence: "<Esc>", ActionID: ActionModeNormal},
		{Mode: ModeDiffNote, Context: CtxGlobal, Sequence: "<Esc>", ActionID: ActionModeNormal},

		// Terminal PTY escape chords (<Esc><Esc> or <C-\><C-n> -> NORMAL)
		{Mode: ModeTerminal, Context: CtxPTY, Sequence: "<Esc><Esc>", ActionID: ActionPTYLeave},
		{Mode: ModeTerminal, Context: CtxGlobal, Sequence: "<Esc><Esc>", ActionID: ActionPTYLeave},
		{Mode: ModeTerminal, Context: CtxPTY, Sequence: "<C-\\><C-n>", ActionID: ActionPTYLeave},
		{Mode: ModeTerminal, Context: CtxGlobal, Sequence: "<C-\\><C-n>", ActionID: ActionPTYLeave},

		// Timeline fold & Flash jump
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "za", ActionID: ActionTimelineToggleFold},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "za", ActionID: ActionTimelineToggleFold},
		{Mode: ModeNormal, Context: CtxTimeline, Sequence: "<Enter>", ActionID: ActionTimelineToggleFold},
		{Mode: ModeNormal, Context: CtxChat, Sequence: "<Enter>", ActionID: ActionTimelineToggleFold},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "s", ActionID: ActionFlashStart},

		// Approval quick decisions in NORMAL mode
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "y", ActionID: ActionApprovalOnce},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "a", ActionID: ActionApprovalSession},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "d", ActionID: ActionApprovalDeny},

		// Panel & drawer toggles
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "tt", ActionID: ActionToggleSidebar},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>ot", ActionID: ActionToggleTerminal},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>gd", ActionID: ActionToggleRightPanel},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-b>", ActionID: ActionToggleSidebar},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-j>", ActionID: ActionToggleTerminal},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-\\>", ActionID: ActionToggleRightPanel},

		// App-wide quick switches (also work in INSERT/TERMINAL when modified with Cmd/Ctrl)
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-t>", ActionID: ActionCycleTheme},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-t>", ActionID: ActionCycleTheme},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-l>", ActionID: ActionToggleLocale},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-l>", ActionID: ActionToggleLocale},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-m>", ActionID: ActionTogglePreset},
		{Mode: ModeInsert, Context: CtxGlobal, Sequence: "<Cmd-m>", ActionID: ActionTogglePreset},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Cmd-n>", ActionID: ActionNewThread},
	}

	if p == PresetColemakNEUI {
		colemak := []BindingRule{
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "k", ActionID: ActionModeInsert},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "n", ActionID: ActionNavLeft},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "e", ActionID: ActionNavDown},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "u", ActionID: ActionNavUp},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "i", ActionID: ActionNavRight},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "E", ActionID: ActionNavDownFast},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "U", ActionID: ActionNavUpFast},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>n", ActionID: ActionPaneLeft},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>e", ActionID: ActionPaneDown},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>u", ActionID: ActionPaneUp},
			{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>i", ActionID: ActionPaneRight},
		}
		return append(common, colemak...)
	}

	qwerty := []BindingRule{
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "i", ActionID: ActionModeInsert},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "h", ActionID: ActionNavLeft},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "j", ActionID: ActionNavDown},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "k", ActionID: ActionNavUp},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "l", ActionID: ActionNavRight},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "J", ActionID: ActionNavDownFast},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "K", ActionID: ActionNavUpFast},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>h", ActionID: ActionPaneLeft},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>j", ActionID: ActionPaneDown},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>k", ActionID: ActionPaneUp},
		{Mode: ModeNormal, Context: CtxGlobal, Sequence: "<Space>l", ActionID: ActionPaneRight},
	}
	return append(common, qwerty...)
}
