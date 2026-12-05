package gui_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/vim"
)

func assertNormalIMEOff(t *testing.T, tt *ui.Tester, app *gui.App, stage string) {
	t.Helper()
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("[%s] expected ModeNormal, got %s (ctx=%s)", stage, app.Vim().Mode(), app.Vim().Context())
	}
	if app.Vim().InputMethodEnabled() {
		t.Fatalf("[%s] expected vim.InputMethodEnabled() == false in NORMAL mode", stage)
	}
	active, noIME := tt.TextInputActive()
	if !active || !noIME {
		t.Fatalf("[%s] expected OS text input active with NoInputMethod=true in NORMAL mode, got active=%v noIME=%v", stage, active, noIME)
	}
}

func assertOSIMEEnabled(t *testing.T, tt *ui.Tester, stage string) {
	t.Helper()
	active, noIME := tt.TextInputActive()
	if !active || noIME {
		t.Fatalf("[%s] expected OS IME enabled (active=true, noIME=false), got active=%v noIME=%v", stage, active, noIME)
	}
}

func clickByRole(t *testing.T, tt *ui.Tester, role ui.Role, name string) ui.AccessInfo {
	t.Helper()
	acc, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("missing accessible element role=%v name=%q; all=%+v", role, name, tt.AccessAll())
	}
	if acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
		t.Fatalf("accessible element role=%v name=%q has zero/offscreen bounds %+v", role, name, acc.Bounds)
	}
	tt.ClickAt(acc.Bounds.X+acc.Bounds.W/2, acc.Bounds.Y+acc.Bounds.H/2)
	return acc
}

func assertValidUTF8Texts(t *testing.T, stage string, texts []string) {
	t.Helper()
	for _, txt := range texts {
		if !utf8.ValidString(txt) || strings.ContainsRune(txt, '\ufffd') {
			t.Fatalf("[%s] invalid UTF-8 or replacement rune in rendered text: %q", stage, txt)
		}
	}
}

