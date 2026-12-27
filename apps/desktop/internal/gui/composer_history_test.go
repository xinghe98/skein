package gui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func newComposerHistoryTestApp(t *testing.T, vimEnabled bool) (*App, *ui.Tester, *threadItem, *threadItem) {
	t.Helper()
	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	t.Cleanup(app.Close)
	app.vimEnabled = vimEnabled

	if len(app.flatThreads) < 2 {
		t.Fatalf("expected at least 2 smoke threads, got %d", len(app.flatThreads))
	}
	thA := app.flatThreads[0]
	thB := app.flatThreads[1]
	thA.Messages = []*timelineMessage{
		{ID: 1, Role: protocol.RoleUser, Content: "first prompt"},
		{ID: 2, Role: protocol.RoleAssistant, Content: "first reply"},
		{ID: 3, Role: protocol.RoleUser, Content: "second\nmultiline\nprompt"},
		{ID: 4, Role: protocol.RoleAssistant, Content: "second reply"},
		{ID: 5, Role: protocol.RoleUser, Content: "/compact"},
		{ID: 6, Role: protocol.RoleAssistant, Content: "compacted"},
		{ID: 7, Role: protocol.RoleUser, Content: "latest prompt"},
	}
	thB.Messages = []*timelineMessage{
		{ID: 10, Role: protocol.RoleUser, Content: "other thread prompt"},
	}
	app.selectActiveThread(thA)
	tt := ui.NewTester(app.View, 1280, 820)
	app.enterComposerInsert("i")
	app.composerCtrl.Focus()
	tt.Frame()
	return app, tt, thA, thB
}

