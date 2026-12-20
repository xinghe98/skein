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
	// Override 'u' with a custom action, then bind 'U' with noremap (Remap: false) RHS "5u".
	// Because baseTable is built from the active Colemak preset, "5u" resolves against
	// Colemak's built-in 'u' -> nav.up (5 steps) instead of the custom override or 'k' -> mode.insert!
	var customUFired bool
	reg.Register("custom.u_override", "custom u", func(map[string]string) error {
		customUFired = true
		return nil
	})
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "u",
		ActionID: "custom.u_override",
	})
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "U",
		RHS:      "5u",
		Remap:    false,
	})

	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

	// Sanity check: in Colemak-NEUI, pressing 'k' directly triggers mode.insert.
	if act, ok := eng.Dispatch(now, "k"); !ok || act != vim.ActionModeInsert || !enteredInsert {
		t.Fatalf("direct Colemak k = (%q, %v, enteredInsert=%v), want mode.insert", act, ok, enteredInsert)
	}
	enteredInsert = false

	// Crucial invariant: pressing 'U' (noremap -> "5u") MUST resolve "5u" against
	// Colemak baseTable (count="5" + nav.up), bypassing custom 'u' override!
	if act, ok := eng.Dispatch(now, "U"); !ok || act != vim.ActionNavUp {
		t.Fatalf("Colemak noremap U->5u = (%q, %v), want %q", act, ok, vim.ActionNavUp)
	}
	if customUFired || enteredInsert || eng.Mode() != vim.ModeNormal {
		t.Fatalf("Colemak U->5u leaked: customUFired=%v enteredInsert=%v mode=%s", customUFired, enteredInsert, eng.Mode())
	}
	if !slices.Equal(navUpCounts, []string{"5"}) {
		t.Fatalf("Colemak U->5u counts = %v, want [5]", navUpCounts)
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

	// Programmatic cycle q -> m, m -> q (remap=true): caught both statically and at runtime depth cap!
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "q",
		RHS:      "m",
		Remap:    true,
	})
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "m",
		RHS:      "q",
		Remap:    true,
	})

	cycleDiags := eng.ValidateRemapCycles()
	if len(cycleDiags) == 0 || cycleDiags[0].Code != "ERR_REMAP_CYCLE" {
		t.Fatalf("ValidateRemapCycles() = %+v, want ERR_REMAP_CYCLE", cycleDiags)
	}

	// Triggering 'q' at runtime hits maxRemapDepth=16 cleanly without infinite recursion.
	_, handled := eng.Dispatch(now, "q")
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

