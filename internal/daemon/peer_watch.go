package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultPeerWakeLeaseTTL   = 60 * time.Minute
	defaultPeerWatchTTL       = 30 * time.Minute
	maxPeerWatchTTL           = 2 * time.Hour
	maxActiveWatchesPerCaller = 8
	maxPeerWatchNoteBytes     = 600
	maxSubagentNotifyReply    = 1400
)

type peerWakeLease struct {
	replyToMsgID string
	expiresAt    time.Time
}

type peerWatchEntry struct {
	id        string
	coord     *PeerCoordinator
	projectID string
	callerID  string
	targetID  string
	replyToID string
	until     string
	note      string
	nextHop   int
	startedAt time.Time
	expiresAt time.Time

	sub       *Subscription
	subCancel func()
	stopCh    chan struct{}
	stopOnce  sync.Once
}

func (w *peerWatchEntry) cancel() {
	if w == nil {
		return
	}
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
}

// --- Scoped One-Shot Wake Leases (Collaboration Handoff / Reply Authorization) ---

func (c *PeerCoordinator) grantWakeLease(fromSessionID, toSessionID, replyToMsgID string, ttl time.Duration) {
	fromSessionID = strings.TrimSpace(fromSessionID)
	toSessionID = strings.TrimSpace(toSessionID)
	if c == nil || fromSessionID == "" || toSessionID == "" || fromSessionID == toSessionID {
		return
	}
	if ttl <= 0 {
		ttl = defaultPeerWakeLeaseTTL
	}
	exp := c.now().Add(ttl)
	pair := peerWakePair{fromSessionID: fromSessionID, toSessionID: toSessionID}
	c.mu.Lock()
	if c.wakeLeases == nil {
		c.wakeLeases = make(map[peerWakePair]peerWakeLease)
	}
	if existing, ok := c.wakeLeases[pair]; ok && existing.expiresAt.After(exp) {
		exp = existing.expiresAt
	}
	c.wakeLeases[pair] = peerWakeLease{
		replyToMsgID: strings.TrimSpace(replyToMsgID),
		expiresAt:    exp,
	}
	c.mu.Unlock()
}

func (c *PeerCoordinator) hasActiveWakeLease(
	fromSessionID string,
	toSessionID string,
	replyToID string,
	kind protocol.PeerMessageKind,
) bool {
	if c == nil {
		return false
	}
	fromSessionID = strings.TrimSpace(fromSessionID)
	toSessionID = strings.TrimSpace(toSessionID)
	if fromSessionID == "" || toSessionID == "" || fromSessionID == toSessionID {
		return false
	}
	// Only reply/handoff/info/answer collaboration completions may wake a leased idle peer.
	if strings.TrimSpace(replyToID) == "" {
		switch kind {
		case protocol.PeerMsgAnswer, protocol.PeerMsgHandoff, protocol.PeerMsgInfo:
		default:
			return false
		}
	}
	now := c.now()
	pair := peerWakePair{fromSessionID: fromSessionID, toSessionID: toSessionID}
	c.mu.Lock()
	lease, ok := c.wakeLeases[pair]
	if ok && now.After(lease.expiresAt) {
		delete(c.wakeLeases, pair)
		ok = false
	}
	c.mu.Unlock()
	return ok
}

func (c *PeerCoordinator) consumeWakeLease(fromSessionID, toSessionID string) bool {
	if c == nil {
		return false
	}
	fromSessionID = strings.TrimSpace(fromSessionID)
	toSessionID = strings.TrimSpace(toSessionID)
	if fromSessionID == "" || toSessionID == "" {
		return false
	}
	now := c.now()
	pair := peerWakePair{fromSessionID: fromSessionID, toSessionID: toSessionID}
	c.mu.Lock()
	lease, ok := c.wakeLeases[pair]
	if ok {
		delete(c.wakeLeases, pair)
		if now.After(lease.expiresAt) {
			ok = false
		}
	}
	c.mu.Unlock()
	return ok
}

// --- Explicit Async Peer Watch (`peer.watch`) ---

