package gui

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/vim"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSidebarTypographyHierarchyParity(t *testing.T) {
	if sidebarTitleFontSize != 14 {
		t.Fatalf("sidebarTitleFontSize = %v, want 14", sidebarTitleFontSize)
	}
	if sidebarProjectHeaderSize != 14 {
		t.Fatalf("sidebarProjectHeaderSize = %v, want 14", sidebarProjectHeaderSize)
	}
	if sidebarSettledTitleFontSize != 13 {
		t.Fatalf("sidebarSettledTitleFontSize = %v, want 13", sidebarSettledTitleFontSize)
	}
	if sidebarMetaFontSize != 12 {
		t.Fatalf("sidebarMetaFontSize = %v, want 12", sidebarMetaFontSize)
	}
	if sidebarStatusFontSize != 11 {
		t.Fatalf("sidebarStatusFontSize = %v, want 11", sidebarStatusFontSize)
	}

	normalW := sidebarTitleFontWeight(false)
	recededW := sidebarTitleFontWeight(true)
	if normalW != 500 || normalW == int(style.Bold) {
		t.Fatalf("sidebarTitleFontWeight(false) = %d, want 500 (never 700 Bold)", normalW)
	}
	if recededW != 400 || recededW == int(style.Bold) {
		t.Fatalf("sidebarTitleFontWeight(true) = %d, want 400 (never 700 Bold)", recededW)
	}

	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	stoppedRead := &threadItem{ID: "t-stopped", Status: protocol.SessionStopped, Unread: false}
	stoppedUnread := &threadItem{ID: "t-stopped-unread", Status: protocol.SessionStopped, Unread: true}
	running := &threadItem{ID: "t-running", Status: protocol.SessionRunning}
	idle := &threadItem{ID: "t-idle", Status: protocol.SessionIdle}
	errThread := &threadItem{ID: "t-err", Status: protocol.SessionError}
	approvalThread := &threadItem{
		ID:              "t-appr",
		Status:          protocol.SessionWaitingApproval,
		PendingApproval: &protocol.ApprovalRequest{Title: "Confirm"},
	}

	if !isSidebarThreadReceded(app, stoppedRead, false) {
		t.Fatalf("expected unselected stopped read thread to be receded (400 Regular)")
	}
	if isSidebarThreadReceded(app, stoppedRead, true) {
		t.Fatalf("expected selected stopped thread NOT to be receded (500 Medium)")
	}
	for _, tc := range []struct {
		name string
		th   *threadItem
	}{
		{"stopped-unread", stoppedUnread},
		{"running", running},
		{"idle", idle},
		{"error", errThread},
		{"approval", approvalThread},
	} {
		if isSidebarThreadReceded(app, tc.th, false) {
			t.Fatalf("thread %s should not be receded", tc.name)
		}
	}
}

