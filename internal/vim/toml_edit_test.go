package vim_test

import (
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/vim"
)

const testDefaultKeymapHeader = `# skein keymap (~/.skein/keymap.toml)
preset = "qwerty-hjkl"
leader = "<Space>"
which_key_delay_ms = 250
timeoutlen_ms = 500
match_mode = "logical"

# Example commented bind:
# [[bind]]
# mode = "n"
# context = "global"
# keys = "<Leader>pf"
# action = "picker.open"
`

func assertTOMLLoadsCleanly(t *testing.T, raw string) *vim.Engine {
	t.Helper()
	reg := vim.NewActionRegistry()
	for _, id := range []string{
		vim.ActionToggleSidebar,
		vim.ActionToggleTerminal,
		vim.ActionPickerOpen,
		vim.ActionDiffSendAllNotes,
		vim.ActionPaneUp,
		vim.ActionPTYLeave,
		"custom.alpha",
		"custom.beta",
		"custom.gamma",
	} {
		reg.Register(id, id, func(map[string]string) error { return nil })
	}
	eng := vim.NewEngine(reg)
	diags, err := eng.LoadTOML([]byte(raw), nil)
	if err != nil || len(diags) != 0 {
		t.Fatalf("generated TOML failed Engine.LoadTOML: err=%v diags=%+v\n--- TOML ---\n%s", err, diags, raw)
	}
	return eng
}

func TestPatchKeymapSetBindingAddBlankAndPreserveCommentsAndSubtables(t *testing.T) {
	// 1. Blank raw starts from defaultHeader and appends clean [[bind]].
	patched, err := vim.PatchKeymapSetBinding("", testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    vim.ActionPickerOpen,
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "<leader>pf",
		Description: "打开文件选择器 / Pick files",
	})
	if err != nil {
		t.Fatalf("PatchKeymapSetBinding(blank): %v", err)
	}
	if !strings.Contains(patched, "# Example commented bind:") || !strings.Contains(patched, "# [[bind]]") {
		t.Fatalf("defaultHeader comments lost:\n%s", patched)
	}
	if !strings.Contains(patched, `keys = "<Leader>pf"`) || !strings.Contains(patched, `desc = "打开文件选择器 / Pick files"`) {
		t.Fatalf("unexpected generated bind block:\n%s", patched)
	}
	eng := assertTOMLLoadsCleanly(t, patched)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "p")
	if act, ok := eng.Dispatch(now, "f"); !ok || act != vim.ActionPickerOpen {
		t.Fatalf("dispatch <Leader>pf = (%q, %v), want %q", act, ok, vim.ActionPickerOpen)
	}

	// 2. Preserve preamble, comments, [[bind.pipeline]], [bind.args], and multiline string containing "[[bind]]".
	richRaw := `# User custom header
preset = "qwerty-hjkl"
leader = "<Space>" # keep inline comment

# Pipeline block with subtables
[[bind]]
mode = "NORMAL"
context = "diff"
keys = "<Leader>aS"
desc = """Multi-line note
[[bind]]
not a real header"""
[[bind.pipeline]]
action = "diff.annotations_send_all"
[bind.pipeline.args]
submit = "true"
[[bind.pipeline]]
action = "pane.focus_up"

# Args subtable block
[[bind]]
mode = "n"
keys = "<Leader>k"
action = "custom.alpha"
[bind.args]
target = "files"
`
	patched2, err := vim.PatchKeymapSetBinding(richRaw, testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    vim.ActionPTYLeave,
		NewMode:     vim.ModeTerminal,
		NewContext:  vim.CtxPTY,
		NewSequence: `<C-\><C-q>`,
	})
	if err != nil {
		t.Fatalf("PatchKeymapSetBinding(richRaw): %v", err)
	}
	for _, verbatim := range []string{
		`# User custom header`,
		`leader = "<Space>" # keep inline comment`,
		"# Pipeline block with subtables\n[[bind]]",
		"desc = \"\"\"Multi-line note\n[[bind]]\nnot a real header\"\"\"",
		`[[bind.pipeline]]`,
		`[bind.pipeline.args]`,
		`submit = "true"`,
		"# Args subtable block\n[[bind]]",
		`[bind.args]`,
		`target = "files"`,
		`keys = "<C-\\><C-q>"`,
	} {
		if !strings.Contains(patched2, verbatim) {
			t.Fatalf("expected verbatim substring %q preserved in:\n%s", verbatim, patched2)
		}
	}
	if strings.Contains(patched2, "action = \"pty.leave\"\ndesc =") {
		t.Fatalf("empty desc should be omitted on new block:\n%s", patched2)
	}
	eng2 := assertTOMLLoadsCleanly(t, patched2)
	eng2.SetMode(vim.ModeTerminal)
	eng2.SetContext(vim.CtxPTY)
	_, _ = eng2.Dispatch(now, `<C-\>`)
	if act, ok := eng2.Dispatch(now, "<C-q>"); !ok || act != vim.ActionPTYLeave {
		t.Fatalf("dispatch <C-\\><C-q> = (%q, %v), want %q", act, ok, vim.ActionPTYLeave)
	}
}