func TestPrefixKeepAlivePastChordTimeoutInsertShortcutsAndAlwaysOffIME(t *testing.T) {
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

	// Without SetPrefixKeepAlive, waiting past chordTimeout (900ms) expires the pending prefix.
	eng.SetContext(vim.CtxApproval)
	_, _ = eng.Dispatch(t0, "<Space>")
	if !eng.PendingSince().Equal(t0) {
		t.Fatalf("PendingSince = %v, want %v", eng.PendingSince(), t0)
	}
	later := t0.Add(1500 * time.Millisecond)
	if act, handled := eng.Dispatch(later, "y"); !handled || act != vim.ActionApprovalOnce || approvedOnce != 1 {
		t.Fatalf("without prefixKeepAlive, expired <Space> + y should fall through to approval.approve_once: act=%q handled=%v count=%d", act, handled, approvedOnce)
	}
	approvedOnce = 0

	// 1. P0-2: With SetPrefixKeepAlive registered (e.g. by plugins/which-key), waiting 1.5s
	// (> 900ms chordTimeout) in CtxApproval must NOT silently expire into top-level NORMAL keys
	// such as 'y' (approval.approve_once) or 'd' (approval.deny).
	eng.SetPrefixKeepAlive(func(now time.Time) bool {
		return eng.Mode() != vim.ModeTerminal &&
			eng.PendingSeq() != "" &&
			!eng.PendingSince().IsZero() &&
			now.Sub(eng.PendingSince()) >= eng.WhichKeyDelay()
	})
	_, _ = eng.Dispatch(t0, "<Space>")
	if act, handled := eng.Dispatch(later, "y"); handled || act != "" || approvedOnce != 0 {
		t.Fatalf("pressing unbound 'y' while prefixKeepAlive is active must cancel prefix without firing approval.approve_once: act=%q handled=%v approvedOnce=%d", act, handled, approvedOnce)
	}
	if eng.PendingSeq() != "" || !eng.PendingSince().IsZero() {
		t.Fatalf("expected pendingSeq & pendingSince cleared after invalid suffix, got seq=%q since=%v", eng.PendingSeq(), eng.PendingSince())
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
	if eng.HasActiveBinding("<Cmd-\\>") {
		t.Fatal("expected <Cmd-\\> disabled in TERMINAL mode")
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

	dispatchExactOrTimeout := func(key vim.KeyChord) (string, bool) {
		_, _ = eng.Dispatch(now, "<Space>")
		act, ok := eng.Dispatch(now, key)
		if ok && act == "" {
			if expAct, _, expFired := eng.FlushExpiredPending(now.Add(eng.TimeoutLen())); expFired {
				return expAct, true
			}
		}
		return act, ok
	}

	// <Leader>t resolves to plugin.act (overrides TOML, disambiguated from <Leader>tx via timeoutlen), <Leader>k stays toml.act.
	fired = nil
	if act, ok := dispatchExactOrTimeout("t"); !ok || act != "plugin.act" {
		t.Fatalf("<Leader>t = (%q, %v), want plugin.act", act, ok)
	}
	if act, ok := dispatchExactOrTimeout("k"); !ok || act != "toml.act" {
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
	if act, ok := dispatchExactOrTimeout("t"); !ok || act != "plugin.act" {
		t.Fatalf("after toml2 reload, <Leader>t = (%q, %v), want plugin.act preserved", act, ok)
	}
	if act, ok := dispatchExactOrTimeout("p"); !ok || act != "plugin.act" {
		t.Fatalf("after toml2 reload, <Leader>p = (%q, %v), want plugin.act preserved", act, ok)
	}
	if act, ok := dispatchExactOrTimeout("q"); !ok || act != "plugin.act" {
		t.Fatalf("after toml2 reload, <Leader>q = (%q, %v), want plugin.act preserved", act, ok)
	}
	if act, ok := dispatchExactOrTimeout("m"); !ok || act != "toml.act" {
		t.Fatalf("after toml2 reload, <Leader>m = (%q, %v), want toml.act", act, ok)
	}

	// Invalid keymap.toml preserves both customRules and pluginRules atomically.
	if diags, err := eng.LoadTOMLNamed("keymap.toml", []byte(`preset = "bad"`), "hooks.toml", nil); err == nil || len(diags) == 0 {
		t.Fatalf("expected invalid TOML to fail, got err=%v diags=%+v", err, diags)
	}
	if act, ok := dispatchExactOrTimeout("t"); !ok || act != "plugin.act" {
		t.Fatalf("after failed reload, <Leader>t = (%q, %v), want plugin.act", act, ok)
	}

	// Clearing plugin bindings restores TOML customRules and built-in prefixes underneath!
	eng.SetPluginBindings(nil)
	if act, ok := dispatchExactOrTimeout("t"); !ok || act != "toml.act" {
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
		vim.ActionPlanEditToggle,
		vim.ActionToggleInsetCards,
		vim.ActionToggleSound,
		// Existing core actions verified alongside new bindings
		vim.ActionComposerSubmit,
		vim.ActionComposerNewline,
		vim.ActionNavTop,
		vim.ActionTimelineToggleFold,
		vim.ActionTimelineCenter,
		vim.ActionTimelineTopAlign,
		vim.ActionTimelineBotAlign,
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

			// 2. NORMAL global bindings: turn stop, attention triage, sidebar view, diff order, plan edit.
			eng.SetMode(vim.ModeNormal)
			eng.SetContext(vim.CtxChat)
			globalCases := []struct {
				chords []vim.KeyChord
				want   string
			}{
				{[]vim.KeyChord{"<Space>", "t", "x"}, vim.ActionTurnStop},
				{[]vim.KeyChord{"]", "a"}, vim.ActionJumpNextNeedsYou},
				{[]vim.KeyChord{"<Space>", "s", "v"}, vim.ActionSidebarCycleView},
				{[]vim.KeyChord{"<Space>", "d", "o"}, vim.ActionDiffToggleOrder},
				{[]vim.KeyChord{"<Space>", "p", "e"}, vim.ActionPlanEditToggle},
				// Existing chords remain conflict-free
				{[]vim.KeyChord{"g", "g"}, vim.ActionNavTop},
				{[]vim.KeyChord{"t", "t"}, vim.ActionToggleSidebar},
				{[]vim.KeyChord{"<Space>", "o", "t"}, vim.ActionToggleTerminal},
				{[]vim.KeyChord{"<Space>", "g", "d"}, vim.ActionToggleRightPanel},
				{[]vim.KeyChord{"<Space>", "a", "y"}, vim.ActionApprovalOnce},
				{[]vim.KeyChord{"<Space>", "a", "a"}, vim.ActionApprovalSession},
				{[]vim.KeyChord{"<Space>", "a", "d"}, vim.ActionApprovalDeny},
				// CtxChat / CtxTimeline z-prefix chords coexist cleanly (zt = top_align, zT = toggle_tools)
				{[]vim.KeyChord{"z", "a"}, vim.ActionTimelineToggleFold},
				{[]vim.KeyChord{"z", "T"}, vim.ActionTimelineToggleTools},
				{[]vim.KeyChord{"z", "t"}, vim.ActionTimelineTopAlign},
				{[]vim.KeyChord{"z", "z"}, vim.ActionTimelineCenter},
				{[]vim.KeyChord{"z", "b"}, vim.ActionTimelineBotAlign},
			}
			for _, tc := range globalCases {
				if act, ok := dispatchSeq(t, eng, now, tc.chords...); !ok || act != tc.want {
					t.Fatalf("%v in CtxChat = (%q, %v), want %q", tc.chords, act, ok, tc.want)
				}
			}
			// Flash 's' is hosted by plugins/flash (Layer 2 BuiltinPlugin), not hardcoded in preset rules.
			if eng.HasActiveBinding("s") {
				t.Fatalf("preset %s should not hardcode 's' without plugins/flash loaded", preset)
			}

			// Single-key y/a/d are scoped strictly to CtxApproval.
			eng.SetContext(vim.CtxApproval)
			for _, tc := range []struct {
				key  vim.KeyChord
				want string
			}{
				{"y", vim.ActionApprovalOnce},
				{"a", vim.ActionApprovalSession},
				{"d", vim.ActionApprovalDeny},
			} {
				if act, ok := eng.Dispatch(now, tc.key); !ok || act != tc.want {
					t.Fatalf("%q in CtxApproval = (%q, %v), want %q", tc.key, act, ok, tc.want)
				}
			}

			// 3. CtxTimeline z-prefix chords: za, zT (toggle_tools), and zt/zz/zb (viewport align) coexist in ActiveBindingsInScope.
			eng.SetContext(vim.CtxTimeline)
			if act, ok := dispatchSeq(t, eng, now, "z", "a"); !ok || act != vim.ActionTimelineToggleFold {
				t.Fatalf("za in CtxTimeline = (%q, %v), want %q", act, ok, vim.ActionTimelineToggleFold)
			}
			if act, ok := dispatchSeq(t, eng, now, "z", "T"); !ok || act != vim.ActionTimelineToggleTools {
				t.Fatalf("zT in CtxTimeline = (%q, %v), want %q", act, ok, vim.ActionTimelineToggleTools)
			}
			if act, ok := dispatchSeq(t, eng, now, "z", "t"); !ok || act != vim.ActionTimelineTopAlign {
				t.Fatalf("zt in CtxTimeline = (%q, %v), want %q", act, ok, vim.ActionTimelineTopAlign)
			}
			if act, ok := dispatchSeq(t, eng, now, "z", "z"); !ok || act != vim.ActionTimelineCenter {
				t.Fatalf("zz in CtxTimeline = (%q, %v), want %q", act, ok, vim.ActionTimelineCenter)
			}
			if act, ok := dispatchSeq(t, eng, now, "z", "b"); !ok || act != vim.ActionTimelineBotAlign {
				t.Fatalf("zb in CtxTimeline = (%q, %v), want %q", act, ok, vim.ActionTimelineBotAlign)
			}
			var zKeys []string
			for _, eb := range eng.ActiveBindingsInScope(vim.ModeNormal, vim.CtxTimeline) {
				if len(eb.Tokens) == 2 && eb.Tokens[0] == "z" {
					zKeys = append(zKeys, eb.Tokens[1])
				}
			}
			if !slices.Equal(zKeys, []string{"T", "a", "b", "t", "z"}) {
				t.Fatalf("CtxTimeline 'z' bindings = %v, want [T a b t z]", zKeys)
			}

			// 4. CtxDiff g-prefix chords (gg, go, ga, gr, gn, gS); 'go' scoped to CtxDiff.
			eng.SetContext(vim.CtxDiff)
			if act, ok := dispatchSeq(t, eng, now, "g", "o"); !ok || act != vim.ActionDiffToggleOrder {
				t.Fatalf("go in CtxDiff = (%q, %v), want %q", act, ok, vim.ActionDiffToggleOrder)
			}
			if act, ok := dispatchSeq(t, eng, now, "g", "g"); !ok || act != vim.ActionNavTop {
				t.Fatalf("gg in CtxDiff = (%q, %v), want %q", act, ok, vim.ActionNavTop)
			}
			var gKeys []string
			for _, eb := range eng.ActiveBindingsInScope(vim.ModeNormal, vim.CtxDiff) {
				if len(eb.Tokens) == 2 && eb.Tokens[0] == "g" {
					gKeys = append(gKeys, eb.Tokens[1])
				}
			}
			if !slices.Equal(gKeys, []string{"S", "a", "g", "n", "o", "r"}) {
				t.Fatalf("CtxDiff 'g' bindings = %v, want [S a g n o r]", gKeys)
			}

			// Outside CtxDiff, 'go' must not trigger ActionDiffToggleOrder.
			eng.SetContext(vim.CtxChat)
			_, _ = eng.Dispatch(now, "g")
			if act, ok := eng.Dispatch(now.Add(30*time.Millisecond), "o"); ok || act != "" {
				t.Fatalf("go outside CtxDiff = (%q, %v), want unhandled", act, ok)
			}

			// 5. <Space>s scope exposes 'v' (sidebar view).
			var sKeys []string
			for _, eb := range eng.ActiveBindingsInScope(vim.ModeNormal, vim.CtxChat) {
				if len(eb.Tokens) == 3 && eb.Tokens[0] == "<Space>" && eb.Tokens[1] == "s" {
					sKeys = append(sKeys, eb.Tokens[2])
				}
			}
			if !slices.Equal(sKeys, []string{"v"}) {
				t.Fatalf("<Space>s bindings = %v, want [v]", sKeys)
			}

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

	// <Space>sv remains active under <Space>s.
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

func TestTimeoutLenDisambiguationAndInsertLiteralDrain(t *testing.T) {
	reg := vim.NewActionRegistry()
	var fired []string
	for _, id := range []string{"act.single_g", vim.ActionNavTop, vim.ActionNavDown, vim.ActionModeNormal, vim.ActionComposerSubmit} {
		id := id
		reg.Register(id, id, func(map[string]string) error {
			fired = append(fired, id)
			return nil
		})
	}

	eng := vim.NewEngine(reg)
	if eng.TimeoutLen() != 300*time.Millisecond {
		t.Fatalf("default TimeoutLen = %v, want 300ms", eng.TimeoutLen())
	}
	eng.SetTimeoutLen(200 * time.Millisecond)

	// Bind single 'g' while 'gg' (nav.top) also exists -> dual exact+prefix disambiguation!
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "g",
		ActionID: "act.single_g",
	})

	t0 := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	// 1. Completing "gg" within timeoutlen fires nav.top without firing act.single_g.
	if act, ok := eng.Dispatch(t0, "g"); !ok || act != "" {
		t.Fatalf("first g = (%q, %v), want buffered", act, ok)
	}
	if wantDL := t0.Add(200 * time.Millisecond); !eng.PendingDeadline().Equal(wantDL) {
		t.Fatalf("PendingDeadline = %v, want %v", eng.PendingDeadline(), wantDL)
	}
	if _, _, expFired := eng.FlushExpiredPending(t0.Add(199 * time.Millisecond)); expFired {
		t.Fatal("FlushExpiredPending should not fire before deadline")
	}
	if act, ok := eng.Dispatch(t0.Add(100*time.Millisecond), "g"); !ok || act != vim.ActionNavTop {
		t.Fatalf("second g = (%q, %v), want %q", act, ok, vim.ActionNavTop)
	}
	if !slices.Equal(fired, []string{vim.ActionNavTop}) {
		t.Fatalf("fired = %v, want [nav.top]", fired)
	}

	// 2. Waiting past timeoutlen flushes pendingExact (act.single_g).
	fired = nil
	_, _ = eng.Dispatch(t0, "g")
	act, lit, expFired := eng.FlushExpiredPending(t0.Add(200 * time.Millisecond))
	if !expFired || act != "act.single_g" || lit != "" || !eng.PendingDeadline().IsZero() {
		t.Fatalf("FlushExpiredPending = (%q, %q, %v), want (act.single_g, '', true)", act, lit, expFired)
	}
	if !slices.Equal(fired, []string{"act.single_g"}) {
		t.Fatalf("fired after timeout = %v, want [act.single_g]", fired)
	}

	// 3. Pressing non-matching 'j' while 'g' pendingExact is waiting fires act.single_g FIRST, then nav.down!
	fired = nil
	_, _ = eng.Dispatch(t0, "g")
	if act, ok := eng.Dispatch(t0.Add(40*time.Millisecond), "j"); !ok || act != vim.ActionNavDown {
		t.Fatalf("g then j = (%q, %v), want %q", act, ok, vim.ActionNavDown)
	}
	if !slices.Equal(fired, []string{"act.single_g", vim.ActionNavDown}) {
		t.Fatalf("fired order = %v, want [act.single_g nav.down]", fired)
	}

	// 4. ModeInsert "jk -> mode.normal":
	//    - "jk" exits insert cleanly;
	//    - "ja" drains "ja" without swallowing 'j';
	//    - single 'j' timeout flushes literal "j";
	//    - "j<Enter>" drains "j" AND executes composer.submit!
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeInsert,
		Context:  vim.CtxComposer,
		Sequence: "jk",
		ActionID: vim.ActionModeNormal,
	})
	eng.SetMode(vim.ModeInsert)
	eng.SetContext(vim.CtxComposer)

	fired = nil
	if act, ok := eng.Dispatch(t0, "j"); !ok || act != "" {
		t.Fatalf("insert j = (%q, %v), want buffered", act, ok)
	}
	if act, ok := eng.Dispatch(t0.Add(50*time.Millisecond), "k"); !ok || act != vim.ActionModeNormal {
		t.Fatalf("insert jk = (%q, %v), want %q", act, ok, vim.ActionModeNormal)
	}
	if got := eng.DrainAbortedInsertLiterals(); got != "" {
		t.Fatalf("unexpected aborted literals after jk: %q", got)
	}

	// Fast "ja" -> DrainAbortedInsertLiterals() == "ja"
	if act, ok := eng.Dispatch(t0, "j"); !ok || act != "" {
		t.Fatalf("insert j = (%q, %v), want buffered", act, ok)
	}
	if act, ok := eng.Dispatch(t0.Add(30*time.Millisecond), "a"); ok || act != "" {
		t.Fatalf("insert ja = (%q, %v), want ('', false)", act, ok)
	}
	if got := eng.DrainAbortedInsertLiterals(); got != "ja" {
		t.Fatalf("DrainAbortedInsertLiterals() = %q, want %q", got, "ja")
	}
	if got := eng.DrainAbortedInsertLiterals(); got != "" {
		t.Fatalf("second DrainAbortedInsertLiterals() = %q, want empty", got)
	}

	// Single 'j' timeout -> FlushExpiredPending returns ("", "j", true)
	_, _ = eng.Dispatch(t0, "j")
	act, lit, expFired = eng.FlushExpiredPending(t0.Add(200 * time.Millisecond))
	if !expFired || act != "" || lit != "j" {
		t.Fatalf("insert j timeout = (%q, %q, %v), want ('', 'j', true)", act, lit, expFired)
	}

	// "j" followed immediately by "<Enter>" drains "j" and fires ActionComposerSubmit
	fired = nil
	_, _ = eng.Dispatch(t0, "j")
	if act, ok := eng.Dispatch(t0.Add(25*time.Millisecond), "<Enter>"); !ok || act != vim.ActionComposerSubmit {
		t.Fatalf("insert j<Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerSubmit)
	}
	if got := eng.DrainAbortedInsertLiterals(); got != "j" {
		t.Fatalf("DrainAbortedInsertLiterals after j<Enter> = %q, want 'j'", got)
	}
}

func TestCtrlCmdFallbackPhysicalShiftSymbolsAndKeyNormalization(t *testing.T) {
	reg := vim.NewActionRegistry()
	for _, id := range []string{
		vim.ActionTimelineHalfDown,
		vim.ActionPickerOpen,
		vim.ActionNavLineEnd,
		vim.ActionCommandOpen,
		vim.ActionSearchBackward,
		vim.ActionNavDownFast,
		vim.ActionModeNormal,
	} {
		reg.Register(id, id, nil)
	}

	// Key normalization checks: <S-j> -> J, <C-[>, arrows, Home/End, PageUp/PageDown, del -> <Delete>, F1..F12.
	cases := [][2]string{
		{"<S-j>", "J"},
		{"<s-k>", "K"},
		{"<c-[>", "<C-[>"},
		{"<up>", "<Up>"},
		{"<DOWN>", "<Down>"},
		{"<left>", "<Left>"},
		{"<right>", "<Right>"},
		{"<home>", "<Home>"},
		{"<end>", "<End>"},
		{"<pageup>", "<PageUp>"},
		{"<pagedown>", "<PageDown>"},
		{"<del>", "<Delete>"},
		{"<delete>", "<Delete>"},
		{"<f1>", "<F1>"},
		{"<F12>", "<F12>"},
	}
	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	for _, tc := range cases {
		actID := "norm." + tc[1]
		reg.Register(actID, actID, nil)
		eng.BindRule(vim.BindingRule{
			Mode:     vim.ModeNormal,
			Context:  vim.CtxGlobal,
			Sequence: tc[1],
			ActionID: actID,
		})
		if got, ok := eng.Dispatch(now, vim.KeyChord(tc[0])); !ok || got != actID {
			t.Fatalf("Dispatch(%q) = (%q, %v), want %q (canonical %q)", tc[0], got, ok, actID, tc[1])
		}
	}

	// Re-create clean engine for Ctrl->Cmd fallback + MatchPhysical Shift symbol tests.
	eng = vim.NewEngine(reg)
	eng.SetContext(vim.CtxTimeline)

	// Without fallback, <C-p> does not hit <Cmd-p>.
	if _, ok := eng.Dispatch(now, "<C-p>"); ok {
		t.Fatal("expected <C-p> unhandled when CtrlCmdFallback is false")
	}

	eng.SetCtrlCmdFallback(true)
	if !eng.CtrlCmdFallback() {
		t.Fatal("expected CtrlCmdFallback() == true")
	}
	// <C-d> hits explicit <C-d> (timeline.scroll_half_down), NOT <Cmd-d>!
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "<Cmd-d>",
		ActionID: "wrong.cmd_d",
	})
	if act, ok := eng.Dispatch(now, "<C-d>"); !ok || act != vim.ActionTimelineHalfDown {
		t.Fatalf("<C-d> with fallback = (%q, %v), want %q", act, ok, vim.ActionTimelineHalfDown)
	}
	// Unbound <C-p> falls back to <Cmd-p> -> ActionPickerOpen!
	if !eng.HasActiveBinding("<C-p>") {
		t.Fatal("expected HasActiveBinding(<C-p>) true with CtrlCmdFallback")
	}
	if act, ok := eng.Dispatch(now, "<C-p>"); !ok || act != vim.ActionPickerOpen {
		t.Fatalf("<C-p> fallback = (%q, %v), want %q", act, ok, vim.ActionPickerOpen)
	}

	// MatchPhysical ANSI Shift symbols: Digit4+Shift -> "$", Semicolon+Shift -> ":", Slash+Shift -> "?"
	eng.SetMatchMode(vim.MatchPhysical)
	if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "4", PhysicalKey: "Digit4", Shift: true}); !ok || act != vim.ActionNavLineEnd {
		t.Fatalf("MatchPhysical Digit4+Shift = (%q, %v), want %q", act, ok, vim.ActionNavLineEnd)
	}
	if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "o", PhysicalKey: "Semicolon", Shift: true}); !ok || act != vim.ActionCommandOpen {
		t.Fatalf("MatchPhysical Semicolon+Shift = (%q, %v), want %q", act, ok, vim.ActionCommandOpen)
	}
	if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "/", PhysicalKey: "Slash", Shift: true}); !ok || act != vim.ActionSearchBackward {
		t.Fatalf("MatchPhysical Slash+Shift = (%q, %v), want %q", act, ok, vim.ActionSearchBackward)
	}

	// Verify all remaining ANSI punctuation scan codes with and without Shift.
	punctShiftPairs := []struct {
		phys    string
		unsh    string
		shifted string
	}{
		{"Digit1", "1", "!"},
		{"Digit2", "2", "@"},
		{"Digit3", "3", "#"},
		{"Digit5", "5", "%"},
		{"Digit6", "6", "^"},
		{"Digit7", "7", "&"},
		{"Digit8", "8", "*"},
		{"Digit9", "9", "("},
		{"Digit0", "0", ")"},
		{"BracketLeft", "[", "{"},
		{"BracketRight", "]", "}"},
		{"Minus", "-", "_"},
		{"Equal", "=", "+"},
		{"Comma", ",", "<"},
		{"Period", ".", ">"},
		{"Quote", "'", "\""},
		{"Backquote", "`", "~"},
		{"Backslash", "\\", "|"},
	}
	for _, p := range punctShiftPairs {
		shAct := "sym.sh." + p.phys
		reg.Register(shAct, shAct, nil)
		eng.BindRule(vim.BindingRule{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: p.shifted, ActionID: shAct})
		if act, ok := eng.DispatchEvent(now, vim.KeyEvent{PhysicalKey: p.phys, Shift: true}); !ok || act != shAct {
			t.Fatalf("MatchPhysical %s+Shift = (%q, %v), want %q (%s)", p.phys, act, ok, shAct, p.shifted)
		}
	}
}

