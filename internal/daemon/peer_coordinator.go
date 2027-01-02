package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/adapter"
	"github.com/xinghe98/skein/internal/office"
	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/internal/worktree"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	defaultPeerDiffMaxBytes    = 64 * 1024
	hardPeerDiffMaxBytes       = 256 * 1024
	defaultPeerWaitTimeout     = 30 * time.Second
	maxPeerWaitTimeout         = 5 * time.Minute
	maxActiveChildrenPerParent = 6
	maxActiveSpawnedPerProject = 16
)

// PeerCaller carries the authenticated caller identity into PeerCoordinator methods.
// For peer-scoped connections (IsAdmin == false), SessionID and ProjectID are strictly
// bound by the daemon from the verified SKEIN_PEER_TOKEN.
type PeerCaller struct {
	IsAdmin   bool
	SessionID string
	ProjectID string
}

// PeerCoordinatorConfig configures a PeerCoordinator.
type PeerCoordinatorConfig struct {
	Store         *store.Store
	Hub           *EventHub
	Orch          *Orchestrator
	Approvals     *ApprovalQueue
	WorktreeMgr   *worktree.Manager
	FolderTracker *office.FolderTracker
	Presence      *PeerPresenceTracker
	RoleMgr       *RoleManager
	DefaultPolicy protocol.PeerPolicy
}

type peerWakePair struct {
	fromSessionID string
	toSessionID   string
}

type peerSpawnGrantKey struct {
	fromSessionID string
	targetHarness protocol.HarnessKind
}

type inFlightSpawnSlot struct {
	projectID     string
	fromSessionID string
	childID       string
}

// PeerCoordinator implements all peer.* RPC business logic, project-scope isolation,
// policy enforcement, hop-depth circuit breaking, wake cooldown rate limiting,
// caller-anchored ask_on_wake approvals, and zero-polling reactive peer.wait.
type PeerCoordinator struct {
	store         *store.Store
	hub           *EventHub
	orch          *Orchestrator
	approvals     *ApprovalQueue
	worktreeMgr   *worktree.Manager
	folderTracker *office.FolderTracker
	presence      *PeerPresenceTracker
	roleMgr       *RoleManager
	defaultPolicy protocol.PeerPolicy

	mu               sync.Mutex
	closing          bool
	lastWake         map[peerWakePair]time.Time
	wakeGrants       map[peerWakePair]bool
	wakeLeases       map[peerWakePair]peerWakeLease
	spawnGrants      map[peerSpawnGrantKey]bool
	inFlightSpawns   map[*inFlightSpawnSlot]struct{}
	leafWorkers          map[string]bool
	subagentWatchers     map[string]*subagentWatcher
	peerWatches          map[string]*peerWatchEntry
	settledSubagentTurns map[string]string
	nowFn                func() time.Time

	bgCtx     context.Context
	bgCancel  context.CancelFunc
	bgWG      sync.WaitGroup
	closeOnce sync.Once
}

var _ DirectRoleDispatcher = (*PeerCoordinator)(nil)

const maxDirectRoleParentContextBytes = 2400

type peerSpawnOptions struct {
	bypassPeerPolicy      bool
	parentTurnID          string
	attachments           []protocol.ContextAttachment
	cardPrompt            string
	notifyParentOnSettled bool
	onWatcherSettled      func(subagentTurnOutcome)
}

// NewPeerCoordinator constructs a PeerCoordinator.
func NewPeerCoordinator(cfg PeerCoordinatorConfig) *PeerCoordinator {
	defPol := cfg.DefaultPolicy
	if err := defPol.Validate(); err != nil {
		defPol = protocol.DefaultPeerPolicy()
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	return &PeerCoordinator{
		store:            cfg.Store,
		hub:              cfg.Hub,
		orch:             cfg.Orch,
		approvals:        cfg.Approvals,
		worktreeMgr:      cfg.WorktreeMgr,
		folderTracker:    cfg.FolderTracker,
		presence:         cfg.Presence,
		roleMgr:          cfg.RoleMgr,
		defaultPolicy:    defPol,
		lastWake:         make(map[peerWakePair]time.Time),
		wakeGrants:       make(map[peerWakePair]bool),
		wakeLeases:       make(map[peerWakePair]peerWakeLease),
		spawnGrants:      make(map[peerSpawnGrantKey]bool),
		inFlightSpawns:   make(map[*inFlightSpawnSlot]struct{}),
		leafWorkers:          make(map[string]bool),
		subagentWatchers:     make(map[string]*subagentWatcher),
		peerWatches:          make(map[string]*peerWatchEntry),
		settledSubagentTurns: make(map[string]string),
		nowFn:                func() time.Time { return time.Now().UTC() },
		bgCtx:            bgCtx,
		bgCancel:         bgCancel,
	}
}

// Close cancels and cleanly drains all tracked subagent telemetry/auto-sleep watcher goroutines.
func (c *PeerCoordinator) Close() {
	if c == nil {
		return
	}
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closing = true
		watchers := make([]*subagentWatcher, 0, len(c.subagentWatchers))
		for _, w := range c.subagentWatchers {
			watchers = append(watchers, w)
		}
		pWatches := make([]*peerWatchEntry, 0, len(c.peerWatches))
		for id, pw := range c.peerWatches {
			pWatches = append(pWatches, pw)
			delete(c.peerWatches, id)
		}
		c.mu.Unlock()

		c.bgCancel()
		for _, w := range watchers {
			w.cancel()
		}
		for _, pw := range pWatches {
			pw.cancel()
		}
		c.bgWG.Wait()
	})
}

func (c *PeerCoordinator) isLeafWorker(sessionID string) bool {
	if c == nil || strings.TrimSpace(sessionID) == "" {
		return false
	}
	c.mu.Lock()
	leaf := c.leafWorkers[strings.TrimSpace(sessionID)]
	c.mu.Unlock()
	return leaf
}

func (c *PeerCoordinator) setLeafWorker(sessionID string) {
	if c == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	c.mu.Lock()
	c.leafWorkers[strings.TrimSpace(sessionID)] = true
	c.mu.Unlock()
}

func (c *PeerCoordinator) unregisterSubagentWatcher(childID string, w *subagentWatcher) {
	c.mu.Lock()
	if cur, ok := c.subagentWatchers[childID]; ok && cur == w {
		delete(c.subagentWatchers, childID)
	}
	parentID := ""
	if w != nil {
		parentID = w.parentID
	}
	c.mu.Unlock()
	if parentID != "" {
		c.syncDaemonBackgroundActivities(parentID)
	}
}

// HandleEphemeralChildTornDown synchronously finalizes a running subagent watcher's
// parent WorkLogEntry as "failed" (when emitParentWorkLog is true) and cancels the watcher.
// Returns true if an active watcher handled the child.
func (c *PeerCoordinator) HandleEphemeralChildTornDown(
	ctx context.Context,
	parentID string,
	childID string,
	reason string,
	emitParentWorkLog bool,
) bool {
	if c == nil || strings.TrimSpace(childID) == "" {
		return false
	}
	c.mu.Lock()
	w := c.subagentWatchers[strings.TrimSpace(childID)]
	c.mu.Unlock()
	if w == nil {
		return false
	}
	if parentID != "" && w.parentID != "" && w.parentID != parentID {
		return false
	}
	w.finalize(ctx, "failed", reason, emitParentWorkLog)
	w.cancel()
	return true
}

func (c *PeerCoordinator) now() time.Time {
	c.mu.Lock()
	fn := c.nowFn
	c.mu.Unlock()
	if fn == nil {
		return time.Now().UTC()
	}
	return fn().UTC()
}

// ClearSessionState drops cached wake grants and cooldown entries involving sessionID.
func (c *PeerCoordinator) ClearSessionState(sessionID string) {
	if c == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}
	c.mu.Lock()
	for pair := range c.wakeGrants {
		if pair.fromSessionID == sessionID || pair.toSessionID == sessionID {
			delete(c.wakeGrants, pair)
		}
	}
	for pair := range c.wakeLeases {
		if pair.fromSessionID == sessionID || pair.toSessionID == sessionID {
			delete(c.wakeLeases, pair)
		}
	}
	for pair := range c.lastWake {
		if pair.fromSessionID == sessionID || pair.toSessionID == sessionID {
			delete(c.lastWake, pair)
		}
	}
	delete(c.leafWorkers, sessionID)
	for key := range c.spawnGrants {
		if key.fromSessionID == sessionID {
			delete(c.spawnGrants, key)
		}
	}
	for turnID, parentID := range c.settledSubagentTurns {
		if parentID == sessionID {
			delete(c.settledSubagentTurns, turnID)
		}
	}
	var cancelWatches []*peerWatchEntry
	for id, pw := range c.peerWatches {
		if pw.callerID == sessionID || pw.targetID == sessionID {
			cancelWatches = append(cancelWatches, pw)
			delete(c.peerWatches, id)
		}
	}
	c.mu.Unlock()
	for _, pw := range cancelWatches {
		pw.cancel()
	}
}

// EffectivePolicy resolves the effective PeerPolicy for projectID using precedence:
// project override (Store.GetPeerPolicy(projectID)) -> host override (Store.GetPeerPolicy("")) -> config default.
func (c *PeerCoordinator) EffectivePolicy(ctx context.Context, projectID string) (protocol.PeerPolicy, bool, error) {
	projectID = strings.TrimSpace(projectID)
	effective := c.defaultPolicy
	if err := effective.Validate(); err != nil {
		effective = protocol.DefaultPeerPolicy()
	}
	inherited := true

	if c.store == nil {
		return effective, inherited, nil
	}

	hostPol, hasHost, err := c.store.GetPeerPolicy(ctx, "")
	if err != nil {
		return protocol.PeerPolicy{}, false, err
	}
	if hasHost && hostPol.Validate() == nil {
		effective = hostPol
		if projectID == "" {
			inherited = false
		}
	}

	if projectID != "" {
		projPol, hasProj, err := c.store.GetPeerPolicy(ctx, projectID)
		if err != nil {
			return protocol.PeerPolicy{}, false, err
		}
		if hasProj && projPol.Validate() == nil {
			effective = projPol
			inherited = false
		}
	}

	return effective, inherited, nil
}

// ResolveEffectivePolicy satisfies PeerPolicyResolver for PeerPresenceTracker.
func (c *PeerCoordinator) ResolveEffectivePolicy(ctx context.Context, projectID string) protocol.PeerPolicy {
	pol, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return c.defaultPolicy
	}
	return pol
}

// ListPeers returns live sibling presence, file overlaps, active claims, and effective policy
// for the resolved project scope.
func (c *PeerCoordinator) ListPeers(ctx context.Context, caller PeerCaller, params protocol.PeerListParams) (protocol.PeerListResult, error) {
	if c.presence != nil {
		c.presence.Sync(ctx)
	}

	var (
		projectID       string
		callerSessionID string
	)
	if !caller.IsAdmin {
		projectID = strings.TrimSpace(caller.ProjectID)
		callerSessionID = strings.TrimSpace(caller.SessionID)
		if reqProj := strings.TrimSpace(params.ProjectID); reqProj != "" && reqProj != projectID {
			return protocol.PeerListResult{}, protocol.NewPeerScopeDeniedError(
				"peer cannot list sessions in another project",
				map[string]any{"caller_project_id": projectID, "project_id": reqProj},
			)
		}
	} else {
		projectID = strings.TrimSpace(params.ProjectID)
		callerSessionID = strings.TrimSpace(params.CallerSessionID)
		if projectID == "" && callerSessionID != "" {
			sess, err := c.store.GetSession(ctx, callerSessionID)
			if err != nil {
				return protocol.PeerListResult{}, err
			}
			projectID = sess.ProjectID
		}
	}

	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerListResult{}, err
	}

	if policy.Policy == protocol.PeerPolicyOff && !caller.IsAdmin {
		return protocol.PeerListResult{
			ProjectID: projectID,
			Peers:     []protocol.PeerPresence{},
			Policy:    policy,
		}, nil
	}

	var (
		peers    []protocol.PeerPresence
		overlaps []protocol.FileOverlap
		claims   []protocol.PeerClaim
	)
	if c.presence != nil {
		peers, overlaps, claims = c.presence.Snapshot(projectID)
	} else {
		peers = []protocol.PeerPresence{}
	}

	if !params.IncludeSelf && callerSessionID != "" {
		filtered := make([]protocol.PeerPresence, 0, len(peers))
		for _, p := range peers {
			if p.SessionID == callerSessionID {
				continue
			}
			filtered = append(filtered, p)
		}
		peers = filtered
	}

	return protocol.PeerListResult{
		ProjectID: projectID,
		Peers:     peers,
		Overlaps:  overlaps,
		Claims:    claims,
		Policy:    policy,
	}, nil
}

