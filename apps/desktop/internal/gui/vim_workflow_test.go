package gui_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/config"
	"github.com/xinghe98/skein/internal/vim"
)

func TestVimWorkflowPrimaryBufferTimelineNavigationYankVisualAndSearch(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	// Use compact height so multi-message timeline has vertical scroll range (MaxY > 0).
	tt := ui.NewTester(app.View, 1380, 620)

	// 1. Initial startup state is ModeNormal + CtxTimeline with InputMethodEnabled() == false.
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected startup state NORMAL/CtxTimeline, got mode=%s ctx=%s", app.Vim().Mode(), app.Vim().Context())
	}
	if app.Vim().InputMethodEnabled() {
		t.Fatal("expected InputMethodEnabled() == false on startup")
	}
	if active, noIME := tt.TextInputActive(); !active || !noIME {
		t.Fatalf("expected OS text input active with NoInputMethod=true, got active=%v noIME=%v", active, noIME)
	}

	// Add 2 extra prompt+reply pairs so we have 6 messages total (indices 0..5),
	// 2 distinct fenced code blocks (msg 1 and msg 3), and scrollable overflow.
	for _, prompt := range []string{
		"Inspect handshake replay cursor and Ed25519 verification.",
		"Summarize frame budget and strict package isolation.",
	} {
		tt.Type("i")
		tt.Type(prompt)
		tt.Key(0, ui.KeyEnter)
	}
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected NORMAL/CtxTimeline after submitting seed prompts, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 2. gg / G / 2G / [[ / ]] message stepping, j/k, <C-d>/<C-u>, <C-f>/<C-b>, zz/zt/zb.
	tt.Type("gg")
	if app.FocusedMessageIndex() != 0 || app.TimelineScrollY() != 0 {
		t.Fatalf("expected gg to jump to msg 0 and scrollY=0, got idx=%d y=%v",
			app.FocusedMessageIndex(), app.TimelineScrollY())
	}

	tt.Type("G")
	if app.FocusedMessageIndex() != 5 {
		t.Fatalf("expected G to focus last message (idx=5), got %d", app.FocusedMessageIndex())
	}

	tt.Type("2G")
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("expected 2G to focus 2nd message (idx=1), got %d", app.FocusedMessageIndex())
	}

	tt.Type("]]")
	if app.FocusedMessageIndex() != 2 {
		t.Fatalf("expected ]] to step to msg 2, got %d", app.FocusedMessageIndex())
	}
	tt.Type("[[")
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("expected [[ to step back to msg 1, got %d", app.FocusedMessageIndex())
	}

	// Viewport alignment commands zz / zt / zb keep focused message and modal context intact.
	for _, alignCmd := range []string{"zt", "zz", "zb"} {
		tt.Type(alignCmd)
		if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline || app.FocusedMessageIndex() != 1 {
			t.Fatalf("%s altered modal state unexpectedly: mode=%s ctx=%s idx=%d",
				alignCmd, app.Vim().Mode(), app.Vim().Context(), app.FocusedMessageIndex())
		}
	}

	// Scroll motions from top: j/k, <C-d>/<C-u>, <C-f>/<C-b>.
	tt.Type("gg")
	y0 := app.TimelineScrollY()
	tt.Type("j")
	yAfterJ := app.TimelineScrollY()
	if yAfterJ <= y0 {
		t.Fatalf("expected 'j' from top to scroll down: before=%v after=%v", y0, yAfterJ)
	}
	tt.Type("k")
	if app.TimelineScrollY() >= yAfterJ {
		t.Fatalf("expected 'k' to scroll up: before=%v after=%v", yAfterJ, app.TimelineScrollY())
	}

	tt.Key(ui.Ctrl, ui.KeyD)
	yHalfDown := app.TimelineScrollY()
	if yHalfDown <= 0 {
		t.Fatalf("expected <C-d> to scroll half-page down, got y=%v", yHalfDown)
	}
	tt.Key(ui.Ctrl, ui.KeyU)
	if app.TimelineScrollY() >= yHalfDown {
		t.Fatalf("expected <C-u> to scroll half-page up, before=%v after=%v", yHalfDown, app.TimelineScrollY())
	}

	tt.Key(ui.Ctrl, ui.KeyF)
	yPageDown := app.TimelineScrollY()
	if yPageDown <= 0 {
		t.Fatalf("expected <C-f> to scroll page down, got y=%v", yPageDown)
	}
	tt.Key(ui.Ctrl, ui.KeyB)
	if app.TimelineScrollY() >= yPageDown {
		t.Fatalf("expected <C-b> to scroll page up, before=%v after=%v", yPageDown, app.TimelineScrollY())
	}

	// 3. ]c / [c fenced code block stepping + yc pure code yank + yy full markdown yank.
	tt.Type("gg")
	tt.Type("]c")
	if app.FocusedMessageIndex() != 1 || !tt.HasText("Code #1 · yc copy") {
		t.Fatalf("expected ]c from msg 0 to focus code block in msg 1; idx=%d texts=%v",
			app.FocusedMessageIndex(), tt.Texts())
	}
	tt.Type("yc")
	code1 := tt.Clipboard()
	if !strings.Contains(code1, "func verifyPinnedCert(expected string)") || strings.Contains(code1, "```") {
		t.Fatalf("expected yc to copy pure Go code without fences, got %q", code1)
	}

	tt.Type("]c")
	if app.FocusedMessageIndex() != 3 {
		t.Fatalf("expected second ]c to jump to fenced code block in msg 3, got idx=%d", app.FocusedMessageIndex())
	}
	tt.Type("yc")
	code2 := tt.Clipboard()
	if !strings.Contains(code2, "protocol.NewResponse(req.ID, handshake)") || strings.Contains(code2, "```") {
		t.Fatalf("expected yc on msg 3 to copy pure code without fences, got %q", code2)
	}

	tt.Type("[c")
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("expected [c to step back to code block in msg 1, got idx=%d", app.FocusedMessageIndex())
	}

	// yy yanks full markdown WITH triple-backtick fences.
	tt.Type("yy")
	fullMd := tt.Clipboard()
	if !strings.Contains(fullMd, "```go") || !strings.Contains(fullMd, "Completed self-signed **Ed25519**") {
		t.Fatalf("expected yy on msg 1 to copy full markdown including fences, got %q", fullMd)
	}

	// 4. Hybrid in-place v and V Visual selection on focused message.
	tt.Type("gg") // Focus msg 0: "Add Ed25519 SHA-256 certificate fingerprint pinning and SSH keepalive loop with zero cloud relay."
	tt.Type("yy")
	origMsg0 := tt.Clipboard()

	tt.Type("v")
	if !app.IsTimelineVisualActive() || app.Vim().Mode() != vim.ModeVisual || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected v to activate read-only Timeline Visual mode, active=%v mode=%s ctx=%s",
			app.IsTimelineVisualActive(), app.Vim().Mode(), app.Vim().Context())
	}

	// Move to second word ("Ed25519"), select inner word ("iw"), test mutation keys d/c/x are blocked, then y copies.
	tt.Type("w")
	tt.Type("iw")
	tt.Type("d")
	tt.Type("c")
	tt.Type("x")
	if !app.IsTimelineVisualActive() || app.Vim().Mode() != vim.ModeVisual {
		t.Fatalf("expected d/c/x to be ignored in read-only Timeline Visual mode, active=%v mode=%s",
			app.IsTimelineVisualActive(), app.Vim().Mode())
	}
	tt.Type("y")
	if got := tt.Clipboard(); got != "Ed25519" {
		t.Fatalf("expected visual w+iw+y to copy %q, got %q", "Ed25519", got)
	}
	if app.IsTimelineVisualActive() || app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected y in Timeline Visual to return to rich Markdown NORMAL/CtxTimeline, active=%v mode=%s ctx=%s",
			app.IsTimelineVisualActive(), app.Vim().Mode(), app.Vim().Context())
	}

	// Test V (linewise visual) + $ motion + y on multi-line msg 1, and <Esc> cancel + content immutability.
	tt.Type("]]") // msg 1
	tt.Type("V")
	if !app.IsTimelineVisualActive() || app.Vim().Mode() != vim.ModeVisual {
		t.Fatalf("expected V to enter linewise Timeline Visual mode, active=%v mode=%s",
			app.IsTimelineVisualActive(), app.Vim().Mode())
	}
	tt.Type("$")
	tt.Type("y")
	wantFirstLine := "Completed self-signed **Ed25519** fingerprint pinning and SSH tunnel keepalive:\n"
	if got := tt.Clipboard(); got != wantFirstLine {
		t.Fatalf("expected V+y on msg 1 to copy first line %q, got %q", wantFirstLine, got)
	}
	if app.IsTimelineVisualActive() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatal("expected V+y to exit Timeline Visual back to ModeNormal")
	}

	tt.Type("gg") // back to msg 0
	tt.Type("v")
	tt.Type("$")
	tt.Key(0, ui.KeyEscape)
	if app.IsTimelineVisualActive() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected <Esc> to cancel Timeline Visual cleanly, active=%v mode=%s",
			app.IsTimelineVisualActive(), app.Vim().Mode())
	}
	tt.Type("yy")
	if got := tt.Clipboard(); got != origMsg0 {
		t.Fatalf("read-only Timeline message mutated after d/c/x: got %q, want %q", got, origMsg0)
	}

	// 5. / and ? Timeline search bar, live incremental jump, <Enter> confirm, n/N wrap-around, <Esc> cancel.
	tt.Type("gg")
	tt.Type("/")
	if !app.IsTimelineSearchOpen() || app.Vim().Mode() != vim.ModeCommand || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected '/' to open Timeline search in ModeCommand/CtxTimeline, open=%v mode=%s ctx=%s",
			app.IsTimelineSearchOpen(), app.Vim().Mode(), app.Vim().Context())
	}
	// Live incremental jump to msg 5 ("### Frame Budget" is uniquely in canned reply at msg 5).
	tt.Type("### Frame Budget")
	if app.FocusedMessageIndex() != 5 {
		t.Fatalf("expected live incremental search for '### Frame Budget' to jump to msg 5, got %d", app.FocusedMessageIndex())
	}
	// <Esc> cancels active search and returns to ModeNormal.
	tt.Key(0, ui.KeyEscape)
	if app.IsTimelineSearchOpen() || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected <Esc> to cancel Timeline search, open=%v mode=%s",
			app.IsTimelineSearchOpen(), app.Vim().Mode())
	}

	// Multi-match search ("Ed25519" matches msg 0, msg 1, msg 2) + <Enter> confirm + n/N wrap-around.
	tt.Type("gg")
	tt.Type("/")
	tt.Type("Ed25519")
	tt.Key(0, ui.KeyEnter)
	if app.IsTimelineSearchOpen() || app.Vim().Mode() != vim.ModeNormal || app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected <Enter> on /Ed25519 from gg to confirm at msg 0, open=%v mode=%s idx=%d",
			app.IsTimelineSearchOpen(), app.Vim().Mode(), app.FocusedMessageIndex())
	}
	tt.Type("n")
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("expected first 'n' to step to msg 1, got %d", app.FocusedMessageIndex())
	}
	tt.Type("n")
	if app.FocusedMessageIndex() != 2 {
		t.Fatalf("expected second 'n' to step to msg 2, got %d", app.FocusedMessageIndex())
	}
	tt.Type("n")
	if app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected third 'n' to wrap around to msg 0, got %d", app.FocusedMessageIndex())
	}
	tt.Type("N")
	if app.FocusedMessageIndex() != 2 {
		t.Fatalf("expected 'N' from msg 0 to wrap backward to msg 2, got %d", app.FocusedMessageIndex())
	}

	// Backward '?' search from bottom.
	tt.Type("G")
	tt.Type("?")
	if !app.IsTimelineSearchOpen() || app.Vim().Mode() != vim.ModeCommand {
		t.Fatalf("expected '?' to open backward Timeline search, open=%v mode=%s",
			app.IsTimelineSearchOpen(), app.Vim().Mode())
	}
	tt.Type("keepalive")
	tt.Key(0, ui.KeyEnter)
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("expected ?keepalive from G to match msg 1 first going backward, got %d", app.FocusedMessageIndex())
	}
	tt.Type("n") // next in backward search steps to msg 0
	if app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected 'n' in '?' search to step backward to msg 0, got %d", app.FocusedMessageIndex())
	}
	tt.Type("N") // reverse in backward search steps forward to msg 1
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("expected 'N' in '?' search to step forward to msg 1, got %d", app.FocusedMessageIndex())
	}
}

