package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/xinghe98/skein/internal/store"
	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	peerEmitQueueSize      = 256
	peerMaxAmbientMessages = 12
	maxSkeinRolesXMLBytes  = 480
)

// PeerPolicyResolver returns the effective PeerPolicy for projectID.
type PeerPolicyResolver func(ctx context.Context, projectID string) protocol.PeerPolicy

// PeerOverlapCallback is invoked asynchronously whenever a project's detected FileOverlaps change.
type PeerOverlapCallback func(projectID string, overlaps []protocol.FileOverlap)

// RoleSummaryProvider returns live-available configured model roles for compact ambient injection.
type RoleSummaryProvider func(ctx context.Context) []protocol.ResolvedModelRole

// PeerPresenceConfig configures a PeerPresenceTracker.
type PeerPresenceConfig struct {
	Store               *store.Store
	Hub                 *EventHub
	PolicyResolver      PeerPolicyResolver
	OnOverlapUpdated    PeerOverlapCallback
	RoleSummaryProvider RoleSummaryProvider
}

type peerSessionRecord struct {
	presence            protocol.PeerPresence
	parentSessionID     string
	diffFiles           []string
	toolTouchedFiles    []string
	activeTurnFiles     []string
	sessionTouchedFiles []string
	toolKinds           map[string]string
	claimedPaths        []string
}

type peerWorktreeMeta struct {
	id     string
	path   string
	branch string
}

type peerEmitJob struct {
	anchorSessionID string
	eventType       protocol.EventType
	payload         any
	overlapProject  string
	overlaps        []protocol.FileOverlap
}

// PeerPresenceTracker maintains real-time in-memory sibling session presence, file overlap
// detection, unread peer message counters, and delta-only <skein_workspace_peers> compilation
// by consuming EventHub events on a single non-blocking goroutine.
type PeerPresenceTracker struct {
	store *store.Store
	hub   *EventHub

	hooksMu             sync.RWMutex
	policyResolver      PeerPolicyResolver
	onOverlapUpdated    PeerOverlapCallback
	roleSummaryProvider RoleSummaryProvider

	mu                 sync.RWMutex
	sessions           map[string]*peerSessionRecord         // sessionID -> state
	projectSessions    map[string]map[string]struct{}        // projectID -> set(sessionID)
	projectRoots       map[string]string                     // projectID -> rootPath
	worktrees          map[string]peerWorktreeMeta           // worktreeID -> meta
	worktreeDiffFiles  map[string][]string                   // worktreeKey -> last observed diff files
	claimsByProject    map[string][]protocol.PeerClaim       // projectID -> claims
	overlapsByProject  map[string][]protocol.FileOverlap     // projectID -> overlaps
	overlapCountBySess map[string]int                        // sessionID -> overlap count
	unreadCountBySess  map[string]int                        // sessionID -> unread peer message count
	cursors            map[string]string                     // sessionID -> last ambient fingerprint
	deliveredUnreadIDs map[string]map[string]struct{}        // sessionID -> set(messageID) already injected
	toolsHintInjected  map[string]bool                       // sessionID -> whether <skein_peer_tools> was injected once
	rolesHintDigest    map[string]string                     // sessionID -> last injected <skein_roles> digest

	sub       *Subscription
	subCancel func()

	syncCh      chan chan struct{}
	rehydrateCh chan struct{}
	emitCh      chan peerEmitJob

	bgCtx     context.Context
	bgCancel  context.CancelFunc
	closeOnce sync.Once
	wg        sync.WaitGroup
}

// NewPeerPresenceTracker hydrates initial workspace state from cfg.Store, subscribes to
// cfg.Hub, and starts the single consumer goroutine plus asynchronous rehydrator and emitter.
func NewPeerPresenceTracker(ctx context.Context, cfg PeerPresenceConfig) *PeerPresenceTracker {
	bgCtx, bgCancel := context.WithCancel(context.Background())
	t := &PeerPresenceTracker{
		store:              cfg.Store,
		hub:                cfg.Hub,
		policyResolver:      cfg.PolicyResolver,
		onOverlapUpdated:    cfg.OnOverlapUpdated,
		roleSummaryProvider: cfg.RoleSummaryProvider,
		sessions:            make(map[string]*peerSessionRecord),
		projectSessions:     make(map[string]map[string]struct{}),
		projectRoots:        make(map[string]string),
		worktrees:           make(map[string]peerWorktreeMeta),
		worktreeDiffFiles:   make(map[string][]string),
		claimsByProject:     make(map[string][]protocol.PeerClaim),
		overlapsByProject:   make(map[string][]protocol.FileOverlap),
		overlapCountBySess:  make(map[string]int),
		unreadCountBySess:   make(map[string]int),
		cursors:             make(map[string]string),
		deliveredUnreadIDs:  make(map[string]map[string]struct{}),
		toolsHintInjected:   make(map[string]bool),
		rolesHintDigest:     make(map[string]string),
		syncCh:             make(chan chan struct{}, 32),
		rehydrateCh:        make(chan struct{}, 1),
		emitCh:             make(chan peerEmitJob, peerEmitQueueSize),
		bgCtx:              bgCtx,
		bgCancel:           bgCancel,
	}

	// Subscribe BEFORE initial hydration so no events emitted concurrently with hydration are missed.
	if cfg.Hub != nil {
		t.sub, t.subCancel = cfg.Hub.Subscribe(nil)
	}

	if cfg.Store != nil {
		initCtx := ctx
		if initCtx == nil {
			initCtx = bgCtx
		}
		_ = t.rehydrateAll(initCtx, false)
	}

	t.wg.Add(2)
	go t.runRehydrator()
	go t.runEmitter()

	if t.sub != nil {
		t.wg.Add(1)
		go t.runConsumer()
	}

	return t
}

// SetPolicyResolver installs or replaces the effective PeerPolicy resolver.
func (t *PeerPresenceTracker) SetPolicyResolver(fn PeerPolicyResolver) {
	if t == nil {
		return
	}
	t.hooksMu.Lock()
	t.policyResolver = fn
	t.hooksMu.Unlock()
}

// SetOnOverlapUpdated installs or replaces the asynchronous file-overlap change callback.
func (t *PeerPresenceTracker) SetOnOverlapUpdated(fn PeerOverlapCallback) {
	if t == nil {
		return
	}
	t.hooksMu.Lock()
	t.onOverlapUpdated = fn
	t.hooksMu.Unlock()
}

// SetRoleSummaryProvider installs or replaces the provider supplying live-available
// non-default model roles for compact <skein_roles> injection.
func (t *PeerPresenceTracker) SetRoleSummaryProvider(fn RoleSummaryProvider) {
	if t == nil {
		return
	}
	t.hooksMu.Lock()
	t.roleSummaryProvider = fn
	t.hooksMu.Unlock()
}

// Close shuts down the EventHub subscription, consumer, rehydrator, and emitter cleanly.
func (t *PeerPresenceTracker) Close() {
	if t == nil {
		return
	}
	t.closeOnce.Do(func() {
		t.bgCancel()
		if t.subCancel != nil {
			t.subCancel()
		}
		t.wg.Wait()
	})
}

// Sync waits for all EventHub events currently buffered for this tracker to be applied.
func (t *PeerPresenceTracker) Sync(ctx context.Context) {
	if t == nil || t.sub == nil {
		return
	}
	done := make(chan struct{})
	select {
	case t.syncCh <- done:
	case <-t.bgCtx.Done():
		return
	case <-ctx.Done():
		return
	}
	select {
	case <-done:
	case <-t.bgCtx.Done():
	case <-ctx.Done():
	}
}

func (t *PeerPresenceTracker) runConsumer() {
	defer t.wg.Done()
	var lastDropped uint64

	checkDropped := func() {
		if t.sub == nil {
			return
		}
		if d := t.sub.Dropped(); d > lastDropped {
			lastDropped = d
			t.triggerAsyncRehydrate()
		}
	}

	for {
		select {
		case <-t.bgCtx.Done():
			return
		case env, ok := <-t.sub.Events():
			if !ok {
				return
			}
			checkDropped()
			t.applyEvent(env)
		case done := <-t.syncCh:
			// Drain all currently buffered events before acknowledging the sync barrier.
		drainLoop:
			for {
				select {
				case env, ok := <-t.sub.Events():
					if !ok {
						close(done)
						return
					}
					checkDropped()
					t.applyEvent(env)
				default:
					break drainLoop
				}
			}
			checkDropped()
			close(done)
		}
	}
}

func (t *PeerPresenceTracker) triggerAsyncRehydrate() {
	select {
	case t.rehydrateCh <- struct{}{}:
	default:
	}
}

func (t *PeerPresenceTracker) runRehydrator() {
	defer t.wg.Done()
	for {
		select {
		case <-t.bgCtx.Done():
			return
		case <-t.rehydrateCh:
			if t.store == nil || t.bgCtx.Err() != nil {
				continue
			}
			reCtx, cancel := context.WithTimeout(t.bgCtx, 5*time.Second)
			_ = t.rehydrateAll(reCtx, true)
			cancel()
		}
	}
}

func (t *PeerPresenceTracker) runEmitter() {
	defer t.wg.Done()
	for {
		select {
		case <-t.bgCtx.Done():
			return
		case job := <-t.emitCh:
			t.dispatchEmitJob(job)
		}
	}
}

func (t *PeerPresenceTracker) enqueueEmit(job peerEmitJob) {
	select {
	case t.emitCh <- job:
	case <-t.bgCtx.Done():
	default:
		// Never block the EventHub consumer hot path even if the emitter queue is saturated.
	}
}

func (t *PeerPresenceTracker) dispatchEmitJob(job peerEmitJob) {
	if t.bgCtx.Err() != nil {
		return
	}
	if job.eventType != "" && t.hub != nil {
		var emitted bool
		if t.store != nil && strings.TrimSpace(job.anchorSessionID) != "" {
			emitCtx, cancel := context.WithTimeout(t.bgCtx, 3*time.Second)
			env, err := t.store.AppendEventPreservingUpdatedAt(emitCtx, job.anchorSessionID, "", job.eventType, job.payload)
			cancel()
			if err == nil {
				t.hub.Publish(env)
				emitted = true
			}
		}
		if !emitted {
			if raw, err := json.Marshal(job.payload); err == nil {
				t.hub.Publish(protocol.EventEnvelope{
					Seq:       0,
					SessionID: job.anchorSessionID,
					Timestamp: time.Now().UTC(),
					Type:      job.eventType,
					Payload:   raw,
				})
			}
		}
	}
	if job.overlapProject != "" {
		t.hooksMu.RLock()
		cb := t.onOverlapUpdated
		t.hooksMu.RUnlock()
		if cb != nil {
			cb(job.overlapProject, cloneFileOverlaps(job.overlaps))
		}
	}
}