func TestPatchKeymapChangeDefaultAndTOMLAndInPlace(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	// 1. Change a default Preset binding ("tt" -> "<Leader>sb") with ReplaceOldIsDef=true.
	step1, err := vim.PatchKeymapSetBinding(testDefaultKeymapHeader, testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    vim.ActionToggleSidebar,
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "<Leader>sb",
		Description: "Toggle sidebar",
		ReplaceOld: &vim.BindingSlot{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: "tt",
		},
		ReplaceOldIsDef: true,
	})
	if err != nil {
		t.Fatalf("change default binding failed: %v", err)
	}
	eng := assertTOMLLoadsCleanly(t, step1)
	if eng.HasActiveBinding("t") {
		t.Fatalf("expected default 'tt' unbound after change:\n%s", step1)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "s")
	if act, ok := eng.Dispatch(now, "b"); !ok || act != vim.ActionToggleSidebar {
		t.Fatalf("new <Leader>sb = (%q, %v), want %q", act, ok, vim.ActionToggleSidebar)
	}

	// 2. Edit the TOML binding in place (same canonical slot "<Space>sb" == "<Leader>sb") -> no unbind emitted!
	step2, err := vim.PatchKeymapSetBinding(step1, testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    vim.ActionToggleSidebar,
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "<Space>sb",
		Description: "Updated Sidebar Label",
		ReplaceOld: &vim.BindingSlot{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: "<Leader>sb",
		},
		ReplaceOldIsDef: false,
	})
	if err != nil {
		t.Fatalf("in-place edit failed: %v", err)
	}
	if strings.Count(step2, "unbind = true") != 1 {
		t.Fatalf("in-place edit should keep only the original tt unbind, got:\n%s", step2)
	}
	if strings.Contains(step2, `desc = "Toggle sidebar"`) || !strings.Contains(step2, `desc = "Updated Sidebar Label"`) {
		t.Fatalf("expected description updated in place:\n%s", step2)
	}
	assertTOMLLoadsCleanly(t, step2)

	// 3. Change the TOML binding ("<Space>sb" -> "<Leader>sz") with ReplaceOldIsDef=false -> deletes old block, no new unbind.
	step3, err := vim.PatchKeymapSetBinding(step2, testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    vim.ActionToggleSidebar,
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "<Leader>sz",
		ReplaceOld: &vim.BindingSlot{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: "<Space>sb",
		},
		ReplaceOldIsDef: false,
	})
	if err != nil {
		t.Fatalf("change TOML binding failed: %v", err)
	}
	if strings.Contains(step3, "<Space>sb") || strings.Contains(step3, "<Leader>sb") {
		t.Fatalf("old TOML slot should be removed completely:\n%s", step3)
	}
	if strings.Count(step3, "unbind = true") != 1 {
		t.Fatalf("changing TOML binding must not add extra unbind block:\n%s", step3)
	}
	eng3 := assertTOMLLoadsCleanly(t, step3)
	_, _ = eng3.Dispatch(now, "<Space>")
	_, _ = eng3.Dispatch(now, "s")
	if act, ok := eng3.Dispatch(now, "z"); !ok || act != vim.ActionToggleSidebar {
		t.Fatalf("moved <Leader>sz = (%q, %v), want %q", act, ok, vim.ActionToggleSidebar)
	}

	// 4. Move the TOML binding BACK onto default slot "tt" -> clears the stale "tt" unbind block!
	step4, err := vim.PatchKeymapSetBinding(step3, testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    vim.ActionToggleSidebar,
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "tt",
		ReplaceOld: &vim.BindingSlot{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: "<Leader>sz",
		},
		ReplaceOldIsDef: false,
	})
	if err != nil {
		t.Fatalf("move back to default slot failed: %v", err)
	}
	if strings.Contains(step4, "unbind = true") {
		t.Fatalf("expected stale unbind block for tt removed when rebinding tt:\n%s", step4)
	}
	eng4 := assertTOMLLoadsCleanly(t, step4)
	_, _ = eng4.Dispatch(now, "t")
	if act, ok := eng4.Dispatch(now, "t"); !ok || act != vim.ActionToggleSidebar {
		t.Fatalf("rebound tt = (%q, %v), want %q", act, ok, vim.ActionToggleSidebar)
	}
}

