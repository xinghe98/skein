package gui_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestWorkbenchLayoutHotSwitchesAndModalComposer(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Verify Skein initial English render (slimmed main screen, right diff panel hidden by default, zero settings clutter or telemetry slogans)
	if app.RightPanelOpen() {
		t.Fatal("expected right review panel hidden by default on startup")
	}
	if tt.HasText("Diff") {
		t.Fatalf("expected right review panel Diff tab absent by default; texts=%v", tt.Texts())
	}
	for _, want := range []string{
		"skein",
		"SSH keepalive & Ed25519 pinning",
		"Settings",
	} {
		if !tt.HasText(want) {
			t.Fatalf("initial en-US view missing %q; texts=%v", want, tt.Texts())
		}
	}
	// Open right review panel explicitly and verify Diff & Send to Agent render cleanly.
	if err := tt.Click("Toggle review panel"); err != nil {
		t.Fatalf("open right review panel: %v", err)
	}
	if !app.RightPanelOpen() {
		t.Fatal("expected right review panel open after clicking Toggle review panel")
	}
	for _, want := range []string{
		"Diff",
		"Send to Agent",
	} {
		if !tt.HasText(want) {
			t.Fatalf("en-US right panel view missing %q; texts=%v", want, tt.Texts())
		}
	}
	for _, forbid := range []string{"Lang:", "Preset:", "Theme:", "0Tel", "0 Telemetry", "Remote Hosts"} {
		if tt.HasText(forbid) {
			t.Fatalf("slimmed main screen must not contain %q; texts=%v", forbid, tt.Texts())
		}
	}
	if app.Vim().InputMethodEnabled() {
		t.Fatal("expected InputMethod(false) in initial NORMAL mode")
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("expected OS text input active with NoInputMethod=true in NORMAL mode, got active=%v noIME=%v", active, noIME)
	}

	// 2. Bilingual hot-switch via in-place Settings: en-US -> zh-CN
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click bottom-left Settings: %v", err)
	}
	if err := tt.Click("简体中文"); err != nil {
		t.Fatalf("click zh-CN in Settings: %v", err)
	}
	if app.EffectiveLocale() != "zh-CN" {
		t.Fatalf("expected locale zh-CN, got %q", app.EffectiveLocale())
	}
	if err := tt.Click("← 返回"); err != nil {
		t.Fatalf("click Back from Settings: %v", err)
	}
	for _, wantZH := range []string{
		"差异",
		"设置",
	} {
		if !tt.HasText(wantZH) {
			t.Fatalf("zh-CN hot-switch missing %q; texts=%v", wantZH, tt.Texts())
		}
	}
	if tt.HasText("零遥测") {
		t.Fatalf("zh-CN UI must not contain 零遥测; texts=%v", tt.Texts())
	}

	// Switch back to en-US, switch theme to Everforest, and switch preset to colemak-neui via Settings
	if err := tt.Click("设置"); err != nil {
		t.Fatalf("reopen Settings (zh-CN): %v", err)
	}
	if err := tt.Click("English"); err != nil {
		t.Fatalf("switch back to English: %v", err)
	}

	// 3. Theme switch: default Dusk Light -> Everforest in Appearance page
	if app.CurrentThemeName() != "Dusk Light" {
		t.Fatalf("expected default theme Dusk Light active, got %q", app.CurrentThemeName())
	}
	if err := tt.Click("Appearance"); err != nil {
		t.Fatalf("click Appearance nav: %v", err)
	}
	if err := tt.Click("Everforest"); err != nil {
		t.Fatalf("click Everforest swatch: %v", err)
	}
	if app.CurrentThemeName() != "Everforest" {
		t.Fatalf("expected Everforest theme active, got %q", app.CurrentThemeName())
	}

	// 4. Keymap preset switch: qwerty-hjkl -> colemak-neui in Shortcuts & Input page
	if err := tt.Click("Shortcuts & Input"); err != nil {
		t.Fatalf("click Shortcuts & Input nav: %v", err)
	}
	if err := tt.Click("colemak-neui"); err != nil {
		t.Fatalf("click colemak-neui preset: %v", err)
	}
	if app.Vim().Preset() != vim.PresetColemakNEUI {
		t.Fatalf("expected colemak-neui preset, got %s", app.Vim().Preset())
	}
	if err := tt.Click("← Back"); err != nil {
		t.Fatalf("click Back from Settings: %v", err)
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
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline || app.Vim().InputMethodEnabled() {
		t.Fatalf("Enter submit should return to NORMAL/CtxTimeline with IME disabled, got mode=%s ctx=%s ime=%v",
			app.Vim().Mode(), app.Vim().Context(), app.Vim().InputMethodEnabled())
	}

	// 6. Resolve pending approval via <Leader>ay action (bare 'y' is reserved for Vim yy/yc/yiw)
	tt.Type(" ay")
	if tt.HasText("Approve [y]") {
		t.Fatal("expected pending approval banner to be resolved after pressing <Leader>ay in NORMAL mode")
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
	if _, ok := tt.AccessByRole(ui.RoleButton, "Thought 1.4s"); !ok {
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

	// Switch back to sshThread -> CtxTimeline -> <Space>j -> CtxComposer -> <Space>j -> TERMINAL -> <C-\><C-n> -> CtxTimeline.
	if err := tt.Click("SSH keepalive & Ed25519 pinning"); err != nil {
		t.Fatalf("click ssh thread: %v", err)
	}
	tt.Type(" l") // <Space>l from CtxSidebar -> CtxTimeline
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected NORMAL/CtxTimeline via <Space>l, got mode=%s ctx=%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type(" j") // <Space>j -> pane.focus_down -> CtxComposer (ModeNormal)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected NORMAL/CtxComposer via first <Space>j, got mode=%s ctx=%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type(" j") // <Space>j -> pane.focus_down -> ModeTerminal (CtxPTY)
	if app.Vim().Mode() != vim.ModeTerminal || app.Vim().Context() != vim.CtxPTY {
		t.Fatalf("expected TERMINAL/CtxPTY via second <Space>j, got mode=%s ctx=%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	tt.Key(ui.Ctrl, ui.KeyN)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <C-\\><C-n> to exit TERMINAL mode to NORMAL/CtxTimeline, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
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
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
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

	// 6. P1-2: @file ASCII Guard indicator and <C-Space> per-session IME toggle.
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
	if !app.Vim().InputMethodEnabled() || tt.HasText("IME: ASCII (@/)") {
		t.Fatalf("expected IME restored and ASCII guard badge hidden after closing @ssh.go with space, ime=%v", app.Vim().InputMethodEnabled())
	}
	tt.Key(ui.Ctrl, ui.KeySpace)
	if app.Vim().InputMethodEnabled() {
		t.Fatalf("expected <C-Space> to toggle session IME off")
	}
	tt.Key(0, ui.KeyEscape)

	// 7. P0-4: Linear Merge Popover validates against bare "Merge branch" and submits valid Squash commit.
	if err := tt.Click("Commit"); err != nil {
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

	// 8. P2-3: Narrow 920px window keeps slimmed header clean without compact Options or Open-in-editor clutter.
	tt.Resize(920, 580)
	if tt.HasText("⚙ Options") || !tt.HasText("Commit") || tt.HasText("Open in nvim") {
		t.Fatalf("expected slimmed 920px header without Options or Open-in-editor button; texts=%v", tt.Texts())
	}
}

// -----------------------------------------------------------------------------
// Wave 3 Tests: Picker, Flash, which-key, Diagnostics, Remote/QR, Security,
// Syncing/Optimistic Retry, Merge Conflict Recovery & Live Daemon Pool E2E
// -----------------------------------------------------------------------------

func TestDualColumnFuzzyPickerFlashAndWhichKey(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. <Cmd-p> (<C-p>) opens Dual-Column Fuzzy Picker modal
	tt.Key(ui.Cmd, ui.KeyP)
	if app.Vim().Mode() != vim.ModePicker || app.Vim().Context() != vim.CtxPicker {
		t.Fatalf("expected ModePicker/CtxPicker on <Cmd-p>, got mode=%s ctx=%s", app.Vim().Mode(), app.Vim().Context())
	}
	for _, want := range []string{"Quick Picker", "Threads", "Files", "Actions", "Hosts"} {
		if !tt.HasText(want) {
			t.Fatalf("picker missing %q; texts=%v", want, tt.Texts())
		}
	}

	// <Esc> closes Picker -> NORMAL
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Escape from picker to restore NORMAL, got %s", app.Vim().Mode())
	}

	// Re-open via <Cmd-p>, fuzzy-filter for Antigravity thread, <Enter> switches to it
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Type("Antigravity")
	if !tt.HasText("Antigravity ACP stdio adapter") {
		t.Fatalf("expected Antigravity thread in fuzzy results")
	}
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Enter in picker to restore NORMAL mode, got %s", app.Vim().Mode())
	}
	if !tt.HasText("agy acp") {
		t.Fatalf("expected active thread switched to Antigravity ACP stdio adapter; texts=%v", tt.Texts())
	}

	// 2. Interactive Flash Jump Overlay ('s')
	// Switch back to SSH thread so multiple Ed25519 targets exist in timeline + sidebar.
	if err := tt.Click("SSH keepalive & Ed25519 pinning"); err != nil {
		t.Fatalf("click ssh thread: %v", err)
	}
	tt.Type("s")
	if app.Vim().Mode() != vim.ModeOverlay {
		t.Fatalf("expected ModeOverlay in Flash mode, got %s", app.Vim().Mode())
	}
	tt.Type("Ed25519")
	targets := app.FlashRuntime().Targets()
	if len(targets) < 2 {
		t.Fatalf("expected >= 2 Flash targets for Ed25519, got %d", len(targets))
	}
	// Verify post-word non-occluding jump badge renders immediately after matched word
	// (sidebar thread rows render token + [label] adjacent; timeline messages render inline RichText token[label]).
	firstLabel := targets[0].Label
	if firstLabel == "" || !tt.HasText("["+firstLabel+"]") {
		t.Fatalf("expected Flash badge [%s]; texts=%v", firstLabel, tt.Texts())
	}
	foundRichTextMatch := false
	for _, tgt := range targets {
		if strings.HasPrefix(tgt.SourceID, "msg:") && tt.HasText("Ed25519["+tgt.Label+"]") {
			foundRichTextMatch = true
			break
		}
	}
	if !foundRichTextMatch {
		t.Fatalf("expected non-occluding post-word RichText Flash label Ed25519[<label>]; targets=%+v texts=%v", targets, tt.Texts())
	}
	// Jump to first target (sidebar thread or message) and verify return to NORMAL.
	tt.Type(firstLabel)
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected Flash jump to return to NORMAL mode, got %s", app.Vim().Mode())
	}

	// Also verify Flash jump to a timeline message specifically and non-match dimming path.
	tt.Type("s")
	tt.Type("keepalive")
	msgTargetLabel := ""
	for _, tgt := range app.FlashRuntime().Targets() {
		if strings.HasPrefix(tgt.SourceID, "msg:") && tgt.Label != "" {
			msgTargetLabel = tgt.Label
			break
		}
	}
	if msgTargetLabel == "" {
		t.Fatalf("expected a msg: Flash target for keepalive; targets=%+v", app.FlashRuntime().Targets())
	}
	tt.Type(msgTargetLabel)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected jumping to msg target to focus CtxTimeline in NORMAL mode, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 3. which-key popup after <Space> prefix delay, including nested <Space>o group
	tt.Type(" ")
	if app.Vim().PendingSeq() != "<Space>" {
		t.Fatalf("expected pendingSeq <Space>, got %q", app.Vim().PendingSeq())
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("which-key · <Space>") || !tt.HasText("Focus right pane") || !tt.HasText("+o") {
		t.Fatalf("expected which-key popup with <Space> hints; texts=%v", tt.Texts())
	}
	tt.Type("o")
	if app.Vim().PendingSeq() != "<Space>o" {
		t.Fatalf("expected pendingSeq <Space>o, got %q", app.Vim().PendingSeq())
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("which-key · <Space>o") || !tt.HasText("Toggle terminal") {
		t.Fatalf("expected which-key popup for <Space>o -> Toggle terminal; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().PendingSeq() != "" {
		t.Fatalf("expected Escape to clear pendingSeq, got %q", app.Vim().PendingSeq())
	}
}

func TestConfigCustomThemesStatusbarTablineAndDiagnosticBanner(t *testing.T) {
	homeDir := t.TempDir()
	themesDir := filepath.Join(homeDir, "themes")
	if err := os.MkdirAll(themesDir, 0o700); err != nil {
		t.Fatalf("mkdir themes: %v", err)
	}

	validTheme := `
name = "Nordic Smoke"
dark = true
accent = "#88c0d0"
background = "#2e3440"
surface = "#3b4252"
sidebar_bg = "#272c36"
`
	if err := os.WriteFile(filepath.Join(themesDir, "nordic.toml"), []byte(validTheme), 0o600); err != nil {
		t.Fatalf("write theme: %v", err)
	}

	validCfg := `
language = "en-US"
theme = "Nordic Smoke"
preset = "colemak-neui"
ime_mode = "remember"
editor = "nvim"

[layout]
sidebar_width = 260.0
right_panel_width = 430.0
terminal_height = 220.0
statusbar = "lualine"
show_tabline = true
`
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte(validCfg), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}

	cfgMgr, _, err := config.NewManager(homeDir)
	if err != nil {
		t.Fatalf("config.NewManager: %v", err)
	}

	var openedBin string
	var openedArgs []string
	app := gui.New(gui.Options{
		Headless:  true,
		ConfigMgr: cfgMgr,
		HomeDir:   homeDir,
		EditorLauncher: func(bin string, args []string) error {
			openedBin = bin
			openedArgs = append([]string(nil), args...)
			return nil
		},
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	if app.CurrentThemeName() != "Nordic Smoke" {
		t.Fatalf("expected custom theme Nordic Smoke active; got %q", app.CurrentThemeName())
	}
	if app.Vim().Preset() != vim.PresetColemakNEUI {
		t.Fatalf("expected colemak-neui preset from config.toml; got %s", app.Vim().Preset())
	}
	if !tt.HasText("1. MyGo D3D11 120Hz smoke check") {
		t.Fatalf("expected numbered tabline when show_tabline = true; texts=%v", tt.Texts())
	}

	// Inject invalid config.toml (bad statusbar enum on line 12) + invalid theme hex
	badCfg := `
language = "en-US"
theme = "Nordic Smoke"
preset = "colemak-neui"
ime_mode = "remember"
editor = "nvim"

[layout]
sidebar_width = 260.0
right_panel_width = 430.0
terminal_height = 220.0
statusbar = "bogus-status"
show_tabline = true
`
	if err := os.WriteFile(cfgPath, []byte(badCfg), 0o600); err != nil {
		t.Fatalf("write bad config.toml: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()

	// Must show non-modal diagnostic banner AND preserve last known-good snapshot ("Nordic Smoke", "colemak-neui", tabline)
	if !tt.HasText("Config error at") || !tt.HasText("config.toml:12:") {
		t.Fatalf("expected diagnostic banner with config.toml:12 coordinates; texts=%v", tt.Texts())
	}
	if app.CurrentThemeName() != "Nordic Smoke" || !tt.HasText("1. MyGo D3D11 120Hz smoke check") {
		t.Fatalf("expected last known-good snapshot preserved on failed reload")
	}

	if err := tt.Click("Open in nvim +12"); err != nil {
		t.Fatalf("click Open in nvim +12: %v", err)
	}
	if openedBin != "nvim" || len(openedArgs) < 2 || openedArgs[0] != "+12" || !strings.HasSuffix(openedArgs[1], "config.toml") {
		t.Fatalf("unexpected editor command: bin=%q args=%v", openedBin, openedArgs)
	}

	if err := tt.Click("✕ Dismiss"); err != nil {
		t.Fatalf("click Dismiss banner: %v", err)
	}
	if tt.HasText("Config error at") {
		t.Fatalf("expected diagnostic banner dismissed")
	}
}

func TestRemoteHostsPairingQRCountdownAndSecurityBlockingModal(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. P1-4: Open Hosts & Pairing via Settings -> Hosts & Pairing
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click Settings: %v", err)
	}
	if err := tt.Click("Hosts & Pairing"); err != nil {
		t.Fatalf("click Hosts & Pairing nav: %v", err)
	}
	if !tt.HasText("Mobile & Remote Pairing") {
		t.Fatalf("expected Hosts & Pairing Settings page; texts=%v", tt.Texts())
	}
	if err := tt.Click("Generate Pairing Code"); err != nil {
		t.Fatalf("click Generate Pairing Code: %v", err)
	}
	for _, want := range []string{"SKN-", "✓ Direct WSS", "✓ E2EE Relay Fallback", "Expires in 05:00"} {
		if !tt.HasText(want) {
			t.Fatalf("pairing page missing %q; texts=%v", want, tt.Texts())
		}
	}
	// Procedural QR matrix renders with RoleImage
	var qrFound bool
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleImage && strings.Contains(acc.Name, "SKN-") {
			qrFound = true
			break
		}
	}
	if !qrFound {
		t.Fatalf("expected RoleImage QR code node in accessibility tree")
	}

	// Advance 5:02 -> pairing code expires and offers Regenerate Pairing Code
	tt.Advance(5*time.Minute + 2*time.Second)
	tt.Frame()
	if !tt.HasText("Pairing code expired") || !tt.HasText("Regenerate Pairing Code") {
		t.Fatalf("expected expired pairing code state + Regenerate button; texts=%v", tt.Texts())
	}
	if err := tt.Click("Regenerate Pairing Code"); err != nil {
		t.Fatalf("click Regenerate Pairing Code: %v", err)
	}
	if !tt.HasText("Expires in 05:00") {
		t.Fatalf("expected regenerated 05:00 pairing countdown; texts=%v", tt.Texts())
	}
	if err := tt.Click("← Back"); err != nil {
		t.Fatalf("close settings: %v", err)
	}

	// 2. P1-5: High-Risk Security Blocking Modal (NO "Ignore risk" / bypass button anywhere)
	expectedFP := "sha256:00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	actualFP := "sha256:ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"
	app.TriggerSecurityMismatch("host-devbox", protocol.NewRPCError(
		protocol.CodeFingerprintInvalid,
		protocol.ErrCertFingerprintMismatch,
		"fingerprint mismatch",
		map[string]any{
			"host":     "devbox.tailnet",
			"expected": expectedFP,
			"actual":   actualFP,
		},
	))
	tt.Frame()

	for _, want := range []string{
		"Security Alert: Peer Verification Failed",
		"devbox.tailnet",
		"sha256: 0011 2233 4455",
		"sha256: ffee ddcc bbaa",
		"Re-enter Pairing Code / Update Host Pin",
		"Disconnect & Close",
	} {
		if !tt.HasText(want) {
			t.Fatalf("security blocking modal missing %q; texts=%v", want, tt.Texts())
		}
	}

	// Escape must NOT dismiss the High-Risk Security Blocking Modal
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("Security Alert: Peer Verification Failed") {
		t.Fatal("Escape must never bypass Security Blocking Modal")
	}

	// Verify NO "Ignore risk" / "Trust anyway" / bypass button exists anywhere in texts
	for _, txt := range tt.Texts() {
		lower := strings.ToLower(txt)
		for _, forbidden := range []string{"ignore", "trust anyway", "proceed anyway", "bypass", "忽略风险", "继续连接"} {
			if strings.Contains(lower, forbidden) {
				t.Fatalf("security policy violation: found forbidden bypass text %q", txt)
			}
		}
	}

	if err := tt.Click("Disconnect & Close"); err != nil {
		t.Fatalf("click Disconnect & Close: %v", err)
	}
	if tt.HasText("Security Alert: Peer Verification Failed") {
		t.Fatal("expected Disconnect & Close to close security modal")
	}
}

func TestSyncingApprovalLockoutAndOptimisticRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	replayGate := make(chan struct{})
	dropNextTurnStart := atomic.Bool{}
	var retriedClientMsgIDs []string
	var retriedMu sync.Mutex

	mockSrv := &guiMockSyncServer{
		replayGate:        replayGate,
		dropNextTurnStart: &dropNextTurnStart,
		onTurnStart: func(cmsgID string) {
			retriedMu.Lock()
			retriedClientMsgIDs = append(retriedClientMsgIDs, cmsgID)
			retriedMu.Unlock()
		},
	}

	pool := client.NewPool(client.PoolOptions{
		LocalDialer: mockSrv,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-sync",
		Name:          "syncbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://syncbox",
		ZeroTelemetry: true,
	}, "tok-sync"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	// Connect initially at seq 1 with an active session & pending approval
	mockSrv.initialEvents = true
	if err := pool.ConnectHost(ctx, "host-sync"); err != nil {
		t.Fatalf("initial ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-sync")
	_, _ = pool.ListSessions(ctx, "host-sync", "proj-sync", false)
	_, _ = pool.ListApprovals(ctx, "host-sync", "sess-sync")

	// Submit an optimistic turn while dropping turn.start server-side, then disconnect -> reconnect
	dropNextTurnStart.Store(true)
	cMsgID, _ := pool.StartTurn(ctx, "host-sync", protocol.StartTurnParams{
		SessionID: "sess-sync",
		Prompt:    "Unconfirmed optimistic prompt",
	}, "cmsg_retry_1")
	if cMsgID != "cmsg_retry_1" {
		t.Fatalf("unexpected clientMsgID %q", cMsgID)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	if !tt.HasText("Unconfirmed optimistic prompt") {
		t.Fatalf("expected optimistic user bubble immediately; texts=%v", tt.Texts())
	}

	// Simulate reconnect with server ahead (seq=3) while events.replay blocks on replayGate -> PhaseSyncingSeq
	_ = pool.DisconnectHost("host-sync")
	mockSrv.serverSeq.Store(3)
	mockSrv.blockReplay.Store(true)

	reconnDone := make(chan error, 1)
	go func() {
		reconnDone <- pool.ConnectHost(ctx, "host-sync")
	}()

	// Wait until PhaseSyncingSeq is active
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && !pool.IsSyncing("host-sync") {
		time.Sleep(10 * time.Millisecond)
	}
	if !pool.IsSyncing("host-sync") {
		t.Fatal("expected pool.IsSyncing(host-sync) == true")
	}

	tt.Frame()
	if !tt.HasText("↻ Syncing") || !tt.HasText("approvals temporarily locked") {
		t.Fatalf("expected syncing header pill and approval lockout notice; texts=%v", tt.Texts())
	}
	accApprove, ok := tt.AccessByRole(ui.RoleButton, "Approve [y]")
	if !ok || !accApprove.Disabled {
		t.Fatalf("expected Approve [y] button Disabled=true during PhaseSyncingSeq, ok=%v acc=%+v", ok, accApprove)
	}
	// Pressing 'y' in NORMAL mode must also NOT resolve approval while syncing
	tt.Type("y")
	if !tt.HasText("Approve [y]") {
		t.Fatal("NORMAL mode 'y' must not resolve approval while syncing")
	}

	// Release replayGate -> reaches PhaseLive; unconfirmed optimistic bubble becomes DeliveryFailed!
	close(replayGate)
	if err := <-reconnDone; err != nil {
		t.Fatalf("reconnect failed: %v", err)
	}
	tt.Frame()

	if tt.HasText("approvals temporarily locked") {
		t.Fatalf("expected approval lockout to clear after PhaseSyncingSeq completes")
	}
	if !tt.HasText("! Not delivered · Click to Retry") {
		t.Fatalf("expected failed optimistic retry CTA after reconnect; texts=%v", tt.Texts())
	}

	dropNextTurnStart.Store(false)
	if err := tt.Click("! Not delivered · Click to Retry"); err != nil {
		t.Fatalf("click retry CTA: %v", err)
	}

	retryDeadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(retryDeadline) {
		retriedMu.Lock()
		n := len(retriedClientMsgIDs)
		retriedMu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	retriedMu.Lock()
	if len(retriedClientMsgIDs) < 2 || retriedClientMsgIDs[1] != "cmsg_retry_1" {
		t.Fatalf("expected RetryOptimistic to resend same client_msg_id cmsg_retry_1, got %v", retriedClientMsgIDs)
	}
	retriedMu.Unlock()
}

func TestLiveDaemonServerPoolProjectionAndLinearMergeConflictRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	repoRoot := initTestGitRepo(t)
	homeDir := filepath.Join(t.TempDir(), "daemon-home")
	drv := &guiMockDriver{kind: protocol.HarnessCodex}

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:        homeDir,
		HostID:         "host-live",
		HostName:       "livebox",
		LoopbackListen: "127.0.0.1:0",
		WriteEndpoint:  true,
		Drivers:        []adapter.Driver{drv},
	})
	if err != nil {
		t.Fatalf("daemon.NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	defer func() {
		shCtx, shCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shCancel()
		_ = srv.Shutdown(shCtx)
	}()

	pool := client.NewPool(client.PoolOptions{HomeDir: homeDir})
	defer pool.Close()

	hs, err := pool.ConnectLocal(ctx, homeDir, false, nil)
	if err != nil {
		t.Fatalf("ConnectLocal: %v", err)
	}

	proj, err := pool.OpenProject(ctx, hs.Host.ID, repoRoot, "live-proj")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	wtDir := filepath.Join(t.TempDir(), "wt-conflict")
	wt, err := pool.CreateWorktree(ctx, hs.Host.ID, client.CreateWorktreeParams{
		ProjectID: proj.ID,
		Name:      "wt-feat",
		Branch:    "feat/conflict-check",
		Path:      wtDir,
	})
	if err != nil {
		t.Fatalf("CreateWorktree: %v", err)
	}

	// Introduce conflicting edits on main and feat/conflict-check for P0-4 conflict recovery test
	runGitCmd(t, wtDir, "commit", "--allow-empty", "-m", "noop")
	if err := os.WriteFile(filepath.Join(wtDir, "shared.txt"), []byte("feature-branch-line\n"), 0o644); err != nil {
		t.Fatalf("write feature shared.txt: %v", err)
	}
	runGitCmd(t, wtDir, "add", "shared.txt")
	runGitCmd(t, wtDir, "commit", "-m", "feat: edit shared.txt")

	if err := os.WriteFile(filepath.Join(repoRoot, "shared.txt"), []byte("main-branch-line\n"), 0o644); err != nil {
		t.Fatalf("write main shared.txt: %v", err)
	}
	runGitCmd(t, repoRoot, "add", "shared.txt")
	runGitCmd(t, repoRoot, "commit", "-m", "main: conflicting edit shared.txt")

	sess, err := pool.CreateSession(ctx, hs.Host.ID, protocol.CreateSessionParams{
		ProjectID:  proj.ID,
		WorktreeID: wt.ID,
		Title:      "Live daemon E2E thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessAsk,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Also refresh diff stats onto pool so header Commit button is visible
	if err := os.WriteFile(filepath.Join(wtDir, "note.txt"), []byte("extra line\n"), 0o644); err != nil {
		t.Fatalf("write note.txt: %v", err)
	}
	runGitCmd(t, wtDir, "add", "note.txt")
	runGitCmd(t, wtDir, "commit", "-m", "feat: add note")
	// Add unstaged change in worktree so DiffWorktree reports additions
	if err := os.WriteFile(filepath.Join(wtDir, "note.txt"), []byte("extra line\nworking diff\n"), 0o644); err != nil {
		t.Fatalf("modify note.txt: %v", err)
	}
	_, _ = pool.DiffWorktree(ctx, hs.Host.ID, wt.ID)

	if _, err := pool.StartTurn(ctx, hs.Host.ID, protocol.StartTurnParams{
		SessionID: sess.ID,
		Prompt:    "Run live daemon check",
	}, "cmsg_live_1"); err != nil {
		t.Fatalf("StartTurn: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Wait for live session + assistant reply to project onto GUI
	waitForCondition(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Live daemon E2E thread") && tt.HasText("live-done: Run live daemon check")
	}, "live daemon projection in GUI")

	// Open right review panel and test Diff Keep/Revert controls render and execute without errors
	if err := tt.Click("Toggle review panel"); err != nil {
		t.Fatalf("open right review panel: %v", err)
	}
	if !tt.HasText("Keep") || !tt.HasText("Revert") {
		t.Fatalf("expected Keep/Revert diff controls; texts=%v", tt.Texts())
	}

	// Trigger Linear Merge on conflicting branch -> P0-4 Linear Merge Conflict Recovery Card!
	if err := tt.Click("Commit"); err != nil {
		// Commit button has additions/deletions prefix; find exact label dynamically
		var commitLbl string
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, "Commit") {
				commitLbl = txt
				break
			}
		}
		if commitLbl == "" {
			t.Fatalf("missing Commit button; texts=%v", tt.Texts())
		}
		if err := tt.Click(commitLbl); err != nil {
			t.Fatalf("click commit button %q: %v", commitLbl, err)
		}
	}
	if err := tt.Click("Semantic commit title (e.g. feat(wss): add keepalive)"); err != nil {
		t.Fatalf("focus commit msg input: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("feat(conflict): attempt squash")
	if err := tt.Click("Linear Merge"); err != nil {
		t.Fatalf("click Linear Merge: %v", err)
	}

	waitForCondition(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Linear merge conflict on feat/conflict-check") &&
			tt.HasText("shared.txt") &&
			tt.HasText("Ask Agent to Resolve in Worktree")
	}, "linear merge conflict recovery card")

	if err := tt.Click("Ask Agent to Resolve in Worktree"); err != nil {
		t.Fatalf("click Ask Agent to Resolve in Worktree: %v", err)
	}
	waitForCondition(t, tt, 5*time.Second, func() bool {
		return tt.HasText("Resolve linear squash merge conflicts")
	}, "conflict resolution prompt sent to active thread")
}

func TestCapabilitiesGatingAndDiffHunkActions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	mockSrv := &guiMockSyncServer{
		restrictedCaps: true,
	}
	pool := client.NewPool(client.PoolOptions{LocalDialer: mockSrv})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-caps",
		Name:          "capsbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://capsbox",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-caps"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-caps")
	_, _ = pool.ListSessions(ctx, "host-caps", "proj-sync", false)

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	if _, ok := tt.AccessByRole(ui.RoleButton, "Fork"); ok {
		t.Fatal("Fork button must be completely removed from composer")
	}
	// Verify headless Diff Keep/Revert works cleanly too
	app2 := gui.New(gui.Options{Headless: true, InitialLocale: "en-US"})
	defer app2.Close()
	tt2 := ui.NewTester(app2.View, 1380, 860)
	if err := tt2.Click("Toggle review panel"); err != nil {
		t.Fatalf("open right review panel: %v", err)
	}
	if err := tt2.Click("Keep"); err != nil {
		t.Fatalf("click Diff Keep: %v", err)
	}
}

// -----------------------------------------------------------------------------
// Test Helpers for Live Daemon, Git Conflict & Syncing Mock Stream
// -----------------------------------------------------------------------------

func waitForCondition(t *testing.T, tt *ui.Tester, timeout time.Duration, pred func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		tt.Frame()
		if pred() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts=%v", desc, tt.Texts())
}

func initTestGitRepo(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir repo: %v", err)
	}
	runGitCmd(t, dir, "init", "-b", "main")
	runGitCmd(t, dir, "config", "user.email", "skein@example.com")
	runGitCmd(t, dir, "config", "user.name", "Skein Test")
	if err := os.WriteFile(filepath.Join(dir, "shared.txt"), []byte("base\n"), 0o644); err != nil {
		t.Fatalf("write base shared.txt: %v", err)
	}
	runGitCmd(t, dir, "add", "shared.txt")
	runGitCmd(t, dir, "commit", "-m", "chore: initial commit")
	return dir
}

func runGitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}

type guiMockDriver struct {
	kind protocol.HarnessKind
}

func (d *guiMockDriver) Kind() protocol.HarnessKind { return d.kind }
func (d *guiMockDriver) Probe(context.Context) (protocol.HarnessInfo, error) {
	return protocol.HarnessInfo{
		Kind:        d.kind,
		DisplayName: "Mock Codex",
		Available:   true,
		Capabilities: protocol.Capabilities{
			CanSteer:            true,
			CanResume:           true,
			SupportsThinking:    true,
			SupportsApprovals:   true,
			SupportsModelSwitch: true,
			SupportsCancel:      true,
		},
	}, nil
}

func (d *guiMockDriver) StartSession(_ context.Context, cfg adapter.SessionConfig) (adapter.SessionHandle, error) {
	return &guiMockHandle{kind: d.kind, cfg: cfg}, nil
}

type guiMockHandle struct {
	kind protocol.HarnessKind
	cfg  adapter.SessionConfig
}

func (h *guiMockHandle) Kind() protocol.HarnessKind { return h.kind }
func (h *guiMockHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{
		CanSteer:            true,
		CanResume:           true,
		SupportsThinking:    true,
		SupportsApprovals:   true,
		SupportsModelSwitch: true,
		SupportsCancel:      true,
	}
}
func (h *guiMockHandle) StartTurn(ctx context.Context, req adapter.TurnRequest) error {
	go func() {
		_ = h.cfg.Sink.Emit(ctx, protocol.EventMessageCompleted, req.TurnID, protocol.MessageCompletedPayload{
			MessageID: "m_" + req.TurnID,
			Role:      protocol.RoleAssistant,
			Content:   "live-done: " + req.Prompt,
		})
		_ = h.cfg.Sink.Emit(ctx, protocol.EventTurnCompleted, req.TurnID, protocol.TurnCompletedPayload{
			TurnID:     req.TurnID,
			StopReason: "end_turn",
		})
	}()
	return nil
}
func (h *guiMockHandle) SteerTurn(context.Context, adapter.SteerRequest) error { return nil }
func (h *guiMockHandle) CancelTurn(context.Context, string) error              { return nil }
func (h *guiMockHandle) SetModel(context.Context, string) error                { return nil }
func (h *guiMockHandle) SetAccessMode(context.Context, protocol.AccessMode) error {
	return nil
}
func (h *guiMockHandle) Close() error { return nil }

type guiMockSyncServer struct {
	initialEvents     bool
	restrictedCaps    bool
	emptyWorkspace    bool
	runningTurn       bool
	steerDisabled     bool
	replayGate        chan struct{}
	blockReplay       atomic.Bool
	serverSeq         atomic.Uint64
	dropNextTurnStart *atomic.Bool
	onTurnStart       func(clientMsgID string)

	streamMu    sync.Mutex
	activeSrv   *pipeJSONStream
	queuedCalls []protocol.QueueTurnParams
	steerCalls  []protocol.SteerTurnParams
}

func (m *guiMockSyncServer) PushEvent(ev protocol.EventEnvelope) {
	m.streamMu.Lock()
	srv := m.activeSrv
	m.streamMu.Unlock()
	if srv == nil {
		return
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, ev)
	if err != nil {
		return
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return
	}
	_ = srv.WriteFrame(context.Background(), raw)
}

func (m *guiMockSyncServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (m *guiMockSyncServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()
	cli := &pipeJSONStream{r: s2cR, w: c2sW}
	srv := &pipeJSONStream{r: c2sR, w: s2cW}
	go m.serve(srv)
	return cli, nil
}

func (m *guiMockSyncServer) serve(s *pipeJSONStream) {
	defer s.Close()
	for {
		raw, err := s.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = s.WriteFrame(context.Background(), resp)
		}
		switch req.Method {
		case protocol.MethodAuthHandshake:
			seq := m.serverSeq.Load()
			if seq == 0 {
				seq = 1
				m.serverSeq.Store(1)
			}
			sendOK(protocol.AuthHandshakeResponse{
				HostID:        "host-sync",
				HostName:      "syncbox",
				DaemonVersion: "0.1.0",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    seq,
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			if m.blockReplay.Load() && m.replayGate != nil {
				<-m.replayGate
			}
			sendOK(protocol.ReplayEventsResult{
				Events:     nil,
				CurrentSeq: m.serverSeq.Load(),
				HasMore:    false,
			})
		case protocol.MethodEventsSubscribe:
			m.streamMu.Lock()
			m.activeSrv = srvIfStream(s)
			m.streamMu.Unlock()
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			if m.emptyWorkspace {
				sendOK([]protocol.Project{})
				continue
			}
			sendOK([]protocol.Project{{ID: "proj-sync", HostID: "host-sync", Name: "syncproj", DefaultBranch: "main"}})
		case protocol.MethodSessionList:
			if m.emptyWorkspace {
				sendOK([]protocol.Session{})
				continue
			}
			caps := protocol.Capabilities{
				CanSteer:            !m.restrictedCaps && !m.steerDisabled,
				SupportsApprovals:   true,
				SupportsModelSwitch: !m.restrictedCaps,
				SupportsCancel:      !m.restrictedCaps,
			}
			st := protocol.SessionWaitingApproval
			if m.runningTurn {
				st = protocol.SessionRunning
			}
			sendOK([]protocol.Session{{
				ID:           "sess-sync",
				ProjectID:    "proj-sync",
				HostID:       "host-sync",
				Title:        "Sync Lockout Session",
				Harness:      protocol.HarnessCodex,
				AccessMode:   protocol.AccessAsk,
				Status:       st,
				Capabilities: caps,
			}})
		case protocol.MethodApprovalList:
			if m.emptyWorkspace || m.runningTurn {
				sendOK([]protocol.ApprovalRequest{})
				continue
			}
			sendOK([]protocol.ApprovalRequest{{
				ApprovalID: "appr-sync-1",
				SessionID:  "sess-sync",
				Kind:       protocol.ApprovalCommand,
				Command:    "rm -rf /tmp/stale",
				Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionApproveSession, protocol.DecisionDeny},
			}})
		case protocol.MethodTurnQueue:
			var p protocol.QueueTurnParams
			_ = json.Unmarshal(req.Params, &p)
			m.streamMu.Lock()
			m.queuedCalls = append(m.queuedCalls, p)
			pos := len(m.queuedCalls)
			m.streamMu.Unlock()
			qid := fmt.Sprintf("q-sync-%d", pos)
			sendOK(protocol.QueueTurnResult{
				QueueID:   qid,
				SessionID: p.SessionID,
				Position:  pos,
			})
			seq := m.serverSeq.Add(1)
			evQ, _ := protocol.NewEventEnvelope(seq, seq, p.SessionID, "", time.Now().UTC(), protocol.EventTurnQueued, protocol.TurnQueuedPayload{
				QueueID:   qid,
				SessionID: p.SessionID,
				Prompt:    p.Prompt,
				Action:    "queued",
				Position:  pos,
			})
			if evQ != nil {
				go m.PushEvent(*evQ)
			}
		case protocol.MethodTurnSteer:
			var p protocol.SteerTurnParams
			_ = json.Unmarshal(req.Params, &p)
			m.streamMu.Lock()
			m.steerCalls = append(m.steerCalls, p)
			m.streamMu.Unlock()
			sendOK(map[string]any{"ok": true})
		case protocol.MethodTurnStart:
			var p struct {
				ClientMsgID string `json:"client_msg_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			if m.onTurnStart != nil {
				m.onTurnStart(p.ClientMsgID)
			}
			if m.dropNextTurnStart != nil && m.dropNextTurnStart.Load() {
				// Simulate silent transport drop without sending response or closing stream cleanly
				_ = s.Close()
				return
			}
			sendOK(map[string]any{"turn_id": "turn-1"})
		default:
			sendOK(map[string]any{})
		}
	}
}

type pipeJSONStream struct {
	r   *io.PipeReader
	w   *io.PipeWriter
	mu  sync.Mutex
	dec *json.Decoder
}

func (p *pipeJSONStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (p *pipeJSONStream) ReadFrame(context.Context) ([]byte, error) {
	if p.dec == nil {
		p.dec = json.NewDecoder(p.r)
	}
	var raw json.RawMessage
	if err := p.dec.Decode(&raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (p *pipeJSONStream) WriteFrame(_ context.Context, frame []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, err := p.w.Write(append(append([]byte(nil), frame...), '\n'))
	return err
}

func srvIfStream(s *pipeJSONStream) *pipeJSONStream { return s }

func (p *pipeJSONStream) Close() error {
	_ = p.r.Close()
	return p.w.Close()
}

// -----------------------------------------------------------------------------
// Audit Regression Tests (P0 / P1 / P2 UI/UX Closure)
// -----------------------------------------------------------------------------

func TestPickerFocusPreservationTabsKeyboardUTF8AndAlwaysOffIME(t *testing.T) {
	homeDir := t.TempDir()
	themesDir := filepath.Join(homeDir, "themes")
	if err := os.MkdirAll(themesDir, 0o700); err != nil {
		t.Fatalf("mkdir themes: %v", err)
	}
	cfgPath := filepath.Join(homeDir, "config.toml")
	kmPath := filepath.Join(homeDir, "keymap.toml")

	// Valid config.toml & keymap.toml with always_off + uppercase category, plus 2 invalid theme files for 1/2 diagnostics.
	if err := os.WriteFile(cfgPath, []byte(`
language = "en-US"
ime_mode = "always_off"

[layout]
statusbar = "minimal"
`), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	if err := os.WriteFile(kmPath, []byte(`
preset = "qwerty-hjkl"
leader = "<Space>"

[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Leader>pf"
action = "picker.open"
args = { category = "Files" }
`), 0o600); err != nil {
		t.Fatalf("write keymap.toml: %v", err)
	}
	for _, name := range []string{"bad1.toml", "bad2.toml"} {
		if err := os.WriteFile(filepath.Join(themesDir, name), []byte("name = \""+name+"\"\naccent = \"not-a-hex\"\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. P2-2: Multi-error diagnostic paging (1/2 -> 2/2) + basename truncation.
	if !tt.HasText("1/2") || !tt.HasText("bad1.toml") {
		t.Fatalf("expected multi-diagnostic counter 1/2 for bad1.toml; texts=%v", tt.Texts())
	}
	if err := tt.Click(">"); err != nil {
		t.Fatalf("click next diagnostic: %v", err)
	}
	if !tt.HasText("2/2") || !tt.HasText("bad2.toml") {
		t.Fatalf("expected second diagnostic bad2.toml at 2/2; texts=%v", tt.Texts())
	}

	// 2. P2-5: ime_mode = "always_off" keeps SessionIME disabled on newly opened threads.
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().InputMethodEnabled() {
		t.Fatalf("expected INSERT with IME disabled under always_off, mode=%s ime=%v",
			app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}
	tt.Key(0, ui.KeyEscape)

	// 3. P0-10: Uppercase args.category = "Files" normalizes cleanly via <Leader>pf.
	tt.Type(" pf")
	if app.Vim().Mode() != vim.ModePicker {
		t.Fatalf("expected ModePicker after <Leader>pf, got %s", app.Vim().Mode())
	}
	if !tt.HasText("internal/transport/ssh.go") {
		t.Fatalf("expected Files category populated from uppercase args.category=\"Files\"; texts=%v", tt.Texts())
	}

	// Verify A11y RoleTabList / RoleList / RoleListItem(Selected=true).
	if _, ok := tt.AccessByRole(ui.RoleTabList, ""); !ok {
		// Find any RoleTab / RoleList in tree.
		var hasTab, hasListBox, hasCheckedOpt bool
		for _, acc := range tt.AccessAll() {
			switch acc.Role {
			case ui.RoleTab:
				hasTab = true
			case ui.RoleList:
				hasListBox = true
			case ui.RoleListItem:
				if acc.Selected {
					hasCheckedOpt = true
				}
			}
		}
		if !hasTab || !hasListBox || !hasCheckedOpt {
			t.Fatalf("picker A11y missing RoleTab/RoleList/Selected option: tab=%v list=%v selected=%v",
				hasTab, hasListBox, hasCheckedOpt)
		}
	}

	// P0-1: Pressing Enter on a File must land in NORMAL/CtxDiff (NOT overwritten to CtxChat).
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("expected Picker File selection to land in NORMAL/CtxDiff, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 4. P2-4 & P0-1: Open Picker via Cmd+P, cycle tabs via Tab / Shift+Tab, navigate via Ctrl+N/P, execute mode.insert.
	tt.Key(ui.Cmd, ui.KeyP)
	if app.Vim().Mode() != vim.ModePicker {
		t.Fatalf("expected ModePicker on Cmd+P, got %s", app.Vim().Mode())
	}
	tt.Key(0, ui.KeyTab) // All -> Threads
	if !tt.HasText("SSH keepalive & Ed25519 pinning") {
		t.Fatalf("expected Threads tab after Tab; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyTab) // Threads -> Files
	tt.Key(0, ui.KeyTab) // Files -> Actions
	if !tt.HasText("app.cycle_theme") {
		t.Fatalf("expected Actions tab after Tab cycling; texts=%v", tt.Texts())
	}
	tt.Type("mode.insert")
	if !tt.HasText("mode.insert") {
		t.Fatalf("expected filtered mode.insert row in Actions; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected Picker executing mode.insert to preserve ModeInsert/CtxComposer, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	tt.Key(0, ui.KeyEscape)

	// 5. P0-1: Selecting Hosts item from Picker opens Settings -> Hosts & Pairing and keeps ModeOverlay/CtxOverlay.
	tt.Key(ui.Cmd, ui.KeyP)
	tt.Key(ui.Ctrl, ui.KeyN)
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Type("Hosts")
	if err := tt.Click("Hosts"); err != nil {
		t.Fatalf("click Hosts tab: %v", err)
	}
	tt.Type("") // flush
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyP)
	if err := tt.Click("Hosts"); err != nil {
		t.Fatalf("click Hosts tab: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Hosts & Pairing") || !app.IsSettingsOpen() || app.Vim().Mode() != vim.ModeOverlay || app.Vim().Context() != vim.CtxOverlay {
		t.Fatalf("expected Hosts item to open Settings Hosts & Pairing & ModeOverlay/CtxOverlay, got open=%v mode=%s ctx=%s",
			app.IsSettingsOpen(), app.Vim().Mode(), app.Vim().Context())
	}
	tt.Key(0, ui.KeyEscape)

	// 6. P0-10: Rune-safe Chinese truncation in Picker preview (no U+FFFD replacement runes).
	tt.Type("i")
	tt.Type(strings.Repeat("中文多字节截断测试", 40))
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	tt.Key(ui.Cmd, ui.KeyP)
	if err := tt.Click("Threads"); err != nil {
		t.Fatalf("click Threads tab: %v", err)
	}
	for _, txt := range tt.Texts() {
		if !utf8.ValidString(txt) || strings.ContainsRune(txt, '\ufffd') {
			t.Fatalf("invalid UTF-8 or replacement rune in Picker Chinese preview: %q", txt)
		}
	}
}

func TestWhichKeyReadingPastChordTimeoutOverlayMutexAndCommandErrors(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. P0-2: Waiting > 900ms while reading which-key must NOT drop <Space> or approve bare 'y'.
	tt.Type(" ")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("which-key · <Space>") {
		t.Fatalf("expected which-key overlay after 300ms; texts=%v", tt.Texts())
	}
	tt.Advance(1200 * time.Millisecond) // past 900ms chordTimeout
	tt.Frame()
	if !tt.HasText("which-key · <Space>") || app.Vim().PendingSeq() != "<Space>" {
		t.Fatalf("expected which-key to remain active while reading past 900ms, pending=%q", app.Vim().PendingSeq())
	}
	tt.Type("y") // non-matching key must NOT fall through to approval.approve_once
	if !tt.HasText("Approve [y]") {
		t.Fatal("non-matching key after displayed which-key must never trigger bare NORMAL approval 'y'")
	}

	// 2. P0-5: Flash active -> opening Settings clears Flash cleanly.
	tt.Type("s")
	tt.Type("zzz999")
	if !tt.HasText("0 matches") {
		t.Fatalf("expected Flash 0 matches feedback; texts=%v", tt.Texts())
	}
	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click Settings during Flash: %v", err)
	}
	if tt.HasText("⚡ Flash") || !app.IsSettingsOpen() {
		t.Fatalf("expected Settings to dismiss Flash cleanly; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// 3. P2-6 & P1-8: :theme <unknown> shows RoleAlert error and stays open; :locale zh-CN switches texts.
	tt.Type(":")
	tt.Type("theme NoSuchThemeName")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("Unknown theme: NoSuchThemeName") {
		t.Fatalf("expected Unknown theme error in command bar; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type(":")
	tt.Type("locale zh-CN")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("设置") && !tt.HasText("会话") {
		t.Fatalf("expected zh-CN localization after :locale zh-CN; texts=%v", tt.Texts())
	}

	// 4. P0-5 & P1-6: Security modal uses RoleAlertDialog and Disconnect & Close restores NORMAL/CtxTimeline.
	tt.Key(ui.Cmd, ui.KeyP)
	app.TriggerSecurityMismatch("host-devbox", protocol.NewRPCError(
		protocol.CodeFingerprintInvalid,
		protocol.ErrCertFingerprintMismatch,
		"mismatch",
		map[string]any{"host": "devbox.tailnet", "expected": "sha256:aa", "actual": "sha256:bb"},
	))
	tt.Frame()
	if tt.HasText("⌘") && tt.HasText("All") {
		t.Fatalf("expected security alert to dismiss active Picker overlay")
	}
	var hasAlertDialog bool
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleAlertDialog {
			hasAlertDialog = true
			break
		}
	}
	if !hasAlertDialog {
		t.Fatalf("expected ui.RoleAlertDialog on security blocking modal")
	}
	if err := tt.Click("断开并关闭"); err != nil {
		t.Fatalf("click Disconnect & Close (zh-CN): %v", err)
	}
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected NORMAL/CtxTimeline after Disconnect & Close, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}
}

func TestRemotePairingCopyBundleShortCodeAndOfflinePoolGuards(t *testing.T) {
	// Part A: Headless preview (pool == nil) pairing UX (P0-4, P2-6).
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	tt := ui.NewTester(app.View, 1380, 860)

	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("open Settings: %v", err)
	}
	if err := tt.Click("Hosts & Pairing"); err != nil {
		t.Fatalf("open Hosts & Pairing page: %v", err)
	}
	if err := tt.Click("Generate Pairing Code"); err != nil {
		t.Fatalf("click Generate Pairing Code: %v", err)
	}
	if !tt.HasText("Offline Preview") || !tt.HasText("Copy Bundle JSON") {
		t.Fatalf("expected Offline Preview badge & Copy Bundle JSON button; texts=%v", tt.Texts())
	}
	if err := tt.Click("Copy Bundle JSON"); err != nil {
		t.Fatalf("click Copy Bundle JSON: %v", err)
	}
	if !tt.HasText("✓ Copied") {
		t.Fatalf("expected ✓ Copied feedback after copying bundle JSON; texts=%v", tt.Texts())
	}

	// Short code pasted into JSON import input produces friendly guidance error.
	if err := tt.Click("Paste PairingBundle JSON to add/re-pin remote host…"); err != nil {
		t.Fatalf("focus bundle input: %v", err)
	}
	tt.Type("SKN-4821-1037")
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("SKN-...") || tt.HasText("invalid character") {
		t.Fatalf("expected friendly short-code guidance error, not raw JSON error; texts=%v", tt.Texts())
	}
	app.Close()

	// Part B: Pool attached (disconnected) -> NO smoke fake replies, NO fake pairing QR, immediate failed optimistic + Dismiss.
	mockSrv := &guiMockSyncServer{initialEvents: true}
	pool := client.NewPool(client.PoolOptions{LocalDialer: mockSrv, DisableAutoReconnect: true})
	defer pool.Close()

	ctx := context.Background()
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-sync",
		Name:          "syncbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://syncbox",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-sync"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-sync")
	_, _ = pool.ListSessions(ctx, "host-sync", "proj-sync", false)
	_, _ = pool.ListApprovals(ctx, "host-sync", "sess-sync")
	_ = pool.DisconnectHost("host-sync")

	appLive := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer appLive.Close()
	ttLive := ui.NewTester(appLive.View, 1380, 860)

	// Disconnected approval -> localized toast error (must NOT fake approval resolution).
	if err := ttLive.Click("Approve [y]"); err != nil {
		t.Fatalf("click Approve [y]: %v", err)
	}
	if !ttLive.HasText("Host is not connected") {
		t.Fatalf("expected disconnected toast error on offline Approve [y]; texts=%v", ttLive.Texts())
	}

	// Disconnected submit -> immediate failed optimistic bubble + Dismiss (NOT canned smoke reply).
	ttLive.Type("i")
	ttLive.Type("Offline live prompt check")
	ttLive.Key(0, ui.KeyEnter)
	waitForCondition(t, ttLive, 3*time.Second, func() bool {
		return ttLive.HasText("! Not delivered · Click to Retry") && ttLive.HasText("Dismiss")
	}, "immediate failed optimistic bubble + Dismiss")
	if tl := pool.Snapshot().Timelines["sess-sync"]; tl == nil || len(tl.Optimistic) != 1 {
		t.Fatalf("expected exactly 1 optimistic message on single <Enter>, got tl=%+v", tl)
	}
	if ttLive.HasText("Direct3D 11") {
		t.Fatal("disconnected live pool session must NEVER fall through to canned smoke reply")
	}
	if err := ttLive.Click("Dismiss"); err != nil {
		t.Fatalf("click Dismiss optimistic: %v", err)
	}
	ttLive.Frame()
	if ttLive.HasText("Offline live prompt check") {
		t.Fatalf("expected dismissed optimistic message removed; texts=%v", ttLive.Texts())
	}

	// Disconnected pairing code request -> refuses fake devbox demo bundle.
	if err := ttLive.Click("Settings"); err != nil {
		t.Fatalf("click Settings: %v", err)
	}
	if err := ttLive.Click("Hosts & Pairing"); err != nil {
		t.Fatalf("click Hosts & Pairing: %v", err)
	}
	if err := ttLive.Click("Generate Pairing Code"); err != nil {
		t.Fatalf("click Generate Pairing Code: %v", err)
	}
	if !ttLive.HasText("Host is not connected") || ttLive.HasText("SKN-") {
		t.Fatalf("expected disconnected pairing error and zero fake demo bundle; texts=%v", ttLive.Texts())
	}
}

func TestEmptyLiveWorkspaceHooksToolCallsSessionErrorSteerLockAndMinWidth(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// 1. P1-1: PhaseLive with 0 projects clears smoke data and shows Empty Workspace Open Project CTA.
	emptySrv := &guiMockSyncServer{emptyWorkspace: true}
	emptyPool := client.NewPool(client.PoolOptions{LocalDialer: emptySrv, DisableAutoReconnect: true})
	if err := emptyPool.AddHost(protocol.HostInfo{
		ID:            "host-empty",
		Name:          "cleanbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://cleanbox",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := emptyPool.ConnectHost(ctx, "host-empty"); err != nil {
		t.Fatalf("ConnectHost empty: %v", err)
	}
	appEmpty := gui.New(gui.Options{Headless: true, InitialLocale: "en-US", Pool: emptyPool})
	ttEmpty := ui.NewTester(appEmpty.View, 1380, 860)
	if ttEmpty.HasText("api-srv") || !ttEmpty.HasText("Open Project") {
		t.Fatalf("expected empty live workspace CTA without smoke projects; texts=%v", ttEmpty.Texts())
	}
	appEmpty.Close()
	_ = emptyPool.Close()

	// 2. Running session with ToolCall + SessionError + ApprovalRequested Hook (INSERT -> NORMAL) + Steer Lock.
	homeDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(homeDir, "hooks.toml"), []byte(`
[[hook]]
event = "ApprovalRequested"
[hook.filter]
context = "composer"
mode = "INSERT"
[[hook.pipeline]]
action = "mode.normal"
`), 0o600)

	srv := &guiMockSyncServer{
		initialEvents: true,
		runningTurn:   true,
		steerDisabled: true,
	}
	pool := client.NewPool(client.PoolOptions{LocalDialer: srv, DisableAutoReconnect: true})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-sync",
		Name:          "syncbox",
		Mode:          protocol.TransportLocal,
		Address:       "mock://syncbox",
		ZeroTelemetry: true,
	}, "tok"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-sync"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	_, _ = pool.ListProjects(ctx, "host-sync")
	_, _ = pool.ListSessions(ctx, "host-sync", "proj-sync", false)

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 920, 580) // Also verify P0-7 minimum 920x580 frame!
	if !tt.HasText("Stop") || tt.HasText("Open in nvim") {
		t.Fatalf("expected Stop without Open in nvim at 920x580; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Steer"); ok {
		t.Fatalf("expected no disabled Steer button when CanSteer=false; texts=%v", tt.Texts())
	}

	// Entering INSERT & pressing <Ctrl+Enter> while CanSteer=false directly queues to auto-steer after turn & stays in INSERT!
	tt.Type("i")
	tt.Type("Auto-steer draft")
	if accQ, ok := tt.AccessByRole(ui.RoleButton, "Queue"); !ok || accQ.Disabled || !strings.Contains(accQ.Description, "automatically steers after this turn") {
		t.Fatalf("expected enabled Queue pill with auto-steer tooltip on running !CanSteer with draft, ok=%v acc=%+v", ok, accQ)
	}
	tt.Key(ui.Ctrl, ui.KeyEnter)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Queued (1)") && tt.HasText("Auto-steers after this turn") && tt.HasText("Auto-steer draft")
	}, "Ctrl+Enter while CanSteer=false queues into auto-steer tray")
	if tt.HasText("does not support mid-turn steering") {
		t.Fatalf("unexpected unsupported-steer toast on Ctrl+Enter; texts=%v", tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Steer now"); ok {
		t.Fatalf("expected no Steer now button on !CanSteer queue tray")
	}
	accComposer, ok := tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok || accComposer.Value != "" {
		t.Fatalf("expected cleared composer draft after direct queue send, ok=%v acc=%+v", ok, accComposer)
	}
	srv.streamMu.Lock()
	if len(srv.queuedCalls) != 1 || len(srv.steerCalls) != 0 {
		t.Fatalf("expected 1 turn.queue and 0 turn.steer calls, got queued=%d steer=%d", len(srv.queuedCalls), len(srv.steerCalls))
	}
	srv.streamMu.Unlock()
	if app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected Vim to stay in INSERT after queueing follow-up, got %s", app.Vim().Mode())
	}

	// Push live ToolCall while in INSERT and verify it renders live before error settlement.
	seqTool := srv.serverSeq.Add(1)
	evTool, _ := protocol.NewEventEnvelope(seqTool, seqTool, "sess-sync", "turn-1", time.Now(), protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-1",
		Name:       "run_tests",
		Kind:       "execute",
		Status:     "running",
		Locations:  []protocol.FileLocation{{Path: "internal/vim/registry.go", StartLine: 42}},
	})
	srv.PushEvent(*evTool)

	waitForCondition(t, tt, 4*time.Second, func() bool {
		return tt.HasText("Ran 1 command") && tt.HasText("· run_tests") && tt.HasText("1 running")
	}, "live ToolCall projection")

	// Push SessionError (ErrAntigravityPrintBlocked) and ApprovalRequested while in INSERT!
	// SessionError settles open tools cleanly to failed so they never stay stuck spinning.
	seqErr := srv.serverSeq.Add(1)
	evErr, _ := protocol.NewEventEnvelope(seqErr, seqErr, "sess-sync", "turn-1", time.Now(), protocol.EventSessionError, protocol.SessionErrorPayload{
		Error: *protocol.NewRPCError(protocol.CodePolicyViolation, protocol.ErrAntigravityPrintBlocked, "blocked", nil),
	})
	srv.PushEvent(*evErr)

	seqAppr := srv.serverSeq.Add(1)
	evAppr, _ := protocol.NewEventEnvelope(seqAppr, seqAppr, "sess-sync", "turn-1", time.Now(), protocol.EventApprovalRequested, protocol.ApprovalRequest{
		ApprovalID: "appr-hook-1",
		SessionID:  "sess-sync",
		Kind:       protocol.ApprovalCommand,
		Command:    "go test ./...",
		Options:    []protocol.ApprovalDecision{protocol.DecisionApproveOnce, protocol.DecisionDeny},
	})
	srv.PushEvent(*evAppr)

	waitForCondition(t, tt, 4*time.Second, func() bool {
		return tt.HasText("Ran 1 command") &&
			tt.HasText("1 failed") &&
			tt.HasText("Policy guard: calling agy with -p/--print is strictly forbidden.") &&
			tt.HasText("Approve [y]")
	}, "ToolCall settlement + SessionError + ApprovalRequested projection")

	// Expanding the settled activity summary still exposes the failed tool call and file location.
	if err := tt.Click("Ran 1 command"); err != nil {
		t.Fatalf("expand settled activity summary: %v", err)
	}
	waitForCondition(t, tt, 2*time.Second, func() bool {
		return tt.HasText("run_tests") && tt.HasText("registry.go:L42")
	}, "expanded failed ToolCall details")

	// Verify hooks.toml ApprovalRequested fired on UI sync and exited INSERT -> NORMAL!
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected hooks.toml ApprovalRequested to exit INSERT into NORMAL, got %s", app.Vim().Mode())
	}
}
