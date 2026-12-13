package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type syncPerfStream struct {
	in   <-chan []byte
	out  chan<- []byte
	done chan struct{}
	peer chan struct{}
	once sync.Once
}

func newSyncPerfStreamPair() (*syncPerfStream, *syncPerfStream) {
	c2s := make(chan []byte, 4096)
	s2c := make(chan []byte, 4096)
	cDone := make(chan struct{})
	sDone := make(chan struct{})
	return &syncPerfStream{in: s2c, out: c2s, done: cDone, peer: sDone},
		&syncPerfStream{in: c2s, out: s2c, done: sDone, peer: cDone}
}

func (s *syncPerfStream) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *syncPerfStream) Close() error {
	s.once.Do(func() { close(s.done) })
	return nil
}

func (s *syncPerfStream) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case b := <-s.in:
		return b, nil
	case <-s.done:
		return nil, io.EOF
	case <-s.peer:
		select {
		case b := <-s.in:
			return b, nil
		default:
			return nil, io.EOF
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *syncPerfStream) WriteFrame(ctx context.Context, frame []byte) error {
	cp := append([]byte(nil), frame...)
	select {
	case <-s.done:
		return io.ErrClosedPipe
	case <-s.peer:
		return io.ErrClosedPipe
	case <-ctx.Done():
		return ctx.Err()
	case s.out <- cp:
		return nil
	}
}

type syncPerfMockServer struct {
	mu           sync.Mutex
	hostID       string
	hostName     string
	projects     []protocol.Project
	worktrees    map[string][]protocol.WorktreeInfo
	sessions     []protocol.Session
	replayEvents []protocol.EventEnvelope

	seq       atomic.Uint64
	activeSrv *syncPerfStream
}

func newSyncPerfMockServer(sessionCount, turnsPerSession int) *syncPerfMockServer {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	srv := &syncPerfMockServer{
		hostID:    "host-sync-perf",
		hostName:  "perfbox",
		worktrees: make(map[string][]protocol.WorktreeInfo),
	}
	srv.projects = []protocol.Project{
		{
			ID:            "proj-perf",
			HostID:        srv.hostID,
			Name:          "skein-perf",
			RootPath:      "/ws/skein-perf",
			DefaultBranch: "main",
		},
	}
	srv.worktrees["proj-perf"] = []protocol.WorktreeInfo{
		{
			ID:        "wt-perf-main",
			ProjectID: "proj-perf",
			Name:      "main",
			Path:      "/ws/skein-perf",
			Branch:    "main",
			IsMain:    true,
		},
	}

	var seq uint64
	addEvent := func(sid, turnID string, ts time.Time, typ protocol.EventType, payload any) {
		seq++
		ev, err := protocol.NewEventEnvelope(seq, seq, sid, turnID, ts, typ, payload)
		if err == nil {
			srv.replayEvents = append(srv.replayEvents, *ev)
		}
	}

	for sIdx := 0; sIdx < sessionCount; sIdx++ {
		sid := fmt.Sprintf("sess-%02d", sIdx)
		createdAt := now.Add(-time.Duration(sIdx) * time.Minute)
		updatedAt := createdAt.Add(time.Duration(turnsPerSession) * time.Second)
		srv.sessions = append(srv.sessions, protocol.Session{
			ID:         sid,
			ProjectID:  "proj-perf",
			HostID:     srv.hostID,
			WorktreeID: "wt-perf-main",
			Title:      fmt.Sprintf("Perf Session %02d", sIdx),
			Harness:    protocol.HarnessCodex,
			Model:      "gpt-5",
			Status:     protocol.SessionRunning,
			Capabilities: protocol.Capabilities{
				CanSteer:            true,
				SupportsModelSwitch: true,
				SupportsCancel:      true,
			},
			CreatedAt: createdAt,
			UpdatedAt: updatedAt,
		})
		for tIdx := 0; tIdx < turnsPerSession; tIdx++ {
			turnID := fmt.Sprintf("%s-turn-%03d", sid, tIdx)
			turnTS := createdAt.Add(time.Duration(tIdx) * time.Second)
			addEvent(sid, turnID, turnTS, protocol.EventTurnStarted, protocol.TurnStartedPayload{
				TurnID:  turnID,
				Prompt:  fmt.Sprintf("Inspect performance bottleneck #%d in session %s", tIdx, sid),
				Harness: protocol.HarnessCodex,
			})
			msgID := fmt.Sprintf("msg-%s-%03d", sid, tIdx)
			if tIdx < turnsPerSession-1 {
				addEvent(sid, turnID, turnTS.Add(200*time.Millisecond), protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
					MessageID: msgID,
					Role:      protocol.RoleAssistant,
					Content:   fmt.Sprintf("Analyzed step %d for %s. Found candidate optimization in `pool_bridge.go`.", tIdx, sid),
				})
				addEvent(sid, turnID, turnTS.Add(400*time.Millisecond), protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
					TurnID:     turnID,
					StopReason: "end_turn",
					DurationMs: 400,
					Usage: &protocol.TokenUsage{
						InputTokens:   1200,
						OutputTokens:  300,
						ContextTokens: 1500,
					},
				})
			} else {
				// Leave the final turn actively streaming so streaming deltas append cleanly.
				addEvent(sid, turnID, turnTS.Add(200*time.Millisecond), protocol.EventMessageDelta, protocol.MessageDeltaPayload{
					MessageID: msgID,
					Role:      protocol.RoleAssistant,
					Delta:     fmt.Sprintf("Streaming initial reply for %s turn %d", sid, tIdx),
				})
			}
		}
	}
	srv.seq.Store(seq)
	return srv
}