// WatchPeer registers (or cancels) a one-shot, zero-polling EventHub watcher that wakes
// CallerSessionID automatically when TargetSessionID finishes its turn or sends a matching reply.
func (c *PeerCoordinator) WatchPeer(
	ctx context.Context,
	caller PeerCaller,
	params protocol.PeerWatchParams,
) (protocol.PeerWatchResult, error) {
	var (
		callerSessionID string
		callerProjectID string
	)
	if !caller.IsAdmin {
		callerSessionID = strings.TrimSpace(caller.SessionID)
		callerProjectID = strings.TrimSpace(caller.ProjectID)
		if callerSessionID == "" || callerProjectID == "" {
			return protocol.PeerWatchResult{}, protocol.NewPeerScopeDeniedError(
				"peer caller session and project scope are required",
				nil,
			)
		}
	} else {
		callerSessionID = strings.TrimSpace(params.CallerSessionID)
		if callerSessionID == "" {
			return protocol.PeerWatchResult{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"caller_session_id is required",
				nil,
			)
		}
		if s, err := c.store.GetSession(ctx, callerSessionID); err == nil {
			callerProjectID = s.ProjectID
		} else {
			return protocol.PeerWatchResult{}, err
		}
	}

	targetID := strings.TrimSpace(params.TargetSessionID)
	replyToID := strings.TrimSpace(params.ReplyToID)

	if params.Cancel {
		n := c.cancelPeerWatches(callerSessionID, targetID, replyToID)
		return protocol.PeerWatchResult{
			CallerSessionID: callerSessionID,
			TargetSessionID: targetID,
			ReplyToID:       replyToID,
			Cancelled:       true,
			CancelledCount:  n,
		}, nil
	}

	if targetID == "" && replyToID == "" {
		return protocol.PeerWatchResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"target_session_id or reply_to_id is required",
			nil,
		)
	}
	if targetID != "" && targetID == callerSessionID {
		return protocol.PeerWatchResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"cannot watch your own session",
			map[string]any{"session_id": callerSessionID},
		)
	}

	if targetID != "" {
		targetSess, err := c.store.GetSession(ctx, targetID)
		if err != nil {
			return protocol.PeerWatchResult{}, err
		}
		if callerProjectID != "" && targetSess.ProjectID != callerProjectID {
			return protocol.PeerWatchResult{}, protocol.NewPeerScopeDeniedError(
				"cannot watch peer session across projects",
				map[string]any{
					"caller_project_id": callerProjectID,
					"target_project_id": targetSess.ProjectID,
					"target_session_id": targetID,
				},
			)
		}
		if callerProjectID == "" {
			callerProjectID = targetSess.ProjectID
		}
	}

	policy, _, err := c.EffectivePolicy(ctx, callerProjectID)
	if err != nil {
		return protocol.PeerWatchResult{}, err
	}
	if !caller.IsAdmin && (policy.Policy == protocol.PeerPolicyOff || policy.Policy == protocol.PeerPolicyAmbientRead) {
		return protocol.PeerWatchResult{}, protocol.NewPeerDisabledError(
			fmt.Sprintf("peer watch is disabled under %s policy", policy.Policy),
			map[string]any{"project_id": callerProjectID, "policy": string(policy.Policy)},
		)
	}

	callerHop := 0
	if c.orch != nil {
		callerHop = c.orch.ActiveTurnHopDepth(callerSessionID)
	}
	nextHop := callerHop + 1
	if nextHop > policy.MaxHopDepth {
		return protocol.PeerWatchResult{}, protocol.NewPeerHopLimitError(policy.MaxHopDepth, nextHop)
	}

	until := strings.ToLower(strings.TrimSpace(params.Until))
	if until == "" {
		if replyToID != "" {
			until = "reply"
		} else {
			until = "idle"
		}
	}
	switch until {
	case "idle", "reply", "waiting_approval", "turn_completed", "any":
	default:
		return protocol.PeerWatchResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid peer.watch until condition %q", params.Until),
			map[string]any{"until": params.Until},
		)
	}

	ttl := defaultPeerWatchTTL
	if params.TimeoutMS > 0 {
		ttl = time.Duration(params.TimeoutMS) * time.Millisecond
		if ttl > maxPeerWatchTTL {
			ttl = maxPeerWatchTTL
		}
	}
	note := strings.TrimSpace(params.Note)
	if len(note) > maxPeerWatchNoteBytes {
		note = truncateUTF8Bytes(note, maxPeerWatchNoteBytes)
	}

	// Subscribe to EventHub BEFORE checking initial state so fast completions are never missed.
	sub, cancelSub := c.hub.Subscribe(nil)

	// Check already-persisted matching reply.
	if replyToID != "" && (until == "reply" || until == "any") {
		if replies, rErr := c.store.ListPeerMessages(ctx, store.PeerMessageFilter{
			ProjectID: callerProjectID,
			ReplyToID: replyToID,
			Limit:     10,
		}); rErr == nil {
			for i := range replies {
				m := replies[i]
				if targetID != "" && m.FromSessionID != targetID {
					continue
				}
				if m.ToSessionID != "" && m.ToSessionID != callerSessionID {
					continue
				}
				cancelSub()
				wRes := protocol.PeerWaitResult{
					Matched: true,
					Reason:  "reply",
					Reply:   &m,
				}
				return protocol.PeerWatchResult{
					CallerSessionID: callerSessionID,
					TargetSessionID: targetID,
					ReplyToID:       replyToID,
					Until:           until,
					AlreadyMatched:  true,
					Wait:            &wRes,
				}, nil
			}
		}
	}

	// Check if target is already in a matched terminal/waiting state.
	if targetID != "" && (until == "idle" || until == "waiting_approval" || until == "any") {
		if c.presence != nil {
			c.presence.Sync(ctx)
		}
		running := c.orch != nil && c.orch.IsSessionRunning(targetID)
		pres := c.snapshotSessionPresence(ctx, targetID, "")
		if pres.Status == protocol.SessionWaitingApproval {
			cancelSub()
			wRes := protocol.PeerWaitResult{
				Matched:  true,
				Reason:   string(protocol.SessionWaitingApproval),
				Presence: &pres,
			}
			return protocol.PeerWatchResult{
				CallerSessionID: callerSessionID,
				TargetSessionID: targetID,
				ReplyToID:       replyToID,
				Until:           until,
				AlreadyMatched:  true,
				Wait:            &wRes,
			}, nil
		}
		if (until == "idle" || until == "any") && !running && (pres.Status == protocol.SessionIdle || pres.Status == protocol.SessionStopped) {
			cancelSub()
			wRes := protocol.PeerWaitResult{
				Matched:  true,
				Reason:   string(pres.Status),
				Presence: &pres,
			}
			c.enrichWaitResult(ctx, targetID, &wRes)
			return protocol.PeerWatchResult{
				CallerSessionID: callerSessionID,
				TargetSessionID: targetID,
				ReplyToID:       replyToID,
				Until:           until,
				AlreadyMatched:  true,
				Wait:            &wRes,
			}, nil
		}
	}

	watchID, idErr := randomPrefixedID("pwatch_")
	if idErr != nil {
		cancelSub()
		return protocol.PeerWatchResult{}, idErr
	}
	startedAt := c.now()
	expiresAt := startedAt.Add(ttl)

	entry := &peerWatchEntry{
		id:        watchID,
		coord:     c,
		projectID: callerProjectID,
		callerID:  callerSessionID,
		targetID:  targetID,
		replyToID: replyToID,
		until:     until,
		note:      note,
		nextHop:   nextHop,
		startedAt: startedAt,
		expiresAt: expiresAt,
		sub:       sub,
		subCancel: cancelSub,
		stopCh:    make(chan struct{}),
	}

	var replaced *peerWatchEntry
	c.mu.Lock()
	if c.closing || c.bgCtx.Err() != nil {
		c.mu.Unlock()
		cancelSub()
		return protocol.PeerWatchResult{}, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"peer coordinator is shutting down",
			nil,
		)
	}
	if c.peerWatches == nil {
		c.peerWatches = make(map[string]*peerWatchEntry)
	}
	activeForCaller := 0
	for _, existing := range c.peerWatches {
		if existing.callerID != callerSessionID {
			continue
		}
		if existing.targetID == targetID && existing.until == until && existing.replyToID == replyToID {
			replaced = existing
			delete(c.peerWatches, existing.id)
			continue
		}
		activeForCaller++
	}
	if activeForCaller >= maxActiveWatchesPerCaller {
		c.mu.Unlock()
		cancelSub()
		return protocol.PeerWatchResult{}, protocol.NewPeerRateLimitedError(1, map[string]any{
			"reason":            "max_watches_per_caller",
			"caller_session_id": callerSessionID,
			"limit":             maxActiveWatchesPerCaller,
		})
	}
	c.peerWatches[watchID] = entry
	c.bgWG.Add(1)
	c.mu.Unlock()

	if replaced != nil {
		replaced.cancel()
	}
	c.syncDaemonBackgroundActivities(callerSessionID)

	// Arming a watch on target also authorizes target to send a direct wake/reply to caller.
	if targetID != "" {
		c.grantWakeLease(targetID, callerSessionID, replyToID, ttl)
	}

	go entry.run(ttl)

	return protocol.PeerWatchResult{
		WatchID:         watchID,
		CallerSessionID: callerSessionID,
		TargetSessionID: targetID,
		ReplyToID:       replyToID,
		Until:           until,
		ExpiresAt:       &expiresAt,
	}, nil
}

