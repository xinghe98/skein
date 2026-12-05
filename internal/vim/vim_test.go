package vim_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/vim"
)

func TestPresetsAndChordDispatch(t *testing.T) {
	reg := vim.NewActionRegistry()
	var fired []string
	record := func(id string) {
		reg.Register(id, id, func(map[string]string) error {
			fired = append(fired, id)
			return nil
		})
	}
	for _, id := range []string{
		vim.ActionModeInsert,
		vim.ActionModeNormal,
		vim.ActionNavDown,
		vim.ActionNavUp,
		vim.ActionNavRight,
		vim.ActionNavDownFast,
		vim.ActionToggleSidebar,
		vim.ActionToggleTerminal,
		vim.ActionComposerSubmit,
		vim.ActionComposerNewline,
		vim.ActionPTYLeave,
	} {
		record(id)
	}

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	if eng.InputMethodEnabled() {
		t.Fatal("expected IME disabled in NORMAL mode")
	}

	// Default qwerty-hjkl: j moves down, i enters INSERT
	if act, ok := eng.Dispatch(now, "j"); !ok || act != vim.ActionNavDown {
		t.Fatalf("qwerty j = (%q, %v), want %q", act, ok, vim.ActionNavDown)
	}
	if act, ok := eng.Dispatch(now, "i"); !ok || act != vim.ActionModeInsert {
		t.Fatalf("qwerty i = (%q, %v), want %q", act, ok, vim.ActionModeInsert)
	}

	eng.SetMode(vim.ModeInsert)
	eng.SetContext(vim.CtxComposer)
	if !eng.InputMethodEnabled() {
		t.Fatal("expected IME enabled in INSERT mode")
	}
	if act, ok := eng.Dispatch(now, "<Enter>"); !ok || act != vim.ActionComposerSubmit {
		t.Fatalf("insert <Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerSubmit)
	}
	if act, ok := eng.Dispatch(now, "<S-Enter>"); !ok || act != vim.ActionComposerNewline {
		t.Fatalf("insert <S-Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerNewline)
	}

	// Switch to colemak-neui: i moves right, e moves down, E fast-down, k enters INSERT
	eng.SetMode(vim.ModeNormal)
	eng.SetPreset(vim.PresetColemakNEUI)
	if act, ok := eng.Dispatch(now, "i"); !ok || act != vim.ActionNavRight {
		t.Fatalf("colemak i = (%q, %v), want %q", act, ok, vim.ActionNavRight)
	}
	if act, ok := eng.Dispatch(now, "E"); !ok || act != vim.ActionNavDownFast {
		t.Fatalf("colemak E = (%q, %v), want %q", act, ok, vim.ActionNavDownFast)
	}
	if act, ok := eng.Dispatch(now, "k"); !ok || act != vim.ActionModeInsert {
		t.Fatalf("colemak k = (%q, %v), want %q", act, ok, vim.ActionModeInsert)
	}

	// Multi-key chord: tt toggles sidebar, <Space>ot toggles terminal
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "" {
		t.Fatalf("first t of tt should buffer prefix, got (%q, %v)", act, ok)
	}
	if act, ok := eng.Dispatch(now.Add(100*time.Millisecond), "t"); !ok || act != vim.ActionToggleSidebar {
		t.Fatalf("second t of tt = (%q, %v), want %q", act, ok, vim.ActionToggleSidebar)
	}

	// Terminal <Esc><Esc>
	eng.SetMode(vim.ModeTerminal)
	eng.SetContext(vim.CtxPTY)
	_, _ = eng.Dispatch(now, "<Esc>")
	if act, ok := eng.Dispatch(now.Add(80*time.Millisecond), "<Esc>"); !ok || act != vim.ActionPTYLeave {
		t.Fatalf("terminal <Esc><Esc> = (%q, %v), want %q", act, ok, vim.ActionPTYLeave)
	}

	// Terminal <C-\><C-n>
	eng.SetMode(vim.ModeTerminal)
	eng.SetContext(vim.CtxPTY)
	if act, ok := eng.Dispatch(now, "<C-\\>"); !ok || act != "" {
		t.Fatalf("first <C-\\> of <C-\\><C-n> should buffer prefix, got (%q, %v)", act, ok)
	}
	if act, ok := eng.Dispatch(now.Add(50*time.Millisecond), "<C-n>"); !ok || act != vim.ActionPTYLeave {
		t.Fatalf("terminal <C-\\><C-n> = (%q, %v), want %q", act, ok, vim.ActionPTYLeave)
	}
}

func TestSessionIMEMemoryASCIIGuardModalsAndDiagnostics(t *testing.T) {
	reg := vim.NewActionRegistry()
	var toggled int
	reg.Register(vim.ActionToggleIME, "toggle ime", func(map[string]string) error {
		toggled++
		return nil
	})
	reg.Register(vim.ActionModeNormal, "normal", func(map[string]string) error {
		return nil
	})
	reg.Register(vim.ActionTimelineToggleFold, "fold", func(map[string]string) error {
		return nil
	})

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// NormalizeKey lowercases letters under Cmd/Ctrl modifiers.
	if got := vim.NormalizeKey("B", false, false, true); got != "<Cmd-b>" {
		t.Fatalf("NormalizeKey(B, cmd) = %q, want %q", got, "<Cmd-b>")
	}
	if got := vim.NormalizeKeyWithCtrl("N", false, true, false, false); got != "<C-n>" {
		t.Fatalf("NormalizeKeyWithCtrl(N, ctrl) = %q, want %q", got, "<C-n>")
	}

	// Session-scoped IME memory + ASCII Guard for unclosed @ and / tokens.
	eng.SetMode(vim.ModeInsert)
	eng.SetContext(vim.CtxComposer)
	eng.SetActiveTarget("sess-a")
	if !eng.InputMethodEnabled() {
		t.Fatal("default INSERT IME should be enabled for sess-a")
	}

	// @file token suppresses IME temporarily until whitespace closes it.
	eng.SetTokenPrefix("@ssh.go")
	if eng.InputMethodEnabled() || !eng.IsASCIIGuardActive() {
		t.Fatal("expected ASCII Guard to disable IME during unclosed @ssh.go token")
	}
	eng.SetTokenPrefix("")
	if !eng.InputMethodEnabled() || eng.IsASCIIGuardActive() {
		t.Fatal("expected IME to restore once @ token closes")
	}

	// Toggle sess-b to OFF while sess-a stays ON.
	eng.SetActiveTarget("sess-b")
	if eng.ToggleSessionIME("sess-b") {
		t.Fatal("expected sess-b IME to toggle off")
	}
	if eng.InputMethodEnabled() {
		t.Fatal("expected sess-b INSERT IME disabled after toggle")
	}
	eng.SetActiveTarget("sess-a")
	if !eng.InputMethodEnabled() {
		t.Fatal("expected sess-a INSERT IME to remain enabled")
	}

	// <C-Space> triggers ActionToggleIME in INSERT CtxComposer.
	if act, ok := eng.Dispatch(now, "<C-Space>"); !ok || act != vim.ActionToggleIME || toggled != 1 {
		t.Fatalf("<C-Space> = (%q, %v, toggled=%d), want ActionToggleIME", act, ok, toggled)
	}

	// ModePicker & ModeDiffNote exit cleanly via <Esc>.
	eng.SetMode(vim.ModePicker)
	eng.SetContext(vim.CtxSidebar)
	if act, ok := eng.Dispatch(now, "<Esc>"); !ok || act != vim.ActionModeNormal {
		t.Fatalf("ModePicker <Esc> = (%q, %v), want ActionModeNormal", act, ok)
	}
	eng.SetMode(vim.ModeDiffNote)
	eng.SetContext(vim.CtxDiff)
	if act, ok := eng.Dispatch(now, "<Esc>"); !ok || act != vim.ActionModeNormal {
		t.Fatalf("ModeDiffNote <Esc> = (%q, %v), want ActionModeNormal", act, ok)
	}

	// CtxTimeline za folds thought row; Cmd-\ is not active in ModeTerminal.
	eng.SetMode(vim.ModeNormal)
	eng.SetContext(vim.CtxTimeline)
	_, _ = eng.Dispatch(now, "z")
	if act, ok := eng.Dispatch(now.Add(40*time.Millisecond), "a"); !ok || act != vim.ActionTimelineToggleFold {
		t.Fatalf("CtxTimeline za = (%q, %v), want ActionTimelineToggleFold", act, ok)
	}
	if !eng.HasActiveBinding("<Cmd-n>") {
		t.Fatal("expected <Cmd-n> active in NORMAL mode")
	}
	eng.SetMode(vim.ModeTerminal)
	if eng.HasActiveBinding("<Cmd-\\>") {
		t.Fatal("expected <Cmd-\\> inactive in TERMINAL mode so <C-\\><C-n> passes to PTY")
	}

	// Diagnostics callback & snapshot preservation.
	var seen []vim.Diagnostic
	eng.OnDiagnostics(func(d []vim.Diagnostic) {
		seen = d
	})
	eng.SetDiagnostics([]vim.Diagnostic{{
		File:    "keymap.toml",
		Line:    14,
		Column:  9,
		Code:    "REMAP_CYCLE",
		Message: "cycle detected",
	}})
	if len(seen) != 1 || seen[0].Line != 14 || len(eng.Diagnostics()) != 1 {
		t.Fatalf("unexpected diagnostics state: seen=%+v stored=%+v", seen, eng.Diagnostics())
	}

	// Explicit EffectiveIME checks for @ssh.go (false) vs "@ssh.go " (true) and /plan vs "/plan ".
	eng.SetMode(vim.ModeInsert)
	if eng.EffectiveIME("sess-a", "@ssh.go") {
		t.Fatal("EffectiveIME(@ssh.go) = true, want false")
	}
	if !eng.EffectiveIME("sess-a", "@ssh.go ") {
		t.Fatal("EffectiveIME('@ssh.go ') = false, want true")
	}
	if eng.EffectiveIME("sess-a", "/plan") {
		t.Fatal("EffectiveIME(/plan) = true, want false")
	}
	if !eng.EffectiveIME("sess-a", "/plan ") {
		t.Fatal("EffectiveIME('/plan ') = false, want true")
	}
}

func TestNumericCountPrefixesAndEscReset(t *testing.T) {
	reg := vim.NewActionRegistry()
	type call struct {
		id    string
		count string
		extra string
	}
	var calls []call
	for _, id := range []string{vim.ActionNavDown, vim.ActionNavLineStart, vim.ActionNavTop} {
		id := id
		reg.Register(id, id, func(args map[string]string) error {
			calls = append(calls, call{id: id, count: args["count"], extra: args["extra"]})
			return nil
		})
	}

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// Standalone 0 executes nav.line_start when PendingCount == 0.
	if act, ok := eng.Dispatch(now, "0"); !ok || act != vim.ActionNavLineStart {
		t.Fatalf("standalone 0 = (%q, %v), want %q", act, ok, vim.ActionNavLineStart)
	}
	if len(calls) != 1 || calls[0].count != "1" {
		t.Fatalf("standalone 0 call = %+v, want count=1", calls)
	}

	// 5j accumulates PendingCount=5 and resets after firing.
	calls = nil
	if act, ok := eng.Dispatch(now, "5"); !ok || act != "" || eng.PendingCount() != 5 {
		t.Fatalf("prefix 5 = (%q, %v, count=%d), want ('', true, 5)", act, ok, eng.PendingCount())
	}
	if act, ok := eng.Dispatch(now, "j"); !ok || act != vim.ActionNavDown || eng.PendingCount() != 0 {
		t.Fatalf("5j = (%q, %v, pendingCount=%d), want nav.down & 0", act, ok, eng.PendingCount())
	}
	if len(calls) != 1 || calls[0].count != "5" {
		t.Fatalf("5j call = %+v, want count=5", calls)
	}

	// 1 followed by 0 accumulates 10 (does NOT fire nav.line_start!), then j fires count=10.
	calls = nil
	_, _ = eng.Dispatch(now, "1")
	if act, ok := eng.Dispatch(now, "0"); !ok || act != "" || eng.PendingCount() != 10 {
		t.Fatalf("1 then 0 = (%q, %v, count=%d), want ('', true, 10)", act, ok, eng.PendingCount())
	}
	if act, ok := eng.Dispatch(now, "j"); !ok || act != vim.ActionNavDown {
		t.Fatalf("10j = (%q, %v), want nav.down", act, ok)
	}
	if len(calls) != 1 || calls[0].count != "10" {
		t.Fatalf("10j call = %+v, want count=10", calls)
	}

	// Count before multi-key chord (3gg) preserves count across chord prefix buffering.
	calls = nil
	_, _ = eng.Dispatch(now, "3")
	_, _ = eng.Dispatch(now, "g")
	if eng.PendingSeq() != "g" || eng.PendingCount() != 3 {
		t.Fatalf("after 3g: seq=%q count=%d, want g & 3", eng.PendingSeq(), eng.PendingCount())
	}
	if act, ok := eng.Dispatch(now, "g"); !ok || act != vim.ActionNavTop {
		t.Fatalf("3gg = (%q, %v), want nav.top", act, ok)
	}
	if len(calls) != 1 || calls[0].count != "3" {
		t.Fatalf("3gg call = %+v, want count=3", calls)
	}

	// <Esc> clears both pendingCount and pendingSeq.
	_, _ = eng.Dispatch(now, "7")
	_, _ = eng.Dispatch(now, "g")
	if act, ok := eng.Dispatch(now, "<Esc>"); !ok || act != "" {
		t.Fatalf("<Esc> cancel = (%q, %v), want ('', true)", act, ok)
	}
	if eng.PendingSeq() != "" || eng.PendingCount() != 0 {
		t.Fatalf("after <Esc>: seq=%q count=%d, want empty & 0", eng.PendingSeq(), eng.PendingCount())
	}

	// Static rule Args map must never be mutated when count is injected.
	staticArgs := map[string]string{"extra": "keep"}
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeVisual,
		Context:  vim.CtxGlobal,
		Sequence: "j",
		ActionID: vim.ActionNavDown,
		Args:     staticArgs,
	})
	eng.SetMode(vim.ModeVisual)
	calls = nil
	_, _ = eng.Dispatch(now, "4")
	_, _ = eng.Dispatch(now, "j")
	if _, mutated := staticArgs["count"]; mutated {
		t.Fatalf("static rule Args map was mutated: %+v", staticArgs)
	}
	if len(calls) != 1 || calls[0].count != "4" || calls[0].extra != "keep" {
		t.Fatalf("visual 4j call = %+v, want count=4 extra=keep", calls)
	}
}