func (s *syncPerfMockServer) Mode() protocol.TransportMode { return protocol.TransportLocal }

func (s *syncPerfMockServer) Dial(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
	cli, srv := newSyncPerfStreamPair()
	go s.serve(srv)
	return cli, nil
}

func (s *syncPerfMockServer) pushEvent(sessionID, turnID string, typ protocol.EventType, payload any) uint64 {
	s.mu.Lock()
	st := s.activeSrv
	s.mu.Unlock()
	if st == nil {
		return 0
	}
	nextSeq := s.seq.Add(1)
	ev, err := protocol.NewEventEnvelope(nextSeq, nextSeq, sessionID, turnID, time.Now().UTC(), typ, payload)
	if err != nil {
		return 0
	}
	notif, err := protocol.NewNotification(protocol.NotifyEvent, *ev)
	if err != nil {
		return 0
	}
	raw, err := json.Marshal(notif)
	if err != nil {
		return 0
	}
	_ = st.WriteFrame(context.Background(), raw)
	return nextSeq
}

func (s *syncPerfMockServer) serve(st *syncPerfStream) {
	defer st.Close()
	for {
		raw, err := st.ReadFrame(context.Background())
		if err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			continue
		}
		sendOK := func(res any) {
			resp, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  res,
			})
			_ = st.WriteFrame(context.Background(), resp)
		}

		switch req.Method {
		case protocol.MethodAuthHandshake:
			sendOK(protocol.AuthHandshakeResponse{
				SchemaVersion: protocol.SchemaVersion,
				DaemonVersion: "0.1.0-perf",
				HostID:        s.hostID,
				HostName:      s.hostName,
				CurrentSeq:    s.seq.Load(),
				ZeroTelemetry: true,
			})
		case protocol.MethodEventsReplay:
			var p protocol.ReplayEventsParams
			_ = json.Unmarshal(req.Params, &p)
			limit := p.Limit
			if limit <= 0 {
				limit = 500
			}
			var page []protocol.EventEnvelope
			hasMore := false
			for _, ev := range s.replayEvents {
				if ev.Seq <= p.AfterSeq {
					continue
				}
				if len(page) >= limit {
					hasMore = true
					break
				}
				page = append(page, ev)
			}
			sendOK(protocol.ReplayEventsResult{
				Events:     page,
				CurrentSeq: s.seq.Load(),
				HasMore:    hasMore,
			})
		case protocol.MethodEventsSubscribe:
			s.mu.Lock()
			s.activeSrv = st
			s.mu.Unlock()
			sendOK(map[string]any{"subscribed": true})
		case protocol.MethodProjectList:
			sendOK(s.projects)
		case protocol.MethodWorktreeList:
			var p struct {
				ProjectID string `json:"project_id"`
			}
			_ = json.Unmarshal(req.Params, &p)
			sendOK(s.worktrees[p.ProjectID])
		case protocol.MethodSessionList:
			sendOK(s.sessions)
		case protocol.MethodApprovalList:
			sendOK([]protocol.ApprovalRequest{})
		default:
			sendOK(map[string]any{"ok": true})
		}
	}
}