func (c *PeerCoordinator) unregisterPeerWatch(watchID string, entry *peerWatchEntry) {
	if c == nil {
		return
	}
	callerID := ""
	c.mu.Lock()
	if cur, ok := c.peerWatches[watchID]; ok && (entry == nil || cur == entry) {
		callerID = cur.callerID
		delete(c.peerWatches, watchID)
	}
	c.mu.Unlock()
	if callerID != "" {
		c.syncDaemonBackgroundActivities(callerID)
	}
}

func (c *PeerCoordinator) cancelPeerWatches(callerID, targetID, replyToID string) int {
	if c == nil {
		return 0
	}
	var toCancel []*peerWatchEntry
	affected := make(map[string]struct{})
	c.mu.Lock()
	for id, w := range c.peerWatches {
		if callerID != "" && w.callerID != callerID {
			continue
		}
		if targetID != "" && w.targetID != targetID {
			continue
		}
		if replyToID != "" && w.replyToID != replyToID {
			continue
		}
		toCancel = append(toCancel, w)
		affected[w.callerID] = struct{}{}
		delete(c.peerWatches, id)
	}
	c.mu.Unlock()

	for _, w := range toCancel {
		w.cancel()
	}
	for sid := range affected {
		c.syncDaemonBackgroundActivities(sid)
	}
	return len(toCancel)
}

