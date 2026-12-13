package mobile

import (
	"sync"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const snapshotCoalesceWindow = 50 * time.Millisecond

// SnapshotListener receives dual-speed StateSnapshot invalidation signals pushed
// from Go to native mobile runtimes (Kotlin / Swift).
//
// High-frequency streaming events (`message.delta`, `thought.delta`, `tool.updated`)
// are coalesced on a 50ms trailing-edge window (`immediate == false`). Critical state
// transitions (approvals, turn lifecycle, session updates, diffs, plans, commands,
// peer events, connection phase changes, and non-event projection updates such as
// `harnesses.updated` or RPC hydration) cancel any pending timer and deliver
// asynchronously immediately (`immediate == true`).
type SnapshotListener interface {
	OnSnapshotUpdated(revision int64, immediate bool)
}

// SetSnapshotListener installs or clears an optional dual-speed SnapshotListener on Bridge.
func (b *Bridge) SetSnapshotListener(listener SnapshotListener) {
	defer recoverSilent("Bridge.SetSnapshotListener")
	b.coalescer.SetListener(listener)
}

type snapshotCoalescer struct {
	mu                     sync.Mutex
	listener               SnapshotListener
	coalescedBatch         bool
	immediateBatch         bool
	suppressNextPoolUpdate bool
	pendingCoalesced       bool
	pendingImmediate       bool
	revision               int64
	closed                 bool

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
		window: window,
		wakeCh: make(chan struct{}, 1),
		doneCh: make(chan struct{}),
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
	if isCoalescedEventType(typ) {
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return
		}
		c.coalescedBatch = true
		c.suppressNextPoolUpdate = false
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
	c.coalescedBatch = false
	c.immediateBatch = true
	c.suppressNextPoolUpdate = false
	c.pendingImmediate = true
	c.mu.Unlock()
	c.wake()
}

func (c *snapshotCoalescer) OnPhaseChange() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.coalescedBatch = false
	c.immediateBatch = true
	c.suppressNextPoolUpdate = false
	c.pendingImmediate = true
	c.mu.Unlock()
	c.wake()
}

// SuppressNextPoolUpdate marks the immediately following OnPoolUpdated notification
// from the same emitPhaseAndSubscribers batch as non-flushing (used for repeated
// syncing_seq progress ticks whose counts already flow over SyncProgressListener).
func (c *snapshotCoalescer) SuppressNextPoolUpdate() {
	c.mu.Lock()
	if !c.closed {
		c.suppressNextPoolUpdate = true
	}
	c.mu.Unlock()
}

// OnPoolUpdated handles Pool.Subscribe() callbacks. When immediately preceded by
// OnEvent or OnPhaseChange for the same projection batch, it preserves that batch's
// coalesced vs immediate classification instead of duplicating or prematurely
// escalating streaming deltas. Non-OnEvent updates (e.g. harnesses.updated, RPC
// hydration, optimistic turn insertion) flush immediately.
func (c *snapshotCoalescer) OnPoolUpdated() {
	defer recoverSilent("snapshotCoalescer.OnPoolUpdated")
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	if c.suppressNextPoolUpdate {
		c.suppressNextPoolUpdate = false
		c.mu.Unlock()
		return
	}
	if c.immediateBatch {
		c.immediateBatch = false
		c.coalescedBatch = false
		c.mu.Unlock()
		return
	}
	if c.coalescedBatch {
		c.coalescedBatch = false
		c.mu.Unlock()
		return
	}
	c.pendingImmediate = true
	c.mu.Unlock()
	c.wake()
}

func (c *snapshotCoalescer) Close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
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
		protocol.EventToolCallUpdated:
		return true
	default:
		return false
	}
}