func TestComposerPromptHistoryStandardMode(t *testing.T) {
	app, tt, thA, thB := newComposerHistoryTestApp(t, false)

	// Type an unsent draft and cycle backward through all sent prompts,
	// including one that starts with "/" ("/compact") without getting trapped
	// by slash-command autocomplete.
	tt.Type("draft in progress")
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "draft in progress" {
		t.Fatalf("initial draft = %q, want %q", got, "draft in progress")
	}

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "latest prompt" {
		t.Fatalf("1st Up = %q, want %q", got, "latest prompt")
	}
	if cur := app.composerCtrl.state.Cursor(); cur != len("latest prompt") {
		t.Fatalf("1st Up cursor = %d, want end %d", cur, len("latest prompt"))
	}

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "/compact" {
		t.Fatalf("2nd Up = %q, want %q", got, "/compact")
	}
	if app.isComposerAutocompleteOpen() {
		t.Fatalf("recalled slash prompt must not auto-open autocomplete and trap Up/Down")
	}

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "second\nmultiline\nprompt" {
		t.Fatalf("3rd Up = %q, want multiline prompt", got)
	}

	// Untouched recalled multiline prompt still steps immediately on Up.
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "first prompt" {
		t.Fatalf("4th Up = %q, want %q", got, "first prompt")
	}

	// Clamped at oldest entry.
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "first prompt" {
		t.Fatalf("5th Up (clamped) = %q, want %q", got, "first prompt")
	}

	// Step forward to multiline prompt, then move cursor left onto middle line:
	// Up/Down must now navigate lines inside the multiline prompt before stepping history.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "second\nmultiline\nprompt" {
		t.Fatalf("1st Down = %q, want multiline prompt", got)
	}
	midPos := len("second\nmulti")
	app.composerCtrl.state.Select(midPos, midPos)
	app.composerCtrl.buf.SetSelection(midPos, midPos)
	tt.Key(0, ui.KeyLeft) // explicitly marks cursor moved inside recalled prompt
	tt.Frame()

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "second\nmultiline\nprompt" {
		t.Fatalf("Up from middle line of recalled multiline prompt should stay on prompt, got %q", got)
	}
	if !app.composerPromptHistory.IsBrowsing() {
		t.Fatalf("intra-prompt navigation should stay in history browsing mode")
	}

	// Move caret to the last line and press Down to advance to "/compact", then "latest prompt",
	// then restore the original unsent draft.
	endPos := len("second\nmultiline\nprompt")
	app.composerCtrl.state.Select(endPos, endPos)
	app.composerCtrl.buf.SetSelection(endPos, endPos)

	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "/compact" {
		t.Fatalf("Down from last line = %q, want %q", got, "/compact")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "latest prompt" {
		t.Fatalf("next Down = %q, want %q", got, "latest prompt")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "draft in progress" {
		t.Fatalf("final Down should restore unsent draft, got %q", got)
	}
	if app.composerPromptHistory.IsBrowsing() {
		t.Fatalf("expected browsing to end after restoring unsent draft")
	}

	// Submitting a new prompt resets history and immediately makes the newly sent
	// prompt recallable on the very next Up press.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "" {
		t.Fatalf("expected empty composer after Enter submit, got %q", got)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "draft in progress" {
		t.Fatalf("Up immediately after submit = %q, want %q", got, "draft in progress")
	}

	// Switching threads resets history browsing and uses the target thread's history.
	app.selectActiveThread(thB)
	app.enterComposerInsert("i")
	app.composerCtrl.Focus()
	tt.Frame()
	if app.composerPromptHistory.IsBrowsing() {
		t.Fatalf("switching threads must reset prompt history browsing state")
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "other thread prompt" {
		t.Fatalf("Up on thread B = %q, want %q", got, "other thread prompt")
	}
	_ = thA

	assertZeroReactiveHygiene(t, tt, "composer-prompt-history-standard")
}

func TestComposerPromptHistoryMultilineDraftAndAutocompletePrecedence(t *testing.T) {
	app, tt, _, _ := newComposerHistoryTestApp(t, false)

	// Multiline live draft with caret on line 2 must let Up move to line 1 first,
	// then a second Up on line 1 recalls history.
	tt.Type("alpha")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("beta")
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "alpha\nbeta" {
		t.Fatalf("multiline draft = %q, want %q", got, "alpha\nbeta")
	}

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "alpha\nbeta" {
		t.Fatalf("Up from line 2 of live draft must not hijack into history, got %q", got)
	}
	if app.composerPromptHistory.IsBrowsing() {
		t.Fatalf("expected browsing=false after moving from line 2 to line 1")
	}

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "latest prompt" {
		t.Fatalf("Up from line 1 of live draft = %q, want %q", got, "latest prompt")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "alpha\nbeta" {
		t.Fatalf("Down should restore multiline draft, got %q", got)
	}

	// When slash-command autocomplete is actively open, Up/Down must control
	// autocomplete selection rather than replacing the input with prompt history.
	app.clearComposerInput()
	tt.Frame()
	app.composerCtrl.Focus()
	tt.Type("/")
	tt.Frame()
	if !app.isComposerAutocompleteOpen() {
		t.Fatalf("expected slash autocomplete open after typing '/'")
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "/" {
		t.Fatalf("Up while autocomplete is open must not recall prompt history, got %q", got)
	}

	assertZeroReactiveHygiene(t, tt, "composer-prompt-history-precedence")
}

func TestComposerPromptHistoryVimInsertMode(t *testing.T) {
	app, tt, _, _ := newComposerHistoryTestApp(t, true)
	if app.vim.Context() != vim.CtxComposer || app.vim.Mode() != vim.ModeInsert {
		t.Fatalf("expected CtxComposer + ModeInsert, got ctx=%v mode=%v", app.vim.Context(), app.vim.Mode())
	}

	tt.Type("vim draft")
	tt.Frame()

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "latest prompt" {
		t.Fatalf("Vim Insert Up = %q, want %q", got, "latest prompt")
	}

	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "vim draft" {
		t.Fatalf("Vim Insert Down = %q, want %q", got, "vim draft")
	}

	// Editing a recalled prompt resets history browsing so Down won't wipe edits.
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Type(" edited")
	tt.Frame()
	if app.composerPromptHistory.IsBrowsing() {
		t.Fatalf("typing into a recalled prompt must exit history browsing")
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := app.composerCtrl.buf.Text(); got != "latest prompt edited" {
		t.Fatalf("Down after editing recalled prompt must keep edits, got %q", got)
	}

	assertZeroReactiveHygiene(t, tt, "composer-prompt-history-vim-insert")
}