func TestSidebarKeyedRowSwitchAvoidsSidebarRebuildAndPreservesHygiene(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	if len(app.flatThreads) < 2 {
		t.Fatalf("expected at least 2 smoke threads, got %d", len(app.flatThreads))
	}
	// Ensure target thread is read so switching does not trigger unread badge mutation.
	first := app.flatThreads[0]
	second := app.flatThreads[1]
	first.Unread = false
	second.Unread = false
	app.selectActiveThread(first)

	baseNow := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	tt := ui.NewTesterWith(app.View, 1280, 800, ui.TesterOptions{Now: baseNow})
	tt.Frame()

	beforeSidebarRev := app.sidebarRev.Peek()
	beforeShellRev := app.shellRev.Peek()

	app.selectActiveThread(second)
	tt.Frame()

	if got := ensureString(&app.activeThreadIDSig).Peek(); got != second.ID {
		t.Fatalf("activeThreadIDSig = %q, want %q", got, second.ID)
	}
	if app.sidebarRev.Peek() != beforeSidebarRev {
		t.Fatalf("plain thread switch bumped sidebarRev (%d -> %d); keyed rows should update via activeThreadIDSig",
			beforeSidebarRev, app.sidebarRev.Peek())
	}
	if app.shellRev.Peek() != beforeShellRev {
		t.Fatalf("plain thread switch bumped shellRev (%d -> %d)", beforeShellRev, app.shellRev.Peek())
	}

	// Verify transitionCardInteractive enables both Colors and Pose for tactile press detents.
	tr := transitionCardInteractive()
	if !tr.Colors || !tr.Pose {
		t.Fatalf("transitionCardInteractive() = %+v, want Colors=true and Pose=true", tr)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("detected %d untracked signal reads:\n%v", len(u), u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Errorf("detected %d owned-scope signal writes:\n%v", len(w), w)
	}
	if st := tt.StaticEffects(); len(st) > 0 {
		t.Errorf("detected %d static effects:\n%v", len(st), st)
	}
	if sw := tt.StoreWrites(); len(sw) > 0 {
		t.Errorf("detected %d outside store writes:\n%v", len(sw), sw)
	}
}

func TestSampleTurnRailEntriesCapsLongThreadsAndPreservesAnchors(t *testing.T) {
	makeItems := func(n int) []timelineRowItem {
		out := make([]timelineRowItem, n)
		for i := 0; i < n; i++ {
			role := protocol.RoleUser
			if i%2 == 1 {
				role = protocol.RoleAssistant
			}
			out[i] = timelineRowItem{
				threadID: "sess-long",
				msgID:    1000 + i,
				role:     role,
			}
		}
		return out
	}

	// Under cap: preserves all items 1:1.
	shortItems := makeItems(20)
	shortEntries := sampleTurnRailEntries(shortItems, 7, maxTurnRailTicks)
	if len(shortEntries) != 20 {
		t.Fatalf("short thread len = %d, want 20", len(shortEntries))
	}
	for i, e := range shortEntries {
		if e.idx != i || e.msgID != shortItems[i].msgID {
			t.Fatalf("short entry[%d] = %+v, want idx=%d msgID=%d", i, e, i, shortItems[i].msgID)
		}
	}

	// 300 messages: capped to <= 64 ticks while always preserving 0, activeIdx, and 299.
	longItems := makeItems(300)
	for _, activeIdx := range []int{-1, 0, 1, 73, 150, 298, 299} {
		entries := sampleTurnRailEntries(longItems, activeIdx, maxTurnRailTicks)
		if len(entries) > maxTurnRailTicks {
			t.Fatalf("activeIdx=%d: len(entries)=%d > %d", activeIdx, len(entries), maxTurnRailTicks)
		}
		if len(entries) != maxTurnRailTicks {
			t.Fatalf("activeIdx=%d: len(entries)=%d, want %d", activeIdx, len(entries), maxTurnRailTicks)
		}
		if entries[0].idx != 0 {
			t.Fatalf("activeIdx=%d: first idx=%d, want 0", activeIdx, entries[0].idx)
		}
		if entries[len(entries)-1].idx != len(longItems)-1 {
			t.Fatalf("activeIdx=%d: last idx=%d, want %d", activeIdx, entries[len(entries)-1].idx, len(longItems)-1)
		}
		foundActive := activeIdx < 0 || activeIdx >= len(longItems)
		for i, e := range entries {
			if i > 0 && e.idx <= entries[i-1].idx {
				t.Fatalf("activeIdx=%d: indices not strictly increasing at %d (%d <= %d)",
					activeIdx, i, e.idx, entries[i-1].idx)
			}
			if e.msgID != longItems[e.idx].msgID || e.role != longItems[e.idx].role {
				t.Fatalf("activeIdx=%d: entry[%d] payload mismatch: %+v vs %+v",
					activeIdx, i, e, longItems[e.idx])
			}
			if e.idx == activeIdx {
				foundActive = true
			}
		}
		if !foundActive {
			t.Fatalf("activeIdx=%d was not preserved in sampled turn rail entries", activeIdx)
		}
	}
}

func TestLazyDiffPatchParsingDefersUntilDiffPanelOpens(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	app.usingLivePool = true
	app.rightPanelOpen = false
	app.rightTab = rightTabDiff

	const rawPatch = "diff --git a/pkg/foo.go b/pkg/foo.go\n" +
		"--- a/pkg/foo.go\n" +
		"+++ b/pkg/foo.go\n" +
		"@@ -1,2 +1,3 @@\n" +
		" package pkg\n" +
		"+const LazyParsed = true\n" +
		" func Foo() {}\n"

	th := &threadItem{ID: "sess-lazy-diff", Title: "Lazy diff"}
	diffPayload := protocol.DiffUpdatedPayload{
		Patch: rawPatch,
		Files: []protocol.DiffFileStat{{
			Path:      "pkg/foo.go",
			Status:    "M",
			Additions: 1,
		}},
	}

	// 1. Right panel closed: ParsePatch must be deferred.
	app.applyActiveThreadPanelData(th, diffPayload, nil, false)
	if app.diffPatchParsed {
		t.Fatalf("expected diffPatchParsed=false while right panel is closed")
	}
	if len(app.parsedPatches) != 0 {
		t.Fatalf("expected 0 parsedPatches while right panel is closed, got %d", len(app.parsedPatches))
	}
	if len(app.diffFiles) != 1 || app.diffFiles[0].Path != "pkg/foo.go" {
		t.Fatalf("expected diffFiles metadata populated immediately, got %+v", app.diffFiles)
	}

	// 2. Right panel open on Plan tab: ParsePatch still deferred on thread switch.
	app.rightPanelOpen = true
	app.rightTab = rightTabPlan
	th2 := &threadItem{ID: "sess-lazy-diff-2", Title: "Lazy diff 2"}
	app.applyActiveThreadPanelData(th2, diffPayload, nil, false)
	if app.diffPatchParsed || len(app.parsedPatches) != 0 {
		t.Fatalf("expected ParsePatch deferred while on Plan tab, parsed=%v count=%d",
			app.diffPatchParsed, len(app.parsedPatches))
	}

	// 3. Switching to Diff tab parses on demand.
	app.setRightTab(rightTabDiff)
	if !app.diffPatchParsed {
		t.Fatalf("expected diffPatchParsed=true after switching to rightTabDiff")
	}
	if len(app.parsedPatches) != 1 {
		t.Fatalf("expected 1 parsedPatch on demand, got %d", len(app.parsedPatches))
	}
	if app.diffState == nil || len(app.diffState.Hunks()) == 0 {
		t.Fatalf("expected diffState to load parsed hunks on demand")
	}

	// 4. Re-closing and toggling open via ActionToggleRightPanel parses on demand.
	app.rightPanelOpen = false
	th3 := &threadItem{ID: "sess-lazy-diff-3", Title: "Lazy diff 3"}
	app.applyActiveThreadPanelData(th3, diffPayload, nil, false)
	if app.diffPatchParsed || len(app.parsedPatches) != 0 {
		t.Fatalf("expected deferred parse on closed panel, parsed=%v count=%d",
			app.diffPatchParsed, len(app.parsedPatches))
	}
	if err := app.vim.Registry().Execute(vim.ActionToggleRightPanel, nil); err != nil {
		t.Fatalf("ActionToggleRightPanel failed: %v", err)
	}
	if !app.rightPanelOpen || !app.diffPatchParsed || len(app.parsedPatches) != 1 {
		t.Fatalf("expected ActionToggleRightPanel to parse on demand: open=%v parsed=%v patches=%d",
			app.rightPanelOpen, app.diffPatchParsed, len(app.parsedPatches))
	}
}

func TestRemoteArchiveModalSyncPrunesReactivatedAndRefreshesWhenOpen(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Now()
	app.archivedThreads = []*threadItem{
		{ID: "sess-reactivated", Title: "Reactivated elsewhere", UpdatedAt: now},
		{ID: "sess-still-archived", Title: "Still archived", UpdatedAt: now.Add(-time.Minute)},
	}

	prevActive := map[string]struct{}{
		"sess-existing": {},
	}
	nextActive := map[string]protocol.Session{
		"sess-existing":    {ID: "sess-existing"},
		"sess-reactivated": {ID: "sess-reactivated"},
	}

	beforeRev := app.archivedRev.Peek()
	app.syncArchivedModalWithActiveSessions(prevActive, nextActive)

	if len(app.archivedThreads) != 1 || app.archivedThreads[0].ID != "sess-still-archived" {
		ids := make([]string, len(app.archivedThreads))
		for i, th := range app.archivedThreads {
			ids[i] = fmt.Sprintf("%v", th.ID)
		}
		t.Fatalf("expected reactivated session pruned from archivedThreads, got %v", ids)
	}
	if app.archivedRev.Peek() == beforeRev {
		t.Fatalf("expected archivedRev bumped when reactivated session was pruned")
	}

	// Open archived modal and simulate another device archiving sess-existing (active set shrinks).
	app.openArchivedModal()
	if !app.IsArchivedModalOpen() {
		t.Fatalf("expected archived modal to be open")
	}
	beforeRefreshRev := app.archivedRev.Peek()
	prevOpenActive := map[string]struct{}{
		"sess-existing":    {},
		"sess-reactivated": {},
	}
	nextOpenActive := map[string]protocol.Session{
		"sess-reactivated": {ID: "sess-reactivated"},
	}
	app.syncArchivedModalWithActiveSessions(prevOpenActive, nextOpenActive)
	if app.archivedRev.Peek() <= beforeRefreshRev {
		t.Fatalf("expected open archived modal to trigger refresh when remote active set changed (%d -> %d)",
			beforeRefreshRev, app.archivedRev.Peek())
	}

	// When active session set is unchanged and nothing is pruned, modal does not spuriously refresh.
	unchangedRev := app.archivedRev.Peek()
	prevSame := map[string]struct{}{
		"sess-reactivated": {},
	}
	app.syncArchivedModalWithActiveSessions(prevSame, nextOpenActive)
	if app.archivedRev.Peek() != unchangedRev {
		t.Fatalf("expected no archived refresh when active session ID set did not change (%d -> %d)",
			unchangedRev, app.archivedRev.Peek())
	}
}
