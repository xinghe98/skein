package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

type stubBackgroundHandle struct {
	cancelCalls atomic.Int32
	closeCalls  atomic.Int32
}

func (h *stubBackgroundHandle) Kind() protocol.HarnessKind { return protocol.HarnessAntigravity }
func (h *stubBackgroundHandle) Capabilities() protocol.Capabilities {
	return protocol.Capabilities{SupportsCancel: true}
}
func (h *stubBackgroundHandle) StartTurn(context.Context, adapter.TurnRequest) error { return nil }
func (h *stubBackgroundHandle) SteerTurn(context.Context, adapter.SteerRequest) error {
	return nil
}
func (h *stubBackgroundHandle) CancelTurn(context.Context, string) error {
	h.cancelCalls.Add(1)
	return nil
}
func (h *stubBackgroundHandle) SetModel(context.Context, string) error                 { return nil }
func (h *stubBackgroundHandle) SetAccessMode(context.Context, protocol.AccessMode) error { return nil }
func (h *stubBackgroundHandle) Close() error {
	h.closeCalls.Add(1)
	return nil
}

type bgDaemonFixture struct {
	store     *store.Store
	hub       *EventHub
	orch      *Orchestrator
	srv       *Server
	adminConn *rpcConn
	ls        *liveSession
	sink      *sessionEventSink
	handle    *stubBackgroundHandle
	projectID string
	sessionID string
	seedEnv   protocol.EventEnvelope
	seedTime  time.Time
}

func newBackgroundDaemonFixture(t *testing.T, sessionID string) *bgDaemonFixture {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "skein.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	seedTime := time.Date(2026, 12, 15, 9, 30, 0, 0, time.UTC)
	const projectID = "proj-bg"
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            projectID,
		Name:          "proj-bg",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
		CreatedAt:     seedTime,
		UpdatedAt:     seedTime,
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if err := st.CreateSession(ctx, protocol.Session{
		ID:           sessionID,
		ProjectID:    projectID,
		Title:        "Background Activity Session",
		Harness:      protocol.HarnessAntigravity,
		AccessMode:   protocol.AccessFullAuto,
		Status:       protocol.SessionIdle,
		Capabilities: protocol.Capabilities{SupportsCancel: true},
		CreatedAt:    seedTime,
		UpdatedAt:    seedTime,
	}); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	seedEnv, err := st.AppendEventPreservingUpdatedAt(ctx, sessionID, "turn-seed", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-seed",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEventPreservingUpdatedAt seed: %v", err)
	}

	hub := NewEventHub(32)
	approvals := NewApprovalQueue(st, hub)
	t.Cleanup(approvals.Close)
	orch := NewOrchestrator(OrchestratorConfig{
		Store:     st,
		Hub:       hub,
		Approvals: approvals,
	})
	t.Cleanup(func() { _ = orch.Close() })

	handle := &stubBackgroundHandle{}
	ls := &liveSession{
		sessionID:       sessionID,
		projectID:       projectID,
		harness:         protocol.HarnessAntigravity,
		handle:          handle,
		titleLocale:     protocol.LocaleEnUS,
		titleMetaLoaded: true,
		toolKinds:       make(map[string]string),
	}
	orch.liveMu.Lock()
	orch.live[sessionID] = ls
	orch.liveMu.Unlock()

	return &bgDaemonFixture{
		store:     st,
		hub:       hub,
		orch:      orch,
		srv:       &Server{store: st, hub: hub, orch: orch},
		adminConn: &rpcConn{principal: authPrincipal{role: authRoleAdmin}},
		ls:        ls,
		sink:      &sessionEventSink{orch: orch, ls: ls},
		handle:    handle,
		projectID: projectID,
		sessionID: sessionID,
		seedEnv:   seedEnv,
		seedTime:  seedTime,
	}
}

func waitForBackgroundHubEvent(t *testing.T, sub *Subscription, sessionID string) (protocol.EventEnvelope, protocol.SessionBackgroundPayload) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case env := <-sub.Events():
			if env.Type != protocol.EventSessionBackgroundUpdated || env.SessionID != sessionID {
				continue
			}
			var p protocol.SessionBackgroundPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				t.Fatalf("unmarshal EventSessionBackgroundUpdated payload: %v", err)
			}
			return env, p
		case <-deadline:
			t.Fatalf("timed out waiting for EventSessionBackgroundUpdated on %s", sessionID)
			return protocol.EventEnvelope{}, protocol.SessionBackgroundPayload{}
		}
	}
}