func TestColemakNoremapInvariant(t *testing.T) {
	reg := vim.NewActionRegistry()
	var navUpCounts []string
	var enteredInsert bool

	reg.Register(vim.ActionNavUp, "up", func(args map[string]string) error {
		navUpCounts = append(navUpCounts, args["count"])
		return nil
	})
	reg.Register(vim.ActionModeInsert, "insert", func(map[string]string) error {
		enteredInsert = true
		return nil
	})
	reg.Register(vim.ActionNavLineStart, "line start", func(map[string]string) error {
		return nil
	})
	reg.Register(vim.ActionNavLineEnd, "line end", func(map[string]string) error {
		return nil
	})
	reg.Register(vim.ActionCommandOpen, "command", func(map[string]string) error {
		return nil
	})

	eng := vim.NewEngine(reg)
	eng.SetPreset(vim.PresetColemakNEUI)
	// Override U with noremap (Remap: false) RHS "5k", exactly matching xinghe98/neovim_lua!
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "U",
		RHS:      "5k",
		Remap:    false,
	})

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// Sanity check: in Colemak-NEUI, pressing 'k' directly triggers mode.insert.
	if act, ok := eng.Dispatch(now, "k"); !ok || act != vim.ActionModeInsert || !enteredInsert {
		t.Fatalf("direct Colemak k = (%q, %v, enteredInsert=%v), want mode.insert", act, ok, enteredInsert)
	}
	enteredInsert = false

	// Crucial invariant: pressing 'U' (noremap -> "5k") MUST resolve "5k" against
	// BuiltinBaseCanonicalRules() (count="5" + nav.up), NEVER Colemak's k -> mode.insert!
	if act, ok := eng.Dispatch(now, "U"); !ok || act != vim.ActionNavUp {
		t.Fatalf("Colemak noremap U->5k = (%q, %v), want %q", act, ok, vim.ActionNavUp)
	}
	if enteredInsert || eng.Mode() != vim.ModeNormal {
		t.Fatalf("Colemak U->5k leaked into INSERT: enteredInsert=%v mode=%s", enteredInsert, eng.Mode())
	}
	if !slices.Equal(navUpCounts, []string{"5"}) {
		t.Fatalf("Colemak U->5k counts = %v, want [5]", navUpCounts)
	}

	// Count multiplication: 2U -> 2 * 5 = 10 steps up!
	_, _ = eng.Dispatch(now, "2")
	if act, ok := eng.Dispatch(now, "U"); !ok || act != vim.ActionNavUp {
		t.Fatalf("Colemak 2U = (%q, %v), want %q", act, ok, vim.ActionNavUp)
	}
	if !slices.Equal(navUpCounts, []string{"5", "10"}) {
		t.Fatalf("Colemak 2U counts = %v, want [5 10]", navUpCounts)
	}

	// Built-in Colemak noremap N -> 0, I -> $, ; -> :
	if act, ok := eng.Dispatch(now, "N"); !ok || act != vim.ActionNavLineStart {
		t.Fatalf("Colemak N = (%q, %v), want %q", act, ok, vim.ActionNavLineStart)
	}
	if act, ok := eng.Dispatch(now, "I"); !ok || act != vim.ActionNavLineEnd {
		t.Fatalf("Colemak I = (%q, %v), want %q", act, ok, vim.ActionNavLineEnd)
	}
	if act, ok := eng.Dispatch(now, ";"); !ok || act != vim.ActionCommandOpen {
		t.Fatalf("Colemak ; = (%q, %v), want %q", act, ok, vim.ActionCommandOpen)
	}
}

