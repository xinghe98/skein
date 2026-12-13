package daemon

import (
	"sync"
	"sync/atomic"

	"github.com/xinghe98/skein/pkg/protocol"
)

const defaultSubscriberBuffer = 4096

// Subscription represents a bounded, backpressure-safe event stream for a single client.
type Subscription struct {
	id      uint64
	ch      chan protocol.EventEnvelope
	filter  map[string]struct{}
	dropped atomic.Uint64
}

// ID returns the unique subscriber identifier.
func (s *Subscription) ID() uint64 { return s.id }

// Events returns the read-only channel of canonical events.
func (s *Subscription) Events() <-chan protocol.EventEnvelope { return s.ch }

// Dropped returns how many events were shed due to subscriber backpressure.
func (s *Subscription) Dropped() uint64 { return s.dropped.Load() }

// EventHub fans out canonical EventEnvelope frames to subscribed client connections
// without ever allowing a slow or stalled client to block orchestration or sibling clients.
type EventHub struct {
	bufSize int
	nextID  atomic.Uint64

	mu   sync.RWMutex
	subs map[uint64]*Subscription
}

// NewEventHub creates an EventHub with a bounded per-subscriber buffer (default 4096).
func NewEventHub(bufferSize int) *EventHub {
	if bufferSize <= 0 {
		bufferSize = defaultSubscriberBuffer
	}
	return &EventHub{
		bufSize: bufferSize,
		subs:    make(map[uint64]*Subscription),
	}
}

// BufferSize returns the configured per-subscriber event channel capacity.
func (h *EventHub) BufferSize() int { return h.bufSize }

// Subscribe registers a new subscriber optionally filtered to sessionIDs (empty = all sessions)
// and returns the Subscription along with an idempotent unsubscribe closure.
func (h *EventHub) Subscribe(sessionIDs []string) (*Subscription, func()) {
	id := h.nextID.Add(1)
	sub := &Subscription{
		id:     id,
		ch:     make(chan protocol.EventEnvelope, h.bufSize),
		filter: buildSessionFilter(sessionIDs),
	}

	h.mu.Lock()
	h.subs[id] = sub
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			if existing, ok := h.subs[id]; ok {
				delete(h.subs, id)
				close(existing.ch)
			}
			h.mu.Unlock()
		})
	}
	return sub, cancel
}

// UpdateFilter updates the session filter of an active subscriber in place.
func (h *EventHub) UpdateFilter(subID uint64, sessionIDs []string) {
	filter := buildSessionFilter(sessionIDs)
	h.mu.Lock()
	if sub, ok := h.subs[subID]; ok {
		sub.filter = filter
	}
	h.mu.Unlock()
}

// Publish fans out env to all matching subscribers non-blockingly.
func (h *EventHub) Publish(env protocol.EventEnvelope) {
	h.mu.RLock()
	for _, sub := range h.subs {
		if len(sub.filter) > 0 {
			if _, ok := sub.filter[env.SessionID]; !ok {
				continue
			}
		}
		select {
		case sub.ch <- env:
		default:
			sub.dropped.Add(1)
		}
	}
	h.mu.RUnlock()
}

func buildSessionFilter(sessionIDs []string) map[string]struct{} {
	if len(sessionIDs) == 0 {
		return nil
	}
	m := make(map[string]struct{}, len(sessionIDs))
	for _, id := range sessionIDs {
		if id != "" {
			m[id] = struct{}{}
		}
	}
	if len(m) == 0 {
		return nil
	}
	return m
}
