package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	hydrateMaxConcurrency      = 6
	hydrateTimelineConcurrency = 3
	hydratePeerMessagesLimit   = 100
	hydrateReplayPageTimeout   = 25 * time.Second
	// mobileEagerBackfillIdleLimit caps how many idle/stopped/error session timelines
	// mobile HydrateHostWorkspace eagerly backfills on cold launch. Running and
	// waiting_approval sessions are always hydrated eagerly; older unopened idle sessions
	// stay marked timeline_incomplete and load on demand via HydrateSessionTimeline when opened.
	mobileEagerBackfillIdleLimit = 8
	// mobileEagerTimelineTimeout bounds each cold-start eager session timeline backfill on
	// mobile so one gigantic uncompacted session on an older daemon cannot starve newer
	// threads or stall HydrateHostWorkspace indefinitely.
	mobileEagerTimelineTimeout = 15 * time.Second
)

// HydrateHostWorkspace concurrently and fault-tolerantly hydrates projects,
// per-project worktrees/branches/diffs, active sessions, pending approvals,
// host/project peer presences & policies, host model roles, and project-level
// peer messages for hostID, projecting all fetched data into StateSnapshot and
// notifying subscribers.
//
// Optional sub-calls (e.g., branches, per-worktree diffs, peer presence/messages
// on daemons without peer support or permissions) degrade gracefully without
// aborting hydration. Non-optional failures are aggregated via errors.Join while
// allowing all other hydration calls to complete.
func (p *Pool) HydrateHostWorkspace(ctx context.Context, hostID string) error {
	trimmedHostID := strings.TrimSpace(hostID)
	if trimmedHostID == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "host_id must not be empty", nil)
	}
	if _, err := p.activeConn(trimmedHostID); err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	hydratingActive := false
	p.mu.Lock()
	if e, ok := p.hosts[trimmedHostID]; ok {
		e.hydratingCount++
		e.state.Hydrating = true
		hydratingActive = true
	}
	p.mu.Unlock()
	defer func() {
		if !hydratingActive {
			return
		}
		cleared := false
		p.mu.Lock()
		if e, ok := p.hosts[trimmedHostID]; ok {
			if e.hydratingCount > 0 {
				e.hydratingCount--
			}
			if e.hydratingCount == 0 && e.state.Hydrating {
				e.state.Hydrating = false
				cleared = true
			}
		}
		p.mu.Unlock()
		if cleared {
			p.notifySubscribers()
		}
	}()

	var (
		errMu sync.Mutex
		errs  []error
	)
	recordCoreErr := func(label string, err error) {
		if err == nil || isMethodNotFound(err) {
			return
		}
		errMu.Lock()
		errs = append(errs, fmt.Errorf("hydrate %s: %w", label, err))
		errMu.Unlock()
	}
	recoverHydrate := func(label string) {
		if r := recover(); r != nil {
			_, _ = fmt.Fprintf(os.Stderr, "client: panic in hydrate(%s): %v\n%s\n", label, r, debug.Stack())
			recordCoreErr(label, fmt.Errorf("panic: %v", r))
		}
	}

	// Phase 1: Hydrate projects and active (non-archived) sessions concurrently.
	var (
		projects []protocol.Project
		phase1WG sync.WaitGroup
	)
	phase1WG.Add(2)
	go func() {
		defer phase1WG.Done()
		defer recoverHydrate("projects")
		list, err := p.ListProjects(ctx, trimmedHostID)
		if err != nil {
			recordCoreErr("projects", err)
			return
		}
		projects = list
	}()
	go func() {
		defer phase1WG.Done()
		defer recoverHydrate("sessions")
		if _, err := p.ListSessions(ctx, trimmedHostID, "", false); err != nil {
			recordCoreErr("sessions", err)
		}
	}()
	phase1WG.Wait()

	// Phase 2: Hydrate pending approvals, host/project peers, hosted app updates,
	// host model roles, and per-project worktrees + branches concurrently.
	var (
		wtMu         sync.Mutex
		allWorktrees []protocol.WorktreeInfo
		phase2WG     sync.WaitGroup
		projSem      = make(chan struct{}, hydrateMaxConcurrency)
	)

	phase2WG.Add(5)
	go func() {
		defer phase2WG.Done()
		defer recoverHydrate("approvals")
		if _, err := p.ListApprovals(ctx, trimmedHostID, ""); err != nil {
			recordCoreErr("approvals", err)
		}
	}()
	go func() {
		defer phase2WG.Done()
		defer recoverHydrate("peers")
		p.RefreshHostPeers(ctx, trimmedHostID)
	}()
	go func() {
		defer phase2WG.Done()
		defer recoverHydrate("app-update")
		_, _ = p.CheckAppUpdate(ctx, trimmedHostID, protocol.AppUpdateCheckParams{})
	}()
	go func() {
		defer phase2WG.Done()
		defer recoverHydrate("roles")
		_, _ = p.ListRoles(ctx, trimmedHostID, false)
	}()
	go func() {
		defer phase2WG.Done()
		defer recoverHydrate("harness-upgrade")
		_, _ = p.GetHarnessUpgradeStatus(ctx, trimmedHostID, "")
	}()

	for _, proj := range projects {
		pid := strings.TrimSpace(proj.ID)
		if pid == "" {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		phase2WG.Add(1)
		projSem <- struct{}{}
		isGitProj := proj.IsGit()
		go func(projectID string, isGit bool) {
			defer phase2WG.Done()
			defer func() { <-projSem }()
			defer recoverHydrate("worktrees/" + projectID)

			wts, err := p.ListWorktrees(ctx, trimmedHostID, projectID)
			if err != nil {
				recordCoreErr("worktrees/"+projectID, err)
				if isGit {
					// ListWorktrees did not reach syncBranchesBestEffort; attempt branches directly.
					_, _ = p.ListBranches(ctx, trimmedHostID, projectID)
				}
				return
			}
			if isGit && len(wts) > 0 {
				wtMu.Lock()
				allWorktrees = append(allWorktrees, wts...)
				wtMu.Unlock()
			}
		}(pid, isGitProj)
	}
	phase2WG.Wait()

	// Phase 3: Best-effort optional fan-out for per-worktree diffs,
	// project-level peer mailbox messages, and unhydrated session timelines.
	type backfillTarget struct {
		id        string
		priority  bool
		updatedAt time.Time
	}
	var (
		phase3WG        sync.WaitGroup
		optSem          = make(chan struct{}, hydrateMaxConcurrency)
		timelineSem     = make(chan struct{}, hydrateTimelineConcurrency)
		backfillTargets []backfillTarget
		isMobileClient  bool
	)
	p.mu.RLock()
	isMobileClient = p.proj.mobileClient
	for sid, sess := range p.proj.sessions {
		if sess.HostID != trimmedHostID || sess.Ephemeral {
			continue
		}
		if p.proj.needsSessionTimelineBackfill(sid) {
			backfillTargets = append(backfillTargets, backfillTarget{
				id:        sid,
				priority:  sess.Status == protocol.SessionRunning || sess.Status == protocol.SessionWaitingApproval,
				updatedAt: sess.UpdatedAt,
			})
		}
	}
	p.mu.RUnlock()
	sort.Slice(backfillTargets, func(i, j int) bool {
		if backfillTargets[i].priority != backfillTargets[j].priority {
			return backfillTargets[i].priority
		}
		if !backfillTargets[i].updatedAt.Equal(backfillTargets[j].updatedAt) {
			return backfillTargets[i].updatedAt.After(backfillTargets[j].updatedAt)
		}
		return backfillTargets[i].id < backfillTargets[j].id
	})
	if isMobileClient && len(backfillTargets) > mobileEagerBackfillIdleLimit {
		filtered := make([]backfillTarget, 0, len(backfillTargets))
		idleCount := 0
		for _, target := range backfillTargets {
			if target.priority {
				filtered = append(filtered, target)
				continue
			}
			if idleCount < mobileEagerBackfillIdleLimit {
				filtered = append(filtered, target)
				idleCount++
			}
		}
		backfillTargets = filtered
	}

	seenWT := make(map[string]struct{}, len(allWorktrees))
	for _, wt := range allWorktrees {
		wtID := strings.TrimSpace(wt.ID)
		if wtID == "" {
			continue
		}
		if _, dup := seenWT[wtID]; dup {
			continue
		}
		seenWT[wtID] = struct{}{}
		if ctx.Err() != nil {
			break
		}
		phase3WG.Add(1)
		optSem <- struct{}{}
		go func(worktreeID string) {
			defer phase3WG.Done()
			defer func() { <-optSem }()
			defer recoverHydrate("diff/" + worktreeID)
			_, _ = p.DiffWorktree(ctx, trimmedHostID, worktreeID)
		}(wtID)
	}
	for _, proj := range projects {
		pid := strings.TrimSpace(proj.ID)
		if pid == "" {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		phase3WG.Add(1)
		optSem <- struct{}{}
		go func(projectID string) {
			defer phase3WG.Done()
			defer func() { <-optSem }()
			defer recoverHydrate("peer-messages/" + projectID)
			_, _ = p.ListPeerMessages(ctx, trimmedHostID, protocol.PeerMessagesParams{
				ProjectID: projectID,
				Limit:     hydratePeerMessagesLimit,
			})
		}(pid)
	}
	for _, target := range backfillTargets {
		select {
		case <-ctx.Done():
		case timelineSem <- struct{}{}:
			phase3WG.Add(1)
			go func(sessionID string) {
				defer phase3WG.Done()
				defer func() { <-timelineSem }()
				defer recoverHydrate("timeline/" + sessionID)
				tlCtx := ctx
				if isMobileClient {
					var cancelTL context.CancelFunc
					tlCtx, cancelTL = context.WithTimeout(ctx, mobileEagerTimelineTimeout)
					defer cancelTL()
				}
				_ = p.HydrateSessionTimeline(tlCtx, trimmedHostID, sessionID)
			}(target.id)
			continue
		}
		break
	}
	phase3WG.Wait()

	// Phase 4: Reconcile cross-linked session diffs & approval counts in projection
	// and publish a final subscriber notification.
	p.mu.Lock()
	for sid, sess := range p.proj.sessions {
		if sess.HostID != trimmedHostID {
			continue
		}
		origLastSeq := sess.LastSeq
		if maxSeq := p.proj.sessionLastProjectedSeq[sid]; maxSeq > sess.LastSeq {
			sess.LastSeq = maxSeq
			if latestStatus := p.proj.sessionLatestStatus[sid]; latestStatus != "" && p.proj.sessionStatusSeq[sid] > origLastSeq {
				sess.Status = latestStatus
			}
			p.proj.sessions[sid] = sess
			p.proj.bumpSessionRev(sid)
		}
		if !p.proj.projectIsGitLocked(sess.ProjectID) {
			changed := false
			if _, hadDiff := p.proj.diffs[sid]; hadDiff {
				delete(p.proj.diffs, sid)
				changed = true
			}
			if sess.Additions != 0 || sess.Deletions != 0 {
				sess.Additions = 0
				sess.Deletions = 0
				changed = true
			}
			if sess.SourceContext != nil && (sess.SourceContext.Branch != "" || sess.SourceContext.HeadSHA != "") {
				cpCtx := *sess.SourceContext
				cpCtx.Branch = ""
				cpCtx.HeadSHA = ""
				sess.SourceContext = &cpCtx
				changed = true
			}
			if changed {
				p.proj.sessions[sid] = sess
				p.proj.bumpSessionRev(sid)
			}
		} else if wtID := strings.TrimSpace(sess.WorktreeID); wtID != "" {
			if diff, ok := p.proj.diffs[wtID]; ok {
				p.proj.diffs[sid] = cloneDiffPayload(diff)
				add, del := summarizeDiffTotals(diff)
				sess.Additions = add
				sess.Deletions = del
				p.proj.sessions[sid] = sess
				p.proj.bumpSessionRev(sid)
			}
		}
		p.proj.syncSessionApprovalState(sid)
	}
	if hydratingActive {
		if e, ok := p.hosts[trimmedHostID]; ok {
			if e.hydratingCount > 0 {
				e.hydratingCount--
			}
			if e.hydratingCount == 0 {
				e.state.Hydrating = false
			}
		}
		hydratingActive = false
	}
	p.mu.Unlock()
	p.notifySubscribers()

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}

// HydrateSessionTimeline backfills historical conversation events for sessionID on hostID
// via paginated session-scoped events.replay calls (excluding redundant diff.updated payloads),
// deduplicating concurrent callers per (hostID, sessionID) and resuming from sessionBackfillCursor
// if an earlier pagination pass aborted mid-stream.
func (p *Pool) HydrateSessionTimeline(ctx context.Context, hostID, sessionID string) error {
	trimmedHostID := strings.TrimSpace(hostID)
	trimmedSID := strings.TrimSpace(sessionID)
	if trimmedHostID == "" || trimmedSID == "" {
		return protocol.NewRPCError(protocol.CodeInvalidParams, protocol.ErrInvalidParams, "host_id and session_id must not be empty", nil)
	}
	conn, err := p.activeConn(trimmedHostID)
	if err != nil {
		return err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	flightKey := trimmedHostID + "\x00" + trimmedSID
	for {
		p.mu.Lock()
		if p.hydratingSessions == nil {
			p.hydratingSessions = make(map[string]*hydrateSessionFlight)
		}
		existing := p.hydratingSessions[flightKey]
		if existing == nil {
			flight := &hydrateSessionFlight{done: make(chan struct{})}
			p.hydratingSessions[flightKey] = flight
			p.mu.Unlock()

			return func() (runErr error) {
				defer func() {
					flight.err = runErr
					p.mu.Lock()
					if p.hydratingSessions[flightKey] == flight {
						delete(p.hydratingSessions, flightKey)
					}
					p.mu.Unlock()
					close(flight.done)
				}()
				return p.hydrateSessionTimelineLeader(ctx, trimmedHostID, trimmedSID, conn)
			}()
		}
		p.mu.Unlock()

		select {
		case <-existing.done:
			if existing.err == nil {
				return nil
			}
			if (errors.Is(existing.err, context.Canceled) || errors.Is(existing.err, context.DeadlineExceeded)) && ctx.Err() == nil {
				conn, err = p.activeConn(trimmedHostID)
				if err != nil {
					return err
				}
				continue
			}
			return existing.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (p *Pool) hydrateSessionTimelineLeader(ctx context.Context, trimmedHostID, trimmedSID string, conn *RPCConn) error {
	p.mu.RLock()
	_, hadActiveBefore := p.proj.sessions[trimmedSID]
	var afterSeq uint64
	if p.proj.sessionBackfilled[trimmedSID] {
		afterSeq = max(p.proj.sessionLastProjectedSeq[trimmedSID], p.proj.sessionBackfillCursor[trimmedSID])
	} else {
		afterSeq = p.proj.sessionBackfillCursor[trimmedSID]
	}
	p.mu.RUnlock()

	archivedHistoryOnly := false
	if !hadActiveBefore {
		metaCtx, cancelMeta := context.WithTimeout(ctx, 8*time.Second)
		sess, getErr := p.GetSession(metaCtx, trimmedHostID, trimmedSID)
		cancelMeta()
		if getErr == nil && sess.ID != "" && sess.Archived {
			archivedHistoryOnly = true
		}
	}

	anyChanged := false
	anyInsertedOlder := false
	firstPageNotified := false
	flushDeferredSort := func() {
		if !anyInsertedOlder {
			return
		}
		p.mu.Lock()
		p.proj.sortSessionTimelineBySeq(trimmedSID)
		p.mu.Unlock()
		anyInsertedOlder = false
	}
	for {
		if ctx.Err() != nil {
			flushDeferredSort()
			if anyChanged {
				if archivedHistoryOnly {
					p.mu.Lock()
					p.proj.recordArchivedTimelineAccess(trimmedSID, trimmedHostID)
					p.mu.Unlock()
				}
				p.notifyHostHydrationAware(trimmedHostID)
			}
			return ctx.Err()
		}
		pageCtx, cancelPage := context.WithTimeout(ctx, hydrateReplayPageTimeout)
		var page protocol.ReplayEventsResult
		callErr := conn.Call(pageCtx, protocol.MethodEventsReplay, protocol.ReplayEventsParams{
			SessionID:    trimmedSID,
			AfterSeq:     afterSeq,
			Limit:        replayPageLimit,
			ExcludeDiffs: true,
		}, &page)
		cancelPage()
		if callErr != nil {
			flushDeferredSort()
			if anyChanged {
				if archivedHistoryOnly {
					p.mu.Lock()
					p.proj.recordArchivedTimelineAccess(trimmedSID, trimmedHostID)
					p.mu.Unlock()
				}
				p.notifyHostHydrationAware(trimmedHostID)
			}
			if isMethodNotFound(callErr) {
				return nil
			}
			return callErr
		}

		var maxPageSeq uint64
		for _, ev := range page.Events {
			if ev.Seq > maxPageSeq {
				maxPageSeq = ev.Seq
			}
		}

		p.mu.Lock()
		if curSess, ok := p.proj.sessions[trimmedSID]; ok && !curSess.Archived {
			archivedHistoryOnly = false
		}
		wasIncomplete := p.proj.isSessionTimelineIncompleteLocked(trimmedSID)
		changed, insertedOlder := p.proj.applySessionHistoryEventsCore(trimmedHostID, trimmedSID, page.Events, true, archivedHistoryOnly)
		if changed {
			anyChanged = true
		}
		if insertedOlder {
			anyInsertedOlder = true
		}
		if maxPageSeq > p.proj.sessionBackfillCursor[trimmedSID] {
			p.proj.sessionBackfillCursor[trimmedSID] = maxPageSeq
		}
		reachedEnd := !page.HasMore || len(page.Events) == 0 || maxPageSeq <= afterSeq
		if reachedEnd {
			if anyInsertedOlder {
				p.proj.sortSessionTimelineBySeq(trimmedSID)
				anyInsertedOlder = false
			}
			if !page.HasMore && page.CurrentSeq > p.proj.sessionBackfillCursor[trimmedSID] {
				p.proj.sessionBackfillCursor[trimmedSID] = page.CurrentSeq
			}
			p.proj.markSessionBackfilled(trimmedSID)
			if archivedHistoryOnly {
				tl := p.proj.ensureTimeline(trimmedSID)
				p.proj.clearTimelineStreamingForSession(trimmedSID, tl)
				p.proj.recordArchivedTimelineAccess(trimmedSID, trimmedHostID)
				p.proj.bumpSessionRev(trimmedSID)
				anyChanged = true
			} else if sess, ok := p.proj.sessions[trimmedSID]; ok && sess.Status != protocol.SessionRunning {
				if authStatus := p.proj.sessionLatestStatus[trimmedSID]; authStatus != "" && authStatus != protocol.SessionRunning {
					if authSeq := p.proj.sessionStatusSeq[trimmedSID]; authSeq > 0 {
						p.proj.clearTimelineStreamingUpToSeq(trimmedSID, p.proj.timelines[trimmedSID], authSeq)
					}
				}
			}
		}
		nowIncomplete := p.proj.isSessionTimelineIncompleteLocked(trimmedSID)
		if wasIncomplete != nowIncomplete {
			p.proj.bumpSessionRev(trimmedSID)
			anyChanged = true
		}
		if !archivedHistoryOnly && (changed || reachedEnd) {
			p.proj.recordHydratedTimelineAccess(trimmedSID)
		}
		shouldNotifyFirstPage := !reachedEnd && anyChanged && !firstPageNotified
		if shouldNotifyFirstPage {
			firstPageNotified = true
		}
		p.mu.Unlock()

		if shouldNotifyFirstPage {
			p.notifySubscribersWithSource(trimmedHostID, PoolUpdateHydration)
		}

		if reachedEnd {
			break
		}
		afterSeq = maxPageSeq
	}

	if anyChanged {
		p.notifyHostHydrationAware(trimmedHostID)
	}
	return nil
}
