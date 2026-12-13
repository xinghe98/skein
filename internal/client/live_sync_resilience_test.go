package client_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

func mustLiveSyncEnvelope(
	t *testing.T,
	seq uint64,
	sessionID, turnID string,
	typ protocol.EventType,
	payload any,
) protocol.EventEnvelope {
	t.Helper()
	ev, err := protocol.NewEventEnvelope(seq, seq, sessionID, turnID, time.Now().UTC(), typ, payload)
	if err != nil {
		t.Fatalf("NewEventEnvelope(seq=%d): %v", seq, err)
	}
	return *ev
}

func assertStrictMonotonicSeqs(t *testing.T, got []uint64, wantMax uint64) {
	t.Helper()
	if uint64(len(got)) != wantMax {
		t.Fatalf("expected %d strictly contiguous delivered events [1..%d], got len=%d: %v", wantMax, wantMax, len(got), got)
	}
	for i := uint64(1); i <= wantMax; i++ {
		if got[i-1] != i {
			t.Fatalf("out-of-order or gapped OnEvent delivery at index %d: got seq=%d, want %d (all=%v)", i-1, got[i-1], i, got)
		}
	}
}

func seedTwoSessionBaseline(t *testing.T, mock *mockDaemonServer, hostID string) {
	t.Helper()
	mock.mu.Lock()
	defer mock.mu.Unlock()
	mock.events = []protocol.EventEnvelope{
		mustLiveSyncEnvelope(t, 1, "sess-a", "", protocol.EventSessionCreated, protocol.Session{
			ID:     "sess-a",
			HostID: hostID,
			Title:  "Session A",
			Status: protocol.SessionRunning,
		}),
		mustLiveSyncEnvelope(t, 2, "sess-b", "", protocol.EventSessionCreated, protocol.Session{
			ID:     "sess-b",
			HostID: hostID,
			Title:  "Session B",
			Status: protocol.SessionRunning,
		}),
		mustLiveSyncEnvelope(t, 3, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     "[3]",
		}),
		mustLiveSyncEnvelope(t, 4, "sess-b", "t-b", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-b",
			Role:      protocol.RoleAssistant,
			Delta:     "[4]",
		}),
		mustLiveSyncEnvelope(t, 5, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     "[5]",
		}),
	}
	mock.nextSeq = 5
}

