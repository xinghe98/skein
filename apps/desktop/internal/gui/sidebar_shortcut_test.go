package gui_test

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/apps/desktop/internal/gui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func newSidebarShortcutFixtures(t *testing.T) (*reviewMockServer, []string, []string) {
	t.Helper()
	now := time.Now().UTC()
	srv := newReviewMockServer()
	srv.projects = []protocol.Project{
		{ID: "proj-alpha", HostID: srv.hostID, Name: "Alpha", RootPath: "/ws/alpha", DefaultBranch: "main"},
		{ID: "proj-beta", HostID: srv.hostID, Name: "Beta", RootPath: "/ws/beta", DefaultBranch: "main"},
	}
	srv.worktrees["proj-alpha"] = []protocol.WorktreeInfo{
		{ID: "wt-a", ProjectID: "proj-alpha", Name: "main", Path: "/ws/alpha", Branch: "main"},
	}
	srv.worktrees["proj-beta"] = []protocol.WorktreeInfo{
		{ID: "wt-b", ProjectID: "proj-beta", Name: "main", Path: "/ws/beta", Branch: "main"},
	}

	var alphaIDs, betaIDs []string
	// 5 threads in Alpha (most recent first: alpha-1 .. alpha-5)
	for i := 1; i <= 5; i++ {
		id := fmt.Sprintf("alpha-%d", i)
		alphaIDs = append(alphaIDs, id)
		status := protocol.SessionIdle
		if i == 5 {
			status = protocol.SessionRunning
		}
		ts := now.Add(-time.Duration(i) * time.Minute)
		srv.sessions = append(srv.sessions, protocol.Session{
			ID:        id,
			ProjectID: "proj-alpha",
			HostID:    srv.hostID,
			WorktreeID: "wt-a",
			Title:     fmt.Sprintf("Alpha Thread %d", i),
			Harness:   protocol.HarnessCodex,
			Status:    status,
			CreatedAt: ts,
			UpdatedAt: ts,
		})
	}
	// 6 threads in Beta (total 11 threads -> slots 1..9 cover alpha-1..5 + beta-1..4; beta-5 & beta-6 have no badge)
	for i := 1; i <= 6; i++ {
		id := fmt.Sprintf("beta-%d", i)
		betaIDs = append(betaIDs, id)
		ts := now.Add(-time.Duration(10+i) * time.Minute)
		srv.sessions = append(srv.sessions, protocol.Session{
			ID:        id,
			ProjectID: "proj-beta",
			HostID:    srv.hostID,
			WorktreeID: "wt-b",
			Title:     fmt.Sprintf("Beta Thread %d", i),
			Harness:   protocol.HarnessOpenCode,
			Status:    protocol.SessionIdle,
			CreatedAt: ts,
			UpdatedAt: ts,
		})
	}
	return srv, alphaIDs, betaIDs
}

func expectedSlotHint(slot int) string {
	if runtime.GOOS == "darwin" {
		return fmt.Sprintf("⌘%d", slot)
	}
	return fmt.Sprintf("Ctrl+%d", slot)
}

func digitUIKey(slot int) ui.Key {
	return ui.Key1 + ui.Key(slot-1)
}

func hasShortcutBadge(tt *ui.Tester, slot int) bool {
	return tt.HasText(expectedSlotHint(slot))
}