func TestVimWorkflowModalComposerEditingStrictEscAndSplitNavigation(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Pressing i, a, I, A, o, O in CtxTimeline enters (ModeInsert, CtxComposer).
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected 'i' in CtxTimeline to enter INSERT/CtxComposer, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("seed")
	tt.Key(0, ui.KeyEscape) // -> (ModeNormal, CtxComposer)
	tt.Type(" k")           // -> (ModeNormal, CtxTimeline)

	for _, tc := range []struct {
		key      string
		wantText string
		wantCur  int
	}{
		{key: "I", wantText: "seed", wantCur: 0},
		{key: "A", wantText: "seed", wantCur: 4},
		{key: "a", wantText: "seed", wantCur: 4},
		{key: "o", wantText: "seed\n", wantCur: 5},
		{key: "O", wantText: "\nseed", wantCur: 0},
	} {
		if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
			t.Fatalf("precondition failed before %q: got %s/%s", tc.key, app.Vim().Mode(), app.Vim().Context())
		}
		tt.Type(tc.key)
		if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
			t.Fatalf("%q from CtxTimeline must enter INSERT/CtxComposer, got %s/%s",
				tc.key, app.Vim().Mode(), app.Vim().Context())
		}
		if app.ComposerDraft() != tc.wantText || app.ComposerCursor() != tc.wantCur {
			t.Fatalf("after %q: got draft=%q cursor=%d, want draft=%q cursor=%d",
				tc.key, app.ComposerDraft(), app.ComposerCursor(), tc.wantText, tc.wantCur)
		}
		tt.Key(0, ui.KeyEscape)
		if tc.key == "o" || tc.key == "O" {
			tt.Type("u") // restore "seed"
		}
		tt.Type(" k")
	}

	// Reset composer draft cleanly and test typing -> single <Esc> -> (ModeNormal, CtxComposer).
	tt.Type(" j")
	tt.Type("dd")
	tt.Type(" k")

	tt.Type("i")
	tt.Type("alpha beta gamma")
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer || app.Vim().InputMethodEnabled() {
		t.Fatalf("single <Esc> from Composer INSERT must transition to (ModeNormal, CtxComposer) with IME off, got mode=%s ctx=%s ime=%v",
			app.Vim().Mode(), app.Vim().Context(), app.Vim().InputMethodEnabled())
	}

	// 2. Full Vim buffer editing in Composer NORMAL: 0, $, b, w, ciw, ., u, <C-r>, yy+p, dd, v+motion+d.
	tt.Type("0")
	if app.ComposerCursor() != 0 {
		t.Fatalf("expected '0' to move cursor to 0, got %d", app.ComposerCursor())
	}
	tt.Type("$")
	if app.ComposerCursor() != len("alpha beta gamma")-1 {
		t.Fatalf("expected '$' to move cursor to %d, got %d", len("alpha beta gamma")-1, app.ComposerCursor())
	}
	tt.Type("b") // -> "gamma" (11)
	tt.Type("b") // -> "beta" (6)
	if app.ComposerCursor() != 6 {
		t.Fatalf("expected 'bb' from end to land at byte 6 ('beta'), got %d", app.ComposerCursor())
	}
	tt.Type("w") // -> "gamma" (11)
	if app.ComposerCursor() != 11 {
		t.Fatalf("expected 'w' to advance to byte 11 ('gamma'), got %d", app.ComposerCursor())
	}
	tt.Type("b") // -> "beta" (6)

	// ciw + "BETA" + <Esc>
	tt.Type("ciw")
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected ciw to enter Composer INSERT, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("BETA")
	tt.Key(0, ui.KeyEscape)
	if app.ComposerDraft() != "alpha BETA gamma" || app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("after ciw+BETA+<Esc>: draft=%q mode=%s", app.ComposerDraft(), app.Vim().Mode())
	}

	// Dot repeat '.' on "gamma"
	tt.Type("w")
	tt.Type(".")
	if app.ComposerDraft() != "alpha BETA BETA" {
		t.Fatalf("expected '.' repeat to produce %q, got %q", "alpha BETA BETA", app.ComposerDraft())
	}

	// Undo 'u' and Redo '<C-r>'
	tt.Type("u")
	if app.ComposerDraft() != "alpha BETA gamma" {
		t.Fatalf("expected 'u' undo to restore %q, got %q", "alpha BETA gamma", app.ComposerDraft())
	}
	tt.Key(ui.Ctrl, ui.KeyR)
	if app.ComposerDraft() != "alpha BETA BETA" {
		t.Fatalf("expected <C-r> redo to restore %q, got %q", "alpha BETA BETA", app.ComposerDraft())
	}
	tt.Type("u") // back to "alpha BETA gamma"

	// yy + p + dd
	tt.Type("yy")
	tt.Type("p")
	if app.ComposerDraft() != "alpha BETA gamma\nalpha BETA gamma" {
		t.Fatalf("expected yy+p to duplicate line, got %q", app.ComposerDraft())
	}
	tt.Type("dd")
	if app.ComposerDraft() != "alpha BETA gamma" {
		t.Fatalf("expected dd to delete duplicated line, got %q", app.ComposerDraft())
	}

	// Visual selection + motion + delete (0 -> v -> w -> d deletes "alpha ")
	tt.Type("0")
	tt.Type("v")
	if app.Vim().Mode() != vim.ModeVisual || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected 'v' in Composer NORMAL to enter VISUAL/CtxComposer, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("e")
	tt.Type("d")
	if app.ComposerDraft() != " BETA gamma" || app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected v+e+d to leave %q in NORMAL/CtxComposer, got draft=%q mode=%s ctx=%s",
			" BETA gamma", app.ComposerDraft(), app.Vim().Mode(), app.Vim().Context())
	}

	// 3. Hard Invariant A1: Pressing <Esc> 3 times in a row in (ModeNormal, CtxComposer)
	// ALWAYS stays in (ModeNormal, CtxComposer) and NEVER jumps back to CtxTimeline!
	for i := 1; i <= 3; i++ {
		tt.Key(0, ui.KeyEscape)
		if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
			t.Fatalf("Hard Invariant A1 violated on <Esc> #%d: got mode=%s ctx=%s, want NORMAL/composer",
				i, app.Vim().Mode(), app.Vim().Context())
		}
	}

	// 4. Split navigation between Composer NORMAL and Timeline NORMAL (<Leader>k/j, <C-w>k/j, <C-w>p, <C-w>w, colemak-neui).
	tt.Type(" k")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Leader>k to focus Timeline NORMAL, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type(" j")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected <Leader>j to focus Composer NORMAL, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Type("k")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <C-w>k to focus Timeline NORMAL, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Type("j")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected <C-w>j to focus Composer NORMAL, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}

	// <C-w>p toggles between active and previous workspace pane.
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Type("p")
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <C-w>p to return to CtxTimeline, got %s", app.Vim().Context())
	}
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Type("p")
	if app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected second <C-w>p to return to CtxComposer, got %s", app.Vim().Context())
	}

	// Open right panel so <C-w>w cycles across all 4 visible panes (Composer -> Diff -> Sidebar -> Timeline -> Composer).
	if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
		t.Fatalf("open right panel for 4-pane cycle: %v", err)
	}
	tt.Frame()
	for _, wantCtx := range []vim.Context{vim.CtxDiff, vim.CtxSidebar, vim.CtxTimeline, vim.CtxComposer} {
		tt.Key(ui.Ctrl, ui.KeyW)
		tt.Type("w")
		if app.Vim().Context() != wantCtx {
			t.Fatalf("expected <C-w>w to cycle to %s, got %s", wantCtx, app.Vim().Context())
		}
	}

	// Colemak-NEUI split navigation: <Leader>u / <C-w>u up to Timeline, <Leader>e / <C-w>e down to Composer.
	app.Vim().SetPreset(vim.PresetColemakNEUI)
	tt.Frame()
	tt.Type(" u")
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("colemak <Leader>u must focus CtxTimeline, got %s", app.Vim().Context())
	}
	tt.Type(" e")
	if app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("colemak <Leader>e must focus CtxComposer, got %s", app.Vim().Context())
	}
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Type("u")
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("colemak <C-w>u must focus CtxTimeline, got %s", app.Vim().Context())
	}
	tt.Key(ui.Ctrl, ui.KeyW)
	tt.Type("e")
	if app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("colemak <C-w>e must focus CtxComposer, got %s", app.Vim().Context())
	}
	app.Vim().SetPreset(vim.PresetQwertyHJKL)
	tt.Frame()

	// 5. Hard Invariant A3: <Enter> on empty composer does NOT submit or jump focus;
	// <Enter> on non-empty composer submits, clears draft, and obeys submit_focus ("timeline" vs "composer").
	tt.Type("dd")
	if app.ComposerDraft() != "" {
		t.Fatalf("expected empty composer after dd, got %q", app.ComposerDraft())
	}
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("Hard Invariant A3 violated: <Enter> on empty Composer NORMAL jumped to %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("i")
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("Hard Invariant A3 violated: <Enter> on empty Composer INSERT jumped to %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// Ensure tall viewport so all submitted user bubbles and canned replies remain in viewport without virtualized clipping.
	tt.Resize(1380, 1800)
	tt.Frame()

	// Default submit_focus = "timeline": from Composer INSERT -> (ModeNormal, CtxTimeline)
	tt.Type("Submit from insert to timeline")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Submit from insert to timeline") || app.ComposerDraft() != "" ||
		app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Enter> from INSERT (submit_focus=timeline) to clear draft & focus Timeline NORMAL, draft=%q mode=%s ctx=%s",
			app.ComposerDraft(), app.Vim().Mode(), app.Vim().Context())
	}

	// Default submit_focus = "timeline": from Composer NORMAL -> (ModeNormal, CtxTimeline)
	tt.Type("i")
	tt.Type("Submit from normal to timeline")
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Submit from normal to timeline") || app.ComposerDraft() != "" ||
		app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Enter> from NORMAL (submit_focus=timeline) to clear draft & focus Timeline NORMAL, draft=%q mode=%s ctx=%s",
			app.ComposerDraft(), app.Vim().Mode(), app.Vim().Context())
	}

	// Switch submit_focus = "composer" via Settings -> Shortcuts & Input -> "Stay in Composer".
	tt.Key(ui.Cmd, ui.KeyComma)
	if err := tt.Click("Shortcuts & Input"); err != nil {
		t.Fatalf("click Shortcuts & Input: %v", err)
	}
	if err := tt.Click("Stay in Composer"); err != nil {
		t.Fatalf("click Stay in Composer: %v", err)
	}
	tt.Key(0, ui.KeyEscape)

	// With submit_focus = "composer": submitting from Composer INSERT stays in (ModeInsert, CtxComposer)
	tt.Type("i")
	tt.Type("Submit keeping insert focus")
	tt.Key(0, ui.KeyEnter)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Submit keeping insert focus") || app.ComposerDraft() != "" ||
		app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected <Enter> from INSERT (submit_focus=composer) to remain in INSERT/CtxComposer, draft=%q mode=%s ctx=%s",
			app.ComposerDraft(), app.Vim().Mode(), app.Vim().Context())
	}

	// Submitting from Composer NORMAL stays in (ModeNormal, CtxComposer)
	tt.Type("Submit keeping normal focus")
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Submit keeping normal focus") || app.ComposerDraft() != "" ||
		app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected <Enter> from NORMAL (submit_focus=composer) to remain in NORMAL/CtxComposer, draft=%q mode=%s ctx=%s",
			app.ComposerDraft(), app.Vim().Mode(), app.Vim().Context())
	}
}