// ReadPeerDigest returns a sanitized, token-budgeted digest of a sibling session in the same project,
// reusing BuildContextHandoff from handoff.go.
func (c *PeerCoordinator) ReadPeerDigest(ctx context.Context, caller PeerCaller, params protocol.PeerDigestParams) (protocol.PeerDigestResult, error) {
	if c.presence != nil {
		c.presence.Sync(ctx)
	}

	targetID := strings.TrimSpace(params.TargetSessionID)
	if targetID == "" {
		return protocol.PeerDigestResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"target_session_id is required",
			nil,
		)
	}

	targetSess, err := c.store.GetSession(ctx, targetID)
	if err != nil {
		return protocol.PeerDigestResult{}, err
	}

	callerProjectID, err := c.resolveCallerProject(ctx, caller, params.CallerSessionID)
	if err != nil {
		return protocol.PeerDigestResult{}, err
	}
	if callerProjectID != "" && targetSess.ProjectID != callerProjectID {
		return protocol.PeerDigestResult{}, protocol.NewPeerScopeDeniedError(
			"cannot read peer digest across projects",
			map[string]any{
				"caller_project_id": callerProjectID,
				"target_project_id": targetSess.ProjectID,
				"target_session_id": targetSess.ID,
			},
		)
	}

	policy, _, err := c.EffectivePolicy(ctx, targetSess.ProjectID)
	if err != nil {
		return protocol.PeerDigestResult{}, err
	}
	if policy.Policy == protocol.PeerPolicyOff && !caller.IsAdmin {
		return protocol.PeerDigestResult{}, protocol.NewPeerDisabledError(
			"peer collaboration is disabled by policy",
			map[string]any{"project_id": targetSess.ProjectID},
		)
	}

	mode := strings.ToLower(strings.TrimSpace(params.Mode))
	if mode != "" && mode != HandoffModeFull && mode != HandoffModeDelta {
		return protocol.PeerDigestResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid digest mode %q", params.Mode),
			map[string]any{"mode": params.Mode},
		)
	}
	if mode == "" {
		if params.AfterSeq > 0 {
			mode = HandoffModeDelta
		} else {
			mode = HandoffModeFull
		}
	}

	tokenCap := params.TokenCap
	if tokenCap <= 0 {
		tokenCap = policy.TokenCap
	}

	packet, err := BuildContextHandoff(ctx, c.store, HandoffBuildOptions{
		SourceSessionID: targetSess.ID,
		SourceHarness:   targetSess.Harness,
		TargetHarness:   targetSess.Harness,
		Mode:            mode,
		AfterSeq:        params.AfterSeq,
		TokenCap:        tokenCap,
	})
	if err != nil {
		return protocol.PeerDigestResult{}, err
	}

	var (
		branch       string
		status       = targetSess.Status
		summary      string
		touchedFiles = slices.Clone(packet.ChangedFiles)
	)
	if c.presence != nil {
		if pres, ok := c.presence.GetSessionPresence(targetSess.ID); ok {
			branch = pres.Branch
			if pres.Status != "" {
				status = pres.Status
			}
			for _, f := range pres.TouchedFiles {
				touchedFiles = appendUniqueSorted(touchedFiles, f)
			}
		}
	}
	if branch == "" && targetSess.SourceContext != nil {
		branch = strings.TrimSpace(targetSess.SourceContext.Branch)
	}
	if branch == "" && targetSess.WorktreeID != "" {
		if wt, wtErr := c.store.GetWorktree(ctx, targetSess.WorktreeID); wtErr == nil {
			branch = wt.Branch
		}
	}
	if digest, dErr := c.store.GetSessionDigest(ctx, targetSess.ID); dErr == nil {
		if strings.TrimSpace(digest.Summary) != "" {
			summary = sanitizeHandoffText(digest.Summary)
		}
	}
	if summary == "" {
		summary = packet.OriginalRequest
	}

	return protocol.PeerDigestResult{
		SessionID:       targetSess.ID,
		ProjectID:       targetSess.ProjectID,
		Title:           targetSess.Title,
		Harness:         targetSess.Harness,
		Branch:          branch,
		Status:          status,
		Mode:            packet.Mode,
		FromSeq:         packet.FromSeq,
		ToSeq:           packet.ToSeq,
		TokenCap:        packet.TokenCap,
		EstimatedTokens: packet.EstimatedTokens,
		Summary:         summary,
		TouchedFiles:    touchedFiles,
		PlanSteps:       packet.PlanSteps,
		DigestText:      packet.PromptText,
		GeneratedAt:     packet.GeneratedAt,
	}, nil
}

// ReadPeerDiff returns a sibling session's structured diff summary and size-capped unified patch,
// enforcing same-project scope isolation.
func (c *PeerCoordinator) ReadPeerDiff(ctx context.Context, caller PeerCaller, params protocol.PeerDiffParams) (protocol.PeerDiffResult, error) {
	targetID := strings.TrimSpace(params.TargetSessionID)
	if targetID == "" {
		return protocol.PeerDiffResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"target_session_id is required",
			nil,
		)
	}

	targetSess, err := c.store.GetSession(ctx, targetID)
	if err != nil {
		return protocol.PeerDiffResult{}, err
	}

	callerProjectID, err := c.resolveCallerProject(ctx, caller, params.CallerSessionID)
	if err != nil {
		return protocol.PeerDiffResult{}, err
	}
	if callerProjectID != "" && targetSess.ProjectID != callerProjectID {
		return protocol.PeerDiffResult{}, protocol.NewPeerScopeDeniedError(
			"cannot read peer diff across projects",
			map[string]any{
				"caller_project_id": callerProjectID,
				"target_project_id": targetSess.ProjectID,
				"target_session_id": targetSess.ID,
			},
		)
	}

	policy, _, err := c.EffectivePolicy(ctx, targetSess.ProjectID)
	if err != nil {
		return protocol.PeerDiffResult{}, err
	}
	if policy.Policy == protocol.PeerPolicyOff && !caller.IsAdmin {
		return protocol.PeerDiffResult{}, protocol.NewPeerDisabledError(
			"peer collaboration is disabled by policy",
			map[string]any{"project_id": targetSess.ProjectID},
		)
	}

	proj, projErr := c.store.GetProject(ctx, targetSess.ProjectID)
	isFolder := projErr == nil && !proj.IsGit()
	if !isFolder && c.worktreeMgr == nil {
		return protocol.PeerDiffResult{}, protocol.NewRPCError(
			protocol.CodeCapabilityUnsupported,
			protocol.ErrCapabilityUnsupported,
			"worktree manager is unavailable",
			nil,
		)
	}

	wtPath, branch, err := c.resolveSessionWorktreePathAndBranch(ctx, targetSess)
	if err != nil {
		return protocol.PeerDiffResult{}, err
	}
	if isFolder {
		branch = ""
	}

	var diff protocol.DiffUpdatedPayload
	if isFolder && c.folderTracker != nil {
		diff, err = c.folderTracker.ComputeDiff(ctx, wtPath)
	} else {
		if c.worktreeMgr == nil {
			return protocol.PeerDiffResult{}, protocol.NewRPCError(
				protocol.CodeCapabilityUnsupported,
				protocol.ErrCapabilityUnsupported,
				"worktree manager is unavailable",
				nil,
			)
		}
		diff, err = c.worktreeMgr.Diff(ctx, wtPath)
	}
	if err != nil {
		return protocol.PeerDiffResult{}, err
	}

	maxBytes := params.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultPeerDiffMaxBytes
	}
	if maxBytes > hardPeerDiffMaxBytes {
		maxBytes = hardPeerDiffMaxBytes
	}

	patch := diff.Patch
	truncated := false
	if len(patch) > maxBytes {
		patch = truncateUTF8Bytes(patch, maxBytes)
		truncated = true
	}

	wtID := targetSess.WorktreeID
	if wtID == "" {
		wtID = diff.WorktreeID
	}

	return protocol.PeerDiffResult{
		SessionID:      targetSess.ID,
		WorktreeID:     wtID,
		Branch:         branch,
		Patch:          patch,
		Files:          diff.Files,
		TotalAdditions: diff.TotalAdditions,
		TotalDeletions: diff.TotalDeletions,
		Truncated:      truncated,
	}, nil
}

