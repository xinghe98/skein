package daemon

import (
	"context"
	"path/filepath"
	"testing"
	"time"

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
