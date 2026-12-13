package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/daemon"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

type heartbeatPayload struct {
	TS         time.Time `json:"ts"`
	CurrentSeq uint64    `json:"current_seq"`
	Reason     string    `json:"reason,omitempty"`
}

func seedSessionForSyncTests(t *testing.T, ctx context.Context, srv *daemon.Server, suffix string) protocol.Session {
	t.Helper()
	st := srv.Store()
	projID := "proj_sync_" + suffix
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            projID,
		HostID:        "local",
		Name:          "sync-test-" + suffix,
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := protocol.Session{
		ID:         "sess_sync_" + suffix,
		ProjectID:  projID,
		HostID:     "local",
		Title:      "Sync " + suffix,
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		AccessMode: protocol.AccessFullAuto,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return sess
}

// controlledSyncStream is an in-memory transport.Stream that captures JSON-RPC
// notifications and allows tests to deterministically stall a chosen events.push
// write so EventHub overflows and sheds tail events.
type controlledSyncStream struct {
	mode protocol.TransportMode

	readCh   chan []byte
	closedCh chan struct{}
	closeOnce sync.Once

	subAckCh    chan struct{}
	heartbeatCh chan heartbeatPayload

	mu                 sync.Mutex
	deliveredSeqs      []uint64
	deliveredEnvs      []protocol.EventEnvelope
	stallNextPush      bool
	pushStallEnteredCh chan struct{}
	pushStallReleaseCh chan struct{}
	deliveredCount     atomic.Int64
}

func newControlledSyncStream(mode protocol.TransportMode) *controlledSyncStream {
	return &controlledSyncStream{
		mode:        mode,
		readCh:      make(chan []byte, 8),
		closedCh:    make(chan struct{}),
		subAckCh:    make(chan struct{}, 4),
		heartbeatCh: make(chan heartbeatPayload, 16),
	}
}

func (s *controlledSyncStream) armPushStall() (entered <-chan struct{}, release func()) {
	enteredCh := make(chan struct{})
	releaseCh := make(chan struct{})
	s.mu.Lock()
	s.stallNextPush = true
	s.pushStallEnteredCh = enteredCh
	s.pushStallReleaseCh = releaseCh
	s.mu.Unlock()
	var once sync.Once
	return enteredCh, func() {
		once.Do(func() { close(releaseCh) })
	}
}

func (s *controlledSyncStream) Mode() protocol.TransportMode { return s.mode }

func (s *controlledSyncStream) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case frame := <-s.readCh:
		return frame, nil
	case <-s.closedCh:
		return nil, net.ErrClosed
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *controlledSyncStream) WriteFrame(ctx context.Context, frame []byte) error {
	var msg struct {
		ID     json.RawMessage `json:"id,omitempty"`
		Method string          `json:"method,omitempty"`
		Params json.RawMessage `json:"params,omitempty"`
	}
	if err := json.Unmarshal(frame, &msg); err != nil {
		return nil
	}
	if len(msg.ID) > 0 && msg.Method == "" {
		select {
		case s.subAckCh <- struct{}{}:
		default:
		}
		return nil
	}
	switch msg.Method {
	case protocol.NotifyEvent:
		var env protocol.EventEnvelope
		if err := json.Unmarshal(msg.Params, &env); err == nil {
			s.mu.Lock()
			var enteredCh, releaseCh chan struct{}
			if s.stallNextPush {
				s.stallNextPush = false
				enteredCh = s.pushStallEnteredCh
				releaseCh = s.pushStallReleaseCh
			}
			s.deliveredSeqs = append(s.deliveredSeqs, env.Seq)
			s.deliveredEnvs = append(s.deliveredEnvs, env)
			s.mu.Unlock()
			s.deliveredCount.Add(1)

			if enteredCh != nil {
				close(enteredCh)
				select {
				case <-releaseCh:
				case <-s.closedCh:
					return net.ErrClosed
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
	case protocol.NotifyHeartbeat:
		var hb heartbeatPayload
		if err := json.Unmarshal(msg.Params, &hb); err == nil {
			select {
			case s.heartbeatCh <- hb:
			default:
			}
		}
	}
	return nil
}

func (s *controlledSyncStream) hasDeliveredSeq(seq uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, got := range s.deliveredSeqs {
		if got == seq {
			return true
		}
	}
	return false
}

func (s *controlledSyncStream) deliveredSeqsSnapshot() []uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]uint64, len(s.deliveredSeqs))
	copy(out, s.deliveredSeqs)
	return out
}

