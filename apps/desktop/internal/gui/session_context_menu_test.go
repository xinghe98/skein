package gui

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDesktopSessionContextMenuActionsAndShortcut(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	th := app.activeThread()
	if th == nil {
		t.Fatal("expected initial active thread")
	}
	origID := th.ID
	initialCount := len(app.flatThreads)

	// Verify <Cmd-S-Backspace> is bound to ActionSessionDelete in NORMAL mode only (never INSERT).
	bindings := app.vim.BindingsForAction(vim.ActionSessionDelete)
	foundShortcut := false
	for _, b := range bindings {
		if b == "<Cmd-S-Backspace>" {
			foundShortcut = true
			break
		}
	}
	if !foundShortcut {
		t.Fatalf("expected <Cmd-S-Backspace> bound to %s, got %v", vim.ActionSessionDelete, bindings)
	}
	for _, eb := range app.vim.EffectiveBindings() {
		if eb.ActionID == vim.ActionSessionDelete && eb.Mode == vim.ModeInsert {
			t.Fatalf("ActionSessionDelete must not be bound in ModeInsert: %+v", eb)
		}
	}

	reg := app.vim.Registry()

	// 1. Toggle unread via ActionRegistry, then verify selecting the thread auto-clears unread.
	if err := reg.Execute(vim.ActionSessionToggleUnread, nil); err != nil {
		t.Fatalf("Execute ActionSessionToggleUnread: %v", err)
	}
	if !th.Unread {
		t.Fatal("expected thread.Unread=true after toggle")
	}
	app.selectActiveThread(th)
	if !th.Unread {
		t.Fatal("expected selecting active thread to preserve Unread before 1s dwell elapses")
	}
	app.FlushUnreadDwellForTest()
	if th.Unread {
		t.Fatal("expected selecting active thread to auto-clear Unread after 1s dwell")
	}

	// 2. Toggle mute on.
	if err := reg.Execute(vim.ActionSessionToggleMute, nil); err != nil {
		t.Fatalf("Execute ActionSessionToggleMute: %v", err)
	}
	if !th.Muted {
		t.Fatal("expected thread.Muted=true after toggle")
	}

	// 3. Sleep transitions status to SessionStopped.
	if err := reg.Execute(vim.ActionSessionSleep, nil); err != nil {
		t.Fatalf("Execute ActionSessionSleep: %v", err)
	}
	if th.Status != protocol.SessionStopped {
		t.Fatalf("expected SessionStopped after sleep, got %q", th.Status)
	}

	// 4. Delete action opens confirmation dialog first; cancel must NOT delete.
	if err := reg.Execute(vim.ActionSessionDelete, nil); err != nil {
		t.Fatalf("Execute ActionSessionDelete: %v", err)
	}
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected delete confirmation modal to open on ActionSessionDelete")
	}
	if len(app.flatThreads) != initialCount {
		t.Fatalf("thread must not be deleted before confirmation: got %d, want %d", len(app.flatThreads), initialCount)
	}
	app.cancelDeleteThread()
	if app.IsDeleteConfirmOpen() {
		t.Fatal("expected delete confirmation modal closed after cancel")
	}
	if len(app.flatThreads) != initialCount {
		t.Fatalf("cancel must preserve thread count: got %d, want %d", len(app.flatThreads), initialCount)
	}

	// 5. Confirming delete removes the thread and selects another (or enters draft mode if empty).
	if err := reg.Execute(vim.ActionSessionDelete, nil); err != nil {
		t.Fatalf("Execute ActionSessionDelete (2nd): %v", err)
	}
	app.confirmDeleteThread()
	if app.IsDeleteConfirmOpen() {
		t.Fatal("expected delete confirmation modal closed after confirm")
	}
	if len(app.flatThreads) != initialCount-1 {
		t.Fatalf("expected %d threads after confirmed delete, got %d", initialCount-1, len(app.flatThreads))
	}
	for _, item := range app.flatThreads {
		if item.ID == origID {
			t.Fatalf("deleted thread %q still present in flatThreads", origID)
		}
	}
}

