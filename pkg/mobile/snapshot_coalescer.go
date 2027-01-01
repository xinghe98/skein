package mobile

import (
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

const snapshotCoalesceWindow = 50 * time.Millisecond

const (
	coalescerBatchNone uint8 = iota
	coalescerBatchCoalesced
	coalescerBatchImmediate
)

// SnapshotListener receives dual-speed StateSnapshot invalidation signals pushed
// from Go to native mobile runtimes (Kotlin / Swift).
//
// High-frequency streaming and progress events (`message.delta`, `thought.delta`,
// `tool.updated`, `tool.started`, `worklog.entry`, `plan.updated`, `commands.updated`)
// are coalesced on a 50ms trailing-edge window (`immediate == false`). Critical state
// transitions (approvals, turn lifecycle, session errors/deletes, connection phase
// changes, and non-event projection updates such as `harnesses.updated` or RPC
// hydration) cancel any pending timer and deliver asynchronously immediately
// (`immediate == true`).
type SnapshotListener interface {
	OnSnapshotUpdated(revision int64, immediate bool)
}

// SetSnapshotListener installs or clears an optional dual-speed SnapshotListener on Bridge.
func (b *Bridge) SetSnapshotListener(listener SnapshotListener) {
	defer recoverSilent("Bridge.SetSnapshotListener")
	b.coalescer.SetListener(listener)
}

type snapshotCoalescer struct {
	mu                  sync.Mutex
	listener            SnapshotListener
	eventBatchHosts     map[string]uint8
	phaseImmediateHosts map[string]int
	suppressPhaseHosts  map[string]int
	pendingCoalesced    bool
	pendingImmediate    bool
	revision            int64
	closed              bool

	window    time.Duration
	wakeCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once
}

func newSnapshotCoalescer(window time.Duration) *snapshotCoalescer {
	if window <= 0 {
		window = snapshotCoalesceWindow
	}
	c := &snapshotCoalescer{
		eventBatchHosts:     make(map[string]uint8),
		phaseImmediateHosts: make(map[string]int),
		suppressPhaseHosts:  make(map[string]int),
		window:              window,
		wakeCh:              make(chan struct{}, 1),
		doneCh:              make(chan struct{}),
	}
	go c.run()
	return c
}

func (c *snapshotCoalescer) SetListener(listener SnapshotListener) {
	c.mu.Lock()
	c.listener = listener
	c.mu.Unlock()
}

func (c *snapshotCoalescer) OnEvent(typ protocol.EventType) {
	c.OnEventForHost("", typ)
}

func (c *snapshotCoalescer) OnEventForHost(hostID string, typ protocol.EventType) {
	if isCoalescedEventType(typ) {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return
		}
		if c.eventBatchHosts[hostID] != coalescerBatchImmediate {
			c.eventBatchHosts[hostID] = coalescerBatchCoalesced
		}
		c.pendingCoalesced = true
		c.mu.Unlock()
		c.wake()
		return
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.eventBatchHosts[hostID] = coalescerBatchImmediate
	c.pendingImmediate = true
	c.mu.Unlock()
	c.wake()
}

func (c *snapshotCoalescer) OnPhaseChange() {
	c.OnPhaseChangeForHost("")
}

func (c *snapshotCoalescer) OnPhaseChangeForHost(hostID string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	delete(c.suppressPhaseHosts, hostID)
	c.phaseImmediateHosts[hostID]++
	c.pendingImmediate = true
	c.mu.Unlock()
	c.wake()
}

// SuppressNextPoolUpdate marks the immediately following phase-scoped pool update
// notification as non-flushing (used for repeated syncing_seq progress ticks whose
// counts already flow over SyncProgressListener).
func (c *snapshotCoalescer) SuppressNextPoolUpdate() {
	c.SuppressNextPoolUpdateForHost("")
}

// SuppressNextPoolUpdateForHost scopes suppression strictly to the next
// PoolUpdatePhase notification from hostID so concurrent updates from other hosts
// or local RPC mutations are never swallowed.
func (c *snapshotCoalescer) SuppressNextPoolUpdateForHost(hostID string) {
	c.mu.Lock()
	if !c.closed {
		c.suppressPhaseHosts[hostID]++
	}
	c.mu.Unlock()
}

// ClearHost removes any host-scoped coalescer markers when a host is removed.
func (c *snapshotCoalescer) ClearHost(hostID string) {
	c.mu.Lock()
	delete(c.eventBatchHosts, hostID)
	delete(c.phaseImmediateHosts, hostID)
	delete(c.suppressPhaseHosts, hostID)
	c.mu.Unlock()
}

// OnPoolUpdated handles legacy untagged Pool.Subscribe() callbacks.
func (c *snapshotCoalescer) OnPoolUpdated() {
	c.OnPoolUpdatedForSource("", client.PoolUpdateGeneral)
}

// OnPoolUpdatedForSource handles Pool.SubscribeWithSource() callbacks. Phase-change
// suppression and event-batch deduplication are strictly scoped to matching
// (hostID, source) pairs so Host A's syncing_seq progress tick can never swallow
// Host B's phase/event notifications or any local RPC snapshot update.
func (c *snapshotCoalescer) OnPoolUpdatedForSource(hostID string, source client.PoolUpdateSource) {
	defer recoverSilent("snapshotCoalescer.OnPoolUpdated")
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	switch source {
	case client.PoolUpdatePhase:
		if n := c.suppressPhaseHosts[hostID]; n > 0 {
			if n == 1 {
				delete(c.suppressPhaseHosts, hostID)
			} else {
				c.suppressPhaseHosts[hostID] = n - 1
			}
			c.mu.Unlock()
			return
		}
		if n := c.phaseImmediateHosts[hostID]; n > 0 {
			if n == 1 {
				delete(c.phaseImmediateHosts, hostID)
			} else {
				c.phaseImmediateHosts[hostID] = n - 1
			}
			c.mu.Unlock()
			return
		}
	case client.PoolUpdateEvent:
		if c.eventBatchHosts[hostID] != coalescerBatchNone {
			delete(c.eventBatchHosts, hostID)
			c.mu.Unlock()
			return
		}
	case client.PoolUpdateHydration:
		c.pendingCoalesced = true
		c.mu.Unlock()
		c.wake()
		return
	default:
		// Legacy untagged OnPoolUpdated() callers pass hostID="" and PoolUpdateGeneral.
		if hostID == "" {
			if n := c.suppressPhaseHosts[""]; n > 0 {
				if n == 1 {
					delete(c.suppressPhaseHosts, "")
				} else {
					c.suppressPhaseHosts[""] = n - 1
				}
				c.mu.Unlock()
				return
			}
			if n := c.phaseImmediateHosts[""]; n > 0 {
				if n == 1 {
					delete(c.phaseImmediateHosts, "")
				} else {
					c.phaseImmediateHosts[""] = n - 1
				}
				c.mu.Unlock()
				return
			}
			if c.eventBatchHosts[""] != coalescerBatchNone {
				delete(c.eventBatchHosts, "")
				c.mu.Unlock()
				return
			}
		}
	}
	c.pendingImmediate = true
	c.mu.Unlock()
	c.wake()
}

func (c *snapshotCoalescer) Close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.listener = nil
		c.pendingCoalesced = false
		c.pendingImmediate = false
		c.mu.Unlock()
		c.wake()
		<-c.doneCh
	})
}

