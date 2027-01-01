package client

import (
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
