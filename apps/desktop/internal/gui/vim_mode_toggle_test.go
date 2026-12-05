package gui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
)

func TestVimModeToggleSettingsPersistenceAndStandardEditingUX(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	initialTOML := `# User comment preserved
language = "en-US"
theme = "T3 Dark"
`
	if err := os.WriteFile(cfgPath, []byte(initialTOML), 0o600); err != nil {
		t.Fatalf("write initial config.toml: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	// 1. Backward-compatible default: Vim mode starts enabled when omitted in config.toml.
	if !app.VimEnabled() {
		t.Fatal("expected Vim mode enabled by default")
	}

	tt := ui.NewTester(app.View, 1280, 760)
	if !tt.HasText("NORMAL") {
		t.Fatalf("expected NORMAL status pill when Vim mode is ON; texts=%v", tt.Texts())
	}

	// 2. Open Settings -> Shortcuts & Input, verify Vim Mode toggle is visible and switch it OFF.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("expected Settings open via Cmd+,")
	}
	// Also verify Vim Mode is immediately discoverable on General page!
	if !tt.HasText("Vim Mode") {
		t.Fatalf("expected Vim Mode row on General Settings page; texts=%v", tt.Texts())
	}

	if err := tt.Click("Shortcuts & Input"); err != nil {
		t.Fatalf("click Shortcuts & Input nav: %v", err)
	}
	if !tt.HasText("Keymap Preset") || !tt.HasText("IME Memory Policy") {
		t.Fatalf("expected Vim-specific rows visible while Vim mode is ON; texts=%v", tt.Texts())
	}

	// Toggle Vim Mode OFF via the actual ui.Switch control labeled "Vim Mode".
	vimSwitch := requireAccess(t, tt, ui.RoleSwitch, "Vim Mode")
	tt.ClickAt(vimSwitch.Bounds.X+vimSwitch.Bounds.W/2, vimSwitch.Bounds.Y+vimSwitch.Bounds.H/2)
	if app.VimEnabled() {
		t.Fatal("expected Vim mode turned OFF after clicking switch")
	}

	// Shortcuts page hides Vim-only rows and renders clean Standard Mode Shortcuts summary.
	if tt.HasText("Keymap Preset") || tt.HasText("IME Memory Policy") {
		t.Fatalf("expected Vim-only settings hidden when Vim mode is OFF; texts=%v", tt.Texts())
	}
	if !tt.HasText("Standard Mode Shortcuts") {
		t.Fatalf("expected Standard Mode Shortcuts summary when Vim mode is OFF; texts=%v", tt.Texts())
	}

	// Verify non-clobber writeback persisted `vim_mode = false` while keeping comments intact.
	savedRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	savedStr := string(savedRaw)
	if !strings.Contains(savedStr, "# User comment preserved") {
		t.Fatalf("expected comment preserved in config.toml, got:\n%s", savedStr)
	}
	if !strings.Contains(savedStr, "vim_mode = false") {
		t.Fatalf("expected vim_mode = false persisted in config.toml, got:\n%s", savedStr)
	}

	// Cross-page Settings Search finds "Vim Mode" by keyword "vim".
	if err := tt.Click("Filter settings…"); err != nil {
		t.Fatalf("focus settings search: %v", err)
	}
	tt.Type("vim")
	if !tt.HasText("Search Results") || !tt.HasText("Vim Mode") {
		t.Fatalf("expected Settings search for 'vim' to surface Vim Mode; texts=%v", tt.Texts())
	}
	if err := tt.Click("Clear"); err != nil {
		t.Fatalf("clear settings search: %v", err)
	}

	// Blur search box by clicking Shortcuts & Input nav; pressing ':' must NOT open Vim command bar when Vim mode is OFF.
	if err := tt.Click("Shortcuts & Input"); err != nil {
		t.Fatalf("focus Shortcuts nav: %v", err)
	}
	tt.Type(":")
	if app.Vim().Mode() == vim.ModeCommand {
		t.Fatalf("':' in Settings must not open Vim command bar when Vim mode is OFF; texts=%v", tt.Texts())
	}

	// 3. Close Settings with Esc -> lands straight in Composer ready for ordinary typing!
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("expected Esc to close Settings in Standard mode")
	}

	// Status bar must NOT show Vim NORMAL/INSERT/VISUAL pills or ctx: labels.
	for _, vimJargon := range []string{"NORMAL", "INSERT", "VISUAL", "ctx: Timeline", "ctx: Composer", "hjkl navigate"} {
		if tt.HasText(vimJargon) {
			t.Fatalf("Standard mode UI must not show Vim jargon %q; texts=%v", vimJargon, tt.Texts())
		}
	}

	// 4. Direct ordinary typing in Composer: letters like i/j/k/s/:/d/w insert literally,
	//    Esc does NOT enter Vim NORMAL mode, Shift+Enter inserts newline, Enter sends & keeps focus!
	tt.Type("hello jk :s /test")
	tt.Key(0, ui.KeyEscape) // Must NOT switch to Vim NORMAL mode!
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("second line")

	if got := app.ComposerDraft(); got != "hello jk :s /test\nsecond line" {
		t.Fatalf("expected ordinary direct typing + Esc no-op + Shift+Enter newline, got draft=%q", got)
	}
	if tt.HasText("NORMAL") || tt.HasText("i insert") {
		t.Fatalf("Esc in Standard composer must not show Vim modal bar; texts=%v", tt.Texts())
	}

	// Press Enter to submit -> clears draft and keeps focus in Composer for immediate follow-up typing!
	tt.Key(0, ui.KeyEnter)
	if app.ComposerDraft() != "" {
		t.Fatalf("expected Enter to submit and clear draft, got %q", app.ComposerDraft())
	}
	if !tt.HasText("hello jk :s /test") {
		t.Fatalf("expected submitted user message rendered in timeline; texts=%v", tt.Texts())
	}

	// Type immediately after submit without clicking or pressing 'i' -> goes straight into Composer!
	tt.Type("next message directly")
	if got := app.ComposerDraft(); got != "next message directly" {
		t.Fatalf("expected focus to stay in Composer after submit in Standard mode, got draft=%q", got)
	}

	// 5. Global standard shortcuts still work (Ctrl/Cmd+P Picker, Ctrl/Cmd+B Sidebar, Ctrl/Cmd+\ Right Panel).
	tt.Key(ui.Cmd, ui.KeyP)
	if !tt.HasText("Quick Picker") {
		t.Fatalf("expected Cmd/Ctrl+P Quick Picker to work in Standard mode; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("Quick Picker") {
		t.Fatal("expected Esc to close Quick Picker")
	}

	// Verify draft was preserved across Picker open/close and switching Vim mode ON -> OFF!
	if got := app.ComposerDraft(); got != "next message directly" {
		t.Fatalf("expected draft preserved after Picker close, got %q", got)
	}

	// 6. Click timeline so composer isn't focused: single letters j/k/s/:/tt/<Space> must NOT trigger Vim actions!
	if err := tt.Click("Toggle review panel"); err != nil {
		t.Fatalf("toggle right panel via button: %v", err)
	}
	if err := tt.Click("hello jk :s /test\nsecond line"); err != nil {
		t.Fatalf("click timeline message: %v", err)
	}
	tt.Type("s:tt ")
	if app.Vim().Mode() == vim.ModeCommand || tt.HasText("Flash jump") || !tt.HasText("Attention") {
		t.Fatalf("Standard mode must ignore Vim single-letter chords (s, :, tt, Space); mode=%s texts=%v", app.Vim().Mode(), tt.Texts())
	}

	// 7. Terminal PTY in Standard mode passes bare Esc straight through without Vim <Esc><Esc> swallowing.
	var ptyBytes []byte
	app.SetPTYRawSinkForTest(func(b []byte) {
		ptyBytes = append(ptyBytes, b...)
	})
	if err := tt.Click("Toggle terminal drawer"); err != nil {
		t.Fatalf("open terminal drawer: %v", err)
	}
	if !tt.HasText("Click outside or toggle terminal button to leave") {
		t.Fatalf("expected Standard mode terminal hint without <Esc><Esc> NORMAL jargon; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if len(ptyBytes) == 0 || ptyBytes[0] != 0x1b {
		t.Fatalf("expected bare Esc passed straight through to PTY in Standard mode, got %x", ptyBytes)
	}
	if err := tt.Click("Close terminal drawer"); err != nil {
		t.Fatalf("close terminal drawer: %v", err)
	}

	// 8. Re-enable Vim mode via ActionRegistry (mode.toggle_vim) -> preserves unsent draft and restores Vim!
	if err := app.Vim().Registry().Execute(vim.ActionToggleVimMode, nil); err != nil {
		t.Fatalf("execute ActionToggleVimMode: %v", err)
	}
	tt.Frame()
	if !app.VimEnabled() {
		t.Fatal("expected ActionToggleVimMode to re-enable Vim mode")
	}
	if got := app.ComposerDraft(); got != "next message directly" {
		t.Fatalf("re-enabling Vim mode must preserve unsent composer draft, got %q", got)
	}
	if !tt.HasText("NORMAL") && !tt.HasText("INSERT") {
		t.Fatalf("expected Vim status pill restored when Vim mode re-enabled; texts=%v", tt.Texts())
	}

	// 9. Verify :vim off command cleanly turns Vim mode back OFF and restores standard typing.
	tt.Key(0, ui.KeyEscape)
	tt.Type(":")
	tt.Type("vim off")
	tt.Key(0, ui.KeyEnter)
	if app.VimEnabled() {
		t.Fatal("expected :vim off command to disable Vim mode")
	}
	if app.Vim().Mode() == vim.ModeCommand {
		t.Fatal("expected :vim off to close command bar cleanly")
	}

	// 10. Create a new empty thread in Standard mode -> empty hint must omit Vim "press i".
	if err := tt.Click("New thread"); err != nil {
		t.Fatalf("click New thread: %v", err)
	}
	if !tt.HasText("Start a thread or type below to send a prompt.") {
		t.Fatalf("expected standard empty timeline hint without 'press i'; texts=%v", tt.Texts())
	}
	if tt.HasText("press i") {
		t.Fatalf("Standard mode empty hint must not mention 'press i'; texts=%v", tt.Texts())
	}
}

func TestVimModeOffHidesApprovalKeyHintsEmptyHintsAndSupportsZhCN(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte("language = \"zh-CN\"\nvim_mode = false\n"), 0o600); err != nil {
		t.Fatalf("write zh-CN vim_mode=false config: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager failed: err=%v diags=%+v", err, diags)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
	})
	defer app.Close()

	if app.VimEnabled() {
		t.Fatal("expected vim_mode = false loaded from config.toml on startup")
	}

	// Built-in smoke thread starts with a pending approval; verify banner omits [y]/[a]/[d] when Vim mode is OFF.
	tt := ui.NewTester(app.View, 920, 580)
	if !tt.HasText("允许一次") || !tt.HasText("本会话总是允许") || !tt.HasText("拒绝") {
		t.Fatalf("expected clean zh-CN approval labels without [y]/[a]/[d]; texts=%v", tt.Texts())
	}
	for _, forbid := range []string{"[y]", "[a]", "[d]", "NORMAL", "INSERT", "<Space>ay"} {
		if tt.HasText(forbid) {
			t.Fatalf("Standard mode approval/status bar must not show %q; texts=%v", forbid, tt.Texts())
		}
	}

	// Verify direct CJK typing works immediately on startup when vim_mode = false (no need to press 'i'!).
	tt.Type("直接输入测试")
	if got := app.ComposerDraft(); got != "直接输入测试" {
		t.Fatalf("expected immediate direct CJK typing on startup when vim_mode = false, got draft=%q", got)
	}

	// Verify zh-CN Settings displays Vim 模式 toggle and 普通模式快捷键 cleanly at 920x580.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() || !tt.HasText("Vim 模式") {
		t.Fatalf("expected zh-CN Vim 模式 toggle in Settings at 920x580; texts=%v", tt.Texts())
	}
	if err := tt.Click("快捷键与输入"); err != nil {
		t.Fatalf("click zh-CN Shortcuts nav: %v", err)
	}
	if !tt.HasText("普通模式快捷键") {
		t.Fatalf("expected zh-CN 普通模式快捷键 summary when Vim mode is OFF; texts=%v", tt.Texts())
	}
}