func connectSyncPerfPool(tb testing.TB, srv *syncPerfMockServer) *client.Pool {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool := client.NewPool(client.PoolOptions{
		LocalDialer:          srv,
		DisableAutoReconnect: true,
	})
	tb.Cleanup(func() { _ = pool.Close() })

	if err := pool.AddHost(protocol.HostInfo{
		ID:            srv.hostID,
		Name:          srv.hostName,
		Mode:          protocol.TransportLocal,
		Address:       "mock://" + srv.hostName,
		ZeroTelemetry: true,
	}, "tok-perf"); err != nil {
		tb.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, srv.hostID); err != nil {
		tb.Fatalf("ConnectHost: %v", err)
	}
	projects, err := pool.ListProjects(ctx, srv.hostID)
	if err != nil {
		tb.Fatalf("ListProjects: %v", err)
	}
	for _, proj := range projects {
		_, _ = pool.ListWorktrees(ctx, srv.hostID, proj.ID)
		_, _ = pool.ListSessions(ctx, srv.hostID, proj.ID, false)
	}
	return pool
}

func waitForPoolSeq(tb testing.TB, pool *client.Pool, hostID string, wantSeq uint64, notifyCh <-chan struct{}) {
	tb.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		if hs, ok := pool.HostState(hostID); ok && hs.SyncLocalSeq >= wantSeq {
			return
		}
		select {
		case <-notifyCh:
		case <-deadline.C:
			hs, _ := pool.HostState(hostID)
			tb.Fatalf("timed out waiting for pool seq >= %d (got %d)", wantSeq, hs.SyncLocalSeq)
		}
	}
}

