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

func mustStatusTestEnvelope(
	t *testing.T,
	seq uint64,
	sessionID, turnID string,
	ts time.Time,
	typ protocol.EventType,
	payload any,
) protocol.EventEnvelope {
	t.Helper()
	env, err := protocol.NewEventEnvelope(seq, seq, sessionID, turnID, ts, typ, payload)
	if err != nil {
		t.Fatalf("NewEventEnvelope(seq=%d, type=%s): %v", seq, typ, err)
	}
	return *env
}

func TestColdStartInitialSeqMidTurnPreservesRunningStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-cold", "cold-box", token, nil)
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)

	mock.projects["proj-cold"] = protocol.Project{
		ID:            "proj-cold",
		HostID:        "host-cold",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	mock.worktrees["proj-cold"] = []protocol.WorktreeInfo{
		{ID: "wt-cold", ProjectID: "proj-cold", Name: "main", Branch: "main", IsMain: true, UpdatedAt: now},
	}

	// Historical events <= InitialSeq (session.created + turn.started + session.updated(running))
	// for two sessions:
	// 1. sess-midturn: replays thought.delta + tool.started(invoke_subagent) + message.delta
	// 2. sess-worklog: replays only worklog.entry (creates a synthetic SessionIdle placeholder
	//    that previously poisoned sessionLatestStatus before ListSessions ran).
	mock.appendEvent("sess-midturn", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-midturn",
		ProjectID:  "proj-cold",
		WorktreeID: "wt-cold",
		HostID:     "host-cold",
		Title:      "Mid-turn Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	mock.appendEvent("sess-midturn", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Prompt:  "Audit status sync",
		Harness: protocol.HarnessAntigravity,
	})
	mock.appendEvent("sess-midturn", "", protocol.EventSessionUpdated, protocol.Session{
		ID:         "sess-midturn",
		ProjectID:  "proj-cold",
		WorktreeID: "wt-cold",
		HostID:     "host-cold",
		Title:      "Mid-turn Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionRunning,
		CreatedAt:  now,
		UpdatedAt:  now.Add(time.Second),
	})

	mock.appendEvent("sess-worklog", "", protocol.EventSessionCreated, protocol.Session{
		ID:         "sess-worklog",
		ProjectID:  "proj-cold",
		WorktreeID: "wt-cold",
		HostID:     "host-cold",
		Title:      "Worklog Placeholder Session",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	lastPersisted := mock.appendEvent("sess-worklog", "turn-w1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-w1",
		Prompt:  "Run background check",
		Harness: protocol.HarnessCodex,
	})

	// Events > InitialSeq replayed during ConnectHost BEFORE HydrateHostWorkspace runs.
	mock.appendEvent("sess-midturn", "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-mid",
		Delta:     "Inspecting projectionStore...",
		Completed: false,
	})
	mock.appendEvent("sess-midturn", "turn-1", protocol.EventToolCallStarted, protocol.ToolCallPayload{
		ToolCallID: "tc-subagent",
		Name:       "invoke_subagent",
		Kind:       "subagent",
		Status:     "running",
	})
	lastMidturn := mock.appendEvent("sess-midturn", "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-mid",
		Role:      protocol.RoleAssistant,
		Delta:     "Coordinating slice fixes...",
	})
	lastWorklog := mock.appendEvent("sess-worklog", "turn-w1", protocol.EventWorkLogEntry, protocol.WorkLogPayload{
		EntryID: "wl-1",
		Title:   "Waiting for worker",
		Status:  "running",
	})

	mock.mu.Lock()
	mock.sessions["sess-midturn"] = protocol.Session{
		ID:         "sess-midturn",
		ProjectID:  "proj-cold",
		WorktreeID: "wt-cold",
		HostID:     "host-cold",
		Title:      "Mid-turn Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionRunning,
		LastSeq:    lastMidturn.Seq,
		CreatedAt:  now,
		UpdatedAt:  now.Add(2 * time.Second),
	}
	mock.sessions["sess-worklog"] = protocol.Session{
		ID:         "sess-worklog",
		ProjectID:  "proj-cold",
		WorktreeID: "wt-cold",
		HostID:     "host-cold",
		Title:      "Worklog Placeholder Session",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionRunning,
		LastSeq:    lastWorklog.Seq,
		CreatedAt:  now,
		UpdatedAt:  now.Add(2 * time.Second),
	}
	mock.mu.Unlock()

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-cold",
			Name:    "cold-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: lastPersisted.Seq,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-cold"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Before HydrateHostWorkspace: mid-turn streaming placeholder must already report running.
	beforeSnap := pool.Snapshot()
	if got := beforeSnap.Sessions["sess-midturn"].Status; got != protocol.SessionRunning {
		t.Fatalf("before HydrateHostWorkspace: sess-midturn status = %q, want %q", got, protocol.SessionRunning)
	}
	if !client.IsSessionEffectivelyRunning(beforeSnap.Sessions["sess-midturn"], beforeSnap.Timelines["sess-midturn"]) {
		t.Fatal("before HydrateHostWorkspace: expected sess-midturn to be effectively running")
	}

	// HydrateHostWorkspace runs ListSessions (Status=running) + HydrateSessionTimeline
	// (backfilling historical session.created(idle) + turn.started(running)).
	if err := pool.HydrateHostWorkspace(ctx, "host-cold"); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	afterSnap := pool.Snapshot()
	for _, sid := range []string{"sess-midturn", "sess-worklog"} {
		sess, ok := afterSnap.Sessions[sid]
		if !ok {
			t.Fatalf("after HydrateHostWorkspace: missing session %q", sid)
		}
		if sess.Status != protocol.SessionRunning {
			t.Fatalf("after HydrateHostWorkspace: %s status = %q, want %q", sid, sess.Status, protocol.SessionRunning)
		}
		if sess.Unread {
			t.Fatalf("after HydrateHostWorkspace: %s unread = true, want false", sid)
		}
	}

	tlMid := afterSnap.Timelines["sess-midturn"]
	if tlMid == nil || len(tlMid.Messages) != 2 || tlMid.Messages[0].Content != "Audit status sync" || tlMid.Messages[1].Content != "Coordinating slice fixes..." {
		t.Fatalf("unexpected backfilled timeline for sess-midturn: %+v", tlMid)
	}
	if len(tlMid.ToolCalls) != 1 || tlMid.ToolCalls[0].Name != "invoke_subagent" {
		t.Fatalf("unexpected tool calls for sess-midturn: %+v", tlMid.ToolCalls)
	}
}

