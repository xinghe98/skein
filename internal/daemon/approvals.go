package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

var _ adapter.ApprovalGate = (*ApprovalQueue)(nil)

type approvalEntry struct {
	req          protocol.ApprovalRequest
	turnID       string
	resCh        chan protocol.ApprovalResolution
	cancelCh     chan struct{}
	resolving    bool
	resolved     bool
	expired      bool
	expireReason string
	reqLogged    bool
	resLogged    bool
}

// ApprovalBoundaryPolicy controls automatic approval decisions by risk boundary.
type ApprovalBoundaryPolicy struct {
	AutoApproveWorkspaceWrites    bool
	AutoApproveSafeOfficeCommands bool
	BackupBeforeOfficeOverwrite   bool
}

// ApprovalQueue implements the global cross-session tool permission gate (`adapter.ApprovalGate`),
// atomically persisting `approval.requested` / `approval.resolved` events into SQLite and fanning
// them out over EventHub while suspending turn execution until resolved or cancelled.
type ApprovalQueue struct {
	store *store.Store
	hub   *EventHub

	mu                sync.Mutex
	entries           map[string]*approvalEntry
	closed            bool
	closedCh          chan struct{}
	boundaryPolicy    ApprovalBoundaryPolicy
	workspaceResolver func(sessionID string) (worktreePath string, mode protocol.AccessMode)
	onBeforeFileEdit  func(workspaceRoot string, paths []string)

	testBeforeResolveAppend func()
}

// NewApprovalQueue constructs a Global Approval Queue backed by store and hub.
func NewApprovalQueue(st *store.Store, hub *EventHub) *ApprovalQueue {
	return &ApprovalQueue{
		store:    st,
		hub:      hub,
		entries:  make(map[string]*approvalEntry),
		closedCh: make(chan struct{}),
	}
}

// SetBoundaryPolicy updates the risk-boundary auto-approval policy.
func (q *ApprovalQueue) SetBoundaryPolicy(p ApprovalBoundaryPolicy) {
	q.mu.Lock()
	q.boundaryPolicy = p
	q.mu.Unlock()
}

// BoundaryPolicy returns the current risk-boundary auto-approval policy.
func (q *ApprovalQueue) BoundaryPolicy() ApprovalBoundaryPolicy {
	q.mu.Lock()
	p := q.boundaryPolicy
	q.mu.Unlock()
	return p
}

// SetWorkspaceResolver installs an optional callback resolving a session's workspace root
// path and current AccessMode for risk-boundary classification and policy evaluation.
func (q *ApprovalQueue) SetWorkspaceResolver(fn func(sessionID string) (worktreePath string, mode protocol.AccessMode)) {
	q.mu.Lock()
	q.workspaceResolver = fn
	q.mu.Unlock()
}

// SetOnBeforeFileEdit installs an optional hook invoked immediately before an ApprovalFileEdit
// request is approved (automatically or manually) so binary office deliverables can be backed up
// prior to modification.
func (q *ApprovalQueue) SetOnBeforeFileEdit(fn func(workspaceRoot string, paths []string)) {
	q.mu.Lock()
	q.onBeforeFileEdit = fn
	q.mu.Unlock()
}

