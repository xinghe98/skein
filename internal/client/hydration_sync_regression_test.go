package client_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPartialPageIdleSessionNeverStuckRunningAndResumesFromCursor(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-p1", "partial-box", token, nil)
	now := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)

	mock.projects["proj-p1"] = protocol.Project{
		ID:            "proj-p1",
		HostID:        "host-p1",
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	mock.worktrees["proj-p1"] = []protocol.WorktreeInfo{
		{ID: "wt-p1", ProjectID: "proj-p1", Name: "main", Branch: "main", IsMain: true, UpdatedAt: now},
	}

	const (
		sid            = "sess-partial-500"
		page1MaxSeq    = uint64(54658)
		sessionLastSeq = uint64(60146)
	)
	mock.mu.Lock()
	mock.nextSeq = sessionLastSeq
	mock.sessions[sid] = protocol.Session{
		ID:         sid,
		ProjectID:  "proj-p1",
		WorktreeID: "wt-p1",
		HostID:     "host-p1",
		Title:      "Completed Long Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionIdle,
		LastSeq:    sessionLastSeq,
		CreatedAt:  now,
		UpdatedAt:  now.Add(10 * time.Minute),
	}
	mock.mu.Unlock()

	page1 := []protocol.EventEnvelope{
		mustStatusTestEnvelope(t, 54000, sid, "", now, protocol.EventSessionCreated, protocol.Session{
			ID:         sid,
			ProjectID:  "proj-p1",
			WorktreeID: "wt-p1",
			HostID:     "host-p1",
			Title:      "Completed Long Session",
			Harness:    protocol.HarnessAntigravity,
			Status:     protocol.SessionIdle,
			CreatedAt:  now,
			UpdatedAt:  now,
		}),
		mustStatusTestEnvelope(t, 54001, sid, "turn-1", now.Add(time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-1",
			Prompt:  "Analyze mobile hydration",
			Harness: protocol.HarnessAntigravity,
		}),
		// Exact 500th event on Page 1 ends mid-thought (Completed: false).
		mustStatusTestEnvelope(t, page1MaxSeq, sid, "turn-1", now.Add(2*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th-partial",
			Delta:     "First half of reasoning...",
			Completed: false,
		}),
	}
	page2 := []protocol.EventEnvelope{
		mustStatusTestEnvelope(t, page1MaxSeq+1, sid, "turn-1", now.Add(3*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th-partial",
			Delta:     " second half done.",
			Completed: true,
		}),
		mustStatusTestEnvelope(t, page1MaxSeq+2, sid, "turn-1", now.Add(4*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg-final",
			Role:      protocol.RoleAssistant,
			Content:   "Final verified answer",
		}),
		mustStatusTestEnvelope(t, page1MaxSeq+3, sid, "turn-1", now.Add(5*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-1",
			StopReason: "end_turn",
		}),
	}

	var (
		failPage2 atomic.Bool
		reqMu     sync.Mutex
		reqs      []protocol.ReplayEventsParams
	)
	failPage2.Store(true)
	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if p.SessionID == "" {
			return protocol.ReplayEventsResult{CurrentSeq: sessionLastSeq, Events: []protocol.EventEnvelope{}, HasMore: false}, nil, false
		}
		reqMu.Lock()
		reqs = append(reqs, p)
		reqMu.Unlock()

		if p.AfterSeq == 0 {
			return protocol.ReplayEventsResult{
				Events:     page1,
				CurrentSeq: sessionLastSeq,
				HasMore:    true,
			}, nil, false
		}
		if failPage2.Load() {
			return protocol.ReplayEventsResult{}, protocol.NewRPCError(
				protocol.CodeInternalError,
				protocol.ErrInternal,
				"simulated relay page-2 timeout",
				nil,
			), false
		}
		// Page 2 completes with CurrentSeq = sessionLastSeq (e.g. trailing diff.updated excluded).
		return protocol.ReplayEventsResult{
			Events:     page2,
			CurrentSeq: sessionLastSeq,
			HasMore:    false,
		}, nil, false
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-p1",
			Name:    "partial-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: sessionLastSeq,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-p1"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// HydrateHostWorkspace runs Phase 1 (ListSessions) and Phase 3 (HydrateSessionTimeline).
	// Page 1 applies; Page 2 fails (best-effort swallowed in Phase 3).
	if err := pool.HydrateHostWorkspace(ctx, "host-p1"); err != nil {
		t.Fatalf("HydrateHostWorkspace: %v", err)
	}

	if !pool.NeedsSessionTimelineBackfill(sid) {
		t.Fatal("expected NeedsSessionTimelineBackfill=true after Page 2 failure")
	}
	if !pool.HasIncompleteSessionTimelines("host-p1") {
		t.Fatal("expected HasIncompleteSessionTimelines=true after Page 2 failure")
	}

	snap1, revs1 := pool.SnapshotDelta(nil)
	sess1 := snap1.Sessions[sid]
	tl1 := snap1.Timelines[sid]
	if tl1 == nil {
		t.Fatal("expected partial timeline present in snapshot")
	}
	if !tl1.TimelineIncomplete {
		t.Fatal("expected TimelineIncomplete=true after mid-pagination abort")
	}
	if len(tl1.Thoughts) != 1 || !tl1.Thoughts[0].Completed {
		t.Fatalf("expected cloned truncated Page-1 thought normalized to Completed=true for idle session, got %+v", tl1.Thoughts)
	}
	if client.IsSessionEffectivelyRunning(sess1, tl1) {
		t.Fatal("idle session with truncated Page-1 thought MUST NOT report IsSessionEffectivelyRunning=true")
	}

	// Verify all Layer 1 classifiers (full-snapshot and pool scoped reads) classify it as settled, NEVER working.
	for _, groups := range [][]client.SidebarGroup{
		client.GroupSessions(snap1, client.SidebarGroupStatus, client.SidebarSortUpdated, ""),
		pool.GroupedSessions(client.SidebarGroupStatus, client.SidebarSortUpdated, ""),
	} {
		for _, g := range groups {
			if g.Label == "working" {
				t.Fatalf("expected no working group for truncated idle session, got %+v", groups)
			}
		}
		if len(groups) != 1 || groups[0].Label != "settled" || len(groups[0].SessionIDs) != 1 || groups[0].SessionIDs[0] != sid {
			t.Fatalf("expected session in settled group, got %+v", groups)
		}
	}
	for _, buckets := range []client.AttentionBuckets{
		client.BuildAttentionBuckets(snap1),
		pool.BuildAttentionBuckets(),
	} {
		if len(buckets.Working) != 0 {
			t.Fatalf("expected 0 working sessions in AttentionBuckets, got %+v", buckets.Working)
		}
		if len(buckets.Ready) != 1 || buckets.Ready[0].SessionID != sid {
			t.Fatalf("expected truncated idle session in Ready bucket, got %+v", buckets.Ready)
		}
	}
	for _, live := range []client.LiveActivitySnapshot{
		client.ComputeLiveActivityState(snap1),
		pool.ComputeLiveActivityState(),
	} {
		if live.RunningSessionCount != 0 || live.ActiveCount != 0 {
			t.Fatalf("expected LiveActivity running=0 active=0, got %+v", live)
		}
	}
	if wtTotal, wtRunning := pool.WorktreeSessionCounts("wt-p1"); wtTotal != 1 || wtRunning != 0 {
		t.Fatalf("WorktreeSessionCounts(wt-p1) = (%d, %d), want (1, 0)", wtTotal, wtRunning)
	}
	interleaved := pool.BuildInterleavedTimeline(sid)
	for _, item := range interleaved {
		if item.IsStreaming {
			t.Fatalf("BuildInterleavedTimeline must not mark truncated idle session streaming: %+v", item)
		}
	}

	// Retry HydrateSessionTimeline now that Page 2 succeeds: MUST resume directly from page1MaxSeq
	// without re-fetching Page 1 and MUST set ExcludeDiffs=true.
	failPage2.Store(false)
	if err := pool.HydrateSessionTimeline(ctx, "host-p1", sid); err != nil {
		t.Fatalf("HydrateSessionTimeline(retry): %v", err)
	}

	reqMu.Lock()
	gotReqs := append([]protocol.ReplayEventsParams(nil), reqs...)
	reqMu.Unlock()
	if len(gotReqs) != 3 {
		t.Fatalf("expected 3 total replay requests (Page1, failed Page2, resumed Page2), got %d: %+v", len(gotReqs), gotReqs)
	}
	for i, r := range gotReqs {
		if !r.ExcludeDiffs {
			t.Fatalf("replay request[%d] missing ExcludeDiffs=true: %+v", i, r)
		}
	}
	if gotReqs[0].AfterSeq != 0 || gotReqs[1].AfterSeq != page1MaxSeq || gotReqs[2].AfterSeq != page1MaxSeq {
		t.Fatalf("expected AfterSeq progression [0, %d, %d], got [%d, %d, %d]",
			page1MaxSeq, page1MaxSeq, gotReqs[0].AfterSeq, gotReqs[1].AfterSeq, gotReqs[2].AfterSeq)
	}

	if pool.NeedsSessionTimelineBackfill(sid) {
		t.Fatal("expected NeedsSessionTimelineBackfill=false after Page 2 completion")
	}
	if pool.HasIncompleteSessionTimelines("host-p1") {
		t.Fatal("expected HasIncompleteSessionTimelines=false after Page 2 completion")
	}

	deltaSnap, _ := pool.SnapshotDelta(revs1)
	tl2 := deltaSnap.Timelines[sid]
	if tl2 == nil {
		t.Fatal("expected updated timeline included in SnapshotDelta after Page 2 completion")
	}
	if tl2.TimelineIncomplete {
		t.Fatal("expected TimelineIncomplete=false after Page 2 completion")
	}
	if len(tl2.Thoughts) != 1 || tl2.Thoughts[0].Content != "First half of reasoning... second half done." || !tl2.Thoughts[0].Completed {
		t.Fatalf("unexpected merged thought after Page 2 resume: %+v", tl2.Thoughts)
	}
	if len(tl2.Messages) != 2 || tl2.Messages[1].Content != "Final verified answer" || tl2.Messages[1].Streaming {
		t.Fatalf("unexpected messages after Page 2 resume: %+v", tl2.Messages)
	}
	if client.IsSessionEffectivelyRunning(deltaSnap.Sessions[sid], tl2) {
		t.Fatal("completed idle session must not report effectively running")
	}
}