func TestVimWorkflowInsertMultiKeyJKAndTimeoutLiteralDrain(t *testing.T) {
	homeDir := t.TempDir()
	kmPath := filepath.Join(homeDir, "keymap.toml")
	keymapTOML := `
timeoutlen_ms = 500

[[bind]]
mode = "i"
context = "composer"
keys = "jk"
rhs = "<Esc>"
`
	if err := os.WriteFile(kmPath, []byte(keymapTOML), 0o600); err != nil {
		t.Fatalf("write keymap.toml: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	if diags := app.Diagnostics(); len(diags) != 0 {
		t.Fatalf("expected 0 diagnostics for jk keymap.toml, got %+v", diags)
	}

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. Typing "jk" fast exits Composer INSERT -> Composer NORMAL without leaving "j" or "jk" in ComposerDraft().
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected INSERT/CtxComposer, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("jk")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected 'jk' to exit to NORMAL/CtxComposer, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	if app.ComposerDraft() != "" {
		t.Fatalf("expected 'jk' to leave empty draft, got %q", app.ComposerDraft())
	}

	// 2. Typing "java" (both chunked and key-by-key) drains "ja" + "va" so ComposerDraft() == "java" in ModeInsert.
	tt.Type("i")
	tt.Type("j")
	if app.Vim().PendingSeq() != "j" || app.ComposerDraft() != "" {
		t.Fatalf("expected 'j' to be held pending with empty draft, pending=%q draft=%q",
			app.Vim().PendingSeq(), app.ComposerDraft())
	}
	tt.Type("a")
	tt.Type("v")
	tt.Type("a")
	if app.Vim().Mode() != vim.ModeInsert || app.ComposerDraft() != "java" {
		t.Fatalf("expected 'java' to stay in ModeInsert with draft=%q, got mode=%s draft=%q",
			"java", app.Vim().Mode(), app.ComposerDraft())
	}

	// Exit via "jk" after existing text -> preserves "java" without appending "j" or "jk".
	tt.Type("jk")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer || app.ComposerDraft() != "java" {
		t.Fatalf("expected 'jk' after 'java' to leave draft=%q in NORMAL/CtxComposer, got draft=%q mode=%s ctx=%s",
			"java", app.ComposerDraft(), app.Vim().Mode(), app.Vim().Context())
	}

	// 3. Typing "j" alone holds pending "j", and FlushVimTimeoutForTest flushes literal "j" into ComposerDraft().
	tt.Type("dd")
	tt.Type("i")
	tt.Type("j")
	if app.Vim().PendingSeq() != "j" || app.ComposerDraft() != "" {
		t.Fatalf("expected pending 'j' before timeout, pending=%q draft=%q", app.Vim().PendingSeq(), app.ComposerDraft())
	}
	tt.Advance(2 * time.Second)
	app.FlushVimTimeoutForTest(time.Time{})
	tt.Frame()
	if app.Vim().PendingSeq() != "" || app.Vim().Mode() != vim.ModeInsert || app.ComposerDraft() != "j" {
		t.Fatalf("expected timeout flush to insert literal 'j' in ModeInsert, pending=%q mode=%s draft=%q",
			app.Vim().PendingSeq(), app.Vim().Mode(), app.ComposerDraft())
	}
}

func TestVimWorkflowCrossPlatformCtrlVsCmdAndMatchPhysicalScanCache(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	// Compact height first so <C-f> / <C-b> scroll Timeline.
	tt := ui.NewTester(app.View, 1380, 620)
	for _, p := range []string{"Scroll seed one", "Scroll seed two"} {
		tt.Type("i")
		tt.Type(p)
		tt.Key(0, ui.KeyEnter)
	}

	// 1. <C-b> in Timeline NORMAL scrolls Timeline page up and does NOT toggle sidebar.
	tt.Type("gg")
	tt.Key(ui.Ctrl, ui.KeyF)
	scrolledDown := app.TimelineScrollY()
	if scrolledDown <= 0 {
		t.Fatalf("expected <C-f> to scroll timeline down, got y=%v", scrolledDown)
	}
	tt.Key(ui.Ctrl, ui.KeyB)
	if app.TimelineScrollY() >= scrolledDown {
		t.Fatalf("expected <C-b> to scroll timeline up (not hijacked by <Cmd-b>), before=%v after=%v",
			scrolledDown, app.TimelineScrollY())
	}
	if !tt.HasText("Search threads & files…") {
		t.Fatal("<C-b> in Timeline NORMAL must NOT collapse the sidebar")
	}

	// 2. <C-j> in Composer INSERT inserts "\n" and does NOT toggle terminal.
	tt.Type("i")
	tt.Type("line1")
	tt.Key(ui.Ctrl, ui.KeyJ)
	tt.Type("line2")
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("<C-j> in Composer INSERT must NOT toggle terminal, got mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	if app.ComposerDraft() != "line1\nline2" {
		t.Fatalf("expected <C-j> to insert newline into draft, got %q", app.ComposerDraft())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("dd")
	tt.Type(" k")

	// 3. tt.Key(ui.Cmd, ui.KeyP) opens Quick Picker cleanly.
	tt.Key(ui.Cmd, ui.KeyP)
	if app.Vim().Mode() != vim.ModePicker || !tt.HasText("Quick Picker") {
		t.Fatalf("expected <Cmd-p> to open Quick Picker, mode=%s texts=%v", app.Vim().Mode(), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// 4. MatchPhysical scan-code cache vs MatchLogical:
	// Resize tall so all 6 messages fit without scroll overflow (moveNav steps FocusedMessageIndex directly).
	tt.Resize(1380, 2200)
	tt.Frame()
	tt.Type("2G") // Focus message index 1 (out of 0..5)
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("expected 2G to focus msg 1, got %d", app.FocusedMessageIndex())
	}

	// Simulate OS Colemak remapping physical KeyK to logical 'e':
	// Case A: MatchPhysical + qwerty-hjkl -> physical KeyK executes 'k' (nav.up: 1 -> 0).
	app.Vim().SetPreset(vim.PresetQwertyHJKL)
	app.Vim().SetMatchMode(vim.MatchPhysical)
	tt.Frame()

	tt.CodeDown(0, ui.CodeKeyK)
	tt.Type("e")
	tt.CodeUp(0, ui.CodeKeyK)
	if app.FocusedMessageIndex() != 0 {
		t.Fatalf("MatchPhysical + qwerty-hjkl: expected physical CodeKeyK with logical 'e' to execute 'k' (nav.up -> 0), got idx=%d",
			app.FocusedMessageIndex())
	}

	// Case B: MatchLogical + colemak-neui -> logical 'e' executes 'e' (nav.down: 0 -> 1).
	app.Vim().SetPreset(vim.PresetColemakNEUI)
	app.Vim().SetMatchMode(vim.MatchLogical)
	tt.Frame()

	tt.CodeDown(0, ui.CodeKeyK)
	tt.Type("e")
	tt.CodeUp(0, ui.CodeKeyK)
	if app.FocusedMessageIndex() != 1 {
		t.Fatalf("MatchLogical + colemak-neui: expected logical 'e' on physical CodeKeyK to execute 'e' (nav.down -> 1), got idx=%d",
			app.FocusedMessageIndex())
	}
}

func TestVimWorkflowSecondaryPanesApprovalsSettingsInspectorLuaAndPTYEscape(t *testing.T) {
	homeDir := t.TempDir()
	cfgPath := filepath.Join(homeDir, "config.toml")
	kmPath := filepath.Join(homeDir, "keymap.toml")
	initLuaPath := filepath.Join(homeDir, "init.lua")

	if err := os.WriteFile(cfgPath, []byte(`
language = "en-US"
preset = "qwerty-hjkl"
match_mode = "logical"
submit_focus = "timeline"
`), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	if err := os.WriteFile(kmPath, []byte(`
preset = "qwerty-hjkl"
match_mode = "logical"
`), 0o600); err != nil {
		t.Fatalf("write keymap.toml: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. CtxSidebar: <Leader>h focuses Sidebar, za folds/unfolds project (skipping folded threads on j/k),
	// '/' focuses search, 'r' starts inline thread rename, <Leader>l returns to CtxTimeline.
	tt.Type(" h")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxSidebar {
		t.Fatalf("expected <Leader>h to focus Sidebar NORMAL, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	// Active thread is "SSH keepalive & Ed25519 pinning" in "api-srv" (middle project).
	// Test za fold + immediate za unfold on "api-srv", then fold "skein" and verify j/k skips folded threads.
	tt.Type("za")
	if !tt.HasText("▸ api-srv") {
		t.Fatalf("expected 'za' to fold active project api-srv; texts=%v", tt.Texts())
	}
	tt.Type("za")
	if tt.HasText("▸ api-srv") || !tt.HasText("api-srv") {
		t.Fatalf("expected second 'za' to unfold api-srv; texts=%v", tt.Texts())
	}

	// Fold middle project "api-srv", verify j/k traverses skein <-> trainer skipping folded api-srv.
	tt.Type("za")
	if !tt.HasText("▸ api-srv") {
		t.Fatalf("expected 'za' to fold api-srv again; texts=%v", tt.Texts())
	}
	tt.Type("gg") // selects first visible thread: "MyGo D3D11 120Hz smoke check" ("skein /")
	if !tt.HasText("skein /") {
		t.Fatalf("expected gg in Sidebar to select skein thread; texts=%v", tt.Texts())
	}
	tt.Type("j") // must jump directly to "Antigravity ACP stdio adapter" ("trainer /"), skipping folded api-srv!
	if !tt.HasText("trainer /") {
		t.Fatalf("expected 'j' to skip folded api-srv and select trainer thread; texts=%v", tt.Texts())
	}
	tt.Type("k") // back to "skein /"
	if !tt.HasText("skein /") {
		t.Fatalf("expected 'k' to return to skein thread; texts=%v", tt.Texts())
	}

	// Sidebar '/' search bypasses collapsed state when query != "" and selects SSH thread!
	tt.Type("/")
	if app.Vim().Mode() != vim.ModePicker || app.Vim().Context() != vim.CtxSidebar {
		t.Fatalf("expected '/' in CtxSidebar to enter ModePicker/CtxSidebar, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("Ed25519")
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxSidebar || !tt.HasText("api-srv /") {
		t.Fatalf("expected <Enter> in sidebar search to select api-srv thread in NORMAL/CtxSidebar, mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	// Clear sidebar search filter and unfold api-srv via 'za' so all threads stay visible.
	tt.Type("/")
	for range len("Ed25519") {
		tt.Key(0, ui.KeyBackspace)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type("za")
	if tt.HasText("▸ api-srv") || !tt.HasText("api-srv") {
		t.Fatalf("expected 'za' to unfold api-srv after selecting its thread; texts=%v", tt.Texts())
	}

	// 'r' starts inline thread rename (ModeInsert), clicking sidebar thread restores NORMAL/CtxSidebar, and <Leader>l returns to CtxTimeline.
	tt.Type("r")
	if app.Vim().Mode() != vim.ModeInsert {
		t.Fatalf("expected 'r' in CtxSidebar to enter ModeInsert for inline rename, got %s", app.Vim().Mode())
	}
	if err := tt.Click("SSH keepalive & Ed25519 pinning"); err != nil {
		t.Fatalf("refocus thread row in sidebar: %v", err)
	}
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxSidebar {
		t.Fatalf("expected clicking thread row to restore NORMAL/CtxSidebar, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type(" l")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Leader>l from CtxSidebar to return to NORMAL/CtxTimeline, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 2. CtxDiff: <Leader>l from Timeline focuses Diff, ]t/[t switches tabs, ]c/[c steps ActiveDiffHunkIndex(),
	// and gn / ga / gr operate on the active hunk.
	tt.Type(" l")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("expected <Leader>l from Timeline to focus NORMAL/CtxDiff, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	if app.RightPanelTab() != 0 || app.ActiveDiffFileIndex() != 0 || app.ActiveDiffHunkIndex() != 0 {
		t.Fatalf("unexpected initial Diff state: tab=%d file=%d hunk=%d",
			app.RightPanelTab(), app.ActiveDiffFileIndex(), app.ActiveDiffHunkIndex())
	}

	tt.Type("]t")
	if app.RightPanelTab() != 1 {
		t.Fatalf("expected ]t to switch to Files tab (1), got %d", app.RightPanelTab())
	}
	tt.Type("]t")
	if app.RightPanelTab() != 2 {
		t.Fatalf("expected second ]t to switch to Plan tab (2), got %d", app.RightPanelTab())
	}
	tt.Type("[t")
	tt.Type("[t")
	if app.RightPanelTab() != 0 {
		t.Fatalf("expected [t twice to return to Diff tab (0), got %d", app.RightPanelTab())
	}

	// Multi-hunk file (ssh.go has 4 hunks: Hunk 1/4 .. Hunk 4/4).
	if !tt.HasText("Hunk 1/4") {
		t.Fatalf("expected initial Hunk 1/4 indicator; texts=%v", tt.Texts())
	}
	tt.Type("]c")
	if app.ActiveDiffHunkIndex() != 1 || !tt.HasText("Hunk 2/4") {
		t.Fatalf("expected ]c to step to hunk index 1 (Hunk 2/4), got idx=%d", app.ActiveDiffHunkIndex())
	}
	tt.Type("]c")
	if app.ActiveDiffHunkIndex() != 2 || !tt.HasText("Hunk 3/4") {
		t.Fatalf("expected second ]c to step to hunk index 2 (Hunk 3/4), got idx=%d", app.ActiveDiffHunkIndex())
	}
	tt.Type("[c")
	if app.ActiveDiffHunkIndex() != 1 || !tt.HasText("Hunk 2/4") {
		t.Fatalf("expected [c to step back to hunk index 1 (Hunk 2/4), got idx=%d", app.ActiveDiffHunkIndex())
	}

	// 'gn' opens inline review note on active hunk 1 (not line 1), submits via <Enter>, returns to CtxDiff.
	tt.Type("gn")
	if app.Vim().Mode() != vim.ModeDiffNote || app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("expected 'gn' to enter ModeDiffNote/CtxDiff, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("Check dialWithTimeout error path")
	tt.Key(0, ui.KeyEnter)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxDiff || !tt.HasText("Check dialWithTimeout error path") {
		t.Fatalf("expected <Enter> in gn note to submit to timeline & restore NORMAL/CtxDiff, mode=%s ctx=%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 'ga' (apply/keep active hunk) and 'gr' (revert active hunk) operate on active hunk in-place (4 -> 3 -> 2 hunks).
	tt.Type("ga")
	if !tt.HasText("Hunk 2/3") {
		t.Fatalf("expected 'ga' on hunk 1 to accept hunk (reducing 4 -> 3 hunks); texts=%v", tt.Texts())
	}
	tt.Type("gr")
	if !tt.HasText("Hunk 2/2") {
		t.Fatalf("expected 'gr' on hunk 1 to revert hunk (reducing 3 -> 2 hunks); texts=%v", tt.Texts())
	}

	// Return to CtxTimeline via <Leader>h.
	tt.Type(" h")
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Leader>h from CtxDiff to return to CtxTimeline, got %s", app.Vim().Context())
	}

	// 3. CtxApproval: bare 'y' in CtxTimeline does NOT approve; <Leader>ap focuses CtxApproval where 'y' approves -> CtxTimeline.
	if !tt.HasText("Approve [y]") {
		t.Fatal("precondition: expected pending approval banner visible")
	}
	tt.Type("y")
	tt.Key(0, ui.KeyEscape)
	if !tt.HasText("Approve [y]") {
		t.Fatal("bare 'y' in CtxTimeline must NEVER resolve pending approval")
	}
	tt.Type(" ap")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxApproval {
		t.Fatalf("expected <Leader>ap to focus NORMAL/CtxApproval, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("y")
	if tt.HasText("Approve [y]") {
		t.Fatal("expected 'y' inside CtxApproval to approve pending request")
	}
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected approving from CtxApproval to return to NORMAL/CtxTimeline, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 4. Settings & Keymap Inspector + config.toml/keymap.toml persistence + ERR_CONFIG_UNKNOWN_KEY diagnostic banner.
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() || app.Vim().Mode() != vim.ModeOverlay || app.Vim().Context() != vim.CtxOverlay {
		t.Fatalf("expected <Cmd-,> to open Settings in ModeOverlay/CtxOverlay, open=%v mode=%s ctx=%s",
			app.IsSettingsOpen(), app.Vim().Mode(), app.Vim().Context())
	}
	// Step pages via ] and [: General -> Model Roles -> Appearance -> Shortcuts & Input -> Appearance -> Shortcuts & Input.
	tt.Type("]")
	if !tt.HasText("Built-in Roles") {
		t.Fatalf("expected first ']' to step to Model Roles page; texts=%v", tt.Texts())
	}
	tt.Type("]")
	if !tt.HasText("Status Bar Style") {
		t.Fatalf("expected second ']' to step to Appearance page; texts=%v", tt.Texts())
	}
	tt.Type("]")
	if !tt.HasText("Effective Keybindings") {
		t.Fatalf("expected third ']' to step to Shortcuts & Input page; texts=%v", tt.Texts())
	}
	tt.Type("[")
	if !tt.HasText("Status Bar Style") {
		t.Fatalf("expected '[' to step back to Appearance page; texts=%v", tt.Texts())
	}
	tt.Type("]")

	// Toggle Physical match mode and Stay in Composer submit focus -> persists to config.toml and syncs keymap.toml!
	if err := tt.Click("Physical"); err != nil {
		t.Fatalf("click Physical match mode: %v", err)
	}
	if err := tt.Click("Stay in Composer"); err != nil {
		t.Fatalf("click Stay in Composer submit focus: %v", err)
	}
	if app.Vim().MatchMode() != vim.MatchPhysical {
		t.Fatalf("expected MatchPhysical active, got %s", app.Vim().MatchMode())
	}
	cfgSaved, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read saved config.toml: %v", err)
	}
	if !strings.Contains(string(cfgSaved), `match_mode = "physical"`) || !strings.Contains(string(cfgSaved), `submit_focus = "composer"`) {
		t.Fatalf("expected config.toml to persist match_mode=physical and submit_focus=composer:\n%s", string(cfgSaved))
	}
	kmSaved, err := os.ReadFile(kmPath)
	if err != nil {
		t.Fatalf("read synced keymap.toml: %v", err)
	}
	if !strings.Contains(string(kmSaved), `match_mode = "physical"`) {
		t.Fatalf("expected keymap.toml top-level match_mode synced to physical:\n%s", string(kmSaved))
	}

	// Verify ']' / '[' do NOT hijack focused text input inside Settings, and Keymap Inspector filters live bindings.
	// Scroll Settings into the Keymap Inspector section so the filter input is within the 1380×860 viewport.
	tt.Scroll(ui.Point{X: 800, Y: 430}, 0, 400)
	if err := tt.Click("Filter by key, action, or scope…"); err != nil {
		t.Fatalf("focus keymap inspector filter: %v", err)
	}
	tt.Type("]c")
	if !tt.HasText("Effective Keybindings") {
		t.Fatal("typing ']c' inside Keymap Inspector filter input must NOT step Settings pages")
	}
	if !tt.HasText("timeline.code_next") || !tt.HasText("diff.hunk_next") || tt.HasText("app.cycle_theme") {
		t.Fatalf("expected Keymap Inspector filtered to ']c' bindings; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("expected <Esc> to exit Settings")
	}

	// ERR_CONFIG_UNKNOWN_KEY in config.toml surfaces in non-modal diagnostic banner.
	badCfg := string(cfgSaved) + "\nunknown_extra_setting = true\n"
	if err := os.WriteFile(cfgPath, []byte(badCfg), 0o600); err != nil {
		t.Fatalf("write invalid config.toml: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()
	diags := app.Diagnostics()
	if len(diags) == 0 || diags[0].Code != config.DiagCodeUnknownKey {
		t.Fatalf("expected ERR_CONFIG_UNKNOWN_KEY diagnostic, got %+v", diags)
	}
	if !tt.HasText("unknown_extra_setting") || !tt.HasText("config.toml") {
		t.Fatalf("expected non-modal diagnostic banner showing unknown_extra_setting in config.toml; texts=%v", tt.Texts())
	}
	// Restore clean config.toml (logical + timeline) for subsequent Lua & PTY checks.
	cleanCfg := `
language = "en-US"
preset = "qwerty-hjkl"
match_mode = "logical"
submit_focus = "timeline"
`
	if err := os.WriteFile(cfgPath, []byte(cleanCfg), 0o600); err != nil {
		t.Fatalf("restore clean config.toml: %v", err)
	}
	if err := os.WriteFile(kmPath, []byte("preset = \"qwerty-hjkl\"\nmatch_mode = \"logical\"\n"), 0o600); err != nil {
		t.Fatalf("restore clean keymap.toml: %v", err)
	}

	// 5. Lua init.lua hot-reload: bind <Leader>zz -> notify("info", "lua:" .. workspace().context).
	luaScript := `skein.keymap.set("n", "<Leader>zz", function()
  skein.notify("info", "lua:" .. skein.state.workspace().context)
end)
`
	if err := os.WriteFile(initLuaPath, []byte(luaScript), 0o600); err != nil {
		t.Fatalf("write init.lua: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()
	if len(app.Diagnostics()) != 0 {
		t.Fatalf("expected 0 diagnostics after clean config + init.lua reload, got %+v", app.Diagnostics())
	}
	tt.Type(" zz")
	if !tt.HasText("lua:timeline") {
		t.Fatalf("expected <Space>zz Lua callback toast 'lua:timeline' to render; texts=%v", tt.Texts())
	}

	// 6. PTY <Esc>j exact byte order + <Esc><Esc> exit with zero extra 0x1b bytes.
	var (
		ptyMu   sync.Mutex
		ptySink []byte
	)
	app.SetPTYRawSinkForTest(func(b []byte) {
		ptyMu.Lock()
		ptySink = append(ptySink, b...)
		ptyMu.Unlock()
	})
	defer app.SetPTYRawSinkForTest(nil)

	tt.Type(" ot") // <Leader>ot -> toggle terminal open -> (ModeTerminal, CtxPTY)
	if app.Vim().Mode() != vim.ModeTerminal || app.Vim().Context() != vim.CtxPTY {
		t.Fatalf("expected <Leader>ot to enter ModeTerminal/CtxPTY, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}

	// Send <Esc> immediately followed by "j" (<250ms): must deliver exact "\x1bj" in order while staying in ModeTerminal.
	tt.Key(0, ui.KeyEscape)
	tt.Type("j")
	ptyMu.Lock()
	gotAfterEscJ := string(ptySink)
	ptyMu.Unlock()
	if gotAfterEscJ != "\x1bj" {
		t.Fatalf("expected PTY sink to receive exact %q in order, got %q", "\x1bj", gotAfterEscJ)
	}
	if app.Vim().Mode() != vim.ModeTerminal || app.Vim().Context() != vim.CtxPTY {
		t.Fatalf("expected <Esc>j passthrough to remain in ModeTerminal/CtxPTY, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// Send <Esc><Esc>: must exit to (ModeNormal, CtxTimeline) with zero extra 0x1b bytes!
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Esc><Esc> to exit ModeTerminal to NORMAL/CtxTimeline, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	ptyMu.Lock()
	gotAfterExit := string(ptySink)
	ptyMu.Unlock()
	if gotAfterExit != "\x1bj" {
		t.Fatalf("expected <Esc><Esc> to emit zero extra 0x1b bytes, got %q (want %q)", gotAfterExit, "\x1bj")
	}
}

func TestVimRound2ComposerVisualOpPendingCapsulesMouseEscapeHatchAndPendingBar(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	// 1. P1-4: Startup FocusedMessageIndex() is initialized to len(msgs)-1 (>= 0, NOT -1).
	if got := app.FocusedMessageIndex(); got != 1 || got < 0 {
		t.Fatalf("expected startup FocusedMessageIndex() == 1 (>= 0, not -1), got %d", got)
	}

	tt := ui.NewTester(app.View, 1380, 860)
	if got := app.FocusedMessageIndex(); got != 1 {
		t.Fatalf("expected FocusedMessageIndex() == 1 after initial frame, got %d", got)
	}

	// 2. Enter Composer INSERT ('i'), type "alpha beta gamma", press <Esc> -> Composer NORMAL.
	tt.Type("i")
	tt.Type("alpha beta gamma")
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected NORMAL/CtxComposer, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}

	// Assert ComposerHintModal and clickable "i Edit" escape-hatch button render.
	const wantNormalHint = "NORMAL · ↵ send · Space+k timeline · i edit"
	if !tt.HasText(wantNormalHint) {
		t.Fatalf("expected ComposerHintModal %q; texts=%v", wantNormalHint, tt.Texts())
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "i Edit"); !ok || !tt.HasText("i Edit") {
		t.Fatalf("expected clickable 'i Edit' button in Composer NORMAL; texts=%v", tt.Texts())
	}

	// Click "i Edit" -> enters ModeInsert! Press <Esc> -> back to Composer NORMAL.
	if err := tt.Click("i Edit"); err != nil {
		t.Fatalf("click 'i Edit' button: %v", err)
	}
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected clicking 'i Edit' to enter INSERT/CtxComposer, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected <Esc> to return to NORMAL/CtxComposer, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// Double-click inside Composer RoleTextField ("Send") while draft "alpha beta gamma" is NON-EMPTY -> enters ModeInsert!
	composerField, ok := tt.AccessByRole(ui.RoleTextField, "Send")
	if !ok || composerField.Bounds.W <= 0 || composerField.Bounds.H <= 0 {
		t.Fatalf("expected Composer RoleTextField 'Send' with positive bounds, ok=%v acc=%+v", ok, composerField)
	}
	if app.ComposerDraft() != "alpha beta gamma" {
		t.Fatalf("precondition: expected non-empty draft %q, got %q", "alpha beta gamma", app.ComposerDraft())
	}
	cx := composerField.Bounds.X + composerField.Bounds.W/2
	cy := composerField.Bounds.Y + composerField.Bounds.H/2
	tt.ClickAt(ui.Point{X: cx, Y: cy})
	tt.ClickCount(ui.Point{X: cx, Y: cy}, 2)
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected double-clicking non-empty Composer NORMAL to enter ModeInsert, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected <Esc> after double-click insert to return to NORMAL/CtxComposer, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 3. P0-2 & P1-5: In Composer NORMAL, 'v' enters ModeVisual with dedicated capsule and NO "NORMAL ·" / "Enter send".
	tt.Type("v")
	if app.Vim().Mode() != vim.ModeVisual || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected 'v' in Composer NORMAL to enter VISUAL/CtxComposer, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	const wantVisualHint = "VISUAL · y copy · d delete · Esc normal"
	if !tt.HasText(wantVisualHint) {
		t.Fatalf("expected Composer Visual capsule %q; texts=%v", wantVisualHint, tt.Texts())
	}
	for _, forbid := range []string{"NORMAL ·", "Enter send", "↵ send", "i Edit"} {
		if tt.HasText(forbid) {
			t.Fatalf("Composer VISUAL mode must NOT render %q; texts=%v", forbid, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected <Esc> to exit Composer VISUAL back to NORMAL/CtxComposer, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// Press '2' then 'd' -> enters ModeOpPending, EffectivePendingDisplay() == "2d", renders OP-PENDING (2d) + "2d" in StatusBar.
	tt.Type("2")
	tt.Type("d")
	if app.Vim().Mode() != vim.ModeOpPending || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected '2d' in Composer NORMAL to enter OP-PENDING/CtxComposer, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	if got := app.EffectivePendingDisplay(); got != "2d" {
		t.Fatalf("expected EffectivePendingDisplay() == %q, got %q", "2d", got)
	}
	if !tt.HasText("OP-PENDING (2d) · motion or Esc") {
		t.Fatalf("expected OP-PENDING (2d) composer capsule; texts=%v", tt.Texts())
	}
	hasExact2dStatusBadge := false
	for _, txt := range tt.Texts() {
		if txt == "2d" {
			hasExact2dStatusBadge = true
			break
		}
	}
	if !hasExact2dStatusBadge {
		t.Fatalf("expected exact '2d' pending badge in StatusBar; texts=%v", tt.Texts())
	}

	tt.Key(0, ui.KeyEscape)
	if got := app.EffectivePendingDisplay(); got != "" {
		t.Fatalf("expected <Esc> to clear EffectivePendingDisplay() to empty, got %q", got)
	}
	if app.Vim().Mode() != vim.ModeNormal {
		t.Fatalf("expected ModeNormal after <Esc>, got %s", app.Vim().Mode())
	}

	// Press 'c' then 'i' -> EffectivePendingDisplay() == "ci", <Esc> -> "".
	tt.Type("c")
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeOpPending {
		t.Fatalf("expected 'ci' to stay in ModeOpPending awaiting text object, got %s", app.Vim().Mode())
	}
	if got := app.EffectivePendingDisplay(); got != "ci" {
		t.Fatalf("expected EffectivePendingDisplay() == %q after 'ci', got %q", "ci", got)
	}
	if !tt.HasText("OP-PENDING (ci) · motion or Esc") {
		t.Fatalf("expected OP-PENDING (ci) composer capsule; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if got := app.EffectivePendingDisplay(); got != "" {
		t.Fatalf("expected <Esc> after 'ci' to clear EffectivePendingDisplay(), got %q", got)
	}
}

func TestVimRound2FullActionLocalizationWhichKeyGroupsAndContextNamesZhCN(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. StatusBar renders localized Chinese context name "上下文: 对话时间线" (not raw "timeline").
	if !tt.HasText("上下文: 对话时间线") {
		t.Fatalf("expected StatusBar to render '上下文: 对话时间线'; texts=%v", tt.Texts())
	}
	if tt.HasText("上下文: timeline") || tt.HasText("ctx: timeline") {
		t.Fatalf("StatusBar must not render raw untranslated context 'timeline'; texts=%v", tt.Texts())
	}

	// 2. Open Picker (<Cmd-p>), switch to "动作" (Actions tab), and verify EVERY registered action
	// has a localized Chinese subtitle and NEVER renders its raw English spec.Description fallback.
	tt.Key(ui.Cmd, ui.KeyP)
	if app.Vim().Mode() != vim.ModePicker || !tt.HasText("双栏快速跳转器") {
		t.Fatalf("expected <Cmd-p> to open zh-CN Quick Picker, mode=%s texts=%v", app.Vim().Mode(), tt.Texts())
	}
	if err := tt.Click("动作"); err != nil {
		t.Fatalf("click Picker '动作' tab: %v", err)
	}

	specs := app.Vim().Registry().List()
	if len(specs) == 0 {
		t.Fatal("expected non-empty ActionRegistry.List()")
	}
	containsHan := func(s string) bool {
		for _, r := range s {
			if unicode.Is(unicode.Han, r) {
				return true
			}
		}
		return false
	}

	for i, spec := range specs {
		if !tt.HasText(spec.ID) {
			t.Fatalf("step %d/%d: expected Picker preview/selection on action %q; texts=%v",
				i, len(specs), spec.ID, tt.Texts())
		}
		if spec.Description != "" && tt.HasText(spec.Description) {
			t.Fatalf("action %q leaked untranslated English fallback %q in zh-CN Picker; texts=%v",
				spec.ID, spec.Description, tt.Texts())
		}
		// Verify preview pane rendered a Chinese localized subtitle right after spec.ID.
		texts := tt.Texts()
		foundLocalizedAfterTitle := false
		for ti := len(texts) - 1; ti >= 0; ti-- {
			if texts[ti] == spec.ID && ti+1 < len(texts) {
				if containsHan(texts[ti+1]) {
					foundLocalizedAfterTitle = true
					break
				}
			}
		}
		if !foundLocalizedAfterTitle {
			t.Fatalf("action %q missing Chinese localized subtitle in Picker preview; texts=%v",
				spec.ID, texts)
		}
		tt.Key(0, ui.KeyDown)
	}

	// 3. Close Picker (<Esc>), press <Space> + ShowWhichKeyNow(), verify Chinese semantic group labels.
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Esc> to close Picker to NORMAL/CtxTimeline, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	tt.Type(" ")
	app.ShowWhichKeyNow()
	tt.Frame()
	for _, wantGroup := range []string{"+审批", "+差异", "+面板"} {
		if !tt.HasText(wantGroup) {
			t.Fatalf("expected zh-CN which-key semantic group %q; texts=%v", wantGroup, tt.Texts())
		}
	}
	for _, forbidRaw := range []string{"+a", "+g", "+o", "+approval", "+diff", "+open"} {
		for _, txt := range tt.Texts() {
			if txt == forbidRaw {
				t.Fatalf("zh-CN which-key must NOT render raw group %q; texts=%v", forbidRaw, tt.Texts())
			}
		}
	}
	tt.Key(0, ui.KeyEscape)
}

func TestVimRound2Narrow920x580LayoutToastNonOverlapAndZeroHorizontalJitter(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	// 3 columns open (Sidebar + Center + Right Panel) at minimum supported 920x580 viewport.
	tt := ui.NewTester(app.View, 920, 580)
	if err := app.Vim().Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
		t.Fatalf("open right panel at 920x580: %v", err)
	}
	tt.Frame()
	if !tt.HasText("skein") || !tt.HasText("Diff") {
		t.Fatalf("precondition: expected all 3 columns open at 920x580; texts=%v", tt.Texts())
	}

	// 1. P1-4 Zero 10px Horizontal Jitter: compare X coordinate of message 0 when focused (gg) vs unfocused (G).
	const msg0Snippet = "Add Ed25519 SHA-256 certificate fingerprint pinning and SSH keepalive loop with zero cloud relay."
	tt.Type("gg")
	if app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected gg to focus msg 0, got %d", app.FocusedMessageIndex())
	}
	rectFocused, ok := tt.Find(msg0Snippet)
	if !ok || rectFocused.W <= 0 {
		t.Fatalf("expected msg 0 visible when focused via gg, ok=%v rect=%+v", ok, rectFocused)
	}

	tt.Type("G")
	if app.FocusedMessageIndex() == 0 {
		t.Fatalf("expected G to move focus off msg 0, got %d", app.FocusedMessageIndex())
	}
	rectUnfocused, ok := tt.Find(msg0Snippet)
	if !ok || rectUnfocused.W <= 0 {
		// At 920x580, G may scroll msg 1 to bottom pushing msg 0 above top; scroll up with 'k' while keeping msg 1 focused.
		for range 6 {
			tt.Type("k")
			if r, found := tt.Find(msg0Snippet); found && r.W > 0 {
				rectUnfocused = r
				ok = true
				break
			}
		}
		if !ok || app.FocusedMessageIndex() == 0 {
			t.Fatalf("expected msg 0 visible while unfocused (focused=%d), ok=%v rect=%+v",
				app.FocusedMessageIndex(), ok, rectUnfocused)
		}
	}
	if rectFocused.X != rectUnfocused.X {
		t.Fatalf("horizontal jitter detected on msg 0 at 920x580: focused.X=%v vs unfocused.X=%v",
			rectFocused.X, rectUnfocused.X)
	}

	// 2. P1-2 Narrow Timeline Visual Banner: press 'v' at 920x580 in en-US and zh-CN -> 'y' copy hint never truncated!
	tt.Type("gg")
	tt.Type("v")
	if !app.IsTimelineVisualActive() || app.Vim().Mode() != vim.ModeVisual {
		t.Fatalf("expected 'v' to enter Timeline Visual at 920x580, active=%v mode=%s",
			app.IsTimelineVisualActive(), app.Vim().Mode())
	}
	if !tt.HasText("VISUAL · y copy · Esc exit") {
		t.Fatalf("expected compact Timeline Visual banner 'VISUAL · y copy · Esc exit' at 920x580; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// Switch to zh-CN via :locale zh-CN and verify "VISUAL · 按 y 复制 · Esc 退出", then restore en-US.
	tt.Type(":")
	tt.Type("locale zh-CN")
	tt.Key(0, ui.KeyEnter)
	tt.Type("v")
	if !tt.HasText("VISUAL · 按 y 复制 · Esc 退出") {
		t.Fatalf("expected zh-CN Timeline Visual banner 'VISUAL · 按 y 复制 · Esc 退出' at 920x580; texts=%v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Type(":")
	tt.Type("locale en-US")
	tt.Key(0, ui.KeyEnter)

	// 3. P1-3 Toast vs Which-Key / Flash Non-Overlap at 920x580:
	tt.Type("yy") // triggers "Copied message (...)" RoleAlert toast near top
	tt.Type(" ")
	app.ShowWhichKeyNow()
	tt.Frame()

	toastAcc, hasToast := findAccessContainerContainingText(tt, ui.RoleAlert, "Copied message")
	wkAcc, hasWK := findAccessContainerContainingText(tt, ui.RoleStatus, "which-key · <Space>")
	if !hasToast || toastAcc.Bounds.W <= 0 || toastAcc.Bounds.H <= 0 {
		t.Fatalf("expected active Toast RoleAlert with positive bounds, found=%v acc=%+v", hasToast, toastAcc)
	}
	if !hasWK || wkAcc.Bounds.W <= 0 || wkAcc.Bounds.H <= 0 {
		t.Fatalf("expected Which-Key RoleStatus with positive bounds, found=%v acc=%+v", hasWK, wkAcc)
	}
	// Toast must be anchored near top and Which-Key near bottom with ZERO vertical overlap!
	if toastAcc.Bounds.Y+toastAcc.Bounds.H > wkAcc.Bounds.Y {
		t.Fatalf("Toast and Which-Key vertically overlap at 920x580! toast=%+v whichKey=%+v",
			toastAcc.Bounds, wkAcc.Bounds)
	}
	tt.Key(0, ui.KeyEscape)

	// Flash overlay bar at 920x580 stays strictly within window width (Bounds.W <= 920) and below Toast.
	tt.Type("s")
	tt.Type("Ed25519")
	flashAcc, hasFlash := findAccessContainerContainingText(tt, ui.RoleStatus, "Flash:")
	if !hasFlash || flashAcc.Bounds.W <= 0 || flashAcc.Bounds.W > 920 || flashAcc.Bounds.X < 0 || flashAcc.Bounds.X+flashAcc.Bounds.W > 920 {
		t.Fatalf("expected Flash status bar within 920px window width, found=%v bounds=%+v", hasFlash, flashAcc.Bounds)
	}
	if toastAcc.Bounds.Y+toastAcc.Bounds.H > flashAcc.Bounds.Y {
		t.Fatalf("Toast and Flash bar vertically overlap at 920x580! toast=%+v flash=%+v",
			toastAcc.Bounds, flashAcc.Bounds)
	}
	tt.Key(0, ui.KeyEscape)

	// 4. P1-2 Narrow Composer CJK Wrapping: long CJK prompt in Composer NORMAL leaves messages-timeline height >= 140!
	tt.Type("i")
	tt.Type("这是一段用于测试九百二十乘五百八十窄窗口下中文双倍宽度自动换行与输入框高度上限的提示词内容")
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected Composer NORMAL after <Esc>, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}

	var (
		logAcc ui.AccessInfo
		hasLog bool
	)
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleLog {
			logAcc = acc
			hasLog = true
			break
		}
	}
	if !hasLog || logAcc.Bounds.H < 140 {
		t.Fatalf("expected RoleLog (messages-timeline) height >= 140 at 920x580 with wrapped CJK composer, found=%v bounds=%+v",
			hasLog, logAcc.Bounds)
	}
}

func TestVimRound2SearchHighlightEscClearAndSettingsCompactSearch(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 620)

	// Seed 2 extra prompt+reply pairs so timeline has vertical scroll range for 'zt'.
	for _, prompt := range []string{
		"Verify Ed25519 replay cursor pinning.",
		"Verify compact Settings search card.",
	} {
		tt.Type("i")
		tt.Type(prompt)
		tt.Key(0, ui.KeyEnter)
	}

	// 1. Cross-branch 'zt' retention: 'zt' in CtxTimeline (ModeNormal) aligns focused message to top cleanly.
	tt.Type("gg")
	tt.Type("3G") // focus message index 2
	if app.FocusedMessageIndex() != 2 {
		t.Fatalf("expected 3G to focus msg 2, got %d", app.FocusedMessageIndex())
	}
	tt.Type("zt")
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline || app.FocusedMessageIndex() != 2 {
		t.Fatalf("expected 'zt' to preserve NORMAL/CtxTimeline and focused msg 2, got mode=%s ctx=%s idx=%d",
			app.Vim().Mode(), app.Vim().Context(), app.FocusedMessageIndex())
	}

	// 2. P1-6 Search '/Ed25519' + <Enter>: Match: snippet pill renders on assistant card,
	// search bar stays visible while confirmed, and single <Esc> in Timeline NORMAL clears both!
	tt.Type("gg")
	tt.Type("/")
	tt.Type("Ed25519")
	tt.Key(0, ui.KeyEnter)
	if app.IsTimelineSearchOpen() || app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Enter> to confirm search into NORMAL/CtxTimeline, open=%v mode=%s ctx=%s",
			app.IsTimelineSearchOpen(), app.Vim().Mode(), app.Vim().Context())
	}
	// Step to assistant message (msg 1) if needed so assistant card snippet pill is in viewport.
	if !tt.HasText("Match:") {
		tt.Type("n")
	}
	if !tt.HasText("Match:") {
		t.Fatalf("expected 'Match:' search snippet pill on assistant card; texts=%v", tt.Texts())
	}
	if !tt.HasText("/4") && !tt.HasText("1/") && !tt.HasText("2/") {
		t.Fatalf("expected confirmed search match counter pill visible before <Esc>; texts=%v", tt.Texts())
	}

	// Jump back to match 1 ("1/3") so we explicitly assert search counter, RoleSearch bar, and Match: pills clear on <Esc>
	// (comparing against baseline "1/3" count since the top sidebar host switcher pill also displays "1/3" for 1/3 hosts connected).
	countExactText := func(target string) int {
		n := 0
		for _, txt := range tt.Texts() {
			if txt == target {
				n++
			}
		}
		return n
	}
	tt.Key(0, ui.KeyEscape)
	baselineOneOfThree := countExactText("1/3")
	tt.Type("gg")
	tt.Type("/")
	tt.Type("Ed25519")
	tt.Key(0, ui.KeyEnter)
	if countExactText("1/3") != baselineOneOfThree+1 || !tt.HasText("Match:") {
		t.Fatalf("expected both '1/3' search counter (+1 over baseline %d) and 'Match:' snippet pill visible while confirmed; texts=%v", baselineOneOfThree, tt.Texts())
	}
	hasConfirmedSearchBar := false
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleSearch && acc.Bounds.W > 0 && acc.Bounds.H > 0 {
			hasConfirmedSearchBar = true
			break
		}
	}
	if !hasConfirmedSearchBar {
		t.Fatalf("expected confirmed RoleSearch bar visible before <Esc>")
	}

	tt.Key(0, ui.KeyEscape)
	if countExactText("1/3") != baselineOneOfThree || tt.HasText("Match:") {
		t.Fatalf("expected single <Esc> in Timeline NORMAL to clear confirmed search bar & Match: pills (baseline=%d); texts=%v", baselineOneOfThree, tt.Texts())
	}
	for _, acc := range tt.AccessAll() {
		if acc.Role == ui.RoleSearch && acc.Bounds.W > 0 {
			t.Fatalf("expected confirmed RoleSearch bar removed after <Esc>, got %+v", acc)
		}
	}

	// 3. P1-6 Compact Settings Search for "keymap": renders "Inspect Keybindings →" WITHOUT expanding full table inline;
	// clicking "Inspect Keybindings →" navigates to Shortcuts & Input page with full "Action / Target" table!
	tt.Resize(1380, 860)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("expected <Cmd-,> to open Settings")
	}
	if err := tt.Click("Filter settings…"); err != nil {
		t.Fatalf("focus Settings search input: %v", err)
	}
	tt.Type("keymap")
	if !tt.HasText("Search Results") || !tt.HasText("Inspect Keybindings →") {
		t.Fatalf("expected 'Search Results' and 'Inspect Keybindings →' button for 'keymap' search; texts=%v", tt.Texts())
	}
	if tt.HasText("Action / Target") {
		t.Fatalf("Settings search results must NOT expand full Keymap Inspector table ('Action / Target') inline; texts=%v", tt.Texts())
	}

	if err := tt.Click("Inspect Keybindings →"); err != nil {
		t.Fatalf("click 'Inspect Keybindings →': %v", err)
	}
	if !tt.HasText("Effective Keybindings") || !tt.HasText("Action / Target") {
		t.Fatalf("expected clicking 'Inspect Keybindings →' to open Shortcuts & Input page with 'Action / Target' table; texts=%v", tt.Texts())
	}
}

func TestVimRound2FiveNonVisualFixesAndRaceFreePTYPassthrough(t *testing.T) {
	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1380, 860)

	// 1. C.1: Flash <Esc> restores origin pane (CtxSidebar -> s -> <Esc> -> CtxSidebar; CtxDiff -> s -> <Esc> -> CtxDiff).
	tt.Type(" h") // CtxTimeline -> CtxSidebar
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxSidebar {
		t.Fatalf("expected CtxSidebar after <Leader>h, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("s")
	if app.Vim().Mode() != vim.ModeOverlay {
		t.Fatalf("expected ModeOverlay in Flash, got %s", app.Vim().Mode())
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxSidebar {
		t.Fatalf("C.1 failed: Flash <Esc> from CtxSidebar restored %s/%s, want NORMAL/sidebar",
			app.Vim().Mode(), app.Vim().Context())
	}

	tt.Type(" l") // CtxSidebar -> CtxTimeline
	tt.Type(" l") // CtxTimeline -> CtxDiff
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("expected CtxDiff after <Leader>l twice, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("s")
	if app.Vim().Mode() != vim.ModeOverlay {
		t.Fatalf("expected ModeOverlay in Flash from CtxDiff, got %s", app.Vim().Mode())
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxDiff {
		t.Fatalf("C.1 failed: Flash <Esc> from CtxDiff restored %s/%s, want NORMAL/diff",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 2. C.2: Command Bar <Tab> / <S-Tab> cycles across all 6 built-in themes.
	tt.Type(" h") // CtxDiff -> CtxTimeline
	if app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected CtxTimeline after <Leader>h from CtxDiff, got %s", app.Vim().Context())
	}
	tt.Type(":")
	if app.Vim().Mode() != vim.ModeCommand {
		t.Fatalf("expected ':' to open Command Bar (ModeCommand), got %s", app.Vim().Mode())
	}
	tt.Type("theme ")

	const cmdLabel = "Enter :command or action ID (e.g. :settings, :hosts, :theme Everforest, picker.open)…"
	wantCycle := []string{
		"theme Skein Dark",
		"theme Everforest",
		"theme Gruvbox",
		"theme Skein Light",
		"theme Dusk Dark",
		"theme Dusk Light",
	}
	for i, wantVal := range wantCycle {
		tt.Key(0, ui.KeyTab)
		cmdField, ok := tt.AccessByRole(ui.RoleTextField, cmdLabel)
		if !ok || cmdField.Value != wantVal {
			t.Fatalf("C.2 <Tab> #%d: got value=%q (ok=%v), want %q", i+1, cmdField.Value, ok, wantVal)
		}
	}
	// <S-Tab> steps backward from "theme Dusk Light" -> "theme Dusk Dark".
	tt.Key(ui.Shift, ui.KeyTab)
	if cmdField, ok := tt.AccessByRole(ui.RoleTextField, cmdLabel); !ok || cmdField.Value != "theme Dusk Dark" {
		t.Fatalf("C.2 <S-Tab>: got value=%q (ok=%v), want %q", cmdField.Value, ok, "theme Dusk Dark")
	}
	tt.Key(0, ui.KeyEscape)
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Esc> from Command Bar to restore NORMAL/CtxTimeline, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// 3. C.3: Settings colemak-neui 'e' / 'u' scroll on Shortcuts & Input page at 920x580.
	app.Vim().SetPreset(vim.PresetColemakNEUI)
	tt.Resize(920, 580)
	tt.Frame()

	tt.Key(ui.Cmd, ui.KeyComma)
	if !app.IsSettingsOpen() {
		t.Fatal("expected <Cmd-,> to open Settings")
	}
	tt.Type("]")
	tt.Type("]")
	tt.Type("]") // General -> Model Roles -> Appearance -> Shortcuts & Input
	if !tt.HasText("Effective Keybindings") {
		t.Fatalf("expected ']]]' to navigate to Shortcuts & Input page; texts=%v", tt.Texts())
	}

	anchorBefore, ok := tt.Find("Hot-Reload Status")
	if !ok {
		t.Fatalf("expected 'Hot-Reload Status' visible on Shortcuts & Input page; texts=%v", tt.Texts())
	}
	tt.Type("e")
	tt.Type("e")
	anchorAfterEE, ok := tt.Find("Hot-Reload Status")
	if !ok || anchorAfterEE.Y >= anchorBefore.Y {
		t.Fatalf("C.3 failed: expected colemak 'ee' to scroll Settings down (Y decrease), before=%+v after=%+v ok=%v",
			anchorBefore, anchorAfterEE, ok)
	}
	tt.Type("u")
	anchorAfterU, ok := tt.Find("Hot-Reload Status")
	if !ok || anchorAfterU.Y <= anchorAfterEE.Y {
		t.Fatalf("C.3 failed: expected colemak 'u' to scroll Settings up (Y increase), afterEE=%+v afterU=%+v ok=%v",
			anchorAfterEE, anchorAfterU, ok)
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsSettingsOpen() {
		t.Fatal("expected <Esc> to close Settings")
	}
	app.Vim().SetPreset(vim.PresetQwertyHJKL)

	// 4. C.4: Timeline scroll updates focusedMsgIdx into visible viewport (never stuck on 0 off-screen).
	tt.Resize(1380, 560)
	tt.Frame()
	for _, prompt := range []string{
		"Seed scroll pair 1",
		"Seed scroll pair 2",
		"Seed scroll pair 3",
		"Seed scroll pair 4",
		"Seed scroll pair 5",
		"Seed scroll pair 6",
	} {
		tt.Type("i")
		tt.Type(prompt)
		tt.Key(0, ui.KeyEnter)
	}
	// Total messages >= 14 (2 initial + 12 seeded).
	tt.Type("gg")
	if app.FocusedMessageIndex() != 0 {
		t.Fatalf("expected gg to focus msg 0, got %d", app.FocusedMessageIndex())
	}

	// Scroll down via repeated <C-f> / 'j' and verify FocusedMessageIndex() advances into visible bottom messages (> 0).
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Key(ui.Ctrl, ui.KeyF)
	if app.FocusedMessageIndex() <= 0 {
		t.Fatalf("C.4 failed: expected mid-timeline <C-f> scroll to advance FocusedMessageIndex() > 0, got %d (scrollY=%v)",
			app.FocusedMessageIndex(), app.TimelineScrollY())
	}
	for range 12 {
		tt.Key(ui.Ctrl, ui.KeyF)
		tt.Type("j")
	}
	if app.FocusedMessageIndex() < 10 {
		t.Fatalf("C.4 failed: expected scrolling to bottom of 14-message timeline to track FocusedMessageIndex() into bottom messages (>= 10), got %d",
			app.FocusedMessageIndex())
	}

	// 5. C.5: Race-free PTY single <Esc> ("\x1b") & <C-\> ("\x1c") timeout passthrough + <Esc><Esc> exit.
	var (
		ptyMu   sync.Mutex
		ptySink []byte
	)
	app.SetPTYRawSinkForTest(func(b []byte) {
		ptyMu.Lock()
		ptySink = append(ptySink, b...)
		ptyMu.Unlock()
	})
	defer app.SetPTYRawSinkForTest(nil)

	tt.Type(" ot")
	if app.Vim().Mode() != vim.ModeTerminal || app.Vim().Context() != vim.CtxPTY {
		t.Fatalf("expected <Leader>ot to enter ModeTerminal/CtxPTY, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}

	// Single <Esc> held until 250ms timeout -> flushes "\x1b" cleanly on caller/UI goroutine.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	ptyMu.Lock()
	gotEsc := string(ptySink)
	ptyMu.Unlock()
	if gotEsc != "\x1b" || app.Vim().Mode() != vim.ModeTerminal {
		t.Fatalf("C.5 failed on single <Esc> timeout: sink=%q (want %q) mode=%s",
			gotEsc, "\x1b", app.Vim().Mode())
	}

	// Single <C-\> held until 250ms timeout -> appends "\x1c" -> "\x1b\x1c".
	tt.Key(ui.Ctrl, ui.KeyBackslash)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	ptyMu.Lock()
	gotCtrlBackslash := string(ptySink)
	ptyMu.Unlock()
	if gotCtrlBackslash != "\x1b\x1c" || app.Vim().Mode() != vim.ModeTerminal {
		t.Fatalf("C.5 failed on single <C-\\> timeout: sink=%q (want %q) mode=%s",
			gotCtrlBackslash, "\x1b\x1c", app.Vim().Mode())
	}

	// <Esc><Esc> exits ModeTerminal cleanly with zero extra bytes.
	tt.Key(0, ui.KeyEscape)
	tt.Key(0, ui.KeyEscape)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	if app.Vim().Mode() != vim.ModeNormal || app.Vim().Context() != vim.CtxTimeline {
		t.Fatalf("expected <Esc><Esc> to exit ModeTerminal to NORMAL/CtxTimeline, got %s/%s",
			app.Vim().Mode(), app.Vim().Context())
	}
	ptyMu.Lock()
	gotFinal := string(ptySink)
	ptyMu.Unlock()
	if gotFinal != "\x1b\x1c" {
		t.Fatalf("expected <Esc><Esc> to emit zero extra bytes, got %q (want %q)", gotFinal, "\x1b\x1c")
	}
}

func findAccessContainerContainingText(tt *ui.Tester, role ui.AccessRole, substr string) (ui.AccessInfo, bool) {
	var matchedText string
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, substr) {
			matchedText = txt
			break
		}
	}
	if matchedText == "" {
		return ui.AccessInfo{}, false
	}
	txtRect, ok := tt.Find(matchedText)
	if !ok || txtRect.W <= 0 || txtRect.H <= 0 {
		return ui.AccessInfo{}, false
	}
	cx := txtRect.X + txtRect.W/2
	cy := txtRect.Y + txtRect.H/2

	var best ui.AccessInfo
	found := false
	bestArea := float32(0)
	for _, acc := range tt.AccessAll() {
		if acc.Role != role || acc.Bounds.W <= 0 || acc.Bounds.H <= 0 {
			continue
		}
		b := acc.Bounds
		if cx >= b.X && cx <= b.X+b.W && cy >= b.Y && cy <= b.Y+b.H {
			area := b.W * b.H
			if !found || area < bestArea {
				best = acc
				bestArea = area
				found = true
			}
		}
	}
	return best, found
}

func TestLuaHotReloadRestoresOverriddenDesktopBuiltinAction(t *testing.T) {
	homeDir := t.TempDir()
	initPath := filepath.Join(homeDir, "init.lua")
	if err := os.WriteFile(initPath, []byte(`
skein.action.register("timeline.yank_msg", "Custom Lua yank override", function()
	skein.notify("info", "LUA_YANK_OVERRIDE_FIRED")
end)
skein.action.register("plugin.temp_only", "Temporary plugin action", function() end)
`), 0o600); err != nil {
		t.Fatalf("write initial init.lua: %v", err)
	}

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "en-US",
		HomeDir:       homeDir,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1280, 800)

	// 1. Initial load: timeline.yank_msg is overridden by Lua; plugin.temp_only exists.
	if !app.Vim().Registry().Has("plugin.temp_only") {
		t.Fatal("expected plugin.temp_only registered on initial load")
	}
	tt.Type("gg")
	tt.Type("yy")
	if !tt.HasText("LUA_YANK_OVERRIDE_FIRED") {
		t.Fatalf("expected overridden timeline.yank_msg to emit Lua toast; texts=%v", tt.Texts())
	}
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("expected built-in clipboard yank suppressed while overridden, got %q", got)
	}

	// 2. Hot-reload init.lua after removing both timeline.yank_msg override and plugin.temp_only:
	// plugin.temp_only must be removed, while built-in timeline.yank_msg MUST be restored intact.
	if err := os.WriteFile(initPath, []byte("-- override removed\n"), 0o600); err != nil {
		t.Fatalf("write updated init.lua: %v", err)
	}
	app.ReloadConfigs()
	tt.Frame()

	if app.Vim().Registry().Has("plugin.temp_only") {
		t.Fatal("expected plugin.temp_only unregistered after hot-reload")
	}
	if !app.Vim().Registry().Has(vim.ActionTimelineYankMsg) {
		t.Fatal("expected built-in timeline.yank_msg to remain registered after hot-reload")
	}

	tt.Type("gg")
	tt.Type("yy")
	if got := tt.Clipboard(); !strings.Contains(got, "Ed25519 SHA-256 certificate fingerprint pinning") {
		t.Fatalf("expected restored built-in timeline.yank_msg on 'yy' to copy message 0, got %q", got)
	}
}