func TestIncrementalSyncFromPoolReusesUnchangedThreadsAndMessages(t *testing.T) {
	const (
		numSessions = 15
		numTurns    = 5
	)
	srv := newSyncPerfMockServer(numSessions, numTurns)
	pool := connectSyncPerfPool(t, srv)

	notifyCh := make(chan struct{}, 64)
	unsub := pool.Subscribe(func() {
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	})
	defer unsub()

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	if len(app.flatThreads) != numSessions {
		t.Fatalf("expected %d synced threads, got %d", numSessions, len(app.flatThreads))
	}

	target0 := app.threadByID("sess-00")
	if target0 == nil {
		t.Fatalf("missing sess-00 after initial sync")
	}
	app.selectActiveThread(target0)

	// Record pre-delta *threadItem pointers, Messages slice backing pointers, and first message pointers.
	threadPtrs := make(map[string]*threadItem, numSessions)
	msgSliceBackings := make(map[string]**timelineMessage, numSessions)
	firstMsgPtrs := make(map[string]*timelineMessage, numSessions)
	msgCounts := make(map[string]int, numSessions)
	for _, th := range app.flatThreads {
		if len(th.Messages) == 0 {
			t.Fatalf("thread %s unexpectedly has 0 messages", th.ID)
		}
		threadPtrs[th.ID] = th
		msgSliceBackings[th.ID] = &th.Messages[0]
		firstMsgPtrs[th.ID] = th.Messages[0]
		msgCounts[th.ID] = len(th.Messages)
	}

	assertUnchanged := func(t *testing.T, changedID string) {
		t.Helper()
		for i := 0; i < numSessions; i++ {
			sid := fmt.Sprintf("sess-%02d", i)
			if sid == changedID {
				continue
			}
			cur := app.threadByID(sid)
			if cur == nil {
				t.Fatalf("missing unchanged thread %s", sid)
			}
			if cur != threadPtrs[sid] {
				t.Fatalf("unchanged thread %s replaced *threadItem pointer (%p -> %p)", sid, threadPtrs[sid], cur)
			}
			if len(cur.Messages) != msgCounts[sid] {
				t.Fatalf("unchanged thread %s message count changed (%d -> %d)", sid, msgCounts[sid], len(cur.Messages))
			}
			if &cur.Messages[0] != msgSliceBackings[sid] {
				t.Fatalf("unchanged thread %s rebuilt Messages slice backing (%p -> %p)", sid, msgSliceBackings[sid], &cur.Messages[0])
			}
			if cur.Messages[0] != firstMsgPtrs[sid] {
				t.Fatalf("unchanged thread %s replaced Messages[0] pointer", sid)
			}
		}
	}

	// 1. Streaming delta appending to active session's existing assistant message:
	//    reuses all 14 other sessions intact, bumps timelineRev, does NOT bump timelineListRev/diffRev/planRev.
	beforeTimelineRev := app.timelineRev.Peek()
	beforeListRev := app.timelineListRev.Peek()
	beforeDiffRev := app.diffRev.Peek()
	beforePlanRev := app.planRev.Peek()

	lastTurnID := fmt.Sprintf("sess-00-turn-%03d", numTurns-1)
	lastMsgID := fmt.Sprintf("msg-sess-00-%03d", numTurns-1)
	seq1 := srv.pushEvent("sess-00", lastTurnID, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: lastMsgID,
		Role:      protocol.RoleAssistant,
		Delta:     " +streamed-chunk",
	})
	waitForPoolSeq(t, pool, srv.hostID, seq1, notifyCh)
	app.syncFromPool()

	assertUnchanged(t, "sess-00")
	cur0 := app.threadByID("sess-00")
	if cur0 != threadPtrs["sess-00"] {
		t.Fatalf("expected active thread *threadItem to update in place")
	}
	if !strings.Contains(cur0.Messages[len(cur0.Messages)-1].Content, "+streamed-chunk") {
		t.Fatalf("expected sess-00 last message to include streamed delta, got %q", cur0.Messages[len(cur0.Messages)-1].Content)
	}
	if app.timelineRev.Peek() <= beforeTimelineRev {
		t.Fatalf("expected active streaming delta to bump timelineRev (%d -> %d)", beforeTimelineRev, app.timelineRev.Peek())
	}
	if app.timelineListRev.Peek() != beforeListRev {
		t.Fatalf("streaming delta on existing message should NOT bump timelineListRev (%d -> %d)", beforeListRev, app.timelineListRev.Peek())
	}
	if app.diffRev.Peek() != beforeDiffRev {
		t.Fatalf("streaming delta should NOT bump diffRev (%d -> %d)", beforeDiffRev, app.diffRev.Peek())
	}
	if app.planRev.Peek() != beforePlanRev {
		t.Fatalf("streaming delta should NOT bump planRev (%d -> %d)", beforePlanRev, app.planRev.Peek())
	}

	// 2. Background session delta while sess-00 is active:
	//    updates sess-07, reuses sess-00 and all 13 other threads intact, and does NOT bump active timeline signals.
	beforeBgTimelineRev := app.timelineRev.Peek()
	beforeBgListRev := app.timelineListRev.Peek()
	msgSliceBackings["sess-00"] = &cur0.Messages[0]
	firstMsgPtrs["sess-00"] = cur0.Messages[0]
	msgCounts["sess-00"] = len(cur0.Messages)

	bgTurnID := fmt.Sprintf("sess-07-turn-%03d", numTurns-1)
	bgMsgID := fmt.Sprintf("msg-sess-07-%03d", numTurns-1)
	seq2 := srv.pushEvent("sess-07", bgTurnID, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: bgMsgID,
		Role:      protocol.RoleAssistant,
		Delta:     " +bg-chunk",
	})
	waitForPoolSeq(t, pool, srv.hostID, seq2, notifyCh)
	app.syncFromPool()

	assertUnchanged(t, "sess-07")
	cur7 := app.threadByID("sess-07")
	if !strings.Contains(cur7.Messages[len(cur7.Messages)-1].Content, "+bg-chunk") {
		t.Fatalf("expected sess-07 last message to include bg delta, got %q", cur7.Messages[len(cur7.Messages)-1].Content)
	}
	if app.timelineRev.Peek() != beforeBgTimelineRev {
		t.Fatalf("background session delta should NOT bump active timelineRev (%d -> %d)", beforeBgTimelineRev, app.timelineRev.Peek())
	}
	if app.timelineListRev.Peek() != beforeBgListRev {
		t.Fatalf("background session delta should NOT bump active timelineListRev (%d -> %d)", beforeBgListRev, app.timelineListRev.Peek())
	}

	// 3. Adding a new message to the active session bumps BOTH timelineRev and timelineListRev.
	beforeNewMsgTimelineRev := app.timelineRev.Peek()
	beforeNewMsgListRev := app.timelineListRev.Peek()
	msgSliceBackings["sess-07"] = &cur7.Messages[0]
	firstMsgPtrs["sess-07"] = cur7.Messages[0]
	msgCounts["sess-07"] = len(cur7.Messages)

	seq3 := srv.pushEvent("sess-00", "sess-00-turn-new", protocol.EventTurnStarted, protocol.TurnStartedPayload{
		TurnID:  "sess-00-turn-new",
		Prompt:  "Follow-up question",
		Harness: protocol.HarnessCodex,
	})
	waitForPoolSeq(t, pool, srv.hostID, seq3, notifyCh)
	app.syncFromPool()

	assertUnchanged(t, "sess-00")
	if app.timelineRev.Peek() <= beforeNewMsgTimelineRev {
		t.Fatalf("expected new active message to bump timelineRev")
	}
	if app.timelineListRev.Peek() <= beforeNewMsgListRev {
		t.Fatalf("expected new active message to bump timelineListRev")
	}
}