func TestLiveDiffBeforePartialPageResumesFromBackfillCursorNotDiffSeq(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-sc", "scenarioc-box", token, nil)
	now := time.Date(2026, 12, 13, 18, 15, 0, 0, time.UTC)

	const (
		sid            = "sess-scenario-c"
		page1MaxSeq    = uint64(54658)
		sessionLastSeq = uint64(60146)
	)
	mock.mu.Lock()
	mock.nextSeq = sessionLastSeq - 1
	mock.sessions[sid] = protocol.Session{
		ID:         sid,
		ProjectID:  "proj-sc",
		WorktreeID: "wt-sc",
		HostID:     "host-sc",
		Title:      "Scenario C Session",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		LastSeq:    sessionLastSeq,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	mock.mu.Unlock()

	page1 := []protocol.EventEnvelope{
		mustStatusTestEnvelope(t, 54000, sid, "", now, protocol.EventSessionCreated, protocol.Session{
			ID:         sid,
			ProjectID:  "proj-sc",
			WorktreeID: "wt-sc",
			HostID:     "host-sc",
			Title:      "Scenario C Session",
			Harness:    protocol.HarnessCodex,
			Status:     protocol.SessionIdle,
			CreatedAt:  now,
			UpdatedAt:  now,
		}),
		mustStatusTestEnvelope(t, 54001, sid, "turn-1", now.Add(time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-1",
			Prompt:  "Start work",
			Harness: protocol.HarnessCodex,
		}),
		mustStatusTestEnvelope(t, page1MaxSeq, sid, "turn-1", now.Add(2*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
			ThoughtID: "th-c",
			Delta:     "Mid-page thought",
			Completed: false,
		}),
	}
	page2 := []protocol.EventEnvelope{
		mustStatusTestEnvelope(t, 55000, sid, "turn-1", now.Add(3*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
			MessageID: "msg-c",
			Role:      protocol.RoleAssistant,
			Content:   "Recovered middle reply",
		}),
		mustStatusTestEnvelope(t, 55001, sid, "turn-1", now.Add(4*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-1",
			StopReason: "end_turn",
		}),
	}

	var (
		failPage2 atomic.Bool
		reqMu     sync.Mutex
		afterSeqs []uint64
	)
	failPage2.Store(true)
	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if p.SessionID == "" {
			return protocol.ReplayEventsResult{CurrentSeq: sessionLastSeq - 1, Events: []protocol.EventEnvelope{}, HasMore: false}, nil, false
		}
		reqMu.Lock()
		afterSeqs = append(afterSeqs, p.AfterSeq)
		reqMu.Unlock()

		if p.AfterSeq == 0 {
			return protocol.ReplayEventsResult{Events: page1, CurrentSeq: sessionLastSeq, HasMore: true}, nil, false
		}
		if failPage2.Load() {
			return protocol.ReplayEventsResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "page 2 failed", nil), false
		}
		return protocol.ReplayEventsResult{Events: page2, CurrentSeq: sessionLastSeq, HasMore: false}, nil, false
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-sc",
			Name:    "scenarioc-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: sessionLastSeq - 1,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-sc"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-sc", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	// Push live diff.updated at seq=60146 BEFORE Page 1 runs so sessionLastProjectedSeq == sess.LastSeq == 60146.
	diffEv := mock.appendEvent(sid, "", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-sc",
		Patch:          "+changed\n",
		TotalAdditions: 1,
	})
	if diffEv.Seq != sessionLastSeq {
		t.Fatalf("expected live diff seq=%d, got %d", sessionLastSeq, diffEv.Seq)
	}
	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-sc")
		return st.SyncLocalSeq == sessionLastSeq
	})

	// First HydrateSessionTimeline loads Page 1 (seeing EventSessionCreated + transcript) and fails on Page 2.
	if err := pool.HydrateSessionTimeline(ctx, "host-sc", sid); err == nil {
		t.Fatal("expected Page 2 failure error from HydrateSessionTimeline")
	}

	// Even though sessionLastProjectedSeq == sess.LastSeq == 60146 and sessionSawCreate == true,
	// sessionBackfillCursor=54658 && !sessionBackfilled MUST keep backfill required and TimelineIncomplete=true!
	if !pool.NeedsSessionTimelineBackfill(sid) {
		t.Fatal("Scenario C: NeedsSessionTimelineBackfill must stay true after partial Page 1 behind live diff.updated")
	}
	if !pool.HasIncompleteSessionTimelines("host-sc") {
		t.Fatal("Scenario C: HasIncompleteSessionTimelines must stay true")
	}
	snapPartial := pool.Snapshot()
	if !snapPartial.Timelines[sid].TimelineIncomplete {
		t.Fatal("Scenario C: TimelineIncomplete must be true")
	}
	if client.IsSessionEffectivelyRunning(snapPartial.Sessions[sid], snapPartial.Timelines[sid]) {
		t.Fatal("Scenario C: idle session must not report effectively running")
	}

	// Retry MUST resume from sessionBackfillCursor (54658), NOT diff.updated seq (60146)!
	failPage2.Store(false)
	if err := pool.HydrateSessionTimeline(ctx, "host-sc", sid); err != nil {
		t.Fatalf("HydrateSessionTimeline(retry): %v", err)
	}

	reqMu.Lock()
	gotAfterSeqs := append([]uint64(nil), afterSeqs...)
	reqMu.Unlock()
	if len(gotAfterSeqs) != 3 || gotAfterSeqs[0] != 0 || gotAfterSeqs[1] != page1MaxSeq || gotAfterSeqs[2] != page1MaxSeq {
		t.Fatalf("Scenario C: expected afterSeqs [0, %d, %d], got %v", page1MaxSeq, page1MaxSeq, gotAfterSeqs)
	}

	if pool.NeedsSessionTimelineBackfill(sid) {
		t.Fatal("Scenario C: NeedsSessionTimelineBackfill must be false after retry succeeds")
	}
	snapDone := pool.Snapshot()
	tlDone := snapDone.Timelines[sid]
	if tlDone.TimelineIncomplete {
		t.Fatal("Scenario C: TimelineIncomplete must be false after retry succeeds")
	}
	if len(tlDone.Messages) != 2 || tlDone.Messages[1].Content != "Recovered middle reply" {
		t.Fatalf("Scenario C: expected missing middle reply recovered, got %+v", tlDone.Messages)
	}
}