func TestIMENormalGateAcrossContextsAndModalCloseRecovery(t *testing.T) {
	homeDir := t.TempDir()
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Verify NORMAL mode disables IME across all 4 workspace contexts.
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected initial CtxTimeline, got %s", app.Vim().Context())
	}
	assertNormalIMEOff(t, tt, app, "initial-CtxTimeline")

	tt.Type(" h") // <Space>h -> CtxSidebar
	if app.Vim().Context() != vim.CtxSidebar {
		t.Fatalf("expected CtxSidebar after <Space>h, got %s", app.Vim().Context())
	}
	assertNormalIMEOff(t, tt, app, "CtxSidebar")

	tt.Type(" k") // <Space>k -> CtxTimeline
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected CtxTimeline after <Space>k, got %s", app.Vim().Context())
	}
	assertNormalIMEOff(t, tt, app, "CtxTimeline")

	tt.Type(" l") // <Space>l -> CtxDiff
	if app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("expected CtxDiff after <Space>l, got %s", app.Vim().Context())
	}
	assertNormalIMEOff(t, tt, app, "CtxDiff")

	// Return cleanly to CtxChat via ActionModeNormal.
	app.Vim().SetContext(vim.CtxChat)
	tt.Frame()
	assertNormalIMEOff(t, tt, app, "restored-CtxChat")

	// Clicking interactive NORMAL-mode toggles (Thought, WorkLog, Plan Tray) must NOT steal keyboard focus or break IME-off.
	if err := tt.Click("Thought · 1.4s"); err != nil {
		t.Fatalf("click Thought row: %v", err)
	}
	assertNormalIMEOff(t, tt, app, "after-click-thought-row")
	if err := tt.Click("Edited ssh.go & tls.go (+138 -7)"); err != nil {
		t.Fatalf("click WorkLog row: %v", err)
	}
	assertNormalIMEOff(t, tt, app, "after-click-worklog-row")
	planHeadline := "Plan · 2/3 · Verify T3 Code native window & 120Hz frame stats"
	if err := tt.Click(planHeadline); err != nil {
		t.Fatalf("click Plan tray toggle: %v", err)
	}
	assertNormalIMEOff(t, tt, app, "after-click-plan-tray")
	if err := tt.Click(planHeadline); err != nil {
		t.Fatalf("collapse Plan tray toggle: %v", err)
	}
	assertNormalIMEOff(t, tt, app, "after-collapse-plan-tray")

	// 2. Command Palette (':') -> open, type, close with <Esc>, verify NORMAL + IME-off.
	tt.Type(":")
	if app.Vim().Mode() != vim.ModeCommand {
		t.Fatalf("expected ModeCommand after ':', got %s", app.Vim().Mode())
	}
	assertOSIMEEnabled(t, tt, "command-bar-open")
	tt.Type("theme")
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "after-command-bar-esc")

	// Also verify <Space>p prefix chord cancels cleanly back to NORMAL + IME-off.
	tt.Type(" p")
	if app.Vim().PendingSeq() != "<Space>p" {
		t.Fatalf("expected pending seq <Space>p, got %q", app.Vim().PendingSeq())
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().PendingSeq() != "" {
		t.Fatalf("expected pending seq cleared on <Esc>, got %q", app.Vim().PendingSeq())
	}
	assertNormalIMEOff(t, tt, app, "after-space-p-cancel")

	// 3. Fuzzy Picker (<Cmd-p>) -> open, type, close with <Esc>.
	tt.Key(ui.Cmd, ui.KeyP)
	if app.Vim().Mode() != vim.ModePicker || app.Vim().Context() != vim.CtxPicker {
		t.Fatalf("expected ModePicker/CtxPicker on <Cmd-p>, got mode=%s ctx=%s", app.Vim().Mode(), app.Vim().Context())
	}
	assertOSIMEEnabled(t, tt, "fuzzy-picker-open")
	tt.Type("ssh")
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "after-fuzzy-picker-esc")

	// 4. Inline Diff Note -> open, type, close with <Esc> AND submit with <Enter>.
	if err := tt.Click("+ Add inline note"); err != nil {
		t.Fatalf("click + Add inline note: %v", err)
	}
	if app.Vim().Mode() != vim.ModeDiffNote {
		t.Fatalf("expected ModeDiffNote, got %s", app.Vim().Mode())
	}
	assertOSIMEEnabled(t, tt, "inline-diff-note-open")
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "after-inline-diff-note-esc")

	if err := tt.Click("+ Add inline note"); err != nil {
		t.Fatalf("re-click + Add inline note: %v", err)
	}
	tt.Type(" quick check")
	tt.Key(0, ui.KeyEnter)
	assertNormalIMEOff(t, tt, app, "after-inline-diff-note-submit")

	// 5. New Project Modal (<Cmd-o>) -> focus manual input, close with <Esc>, then reopen & close with Cancel.
	tt.Key(ui.Cmd, ui.KeyO)
	if !app.IsProjectModalOpen() {
		t.Fatal("expected New Project modal open after <Cmd-o>")
	}
	clickByRole(t, tt, ui.RoleTextField, "Or enter repository path")
	assertOSIMEEnabled(t, tt, "project-modal-manual-input")
	tt.Type("/tmp/draft")
	tt.Key(0, ui.KeyEscape)
	if app.IsProjectModalOpen() {
		t.Fatal("expected New Project modal closed on <Esc>")
	}
	assertNormalIMEOff(t, tt, app, "after-project-modal-esc")

	tt.Key(ui.Cmd, ui.KeyO)
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click project modal Cancel: %v", err)
	}
	if app.IsProjectModalOpen() {
		t.Fatal("expected New Project modal closed on Cancel")
	}
	assertNormalIMEOff(t, tt, app, "after-project-modal-cancel")

	// 6. Settings Modal (<Cmd-,>) -> focus filter input, clear, close with <Esc> and ← Back;
	//    also verify opening Settings while in INSERT mode closes back to NORMAL + valid context + IME-off.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("expected Settings open after <Cmd-,>")
	}
	if err := tt.Click("Filter settings…"); err != nil {
		t.Fatalf("focus settings search: %v", err)
	}
	assertOSIMEEnabled(t, tt, "settings-search-focused")
	tt.Type("ime")
	tt.Key(0, ui.KeyEscape) // clears search query
	tt.Key(0, ui.KeyEscape) // closes Settings
	if app.IsSettingsOpen() {
		t.Fatal("expected Settings closed on second <Esc>")
	}
	assertNormalIMEOff(t, tt, app, "after-settings-esc")

	// Open Settings from INSERT mode, then close via ← Back.
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected ModeInsert before <Cmd-,>, got %s", app.Vim().Mode())
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("expected Settings open from INSERT mode")
	}
	if err := tt.Click("← Back"); err != nil {
		t.Fatalf("click Settings ← Back: %v", err)
	}
	if app.IsSettingsOpen() {
		t.Fatal("expected Settings closed on ← Back")
	}
	if app.Vim().Context() == vim.CtxComposer || app.Vim().Context() == vim.CtxOverlay {
		t.Fatalf("expected valid NORMAL context after closing Settings opened from INSERT, got %s", app.Vim().Context())
	}
	assertNormalIMEOff(t, tt, app, "after-settings-from-insert-back")

	// 7. Handoff Modal (<Space>sh) -> edit goal, close with <Esc>, then reopen & close with Cancel.
	tt.Type(" sh")
	if !app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal open after <Space>sh")
	}
	assertOSIMEEnabled(t, tt, "handoff-modal-goal-focused")
	tt.Type("draft goal")
	tt.Key(0, ui.KeyEscape)
	if app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal closed on <Esc>")
	}
	assertNormalIMEOff(t, tt, app, "after-handoff-esc")

	tt.Type(" sh")
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Handoff Cancel: %v", err)
	}
	if app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal closed on Cancel")
	}
	assertNormalIMEOff(t, tt, app, "after-handoff-cancel")

	// 8. PTY Drawer -> leave with <C-\><C-n>, <Esc><Esc>, and close button ✕.
	tt.Type(" ot") // <Space>ot -> open terminal
	if app.Vim().Mode() != vim.ModeTerminal {
		t.Fatalf("expected ModeTerminal after <Space>ot, got %s", app.Vim().Mode())
	}
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	tt.Key(ui.Ctrl, ui.KeyN)
	assertNormalIMEOff(t, tt, app, "after-pty-ctrl-bs-ctrl-n")

	tt.Key(ui.Cmd, ui.KeyJ) // close drawer (was open in NORMAL)
	tt.Key(ui.Cmd, ui.KeyJ) // reopen -> ModeTerminal
	if app.Vim().Mode() != vim.ModeTerminal {
		t.Fatalf("expected ModeTerminal after <Cmd-j> reopen, got %s", app.Vim().Mode())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "after-pty-esc-esc")

	tt.Type(" j") // <Space>j -> step down into Composer NORMAL first
	if app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected CtxComposer after first <Space>j, got %s", app.Vim().Context())
	}
	assertNormalIMEOff(t, tt, app, "after-pane-down-composer")

	tt.Type(" j") // <Space>j -> step down into bottom PTY drawer -> ModeTerminal
	if app.Vim().Mode() != vim.ModeTerminal {
		t.Fatalf("expected ModeTerminal after second <Space>j, got %s", app.Vim().Mode())
	}
	if err := tt.Click("Close terminal drawer"); err != nil {
		t.Fatalf("click Close terminal drawer: %v", err)
	}
	assertNormalIMEOff(t, tt, app, "after-pty-close-button")
}