func TestMultiPageHistoricalBackfillDoesNotClobberRunningStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-mp", "mp-box", token, nil)
	now := time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC)

	mock.mu.Lock()
	mock.nextSeq = 600
	mock.sessions["sess-mp"] = protocol.Session{
		ID:        "sess-mp",
		ProjectID: "proj-mp",
		HostID:    "host-mp",
		Title:     "Multi-page Session",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		LastSeq:   600,
		CreatedAt: now,
		UpdatedAt: now.Add(5 * time.Minute),
	}
	mock.mu.Unlock()

	page1 := []protocol.EventEnvelope{
		mustStatusTestEnvelope(t, 10, "sess-mp", "", now, protocol.EventSessionCreated, protocol.Session{
			ID:        "sess-mp",
			ProjectID: "proj-mp",
			HostID:    "host-mp",
			Title:     "Multi-page Session",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
			CreatedAt: now,
			UpdatedAt: now,
		}),
		mustStatusTestEnvelope(t, 100, "sess-mp", "turn-1", now.Add(time.Minute), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-1",
			Prompt:  "First turn",
			Harness: protocol.HarnessCodex,
		}),
		mustStatusTestEnvelope(t, 400, "sess-mp", "turn-1", now.Add(2*time.Minute), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-1",
			StopReason: "end_turn",
		}),
	}
	page2 := []protocol.EventEnvelope{
		mustStatusTestEnvelope(t, 500, "sess-mp", "turn-2", now.Add(3*time.Minute), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-2",
			Prompt:  "Second active turn",
			Harness: protocol.HarnessCodex,
		}),
		mustStatusTestEnvelope(t, 600, "sess-mp", "turn-2", now.Add(4*time.Minute), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-t2",
			Role:      protocol.RoleAssistant,
			Delta:     "Still working on turn 2",
		}),
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	var statusAfterPage1 atomic.Value
	var unreadAfterPage1 atomic.Bool
	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if p.SessionID == "" {
			return protocol.ReplayEventsResult{CurrentSeq: 600, Events: []protocol.EventEnvelope{}, HasMore: false}, nil, false
		}
		if p.AfterSeq == 0 {
			return protocol.ReplayEventsResult{CurrentSeq: 600, Events: page1, HasMore: true}, nil, false
		}
		// Page 2 requested right after Page 1 was projected into pool.
		snap := pool.Snapshot()
		statusAfterPage1.Store(snap.Sessions["sess-mp"].Status)
		unreadAfterPage1.Store(snap.Sessions["sess-mp"].Unread)
		return protocol.ReplayEventsResult{CurrentSeq: 600, Events: page2, HasMore: false}, nil, false
	}

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-mp",
			Name:    "mp-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: 600,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-mp"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-mp", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if err := pool.HydrateSessionTimeline(ctx, "host-mp", "sess-mp"); err != nil {
		t.Fatalf("HydrateSessionTimeline: %v", err)
	}

	if got, _ := statusAfterPage1.Load().(protocol.SessionStatus); got != protocol.SessionRunning {
		t.Fatalf("immediately after Page 1 (ended with turn.completed@400): status = %q, want %q", got, protocol.SessionRunning)
	}
	if unreadAfterPage1.Load() {
		t.Fatal("immediately after Page 1: historical turn.completed must not mark session unread")
	}

	finalSnap := pool.Snapshot()
	if got := finalSnap.Sessions["sess-mp"].Status; got != protocol.SessionRunning {
		t.Fatalf("after full multi-page backfill: status = %q, want %q", got, protocol.SessionRunning)
	}
	if tl := finalSnap.Timelines["sess-mp"]; tl == nil || len(tl.Messages) != 3 {
		t.Fatalf("expected 3 backfilled messages across 2 pages, got %+v", tl)
	}
}