// RequestApproval suspends the caller's tool execution until Resolve is called for req.ApprovalID
// or ctx / daemon shutdown cancels the request.
func (q *ApprovalQueue) RequestApproval(ctx context.Context, req protocol.ApprovalRequest) (protocol.ApprovalResolution, error) {
	if strings.TrimSpace(req.SessionID) == "" {
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"approval request session_id is required",
			nil,
		)
	}
	if strings.TrimSpace(req.ApprovalID) == "" {
		id, err := randomPrefixedID("apr_")
		if err != nil {
			return protocol.ApprovalResolution{}, err
		}
		req.ApprovalID = id
	}
	if req.CreatedAt.IsZero() {
		req.CreatedAt = time.Now().UTC()
	}
	if req.Kind == "" {
		if len(req.Questions) > 0 {
			req.Kind = protocol.ApprovalQuestion
		} else {
			req.Kind = protocol.ApprovalCommand
		}
	}
	if len(req.Options) == 0 {
		if req.Kind == protocol.ApprovalQuestion {
			req.Options = []protocol.ApprovalDecision{
				protocol.DecisionAnswer,
				protocol.DecisionDeny,
			}
		} else {
			req.Options = []protocol.ApprovalDecision{
				protocol.DecisionApproveOnce,
				protocol.DecisionApproveSession,
				protocol.DecisionDeny,
			}
		}
	}

	q.mu.Lock()
	policy := q.boundaryPolicy
	resolver := q.workspaceResolver
	beforeFileEdit := q.onBeforeFileEdit
	q.mu.Unlock()

	var (
		workspaceRoot string
		accessMode    protocol.AccessMode
	)
	if resolver != nil {
		workspaceRoot, accessMode = resolver(req.SessionID)
	}
	// Classify authoritatively from the actual request payload so a caller cannot
	// downgrade a risky request by pre-setting BoundaryWorkspaceWrite.
	classifyReq := req
	classifyReq.Boundary = ""
	classified := protocol.ClassifyApprovalBoundary(classifyReq, workspaceRoot)
	if req.Boundary == "" || req.Boundary == protocol.BoundaryWorkspaceWrite {
		req.Boundary = classified
	}

	// Only workspace-contained file edits and explicitly allowed local safe office commands
	// (pandoc/LibreOffice/pdftotext/sandboxed Python office scripts) with a known workspace root
	// may be auto-approved (strictly via DecisionApproveOnce). High-risk boundaries always escalate.
	autoApprove := req.Kind != protocol.ApprovalQuestion &&
		protocol.ShouldAutoApproveBoundaryWithOffice(
			req.Boundary,
			req,
			workspaceRoot,
			policy.AutoApproveWorkspaceWrites,
			policy.AutoApproveSafeOfficeCommands,
			accessMode,
		)
	if autoApprove {
		req.AutoApproved = true
	}

	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeApprovalExpired,
			protocol.ErrApprovalExpired,
			"approval queue is shutting down",
			map[string]any{"approval_id": req.ApprovalID},
		)
	}
	entry, exists := q.entries[req.ApprovalID]
	if !exists {
		entry = &approvalEntry{
			req:      req,
			turnID:   req.TurnID,
			resCh:    make(chan protocol.ApprovalResolution, 1),
			cancelCh: make(chan struct{}),
		}
		q.entries[req.ApprovalID] = entry
	} else {
		entry.req = req
		if req.TurnID != "" {
			entry.turnID = req.TurnID
		}
	}
	alreadyLogged := entry.reqLogged
	entry.reqLogged = true
	if autoApprove {
		entry.resolving = true
	}
	q.mu.Unlock()

	if !alreadyLogged {
		env, err := q.store.AppendEvent(ctx, req.SessionID, req.TurnID, protocol.EventApprovalRequested, req)
		if err != nil {
			q.mu.Lock()
			if !exists {
				delete(q.entries, req.ApprovalID)
			} else {
				entry.resolving = false
			}
			q.mu.Unlock()
			return protocol.ApprovalResolution{}, err
		}
		q.hub.Publish(env)
	}

	if autoApprove {
		if req.Kind == protocol.ApprovalFileEdit && beforeFileEdit != nil && strings.TrimSpace(workspaceRoot) != "" {
			beforeFileEdit(workspaceRoot, collectApprovalFilePaths(req))
		}
		note := "auto_approved:workspace_write"
		if req.Boundary == protocol.BoundaryCommand {
			note = "auto_approved:safe_office_command"
		}
		res := protocol.ApprovalResolution{
			ApprovalID: req.ApprovalID,
			SessionID:  req.SessionID,
			Decision:   protocol.DecisionApproveOnce,
			Note:       note,
			ResolvedAt: time.Now().UTC(),
		}
		resEnv, err := q.store.AppendEvent(ctx, req.SessionID, req.TurnID, protocol.EventApprovalResolved, res)
		if err != nil {
			q.mu.Lock()
			entry.resolving = false
			q.mu.Unlock()
			return protocol.ApprovalResolution{}, err
		}
		q.mu.Lock()
		entry.resolving = false
		entry.resolved = true
		entry.resLogged = true
		q.mu.Unlock()
		q.hub.Publish(resEnv)
		return res, nil
	}

	select {
	case res := <-entry.resCh:
		return res, nil

	case <-entry.cancelCh:
		q.expireEntryWithCleanup(req.ApprovalID, "cancelled")
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeApprovalExpired,
			protocol.ErrApprovalExpired,
			"approval request cancelled",
			map[string]any{"approval_id": req.ApprovalID},
		)

	case <-ctx.Done():
		q.expireEntryWithCleanup(req.ApprovalID, "context_cancelled")
		return protocol.ApprovalResolution{}, ctx.Err()

	case <-q.closedCh:
		q.expireEntryWithCleanup(req.ApprovalID, "daemon_shutdown")
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeApprovalExpired,
			protocol.ErrApprovalExpired,
			"daemon shutting down",
			map[string]any{"approval_id": req.ApprovalID},
		)
	}
}