func TestDrainPendingAsyncStateCoreEmptyQueuesSkipsNotifications(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	beforeTimeline := app.timelineRev.Peek()
	beforeTimelineList := app.timelineListRev.Peek()
	beforeSidebar := app.sidebarRev.Peek()
	beforeShell := app.shellRev.Peek()
	beforeOverlay := app.overlayRev.Peek()
	beforeSettings := app.settingsRev.Peek()

	if got := app.drainPendingAsyncStateCore(); got {
		t.Fatalf("expected drainPendingAsyncStateCore() = false on empty queues")
	}
	if app.timelineRev.Peek() != beforeTimeline ||
		app.timelineListRev.Peek() != beforeTimelineList ||
		app.sidebarRev.Peek() != beforeSidebar ||
		app.shellRev.Peek() != beforeShell ||
		app.overlayRev.Peek() != beforeOverlay ||
		app.settingsRev.Peek() != beforeSettings {
		t.Fatalf("empty drainPendingAsyncStateCore() spuriously bumped domain revisions")
	}

	// When a pending item is actually queued, drainPendingAsyncStateCore notifies normally.
	app.enqueueToast("async ready", false)
	_ = app.drainPendingAsyncStateCore()
	if app.overlayRev.Peek() <= beforeOverlay || app.shellRev.Peek() <= beforeShell {
		t.Fatalf("expected non-empty async drain to notify workspace & overlay")
	}
}