// cancelWatchesSupersededByDirectWake cancels any active reply/any (or handoff-satisfied idle)
// peer watch on callerID that would otherwise fire a duplicate wake for a message that
// SendPeerMessage is already delivering directly via wake/steer/queue.
func (c *PeerCoordinator) cancelWatchesSupersededByDirectWake(
	callerID string,
	fromSessionID string,
	replyToID string,
	kind protocol.PeerMessageKind,
) {
	if c == nil || callerID == "" || fromSessionID == "" {
		return
	}
	var toCancel []*peerWatchEntry
	c.mu.Lock()
	for id, w := range c.peerWatches {
		if w.callerID != callerID {
			continue
		}
		if w.targetID != "" && w.targetID != fromSessionID {
			continue
		}
		superseded := false
		switch w.until {
		case "reply", "any":
			if w.replyToID != "" {
				superseded = w.replyToID == replyToID
			} else {
				superseded = true
			}
		case "idle":
			if kind == protocol.PeerMsgHandoff {
				superseded = true
			}
		}
		if superseded {
			toCancel = append(toCancel, w)
			delete(c.peerWatches, id)
		}
	}
	c.mu.Unlock()

	for _, w := range toCancel {
		w.cancel()
	}
	if len(toCancel) > 0 {
		c.syncDaemonBackgroundActivities(callerID)
	}
}

