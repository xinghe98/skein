package gui_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/vim"
)

func TestT3LayoutHotSwitchesAndModalComposer(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Verify T3 Code initial English render (Sidebar + Header + Timeline + Diff + StatusBar)
	for _, want := range []string{
		"skein",
		"SSH keepalive & Ed25519 pinning",
		"Lang: en-US",
		"Preset: qwerty-hjkl",
		"Theme: T3 Dark",
		"Diff",
		"Send to Agent",
	} {
		if !tt.HasText(want) {
			t.Fatalf("initial en-US view missing %q; texts=%v", want, tt.Texts())
		}
	}
	if app.Vim().InputMethodEnabled() {
		t.Fatal("expected InputMethod(false) in initial NORMAL mode")
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("expected OS text input active with NoInputMethod=true in NORMAL mode, got active=%v noIME=%v", active, noIME)
	}

	// 2. Bilingual hot-switch: en-US -> zh-CN
	if err := tt.Click("Lang: en-US"); err != nil {
		t.Fatalf("click locale switch: %v", err)
	}
	for _, wantZH := range []string{
		"语言: zh-CN",
		"差异",
		"零遥测",
	} {
		if !tt.HasText(wantZH) {
			t.Fatalf("zh-CN hot-switch missing %q; texts=%v", wantZH, tt.Texts())
		}
	}

	// Switch back to en-US for subsequent button assertions
	if err := tt.Click("语言: zh-CN"); err != nil {
		t.Fatalf("click locale switch back to en-US: %v", err)
	}

	// 3. Theme cycle: T3 Dark -> Everforest
	if err := tt.Click("Theme: T3 Dark"); err != nil {
		t.Fatalf("click theme cycle: %v", err)
	}
	if !tt.HasText("Theme: Everforest") {
		t.Fatalf("expected Theme: Everforest after cycling")
	}

	// 4. Keymap preset switch: qwerty-hjkl -> colemak-neui & modal INSERT via 'k'
	if err := tt.Click("Preset: qwerty-hjkl"); err != nil {
		t.Fatalf("click preset toggle: %v", err)
	}
	if app.Vim().Preset() != vim.PresetColemakNEUI {
		t.Fatalf("expected colemak-neui preset, got %s", app.Vim().Preset())
	}

	// In colemak-neui NORMAL mode, pressing 'k' enters INSERT mode and enables IME
	tt.Type("k")
	if app.Vim().Mode() != vim.ModeInsert || !app.Vim().InputMethodEnabled() {
		t.Fatalf("colemak 'k' should enter INSERT mode with IME enabled, got mode=%s ime=%v",
			app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}
	if active, noIME := tt.TextInputActive(); !active || noIME {
		t.Fatalf("expected OS IME enabled (NoInputMethod=false) in INSERT mode, got active=%v noIME=%v", active, noIME)
	}

	// 5. Shift+Enter inserts newline without submitting; Enter submits prompt
	tt.Type("First line")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("Second line")
	if tt.HasText("First line\nSecond line") && app.Vim().Mode() != vim.ModeInsert {
		t.Fatal("unexpected mode change during Shift+Enter")
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("First line\nSecond line") {
		t.Fatalf("expected submitted multi-line prompt in timeline")
	}

	// Escape returns to NORMAL mode and disables IME again
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().InputMethodEnabled() {
		t.Fatalf("Escape should return to NORMAL mode with IME disabled, got mode=%s ime=%v",
			app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}

	// 6. Resolve pending approval via NORMAL mode 'y' action
	tt.Type("y")
	if tt.HasText("Approve [y]") {
		t.Fatal("expected pending approval banner to be resolved after pressing 'y' in NORMAL mode")
	}
}