func TestModeAliasesTimeoutTOMLOpPendingCountContextCompatAndIntrospection(t *testing.T) {
	// 1. ParseModeAlias
	aliasMap := map[string]vim.Mode{
		"n":      vim.ModeNormal,
		"i":      vim.ModeInsert,
		"v":      vim.ModeVisual,
		"o":      vim.ModeOpPending,
		"c":      vim.ModeCommand,
		"t":      vim.ModeTerminal,
		"NORMAL": vim.ModeNormal,
		"PICKER": vim.ModePicker,
	}
	for raw, want := range aliasMap {
		if got, ok := vim.ParseModeAlias(raw); !ok || got != want {
			t.Fatalf("ParseModeAlias(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}
	if _, ok := vim.ParseModeAlias("bogus"); ok {
		t.Fatal("expected ParseModeAlias('bogus') == false")
	}

	reg := vim.NewActionRegistry()
	var opCount string
	reg.Register(vim.ActionNavDown, "Navigate down", func(args map[string]string) error {
		opCount = args["count"]
		return nil
	})
	reg.Register("chat.legacy_act", "Legacy chat action", nil)
	reg.Register("hook.alias_act", "Hook alias action", nil)

	// 2. ActionRegistry.List() sorted lexicographically
	specs := reg.List()
	if len(specs) != 3 || specs[0].ID != "chat.legacy_act" || specs[1].ID != "hook.alias_act" || specs[2].ID != vim.ActionNavDown {
		t.Fatalf("ActionRegistry.List() = %+v, want sorted IDs", specs)
	}

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	// 3. SetMode(ModeOpPending) from ModeNormal preserves pendingCount!
	_, _ = eng.Dispatch(now, "4")
	if eng.PendingCount() != 4 {
		t.Fatalf("PendingCount = %d, want 4", eng.PendingCount())
	}
	eng.SetMode(vim.ModeOpPending)
	if eng.PendingCount() != 4 {
		t.Fatalf("PendingCount after Normal->OpPending = %d, want 4 preserved", eng.PendingCount())
	}
	if act, ok := eng.Dispatch(now, "j"); !ok || act != vim.ActionNavDown || opCount != "4" {
		t.Fatalf("OpPending j = (%q, %v, count=%q), want nav.down with count=4", act, ok, opCount)
	}
	eng.SetMode(vim.ModeNormal)

	// 4. TOML timeoutlen_ms validation + mode aliases in [[bind]] & [[hook]] + CtxChat <-> CtxTimeline compat
	badTimeout := []byte(`timeoutlen_ms = -5`)
	if diags, err := eng.LoadTOML(badTimeout, nil); err == nil || len(diags) == 0 || diags[0].Code != "ERR_INVALID_DELAY" {
		t.Fatalf("negative timeoutlen_ms = (%+v, %v), want ERR_INVALID_DELAY", diags, err)
	}

	validTOML := []byte(`
preset = "qwerty-hjkl"
timeoutlen_ms = 420

[[bind]]
mode = "n"
context = "chat"
keys = "<Leader>x"
action = "chat.legacy_act"
`)
	validHooks := []byte(`
[[hook]]
event = "ModeChanged"
filter = { mode = "i" }
pipeline = [{ action = "hook.alias_act" }]
`)
	if diags, err := eng.LoadTOML(validTOML, validHooks); err != nil || len(diags) != 0 {
		t.Fatalf("validTOML with aliases failed: err=%v diags=%+v", err, diags)
	}
	if eng.TimeoutLen() != 420*time.Millisecond {
		t.Fatalf("TimeoutLen after TOML = %v, want 420ms", eng.TimeoutLen())
	}

	// CtxTimeline seamlessly resolves legacy context = "chat" bindings!
	eng.SetContext(vim.CtxTimeline)
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "x"); !ok || act != "chat.legacy_act" {
		t.Fatalf("CtxTimeline fallback to CtxChat <Leader>x = (%q, %v), want chat.legacy_act", act, ok)
	}

	// 5. EffectiveBindings & BindingsForAction & SetPluginBindings cycle rejection
	keysForLegacy := eng.BindingsForAction("chat.legacy_act")
	if !slices.Equal(keysForLegacy, []string{"<Space>x"}) {
		t.Fatalf("BindingsForAction(chat.legacy_act) = %v, want [<Space>x]", keysForLegacy)
	}
	allEff := eng.EffectiveBindings()
	var sawTOML bool
	for _, eb := range allEff {
		if eb.ActionID == "chat.legacy_act" && eb.Source == vim.SourceTOML {
			sawTOML = true
		}
	}
	if !sawTOML {
		t.Fatal("expected chat.legacy_act with SourceTOML in EffectiveBindings()")
	}

	// Reject plugin remap cycle without corrupting activeTable!
	eng.SetPluginBindings([]vim.BindingRule{
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>1", RHS: "<Leader>2", Remap: true},
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>2", RHS: "<Leader>1", Remap: true},
	})
	if diags := eng.Diagnostics(); len(diags) == 0 || diags[0].Code != "ERR_REMAP_CYCLE" {
		t.Fatalf("expected ERR_REMAP_CYCLE from cyclic SetPluginBindings, got %+v", diags)
	}
	_, _ = eng.Dispatch(now, "<Space>")
	if _, ok := eng.Dispatch(now, "1"); ok {
		t.Fatal("expected cyclic plugin binding <Leader>1 rejected")
	}

	// 6. Preset audit: bare y/a/d NOT in CtxGlobal, active in CtxApproval, <C-w>w/<C-w>k in CtxComposer, CtxDiff/CtxSidebar/CtxTimeline bindings.
	eng.SetContext(vim.CtxComposer)
	for _, bare := range []vim.KeyChord{"y", "a", "d"} {
		if eng.HasActiveBinding(bare) {
			t.Fatalf("dangerous bare %q must NOT be bound in CtxComposer/CtxGlobal", bare)
		}
	}
	for _, id := range []string{
		vim.ActionApprovalOnce, vim.ActionApprovalSession, vim.ActionApprovalDeny, vim.ActionApprovalFocus,
		vim.ActionPaneUp, vim.ActionPaneCycle, vim.ActionPanePrev,
		vim.ActionComposerSubmit, vim.ActionComposerNewline, vim.ActionModeNormal,
		vim.ActionDiffHunkNext, vim.ActionSidebarRename, vim.ActionBufOpenBelow,
		vim.ActionSearchNext, vim.ActionNavLeft,
	} {
		reg.Register(id, id, nil)
	}
	if act, ok := eng.Dispatch(now, "<Enter>"); !ok || act != vim.ActionComposerSubmit {
		t.Fatalf("CtxComposer NORMAL <Enter> = (%q, %v), want %q", act, ok, vim.ActionComposerSubmit)
	}
	_, _ = eng.Dispatch(now, "<C-w>")
	if act, ok := eng.Dispatch(now, "k"); !ok || act != vim.ActionPaneUp {
		t.Fatalf("CtxComposer NORMAL <C-w>k = (%q, %v), want %q", act, ok, vim.ActionPaneUp)
	}
	eng.SetContext(vim.CtxApproval)
	if act, ok := eng.Dispatch(now, "y"); !ok || act != vim.ActionApprovalOnce {
		t.Fatalf("CtxApproval y = (%q, %v), want %q", act, ok, vim.ActionApprovalOnce)
	}
	eng.SetContext(vim.CtxTimeline)
	if act, ok := eng.Dispatch(now, "o"); !ok || act != vim.ActionBufOpenBelow {
		t.Fatalf("CtxTimeline o = (%q, %v), want %q", act, ok, vim.ActionBufOpenBelow)
	}
	if act, ok := eng.Dispatch(now, "n"); !ok || act != vim.ActionSearchNext {
		t.Fatalf("QWERTY CtxTimeline n = (%q, %v), want %q", act, ok, vim.ActionSearchNext)
	}
	eng.SetPreset(vim.PresetColemakNEUI)
	if act, ok := eng.Dispatch(now, "n"); !ok || act != vim.ActionNavLeft {
		t.Fatalf("Colemak CtxTimeline n = (%q, %v), want %q (must NOT override Colemak left motion!)", act, ok, vim.ActionNavLeft)
	}
}

func TestRegistryListActiveBindingsAndBindRulePluginPrecedence(t *testing.T) {
	reg := vim.NewActionRegistry()
	reg.Register("z.act", "Z action", func(map[string]string) error { return nil })
	reg.Register("a.act", "A action", func(map[string]string) error { return nil })
	reg.Register("fail.act", "Failing action", func(map[string]string) error { return errors.New("kaboom") })

	specs := reg.List()
	if len(specs) != 3 || specs[0].ID != "a.act" || specs[1].ID != "fail.act" || specs[2].ID != "z.act" {
		t.Fatalf("unexpected sorted List(): %+v", specs)
	}

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)

	eng.SetPluginBindings([]vim.BindingRule{
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Cmd-,>", ActionID: "z.act", Description: "Plugin override"},
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Leader>f", ActionID: "fail.act", Description: "Fail"},
	})
	// Subsequent BindRule (such as desktop default shortcut re-injection during reload)
	// must stay in the custom/app layer and MUST NOT overwrite pluginRules.
	eng.BindRule(vim.BindingRule{
		Mode:        vim.ModeNormal,
		Context:     vim.CtxGlobal,
		Sequence:    "<Cmd-,>",
		ActionID:    "a.act",
		Description: "Custom fallback",
	})

	if act, ok := eng.Dispatch(now, "<Cmd-,>"); !ok || act != "z.act" {
		t.Fatalf("<Cmd-,> = (%q, %v), want plugin rule z.act to stay above BindRule", act, ok)
	}

	if got := eng.BindingsForAction("z.act"); len(got) != 1 || got[0] != "<Cmd-,>" {
		t.Fatalf("BindingsForAction(z.act) = %v, want [<Cmd-,>]", got)
	}
	if got := eng.BindingsForAction("a.act"); len(got) != 0 {
		t.Fatalf("expected overridden a.act to have no active binding, got %v", got)
	}

	// Failing action sets LastError(), pure prefix match clears LastError(), and succeeding dispatch clears LastError().
	_, _ = eng.Dispatch(now, "<Space>")
	if act, ok := eng.Dispatch(now, "f"); !ok || act != "fail.act" || eng.LastError() == nil || eng.LastError().Error() != "kaboom" {
		t.Fatalf("expected fail.act error kaboom, got act=%q ok=%v err=%v", act, ok, eng.LastError())
	}
	if _, ok := eng.Dispatch(now, "<Space>"); !ok || eng.LastError() != nil {
		t.Fatalf("expected LastError() cleared on prefix dispatch <Space>, got ok=%v err=%v", ok, eng.LastError())
	}
	if act, ok := eng.Dispatch(now, "f"); !ok || act != "fail.act" || eng.LastError() == nil {
		t.Fatalf("expected fail.act error kaboom on second <Space>f, got act=%q ok=%v err=%v", act, ok, eng.LastError())
	}
	if _, ok := eng.Dispatch(now, "<Cmd-,>"); !ok || eng.LastError() != nil {
		t.Fatalf("expected LastError() cleared after succeeding dispatch, got err=%v", eng.LastError())
	}
}

func TestComposerCtrlEnterSteerAcrossModesAndPresets(t *testing.T) {
	now := time.Date(2026, 12, 5, 16, 30, 0, 0, time.UTC)

	for _, preset := range []vim.Preset{vim.PresetQwertyHJKL, vim.PresetColemakNEUI} {
		t.Run(string(preset), func(t *testing.T) {
			reg := vim.NewActionRegistry()
			var steers int
			reg.Register(vim.ActionComposerSteer, "Steer active turn", func(map[string]string) error {
				steers++
				return nil
			})

			eng := vim.NewEngine(reg)
			eng.SetPreset(preset)
			// Explicitly disable Ctrl->Cmd fallback to simulate macOS where Ctrl and Cmd are distinct.
			eng.SetCtrlCmdFallback(false)
			if eng.CtrlCmdFallback() {
				t.Fatal("expected CtrlCmdFallback == false")
			}
			if diags := eng.ValidateRemapCycles(); len(diags) != 0 {
				t.Fatalf("preset %s has remap cycle diagnostics: %+v", preset, diags)
			}

			for _, mode := range []vim.Mode{vim.ModeInsert, vim.ModeNormal} {
				eng.SetMode(mode)
				eng.SetContext(vim.CtxComposer)
				eng.SetMatchMode(vim.MatchLogical)

				if !eng.HasActiveBinding("<C-Enter>") {
					t.Fatalf("preset=%s mode=%s expected HasActiveBinding(<C-Enter>) == true", preset, mode)
				}
				if act, ok := eng.Dispatch(now, "<C-Enter>"); !ok || act != vim.ActionComposerSteer {
					t.Fatalf("preset=%s mode=%s Dispatch(<C-Enter>) = (%q, %v), want %q", preset, mode, act, ok, vim.ActionComposerSteer)
				}
				if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "Enter", Ctrl: true}); !ok || act != vim.ActionComposerSteer {
					t.Fatalf("preset=%s mode=%s DispatchEvent(Ctrl+Enter) = (%q, %v), want %q", preset, mode, act, ok, vim.ActionComposerSteer)
				}
				if act, ok := eng.Dispatch(now, "<Cmd-Enter>"); !ok || act != vim.ActionComposerSteer {
					t.Fatalf("preset=%s mode=%s Dispatch(<Cmd-Enter>) = (%q, %v), want %q", preset, mode, act, ok, vim.ActionComposerSteer)
				}
				if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "Enter", Cmd: true}); !ok || act != vim.ActionComposerSteer {
					t.Fatalf("preset=%s mode=%s DispatchEvent(Cmd+Enter) = (%q, %v), want %q", preset, mode, act, ok, vim.ActionComposerSteer)
				}

				eng.SetMatchMode(vim.MatchPhysical)
				if act, ok := eng.DispatchEvent(now, vim.KeyEvent{LogicalKey: "Enter", PhysicalKey: "Enter", Ctrl: true}); !ok || act != vim.ActionComposerSteer {
					t.Fatalf("preset=%s mode=%s MatchPhysical Ctrl+Enter = (%q, %v), want %q", preset, mode, act, ok, vim.ActionComposerSteer)
				}
			}

			// 2 modes x 5 dispatches = 10 executions
			if steers != 10 {
				t.Fatalf("preset=%s steers = %d, want 10", preset, steers)
			}

			// Outside CtxComposer (e.g. CtxTimeline NORMAL), <C-Enter> must remain unbound.
			eng.SetMatchMode(vim.MatchLogical)
			eng.SetMode(vim.ModeNormal)
			eng.SetContext(vim.CtxTimeline)
			if act, ok := eng.Dispatch(now, "<C-Enter>"); ok || act != "" {
				t.Fatalf("preset=%s CtxTimeline <C-Enter> = (%q, %v), want unhandled", preset, act, ok)
			}
		})
	}
}