// supersedeOrDeferLifecycleWatchForSubagent atomically claims a matched peerWatchEntry
// under c.mu. It returns false if the watch was already cancelled/superseded, or if the
// matched lifecycle transition is owned by an active (or already-settled) subagentWatcher
// that will notify the same parent via <skein_subagent_completed> (carrying over w.note).
func (c *PeerCoordinator) supersedeOrDeferLifecycleWatchForSubagent(
	w *peerWatchEntry,
	env protocol.EventEnvelope,
	res protocol.PeerWaitResult,
) bool {
	if c == nil || w == nil {
		return false
	}
	c.mu.Lock()
	if c.closing || c.bgCtx.Err() != nil {
		c.mu.Unlock()
		return false
	}
	cur, exists := c.peerWatches[w.id]
	if !exists || cur != w {
		c.mu.Unlock()
		return false
	}
	callerID := w.callerID
	delete(c.peerWatches, w.id)

	if res.Reply == nil && w.targetID != "" {
		if env.Type == protocol.EventTurnCompleted && env.TurnID != "" && c.settledSubagentTurns[env.TurnID] == w.callerID {
			c.mu.Unlock()
			c.syncDaemonBackgroundActivities(callerID)
			return false
		}
		if sw := c.subagentWatchers[w.targetID]; sw != nil &&
			sw.parentID == w.callerID &&
			sw.notifyParent &&
			subagentWatcherSettlesOnEvent(sw, env) {
			if w.note != "" && sw.watchNote == "" {
				sw.watchNote = w.note
			}
			c.mu.Unlock()
			c.syncDaemonBackgroundActivities(callerID)
			return false
		}
	}
	c.mu.Unlock()
	c.syncDaemonBackgroundActivities(callerID)
	return true
}

func subagentWatcherSettlesOnEvent(sw *subagentWatcher, env protocol.EventEnvelope) bool {
	if sw == nil {
		return false
	}
	switch env.Type {
	case protocol.EventTurnCompleted:
		if sw.childTurnID != "" && env.TurnID != "" && env.TurnID != sw.childTurnID {
			return false
		}
		return true
	case protocol.EventSessionError:
		var p protocol.SessionErrorPayload
		if json.Unmarshal(env.Payload, &p) == nil && p.Recoverable {
			return false
		}
		return true
	case protocol.EventSessionUpdated:
		var sess protocol.Session
		return json.Unmarshal(env.Payload, &sess) == nil && sess.Status == protocol.SessionStopped
	default:
		return false
	}
}

func (w *peerWatchEntry) run(ttl time.Duration) {
	defer w.coord.bgWG.Done()
	defer w.coord.unregisterPeerWatch(w.id, w)
	defer func() {
		if w.subCancel != nil {
			w.subCancel()
		}
	}()

	timer := time.NewTimer(ttl)
	defer timer.Stop()

	for {
		select {
		case <-w.stopCh:
			return
		case <-w.coord.bgCtx.Done():
			return
		case <-timer.C:
			return
		case env, ok := <-w.sub.Events():
			if !ok {
				return
			}
			res, matched := w.matchEvent(env)
			if !matched {
				continue
			}
			if !w.coord.supersedeOrDeferLifecycleWatchForSubagent(w, env, res) {
				return
			}
			wakeCtx, cancel := context.WithTimeout(w.coord.bgCtx, 10*time.Second)
			if w.targetID != "" && res.Reply == nil {
				w.coord.enrichWaitResult(wakeCtx, w.targetID, &res)
			}
			prompt := formatPeerWatchTriggeredPrompt(w, res)
			w.coord.deliverAsyncWakeToSession(wakeCtx, w.callerID, prompt, w.nextHop)
			cancel()
			return
		}
	}
}

