package daemon

import (
	"context"
	"time"

	"github.com/xinghe98/skein/internal/transport"
)

// LiveSessionCountForTest returns the number of live sessions tracked by o.
func (o *Orchestrator) LiveSessionCountForTest() int {
	o.liveMu.RLock()
	defer o.liveMu.RUnlock()
	return len(o.live)
}

// SessionStateForTest returns the live-session presence and active turn / pending steer flags.
func (o *Orchestrator) SessionStateForTest(sessionID string) (live, hasActiveTurn, hasPendingSteer bool) {
	o.liveMu.RLock()
	ls, ok := o.live[sessionID]
	o.liveMu.RUnlock()
	if !ok {
		return false, false, false
	}
	ls.mu.Lock()
	hasActiveTurn = ls.activeTurn != nil
	hasPendingSteer = len(ls.pendingSteers) > 0
	ls.mu.Unlock()
	return true, hasActiveTurn, hasPendingSteer
}

// ApprovalEntryStateForTest inspects internal approvalEntry flags for regression verification.
func (q *ApprovalQueue) ApprovalEntryStateForTest(approvalID string) (exists, resolving, resolved, expired, reqLogged, resLogged bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, ok := q.entries[approvalID]
	if !ok {
		return false, false, false, false, false, false
	}
	return true, entry.resolving, entry.resolved, entry.expired, entry.reqLogged, entry.resLogged
}

// SetBeforeResolveAppendForTest installs a deterministic test hook invoked inside Resolve
// right before calling store.AppendEvent (after setting entry.resolving = true).
func (q *ApprovalQueue) SetBeforeResolveAppendForTest(fn func()) {
	q.testBeforeResolveAppend = fn
}

// SetDaemonHeartbeatIntervalForTest overrides defaultDaemonHeartbeatInterval and returns a restore func.
func SetDaemonHeartbeatIntervalForTest(d time.Duration) func() {
	prev := defaultDaemonHeartbeatInterval
	defaultDaemonHeartbeatInterval = d
	return func() {
		defaultDaemonHeartbeatInterval = prev
	}
}

// ServeRPCStreamForTest serves an arbitrary transport.Stream as an authenticated admin connection.
func (s *Server) ServeRPCStreamForTest(ctx context.Context, stream transport.Stream) {
	s.serveRPCStream(ctx, stream, authPrincipal{role: authRoleAdmin})
}

// SetExePathFnForTest overrides the executable lookup used by PeerAuthManager.BuildSessionEnv.
func (m *PeerAuthManager) SetExePathFnForTest(fn func() (string, error)) {
	m.setExePathFn(fn)
}

// SetLastProbedAtForTest overrides Orchestrator's probe cache timestamp for deterministic TTL tests.
func (o *Orchestrator) SetLastProbedAtForTest(ts time.Time) {
	o.probeMu.Lock()
	o.lastProbedAt = ts
	o.probeMu.Unlock()
}