// Resolve records a user's decision on a pending approval request, persists EventApprovalResolved,
// broadcasts it over EventHub, and wakes the blocked harness goroutine.
func (q *ApprovalQueue) Resolve(ctx context.Context, params protocol.RespondApprovalParams) (protocol.ApprovalResolution, error) {
	approvalID := strings.TrimSpace(params.ApprovalID)
	if approvalID == "" {
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"approval_id is required",
			nil,
		)
	}
	if !isValidApprovalDecision(params.Decision) {
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid approval decision %q", params.Decision),
			map[string]any{"decision": string(params.Decision)},
		)
	}

	q.mu.Lock()
	entry, ok := q.entries[approvalID]
	if !ok {
		q.mu.Unlock()
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrApprovalNotFound,
			"approval request not found",
			map[string]any{"approval_id": approvalID},
		)
	}
	if params.SessionID != "" && params.SessionID != entry.req.SessionID {
		q.mu.Unlock()
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeNotFound,
			protocol.ErrApprovalNotFound,
			"approval request does not belong to session",
			map[string]any{"approval_id": approvalID, "session_id": params.SessionID},
		)
	}
	if entry.resolved || entry.expired {
		q.mu.Unlock()
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeApprovalExpired,
			protocol.ErrApprovalExpired,
			"approval request has already been resolved or expired",
			map[string]any{"approval_id": approvalID},
		)
	}
	if entry.resolving {
		q.mu.Unlock()
		return protocol.ApprovalResolution{}, protocol.NewRPCError(
			protocol.CodeConflict,
			protocol.ErrSessionBusy,
			"approval resolution already in progress",
			map[string]any{"approval_id": approvalID},
		)
	}

	entry.resolving = true
	sessionID := entry.req.SessionID
	turnID := entry.turnID
	reqCopy := entry.req
	resolver := q.workspaceResolver
	beforeFileEdit := q.onBeforeFileEdit
	q.mu.Unlock()

	if reqCopy.Kind == protocol.ApprovalFileEdit &&
		(params.Decision == protocol.DecisionApproveOnce || params.Decision == protocol.DecisionApproveSession) &&
		beforeFileEdit != nil && resolver != nil {
		if wsRoot, _ := resolver(sessionID); strings.TrimSpace(wsRoot) != "" {
			beforeFileEdit(wsRoot, collectApprovalFilePaths(reqCopy))
		}
	}

	var clonedAnswers []protocol.QuestionAnswer
	if len(params.Answers) > 0 {
		clonedAnswers = make([]protocol.QuestionAnswer, len(params.Answers))
		for i, a := range params.Answers {
			cp := a
			if len(a.OptionIDs) > 0 {
				cp.OptionIDs = append([]string(nil), a.OptionIDs...)
			}
			clonedAnswers[i] = cp
		}
	}
	res := protocol.ApprovalResolution{
		ApprovalID: approvalID,
		SessionID:  sessionID,
		Decision:   params.Decision,
		Note:       params.Note,
		Answers:    clonedAnswers,
		ResolvedAt: time.Now().UTC(),
	}

	// Persist and publish EventApprovalResolved BEFORE waking the blocked SessionHandle
	// so causal seq ordering (approval.resolved < subsequent tool/turn events) is guaranteed.
	if q.testBeforeResolveAppend != nil {
		q.testBeforeResolveAppend()
	}
	env, err := q.store.AppendEvent(ctx, sessionID, turnID, protocol.EventApprovalResolved, res)
	if err != nil {
		q.mu.Lock()
		entry.resolving = false
		needFallback := entry.expired && entry.reqLogged && !entry.resLogged
		reason := entry.expireReason
		q.mu.Unlock()
		if needFallback {
			q.emitFallbackDeny(entry, approvalID, sessionID, turnID, reason)
		}
		return protocol.ApprovalResolution{}, err
	}

	q.mu.Lock()
	entry.resolving = false
	entry.resolved = true
	entry.resLogged = true
	q.mu.Unlock()

	q.hub.Publish(env)

	select {
	case entry.resCh <- res:
	default:
	}
	return res, nil
}