func (w *peerWatchEntry) matchEvent(env protocol.EventEnvelope) (protocol.PeerWaitResult, bool) {
	// 1. Incoming peer message match.
	if env.Type == protocol.EventPeerMessage && (w.until == "reply" || w.until == "any") {
		var p protocol.PeerMessagePayload
		if json.Unmarshal(env.Payload, &p) == nil {
			msg := p.Message
			if w.projectID != "" && msg.ProjectID != w.projectID {
				return protocol.PeerWaitResult{}, false
			}
			if w.targetID != "" && msg.FromSessionID != w.targetID {
				return protocol.PeerWaitResult{}, false
			}
			if w.callerID != "" && msg.ToSessionID != "" && msg.ToSessionID != w.callerID {
				return protocol.PeerWaitResult{}, false
			}
			matched := false
			if w.replyToID != "" {
				matched = msg.ReplyToID == w.replyToID
			} else if w.targetID != "" {
				matched = msg.ToSessionID == w.callerID || msg.ToSessionID == ""
			}
			if matched {
				return protocol.PeerWaitResult{
					Matched: true,
					Reason:  "reply",
					Reply:   &msg,
				}, true
			}
		}
	}

	// 2. Target session lifecycle transition.
	if w.targetID != "" && env.SessionID == w.targetID {
		switch env.Type {
		case protocol.EventTurnCompleted:
			if w.until == "turn_completed" || w.until == "idle" || w.until == "any" {
				reason := "turn_completed"
				if w.until == "idle" {
					reason = string(protocol.SessionIdle)
				}
				return protocol.PeerWaitResult{
					Matched: true,
					Reason:  reason,
				}, true
			}

		case protocol.EventApprovalRequested:
			if w.until == "idle" || w.until == "waiting_approval" || w.until == "any" {
				return protocol.PeerWaitResult{
					Matched: true,
					Reason:  string(protocol.SessionWaitingApproval),
				}, true
			}

		case protocol.EventSessionError:
			if w.until == "idle" || w.until == "any" || w.until == "turn_completed" {
				return protocol.PeerWaitResult{
					Matched: true,
					Reason:  string(protocol.SessionError),
				}, true
			}

		case protocol.EventSessionUpdated:
			if w.until == "idle" || w.until == "any" {
				var updated protocol.Session
				if json.Unmarshal(env.Payload, &updated) == nil && updated.Status == protocol.SessionStopped {
					return protocol.PeerWaitResult{
						Matched: true,
						Reason:  string(protocol.SessionStopped),
					}, true
				}
			}
		}
	}

	return protocol.PeerWaitResult{}, false
}

// --- Async Subagent Parent Completion Callback & Unified Wake Delivery ---

func (c *PeerCoordinator) deliverAsyncWakeToSession(ctx context.Context, sessionID, prompt string, hopDepth int) bool {
	if c == nil || c.orch == nil || c.store == nil {
		return false
	}
	sessionID = strings.TrimSpace(sessionID)
	prompt = strings.TrimSpace(prompt)
	if sessionID == "" || prompt == "" {
		return false
	}
	if ctx == nil || ctx.Err() != nil {
		return false
	}

	sess, err := c.store.GetSession(ctx, sessionID)
	if err != nil || sess.Archived {
		return false
	}
	if c.approvals != nil && c.approvals.HasPending(sessionID) {
		return false
	}
	if sess.Status == protocol.SessionError {
		return false
	}

	if c.orch.IsSessionRunning(sessionID) {
		if _, steerErr := c.orch.SteerPeerTurn(ctx, protocol.SteerTurnParams{
			SessionID:   sessionID,
			Instruction: prompt,
		}, hopDepth); steerErr == nil {
			return true
		}
		if _, qErr := c.orch.QueuePeerTurn(ctx, protocol.QueueTurnParams{
			SessionID: sessionID,
			Prompt:    prompt,
		}, hopDepth); qErr == nil {
			return true
		}
		return false
	}

	if _, startErr := c.orch.StartPeerTurn(ctx, protocol.StartTurnParams{
		SessionID: sessionID,
		Prompt:    prompt,
	}, hopDepth); startErr != nil {
		var rpcErr *protocol.RPCError
		if errors.As(startErr, &rpcErr) && rpcErr.ErrorCode == protocol.ErrSessionBusy {
			if _, steerErr := c.orch.SteerPeerTurn(ctx, protocol.SteerTurnParams{
				SessionID:   sessionID,
				Instruction: prompt,
			}, hopDepth); steerErr == nil {
				return true
			}
			if _, qErr := c.orch.QueuePeerTurn(ctx, protocol.QueueTurnParams{
				SessionID: sessionID,
				Prompt:    prompt,
			}, hopDepth); qErr == nil {
				return true
			}
		}
		return false
	}
	return true
}