func TestLiveOutOfOrderBurstAbsorbedWithoutSyncingSeq(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	const hostID = "host-ooo-absorb"
	mock := newMockDaemonServer(hostID, "ooo-box", token, nil)
	seedTwoSessionBaseline(t, mock, hostID)

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var (
		recordAfterConnect atomic.Bool
		phaseMu            sync.Mutex
		postConnectPhases  []client.ConnectionPhase
		evMu               sync.Mutex
		delivered          []uint64
		postReplayCalls    atomic.Int32
	)

	mock.onReplayPage = func(_ uint64) {
		if recordAfterConnect.Load() {
			postReplayCalls.Add(1)
		}
	}

	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		LiveReorderGrace:     200 * time.Millisecond,
		OnPhaseChange: func(st client.HostState) {
			if st.Host.ID == hostID && recordAfterConnect.Load() {
				phaseMu.Lock()
				postConnectPhases = append(postConnectPhases, st.Phase)
				phaseMu.Unlock()
			}
		},
		OnEvent: func(hID string, env protocol.EventEnvelope) {
			if hID == hostID {
				evMu.Lock()
				delivered = append(delivered, env.Seq)
				evMu.Unlock()
			}
		},
	})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "ooo-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}

	recordAfterConnect.Store(true)

	// Commit seqs 6, 7, 8 across concurrent sessions, then push out-of-order: 7, 8, 6.
	ev6 := mustLiveSyncEnvelope(t, 6, "sess-b", "t-b", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-b",
		Role:      protocol.RoleAssistant,
		Delta:     "[6]",
	})
	ev7 := mustLiveSyncEnvelope(t, 7, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-a",
		Role:      protocol.RoleAssistant,
		Delta:     "[7]",
	})
	ev8 := mustLiveSyncEnvelope(t, 8, "sess-b", "t-b", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-b",
		Role:      protocol.RoleAssistant,
		Delta:     "[8]",
	})

	mock.mu.Lock()
	mock.events = append(mock.events, ev6, ev7, ev8)
	mock.nextSeq = 8
	mock.mu.Unlock()

	mock.broadcastEvent(ev7)
	time.Sleep(15 * time.Millisecond)
	mock.broadcastEvent(ev8)
	time.Sleep(15 * time.Millisecond)

	// While buffering 7 & 8 in live grace window, host must stay PhaseLive with SyncLocalSeq == SyncTargetSeq == 5.
	stBuf, ok := pool.HostState(hostID)
	if !ok || stBuf.Phase != client.PhaseLive || stBuf.SyncLocalSeq != 5 || stBuf.SyncTargetSeq != 5 {
		t.Fatalf("expected PhaseLive(5/5) while live-buffering out-of-order burst, got %+v", stBuf)
	}
	if pool.IsSyncing(hostID) {
		t.Fatal("expected IsSyncing=false while absorbing transient out-of-order burst")
	}

	mock.broadcastEvent(ev6)

	waitForCondition(t, 2*time.Second, func() bool {
		st, exists := pool.HostState(hostID)
		return exists && st.Phase == client.PhaseLive && st.SyncLocalSeq == 8 && st.SyncTargetSeq == 8
	})

	// Wait past the grace window to confirm the reorder timer was cleanly cancelled.
	time.Sleep(240 * time.Millisecond)

	if calls := postReplayCalls.Load(); calls != 0 {
		t.Fatalf("expected 0 events.replay calls for absorbed out-of-order burst, got %d", calls)
	}
	phaseMu.Lock()
	gotPhases := append([]client.ConnectionPhase(nil), postConnectPhases...)
	phaseMu.Unlock()
	for _, ph := range gotPhases {
		if ph == client.PhaseSyncingSeq {
			t.Fatalf("expected host NEVER to enter PhaseSyncingSeq, got phases=%v", gotPhases)
		}
	}

	evMu.Lock()
	gotDelivered := append([]uint64(nil), delivered...)
	evMu.Unlock()
	assertStrictMonotonicSeqs(t, gotDelivered, 8)

	snap := pool.Snapshot()
	if tlA := snap.Timelines["sess-a"]; tlA == nil || len(tlA.Messages) != 1 || tlA.Messages[0].Content != "[3][5][7]" {
		t.Fatalf("unexpected sess-a timeline: %+v", tlA)
	}
	if tlB := snap.Timelines["sess-b"]; tlB == nil || len(tlB.Messages) != 1 || tlB.Messages[0].Content != "[4][6][8]" {
		t.Fatalf("unexpected sess-b timeline: %+v", tlB)
	}
}