func TestLiveTurnCompletedAfterListSessionsTransitionsToIdleUnread(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-live", "live-box", token, nil)
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	mock.mu.Lock()
	mock.nextSeq = 600
	mock.sessions["sess-live-600"] = protocol.Session{
		ID:        "sess-live-600",
		ProjectID: "proj-live",
		HostID:    "host-live",
		Title:     "Live Completion",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		LastSeq:   600,
		CreatedAt: now,
		UpdatedAt: now,
	}
	mock.mu.Unlock()

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-live",
			Name:    "live-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: 600,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-live"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-live", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	if got := pool.Snapshot().Sessions["sess-live-600"].Status; got != protocol.SessionRunning {
		t.Fatalf("seeded status = %q, want %q", got, protocol.SessionRunning)
	}

	// Emit live EventTurnCompleted at seq=601.
	doneEv := mock.appendEvent("sess-live-600", "turn-600", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-600",
		StopReason: "end_turn",
	})
	if doneEv.Seq != 601 {
		t.Fatalf("expected live turn.completed seq=601, got %d", doneEv.Seq)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		s := pool.Snapshot().Sessions["sess-live-600"]
		return s.LastSeq == 601
	})

	got := pool.Snapshot().Sessions["sess-live-600"]
	if got.Status != protocol.SessionIdle || !got.Unread {
		t.Fatalf("after live EventTurnCompleted@601: status=%q unread=%v, want idle/true", got.Status, got.Unread)
	}
}