func (c *PeerCoordinator) scheduleAsyncSubagentParentNotify(
	parentID string,
	child protocol.Session,
	childTurnID string,
	hopDepth int,
	outcome subagentTurnOutcome,
) {
	parentID = strings.TrimSpace(parentID)
	if c == nil || parentID == "" {
		return
	}
	// Do not wake a parent that was itself closing/cancelling its children, while still
	// cleaning up any armed lifecycle peer.watch on (parentID, child.ID) so it cannot orphan-fire.
	stopReason := strings.ToLower(strings.TrimSpace(outcome.StopReason))
	errLower := strings.ToLower(strings.TrimSpace(outcome.ErrorMessage))
	suppressParentWake := (stopReason == "cancelled" &&
		(errLower == "" || strings.Contains(errLower, "parent_closed") || strings.Contains(errLower, "parent_cancelled"))) ||
		strings.Contains(errLower, "parent_closed") ||
		strings.Contains(errLower, "parent_cancelled")

	var (
		watchNote string
		toCancel  []*peerWatchEntry
		shouldRun bool
	)

	c.mu.Lock()
	if trimmedTurnID := strings.TrimSpace(childTurnID); trimmedTurnID != "" {
		if c.settledSubagentTurns == nil {
			c.settledSubagentTurns = make(map[string]string)
		} else if len(c.settledSubagentTurns) >= 256 {
			clear(c.settledSubagentTurns)
		}
		c.settledSubagentTurns[trimmedTurnID] = parentID
	}
	if sw := c.subagentWatchers[child.ID]; sw != nil && sw.parentID == parentID {
		sw.parentNotified = true
		watchNote = sw.watchNote
	}
	for id, pw := range c.peerWatches {
		if pw.callerID != parentID || pw.targetID != child.ID {
			continue
		}
		if pw.until == "idle" || pw.until == "turn_completed" || (pw.until == "any" && pw.replyToID == "") {
			if watchNote == "" && pw.note != "" {
				watchNote = pw.note
			}
			toCancel = append(toCancel, pw)
			delete(c.peerWatches, id)
		}
	}
	if !suppressParentWake && !c.closing && c.bgCtx.Err() == nil {
		c.bgWG.Add(1)
		shouldRun = true
	}
	c.mu.Unlock()

	for _, pw := range toCancel {
		pw.cancel()
	}
	if !shouldRun {
		return
	}

	prompt := formatSubagentCompletedPrompt(child, outcome, watchNote)
	go func() {
		defer c.bgWG.Done()
		wakeCtx, cancel := context.WithTimeout(c.bgCtx, 10*time.Second)
		defer cancel()
		c.deliverAsyncWakeToSession(wakeCtx, parentID, prompt, hopDepth)
	}()
}