func TestDesktopDeleteConfirmDialogEscCancelConfirmAndModeGuards(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	tt := ui.NewTester(app.View, 1280, 760)
	target := app.activeThread()
	if target == nil {
		t.Fatal("expected initial active thread")
	}
	origID := target.ID
	origTitle := target.Title
	initialCount := len(app.flatThreads)

	// 1. In Vim INSERT mode, Cmd/Ctrl+Shift+Backspace must NOT open confirmation or delete.
	app.enterComposerInsert("i")
	tt.Frame()
	if app.vim.Mode() != vim.ModeInsert {
		t.Fatalf("expected ModeInsert, got %s", app.vim.Mode())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBackspace)
	if app.IsDeleteConfirmOpen() {
		t.Fatal("Cmd+Shift+Backspace in Vim INSERT mode must NOT open delete confirmation")
	}
	if len(app.flatThreads) != initialCount {
		t.Fatalf("Cmd+Shift+Backspace in Vim INSERT mode must NOT delete thread: count=%d", len(app.flatThreads))
	}

	// 2. Return to Vim NORMAL mode -> Cmd/Ctrl+Shift+Backspace opens confirmation showing target title.
	app.returnToNormalFocus(vim.CtxTimeline)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBackspace)
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected Cmd+Shift+Backspace in Vim NORMAL mode to open delete confirmation")
	}
	if !tt.HasText("Delete session?") || !tt.HasText(origTitle) {
		t.Fatalf("expected confirmation modal title and target session title %q; texts=%v", origTitle, tt.Texts())
	}

	// 3. Esc cancels confirmation without deleting.
	tt.Key(0, ui.KeyEscape)
	if app.IsDeleteConfirmOpen() {
		t.Fatal("expected Esc to close delete confirmation modal")
	}
	if len(app.flatThreads) != initialCount {
		t.Fatalf("Esc must not delete thread: count=%d want=%d", len(app.flatThreads), initialCount)
	}

	// 4. Open again and click Cancel button -> does not delete.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBackspace)
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected confirmation modal open before Cancel click")
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel button: %v", err)
	}
	if app.IsDeleteConfirmOpen() || len(app.flatThreads) != initialCount {
		t.Fatalf("Cancel click failed: open=%v count=%d want=%d", app.IsDeleteConfirmOpen(), len(app.flatThreads), initialCount)
	}

	// 4b. Right-click ContextMenu "Delete" on a sidebar thread also opens confirmation dialog first.
	rowRect, okRow := tt.Find(origTitle)
	if !okRow || rowRect.W <= 0 || rowRect.H <= 0 {
		t.Fatalf("expected sidebar thread row %q rendered; texts=%v", origTitle, tt.Texts())
	}
	tt.RightClickAt(ui.Point{X: rowRect.X + rowRect.W/2, Y: rowRect.Y + rowRect.H/2})
	if err := tt.ChooseMenuItem("Delete"); err != nil {
		t.Fatalf("choose Delete from context menu: %v", err)
	}
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected context menu Delete to open confirmation modal")
	}
	if len(app.flatThreads) != initialCount {
		t.Fatalf("context menu Delete must not delete before confirm: count=%d", len(app.flatThreads))
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("click Cancel after context menu Delete: %v", err)
	}
	if app.IsDeleteConfirmOpen() || len(app.flatThreads) != initialCount {
		t.Fatalf("Cancel after context menu Delete failed: open=%v count=%d", app.IsDeleteConfirmOpen(), len(app.flatThreads))
	}

	// 5. Switch to Standard mode (Vim OFF): Cmd+Shift+Backspace opens confirmation dialog as safeguard
	//    (never deletes directly), Esc cancels, and clicking Delete confirms deletion.
	app.setVimModePreference(false)
	tt.Frame()
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBackspace)
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected Cmd+Shift+Backspace in Standard mode to open confirmation dialog")
	}
	if len(app.flatThreads) != initialCount {
		t.Fatalf("Standard mode shortcut must not delete without confirmation: count=%d", len(app.flatThreads))
	}
	tt.Key(0, ui.KeyEscape)
	if app.IsDeleteConfirmOpen() || len(app.flatThreads) != initialCount {
		t.Fatalf("Esc in Standard mode failed to cancel: open=%v count=%d", app.IsDeleteConfirmOpen(), len(app.flatThreads))
	}

	// Open once more and click Danger Confirm ("Delete").
	tt.Key(ui.Cmd|ui.Shift, ui.KeyBackspace)
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected confirmation modal open before Delete click")
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("click Delete confirm button: %v", err)
	}
	if app.IsDeleteConfirmOpen() {
		t.Fatal("expected confirmation modal closed after Delete click")
	}
	if len(app.flatThreads) != initialCount-1 {
		t.Fatalf("expected %d threads after confirmed Delete click, got %d", initialCount-1, len(app.flatThreads))
	}
	for _, item := range app.flatThreads {
		if item.ID == origID {
			t.Fatalf("deleted thread %q still present after confirmed Delete click", origID)
		}
	}
}