func TestIMEInsertCJKUTF8PreservationAcrossAllInputs(t *testing.T) {
	const (
		zh = "简体中文测试"
		ja = "日本語テスト"
		ko = "한국어 테스트"
	)

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Composer input: INSERT mode enables IME, preserves preedit + multi-byte CJK + Shift+Enter multiline submit.
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeInsert || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected INSERT with IME enabled, mode=%s ime=%v", app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "composer-insert")

	// Simulate IME preedit composition followed by committed multi-byte CJK lines.
	tt.Compose("jianti", 6)
	tt.Compose("", 0)
	tt.Type(zh)
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type(ja)
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type(ko)

	wantMultiline := zh + "\n" + ja + "\n" + ko
	accComp, ok := tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok || accComp.Value != wantMultiline {
		t.Fatalf("composer multiline CJK draft = %q (ok=%v), want %q", accComp.Value, ok, wantMultiline)
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText(wantMultiline) {
		t.Fatalf("expected submitted multiline CJK prompt %q in timeline; texts=%v", wantMultiline, tt.Texts())
	}
	assertValidUTF8Texts(t, "after-composer-cjk-submit", tt.Texts())
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "after-composer-cjk-esc")

	// 2. Sidebar thread search input: IME enabled + preserves Chinese/Japanese/Korean query.
	if err := tt.Click("Search threads & files…"); err != nil {
		t.Fatalf("click sidebar search: %v", err)
	}
	if app.Vim().Mode() != vim.ModePicker || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ModePicker with IME enabled on sidebar search, mode=%s ime=%v", app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "sidebar-search-cjk")
	cjkQuery := zh + "·" + ja + "·" + ko
	tt.Type(cjkQuery)
	if !tt.HasText("No threads matching \"" + cjkQuery + "\".") {
		t.Fatalf("expected exact CJK search empty-state for %q; texts=%v", cjkQuery, tt.Texts())
	}
	assertValidUTF8Texts(t, "sidebar-search-cjk", tt.Texts())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "after-sidebar-search-cjk-esc")

	// 3. Inline diff note input: IME enabled + preserves CJK note + submits cleanly to timeline.
	if err := tt.Click("+ Add inline note"); err != nil {
		t.Fatalf("click + Add inline note: %v", err)
	}
	if app.Vim().Mode() != vim.ModeDiffNote || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ModeDiffNote with IME enabled, mode=%s ime=%v", app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "diff-note-cjk")
	tt.Key(ui.Cmd, ui.KeyA)
	cjkNote := zh + " / " + ja + " / " + ko
	tt.Type(cjkNote)
	tt.Key(0, ui.KeyEnter)
	assertNormalIMEOff(t, tt, app, "after-diff-note-cjk-submit")
	if !tt.HasText(cjkNote) {
		t.Fatalf("expected submitted CJK inline diff note %q in timeline; texts=%v", cjkNote, tt.Texts())
	}
	assertValidUTF8Texts(t, "after-diff-note-cjk-submit", tt.Texts())

	// 4. Shift-Left editable Plan step title & add-step input:
	//    First leave an unclosed @token in composer draft to verify composer draft never poisons Plan edit IME!
	tt.Type("i")
	tt.Type("draft @ssh.go")
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "before-plan-edit")

	tt.Type(" pe") // <Space>pe -> editable Plan mode
	if !tt.HasText("Send Revised Plan") {
		t.Fatalf("expected editable Plan tab open after <Space>pe; texts=%v", tt.Texts())
	}
	if err := tt.Click("Initialize go.mod, mygo.json & bilingual locales"); err != nil {
		t.Fatalf("click plan step 0 input: %v", err)
	}
	if app.Vim().Mode() != vim.ModeInsert || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected Plan step input to enable INSERT + IME even with @token in composer draft, mode=%s ime=%v guard=%v",
			app.Vim().Mode(), app.Vim().InputMethodEnabled(), app.Vim().IsASCIIGuardActive())
	}
	assertOSIMEEnabled(t, tt, "plan-step-title-cjk")
	tt.Key(ui.Cmd, ui.KeyA)
	cjkStepTitle := zh + "：修订计划步骤"
	tt.Type(cjkStepTitle)

	if err := tt.Click("Add a plan step…"); err != nil {
		t.Fatalf("click plan add-step input: %v", err)
	}
	if app.Vim().Mode() != vim.ModeInsert || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected Plan add-step input INSERT + IME enabled, mode=%s ime=%v", app.Vim().Mode(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "plan-add-step-cjk")
	cjkAddedStep := ja + "・" + ko
	tt.Type(cjkAddedStep)
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText(cjkAddedStep) {
		t.Fatalf("expected newly added CJK plan step %q rendered; texts=%v", cjkAddedStep, tt.Texts())
	}
	if err := tt.Click("Send Revised Plan"); err != nil {
		t.Fatalf("click Send Revised Plan: %v", err)
	}
	assertNormalIMEOff(t, tt, app, "after-plan-send-revised")
	if !tt.HasText(cjkStepTitle) || !tt.HasText(cjkAddedStep) {
		t.Fatalf("expected revised CJK plan steps in timeline; texts=%v", tt.Texts())
	}
	assertValidUTF8Texts(t, "after-plan-cjk-submit", tt.Texts())

	// 5. Goal-Directed Handoff modal goal & prompt draft inputs: IME enabled + preserves CJK goal and prompt.
	tt.Type(" sh") // <Space>sh -> Handoff modal
	if !app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal open after <Space>sh")
	}
	assertOSIMEEnabled(t, tt, "handoff-goal-cjk")
	cjkGoal := zh + "：目标交接"
	tt.Type(cjkGoal)
	accPrompt, ok := tt.AccessByRole(ui.RoleTextField, "Editable Handoff Prompt")
	if !ok || !strings.Contains(accPrompt.Value, cjkGoal) {
		t.Fatalf("expected auto-generated handoff draft to include CJK goal %q, ok=%v val=%q", cjkGoal, ok, accPrompt.Value)
	}

	clickByRole(t, tt, ui.RoleTextField, "Editable Handoff Prompt")
	assertOSIMEEnabled(t, tt, "handoff-prompt-cjk")
	tt.Key(ui.Cmd, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	cjkPromptExtra := ja + " / " + ko
	tt.Type(cjkPromptExtra)

	accPromptAfter, ok := tt.AccessByRole(ui.RoleTextField, "Editable Handoff Prompt")
	if !ok || !strings.Contains(accPromptAfter.Value, cjkGoal) || !strings.Contains(accPromptAfter.Value, cjkPromptExtra) {
		t.Fatalf("expected edited handoff prompt to preserve all CJK strings, ok=%v val=%q", ok, accPromptAfter.Value)
	}
	if err := tt.Click("Create Handoff Thread"); err != nil {
		t.Fatalf("click Create Handoff Thread: %v", err)
	}
	if app.IsHandoffModalOpen() {
		t.Fatal("expected Handoff modal closed after creating thread")
	}
	assertNormalIMEOff(t, tt, app, "after-handoff-cjk-create")
	if !tt.HasText(cjkGoal) || !tt.HasText(cjkPromptExtra) {
		t.Fatalf("expected spawned handoff child thread to render CJK goal %q & prompt %q; texts=%v", cjkGoal, cjkPromptExtra, tt.Texts())
	}
	assertValidUTF8Texts(t, "after-handoff-cjk-create", tt.Texts())
}