func (t *PeerPresenceTracker) rehydrateAll(ctx context.Context, emitChanges bool) error {
	if t.store == nil {
		return nil
	}
	projects, err := t.store.ListProjects(ctx)
	if err != nil {
		return err
	}

	type hydratedProj struct {
		project      protocol.Project
		worktrees    []protocol.WorktreeInfo
		sessions     []protocol.Session
		digests      map[string]protocol.SessionDigest
		claims       []protocol.PeerClaim
		unreadCounts map[string]int
	}

	loaded := make([]hydratedProj, 0, len(projects))
	for _, proj := range projects {
		wts, _ := t.store.ListWorktrees(ctx, proj.ID)
		sessions, _ := t.store.ListSessions(ctx, proj.ID, false)
		claims, _ := t.store.ListPeerClaims(ctx, proj.ID, "")
		digests := make(map[string]protocol.SessionDigest, len(sessions))
		unread := make(map[string]int, len(sessions))
		for _, sess := range sessions {
			if d, dErr := t.store.GetSessionDigest(ctx, sess.ID); dErr == nil {
				digests[sess.ID] = d
			}
			if cnt, cErr := t.store.CountUnreadPeerMessages(ctx, proj.ID, sess.ID); cErr == nil {
				unread[sess.ID] = cnt
			}
		}
		loaded = append(loaded, hydratedProj{
			project:      proj,
			worktrees:    wts,
			sessions:     sessions,
			digests:      digests,
			claims:       claims,
			unreadCounts: unread,
		})
	}

	var jobs []peerEmitJob

	t.mu.Lock()
	activeSessSet := make(map[string]struct{})
	for _, hp := range loaded {
		projID := hp.project.ID
		t.projectRoots[projID] = hp.project.RootPath
		for _, wt := range hp.worktrees {
			t.worktrees[wt.ID] = peerWorktreeMeta{
				id:     wt.ID,
				path:   wt.Path,
				branch: wt.Branch,
			}
			if !wt.Dirty && wt.ChangedFiles == 0 {
				wtKey := "id:" + wt.ID
				if _, exists := t.worktreeDiffFiles[wtKey]; !exists {
					t.worktreeDiffFiles[wtKey] = []string{}
				}
			}
		}

		claimsBySess := make(map[string][]string)
		for _, cl := range hp.claims {
			if p := normalizePeerPath(cl.PathGlob, "", hp.project.RootPath); p != "" {
				claimsBySess[cl.SessionID] = appendUniqueSorted(claimsBySess[cl.SessionID], p)
			}
		}
		t.claimsByProject[projID] = clonePeerClaims(hp.claims)

		if t.projectSessions[projID] == nil {
			t.projectSessions[projID] = make(map[string]struct{})
		} else {
			clear(t.projectSessions[projID])
		}

		var anchorID string
		for _, sess := range hp.sessions {
			activeSessSet[sess.ID] = struct{}{}
			t.projectSessions[projID][sess.ID] = struct{}{}
			if anchorID == "" {
				anchorID = sess.ID
			}

			rec := t.sessions[sess.ID]
			if rec == nil {
				rec = &peerSessionRecord{
					toolKinds: make(map[string]string),
				}
				t.sessions[sess.ID] = rec
			}
			t.populateSessionMetaLocked(rec, sess)
			if d, ok := hp.digests[sess.ID]; ok {
				rec.presence.Status = d.Status
				rec.presence.ActiveTool = d.ActiveTool
				if rec.presence.CurrentIntent == "" && strings.TrimSpace(d.Summary) != "" {
					rec.presence.CurrentIntent = compactHandoffText(d.Summary, 140)
				}
				if d.LastSeq > rec.presence.LastSeq {
					rec.presence.LastSeq = d.LastSeq
				}
				if d.UpdatedAt.After(rec.presence.UpdatedAt) {
					rec.presence.UpdatedAt = d.UpdatedAt
				}
			}
			rec.claimedPaths = slices.Clone(claimsBySess[sess.ID])
			rec.presence.ClaimedPaths = slices.Clone(rec.claimedPaths)
			t.unreadCountBySess[sess.ID] = hp.unreadCounts[sess.ID]
		}

		overlaps, overlapsChanged := t.recomputeProjectOverlapsLocked(projID)
		if emitChanges && anchorID != "" {
			peers := t.buildProjectPeersLocked(projID)
			jobs = append(jobs, peerEmitJob{
				anchorSessionID: anchorID,
				eventType:       protocol.EventPeerPresenceUpdated,
				payload: protocol.PeerPresenceUpdatedPayload{
					ProjectID: projID,
					Peers:     peers,
					Claims:    clonePeerClaims(t.claimsByProject[projID]),
				},
			})
			if overlapsChanged {
				jobs = append(jobs, peerEmitJob{
					anchorSessionID: anchorID,
					eventType:       protocol.EventPeerOverlapUpdated,
					payload: protocol.PeerOverlapUpdatedPayload{
						ProjectID: projID,
						Overlaps:  cloneFileOverlaps(overlaps),
					},
					overlapProject: projID,
					overlaps:       cloneFileOverlaps(overlaps),
				})
			}
		}
	}

	// Evict sessions no longer active/present in Store.
	for sid, rec := range t.sessions {
		if _, ok := activeSessSet[sid]; !ok {
			if projSet := t.projectSessions[rec.presence.ProjectID]; projSet != nil {
				delete(projSet, sid)
			}
			delete(t.sessions, sid)
			delete(t.overlapCountBySess, sid)
			delete(t.unreadCountBySess, sid)
			delete(t.cursors, sid)
			delete(t.deliveredUnreadIDs, sid)
			delete(t.toolsHintInjected, sid)
			delete(t.rolesHintDigest, sid)
		}
	}
	t.mu.Unlock()

	for _, job := range jobs {
		t.enqueueEmit(job)
	}
	return nil
}

func (t *PeerPresenceTracker) populateSessionMetaLocked(rec *peerSessionRecord, sess protocol.Session) {
	rec.presence.SessionID = sess.ID
	rec.presence.ProjectID = sess.ProjectID
	rec.presence.Title = sess.Title
	rec.presence.Harness = sess.Harness
	rec.presence.Model = sess.Model
	rec.presence.Role = protocol.NormalizeRoleName(sess.Role)
	rec.presence.Ephemeral = sess.Ephemeral
	if parentID := strings.TrimSpace(sess.ParentSessionID); parentID != "" {
		rec.parentSessionID = parentID
	}
	rec.presence.WorktreeID = sess.WorktreeID
	if sess.Status != "" {
		rec.presence.Status = sess.Status
	} else if rec.presence.Status == "" {
		rec.presence.Status = protocol.SessionIdle
	}
	if sess.LastSeq > rec.presence.LastSeq {
		rec.presence.LastSeq = sess.LastSeq
	}
	if !sess.UpdatedAt.IsZero() && sess.UpdatedAt.After(rec.presence.UpdatedAt) {
		rec.presence.UpdatedAt = sess.UpdatedAt.UTC()
	}

	if wt, ok := t.worktrees[sess.WorktreeID]; ok {
		if wt.branch != "" {
			rec.presence.Branch = wt.branch
		}
		if wt.path != "" {
			rec.presence.WorktreePath = wt.path
		}
	}
	if sess.SourceContext != nil {
		if rec.presence.Branch == "" && strings.TrimSpace(sess.SourceContext.Branch) != "" {
			rec.presence.Branch = strings.TrimSpace(sess.SourceContext.Branch)
		}
		if rec.presence.WorktreePath == "" && strings.TrimSpace(sess.SourceContext.WorktreePath) != "" {
			rec.presence.WorktreePath = strings.TrimSpace(sess.SourceContext.WorktreePath)
		}
		if t.projectRoots[sess.ProjectID] == "" && strings.TrimSpace(sess.SourceContext.RepoRoot) != "" {
			t.projectRoots[sess.ProjectID] = strings.TrimSpace(sess.SourceContext.RepoRoot)
		}
	}
}