func TestStaleListSessionsDoesNotOverwriteNewerLiveTurnStarted(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-stale", "stale-box", token, nil)
	now := time.Date(2026, 12, 13, 13, 0, 0, 0, time.UTC)

	mock.mu.Lock()
	mock.nextSeq = 11
	mock.sessions["sess-stale-10"] = protocol.Session{
		ID:        "sess-stale-10",
		ProjectID: "proj-stale",
		HostID:    "host-stale",
		Title:     "Stale LastSeq 10",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		LastSeq:   10,
		CreatedAt: now,
		UpdatedAt: now,
	}
	mock.sessions["sess-stale-0"] = protocol.Session{
		ID:        "sess-stale-0",
		ProjectID: "proj-stale",
		HostID:    "host-stale",
		Title:     "Stale LastSeq 0",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		LastSeq:   0,
		CreatedAt: now,
		UpdatedAt: now,
	}
	mock.mu.Unlock()

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-stale",
			Name:    "stale-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: 11,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-stale"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	ev1 := mock.appendEvent("sess-stale-10", "turn-live-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-live-1",
		Prompt:  "Start turn on seq 12",
		Harness: protocol.HarnessCodex,
	})
	ev2 := mock.appendEvent("sess-stale-0", "turn-live-2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-live-2",
		Prompt:  "Start turn on seq 13",
		Harness: protocol.HarnessCodex,
	})
	if ev1.Seq != 12 || ev2.Seq != 13 {
		t.Fatalf("unexpected seqs: ev1=%d ev2=%d", ev1.Seq, ev2.Seq)
	}

	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-stale")
		return st.SyncLocalSeq == ev2.Seq
	})

	// Now ListSessions returns stale snapshots (LastSeq=10 and LastSeq=0, both Status=idle).
	if _, err := pool.ListSessions(ctx, "host-stale", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	snap := pool.Snapshot()
	if s := snap.Sessions["sess-stale-10"]; s.Status != protocol.SessionRunning || s.LastSeq < 12 {
		t.Fatalf("sess-stale-10 after stale ListSessions: status=%q lastSeq=%d, want running/>=12", s.Status, s.LastSeq)
	}
	if s := snap.Sessions["sess-stale-0"]; s.Status != protocol.SessionRunning || s.LastSeq < 13 {
		t.Fatalf("sess-stale-0 after stale ListSessions: status=%q lastSeq=%d, want running/>=13", s.Status, s.LastSeq)
	}
}