func TestIMEASCIITriggerGuardAndRestoration(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Enter INSERT mode -> IME enabled.
	tt.Type("i")
	if !app.Vim().InputMethodEnabled() || app.Vim().IsASCIIGuardActive() {
		t.Fatalf("expected INSERT IME active without ASCII guard, ime=%v guard=%v",
			app.Vim().InputMethodEnabled(), app.Vim().IsASCIIGuardActive())
	}
	assertOSIMEEnabled(t, tt, "before-at-trigger")

	// 1. Typing @file suspends OS IME and displays ASCII guard badge.
	tt.Type("说明 @ssh.go")
	if !app.Vim().IsASCIIGuardActive() || app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ASCII guard active & IME disabled for @ssh.go, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("expected OS IME suspended (NoInputMethod=true) during @ssh.go, got active=%v noIME=%v", active, noIME)
	}
	if !tt.HasText("IME: ASCII (@/)") {
		t.Fatalf("expected IME: ASCII (@/) status pill while typing @ssh.go; texts=%v", tt.Texts())
	}

	// Space completes the @ token and restores IME cleanly.
	tt.Type(" ")
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ASCII guard cleared & IME restored after space, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "after-at-space-complete")
	if tt.HasText("IME: ASCII (@/)") {
		t.Fatal("expected IME: ASCII (@/) pill hidden once @ token completed")
	}

	// 2. Typing /command suspends OS IME, and space restores IME for subsequent CJK typing.
	tt.Type("/plan")
	if !app.Vim().IsASCIIGuardActive() || app.Vim().InputMethodEnabled() {
		t.Fatalf("expected ASCII guard active for /plan, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("expected OS IME suspended during /plan, got active=%v noIME=%v", active, noIME)
	}
	tt.Type(" 简体中文测试")
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected IME restored after '/plan ', guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "after-slash-space-cjk")

	// 3. Deleting back past @ restores IME without needing a trailing space.
	tt.Type(" @x")
	if !app.Vim().IsASCIIGuardActive() || app.Vim().InputMethodEnabled() {
		t.Fatal("expected ASCII guard active on @x")
	}
	tt.Key(0, ui.KeyBackspace) // removes 'x'
	tt.Key(0, ui.KeyBackspace) // removes '@'
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected IME restored after backspacing @x, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "after-backspace-at")

	// 4. <Esc> during an unclosed @token clears ASCII guard & restores NORMAL + IME-off.
	tt.Type("@tls.go")
	if !app.Vim().IsASCIIGuardActive() {
		t.Fatal("expected ASCII guard active on @tls.go")
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().IsASCIIGuardActive() || app.Vim().TokenPrefix() != "" {
		t.Fatalf("expected <Esc> to clear ASCII guard and token prefix, guard=%v prefix=%q",
			app.Vim().IsASCIIGuardActive(), app.Vim().TokenPrefix())
	}
	assertNormalIMEOff(t, tt, app, "after-at-token-esc")

	// 5. Re-entering INSERT while draft still ends in @tls.go re-engages guard; submitting via Enter clears draft & restores IME on next INSERT.
	tt.Type("i")
	if !app.Vim().IsASCIIGuardActive() || app.Vim().InputMethodEnabled() {
		t.Fatalf("expected re-entering INSERT on unclosed @tls.go to guard IME, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
	tt.Key(0, ui.KeyEnter)
	if app.Vim().IsASCIIGuardActive() || app.Vim().TokenPrefix() != "" {
		t.Fatalf("expected Enter submit to clear token prefix and ASCII guard, guard=%v prefix=%q",
			app.Vim().IsASCIIGuardActive(), app.Vim().TokenPrefix())
	}
	assertNormalIMEOff(t, tt, app, "after-submit-normal")
	tt.Type("i")
	if app.Vim().IsASCIIGuardActive() || !app.Vim().InputMethodEnabled() {
		t.Fatalf("expected re-entering INSERT after submit to restore IME without guard, guard=%v ime=%v",
			app.Vim().IsASCIIGuardActive(), app.Vim().InputMethodEnabled())
	}
	assertOSIMEEnabled(t, tt, "after-submit-clears-guard")
}

func TestIMEPolicyModesAndPerSessionIsolation(t *testing.T) {
	homeDir := t.TempDir()
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// Default policy: "remember" (per-session IME isolation across threads).
	// Thread A = "SSH keepalive & Ed25519 pinning", Thread B = "MyGo D3D11 120Hz smoke check".
	tt.Type("i")
	if !app.Vim().InputMethodEnabled() {
		t.Fatal("remember: expected Thread A initial INSERT IME enabled")
	}
	assertOSIMEEnabled(t, tt, "remember-threadA-initial")

	// Toggle Thread A IME OFF with <C-Space>, exit to NORMAL, re-enter INSERT -> Thread A remembers OFF.
	tt.Key(ui.Ctrl, ui.KeySpace)
	if app.Vim().InputMethodEnabled() {
		t.Fatal("remember: expected <C-Space> to toggle Thread A IME off")
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("remember: expected OS IME off after <C-Space> on Thread A, got active=%v noIME=%v", active, noIME)
	}
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "remember-threadA-esc")

	tt.Type("i")
	if app.Vim().InputMethodEnabled() {
		t.Fatal("remember: Thread A must remember IME=false across NORMAL/INSERT cycle")
	}
	tt.Key(0, ui.KeyEscape)

	// Switch to Thread B -> MUST NOT inherit Thread A's IME=false!
	if err := tt.Click("MyGo D3D11 120Hz smoke check"); err != nil {
		t.Fatalf("click Thread B: %v", err)
	}
	tt.Type("i")
	if !app.Vim().InputMethodEnabled() {
		t.Fatal("remember: Thread B leaked stale IME=false from Thread A")
	}
	assertOSIMEEnabled(t, tt, "remember-threadB-isolated")
	tt.Key(0, ui.KeyEscape)

	// Switch back to Thread A -> Thread A still remembers OFF; toggle back ON.
	if err := tt.Click("SSH keepalive & Ed25519 pinning"); err != nil {
		t.Fatalf("click Thread A: %v", err)
	}
	tt.Type("i")
	if app.Vim().InputMethodEnabled() {
		t.Fatal("remember: Thread A lost its remembered IME=false after visiting Thread B")
	}
	tt.Key(ui.Ctrl, ui.KeySpace) // back to ON
	if !app.Vim().InputMethodEnabled() {
		t.Fatal("remember: expected Thread A toggled back ON")
	}
	tt.Key(0, ui.KeyEscape)

	// Policy 2: "off_on_normal" via Settings -> Shortcuts & Input.
	tt.Key(ui.Cmd, ui.KeyComma)
	if err := tt.Click("Shortcuts & Input"); err != nil {
		t.Fatalf("open Shortcuts & Input: %v", err)
	}
	if err := tt.Click("Off on NORMAL"); err != nil {
		t.Fatalf("select Off on NORMAL: %v", err)
	}
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "after-select-off-on-normal")

	// Enter INSERT on Thread A (was ON), then <Esc> -> off_on_normal turns Thread A OFF.
	tt.Type("i")
	if !app.Vim().InputMethodEnabled() {
		t.Fatal("off_on_normal: expected Thread A initially ON before first INSERT->NORMAL exit")
	}
	tt.Key(0, ui.KeyEscape)
	assertNormalIMEOff(t, tt, app, "off-on-normal-threadA-esc")

	// Next INSERT on Thread A starts OFF until explicitly toggled ON.
	tt.Type("i")
	if app.Vim().InputMethodEnabled() {
		t.Fatal("off_on_normal: expected Thread A IME=false on re-entry after returning to NORMAL")
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("off_on_normal: expected OS IME off on re-entry, got active=%v noIME=%v", active, noIME)
	}
	// Toggle Thread A ON, then click Thread B directly from INSERT -> Thread A resets OFF, Thread B is NOT clobbered!
	tt.Key(ui.Ctrl, ui.KeySpace)
	if !app.Vim().InputMethodEnabled() {
		t.Fatal("off_on_normal: expected <C-Space> to enable Thread A IME")
	}
	if err := tt.Click("MyGo D3D11 120Hz smoke check"); err != nil {
		t.Fatalf("click Thread B from INSERT: %v", err)
	}
	assertNormalIMEOff(t, tt, app, "off-on-normal-clicked-threadB")
	tt.Type("i")
	if !app.Vim().InputMethodEnabled() {
		t.Fatal("off_on_normal: clicking Thread B from Thread A INSERT must not clobber Thread B's IME")
	}
	tt.Key(0, ui.KeyEscape)

	// Verify Thread A was turned off when leaving INSERT via sidebar click.
	if err := tt.Click("SSH keepalive & Ed25519 pinning"); err != nil {
		t.Fatalf("click Thread A: %v", err)
	}
	tt.Type("i")
	if app.Vim().InputMethodEnabled() {
		t.Fatal("off_on_normal: Thread A must be OFF after leaving INSERT via sidebar click")
	}
	tt.Key(0, ui.KeyEscape)

	// Policy 3: "always_off" — even if a thread previously had IME=true, entering INSERT forces IME OFF.
	if err := tt.Click("MyGo D3D11 120Hz smoke check"); err != nil {
		t.Fatalf("click Thread B before always_off: %v", err)
	}
	tt.Type("i")
	tt.Key(ui.Ctrl, ui.KeySpace) // explicitly set Thread B ON
	if !app.Vim().InputMethodEnabled() {
		t.Fatal("expected Thread B ON prior to switching to always_off")
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	if err := tt.Click("Shortcuts & Input"); err != nil {
		t.Fatalf("open Shortcuts & Input for always_off: %v", err)
	}
	if err := tt.Click("Always Off"); err != nil {
		t.Fatalf("select Always Off: %v", err)
	}
	tt.Key(0, ui.KeyEscape)

	tt.Type("i")
	if app.Vim().InputMethodEnabled() {
		t.Fatal("always_off: Thread B must have IME=false on INSERT")
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("always_off: expected OS IME off on Thread B INSERT, got active=%v noIME=%v", active, noIME)
	}
	tt.Key(0, ui.KeyEscape)

	// Verify config.toml persisted ime_mode = "always_off" and fresh App respects it on startup.
	rawCfg, err := os.ReadFile(filepath.Join(homeDir, "config.toml"))
	if err != nil {
		t.Fatalf("read persisted config.toml: %v", err)
	}
	if !strings.Contains(string(rawCfg), `ime_mode = "always_off"`) {
		t.Fatalf("expected ime_mode = \"always_off\" in config.toml, got:\n%s", string(rawCfg))
	}

	appReloaded := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer appReloaded.Close()
	ttReloaded := ui.NewTester(appReloaded.View, 1380, 860)
	ttReloaded.Type("i")
	if appReloaded.Vim().InputMethodEnabled() {
		t.Fatal("reloaded always_off app must keep IME disabled on INSERT")
	}
	if active, noIME := ttReloaded.TextInputActive(); !active || !noIME {
		t.Fatalf("reloaded always_off app expected OS IME off, got active=%v noIME=%v", active, noIME)
	}
}

func TestUTF8MultiByteNavigationAndSelectionBoundaries(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Composer TextAreaBase: rune-safe cursor moves, Shift+Left selection replacement,
	//    Backspace deletion, and multiline Up/End editing across mixed Chinese/Japanese/Korean/ASCII.
	tt.Type("i")
	tt.Type("前简体中A日本B한글后")

	// Move left 2 runes (past '后' and '글') and insert '插'.
	tt.Key(0, ui.KeyLeft)
	tt.Key(0, ui.KeyLeft)
	tt.Type("插")

	acc, ok := tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok || acc.Value != "前简体中A日本B한插글后" {
		t.Fatalf("after KeyLeft*2 + insert: got %q (ok=%v), want %q", acc.Value, ok, "前简体中A日本B한插글后")
	}
	if !utf8.ValidString(acc.Value) {
		t.Fatalf("UTF-8 corrupted after mid-string CJK insert: %q", acc.Value)
	}

	// Select 2 multi-byte runes to the left ('한' and '插') and replace with '替'.
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Key(ui.Shift, ui.KeyLeft)
	tt.Type("替")
	acc, ok = tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok || acc.Value != "前简体中A日本B替글后" {
		t.Fatalf("after Shift+Left*2 replace: got %q (ok=%v), want %q", acc.Value, ok, "前简体中A日本B替글后")
	}

	// Jump to end and Backspace two 3-byte runes ('后', '글').
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyBackspace)
	tt.Key(0, ui.KeyBackspace)
	acc, ok = tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok || acc.Value != "前简体中A日本B替" {
		t.Fatalf("after KeyEnd + Backspace*2: got %q (ok=%v), want %q", acc.Value, ok, "前简体中A日本B替")
	}

	// Insert second CJK line, move up to line 1 end, append '！', and submit.
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行日本語テスト")
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnd)
	tt.Type("！")

	wantSubmitted := "前简体中A日本B替！\n第二行日本語テスト"
	acc, ok = tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok || acc.Value != wantSubmitted {
		t.Fatalf("multiline CJK cursor edit: got %q (ok=%v), want %q", acc.Value, ok, wantSubmitted)
	}
	if !utf8.ValidString(acc.Value) {
		t.Fatalf("invalid UTF-8 in multiline CJK edit: %q", acc.Value)
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText(wantSubmitted) {
		t.Fatalf("expected submitted CJK string %q in timeline; texts=%v", wantSubmitted, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// 2. Single-line TextInput (Sidebar Search): rune-safe Shift+Left selection replacement on CJK string.
	if err := tt.Click("Search threads & files…"); err != nil {
		t.Fatalf("click sidebar search: %v", err)
	}
	tt.Type("中文日本語한국어")
	// Move left past '한국어' (3 runes), then Shift+Left past '日本語' (3 runes), replace with 'ABC'.
	for range 3 {
		tt.Key(0, ui.KeyLeft)
	}
	for range 3 {
		tt.Key(ui.Shift, ui.KeyLeft)
	}
	tt.Type("ABC")

	searchAcc, ok := tt.AccessByRole(ui.RoleTextField, "Search threads & files…")
	if !ok || searchAcc.Value != "中文ABC한국어" {
		t.Fatalf("sidebar search CJK selection replace: got %q (ok=%v), want %q", searchAcc.Value, ok, "中文ABC한국어")
	}
	if !utf8.ValidString(searchAcc.Value) {
		t.Fatalf("invalid UTF-8 in sidebar search: %q", searchAcc.Value)
	}
	assertValidUTF8Texts(t, "utf8-selection-final", tt.Texts())
}