func TestRemapChainingAndCycleProtection(t *testing.T) {
	reg := vim.NewActionRegistry()
	var counts []string
	reg.Register(vim.ActionNavUp, "up", func(args map[string]string) error {
		counts = append(counts, args["count"])
		return nil
	})

	eng := vim.NewEngine(reg)
	eng.SetPreset(vim.PresetColemakNEUI) // 'u' is nav.up in Colemak
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// remap = true resolves against active Colemak table ('u' -> nav.up).
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "H",
		RHS:      "5u",
		Remap:    true,
	})
	if act, ok := eng.Dispatch(now, "H"); !ok || act != vim.ActionNavUp || !slices.Equal(counts, []string{"5"}) {
		t.Fatalf("remap H->5u = (%q, %v, counts=%v), want nav.up & [5]", act, ok, counts)
	}

	// Programmatic cycle a -> b, b -> a (remap=true): caught both statically and at runtime depth cap!
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "a",
		RHS:      "b",
		Remap:    true,
	})
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "b",
		RHS:      "a",
		Remap:    true,
	})

	cycleDiags := eng.ValidateRemapCycles()
	if len(cycleDiags) == 0 || cycleDiags[0].Code != "ERR_REMAP_CYCLE" {
		t.Fatalf("ValidateRemapCycles() = %+v, want ERR_REMAP_CYCLE", cycleDiags)
	}

	// Triggering 'a' at runtime hits maxRemapDepth=16 cleanly without infinite recursion.
	_, handled := eng.Dispatch(now, "a")
	if !handled || !errors.Is(eng.LastError(), vim.ErrRemapDepthExceeded) {
		t.Fatalf("runtime cycle dispatch: handled=%v err=%v, want ErrRemapDepthExceeded", handled, eng.LastError())
	}
	if diags := eng.Diagnostics(); len(diags) == 0 || diags[0].Code != "ERR_REMAP_CYCLE" {
		t.Fatalf("expected runtime ERR_REMAP_CYCLE diagnostic, got %+v", diags)
	}
}

func TestPipelineExecutionErrorShortCircuitAndUnbind(t *testing.T) {
	reg := vim.NewActionRegistry()
	var steps []string
	var failStep2 bool

	reg.Register("step.one", "one", func(args map[string]string) error {
		steps = append(steps, "one:"+args["submit"]+":"+args["count"])
		return nil
	})
	reg.Register("step.two", "two", func(args map[string]string) error {
		steps = append(steps, "two:"+args["count"])
		if failStep2 {
			return errors.New("boom")
		}
		return nil
	})
	reg.Register("step.three", "three", func(map[string]string) error {
		steps = append(steps, "three")
		return nil
	})
	reg.Register(vim.ActionToggleSidebar, "sidebar", func(map[string]string) error {
		steps = append(steps, "sidebar")
		return nil
	})
	reg.Register(vim.ActionPaneRight, "right", func(map[string]string) error {
		steps = append(steps, "right")
		return nil
	})

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxDiff,
		Sequence: "<Leader>aS",
		Pipeline: []vim.ActionStep{
			{Action: "step.one", Args: map[string]string{"submit": "true"}},
			{Action: "step.two"},
			{Action: "step.three"},
		},
	})

	eng.SetContext(vim.CtxDiff)
	_, _ = eng.Dispatch(now, "2")
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "a")
	if act, ok := eng.Dispatch(now, "S"); !ok || act != "step.three" {
		t.Fatalf("pipeline <Leader>aS = (%q, %v), want step.three", act, ok)
	}
	if !slices.Equal(steps, []string{"one:true:2", "two:2", "three"}) {
		t.Fatalf("pipeline steps = %v", steps)
	}

	// Error short-circuit: step.two fails -> step.three MUST NOT execute.
	steps = nil
	failStep2 = true
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "a")
	_, _ = eng.Dispatch(now, "S")
	if eng.LastError() == nil || eng.LastError().Error() != "boom" {
		t.Fatalf("expected pipeline error 'boom', got %v", eng.LastError())
	}
	if !slices.Equal(steps, []string{"one:true:1", "two:1"}) {
		t.Fatalf("short-circuited steps = %v, want [one:true:1 two:1]", steps)
	}

	// Unbind preset "tt" and "<Leader>l": prefixes recalculate cleanly.
	if !eng.HasActiveBinding("t") {
		t.Fatal("expected 't' to be an active prefix before unbinding 'tt'")
	}
	eng.Unbind(vim.ModeNormal, vim.CtxGlobal, "tt")
	eng.Unbind(vim.ModeNormal, vim.CtxGlobal, "<Leader>l")

	if eng.HasActiveBinding("t") {
		t.Fatal("expected 't' prefix removed after unbinding 'tt'")
	}
	if _, ok := eng.Dispatch(now, "t"); ok {
		t.Fatal("expected 't' not handled after unbinding 'tt'")
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if _, ok := eng.Dispatch(now, "l"); ok {
		t.Fatal("expected '<Space>l' unbound after Unbind(<Leader>l)")
	}
}

func TestMatchLogicalVsPhysicalDispatchEvent(t *testing.T) {
	reg := vim.NewActionRegistry()
	reg.Register(vim.ActionNavUp, "up", func(map[string]string) error { return nil })
	reg.Register(vim.ActionNavDown, "down", func(map[string]string) error { return nil })

	eng := vim.NewEngine(reg) // PresetQwertyHJKL + MatchLogical
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// OS Colemak produces LogicalKey="e" on physical QWERTY "k" position.
	ev := vim.KeyEvent{LogicalKey: "e", PhysicalKey: "k"}
	if act, ok := eng.DispatchEvent(now, ev); ok || act != "" {
		t.Fatalf("MatchLogical on (logical=e, physical=k) = (%q, %v), want unhandled", act, ok)
	}

	// Switching to MatchPhysical uses PhysicalKey="k" -> nav.up!
	eng.SetMatchMode(vim.MatchPhysical)
	if eng.MatchMode() != vim.MatchPhysical {
		t.Fatalf("MatchMode() = %q, want physical", eng.MatchMode())
	}
	if act, ok := eng.DispatchEvent(now, ev); !ok || act != vim.ActionNavUp {
		t.Fatalf("MatchPhysical on (logical=e, physical=k) = (%q, %v), want nav.up", act, ok)
	}

	// W3C scan code ("KeyJ") and empty PhysicalKey fallback to LogicalKey.
	if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "n", PhysicalKey: "KeyJ"}); !ok || act != vim.ActionNavDown {
		t.Fatalf("MatchPhysical on KeyJ = (%q, %v), want nav.down", act, ok)
	}
	if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "j", PhysicalKey: ""}); !ok || act != vim.ActionNavDown {
		t.Fatalf("MatchPhysical fallback to LogicalKey = (%q, %v), want nav.down", act, ok)
	}
}

func TestWhichKeyDelayAndPendingHints(t *testing.T) {
	reg := vim.NewActionRegistry()
	reg.Register("custom.reg_desc", "From Registry", nil)

	eng := vim.NewEngine(reg)
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxDiff,
		Sequence: "<Leader>z",
		ActionID: "custom.reg_desc",
	})
	eng.Unbind(vim.ModeNormal, vim.CtxGlobal, "<Leader>l")

	t0 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	if eng.WhichKeyDelay() != 250*time.Millisecond {
		t.Fatalf("default WhichKeyDelay = %v, want 250ms", eng.WhichKeyDelay())
	}
	if eng.ShouldShowWhichKey(t0) || eng.PendingHints() != nil {
		t.Fatal("which-key should be inactive when no prefix is pending")
	}

	eng.SetContext(vim.CtxDiff)
	_, _ = eng.Dispatch(t0, "<Space>")
	if eng.ShouldShowWhichKey(t0.Add(249 * time.Millisecond)) {
		t.Fatal("ShouldShowWhichKey should be false at 249ms")
	}
	if !eng.ShouldShowWhichKey(t0.Add(250 * time.Millisecond)) {
		t.Fatal("ShouldShowWhichKey should be true at 250ms")
	}

	hints := eng.PendingHints()
	// Expected keys under <Space> in CtxDiff (with <Space>l unbound):
	// d (+d for <Space>do), g (+g for <Space>gd), h, j, k, o (+o for <Space>ot),
	// p (+p for <Space>pe), s (+s for <Space>sh/<Space>sv), t (+t for <Space>tx), z (From Registry).
	var gotKeys []string
	hintMap := make(map[string]vim.KeyHint)
	for _, h := range hints {
		gotKeys = append(gotKeys, h.Key)
		hintMap[h.Key] = h
	}
	wantKeys := []string{"d", "g", "h", "j", "k", "o", "p", "s", "t", "z"}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("PendingHints keys = %v, want sorted %v", gotKeys, wantKeys)
	}
	for _, groupKey := range []string{"d", "g", "o", "p", "s", "t"} {
		if !hintMap[groupKey].IsGroup {
			t.Fatalf("expected %q to have IsGroup=true: %+v", groupKey, hintMap[groupKey])
		}
	}
	if hintMap["h"].IsGroup || hintMap["h"].ActionID != vim.ActionPaneLeft {
		t.Fatalf("unexpected h hint: %+v", hintMap["h"])
	}
	if hintMap["z"].Label != "From Registry" {
		t.Fatalf("expected registry fallback label 'From Registry', got %q", hintMap["z"].Label)
	}
}