func TestLiveReorderGraceEscalatesTrueMissingSeqWithoutStarvation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	token, err := transport.GenerateBearerToken()
	if err != nil {
		t.Fatalf("GenerateBearerToken: %v", err)
	}
	const hostID = "host-ooo-nostarve"
	mock := newMockDaemonServer(hostID, "nostarve-box", token, nil)
	seedTwoSessionBaseline(t, mock, hostID)

	srv := startMockHTTPServer(t, mock)
	wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

	var (
		recordAfterConnect atomic.Bool
		replayTriggered    = make(chan struct{})
		replayOnce         sync.Once
		phaseMu            sync.Mutex
		postConnectPhases  []client.ConnectionPhase
		evMu               sync.Mutex
		delivered          []uint64
	)

	mock.onReplayPage = func(_ uint64) {
		if recordAfterConnect.Load() {
			replayOnce.Do(func() { close(replayTriggered) })
		}
	}

	const grace = 120 * time.Millisecond
	pool := client.NewPool(client.PoolOptions{
		DisableAutoReconnect: true,
		LiveReorderGrace:     grace,
		OnPhaseChange: func(st client.HostState) {
			if st.Host.ID == hostID && recordAfterConnect.Load() {
				phaseMu.Lock()
				postConnectPhases = append(postConnectPhases, st.Phase)
				phaseMu.Unlock()
			}
		},
		OnEvent: func(hID string, env protocol.EventEnvelope) {
			if hID == hostID {
				evMu.Lock()
				delivered = append(delivered, env.Seq)
				evMu.Unlock()
			}
		},
	})
	defer func() { _ = pool.Close() }()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "nostarve-box",
		Mode:    protocol.TransportLocal,
		Address: wsAddr,
	}, token); err != nil {
		t.Fatalf("AddHost: %v", err)
	}
	if err := pool.ConnectHost(ctx, hostID); err != nil {
		t.Fatalf("ConnectHost: %v", err)
	}
	recordAfterConnect.Store(true)

	// Commit seq 6 (truly missing from live push) and seq 7..10 on server; push 7 immediately.
	ev6 := mustLiveSyncEnvelope(t, 6, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-a",
		Role:      protocol.RoleAssistant,
		Delta:     "[6]",
	})
	ev7 := mustLiveSyncEnvelope(t, 7, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "msg-a",
		Role:      protocol.RoleAssistant,
		Delta:     "[7]",
	})
	mock.mu.Lock()
	mock.events = append(mock.events, ev6, ev7)
	mock.nextSeq = 7
	mock.mu.Unlock()
	mock.broadcastEvent(ev7)

	// Keep pushing new out-of-order events (8, 9, 10, ...) every 40ms (< 120ms grace).
	// If the reorder deadline were reset on out-of-order arrivals with 0 contiguous deliveries,
	// escalation would be starved until the entire loop finishes!
	escalatedDuringStream := false
	finalSeq := uint64(7)
	for seq := uint64(8); seq <= 35; seq++ {
		time.Sleep(40 * time.Millisecond)
		ev := mustLiveSyncEnvelope(t, seq, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("[%d]", seq),
		})
		mock.mu.Lock()
		mock.events = append(mock.events, ev)
		mock.nextSeq = seq
		mock.mu.Unlock()
		mock.broadcastEvent(ev)
		finalSeq = seq

		select {
		case <-replayTriggered:
			escalatedDuringStream = true
		default:
		}
		if escalatedDuringStream && seq >= 10 {
			break
		}
	}

	if !escalatedDuringStream {
		t.Fatalf("reorder timer was starved by continuous out-of-order arrivals (seq 8..%d every 40ms)", finalSeq)
	}

	waitForCondition(t, 3*time.Second, func() bool {
		st, ok := pool.HostState(hostID)
		return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == finalSeq && st.SyncTargetSeq == finalSeq
	})

	evMu.Lock()
	gotDelivered := append([]uint64(nil), delivered...)
	evMu.Unlock()
	assertStrictMonotonicSeqs(t, gotDelivered, finalSeq)

	phaseMu.Lock()
	gotPhases := append([]client.ConnectionPhase(nil), postConnectPhases...)
	phaseMu.Unlock()
	if !containsSubsequence(gotPhases, []client.ConnectionPhase{client.PhaseSyncingSeq, client.PhaseLive}) {
		t.Fatalf("expected PhaseSyncingSeq -> PhaseLive escalation sequence, got %v", gotPhases)
	}
}