func TestHydrateSessionTimelineSingleFlightDeduplicatesConcurrentCalls(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-sf", "singleflight-box", token, nil)
	now := time.Date(2026, 12, 13, 18, 25, 0, 0, time.UTC)
	const sid = "sess-sf"
	mock.mu.Lock()
	mock.nextSeq = 10
	mock.sessions[sid] = protocol.Session{
		ID:        sid,
		ProjectID: "proj-sf",
		HostID:    "host-sf",
		Title:     "Single Flight",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		LastSeq:   10,
		CreatedAt: now,
		UpdatedAt: now,
	}
	mock.mu.Unlock()

	entered := make(chan struct{})
	release := make(chan struct{})
	var replayCount atomic.Int32
	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if p.SessionID == "" {
			return protocol.ReplayEventsResult{CurrentSeq: 10, Events: []protocol.EventEnvelope{}, HasMore: false}, nil, false
		}
		if replayCount.Add(1) == 1 {
			close(entered)
		}
		<-release
		return protocol.ReplayEventsResult{
			CurrentSeq: 10,
			HasMore:    false,
			Events: []protocol.EventEnvelope{
				mustStatusTestEnvelope(t, 10, sid, "turn-1", now, protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
					MessageID: "msg-sf",
					Role:      protocol.RoleAssistant,
					Content:   "Single-flight reply",
				}),
			},
		}, nil, false
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host:       protocol.HostInfo{ID: "host-sf", Name: "singleflight-box", Mode: protocol.TransportLocal, Address: wsAddr},
		Token:      token,
		InitialSeq: 10,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-sf"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-sf", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	errCh := make(chan error, 2)
	go func() { errCh <- pool.HydrateSessionTimeline(ctx, "host-sf", sid) }()
	<-entered
	go func() { errCh <- pool.HydrateSessionTimeline(ctx, "host-sf", sid) }()
	time.Sleep(30 * time.Millisecond)
	close(release)

	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil {
			t.Fatalf("concurrent HydrateSessionTimeline[%d]: %v", i, err)
		}
	}
	if got := replayCount.Load(); got != 1 {
		t.Fatalf("expected single-flight to issue 1 events.replay call, got %d", got)
	}
	if tl := pool.Snapshot().Timelines[sid]; tl == nil || len(tl.Messages) != 1 || tl.Messages[0].Content != "Single-flight reply" {
		t.Fatalf("unexpected single-flight timeline: %+v", tl)
	}
}

func TestSessionIdleReconcilesStaleStreamingRespectingSeq(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-idle", "idle-box", token, nil)
	now := time.Date(2026, 12, 13, 18, 30, 0, 0, time.UTC)

	mock.appendEvent("sess-idle-ev", "", protocol.EventSessionCreated, protocol.Session{
		ID:        "sess-idle-ev",
		ProjectID: "proj-idle",
		HostID:    "host-idle",
		Title:     "Idle Event Reconcile",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now,
	})

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-idle",
		Name:    "idle-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-idle"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	// Emit turn.started + unclosed thought + streaming message, then transition directly via EventSessionUpdated(idle).
	mock.appendEvent("sess-idle-ev", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-1",
		Prompt:  "Check idle reconcile",
		Harness: protocol.HarnessCodex,
	})
	mock.appendEvent("sess-idle-ev", "turn-1", protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
		ThoughtID: "th-1",
		Delta:     "Thinking...",
		Completed: false,
	})
	mock.appendEvent("sess-idle-ev", "turn-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-1",
		Role:      protocol.RoleAssistant,
		Delta:     "Streaming reply...",
	})
	idleEv := mock.appendEvent("sess-idle-ev", "", protocol.EventSessionUpdated, protocol.Session{
		ID:        "sess-idle-ev",
		ProjectID: "proj-idle",
		HostID:    "host-idle",
		Title:     "Idle Event Reconcile",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		CreatedAt: now,
		UpdatedAt: now.Add(time.Minute),
	})

	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-idle")
		return st.SyncLocalSeq == idleEv.Seq
	})

	snap := pool.Snapshot()
	sess := snap.Sessions["sess-idle-ev"]
	tl := snap.Timelines["sess-idle-ev"]
	if sess.Status != protocol.SessionIdle {
		t.Fatalf("status = %q, want idle", sess.Status)
	}
	if client.IsSessionEffectivelyRunning(sess, tl) {
		t.Fatal("EventSessionUpdated(idle) must clear stale streaming/thought flags so session is not effectively running")
	}
	if len(tl.Messages) < 2 || tl.Messages[1].Streaming {
		t.Fatalf("expected assistant message Streaming=false after EventSessionUpdated(idle), got %+v", tl.Messages)
	}
	if len(tl.Thoughts) != 1 || !tl.Thoughts[0].Completed {
		t.Fatalf("expected thought Completed=true after EventSessionUpdated(idle), got %+v", tl.Thoughts)
	}

	// Start a newer live turn (seq > idleEv.Seq) and verify stale ListSessions(idle, LastSeq=idleEv.Seq)
	// does NOT clobber the newer live running turn or clear its streaming message.
	mock.appendEvent("sess-idle-ev", "turn-2", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "turn-2",
		Prompt:  "New live turn",
		Harness: protocol.HarnessCodex,
	})
	liveDelta := mock.appendEvent("sess-idle-ev", "turn-2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-2",
		Role:      protocol.RoleAssistant,
		Delta:     "Live turn 2 chunk",
	})
	waitForCondition(t, 2*time.Second, func() bool {
		st, _ := pool.HostState("host-idle")
		return st.SyncLocalSeq == liveDelta.Seq
	})

	mock.mu.Lock()
	mock.sessions["sess-idle-ev"] = protocol.Session{
		ID:        "sess-idle-ev",
		ProjectID: "proj-idle",
		HostID:    "host-idle",
		Title:     "Idle Event Reconcile",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionIdle,
		LastSeq:   idleEv.Seq, // stale behind liveDelta.Seq
		CreatedAt: now,
		UpdatedAt: now.Add(time.Minute),
	}
	mock.mu.Unlock()

	if _, err := pool.ListSessions(ctx, "host-idle", "", false); err != nil {
		t.Fatalf("ListSessions(stale): %v", err)
	}
	afterStale := pool.Snapshot()
	if afterStale.Sessions["sess-idle-ev"].Status != protocol.SessionRunning {
		t.Fatalf("stale ListSessions clobbered running status: %q", afterStale.Sessions["sess-idle-ev"].Status)
	}
	if !client.IsSessionEffectivelyRunning(afterStale.Sessions["sess-idle-ev"], afterStale.Timelines["sess-idle-ev"]) {
		t.Fatal("newer live turn must remain effectively running after stale ListSessions")
	}

	// Now an authoritative ListSessions(idle, LastSeq=liveDelta.Seq+1) DOES reconcile and clear streaming.
	mock.mu.Lock()
	s := mock.sessions["sess-idle-ev"]
	s.LastSeq = liveDelta.Seq + 1
	mock.sessions["sess-idle-ev"] = s
	mock.mu.Unlock()
	if _, err := pool.ListSessions(ctx, "host-idle", "", false); err != nil {
		t.Fatalf("ListSessions(authoritative): %v", err)
	}
	afterAuth := pool.Snapshot()
	if afterAuth.Sessions["sess-idle-ev"].Status != protocol.SessionIdle {
		t.Fatalf("authoritative ListSessions(idle) status = %q, want idle", afterAuth.Sessions["sess-idle-ev"].Status)
	}
	if client.IsSessionEffectivelyRunning(afterAuth.Sessions["sess-idle-ev"], afterAuth.Timelines["sess-idle-ev"]) {
		t.Fatal("authoritative ListSessions(idle) with newer LastSeq must clear stale streaming state")
	}
}