func TestInvalidateUICoalescesRapidBackgroundCalls(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	// Pre-mount safety: calling invalidateUI before View() binds uiCtx must never stick uiSyncScheduled=true.
	app.invalidateUI()
	if app.uiSyncScheduled.Load() {
		t.Fatalf("expected uiSyncScheduled=false when no window or uiCtx is bound")
	}

	tt := ui.NewTester(app.View, 1280, 800)
	tt.Frame()
	if app.uiSyncScheduled.Load() {
		t.Fatalf("expected uiSyncScheduled=false after initial frame drain")
	}

	// Enqueue one pending toast and fire 100 concurrent invalidateUI() calls before the next frame.
	app.enqueueToast("coalesced", false)
	var wg sync.WaitGroup
	for g := 0; g < 10; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				app.invalidateUI()
			}
		}()
	}
	wg.Wait()

	if !app.uiSyncScheduled.Load() {
		t.Fatalf("expected uiSyncScheduled=true while coalesced callback is queued")
	}

	beforeOverlay := app.overlayRev.Peek()
	tt.Frame()

	if app.uiSyncScheduled.Load() {
		t.Fatalf("expected uiSyncScheduled=false after single drained frame")
	}
	// Exactly one drain ran (drainPendingAsyncStateCore -> showToast bumps overlayRev once + notifyOverlay once).
	if app.overlayRev.Peek() <= beforeOverlay {
		t.Fatalf("expected coalesced drain to process pending toast")
	}

	// Verify subsequent invalidateUI() re-arms cleanly.
	app.invalidateUI()
	if !app.uiSyncScheduled.Load() {
		t.Fatalf("expected invalidateUI() to re-arm uiSyncScheduled after drain")
	}
	tt.Frame()
	if app.uiSyncScheduled.Load() {
		t.Fatalf("expected re-armed invalidateUI() to drain cleanly")
	}
}

func TestSelectActiveThreadClearsStaleSearchAndSyncsFocusedMsgIdxSig(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	if len(app.flatThreads) < 2 {
		t.Fatalf("expected at least 2 smoke threads, got %d", len(app.flatThreads))
	}
	first := app.flatThreads[0]
	second := app.flatThreads[1]
	app.selectActiveThread(first)

	// setFocusedMsgIdx updates both focusedMsgIdx and focusedMsgIdxSig without bumping timelineRev.
	beforeTimelineRev := app.timelineRev.Peek()
	app.setFocusedMsgIdx(0)
	if app.focusedMsgIdx != 0 || ensureInt(&app.focusedMsgIdxSig).Peek() != 0 {
		t.Fatalf("setFocusedMsgIdx(0) mismatch: field=%d sig=%d", app.focusedMsgIdx, ensureInt(&app.focusedMsgIdxSig).Peek())
	}
	if app.timelineRev.Peek() != beforeTimelineRev {
		t.Fatalf("setFocusedMsgIdx must NOT bump timelineRev (%d -> %d)", beforeTimelineRev, app.timelineRev.Peek())
	}

	// Seed a confirmed timeline search on the first thread.
	app.timelineSearchOpen = true
	app.timelineSearchConfirmed = "old-search-term"
	app.timelineSearchMatchIdx = 2
	ensureString(&app.timelineSearchQuery).Set("old-search-term")

	beforeListRev := app.timelineListRev.Peek()
	app.selectActiveThread(second)

	if app.timelineSearchConfirmed != "" {
		t.Fatalf("expected timelineSearchConfirmed cleared on thread switch, got %q", app.timelineSearchConfirmed)
	}
	if app.timelineSearchOpen {
		t.Fatalf("expected timelineSearchOpen=false on thread switch")
	}
	if ensureString(&app.timelineSearchQuery).Peek() != "" {
		t.Fatalf("expected timelineSearchQuery cleared on thread switch, got %q", ensureString(&app.timelineSearchQuery).Peek())
	}
	wantIdx := len(second.Messages) - 1
	if len(second.Messages) == 0 {
		wantIdx = -1
	}
	if app.focusedMsgIdx != wantIdx || ensureInt(&app.focusedMsgIdxSig).Peek() != wantIdx {
		t.Fatalf("expected focusedMsgIdx and focusedMsgIdxSig = %d after switch, got field=%d sig=%d",
			wantIdx, app.focusedMsgIdx, ensureInt(&app.focusedMsgIdxSig).Peek())
	}
	if app.timelineListRev.Peek() <= beforeListRev {
		t.Fatalf("expected selectActiveThread to bump timelineListRev (%d -> %d)", beforeListRev, app.timelineListRev.Peek())
	}
}