func (t *PeerPresenceTracker) applyEvent(env protocol.EventEnvelope) {
	switch env.Type {
	case protocol.EventPeerPresenceUpdated, protocol.EventPeerOverlapUpdated, protocol.EventPeerPolicyUpdated:
		// Never self-trigger on peer projection events.
		return
	}

	if env.Type == protocol.EventPeerMessage {
		t.applyPeerMessageEvent(env)
		return
	}

	var jobs []peerEmitJob

	t.mu.Lock()
	rec := t.sessions[env.SessionID]
	if rec == nil {
		if env.Type != protocol.EventSessionCreated {
			t.mu.Unlock()
			t.triggerAsyncRehydrate()
			return
		}
		var sess protocol.Session
		if json.Unmarshal(env.Payload, &sess) != nil || strings.TrimSpace(sess.ID) == "" {
			t.mu.Unlock()
			return
		}
		rec = &peerSessionRecord{
			toolKinds: make(map[string]string),
		}
		t.populateSessionMetaLocked(rec, sess)
		if env.Seq > rec.presence.LastSeq {
			rec.presence.LastSeq = env.Seq
		}
		if !env.Timestamp.IsZero() {
			rec.presence.UpdatedAt = env.Timestamp.UTC()
		}
		t.sessions[sess.ID] = rec
		if t.projectSessions[sess.ProjectID] == nil {
			t.projectSessions[sess.ProjectID] = make(map[string]struct{})
		}
		t.projectSessions[sess.ProjectID][sess.ID] = struct{}{}

		projID := sess.ProjectID
		peers := t.buildProjectPeersLocked(projID)
		claims := clonePeerClaims(t.claimsByProject[projID])
		t.mu.Unlock()

		t.enqueueEmit(peerEmitJob{
			anchorSessionID: sess.ID,
			eventType:       protocol.EventPeerPresenceUpdated,
			payload: protocol.PeerPresenceUpdatedPayload{
				ProjectID: projID,
				Peers:     peers,
				Claims:    claims,
			},
		})
		return
	}

	if env.Seq > rec.presence.LastSeq {
		rec.presence.LastSeq = env.Seq
	}
	if !env.Timestamp.IsZero() {
		rec.presence.UpdatedAt = env.Timestamp.UTC()
	}

	presenceChanged := false
	filesChanged := false
	wasWorking := rec.presence.Status.IsWorking()
	projID := rec.presence.ProjectID
	wtPath := rec.presence.WorktreePath
	projRoot := t.projectRoots[projID]

	switch env.Type {
	case protocol.EventMessageDelta, protocol.EventThoughtDelta:
		// Streaming deltas only advance LastSeq/UpdatedAt in memory without emitting presence churn.
		t.mu.Unlock()
		return

	case protocol.EventSessionCreated, protocol.EventSessionUpdated:
		var sess protocol.Session
		if json.Unmarshal(env.Payload, &sess) == nil && sess.ID != "" {
			prev := rec.presence
			t.populateSessionMetaLocked(rec, sess)
			if prev.Title != rec.presence.Title ||
				prev.Harness != rec.presence.Harness ||
				prev.Model != rec.presence.Model ||
				prev.Role != rec.presence.Role ||
				prev.Ephemeral != rec.presence.Ephemeral ||
				prev.WorktreeID != rec.presence.WorktreeID ||
				prev.Branch != rec.presence.Branch ||
				prev.Status != rec.presence.Status {
				presenceChanged = true
			}
			if prev.WorktreeID != rec.presence.WorktreeID || prev.WorktreePath != rec.presence.WorktreePath {
				filesChanged = true
			}
			if !rec.presence.Status.IsWorking() && rec.presence.Status != protocol.SessionWaitingApproval {
				rec.toolTouchedFiles = nil
				rec.activeTurnFiles = nil
			}
		}

	case protocol.EventTurnStarted:
		var p protocol.TurnStartedPayload
		if json.Unmarshal(env.Payload, &p) == nil {
			intent := compactHandoffText(p.Prompt, 140)
			if rec.presence.Status != protocol.SessionRunning || rec.presence.ActiveTool != "" || (intent != "" && rec.presence.CurrentIntent != intent) {
				presenceChanged = true
			}
			rec.presence.Status = protocol.SessionRunning
			rec.presence.ActiveTool = ""
			rec.toolTouchedFiles = nil
			rec.activeTurnFiles = nil
			if intent != "" {
				rec.presence.CurrentIntent = intent
			}
		}

	case protocol.EventTurnCompleted:
		if rec.presence.Status != protocol.SessionIdle || rec.presence.ActiveTool != "" {
			presenceChanged = true
		}
		rec.presence.Status = protocol.SessionIdle
		rec.presence.ActiveTool = ""
		rec.toolTouchedFiles = nil
		rec.activeTurnFiles = nil

	case protocol.EventApprovalRequested:
		if rec.presence.Status != protocol.SessionWaitingApproval {
			presenceChanged = true
		}
		rec.presence.Status = protocol.SessionWaitingApproval

	case protocol.EventApprovalResolved:
		if rec.presence.Status != protocol.SessionRunning {
			presenceChanged = true
		}
		rec.presence.Status = protocol.SessionRunning

	case protocol.EventSessionError:
		if rec.presence.Status != protocol.SessionError || rec.presence.ActiveTool != "" {
			presenceChanged = true
		}
		rec.presence.Status = protocol.SessionError
		rec.presence.ActiveTool = ""
		rec.toolTouchedFiles = nil
		rec.activeTurnFiles = nil

	case protocol.EventToolCallStarted:
		var p protocol.ToolCallPayload
		if json.Unmarshal(env.Payload, &p) == nil {
			kind := strings.ToLower(strings.TrimSpace(p.Kind))
			if p.ToolCallID != "" {
				rec.toolKinds[p.ToolCallID] = kind
			}
			if name := strings.TrimSpace(p.Name); name != "" && rec.presence.ActiveTool != name {
				rec.presence.ActiveTool = name
				presenceChanged = true
			}
			if isFileMutatingTool(kind, p.Name) {
				before := slices.Clone(rec.presence.TouchedFiles)
				beforeActive := slices.Clone(rec.activeTurnFiles)
				var mutated []string
				for _, loc := range p.Locations {
					if norm := normalizePeerPath(loc.Path, wtPath, projRoot); norm != "" {
						rec.toolTouchedFiles = appendUniqueSorted(rec.toolTouchedFiles, norm)
						rec.activeTurnFiles = appendUniqueSorted(rec.activeTurnFiles, norm)
						rec.sessionTouchedFiles = appendUniqueSorted(rec.sessionTouchedFiles, norm)
						mutated = appendUniqueSorted(mutated, norm)
					}
				}
				for _, inputPath := range extractPathsFromToolInput(p.Input) {
					if norm := normalizePeerPath(inputPath, wtPath, projRoot); norm != "" {
						rec.toolTouchedFiles = appendUniqueSorted(rec.toolTouchedFiles, norm)
						rec.activeTurnFiles = appendUniqueSorted(rec.activeTurnFiles, norm)
						rec.sessionTouchedFiles = appendUniqueSorted(rec.sessionTouchedFiles, norm)
						mutated = appendUniqueSorted(mutated, norm)
					}
				}
				rec.presence.TouchedFiles = mergeSortedStrings(rec.diffFiles, rec.sessionTouchedFiles)
				if !slices.Equal(before, rec.presence.TouchedFiles) {
					presenceChanged = true
					filesChanged = true
				}
				if !slices.Equal(beforeActive, rec.activeTurnFiles) {
					filesChanged = true
				}
				if t.rollupEphemeralFilesToParentLocked(projID, rec, mutated) {
					presenceChanged = true
					filesChanged = true
				}
			}
		}

	case protocol.EventToolCallUpdated:
		var p protocol.ToolCallUpdatePayload
		if json.Unmarshal(env.Payload, &p) == nil {
			status := strings.ToLower(strings.TrimSpace(p.Status))
			if (status == "done" || status == "failed") && rec.presence.ActiveTool != "" {
				rec.presence.ActiveTool = ""
				presenceChanged = true
			}
			kind := rec.toolKinds[p.ToolCallID]
			if p.Additions > 0 || p.Deletions > 0 || isFileMutatingTool(kind, "") {
				before := slices.Clone(rec.presence.TouchedFiles)
				beforeActive := slices.Clone(rec.activeTurnFiles)
				var mutated []string
				for _, loc := range p.Locations {
					if norm := normalizePeerPath(loc.Path, wtPath, projRoot); norm != "" {
						rec.toolTouchedFiles = appendUniqueSorted(rec.toolTouchedFiles, norm)
						rec.activeTurnFiles = appendUniqueSorted(rec.activeTurnFiles, norm)
						rec.sessionTouchedFiles = appendUniqueSorted(rec.sessionTouchedFiles, norm)
						mutated = appendUniqueSorted(mutated, norm)
					}
				}
				rec.presence.TouchedFiles = mergeSortedStrings(rec.diffFiles, rec.sessionTouchedFiles)
				if !slices.Equal(before, rec.presence.TouchedFiles) {
					presenceChanged = true
					filesChanged = true
				}
				if !slices.Equal(beforeActive, rec.activeTurnFiles) {
					filesChanged = true
				}
				if t.rollupEphemeralFilesToParentLocked(projID, rec, mutated) {
					presenceChanged = true
					filesChanged = true
				}
			}
			if status == "done" || status == "failed" {
				delete(rec.toolKinds, p.ToolCallID)
			}
		}

	case protocol.EventWorkLogEntry:
		var p protocol.WorkLogPayload
		if json.Unmarshal(env.Payload, &p) == nil {
			wlKind := strings.TrimSpace(p.Kind)
			isEdit := strings.EqualFold(wlKind, "edit")
			isSubagent := strings.EqualFold(wlKind, "subagent") || p.Subagent != nil
			if (isEdit || isSubagent) && len(p.FilePaths) > 0 {
				before := slices.Clone(rec.presence.TouchedFiles)
				beforeActive := slices.Clone(rec.activeTurnFiles)
				working := rec.presence.Status.IsWorking()
				var mutated []string
				for _, fp := range p.FilePaths {
					if norm := normalizePeerPath(fp, wtPath, projRoot); norm != "" {
						if working {
							rec.toolTouchedFiles = appendUniqueSorted(rec.toolTouchedFiles, norm)
							rec.activeTurnFiles = appendUniqueSorted(rec.activeTurnFiles, norm)
						}
						rec.sessionTouchedFiles = appendUniqueSorted(rec.sessionTouchedFiles, norm)
						mutated = appendUniqueSorted(mutated, norm)
					}
				}
				rec.presence.TouchedFiles = mergeSortedStrings(rec.diffFiles, rec.sessionTouchedFiles)
				if !slices.Equal(before, rec.presence.TouchedFiles) {
					presenceChanged = true
					filesChanged = true
				}
				if !slices.Equal(beforeActive, rec.activeTurnFiles) {
					filesChanged = true
				}
				if t.rollupEphemeralFilesToParentLocked(projID, rec, mutated) {
					presenceChanged = true
					filesChanged = true
				}
			}
		}

	case protocol.EventDiffUpdated:
		var p protocol.DiffUpdatedPayload
		if json.Unmarshal(env.Payload, &p) == nil {
			before := slices.Clone(rec.presence.TouchedFiles)
			beforeActive := slices.Clone(rec.activeTurnFiles)
			nextDiff := make([]string, 0, len(p.Files))
			for _, f := range p.Files {
				if norm := normalizePeerPath(f.Path, wtPath, projRoot); norm != "" {
					nextDiff = appendUniqueSorted(nextDiff, norm)
				}
			}
			wtKey := sessionWorktreeKey(rec.presence)
			if wtKey == "" && strings.TrimSpace(p.WorktreeID) != "" {
				wtKey = "id:" + strings.TrimSpace(p.WorktreeID)
			}
			sharedWT := wtKey != "" && t.isSharedWorktreeLocked(projID, env.SessionID, wtKey)
			prevWTDiff, hasPrevWTDiff := t.worktreeDiffFiles[wtKey]
			var diffAttributed []string

			if len(nextDiff) == 0 {
				rec.diffFiles = nil
				if !sharedWT {
					rec.toolTouchedFiles = nil
					rec.activeTurnFiles = nil
					rec.presence.TouchedFiles = nil
				} else if strings.TrimSpace(env.TurnID) != "" {
					rec.toolTouchedFiles = nil
					rec.activeTurnFiles = nil
					rec.presence.TouchedFiles = slices.Clone(rec.sessionTouchedFiles)
				}
			} else if sharedWT {
				// On a shared worktree, fan-out / reconcile events (empty TurnID) and pre-existing
				// dirty baseline files must NEVER pollute or wipe sibling sessions' per-turn edits.
				if strings.TrimSpace(env.TurnID) != "" && rec.presence.Status.IsWorking() {
					if hasPrevWTDiff {
						addedDelta := diffAddedSortedStrings(nextDiff, prevWTDiff)
						for _, f := range addedDelta {
							if t.isFileActivelyTouchedByOtherWorkingLocked(projID, env.SessionID, wtKey, f) {
								continue
							}
							rec.toolTouchedFiles = appendUniqueSorted(rec.toolTouchedFiles, f)
							rec.activeTurnFiles = appendUniqueSorted(rec.activeTurnFiles, f)
							diffAttributed = appendUniqueSorted(diffAttributed, f)
						}
					}
					rec.sessionTouchedFiles = mergeSortedStrings(rec.sessionTouchedFiles, rec.activeTurnFiles)
					rec.presence.TouchedFiles = slices.Clone(rec.sessionTouchedFiles)
				}
			} else {
				// Isolated worktree: diff snapshot belongs solely to this session's checkout.
				rec.diffFiles = nextDiff
				rec.toolTouchedFiles = nil
				if strings.TrimSpace(env.TurnID) != "" && rec.presence.Status.IsWorking() {
					rec.activeTurnFiles = slices.Clone(nextDiff)
					diffAttributed = slices.Clone(nextDiff)
				}
				rec.sessionTouchedFiles = mergeSortedStrings(rec.sessionTouchedFiles, nextDiff)
				rec.presence.TouchedFiles = slices.Clone(rec.diffFiles)
			}

			if wtKey != "" {
				if len(nextDiff) == 0 {
					t.worktreeDiffFiles[wtKey] = []string{}
				} else {
					t.worktreeDiffFiles[wtKey] = nextDiff
				}
			}

			if !slices.Equal(before, rec.presence.TouchedFiles) {
				presenceChanged = true
				filesChanged = true
			}
			if !slices.Equal(beforeActive, rec.activeTurnFiles) {
				filesChanged = true
			}
			if t.rollupEphemeralFilesToParentLocked(projID, rec, diffAttributed) {
				presenceChanged = true
				filesChanged = true
			}
		}
	}

	if wasWorking != rec.presence.Status.IsWorking() {
		filesChanged = true
	}

	anchorSessionID := env.SessionID
	if rec.presence.Ephemeral && rec.parentSessionID != "" {
		if parent := t.sessions[rec.parentSessionID]; parent != nil && parent.presence.ProjectID == projID {
			anchorSessionID = rec.parentSessionID
		}
	}

	if presenceChanged {
		jobs = append(jobs, peerEmitJob{
			anchorSessionID: anchorSessionID,
			eventType:       protocol.EventPeerPresenceUpdated,
			payload: protocol.PeerPresenceUpdatedPayload{
				ProjectID: projID,
				Peers:     t.buildProjectPeersLocked(projID),
				Claims:    clonePeerClaims(t.claimsByProject[projID]),
			},
		})
	}
	if filesChanged {
		overlaps, overlapsChanged := t.recomputeProjectOverlapsLocked(projID)
		if overlapsChanged {
			jobs = append(jobs, peerEmitJob{
				anchorSessionID: anchorSessionID,
				eventType:       protocol.EventPeerOverlapUpdated,
				payload: protocol.PeerOverlapUpdatedPayload{
					ProjectID: projID,
					Overlaps:  cloneFileOverlaps(overlaps),
				},
				overlapProject: projID,
				overlaps:       cloneFileOverlaps(overlaps),
			})
		}
	}
	t.mu.Unlock()

	for _, job := range jobs {
		t.enqueueEmit(job)
	}
}