func TestBackfillGapExitsCleanlyUnderContinuousConcurrentStream(t *testing.T) {
	t.Run("backfillGap_exits_with_live_stream_and_ooo_tail", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		const hostID = "host-backfill-stream"
		mock := newMockDaemonServer(hostID, "stream-box", token, nil)
		seedTwoSessionBaseline(t, mock, hostID)

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		var (
			evMu           sync.Mutex
			delivered      []uint64
			liveBackfillOn atomic.Bool
			replayEntered  = make(chan struct{})
			replayOnce     sync.Once
			replayCalls    atomic.Int32
		)

		pool := client.NewPool(client.PoolOptions{
			DisableAutoReconnect: true,
			LiveReorderGrace:     180 * time.Millisecond,
			OnEvent: func(hID string, env protocol.EventEnvelope) {
				if hID == hostID {
					evMu.Lock()
					delivered = append(delivered, env.Seq)
					evMu.Unlock()
				}
			},
		})
		defer func() { _ = pool.Close() }()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      hostID,
			Name:    "stream-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(ctx, hostID); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		// Configure customReplay that snapshots current events, simulates realistic WSS RTT,
		// and during the RTT lets the live background producer push new events + an out-of-order pair
		// strictly AFTER the snapshot CurrentSeq.
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			if liveBackfillOn.Load() {
				replayCalls.Add(1)
				replayOnce.Do(func() { close(replayEntered) })
			}
			mock.mu.Lock()
			curSeq := mock.nextSeq
			var page []protocol.EventEnvelope
			for _, ev := range mock.events {
				if ev.Seq > p.AfterSeq {
					page = append(page, ev)
				}
			}
			mock.mu.Unlock()

			// Simulate network RTT while live stream continues pushing events past curSeq.
			if liveBackfillOn.Load() {
				time.Sleep(45 * time.Millisecond)
			}
			return protocol.ReplayEventsResult{
				Events:     page,
				CurrentSeq: curSeq,
				HasMore:    false,
			}, nil, false
		}

		// Trigger backfillGap via missing seq 6 + dropped heartbeat so backfill starts immediately.
		ev6 := mustLiveSyncEnvelope(t, 6, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     "[6]",
		})
		ev7 := mustLiveSyncEnvelope(t, 7, "sess-b", "t-b", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-b",
			Role:      protocol.RoleAssistant,
			Delta:     "[7]",
		})
		mock.mu.Lock()
		mock.events = append(mock.events, ev6, ev7)
		mock.nextSeq = 7
		mock.mu.Unlock()

		liveBackfillOn.Store(true)
		mock.broadcastNotification(protocol.NotifyHeartbeat, map[string]any{
			"ts":          time.Now().UTC(),
			"current_seq": uint64(7),
			"reason":      "dropped",
		})

		select {
		case <-replayEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for backfillGap replay to start")
		}

		// Background producer continuously emits concurrent events across both sessions,
		// including out-of-order pairs (seq+1 pushed before seq) at the post-snapshot tail!
		stopProd := make(chan struct{})
		prodDone := make(chan uint64, 1)
		go func() {
			defer func() {
				mock.mu.Lock()
				last := mock.nextSeq
				mock.mu.Unlock()
				prodDone <- last
			}()
			step := 0
			for {
				select {
				case <-stopProd:
					return
				default:
				}
				step++
				if step%4 == 0 {
					// Emit an out-of-order pair: push second before first!
					mock.mu.Lock()
					s1 := mock.nextSeq + 1
					s2 := mock.nextSeq + 2
					e1 := mustLiveSyncEnvelope(t, s1, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
						MessageID: "msg-a",
						Role:      protocol.RoleAssistant,
						Delta:     fmt.Sprintf("[%d]", s1),
					})
					e2 := mustLiveSyncEnvelope(t, s2, "sess-b", "t-b", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
						MessageID: "msg-b",
						Role:      protocol.RoleAssistant,
						Delta:     fmt.Sprintf("[%d]", s2),
					})
					mock.events = append(mock.events, e1, e2)
					mock.nextSeq = s2
					mock.mu.Unlock()

					mock.broadcastEvent(e2)
					time.Sleep(8 * time.Millisecond)
					mock.broadcastEvent(e1)
				} else {
					sid, mid, tid := "sess-a", "msg-a", "t-a"
					if step%2 == 0 {
						sid, mid, tid = "sess-b", "msg-b", "t-b"
					}
					mock.mu.Lock()
					seq := mock.nextSeq + 1
					ev := mustLiveSyncEnvelope(t, seq, sid, tid, protocol.EventMessageDelta, protocol.MessageDeltaPayload{
						MessageID: mid,
						Role:      protocol.RoleAssistant,
						Delta:     fmt.Sprintf("[%d]", seq),
					})
					mock.events = append(mock.events, ev)
					mock.nextSeq = seq
					mock.mu.Unlock()
					mock.broadcastEvent(ev)
				}
				time.Sleep(6 * time.Millisecond)
			}
		}()

		// CRITICAL: Host MUST exit PhaseSyncingSeq back to PhaseLive WHILE the continuous producer
		// is still actively pushing events (proving moving-tail livelock is eliminated!).
		waitForCondition(t, 2*time.Second, func() bool {
			st, ok := pool.HostState(hostID)
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq >= 15
		})

		// Let the stream keep running briefly in PhaseLive, then stop producer and verify full convergence.
		time.Sleep(80 * time.Millisecond)
		close(stopProd)
		finalSeq := <-prodDone

		waitForCondition(t, 3*time.Second, func() bool {
			st, ok := pool.HostState(hostID)
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == finalSeq && st.SyncTargetSeq == finalSeq
		})

		evMu.Lock()
		gotDelivered := append([]uint64(nil), delivered...)
		evMu.Unlock()
		assertStrictMonotonicSeqs(t, gotDelivered, finalSeq)

		if calls := replayCalls.Load(); calls > 3 {
			t.Fatalf("expected backfillGap to exit cleanly without replay thrashing, got %d replay calls", calls)
		}
	})

	t.Run("connectHost_step5_exits_cleanly_with_ooo_post_snapshot_tail", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		const hostID = "host-step5-stream"
		mock := newMockDaemonServer(hostID, "step5-box", token, nil)
		seedTwoSessionBaseline(t, mock, hostID)

		ev6 := mustLiveSyncEnvelope(t, 6, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     "[6]",
		})
		ev7 := mustLiveSyncEnvelope(t, 7, "sess-b", "t-b", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-b",
			Role:      protocol.RoleAssistant,
			Delta:     "[7]",
		})
		ev8 := mustLiveSyncEnvelope(t, 8, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     "[8]",
		})
		ev9 := mustLiveSyncEnvelope(t, 9, "sess-b", "t-b", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-b",
			Role:      protocol.RoleAssistant,
			Delta:     "[9]",
		})

		var step5Stream transport.Stream
		var streamMu sync.Mutex
		mock.onSubscribe = func(stream transport.Stream, _ protocol.SubscribeEventsParams) {
			streamMu.Lock()
			step5Stream = stream
			streamMu.Unlock()

			// Inject gap during subscribe: seq 6 missing, push seq 7 so Step 5 enters replay.
			mock.mu.Lock()
			mock.events = append(mock.events, ev6, ev7)
			mock.nextSeq = 7
			mock.mu.Unlock()

			notif, _ := protocol.NewNotification(protocol.NotifyEvent, ev7)
			raw, _ := json.Marshal(notif)
			_ = stream.WriteFrame(context.Background(), raw)
		}

		var step5ReplayCount atomic.Int32
		mock.customReplay = func(p protocol.ReplayEventsParams) (protocol.ReplayEventsResult, *protocol.RPCError, bool) {
			if p.AfterSeq == 0 {
				// Step 3 initial replay: [1..5]
				mock.mu.Lock()
				evs := append([]protocol.EventEnvelope(nil), mock.events[:5]...)
				mock.mu.Unlock()
				return protocol.ReplayEventsResult{
					Events:     evs,
					CurrentSeq: 5,
					HasMore:    false,
				}, nil, false
			}
			// Step 5 backfill replay: snapshot covers [6, 7] (CurrentSeq=7),
			// while live stream pushes out-of-order seq 9 BEFORE seq 8!
			step5ReplayCount.Add(1)
			mock.mu.Lock()
			mock.events = append(mock.events, ev8, ev9)
			mock.nextSeq = 9
			mock.mu.Unlock()

			streamMu.Lock()
			s := step5Stream
			streamMu.Unlock()
			if s != nil {
				notif9, _ := protocol.NewNotification(protocol.NotifyEvent, ev9)
				raw9, _ := json.Marshal(notif9)
				_ = s.WriteFrame(context.Background(), raw9)

				go func() {
					time.Sleep(35 * time.Millisecond)
					notif8, _ := protocol.NewNotification(protocol.NotifyEvent, ev8)
					raw8, _ := json.Marshal(notif8)
					_ = s.WriteFrame(context.Background(), raw8)
				}()
			}

			// Small delay so seq 9 lands in catchupQueue before Step 5 applies replay response.
			time.Sleep(15 * time.Millisecond)
			return protocol.ReplayEventsResult{
				Events:     []protocol.EventEnvelope{ev6, ev7},
				CurrentSeq: 7,
				HasMore:    false,
			}, nil, false
		}

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		var (
			evMu      sync.Mutex
			delivered []uint64
		)
		pool := client.NewPool(client.PoolOptions{
			DisableAutoReconnect: true,
			LiveReorderGrace:     200 * time.Millisecond,
			OnEvent: func(hID string, env protocol.EventEnvelope) {
				if hID == hostID {
					evMu.Lock()
					delivered = append(delivered, env.Seq)
					evMu.Unlock()
				}
			},
		})
		defer func() { _ = pool.Close() }()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      hostID,
			Name:    "step5-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(ctx, hostID); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		// ConnectHost should have exited cleanly via tail handoff in 1 Step 5 replay!
		if got := step5ReplayCount.Load(); got != 1 {
			t.Fatalf("expected exactly 1 Step 5 replay call via tail reorder handoff, got %d", got)
		}

		waitForCondition(t, 2*time.Second, func() bool {
			st, ok := pool.HostState(hostID)
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == 9 && st.SyncTargetSeq == 9
		})

		evMu.Lock()
		gotDelivered := append([]uint64(nil), delivered...)
		evMu.Unlock()
		assertStrictMonotonicSeqs(t, gotDelivered, 9)
	})
}