// SendPeerMessage validates policy, project scope, hop depth, wake cooldown, and optional
// ask_on_wake approval (anchored on the caller session), persists the mailbox message,
// emits EventPeerMessage, and optionally wakes/queues/steers the target session.
func (c *PeerCoordinator) SendPeerMessage(ctx context.Context, caller PeerCaller, params protocol.PeerSendParams) (protocol.PeerSendResult, error) {
	body := strings.TrimSpace(params.Body)
	if body == "" {
		return protocol.PeerSendResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"body is required",
			nil,
		)
	}

	kind := params.Kind
	if kind == "" {
		kind = protocol.PeerMsgInfo
	} else if !kind.Valid() {
		return protocol.PeerSendResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid peer message kind %q", params.Kind),
			map[string]any{"kind": string(params.Kind)},
		)
	}

	var (
		fromSessionID string
		projectID     string
		fromSess      protocol.Session
		hasFromSess   bool
	)
	if !caller.IsAdmin {
		// Strictly bind sender identity from the verified peer token; ignore any forged FromSessionID.
		fromSessionID = strings.TrimSpace(caller.SessionID)
		projectID = strings.TrimSpace(caller.ProjectID)
		if reqProj := strings.TrimSpace(params.ProjectID); reqProj != "" && reqProj != projectID {
			return protocol.PeerSendResult{}, protocol.NewPeerScopeDeniedError(
				"cannot send peer message outside caller project",
				map[string]any{"caller_project_id": projectID, "project_id": reqProj},
			)
		}
		if s, err := c.store.GetSession(ctx, fromSessionID); err == nil {
			fromSess = s
			hasFromSess = true
		}
	} else {
		fromSessionID = strings.TrimSpace(params.FromSessionID)
		projectID = strings.TrimSpace(params.ProjectID)
		if fromSessionID != "" {
			s, err := c.store.GetSession(ctx, fromSessionID)
			if err != nil {
				return protocol.PeerSendResult{}, err
			}
			fromSess = s
			hasFromSess = true
			if projectID == "" {
				projectID = s.ProjectID
			} else if s.ProjectID != projectID {
				return protocol.PeerSendResult{}, protocol.NewPeerScopeDeniedError(
					"from_session_id does not belong to project_id",
					map[string]any{"from_session_id": fromSessionID, "project_id": projectID},
				)
			}
		}
	}

	toSessionID := strings.TrimSpace(params.ToSessionID)
	var (
		targetSess    protocol.Session
		hasTargetSess bool
	)
	if toSessionID != "" {
		s, err := c.store.GetSession(ctx, toSessionID)
		if err != nil {
			return protocol.PeerSendResult{}, err
		}
		targetSess = s
		hasTargetSess = true
		if projectID == "" {
			projectID = s.ProjectID
		} else if s.ProjectID != projectID {
			return protocol.PeerSendResult{}, protocol.NewPeerScopeDeniedError(
				"cannot send peer message across projects",
				map[string]any{
					"caller_project_id": projectID,
					"target_project_id": s.ProjectID,
					"to_session_id":     toSessionID,
				},
			)
		}
		if params.Wake && fromSessionID != "" && toSessionID == fromSessionID {
			return protocol.PeerSendResult{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"cannot wake self session",
				map[string]any{"session_id": fromSessionID},
			)
		}
	}

	if projectID == "" || fromSessionID == "" {
		return protocol.PeerSendResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"project_id and from_session_id are required",
			nil,
		)
	}

	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerSendResult{}, err
	}

	if policy.Policy == protocol.PeerPolicyOff {
		return protocol.PeerSendResult{}, protocol.NewPeerDisabledError(
			"peer collaboration is disabled by policy",
			map[string]any{"project_id": projectID},
		)
	}

	// Under ambient_read, silent mailbox messages to working peers are allowed, while wake requests are rejected.
	if params.Wake && policy.Policy == protocol.PeerPolicyAmbientRead {
		return protocol.PeerSendResult{}, protocol.NewPeerDisabledError(
			"peer wake is disabled under ambient_read policy",
			map[string]any{"project_id": projectID, "policy": string(policy.Policy)},
		)
	}

	// Only actively working sessions participate in unsolicited live peer collaboration.
	// Exception: an idle (non-archived, non-waiting-approval) peer that previously messaged
	// or armed a watch on caller holds a bounded one-shot wake lease for replies/handoffs.
	targetWorking := false
	if toSessionID != "" {
		working, status := c.checkTargetWorking(ctx, toSessionID, targetSess)
		targetWorking = working
		if !working {
			leasedIdle := status == protocol.SessionIdle &&
				(!hasTargetSess || !targetSess.Archived) &&
				c.hasActiveWakeLease(fromSessionID, toSessionID, params.ReplyToID, kind)
			if !leasedIdle {
				return protocol.PeerSendResult{}, protocol.NewPeerTargetNotWorkingError(toSessionID, status)
			}
		}
	}

	// Enforce hop-depth circuit breaker.
	callerHop := 0
	if c.orch != nil {
		callerHop = c.orch.ActiveTurnHopDepth(fromSessionID)
	}
	nextHop := callerHop + 1
	if nextHop > policy.MaxHopDepth {
		return protocol.PeerSendResult{}, protocol.NewPeerHopLimitError(policy.MaxHopDepth, nextHop)
	}

	// Broadcast (ToSessionID == "") never auto-wakes idle sessions.
	wantWake := params.Wake && toSessionID != ""

	// Enforce per-(from, to) wake cooldown rate limit atomically before requesting approval or waking.
	// Reserve the cooldown slot while holding c.mu to prevent concurrent wake races (TOCTOU),
	// and roll back the reservation if approval is denied or dispatch fails.
	pair := peerWakePair{fromSessionID: fromSessionID, toSessionID: toSessionID}
	var (
		wakeReserved   bool
		wakeDispatched bool
		prevWake       time.Time
		hadPrevWake    bool
		reservedAt     time.Time
	)
	if wantWake && policy.WakeCooldownSec > 0 {
		cooldown := time.Duration(policy.WakeCooldownSec) * time.Second
		now := c.now()
		c.mu.Lock()
		last, hasLast := c.lastWake[pair]
		if hasLast {
			if elapsed := now.Sub(last); elapsed < cooldown {
				c.mu.Unlock()
				retryAfter := int(math.Ceil((cooldown - elapsed).Seconds()))
				if retryAfter < 1 {
					retryAfter = 1
				}
				return protocol.PeerSendResult{}, protocol.NewPeerRateLimitedError(retryAfter, map[string]any{
					"from_session_id": fromSessionID,
					"to_session_id":   toSessionID,
				})
			}
		}
		prevWake = last
		hadPrevWake = hasLast
		reservedAt = now
		c.lastWake[pair] = reservedAt
		wakeReserved = true
		c.mu.Unlock()
	}
	defer func() {
		if !wakeReserved || wakeDispatched {
			return
		}
		c.mu.Lock()
		if cur, ok := c.lastWake[pair]; ok && cur.Equal(reservedAt) {
			if hadPrevWake {
				c.lastWake[pair] = prevWake
			} else {
				delete(c.lastWake, pair)
			}
		}
		c.mu.Unlock()
	}()

	// Under ask_on_wake, check session-level grant cache and anchor approval on callerSessionID.
	var approvalID string
	if wantWake && policy.Policy == protocol.PeerPolicyAskOnWake {
		c.mu.Lock()
		granted := c.wakeGrants[pair]
		c.mu.Unlock()

		if !granted {
			if c.approvals == nil {
				return protocol.PeerSendResult{}, protocol.NewPeerDisabledError(
					"approval queue unavailable for ask_on_wake policy",
					map[string]any{"from_session_id": fromSessionID, "to_session_id": toSessionID},
				)
			}
			var callerTurnID string
			if c.orch != nil {
				callerTurnID = c.orch.ActiveTurnID(fromSessionID)
			}
			targetLabel := toSessionID
			if hasTargetSess && strings.TrimSpace(targetSess.Title) != "" {
				targetLabel = fmt.Sprintf("%s (%s)", targetSess.Title, toSessionID)
			}
			aprRes, aprErr := c.approvals.RequestApproval(ctx, protocol.ApprovalRequest{
				SessionID:  fromSessionID, // MUST anchor on callerSessionID, never on targetSessionID!
				TurnID:     callerTurnID,
				Kind:       protocol.ApprovalCommand,
				Boundary:   protocol.BoundaryPeerWake,
				Command:    fmt.Sprintf("peer.wake %s -> %s: %s", fromSessionID, targetLabel, compactHandoffText(body, 120)),
				ReasonCode: "peer_wake",
				Options: []protocol.ApprovalDecision{
					protocol.DecisionApproveOnce,
					protocol.DecisionApproveSession,
					protocol.DecisionDeny,
				},
			})
			if aprErr != nil {
				return protocol.PeerSendResult{}, aprErr
			}
			approvalID = aprRes.ApprovalID
			switch aprRes.Decision {
			case protocol.DecisionApproveSession:
				c.mu.Lock()
				c.wakeGrants[pair] = true
				c.mu.Unlock()
			case protocol.DecisionApproveOnce:
			default:
				return protocol.PeerSendResult{}, protocol.NewPeerDisabledError(
					"peer wake denied by user",
					map[string]any{
						"approval_id":     approvalID,
						"from_session_id": fromSessionID,
						"to_session_id":   toSessionID,
					},
				)
			}
			// Re-verify target is still working (or holds an active idle wake lease) after
			// waiting on user approval so an unleased session that finished is never woken cold.
			working, status := c.checkTargetWorking(ctx, toSessionID, targetSess)
			targetWorking = working
			if !working {
				leasedIdle := status == protocol.SessionIdle &&
					(!hasTargetSess || !targetSess.Archived) &&
					c.hasActiveWakeLease(fromSessionID, toSessionID, params.ReplyToID, kind)
				if !leasedIdle {
					return protocol.PeerSendResult{}, protocol.NewPeerTargetNotWorkingError(toSessionID, status)
				}
			}
		}
	}

	msg := protocol.PeerMessage{
		ProjectID:     projectID,
		FromSessionID: fromSessionID,
		ToSessionID:   toSessionID,
		Kind:          kind,
		ReplyToID:     strings.TrimSpace(params.ReplyToID),
		Body:          body,
		Artifacts:     slices.Clone(params.Artifacts),
		HopDepth:      nextHop,
	}
	if hasFromSess {
		msg.FromTitle = fromSess.Title
		msg.FromHarness = fromSess.Harness
		if fromSess.SourceContext != nil {
			msg.FromBranch = strings.TrimSpace(fromSess.SourceContext.Branch)
		}
	}
	if msg.FromBranch == "" && c.presence != nil {
		if p, ok := c.presence.GetSessionPresence(fromSessionID); ok {
			msg.FromBranch = p.Branch
		}
	}
	if msg.FromBranch == "" && hasFromSess && strings.TrimSpace(fromSess.WorktreeID) != "" {
		if wt, wtErr := c.store.GetWorktree(ctx, fromSess.WorktreeID); wtErr == nil {
			msg.FromBranch = strings.TrimSpace(wt.Branch)
		}
	}
	if hasTargetSess {
		msg.ToTitle = targetSess.Title
		msg.ToHarness = targetSess.Harness
		if targetSess.SourceContext != nil {
			msg.ToBranch = strings.TrimSpace(targetSess.SourceContext.Branch)
		}
	}
	if toSessionID != "" && c.presence != nil {
		if p, ok := c.presence.GetSessionPresence(toSessionID); ok {
			if msg.ToHarness == "" {
				msg.ToHarness = p.Harness
			}
			if msg.ToBranch == "" {
				msg.ToBranch = strings.TrimSpace(p.Branch)
			}
		}
	}
	if msg.ToBranch == "" && hasTargetSess && strings.TrimSpace(targetSess.WorktreeID) != "" {
		if wt, wtErr := c.store.GetWorktree(ctx, targetSess.WorktreeID); wtErr == nil {
			msg.ToBranch = strings.TrimSpace(wt.Branch)
		}
	}

	persisted, err := c.store.InsertPeerMessage(ctx, msg)
	if err != nil {
		return protocol.PeerSendResult{}, err
	}
	persisted.FromTitle = msg.FromTitle
	persisted.FromHarness = msg.FromHarness
	persisted.FromBranch = msg.FromBranch
	persisted.ToTitle = msg.ToTitle
	persisted.ToHarness = msg.ToHarness
	persisted.ToBranch = msg.ToBranch

	// Cancel any peer.watch on recipient that would fire a duplicate wake when SendPeerMessage
	// is already waking/steering/queuing the recipient directly for this message.
	if wantWake && toSessionID != "" {
		c.cancelWatchesSupersededByDirectWake(toSessionID, fromSessionID, persisted.ReplyToID, kind)
	}

	// Persist & fan out EventPeerMessage over EventHub.
	anchorSessionID := toSessionID
	if anchorSessionID == "" {
		anchorSessionID = fromSessionID
	}
	if anchorSessionID != "" && c.hub != nil {
		if env, evErr := c.store.AppendEvent(ctx, anchorSessionID, "", protocol.EventPeerMessage, protocol.PeerMessagePayload{
			Message: persisted,
		}); evErr == nil {
			persisted.DeliveredSeq = env.Seq
			_ = c.store.UpdatePeerMessageDeliveredSeq(ctx, persisted.ID, env.Seq)
			c.hub.Publish(env)
		}
	}

	if params.MarkRead && persisted.ReplyToID != "" {
		_, _ = c.store.MarkPeerMessagesRead(ctx, projectID, fromSessionID, []string{persisted.ReplyToID})
		if cnt, cErr := c.store.CountUnreadPeerMessages(ctx, projectID, fromSessionID); cErr == nil && c.presence != nil {
			c.presence.SetUnreadCount(fromSessionID, cnt)
		}
	}

	// Grant the recipient a bounded one-shot reverse wake lease so it can reply/handoff
	// back to the sender even if the sender finishes its turn and returns to idle.
	if fromSessionID != "" && toSessionID != "" && fromSessionID != toSessionID {
		c.grantWakeLease(toSessionID, fromSessionID, persisted.ID, defaultPeerWakeLeaseTTL)
	}

	result := protocol.PeerSendResult{
		Message:    persisted,
		ApprovalID: approvalID,
	}

	if wantWake && c.orch != nil {
		peerPrompt := formatPeerMessagePrompt(persisted)
		dispatched := false

		if targetWorking && params.Steer && hasTargetSess && targetSess.Capabilities.CanSteer {
			if _, steerErr := c.orch.SteerPeerTurn(ctx, protocol.SteerTurnParams{
				SessionID:   toSessionID,
				Instruction: peerPrompt,
			}, nextHop); steerErr == nil {
				result.Steered = true
				dispatched = true
			} else if protocol.IsErrorCode(steerErr, protocol.ErrPeerTargetNotWorking) {
				targetWorking = false
			}
		}

		if !dispatched {
			qRes, qErr := c.orch.QueuePeerTurnIfWorking(ctx, protocol.QueueTurnParams{
				SessionID: toSessionID,
				Prompt:    peerPrompt,
			}, nextHop)
			if qErr == nil {
				if qRes.Position == 0 {
					result.Woke = true
				} else {
					result.Queued = true
				}
				dispatched = true
			} else if protocol.IsErrorCode(qErr, protocol.ErrPeerTargetNotWorking) &&
				(!hasTargetSess || !targetSess.Archived) &&
				(c.approvals == nil || !c.approvals.HasPending(toSessionID)) &&
				c.hasActiveWakeLease(fromSessionID, toSessionID, params.ReplyToID, kind) &&
				c.consumeWakeLease(fromSessionID, toSessionID) {
				if _, startErr := c.orch.StartPeerTurn(ctx, protocol.StartTurnParams{
					SessionID: toSessionID,
					Prompt:    peerPrompt,
				}, nextHop); startErr == nil {
					result.Woke = true
					dispatched = true
				} else if protocol.IsErrorCode(startErr, protocol.ErrSessionBusy) {
					qRes2, qErr2 := c.orch.QueuePeerTurnIfWorking(ctx, protocol.QueueTurnParams{
						SessionID: toSessionID,
						Prompt:    peerPrompt,
					}, nextHop)
					if qErr2 != nil {
						return result, qErr2
					}
					if qRes2.Position == 0 {
						result.Woke = true
					} else {
						result.Queued = true
					}
					dispatched = true
				} else {
					return result, startErr
				}
			} else {
				return result, qErr
			}
		}

		if dispatched {
			wakeDispatched = true
			if policy.WakeCooldownSec > 0 {
				now := c.now()
				c.mu.Lock()
				c.lastWake[pair] = now
				c.mu.Unlock()
			}
		}
	}

	return result, nil
}

// ListPeerMessages lists persisted mailbox messages for a session/project and optionally marks them read.
func (c *PeerCoordinator) ListPeerMessages(ctx context.Context, caller PeerCaller, params protocol.PeerMessagesParams) (protocol.PeerMessagesResult, error) {
	var (
		projectID string
		sessionID string
	)
	if !caller.IsAdmin {
		projectID = strings.TrimSpace(caller.ProjectID)
		sessionID = strings.TrimSpace(caller.SessionID)
		if reqProj := strings.TrimSpace(params.ProjectID); reqProj != "" && reqProj != projectID {
			return protocol.PeerMessagesResult{}, protocol.NewPeerScopeDeniedError(
				"cannot read peer messages from another project",
				map[string]any{"caller_project_id": projectID, "project_id": reqProj},
			)
		}
		policy, _, err := c.EffectivePolicy(ctx, projectID)
		if err != nil {
			return protocol.PeerMessagesResult{}, err
		}
		if policy.Policy == protocol.PeerPolicyOff {
			return protocol.PeerMessagesResult{}, protocol.NewPeerDisabledError(
				"peer collaboration is disabled by policy",
				map[string]any{"project_id": projectID},
			)
		}
	} else {
		projectID = strings.TrimSpace(params.ProjectID)
		sessionID = strings.TrimSpace(params.SessionID)
		if projectID == "" && sessionID != "" {
			sess, err := c.store.GetSession(ctx, sessionID)
			if err != nil {
				return protocol.PeerMessagesResult{}, err
			}
			projectID = sess.ProjectID
		}
	}

	msgs, err := c.store.ListPeerMessages(ctx, store.PeerMessageFilter{
		ProjectID:   projectID,
		SessionID:   sessionID,
		UnreadOnly:  params.UnreadOnly,
		IncludeSent: params.IncludeSent,
		Limit:       params.Limit,
	})
	if err != nil {
		return protocol.PeerMessagesResult{}, err
	}

	if params.MarkRead {
		ids := params.MessageIDs
		if len(ids) == 0 && len(msgs) > 0 {
			ids = make([]string, 0, len(msgs))
			for _, m := range msgs {
				if m.ReadAt == nil {
					ids = append(ids, m.ID)
				}
			}
		}
		if len(ids) > 0 || sessionID != "" {
			_, _ = c.store.MarkPeerMessagesRead(ctx, projectID, sessionID, ids)
		}
	}

	unreadCount := 0
	if sessionID != "" {
		if cnt, cErr := c.store.CountUnreadPeerMessages(ctx, projectID, sessionID); cErr == nil {
			unreadCount = cnt
			if c.presence != nil {
				c.presence.SetUnreadCount(sessionID, cnt)
			}
		}
	}

	return protocol.PeerMessagesResult{
		Messages:    msgs,
		UnreadCount: unreadCount,
	}, nil
}