func formatPeerWatchTriggeredPrompt(w *peerWatchEntry, res protocol.PeerWaitResult) string {
	var b strings.Builder
	attrs := []string{
		fmt.Sprintf("watch_id=%q", sanitizeXMLAttr(w.id)),
	}
	if w.targetID != "" {
		attrs = append(attrs, fmt.Sprintf("target=%q", sanitizeXMLAttr(w.targetID)))
	}
	if res.Reason != "" {
		attrs = append(attrs, fmt.Sprintf("reason=%q", sanitizeXMLAttr(res.Reason)))
	}
	if w.replyToID != "" {
		attrs = append(attrs, fmt.Sprintf("reply_to=%q", sanitizeXMLAttr(w.replyToID)))
	}
	b.WriteString("<skein_peer_watch_triggered ")
	b.WriteString(strings.Join(attrs, " "))
	b.WriteString(">\n")
	if w.note != "" {
		b.WriteString("<note>")
		b.WriteString(sanitizeHandoffText(w.note))
		b.WriteString("</note>\n")
	}
	if res.Reply != nil {
		b.WriteString("<reply from=\"")
		b.WriteString(sanitizeXMLAttr(res.Reply.FromSessionID))
		b.WriteString("\" id=\"")
		b.WriteString(sanitizeXMLAttr(res.Reply.ID))
		b.WriteString("\">")
		b.WriteString(sanitizeHandoffText(res.Reply.Body))
		b.WriteString("</reply>\n")
	}
	if finalReply := strings.TrimSpace(res.FinalReply); finalReply != "" {
		b.WriteString("<final_reply>")
		b.WriteString(sanitizeHandoffText(compactHandoffText(finalReply, maxSubagentNotifyReply)))
		b.WriteString("</final_reply>\n")
	}
	if len(res.ChangedFiles) > 0 {
		files := res.ChangedFiles
		suffix := ""
		if len(files) > 16 {
			suffix = fmt.Sprintf(" (+%d more)", len(files)-16)
			files = files[:16]
		}
		b.WriteString("<changed_files>")
		b.WriteString(sanitizeHandoffText(strings.Join(files, ", ")) + suffix)
		b.WriteString("</changed_files>\n")
	}
	b.WriteString("</skein_peer_watch_triggered>")
	return b.String()
}

func formatSubagentCompletedPrompt(child protocol.Session, out subagentTurnOutcome, note string) string {
	var b strings.Builder
	attrs := []string{
		fmt.Sprintf("child_session_id=%q", sanitizeXMLAttr(child.ID)),
	}
	if role := strings.TrimSpace(child.Role); role != "" {
		attrs = append(attrs, fmt.Sprintf("role=%q", sanitizeXMLAttr(role)))
	}
	harness := out.Harness
	if harness == "" {
		harness = child.Harness
	}
	if harness != "" {
		attrs = append(attrs, fmt.Sprintf("harness=%q", sanitizeXMLAttr(string(harness))))
	}
	model := strings.TrimSpace(out.Model)
	if model == "" {
		model = strings.TrimSpace(child.Model)
	}
	if model != "" {
		attrs = append(attrs, fmt.Sprintf("model=%q", sanitizeXMLAttr(model)))
	}
	status := strings.TrimSpace(out.StopReason)
	if status == "" {
		status = "end_turn"
	}
	attrs = append(attrs, fmt.Sprintf("status=%q", sanitizeXMLAttr(status)))
	b.WriteString("<skein_subagent_completed ")
	b.WriteString(strings.Join(attrs, " "))
	b.WriteString(">\n")
	if trimmedNote := strings.TrimSpace(note); trimmedNote != "" {
		b.WriteString("<note>")
		b.WriteString(sanitizeHandoffText(trimmedNote))
		b.WriteString("</note>\n")
	}
	if title := strings.TrimSpace(child.Title); title != "" {
		b.WriteString("<title>")
		b.WriteString(sanitizeHandoffText(title))
		b.WriteString("</title>\n")
	}
	if reply := strings.TrimSpace(out.FinalReply); reply != "" {
		b.WriteString("<final_reply>")
		b.WriteString(sanitizeHandoffText(compactHandoffText(reply, maxSubagentNotifyReply)))
		b.WriteString("</final_reply>\n")
	}
	if errMsg := strings.TrimSpace(out.ErrorMessage); errMsg != "" {
		b.WriteString("<error>")
		b.WriteString(sanitizeHandoffText(compactHandoffText(errMsg, 400)))
		b.WriteString("</error>\n")
	}
	if len(out.ChangedFiles) > 0 {
		files := out.ChangedFiles
		suffix := ""
		if len(files) > 16 {
			suffix = fmt.Sprintf(" (+%d more)", len(files)-16)
			files = files[:16]
		}
		b.WriteString("<changed_files>")
		b.WriteString(sanitizeHandoffText(strings.Join(files, ", ")) + suffix)
		b.WriteString("</changed_files>\n")
	}
	b.WriteString("</skein_subagent_completed>")
	return b.String()
}