func (c *snapshotCoalescer) wake() {
	select {
	case c.wakeCh <- struct{}{}:
	default:
	}
}

func (c *snapshotCoalescer) run() {
	defer close(c.doneCh)
	defer recoverSilent("snapshotCoalescer.run")

	var timer *time.Timer
	var timerC <-chan time.Time

	stopTimer := func() {
		if timer != nil {
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer = nil
			timerC = nil
		}
	}
	defer stopTimer()

	for {
		select {
		case <-c.wakeCh:
			c.mu.Lock()
			if c.closed {
				c.mu.Unlock()
				return
			}
			if c.pendingImmediate {
				c.pendingImmediate = false
				c.pendingCoalesced = false
				c.revision++
				rev := c.revision
				l := c.listener
				c.mu.Unlock()

				stopTimer()
				notifySnapshotListener(l, rev, true)
				continue
			}
			if c.pendingCoalesced && timer == nil {
				timer = time.NewTimer(c.window)
				timerC = timer.C
			}
			c.mu.Unlock()

		case <-timerC:
			timer = nil
			timerC = nil

			c.mu.Lock()
			if c.closed {
				c.mu.Unlock()
				return
			}
			if c.pendingImmediate {
				c.pendingImmediate = false
				c.pendingCoalesced = false
				c.revision++
				rev := c.revision
				l := c.listener
				c.mu.Unlock()

				notifySnapshotListener(l, rev, true)
				continue
			}
			if !c.pendingCoalesced {
				c.mu.Unlock()
				continue
			}
			c.pendingCoalesced = false
			c.revision++
			rev := c.revision
			l := c.listener
			c.mu.Unlock()

			notifySnapshotListener(l, rev, false)
		}
	}
}

func notifySnapshotListener(l SnapshotListener, rev int64, immediate bool) {
	if l == nil {
		return
	}
	defer recoverSilent("SnapshotListener.OnSnapshotUpdated")
	l.OnSnapshotUpdated(rev, immediate)
}

func isCoalescedEventType(typ protocol.EventType) bool {
	switch typ {
	case protocol.EventMessageDelta,
		protocol.EventThoughtDelta,
		protocol.EventToolCallUpdated,
		protocol.EventToolCallStarted,
		protocol.EventWorkLogEntry,
		protocol.EventPlanUpdated,
		protocol.EventCommandsUpdated,
		// Coalesce turn/session completion bursts (message.completed -> turn.completed ->
		// session.updated -> diff.updated arrive back-to-back within a few ms) into a
		// single 50ms trailing snapshot instead of 4-5 consecutive full JSON transfers.
		protocol.EventMessageCompleted,
		protocol.EventTurnCompleted,
		protocol.EventSessionUpdated,
		protocol.EventSessionBackgroundUpdated,
		protocol.EventDiffUpdated:
		return true
	default:
		return false
	}
}