// WaitForPeer reactively blocks via EventHub until targetSession enters idle/waiting_approval,
// completes a turn, receives a matching ReplyToID message, or TimeoutMS elapses (zero polling).
func (c *PeerCoordinator) WaitForPeer(ctx context.Context, caller PeerCaller, params protocol.PeerWaitParams) (protocol.PeerWaitResult, error) {
	var (
		callerSessionID string
		callerProjectID string
	)
	if !caller.IsAdmin {
		callerSessionID = strings.TrimSpace(caller.SessionID)
		callerProjectID = strings.TrimSpace(caller.ProjectID)
	} else {
		callerSessionID = strings.TrimSpace(params.CallerSessionID)
		if callerSessionID != "" {
			if s, err := c.store.GetSession(ctx, callerSessionID); err == nil {
				callerProjectID = s.ProjectID
			}
		}
	}

	targetID := strings.TrimSpace(params.TargetSessionID)
	replyToID := strings.TrimSpace(params.ReplyToID)
	if targetID == "" && replyToID == "" {
		return protocol.PeerWaitResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"target_session_id or reply_to_id is required",
			nil,
		)
	}

	if targetID != "" {
		targetSess, err := c.store.GetSession(ctx, targetID)
		if err != nil {
			return protocol.PeerWaitResult{}, err
		}
		if callerProjectID != "" && targetSess.ProjectID != callerProjectID {
			return protocol.PeerWaitResult{}, protocol.NewPeerScopeDeniedError(
				"cannot wait on peer session across projects",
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

	if callerProjectID != "" && !caller.IsAdmin {
		policy, _, err := c.EffectivePolicy(ctx, callerProjectID)
		if err != nil {
			return protocol.PeerWaitResult{}, err
		}
		if policy.Policy == protocol.PeerPolicyOff {
			return protocol.PeerWaitResult{}, protocol.NewPeerDisabledError(
				"peer collaboration is disabled by policy",
				map[string]any{"project_id": callerProjectID},
			)
		}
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
		return protocol.PeerWaitResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid peer.wait until condition %q", params.Until),
			map[string]any{"until": params.Until},
		)
	}

	timeout := defaultPeerWaitTimeout
	if params.TimeoutMS > 0 {
		timeout = time.Duration(params.TimeoutMS) * time.Millisecond
		if timeout > maxPeerWaitTimeout {
			timeout = maxPeerWaitTimeout
		}
	}

	// Subscribe to EventHub BEFORE checking initial state to avoid lost wakeups.
	sub, cancelSub := c.hub.Subscribe(nil)
	defer cancelSub()

	// Check already-persisted matching reply.
	if replyToID != "" && (until == "reply" || until == "any") {
		if replies, err := c.store.ListPeerMessages(ctx, store.PeerMessageFilter{
			ProjectID: callerProjectID,
			ReplyToID: replyToID,
			Limit:     10,
		}); err == nil {
			for i := range replies {
				m := replies[i]
				if targetID != "" && m.FromSessionID != targetID {
					continue
				}
				if callerSessionID != "" && m.ToSessionID != "" && m.ToSessionID != callerSessionID {
					continue
				}
				return protocol.PeerWaitResult{
					Matched: true,
					Reason:  "reply",
					Reply:   &m,
				}, nil
			}
		}
	}

	// Check if target is already in a waiting/idle state.
	if targetID != "" && (until == "idle" || until == "waiting_approval" || until == "any") {
		if c.presence != nil {
			c.presence.Sync(ctx)
		}
		running := c.orch != nil && c.orch.IsSessionRunning(targetID)
		pres := c.snapshotSessionPresence(ctx, targetID, "")
		if pres.Status == protocol.SessionWaitingApproval {
			return protocol.PeerWaitResult{
				Matched:  true,
				Reason:   string(protocol.SessionWaitingApproval),
				Presence: &pres,
			}, nil
		}
		if (until == "idle" || until == "any") && !running && (pres.Status == protocol.SessionIdle || pres.Status == protocol.SessionStopped) {
			res := protocol.PeerWaitResult{
				Matched:  true,
				Reason:   string(pres.Status),
				Presence: &pres,
			}
			c.enrichWaitResult(ctx, targetID, &res)
			return res, nil
		}
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	for {
		select {
		case <-ctx.Done():
			return protocol.PeerWaitResult{}, ctx.Err()

		case <-timer.C:
			var presPtr *protocol.PeerPresence
			if targetID != "" {
				p := c.snapshotSessionPresence(ctx, targetID, "")
				presPtr = &p
			}
			return protocol.PeerWaitResult{
				Matched:  false,
				TimedOut: true,
				Reason:   "timeout",
				Presence: presPtr,
			}, nil

		case env, ok := <-sub.Events():
			if !ok {
				return protocol.PeerWaitResult{
					Matched: false,
					Reason:  "hub_closed",
				}, nil
			}

			// 1. Match incoming peer reply message.
			if env.Type == protocol.EventPeerMessage && (until == "reply" || until == "any") {
				var p protocol.PeerMessagePayload
				if json.Unmarshal(env.Payload, &p) == nil {
					msg := p.Message
					if callerProjectID != "" && msg.ProjectID != callerProjectID {
						continue
					}
					if targetID != "" && msg.FromSessionID != targetID {
						continue
					}
					if callerSessionID != "" && msg.ToSessionID != "" && msg.ToSessionID != callerSessionID {
						continue
					}
					matched := false
					if replyToID != "" {
						matched = msg.ReplyToID == replyToID
					} else if targetID != "" {
						matched = callerSessionID == "" || msg.ToSessionID == callerSessionID || msg.ToSessionID == ""
					}
					if matched {
						return protocol.PeerWaitResult{
							Matched: true,
							Reason:  "reply",
							Reply:   &msg,
						}, nil
					}
				}
			}

			// 2. Match target session lifecycle transition.
			if targetID != "" && env.SessionID == targetID {
				switch env.Type {
				case protocol.EventTurnCompleted:
					if until == "turn_completed" || until == "idle" || until == "any" {
						p := c.snapshotSessionPresence(ctx, targetID, protocol.SessionIdle)
						reason := "turn_completed"
						if until == "idle" {
							reason = string(protocol.SessionIdle)
						}
						res := protocol.PeerWaitResult{
							Matched:  true,
							Reason:   reason,
							Presence: &p,
						}
						c.enrichWaitResult(ctx, targetID, &res)
						return res, nil
					}

				case protocol.EventApprovalRequested:
					if until == "idle" || until == "waiting_approval" || until == "any" {
						p := c.snapshotSessionPresence(ctx, targetID, protocol.SessionWaitingApproval)
						return protocol.PeerWaitResult{
							Matched:  true,
							Reason:   string(protocol.SessionWaitingApproval),
							Presence: &p,
						}, nil
					}

				case protocol.EventSessionError:
					if until == "idle" || until == "any" || until == "turn_completed" {
						p := c.snapshotSessionPresence(ctx, targetID, protocol.SessionError)
						res := protocol.PeerWaitResult{
							Matched:  true,
							Reason:   string(protocol.SessionError),
							Presence: &p,
						}
						c.enrichWaitResult(ctx, targetID, &res)
						return res, nil
					}

				case protocol.EventSessionUpdated:
					if until == "idle" || until == "any" {
						var updated protocol.Session
						if json.Unmarshal(env.Payload, &updated) == nil && updated.Status == protocol.SessionStopped {
							p := c.snapshotSessionPresence(ctx, targetID, protocol.SessionStopped)
							res := protocol.PeerWaitResult{
								Matched:  true,
								Reason:   string(protocol.SessionStopped),
								Presence: &p,
							}
							c.enrichWaitResult(ctx, targetID, &res)
							return res, nil
						}
					}
				}
			}
		}
	}
}

// UpdatePeerClaim declares or releases advisory file/glob claims for a session and
// immediately recomputes project file overlaps.
func (c *PeerCoordinator) UpdatePeerClaim(ctx context.Context, caller PeerCaller, params protocol.PeerClaimParams) (protocol.PeerClaimResult, error) {
	var (
		sessionID string
		projectID string
	)
	if !caller.IsAdmin {
		sessionID = strings.TrimSpace(caller.SessionID)
		projectID = strings.TrimSpace(caller.ProjectID)
		if reqProj := strings.TrimSpace(params.ProjectID); reqProj != "" && reqProj != projectID {
			return protocol.PeerClaimResult{}, protocol.NewPeerScopeDeniedError(
				"cannot update peer claims in another project",
				map[string]any{"caller_project_id": projectID, "project_id": reqProj},
			)
		}
	} else {
		sessionID = strings.TrimSpace(params.SessionID)
		projectID = strings.TrimSpace(params.ProjectID)
		if sessionID == "" {
			return protocol.PeerClaimResult{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"session_id is required",
				nil,
			)
		}
		sess, err := c.store.GetSession(ctx, sessionID)
		if err != nil {
			return protocol.PeerClaimResult{}, err
		}
		if projectID == "" {
			projectID = sess.ProjectID
		} else if sess.ProjectID != projectID {
			return protocol.PeerClaimResult{}, protocol.NewPeerScopeDeniedError(
				"session does not belong to project",
				map[string]any{"session_id": sessionID, "project_id": projectID},
			)
		}
	}

	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerClaimResult{}, err
	}
	if policy.Policy == protocol.PeerPolicyOff && !caller.IsAdmin {
		return protocol.PeerClaimResult{}, protocol.NewPeerDisabledError(
			"peer collaboration is disabled by policy",
			map[string]any{"project_id": projectID},
		)
	}

	if params.Release {
		if _, err := c.store.ReleasePeerClaims(ctx, projectID, sessionID, params.Paths); err != nil {
			return protocol.PeerClaimResult{}, err
		}
	} else {
		if len(params.Paths) == 0 {
			return protocol.PeerClaimResult{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"paths must not be empty when declaring peer claims",
				nil,
			)
		}
		for _, p := range params.Paths {
			if strings.TrimSpace(p) == "" {
				continue
			}
			if _, err := c.store.UpsertPeerClaim(ctx, protocol.PeerClaim{
				ProjectID: projectID,
				SessionID: sessionID,
				PathGlob:  p,
				Note:      params.Note,
			}); err != nil {
				return protocol.PeerClaimResult{}, err
			}
		}
	}

	var overlaps []protocol.FileOverlap
	if c.presence != nil {
		c.presence.Sync(ctx)
		overlaps = c.presence.SyncClaims(ctx, projectID, sessionID)
	}

	claims, err := c.store.ListPeerClaims(ctx, projectID, "")
	if err != nil {
		return protocol.PeerClaimResult{}, err
	}

	return protocol.PeerClaimResult{
		Claims:   claims,
		Overlaps: overlaps,
	}, nil
}

// ListPeerHarnesses returns the structured harness catalog (models & effort tiers,
// with host BinaryPath scrubbed) visible to the caller within its project scope.
func (c *PeerCoordinator) ListPeerHarnesses(
	ctx context.Context,
	caller PeerCaller,
	params protocol.PeerHarnessesParams,
) (protocol.PeerHarnessesResult, error) {
	var projectID string
	if !caller.IsAdmin {
		projectID = strings.TrimSpace(caller.ProjectID)
		if reqProj := strings.TrimSpace(params.ProjectID); reqProj != "" && reqProj != projectID {
			return protocol.PeerHarnessesResult{}, protocol.NewPeerScopeDeniedError(
				"peer cannot query harnesses for another project",
				map[string]any{"caller_project_id": projectID, "project_id": reqProj},
			)
		}
	} else {
		projectID = strings.TrimSpace(params.ProjectID)
	}

	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerHarnessesResult{}, err
	}
	if policy.Policy == protocol.PeerPolicyOff {
		return protocol.PeerHarnessesResult{}, protocol.NewPeerDisabledError(
			"peer collaboration is disabled by policy",
			map[string]any{"project_id": projectID},
		)
	}

	filter := protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
	if filter != "" && (!filter.Valid() || filter == protocol.HarnessPTY) {
		return protocol.PeerHarnessesResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("unsupported structured harness %q", params.Harness),
			map[string]any{"harness": string(params.Harness)},
		)
	}

	if c.orch == nil {
		return protocol.PeerHarnessesResult{Harnesses: []protocol.HarnessInfo{}}, nil
	}
	harnesses, err := c.orch.ListHarnessesForPeer(ctx, filter, params.Refresh)
	if err != nil {
		return protocol.PeerHarnessesResult{}, err
	}
	return protocol.PeerHarnessesResult{Harnesses: harnesses}, nil
}

// ListPeerRoles returns all configured model roles resolved against live host catalogs
// for peer delegation (`skeind peer roles`), enforcing project scope and peer policy.
func (c *PeerCoordinator) ListPeerRoles(
	ctx context.Context,
	caller PeerCaller,
	params protocol.PeerRolesParams,
) (protocol.PeerRolesResult, error) {
	var projectID string
	if !caller.IsAdmin {
		projectID = strings.TrimSpace(caller.ProjectID)
		if reqProj := strings.TrimSpace(params.ProjectID); reqProj != "" && reqProj != projectID {
			return protocol.PeerRolesResult{}, protocol.NewPeerScopeDeniedError(
				"peer cannot query roles for another project",
				map[string]any{"caller_project_id": projectID, "project_id": reqProj},
			)
		}
	} else {
		projectID = strings.TrimSpace(params.ProjectID)
	}

	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerRolesResult{}, err
	}
	if policy.Policy == protocol.PeerPolicyOff {
		return protocol.PeerRolesResult{}, protocol.NewPeerDisabledError(
			"peer collaboration is disabled by policy",
			map[string]any{"project_id": projectID},
		)
	}

	if c.roleMgr == nil {
		return protocol.PeerRolesResult{Roles: []protocol.ResolvedModelRole{}}, nil
	}
	roles, err := c.roleMgr.ListPeerRoles(ctx)
	if err != nil {
		return protocol.PeerRolesResult{}, err
	}
	return protocol.PeerRolesResult{Roles: roles}, nil
}