func TestPatchKeymapRemoveResetActionAndResetAll(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	initial := `# Keep this header comment
preset = "qwerty-hjkl"
leader = ","

# Alias mode + omitted context + <leader> expansion with custom comma leader
[[bind]]
mode = "n"
keys = "<leader>x"
action = "custom.alpha"

# Keep comment for beta
[[bind]]
mode = "NORMAL"
context = "global"
keys = ",y"
action = "custom.beta"
`

	// 1. Remove TOML binding using canonical slot (",x" matches "<leader>x", mode="n" -> NORMAL, omitted ctx -> global).
	afterRemoveTOML, err := vim.PatchKeymapRemoveBinding(initial, testDefaultKeymapHeader, ",", vim.BindingSlot{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: ",x",
	}, false)
	if err != nil {
		t.Fatalf("PatchKeymapRemoveBinding(toml): %v", err)
	}
	if strings.Contains(afterRemoveTOML, "custom.alpha") || strings.Contains(afterRemoveTOML, "unbind = true") {
		t.Fatalf("expected custom.alpha deleted without unbind:\n%s", afterRemoveTOML)
	}
	if !strings.Contains(afterRemoveTOML, "# Keep comment for beta") || !strings.Contains(afterRemoveTOML, "custom.beta") {
		t.Fatalf("expected beta block & comment preserved:\n%s", afterRemoveTOML)
	}
	assertTOMLLoadsCleanly(t, afterRemoveTOML)

	// 2. Remove default binding ("tt") -> appends unbind = true.
	afterRemoveDef, err := vim.PatchKeymapRemoveBinding(afterRemoveTOML, testDefaultKeymapHeader, ",", vim.BindingSlot{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "tt",
	}, true)
	if err != nil {
		t.Fatalf("PatchKeymapRemoveBinding(default): %v", err)
	}
	engDef := assertTOMLLoadsCleanly(t, afterRemoveDef)
	if engDef.HasActiveBinding("t") {
		t.Fatalf("expected tt unbound after PatchKeymapRemoveBinding(isDefault=true):\n%s", afterRemoveDef)
	}

	// Also add a custom rebind for ActionToggleSidebar + a different action bound on a different key.
	withSidebarCustom, err := vim.PatchKeymapSetBinding(afterRemoveDef, testDefaultKeymapHeader, ",", vim.KeymapSetRequest{
		ActionID:    vim.ActionToggleSidebar,
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "<Leader>sb",
	})
	if err != nil {
		t.Fatalf("add sidebar custom bind: %v", err)
	}
	assertTOMLLoadsCleanly(t, withSidebarCustom)

	// 3. PatchKeymapResetAction removes BOTH ActionToggleSidebar's custom bind AND its default-slot unbind,
	// while keeping custom.beta and preamble completely untouched!
	afterResetAct, err := vim.PatchKeymapResetAction(withSidebarCustom, ",", vim.ActionToggleSidebar, []vim.BindingSlot{
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "tt"},
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Cmd-b>"},
	})
	if err != nil {
		t.Fatalf("PatchKeymapResetAction: %v", err)
	}
	if strings.Contains(afterResetAct, vim.ActionToggleSidebar) || strings.Contains(afterResetAct, "unbind = true") {
		t.Fatalf("expected all sidebar custom binds & default unbinds removed:\n%s", afterResetAct)
	}
	if !strings.Contains(afterResetAct, "# Keep comment for beta") || !strings.Contains(afterResetAct, "custom.beta") {
		t.Fatalf("expected unrelated beta binding & comment preserved:\n%s", afterResetAct)
	}
	engReset := assertTOMLLoadsCleanly(t, afterResetAct)
	_, _ = engReset.Dispatch(now, "t")
	if act, ok := engReset.Dispatch(now, "t"); !ok || act != vim.ActionToggleSidebar {
		t.Fatalf("default tt after ResetAction = (%q, %v), want %q", act, ok, vim.ActionToggleSidebar)
	}

	// 4. PatchKeymapResetAll keeps preamble verbatim and removes all [[bind]] blocks.
	afterResetAll := vim.PatchKeymapResetAll(withSidebarCustom)
	if strings.Contains(afterResetAll, "[[bind]]") || strings.Contains(afterResetAll, "custom.beta") {
		t.Fatalf("PatchKeymapResetAll left bind blocks behind:\n%s", afterResetAll)
	}
	if !strings.Contains(afterResetAll, "# Keep this header comment") || !strings.Contains(afterResetAll, `leader = ","`) {
		t.Fatalf("PatchKeymapResetAll lost preamble:\n%s", afterResetAll)
	}
	assertTOMLLoadsCleanly(t, afterResetAll)

	if got := vim.PatchKeymapResetAll("[[bind]]\nmode = \"n\"\nkeys = \"x\"\naction = \"a\"\n"); got != "" {
		t.Fatalf("PatchKeymapResetAll(no preamble) = %q, want empty", got)
	}
}