func TestFlashJumpSmartcaseConflictFreeLabelsAndInteractiveSession(t *testing.T) {
	sources := []vim.FlashSource{
		{ID: "s1", Text: "sha and shr and shx"},
		{ID: "s2", Text: "ShaUpper"},
	}

	if got := vim.ComputeFlashTargets(sources, "", vim.PresetColemakNEUI); got != nil {
		t.Fatalf("empty query targets = %+v, want nil", got)
	}

	// Lowercase query "sh" uses smartcase (case-insensitive) -> matches 4 occurrences!
	// Next chars after "sh" are 'a', 'r', 'x', 'a' -> 'a', 'r', 'x' MUST be skipped in Colemak pool ("arstdhneio...")!
	targets := vim.ComputeFlashTargets(sources, "sh", vim.PresetColemakNEUI)
	if len(targets) != 4 {
		t.Fatalf("smartcase lowercase 'sh' count = %d, want 4", len(targets))
	}
	for _, tgt := range targets {
		if tgt.Label == "a" || tgt.Label == "r" || tgt.Label == "x" {
			t.Fatalf("conflict-free invariant violated: label %q collides with next char in %+v", tgt.Label, targets)
		}
	}
	if targets[0].Label != "s" || targets[1].Label != "t" || targets[2].Label != "d" || targets[3].Label != "h" {
		t.Fatalf("unexpected Colemak labels after skipping a/r: %+v", targets)
	}

	// Uppercase rune in query ("Sh") activates case-sensitive smartcase -> matches only "ShaUpper".
	csTargets := vim.ComputeFlashTargets(sources, "Sh", vim.PresetQwertyHJKL)
	if len(csTargets) != 1 || csTargets[0].SourceID != "s2" || csTargets[0].ByteOffset != 0 || csTargets[0].MatchLen != 2 {
		t.Fatalf("smartcase uppercase 'Sh' = %+v, want single match in s2", csTargets)
	}
	// Next char in "ShaUpper" after "Sh" is 'a' -> Qwerty pool ("asdf...") skips 'a' and assigns 's'!
	if csTargets[0].Label != "s" {
		t.Fatalf("expected Qwerty label 's' (skipping 'a'), got %q", csTargets[0].Label)
	}

	// Interactive StartFlash & HandleFlashKey session.
	eng := vim.NewEngine(nil)
	eng.SetPreset(vim.PresetColemakNEUI)
	var jumpedTo *vim.FlashTarget
	eng.StartFlash(sources, func(ft vim.FlashTarget) {
		jumpedTo = &ft
	})
	if eng.Mode() != vim.ModeOverlay || eng.FlashQuery() != "" {
		t.Fatalf("after StartFlash: mode=%s query=%q", eng.Mode(), eng.FlashQuery())
	}

	_, active := eng.HandleFlashKey("s")
	if !active || eng.FlashQuery() != "s" {
		t.Fatalf("after 's': active=%v query=%q", active, eng.FlashQuery())
	}
	_, active = eng.HandleFlashKey("h")
	if !active || eng.FlashQuery() != "sh" || len(eng.FlashTargets()) != 4 {
		t.Fatalf("after 'sh': active=%v query=%q targets=%d", active, eng.FlashQuery(), len(eng.FlashTargets()))
	}

	// Typing 'r' (the continuation of "shr") MUST refine query to "shr", NOT jump!
	hit, active := eng.HandleFlashKey("r")
	if hit != nil || !active || eng.FlashQuery() != "shr" || len(eng.FlashTargets()) != 1 {
		t.Fatalf("typing continuation 'r' = (hit=%+v, active=%v, query=%q, targets=%d)", hit, active, eng.FlashQuery(), len(eng.FlashTargets()))
	}

	// <Backspace> restores query to "sh" with 4 targets.
	_, active = eng.HandleFlashKey("<Backspace>")
	if !active || eng.FlashQuery() != "sh" || len(eng.FlashTargets()) != 4 {
		t.Fatalf("after <Backspace>: query=%q targets=%d", eng.FlashQuery(), len(eng.FlashTargets()))
	}

	// Pressing label "t" jumps to 2nd match ("shr" at ByteOffset=8 in s1) and returns to ModeNormal.
	hit, active = eng.HandleFlashKey("t")
	if active || hit == nil || jumpedTo == nil || hit.ByteOffset != 8 || eng.Mode() != vim.ModeNormal {
		t.Fatalf("jump 't' = (hit=%+v, jumpedTo=%+v, active=%v, mode=%s)", hit, jumpedTo, active, eng.Mode())
	}

	// Starting Flash again and pressing <Esc> cancels cleanly back to ModeNormal.
	eng.StartFlash(sources, nil)
	_, _ = eng.HandleFlashKey("s")
	hit, active = eng.HandleFlashKey("<Esc>")
	if hit != nil || active || eng.Mode() != vim.ModeNormal || eng.FlashQuery() != "" {
		t.Fatalf("after <Esc>: hit=%+v active=%v mode=%s query=%q", hit, active, eng.Mode(), eng.FlashQuery())
	}
}

func TestLifecycleHooksAndModeChangedEventBus(t *testing.T) {
	reg := vim.NewActionRegistry()
	var events []string

	reg.Register("hook.mode_log", "log mode", func(args map[string]string) error {
		events = append(events, args["prev_mode"]+"->"+args["mode"])
		return nil
	})
	reg.Register("hook.approval", "notify approval", func(args map[string]string) error {
		events = append(events, "approval:"+args["harness"]+":"+args["context"])
		return nil
	})

	eng := vim.NewEngine(reg)
	eng.RegisterHook(vim.HookRule{
		Event:  vim.HookModeChanged,
		Filter: vim.HookFilter{Context: "*"},
		Pipeline: []vim.ActionStep{
			{Action: "hook.mode_log"},
		},
	})
	eng.RegisterHook(vim.HookRule{
		Event:  vim.HookApprovalRequested,
		Filter: vim.HookFilter{Context: "chat", Harness: "codex"},
		Pipeline: []vim.ActionStep{
			{Action: "hook.approval"},
		},
	})

	// SetMode emits HookModeChanged only when mode actually changes.
	eng.SetMode(vim.ModeNormal) // unchanged -> no emission
	eng.SetMode(vim.ModeInsert)
	eng.SetMode(vim.ModeNormal)

	// Filtered hook matches codex in chat, ignores claude.
	if err := eng.EmitHook(vim.HookApprovalRequested, map[string]string{"harness": "claude"}); err != nil {
		t.Fatalf("EmitHook(claude): %v", err)
	}
	if err := eng.EmitHook(vim.HookApprovalRequested, map[string]string{"harness": "codex"}); err != nil {
		t.Fatalf("EmitHook(codex): %v", err)
	}

	want := []string{"NORMAL->INSERT", "INSERT->NORMAL", "approval:codex:chat"}
	if !slices.Equal(events, want) {
		t.Fatalf("hook events = %v, want %v", events, want)
	}
}