func TestIsSessionEffectivelyRunningAndLayer1Classifiers(t *testing.T) {
	t0 := time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC)
	streamingTL := &client.SessionTimeline{
		Messages: []client.TimelineMessage{{ID: "m1", Role: protocol.RoleAssistant, Content: "delta", Streaming: true}},
	}
	thinkingTL := &client.SessionTimeline{
		Thoughts: []client.ThoughtBlock{{ThoughtID: "th1", Content: "thinking", Completed: false}},
	}
	settledTL := &client.SessionTimeline{
		Messages: []client.TimelineMessage{{ID: "m2", Role: protocol.RoleAssistant, Content: "done", Streaming: false}},
		Thoughts: []client.ThoughtBlock{{ThoughtID: "th2", Content: "thought", Completed: true}},
	}

	cases := []struct {
		name string
		sess protocol.Session
		tl   *client.SessionTimeline
		want bool
	}{
		{
			name: "authoritative running with nil timeline",
			sess: protocol.Session{ID: "s-run", Status: protocol.SessionRunning},
			tl:   nil,
			want: true,
		},
		{
			name: "idle with streaming message",
			sess: protocol.Session{ID: "s-msg", Status: protocol.SessionIdle},
			tl:   streamingTL,
			want: true,
		},
		{
			name: "idle with uncompleted thought",
			sess: protocol.Session{ID: "s-th", Status: protocol.SessionIdle},
			tl:   thinkingTL,
			want: true,
		},
		{
			name: "idle with completed message and thought",
			sess: protocol.Session{ID: "s-done", Status: protocol.SessionIdle},
			tl:   settledTL,
			want: false,
		},
		{
			name: "waiting_approval with streaming never reports running",
			sess: protocol.Session{ID: "s-wait", Status: protocol.SessionWaitingApproval},
			tl:   streamingTL,
			want: false,
		},
		{
			name: "error with streaming never reports running",
			sess: protocol.Session{ID: "s-err", Status: protocol.SessionError},
			tl:   streamingTL,
			want: false,
		},
		{
			name: "stopped with streaming never reports running",
			sess: protocol.Session{ID: "s-stop", Status: protocol.SessionStopped},
			tl:   streamingTL,
			want: false,
		},
		{
			name: "archived running never reports running",
			sess: protocol.Session{ID: "s-arch", Status: protocol.SessionRunning, Archived: true},
			tl:   streamingTL,
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := client.IsSessionEffectivelyRunning(tc.sess, tc.tl); got != tc.want {
				t.Fatalf("IsSessionEffectivelyRunning(%+v) = %v, want %v", tc.sess, got, tc.want)
			}
		})
	}

	// Verify GroupSessions (status + attention), ComputeAttentionBuckets, and ComputeLiveActivityState
	// all classify idle+streaming and idle+uncompleted-thought as working/running while keeping
	// waiting_approval, error, stopped, and settled in their proper tiers.
	snap := client.StateSnapshot{
		Hosts: []client.HostState{
			{Host: protocol.HostInfo{ID: "host-1", Name: "local", Mode: protocol.TransportLocal}},
		},
		Projects: []protocol.Project{
			{ID: "proj-1", HostID: "host-1", Name: "skein"},
		},
		Sessions: map[string]protocol.Session{
			"s-wait": {
				ID: "s-wait", ProjectID: "proj-1", HostID: "host-1", Title: "Waiting",
				Status: protocol.SessionWaitingApproval, UnreadApprovals: 1, UpdatedAt: t0.Add(6 * time.Minute),
			},
			"s-err": {
				ID: "s-err", ProjectID: "proj-1", HostID: "host-1", Title: "Errored",
				Status: protocol.SessionError, UpdatedAt: t0.Add(5 * time.Minute),
			},
			"s-idle-stream": {
				ID: "s-idle-stream", ProjectID: "proj-1", HostID: "host-1", Title: "Idle Streaming",
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(4 * time.Minute),
			},
			"s-idle-thought": {
				ID: "s-idle-thought", ProjectID: "proj-1", HostID: "host-1", Title: "Idle Thinking",
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(3 * time.Minute),
			},
			"s-stopped-stream": {
				ID: "s-stopped-stream", ProjectID: "proj-1", HostID: "host-1", Title: "Stopped",
				Status: protocol.SessionStopped, UpdatedAt: t0.Add(2 * time.Minute),
			},
			"s-settled": {
				ID: "s-settled", ProjectID: "proj-1", HostID: "host-1", Title: "Settled",
				Status: protocol.SessionIdle, UpdatedAt: t0.Add(time.Minute),
			},
		},
		Timelines: map[string]*client.SessionTimeline{
			"s-wait":           streamingTL,
			"s-err":            streamingTL,
			"s-idle-stream":    streamingTL,
			"s-idle-thought":   thinkingTL,
			"s-stopped-stream": streamingTL,
			"s-settled":        settledTL,
		},
	}

	statusGroups := client.GroupSessions(snap, client.SidebarGroupStatus, client.SidebarSortUpdated, "")
	byLabel := make(map[string][]string, len(statusGroups))
	for _, g := range statusGroups {
		byLabel[g.Label] = g.SessionIDs
	}
	// needs_you and working sort ascending by EffectiveSessionWaitingSince / EffectiveSessionWorkingSince (longest active first);
	// settled stays descending by UpdatedAt.
	if strings.Join(byLabel["needs_you"], ",") != "s-err,s-wait" {
		t.Fatalf("status needs_you = %v, want [s-err s-wait]", byLabel["needs_you"])
	}
	if strings.Join(byLabel["working"], ",") != "s-idle-thought,s-idle-stream" {
		t.Fatalf("status working = %v, want [s-idle-thought s-idle-stream]", byLabel["working"])
	}
	if strings.Join(byLabel["settled"], ",") != "s-stopped-stream,s-settled" {
		t.Fatalf("status settled = %v, want [s-stopped-stream s-settled]", byLabel["settled"])
	}

	attnGroups := client.GroupSessions(snap, client.SidebarGroupAttention, client.SidebarSortUpdated, "")
	if len(attnGroups) != 1 || strings.Join(attnGroups[0].SessionIDs, ",") != "s-err,s-wait,s-idle-thought,s-idle-stream,s-stopped-stream,s-settled" {
		t.Fatalf("attention group order = %+v", attnGroups)
	}

	buckets := client.BuildAttentionBuckets(snap)
	if len(buckets.NeedsYou) != 2 || len(buckets.Working) != 2 ||
		buckets.Working[0].SessionID != "s-idle-thought" || buckets.Working[1].SessionID != "s-idle-stream" {
		t.Fatalf("BuildAttentionBuckets working=%+v needsYou=%+v", buckets.Working, buckets.NeedsYou)
	}
	if len(buckets.Ready) != 2 || buckets.Ready[0].SessionID != "s-stopped-stream" || buckets.Ready[1].SessionID != "s-settled" {
		t.Fatalf("BuildAttentionBuckets ready=%+v", buckets.Ready)
	}

	live := client.ComputeLiveActivityState(snap)
	if live.RunningSessionCount != 2 || live.AttentionCount != 1 || live.ActiveCount != 3 {
		t.Fatalf("ComputeLiveActivityState counts = running:%d attn:%d active:%d, want 2/1/3",
			live.RunningSessionCount, live.AttentionCount, live.ActiveCount)
	}
}