func TestHeartbeatCurrentSeqTriggersTailGapBackfill(t *testing.T) {
	t.Run("dropped_reason_triggers_immediate_backfill", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}

		mock := newMockDaemonServer("host-hb-drop", "hb-drop-box", token, nil)
		now := time.Date(2026, 12, 13, 19, 0, 0, 0, time.UTC)

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
		defer func() { _ = pool.Close() }()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      "host-hb-drop",
			Name:    "hb-drop-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(ctx, "host-hb-drop"); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		mock.appendEvent("sess-hb-1", "", protocol.EventSessionCreated, protocol.Session{
			ID:        "sess-hb-1",
			ProjectID: "proj-hb",
			HostID:    "host-hb-drop",
			Title:     "Heartbeat Drop Test",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionIdle,
			CreatedAt: now,
			UpdatedAt: now,
		})
		startEv := mock.appendEvent("sess-hb-1", "turn-1", protocol.EventTurnStarted, protocol.TurnStartedPayload{
			TurnID:  "turn-1",
			Prompt:  "Run task",
			Harness: protocol.HarnessCodex,
		})
		waitForCondition(t, 2*time.Second, func() bool {
			st, _ := pool.HostState("host-hb-drop")
			return st.SyncLocalSeq == startEv.Seq
		})
		if got := pool.Snapshot().Sessions["sess-hb-1"].Status; got != protocol.SessionRunning {
			t.Fatalf("expected sess-hb-1 running, got %q", got)
		}

		// Commit turn.completed directly to mock.events WITHOUT pushing events.push (dropped tail).
		mock.mu.Lock()
		mock.nextSeq++
		missedSeq := mock.nextSeq
		missedEv := mustStatusTestEnvelope(t, missedSeq, "sess-hb-1", "turn-1", now.Add(time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-1",
			StopReason: "end_turn",
		})
		mock.events = append(mock.events, missedEv)
		mock.mu.Unlock()

		// Emit daemon.heartbeat carrying current_seq + reason="dropped" immediately (<2s since last event).
		mock.broadcastNotification(protocol.NotifyHeartbeat, map[string]any{
			"ts":          time.Now().UTC(),
			"current_seq": missedSeq,
			"reason":      "dropped",
		})

		waitForCondition(t, 3*time.Second, func() bool {
			snap := pool.Snapshot()
			st, ok := snap.HostByID("host-hb-drop")
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == missedSeq &&
				snap.Sessions["sess-hb-1"].Status == protocol.SessionIdle
		})
		snap := pool.Snapshot()
		if client.IsSessionEffectivelyRunning(snap.Sessions["sess-hb-1"], snap.Timelines["sess-hb-1"]) {
			t.Fatal("expected sess-hb-1 settled after heartbeat tail-gap backfill")
		}
	})

	t.Run("quiet_heartbeat_without_reason_backfills_tail", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}

		mock := newMockDaemonServer("host-hb-quiet", "hb-quiet-box", token, nil)
		now := time.Date(2026, 12, 13, 19, 5, 0, 0, time.UTC)

		mock.mu.Lock()
		mock.nextSeq = 10
		mock.sessions["sess-hb-q"] = protocol.Session{
			ID:        "sess-hb-q",
			ProjectID: "proj-hb",
			HostID:    "host-hb-quiet",
			Title:     "Heartbeat Quiet Test",
			Harness:   protocol.HarnessCodex,
			Status:    protocol.SessionRunning,
			LastSeq:   10,
			CreatedAt: now,
			UpdatedAt: now,
		}
		mock.mu.Unlock()

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
		defer func() { _ = pool.Close() }()

		// InitialSeq=10 so no replay events fire during connect (e.lastEventAt is zero -> quiet window satisfied).
		if err := pool.RegisterHost(client.HostRegistration{
			Host: protocol.HostInfo{
				ID:      "host-hb-quiet",
				Name:    "hb-quiet-box",
				Mode:    protocol.TransportLocal,
				Address: wsAddr,
			},
			Token:      token,
			InitialSeq: 10,
		}); err != nil {
			t.Fatalf("RegisterHost: %v", err)
		}
		if err := pool.ConnectHost(ctx, "host-hb-quiet"); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}
		if _, err := pool.ListSessions(ctx, "host-hb-quiet", "", false); err != nil {
			t.Fatalf("ListSessions: %v", err)
		}
		if got := pool.Snapshot().Sessions["sess-hb-q"].Status; got != protocol.SessionRunning {
			t.Fatalf("expected sess-hb-q running, got %q", got)
		}

		// Commit turn.completed at seq=11 without pushing events.push.
		mock.mu.Lock()
		mock.nextSeq = 11
		mock.events = append(mock.events, mustStatusTestEnvelope(t, 11, "sess-hb-q", "turn-q", now.Add(time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
			TurnID:     "turn-q",
			StopReason: "end_turn",
		}))
		mock.mu.Unlock()

		// Periodic heartbeat WITHOUT reason="dropped".
		mock.broadcastNotification(protocol.NotifyHeartbeat, map[string]any{
			"ts":          time.Now().UTC(),
			"current_seq": uint64(11),
		})

		waitForCondition(t, 3*time.Second, func() bool {
			snap := pool.Snapshot()
			st, ok := snap.HostByID("host-hb-quiet")
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == 11 &&
				snap.Sessions["sess-hb-q"].Status == protocol.SessionIdle
		})
	})
}