func TestPatchKeymapValidationErrors(t *testing.T) {
	if _, err := vim.PatchKeymapSetBinding("", testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    "",
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "x",
	}); err == nil {
		t.Fatal("expected error for empty ActionID")
	}
	if _, err := vim.PatchKeymapSetBinding("", testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    "a.b",
		NewMode:     vim.Mode("BOGUS"),
		NewContext:  vim.CtxGlobal,
		NewSequence: "x",
	}); err == nil {
		t.Fatal("expected error for invalid NewMode")
	}
	if _, err := vim.PatchKeymapSetBinding("", testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    "a.b",
		NewMode:     vim.ModeNormal,
		NewContext:  vim.Context("bogus"),
		NewSequence: "x",
	}); err == nil {
		t.Fatal("expected error for invalid NewContext")
	}
	if _, err := vim.PatchKeymapSetBinding("", testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    "a.b",
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "",
	}); err == nil {
		t.Fatal("expected error for empty NewSequence")
	}
	if _, err := vim.PatchKeymapSetBinding("", testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    "a.b",
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "x",
		ReplaceOld:  &vim.BindingSlot{Mode: vim.Mode("BAD"), Context: vim.CtxGlobal, Sequence: "y"},
	}); err == nil {
		t.Fatal("expected error for invalid ReplaceOld.Mode")
	}
	if _, err := vim.PatchKeymapRemoveBinding("", testDefaultKeymapHeader, "<Space>", vim.BindingSlot{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "",
	}, true); err == nil {
		t.Fatal("expected error for empty remove sequence")
	}
	if _, err := vim.PatchKeymapResetAction(testDefaultKeymapHeader, "<Space>", "", nil); err == nil {
		t.Fatal("expected error for empty ResetAction actionID")
	}
	if _, err := vim.PatchKeymapSetBinding("[[bind]]\nmode = [broken\n", testDefaultKeymapHeader, "<Space>", vim.KeymapSetRequest{
		ActionID:    "a.b",
		NewMode:     vim.ModeNormal,
		NewContext:  vim.CtxGlobal,
		NewSequence: "x",
	}); err == nil {
		t.Fatal("expected error for malformed existing [[bind]] block")
	}
}