func TestSessionStoppedClearsTimelineStreamingState(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-stop", "stop-box", token, nil)
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)

	mock.sessions["sess-stop-ev"] = protocol.Session{
		ID:        "sess-stop-ev",
		ProjectID: "proj-stop",
		HostID:    "host-stop",
		Title:     "Stop via Event",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		CreatedAt: now,
		UpdatedAt: now,
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-stop",
			Name:    "stop-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token: token,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-stop"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-stop", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	// Emit in-flight streaming message + uncompleted thought.
	mock.appendEvent("sess-stop-ev", "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-1",
		Delta:     "Analyzing...",
		Completed: false,
	})
	mock.appendEvent("sess-stop-ev", "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "Partial output...",
	})
	// Transition sess-stop-ev to SessionStopped via EventSessionUpdated.
	stopEv := mock.appendEvent("sess-stop-ev", "", protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-stop-ev",
		ProjectID: "proj-stop",
		HostID:    "host-stop",
		Title:     "Stop via Event",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionStopped,
		CreatedAt: now,
		UpdatedAt: now.Add(time.Minute),
	})

	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-stop")
		return st.SyncLocalSeq == stopEv.Seq
	})

	snap := pool.Snapshot()
	stoppedSess := snap.Sessions["sess-stop-ev"]
	stoppedTL := snap.Timelines["sess-stop-ev"]
	if stoppedSess.Status != protocol.SessionStopped {
		t.Fatalf("sess-stop-ev status = %q, want %q", stoppedSess.Status, protocol.SessionStopped)
	}
	if client.IsSessionEffectivelyRunning(stoppedSess, stoppedTL) {
		t.Fatal("stopped session must not report effectively running")
	}
	if stoppedTL == nil || len(stoppedTL.Messages) != 1 || stoppedTL.Messages[0].Streaming {
		t.Fatalf("expected Message.Streaming cleared on SessionStopped, got %+v", stoppedTL)
	}
	if len(stoppedTL.Thoughts) != 1 || !stoppedTL.Thoughts[0].Completed {
		t.Fatalf("expected Thought.Completed=true on SessionStopped, got %+v", stoppedTL)
	}

	// Even if session later becomes SessionIdle without new streaming events,
	// cleared Streaming/Completed flags ensure IsSessionEffectivelyRunning stays false.
	idleEv := mock.appendEvent("sess-stop-ev", "", protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-stop-ev",
		ProjectID: "proj-stop",
		HostID:    "host-stop",
		Title:     "Stop via Event",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now.Add(2 * time.Minute),
	})
	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-stop")
		return st.SyncLocalSeq == idleEv.Seq
	})
	afterIdle := pool.Snapshot()
	if client.IsSessionEffectivelyRunning(afterIdle.Sessions["sess-stop-ev"], afterIdle.Timelines["sess-stop-ev"]) {
		t.Fatal("session returned to idle after stop must not report effectively running from stale flags")
	}
}