// SpawnPeerSession spawns a managed child session within the caller's project enforcing
// policy, role resolution, leaf-worker anti-recursion, worktree isolation, monotonic
// access-mode clamping, catalog model/effort validation, lineage/hop-depth and atomic
// active concurrency fan-out caps, caller-anchored ask_on_wake approval, parent subagent
// running card telemetry + auto-sleep watcher, and atomic rollback on dispatch failure.
func (c *PeerCoordinator) SpawnPeerSession(
	ctx context.Context,
	caller PeerCaller,
	params protocol.PeerSpawnParams,
) (protocol.PeerSpawnResult, error) {
	notifyParent := params.NotifyParent != nil && *params.NotifyParent
	return c.spawnPeerSessionInternal(ctx, caller, params, peerSpawnOptions{
		notifyParentOnSettled: notifyParent,
	})
}

// DispatchDirectRole executes a user-initiated `@<role> <task>` direct dispatch by
// spawning the role's target child session directly (bypassing agent-spawn policy gates
// and ask_on_wake approval prompts since the human explicitly invoked `@<role>`), forwarding
// any non-role attachments, prepending compact prior parent conversation context when the
// parent session already has history, emitting the native parent subagent WorkLogEntry card,
// and signaling Handle.Done strictly after the subagent watcher settles the card.
func (c *PeerCoordinator) DispatchDirectRole(
	ctx context.Context,
	req DirectRoleDispatchRequest,
) (DirectRoleDispatchHandle, error) {
	if c == nil {
		return DirectRoleDispatchHandle{}, protocol.NewRPCError(
			protocol.CodeInternalError,
			protocol.ErrInternal,
			"peer coordinator is unavailable",
			nil,
		)
	}
	roleSlug := protocol.CanonicalRoleName(req.Role)
	if roleSlug == "" || roleSlug == protocol.BuiltinRoleDefault {
		return DirectRoleDispatchHandle{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid direct dispatch role %q", req.Role),
			map[string]any{"role": req.Role},
		)
	}

	taskPrompt := strings.TrimSpace(req.Prompt)
	childPrompt := taskPrompt
	if parentCtx := c.buildDirectRoleParentContext(ctx, req.ParentSessionID, req.ParentTurnID); parentCtx != "" {
		if childPrompt != "" {
			childPrompt = parentCtx + "\n\n" + childPrompt
		} else {
			childPrompt = parentCtx
		}
	}

	doneCh := make(chan DirectRoleDispatchOutcome, 1)
	var sendOnce sync.Once
	deliverOutcome := func(out subagentTurnOutcome) {
		sendOnce.Do(func() {
			stopReason := strings.ToLower(strings.TrimSpace(out.StopReason))
			switch stopReason {
			case "cancelled", "error", "end_turn":
			case "":
				stopReason = "end_turn"
			default:
				stopReason = "end_turn"
			}
			doneCh <- DirectRoleDispatchOutcome{
				ChildSessionID: out.ChildSessionID,
				Role:           roleSlug,
				Harness:        out.Harness,
				Model:          out.Model,
				FinalReply:     out.FinalReply,
				ChangedFiles:   slices.Clone(out.ChangedFiles),
				StopReason:     stopReason,
				ErrorMessage:   out.ErrorMessage,
				DurationMs:     out.DurationMs,
			}
			close(doneCh)
		})
	}

	res, err := c.spawnPeerSessionInternal(ctx, PeerCaller{IsAdmin: true}, protocol.PeerSpawnParams{
		ProjectID:     strings.TrimSpace(req.ProjectID),
		FromSessionID: strings.TrimSpace(req.ParentSessionID),
		Role:          roleSlug,
		Prompt:        childPrompt,
	}, peerSpawnOptions{
		bypassPeerPolicy: true,
		parentTurnID:     strings.TrimSpace(req.ParentTurnID),
		attachments:      slices.Clone(req.Attachments),
		cardPrompt:       taskPrompt,
		onWatcherSettled: deliverOutcome,
	})
	if err != nil {
		return DirectRoleDispatchHandle{}, err
	}
	return DirectRoleDispatchHandle{
		ChildSessionID: res.Session.ID,
		Done:           doneCh,
	}, nil
}

func (c *PeerCoordinator) buildDirectRoleParentContext(
	ctx context.Context,
	parentSessionID string,
	excludeTurnID string,
) string {
	parentSessionID = strings.TrimSpace(parentSessionID)
	excludeTurnID = strings.TrimSpace(excludeTurnID)
	if c == nil || c.store == nil || parentSessionID == "" {
		return ""
	}
	events, err := replayAllSessionEvents(ctx, c.store, parentSessionID, 0)
	if err != nil || len(events) == 0 {
		return ""
	}

	hasPriorHistory := false
	currentTurnPrompt := ""
	for _, env := range events {
		if excludeTurnID != "" && env.TurnID == excludeTurnID {
			if env.Type == protocol.EventTurnStarted && currentTurnPrompt == "" {
				var p protocol.TurnStartedPayload
				if json.Unmarshal(env.Payload, &p) == nil {
					currentTurnPrompt = strings.TrimSpace(sanitizeHandoffText(p.Prompt))
				}
			}
			continue
		}
		switch env.Type {
		case protocol.EventTurnStarted,
			protocol.EventMessageCompleted,
			protocol.EventTurnSteered,
			protocol.EventPlanUpdated:
			hasPriorHistory = true
		case protocol.EventWorkLogEntry:
			var p protocol.WorkLogPayload
			if json.Unmarshal(env.Payload, &p) == nil && p.Subagent != nil {
				hasPriorHistory = true
			}
		}
	}
	if !hasPriorHistory {
		return ""
	}

	packet, err := BuildContextHandoff(ctx, c.store, HandoffBuildOptions{
		SourceSessionID: parentSessionID,
		Mode:            HandoffModeFull,
		TokenCap:        600,
	})
	if err != nil || strings.TrimSpace(packet.PromptText) == "" {
		return ""
	}
	body := extractMentionDigestBody(packet.PromptText)
	if body == "" {
		return ""
	}
	if currentTurnPrompt != "" {
		body = stripTrailingCurrentTurnFromDigest(body, currentTurnPrompt)
	}
	body = strings.TrimSpace(body)
	if body == "" {
		return ""
	}
	body = truncateUTF8Bytes(body, maxDirectRoleParentContextBytes)
	body = strings.ReplaceAll(body, "</parent_session_context>", `<\/parent_session_context>`)
	return "<parent_session_context>\n" + body + "\n</parent_session_context>"
}

func stripTrailingCurrentTurnFromDigest(digest, currentPrompt string) string {
	needle := compactHandoffText(currentPrompt, handoffCompactMaxRunes)
	if needle == "" {
		return digest
	}
	lines := strings.Split(digest, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		trimmed := strings.TrimSpace(lines[i])
		if strings.Contains(trimmed, needle) && (strings.Contains(trimmed, "user") || strings.HasPrefix(trimmed, "-")) {
			lines = append(lines[:i], lines[i+1:]...)
			break
		}
	}
	return strings.Join(lines, "\n")
}