func TestResumeConnectionsPingBackfillsTailAndRetriesIncompleteTimelines(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	mock := newMockDaemonServer("host-resume-heal", "resume-heal-box", token, nil)
	now := time.Date(2026, 12, 13, 19, 30, 0, 0, time.UTC)

	const (
		runningSID    = "sess-resume-running"
		incompleteSID = "sess-resume-incomplete"
		page1Cursor   = uint64(100)
	)

	mock.mu.Lock()
	mock.nextSeq = 200
	mock.sessions[runningSID] = protocol.Session{
		ID:        runningSID,
		ProjectID: "proj-rh",
		HostID:    "host-resume-heal",
		Title:     "Missed Turn Completion",
		Harness:   protocol.HarnessCodex,
		Status:    protocol.SessionRunning,
		LastSeq:   200,
		CreatedAt: now,
		UpdatedAt: now.Add(2 * time.Minute),
	}
	mock.sessions[incompleteSID] = protocol.Session{
		ID:        incompleteSID,
		ProjectID: "proj-rh",
		HostID:    "host-resume-heal",
		Title:     "Truncated History",
		Harness:   protocol.HarnessAntigravity,
		Status:    protocol.SessionIdle,
		LastSeq:   200,
		CreatedAt: now,
		UpdatedAt: now.Add(time.Minute),
	}
	mock.mu.Unlock()

	var (
		failIncompletePage2 atomic.Bool
		missedTailSeq       atomic.Uint64
		incReqMu            sync.Mutex
		incAfterSeqs        []uint64
	)
	failIncompletePage2.Store(true)
	missedTailSeq.Store(200)

	mock.onDaemonPing = func(_ context.Context) (any, *protocol.RPCError, bool) {
		return map[string]any{
			"pong":        true,
			"current_seq": missedTailSeq.Load(),
		}, nil, false
	}

	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		if p.SessionID == incompleteSID {
			incReqMu.Lock()
			incAfterSeqs = append(incAfterSeqs, p.AfterSeq)
			incReqMu.Unlock()
			if p.AfterSeq == 0 {
				return protocol.ReplayEventsResult{
					CurrentSeq: missedTailSeq.Load(),
					HasMore:    true,
					Events: []protocol.EventEnvelope{
						mustStatusTestEnvelope(t, 50, incompleteSID, "", now, protocol.EventSessionCreated, mock.sessions[incompleteSID]),
						mustStatusTestEnvelope(t, page1Cursor, incompleteSID, "turn-inc", now.Add(time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
							ThoughtID: "th-inc",
							Delta:     "Partial thought...",
							Completed: false,
						}),
					},
				}, nil, false
			}
			if failIncompletePage2.Load() {
				return protocol.ReplayEventsResult{}, protocol.NewRPCError(protocol.CodeInternalError, protocol.ErrInternal, "simulated timeout", nil), false
			}
			return protocol.ReplayEventsResult{
				CurrentSeq: missedTailSeq.Load(),
				HasMore:    false,
				Events: []protocol.EventEnvelope{
					mustStatusTestEnvelope(t, 150, incompleteSID, "turn-inc", now.Add(2*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
						MessageID: "msg-inc",
						Role:      protocol.RoleAssistant,
						Content:   "Healed after resume",
					}),
					mustStatusTestEnvelope(t, 151, incompleteSID, "turn-inc", now.Add(3*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
						TurnID:     "turn-inc",
						StopReason: "end_turn",
					}),
				},
			}, nil, false
		}
		// Host-level replay for missed tail events > AfterSeq.
		cur := missedTailSeq.Load()
		var out []protocol.EventEnvelope
		if p.AfterSeq < 201 && cur >= 201 {
			out = append(out, mustStatusTestEnvelope(t, 201, runningSID, "turn-run", now.Add(4*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     "turn-run",
				StopReason: "end_turn",
			}))
		}
		return protocol.ReplayEventsResult{
			CurrentSeq: cur,
			HasMore:    false,
			Events:     out,
		}, nil, false
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      "host-resume-heal",
			Name:    "resume-heal-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: 200,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, "host-resume-heal"); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListSessions(ctx, "host-resume-heal", "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	// Simulate partial hydration failure on incompleteSID (Page 1 applied, Page 2 fails).
	if err := pool.HydrateSessionTimeline(ctx, "host-resume-heal", incompleteSID); err == nil {
		t.Fatal("expected initial Page 2 failure on incompleteSID")
	}
	if !pool.HasIncompleteSessionTimelines("host-resume-heal") {
		t.Fatal("expected HasIncompleteSessionTimelines=true before ResumeConnections")
	}

	// Now server advances to seq=201 (turn.completed for runningSID) without pushing,
	// and Page 2 for incompleteSID is healthy again.
	missedTailSeq.Store(201)
	failIncompletePage2.Store(false)

	pool.ResumeConnections(ctx)

	waitForCondition(t, 4*time.Second, func() bool {
		snap := pool.Snapshot()
		st, ok := snap.HostByID("host-resume-heal")
		tlInc := snap.Timelines[incompleteSID]
		return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == 201 &&
			snap.Sessions[runningSID].Status == protocol.SessionIdle &&
			tlInc != nil && !tlInc.TimelineIncomplete &&
			len(tlInc.Messages) == 1 && tlInc.Messages[0].Content == "Healed after resume"
	})

	if pool.HasIncompleteSessionTimelines("host-resume-heal") {
		t.Fatal("expected HasIncompleteSessionTimelines=false after ResumeConnections healing")
	}
	incReqMu.Lock()
	gotIncAfter := append([]uint64(nil), incAfterSeqs...)
	incReqMu.Unlock()
	if len(gotIncAfter) < 3 || gotIncAfter[len(gotIncAfter)-1] != page1Cursor {
		t.Fatalf("expected ResumeConnections retry to resume from cursor %d, got afterSeqs=%v", page1Cursor, gotIncAfter)
	}
}