func (t *PeerPresenceTracker) applyPeerMessageEvent(env protocol.EventEnvelope) {
	var p protocol.PeerMessagePayload
	if json.Unmarshal(env.Payload, &p) != nil {
		return
	}
	msg := p.Message
	if msg.ReadAt != nil && !msg.ReadAt.IsZero() {
		return
	}

	t.mu.Lock()
	if msg.ToSessionID != "" {
		t.unreadCountBySess[msg.ToSessionID]++
	} else if msg.ProjectID != "" {
		for sid := range t.projectSessions[msg.ProjectID] {
			if sid == msg.FromSessionID {
				continue
			}
			if rec := t.sessions[sid]; rec != nil && rec.presence.Status.IsWorking() {
				t.unreadCountBySess[sid]++
			}
		}
	}
	t.mu.Unlock()
}

// SyncClaims reloads peer_claims for projectID from Store, updates in-memory ClaimedPaths,
// recomputes overlaps, and emits PeerPresenceUpdated / PeerOverlapUpdated when changed.
func (t *PeerPresenceTracker) SyncClaims(ctx context.Context, projectID, anchorSessionID string) []protocol.FileOverlap {
	if t == nil {
		return nil
	}
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return nil
	}

	var claims []protocol.PeerClaim
	if t.store != nil {
		var err error
		claims, err = t.store.ListPeerClaims(ctx, projectID, "")
		if err != nil {
			return t.OverlapsForProject(projectID)
		}
	}

	var jobs []peerEmitJob

	t.mu.Lock()
	projRoot := t.projectRoots[projectID]
	t.claimsByProject[projectID] = clonePeerClaims(claims)

	claimsBySess := make(map[string][]string)
	for _, cl := range claims {
		if norm := normalizePeerPath(cl.PathGlob, "", projRoot); norm != "" {
			claimsBySess[cl.SessionID] = appendUniqueSorted(claimsBySess[cl.SessionID], norm)
		}
	}

	if anchorSessionID == "" {
		for sid := range t.projectSessions[projectID] {
			anchorSessionID = sid
			break
		}
	}

	for sid := range t.projectSessions[projectID] {
		if rec := t.sessions[sid]; rec != nil {
			rec.claimedPaths = slices.Clone(claimsBySess[sid])
			rec.presence.ClaimedPaths = slices.Clone(rec.claimedPaths)
		}
	}

	overlaps, overlapsChanged := t.recomputeProjectOverlapsLocked(projectID)
	peers := t.buildProjectPeersLocked(projectID)
	if anchorSessionID != "" {
		jobs = append(jobs, peerEmitJob{
			anchorSessionID: anchorSessionID,
			eventType:       protocol.EventPeerPresenceUpdated,
			payload: protocol.PeerPresenceUpdatedPayload{
				ProjectID: projectID,
				Peers:     peers,
				Claims:    clonePeerClaims(claims),
			},
		})
		if overlapsChanged {
			jobs = append(jobs, peerEmitJob{
				anchorSessionID: anchorSessionID,
				eventType:       protocol.EventPeerOverlapUpdated,
				payload: protocol.PeerOverlapUpdatedPayload{
					ProjectID: projectID,
					Overlaps:  cloneFileOverlaps(overlaps),
				},
				overlapProject: projectID,
				overlaps:       cloneFileOverlaps(overlaps),
			})
		}
	}
	out := cloneFileOverlaps(overlaps)
	t.mu.Unlock()

	for _, job := range jobs {
		t.enqueueEmit(job)
	}
	return out
}

// NotifySessionRemoved removes an archived or deleted session from live presence and recomputes overlaps.
func (t *PeerPresenceTracker) NotifySessionRemoved(sessionID string) {
	if t == nil {
		return
	}
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return
	}

	var jobs []peerEmitJob

	t.mu.Lock()
	rec, ok := t.sessions[sessionID]
	if !ok {
		delete(t.cursors, sessionID)
		delete(t.deliveredUnreadIDs, sessionID)
		delete(t.toolsHintInjected, sessionID)
		delete(t.rolesHintDigest, sessionID)
		delete(t.unreadCountBySess, sessionID)
		delete(t.overlapCountBySess, sessionID)
		t.mu.Unlock()
		return
	}
	projID := rec.presence.ProjectID
	delete(t.sessions, sessionID)
	delete(t.cursors, sessionID)
	delete(t.deliveredUnreadIDs, sessionID)
	delete(t.toolsHintInjected, sessionID)
	delete(t.rolesHintDigest, sessionID)
	delete(t.unreadCountBySess, sessionID)
	delete(t.overlapCountBySess, sessionID)
	if projSet := t.projectSessions[projID]; projSet != nil {
		delete(projSet, sessionID)
	}

	var anchorID string
	for sid := range t.projectSessions[projID] {
		anchorID = sid
		break
	}
	overlaps, overlapsChanged := t.recomputeProjectOverlapsLocked(projID)
	jobs = append(jobs, peerEmitJob{
		anchorSessionID: anchorID,
		eventType:       protocol.EventPeerPresenceUpdated,
		payload: protocol.PeerPresenceUpdatedPayload{
			ProjectID: projID,
			Peers:     t.buildProjectPeersLocked(projID),
			Claims:    clonePeerClaims(t.claimsByProject[projID]),
		},
	})
	if overlapsChanged {
		jobs = append(jobs, peerEmitJob{
			anchorSessionID: anchorID,
			eventType:       protocol.EventPeerOverlapUpdated,
			payload: protocol.PeerOverlapUpdatedPayload{
				ProjectID: projID,
				Overlaps:  cloneFileOverlaps(overlaps),
			},
			overlapProject: projID,
			overlaps:       cloneFileOverlaps(overlaps),
		})
	}
	t.mu.Unlock()

	for _, job := range jobs {
		t.enqueueEmit(job)
	}
}

// RefreshSession reloads a single session from Store (for example after unarchiving).
func (t *PeerPresenceTracker) RefreshSession(ctx context.Context, sessionID string) {
	if t == nil || t.store == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	sess, err := t.store.GetSession(ctx, sessionID)
	if err != nil {
		return
	}
	unread, _ := t.store.CountUnreadPeerMessages(ctx, sess.ProjectID, sess.ID)

	t.mu.Lock()
	rec := t.sessions[sess.ID]
	if rec == nil {
		rec = &peerSessionRecord{toolKinds: make(map[string]string)}
		t.sessions[sess.ID] = rec
	}
	t.populateSessionMetaLocked(rec, sess)
	if t.projectSessions[sess.ProjectID] == nil {
		t.projectSessions[sess.ProjectID] = make(map[string]struct{})
	}
	t.projectSessions[sess.ProjectID][sess.ID] = struct{}{}
	t.unreadCountBySess[sess.ID] = unread
	t.recomputeProjectOverlapsLocked(sess.ProjectID)
	t.mu.Unlock()
}

// MarkWorktreeCleanBaseline records an empty baseline diff snapshot for worktreeID when
// no diff snapshot has been recorded yet (used for newly opened plain folder workspaces so
// the very first file created during a working session's turn is attributed accurately).
func (t *PeerPresenceTracker) MarkWorktreeCleanBaseline(worktreeID string) {
	if t == nil {
		return
	}
	id := strings.TrimSpace(worktreeID)
	if id == "" {
		return
	}
	wtKey := "id:" + id
	t.mu.Lock()
	if _, exists := t.worktreeDiffFiles[wtKey]; !exists {
		t.worktreeDiffFiles[wtKey] = []string{}
	}
	t.mu.Unlock()
}

// SetUnreadCount updates the cached unread peer message count for sessionID.
func (t *PeerPresenceTracker) SetUnreadCount(sessionID string, count int) {
	if t == nil || strings.TrimSpace(sessionID) == "" {
		return
	}
	if count < 0 {
		count = 0
	}
	t.mu.Lock()
	t.unreadCountBySess[sessionID] = count
	t.mu.Unlock()
}

// EnrichSessionDigest populates OverlapCount and UnreadPeerCount on digest in O(1) without DB I/O.
func (t *PeerPresenceTracker) EnrichSessionDigest(digest *protocol.SessionDigest) {
	if t == nil || digest == nil || strings.TrimSpace(digest.SessionID) == "" {
		return
	}
	t.mu.RLock()
	digest.OverlapCount = t.overlapCountBySess[digest.SessionID]
	digest.UnreadPeerCount = t.unreadCountBySess[digest.SessionID]
	t.mu.RUnlock()
}

// Snapshot returns cloned presence, overlap, and claim slices for projectID.
func (t *PeerPresenceTracker) Snapshot(projectID string) ([]protocol.PeerPresence, []protocol.FileOverlap, []protocol.PeerClaim) {
	if t == nil {
		return []protocol.PeerPresence{}, nil, nil
	}
	projectID = strings.TrimSpace(projectID)
	t.mu.RLock()
	defer t.mu.RUnlock()

	if projectID == "" {
		var (
			allPeers    = []protocol.PeerPresence{}
			allOverlaps []protocol.FileOverlap
			allClaims   []protocol.PeerClaim
		)
		for _, rec := range t.sessions {
			allPeers = append(allPeers, clonePeerPresence(rec.presence))
		}
		sort.Slice(allPeers, func(i, j int) bool {
			return allPeers[i].SessionID < allPeers[j].SessionID
		})
		for _, ovs := range t.overlapsByProject {
			allOverlaps = append(allOverlaps, cloneFileOverlaps(ovs)...)
		}
		for _, cls := range t.claimsByProject {
			allClaims = append(allClaims, clonePeerClaims(cls)...)
		}
		return allPeers, allOverlaps, allClaims
	}

	return t.buildProjectPeersLocked(projectID),
		cloneFileOverlaps(t.overlapsByProject[projectID]),
		clonePeerClaims(t.claimsByProject[projectID])
}

// OverlapsForProject returns the current detected overlaps for projectID.
func (t *PeerPresenceTracker) OverlapsForProject(projectID string) []protocol.FileOverlap {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	out := cloneFileOverlaps(t.overlapsByProject[strings.TrimSpace(projectID)])
	t.mu.RUnlock()
	return out
}

// GetSessionPresence returns a copy of sessionID's tracked PeerPresence if present.
func (t *PeerPresenceTracker) GetSessionPresence(sessionID string) (protocol.PeerPresence, bool) {
	if t == nil {
		return protocol.PeerPresence{}, false
	}
	t.mu.RLock()
	rec, ok := t.sessions[strings.TrimSpace(sessionID)]
	if !ok || rec == nil {
		t.mu.RUnlock()
		return protocol.PeerPresence{}, false
	}
	cp := clonePeerPresence(rec.presence)
	t.mu.RUnlock()
	return cp, true
}

// AmbientPreambleOptions controls how ambient workspace peer context is compiled
// for an upcoming turn.
type AmbientPreambleOptions struct {
	// TokenCap overrides the project policy's ambient token cap when > 0.
	TokenCap int
	// MCPToolsMounted indicates the live harness session natively mounted `skein_peer` MCP.
	// When true, `<skein_peer_tools>` and `<skein_roles>` text preambles are completely
	// suppressed so user turns stay unpolluted; only live sibling/overlap/unread deltas
	// are emitted with a compact MCP-oriented `<collaboration_hint>`.
	MCPToolsMounted bool
}

// BuildAmbientPreamble compiles a compact, sanitized, token-bounded `<skein_workspace_peers>`
// delta XML block for sessionID, returning "" when policy/ambient is off or nothing changed
// since sessionID's last awareness cursor. Advances the cursor on non-empty return.
func (t *PeerPresenceTracker) BuildAmbientPreamble(ctx context.Context, sessionID, projectID string, tokenCap int) string {
	return t.BuildAmbientPreambleWithOptions(ctx, sessionID, projectID, AmbientPreambleOptions{
		TokenCap: tokenCap,
	})
}