func TestSidebarCtrl1To9SwitchesSessionsAndRendersBadges(t *testing.T) {
	srv, alphaIDs, betaIDs := newSidebarShortcutFixtures(t)
	pool := connectReviewPool(t, srv)

	app := gui.New(gui.Options{
		Headless:      true,
		InitialLocale: "zh-CN",
		Pool:          pool,
	})
	defer app.Close()

	tt := ui.NewTester(app.View, 1440, 900)
	waitForCondition(t, tt, 3*time.Second, func() bool {
		return tt.HasText("Alpha Thread 1") && tt.HasText("Beta Thread 4")
	}, "sidebar threads hydrated")

	// 1. Verify sidebar renders 1..9 shortcut keycap hints (with platform tooltip/label).
	for slot := 1; slot <= 9; slot++ {
		if !hasShortcutBadge(tt, slot) {
			t.Fatalf("expected sidebar shortcut badge %q in rendered sidebar; texts=%v", expectedSlotHint(slot), tt.Texts())
		}
	}

	// Expected top-to-bottom visible order in default Projects view:
	// slots 1..5 -> alpha-1..alpha-5, slots 6..9 -> beta-1..beta-4.
	expectedOrder := append(append([]string{}, alphaIDs...), betaIDs[:4]...)

	// 2. Vim NORMAL mode: Ctrl+1..9 (ui.Cmd == Ctrl on Windows/Linux, Super on macOS) switches directly.
	for _, slot := range []int{3, 7, 9, 1} {
		tt.Key(ui.Cmd, digitUIKey(slot))
		tt.Frame()
		wantID := expectedOrder[slot-1]
		if got := app.ActiveThreadID(); got != wantID {
			t.Fatalf("NORMAL mode slot %d: ActiveThreadID() = %q, want %q", slot, got, wantID)
		}
	}

	// 3. Vim INSERT mode (composer focused): Ctrl+6 switches directly without losing unsent draft.
	tt.Type("i")
	if app.Vim().Mode() != vim.ModeInsert || app.Vim().Context() != vim.CtxComposer {
		t.Fatalf("expected ModeInsert/CtxComposer, got %s/%s", app.Vim().Mode(), app.Vim().Context())
	}
	tt.Type("unsent draft")
	tt.Key(ui.Cmd, ui.Key6)
	tt.Frame()
	if got := app.ActiveThreadID(); got != betaIDs[0] {
		t.Fatalf("INSERT mode slot 6: ActiveThreadID() = %q, want %q", got, betaIDs[0])
	}
	// Switch back to slot 1 and confirm the draft persisted.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if got := app.ActiveThreadID(); got != alphaIDs[0] {
		t.Fatalf("INSERT mode back to slot 1: ActiveThreadID() = %q, want %q", got, alphaIDs[0])
	}
	if draft := app.ComposerDraft(); draft != "unsent draft" {
		t.Fatalf("expected draft preserved across Ctrl+1..9 switches, got %q", draft)
	}
	tt.Key(0, ui.KeyEscape)

	// 4. Collapsing Alpha shifts Beta threads into slots 1..6; out-of-range Ctrl+9 is a safe no-op.
	if err := tt.Click("Alpha"); err != nil {
		t.Fatalf("click Alpha project toggle: %v", err)
	}
	tt.Frame()
	if hasShortcutBadge(tt, 7) {
		t.Fatalf("expected only 6 shortcut badges after collapsing Alpha (6 visible Beta threads), but found %s", expectedSlotHint(7))
	}
	tt.Key(ui.Cmd, ui.Key2)
	tt.Frame()
	if got := app.ActiveThreadID(); got != betaIDs[1] {
		t.Fatalf("after collapsing Alpha, slot 2 = %q, want %q", got, betaIDs[1])
	}
	// Out-of-range slot 9 must not change active thread.
	tt.Key(ui.Cmd, ui.Key9)
	tt.Frame()
	if got := app.ActiveThreadID(); got != betaIDs[1] {
		t.Fatalf("out-of-range slot 9 mutated ActiveThreadID to %q, want unchanged %q", got, betaIDs[1])
	}

	// Re-expand Alpha for remaining checks.
	if err := tt.Click("Alpha"); err != nil {
		t.Fatalf("re-expand Alpha: %v", err)
	}
	tt.Frame()

	// 5. Standard (non-Vim) mode: Ctrl+4 switches directly.
	if err := app.Vim().Registry().Execute(vim.ActionToggleVimMode, nil); err != nil {
		t.Fatalf("toggle vim mode off: %v", err)
	}
	tt.Frame()
	if app.VimEnabled() {
		t.Fatal("expected Standard mode (vim_mode=false)")
	}
	tt.Key(ui.Cmd, ui.Key4)
	tt.Frame()
	if got := app.ActiveThreadID(); got != alphaIDs[3] {
		t.Fatalf("Standard mode slot 4: ActiveThreadID() = %q, want %q", got, alphaIDs[3])
	}

	// 6. Modal guard: while Quick Picker or Delete Confirmation modal is open, Ctrl+1..9 must not switch session behind it.
	if err := app.Vim().Registry().Execute(vim.ActionPickerOpen, nil); err != nil {
		t.Fatalf("open picker: %v", err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if got := app.ActiveThreadID(); got != alphaIDs[3] {
		t.Fatalf("Ctrl+1 while picker open switched ActiveThreadID to %q, want unchanged %q", got, alphaIDs[3])
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Delete Confirmation modal guard (both Standard mode & Vim mode + direct ActionRegistry call).
	if err := app.Vim().Registry().Execute(vim.ActionSessionDelete, nil); err != nil {
		t.Fatalf("open delete confirmation modal: %v", err)
	}
	tt.Frame()
	if !app.IsDeleteConfirmOpen() {
		t.Fatal("expected Delete Session confirmation modal open before testing Ctrl+1..9 modal guard")
	}
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if got := app.ActiveThreadID(); got != alphaIDs[3] {
		t.Fatalf("Ctrl+1 while delete confirmation open switched ActiveThreadID to %q, want unchanged %q", got, alphaIDs[3])
	}
	if err := app.Vim().Registry().Execute(vim.ActionSessionSelect2, nil); err != nil {
		t.Fatalf("execute ActionSessionSelect2 while delete confirm open: %v", err)
	}
	tt.Frame()
	if got := app.ActiveThreadID(); got != alphaIDs[3] {
		t.Fatalf("direct ActionSessionSelect2 while delete confirmation open switched ActiveThreadID to %q, want unchanged %q", got, alphaIDs[3])
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.IsDeleteConfirmOpen() {
		t.Fatal("expected Escape to dismiss Delete Session confirmation modal")
	}
	// After dismissing delete confirmation modal, Ctrl+1 works again.
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if got := app.ActiveThreadID(); got != alphaIDs[0] {
		t.Fatalf("Ctrl+1 after dismissing delete confirmation = %q, want %q", got, alphaIDs[0])
	}

	// 7. Attention view ordering: main threads (idle/attention) appear above Working drawer threads.
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewAttention, nil); err != nil {
		t.Fatalf("switch to Attention view: %v", err)
	}
	tt.Frame()
	// alpha-5 is SessionRunning (Working drawer at bottom); slots 1..4 are alpha-1..4, slots 5..9 are beta-1..5.
	tt.Key(ui.Cmd, ui.Key5)
	tt.Frame()
	if got := app.ActiveThreadID(); got != betaIDs[0] {
		t.Fatalf("Attention view slot 5: ActiveThreadID() = %q, want %q (working alpha-5 sits below main list)", got, betaIDs[0])
	}

	// 8. Unbinding <Cmd-1> via keymap.toml hides badge #1 and disables Ctrl+1.
	unbindTOML := []byte(`
[[bind]]
mode = "NORMAL"
context = "global"
keys = "<Cmd-1>"
unbind = true

[[bind]]
mode = "INSERT"
context = "global"
keys = "<Cmd-1>"
unbind = true
`)
	if diags, err := app.Vim().LoadTOML(unbindTOML, nil); err != nil || len(diags) > 0 {
		t.Fatalf("LoadTOML unbind <Cmd-1> failed: err=%v diags=%+v", err, diags)
	}
	// Force sidebar redraw via theme/view refresh (same path as keymap reload).
	if err := app.Vim().Registry().Execute(vim.ActionSidebarViewProjects, nil); err != nil {
		t.Fatalf("switch back to Projects view: %v", err)
	}
	tt.Frame()
	if hasShortcutBadge(tt, 1) {
		t.Fatalf("expected %s badge hidden after unbinding <Cmd-1>", expectedSlotHint(1))
	}
	if !hasShortcutBadge(tt, 2) {
		t.Fatalf("expected %s badge still visible after unbinding only <Cmd-1>", expectedSlotHint(2))
	}
	prev := app.ActiveThreadID()
	tt.Key(ui.Cmd, ui.Key1)
	tt.Frame()
	if got := app.ActiveThreadID(); got != prev {
		t.Fatalf("unbound Ctrl+1 still switched ActiveThreadID from %q to %q", prev, got)
	}
}