func TestResumeConnectionsActiveStreamDoesNotFalselyEnterSyncingSeq(t *testing.T) {
	t.Run("in_flight_events_arrive_within_grace_never_enters_syncing_seq", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		const hostID = "host-resume-active"
		mock := newMockDaemonServer(hostID, "resume-active-box", token, nil)
		seedTwoSessionBaseline(t, mock, hostID)

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		var (
			recordAfterLive atomic.Bool
			phaseMu         sync.Mutex
			postPhases      []client.ConnectionPhase
			evMu            sync.Mutex
			delivered       []uint64
			postReplayCalls atomic.Int32
		)
		mock.onReplayPage = func(_ uint64) {
			if recordAfterLive.Load() {
				postReplayCalls.Add(1)
			}
		}

		pool := client.NewPool(client.PoolOptions{
			DisableAutoReconnect: true,
			ResumeLagGrace:       250 * time.Millisecond,
			OnPhaseChange: func(st client.HostState) {
				if st.Host.ID == hostID && recordAfterLive.Load() {
					phaseMu.Lock()
					postPhases = append(postPhases, st.Phase)
					phaseMu.Unlock()
				}
			},
			OnEvent: func(hID string, env protocol.EventEnvelope) {
				if hID == hostID {
					evMu.Lock()
					delivered = append(delivered, env.Seq)
					evMu.Unlock()
				}
			},
		})
		defer func() { _ = pool.Close() }()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      hostID,
			Name:    "resume-active-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(ctx, hostID); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		// Deliver a fresh live event (seq 6) so lastEventAt is recent (active stream).
		ev6 := mock.appendEvent("sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     "[6]",
		})
		waitForCondition(t, 2*time.Second, func() bool {
			st, ok := pool.HostState(hostID)
			return ok && st.SyncLocalSeq == ev6.Seq
		})

		recordAfterLive.Store(true)

		// Commit 5 in-flight events (seq 7..11) on server without broadcasting yet.
		inFlight := make([]protocol.EventEnvelope, 0, 5)
		mock.mu.Lock()
		for seq := uint64(7); seq <= 11; seq++ {
			ev := mustLiveSyncEnvelope(t, seq, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "msg-a",
				Role:      protocol.RoleAssistant,
				Delta:     fmt.Sprintf("[%d]", seq),
			})
			mock.events = append(mock.events, ev)
			inFlight = append(inFlight, ev)
		}
		mock.nextSeq = 11
		mock.mu.Unlock()

		pingServed := make(chan struct{})
		var pingOnce sync.Once
		mock.onDaemonPing = func(_ context.Context) (any, *protocol.RPCError, bool) {
			pingOnce.Do(func() { close(pingServed) })
			return map[string]any{
				"pong":        true,
				"current_seq": uint64(11),
			}, nil, false
		}

		pool.ResumeConnections(ctx)

		select {
		case <-pingServed:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for daemon.ping")
		}

		// Deliver the 5 in-flight live events within ~80ms (< 250ms ResumeLagGrace).
		for _, ev := range inFlight {
			time.Sleep(15 * time.Millisecond)
			mock.broadcastEvent(ev)
		}

		waitForCondition(t, 2*time.Second, func() bool {
			st, ok := pool.HostState(hostID)
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == 11 && st.SyncTargetSeq == 11
		})

		// Wait past ResumeLagGrace to confirm the lag timer was cancelled cleanly.
		time.Sleep(300 * time.Millisecond)

		if calls := postReplayCalls.Load(); calls != 0 {
			t.Fatalf("expected 0 events.replay calls for active stream resume, got %d", calls)
		}
		phaseMu.Lock()
		gotPhases := append([]client.ConnectionPhase(nil), postPhases...)
		phaseMu.Unlock()
		for _, ph := range gotPhases {
			if ph == client.PhaseSyncingSeq {
				t.Fatalf("active stream MUST NOT falsely enter PhaseSyncingSeq on ResumeConnections, got %v", gotPhases)
			}
		}

		evMu.Lock()
		gotDelivered := append([]uint64(nil), delivered...)
		evMu.Unlock()
		assertStrictMonotonicSeqs(t, gotDelivered, 11)
	})

	t.Run("genuinely_missing_events_escalate_and_backfill_after_grace", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		token, err := transport.GenerateBearerToken()
		if err != nil {
			t.Fatalf("GenerateBearerToken: %v", err)
		}
		const hostID = "host-resume-missing"
		mock := newMockDaemonServer(hostID, "resume-missing-box", token, nil)
		seedTwoSessionBaseline(t, mock, hostID)

		srv := startMockHTTPServer(t, mock)
		wsAddr := "ws://" + strings.TrimPrefix(srv.URL, "http://") + "/ws"

		var (
			recordAfterLive atomic.Bool
			phaseMu         sync.Mutex
			postPhases      []client.ConnectionPhase
			evMu            sync.Mutex
			delivered       []uint64
		)

		pool := client.NewPool(client.PoolOptions{
			DisableAutoReconnect: true,
			ResumeLagGrace:       120 * time.Millisecond,
			OnPhaseChange: func(st client.HostState) {
				if st.Host.ID == hostID && recordAfterLive.Load() {
					phaseMu.Lock()
					postPhases = append(postPhases, st.Phase)
					phaseMu.Unlock()
				}
			},
			OnEvent: func(hID string, env protocol.EventEnvelope) {
				if hID == hostID {
					evMu.Lock()
					delivered = append(delivered, env.Seq)
					evMu.Unlock()
				}
			},
		})
		defer func() { _ = pool.Close() }()

		if err := pool.AddHost(protocol.HostInfo{
			ID:      hostID,
			Name:    "resume-missing-box",
			Mode:    protocol.TransportLocal,
			Address: wsAddr,
		}, token); err != nil {
			t.Fatalf("AddHost: %v", err)
		}
		if err := pool.ConnectHost(ctx, hostID); err != nil {
			t.Fatalf("ConnectHost: %v", err)
		}

		// Deliver a fresh live event (seq 6) so lastEventAt is recent (active stream).
		ev6 := mock.appendEvent("sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "msg-a",
			Role:      protocol.RoleAssistant,
			Delta:     "[6]",
		})
		waitForCondition(t, 2*time.Second, func() bool {
			st, ok := pool.HostState(hostID)
			return ok && st.SyncLocalSeq == ev6.Seq
		})

		recordAfterLive.Store(true)

		// Commit seq 7..11 on server WITHOUT ever broadcasting them (genuinely dropped tail).
		mock.mu.Lock()
		for seq := uint64(7); seq <= 11; seq++ {
			ev := mustLiveSyncEnvelope(t, seq, "sess-a", "t-a", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
				MessageID: "msg-a",
				Role:      protocol.RoleAssistant,
				Delta:     fmt.Sprintf("[%d]", seq),
			})
			mock.events = append(mock.events, ev)
		}
		mock.nextSeq = 11
		mock.mu.Unlock()

		mock.onDaemonPing = func(_ context.Context) (any, *protocol.RPCError, bool) {
			return map[string]any{
				"pong":        true,
				"current_seq": uint64(11),
			}, nil, false
		}

		pool.ResumeConnections(ctx)

		waitForCondition(t, 3*time.Second, func() bool {
			st, ok := pool.HostState(hostID)
			return ok && st.Phase == client.PhaseLive && st.SyncLocalSeq == 11 && st.SyncTargetSeq == 11
		})

		phaseMu.Lock()
		gotPhases := append([]client.ConnectionPhase(nil), postPhases...)
		phaseMu.Unlock()
		if !containsSubsequence(gotPhases, []client.ConnectionPhase{client.PhaseSyncingSeq, client.PhaseLive}) {
			t.Fatalf("expected resumeLagTimer to escalate PhaseSyncingSeq -> PhaseLive, got %v", gotPhases)
		}

		evMu.Lock()
		gotDelivered := append([]uint64(nil), delivered...)
		evMu.Unlock()
		assertStrictMonotonicSeqs(t, gotDelivered, 11)
	})
}
