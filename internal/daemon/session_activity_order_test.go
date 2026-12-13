package daemon

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestDaemonSleepDiffFanoutAndAdapterMetadataPreserveUpdatedAt(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	tOlder := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	tNewer := tOlder.Add(15 * time.Minute)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-act",
		Name:          "proj-act",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     tOlder,
		UpdatedAt:     tNewer,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess-older",
		ProjectID:  "proj-act",
		WorktreeID: "wt-shared",
		Title:      "New Thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  tOlder,
		UpdatedAt:  tOlder,
	}); err != nil {
		t.Fatalf("CreateSession older: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess-newer",
		ProjectID:  "proj-act",
		WorktreeID: "wt-shared",
		Title:      "Newer Thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  tNewer,
		UpdatedAt:  tNewer,
	}); err != nil {
		t.Fatalf("CreateSession newer: %v", err)
	}

	hub := NewEventHub(32)
	approvals := NewApprovalQueue(st, hub)
	defer approvals.Close()
	orch := NewOrchestrator(OrchestratorConfig{
		Store:     st,
		Hub:       hub,
		Approvals: approvals,
	})
	defer orch.Close()

	// 1. Shared-worktree diff fan-out updates diff stats without bumping UpdatedAt.
	orch.NotifyWorktreeMutated(ctx, "wt-shared", protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-shared",
		TotalAdditions: 42,
		TotalDeletions: 8,
	})
	gotOlder, err := st.GetSession(ctx, "sess-older")
	if err != nil {
		t.Fatalf("GetSession older after diff: %v", err)
	}
	if gotOlder.Additions != 42 || gotOlder.Deletions != 8 {
		t.Fatalf("expected diff stats +42/-8, got +%d/-%d", gotOlder.Additions, gotOlder.Deletions)
	}
	if !gotOlder.UpdatedAt.Equal(tOlder) {
		t.Fatalf("NotifyWorktreeMutated bumped UpdatedAt: got %v, want %v", gotOlder.UpdatedAt, tOlder)
	}

	// 2. Adapter-emitted EventSessionUpdated (e.g. upstream auto-title / capabilities) preserves UpdatedAt.
	ls := &liveSession{
		sessionID:       "sess-older",
		projectID:       "proj-act",
		worktreeID:      "wt-shared",
		harness:         protocol.HarnessCodex,
		titleLocale:     protocol.LocaleEnUS,
		titleMetaLoaded: true,
		toolKinds:       make(map[string]string),
	}
	sink := &sessionEventSink{orch: orch, ls: ls}
	if err := sink.Emit(ctx, protocol.EventSessionUpdated, "", protocol.Session{
		ID:           "sess-older",
		Title:        "Upstream Auto Title",
		Capabilities: protocol.Capabilities{CanSteer: true, CanResume: true},
	}); err != nil {
		t.Fatalf("sink.Emit EventSessionUpdated: %v", err)
	}
	gotOlder, err = st.GetSession(ctx, "sess-older")
	if err != nil {
		t.Fatalf("GetSession older after adapter update: %v", err)
	}
	if gotOlder.Title != "Upstream Auto Title" {
		t.Fatalf("expected upstream auto-title persisted, got %q", gotOlder.Title)
	}
	if !gotOlder.UpdatedAt.Equal(tOlder) {
		t.Fatalf("adapter EventSessionUpdated bumped UpdatedAt: got %v, want %v", gotOlder.UpdatedAt, tOlder)
	}

	// 3. SleepSession transitions to SessionStopped without bumping UpdatedAt.
	slept, err := orch.SleepSession(ctx, "sess-older")
	if err != nil {
		t.Fatalf("SleepSession: %v", err)
	}
	if slept.Status != protocol.SessionStopped {
		t.Fatalf("expected SessionStopped, got %q", slept.Status)
	}
	gotOlder, err = st.GetSession(ctx, "sess-older")
	if err != nil {
		t.Fatalf("GetSession older after sleep: %v", err)
	}
	if !gotOlder.UpdatedAt.Equal(tOlder) {
		t.Fatalf("SleepSession bumped UpdatedAt: got %v, want %v", gotOlder.UpdatedAt, tOlder)
	}

	// 4. Verify ListSessions order stayed [sess-newer, sess-older] across all three operations.
	list, err := st.ListSessions(ctx, "proj-act", false)
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(list) != 2 || list[0].ID != "sess-newer" || list[1].ID != "sess-older" {
		t.Fatalf("expected stable order [sess-newer, sess-older], got %+v", []string{list[0].ID, list[1].ID})
	}
}