func TestBuildTimelineReusesPrecomputedActivityAndIndexedPeerReplies(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	sess := protocol.Session{
		ID:      "sess-act",
		Harness: protocol.HarnessCodex,
		Status:  protocol.SessionIdle,
	}
	pendingKey := pendingTurnMsgKey(sess.ID, "turn-1")
	app.activityItemExpanded[pendingKey+"|tc-1"] = true

	toolCalls := []client.ToolCallState{
		{
			ToolCallID: "tc-1",
			Seq:        2,
			TurnID:     "turn-1",
			Name:       "run_command",
			Kind:       "command",
			Input:      json.RawMessage(`{"command":"go test ./..."}`),
			Status:     "done",
			Timestamp:  now,
		},
		{
			ToolCallID: "tc-2",
			Seq:        3,
			TurnID:     "turn-1",
			Name:       "edit_file",
			Kind:       "edit",
			Locations:  []protocol.FileLocation{{Path: "apps/desktop/internal/gui/pool_bridge.go"}},
			Additions:  12,
			Deletions:  4,
			Status:     "done",
			Timestamp:  now.Add(time.Second),
		},
	}
	summary := client.SummarizeActivity(toolCalls, nil)
	tl := &client.SessionTimeline{
		SessionID: sess.ID,
		Messages: []client.TimelineMessage{
			{ID: "u-1", Seq: 1, TurnID: "turn-1", Role: protocol.RoleUser, Content: "Optimize sync", Timestamp: now},
			{ID: "a-1", Seq: 4, TurnID: "turn-1", Role: protocol.RoleAssistant, Content: "Done", Timestamp: now.Add(2 * time.Second)},
		},
		ToolCalls:       toolCalls,
		ActivitySummary: &summary,
		PeerMessages: []protocol.PeerMessage{
			{
				ID:            "pm-parent",
				FromSessionID: "sess-peer-a",
				FromTitle:     "Peer Alpha",
				FromHarness:   protocol.HarnessCodex,
				FromBranch:    "feat/perf",
				ToSessionID:   sess.ID,
				Kind:          protocol.PeerMsgInfo,
				Body:          "Parent peer update",
				DeliveredSeq:  5,
				CreatedAt:     now.Add(3 * time.Second),
			},
			{
				ID:            "pm-child",
				FromSessionID: sess.ID,
				ToSessionID:   "sess-peer-a",
				ReplyToID:     "pm-parent",
				Kind:          protocol.PeerMsgInfo,
				Body:          "Child reply",
				DeliveredSeq:  6,
				CreatedAt:     now.Add(4 * time.Second),
			},
		},
	}

	msgs := app.buildTimelineFromSnapshotWithState(sess, tl, protocol.DiffUpdatedPayload{}, client.StateSnapshot{})
	var asst *timelineMessage
	var replyCard *timelinePeerCard
	for _, m := range msgs {
		if m.Role == protocol.RoleAssistant && m.MsgKey == "a-1" {
			asst = m
		}
		if m.PeerCard != nil && m.PeerCard.MessageID == "pm-child" {
			replyCard = m.PeerCard
		}
	}
	if asst == nil {
		t.Fatalf("missing assistant message a-1")
	}
	if asst.Activity.CommandCount != 1 || asst.Activity.EditedFileCount != 1 || asst.WorkLogAdd != 12 || asst.WorkLogDel != 4 {
		t.Fatalf("unexpected precomputed activity summary: %+v (add=%d del=%d)", asst.Activity, asst.WorkLogAdd, asst.WorkLogDel)
	}
	if asst.WorkLogFiles != "pool_bridge.go" {
		t.Fatalf("WorkLogFiles = %q, want %q", asst.WorkLogFiles, "pool_bridge.go")
	}
	if !app.activityItemExpanded["a-1|tc-1"] {
		t.Fatalf("expected pending activityItemExpanded key migrated to a-1|tc-1")
	}
	if replyCard == nil || replyCard.ReplyToPreview != "Parent peer update" || replyCard.ReplyToSender == "" {
		t.Fatalf("expected indexed peer reply context populated, got %+v", replyCard)
	}
}