func TestP0_1_EndToEndHydrateSessionTimelinePreservesHistoryAfter600LiveDeltas(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}

	const (
		hostID     = "host-p01-e2e"
		sid        = "sess-p01-history"
		initialSeq = uint64(1000)
		liveDeltas = 600
	)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

	mock := newMockDaemonServer(hostID, "p01-box", token, nil)
	mock.projects["proj-p01"] = protocol.Project{
		ID:            "proj-p01",
		HostID:        hostID,
		Name:          "skein",
		RootPath:      "/repo/skein",
		DefaultBranch: "main",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	mock.worktrees["proj-p01"] = []protocol.WorktreeInfo{
		{ID: "wt-p01", ProjectID: "proj-p01", Name: "main", Branch: "main", IsMain: true, UpdatedAt: now},
	}

	// Build 1000 historical events (seq 1..1000):
	// seq 1: session.created
	// seq 2..999 (499 turns): odd=turn.started, even=message.completed (each with unique turn/msg)
	// seq 1000: turn.completed for last historical turn
	history := make([]protocol.EventEnvelope, 0, initialSeq)
	history = append(history, mustStatusTestEnvelope(t, 1, sid, "", now, protocol.EventSessionCreated, protocol.Session{
		ID:         sid,
		ProjectID:  "proj-p01",
		WorktreeID: "wt-p01",
		HostID:     hostID,
		Title:      "Long Backfill Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionRunning,
		CreatedAt:  now,
		UpdatedAt:  now,
	}))
	const histPairs = 499 // seq 2..999 => 499 user + 499 assistant messages
	for i := 0; i < histPairs; i++ {
		turnID := fmt.Sprintf("hist-turn-%03d", i+1)
		uSeq := uint64(2 + i*2)
		aSeq := uSeq + 1
		history = append(history,
			mustStatusTestEnvelope(t, uSeq, sid, turnID, now.Add(time.Duration(uSeq)*time.Millisecond), protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  fmt.Sprintf("Historical prompt %03d", i+1),
				Harness: protocol.HarnessAntigravity,
			}),
			mustStatusTestEnvelope(t, aSeq, sid, turnID, now.Add(time.Duration(aSeq)*time.Millisecond), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: fmt.Sprintf("hist-msg-%03d", i+1),
				Role:      protocol.RoleAssistant,
				Content:   fmt.Sprintf("Historical reply %03d", i+1),
			}),
		)
	}
	history = append(history, mustStatusTestEnvelope(t, initialSeq, sid, "hist-turn-499", now.Add(time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "hist-turn-499",
		StopReason: "end_turn",
	}))

	mock.mu.Lock()
	mock.nextSeq = initialSeq
	mock.sessions[sid] = protocol.Session{
		ID:         sid,
		ProjectID:  "proj-p01",
		WorktreeID: "wt-p01",
		HostID:     hostID,
		Title:      "Long Backfill Session",
		Harness:    protocol.HarnessAntigravity,
		Status:     protocol.SessionRunning,
		LastSeq:    initialSeq,
		CreatedAt:  now,
		UpdatedAt:  now.Add(time.Second),
	}
	mock.mu.Unlock()

	mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
		mock.mu.Lock()
		curSeq := mock.nextSeq
		mock.mu.Unlock()
		if p.SessionID == "" {
			return protocol.ReplayEventsResult{CurrentSeq: curSeq, Events: []protocol.EventEnvelope{}, HasMore: false}, nil, false
		}
		limit := p.Limit
		if limit <= 0 {
			limit = 500
		}
		var page []protocol.EventEnvelope
		hasMore := false
		for _, ev := range history {
			if ev.Seq <= p.AfterSeq {
				continue
			}
			if len(page) >= limit {
				hasMore = true
				break
			}
			page = append(page, ev)
		}
		return protocol.ReplayEventsResult{
			CurrentSeq: curSeq,
			Events:     page,
			HasMore:    hasMore,
		}, nil, false
	}

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	pool := client.NewPool(client.PoolOptions{DisableAutoReconnect: true})
	defer func() { _ = pool.Close() }()

	if err := pool.RegisterHost(client.HostRegistration{
		Host: protocol.HostInfo{
			ID:      hostID,
			Name:    "p01-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		},
		Token:      token,
		InitialSeq: initialSeq,
	}); err != nil {
		t.Fatalf("RegisterHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	if _, err := pool.ListSessions(ctx, hostID, "", false); err != nil {
		t.Fatalf("ListSessions: %v", err)
	}

	// Receive 600 live streaming deltas (seq 1001..1600), crossing the 512 applied-seq window
	// BEFORE HydrateSessionTimeline has backfilled seq 1..1000.
	mock.broadcastEvent(mock.appendEvent(sid, "live-turn", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "live-turn",
		Prompt:  "Live prompt after reconnect",
		Harness: protocol.HarnessAntigravity,
	}))
	for i := 0; i < liveDeltas-1; i++ {
		mock.broadcastEvent(mock.appendEvent(sid, "live-turn", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "live-msg",
			Role:      protocol.RoleAssistant,
			Delta:     "x",
		}))
	}

	waitForCondition(t, 5*time.Second, func() bool {
		snap := pool.Snapshot()
		tl := snap.Timelines[sid]
		if tl == nil {
			return false
		}
		for _, m := range tl.Messages {
			if m.ID == "live-msg" && len(m.Content) == liveDeltas-1 {
				return true
			}
		}
		return false
	})

	// Now hydrate historical events 1..1000.
	if err := pool.HydrateSessionTimeline(ctx, hostID, sid); err != nil {
		t.Fatalf("HydrateSessionTimeline: %v", err)
	}

	snap := pool.Snapshot()
	tl := snap.Timelines[sid]
	if tl == nil {
		t.Fatalf("expected timeline for %s", sid)
	}
	if tl.TimelineIncomplete {
		t.Fatal("expected TimelineIncomplete=false after full historical backfill")
	}
	// Expect: 499 historical user + 499 historical assistant + 1 live user + 1 live assistant = 1000 messages.
	wantMessages := histPairs*2 + 2
	if len(tl.Messages) != wantMessages {
		t.Fatalf("expected all %d messages preserved (499 hist pairs + live turn), got %d", wantMessages, len(tl.Messages))
	}
	if tl.Messages[0].Seq != 2 || tl.Messages[0].Content != "Historical prompt 001" {
		t.Fatalf("expected earliest historical message at index 0 (seq=2), got %+v", tl.Messages[0])
	}
	if tl.Messages[histPairs*2-1].Seq != 999 || tl.Messages[histPairs*2-1].Content != "Historical reply 499" {
		t.Fatalf("expected last historical message at index %d (seq=999), got %+v", histPairs*2-1, tl.Messages[histPairs*2-1])
	}
	lastMsg := tl.Messages[len(tl.Messages)-1]
	if lastMsg.ID != "live-msg" || len(lastMsg.Content) != liveDeltas-1 {
		t.Fatalf("expected live streaming message preserved at tail with %d chars, got id=%q len=%d", liveDeltas-1, lastMsg.ID, len(lastMsg.Content))
	}
}

type inMemFrameStream struct {
	mode     protocol.TransportMode
	readCh   <-chan []byte
	writeCh  chan<- []byte
	closedCh chan struct{}
	closeFn  func()
}

func newInMemFrameStreamPair(mode protocol.TransportMode) (*inMemFrameStream, *inMemFrameStream) {
	c2s := make(chan []byte, 256)
	s2c := make(chan []byte, 256)
	closed := make(chan struct{})
	var once sync.Once
	closeBoth := func() {
		once.Do(func() { close(closed) })
	}
	cli := &inMemFrameStream{mode: mode, readCh: s2c, writeCh: c2s, closedCh: closed, closeFn: closeBoth}
	srv := &inMemFrameStream{mode: mode, readCh: c2s, writeCh: s2c, closedCh: closed, closeFn: closeBoth}
	return cli, srv
}

func (s *inMemFrameStream) Mode() protocol.TransportMode { return s.mode }
func (s *inMemFrameStream) Close() error                 { s.closeFn(); return nil }
func (s *inMemFrameStream) CloseNow() error              { s.closeFn(); return nil }

func (s *inMemFrameStream) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case <-s.closedCh:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	case frame := <-s.readCh:
		return slices.Clone(frame), nil
	}
}

func (s *inMemFrameStream) WriteFrame(ctx context.Context, frame []byte) error {
	cp := slices.Clone(frame)
	select {
	case <-s.closedCh:
		return io.ErrClosedPipe
	case <-ctx.Done():
		return ctx.Err()
	case s.writeCh <- cp:
		return nil
	}
}

type inMemMockDialer struct {
	mock *mockDaemonServer
	ctx  context.Context
}