func TestDesktopSleepDoesNotPlayDoneSoundOrEmitTurnCompleted(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	var completedHooks []string
	app.vim.AddHookListener("test-turn-completed", func(ev vim.HookEvent, meta map[string]string) error {
		if ev == vim.HookTurnCompleted {
			completedHooks = append(completedHooks, meta["session_id"])
		}
		return nil
	})

	// Baseline snapshot: two running sessions (one unmuted, one muted).
	baseSnap := client.StateSnapshot{
		Sessions: map[string]protocol.Session{
			"sess-sleep": {
				ID:      "sess-sleep",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionRunning,
				Muted:   false,
			},
			"sess-muted": {
				ID:      "sess-muted",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionRunning,
				Muted:   true,
			},
		},
	}
	app.emitLifecycleHooksFromSnapshot(baseSnap)
	app.sound.ClearRecentCues()
	completedHooks = nil

	// 1. running -> stopped (Sleep): MUST NOT emit HookTurnCompleted and MUST NOT play SoundCueDone.
	sleepSnap := client.StateSnapshot{
		Sessions: map[string]protocol.Session{
			"sess-sleep": {
				ID:      "sess-sleep",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionStopped,
				Muted:   false,
			},
			"sess-muted": {
				ID:      "sess-muted",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionRunning,
				Muted:   true,
			},
		},
	}
	app.emitLifecycleHooksFromSnapshot(sleepSnap)
	if len(completedHooks) != 0 {
		t.Fatalf("running -> stopped must NOT emit HookTurnCompleted, got %v", completedHooks)
	}
	if cues := app.sound.RecentCues(); len(cues) != 0 {
		t.Fatalf("running -> stopped must NOT play completion sound, got %v", cues)
	}

	// 2. running -> idle on muted session: emits HookTurnCompleted, MUST NOT play SoundCueDone.
	mutedIdleSnap := client.StateSnapshot{
		Sessions: map[string]protocol.Session{
			"sess-sleep": {
				ID:      "sess-sleep",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionRunning,
				Muted:   false,
			},
			"sess-muted": {
				ID:      "sess-muted",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionIdle,
				Muted:   true,
			},
		},
	}
	app.emitLifecycleHooksFromSnapshot(mutedIdleSnap)
	if len(completedHooks) != 1 || completedHooks[0] != "sess-muted" {
		t.Fatalf("expected HookTurnCompleted for sess-muted, got %v", completedHooks)
	}
	if cues := app.sound.RecentCues(); len(cues) != 0 {
		t.Fatalf("muted session running -> idle must NOT play sound, got %v", cues)
	}

	// 3. running -> idle on unmuted session: emits HookTurnCompleted AND plays SoundCueDone.
	completedHooks = nil
	unmutedIdleSnap := client.StateSnapshot{
		Sessions: map[string]protocol.Session{
			"sess-sleep": {
				ID:      "sess-sleep",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionIdle,
				Muted:   false,
			},
			"sess-muted": {
				ID:      "sess-muted",
				Harness: protocol.HarnessCodex,
				Status:  protocol.SessionIdle,
				Muted:   true,
			},
		},
	}
	app.emitLifecycleHooksFromSnapshot(unmutedIdleSnap)
	if len(completedHooks) != 1 || completedHooks[0] != "sess-sleep" {
		t.Fatalf("expected HookTurnCompleted for sess-sleep, got %v", completedHooks)
	}
	cues := app.sound.RecentCues()
	if len(cues) != 1 || cues[0] != SoundCueDone {
		t.Fatalf("unmuted session running -> idle expected [SoundCueDone], got %v", cues)
	}

	// 4. Offline/mock submitPrompt path also respects th.Muted.
	th := app.activeThread()
	if th == nil {
		t.Fatal("expected active thread for offline submit test")
	}
	th.Muted = true
	app.sound.ClearRecentCues()
	app.submitPromptText("hello while muted")
	if cues := app.sound.RecentCues(); len(cues) != 0 {
		t.Fatalf("offline submit on muted thread must NOT play sound, got %v", cues)
	}
	th.Muted = false
	app.submitPromptText("hello while unmuted")
	cues = app.sound.RecentCues()
	if len(cues) != 1 || cues[0] != SoundCueDone {
		t.Fatalf("offline submit on unmuted thread expected [SoundCueDone], got %v", cues)
	}
}

