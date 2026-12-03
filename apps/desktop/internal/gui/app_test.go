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

func TestFocusRecoveryContextNavInlineNoteIMEGuardAndLinearMerge(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. P2-5: Thought row exposes RoleButton A11y metadata and folds/unfolds with 'za' in CtxTimeline.
	if _, ok := tt.AccessByRole(ui.RoleButton, "Thought · 1.4s"); !ok {
		t.Fatalf("expected A11y RoleButton for Thought row")
	}
	tt.Type(" k") // <Space>k -> pane.focus_up -> CtxTimeline
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected CtxTimeline after <Space>k, got %s", app.Vim().Context())
	}
	tt.Type("za")
	if !tt.HasText("Verifying SHA-256 SPKI digest") {
		t.Fatalf("expected Thought details to expand after 'za'; texts=%v", tt.Texts())
	}

	// 2. P0-3: CtxDiff navigates diff files with j/k without changing sidebar thread.
	tt.Type(" l") // <Space>l -> pane.focus_right -> CtxDiff
	if app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("expected CtxDiff after <Space>l, got %s", app.Vim().Context())
	}
	tt.Type("j")
	if !tt.HasText("tls.go") {
		t.Fatalf("expected diff viewer to select tls.go on 'j' in CtxDiff")
	}
	if !tt.HasText("SSH keepalive & Ed25519 pinning") {
		t.Fatalf("expected active thread to remain unchanged when navigating in CtxDiff")
	}

	// 3. P0-1: Clicking thread row from TERMINAL mode restores NORMAL mode & disables IME.
	if err := tt.Click("Toggle terminal drawer"); err != nil {
		t.Fatalf("open terminal drawer: %v", err)
	}
	if app.Vim().Mode() != vim.ModeTerminal {
		t.Fatalf("expected TERMINAL mode, got %s", app.Vim().Mode())
	}
	// Clicking a thread outside PTY must exit TERMINAL mode cleanly.
	if err := tt.Click("MyGo D3D11 120Hz smoke check"); err != nil {
		t.Fatalf("click thread outside terminal: %v", err)
	}
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().InputMethodEnabled() {
		t.Fatalf("expected clicking thread row to restore NORMAL mode + IME disabled, got mode=%s ime=%v",
			app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}

	// Switch back to sshThread and test <C-\><C-n> PTY exit.
	if err := tt.Click("SSH keepalive & Ed25519 pinning"); err != nil {
		t.Fatalf("click ssh thread: %v", err)
	}
	tt.Type(" j") // <Space>j -> pane.focus_down -> TERMINAL
	if app.Vim().Mode() != vim.ModeTerminal {
		t.Fatalf("expected TERMINAL mode via <Space>j, got %s", app.Vim().Mode())
	}
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	tt.Key(ui.Ctrl, ui.KeyN)
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected <C-\\><C-n> to exit TERMINAL mode, got %s", app.Vim().Mode())
	}

	// 4. P0-2 & P2-4: Sidebar search enters ModePicker, renders empty state, and <Esc> restores ModeNormal.
	if err := tt.Click("Search threads & files…"); err != nil {
		t.Fatalf("click sidebar search: %v", err)
	}
	if app.Vim().Mode() != vim.ModePicker {
		t.Fatalf("expected PICKER mode when focusing search, got %s", app.Vim().Mode())
	}
	tt.Type("nonexistent-xyz")
	if !tt.HasText("No threads matching \"nonexistent-xyz\".") {
		t.Fatalf("expected localized empty search hint; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Escape from search to restore NORMAL mode, got %s", app.Vim().Mode())
	}
	// Clear search so thread remains visible.
	if err := tt.Click("Search threads & files…"); err != nil {
		t.Fatalf("refocus search: %v", err)
	}
	for range len("nonexistent-xyz") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Key(0, ui.KeyEscape)

	// 5. P0-2: Add inline note enters ModeDiffNote and focuses input; Enter sends to timeline.
	if err := tt.Click("+ Add inline note"); err != nil {
		t.Fatalf("click + Add inline note: %v", err)
	}
	if app.Vim().Mode() != vim.ModeDiffNote {
		t.Fatalf("expected DIFF-NOTE mode after adding inline note, got %s", app.Vim().Mode())
	}
	tt.Type("Verify keepalive interval")
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Enter in diff note to submit and restore NORMAL mode, got %s", app.Vim().Mode())
	}
	if !tt.HasText("Verify keepalive interval") {
		t.Fatalf("expected submitted inline note in timeline; texts=%v", tt.Texts())
	}

	// 6. P1-2: Per-session IME toggle capsule and @file ASCII Guard.
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeInsert || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected INSERT mode with IME enabled")
	}
	tt.Type("check @ssh.go")
	if app.Vim().InputMethodEnabled() || !tt.HasText("IME: ASCII (@/)") {
		t.Fatalf("expected ASCII Guard active for unclosed @ssh.go token, ime=%v texts=%v",
			app.Vim().InputMethodEnabled(), tt.Texts())
	}
	tt.Type(" ")
	if !app.Vim().InputMethodEnabled() || !tt.HasText("IME: ON") {
		t.Fatalf("expected IME restored after closing @ssh.go with space, ime=%v", app.Vim().InputMethodEnabled())
	}
	if err := tt.Click("IME: ON"); err != nil {
		t.Fatalf("click IME capsule toggle: %v", err)
	}
	if !tt.HasText("IME: EN") || app.Vim().InputMethodEnabled() {
		t.Fatalf("expected session IME toggled off to IME: EN")
	}
	tt.Key(0, ui.KeyEscape)

	// 7. P0-4: Linear Merge Popover validates against bare "Merge branch" and submits valid Squash commit.
	if err := tt.Click("+138 -7 Commit"); err != nil {
		t.Fatalf("click Commit summary button: %v", err)
	}
	if !tt.HasText("Linear Merge (feat/wss → main)") {
		t.Fatalf("expected linear merge popover to open; texts=%v", tt.Texts())
	}
	if err := tt.Click("Semantic commit title (e.g. feat(wss): add keepalive)"); err != nil {
		t.Fatalf("focus commit message input: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Merge branch 'feat/wss'")
	if !tt.HasText("Policy guard: bare 'Merge branch ...' commit titles are forbidden.") {
		t.Fatalf("expected bare merge guard message; texts=%v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("feat(wss): add 15s SSH keepalive")
	if err := tt.Click("Linear Merge"); err != nil {
		t.Fatalf("click Linear Merge confirm: %v", err)
	}
	if !tt.HasText("feat(wss): add 15s SSH keepalive") {
		t.Fatalf("expected linear merge confirmation message in timeline")
	}

	// 8. P2-3: Narrow 920px window collapses header options into compact menu.
	tt.SetSize(920, 580)
	if !tt.HasText("⚙ Options") {
		t.Fatalf("expected narrow 920px header to collapse into compact Options menu; texts=%v", tt.Texts())
	}
}
