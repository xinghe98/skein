package client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

type syncWriteStream struct {
	transport.Stream
	writeMu sync.Mutex
}

func (s *syncWriteStream) WriteFrame(ctx context.Context, payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.Stream.WriteFrame(ctx, payload)
}

func startArchiveRPCServer(
	t *testing.T,
	mock *mockDaemonServer,
	onTurnSend func(p protocol.SendTurnParams) (protocol.SendTurnResult, *protocol.RPCError),
) *httptest.Server {
	t.Helper()
	serve := func(ctx context.Context, rawStream transport.Stream) {
		stream := &syncWriteStream{Stream: rawStream}
		var (
			authMu        sync.RWMutex
			authenticated bool
			reqWG         sync.WaitGroup
		)
		defer func() {
			reqWG.Wait()
			mock.subsMu.Lock()
			for i, s := range mock.subscribers {
				if s == stream {
					mock.subscribers = append(mock.subscribers[:i], mock.subscribers[i+1:]...)
					break
				}
			}
			mock.subsMu.Unlock()
		}()

		handleReq := func(req protocol.Request) {
			id := *req.ID
			var (
				result  any
				rpcErr  *protocol.RPCError
				dropNow bool
			)
			authMu.RLock()
			isAuthed := authenticated
			authMu.RUnlock()

			if isAuthed && req.Method == protocol.MethodSessionSetState {
				var p protocol.SetSessionStateParams
				_ = json.Unmarshal(req.Params, &p)
				mock.mu.Lock()
				s, ok := mock.sessions[p.SessionID]
				if !ok {
					mock.mu.Unlock()
					rpcErr = protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", nil)
				} else {
					if mock.archived[p.SessionID] {
						s.Archived = true
					}
					if p.Unread != nil {
						s.Unread = *p.Unread
					}
					if p.Muted != nil {
						s.Muted = *p.Muted
					}
					if p.Pinned != nil {
						s.Pinned = *p.Pinned
					}
					mock.sessions[p.SessionID] = s
					mock.mu.Unlock()

					ev := mock.appendEvent(p.SessionID, "", protocol.EventSessionUpdated, s)
					mock.mu.Lock()
					s = mock.sessions[p.SessionID]
					s.LastSeq = ev.Seq
					mock.sessions[p.SessionID] = s
					mock.mu.Unlock()
					result = s
				}
			} else if isAuthed && req.Method == protocol.MethodSessionRename {
				var p struct {
					SessionID string `json:"session_id"`
					Title     string `json:"title"`
				}
				_ = json.Unmarshal(req.Params, &p)
				mock.mu.Lock()
				s, ok := mock.sessions[p.SessionID]
				if !ok {
					mock.mu.Unlock()
					rpcErr = protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "session not found", nil)
				} else {
					if mock.archived[p.SessionID] {
						s.Archived = true
					}
					s.Title = p.Title
					mock.sessions[p.SessionID] = s
					mock.mu.Unlock()

					ev := mock.appendEvent(p.SessionID, "", protocol.EventSessionUpdated, s)
					mock.mu.Lock()
					s = mock.sessions[p.SessionID]
					s.LastSeq = ev.Seq
					mock.sessions[p.SessionID] = s
					mock.mu.Unlock()
					result = s
				}
			} else if isAuthed && req.Method == protocol.MethodTurnSend && onTurnSend != nil {
				var p protocol.SendTurnParams
				_ = json.Unmarshal(req.Params, &p)
				result, rpcErr = onTurnSend(p)
			} else {
				authCopy := isAuthed
				result, rpcErr, dropNow = mock.dispatch(ctx, stream, &authCopy, req.Method, req.Params)
				if authCopy && !isAuthed {
					authMu.Lock()
					authenticated = true
					authMu.Unlock()
				}
			}
			if dropNow {
				_ = stream.Close()
				return
			}

			var resp *protocol.Response
			if rpcErr != nil {
				resp = protocol.NewErrorResponse(id, rpcErr)
			} else {
				var rErr error
				resp, rErr = protocol.NewResponse(id, result)
				if rErr != nil {
					resp = protocol.NewErrorResponse(id, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, rErr.Error(), nil))
				}
			}
			out, _ := json.Marshal(resp)
			_ = stream.WriteFrame(ctx, out)
		}

		for {
			raw, err := stream.ReadFrame(ctx)
			if err != nil {
				return
			}
			var req protocol.Request
			if err := json.Unmarshal(raw, &req); err != nil {
				continue
			}
			if req.ID == nil || req.ID.IsZero() {
				continue
			}
			authMu.RLock()
			isAuthed := authenticated
			authMu.RUnlock()
			if !isAuthed {
				handleReq(req)
				continue
			}
			reqWG.Add(1)
			go func(r protocol.Request) {
				defer reqWG.Done()
				handleReq(r)
			}(req)
		}
	}

	mux := http.NewServeMux()
	mux.Handle("/ws", transport.NewWSServerHandler(
		protocol.TransportLocal,
		transport.StaticBearerAuth(mock.staticToken),
		serve,
	))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func seedArchivedSessionOnMock(mock *mockDaemonServer, sess protocol.Session, seedFn func(sid string)) protocol.Session {
	mock.mu.Lock()
	mock.sessions[sess.ID] = sess
	mock.mu.Unlock()

	evCreate := mock.appendEvent(sess.ID, "", protocol.EventSessionCreated, sess)
	sess.LastSeq = evCreate.Seq
	if seedFn != nil {
		seedFn(sess.ID)
	}
	sess.Archived = true
	sess.Status = protocol.SessionStopped
	evArch := mock.appendEvent(sess.ID, "", protocol.EventSessionUpdated, sess)
	sess.LastSeq = evArch.Seq

	mock.mu.Lock()
	mock.archived[sess.ID] = true
	mock.sessions[sess.ID] = sess
	mock.mu.Unlock()
	return sess
}