func TestSortLiveEventBatchPreservesSeqZeroPositionsAndEqualSeqOrder(t *testing.T) {
	batch := []protocol.EventEnvelope{
		{Seq: 0, TurnID: "ephem-0"},
		{Seq: 5, TurnID: "s5-a"},
		{Seq: 2, TurnID: "s2-a"},
		{Seq: 0, TurnID: "ephem-1"},
		{Seq: 5, TurnID: "s5-b"},
		{Seq: 2, TurnID: "s2-b"},
		{Seq: 3, TurnID: "s3"},
		{Seq: 0, TurnID: "ephem-2"},
	}

	sortLiveEventBatch(batch)

	var gotSeqs []uint64
	var gotTurns []string
	for _, ev := range batch {
		gotSeqs = append(gotSeqs, ev.Seq)
		gotTurns = append(gotTurns, ev.TurnID)
	}
	wantSeqs := []uint64{0, 2, 2, 0, 3, 5, 5, 0}
	wantTurns := []string{"ephem-0", "s2-a", "s2-b", "ephem-1", "s3", "s5-a", "s5-b", "ephem-2"}
	if !slices.Equal(gotSeqs, wantSeqs) {
		t.Fatalf("sorted seqs = %v, want %v", gotSeqs, wantSeqs)
	}
	if !slices.Equal(gotTurns, wantTurns) {
		t.Fatalf("sorted turn order = %v, want %v", gotTurns, wantTurns)
	}
}

func TestTriggerBackgroundDiffRefreshCoalescesRapidCalls(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	folderDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(folderDir, "note.txt"), []byte("v1\n"), 0o600); err != nil {
		t.Fatalf("WriteFile initial: %v", err)
	}
	tracker := office.NewFolderTracker()
	if err := tracker.CaptureBaseline(ctx, folderDir); err != nil {
		t.Fatalf("CaptureBaseline: %v", err)
	}

	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-diff-coalesce",
		Name:          "proj-diff-coalesce",
		RootPath:      folderDir,
		WorkspaceKind: protocol.WorkspaceKindFolder,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess-diff-coalesce",
		ProjectID:  "proj-diff-coalesce",
		Title:      "Diff Coalesce",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	hub := NewEventHub(32)
	sub, unsub := hub.Subscribe([]string{"sess-diff-coalesce"})
	defer unsub()

	approvals := NewApprovalQueue(st, hub)
	defer approvals.Close()
	orch := NewOrchestrator(OrchestratorConfig{
		Store:         st,
		Hub:           hub,
		Approvals:     approvals,
		FolderTracker: tracker,
	})

	ls := &liveSession{
		sessionID:    "sess-diff-coalesce",
		projectID:    "proj-diff-coalesce",
		worktreePath: folderDir,
		harness:      protocol.HarnessCodex,
		toolKinds:    make(map[string]string),
	}

	// Hold ls.diffMu so the first background diff worker blocks before running pass 1,
	// allowing deterministic coalescing of subsequent rapid refresh triggers.
	ls.diffMu.Lock()
	orch.triggerBackgroundDiffRefresh(ls, "turn-1")
	orch.triggerBackgroundDiffRefresh(ls, "turn-2")
	orch.triggerBackgroundDiffRefresh(ls, "turn-3")
	orch.triggerBackgroundDiffRefresh(ls, "")

	ls.mu.Lock()
	active := ls.diffRefreshActive
	dirty := ls.diffRefreshDirty
	pendingTurn := ls.diffPendingTurnID
	ls.mu.Unlock()
	if !active || !dirty || pendingTurn != "turn-3" {
		ls.diffMu.Unlock()
		orch.Close()
		t.Fatalf("coalesced state = (active=%v, dirty=%v, pendingTurn=%q), want (true, true, %q)", active, dirty, pendingTurn, "turn-3")
	}

	// Mutate the tracked file before releasing diffMu so the worker publishes a real diff event.
	if err := os.WriteFile(filepath.Join(folderDir, "note.txt"), []byte("v1\nv2\n"), 0o600); err != nil {
		ls.diffMu.Unlock()
		orch.Close()
		t.Fatalf("WriteFile updated: %v", err)
	}
	ls.diffMu.Unlock()

	select {
	case env := <-sub.Events():
		if env.Type != protocol.EventDiffUpdated {
			t.Fatalf("expected EventDiffUpdated, got %q", env.Type)
		}
	case <-time.After(5 * time.Second):
		orch.Close()
		t.Fatal("timed out waiting for coalesced EventDiffUpdated")
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		ls.mu.Lock()
		done := !ls.diffRefreshActive && !ls.diffRefreshDirty && ls.diffPendingTurnID == ""
		ls.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			orch.Close()
			t.Fatal("timed out waiting for diffRefreshActive to reset to false")
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Verify shutdown path (!started from goBg) never leaves diffRefreshActive stuck true.
	orch.Close()
	orch.triggerBackgroundDiffRefresh(ls, "turn-after-close")
	ls.mu.Lock()
	stuckActive := ls.diffRefreshActive
	ls.mu.Unlock()
	if stuckActive {
		t.Fatal("diffRefreshActive remained true after goBg rejected spawn on closed Orchestrator")
	}
}