func TestPeerLifecycleHookEventsValidationAndTOML(t *testing.T) {
	// 1. Canonical enum check: AllHookEvents includes both new peer lifecycle events
	// and every entry passes IsValidHookEvent with no duplicates.
	all := vim.AllHookEvents()
	if len(all) != 8 {
		t.Fatalf("AllHookEvents() len = %d, want 8 (%v)", len(all), all)
	}
	seen := make(map[vim.HookEvent]bool, len(all))
	for _, ev := range all {
		if !vim.IsValidHookEvent(ev) {
			t.Fatalf("AllHookEvents() entry %q failed IsValidHookEvent", ev)
		}
		if seen[ev] {
			t.Fatalf("duplicate hook event %q in AllHookEvents()", ev)
		}
		seen[ev] = true
	}
	if !seen[vim.HookPeerMessageReceived] || !seen[vim.HookFileOverlapDetected] {
		t.Fatalf("AllHookEvents() missing peer events: %v", all)
	}
	if vim.HookPeerMessageReceived != "PeerMessageReceived" || vim.HookFileOverlapDetected != "FileOverlapDetected" {
		t.Fatalf("unexpected peer hook constant values: %q, %q", vim.HookPeerMessageReceived, vim.HookFileOverlapDetected)
	}
	if vim.IsValidHookEvent(vim.HookEvent("UnknownPeerEvent")) {
		t.Fatal("expected IsValidHookEvent(UnknownPeerEvent) = false")
	}

	// 2. Declarative hooks.toml accepts PeerMessageReceived and FileOverlapDetected and emits cleanly.
	reg := vim.NewActionRegistry()
	var fired []string
	reg.Register("peer.notify_msg", "notify peer msg", func(args map[string]string) error {
		fired = append(fired, "msg:"+args["event"]+":"+args["from_session"])
		return nil
	})
	reg.Register("peer.notify_overlap", "notify overlap", func(args map[string]string) error {
		fired = append(fired, "overlap:"+args["event"]+":"+args["file_path"])
		return nil
	})

	eng := vim.NewEngine(reg)
	hooksTOML := []byte(`
[[hook]]
event = "PeerMessageReceived"
pipeline = [{ action = "peer.notify_msg" }]

[[hook]]
event = "FileOverlapDetected"
pipeline = [{ action = "peer.notify_overlap" }]
[hook.filter]
context = "*"
`)
	if diags, err := eng.LoadTOML(nil, hooksTOML); err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOML(peer hooks) failed: err=%v diags=%+v", err, diags)
	}
	if err := eng.EmitHook(vim.HookPeerMessageReceived, map[string]string{"from_session": "sess-a"}); err != nil {
		t.Fatalf("EmitHook(HookPeerMessageReceived): %v", err)
	}
	if err := eng.EmitHook(vim.HookFileOverlapDetected, map[string]string{"file_path": "internal/client/pool.go"}); err != nil {
		t.Fatalf("EmitHook(HookFileOverlapDetected): %v", err)
	}
	want := []string{
		"msg:PeerMessageReceived:sess-a",
		"overlap:FileOverlapDetected:internal/client/pool.go",
	}
	if !slices.Equal(fired, want) {
		t.Fatalf("peer hook fired = %v, want %v", fired, want)
	}
}