func (f *bgDaemonFixture) querySessionCounts(t *testing.T) (listSess, getSess protocol.Session, digest protocol.SessionDigest) {
	t.Helper()
	ctx := context.Background()

	listParams, err := json.Marshal(SessionListParams{ProjectID: f.projectID})
	if err != nil {
		t.Fatalf("marshal list params: %v", err)
	}
	listRes, err := f.srv.routeMethod(ctx, f.adminConn, protocol.MethodSessionList, listParams)
	if err != nil {
		t.Fatalf("MethodSessionList: %v", err)
	}
	list, ok := listRes.([]protocol.Session)
	if !ok {
		t.Fatalf("MethodSessionList returned %T, want []protocol.Session", listRes)
	}
	found := false
	for _, s := range list {
		if s.ID == f.sessionID {
			listSess = s
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("session %s missing from MethodSessionList", f.sessionID)
	}

	idParams, err := json.Marshal(SessionIDParams{SessionID: f.sessionID})
	if err != nil {
		t.Fatalf("marshal id params: %v", err)
	}
	getRes, err := f.srv.routeMethod(ctx, f.adminConn, protocol.MethodSessionGet, idParams)
	if err != nil {
		t.Fatalf("MethodSessionGet: %v", err)
	}
	getSess, ok = getRes.(protocol.Session)
	if !ok {
		t.Fatalf("MethodSessionGet returned %T, want protocol.Session", getRes)
	}

	digestRes, err := f.srv.routeMethod(ctx, f.adminConn, protocol.MethodSessionDigest, idParams)
	if err != nil {
		t.Fatalf("MethodSessionDigest: %v", err)
	}
	digest, ok = digestRes.(protocol.SessionDigest)
	if !ok {
		t.Fatalf("MethodSessionDigest returned %T, want protocol.SessionDigest", digestRes)
	}
	return listSess, getSess, digest
}

func assertAllCounts(t *testing.T, f *bgDaemonFixture, wantSubagents, wantTools int) {
	t.Helper()
	listSess, getSess, digest := f.querySessionCounts(t)
	if listSess.BackgroundSubagents != wantSubagents || listSess.BackgroundTools != wantTools {
		t.Fatalf("session.list bg = (%d, %d), want (%d, %d)", listSess.BackgroundSubagents, listSess.BackgroundTools, wantSubagents, wantTools)
	}
	if getSess.BackgroundSubagents != wantSubagents || getSess.BackgroundTools != wantTools {
		t.Fatalf("session.get bg = (%d, %d), want (%d, %d)", getSess.BackgroundSubagents, getSess.BackgroundTools, wantSubagents, wantTools)
	}
	if digest.BackgroundSubagents != wantSubagents || digest.BackgroundTools != wantTools {
		t.Fatalf("session.digest bg = (%d, %d), want (%d, %d)", digest.BackgroundSubagents, digest.BackgroundTools, wantSubagents, wantTools)
	}
}

func TestSessionEventSinkBackgroundUpdatedIsEphemeral(t *testing.T) {
	ctx := context.Background()
	f := newBackgroundDaemonFixture(t, "sess-bg-ephemeral")

	sub, unsub := f.hub.Subscribe([]string{f.sessionID})
	defer unsub()

	if err := f.sink.Emit(ctx, protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
		BackgroundSubagents: 2,
		BackgroundTools:     1,
	}); err != nil {
		t.Fatalf("sink.Emit background update: %v", err)
	}

	env, payload := waitForBackgroundHubEvent(t, sub, f.sessionID)
	if env.Seq != 0 {
		t.Fatalf("EventSessionBackgroundUpdated Seq = %d, want 0 (ephemeral)", env.Seq)
	}
	if payload.BackgroundSubagents != 2 || payload.BackgroundTools != 1 {
		t.Fatalf("payload = %+v, want {2, 1}", payload)
	}

	// Duplicate counts must not republish onto EventHub.
	if err := f.sink.Emit(ctx, protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
		BackgroundSubagents: 2,
		BackgroundTools:     1,
	}); err != nil {
		t.Fatalf("sink.Emit duplicate background update: %v", err)
	}
	select {
	case dup := <-sub.Events():
		t.Fatalf("unexpected duplicate hub event: %+v", dup)
	case <-time.After(80 * time.Millisecond):
	}

	// Must not persist into SQLite event replay log.
	replayed, err := f.store.ReplayEvents(ctx, protocol.ReplayEventsParams{
		SessionID: f.sessionID,
		AfterSeq:  0,
		Limit:     100,
	})
	if err != nil {
		t.Fatalf("ReplayEvents: %v", err)
	}
	if len(replayed.Events) != 1 || replayed.Events[0].Seq != f.seedEnv.Seq || replayed.Events[0].Type != protocol.EventTurnCompleted {
		t.Fatalf("expected only seed event in SQLite replay log, got %+v", replayed.Events)
	}

	// Must not advance UpdatedAt or LastSeq, and must not persist counts in SQLite.
	stored, err := f.store.GetSession(ctx, f.sessionID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if !stored.UpdatedAt.Equal(f.seedTime) {
		t.Fatalf("stored UpdatedAt = %v, want unchanged %v", stored.UpdatedAt, f.seedTime)
	}
	if stored.LastSeq != f.seedEnv.Seq {
		t.Fatalf("stored LastSeq = %d, want unchanged %d", stored.LastSeq, f.seedEnv.Seq)
	}
	if stored.BackgroundSubagents != 0 || stored.BackgroundTools != 0 {
		t.Fatalf("stored bg counters = (%d, %d), want (0, 0)", stored.BackgroundSubagents, stored.BackgroundTools)
	}
}