func TestLoadTOMLHotReloadAndAtomicRollback(t *testing.T) {
	reg := vim.NewActionRegistry()
	var fired []string
	for _, id := range []string{
		vim.ActionDiffSendAllNotes,
		vim.ActionPaneUp,
		vim.ActionPaneRight,
		vim.ActionModeInsert,
		"ui.notify_approval",
	} {
		id := id
		reg.Register(id, id, func(args map[string]string) error {
			fired = append(fired, id+":"+args["submit"])
			return nil
		})
	}

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	validKeymap := []byte(`
preset = "colemak-neui"
leader = "<Space>"
which_key_delay_ms = 180
match_mode = "physical"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>i"
unbind = true

[[bind]]
mode = "NORMAL"
context = "diff"
keys = "<Leader>aS"
pipeline = [
  { action = "diff.annotations_send_all", args = { submit = "true" } },
  { action = "pane.focus_up" }
]
`)
	validHooks := []byte(`
[[hook]]
event = "ApprovalRequested"
filter = { context = "*" }
pipeline = [
  { action = "ui.notify_approval" }
]
`)

	diags, err := eng.LoadTOML(validKeymap, validHooks)
	if err != nil || len(diags) != 0 {
		t.Fatalf("valid LoadTOML failed: err=%v diags=%+v", err, diags)
	}
	if eng.Preset() != vim.PresetColemakNEUI || eng.WhichKeyDelay() != 180*time.Millisecond || eng.MatchMode() != vim.MatchPhysical {
		t.Fatalf("unexpected engine config after LoadTOML: preset=%s delay=%v match=%s",
			eng.Preset(), eng.WhichKeyDelay(), eng.MatchMode())
	}

	// Verify custom pipeline and unbind from validKeymap are live.
	eng.SetContext(vim.CtxDiff)
	_, _ = eng.Dispatch(now, "<Space>")
	if _, ok := eng.Dispatch(now, "i"); ok {
		t.Fatal("expected <Leader>i unbound in Colemak after validKeymap")
	}
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "a")
	if act, ok := eng.Dispatch(now, "S"); !ok || act != vim.ActionPaneUp {
		t.Fatalf("<Leader>aS = (%q, %v), want %q", act, ok, vim.ActionPaneUp)
	}
	if !slices.Equal(fired, []string{"diff.annotations_send_all:true", "pane.focus_up:"}) {
		t.Fatalf("fired = %v", fired)
	}

	assertRollbackIntact := func(caseName string) {
		t.Helper()
		if eng.Preset() != vim.PresetColemakNEUI {
			t.Fatalf("%s: preset mutated to %s", caseName, eng.Preset())
		}
		if eng.WhichKeyDelay() != 180*time.Millisecond {
			t.Fatalf("%s: whichKeyDelay mutated to %v", caseName, eng.WhichKeyDelay())
		}
		if eng.MatchMode() != vim.MatchPhysical {
			t.Fatalf("%s: matchMode mutated to %s", caseName, eng.MatchMode())
		}
		if len(eng.Hooks()) != 1 {
			t.Fatalf("%s: hooks mutated to %+v", caseName, eng.Hooks())
		}
		fired = nil
		eng.SetContext(vim.CtxDiff)
		_, _ = eng.Dispatch(now, "<Space>")
		_, _ = eng.Dispatch(now, "a")
		if act, ok := eng.Dispatch(now, "S"); !ok || act != vim.ActionPaneUp {
			t.Fatalf("%s: previous valid <Leader>aS binding lost: (%q, %v)", caseName, act, ok)
		}
	}

	// 1. Invalid TOML syntax -> Line > 0 + atomic rollback.
	syntaxBad := []byte("preset = \"qwerty-hjkl\"\n[[bind]\nmode = \"NORMAL\"\n")
	diags, err = eng.LoadTOML(syntaxBad, nil)
	if err == nil || len(diags) == 0 || diags[0].Line <= 0 || diags[0].Code != "ERR_TOML_SYNTAX" {
		t.Fatalf("syntax error LoadTOML = (diags=%+v, err=%v), want ERR_TOML_SYNTAX with Line>0", diags, err)
	}
	assertRollbackIntact("syntax error")

	// 2. Unknown mode -> Line > 0 + atomic rollback.
	unknownModeTOML := []byte(`
preset = "qwerty-hjkl"

[[bind]]
mode = "BOGUS_MODE"
keys = "j"
action = "nav.down"
`)
	diags, err = eng.LoadTOML(unknownModeTOML, nil)
	if err == nil || len(diags) == 0 || diags[0].Line != 5 || diags[0].Code != "ERR_UNKNOWN_MODE" {
		t.Fatalf("unknown mode LoadTOML = (diags=%+v, err=%v), want ERR_UNKNOWN_MODE at line 5", diags, err)
	}
	assertRollbackIntact("unknown mode")

	// 3. Remap cycle -> ERR_REMAP_CYCLE with Line > 0 + atomic rollback.
	cycleTOML := []byte(`
preset = "qwerty-hjkl"

[[bind]]
mode = "NORMAL"
keys = "a"
rhs = "b"
remap = true

[[bind]]
mode = "NORMAL"
keys = "b"
rhs = "a"
remap = true
`)
	diags, err = eng.LoadTOML(cycleTOML, nil)
	if err == nil || len(diags) == 0 || diags[0].Line <= 0 || diags[0].Code != "ERR_REMAP_CYCLE" {
		t.Fatalf("cycle LoadTOML = (diags=%+v, err=%v), want ERR_REMAP_CYCLE with Line>0", diags, err)
	}
	assertRollbackIntact("remap cycle")

	// 4. Invalid hooks.toml coupled with valid keymap.toml -> rolls back BOTH atomically!
	badHooks := []byte(`
[[hook]]
event = "UnknownLifecycleEvent"
pipeline = [{ action = "ui.notify_approval" }]
`)
	diags, err = eng.LoadTOML([]byte(`preset = "qwerty-hjkl"`), badHooks)
	if err == nil || len(diags) == 0 || diags[0].Line != 3 || diags[0].Code != "ERR_UNKNOWN_HOOK_EVENT" {
		t.Fatalf("bad hooks LoadTOML = (diags=%+v, err=%v), want ERR_UNKNOWN_HOOK_EVENT at line 3", diags, err)
	}
	assertRollbackIntact("bad hooks atomic rollback")

	// 5. Clean reload clears diagnostics back to nil.
	diags, err = eng.LoadTOML(validKeymap, validHooks)
	if err != nil || len(diags) != 0 || eng.Diagnostics() != nil {
		t.Fatalf("clean reload after errors failed: err=%v diags=%+v stored=%+v", err, diags, eng.Diagnostics())
	}
}

func TestWhichKeyReadingPastChordTimeoutInsertShortcutsAndAlwaysOffIME(t *testing.T) {
	reg := vim.NewActionRegistry()
	var approvedOnce, denied, focusedRight, openedPicker int
	reg.Register(vim.ActionApprovalOnce, "Approve once", func(map[string]string) error {
		approvedOnce++
		return nil
	})
	reg.Register(vim.ActionApprovalDeny, "Deny", func(map[string]string) error {
		denied++
		return nil
	})
	reg.Register(vim.ActionPaneRight, "Focus right pane", func(map[string]string) error {
		focusedRight++
		return nil
	})
	reg.Register(vim.ActionPickerOpen, "Open picker", func(map[string]string) error {
		openedPicker++
		return nil
	})

	eng := vim.NewEngine(reg)
	t0 := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// 1. P0-2: After <Space> opens which-key (250ms), waiting 1.5s (> 900ms chordTimeout)
	// must NOT silently expire into top-level NORMAL keys such as 'y' (approval.approve_once)
	// or 'd' (approval.deny).
	_, _ = eng.Dispatch(t0, "<Space>")
	later := t0.Add(1500 * time.Millisecond)
	if !eng.ShouldShowWhichKey(later) {
		t.Fatal("expected which-key to remain visible while user reads hints")
	}
	if act, handled := eng.Dispatch(later, "y"); handled || act != "" || approvedOnce != 0 {
		t.Fatalf("pressing unbound 'y' after which-key wait must cancel prefix without firing approval.approve_once: act=%q handled=%v approvedOnce=%d", act, handled, approvedOnce)
	}
	if eng.PendingSeq() != "" {
		t.Fatalf("expected pendingSeq cleared after invalid suffix, got %q", eng.PendingSeq())
	}

	// Pressing 'd' enters nested <Space>d group (for <Space>do) without firing approval.deny,
	// and a subsequent unbound 'd' after another 1.5s cancels cleanly without firing approval.deny.
	_, _ = eng.Dispatch(t0, "<Space>")
	if act, handled := eng.Dispatch(later, "d"); !handled || act != "" || denied != 0 || eng.PendingSeq() != "<Space>d" {
		t.Fatalf("pressing 'd' after <Space> should buffer <Space>d prefix without firing approval.deny: act=%q handled=%v denied=%d pending=%q", act, handled, denied, eng.PendingSeq())
	}
	if act, handled := eng.Dispatch(later.Add(1500*time.Millisecond), "d"); handled || act != "" || denied != 0 {
		t.Fatalf("pressing unbound 'd' after <Space>d wait must cancel prefix without firing approval.deny: act=%q handled=%v denied=%d", act, handled, denied)
	}
	if eng.PendingSeq() != "" {
		t.Fatalf("expected pendingSeq cleared after invalid <Space>dd suffix, got %q", eng.PendingSeq())
	}

	// Pressing a valid suffix ('l') even 1.5s later executes pane.focus_right cleanly.
	_, _ = eng.Dispatch(t0, "<Space>")
	if act, handled := eng.Dispatch(later, "l"); !handled || act != vim.ActionPaneRight || focusedRight != 1 {
		t.Fatalf("pressing 'l' after 1.5s should still complete <Space>l -> pane.focus_right: act=%q handled=%v count=%d", act, handled, focusedRight)
	}

	// 2. P1-8: <Cmd-p> and drawer shortcuts work in INSERT mode, while ModeTerminal stays unaffected.
	eng.SetMode(vim.ModeInsert)
	eng.SetContext(vim.CtxComposer)
	if !eng.HasActiveBinding("<Cmd-p>") || !eng.HasActiveBinding("<Cmd-b>") || !eng.HasActiveBinding("<Cmd-j>") || !eng.HasActiveBinding("<Cmd-\\>") || !eng.HasActiveBinding("<Cmd-n>") {
		t.Fatal("expected global <Cmd-*> panel/picker shortcuts active in INSERT mode")
	}
	if act, ok := eng.Dispatch(later, "<Cmd-p>"); !ok || act != vim.ActionPickerOpen || openedPicker != 1 {
		t.Fatalf("<Cmd-p> in INSERT mode = (%q, %v, %d), want ActionPickerOpen", act, ok, openedPicker)
	}
	eng.SetMode(vim.ModeTerminal)
	if eng.HasActiveBinding("<Cmd-\\>") || eng.ShouldShowWhichKey(later) {
		t.Fatal("expected <Cmd-\\> and which-key disabled in TERMINAL mode")
	}

	// 3. P2-5: SetDefaultSessionIME(false) implements ime_mode = "always_off" unless toggled per-session.
	eng.SetMode(vim.ModeInsert)
	eng.SetDefaultSessionIME(false)
	if eng.EffectiveIME("sess-new", "") {
		t.Fatal("expected IME disabled by default when defaultSessionIME=false")
	}
	eng.ToggleSessionIME("sess-new")
	if !eng.EffectiveIME("sess-new", "") {
		t.Fatal("expected manual ToggleSessionIME to override defaultSessionIME=false")
	}
}

