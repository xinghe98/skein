package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/internal/transport"
	"github.com/xinghe98/skein/pkg/protocol"
)

// blackholedWriteStream simulates a half-open mobile TCP socket after screen-off:
// WriteFrame stalls until ctx.Done(), graceful Close() blocks for 8s (like a dead WS
// close handshake), while CloseNow() aborts immediately.
type blackholedWriteStream struct {
	mu             sync.Mutex
	closed         bool
	closedCh       chan struct{}
	closeSlowDelay time.Duration
	closeNowCalled atomic.Bool
	closeCalled    atomic.Bool
	blockWrites    atomic.Bool
	readCh         chan []byte
}

func newBlackholedWriteStream() *blackholedWriteStream {
	return &blackholedWriteStream{
		closedCh:       make(chan struct{}),
		closeSlowDelay: 8 * time.Second,
		readCh:         make(chan []byte, 16),
	}
}

func (s *blackholedWriteStream) Mode() protocol.TransportMode { return protocol.TransportWSS }

func (s *blackholedWriteStream) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case frame := <-s.readCh:
		return frame, nil
	case <-s.closedCh:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *blackholedWriteStream) WriteFrame(ctx context.Context, payload []byte) error {
	if s.blockWrites.Load() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.closedCh:
			return io.ErrClosedPipe
		}
	}
	var req protocol.Request
	if err := json.Unmarshal(payload, &req); err == nil && req.ID != nil {
		var result any
		switch req.Method {
		case protocol.MethodAuthHandshake:
			result = protocol.AuthHandshakeResponse{
				HostID:        "host-blackhole",
				HostName:      "blackhole",
				DaemonVersion: "0.1.23",
				SchemaVersion: protocol.SchemaVersion,
				CurrentSeq:    0,
				ZeroTelemetry: true,
			}
		case protocol.MethodEventsSubscribe:
			result = map[string]any{"subscribed": true}
		case protocol.MethodDaemonPing:
			result = map[string]any{"pong": true, "current_seq": 0}
		default:
			result = map[string]any{"ok": true}
		}
		resp, _ := protocol.NewResponse(*req.ID, result)
		raw, _ := json.Marshal(resp)
		select {
		case s.readCh <- raw:
		case <-s.closedCh:
			return io.ErrClosedPipe
		}
	}
	return nil
}

func (s *blackholedWriteStream) Close() error {
	s.closeCalled.Store(true)
	select {
	case <-s.closedCh:
		return nil
	case <-time.After(s.closeSlowDelay):
	}
	return s.CloseNow()
}

func (s *blackholedWriteStream) CloseNow() error {
	s.closeNowCalled.Store(true)
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.closedCh)
	}
	s.mu.Unlock()
	return nil
}

func TestRPCConnProbeCallHonorsCallerWriteDeadlineAndFastCloses(t *testing.T) {
	stream := newBlackholedWriteStream()
	stream.blockWrites.Store(true)

	disconnected := make(chan error, 1)
	conn := client.NewRPCConn(stream, nil, func(err error) {
		select {
		case disconnected <- err:
		default:
		}
	})
	defer func() { _ = conn.CloseNow() }()

	probeCtx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := conn.ProbeCall(probeCtx, protocol.MethodDaemonPing, map[string]any{}, nil)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected ProbeCall to fail on blackholed write stream")
	}
	if elapsed > 1*time.Second {
		t.Fatalf("ProbeCall took %v; expected ~120ms bounded by caller ctx, not 30s defaultRPCWriteTimeout", elapsed)
	}
	if !stream.closeNowCalled.Load() {
		t.Fatal("expected failed ProbeCall to tear down stream via CloseNow()")
	}
	select {
	case <-disconnected:
	case <-time.After(1 * time.Second):
		t.Fatal("expected onDisconnect to fire promptly after fast teardown")
	}
}