func (s *controlledSyncStream) deliveredEnvsSnapshot() []protocol.EventEnvelope {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]protocol.EventEnvelope, len(s.deliveredEnvs))
	copy(out, s.deliveredEnvs)
	return out
}

func (s *controlledSyncStream) Close() error {
	s.closeOnce.Do(func() { close(s.closedCh) })
	return nil
}

func TestHeartbeatCarriesCurrentSeqOnWSSAndRelay(t *testing.T) {
	restore := daemon.SetDaemonHeartbeatIntervalForTest(25 * time.Millisecond)
	defer restore()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            t.TempDir(),
		WSSListen:          "127.0.0.1:0",
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	sess := seedSessionForSyncTests(t, ctx, srv, "hb_seq")
	st := srv.Store()
	for i := 1; i <= 3; i++ {
		if _, err := st.AppendEvent(ctx, sess.ID, "turn-hb", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-hb",
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("chunk-%d", i),
		}); err != nil {
			t.Fatalf("AppendEvent %d: %v", i, err)
		}
	}
	wantSeq1 := st.CurrentSeq()
	if wantSeq1 < 3 {
		t.Fatalf("expected CurrentSeq >= 3, got %d", wantSeq1)
	}

	// 1. Real remote WSS stream receives daemon.heartbeat with current_seq matching store.CurrentSeq().
	wssStream, err := transport.NewWSSDialer().Dial(ctx, transport.EndpointConfig{
		Address:               "wss://" + srv.WSSAddr() + "/ws",
		Token:                 srv.LocalToken(),
		CertFingerprintSHA256: srv.CertFingerprintSHA256(),
	})
	if err != nil {
		t.Fatalf("WSSDialer.Dial: %v", err)
	}
	defer wssStream.Close()

	readHeartbeat := func(stream transport.Stream) heartbeatPayload {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			readCtx, readCancel := context.WithDeadline(ctx, deadline)
			raw, err := stream.ReadFrame(readCtx)
			readCancel()
			if err != nil {
				t.Fatalf("ReadFrame waiting for heartbeat: %v", err)
			}
			var frame struct {
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal(raw, &frame); err != nil || frame.Method != protocol.NotifyHeartbeat {
				continue
			}
			var hb heartbeatPayload
			if err := json.Unmarshal(frame.Params, &hb); err != nil {
				t.Fatalf("unmarshal heartbeat params: %v", err)
			}
			return hb
		}
		t.Fatal("timed out waiting for daemon.heartbeat frame")
		return heartbeatPayload{}
	}

	hb1 := readHeartbeat(wssStream)
	if hb1.TS.IsZero() {
		t.Fatalf("WSS heartbeat #1 had zero ts")
	}
	if hb1.CurrentSeq != wantSeq1 {
		t.Fatalf("WSS heartbeat #1 current_seq = %d, want %d", hb1.CurrentSeq, wantSeq1)
	}
	if hb1.Reason != "" {
		t.Fatalf("periodic WSS heartbeat should have empty reason, got %q", hb1.Reason)
	}

	// Advance store seq and verify subsequent WSS heartbeat reflects the updated CurrentSeq.
	evNext, err := st.AppendEvent(ctx, sess.ID, "turn-hb", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-hb",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent turn.completed: %v", err)
	}
	wantSeq2 := st.CurrentSeq()
	if wantSeq2 != evNext.Seq {
		t.Fatalf("store CurrentSeq = %d, want %d", wantSeq2, evNext.Seq)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		hb := readHeartbeat(wssStream)
		if hb.CurrentSeq == wantSeq2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for WSS heartbeat with updated current_seq=%d (last got %d)", wantSeq2, hb.CurrentSeq)
		}
	}

	// 2. Relay stream mode also emits daemon.heartbeat carrying store.CurrentSeq().
	relayStream := newControlledSyncStream(protocol.TransportRelay)
	relayCtx, cancelRelay := context.WithCancel(ctx)
	relayDone := make(chan struct{})
	go func() {
		defer close(relayDone)
		srv.ServeRPCStreamForTest(relayCtx, relayStream)
	}()

	select {
	case hb := <-relayStream.heartbeatCh:
		if hb.TS.IsZero() {
			t.Fatalf("Relay heartbeat had zero ts")
		}
		if hb.CurrentSeq != wantSeq2 {
			t.Fatalf("Relay heartbeat current_seq = %d, want %d", hb.CurrentSeq, wantSeq2)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Relay daemon.heartbeat")
	}

	cancelRelay()
	_ = relayStream.Close()
	select {
	case <-relayDone:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Relay serveRPCStream exit")
	}
}