func (c *PeerCoordinator) spawnPeerSessionInternal(
	ctx context.Context,
	caller PeerCaller,
	params protocol.PeerSpawnParams,
	opts peerSpawnOptions,
) (protocol.PeerSpawnResult, error) {
	// 1. Identity & project binding.
	var (
		fromSessionID string
		projectID     string
		callerSess    *protocol.Session
	)
	if !caller.IsAdmin {
		fromSessionID = strings.TrimSpace(caller.SessionID)
		projectID = strings.TrimSpace(caller.ProjectID)
		if reqProj := strings.TrimSpace(params.ProjectID); reqProj != "" && reqProj != projectID {
			return protocol.PeerSpawnResult{}, protocol.NewPeerScopeDeniedError(
				"cannot spawn peer session outside caller project",
				map[string]any{"caller_project_id": projectID, "project_id": reqProj},
			)
		}
		if fromSessionID == "" || projectID == "" {
			return protocol.PeerSpawnResult{}, protocol.NewPeerScopeDeniedError(
				"peer caller session and project scope are required",
				nil,
			)
		}
		s, err := c.store.GetSession(ctx, fromSessionID)
		if err != nil {
			return protocol.PeerSpawnResult{}, err
		}
		if strings.TrimSpace(s.ProjectID) != projectID {
			return protocol.PeerSpawnResult{}, protocol.NewPeerScopeDeniedError(
				"caller session does not belong to caller project",
				map[string]any{"from_session_id": fromSessionID, "project_id": projectID},
			)
		}
		callerSess = &s
	} else {
		fromSessionID = strings.TrimSpace(params.FromSessionID)
		projectID = strings.TrimSpace(params.ProjectID)
		if fromSessionID != "" {
			s, err := c.store.GetSession(ctx, fromSessionID)
			if err != nil {
				return protocol.PeerSpawnResult{}, err
			}
			if projectID == "" {
				projectID = s.ProjectID
			} else if strings.TrimSpace(s.ProjectID) != projectID {
				return protocol.PeerSpawnResult{}, protocol.NewPeerScopeDeniedError(
					"from_session_id does not belong to project_id",
					map[string]any{"from_session_id": fromSessionID, "project_id": projectID},
				)
			}
			callerSess = &s
		}
		if projectID == "" {
			return protocol.PeerSpawnResult{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				"project_id or from_session_id is required",
				nil,
			)
		}
	}

	// 2. Policy check (spawning is an active action; requires ask_on_wake or auto_collaborate).
	// Human-initiated direct `@role` dispatch bypasses agent-spawn policy gates.
	policy, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerSpawnResult{}, err
	}
	if !opts.bypassPeerPolicy && (policy.Policy == protocol.PeerPolicyOff || policy.Policy == protocol.PeerPolicyAmbientRead) {
		return protocol.PeerSpawnResult{}, protocol.NewPeerDisabledError(
			fmt.Sprintf("peer spawn is disabled under %s policy", policy.Policy),
			map[string]any{"project_id": projectID, "policy": string(policy.Policy)},
		)
	}

	// 2b. Leaf-worker anti-recursion guard: ephemeral/leaf subagents cannot spawn grandchildren.
	if callerSess != nil && (callerSess.Ephemeral || c.isLeafWorker(fromSessionID)) {
		return protocol.PeerSpawnResult{}, protocol.NewPeerHopLimitError(policy.MaxHopDepth, policy.MaxHopDepth+1)
	}

	// 3. Role or explicit Harness validation.
	// Child sessions spawned from a parent session default to ephemeral subagents
	// (hidden from the main sidebar, surfaced inside the parent's Colleague Card UI,
	// and auto-slept on completion) so standalone sidebar child sessions appear only
	// when explicitly requested via `--keep-open` (`ephemeral=false`) or an explicit
	// non-ephemeral subagent role configuration.
	roleName := protocol.NormalizeRoleName(params.Role)
	var (
		harness               protocol.HarnessKind
		roleDefaultModel      string
		roleDefaultEffort     string
		roleDefaultAccessMode protocol.AccessMode
		ephemeral             bool
	)
	if roleName != "" {
		if c.roleMgr == nil {
			return protocol.PeerSpawnResult{}, protocol.NewRPCError(
				protocol.CodeNotFound,
				protocol.ErrRoleNotFound,
				fmt.Sprintf("model role %q is unavailable (role manager not configured)", roleName),
				map[string]any{"role": roleName},
			)
		}
		resolvedRole, roleErr := c.roleMgr.ResolveForSpawn(ctx, roleName)
		if roleErr != nil {
			return protocol.PeerSpawnResult{}, roleErr
		}
		roleName = resolvedRole.Name
		harness = resolvedRole.EffectiveTarget.Harness
		roleDefaultModel = resolvedRole.EffectiveTarget.Model
		roleDefaultEffort = resolvedRole.EffectiveTarget.Effort
		roleDefaultAccessMode = resolvedRole.AccessMode
		ephemeral = resolvedRole.Ephemeral
		if fromSessionID != "" && roleName == protocol.BuiltinRoleDefault {
			// `default` is the top-level main session preset (ephemeral=false for new
			// root sessions), never an implicit opt-in for a visible sidebar child.
			ephemeral = true
		}
		if params.Ephemeral != nil {
			ephemeral = *params.Ephemeral
		}
	} else {
		harness = protocol.HarnessKind(strings.TrimSpace(string(params.Harness)))
		if !harness.Valid() || harness == protocol.HarnessPTY {
			return protocol.PeerSpawnResult{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("unsupported structured session harness %q", params.Harness),
				map[string]any{"harness": string(params.Harness)},
			)
		}
		if fromSessionID != "" {
			ephemeral = true
		}
		if params.Ephemeral != nil {
			ephemeral = *params.Ephemeral
		}
	}
	markLeafWorker := ephemeral || (params.LeafWorker != nil && *params.LeafWorker)

	// 4. Worktree validation & default inheritance from caller.
	targetWorktreeID := strings.TrimSpace(params.WorktreeID)
	worktreeBranch := strings.TrimSpace(params.WorktreeBranch)
	baseBranch := strings.TrimSpace(params.BaseBranch)
	if targetWorktreeID != "" && params.CreateWorktree {
		return protocol.PeerSpawnResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			"worktree_id and create_worktree are mutually exclusive",
			nil,
		)
	}
	if targetWorktreeID != "" {
		wt, wtErr := c.store.GetWorktree(ctx, targetWorktreeID)
		if wtErr != nil {
			return protocol.PeerSpawnResult{}, wtErr
		}
		if strings.TrimSpace(wt.ProjectID) != projectID {
			return protocol.PeerSpawnResult{}, protocol.NewPeerScopeDeniedError(
				"cannot spawn session into worktree of another project",
				map[string]any{
					"caller_project_id":   projectID,
					"worktree_project_id": wt.ProjectID,
					"worktree_id":         wt.ID,
				},
			)
		}
	} else if params.CreateWorktree {
		if proj, pErr := c.store.GetProject(ctx, projectID); pErr == nil && !proj.IsGit() {
			return protocol.PeerSpawnResult{}, gitRequiredRPCError("worktree.create", proj.ID)
		}
		if worktreeBranch != "" {
			if err := worktree.ValidateBranchName(worktreeBranch); err != nil {
				return protocol.PeerSpawnResult{}, err
			}
		}
		if baseBranch != "" {
			if err := worktree.ValidateBaseRef(baseBranch); err != nil {
				return protocol.PeerSpawnResult{}, err
			}
		}
	} else if callerSess != nil && strings.TrimSpace(callerSess.WorktreeID) != "" {
		targetWorktreeID = strings.TrimSpace(callerSess.WorktreeID)
	}

	// 5. Monotonic AccessMode validation & privilege clamp.
	explicitMode := protocol.AccessMode(strings.TrimSpace(string(params.AccessMode)))
	targetMode := explicitMode
	if targetMode == "" && roleDefaultAccessMode != "" {
		targetMode = roleDefaultAccessMode
	}
	if targetMode == "" {
		if callerSess != nil && callerSess.AccessMode != "" {
			targetMode = callerSess.AccessMode
		} else {
			targetMode = protocol.AccessFullAuto
		}
	}
	targetRank, validTargetMode := accessModeRank(targetMode)
	if !validTargetMode {
		return protocol.PeerSpawnResult{}, protocol.NewRPCError(
			protocol.CodeInvalidParams,
			protocol.ErrInvalidParams,
			fmt.Sprintf("invalid access_mode %q", params.AccessMode),
			map[string]any{"access_mode": string(params.AccessMode)},
		)
	}
	if !caller.IsAdmin && callerSess != nil {
		callerMode := callerSess.AccessMode
		if callerMode == "" {
			callerMode = protocol.AccessFullAuto
		}
		callerRank, ok := accessModeRank(callerMode)
		if !ok {
			callerRank = 1
		}
		if targetRank > callerRank {
			if explicitMode != "" {
				return protocol.PeerSpawnResult{}, protocol.NewPeerScopeDeniedError(
					fmt.Sprintf("cannot spawn child with higher access_mode %q than caller %q", targetMode, callerMode),
					map[string]any{
						"caller_access_mode": string(callerMode),
						"target_access_mode": string(targetMode),
					},
				)
			}
			// Role default exceeded caller's access mode; clamp monotonically to caller's privilege.
			targetMode = callerMode
		}
	}

	// 6. ReasoningEffort & Model validation against current harness catalog.
	requestedModel := strings.TrimSpace(params.Model)
	if requestedModel == "" {
		requestedModel = roleDefaultModel
	}
	requestedEffort := strings.TrimSpace(params.ReasoningEffort)
	if requestedEffort == "" {
		requestedEffort = roleDefaultEffort
	}
	if requestedEffort != "" {
		normalized := adapter.NormalizeEffortLevel(requestedEffort)
		if normalized == "" {
			return protocol.PeerSpawnResult{}, protocol.NewRPCError(
				protocol.CodeInvalidParams,
				protocol.ErrInvalidParams,
				fmt.Sprintf("invalid reasoning_effort %q (supported canonical levels: none, off, minimal, low, medium, high, xhigh, max, ultra)", requestedEffort),
				map[string]any{"reasoning_effort": requestedEffort},
			)
		}
		requestedEffort = normalized
	}

	if c.orch == nil {
		return protocol.PeerSpawnResult{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"orchestrator is unavailable",
			nil,
		)
	}
	harnesses, hErr := c.orch.ListHarnessesForPeer(ctx, harness, false)
	if hErr != nil {
		return protocol.PeerSpawnResult{}, hErr
	}
	if len(harnesses) == 0 {
		return protocol.PeerSpawnResult{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("no driver registered for harness %q", harness),
			map[string]any{"harness": string(harness)},
		)
	}
	hi := harnesses[0]
	if !hi.Available {
		return protocol.PeerSpawnResult{}, protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			fmt.Sprintf("harness %q is not available on this host", harness),
			map[string]any{"harness": string(harness)},
		)
	}

	resolvedModel := requestedModel
	if hi.CatalogStatus == CatalogStatusReady && len(hi.Models) > 0 {
		var matchedModel *protocol.ModelInfo
		if resolvedModel != "" {
			for i := range hi.Models {
				if hi.Models[i].ID == resolvedModel {
					matchedModel = &hi.Models[i]
					break
				}
			}
			if matchedModel == nil {
				for i := range hi.Models {
					if strings.EqualFold(hi.Models[i].ID, resolvedModel) ||
						strings.EqualFold(strings.TrimSpace(hi.Models[i].DisplayName), resolvedModel) {
						matchedModel = &hi.Models[i]
						resolvedModel = hi.Models[i].ID
						break
					}
				}
			}
			if matchedModel == nil {
				preview := make([]string, 0, min(8, len(hi.Models)))
				for i := 0; i < len(hi.Models) && i < 8; i++ {
					preview = append(preview, hi.Models[i].ID)
				}
				suffix := ""
				if len(hi.Models) > len(preview) {
					suffix = fmt.Sprintf(" (+%d more)", len(hi.Models)-len(preview))
				}
				return protocol.PeerSpawnResult{}, protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrInvalidParams,
					fmt.Sprintf("unknown model %q for harness %q (available: %s%s)", requestedModel, harness, strings.Join(preview, ", "), suffix),
					map[string]any{
						"harness":          string(harness),
						"model":            requestedModel,
						"available_models": preview,
					},
				)
			}
		} else {
			for i := range hi.Models {
				if hi.Models[i].Default {
					matchedModel = &hi.Models[i]
					break
				}
			}
			if matchedModel == nil {
				matchedModel = &hi.Models[0]
			}
		}

		if requestedEffort != "" && matchedModel != nil && len(matchedModel.Efforts) > 0 {
			supported := false
			for _, eff := range matchedModel.Efforts {
				if adapter.NormalizeEffortLevel(eff) == requestedEffort || strings.EqualFold(strings.TrimSpace(eff), requestedEffort) {
					supported = true
					break
				}
			}
			if !supported {
				return protocol.PeerSpawnResult{}, protocol.NewRPCError(
					protocol.CodeInvalidParams,
					protocol.ErrInvalidParams,
					fmt.Sprintf("reasoning_effort %q is not supported by model %q on harness %q (supported: %s)",
						requestedEffort, matchedModel.ID, harness, strings.Join(matchedModel.Efforts, ", ")),
					map[string]any{
						"harness":           string(harness),
						"model":             matchedModel.ID,
						"reasoning_effort":  requestedEffort,
						"supported_efforts": slices.Clone(matchedModel.Efforts),
					},
				)
			}
		}
	}

	// 7. Depth & pre-approval active concurrency capacity check.
	lineageDepth := 0
	if fromSessionID != "" {
		lineageDepth = c.computeLineageDepth(ctx, fromSessionID, policy.MaxHopDepth+2)
	}
	callerHop := 0
	if fromSessionID != "" {
		callerHop = c.orch.ActiveTurnHopDepth(fromSessionID)
	}
	nextHop := max(callerHop, lineageDepth) + 1
	if nextHop > policy.MaxHopDepth {
		return protocol.PeerSpawnResult{}, protocol.NewPeerHopLimitError(policy.MaxHopDepth, nextHop)
	}

	if _, capErr := c.checkSpawnCapacity(ctx, projectID, fromSessionID, false); capErr != nil {
		return protocol.PeerSpawnResult{}, capErr
	}

	// 8. Caller-anchored ask_on_wake approval gated on BoundaryPeerSpawn.
	// Bypassed when the human user directly invoked `@role`.
	if !opts.bypassPeerPolicy && policy.Policy == protocol.PeerPolicyAskOnWake && fromSessionID != "" {
		grantKey := peerSpawnGrantKey{
			fromSessionID: fromSessionID,
			targetHarness: harness,
		}
		c.mu.Lock()
		granted := c.spawnGrants[grantKey]
		c.mu.Unlock()

		if !granted {
			if c.approvals == nil {
				return protocol.PeerSpawnResult{}, protocol.NewPeerDisabledError(
					"approval queue unavailable for ask_on_wake policy",
					map[string]any{"from_session_id": fromSessionID, "harness": string(harness)},
				)
			}
			callerTurnID := c.orch.ActiveTurnID(fromSessionID)
			cmdDesc := formatPeerSpawnApprovalCommand(roleName, harness, resolvedModel, requestedEffort, ephemeral, params.CreateWorktree, worktreeBranch, params.Prompt)
			aprRes, aprErr := c.approvals.RequestApproval(ctx, protocol.ApprovalRequest{
				SessionID:  fromSessionID, // MUST anchor on caller session!
				TurnID:     callerTurnID,
				Kind:       protocol.ApprovalCommand,
				Boundary:   protocol.BoundaryPeerSpawn,
				Command:    cmdDesc,
				ReasonCode: "peer_spawn",
				Options: []protocol.ApprovalDecision{
					protocol.DecisionApproveOnce,
					protocol.DecisionApproveSession,
					protocol.DecisionDeny,
				},
			})
			if aprErr != nil {
				return protocol.PeerSpawnResult{}, aprErr
			}
			switch aprRes.Decision {
			case protocol.DecisionApproveSession:
				c.mu.Lock()
				c.spawnGrants[grantKey] = true
				c.mu.Unlock()
			case protocol.DecisionApproveOnce:
			default:
				return protocol.PeerSpawnResult{}, protocol.NewPeerDisabledError(
					"peer spawn denied by user",
					map[string]any{
						"approval_id":     aprRes.ApprovalID,
						"from_session_id": fromSessionID,
						"harness":         string(harness),
					},
				)
			}
		}
	}

	// 8b. Atomic Zero-TOCTOU active concurrency slot reservation (no 5s spawn cooldown!).
	spawnSlot, capErr := c.checkSpawnCapacity(ctx, projectID, fromSessionID, true)
	if capErr != nil {
		return protocol.PeerSpawnResult{}, capErr
	}
	var releaseSlotOnce sync.Once
	releaseSlot := func() {
		releaseSlotOnce.Do(func() {
			c.releaseSpawnSlot(spawnSlot)
		})
	}
	defer releaseSlot()

	// 9. Atomic create + optional initial prompt dispatch + PeerMsgSpawn audit/fanout
	//    + unified parent subagent worklog card & background auto-sleep watcher.
	trimmedPrompt := strings.TrimSpace(params.Prompt)
	cardPrompt := strings.TrimSpace(opts.cardPrompt)
	if cardPrompt == "" {
		cardPrompt = trimmedPrompt
	}
	childTitle := strings.TrimSpace(params.Title)
	if childTitle == "" && (cardPrompt != "" || len(opts.attachments) > 0) {
		if derived := protocol.DeriveSessionAutoTitle(cardPrompt, opts.attachments, strings.TrimSpace(params.Locale)); derived != "" {
			childTitle = derived
		}
	}

	child, autoWT, autoRepoRoot, branchCreated, err := c.orch.CreateSessionWithOptions(ctx, protocol.CreateSessionParams{
		ProjectID:       projectID,
		ParentSessionID: fromSessionID,
		Role:            roleName,
		Ephemeral:       ephemeral,
		WorktreeID:      targetWorktreeID,
		CreateWorktree:  params.CreateWorktree,
		WorktreeBranch:  worktreeBranch,
		BaseBranch:      baseBranch,
		Title:           childTitle,
		Locale:          strings.TrimSpace(params.Locale),
		Harness:         harness,
		Model:           resolvedModel,
		ReasoningEffort: requestedEffort,
		AccessMode:      targetMode,
	}, params.CreateWorktree)
	if err != nil {
		return protocol.PeerSpawnResult{}, err
	}
	// Bind child.ID onto the reserved slot immediately so once StartPeerTurn marks child
	// active in Orchestrator/SQLite, concurrent checkSpawnCapacity calls deduplicate by
	// child.ID and can never double-count this spawn.
	c.bindSpawnSlotChild(spawnSlot, child.ID)
	if markLeafWorker {
		c.setLeafWorker(child.ID)
	}

	var (
		watchSub       *Subscription
		cancelWatchSub func()
	)
	rollbackChild := func() {
		if cancelWatchSub != nil {
			cancelWatchSub()
			cancelWatchSub = nil
		}
		c.orch.RollbackSpawnedSession(ctx, child.ID, autoRepoRoot, autoWT, branchCreated)
		if c.presence != nil {
			c.presence.NotifySessionRemoved(child.ID)
		}
	}

	spawnBody := cardPrompt
	if spawnBody == "" {
		spawnBody = fmt.Sprintf("Spawned %s session %s", child.Harness, child.ID)
		if child.Model != "" {
			spawnBody += " (" + child.Model + ")"
		}
	}

	msgID, idErr := randomPrefixedID("pmsg_")
	if idErr != nil {
		rollbackChild()
		return protocol.PeerSpawnResult{}, idErr
	}

	now := c.now()
	spawnMsg := protocol.PeerMessage{
		ID:            msgID,
		ProjectID:     projectID,
		FromSessionID: fromSessionID,
		ToSessionID:   child.ID,
		ToTitle:       child.Title,
		Kind:          protocol.PeerMsgSpawn,
		Body:          spawnBody,
		Artifacts:     slices.Clone(params.Artifacts),
		HopDepth:      nextHop,
		ReadAt:        &now,
		CreatedAt:     now,
	}
	if callerSess != nil {
		spawnMsg.FromTitle = callerSess.Title
		spawnMsg.FromHarness = callerSess.Harness
		if callerSess.SourceContext != nil {
			spawnMsg.FromBranch = strings.TrimSpace(callerSess.SourceContext.Branch)
		}
	}
	if spawnMsg.FromBranch == "" && fromSessionID != "" && c.presence != nil {
		if p, ok := c.presence.GetSessionPresence(fromSessionID); ok {
			spawnMsg.FromBranch = p.Branch
		}
	}

	parentTurnID := strings.TrimSpace(opts.parentTurnID)
	if parentTurnID == "" && fromSessionID != "" {
		parentTurnID = c.orch.ActiveTurnID(fromSessionID)
	}

	hasInitialTurn := trimmedPrompt != "" || len(opts.attachments) > 0
	dispatched := false
	childTurnID := ""
	needWatcher := hasInitialTurn && c.hub != nil && (fromSessionID != "" || child.Ephemeral)
	if hasInitialTurn {
		// Subscribe BEFORE StartPeerTurn so fast completions are never missed!
		if needWatcher {
			watchSub, cancelWatchSub = c.hub.Subscribe([]string{child.ID})
		}
		childPrompt := trimmedPrompt
		if fromSessionID != "" && trimmedPrompt != "" {
			if child.Ephemeral {
				childPrompt = formatEphemeralWorkerPrompt(trimmedPrompt, params.Artifacts)
			} else if !opts.bypassPeerPolicy {
				childPrompt = formatPeerMessagePrompt(spawnMsg)
			}
		}
		var startErr error
		childTurnID, startErr = c.orch.StartPeerTurn(ctx, protocol.StartTurnParams{
			SessionID:   child.ID,
			Prompt:      childPrompt,
			Attachments: slices.Clone(opts.attachments),
		}, nextHop)
		if startErr != nil {
			rollbackChild()
			return protocol.PeerSpawnResult{}, startErr
		}
		dispatched = true
		// Release the in-flight reservation immediately now that the child is actively
		// running and counted via Orchestrator/SQLite, preventing double-counting during
		// parallel fan-outs.
		releaseSlot()
	}

	var (
		persistedPtr *protocol.PeerMessage
		deliveredSeq uint64
	)
	if fromSessionID != "" {
		persisted, insErr := c.store.InsertPeerMessage(ctx, spawnMsg)
		if insErr != nil {
			rollbackChild()
			return protocol.PeerSpawnResult{}, insErr
		}
		persisted.FromTitle = spawnMsg.FromTitle
		persisted.FromHarness = spawnMsg.FromHarness
		persisted.FromBranch = spawnMsg.FromBranch
		persisted.ToTitle = spawnMsg.ToTitle

		if c.hub != nil {
			if env, evErr := c.store.AppendEvent(ctx, child.ID, "", protocol.EventPeerMessage, protocol.PeerMessagePayload{
				Message: persisted,
			}); evErr == nil {
				persisted.DeliveredSeq = env.Seq
				deliveredSeq = env.Seq
				_ = c.store.UpdatePeerMessageDeliveredSeq(ctx, persisted.ID, env.Seq)
				c.hub.Publish(env)
			}
		}
		persistedPtr = &persisted
	}

	if fresh, gErr := c.store.GetSession(ctx, child.ID); gErr == nil {
		child = fresh
	}

	// Emit parent's running subagent WorkLogEntry synchronously BEFORE starting the
	// background watcher so "running" always precedes "done"|"failed" in parent's event log.
	if dispatched && needWatcher {
		entryID := "peer_spawn_" + child.ID
		boundedPrompt := cardPrompt
		if len(boundedPrompt) > maxSubagentPromptMetaBytes {
			boundedPrompt = truncateUTF8Bytes(boundedPrompt, maxSubagentPromptMetaBytes)
		}
		if fromSessionID != "" && c.store != nil && c.hub != nil {
			initWL := protocol.WorkLogPayload{
				EntryID: entryID,
				TurnID:  parentTurnID,
				Kind:    "subagent",
				Title:   child.Title,
				Status:  "running",
				Subagent: &protocol.SubagentRunMeta{
					ChildSessionID:  child.ID,
					Role:            child.Role,
					Harness:         child.Harness,
					Model:           child.Model,
					ReasoningEffort: child.ReasoningEffort,
					Ephemeral:       child.Ephemeral,
					Prompt:          boundedPrompt,
				},
			}
			if env, evErr := c.store.AppendEvent(ctx, fromSessionID, parentTurnID, protocol.EventWorkLogEntry, initWL); evErr == nil {
				c.hub.Publish(env)
			}
		}
		onSettled := opts.onWatcherSettled
		notifyParent := false
		if onSettled == nil && opts.notifyParentOnSettled && fromSessionID != "" && !opts.bypassPeerPolicy {
			notifyParent = true
			childSnap := child
			childTurnSnap := childTurnID
			notifyHop := nextHop
			onSettled = func(out subagentTurnOutcome) {
				c.scheduleAsyncSubagentParentNotify(fromSessionID, childSnap, childTurnSnap, notifyHop, out)
			}
		}
		c.startSubagentWatcher(watchSub, cancelWatchSub, fromSessionID, parentTurnID, entryID, child, childTurnID, boundedPrompt, notifyParent, onSettled)
	} else {
		if cancelWatchSub != nil {
			cancelWatchSub()
		}
		if opts.onWatcherSettled != nil {
			opts.onWatcherSettled(subagentTurnOutcome{
				ChildSessionID: child.ID,
				Harness:        child.Harness,
				Model:          child.Model,
				StopReason:     "end_turn",
			})
		}
	}

	if c.presence != nil {
		c.presence.Sync(ctx)
	}

	return protocol.PeerSpawnResult{
		Session:      child,
		Message:      persistedPtr,
		Dispatched:   dispatched,
		HopDepth:     nextHop,
		DeliveredSeq: deliveredSeq,
	}, nil
}