func TestPoolResumeConnectionsRecoversBlackholedLiveSocketFast(t *testing.T) {
	firstStream := newBlackholedWriteStream()
	secondStream := newBlackholedWriteStream()

	var dialCount atomic.Int32
	dialer := &funcDialer{
		mode: protocol.TransportWSS,
		fn: func(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
			if dialCount.Add(1) == 1 {
				return firstStream, nil
			}
			return secondStream, nil
		},
	}

	liveEpochs := make(chan int32, 4)
	pool := client.NewPool(client.PoolOptions{
		WSSDialer:         dialer,
		ResumePingTimeout: 150 * time.Millisecond,
		ReconnectSchedule: []time.Duration{5 * time.Second},
		OnPhaseChange: func(st client.HostState) {
			if st.Host.ID == "host-blackhole" && st.Phase == client.PhaseLive {
				select {
				case liveEpochs <- dialCount.Load():
				default:
				}
			}
		},
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-blackhole",
		Name:    "blackhole",
		Mode:    protocol.TransportWSS,
		Address: "wss://127.0.0.1:49280/ws",
	}, "tok-blackhole"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, "host-blackhole"); err != nil {
		t.Fatalf("initial ConnectHost: %v", err)
	}
	<-liveEpochs

	// Simulate screen-off: firstStream's TCP write buffer stalls completely and graceful Close() would block 8s.
	firstStream.blockWrites.Store(true)

	start := time.Now()
	pool.ResumeConnections(context.Background())

	select {
	case n := <-liveEpochs:
		if n < 2 {
			t.Fatalf("expected reconnect on second stream, got dial count %d", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ResumeConnections to recover blackholed live socket")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("recovery took %v; expected fast probe + CloseNow recovery (<2s)", elapsed)
	}
	if !firstStream.closeNowCalled.Load() {
		t.Fatal("expected blackholed stream to be torn down via CloseNow()")
	}
}

// stalledReplayStream completes auth.handshake (reporting CurrentSeq=10) so Pool enters
// PhaseSyncingSeq, then stalls events.replay & daemon.ping until CloseNow() aborts it.
type stalledReplayStream struct {
	mu             sync.Mutex
	closed         bool
	closedCh       chan struct{}
	readCh         chan []byte
	replayEntered  chan struct{}
	replayOnce     sync.Once
	closeNowCalled atomic.Bool
}

func newStalledReplayStream() *stalledReplayStream {
	return &stalledReplayStream{
		closedCh:      make(chan struct{}),
		readCh:        make(chan []byte, 16),
		replayEntered: make(chan struct{}),
	}
}

func (s *stalledReplayStream) Mode() protocol.TransportMode { return protocol.TransportWSS }

func (s *stalledReplayStream) ReadFrame(ctx context.Context) ([]byte, error) {
	select {
	case frame := <-s.readCh:
		return frame, nil
	case <-s.closedCh:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (s *stalledReplayStream) WriteFrame(_ context.Context, payload []byte) error {
	var req protocol.Request
	if err := json.Unmarshal(payload, &req); err != nil || req.ID == nil {
		return nil
	}
	switch req.Method {
	case protocol.MethodAuthHandshake:
		resp, _ := protocol.NewResponse(*req.ID, protocol.AuthHandshakeResponse{
			HostID:        "host-sync-stall",
			HostName:      "sync-stall",
			DaemonVersion: "0.1.23",
			SchemaVersion: protocol.SchemaVersion,
			CurrentSeq:    10,
			ZeroTelemetry: true,
		})
		raw, _ := json.Marshal(resp)
		s.readCh <- raw
	case protocol.MethodEventsReplay:
		s.replayOnce.Do(func() { close(s.replayEntered) })
		// Stall response indefinitely to simulate screen-off freeze during PhaseSyncingSeq.
	case protocol.MethodDaemonPing:
		// Also drop ping reply to simulate half-open socket during PhaseSyncingSeq.
	}
	return nil
}

func (s *stalledReplayStream) Close() error {
	time.Sleep(8 * time.Second)
	return s.CloseNow()
}

func (s *stalledReplayStream) CloseNow() error {
	s.closeNowCalled.Store(true)
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.closedCh)
	}
	s.mu.Unlock()
	return nil
}

func TestPoolResumeConnectionsRecoversStalledPhaseSyncingSeq(t *testing.T) {
	stalled := newStalledReplayStream()
	healthy := newBlackholedWriteStream()

	var dialCount atomic.Int32
	dialer := &funcDialer{
		mode: protocol.TransportWSS,
		fn: func(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
			if dialCount.Add(1) == 1 {
				return stalled, nil
			}
			return healthy, nil
		},
	}

	liveCh := make(chan struct{}, 2)
	pool := client.NewPool(client.PoolOptions{
		WSSDialer:         dialer,
		ResumePingTimeout: 150 * time.Millisecond,
		ReconnectSchedule: []time.Duration{5 * time.Second},
		OnPhaseChange: func(st client.HostState) {
			if st.Host.ID == "host-sync-stall" && st.Phase == client.PhaseLive {
				select {
				case liveCh <- struct{}{}:
				default:
				}
			}
		},
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-sync-stall",
		Name:    "sync-stall",
		Mode:    protocol.TransportWSS,
		Address: "wss://127.0.0.1:49281/ws",
	}, "tok-sync"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	connectErrCh := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		connectErrCh <- pool.ConnectHost(ctx, "host-sync-stall")
	}()

	select {
	case <-stalled.replayEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for connectHost to enter PhaseSyncingSeq")
	}

	// Verify host is in PhaseSyncingSeq, then wake with ResumeConnections().
	st, ok := pool.HostState("host-sync-stall")
	if !ok || st.Phase != client.PhaseSyncingSeq {
		t.Fatalf("expected PhaseSyncingSeq, got ok=%v phase=%q", ok, st.Phase)
	}

	start := time.Now()
	pool.ResumeConnections(context.Background())

	select {
	case <-liveCh:
	case <-time.After(2 * time.Second):
		t.Fatal("expected ResumeConnections to abort stalled PhaseSyncingSeq and recover to PhaseLive")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("PhaseSyncingSeq recovery took %v; expected <2s", elapsed)
	}
	if !stalled.closeNowCalled.Load() {
		t.Fatal("expected stalled PhaseSyncingSeq stream to be torn down via CloseNow()")
	}
	select {
	case err := <-connectErrCh:
		if err == nil {
			t.Fatal("expected aborted initial ConnectHost to return an error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("initial ConnectHost did not unblock after ResumeConnections aborted stalled sync")
	}
}

func TestPoolConnectHostSupersededDialDoesNotClobberNewConnection(t *testing.T) {
	dial1Entered := make(chan struct{})
	releaseDial1 := make(chan struct{})
	staleStream := newBlackholedWriteStream()
	freshStream := newBlackholedWriteStream()

	var dialCount atomic.Int32
	dialer := &funcDialer{
		mode: protocol.TransportWSS,
		fn: func(_ context.Context, _ transport.EndpointConfig) (transport.Stream, error) {
			n := dialCount.Add(1)
			if n == 1 {
				close(dial1Entered)
				// Intentionally ignore ctx cancel and return staleStream AFTER dial #2 succeeds,
				// simulating a race where dialWithSecurityGate just finished as a newer dial took over.
				<-releaseDial1
				return staleStream, nil
			}
			return freshStream, nil
		},
	}

	pool := client.NewPool(client.PoolOptions{
		WSSDialer:            dialer,
		DisableAutoReconnect: true,
	})
	defer pool.Close()

	if err := pool.AddHost(protocol.HostInfo{
		ID:      "host-race",
		Name:    "race",
		Mode:    protocol.TransportWSS,
		Address: "wss://127.0.0.1:49282/ws",
	}, "tok-race"); err != nil {
		t.Fatalf("AddHost: %v", err)
	}

	dial1ErrCh := make(chan error, 1)
	go func() {
		dial1ErrCh <- pool.ConnectHost(context.Background(), "host-race")
	}()

	<-dial1Entered

	// Start and complete dial #2 while dial #1 is still finishing.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := pool.ConnectHost(ctx, "host-race"); err != nil {
		t.Fatalf("second ConnectHost failed: %v", err)
	}

	// Now let stale dial #1 return its late stream.
	close(releaseDial1)
	select {
	case err := <-dial1ErrCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected superseded dial #1 to return context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for superseded dial #1 to return")
	}

	if !staleStream.closeNowCalled.Load() {
		t.Fatal("expected superseded late stream to be immediately closed via CloseNow()")
	}
	if freshStream.closeNowCalled.Load() {
		t.Fatal("superseded dial #1 unexpectedly closed fresh active stream")
	}
	st, ok := pool.HostState("host-race")
	if !ok || st.Phase != client.PhaseLive {
		t.Fatalf("expected host-race to remain PhaseLive on fresh stream, got ok=%v phase=%q", ok, st.Phase)
	}
}
