package client_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPoolArchiveListAndReactivateKeepsSnapshotActiveOnly(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-arch", "arch-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-arch",
		Name:    "arch-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-arch"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	proj, err := pool.OpenProject(ctx, "host-arch", "/repo/arch", "arch")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	s1, err := pool.CreateSession(ctx, "host-arch", protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Active Session",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession s1: %v", err)
	}
	s2, err := pool.CreateSession(ctx, "host-arch", protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Archived Session",
		Harness:   protocol.HarnessOMP,
	})
	if err != nil {
		t.Fatalf("CreateSession s2: %v", err)
	}

	// Archive s2: removed from active StateSnapshot.Sessions.
	if err := pool.ArchiveSession(ctx, "host-arch", s2.ID, true); err != nil {
		t.Fatalf("ArchiveSession(true): %v", err)
	}
	snap := pool.Snapshot()
	if _, ok := snap.Sessions[s2.ID]; ok {
		t.Fatalf("expected archived session %q absent from StateSnapshot.Sessions", s2.ID)
	}
	if _, ok := snap.Sessions[s1.ID]; !ok {
		t.Fatalf("expected active session %q still in StateSnapshot.Sessions", s1.ID)
	}

	// ListSessions(..., includeArchived=true) returns s2 with Archived=true
	// WITHOUT polluting StateSnapshot.Sessions!
	all, err := pool.ListSessions(ctx, "host-arch", "", true)
	if err != nil {
		t.Fatalf("ListSessions(includeArchived=true): %v", err)
	}
	var foundArchived bool
	for _, s := range all {
		if s.ID == s2.ID {
			foundArchived = s.Archived
		}
	}
	if !foundArchived {
		t.Fatalf("expected ListSessions(includeArchived=true) to return %q with Archived=true, got %+v", s2.ID, all)
	}
	if _, polluted := pool.Snapshot().Sessions[s2.ID]; polluted {
		t.Fatalf("ListSessions(includeArchived=true) must NOT insert archived session %q into StateSnapshot.Sessions", s2.ID)
	}

	// Reactivating s2 (ArchiveSession(..., false)) restores it immediately into StateSnapshot.Sessions!
	if err := pool.ArchiveSession(ctx, "host-arch", s2.ID, false); err != nil {
		t.Fatalf("ArchiveSession(false): %v", err)
	}
	snapAfterRestore := pool.Snapshot()
	restored, ok := snapAfterRestore.Sessions[s2.ID]
	if !ok {
		t.Fatalf("expected reactivated session %q back in StateSnapshot.Sessions", s2.ID)
	}
	if restored.Archived {
		t.Fatalf("expected reactivated session %q to have Archived=false", s2.ID)
	}
}