func (d *inMemMockDialer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (d *inMemMockDialer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	cli, srv := newInMemFrameStreamPair(protocol.TransportLocal)
	go d.mock.serveStream(d.ctx, srv)
	return cli, nil
}

func TestColdStartInitialSeqMidTurnKeepsTimelineIncompleteUntilBackfilled(t *testing.T) {
	runScenario := func(t *testing.T, healViaResume bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}

		const (
			hostID     = "host-crash-midturn"
			sid        = "sess-crash-midturn"
			sidUpdated = "sess-crash-updated"
			initialSeq = uint64(10)
			latestSeq  = uint64(16)
		)
		now := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)

		mock := newMockDaemonServer(hostID, "crash-box", token, nil)
		mock.projects["proj-crash"] = protocol.Project{
			ID:            "proj-crash",
			HostID:        hostID,
			Name:          "skein",
			RootPath:      "/repo/skein",
			DefaultBranch: "main",
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		mock.worktrees["proj-crash"] = []protocol.WorktreeInfo{
			{ID: "wt-crash", ProjectID: "proj-crash", Name: "main", Branch: "main", IsMain: true, UpdatedAt: now},
		}

		// Pre-crash history (seq 1..10) persisted on daemon prior to client crash at InitialSeq=10.
		preCrashEvents := []protocol.EventEnvelope{
			mustStatusTestEnvelope(t, 1, sid, "", now, protocol.EventSessionCreated, protocol.Session{
				ID:         sid,
				ProjectID:  "proj-crash",
				WorktreeID: "wt-crash",
				HostID:     hostID,
				Title:      "Mid-Turn Crash Session",
				Harness:    protocol.HarnessAntigravity,
				Status:     protocol.SessionRunning,
				CreatedAt:  now,
				UpdatedAt:  now,
			}),
			mustStatusTestEnvelope(t, 2, sid, "turn-1", now.Add(1*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  "turn-1",
				Prompt:  "Historical prompt 1",
				Harness: protocol.HarnessAntigravity,
			}),
			mustStatusTestEnvelope(t, 3, sid, "turn-1", now.Add(2*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-1",
				Role:      protocol.RoleAssistant,
				Content:   "Historical answer 1",
			}),
			mustStatusTestEnvelope(t, 4, sid, "turn-1", now.Add(3*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     "turn-1",
				StopReason: "end_turn",
			}),
			mustStatusTestEnvelope(t, 5, sid, "turn-2", now.Add(4*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  "turn-2",
				Prompt:  "Historical prompt 2",
				Harness: protocol.HarnessAntigravity,
			}),
			mustStatusTestEnvelope(t, 6, sid, "turn-2", now.Add(5*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th-2",
				Delta:     "Completed turn 2 reasoning.",
				Completed: true,
			}),
			mustStatusTestEnvelope(t, 7, sid, "turn-2", now.Add(6*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-2",
				Role:      protocol.RoleAssistant,
				Content:   "Historical answer 2",
			}),
			mustStatusTestEnvelope(t, 8, sid, "turn-2", now.Add(7*time.Second), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
				TurnID:     "turn-2",
				StopReason: "end_turn",
			}),
			mustStatusTestEnvelope(t, 9, sid, "turn-3", now.Add(8*time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  "turn-3",
				Prompt:  "Active turn-3 prompt before crash",
				Harness: protocol.HarnessAntigravity,
			}),
			mustStatusTestEnvelope(t, 10, sid, "turn-3", now.Add(9*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th-3",
				Delta:     "Pre-crash thought... ",
				Completed: false,
			}),
		}

		// Companion session pre-crash history to also exercise touchSession placeholder -> EventSessionUpdated.
		preCrashCompanion := []protocol.EventEnvelope{
			mustStatusTestEnvelope(t, 1, sidUpdated, "", now, protocol.EventSessionCreated, protocol.Session{
				ID:         sidUpdated,
				ProjectID:  "proj-crash",
				WorktreeID: "wt-crash",
				HostID:     hostID,
				Title:      "Companion Session",
				Harness:    protocol.HarnessCodex,
				Status:     protocol.SessionRunning,
				CreatedAt:  now,
				UpdatedAt:  now,
			}),
			mustStatusTestEnvelope(t, 2, sidUpdated, "c-turn-1", now.Add(time.Second), protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  "c-turn-1",
				Prompt:  "Companion pre-crash prompt",
				Harness: protocol.HarnessCodex,
			}),
		}

		// Post-crash delta events (seq 11..16) emitted while mobile app was dead:
		// NO session.created or session.updated for `sid` (only peer.message, thought.delta,
		// tool.started, message.completed, turn.queued), plus a delta + session.updated on `sidUpdated`.
		postCrashHostEvents := []protocol.EventEnvelope{
			mustStatusTestEnvelope(t, 11, sid, "turn-3", now.Add(11*time.Second), protocol.EventPeerMessage, protocol.PeerMessage{
				ID:            "pmsg-11",
				ProjectID:     "proj-crash",
				FromSessionID: "sess-sibling",
				FromTitle:     "Sibling Reviewer",
				FromHarness:   protocol.HarnessCodex,
				ToSessionID:   sid,
				Kind:          protocol.PeerMsgInfo,
				Body:          "Router interface frozen.",
				DeliveredSeq:  11,
				CreatedAt:     now.Add(11 * time.Second),
			}),
			mustStatusTestEnvelope(t, 12, sid, "turn-3", now.Add(12*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "th-3",
				Delta:     "post-crash thought done.",
				Completed: true,
			}),
			mustStatusTestEnvelope(t, 13, sid, "turn-3", now.Add(13*time.Second), protocol.EventToolCallStarted, protocol.ToolCallPayload{
				ToolCallID: "tc-3",
				Name:       "read_file",
				Kind:       "read",
				Input:      json.RawMessage(`{"path":"internal/client/projection.go"}`),
				Status:     "running",
			}),
			mustStatusTestEnvelope(t, 14, sid, "turn-3", now.Add(14*time.Second), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
				MessageID: "msg-3",
				Role:      protocol.RoleAssistant,
				Content:   "Post-crash interim progress message",
			}),
			mustStatusTestEnvelope(t, 15, sid, "turn-3", now.Add(15*time.Second), protocol.EventTurnQueued, protocol.TurnQueuedPayload{
				SessionID: sid,
				QueueID:   "q-post-crash",
				Action:    "queued",
				Position:  1,
				Prompt:    "<skein_subagent_completed child_session_id=\"child-1\" harness=\"agy\" status=\"end_turn\">\n<title>Scout</title>\n<final_reply>Checked projection paths</final_reply>\n</skein_subagent_completed>",
			}),
			mustStatusTestEnvelope(t, 16, sidUpdated, "c-turn-1", now.Add(16*time.Second), protocol.EventThoughtDelta, protocol.ThoughtDeltaPayload{
				ThoughtID: "c-th-1",
				Delta:     "Companion post-crash delta",
				Completed: false,
			}),
		}
		postCrashUpdatedEvent := mustStatusTestEnvelope(t, 17, sidUpdated, "", now.Add(17*time.Second), protocol.EventSessionUpdated, protocol.Session{
			ID:         sidUpdated,
			ProjectID:  "proj-crash",
			WorktreeID: "wt-crash",
			HostID:     hostID,
			Title:      "Companion Session",
			Harness:    protocol.HarnessCodex,
			Status:     protocol.SessionRunning,
			LastSeq:    17,
			CreatedAt:  now,
			UpdatedAt:  now.Add(17 * time.Second),
		})
		postCrashHostEvents = append(postCrashHostEvents, postCrashUpdatedEvent)
		finalHostSeq := uint64(17)

		allSidEvents := make([]protocol.EventEnvelope, 0, len(preCrashEvents)+5)
		allSidEvents = append(allSidEvents, preCrashEvents...)
		for _, ev := range postCrashHostEvents {
			if ev.SessionID == sid {
				allSidEvents = append(allSidEvents, ev)
			}
		}
		allCompanionEvents := make([]protocol.EventEnvelope, 0, len(preCrashCompanion)+2)
		allCompanionEvents = append(allCompanionEvents, preCrashCompanion...)
		for _, ev := range postCrashHostEvents {
			if ev.SessionID == sidUpdated {
				allCompanionEvents = append(allCompanionEvents, ev)
			}
		}

		mock.mu.Lock()
		mock.nextSeq = finalHostSeq
		mock.sessions[sid] = protocol.Session{
			ID:         sid,
			ProjectID:  "proj-crash",
			WorktreeID: "wt-crash",
			HostID:     hostID,
			Title:      "Mid-Turn Crash Session",
			Harness:    protocol.HarnessAntigravity,
			Status:     protocol.SessionRunning,
			LastSeq:    latestSeq - 1, // seq 15
			CreatedAt:  now,
			UpdatedAt:  now.Add(15 * time.Second),
		}
		mock.sessions[sidUpdated] = protocol.Session{
			ID:         sidUpdated,
			ProjectID:  "proj-crash",
			WorktreeID: "wt-crash",
			HostID:     hostID,
			Title:      "Companion Session",
			Harness:    protocol.HarnessCodex,
			Status:     protocol.SessionRunning,
			LastSeq:    finalHostSeq,
			CreatedAt:  now,
			UpdatedAt:  now.Add(17 * time.Second),
		}
		mock.mu.Unlock()

		mock.onDaemonPing = func(_ context.Context) (any, *protocol.RPCError, bool) {
			return map[string]any{"current_seq": finalHostSeq}, nil, false
		}
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			switch p.SessionID {
			case "":
				var out []protocol.EventEnvelope
				for _, ev := range postCrashHostEvents {
					if ev.Seq > p.AfterSeq {
						out = append(out, ev)
					}
				}
				return protocol.ReplayEventsResult{
					CurrentSeq: finalHostSeq,
					Events:     out,
					HasMore:    false,
				}, nil, false
			case sid:
				var out []protocol.EventEnvelope
				for _, ev := range allSidEvents {
					if ev.Seq > p.AfterSeq {
						out = append(out, ev)
					}
				}
				return protocol.ReplayEventsResult{
					CurrentSeq: finalHostSeq,
					Events:     out,
					HasMore:    false,
				}, nil, false
			case sidUpdated:
				var out []protocol.EventEnvelope
				for _, ev := range allCompanionEvents {
					if ev.Seq > p.AfterSeq {
						out = append(out, ev)
					}
				}
				return protocol.ReplayEventsResult{
					CurrentSeq: finalHostSeq,
					Events:     out,
					HasMore:    false,
				}, nil, false
			default:
				return protocol.ReplayEventsResult{CurrentSeq: finalHostSeq}, nil, false
			}
		}

		pool := client.NewPool(client.PoolOptions{
			DisableAutoReconnect: true,
			LocalDialer:          &inMemMockDialer{mock: mock, ctx: ctx},
		})
		defer func() { _ = pool.Close() }()

		if err := pool.RegisterHost(client.HostRegistration{
			Host: protocol.HostInfo{
				ID:      hostID,
				Name:    "crash-box",
				Mode:    protocol.TransportLocal,
				Address: "mock://crash-box",
			},
			Token:      token,
			InitialSeq: initialSeq,
		}); err != nil {
			t.Fatalf("RegisterHost: %v", err)
		}

		// Step 1: ConnectHost replays post-crash seq 11..17 BEFORE ListSessions runs.
		if err := pool.ConnectHost(ctx, hostID); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}
		// Even before ListSessions runs, synthetic placeholder + EventSessionUpdated MUST flag missing history!
		preListSnap := pool.Snapshot()
		if preListSnap.Timelines[sid] == nil || !preListSnap.Timelines[sid].TimelineIncomplete {
			t.Fatalf("expected %s TimelineIncomplete=true right after post-crash ConnectHost replay, got %+v", sid, preListSnap.Timelines[sid])
		}
		if preListSnap.Timelines[sidUpdated] == nil || !preListSnap.Timelines[sidUpdated].TimelineIncomplete {
			t.Fatalf("expected %s TimelineIncomplete=true after placeholder -> EventSessionUpdated, got %+v", sidUpdated, preListSnap.Timelines[sidUpdated])
		}

		// Step 2: ListSessions runs (simulating Phase 1 of HydrateHostWorkspace before Phase 3).
		if _, err := pool.ListSessions(ctx, hostID, "", false); err != nil {
			t.Fatalf("ListSessions: %v", err)
		}

		snapBefore := pool.Snapshot()
		tlBefore := snapBefore.Timelines[sid]
		if tlBefore == nil {
			t.Fatalf("expected projected timeline for %s", sid)
		}
		if !tlBefore.TimelineIncomplete {
			t.Fatalf("expected TimelineIncomplete=true before HydrateSessionTimeline when InitialSeq=%d skipped seq 1..10", initialSeq)
		}
		if !pool.HasIncompleteSessionTimelines(hostID) {
			t.Fatal("expected pool.HasIncompleteSessionTimelines=true before backfill")
		}
		if !pool.NeedsSessionTimelineBackfill(sid) {
			t.Fatalf("expected pool.NeedsSessionTimelineBackfill(%s)=true before backfill", sid)
		}
		if !pool.NeedsSessionTimelineBackfill(sidUpdated) {
			t.Fatalf("expected pool.NeedsSessionTimelineBackfill(%s)=true before backfill", sidUpdated)
		}
		if !client.IsSessionEffectivelyRunning(snapBefore.Sessions[sid], tlBefore) {
			t.Fatalf("expected running session %s to report IsSessionEffectivelyRunning=true while incomplete", sid)
		}

		// Step 3: Backfill via explicit HydrateSessionTimeline OR automatic ResumeConnections healing.
		if healViaResume {
			pool.ResumeConnections(ctx)
			waitForCondition(t, 5*time.Second, func() bool {
				return !pool.HasIncompleteSessionTimelines(hostID)
			})
		} else {
			if err := pool.HydrateSessionTimeline(ctx, hostID, sid); err != nil {
				t.Fatalf("HydrateSessionTimeline(%s): %v", sid, err)
			}
			if err := pool.HydrateSessionTimeline(ctx, hostID, sidUpdated); err != nil {
				t.Fatalf("HydrateSessionTimeline(%s): %v", sidUpdated, err)
			}
		}

		snapAfter := pool.Snapshot()
		tlAfter := snapAfter.Timelines[sid]
		if tlAfter == nil {
			t.Fatalf("expected timeline after backfill for %s", sid)
		}
		if tlAfter.TimelineIncomplete {
			t.Fatal("expected TimelineIncomplete=false after historical backfill")
		}
		if pool.HasIncompleteSessionTimelines(hostID) {
			t.Fatal("expected HasIncompleteSessionTimelines=false after historical backfill")
		}
		if pool.NeedsSessionTimelineBackfill(sid) {
			t.Fatal("expected NeedsSessionTimelineBackfill=false after historical backfill")
		}

		// Verify all historical messages (seq 2, 3, 5, 7, 9) precede post-crash message (seq 14) in strict order.
		wantContents := []string{
			"Historical prompt 1",
			"Historical answer 1",
			"Historical prompt 2",
			"Historical answer 2",
			"Active turn-3 prompt before crash",
			"Post-crash interim progress message",
		}
		wantSeqs := []uint64{2, 3, 5, 7, 9, 14}
		if len(tlAfter.Messages) != len(wantContents) {
			t.Fatalf("messages count = %d, want %d: %+v", len(tlAfter.Messages), len(wantContents), tlAfter.Messages)
		}
		for i := range wantContents {
			if tlAfter.Messages[i].Seq != wantSeqs[i] || tlAfter.Messages[i].Content != wantContents[i] {
				t.Fatalf("message[%d] = (seq=%d, content=%q), want (seq=%d, content=%q)",
					i, tlAfter.Messages[i].Seq, tlAfter.Messages[i].Content, wantSeqs[i], wantContents[i])
			}
		}
		if len(tlAfter.Thoughts) != 2 ||
			tlAfter.Thoughts[0].Content != "Completed turn 2 reasoning." ||
			tlAfter.Thoughts[1].Content != "Pre-crash thought... post-crash thought done." ||
			!tlAfter.Thoughts[1].Completed {
			t.Fatalf("unexpected merged thoughts after backfill: %+v", tlAfter.Thoughts)
		}
		if len(tlAfter.QueuedTurns) != 1 || tlAfter.QueuedTurns[0].QueueID != "q-post-crash" {
			t.Fatalf("expected post-crash queued turn preserved, got %+v", tlAfter.QueuedTurns)
		}
	}

	t.Run("explicit_hydrate_session_timeline", func(t *testing.T) {
		runScenario(t, false)
	})
	t.Run("resume_connections_auto_heals_incomplete_timelines", func(t *testing.T) {
		runScenario(t, true)
	})
}
