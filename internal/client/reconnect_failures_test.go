package client

import (
	"bytes"
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestPoolAutoReconnectTracksFailuresAndEmitsAtThreshold(t *testing.T) {
	var emitted []HostState
	phaseCh := make(chan HostState, 32)
	pool := NewPool(PoolOptions{
		ReconnectSchedule: []time.Duration{5 * time.Millisecond},
		OnPhaseChange: func(st HostState) {
			phaseCh <- st
		},
	})
	defer pool.Close()

	// Point at a closed port (127.0.0.1:1) so every dial fails promptly without network access.
	hostID := "host-fail-test"
	pool.AddHost(protocol.HostInfo{
		ID:      hostID,
		Name:    "flaky-box",
		Mode:    protocol.TransportWSS,
		Address: "wss://127.0.0.1:1/ws",
	}, "tok")

	pool.mu.Lock()
	e := pool.hosts[hostID]
	e.state.Phase = PhaseDisconnected
	pool.scheduleReconnectLocked(e, hostID, true)
	pool.mu.Unlock()

	var alertSeen atomic.Bool
	deadline := time.After(5 * time.Second)
	for !alertSeen.Load() {
		select {
		case st := <-phaseCh:
			emitted = append(emitted, st)
			if st.Phase == PhaseDisconnected && st.ReconnectFailures == MaxReconnectFailuresBeforeAlert {
				alertSeen.Store(true)
			}
		case <-deadline:
			t.Fatalf("timed out waiting for ReconnectFailures=%d; last emitted=%+v", MaxReconnectFailuresBeforeAlert, emitted)
		}
	}

	// Manual DisconnectHost must reset ReconnectFailures back to 0.
	if err := pool.DisconnectHost(hostID); err != nil {
		t.Fatalf("DisconnectHost: %v", err)
	}
	hs, ok := pool.HostState(hostID)
	if !ok {
		t.Fatal("missing host state after DisconnectHost")
	}
	if hs.ReconnectFailures != 0 {
		t.Fatalf("ReconnectFailures after DisconnectHost = %d, want 0", hs.ReconnectFailures)
	}
}

func TestResumeConnectionsKeepsYoungDialAndBackoff(t *testing.T) {
	pool := NewPool(PoolOptions{})
	defer pool.Close()

	dialCtx, dialCancel := context.WithCancel(context.Background())
	defer dialCancel()
	aborted := &atomic.Bool{}
	replaced := &atomic.Bool{}
	e := &hostEntry{
		state: HostState{
			Phase:             PhaseConnectingWSS,
			ReconnectFailures: 4,
		},
		reconnFailures:      4,
		activeDialCancel:    dialCancel,
		activeDialAborted:   aborted,
		activeDialStartedAt: time.Now().Add(-300 * time.Millisecond),
		reconnCancel:        func() { replaced.Store(true) },
		reconnSeq:           7,
		reconnWakeCh:        make(chan struct{}, 1),
	}
	pool.mu.Lock()
	pool.hosts["host-young"] = e
	pool.hostOrder = append(pool.hostOrder, "host-young")
	pool.mu.Unlock()

	pool.ResumeConnections(context.Background())
	time.Sleep(50 * time.Millisecond)

	select {
	case <-dialCtx.Done():
		t.Fatal("ResumeConnections cancelled a dial younger than defaultWSSDialTimeout")
	default:
	}
	if aborted.Load() {
		t.Fatal("ResumeConnections marked a young dial aborted")
	}
	if replaced.Load() {
		t.Fatal("ResumeConnections tore down the active reconnect loop")
	}
	pool.mu.Lock()
	failures := e.reconnFailures
	pool.mu.Unlock()
	if failures != 4 {
		t.Fatalf("ResumeConnections reset reconnFailures to %d, want 4", failures)
	}

	pool.ResumeConnectionsForRouteChange(context.Background(), time.Now())
	select {
	case <-dialCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("route change did not cancel a dial that started before the new route")
	}
	if !aborted.Load() {
		t.Fatal("route change did not mark the stale dial aborted")
	}
}

func TestCatchupQueueOverflowDoesNotAdvanceLocalLastSeq(t *testing.T) {
	pool := NewPool(PoolOptions{DisableAutoReconnect: true})
	defer pool.Close()
	e := &hostEntry{
		state:        HostState{Phase: PhaseSyncingSeq, SyncTargetSeq: 3},
		localLastSeq: 3,
		catchingUp:   true,
	}
	pool.mu.Lock()
	defer pool.mu.Unlock()
	payload := bytes.Repeat([]byte{'x'}, maxCatchupQueueBytes)
	ev := protocol.EventEnvelope{Seq: 40, Payload: payload}
	if !pool.appendCatchupEventsLocked(e, []protocol.EventEnvelope{ev}) {
		t.Fatal("expected catch-up append to overflow")
	}
	if e.localLastSeq != 3 {
		t.Fatalf("overflow advanced localLastSeq to %d", e.localLastSeq)
	}
	if e.catchupQueue != nil || !e.catchupOverflow {
		t.Fatalf("overflow queue=%d overflow=%v", len(e.catchupQueue), e.catchupOverflow)
	}
	if e.state.SyncTargetSeq != 40 {
		t.Fatalf("SyncTargetSeq=%d, want 40", e.state.SyncTargetSeq)
	}
	if !pool.appendCatchupEventsLocked(e, []protocol.EventEnvelope{{Seq: 41, Payload: []byte("next")}}) {
		t.Fatal("expected sticky overflow")
	}
	if e.localLastSeq != 3 || e.state.SyncTargetSeq != 41 || e.catchupQueue != nil {
		t.Fatalf("sticky overflow mutated cursor: seq=%d target=%d q=%d", e.localLastSeq, e.state.SyncTargetSeq, len(e.catchupQueue))
	}
}