func TestSubscribeEventsEmitsDroppedHeartbeatOnTailDrop(t *testing.T) {
	// Disable periodic heartbeats so any daemon.heartbeat observed must come
	// deterministically from subscribeEvents tail-drop detection.
	restore := daemon.SetDaemonHeartbeatIntervalForTest(0)
	defer restore()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Pre-seed the store with an idle session before creating daemon.Server so
	// PeerPresenceTracker hydrates it synchronously at startup and does not inject
	// asynchronous presence events during the controlled tail-drop window.
	homeDir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(homeDir, "state.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj_sync_tail_drop",
		HostID:        "local",
		Name:          "sync-test-tail_drop",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := protocol.Session{
		ID:         "sess_sync_tail_drop",
		ProjectID:  "proj_sync_tail_drop",
		HostID:     "local",
		Title:      "Sync tail_drop",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		AccessMode: protocol.AccessFullAuto,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            homeDir,
		Store:              st,
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	hub := srv.EventHub()

	stream := newControlledSyncStream(protocol.TransportRelay)
	subReq, err := protocol.NewRequest(protocol.IntID(1), protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{})
	if err != nil {
		t.Fatalf("NewRequest subscribe: %v", err)
	}
	rawReq, err := json.Marshal(subReq)
	if err != nil {
		t.Fatalf("Marshal subscribe: %v", err)
	}
	stream.readCh <- rawReq

	serveCtx, cancelServe := context.WithCancel(ctx)
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		srv.ServeRPCStreamForTest(serveCtx, stream)
	}()
	defer func() {
		cancelServe()
		_ = stream.Close()
		<-serveDone
	}()

	select {
	case <-stream.subAckCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for events.subscribe ack")
	}

	// Burst #1: stall the subscriber goroutine inside writeEnv for event #1, then
	// fill the EventHub subscriber buffer and drop 5 tail events including
	// turn.completed so the client would otherwise sit silently until next heartbeat.
	stalledCh, releaseStall := stream.armPushStall()
	ev1, err := st.AppendEvent(ctx, sess.ID, "turn-drop-1", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-drop-1",
		Role:      protocol.RoleAssistant,
		Delta:     "first",
	})
	if err != nil {
		t.Fatalf("AppendEvent ev1: %v", err)
	}
	hub.Publish(ev1)

	select {
	case <-stalledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for subscribeEvents to enter first WriteFrame")
	}

	hubBufSize := hub.BufferSize()
	if hubBufSize != 4096 {
		t.Fatalf("hub.BufferSize() = %d, want 4096", hubBufSize)
	}
	const dropCount = 5
	// Reuse ev1 for in-memory EventHub buffer fillers (avoiding thousands of
	// redundant SQLite commits) while persisting the dropped tail event in store
	// so heartbeat.current_seq verifies exact store.CurrentSeq() reporting.
	for i := 0; i < hubBufSize+dropCount-1; i++ {
		hub.Publish(ev1)
	}
	tailEv1, err := st.AppendEvent(ctx, sess.ID, "turn-drop-1", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-drop-1",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent tail turn.completed: %v", err)
	}
	hub.Publish(tailEv1)

	// Unblock the slow stream so the buffered events drain out and trigger the
	// immediate tail-drop daemon.heartbeat notification.
	releaseStall()

	select {
	case hb := <-stream.heartbeatCh:
		if hb.Reason != "dropped" {
			t.Fatalf("burst #1 heartbeat reason = %q, want %q", hb.Reason, "dropped")
		}
		if hb.CurrentSeq != tailEv1.Seq || hb.CurrentSeq != st.CurrentSeq() {
			t.Fatalf("burst #1 heartbeat current_seq = %d, want %d (store=%d)", hb.CurrentSeq, tailEv1.Seq, st.CurrentSeq())
		}
		if hb.TS.IsZero() {
			t.Fatal("burst #1 heartbeat had zero timestamp")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for tail-drop daemon.heartbeat after subscriber drained")
	}

	if got := stream.deliveredCount.Load(); got != int64(1+hubBufSize) {
		t.Fatalf("burst #1 delivered event count = %d, want %d (5 tail events dropped)", got, 1+hubBufSize)
	}
	if stream.hasDeliveredSeq(tailEv1.Seq) {
		t.Fatalf("expected dropped tail event seq=%d NOT to be delivered via events.push", tailEv1.Seq)
	}

	// Normal event without drops must NOT emit a spurious dropped heartbeat.
	normalEv, err := st.AppendEvent(ctx, sess.ID, "turn-normal", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-normal",
		Role:      protocol.RoleAssistant,
		Delta:     "healthy",
	})
	if err != nil {
		t.Fatalf("AppendEvent normal: %v", err)
	}
	hub.Publish(normalEv)

	select {
	case extra := <-stream.heartbeatCh:
		t.Fatalf("unexpected daemon.heartbeat without new drops: %+v", extra)
	case <-time.After(150 * time.Millisecond):
	}

	// Burst #2: verify lastDropped advances cleanly and a subsequent overflow burst
	// triggers a fresh dropped heartbeat with the new CurrentSeq.
	stalledCh2, releaseStall2 := stream.armPushStall()
	ev2Start, err := st.AppendEvent(ctx, sess.ID, "turn-drop-2", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
		MessageID: "m-drop-2",
		Role:      protocol.RoleAssistant,
		Delta:     "burst-2-start",
	})
	if err != nil {
		t.Fatalf("AppendEvent burst2 start: %v", err)
	}
	hub.Publish(ev2Start)

	select {
	case <-stalledCh2:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for burst #2 stall")
	}

	for i := 0; i < hubBufSize+2; i++ {
		hub.Publish(ev2Start)
	}
	tailEv2, err := st.AppendEvent(ctx, sess.ID, "turn-drop-2", protocol.EventTurnCompleted, protocol.TurnCompletedPayload{
		TurnID:     "turn-drop-2",
		StopReason: "end_turn",
	})
	if err != nil {
		t.Fatalf("AppendEvent burst2 tail: %v", err)
	}
	hub.Publish(tailEv2)

	releaseStall2()

	select {
	case hb := <-stream.heartbeatCh:
		if hb.Reason != "dropped" {
			t.Fatalf("burst #2 heartbeat reason = %q, want %q", hb.Reason, "dropped")
		}
		if hb.CurrentSeq != tailEv2.Seq || hb.CurrentSeq != st.CurrentSeq() {
			t.Fatalf("burst #2 heartbeat current_seq = %d, want %d (store=%d)", hb.CurrentSeq, tailEv2.Seq, st.CurrentSeq())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for burst #2 tail-drop daemon.heartbeat")
	}
	if stream.hasDeliveredSeq(tailEv2.Seq) {
		t.Fatalf("expected burst #2 dropped tail event seq=%d NOT to be delivered via events.push", tailEv2.Seq)
	}
}