// ListPending returns all active, unresolved approval requests (filtered by sessionID if non-empty)
// ordered by creation timestamp ascending.
func (q *ApprovalQueue) ListPending(sessionID string) []protocol.ApprovalRequest {
	filterSess := strings.TrimSpace(sessionID)

	q.mu.Lock()
	out := make([]protocol.ApprovalRequest, 0)
	for _, entry := range q.entries {
		if entry.resolved || entry.expired {
			continue
		}
		if filterSess != "" && entry.req.SessionID != filterSess {
			continue
		}
		cp := entry.req
		if len(entry.req.FilePaths) > 0 {
			cp.FilePaths = append([]string(nil), entry.req.FilePaths...)
		}
		if len(entry.req.Options) > 0 {
			cp.Options = append([]protocol.ApprovalDecision(nil), entry.req.Options...)
		}
		if len(entry.req.Questions) > 0 {
			cp.Questions = make([]protocol.QuestionPrompt, len(entry.req.Questions))
			for i, q := range entry.req.Questions {
				qcp := q
				if len(q.Options) > 0 {
					qcp.Options = append([]protocol.QuestionOption(nil), q.Options...)
				}
				cp.Questions[i] = qcp
			}
		}
		out = append(out, cp)
	}
	q.mu.Unlock()

	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ApprovalID < out[j].ApprovalID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out
}

// HasPending reports whether sessionID currently has at least one unresolved,
// non-expired approval request awaiting a user decision.
func (q *ApprovalQueue) HasPending(sessionID string) bool {
	if q == nil {
		return false
	}
	filterSess := strings.TrimSpace(sessionID)
	if filterSess == "" {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, entry := range q.entries {
		if entry.resolved || entry.expired {
			continue
		}
		if entry.req.SessionID == filterSess {
			return true
		}
	}
	return false
}

// CancelSessionApprovals cancels all pending approval requests for sessionID,
// synchronously persisting fallback DecisionDeny events before waking waiting
// harness goroutines so subsequent session transitions (such as SleepSession)
// observe deterministic ordering without late async status clobbering.
func (q *ApprovalQueue) CancelSessionApprovals(sessionID string) {
	if q == nil {
		return
	}
	type cancelledItem struct {
		entry      *approvalEntry
		approvalID string
		sessionID  string
		turnID     string
		needEmit   bool
		cancelCh   chan struct{}
	}

	q.mu.Lock()
	var items []cancelledItem
	for approvalID, entry := range q.entries {
		if entry.req.SessionID == sessionID && !entry.resolved && !entry.expired {
			entry.expired = true
			entry.expireReason = "cancelled"
			items = append(items, cancelledItem{
				entry:      entry,
				approvalID: approvalID,
				sessionID:  entry.req.SessionID,
				turnID:     entry.turnID,
				needEmit:   !entry.resolving && entry.reqLogged && !entry.resLogged,
				cancelCh:   entry.cancelCh,
			})
		}
	}
	q.mu.Unlock()

	for _, item := range items {
		if item.needEmit {
			q.emitFallbackDeny(item.entry, item.approvalID, item.sessionID, item.turnID, "cancelled")
		}
		select {
		case <-item.cancelCh:
		default:
			close(item.cancelCh)
		}
	}
}

// Close shuts down the approval queue and unblocks all waiting requests.
func (q *ApprovalQueue) Close() {
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		close(q.closedCh)
	}
	q.mu.Unlock()
}