func TestStandardModeAutocompleteAndZeronPopoverFocusReturn(t *testing.T) {
	srv, app, tt, cleanup := setupACTestApp(t, "en-US")
	defer cleanup()

	// Disable Vim mode -> switches immediately into Standard direct-typing UX.
	if err := app.Vim().Registry().Execute(vim.ActionToggleVimMode, nil); err != nil {
		t.Fatalf("disable Vim mode: %v", err)
	}
	tt.Frame()
	if app.VimEnabled() {
		t.Fatal("expected VimEnabled() == false")
	}

	// 1. Zeron Popovers (Access, Place/Where, Model) must return focus directly to Composer when closed or selected!
	if err := tt.Click("Supervised"); err != nil {
		t.Fatalf("open Access popover in Standard mode: %v", err)
	}
	if !app.IsAccessPopoverOpen() {
		t.Fatal("expected Access popover open")
	}
	if err := tt.Click("Auto-accept edits"); err != nil {
		t.Fatalf("select Auto-accept edits in Standard mode: %v", err)
	}
	if app.IsAccessPopoverOpen() {
		t.Fatal("expected Access popover closed after selection")
	}
	// Type directly without clicking Composer -> must enter Composer draft!
	tt.Type("Check ")
	if got := app.ComposerDraft(); got != "Check " {
		t.Fatalf("expected focus returned to Composer after Access selection in Standard mode, got draft=%q", got)
	}

	// Open Where popover and dismiss via <Esc> -> must return focus to Composer!
	if err := tt.Click("acbox › skein › main"); err != nil {
		t.Fatalf("open Where popover in Standard mode: %v", err)
	}
	if !app.IsWherePopoverOpen() {
		t.Fatal("expected Where popover open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsWherePopoverOpen() {
		t.Fatal("expected <Esc> to close Where popover in Standard mode")
	}

	// Open Model picker and dismiss via <Esc> -> must also return focus to Composer!
	clickByRole(t, tt, ui.RoleButton, "Antigravity · Gemini 3 Pro")
	if !app.IsModelPickerOpen() {
		t.Fatal("expected Model picker open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsModelPickerOpen() {
		t.Fatal("expected <Esc> to close Model picker in Standard mode")
	}

	// 2. '@' file autocomplete in Standard mode: ↑/↓/Ctrl+N/Ctrl+P/Tab work without triggering Picker/NewThread!
	tt.Type("@trans")
	waitForACItems(t, tt, app, "file", 2)

	tt.Key(0, ui.KeyDown)    // selects ssh.go (index 1)
	tt.Key(ui.Ctrl, ui.KeyP) // back to tls.go (index 0); must NOT open Quick Picker
	if _, ok := tt.Find("picker-panel"); ok {
		t.Fatal("Ctrl+P while autocomplete is open in Standard mode must not open Quick Picker")
	}
	tt.Key(ui.Ctrl, ui.KeyN) // selects ssh.go (index 1); must NOT create a new thread
	tt.Key(0, ui.KeyUp)      // back to tls.go (index 0)
	tt.Key(0, ui.KeyTab)     // accepts internal/transport/tls.go
	tt.Frame()

	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete closed after Tab acceptance in Standard mode")
	}
	if got := app.ComposerDraft(); got != "Check @internal/transport/tls.go " {
		t.Fatalf("expected draft %q, got %q", "Check @internal/transport/tls.go ", got)
	}

	// 3. '/' slash command autocomplete in Standard mode:
	//    - Enter accepts completion WITHOUT premature send!
	//    - <Esc> dismisses popup FIRST while preserving draft text and Composer focus!
	tt.Type("/pl")
	waitForACItems(t, tt, app, "command", 1)

	// Press <Esc> -> closes popup, preserves draft "Check @internal/transport/tls.go /pl", stays in Composer!
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected <Esc> to dismiss autocomplete popup in Standard mode")
	}
	if got := app.ComposerDraft(); got != "Check @internal/transport/tls.go /pl" {
		t.Fatalf("expected <Esc> to preserve draft text in Standard mode, got %q", got)
	}

	// Type 'a' -> "/pla" reopens autocomplete; press Enter -> completes "/plan " WITHOUT submitting turn!
	tt.Type("a")
	waitForACItems(t, tt, app, "command", 1)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected Enter to close autocomplete after accepting /plan")
	}
	if got := app.ComposerDraft(); got != "Check @internal/transport/tls.go /plan " {
		t.Fatalf("expected Enter to accept /plan completion into draft, got %q", got)
	}
	srv.mu.Lock()
	prematureTurns := len(srv.turnCalls)
	srv.mu.Unlock()
	if prematureTurns != 0 {
		t.Fatalf("Enter while autocomplete is open in Standard mode must NOT submit turn prematurely (got %d calls)", prematureTurns)
	}

	// Now press Enter again with autocomplete closed -> submits prompt with @file ContextAttachment!
	tt.Key(0, ui.KeyEnter)
	waitForCondition(t, tt, 2*time.Second, func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return len(srv.turnCalls) == 1
	}, "second Enter submits prompt in Standard mode")

	srv.mu.Lock()
	sentTurn := srv.turnCalls[0]
	srv.mu.Unlock()
	if len(sentTurn.Attachments) != 1 || sentTurn.Attachments[0].Path != "internal/transport/tls.go" {
		t.Fatalf("expected @file attachment on Standard mode submit, got %+v", sentTurn.Attachments)
	}
}
