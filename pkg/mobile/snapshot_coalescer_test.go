package mobile

import (
	"sync"
	"testing"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

type coalescerUpdateRecord struct {
	rev       int64
	immediate bool
}

type recordingSnapshotListener struct {
	mu      sync.Mutex
	updates []coalescerUpdateRecord
}

func (l *recordingSnapshotListener) OnSnapshotUpdated(revision int64, immediate bool) {
	l.mu.Lock()
	l.updates = append(l.updates, coalescerUpdateRecord{rev: revision, immediate: immediate})
	l.mu.Unlock()
}

func (l *recordingSnapshotListener) snapshot() []coalescerUpdateRecord {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]coalescerUpdateRecord, len(l.updates))
	copy(out, l.updates)
	return out
}

func (l *recordingSnapshotListener) reset() {
	l.mu.Lock()
	l.updates = nil
	l.mu.Unlock()
}

// P2-5: Host A's PhaseSyncingSeq suppression MUST NOT swallow Host B's updates or
// any general/local-RPC OnPoolUpdated notification.
func TestP2_5_HostScopedSuppressionNeverSwallowsOtherHostOrGeneralUpdates(t *testing.T) {
	c := newSnapshotCoalescer(25 * time.Millisecond)
	defer c.Close()

	listener := &recordingSnapshotListener{}
	c.SetListener(listener)

	// 1. Host A suppresses its next syncing_seq progress tick.
	c.SuppressNextPoolUpdateForHost("host-a")

	// Before Host A's PoolUpdatePhase arrives, a general/local RPC update fires -> MUST NOT be swallowed!
	c.OnPoolUpdatedForSource("", client.PoolUpdateGeneral)

	deadline := time.Now().Add(500 * time.Millisecond)
	for len(listener.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	gotGeneral := listener.snapshot()
	if len(gotGeneral) != 1 || !gotGeneral[0].immediate {
		t.Fatalf("expected general/RPC update to fire immediately despite host-a suppression, got %+v", gotGeneral)
	}

	// Host B's phase update fires while host-a suppression is STILL armed -> MUST NOT be swallowed!
	listener.reset()
	c.OnPoolUpdatedForSource("host-b", client.PoolUpdatePhase)
	deadline = time.Now().Add(500 * time.Millisecond)
	for len(listener.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	gotHostB := listener.snapshot()
	if len(gotHostB) != 1 || !gotHostB[0].immediate {
		t.Fatalf("expected host-b phase update to fire immediately despite host-a suppression, got %+v", gotHostB)
	}

	// Finally Host A's own PoolUpdatePhase arrives -> cleanly suppressed (0 notifications).
	listener.reset()
	c.OnPoolUpdatedForSource("host-a", client.PoolUpdatePhase)
	time.Sleep(50 * time.Millisecond)
	if gotHostA := listener.snapshot(); len(gotHostA) != 0 {
		t.Fatalf("expected host-a syncing_seq PoolUpdatePhase to be suppressed, got %+v", gotHostA)
	}

	// 2. Host A's coalesced streaming delta batch MUST NOT swallow Host B's PoolUpdateEvent or general update.
	listener.reset()
	c.OnEventForHost("host-a", protocol.EventMessageDelta)
	c.OnPoolUpdatedForSource("host-b", client.PoolUpdateEvent)

	deadline = time.Now().Add(500 * time.Millisecond)
	for len(listener.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	gotCrossEvent := listener.snapshot()
	if len(gotCrossEvent) == 0 || !gotCrossEvent[0].immediate {
		t.Fatalf("expected host-b untagged event batch to flush immediately without being swallowed by host-a delta batch, got %+v", gotCrossEvent)
	}

	// 3. Bridge handlePoolPhase integration: repeated PhaseSyncingSeq ticks on host-a
	// arm suppression ONLY for host-a, leaving host-b and local Bridge mutations unaffected.
	b := NewBridge(nil)
	defer b.Close()
	bListener := &recordingSnapshotListener{}
	b.SetSnapshotListener(bListener)

	// Transition host-a into PhaseSyncingSeq (fires initial phase-change flush),
	// then send a second PhaseSyncingSeq progress tick (arms suppression for host-a).
	b.handlePoolPhase(client.HostState{
		Host:          protocol.HostInfo{ID: "host-a", Mode: protocol.TransportLocal},
		Phase:         client.PhaseSyncingSeq,
		SyncLocalSeq:  10,
		SyncTargetSeq: 100,
	})
	b.coalescer.OnPoolUpdatedForSource("host-a", client.PoolUpdatePhase)
	deadline = time.Now().Add(500 * time.Millisecond)
	for len(bListener.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	bListener.reset()

	// Progress tick on host-a arms suppressPhaseHosts["host-a"] without notifying yet.
	b.handlePoolPhase(client.HostState{
		Host:          protocol.HostInfo{ID: "host-a", Mode: protocol.TransportLocal},
		Phase:         client.PhaseSyncingSeq,
		SyncLocalSeq:  50,
		SyncTargetSeq: 100,
	})

	// Concurrently register host-b via Bridge (triggers PoolUpdateGeneral).
	if err := b.AddLocalOrSSHHostJSON(`{"id":"host-b","name":"box-b","mode":"local","address":"http://127.0.0.1:9"}`, "tok-b"); err != nil {
		t.Fatalf("AddLocalOrSSHHostJSON(host-b): %v", err)
	}
	deadline = time.Now().Add(500 * time.Millisecond)
	for len(bListener.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := bListener.snapshot(); len(got) == 0 || !got[0].immediate {
		t.Fatalf("expected host-b AddHost update to flush immediately while host-a syncing_seq suppression is armed, got %+v", got)
	}

	// Completing host-a's phase subscriber notification is still cleanly suppressed.
	bListener.reset()
	b.coalescer.OnPoolUpdatedForSource("host-a", client.PoolUpdatePhase)
	time.Sleep(80 * time.Millisecond)
	if got := bListener.snapshot(); len(got) != 0 {
		t.Fatalf("expected host-a progress tick PoolUpdatePhase to remain suppressed, got %+v", got)
	}
}

func TestCompletionBurstEventsCoalesceIntoSingleSnapshotWhileApprovalsStayImmediate(t *testing.T) {
	c := newSnapshotCoalescer(35 * time.Millisecond)
	defer c.Close()

	listener := &recordingSnapshotListener{}
	c.SetListener(listener)

	// Simulate the 4-event completion burst emitted by daemon orchestrator within a few ms.
	c.OnEventForHost("host-1", protocol.EventMessageCompleted)
	c.OnEventForHost("host-1", protocol.EventTurnCompleted)
	c.OnEventForHost("host-1", protocol.EventSessionUpdated)
	c.OnEventForHost("host-1", protocol.EventDiffUpdated)

	deadline := time.Now().Add(500 * time.Millisecond)
	for len(listener.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(70 * time.Millisecond)

	got := listener.snapshot()
	if len(got) != 1 || got[0].immediate {
		t.Fatalf("expected 4 completion-burst events to coalesce into 1 non-immediate snapshot update, got %+v", got)
	}

	// Critical approval requests must still cancel the pending timer and flush immediately.
	listener.reset()
	c.OnEventForHost("host-1", protocol.EventTurnCompleted)
	c.OnEventForHost("host-1", protocol.EventApprovalRequested)

	deadline = time.Now().Add(500 * time.Millisecond)
	for len(listener.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	gotCrit := listener.snapshot()
	if len(gotCrit) != 1 || !gotCrit[0].immediate {
		t.Fatalf("expected approval.requested to flush immediately, got %+v", gotCrit)
	}
}
