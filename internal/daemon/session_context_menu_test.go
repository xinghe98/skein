package daemon

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSessionSleepSetStateAndDeleteLifecycle(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-ctx",
		Name:          "proj-ctx",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess-ctx-1",
		ProjectID:  "proj-ctx",
		Title:      "Context Menu Session",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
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

	sub, unsub := hub.Subscribe(nil)
	defer unsub()

	// 1. Toggle unread & muted -> persisted without bumping UpdatedAt.
	tVal := true
	updated, err := orch.SetSessionState(ctx, protocol.SetSessionStateParams{
		SessionID: "sess-ctx-1",
		Unread:    &tVal,
		Muted:     &tVal,
	})
	if err != nil {
		t.Fatalf("SetSessionState: %v", err)
	}
	if !updated.Unread || !updated.Muted {
		t.Fatalf("expected unread=true muted=true, got %+v", updated)
	}
	reloaded, err := st.GetSession(ctx, "sess-ctx-1")
	if err != nil || !reloaded.Unread || !reloaded.Muted {
		t.Fatalf("expected persisted unread/muted in store, got %+v err=%v", reloaded, err)
	}

	// 2. Sleep transitions status to SessionStopped.
	slept, err := orch.SleepSession(ctx, "sess-ctx-1")
	if err != nil {
		t.Fatalf("SleepSession: %v", err)
	}
	if slept.Status != protocol.SessionStopped {
		t.Fatalf("expected SessionStopped after SleepSession, got %q", slept.Status)
	}

	// 3. Delete removes session from SQLite and broadcasts EventSessionDeleted.
	if err := orch.DeleteSession(ctx, "sess-ctx-1"); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := st.GetSession(ctx, "sess-ctx-1"); err == nil {
		t.Fatal("expected GetSession to fail after DeleteSession")
	}

	sawDeleted := false
	deadline := time.After(2 * time.Second)
	for !sawDeleted {
		select {
		case ev := <-sub.Events():
			if ev.Type == protocol.EventSessionDeleted && ev.SessionID == "sess-ctx-1" {
				sawDeleted = true
			}
		case <-deadline:
			t.Fatal("timed out waiting for EventSessionDeleted on EventHub")
		}
	}
}
