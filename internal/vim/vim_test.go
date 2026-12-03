package vim_test

import (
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
}