func (c *PeerCoordinator) checkSpawnCapacity(ctx context.Context, projectID, fromSessionID string, reserve bool) (*inFlightSpawnSlot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	activeSessions, err := c.store.ListSessions(ctx, projectID, false)
	if err != nil {
		return nil, err
	}
	countedChildIDs := make(map[string]struct{}, len(activeSessions))
	activeParent := 0
	activeProject := 0
	for _, s := range activeSessions {
		pid := strings.TrimSpace(s.ParentSessionID)
		if pid == "" {
			continue
		}
		isActive := s.Status.IsWorking() || (c.orch != nil && c.orch.IsSessionRunning(s.ID))
		if !isActive {
			continue
		}
		countedChildIDs[s.ID] = struct{}{}
		activeProject++
		if fromSessionID != "" && pid == fromSessionID {
			activeParent++
		}
	}
	for slot := range c.inFlightSpawns {
		if slot == nil || slot.projectID != projectID {
			continue
		}
		if slot.childID != "" {
			if _, alreadyCounted := countedChildIDs[slot.childID]; alreadyCounted {
				continue
			}
		}
		activeProject++
		if fromSessionID != "" && slot.fromSessionID == fromSessionID {
			activeParent++
		}
	}
	if fromSessionID != "" && activeParent >= maxActiveChildrenPerParent {
		return nil, protocol.NewPeerRateLimitedError(
			1,
			map[string]any{
				"reason":          "max_children_per_parent",
				"from_session_id": fromSessionID,
				"active_children": activeParent,
				"limit":           maxActiveChildrenPerParent,
			},
		)
	}
	if activeProject >= maxActiveSpawnedPerProject {
		return nil, protocol.NewPeerRateLimitedError(
			1,
			map[string]any{
				"reason":         "max_spawned_per_project",
				"project_id":     projectID,
				"active_spawned": activeProject,
				"limit":          maxActiveSpawnedPerProject,
			},
		)
	}
	if reserve {
		slot := &inFlightSpawnSlot{
			projectID:     projectID,
			fromSessionID: fromSessionID,
		}
		c.inFlightSpawns[slot] = struct{}{}
		return slot, nil
	}
	return nil, nil
}

func (c *PeerCoordinator) bindSpawnSlotChild(slot *inFlightSpawnSlot, childID string) {
	if slot == nil || strings.TrimSpace(childID) == "" {
		return
	}
	c.mu.Lock()
	slot.childID = strings.TrimSpace(childID)
	c.mu.Unlock()
}

func (c *PeerCoordinator) releaseSpawnSlot(slot *inFlightSpawnSlot) {
	if slot == nil {
		return
	}
	c.mu.Lock()
	delete(c.inFlightSpawns, slot)
	c.mu.Unlock()
}

func (c *PeerCoordinator) startSubagentWatcher(
	sub *Subscription,
	cancelSub func(),
	parentID string,
	parentTurnID string,
	entryID string,
	child protocol.Session,
	childTurnID string,
	prompt string,
	notifyParent bool,
	onSettled func(subagentTurnOutcome),
) {
	if sub == nil {
		if onSettled != nil {
			onSettled(subagentTurnOutcome{
				ChildSessionID: child.ID,
				Harness:        child.Harness,
				Model:          child.Model,
				StopReason:     "cancelled",
			})
		}
		return
	}
	var wtPath, projRoot string
	if child.SourceContext != nil {
		wtPath = strings.TrimSpace(child.SourceContext.WorktreePath)
		projRoot = strings.TrimSpace(child.SourceContext.RepoRoot)
	}
	var resolver protocol.PricingResolver
	if c.orch != nil {
		resolver = c.orch.PricingResolver()
	}

	startedAt := time.Now().UTC()
	w := &subagentWatcher{
		coord:        c,
		parentID:     parentID,
		parentTurnID: parentTurnID,
		entryID:      entryID,
		child:        child,
		childTurnID:  childTurnID,
		prompt:       prompt,
		startedAt:    startedAt,
		notifyParent: notifyParent,
		sub:          sub,
		subCancel:    cancelSub,
		tracker:      newSubagentTurnTracker(child.Harness, child.Model, wtPath, projRoot, resolver, startedAt),
		stopCh:       make(chan struct{}),
		onSettled:    onSettled,
	}

	c.mu.Lock()
	if c.closing || c.bgCtx.Err() != nil {
		c.mu.Unlock()
		w.notifySettled(subagentTurnOutcome{
			ChildSessionID: child.ID,
			Harness:        child.Harness,
			Model:          child.Model,
			StopReason:     "cancelled",
		})
		w.cancel()
		return
	}
	c.subagentWatchers[child.ID] = w
	c.bgWG.Add(1)
	c.mu.Unlock()
	c.syncDaemonBackgroundActivities(parentID)

	go w.run()
}

func (c *PeerCoordinator) syncDaemonBackgroundActivities(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if c == nil || c.orch == nil || sid == "" {
		return
	}
	var items []protocol.BackgroundActivity
	c.mu.Lock()
	for _, w := range c.peerWatches {
		if w == nil || w.callerID != sid {
			continue
		}
		title := strings.TrimSpace(w.note)
		if title == "" {
			if w.targetID != "" {
				title = fmt.Sprintf("%s (%s)", w.targetID, w.until)
			} else {
				title = w.until
			}
		}
		var startedMs, timeoutMs int64
		if !w.startedAt.IsZero() {
			startedMs = w.startedAt.UTC().UnixMilli()
		}
		if !w.expiresAt.IsZero() {
			timeoutMs = w.expiresAt.UTC().UnixMilli()
		}
		items = append(items, protocol.BackgroundActivity{
			ID:             w.id,
			Kind:           protocol.BackgroundActivityPeerWatch,
			Title:          title,
			ChildSessionID: w.targetID,
			StartedAtMs:    startedMs,
			TimeoutAtMs:    timeoutMs,
		})
	}
	for _, sw := range c.subagentWatchers {
		if sw == nil || sw.parentID != sid {
			continue
		}
		title := strings.TrimSpace(sw.child.Role)
		if title == "" {
			title = strings.TrimSpace(sw.child.Title)
		}
		if title == "" {
			title = sw.child.ID
		}
		var startedMs int64
		if !sw.startedAt.IsZero() {
			startedMs = sw.startedAt.UTC().UnixMilli()
		}
		items = append(items, protocol.BackgroundActivity{
			ID:             "sw_" + sw.child.ID,
			Kind:           protocol.BackgroundActivitySubagent,
			Title:          title,
			SourceToolID:   sw.entryID,
			ChildSessionID: sw.child.ID,
			StartedAtMs:    startedMs,
		})
	}
	c.mu.Unlock()
	c.orch.SetDaemonBackgroundActivities(sid, items)
}

