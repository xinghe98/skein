package gui_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestVimModeToggleSettingsPersistenceAndStandardEditingUX(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	initialTOML := `# User comment preserved
language = "en-US"
theme = "Skein Dark"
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
	tt.ClickAt(ui.Point{X: vimSwitch.Bounds.X + vimSwitch.Bounds.W/2, Y: vimSwitch.Bounds.Y + vimSwitch.Bounds.H/2})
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
	if app.Vim().Mode() == vim.ModeCommand || tt.HasText("Flash jump") || !tt.HasText("skein") {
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

	// 10. Create a new empty thread in Standard mode via global project selector -> empty hint must omit Vim "press i".
	if err := tt.Click("New thread"); err != nil {
		t.Fatalf("click New thread: %v", err)
	}
	if !app.IsNewThreadProjectPickerOpen() {
		t.Fatal("expected global New thread click to open project selector popover")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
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

func TestStandardModeAutocompleteAndPopoverFocusReturn(t *testing.T) {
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

	// 1. Composer Popovers (Access, Place/Where, Model) must return focus directly to Composer when closed or selected!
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

	// 2. '@' file/folder autocomplete in Standard mode: Tab/Shift+Tab/↑/↓/Ctrl+N/Ctrl+P cycle without triggering Picker/NewThread, Enter accepts!
	// Candidates for "@trans": [0]=internal/transport/, [1]=internal/transport/tls.go, [2]=internal/transport/ssh.go.
	tt.Type("@trans")
	waitForACItems(t, tt, app, "file", 3)

	tt.Key(0, ui.KeyTab)        // selects tls.go (index 1); stays open
	tt.Key(ui.Shift, ui.KeyTab) // back to internal/transport/ (index 0); stays open
	if !app.IsComposerAutocompleteOpen() {
		t.Fatal("expected Tab / Shift+Tab to cycle autocomplete without closing popover in Standard mode")
	}
	tt.Key(0, ui.KeyDown)    // selects tls.go (index 1)
	tt.Key(ui.Ctrl, ui.KeyP) // back to internal/transport/ (index 0); must NOT open Quick Picker
	if _, ok := tt.Find("picker-panel"); ok {
		t.Fatal("Ctrl+P while autocomplete is open in Standard mode must not open Quick Picker")
	}
	tt.Key(ui.Ctrl, ui.KeyN) // selects tls.go (index 1); must NOT create a new thread
	tt.Key(0, ui.KeyUp)      // back to internal/transport/ (index 0)
	tt.Key(0, ui.KeyDown)    // selects tls.go (index 1)
	tt.Key(0, ui.KeyEnter)   // accepts internal/transport/tls.go
	tt.Frame()

	if app.IsComposerAutocompleteOpen() {
		t.Fatal("expected autocomplete closed after Enter acceptance in Standard mode")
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

func TestStandardModePopoverIsolationSelectionEscAndChipSwitch(t *testing.T) {
	srv := newWorkbenchUXMockServer()
	srv.sessions[1].Model = "anthropic/claude-opus-4-6"
	srv.sessions[1].ReasoningEffort = "high"
	srv.branches = map[string][]protocol.BranchRef{
		"proj-beta": {
			{Name: "feat/beta-ui", Current: true, WorktreeID: "wt-beta-feat"},
			{Name: "develop", IsDefault: true, WorktreeID: "wt-beta-main"},
		},
	}
	app, _, tt := setupWorkbenchUXLiveApp(t, srv, "")

	if err := app.Vim().Registry().Execute(vim.ActionToggleVimMode, nil); err != nil {
		t.Fatalf("disable Vim mode: %v", err)
	}
	tt.Frame()
	if app.VimEnabled() {
		t.Fatal("expected VimEnabled() == false")
	}

	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("select Beta feature session: %v", err)
	}

	const wantDraft = "keep selected draft"
	tt.Type(wantDraft)
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected initial draft %q, got %q", wantDraft, got)
	}

	// Select all text in Composer before opening composer popovers.
	tt.Key(ui.Cmd, ui.KeyA)

	// 1. Open Access popover with active selection in Composer:
	//    ordinary typing / Backspace / Enter must NOT leak into Composer or submit,
	//    and the very first <Esc> must close the popover instead of only clearing selection!
	if err := tt.Click("Supervised"); err != nil {
		t.Fatalf("open Access popover: %v", err)
	}
	if !app.IsAccessPopoverOpen() {
		t.Fatal("expected Access popover open")
	}
	tt.Type("leaked")
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected Composer draft isolated while Access popover open, got %q", got)
	}
	if !app.IsAccessPopoverOpen() {
		t.Fatal("expected Access popover to remain open after ignored Enter")
	}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsAccessPopoverOpen() {
		t.Fatal("expected first <Esc> to close Access popover even when Composer had a text selection")
	}
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected draft preserved after <Esc> closes Access popover, got %q", got)
	}

	// 2. Cross-Chip switching (Access -> Model -> Where -> Access -> Commit):
	//    must NOT leave a stale focusPending that steals focus from Model / Where search inputs!
	tt.Key(ui.Cmd, ui.KeyA)
	if err := tt.Click("Supervised"); err != nil {
		t.Fatalf("re-open Access popover: %v", err)
	}
	accModelChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "Claude Opus 4.6")
	if !ok {
		t.Fatalf("missing Model chip; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accModelChip.Bounds.X + accModelChip.Bounds.W/2, Y: accModelChip.Bounds.Y + accModelChip.Bounds.H/2})
	if app.IsAccessPopoverOpen() || !app.IsModelPickerOpen() {
		t.Fatalf("expected cross-chip click to switch Access -> Model; access=%v model=%v", app.IsAccessPopoverOpen(), app.IsModelPickerOpen())
	}

	// Focus ModelPicker search input and advance frames to confirm Composer never steals focus back.
	focusTextFieldByLabel(t, tt, "Search OMP models…")
	tt.Frame()
	tt.Frame()
	tt.Type("Gemini")
	if !tt.HasText("Gemini 3 Pro") || tt.HasText("Claude Sonnet 4.5") {
		t.Fatalf("expected ModelPicker search input to filter OMP models for 'Gemini'; texts=%v", tt.Texts())
	}
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected ModelPicker search typing not to leak into Composer draft, got %q", got)
	}

	// Switch directly from open ModelPicker -> Where popover and type into Where branch search.
	accWhereChip, ok := findRoleAccessContaining(tt, ui.RoleButton, "feat/beta-ui")
	if !ok {
		t.Fatalf("missing Where chip; access=%+v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: accWhereChip.Bounds.X + accWhereChip.Bounds.W/2, Y: accWhereChip.Bounds.Y + accWhereChip.Bounds.H/2})
	if app.IsModelPickerOpen() || !app.IsWherePopoverOpen() {
		t.Fatalf("expected cross-chip click to switch Model -> Where; model=%v where=%v", app.IsModelPickerOpen(), app.IsWherePopoverOpen())
	}
	focusTextFieldByLabel(t, tt, "Search branches…")
	tt.Frame()
	tt.Type("develop")
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected Where search typing not to leak into Composer draft, got %q", got)
	}

	// Switch directly from Where -> Access, verify first <Esc> closes Access, then check Commit popover <Esc> isolation.
	if err := tt.Click("Supervised"); err != nil {
		t.Fatalf("switch Where -> Access: %v", err)
	}
	if app.IsWherePopoverOpen() || !app.IsAccessPopoverOpen() {
		t.Fatalf("expected cross-chip click to switch Where -> Access; where=%v access=%v", app.IsWherePopoverOpen(), app.IsAccessPopoverOpen())
	}
	tt.Frame()
	tt.Type("ignored")
	tt.Key(0, ui.KeyEnter)
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected draft unchanged after cross-chip switch to Access, got %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsAccessPopoverOpen() {
		t.Fatal("expected first <Esc> to close Access popover after cross-chip switch")
	}

	// Open Commit popover while Composer has selection -> background typing ignored and first <Esc> closes Commit popover.
	tt.Key(ui.Cmd, ui.KeyA)
	if err := tt.Click("Commit"); err != nil {
		t.Fatalf("open Commit popover: %v", err)
	}
	if !tt.HasText("Linear Merge (feat/beta-ui → develop)") {
		t.Fatalf("expected Commit popover open; texts=%v", tt.Texts())
	}
	tt.Type("no-leak")
	tt.Key(0, ui.KeyEnter)
	if got := app.ComposerDraft(); got != wantDraft {
		t.Fatalf("expected Commit popover to block background Composer edits/Enter, got %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("Linear Merge (feat/beta-ui → develop)") {
		t.Fatal("expected first <Esc> to close Commit popover even with Composer selection")
	}
}

func TestStandardModeAutoFocusAcrossLiveBootModalsPickerAndSidebar(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, config.ConfigFileName)
	if err := os.WriteFile(cfgPath, []byte("language = \"en-US\"\nvim_mode = false\n"), 0o600); err != nil {
		t.Fatalf("write vim_mode=false config: %v", err)
	}
	cfgMgr, diags, err := config.NewManager(homeDir)
	if err != nil || len(diags) != 0 {
		t.Fatalf("NewManager: err=%v diags=%+v", err, diags)
	}

	srv := newWorkbenchUXMockServer()
	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	defer func() { _ = pool.Close() }()

	// 1. Start app with vim_mode = false BEFORE live pool connects (0 projects initially, like bootConnecting).
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)
	if app.VimEnabled() {
		t.Fatal("expected VimEnabled() == false from config")
	}

	// Now connect live host & hydrate projects/sessions -> focus must land directly in Composer!
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.AddHost(protocol.HostInfo{
		ID:            "host-wb",
		Name:          "wbbox",
		Mode:          protocol.TransportLocal,
		Address:       "127.0.0.1",
		ZeroTelemetry: true,
	}, "tok-wb"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-wb"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	projs, err := pool.ListProjects(ctx, "host-wb")
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	for _, p := range projs {
		_, _ = pool.ListWorktrees(ctx, "host-wb", p.ID)
	}
	_, _ = pool.ListSessions(ctx, "host-wb", "", false)
	if app.IsProjectModalOpen() {
		tt.Key(0, ui.KeyEscape)
	}
	app.SyncFromPool()
	tt.Frame()

	tt.Type("boot focus ok")
	if got := app.ComposerDraft(); got != "boot focus ok" {
		t.Fatalf("expected immediate Composer focus after live pool hydration, got draft=%q", got)
	}
	clearComposerDraftInStandardMode := func() {
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Key(0, ui.KeyBackspace)
		tt.Frame()
		if got := app.ComposerDraft(); got != "" {
			t.Fatalf("expected cleared draft, got %q", got)
		}
	}
	clearComposerDraftInStandardMode()

	// 2. Sidebar thread click & project switch must auto-focus Composer (not leave focus on skein-root).
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("click Beta feature session in sidebar: %v", err)
	}
	tt.Type("sidebar thread focus")
	if got := app.ComposerDraft(); got != "sidebar thread focus" {
		t.Fatalf("expected Composer focus after Sidebar thread click, got draft=%q", got)
	}
	clearComposerDraftInStandardMode()

	if err := app.Vim().Registry().Execute(vim.ActionSidebarCycleView, nil); err != nil {
		t.Fatalf("cycle sidebar to Projects view: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("click Alpha root session in Projects view: %v", err)
	}
	tt.Type("projects view focus")
	if got := app.ComposerDraft(); got != "projects view focus" {
		t.Fatalf("expected Composer focus after Projects view thread switch, got draft=%q", got)
	}
	clearComposerDraftInStandardMode()

	// 3. Live async New Thread creation (Cmd+N) must auto-focus Composer once session arrives.
	tt.Key(ui.Cmd, ui.KeyN)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return strings.HasPrefix(app.ActiveThreadID(), "sess-created-")
	}, "live new thread created and selected")
	tt.Frame()
	tt.Type("new live thread focus")
	if got := app.ComposerDraft(); got != "new live thread focus" {
		t.Fatalf("expected Composer focus after live New Thread creation, got draft=%q", got)
	}
	clearComposerDraftInStandardMode()

	// 4. Quick Picker dismiss (<Esc>) and thread execution must auto-focus Composer even if opened from non-Composer focus.
	if err := app.Vim().Registry().Execute(vim.ActionSidebarCycleView, nil); err != nil {
		t.Fatalf("cycle sidebar back to default view: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Alpha root session"); err != nil {
		t.Fatalf("click thread in sidebar for non-Composer focus: %v", err)
	}
	tt.Key(ui.Cmd, ui.KeyP)
	if !tt.HasText("Quick Picker") {
		t.Fatal("expected Quick Picker open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Type("picker dismiss focus")
	if got := app.ComposerDraft(); got != "picker dismiss focus" {
		t.Fatalf("expected Composer focus after Quick Picker <Esc>, got draft=%q", got)
	}
	clearComposerDraftInStandardMode()

	tt.Key(ui.Cmd, ui.KeyP)
	if err := tt.Click("Beta feature session"); err != nil {
		t.Fatalf("pick Beta feature session in Quick Picker: %v", err)
	}
	tt.Frame()
	tt.Type("picker select focus")
	if got := app.ComposerDraft(); got != "picker select focus" {
		t.Fatalf("expected Composer focus after Quick Picker thread selection, got draft=%q", got)
	}
	clearComposerDraftInStandardMode()

	// 5. Open Project modal dismiss (<Esc>) AND opening a zero-session draft project must both auto-focus Composer!
	tt.Key(ui.Cmd, ui.KeyO)
	if !app.IsProjectModalOpen() {
		t.Fatal("expected Open Project modal open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Type("project modal esc focus")
	if got := app.ComposerDraft(); got != "project modal esc focus" {
		t.Fatalf("expected Composer focus after Open Project modal <Esc>, got draft=%q", got)
	}

	// Verify opening a brand-new 0-session repository via Open Project lands straight in draft Composer!
	draftSrv := newDraftFlowMockServer()
	draftPool := connectDraftFlowPool(t, draftSrv)
	repoDir := makeTempGitRepo(t, "std-draft-focus-repo")
	draftApp := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		ConfigMgr:     cfgMgr,
		HomeDir:       homeDir,
		Pool:          draftPool,
		DirectoryPicker: func(ctx context.Context, opts gui.DirectoryDialogOptions) (string, error) {
			return repoDir, nil
		},
	})
	defer draftApp.Close()

	draftTT := ui.NewTester(draftApp.View, 1380, 860)
	if err := draftTT.Click("Browse Local Folder…"); err != nil {
		t.Fatalf("click Browse Local Folder: %v", err)
	}
	waitForCondition(t, draftTT, 3*time.Second, func() bool {
		return !draftApp.IsProjectModalOpen() && draftApp.ProjectCount() == 1 && draftApp.ActiveThreadID() == ""
	}, "zero-session project opened in Standard mode")
	draftTT.Frame()
	draftTT.Type("direct draft typing")
	if got := draftApp.ComposerDraft(); got != "direct draft typing" {
		t.Fatalf("expected Composer auto-focused after Open Project into 0-session draft mode, got %q", got)
	}
}