// BuildAmbientPreambleWithOptions behaves like BuildAmbientPreamble with explicit options.
func (t *PeerPresenceTracker) BuildAmbientPreambleWithOptions(
	ctx context.Context,
	sessionID string,
	projectID string,
	opts AmbientPreambleOptions,
) string {
	xml, commit := t.PrepareAmbientPreambleWithOptions(ctx, sessionID, projectID, opts)
	if xml != "" && commit != nil {
		commit()
	}
	return xml
}

// PrepareAmbientPreamble compiles an ambient preamble using default options (CLI fallback)
// and returns a commit callback that advances awareness cursors once the turn is accepted.
func (t *PeerPresenceTracker) PrepareAmbientPreamble(ctx context.Context, sessionID, projectID string) (string, func()) {
	return t.PrepareAmbientPreambleWithOptions(ctx, sessionID, projectID, AmbientPreambleOptions{})
}

func (t *PeerPresenceTracker) prepareAmbientPreamble(ctx context.Context, sessionID, projectID string, tokenCap int) (string, func()) {
	return t.PrepareAmbientPreambleWithOptions(ctx, sessionID, projectID, AmbientPreambleOptions{
		TokenCap: tokenCap,
	})
}

// PrepareAmbientPreambleWithOptions compiles an ambient preamble according to opts and
// returns a commit callback that advances awareness cursors once the turn is accepted.
func (t *PeerPresenceTracker) PrepareAmbientPreambleWithOptions(
	ctx context.Context,
	sessionID string,
	projectID string,
	opts AmbientPreambleOptions,
) (string, func()) {
	if t == nil {
		return "", nil
	}
	sessionID = strings.TrimSpace(sessionID)
	projectID = strings.TrimSpace(projectID)
	if sessionID == "" || projectID == "" {
		return "", nil
	}

	// Drain any recently published EventHub events so ambient awareness is immediately up-to-date.
	t.Sync(ctx)

	policy := t.resolvePolicy(ctx, projectID)
	if policy.Policy == protocol.PeerPolicyOff || policy.Ambient == protocol.PeerAmbientOff {
		return "", nil
	}

	effectiveCap := opts.TokenCap
	if effectiveCap <= 0 {
		effectiveCap = policy.TokenCap
	}
	if effectiveCap <= 0 {
		effectiveCap = protocol.PeerDefaultTokenCap
	}

	var unreadMsgs []protocol.PeerMessage
	if t.store != nil {
		if msgs, err := t.store.ListPeerMessages(ctx, store.PeerMessageFilter{
			ProjectID:  projectID,
			SessionID:  sessionID,
			UnreadOnly: true,
			Limit:      peerMaxAmbientMessages,
		}); err == nil {
			unreadMsgs = msgs
		}
	}

	t.mu.RLock()
	allPeers := t.buildProjectPeersLocked(projectID)
	allOverlaps := t.computeProjectOverlapsLocked(projectID, sessionID)
	prevCursor := t.cursors[sessionID]
	toolsInjected := t.toolsHintInjected[sessionID]
	prevRolesDigest := t.rolesHintDigest[sessionID]
	prevDelivered := t.deliveredUnreadIDs[sessionID]
	deliveredCopy := make(map[string]struct{}, len(prevDelivered))
	for id := range prevDelivered {
		deliveredCopy[id] = struct{}{}
	}
	t.mu.RUnlock()

	siblings := make([]protocol.PeerPresence, 0, len(allPeers))
	for _, p := range allPeers {
		if p.SessionID == sessionID {
			continue
		}
		// Skip ephemeral worker subagents so short-lived workers never spam unrelated siblings' ambient context.
		if p.Ephemeral {
			continue
		}
		// Only actively working siblings participate in live ambient collaboration.
		// Non-working sessions remain inspectable on demand via `skeind peer list|read|diff`.
		if !p.Status.IsWorking() {
			continue
		}
		siblings = append(siblings, p)
	}

	// Filter unread messages to those not yet delivered in a previous ambient block,
	// while still including all current unread IDs in the fingerprint.
	freshUnread := make([]protocol.PeerMessage, 0, len(unreadMsgs))
	for _, m := range unreadMsgs {
		if _, seen := deliveredCopy[m.ID]; !seen {
			freshUnread = append(freshUnread, m)
		}
	}

	var (
		toolsXML           string
		wantToolsHint      bool
		updateRolesDigest  bool
		currentRolesDigest string
	)
	// Zero-pollution principle: when the session natively mounts `skein_peer` MCP tools,
	// tool discovery and roles are exposed via MCP Tool Schemas — never prepend `<skein_peer_tools>`
	// or `<skein_roles>` text blocks onto user turns.
	if !opts.MCPToolsMounted {
		var availableRoles []protocol.ResolvedModelRole
		if policy.Policy == protocol.PeerPolicyAskOnWake || policy.Policy == protocol.PeerPolicyAutoCollaborate {
			availableRoles = t.resolveAmbientRoles(ctx)
		}
		rolesBlock := renderSkeinRolesXML(availableRoles)
		if rolesBlock != "" {
			sum := sha256.Sum256([]byte(rolesBlock))
			currentRolesDigest = hex.EncodeToString(sum[:8])
		}

		wantToolsHint = !toolsInjected
		if wantToolsHint {
			toolsXML = renderPeerToolsXML(policy.Policy, availableRoles)
			if toolsXML == "" {
				wantToolsHint = false
			} else if currentRolesDigest != "" {
				updateRolesDigest = true
			}
		} else if currentRolesDigest != "" && currentRolesDigest != prevRolesDigest {
			// Roles were added or updated mid-session: emit only the compact <skein_roles> delta block.
			toolsXML = rolesBlock
			updateRolesDigest = true
		}
	}

	var (
		peersXML          string
		fingerprint       string
		updatePeersCursor bool
		clearPeersCursor  bool
		newDeliveredIDs   []string
	)
	if len(siblings) > 0 || len(allOverlaps) > 0 || len(freshUnread) > 0 {
		fingerprint = computePeerAwarenessFingerprint(policy.Policy, opts.MCPToolsMounted, siblings, allOverlaps, unreadMsgs)
		if fingerprint != prevCursor {
			peersXML = renderAmbientPeersXML(projectID, sessionID, policy.Policy, opts.MCPToolsMounted, siblings, allOverlaps, freshUnread, effectiveCap)
			if peersXML != "" {
				updatePeersCursor = true
				newDeliveredIDs = make([]string, 0, len(freshUnread))
				for _, m := range freshUnread {
					newDeliveredIDs = append(newDeliveredIDs, m.ID)
				}
			}
		}
	} else if prevCursor != "" {
		clearPeersCursor = true
	}

	if toolsXML == "" && peersXML == "" {
		if clearPeersCursor {
			t.mu.Lock()
			if t.cursors[sessionID] == prevCursor {
				delete(t.cursors, sessionID)
			}
			t.mu.Unlock()
		}
		return "", nil
	}

	var combined string
	switch {
	case toolsXML != "" && peersXML != "":
		combined = toolsXML + "\n" + peersXML
	case toolsXML != "":
		combined = toolsXML
	default:
		combined = peersXML
	}

	commit := func() {
		t.mu.Lock()
		if wantToolsHint {
			t.toolsHintInjected[sessionID] = true
		}
		if updateRolesDigest {
			t.rolesHintDigest[sessionID] = currentRolesDigest
		}
		if clearPeersCursor {
			delete(t.cursors, sessionID)
		}
		if updatePeersCursor {
			t.cursors[sessionID] = fingerprint
			if len(newDeliveredIDs) > 0 {
				if t.deliveredUnreadIDs[sessionID] == nil {
					t.deliveredUnreadIDs[sessionID] = make(map[string]struct{}, len(newDeliveredIDs))
				}
				for _, id := range newDeliveredIDs {
					t.deliveredUnreadIDs[sessionID][id] = struct{}{}
				}
			}
		}
		t.mu.Unlock()
	}
	return combined, commit
}

func (t *PeerPresenceTracker) resolveAmbientRoles(ctx context.Context) []protocol.ResolvedModelRole {
	t.hooksMu.RLock()
	fn := t.roleSummaryProvider
	t.hooksMu.RUnlock()
	if fn == nil {
		return nil
	}
	return fn(ctx)
}

func renderPeerToolsXML(mode protocol.PeerPolicyMode, availableRoles []protocol.ResolvedModelRole) string {
	switch mode {
	case protocol.PeerPolicyAskOnWake, protocol.PeerPolicyAutoCollaborate:
		base := fmt.Sprintf(
			"<skein_peer_tools policy=%q>\n"+
				"Workspace peer CLI (`skeind peer`, auth pre-configured via SKEIN_* env):\n"+
				"- Read-only inspection (any sibling session, including non-working): `skeind peer list`, `skeind peer read <id>`, `skeind peer diff <id>`\n"+
				"- Live collaboration (working `status=running` siblings only; non-working sessions are read-only): `skeind peer send <id> \"<msg>\" [--wake] [--steer]`, `skeind peer ask <id> \"<msg>\"`, `skeind peer wait <id>`\n"+
				"- Discover harnesses/roles & spawn child: `skeind peer harnesses [--refresh] [--json]`, `skeind peer roles [--json]`, `skeind peer spawn (--role <name> | --harness <kind> [--model <id>] [--effort <level>]) [--prompt \"<task>\"] [--worktree] [--wait]`\n"+
				"</skein_peer_tools>",
			sanitizeXMLAttr(string(mode)),
		)
		if rolesBlock := renderSkeinRolesXML(availableRoles); rolesBlock != "" {
			return base + "\n" + rolesBlock
		}
		return base
	case protocol.PeerPolicyAmbientRead:
		return fmt.Sprintf(
			"<skein_peer_tools policy=%q>\n"+
				"Workspace peer CLI (read-only under ambient_read; auth pre-configured via SKEIN_* env):\n"+
				"- Discover harnesses/models/efforts: `skeind peer harnesses [--refresh] [--json]`\n"+
				"- Inspect peers (working or non-working): `skeind peer list`, `skeind peer read <id>`, `skeind peer diff <id>`\n"+
				"</skein_peer_tools>",
			sanitizeXMLAttr(string(mode)),
		)
	default:
		return ""
	}
}

func renderSkeinRolesXML(roles []protocol.ResolvedModelRole) string {
	eligible := make([]protocol.ResolvedModelRole, 0, len(roles))
	for _, r := range roles {
		if !r.Configured || !r.Available {
			continue
		}
		if protocol.NormalizeRoleName(r.Name) == protocol.BuiltinRoleDefault {
			continue
		}
		eligible = append(eligible, r)
	}
	if len(eligible) == 0 {
		return ""
	}

	const (
		openTag  = "<skein_roles hint=\"Parent judges complexity; delegate routine coding/search/test/review subtasks via `skeind peer spawn --role <name> --wait` (use `task` for simple/repetitive subtasks)\">\n"
		closeTag = "</skein_roles>"
	)
	avail := maxSkeinRolesXMLBytes - len(openTag) - len(closeTag)
	if avail <= 24 {
		return ""
	}

	var body strings.Builder
	written := 0
	const moreReserve = 18
	for i, r := range eligible {
		target := string(r.EffectiveTarget.Harness)
		if m := strings.TrimSpace(r.EffectiveTarget.Model); m != "" {
			if target != "" {
				target += "/"
			}
			target += m
		}
		if eff := strings.TrimSpace(r.EffectiveTarget.Effort); eff != "" {
			if target != "" {
				target += " "
			}
			target += eff
		}
		if r.AccessMode == protocol.AccessPlan {
			if target != "" {
				target += ", "
			}
			target += "read-only"
		}
		line := fmt.Sprintf("- %s [%s]", r.Name, target)
		if when := compactHandoffText(r.When, 72); when != "" {
			line += ": " + when
		}
		lineNL := line + "\n"
		needReserve := 0
		if i+1 < len(eligible) {
			needReserve = moreReserve
		}
		if len(lineNL)+needReserve <= avail {
			body.WriteString(lineNL)
			avail -= len(lineNL)
			written++
			continue
		}
		if written == 0 && avail > 16 {
			trunc := truncateUTF8Bytes(line, avail-1) + "\n"
			body.WriteString(trunc)
			avail -= len(trunc)
			written++
		} else if rem := len(eligible) - i; rem > 0 {
			om := fmt.Sprintf("- ... (+%d more)\n", rem)
			if len(om) <= avail {
				body.WriteString(om)
			}
		}
		break
	}
	if written == 0 {
		return ""
	}
	out := openTag + body.String() + closeTag
	if len(out) > maxSkeinRolesXMLBytes {
		innerMax := maxSkeinRolesXMLBytes - len(openTag) - len(closeTag) - 1
		if innerMax <= 0 {
			return ""
		}
		out = openTag + truncateUTF8Bytes(body.String(), innerMax) + "\n" + closeTag
	}
	return out
}