func TestPoolInspectUnreadArchivedSessionSetStateAndSendMessagePreservesHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	const hostID = "host-arch-unread"
	mock := newMockDaemonServer(hostID, "arch-unread-box", token, nil)

	var latestSendFinalSeq atomic.Uint64
	srv := startArchiveRPCServer(t, mock, func(p protocol.SendTurnParams) (protocol.SendTurnResult, *protocol.RPCError) {
		mock.mu.Lock()
		s, ok := mock.sessions[p.SessionID]
		if !ok {
			mock.mu.Unlock()
			return protocol.SendTurnResult{}, protocol.NewRPCError(protocol.CodeNotFound, protocol.ErrSessionNotFound, "not found", nil)
		}
		wasArchived := s.Archived || mock.archived[p.SessionID]
		mock.archived[p.SessionID] = false
		s.Archived = false
		mock.sessions[p.SessionID] = s
		mock.mu.Unlock()

		if wasArchived {
			unarchEv := mock.appendEvent(p.SessionID, "", protocol.EventSessionUpdated, s)
			mock.mu.Lock()
			s = mock.sessions[p.SessionID]
			s.LastSeq = unarchEv.Seq
			mock.sessions[p.SessionID] = s
			mock.mu.Unlock()
		}

		const turnID = "turn-follow-2"
		startEv := mock.appendEvent(p.SessionID, turnID, protocol.EventTurnStarted, map[string]any{
			"turn_id":       turnID,
			"prompt":        p.Prompt,
			"harness":       protocol.HarnessCodex,
			"client_msg_id": p.ClientMsgID,
		})
		replyEv := mock.appendEvent(p.SessionID, turnID, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg-follow-2",
			Role:      protocol.RoleAssistant,
			Content:   "Follow-up A2",
		})
		doneEv := mock.appendEvent(p.SessionID, turnID, protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     turnID,
			StopReason: "end_turn",
		})
		mock.mu.Lock()
		s = mock.sessions[p.SessionID]
		s.Status = protocol.SessionIdle
		s.LastSeq = doneEv.Seq
		mock.sessions[p.SessionID] = s
		mock.mu.Unlock()
		latestSendFinalSeq.Store(max(startEv.Seq, max(replyEv.Seq, doneEv.Seq)))

		return protocol.SendTurnResult{
			SessionID:   p.SessionID,
			Action:      "started",
			TurnID:      turnID,
			ClientMsgID: p.ClientMsgID,
		}, nil
	})
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	// Seed an unread archived session BEFORE the client connects.
	seeded := seedArchivedSessionOnMock(mock, protocol.Session{
		ID:        "sess-unread-arch",
		ProjectID: "proj-1",
		HostID:    hostID,
		Title:     "Unread Archived Thread",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		Unread:    true,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}, func(sid string) {
		mock.appendEvent(sid, "turn-hist-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-hist-1",
			Prompt:  "Historical Q1",
			Harness: protocol.HarnessCodex,
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg-hist-1",
			Role:      protocol.RoleAssistant,
			Content:   "Historical A1",
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-hist-1",
			StopReason: "end_turn",
		})
	})

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()
	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "arch-unread-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// 1. Open archived session -> HydrateSessionTimeline loads historical messages.
	if err := pool.HydrateSessionTimeline(ctx, hostID, seeded.ID); err != nil {
		t.Fatalf("HydrateSessionTimeline: %v", err)
	}
	snap1 := pool.Snapshot()
	if _, leaked := snap1.Sessions[seeded.ID]; leaked {
		t.Fatalf("archived session must not leak into StateSnapshot.Sessions after HydrateSessionTimeline")
	}
	if tl := snap1.Timelines[seeded.ID]; tl == nil || len(tl.Messages) != 2 {
		t.Fatalf("expected 2 hydrated messages after open, got %+v", tl)
	}

	// 2. UI clears unread badge via SetSessionState(Unread=false) and renames while archived;
	//    both return Session{Archived: true} AND push live EventSessionUpdated{Archived: true}.
	unreadFalse := false
	if _, err := pool.SetSessionState(ctx, hostID, protocol.SetSessionStateParams{
		SessionID: seeded.ID,
		Unread:    &unreadFalse,
	}); err != nil {
		t.Fatalf("SetSessionState(Unread=false): %v", err)
	}
	renamed, err := pool.RenameSession(ctx, hostID, seeded.ID, "Renamed Archived Thread")
	if err != nil {
		t.Fatalf("RenameSession(archived): %v", err)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hs, _ := pool.HostState(hostID)
		if hs.SyncLocalSeq >= renamed.LastSeq {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	snap2 := pool.Snapshot()
	if _, leaked := snap2.Sessions[seeded.ID]; leaked {
		t.Fatalf("SetSessionState/RenameSession on archived session must NOT insert %q into StateSnapshot.Sessions", seeded.ID)
	}
	if !pool.IsSessionTimelineBackfilled(seeded.ID) {
		t.Fatalf("expected IsSessionTimelineBackfilled=true preserved across live EventSessionUpdated{Archived: true}")
	}
	tl2 := snap2.Timelines[seeded.ID]
	if tl2 == nil || len(tl2.Messages) != 2 || tl2.Messages[0].Content != "Historical Q1" || tl2.Messages[1].Content != "Historical A1" {
		t.Fatalf("regression: inspected archived timeline was wiped by SetSessionState / EventSessionUpdated{Archived: true}: %+v", tl2)
	}

	// 3. User sends a follow-up message to auto-reactivate: historical messages + new turn must both remain!
	if _, err := pool.SendMessage(ctx, hostID, protocol.SendTurnParams{
		SessionID: seeded.ID,
		Prompt:    "Follow-up Q2",
		Delivery:  protocol.SendDeliveryAuto,
	}, "cmsg-unread-arch-send"); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	targetSeq := latestSendFinalSeq.Load()
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hs, _ := pool.HostState(hostID)
		if hs.SyncLocalSeq >= targetSeq {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	snap3 := pool.Snapshot()
	activeSess, ok := snap3.Sessions[seeded.ID]
	if !ok || activeSess.Archived {
		t.Fatalf("expected reactivated session in StateSnapshot.Sessions with Archived=false, got ok=%v sess=%+v", ok, activeSess)
	}
	tl3 := snap3.Timelines[seeded.ID]
	if tl3 == nil || len(tl3.Messages) != 4 {
		t.Fatalf("expected 4 chronological messages (2 historical + 2 new), got %+v", tl3)
	}
	wantContents := []string{"Historical Q1", "Historical A1", "Follow-up Q2", "Follow-up A2"}
	for i, want := range wantContents {
		if tl3.Messages[i].Content != want {
			t.Fatalf("message[%d] = %q, want %q (all=%+v)", i, tl3.Messages[i].Content, want, tl3.Messages)
		}
	}
}

func TestPoolSendMessageToUnhydratedArchivedSessionMarksIncompleteAndAutoBackfillsOrdered(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	const hostID = "host-arch-unhydrated"
	mock := newMockDaemonServer(hostID, "arch-unhydrated-box", token, nil)

	const sessID = "sess-unhydrated-arch"
	backfillEntered := make(chan struct{})
	var backfillEnteredOnce sync.Once
	allowBackfill := make(chan struct{})

	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if p.SessionID == sessID {
			backfillEnteredOnce.Do(func() { close(backfillEntered) })
			select {
			case <-allowBackfill:
			case <-ctx.Done():
				return protocol.ReplayEventsResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "context canceled", nil), false
			}
		}
		mock.mu.Lock()
		curSeq := mock.nextSeq
		var page []protocol.EventEnvelope
		for _, ev := range mock.events {
			if ev.Seq <= p.AfterSeq {
				continue
			}
			if p.SessionID != "" && ev.SessionID != p.SessionID {
				continue
			}
			if p.ExcludeDiffs && ev.Type == protocol.EventDiffUpdated {
				continue
			}
			page = append(page, ev)
		}
		mock.mu.Unlock()
		return protocol.ReplayEventsResult{
			Events:     page,
			CurrentSeq: curSeq,
			HasMore:    false,
		}, nil, false
	}

	var liveWorkLogSeq atomic.Uint64
	srv := startArchiveRPCServer(t, mock, func(p protocol.SendTurnParams) (protocol.SendTurnResult, *protocol.RPCError) {
		mock.mu.Lock()
		s := mock.sessions[p.SessionID]
		mock.archived[p.SessionID] = false
		s.Archived = false
		s.Status = protocol.SessionRunning
		mock.sessions[p.SessionID] = s
		mock.mu.Unlock()

		unarchEv := mock.appendEvent(p.SessionID, "", protocol.EventSessionUpdated, s)
		const turnID = "turn-live-2"
		_ = mock.appendEvent(p.SessionID, turnID, protocol.EventTurnStarted, map[string]any{
			"turn_id":       turnID,
			"prompt":        p.Prompt,
			"harness":       protocol.HarnessCodex,
			"client_msg_id": p.ClientMsgID,
		})
		_ = mock.appendEvent(p.SessionID, turnID, protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: "call-live-2",
			Name:       "edit_file",
			Kind:       "edit",
			Status:     "running",
		})
		wlEv := mock.appendEvent(p.SessionID, turnID, protocol.EventWorkLogEntry, protocol.WorkLogPayload{
			EntryID: "call-live-2",
			TurnID:  turnID,
			Kind:    "edit",
			Title:   "Edit current.go",
			Status:  "running",
		})
		mock.mu.Lock()
		s = mock.sessions[p.SessionID]
		s.LastSeq = max(unarchEv.Seq, wlEv.Seq)
		mock.sessions[p.SessionID] = s
		mock.mu.Unlock()
		liveWorkLogSeq.Store(wlEv.Seq)

		return protocol.SendTurnResult{
			SessionID:   p.SessionID,
			Action:      "started",
			TurnID:      turnID,
			ClientMsgID: p.ClientMsgID,
		}, nil
	})
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	// Seed pre-archive conversation history + tool calls + worklogs BEFORE client connects.
	seedArchivedSessionOnMock(mock, protocol.Session{
		ID:        sessID,
		ProjectID: "proj-1",
		HostID:    hostID,
		Title:     "Unhydrated Archived Session",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}, func(sid string) {
		mock.appendEvent(sid, "turn-hist-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-hist-1",
			Prompt:  "Pre-archive prompt",
			Harness: protocol.HarnessCodex,
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
			EntryID: "sub-hist-1",
			TurnID:  "turn-hist-1",
			Kind:    "subagent",
			Title:   "Historical Subagent",
			Status:  "done",
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
			ToolCallID: "call-hist-1",
			Name:       "read_file",
			Kind:       "read",
			Status:     "done",
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
			EntryID: "call-hist-1",
			TurnID:  "turn-hist-1",
			Kind:    "read",
			Title:   "Read legacy.go",
			Status:  "done",
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg-hist-1",
			Role:      protocol.RoleAssistant,
			Content:   "Pre-archive answer",
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-hist-1",
			StopReason: "end_turn",
		})
	})

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()
	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "arch-unhydrated-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Send message WITHOUT ever calling HydrateSessionTimeline first!
	if _, err := pool.SendMessage(ctx, hostID, protocol.SendTurnParams{
		SessionID: sessID,
		Prompt:    "Reactivate without prior open",
		Delivery:  protocol.SendDeliveryAuto,
	}, "cmsg-unhydrated-send"); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	// Confirm automatic async backfill was triggered and pause before replay returns.
	select {
	case <-backfillEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("expected triggerSessionTimelineBackfillAsync to start HydrateSessionTimeline automatically")
	}

	targetLiveSeq := liveWorkLogSeq.Load()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hs, _ := pool.HostState(hostID)
		if hs.SyncLocalSeq >= targetLiveSeq {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Before backfill completes, live EventSessionUpdated{Archived:false} + EventTurnStarted are already
	// projected (1 message in timeline, sess.LastSeq == sessionLastProjectedSeq), yet TimelineIncomplete
	// MUST be true because pre-archive history is missing!
	snapBeforeBackfill := pool.Snapshot()
	if active, ok := snapBeforeBackfill.Sessions[sessID]; !ok || active.Archived {
		t.Fatalf("expected active session in snapshot before backfill finishes, got ok=%v sess=%+v", ok, active)
	}
	tlBefore := snapBeforeBackfill.Timelines[sessID]
	if tlBefore == nil || !tlBefore.TimelineIncomplete {
		t.Fatalf("expected TimelineIncomplete=true before pre-archive history backfills, got %+v", tlBefore)
	}
	if !pool.NeedsSessionTimelineBackfill(sessID) || !pool.HasIncompleteSessionTimelines(hostID) {
		t.Fatalf("expected NeedsSessionTimelineBackfill=true and HasIncompleteSessionTimelines=true before backfill")
	}

	// Release automatic background backfill and wait for completion.
	close(allowBackfill)
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if pool.IsSessionTimelineBackfilled(sessID) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !pool.IsSessionTimelineBackfilled(sessID) {
		t.Fatal("timed out waiting for automatic background backfill to complete")
	}

	snapAfter := pool.Snapshot()
	tlAfter := snapAfter.Timelines[sessID]
	if tlAfter == nil {
		t.Fatal("expected non-nil timeline after backfill")
	}
	if tlAfter.TimelineIncomplete {
		t.Fatalf("expected TimelineIncomplete=false after backfill completed, got true")
	}
	if len(tlAfter.Messages) != 3 {
		t.Fatalf("expected 3 messages after backfill, got %+v", tlAfter.Messages)
	}
	wantMsgs := []string{"Pre-archive prompt", "Pre-archive answer", "Reactivate without prior open"}
	for i, want := range wantMsgs {
		if tlAfter.Messages[i].Content != want {
			t.Fatalf("messages[%d] = %q, want %q (all=%+v)", i, tlAfter.Messages[i].Content, want, tlAfter.Messages)
		}
	}
	if len(tlAfter.ToolCalls) != 2 || tlAfter.ToolCalls[0].ToolCallID != "call-hist-1" || tlAfter.ToolCalls[1].ToolCallID != "call-live-2" {
		t.Fatalf("expected chronological ToolCalls [call-hist-1, call-live-2], got %+v", tlAfter.ToolCalls)
	}
	if len(tlAfter.WorkLog) != 3 {
		t.Fatalf("expected 3 WorkLog entries after backfill, got %+v", tlAfter.WorkLog)
	}
	if tlAfter.WorkLog[0].TurnID != "turn-hist-1" || tlAfter.WorkLog[1].TurnID != "turn-hist-1" || tlAfter.WorkLog[2].EntryID != "call-live-2" {
		t.Fatalf("expected historical WorkLog entries sorted before live turn WorkLog, got %+v", tlAfter.WorkLog)
	}
}