func TestPoolCrossClientArchiveAndUnarchiveSyncViaEvents(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-sync", "sync-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	poolA := client.NewPool(client.PoolOptions{})
	defer func() { _ = poolA.Close() }()
	poolB := client.NewPool(client.PoolOptions{})
	defer func() { _ = poolB.Close() }()

	host := protocol.HostInfo{
		ID:      "host-sync",
		Name:    "sync-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}
	for _, p := range []*client.Pool{poolA, poolB} {
		if err := p.AddHost(host, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := p.ConnectHost(ctx, host.ID); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}
	}

	proj, err := poolA.OpenProject(ctx, host.ID, "/repo/sync", "sync")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	s1, err := poolA.CreateSession(ctx, host.ID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Keep Active",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession s1: %v", err)
	}
	s2, err := poolA.CreateSession(ctx, host.ID, protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Archive Target",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession s2: %v", err)
	}

	// Hydrate Client B with both active sessions.
	if _, err := poolB.ListSessions(ctx, host.ID, "", false); err != nil {
		t.Fatalf("poolB.ListSessions: %v", err)
	}
	if _, ok := poolB.Snapshot().Sessions[s2.ID]; !ok {
		t.Fatalf("expected poolB to hold active session %q before archive", s2.ID)
	}

	// Client A archives s2 and daemon pushes EventSessionUpdated{Archived: true}.
	if err := poolA.ArchiveSession(ctx, host.ID, s2.ID, true); err != nil {
		t.Fatalf("poolA.ArchiveSession(true): %v", err)
	}
	archivedSess := s2
	archivedSess.Archived = true
	archivedSess.Status = protocol.SessionStopped
	mock.appendEvent(s2.ID, "", protocol.EventSessionUpdated, archivedSess)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snapB := poolB.Snapshot()
		if _, ok := snapB.Sessions[s2.ID]; !ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	snapB := poolB.Snapshot()
	if _, stillPresent := snapB.Sessions[s2.ID]; stillPresent {
		t.Fatalf("expected poolB to evict archived session %q upon EventSessionUpdated", s2.ID)
	}
	if _, ok := snapB.Sessions[s1.ID]; !ok {
		t.Fatalf("expected poolB to keep unaffected active session %q", s1.ID)
	}

	// Client A unarchives s2 and daemon pushes EventSessionUpdated{Archived: false}.
	if err := poolA.ArchiveSession(ctx, host.ID, s2.ID, false); err != nil {
		t.Fatalf("poolA.ArchiveSession(false): %v", err)
	}
	unarchivedSess := s2
	unarchivedSess.Archived = false
	unarchivedSess.Status = protocol.SessionStopped
	mock.appendEvent(s2.ID, "", protocol.EventSessionUpdated, unarchivedSess)

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if restored, ok := poolB.Snapshot().Sessions[s2.ID]; ok && !restored.Archived {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	restored, ok := poolB.Snapshot().Sessions[s2.ID]
	if !ok {
		t.Fatalf("expected poolB to restore unarchived session %q upon EventSessionUpdated", s2.ID)
	}
	if restored.Archived {
		t.Fatalf("expected restored session %q to have Archived=false", s2.ID)
	}
}