func TestSubscribeEventsSortsOutOfOrderQueuedBurst(t *testing.T) {
	restore := daemon.SetDaemonHeartbeatIntervalForTest(0)
	defer restore()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	homeDir := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(homeDir, "state.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	if err := st.UpsertProject(ctx, protocol.Project{
		ID:            "proj_sync_ooo_sort",
		HostID:        "local",
		Name:          "sync-test-ooo-sort",
		RootPath:      t.TempDir(),
		DefaultBranch: "main",
	}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	sess := protocol.Session{
		ID:         "sess_sync_ooo_sort",
		ProjectID:  "proj_sync_ooo_sort",
		HostID:     "local",
		Title:      "Sync OOO Sort",
		Harness:    protocol.HarnessCodex,
		Status:     protocol.SessionIdle,
		AccessMode: protocol.AccessFullAuto,
	}
	if err := st.CreateSession(ctx, sess); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	srv, err := daemon.NewServer(ctx, daemon.Config{
		HomeDir:            homeDir,
		Store:              st,
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() { _ = srv.Shutdown(context.Background()) }()

	hub := srv.EventHub()
	stream := newControlledSyncStream(protocol.TransportRelay)
	subReq, err := protocol.NewRequest(protocol.IntID(1), protocol.MethodEventsSubscribe, protocol.SubscribeEventsParams{})
	if err != nil {
		t.Fatalf("NewRequest subscribe: %v", err)
	}
	rawReq, err := json.Marshal(subReq)
	if err != nil {
		t.Fatalf("Marshal subscribe: %v", err)
	}
	stream.readCh <- rawReq

	serveCtx, cancelServe := context.WithCancel(ctx)
	serveDone := make(chan struct{})
	go func() {
		defer close(serveDone)
		srv.ServeRPCStreamForTest(serveCtx, stream)
	}()
	defer func() {
		cancelServe()
		_ = stream.Close()
		<-serveDone
	}()

	select {
	case <-stream.subAckCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for events.subscribe ack")
	}

	var evs [5]protocol.EventEnvelope
	for i := range evs {
		ev, err := st.AppendEvent(ctx, sess.ID, "turn-ooo-sort", protocol.EventMessageDelta, protocol.MessageDeltaPayload{
			MessageID: "m-ooo-sort",
			Role:      protocol.RoleAssistant,
			Delta:     fmt.Sprintf("chunk-%d", i+1),
		})
		if err != nil {
			t.Fatalf("AppendEvent ev%d: %v", i+1, err)
		}
		evs[i] = ev
	}

	// Stall writeEnv on ev1 so the queued burst accumulates in sub.Events().
	stalledCh, releaseStall := stream.armPushStall()
	hub.Publish(evs[0])

	select {
	case <-stalledCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for subscribeEvents to enter first WriteFrame")
	}

	// Publish out-of-order seqs [ev4, ev2, ephemeral(seq=0), ev5, ev3] while stalled.
	ephemeral := protocol.EventEnvelope{
		Seq:       0,
		SessionID: sess.ID,
		Type:      protocol.EventSessionUpdated,
		Timestamp: time.Now().UTC(),
		Payload:   json.RawMessage(`{"ephemeral":true}`),
	}
	hub.Publish(evs[3])
	hub.Publish(evs[1])
	hub.Publish(ephemeral)
	hub.Publish(evs[4])
	hub.Publish(evs[2])

	releaseStall()

	deadline := time.Now().Add(5 * time.Second)
	for stream.deliveredCount.Load() < 6 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for 6 delivered events; got %d (%v)", stream.deliveredCount.Load(), stream.deliveredSeqsSnapshot())
		}
		time.Sleep(5 * time.Millisecond)
	}

	gotAll := stream.deliveredSeqsSnapshot()
	wantAll := []uint64{evs[0].Seq, evs[1].Seq, evs[2].Seq, 0, evs[3].Seq, evs[4].Seq}
	if !slices.Equal(gotAll, wantAll) {
		t.Fatalf("delivered seqs = %v, want %v (seq=0 should stay at original batch index)", gotAll, wantAll)
	}

	var gotSequenced []uint64
	for _, seq := range gotAll {
		if seq > 0 {
			gotSequenced = append(gotSequenced, seq)
		}
	}
	wantSequenced := []uint64{evs[0].Seq, evs[1].Seq, evs[2].Seq, evs[3].Seq, evs[4].Seq}
	if !slices.Equal(gotSequenced, wantSequenced) {
		t.Fatalf("delivered seq > 0 order = %v, want %v", gotSequenced, wantSequenced)
	}

	select {
	case hb := <-stream.heartbeatCh:
		t.Fatalf("unexpected daemon.heartbeat without dropped events: %+v", hb)
	case <-time.After(150 * time.Millisecond):
	}
}

func TestReplayEventsExcludeDiffsViaRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv, _ := startTestServer(t, daemon.Config{
		DisableAutoWSS:     true,
		SkipCatalogPrewarm: true,
		Drivers:            []adapter.Driver{newMockDriver(protocol.HarnessCodex, false)},
	})
	cli := dialLocalRPC(t, ctx, srv, srv.LocalToken())
	sess := seedSessionForSyncTests(t, ctx, srv, "rpc_exclude_diff")
	st := srv.Store()

	evMsg, err := st.AppendEvent(ctx, sess.ID, "turn-rpc", protocol.EventMessageCompleted, protocol.MessageCompletedPayload{
		MessageID: "m-rpc",
		Role:      protocol.RoleAssistant,
		Content:   "hello",
	})
	if err != nil {
		t.Fatalf("AppendEvent message: %v", err)
	}
	evDiff, err := st.AppendEvent(ctx, sess.ID, "turn-rpc", protocol.EventDiffUpdated, protocol.DiffUpdatedPayload{
		WorktreeID:     "wt-rpc",
		Patch:          strings.Repeat("+line\n", 40000),
		TotalAdditions: 40000,
	})
	if err != nil {
		t.Fatalf("AppendEvent diff: %v", err)
	}

	var res protocol.ReplayEventsResult
	if err := cli.Call(ctx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
		SessionID:    sess.ID,
		AfterSeq:     0,
		Limit:        50,
		ExcludeDiffs: true,
	}, &res); err != nil {
		t.Fatalf("events.replay(exclude_diffs=true): %v", err)
	}
	if len(res.Events) != 1 || res.Events[0].Seq != evMsg.Seq {
		t.Fatalf("expected only non-diff event seq=%d, got %+v", evMsg.Seq, res.Events)
	}
	if res.CurrentSeq != evDiff.Seq {
		t.Fatalf("CurrentSeq = %d, want %d", res.CurrentSeq, evDiff.Seq)
	}
}