func TestHookListenersAndRecursionLimit(t *testing.T) {
	reg := vim.NewActionRegistry()
	var order []string
	reg.Register("hook.toml_step", "toml step", func(args map[string]string) error {
		order = append(order, "toml:"+args["harness"])
		return nil
	})

	eng := vim.NewEngine(reg)
	eng.RegisterHook(vim.HookRule{
		Event:    vim.HookTurnStarted,
		Pipeline: []vim.ActionStep{{Action: "hook.toml_step"}},
	})

	// Replaceable ID + cloned meta isolation between listeners.
	eng.AddHookListener("l1", func(ev vim.HookEvent, meta map[string]string) error {
		order = append(order, "old-l1")
		return nil
	})
	eng.AddHookListener("l1", func(ev vim.HookEvent, meta map[string]string) error {
		order = append(order, "l1:"+string(ev)+":"+meta["harness"])
		meta["harness"] = "mutated"
		return nil
	})
	eng.AddHookListener("l2", func(ev vim.HookEvent, meta map[string]string) error {
		order = append(order, "l2:"+meta["harness"])
		return nil
	})

	if err := eng.EmitHook(vim.HookTurnStarted, map[string]string{"harness": "codex"}); err != nil {
		t.Fatalf("EmitHook failed: %v", err)
	}
	want := []string{"toml:codex", "l1:TurnStarted:codex", "l2:codex"}
	if !slices.Equal(order, want) {
		t.Fatalf("hook listener order = %v, want %v", order, want)
	}

	// Error stops subsequent listeners.
	boom := errors.New("listener boom")
	var l3Called bool
	eng.RemoveHookListener("l1")
	eng.AddHookListener("err", func(ev vim.HookEvent, meta map[string]string) error {
		return boom
	})
	eng.AddHookListener("l3", func(ev vim.HookEvent, meta map[string]string) error {
		l3Called = true
		return nil
	})
	if err := eng.EmitHook(vim.HookTurnStarted, nil); !errors.Is(err, boom) {
		t.Fatalf("EmitHook error = %v, want %v", err, boom)
	}
	if l3Called {
		t.Fatal("expected subsequent hook listener l3 not to run after error")
	}

	// ClearHookListeners + recursion depth limit = 8.
	eng.ClearHookListeners()
	var depthCount int
	eng.AddHookListener("recurse", func(ev vim.HookEvent, meta map[string]string) error {
		depthCount++
		return eng.EmitHook(vim.HookModeChanged, meta)
	})
	err := eng.EmitHook(vim.HookModeChanged, nil)
	if err == nil || !strings.Contains(err.Error(), "maximum hook recursion depth (8) exceeded") {
		t.Fatalf("expected maxHookDepth=8 error, got %v", err)
	}
	if depthCount != 8 {
		t.Fatalf("listener recursion count = %d, want 8", depthCount)
	}
}

func TestRegistryUnregisterAndPluginBindingsTOMLIsolation(t *testing.T) {
	reg := vim.NewActionRegistry()
	var fired []string
	for _, id := range []string{"toml.act", "plugin.act", "extra.act", vim.ActionNavDown} {
		id := id
		reg.Register(id, id, func(args map[string]string) error {
			fired = append(fired, id)
			return nil
		})
	}

	if !reg.Has("extra.act") {
		t.Fatal("expected extra.act registered")
	}
	reg.Unregister("extra.act")
	if reg.Has("extra.act") {
		t.Fatal("expected extra.act unregistered")
	}
	if err := reg.Execute("extra.act", nil); err == nil {
		t.Fatal("expected Execute on unregistered action to return error")
	}

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	toml1 := []byte(`
preset = "qwerty-hjkl"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>t"
action = "toml.act"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>k"
action = "toml.act"
`)
	if diags, err := eng.LoadTOMLNamed("keymap.toml", toml1, "hooks.toml", nil); err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOMLNamed toml1 failed: err=%v diags=%+v", err, diags)
	}

	// Set pending state and ensure SetPluginBindings clears it and layers plugin > custom > preset.
	_, _ = eng.Dispatch(now, "3")
	_, _ = eng.Dispatch(now, "<Space>")
	if eng.PendingSeq() == "" || eng.PendingCount() != 3 {
		t.Fatalf("expected pending state before SetPluginBindings, got seq=%q count=%d", eng.PendingSeq(), eng.PendingCount())
	}

	eng.SetPluginBindings([]vim.BindingRule{
		{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: "<Leader>t",
			ActionID: "plugin.act",
		},
		{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: "<Leader>p",
			ActionID: "plugin.act",
		},
		{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: "<Leader>q",
			ActionID: "plugin.act",
		},
	})
	if eng.PendingSeq() != "" || eng.PendingCount() != 0 {
		t.Fatalf("expected SetPluginBindings to clear pending state, got seq=%q count=%d", eng.PendingSeq(), eng.PendingCount())
	}

	// <Leader>t resolves to plugin.act (overrides TOML), <Leader>k stays toml.act.
	fired = nil
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "plugin.act" {
		t.Fatalf("<Leader>t = (%q, %v), want plugin.act", act, ok)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "k"); !ok || act != "toml.act" {
		t.Fatalf("<Leader>k = (%q, %v), want toml.act", act, ok)
	}

	// Reloading valid keymap.toml updates customRules while preserving pluginRules on top.
	toml2 := []byte(`
preset = "qwerty-hjkl"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>t"
action = "toml.act"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>m"
action = "toml.act"
`)
	if diags, err := eng.LoadTOMLNamed("keymap.toml", toml2, "hooks.toml", nil); err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOMLNamed toml2 failed: err=%v diags=%+v", err, diags)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "plugin.act" {
		t.Fatalf("after toml2 reload, <Leader>t = (%q, %v), want plugin.act preserved", act, ok)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "p"); !ok || act != "plugin.act" {
		t.Fatalf("after toml2 reload, <Leader>p = (%q, %v), want plugin.act preserved", act, ok)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "q"); !ok || act != "plugin.act" {
		t.Fatalf("after toml2 reload, <Leader>q = (%q, %v), want plugin.act preserved", act, ok)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "m"); !ok || act != "toml.act" {
		t.Fatalf("after toml2 reload, <Leader>m = (%q, %v), want toml.act", act, ok)
	}

	// Invalid keymap.toml preserves both customRules and pluginRules atomically.
	if diags, err := eng.LoadTOMLNamed("keymap.toml", []byte(`preset = "bad"`), "hooks.toml", nil); err == nil || len(diags) == 0 {
		t.Fatalf("expected invalid TOML to fail, got err=%v diags=%+v", err, diags)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "plugin.act" {
		t.Fatalf("after failed reload, <Leader>t = (%q, %v), want plugin.act", act, ok)
	}

	// Clearing plugin bindings restores TOML customRules and built-in prefixes underneath!
	eng.SetPluginBindings(nil)
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "toml.act" {
		t.Fatalf("after clearing pluginRules, <Leader>t = (%q, %v), want toml.act", act, ok)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "p"); !ok || act != "" || eng.PendingSeq() != "<Space>p" {
		t.Fatalf("expected <Leader>p to revert to built-in <Space>p prefix after SetPluginBindings(nil), got act=%q ok=%v pending=%q", act, ok, eng.PendingSeq())
	}
	eng.ClearPending()
	_, _ = eng.Dispatch(now, "<Space>")
	if _, ok := eng.Dispatch(now, "q"); ok {
		t.Fatal("expected plugin-only <Leader>q unbound after SetPluginBindings(nil)")
	}
}