func TestAsyncDiffPatchParseAppliesAndCancelsStaleSeq(t *testing.T) {
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	const rawPatch = "diff --git a/pkg/foo.go b/pkg/foo.go\n" +
		"--- a/pkg/foo.go\n" +
		"+++ b/pkg/foo.go\n" +
		"@@ -1,2 +1,3 @@\n" +
		" package pkg\n" +
		"+const AsyncParsed = true\n" +
		" func Foo() {}\n"

	app.usingLivePool = true
	app.lastSyncedThreadID = "sess-async-diff"
	app.lastSyncedPatch = rawPatch

	app.startAsyncDiffPatchParse("sess-async-diff", rawPatch)
	app.bgWG.Wait()
	app.drainPendingDiffParse()

	if !app.diffPatchParsed || len(app.parsedPatches) != 1 {
		t.Fatalf("expected async diff parse applied (parsed=%v count=%d)", app.diffPatchParsed, len(app.parsedPatches))
	}

	// Simulate switching threads mid-parse: invalidating seq must discard stale outcome.
	app.parsedPatches = nil
	app.startAsyncDiffPatchParse("sess-async-diff", rawPatch)
	app.invalidatePendingDiffParse()
	app.bgWG.Wait()
	app.drainPendingDiffParse()

	if len(app.parsedPatches) != 0 {
		t.Fatalf("expected invalidated async diff parse outcome discarded, got %d patches", len(app.parsedPatches))
	}
}

func BenchmarkDesktopSyncFromPoolIncremental(b *testing.B) {
	const (
		numSessions = 15
		numTurns    = 50
	)
	srv := newSyncPerfMockServer(numSessions, numTurns)
	pool := connectSyncPerfPool(b, srv)

	notifyCh := make(chan struct{}, 64)
	unsub := pool.Subscribe(func() {
		select {
		case notifyCh <- struct{}{}:
		default:
		}
	})
	defer unsub()

	app := New(Options{
		Headless:      true,
		InitialLocale: "en-US",
		Pool:          pool,
	})
	defer app.Close()

	if len(app.flatThreads) != numSessions {
		b.Fatalf("expected %d synced threads, got %d", numSessions, len(app.flatThreads))
	}
	if th0 := app.threadByID("sess-00"); th0 != nil {
		app.selectActiveThread(th0)
	}

	lastTurnID := fmt.Sprintf("sess-00-turn-%03d", numTurns-1)
	lastMsgID := fmt.Sprintf("msg-sess-00-%03d", numTurns-1)

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		seq := srv.pushEvent("sess-00", lastTurnID, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: lastMsgID,
			Role:      protocol.RoleAssistant,
			Delta:     " tok",
		})
		waitForPoolSeq(b, pool, srv.hostID, seq, notifyCh)
		b.StartTimer()
		app.syncFromPool()
	}
}