func TestSessionRPCMethodsEnrichLiveBackgroundCounters(t *testing.T) {
	ctx := context.Background()
	f := newBackgroundDaemonFixture(t, "sess-bg-enrich")

	assertAllCounts(t, f, 0, 0)

	if err := f.sink.Emit(ctx, protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
		BackgroundSubagents: 2,
		BackgroundTools:     3,
	}); err != nil {
		t.Fatalf("sink.Emit: %v", err)
	}

	assertAllCounts(t, f, 2, 3)

	// Underlying store row remains clean (0, 0).
	stored, err := f.store.GetSession(ctx, f.sessionID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if stored.BackgroundSubagents != 0 || stored.BackgroundTools != 0 {
		t.Fatalf("expected unpersisted store counters (0, 0), got (%d, %d)", stored.BackgroundSubagents, stored.BackgroundTools)
	}
}

func TestBackgroundCountersClearedOnCancelStoppedAndClose(t *testing.T) {
	t.Run("cancel_turn_no_active_turn", func(t *testing.T) {
		ctx := context.Background()
		f := newBackgroundDaemonFixture(t, "sess-bg-cancel")
		sub, unsub := f.hub.Subscribe([]string{f.sessionID})
		defer unsub()

		if err := f.sink.Emit(ctx, protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
			BackgroundSubagents: 2,
			BackgroundTools:     1,
		}); err != nil {
			t.Fatalf("sink.Emit: %v", err)
		}
		_, _ = waitForBackgroundHubEvent(t, sub, f.sessionID)
		assertAllCounts(t, f, 2, 1)

		if err := f.orch.CancelTurn(ctx, f.sessionID, ""); err != nil {
			t.Fatalf("CancelTurn: %v", err)
		}
		if f.handle.cancelCalls.Load() != 1 {
			t.Fatalf("expected handle.CancelTurn called once, got %d", f.handle.cancelCalls.Load())
		}
		env, p := waitForBackgroundHubEvent(t, sub, f.sessionID)
		if env.Seq != 0 || p.BackgroundSubagents != 0 || p.BackgroundTools != 0 {
			t.Fatalf("expected ephemeral {0, 0} on CancelTurn, got seq=%d payload=%+v", env.Seq, p)
		}
		assertAllCounts(t, f, 0, 0)
	})

	t.Run("session_stopped_transition", func(t *testing.T) {
		ctx := context.Background()
		f := newBackgroundDaemonFixture(t, "sess-bg-stopped")
		sub, unsub := f.hub.Subscribe([]string{f.sessionID})
		defer unsub()

		if err := f.sink.Emit(ctx, protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
			BackgroundSubagents: 1,
			BackgroundTools:     2,
		}); err != nil {
			t.Fatalf("sink.Emit bg: %v", err)
		}
		_, _ = waitForBackgroundHubEvent(t, sub, f.sessionID)
		assertAllCounts(t, f, 1, 2)

		if err := f.sink.Emit(ctx, protocol.EventSessionUpdated, "", protocol.Session{
			ID:     f.sessionID,
			Status: protocol.SessionStopped,
		}); err != nil {
			t.Fatalf("sink.Emit stopped: %v", err)
		}
		env, p := waitForBackgroundHubEvent(t, sub, f.sessionID)
		if env.Seq != 0 || p.BackgroundSubagents != 0 || p.BackgroundTools != 0 {
			t.Fatalf("expected ephemeral {0, 0} on SessionStopped, got seq=%d payload=%+v", env.Seq, p)
		}
		assertAllCounts(t, f, 0, 0)
	})

	t.Run("close_live_session", func(t *testing.T) {
		ctx := context.Background()
		f := newBackgroundDaemonFixture(t, "sess-bg-close")
		sub, unsub := f.hub.Subscribe([]string{f.sessionID})
		defer unsub()

		if err := f.sink.Emit(ctx, protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
			BackgroundSubagents: 3,
			BackgroundTools:     1,
		}); err != nil {
			t.Fatalf("sink.Emit bg: %v", err)
		}
		_, _ = waitForBackgroundHubEvent(t, sub, f.sessionID)
		assertAllCounts(t, f, 3, 1)

		if err := f.orch.closeLiveSession(f.sessionID, false); err != nil {
			t.Fatalf("closeLiveSession: %v", err)
		}
		if f.handle.closeCalls.Load() != 1 {
			t.Fatalf("expected handle.Close called once, got %d", f.handle.closeCalls.Load())
		}
		env, p := waitForBackgroundHubEvent(t, sub, f.sessionID)
		if env.Seq != 0 || p.BackgroundSubagents != 0 || p.BackgroundTools != 0 {
			t.Fatalf("expected ephemeral {0, 0} on closeLiveSession, got seq=%d payload=%+v", env.Seq, p)
		}
		assertAllCounts(t, f, 0, 0)
	})

	t.Run("daemon_background_activities_merge_and_clear", func(t *testing.T) {
		ctx := context.Background()
		f := newBackgroundDaemonFixture(t, "sess-bg-daemon-merge")
		sub, unsub := f.hub.Subscribe([]string{f.sessionID})
		defer unsub()

		if err := f.sink.Emit(ctx, protocol.EventSessionBackgroundUpdated, "", protocol.SessionBackgroundPayload{
			BackgroundSubagents: 0,
			BackgroundTools:     1,
			BackgroundActivities: []protocol.BackgroundActivity{
				{
					ID:           "cmd-1",
					Kind:         protocol.BackgroundActivityCommand,
					Title:        "build",
					SourceToolID: "cmd-1",
					StartedAtMs:  1000,
				},
			},
		}); err != nil {
			t.Fatalf("sink.Emit bg: %v", err)
		}
		_, _ = waitForBackgroundHubEvent(t, sub, f.sessionID)

		f.orch.SetDaemonBackgroundActivities(f.sessionID, []protocol.BackgroundActivity{
			{
				ID:             "pwatch_1",
				Kind:           protocol.BackgroundActivityPeerWatch,
				Title:          "waiting for review",
				ChildSessionID: "sess_peer_1",
				StartedAtMs:    2000,
			},
		})
		_, merged := waitForBackgroundHubEvent(t, sub, f.sessionID)
		if merged.BackgroundTools != 2 || len(merged.BackgroundActivities) != 2 {
			t.Fatalf("expected 2 merged background tools, got %+v", merged)
		}
		sess := protocol.Session{ID: f.sessionID}
		f.orch.EnrichSession(&sess)
		if sess.BackgroundTools != 2 || len(sess.BackgroundActivities) != 2 {
			t.Fatalf("EnrichSession mismatch: %+v", sess)
		}

		// Clearing daemon watch leaves adapter command intact.
		f.orch.SetDaemonBackgroundActivities(f.sessionID, nil)
		_, afterClear := waitForBackgroundHubEvent(t, sub, f.sessionID)
		if afterClear.BackgroundTools != 1 || len(afterClear.BackgroundActivities) != 1 || afterClear.BackgroundActivities[0].ID != "cmd-1" {
			t.Fatalf("expected only cmd-1 after clearing daemon watch, got %+v", afterClear)
		}
	})
}