func TestPoolConcurrentHydrateArchivedSessionAndSendMessageKeepsActiveSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	const hostID = "host-arch-race"
	const sessID = "sess-arch-hydrate-race"
	mock := newMockDaemonServer(hostID, "arch-race-box", token, nil)
	mock.replayPageMax = 2 // Multi-page replay while unarchive happens mid-flight!

	replayStarted := make(chan struct{})
	var replayOnce sync.Once
	releaseReplay := make(chan struct{})

	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if p.SessionID == sessID {
			replayOnce.Do(func() { close(replayStarted) })
			select {
			case <-releaseReplay:
			case <-ctx.Done():
				return protocol.ReplayEventsResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "context canceled", nil), false
			}
		}
		limit := p.Limit
		if limit <= 0 {
			limit = 500
		}
		if mock.replayPageMax > 0 && limit > mock.replayPageMax {
			limit = mock.replayPageMax
		}
		mock.mu.Lock()
		curSeq := mock.nextSeq
		var page []protocol.EventEnvelope
		hasMore := false
		for _, ev := range mock.events {
			if ev.Seq <= p.AfterSeq {
				continue
			}
			if p.SessionID != "" && ev.SessionID != p.SessionID {
				continue
			}
			if p.ExcludeDiffs && ev.Type == protocol.EventDiffUpdated {
				continue
			}
			if len(page) == limit {
				hasMore = true
				break
			}
			page = append(page, ev)
		}
		mock.mu.Unlock()
		return protocol.ReplayEventsResult{
			Events:     page,
			CurrentSeq: curSeq,
			HasMore:    hasMore,
		}, nil, false
	}

	var liveDeltaSeq atomic.Uint64
	srv := startArchiveRPCServer(t, mock, func(p protocol.SendTurnParams) (protocol.SendTurnResult, *protocol.RPCError) {
		mock.mu.Lock()
		s := mock.sessions[p.SessionID]
		mock.archived[p.SessionID] = false
		s.Archived = false
		s.Status = protocol.SessionRunning
		mock.sessions[p.SessionID] = s
		mock.mu.Unlock()

		_ = mock.appendEvent(p.SessionID, "", protocol.EventSessionUpdated, s)
		const turnID = "turn-race-2"
		_ = mock.appendEvent(p.SessionID, turnID, protocol.EventTurnStarted, map[string]any{
			"turn_id":       turnID,
			"prompt":        p.Prompt,
			"harness":       protocol.HarnessCodex,
			"client_msg_id": p.ClientMsgID,
		})
		deltaEv := mock.appendEvent(p.SessionID, turnID, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-race-stream",
			Role:      protocol.RoleAssistant,
			Delta:     "Streaming live reply...",
		})
		mock.mu.Lock()
		s = mock.sessions[p.SessionID]
		s.LastSeq = deltaEv.Seq
		mock.sessions[p.SessionID] = s
		mock.mu.Unlock()
		liveDeltaSeq.Store(deltaEv.Seq)

		return protocol.SendTurnResult{
			SessionID:   p.SessionID,
			Action:      "started",
			TurnID:      turnID,
			ClientMsgID: p.ClientMsgID,
		}, nil
	})
	wsURL := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	seedArchivedSessionOnMock(mock, protocol.Session{
		ID:        sessID,
		ProjectID: "proj-1",
		HostID:    hostID,
		Title:     "Concurrent Hydrate Race Session",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}, func(sid string) {
		mock.appendEvent(sid, "turn-hist-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-hist-1",
			Prompt:  "Archived history Q",
			Harness: protocol.HarnessCodex,
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg-hist-1",
			Role:      protocol.RoleAssistant,
			Content:   "Archived history A",
		})
		mock.appendEvent(sid, "turn-hist-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-hist-1",
			StopReason: "end_turn",
		})
	})

	pool := client.NewPool(client.PoolOptions{})
	defer func() { _ = pool.Close() }()
	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "arch-race-box",
		Mode:    protocol.TransportLocal,
		Address: wsURL,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Start HydrateSessionTimeline while the session is still archived (archivedHistoryOnly = true initially).
	hydrateErrCh := make(chan error, 1)
	go func() {
		hydrateErrCh <- pool.HydrateSessionTimeline(ctx, hostID, sessID)
	}()

	select {
	case <-replayStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for in-flight HydrateSessionTimeline to enter events.replay")
	}

	// Concurrently unarchive via SendMessage while HydrateSessionTimeline is mid-flight!
	if _, err := pool.SendMessage(ctx, hostID, protocol.SendTurnParams{
		SessionID: sessID,
		Prompt:    "Unarchive mid-hydration",
		Delivery:  protocol.SendDeliveryAuto,
	}, "cmsg-race-send"); err != nil {
		t.Fatalf("SendMessage: %v", err)
	}

	targetSeq := liveDeltaSeq.Load()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		hs, _ := pool.HostState(hostID)
		if hs.SyncLocalSeq >= targetSeq {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Unblock multi-page events.replay and wait for HydrateSessionTimeline to finish.
	close(releaseReplay)
	if hErr := <-hydrateErrCh; hErr != nil {
		t.Fatalf("HydrateSessionTimeline failed: %v", hErr)
	}

	snap := pool.Snapshot()
	activeSess, ok := snap.Sessions[sessID]
	if !ok {
		t.Fatalf("regression: concurrent in-flight HydrateSessionTimeline deleted reactivated session %q from StateSnapshot.Sessions", sessID)
	}
	if activeSess.Archived {
		t.Fatalf("expected activeSess.Archived=false, got true")
	}
	tl := snap.Timelines[sessID]
	if tl == nil || len(tl.Messages) != 4 {
		t.Fatalf("expected 4 chronological messages after concurrent hydrate+send, got %+v", tl)
	}
	want := []string{"Archived history Q", "Archived history A", "Unarchive mid-hydration", "Streaming live reply..."}
	for i, w := range want {
		if tl.Messages[i].Content != w {
			t.Fatalf("messages[%d] = %q, want %q (all=%+v)", i, tl.Messages[i].Content, w, tl.Messages)
		}
	}
	if !tl.Messages[3].Streaming {
		t.Fatalf("regression: in-flight HydrateSessionTimeline cleared active streaming flag on live turn message: %+v", tl.Messages[3])
	}
}