func TestFiveLayerPrecedenceDefaultsTOMLRulesAndWhichKeyDelayConfig(t *testing.T) {
	reg := vim.NewActionRegistry()
	for _, id := range []string{
		vim.ActionToggleSidebar,
		vim.ActionFlashStart,
		vim.ActionWhichKeyShow,
		vim.ActionShortcutsOpen,
		"layer.builtin",
		"layer.app",
		"layer.toml",
		"layer.toml_no_desc",
		"layer.plugin",
	} {
		reg.Register(id, "RegDesc:"+id, func(map[string]string) error { return nil })
	}

	eng := vim.NewEngine(reg)
	now := time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)

	if eng.HasConfigWhichKeyDelay() {
		t.Fatal("expected HasConfigWhichKeyDelay() == false initially")
	}

	// Layer 1 (Preset): "tt" -> panel.toggle_sidebar
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "" {
		t.Fatalf("preset prefix t = (%q, %v)", act, ok)
	}
	if act, ok := eng.Dispatch(now, "t"); !ok || act != vim.ActionToggleSidebar {
		t.Fatalf("Layer 1 preset tt = (%q, %v), want %q", act, ok, vim.ActionToggleSidebar)
	}

	// Layer 2 (BuiltinPlugin): overrides Preset "tt" and adds "s" -> nav.flash
	eng.SetBuiltinPluginBindings([]vim.BindingRule{
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "tt", ActionID: "layer.builtin", Description: "Builtin Override"},
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "s", ActionID: vim.ActionFlashStart, Description: "Flash jump"},
	})
	_, _ = eng.Dispatch(now, "t")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "layer.builtin" {
		t.Fatalf("Layer 2 builtin plugin tt = (%q, %v), want layer.builtin", act, ok)
	}
	if act, ok := eng.Dispatch(now, "s"); !ok || act != vim.ActionFlashStart {
		t.Fatalf("Layer 2 builtin plugin s = (%q, %v), want %q", act, ok, vim.ActionFlashStart)
	}

	// Layer 3 (App): overrides BuiltinPlugin "tt" and adds "<Cmd-/>" -> app.shortcuts_open
	eng.SetAppBindings([]vim.BindingRule{
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "tt", ActionID: "layer.app", Description: "App Override"},
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "<Cmd-/>", ActionID: vim.ActionShortcutsOpen, Description: "Open shortcuts"},
	})
	_, _ = eng.Dispatch(now, "t")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "layer.app" {
		t.Fatalf("Layer 3 app tt = (%q, %v), want layer.app", act, ok)
	}

	// Layer 4 (TOML): overrides App "tt", unbinds "s", sets custom desc & non-custom desc, and sets which_key_delay_ms
	tomlData := []byte(`
preset = "qwerty-hjkl"
which_key_delay_ms = 160

[[bind]]
mode = "NORMAL"
context = "global"
keys = "tt"
action = "layer.toml"
desc = "User TOML Label"
args = { k = "v" }

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>nd"
action = "layer.toml_no_desc"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "s"
unbind = true
`)
	if diags, err := eng.LoadTOML(tomlData, nil); err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOML failed: err=%v diags=%+v", err, diags)
	}
	if !eng.HasConfigWhichKeyDelay() || eng.WhichKeyDelay() != 160*time.Millisecond {
		t.Fatalf("whichKeyDelay config = (%v, set=%v), want (160ms, true)", eng.WhichKeyDelay(), eng.HasConfigWhichKeyDelay())
	}
	_, _ = eng.Dispatch(now, "t")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "layer.toml" {
		t.Fatalf("Layer 4 TOML tt = (%q, %v), want layer.toml", act, ok)
	}
	if eng.HasActiveBinding("s") {
		t.Fatal("Layer 4 TOML unbind should mask Layer 2 's'")
	}
	// Layer 3 "<Cmd-/>" survived LoadTOML because Layer 4 only replaces tomlRules!
	if act, ok := eng.Dispatch(now, "<Cmd-/>"); !ok || act != vim.ActionShortcutsOpen {
		t.Fatalf("Layer 3 <Cmd-/> after LoadTOML = (%q, %v), want %q", act, ok, vim.ActionShortcutsOpen)
	}

	// BindRule appends to Layer 3 (appRules) and MUST remain below Layer 4 (TOML)!
	eng.BindRule(vim.BindingRule{
		Mode:     vim.ModeNormal,
		Context:  vim.CtxGlobal,
		Sequence: "tt",
		ActionID: "layer.app",
	})
	_, _ = eng.Dispatch(now, "t")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "layer.toml" {
		t.Fatalf("BindRule must stay below TOML: tt = (%q, %v), want layer.toml", act, ok)
	}

	// Layer 5 (UserPlugin): overrides Layer 4 TOML "tt"!
	eng.SetPluginBindings([]vim.BindingRule{
		{Mode: vim.ModeNormal, Context: vim.CtxGlobal, Sequence: "tt", ActionID: "layer.plugin", Description: "Plugin Label"},
	})
	_, _ = eng.Dispatch(now, "t")
	if act, ok := eng.Dispatch(now, "t"); !ok || act != "layer.plugin" {
		t.Fatalf("Layer 5 plugin tt = (%q, %v), want layer.plugin", act, ok)
	}

	// Check EffectiveBindings metadata: Source, Tokens, CustomDesc.
	effBySeq := make(map[string]vim.EffectiveBinding)
	for _, eb := range eng.EffectiveBindings() {
		if eb.Mode == vim.ModeNormal && eb.Context == vim.CtxGlobal {
			effBySeq[eb.Sequence] = eb
		}
	}
	if eb := effBySeq["tt"]; eb.Source != vim.SourcePlugin || !eb.CustomDesc || !slices.Equal(eb.Tokens, []string{"t", "t"}) {
		t.Fatalf("EffectiveBinding(tt) = %+v, want SourcePlugin, CustomDesc=true, Tokens=[t t]", eb)
	}
	if eb := effBySeq["<Space>nd"]; eb.Source != vim.SourceTOML || eb.CustomDesc || eb.Description != "RegDesc:layer.toml_no_desc" {
		t.Fatalf("EffectiveBinding(<Space>nd) = %+v, want SourceTOML, CustomDesc=false, Registry fallback desc", eb)
	}
	if eb := effBySeq["<Cmd-/>"]; eb.Source != vim.SourceApp || eb.CustomDesc {
		t.Fatalf("EffectiveBinding(<Cmd-/>) = %+v, want SourceApp, CustomDesc=false", eb)
	}

	// DefaultBindings() returns Layers 1+2+3 ONLY (excludes Layer 4 TOML unbind/binds & Layer 5 plugin!).
	defBySeq := make(map[string]vim.EffectiveBinding)
	for _, eb := range eng.DefaultBindings() {
		if eb.Mode == vim.ModeNormal && eb.Context == vim.CtxGlobal {
			defBySeq[eb.Sequence] = eb
		}
	}
	if eb, ok := defBySeq["tt"]; !ok || eb.ActionID != "layer.app" || eb.Source != vim.SourceApp {
		t.Fatalf("DefaultBindings(tt) = (%+v, %v), want layer.app from SourceApp", eb, ok)
	}
	if eb, ok := defBySeq["s"]; !ok || eb.ActionID != vim.ActionFlashStart || eb.Source != vim.SourceBuiltinPlugin {
		t.Fatalf("DefaultBindings(s) = (%+v, %v), want ActionFlashStart from SourceBuiltinPlugin", eb, ok)
	}
	if _, exists := defBySeq["<Space>nd"]; exists {
		t.Fatal("DefaultBindings() must exclude Layer 4 TOML rules")
	}

	// TOMLRules() returns deep-cloned Layer 4 rules including Unbind: true rules.
	tomlRules := eng.TOMLRules()
	if len(tomlRules) != 3 {
		t.Fatalf("TOMLRules() len = %d, want 3 (%+v)", len(tomlRules), tomlRules)
	}
	if !tomlRules[2].Unbind || tomlRules[2].Sequence != "s" {
		t.Fatalf("TOMLRules()[2] = %+v, want unbind for 's'", tomlRules[2])
	}
	tomlRules[0].Args["k"] = "mutated"
	if again := eng.TOMLRules(); again[0].Args["k"] != "v" {
		t.Fatalf("TOMLRules() must return deep copy, got %+v", again[0].Args)
	}

	// Reloading keymap.toml WITHOUT which_key_delay_ms resets HasConfigWhichKeyDelay() to false.
	if diags, err := eng.LoadTOML([]byte(`preset = "qwerty-hjkl"`), nil); err != nil || len(diags) != 0 {
		t.Fatalf("LoadTOML without delay failed: err=%v diags=%+v", err, diags)
	}
	if eng.HasConfigWhichKeyDelay() || eng.WhichKeyDelay() != 250*time.Millisecond {
		t.Fatalf("after omitting which_key_delay_ms: (%v, set=%v), want (250ms, false)", eng.WhichKeyDelay(), eng.HasConfigWhichKeyDelay())
	}
}

