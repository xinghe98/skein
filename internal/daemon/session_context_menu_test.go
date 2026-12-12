package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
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

func TestSetSessionStatePreservesUpdatedAtAndOrderAcrossRestart(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "skein-prefs-order.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}

	tOld := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	tNew := tOld.Add(15 * time.Minute)

	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-order",
		Name:          "proj-order",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     tOld,
		UpdatedAt:     tNew,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess-order-old",
		ProjectID:  "proj-order",
		Title:      "Old Thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  tOld,
		UpdatedAt:  tOld,
	}); err != nil {
		t.Fatalf("CreateSession old: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:         "sess-order-new",
		ProjectID:  "proj-order",
		Title:      "New Thread",
		Harness:    protocol.HarnessCodex,
		AccessMode: protocol.AccessFullAuto,
		Status:     protocol.SessionIdle,
		CreatedAt:  tNew,
		UpdatedAt:  tNew,
	}); err != nil {
		t.Fatalf("CreateSession new: %v", err)
	}

	hub := NewEventHub(32)
	approvals := NewApprovalQueue(st, hub)
	orch := NewOrchestrator(OrchestratorConfig{
		Store:     st,
		Hub:       hub,
		Approvals: approvals,
	})

	sub, unsub := hub.Subscribe(nil)

	tVal := true
	updated, err := orch.SetSessionState(ctx, protocol.SetSessionStateParams{
		SessionID: "sess-order-old",
		Unread:    &tVal,
		Muted:     &tVal,
	})
	if err != nil {
		t.Fatalf("SetSessionState: %v", err)
	}
	if !updated.Unread || !updated.Muted {
		t.Fatalf("expected unread=true muted=true, got %+v", updated)
	}
	if !updated.UpdatedAt.Equal(tOld) {
		t.Fatalf("SetSessionState changed UpdatedAt: got %v, want %v", updated.UpdatedAt, tOld)
	}

	// Verify EventSessionUpdated was broadcast with unread/muted and original UpdatedAt.
	select {
	case ev := <-sub.Events():
		if ev.Type != protocol.EventSessionUpdated || ev.SessionID != "sess-order-old" {
			t.Fatalf("unexpected event: type=%s session=%s", ev.Type, ev.SessionID)
		}
		var payload protocol.Session
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("unmarshal EventSessionUpdated: %v", err)
		}
		if !payload.Unread || !payload.Muted || !payload.UpdatedAt.Equal(tOld) {
			t.Fatalf("broadcast EventSessionUpdated mismatch: %+v (want unread=true muted=true updated=%v)", payload, tOld)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for EventSessionUpdated")
	}

	unsub()
	_ = orch.Close()
	approvals.Close()
	if err := st.Close(); err != nil {
		t.Fatalf("store.Close: %v", err)
	}

	// Reopen from disk to prove SQLite updated_at_ms and ListSessions sort order were preserved.
	reopened, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()

	list, err := reopened.ListSessions(ctx, "proj-order", false)
	if err != nil {
		t.Fatalf("ListSessions after reopen: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(list))
	}
	if list[0].ID != "sess-order-new" || list[1].ID != "sess-order-old" {
		t.Fatalf("session ordering drifted after SetSessionState: got [%s, %s], want [sess-order-new, sess-order-old]",
			list[0].ID, list[1].ID)
	}
	if !list[1].UpdatedAt.Equal(tOld) {
		t.Fatalf("persisted updated_at_ms drifted: got %v, want %v", list[1].UpdatedAt, tOld)
	}
	if !list[1].Unread || !list[1].Muted {
		t.Fatalf("persisted prefs missing after reopen: %+v", list[1])
	}
}