func (t *PeerPresenceTracker) resolvePolicy(ctx context.Context, projectID string) protocol.PeerPolicy {
	t.hooksMu.RLock()
	fn := t.policyResolver
	t.hooksMu.RUnlock()
	if fn != nil {
		return fn(ctx, projectID)
	}
	return protocol.DefaultPeerPolicy()
}

func (t *PeerPresenceTracker) buildProjectPeersLocked(projectID string) []protocol.PeerPresence {
	sessSet := t.projectSessions[projectID]
	if len(sessSet) == 0 {
		return []protocol.PeerPresence{}
	}
	out := make([]protocol.PeerPresence, 0, len(sessSet))
	for sid := range sessSet {
		if rec := t.sessions[sid]; rec != nil {
			out = append(out, clonePeerPresence(rec.presence))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].SessionID < out[j].SessionID
	})
	return out
}

func (t *PeerPresenceTracker) recomputeProjectOverlapsLocked(projectID string) ([]protocol.FileOverlap, bool) {
	sessSet := t.projectSessions[projectID]
	prevOverlaps := t.overlapsByProject[projectID]
	nextOverlaps := t.computeProjectOverlapsLocked(projectID, "")

	changed := !equalFileOverlaps(prevOverlaps, nextOverlaps)
	if len(nextOverlaps) == 0 {
		delete(t.overlapsByProject, projectID)
	} else {
		t.overlapsByProject[projectID] = nextOverlaps
	}

	// Refresh per-session overlap counts for O(1) SessionDigest enrichment.
	for sid := range sessSet {
		t.overlapCountBySess[sid] = 0
	}
	for _, ov := range nextOverlaps {
		for _, sid := range ov.SessionIDs {
			t.overlapCountBySess[sid]++
		}
	}

	return nextOverlaps, changed
}

// computeProjectOverlapsLocked computes live file overlaps among currently working
// (SessionRunning) sessions in projectID. When assumeWorkingSessionID is non-empty
// (used while preparing an incoming turn's ambient preamble just before EventTurnStarted),
// that session is also treated as working without mutating stored tracker state.
func (t *PeerPresenceTracker) computeProjectOverlapsLocked(projectID, assumeWorkingSessionID string) []protocol.FileOverlap {
	sessSet := t.projectSessions[projectID]
	prevOverlaps := t.overlapsByProject[projectID]

	// Preserve original DetectedAt timestamps for ongoing overlaps.
	prevDetected := make(map[string]time.Time, len(prevOverlaps))
	for _, ov := range prevOverlaps {
		prevDetected[overlapIdentityKey(ov)] = ov.DetectedAt
	}

	// Only currently working (SessionRunning) sessions participate in live overlap detection.
	recs := make([]*peerSessionRecord, 0, len(sessSet))
	for sid := range sessSet {
		rec := t.sessions[sid]
		if rec == nil {
			continue
		}
		// Ephemeral role-subagents roll up mutated files onto their working parent session so
		// parent ↔ child never falsely overlap and sibling conflicts report cleanly as parent ↔ sibling.
		if rec.presence.Ephemeral && rec.parentSessionID != "" {
			if parent := t.sessions[rec.parentSessionID]; parent != nil && parent.presence.ProjectID == projectID &&
				(parent.presence.Status.IsWorking() || (assumeWorkingSessionID != "" && rec.parentSessionID == assumeWorkingSessionID)) {
				continue
			}
		}
		if rec.presence.Status.IsWorking() || (assumeWorkingSessionID != "" && sid == assumeWorkingSessionID) {
			recs = append(recs, rec)
		}
	}
	sort.Slice(recs, func(i, j int) bool {
		return recs[i].presence.SessionID < recs[j].presence.SessionID
	})

	// Collect active touched files and claimed globs exclusively for working sessions.
	overlapFilesBySess := make(map[string][]string, len(recs))
	touchedSet := make(map[string]struct{})
	claimSet := make(map[string]struct{})
	for _, rec := range recs {
		activeFiles := t.activeOverlapFilesLocked(projectID, rec, assumeWorkingSessionID)
		overlapFilesBySess[rec.presence.SessionID] = activeFiles
		for _, f := range activeFiles {
			touchedSet[f] = struct{}{}
		}
		for _, c := range rec.presence.ClaimedPaths {
			claimSet[c] = struct{}{}
		}
	}

	now := time.Now().UTC()
	overlapMap := make(map[string]protocol.FileOverlap)

	buildOverlap := func(filePath string, involved []*peerSessionRecord) protocol.FileOverlap {
		sids := make([]string, 0, len(involved))
		titles := make([]string, 0, len(involved))
		branches := make([]string, 0, len(involved))
		wtSeen := make(map[string]struct{}, len(involved))
		sameWT := false

		for _, rec := range involved {
			sids = append(sids, rec.presence.SessionID)
			titles = append(titles, rec.presence.Title)
			branches = append(branches, rec.presence.Branch)
			wtKey := strings.TrimSpace(rec.presence.WorktreeID)
			if wtKey == "" && strings.TrimSpace(rec.presence.WorktreePath) != "" {
				wtKey = normalizeComparePath(rec.presence.WorktreePath)
			}
			if wtKey != "" {
				if _, dup := wtSeen[wtKey]; dup {
					sameWT = true
				}
				wtSeen[wtKey] = struct{}{}
			}
		}

		ov := protocol.FileOverlap{
			ProjectID:     projectID,
			FilePath:      filePath,
			SessionIDs:    sids,
			SessionTitles: titles,
			Branches:      branches,
			SameWorktree:  sameWT,
			DetectedAt:    now,
		}
		if prevTS, ok := prevDetected[overlapIdentityKey(ov)]; ok && !prevTS.IsZero() {
			ov.DetectedAt = prevTS
		}
		return ov
	}

	// 1. Concrete touched files: any working session touching f OR holding a claim matching f.
	for f := range touchedSet {
		var involved []*peerSessionRecord
		for _, rec := range recs {
			matched := slices.Contains(overlapFilesBySess[rec.presence.SessionID], f)
			if !matched {
				for _, pat := range rec.presence.ClaimedPaths {
					if matchPeerGlob(pat, f) {
						matched = true
						break
					}
				}
			}
			if matched {
				involved = append(involved, rec)
			}
		}
		if len(involved) >= 2 {
			overlapMap[f] = buildOverlap(f, involved)
		}
	}

	// 2. Claim-vs-claim overlaps (when two working sessions claim the same or overlapping glob even before editing).
	// Concrete touched-vs-claim overlaps are already emitted with exact file paths in pass 1.
	for pat := range claimSet {
		if _, exists := overlapMap[pat]; exists {
			continue
		}
		var involved []*peerSessionRecord
		for _, rec := range recs {
			matched := false
			for _, p := range rec.presence.ClaimedPaths {
				if p == pat || matchPeerGlob(p, pat) || matchPeerGlob(pat, p) {
					matched = true
					break
				}
			}
			if matched {
				involved = append(involved, rec)
			}
		}
		if len(involved) >= 2 {
			overlapMap[pat] = buildOverlap(pat, involved)
		}
	}

	nextOverlaps := make([]protocol.FileOverlap, 0, len(overlapMap))
	for _, ov := range overlapMap {
		nextOverlaps = append(nextOverlaps, ov)
	}
	sort.Slice(nextOverlaps, func(i, j int) bool {
		return nextOverlaps[i].FilePath < nextOverlaps[j].FilePath
	})
	return nextOverlaps
}