func TestUpgradeActionsDispatchAcrossBothPresets(t *testing.T) {
	allActions := []string{
		// New upgrade canonical Action IDs
		vim.ActionComposerQueue,
		vim.ActionComposerSteer,
		vim.ActionTurnStop,
		vim.ActionSidebarViewAttention,
		vim.ActionSidebarViewProjects,
		vim.ActionSidebarCycleView,
		vim.ActionJumpNextNeedsYou,
		vim.ActionDiffToggleOrder,
		vim.ActionTimelineToggleTools,
		vim.ActionSessionHandoff,
		vim.ActionPlanEditToggle,
		vim.ActionToggleInsetCards,
		vim.ActionToggleSound,
		// Existing core actions verified alongside new bindings
		vim.ActionComposerSubmit,
		vim.ActionComposerNewline,
		vim.ActionNavTop,
		vim.ActionTimelineToggleFold,
		vim.ActionToggleSidebar,
		vim.ActionToggleTerminal,
		vim.ActionToggleRightPanel,
		vim.ActionFlashStart,
		vim.ActionApprovalOnce,
		vim.ActionApprovalSession,
		vim.ActionApprovalDeny,
		vim.ActionPaneLeft,
		vim.ActionPaneDown,
		vim.ActionPaneUp,
		vim.ActionPaneRight,
		vim.ActionNavLeft,
		vim.ActionNavDown,
		vim.ActionNavUp,
		vim.ActionNavRight,
		vim.ActionModeInsert,
	}

	dispatchSeq := func(t *testing.T, eng *vim.Engine, now time.Time, chords ...vim.KeyChord) (string, bool) {
		t.Helper()
		var act string
		var ok bool
		for i, ch := range chords {
			act, ok = eng.Dispatch(now.Add(time.Duration(i)*30*time.Millisecond), ch)
			if i < len(chords)-1 {
				if !ok || act != "" {
					t.Fatalf("prefix step %d (%q) in %v = (%q, %v), want buffered prefix", i, ch, chords, act, ok)
				}
			}
		}
		return act, ok
	}

	now := time.Date(2026, 12, 4, 15, 30, 0, 0, time.UTC)

	for _, preset := range []vim.Preset{vim.PresetQwertyHJKL, vim.PresetColemakNEUI} {
		t.Run(string(preset), func(t *testing.T) {
			reg := vim.NewActionRegistry()
			var fired []string
			for _, id := range allActions {
				id := id
				reg.Register(id, id, func(map[string]string) error {
					fired = append(fired, id)
					return nil
				})
			}

			eng := vim.NewEngine(reg)
			eng.SetPreset(preset)

			if diags := eng.ValidateRemapCycles(); len(diags) != 0 {
				t.Fatalf("preset %s has remap cycle diagnostics: %+v", preset, diags)
			}

			// 1. Composer INSERT four-verb explicit controls via both Dispatch and DispatchEvent.
			eng.SetMode(vim.ModeInsert)
			eng.SetContext(vim.CtxComposer)
			if act, ok := eng.Dispatch(now, "<Cmd-S-Enter>"); !ok || act != vim.ActionComposerQueue {
				t.Fatalf("INSERT <Cmd-S-Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerQueue)
			}
			if act, ok := eng.Dispatch(now, "<A-Enter>"); !ok || act != vim.ActionComposerQueue {
				t.Fatalf("INSERT <A-Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerQueue)
			}
			if act, ok := eng.Dispatch(now, "<Cmd-Enter>"); !ok || act != vim.ActionComposerSteer {
				t.Fatalf("INSERT <Cmd-Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerSteer)
			}
			if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "Enter", Cmd: true, Shift: true}); !ok || act != vim.ActionComposerQueue {
				t.Fatalf("DispatchEvent Cmd+Shift+Enter = (%q, %v), want %q", act, ok, vim.ActionComposerQueue)
			}
			if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "Enter", Alt: true}); !ok || act != vim.ActionComposerQueue {
				t.Fatalf("DispatchEvent Alt+Enter = (%q, %v), want %q", act, ok, vim.ActionComposerQueue)
			}
			if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "Enter", Cmd: true}); !ok || act != vim.ActionComposerSteer {
				t.Fatalf("DispatchEvent Cmd+Enter = (%q, %v), want %q", act, ok, vim.ActionComposerSteer)
			}
			if act, ok := eng.Dispatch(now, "<Enter>"); !ok || act != vim.ActionComposerSubmit {
				t.Fatalf("INSERT <Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerSubmit)
			}
			if act, ok := eng.Dispatch(now, "<S-Enter>"); !ok || act != vim.ActionComposerNewline {
				t.Fatalf("INSERT <S-Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerNewline)
			}

			// 2. NORMAL global bindings: turn stop, attention triage, sidebar view, handoff, diff order, plan edit.
			eng.SetMode(vim.ModeNormal)
			eng.SetContext(vim.CtxChat)
			globalCases := []struct {
				chords []vim.KeyChord
				want   string
			}{
				{[]vim.KeyChord{"<Space>", "t", "x"}, vim.ActionTurnStop},
				{[]vim.KeyChord{"]", "a"}, vim.ActionJumpNextNeedsYou},
				{[]vim.KeyChord{"<Space>", "s", "v"}, vim.ActionSidebarCycleView},
				{[]vim.KeyChord{"<Space>", "s", "h"}, vim.ActionSessionHandoff},
				{[]vim.KeyChord{"<Space>", "d", "o"}, vim.ActionDiffToggleOrder},
				{[]vim.KeyChord{"<Space>", "p", "e"}, vim.ActionPlanEditToggle},
				// Existing chords remain conflict-free
				{[]vim.KeyChord{"g", "g"}, vim.ActionNavTop},
				{[]vim.KeyChord{"t", "t"}, vim.ActionToggleSidebar},
				{[]vim.KeyChord{"<Space>", "o", "t"}, vim.ActionToggleTerminal},
				{[]vim.KeyChord{"<Space>", "g", "d"}, vim.ActionToggleRightPanel},
				{[]vim.KeyChord{"s"}, vim.ActionFlashStart},
				{[]vim.KeyChord{"y"}, vim.ActionApprovalOnce},
				{[]vim.KeyChord{"a"}, vim.ActionApprovalSession},
				{[]vim.KeyChord{"d"}, vim.ActionApprovalDeny},
				// CtxChat z-prefix chords coexist cleanly
				{[]vim.KeyChord{"z", "a"}, vim.ActionTimelineToggleFold},
				{[]vim.KeyChord{"z", "T"}, vim.ActionTimelineToggleTools},
			}
			for _, tc := range globalCases {
				if act, ok := dispatchSeq(t, eng, now, tc.chords...); !ok || act != tc.want {
					t.Fatalf("%v in CtxChat = (%q, %v), want %q", tc.chords, act, ok, tc.want)
				}
			}
			// Lowercase 'zt' must remain unbound in CtxChat (freed for Vim viewport top-align zz/zt/zb).
			if act, ok := dispatchSeq(t, eng, now, "z", "t"); ok || act != "" {
				t.Fatalf("zt in CtxChat = (%q, %v), want unbound (\"\", false)", act, ok)
			}
			if eng.PendingSeq() != "" {
				t.Fatalf("expected pendingSeq cleared after unbound zt in CtxChat, got %q", eng.PendingSeq())
			}

			// 3. CtxTimeline z-prefix chords (za & zT), unbound zt, + which-key hints under 'z'.
			eng.SetContext(vim.CtxTimeline)
			if act, ok := dispatchSeq(t, eng, now, "z", "a"); !ok || act != vim.ActionTimelineToggleFold {
				t.Fatalf("za in CtxTimeline = (%q, %v), want %q", act, ok, vim.ActionTimelineToggleFold)
			}
			if act, ok := dispatchSeq(t, eng, now, "z", "T"); !ok || act != vim.ActionTimelineToggleTools {
				t.Fatalf("zT in CtxTimeline = (%q, %v), want %q", act, ok, vim.ActionTimelineToggleTools)
			}
			if act, ok := dispatchSeq(t, eng, now, "z", "t"); ok || act != "" {
				t.Fatalf("zt in CtxTimeline = (%q, %v), want unbound (\"\", false)", act, ok)
			}
			if eng.PendingSeq() != "" {
				t.Fatalf("expected pendingSeq cleared after unbound zt in CtxTimeline, got %q", eng.PendingSeq())
			}
			_, _ = eng.Dispatch(now, "z")
			zHints := eng.PendingHints()
			var zKeys []string
			for _, h := range zHints {
				zKeys = append(zKeys, h.Key)
			}
			if !slices.Equal(zKeys, []string{"T", "a"}) {
				t.Fatalf("CtxTimeline 'z' which-key hints = %v, want [T a]", zKeys)
			}
			eng.ClearPending()

			// 4. CtxDiff g-prefix chords (gg & go) + which-key hints under 'g'; 'go' scoped to CtxDiff.
			eng.SetContext(vim.CtxDiff)
			if act, ok := dispatchSeq(t, eng, now, "g", "o"); !ok || act != vim.ActionDiffToggleOrder {
				t.Fatalf("go in CtxDiff = (%q, %v), want %q", act, ok, vim.ActionDiffToggleOrder)
			}
			if act, ok := dispatchSeq(t, eng, now, "g", "g"); !ok || act != vim.ActionNavTop {
				t.Fatalf("gg in CtxDiff = (%q, %v), want %q", act, ok, vim.ActionNavTop)
			}
			_, _ = eng.Dispatch(now, "g")
			gHints := eng.PendingHints()
			var gKeys []string
			for _, h := range gHints {
				gKeys = append(gKeys, h.Key)
			}
			if !slices.Equal(gKeys, []string{"g", "o"}) {
				t.Fatalf("CtxDiff 'g' which-key hints = %v, want [g o]", gKeys)
			}
			eng.ClearPending()

			// Outside CtxDiff, 'go' must not trigger ActionDiffToggleOrder.
			eng.SetContext(vim.CtxChat)
			_, _ = eng.Dispatch(now, "g")
			if act, ok := eng.Dispatch(now.Add(30*time.Millisecond), "o"); ok || act != "" {
				t.Fatalf("go outside CtxDiff = (%q, %v), want unhandled", act, ok)
			}

			// 5. <Space>s which-key group exposes both 'h' (session handoff) and 'v' (sidebar view).
			_, _ = eng.Dispatch(now, "<Space>")
			_, _ = eng.Dispatch(now.Add(30*time.Millisecond), "s")
			sHints := eng.PendingHints()
			var sKeys []string
			for _, h := range sHints {
				sKeys = append(sKeys, h.Key)
			}
			if !slices.Equal(sKeys, []string{"h", "v"}) {
				t.Fatalf("<Space>s which-key hints = %v, want [h v]", sKeys)
			}
			eng.ClearPending()

			// 6. Preset-specific directional & pane focus bindings stay intact.
			if preset == vim.PresetColemakNEUI {
				colemakCases := []struct {
					chords []vim.KeyChord
					want   string
				}{
					{[]vim.KeyChord{"n"}, vim.ActionNavLeft},
					{[]vim.KeyChord{"e"}, vim.ActionNavDown},
					{[]vim.KeyChord{"u"}, vim.ActionNavUp},
					{[]vim.KeyChord{"i"}, vim.ActionNavRight},
					{[]vim.KeyChord{"k"}, vim.ActionModeInsert},
					{[]vim.KeyChord{"<Space>", "n"}, vim.ActionPaneLeft},
					{[]vim.KeyChord{"<Space>", "e"}, vim.ActionPaneDown},
					{[]vim.KeyChord{"<Space>", "u"}, vim.ActionPaneUp},
					{[]vim.KeyChord{"<Space>", "i"}, vim.ActionPaneRight},
				}
				for _, tc := range colemakCases {
					if act, ok := dispatchSeq(t, eng, now, tc.chords...); !ok || act != tc.want {
						t.Fatalf("colemak %v = (%q, %v), want %q", tc.chords, act, ok, tc.want)
					}
				}
			} else {
				qwertyCases := []struct {
					chords []vim.KeyChord
					want   string
				}{
					{[]vim.KeyChord{"h"}, vim.ActionNavLeft},
					{[]vim.KeyChord{"j"}, vim.ActionNavDown},
					{[]vim.KeyChord{"k"}, vim.ActionNavUp},
					{[]vim.KeyChord{"l"}, vim.ActionNavRight},
					{[]vim.KeyChord{"i"}, vim.ActionModeInsert},
					{[]vim.KeyChord{"<Space>", "h"}, vim.ActionPaneLeft},
					{[]vim.KeyChord{"<Space>", "j"}, vim.ActionPaneDown},
					{[]vim.KeyChord{"<Space>", "k"}, vim.ActionPaneUp},
					{[]vim.KeyChord{"<Space>", "l"}, vim.ActionPaneRight},
				}
				for _, tc := range qwertyCases {
					if act, ok := dispatchSeq(t, eng, now, tc.chords...); !ok || act != tc.want {
						t.Fatalf("qwerty %v = (%q, %v), want %q", tc.chords, act, ok, tc.want)
					}
				}
			}

			if len(fired) == 0 {
				t.Fatal("expected registered action handlers to execute")
			}
		})
	}
}