func TestActiveBindingsInScopeFindConflictsAndHelpers(t *testing.T) {
	reg := vim.NewActionRegistry()
	reg.Register("act.reg_only", "From Action Registry", nil)
	reg.Register("act.pipe1", "Pipeline Step One", nil)

	eng := vim.NewEngine(reg)
	eng.SetAppBindings([]vim.BindingRule{
		{Mode: vim.ModeNormal, Context: vim.CtxChat, Sequence: "<Leader>cx", ActionID: "act.reg_only"},
		{Mode: vim.ModeNormal, Context: vim.CtxTimeline, Sequence: "j", Unbind: true}, // masks global 'j' in CtxTimeline
	})

	// ActiveBindingsInScope(ModeNormal, CtxTimeline):
	// - includes CtxChat compat binding "<Space>cx"
	// - excludes unbound "j" (masked in CtxTimeline)
	// - deduplicates "za" (present in both CtxTimeline and CtxChat)
	// - sorted strictly by Sequence
	inScope := eng.ActiveBindingsInScope(vim.ModeNormal, vim.CtxTimeline)
	var seenZA int
	var sawCX, sawJ bool
	for i, eb := range inScope {
		if i > 0 && inScope[i-1].Sequence >= eb.Sequence {
			t.Fatalf("ActiveBindingsInScope not strictly sorted & deduplicated: %q >= %q", inScope[i-1].Sequence, eb.Sequence)
		}
		if eb.Sequence == "za" {
			seenZA++
		}
		if eb.Sequence == "<Space>cx" {
			sawCX = true
		}
		if eb.Sequence == "j" {
			sawJ = true
		}
	}
	if seenZA != 1 || !sawCX || sawJ {
		t.Fatalf("ActiveBindingsInScope(Timeline): seenZA=%d sawCX=%v sawJ=%v", seenZA, sawCX, sawJ)
	}

	// HasContextOverlap checks
	if !vim.HasContextOverlap(vim.CtxDiff, vim.CtxDiff) ||
		!vim.HasContextOverlap(vim.CtxGlobal, vim.CtxDiff) ||
		!vim.HasContextOverlap(vim.CtxDiff, vim.CtxGlobal) ||
		!vim.HasContextOverlap(vim.CtxChat, vim.CtxTimeline) ||
		!vim.HasContextOverlap(vim.CtxTimeline, vim.CtxChat) {
		t.Fatal("expected overlapping contexts to return true")
	}
	if vim.HasContextOverlap(vim.CtxDiff, vim.CtxSidebar) || vim.HasContextOverlap(vim.CtxComposer, vim.CtxTimeline) {
		t.Fatal("expected disjoint contexts to return false")
	}

	// FindConflicts: exact, prefix, super-sequence, leader normalization, context & mode filtering
	gConflicts := eng.FindConflicts(vim.ModeNormal, vim.CtxDiff, "g")
	var gSeqs []string
	for _, c := range gConflicts {
		gSeqs = append(gSeqs, c.Sequence)
	}
	for _, want := range []string{"gg", "go", "ga", "gr", "gn", "gS"} {
		if !slices.Contains(gSeqs, want) {
			t.Fatalf("FindConflicts(NORMAL, diff, 'g') missing %q in %v", want, gSeqs)
		}
	}

	// Super-sequence "ggs" conflicts with "gg"
	ggsConflicts := eng.FindConflicts(vim.ModeNormal, vim.CtxSidebar, "ggs")
	if len(ggsConflicts) != 1 || ggsConflicts[0].Sequence != "gg" {
		t.Fatalf("FindConflicts(NORMAL, sidebar, 'ggs') = %+v, want [gg]", ggsConflicts)
	}

	// Disjoint context: "go" is only in CtxDiff, so CtxSidebar has zero conflicts!
	if sidebarGo := eng.FindConflicts(vim.ModeNormal, vim.CtxSidebar, "go"); len(sidebarGo) != 0 {
		t.Fatalf("FindConflicts(NORMAL, sidebar, 'go') = %+v, want nil", sidebarGo)
	}

	// Compat context: "<Leader>cx" in CtxChat conflicts with CtxTimeline!
	tlCX := eng.FindConflicts(vim.ModeNormal, vim.CtxTimeline, "<leader>cx")
	if len(tlCX) != 1 || tlCX[0].Sequence != "<Space>cx" {
		t.Fatalf("FindConflicts(NORMAL, timeline, '<leader>cx') = %+v, want [<Space>cx]", tlCX)
	}

	// NormalizeSequence, SplitSequence, CanonicalizeToken, ResolveEntryDescription
	if got := eng.NormalizeSequence("<leader><c-x>"); got != "<Space><C-x>" {
		t.Fatalf("NormalizeSequence = %q, want <Space><C-x>", got)
	}
	if got := vim.SplitSequence("<Leader><C-w>k"); !slices.Equal(got, []string{"<Leader>", "<C-w>", "k"}) {
		t.Fatalf("SplitSequence = %v, want [<Leader> <C-w> k]", got)
	}
	if got := vim.CanonicalizeToken("<esc>"); got != "<Esc>" {
		t.Fatalf("CanonicalizeToken(<esc>) = %q, want <Esc>", got)
	}
	if got := eng.ResolveEntryDescription(vim.EffectiveBinding{Description: "Explicit"}); got != "Explicit" {
		t.Fatalf("ResolveEntryDescription(explicit) = %q", got)
	}
	if got := eng.ResolveEntryDescription(vim.EffectiveBinding{ActionID: "act.reg_only"}); got != "From Action Registry" {
		t.Fatalf("ResolveEntryDescription(registry) = %q", got)
	}
	if got := eng.ResolveEntryDescription(vim.EffectiveBinding{Pipeline: []vim.ActionStep{{Action: "act.pipe1"}}}); got != "Pipeline Step One" {
		t.Fatalf("ResolveEntryDescription(pipeline) = %q", got)
	}
	if got := eng.ResolveEntryDescription(vim.EffectiveBinding{ActionID: "unregistered.act"}); got != "unregistered.act" {
		t.Fatalf("ResolveEntryDescription(action fallback) = %q", got)
	}
	if got := eng.ResolveEntryDescription(vim.EffectiveBinding{RHS: "5j"}); got != "→ 5j" {
		t.Fatalf("ResolveEntryDescription(rhs) = %q", got)
	}

	// NormalizeChordEvent in MatchLogical vs MatchPhysical
	eng.SetMatchMode(vim.MatchLogical)
	if got := eng.NormalizeChordEvent(vim.KeyEvent{LogicalKey: "e", PhysicalKey: "k"}); got != "e" {
		t.Fatalf("NormalizeChordEvent(logical) = %q, want e", got)
	}
	if got := eng.NormalizeChordEvent(vim.KeyEvent{LogicalKey: "Enter", Ctrl: true}); got != "<C-Enter>" {
		t.Fatalf("NormalizeChordEvent(Ctrl+Enter) = %q, want <C-Enter>", got)
	}
	eng.SetMatchMode(vim.MatchPhysical)
	if got := eng.NormalizeChordEvent(vim.KeyEvent{LogicalKey: "e", PhysicalKey: "KeyK"}); got != "k" {
		t.Fatalf("NormalizeChordEvent(physical KeyK) = %q, want k", got)
	}
	if got := eng.NormalizeChordEvent(vim.KeyEvent{LogicalKey: "4", PhysicalKey: "Digit4", Shift: true}); got != "$" {
		t.Fatalf("NormalizeChordEvent(physical Shift+Digit4) = %q, want $", got)
	}
	if got := eng.NormalizeChordEvent(vim.KeyEvent{LogicalKey: "o", PhysicalKey: "Semicolon", Shift: true}); got != ":" {
		t.Fatalf("NormalizeChordEvent(physical Shift+Semicolon) = %q, want :", got)
	}
	if got := eng.NormalizeChordEvent(vim.KeyEvent{LogicalKey: "j", PhysicalKey: ""}); got != "j" {
		t.Fatalf("NormalizeChordEvent(physical fallback) = %q, want j", got)
	}
}

