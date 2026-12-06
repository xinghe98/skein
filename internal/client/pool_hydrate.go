package client

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	hydrateMaxConcurrency    = 6
	hydratePeerMessagesLimit = 100
)

// HydrateHostWorkspace concurrently and fault-tolerantly hydrates projects,
// per-project worktrees/branches/diffs, active sessions, pending approvals,
// host/project peer presences & policies, and project-level peer messages for
// hostID, projecting all fetched data into StateSnapshot and notifying subscribers.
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

	// Phase 1: Hydrate projects and active (non-archived) sessions concurrently.
	var (
		projects []protocol.Project
		phase1WG sync.WaitGroup
	)
	phase1WG.Add(2)
	go func() {
		defer phase1WG.Done()
		list, err := p.ListProjects(ctx, trimmedHostID)
		if err != nil {
			recordCoreErr("projects", err)
			return
		}
		projects = list
	}()
	go func() {
		defer phase1WG.Done()
		if _, err := p.ListSessions(ctx, trimmedHostID, "", false); err != nil {
			recordCoreErr("sessions", err)
		}
	}()
	phase1WG.Wait()

	// Phase 2: Hydrate pending approvals, host/project peers, and per-project
	// worktrees + branches concurrently.
	var (
		wtMu         sync.Mutex
		allWorktrees []protocol.WorktreeInfo
		phase2WG     sync.WaitGroup
		projSem      = make(chan struct{}, hydrateMaxConcurrency)
	)

	phase2WG.Add(2)
	go func() {
		defer phase2WG.Done()
		if _, err := p.ListApprovals(ctx, trimmedHostID, ""); err != nil {
			recordCoreErr("approvals", err)
		}
	}()
	go func() {
		defer phase2WG.Done()
		p.RefreshHostPeers(ctx, trimmedHostID)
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
		go func(projectID string) {
			defer phase2WG.Done()
			defer func() { <-projSem }()

			wts, err := p.ListWorktrees(ctx, trimmedHostID, projectID)
			if err != nil {
				recordCoreErr("worktrees/"+projectID, err)
				// ListWorktrees did not reach syncBranchesBestEffort; attempt branches directly.
				_, _ = p.ListBranches(ctx, trimmedHostID, projectID)
				return
			}
			if len(wts) > 0 {
				wtMu.Lock()
				allWorktrees = append(allWorktrees, wts...)
				wtMu.Unlock()
			}
		}(pid)
	}
	phase2WG.Wait()

	// Phase 3: Best-effort optional fan-out for per-worktree diffs and
	// project-level peer mailbox messages.
	var (
		phase3WG sync.WaitGroup
		optSem   = make(chan struct{}, hydrateMaxConcurrency)
	)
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
			_, _ = p.ListPeerMessages(ctx, trimmedHostID, protocol.PeerMessagesParams{
				ProjectID: projectID,
				Limit:     hydratePeerMessagesLimit,
			})
		}(pid)
	}
	phase3WG.Wait()

	// Phase 4: Reconcile cross-linked session diffs & approval counts in projection
	// and publish a final subscriber notification.
	p.mu.Lock()
	for sid, sess := range p.proj.sessions {
		if sess.HostID != trimmedHostID {
			continue
		}
		if wtID := strings.TrimSpace(sess.WorktreeID); wtID != "" {
			if diff, ok := p.proj.diffs[wtID]; ok {
				p.proj.diffs[sid] = cloneDiffPayload(diff)
			}
		}
		p.proj.syncSessionApprovalState(sid)
	}
	p.mu.Unlock()
	p.notifySubscribers()

	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	return nil
}