func (c *PeerCoordinator) enrichWaitResult(ctx context.Context, targetID string, res *protocol.PeerWaitResult) {
	if c == nil || res == nil || strings.TrimSpace(targetID) == "" || c.store == nil {
		return
	}
	var resolver protocol.PricingResolver
	if c.orch != nil {
		resolver = c.orch.PricingResolver()
	}
	outcome, ok := extractLatestTurnTelemetry(ctx, c.store, resolver, targetID, res.Presence)
	if !ok {
		return
	}
	res.FinalReply = outcome.FinalReply
	res.ChangedFiles = outcome.ChangedFiles
	res.DurationMs = outcome.DurationMs
	res.TokensPerSec = outcome.TokensPerSec
	res.TTFTMs = outcome.TTFTMs
	res.Usage = outcome.Usage
}

func formatEphemeralWorkerPrompt(body string, artifacts []string) string {
	cleanBody := sanitizeHandoffText(strings.TrimSpace(body))
	if len(artifacts) == 0 {
		return cleanBody
	}
	return cleanBody + "\n<artifacts>" + sanitizeHandoffText(strings.Join(artifacts, ", ")) + "</artifacts>"
}

func accessModeRank(mode protocol.AccessMode) (int, bool) {
	switch mode {
	case protocol.AccessPlan:
		return 1, true
	case protocol.AccessAsk:
		return 2, true
	case protocol.AccessAutoEdit:
		return 3, true
	case protocol.AccessFullAuto:
		return 4, true
	default:
		return 0, false
	}
}

func (c *PeerCoordinator) computeLineageDepth(ctx context.Context, sessionID string, maxWalk int) int {
	if c.store == nil || strings.TrimSpace(sessionID) == "" {
		return 0
	}
	if maxWalk <= 0 {
		maxWalk = protocol.PeerMaxMaxHopDepth + 2
	}
	visited := make(map[string]struct{}, 8)
	curID := strings.TrimSpace(sessionID)
	depth := 0
	for curID != "" && depth < maxWalk {
		if _, seen := visited[curID]; seen {
			break
		}
		visited[curID] = struct{}{}
		sess, err := c.store.GetSession(ctx, curID)
		if err != nil {
			break
		}
		parentID := strings.TrimSpace(sess.ParentSessionID)
		if parentID == "" {
			break
		}
		depth++
		curID = parentID
	}
	return depth
}

func formatPeerSpawnApprovalCommand(
	role string,
	harness protocol.HarnessKind,
	model string,
	effort string,
	ephemeral bool,
	createWorktree bool,
	worktreeBranch string,
	prompt string,
) string {
	var b strings.Builder
	b.WriteString("peer.spawn ")
	if role != "" {
		fmt.Fprintf(&b, "--role %s ", role)
	}
	b.WriteString(string(harness))
	if model != "" || effort != "" {
		b.WriteString(" (")
		if model != "" {
			b.WriteString(model)
		}
		if model != "" && effort != "" {
			b.WriteString(" · ")
		}
		if effort != "" {
			b.WriteString(effort)
		}
		b.WriteByte(')')
	}
	if !ephemeral {
		b.WriteString(" [keep-open]")
	}
	if createWorktree {
		if worktreeBranch != "" {
			fmt.Fprintf(&b, " [new worktree: %s]", worktreeBranch)
		} else {
			b.WriteString(" [new worktree]")
		}
	} else {
		b.WriteString(" [shared worktree]")
	}
	if preview := compactHandoffText(prompt, 120); preview != "" {
		b.WriteString(": ")
		b.WriteString(preview)
	}
	return b.String()
}

// GetPeerPolicy returns the effective peer policy for params.ProjectID (or host default).
func (c *PeerCoordinator) GetPeerPolicy(ctx context.Context, caller PeerCaller, params protocol.PeerPolicyGetParams) (protocol.PeerPolicyGetResult, error) {
	projectID := strings.TrimSpace(params.ProjectID)
	if !caller.IsAdmin {
		if projectID != "" && projectID != caller.ProjectID {
			return protocol.PeerPolicyGetResult{}, protocol.NewPeerScopeDeniedError(
				"cannot read peer policy for another project",
				map[string]any{"caller_project_id": caller.ProjectID, "project_id": projectID},
			)
		}
		if projectID == "" {
			projectID = caller.ProjectID
		}
	}

	pol, inherited, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerPolicyGetResult{}, err
	}
	return protocol.PeerPolicyGetResult{
		ProjectID: projectID,
		Policy:    pol,
		Inherited: inherited,
	}, nil
}

// SetPeerPolicy validates and persists host- or project-level peer policy overrides
// and emits EventPeerPolicyUpdated. Admin-only.
func (c *PeerCoordinator) SetPeerPolicy(ctx context.Context, caller PeerCaller, params protocol.PeerPolicySetParams) (protocol.PeerPolicySetResult, error) {
	if !caller.IsAdmin {
		return protocol.PeerPolicySetResult{}, protocol.NewRPCError(
			protocol.CodeUnauthorized,
			protocol.ErrUnauthorized,
			"peer connections are not permitted to modify peer policy",
			nil,
		)
	}

	projectID := strings.TrimSpace(params.ProjectID)
	if projectID != "" {
		if _, err := c.store.GetProject(ctx, projectID); err != nil {
			return protocol.PeerPolicySetResult{}, err
		}
	}

	cur, _, err := c.EffectivePolicy(ctx, projectID)
	if err != nil {
		return protocol.PeerPolicySetResult{}, err
	}

	if params.Policy != nil {
		cur.Policy = *params.Policy
	}
	if params.Ambient != nil {
		cur.Ambient = *params.Ambient
	}
	if params.SteerOnConflict != nil {
		cur.SteerOnConflict = *params.SteerOnConflict
	}
	if params.MaxHopDepth != nil {
		cur.MaxHopDepth = *params.MaxHopDepth
	}
	if params.TokenCap != nil {
		cur.TokenCap = *params.TokenCap
	}
	if params.WakeCooldownSec != nil {
		cur.WakeCooldownSec = *params.WakeCooldownSec
	}

	if err := cur.Validate(); err != nil {
		return protocol.PeerPolicySetResult{}, err
	}

	if err := c.store.UpsertPeerPolicy(ctx, projectID, cur); err != nil {
		return protocol.PeerPolicySetResult{}, err
	}

	// Emit EventPeerPolicyUpdated over EventHub (anchored on a live/stored session if one exists).
	payload := protocol.PeerPolicyUpdatedPayload{
		ProjectID: projectID,
		Policy:    cur,
	}
	c.emitProjectOrHostEvent(ctx, projectID, protocol.EventPeerPolicyUpdated, payload)

	return protocol.PeerPolicySetResult{
		ProjectID: projectID,
		Policy:    cur,
	}, nil
}

func (c *PeerCoordinator) emitProjectOrHostEvent(ctx context.Context, projectID string, typ protocol.EventType, payload any) {
	if c.hub == nil {
		return
	}
	var anchorSessionID string
	if c.store != nil {
		if sessions, err := c.store.ListSessions(ctx, projectID, false); err == nil && len(sessions) > 0 {
			anchorSessionID = sessions[0].ID
		} else if projectID != "" {
			if sessions, err := c.store.ListSessions(ctx, "", false); err == nil && len(sessions) > 0 {
				anchorSessionID = sessions[0].ID
			}
		}
	}
	if anchorSessionID != "" && c.store != nil {
		if env, err := c.store.AppendEvent(ctx, anchorSessionID, "", typ, payload); err == nil {
			c.hub.Publish(env)
			return
		}
	}
	if raw, err := json.Marshal(payload); err == nil {
		c.hub.Publish(protocol.EventEnvelope{
			Seq:       0,
			SessionID: anchorSessionID,
			Timestamp: time.Now().UTC(),
			Type:      typ,
			Payload:   raw,
		})
	}
}

func (c *PeerCoordinator) checkTargetWorking(ctx context.Context, sessionID string, targetSess protocol.Session) (bool, protocol.SessionStatus) {
	if c.presence != nil {
		c.presence.Sync(ctx)
	}
	status := targetSess.Status
	if c.presence != nil {
		if pres, ok := c.presence.GetSessionPresence(sessionID); ok && pres.Status != "" {
			status = pres.Status
		}
	}
	if status == "" {
		status = protocol.SessionIdle
	}
	if c.orch != nil {
		if !c.orch.IsSessionWorking(sessionID) {
			if c.approvals != nil && c.approvals.HasPending(sessionID) {
				return false, protocol.SessionWaitingApproval
			}
			if status.IsWorking() {
				return false, protocol.SessionIdle
			}
			return false, status
		}
		if status == protocol.SessionWaitingApproval {
			return false, protocol.SessionWaitingApproval
		}
		return true, protocol.SessionRunning
	}
	return status.IsWorking(), status
}

func (c *PeerCoordinator) resolveCallerProject(ctx context.Context, caller PeerCaller, callerSessionID string) (string, error) {
	if !caller.IsAdmin {
		return strings.TrimSpace(caller.ProjectID), nil
	}
	sid := strings.TrimSpace(callerSessionID)
	if sid == "" {
		return "", nil
	}
	sess, err := c.store.GetSession(ctx, sid)
	if err != nil {
		return "", err
	}
	return sess.ProjectID, nil
}

func (c *PeerCoordinator) resolveSessionWorktreePathAndBranch(ctx context.Context, sess protocol.Session) (string, string, error) {
	var wtPath, branch string
	if strings.TrimSpace(sess.WorktreeID) != "" {
		if wt, err := c.store.GetWorktree(ctx, sess.WorktreeID); err == nil {
			wtPath = strings.TrimSpace(wt.Path)
			branch = strings.TrimSpace(wt.Branch)
		}
	}
	if sess.SourceContext != nil {
		if wtPath == "" {
			wtPath = strings.TrimSpace(sess.SourceContext.WorktreePath)
		}
		if branch == "" {
			branch = strings.TrimSpace(sess.SourceContext.Branch)
		}
	}
	if wtPath == "" {
		proj, err := c.store.GetProject(ctx, sess.ProjectID)
		if err != nil {
			return "", "", err
		}
		wtPath = strings.TrimSpace(proj.RootPath)
		if branch == "" {
			branch = strings.TrimSpace(proj.DefaultBranch)
		}
	}
	return wtPath, branch, nil
}

func (c *PeerCoordinator) snapshotSessionPresence(ctx context.Context, sessionID string, overrideStatus protocol.SessionStatus) protocol.PeerPresence {
	if c.presence != nil {
		if p, ok := c.presence.GetSessionPresence(sessionID); ok {
			if overrideStatus != "" {
				p.Status = overrideStatus
			}
			return p
		}
	}
	p := protocol.PeerPresence{SessionID: sessionID, Status: overrideStatus}
	if c.store != nil {
		if sess, err := c.store.GetSession(ctx, sessionID); err == nil {
			p.ProjectID = sess.ProjectID
			p.Title = sess.Title
			p.Harness = sess.Harness
			p.Model = sess.Model
			p.Role = sess.Role
			p.Ephemeral = sess.Ephemeral
			p.WorktreeID = sess.WorktreeID
			if p.Status == "" {
				p.Status = sess.Status
			}
			p.LastSeq = sess.LastSeq
			p.UpdatedAt = sess.UpdatedAt
			if sess.SourceContext != nil {
				p.Branch = sess.SourceContext.Branch
				p.WorktreePath = sess.SourceContext.WorktreePath
			}
		}
	}
	return p
}

func formatPeerMessagePrompt(msg protocol.PeerMessage) string {
	var b strings.Builder
	safeID := sanitizeXMLAttr(msg.ID)
	safeFrom := sanitizeXMLAttr(msg.FromSessionID)
	attrs := []string{
		fmt.Sprintf("id=%q", safeID),
		fmt.Sprintf("from=%q", safeFrom),
	}
	if t := sanitizeXMLAttr(msg.FromTitle); t != "" {
		attrs = append(attrs, fmt.Sprintf("from_title=%q", t))
	}
	if msg.FromHarness != "" {
		attrs = append(attrs, fmt.Sprintf("from_harness=%q", string(msg.FromHarness)))
	}
	if br := sanitizeXMLAttr(msg.FromBranch); br != "" {
		attrs = append(attrs, fmt.Sprintf("from_branch=%q", br))
	}
	attrs = append(attrs, fmt.Sprintf("kind=%q", string(msg.Kind)))
	if msg.ReplyToID != "" {
		attrs = append(attrs, fmt.Sprintf("reply_to=%q", sanitizeXMLAttr(msg.ReplyToID)))
	}
	if msg.HopDepth > 0 {
		attrs = append(attrs, fmt.Sprintf("hop_depth=\"%d\"", msg.HopDepth))
	}
	b.WriteString("<skein_peer_message ")
	b.WriteString(strings.Join(attrs, " "))
	b.WriteString(">\n")
	b.WriteString(sanitizeHandoffText(msg.Body))
	if len(msg.Artifacts) > 0 {
		b.WriteString("\n<artifacts>")
		b.WriteString(sanitizeHandoffText(strings.Join(msg.Artifacts, ", ")))
		b.WriteString("</artifacts>")
	}
	if strings.TrimSpace(msg.FromSessionID) != "" && strings.TrimSpace(msg.ID) != "" && safeFrom != "" && safeID != "" {
		_, _ = fmt.Fprintf(&b,
			"\n<reply_hint>To reply to the sender, run: skeind peer send %s \"<your reply>\" --wake --kind answer --reply-to %s</reply_hint>",
			safeFrom, safeID,
		)
	}
	b.WriteString("\n</skein_peer_message>")
	return b.String()
}