// RecordSinkApprovalRequested deduplicates approval.requested if an adapter emits via Sink
// immediately prior to calling RequestApproval. Returns true if already persisted by ApprovalQueue.
func (q *ApprovalQueue) RecordSinkApprovalRequested(req protocol.ApprovalRequest) bool {
	if req.ApprovalID == "" {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	entry, ok := q.entries[req.ApprovalID]
	if !ok {
		entry = &approvalEntry{
			req:       req,
			turnID:    req.TurnID,
			resCh:     make(chan protocol.ApprovalResolution, 1),
			cancelCh:  make(chan struct{}),
			reqLogged: true,
		}
		q.entries[req.ApprovalID] = entry
		return false
	}
	if entry.reqLogged {
		return true
	}
	entry.reqLogged = true
	return false
}

// WasApprovalResolvedLogged reports whether ApprovalQueue already persisted approval.resolved
// for approvalID, preventing duplicate event emission if an adapter also calls Sink.Emit.
func (q *ApprovalQueue) WasApprovalResolvedLogged(approvalID string) bool {
	if approvalID == "" {
		return false
	}
	q.mu.Lock()
	entry, ok := q.entries[approvalID]
	logged := ok && entry.resLogged
	q.mu.Unlock()
	return logged
}

func (q *ApprovalQueue) expireEntryWithCleanup(approvalID, reason string) {
	q.mu.Lock()
	entry, ok := q.entries[approvalID]
	if !ok || entry.resolved || entry.expired {
		q.mu.Unlock()
		return
	}
	entry.expired = true
	entry.expireReason = reason
	if entry.resolving {
		q.mu.Unlock()
		return
	}
	needEmit := entry.reqLogged && !entry.resLogged
	sessionID := entry.req.SessionID
	turnID := entry.turnID
	q.mu.Unlock()

	if needEmit {
		q.emitFallbackDeny(entry, approvalID, sessionID, turnID, reason)
	}
}

func (q *ApprovalQueue) emitFallbackDeny(entry *approvalEntry, approvalID, sessionID, turnID, reason string) {
	res := protocol.ApprovalResolution{
		ApprovalID: approvalID,
		SessionID:  sessionID,
		Decision:   protocol.DecisionDeny,
		Note:       reason,
		ResolvedAt: time.Now().UTC(),
	}
	cleanCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	env, err := q.store.AppendEvent(cleanCtx, sessionID, turnID, protocol.EventApprovalResolved, res)
	if err != nil {
		return
	}
	q.mu.Lock()
	if entry != nil {
		entry.resLogged = true
	}
	q.mu.Unlock()
	q.hub.Publish(env)
}

func collectApprovalFilePaths(req protocol.ApprovalRequest) []string {
	var out []string
	if p := strings.TrimSpace(req.FilePath); p != "" {
		out = append(out, p)
	}
	for _, p := range req.FilePaths {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func isValidApprovalDecision(d protocol.ApprovalDecision) bool {
	switch d {
	case protocol.DecisionApproveOnce, protocol.DecisionApproveSession, protocol.DecisionDeny, protocol.DecisionAnswer:
		return true
	default:
		return false
	}
}

func randomPrefixedID(prefix string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("daemon: generate id: %w", err)
	}
	return prefix + hex.EncodeToString(b[:]), nil
}