func TestSleepSessionDuringWaitingApprovalRaceStaysStopped(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein-sleep-race.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-race",
		Name:          "proj-race",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	hub := NewEventHub(256)
	approvals := NewApprovalQueue(st, hub)
	defer approvals.Close()
	orch := NewOrchestrator(OrchestratorConfig{
		Store:     st,
		Hub:       hub,
		Approvals: approvals,
	})
	defer orch.Close()

	// Run multiple iterations, including concurrent context cancellation racing with SleepSession,
	// to verify under -race that approval fallback deny can never overwrite SessionStopped back to running.
	for iter := 0; iter < 10; iter++ {
		sessID := fmt.Sprintf("sess-race-%d", iter)
		apprID := fmt.Sprintf("apr-race-%d", iter)
		if err := st.CreateSession(ctx, protocol.Session{
			ID:         sessID,
			ProjectID:  "proj-race",
			Title:      "Waiting Approval Race",
			Harness:    protocol.HarnessCodex,
			AccessMode: protocol.AccessAsk,
			Status:     protocol.SessionRunning,
			CreatedAt:  now,
			UpdatedAt:  now,
		}); err != nil {
			t.Fatalf("iter %d: CreateSession: %v", iter, err)
		}

		reqCtx, reqCancel := context.WithCancel(ctx)
		reqDone := make(chan error, 1)
		go func() {
			_, rErr := approvals.RequestApproval(reqCtx, protocol.ApprovalRequest{
				ApprovalID: apprID,
				SessionID:  sessID,
				TurnID:     fmt.Sprintf("turn-%d", iter),
				ToolCallID: fmt.Sprintf("tc-%d", iter),
				Kind:       protocol.ApprovalCommand,
				Command:    "git push --force",
			})
			reqDone <- rErr
		}()

		// Wait until approval is persisted and session is in waiting_approval.
		deadline := time.Now().Add(2 * time.Second)
		for {
			s, gErr := st.GetSession(ctx, sessID)
			if gErr == nil && s.Status == protocol.SessionWaitingApproval && len(approvals.ListPending(sessID)) == 1 {
				break
			}
			if time.Now().After(deadline) {
				reqCancel()
				t.Fatalf("iter %d: timed out waiting for waiting_approval state", iter)
			}
			time.Sleep(2 * time.Millisecond)
		}

		// On odd iterations also cancel reqCtx concurrently with SleepSession to stress-test
		// RequestApproval's async expireEntryWithCleanup racing against SleepSession.
		var wg sync.WaitGroup
		if iter%2 == 1 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				reqCancel()
			}()
		}

		slept, sleepErr := orch.SleepSession(ctx, sessID)
		if sleepErr != nil {
			reqCancel()
			t.Fatalf("iter %d: SleepSession: %v", iter, sleepErr)
		}
		if slept.Status != protocol.SessionStopped {
			reqCancel()
			t.Fatalf("iter %d: SleepSession returned status %q, want stopped", iter, slept.Status)
		}

		select {
		case rErr := <-reqDone:
			if rErr == nil {
				t.Fatalf("iter %d: expected RequestApproval error on sleep cancellation", iter)
			}
			if !errors.Is(rErr, context.Canceled) {
				var rpcErr *protocol.RPCError
				if !errors.As(rErr, &rpcErr) || rpcErr.ErrorCode != protocol.ErrApprovalExpired {
					t.Fatalf("iter %d: unexpected RequestApproval error: %v", iter, rErr)
				}
			}
		case <-time.After(2 * time.Second):
			reqCancel()
			t.Fatalf("iter %d: timed out waiting for RequestApproval to unblock", iter)
		}
		wg.Wait()
		reqCancel()

		if pending := approvals.ListPending(sessID); len(pending) != 0 {
			t.Fatalf("iter %d: expected 0 pending approvals after sleep, got %d", iter, len(pending))
		}

		persisted, err := st.GetSession(ctx, sessID)
		if err != nil {
			t.Fatalf("iter %d: GetSession: %v", iter, err)
		}
		if persisted.Status != protocol.SessionStopped {
			t.Fatalf("iter %d: persisted status = %q, want stopped (clobbered by late approval resolution!)", iter, persisted.Status)
		}
		if persisted.UnreadApprovals != 0 {
			t.Fatalf("iter %d: persisted unread_approvals = %d, want 0", iter, persisted.UnreadApprovals)
		}

		digest, err := st.GetSessionDigest(ctx, sessID)
		if err != nil {
			t.Fatalf("iter %d: GetSessionDigest: %v", iter, err)
		}
		if digest.Status != protocol.SessionStopped || digest.PendingApproval != nil {
			t.Fatalf("iter %d: unexpected digest after sleep: %+v", iter, digest)
		}
	}
}