func TestPoolListSessionsPrunesOmittedSessions(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token1, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken 1: %v", err)
	}
	token2, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken 2: %v", err)
	}

	mock1 := newMockDaemonServer("host-prune-1", "prune-box-1", token1, nil)
	mock1.onProjectOpen = func(rootPath, name string) (any, *protocol.RPCError) {
		proj := protocol.Project{
			ID:            "proj-" + name,
			HostID:        mock1.hostID,
			Name:          name,
			RootPath:      rootPath,
			DefaultBranch: "main",
			CreatedAt:     time.Now().UTC(),
			UpdatedAt:     time.Now().UTC(),
		}
		mock1.mu.Lock()
		mock1.projects[proj.ID] = proj
		mock1.mu.Unlock()
		return proj, nil
	}
	srv1 := startMockHTTPServer(t, mock1)
	wsURL1 := "ws://" + strings.TrimPrefix(srv1.URL, "http://") + "/ws"

	mock2 := newMockDaemonServer("host-prune-2", "prune-box-2", token2, nil)
	srv2 := startMockHTTPServer(t, mock2)
	wsURL2 := "ws://" + strings.TrimPrefix(srv2.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-prune-1",
		Name:    "prune-box-1",
		Mode:    protocol.TransportLocal,
		Address: wsURL1,
	}, token1); err != nil {
		t.Fatalf("AddHost 1: %v", err)
	}
	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-prune-2",
		Name:    "prune-box-2",
		Mode:    protocol.TransportLocal,
		Address: wsURL2,
	}, token2); err != nil {
		t.Fatalf("AddHost 2: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-prune-1"); err != nil {
		t.Fatalf("ConnectHost 1: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-prune-2"); err != nil {
		t.Fatalf("ConnectHost 2: %v", err)
	}

	projA, err := pool.OpenProject(ctx, "host-prune-1", "/repo/a", "repo-a")
	if err != nil {
		t.Fatalf("OpenProject A: %v", err)
	}
	projB, err := pool.OpenProject(ctx, "host-prune-1", "/repo/b", "repo-b")
	if err != nil {
		t.Fatalf("OpenProject B: %v", err)
	}
	projOtherHost, err := pool.OpenProject(ctx, "host-prune-2", "/repo/other", "repo-other")
	if err != nil {
		t.Fatalf("OpenProject other host: %v", err)
	}

	sKeep, err := pool.CreateSession(ctx, "host-prune-1", protocol.CreateSessionParams{
		ProjectID: projA.ID,
		Title:     "Keep A",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession sKeep: %v", err)
	}
	sDropA, err := pool.CreateSession(ctx, "host-prune-1", protocol.CreateSessionParams{
		ProjectID: projA.ID,
		Title:     "Drop A",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession sDropA: %v", err)
	}
	sDropB, err := pool.CreateSession(ctx, "host-prune-1", protocol.CreateSessionParams{
		ProjectID: projB.ID,
		Title:     "Drop B",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession sDropB: %v", err)
	}
	sOtherHost, err := pool.CreateSession(ctx, "host-prune-2", protocol.CreateSessionParams{
		ProjectID: projOtherHost.ID,
		Title:     "Other Host Session",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession sOtherHost: %v", err)
	}

	// Silently archive sDropA and sDropB on mock1 WITHOUT emitting EventSessionUpdated.
	mock1.mu.Lock()
	mock1.archived[sDropA.ID] = true
	mock1.archived[sDropB.ID] = true
	mock1.mu.Unlock()

	var notifyCount atomic.Int32
	unsub := pool.Subscribe(func() {
		notifyCount.Add(1)
	})
	defer unsub()

	// Scoped ListSessions(projA, includeArchived=false) prunes sDropA ONLY, preserving sKeep, sDropB (different project), and sOtherHost (different host).
	if _, err := pool.ListSessions(ctx, "host-prune-1", projA.ID, false); err != nil {
		t.Fatalf("ListSessions(projA, false): %v", err)
	}
	if notifyCount.Load() == 0 {
		t.Fatal("expected subscriber notification on ListSessions prune")
	}
	snap := pool.Snapshot()
	if _, ok := snap.Sessions[sDropA.ID]; ok {
		t.Fatalf("expected omitted session %q to be pruned for project %q", sDropA.ID, projA.ID)
	}
	if _, ok := snap.Sessions[sKeep.ID]; !ok {
		t.Fatalf("expected active session %q to remain", sKeep.ID)
	}
	if _, ok := snap.Sessions[sDropB.ID]; !ok {
		t.Fatalf("expected session %q from unscoped project %q to remain until global/project list", sDropB.ID, projB.ID)
	}
	if _, ok := snap.Sessions[sOtherHost.ID]; !ok {
		t.Fatalf("expected session %q from other host to remain", sOtherHost.ID)
	}

	// Unscoped ListSessions("", includeArchived=false) prunes sDropB on host-prune-1 while preserving sKeep and sOtherHost.
	if _, err := pool.ListSessions(ctx, "host-prune-1", "", false); err != nil {
		t.Fatalf("ListSessions('', false): %v", err)
	}
	snap = pool.Snapshot()
	if _, ok := snap.Sessions[sDropB.ID]; ok {
		t.Fatalf("expected omitted session %q to be pruned by host-wide ListSessions", sDropB.ID)
	}
	if _, ok := snap.Sessions[sKeep.ID]; !ok {
		t.Fatalf("expected active session %q to remain after host-wide ListSessions", sKeep.ID)
	}
	if _, ok := snap.Sessions[sOtherHost.ID]; !ok {
		t.Fatalf("expected other-host session %q to remain after host-wide ListSessions", sOtherHost.ID)
	}
}

func TestPoolSessionPanelStateLookupAndCloning(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-panel", "panel-box", token, nil)
	srv := startMockHTTPServer(t, mock)
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-panel",
		Name:    "panel-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-panel"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Empty lookup returns false/false.
	if _, hasDiff, _, hasPlan := pool.SessionPanelState("missing", "wt-missing"); hasDiff || hasPlan {
		t.Fatalf("expected hasDiff=false hasPlan=false for missing session, got hasDiff=%v hasPlan=%v", hasDiff, hasPlan)
	}

	modAt := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	mock.appendEvent("sess-a", "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-shared",
		Patch:          "--- a/a.go\n+++ b/a.go\n",
		TotalAdditions: 5,
		TotalDeletions: 1,
		Files: []protocol.DiffFileStat{
			{Path: "a.go", Additions: 5, Deletions: 1, ModifiedAt: &modAt},
		},
	})
	mock.appendEvent("sess-a", "", protocol.EventPlanUpdated, protocol.PlanUpdatedPayload{
		Steps: []protocol.PlanStep{
			{ID: "step_1", Title: "Audit archive path", Status: "done"},
			{ID: "step_2", Title: "Verify panel lookup", Status: "in_progress"},
		},
	})

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, hd, _, hp := pool.SessionPanelState("sess-a", "wt-shared")
		if hd && hp {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 1. Direct session lookup returns both diff and plan.
	diff, hasDiff, plan, hasPlan := pool.SessionPanelState("sess-a", "wt-shared")
	if !hasDiff || !hasPlan {
		t.Fatalf("expected hasDiff=true hasPlan=true for sess-a, got hasDiff=%v hasPlan=%v", hasDiff, hasPlan)
	}
	if diff.WorktreeID != "wt-shared" || len(diff.Files) != 1 || diff.Files[0].Path != "a.go" {
		t.Fatalf("unexpected direct diff: %+v", diff)
	}
	if len(plan) != 2 || plan[0].Title != "Audit archive path" || plan[1].Status != "in_progress" {
		t.Fatalf("unexpected direct plan: %+v", plan)
	}

	// Mutating returned slices/pointers must not corrupt internal pool state.
	diff.Files[0].Path = "mutated.go"
	*diff.Files[0].ModifiedAt = modAt.Add(time.Hour)
	plan[0].Title = "mutated"

	diffAgain, _, planAgain, _ := pool.SessionPanelState("sess-a", "wt-shared")
	if diffAgain.Files[0].Path != "a.go" || !diffAgain.Files[0].ModifiedAt.Equal(modAt) {
		t.Fatalf("SessionPanelState did not deep-clone diff.Files: %+v", diffAgain.Files[0])
	}
	if planAgain[0].Title != "Audit archive path" {
		t.Fatalf("SessionPanelState did not clone plan slice: %+v", planAgain)
	}

	// 2. Worktree fallback: sess-b shares wt-shared without its own diff or plan.
	fbDiff, fbHasDiff, fbPlan, fbHasPlan := pool.SessionPanelState("sess-b", "wt-shared")
	if !fbHasDiff {
		t.Fatal("expected worktree fallback diff for sess-b on wt-shared")
	}
	if fbHasPlan || len(fbPlan) != 0 {
		t.Fatalf("expected no plan for sess-b, got hasPlan=%v plan=%+v", fbHasPlan, fbPlan)
	}
	if fbDiff.WorktreeID != "wt-shared" || len(fbDiff.Files) != 1 || fbDiff.Files[0].Path != "a.go" {
		t.Fatalf("unexpected fallback diff for sess-b: %+v", fbDiff)
	}
}

func TestPoolHydrateArchivedSessionPreservesTimelineAndSendMessageReactivates(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	mock := newMockDaemonServer("host-arch-view", "arch-view-box", token, nil)
	mock.replayPageMax = 2 // Force multi-page replay to verify archived session never leaks mid-pagination.
	srv := startMockHTTPServer(t, mock)
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-arch-view",
		Name:    "arch-view-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-arch-view"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	proj, err := pool.OpenProject(ctx, "host-arch-view", "/repo/arch-view", "arch-view")
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	sess, err := pool.CreateSession(ctx, "host-arch-view", protocol.CreateSessionParams{
		ProjectID: proj.ID,
		Title:     "Archived History Session",
		Harness:   protocol.HarnessCodex,
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Seed conversation history + archive EventSessionUpdated{Archived: true} on mock daemon.
	mock.appendEvent(sess.ID, "", protocol.EventSessionCreated, sess)
	mock.appendEvent(sess.ID, "turn-hist-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-hist-1",
		Prompt:  "Previous question before archive",
		Harness: protocol.HarnessCodex,
	})
	mock.appendEvent(sess.ID, "turn-hist-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "msg-hist-1",
		Role:      protocol.RoleAssistant,
		Content:   "Previous answer before archive",
	})
	mock.appendEvent(sess.ID, "turn-hist-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-hist-1",
		StopReason: "end_turn",
	})
	if err := pool.ArchiveSession(ctx, "host-arch-view", sess.ID, true); err != nil {
		t.Fatalf("ArchiveSession(true): %v", err)
	}
	archivedCopy := sess
	archivedCopy.Archived = true
	archivedCopy.Status = protocol.SessionStopped
	archEv := mock.appendEvent(sess.ID, "", protocol.EventSessionUpdated, archivedCopy)

	// Wait for the live EventSessionUpdated{Archived: true} to arrive and evict sess.ID.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hs, _ := pool.HostState("host-arch-view")
		_, stillInSnap := pool.Snapshot().Sessions[sess.ID]
		if hs.SyncLocalSeq >= archEv.Seq && !stillInSnap {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Confirm archived session is evicted from both Sessions and Timelines before inspection.
	snapBefore := pool.Snapshot()
	if _, ok := snapBefore.Sessions[sess.ID]; ok {
		t.Fatalf("expected archived session %q absent from StateSnapshot.Sessions", sess.ID)
	}
	if pool.IsSessionTimelineBackfilled(sess.ID) {
		t.Fatalf("expected IsSessionTimelineBackfilled=false after eviction")
	}

	// 1. Inspecting archived session calls HydrateSessionTimeline: must restore full history in
	//    StateSnapshot.Timelines WITHOUT leaking sess.ID into active StateSnapshot.Sessions.
	if err := pool.HydrateSessionTimeline(ctx, "host-arch-view", sess.ID); err != nil {
		t.Fatalf("HydrateSessionTimeline(archived): %v", err)
	}
	if !pool.IsSessionTimelineBackfilled(sess.ID) {
		t.Fatal("expected IsSessionTimelineBackfilled=true after archived hydration")
	}
	snapAfterHydrate := pool.Snapshot()
	if _, leaked := snapAfterHydrate.Sessions[sess.ID]; leaked {
		t.Fatalf("HydrateSessionTimeline must NOT leak archived session %q into StateSnapshot.Sessions", sess.ID)
	}
	tl := snapAfterHydrate.Timelines[sess.ID]
	if tl == nil || len(tl.Messages) < 2 {
		t.Fatalf("expected hydrated archived timeline with >=2 messages, got %+v", tl)
	}
	if tl.Messages[0].Content != "Previous question before archive" || tl.Messages[1].Content != "Previous answer before archive" {
		t.Fatalf("unexpected hydrated archived timeline messages: %+v", tl.Messages)
	}

	// 2. Sending a message to the archived session via SendMessage reactivates it into
	//    StateSnapshot.Sessions (even against a mock daemon that does not auto-unarchive,
	//    via ensureSessionActiveAfterSend legacy fallback!).
	res, err := pool.SendMessage(ctx, "host-arch-view", protocol.SendTurnParams{
		SessionID: sess.ID,
		Prompt:    "Continue archived conversation",
		Delivery:  protocol.SendDeliveryAuto,
	}, "cmsg-reactivate-1")
	if err != nil {
		t.Fatalf("SendMessage on archived session: %v", err)
	}
	if res.SessionID != sess.ID {
		t.Fatalf("unexpected SendMessage result: %+v", res)
	}

	snapAfterSend := pool.Snapshot()
	restored, ok := snapAfterSend.Sessions[sess.ID]
	if !ok {
		t.Fatalf("expected SendMessage on archived session %q to restore it into StateSnapshot.Sessions", sess.ID)
	}
	if restored.Archived {
		t.Fatalf("expected restored session %q to have Archived=false", sess.ID)
	}
}