func TestSessionSelectSlotBindingsAndCtrlCmdFallback(t *testing.T) {
	if got := vim.ActionSessionSelectForSlot(0); got != "" {
		t.Fatalf("ActionSessionSelectForSlot(0) = %q, want empty", got)
	}
	if got := vim.ActionSessionSelectForSlot(10); got != "" {
		t.Fatalf("ActionSessionSelectForSlot(10) = %q, want empty", got)
	}
	if slot, ok := vim.SessionSelectSlotForAction(vim.ActionNewThread); ok || slot != 0 {
		t.Fatalf("SessionSelectSlotForAction(thread.new) = (%d, %v), want (0, false)", slot, ok)
	}

	reg := vim.NewActionRegistry()
	selectedSlot := 0
	for slot := 1; slot <= 9; slot++ {
		s := slot
		actID := vim.ActionSessionSelectForSlot(s)
		if actID == "" {
			t.Fatalf("ActionSessionSelectForSlot(%d) returned empty", s)
		}
		gotSlot, ok := vim.SessionSelectSlotForAction(actID)
		if !ok || gotSlot != s {
			t.Fatalf("SessionSelectSlotForAction(%q) = (%d, %v), want (%d, true)", actID, gotSlot, ok, s)
		}
		reg.Register(actID, "Select session slot", func(map[string]string) error {
			selectedSlot = s
			return nil
		})
	}

	now := time.Now()
	for _, preset := range []vim.Preset{vim.PresetQwertyHJKL, vim.PresetColemakNEUI} {
		eng := vim.NewEngine(reg)
		eng.SetPreset(preset)
		eng.SetCtrlCmdFallback(true)

		for _, mode := range []vim.Mode{vim.ModeNormal, vim.ModeInsert} {
			eng.SetMode(mode)
			eng.SetContext(vim.CtxTimeline)
			for slot := 1; slot <= 9; slot++ {
				selectedSlot = 0
				wantAct := vim.ActionSessionSelectForSlot(slot)
				// Windows/Linux Ctrl+1..9 falls back cleanly to <Cmd-1>..<Cmd-9>
				act, ok := eng.Dispatch(now, vim.KeyChord("<C-"+string(rune('0'+slot))+">"))
				if !ok || act != wantAct || selectedSlot != slot {
					t.Fatalf("preset=%s mode=%s <C-%d>: act=%q ok=%v selected=%d, want %q/%d",
						preset, mode, slot, act, ok, selectedSlot, wantAct, slot)
				}
				// macOS <Cmd-1>..<Cmd-9> matches directly
				selectedSlot = 0
				act, ok = eng.Dispatch(now, vim.KeyChord("<Cmd-"+string(rune('0'+slot))+">"))
				if !ok || act != wantAct || selectedSlot != slot {
					t.Fatalf("preset=%s mode=%s <Cmd-%d>: act=%q ok=%v selected=%d, want %q/%d",
						preset, mode, slot, act, ok, selectedSlot, wantAct, slot)
				}
			}
		}
	}
}

func TestSessionDeleteShortcutExcludedFromInsertMode(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	for _, preset := range []vim.Preset{vim.PresetQwertyHJKL, vim.PresetColemakNEUI} {
		t.Run(string(preset), func(t *testing.T) {
			reg := vim.NewActionRegistry()
			deleteCount := 0
			reg.Register(vim.ActionSessionDelete, "Delete active session", func(map[string]string) error {
				deleteCount++
				return nil
			})
			eng := vim.NewEngine(reg)
			eng.SetPreset(preset)

			// 1. In NORMAL mode, <Cmd-S-Backspace> triggers ActionSessionDelete.
			eng.SetMode(vim.ModeNormal)
			eng.SetContext(vim.CtxGlobal)
			if !eng.HasActiveBinding("<Cmd-S-Backspace>") {
				t.Fatalf("[%s] expected <Cmd-S-Backspace> active in ModeNormal", preset)
			}
			if act, handled := eng.Dispatch(t0, "<Cmd-S-Backspace>"); !handled || act != vim.ActionSessionDelete || deleteCount != 1 {
				t.Fatalf("[%s] NORMAL <Cmd-S-Backspace> = (%q, %v, count=%d), want (%q, true, 1)",
					preset, act, handled, deleteCount, vim.ActionSessionDelete)
			}

			// 2. In INSERT mode (global & composer), <Cmd-S-Backspace> must NOT be bound.
			eng.SetMode(vim.ModeInsert)
			for _, ctx := range []vim.Context{vim.CtxGlobal, vim.CtxComposer} {
				eng.SetContext(ctx)
				if eng.HasActiveBinding("<Cmd-S-Backspace>") {
					t.Fatalf("[%s] <Cmd-S-Backspace> must NOT be bound in ModeInsert/%s", preset, ctx)
				}
				if act, handled := eng.Dispatch(t0.Add(time.Second), "<Cmd-S-Backspace>"); handled || act != "" || deleteCount != 1 {
					t.Fatalf("[%s] INSERT/%s <Cmd-S-Backspace> = (%q, %v, count=%d), want (\"\", false, 1)",
						preset, ctx, act, handled, deleteCount)
				}
			}
		})
	}
}