func TestDesktopSettledDrawerShowsMutedIconAndSleepingBadge(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// Switch to Attention view and populate > sidebarMainSettledLimit idle/stopped threads
	// so overflow settled threads render inside the bottom Settled compact drawer.
	app.sidebarView = string(client.SidebarGroupAttention)
	if len(app.projects) == 0 {
		t.Fatal("expected at least one built-in project")
	}
	pg := app.projects[0]
	pg.Threads = nil
	for i := 0; i < sidebarMainSettledLimit+2; i++ {
		pg.Threads = append(pg.Threads, &threadItem{
			ID:          fmt.Sprintf("sess-settled-%02d", i),
			ProjectID:   pg.ID,
			ProjectName: pg.Name,
			Title:       fmt.Sprintf("Settled Thread %02d", i),
			Harness:     protocol.HarnessCodex,
			Status:      protocol.SessionIdle,
			Age:         "2h",
		})
	}
	// Start with overflow sleeping + unmuted so we can verify both the '☾' badge
	// and the actual rendered pixels added when toggling Muted=true inside the Settled row.
	control := pg.Threads[len(pg.Threads)-2]
	control.Title = "Idle Unmuted Overflow"
	control.Status = protocol.SessionIdle
	control.Muted = false

	overflow := pg.Threads[len(pg.Threads)-1]
	overflow.Title = "Sleeping Muted Overflow"
	overflow.Status = protocol.SessionStopped
	overflow.Muted = false
	overflow.Unread = true

	app.projects = []*projectGroup{pg}
	app.rebuildFlatThreads()
	app.activeThreadID = pg.Threads[0].ID
	app.activeIdx = 0
	app.notifySidebar()
	app.notifyShell()

	tt := ui.NewTester(app.View, 1280, 820)

	// Expand the bottom "Settled" drawer.
	if err := tt.Click("Settled"); err != nil {
		t.Fatalf("click Settled drawer toggle: %v", err)
	}
	if !tt.HasText("Sleeping Muted Overflow") {
		t.Fatalf("expected overflow thread in Settled drawer; texts=%v", tt.Texts())
	}
	if !tt.HasText("☾") {
		t.Fatalf("expected sleeping glyph '☾' in Settled drawer row; texts=%v", tt.Texts())
	}

	rowAcc, okAcc := tt.AccessByRole(ui.RoleButton, "Sleeping Muted Overflow")
	if !okAcc || rowAcc.Bounds.W <= 0 || rowAcc.Bounds.H <= 0 {
		t.Fatalf("expected Settled row button bounds for Sleeping Muted Overflow")
	}
	moonRect, okMoon := tt.Find("☾")
	if !okMoon || moonRect.W <= 0 || moonRect.H <= 0 {
		t.Fatalf("expected rendered bounds for sleeping glyph '☾'")
	}
	if moonRect.Y < rowAcc.Bounds.Y-1 || moonRect.Y+moonRect.H > rowAcc.Bounds.Y+rowAcc.Bounds.H+1 {
		t.Fatalf("expected '☾' inside Settled row bounds %+v, got %+v", rowAcc.Bounds, moonRect)
	}

	// Capture row pixels before enabling Muted, then enable Muted and verify the bell-off icon paints pixels inside the row.
	beforeImg := tt.Image()
	overflow.Muted = true
	app.notifySidebar()
	tt.Frame()
	afterImg := tt.Image()

	x0 := max(0, int(rowAcc.Bounds.X))
	y0 := max(0, int(rowAcc.Bounds.Y))
	x1 := min(beforeImg.Bounds().Max.X, int(rowAcc.Bounds.X+rowAcc.Bounds.W))
	y1 := min(beforeImg.Bounds().Max.Y, int(rowAcc.Bounds.Y+rowAcc.Bounds.H))
	changedPixels := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			if beforeImg.RGBAAt(x, y) != afterImg.RGBAAt(x, y) {
				changedPixels++
			}
		}
	}
	if changedPixels == 0 {
		t.Fatalf("expected bell-off muted icon to paint visible pixels inside Settled row bounds %+v", rowAcc.Bounds)
	}

	// Also verify switching overflow back to SessionIdle removes '☾' and restores Age.
	overflow.Status = protocol.SessionIdle
	app.notifySidebar()
	tt.Frame()
	if tt.HasText("☾") {
		t.Fatalf("expected '☾' removed when Settled row returns to SessionIdle; texts=%v", tt.Texts())
	}
}
