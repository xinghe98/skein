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

func TestSetSessionStatePinnedPreservesUpdatedAtAndClearsOnArchive(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "skein-pin-lifecycle.db")
	st, err := store.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}

	tOld := time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)
	tNew := tOld.Add(20 * time.Minute)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID: "proj-pin", Name: "proj-pin", RootPath: t.TempDir(), DefaultBranch: "main",
		CreatedAt: tOld, UpdatedAt: tNew,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	for _, s := range []protocol.Session{
		{ID: "sess-pin-old", ProjectID: "proj-pin", Title: "Old", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto, Status: protocol.SessionIdle, CreatedAt: tOld, UpdatedAt: tOld},
		{ID: "sess-pin-new", ProjectID: "proj-pin", Title: "New", Harness: protocol.HarnessCodex, AccessMode: protocol.AccessFullAuto, Status: protocol.SessionIdle, CreatedAt: tNew, UpdatedAt: tNew},
	} {
		if err := st.CreateSession(ctx, s); err != nil {
			t.Fatalf("CreateSession %s: %v", s.ID, err)
		}
	}

	hub := NewEventHub(32)
	approvals := NewApprovalQueue(st, hub)
	orch := NewOrchestrator(OrchestratorConfig{Store: st, Hub: hub, Approvals: approvals})
	sub, unsub := hub.Subscribe(nil)

	pinTrue := true
	updated, err := orch.SetSessionState(ctx, protocol.SetSessionStateParams{
		SessionID: "sess-pin-old",
		Pinned:    &pinTrue,
	})
	if err != nil {
		t.Fatalf("SetSessionState(pinned=true): %v", err)
	}
	if !updated.Pinned || !updated.UpdatedAt.Equal(tOld) {
		t.Fatalf("expected pinned=true and UpdatedAt=%v, got pinned=%v updated=%v", tOld, updated.Pinned, updated.UpdatedAt)
	}

	select {
	case ev := <-sub.Events():
		if ev.Type != protocol.EventSessionUpdated || ev.SessionID != "sess-pin-old" {
			t.Fatalf("unexpected event: %+v", ev)
		}
		var payload protocol.Session
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatalf("unmarshal EventSessionUpdated: %v", err)
		}
		if !payload.Pinned || !payload.UpdatedAt.Equal(tOld) {
			t.Fatalf("broadcast mismatch: pinned=%v updated=%v", payload.Pinned, payload.UpdatedAt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for pinned EventSessionUpdated")
	}

	// Archiving a pinned session clears pinned and broadcasts pinned=false.
	archSess, err := orch.ArchiveSession(ctx, "sess-pin-old", true)
	if err != nil {
		t.Fatalf("ArchiveSession(true): %v", err)
	}
	if !archSess.Archived || archSess.Pinned {
		t.Fatalf("expected archived=true pinned=false, got archived=%v pinned=%v", archSess.Archived, archSess.Pinned)
	}

	unsub()
	_ = orch.Close()
	approvals.Close()
	_ = st.Close()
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

func TestSessionArchiveBroadcastsAndReplaysEventSessionUpdated(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein-archive.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj-arch",
		Name:          "proj-arch",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:              "sess-arch-1",
		ProjectID:       "proj-arch",
		Title:           "Archive Sync Session",
		Harness:         protocol.HarnessCodex,
		AccessMode:      protocol.AccessFullAuto,
		Status:          protocol.SessionRunning,
		UnreadApprovals: 2,
		CreatedAt:       now,
		UpdatedAt:       now,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Seed an initial event so AfterSeq > 0 replay is exercised.
	seedEnv, err := st.AppendEvent(ctx, "sess-arch-1", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-arch-1",
		ProjectID: "proj-arch",
		Title:     "Archive Sync Session",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("seed AppendEvent: %v", err)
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

	srv := &Server{
		store: st,
		hub:   hub,
		orch:  orch,
	}
	adminConn := &rpcConn{principal: authPrincipal{role: authRoleAdmin}}

	// Validate invalid/missing params errors.
	if _, err := orch.ArchiveSession(ctx, "   ", true); err == nil {
		t.Fatal("expected invalid params error for blank session_id")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeInvalidParams || rpcErr.ErrorCode != protocol.ErrInvalidParams {
			t.Fatalf("expected CodeInvalidParams/ErrInvalidParams, got %v", err)
		}
	}
	if _, err := orch.ArchiveSession(ctx, "sess-missing", true); err == nil {
		t.Fatal("expected not found error for missing session_id")
	} else {
		var rpcErr *protocol.RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != protocol.CodeNotFound || rpcErr.ErrorCode != protocol.ErrSessionNotFound {
			t.Fatalf("expected CodeNotFound/ErrSessionNotFound, got %v", err)
		}
	}

	sub, unsub := hub.Subscribe(nil)
	defer unsub()

	// 1. Archive via MethodSessionArchive RPC (archived=true).
	archTrue := true
	rawArchive, err := json.Marshal(SessionArchiveParams{
		SessionID: "sess-arch-1",
		Archived:  &archTrue,
	})
	if err != nil {
		t.Fatalf("marshal archive params: %v", err)
	}
	res, err := srv.routeMethod(ctx, adminConn, protocol.MethodSessionArchive, rawArchive)
	if err != nil {
		t.Fatalf("MethodSessionArchive(true): %v", err)
	}
	if okMap, ok := res.(map[string]bool); !ok || !okMap["ok"] {
		t.Fatalf("expected map[string]bool{ok:true}, got %#v", res)
	}

	// Verify broadcast on EventHub.
	var archiveEnv protocol.EventEnvelope
	select {
	case archiveEnv = <-sub.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for EventSessionUpdated on archive")
	}
	if archiveEnv.Type != protocol.EventSessionUpdated || archiveEnv.SessionID != "sess-arch-1" {
		t.Fatalf("unexpected archive event envelope: type=%s session=%s", archiveEnv.Type, archiveEnv.SessionID)
	}
	if archiveEnv.Seq <= seedEnv.Seq {
		t.Fatalf("expected archive event seq > %d, got %d", seedEnv.Seq, archiveEnv.Seq)
	}
	var archivedPayload protocol.Session
	if err := json.Unmarshal(archiveEnv.Payload, &archivedPayload); err != nil {
		t.Fatalf("unmarshal archived payload: %v", err)
	}
	if !archivedPayload.Archived {
		t.Fatalf("expected Archived=true in broadcast payload, got %+v", archivedPayload)
	}
	if archivedPayload.ProjectID != "proj-arch" {
		t.Fatalf("expected ProjectID=proj-arch in broadcast payload, got %q", archivedPayload.ProjectID)
	}
	if archivedPayload.Status == protocol.SessionRunning || archivedPayload.Status != protocol.SessionStopped {
		t.Fatalf("expected archived status to transition to stopped, got %q", archivedPayload.Status)
	}
	if archivedPayload.UnreadApprovals != 0 {
		t.Fatalf("expected UnreadApprovals=0 in archived payload, got %d", archivedPayload.UnreadApprovals)
	}

	// Verify SQLite persistence and ReplayEvents(AfterSeq > 0).
	persisted, err := st.GetSession(ctx, "sess-arch-1")
	if err != nil {
		t.Fatalf("GetSession after archive: %v", err)
	}
	if !persisted.Archived || persisted.Status != protocol.SessionStopped || persisted.UnreadApprovals != 0 {
		t.Fatalf("unexpected persisted session after archive: %+v", persisted)
	}

	replayRes, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		AfterSeq: seedEnv.Seq,
		Limit:    50,
	})
	if err != nil {
		t.Fatalf("ReplayEvents after archive: %v", err)
	}
	var sawReplayArchived bool
	for _, ev := range replayRes.Events {
		if ev.Seq == archiveEnv.Seq && ev.Type == protocol.EventSessionUpdated {
			var p protocol.Session
			if err := json.Unmarshal(ev.Payload, &p); err == nil && p.Archived && p.ProjectID == "proj-arch" && p.Status == protocol.SessionStopped {
				sawReplayArchived = true
			}
		}
	}
	if !sawReplayArchived {
		t.Fatalf("expected archive EventSessionUpdated in ReplayEvents(after=%d), got %+v", seedEnv.Seq, replayRes.Events)
	}

	// 2. Unarchive via MethodSessionArchive RPC (archived=false).
	archFalse := false
	rawUnarchive, err := json.Marshal(SessionArchiveParams{
		SessionID: "sess-arch-1",
		Archived:  &archFalse,
	})
	if err != nil {
		t.Fatalf("marshal unarchive params: %v", err)
	}
	res, err = srv.routeMethod(ctx, adminConn, protocol.MethodSessionArchive, rawUnarchive)
	if err != nil {
		t.Fatalf("MethodSessionArchive(false): %v", err)
	}
	if okMap, ok := res.(map[string]bool); !ok || !okMap["ok"] {
		t.Fatalf("expected map[string]bool{ok:true} on unarchive, got %#v", res)
	}

	var unarchiveEnv protocol.EventEnvelope
	select {
	case unarchiveEnv = <-sub.Events():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for EventSessionUpdated on unarchive")
	}
	if unarchiveEnv.Type != protocol.EventSessionUpdated || unarchiveEnv.SessionID != "sess-arch-1" {
		t.Fatalf("unexpected unarchive event envelope: type=%s session=%s", unarchiveEnv.Type, unarchiveEnv.SessionID)
	}
	if unarchiveEnv.Seq <= archiveEnv.Seq {
		t.Fatalf("expected unarchive seq > %d, got %d", archiveEnv.Seq, unarchiveEnv.Seq)
	}
	var unarchivedPayload protocol.Session
	if err := json.Unmarshal(unarchiveEnv.Payload, &unarchivedPayload); err != nil {
		t.Fatalf("unmarshal unarchived payload: %v", err)
	}
	if unarchivedPayload.Archived {
		t.Fatalf("expected Archived=false in broadcast payload, got %+v", unarchivedPayload)
	}
	if unarchivedPayload.ProjectID != "proj-arch" {
		t.Fatalf("expected ProjectID=proj-arch in unarchive broadcast payload, got %q", unarchivedPayload.ProjectID)
	}

	persistedAfterUnarchive, err := st.GetSession(ctx, "sess-arch-1")
	if err != nil {
		t.Fatalf("GetSession after unarchive: %v", err)
	}
	if persistedAfterUnarchive.Archived {
		t.Fatalf("expected Archived=false in store after unarchive, got %+v", persistedAfterUnarchive)
	}

	replayUnarchive, err := st.ReplayEvents(ctx, protocol.ReplayEventsParams{
		AfterSeq: archiveEnv.Seq,
		Limit:    50,
	})
	if err != nil {
		t.Fatalf("ReplayEvents after unarchive: %v", err)
	}
	var sawReplayUnarchived bool
	for _, ev := range replayUnarchive.Events {
		if ev.Seq == unarchiveEnv.Seq && ev.Type == protocol.EventSessionUpdated {
			var p protocol.Session
			if err := json.Unmarshal(ev.Payload, &p); err == nil && !p.Archived && p.ProjectID == "proj-arch" {
				sawReplayUnarchived = true
			}
		}
	}
	if !sawReplayUnarchived {
		t.Fatalf("expected unarchive EventSessionUpdated in ReplayEvents(after=%d), got %+v", archiveEnv.Seq, replayUnarchive.Events)
	}
}