func computePeerAwarenessFingerprint(
	policyMode protocol.PeerPolicyMode,
	mcpToolsMounted bool,
	siblings []protocol.PeerPresence,
	overlaps []protocol.FileOverlap,
	unread []protocol.PeerMessage,
) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "POL|%s|MCP|%t\n", policyMode, mcpToolsMounted)
	for _, p := range siblings {
		_, _ = fmt.Fprintf(h, "P|%s|%s|%s|%s|%s|%s|%s|%s|%s\n",
			p.SessionID, p.Title, p.Harness, p.Branch, p.Status, p.ActiveTool,
			p.CurrentIntent, strings.Join(p.TouchedFiles, ","), strings.Join(p.ClaimedPaths, ","))
	}
	for _, ov := range overlaps {
		_, _ = fmt.Fprintf(h, "O|%s|%s|%t\n", ov.FilePath, strings.Join(ov.SessionIDs, ","), ov.SameWorktree)
	}
	for _, m := range unread {
		_, _ = fmt.Fprintf(h, "M|%s|%s|%s|%s\n", m.ID, m.FromSessionID, m.Kind, m.Body)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func renderAmbientPeersXML(
	projectID string,
	selfSessionID string,
	policyMode protocol.PeerPolicyMode,
	mcpToolsMounted bool,
	siblings []protocol.PeerPresence,
	overlaps []protocol.FileOverlap,
	unread []protocol.PeerMessage,
	tokenCap int,
) string {
	if len(siblings) == 0 && len(overlaps) == 0 && len(unread) == 0 {
		return ""
	}
	maxBytes := tokenCap * 4
	if maxBytes < 128 {
		maxBytes = 128
	}

	var openTag string
	if policyMode != "" {
		openTag = fmt.Sprintf("<skein_workspace_peers project=%q mode=\"delta\" policy=%q>\n",
			sanitizeXMLAttr(projectID), sanitizeXMLAttr(string(policyMode)))
	} else {
		openTag = fmt.Sprintf("<skein_workspace_peers project=%q mode=\"delta\">\n",
			sanitizeXMLAttr(projectID))
	}
	closeTag := "</skein_workspace_peers>"
	if len(openTag)+len(closeTag) >= maxBytes {
		return ""
	}

	var hint string
	if mcpToolsMounted {
		switch policyMode {
		case protocol.PeerPolicyAskOnWake, protocol.PeerPolicyAutoCollaborate:
			hint = "Coordinate with working siblings via MCP tool skein_peers (read/diff/send/ask)."
		default:
			hint = "Read-only awareness (ambient_read): inspect siblings via MCP tool skein_peers (list/read/diff)."
		}
	} else {
		switch policyMode {
		case protocol.PeerPolicyAskOnWake, protocol.PeerPolicyAutoCollaborate:
			hint = "Coordinate with working siblings via `skeind peer read <id>`, `skeind peer diff <id>`, `skeind peer send <id> \"<msg>\" --wake`, or `skeind peer ask <id> \"<msg>\"`. Non-working sessions are read-only (`skeind peer list` / `read` / `diff`)."
		default:
			hint = "Read-only awareness (ambient_read): inspect siblings (working or non-working) via `skeind peer list`, `skeind peer read <id>`, or `skeind peer diff <id>`, or leave a silent note to a working sibling via `skeind peer send <id> \"<msg>\"` (wake disabled)."
		}
	}
	hintBlock := "<collaboration_hint>" + hint + "</collaboration_hint>\n"

	innerBudget := maxBytes - len(openTag) - len(closeTag)
	reservedHint := 0
	if innerBudget > len(hintBlock)+96 {
		reservedHint = len(hintBlock)
	}

	var body strings.Builder
	remaining := innerBudget - reservedHint

	// Prioritize overlaps involving selfSessionID first, then remaining project overlaps.
	orderedOverlaps := make([]protocol.FileOverlap, 0, len(overlaps))
	for _, ov := range overlaps {
		if slices.Contains(ov.SessionIDs, selfSessionID) {
			orderedOverlaps = append(orderedOverlaps, ov)
		}
	}
	for _, ov := range overlaps {
		if !slices.Contains(ov.SessionIDs, selfSessionID) {
			orderedOverlaps = append(orderedOverlaps, ov)
		}
	}

	appendSection := func(tag string, lines []string, capBytes int) {
		if len(lines) == 0 || remaining <= 0 {
			return
		}
		budget := remaining
		if capBytes > 0 && capBytes < budget {
			budget = capBytes
		}
		header := fmt.Sprintf("<%s count=\"%d\">\n", tag, len(lines))
		footer := fmt.Sprintf("</%s>\n", tag)
		if len(header)+len(footer) >= budget {
			return
		}
		var sec strings.Builder
		sec.WriteString(header)
		avail := budget - len(header) - len(footer)
		written := 0
		for i, line := range lines {
			lineNL := line + "\n"
			if len(lineNL) <= avail {
				sec.WriteString(lineNL)
				avail -= len(lineNL)
				written++
				continue
			}
			if written == 0 && avail > 16 {
				trunc := truncateUTF8Bytes(line, avail-1) + "\n"
				sec.WriteString(trunc)
				avail -= len(trunc)
				written++
			} else if om := len(lines) - i; om > 0 {
				omLine := fmt.Sprintf("- ... (+%d more)\n", om)
				if len(omLine) <= avail {
					sec.WriteString(omLine)
				}
			}
			break
		}
		if written == 0 {
			return
		}
		sec.WriteString(footer)
		s := sec.String()
		body.WriteString(s)
		remaining -= len(s)
	}

	visibleSiblings := make([]protocol.PeerPresence, 0, len(siblings))
	for _, p := range siblings {
		if !p.Ephemeral {
			visibleSiblings = append(visibleSiblings, p)
		}
	}

	// 1. Overlaps (highest priority for conflict avoidance, bounded so massive overlap storms never starve <peers>)
	if len(orderedOverlaps) > 0 {
		lines := make([]string, 0, len(orderedOverlaps))
		for _, ov := range orderedOverlaps {
			fp := compactHandoffText(ov.FilePath, 100)
			line := fmt.Sprintf("- %s peers=[%s]", fp, strings.Join(ov.SessionIDs, ","))
			if ov.SameWorktree {
				line += " same_worktree=true"
			}
			lines = append(lines, line)
		}
		overlapCap := 0
		if len(visibleSiblings) > 0 || len(unread) > 0 {
			overlapCap = (remaining * 50) / 100
			if overlapCap < 260 && remaining > 260 {
				overlapCap = 260
			}
		}
		appendSection("overlaps", lines, overlapCap)
	}

	// 2. Unread peer messages
	if len(unread) > 0 {
		lines := make([]string, 0, len(unread))
		for _, m := range unread {
			msgBody := compactHandoffText(m.Body, 140)
			fromLabel := m.FromSessionID
			if t := compactHandoffText(m.FromTitle, 32); t != "" {
				fromLabel = fmt.Sprintf("%s(%s)", m.FromSessionID, t)
			}
			lines = append(lines, fmt.Sprintf("- %s from=%s kind=%s: %s", m.ID, fromLabel, m.Kind, msgBody))
		}
		unreadCap := 0
		if len(visibleSiblings) > 0 {
			unreadCap = (remaining * 50) / 100
			if unreadCap < 200 && remaining > 200 {
				unreadCap = 200
			}
		}
		appendSection("unread_messages", lines, unreadCap)
	}

	// 3. Sibling presence summaries (skip ephemeral worker subagents; adapt density tier so all working peers fit)
	if len(visibleSiblings) > 0 && remaining > 0 {
		header := fmt.Sprintf("<peers count=\"%d\">\n", len(visibleSiblings))
		footer := "</peers>\n"
		avail := remaining - len(header) - len(footer)
		if avail > 0 {
			var chosen []string
			for _, tier := range peerRenderTiers {
				cand := make([]string, len(visibleSiblings))
				totalBytes := 0
				for i, p := range visibleSiblings {
					line := renderPeerSummaryLine(p, tier)
					cand[i] = line
					totalBytes += len(line) + 1
				}
				chosen = cand
				if totalBytes <= avail {
					break
				}
			}
			appendSection("peers", chosen, 0)
		}
	}

	if body.Len() == 0 {
		return ""
	}
	if len(hintBlock) <= innerBudget-body.Len() {
		body.WriteString(hintBlock)
	}

	out := openTag + body.String() + closeTag
	if len(out) > maxBytes {
		innerMax := maxBytes - len(openTag) - len(closeTag) - 1
		if innerMax <= 0 {
			return ""
		}
		out = openTag + truncateUTF8Bytes(body.String(), innerMax) + "\n" + closeTag
	}
	return out
}

func sanitizeXMLAttr(s string) string {
	return compactHandoffText(s, 120)
}

type peerRenderTier struct {
	titleMax    int
	branchMax   int
	toolMax     int
	intentMax   int
	maxFiles    int
	filePathMax int
	maxClaims   int
}

var peerRenderTiers = []peerRenderTier{
	// Tier 0 (rich): single-peer full detail
	{titleMax: 40, branchMax: 40, toolMax: 32, intentMax: 80, maxFiles: 5, filePathMax: 64, maxClaims: 4},
	// Tier 1 (balanced)
	{titleMax: 28, branchMax: 32, toolMax: 24, intentMax: 44, maxFiles: 3, filePathMax: 44, maxClaims: 3},
	// Tier 2 (compact)
	{titleMax: 22, branchMax: 24, toolMax: 20, intentMax: 24, maxFiles: 2, filePathMax: 34, maxClaims: 2},
	// Tier 2b (tight with intent): preserves title, branch, status, intent, and compacted files for 4-5 CJK peers
	{titleMax: 16, branchMax: 20, toolMax: 0, intentMax: 16, maxFiles: 1, filePathMax: 28, maxClaims: 1},
	// Tier 3 (minimal)
	{titleMax: 18, branchMax: 20, toolMax: 0, intentMax: 0, maxFiles: 1, filePathMax: 28, maxClaims: 1},
	// Tier 4 (ultra-minimal)
	{titleMax: 14, branchMax: 16, toolMax: 0, intentMax: 0, maxFiles: 0, filePathMax: 0, maxClaims: 0},
}

func renderPeerSummaryLine(p protocol.PeerPresence, tier peerRenderTier) string {
	var parts []string
	title := compactHandoffText(p.Title, tier.titleMax)
	parts = append(parts, fmt.Sprintf("- %s %q", p.SessionID, title))

	meta := []string{string(p.Harness)}
	if tier.branchMax > 0 {
		if b := compactHandoffText(p.Branch, tier.branchMax); b != "" {
			meta = append(meta, "branch="+b)
		}
	}
	meta = append(meta, "status="+string(p.Status))
	if tier.toolMax > 0 {
		if tool := compactHandoffText(p.ActiveTool, tier.toolMax); tool != "" {
			meta = append(meta, "tool="+tool)
		}
	}
	parts = append(parts, "["+strings.Join(meta, " ")+"]")

	if tier.intentMax > 0 {
		if intent := compactHandoffText(p.CurrentIntent, tier.intentMax); intent != "" {
			parts = append(parts, fmt.Sprintf("intent=%q", intent))
		}
	}
	if len(p.TouchedFiles) > 0 {
		if tier.maxFiles > 0 {
			shown := p.TouchedFiles
			suffix := ""
			if len(shown) > tier.maxFiles {
				suffix = fmt.Sprintf(",+%d", len(shown)-tier.maxFiles)
				shown = shown[:tier.maxFiles]
			}
			compacted := make([]string, len(shown))
			for i, fp := range shown {
				compacted[i] = compactPeerFilePath(fp, tier.filePathMax)
			}
			parts = append(parts, "files=["+strings.Join(compacted, ",")+suffix+"]")
		} else {
			parts = append(parts, fmt.Sprintf("files=%d", len(p.TouchedFiles)))
		}
	}
	if len(p.ClaimedPaths) > 0 && tier.maxClaims > 0 {
		shown := p.ClaimedPaths
		suffix := ""
		if len(shown) > tier.maxClaims {
			suffix = fmt.Sprintf(",+%d", len(shown)-tier.maxClaims)
			shown = shown[:tier.maxClaims]
		}
		compacted := make([]string, len(shown))
		for i, cp := range shown {
			compacted[i] = compactPeerFilePath(cp, tier.filePathMax)
		}
		parts = append(parts, "claims=["+strings.Join(compacted, ",")+suffix+"]")
	}
	return strings.Join(parts, " ")
}

func compactPeerFilePath(fp string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	if len(fp) <= maxLen {
		return fp
	}
	segs := strings.Split(fp, "/")
	if len(segs) == 1 {
		return truncateUTF8Bytes(fp, maxLen)
	}
	n := len(segs)
	base := segs[n-1]
	parent := segs[n-2]

	first := segs[0]
	minFour := 4
	if first == "" && n > 1 {
		first = "/" + segs[1]
		minFour = 5
	}

	if n >= minFour {
		if cand := first + "/.../" + parent + "/" + base; len(cand) <= maxLen {
			return cand
		}
	}
	if n >= 3 && parent != "" {
		if cand := ".../" + parent + "/" + base; len(cand) <= maxLen {
			return cand
		}
	}
	if n >= minFour-1 && first != "" {
		if cand := first + "/.../" + base; len(cand) <= maxLen {
			return cand
		}
	}
	if cand := ".../" + base; len(cand) <= maxLen {
		return cand
	}
	if len(base) <= maxLen {
		return base
	}
	return truncateUTF8Bytes(base, maxLen)
}

func isFileMutatingTool(kind, name string) bool {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "edit" || k == "write" || k == "patch" || k == "delete" || k == "file_edit" {
		return true
	}
	n := strings.ToLower(strings.TrimSpace(name))
	switch n {
	case "edit", "write", "edit_file", "write_file", "apply_patch", "replace_file_content",
		"multi_replace_file_content", "create_file", "delete_file", "str_replace_editor", "patch":
		return true
	}
	return false
}

func extractPathsFromToolInput(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil || len(obj) == 0 {
		return nil
	}
	var out []string
	for _, key := range []string{"path", "file_path", "Path", "TargetFile", "filename", "file"} {
		if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	for _, key := range []string{"paths", "files", "file_paths"} {
		if arr, ok := obj[key].([]any); ok {
			for _, item := range arr {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					out = append(out, s)
				}
			}
		}
	}
	return out
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isWindowsDrivePath(s string) bool {
	return len(s) >= 2 && isASCIILetter(s[0]) && s[1] == ':' && (len(s) == 2 || s[2] == '/' || s[2] == '\\')
}

func cleanPeerRawPath(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) >= 7 && strings.EqualFold(s[:7], "file://") {
		s = s[7:]
		if len(s) >= 10 && strings.EqualFold(s[:10], "localhost/") {
			s = s[9:]
		}
		if strings.Contains(s, "%") {
			if unescaped, err := url.PathUnescape(s); err == nil {
				s = unescaped
			}
		}
	}
	// Strip leading '/' or '\' before a Windows drive letter (e.g. "/C:/Users/..." or "/c:\Users\...")
	// without affecting valid Unix paths like "/tmp/foo.go".
	if rest := strings.TrimLeft(s, `/\`); rest != s && isWindowsDrivePath(rest) {
		s = rest
	}
	return s
}

func normalizePeerPath(raw, worktreePath, projectRoot string) string {
	cleaned := cleanPeerRawPath(raw)
	if cleaned == "" {
		return ""
	}
	slashed := strings.ReplaceAll(cleaned, `\`, "/")

	// Strip matching worktreePath or projectRoot prefix so sibling worktrees compare repo-relative paths.
	matchedBase := false
	for _, base := range []string{worktreePath, projectRoot} {
		if cleanPeerRawPath(base) == "" {
			continue
		}
		if rel, ok := trimPathPrefixRelative(cleaned, base); ok {
			slashed = strings.ReplaceAll(rel, `\`, "/")
			matchedBase = true
			break
		}
	}

	if !matchedBase && isWindowsDrivePath(slashed) {
		slashed = strings.ToUpper(slashed[:1]) + slashed[1:]
	}

	slashed = strings.TrimPrefix(slashed, "./")
	for strings.Contains(slashed, "//") {
		slashed = strings.ReplaceAll(slashed, "//", "/")
	}
	slashed = strings.TrimSuffix(slashed, "/")
	if slashed == "." || slashed == "" {
		return ""
	}
	return slashed
}

func trimPathPrefixRelative(candidate, root string) (string, bool) {
	cand := cleanPeerRawPath(candidate)
	base := cleanPeerRawPath(root)
	if cand == "" || base == "" {
		return "", false
	}

	candWin := isWindowsDrivePath(cand)
	baseWin := isWindowsDrivePath(base)
	if candWin || baseWin {
		if !candWin || !baseWin {
			return "", false
		}
		if !strings.EqualFold(cand[:2], base[:2]) {
			return "", false
		}
		candTail := strings.ReplaceAll(cand[2:], `\`, "/")
		if candTail == "" {
			candTail = "/"
		}
		baseTail := strings.ReplaceAll(base[2:], `\`, "/")
		if baseTail == "" {
			baseTail = "/"
		}
		candTail = path.Clean(candTail)
		baseTail = path.Clean(baseTail)
		if baseTail == "/" {
			if candTail == "/" {
				return "", false
			}
			return strings.TrimPrefix(candTail, "/"), true
		}
		candSegs := strings.Split(strings.TrimPrefix(candTail, "/"), "/")
		baseSegs := strings.Split(strings.TrimPrefix(baseTail, "/"), "/")
		if len(candSegs) <= len(baseSegs) {
			return "", false
		}
		for i := range baseSegs {
			if !strings.EqualFold(candSegs[i], baseSegs[i]) {
				return "", false
			}
		}
		return strings.Join(candSegs[len(baseSegs):], "/"), true
	}

	candSlashed := strings.ReplaceAll(cand, `\`, "/")
	baseSlashed := strings.ReplaceAll(base, `\`, "/")
	if !strings.HasPrefix(candSlashed, "/") || !strings.HasPrefix(baseSlashed, "/") {
		return "", false
	}
	candClean := path.Clean(candSlashed)
	baseClean := path.Clean(baseSlashed)
	if baseClean == "/" {
		if candClean == "/" {
			return "", false
		}
		return strings.TrimPrefix(candClean, "/"), true
	}
	if strings.HasPrefix(candClean, baseClean+"/") {
		return candClean[len(baseClean)+1:], true
	}
	if runtime.GOOS == "windows" {
		candSegs := strings.Split(strings.TrimPrefix(candClean, "/"), "/")
		baseSegs := strings.Split(strings.TrimPrefix(baseClean, "/"), "/")
		if len(candSegs) > len(baseSegs) {
			match := true
			for i := range baseSegs {
				if !strings.EqualFold(candSegs[i], baseSegs[i]) {
					match = false
					break
				}
			}
			if match {
				return strings.Join(candSegs[len(baseSegs):], "/"), true
			}
		}
	}
	return "", false
}

// matchPeerGlob matches a repo-relative path against a pattern supporting *, ?, [...], and **.
func matchPeerGlob(pattern, target string) bool {
	pattern = strings.Trim(strings.ReplaceAll(strings.TrimSpace(pattern), `\`, "/"), "/")
	target = strings.Trim(strings.ReplaceAll(strings.TrimSpace(target), `\`, "/"), "/")
	if pattern == "" || target == "" {
		return false
	}
	if pattern == target {
		return true
	}
	if !strings.Contains(pattern, "**") {
		if ok, err := path.Match(pattern, target); err == nil && ok {
			return true
		}
		// Directory prefix match when pattern has no glob wildcards (e.g. "internal/daemon" matches "internal/daemon/router.go").
		if !strings.ContainsAny(pattern, "*?[") && strings.HasPrefix(target, pattern+"/") {
			return true
		}
		return false
	}
	return matchDoublestarSegments(strings.Split(pattern, "/"), strings.Split(target, "/"))
}

func matchDoublestarSegments(patSegs, targetSegs []string) bool {
	if len(patSegs) == 0 {
		return len(targetSegs) == 0
	}
	if patSegs[0] == "**" {
		// "**" matches zero or more path segments.
		if matchDoublestarSegments(patSegs[1:], targetSegs) {
			return true
		}
		if len(targetSegs) > 0 {
			return matchDoublestarSegments(patSegs, targetSegs[1:])
		}
		return false
	}
	if len(targetSegs) == 0 {
		return false
	}
	ok, err := path.Match(patSegs[0], targetSegs[0])
	if err != nil || !ok {
		return false
	}
	return matchDoublestarSegments(patSegs[1:], targetSegs[1:])
}

func appendUniqueSorted(slice []string, item string) []string {
	idx, found := slices.BinarySearch(slice, item)
	if found {
		return slice
	}
	return slices.Insert(slice, idx, item)
}

func mergeSortedStrings(a, b []string) []string {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	out := make([]string, 0, len(a)+len(b))
	for _, s := range a {
		out = appendUniqueSorted(out, s)
	}
	for _, s := range b {
		out = appendUniqueSorted(out, s)
	}
	return out
}

func diffAddedSortedStrings(next, prev []string) []string {
	if len(next) == 0 {
		return nil
	}
	var out []string
	for _, s := range next {
		if _, ok := slices.BinarySearch(prev, s); !ok {
			out = append(out, s)
		}
	}
	return out
}

func sessionWorktreeKey(p protocol.PeerPresence) string {
	if id := strings.TrimSpace(p.WorktreeID); id != "" {
		return "id:" + id
	}
	if wp := strings.TrimSpace(p.WorktreePath); wp != "" {
		return "path:" + normalizeComparePath(wp)
	}
	return ""
}

func (t *PeerPresenceTracker) isSharedWorktreeLocked(projectID, sessionID, wtKey string) bool {
	if wtKey == "" {
		return false
	}
	for sid := range t.projectSessions[projectID] {
		if sid == sessionID {
			continue
		}
		if other := t.sessions[sid]; other != nil && sessionWorktreeKey(other.presence) == wtKey {
			return true
		}
	}
	return false
}

func (t *PeerPresenceTracker) isFileActivelyTouchedByOtherWorkingLocked(projectID, sessionID, wtKey, filePath string) bool {
	if filePath == "" {
		return false
	}
	for sid := range t.projectSessions[projectID] {
		if sid == sessionID {
			continue
		}
		other := t.sessions[sid]
		if other == nil || !other.presence.Status.IsWorking() {
			continue
		}
		if wtKey != "" && sessionWorktreeKey(other.presence) != wtKey {
			continue
		}
		if slices.Contains(other.activeTurnFiles, filePath) || slices.Contains(other.toolTouchedFiles, filePath) {
			return true
		}
	}
	return false
}

func (t *PeerPresenceTracker) rollupEphemeralFilesToParentLocked(projID string, child *peerSessionRecord, files []string) bool {
	if child == nil || !child.presence.Ephemeral || child.parentSessionID == "" || len(files) == 0 {
		return false
	}
	parent := t.sessions[child.parentSessionID]
	if parent == nil || parent.presence.ProjectID != projID || !parent.presence.Status.IsWorking() {
		return false
	}
	before := slices.Clone(parent.presence.TouchedFiles)
	beforeActive := slices.Clone(parent.activeTurnFiles)
	for _, f := range files {
		if f == "" {
			continue
		}
		parent.toolTouchedFiles = appendUniqueSorted(parent.toolTouchedFiles, f)
		parent.activeTurnFiles = appendUniqueSorted(parent.activeTurnFiles, f)
		parent.sessionTouchedFiles = appendUniqueSorted(parent.sessionTouchedFiles, f)
	}
	parent.presence.TouchedFiles = mergeSortedStrings(parent.diffFiles, parent.sessionTouchedFiles)
	return !slices.Equal(before, parent.presence.TouchedFiles) || !slices.Equal(beforeActive, parent.activeTurnFiles)
}

func (t *PeerPresenceTracker) activeOverlapFilesLocked(projectID string, rec *peerSessionRecord, assumeWorkingSessionID string) []string {
	if rec == nil || (!rec.presence.Status.IsWorking() && (assumeWorkingSessionID == "" || rec.presence.SessionID != assumeWorkingSessionID)) {
		return nil
	}
	wtKey := sessionWorktreeKey(rec.presence)
	if wtKey != "" && t.isSharedWorktreeLocked(projectID, rec.presence.SessionID, wtKey) {
		return rec.activeTurnFiles
	}
	return mergeSortedStrings(rec.diffFiles, rec.activeTurnFiles)
}

func overlapIdentityKey(ov protocol.FileOverlap) string {
	return ov.FilePath + "|" + strings.Join(ov.SessionIDs, ",")
}

func equalFileOverlaps(a, b []protocol.FileOverlap) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ProjectID != b[i].ProjectID ||
			a[i].FilePath != b[i].FilePath ||
			a[i].SameWorktree != b[i].SameWorktree ||
			!slices.Equal(a[i].SessionIDs, b[i].SessionIDs) ||
			!slices.Equal(a[i].SessionTitles, b[i].SessionTitles) ||
			!slices.Equal(a[i].Branches, b[i].Branches) {
			return false
		}
	}
	return true
}

func clonePeerPresence(p protocol.PeerPresence) protocol.PeerPresence {
	cp := p
	if len(p.TouchedFiles) > 0 {
		cp.TouchedFiles = slices.Clone(p.TouchedFiles)
	}
	if len(p.ClaimedPaths) > 0 {
		cp.ClaimedPaths = slices.Clone(p.ClaimedPaths)
	}
	return cp
}

func cloneFileOverlaps(list []protocol.FileOverlap) []protocol.FileOverlap {
	if len(list) == 0 {
		return nil
	}
	out := make([]protocol.FileOverlap, len(list))
	for i, ov := range list {
		cp := ov
		cp.SessionIDs = slices.Clone(ov.SessionIDs)
		cp.SessionTitles = slices.Clone(ov.SessionTitles)
		cp.Branches = slices.Clone(ov.Branches)
		out[i] = cp
	}
	return out
}

func clonePeerClaims(list []protocol.PeerClaim) []protocol.PeerClaim {
	if len(list) == 0 {
		return nil
	}
	return slices.Clone(list)
}