func TestCompletionContextDefaultBindingsAndOverrides(t *testing.T) {
	t0 := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

	for _, preset := range []vim.Preset{vim.PresetQwertyHJKL, vim.PresetColemakNEUI} {
		t.Run(string(preset), func(t *testing.T) {
			reg := vim.NewActionRegistry()
			var calls []string
			for _, id := range []string{
				vim.ActionCompletionNext,
				vim.ActionCompletionPrev,
				vim.ActionCompletionAccept,
				vim.ActionCompletionDismiss,
			} {
				actID := id
				reg.Register(actID, actID, func(map[string]string) error {
					calls = append(calls, actID)
					return nil
				})
			}

			eng := vim.NewEngine(reg)
			eng.SetPreset(preset)
			eng.SetMode(vim.ModeInsert)
			eng.SetContext(vim.CtxComposer)

			wantDefaults := map[vim.KeyChord]string{
				"<Tab>":   vim.ActionCompletionNext,
				"<S-Tab>": vim.ActionCompletionPrev,
				"<Down>":  vim.ActionCompletionNext,
				"<Up>":    vim.ActionCompletionPrev,
				"<C-n>":   vim.ActionCompletionNext,
				"<C-p>":   vim.ActionCompletionPrev,
				"<Enter>": vim.ActionCompletionAccept,
				"<C-e>":   vim.ActionCompletionDismiss,
			}

			for chord, wantAct := range wantDefaults {
				eb, ok := eng.LookupInContext(vim.ModeInsert, vim.CtxCompletion, chord)
				if !ok || eb.ActionID != wantAct {
					t.Fatalf("LookupInContext(INSERT, completion, %q) = (%+v, %v), want %q", chord, eb, ok, wantAct)
				}
				gotAct, handled := eng.DispatchInContext(t0, vim.ModeInsert, vim.CtxCompletion, chord)
				if !handled || gotAct != wantAct {
					t.Fatalf("DispatchInContext(INSERT, completion, %q) = (%q, %v), want (%q, true)", chord, gotAct, handled, wantAct)
				}
				if eng.Mode() != vim.ModeInsert || eng.Context() != vim.CtxComposer {
					t.Fatalf("DispatchInContext mutated mode/context to (%s, %s)", eng.Mode(), eng.Context())
				}
			}

			if len(calls) != len(wantDefaults) {
				t.Fatalf("expected %d dispatched completion actions, got %d (%v)", len(wantDefaults), len(calls), calls)
			}

			// LookupInContext must be strict: global/composer bindings do NOT leak into CtxCompletion.
			for _, nonCompletion := range []vim.KeyChord{"<Cmd-b>", "<S-Enter>", "<Esc>"} {
				if eb, ok := eng.LookupInContext(vim.ModeInsert, vim.CtxCompletion, nonCompletion); ok {
					t.Fatalf("LookupInContext(INSERT, completion, %q) unexpectedly matched %+v", nonCompletion, eb)
				}
			}

			// Default completion bindings must not conflict with any other action in INSERT mode.
			for chord, wantAct := range wantDefaults {
				conflicts := eng.FindConflicts(vim.ModeInsert, vim.CtxCompletion, string(chord))
				for _, c := range conflicts {
					if c.ActionID != wantAct {
						t.Fatalf("unexpected conflict for %q (%s) in CtxCompletion: %+v", chord, wantAct, c)
					}
				}
			}

			// User TOML override in context = "completion" takes precedence cleanly.
			tomlCfg := []byte(`
[[bind]]
mode = "INSERT"
context = "completion"
keys = "<Tab>"
action = "completion.accept"

[[bind]]
mode = "INSERT"
context = "completion"
keys = "<C-j>"
action = "completion.next"

[[bind]]
mode = "INSERT"
context = "completion"
keys = "<C-n>"
unbind = true
`)
			if diags, err := eng.LoadTOML(tomlCfg, nil); err != nil || len(diags) != 0 {
				t.Fatalf("LoadTOML failed: err=%v diags=%+v", err, diags)
			}
			if act, ok := eng.DispatchInContext(t0, vim.ModeInsert, vim.CtxCompletion, "<Tab>"); !ok || act != vim.ActionCompletionAccept {
				t.Fatalf("custom <Tab> = (%q, %v), want (%q, true)", act, ok, vim.ActionCompletionAccept)
			}
			if act, ok := eng.DispatchInContext(t0, vim.ModeInsert, vim.CtxCompletion, "<C-j>"); !ok || act != vim.ActionCompletionNext {
				t.Fatalf("custom <C-j> = (%q, %v), want (%q, true)", act, ok, vim.ActionCompletionNext)
			}
			if _, ok := eng.LookupInContext(vim.ModeInsert, vim.CtxCompletion, "<C-n>"); ok {
				t.Fatal("expected unbound <C-n> to be removed from CtxCompletion")
			}
		})
	}
}

func TestApprovalPeekActionConstantsAndNonConflictingPresetBindings(t *testing.T) {
	t0 := time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC)
	allApprovalActions := []string{
		vim.ActionApprovalOnce,
		vim.ActionApprovalSession,
		vim.ActionApprovalDeny,
		vim.ActionApprovalFocus,
		vim.ActionJumpNextNeedsYou,
		vim.ActionApprovalPeekToggle,
		vim.ActionApprovalPeekNext,
		vim.ActionApprovalPeekPrev,
		vim.ActionApprovalPeekDefer,
		vim.ActionApprovalPeekJumpSession,
	}

	dispatchSeq := func(t *testing.T, eng *vim.Engine, chords ...vim.KeyChord) (string, bool) {
		t.Helper()
		var act string
		var ok bool
		for i, ch := range chords {
			act, ok = eng.Dispatch(t0.Add(time.Duration(i)*25*time.Millisecond), ch)
			if i < len(chords)-1 && (!ok || act != "") {
				t.Fatalf("prefix step %d (%q) in %v = (%q, %v), want buffered", i, ch, chords, act, ok)
			}
		}
		return act, ok
	}

	for _, preset := range []vim.Preset{vim.PresetQwertyHJKL, vim.PresetColemakNEUI} {
		t.Run(string(preset), func(t *testing.T) {
			reg := vim.NewActionRegistry()
			for _, id := range allApprovalActions {
				reg.Register(id, id, func(map[string]string) error { return nil })
			}
			eng := vim.NewEngine(reg)
			eng.SetPreset(preset)
			eng.SetMode(vim.ModeNormal)
			eng.SetContext(vim.CtxChat)

			if diags := eng.ValidateRemapCycles(); len(diags) != 0 {
				t.Fatalf("preset %s has remap cycle diagnostics: %+v", preset, diags)
			}

			// Global <Leader>a* bindings (existing + new peek controls) and ]a stay intact.
			globalChecks := []struct {
				chords []vim.KeyChord
				want   string
			}{
				{[]vim.KeyChord{"]", "a"}, vim.ActionJumpNextNeedsYou},
				{[]vim.KeyChord{"<Space>", "a", "y"}, vim.ActionApprovalOnce},
				{[]vim.KeyChord{"<Space>", "a", "a"}, vim.ActionApprovalSession},
				{[]vim.KeyChord{"<Space>", "a", "d"}, vim.ActionApprovalDeny},
				{[]vim.KeyChord{"<Space>", "a", "p"}, vim.ActionApprovalFocus},
				{[]vim.KeyChord{"<Space>", "a", "k"}, vim.ActionApprovalPeekToggle},
				{[]vim.KeyChord{"<Space>", "a", "n"}, vim.ActionApprovalPeekNext},
				{[]vim.KeyChord{"<Space>", "a", "N"}, vim.ActionApprovalPeekPrev},
				{[]vim.KeyChord{"<Space>", "a", "z"}, vim.ActionApprovalPeekDefer},
				{[]vim.KeyChord{"<Space>", "a", "j"}, vim.ActionApprovalPeekJumpSession},
			}
			for _, tc := range globalChecks {
				if act, ok := dispatchSeq(t, eng, tc.chords...); !ok || act != tc.want {
					t.Fatalf("preset=%s global %v = (%q, %v), want %q", preset, tc.chords, act, ok, tc.want)
				}
			}

			// Context-scoped CtxApproval quick controls (including existing y/a/d and new peek keys).
			eng.SetContext(vim.CtxApproval)
			ctxChecks := []struct {
				key  vim.KeyChord
				want string
			}{
				{"y", vim.ActionApprovalOnce},
				{"a", vim.ActionApprovalSession},
				{"d", vim.ActionApprovalDeny},
				{"<Tab>", vim.ActionApprovalPeekNext},
				{"<S-Tab>", vim.ActionApprovalPeekPrev},
				{"x", vim.ActionApprovalPeekDefer},
				{"<Enter>", vim.ActionApprovalPeekJumpSession},
			}
			for _, tc := range ctxChecks {
				if act, ok := eng.Dispatch(t0, tc.key); !ok || act != tc.want {
					t.Fatalf("preset=%s CtxApproval %q = (%q, %v), want %q", preset, tc.key, act, ok, tc.want)
				}
			}

			// Quick keys <Tab>/<S-Tab>/x must NOT leak into CtxGlobal/CtxTimeline.
			eng.SetContext(vim.CtxGlobal)
			for _, key := range []vim.KeyChord{"<Tab>", "<S-Tab>", "x"} {
				if eng.HasActiveBinding(key) {
					t.Fatalf("preset=%s CtxApproval key %q leaked into CtxGlobal", preset, key)
				}
			}
		})
	}
}