func TestBuiltinPresetsZeroPrefixShadowing(t *testing.T) {
	splitTokens := func(seq string) []string {
		var out []string
		for i := 0; i < len(seq); {
			if seq[i] == '<' {
				end := strings.IndexByte(seq[i:], '>')
				if end > 0 {
					out = append(out, seq[i:i+end+1])
					i += end + 1
					continue
				}
			}
			out = append(out, seq[i:i+1])
			i++
		}
		return out
	}

	allModes := []vim.Mode{
		vim.ModeNormal, vim.ModeInsert, vim.ModeVisual, vim.ModeOpPending,
		vim.ModeCommand, vim.ModePicker, vim.ModeTerminal, vim.ModeDiffNote, vim.ModeOverlay,
	}
	allContexts := []vim.Context{
		vim.CtxGlobal, vim.CtxChat, vim.CtxSidebar, vim.CtxTimeline, vim.CtxDiff,
		vim.CtxComposer, vim.CtxPicker, vim.CtxCompletion, vim.CtxApproval, vim.CtxPTY, vim.CtxOverlay,
	}

	for _, preset := range []vim.Preset{vim.PresetQwertyHJKL, vim.PresetColemakNEUI} {
		rules := vim.BuiltinPresetRules(preset)

		// No duplicate (Mode, Context, Sequence) declarations within a preset.
		type ruleKey struct {
			mode vim.Mode
			ctx  vim.Context
			seq  string
		}
		seen := make(map[ruleKey]bool, len(rules))
		for _, r := range rules {
			k := ruleKey{mode: r.Mode, ctx: r.Context, seq: r.Sequence}
			if seen[k] {
				t.Fatalf("preset %s has duplicate rule for (%s, %s, %q)", preset, r.Mode, r.Context, r.Sequence)
			}
			seen[k] = true
		}

		// For every (Mode, Context), no active sequence may be a proper prefix of another active sequence.
		for _, mode := range allModes {
			for _, ctx := range allContexts {
				active := make(map[string][]string)
				for _, r := range rules {
					if r.Mode == mode && r.Context == vim.CtxGlobal {
						active[r.Sequence] = splitTokens(r.Sequence)
					}
				}
				if ctx != vim.CtxGlobal {
					for _, r := range rules {
						if r.Mode == mode && r.Context == ctx {
							active[r.Sequence] = splitTokens(r.Sequence)
						}
					}
				}
				for seqA, tokA := range active {
					for seqB, tokB := range active {
						if seqA == seqB || len(tokA) >= len(tokB) {
							continue
						}
						if slices.Equal(tokA, tokB[:len(tokA)]) {
							t.Fatalf("preset %s (%s, %s): prefix conflict — %q shadows longer chord %q",
								preset, mode, ctx, seqA, seqB)
						}
					}
				}
			}
		}
	}
}

func TestUpgradeActionsTOMLOverrideUnbindAndCustomBind(t *testing.T) {
	reg := vim.NewActionRegistry()
	var fired []string
	for _, id := range []string{
		vim.ActionComposerQueue,
		vim.ActionComposerSteer,
		vim.ActionTurnStop,
		vim.ActionSidebarViewAttention,
		vim.ActionSidebarViewProjects,
		vim.ActionSidebarCycleView,
		vim.ActionJumpNextNeedsYou,
		vim.ActionDiffToggleOrder,
		vim.ActionTimelineToggleTools,
		vim.ActionSessionHandoff,
		vim.ActionPlanEditToggle,
		vim.ActionToggleInsetCards,
		vim.ActionToggleSound,
		"custom.plan_override",
	} {
		id := id
		reg.Register(id, id, func(map[string]string) error {
			fired = append(fired, id)
			return nil
		})
	}

	tomlCfg := []byte(`
preset = "colemak-neui"
leader = "<Space>"

[[bind]]
mode = "INSERT"
context = "composer"
keys = "<Cmd-Enter>"
unbind = true

[[bind]]
mode = "NORMAL"
context = "global"
keys = "]a"
unbind = true

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>sh"
unbind = true

[[bind]]
mode = "NORMAL"
context = "diff"
keys = "go"
unbind = true

[[bind]]
mode = "NORMAL"
context = "timeline"
keys = "zT"
unbind = true

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>pe"
action = "custom.plan_override"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>sa"
action = "sidebar.view_attention"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>sp"
action = "sidebar.view_projects"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>ci"
action = "ui.toggle_inset_cards"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>cs"
action = "ui.toggle_sound"
`)

	eng := vim.NewEngine(reg)
	diags, err := eng.LoadTOML(tomlCfg, nil)
	if err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOML failed: err=%v diags=%+v", err, diags)
	}

	now := time.Date(2026, 12, 4, 15, 35, 0, 0, time.UTC)

	// Unbound <Cmd-Enter> in INSERT/composer does not fire, while <A-Enter> stays active.
	eng.SetMode(vim.ModeInsert)
	eng.SetContext(vim.CtxComposer)
	if act, ok := eng.Dispatch(now, "<Cmd-Enter>"); ok || act != "" {
		t.Fatalf("unbound <Cmd-Enter> = (%q, %v), want unhandled", act, ok)
	}
	if act, ok := eng.Dispatch(now, "<A-Enter>"); !ok || act != vim.ActionComposerQueue {
		t.Fatalf("<A-Enter> after unbinding <Cmd-Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerQueue)
	}

	// Unbound ]a cleans up ']' prefix completely.
	eng.SetMode(vim.ModeNormal)
	eng.SetContext(vim.CtxGlobal)
	if eng.HasActiveBinding("]") {
		t.Fatal("expected ']' prefix removed after unbinding ]a")
	}
	if act, ok := eng.Dispatch(now, "]"); ok || act != "" {
		t.Fatalf("unbound ']' = (%q, %v), want unhandled", act, ok)
	}

	// Unbound <Space>sh does not fire, while sibling <Space>sv still works.
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "s")
	if act, ok := eng.Dispatch(now, "h"); ok || act != "" {
		t.Fatalf("unbound <Space>sh = (%q, %v), want unhandled", act, ok)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "s")
	if act, ok := eng.Dispatch(now, "v"); !ok || act != vim.ActionSidebarCycleView {
		t.Fatalf("<Space>sv = (%q, %v), want %q", act, ok, vim.ActionSidebarCycleView)
	}

	// Unbound 'go' in CtxDiff leaves 'gg' untouched; unbound 'zT' in CtxTimeline leaves 'za' untouched.
	eng.SetContext(vim.CtxDiff)
	_, _ = eng.Dispatch(now, "g")
	if act, ok := eng.Dispatch(now, "o"); ok || act != "" {
		t.Fatalf("unbound go in CtxDiff = (%q, %v), want unhandled", act, ok)
	}
	eng.SetContext(vim.CtxTimeline)
	_, _ = eng.Dispatch(now, "z")
	if act, ok := eng.Dispatch(now, "T"); ok || act != "" {
		t.Fatalf("unbound zT in CtxTimeline = (%q, %v), want unhandled", act, ok)
	}

	// Overridden <Leader>pe dispatches custom.plan_override.
	eng.SetContext(vim.CtxGlobal)
	_, _ = eng.Dispatch(now, "<Space>")
	_, _ = eng.Dispatch(now, "p")
	if act, ok := eng.Dispatch(now, "e"); !ok || act != "custom.plan_override" {
		t.Fatalf("overridden <Space>pe = (%q, %v), want custom.plan_override", act, ok)
	}

	// Canonical Action IDs without hardcoded defaults bind cleanly via TOML.
	customChecks := []struct {
		k1, k2 string
		want   string
	}{
		{"s", "a", vim.ActionSidebarViewAttention},
		{"s", "p", vim.ActionSidebarViewProjects},
		{"c", "i", vim.ActionToggleInsetCards},
		{"c", "s", vim.ActionToggleSound},
	}
	for _, tc := range customChecks {
		_, _ = eng.Dispatch(now, "<Space>")
		_, _ = eng.Dispatch(now, vim.KeyChord(tc.k1))
		if act, ok := eng.Dispatch(now, vim.KeyChord(tc.k2)); !ok || act != tc.want {
			t.Fatalf("<Space>%s%s = (%q, %v), want %q", tc.k1, tc.k2, act, ok, tc.want)
		}
	}

	wantFired := []string{
		vim.ActionComposerQueue,
		vim.ActionSidebarCycleView,
		"custom.plan_override",
		vim.ActionSidebarViewAttention,
		vim.ActionSidebarViewProjects,
		vim.ActionToggleInsetCards,
		vim.ActionToggleSound,
	}
	if !slices.Equal(fired, wantFired) {
		t.Fatalf("fired = %v, want %v", fired, wantFired)
	}
}
